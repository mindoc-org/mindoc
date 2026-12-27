package models

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"testing"

	"github.com/beego/beego/v2/client/orm"
	"github.com/beego/beego/v2/server/web"
	_ "github.com/lib/pq"
)

func TestPostgresLegacyFlowSchema(t *testing.T) {
	dsn := os.Getenv("MINDOC_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set MINDOC_TEST_POSTGRES_DSN for PostgreSQL migration tests")
	}
	if os.Getenv("MINDOC_PG_TEST_CHILD") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestPostgresLegacyFlowSchema$", "-test.v")
		cmd.Env = append(os.Environ(), "MINDOC_PG_TEST_CHILD=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(web.AppConfig.Set("db_adapter", "postgres"))
	must(web.AppConfig.Set("db_prefix", "TeSt_"))
	must(orm.RegisterDataBase("default", "postgres", dsn))
	orm.RegisterModelWithPrefix("TeSt_", NewMember())
	orm.BootStrap()
	db, err := orm.GetDB("default")
	must(err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	var id [8]byte
	rand.Read(id[:])
	a := "qa_" + hex.EncodeToString(id[:])
	b := a + "_site"
	exec := func(sql string) { t.Helper(); _, err := db.Exec(sql); must(err) }
	for _, schema := range []string{a, b} {
		exec("CREATE SCHEMA " + schema)
		defer exec("DROP SCHEMA " + schema + " CASCADE")
	}
	exec("SET search_path TO " + a + "," + b)
	exec("CREATE TABLE " + b + `."TeSt_members" (member_id int)`)
	flow := b + `."TeSt_auth2_flow"`
	exec("CREATE TABLE " + flow + " (flow_key text,expires bigint,payload text)")
	insert := "INSERT INTO " + flow + " VALUES(repeat('a',64),1,'expired')"
	exec(insert)
	must(RetireLegacyAuth2Flows())
	count := func(want int) {
		t.Helper()
		var got int
		must(db.QueryRow("SELECT count(*) FROM " + flow).Scan(&got))
		if got != want {
			t.Fatalf("expected %d records, got %d", want, got)
		}
	}
	count(0)
	// A different site in the first schema must not clear the second
	// site's table merely because the same prefix is in use.
	exec("CREATE TABLE " + a + `."TeSt_members" (member_id int)`)
	exec(insert)
	must(RetireLegacyAuth2Flows())
	count(1)
}
