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

	beegoCache "github.com/beego/beego/v2/client/cache"
	"github.com/beego/beego/v2/client/orm"
	_ "github.com/mattn/go-sqlite3"
	"github.com/mindoc-org/mindoc/cache"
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
	orm.RegisterModelWithPrefix(conf.GetDatabasePrefix(), NewBook(), NewRelationship(), NewDocument(), NewMember(), NewMemberToken(), NewDingTalkAccount(), NewWorkWeixinAccount(), NewBlog(), NewTeamMember(), NewTeamRelationship(), NewAttachment())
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
	if _, err := NewMember().Login(before.Account, "wrong"); !errors.Is(err, ErrorMemberPasswordError) {
		t.Fatal("accepted wrong password before migration", err)
	}
	must(db.QueryRow("SELECT password FROM md_members").Scan(&password))
	if password != before.Password {
		t.Fatal("failed login modified the legacy credential")
	}
	// A failed proof insert must not strand old sessions with an upgraded password.
	exec("CREATE TRIGGER stop_proof BEFORE INSERT ON md_member_token WHEN NEW.token LIKE 'session:%' BEGIN SELECT RAISE(ABORT,'no proof'); END")
	if _, err := NewMember().Login(before.Account, "123456"); err == nil {
		t.Fatal("migration succeeded without a proof")
	}
	must(db.QueryRow("SELECT password FROM md_members").Scan(&password))
	if password != before.Password {
		t.Fatal("migration failed to roll back")
	}
	exec("DROP TRIGGER stop_proof")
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
	if !strings.HasPrefix(current.Password, "$argon2id$") || current.Password == before.Password || !current.AcceptsSession(*before) {
		t.Fatal("migration revoked active session")
	}
	var countProofs int
	proofCount := func(want int) {
		t.Helper()
		must(db.QueryRow("SELECT COUNT(*) FROM md_member_token WHERE member_id=? AND token LIKE 'session:%' AND is_valid=1 AND email=''", m.MemberId).Scan(&countProofs))
		if countProofs != want {
			t.Fatalf("expected %d proofs, got %d", want, countProofs)
		}
	}
	proofCount(1)
	// Repeat logins must use the upgraded credential without reissuing the proof.
	if _, err := NewMember().Login(before.Account, "wrong"); !errors.Is(err, ErrorMemberPasswordError) {
		t.Fatal("accepted wrong password after migration", err)
	}
	again, err := NewMember().Login(before.Account, "123456")
	must(err)
	if again.Password != current.Password || !again.AcceptsSession(*before) {
		t.Fatal("repeat login rewrote migrated credential")
	}
	proofCount(1)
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
	proofCount(0)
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
	for i, cols := range [][]string{{"password"}, {"real_name", "password"}} {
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
	t.Run("binding versus credential changes", testBindingCredentialChanges)
	t.Run("revoked blog cache", testRevokedBlog)
	exec("DROP TRIGGER stop_insert")
	t.Run("copy project attachments", testCopyAttachments)
	t.Run("team pagination", testTeamPages)
	t.Run("published document read", testPublishedDocumentRead)
	t.Run("concurrent password changes", testConcurrentPasswordChange)
}

func testConcurrentPasswordChange(t *testing.T) {
	db := orm.NewOrm()
	m := Member{Account: "pw-race", AuthMethod: "local", Password: "old", Email: "pw@example.org"}
	if _, err := db.Insert(&m); err != nil {
		t.Fatal(err)
	}
	link := MemberToken{MemberId: m.MemberId, Email: m.Email, Token: "pw-race", SendTime: time.Now()}
	if _, err := db.Insert(&link); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	reset, changed := make(chan error, 1), make(chan error, 1)
	stale := m
	go func() { <-start; reset <- link.ResetPassword("reset", 30) }()
	go func() { <-start; changed <- m.ChangePassword("self") }()
	close(start)
	r, c := <-reset, <-changed
	if !(r == nil && errors.Is(c, ErrorMemberPasswordError) || c == nil && errors.Is(r, ErrResetExpired)) {
		t.Fatalf("expected a single winner: reset=%v change=%v", r, c)
	}
	if err := db.Read(&m); err != nil || (r == nil && m.Password != "reset") || (c == nil && m.Password != "self") {
		t.Fatal("lost password change", err)
	}
	if err := stale.ChangePassword("late"); !errors.Is(err, ErrorMemberPasswordError) || stale.Password != "old" {
		t.Fatal("stale login changed password", err)
	}
	stale = m
	m.Password = "admin"
	if err := m.Update("password"); err != nil {
		t.Fatal(err)
	}
	if err := stale.ChangePassword("late"); !errors.Is(err, ErrorMemberPasswordError) {
		t.Fatal("overwrote administrator change", err)
	}
	if err := db.Read(&m); err != nil || m.Password != "admin" {
		t.Fatal("lost administrator change", err)
	}
	start = make(chan struct{})
	for _, digest := range []string{"one", "two"} {
		tab := m
		go func() { <-start; changed <- tab.ChangePassword(digest) }()
	}
	close(start)
	a, b := <-changed, <-changed
	if !(a == nil && errors.Is(b, ErrorMemberPasswordError) || b == nil && errors.Is(a, ErrorMemberPasswordError)) {
		t.Fatal("two tabs", a, b)
	}
	stale = m
	if err := db.Read(&stale); err != nil {
		t.Fatal(err)
	}
	if _, err := db.QueryTable(&m).Filter("member_id", m.MemberId).Update(orm.Params{"status": 1}); err != nil {
		t.Fatal(err)
	}
	if err := stale.ChangePassword("late"); !errors.Is(err, ErrorMemberPasswordError) {
		t.Fatal("disabled account", err)
	}
}

