# seal

Seals a field an app keeps in its database but never in the clear, under a
key from configuration. AES-256-GCM, bound to the field's name and the row,
with the key's id in each value so keys rotate.

```go
import "github.com/epistemer/cfgx/seal"

keys, err := seal.Parse(cfg.Secrets().SealKeys()) // a cfgx.Secret: "2026-12:<base64>,2026-06:<base64>"
codes := keys.Field("stock_codes.secret")         // once, at start-up

sealed, err := codes.Seal(row, []byte(code)) // store in a bytea column
plain, err := codes.Open(row, sealed)
hash, err := codes.Hash([]byte(code))         // "2026-12:<hex>", for a unique index
```

A new key: `seal.GenerateKey()` returns 32 random bytes in base64.

To rotate, put the new key first and keep the old ones; re-seal each value
whose `Current` is false with `Reseal`, then drop the old key. Look values up
with `Hashes`, which gives the hash under every key.

The contract is interface §7.1.1 and [ADR 0012](../docs/adr/0012-sealed-fields.md).
