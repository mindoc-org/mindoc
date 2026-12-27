package models

import (
	"crypto/sha256"
	"encoding/gob"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/beego/beego/v2/client/orm"
	"github.com/beego/beego/v2/server/web"
	"github.com/mindoc-org/mindoc/conf"
	"github.com/mindoc-org/mindoc/utils"
	"github.com/mindoc-org/mindoc/utils/filetil"
	"github.com/mindoc-org/mindoc/utils/ziptil"
	"github.com/russross/blackfriday/v2"
)

// Entries are ordered parent first. A directory's README is its body, not a second node.
type importEntry struct {
	name, parent, identify, title, source string
}

func (book *Book) commitImport(entries []*importEntry, read func(*importEntry) (string, error), lang string) error {
	if len(entries) == 0 {
		return errors.New("没有可导入的文档")
	}
	// Prepare media and render before acquiring the database writer lock.
	// Spool one document at a time to bound memory for large archives.
	spool, err := os.CreateTemp("", "mindoc-docs-*")
	if err != nil {
		return err
	}
	defer os.Remove(spool.Name())
	defer spool.Close()
	type body struct{ Markdown, Content, DocumentName string }
	enc := gob.NewEncoder(spool)
	for _, entry := range entries {
		md, err := read(entry)
		if err != nil {
			return err
		}
		var doc body
		doc.Markdown = md
		doc.Content = string(blackfriday.Run([]byte(md)))
		doc.DocumentName = utils.StripTags(entry.title)
		for line := range strings.SplitSeq(md, "\n") {
			if strings.HasPrefix(line, "#") {
				if title := strings.TrimSpace(utils.StripTags(strings.TrimLeft(line, "#"))); title != "" {
					doc.DocumentName = title
				}
				break
			}
		}
		if err := enc.Encode(&doc); err != nil {
			return err
		}
	}
	if _, err := spool.Seek(0, 0); err != nil {
		return err
	}
	dec := gob.NewDecoder(spool)
	project := *book
	project.DocCount = len(entries)
	project.BookName = utils.StripTags(project.BookName)
	err = withCommittedTx(orm.NewOrm(), func(tx orm.TxOrmer) error {
		if _, err := tx.Insert(&project); err != nil {
			return err
		}
		owner := &Relationship{BookId: project.BookId, MemberId: project.MemberId, RoleId: conf.BookFounder}
		if _, err := tx.Insert(owner); err != nil {
			return err
		}
		ids := map[string]int{}
		order := map[int]int{}
		for _, entry := range entries {
			var prepared body
			if err := dec.Decode(&prepared); err != nil {
				return err
			}
			doc := NewDocument()
			doc.MemberId, doc.BookId = project.MemberId, project.BookId
			doc.Identify = entry.identify
			doc.ParentId = ids[entry.parent]
			order[doc.ParentId]++
			doc.OrderSort = order[doc.ParentId]
			doc.Version = time.Now().Unix()
			doc.Markdown, doc.Content, doc.DocumentName = prepared.Markdown, prepared.Content, prepared.DocumentName
			if _, err := tx.Insert(doc); err != nil {
				return err
			}
			ids[entry.name] = doc.DocumentId
		}
		return nil
	})
	if err != nil {
		return err
	}
	*book = project
	book.ReleaseContent(book.BookId, lang)
	return nil
}

func (book *Book) ImportWordBook(docxPath string, lang string) error {
	md, discard, err := utils.PrepareDocx(docxPath, false)
	if err != nil {
		return err
	}
	entry := &importEntry{identify: book.Identify + "-1", title: book.BookName}
	err = book.commitImport([]*importEntry{entry}, func(*importEntry) (string, error) { return md, nil }, lang)
	if err != nil {
		discard()
	}
	return err
}

var unsafeImportID = regexp.MustCompile(`[^\p{L}\p{N}_.-]+`)

