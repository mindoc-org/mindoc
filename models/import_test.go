package models

import (
	"archive/zip"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/beego/beego/v2/client/orm"
	_ "github.com/mattn/go-sqlite3"
	"github.com/mindoc-org/mindoc/conf"
	"github.com/mindoc-org/mindoc/utils/auth2"
)

func TestImportAndResetTransactions(t *testing.T) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("MINDOC_APP_KEY", "isolated-unit-test-key")
	must(orm.RegisterDataBase("default", "sqlite3", filepath.Join(t.TempDir(), "isolated.db")+"?_busy_timeout=5000"))
	db, err := orm.GetDB("default")
	must(err)
	defer db.Close()
	orm.RegisterModelWithPrefix(conf.GetDatabasePrefix(), NewBook(), NewRelationship(), NewDocument(), NewMember(), NewMemberToken(), new(Auth2Flow), NewDingTalkAccount(), NewWorkWeixinAccount())
	must(orm.RunSyncdb("default", false, false))
	t.Run("independent authorization windows", testAuth2Flows)
	exec := func(query string, args ...any) { t.Helper(); _, err := db.Exec(query, args...); must(err) }
	draft := &Document{BookId: 101, Identify: "draft", Markdown: "original"}
	_, err = orm.NewOrm().Insert(draft)
	must(err)
	exec("CREATE TRIGGER stop_insert BEFORE INSERT ON md_documents BEGIN SELECT RAISE(ABORT,'test rollback'); END")
	t.Run("preparation does not block concurrent saves", func(t *testing.T) {
		ready, release := make(chan struct{}), make(chan struct{})
		done, saved := make(chan error, 1), make(chan error, 1)
		go func() {
			book := &Book{BookName: "slow", Identify: "slow", MemberId: 1}
			done <- book.commitImport([]*importEntry{{name: "one", identify: "one"}}, func(*importEntry) (string, error) {
				close(ready)
				<-release
				return "# test", nil
			}, "zh-CN")
		}()
		select {
		case <-ready:
		case err := <-done:
			t.Fatal(err)
		}
		go func() {
			draft.Markdown = "saved"
			_, err := orm.NewOrm().Update(draft, "markdown")
			saved <- err
		}()
		select {
		case err := <-saved:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(2 * time.Second):
			t.Error("unrelated write blocked during import preparation")
			close(release)
			<-saved
			<-done
			return
		}
		close(release)
		if err := <-done; err == nil || err.Error() != "test rollback" {
			t.Fatal(err)
		}
	})
	must(orm.NewOrm().Read(draft))
	if draft.Markdown != "saved" {
		t.Fatal("concurrent save lost")
	}
	_, err = orm.NewOrm().Delete(draft)
	must(err)
	for _, ext := range []string{".docx", ".zip"} {
		path := filepath.Join(t.TempDir(), "test"+ext)
		f, err := os.Create(path)
		must(err)
		w := zip.NewWriter(f)
		files := map[string]string{"only.md": "# only"}
		if ext == ".docx" {
			files = map[string]string{"word/document.xml": "<document><p><r><t>body</t></r></p></document>"}
		}
		for name, body := range files {
			item, err := w.Create(name)
			must(err)
			_, err = item.Write([]byte(body))
			must(err)
		}
		must(w.Close())
		must(f.Close())
		book := &Book{BookName: "test", Identify: "retry", MemberId: 1}
		upload := book.ImportBook
		if ext == ".docx" {
			upload = book.ImportWordBook
		}
		err = upload(path, "zh-CN")
		if err == nil || err.Error() != "test rollback" || book.BookId != 0 {
			t.Fatalf("failed %s transaction: %v, id %d", ext, err, book.BookId)
		}
		var count int
		must(db.QueryRow("SELECT (SELECT count(*) FROM md_books)+(SELECT count(*) FROM md_relationship)+(SELECT count(*) FROM md_documents)").Scan(&count))
		if count != 0 {
			t.Fatal("partially imported book")
		}
	}
	m := &Member{Account: "tester", AuthMethod: "local", Password: "before", Email: "old@example.org"}
	_, err = orm.NewOrm().Insert(m)
	must(err)
	token := &MemberToken{MemberId: m.MemberId, Email: "current@example.org", Token: "single", SendTime: time.Now()}
	_, err = token.InsertOrUpdate()
	must(err)
	if !errors.Is(token.ResetPassword("after", 30), ErrResetExpired) {
		t.Fatal("reset after mailbox change")
	}
	exec("UPDATE md_members SET email=?", token.Email)
	must(token.ResetPassword("after", 30))
	if !errors.Is(token.ResetPassword("twice", 30), ErrResetExpired) {
		t.Fatal("token replay accepted")
	}
	var password string
	must(db.QueryRow("SELECT password FROM md_members").Scan(&password))
	if password != "after" {
		t.Fatal("reset was not atomic")
	}
	info := auth2.UserInfo{UserId: m.Account}
	must(withCommittedTx(orm.NewOrm(), func(tx orm.TxOrmer) error {
		return NewDingTalkAccount().AddBind(tx, info, m)
	}))
	err = withCommittedTx(orm.NewOrm(), func(tx orm.TxOrmer) error {
		return NewDingTalkAccount().AddBind(tx, info, &Member{MemberId: 2})
	})
	if err == nil {
		t.Fatal("allowed third-party identity to change owner")
	}
	exec("UPDATE md_members SET password=?", "MTIzNDU2Nzg5MA==$1$bf9ce54f09b8fbf9d0b28a52ca04d8b1ce333121856c488c76cea70b$abababababababababababababababababababababababababababababababab")
	if _, err := NewMember().Login(m.Account, "123456"); err != ErrorMemberPasswordError {
		t.Fatal("accepted shared OAuth password", err)
	}

	exec("DELETE FROM md_dingtalk_accounts")
	before, err := NewMember().Find(m.MemberId)
	must(err)
	results := make(chan error, 8)
	for range 4 {
		go func() {
			_, err := NewMember().Login(before.Account, "123456")
			results <- err
		}()
	}
	for range 4 {
		must(<-results)
	}
	current, err := NewMember().Find(m.MemberId)
	must(err)
	if current.Password == before.Password || !current.AcceptsSession(*before) {
		t.Fatal("migration revoked active session")
	}
	wrong := *before
	wrong.Password = "unrelated"
	if current.AcceptsSession(wrong) {
		t.Fatal("accepted a different old password")
	}
	for i := range 8 {
		go func() {
			token := MemberToken{MemberId: current.MemberId, Email: current.Email, Token: fmt.Sprintf("parallel-%d", i)}
			results <- token.IssueReset(2)
		}()
	}
	issued := 0
	for range 8 {
		err := <-results
		if err == nil {
			issued++
		} else if !errors.Is(err, ErrResetLimit) {
			t.Fatal(err)
		}
	}
	// One earlier token for this address already used a slot.
	if issued != 1 {
		t.Fatalf("issued %d additional reset tokens", issued)
	}
	var link MemberToken
	must(orm.NewOrm().QueryTable(&link).Filter("is_valid", false).One(&link))
	must(link.ResetPassword("after-reset", 30))
	reset, err := NewMember().Find(m.MemberId)
	must(err)
	if reset.AcceptsSession(*before) || reset.AcceptsSession(*current) {
		t.Fatal("password reset retained active sessions")
	}
	issue := func(name string) *MemberToken {
		tok := &MemberToken{MemberId: reset.MemberId, Email: reset.Email, Token: name}
		must(tok.IssueReset(6))
		return tok
	}
	first, second := issue("a"), issue("b")
	for _, tok := range []*MemberToken{first, second} {
		go func() { results <- tok.ResetPassword(tok.Token, 30) }()
	}
	a, b := <-results, <-results
	if !(a == nil && errors.Is(b, ErrResetExpired) || b == nil && errors.Is(a, ErrResetExpired)) {
		t.Fatal("expected exactly one successful password reset", a, b)
	}
	for i, cols := range [][]string{{"password", "session_migration"}, {"real_name", "password", "session_migration"}} {
		old := issue(fmt.Sprint("old", i))
		reset.Password = fmt.Sprint("changed", i)
		must(reset.Update(cols...))
		if !errors.Is(old.ResetPassword("unexpected", 30), ErrResetExpired) {
			t.Fatal("old link survived password change")
		}
	}
	if err := (&MemberToken{MemberId: reset.MemberId, Email: reset.Email, Token: "over"}).IssueReset(6); !errors.Is(err, ErrResetLimit) {
		t.Fatal("password change cleared rate limit", err)
	}
}

