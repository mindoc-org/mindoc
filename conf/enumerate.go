// package conf 为配置相关.
package conf

import (
	"crypto/rand"
	"log"
	"strings"
	"sync"

	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/beego/beego/v2/server/web"
)

// 登录用户的Session名
const LoginSessionName = "LoginSessionName"

const CaptchaSessionName = "__captcha__"

const RegexpEmail = "^[a-zA-Z0-9.!#$%&'*+\\/=?^_`{|}~-]+@[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(?:\\.[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$"

// 允许用户名中出现点号
const RegexpAccount = `^[a-zA-Z0-9][a-zA-Z0-9\.-]{2,50}$`

// PageSize 默认分页条数.
const PageSize = 10

// 用户权限
const (
	// 超级管理员.
	MemberSuperRole SystemRole = iota
	//普通管理员.
	MemberAdminRole
	//普通用户.
	MemberGeneralRole
	//只读用户.
	MemberReaderRole
)

// 系统角色
type SystemRole int

const (
	// 创始人.
	BookFounder BookRole = iota
	//管理者
	BookAdmin
	//编辑者.
	BookEditor
	//观察者
	BookObserver
	//未指定关系
	BookRoleNoSpecific
)

// 项目角色
type BookRole int

const (
	LoggerOperate   = "operate"
	LoggerSystem    = "system"
	LoggerException = "exception"
	LoggerDocument  = "document"
)
const (
	//本地账户校验
	AuthMethodLocal = "local"
	//LDAP用户校验
	AuthMethodLDAP = "ldap"
)

var (
	VERSION    string
	BUILD_TIME string
	GO_VERSION string
)

var (
	ConfigurationFile = "./conf/app.conf"
	WorkingDirectory  = "./"
	LogFile           = "./runtime/logs"
	AutoLoadDelay     = 0
)

// Use an installation-specific signing key when the operator has not set one.
var siteCookieKey = sync.OnceValue(func() string {
	path := WorkingDir("runtime", "remember.key")
	data, err := os.ReadFile(path)
	if err == nil && len(data) >= 26 {
		return string(data)
	}
	key := rand.Text()
	if os.IsNotExist(err) {
		if err = os.MkdirAll(filepath.Dir(path), 0700); err == nil {
			file, createErr := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			if createErr == nil {
				_, writeErr := file.WriteString(key)
				if closeErr := file.Close(); writeErr == nil && closeErr == nil {
					return key
				}
			}
		}
	}
	log.Print("无法持久化登录签名密钥，重启后需重新登录。请检查 runtime/remember.key 或设置 app_key")
	return key
})

func GetAppKey() string {
	if key := web.AppConfig.DefaultString("app_key", os.Getenv("MINDOC_APP_KEY")); key != "" && key != "mindoc" {
		return key
	}
	return siteCookieKey()
}

func GetDatabasePrefix() string {
	return web.AppConfig.DefaultString("db_prefix", "md_")
}

// 获取默认头像
func GetDefaultAvatar() string {
	return URLForWithCdnImage(web.AppConfig.DefaultString("avatar", "/static/images/headimgurl.jpg"))
}

// 获取阅读令牌长度.
func GetTokenSize() int {
	return web.AppConfig.DefaultInt("token_size", 12)
}

// 获取默认文档封面.
func GetDefaultCover() string {

	return URLForWithCdnImage(web.AppConfig.DefaultString("cover", "/static/images/book.jpg"))
}

// 获取允许的上传文件的类型.
func GetUploadFileExt() []string {
	ext := web.AppConfig.DefaultString("upload_file_ext", "png|jpg|jpeg|gif|txt|doc|docx|pdf|mp4")

	temp := strings.Split(ext, "|")

	exts := make([]string, len(temp))

	i := 0
	for _, item := range temp {
		if item != "" {
			exts[i] = item
			i++
		}
	}
	return exts
}

