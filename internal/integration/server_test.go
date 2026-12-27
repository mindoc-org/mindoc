package integration

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Run the real startup sequence against an isolated SQLite installation.
func startServer(t *testing.T, dir string, public bool, extraEnv ...string) (string, func(string) error) {
	t.Helper()
	root := filepath.Join("..", "..")
	binary := filepath.Join(dir, "mindoc.exe")
	build := exec.Command("go", "build", "-mod=readonly", "-o", binary, ".")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	for _, path := range []string{"conf/lang", "views", "static/fonts", "lib/jieba"} {
		check(t, os.CopyFS(filepath.Join(dir, path), os.DirFS(filepath.Join(root, path))))
	}
	config, err := os.ReadFile(filepath.Join(root, "conf/app.conf.example"))
	check(t, err)
	check(t, os.WriteFile(filepath.Join(dir, "conf/app.conf"), config, 0600))
	check(t, os.Mkdir(filepath.Join(dir, "database"), 0700))
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	check(t, err)
	addr := listener.Addr().String()
	check(t, listener.Close())

	// Never inherit a developer's database, cache, session or server settings.
	env := []string{
		"MINDOC_ADDR=127.0.0.1", "MINDOC_PORT=" + strings.TrimPrefix(addr, "127.0.0.1:"),
		"MINDOC_CACHE=true", "MINDOC_CACHE_PROVIDER=file", "MINDOC_CONFIG_AUTO_DELAY=0",
		"MINDOC_ENABLE_EXPORT=true",
	}
	for _, item := range extraEnv {
		env = append(env, strings.ReplaceAll(item, "{listen}", addr))
	}
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if !strings.HasPrefix(strings.ToUpper(key), "MINDOC_") && !strings.EqualFold(key, "BEEGO_RUNMODE") {
			env = append(env, entry)
		}
	}

	run := func(command string) error {
		t.Helper()
		cmd := exec.Command(binary, command)
		cmd.Dir, cmd.Env = dir, env
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("%s: %w\n%s", command, err, out)
		}
		return nil
	}
	check(t, run("install"))
	db, err := sql.Open("sqlite3", filepath.Join(dir, "database/mindoc.db"))
	check(t, err)
	if public {
		// Start with an existing installation predating published Markdown snapshots.
		_, err = db.Exec("ALTER TABLE md_documents DROP COLUMN published_markdown")
		check(t, err)
	}
	_, err = db.Exec(`
		UPDATE md_options SET option_value='false' WHERE option_name='ENABLED_CAPTCHA';
		UPDATE md_books SET auto_release=1, is_use_first_document=1, is_download=0 WHERE identify='mindoc';
		UPDATE md_options SET option_value=? WHERE option_name='ENABLE_ANONYMOUS';`, strconv.FormatBool(public))
	check(t, db.Close())
	check(t, err)

	logPath := filepath.Join(dir, "test-server.log")
	logs, err := os.Create(logPath)
	check(t, err)
	t.Cleanup(func() { _ = logs.Close() })
	server := exec.Command(binary)
	server.Dir, server.Env = dir, env
	server.Stdout, server.Stderr = logs, logs
	check(t, server.Start())
	t.Cleanup(func() {
		_ = server.Process.Kill()
		_ = server.Wait()
		if t.Failed() {
			data, _ := os.ReadFile(logPath)
			t.Log(string(data))
		}
	})
	deadline := time.Now().Add(15 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", addr, time.Second)
		if err == nil {
			conn.Close()
			return "http://" + addr, run
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestDocumentLifecycle(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a local MinDoc server")
	}
	dir := t.TempDir()
	base, run := startServer(t, dir, false, "MINDOC_WORKWEIXIN_CORPID=local-test")
	jar, err := cookiejar.New(nil)
	check(t, err)
	client := http.Client{
		Jar: jar, Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	defer client.CloseIdleConnections()
	request := func(path string, form url.Values, status int) string {
		t.Helper()
		var res *http.Response
		var err error
		if form == nil {
			res, err = client.Get(base + path)
		} else {
			res, err = client.PostForm(base+path, form)
		}
		check(t, err)
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		check(t, err)
		if res.StatusCode != status {
			t.Fatalf("%s: got %d, want %d, body %.250s", path, res.StatusCode, status, body)
		}
		return string(body)
	}
	post := func(path string, form url.Values, code int) {
		t.Helper()
		body := request(path, form, http.StatusOK)
		var result struct{ ErrCode *int }
		check(t, json.Unmarshal([]byte(body), &result))
		if result.ErrCode == nil || *result.ErrCode != code {
			t.Fatalf("%s: want errcode %d, got %.250s", path, code, body)
		}
	}

	const api = "/api/mindoc/content/1"
	request("/manager", nil, 302)
	request(api, nil, 302)
	request("/auth2/callback/workwx?code=test&state=expired", nil, 403)
	request("/login", nil, 200)
	post("/find_password", url.Values{"email": {"one@example.org,two@example.org"}}, 6004)
	db, err := sql.Open("sqlite3", filepath.Join(dir, "database/mindoc.db")+"?_busy_timeout=5000")
	check(t, err)
	defer db.Close()
	const legacy = "MTIzNDU2Nzg5MA==$1$bf9ce54f09b8fbf9d0b28a52ca04d8b1ce333121856c488c76cea70b$abababababababababababababababababababababababababababababababab"
	_, err = db.Exec("UPDATE md_members SET password=? WHERE account='admin'", legacy)
	check(t, err)
	storedPassword := func() string {
		var digest string
		check(t, db.QueryRow("SELECT password FROM md_members WHERE account='admin'").Scan(&digest))
		return digest
	}
	post("/login", url.Values{"account": {"admin"}, "password": {"wrong"}}, 500)
	if storedPassword() != legacy {
		t.Fatal("failed login changed password")
	}
	request(api, nil, 302)
	post("/login", url.Values{"account": {"admin"}, "password": {"123456"}}, 0)
	// Already signed in, so the callback can validate and consume state
	// without contacting a provider. Never follow the external redirect.
	startFlow := func() string {
		res, err := client.Get(base + "/auth2/redirect/workwx")
		check(t, err)
		res.Body.Close()
		loc, err := res.Location()
		check(t, err)
		state := loc.Query().Get("state")
		if state == "" {
			t.Fatal("missing state")
		}
		return "/auth2/callback/workwx?code=test&state=" + url.QueryEscape(state)
	}
	tabA, tabB := startFlow(), startFlow()
	request(tabB, nil, 302)
	request(tabA, nil, 302)
	request(tabB, nil, 403)
	post("/auth2/account/auto/workwx", url.Values{}, 400)
	post("/auth2/account/bind/workwx", url.Values{"flow": {"unknown"}}, 400)
	if !strings.HasPrefix(storedPassword(), "$argon2id$") {
		t.Error("legacy password not migrated")
	}
	request("/manager", nil, 200)
	for raw, want := range map[string]string{
		"/docs/mindoc/1?view=full#part": "/docs/mindoc/1?view=full#part",
		base + "/manager":               "/manager",
		"//other.example/":              "/",
		"/%09/other.example/":           "/",
		"https://other.example/":        "/",
	} {
		resp, err := client.Get(base + "/login?url=" + url.QueryEscape(raw))
		check(t, err)
		resp.Body.Close()
		loc, err := resp.Location()
		check(t, err)
		if resp.StatusCode != 302 || loc.String() != base+want {
			t.Errorf("login return %q: got %s", raw, loc)
		}
	}
	var upload bytes.Buffer
	form := multipart.NewWriter(&upload)
	check(t, form.WriteField("identify", "mindoc"))
	check(t, form.WriteField("doc_id", "1"))
	part, err := form.CreateFormFile("editormd-image-file", "中文图片.png")
	check(t, err)
	_, err = part.Write([]byte("image bytes"))
	check(t, err)
	check(t, form.Close())
	response, err := client.Post(base+"/api/upload", form.FormDataContentType(), &upload)
	check(t, err)
	var uploaded struct {
		Success int
		URL     string
	}
	check(t, json.NewDecoder(response.Body).Decode(&uploaded))
	response.Body.Close()
	if uploaded.Success != 1 || !strings.HasPrefix(uploaded.URL, "/uploads/mindoc/images/m_") || request(uploaded.URL, nil, 200) != "image bytes" {
		t.Fatalf("editor upload unavailable: %+v", uploaded)
	}
	post("/setting", url.Values{"email": {"user@example.org\r\ninvalid"}}, 601)
	post("/manager/users/edit/1", url.Values{"email": {"user@example.org,other@example.org"}}, 6004)
	// Let startup indexing and subsequent asynchronous updates finish before
	// overwriting the same index entries or running a full rebuild.
	waitIndex := func(kind, id int, word string) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for {
			var count int
			check(t, db.QueryRow(`SELECT count(*) FROM md_t_content_reverse_index
				WHERE content_type=? AND content_id=? AND (?='' OR word=?)`, kind, id, word, word).Scan(&count))
			if count > 0 {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("index missing for type %d, id %d, word %q", kind, id, word)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	waitIndex(1, 1, "")
	deep := strings.Repeat("<div>", 520) + "嵌套内容" + strings.Repeat("</div>", 520)
	_, err = db.Exec("UPDATE md_documents SET release=? WHERE document_id=1", deep)
	check(t, err)
	home := request("/docs/mindoc", nil, 200)
	if !strings.Contains(home, "&lt;div&gt;嵌套内容") || strings.Contains(home, deep) {
		t.Fatal("invalid legacy HTML must be displayed as text")
	}
	_, err = db.Exec("UPDATE md_members SET real_name='作者 <A> & B' WHERE member_id=1")
	check(t, err)
	content := url.Values{
		"markdown": {"# 回归测试"},
		"html":     {"<h1>回归测试</h1><p>MinDoc &amp; Go</p><p>publishedmarker</p>"},
		"version":  {"-1"},
	}
	post(api, content, 6005)
	content.Set("cover", "yes")
	post(api, content, 0)
	// Wait on the database-backed API before requesting the read page.
	type document struct {
		Release, Markdown, Content, Identify string
	}
	load := func() document {
		t.Helper()
		var result struct{ Data document }
		check(t, json.Unmarshal([]byte(request(api, nil, 200)), &result))
		return result.Data
	}
	waitPublished := func(marker string) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for {
			doc := load()
			if strings.Contains(doc.Release, marker) {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("document did not publish %q", marker)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	waitPublished("<h1>回归测试</h1>")
	waitIndex(1, 1, "publishedmarker")
	if !strings.Contains(load().Release, "作者 &lt;A&gt; &amp; B") {
		t.Fatal("footer name must be rendered as text")
	}
	if load().Markdown != "# 回归测试" {
		t.Fatal("saved Markdown missing")
	}
	// A second publisher may update the release without advancing the draft version.
	_, err = db.Exec("UPDATE md_documents SET release='database-only' WHERE document_id=1")
	check(t, err)
	page := request("/docs/mindoc/1", nil, 200)
	if !strings.Contains(page, "database-only") || strings.Contains(page, "publishedmarker") {
		t.Fatal("read page used a withdrawn publication")
	}
	content.Set("html", "<p>更新后的正文</p>")
	post(api, content, 0)
	waitPublished("更新后的正文")
	if !strings.Contains(request("/docs/mindoc/1", nil, 200), "更新后的正文") {
		t.Fatal("republishing did not refresh the cached document")
	}
	const pendingHTML = "<!--mindoc:preview-pending-->"
	for _, draft := range []string{"待预览", "    first line\n\nsecond  \n", ""} {
		post(api, url.Values{"cover": {"yes"}, "markdown": {draft}, "html": {pendingHTML}}, 6012)
		if got := load(); got.Markdown != draft || got.Content != pendingHTML || !strings.Contains(got.Release, "更新后的正文") {
			t.Fatal("preview fallback changed the published document or lost the draft")
		}
	}
	// Advance the revision after the draft write but before its asynchronous publication.
	_, err = db.Exec(`CREATE TRIGGER advance_version AFTER UPDATE OF markdown ON md_documents
		WHEN NEW.markdown='pending' BEGIN
		UPDATE md_documents SET version=NEW.version+1, markdown='newest', content='<p>newest</p>',
		release='<p>newest</p>', published_markdown='newest' WHERE document_id=NEW.document_id; END`)
	check(t, err)
	post(api, url.Values{"markdown": {"pending"}, "html": {"<p>pending</p>"}, "cover": {"yes"}}, 0)
	deadline := time.Now().Add(10 * time.Second)
	for {
		logData, err := os.ReadFile(filepath.Join(dir, "test-server.log"))
		check(t, err)
		if bytes.Contains(logData, []byte("编辑版本已变化")) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("outdated publication was not rejected")
		}
		time.Sleep(50 * time.Millisecond)
	}
	var snapshot string
	check(t, db.QueryRow("SELECT published_markdown FROM md_documents WHERE document_id=1").Scan(&snapshot))
	if snapshot != "newest" || load().Release != "<p>newest</p>" {
		t.Fatal("older publication overwrote a newer release")
	}
	_, err = db.Exec("DROP TRIGGER advance_version")
	check(t, err)
	post(api, content, 0)
	waitPublished("更新后的正文")

	const edit = "/manage/blogs/edit/"
	post("/manage/blogs/setting/", url.Values{"title": {"文章"}}, 0)
	waitIndex(2, 1, "")
	post(edit, url.Values{"blogId": {"1"}, "content": {"文章"}, "htmlContent": {"<p>原文</p><p>publishedblog</p>"}}, 0)
	waitIndex(2, 1, "publishedblog")
	post(edit, url.Values{"blogId": {"1"}, "content": {"预览待恢复"}, "htmlContent": {pendingHTML}}, 6012)
	var pending, published string
	check(t, db.QueryRow("SELECT blog_content,blog_release FROM md_blogs WHERE blog_id=1").Scan(&pending, &published))
	if pending != "预览待恢复" || !strings.Contains(published, "publishedblog") || strings.Contains(published, "预览待恢复") {
		t.Fatal("unavailable preview must only update the draft")
	}
	post(edit, url.Values{"blogId": {"1"}, "content": {"新草稿 &amp; <示例>"}, "htmlContent": {deep}}, 6012)
	var draft, release string
	check(t, db.QueryRow("SELECT blog_content,blog_release FROM md_blogs WHERE blog_id=1").Scan(&draft, &release))
	if draft != "新草稿 &amp; <示例>" || !strings.Contains(release, "<p>原文</p>") || strings.Contains(release, deep) {
		t.Fatal("failed blog publication lost the draft or replaced previous content")
	}
	editor := request(edit+"1", nil, 200)
	if !strings.Contains(editor, "新草稿 &amp;amp; &lt;示例&gt;") {
		t.Fatal("editor did not preserve draft source in its textarea")
	}
	for _, asset := range []string{"/static/katex/katex.min.css", "/static/katex/katex.min.js", "/static/katex/contrib/auto-render.min.js"} {
		if !strings.Contains(editor, asset) {
			t.Fatalf("blog editor is missing KaTeX asset %s", asset)
		}
	}
	if !strings.Contains(request("/blog-1.html", nil, 200), "<p>原文</p>") {
		t.Fatal("failed blog publication changed the reader view")
	}
	before := load()
	post("/manage/blogs/setting/", url.Values{
		"title": {"关联文章"}, "blog_type": {"1"}, "bookIdentify": {"mindoc"}, "documentIdentify": {before.Identify},
	}, 0)
	waitIndex(2, 2, "")
	post(edit, url.Values{"blogId": {"2"}, "content": {"关联预览"}, "htmlContent": {pendingHTML}}, 6012)
	if got := load(); got.Release != before.Release || got.Markdown != "关联预览" || got.Content != pendingHTML {
		t.Fatal("pending preview replaced linked content")
	}
	// A pending linked draft must never appear in an HTML editor as a blank page.
	for _, editor := range []string{"html", "new_html", "froala"} {
		_, err = db.Exec("UPDATE md_books SET editor=? WHERE identify='mindoc'", editor)
		check(t, err)
		var result struct{ ErrCode int }
		check(t, json.Unmarshal([]byte(request(api, nil, 200)), &result))
		if result.ErrCode != 6013 {
			t.Fatalf("%s opened a pending draft as HTML", editor)
		}
		post(api, url.Values{"cover": {"yes"}, "markdown": {""}, "html": {"<p></p>"}}, 6013)
	}
	_, err = db.Exec("UPDATE md_books SET editor='markdown' WHERE identify='mindoc'")
	check(t, err)
	// An HTML tab can still be open after the project switches back to Markdown.
	var staleTab struct{ ErrCode int }
	check(t, json.Unmarshal([]byte(request(api+"?rich_text=1", nil, 200)), &staleTab))
	if staleTab.ErrCode != 6013 {
		t.Fatal("old HTML tab opened a pending draft after the project changed editor")
	}
	post(api, url.Values{"rich_text": {"1"}, "cover": {"yes"}, "html": {"<p></p>"}}, 6013)
	if got := load(); got.Release != before.Release || got.Markdown != "关联预览" || got.Content != pendingHTML {
		t.Fatal("rich text save overwrote pending draft")
	}
	post(edit, url.Values{"blogId": {"2"}, "content": {"关联草稿"}, "htmlContent": {deep}}, 6012)
	if got := load(); got.Release != before.Release || got.Markdown != "关联草稿" || got.Content != deep {
		t.Fatal("failed linked publication must only change the draft")
	}
	post(edit, url.Values{"blogId": {"2"}, "content": {"恢复"}, "htmlContent": {"<p>关联发布</p><form>filtered</form>"}}, 0)
	waitPublished("关联发布")
	if strings.Contains(load().Release, "filtered") {
		t.Fatal("linked document stored unfiltered HTML")
	}

	// Restore uses the stored source for editing but must never publish it directly.
	restore := func(raw string, code int) {
		t.Helper()
		result, err := db.Exec(`INSERT INTO md_document_history
			(document_id, document_name, markdown, content, action, action_name, member_id, modify_at, modify_time, version, is_open, parent_id)
			VALUES (1, '测试', '历史', ?, 'modify', '编辑', 1, 1, CURRENT_TIMESTAMP, 1, 0, 0)`, raw)
		check(t, err)
		id, err := result.LastInsertId()
		check(t, err)
		post("/history/restore", url.Values{"identify": {"mindoc"}, "doc_id": {"1"}, "history_id": {strconv.FormatInt(id, 10)}}, code)
	}
	before = load()
	restore(deep, 6002)
	if load() != before {
		t.Fatal("invalid history changed the draft or the published content")
	}
	var previousSnapshot string
	check(t, db.QueryRow("SELECT published_markdown FROM md_documents WHERE document_id=1").Scan(&previousSnapshot))
	restore(pendingHTML, 0)
	if got := load(); got.Content != pendingHTML || got.Markdown != "历史" || got.Release != before.Release {
		t.Fatal("pending history must restore only the draft")
	}
	check(t, db.QueryRow("SELECT published_markdown FROM md_documents WHERE document_id=1").Scan(&snapshot))
	if snapshot != previousSnapshot {
		t.Fatal("restoring a pending draft changed the published snapshot")
	}
	post(api, url.Values{"cover": {"yes"}, "markdown": {"历史"}, "html": {"<p>重新渲染</p>"}}, 0)
	waitPublished("重新渲染")
	const history = "<p>历史正文</p><form>filtered</form>"
	restore(history, 0)
	waitPublished("历史正文")
	if got := load(); got.Content != history || strings.Contains(got.Release, "filtered") {
		t.Fatal("restore should keep the source and publish only filtered HTML")
	}

	// The original fits the parser limit, but adding the article container exceeds it.
	before = load()
	restore(strings.Repeat("<div>", 510)+"正文"+strings.Repeat("</div>", 510), 6002)
	if load() != before {
		t.Fatal("unreadable wrapped history replaced the previous version")
	}

	// Titles remain searchable after reindexing, even when the first publication failed.
	post("/manage/blogs/setting/", url.Values{"title": {"blogtitle"}}, 0)
	post(edit, url.Values{"blogId": {"3"}, "content": {"blogdraftsecret"}, "htmlContent": {deep}}, 6012)
	waitIndex(2, 3, "blogtitle")
	_, err = db.Exec("UPDATE md_documents SET document_name='doctitle', markdown='docdraftsecret', release='' WHERE document_id=1")
	check(t, err)
	dict := filepath.Join(dir, "lib/jieba/jieba.dict.utf8")
	check(t, os.Rename(dict, dict+".disabled"))
	if err := run("reindex"); err == nil || !strings.Contains(err.Error(), "jieba.dict.utf8") {
		t.Fatalf("missing dictionary not reported: %v", err)
	}
	var remaining int
	check(t, db.QueryRow("SELECT COUNT(*) FROM md_t_content_reverse_index WHERE word='publishedblog'").Scan(&remaining))
	if remaining == 0 {
		t.Fatal("failed preflight cleared existing indexes")
	}
	check(t, os.Rename(dict+".disabled", dict))
	check(t, run("reindex"))
	if !strings.Contains(request("/search-v2?keyword=publishedblog", nil, 200), "原文") {
		t.Fatal("reindex lost the previously published blog content")
	}
	for _, prefix := range []string{"blog", "doc"} {
		page := request("/search-v2?keyword="+prefix+"title", nil, 200)
		if !strings.Contains(page, `class="search-item"`) || strings.Contains(page, prefix+"draftsecret") {
			t.Errorf("%s title should be searchable without exposing the draft", prefix)
		}
		if strings.Contains(request("/search-v2?keyword="+prefix+"draftsecret", nil, 200), `class="search-item"`) {
			t.Errorf("reindex included %s draft", prefix)
		}
	}
	_, err = db.Exec("UPDATE md_blogs SET blog_release=? WHERE blog_id=1", deep)
	check(t, err)
	post("/manage/blogs/setting/", url.Values{
		"id": {"1"}, "title": {"新标题"}, "status": {"password"}, "password": {"fixture"},
	}, 0)
	var title, status, password string
	check(t, db.QueryRow("SELECT blog_title,blog_status,password,blog_release,blog_content FROM md_blogs WHERE blog_id=1").
		Scan(&title, &status, &password, &release, &draft))
	if title != "新标题" || status != "password" || password != "fixture" || release != deep || draft != "新草稿 &amp; <示例>" {
		t.Fatal("metadata update must preserve both document versions")
	}
	request("/logout", nil, 302)
	request(api, nil, 302)
	request("/docs/mindoc/1", nil, 302)
}

func TestLinkedPublication(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a local MinDoc server")
	}
	dir := t.TempDir()
	base, run := startServer(t, dir, true)
	db, err := sql.Open("sqlite3", filepath.Join(dir, "database/mindoc.db")+"?_busy_timeout=5000")
	check(t, err)
	defer db.Close()
	jar, err := cookiejar.New(nil)
	check(t, err)
	editor := &http.Client{Jar: jar, Timeout: 10 * time.Second}
	reader := &http.Client{Timeout: 10 * time.Second}
	defer editor.CloseIdleConnections()
	defer reader.CloseIdleConnections()
	post := func(path string, form url.Values, code int) int {
		t.Helper()
		res, err := editor.PostForm(base+path, form)
		check(t, err)
		defer res.Body.Close()
		var result struct {
			ErrCode *int
			Data    json.RawMessage
		}
		check(t, json.NewDecoder(res.Body).Decode(&result))
		if result.ErrCode == nil || *result.ErrCode != code {
			t.Fatalf("unexpected response from %s, expected code %d", path, code)
		}
		if path == "/api/mindoc/create" {
			var doc struct {
				ID int `json:"doc_id"`
			}
			check(t, json.Unmarshal(result.Data, &doc))
			return doc.ID
		}
		return 0
	}
	get := func(client *http.Client, path string) []byte {
		t.Helper()
		res, err := client.Get(base + path)
		check(t, err)
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		check(t, err)
		return body
	}
	archiveFile := func(client *http.Client, name string) string {
		t.Helper()
		raw := get(client, "/export/mindoc?output=markdown")
		z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		check(t, err)
		for _, f := range z.File {
			if strings.HasSuffix(filepath.ToSlash(f.Name), "/"+name) {
				r, err := f.Open()
				check(t, err)
				defer r.Close()
				b, err := io.ReadAll(r)
				check(t, err)
				return string(b)
			}
		}
		t.Fatal("missing " + name)
		return ""
	}
	markdown := func(client *http.Client) string { return archiveFile(client, "linked.md") }
	post("/login", url.Values{"account": {"admin"}, "password": {"123456"}}, 0)
	create := func(name string, parent int) int {
		return post("/api/mindoc/create", url.Values{"identify": {"mindoc"}, "doc_name": {name}, "doc_identify": {name}, "parent_id": {strconv.Itoa(parent)}}, 0)
	}
	parent := create("parent", 0)
	id := create("linked", parent)
	version := func() string {
		var v string
		check(t, db.QueryRow("SELECT version FROM md_documents WHERE document_id=?", id).Scan(&v))
		return v
	}
	oldVersion := version()
	contentPath := "/api/mindoc/content/" + strconv.Itoa(id)
	_, err = db.Exec("UPDATE md_documents SET book_id=12345 WHERE document_id=?", id)
	check(t, err)
	var result struct{ Errcode int }
	check(t, json.Unmarshal(get(editor, contentPath), &result))
	if result.Errcode != 6004 {
		t.Fatal("GET must check project membership before returning drafts")
	}
	_, err = db.Exec("UPDATE md_documents SET book_id=1 WHERE document_id=?", id)
	check(t, err)
	post("/manage/blogs/setting/", url.Values{"title": {"linked"}, "blog_type": {"1"}, "bookIdentify": {"mindoc"}, "documentIdentify": {"linked"}}, 0)
	save := func(text, html string, code int) {
		t.Helper()
		post("/manage/blogs/edit/", url.Values{"blogId": {"1"}, "content": {text}, "htmlContent": {html}}, code)
	}
	save("published", "<p>published</p>", 0)
	post(contentPath, url.Values{"version": {oldVersion}, "markdown": {"stale"}}, 6005)
	linkedVersion := version()
	// A legacy customised template cannot supply the linked revision.
	post("/manage/blogs/edit/", url.Values{"blogId": {"1"}, "cover": {"no"}, "content": {"stale"}}, 6005)
	editorHTML := string(get(editor, "/manage/blogs/edit/1"))
	head, _, _ := strings.Cut(editorHTML, "</head>")
	if !strings.Contains(strings.ReplaceAll(head, " ", ""), "window.documentVersion="+linkedVersion+";") {
		t.Fatal("linked editor did not initialize the document version")
	}
	save("draft", strings.Repeat("<div>", 520), 6012)
	post("/manage/blogs/edit/", url.Values{"blogId": {"1"}, "documentVersion": {linkedVersion}, "content": {"stale"}}, 6005)
	if markdown(editor) != "draft" || markdown(reader) != "published" {
		t.Error("editor and reader exports must use different revisions")
	}
	if _, err := os.Stat(filepath.Join(dir, "uploads/books/1/book.zip")); !os.IsNotExist(err) {
		t.Error("private archive left in public uploads")
	}
	upload := filepath.Join(dir, "uploads/mindoc")
	check(t, os.MkdirAll(upload, 0700))
	check(t, os.WriteFile(filepath.Join(upload, "sample.png"), []byte("image"), 0600))
	const escaped = `![a\]b](https://img.example/a%20\(b\).png "image")`
	_, err = db.Exec("UPDATE md_documents SET published_markdown=? WHERE document_id=?", escaped, id)
	check(t, err)
	if got := markdown(reader); got != escaped {
		t.Errorf("remote Markdown changed: %q", got)
	}
	_, err = db.Exec(`UPDATE md_documents SET published_markdown=NULL, release='<p>legacy</p><img src="/uploads/mindoc/sample.png">' WHERE document_id=?`, id)
	check(t, err)
	if body := markdown(reader); strings.Contains(body, "draft") || !strings.Contains(body, "../uploads/mindoc/sample.png") ||
		archiveFile(reader, "uploads/mindoc/sample.png") != "image" {
		t.Fatalf("legacy export should use published HTML and offline images: %s", body)
	}
	_, err = db.Exec(`UPDATE md_documents SET published_markdown='published', release='<p>published</p>' WHERE document_id=?`, id)
	check(t, err)
	// Simulate losing the second update after the first one succeeded.
	_, err = db.Exec(`CREATE TRIGGER skip_blog BEFORE UPDATE ON md_blogs BEGIN SELECT RAISE(IGNORE); END`)
	check(t, err)
	save("rollback", "<p>rollback</p>", 6011)
	if markdown(editor) != "draft" || markdown(reader) != "published" {
		t.Fatal("partial linked publication")
	}
	_, err = db.Exec("DROP TRIGGER skip_blog")
	check(t, err)
	save("recovered", "<p>recovered</p>", 0)
	beforeDocumentSave := version()
	post(contentPath, url.Values{"version": {beforeDocumentSave}, "markdown": {"recovered"}, "html": {"<p>recovered</p>"}}, 0)
	post("/manage/blogs/edit/", url.Values{"blogId": {"1"}, "documentVersion": {beforeDocumentSave}, "content": {"stale"}}, 6005)
	paths := []string{"/docs/mindoc/linked", "/docs/mindoc/" + strconv.Itoa(id)}
	for _, path := range paths {
		if !bytes.Contains(get(reader, path), []byte("recovered")) {
			t.Fatalf("missing release at %s", path)
		}
	}
	post("/manage/blogs/setting/", url.Values{"title": {"visibilitytest"}}, 0)
	post("/manage/blogs/edit/", url.Values{"blogId": {"2"}, "content": {"limitedbody"}, "htmlContent": {"<p>limitedbody</p>"}}, 0)
	// Changes made by a different instance may leave a public cache entry
	// behind. Check the real anonymous route, even with an unchanged version.
	if !bytes.Contains(get(reader, "/blog-2.html"), []byte("limitedbody")) {
		t.Fatal("public blog did not load")
	}
	for _, status := range []string{"private", "draft", "password"} {
		_, err := db.Exec("UPDATE md_blogs SET blog_status=?, password='test' WHERE blog_id=2", status)
		check(t, err)
		if bytes.Contains(get(reader, "/blog-2.html"), []byte("limitedbody")) {
			t.Fatalf("cached blog remained public after change to %s", status)
		}
	}
	// The owner changes the password after a reader has unlocked the article.
	guestJar, err := cookiejar.New(nil)
	check(t, err)
	guest := &http.Client{Jar: guestJar, Timeout: 10 * time.Second}
	defer guest.CloseIdleConnections()
	check(t, os.WriteFile(filepath.Join(dir, "attachment.txt"), []byte("protected attachment"), 0600))
	_, err = db.Exec(`INSERT INTO md_attachment(attachment_id,book_id,document_id,file_name,file_path,file_size,http_path,file_ext,create_time,create_at)
	VALUES (901,0,2,'attachment.txt','attachment.txt',20,'','txt',CURRENT_TIMESTAMP,1)`)
	check(t, err)
	unlock := func(password string) {
		t.Helper()
		res, err := guest.PostForm(base+"/blog-2.html", url.Values{"password": {password}})
		check(t, err)
		res.Body.Close()
		if !bytes.Contains(get(guest, "/blog-2.html"), []byte("limitedbody")) || string(get(guest, "/blog-attach/2/901")) != "protected attachment" {
			t.Fatal("correct password did not unlock content")
		}
	}
	unlock("test")
	post("/manage/blogs/setting/", url.Values{"id": {"2"}, "title": {"visibilitytest"}, "status": {"password"}, "password": {"changed"}}, 0)
	if bytes.Contains(get(guest, "/blog-2.html"), []byte("limitedbody")) {
		t.Error("old password grant still reads article")
	}
	res, err := guest.Get(base + "/blog-attach/2/901")
	check(t, err)
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("old password grant download: %d", res.StatusCode)
	}
	unlock("changed")
	const search = "/api/search-v2?keyword=visibilitytest"
	for _, status := range []string{"password", "private", "draft"} {
		post("/manage/blogs/setting/", url.Values{"id": {"2"}, "title": {"visibilitytest"}, "status": {status}, "password": {"test"}}, 0)
		deadline := time.Now().Add(10 * time.Second)
		for !bytes.Contains(get(editor, search), []byte("limitedbody")) {
			if time.Now().After(deadline) {
				t.Fatalf("author cannot search %s blog", status)
			}
			time.Sleep(100 * time.Millisecond)
		}
		for _, path := range []string{"/search-v2?keyword=visibilitytest", "/blogs", "/blog-2.html"} {
			if bytes.Contains(get(reader, path), []byte("limitedbody")) {
				t.Fatalf("anonymous response included %s content at %s", status, path)
			}
		}
		if status != "password" && bytes.Contains(get(reader, "/blog-1.html"), []byte("visibilitytest")) {
			t.Fatalf("navigation disclosed %s blog title", status)
		}
	}
	post("/manage/blogs/setting/", url.Values{"id": {"2"}, "title": {"visibilitytest"}, "status": {"public"}, "blog_type": {"1"}, "bookIdentify": {"mindoc"}, "documentIdentify": {"linked"}}, 0)
	_, err = db.Exec("UPDATE md_blogs SET blog_release='oldbody' WHERE blog_id=2")
	check(t, err)
	check(t, run("reindex"))
	for _, path := range []string{"/search-v2", "/search"} {
		if !bytes.Contains(get(reader, path+"?keyword=visibilitytest"), []byte("recovered")) {
			t.Fatalf("anonymous search did not show the public linked article at %s", path)
		}
	}
	for _, keyword := range []string{"visibilitytest", "recovered"} {
		data := get(editor, "/api/search-v2?keyword="+keyword)
		var response struct {
			Data struct {
				Lists []struct {
					BlogID  int `json:"blog_id"`
					Content string
				}
			}
		}
		check(t, json.Unmarshal(data, &response))
		found := false
		for _, item := range response.Data.Lists {
			if item.BlogID == 2 && strings.Contains(item.Content, "recovered") {
				found = true
			}
		}
		if !found {
			t.Fatalf("linked search %s did not use current release: %.400s", keyword, data)
		}
	}
	// A public linked blog exposes the article, not the private project's footer.
	_, err = db.Exec(`UPDATE md_books SET privately_owned=1 WHERE book_id=1;
		UPDATE md_blogs SET blog_status='publish' WHERE blog_id=2`)
	check(t, err)
	save("recovered", `<p>recovered publicterm</p><div class="wiki-bottom">footerperson</div>`, 0)
	deadline := time.Now().Add(10 * time.Second)
	for {
		var n int
		check(t, db.QueryRow("SELECT count(*) FROM md_t_content_reverse_index WHERE content_type=2 AND word='publicterm'").Scan(&n))
		if n == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("linked blog incremental indexes missing")
		}
		time.Sleep(50 * time.Millisecond)
	}
	checkFooter := func() {
		t.Helper()
		var indexed int
		check(t, db.QueryRow("SELECT count(*) FROM md_t_content_reverse_index WHERE content_type=2 AND word='footerperson'").Scan(&indexed))
		if indexed != 0 {
			t.Error("linked blog indexed private project footer")
		}
		// The JSON route requires a login even on anonymous sites.
		if body := get(editor, search); !bytes.Contains(body, []byte("publicterm")) || bytes.Contains(body, []byte("footerperson")) {
			t.Error("linked article missing or includes private footer in search API")
		}
	}
	checkFooter()
	check(t, run("reindex"))
	checkFooter()
	for _, path := range []string{"/search", "/search-v2"} {
		body := get(reader, path+"?keyword=visibilitytest")
		if !bytes.Contains(body, []byte("recovered")) || bytes.Contains(body, []byte("footerperson")) {
			t.Errorf("legacy public blog missing or includes private footer at %s", path)
		}
		if bytes.Contains(get(reader, path+"?keyword=footerperson"), []byte("visibilitytest")) {
			t.Errorf("private footer matched linked blog at %s", path)
		}
	}
	_, err = db.Exec("UPDATE md_books SET book_password='ReaderPass', private_token='ReaderToken' WHERE book_id=1")
	check(t, err)
	for _, mode := range []string{"password", "token"} {
		jar, err := cookiejar.New(nil)
		check(t, err)
		guest := &http.Client{Jar: jar, Timeout: 10 * time.Second}
		if bytes.Contains(get(guest, paths[0]), []byte("publicterm")) {
			t.Fatal("private document visible before authorization")
		}
		if mode == "password" {
			resp, err := guest.PostForm(base+"/docs/mindoc/check-password", url.Values{"bPassword": {"ReaderPass"}})
			check(t, err)
			resp.Body.Close()
		} else {
			get(guest, paths[0]+"?token=ReaderToken")
		}
		if !bytes.Contains(get(guest, paths[1]), []byte("publicterm")) {
			t.Fatal("reading grant lost", mode)
		}
		if bytes.Contains(get(reader, paths[1]), []byte("publicterm")) {
			t.Fatal("reading grant crossed sessions", mode)
		}
		guest.CloseIdleConnections()
	}
	_, err = db.Exec("UPDATE md_books SET privately_owned=0, book_password='', private_token='' WHERE book_id=1")
	check(t, err)
	// A standalone article can have the same ID as the linked document.
	check(t, os.WriteFile(filepath.Join(dir, "linked.txt"), []byte("linked attachment"), 0600))
	_, err = db.Exec(`INSERT INTO md_attachment(attachment_id,book_id,document_id,file_name,file_path,file_size,http_path,file_ext,create_time,create_at)
    VALUES (902,0,?,'attachment.txt','attachment.txt',20,'','txt',CURRENT_TIMESTAMP,1),
           (903,1,?,'linked.txt','linked.txt',17,'','txt',CURRENT_TIMESTAMP,1)`, id, id)
	check(t, err)
	status := func(client *http.Client, path string, expected int) {
		t.Helper()
		r, err := client.Get(base + path)
		check(t, err)
		defer r.Body.Close()
		if r.StatusCode != expected {
			t.Fatalf("%s returned %d, want %d", path, r.StatusCode, expected)
		}
	}
	status(editor, "/blog-attach/1/902", 404)
	post("/api/attach/remove/", url.Values{"attach_id": {"902"}}, 6002)
	status(editor, "/blog-attach/1/903", 200)
	_, err = db.Exec("UPDATE md_members SET role=2 WHERE member_id=1; UPDATE md_relationship SET role_id=3 WHERE member_id=1 AND book_id=1")
	check(t, err)
	status(editor, "/manage/blogs/edit/1", 404)
	post("/manage/blogs/setting/", url.Values{"id": {"1"}, "title": {"detach"}, "blog_type": {"0"}}, 6003)
	post("/manage/blogs/upload", url.Values{"blogId": {"1"}}, 6011)
	post("/manage/blogs/attach/1", url.Values{"attach_id": {"903"}}, 6003)
	save("revoked", "<p>revoked</p>", 6002)
	_, err = db.Exec("UPDATE md_relationship SET role_id=2 WHERE member_id=1 AND book_id=1")
	check(t, err)
	status(editor, "/manage/blogs/edit/1", 200)
	post("/manage/blogs/attach/1", url.Values{"attach_id": {"903"}}, 0)
	status(editor, "/blog-attach/1/903", 404)
	if _, err := os.Stat(filepath.Join(dir, "linked.txt")); !os.IsNotExist(err) {
		t.Error("linked attachment still on disk", err)
	}
	_, err = db.Exec("UPDATE md_members SET role=0 WHERE member_id=1; UPDATE md_relationship SET role_id=0 WHERE member_id=1 AND book_id=1")
	check(t, err)
	_, err = db.Exec("UPDATE md_documents SET document_name=? WHERE document_id=?", "A <B> & C", parent)
	check(t, err)
	navigation := func() string {
		t.Helper()
		req, err := http.NewRequest("GET", base+paths[0], nil)
		check(t, err)
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		resp, err := editor.Do(req)
		check(t, err)
		defer resp.Body.Close()
		var page struct{ Data struct{ Body string } }
		check(t, json.NewDecoder(resp.Body).Decode(&page))
		if !strings.Contains(page.Data.Body, "wiki-bottom-left") {
			t.Fatal("missing navigation")
		}
		return page.Data.Body
	}
	if !strings.Contains(navigation(), "A &lt;B&gt; &amp; C") {
		t.Fatal("previous title is not displayed as text")
	}
	// Missing directory entries must not fall back to the first item's neighbours.
	_, err = db.Exec("UPDATE md_documents SET parent_id=99999 WHERE document_id=?", id)
	check(t, err)
	if strings.Contains(navigation(), "/docs/mindoc/") {
		t.Fatal("orphan document linked to unrelated neighbours")
	}
	_, err = db.Exec("UPDATE md_documents SET parent_id=? WHERE document_id=?", parent, id)
	check(t, err)
	status(editor, paths[0], 200)
	// More terms than SQLite permits in a single parameter list.
	_, err = db.Exec(`WITH RECURSIVE terms(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM terms WHERE n<33000)
		INSERT INTO md_t_content_reverse_index(id,word,content_type,content_id,word_count)
		SELECT 'bulk-'||n,'word'||n,1,?,1 FROM terms`, id)
	check(t, err)
	post("/api/mindoc/delete", url.Values{"identify": {"mindoc"}, "doc_id": {strconv.Itoa(parent)}}, 0)
	var remaining int
	check(t, db.QueryRow("SELECT COUNT(*) FROM md_t_content_reverse_index WHERE content_type=1 AND content_id=?", id).Scan(&remaining))
	if remaining != 0 {
		t.Fatalf("found %d index entries after deletion", remaining)
	}
	for _, path := range []string{"/search?keyword=oldbody", "/search-v2?keyword=recovered"} {
		if bytes.Contains(get(reader, path), []byte(`class="search-item"`)) {
			t.Fatalf("linked article retained deleted document at %s", path)
		}
	}
	for _, path := range paths {
		if bytes.Contains(get(reader, path), []byte("recovered")) {
			t.Fatalf("deleted child still served from %s", path)
		}
	}
}

func TestArchiveAndRememberedLogin(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a local MinDoc server")
	}
	dir := t.TempDir()
	base, _ := startServer(t, dir, false, "MINDOC_CDN_IMG_URL=https://images.example.org/")
	newClient := func() *http.Client {
		jar, err := cookiejar.New(nil)
		check(t, err)
		return &http.Client{Jar: jar, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	client := newClient()
	post := func(path string, data url.Values) *http.Response {
		t.Helper()
		resp, err := client.PostForm(base+path, data)
		check(t, err)
		defer resp.Body.Close()
		var result struct{ ErrCode *int }
		check(t, json.NewDecoder(resp.Body).Decode(&result))
		if result.ErrCode == nil || *result.ErrCode != 0 {
			t.Fatal(path, " rejected")
		}
		return resp
	}
	resp := post("/login", url.Values{"account": {"admin"}, "password": {"123456"}, "is_remember": {"yes"}})
	u, err := url.Parse(base)
	check(t, err)
	var remembered *http.Cookie
	for _, cookie := range resp.Cookies() {
		if cookie.Name == "login" {
			remembered = cookie
		}
	}
	if remembered == nil || !remembered.HttpOnly || remembered.MaxAge != 30*86400 {
		t.Fatal("invalid remember cookie")
	}
	verify := func(c *http.Client, status int) {
		t.Helper()
		resp, err := c.Get(base + "/manager")
		check(t, err)
		defer resp.Body.Close()
		if resp.StatusCode != status {
			t.Fatalf("manager: %d, want %d", resp.StatusCode, status)
		}
	}
	other := newClient()
	other.Jar.SetCookies(u, []*http.Cookie{remembered})
	verify(other, 200)
	db, err := sql.Open("sqlite3", filepath.Join(dir, "database/mindoc.db")+"?_busy_timeout=5000")
	check(t, err)
	defer db.Close()
	for _, kind := range []string{"single", "nested", "word", "collision", "empty"} {
		files := map[string]string{"one.md": "# single\n\n    example"}
		ext := ".zip"
		if kind == "empty" {
			files = map[string]string{"empty.txt": "no documents"}
		} else if kind == "nested" {
			files = map[string]string{"guide/README.md": "# nested\n\n[link](sub.md) ![image](../files/a.png)", "guide/sub.md": "## child", "files/a.png": "fixture"}
		} else if kind == "collision" {
			files = map[string]string{
				"1.md":        "# collision\n\n[section](import-1.md?q=test#part) [dir](guide/README.md) [leaf](guide.md)\n\n[![img](images/my photo.png)](guide.md) [attachment](files/manual.pdf) [original](images/my photo.png)",
				"import-1.md": "# target", "guide/README.md": "# from directory", "guide.md": "# from leaf",
				"images/my photo.png": "image data", "files/manual.pdf": "pdf data",
			}
		} else if kind == "word" {
			ext = ".docx"
			files = map[string]string{"word/document.xml": "<document><p><pPr><pStyle val=\"Heading1\"/></pPr><r><t>word</t></r></p></document>"}
		}
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		for key, value := range map[string]string{"book_name": kind, "identify": kind, "itemId": "1"} {
			check(t, form.WriteField(key, value))
		}
		visibility := 1
		if kind == "single" {
			visibility = 0
		}
		if kind != "nested" {
			check(t, form.WriteField("privately_owned", strconv.Itoa(visibility)))
		}
		if kind == "empty" || kind == "collision" {
			check(t, form.WriteField("wait_for_import", "1"))
		}
		part, err := form.CreateFormFile("import-file", "文档"+ext)
		check(t, err)
		archive := zip.NewWriter(part)
		for path, data := range files {
			w, err := archive.Create(path)
			check(t, err)
			_, err = io.WriteString(w, data)
			check(t, err)
		}
		check(t, archive.Close())
		check(t, form.Close())
		resp, err := client.Post(base+"/book/users/import", form.FormDataContentType(), &body)
		check(t, err)
		reply, err := io.ReadAll(resp.Body)
		check(t, err)
		resp.Body.Close()
		if kind == "empty" {
			if !bytes.Contains(reply, []byte("\"errcode\":6008")) {
				t.Fatalf("failed import reported success: %.300s", reply)
			}
			continue
		}
		if !bytes.Contains(reply, []byte("\"errcode\":0")) {
			t.Fatalf("import: %.300s", reply)
		}
		var total int
		var md string
		deadline := time.Now().Add(8 * time.Second)
		for {
			err = db.QueryRow("SELECT b.doc_count,d.published_markdown FROM md_books b JOIN md_relationship r ON b.book_id=r.book_id JOIN md_documents d ON b.book_id=d.book_id WHERE b.identify=? AND r.member_id=1 AND r.role_id=0 AND d.document_name=? AND d.published_markdown!=''", kind, kind).Scan(&total, &md)
			if err == nil {
				break
			}
			if err != sql.ErrNoRows || time.Now().After(deadline) {
				t.Fatal(kind, err)
			}
			time.Sleep(50 * time.Millisecond)
		}
		var private int
		check(t, db.QueryRow("SELECT privately_owned FROM md_books WHERE identify=?", kind).Scan(&private))
		if private != visibility {
			t.Fatalf("visibility of %s: %d", kind, private)
		}
		if kind == "nested" {
			if total != 2 || !strings.Contains(md, "guide-sub.md") || !strings.Contains(md, "/uploads/") {
				t.Fatalf("nested import: %d %q", total, md)
			}
		} else if kind == "collision" {
			var target, source string
			check(t, db.QueryRow("SELECT identify FROM md_documents WHERE document_name='target'").Scan(&target))
			check(t, db.QueryRow("SELECT identify FROM md_documents WHERE document_name='collision'").Scan(&source))
			if !strings.Contains(md, "[![img](https://images.example.org/uploads/") || !strings.Contains(md, "my%20photo.png") ||
				!strings.Contains(md, "[attachment](/uploads/") || !strings.Contains(md, "[original](/uploads/") {
				t.Fatal("wrong image or attachment URL", md)
			}
			if total != 4 || target == source || !strings.Contains(md, "/"+target+"?q=test#part") {
				t.Fatal("wrong import links", md)
			}
			legacy := "\n[legacy](" + base + "/docs/collision/" + target + "#old) [external](https://other.example/docs/collision/" + target + ")"
			_, err = db.Exec("UPDATE md_documents SET markdown=markdown||? WHERE document_name='collision'", legacy)
			check(t, err)
			res, err := client.Get(base + "/export/collision?output=markdown")
			check(t, err)
			raw, err := io.ReadAll(res.Body)
			res.Body.Close()
			check(t, err)
			z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
			check(t, err)
			contents := map[string]string{}
			for _, file := range z.File {
				r, err := file.Open()
				check(t, err)
				data, err := io.ReadAll(r)
				r.Close()
				check(t, err)
				contents[filepath.Base(file.Name)] = string(data)
			}
			offline := contents[source]
			if !strings.Contains(offline, "[legacy]("+target+"#old)") || !strings.Contains(offline, "[external](https://other.example/") {
				t.Fatal("legacy links changed", offline)
			}
			if !strings.Contains(offline, "[section]("+target+"?q=test#part)") || !strings.Contains(offline, "[![img](uploads/") || contents["my photo.png"] != "image data" {
				t.Fatal("offline link or image lost", contents)
			}
			for label, want := range map[string]string{"dir": "# from directory", "leaf": "# from leaf"} {
				_, rest, ok := strings.Cut(offline, "["+label+"](")
				name, _, _ := strings.Cut(rest, ")")
				if !ok || contents[name] != want {
					t.Fatal("wrong offline document", label, contents)
				}
			}
		} else if total != 1 || !strings.Contains(md, kind) {
			t.Fatal(kind, total, md)
		}
	}
	var uploads bytes.Buffer
	form := multipart.NewWriter(&uploads)
	check(t, form.WriteField("identify", "mindoc"))
	for _, name := range []string{"image.png", "notes.txt"} {
		w, err := form.CreateFormFile("file", name)
		check(t, err)
		_, err = io.WriteString(w, "test data")
		check(t, err)
	}
	check(t, form.Close())
	uploaded, err := client.Post(base+"/api/upload", form.FormDataContentType(), &uploads)
	check(t, err)
	defer uploaded.Body.Close()
	var results []struct {
		IsAttachment bool `json:"is_attach"`
		URL          string
	}
	check(t, json.NewDecoder(uploaded.Body).Decode(&results))
	if len(results) != 2 || results[0].IsAttachment || !results[1].IsAttachment || results[0].URL == "" || results[1].URL == "" {
		t.Fatalf("mixed attachment types: %+v", results)
	}
	settings, err := client.Get(base + "/setting")
	check(t, err)
	html, err := io.ReadAll(settings.Body)
	settings.Body.Close()
	check(t, err)
	if settings.StatusCode != 200 || !bytes.Contains(html, []byte("/setting/password")) {
		t.Fatalf("local password form missing: status %d", settings.StatusCode)
	}
	post("/setting/password", url.Values{"password1": {"123456"}, "password2": {"newpass"}, "password3": {"newpass"}})
	verify(client, 200)
	verify(other, 302)
	stale := newClient()
	stale.Jar.SetCookies(u, []*http.Cookie{remembered})
	verify(stale, 302)
	_, err = db.Exec("UPDATE md_members SET status=1 WHERE account='admin'")
	check(t, err)
	verify(client, 302)
}

func TestMountedLogin(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a local MinDoc server")
	}
	base, _ := startServer(t, t.TempDir(), false, "MINDOC_BASE_URL=/wiki", "MINDOC_ENABLE_MAIL=true")
	c := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	const target = "/manager?tab=users&name=one%2Btwo"
	reset, err := c.PostForm(base+"/find_password", url.Values{"email": {"reader@example.org"}})
	check(t, err)
	var refused struct{ ErrCode int }
	check(t, json.NewDecoder(reset.Body).Decode(&refused))
	reset.Body.Close()
	if refused.ErrCode != 6008 {
		t.Errorf("relative base URL accepted for mail: %d", refused.ErrCode)
	}
	var loc *url.URL
	for _, path := range []string{"/?name=a+b&offset=3", "/blog-1.html?q=a%2Bb&x=5", target} {
		resp, err := c.Get(base + path)
		check(t, err)
		resp.Body.Close()
		loc, err = resp.Location()
		check(t, err)
		if loc.Path != "/wiki/login" || loc.Query().Get("url") != "/wiki"+path {
			t.Errorf("redirect: %s", loc)
		}
	}
	resp, err := c.Get(base + "/login?" + loc.RawQuery)
	check(t, err)
	page, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	check(t, err)
	if !strings.Contains(string(page), url.QueryEscape("/wiki"+target)) {
		t.Error("login form did not preserve destination")
	}
	resp, err = c.PostForm(base+"/login?"+loc.RawQuery, url.Values{"account": {"admin"}, "password": {"123456"}})
	check(t, err)
	var login struct{ Data string }
	check(t, json.NewDecoder(resp.Body).Decode(&login))
	resp.Body.Close()
	if login.Data != "/wiki"+target {
		t.Errorf("after login: %q", login.Data)
	}
}
