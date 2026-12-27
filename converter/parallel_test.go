package converter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The external processes fail independently. No failure may be lost when the
// EPUB copy succeeds, even when all formats run at once.
func TestParallelConversionResults(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	c := Converter{BasePath: t.TempDir(), OutputPath: t.TempDir(), Debug: true, ProcessNum: 4}
	c.Config.Format = []string{"pdf", "docx", "mobi", "epub"}
	c.Config.Toc = []Toc{{Id: 1, Link: "1.html", Title: "中文目录"}}
	if err := os.WriteFile(filepath.Join(c.BasePath, "1.html"), []byte("<p>正文</p>"), 0600); err != nil {
		t.Fatal(err)
	}
	err := c.Convert()
	if err == nil {
		t.Fatal("missing conversion errors")
	}
	for _, format := range []string{"pdf", "docx", "mobi"} {
		if !strings.Contains(err.Error(), format+":") {
			t.Errorf("missing %s failure: %v", format, err)
		}
	}
	if fi, err := os.Stat(filepath.Join(c.OutputPath, "output", "book.epub")); err != nil || fi.Size() == 0 {
		t.Fatal("successful EPUB output missing", err)
	}
}
