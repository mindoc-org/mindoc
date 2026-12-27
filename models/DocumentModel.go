package models

import (
	"errors"
	"time"

	"github.com/beego/i18n"

	"fmt"
	"slices"
	"strconv"

	"bytes"
	"html"
	"os"
	"path/filepath"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/beego/beego/v2/client/orm"
	"github.com/beego/beego/v2/core/logs"
	"github.com/beego/beego/v2/server/web"
	"github.com/mindoc-org/mindoc/cache"
	"github.com/mindoc-org/mindoc/conf"
	"github.com/mindoc-org/mindoc/utils"
)

// Document struct.
type Document struct {
	DocumentId        int           `orm:"pk;auto;unique;column(document_id)" json:"doc_id"`
	DocumentName      string        `orm:"column(document_name);size(500);description(文档名称)" json:"doc_name"`
	Identify          string        `orm:"column(identify);size(100);index;null;default(null);description(唯一标识)" json:"identify"` // Identify 文档唯一标识
	BookId            int           `orm:"column(book_id);type(int);index;description(关联bools表主键)" json:"book_id"`
	ParentId          int           `orm:"column(parent_id);type(int);index;default(0);description(父级文档)" json:"parent_id"`
	OrderSort         int           `orm:"column(order_sort);default(0);type(int);index;description(排序从小到大排序)" json:"order_sort"`
	Markdown          string        `orm:"column(markdown);type(text);null;description(markdown内容)" json:"markdown"` // Markdown markdown格式文档.
	PublishedMarkdown string        `orm:"column(published_markdown);type(text);null;description(发布时的Markdown)" json:"-"`
	MarkdownTheme     string        `orm:"column(markdown_theme);size(50);default(theme__light);description(markdown主题)" json:"markdown_theme"`
	Release           string        `orm:"column(release);type(text);null;description(文章内容)" json:"release"` // Release 发布后的Html格式内容.
	Content           string        `orm:"column(content);type(text);null;description(文章内容)" json:"content"` // Content 未发布的 Html 格式内容.
	CreateTime        time.Time     `orm:"column(create_time);type(datetime);auto_now_add;description(创建时间)" json:"create_time"`
	MemberId          int           `orm:"column(member_id);type(int);description(关系用户id)" json:"member_id"`
	ModifyTime        time.Time     `orm:"column(modify_time);type(datetime);auto_now;description(修改时间)" json:"modify_time"`
	ModifyAt          int           `orm:"column(modify_at);type(int);description(修改人id)" json:"-"`
	Version           int64         `orm:"column(version);type(bigint);description(版本，关联历史文档里的version)" json:"version"`
	IsOpen            int           `orm:"column(is_open);type(int);default(0);description(是否展开子目录 0：阅读时关闭节点 1：阅读时展开节点 2：空目录 单击时会展开下级节点)" json:"is_open"` //是否展开子目录：0 否/1 是 /2 空间节点，单击时展开下一级
	ViewCount         int           `orm:"column(view_count);type(int);description(浏览量)" json:"view_count"`
	AttachList        []*Attachment `orm:"-" json:"attach"`
	//i18n
	Lang string `orm:"-"`
}

// 多字段唯一键
func (item *Document) TableUnique() [][]string {
	return [][]string{{"book_id", "identify"}}
}

// TableName 获取对应数据库表名.
func (item *Document) TableName() string {
	return "documents"
}

// TableEngine 获取数据使用的引擎.
func (item *Document) TableEngine() string {
	return "INNODB"
}

func (item *Document) TableNameWithPrefix() string {
	return conf.GetDatabasePrefix() + item.TableName()
}

func NewDocument() *Document {
	return &Document{
		Version: time.Now().Unix(),
	}
}

// 根据文档ID查询指定文档.
func (item *Document) Find(id int) (*Document, error) {
	if id <= 0 {
		return item, ErrInvalidParameter
	}

	o := orm.NewOrm()

	err := o.QueryTable(item.TableNameWithPrefix()).Filter("document_id", id).One(item)

	if err == orm.ErrNoRows {
		return item, ErrDataNotExist
	}

	return item, nil
}

