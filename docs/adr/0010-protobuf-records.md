# ADR 0010: Protobuf records in the store

| | |
|---|---|
| Status | Accepted (2026-12-01) |
| Roadmap item | M13, released in v0.4.0 |
| Decided by | Claude, under [ownership.md](../ownership.md). The rule is epistemer's: binary serialization, such as records in bbolt, is protobuf |

## Context

`cfgx/store` has kept its records, the current value of each key and the
entries of its history, as `encoding/json` since M7 (2026-11-10). The
implementation notes gave one reason: "the file stays inspectable with
ordinary bbolt tools". No ADR chose JSON over protobuf. i18n's records
used protobuf from 2026-11-12 (its ADR 0001), auth stores protobuf
(its ADR 0005), and messages moved its outbox on 2026-11-29 (its ADR 0006).
The progress report of 2026-11-29 (§5.4) found that cfgx's store was the
one left.

The change must keep every exported name and signature. `store.Open`,
`store.Store`, `store.Record` and the generated code are unchanged; the
records' type, `internal/storage.Record`, is internal.

## Decision

1. **Records.** `internal/storepb/cfgx_records.proto`, proto package
   `cfgx.store.v1`, holds one message, `Record`, for both `settings/<key>`
   and the entries of `history/<key>`. Its fields are those of
   `storage.Record`.
   - The generation follows i18n's ADR 0001: `protoc` 3.21.x, with
     `protoc-gen-go` pinned by a `tool` directive in go.mod, the generated
     code committed, and CI regenerating it on Linux.
   - The file's name starts with `cfgx_`, because protobuf-go registers
     files by path in one process-wide registry and panics when two share
     one (`internal/storepb/path_test.go`).
   - `storage.Record.Reset` is the field `cleared`: a field named `reset`
     would clash with the generated message's `Reset` method.
2. **Times are `google.protobuf.Timestamp`.** A key's `UpdatedAt` comes
   from the app's clock, but history is kept for good, and nanoseconds in an
   `int64` hold only 1678 to 2262. A zero time is stored as no timestamp, so
   it reads back as zero and not as 1970. A time reads back in UTC: the
   instant is the same, and JSON's zone offset is gone.
3. **The format version is 2.** `meta/format` was `1` for JSON. cfgx
   writes `2` and refuses a file with a higher number, as it refused one
   above `1`. The protobuf code is the only reader of format 2; the frozen
   JSON shape (`legacyRecord`) reads format 1.
4. **A format 1 file is upgraded on a read-write open.** `Open` finds
   `meta/format` = `1`, rewrites every current record and every history
   entry as protobuf, and writes `2`, all in `Open`'s one write
   transaction, so the upgrade is whole or not at all.
   - A current record that isn't a format 1 record fails the upgrade, and
     changes nothing. The error names the key and says to move the file
     aside. The file wasn't written by cfgx, or is damaged, and rewriting
     it would hide that.
   - A history entry that doesn't decode is dropped. `History` already
     skipped such entries ("an entry that doesn't decode isn't history").
5. **A read-only open reads format 1 as it is.** It can't write, so it
   neither upgrades nor refuses. The backend remembers the file's format
   and decodes accordingly. That keeps `config explain` and its like
   working on a file no read-write `Open` has upgraded yet.
6. **A decoded value isn't checked against its key.** Unlike messages'
   records, a setting's key isn't stored in its value, and every field of
   `Record` may legitimately be empty (a `Reset` entry has no value; a
   value may be the empty string). protobuf's decoder rejects what isn't
   wire format, and `FuzzDecode` checks it never panics.

7. **Edges, from the cross-model review of the PR.**
   - A format 1 record is read strictly: it must have a `value`, no
     unknown field and nothing after it, so `null`, `{}` and an object of
     someone else's fail the upgrade instead of becoming an empty record.
   - `Timestamp` holds the years 1 to 9999 in UTC, and `Marshal` doesn't
     check that. `encode` does, so what is stored always reads back. A
     time outside it, such as `9999-12-31T23:59:59-05:00`, makes a write
     fail; in the upgrade it fails on a current record and drops a
     history entry.
   - protobuf's `string` must be UTF-8, where `json.Marshal` replaced bad
     bytes. A value, `By` or `Reason` that isn't UTF-8 makes a write fail,
     rather than being changed on the way in.
   - A nested bucket is not a record (a nil value, which protobuf would
     read as an empty record): `Records` reports it as bad, `History` skips
     it, and the upgrade leaves history's alone.
   - A file with records but no `meta/format` is refused, read-write and
     read-only: cfgx writes both in one transaction, so it isn't cfgx's.
   - Format 1 times read back in UTC too, so a read-only open and an
     upgraded one agree.

## Alternatives

- **Keep JSON.** It stays readable with bbolt tools, but it is the one
  store that breaks epistemer's rule, and Confab already stores protobuf
  elsewhere. `config history` and the admin API show records readably, and
  that is what a person needs.
- **Recognise JSON per value** (it starts with `{`, 0x7B). Rejected as
  messages did: 0x7B is also a valid protobuf tag, so it isn't reliable.
  The format number is explicit.
- **Refuse a format 1 file.** It would lose every stored setting and its
  history at the first start after the upgrade, or force a downgrade to
  drain them. Rejected: the upgrade is a few lines.
- **Unix nanoseconds.** Rejected on their range (decision 2).

## Consequences

- **Downgrading isn't supported.** cfgx v0.3.x refuses a format 2 file with
  "the store's format 2 is newer than this cfgx reads". Copy the file before
  the first start on v0.4.0 if you might go back.
- **Old records linger on disk.** The rewritten values leave freed pages
  until later writes reuse them, as with any bbolt update.
- **A new third-party dependency, only through `cfgx/store`.** The
  `google.golang.org/protobuf` runtime is linked by programs whose schema
  declares a store, as bbolt is. `cfgx` itself still links cobra, pflag and
  the file-format parsers. A clarifying amendment, A18, says so.
- **Changing the `.proto` file needs** `protoc` 3.21.x and
  libprotobuf-dev. Nobody else needs either.
- **Tests start from real bytes.** `store/testdata/store-v0.3.1.json` holds
  the raw buckets of a store v0.3.1 wrote; `storev1/regen.sh` rewrites it.
- **The upgrade code can go later.** It stays while a v0.3.x store may
  exist. Removing it would turn the upgrade into a refusal, a later
  decision.
