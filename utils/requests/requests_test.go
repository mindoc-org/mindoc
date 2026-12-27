package requests

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestImageAddress(t *testing.T) {
	for _, address := range []string{"127.0.0.1:80", "[::1]:80", "10.0.0.1:443", "[::ffff:192.168.1.1]:8080", "169.254.1.1:80", "[fd00::1]:80", "100.64.0.1:80"} {
		if checkImageAddress("", address, nil) == nil {
			t.Error(address)
		}
	}
	if checkImageAddress("", "93.184.216.34:443", nil) != nil {
		t.Error("public address rejected")
	}
	var called atomic.Bool
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called.Store(true) }))
	defer s.Close()
	if _, err := DownloadImage(s.URL, t.TempDir()); err == nil || called.Load() {
		t.Fatal("local request should not be sent")
	}
}
