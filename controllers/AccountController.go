package controllers

import (
	"context"
	secureRand "crypto/rand"
	"errors"
	"github.com/mindoc-org/mindoc/cache"
	"github.com/mindoc-org/mindoc/utils/auth2"
	"github.com/mindoc-org/mindoc/utils/auth2/dingtalk"
	"github.com/mindoc-org/mindoc/utils/auth2/wecom"
	"html/template"
	"math/rand"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/beego/beego/v2/client/orm"
	"github.com/beego/beego/v2/core/logs"
	"github.com/beego/beego/v2/server/web"
	"github.com/beego/i18n"
	"github.com/lifei6671/gocaptcha"
	"github.com/mindoc-org/mindoc/conf"
	"github.com/mindoc-org/mindoc/mail"
	"github.com/mindoc-org/mindoc/models"
	"github.com/mindoc-org/mindoc/utils"
)

const (
	AccessTokenCacheKey = "access-token-cache-key"
)

var src = rand.New(rand.NewSource(time.Now().UnixNano()))

// AccountController 用户登录与注册
type AccountController struct {
	BaseController
}

// LoginURL receives the internal request URI after proxy prefix stripping.
func LoginURL(request *http.Request) string {
	base, err := url.Parse(web.AppConfig.DefaultString("baseurl", ""))
	prefix := ""
	if err == nil {
		prefix = strings.TrimRight(base.EscapedPath(), "/")
	}
	return conf.URLForNotHost("AccountController.Login") + "?url=" + url.QueryEscape(prefix+request.URL.RequestURI())
}

// Never derive the recipient's reset destination from a request header.
func resetSiteURL() string {
	raw := web.AppConfig.DefaultString("baseurl", "")
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return ""
	}
	return strings.TrimRight(u.String(), "/")
}

// 登录返回地址只输出以单个斜杠开始的站内路径。绝对地址须与当前站点同源。
func localReturnURL(raw, host string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Opaque != "" {
		return ""
	}
	if u.Host != "" || u.Scheme != "" {
		if (u.Scheme != "http" && u.Scheme != "https") || !strings.EqualFold(host, u.Host) {
			return ""
		}
	}
	if !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") || strings.ContainsAny(u.Path, "\\\r\n\t") {
		return ""
	}
	target := u.RequestURI()
	if u.Fragment != "" {
		target += "#" + u.EscapedFragment()
	}
	// 校验实际返回的编码路径，防止编码过的首斜杠变成相对地址。
	if !strings.HasPrefix(target, "/") || strings.HasPrefix(target, "//") || strings.HasPrefix(target, "/\\") {
		return ""
	}
	return target
}

func (c *AccountController) referer() string {
	if target := localReturnURL(c.GetString("url"), c.Ctx.Request.Host); target != "" {
		return target
	}
	return conf.URLForNotHost("HomeController.Index")
}

func (c *AccountController) IsInWorkWeixin() bool {
	ua := c.Ctx.Input.UserAgent()
	var wechatRule = regexp.MustCompile(`\bMicroMessenger\/\d+(\.\d+)*\b`)
	var wxworkRule = regexp.MustCompile(`\bwxwork\/\d+(\.\d+)*\b`)
	return wechatRule.MatchString(ua) && wxworkRule.MatchString(ua)
}

func (c *AccountController) Prepare() {
	c.BaseController.Prepare()
	c.EnableXSRF = web.AppConfig.DefaultBool("enablexsrf", true)

	c.Data["xsrfdata"] = template.HTML(c.XSRFFormHTML())
	c.Data["CanLoginWorkWeixin"] = len(web.AppConfig.DefaultString("workweixin_corpid", "")) > 0
	c.Data["CanLoginDingTalk"] = len(web.AppConfig.DefaultString("dingtalk_app_key", "")) > 0

	if !c.EnableXSRF {
		return
	}
	if c.Ctx.Input.IsPost() {
		token := c.Ctx.Input.Query("_xsrf")
		if token == "" {
			token = c.Ctx.Request.Header.Get("X-Xsrftoken")
		}
		if token == "" {
			token = c.Ctx.Request.Header.Get("X-Csrftoken")
		}
		if token == "" {
			if c.IsAjax() {
				c.JsonResult(403, i18n.Tr(c.Lang, "message.illegal_request"))
			} else {
				c.ShowErrorPage(403, i18n.Tr(c.Lang, "message.illegal_request"))
			}
		}
		xsrfToken := c.XSRFToken()
		if xsrfToken != token {
			if c.IsAjax() {
				c.JsonResult(403, i18n.Tr(c.Lang, "message.illegal_request"))
			} else {
				c.ShowErrorPage(403, i18n.Tr(c.Lang, "message.illegal_request"))
			}
		}
	}
}

// Login 用户登录
func (c *AccountController) Login() {
	c.TplName = "account/login.tpl"

	if c.isUserLoggedIn() {
		c.Redirect(c.referer(), 302)
		return
	}

	if c.Ctx.Input.IsPost() {
		account := c.GetString("account")
		password := c.GetString("password")
		captcha := c.GetString("code")
		isRemember := c.GetString("is_remember")

		// 如果开启了验证码
		if v, ok := c.Option["ENABLED_CAPTCHA"]; ok && strings.EqualFold(v, "true") {
			v, ok := c.GetSession(conf.CaptchaSessionName).(string)
			if !ok || !strings.EqualFold(v, captcha) {
				c.JsonResult(6001, i18n.Tr(c.Lang, "message.captcha_wrong"))
			}
		}

		if account == "" || password == "" {
			c.JsonResult(6002, i18n.Tr(c.Lang, "message.account_or_password_empty"))
		}

		member, err := models.NewMember().Login(account, password)
		if err == nil {
			member.LastLoginTime = time.Now()
			_ = member.Update("last_login_time")

			c.SetMember(*member)

			if strings.EqualFold(isRemember, "yes") {
				if err := c.rememberMember(member, 30*24*time.Hour); err != nil {
					logs.Error("写入登录凭据失败: %v", err)
				}
			}

			c.JsonResult(0, "ok", c.referer())
		} else {
			logs.Error("用户登录 ->", err)
			c.JsonResult(500, i18n.Tr(c.Lang, "message.wrong_account_password"), nil)
		}
		return
	}

	referer := c.referer()
	c.Data["url"] = referer

	auth2Redirect := "AccountController.Auth2Redirect"
	if can, _ := c.Data["CanLoginWorkWeixin"].(bool); can {
		c.Data["workweixin_login_url"] = conf.URLFor(auth2Redirect, ":app", wecom.AppName, "url", url.QueryEscape(referer))
	}

	if can, _ := c.Data["CanLoginDingTalk"].(bool); can {
		c.Data["dingtalk_login_url"] = conf.URLFor(auth2Redirect, ":app", dingtalk.AppName, "url", url.QueryEscape(referer))

	}
	return
}

