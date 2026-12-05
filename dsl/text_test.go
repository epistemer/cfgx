package dsl

import (
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"
)

// Lossy writes its value but always parses back to 1.
type Lossy int

func (l Lossy) MarshalText() ([]byte, error) { return []byte("x"), nil }
func (l *Lossy) UnmarshalText([]byte) error  { *l = 1; return nil }

// Picky writes text it can't parse.
type Picky int

func (p Picky) MarshalText() ([]byte, error) { return []byte("p"), nil }
func (p *Picky) UnmarshalText([]byte) error  { return errors.New("nope") }

// Silent writes empty text for every value.
type Silent int

func (s Silent) MarshalText() ([]byte, error) { return nil, nil }
func (s *Silent) UnmarshalText([]byte) error  { return nil }

func TestTextDefault(t *testing.T) {
	k := Text("cidr", "Range", netip.Prefix{}).Default(netip.MustParsePrefix("10.0.0.0/8"))
	if len(k.problems) != 0 || *k.def != "10.0.0.0/8" || k.typ.Path != "net/netip" || k.typ.Pkg != "netip" {
		t.Errorf("netip.Prefix: problems %q, def %q, type %+v", k.problems, *k.def, k.typ)
	}
	for _, c := range []struct {
		k    *keyBase
		want string
	}{
		{&Text("l", "L", Lossy(0)).Default(Lossy(2)).keyBase, `default "x" parses back to a different value`},
		{&Text("p", "P", Picky(0)).Default(Picky(2)).keyBase, `default "p" doesn't parse back: nope`},
		{&Text("s", "S", Silent(0)).Default(Silent(3)).keyBase, "default writes empty text, which means not set"},
	} {
		if len(c.k.problems) != 1 || !strings.Contains(c.k.problems[0], c.want) {
			t.Errorf("%s: problems %q; want %q", c.k.name, c.k.problems, c.want)
		}
	}
}

// ReadOnly parses text but can't write it.
type ReadOnly int

func (r *ReadOnly) UnmarshalText([]byte) error { return nil }

// A Mutable Text key needs MarshalText: a write stores the value as text.
func TestTextMutable(t *testing.T) {
	ir := Text("r", "R", ReadOnly(0)).Mutable().export(nil)
	if len(ir.Problems) != 1 || !strings.Contains(ir.Problems[0], "is Mutable, which needs dsl.ReadOnly to implement encoding.TextMarshaler") {
		t.Errorf("problems %q", ir.Problems)
	}
	if ir := Text("c", "C", netip.Prefix{}).Mutable().export(nil); len(ir.Problems) != 0 {
		t.Errorf("netip.Prefix: problems %q", ir.Problems)
	}
}

// A Text key of time.Time is a date-time without saying so; Format sets one
// for a type whose text is a date; anything else has none (A19).
func TestTextFormat(t *testing.T) {
	if got := Text("at", "At", time.Time{}).export(nil).Format; got != "date-time" {
		t.Errorf("time.Time: format %q", got)
	}
	if got := Text("cidr", "Range", netip.Prefix{}).export(nil).Format; got != "" {
		t.Errorf("netip.Prefix: format %q", got)
	}
	if got := Text("at2", "At", time.Time{}).Format(FormatDateTime).export(nil); got.Format != "date-time" || len(got.Problems) != 0 {
		t.Errorf("explicit date-time on time.Time: %+v", got)
	}
	if got := Text("on", "On", Lossy(0)).Format(FormatDate).export(nil); got.Format != "date" || len(got.Problems) != 0 {
		t.Errorf("a date on a type that isn't time.Time: %+v", got)
	}
	// time.Time parses only RFC 3339 date-times: a date or a time of day
	// would be a key that rejects every value its format admits.
	if got := Text("d", "D", time.Time{}).Format(FormatDate).export(nil); len(got.Problems) != 1 || !strings.Contains(got.Problems[0], "doesn't fit time.Time") || got.Format != "date-time" {
		t.Errorf("a date on time.Time: %+v", got)
	}
	for _, bad := range []TextFormat{"iso", "time", ""} {
		got := Text("bad", "Bad", netip.Prefix{}).Format(bad).export(nil)
		if len(got.Problems) != 1 || !strings.Contains(got.Problems[0], "isn't one of") || got.Format != "" {
			t.Errorf("format %q: %+v", bad, got)
		}
	}
}
