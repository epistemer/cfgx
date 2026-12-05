# ADR 0011: A key format hint

| | |
|---|---|
| Status | Accepted (2026-12-05) |
| Roadmap item | M14, released in v0.5.0 |
| Decided by | epistemer, on 2026-12-05 (neozp D16): "a key format hint in the DSL". The shape is Claude's, under [ownership.md](../ownership.md) |

## Context

Confab's settings pages (one per top-level group with a mutable key) are
built from `store.Keys()`: path, kind, enum, JSON Schema, current value. A
`dsl.Text[time.Time]` key such as `cfp.closes_at` has the kind "text", and
its JSON Schema said only `{"type": "string"}`, so the page could not tell a
time from any other text and the app named the key in code (`timeKeys`) to
get a date-and-time input (Confab's finding F83).

## Decision

1. `ir.Key` gains `Format`, a string from a closed set that is the JSON
   Schema `format` of the same name: `date-time` and `date`. (`time` is left
   out: JSON Schema's `time` needs a UTC offset, which a time of day
   such as `09:00:00` has not, and nothing asks for it.)
2. `dsl.TextKey.Format(dsl.TextFormat)` sets it. A `time.Time` Text key has
   `date-time` without a call: the type says so, and the RFC 3339 text
   `time.Time` writes is that format. It can have no other, because it
   parses only that. An unknown value, or `date` on a `time.Time`, is a
   generate-time problem, and the generator refuses a format on any other
   kind.
3. The hint reaches the key's JSON Schema, `engine.Key.FormatHint`,
   `storage.KeyInfo.Format` and `store.KeyInfo.Format`, and the reference
   docs' type column (`time (date-time)`). The admin schema (`KeyInfo.Schema`)
   says `{"type": "string", "format": "date-time"}`. The config file's schema
   also accepts `""`, which the loader reads as not set (A4), so a file that
   clears a value stays valid.
4. The IR version moves from 20 to 21: a schema built against an older cfgx
   would otherwise lose the hint without a word.

The format is only a hint. Parsing, validation, defaults and the file
formats are as before.

## Alternatives

- **A free-form string.** Rejected: a closed set a consumer can switch on is
  the point, and the set grows by amendment like the kinds.
- **A new kind (`dsl.Time`).** Rejected: `Text[time.Time]` already parses and
  writes it; a kind would split two spellings of one thing and add a getter
  type the generated code already has.
- **`KeyInfo.GoType`.** Rejected: a Go type name tells a page nothing about
  the input, and exports a detail of the schema's package.
- **Only inferring from `time.Time`.** Rejected: a type whose text is a date
  (a civil date) needs to say so.

## Consequences

- Apps with a `time.Time` Text key regenerate once: the lock file gets
  `"format": "date-time"` and the IR version, the JSON Schema gets `format`.
- A settings page reads `KeyInfo.Format` and offers the right input; Confab
  deletes `timeKeys`.
- A hint for another text kind (email, a colour) is an amendment with the
  same shape.
