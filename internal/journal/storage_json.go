package journal

import (
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"

	"netscope/internal/session"
)

// Read schemas 1–4 with exact field names, unique keys and valid Unicode.
// The persisted session duration is a number of nanoseconds in every schema.
var storedJSONOptions = jsonv2.JoinOptions(
	json.FormatDurationAsNano(true),
	jsonv2.RejectUnknownMembers(true),
	// Cap nested slices during decoding, before session.Validate checks the
	// specific plan. Otherwise even a short array of empty objects can grow
	// into a large allocation. Events and ReadSamples share the Read type.
	jsonv2.WithUnmarshalers(jsonv2.JoinUnmarshalers(
		boundedList[session.Stage](4),
		boundedList[session.Step](4),
		boundedList[session.TCPPoint](30),
		boundedList[session.Round](3),
		boundedList[session.Hop](10),
		boundedList[string](8),
		boundedList[session.Observation](2),
		boundedList[session.Interval](64),
		boundedList[session.Read](64),
	)),
)

var errArrayLimit = errors.New("stored array exceeds limit")

func boundedList[T any](limit int) *jsonv2.Unmarshalers {
	return jsonv2.UnmarshalFromFunc(func(d *jsontext.Decoder, list *[]T) error {
		items, err := decodeArray[T](d, limit)
		if err == nil {
			*list = items
		}
		return err
	})
}

func encodeSnapshot(w io.Writer, b Snapshot) error {
	// Stream directly into the size-limited writer. Preserve the v1 wire format
	// for nil slices, durations and omitempty fields in existing backups.
	return jsonv2.MarshalEncode(jsontext.NewEncoder(w, json.DefaultOptionsV1()), &b)
}

func encodeHistoryJSON(w io.Writer, each recordSource) error {
	enc := jsontext.NewEncoder(w, json.DefaultOptionsV1(), jsontext.WithIndent("  "))
	for _, tok := range []jsontext.Token{
		jsontext.BeginObject, jsontext.String("Schema"), jsontext.Int(1),
		jsontext.String("Records"), jsontext.BeginArray,
	} {
		if err := enc.WriteToken(tok); err != nil {
			return err
		}
	}
	if err := each(func(r *Record) error { return jsonv2.MarshalEncode(enc, r) }); err != nil {
		return err
	}
	if err := enc.WriteToken(jsontext.EndArray); err != nil {
		return err
	}
	return enc.WriteToken(jsontext.EndObject)
}
