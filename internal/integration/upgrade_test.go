package integration

import (
	"bytes"
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Test the executable shipped by the release workflows, not the source checkout.
// This also verifies that no runtime files have to be extracted over a live site.
func TestReleaseUpgrade(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the release executable")
	}
	dir := t.TempDir()
	binary := filepath.Join(dir, "mindoc.exe")
	args := []string{"build", "-mod=readonly", "-tags", "mindoc_release", "-o", binary}
	if runtime.GOOS == "windows" {
		args = append(args, "-ldflags=-extldflags=-static")
	}
	build := exec.Command("go", append(args, ".")...)
	build.Dir = filepath.Join("..", "..")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, prefix := range []string{"md_", "TeSt_"} {
		t.Run("v2.3.0/"+prefix, func(t *testing.T) { testV230Startup(t, binary, prefix) })
	}
	database := "./database/mindoc.db"
	run := func(command string, wantError string) {
		t.Helper()
		cmd := exec.Command(binary, command)
		cmd.Dir = dir
		for _, v := range os.Environ() {
			key, _, _ := strings.Cut(v, "=")
			if !strings.HasPrefix(strings.ToUpper(key), "MINDOC_") && !strings.EqualFold(key, "BEEGO_RUNMODE") {
				cmd.Env = append(cmd.Env, v)
			}
		}
		cmd.Env = append(cmd.Env, "MINDOC_DB_DATABASE="+database+"?_foreign_keys=on")
		out, err := cmd.CombinedOutput()
		if (err != nil) != (wantError != "") || !bytes.Contains(out, []byte(wantError)) {
			t.Fatalf("%s: %v\n%s", command, err, out)
		}
	}
	run("install", "")
	for _, file := range []string{"static/js/markdown.js", "static/editor.md/editormd.min.js", "static/bootstrap/js/bootstrap.min.js", "static/cherry/drawio-demo.js", "static/mergely/editor/editor.js", "static/table-editor/dist/index.js", "views/blog/manage_edit.tpl", "static/wangEditor/wangEditor.min.js", "views/account/login.tpl", "views/book/index.tpl", "views/setting/index.tpl", "lib/jieba/idf.utf8", "conf/lang/zh-cn.ini"} {
		want, err := os.ReadFile(filepath.Join("..", "..", file))
		check(t, err)
		got, err := os.ReadFile(filepath.Join(dir, file))
		check(t, err)
		if !bytes.Equal(got, want) {
			t.Fatalf("missing release asset %s", file)
		}
	}
	db, err := sql.Open("sqlite3", filepath.Join(dir, "database/mindoc.db"))
	check(t, err)
	defer db.Close()
	execute := func(statement string) { t.Helper(); _, err := db.Exec(statement); check(t, err) }
	count := func(query string, want int) {
		t.Helper()
		var n int
		check(t, db.QueryRow("SELECT count(*) FROM "+query).Scan(&n))
		if n != want {
			t.Fatalf("%s: got %d, want %d", query, n, want)
		}
	}
	// A complete v2.3.0 site must not require DDL for login or OAuth.
	// An intermediate build may already have installed the optional schema.
	var before, after int
	count("sqlite_master WHERE name='md_auth2_flow'", 0)
	count("pragma_table_info('md_members') WHERE name='session_migration'", 0)
	check(t, db.QueryRow("PRAGMA schema_version").Scan(&before))
	run("install", "")
	check(t, db.QueryRow("PRAGMA schema_version").Scan(&after))
	if before != after {
		t.Fatal("unchanged site required schema writes")
	}
	// Simulate an existing database with dirty indexes, no snapshot and renamed admin.
	execute("DELETE FROM md_migrations WHERE name='published-search'; ALTER TABLE md_documents DROP COLUMN published_markdown")
	execute("UPDATE md_members SET account='keeper'; UPDATE md_options SET option_value='custom' WHERE option_name='SITE_NAME'")
	execute("UPDATE md_documents SET markdown='secretword',release='<p>visibleword</p>'; DELETE FROM md_t_content_reverse_index")
	execute("INSERT INTO md_t_content_reverse_index(id,word,content_type,content_id,word_count) VALUES('legacy','secretword',1,1,1)")
	execute("CREATE TRIGGER migration_fail BEFORE INSERT ON md_t_content_reverse_index BEGIN SELECT RAISE(ABORT, 'injected migration failure'); END")
	run("install", "injected migration failure")
	count("md_migrations WHERE name='published-search'", 0)
	count("md_t_content_reverse_index WHERE word='secretword'", 1)
	execute("DROP TRIGGER migration_fail")
	// The transaction body succeeds but SQLite rejects COMMIT.
	execute("CREATE TABLE deferred_test (ref INTEGER REFERENCES md_members(member_id) DEFERRABLE INITIALLY DEFERRED)")
	execute("CREATE TRIGGER commit_fail AFTER INSERT ON md_migrations BEGIN INSERT INTO deferred_test VALUES(-1); END")
	run("install", "FOREIGN KEY constraint failed")
	count("md_migrations WHERE name='published-search'", 0)
	count("md_t_content_reverse_index WHERE word='secretword'", 1)
	execute("DROP TRIGGER commit_fail; DROP TABLE deferred_test")
	check(t, os.WriteFile(filepath.Join(dir, "lib/jieba/user.dict.utf8"), nil, 0600))
	run("install", "")
	if info, err := os.Stat(filepath.Join(dir, "lib/jieba/user.dict.utf8")); err != nil || info.Size() != 0 {
		t.Fatal("custom empty dictionary replaced")
	}
	count("md_t_content_reverse_index WHERE word='secretword'", 0)
	count("md_t_content_reverse_index WHERE word='visibleword'", 1)
	count("md_documents WHERE markdown='secretword' AND published_markdown IS NULL", 1)
	count("md_members WHERE account='keeper'", 1)
	count("sqlite_master WHERE name='md_auth2_flow'", 0)
	count("pragma_table_info('md_members') WHERE name='session_migration'", 0)
	count("md_members WHERE account='admin'", 0)
	count("md_options WHERE option_name='SITE_NAME' AND option_value='custom'", 1)
	execute("CREATE TRIGGER migration_repeat BEFORE DELETE ON md_t_content_reverse_index BEGIN SELECT RAISE(ABORT,'repeated rebuild'); END")
	run("install", "")
	count("md_migrations WHERE name='published-search'", 1)
	execute("DROP TRIGGER migration_repeat")
	run("reindex", "")
	count("md_migrations WHERE name='published-search'", 1)

	execute("ALTER TABLE md_members ADD COLUMN session_migration varchar(64); CREATE TABLE md_auth2_flow (flow_key varchar(64) PRIMARY KEY,expires bigint,payload text)")
	execute("INSERT INTO md_auth2_flow VALUES(hex(randomblob(32)),1,'private'),(hex(randomblob(32)),4102444800,'pending'); CREATE TABLE other_auth2_flow AS SELECT * FROM md_auth2_flow")
	run("install", "")
	count("md_members WHERE account='keeper'", 1)
	count("md_auth2_flow", 0)
	count("other_auth2_flow", 2)
	// A partial restore must not turn an existing site into a new installation.
	execute("DELETE FROM md_members")
	run("install", "成员表为空")
	count("md_members", 0)
	count("md_documents WHERE markdown='secretword'", 1)
	run("-bootstrap", "成员表为空")
	count("md_members", 0)

	// An accidental reindex before installation must leave the database empty.
	database = "./database/empty.db"
	run("reindex", "请先执行 install")
	run("install", "")

	// Multiple sites may share a database. A prefixed install or upgrade must
	// neither rewrite the original site's counts nor reindex its documents.
	shared, err := sql.Open("sqlite3", filepath.Join(dir, "database/empty.db"))
	check(t, err)
	defer shared.Close()
	_, err = shared.Exec("UPDATE md_books SET doc_count=73")
	check(t, err)
	config := filepath.Join(dir, "conf/app.conf")
	data, err := os.ReadFile(config)
	check(t, err)
	for _, prefix := range []string{"2025_", "TeSt_"} {
		check(t, os.WriteFile(config, append([]byte("db_prefix="+prefix+"\n"), data...), 0600))
		run("install", "")
		_, err = shared.Exec(`DELETE FROM "` + prefix + `migrations"; UPDATE "` + prefix + `documents" SET release='<p>prefixterm</p>'`)
		check(t, err)
		run("install", "")
		run("install", "")
		var n int
		check(t, shared.QueryRow(`SELECT count(*) FROM "`+prefix+`t_content_reverse_index" WHERE word='prefixterm'`).Scan(&n))
		if n != 1 {
			t.Fatalf("migration for %s produced %d entries", prefix, n)
		}
		check(t, shared.QueryRow("SELECT doc_count FROM md_books WHERE book_id=1").Scan(&n))
		if n != 73 {
			t.Fatalf("install for %s modified default site count to %d", prefix, n)
		}
	}
}
