package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"

	"github.com/epistemer/cfgx/internal/storage"
)

func mustEncode(t *testing.T, r storage.Record) []byte {
	t.Helper()
	b, err := encode(r)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRecordRoundTrip(t *testing.T) {
	zone := time.FixedZone("EET", 2*3600)
	for name, r := range map[string]storage.Record{
		"zero":     {},
		"full":     {Raw: "caf\u00e9 \"x\"", Epoch: 3, UpdatedAt: time.Date(2026, 11, 10, 9, 30, 15, 123456789, time.UTC), UpdatedBy: "admin", Reason: "why"},
		"reset":    {UpdatedAt: time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC), Reset: true},
		"year9999": {Raw: "x", UpdatedAt: time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)},
		"empty":    {Raw: "", UpdatedBy: "x"},
	} {
		got, err := decode(mustEncode(t, r))
		if err != nil || !got.UpdatedAt.Equal(r.UpdatedAt) || got.UpdatedAt.IsZero() != r.UpdatedAt.IsZero() {
			t.Errorf("%s: %+v, %v; want %+v", name, got, err, r)
			continue
		}
		got.UpdatedAt, r.UpdatedAt = time.Time{}, time.Time{}
		if got != r {
			t.Errorf("%s: %+v; want %+v", name, got, r)
		}
	}
	// A zone offset is kept as the same instant, in UTC.
	at := time.Date(2026, 11, 10, 9, 30, 0, 0, zone)
	got, _ := decode(mustEncode(t, storage.Record{UpdatedAt: at}))
	if !got.UpdatedAt.Equal(at) {
		t.Errorf("instant %v, want %v", got.UpdatedAt, at)
	}
}

func TestDecodeRejectsGarbage(t *testing.T) {
	for _, in := range []string{"not a record", "\x0a\xff", `{"value":"x"}`} {
		if _, err := decode([]byte(in)); err == nil {
			t.Errorf("decode(%q) = nil error", in)
		}
	}
}

// fixture is the raw buckets of a store written by cfgx v0.3.1 (format 1).
type fixture struct {
	Format   string                 `json:"format"`
	Settings map[string][]byte      `json:"settings"`
	History  map[string][][2][]byte `json:"history"`
}