/*
Auth2.0 第三方对接思路:
1. Auth2Redirect: 点击相应第三方接口，路由重定向至第三方提供的Auth2.0地址
2. Auth2Callback: 第三方回调处理，接收回调的授权码，并获取用户信息
	已绑定: 则读取用户信息，直接登录
	未绑定: 则弹窗提示（需要敏感信息）
		a) Auth2BindAccount: 绑定已有账户（用户名+密码）
		b) Auth2AutoAccount: 自动创建账户，以第三方用户ID作为用户名，不设置本地密码。
							 用该方式创建的账户，无法使用账号密码登录，需要修改一次密码后才可以进行账号密码登录。
*/

func (c *AccountController) configuredAuth2Client() (auth2.Client, error) {
	app := c.Ctx.Input.Param(":app")
	var client auth2.Client

	switch app {
	case wecom.AppName:
		if can, _ := c.Data["CanLoginWorkWeixin"].(bool); !can {
			return nil, errors.New("auth2.client.wecom.disabled")
		}
		corpId, _ := web.AppConfig.String("workweixin_corpid")
		agentId, _ := web.AppConfig.String("workweixin_agentid")
		secret, _ := web.AppConfig.String("workweixin_secret")
		client = wecom.NewClient(corpId, agentId, secret)

	case dingtalk.AppName:
		if can, _ := c.Data["CanLoginDingTalk"].(bool); !can {
			return nil, errors.New("auth2.client.dingtalk.disabled")
		}

		appKey, _ := web.AppConfig.String("dingtalk_app_key")
		appSecret, _ := web.AppConfig.String("dingtalk_app_secret")
		client = dingtalk.NewClient(appSecret, appKey)

	default:
		return nil, errors.New("auth2.client.notsupported")
	}

	return client, nil
}

func (c *AccountController) getAuth2Client() (auth2.Client, error) {
	client, err := c.configuredAuth2Client()
	if err != nil {
		return nil, err
	}
	tokenKey := AccessTokenCacheKey + "-" + c.Ctx.Input.Param(":app")
	var tokenCache auth2.AccessTokenCache
	err = cache.Get(tokenKey, &tokenCache)
	if err != nil {
		logs.Info("AccessToken从缓存读取失败")
		token, err := client.GetAccessToken(context.Background())
		if err != nil {
			return client, nil
		}
		tokenCache = auth2.NewAccessToken(token)
		cache.Put(tokenKey, tokenCache, tokenCache.GetExpireIn())
	}

	// 处理过期Token
	if tokenCache.IsExpired() {
		token, err := client.GetAccessToken(context.Background())
		if err != nil {
			return client, nil
		}
		tokenCache = auth2.NewAccessToken(token)
		cache.Put(tokenKey, tokenCache, tokenCache.GetExpireIn())
	}

	client.SetAccessToken(tokenCache)
	return client, nil
}

func (c *AccountController) parseAuth2CallbackParam() (code, state string) {
	switch c.Ctx.Input.Param(":app") {
	case wecom.AppName:
		code = c.GetString("code")
		state = c.GetString("state")
	case dingtalk.AppName:
		code = c.GetString("authCode")
		state = c.GetString("state")
	}

	return
}

func (c *AccountController) getAuth2Account() (models.Auth2Account, error) {
	switch c.Ctx.Input.Param(":app") {
	case wecom.AppName:
		return models.NewWorkWeixinAccount(), nil

	case dingtalk.AppName:
		return models.NewDingTalkAccount(), nil
	}

	return nil, errors.New("auth2.account.notsupported")
}

// Auth2Redirect 第三方auth2.0登录: 钉钉、企业微信
func (c *AccountController) Auth2Redirect() {
	client, err := c.configuredAuth2Client()
	if err != nil {
		c.DelSession(conf.LoginSessionName)
		c.SetMember(models.Member{})
		c.SetSecureCookie(conf.GetAppKey(), "login", "", -3600)
		c.StopRun()
		return
	}

	app := c.Ctx.Input.Param(":app")
	var isAppBrowser bool
	switch app {
	case wecom.AppName:
		isAppBrowser = c.IsInWorkWeixin()
	}

	state, err := models.NewAuth2Flow(app, c.auth2SessionID(), nil)
	if err != nil {
		c.Abort("500")
		return
	}
	callback := c.BaseUrl() + web.URLFor("AccountController.Auth2Callback", ":app", app, "url", url.QueryEscape(c.referer()))
	c.Redirect(client.BuildURL(callback, state, isAppBrowser), http.StatusFound)
}

// Auth2Callback 第三方auth2.0回调
func (c *AccountController) Auth2Callback() {
	app := c.Ctx.Input.Param(":app")
	code, state := c.parseAuth2CallbackParam()
	if code == "" || state == "" || models.ConsumeAuth2State(app, c.auth2SessionID(), state) != nil {
		c.Abort("403")
		return
	}
	if c.isUserLoggedIn() {
		c.Redirect(c.referer(), 302)
		return
	}
	client, err := c.getAuth2Client()
	if err != nil {
		c.Abort("403")
		return
	}
	c.TplName = "account/auth2_callback.tpl"
	c.Data["bind_existed"] = false
	c.Data["error_msg"] = ""
	c.Data["app"] = app
	c.Data["returnURL"] = c.referer()
	userInfo, err := client.GetUserInfo(c.Ctx.Request.Context(), code)
	if err != nil || userInfo.UserId == "" {
		c.Data["error_msg"] = "获取第三方账号信息失败"
		return
	}
	account, err := c.getAuth2Account()
	if err != nil {
		c.Abort("403")
		return
	}
	member, err := account.ExistedMember(userInfo.UserId)
	if err == orm.ErrNoRows {
		if userInfo.Mobile == "" {
			c.Data["error_msg"] = "请在应用内登录并授权获取手机号"
			return
		}
		flow, err := models.NewAuth2Flow(app, c.auth2SessionID(), &userInfo)
		if err != nil {
			c.Data["error_msg"] = "无法保存登录信息"
			return
		}
		c.Data["flow"] = flow
		return
	}
	if err != nil {
		c.Data["error_msg"] = "该账号无法登录，请联系管理员"
		return
	}

	member.LastLoginTime = time.Now()
	_ = member.Update("last_login_time")

	c.SetMember(*member)
	if err := c.rememberMember(member, 150*24*time.Hour); err != nil {
		logs.Error("写入登录凭据失败: %v", err)
	}
	c.Redirect(c.referer(), 302)
}

