package models

import (
	"fmt"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/beego/beego/v2/client/orm"
	"github.com/beego/beego/v2/core/logs"
	"github.com/mindoc-org/mindoc/cache"
	"github.com/mindoc-org/mindoc/conf"
)

// 博文表
type Blog struct {
	BlogId int `orm:"pk;auto;unique;column(blog_id)" json:"blog_id"`
	//文章标题
	BlogTitle string `orm:"column(blog_title);size(500);description(文章标题)" json:"blog_title"`
	//文章标识
	BlogIdentify string `orm:"column(blog_identify);size(100);unique;description(文章标识)" json:"blog_identify"`
	//排序序号
	OrderIndex int `orm:"column(order_index);type(int);default(0);description(排序序号)" json:"order_index"`
	//所属用户
	MemberId int `orm:"column(member_id);type(int);default(0);index;description(所属用户)" json:"member_id"`
	//用户头像
	MemberAvatar string `orm:"-" json:"member_avatar"`
	//文章类型:0 普通文章/1 链接文章
	BlogType int `orm:"column(blog_type);type(int);default(0);description(文章类型: 0普通文章/1 链接文章)" json:"blog_type"`
	//链接到的项目中的文档ID
	DocumentId int `orm:"column(document_id);type(int);default(0);description(链接到的项目中的文档ID)" json:"document_id"`
	//文章的标识
	DocumentIdentify string `orm:"-" json:"document_identify"`
	//关联文档的项目标识
	BookIdentify string `orm:"-" json:"book_identify"`
	//关联文档的项目ID
	BookId int `orm:"-" json:"book_id"`
	//文章摘要
	BlogExcerpt string `orm:"column(blog_excerpt);size(1500);description(文章摘要)" json:"blog_excerpt"`
	//文章内容
	BlogContent string `orm:"column(blog_content);type(text);null;description(文章内容)" json:"blog_content"`
	//发布后的文章内容
	BlogRelease string `orm:"column(blog_release);type(text);null;description(发布后的文章内容)" json:"blog_release"`
	//文章当前的状态，枚举enum(’publish’,’draft’,’password’)值，publish为已 发表，draft为草稿，password 为私人内容(不会被公开) 。默认为publish。
	BlogStatus string `orm:"column(blog_status);size(100);default(publish);description(状态：publish为已发表-默认，draft:草稿，password :私人内容-不会被公开)" json:"blog_status"`
	//文章密码，varchar(100)值。文章编辑才可为文章设定一个密码，凭这个密码才能对文章进行重新强加或修改。
	Password string `orm:"column(password);size(100);description(文章密码)" json:"-"`
	//最后修改时间
	Modified time.Time `orm:"column(modify_time);type(datetime);auto_now;description(最后修改时间)" json:"modify_time"`
	//修改人id
	ModifyAt       int    `orm:"column(modify_at);type(int);description(修改人id)" json:"-"`
	ModifyRealName string `orm:"-" json:"modify_real_name"`
	//创建时间
	Created    time.Time `orm:"column(create_time);type(datetime);auto_now_add;description(创建时间)" json:"create_time"`
	CreateName string    `orm:"-" json:"create_name"`
	//版本号
	Version         int64 `orm:"type(bigint);column(version);description(版本号)" json:"version"`
	DocumentVersion int64 `orm:"-" json:"document_version"`
	MissingDocument bool  `orm:"-" json:"-"`
	//附件列表
	AttachList []*Attachment `orm:"-" json:"attach_list"`
}

// 多字段唯一键
func (b *Blog) TableUnique() [][]string {
	return [][]string{
		{"blog_id", "blog_identify"},
	}
}

// TableName 获取对应数据库表名.
func (b *Blog) TableName() string {
	return "blogs"
}

// TableEngine 获取数据使用的引擎.
func (b *Blog) TableEngine() string {
	return "INNODB"
}

func (b *Blog) TableNameWithPrefix() string {
	return conf.GetDatabasePrefix() + b.TableName()
}

func NewBlog() *Blog {
	return &Blog{
		BlogStatus: "public",
	}
}

// 根据文章ID查询文章
func (b *Blog) Find(blogId int) (*Blog, error) {
	o := orm.NewOrm()

	err := o.QueryTable(b).Filter("blog_id", blogId).One(b)
	if err != nil {
		logs.Error("查询文章时失败 -> ", err)
		return nil, err
	}

	return b.Link()
}

