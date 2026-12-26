package models

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestQuotedSearchTable(t *testing.T) {
	for _, name := range []string{"2025_documents", "TeSt_blogs", "site-2_t_content_reverse_index"} {
		if got, err := quotedTable(name); err != nil || got != escape_name(name) {
			t.Errorf("quotedTable(%q) = %q, %v", name, got, err)
		}
	}
	for _, name := range []string{"", "db.documents", "two words", "a\"b", "a`b", "a;b"} {
		if _, err := quotedTable(name); err == nil {
			t.Errorf("accepted invalid table name %q", name)
		}
	}
}

func TestLinkedBlogRelease(t *testing.T) {
	body := "<p>wiki-bottom in text</p>"
	for _, release := range []string{body, body + documentFooterStart + "author</div>", body + "<div class='wiki-bottom other'>editor</div>"} {
		if got := linkedBlogRelease(release); got != body {
			t.Errorf("linked blog body = %q, want %q", got, body)
		}
	}
}

func TestExportInvalidation(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	names := []string{"book.pdf", "book.epub"}
	job := &exportJob{bookID: -1}
	exportJobs[job.bookID] = job
	t.Cleanup(func() { delete(exportJobs, job.bookID) })
	write := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(src, name), []byte("book"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(names[0])
	if err := job.publish(src, dst, names); err == nil {
		t.Fatal("missing converter output accepted")
	}
	if entries, err := os.ReadDir(dst); err != nil || len(entries) != 0 {
		t.Fatal("incomplete book became visible")
	}
	write(names[1])
	// A release or deletion invalidates the job while the converter is running.
	doc := &Document{BookId: job.bookID}
	doc.invalidateExports()
	if err := job.publish(src, dst, names); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(dst); err != nil || len(entries) != 0 {
		t.Fatal("invalidated book became visible")
	}
	next := &exportJob{bookID: doc.BookId}
	exportJobs[next.bookID] = next
	if err := next.publish(src, dst, names); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(dst); err != nil || len(entries) != 2 {
		t.Fatal("new book not published")
	}
}

func TestExportBody(t *testing.T) {
	dir := t.TempDir()
	raw := strings.Repeat("<div>", 509) + "正文" + strings.Repeat("</div>", 509)
	release, _, err := parsePublication(raw)
	if err != nil {
		t.Fatal(err)
	}
	got, err := exportBody(release, dir)
	if err != nil || !strings.Contains(got, raw) {
		t.Fatalf("publishable body should remain HTML: %v", err)
	}
	got, err = exportBody(strings.Repeat("<div>", 520)+"旧正文", dir)
	if err != nil || strings.Contains(got, "<div>") || !strings.Contains(got, "旧正文") {
		t.Fatal("unreadable legacy content must be exported as text")
	}
	got, err = exportBody(`<p>正文</p><div class="wiki-bottom">作者</div>`, dir)
	if err != nil || got != "<p>正文</p>" {
		t.Fatalf("unexpected export body %q: %v", got, err)
	}
}

func TestDocumentPublicationFailure(t *testing.T) {
	const published = "<p>上次发布</p>"
	draft := strings.Repeat("<div>", 520) + "新正文" + strings.Repeat("</div>", 520)
	doc := Document{Release: published, Content: draft, Markdown: "新正文"}
	if err := doc.ReleaseContent(); err == nil {
		t.Fatal("expected publication to fail before writing to the database")
	}
	if doc.Release != published || doc.Content != draft || doc.Markdown != "新正文" {
		t.Fatal("failed publication changed the draft or the previous release")
	}
	doc.Content = PendingPreview
	if err := doc.ReleaseContent(); err == nil || doc.Release != published {
		t.Fatal("bulk publication should skip unrendered drafts")
	}
	doc.Release = draft
	doc.Processor()
	if strings.Contains(doc.Release, "<div>") || !strings.Contains(doc.Release, "新正文") {
		t.Fatal("legacy content should be readable as plain text")
	}
}
