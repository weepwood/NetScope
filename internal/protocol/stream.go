package protocol

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"netscope/internal/buildinfo"

	"github.com/coder/websocket"
)

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, e := c.r.Read(p)
	c.n += int64(n)
	return n, e
}

// SSE permits LF, CRLF and CR line endings. EOF does not dispatch an unfinished event.
func newSSESplit() bufio.SplitFunc {
	skipLF := false
	return func(data []byte, atEOF bool) (int, []byte, error) {
		if skipLF && len(data) > 0 {
			skipLF = false
			if data[0] == '\n' {
				return 1, nil, nil
			}
		}
		for i, b := range data {
			if b == '\n' {
				return i + 1, data[:i], nil
			}
			if b == '\r' {
				if i+1 < len(data) && data[i+1] == '\n' {
					return i + 2, data[:i], nil
				}
				if i+1 == len(data) {
					skipLF = true
				}
				return i + 1, data[:i], nil
			}
		}
		if atEOF && len(data) > 0 {
			return len(data), data, nil
		}
		return 0, nil, nil
	}
}
func addEvent(r *Report, t *recorder, kind string, n int, observe func(string, Event)) {
	ev := Event{Index: len(r.Events) + 1, At: time.Since(t.start), Bytes: n, Kind: kind}
	if len(r.Events) > 0 {
		ev.Gap = ev.At - r.Events[len(r.Events)-1].At
	}
	r.Events = append(r.Events, ev)
	observe(r.Route, ev)
}
func runSSE(ctx context.Context, resp *http.Response, r *Report, t *recorder, observe func(string, Event)) {
	if resp.StatusCode != http.StatusOK {
		r.State = "Failed"
		r.Error = fmt.Sprintf("SSE requires HTTP 200; received %d", resp.StatusCode)
		return
	}
	mt, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || mt != "text/event-stream" {
		r.State = "Failed"
		r.Error = "SSE requires text/event-stream"
		return
	}
	enc := strings.TrimSpace(resp.Header.Get("Content-Encoding"))
	if enc != "" && !strings.EqualFold(enc, "identity") {
		r.State = "Failed"
		r.Error = "Compressed SSE is not decoded in this inspector"
		return
	}
	t.begin("stream", "SSE observation", "20 events / 1 MiB")
	start := time.Now()
	defer func() { r.HasBody = true; r.BodyTime = time.Since(start); t.end("stream", r.State, r.Limit) }()
	reader := &timingReader{r: io.LimitReader(resp.Body, maxBody+1), start: t.start}
	source := &countingReader{r: reader}
	defer func() { r.Bytes = source.n; r.Reads = reader.finish() }()
	scanner := bufio.NewScanner(source)
	scanner.Buffer(make([]byte, 4096), 32<<10)
	scanner.Split(newSSESplit())
	dataCount, fields := 0, 0
	first := true
	for scanner.Scan() {
		if source.n > maxBody {
			r.State = "Limited"
			r.Limit = "SSE byte limit reached"
			return
		}
		line := scanner.Bytes()
		if first {
			line = bytes.TrimPrefix(line, []byte{0xef, 0xbb, 0xbf})
			first = false
		}
		if len(line) == 0 {
			if fields > 0 {
				addEvent(r, t, "SSE event", dataCount+fields-1, observe)
			}
			fields, dataCount = 0, 0
			if len(r.Events) >= maxEvents {
				r.State = "Limited"
				r.Limit = "Event count reached"
				return
			}
			continue
		}
		if line[0] == ':' {
			continue
		}
		field, value, hasColon := bytes.Cut(line, []byte{':'})
		if !hasColon {
			value = nil
		}
		if len(value) > 0 && value[0] == ' ' {
			value = value[1:]
		}
		if bytes.Equal(field, []byte("data")) {
			fields++
			dataCount += len(value)
		}
	}
	if source.n > maxBody {
		r.State = "Limited"
		r.Limit = "SSE byte limit reached"
		return
	}
	if err := scanner.Err(); err != nil {
		if ctx.Err() != nil {
			endError(ctx, r, err)
		} else if strings.Contains(err.Error(), "token too long") {
			r.State = "Limited"
			r.Limit = "SSE line exceeds 32 KiB"
		} else {
			endError(ctx, r, err)
		}
		return
	}
	if ctx.Err() != nil {
		endError(ctx, r, ctx.Err())
		return
	}
	r.BodyComplete = true
	r.Limit = "Stream ended at EOF"
	if len(r.Events) == 0 {
		r.State = "Partial"
		r.Limit = "Stream ended before a complete data event"
	}
}
func runWS(ctx context.Context, cl *http.Client, p prepared, r *Report, t *recorder, observe func(string, Event)) {
	h := http.Header{}
	h.Set("User-Agent", buildinfo.UserAgent)
	c, resp, err := websocket.Dial(ctx, p.target.String(), &websocket.DialOptions{HTTPClient: cl, HTTPHeader: h, CompressionMode: websocket.CompressionDisabled})
	if resp != nil {
		fillResponse(r, resp, t)
	}
	if err != nil {
		endError(ctx, r, err)
		if resp != nil && r.State == "Failed" {
			r.Error = fmt.Sprintf("WebSocket upgrade failed (HTTP %d)", resp.StatusCode)
		}
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(64 << 10)
	t.begin("ws", "WebSocket observation", "20 messages / 1 MiB")
	start := time.Now()
	defer func() { t.end("ws", r.State, r.Limit); r.HasBody = true; r.BodyTime = time.Since(start) }()
	if p.config.Message != "" {
		err = c.Write(ctx, websocket.MessageText, []byte(p.config.Message))
		if err != nil {
			endError(ctx, r, err)
			return
		}
		r.SentBytes = len(p.config.Message)
		t.mark("Text message sent", fmt.Sprintf("%d bytes", r.SentBytes), "OK")
	}
	for len(r.Events) < maxEvents {
		typ, data, err := c.Read(ctx)
		if err != nil {
			code := websocket.CloseStatus(err)
			if code == websocket.StatusNormalClosure || code == websocket.StatusGoingAway {
				r.BodyComplete = true
				r.Limit = fmt.Sprintf("Peer closed normally (%d)", code)
				return
			}
			endError(ctx, r, err)
			return
		}
		r.Bytes += int64(len(data))
		if r.Bytes > maxBody {
			r.State = "Limited"
			r.Limit = "WebSocket byte limit reached"
			return
		}
		kind := "Text message"
		if typ == websocket.MessageBinary {
			kind = "Binary message"
		}
		addEvent(r, t, kind, len(data), observe)
	}
	r.State = "Limited"
	r.Limit = "Message count reached"
}