// 获取上传文件允许的最大值
func GetUploadFileSize() int64 {
	size := web.AppConfig.DefaultString("upload_file_size", "0")

	if strings.HasSuffix(size, "TB") {
		if s, e := strconv.ParseInt(size[0:len(size)-2], 10, 64); e == nil {
			return s * 1024 * 1024 * 1024 * 1024
		}
	}
	if strings.HasSuffix(size, "GB") {
		if s, e := strconv.ParseInt(size[0:len(size)-2], 10, 64); e == nil {
			return s * 1024 * 1024 * 1024
		}
	}
	if strings.HasSuffix(size, "MB") {
		if s, e := strconv.ParseInt(size[0:len(size)-2], 10, 64); e == nil {
			return s * 1024 * 1024
		}
	}
	if strings.HasSuffix(size, "KB") {
		if s, e := strconv.ParseInt(size[0:len(size)-2], 10, 64); e == nil {
			return s * 1024
		}
	}
	if s, e := strconv.ParseInt(size, 10, 64); e == nil {
		return s
	}
	return 0
}

// 是否启用导出
func GetEnableExport() bool {
	return web.AppConfig.DefaultBool("enable_export", true)
}

// 是否启用iframe
func GetEnableIframe() bool {
	return web.AppConfig.DefaultBool("enable_iframe", false)
}

// 同一项目导出线程的并发数
func GetExportProcessNum() int {
	exportProcessNum := web.AppConfig.DefaultInt("export_process_num", 1)

	if exportProcessNum <= 0 || exportProcessNum > 4 {
		exportProcessNum = 1
	}
	return exportProcessNum
}

// 导出项目队列的并发数量
func GetExportLimitNum() int {
	exportLimitNum := web.AppConfig.DefaultInt("export_limit_num", 1)

	if exportLimitNum < 0 {
		exportLimitNum = 1
	}
	return exportLimitNum
}

// 等待导出队列的长度
func GetExportQueueLimitNum() int {
	exportQueueLimitNum := web.AppConfig.DefaultInt("export_queue_limit_num", 10)

	if exportQueueLimitNum <= 0 {
		exportQueueLimitNum = 100
	}
	return exportQueueLimitNum
}

// 默认导出项目的缓存目录
func GetExportOutputPath() string {
	exportOutputPath := filepath.Join(web.AppConfig.DefaultString("export_output_path", filepath.Join(WorkingDirectory, "cache")), "books")

	return exportOutputPath
}

// 判断是否是允许上传的文件类型.
func IsAllowUploadFileExt(ext string) bool {

	if strings.HasPrefix(ext, ".") {
		ext = string(ext[1:])
	}
	exts := GetUploadFileExt()

	for _, item := range exts {
		if item == "*" {
			return true
		}
		if strings.EqualFold(item, ext) {
			return true
		}
	}
	return false
}

// 读取配置文件值
func CONF(key string, value ...string) string {
	defaultValue := ""
	if len(value) > 0 {
		defaultValue = value[0]
	}
	return web.AppConfig.DefaultString(key, defaultValue)
}

// 后台任务只使用配置的站点地址，未配置时生成站内相对地址。
func SiteURL() string {
	return strings.TrimSuffix(web.AppConfig.DefaultString("baseurl", ""), "/")
}

func URLFor(endpoint string, values ...interface{}) string {
	path := web.URLFor(endpoint, values...)
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path
	}
	return SiteURL() + "/" + strings.TrimPrefix(path, "/")
}

func URLForNotHost(endpoint string, values ...interface{}) string {
	return URLFor(endpoint, values...)
}

func URLForWithCdnImage(p string) string {
	if strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") {
		return p
	}
	cdn := web.AppConfig.DefaultString("cdnimg", "")
	//如果没有设置cdn，则使用baseURL拼接
	if cdn == "" {
		baseUrl := web.AppConfig.DefaultString("baseurl", "/")

		if strings.HasPrefix(p, "/") && strings.HasSuffix(baseUrl, "/") {
			return baseUrl + p[1:]
		}
		if !strings.HasPrefix(p, "/") && !strings.HasSuffix(baseUrl, "/") {
			return baseUrl + "/" + p
		}
		return baseUrl + p
	}
	if strings.HasPrefix(p, "/") && strings.HasSuffix(cdn, "/") {
		return cdn + string(p[1:])
	}
	if !strings.HasPrefix(p, "/") && !strings.HasSuffix(cdn, "/") {
		return cdn + "/" + p
	}
	return cdn + p
}

