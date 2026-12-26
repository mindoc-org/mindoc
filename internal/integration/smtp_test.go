package integration

import (
	"bytes"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Exercise the actual password-reset endpoint, including its asynchronous SMTP sender.
func TestSMTPPasswordReset(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a local MinDoc server")
	}
	dir := t.TempDir()
	testTLS := httptest.NewTLSServer(nil)
	cert := testTLS.TLS.Certificates[0]
	testTLS.Close()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]})
	check(t, os.WriteFile(filepath.Join(dir, "company.pem"), ca, 0600))
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	check(t, err)
	defer ln.Close()
	host, port, err := net.SplitHostPort(ln.Addr().String())
	check(t, err)
	base, _ := startServer(t, dir, false,
		"MINDOC_ENABLE_MAIL=true", "MINDOC_SMTP_HOST="+host, "MINDOC_SMTP_PORT="+port,
		"MINDOC_SMTP_USER_NAME=sender@example.org", "MINDOC_FORM_USERNAME=文档站",
		"MINDOC_SMTP_PASSWORD=test-only-smtp-password", "MINDOC_MAIL_SECURE=SSL",
		"MINDOC_SMTP_CA_FILE=./company.pem")
	db, err := sql.Open("sqlite3", filepath.Join(dir, "database/mindoc.db")+"?_busy_timeout=5000")
	check(t, err)
	defer db.Close()
	_, err = db.Exec("UPDATE md_members SET email='reader+docs@example.org' WHERE account='admin'")
	check(t, err)

	client := http.Client{Timeout: 10 * time.Second}
	res, err := client.PostForm(base+"/find_password", url.Values{"email": {"reader+docs@example.org"}})
	check(t, err)
	defer res.Body.Close()
	var result struct{ ErrCode *int }
	check(t, json.NewDecoder(res.Body).Decode(&result))
	if result.ErrCode == nil || *result.ErrCode != 0 {
		t.Fatalf("password reset failed: HTTP %d", res.StatusCode)
	}
	check(t, ln.SetDeadline(time.Now().Add(10*time.Second)))
	conn, err := ln.Accept()
	check(t, err)
	defer conn.Close()
	check(t, conn.SetDeadline(time.Now().Add(10*time.Second)))
	wire := textproto.NewConn(tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}))
	check(t, wire.PrintfLine("220 test"))
	expect := func(command, reply string) {
		t.Helper()
		line, err := wire.ReadLine()
		check(t, err)
		if !strings.HasPrefix(line, command) {
			t.Fatalf("expected %s", command)
		}
		check(t, wire.PrintfLine("%s", reply))
	}
	expect("EHLO ", "250 test")
	expect("MAIL FROM:<sender@example.org>", "250 ok")
	expect("RCPT TO:<reader+docs@example.org>", "250 ok")
	expect("DATA", "354 ready")
	raw, err := wire.ReadDotBytes()
	check(t, err)
	check(t, wire.PrintfLine("250 ok"))
	expect("QUIT", "221 bye")
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	check(t, err)
	from, err := msg.Header.AddressList("From")
	check(t, err)
	if len(from) != 1 || from[0].Name != "文档站" || from[0].Address != "sender@example.org" {
		t.Fatal("unexpected sender")
	}
	to, err := msg.Header.AddressList("To")
	check(t, err)
	if len(to) != 1 || to[0].Address != "reader+docs@example.org" {
		t.Fatal("unexpected password reset recipient")
	}
	var tokenEmail string
	check(t, db.QueryRow("SELECT email FROM md_member_token WHERE member_id=1 ORDER BY token_id DESC LIMIT 1").Scan(&tokenEmail))
	if tokenEmail != to[0].Address {
		t.Fatal("reset token and message recipient differ")
	}
	body, err := io.ReadAll(msg.Body)
	check(t, err)
	if !bytes.Contains(body, []byte("token=")) || !bytes.Contains(body, []byte("find_password")) {
		t.Fatal("missing reset link")
	}
	log, err := os.ReadFile(filepath.Join(dir, "test-server.log"))
	check(t, err)
	if bytes.Contains(log, []byte("test-only-smtp-password")) {
		t.Fatal("SMTP credentials were logged")
	}
}
