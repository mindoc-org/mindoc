package utils

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/beego/beego/v2/server/web"
)

func TestAccountMailbox(t *testing.T) {
	for _, value := range []string{"alice+tag@example.org", "user@intranet", "first.last@example.com"} {
		if !ValidEmail(value) {
			t.Errorf("rejected %q", value)
		}
	}
	for _, value := range []string{"", "Alice <user@example.org>", "a@b,c@d", "a@b\r\n", "a..b@example.com"} {
		if ValidEmail(value) {
			t.Errorf("accepted %q", value)
		}
	}
}

func TestArticleContentBoundaries(t *testing.T) {
	original, _ := web.AppConfig.String("enable_iframe")
	t.Cleanup(func() { web.AppConfig.Set("enable_iframe", original) })
	web.AppConfig.Set("enable_iframe", "true")
	const markup = `<p data-toggle="modal" data-target="#dialog" data-slide-to="1" data-ride="carousel" data-tex="x" onfocus="ignored">正文</p>` +
		`<a href=" JaVa&#9;Script:ignored">link</a><svg><a xlink:href="unknown:ignored">x</a></svg>` +
		`<img src="" alt="ignored"><img src="" srcset="/good.png 2x"><img src="data:text/html,ignored" srcset="a.png 1x, unknown:ignored 2x"><a href="data:image/png;base64,ignored">x</a>` +
		`<iframe srcdoc="ignored" src="https://media.example.org/"></iframe>` +
		`<a href="mailto:docs@example.org">mail</a><a href="#chapter">锚</a><a href="../guide">文档</a>` +
		`<img data-type="drawio" data-xml="diagram" src="data:image/png;base64,AAAA"><img srcset="/a.png 1x, /b.png 2x">`
	for _, render := range []func(string) string{SafetyProcessor, FilterEditorHTML} {
		got := render(markup)
		for _, forbidden := range []string{"ignored", "data-toggle", "data-target", "data-slide", "data-ride", "srcdoc"} {
			if strings.Contains(got, forbidden) {
				t.Errorf("retained %s: %s", forbidden, got)
			}
		}
		for _, want := range []string{"正文", "data-tex", "https://media.example.org/", "mailto:docs@example.org", "#chapter", "../guide", "data-xml", "data:image/png;base64,AAAA", "/good.png 2x", "/a.png 1x, /b.png 2x"} {
			if !strings.Contains(got, want) {
				t.Errorf("lost %s: %s", want, got)
			}
		}
	}
	web.AppConfig.Set("enable_iframe", "false")
	if strings.Contains(SafetyProcessor(markup), "iframe") {
		t.Fatal("iframe setting ignored")
	}
}

func wordFixture(t *testing.T, doc, rels string, img []byte) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "文档.DOCX")
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for path, data := range map[string][]byte{"word/document.xml": []byte(doc), "word/_rels/document.xml.rels": []byte(rels), "word/numbering.xml": []byte("<numbering/>"), "word/media/img.png": img} {
		w, err := z.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestWordParagraphStyleIDs(t *testing.T) {
	const doc = `<document>
	<p><pPr><pStyle val="Heading1"/></pPr><r><t>标题</t></r></p>
	<p><pPr><pStyle val="300"/></pPr><r><t>自定义样式</t></r></p>
	<p><pPr><pStyle val="Heading300"/></pPr><r><t>保留正文</t></r></p>
	<p><pPr><pStyle val="2"/></pPr><r><t>二级</t></r></p>
	</document>`
	got, err := Docx2md(wordFixture(t, doc, "<Relationships/>", nil), false)
	if err != nil || strings.Join(strings.Fields(got), " ") != "# 标题 自定义样式 保留正文 ## 二级" {
		t.Fatalf("unexpected Word styles %q: %v", got, err)
	}
}

func TestWordImport(t *testing.T) {
	t.Chdir(t.TempDir())
	const doc = `<document><p><r><t>文档 &amp; 示例</t></r><blip embed="a"/></p></document>`
	const rels = `<Relationships><Relationship Id="a" Target="media/img.png"/><Relationship Id="b" Target="../bad"/></Relationships>`
	img := bytes.Repeat([]byte("test"), 65536)
	name := wordFixture(t, doc, rels, img)
	markdown, err := Docx2md(name, false)
	if err != nil || !strings.Contains(markdown, "文档 &amp; 示例") {
		t.Fatalf("%q: %v", markdown, err)
	}
	_, after, ok := strings.Cut(markdown, "![](/")
	path, _, _ := strings.Cut(after, ")")
	got, err := os.ReadFile(filepath.FromSlash(path))
	if !ok || err != nil || !bytes.Equal(got, img) {
		t.Fatal("missing or truncated image", err)
	}
	if embedded, err := Docx2md(name, true); err != nil || !strings.Contains(embedded, "data:image/png;base64,") {
		t.Fatal("embed failed", err)
	}

	repeated := strings.Replace(doc, "</p>", `<blip embed="a"/></p>`, 1)
	dup, discard, err := PrepareDocx(wordFixture(t, repeated, rels, img), false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(dup, "/1.png)") != 2 {
		t.Fatal("media was extracted twice", dup)
	}
	discard()
	bad := strings.Replace(doc, "</p>", `<blip embed="b"/></p>`, 1)
	if _, err := Docx2md(wordFixture(t, bad, rels, img), false); err == nil {
		t.Fatal("invalid target accepted")
	}
	dirs, err := os.ReadDir("uploads")
	if err != nil || len(dirs) != 1 {
		t.Fatal("unexpected partial files", dirs, err)
	}
	if _, err := Docx2md(wordFixture(t, strings.Repeat("<p>", 130), rels, nil), false); !errors.Is(err, errDocxLimit) {
		t.Fatal(err)
	}
	if _, err := Docx2md(wordFixture(t, doc, "<invalid>", nil), false); err == nil {
		t.Fatal("invalid relationships accepted")
	}

	r, err := zip.OpenReader(name)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	f := findFile(r.File, "word/media/img.png")
	n := int64(len(img))
	zf := file{remaining: 2*n - 1}
	if err := zf.copyPart(f, io.Discard, n-1); !errors.Is(err, errDocxLimit) {
		t.Fatal("per-part limit", err)
	}
	if err := zf.copyPart(f, io.Discard, n); err != nil {
		t.Fatal("exact limit", err)
	}
	if err := zf.copyPart(f, io.Discard, n); !errors.Is(err, errDocxLimit) {
		t.Fatal("total limit", err)
	}
}
