package server

import (
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"testing"
)

func TestMixedListener(t *testing.T) {
	cert, err := loadOrGenerate(t.TempDir()+"/c.pem", t.TempDir()+"/k.pem")
	if err != nil {
		t.Fatal(err)
	}
	inner, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: requireTLSFromNetwork(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil {
			io.WriteString(w, "tls")
		} else {
			io.WriteString(w, "plain")
		}
	}))}
	go srv.Serve(newMixedListener(inner, &tls.Config{Certificates: []tls.Certificate{cert}}))
	defer srv.Close()

	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	for scheme, want := range map[string]string{"http": "plain", "https": "tls"} {
		resp, err := client.Get(scheme + "://" + inner.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(body) != want {
			t.Errorf("%s: got %q, want %q", scheme, body, want)
		}
	}
}

func TestPlainHTTPFromNetworkIsRedirected(t *testing.T) {
	h := requireTLSFromNetwork(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("reached handler") }))
	w := &recorder{header: http.Header{}}
	r, _ := http.NewRequest(http.MethodPost, "http://192.0.2.5/api/relay/request", nil)
	r.RemoteAddr = "192.0.2.9:4000"
	h.ServeHTTP(w, r)
	if w.code != http.StatusPermanentRedirect {
		t.Errorf("code = %d", w.code)
	}
}

type recorder struct {
	header http.Header
	code   int
}

func (r *recorder) Header() http.Header         { return r.header }
func (r *recorder) Write(p []byte) (int, error) { return len(p), nil }
func (r *recorder) WriteHeader(c int)           { r.code = c }
