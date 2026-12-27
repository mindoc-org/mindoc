package models

import (
	"bytes"
	"fmt"
	"html"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"encoding/json"

	"github.com/PuerkitoBio/goquery"
	"github.com/beego/beego/v2/client/orm"
	"github.com/beego/beego/v2/core/logs"
	"github.com/beego/beego/v2/server/web"
	"github.com/beego/i18n"
	"github.com/mindoc-org/mindoc/conf"
	"github.com/mindoc-org/mindoc/converter"
	"github.com/mindoc-org/mindoc/utils"
	"github.com/mindoc-org/mindoc/utils/filetil"
	"github.com/mindoc-org/mindoc/utils/gopool"
	"github.com/mindoc-org/mindoc/utils/requests"
	"github.com/mindoc-org/mindoc/utils/ziptil"
	"github.com/russross/blackfriday/v2"
)

var (
	exportMu                 sync.Mutex
	exportJobs               = make(map[int]*exportJob)
	exportLimitWorkerChannel = gopool.NewChannelPool(conf.GetExportLimitNum(), conf.GetExportQueueLimitNum())
)

type BookResult struct {
	BookId         int       `json:"book_id"`
	BookName       string    `json:"book_name"`
	ItemId         int       `json:"item_id"`
	ItemName       string    `json:"item_name"`
	Identify       string    `json:"identify"`
	OrderIndex     int       `json:"order_index"`
	Description    string    `json:"description"`
	Publisher      string    `json:"publisher"`
	PrivatelyOwned int       `json:"privately_owned"`
	PrivateToken   string    `json:"private_token"`
	BookPassword   string    `json:"book_password"`
	DocCount       int       `json:"doc_count"`
	CommentStatus  string    `json:"comment_status"`
	CommentCount   int       `json:"comment_count"`
	CreateTime     time.Time `json:"create_time"`
	CreateName     string    `json:"create_name"`
	RealName       string    `json:"real_name"`
	ModifyTime     time.Time `json:"modify_time"`
	Cover          string    `json:"cover"`
	Theme          string    `json:"theme"`
	Label          string    `json:"label"`
	MemberId       int       `json:"member_id"`
	Editor         string    `json:"editor"`
	AutoRelease    bool      `json:"auto_release"`
	HistoryCount   int       `json:"history_count"`

	//RelationshipId     int           `json:"relationship_id"`
	//TeamRelationshipId int           `json:"team_relationship_id"`
	RoleId             conf.BookRole `json:"role_id"`
	RoleName           string        `json:"role_name"`
	Status             int           `json:"status"`
	IsEnableShare      bool          `json:"is_enable_share"`
	IsUseFirstDocument bool          `json:"is_use_first_document"`

	LastModifyText   string `json:"last_modify_text"`
	IsDisplayComment bool   `json:"is_display_comment"`
	IsDownload       bool   `json:"is_download"`
	AutoSave         bool   `json:"auto_save"`
	PrintState       bool   `json:"print_state"`
	Lang             string
}

func NewBookResult() *BookResult {
	return &BookResult{}
}

func (m *BookResult) String() string {
	ret, err := json.Marshal(*m)

	if err != nil {
		return ""
	}
	return string(ret)
}

func (m *BookResult) SetLang(lang string) *BookResult {
	m.Lang = lang
	return m
}