func testCopyAttachments(t *testing.T) {
	old := conf.WorkingDirectory
	defer func() { conf.WorkingDirectory = old }()
	conf.WorkingDirectory = t.TempDir()
	db := orm.NewOrm()
	add := func(row any) {
		t.Helper()
		if _, err := db.Insert(row); err != nil {
			t.Fatal(err)
		}
	}
	source := &Book{BookName: "copy", Identify: "copy"}
	add(source)
	doc := &Document{BookId: source.BookId, DocumentName: "source", Identify: "source"}
	add(doc)
	add(&Attachment{BookId: 0, DocumentId: doc.DocumentId, FilePath: "/blog.txt"})
	a := &Attachment{BookId: source.BookId, DocumentId: doc.DocumentId, FilePath: "/project.txt"}
	add(a)
	file := conf.WorkingDir("project.txt")
	if err := os.WriteFile(file, []byte("project"), 0600); err != nil {
		t.Fatal(err)
	}
	clone := NewBook()
	if err := clone.Copy(source.Identify); err != nil {
		t.Fatal(err)
	}
	var copied []*Attachment
	if n, err := db.QueryTable(a).Filter("book_id", clone.BookId).All(&copied); err != nil || n != 1 || copied[0].FilePath != a.FilePath || copied[0].DocumentId == doc.DocumentId {
		t.Fatalf("wrong attachments %v %v", copied, err)
	}
	if err := copied[0].Delete(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal("source file removed", err)
	}
	if err := a.Delete(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("file survived last reference", err)
	}
	add(&Attachment{BookId: source.BookId, DocumentId: doc.DocumentId, FilePath: "/other.txt"})
	if _, err := db.Raw("CREATE TRIGGER stop_copy BEFORE INSERT ON md_attachment BEGIN SELECT RAISE(ABORT,'rollback copy'); END").Exec(); err != nil {
		t.Fatal(err)
	}
	defer db.Raw("DROP TRIGGER stop_copy").Exec()
	before, _ := db.QueryTable(source).Count()
	if err := NewBook().Copy(source.Identify); err == nil {
		t.Fatal("expected copy failure")
	}
	if after, err := db.QueryTable(source).Count(); err != nil || after != before {
		t.Fatal("partial copy", err)
	}
}

func testTeamPages(t *testing.T) {
	db := orm.NewOrm()
	add := func(row any) {
		t.Helper()
		if _, err := db.Insert(row); err != nil {
			t.Fatal(err)
		}
	}
	book := &Book{BookName: "teamneedle", Identify: "teamneedle", Label: "teamneedle", PrivatelyOwned: 1}
	add(book)
	add(&Relationship{BookId: book.BookId, MemberId: 92, RoleId: 0})
	add(&Document{BookId: book.BookId, Identify: "teamdoc", DocumentName: "teamneedle", ModifyAt: 92})
	for _, team := range []int{2, 3, 4} {
		add(&TeamRelationship{BookId: book.BookId, TeamId: team})
		if team != 4 {
			add(&TeamMember{TeamId: team, MemberId: 93, RoleId: conf.BookRole(team)})
		}
	}
	rows, total, err := NewBook().FindToPager(1, 10, 93, "zh-CN")
	if err != nil || total != 1 || len(rows) != 1 || rows[0].RoleId != 2 || rows[0].LastModifyText == "" {
		t.Fatalf("project list %v %d %v", rows, total, err)
	}
	for _, uid := range []int{92, 93, 94} {
		want := 1
		if uid == 94 {
			want = 0
		}
		books, n, err := NewBook().FindForLabelToPager("teamneedle", 1, 10, uid)
		if err != nil || n != want || len(books) != want {
			t.Errorf("label member %d: %d %d %v", uid, n, len(books), err)
		}
		hits, n, err := NewDocumentSearchResult().FindToPager("teamneedle", 1, 10, uid)
		if err != nil || n != 2*want || len(hits) != 2*want {
			t.Errorf("search member %d: %d %d %v", uid, n, len(hits), err)
		}
	}
}

