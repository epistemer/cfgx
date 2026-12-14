package seal_test

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/epistemer/cfgx"
	"github.com/epistemer/cfgx/seal"
)

func keyOf(b byte) string {
	return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, seal.KeySize))
}

func ring(t *testing.T, spec string) *seal.Keyring {
	t.Helper()
	r, err := seal.Parse(cfgx.NewSecret(spec))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSealOpen(t *testing.T) {
	f := ring(t, "k1:"+keyOf(1)).Field("stock_codes.secret")
	for _, plain := range [][]byte{nil, {}, []byte("1234-5678-9012"), bytes.Repeat([]byte("x"), 1<<16)} {
		sealed, err := f.Seal("7/SER-1", plain)
		if err != nil {
			t.Fatal(err)
		}
		if len(plain) > 4 && bytes.Contains(sealed, plain) {
			t.Fatal("the plaintext is in the sealed value")
		}
		if got := len(sealed); got != len(plain)+30+len("k1") {
			t.Errorf("sealed %d bytes into %d", len(plain), got)
		}
		got, err := f.Open("7/SER-1", sealed)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, plain) {
			t.Errorf("opened %q, want %q", got, plain)
		}
	}
}

func TestEachSealIsNew(t *testing.T) {
	f := ring(t, "k1:"+keyOf(1)).Field("f")
	a, _ := f.Seal("1", []byte("same"))
	b, _ := f.Seal("1", []byte("same"))
	if bytes.Equal(a, b) {
		t.Fatal("two seals of one value are equal: the nonce is not random")
	}
}

func TestBoundToRowAndField(t *testing.T) {
	r := ring(t, "k1:"+keyOf(1))
	codes, other := r.Field("stock_codes.secret"), r.Field("providers.credentials")
	sealed, err := codes.Seal("7", []byte("code"))
	if err != nil {
		t.Fatal(err)
	}
	for name, open := range map[string]func() ([]byte, error){
		"another row":         func() ([]byte, error) { return codes.Open("8", sealed) },
		"a row with a prefix": func() ([]byte, error) { return codes.Open("77", sealed) },
		"another field":       func() ([]byte, error) { return other.Open("7", sealed) },
	} {
		if _, err := open(); !errors.Is(err, seal.ErrOpen) {
			t.Errorf("%s: %v, want ErrOpen", name, err)
		}
	}
}

func TestTamperingIsRefused(t *testing.T) {
	f := ring(t, "k1:"+keyOf(1)+" k2:"+keyOf(2)).Field("f")
	sealed, _ := f.Seal("1", []byte("value"))
	for i := 2; i < len(sealed); i++ {
		c := bytes.Clone(sealed)
		c[i] ^= 0x01
		if _, err := f.Open("1", c); err == nil {
			t.Errorf("byte %d flipped and the value still opened", i)
		}
	}
	// The header names k1. Relabelled as k2, the value must not open.
	c := bytes.Clone(sealed)
	c[3] = '2'
	if _, err := f.Open("1", c); !errors.Is(err, seal.ErrOpen) {
		t.Errorf("relabelled: %v, want ErrOpen", err)
	}
	if _, err := f.Open("1", sealed[:len(sealed)-1]); !errors.Is(err, seal.ErrOpen) {
		t.Errorf("cut short: %v, want ErrOpen", err)
	}
}

