package mail

import (
	"bytes"
	"crypto/md5"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io/ioutil"
	"net"
	"net/mail"
	"net/netip"
	"net/smtp"
	"net/textproto"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var (
	imageRegex  = regexp.MustCompile(`(src|background)=["'](.*?)["']`)
	schemeRegxp = regexp.MustCompile(`^[a-zA-Z]+://`)
)

// Mail will represent a formatted email
type Mail struct {
	To         []string
	ToName     []string
	Subject    string
	HTML       string
	Text       string
	From       string
	Bcc        []string
	FromName   string
	ReplyTo    string
	Date       string
	Files      map[string]string
	Headers    string
	BaseDir    string //内容中图片路径
	Charset    string //编码
	RetReceipt string //回执地址，空白则禁用回执
}

// NewMail returns a new Mail
func NewMail() Mail {
	return Mail{}
}

// SMTPClient struct
type SMTPClient struct {
	smtpAuth smtp.Auth
	host     string
	port     string
	caFile   string
	secure   string
}

// SMTPConfig 配置结构体
type SMTPConfig struct {
	Username string
	Password string
	Host     string
	Port     int
	Secure   string
	Identity string
	CAFile   string
}

// Older SMTP settings include brackets for IPv6. Only the dial address needs them.
func (s *SMTPConfig) hostname() string {
	if strings.HasPrefix(s.Host, "[") && strings.HasSuffix(s.Host, "]") {
		host := s.Host[1 : len(s.Host)-1]
		if ip, err := netip.ParseAddr(host); err == nil && ip.Is6() {
			return host
		}
	}
	return s.Host
}

func (s *SMTPConfig) Address() string {
	if s.Port == 0 {
		s.Port = 25
	}
	return net.JoinHostPort(s.hostname(), strconv.Itoa(s.Port))
}

func (s *SMTPConfig) Auth() smtp.Auth {
	var auth smtp.Auth
	s.Secure = strings.ToUpper(s.Secure)
	switch s.Secure {
	case "NONE":
		if s.Username == "" && s.Password == "" {
			return nil
		}
		auth = unencryptedAuth{smtp.PlainAuth(s.Identity, s.Username, s.Password, s.hostname())}
	case "LOGIN":
		auth = LoginAuth(s.Username, s.Password)
	case "SSL":
		fallthrough
	default:
		auth = unencryptedAuth{smtp.PlainAuth(s.Identity, s.Username, s.Password, s.hostname())}
	}
	return auth
}

func NewSMTPClient(conf *SMTPConfig) SMTPClient {
	return SMTPClient{
		smtpAuth: conf.Auth(),
		host:     conf.hostname(),
		port:     strconv.Itoa(conf.Port),
		caFile:   conf.CAFile,
		secure:   conf.Secure,
	}
}

// NewMail returns a new Mail
func (c *SMTPClient) NewMail() Mail {
	return NewMail()
}

// Send - It can be used for generic SMTP stuff
func (c *SMTPClient) Send(m Mail) error {
	from, to, err := m.addressHeaders()
	if err != nil {
		return err
	}
	if len(m.Charset) == 0 {
		m.Charset = "utf-8"
	}
	boundary := "COSCMSBOUNDARYFORSMTPGOLIB"
	var message bytes.Buffer
	message.WriteString(fmt.Sprintf("X-SMTPAPI: %s\r\n", m.Headers))
	//回执
	if len(m.RetReceipt) > 0 {
		message.WriteString(fmt.Sprintf("Return-Receipt-To: %s\r\n", m.RetReceipt))
		message.WriteString(fmt.Sprintf("Disposition-Notification-To: %s\r\n", m.RetReceipt))
	}
	fmt.Fprintf(&message, "From: %s\r\n", from)
	if len(m.ReplyTo) > 0 {
		message.WriteString(fmt.Sprintf("Return-Path: %s\r\n", m.ReplyTo))
	}
	fmt.Fprintf(&message, "To: %s\r\n", to)
	message.WriteString(fmt.Sprintf("Subject: %s\r\n", m.Subject))
	message.WriteString("MIME-Version: 1.0\r\n")
	if m.Files != nil {
		message.WriteString(fmt.Sprintf("Content-Type: multipart/mixed; boundary=\"%s\"\r\n\n--%s\r\n", boundary, boundary))
	}
	if len(m.HTML) > 0 {
		//解析内容中的图片
		rs := imageRegex.FindAllStringSubmatch(m.HTML, -1)
		var embedImages string
		for _, v := range rs {
			surl := v[2]
			if v2 := schemeRegxp.FindStringIndex(surl); v2 == nil {
				filename := path.Base(surl)
				if !validHeader(filename) {
					return errInvalidHeader
				}
				directory := path.Dir(surl)
				if directory == "." {
					directory = ""
				}
				h := md5.New()
				h.Write([]byte(surl + "@coscms.0"))
				cid := hex.EncodeToString(h.Sum(nil))
				if len(m.BaseDir) > 0 && !strings.HasSuffix(m.BaseDir, "/") {
					m.BaseDir += "/"
				}
				if len(directory) > 0 && !strings.HasSuffix(directory, "/") {
					directory += "/"
				}
				if str, err := m.ReadAttachment(m.BaseDir + directory + filename); err == nil {
					re3 := regexp.MustCompile(v[1] + `=["']` + regexp.QuoteMeta(surl) + `["']`)
					m.HTML = re3.ReplaceAllString(m.HTML, v[1]+`="cid:`+cid+`"`)

					embedImages += fmt.Sprintf("--%s\r\n", boundary)
					embedImages += fmt.Sprintf("Content-Type: application/octet-stream; name=\"%s\"; charset=\"%s\"\r\n", filename, m.Charset)
					embedImages += fmt.Sprintf("Content-Description: %s\r\n", filename)
					embedImages += fmt.Sprintf("Content-Disposition: inline; filename=\"%s\"; charset=\"%s\"\r\n", filename, m.Charset)
					embedImages += fmt.Sprintf("Content-Transfer-Encoding: base64\r\nContent-ID: <%s>\r\n\r\n%s\r\n\n", cid, str)
				}
			}
		}
		part := fmt.Sprintf("Content-Type: text/html\r\n\n%s\r\n\n", m.HTML)
		message.WriteString(part)
		message.WriteString(embedImages)
	} else {
		part := fmt.Sprintf("Content-Type: text/plain\r\n\n%s\r\n\n", m.Text)
		message.WriteString(part)
	}
	if m.Files != nil {
		for key, value := range m.Files {
			message.WriteString(fmt.Sprintf("--%s\r\n", boundary))
			message.WriteString("Content-Type: application/octect-stream\r\n")
			message.WriteString("Content-Transfer-Encoding:base64\r\n")
			message.WriteString(fmt.Sprintf("Content-Disposition: attachment; filename=\"%s\"; charset=\"%s\"\r\n\r\n%s\r\n\n", key, m.Charset, value))
		}
		message.WriteString(fmt.Sprintf("--%s--", boundary))
	}
	return c.deliver(m, message, c.secure == "SSL" || c.secure == "TLS")
}

func (m Mail) recipients() []string {
	return append(m.To[:len(m.To):len(m.To)], m.Bcc...)
}

// SendTLS 通过 TLS 发送已构造的邮件。
func (c *SMTPClient) SendTLS(m Mail, message bytes.Buffer) error {
	if _, _, err := m.addressHeaders(); err != nil {
		return err
	}
	return c.deliver(m, message, true)
}

var (
	errCAFile   = errors.New("SMTP CA certificate file is unreadable or invalid")
	errStartTLS = errors.New("SMTP server does not offer required STARTTLS")
	errAuth     = errors.New("SMTP server does not offer AUTH")
)

func (c *SMTPClient) tlsConfig() (*tls.Config, error) {
	cfg := &tls.Config{ServerName: c.host, MinVersion: tls.VersionTLS12}
	if c.caFile == "" {
		return cfg, nil
	}
	pem, err := os.ReadFile(c.caFile)
	if err != nil {
		return nil, errCAFile
	}
	roots, err := x509.SystemCertPool()
	if err != nil {
		return nil, fmt.Errorf("system CA certificates: %w", err)
	}
	if !roots.AppendCertsFromPEM(pem) {
		return nil, errCAFile
	}
	cfg.RootCAs = roots
	return cfg, nil
}

func (c *SMTPClient) deliver(m Mail, message bytes.Buffer, implicitTLS bool) error {
	cfg, err := c.tlsConfig()
	if err != nil {
		return err
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(c.host, c.port), 30*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(2 * time.Minute)); err != nil {
		return err
	}
	if implicitTLS {
		conn = tls.Client(conn, cfg)
	}
	ct, err := smtp.NewClient(conn, c.host)
	if err != nil {
		return err
	}
	if !implicitTLS {
		if ok, _ := ct.Extension("STARTTLS"); ok {
			if err := ct.StartTLS(cfg); err != nil {
				return err
			}
		} else if c.caFile != "" || c.secure == "LOGIN" {
			return errStartTLS
		}
	}
	if ok, _ := ct.Extension("AUTH"); ok {
		if c.smtpAuth != nil {
			if err = ct.Auth(c.smtpAuth); err != nil {
				return err
			}
		}
	} else if c.secure == "LOGIN" {
		return errAuth
	}
	if err = ct.Mail(m.From); err != nil {
		return err
	}
	for _, v := range m.recipients() {
		if err := ct.Rcpt(v); err != nil {
			return err
		}
	}
	w, err := ct.Data()
	if err != nil {
		return err
	}
	if _, err = w.Write(message.Bytes()); err != nil {
		return err
	}
	if err = w.Close(); err != nil {
		return err
	}
	// Closing DATA already received the server's final acceptance. A peer
	// disconnect during QUIT must not cause a second delivery attempt.
	_ = ct.Quit()
	return nil
}

// DeliveryFailure returns only safe diagnostic categories. Server replies can
// contain addresses, credentials or message content and must not be logged.
func DeliveryFailure(err error) string {
	var unknown x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	var mismatch x509.HostnameError
	var reply *textproto.Error
	var network net.Error
	switch {
	case errors.Is(err, errCAFile):
		return "请检查 smtp_ca_file 的路径、读取权限和 PEM 格式"
	case errors.Is(err, errStartTLS):
		return "服务器未提供所需的 STARTTLS，请检查端口和加密方式"
	case errors.Is(err, errAuth):
		return "服务器未提供 AUTH 认证"
	case errors.Is(err, errInvalidHeader):
		return "邮件地址或邮件头格式无效"
	case errors.As(err, &mismatch):
		return "服务器证书与 smtp_host 不匹配"
	case errors.As(err, &unknown):
		return "服务器证书不受信任，请检查系统证书或 smtp_ca_file"
	case errors.As(err, &invalid):
		return "服务器证书无效，请检查有效期和证书链"
	case errors.As(err, &reply):
		return fmt.Sprintf("SMTP 服务器返回状态码 %d", reply.Code)
	case errors.As(err, &network):
		return "SMTP 网络连接失败，请检查主机、端口和网络"
	default:
		return "SMTP 通信失败，请检查加密方式及认证设置"
	}
}

var errInvalidHeader = errors.New("invalid mail header")

func validHeader(s string) bool {
	return strings.IndexFunc(s, unicode.IsControl) < 0
}

func parseAddress(raw string) (*mail.Address, error) {
	if !validHeader(raw) {
		return nil, errInvalidHeader
	}
	addr, err := mail.ParseAddress(raw)
	if err != nil || !validHeader(addr.Name) || !validHeader(addr.Address) {
		return nil, errInvalidHeader
	}
	return addr, nil
}

// Mail fields are exported. Validate again before either transport uses them.
func (m Mail) addressHeaders() (string, string, error) {
	for _, field := range []string{m.Headers, m.Subject, m.ReplyTo, m.RetReceipt, m.Charset, m.FromName} {
		if !validHeader(field) {
			return "", "", errInvalidHeader
		}
	}
	for filename := range m.Files {
		if !validHeader(filename) {
			return "", "", errInvalidHeader
		}
	}
	from, err := parseAddress(m.From)
	if err != nil || from.Address != m.From || len(m.To) == 0 {
		return "", "", errInvalidHeader
	}
	from.Name = m.FromName
	to := make([]string, len(m.To))
	for i, raw := range m.recipients() {
		addr, err := parseAddress(raw)
		if err != nil || addr.Address != raw {
			return "", "", errInvalidHeader
		}
		if i >= len(m.To) {
			continue
		}
		if i < len(m.ToName) {
			if !validHeader(m.ToName[i]) {
				return "", "", errInvalidHeader
			}
			addr.Name = m.ToName[i]
		}
		to[i] = addr.String()
	}
	return from.String(), strings.Join(to, ", "), nil
}

// AddTo will take a valid email address and store it in the mail.
// It will return an error if the email is invalid.
func (m *Mail) AddTo(email string) error {
	//Parses a single RFC 5322 address, e.g. "Barry Gibbs <bg@example.com>"
	parsedAddess, e := parseAddress(email)
	if e != nil {
		return e
	}
	m.AddRecipient(parsedAddess)
	return nil
}

// SetTos 设置收信人Email地址
func (m *Mail) SetTos(emails []string) {
	m.To = emails
}

// AddToName will add a new receipient name to mail
func (m *Mail) AddToName(name string) {
	m.ToName = append(m.ToName, name)
}

// AddRecipient will take an already parsed mail.Address
func (m *Mail) AddRecipient(receipient *mail.Address) {
	m.To = append(m.To, receipient.Address)
	if len(receipient.Name) > 0 {
		for len(m.ToName) < len(m.To)-1 {
			m.ToName = append(m.ToName, "")
		}
		m.ToName = append(m.ToName, receipient.Name)
	}
}

// AddSubject will set the subject of the mail
func (m *Mail) AddSubject(s string) {
	m.Subject = s
}

// AddHTML will set the body of the mail
func (m *Mail) AddHTML(html string) {
	m.HTML = html
}

// AddText will set the body of the email
func (m *Mail) AddText(text string) {
	m.Text = text
}

// AddSender accepts a mailbox or the display-name-only form documented by older releases.
func (m *Mail) AddSender(sender, username string) error {
	if !validHeader(sender) {
		return errInvalidHeader
	}
	sender = strings.TrimSpace(sender)
	if err := m.AddFrom(sender); err == nil {
		return nil
	}
	// Never turn a malformed address, list or encoded header into a display name.
	if strings.ContainsAny(sender, "@<>") || strings.Contains(sender, "=?") {
		return errInvalidHeader
	}
	if err := m.AddFrom(username); err != nil {
		return err
	}
	if sender != "" {
		m.FromName = sender
	}
	return nil
}

// AddFrom will set the senders email
func (m *Mail) AddFrom(from string) error {
	//Parses a single RFC 5322 address, e.g. "Barry Gibbs <bg@example.com>"
	parsedAddess, e := parseAddress(from)
	if e != nil {
		return e
	}
	m.From = parsedAddess.Address
	m.FromName = parsedAddess.Name
	return nil
}

// AddBCC works like AddTo but for BCC
func (m *Mail) AddBCC(email string) error {
	parsedAddess, e := parseAddress(email)
	if e != nil {
		return e
	}
	m.Bcc = append(m.Bcc, parsedAddess.Address)
	return nil
}

// AddRecipientBCC works like AddRecipient but for BCC
func (m *Mail) AddRecipientBCC(email *mail.Address) {
	m.Bcc = append(m.Bcc, email.Address)
}

// AddFromName will set the senders name
func (m *Mail) AddFromName(name string) {
	m.FromName = name
}

// AddReplyTo will set the return address
func (m *Mail) AddReplyTo(reply string) {
	m.ReplyTo = reply
}

// AddDate specifies the date
func (m *Mail) AddDate(date string) {
	m.Date = date
}

// AddAttachment will include file/s in mail
func (m *Mail) AddAttachment(filePath string) error {
	if m.Files == nil {
		m.Files = make(map[string]string)
	}
	str, err := m.ReadAttachment(filePath)
	if err != nil {
		return err
	}
	_, filename := filepath.Split(filePath)
	m.Files[filename] = str
	return nil
}

// ReadAttachment reading attachment
func (m *Mail) ReadAttachment(filePath string) (string, error) {
	file, e := ioutil.ReadFile(filePath)
	if e != nil {
		return "", e
	}
	encoded := base64.StdEncoding.EncodeToString(file)
	totalChars := len(encoded)
	maxLength := 500 //每行最大长度
	totalLines := totalChars / maxLength
	var buf bytes.Buffer
	for i := 0; i < totalLines; i++ {
		buf.WriteString(encoded[i*maxLength:(i+1)*maxLength] + "\n")
	}
	buf.WriteString(encoded[totalLines*maxLength:])
	return buf.String(), nil
}

// AddHeaders addding header string
func (m *Mail) AddHeaders(headers string) {
	m.Headers = headers
}

// =======================================================
// unencryptedAuth
// =======================================================

type unencryptedAuth struct {
	smtp.Auth
}

func (a unencryptedAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	s := *server
	s.TLS = true
	return a.Auth.Start(&s)
}

// ======================================================
// loginAuth
// ======================================================

type loginAuth struct {
	username, password string
}

// LoginAuth loginAuth方式认证
func LoginAuth(username, password string) smtp.Auth {
	return &loginAuth{username, password}
}

func (a *loginAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS {
		return "", nil, errors.New("unencrypted connection")
	}
	return "LOGIN", []byte(a.username), nil
}

func (a *loginAuth) Next(fromServer []byte, more bool) ([]byte, error) {
	if more {
		switch strings.TrimSpace(string(fromServer)) {
		case "Username:":
			return []byte(a.username), nil
		case "Password:":
			return []byte(a.password), nil
		default:
			return nil, errors.New("Unkown fromServer")
		}
	}
	return nil, nil
}
