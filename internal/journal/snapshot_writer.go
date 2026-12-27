package journal

import (
	"bytes"
	"encoding/json"
	"io"
)

// A reusable buffer holds one JSON value. Keep the first error so a caller
// cannot publish a partial document after a write or encoding failure.
type jsonStream struct {
	w   io.Writer
	buf bytes.Buffer
	enc *json.Encoder
	err error
}

func newJSONStream(w io.Writer) *jsonStream {
	s := &jsonStream{w: w}
	s.enc = json.NewEncoder(&s.buf)
	return s
}

func (s *jsonStream) text(v string) {
	if s.err == nil {
		_, s.err = io.WriteString(s.w, v)
	}
}

func (s *jsonStream) value(v any) {
	if s.err != nil {
		return
	}
	s.buf.Reset()
	if s.err = s.enc.Encode(v); s.err == nil {
		_, s.err = s.w.Write(bytes.TrimSuffix(s.buf.Bytes(), []byte{'\n'}))
	}
}

// Stream the two large arrays independently. Encoding an entire snapshot in
// one call would allocate its full escaped JSON before the byte limit applies.
func encodeSnapshot(w io.Writer, b Snapshot) error {
	s := newJSONStream(w)
	s.text("{\n  \"Schema\": ")
	s.value(b.Schema)
	s.text(",\n  \"Created\": ")
	s.value(b.Created)
	s.text(",\n  \"Retention\": ")
	s.value(b.Retention)
	s.text(",\n  \"Preferences\": ")
	s.value(b.Preferences)
	s.text(",\n  \"Tasks\": ")
	s.value(b.Tasks)
	s.text(",\n  \"Records\": ")
	writeSnapshotArray(s, b.Records)
	s.text(",\n  \"Presets\": ")
	s.value(b.Presets)
	s.text(",\n  \"Sessions\": ")
	writeSnapshotArray(s, b.Sessions)
	s.text("\n}\n")
	return s.err
}

func writeSnapshotArray[T any](s *jsonStream, items []T) {
	if items == nil {
		s.text("null")
		return
	}
	s.text("[")
	for i := range items {
		if s.err != nil {
			return
		}
		if i > 0 {
			s.text(",")
		}
		s.text("\n    ")
		s.value(&items[i])
	}
	s.text("\n  ]")
}