// 插入和更新文档.
func (item *Document) InsertOrUpdate(cols ...string) error {
	o := orm.NewOrm()
	item.DocumentName = utils.StripTags(item.DocumentName)
	var err error
	if item.DocumentId > 0 {
		_, err = o.Update(item, cols...)
	} else {
		if item.Identify == "" {
			book := NewBook()
			identify := "docs"
			if err := o.QueryTable(book).Filter("book_id", item.BookId).One(book, "identify"); err == nil {
				identify = book.Identify
			}

			item.Identify = fmt.Sprintf("%s-%s", identify, strconv.FormatInt(time.Now().UnixNano(), 32))
		}

		if item.OrderSort == 0 {
			sort, _ := o.QueryTable(item).Filter("book_id", item.BookId).Filter("parent_id", item.ParentId).Count()
			item.OrderSort = int(sort) + 1
		}
		_, err = o.Insert(item)
		NewBook().ResetDocumentNumber(item.BookId)
	}
	if err != nil {
		return err
	}

	return nil
}

// 根据文档识别编号和项目id获取一篇文档
func (item *Document) FindByIdentityFirst(identify string, bookId int) (*Document, error) {
	o := orm.NewOrm()

	err := o.QueryTable(item.TableNameWithPrefix()).Filter("book_id", bookId).Filter("identify", identify).One(item)

	return item, err
}

// Avoid Beego's two-step batch delete, which expands every matching history
// record or word into a separate bind parameter.
func deleteDocumentRows(tx orm.TxOrmer, ids []int, kind int) error {
	table, predicate := NewDocumentHistory().TableNameWithPrefix(), "document_id"
	args := make([]any, 0, len(ids)+1)
	if kind != 0 {
		table, predicate = NewContentReverseIndex().TableNameWithPrefix(), "content_type=? AND content_id"
		args = append(args, kind)
	}
	table, err := quotedTable(table)
	if err != nil || len(ids) == 0 {
		return ErrInvalidParameter
	}
	for _, id := range ids {
		args = append(args, id)
	}
	placeholders := strings.Repeat("?,", len(ids)-1) + "?"
	_, err = tx.Raw("DELETE FROM "+table+" WHERE "+predicate+" IN ("+placeholders+")", args...).Exec()
	return err
}

