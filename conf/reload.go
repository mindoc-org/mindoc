package conf

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/beego/beego/v2/core/config"
	"github.com/beego/beego/v2/core/logs"
	"github.com/beego/beego/v2/server/web"
)

// Keep Beego's original INI reader. LoadAppConfig replaces global routing,
// templates and session settings while requests are still using them.
type siteINI struct {
	config.IniConfig
	live *config.IniConfigContainer
}

var siteConfig siteINI
var reloadMu sync.Mutex

func init() { config.Register("mindoc-ini", &siteConfig) }

func (ini *siteINI) Parse(path string) (config.Configer, error) {
	c, err := ini.IniConfig.Parse(path)
	if err == nil {
		ini.live = c.(*config.IniConfigContainer)
	}
	return c, err
}

func LoadSiteConfig(path string) error {
	if err := web.LoadAppConfig("mindoc-ini", path); err != nil {
		return err
	}
	for _, section := range []string{"default", strings.ToLower(web.BConfig.RunMode)} {
		if _, err := siteConfig.live.GetSection(section); err != nil {
			// Ensure a previously empty section can be refreshed in place.
			if err := siteConfig.live.Set(section+"::i18n_map", ""); err != nil {
				return err
			}
		}
	}
	return nil
}

// Beego parses legacy LogOutputs outside Unmarshaler. Validate it without
// changing the process logger or opening and rotating a live log file.
func validateLogOutputs(value string) error {
	for output := range strings.SplitSeq(value, ";") {
		name, options, ok := strings.Cut(output, ",")
		if !ok {
			continue // ignored by Beego's legacy parser
		}
		if name != logs.AdapterFile && name != logs.AdapterMultiFile {
			if err := logs.NewLogger().SetLogger(name, options); err != nil {
				return errors.New("LogOutputs 日志类型或参数无效")
			}
			continue
		}
		var cfg struct {
			Filename, Formatter                                   string
			Perm, DirPerm, RotatePerm                             *string
			MaxLines, MaxFiles, MaxSize, MaxDays, MaxHours, Level int
			Rotate, Daily, Hourly                                 bool
			Separate                                              []string
		}
		if err := json.Unmarshal([]byte(options), &cfg); err != nil || cfg.Filename == "" {
			return errors.New("LogOutputs 文件日志参数无效")
		}
		if _, ok := logs.GetFormatter(cfg.Formatter); cfg.Formatter != "" && !ok {
			return errors.New("LogOutputs 日志格式无效")
		}
		for _, mode := range []*string{cfg.Perm, cfg.DirPerm, cfg.RotatePerm} {
			if mode != nil {
				if _, err := strconv.ParseUint(*mode, 8, 32); err != nil {
					return errors.New("LogOutputs 文件权限必须是八进制数")
				}
			}
		}
	}
	return nil
}

func restartOnly(key string) bool {
	return key == "enablexsrf" || key == "logoutputs" || key == "timezone" ||
		strings.HasPrefix(key, "db_") || strings.HasPrefix(key, "log_")
}

// ReloadSiteConfig serializes the file watcher and admin saves. Replace both
// sections under the same lock used by Beego's INI getters. In particular,
// never publish the original StaticDir or ViewsPath, even temporarily.
func ReloadSiteConfig(content []byte) error {
	reloadMu.Lock()
	defer reloadMu.Unlock()
	var next config.Configer
	var err error
	if content == nil {
		next, err = config.NewConfig("ini", ConfigurationFile)
	} else {
		next, err = config.NewConfigData("ini", content)
	}
	if err != nil {
		return err
	}
	defaults, _ := next.GetSection("default")
	mode := strings.ToLower(web.BConfig.RunMode)
	active, _ := next.GetSection(mode)
	if len(defaults)+len(active) == 0 {
		return errors.New("配置文件为空")
	}
	// Match Beego's structural checks without touching the running server.
	if err := next.Unmarshaler("", new(web.Config)); err != nil {
		return err
	}
	nextMode := os.Getenv("BEEGO_RUNMODE")
	if nextMode == "" {
		nextMode = defaults["runmode"]
	}
	if nextMode == "" {
		nextMode = web.PROD
	}
	onRestart, _ := next.GetSection(strings.ToLower(nextMode))
	for _, values := range []map[string]string{defaults, active, onRestart} {
		if err := validateLogOutputs(values["logoutputs"]); err != nil {
			return err
		}
	}
	if content != nil {
		if err := os.WriteFile(ConfigurationFile, content, 0600); err != nil {
			return err
		}
	}
	live := siteConfig.live
	live.Lock()
	defer live.Unlock()
	restart := false
	for section, values := range map[string]map[string]string{"default": defaults, mode: active} {
		dst, _ := live.GetSection(section)
		i18n := dst["i18n_map"]
		// Preserve even missing startup keys. An override added in the active
		// section must not switch the database or the controller's XSRF policy.
		for key, value := range dst {
			if restartOnly(key) {
				restart = restart || values[key] != value
			} else {
				delete(dst, key)
			}
		}
		for key, value := range values {
			if restartOnly(key) {
				restart = restart || dst[key] != value
			} else {
				dst[key] = value
			}
		}
		if i18n != "" {
			dst["i18n_map"] = i18n
		}
	}
	if restart {
		log.Print("数据库、时区、日志或 enablexsrf 配置已变更，重启后生效。")
	}
	return nil
}
