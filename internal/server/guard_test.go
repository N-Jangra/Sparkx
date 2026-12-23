package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGuard(t *testing.T) {
	ok := guard(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for _, c := range []struct {
		name, remote, host, origin string
		want                       int
	}{
		{"own page", "127.0.0.1:1", "127.0.0.1:53317", "http://127.0.0.1:53317", 200},
		{"browser guest", "192.168.1.9:1", "192.168.1.6:53317", "https://192.168.1.6:53317", 200},
		{"device relay", "192.168.1.9:1", "192.168.1.6:53317", "", 200},
		{"other website", "127.0.0.1:1", "127.0.0.1:53317", "https://evil.example", 403},
		{"dns rebinding", "127.0.0.1:1", "evil.example:53317", "http://evil.example:53317", 403},
	} {
		r := httptest.NewRequest(http.MethodPost, "/api/x", nil)
		r.RemoteAddr, r.Host = c.remote, c.host
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		w := httptest.NewRecorder()
		ok.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%s: got %d, want %d", c.name, w.Code, c.want)
		}
	}
}

// hostRequest is a request made on the machine running SparkX.
func hostRequest(method, target string, body io.Reader) *http.Request {
	r := httptest.NewRequest(method, target, body)
	r.RemoteAddr = "127.0.0.1:1"
	return r
}
