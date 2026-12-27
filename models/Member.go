// Package models .
package models

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"

	"math"

	"github.com/beego/beego/v2/client/orm"
	"github.com/beego/beego/v2/core/logs"
	"github.com/beego/beego/v2/server/web"
	"github.com/beego/i18n"
	"github.com/mindoc-org/mindoc/conf"
	"github.com/mindoc-org/mindoc/utils"
)

var LdapDefaultTimeout = 8 * time.Second

type Member struct {
	MemberId int    `orm:"pk;auto;unique;column(member_id)" json:"member_id"`
	Account  string `orm:"size(100);unique;column(account);description(登录名)" json:"account"`
	RealName string `orm:"size(255);column(real_name);description(真实姓名)" json:"real_name"`
	Password string `orm:"size(1000);column(password);description(密码)" json:"-"`
	//认证方式: local 本地数据库 /ldap LDAP
	AuthMethod  string `orm:"column(auth_method);default(local);size(50);description(授权方式 local:本地校验 ldap：LDAP用户校验)" json:"auth_method"`
	Description string `orm:"column(description);size(2000);description(描述)" json:"description"`
	Email       string `orm:"size(100);column(email);unique;description(邮箱)" json:"email"`
	Phone       string `orm:"size(255);column(phone);null;default(null);description(手机)" json:"phone"`
	Avatar      string `orm:"size(1000);column(avatar);description(头像)" json:"avatar"`
	//用户角色：0 超级管理员 /1 管理员/ 2 普通用户/ 3 只读用户 .
	Role          conf.SystemRole `orm:"column(role);type(int);default(1);index;description(用户角色： 0：超级管理员 1：管理员 2：普通用户 3：只读用户)" json:"role"`
	RoleName      string          `orm:"-" json:"role_name"`
	Status        int             `orm:"column(status);type(int);default(0);description(状态  0：启用 1：禁用)" json:"status"` //用户状态：0 正常/1 禁用
	CreateTime    time.Time       `orm:"type(datetime);column(create_time);auto_now_add;description(创建时间)" json:"create_time"`
	CreateAt      int             `orm:"type(int);column(create_at);description(创建人id)" json:"create_at"`
	LastLoginTime time.Time       `orm:"type(datetime);column(last_login_time);null;description(最后登录时间)" json:"last_login_time"`
	//i18n
	Lang string `orm:"-"`
}

// TableName 获取对应数据库表名.
func (m *Member) TableName() string {
	return "members"
}

// TableEngine 获取数据使用的引擎.
func (m *Member) TableEngine() string {
	return "INNODB"
}

func (m *Member) TableNameWithPrefix() string {
	return conf.GetDatabasePrefix() + m.TableName()
}

func NewMember() *Member {
	return &Member{}
}

func (m *Member) migrationProof(old, current string) string {
	mac := hmac.New(sha256.New, []byte(conf.GetAppKey()))
	fmt.Fprintf(mac, "session-migration\x00%d\x00%s\x00%s", m.MemberId, old, current)
	return "session:" + hex.EncodeToString(mac.Sum(nil))
}

func (m *Member) AcceptsSession(previous Member) bool {
	if m.Status != 0 || previous.MemberId != m.MemberId || previous.Account != m.Account || previous.AuthMethod != m.AuthMethod {
		return false
	}
	if previous.Password == m.Password {
		return true
	}
	if previous.Password == "" || m.AuthMethod != conf.AuthMethodLocal || !utils.PasswordNeedsUpgrade(previous.Password) || utils.PasswordNeedsUpgrade(m.Password) {
		return false
	}
	// Only the first request carrying a pre-upgrade session needs a lookup.
	var record MemberToken
	proof := m.migrationProof(previous.Password, m.Password)
	err := orm.NewOrm().QueryTable(&record).Filter("member_id", m.MemberId).Filter("email", "").
		Filter("is_valid", true).Filter("token", proof).One(&record, "token")
	return err == nil && hmac.Equal([]byte(record.Token), []byte(proof))
}