// 根据项目标识查询项目以及指定用户权限的信息.
func (m *BookResult) FindByIdentify(identify string, memberId int) (*BookResult, error) {
	if identify == "" || memberId <= 0 {
		return m, ErrInvalidParameter
	}
	o := orm.NewOrm()

	var book Book

	err := NewBook().QueryTable().Filter("identify", identify).One(&book)

	if err != nil {
		logs.Error("获取项目失败 ->", err)
		return m, err
	}

	roleId, err := NewBook().FindForRoleId(book.BookId, memberId)

	if err != nil {
		return m, ErrPermissionDenied
	}
	var relationship2 Relationship

	//查找项目创始人
	err = NewRelationship().QueryTable().Filter("book_id", book.BookId).Filter("role_id", 0).One(&relationship2)

	if err != nil {
		logs.Error("根据项目标识查询项目以及指定用户权限的信息 -> ", err)
		return m, ErrPermissionDenied
	}

	member, err := NewMember().Find(relationship2.MemberId)
	if err != nil {
		return m, err
	}

	m.ToBookResult(book)
	m.RoleId = roleId
	m.MemberId = memberId
	m.CreateName = member.Account

	if member.RealName != "" {
		m.RealName = member.RealName
	}

	if m.RoleId == conf.BookFounder {
		m.RoleName = i18n.Tr(m.Lang, "common.creator")
	} else if m.RoleId == conf.BookAdmin {
		m.RoleName = i18n.Tr(m.Lang, "common.administrator")
	} else if m.RoleId == conf.BookEditor {
		m.RoleName = i18n.Tr(m.Lang, "common.editor")
	} else if m.RoleId == conf.BookObserver {
		m.RoleName = i18n.Tr(m.Lang, "common.observer")
	}

	doc := NewDocument()

	err = o.QueryTable(doc).Filter("book_id", book.BookId).OrderBy("modify_time").One(doc)

	if err == nil {
		member2 := NewMember()
		member2.Find(doc.ModifyAt)

		m.LastModifyText = member2.Account + " 于 " + doc.ModifyTime.Local().Format("2006-01-02 15:04:05")
	}

	return m, nil
}

func (m *BookResult) FindToPager(pageIndex, pageSize int) (books []*BookResult, totalCount int, err error) {
	o := orm.NewOrm()

	count, err := o.QueryTable(NewBook()).Count()

	if err != nil {
		return
	}
	totalCount = int(count)

	sql := `SELECT
			book.*,rel.relationship_id,rel.role_id,m.account AS create_name,m.real_name
		FROM ` + siteTable("books") + ` AS book
			LEFT JOIN ` + siteTable("relationship") + ` AS rel ON rel.book_id = book.book_id AND rel.role_id = 0
			LEFT JOIN ` + siteTable("members") + ` AS m ON rel.member_id = m.member_id
		ORDER BY book.order_index DESC ,book.book_id DESC  limit ? offset ?`

	offset := (pageIndex - 1) * pageSize

	_, err = o.Raw(sql, pageSize, offset).QueryRows(&books)

	return
}

// 实体转换
func (m *BookResult) ToBookResult(book Book) *BookResult {

	m.BookId = book.BookId
	m.BookName = book.BookName
	m.Identify = book.Identify
	m.OrderIndex = book.OrderIndex
	m.Description = strings.Replace(book.Description, "\r\n", "<br/>", -1)
	m.PrivatelyOwned = book.PrivatelyOwned
	m.PrivateToken = book.PrivateToken
	m.BookPassword = book.BookPassword
	m.DocCount = book.DocCount
	m.CommentStatus = book.CommentStatus
	m.CommentCount = book.CommentCount
	m.CreateTime = book.CreateTime
	m.ModifyTime = book.ModifyTime
	m.Cover = book.Cover
	m.Label = book.Label
	m.Status = book.Status
	m.Editor = book.Editor
	m.Theme = book.Theme
	m.AutoRelease = book.AutoRelease == 1
	m.IsEnableShare = book.IsEnableShare == 0
	m.IsUseFirstDocument = book.IsUseFirstDocument == 1
	m.Publisher = book.Publisher
	m.HistoryCount = book.HistoryCount
	m.IsDownload = book.IsDownload == 0
	m.AutoSave = book.AutoSave == 1
	m.PrintState = book.PrintSate == 1
	m.ItemId = book.ItemId
	m.RoleId = conf.BookRoleNoSpecific

	if book.Theme == "" {
		m.Theme = "default"
	}
	if book.Editor == "" {
		m.Editor = "markdown"
	}

	doc := NewDocument()

	o := orm.NewOrm()

	err := o.QueryTable(doc).Filter("book_id", book.BookId).OrderBy("modify_time").One(doc)

	if err == nil {
		member2 := NewMember()
		member2.Find(doc.ModifyAt)

		m.LastModifyText = member2.Account + " 于 " + doc.ModifyTime.Local().Format("2006-01-02 15:04:05")
	}

	if m.ItemId > 0 {
		if item, err := NewItemsets().First(m.ItemId); err == nil {
			m.ItemName = item.ItemName
		}
	}
	if m.CommentStatus == "closed" {
		m.IsDisplayComment = false
	} else if m.CommentStatus == "open" {
		m.IsDisplayComment = true
	} else if m.CommentStatus == "registered_only" {
		// todo
	} else if m.CommentStatus == "group_only" {
		// todo
	} else {
		m.IsDisplayComment = false
	}

	return m
}