func (c *AccountController) auth2SessionID() string {
	if store := c.StartSession(); store != nil {
		return store.SessionID(c.Ctx.Request.Context())
	}
	return ""
}

func (c *AccountController) pendingBinding() (*models.Auth2Flow, auth2.UserInfo, error) {
	if _, err := c.configuredAuth2Client(); err != nil {
		return nil, auth2.UserInfo{}, err
	}
	return models.PendingAuth2Binding(c.Ctx.Input.Param(":app"), c.auth2SessionID(), c.Ctx.Request.PostFormValue("flow"))
}

// Auth2BindAccount 第三方auth2.0绑定已有账号
func (c *AccountController) Auth2BindAccount() {
	flow, userInfo, err := c.pendingBinding()
	if err != nil {
		c.JsonResult(400, "请求错误, 请从首页重新登录")
		return
	}

	account := c.GetString("account")
	password := c.GetString("password")
	if account == "" || password == "" {
		c.JsonResult(400, "账号或密码不能为空")
		return
	}

	member, err := models.NewMember().Login(account, password)
	if err != nil {
		logs.Error("用户登录 ->", err)
		c.JsonResult(500, "账号或密码错误", nil)
		return
	}

	bindAccount, err := c.getAuth2Account()
	if err != nil {
		logs.Error("获取Auth2用户失败 ->", err)
		c.JsonResult(500, "不支持的第三方用户", nil)
		return
	}

	member.CreateAt = 0
	ormer := orm.NewOrm()
	o, err := ormer.Begin()
	if err != nil {
		logs.Error("开启事务时出错 -> ", err)
		c.JsonResult(500, "开启事务时出错: ", err.Error())
		return
	}
	if err := flow.ConsumeForMember(o, member); err != nil {
		o.Rollback()
		c.JsonResult(400, "请求错误, 请从首页重新登录")
		return
	}
	if err := bindAccount.AddBind(o, userInfo, member); err != nil {
		logs.Error(err)
		o.Rollback()
		c.JsonResult(500, "绑定失败，请确认账号未绑定其他用户")
		return
	}

	// 绑定成功之后修改用户信息
	member.LastLoginTime = time.Now()
	//member.RealName = user_info.Name
	//member.Avatar = user_info.Avatar
	if len(member.Avatar) < 1 {
		member.Avatar = conf.GetDefaultAvatar()
	}
	//member.Email = user_info.Email
	//member.Phone = user_info.Mobile
	if _, err := o.Update(member, "last_login_time", "real_name", "avatar", "email", "phone"); err != nil {
		o.Rollback()
		logs.Error("保存用户信息失败=>", err)
		c.JsonResult(500, "绑定失败，现有账户信息更新失败: "+err.Error())
		return

	}

	if err := o.Commit(); err != nil {
		logs.Error("开启事务时出错 -> ", err)
		c.JsonResult(500, "开启事务时出错: ", err.Error())
		return
	}

	c.SetMember(*member)

	if err := c.rememberMember(member, 150*24*time.Hour); err != nil {
		c.JsonResult(500, "绑定成功, 但自动登录失败, 请返回首页重新登录", nil)
		return
	}
	c.JsonResult(0, "绑定成功", nil)
}

// Auth2AutoAccount auth2.0自动创建账号
func (c *AccountController) Auth2AutoAccount() {
	flow, userInfo, err := c.pendingBinding()
	if err != nil {
		c.JsonResult(400, "请求错误, 请从首页重新登录")
		return
	}

	member := models.NewMember()

	if _, err := member.FindByAccount(userInfo.UserId); err == nil && member.MemberId > 0 {
		c.JsonResult(400, "账号已存在")
		return
	}

	ormer := orm.NewOrm()
	o, err := ormer.Begin()
	if err != nil {
		logs.Error("开启事务时出错 -> ", err)
		c.JsonResult(500, "开启事务时出错: ", err.Error())
		return
	}

	defer o.RollbackUnlessCommit()
	member.Account = userInfo.UserId
	member.RealName = userInfo.Name
	// No shared default password. Local access requires a verified reset.
	member.AuthMethod = conf.AuthMethodLocal
	member.Role = conf.MemberGeneralRole
	member.Avatar = userInfo.Avatar
	if len(member.Avatar) < 1 {
		member.Avatar = conf.GetDefaultAvatar()
	}
	member.CreateAt = 0
	member.Email = userInfo.Mail
	member.Phone = userInfo.Mobile
	member.Status = 0
	if _, err = o.Insert(member); err != nil {
		o.Rollback()
		c.JsonResult(500, "注册失败，请检查账号是否已绑定")
		return
	}

	if err := flow.Consume(o); err != nil {
		o.Rollback()
		c.JsonResult(400, "请求错误, 请从首页重新登录")
		return
	}
	account, err := c.getAuth2Account()
	if err != nil {
		logs.Error("获取Auth2用户失败 ->", err)
		c.JsonResult(500, "不支持的第三方用户", nil)
		return
	}

	member.CreateAt = 0
	if err := account.AddBind(o, userInfo, member); err != nil {
		logs.Error(err)
		o.Rollback()
		c.JsonResult(500, "注册失败，请检查账号是否已绑定")
		return
	}

	if err := o.Commit(); err != nil {
		logs.Error("提交事务时出错 -> ", err)
		c.JsonResult(500, "提交事务时出错: ", err.Error())
		return
	}

	member.LastLoginTime = time.Now()
	_ = member.Update("last_login_time")

	c.SetMember(*member)

	if err := c.rememberMember(member, 150*24*time.Hour); err != nil {
		c.JsonResult(500, "绑定成功, 但自动登录失败, 请返回首页重新登录", nil)
		return
	}
	c.JsonResult(0, "绑定成功", nil)
}

