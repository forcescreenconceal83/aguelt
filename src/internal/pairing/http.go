// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package pairing

import (
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

//go:embed phone.html
var page string

// Hash only the embedded script. HTML parsers normalize CRLF on Windows.
var policy = func() string {
	_, rest, _ := strings.Cut(strings.ReplaceAll(page, "\r\n", "\n"), "<script>")
	script, _, _ := strings.Cut(rest, "</script>")
	digest := sha256.Sum256([]byte(script))
	return "default-src 'none'; script-src 'sha256-" + base64.StdEncoding.EncodeToString(digest[:]) +
		"'; style-src 'unsafe-inline'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
}()

func (s *Server) allowRequest() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if now.Sub(s.window) >= time.Second {
		s.window = now
		s.requests = 0
	}
	s.requests++
	return s.requests <= 16
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", policy)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	ip := peer.Addr()
	if err != nil || !s.subnet.Contains(ip) || !(ip.IsPrivate() || ip.IsLoopback()) ||
		r.TLS == nil || r.Host != s.host || s.ctx.Err() != nil {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if !s.allowRequest() {
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	if r.Method == http.MethodGet && r.RequestURI == "/" {
		h.Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, page)
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	key := r.Header.Values("X-Finambernic")
	origin := r.Header.Values("Origin")
	if len(origin) != 1 || origin[0] != "https://"+s.host || len(key) != 1 ||
		subtle.ConstantTimeCompare([]byte(key[0]), []byte(s.nonce)) != 1 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	h.Set("Content-Type", "application/json")
	switch r.RequestURI {
	case "/pair":
		if r.ContentLength != 0 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if !s.claim(ip) {
			w.WriteHeader(http.StatusConflict)
			return
		}
		io.WriteString(w, "{\"code\":\""+s.Code+"\"}")
	case "/status":
		if r.ContentLength != 0 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		paired, approved := s.access(ip, false)
		if !paired {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if approved {
			io.WriteString(w, "{\"approved\":true}")
		} else {
			io.WriteString(w, "{\"approved\":false}")
		}
	case "/key":
		s.receive(w, r, ip)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// A QR may be redeemed by one phone only. Neither forwarded headers nor
// possession of the short comparison code authorize a submission.
func (s *Server) claim(ip netip.Addr) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.peer.IsValid() || s.ctx.Err() != nil {
		return false
	}
	s.peer = ip
	close(s.ready)
	return true
}

func (s *Server) access(ip netip.Addr, consume bool) (paired, approved bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	paired = s.peer == ip && !s.used && s.ctx.Err() == nil
	approved = paired && s.approved
	if approved && consume {
		s.used = true
	}
	return
}

func (s *Server) receive(w http.ResponseWriter, r *http.Request, ip netip.Addr) {
	if _, allowed := s.access(ip, false); !allowed {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "text/plain" || r.Header.Get("Content-Encoding") != "" {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		return
	}
	const limit = 4096
	data, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	defer clear(data)
	if len(data) > limit {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return
	}
	if err != nil || len(data) == 0 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	for _, c := range data {
		if c < 33 || c > 126 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
	}
	// A second request could have arrived while we read the body.
	if _, allowed := s.access(ip, true); !allowed {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	w.Header().Set("Connection", "close")
	w.WriteHeader(http.StatusNoContent)
	if err := http.NewResponseController(w).Flush(); err != nil {
		s.finish(Result{Err: errors.New("pairing response failed")})
		return
	}
	s.finish(Result{Secret: string(data)})
}
