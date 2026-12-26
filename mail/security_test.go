package mail

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http/httptest"
	netmail "net/mail"
	"strings"
	"testing"
	"time"
)

func TestAddressHeaders(t *testing.T) {
	m := NewMail()
	if err := m.AddFrom("文档服务 <sender@example.org>"); err != nil {
		t.Fatal(err)
	}
	for _, addr := range []string{"first@example.org", "读者 <reader+docs@example.org>"} {
		if err := m.AddTo(addr); err != nil {
			t.Fatal(err)
		}
	}
	from, to, err := m.addressHeaders()
	if err != nil {
		t.Fatal(err)
	}
	if sender, err := netmail.ParseAddress(from); err != nil || sender.Name != "文档服务" {
		t.Fatal(from, err)
	}
	parsed, err := netmail.ParseAddressList(to)
	if err != nil || len(parsed) != 2 || parsed[0].Name != "" || parsed[1].Name != "读者" {
		t.Fatal(to, err)
	}
	for _, s := range []string{"user@example.org\n", "one@example.org,two@example.org", "=?UTF-8?Q?name=0D=0A?= <user@example.org>"} {
		if m.AddTo(s) == nil || m.AddFrom(s) == nil || m.AddBCC(s) == nil {
			t.Fatal("accepted invalid mailbox")
		}
	}
	for _, secure := range []string{"NONE", "SSL", "TLS"} {
		c := SMTPClient{secure: secure}
		for _, mutate := range []func(*Mail){
			func(m *Mail) { m.SetTos([]string{"bad\r\n@example.org"}) },
			func(m *Mail) { m.ToName = []string{"bad\nname"} },
			func(m *Mail) { m.Subject = "bad\rsubject" },
			func(m *Mail) { m.Headers = "bad\nheader" },
			func(m *Mail) { m.Bcc = []string{"bad\naddress"} },
		} {
			bad := m
			mutate(&bad)
			if err := c.Send(bad); !errors.Is(err, errInvalidHeader) {
				t.Fatalf("%s: %v", secure, err)
			}
		}
	}
}

func TestSMTPServerIdentity(t *testing.T) {
	server := httptest.NewTLSServer(nil)
	defer server.Close()
	addr := server.Listener.Addr().String()
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	c := SMTPClient{host: host, port: port, secure: "SSL"}
	m := Mail{From: "sender@example.org", To: []string{"reader@example.org"}}
	var verify *tls.CertificateVerificationError
	if err := c.Send(m); !errors.As(err, &verify) {
		t.Fatalf("expected untrusted cert failure, got %v", err)
	}
	for _, mode := range []string{"trusted", "expired", "wrong-host"} {
		cfg, err := c.tlsConfig()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.ServerName != host || cfg.InsecureSkipVerify {
			t.Fatal("missing server identity")
		}
		cfg.RootCAs = x509.NewCertPool()
		cfg.RootCAs.AddCert(server.Certificate())
		if mode == "expired" {
			cfg.Time = func() time.Time { return server.Certificate().NotAfter.Add(time.Hour) }
		}
		if mode == "wrong-host" {
			cfg.ServerName = "other.invalid"
		}
		conn, err := tls.Dial("tcp", addr, cfg)
		if err == nil {
			conn.Close()
		}
		if mode == "trusted" && err != nil {
			t.Fatal(err)
		}
		if mode != "trusted" && !errors.As(err, &verify) {
			t.Fatal(mode, err)
		}
		if mode == "wrong-host" && !strings.Contains(err.Error(), "other.invalid") {
			t.Fatal(err)
		}
	}
}