// 一次读取同一项目下的父子关系，提交删除后再清理每个节点的缓存。
func (item *Document) RecursiveDocument(docId int) error {
	var removed []*Document
	err := withCommittedTx(orm.NewOrm(), func(tx orm.TxOrmer) error {
		var docs []*Document
		_, err := tx.QueryTable(item).Filter("book_id", item.BookId).Limit(-1).
			All(&docs, "document_id", "parent_id", "book_id", "identify")
		if err != nil {
			return err
		}
		children := make(map[int][]*Document)
		for _, doc := range docs {
			if doc.DocumentId == docId {
				removed = append(removed, doc)
			} else {
				children[doc.ParentId] = append(children[doc.ParentId], doc)
			}
		}
		if len(removed) == 0 {
			return orm.ErrNoRows
		}
		for i := 0; i < len(removed); i++ {
			removed = append(removed, children[removed[i].DocumentId]...)
		}
		for batch := range slices.Chunk(removed, 500) {
			ids := make([]int, len(batch))
			for i, doc := range batch {
				ids[i] = doc.DocumentId
			}
			if err := deleteDocumentRows(tx, ids, 0); err != nil {
				return err
			}
			if err := deleteDocumentRows(tx, ids, 1); err != nil {
				return err
			}
			linked := tx.QueryTable(NewBlog()).Filter("blog_type", 1).Filter("document_id__in", ids)
			var blogs []*Blog
			if _, err := linked.Limit(-1).All(&blogs, "blog_id"); err != nil {
				return err
			}
			if len(blogs) > 0 {
				if _, err := linked.Update(orm.Params{"blog_release": "", "blog_content": ""}); err != nil {
					return err
				}
				for group := range slices.Chunk(blogs, 500) {
					blogIDs := make([]int, len(group))
					for i, blog := range group {
						blogIDs[i] = blog.BlogId
					}
					if err := deleteDocumentRows(tx, blogIDs, 2); err != nil {
						return err
					}
				}
			}
			if _, err := tx.QueryTable(item).Filter("book_id", item.BookId).Filter("document_id__in", ids).Delete(); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, doc := range removed {
		doc.InvalidateCache()
	}
	item.invalidateExports()
	return nil
}

func (item *Document) cacheKeys() []string {
	keys := []string{"Document.Id." + strconv.Itoa(item.DocumentId)}
	if item.Identify != "" {
		keys = append(keys, fmt.Sprintf("Document.BookId.%d.Identify.%s", item.BookId, item.Identify))
	}
	return keys
}

func (item *Document) InvalidateCache() {
	for _, key := range item.cacheKeys() {
		if err := cache.Delete(key); err != nil {
			logs.Error("删除文档缓存失败 %s: %v", key, err)
		}
	}
}

// 阅读缓存不保存草稿。同步写入，避免延迟的异步写入覆盖删除操作。
func (item Document) cachePublished() {
	item.Content, item.Markdown, item.PublishedMarkdown = "", "", ""
	for _, key := range item.cacheKeys() {
		if err := cache.Put(key, item, time.Hour); err != nil {
			_ = cache.Delete(key)
			logs.Error("写入文档缓存失败 %s: %v", key, err)
		}
	}
}

func (item *Document) FromCacheById(id int) (*Document, error) {
	if err := cache.Get("Document.Id."+strconv.Itoa(id), item); err == nil && item.DocumentId == id {
		return item, nil
	}
	doc, err := item.Find(id)
	if err == nil {
		doc.cachePublished()
	}
	return doc, err
}

func (item *Document) FromCacheByIdentify(identify string, bookId int) (*Document, error) {
	key := fmt.Sprintf("Document.BookId.%d.Identify.%s", bookId, identify)
	if err := cache.Get(key, item); err == nil && item.BookId == bookId && item.Identify == identify && item.DocumentId > 0 {
		return item, nil
	}
	doc, err := item.FindByIdentityFirst(identify, bookId)
	if err == nil {
		doc.cachePublished()
	}
	return doc, err
}

// 根据项目ID查询文档列表.
func (item *Document) FindListByBookId(bookId int) (docs []*Document, err error) {
	o := orm.NewOrm()

	_, err = o.QueryTable(item.TableNameWithPrefix()).Filter("book_id", bookId).OrderBy("order_sort").All(&docs)

	return
}

// 判断文章是否存在
func (item *Document) IsExist(documentId int) bool {
	o := orm.NewOrm()

	return o.QueryTable(item.TableNameWithPrefix()).Filter("document_id", documentId).Exist()
}

var ErrEditConflict = errors.New("编辑版本已变化")

// 两个编辑入口共用一次带版本条件的写入，避免同时保存时静默覆盖。
func (item *Document) SaveDraft(o orm.QueryExecutor, publish bool) error {
	previous := item.Version
	item.ModifyTime = time.Now()
	item.Version = max(previous+1, item.ModifyTime.Unix())
	values := orm.Params{"markdown": item.Markdown, "content": item.Content, "modify_time": item.ModifyTime,
		"modify_at": item.ModifyAt, "version": item.Version}
	if publish {
		values["release"], values["published_markdown"] = item.Release, item.PublishedMarkdown
	}
	values["markdown_theme"] = item.MarkdownTheme
	q := o.QueryTable(item).Filter("document_id", item.DocumentId).Filter("book_id", item.BookId)
	return updateRevision(q, previous, values)
}

func updateRevision(q orm.QuerySeter, previous int64, values orm.Params) error {
	current := q.Filter("version", previous)
	n, err := current.Update(values)
	if err != nil || n == 1 {
		return err
	}
	if current.Exist() {
		return orm.ErrNoRows
	}
	return ErrEditConflict
}

// 发布单篇文档
func (item *Document) ReleaseContent() error {

	release, err := item.processRelease(strings.TrimSpace(item.Content))
	if err != nil {
		return fmt.Errorf("处理文档 %d 发布内容: %w", item.DocumentId, err)
	}
	// 自动发布和整书发布都可能晚于下一次保存，仅发布仍是当前版本的内容。
	current := orm.NewOrm().QueryTable(item).Filter("document_id", item.DocumentId).
		Filter("book_id", item.BookId).Filter("version", item.Version)
	n, err := current.Update(orm.Params{"release": release, "published_markdown": item.Markdown})
	if err != nil {
		return err
	}
	// MySQL 重复发布相同内容时可能返回零行变更。
	if n == 0 && !current.Exist() {
		return ErrEditConflict
	}
	item.Release = release
	item.PublishedMarkdown = item.Markdown
	item.afterPublication()
	return nil
}

func (item *Document) invalidateExports() {
	exportMu.Lock()
	defer exportMu.Unlock()
	delete(exportJobs, item.BookId)
	// 旧版共享 ZIP 由启动迁移统一备份。这里只清理可重新生成的电子书。
	id := strconv.Itoa(item.BookId)
	for _, ext := range []string{"pdf", "epub", "mobi", "docx"} {
		if err := os.Remove(filepath.Join(conf.GetExportOutputPath(), id, "book."+ext)); err != nil && !os.IsNotExist(err) {
			logs.Error("删除导出文件失败: %v", err)
		}
	}
}

func (item *Document) afterPublication() {
	item.cachePublished()
	item.invalidateExports()
	// 刷新倒排索引
	go func(docId int, docName, release string) {
		content := publishedIndexText(docName, release)
		if err := BuildIndexForDocument(docId, content); err != nil {
			logs.Error("error: 构建文档倒排索引失败 ->", docId, err)
		}
		var blogs []*Blog
		if _, err := orm.NewOrm().QueryTable(NewBlog()).Filter("blog_type", 1).Filter("document_id", docId).
			All(&blogs, "blog_id", "blog_title"); err != nil {
			logs.Error("读取关联文章失败 ->", err)
			return
		}
		if len(blogs) == 0 {
			return
		}
		blogRelease := linkedBlogRelease(release)
		for _, blog := range blogs {
			if err := BuildIndexForBlog(blog.BlogId, publishedIndexText(blog.BlogTitle, blogRelease)); err != nil {
				logs.Error("构建关联文章索引失败 ->", err)
			}
		}
	}(item.DocumentId, item.DocumentName, item.Release)
}

// Processor 为阅读页处理已发布的文档。旧数据解析失败时仅显示文本。
func (item *Document) Processor() *Document {
	release, err := item.processRelease(item.Release)
	if err != nil {
		item.Release = html.EscapeString(item.Release)
	} else {
		item.Release = release
	}
	return item
}

// PendingPreview marks Markdown saved before the editor could render safe HTML.
// Keep the marker through history and bulk publication until a rendered save replaces it.
const PendingPreview = "<!--mindoc:preview-pending-->"

// 过滤时添加的容器可能超出解析深度限制，发布前还需确认阅读页能解析结果。
func parsePublication(input string) (string, *goquery.Document, error) {
	if input == PendingPreview {
		return "", nil, fmt.Errorf("editor preview unavailable")
	}
	filtered, err := utils.FilterHTML(input)
	if err != nil {
		return "", nil, err
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(filtered))
	if err != nil {
		return "", nil, err
	}
	return filtered, doc, nil
}

const documentFooterStart = `<div class="wiki-bottom">`

func (item *Document) processRelease(input string) (string, error) {
	if input == "" {
		// 空文档也需要容纳附件和底部信息。
		input = `<div class="whole-article-wrap"></div>`
	}
	_, docQuery, err := parsePublication(input)
	if err != nil {
		return "", err
	}

	//处理附件
	if selector := docQuery.Find("div.attach-list").First(); selector.Size() <= 0 {
		//处理附件
		attachList, err := NewAttachment().FindListByDocumentId(item.DocumentId)
		if err == nil && len(attachList) > 0 {
			content := bytes.NewBufferString("<div class=\"attach-list\"><strong>" + i18n.Tr(item.Lang, "doc.attachment") + "</strong><ul>")
			for _, attach := range attachList {
				if strings.HasPrefix(attach.HttpPath, "/") {
					attach.HttpPath = strings.TrimSuffix(conf.BaseUrl, "/") + attach.HttpPath
				}
				li := fmt.Sprintf("<li><a href=\"%s\" target=\"_blank\" title=\"%s\">%s</a></li>", html.EscapeString(attach.HttpPath), html.EscapeString(attach.FileName), html.EscapeString(attach.FileName))

				content.WriteString(li)
			}
			content.WriteString("</ul></div>")
			if selector := docQuery.Find("div.wiki-bottom").First(); selector.Size() > 0 {
				selector.BeforeHtml(content.String()) //This branch should be a compatible branch.
			} else if selector := docQuery.Find("div.markdown-article").First(); selector.Size() > 0 {
				selector.AppendHtml(content.String()) //The document produced by the editor of Markdown will have this tag.class.
			} else if selector := docQuery.Find("div.whole-article-wrap").First(); selector.Size() > 0 {
				selector.AppendHtml(content.String()) //All documents should have this tag.
			}
		}
	}

	//处理了文档底部信息
	if selector := docQuery.Find("div.wiki-bottom").First(); selector.Size() <= 0 && item.MemberId > 0 {
		//处理文档结尾信息
		docCreator, err := NewMember().Find(item.MemberId, "real_name", "account")
		release := documentFooterStart

		release += i18n.Tr(item.Lang, "doc.ft_author")
		if err == nil && docCreator != nil {
			if docCreator.RealName != "" {
				release += html.EscapeString(docCreator.RealName)
			} else {
				release += html.EscapeString(docCreator.Account)
			}
		}
		release += " &nbsp;" + i18n.Tr(item.Lang, "doc.ft_create_time") + item.CreateTime.Local().Format("2006-01-02 15:04") + "<br>"

		if item.ModifyAt > 0 {
			docModify, err := NewMember().Find(item.ModifyAt, "real_name", "account")
			if err == nil {
				if docModify.RealName != "" {
					release += i18n.Tr(item.Lang, "doc.ft_last_editor") + html.EscapeString(docModify.RealName)
				} else {
					release += i18n.Tr(item.Lang, "doc.ft_last_editor") + html.EscapeString(docModify.Account)
				}
			}
		}
		release += " &nbsp;" + i18n.Tr(item.Lang, "doc.ft_update_time") + item.ModifyTime.Local().Format("2006-01-02 15:04") + "<br>"
		release += "</div>"

		if selector := docQuery.Find("div.markdown-article").First(); selector.Size() > 0 {
			selector.AppendHtml(release)
		} else if selector := docQuery.Find("div.whole-article-wrap").First(); selector.Size() > 0 {
			selector.AppendHtml(release)
		}
	}
	cdnimg, _ := web.AppConfig.String("cdnimg")

	docQuery.Find("img").Each(func(i int, selection *goquery.Selection) {

		if src, ok := selection.Attr("src"); ok {
			src = strings.TrimSpace(src)
			//过滤掉没有链接的图片标签
			if src == "" || strings.HasPrefix(strings.ToLower(src), "data:text/html") {
				selection.Remove()
				return
			}

			//设置图片为CDN地址
			if cdnimg != "" && strings.HasPrefix(src, "/uploads/") {
				selection.SetAttr("src", strings.TrimRight(cdnimg, "/")+src)
			}

		}
		selection.RemoveAttr("onerror").RemoveAttr("onload")
	})
	// Recheck links inserted after the initial publication filter.
	docQuery.Find("a[href]").Each(func(_ int, selection *goquery.Selection) {
		href, _ := selection.Attr("href")
		selection.SetAttr("href", utils.ArticleLink(href))
	})

	docQuery.Find("script").Remove()
	docQuery.Find("link").Remove()
	docQuery.Find("vbscript").Remove()

	output, err := docQuery.Html()
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(output), "<html><head></head><body>"), "</body></html>"), nil
}

// 增加阅读次数
func (item *Document) IncrViewCount(id int) {
	o := orm.NewOrm()
	o.QueryTable(item.TableNameWithPrefix()).Filter("document_id", id).Update(orm.Params{
		"view_count": orm.ColValue(orm.ColAdd, 1),
	})
}
