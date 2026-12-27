package models

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestResetEligibility(t *testing.T) {
	now := time.Now()
	m := MemberToken{Token: "one", Email: "user@example.org", SendTime: now}
	if !m.CanReset("one", m.Email, 30, now.Add(time.Minute)) || m.CanReset("one", m.Email, 30, now.Add(30*time.Minute)) ||
		m.CanReset("wrong", m.Email, 30, now) || m.CanReset("one", "other@example.org", 30, now) || m.CanReset("one", m.Email, 30, now.Add(-time.Second)) {
		t.Fatal("invalid reset window or account check")
	}
	m.IsValid = true
	if m.CanReset("one", m.Email, 30, now) {
		t.Fatal("consumed token accepted")
	}
}

func TestHTTPLoginCompatibility(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
			return
		}
		sn := r.PostForm.Get("sn")
		r.PostForm.Del("sn")
		sum := md5.Sum([]byte(r.PostForm.Encode() + "legacy-secret"))
		if hex.EncodeToString(sum[:]) != sn {
			t.Error("legacy signature changed")
		}
		switch r.URL.Path {
		case "/ok":
			w.Write([]byte("{\"errcode\":200,\"avater\":\"old.png\"}"))
		case "/redirect":
			http.Redirect(w, r, "/ok", 307)
		case "/invalid":
			w.Write([]byte("{\"errcode\":\"200\"}"))
		case "/large":
			w.Write([]byte("{\"errcode\":200}" + strings.Repeat(" ", 1<<20)))
		default:
			w.WriteHeader(500)
			w.Write([]byte("{\"errcode\":200}"))
		}
	}))
	defer server.Close()
	for _, path := range []string{"/ok", "/redirect", "/invalid", "/large", "/error"} {
		result, err := requestLogin(server.URL+path, "legacy", "legacy-secret", "test", "user password")
		if path == "/ok" {
			if err != nil || result.LegacyAvatar != "old.png" {
				t.Fatal(err)
			}
		} else if err == nil {
			t.Fatal(path)
		}
	}
	for _, mode := range []string{"hmac-sha256", "unknown"} {
		if _, err := requestLogin(server.URL+"/ok", mode, "secret", "test", "pass"); err != ErrMemberAuthMethodInvalid {
			t.Fatal(mode, err)
		}
	}
}

func TestLegacyLoginRequests(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Cache-Control") != "no-store" || r.URL.RawQuery != "tenant=docs" {
			t.Errorf("unexpected login request method, cache policy or query")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if err := r.ParseForm(); err != nil {
			t.Error(err)
			return
		}
		name := r.PostForm.Get("account")
		sn := r.PostForm.Get("sn")
		r.PostForm.Del("sn")
		sum := md5.Sum([]byte(r.PostForm.Encode() + "legacy-secret"))
		if sn != hex.EncodeToString(sum[:]) || r.PostForm.Get("password") != name+" 中文&+" {
			t.Error("request identity or signature mismatch")
		}
		fmt.Fprintf(w, `{"errcode":200,"real_name":%q}`, name)
	}))
	defer server.Close()
	for _, secret := range []string{"", "  "} {
		if _, err := requestLogin(server.URL, "legacy", secret, "test", "pass"); err != ErrMemberAuthMethodInvalid {
			t.Errorf("empty shared secret: %v", err)
		}
	}
	for _, key := range []string{"account", "password", "time", "sn"} {
		if _, err := requestLogin(server.URL+"?"+key+"=other", "legacy", "legacy-secret", "test", "pass"); err != ErrMemberAuthMethodInvalid {
			t.Errorf("conflicting query field %s: %v", key, err)
		}
	}
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			account := fmt.Sprintf("user%d", i)
			result, err := requestLogin(server.URL+"?tenant=docs", "legacy", "legacy-secret", account, account+" 中文&+")
			if err != nil || result.RealName != account {
				t.Errorf("login response mismatch for %s: %v", account, err)
			}
		})
	}
	wg.Wait()
}

func TestSignedLogin(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
			return
		}
		sn := r.PostForm.Get("sn")
		r.PostForm.Del("sn")
		mac := hmac.New(sha256.New, []byte("test-secret"))
		mac.Write([]byte(r.PostForm.Encode()))
		if sn != hex.EncodeToString(mac.Sum(nil)) || r.PostForm.Get("password") != "中文 &+" {
			t.Error("incorrect signature")
		}
		w.Write([]byte("{\"errcode\":200}"))
	}))
	defer server.Close()
	previous := http.DefaultTransport
	http.DefaultTransport = server.Client().Transport
	defer func() { http.DefaultTransport = previous }()
	if _, err := requestLogin(server.URL, "hmac-sha256", "test-secret", "tester", "中文 &+"); err != nil {
		t.Fatal(err)
	}
	if _, err := requestLogin(server.URL, "hmac-sha256", "", "tester", "pass"); err == nil {
		t.Fatal("missing secret accepted")
	}
}

func TestCanChangePassword(t *testing.T) {
	for _, item := range []struct {
		method, digest string
		want           bool
	}{
		{"local", "digest", true}, {"local", "", false}, {"http", "legacy", false}, {"ldap", "", false},
	} {
		m := Member{AuthMethod: item.method, Password: item.digest}
		if m.CanChangePassword() != item.want {
			t.Errorf("wrong password form for %s", item.method)
		}
	}
}
