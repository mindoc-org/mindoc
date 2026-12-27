package conf

import (
	"os"
	"strings"

	"github.com/beego/beego/v2/server/web"
)

type SmtpConf struct {
	EnableMail   bool
	MailNumber   int
	SmtpUserName string
	SmtpHost     string
	SmtpPassword string
	SmtpPort     int
	SmtpCAFile   string
	FormUserName string
	MailExpired  int
	Secure       string
}

func GetMailConfig() *SmtpConf {
	user_name, _ := web.AppConfig.String("smtp_user_name")
	password, _ := web.AppConfig.String("smtp_password")
	smtp_host, _ := web.AppConfig.String("smtp_host")
	smtp_port := web.AppConfig.DefaultInt("smtp_port", 25)
	form_user_name, _ := web.AppConfig.String("form_user_name")
	enable_mail, _ := web.AppConfig.String("enable_mail")
	mail_number := web.AppConfig.DefaultInt("mail_number", 5)
	secure := web.AppConfig.DefaultString("secure", "NONE")

	if secure != "NONE" && secure != "LOGIN" && secure != "SSL" {
		secure = "NONE"
	}
	c := &SmtpConf{
		EnableMail:   strings.EqualFold(enable_mail, "true"),
		MailNumber:   mail_number,
		MailExpired:  web.AppConfig.DefaultInt("mail_expired", 30),
		SmtpUserName: user_name,
		SmtpHost:     smtp_host,
		SmtpPassword: password,
		FormUserName: form_user_name,
		SmtpPort:     smtp_port,
		// Older installations do not have the environment placeholder in app.conf.
		SmtpCAFile: strings.TrimSpace(web.AppConfig.DefaultString("smtp_ca_file", os.Getenv("MINDOC_SMTP_CA_FILE"))),
		Secure:     secure,
	}
	return c
}
