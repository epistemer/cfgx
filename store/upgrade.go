package store

import (
	"fmt"
	"strconv"

	bolt "go.etcd.io/bbolt"
)

// upgradeV1 rewrites a format 1 file (records as JSON) as format 2
// (protobuf), in the caller's one write transaction, so the upgrade is
// whole or not at all.
//
// A current record that doesn't decode fails the upgrade and changes
// nothing: the file was not written by cfgx, or was damaged, and a
// rewrite would hide that. A history entry that doesn't decode is dropped,
// since History already skipped it ("an entry that doesn't decode isn't
// history").
func upgradeV1(root *bolt.Bucket) error {
	settings, history, meta := root.Bucket(settingsBucket), root.Bucket(historyBucket), root.Bucket(metaBucket)

	// bbolt can't be written through while a cursor walks the bucket, so
	// collect the new values first.
	type kv struct{ k, v []byte }
	var rewrite []kv
	err := settings.ForEach(func(k, v []byte) error {
		r, err := decodeLegacy(v)
		if err != nil {
			return fmt.Errorf("the record of %q isn't a cfgx format 1 record (%v); move the file aside", k, err)
		}
		b, err := encode(r)
		if err != nil {
			return fmt.Errorf("the record of %q can't be stored in format 2 (%v); move the file aside", k, err)
		}
		rewrite = append(rewrite, kv{append([]byte(nil), k...), b})
		return nil
	})
	if err != nil {
		return err
	}
	for _, e := range rewrite {
		if err := settings.Put(e.k, e.v); err != nil {
			return err
		}
	}

	var keys [][]byte
	if err := history.ForEachBucket(func(k []byte) error {
		keys = append(keys, append([]byte(nil), k...))
		return nil
	}); err != nil {
		return err
	}
	for _, key := range keys {
		h := history.Bucket(key)
		var entries, drop []kv
		if err := h.ForEach(func(k, v []byte) error {
			if v == nil { // a bucket the app made: not an entry, left alone
				return nil
			}
			k = append([]byte(nil), k...)
			r, err := decodeLegacy(v)
			if err != nil {
				drop = append(drop, kv{k: k})
				return nil
			}
			b, err := encode(r)
			if err != nil { // a time format 2 can't hold: not history either
				drop = append(drop, kv{k: k})
				return nil
			}
			entries = append(entries, kv{k, b})
			return nil
		}); err != nil {
			return err
		}
		for _, e := range entries {
			if err := h.Put(e.k, e.v); err != nil {
				return err
			}
		}
		for _, d := range drop {
			if err := h.Delete(d.k); err != nil {
				return err
			}
		}
	}
	return meta.Put(formatKey, []byte(strconv.Itoa(formatVersion)))
}
