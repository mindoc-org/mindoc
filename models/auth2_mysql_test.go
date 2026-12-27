package models

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/beego/beego/v2/client/orm"
	"github.com/beego/beego/v2/server/web"
	"github.com/go-sql-driver/mysql"
	"github.com/mindoc-org/mindoc/utils/auth2"
)

// Use a disposable MySQL database. A child process isolates the default ORM
// alias and local time zone from the SQLite tests.
func TestMySQLAuthorization(t *testing.T) {
	dsn := os.Getenv("MINDOC_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set MINDOC_TEST_MYSQL_DSN for the MySQL regression suite")
	}
	zone := os.Getenv("MINDOC_AUTH_TEST_CHILD")
	if zone == "" {
		for _, loc := range []string{"Asia/Shanghai", "America/New_York"} {
			cmd := exec.Command(os.Args[0], "-test.run=^TestMySQLAuthorization$", "-test.v")
			cmd.Env = append(os.Environ(), "MINDOC_AUTH_TEST_CHILD="+loc, "TZ=UTC")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%s: %v\n%s", loc, err, out)
			}
		}
		return
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("MINDOC_APP_KEY", "auth-test")
	time.Local = time.UTC
	cfg, err := mysql.ParseDSN(dsn)
	must(err)
	cfg.ParseTime = true
	cfg.Loc, err = time.LoadLocation(zone)
	must(err)
	orm.DefaultTimeLoc = cfg.Loc
	if cfg.Params == nil {
		cfg.Params = map[string]string{}
	}
	cfg.Params["time_zone"] = "'+00:00'"
	var id [8]byte
	rand.Read(id[:])
	prefix := "qa_" + hex.EncodeToString(id[:]) + "_"
	must(web.AppConfig.Set("db_prefix", prefix))
	must(orm.RegisterDataBase("default", "mysql", cfg.FormatDSN()))
	orm.RegisterModelWithPrefix(prefix, NewMember(), NewMemberToken(), NewWorkWeixinAccount())
	db, err := orm.GetDB("default")
	must(err)
	defer db.Close()
	defer func() {
		for _, table := range []string{"members", "member_token", "workweixin_accounts"} {
			if _, err := db.Exec("DROP TABLE IF EXISTS " + prefix + table); err != nil {
				t.Error(err)
			}
		}
	}()
	must(orm.RunSyncdb("default", false, false))
	for _, info := range []*auth2.UserInfo{nil, {UserId: "test", Mobile: "1"}} {
		start := time.Now().Unix()
		ticket, err := NewAuth2Flow("app", "sid", info)
		must(err)
		end := time.Now().Unix()
		stage := "state"
		if info != nil {
			stage = "bind"
		}
		key := flowKey("app", "sid", stage, ticket)
		var issued, expires int64
		must(db.QueryRow("SELECT UNIX_TIMESTAMP(send_time),UNIX_TIMESTAMP(valid_time) FROM "+prefix+"member_token WHERE token=?", key).Scan(&issued, &expires))
		if issued < start || issued > end || expires-issued != 900 {
			t.Fatalf("expected a 900s UTC ticket, got issued=%d expires=%d start=%d", issued, expires, start)
		}
		_, err = db.Exec("UPDATE "+prefix+"member_token SET valid_time=FROM_UNIXTIME(?) WHERE token=?", time.Now().Unix(), key)
		must(err)
		if info != nil {
			if _, _, err := PendingAuth2Binding("app", "sid", ticket); err == nil {
				t.Fatal("expired binding returned")
			}
		}
		if err := (&Auth2Flow{key: key}).Consume(orm.NewOrm()); err != ErrAuth2Flow {
			t.Fatal("expiry boundary", err)
		}
	}
	testAuth2Flows(t)
	testBindingCredentialChanges(t)
	testConcurrentPasswordChange(t)
	m := &Member{Account: "quota", AuthMethod: "local", Email: "quota@example.org", Password: "before"}
	_, err = orm.NewOrm().Insert(m)
	must(err)
	issue := func() error {
		return (&MemberToken{MemberId: m.MemberId, Email: m.Email, Token: rand.Text()}).IssueReset(1)
	}
	must(issue())
	if err := issue(); !errors.Is(err, ErrResetLimit) {
		t.Errorf("ignored fresh reset in %s: %v", zone, err)
	}
	// Older releases stored the DSN's local wall time. Their records must
	// still enforce the quota and leave it after one hour.
	for _, age := range []time.Duration{59 * time.Minute, 61 * time.Minute} {
		_, err = db.Exec("UPDATE "+prefix+"member_token SET send_time=? WHERE member_id=?", time.Now().Add(-age), m.MemberId)
		must(err)
		if age < time.Hour {
			if err := issue(); !errors.Is(err, ErrResetLimit) {
				t.Errorf("forgot recent record in %s: %v", zone, err)
			}
		}
	}
	const n = 6
	results := make(chan error, n)
	for range n {
		go func() { results <- issue() }()
	}
	success := 0
	for range n {
		if err := <-results; err == nil {
			success++
		} else if !errors.Is(err, ErrResetLimit) {
			t.Error(err)
		}
	}
	if success != 1 {
		t.Fatalf("expected one reset after expiry in %s, got %d", zone, success)
	}
}

func TestMySQLResetCutoffDuringFallback(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	// At 01:30 EST the window also includes 01:00..01:29 EST.
	now := time.Date(2025, 11, 2, 6, 30, 0, 0, time.UTC)
	if got := mysqlResetCutoff(now, loc); got != "2025-11-02 01:00:00" {
		t.Fatal(got)
	}
}
