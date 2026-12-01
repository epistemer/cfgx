package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/epistemer/cfgx/internal/storage"
	"github.com/epistemer/cfgx/internal/storepb"
)

// encode is a record's bytes in format 2 (protobuf). A zero time is stored
// as no timestamp, so it reads back as zero and not as 1970.
func encode(r storage.Record) ([]byte, error) {
	m := &storepb.Record{
		Value:     r.Raw,
		Epoch:     int64(r.Epoch),
		UpdatedBy: r.UpdatedBy,
		Reason:    r.Reason,
		Cleared:   r.Reset,
	}
	if !r.UpdatedAt.IsZero() {
		m.UpdatedAt = timestamppb.New(r.UpdatedAt)
		// protobuf's Timestamp holds the years 1 to 9999 in UTC. Marshal
		// doesn't check that, and decode does, so check it here: a record
		// that is stored must be one that reads back.
		if err := m.UpdatedAt.CheckValid(); err != nil {
			return nil, fmt.Errorf("the time %v can't be stored: %w", r.UpdatedAt, err)
		}
	}
	return proto.Marshal(m)
}

// decode reads a record of format 2.
func decode(b []byte) (storage.Record, error) {
	var m storepb.Record
	if err := proto.Unmarshal(b, &m); err != nil {
		return storage.Record{}, err
	}
	r := storage.Record{
		Raw:       m.GetValue(),
		Epoch:     int(m.GetEpoch()),
		UpdatedBy: m.GetUpdatedBy(),
		Reason:    m.GetReason(),
		Reset:     m.GetCleared(),
	}
	if ts := m.GetUpdatedAt(); ts != nil {
		if err := ts.CheckValid(); err != nil {
			return storage.Record{}, err
		}
		r.UpdatedAt = ts.AsTime()
	}
	return r, nil
}

// legacyRecord is format 1's record, as JSON. It is frozen: format 1 files
// are read through it, read-only or while upgrading, and its shape must not
// follow storage.Record. A format 1 record always has a value, so the
// pointer tells a record from any other JSON (null, {}, an object of
// someone else's).
type legacyRecord struct {
	Raw       *string   `json:"value"`
	Epoch     int       `json:"epoch,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
	UpdatedBy string    `json:"updated_by,omitempty"`
	Reason    string    `json:"reason,omitempty"`
	Reset     bool      `json:"reset,omitempty"`
}

// decodeLegacy reads a record of format 1. It is strict: unknown fields,
// trailing data, and JSON without a value aren't cfgx's records.
func decodeLegacy(b []byte) (storage.Record, error) {
	var l legacyRecord
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&l); err != nil {
		return storage.Record{}, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return storage.Record{}, errors.New("data after the record")
	}
	if l.Raw == nil {
		return storage.Record{}, errors.New("no value")
	}
	// Times read back in UTC, as format 2's do.
	at := l.UpdatedAt.UTC()
	if at.IsZero() {
		at = time.Time{}
	}
	return storage.Record{Raw: *l.Raw, Epoch: l.Epoch, UpdatedAt: at, UpdatedBy: l.UpdatedBy, Reason: l.Reason, Reset: l.Reset}, nil
}

// codec is how a file's records are read: by its format.
func codec(format int) func([]byte) (storage.Record, error) {
	switch format {
	case 1:
		return decodeLegacy
	case 2:
		return decode
	}
	panic(fmt.Sprintf("cfgx store: no reader for format %d (a cfgx bug)", format))
}
