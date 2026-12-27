# Changelog

All notable changes to cfgx are listed here. Versions follow
[semantic versioning](https://semver.org). Until v1.0.0, a minor release
may change the API; the changes will be listed here.

## v0.6.0 (2026-12-22)

### Changed (breaking)

- A setting is named by a typed `store.Key`, not a string (interface A21).
  `Store.Get`, `History`, `Update` and `Reset` take `Key`, and `KeyInfo.Key`
  is a `Key`. An app with a store gets a `settings.Key<Getter>` variable for
  every key of its groups, static ones included; the generated `Key` is now
  `store.Key`, and the `KeyX` constants of mutable keys are variables.
  Replace `Store().Get("rate.limit")` with
  `Store().Get(settings.KeyRateLimit)`, `map[string]string{...}` with
  `map[settings.Key]string{...}`, and a key's text with `KeyInfo.Key.Path()`.
  Regenerate. A `KeyInfo` or `Setting` encodes to the same JSON as before,
  but no longer decodes from it, since a `Key` has no `UnmarshalText`: a
  client that reads the JSON back declares its own type, with the key as a
  string.

### Added

- `(*store.Store).Lookup(path)` turns a path from a form or a URL into a
  `Key`, when it is one of the command's keys.

## seal v0.1.1 (2026-12-14)

### Fixed

- A key entry written the wrong way round, `secret:id`, no longer shows the
  secret in the error: `seal.New` and `seal.Parse` now name a bad key by its
  place ("key 2"), never by its id, since the id may be the secret. The
  repeated-id error reads "keys 1 and 2 have the same id".

## seal v0.1.0

### Added

- A nested module, `github.com/epistemer/cfgx/seal`, seals a database field
  under a key from configuration: AES-256-GCM bound to the field's name and
  the row, the key's id in each value so keys rotate, keyed hashes for
  lookups, and a keyring held in one `Secret` (interface A20,
  [ADR 0012](docs/adr/0012-sealed-fields.md)). cfgx's root module is
  unchanged.

## v0.5.0 (2026-12-05)

### Added

- A Text key says what its text holds: `TextKey.Format(dsl.FormatDateTime |
  dsl.FormatDate)`, and a `time.Time` key is `date-time`
  without a call (interface A19, [ADR 0011](docs/adr/0011-key-format-hint.md)).
  The generated JSON Schema gives the value that `format`, `store.KeyInfo` has
  a `Format` field, and `docs/CONFIG.md` shows it beside the type, so a
  settings page can offer a date input without naming the key.

### Changed

- The IR version is 21. A schema built against an older cfgx, or a generator
  of another version, fails with the version message; regenerate. A `time.Time`
  Text key's lock file, JSON Schema and docs gain the format.

## v0.4.1 (2026-12-01)

### Changed

- `storage.ErrLocked` says both ways out: "store is held by a running
  process; stop it, or change settings through the application". The first
  half is unchanged, so a match on "store is held by a running process" still
  holds. The old text was written for `config set`; a second command such as
  an app's `seed` has to wait for the server to stop (Confab's F45).

## v0.4.0 (2026-12-01)

### Changed

- The store keeps its records as protobuf, not JSON, as epistemer's rule for
  binary serialization asks (interface A18,
  [ADR 0010](docs/adr/0010-protobuf-records.md)). No exported name or
  signature changes.
- `meta/format` is `2`. The first read-write open of a store written by
  v0.3.x or older rewrites every record and history entry in one
  transaction, whole or not at all, and keeps them all. A record that isn't
  one of cfgx's fails the open and changes nothing; the error names the key.
  A read-only open (`config explain`, `config history`) reads such a file as
  it is.
- Times in the store come back in UTC (the instant is the same; JSON kept
  the zone offset).
- **A downgrade isn't supported.** v0.3.x refuses a format 2 file ("newer
  than this cfgx reads"). Copy the file before the first start on v0.4.0 if
  you might go back.
- `google.golang.org/protobuf` is a new dependency of `cfgx/store`, so only
  programs whose schema declares a store link it.

## v0.3.1 (2026-11-24)

### Fixed

- `cfgx init`'s `main.go` logs the standard `log` package's output at error
  level through its bridge, so net/http's server errors still show when
  the app's log level is warn or error. In v0.3.0 they went through at
  info level and were dropped there.

## v0.3.0 (2026-11-24)

From Confab, the first app on all of neozp (its findings F1, F3, F12 and
F14); amendments A15–A17, locked by epistemer on 2026-11-24.

### Added

- `cfgx.Problem.Err`: the error a key's `Validate` function returned,
  unchanged, at startup, in typed `Update` and in `Store.Update`, so a
  settings page can show the app's own, translated error on the field.
  It is nil for problems cfgx finds itself (interface §7.4, A15). A
  `cfgx.Problem` literal without field names no longer compiles.
- Generated keys keep a `Validate` function apart from cfgx's own
  constraints; run `go generate` to regenerate settings packages.
- `cfgx init -name <app>` names the app: the program, cobra command,
  config file, generated artifacts and env prefix (A17).

### Changed