func (m *Member) CanChangePassword() bool {
	return m.AuthMethod == conf.AuthMethodLocal && m.Password != ""
}

// ChangePassword applies only to the credential verified by the caller.
// A reset, administrative change or disablement must win over a stale form.
func (m *Member) ChangePassword(digest string) error {
	if !m.CanChangePassword() || digest == "" || m.Status != 0 {
		return ErrorMemberPasswordError
	}
	o := orm.NewOrm()
	if err := m.validateUpdateEmail(o); err != nil {
		return err
	}
	err := withCommittedTx(o, func(tx orm.TxOrmer) error {
		n, err := tx.QueryTable(m).Filter("member_id", m.MemberId).
			Filter("auth_method", conf.AuthMethodLocal).Filter("status", 0).
			Filter("password", m.Password).Update(orm.Params{"password": digest})
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrorMemberPasswordError
		}
		return revokeResetLinks(tx, m.MemberId)
	})
	if err == nil {
		m.Password = digest
	}
	return err
}

// Login 用户登录.
func (m *Member) Login(account string, password string) (*Member, error) {
	o := orm.NewOrm()

	member := &Member{}

	err := o.QueryTable(member).Filter("account", account).One(member)
	if err == orm.ErrNoRows {
		err = o.QueryTable(member).Filter("email", account).One(member)
	}
	if err != nil && err != orm.ErrNoRows {
		return nil, err
	}
	if err == orm.ErrNoRows {
		if web.AppConfig.DefaultBool("ldap_enable", false) {
			logs.Info("转入LDAP登陆 ->", account)
			return member.ldapLogin(account, password)
		} else if web.AppConfig.DefaultString("http_login_url", "") != "" {
			logs.Info("转入 HTTP 接口登陆 ->", account)
			return member.httpLogin(account, password)
		} else {
			logs.Error("user login for `%s`: %s", account, err)
			return member, ErrMemberNoExist
		}
	}

	if member.Status != 0 {
		return nil, ErrorMemberPasswordError
	}
	switch member.AuthMethod {
	case "local":
		ok, err := utils.PasswordVerify(member.Password, password)
		if !ok || err != nil {
			return nil, ErrorMemberPasswordError
		}
		if utils.PasswordNeedsUpgrade(member.Password) {
			// Old auto-created OAuth accounts had a shared default password.
			if password == "123456" {
				for _, binding := range []struct {
					table  any
					column string
				}{
					{NewWorkWeixinAccount(), "workweixin_user_id"},
					{NewDingTalkAccount(), "dingtalk_user_id"},
				} {
					n, err := o.QueryTable(binding.table).Filter("member_id", member.MemberId).Filter(binding.column, member.Account).Count()
					if err != nil {
						return nil, err
					}
					if n != 0 {
						return nil, ErrorMemberPasswordError
					}
				}
			}
			digest, err := utils.PasswordHash(password)
			if err != nil {
				return nil, err
			}
			// Do not overwrite a concurrent password reset or account change.
			proof := member.migrationProof(member.Password, digest)
			var updated int64
			err = withCommittedTx(o, func(tx orm.TxOrmer) error {
				n, err := tx.QueryTable(member).Filter("member_id", member.MemberId).Filter("account", member.Account).
					Filter("status", 0).Filter("auth_method", "local").Filter("password", member.Password).
					Update(orm.Params{"password": digest})
				if err != nil || n != 1 {
					return err
				}
				updated = n
				_, err = tx.Insert(&MemberToken{MemberId: member.MemberId, Token: proof, IsValid: true})
				return err
			})
			if err != nil {
				return nil, err
			}
			if updated != 1 {
				// A parallel login may already have upgraded this exact credential.
				current, err := NewMember().Find(member.MemberId)
				if err != nil {
					return nil, err
				}
				if current.Password == member.Password || !current.AcceptsSession(*member) {
					return nil, ErrorMemberPasswordError
				}
				return current, nil
			}
			member.Password = digest
		}
		member.ResolveRoleName()
		return member, nil
	case "ldap":
		return member.ldapLogin(account, password)
	case "http":
		return member.httpLogin(account, password)
	default:
		return member, ErrMemberAuthMethodInvalid
	}

}