// 钉钉登录
//func (c *AccountController) DingTalkLogin() {
//	code := c.GetString("dingtalk_code")
//	if code == "" {
//		c.JsonResult(500, i18n.Tr(c.Lang, "message.failed_obtain_user_info"), nil)
//	}
//
//	appKey, _ := web.AppConfig.String("dingtalk_app_key")
//	appSecret, _ := web.AppConfig.String("dingtalk_app_secret")
//	tmpReader, _ := web.AppConfig.String("dingtalk_tmp_reader")
//
//	if appKey == "" || appSecret == "" || tmpReader == "" {
//		c.JsonResult(500, i18n.Tr(c.Lang, "message.dingtalk_auto_login_not_enable"), nil)
//		c.StopRun()
//	}
//
//	dingtalkAgent := dingtalk.NewDingTalkAgent(appSecret, appKey)
//	err := dingtalkAgent.GetAccesstoken()
//	if err != nil {
//		logs.Warn("获取钉钉临时Token失败 ->", err)
//		c.JsonResult(500, i18n.Tr(c.Lang, "message.failed_auto_login"), nil)
//		c.StopRun()
//	}
//
//	userid, err := dingtalkAgent.GetUserIDByCode(code)
//	if err != nil {
//		logs.Warn("获取钉钉用户ID失败 ->", err)
//		c.JsonResult(500, i18n.Tr(c.Lang, "message.failed_auto_login"), nil)
//		c.StopRun()
//	}
//
//	username, avatar, err := dingtalkAgent.GetUserNameAndAvatarByUserID(userid)
//	if err != nil {
//		logs.Warn("获取钉钉用户信息失败 ->", err)
//		c.JsonResult(500, i18n.Tr(c.Lang, "message.failed_auto_login"), nil)
//		c.StopRun()
//	}
//
//	member, err := models.NewMember().TmpLogin(tmpReader)
//	if err == nil {
//		member.LastLoginTime = time.Now()
//		_ = member.Update("last_login_time")
//		member.Account = username
//		if avatar != "" {
//			member.Avatar = avatar
//		}
//
//		c.SetMember(*member)
//	}
//	c.JsonResult(0, "ok", username)
//}

// WorkWeixinLogin 用户企业微信登录
//func (c *AccountController) WorkWeixinLogin() {
//	logs.Info("UserAgent: ", c.Ctx.Input.UserAgent()) // debug
//
//	if member, ok := c.GetSession(conf.LoginSessionName).(models.Member); ok && member.MemberId > 0 {
//		u := c.GetString("url")
//		if u == "" {
//			u = c.Ctx.Request.Header.Get("Referer")
//			if u == "" {
//				u = conf.URLFor("HomeController.Index")
//			}
//		}
//		// session自动登录时刷新session内容
//		member, err := models.NewMember().Find(member.MemberId)
//		if err != nil {
//			c.DelSession(conf.LoginSessionName)
//			c.SetMember(models.Member{})
//			c.SetSecureCookie(conf.GetAppKey(), "login", "", -3600)
//		} else {
//			c.SetMember(*member)
//		}
//		c.Redirect(u, 302)
//	}
//	var remember CookieRemember
//	// 如果 Cookie 中存在登录信息
//	if cookie, ok := c.GetSecureCookie(conf.GetAppKey(), "login"); ok {
//		if err := utils.Decode(cookie, &remember); err == nil {
//			if member, err := models.NewMember().Find(remember.MemberId); err == nil {
//				c.SetMember(*member)
//				c.LoggedIn(false)
//				c.StopRun()
//			}
//		}
//	}
//
//	if c.Ctx.Input.IsPost() {
//		// account := c.GetString("account")
//		// password := c.GetString("password")
//		// captcha := c.GetString("code")
//		// isRemember := c.GetString("is_remember")
//		c.JsonResult(400, "request method not allowed", nil)
//	} else {
//		var callback_u string
//		u := c.GetString("url")
//		if u == "" {
//			u = c.referer()
//		}
//		if u != "" {
//			var schemaRule = regexp.MustCompile(`^https?\:\/\/`)
//			if !schemaRule.MatchString(u) {
//				u = strings.TrimRight(conf.BaseUrl, "/") + strings.TrimLeft(u, "/")
//			}
//		}
//		if u == "" {
//			callback_u = conf.URLFor("AccountController.WorkWeixinLoginCallback")
//		} else {
//			callback_u = conf.URLFor("AccountController.WorkWeixinLoginCallback", "url", url.PathEscape(u))
//		}
//		logs.Info("callback_u: ", callback_u) // debug
//
//		state := "mindoc"
//		workweixinConf := conf.GetWorkWeixinConfig()
//		appid := workweixinConf.CorpId
//		agentid := workweixinConf.AgentId
//		var redirect_uri string
//
//		isInWorkWeixin := c.IsInWorkWeixin()
//		c.Data["IsInWorkWeixin"] = isInWorkWeixin
//		if isInWorkWeixin {
//			// 企业微信内-网页授权登录
//			urlFmt := "%s?appid=%s&agentid=%s&redirect_uri=%s&response_type=code&scope=snsapi_privateinfo&state=%s#wechat_redirect"
//			redirect_uri = fmt.Sprintf(urlFmt, WorkWeixin_AuthorizeUrlBase, appid, agentid, url.PathEscape(callback_u), state)
//		} else {
//			// 浏览器内-扫码授权登录
//			urlFmt := "%s?login_type=CorpApp&appid=%s&agentid=%s&redirect_uri=%s&state=%s"
//			redirect_uri = fmt.Sprintf(urlFmt, WorkWeixin_QRConnectUrlBase, appid, agentid, url.PathEscape(callback_u), state)
//		}
//		logs.Info("redirect_uri: ", redirect_uri) // debug
//		c.Redirect(redirect_uri, 302)
//	}
//}

/*
思路:
1. 浏览器打开
        用户名+密码 登录 与企业微信没有交集
        手机企业微信登录->扫码页面->扫码后获取用户信息, 判断是否绑定了企业微信
            已绑定，则读取用户信息，直接登录
            未绑定，则弹窗提示[未绑定企业微信，请先在企业微信中打开，完成绑定]
2. 企业微信打开->自动登录->判断是否绑定了企业微信
        已绑定，则读取用户信息，直接登录
        未绑定，则弹窗提示
            是否已有账户(用户名+密码方式)
                有: 弹窗输入[用户名+密码+验证码]校验
                无: 直接以企业UserId作为用户名(小写)，创建随机密码
*/