// 从缓存中读取文章
func (b *Blog) FindFromCache(blogId int) (blog *Blog, err error) {
	key := fmt.Sprintf("blog-id-%d", blogId)
	var temp Blog
	if cache.Get(key, &temp) == nil && temp.BlogId == blogId {
		// A cache can be reattached after a withdrawal, or filled by a reader
		// that started before deletion. Never authorize from cached metadata.
		var live Blog
		err = orm.NewOrm().QueryTable(&live).Filter("blog_id", blogId).
			One(&live, "version", "blog_status", "password", "member_id", "blog_type", "document_id")
		if err != nil {
			return nil, err
		}
		if temp.Version == live.Version && temp.BlogType == live.BlogType && temp.DocumentId == live.DocumentId {
			temp.MemberId, temp.BlogStatus, temp.Password = live.MemberId, live.BlogStatus, live.Password
			return temp.Link()
		}
	}

	blog, err = b.Find(blogId)
	if err == nil {
		public := *blog
		public.BlogContent, public.Password = "", ""
		if err := cache.Put(key, public, time.Hour); err != nil {
			logs.Error("将文章存入缓存失败 ->", err)
		}
	}
	return
}

// 查找指定用户的指定文章
func (b *Blog) FindByIdAndMemberId(blogId, memberId int) (*Blog, error) {
	o := orm.NewOrm()

	err := o.QueryTable(b).Filter("blog_id", blogId).Filter("member_id", memberId).One(b)
	if err != nil {
		logs.Error("查询文章时失败 -> ", err)
		return nil, err
	}

	return b.Link()
}

// 根据文章标识查询文章
func (b *Blog) FindByIdentify(identify string) (*Blog, error) {
	o := orm.NewOrm()

	err := o.QueryTable(b).Filter("blog_identify", identify).One(b)
	if err != nil {
		logs.Error("查询文章时失败 -> ", err)
		return nil, err
	}
	return b, nil
}

// 获取指定文章的链接内容
func (b *Blog) Link() (*Blog, error) {
	o := orm.NewOrm()
	//如果是链接文章，则需要从链接的项目中查找文章内容
	if b.BlogType == 1 {
		b.BlogContent, b.BlogRelease, b.BookId = "", "", 0
		doc := NewDocument()
		if err := o.QueryTable(doc).Filter("document_id", b.DocumentId).One(doc, "release", "identify", "book_id", "version"); err != nil {
			b.MissingDocument = true
			logs.Error("查询文章链接对象时出错 -> ", err)
		} else {
			b.DocumentVersion = doc.Version
			b.DocumentIdentify = doc.Identify
			b.BlogRelease = linkedBlogRelease(doc.Release)
			book := NewBook()
			if err := o.QueryTable(book).Filter("book_id", doc.BookId).One(book, "identify"); err != nil {
				b.MissingDocument = true
				logs.Error("查询关联文档的项目时出错 ->", err)
			} else {
				b.BookIdentify = book.Identify
				b.BookId = doc.BookId
			}
		}
	}

	if b.ModifyAt > 0 {
		member := NewMember()
		if err := o.QueryTable(member).Filter("member_id", b.ModifyAt).One(member, "real_name", "account"); err == nil {
			if member.RealName != "" {
				b.ModifyRealName = member.RealName
			} else {
				b.ModifyRealName = member.Account
			}
		}
	}
	if b.MemberId > 0 {
		member := NewMember()
		if err := o.QueryTable(member).Filter("member_id", b.MemberId).One(member, "real_name", "account", "avatar"); err == nil {
			if member.RealName != "" {
				b.CreateName = member.RealName
			} else {
				b.CreateName = member.Account
			}
			b.MemberAvatar = member.Avatar
		}
	}

	return b, nil
}

// 判断指定的文章标识是否存在
func (b *Blog) IsExist(identify string) bool {
	o := orm.NewOrm()

	return o.QueryTable(b).Filter("blog_identify", identify).Exist()
}

// 关联文章不公开来源项目的作者和编辑记录。无法安全分离页脚时仅保留标题。
func linkedBlogRelease(release string) string {
	if !strings.Contains(release, "wiki-bottom") {
		return release
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(release))
	if err != nil {
		return ""
	}
	doc.Find(".wiki-bottom").Remove()
	body, err := doc.Find("body").Html()
	if err != nil {
		return ""
	}
	return body
}

// LoadLinkedReleases 让搜索结果和重建索引使用同一份已发布正文。已删除的关联目标没有正文。
func LoadLinkedReleases(blogs []*Blog) error {
	return loadLinkedReleases(orm.NewOrm(), blogs)
}

