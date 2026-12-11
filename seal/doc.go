// Package seal stores a secret field in a database without storing it in the
// clear: a prepaid card's code, a provider's credentials, recovery material.
//
// A value is sealed with AES-256-GCM under a key held outside the database,
// in configuration as a [cfgx.Secret]. The field's name and the row's identity
// are bound to the value as associated data, so a sealed value copied to
// another row, or to another field of the same row, does not open. Each
// sealed value starts with the id of the key that sealed it, so a [Keyring]
// holding the new key and the old ones opens every value while the old ones
// are re-sealed under the new key.
//
// A field is named once, when the app starts:
//
//	keys, err := seal.Parse(cfg.Secrets().SealKeys()) // "2026-12:<base64>,2026-06:<base64>"
//	codes := keys.Field("stock_codes.secret")
//
//	sealed, err := codes.Seal(row, []byte(code)) // store in a bytea column
//	plain, err := codes.Open(row, sealed)
//
// row is anything that names the row for as long as the value lives in it:
// its id, or a natural key such as a service and a serial. A value sealed
// before its row has an id is bound to the natural key.
//
// A field can also give a keyed hash of a value ([Field.Hash]), for finding a
// value or refusing a duplicate without storing it in the clear. A hash is
// made under the current key and starts with its id; [Field.Hashes] gives the
// value's hash under every key, for a lookup that still finds values hashed
// under an older key.
//
// Neither a [Keyring] nor a [Field] prints its keys: both are masked in every
// fmt verb and in log/slog, like [cfgx.Secret].
package seal