// WorkWeixinLoginCallback 用户企业微信登录-回调
//func (c *AccountController) WorkWeixinLoginCallback() {
//	c.TplName = "account/auth2_callback.tpl"
//
//	if member, ok := c.GetSession(conf.LoginSessionName).(models.Member); ok && member.MemberId > 0 {
//		u := c.GetString("url")
//		if u == "" {
//			u = c.Ctx.Request.Header.Get("Referer")
//		}
//		if u == "" {
//			u = conf.URLFor("HomeController.Index")
//		}
//		member, err := models.NewMember().Find(member.MemberId)
//		if err != nil {
//			c.DelSession(conf.LoginSessionName)
//			c.SetMember(models.Member{})
//			c.SetSecureCookie(conf.GetAppKey(), "login", "", -3600)
//		} else {
//			c.SetMember(*member)
//		}
//		c.Redirect(u, 302)
//	}
//
//	var remember CookieRemember
//	// 如果 Cookie 中存在登录信息
//	if cookie, ok := c.GetSecureCookie(conf.GetAppKey(), "login"); ok {
//		if err := utils.Decode(cookie, &remember); err == nil {
//			if member, err := models.NewMember().Find(remember.MemberId); err == nil {
//				c.SetMember(*member)
//				c.LoggedIn(false)
//				c.StopRun()
//			}
//		}
//	}
//
//	// 请求参数获取
//	req_code := c.GetString("code")
//	logs.Warning("req_code: ", req_code)
//	req_state := c.GetString("state")
//	logs.Warning("req_state: ", req_state)
//	var user_info_json string
//	var error_msg string
//	var bind_existed string
//	if len(req_code) > 0 && req_state == "mindoc" {
//		// 获取当前应用的access_token
//		access_token, ok := workweixin.GetAccessToken()
//		if ok {
//			logs.Warning("access_token: ", access_token)
//			// 获取当前请求的userid
//			user_id, ticket, ok := workweixin.RequestUserId(access_token, req_code)
//			if ok {
//				logs.Warning("user_id: ", user_id)
//				// 查询系统现有数据，是否绑定了当前请求用户的企业微信
//				member, err := models.NewWorkWeixinAccount().ExistedMember(user_id)
//				if err == nil {
//					member.LastLoginTime = time.Now()
//					_ = member.Update("last_login_time")
//
//					c.SetMember(*member)
//
//					var remember CookieRemember
//					remember.MemberId = member.MemberId
//					remember.Account = member.Account
//					remember.Time = time.Now()
//					v, err := utils.Encode(remember)
//					if err == nil {
//						c.SetSecureCookie(conf.GetAppKey(), "login", v, time.Now().Add(time.Hour*24*30*5).Unix())
//					}
//					bind_existed = "true"
//					error_msg = ""
//					u := c.GetString("url")
//					if u == "" {
//						u = conf.URLFor("HomeController.Index")
//					}
//					c.Redirect(u, 302)
//				} else if err == orm.ErrNoRows {
//					bind_existed = "false"
//					if ticket == "" {
//						error_msg = "请到企业微信中登录，并授权获取敏感信息。"
//					} else {
//						user_info, err := workweixin.RequestUserPrivateInfo(access_token, user_id, ticket)
//						if err != nil {
//							error_msg = "获取敏感信息错误: " + err.Error()
//						} else {
//							json_info, _ := json.Marshal(user_info)
//							user_info_json = string(json_info)
//							error_msg = ""
//							c.SetSession(SessionUserInfoKey, user_info)
//						}
//					}
//				} else {
//					logs.Error("Error: ", err)
//					error_msg = "登录错误: " + err.Error()
//				}
//			} else {
//				error_msg = "获取用户Id失败: " + user_id
//			}
//		} else {
//			error_msg = "应用凭据获取失败: " + access_token
//		}
//	} else {
//		error_msg = "参数错误"
//	}
//	if user_info_json == "" {
//		user_info_json = "{}"
//	}
//	if bind_existed == "" {
//		bind_existed = "null"
//	}
//	// refer & doc:
//	// - https://golang.org/pkg/html/template/#HTML
//	// - https://stackoverflow.com/questions/24411880/go-html-templates-can-i-stop-the-templates-package-inserting-quotes-around-stri
//	// - https://stackoverflow.com/questions/38035176/insert-javascript-snippet-inside-template-with-beego-golang
//	c.Data["bind_existed"] = template.JS(bind_existed)
//	logs.Debug("bind_existed: ", bind_existed)
//	c.Data["error_msg"] = template.JS(error_msg)
//	c.Data["user_info_json"] = template.JS(user_info_json)
//	/*
//		// 调试: 显示源码
//		result, err := c.RenderString()
//		if err != nil {
//			logs.Error(err)
//		} else {
//			logs.Warning(result)
//		}
//	*/
//}

// WorkWeixinLoginBind 用户企业微信登录-绑定
//func (c *AccountController) WorkWeixinLoginBind() {
//	if user_info, ok := c.GetSession(SessionUserInfoKey).(workweixin.WorkWeixinUserPrivateInfo); ok && len(user_info.UserId) > 0 {
//		req_account := c.GetString("account")
//		req_password := c.GetString("password")
//		if req_account == "" || req_password == "" {
//			c.JsonResult(400, "账号或密码不能为空")
//		} else {
//			member, err := models.NewMember().Login(req_account, req_password)
//			if err == nil {
//				account := models.NewWorkWeixinAccount()
//				account.MemberId = member.MemberId
//				account.WorkWeixin_UserId = user_info.UserId
//				member.CreateAt = 0
//				ormer := orm.NewOrm()
//				o, err := ormer.Begin()
//				if err != nil {
//					logs.Error("开启事务时出错 -> ", err)
//					c.JsonResult(500, "开启事务时出错: ", err.Error())
//				}
//				if err := account.AddBind(ormer); err != nil {
//					o.Rollback()
//					c.JsonResult(500, "绑定失败，数据库错误: "+err.Error())
//				} else {
//					// 绑定成功之后修改用户信息
//					member.LastLoginTime = time.Now()
//					//member.RealName = user_info.Name
//					//member.Avatar = user_info.Avatar
//					if len(member.Avatar) < 1 {
//						member.Avatar = conf.GetDefaultAvatar()
//					}
//					//member.Email = user_info.Email
//					//member.Phone = user_info.Mobile
//					if _, err := ormer.Update(member, "last_login_time", "real_name", "avatar", "email", "phone"); err != nil {
//						o.Rollback()
//						logs.Error("保存用户信息失败=>", err)
//						c.JsonResult(500, "绑定失败，现有账户信息更新失败: "+err.Error())
//					} else {
//						if err := o.Commit(); err != nil {
//							logs.Error("开启事务时出错 -> ", err)
//							c.JsonResult(500, "开启事务时出错: ", err.Error())
//						} else {
//							c.DelSession(SessionUserInfoKey)
//							c.SetMember(*member)
//
//							var remember CookieRemember
//							remember.MemberId = member.MemberId
//							remember.Account = member.Account
//							remember.Time = time.Now()
//							v, err := utils.Encode(remember)
//							if err == nil {
//								c.SetSecureCookie(conf.GetAppKey(), "login", v, time.Now().Add(time.Hour*24*30*5).Unix())
//								c.JsonResult(0, "绑定成功", nil)
//							} else {
//								c.JsonResult(500, "绑定成功, 但自动登录失败, 请返回首页重新登录", nil)
//							}
//						}
//					}
//
//				}
//
//			} else {
//				logs.Error("用户登录 ->", err)
//				c.JsonResult(500, "账号或密码错误", nil)
//			}
//			c.JsonResult(500, "TODO: 绑定以后账号功能开发中")
//		}
//	} else {
//		if ok {
//			c.DelSession(SessionUserInfoKey)
//		}
//		c.JsonResult(400, "请求错误, 请从首页重新登录")
//	}
//
//}

