package web

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
)

const (
	// Files up to this size are buffered and saved in the background.
	pipelineFileLimit = 1 << 20
	// Number of files being saved at once; also bounds buffered memory.
	pipelineWorkers = 8
)

// savePipeline saves small files concurrently while the next ones are still
// arriving. Creating and publishing a file is slow on phone storage, so doing
// that one file at a time dominates transfers of many small files.
type savePipeline struct {
	slots chan struct{}
	wg    sync.WaitGroup
	saved atomic.Int64 // bytes of files that are fully saved
	mu    sync.Mutex
	err   error
}

func newSavePipeline() *savePipeline {
	return &savePipeline{slots: make(chan struct{}, pipelineWorkers)}
}

func (p *savePipeline) failure() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.err
}

// save writes data with create and reports the final location to done. done is
// called with the pipeline lock held, so it may update shared maps.
func (p *savePipeline) save(data []byte, create func() (SinkFile, error), done func(string)) {
	p.slots <- struct{}{}
	p.wg.Add(1)
	go func() {
		defer func() { <-p.slots; p.wg.Done() }()
		location, err := writeAll(data, create)
		p.mu.Lock()
		defer p.mu.Unlock()
		if err != nil {
			if p.err == nil {
				p.err = err
			}
			return
		}
		p.saved.Add(int64(len(data)))
		done(location)
	}()
}

func writeAll(data []byte, create func() (SinkFile, error)) (string, error) {
	f, err := create()
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(f, bytes.NewReader(data)); err != nil {
		f.Abort()
		return "", err
	}
	return f.Commit()
}

// textLike lists the extensions that shrink enough to be worth compressing.
var textLike = map[string]bool{
	".txt": true, ".json": true, ".xml": true, ".html": true, ".css": true, ".js": true, ".csv": true,
	".log": true, ".md": true, ".yaml": true, ".yml": true, ".toml": true, ".go": true, ".py": true,
	".java": true, ".c": true, ".h": true, ".cpp": true, ".rs": true, ".ts": true, ".tsx": true,
	".jsx": true, ".svg": true,
}

// worthCompressing reports whether most of the bytes are in text-like files.
func worthCompressing(files []TransferFile) bool {
	var text, total int64
	for _, f := range files {
		total += f.Size
		if textLike[strings.ToLower(filepath.Ext(f.Name))] {
			text += f.Size
		}
	}
	return total > 0 && text*2 > total
}

// gzipStream compresses src on the fly, for sending over the network.
func gzipStream(src io.Reader) io.ReadCloser {
	pr, pw := io.Pipe()
	go func() {
		// gzip emits many small writes; batch them so that each network write
		// (and TLS record) carries a useful amount of data.
		out := bufio.NewWriterSize(pw, 256<<10)
		gz, _ := gzip.NewWriterLevel(out, gzip.BestSpeed)
		_, err := io.CopyBuffer(gz, src, make([]byte, 256<<10))
		if err == nil {
			err = gz.Close()
		}
		if err == nil {
			err = out.Flush()
		}
		pw.CloseWithError(err)
	}()
	return pr
}

// GzipUpload returns the body to send and its Content-Encoding.
func GzipUpload(body io.Reader, files []TransferFile) (io.Reader, string) {
	if !worthCompressing(files) {
		return body, ""
	}
	return gzipStream(body), "gzip"
}