// Allocate in WalkDir order and reserve identifiers case-insensitively for
// both SQL collations and archives unpacked on Windows.
func importIdentify(name string, used map[string]bool) string {
	name = filepath.ToSlash(name)
	id := unsafeImportID.ReplaceAllString(name, "-")
	if id[0] < 'a' || id[0] > 'z' {
		id = "import-" + id
	}
	ext := filepath.Ext(id)
	if !strings.EqualFold(ext, ".md") && !strings.EqualFold(ext, ".markdown") {
		ext = ""
	}
	stem := []rune(strings.TrimSuffix(id, ext))
	for attempt := 0; len([]rune(id)) > 100 || used[strings.ToLower(id)]; attempt++ {
		sum := sha256.Sum256([]byte(fmt.Sprintf("%s:%d", name, attempt)))
		suffix := fmt.Sprintf("-%x%s", sum[:6], ext)
		id = string(stem[:min(len(stem), 100-len(suffix))]) + suffix
	}
	used[strings.ToLower(id)] = true
	return id
}

func archiveEntries(root string) ([]*importEntry, map[string]string, error) {
	var entries []*importEntry
	dirs := map[string]*importEntry{}
	used := map[string]bool{}
	links := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		ext := filepath.Ext(path)
		if d.IsDir() || (!strings.EqualFold(ext, ".md") && !strings.EqualFold(ext, ".markdown")) {
			return nil
		}
		name, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		parent := "."
		parts := strings.Split(filepath.Dir(name), string(filepath.Separator))
		for _, part := range parts {
			if part == "." {
				continue
			}
			key := filepath.Join(parent, part)
			if dirs[key] == nil {
				entry := &importEntry{name: key, parent: parent, identify: importIdentify(key, used), title: part}
				dirs[key] = entry
				entries = append(entries, entry)
			}
			parent = key
		}
		entry := dirs[parent]
		if entry == nil || entry.source != "" || !strings.EqualFold(d.Name(), "README.md") {
			entry = &importEntry{name: name, parent: parent, identify: importIdentify(name, used), title: strings.TrimSuffix(d.Name(), ext)}
			entries = append(entries, entry)
		}
		entry.source = name
		links[name] = entry.identify
		return nil
	})
	return entries, links, err
}

// Rewrite only the destination. Labels, escaped punctuation, titles and
// references we do not recognize must survive a Markdown round trip verbatim.
// Match delimiters independently so linked images have two destinations.
// Accept unescaped spaces from older archives as well as quoted titles.
var archiveLink = regexp.MustCompile(`\\.|!?\[|\](?:\([ \t]*(<[^>\r\n]+>|(?:\\.|[^()\\\r\n]|\([^()\r\n]*\))+?)(?:[ \t]+(?:"(?:\\.|[^"\\\r\n])*"|'[^'\r\n]*'))?[ \t]*\))?|[\r\n]`)

func rewriteArchiveLinks(md string, rewrite func(image bool, destination string) string) string {
	var images []bool
	var out strings.Builder
	last := 0
	for offset := 0; offset < len(md); {
		loc := archiveLink.FindStringSubmatchIndex(md[offset:])
		if loc == nil {
			break
		}
		ch := md[offset+loc[0]]
		start, end := offset+loc[2], offset+loc[3]
		offset += loc[1]
		switch ch {
		case '[', '!':
			images = append(images, ch == '!')
		case '\r', '\n':
			images = images[:0]
		case ']':
			if len(images) == 0 {
				continue
			}
			image := images[len(images)-1]
			images = images[:len(images)-1]
			if loc[2] < 0 {
				continue
			}
			if md[start] == '<' && md[end-1] == '>' {
				start++
				end--
			}
			raw := md[start:end]
			dest := strings.ReplaceAll(strings.ReplaceAll(raw, `\(`, "("), `\)`, ")")
			if target := rewrite(image, dest); target != dest {
				out.WriteString(md[last:start])
				out.WriteString(target)
				last = end
			}
		}
	}
	if last == 0 {
		return md
	}
	out.WriteString(md[last:])
	return out.String()
}

