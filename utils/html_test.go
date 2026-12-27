package utils

import (
	"strings"
	"testing"

	"github.com/beego/beego/v2/server/web"
)

func TestSafetyProcessorRejectsUnparseableHTML(t *testing.T) {
	input := strings.Repeat("<div>", 520) + "正文" + strings.Repeat("</div>", 520)
	if filtered, err := FilterHTML(input); err == nil || filtered != "" {
		t.Fatal("invalid HTML must not produce publishable output")
	}
	for _, got := range []string{SafetyProcessor(input), FilterEditorHTML(input)} {
		if strings.Contains(got, "<div>") || !strings.Contains(got, "正文") {
			t.Fatal("an unparseable document should be displayed as text")
		}
	}
}

func TestEditorFragmentPreservesSourceLayout(t *testing.T) {
	const input = `<p>原文 <a href="https://example.com">外链</a></p>`
	if got := FilterEditorHTML(input + "<form>removed</form>"); got != input {
		t.Fatalf("unexpected comparison fragment: %s", got)
	}
}

func TestSafetyProcessor(t *testing.T) {
	original := web.AppConfig.DefaultString("baseurl", "")
	t.Cleanup(func() { web.AppConfig.Set("baseurl", original) })
	web.AppConfig.Set("baseurl", "https://docs.example.org")

	input := `<div class="markdown-toc">目录</div><h1>标题</h1>` +
		`<a href="/docs/start">站内</a><a href="https://example.com">站外</a>` +
		`<pre><code>&lt;tag&gt; &amp; 中文</code></pre>` +
		`<form>filtered-form</form><script>filtered-script</script><p onclick="filtered-event">正文</p>`
	got := SafetyProcessor(input)
	for _, want := range []string{
		`<div class="whole-article-wrap"><div class="markdown-toc">目录</div><div class="markdown-article"><h1>标题</h1>`,
		`<a href="/docs/start">站内</a>`,
		`<a href="https://example.com" target="_blank">站外</a>`,
		`<pre><code>&lt;tag&gt; &amp; 中文</code></pre>`,
		`<p>正文</p>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	if strings.Contains(got, "filtered-") {
		t.Errorf("unexpected form, script or event handler: %s", got)
	}
	if again := SafetyProcessor(got); again != got {
		t.Errorf("reading a published document changed its HTML: %s", again)
	}
}
