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

func filterFragment(input string) (*goquery.Document, error) {
	docQuery, err := goquery.NewDocumentFromReader(strings.NewReader(input))
	if err != nil {
		return nil, err
	}
	docQuery.Find("script").Remove()
	docQuery.Find("form").Remove()
	docQuery.Find("link").Remove()
	docQuery.Find("applet").Remove()
	docQuery.Find("frame").Remove()
	docQuery.Find("meta").Remove()
	if !conf.GetEnableIframe() {
		docQuery.Find("iframe").Remove()
	}
	docQuery.Find("*").Each(func(i int, selection *goquery.Selection) {

		if href, ok := selection.Attr("href"); ok && strings.HasPrefix(href, "javascript:") {
			selection.SetAttr("href", "#")
		}
		if src, ok := selection.Attr("src"); ok && strings.HasPrefix(src, "javascript:") {
			selection.SetAttr("src", "#")
		}

		selection.RemoveAttr("onafterprint").
			RemoveAttr("onbeforeprint").
			RemoveAttr("onbeforeunload").
			RemoveAttr("onload").
			RemoveAttr("onclick").
			RemoveAttr("onkeydown").
			RemoveAttr("onkeypress").
			RemoveAttr("onkeyup").
			RemoveAttr("ondblclick").
			RemoveAttr("onmousedown").
			RemoveAttr("onmousemove").
			RemoveAttr("onmouseout").
			RemoveAttr("onmouseover").
			RemoveAttr("onmouseup")
	})

	return docQuery, nil
}

func renderArticle(docQuery *goquery.Document) (string, error) {
	//处理外链
	docQuery.Find("a").Each(func(i int, contentSelection *goquery.Selection) {
		if src, ok := contentSelection.Attr("href"); ok {
			if strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://") {
				if conf.BaseUrl != "" && !strings.HasPrefix(src, conf.BaseUrl) {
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
