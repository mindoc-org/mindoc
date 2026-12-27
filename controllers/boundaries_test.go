package controllers

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestLoginReturnURL(t *testing.T) {
	for raw, want := range map[string]string{
		"/":                                 "/",
		"/wiki/docs/guide?q=a%2Bb#part":     "/wiki/docs/guide?q=a%2Bb#part",
		"https://DOCS.example:8443/wiki/文章": "/wiki/%E6%96%87%E7%AB%A0",
		"/?q=https%3A%2F%2Fexample.org":     "/?q=https%3A%2F%2Fexample.org",
		"/docs/%00page":                     "",
		"/docs/a%2Fb":                       "/docs/a%2Fb",
		"https://other.example/wiki":        "",
		"https://docs.example:8443@other.example/wiki": "",
		"https://other.example@docs.example:8443/wiki": "",
		"//other.example":     "",
		"/%2Fother.example":   "",
		"/%5Cother.example":   "",
		"/%09/other.example":  "",
		"%2Fwiki":             "",
		"/%0d%0aHeader":       "",
		"javascript:alert(1)": "",
	} {
		if got := localReturnURL(raw, "docs.example:8443"); got != want {
			t.Errorf("target %q: got %q want %q", raw, got, want)
		}
	}
}

func TestConcurrentDocumentUploads(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, err := writer.CreateFormFile("file", "sample.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = part.Write([]byte("content")); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	form, err := multipart.NewReader(&buf, writer.Boundary()).ReadForm(1024)
	if err != nil {
		t.Fatal(err)
	}
	defer form.RemoveAll()
	header := form.File["file"][0]
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			path := fmt.Sprintf("wiki/files/%d.txt", i)
			if err := saveUpload(root, header, path); err != nil {
				t.Error(err)
				return
			}
			if err := saveUpload(root, header, path); !os.IsExist(err) {
				t.Error("collision", err)
			}
			if data, err := root.ReadFile(path); err != nil || string(data) != "content" {
				t.Error("upload lost", err)
			}
		})
	}
	wg.Wait()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root.Name(), "outside")); err != nil {
		t.Log("symlink unavailable", err)
		return
	}
	if err := saveUpload(root, header, "outside/files/escaped.txt"); err == nil {
		t.Error("upload left root")
	}
	if _, err := os.Stat(filepath.Join(outside, "files")); !os.IsNotExist(err) {
		t.Error("created directory outside uploads", err)
	}
}
