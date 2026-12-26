# cfgx v0.6.0 reference

With seal v0.1.1. `go doc github.com/epistemer/cfgx/dsl <Name>` has the
authoritative text for anything here; docs/interface.md in
https://github.com/epistemer/cfgx is the contract.

## Key types (`dsl`)

| Constructor | Getter returns | Text form (env var, flag, file) |
|---|---|---|
| `Bool` | `bool` | `true`/`false`; the flag is `--x` or `--x=false` |
| `Int`, `Int64`, `Uint`, `Float` | `int`, `int64`, `uint`, `float64` | a number |
| `String` | `string` | as is |
| `Duration` | `time.Duration` | needs a unit: `90s`, `5m`. A bare number other than 0 is rejected |
| `ByteSize` | `int64` | `512KB` (×1000), `1MiB` (×1024), or plain bytes |
| `URL` | `*url.URL` (nil when unset) | an absolute URL; its password is redacted in messages |
| `Location` | `*time.Location` (nil when unset) | an IANA name, `UTC` or `Local`. Images built `FROM scratch` need `import _ "time/tzdata"` |
| `Path` | `string` (cleaned) | in the file, relative to the file's directory; elsewhere, relative to the working directory |
| `File` | `[]byte`, the file's contents | a path. Read at load, at most 16 MiB; an empty file counts as unset |
| `Secret` | `cfgx.Secret` | env `<ENV>` or `<ENV>_FILE`, or the file. No flag |
| `SecretFile` | `cfgx.Secret`, the file's contents | a path, at most 1 MiB |
| `Strings`, `Ints`, `Durations` | `[]string`, `[]int`, `[]time.Duration` | comma-separated (`a,"b,c"`), the flag repeatable; a YAML list in the file |
| `StringMap` | `map[string]string` | `k=v,k2=v2`, the flag repeatable; a YAML map in the file |
| `Enum(name, desc, values ...T)` | `T`, inferred | the value's text: MarshalText, the string, String(), or Go syntax |
| `Text(name, desc, zero T)` | `T` | UnmarshalText; empty text means T's zero value. `.Format(dsl.FormatDateTime` or `dsl.FormatDate)` says what the text holds; a `time.Time` key is `date-time` without it |

## Modifiers on every key

| Modifier | Effect |
|---|---|
| `Default(v)` / `DefaultFunc(f)` | The default; DefaultFunc calls a top-level exported func, such as `runtime.NumCPU`, at load time. Use one or the other |
| `Example(v)` | Shown in example files instead of the default |
| `Required()` | Loading fails if the value is still zero after every source |
| `Validate(f func(G) error)` | Runs after the built-in checks, only when the key is set and relevant |
| `Alias(oldPaths...)` | The old file key, env var and flag still work, with a deprecation warning |
| `Deprecated(msg)` | Setting the key warns with msg |
| `Env(name)`, `Flag(name)`, `Key(name)`, `GoName(seg)`, `Short('p')` | Override the derived names |
| `Hidden()` | Left out of `--help` and the example file; the generated docs still list it |
| `Sources(dsl.FromFlag, dsl.FromEnv, dsl.FromFile)` | Limits where the value may come from |
| `Tags(tags...)` | Adds the key to tag interfaces |
| `Complete(dsl.Files("*.pem") / dsl.Dirs() / dsl.CompleteFunc(f))` | Shell completion; Enums complete their values without it |
| `Mutable()`, `Epoch(n)` | A runtime-writable key, kept in the store; raising the epoch discards stored values from older epochs |

On the ordered kinds (Int, Int64, Uint, Float, Duration, ByteSize):
`Min`, `Max`, `Range(min, max)`. On String: `Len(min, max)`, and
`Pattern(re)`, which must match the whole value. On Text: `Format(f)`
(v0.5.0).

## App, Group, Command, Tag

