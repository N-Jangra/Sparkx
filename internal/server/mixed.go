package server

import (
	"bufio"
	"crypto/tls"
	"net"
	"net/http"
	"time"
)

// mixedListener accepts TLS and plain HTTP on one port, telling them apart by
// the first byte (a TLS handshake record starts with 0x16).
type mixedListener struct {
	net.Listener
	config *tls.Config
	conns  chan net.Conn
	errs   chan error
}

func newMixedListener(inner net.Listener, config *tls.Config) *mixedListener {
	config = config.Clone()
	config.NextProtos = []string{"http/1.1"} // peer handshakes keep GetConfigForClient
	l := &mixedListener{Listener: inner, config: config, conns: make(chan net.Conn), errs: make(chan error, 1)}
	go func() {
		for {
			c, err := inner.Accept()
			if err != nil {
				l.errs <- err
				return
			}
			go l.sniff(c) // a silent client must not block other connections
		}
	}()
	return l
}

func (l *mixedListener) sniff(c net.Conn) {
	r := bufio.NewReader(c)
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	first, err := r.Peek(1)
	_ = c.SetReadDeadline(time.Time{})
	if err != nil {
		c.Close()
		return
	}
	var conn net.Conn = peekedConn{c, r}
	if first[0] == 0x16 {
		conn = tls.Server(conn, l.config)
	}
	l.conns <- conn
}

func (l *mixedListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case err := <-l.errs:
		l.errs <- err
		return nil, err
	}
}

type peekedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c peekedConn) Read(p []byte) (int, error) { return c.r.Read(p) }

// requireTLSFromNetwork redirects unencrypted requests that did not come from
// this machine.
func requireTLSFromNetwork(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(host)
		if r.TLS == nil && (err != nil || ip == nil || !ip.IsLoopback()) {
			http.Redirect(w, r, "https://"+r.Host+r.URL.RequestURI(), http.StatusPermanentRedirect)
			return
		}
		next.ServeHTTP(w, r)
	})
}