type exportJob struct {
	bookID  int
	failure error
}

// 转换期间允许继续编辑，仅在最终替换文件时与失效操作互斥。
func (job *exportJob) publish(source, output string, names []string) error {
	stage, err := os.MkdirTemp(output, ".export-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for _, name := range names {
		if err := filetil.CopyFile(filepath.Join(source, name), filepath.Join(stage, name)); err != nil {
			return fmt.Errorf("复制导出文件 %s: %w", name, err)
		}
	}
	exportMu.Lock()
	defer exportMu.Unlock()
	if exportJobs[job.bookID] != job {
		return nil
	}
	for _, name := range names {
		if err := os.Rename(filepath.Join(stage, name), filepath.Join(output, name)); err != nil {
			return err
		}
	}
	return nil
}

// 后台转换
func BackgroundConvert(bookResult *BookResult) error {
	id := bookResult.BookId
	exportMu.Lock()
	if job := exportJobs[id]; job != nil && job.failure != nil {
		delete(exportJobs, id)
		exportMu.Unlock()
		return job.failure
	}
	exportMu.Unlock()
	if err := converter.CheckConvertCommand(); err != nil {
		logs.Error("检查转换程序失败 -> ", err)
		return err
	}
	err := exportLimitWorkerChannel.LoadOrStore(bookResult.Identify, func() {
		job := &exportJob{bookID: id}
		exportMu.Lock()
		exportJobs[id] = job
		exportMu.Unlock()
		_, err := bookResult.convert(job)
		exportMu.Lock()
		defer exportMu.Unlock()
		if exportJobs[id] != job {
			return
		}
		if err != nil {
			logs.Error("项目 %d 转换失败: %v", bookResult.BookId, err)
			job.failure = err
		} else {
			delete(exportJobs, id)
		}
	})

	if err != nil {

		logs.Error("将导出任务加入任务队列失败 -> ", err)
		return err
	}
	exportLimitWorkerChannel.Start()
	return nil
}

// 仅复制公开资源目录内的图片，避免把文档里的路径当成本地任意文件。
// Match configured origins and path segments, never a request Host or a
// hostname prefix. The resulting path still goes through OpenInRoot.
func siteImagePath(src string) (string, bool) {
	u, err := url.Parse(src)
	if err != nil || u.User != nil || !strings.HasPrefix(u.Path, "/") {
		return "", false
	}
	for _, key := range []string{"baseurl", "cdnimg"} {
		raw := web.AppConfig.DefaultString(key, "")
		if raw == "" {
			continue
		}
		base, err := url.Parse(raw)
		if err != nil || base.User != nil {
			continue
		}
		if u.IsAbs() || u.Host != "" {
			if (u.Scheme != "http" && u.Scheme != "https") || u.Scheme != base.Scheme || !strings.EqualFold(u.Host, base.Host) {
				continue
			}
		} else if key == "cdnimg" && base.Host != "" {
			continue
		}
		if rest, ok := strings.CutPrefix(u.Path, strings.TrimRight(base.Path, "/")+"/"); ok && (strings.HasPrefix(rest, "uploads/") || strings.HasPrefix(rest, "static/")) {
			return rest, true
		}
	}
	if u.Host == "" && !u.IsAbs() && (strings.HasPrefix(u.Path, "/uploads/") || strings.HasPrefix(u.Path, "/static/")) {
		return u.Path[1:], true
	}
	return "", false
}

func copyExportImage(src, dir string) (string, error) {
	name, ok := siteImagePath(src)
	if !ok {
		return "", os.ErrInvalid
	}
	return copySiteImage(name, dir)
}