// TmpLogin 用于钉钉临时登录
//func (m *Member) TmpLogin(account string) (*Member, error) {
//	o := orm.NewOrm()
//	member := &Member{}
//	err := o.Raw("select * from md_members where account = ? and status = 0 limit 1;", account).QueryRow(member)
//	if err != nil {
//		return member, ErrorMemberPasswordError
//	}
//	return member, nil
//}

// ldapLogin 通过LDAP登陆
func (m *Member) ldapLogin(account string, password string) (*Member, error) {
	if !web.AppConfig.DefaultBool("ldap_enable", false) {
		return m, ErrMemberAuthMethodInvalid
	}
	var err error
	var ldapOpt ldap.DialOpt
	ldap_scheme := web.AppConfig.DefaultString("ldap_scheme", "ldap")
	dialer := net.Dialer{Timeout: LdapDefaultTimeout}
	ldap_host, _ := web.AppConfig.String("ldap_host")
	ldap_host = strings.Trim(ldap_host, "[]")
	if ldap_scheme == "ldaps" {
		ldapOpt = ldap.DialWithTLSDialer(&tls.Config{ServerName: ldap_host, MinVersion: tls.VersionTLS12}, &dialer)
	} else if ldap_scheme == "ldap" {
		ldapOpt = ldap.DialWithDialer(&dialer)
	} else {
		return nil, ErrMemberAuthMethodInvalid
	}
	ldap_port := web.AppConfig.DefaultInt("ldap_port", 3268)
	ldap_url := ldap_scheme + "://" + net.JoinHostPort(ldap_host, strconv.Itoa(ldap_port))
	lc, err := ldap.DialURL(ldap_url, ldapOpt)
	if err != nil {
		logs.Error("绑定 LDAP 用户失败 ->", err)
		return m, ErrLDAPConnect
	}
	defer lc.Close()
	lc.SetTimeout(LdapDefaultTimeout)
	ldapuser, _ := web.AppConfig.String("ldap_user")
	ldappass, _ := web.AppConfig.String("ldap_password")
	err = lc.Bind(ldapuser, ldappass)
	if err != nil {
		logs.Error("绑定 LDAP 用户失败 ->", err)
		return m, ErrLDAPFirstBind
	}
	ldapbase, _ := web.AppConfig.String("ldap_base")
	ldapfilter, _ := web.AppConfig.String("ldap_filter")
	ldapaccount, _ := web.AppConfig.String("ldap_account")
	ldapmail, _ := web.AppConfig.String("ldap_mail")
	// 判断account是否是email
	isEmail := false
	var email string
	ldapattr := ldapaccount
	if ok, err := regexp.MatchString(conf.RegexpEmail, account); ok && err == nil {
		isEmail = true
		email = account
		ldapattr = ldapmail
	}
	searchRequest := ldap.NewSearchRequest(
		ldapbase,
		ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 0, 0, false,
		// 修改objectClass通过配置文件获取值
		fmt.Sprintf("(&(%s)(%s=%s))", ldapfilter, ldapattr, ldap.EscapeFilter(account)),
		[]string{"dn", ldapmail, "cn", "ou", ldapaccount},
		nil,
	)
	searchResult, err := lc.Search(searchRequest)
	if err != nil {
		logs.Error("绑定 LDAP 用户失败 ->", err)
		return m, ErrLDAPSearch
	}
	if len(searchResult.Entries) != 1 {
		return m, ErrLDAPUserNotFoundOrTooMany
	}
	userdn := searchResult.Entries[0].DN
	err = lc.Bind(userdn, password)
	if err != nil {
		logs.Error("绑定 LDAP 用户失败 ->", err)
		return m, ErrorMemberPasswordError
	}

	ldap_cn := searchResult.Entries[0].GetAttributeValue("cn")
	ldap_mail := searchResult.Entries[0].GetAttributeValue(ldapmail)       // "mail"
	ldap_account := searchResult.Entries[0].GetAttributeValue(ldapaccount) // "sAMAccountName"

	m.RealName = ldap_cn
	m.Account = ldap_account
	m.AuthMethod = "ldap"
	// 如果ldap配置了email
	if len(ldap_mail) > 0 && strings.Contains(ldap_mail, "@") {
		// 如果member已配置email
		if len(m.Email) > 0 {
			// 如果member配置的email和ldap配置的email不同
			if m.Email != ldap_mail {
				return m, fmt.Errorf("ldap配置的email(%s)与数据库中已有email({%s})不同, 请联系管理员修改", ldap_mail, m.Email)
			}
		} else {
			// 如果member未配置email，则用ldap的email配置
			m.Email = ldap_mail
		}
	} else {
		// 如果ldap未配置email，则直接绑定到member
		if isEmail {
			m.Email = email
		}
	}
	if m.MemberId <= 0 {
		m.Avatar = "/static/images/headimgurl.jpg"
		m.Role = conf.SystemRole(web.AppConfig.DefaultInt("ldap_user_role", 2))
		m.CreateTime = time.Now()

		err = m.Add()
		if err != nil {
			logs.Error("自动注册LDAP用户错误", err)
			return m, ErrorMemberPasswordError
		}
		m.ResolveRoleName()
	} else {
		// 更新ldap信息
		err = m.Update("account", "real_name", "email", "auth_method")
		if err != nil {
			logs.Error("LDAP更新用户信息失败", err)
			return m, errors.New("LDAP更新用户信息失败")
		}
		m.ResolveRoleName()
	}
	return m, nil
}