func testPublishedDocumentRead(t *testing.T) {
	store := beegoCache.NewMemoryCache()
	cache.Init(store)
	defer cache.Init(&cache.NullCache{})
	db := orm.NewOrm()
	old := Document{BookId: 201, Identify: "release", Release: "withdrawn", Markdown: "draft", Version: 4}
	if _, err := db.Insert(&old); err != nil {
		t.Fatal(err)
	}
	fillOld := func() {
		for _, key := range []string{fmt.Sprintf("Document.Id.%d", old.DocumentId), "Document.BookId.201.Identify.release"} {
			if err := cache.Put(key, old, time.Hour); err != nil {
				t.Error(err)
			}
		}
	}
	fillOld()
	cache.Init(&cache.NullCache{})
	// Publishing a saved draft does not advance the edit version.
	current := old
	current.Release = "redacted"
	if _, err := db.Update(&current, "release"); err != nil {
		t.Fatal(err)
	}
	cache.Init(store)
	check := func() {
		t.Helper()
		a, err := NewDocument().ReadPublished(old.BookId, fmt.Sprint(old.DocumentId))
		if err != nil || a.Release != "redacted" || a.Markdown != "" || a.Content != "" || a.PublishedMarkdown != "" {
			t.Errorf("stale ID lookup: %v %v", a, err)
		}
		b, err := NewDocument().ReadPublished(old.BookId, old.Identify)
		if err != nil || b.Release != "redacted" {
			t.Errorf("stale identity lookup: %v %v", b, err)
		}
	}
	check()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 20 {
			fillOld()
		}
	}()
	for range 20 {
		check()
	}
	<-done
	if _, err := NewDocument().ReadPublished(old.BookId+1, fmt.Sprint(old.DocumentId)); !errors.Is(err, orm.ErrNoRows) {
		t.Fatal("cross-book read", err)
	}
	// A failed lookup must not turn the previous cache value into a success.
	if _, err := db.Raw("ALTER TABLE md_documents RENAME TO unavailable_documents").Exec(); err != nil {
		t.Fatal(err)
	}
	defer db.Raw("ALTER TABLE unavailable_documents RENAME TO md_documents").Exec()
	if doc, err := NewDocument().ReadPublished(old.BookId, fmt.Sprint(old.DocumentId)); err == nil || doc.Release != "" {
		t.Fatal("database failure served cached publication")
	}
}