func TestBadInput(t *testing.T) {
	f := ring(t, "k1:"+keyOf(1)).Field("f")
	for name, in := range map[string][]byte{
		"empty":       nil,
		"one byte":    {1},
		"version 2":   {2, 2, 'k', '1'},
		"no id":       {1, 0},
		"id too long": {1, 9, 'k'},
		"no body":     {1, 2, 'k', '1'},
		"short body":  append([]byte{1, 2, 'k', '1'}, make([]byte, 27)...),
	} {
		if _, err := f.Open("1", in); !errors.Is(err, seal.ErrFormat) {
			t.Errorf("%s: %v, want ErrFormat", name, err)
		}
	}
	other := ring(t, "k9:"+keyOf(9)).Field("f")
	sealed, _ := other.Seal("1", []byte("v"))
	if _, err := f.Open("1", sealed); !errors.Is(err, seal.ErrUnknownKey) {
		t.Errorf("unknown key: %v, want ErrUnknownKey", err)
	}
	var zero seal.Field
	if _, err := zero.Seal("1", nil); !errors.Is(err, seal.ErrKey) {
		t.Errorf("zero field: %v, want ErrKey", err)
	}
	if _, err := zero.Open("1", sealed); !errors.Is(err, seal.ErrKey) {
		t.Errorf("zero field open: %v, want ErrKey", err)
	}
}

func TestRotation(t *testing.T) {
	old := ring(t, "2026-06:"+keyOf(1)).Field("f")
	sealed, _ := old.Seal("1", []byte("value"))
	oldHash, _ := old.Hash([]byte("value"))

	rotated := ring(t, "2026-12:"+keyOf(2)+",2026-06:"+keyOf(1)).Field("f")
	if got, err := rotated.Open("1", sealed); err != nil || string(got) != "value" {
		t.Fatalf("old value under the rotated keyring: %q, %v", got, err)
	}
	if cur, _ := rotated.Current(sealed); cur {
		t.Error("an old value reads as current")
	}
	resealed, changed, err := rotated.Reseal("1", sealed)
	if err != nil || !changed {
		t.Fatalf("reseal: changed %v, %v", changed, err)
	}
	if id, _ := seal.KeyID(resealed); id != "2026-12" {
		t.Errorf("resealed under %q", id)
	}
	if cur, _ := rotated.Current(resealed); !cur {
		t.Error("a resealed value isn't current")
	}
	again, changed, err := rotated.Reseal("1", resealed)
	if err != nil || changed || !bytes.Equal(again, resealed) {
		t.Errorf("a current value was resealed: changed %v, %v", changed, err)
	}
	if _, _, err := rotated.Reseal("2", sealed); !errors.Is(err, seal.ErrOpen) {
		t.Errorf("reseal for another row: %v, want ErrOpen", err)
	}

	hashes := rotated.Hashes([]byte("value"))
	if len(hashes) != 2 || hashes[1] != oldHash || !strings.HasPrefix(hashes[0], "2026-12:") {
		t.Errorf("hashes %v, the old one %s", hashes, oldHash)
	}
	if h, _ := rotated.Hash([]byte("value")); h != hashes[0] {
		t.Errorf("Hash %s, Hashes[0] %s", h, hashes[0])
	}
}

func TestHash(t *testing.T) {
	r := ring(t, "k1:"+keyOf(1))
	a, b := r.Field("a"), r.Field("b")
	h1, _ := a.Hash([]byte("value"))
	h2, _ := a.Hash([]byte("value"))
	if h1 != h2 {
		t.Error("a hash is not stable")
	}
	if !strings.HasPrefix(h1, "k1:") || len(h1) != 3+64 {
		t.Errorf("hash %q", h1)
	}
	if hb, _ := b.Hash([]byte("value")); hb == h1 {
		t.Error("two fields share a hash")
	}
	if h3, _ := a.Hash([]byte("other")); h3 == h1 {
		t.Error("two values share a hash")
	}
	other := ring(t, "k1:"+keyOf(3)).Field("a")
	if h4, _ := other.Hash([]byte("value")); h4 == h1 {
		t.Error("two keys with one id share a hash")
	}
}

func TestOpenSecret(t *testing.T) {
	f := ring(t, "k1:"+keyOf(1)).Field("f")
	sealed, _ := f.Seal("1", []byte("s3cret"))
	s, err := f.OpenSecret("1", sealed)
	if err != nil || !s.Equal("s3cret") {
		t.Fatalf("OpenSecret: %v", err)
	}
	if fmt.Sprint(s) == "s3cret" {
		t.Error("the secret prints")
	}
}

