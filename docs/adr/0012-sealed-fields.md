# ADR 0012: Sealed fields, a nested module

| | |
|---|---|
| Status | Accepted (2026-12-11), overturnable by epistemer |
| Roadmap item | M15, the module `seal`, released as `seal/v0.1.0` |
| Decided by | Claude, under neozp D19 (an additive change is the package's call). Asked for in [neozp#31](https://github.com/epistemer/neozp/issues/31), from ZaynPay's FN-25 |

## Context

Some apps keep secrets that must be in their database but never in the
clear: a prepaid card's code, recovery material. The usual answer is
authenticated encryption with the row's identity as associated data, under a
key kept outside the database. cfgx already holds that key, as a `Secret`, and
nothing in neozp sealed a value with it, so ZaynPay wrote its own AES-GCM
helpers. neozp#31 asks for `Seal` and `Open`, a key id in each value so keys
can rotate, and the key read from cfgx and never shown.

## Options

- **Where it lives.** (a) A nested module of cfgx, `github.com/epistemer/cfgx/seal`:
  its keys are cfgx `Secret`s, it opens a text value as a `Secret`, and an app
  that uses it already has cfgx. cfgx's root module doesn't change. (b) A
  repository of its own: one more package to release, for about 300 lines.
  (c) A column type in models: a column's `Scan` doesn't know its row, so the
  row binding the issue asks for would be lost. Chosen: (a), like auth's nested
  modules `approval` and `accesspg`. Moving it later is a path change only.
- **The cipher.** AES-256-GCM, as the issue asks, with a random 96-bit nonce
  per value (`cipher.NewGCMWithRandomNonce`). XChaCha20-Poly1305 would allow
  more values per key, but needs `golang.org/x/crypto`; at one key per field,
  GCM's limit of about 2^32 values per key is far beyond an app's rows, and a
  rotation starts a new count.
- **Keys per field.** Each field derives its own AES key and HMAC key from the
  configured key with HKDF-SHA-256, the field's name in the info. Two fields
  never share a cipher key, and a hash never shares a key with a cipher.
- **What is bound.** The format's version, the key's id, the field's name and
  the row, each with its length, as GCM's associated data. A value copied to
  another row or field, or relabelled with another key's id, doesn't open.
- **The format.** `1 | len(id) | id | nonce(12) | ciphertext | tag(16)`, in a
  `bytea` column. The id is readable without the key, so a query or a job
  finds the values still under an old key.
- **Keys in configuration.** One `Secret` holds the whole keyring as
  `id:key` entries, the current one first (`Parse`), or the app builds it from
  separate keys (`New`). A key is 32 bytes in base64 or hex.
- **Hashes.** A field also gives an HMAC-SHA-256 of a value, prefixed with the
  key's id, for refusing a duplicate or finding a value without storing it in
  the clear. `Hashes` gives the hash under every key, so a lookup still finds a
  value hashed before a rotation.

## Decision

A nested module `seal` with `New`, `Parse`, `GenerateKey`, a `Keyring` whose
first key seals, and a `Field` per named field with `Seal`, `Open`,
`OpenSecret`, `Current`, `Reseal`, `Hash` and `Hashes`. Neither a keyring nor
a field prints a key, in any `fmt` verb or in `log/slog`.

## Consequences

- An app seals a value before it writes the row, bound to the row's id or its
  natural key, and re-seals old values under a new key with a job of its own
  (`Current`, `Reseal`).
- The interface gains §7.6 and amendment A20. The root module is unchanged,
  so no cfgx release is needed; `seal` is tagged `seal/v0.1.0`.
- CI vets, tests and fuzzes the module on its own.