// WorkWeixinLoginIgnore 用户企业微信登录-忽略
//func (c *AccountController) WorkWeixinLoginIgnore() {
//	if user_info, ok := c.GetSession(SessionUserInfoKey).(workweixin.WorkWeixinUserPrivateInfo); ok && len(user_info.UserId) > 0 {
//		c.DelSession(SessionUserInfoKey)
//		member := models.NewMember()
//
//		if _, err := member.FindByAccount(user_info.UserId); err == nil && member.MemberId > 0 {
//			c.JsonResult(400, "账号已存在")
//		}
//
//		ormer := orm.NewOrm()
//		o, err := ormer.Begin()
//		if err != nil {
//			logs.Error("开启事务时出错 -> ", err)
//			c.JsonResult(500, "开启事务时出错: ", err.Error())
//		}
//
//		member.Account = user_info.UserId
//		member.RealName = user_info.Name
//		var rnd = rand.New(src)
//		// fmt.Sprintf("%x", rnd.Uint64())
//		// strconv.FormatUint(rnd.Uint64(), 16)
//		member.Password = user_info.UserId + strconv.FormatUint(rnd.Uint64(), 16)
//		member.Password = "123456" // 强制设置默认密码，需修改一次密码后，才可以进行账号密码登录
//		hash, err := utils.PasswordHash(member.Password)
//		if err != nil {
//			logs.Error("加密用户密码失败 =>", err)
//			c.JsonResult(500, "加密用户密码失败"+err.Error())
//		} else {
//			logs.Error("member.Password: ", member.Password)
//			logs.Error("hash: ", hash)
//			member.Password = hash
//		}
//		member.Role = conf.MemberGeneralRole
//		member.Avatar = user_info.Avatar
//		if len(member.Avatar) < 1 {
//			member.Avatar = conf.GetDefaultAvatar()
//		}
//		member.CreateAt = 0
//		member.Email = user_info.BizMail
//		member.Phone = user_info.Mobile
//		member.Status = 0
//		if _, err = ormer.Insert(member); err != nil {
//			o.Rollback()
//			c.JsonResult(500, "注册失败，数据库错误: "+err.Error())
//		} else {
//			account := models.NewWorkWeixinAccount()
//			account.MemberId = member.MemberId
//			account.WorkWeixin_UserId = user_info.UserId
//			member.CreateAt = 0
//			if err := account.AddBind(ormer); err != nil {
//				o.Rollback()
//				c.JsonResult(500, "注册失败，数据库错误: "+err.Error())
//			} else {
//				if err := o.Commit(); err != nil {
//					logs.Error("提交事务时出错 -> ", err)
//					c.JsonResult(500, "提交事务时出错: ", err.Error())
//				} else {
//					member.LastLoginTime = time.Now()
//					_ = member.Update("last_login_time")
//
//					c.SetMember(*member)
//
//					var remember CookieRemember
//					remember.MemberId = member.MemberId
//					remember.Account = member.Account
//					remember.Time = time.Now()
//					v, err := utils.Encode(remember)
//					if err == nil {
//						c.SetSecureCookie(conf.GetAppKey(), "login", v, time.Now().Add(time.Hour*24*30*5).Unix())
//						c.JsonResult(0, "绑定成功", nil)
//					} else {
//						c.JsonResult(500, "绑定成功, 但自动登录失败, 请返回首页重新登录", nil)
//					}
//				}
//			}
//		}
//	} else {
//		if ok {
//			c.DelSession(SessionUserInfoKey)
//		}
//		c.JsonResult(400, "请求错误, 请从首页重新登录")
//	}
//}

