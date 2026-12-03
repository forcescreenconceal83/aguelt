// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package pairing

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

var loopback = netip.MustParsePrefix("127.0.0.1/8")

func localServer(t *testing.T) *Server {
	t.Helper()
	s, err := start(t.Context(), loopback, lifetime)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func await(t *testing.T, s *Server) Result {
	t.Helper()
	select {
	case r := <-s.Result():
		return r
	case <-time.After(3 * time.Second):
		t.Fatal("listener did not stop")
	}
	return Result{}
}

func checkClosed(t *testing.T, s *Server) {
	t.Helper()
	s.Close()
	if s.Approve() {
		t.Fatal("server approved after teardown")
	}
	select {
	case <-s.Result():
		t.Fatal("second result")
	default:
	}
	if conn, err := net.DialTimeout("tcp4", s.host, time.Second); err == nil {
		conn.Close()
		t.Fatal("listener still open")
	}
}

func TestPhoneHandoff(t *testing.T) {
	s := localServer(t)
	u, err := url.Parse(s.URL)
	if err != nil || u.Scheme != "https" || u.Host != s.host || u.Path != "/" || u.RawQuery != "" || u.Fragment != s.nonce {
		t.Fatal("invalid pairing URL")
	}
	raw, err := base64.RawURLEncoding.DecodeString(u.Fragment)
	if err != nil || len(raw) < 24 || len(s.Code) != 6 || strings.Trim(s.Code, "0123456789") != "" {
		t.Fatal("invalid QR ticket or comparison code")
	}
	// The test phone trusts only the leaf delivered out of band by this console.
	leaf, err := x509.ParseCertificate(s.http.TLSConfig.Certificates[0].Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	if leaf.NotAfter.After(s.Expires) || leaf.NotAfter.Before(s.Expires.Add(-time.Second)) {
		t.Fatal("certificate not scoped to the pairing session")
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	c := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}
	t.Cleanup(c.CloseIdleConnections)
	resp, err := c.Get("https://" + s.host + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != 200 || string(body) != page || strings.Contains(string(body), s.nonce) {
		t.Fatal("invalid phone page")
	}
	if s.Fingerprint != fmt.Sprintf("%X", sha256.Sum256(resp.TLS.PeerCertificates[0].Raw)) {
		t.Fatal("displayed fingerprint differs from TLS certificate")
	}
	csp := resp.Header.Get("Content-Security-Policy")
	if resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("Referrer-Policy") != "no-referrer" ||
		!strings.Contains(csp, "script-src 'sha256-") || !strings.Contains(csp, "frame-ancestors 'none'") || strings.Count(page, "<script>") != 1 {
		t.Fatal("incomplete page security policy")
	}
	post := func(path, data string, want int) string {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), "POST", "https://"+s.host+path, strings.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Finambernic", u.Fragment)
		req.Header.Set("Origin", "https://"+s.host)
		req.Header.Set("Content-Type", "text/plain;charset=UTF-8")
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		out, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != want || (data != "" && strings.Contains(string(out), data)) {
			t.Fatalf("%s: status=%d want=%d or invalid body", path, res.StatusCode, want)
		}
		return string(out)
	}

	if s.Approve() {
		t.Fatal("approved without a phone")
	}
	post("/status", "", 403)
	post("/key", "test-only", 403)
	if post("/pair", "", 200) != "{\"code\":\""+s.Code+"\"}" {
		t.Fatal("codes differ")
	}
	select {
	case <-s.Ready():
	default:
		t.Fatal("console missed phone")
	}
	post("/pair", "", 409)
	if post("/status", "", 200) != "{\"approved\":false}" {
		t.Fatal("approved before console input")
	}
	post("/key", "test-only", 403)
	if !s.Approve() || post("/status", "", 200) != "{\"approved\":true}" {
		t.Fatal("approval missing")
	}
	post("/key", "test-only", 204)
	if r := await(t, s); r.Secret != "test-only" || r.Err != nil {
		t.Fatal("wrong result")
	}
	checkClosed(t, s)
}

func phoneRequest(s *Server, path, data string) *http.Request {
	req := httptest.NewRequest("POST", "https://"+s.host+path, strings.NewReader(data))
	req.RequestURI = path
	req.RemoteAddr = "127.0.0.1:56789"
	req.Header.Set("Origin", "https://"+s.host)
	req.Header.Set("X-Finambernic", s.nonce)
	req.Header.Set("Content-Type", "text/plain")
	return req
}

func serve(s *Server, r *http.Request) int {
	w := httptest.NewRecorder()
	s.serve(w, r)
	return w.Code
}

func TestRequireLocalOriginAndTicket(t *testing.T) {
	s := localServer(t)
	for _, change := range []func(*http.Request){
		func(r *http.Request) { r.Host = "untrusted.example" },
		func(r *http.Request) { r.TLS = nil },
		func(r *http.Request) { r.RemoteAddr = "192.168.3.8:90" },
		func(r *http.Request) { r.RemoteAddr = "203.0.113.1:90"; r.Header.Set("X-Forwarded-For", "127.0.0.1") },
		func(r *http.Request) { r.Header.Del("X-Finambernic") },
		func(r *http.Request) { r.Header.Set("X-Finambernic", s.Code) },
		func(r *http.Request) { r.Header.Add("X-Finambernic", "another") },
		func(r *http.Request) { r.Header.Del("Origin") },
		func(r *http.Request) { r.Header.Set("Origin", "null") },
		func(r *http.Request) { r.Header.Add("Origin", "https://untrusted.example") },
		func(r *http.Request) { r.Header.Set("Origin", "http://"+s.host) },
	} {
		req := phoneRequest(s, "/pair", "")
		change(req)
		if serve(s, req) != 403 {
			t.Fatal("accepted unauthenticated request")
		}
	}
	if s.Approve() {
		t.Fatal("unauthenticated phone could ask for a key")
	}
	if serve(s, phoneRequest(s, "/pair?key=invalid", "")) != 404 {
		t.Fatal("unexpected route")
	}
	if serve(s, phoneRequest(s, "/pair", "")) != 200 || !s.Approve() {
		t.Fatal("valid phone rejected")
	}
	for _, path := range []string{"/key", "/status"} {
		req := phoneRequest(s, path, "")
		req.RemoteAddr = "127.0.0.2:56789"
		if serve(s, req) != 403 {
			t.Fatal("different phone could reuse QR ticket")
		}
	}
}

func TestBadInputAndSingleUse(t *testing.T) {
	s := localServer(t)
	if serve(s, phoneRequest(s, "/pair", "")) != 200 || !s.Approve() {
		t.Fatal("pairing failed")
	}
	for _, bad := range []string{"", " ", "ab cd", "\t", "a\r\nb", "a\x00b", "a\x7fb", "я"} {
		if serve(s, phoneRequest(s, "/key", bad)) != 400 {
			t.Fatal("invalid key accepted")
		}
	}
	if serve(s, phoneRequest(s, "/key", strings.Repeat("x", 4097))) != 413 {
		t.Fatal("oversized key accepted")
	}
	wrongType := phoneRequest(s, "/key", "synthetic")
	wrongType.Header.Set("Content-Type", "application/json")
	if serve(s, wrongType) != 415 {
		t.Fatal("invalid media type")
	}
	var jobs sync.WaitGroup
	results := make(chan int, 2)
	for range 2 {
		jobs.Go(func() { results <- serve(s, phoneRequest(s, "/key", strings.Repeat("x", 4096))) })
	}
	jobs.Wait()
	first, second := <-results, <-results
	if (first == 204) == (second == 204) {
		t.Fatal("expected exactly one accepted submission")
	}
	if r := await(t, s); r.Err != nil || len(r.Secret) != 4096 {
		t.Fatal("missing result")
	}
	checkClosed(t, s)
}

func TestCancelExpiryAndFreshCredentials(t *testing.T) {
	a, b := localServer(t), localServer(t)
	if a.nonce == b.nonce || a.Fingerprint == b.Fingerprint {
		t.Fatal("reused session credentials")
	}
	a.Close()
	if r := await(t, a); !errors.Is(r.Err, context.Canceled) || r.Secret != "" {
		t.Fatal("close did not invalidate session")
	}
	checkClosed(t, a)
	ctx, cancel := context.WithCancel(t.Context())
	c, err := start(ctx, loopback, lifetime)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	if r := await(t, c); !errors.Is(r.Err, context.Canceled) || r.Secret != "" {
		t.Fatal("cancel failed")
	}
	checkClosed(t, c)
	if _, err := start(ctx, loopback, lifetime); !errors.Is(err, context.Canceled) {
		t.Fatal("started aborted session")
	}
	expired, err := start(t.Context(), loopback, 10*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if r := await(t, expired); !errors.Is(r.Err, context.DeadlineExceeded) || r.Secret != "" {
		t.Fatal("expired session accepted")
	}
	checkClosed(t, expired)
}

func TestRejectNonLANAndLimitBursts(t *testing.T) {
	for _, addr := range []string{"0.0.0.0/0", "203.0.113.2/24", "::/0", "169.254.1.1/16"} {
		if s, err := start(t.Context(), netip.MustParsePrefix(addr), lifetime); err == nil {
			s.Close()
			t.Fatal("unexpected binding")
		}
	}
	s := localServer(t)
	for range 16 {
		s.allowRequest()
	}
	if serve(s, phoneRequest(s, "/pair", "")) != 429 {
		t.Fatal("no burst limit")
	}
}