func URLForWithCdnCss(p string, v ...string) string {
	cdn := web.AppConfig.DefaultString("cdncss", "")
	if strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") {
		return p
	}
	filePath := staticFilePath(p)

	if f, err := os.Stat(filePath); err == nil && !strings.Contains(p, "?") && len(v) > 0 && v[0] == "version" {
		p = p + fmt.Sprintf("?v=%s", f.ModTime().Format("20060102150405"))
	}
	//如果没有设置cdn，则使用baseURL拼接
	if cdn == "" {
		baseUrl := web.AppConfig.DefaultString("baseurl", "/")

		if strings.HasPrefix(p, "/") && strings.HasSuffix(baseUrl, "/") {
			return baseUrl + p[1:]
		}
		if !strings.HasPrefix(p, "/") && !strings.HasSuffix(baseUrl, "/") {
			return baseUrl + "/" + p
		}
		return baseUrl + p
	}
	if strings.HasPrefix(p, "/") && strings.HasSuffix(cdn, "/") {
		return cdn + string(p[1:])
	}
	if !strings.HasPrefix(p, "/") && !strings.HasSuffix(cdn, "/") {
		return cdn + "/" + p
	}
	return cdn + p
}

func URLForWithCdnJs(p string, v ...string) string {
	cdn := web.AppConfig.DefaultString("cdnjs", "")
	if strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") {
		return p
	}

	filePath := staticFilePath(p)

	if f, err := os.Stat(filePath); err == nil && !strings.Contains(p, "?") && len(v) > 0 && v[0] == "version" {
		p = p + fmt.Sprintf("?v=%s", f.ModTime().Format("20060102150405"))
	}

	//如果没有设置cdn，则使用baseURL拼接
	if cdn == "" {
		baseUrl := web.AppConfig.DefaultString("baseurl", "/")

		if strings.HasPrefix(p, "/") && strings.HasSuffix(baseUrl, "/") {
			return baseUrl + p[1:]
		}
		if !strings.HasPrefix(p, "/") && !strings.HasSuffix(baseUrl, "/") {
			return baseUrl + "/" + p
		}
		return baseUrl + p
	}
	if strings.HasPrefix(p, "/") && strings.HasSuffix(cdn, "/") {
		return cdn + string(p[1:])
	}
	if !strings.HasPrefix(p, "/") && !strings.HasSuffix(cdn, "/") {
		return cdn + "/" + p
	}
	return cdn + p
}

// AssetDirs is set once at startup, only for read-only packaged resources.
var AssetDirs map[string]string

func AssetPath(group string, parts ...string) string {
	dir := AssetDirs[group]
	if dir == "" {
		dir = WorkingDir(group)
	}
	return filepath.Join(append([]string{dir}, parts...)...)
}

func staticFilePath(p string) string {
	urlPath := "/" + strings.TrimPrefix(p, "/")
	var best, dir string
	for prefix, mapped := range web.BConfig.WebConfig.StaticDir {
		if len(prefix) > len(best) && strings.HasPrefix(urlPath, prefix+"/") {
			best, dir = prefix, mapped
		}
	}
	if dir != "" {
		return filepath.Join(dir, strings.TrimPrefix(urlPath, best+"/"))
	}
	if rel, ok := strings.CutPrefix(urlPath, "/static/"); ok {
		return AssetPath("static", rel)
	}
	return WorkingDir(p)
}

func WorkingDir(elem ...string) string {

	elems := append([]string{WorkingDirectory}, elem...)

	return filepath.Join(elems...)
}

// resolveBaseDir 按优先级返回程序的工作根目录：
// 1. 可执行文件所在目录（存在 conf/app.conf 则认为有效）
// 2. 当前工作目录
func resolveBaseDir() string {
	// 优先：可执行文件所在目录
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		// 处理 go run 时的临时路径（路径含 go-build）
		if !strings.Contains(exeDir, "go-build") {
			if _, err := os.Stat(filepath.Join(exeDir, "conf", "app.conf")); err == nil {
				return exeDir
			}
		}
	}
	// 兜底：当前工作目录
	if cwd, err := filepath.Abs("."); err == nil {
		return cwd
	}
	return "."
}

func init() {
	base := resolveBaseDir()
	ConfigurationFile = filepath.Join(base, "conf", "app.conf")
	WorkingDirectory = base
	LogFile = filepath.Join(base, "runtime", "logs")
}
