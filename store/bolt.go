package store

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"

	bolt "go.etcd.io/bbolt"
	bolterrors "go.etcd.io/bbolt/errors"

	"github.com/epistemer/cfgx/internal/storage"
)

// The on-disk layout (implementation.md §3.8): one top-level bucket, with
// the current records, one history bucket per key, and metadata.
var (
	rootBucket     = []byte("cfgx")
	settingsBucket = []byte("settings")
	historyBucket  = []byte("history")
	metaBucket     = []byte("meta")
	formatKey      = []byte("format")
)

// formatVersion is the layout's version, kept in meta. Format 1 stored
// records as JSON; format 2 stores them as protobuf (ADR 0010).
const formatVersion = 2

// Open is the storage.Opener for bbolt files. Generated code passes it to
// the engine when the schema declares App.Store.
func Open(path string, o storage.Options) (storage.Backend, error) {
	if o.ReadOnly {
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			return nil, storage.ErrNotExist
		}
	}
	db, err := bolt.Open(path, 0o600, &bolt.Options{Timeout: o.Timeout, ReadOnly: o.ReadOnly})
	if errors.Is(err, bolterrors.ErrTimeout) {
		return nil, storage.ErrLocked
	}
	if err != nil {
		return nil, fmt.Errorf("opening the store %s: %w", path, err)
	}
	b := &boltBackend{db: db, format: formatVersion}
	if !o.ReadOnly {
		if err := db.Update(b.init); err != nil {
			db.Close()
			return nil, fmt.Errorf("setting up the store %s: %w", path, err)
		}
	} else if err := db.View(b.checkFormat); err != nil {
		db.Close()
		return nil, err
	}
	return b, nil
}

type boltBackend struct {
	db *bolt.DB
	// format is the layout the records are read in. It is formatVersion
	// after a read-write Open, which upgrades older files, and the file's
	// own format after a read-only one, which can't.
	format int
}

// init creates the buckets and records the format, or checks it.
func (b *boltBackend) init(tx *bolt.Tx) error {
	root, err := tx.CreateBucketIfNotExists(rootBucket)
	if err != nil {
		return err
	}
	for _, name := range [][]byte{settingsBucket, historyBucket, metaBucket} {
		if _, err := root.CreateBucketIfNotExists(name); err != nil {
			return err
		}
	}
	meta := root.Bucket(metaBucket)
	if meta.Get(formatKey) == nil {
		// A file that has records but no format wasn't written by cfgx
		// (cfgx writes both in one transaction): don't guess its format.
		if populated(root) {
			return errors.New("the store has records but no format; it wasn't written by cfgx, or is damaged")
		}
		return meta.Put(formatKey, []byte(strconv.Itoa(formatVersion)))
	}
	if err := b.checkFormat(tx); err != nil {
		return err
	}
	if b.format == 1 {
		if err := upgradeV1(root); err != nil {
			return err
		}
		b.format = formatVersion
	}
	return nil
}

// populated says whether the store holds any record or history.
func populated(root *bolt.Bucket) bool {
	if s := root.Bucket(settingsBucket); s != nil {
		if k, _ := s.Cursor().First(); k != nil {
			return true
		}
	}
	if h := root.Bucket(historyBucket); h != nil {
		if k, _ := h.Cursor().First(); k != nil {
			return true
		}
	}
	return false
}

// checkFormat reads the file's format into b.format, and refuses one it
// can't read.
func (b *boltBackend) checkFormat(tx *bolt.Tx) error {
	root := tx.Bucket(rootBucket)
	if root == nil {
		return nil // nothing stored yet
	}
	meta := root.Bucket(metaBucket)
	if meta == nil {
		return nil
	}
	if meta.Get(formatKey) == nil && populated(root) {
		return errors.New("the store has records but no format; it wasn't written by cfgx, or is damaged")
	}
	if v := meta.Get(formatKey); v != nil {
		n, err := strconv.Atoi(string(v))
		switch {
		case err != nil || n < 1:
			return fmt.Errorf("the store's format %q isn't one cfgx wrote", v)
		case n > formatVersion:
			return fmt.Errorf("the store's format %d is newer than this cfgx reads (%d); upgrade the program", n, formatVersion)
		default:
			b.format = n
		}
	}
	return nil
}

