package web

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Many small files and one large one, sent compressed, must all arrive intact.
func TestPipelinedCompressedUpload(t *testing.T) {
	h, hub := newTestHandler()
	go hub.Run()
	dir := t.TempDir()
	h.SetSink(DirSink{Dir: func() string { return dir }}, dir)
	h.SetAutoAccept(true)

	want := map[string][]byte{}
	for i := range 200 {
		want[fmt.Sprintf("d/f%d.txt", i)] = bytes.Repeat([]byte{byte(i)}, 100+i)
	}
	big := make([]byte, 3*pipelineFileLimit+17)
	_, _ = rand.Read(big)
	want["d/big.bin"] = big

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	xfer := &WebTransfer{ID: "p1", Status: "accepted", CreatedAt: time.Now()}
	for name, data := range want {
		part, _ := mw.CreateFormFile("files", name)
		_, _ = part.Write(data)
		xfer.Files = append(xfer.Files, TransferFile{Name: name, Size: int64(len(data))})
	}
	_ = mw.Close()
	hub.CreateTransfer(xfer)

	req := httptest.NewRequest(http.MethodPost, "/api/upload/p1", gzipStream(&body))
	req.SetPathValue("transferID", "p1")
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Content-Encoding", "gzip")
	rr := httptest.NewRecorder()
	h.handleUpload(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rr.Code, rr.Body)
	}
	for name, data := range want {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || !bytes.Equal(got, data) {
			t.Fatalf("%s: wrong content (%v)", name, err)
		}
	}
}