| Call | Effect |
|---|---|
| `dsl.App(name, desc, groups...)` | Exactly one per schema. The env prefix defaults to the upper-cased name |
| `.EnvPrefix("SHOP")`, `.Initialisms("OTP", ...)` | Naming |
| `.ConfigFile("config", ".", "$HOME/.shop", "/etc/shop")` | Searches for `config.yaml`, `.yml` or `.json`; the first directory with a match wins. `--config` or `SHOP_CONFIG` names a file, which must then exist |
| `.Formats(dsl.YAML)` | Restricts the file formats |
| `.Global(groups...)` | Every command gets these keys, as persistent flags |
| `.Store(pathKey)` | The bbolt file for Mutable keys; pathKey must be a static `Path` key |
| `.Labels()` | Also write `zz_<pkg>.labels.json`, the label of every group, key and enum value as `labels/v1`; genx turns it into `zz_<pkg>_i18n.go` with i18n's `labels` generator |
| `dsl.Group(name, desc, members...)` | Members are keys and nested groups |
| `.GoName("DB")`, `.FlagPrefix("")`, `.Tags(t...)`, `.Rules(r...)`, `.Computed("DSN", ...)` | Naming, tags, rules, hand-written methods |
| `dsl.Command("Serve")` | A config profile; generates `settings.Serve`, `ServeCommand` and `LoadServe` |
| `.Uses(groupsOrTags...)`, `.Args(keys...)`, `.WithStore()` | Scope, flag-only arguments, the store without a mutable key |
| `dsl.Tag("Mailer", desc)` | An interface of the getters of every key tagged with it |

Rules: `AtMostOne(keys...)`, `ExactlyOne(keys...)`, `AllOrNone(keys...)`;
`Requires(a, b)`, where b is required when a is set; and
`RelevantIf(a, b)`, where a is loaded and validated only when b is set,
and every command that loads a also loads b.

## Generated (package `settings`)

| Identifier | What |
|---|---|
| `Server`, `DB`, `Mailer`, ... | Group and tag interfaces of getters |
| `*Serve` | A command's configuration: its getters, `Args()` (cobra's positional arguments), and the store methods below if it has the store |
| `ServeCommand(cmd *cobra.Command, run func(context.Context, *Serve) error) *cobra.Command` | Binds the command's flags and loads its configuration before run |
| `LoadServe(ctx, opts...) (*Serve, error)` | Loads without cobra; Close it if the command has the store |
| `BindRoot(root, opts...)` | Adds `--config` and the global flags; call before Execute |
| `ConfigCommand()` | `config init`, `print`, `explain`, `validate`, `schema`, `env` |
| `Test(edit func(*Values)) *All`, `Values`, `All` | Test configuration from defaults; `Values` nests one struct per group (`v.RateLimit.RPS`) |
| `Update` (`SetX`, `ResetX`), `Key`/`KeyX`, `Change` (`Has`, `Keys`) | Writing mutable settings. X is the getter's name: `SetRateLimitRPS`, `KeyRateLimitRPS`. `type Key = store.Key`; an app with a store gets a `KeyX` variable for every key of its groups, static ones too, and `KeyX.Path()` is what `cfgx.Problem.Key` holds (v0.6.0) |
| `s.Update(ctx, fn, opts...)`, `s.OnChange(fn)` | On commands that load a mutable key |
| `s.Store()`, `s.Snapshot()`, `s.Close()` | On commands that have the store |
| `L10nX` (`L10nServer`, `L10nServerPort`), `L10n(path) i18n.TKer` | With `App.Labels`, written by i18n's generator through genx: labels `settings.<path>`; enum values `settings.<key path>.<value>`, found by `L10n` only, and none when the enum's type has `Label()` |

## Package `cfgx`

- `Secret`: `NewSecret`, `Reveal`, `Bytes`, `IsSet`, `Equal(string)`; it
  masks in every encoder and formatter.
- Load options: `WithLogger(*slog.Logger)` (BindRoot and LoadX);
  `WithArgs(...)`, `WithEnv(map)` and `WithFile(path)` (LoadX only).