func copySiteImage(name, dir string) (string, error) {
	root, relative, _ := strings.Cut(name, "/")
	if (root != "uploads" && root != "static") || !fs.ValidPath(relative) ||
		strings.Contains(relative, "\\") || !filetil.IsImageExt(relative) {
		return "", os.ErrInvalid
	}
	in, err := os.OpenInRoot(conf.AssetPath(root), relative)
	if err != nil {
		return "", err
	}
	defer in.Close()
	dst := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
		return "", err
	}
	out, err := os.Create(dst)
	if err != nil {
		return "", err
	}
	_, err = io.Copy(out, in)
	if closeErr := out.Close(); err != nil {
		return "", err
	} else if closeErr != nil {
		return "", closeErr
	}
	return dst, nil
}

func markdownImage(src, baseDir, dir string) string {
	dst, err := copyExportImage(src, baseDir)
	if err != nil {
		return src
	}
	rel, err := filepath.Rel(dir, dst)
	if err != nil {
		return src
	}
	return escapedArchivePath(rel)
}

func legacyMarkdown(release, baseDir, dir string) string {
	safe := utils.SafetyProcessor(release)
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(safe))
	if err != nil {
		return safe
	}
	doc.Find("img[src]").Each(func(_ int, img *goquery.Selection) {
		img.SetAttr("src", markdownImage(img.AttrOr("src", ""), baseDir, dir))
	})
	body, err := doc.Find("body").Html()
	if err != nil {
		return safe
	}
	return body
}

// 先在发布片段上处理图片和页脚，避免导出模板增加解析深度。
func exportBody(release, tempOutputPath string) (string, error) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(release))
	if err != nil {
		// 无法解析的旧版本与阅读页一样降级为文本，不阻断整本书。
		logs.Warn("导出正文按纯文本处理: %v", err)
		return html.EscapeString(release), nil
	}
	doc.Find("img").Each(func(i int, contentSelection *goquery.Selection) {
		if src, ok := contentSelection.Attr("src"); ok {
			images := filepath.Join(tempOutputPath, "Images")
			var dst string
			var err error
			if name, local := siteImagePath(src); local {
				dst, err = copySiteImage(name, images)
			} else if strings.HasPrefix(src, "data:image/") {
				return
			} else {
				dst, err = requests.DownloadImage(src, images)
			}
			if err != nil {
				// Do not pass an unresolved URL to the converter.
				contentSelection.RemoveAttr("src")
				return
			}
			rel, err := filepath.Rel(tempOutputPath, dst)
			if err != nil {
				contentSelection.RemoveAttr("src")
				return
			}
			dstSrcString := escapedArchivePath(rel)
			contentSelection.SetAttr("src", dstSrcString)
		}
	})
	//移除文档底部的更新信息
	if selection := doc.Find("div.wiki-bottom").First(); selection.Size() > 0 {
		selection.Remove()
	}

	return doc.Find("body").Html()
}

