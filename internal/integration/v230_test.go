package integration

import (
	"archive/zip"
	"bufio"
	"bytes"
	"database/sql"
	"encoding/gob"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/beego/beego/v2/server/web/session"
	"github.com/mindoc-org/mindoc/conf"
	"github.com/mindoc-org/mindoc/models"
	"github.com/mindoc-org/mindoc/utils"
)

// Beego rewrites the file session in a deferred handler, after it may have sent
// the complete response body. Wait for the server's TCP EOF before killing it.
// A Content-Length limited response body alone cannot provide this guarantee.
func finishManagerRequest(t *testing.T, addr string, jar http.CookieJar) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, "http://"+addr+"/manager", nil)
	check(t, err)
	req.Close = true
	for _, cookie := range jar.Cookies(req.URL) {
		req.AddCookie(cookie)
	}
	conn, err := net.DialTimeout("tcp4", addr, 10*time.Second)
	check(t, err)
	defer conn.Close()
	check(t, conn.SetDeadline(time.Now().Add(10*time.Second)))
	check(t, req.Write(conn))
	reader := bufio.NewReader(conn)
	resp, err := http.ReadResponse(reader, req)
	check(t, err)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("final /manager: %d", resp.StatusCode)
	}
	_, err = io.Copy(io.Discard, resp.Body)
	check(t, err)
	check(t, resp.Body.Close())
	_, err = io.Copy(io.Discard, reader)
	check(t, err)
}

