package conf

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/beego/beego/v2/server/web"
)

func TestSMTPUpgradeConfig(t *testing.T) {
	original := web.AppConfig
	t.Cleanup(func() { web.AppConfig = original })
	t.Setenv("MINDOC_EXPIRED", "30")
	t.Setenv("MINDOC_SMTP_HOST", "smtp.example.org")
	t.Setenv("MINDOC_SMTP_PORT", "465")
	t.Setenv("MINDOC_SMTP_USER_NAME", "user@example.org")
	t.Setenv("MINDOC_SMTP_PASSWORD", "test-only")
	t.Setenv("MINDOC_FORM_USERNAME", "文档")
	t.Setenv("MINDOC_MAIL_SECURE", "SSL")
	t.Setenv("MINDOC_ENABLE_MAIL", "true")
	const legacy = `enable_mail="true"
smtp_host="${MINDOC_SMTP_HOST||smtp.163.com}""
smtp_port="${MINDOC_SMTP_PORT||25}""
smtp_user_name="user@example.org"
smtp_password="test-only"
form_user_name="文档"
secure="SSL"
`
	sample, err := os.ReadFile("app.conf.example")
	if err != nil {
		t.Fatal(err)
	}
	_, mailSettings, ok := strings.Cut(string(sample), "####################邮件配置######################")
	if !ok {
		t.Fatal("missing mail settings")
	}
	mailSettings, _, _ = strings.Cut(mailSettings, "###############配置导出项目")
	for _, tc := range []struct{ name, config, env, want string }{
		{"legacy", legacy, "", ""},
		{"legacy-env", legacy, "./conf/company.pem", "./conf/company.pem"},
		{"legacy-path", legacy + "smtp_ca_file=./conf/override.pem\n", "./conf/company.pem", "./conf/override.pem"},
		{"current", mailSettings, "./conf/company.pem", "./conf/company.pem"},
		{"current-default", mailSettings, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("MINDOC_SMTP_CA_FILE", tc.env)
			path := filepath.Join(t.TempDir(), "app.conf")
			if err := os.WriteFile(path, []byte(tc.config), 0600); err != nil {
				t.Fatal(err)
			}
			if err := web.LoadAppConfig("ini", path); err != nil {
				t.Fatal(err)
			}
			cfg := GetMailConfig()
			if cfg.MailExpired != 30 || !cfg.EnableMail || cfg.SmtpHost != "smtp.example.org" || cfg.SmtpPort != 465 || cfg.SmtpUserName != "user@example.org" ||
				cfg.SmtpPassword != "test-only" || cfg.FormUserName != "文档" || cfg.Secure != "SSL" || cfg.SmtpCAFile != tc.want {
				t.Fatalf("incorrect SMTP config: host=%q port=%d mode=%s ca=%q", cfg.SmtpHost, cfg.SmtpPort, cfg.Secure, cfg.SmtpCAFile)
			}
		})
	}
}