// 导出PDF、word等格式
func (m *BookResult) convert(job *exportJob) (ConvertBookResult, error) {

	convertBookResult := ConvertBookResult{}

	outputPath := filepath.Join(conf.GetExportOutputPath(), strconv.Itoa(m.BookId))
	viewPath := web.BConfig.WebConfig.ViewsPath

	pdfpath := filepath.Join(outputPath, "book.pdf")
	epubpath := filepath.Join(outputPath, "book.epub")
	mobipath := filepath.Join(outputPath, "book.mobi")
	docxpath := filepath.Join(outputPath, "book.docx")

	//先将转换的文件储存到临时目录
	sourceDir, err := os.MkdirTemp("", "mindoc-convert-")
	if err != nil {
		return convertBookResult, err
	}
	defer os.RemoveAll(sourceDir)
	tempOutputPath := filepath.Join(sourceDir, "source")

	if err := os.MkdirAll(outputPath, 0766); err != nil {
		return convertBookResult, err
	}
	if err := os.MkdirAll(tempOutputPath, 0766); err != nil {
		return convertBookResult, err
	}
	os.MkdirAll(filepath.Join(tempOutputPath, "Images"), 0755)

	if filetil.FileExists(pdfpath) && filetil.FileExists(epubpath) && filetil.FileExists(mobipath) && filetil.FileExists(docxpath) {
		convertBookResult.EpubPath = epubpath
		convertBookResult.MobiPath = mobipath
		convertBookResult.PDFPath = pdfpath
		convertBookResult.WordPath = docxpath
		return convertBookResult, nil
	}

	docs, err := NewDocument().FindListByBookId(m.BookId)
	if err != nil {
		return convertBookResult, err
	}

	tocList := make([]converter.Toc, 0)

	for _, item := range docs {
		if item.ParentId == 0 {
			toc := converter.Toc{
				Id:    item.DocumentId,
				Link:  strconv.Itoa(item.DocumentId) + ".html",
				Pid:   item.ParentId,
				Title: item.DocumentName,
			}

			tocList = append(tocList, toc)
		}
	}
	for _, item := range docs {
		if item.ParentId != 0 {
			toc := converter.Toc{
				Id:    item.DocumentId,
				Link:  strconv.Itoa(item.DocumentId) + ".html",
				Pid:   item.ParentId,
				Title: item.DocumentName,
			}
			tocList = append(tocList, toc)
		}
	}

	ebookConfig := converter.Config{
		Charset:      "utf-8",
		Cover:        m.Cover,
		Timestamp:    time.Now().Format("2006-01-02 15:04:05"),
		Description:  string(blackfriday.Run([]byte(m.Description))),
		Footer:       "<p style='color:#8E8E8E;font-size:12px;'>本文档使用 <a href='https://www.iminho.me' style='text-decoration:none;color:#1abc9c;font-weight:bold;'>MinDoc</a> 构建 <span style='float:right'>- _PAGENUM_ -</span></p>",
		Header:       "<p style='color:#8E8E8E;font-size:12px;'>_SECTION_</p>",
		Identifier:   "",
		Language:     "zh-CN",
		Creator:      m.CreateName,
		Publisher:    m.Publisher,
		Contributor:  m.Publisher,
		Title:        m.BookName,
		Format:       []string{"epub", "mobi", "pdf", "docx"},
		FontSize:     "14",
		PaperSize:    "a4",
		MarginLeft:   "72",
		MarginRight:  "72",
		MarginTop:    "72",
		MarginBottom: "72",
		Toc:          tocList,
		More:         []string{},
	}

	if m.Publisher != "" {
		ebookConfig.Footer = "<p style='color:#8E8E8E;font-size:12px;'>本文档由 <span style='text-decoration:none;color:#1abc9c;font-weight:bold;'>" + m.Publisher + "</span> 生成<span style='float:right'>- _PAGENUM_ -</span></p>"
	} else if web.AppConfig.DefaultString("publisher_def", "") != "" {
		defPub := web.AppConfig.DefaultString("publisher_def", "")
		ebookConfig.Footer = "<p style='color:#8E8E8E;font-size:12px;'>本文档由 <span style='text-decoration:none;color:#1abc9c;font-weight:bold;'>" + defPub + "</span> 生成<span style='float:right'>- _PAGENUM_ -</span></p>"
	}
	if m.RealName != "" {
		ebookConfig.Creator = m.RealName
	}

	if tempOutputPath, err = filepath.Abs(tempOutputPath); err != nil {
		logs.Error("导出目录配置错误：" + err.Error())
		return convertBookResult, err
	}

	for _, item := range docs {
		name := strconv.Itoa(item.DocumentId)
		fpath := filepath.Join(tempOutputPath, name+".html")
		item.Release, err = exportBody(item.Release, tempOutputPath)
		if err != nil {
			return convertBookResult, fmt.Errorf("处理导出文档 %d: %w", item.DocumentId, err)
		}
		var buf bytes.Buffer
		if err := web.ExecuteViewPathTemplate(&buf, "document/export.tpl", viewPath, map[string]interface{}{"Model": m, "Lists": item, "BaseUrl": conf.SiteURL()}); err != nil {
			return convertBookResult, err
		}
		if err := os.WriteFile(fpath, buf.Bytes(), 0644); err != nil {
			return convertBookResult, err
		}
	}

	if err := filetil.CopyFile(conf.AssetPath("static", "css", "kancloud.css"), filepath.Join(tempOutputPath, "styles", "css", "kancloud.css")); err != nil {
		logs.Error("复制CSS样式出错 -> static/css/kancloud.css", err)
	}
	if err := filetil.CopyFile(conf.AssetPath("static", "css", "export.css"), filepath.Join(tempOutputPath, "styles", "css", "export.css")); err != nil {
		logs.Error("复制CSS样式出错 -> static/css/export.css", err)
	}
	if err := filetil.CopyFile(conf.AssetPath("static", "editor.md", "css", "editormd.preview.css"), filepath.Join(tempOutputPath, "styles", "editor.md", "css", "editormd.preview.css")); err != nil {
		logs.Error("复制CSS样式出错 -> static/editor.md/css/editormd.preview.css", err)
	}

	if err := filetil.CopyFile(conf.AssetPath("static", "css", "markdown.preview.css"), filepath.Join(tempOutputPath, "styles", "css", "markdown.preview.css")); err != nil {
		logs.Error("复制CSS样式出错 -> static/css/markdown.preview.css", err)
	}
	if err := filetil.CopyFile(conf.AssetPath("static", "editor.md", "lib", "highlight", "styles", "github.css"), filepath.Join(tempOutputPath, "styles", "css", "github.css")); err != nil {
		logs.Error("复制CSS样式出错 -> static/editor.md/lib/highlight/styles/github.css", err)
	}

	if err := filetil.CopyDir(conf.AssetPath("static", "font-awesome"), filepath.Join(tempOutputPath, "styles", "font-awesome")); err != nil {
		logs.Error("复制CSS样式出错 -> static/font-awesome", err)
	}

	eBookConverter := &converter.Converter{
		BasePath:   tempOutputPath,
		OutputPath: filepath.Join(sourceDir, "output"),
		Config:     ebookConfig,
		Debug:      true,
		ProcessNum: conf.GetExportProcessNum(),
	}

	os.MkdirAll(eBookConverter.OutputPath, 0766)

	if err := eBookConverter.Convert(); err != nil {
		logs.Error("转换文件错误：" + m.BookName + " -> " + err.Error())
		return convertBookResult, err
	}
	logs.Info("文档转换完成：" + m.BookName)

	if err := job.publish(filepath.Join(eBookConverter.OutputPath, "output"), outputPath,
		[]string{"book.mobi", "book.pdf", "book.epub", "book.docx"}); err != nil {
		return convertBookResult, err
	}

	convertBookResult.MobiPath = mobipath
	convertBookResult.PDFPath = pdfpath
	convertBookResult.EpubPath = epubpath
	convertBookResult.WordPath = docxpath

	return convertBookResult, nil
}

