package dsl

import (
	"encoding"
	"fmt"
	"go/token"
	"reflect"
	"strings"
	"time"

	"github.com/epistemer/cfgx/internal/ir"
)

// TextKey is a setting of any type that parses itself from text. Create it
// with Text.
type TextKey[T any] struct {
	key[*TextKey[T], T, T]
}

var textUnmarshaler = reflect.TypeFor[encoding.TextUnmarshaler]()

// TextFormat is a hint about what a Text key's text holds, so a program that
// reads the key's description (the JSON Schema, the store's KeyInfo) can offer
// the right input for it. The set is closed; each is the JSON Schema format of
// the same name, and it grows by amendment.
type TextFormat string

// The formats.
const (
	// FormatDateTime is an RFC 3339 date and time, such as
	// 2027-04-12T09:00:00Z. A Text key of time.Time has it unless
	// Format says otherwise.
	FormatDateTime TextFormat = "date-time"
	// FormatDate is a calendar date, such as 2027-04-12.
	FormatDate TextFormat = "date"
)

var textFormats = map[TextFormat]bool{FormatDateTime: true, FormatDate: true}

// Text declares a key whose getter returns T, a named type whose pointer
// implements encoding.TextUnmarshaler, such as netip.Prefix. Files, env vars
// and flags give its text, which UnmarshalText parses; empty text means
// T's zero value, which counts as not set. zero only names the type: pass
// T's zero value, and set a default with Default, which needs T (or *T) to
// implement encoding.TextMarshaler too. T must be exported from a package
// the generated code can import.
//
//	dsl.Text("allow", "Allowed client range", netip.Prefix{}).
//		Default(netip.MustParsePrefix("10.0.0.0/8"))
func Text[T any](name, desc string, zero T) *TextKey[T] {
	k := &TextKey[T]{}
	k.init(k, name, desc, ir.KindText, func(v T) string {
		if m, ok := any(&v).(encoding.TextMarshaler); ok {
			b, _ := m.MarshalText()
			return string(b)
		}
		return ""
	}, caller(1))
	t := reflect.TypeFor[T]()
	if t == reflect.TypeFor[time.Time]() {
		k.format = string(FormatDateTime)
	}
	k.typ = &ir.Type{Name: t.Name(), Kind: t.Kind().String()}
	if t.PkgPath() != "" {
		k.typ.Path = t.PkgPath()
		k.typ.Pkg, _, _ = strings.Cut(t.String(), ".")
	}
	problem := func(format string, args ...any) {
		k.problems = append(k.problems, fmt.Sprintf(format, args...))
	}
	switch {
	case t.Name() == "" || t.PkgPath() == "":
		problem("text type %s must be a named type from a package, such as netip.Prefix", t)
	case strings.Contains(t.Name(), "["):
		problem("text type %s is a generic type; use a non-generic named type", t)
	case !token.IsExported(t.Name()):
		problem("text type %s isn't exported, so the generated code can't name it", t)
	case !reflect.PointerTo(t).Implements(textUnmarshaler):
		problem("text type %s doesn't implement encoding.TextUnmarshaler (on *%s), so cfgx can't parse it", t, t.Name())
	}
	k.finish = append(k.finish, func() string {
		if k.mutable && !reflect.PointerTo(t).Implements(textMarshaler) {
			return fmt.Sprintf("is Mutable, which needs %s to implement encoding.TextMarshaler: a write stores the value as text", t)
		}
		return ""
	})
	if !reflect.ValueOf(&zero).Elem().IsZero() {
		problem("Text's third argument only names the type; pass %s's zero value, and set a default with Default", t)
	}
	return k
}

// Format says what the key's text holds (A19): the generated JSON Schema
// gives the value that format, and the store's KeyInfo.Format carries it, so
// a settings page can offer a date input without naming the key. A key of
// time.Time has FormatDateTime without it, and no other: time.Time parses
// only RFC 3339 date-times. Use Format for a type whose text is a date.
//
//	dsl.Text("opens_on", "First day", civil.Date{}).Format(dsl.FormatDate)
func (k *TextKey[T]) Format(f TextFormat) *TextKey[T] {
	if !textFormats[f] {
		k.problems = append(k.problems, fmt.Sprintf("format %q isn't one of dsl.FormatDateTime and dsl.FormatDate", f))
		return k
	}
	if t := reflect.TypeFor[T](); t == reflect.TypeFor[time.Time]() && f != FormatDateTime {
		k.problems = append(k.problems, fmt.Sprintf("format %q doesn't fit time.Time, which parses only RFC 3339 date-times; use a type whose text is a date", f))
		return k
	}
	k.format = string(f)
	return k
}

// Default sets the key's default, recorded as its MarshalText text, which
// must parse back with UnmarshalText to the same value.
func (k *TextKey[T]) Default(v T) *TextKey[T] {
	rv := reflect.ValueOf(&v).Elem()
	if !rv.Addr().Type().Implements(textMarshaler) {
		k.problems = append(k.problems, fmt.Sprintf("a default needs %s to implement encoding.TextMarshaler", rv.Type()))
		return k
	}
	b, err := rv.Addr().Interface().(encoding.TextMarshaler).MarshalText()
	if err != nil {
		k.problems = append(k.problems, fmt.Sprintf("default: MarshalText failed: %v", err))
		return k
	}
	text := string(b)
	if text == "" && !rv.IsZero() {
		// Empty text means not set (A4), so this default would load as
		// the zero value.
		k.problems = append(k.problems, "default writes empty text, which means not set; give it non-empty text or drop the default")
		return k
	}
	if u, ok := any(new(T)).(encoding.TextUnmarshaler); ok {
		switch err := u.UnmarshalText(b); {
		case err != nil:
			k.problems = append(k.problems, fmt.Sprintf("default %q doesn't parse back: %v", text, err))
		case !reflect.DeepEqual(*any(u).(*T), v):
			k.problems = append(k.problems, fmt.Sprintf("default %q parses back to a different value", text))
		}
	}
	k.def = &text
	return k
}

// Example is shown in example files instead of the default, as its
// MarshalText text, which T (or *T) must implement.
func (k *TextKey[T]) Example(v T) *TextKey[T] {
	m, ok := any(&v).(encoding.TextMarshaler)
	if !ok {
		k.problems = append(k.problems, fmt.Sprintf("an example needs %s to implement encoding.TextMarshaler", reflect.TypeFor[T]()))
		return k
	}
	b, err := m.MarshalText()
	if err != nil {
		k.problems = append(k.problems, fmt.Sprintf("example: MarshalText failed: %v", err))
		return k
	}
	s := string(b)
	k.example = &s
	return k
}
