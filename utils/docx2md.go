// https://github.com/mattn/docx2md
// License MIT
package utils

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"errors"
	_ "flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	_ "runtime"
	"strconv"
	"strings"

	"github.com/mattn/go-runewidth"
)

// Relationship is
type Relationship struct {
	Text       string `xml:",chardata"`
	ID         string `xml:"Id,attr"`
	Type       string `xml:"Type,attr"`
	Target     string `xml:"Target,attr"`
	TargetMode string `xml:"TargetMode,attr"`
}

// Relationships is
type Relationships struct {
	XMLName      xml.Name       `xml:"Relationships"`
	Text         string         `xml:",chardata"`
	Xmlns        string         `xml:"xmlns,attr"`
	Relationship []Relationship `xml:"Relationship"`
}

// TextVal is
type TextVal struct {
	Text string `xml:",chardata"`
	Val  string `xml:"val,attr"`
}

// NumberingLvl is
type NumberingLvl struct {
	Text      string  `xml:",chardata"`
	Ilvl      string  `xml:"ilvl,attr"`
	Tplc      string  `xml:"tplc,attr"`
	Tentative string  `xml:"tentative,attr"`
	Start     TextVal `xml:"start"`
	NumFmt    TextVal `xml:"numFmt"`
	LvlText   TextVal `xml:"lvlText"`
	LvlJc     TextVal `xml:"lvlJc"`
	PPr       struct {
		Text string `xml:",chardata"`
		Ind  struct {
			Text    string `xml:",chardata"`
			Left    string `xml:"left,attr"`
			Hanging string `xml:"hanging,attr"`
		} `xml:"ind"`
	} `xml:"pPr"`
	RPr struct {
		Text string `xml:",chardata"`
		U    struct {
			Text string `xml:",chardata"`
			Val  string `xml:"val,attr"`
		} `xml:"u"`
		RFonts struct {
			Text string `xml:",chardata"`
			Hint string `xml:"hint,attr"`
		} `xml:"rFonts"`
	} `xml:"rPr"`
}

// Numbering is
type Numbering struct {
	XMLName     xml.Name `xml:"numbering"`
	Text        string   `xml:",chardata"`
	Wpc         string   `xml:"wpc,attr"`
	Cx          string   `xml:"cx,attr"`
	Cx1         string   `xml:"cx1,attr"`
	Mc          string   `xml:"mc,attr"`
	O           string   `xml:"o,attr"`
	R           string   `xml:"r,attr"`
	M           string   `xml:"m,attr"`
	V           string   `xml:"v,attr"`
	Wp14        string   `xml:"wp14,attr"`
	Wp          string   `xml:"wp,attr"`
	W10         string   `xml:"w10,attr"`
	W           string   `xml:"w,attr"`
	W14         string   `xml:"w14,attr"`
	W15         string   `xml:"w15,attr"`
	W16se       string   `xml:"w16se,attr"`
	Wpg         string   `xml:"wpg,attr"`
	Wpi         string   `xml:"wpi,attr"`
	Wne         string   `xml:"wne,attr"`
	Wps         string   `xml:"wps,attr"`
	Ignorable   string   `xml:"Ignorable,attr"`
	AbstractNum []struct {
		Text                       string         `xml:",chardata"`
		AbstractNumID              string         `xml:"abstractNumId,attr"`
		RestartNumberingAfterBreak string         `xml:"restartNumberingAfterBreak,attr"`
		Nsid                       TextVal        `xml:"nsid"`
		MultiLevelType             TextVal        `xml:"multiLevelType"`
		Tmpl                       TextVal        `xml:"tmpl"`
		Lvl                        []NumberingLvl `xml:"lvl"`
	} `xml:"abstractNum"`
	Num []struct {
		Text          string  `xml:",chardata"`
		NumID         string  `xml:"numId,attr"`
		AbstractNumID TextVal `xml:"abstractNumId"`
	} `xml:"num"`
}

type file struct {
	rels       map[string]Relationship
	num        Numbering
	r          *zip.ReadCloser
	embed      bool
	list       map[string]int
	mediaDir   string
	remaining  int64
	mediaCount int
	media      map[string]string
	tableBytes int64
}

// Node is
type Node struct {
	XMLName xml.Name
	Attrs   []xml.Attr `xml:"-"`
	Content []byte     `xml:"-"`
	Nodes   []Node     `xml:",any"`
}

// UnmarshalXML is
func (n *Node) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	n.Attrs = start.Attr
	// Only text nodes need the original escaped XML. Copying every subtree
	// multiplies the document size by its nesting depth.
	if start.Name.Local == "t" {
		var text struct {
			Raw []byte `xml:",innerxml"`
		}
		n.XMLName = start.Name
		if err := d.DecodeElement(&text, &start); err != nil {
			return err
		}
		n.Content = text.Raw
		return nil
	}
	type node Node

	return d.DecodeElement((*node)(n), &start)
}

