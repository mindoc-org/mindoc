package mail

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	netmail "net/mail"
	"net/smtp"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLegacySender(t *testing.T) {
	for _, tc := range []struct{ sender, login, name, address string }{
		{"MinDoc 文档", "smtp@example.org", "MinDoc 文档", "smtp@example.org"},
		{"", "smtp@example.org", "", "smtp@example.org"},
		{"sender@example.org", "login", "", "sender@example.org"},
		{"客服 <sender@example.org>", "login", "客服", "sender@example.org"},
	} {
		m := NewMail()
		if err := m.AddSender(tc.sender, tc.login); err != nil || m.From != tc.address || m.FromName != tc.name {
			t.Errorf("sender %q: name=%q addr=%q err=%v", tc.sender, m.FromName, m.From, err)
		}
	}
	for _, s := range []string{"bad@", "a@example.org, b@example.org", "user\nname", "Name <bad>", "=?UTF-8?Q?name=0D=0A?="} {
		m := NewMail()
		if m.AddSender(s, "smtp@example.org") == nil {
			t.Fatalf("accepted %q", s)
		}
	}
	m := NewMail()
	if m.AddSender("Docs", "not-an-email") == nil {
		t.Fatal("display name needs a real mailbox")
	}
}

func TestSMTPIPv6Host(t *testing.T) {
	for _, host := range []string{"[::1]", "::1", "[2001:db8::2]", "2001:db8::2", "smtp.example.org"} {
		cfg := &SMTPConfig{Host: host, Port: 465, Secure: "SSL", Username: "user", Password: "test"}
		c := NewSMTPClient(cfg)
		want := strings.Trim(host, "[]")
		tlsCfg, err := c.tlsConfig()
		if err != nil || tlsCfg.ServerName != want || c.host != want || cfg.Address() != net.JoinHostPort(want, "465") {
			t.Errorf("inconsistent host for %q: %q / %q", host, c.host, cfg.Address())
		}
		if _, _, err := c.smtpAuth.Start(&smtp.ServerInfo{Name: want, TLS: true}); err != nil {
			t.Errorf("auth host: %v", err)
		}
	}
}

