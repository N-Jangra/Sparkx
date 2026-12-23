package identity

import (
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestPinningAndClientCert(t *testing.T) {
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, FromRequest(r))
	}))
	server.TLS = &tls.Config{}
	server.StartTLS()
	defer server.Close()
	RequestPeerCerts(server.TLS)
	// Any certificate will do as this client's own identity.
	own := server.TLS.Certificates[0]
	want := Of(own)

	get := func(config *tls.Config) (string, error) {
		client := &http.Client{Transport: &http.Transport{TLSClientConfig: config}}
		resp, err := client.Get(server.URL)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		return string(body), err
	}
	if got, err := get(ClientConfig(own, want)); err != nil || got != want {
		t.Fatalf("device: got %q, %v", got, err)
	}
	if _, err := get(ClientConfig(own, Fingerprint([]byte("someone else")))); err == nil {
		t.Fatal("accepted the wrong key")
	}
	if got, err := get(&tls.Config{InsecureSkipVerify: true, Certificates: []tls.Certificate{own}}); err != nil || got != "" {
		t.Fatalf("a browser must not be asked for a certificate: %q, %v", got, err)
	}
}

func TestStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "known.json")
	s := NewStore(path)
	if got := s.Status("aa", "Phone"); got != New {
		t.Fatal(got)
	}
	if err := s.Trust("aa", "Phone"); err != nil {
		t.Fatal(err)
	}
	s = NewStore(path)
	if s.Status("aa", "Phone") != Trusted || s.Status("bb", "phone") != Changed || s.Status("", "x") != New {
		t.Fatal("wrong status after reload")
	}
	if Code("0123456789abcdef00") != "0123-4567-89AB-CDEF" {
		t.Fatal(Code("0123456789abcdef00"))
	}
}