func TestKeyForms(t *testing.T) {
	raw := bytes.Repeat([]byte{0xfb}, seal.KeySize) // base64 with + and /, url-safe with - and _
	sealed, _ := ring(t, "k:"+hex.EncodeToString(raw)).Field("f").Seal("1", []byte("v"))
	for _, enc := range []string{
		hex.EncodeToString(raw),
		strings.ToUpper(hex.EncodeToString(raw)),
		base64.StdEncoding.EncodeToString(raw),
		base64.RawStdEncoding.EncodeToString(raw),
		base64.URLEncoding.EncodeToString(raw),
		base64.RawURLEncoding.EncodeToString(raw),
	} {
		r, err := seal.New(seal.Key{ID: "k", Secret: cfgx.NewSecret(" " + enc + "\n")})
		if err != nil {
			t.Errorf("%s: %v", enc, err)
			continue
		}
		if _, err := r.Field("f").Open("1", sealed); err != nil {
			t.Errorf("%s: another key: %v", enc, err)
		}
	}
	g, err := seal.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := seal.New(seal.Key{ID: "g", Secret: cfgx.NewSecret(g)}); err != nil {
		t.Errorf("a generated key: %v", err)
	}
}

func TestBadKeys(t *testing.T) {
	good := cfgx.NewSecret(keyOf(1))
	for name, keys := range map[string][]seal.Key{
		"no id":      {{Secret: good}},
		"long id":    {{ID: strings.Repeat("a", 33), Secret: good}},
		"colon":      {{ID: "a:b", Secret: good}},
		"space":      {{ID: "a b", Secret: good}},
		"unset":      {{ID: "a"}},
		"short":      {{ID: "a", Secret: cfgx.NewSecret(base64.StdEncoding.EncodeToString(make([]byte, 16)))}},
		"not base64": {{ID: "a", Secret: cfgx.NewSecret("not a key!")}},
		"repeated":   {{ID: "a", Secret: good}, {ID: "a", Secret: cfgx.NewSecret(keyOf(2))}},
	} {
		if _, err := seal.New(keys[0], keys[1:]...); !errors.Is(err, seal.ErrKey) {
			t.Errorf("%s: %v, want ErrKey", name, err)
		}
	}
	for _, spec := range []string{"", " , ", "k1" + keyOf(1), "k1:" + keyOf(1) + ",bad"} {
		if _, err := seal.Parse(cfgx.NewSecret(spec)); !errors.Is(err, seal.ErrKey) {
			t.Errorf("Parse(%q): %v, want ErrKey", spec, err)
		}
	}
	if r := ring(t, "\n a:"+keyOf(1)+"\n\tb:"+keyOf(2)+",\n"); r.Current() != "a" || len(r.IDs()) != 2 {
		t.Errorf("parsed %v", r.IDs())
	}
}

// No error, print or log line holds a key.
func TestKeysNeverShow(t *testing.T) {
	k1 := keyOf(0x41) // "QUFB..."
	bad := "not-a-key-but-secret-text"
	r := ring(t, "k1:"+k1)
	f := r.Field("f")

	var shown []string
	_, err := seal.Parse(cfgx.NewSecret("k1:" + bad))
	shown = append(shown, err.Error())
	_, err = seal.New(seal.Key{ID: "k", Secret: cfgx.NewSecret(bad)})
	shown = append(shown, err.Error())
	type holder struct {
		Ring  *seal.Keyring
		Field seal.Field
		ring  seal.Keyring
		field seal.Field
	}
	h := holder{Ring: r, Field: f, ring: *r, field: f}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d"} {
		shown = append(shown, fmt.Sprintf(verb, r), fmt.Sprintf(verb, *r), fmt.Sprintf(verb, f), fmt.Sprintf(verb, h))
	}
	var buf bytes.Buffer
	slog.New(slog.NewTextHandler(&buf, nil)).Info("x", "ring", r, "field", f, "holder", h)
	slog.New(slog.NewJSONHandler(&buf, nil)).Info("x", "ring", r, "field", f)
	shown = append(shown, buf.String())
	j, _ := json.Marshal(h)
	shown = append(shown, string(j))

	raw := bytes.Repeat([]byte{0x41}, seal.KeySize)
	for _, s := range shown {
		for _, leak := range []string{k1, bad, string(raw), hex.EncodeToString(raw), fmt.Sprint(raw)} {
			if strings.Contains(s, leak) {
				t.Errorf("a key shows in %q", s)
			}
		}
	}
	if got := fmt.Sprint(r); got != "seal.Keyring{k1}" {
		t.Errorf("printed %q", got)
	}
	if got := fmt.Sprint(f); got != "seal.Field{f k1}" {
		t.Errorf("printed %q", got)
	}
}