func TestSMTPCompatibility(t *testing.T) {
	// Reuse Go's localhost test certificate. No external mail service or system CA changes.
	server := httptest.NewTLSServer(nil)
	cert := server.TLS.Certificates[0]
	server.Close()
	ca := filepath.Join(t.TempDir(), "company.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]}), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		mode, auth      string
		startTLS, noTLS bool
		finish          string
	}{
		{"NONE", "", false, false, "quit"},
		{"NONE", "PLAIN", true, false, "quit"},
		{"LOGIN", "LOGIN", true, false, "quit"},
		{"SSL", "PLAIN", false, false, "quit"},
		{"SSL", "PLAIN", false, false, "disconnect"},
		{"SSL", "PLAIN", false, false, "reject"},
		{"LOGIN", "", false, true, "quit"},
		{"NONE", "", false, true, "quit"},
		{"NONE", "PLAIN", false, true, "quit"},
	} {
		t.Run(fmt.Sprintf("%s/%s/requireTLS=%t", tc.mode, tc.auth, tc.noTLS)+"/"+tc.finish, func(t *testing.T) {
			ln, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			cfg := &SMTPConfig{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, Secure: tc.mode, Username: "smtp@example.org", Password: "test-only"}
			if tc.startTLS || tc.mode == "SSL" || (tc.noTLS && tc.mode == "NONE" && tc.auth == "") {
				cfg.CAFile = ca
			}
			client := NewSMTPClient(cfg)
			m := NewMail()
			if err := m.AddSender("文档服务", cfg.Username); err != nil {
				t.Fatal(err)
			}
			if err := m.AddTo("reader+docs@example.org"); err != nil {
				t.Fatal(err)
			}
			m.AddSubject("文档通知")
			m.AddHTML("<p>本地投递测试</p>")
			done := make(chan error, 1)
			go func() {
				conn, err := ln.Accept()
				if err != nil {
					done <- err
					return
				}
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(8 * time.Second))
				done <- receiveSMTP(conn, cert, tc.mode == "SSL", tc.startTLS, tc.noTLS, tc.auth, tc.finish)
			}()
			err = client.Send(m)
			if tc.finish == "reject" {
				var reply *textproto.Error
				if !errors.As(err, &reply) || reply.Code != 550 {
					t.Fatalf("expected DATA rejection, got %v", err)
				}
			} else if tc.noTLS {
				if !errors.Is(err, errStartTLS) {
					t.Fatalf("expected TLS required, got %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if err = <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func receiveSMTP(conn net.Conn, cert tls.Certificate, implicit, upgrade, mustStop bool, auth, finish string) error {
	cfg := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	if implicit {
		conn = tls.Server(conn, cfg)
	}
	wire := textproto.NewConn(conn)
	expect := func(prefix, reply string) error {
		line, err := wire.ReadLine()
		if err != nil {
			return err
		}
		if !strings.HasPrefix(line, prefix) {
			return fmt.Errorf("expected command %s", strings.Split(prefix, " ")[0])
		}
		return wire.PrintfLine("%s", reply)
	}
	if err := wire.PrintfLine("220 local"); err != nil {
		return err
	}
	if upgrade {
		if err := expect("EHLO ", "250-local\r\n250 STARTTLS"); err != nil {
			return err
		}
		if err := expect("STARTTLS", "220 ready"); err != nil {
			return err
		}
		conn = tls.Server(conn, cfg)
		wire = textproto.NewConn(conn)
	}
	reply := "250 local"
	if auth != "" {
		reply = "250-local\r\n250 AUTH " + auth
	}
	if err := expect("EHLO ", reply); err != nil {
		return err
	}
	if mustStop {
		if _, err := wire.ReadLine(); err != io.EOF {
			return errors.New("expected disconnect before submitting credentials or mail")
		}
		return nil
	}
	encode := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	switch auth {
	case "PLAIN":
		if err := expect("AUTH PLAIN "+encode("\x00smtp@example.org\x00test-only"), "235 ok"); err != nil {
			return err
		}
	case "LOGIN":
		if err := expect("AUTH LOGIN "+encode("smtp@example.org"), "334 "+encode("Password: ")); err != nil {
			return err
		}
		if err := expect(encode("test-only"), "235 ok"); err != nil {
			return err
		}
	}
	if err := expect("MAIL FROM:<smtp@example.org>", "250 ok"); err != nil {
		return err
	}
	if err := expect("RCPT TO:<reader+docs@example.org>", "250 ok"); err != nil {
		return err
	}
	if err := expect("DATA", "354 continue"); err != nil {
		return err
	}
	raw, err := wire.ReadDotBytes()
	if err != nil {
		return err
	}
	msg, err := netmail.ReadMessage(bufio.NewReader(bytes.NewReader(raw)))
	if err != nil {
		return err
	}
	from, err := msg.Header.AddressList("From")
	if err != nil || len(from) != 1 || from[0].Name != "文档服务" || from[0].Address != "smtp@example.org" {
		return errors.New("wrong From")
	}
	to, err := msg.Header.AddressList("To")
	if err != nil || len(to) != 1 || to[0].Address != "reader+docs@example.org" {
		return errors.New("wrong To")
	}
	body, err := io.ReadAll(msg.Body)
	if err != nil || !strings.Contains(string(body), "本地投递测试") || msg.Header.Get("Subject") != "文档通知" {
		return errors.New("wrong subject or message body")
	}
	if finish == "reject" {
		return wire.PrintfLine("550 rejected")
	}
	if finish == "disconnect" {
		return wire.PrintfLine("250 accepted")
	}
	if err := wire.PrintfLine("250 accepted"); err != nil {
		return err
	}
	return expect("QUIT", "221 bye")
}

func TestSMTPDiagnostics(t *testing.T) {
	path := filepath.Join(t.TempDir(), "example.pem")
	c := SMTPClient{caFile: path}
	for _, invalid := range []bool{false, true} {
		if invalid {
			if err := os.WriteFile(path, []byte("bad certificate"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := c.tlsConfig(); !errors.Is(err, errCAFile) || !strings.Contains(DeliveryFailure(err), "smtp_ca_file") {
			t.Fatal("missing or invalid CA was not reported")
		}
	}
	reply := &textproto.Error{Code: 535, Msg: "test-only smtp@example.org"}
	got := DeliveryFailure(reply)
	if !strings.Contains(got, "535") || strings.Contains(got, "test-only") || strings.Contains(got, "@") {
		t.Fatal("unsafe SMTP diagnostic")
	}
}
