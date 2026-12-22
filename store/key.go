package store

// Key names one setting of the app: the generated settings package declares
// a Key for each, such as settings.KeyFeesMax, so a page or a job that reads
// or writes a setting through the Store names it in Go, and a misspelled
// name is a compile error. Key is a struct, so an untyped string constant
// can't stand in for one.
//
// The zero Key names no setting, and every method of Store refuses it.
type Key struct{ path string }

// NewKey is for generated code, which declares each setting's Key once.
// Generic code that has a key's path as text, from a form or a query
// string, turns it into a Key with (*Store).Lookup, which checks it.
func NewKey(path string) Key { return Key{path} }

// Path is the key's dotted path, such as "fees.max", as the config file,
// the history and the error messages show it.
func (k Key) Path() string { return k.path }

func (k Key) String() string { return k.path }

// IsZero reports whether k is the zero Key.
func (k Key) IsZero() bool { return k.path == "" }

// MarshalText gives the path, so a KeyInfo or a Setting encodes to JSON as
// it did when Key was a string. There is no UnmarshalText: text becomes a
// Key only through Lookup, so a KeyInfo or a Setting doesn't decode from the
// JSON it encodes to.
func (k Key) MarshalText() ([]byte, error) { return []byte(k.path), nil }
