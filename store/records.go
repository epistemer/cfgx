package store

import (
	"encoding/json"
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
// follow storage.Record.
type legacyRecord struct {
	Raw       string    `json:"value"`
	Epoch     int       `json:"epoch,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
	UpdatedBy string    `json:"updated_by,omitempty"`
	Reason    string    `json:"reason,omitempty"`
	Reset     bool      `json:"reset,omitempty"`
}

// decodeLegacy reads a record of format 1.
func decodeLegacy(b []byte) (storage.Record, error) {
	var l legacyRecord
	if err := json.Unmarshal(b, &l); err != nil {
		return storage.Record{}, err
	}
	return storage.Record{Raw: l.Raw, Epoch: l.Epoch, UpdatedAt: l.UpdatedAt, UpdatedBy: l.UpdatedBy, Reason: l.Reason, Reset: l.Reset}, nil
}

// codec is how a file's records are read: by its format.
func codec(format int) func([]byte) (storage.Record, error) {
	if format == 1 {
		return decodeLegacy
	}
	return decode
}
