package requests

import (
	"bufio"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Check the actual address selected by the dialer, including after DNS resolution.
func checkImageAddress(_, address string, _ syscall.RawConn) error {
	addr, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	ip := addr.Addr().Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.Zone() != "" ||
		netip.MustParsePrefix("100.64.0.0/10").Contains(ip) ||
		netip.MustParsePrefix("0.0.0.0/8").Contains(ip) ||
		netip.MustParsePrefix("240.0.0.0/4").Contains(ip) ||
		netip.MustParsePrefix("64:ff9b::/96").Contains(ip) {
		return errors.New("image address is not public")
	}
	return nil
}

var imageClient = &http.Client{
	Timeout:       15 * time.Second,
	Transport:     &http.Transport{DialContext: (&net.Dialer{Control: checkImageAddress}).DialContext, IdleConnTimeout: 30 * time.Second},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// DownloadImage stores only a bounded raster image, using a server-generated filename.
func DownloadImage(src, dir string) (string, error) {
	req, err := http.NewRequest(http.MethodGet, src, nil)
	if err != nil || req.URL.User != nil || req.URL.Hostname() == "" || (req.URL.Scheme != "http" && req.URL.Scheme != "https") {
		return "", os.ErrInvalid
	}
	resp, err := imageClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	const limit = 32 << 20
	if resp.StatusCode != http.StatusOK || resp.ContentLength > limit {
		return "", os.ErrInvalid
	}
	reader := bufio.NewReader(resp.Body)
	head, err := reader.Peek(512)
	if err != nil && err != io.EOF {
		return "", err
	}
	ext := map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp", "image/bmp": ".bmp"}[http.DetectContentType(head)]
	if ext == "" {
		return "", os.ErrInvalid
	}
	path := filepath.Join(dir, fmt.Sprintf("%x%s", sha256.Sum256([]byte(src)), ext))
	out, err := os.Create(path)
	if err != nil {
		return "", err
	}
	n, err := io.Copy(out, io.LimitReader(reader, limit+1))
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if n > limit {
		err = os.ErrInvalid
	}
	if err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}