func loadFixture(t *testing.T) fixture {
	t.Helper()
	b, err := os.ReadFile("testdata/store-v0.3.1.json")
	if err != nil {
		t.Fatal(err)
	}
	var f fixture
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// writeV1 writes the fixture's raw buckets to a new file, as a format 1
// store, and returns its path.
func writeV1(t *testing.T, f fixture, mutate func(tx *bolt.Tx)) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "v1.db")
	db, err := bolt.Open(path, 0o600, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	err = db.Update(func(tx *bolt.Tx) error {
		root, err := tx.CreateBucket(rootBucket)
		if err != nil {
			return err
		}
		meta, _ := root.CreateBucket(metaBucket)
		settings, _ := root.CreateBucket(settingsBucket)
		history, _ := root.CreateBucket(historyBucket)
		if err := meta.Put(formatKey, []byte(f.Format)); err != nil {
			return err
		}
		for k, v := range f.Settings {
			if err := settings.Put([]byte(k), v); err != nil {
				return err
			}
		}
		for k, es := range f.History {
			h, err := history.CreateBucket([]byte(k))
			if err != nil {
				return err
			}
			for _, e := range es {
				if err := h.Put(e[0], e[1]); err != nil {
					return err
				}
				// Keep the sequence where the file left it.
				seq := uint64(0)
				for _, c := range e[0] {
					seq = seq<<8 | uint64(c)
				}
				if err := h.SetSequence(seq); err != nil {
					return err
				}
			}
		}
		if mutate != nil {
			mutate(tx)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func checkUpgraded(t *testing.T, b storage.Backend) {
	t.Helper()
	recs, bad, err := b.Records()
	if err != nil || len(bad) != 0 || len(recs) != 3 {
		t.Fatalf("records = %v, %v, %v", recs, bad, err)
	}
	rl := recs["rate.limit"]
	if rl.Raw != "250" || rl.Epoch != 1 || rl.UpdatedBy != "ops" || rl.Reason != "raised" ||
		!rl.UpdatedAt.Equal(time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("rate.limit = %+v", rl)
	}
	if r := recs["naughty.\u00e9"]; r.Raw != "caf\u00e9 \"quoted\" ☃" || !r.UpdatedAt.Equal(time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)) {
		t.Errorf("naughty = %+v", r)
	}
	if r := recs["empty"]; r.Raw != "" || !r.UpdatedAt.IsZero() {
		t.Errorf("empty = %+v", r)
	}
	h, err := b.History("rate.limit", 0)
	if err != nil || len(h) != 2 || h[0].Raw != "250" || h[1].Raw != "100" ||
		!h[1].UpdatedAt.Equal(time.Date(2026, 11, 10, 9, 30, 15, 123456789, time.FixedZone("EET", 2*3600))) || h[1].Reason != "first" {
		t.Errorf("history = %+v, %v", h, err)
	}
	h, _ = b.History("mail.from", 0)
	if len(h) != 2 || !h[0].Reset || h[1].Raw != "a@example.com" || h[1].Epoch != 2 {
		t.Errorf("mail.from history = %+v", h)
	}
}

func TestUpgradeV1(t *testing.T) {
	f := loadFixture(t)
	if f.Format != "1" {
		t.Fatalf("fixture format %q", f.Format)
	}
	path := writeV1(t, f, nil)
	b := open(t, path, storage.Options{Timeout: time.Second})
	checkUpgraded(t, b)

	// The upgraded file is format 2, and writing continues the history.
	db := b.(*boltBackend).DB()
	db.View(func(tx *bolt.Tx) error {
		if v := tx.Bucket(rootBucket).Bucket(metaBucket).Get(formatKey); string(v) != strconv.Itoa(formatVersion) || formatVersion != 2 {
			t.Errorf("format %q", v)
		}
		// No value is JSON any more.
		tx.Bucket(rootBucket).Bucket(settingsBucket).ForEach(func(k, v []byte) error {
			if strings.HasPrefix(string(v), "{") {
				t.Errorf("%s is still JSON: %s", k, v)
			}
			return nil
		})
		return nil
	})
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	r := storage.Record{Raw: "300", UpdatedAt: now, UpdatedBy: "me"}
	if err := b.Apply([]storage.Change{{Key: "rate.limit", Record: &r, History: r}}); err != nil {
		t.Fatal(err)
	}
	h, _ := b.History("rate.limit", 0)
	if len(h) != 3 || h[0].Raw != "300" || h[1].Raw != "250" {
		t.Errorf("history after a write = %+v", h)
	}
	b.Close()

	// Reopening neither upgrades again nor loses anything.
	b = open(t, path, storage.Options{Timeout: time.Second})
	recs, bad, err := b.Records()
	if err != nil || len(bad) != 0 || recs["rate.limit"].Raw != "300" || len(recs) != 3 {
		t.Errorf("after reopening: %v, %v, %v", recs, bad, err)
	}
}

func TestReadOnlyReadsV1WithoutUpgrading(t *testing.T) {
	path := writeV1(t, loadFixture(t), nil)
	before, _ := os.ReadFile(path)
	b := open(t, path, storage.Options{Timeout: time.Second, ReadOnly: true})
	checkUpgraded(t, b)
	b.Close()
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Error("a read-only open changed the file")
	}
	// A read-write open then upgrades it.
	b = open(t, path, storage.Options{Timeout: time.Second})
	checkUpgraded(t, b)
}

func TestUpgradeV1FailsWholeOnABadRecord(t *testing.T) {
	path := writeV1(t, loadFixture(t), func(tx *bolt.Tx) {
		tx.Bucket(rootBucket).Bucket(settingsBucket).Put([]byte("zzz"), []byte("not json"))
	})
	before, _ := os.ReadFile(path)
	_, err := Open(path, storage.Options{Timeout: time.Second})
	if err == nil || !strings.Contains(err.Error(), `"zzz"`) || !strings.Contains(err.Error(), "move the file aside") {
		t.Fatalf("err = %v", err)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Error("a failed upgrade changed the file")
	}
	// Still format 1, still readable read-only.
	b := open(t, path, storage.Options{Timeout: time.Second, ReadOnly: true})
	if recs, bad, _ := b.Records(); len(recs) != 3 || bad["zzz"] == nil {
		t.Errorf("records %v, bad %v", recs, bad)
	}
}

func TestUpgradeV1DropsAnUndecodableHistoryEntry(t *testing.T) {
	path := writeV1(t, loadFixture(t), func(tx *bolt.Tx) {
		h := tx.Bucket(rootBucket).Bucket(historyBucket).Bucket([]byte("rate.limit"))
		seq, _ := h.NextSequence()
		h.Put(seqKey(seq), []byte("junk"))
	})
	b := open(t, path, storage.Options{Timeout: time.Second})
	checkUpgraded(t, b)
	b.(*boltBackend).DB().View(func(tx *bolt.Tx) error {
		n := 0
		tx.Bucket(rootBucket).Bucket(historyBucket).Bucket([]byte("rate.limit")).ForEach(func(k, v []byte) error { n++; return nil })
		if n != 2 {
			t.Errorf("%d entries, want 2: the junk is gone", n)
		}
		return nil
	})
}

// FuzzDecode: decoding never panics, whatever the bytes.
func FuzzDecode(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte("\x0a\x03abc\x22\x05admin"))
	f.Add([]byte(`{"value":"x"}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		decode(b)
		decodeLegacy(b)
	})
}

func TestDecodeLegacyIsStrict(t *testing.T) {
	for _, in := range []string{`null`, `{}`, `{"host":"db","port":5432}`, `{"val":"foo"}`, `{"value":"x"} {}`, `{"value":"x","extra":1}`, ``, `[]`} {
		if r, err := decodeLegacy([]byte(in)); err == nil {
			t.Errorf("decodeLegacy(%s) = %+v, nil", in, r)
		}
	}
	r, err := decodeLegacy([]byte(`{"value":"","updated_at":"2026-11-10T09:30:00+02:00"}`))
	if err != nil || r.UpdatedAt.Location() != time.UTC || r.UpdatedAt.Hour() != 7 {
		t.Errorf("%+v, %v; want UTC", r, err)
	}
	if r, _ := decodeLegacy([]byte(`{"value":"","updated_at":"0001-01-01T02:00:00+02:00"}`)); r.UpdatedAt != (time.Time{}) {
		t.Errorf("zero instant in another zone = %#v", r.UpdatedAt)
	}
}

func TestEncodeRefusesATimeItCannotReadBack(t *testing.T) {
	for _, at := range []time.Time{
		time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(9999, 12, 31, 23, 59, 59, 0, time.FixedZone("", -5*3600)), // 10000-01-01T04:59:59Z
		time.Date(1, 1, 1, 0, 0, 0, 0, time.FixedZone("", 2*3600)),          // year 0 in UTC
	} {
		if _, err := encode(storage.Record{UpdatedAt: at}); err == nil {
			t.Errorf("encode(%v) succeeded; it wouldn't read back", at)
		}
	}
}

func TestApplyRefusesInvalidUTF8(t *testing.T) {
	b := open(t, filepath.Join(t.TempDir(), "s.db"), storage.Options{Timeout: time.Second})
	r := storage.Record{Raw: "a\xffb", UpdatedAt: time.Now()}
	if err := b.Apply([]storage.Change{{Key: "k", Record: &r, History: r}}); err == nil {
		t.Error("a value that isn't UTF-8 was stored")
	}
	if recs, _, _ := b.Records(); len(recs) != 0 {
		t.Errorf("records = %v after a refused write", recs)
	}
}

func TestUpgradeV1TimeFormat2CannotHold(t *testing.T) {
	// A format 1 record whose instant is outside years 1 to 9999 in UTC
	// (9999-12-31T23:59:59-05:00 is in year 10000): the upgrade fails, and
	// as a history entry it is dropped.
	f := loadFixture(t)
	bad := []byte(`{"value":"9","updated_at":"9999-12-31T23:59:59-05:00"}`)
	path := writeV1(t, f, func(tx *bolt.Tx) {
		h := tx.Bucket(rootBucket).Bucket(historyBucket).Bucket([]byte("rate.limit"))
		seq, _ := h.NextSequence()
		h.Put(seqKey(seq), bad)
	})
	b := open(t, path, storage.Options{Timeout: time.Second})
	checkUpgraded(t, b)
	path = writeV1(t, f, func(tx *bolt.Tx) {
		tx.Bucket(rootBucket).Bucket(settingsBucket).Put([]byte("zzz"), bad)
	})
	if _, err := Open(path, storage.Options{Timeout: time.Second}); err == nil || !strings.Contains(err.Error(), `"zzz"`) {
		t.Errorf("err = %v", err)
	}
}

func TestNestedBucketsAreNotRecords(t *testing.T) {
	// In format 2, protobuf would read a nested bucket's nil value as an
	// empty record.
	path := filepath.Join(t.TempDir(), "s.db")
	b := open(t, path, storage.Options{Timeout: time.Second})
	r := storage.Record{Raw: "1", UpdatedAt: time.Now()}
	if err := b.Apply([]storage.Change{{Key: "k", Record: &r, History: r}}); err != nil {
		t.Fatal(err)
	}
	err := b.(*boltBackend).DB().Update(func(tx *bolt.Tx) error {
		root := tx.Bucket(rootBucket)
		if _, err := root.Bucket(settingsBucket).CreateBucket([]byte("nested")); err != nil {
			return err
		}
		_, err := root.Bucket(historyBucket).Bucket([]byte("k")).CreateBucket([]byte("nested"))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	recs, bad, _ := b.Records()
	if len(recs) != 1 || bad["nested"] == nil {
		t.Errorf("records %v, bad %v", recs, bad)
	}
	if h, _ := b.History("k", 0); len(h) != 1 {
		t.Errorf("history = %v", h)
	}
}

func TestV1UpgradeLeavesBucketsInHistoryAlone(t *testing.T) {
	path := writeV1(t, loadFixture(t), func(tx *bolt.Tx) {
		tx.Bucket(rootBucket).Bucket(historyBucket).Bucket([]byte("rate.limit")).CreateBucket([]byte("nested"))
	})
	checkUpgraded(t, open(t, path, storage.Options{Timeout: time.Second}))
}

func TestRecordsWithoutAFormatAreRefused(t *testing.T) {
	f := loadFixture(t)
	path := writeV1(t, f, func(tx *bolt.Tx) {
		tx.Bucket(rootBucket).Bucket(metaBucket).Delete(formatKey)
	})
	if _, err := Open(path, storage.Options{Timeout: time.Second}); err == nil || !strings.Contains(err.Error(), "no format") {
		t.Errorf("read-write: %v", err)
	}
	if _, err := Open(path, storage.Options{Timeout: time.Second, ReadOnly: true}); err == nil || !strings.Contains(err.Error(), "no format") {
		t.Errorf("read-only: %v", err)
	}
}
