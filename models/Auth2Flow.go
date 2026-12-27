package models

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/beego/beego/v2/client/orm"
	"github.com/mindoc-org/mindoc/conf"
	"github.com/mindoc-org/mindoc/utils/auth2"
)

// Use the existing token ledger so upgrading a working site needs no DDL.
// OAuth tickets have no member or mailbox and are permanently ineligible
// for password resets. Only their session-bound digests are stored.
type Auth2Flow struct{ key string }

const flowLifetime = 15 * time.Minute

var ErrAuth2Flow = errors.New("invalid or expired authorization")

// Only the intermediate build persisted third-party profiles. Its in-flight
// tickets cannot be resumed. Never create the table or touch other sites.
func RetireLegacyAuth2Flows() error {
	db := orm.NewOrm()
	name := conf.GetDatabasePrefix() + "auth2_flow"
	table, err := quotedTable(name)
	if err != nil {
		return err
	}
	var lookup string
	args := []any{name}
	switch db.Driver().Type() {
	case orm.DRSqlite:
		lookup = "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=? COLLATE NOCASE"
	case orm.DRMySQL:
		lookup = "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name=? AND table_type='BASE TABLE'"
	case orm.DRPostgres:
		// Resolve both names as PostgreSQL does for unqualified queries. A
		// later schema may hold another site with the same table prefix.
		members, err := quotedTable(NewMember().TableNameWithPrefix())
		if err != nil {
			return err
		}
		lookup = `SELECT COUNT(*) FROM pg_catalog.pg_class f
			JOIN pg_catalog.pg_class m ON m.relnamespace=f.relnamespace
			WHERE f.oid=pg_catalog.to_regclass(?) AND m.oid=pg_catalog.to_regclass(?)
			AND f.relkind IN ('r','p') AND m.relkind IN ('r','p')`
		args = []any{table, members}
	default:
		return nil
	}
	var count int
	if err := db.Raw(lookup, args...).QueryRow(&count); err != nil || count == 0 {
		return err
	}
	_, err = db.Raw("DELETE FROM " + table + " WHERE length(flow_key)=64 AND expires IS NOT NULL AND payload IS NOT NULL").Exec()
	return err
}

func flowKey(app, session, stage, nonce string) string {
	return fmt.Sprintf("oauth:2:%x", sha256.Sum256([]byte(app+"\x00"+session+"\x00"+stage+"\x00"+nonce)))
}

// Bind UTC text on both sides of the comparison. The MySQL driver converts
// time.Time to its DSN location, whereas Beego formats query arguments in
// the database session's location. Neither should change a ticket's lifetime.
func flowTime(db orm.QueryExecutor, t time.Time) string {
	if db.Driver().Type() == orm.DRPostgres {
		return t.UTC().Format(time.RFC3339)
	}
	return t.UTC().Format(time.DateTime)
}

// Keep third-party personal data out of reset records and browser-visible
// plaintext. Go generates a fresh GCM nonce for every pending binding.
func bindingCipher() (cipher.AEAD, error) {
	key := sha256.Sum256([]byte("mindoc/auth2/binding/v1\x00" + conf.GetAppKey()))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func NewAuth2Flow(app, session string, info *auth2.UserInfo) (string, error) {
	if app == "" || session == "" {
		return "", ErrAuth2Flow
	}
	stage, ticket := "state", rand.Text()
	if info != nil {
		if info.UserId == "" || info.Mobile == "" {
			return "", ErrAuth2Flow
		}
		stage = "bind"
		payload, err := json.Marshal(info)
		if err != nil {
			return "", err
		}
		aead, err := bindingCipher()
		if err != nil {
			return "", err
		}
		ticket = base64.RawURLEncoding.EncodeToString(aead.Seal(nil, nil, payload, []byte(app+"\x00"+session)))
	}
	db := orm.NewOrm()
	now := time.Now()
	table, err := quotedTable(NewMemberToken().TableNameWithPrefix())
	if err != nil {
		return "", err
	}
	if _, err = db.Raw("DELETE FROM "+table+" WHERE member_id=0 AND email='' AND token LIKE 'oauth:%' AND is_valid=? AND valid_time<=?", true, flowTime(db, now)).Exec(); err != nil {
		return "", err
	}
	if _, err = db.Raw("INSERT INTO "+table+" (member_id,email,token,is_valid,send_time,valid_time) VALUES (0,'',?,?,?,?)",
		flowKey(app, session, stage, ticket), true, flowTime(db, now), flowTime(db, now.Add(flowLifetime))).Exec(); err != nil {
		return "", err
	}
	return ticket, nil
}

func ConsumeAuth2State(app, session, nonce string) error {
	return (&Auth2Flow{key: flowKey(app, session, "state", nonce)}).Consume(orm.NewOrm())
}

func PendingAuth2Binding(app, session, ticket string) (*Auth2Flow, auth2.UserInfo, error) {
	var info auth2.UserInfo
	flow := &Auth2Flow{key: flowKey(app, session, "bind", ticket)}
	db := orm.NewOrm()
	table, err := quotedTable(NewMemberToken().TableNameWithPrefix())
	if err != nil {
		return nil, info, err
	}
	var id int64
	err = db.Raw("SELECT token_id FROM "+table+" WHERE token=? AND member_id=0 AND email='' AND is_valid=? AND valid_time>?", flow.key, true, flowTime(db, time.Now())).QueryRow(&id)
	if err != nil {
		return nil, info, err
	}
	aead, err := bindingCipher()
	if err != nil {
		return nil, info, err
	}
	ciphertext, err := base64.RawURLEncoding.Strict().DecodeString(ticket)
	if err != nil {
		return nil, info, ErrAuth2Flow
	}
	payload, err := aead.Open(nil, nil, ciphertext, []byte(app+"\x00"+session))
	if err != nil || json.Unmarshal(payload, &info) != nil || info.UserId == "" || info.Mobile == "" {
		return nil, auth2.UserInfo{}, ErrAuth2Flow
	}
	return flow, info, nil
}

// Delete in a single statement. For bindings this runs inside the transaction
// that creates the account/link, so a failed attempt can be retried.
func (f *Auth2Flow) Consume(db orm.QueryExecutor) error {
	table, err := quotedTable(NewMemberToken().TableNameWithPrefix())
	if err != nil {
		return err
	}
	result, err := db.Raw("DELETE FROM "+table+" WHERE token=? AND member_id=0 AND email='' AND is_valid=? AND valid_time>?", f.key, true, flowTime(db, time.Now())).Exec()
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrAuth2Flow
	}
	return nil
}

// ConsumeForMember uses the same member -> token lock order as password
// changes. Recheck the identity after waiting and keep concurrent profile edits.
func (f *Auth2Flow) ConsumeForMember(tx orm.TxOrmer, member *Member) error {
	if err := lockMember(tx, member.MemberId); err != nil {
		return err
	}
	current := Member{MemberId: member.MemberId}
	if err := tx.Read(&current); err != nil {
		return err
	}
	if current.Status != 0 || current.AuthMethod != member.AuthMethod || current.Password != member.Password || current.Account != member.Account {
		return ErrAuth2Flow
	}
	if err := f.Consume(tx); err != nil {
		return err
	}
	current.ResolveRoleName()
	*member = current
	return nil
}