type loginResponse struct {
	Code         int    `json:"errcode"`
	Email        string `json:"email"`
	Avatar       string `json:"avatar"`
	LegacyAvatar string `json:"avater"`
	RealName     string `json:"real_name"`
}

func requestLogin(endpoint, mode, secret, account, password string) (*loginResponse, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || strings.TrimSpace(secret) == "" {
		return nil, ErrMemberAuthMethodInvalid
	}
	// Keep tenant/routing parameters, but never send conflicting versions of signed fields.
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil || query.Has("account") || query.Has("password") || query.Has("time") || query.Has("sn") {
		return nil, ErrMemberAuthMethodInvalid
	}
	val := url.Values{
		"account":  {account},
		"password": {password},
		"time":     {strconv.FormatInt(time.Now().Unix(), 10)},
	}
	switch mode {
	case "hmac-sha256":
		if u.Scheme != "https" {
			return nil, ErrMemberAuthMethodInvalid
		}
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(val.Encode()))
		val.Set("sn", hex.EncodeToString(mac.Sum(nil)))
	case "legacy":
		// Existing integrations sign the encoded form followed by their shared secret.
		sum := md5.Sum([]byte(val.Encode() + secret))
		val.Set("sn", hex.EncodeToString(sum[:]))
	default:
		return nil, ErrMemberAuthMethodInvalid
	}
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(val.Encode()))
	if err != nil {
		return nil, ErrMemberAuthMethodInvalid
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Cache-Control", "no-store")
	resp, err := client.Do(req)
	if err != nil {
		return nil, ErrHTTPServerFail
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, ErrHTTPServerFail
	}
	const maxResponse = 1 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	var result loginResponse
	if err != nil || len(body) > maxResponse || json.Unmarshal(body, &result) != nil || result.Code != 200 {
		return nil, ErrHTTPServerFail
	}
	return &result, nil
}