func testRevokedBlog(t *testing.T) {
	store := beegoCache.NewMemoryCache()
	cache.Init(store)
	defer cache.Init(&cache.NullCache{})
	db := orm.NewOrm()
	blog := &Blog{BlogIdentify: "revoked", BlogContent: "private draft", Password: "secret", BlogRelease: "public text", BlogStatus: "public", Version: 1}
	if _, err := db.Insert(blog); err != nil {
		t.Fatal(err)
	}
	id := blog.BlogId
	old, err := NewBlog().FindFromCache(id)
	if err != nil || old.BlogStatus != "public" {
		t.Fatal(err)
	}
	key := fmt.Sprintf("blog-id-%d", id)
	var cached Blog
	if err := cache.Get(key, &cached); err != nil || cached.Password != "" || cached.BlogContent != "" || cached.BlogRelease != blog.BlogRelease {
		t.Fatal("cached article contains private fields or lost publication", err)
	}
	if live, err := NewBlog().FindFromCache(id); err != nil || live.Password != blog.Password {
		t.Fatal("live password unavailable", err)
	}
	cache.Init(&cache.NullCache{})
	// Simulate withdrawing a post while the original backend is offline.
	if _, err := db.QueryTable(blog).Filter("blog_id", id).Update(orm.Params{"blog_status": "private"}); err != nil {
		t.Fatal(err)
	}
	if err := cache.Delete(key); err != nil {
		t.Fatal(err)
	}
	cache.Init(store)
	if got, err := NewBlog().FindFromCache(id); err != nil || got.BlogStatus != "private" {
		t.Error("old cache reopened private post", err)
	}
	// An in-flight reader can finish filling the cache after invalidation.
	if _, err := db.Delete(blog); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		for range 25 {
			if err := cache.Put(key, old, time.Hour); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	for range 25 {
		if _, err := NewBlog().FindFromCache(id); !errors.Is(err, orm.ErrNoRows) {
			t.Error("old cache reopened deleted post", err)
			break
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := NewBlog().FindFromCache(id); !errors.Is(err, orm.ErrNoRows) {
		t.Error("late refill survived deletion", err)
	}
}

func testBindingCredentialChanges(t *testing.T) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	db := orm.NewOrm()
	for i := range 8 {
		account := fmt.Sprintf("binding%d", i)
		m := Member{Account: account, AuthMethod: "local", Email: account + "@example.org", Password: "before"}
		_, err := db.Insert(&m)
		must(err)
		link := MemberToken{MemberId: m.MemberId, Email: m.Email, Token: account, SendTime: time.Now()}
		_, err = db.Insert(&link)
		must(err)
		ticket, err := NewAuth2Flow("workwx", "sid", &auth2.UserInfo{UserId: account, Mobile: "1"})
		must(err)
		flow, info, err := PendingAuth2Binding("workwx", "sid", ticket)
		must(err)
		stale := m
		bind := func() error {
			member := stale
			return withCommittedTx(orm.NewOrm(), func(tx orm.TxOrmer) error {
				if err := flow.ConsumeForMember(tx, &member); err != nil {
					return err
				}
				return NewWorkWeixinAccount().AddBind(tx, info, &member)
			})
		}
		start := make(chan struct{})
		bound, changed := make(chan error, 1), make(chan error, 1)
		go func() { <-start; bound <- bind() }()
		go func() {
			<-start
			if i%2 == 0 {
				changed <- link.ResetPassword("after", 30)
				return
			}
			m.Password = "after"
			changed <- m.Update("password")
		}()
		close(start)
		bindErr, changeErr := <-bound, <-changed
		must(changeErr)
		if bindErr != nil && bindErr != ErrAuth2Flow {
			t.Fatal(bindErr)
		}
		if err := db.Read(&m); err != nil || m.Password != "after" {
			t.Fatal("credential change lost", err)
		}
		n, err := db.QueryTable(NewWorkWeixinAccount()).Filter("member_id", m.MemberId).Count()
		must(err)
		if (bindErr == nil) != (n == 1) {
			t.Fatal("binding committed partially", n, bindErr)
		}
		if err := bind(); err != ErrAuth2Flow {
			t.Fatal("stale login accepted", err)
		}
		_, _, err = PendingAuth2Binding("workwx", "sid", ticket)
		if (err == nil) != (bindErr != nil) {
			t.Fatal("binding ticket consumed outside transaction", err)
		}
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
	if _, _, err := PendingAuth2Binding(app, sid, a+"x"); err == nil {
		t.Fatal("accepted altered ticket")
	}
	// Even a matching record cannot make an invalid ciphertext into an identity.
	forged := &MemberToken{Token: flowKey(app, sid, "bind", "not-encrypted"), IsValid: true, ValidTime: time.Now().Add(24 * time.Hour)}
	if _, err := orm.NewOrm().Insert(forged); err != nil {
		t.Fatal(err)
	}
	if _, _, err := PendingAuth2Binding(app, sid, "not-encrypted"); !errors.Is(err, ErrAuth2Flow) {
		t.Fatal("accepted invalid binding data", err)
	}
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
	var row MemberToken
	db := orm.NewOrm()
	if err := db.QueryTable(&row).Filter("token", other.key).One(&row); err != nil {
		t.Fatal(err)
	}
	if !row.IsValid || row.Email != "" || row.CanReset(row.Token, "", 30, time.Now()) || row.MemberId != 0 {
		t.Fatal("OAuth ticket eligible for reset")
	}
	table, err := quotedTable(row.TableNameWithPrefix())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Raw("UPDATE "+table+" SET valid_time=? WHERE token_id=?", flowTime(db, time.Now().Add(-time.Minute)), row.TokenId).Exec(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := PendingAuth2Binding(app, sid, b); err == nil {
		t.Fatal("expired binding returned")
	}
	if err := other.Consume(db); !errors.Is(err, ErrAuth2Flow) {
		t.Fatal("expired binding consumed", err)
	}
	create(nil)
	if err := db.Read(&row); err != orm.ErrNoRows {
		t.Fatal("expired binding retained", err)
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