- `App.Labels()`: value labels (`settings.<key>.<value>`) are skipped for
  enum types whose value method set has `Label()` with no parameters and one
  result; the key's own label stays (interface §5.5, A16,
  [ADR 0009](docs/adr/0009-enum-labels-from-the-type.md)).
- The IR version is 20, so `cfgx.lock.json` files say `"version": 20`.
- `cfgx init`'s `main.go` sets its logrus bridge as `slog.SetDefault`'s
  logger too, so libraries that log through `slog.Default()` write in the
  app's format (Confab finding F14).

## v0.2.0 (2026-11-13)

### Added

- `App.Labels()`: `cfgx gen` also writes `zz_<package>.labels.json`, the
  label of every group, key and enum value (`settings.<path>`) as a
  `labels/v1` file, for a settings dashboard (interface §5.5, A14).
  [genx](https://github.com/epistemer/genx) (v0.1.0 or later) turns it
  into translation keys of [epistemer/i18n](https://github.com/epistemer/i18n)
  (v0.2.0 or later), an `L10n<Name>` variable per group and key, and
  `L10n(path)`, with i18n's `labels` generator. cfgx itself doesn't depend
  on i18n. (`App.I18n()`, which wrote
  that Go itself, was on `main` for a day and never released.)

### Changed

- The IR version is 19, so `cfgx.lock.json` files say `"version": 19`.
  `cfgx diff` still compares them with older lock files.

## v0.1.0 (2026-11-11)

The first release. The design is in [docs/interface.md](docs/interface.md),
and the [README](README.md) has a quickstart.

### Schema (`dsl`)

- Declare an app, groups of keys, commands and tags in Go. `cfgx gen`
  runs the schema and generates the settings package, so the schema is
  never linked into the app.
- Key types: `Bool`, `Int`, `Int64`, `Uint`, `Float`, `String`,
  `Duration`, `ByteSize`, `URL`, `Location`, `Path`, `File`, `Secret`,
  `SecretFile`, `Strings`, `Ints`, `Durations`, `StringMap`, `Enum` (its
  Go type inferred from the values) and `Text` (any
  `encoding.TextUnmarshaler`).
- Modifiers: defaults (also computed, with `DefaultFunc`), `Required`,
  `Min`, `Max`, `Range`, `Len`, `Pattern`, custom `Validate` functions,
  `Alias` for renamed keys, `Deprecated`, `Hidden`, `Sources`, short
  flags, and names overridden with `Env`, `Flag`, `Key` and `GoName`.
- Rules across keys: `AtMostOne`, `ExactlyOne`, `AllOrNone`, `Requires`,
  `RelevantIf`.
- Computed values: hand-written group methods, such as `DSN()`, that
  become part of the group's interface.
- Mistakes in a schema fail `go generate` with the file and line.

### Generated code

- A typed getter for every key. Every group and tag becomes an interface,
  and every command a type with exactly the getters it uses, so the
  compiler enforces each command's scope.
- Cobra binders: `XCommand` binds a command's flags and loads its
  configuration. `BindRoot` adds `--config` and the global flags, and
  `ConfigCommand` adds `config init`, `print`, `explain`, `validate`,
  `schema` and `env`.
- `LoadX` loads a command's configuration without cobra, and `Test`
  gives defaults that a test can change.
- `go generate` also writes an example config file, a JSON Schema,
  `.env.example`, `docs/CONFIG.md` and a lock file. `cfgx gen -check` fails
  in CI when any of them is stale.

### Loading

- Sources, highest first: flags, env vars, a YAML or JSON config file,
  defaults. A Mutable key's stored value wins over all of them.
- Every problem is reported at once, with where the value came from.
- Unknown keys in the file and unknown env vars get warnings with "did you
  mean" suggestions. Warnings go through `log/slog`, and `WithLogger`
  routes them into the app's own logger.
- `config explain` shows each value, where it came from, and what it hides.

### Secrets (`cfgx.Secret`)

- A Secret prints as `******` through fmt, JSON, YAML, text marshaling,
  slog and reflection, and a test suite in CI checks every one.
- `Reveal` gives the value to the code that needs it, and `Equal` compares
  in constant time.
- A secret can't be a flag. Its env var also has a `_FILE` form.

### Runtime settings (`store`)

- `Mutable` keys are kept in a built-in bbolt store, in a file that
  `App.Store` names. The app may keep its own buckets in the same file.
- A generated `Update` writes several keys in one transaction, after
  validating the whole configuration, with who made the change and why.
- `OnChange` callbacks run in commit order, and a callback may write
  without deadlocking.
- Each key's history keeps up to 1000 changes. Raising a key's `Epoch`
  moves values stored under an older epoch to history.
- `store.Store` is an admin API over every setting of a command, for a
  settings page or an HTTP endpoint.

### Tooling

- `cfgx init <module>` creates a cobra app with a settings package,
  logrus and an slog bridge, `serve`, `config` and `version` commands, and
  graceful shutdown. It builds and runs with no edits.
- Benchmarks against viper are in [examples/backend/bench](examples/backend/bench).

### Known limits

- Secrets can't be Mutable, because the store isn't encrypted.
- There's no live reload of the config file; mutable keys are the way to
  change settings while running.
- The open API proposals for a later release are in
  [docs/api-review.md](docs/api-review.md).