func (m *Member) httpLogin(account, password string) (*Member, error) {
	endpoint, _ := web.AppConfig.String("http_login_url")
	secret, _ := web.AppConfig.String("http_login_secret")
	mode := web.AppConfig.DefaultString("http_login_sign", "legacy")
	result, err := requestLogin(endpoint, mode, secret, account, password)
	if err != nil {
		return nil, err
	}
	if m.MemberId <= 0 {
		m.Email = result.Email
		m.Avatar = result.Avatar
		if m.Avatar == "" {
			m.Avatar = result.LegacyAvatar
		}
		if m.Avatar == "" {
			m.Avatar = conf.URLForWithCdnImage("/static/images/headimgurl.jpg")
		}
		m.RealName = result.RealName
		m.Account = account
		m.AuthMethod = "http"
		m.Role = conf.SystemRole(web.AppConfig.DefaultInt("ldap_user_role", 2))
		m.CreateTime = time.Now()
		if err := m.Add(); err != nil {
			logs.Error("自动注册用户错误", err)
			return nil, ErrorMemberPasswordError
		}
	}
	m.ResolveRoleName()
	return m, nil
}

// Add 添加一个用户.
func (m *Member) Add() error {
	o := orm.NewOrm()

	if ok, err := regexp.MatchString(conf.RegexpAccount, m.Account); m.Account == "" || !ok || err != nil {
		return errors.New("账号只能由英文字母数字组成，且在3-50个字符")
	}
	if m.Email == "" {
		return errors.New("邮箱不能为空")
	}
	if !utils.ValidEmail(m.Email) {
		return errors.New("邮箱格式不正确")
	}
	if m.AuthMethod == "" {
		m.AuthMethod = "local"
	}
	if m.AuthMethod == "local" {
		if l := len([]rune(m.Password)); l < 6 || l > 50 {
			return errors.New("密码不能为空且必须在6-50个字符之间")
		}
	}
	if c, err := o.QueryTable(m).Filter("email", m.Email).Count(); err == nil && c > 0 {
		return errors.New("邮箱已被使用")
	}

	if m.AuthMethod == "local" {
		hash, err := utils.PasswordHash(m.Password)
		if err != nil {
			return errors.New("加密用户密码失败")
		}
		m.Password = hash
	} else {
		m.Password = ""
	}
	_, err := o.Insert(m)

	if err != nil {
		logs.Error("保存用户数据到数据时失败 =>", err)
		return errors.New("保存用户失败")
	}
	m.ResolveRoleName()
	return nil
}

func (m *Member) validateUpdateEmail(o orm.Ormer) error {
	if m.Email == "" {
		return errors.New("邮箱不能为空")
	}
	if c, err := o.QueryTable(m).Filter("email", m.Email).Exclude("member_id", m.MemberId).Count(); err == nil && c > 0 {
		return errors.New("邮箱已被使用")
	}
	return nil
}

// Update 更新用户信息.
func (m *Member) Update(cols ...string) error {
	o := orm.NewOrm()
	if err := m.validateUpdateEmail(o); err != nil {
		return err
	}
	var err error
	if len(cols) == 0 || slices.ContainsFunc(cols, func(col string) bool { return strings.EqualFold(col, "password") }) {
		err = withCommittedTx(o, func(tx orm.TxOrmer) error {
			if _, err := tx.Update(m, cols...); err != nil {
				return err
			}
			return revokeResetLinks(tx, m.MemberId)
		})
	} else {
		_, err = o.Update(m, cols...)
	}
	if err != nil {
		logs.Error("保存用户信息失败=>", err)
		return errors.New("保存用户信息失败")
	}
	return nil
}

func (m *Member) Find(id int, cols ...string) (*Member, error) {
	o := orm.NewOrm()

	if err := o.QueryTable(m).Filter("member_id", id).One(m, cols...); err != nil {
		return m, err
	}
	m.ResolveRoleName()
	return m, nil
}

func (m *Member) ResolveRoleName() {
	if m.Role == conf.MemberSuperRole {
		m.RoleName = i18n.Tr(m.Lang, "uc.super_admin")
	} else if m.Role == conf.MemberAdminRole {
		m.RoleName = i18n.Tr(m.Lang, "uc.admin")
	} else if m.Role == conf.MemberGeneralRole {
		m.RoleName = i18n.Tr(m.Lang, "uc.user")
	} else if m.Role == conf.MemberReaderRole {
		m.RoleName = i18n.Tr(m.Lang, "uc.read_usr")
	}
}

