package web

import (
	"bytes"
	"testing"
	"time"
)

func TestAdaptiveWriter(t *testing.T) {
	for _, c := range []struct {
		name string
		took time.Duration
		want int
	}{{"fast storage", time.Millisecond, maxChunk}, {"slow storage", time.Second, minChunk}} {
		var out bytes.Buffer
		w := newAdaptiveWriter(&out)
		clock := time.Unix(0, 0)
		calls := 0
		w.now = func() time.Time {
			if calls++; calls%2 == 0 {
				clock = clock.Add(c.took)
			}
			return clock
		}
		data := bytes.Repeat([]byte("x"), 1<<20)
		for range 40 {
			if _, err := w.Write(data); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Flush(); err != nil {
			t.Fatal(err)
		}
		if w.size != c.want || out.Len() != 40<<20 {
			t.Errorf("%s: chunk %d, wrote %d", c.name, w.size, out.Len())
		}
	}
}