// QR二维码登录
//func (c *AccountController) QRLogin() {
//	appName := c.Ctx.Input.Param(":app")
//
//	switch appName {
//	// 钉钉扫码登录
//	case "dingtalk":
//		code := c.GetString("code")
//		state := c.GetString("state")
//		if state != "1" || code == "" {
//			c.Redirect(conf.URLFor("AccountController.Login"), 302)
//			c.StopRun()
//		}
//		appKey, _ := web.AppConfig.String("dingtalk_qr_key")
//		appSecret, _ := web.AppConfig.String("dingtalk_qr_secret")
//
//		qrDingtalk := dingtalk.NewDingtalkQRLogin(appSecret, appKey)
//		unionID, err := qrDingtalk.GetUnionIDByCode(code)
//		if err != nil {
//			logs.Warn("获取钉钉临时UnionID失败 ->", err)
//			c.Redirect(conf.URLFor("AccountController.Login"), 302)
//			c.StopRun()
//		}
//
//		appKey, _ = web.AppConfig.String("dingtalk_app_key")
//		appSecret, _ = web.AppConfig.String("dingtalk_app_secret")
//		tmpReader, _ := web.AppConfig.String("dingtalk_tmp_reader")
//
//		dingtalkAgent := dingtalk.NewDingTalkAgent(appSecret, appKey)
//		err = dingtalkAgent.GetAccesstoken()
//		if err != nil {
//			logs.Warn("获取钉钉临时Token失败 ->", err)
//			c.Redirect(conf.URLFor("AccountController.Login"), 302)
//			c.StopRun()
//		}
//
//		userid, err := dingtalkAgent.GetUserIDByUnionID(unionID)
//		if err != nil {
//			logs.Warn("获取钉钉用户ID失败 ->", err)
//			c.Redirect(conf.URLFor("AccountController.Login"), 302)
//			c.StopRun()
//		}
//
//		username, avatar, err := dingtalkAgent.GetUserNameAndAvatarByUserID(userid)
//		if err != nil {
//			logs.Warn("获取钉钉用户信息失败 ->", err)
//			c.Redirect(conf.URLFor("AccountController.Login"), 302)
//			c.StopRun()
//		}
//
//		member, err := models.NewMember().TmpLogin(tmpReader)
//		if err == nil {
//			member.LastLoginTime = time.Now()
//			_ = member.Update("last_login_time")
//			member.Account = username
//			if avatar != "" {
//				member.Avatar = avatar
//			}
//
//			c.SetMember(*member)
//			c.LoggedIn(false)
//			c.StopRun()
//		}
//		c.Redirect(conf.URLFor("AccountController.Login"), 302)
//
//	// 企业微信扫码登录
//	case "workweixin":
//		//
//
//	default:
//		c.Redirect(conf.URLFor("AccountController.Login"), 302)
//		c.StopRun()
//	}
//}

// 登录成功后的操作，如重定向到原始请求页面
func (c *AccountController) LoggedIn(isPost bool) interface{} {

	turl := c.referer()

	if !isPost {
		c.Redirect(turl, 302)
		return nil
	} else {
		var data struct {
			TURL string `json:"url"`
		}
		data.TURL = turl
		return data
	}
}

// 用户注册
func (c *AccountController) Register() {
	c.TplName = "account/register.tpl"

	//如果用户登录了，则跳转到网站首页
	if c.isUserLoggedIn() {
		c.Redirect(conf.URLFor("HomeController.Index"), 302)
	}
	// 如果没有开启用户注册
	if v, ok := c.Option["ENABLED_REGISTER"]; ok && !strings.EqualFold(v, "true") {
		c.Abort("404")
	}

	if c.Ctx.Input.IsPost() {
		account := c.GetString("account")
		password1 := c.GetString("password1")
		password2 := c.GetString("password2")
		email := c.GetString("email")
		captcha := c.GetString("code")

		if ok, err := regexp.MatchString(conf.RegexpAccount, account); account == "" || !ok || err != nil {
			c.JsonResult(6001, i18n.Tr(c.Lang, "message.username_invalid_format"))
		}
		if l := len([]rune(password1)); password1 == "" || l > 50 || l < 6 {
			c.JsonResult(6002, i18n.Tr(c.Lang, "message.password_length_invalid"))
		}
		if password1 != password2 {
			c.JsonResult(6003, i18n.Tr(c.Lang, "message.incorrect_confirm_password"))
		}
		if !utils.ValidEmail(email) {
			c.JsonResult(6004, i18n.Tr(c.Lang, "message.email_invalid_format"))
		}
		// 如果开启了验证码
		if v, ok := c.Option["ENABLED_CAPTCHA"]; ok && strings.EqualFold(v, "true") {
			v, ok := c.GetSession(conf.CaptchaSessionName).(string)
			if !ok || !strings.EqualFold(v, captcha) {
				c.JsonResult(6001, i18n.Tr(c.Lang, "message.captcha_wrong"))
			}
		}

		member := models.NewMember()

		if _, err := member.FindByAccount(account); err == nil && member.MemberId > 0 {
			c.JsonResult(6005, i18n.Tr(c.Lang, "message.account_existed"))
		}

		member.Account = account
		member.Password = password1
		member.Role = conf.MemberGeneralRole
		member.Avatar = conf.GetDefaultAvatar()
		member.CreateAt = 0
		member.Email = email
		member.Status = 0
		if err := member.Add(); err != nil {
			c.JsonResult(6006, i18n.Tr(c.Lang, "message.failed_register"))
		}

		c.JsonResult(0, "ok", member)
	}
}

