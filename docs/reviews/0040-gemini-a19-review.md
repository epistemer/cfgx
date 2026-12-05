# Review 0040: Gemini review of A19 (a key format hint)

| | |
|---|---|
| Date | 2026-12-05 |
| Roadmap item | M14 / A19, cross-model review before merge |
| Reviewer | Gemini 4 Carbon (Medium) for the first round (about 60k tokens), Carbon (High) for the second (about 62k); Argon isn't offered by agy. Each got only the diff and a short spec, in a scratch folder |
| Scope | The diff (dsl, ir, gen, engine, storage, store, tests) and the A19 spec |
| Result | Round 1: 6 findings, 4 fixed, 1 partly, 1 declined. Round 2: 4 findings, 2 fixed, 2 rejected with reasons |

## Round 1

| ID | Severity | Finding | Resolution |
|----|----------|---------|------------|
| F01 | Major | `FormatTime` is a wall-clock time without an offset, but JSON Schema's `time` requires one. | Fixed: `FormatTime` is dropped. The set is `date-time` and `date`; nothing asks for a time of day. |
| F02 | Major | `Format(FormatDate)` on a `time.Time` key makes a key that rejects every value its format admits. | Fixed: a `time.Time` key has `date-time` and no other, in the DSL and again in the generator for IR from another producer. |
| F03 | Major | The inferred `date-time` makes `""` invalid in the config file's schema, though the loader reads it as unset. | Fixed: the file schema accepts a string of that format, `""`, or null; the admin schema stays plain. |
| F04 | Minor | The generator doesn't check the format against kind or the closed set. | Fixed: `checkFormat`, at both `Build` paths. |
| F05 | Minor | No generator tests; the store test mixes a duration key with a hint. | Fixed in part: `TestKeyFormat` and two error cases; the store test is a plumbing test and says so. |
| F06 | Minor | No exported constants in `store`; completion and `--help` ignore the format. | Constants added (`store.FormatDateTime`, `FormatDate`). Declined for completion and help: a Text key's flag already completes file names and shows its type, with or without a format. |

## Round 2 (the fixed diff)

| ID | Severity | Finding | Resolution |
|----|----------|---------|------------|
| F07 | Major | The file schema drops `null` for formatted keys. | Rejected: the nullable branch appends `{"type":"null"}` to the `anyOf`; `TestKeyFormat` asserts the exact schema. |
| F08 | Minor | A default isn't validated against the format. | Rejected: the format is a hint, and a default round-trips through the type's own text. A type whose text disagrees with its declared format is the author's to fix. |
| F09 | Minor | The generator doesn't enforce the `time.Time` invariant on IR. | Fixed (see F02). |
| F10 | Minor | `FormatDateTime`'s comment still said "unless Format says otherwise". | Fixed. |