// Fixtures come from a clean v2.3.0 (9f5f454) release installation.
// Do not seed with today's models: even unintended DDL would then look idempotent.
func testV230Startup(t *testing.T, binary, prefix string) {
	dir := t.TempDir()
	local := func(name string) string { return filepath.Join(dir, name) }
	read := func(name string) []byte { t.Helper(); b, err := os.ReadFile(name); check(t, err); return b }
	for _, name := range []string{"conf", "database", "static/js", "views/account"} {
		check(t, os.MkdirAll(local(name), 0700))
	}
	config := append([]byte("db_prefix="+prefix+"\nStaticDir=static:static assets:static scripts:static/js uploads:uploads\nViewsPath=views\n"), read("testdata/v2.3.0-app.conf.txt")...)
	check(t, os.WriteFile(local("conf/app.conf"), config, 0600))
	oldJS := read("testdata/v2.3.0-main.js.txt")
	check(t, os.WriteFile(local("static/js/main.js"), oldJS, 0600))
	check(t, os.WriteFile(local("static/js/custom.js"), []byte("custom"), 0600))
	protect := []string{"static/js", "views/account"}
	if runtime.GOOS == "windows" {
		protect = []string{"static/js/main.js"}
	}
	db, err := sql.Open("sqlite3", local("database/mindoc.db")+"?_busy_timeout=5000")
	check(t, err)
	defer db.Close()
	_, err = db.Exec(strings.ReplaceAll(string(read("testdata/v2.3.0.sql")), "md_", prefix))
	check(t, err)
	_, err = db.Exec("UPDATE " + prefix + "options SET option_value='false' WHERE option_name='ENABLED_CAPTCHA'; UPDATE " + prefix + "documents SET markdown='legacy-draft'")
	check(t, err)
	version := func() int { var v int; check(t, db.QueryRow("PRAGMA schema_version").Scan(&v)); return v }
	before := version()
	jar, err := cookiejar.New(nil)
	check(t, err)
	client := &http.Client{Jar: jar, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	draft := "legacy-draft"
	legacy := os.Getenv("MINDOC_TEST_V230_BINARY")
	if prefix != "md_" {
		legacy = ""
	} // v2.3.0 cannot log in with mixed-case table names.
	var sessionPath string
	var oldPassword string
	readOldSession := func() {
		t.Helper()
		data, err := os.ReadFile(sessionPath)
		if err != nil {
			t.Fatalf("v2.3.0 file session unavailable, missing=%t", os.IsNotExist(err))
		}
		values, err := session.DecodeGob(data)
		if err != nil {
			t.Fatalf("cannot decode v2.3.0 session (%d bytes)", len(data))
		}
		member, ok := values[conf.LoginSessionName].(models.Member)
		if !ok || member.MemberId != 1 || member.Account != "admin" || member.AuthMethod != conf.AuthMethodLocal || member.Password != oldPassword {
			t.Fatalf("invalid v2.3.0 session: member=%t, id=%d, local=%t, credential matches=%t", ok, member.MemberId, member.AuthMethod == conf.AuthMethodLocal, member.Password == oldPassword)
		}
	}
	run := func(first, old bool) {
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		check(t, err)
		addr := listener.Addr().String()
		check(t, listener.Close())
		args := []string{"-dir", dir}
		if first {
			args = append(args, "-bootstrap")
		}
		exe := binary
		if old {
			exe = legacy
		}
		cmd := exec.Command(exe, args...)
		cmd.Dir = dir
		for _, v := range os.Environ() {
			key, _, _ := strings.Cut(v, "=")
			if !strings.HasPrefix(strings.ToUpper(key), "MINDOC_") && !strings.EqualFold(key, "BEEGO_RUNMODE") {
				cmd.Env = append(cmd.Env, v)
			}
		}
		cmd.Env = append(cmd.Env, "MINDOC_ADDR=127.0.0.1", "MINDOC_PORT="+strings.TrimPrefix(addr, "127.0.0.1:"), "MINDOC_CONFIG_AUTO_DELAY=1", "MINDOC_ENABLE_EXPORT=true")
		log, err := os.Create(local("upgrade.log"))
		check(t, err)
		defer log.Close()
		cmd.Stdout, cmd.Stderr = log, log
		check(t, cmd.Start())
		defer func() {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			if t.Failed() {
				t.Log(string(read(log.Name())))
			}
		}()
		wait := func(ok func() bool) {
			t.Helper()
			until := time.Now().Add(25 * time.Second)
			for !ok() {
				if time.Now().After(until) {
					t.Fatal("startup or config reload timed out")
				}
				time.Sleep(100 * time.Millisecond)
			}
		}
		wait(func() bool {
			conn, e := net.DialTimeout("tcp", addr, time.Second)
			if e != nil {
				return false
			}
			conn.Close()
			return true
		})
		request := func(path string, form url.Values) []byte {
			t.Helper()
			var resp *http.Response
			var err error
			if form == nil {
				resp, err = client.Get("http://" + addr + path)
			} else {
				resp, err = client.PostForm("http://"+addr+path, form)
			}
			check(t, err)
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			check(t, err)
			if resp.StatusCode != 200 {
				t.Fatalf("%s: %d %.100s", path, resp.StatusCode, body)
			}
			return body
		}
		login := func() {
			request("/login", nil)
			var result struct{ ErrCode *int }
			check(t, json.Unmarshal(request("/login", url.Values{"account": {"admin"}, "password": {"123456"}}), &result))
			if result.ErrCode == nil || *result.ErrCode != 0 {
				t.Fatal("v2.3.0 login failed")
			}
		}
		if old {
			login()
			u, err := url.Parse("http://" + addr)
			check(t, err)
			// Carry only the real server session, never a remember-me cookie.
			sessionJar, err := cookiejar.New(nil)
			check(t, err)
			for _, cookie := range jar.Cookies(u) {
				if cookie.Name == "mindoc_id" {
					sessionJar.SetCookies(u, []*http.Cookie{cookie})
					sid := cookie.Value
					if len(sid) < 2 || !filepath.IsLocal(sid) || filepath.Base(sid) != sid {
						t.Fatal("invalid session ID")
					}
					sessionPath = local(filepath.Join("runtime", "session", sid[:1], sid[1:2], sid))
				}
			}
			if len(sessionJar.Cookies(u)) != 1 {
				t.Fatal("v2.3.0 did not create a session")
			}
			client.Jar = sessionJar
			finishManagerRequest(t, addr, client.Jar)
			return
		}
		if first {
			if legacy == "" {
				login()
			} else {
				// Trigger the password migration from another browser before
				// presenting the session created by the old release.
				saved := client.Jar
				client.Jar, err = cookiejar.New(nil)
				check(t, err)
				login()
				client.Jar = saved
				var current string
				check(t, db.QueryRow("SELECT password FROM md_members WHERE member_id=1").Scan(&current))
				if current == oldPassword || utils.PasswordNeedsUpgrade(current) {
					t.Fatal("second browser did not migrate the v2.3.0 credential")
				}
				var proofs int
				check(t, db.QueryRow("SELECT COUNT(*) FROM md_member_token WHERE member_id=1 AND email='' AND token LIKE 'session:%' AND is_valid=1").Scan(&proofs))
				if proofs != 1 {
					t.Fatalf("expected one active session migration record, got %d", proofs)
				}
				readOldSession()
			}
			check(t, os.WriteFile(local("conf/app.conf"), append(config, "\n# reload\n"...), 0600))
			wait(func() bool { return bytes.Contains(read(log.Name()), []byte("配置文件已加载")) })
		}
		request("/manager", nil)
		const api = "/api/mindoc/content/1"
		if !bytes.Contains(request("/api/mindoc/edit/1", nil), []byte("markdown.js")) || !bytes.Contains(request(api, nil), []byte(draft)) {
			t.Fatal("editor or saved draft missing")
		}
		if first {
			draft = "saved-after-upgrade"
			var result struct{ ErrCode *int }
			check(t, json.Unmarshal(request(api, url.Values{"cover": {"yes"}, "markdown": {draft}, "html": {"<p>" + draft + "</p>"}}), &result))
			if result.ErrCode == nil || *result.ErrCode != 0 {
				t.Fatal("saving the upgraded document failed")
			}
		}
		data := request("/export/mindoc?output=markdown", nil)
		archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		check(t, err)
		found := false
		for _, file := range archive.File {
			if strings.HasSuffix(file.Name, ".md") {
				f, err := file.Open()
				check(t, err)
				body, err := io.ReadAll(f)
				check(t, f.Close())
				check(t, err)
				found = found || bytes.Contains(body, []byte(draft))
			}
		}
		if !found {
			t.Fatal("export lost the updated draft")
		}
		for _, path := range []string{"/static/js/", "/assets/js/", "/scripts/"} {
			if !bytes.Equal(request(path+"main.js", nil), read("../../static/js/main.js")) || string(request(path+"custom.js", nil)) != "custom" {
				t.Fatalf("incorrect runtime scripts under %s", path)
			}
		}
		finishManagerRequest(t, addr, client.Jar)
		if version() != before {
			t.Fatal("complete v2.3.0 site required DDL")
		}
	}
	if legacy != "" {
		t.Log("logging in on the v2.3.0 release before upgrade")
		gob.Register(models.Member{})
		check(t, db.QueryRow("SELECT password FROM md_members WHERE member_id=1").Scan(&oldPassword))
		run(false, true)
		readOldSession()
	}
	for _, name := range protect {
		check(t, os.Chmod(local(name), 0555))
		defer os.Chmod(local(name), 0755)
	}
	run(true, false)
	snapshot := func() string {
		t.Helper()
		paths, err := filepath.Glob(local("runtime/upgrade/assets/static-*/js/main.js"))
		check(t, err)
		if len(paths) != 1 {
			t.Fatalf("expected one runtime copy, got %v", paths)
		}
		return paths[0]
	}
	if !bytes.Equal(read(local("static/js/main.js")), oldJS) {
		t.Log("process can replace read-only files, testing ordinary restarts")
		for range 3 {
			run(false, false)
		}
		return
	}
	check(t, os.WriteFile(snapshot(), []byte("broken"), 0600))
	run(false, false)
	recovered := snapshot()
	for range 2 {
		run(false, false)
		if snapshot() != recovered || !bytes.Equal(read(local("static/js/main.js")), oldJS) {
			t.Fatal("restart replaced the verified copy or the protected source")
		}
	}
}