func loadLinkedReleases(o orm.QueryExecutor, blogs []*Blog) error {
	ids := make([]int, 0)
	for _, b := range blogs {
		if b.BlogType == 1 {
			ids = append(ids, b.DocumentId)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var docs []*Document
	if _, err := o.QueryTable(NewDocument()).Filter("document_id__in", ids).
		All(&docs, "document_id", "release"); err != nil {
		return err
	}
	releases := make(map[int]string, len(docs))
	for _, doc := range docs {
		releases[doc.DocumentId] = linkedBlogRelease(doc.Release)
	}
	for _, b := range blogs {
		if b.BlogType == 1 {
			release, exists := releases[b.DocumentId]
			b.BlogRelease, b.MissingDocument = release, !exists
		}
	}
	return nil
}

// SaveSettings 只更新设置，避免重新发布旧正文或覆盖并发保存的草稿。
func (b *Blog) SaveSettings(detach bool) error {
	o := orm.NewOrm()

	if b.OrderIndex <= 0 {
		blog := NewBlog()
		if err := o.QueryTable(blog).OrderBy("-blog_id").Limit(1).One(blog, "blog_id"); err == nil {
			b.OrderIndex = blog.BlogId + 1
		} else {
			c, _ := o.QueryTable(b).Count()
			b.OrderIndex = int(c) + 1
		}
	}
	var err error
	b.Version = max(b.Version+1, time.Now().Unix())
	if b.BlogType == 1 {
		if err := LoadLinkedReleases([]*Blog{b}); err != nil {
			return err
		}
	}

	if b.BlogId > 0 {
		cols := []string{"blog_title", "blog_identify", "order_index", "blog_type", "document_id",
			"blog_excerpt", "blog_status", "password", "modify_at", "modify_time", "version"}
		if b.BlogType == 1 {
			cols = append(cols, "blog_release")
		} else if detach {
			// 转为普通文章时保留当前关联文档的内容。
			b.BlogRelease, err = processBlogHTML(b.BlogRelease)
			if err != nil {
				return err
			}
			cols = append(cols, "blog_content", "blog_release")
		}
		b.Modified = time.Now()
		_, err = o.Update(b, cols...)
	} else {

		b.Created = time.Now()
		_, err = o.Insert(b)
	}

	if err == nil && b.BlogId > 0 {
		b.afterPublish()
	}
	return err
}

// SaveContent 在同一事务中保存文章和关联文档。过滤失败时只保存草稿，不覆盖已发布的内容。
func (b *Blog) SaveContent(markdown, raw string, linked *Document) (published bool, err error) {
	release, filterErr := processBlogHTML(raw)
	b.BlogContent = markdown
	b.Modified = time.Now()
	previous := b.Version
	b.Version = max(previous+1, b.Modified.Unix())
	values := orm.Params{"blog_content": markdown, "modify_at": b.ModifyAt, "modify_time": b.Modified, "version": b.Version}
	if filterErr == nil {
		b.BlogRelease = release
		values["blog_release"] = release
	}
	err = withCommittedTx(orm.NewOrm(), func(tx orm.TxOrmer) error {
		if linked != nil {
			if b.BlogType != 1 || b.DocumentId != linked.DocumentId {
				return orm.ErrNoRows
			}
			linked.Markdown, linked.Content = markdown, raw
			linked.ModifyAt, linked.ModifyTime = b.ModifyAt, b.Modified
			if filterErr == nil {
				linked.Release = release
				linked.PublishedMarkdown = markdown
			}
			if err := linked.SaveDraft(tx, filterErr == nil); err != nil {
				return err
			}
			b.DocumentVersion = linked.Version
		} else if b.BlogType == 1 {
			return orm.ErrNoRows
		}
		q := tx.QueryTable(b).Filter("blog_id", b.BlogId).Filter("blog_type", b.BlogType)
		return updateRevision(q, previous, values)
	})
	if err != nil {
		return false, err
	}
	if filterErr != nil {
		logs.Error("文章 %d 已保存草稿，发布失败: %v", b.BlogId, filterErr)
		return false, nil
	}
	if linked != nil {
		linked.afterPublication()
		_ = cache.Delete(fmt.Sprintf("blog-id-%d", b.BlogId))
	} else {
		b.afterPublish()
	}
	return true, nil
}

func (b *Blog) afterPublish() {
	_ = cache.Delete(fmt.Sprintf("blog-id-%d", b.BlogId))
	// 刷新倒排索引
	go func(blogId int, blogTitle, blogRelease string) {
		content := publishedIndexText(blogTitle, blogRelease)
		if err := BuildIndexForBlog(blogId, content); err != nil {
			logs.Error("构建Blog倒排索引失败 ->", blogId, err)
		}
	}(b.BlogId, b.BlogTitle, b.BlogRelease)
}

func processBlogHTML(raw string) (string, error) {
	filtered, content, err := parsePublication(raw)
	if err != nil {
		return "", err
	}
	// 保留已有外链文章的完整 HTML 输出，其他文章继续使用正文片段。
	if base := conf.SiteURL(); base != "" {
		external := content.Find("a").FilterFunction(func(_ int, link *goquery.Selection) bool {
			href, _ := link.Attr("href")
			return (strings.HasPrefix(href, "http://") || strings.HasPrefix(href, "https://")) && !strings.HasPrefix(href, base)
		})
		if external.Length() > 0 {
			return content.Html()
		}
	}
	return filtered, nil
}

// 分页查询文章列表
func (b *Blog) FindToPager(pageIndex, pageSize int, memberId int, status string) (blogList []*Blog, totalCount int, err error) {

	o := orm.NewOrm()

	offset := (pageIndex - 1) * pageSize

	query := o.QueryTable(b)

	if memberId > 0 {
		query = query.Filter("member_id", memberId)
	}
	if status != "" && status != "all" {
		query = query.Filter("blog_status", status)
	}

	if status == "" {
		query = listedBlogs(query)
	}

	_, err = query.OrderBy("-order_index", "-blog_id").Offset(offset).Limit(pageSize).All(&blogList)

	if err != nil {
		if err == orm.ErrNoRows {
			err = nil
		}
		logs.Error("获取文章列表时出错 ->", err)
		return
	}
	count, err := query.Count()

	if err != nil {
		logs.Error("获取文章数量时出错 ->", err)
		return nil, 0, err
	}
	totalCount = int(count)
	for _, blog := range blogList {
		if blog.BlogType == 1 {
			blog.Link()
		}
	}

	return
}

// 删除文章
func (b *Blog) Delete(blogId int) error {
	// 删除文章缓存
	key := fmt.Sprintf("blog-id-%d", blogId)
	_ = cache.Delete(key)
	o := orm.NewOrm()

	// 删除博客的倒排索引
	index := NewContentReverseIndex()
	_ = index.DeleteByContentTypeAndContentId(2, blogId)

	_, err := o.QueryTable(b).Filter("blog_id", blogId).Delete()
	if err != nil {
		logs.Error("删除文章失败 ->", err)
	}
	return err
}

func listedBlogs(q orm.QuerySeter) orm.QuerySeter {
	return q.Exclude("blog_status__in", []string{"private", "draft"})
}

// 查询下一篇文章
func (b *Blog) QueryNext(blogId int) (*Blog, error) {
	o := orm.NewOrm()
	blog := NewBlog()

	if err := o.QueryTable(b).Filter("blog_id", blogId).One(blog, "order_index"); err != nil {
		logs.Error("查询文章时出错 ->", err)
		return b, err
	}

	err := listedBlogs(o.QueryTable(b)).Filter("order_index__gte", blog.OrderIndex).Filter("blog_id__gt", blogId).OrderBy("order_index", "blog_id").One(blog)

	if err != nil && err != orm.ErrNoRows {
		logs.Error("查询文章时出错 ->", err)
	}
	return blog, err
}

// 查询下一篇文章
func (b *Blog) QueryPrevious(blogId int) (*Blog, error) {
	o := orm.NewOrm()
	blog := NewBlog()

	if err := o.QueryTable(b).Filter("blog_id", blogId).One(blog, "order_index"); err != nil {
		logs.Error("查询文章时出错 ->", err)
		return b, err
	}

	err := listedBlogs(o.QueryTable(b)).Filter("order_index__lte", blog.OrderIndex).Filter("blog_id__lt", blogId).OrderBy("-order_index", "-blog_id").One(blog)

	if err != nil && err != orm.ErrNoRows {
		logs.Error("查询文章时出错 ->", err)
	}
	return blog, err
}

// 普通文章与项目文档共用附件表，两个 ID 必须成对匹配。
func (b *Blog) AttachmentOwner() (int, int) {
	if b.BlogType == 1 {
		if b.BookId <= 0 {
			return 0, 0
		}
		return b.BookId, b.DocumentId
	}
	return 0, b.BlogId
}

func (b *Blog) OwnsAttachment(a *Attachment) bool {
	bookID, docID := b.AttachmentOwner()
	return docID > 0 && a.BookId == bookID && a.DocumentId == docID
}

func (b *Blog) LinkAttach() error {
	bookID, docID := b.AttachmentOwner()
	if docID <= 0 {
		return ErrPermissionDenied
	}
	_, err := orm.NewOrm().QueryTable(NewAttachment()).Filter("document_id", docID).Filter("book_id", bookID).All(&b.AttachList)
	return err
}
