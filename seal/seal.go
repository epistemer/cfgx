package seal

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"github.com/epistemer/cfgx"
)

// KeySize is the length of a key, in bytes, once decoded.
const KeySize = 32

// version is the first byte of every sealed value.
const version = 1

// maxIDLen is the longest key id.
const maxIDLen = 32

var (
	// ErrKey reports a key that can't be used: a missing or malformed id, a
	// repeated id, or a secret that isn't 32 bytes in base64 or hex. Its
	// message names the key's id or position, never its value.
	ErrKey = errors.New("seal: bad key")
	// ErrUnknownKey reports a value sealed under a key the keyring doesn't
	// hold.
	ErrUnknownKey = errors.New("seal: the value was sealed under a key the keyring does not hold")
	// ErrFormat reports bytes that aren't a sealed value.
	ErrFormat = errors.New("seal: not a sealed value")
	// ErrOpen reports a sealed value that doesn't open: it was changed, or it
	// belongs to another row or another field.
	ErrOpen = errors.New("seal: the value does not open: it was changed, or belongs to another row or field")
)

// Key is one key of a [Keyring].
type Key struct {
	// ID names the key in every value it seals: 1 to 32 letters, digits,
	// dots, dashes or underscores, such as "2026-12".
	ID string
	// Secret is the key itself: 32 random bytes, in standard or URL-safe
	// base64 (padded or not) or in hex. [GenerateKey] makes one.
	Secret cfgx.Secret
}

// key holds its bytes in a closure, as cfgx.Secret does, so neither fmt
// nor reflection can print them.
type key struct {
	id  string
	raw func() []byte
}

// Keyring holds the keys that seal and open values. The first key is the
// current one: it seals every new value and makes every new hash. The others
// only open values and match hashes made under them.
//
// A Keyring is safe for use by many goroutines.
type Keyring struct {
	keys []*key // keys[0] is current; pointers, so a printed copy shows addresses
}

// New returns a keyring whose current key is current, which also opens values
// sealed under older.
func New(current Key, older ...Key) (*Keyring, error) {
	all := append([]Key{current}, older...)
	r := &Keyring{keys: make([]*key, 0, len(all))}
	seen := map[string]int{}
	for i, k := range all {
		if err := checkID(k.ID); err != nil {
			return nil, fmt.Errorf("%w: key %d: %v", ErrKey, i+1, err)
		}
		// Errors name a key by its place, never by its id: a key written
		// secret:id puts the secret where the id goes.
		if j, ok := seen[k.ID]; ok {
			return nil, fmt.Errorf("%w: keys %d and %d have the same id", ErrKey, j, i+1)
		}
		seen[k.ID] = i + 1
		raw, err := decodeKey(k.Secret.Reveal())
		if err != nil {
			return nil, fmt.Errorf("%w: key %d: %v", ErrKey, i+1, err)
		}
		r.keys = append(r.keys, &key{id: k.ID, raw: func() []byte { return raw }})
	}
	return r, nil
}

// Parse returns the keyring that s describes: keys as "id:secret", separated
// by commas or white space, the current key first. One config secret then
// holds the whole keyring, and a key is rotated by putting the new one first:
//
//	2026-12:q0dbZ4b8s1N5mWQ1Xc9i6m3S0x2l1JvYcI4kP7aLr0E=,2026-06:Kx...
func Parse(s cfgx.Secret) (*Keyring, error) {
	fields := strings.FieldsFunc(s.Reveal(), func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r'
	})
	if len(fields) == 0 {
		return nil, fmt.Errorf("%w: the keyring is empty", ErrKey)
	}
	keys := make([]Key, len(fields))
	for i, f := range fields {
		id, secret, ok := strings.Cut(f, ":")
		if !ok {
			return nil, fmt.Errorf("%w: entry %d is not id:secret", ErrKey, i+1)
		}
		keys[i] = Key{ID: id, Secret: cfgx.NewSecret(secret)}
	}
	return New(keys[0], keys[1:]...)
}

// GenerateKey returns a new random key in standard base64, ready for a
// [Key]'s Secret or a [Parse] entry.
func GenerateKey() (string, error) {
	b := make([]byte, KeySize)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(b), nil
}

// Current returns the id of the key that seals new values.
func (r *Keyring) Current() string { return r.keys[0].id }

// IDs returns the ids of the keyring's keys, the current one first.
func (r Keyring) IDs() []string {
	ids := make([]string, len(r.keys))
	for i, k := range r.keys {
		ids[i] = k.id
	}
	return ids
}