func escape(s, set string) string {
	replacer := []string{}
	for _, r := range []rune(set) {
		rs := string(r)
		replacer = append(replacer, rs, `\`+rs)
	}
	return strings.NewReplacer(replacer...).Replace(s)
}

const (
	docxXMLLimit   = 16 << 20
	docxMediaLimit = 32 << 20
	docxTotalLimit = 128 << 20
)

var errDocxLimit = errors.New("DOCX exceeds import limits")

func (zf *file) copyPart(f *zip.File, dst io.Writer, limit int64) error {
	limit = min(limit, zf.remaining)
	if f.UncompressedSize64 > uint64(limit) {
		return errDocxLimit
	}
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	n, err := io.Copy(dst, io.LimitReader(rc, limit+1))
	if n > limit {
		return errDocxLimit
	}
	zf.remaining -= n
	return err
}

func (zf *file) extract(rel *Relationship, w io.Writer) error {
	if rel.TargetMode == "External" {
		return nil
	}
	if !fs.ValidPath(rel.Target) || strings.ContainsAny(rel.Target, "\\:") {
		return errors.New("invalid DOCX media path")
	}
	if name, ok := zf.media[rel.Target]; ok {
		_, err := fmt.Fprintf(w, "![](/%s)", name)
		return err
	}
	for _, f := range zf.r.File {
		if f.Name != "word/"+rel.Target {
			continue
		}
		zf.mediaCount++
		if zf.mediaCount > 4096 {
			return errDocxLimit
		}
		if zf.embed {
			var buf bytes.Buffer
			if err := zf.copyPart(f, &buf, docxMediaLimit); err != nil {
				return err
			}
			_, err := fmt.Fprintf(w, "![](data:image/png;base64,%s)", base64.StdEncoding.EncodeToString(buf.Bytes()))
			return err
		}
		if zf.mediaDir == "" {
			if err := os.MkdirAll("uploads", 0755); err != nil {
				return err
			}
			dir, err := os.MkdirTemp("uploads", "docx-")
			if err != nil {
				return err
			}
			zf.mediaDir = dir
		}
		// Never use an archive-supplied path as an output filename.
		ext := strings.ToLower(path.Ext(rel.Target))
		switch ext {
		case ".jpg", ".jpeg", ".png", ".gif", ".bmp", ".webp", ".avif", ".tif", ".tiff", ".wmf", ".emf":
		default:
			ext = ".bin"
		}
		name := filepath.Join(zf.mediaDir, strconv.Itoa(zf.mediaCount)+ext)
		out, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err != nil {
			return err
		}
		err = zf.copyPart(f, out, docxMediaLimit)
		closeErr := out.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		zf.media[rel.Target] = filepath.ToSlash(name)
		_, err = fmt.Fprintf(w, "![](/%s)", zf.media[rel.Target])
		return err
	}
	return nil
}

func attr(attrs []xml.Attr, name string) (string, bool) {
	for _, attr := range attrs {
		if attr.Name.Local == name {
			return attr.Value, true
		}
	}
	return "", false
}

func (zf *file) walk(node *Node, w *bytes.Buffer) error {
	switch node.XMLName.Local {
	case "hyperlink":
		fmt.Fprint(w, "[")
		var cbuf bytes.Buffer
		for _, n := range node.Nodes {
			if err := zf.walk(&n, &cbuf); err != nil {
				return err
			}
		}
		fmt.Fprint(w, escape(cbuf.String(), "[]"))
		fmt.Fprint(w, "]")

		fmt.Fprint(w, "(")
		if id, ok := attr(node.Attrs, "id"); ok {
			if rel, ok := zf.rels[id]; ok {
				fmt.Fprint(w, escape(rel.Target, "()"))
			}
		}
		fmt.Fprint(w, ")")
	case "t":
		fmt.Fprint(w, string(node.Content))
	case "pPr":
		code := false
		for _, n := range node.Nodes {
			switch n.XMLName.Local {
			case "ind":
				if left, ok := attr(n.Attrs, "left"); ok {
					if i, err := strconv.Atoi(left); err == nil && i > 0 {
						if i/360 > 256 {
							return errDocxLimit
						}
						fmt.Fprint(w, strings.Repeat("  ", i/360))
					}
				}
			case "pStyle":
				if val, ok := attr(n.Attrs, "val"); ok {
					if val == "Code" {
						code = true
					} else if level, err := strconv.Atoi(strings.TrimPrefix(val, "Heading")); err == nil && level >= 1 && level <= 6 {
						// Numeric style IDs are not necessarily heading levels.
						fmt.Fprint(w, strings.Repeat("#", level)+" ")
					}
				}
			case "numPr":
				numID := ""
				ilvl := ""
				numFmt := ""
				start := 1
				ind := 0
				for _, nn := range n.Nodes {
					if nn.XMLName.Local == "numId" {
						if val, ok := attr(nn.Attrs, "val"); ok {
							numID = val
						}
					}
					if nn.XMLName.Local == "ilvl" {
						if val, ok := attr(nn.Attrs, "val"); ok {
							ilvl = val
						}
					}
				}
				for _, num := range zf.num.Num {
					if numID != num.NumID {
						continue
					}
					for _, abnum := range zf.num.AbstractNum {
						if abnum.AbstractNumID != num.AbstractNumID.Val {
							continue
						}
						for _, ablvl := range abnum.Lvl {
							if ablvl.Ilvl != ilvl {
								continue
							}
							if i, err := strconv.Atoi(ablvl.Start.Val); err == nil {
								start = i
							}
							if i, err := strconv.Atoi(ablvl.PPr.Ind.Left); err == nil {
								ind = max(0, i/360)
								if ind > 256 {
									return errDocxLimit
								}
							}
							numFmt = ablvl.NumFmt.Val
							break
						}
						break
					}
					break
				}

				fmt.Fprint(w, strings.Repeat("  ", ind))
				switch numFmt {
				case "decimal", "aiueoFullWidth":
					key := fmt.Sprintf("%s:%d", numID, ind)
					cur, ok := zf.list[key]
					if !ok {
						zf.list[key] = start
					} else {
						zf.list[key] = cur + 1
					}
					fmt.Fprintf(w, "%d. ", zf.list[key])
				case "bullet":
					fmt.Fprint(w, "* ")
				}
			}
		}
		if code {
			fmt.Fprint(w, "`")
		}
		for _, n := range node.Nodes {
			if err := zf.walk(&n, w); err != nil {
				return err
			}
		}
		if code {
			fmt.Fprint(w, "`")
		}
	case "tbl":
		var rows [][]string
		for _, tr := range node.Nodes {
			if tr.XMLName.Local != "tr" {
				continue
			}
			var cols []string
			for _, tc := range tr.Nodes {
				if tc.XMLName.Local != "tc" {
					continue
				}
				var cbuf bytes.Buffer
				if err := zf.walk(&tc, &cbuf); err != nil {
					return err
				}
				zf.tableBytes += int64(cbuf.Len())
				if zf.tableBytes > docxTotalLimit {
					return errDocxLimit
				}
				cols = append(cols, strings.Replace(cbuf.String(), "\n", "", -1))
			}
			rows = append(rows, cols)
		}
		maxcol := 0
		for _, cols := range rows {
			if len(cols) > maxcol {
				maxcol = len(cols)
			}
		}
		if maxcol*len(rows) > 1000000 {
			return errDocxLimit
		}
		widths := make([]int, maxcol)
		for _, row := range rows {
			for i := 0; i < maxcol; i++ {
				if i < len(row) {
					width := runewidth.StringWidth(row[i])
					if widths[i] < width {
						widths[i] = width
					}
				}
			}
		}
		rowWidth := maxcol + 2
		for _, width := range widths {
			rowWidth += width
		}
		if int64(rowWidth)*int64(len(rows)+2) > int64(docxTotalLimit-w.Len()) {
			return errDocxLimit
		}
		for i, row := range rows {
			if i == 0 {
				for j := 0; j < maxcol; j++ {
					fmt.Fprint(w, "|")
					fmt.Fprint(w, strings.Repeat(" ", widths[j]))
				}
				fmt.Fprint(w, "|\n")
				for j := 0; j < maxcol; j++ {
					fmt.Fprint(w, "|")
					fmt.Fprint(w, strings.Repeat("-", widths[j]))
				}
				fmt.Fprint(w, "|\n")
			}
			for j := 0; j < maxcol; j++ {
				fmt.Fprint(w, "|")
				if j < len(row) {
					width := runewidth.StringWidth(row[j])
					fmt.Fprint(w, escape(row[j], "|"))
					fmt.Fprint(w, strings.Repeat(" ", widths[j]-width))
				} else {
					fmt.Fprint(w, strings.Repeat(" ", widths[j]))
				}
			}
			fmt.Fprint(w, "|\n")
			if w.Len() > docxTotalLimit {
				return errDocxLimit
			}
		}
		fmt.Fprint(w, "\n")
	case "r":
		bold := false
		italic := false
		strike := false
		for _, n := range node.Nodes {
			if n.XMLName.Local != "rPr" {
				continue
			}
			for _, nn := range n.Nodes {
				switch nn.XMLName.Local {
				case "b":
					bold = true
				case "i":
					italic = true
				case "strike":
					strike = true
				}
			}
		}
		if strike {
			fmt.Fprint(w, "~~")
		}
		if bold {
			fmt.Fprint(w, "**")
		}
		if italic {
			fmt.Fprint(w, "*")
		}
		var cbuf bytes.Buffer
		for _, n := range node.Nodes {
			if err := zf.walk(&n, &cbuf); err != nil {
				return err
			}
		}
		fmt.Fprint(w, escape(cbuf.String(), `*~\`))
		if italic {
			fmt.Fprint(w, "*")
		}
		if bold {
			fmt.Fprint(w, "**")
		}
		if strike {
			fmt.Fprint(w, "~~")
		}
	case "p":
		for _, n := range node.Nodes {
			if err := zf.walk(&n, w); err != nil {
				return err
			}
		}
		fmt.Fprintln(w)
	case "blip":
		if id, ok := attr(node.Attrs, "embed"); ok {
			if rel, ok := zf.rels[id]; ok {
				if err := zf.extract(&rel, w); err != nil {
					return err
				}
			}
		}
	case "Fallback":
	case "txbxContent":
		var cbuf bytes.Buffer
		for _, n := range node.Nodes {
			if err := zf.walk(&n, &cbuf); err != nil {
				return err
			}
		}
		fmt.Fprintln(w, "\n```\n"+cbuf.String()+"```")
	default:
		for _, n := range node.Nodes {
			if err := zf.walk(&n, w); err != nil {
				return err
			}
		}
	}

	if w.Len() > docxTotalLimit {
		return errDocxLimit
	}
	return nil
}

func (zf *file) readXML(f *zip.File, dst any) error {
	var buf bytes.Buffer
	if err := zf.copyPart(f, &buf, docxXMLLimit); err != nil {
		return err
	}
	// Bound the object tree before allocating nodes in xml.Unmarshal.
	d := xml.NewDecoder(bytes.NewReader(buf.Bytes()))
	depth, nodes := 0, 0
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		switch tok.(type) {
		case xml.StartElement:
			depth++
			nodes++
			if depth > 128 || nodes > 300000 {
				return errDocxLimit
			}
		case xml.EndElement:
			depth--
		}
	}
	return xml.Unmarshal(buf.Bytes(), dst)
}

func findFile(files []*zip.File, target string) *zip.File {
	for _, f := range files {
		if ok, _ := path.Match(target, f.Name); ok {
			return f
		}
	}
	return nil
}

func Docx2md(arg string, embed bool) (string, error) {
	markdown, _, err := PrepareDocx(arg, embed)
	return markdown, err
}

// PrepareDocx returns a cleanup function for callers that fail to persist the converted document.
func PrepareDocx(arg string, embed bool) (string, func(), error) {
	zf := &file{embed: embed, list: make(map[string]int), media: make(map[string]string), remaining: docxTotalLimit}
	markdown, err := zf.convert(arg)
	dir := zf.mediaDir
	discard := func() {
		if dir != "" {
			os.RemoveAll(dir)
		}
	}
	if err != nil {
		discard()
		return "", nil, err
	}
	return markdown, discard, nil
}

func (zf *file) convert(arg string) (string, error) {
	if !strings.EqualFold(filepath.Ext(arg), ".docx") {
		return "", errors.New("expected .docx")
	}
	r, err := zip.OpenReader(arg)
	if err != nil {
		return "", err
	}
	defer r.Close()
	if len(r.File) > 10000 {
		return "", errDocxLimit
	}
	zf.r = r
	for _, f := range r.File {
		switch f.Name {
		case "word/_rels/document.xml.rels":
			var rels Relationships
			err = zf.readXML(f, &rels)
			zf.rels = make(map[string]Relationship, len(rels.Relationship))
			for _, rel := range rels.Relationship {
				zf.rels[rel.ID] = rel
			}
		case "word/numbering.xml":
			err = zf.readXML(f, &zf.num)
		}
		if err != nil {
			return "", err
		}
	}
	f := findFile(r.File, "word/document*.xml")
	if f == nil {
		return "", errors.New("incorrect document")
	}
	var node Node
	if err := zf.readXML(f, &node); err != nil {
		return "", err
	}
	var buf bytes.Buffer
	err = zf.walk(&node, &buf)
	if err == nil && zf.mediaDir != "" {
		// Make completed images readable by a separate static file server.
		err = os.Chmod(zf.mediaDir, 0755)
	}
	if err != nil {
		return "", err
	}
	return buf.String(), nil
}
