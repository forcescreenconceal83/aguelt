// Package pairing receives one Finam secret from a nearby phone.
// The user must verify the TLS certificate fingerprint on the console before
// authorizing the phone. The short comparison code alone cannot authenticate
// the web page to a browser.
package pairing

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

const lifetime = 5 * time.Minute

type Result struct {
	Secret string
	Err    error
}

// Server is a one-shot handoff. Its public fields are read-only and are
// intended for the console display only. Do not log the URL or the result.
type Server struct {
	URL, Fingerprint, Code string
	Expires                time.Time

	ctx         context.Context
	cancel      context.CancelFunc
	listener    net.Listener
	http        *http.Server
	subnet      netip.Prefix
	host, nonce string
	ready       chan struct{}
	result      chan Result
	once        sync.Once

	mu             sync.Mutex
	peer           netip.Addr
	approved, used bool
	window         time.Time
	requests       int
}

// Start listens on a single private LAN address. It makes no outbound
// connections. The listener and certificate live for at most five minutes.
func Start(ctx context.Context) (*Server, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var candidate netip.Prefix
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			prefix, err := netip.ParsePrefix(addr.String())
			if err != nil || !prefix.Addr().Is4() || !prefix.Addr().IsPrivate() {
				continue
			}
			if !candidate.IsValid() {
				candidate = prefix
			}
			name := strings.ToLower(iface.Name)
			if strings.HasPrefix(name, "wl") || strings.Contains(name, "wi-fi") || strings.Contains(name, "wifi") {
				return start(ctx, prefix, lifetime)
			}
		}
	}
	if !candidate.IsValid() {
		return nil, errors.New("no private IPv4 interface")
	}
	return start(ctx, candidate, lifetime)
}

func start(parent context.Context, subnet netip.Prefix, ttl time.Duration) (*Server, error) {
	if err := parent.Err(); err != nil {
		return nil, err
	}
	ip := subnet.Addr()
	if !ip.Is4() || !(ip.IsPrivate() || ip.IsLoopback()) {
		return nil, errors.New("not a LAN address")
	}
	expires := time.Now().Add(ttl)
	cert, err := certificate(ip, expires)
	if err != nil {
		return nil, err
	}
	code, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return nil, err
	}
	var token [24]byte
	rand.Read(token[:])
	nonce := base64.RawURLEncoding.EncodeToString(token[:])
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: ip.AsSlice()})
	if err != nil {
		return nil, err
	}

	host := ln.Addr().String()
	ctx, cancel := context.WithDeadline(parent, expires)
	s := &Server{
		URL:         "https://" + host + "/#" + nonce,
		Fingerprint: fmt.Sprintf("%X", sha256.Sum256(cert.Certificate[0])),
		Code:        fmt.Sprintf("%06d", code.Int64()),
		Expires:     expires,
		ctx:         ctx,
		cancel:      cancel,
		listener:    ln,
		subnet:      subnet.Masked(),
		host:        host,
		nonce:       nonce,
		ready:       make(chan struct{}),
		result:      make(chan Result, 1),
	}
	s.http = &http.Server{
		Handler:           http.HandlerFunc(s.serve),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       15 * time.Second,
		MaxHeaderBytes:    8192,
		ErrorLog:          log.New(io.Discard, "", 0),
		TLSConfig: &tls.Config{
			MinVersion:             tls.VersionTLS12,
			Certificates:           []tls.Certificate{cert},
			SessionTicketsDisabled: true,
		},
	}
	secure := tls.NewListener(ln, s.http.TLSConfig)
	context.AfterFunc(ctx, func() { s.finish(Result{Err: ctx.Err()}) })
	go func() {
		err := s.http.Serve(secure)
		if !errors.Is(err, http.ErrServerClosed) {
			s.finish(Result{Err: err})
		}
	}()
	return s, nil
}

func certificate(ip netip.Addr, expires time.Time) (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	leaf := &x509.Certificate{
		IPAddresses: []net.IP{ip.AsSlice()},
		NotBefore:   time.Now().Add(-time.Minute),
		NotAfter:    expires,
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, leaf, leaf, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}

// Ready closes when a phone has completed the first authenticated POST.
func (s *Server) Ready() <-chan struct{} { return s.ready }

// Approve is called by the console after the user checks the phone.
func (s *Server) Approve() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.peer.IsValid() || s.ctx.Err() != nil || s.used {
		return false
	}
	s.approved = true
	return true
}

// Result delivers exactly one result, including expiry or cancellation.
func (s *Server) Result() <-chan Result { return s.result }

func (s *Server) Close() { s.finish(Result{Err: context.Canceled}) }

func (s *Server) finish(r Result) {
	s.once.Do(func() {
		if err := s.ctx.Err(); err != nil {
			r = Result{Err: err}
		}
		s.cancel()
		// Also close ln if Close was called before Serve registered it.
		s.listener.Close()
		s.http.Close()
		s.result <- r
	})
}