// Field returns the field called name, such as "stock_codes.secret". The
// name is bound to every value the field seals and every hash it makes, so
// two fields never share a value or a hash. Field derives the field's keys,
// so call it once per field, when the app starts.
//
// Field panics if name is empty, like [regexp.MustCompile] on a bad pattern:
// a field's name is written in the app's code.
func (r *Keyring) Field(name string) Field {
	if name == "" {
		panic("seal: a field needs a name")
	}
	f := Field{name: name, keys: make([]*fieldKey, len(r.keys))}
	for i, k := range r.keys {
		f.keys[i] = deriveField(k, name)
	}
	return f
}

// Field seals, opens and hashes the values of one field. The zero Field has
// no keys and refuses every call; get one from [Keyring.Field].
//
// A Field is safe for use by many goroutines.
type Field struct {
	name string
	keys []*fieldKey // keys[0] is current; pointers, so a printed copy shows addresses
}

type fieldKey struct {
	id   string
	aead cipher.AEAD
	mac  func() []byte // a closure, so fmt can't print the key
}

func deriveField(k *key, name string) *fieldKey {
	enc, err := hkdf.Key(sha256.New, k.raw(), nil, "cfgx/seal v1 aes-256-gcm "+name, KeySize)
	if err != nil {
		panic(err) // only a length beyond HKDF's limit fails
	}
	mac, err := hkdf.Key(sha256.New, k.raw(), nil, "cfgx/seal v1 hmac-sha256 "+name, KeySize)
	if err != nil {
		panic(err)
	}
	block, err := aes.NewCipher(enc)
	if err != nil {
		panic(err) // a 32-byte key is always valid
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		panic(err)
	}
	return &fieldKey{id: k.id, aead: aead, mac: func() []byte { return mac }}
}

// Name returns the field's name.
func (f Field) Name() string { return f.name }

// Seal seals plaintext under the current key, bound to this field and to row.
// The result starts with the key's id, and is 30 bytes plus the id longer
// than plaintext.
func (f Field) Seal(row string, plaintext []byte) ([]byte, error) {
	if len(f.keys) == 0 {
		return nil, fmt.Errorf("%w: the field has no keys", ErrKey)
	}
	return f.sealWith(f.keys[0], row, plaintext), nil
}

func (f Field) sealWith(k *fieldKey, row string, plaintext []byte) []byte {
	out := make([]byte, 0, 2+len(k.id)+k.aead.NonceSize()+len(plaintext)+k.aead.Overhead())
	out = append(out, version, byte(len(k.id)))
	out = append(out, k.id...)
	return k.aead.Seal(out, nil, plaintext, f.aad(k.id, row))
}

// Open returns the plaintext that sealed holds, if sealed was made by this
// field for row under a key the keyring holds.
func (f Field) Open(row string, sealed []byte) ([]byte, error) {
	k, body, err := f.split(sealed)
	if err != nil {
		return nil, err
	}
	plain, err := k.aead.Open(nil, nil, body, f.aad(k.id, row))
	if err != nil {
		return nil, ErrOpen
	}
	return plain, nil
}

// OpenSecret is [Field.Open] for a text value, returned as a [cfgx.Secret] so
// the value isn't printed or logged by mistake.
func (f Field) OpenSecret(row string, sealed []byte) (cfgx.Secret, error) {
	plain, err := f.Open(row, sealed)
	if err != nil {
		return cfgx.Secret{}, err
	}
	s := cfgx.NewSecret(string(plain))
	clear(plain)
	return s, nil
}

// Current reports whether sealed was made under the current key. A value
// that isn't current is re-sealed with [Field.Reseal].
func (f Field) Current(sealed []byte) (bool, error) {
	id, err := KeyID(sealed)
	if err != nil {
		return false, err
	}
	if len(f.keys) == 0 {
		return false, fmt.Errorf("%w: the field has no keys", ErrKey)
	}
	return id == f.keys[0].id, nil
}

// Reseal opens sealed and seals it again under the current key, for the same
// row. A value already sealed under the current key comes back unchanged,
// with changed false.
func (f Field) Reseal(row string, sealed []byte) (resealed []byte, changed bool, err error) {
	k, body, err := f.split(sealed)
	if err != nil {
		return nil, false, err
	}
	plain, err := k.aead.Open(nil, nil, body, f.aad(k.id, row))
	if err != nil {
		return nil, false, ErrOpen
	}
	defer clear(plain)
	if k.id == f.keys[0].id {
		return sealed, false, nil
	}
	return f.sealWith(f.keys[0], row, plain), true, nil
}

// Hash returns a keyed hash of value under the current key: the key's id, a
// colon and 64 hex digits. Equal values of one field hash alike under one
// key; without the key, a hash can't be tied to its value.
func (f Field) Hash(value []byte) (string, error) {
	if len(f.keys) == 0 {
		return "", fmt.Errorf("%w: the field has no keys", ErrKey)
	}
	return hashWith(f.keys[0], value), nil
}