func archiveMediaURL(path string, image bool) string {
	if image {
		return conf.URLForWithCdnImage(path)
	}
	return strings.TrimRight(web.AppConfig.DefaultString("baseurl", ""), "/") + path
}

func escapedArchivePath(name string) string {
	path := (&url.URL{Path: filepath.ToSlash(name)}).EscapedPath()
	return strings.ReplaceAll(strings.ReplaceAll(path, "(", "%28"), ")", "%29")
}

func archiveURLSuffix(u *url.URL) string {
	var suffix string
	if u.RawQuery != "" || u.ForceQuery {
		suffix = "?" + u.RawQuery
	}
	if u.Fragment != "" {
		suffix += "#" + u.EscapedFragment()
	}
	return suffix
}

func (book *Book) ImportBook(zipPath, lang string) error {
	root, err := os.MkdirTemp("", "mindoc-archive-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	if err := ziptil.Unzip(zipPath, root); err != nil {
		return err
	}
	children, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	if len(children) == 1 && children[0].IsDir() {
		root = filepath.Join(root, children[0].Name())
	}
	entries, links, err := archiveEntries(root)
	if err != nil {
		return err
	}
	var mediaDir string
	copied := map[string]string{}
	read := func(entry *importEntry) (string, error) {
		if entry.source == "" {
			return "", nil
		}
		md, err := filetil.ReadFileAndIgnoreUTF8BOM(filepath.Join(root, entry.source))
		if err != nil {
			return "", err
		}
		// Resolve against the extracted tree. External URLs stay in the Markdown.
		body := rewriteArchiveLinks(string(md), func(image bool, link string) string {
			if err != nil {
				return link
			}
			u, parseErr := url.Parse(strings.ReplaceAll(link, "\\", "/"))
			if parseErr != nil || u.IsAbs() || u.Host != "" || u.Path == "" || strings.Contains(u.Path, "\\") {
				return link
			}
			name := filepath.Join(filepath.Dir(entry.source), filepath.FromSlash(u.Path))
			if strings.HasPrefix(u.Path, "/") {
				name = filepath.FromSlash(strings.TrimPrefix(u.Path, "/"))
			}
			name = filepath.Clean(name)
			if !filepath.IsLocal(name) {
				return link
			}
			target := copied[name]
			if id := links[name]; id != "" {
				return conf.URLFor("DocumentController.Read", ":key", book.Identify, ":id", id) + archiveURLSuffix(u)
			}
			if target == "" {
				src := filepath.Join(root, name)
				info, statErr := os.Stat(src)
				if statErr != nil || !info.Mode().IsRegular() || !conf.IsAllowUploadFileExt(filepath.Ext(name)) {
					return link
				}
				if mediaDir == "" {
					base := filepath.Join(conf.WorkingDirectory, "uploads", time.Now().Format("200601"))
					if err = os.MkdirAll(base, 0755); err != nil {
						return link
					}
					if mediaDir, err = os.MkdirTemp(base, "import-"); err != nil {
						return link
					}
					if err = os.Chmod(mediaDir, 0755); err != nil {
						return link
					}
				}
				dst := filepath.Join(mediaDir, name)
				if err = filetil.CopyFile(src, dst); err != nil {
					return link
				}
				rel, relErr := filepath.Rel(conf.WorkingDirectory, dst)
				if relErr != nil {
					err = relErr
					return link
				}
				target = escapedArchivePath("/" + filepath.ToSlash(rel))
				copied[name] = target
			}
			return archiveMediaURL(target, image) + archiveURLSuffix(u)
		})
		return body, err
	}
	err = book.commitImport(entries, read, lang)
	if err != nil && mediaDir != "" {
		os.RemoveAll(mediaDir)
	}
	return err
}
