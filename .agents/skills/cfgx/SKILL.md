---
name: cfgx
description: How to use cfgx (github.com/epistemer/cfgx), neozp's schema-first config generator for cobra apps, and its nested module cfgx/seal. Use it when writing or changing a cfgx schema (cfgx/dsl: App, Group, Command, Tag, key constructors such as Int, Duration, Enum, Text with Format, Secret, rules, Computed, Labels, Store), code that reads a generated settings package (getters, XCommand, LoadX, BindRoot, ConfigCommand, Test), mutable settings and the store (Update, OnChange, settings.Key variables, store.Key, Change, Snapshot, store.Store's Keys, Lookup, Get, Update, Reset, History, KeyInfo.Format), configuration errors (cfgx.Errors, Problem.Err), secrets (cfgx.Secret), sealing a database field under a configured key (seal.Parse, Keyring.Field, Seal, Open, OpenSecret, Hash, Hashes, Reseal), or a library that takes its configuration through getter interfaces, such as the packages of the neozp framework.
---

# Using cfgx

Written for **cfgx v0.6.0** and **seal v0.1.1** (2026-12-14),
the nested module `github.com/epistemer/cfgx/seal`. Since v0.3.1: the
store keeps its records as protobuf (v0.4.0, no downgrade), the locked-store
error names both ways out (v0.4.1), a Text key carries a `Format` hint
(v0.5.0), `seal` seals database fields (seal v0.1.0), and the store names a
setting by a typed `Key`, not a string (v0.6.0, breaking: the store examples
here don't compile on v0.5.0). Look at the
version in the app's go.mod; if it's newer, read cfgx's CHANGELOG.md for
changes since then. The source is https://github.com/epistemer/cfgx; its
docs/interface.md is the locked contract, and
`go doc github.com/epistemer/cfgx/dsl` is the vocabulary. cfgx depends on
no other neozp package; for `App.Labels`, the genx and i18n skills cover
the other half.

Release tags this skill is written for: `v0.5.0`, `v0.6.0`, `seal/v0.1.1`.

This file covers the workflow, the naming rules and the gotchas.
[reference.md](reference.md) lists every key type, modifier, rule and
generated identifier.

## The shape of an app

```
go.mod                          tool github.com/epistemer/cfgx/cmd/cfgx
internal/settings/settings.go   //go:generate go tool cfgx gen ./schema  (+ computed methods)
internal/settings/schema/       the schema: package-level dsl declarations
internal/settings/zz_settings.go   generated; never edit
.env.example, docs/CONFIG.md, cfgx.lock.json   generated at the module root (gen -artifacts dir|-)
<config>.example.yaml, <config>.schema.json    the same, when the app declares App.ConfigFile
```

- **New app:** `go run github.com/epistemer/cfgx/cmd/cfgx@latest init [-name app] example.com/name`,
  run in an empty directory. It creates a cobra app with logrus, an slog
  bridge that is also `slog.Default()` (so auth, handlers and i18n log in
  the app's format), `serve`, `config` and `version` commands and graceful
  shutdown, and it builds. `-name` names the program, cobra command,
  config file and env prefix (lower-case letters, digits, single dashes);
  without it, the module path's last element does. Build with
  `go build -o <app> .`, since `go build .` names the binary after the
  module path.
- **Existing module:** run `go get -tool github.com/epistemer/cfgx/cmd/cfgx`,
  then create the two settings files above.
- **After every schema change**, run `go generate ./...` and commit the
  generated files. In CI, `go tool cfgx gen -check ./schema` (run from
  `internal/settings`) fails if any of them is stale; after a cfgx upgrade,
  regenerate. Generated code refers to `engine.GeneratedV1`, so code from a
  generator the engine no longer matches fails to compile. `cfgx gen` itself
  stops with an IR version message (21 since v0.5.0) when `cfgx/dsl` and
  `cmd/cfgx` come from different cfgx versions: bring both to one version.
- `cfgx gen` writes into the package of the directory it runs in, as
  `go generate` runs it. Running it from the module root with a path fails
  with a confusing error about computed methods "in package main".

## The workflow for a setting

1. Declare it in a group in the schema:
   `dsl.Int("max_body", "Largest request body, in bytes").Default(1 << 20).Min(1)`.
2. Make sure a command `Uses` the group (or a tag the key carries).
3. Run `go generate ./...`.
4. Read it through the generated getter, `s.ServerMaxBody()`. It's set
   with `--server-max-body`, `APP_SERVER_MAX_BODY`, or `server.max_body`
   in the config file.

Precedence, highest first: a Mutable key's stored value, then flag, env
var, config file, default. `app config explain` shows each value and where
it came from.

## Naming rules

For key `max_body` in group `server` of app `shop` (env prefix `SHOP`):

| What | Derived name | Override |
|------|--------------|----------|
| File key | `server.max_body` | `.Key("...")` (last segment only) |
| Env var | `SHOP_SERVER_MAX_BODY` | `.Env("FULL_NAME")`, `App.EnvPrefix` |
| Flag | `--server-max-body` | `.Flag("name")`, `Group.FlagPrefix("")` gives `--max-body` |
| Getter | `ServerMaxBody()` | `.GoName("Seg")` on the key or group |
| Group interface | `settings.Server` | `Group.GoName("DB")` gives `settings.DB`, `DBHost()` |
| Key variable (apps with a store) | `settings.KeyServerMaxBody` | follows the getter |

- Dotted key names nest: `dsl.Duration("otp.ttl", ...)` in `auth` gives
  `auth.otp.ttl`, `SHOP_AUTH_OTP_TTL`, `--auth-otp-ttl` and `AuthOTPTTL()`.
  A nested `dsl.Group` inside a group does the same.
- Go names capitalize initialisms. The built-in list has ID, URL, TLS,
  HTTP, DB and more; add others with `App.Initialisms("OTP", "JWT", "SMTP")`.
  **Without the initialism, `smtp.host` gives `SmtpHost()`.**
- Command `Args` are flag-only and have no group prefix:
  `dsl.Command("Migrate").Args(dsl.Int("steps", ...))` gives `--steps` and
  `m.Steps()`.

## Typed names, never string literals

neozp's rule: names are declarations the compiler checks, so a wrong name
fails the build, not a code review. In cfgx:

- **The schema is the one place a setting's name is written.** Every key
  is a package-level `var` in the schema package; rules, `App.Store`,
  `Uses`, `Tags` and `Global` take those Go identifiers. App code reads the
  generated getter (`s.RateLimit()`), never `"rate.limit"`, an env var name
  or a flag name.
- **An enum that code branches on gets a named type.** `dsl.Enum("format",
  ..., "text", "json")` gives a `string` getter, and every caller then
  compares against a literal. Declare the type and its constants once in
  an importable package (or use a models enum) and pass those:

  ```go
  // package logfmt
  type Format string

  const (
  	Text Format = "text"
  	JSON Format = "json"
  )

  // schema
  dsl.Enum("format", "Output format", logfmt.Text, logfmt.JSON).Default(logfmt.Text)
  // app: s.LogFormat() is a logfmt.Format; compare with logfmt.JSON
  ```

- **Every key of a group in an app with a store has a typed name**, static
  keys included (a command's `Args` have none): `settings.KeyRateLimit` is a `settings.Key` (`store.Key`), and
  `store.Store`'s `Get`, `Update`, `Reset` and `History` and `Change.Has`
  take nothing else. It's a variable of a struct type, so a literal doesn't
  compile, and neither does a string `const` or `string(settings.KeyRateLimit)`.
- **Text from a form or a URL becomes a `Key` only through
  `k, ok := s.Store().Lookup(text)`**; answer 404 when `ok` is false. Don't
  call `store.NewKey`: it's for generated code and checks nothing.
- `cfgx.Problem.Key` and `settings.L10n` still take or give the path as
  text: use `settings.KeyRateLimit.Path()`, never a typed-out
  `"rate.limit"`. An app without a store has no generated keys; if its code
  must name one there, declare the path once as a package-level const.
- **Labels:** use the generated `settings.L10nServerPort` variables;
  `L10n(path)` is for generic code that walks `Store().Keys()`.
- `seal`'s field names are plain strings too; see Sealed fields.

## Commands, groups, tags: scope is a type

- `dsl.Command("Serve").Uses(DB, SMTP, Server)` generates the type
  `*settings.Serve`. It has exactly the getters of the groups and tags it
  uses, and nothing more. It also generates `settings.ServeCommand(cmd, run)`,
  which binds the command to cobra, and `settings.LoadServe(ctx, opts...)`
  for loading without cobra. `s.Args()` returns cobra's positional
  arguments.
- Every group becomes an interface of its getters, and every
  `dsl.Tag("Mailer", ...)` an interface of the getters of the keys tagged
  with it, from any group. A command that `Uses` a tag gets just those
  keys.
- `App.Global(Log)`: every command gets the group's keys, and its flags
  are persistent on the root. The group must also be passed to `dsl.App`.
- Wiring in main: call `settings.BindRoot(root, cfgx.WithLogger(l))`
  before `Execute`. Add `settings.ServeCommand(&cobra.Command{Use: "serve"}, func(ctx context.Context, s *settings.Serve) error {...})`,
  and `settings.ConfigCommand()`, which gives `config init`, `print`,
  `explain`, `validate`, `schema` and `env`.

## Libraries take getter interfaces

This is the user's rule: a library depends on a small interface of
getters, never on a config struct, cfgx, a source or a command. cfgx's
generated types satisfy such interfaces structurally.

**Inside one app**, a package can take the generated interface:
`mailer.New(cfg settings.Mailer)`. The compiler then rejects
`mailer.New(m)` for a command that doesn't load those keys.

**A reusable library in its own module, such as a neozp package** (auth's
`authschema` follows this), can't import an app's `settings` package. Do
this instead:

```go
// package mailer: the library declares what it reads.
type Config interface {
	SMTPHost() string
	SMTPPort() int
	SMTPPassword() cfgx.Secret
}
func New(c Config) *Mailer

// package mailer/mailerschema: an optional schema fragment, so every app
// declares the keys the same way. Only schema packages import it.
func Group() *dsl.GroupDef {
	return dsl.Group("smtp", "Outgoing mail",
		dsl.String("host", "SMTP host").Default("localhost").Validate(mailer.ValidHost),
		dsl.Int("port", "SMTP port").Default(587),
		dsl.Secret("password", "SMTP password"),
	).GoName("SMTP") // pins the getter prefix, so it doesn't depend on the app's Initialisms
}

// the app's schema
var SMTP = mailerschema.Group()
var App = dsl.App("shop", "...", SMTP /* , ... */)
var Serve = dsl.Command("Serve").Uses(SMTP)

// the app: *settings.Serve satisfies mailer.Config
m := mailer.New(s)
```

- Pin every name the library's interface relies on. Use `GoName` on the
  group, and on any key whose name holds an initialism:
  `dsl.Int("rps", ...).GoName("RPS")` gives `RateLimitRPS()`. Without it you
  get `RateLimitRps()`, unless the app happens to declare
  `Initialisms("RPS")`.
- The library imports only `github.com/epistemer/cfgx`, and only when a
  getter returns `cfgx.Secret`. It never imports `dsl` or `engine`; the
  `…schema` subpackage is the only place that imports `dsl`.
- In the library's tests, use a small fake that implements the interface.
  In the app's tests, use `settings.Test(...)`.

## Secrets

- `dsl.Secret` (the value comes from an env var, `<ENV>_FILE`, or the
  config file, and never from a flag) and `dsl.SecretFile` (the setting
  is a path, and the getter returns the file's contents) both give getters
  that return `cfgx.Secret`.
- A Secret prints `******` everywhere: fmt, JSON, YAML, slog, reflection.
  Call `.Reveal()` only where the value is used. `.Equal(candidate)`
  compares a string in constant time, and `.IsSet()` reports whether it
  has a value.
- `==` doesn't compile on a Secret. Secrets can't be `Mutable`.

## Sealed fields (`cfgx/seal`)

A nested module (`go get github.com/epistemer/cfgx/seal`) for a value the
app keeps in its database but never in the clear: AES-256-GCM bound to the
field's name and the row, with the key's id in each value so keys rotate.

```go
// schema, in a "secrets" group: the keyring is one Secret,
// "id:key,id:key", the current key first
dsl.Secret("seal_keys", "Keys that seal stored codes").Required()

// Field takes a plain string: declare each field's name once
const fieldStockCode = "stock_codes.secret"

keys, err := seal.Parse(s.SecretsSealKeys()) // at start-up
if err != nil {
	return err
}
codes := keys.Field(fieldStockCode) // once per field; keep the Field

// check err after each of these
sealed, err := codes.Seal(rowID, []byte(plain)) // store in a bytea column
secret, err := codes.OpenSecret(rowID, sealed)  // a cfgx.Secret; Open gives []byte
hash, err := codes.Hash([]byte(plain))          // "id:hex", for a unique index
// lookup that survives rotation: WHERE hash = ANY($1), $1 = codes.Hashes(v)
```

- `seal.GenerateKey()` makes a key (32 random bytes in base64). A key id is
  1–32 letters, digits, dots, dashes or underscores, such as `2026-12`.
  `seal.New(current, older...)` builds a keyring from separate
  `seal.Key{ID, Secret}` values instead of one string.
- Rotate: put the new key first and keep the old ones; re-seal each value
  where `ok, err := codes.Current(sealed)` gives false (an error is a value
  that doesn't parse) with `codes.Reseal(row, sealed)`,
  in a job of the app's own; then drop the old key. `seal.KeyID(sealed)`
  reads the id without the key.
- Errors, for `errors.Is`: `seal.ErrKey` (a bad key or keyring),
  `ErrUnknownKey`, `ErrFormat`, `ErrOpen` (changed, or another row's or
  field's value). A bad key's message names its position, never its value.
- The row string must be stable, such as the row's id or natural key: a
  value copied to another row or field doesn't open.
- `Field("")` panics. A keyring and a field print their key ids, never
  their keys.

## Validation and computed values

- Modifiers check values at load time: `Required`, `Min`, `Max`, `Range`,
  `Len`, `Pattern`. **"Set" means non-zero**: `0`, `""` and `false` count
  as unset. So `Required` on a bool or int rejects false or 0. An explicit
  `0`, `""` or `false` in a later source (file, env var, flag) does replace
  a non-zero default, and the zero it leaves then counts as unset for
  `Required`, the other modifiers, `Validate` and rules. If zero must mean
  something, use an `Enum` or a range that leaves zero out.
- `.Validate(f)` and `.DefaultFunc(f)` take a **top-level exported
  function** in a package the generated code can import. It can't be in
  `main`, in the schema package, or in a package that imports `dsl`.
  Closures and methods fail at generate time.
- Rules go on a group: `.Rules(dsl.AtMostOne(a, b), dsl.Requires(a, b), dsl.RelevantIf(cert, tlsOn))`.
  The exclusive rules (AtMostOne, ExactlyOne, AllOrNone) need keys
  without non-zero defaults.
- Computed values: `Group(...).Computed("DSN")`, then write
  `func (g *dbGroup) DSN() string` in `internal/settings/settings.go`. The
  receiver is the group's unexported type, such as `*dbGroup` for
  `GoName("DB")` or `*schedulerRetryGroup` for a nested group; if you get
  it wrong, the generate error names the right one. The method joins the
  group's interface.
- Loading and writes report **every** problem at once, as `cfgx.Errors`
  (a `[]cfgx.Problem` of key, message, source and `Err`). `Err` is the
  error the key's `Validate` function returned, unchanged (nil for cfgx's
  own problems: parsing, constraints, required, rules). A settings page
  maps `Key` (`cfp.max_talks`) to its form field and shows `Err` there, so
  a validator returning an `errors.Key` error shows translated; it needn't
  repeat the validator as a form rule. `Message` is for logs. In an
  app with a store, match `p.Key == settings.KeyCfpMaxTalks.Path()`, not a
  literal.

## Mutable settings and the store

```go
var bolt = dsl.Path("bolt", "Store file").Default("app.db")
var Rate = dsl.Group("rate", "Rate limits",
	dsl.Int("limit", "Requests per second").Default(100).Min(1).Mutable(),
)
var App = dsl.App("app", "...", Rate, dsl.Group("storage", "Storage", bolt)).Store(bolt)
```

- A command that loads a mutable key gets the five methods below. A
  command declared `.WithStore()` without one gets only `Store()`,
  `Snapshot()` and `Close()`.
  - `Update(ctx, func(u *settings.Update) error, cfgx.By(who), cfgx.Reason(why))`,
    where `u.SetRateLimit(250)` and `u.ResetRateLimit()` make the
    changes. The whole configuration is validated, and the changes are
    stored with history in one transaction: all or nothing.
  - `OnChange(func(c settings.Change))`, with `c.Has(settings.KeyRateLimit)`
    and `c.Keys()`. Key variables are `Key` plus the getter's name, of
    type `settings.Key`: `rate_limit.rps`, pinned as above, gives
    `KeyRateLimitRPS`. Callbacks run in commit order, after the getters
    change, and may call Update.
  - `Store()`, the admin API: `Keys`, `List`, `Lookup`, `Get`, `Update`,
    `Reset`, `History`, and `DB()` for the app's own bbolt buckets in the same
    file. Never close the DB, and never write in `Bucket()`. It names
    a setting by its `Key`: `st.Get(settings.KeyRateLimit)`,
    `st.Update(ctx, map[settings.Key]string{settings.KeyRateLimit: "250"})`.
    A key of the app that this command doesn't load is an error, and so is
    the zero `Key`.
  - `Snapshot()`, a consistent read of several keys.
  - `Close()`.
- The store's path key can be in any group, though a `storage` group is
  the convention. Every command that has the store loads that key and
  gets its flag, even if it doesn't `Use` the group.
- `XCommand` closes the store after `run` returns, but **`LoadX` callers
  must `defer s.Close()`**.
- Only one process can hold the store. Another one waits a second, then
  fails with "store is held by a running process; stop it, or change
  settings through the application". The error isn't exported. A second
  command, such as an app's `seed`, has to wait for the server to stop.
  `config explain` opens it read-only and carries on with a warning.
- The records are protobuf since v0.4.0. A read-write open of a v0.3.x
  file upgrades it in place, and v0.3.x can't read the result, so copy the
  file before the first start if you might go back. Read stored values and
  history through `Get` and `History`, never from cfgx's bucket.
- To give a key a new meaning in a release, raise its `.Epoch(n)`.
  Values stored under the old epoch then go to history unused.
- Secret, File and SecretFile keys, the store's own path key, and command
  Args can't be Mutable.

## Translated labels (`App.Labels`)

A settings dashboard shows labels, and in the neozp framework every label is
an i18n key (see the i18n and genx skills). Add `.Labels()` to the App.
`cfgx gen` then also writes `zz_settings.labels.json` next to the generated
code: a `labels/v1` file with the label of every group, key and enum value.
cfgx writes no Go that imports i18n. genx runs cfgx and i18n's `labels`
generator, which writes `zz_settings_i18n.go`:

```yaml
# genx.yaml at the module root
version: 1

producers:
  - name: settings
    dir: internal/settings
    run:   [go, tool, cfgx, gen, ./schema]
    check: [go, tool, cfgx, gen, -check, ./schema]
    emits: [internal/settings/zz_settings.labels.json]
use:
  - github.com/epistemer/i18n: [labels]
```

- Step by step, for an app made with `cfgx init`: genx's README quickstart.
- Put `//go:generate go tool genx` in `main` (or another package genx
  doesn't write into) and drop the `cfgx gen` directive from the settings
  package.
- The generated Go has `L10n<Iface>` per group and `L10n<Getter>` per key
  (`L10nServer`, `L10nServerPort`), each `i18n.Key("settings.<path>",
  "<description>")`; enum values get `settings.<key path>.<value>`, whose
  English is the value, **unless the enum's Go type has a value-receiver
  `Label()` with no parameters and one result** (models' enums do): then
  the type's labels are the only ones, and cfgx writes none for the values.
- `settings.L10n(path)` finds any of them by its path: `k.Key.Path()` for
  a `k` of `Store().Keys()`, or `k.Key.Path() + "." + v` for each enum value
  `v` in `k.Enum`. It
  returns nil for a value whose type labels itself: fall back to the text,
  or label it through the type (`models.AllTalkLevelValues()`).
- `k.Format` is `store.FormatDateTime`, `store.FormatDate` or `""`: offer a
  date input from it, never by the key's name. Set it in the schema with
  `dsl.Text(...).Format(dsl.FormatDate)`; a `time.Time` key is date-time
  without a call.
- Command Args get no labels. The descriptions are the English text, so
  write them as UI labels ("Listen port"), not as notes to developers.
- Test with `genxtest.AssertGenerated`, which runs `cfgx gen -check`;
  `cfgxtest.AssertGenerated` looks for a `go:generate` line running cfgx in
  the package, which is gone.
- Dropping `.Labels()`: `cfgx gen` deletes the JSON file; genx then deletes
  the Go file it wrote.

## Tests

- `settings.Test(func(v *settings.Values) { v.Server.Port = 0; v.SMTP.Host = "x" })`
  returns `*settings.All`, which implements every group and tag
  interface. `Values` has one field per group, named like its getters'
  prefix (`v.RateLimit`), and that struct has one field per key
  (`v.RateLimit.RPS`). Nested groups nest. `go doc ./internal/settings Values`
  shows the exact layout. It reads no file, env var or flag, and leaves SecretFile and
  File keys empty unless the edit sets them.
- `settings.LoadServe(ctx, cfgx.WithArgs("--port", "1"), cfgx.WithEnv(map[string]string{...}), cfgx.WithFile(path))`
  loads through the real pipeline, without cobra. These three options only
  work with LoadX: BindRoot silently ignores them. WithFile also needs the
  app to declare `App.ConfigFile`.
- Without genx, `func TestGenerated(t *testing.T) { cfgxtest.AssertGenerated(t) }`
  in the settings package fails when the generated files are stale.
- seal: make a key in the test with `seal.GenerateKey()` and build the
  keyring with `seal.Parse(cfgx.NewSecret("test:" + key))`; never commit a
  real key.

## Gotchas that cost time

- **Build keys in package-level variable initializers, never in `init()`.**
  `init` runs after `var App = dsl.App(...)` has captured the groups, so
  the app generates with no keys and no error.
- Enum: Go infers T from the values. Typed constants, such as an sqlc
  enum, give a getter of that type, which must be exported from an
  importable package. `Default` and `Example` must be one of the values.
- Text: `dsl.Text("allow", "...", netip.Prefix{})`. The pointer to T must
  implement `encoding.TextUnmarshaler`, and `Default` or `Mutable` also
  need `MarshalText`. A `time.Time` key has the format `date-time`;
  `.Format(dsl.FormatDateTime)` or `.Format(dsl.FormatDate)` sets one for
  another type. The hint reaches the JSON Schema (`format`),
  `docs/CONFIG.md` and `store.KeyInfo.Format`.
- Lists in env vars and flags are comma-separated (`a,"b,c"`), and a flag
  may repeat. The layer that sets a list replaces it whole. StringMap
  takes `k=v,k2=v2`.
- Paths in the config file are relative to the file; paths in defaults,
  env vars and flags are relative to the working directory.
- `Store().Get` on a key of another command returns a plain error ("<key>
  isn't a key of this command"); there's no sentinel yet (proposal P6 in
  cfgx's docs/api-review.md). To tell a 404 from a 500, use `Lookup` first.
- A `store.KeyInfo` or `Setting` encodes to JSON with its key's path but
  doesn't decode back, since a `Key` has no `UnmarshalText`: a client
  declares its own type, with the key as a string.
- A Secret in an unexported field of a printed struct shows as an address,
  not the mask; the value still isn't printed.

## Working with Gemini (agy)

agy reads workspace skills from `.agents/skills/`, so this file has an
identical copy at `.agents/skills/cfgx/SKILL.md`, and the repository's
`GEMINI.md` tells Gemini to read it. When you brief Gemini on cfgx code, name
that path and ask it to read the file first; don't paste the file into the
brief.

## Keeping this skill current

This file lives in cfgx's repository at `.claude/skills/cfgx/SKILL.md`
(https://github.com/epistemer/cfgx), with an identical copy for agy at
`.agents/skills/cfgx/SKILL.md`. When the exported API changes, update this file
and [reference.md](reference.md) in the same pull request and copy both over
the `.agents` copies. When you
prepare a release, bump the "Written for" line and add the new tag to the
line "Release tags this skill is written for:". CI (neozp's
`tools/agents/check`) fails when the copies differ, when the API changed but
this file didn't, and when a release or a pushed tag isn't on that line. Apps vendor
it with neozp's `tools/skills/sync`.