// 找回密码
func (c *AccountController) FindPassword() {
	c.TplName = "account/find_password_setp1.tpl"
	mailConf := conf.GetMailConfig()

	if c.Ctx.Input.IsPost() {

		inputEmail := c.GetString("email")
		captcha := c.GetString("code")

		if inputEmail == "" {
			c.JsonResult(6005, i18n.Tr(c.Lang, "message.email_empty"))
		}
		m := mail.NewMail()
		if !utils.ValidEmail(inputEmail) {
			c.JsonResult(6004, i18n.Tr(c.Lang, "message.email_invalid_format"))
			return
		}
		if !mailConf.EnableMail {
			c.JsonResult(6004, i18n.Tr(c.Lang, "message.mail_service_not_enable"))
			return
		}
		site := resetSiteURL()
		if site == "" {
			logs.Error("发送重置邮件需要在 baseurl 中配置完整站点地址")
			c.JsonResult(6008, i18n.Tr(c.Lang, "message.reset_site_required"))
			return
		}
		if err := m.AddSender(mailConf.FormUserName, mailConf.SmtpUserName); err != nil {
			logs.Error("SMTP 发件人配置无效，请检查 form_user_name 和 smtp_user_name")
			c.JsonResult(6008, i18n.Tr(c.Lang, "message.failed_send_mail"))
			return
		}

		// 如果开启了验证码
		if v, ok := c.Option["ENABLED_CAPTCHA"]; ok && strings.EqualFold(v, "true") {
			v, ok := c.GetSession(conf.CaptchaSessionName).(string)
			if !ok || !strings.EqualFold(v, captcha) {
				c.JsonResult(6001, i18n.Tr(c.Lang, "message.captcha_wrong"))
			}
		}

		member, err := models.NewMember().FindByFieldFirst("email", inputEmail)
		if err != nil {
			c.JsonResult(6006, i18n.Tr(c.Lang, "message.email_not_exist"))
		}
		if member == nil || member.Status != 0 {
			c.JsonResult(6007, i18n.Tr(c.Lang, "message.account_disable"))
		}
		if member == nil || member.AuthMethod != conf.AuthMethodLocal {
			c.JsonResult(6011, i18n.Tr(c.Lang, "message.account_not_support_retrieval"))
		}

		// 数据库可能忽略大小写，收件人、限频和重置链接统一使用账号登记的邮箱。
		email := member.Email
		if !utils.ValidEmail(email) || m.AddTo(email) != nil {
			c.JsonResult(6004, i18n.Tr(c.Lang, "message.email_invalid_format"))
			return
		}

		memberToken := &models.MemberToken{MemberId: member.MemberId, Email: email, Token: secureRand.Text()}
		params := url.Values{"token": {memberToken.Token}, "mail": {email}}
		data := map[string]interface{}{
			"SITE_NAME": c.Option["SITE_NAME"],
			"url":       site + web.URLFor("AccountController.FindPassword") + "?" + params.Encode(),
			"BaseUrl":   site,
		}

		body, err := c.ExecuteViewPathTemplate("account/mail_template.tpl", data)
		if err != nil {
			logs.Error(err)
			c.JsonResult(6003, i18n.Tr(c.Lang, "message.failed_send_mail"))
		}

		if err := memberToken.IssueReset(mailConf.MailNumber); err != nil {
			if errors.Is(err, models.ErrResetLimit) {
				c.JsonResult(6008, i18n.Tr(c.Lang, "message.sent_too_many_times"))
			}
			logs.Error("申请重置密码失败: %v", err)
			c.JsonResult(6009, i18n.Tr(c.Lang, "message.failed_send_mail"))
			return
		}

		go func() {

			mailConfig := &mail.SMTPConfig{
				Username: mailConf.SmtpUserName,
				Password: mailConf.SmtpPassword,
				Host:     mailConf.SmtpHost,
				Port:     mailConf.SmtpPort,
				Secure:   mailConf.Secure,
				CAFile:   mailConf.SmtpCAFile,
				Identity: "",
			}
			client := mail.NewSMTPClient(mailConfig)
			m.AddSubject("找回密码")
			m.AddHTML(body)
			if err := client.Send(m); err != nil {
				logs.Error("发送找回密码邮件失败，%s", mail.DeliveryFailure(err))
			} else {
				logs.Info("邮件发送成功")
			}
		}()

		c.JsonResult(0, "ok", conf.URLFor("AccountController.Login"))
	}

	token := c.GetString("token")
	email := c.GetString("mail")

	if token != "" && email != "" {
		memberToken, err := models.NewMemberToken().FindByFieldFirst("token", token)
		if err != nil {
			logs.Error(err)
			c.Data["ErrorMessage"] = i18n.Tr(c.Lang, "message.mail_expired")
			c.TplName = "errors/error.tpl"
			return
		}
		if !memberToken.CanReset(token, email, mailConf.MailExpired, time.Now()) {
			c.Data["ErrorMessage"] = i18n.Tr(c.Lang, "message.captcha_expired")
			c.TplName = "errors/error.tpl"
			return
		}
		c.Data["Email"] = memberToken.Email
		c.Data["Token"] = memberToken.Token
		c.TplName = "account/find_password_setp2.tpl"

	}
}

// 校验邮件并修改密码
func (c *AccountController) ValidEmail() {
	password1 := c.GetString("password1")
	password2 := c.GetString("password2")
	captcha := c.GetString("code")
	token := c.GetString("token")
	email := c.GetString("mail")

	if password1 == "" {
		c.JsonResult(6001, i18n.Tr(c.Lang, "message.password_empty"))
	}
	if l := len([]rune(password1)); l < 6 || l > 50 {
		c.JsonResult(6001, i18n.Tr(c.Lang, "message.password_length_invalid"))
	}
	if password2 == "" {
		c.JsonResult(6002, i18n.Tr(c.Lang, "message.confirm_password_empty"))
	}
	if password1 != password2 {
		c.JsonResult(6003, i18n.Tr(c.Lang, "message.incorrect_confirm_password"))
	}
	if captcha == "" {
		c.JsonResult(6004, i18n.Tr(c.Lang, "message.captcha_empty"))
	}
	v, ok := c.GetSession(conf.CaptchaSessionName).(string)
	if !ok || !strings.EqualFold(v, captcha) {
		c.JsonResult(6001, i18n.Tr(c.Lang, "message.captcha_wrong"))
	}

	mailConf := conf.GetMailConfig()
	memberToken, err := models.NewMemberToken().FindByFieldFirst("token", token)
	if err != nil {
		logs.Error(err)
		c.JsonResult(6007, i18n.Tr(c.Lang, "message.mail_expired"))
	}
	if !memberToken.CanReset(token, email, mailConf.MailExpired, time.Now()) {

		c.JsonResult(6008, i18n.Tr(c.Lang, "message.captcha_expired"))
	}
	hash, err := utils.PasswordHash(password1)
	if err != nil {
		logs.Error(err)
		c.JsonResult(6006, i18n.Tr(c.Lang, "message.failed_save_password"))
	}

	err = memberToken.ResetPassword(hash, mailConf.MailExpired)
	if errors.Is(err, models.ErrResetExpired) {
		c.JsonResult(6008, i18n.Tr(c.Lang, "message.captcha_expired"))
		return
	}
	if err != nil {
		logs.Error(err)
		c.JsonResult(6006, i18n.Tr(c.Lang, "message.failed_save_password"))
	}
	c.JsonResult(0, "ok", conf.URLFor("AccountController.Login"))
}

// Logout 退出登录
func (c *AccountController) Logout() {
	c.SetMember(models.Member{})
	c.SetSecureCookie(conf.GetAppKey(), "login", "", -3600)
	u := c.Ctx.Request.Header.Get("Referer")
	c.Redirect(conf.URLFor("AccountController.Login", "url", url.QueryEscape(u)), 302)
}

// 验证码
func (c *AccountController) Captcha() {
	captchaImage := gocaptcha.NewCaptchaImage(140, 40, gocaptcha.RandLightColor())

	captchaImage.DrawNoise(gocaptcha.CaptchaComplexLower)

	// captchaImage.DrawTextNoise(gocaptcha.CaptchaComplexHigh)
	txt := gocaptcha.RandText(4)

	c.SetSession(conf.CaptchaSessionName, txt)

	captchaImage.DrawText(txt)
	// captchaImage.Drawline(3);
	captchaImage.DrawBorder(gocaptcha.ColorToRGB(0x17A7A7A))
	// captchaImage.DrawHollowLine()

	captchaImage.SaveImage(c.Ctx.ResponseWriter, gocaptcha.ImageFormatJpeg)
	c.StopRun()
}