func (b *boltBackend) Records() (map[string]storage.Record, map[string]error, error) {
	recs, bad := map[string]storage.Record{}, map[string]error{}
	err := b.db.View(func(tx *bolt.Tx) error {
		root := tx.Bucket(rootBucket)
		if root == nil {
			return nil
		}
		s := root.Bucket(settingsBucket)
		if s == nil {
			return nil
		}
		read := codec(b.format)
		return s.ForEach(func(k, v []byte) error {
			r, err := decodeValue(read, v)
			if err != nil {
				bad[string(k)] = fmt.Errorf("can't decode the stored record: %v", err)
				return nil
			}
			recs[string(k)] = r
			return nil
		})
	})
	return recs, bad, err
}

// decodeValue decodes a stored value. A nil value is a nested bucket, not a
// record: protobuf would read it as an empty one.
func decodeValue(decode func([]byte) (storage.Record, error), v []byte) (storage.Record, error) {
	if v == nil {
		return storage.Record{}, errors.New("a bucket where a record was expected")
	}
	return decode(v)
}

func (b *boltBackend) Apply(changes []storage.Change) error {
	return b.db.Update(func(tx *bolt.Tx) error {
		root := tx.Bucket(rootBucket)
		if root == nil {
			return errors.New("the store isn't set up (a cfgx bug)")
		}
		settings, history := root.Bucket(settingsBucket), root.Bucket(historyBucket)
		for _, c := range changes {
			if c.Record != nil && len(c.Record.Raw) > storage.MaxValue || len(c.History.Raw) > storage.MaxValue {
				return fmt.Errorf("%s: the value is larger than 64KiB", c.Key)
			}
			h, err := history.CreateBucketIfNotExists([]byte(c.Key))
			if err != nil {
				return err
			}
			seq, err := h.NextSequence()
			if err != nil {
				return err
			}
			entry, err := encode(c.History)
			if err != nil {
				return err
			}
			if err := h.Put(seqKey(seq), entry); err != nil {
				return err
			}
			if err := trim(h, seq, storage.MaxHistory); err != nil {
				return err
			}
			if c.Record == nil {
				if err := settings.Delete([]byte(c.Key)); err != nil {
					return err
				}
				continue
			}
			rec, err := encode(*c.Record)
			if err != nil {
				return err
			}
			if err := settings.Put([]byte(c.Key), rec); err != nil {
				return err
			}
		}
		return nil
	})
}

// seqKey is a history entry's key: the sequence, big-endian, so entries
// sort in order.
func seqKey(n uint64) []byte {
	k := make([]byte, 8)
	binary.BigEndian.PutUint64(k, n)
	return k
}

// trim deletes the entries of h older than the max newest, last being the
// newest sequence. Entries are only ever removed oldest first, so the
// sequences kept are contiguous, and the oldest to keep is last-max+1.
// It deletes by seeking to First again after each delete: after a cursor
// Delete, Next would skip an entry.
func trim(h *bolt.Bucket, last uint64, max int) error {
	if last <= uint64(max) {
		return nil
	}
	keep := seqKey(last - uint64(max) + 1)
	c := h.Cursor()
	for k, _ := c.First(); k != nil && bytes.Compare(k, keep) < 0; k, _ = c.First() {
		if err := c.Delete(); err != nil {
			return err
		}
	}
	return nil
}

func (b *boltBackend) History(key string, limit int) ([]storage.Record, error) {
	var out []storage.Record
	err := b.db.View(func(tx *bolt.Tx) error {
		root := tx.Bucket(rootBucket)
		if root == nil {
			return nil
		}
		hs := root.Bucket(historyBucket)
		if hs == nil {
			return nil
		}
		h := hs.Bucket([]byte(key))
		if h == nil {
			return nil
		}
		read := codec(b.format)
		c := h.Cursor()
		for k, v := c.Last(); k != nil && (limit <= 0 || len(out) < limit); k, v = c.Prev() {
			r, err := decodeValue(read, v)
			if err != nil {
				continue // an entry that doesn't decode isn't history
			}
			out = append(out, r)
		}
		return nil
	})
	return out, err
}

func (b *boltBackend) Close() error { return b.db.Close() }

// DB returns the bbolt handle, for Store.DB.
func (b *boltBackend) DB() *bolt.DB { return b.db }