// Hashes returns value's hash under every key, the current one first, for a
// lookup such as "where hash = any($1)" that also finds values hashed under
// an older key.
func (f Field) Hashes(value []byte) []string {
	out := make([]string, len(f.keys))
	for i, k := range f.keys {
		out[i] = hashWith(k, value)
	}
	return out
}

func hashWith(k *fieldKey, value []byte) string {
	m := hmac.New(sha256.New, k.mac())
	m.Write(value)
	return k.id + ":" + hex.EncodeToString(m.Sum(nil))
}

// KeyID returns the id of the key that sealed a value, without opening it.
func KeyID(sealed []byte) (string, error) {
	if len(sealed) < 2 || sealed[0] != version {
		return "", ErrFormat
	}
	n := int(sealed[1])
	if n == 0 || len(sealed) < 2+n {
		return "", ErrFormat
	}
	return string(sealed[2 : 2+n]), nil
}

// split finds the key that sealed a value and returns it with the nonce,
// ciphertext and tag that follow the header.
func (f Field) split(sealed []byte) (*fieldKey, []byte, error) {
	if len(f.keys) == 0 {
		return nil, nil, fmt.Errorf("%w: the field has no keys", ErrKey)
	}
	id, err := KeyID(sealed)
	if err != nil {
		return nil, nil, err
	}
	for _, k := range f.keys {
		if k.id == id {
			body := sealed[2+len(id):]
			if len(body) < k.aead.NonceSize()+k.aead.Overhead() {
				return nil, nil, ErrFormat
			}
			return k, body, nil
		}
	}
	return nil, nil, ErrUnknownKey
}

// aad binds the format's version, the key's id, the field and the row, each
// with its length, so no two of them can be shifted into one another.
func (f Field) aad(id, row string) []byte {
	b := make([]byte, 0, 16+len(id)+len(f.name)+len(row)+12)
	b = append(b, "cfgx/seal"...)
	b = append(b, version)
	b = binary.BigEndian.AppendUint32(b, uint32(len(id)))
	b = append(b, id...)
	b = binary.BigEndian.AppendUint32(b, uint32(len(f.name)))
	b = append(b, f.name...)
	b = binary.BigEndian.AppendUint32(b, uint32(len(row)))
	b = append(b, row...)
	return b
}

func checkID(id string) error {
	if id == "" {
		return errors.New("its id is empty")
	}
	if len(id) > maxIDLen {
		return fmt.Errorf("its id is longer than %d bytes", maxIDLen)
	}
	for _, c := range id {
		ok := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
			c == '.' || c == '-' || c == '_'
		if !ok {
			return errors.New("its id may hold only letters, digits, dots, dashes and underscores")
		}
	}
	return nil
}

// decodeKey decodes a key written in hex or base64. Its errors never hold the
// key.
func decodeKey(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, errors.New("its secret is not set")
	}
	if len(s) == 2*KeySize {
		if b, err := hex.DecodeString(s); err == nil {
			return b, nil
		}
	}
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding,
	} {
		if b, err := enc.DecodeString(s); err == nil {
			if len(b) != KeySize {
				return nil, fmt.Errorf("its secret is %d bytes, not %d", len(b), KeySize)
			}
			return b, nil
		}
	}
	return nil, errors.New("its secret is neither base64 nor hex")
}

var (
	_ fmt.Formatter  = Keyring{}
	_ fmt.Formatter  = Field{}
	_ slog.LogValuer = Keyring{}
	_ slog.LogValuer = Field{}
)

// String names the keyring's keys by id, never their values.
func (r Keyring) String() string {
	return "seal.Keyring{" + strings.Join(r.IDs(), ",") + "}"
}

// Format writes [Keyring.String] for every fmt verb.
func (r Keyring) Format(s fmt.State, _ rune) { _, _ = io.WriteString(s, r.String()) }

// LogValue logs [Keyring.String].
func (r Keyring) LogValue() slog.Value { return slog.StringValue(r.String()) }

// String names the field and its keys by id, never their values.
func (f Field) String() string {
	ids := make([]string, len(f.keys))
	for i, k := range f.keys {
		ids[i] = k.id
	}
	return "seal.Field{" + f.name + " " + strings.Join(ids, ",") + "}"
}

// Format writes [Field.String] for every fmt verb.
func (f Field) Format(s fmt.State, _ rune) { _, _ = io.WriteString(s, f.String()) }

// LogValue logs [Field.String].
func (f Field) LogValue() slog.Value { return slog.StringValue(f.String()) }
