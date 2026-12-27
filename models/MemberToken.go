package models

import (
	"errors"
	"strings"
	"time"

	"github.com/beego/beego/v2/client/orm"
	"github.com/mindoc-org/mindoc/conf"
)

type MemberToken struct {
	TokenId   int       `orm:"column(token_id);pk;auto;unique" json:"token_id"`
	MemberId  int       `orm:"column(member_id);type(int)" json:"member_id"`
	Token     string    `orm:"column(token);size(150);index" json:"token"`
	Email     string    `orm:"column(email);size(255)" json:"email"`
	IsValid   bool      `orm:"column(is_valid)" json:"is_valid"`
	ValidTime time.Time `orm:"column(valid_time);null" json:"valid_time"`
	SendTime  time.Time `orm:"column(send_time);auto_now_add;type(datetime)" json:"send_time"`
}

// TableName 获取对应数据库表名.
func (m *MemberToken) TableName() string {
	return "member_token"
}

// TableEngine 获取数据使用的引擎.
func (m *MemberToken) TableEngine() string {
	return "INNODB"
}

func (m *MemberToken) TableNameWithPrefix() string {
	return conf.GetDatabasePrefix() + m.TableName()
}

func NewMemberToken() *MemberToken {
	return &MemberToken{}
}

func (m *MemberToken) InsertOrUpdate() (*MemberToken, error) {
	o := orm.NewOrm()

	if m.TokenId > 0 {
		_, err := o.Update(m)
		return m, err
	}
	_, err := o.Insert(m)

	return m, err
}

func (m *MemberToken) FindByFieldFirst(field string, value interface{}) (*MemberToken, error) {
	o := orm.NewOrm()

	err := o.QueryTable(m).Filter(field, value).OrderBy("-token_id").One(m)

	return m, err
}

var ErrResetLimit = errors.New("password reset request limit reached")

// Serialize the count and insert per account. A write first also takes the
// SQLite writer lock before reading the quota, including across instances.
func (m *MemberToken) IssueReset(limit int) error {
	return withCommittedTx(orm.NewOrm(), func(tx orm.TxOrmer) error {
		if err := lockMember(tx, m.MemberId); err != nil {
			return err
		}
		if err := tx.QueryTable(NewMember()).Filter("member_id", m.MemberId).Filter("email", m.Email).
			Filter("status", 0).Filter("auth_method", conf.AuthMethodLocal).One(&Member{}, "member_id"); err != nil {
			return err
		}
		count, err := m.recentResetCount(tx, time.Now())
		if err != nil {
			return err
		}
		if count >= int64(limit) {
			return ErrResetLimit
		}
		_, err = tx.Insert(m)
		return err
	})
}

func (m *MemberToken) recentResetCount(tx orm.TxOrmer, now time.Time) (int64, error) {
	if tx.Driver().Type() != orm.DRMySQL {
		return tx.QueryTable(m).Filter("email", m.Email).Filter("send_time__gte", now.Add(-time.Hour)).Count()
	}
	// Existing DATETIME records and new inserts use the driver's DSN loc.
	// A time.Time filter would instead be converted to Beego's detected DB zone.
	table, err := quotedTable(m.TableNameWithPrefix())
	if err != nil {
		return 0, err
	}
	var count int64
	err = tx.Raw("SELECT COUNT(*) FROM "+table+" WHERE email=? AND send_time>=?", m.Email, mysqlResetCutoff(now, orm.DefaultTimeLoc)).QueryRow(&count)
	return count, err
}

func mysqlResetCutoff(now time.Time, loc *time.Location) string {
	start := now.Add(-time.Hour).In(loc)
	since := start.Format(time.DateTime)
	// A repeated hour has no offset in DATETIME. Include both occurrences
	// rather than dropping messages sent just after the clocks moved back.
	if _, change := start.ZoneBounds(); !change.IsZero() && !change.After(now) {
		since = min(since, change.Format(time.DateTime))
	}
	return since
}

func lockMember(tx orm.TxOrmer, id int) error {
	table, err := quotedTable(NewMember().TableNameWithPrefix())
	if err != nil {
		return err
	}
	_, err = tx.Raw("UPDATE "+table+" SET status=status WHERE member_id=?", id).Exec()
	return err
}

// Keep the issuance records for rate limiting. Always update the member first
// so issuance, redemption and explicit password changes use the same lock order.
func revokeResetLinks(tx orm.TxOrmer, id int) error {
	_, err := tx.QueryTable(NewMemberToken()).Filter("member_id", id).Filter("is_valid", false).
		Update(orm.Params{"is_valid": true, "valid_time": time.Now()})
	if err != nil {
		return err
	}
	// Explicit password changes retire any transparent migration proof.
	_, err = tx.QueryTable(NewMemberToken()).Filter("member_id", id).Filter("email", "").
		Filter("is_valid", true).Filter("token__startswith", "session:").Delete()
	return err
}

var ErrResetExpired = errors.New("password reset link expired")

func (m *MemberToken) CanReset(token, email string, minutes int, now time.Time) bool {
	return m.Email != "" && token != "" && m.Token == token && strings.EqualFold(m.Email, email) &&
		!m.IsValid && m.ValidTime.IsZero() && !now.Before(m.SendTime) &&
		now.Before(m.SendTime.Add(time.Duration(minutes)*time.Minute))
}

// Consume the link and change only the still-active local account it was issued for.
func (m *MemberToken) ResetPassword(digest string, minutes int) error {
	return withCommittedTx(orm.NewOrm(), func(tx orm.TxOrmer) error {
		if err := lockMember(tx, m.MemberId); err != nil {
			return err
		}
		now := time.Now()
		if !m.CanReset(m.Token, m.Email, minutes, now) {
			return ErrResetExpired
		}
		n, err := tx.QueryTable(m).Filter("token_id", m.TokenId).Filter("is_valid", false).
			Filter("member_id", m.MemberId).Filter("token", m.Token).
			Update(orm.Params{"is_valid": true, "valid_time": now})
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrResetExpired
		}
		n, err = tx.QueryTable(NewMember()).Filter("member_id", m.MemberId).Filter("email", m.Email).
			Filter("status", 0).Filter("auth_method", conf.AuthMethodLocal).Update(orm.Params{"password": digest})
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrResetExpired
		}
		return revokeResetLinks(tx, m.MemberId)
	})
}