- Write options: `By(who)`, `Reason(why)`.
- `Errors` (`[]Problem{Key, Message, Source, Err}`), returned by loading and
  writing. `Err` is the key's `Validate` error, unchanged; nil for cfgx's
  own problems.

## Package `store` (`s.Store()`)

- `Keys() []KeyInfo` and `List() []Setting`: every key of the command,
  with secrets masked. `Get(key) (Setting, error)`; an unknown key's error
  is plain text, with no sentinel. Key arguments are a `Key`: pass
  `settings.KeyX` or a `KeyInfo.Key`.
- `Lookup(path) (Key, bool)`: the command's key with that path, for text from
  a form or a URL; false when there is none.
- `Key` (a struct): `Path()`, `String()`, `IsZero()`, `MarshalText` (the
  path), and no `UnmarshalText`. `NewKey(path)` is for generated code. Every
  `Store` method that takes a `Key` refuses the zero one.
- `Setting`: KeyInfo (`Key`, `Description`, `Type`, `Mutable`,
  `Default`, `Enum`, `Schema`, `Tags`, `Format`: `store.FormatDateTime`
  (`date-time`), `store.FormatDate` (`date`) or empty, v0.5.0), plus `Value` (a mutable key's canonical text; a static key's value as
  `config explain` shows it, secrets masked),
  `Source` (display text), `Shadowed`, `Change *Record` and `Invalid`.
- `Update(ctx, map[Key]string, opts...) error` and `Reset(ctx, []Key, opts...) error`
  write canonical text, all or nothing. Writing back the `Value` that `Get`
  returned changes nothing.
- `History(key, limit) ([]Record, error)`: newest first, at most 1000 kept. A
  `Record` has `Value`, `Epoch`, `UpdatedAt`, `UpdatedBy`, `Reason` and
  `Reset`.
- `DB()` is the shared `*bbolt.DB` for the app's own buckets; `Bucket()`
  names cfgx's, which the app must not write. cfgx's records in it are
  protobuf (`meta/format` 2, v0.4.0; v0.3.x wrote JSON). A read-write open
  of an old file upgrades it in place; a downgrade isn't supported, so copy
  the file before the first start on v0.4.0 if you might go back. Don't
  read cfgx's buckets yourself: use `History` and `Get`.

## Package `seal` (`github.com/epistemer/cfgx/seal`, its own module)

| Identifier | What |
|---|---|
| `Parse(cfgx.Secret) (*Keyring, error)` | A keyring from `"id:key,id:key"`, the current key first |
| `New(current Key, older ...Key) (*Keyring, error)`, `Key{ID string; Secret cfgx.Secret}` | A keyring from separate keys. A key is 32 bytes (`KeySize`) in base64 or hex; an id is 1–32 of letters, digits, `.`, `-`, `_` |
| `GenerateKey() (string, error)` | A new key, base64 |
| `KeyID(sealed) (string, error)` | The id a value was sealed under, without the key |
| `r.Field(name) Field`, `r.Current() string`, `r.IDs() []string` | A field's keys, derived once at start-up (an empty name panics); the current key's id; every id, current first |
| `f.Seal(row, plain) ([]byte, error)`, `f.Open(row, sealed) ([]byte, error)`, `f.OpenSecret(row, sealed) (cfgx.Secret, error)` | Seal under the current key, bound to the field's name and row; open to `[]byte` or a `cfgx.Secret` |
| `f.Current(sealed) (bool, error)`, `f.Reseal(row, sealed) (out, changed, err)` | Rotation: is it under the current key; re-seal it under the current key |
| `f.Hash(value) (string, error)`, `f.Hashes(value) []string` | Keyed HMAC-SHA-256, `"id:hex"`, under the current key; under every key, for lookups across a rotation |
| `ErrKey`, `ErrUnknownKey`, `ErrFormat`, `ErrOpen` | Sentinels for `errors.Is` |

`engine` is for generated code only and has no compatibility promise:
never import it.