// 导出Markdown原始文件
func (m *BookResult) ExportMarkdown(dir string, withDrafts bool, baseURL string) (string, error) {
	outputPath := filepath.Join(dir, "book.zip")
	tempOutputPath := filepath.Join(dir, "markdown")

	bookUrl := baseURL + web.URLFor("DocumentController.Index", ":key", m.Identify) + "/"

	err := exportMarkdown(m.BookId, tempOutputPath, bookUrl, withDrafts)

	if err != nil {
		return "", err
	}

	if err := ziptil.Compress(outputPath, tempOutputPath); err != nil {
		logs.Error("导出Markdown失败->", err)
		return "", err
	}
	return outputPath, nil
}

// Allocate the final filesystem names before writing any links. A leaf
// "guide" and "guide.md" have distinct identifiers but the same default path.
func archivePaths(docs []*Document) (map[int]string, map[string]int) {
	children := make(map[int][]*Document)
	byName := make(map[string]int)
	for _, doc := range docs {
		children[doc.ParentId] = append(children[doc.ParentId], doc)
		if doc.Identify != "" {
			byName[doc.Identify] = doc.DocumentId
		}
	}
	paths := make(map[int]string)
	var visit func(int, string)
	visit = func(parent int, dir string) {
		used := map[string]bool{}
		if parent == 0 {
			used["uploads"], used["static"] = true, true
		} else {
			used["readme.md"] = true
		}
		for _, doc := range children[parent] {
			id := doc.DocumentId
			folder := len(children[id]) > 0
			name := doc.Identify
			if name == "" && !folder {
				name = strings.TrimSpace(doc.DocumentName)
			}
			if !filepath.IsLocal(name) || strings.ContainsAny(name, "/\\") || name == "." || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
				name = strconv.Itoa(id)
			}
			ext := ""
			if !folder {
				ext = ".md"
				if doc.Identify != "" && (strings.HasSuffix(name, ".md") || strings.HasSuffix(name, ".markdown")) {
					ext = filepath.Ext(name)
					name = strings.TrimSuffix(name, ext)
				}
			}
			candidate := name + ext
			for n := 1; used[strings.ToLower(candidate)]; n++ {
				candidate = name + "-" + strconv.Itoa(id)
				if n > 1 {
					candidate += "-" + strconv.Itoa(n)
				}
				candidate += ext
			}
			used[strings.ToLower(candidate)] = true
			path := filepath.Join(dir, candidate)
			if folder {
				paths[id] = filepath.Join(path, "README.md")
				visit(id, path)
			} else {
				paths[id] = path
			}
		}
	}
	visit(0, "")
	return paths, byName
}

