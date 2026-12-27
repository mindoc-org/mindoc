package utils

import (
	"html"
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/mindoc-org/mindoc/conf"
)

func StripTags(s string) string {

	//将HTML标签全转换成小写
	re, _ := regexp.Compile("\\<[\\S\\s]+?\\>")
	src := re.ReplaceAllStringFunc(s, strings.ToLower)

	//去除STYLE
	re, _ = regexp.Compile("\\<style[\\S\\s]+?\\</style\\>")
	src = re.ReplaceAllString(src, "")

	//去除SCRIPT
	re, _ = regexp.Compile("\\<script[\\S\\s]+?\\</script\\>")
	src = re.ReplaceAllString(src, "")

	//去除所有尖括号内的HTML代码，并换成换行符
	re, _ = regexp.Compile("\\<[\\S\\s]+?\\>")
	src = re.ReplaceAllString(src, "\n")

	//去除连续的换行符
	re, _ = regexp.Compile("\\s{2,}")
	src = re.ReplaceAllString(src, "\n")

	return src
}

// 自动提取文章摘要
func AutoSummary(body string, l int) string {

	//匹配图片，如果图片语法是在代码块中，这里同样会处理
	re := regexp.MustCompile(`<p>(.*?)</p>`)

	contents := re.FindAllString(body, -1)

	if len(contents) <= 0 {
		return ""
	}
	content := ""
	for _, s := range contents {
		b := strings.Replace(StripTags(s), "\n", "", -1)

		if l <= 0 {
			break
		}
		l = l - len([]rune(b))

		content += b

	}
	return content
}

// SafetyProcessor 用于显示已有内容。解析失败时只能作为文本显示。
func SafetyProcessor(input string) string {
	output, err := FilterHTML(input)
	if err != nil {
		return html.EscapeString(input)
	}
	return output
}

// FilterHTML 过滤待发布内容。调用方必须在成功后才能替换已发布版本。
func FilterHTML(input string) (string, error) {
	docQuery, err := filterFragment(input)
	if err != nil {
		return "", err
	}
	return renderArticle(docQuery)
}

// FilterEditorHTML 保留版本对比中的正文片段，不引入发布页的容器和外链属性。
func FilterEditorHTML(input string) string {
	doc, err := filterFragment(input)
	if err == nil {
		if body, err := doc.Find("body").Html(); err == nil {
			return body
		}
	}
	return html.EscapeString(input)
}

var articleRaster = regexp.MustCompile(`(?i)^data:image/(?:png|jpe?g|gif|webp|avif|bmp);base64,`)

// Check schemes after HTML entity decoding and browser URL whitespace handling.
func articleURL(tag, attr, raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "#"
	}
	i := strings.IndexAny(s, ":/?#")
	if i < 0 || s[i] != ':' {
		return raw
	}
	scheme := strings.ToLower(s[:i])
	switch scheme {
	case "https", "http":
		return raw
	case "mailto", "tel", "sms", "ftp":
		if attr == "href" && (tag == "a" || tag == "area") {
			return raw
		}
	case "data":
		if tag == "img" && attr == "src" && articleRaster.MatchString(s) {
			return raw
		}
	}
	return "#"
}

// ArticleLink checks generated attachment and navigation links.
func ArticleLink(raw string) string { return articleURL("a", "href", raw) }

func filterFragment(input string) (*goquery.Document, error) {
	docQuery, err := goquery.NewDocumentFromReader(strings.NewReader(input))
	if err != nil {
		return nil, err
	}
	docQuery.Find("script,form,link,applet,frame,meta,base,object,embed,animate,animateMotion,animateTransform,set").Remove()
	if !conf.GetEnableIframe() {
		docQuery.Find("iframe").Remove()
	}
	docQuery.Find("*").Each(func(_ int, sel *goquery.Selection) {
		node := sel.Get(0)
		attrs := node.Attr[:0]
		for _, a := range node.Attr {
			key := strings.ToLower(a.Key)
			if strings.HasPrefix(key, "on") {
				continue
			}
			switch key {
			// Article markup must not control the surrounding Bootstrap UI.
			case "srcdoc", "formaction", "data-target", "data-parent", "data-toggle",
				"data-dismiss", "data-slide", "data-slide-to", "data-ride", "data-spy",
				"data-remote", "data-html":
				continue
			case "href", "src", "xlink:href", "poster", "background":
				a.Val = articleURL(node.Data, key, a.Val)
			case "srcset":
				if !safeSrcset(a.Val) {
					continue
				}
			}
			attrs = append(attrs, a)
		}
		node.Attr = attrs
		if node.Data == "img" {
			if src, ok := sel.Attr("src"); ok && src == "#" {
				sel.RemoveAttr("src")
				if _, hasCandidates := sel.Attr("srcset"); !hasCandidates {
					sel.Remove()
				}
			}
		}
	})

	return docQuery, nil
}

func safeSrcset(value string) bool {
	for _, candidate := range strings.Split(value, ",") {
		fields := strings.Fields(candidate)
		if len(fields) == 0 || articleURL("img", "srcset", fields[0]) == "#" {
			return false
		}
	}
	return true
}

func renderArticle(docQuery *goquery.Document) (string, error) {
	base := conf.SiteURL()
	//处理外链
	docQuery.Find("a").Each(func(i int, contentSelection *goquery.Selection) {
		if src, ok := contentSelection.Attr("href"); ok {
			if strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://") {
				if base == "" || !strings.HasPrefix(src, base) {
					contentSelection.SetAttr("target", "_blank")
				}
			}
		}
	})
	//添加文档标签包裹
	if selector := docQuery.Find("div.whole-article-wrap").First(); selector.Size() <= 0 {
		docQuery.Find("body").Children().WrapAllHtml("<div class=\"whole-article-wrap\"></div>")
	}
	//解决文档内容缺少包裹标签的问题
	if selector := docQuery.Find("div.markdown-article").First(); selector.Size() <= 0 {
		if selector := docQuery.Find("div.markdown-toc").First(); selector.Size() > 0 {
			docQuery.Find("div.markdown-toc").NextAll().WrapAllHtml("<div class=\"markdown-article\"></div>")
		} else if selector := docQuery.Find("dir.toc").First(); selector.Size() > 0 {
			docQuery.Find("dir.toc").NextAll().WrapAllHtml("<div class=\"markdown-article\"></div>")
		}
	}

	output, err := docQuery.Html()
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(output), "<html><head></head><body>"), "</body></html>"), nil
}