func testAuth2Flows(t *testing.T) {
	const app, sid = "workwx", "browser"
	create := func(info *auth2.UserInfo) string {
		nonce, err := NewAuth2Flow(app, sid, info)
		if err != nil {
			t.Fatal(err)
		}
		return nonce
	}
	a, b := create(nil), create(nil)
	if ConsumeAuth2State("other", sid, a) == nil || ConsumeAuth2State(app, "other", a) == nil {
		t.Fatal("accepted different provider or session")
	}
	if ConsumeAuth2State(app, sid, b) != nil || ConsumeAuth2State(app, sid, a) != nil || ConsumeAuth2State(app, sid, b) == nil {
		t.Fatal("state lost or replayed")
	}
	a, b = create(&auth2.UserInfo{UserId: "first", Mobile: "1"}), create(&auth2.UserInfo{UserId: "second", Mobile: "2"})
	if ConsumeAuth2State(app, sid, a) == nil {
		t.Fatal("binding accepted as state")
	}
	for _, args := range [][3]string{{app, "other", a}, {"other", sid, a}, {app, sid, ""}} {
		if _, _, err := PendingAuth2Binding(args[0], args[1], args[2]); err == nil {
			t.Fatal("binding crossed session/provider")
		}
	}
	flow, info, err := PendingAuth2Binding(app, sid, a)
	if err != nil || info.UserId != "first" {
		t.Fatal("first window", err)
	}
	other, info, err := PendingAuth2Binding(app, sid, b)
	if err != nil || info.UserId != "second" {
		t.Fatal("second window", err)
	}
	abort := errors.New("rollback")
	if err := withCommittedTx(orm.NewOrm(), func(tx orm.TxOrmer) error {
		if err := flow.Consume(tx); err != nil {
			return err
		}
		return abort
	}); !errors.Is(err, abort) {
		t.Fatal(err)
	}
	results := make(chan error, 8)
	for range 8 {
		go func() {
			results <- withCommittedTx(orm.NewOrm(), func(tx orm.TxOrmer) error { return flow.Consume(tx) })
		}()
	}
	success := 0
	for range 8 {
		if err := <-results; err == nil {
			success++
		} else if !errors.Is(err, ErrAuth2Flow) {
			t.Fatal(err)
		}
	}
	if success != 1 {
		t.Fatal("binding successes", success)
	}
	other.Expires = time.Now().Unix() - 1
	if _, err := orm.NewOrm().Update(other, "expires"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := PendingAuth2Binding(app, sid, b); err == nil || other.Consume(orm.NewOrm()) == nil {
		t.Fatal("expired binding accepted")
	}
}

func TestArchivePaths(t *testing.T) {
	names := []string{"1.md", "import-1.md", "guide/chapter.md", "guide-chapter.md", "guide-Chapter.md", "中文.md", strings.Repeat("a", 110) + ".md"}
	used, again := map[string]bool{}, map[string]bool{}
	for _, name := range names {
		id := importIdentify(name, used)
		if len([]rune(id)) > 100 || !strings.HasSuffix(id, ".md") || id != importIdentify(name, again) {
			t.Fatal("invalid or unstable identifier", id)
		}
	}
	if !used["import-中文.md"] {
		t.Fatal("non-ASCII name lost")
	}
	if len(used) != len(names) {
		t.Fatal("duplicate identifier")
	}
	const text = `![a\]b](a%20\(b\).png "quoted title") [local](<file name.md?q=A#part>) ![other](https://example.org/x\(1\).png)`
	got := rewriteArchiveLinks(text, func(image bool, path string) string {
		if image && path == "a%20(b).png" {
			return "local.png"
		}
		if !image && path == "file name.md?q=A#part" {
			return "file.md?q=A#part"
		}
		return path
	})
	if got != `![a\]b](local.png "quoted title") [local](<file.md?q=A#part>) ![other](https://example.org/x\(1\).png)` {
		t.Fatalf("rewritten Markdown: %s", got)
	}
	const linked = `[![alt](images/my photo.png "title")](guide.md#page) [pdf](a b.pdf)`
	got = rewriteArchiveLinks(linked, func(image bool, path string) string {
		if image && path == "images/my photo.png" {
			return "photo.png"
		}
		if !image {
			return "local/" + path
		}
		return path
	})
	if got != `[![alt](photo.png "title")](local/guide.md#page) [pdf](local/a b.pdf)` {
		t.Fatal(got)
	}
	docs := []*Document{
		{DocumentId: 1, Identify: "Folder"},
		{DocumentId: 2, ParentId: 1, Identify: "readme.md"},
		{DocumentId: 3, Identify: "folder.md"},
		{DocumentId: 4, Identify: "FOLDER.MD", ParentId: 1},
		{DocumentId: 5, Identify: "folder"},
		{DocumentId: 6, DocumentName: "../outside"},
	}
	paths, _ := archivePaths(docs)
	if paths[2] != filepath.Join("Folder", "readme-2.md") || paths[5] != "folder-5.md" || paths[6] != "6.md" {
		t.Fatal(paths)
	}
}