// 根据账号查找用户.
func (m *Member) FindByAccount(account string) (*Member, error) {
	o := orm.NewOrm()

	err := o.QueryTable(m).Filter("account", account).One(m)

	if err == nil {
		m.ResolveRoleName()
	}
	return m, err
}

// 批量查询用户
func (m *Member) FindByAccountList(accounts ...string) ([]*Member, error) {
	o := orm.NewOrm()

	var members []*Member
	_, err := o.QueryTable(m).Filter("account__in", accounts).All(&members)

	if err == nil {
		for _, item := range members {
			item.ResolveRoleName()
		}
	}
	return members, err
}

// 分页查找用户.
func (m *Member) FindToPager(pageIndex, pageSize int) ([]*Member, int, error) {
	o := orm.NewOrm()

	var members []*Member

	offset := (pageIndex - 1) * pageSize

	totalCount, err := o.QueryTable(m).Count()

	if err != nil {
		return members, 0, err
	}

	_, err = o.QueryTable(m).OrderBy("-member_id").Offset(offset).Limit(pageSize).All(&members)

	if err != nil {
		return members, 0, err
	}

	for _, tm := range members {
		tm.Lang = m.Lang
		tm.ResolveRoleName()
	}
	return members, int(totalCount), nil
}

func (m *Member) IsAdministrator() bool {
	if m == nil || m.MemberId <= 0 {
		return false
	}
	return m.Role == 0 || m.Role == 1
}

// 根据指定字段查找用户.
func (m *Member) FindByFieldFirst(field string, value interface{}) (*Member, error) {
	o := orm.NewOrm()

	err := o.QueryTable(m).Filter(field, value).OrderBy("-member_id").One(m)

	return m, err
}

// 校验用户.
func (m *Member) Valid(is_hash_password bool) error {

	//邮箱不能为空
	if m.Email == "" {
		return ErrMemberEmailEmpty
	}
	//用户描述必须小于500字
	if strings.Count(m.Description, "") > 500 {
		return ErrMemberDescriptionTooLong
	}
	if m.Role != conf.MemberGeneralRole && m.Role != conf.MemberSuperRole && m.Role != conf.MemberAdminRole && m.Role != conf.MemberReaderRole {
		return ErrMemberRoleError
	}
	if m.Status != 0 && m.Status != 1 {
		m.Status = 0
	}
	//邮箱格式校验
	if !utils.ValidEmail(m.Email) {
		return ErrMemberEmailFormatError
	}
	//如果是未加密密码，需要校验密码格式
	if !is_hash_password {
		if l := len([]rune(m.Password)); m.Password == "" || l > 50 || l < 6 {
			return ErrMemberPasswordFormatError
		}
	}
	//校验邮箱是否呗使用
	if member, err := NewMember().FindByFieldFirst("email", m.Email); err == nil && member.MemberId > 0 {
		if m.MemberId > 0 && m.MemberId != member.MemberId {
			return ErrMemberEmailExist
		}
		if m.MemberId <= 0 {
			return ErrMemberEmailExist
		}
	}

	if m.MemberId > 0 {
		//校验用户是否存在
		if _, err := NewMember().Find(m.MemberId); err != nil {
			return err
		}
	} else {
		//校验账号格式是否正确
		if ok, err := regexp.MatchString(conf.RegexpAccount, m.Account); m.Account == "" || !ok || err != nil {
			return ErrMemberAccountFormatError
		}
		//校验账号是否被使用
		if member, err := NewMember().FindByAccount(m.Account); err == nil && member.MemberId > 0 {
			return ErrMemberExist
		}
	}

	return nil
}