func exportMarkdown(bookId int, baseDir, bookUrl string, withDrafts bool) error {
	site, err := url.Parse(bookUrl)
	if err != nil {
		return err
	}
	o := orm.NewOrm()
	var docs []*Document
	_, err = o.QueryTable(NewDocument()).Filter("book_id", bookId).OrderBy("document_id").Limit(-1).
		All(&docs, "document_id", "identify", "parent_id", "document_name")
	if err != nil {
		return err
	}
	paths, byName := archivePaths(docs)
	cols := []string{"published_markdown", "release"}
	if withDrafts {
		cols = []string{"markdown"}
	}
	for _, doc := range docs {
		path := paths[doc.DocumentId]
		if path == "" {
			continue
		}
		docPath := filepath.Join(baseDir, path)
		dirPath := filepath.Dir(docPath)
		var body Document
		if err := o.QueryTable(NewDocument()).Filter("book_id", bookId).Filter("document_id", doc.DocumentId).One(&body, cols...); err != nil {
			return err
		}
		if err := os.MkdirAll(dirPath, 0700); err != nil {
			return err
		}
		markdown := body.PublishedMarkdown
		legacy := !withDrafts && markdown == "" && body.Release != ""
		if withDrafts {
			markdown = body.Markdown
		} else if legacy {
			// 旧版本没有发布源文快照，使用 Markdown 兼容的已发布 HTML。
			markdown = legacyMarkdown(body.Release, baseDir, dirPath)
		}
		//如果当前文档不为空
		if strings.TrimSpace(markdown) == "" {
			markdown = "# " + doc.DocumentName + "\n"
		} else if !legacy {
			markdown = rewriteArchiveLinks(markdown, func(image bool, original string) string {
				if image {
					return markdownImage(original, baseDir, dirPath)
				}
				// 同时识别旧版导入时的绝对地址和新版的站内路径。
				target, ok := strings.CutPrefix(original, bookUrl)
				if !ok {
					target, ok = strings.CutPrefix(original, site.EscapedPath())
					if !ok {
						return original
					}
				}
				u, err := url.Parse(target)
				if err != nil || u.Path == "" || u.IsAbs() || u.Host != "" {
					return original
				}
				id, err := strconv.Atoi(u.Path)
				if err != nil || id <= 0 {
					id = byName[u.Path]
				}
				if paths[id] == "" {
					return original
				}
				rel, err := filepath.Rel(dirPath, filepath.Join(baseDir, paths[id]))
				if err != nil {
					return original
				}
				return escapedArchivePath(rel) + archiveURLSuffix(u)
			})
		}
		// Even on filesystems with additional name equivalences, never
		// silently replace a document already written to this archive.
		f, err := os.OpenFile(docPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if err != nil {
			return err
		}
		_, err = f.WriteString(markdown)
		if closeErr := f.Close(); err != nil {
			return err
		} else if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

// 查询项目的第一篇文档
func (m *BookResult) FindFirstDocumentByBookId(bookId int) (*Document, error) {

	o := orm.NewOrm()

	doc := NewDocument()

	err := o.QueryTable(doc).Filter("book_id", bookId).Filter("parent_id", 0).OrderBy("order_sort").One(doc)

	return doc, err
}
