package models

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/beego/beego/v2/client/orm"
	"github.com/mindoc-org/mindoc/conf"
	"github.com/mindoc-org/mindoc/utils/auth2"
)

// Each window gets its own state and, after authorization, a separate binding
// ticket. Only the digest is persisted. Session values never supply identities.
type Auth2Flow struct {
	Key     string `orm:"column(flow_key);pk;size(64)"`
	Expires int64  `orm:"column(expires);index"`
	Payload string `orm:"column(payload);type(text)"`
}

func (*Auth2Flow) TableName() string   { return "auth2_flow" }
func (*Auth2Flow) TableEngine() string { return "INNODB" }

var ErrAuth2Flow = errors.New("invalid or expired authorization")

func flowKey(app, session, stage, nonce string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(app+"\x00"+session+"\x00"+stage+"\x00"+nonce)))
}

func NewAuth2Flow(app, session string, info *auth2.UserInfo) (string, error) {
	if app == "" || session == "" {
		return "", ErrAuth2Flow
	}
	stage := "state"
	var payload []byte
	if info != nil {
		if info.UserId == "" || info.Mobile == "" {
			return "", ErrAuth2Flow
		}
		stage = "bind"
		var err error
		payload, err = json.Marshal(info)
		if err != nil {
			return "", err
		}
	}
	db := orm.NewOrm()
	now := time.Now()
	nonce := rand.Text()
	flow := &Auth2Flow{Key: flowKey(app, session, stage, nonce), Expires: now.Add(15 * time.Minute).Unix(), Payload: string(payload)}
	table, err := quotedTable(conf.GetDatabasePrefix() + flow.TableName())
	if err != nil {
		return "", err
	}
	if _, err := db.Raw("DELETE FROM "+table+" WHERE expires<=?", now.Unix()).Exec(); err != nil {
		return "", err
	}
	_, err = db.Insert(flow)
	return nonce, err
}

func ConsumeAuth2State(app, session, nonce string) error {
	return (&Auth2Flow{Key: flowKey(app, session, "state", nonce)}).Consume(orm.NewOrm())
}

func PendingAuth2Binding(app, session, nonce string) (*Auth2Flow, auth2.UserInfo, error) {
	var info auth2.UserInfo
	flow := &Auth2Flow{Key: flowKey(app, session, "bind", nonce)}
	if err := orm.NewOrm().Read(flow); err != nil {
		return nil, info, err
	}
	if flow.Expires <= time.Now().Unix() || json.Unmarshal([]byte(flow.Payload), &info) != nil || info.UserId == "" || info.Mobile == "" {
		return nil, info, ErrAuth2Flow
	}
	return flow, info, nil
}

// Delete in a single statement. For bindings this runs inside the transaction
// that creates the account/link, so a failed attempt can be retried.
func (f *Auth2Flow) Consume(db orm.QueryExecutor) error {
	table, err := quotedTable(conf.GetDatabasePrefix() + f.TableName())
	if err != nil {
		return err
	}
	result, err := db.Raw("DELETE FROM "+table+" WHERE flow_key=? AND expires>?", f.Key, time.Now().Unix()).Exec()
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