// 删除一个用户.
func (m *Member) Delete(oldId int, newId int) error {
	ormer := orm.NewOrm()

	o, err := ormer.Begin()
	if err != nil {
		return err
	}
	_, err = o.Raw("DELETE FROM " + siteTable("dingtalk_accounts") + " WHERE member_id = ?", oldId).Exec()
	if err != nil {
		o.Rollback()
		return err
	}
	_, err = o.Raw("DELETE FROM " + siteTable("workweixin_accounts") + " WHERE member_id = ?", oldId).Exec()
	if err != nil {
		o.Rollback()
		return err
	}

	_, err = o.Raw("DELETE FROM " + siteTable("members") + " WHERE member_id = ?", oldId).Exec()
	if err != nil {
		o.Rollback()
		return err
	}
	_, err = o.Raw("UPDATE " + siteTable("attachment") + " SET create_at = ? WHERE create_at = ?", newId, oldId).Exec()

	if err != nil {
		o.Rollback()
		return err
	}

	_, err = o.Raw("UPDATE " + siteTable("books") + " SET member_id = ? WHERE member_id = ?", newId, oldId).Exec()
	if err != nil {
		o.Rollback()
		return err
	}
	_, err = o.Raw("UPDATE " + siteTable("document_history") + " SET member_id=? WHERE member_id = ?", newId, oldId).Exec()
	if err != nil {
		o.Rollback()
		return err
	}
	_, err = o.Raw("UPDATE " + siteTable("document_history") + " SET modify_at=? WHERE modify_at = ?", newId, oldId).Exec()
	if err != nil {
		o.Rollback()
		return err
	}
	_, err = o.Raw("UPDATE " + siteTable("documents") + " SET member_id = ? WHERE member_id = ?;", newId, oldId).Exec()
	if err != nil {
		o.Rollback()
		return err
	}
	_, err = o.Raw("UPDATE " + siteTable("documents") + " SET modify_at = ? WHERE modify_at = ?", newId, oldId).Exec()
	if err != nil {
		o.Rollback()
		return err
	}
	_, err = o.Raw("UPDATE " + siteTable("blogs") + " SET member_id = ? WHERE member_id = ?;", newId, oldId).Exec()

	if err != nil {
		o.Rollback()
		return err
	}
	_, err = o.Raw("UPDATE " + siteTable("blogs") + " SET modify_at = ? WHERE modify_at = ?", newId, oldId).Exec()
	if err != nil {
		o.Rollback()
		return err
	}

	_, err = o.Raw("UPDATE " + siteTable("templates") + " SET modify_at = ? WHERE modify_at = ?", newId, oldId).Exec()
	if err != nil {
		o.Rollback()
		return err
	}

	_, err = o.Raw("UPDATE " + siteTable("templates") + " SET member_id = ? WHERE member_id = ?", newId, oldId).Exec()
	if err != nil {
		o.Rollback()
		return err
	}
	_, err = o.QueryTable(NewTeamMember()).Filter("member_id", oldId).Delete()

	if err != nil {
		o.Rollback()
		return err
	}

	//_,err = o.Raw("UPDATE md_relationship SET member_id = ? WHERE member_id = ?",newId,oldId).Exec()
	//if err != nil {
	//
	//	if err != nil {
	//		o.Rollback()
	//		return err
	//	}
	//}
	var relationshipList []*Relationship

	_, err = o.QueryTable(NewRelationship()).Filter("member_id", oldId).Limit(math.MaxInt32).All(&relationshipList)

	if err == nil {
		for _, relationship := range relationshipList {
			//如果存在创始人，则删除
			if relationship.RoleId == 0 {
				rel := NewRelationship()

				err = o.QueryTable(relationship).Filter("book_id", relationship.BookId).Filter("member_id", newId).One(rel)
				if err == nil {
					if _, err := o.Delete(relationship); err != nil {
						logs.Error(err)
					}
					relationship.RelationshipId = rel.RelationshipId
				}
				relationship.MemberId = newId
				relationship.RoleId = 0
				if _, err := o.Update(relationship); err != nil {
					logs.Error(err)
				}
			} else {
				if _, err := o.Delete(relationship); err != nil {
					logs.Error(err)
				}
			}
		}
	}

	if err = o.Commit(); err != nil {
		o.Rollback()
		return err
	}
	return nil
}