func TestFieldNeedsAName(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("an unnamed field didn't panic")
		}
	}()
	ring(t, "k1:"+keyOf(1)).Field("")
}

func TestKeyID(t *testing.T) {
	f := ring(t, "2026-12:"+keyOf(1)).Field("f")
	sealed, _ := f.Seal("1", []byte("v"))
	if id, err := seal.KeyID(sealed); err != nil || id != "2026-12" {
		t.Errorf("KeyID %q, %v", id, err)
	}
}

func FuzzOpen(f *testing.F) {
	r, err := seal.Parse(cfgx.NewSecret("k1:" + keyOf(1)))
	if err != nil {
		f.Fatal(err)
	}
	field := r.Field("f")
	good, _ := field.Seal("1", []byte("value"))
	f.Add("1", good)
	f.Add("1", []byte{1, 2, 'k', '1'})
	f.Fuzz(func(t *testing.T, row string, sealed []byte) {
		plain, err := field.Open(row, sealed)
		if err == nil {
			// Only a value sealed above opens, and only for its row: any
			// other would be a forged GCM tag. (Each fuzzing process seals
			// its own copy, with its own nonce.)
			if row != "1" || string(plain) != "value" {
				t.Fatalf("opened a value that wasn't sealed: row %q, %x", row, sealed)
			}
			return
		}
		if !errors.Is(err, seal.ErrFormat) && !errors.Is(err, seal.ErrOpen) && !errors.Is(err, seal.ErrUnknownKey) {
			t.Fatalf("unexpected error %v", err)
		}
	})
}

// An entry written secret:id puts the secret where the id goes. No error may
// then show it, whatever the secret looks like (review of 2026-12-14).
func TestSwappedEntryNeverShows(t *testing.T) {
	for _, secret := range []string{
		hex.EncodeToString(bytes.Repeat([]byte{0x42}, 16)),                   // 32 hex characters
		base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0xfb}, 24)), // 32 base64 characters
		"0123456789abcdefghijklmnopqrstuv",
	} {
		for _, spec := range []string{secret + ":2026-12", "k1:" + keyOf(1) + "," + secret + ":old", secret + ":" + secret} {
			_, err := seal.Parse(cfgx.NewSecret(spec))
			if !errors.Is(err, seal.ErrKey) {
				t.Fatalf("Parse(%q): %v, want ErrKey", spec, err)
			}
			if strings.Contains(err.Error(), secret) {
				t.Errorf("the error shows the secret: %v", err)
			}
		}
		_, err := seal.New(seal.Key{ID: secret, Secret: cfgx.NewSecret("2026-12")})
		if err == nil || strings.Contains(err.Error(), secret) {
			t.Errorf("New with swapped fields: %v", err)
		}
		_, err = seal.New(seal.Key{ID: secret, Secret: cfgx.NewSecret(keyOf(1))}, seal.Key{ID: secret, Secret: cfgx.NewSecret(keyOf(2))})
		if err == nil || strings.Contains(err.Error(), secret) {
			t.Errorf("New with a repeated id: %v", err)
		}
	}
}
