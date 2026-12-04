package protocol

import (
	"io"
	"time"
)

const MaxReadSamples = 64

type ReadSample struct {
	Index int64
	At    time.Duration
	Bytes int
}
type ReadTiming struct {
	Count                     int64
	First, Last, MaxGap, Tail time.Duration
	Samples                   []ReadSample
}

// Observe only successful nonempty application-level Read returns. The first
// 64 samples are a bounded prefix; aggregates cover every observed read.
// These are not TCP packets, server writes or network frame boundaries.
type timingReader struct {
	r      io.Reader
	start  time.Time
	timing ReadTiming
}

func (r *timingReader) Read(p []byte) (int, error) {
	n, e := r.r.Read(p)
	if n > 0 {
		at := time.Since(r.start)
		t := &r.timing
		if t.Count == 0 {
			t.First = at
		} else {
			t.MaxGap = max(t.MaxGap, at-t.Last)
		}
		t.Last = at
		t.Count++
		if len(t.Samples) < MaxReadSamples {
			t.Samples = append(t.Samples, ReadSample{Index: t.Count, At: at, Bytes: n})
		}
	}
	return n, e
}
func (r *timingReader) finish() ReadTiming {
	t := r.timing
	if t.Count > 0 {
		t.Tail = max(0, time.Since(r.start)-t.Last)
	}
	return t
}
