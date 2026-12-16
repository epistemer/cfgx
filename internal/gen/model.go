package gen

import (
	"fmt"
	"go/token"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/epistemer/cfgx/internal/ir"
)

// Model is the IR plus every derived name, ready to render.
type Model struct {
	Package     string
	EnvPrefix   string
	ConfigFile  string
	SearchPaths []string
	Formats     []string
	GlobalIdx   []int // indexes of the keys in Global groups
	Keys        []*KeyModel
	Mutable     []*KeyModel // the keys a generated Update writes
	Groups      []*GroupModel
	Tags        []*TagModel
	Rules       []*RuleModel
	Commands    []*CommandModel
	Imports     []ImportModel // for the getters' types and computed methods
	// Warnings are schema issues that don't stop generation.
	Warnings Problems

	AppName, AppDesc string
	// StoreIdx is the index of the App.Store key; -1 when the app has no
	// store.
	StoreIdx   int
	StoreAlias string // cfgx/store's name in the generated file
	// Settings are the keys of the groups, which get a generated Key
	// variable in an app with a store; a command's arguments don't.
	Settings []*KeyModel
	// Labels is set by App.Labels: RenderLabels then writes L10n, the
	// labels of the groups, keys and enum values, in that order.
	Labels bool
	L10n   []L10nModel
	// ExampleConfig and JSONSchema are embedded in the generated file for
	// the config subcommand (M6.4); Artifacts fills them in.
	ExampleConfig, JSONSchema string

	app  *ir.App
	imp  *importer // names imports; ResolveRefs updates them
	refs []pkgRef  // packages imported for keys, for ResolveRefs
}

// RuleModel is a cross-key rule, by key index.
type RuleModel struct {
	Kind  string // the engine constant: AtMostOne, ...
	Group string
	Keys  []int
}

// TagModel is one tag: an interface over keys from any group.
type TagModel struct {
	Name, Desc string
	Keys       []*KeyModel
}

// AliasModel is one alias for a key across file, env, and flag.
type AliasModel struct {
	Path, Env, Flag string
}

// KeyModel is one key with its derived names.
type KeyModel struct {
	Index                    int
	Path, Desc               string
	Field, Getter, Flag, Env string
	GoType, FlagType, Parse  string
	IsSet                    string // Go expression on v: is the value non-zero?
	Show                     string // Go expression on v: the value for config print
	Format                   string // Go expression on v of (string, error): its canonical text
	Kind                     string // the IR kind, for the store's admin API
	FormatHint               string // what a Text key's text holds (A19), for the admin API
	Schema                   string // JSON Schema of the value, for the admin API (apps with a store)
	HasDefault               bool
	DefaultText, DefaultLit  string
	Quote, Bool              bool
	Required, Global         bool
	FlagOnly                 bool
	FileEnv, File, Resolve   bool  // see engine.Key
	Items, Map               bool  // a list or map key: SetItems, see engine.Key
	MaxFileSize              int64 // see engine.Key
	Tags                     []string
	Aliases                  []AliasModel
	Deprecated               string
	RelevantIf               []int // keys that must be set for this one to matter
	// ParseArgs are arguments the parser takes between raw and the field,
	// each followed by ", ".
	ParseArgs string
	// Enum lists an enum's values; EnumTexts and EnumValues name the
	// generated tables of their texts and Go values.
	Enum                  []EnumModel
	EnumTexts, EnumValues string
	zero                  string // the canonical text of the zero value
	// Checks are Go expressions of type error, run in order on a set
	// value; Patterns are the compiled patterns they use. Validate runs
	// after them.
	Checks      []string
	Patterns    []PatternModel
	Validate    *FuncModel
	DefaultFrom string     // the DefaultFunc's name, for --help
	defaultFunc *FuncModel // the DefaultFunc, if any
	// M4.9: Short is the one-letter flag; Hidden leaves the flag out of
	// --help; NoFile keeps the key out of the config file (Sources);
	// Example is the text example files show.
	Short    string
	Hidden   bool
	NoFile   bool
	Example  string
	declPath string // the path the schema declared, which rules name
	Leaf     string // the key's field in its group's Values struct
	Mutable  bool   // kept in the store (M7)
	Epoch    int
	ir       ir.Key // the key as the schema declared it
	// Complete is set when the schema gave the flag a completion: file
	// extensions, directories, or a function.
	Complete     bool
	CompleteExts []string
	CompleteDirs bool
	CompleteFunc *FuncModel
	Pos          ir.Pos
}

// L10nModel is the label of a group, key or enum value (App.Labels). Var is
// its generated variable; an enum value's label has none and lives only in
// the lookup table.
type L10nModel struct {
	Var, Path, Key, Text string
}

// EnumModel is one value of an enum key.
type EnumModel struct{ Text, Lit string }

// fileEnv is env's _FILE variant if km has one, else "".
func fileEnv(km *KeyModel, env string) string {
	if !km.FileEnv || env == "" {
		return ""
	}
	return env + "_FILE"
}

// nonZeroDefault reports whether the key's default counts as set (A4).
func (k *KeyModel) nonZeroDefault() bool {
	return k.defaultFunc != nil || k.HasDefault && k.DefaultText != k.zero
}

// GroupModel is one group: its interface and the type that implements it.
type GroupModel struct {
	Name, Path, Desc string
	Iface, Type      string
	Keys             []*KeyModel   // the group's own keys
	Children         []*GroupModel // nested groups, embedded in this one
	AllKeys          []*KeyModel   // own keys and every descendant's, in table order
	Parent           *GroupModel
	Computed         []*ComputedModel
	// ValuesType is the group's struct in Values (Test, M6.5); Leaf is its
	// field name in its parent's struct, and ValuesPath its path from
	// Values: Scheduler.Retry.
	ValuesType, Leaf, ValuesPath string
	lower                        string // Type without "Group": dbGroup → db
	flagPrefix                   string
	pos                          ir.Pos
}

// ComputedModel is a hand-written method that joins a group's interface.
// Sig is empty until ResolveComputed fills it in from the type-checked
// package; until then the interface leaves the method out.
type ComputedModel struct {
	Name, Sig string
	Pos       ir.Pos
}

// ImportModel is a package the generated file imports for keys' types and
// computed methods' signatures. Pkg is the package's own name.
type ImportModel struct{ Alias, Path, Pkg string }

// Std reports whether the package is in the standard library, whose
// imports go in the first group.
func (i ImportModel) Std() bool {
	first, _, _ := strings.Cut(i.Path, "/")
	return !strings.Contains(first, ".")
}

// Spec is the import line: the path, with the alias unless it is the
// package's own name and the path's last element, as readers expect.
func (i ImportModel) Spec() string {
	if i.Alias == i.Pkg && i.Pkg == path.Base(i.Path) {
		return strconv.Quote(i.Path)
	}
	return i.Alias + " " + strconv.Quote(i.Path)
}

// CommandModel is one command profile.
type CommandModel struct {
	Name    string
	KeysVar string // the generated slice of the command's key indexes
	Groups  []*GroupModel
	// Forward are keys the command reaches only through a tag: it gets
	// forwarding getters for them instead of embedding their group (A5).
	Forward []*KeyModel
	Args    []*KeyModel
	KeyIdx  []int
	// HasStore is true when a key is mutable or the command asked for the
	// store; it then loads the App.Store key too (A7).
	HasStore bool
	// HasMutable is true when the command loads a mutable key: it then
	// has Update and OnChange.
	HasMutable bool
}

// HasRoot reports whether the command type needs the values at all.
func (c *CommandModel) HasRoot() bool {
	return len(c.Groups) > 0 || len(c.Forward) > 0 || len(c.Args) > 0 || c.HasStore
}

// KeepsRoot reports whether the command type keeps the root itself, for
// forwarded getters, arguments or the store's methods.
func (c *CommandModel) KeepsRoot() bool {
	return len(c.Forward) > 0 || len(c.Args) > 0 || c.HasStore
}

// Problem is a schema error found at generate time.
type Problem struct {
	Pos ir.Pos
	Msg string
}

// Problems is every schema error, reported together.
type Problems []Problem

func (ps Problems) Error() string {
	lines := make([]string, len(ps))
	for i, p := range ps {
		lines[i] = fmt.Sprintf("%s: %s", p.Pos, p.Msg)
	}
	return strings.Join(lines, "\n")
}

// nameRE matches a name segment: lower-case words joined by single underscores.
// reservedMethods are methods generated on command types, now (Args, A12) or
// in later milestones (M7). A getter or computed method with one of these
// names would be silently shadowed, so the generator rejects it.
var reservedMethods = map[string]bool{"Args": true, "Store": true, "Update": true, "Close": true, "OnChange": true, "Snapshot": true}

var nameRE = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)

// initialisms are written in capitals in Go names (D4).
var initialisms = map[string]string{
	"api": "API", "db": "DB", "dns": "DNS", "http": "HTTP", "https": "HTTPS", "id": "ID",
	"ip": "IP", "json": "JSON", "jwt": "JWT", "mfa": "MFA", "otp": "OTP", "smtp": "SMTP",
	"sql": "SQL", "ssh": "SSH", "tcp": "TCP", "tls": "TLS", "ttl": "TTL", "udp": "UDP",
	"uri": "URI", "url": "URL", "uuid": "UUID", "xml": "XML", "yaml": "YAML",
}

var (
	initialismRE = regexp.MustCompile(`^[A-Z][A-Z0-9]*$`)
	flagRE       = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
	// keyNameRE is a key name: name segments joined by dots, a path shorthand.
	keyNameRE = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*(\.[a-z][a-z0-9]*(_[a-z0-9]+)*)*$`)
)

func words(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == '_' || r == '.' || r == '-' })
}

// namer turns schema names into Go names, with the built-in initialisms plus
// the App's.
type namer struct{ init map[string]string }

func newNamer() *namer {
	n := &namer{init: map[string]string{}}
	for k, v := range initialisms {
		n.init[k] = v
	}
	return n
}

// pascal turns a schema name into a Go name: database_url → DatabaseURL.
func (n *namer) pascal(s string) string {
	var b strings.Builder
	for _, w := range words(s) {
		if up, ok := n.init[w]; ok {
			b.WriteString(up)
			continue
		}
		b.WriteString(strings.ToUpper(w[:1]) + w[1:])
	}
	return b.String()
}

// lowerCamel turns a schema name into an unexported Go name: the first word
// lower-cased, the rest as in pascal. smtp_tls → smtpTLS, db_1 → db1
// (interface §5.3).
func (n *namer) lowerCamel(s string) string {
	ws := words(s)
	if len(ws) == 0 {
		return ""
	}
	return ws[0] + n.pascal(strings.Join(ws[1:], "_"))
}

// lowerGo lower-cases the first word of a Go name given by GoName: DB → db,
// HTTPServer → httpServer, Mail → mail.
func lowerGo(s string) string {
	r := []rune(s)
	n := 0 // the leading run of capitals, digits included after the first
	for n < len(r) && (unicode.IsUpper(r[n]) || n > 0 && unicode.IsDigit(r[n])) {
		n++
	}
	if n == len(r) {
		return strings.ToLower(s) // DB, DB1
	}
	if n > 1 && unicode.IsLower(r[n]) {
		n-- // HTTPServer: keep the S of Server
	}
	return strings.ToLower(string(r[:n])) + string(r[n:])
}

func dashed(s string) string { return strings.NewReplacer(".", "-", "_", "-").Replace(s) }

func joinDash(a, b string) string {
	if a == "" {
		return b
	}
	return a + "-" + b
}

func envPrefix(app *ir.App) string {
	if app.EnvPrefix != "" {
		return app.EnvPrefix
	}
	return strings.ToUpper(strings.Map(func(r rune) rune {
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return r
		}
		return '_'
	}, app.Name))
}

// Build checks the schema and derives every name. All problems are reported
// together, each at its schema position.
func Build(app *ir.App, pkg string) (*Model, error) {
	var probs, warnings Problems
	bad := func(pos ir.Pos, format string, args ...any) {
		probs = append(probs, Problem{pos, fmt.Sprintf(format, args...)})
	}
	warn := func(pos ir.Pos, format string, args ...any) {
		warnings = append(warnings, Problem{pos, fmt.Sprintf(format, args...)})
	}
	if app.Name == "" {
		bad(app.Pos, "the app needs a name")
	}
	if strings.TrimSpace(app.Desc) == "" {
		bad(app.Pos, "the app needs a description")
	}
	prefix := envPrefix(app)
	if (app.Name != "" || app.EnvPrefix != "") && !regexp.MustCompile(`^[A-Z][A-Z0-9]*(_[A-Z0-9]+)*$`).MatchString(prefix) {
		if app.EnvPrefix == "" {
			bad(app.Pos, "the env prefix derived from the app name %q is %q, which isn't valid; set one with .EnvPrefix, starting with A-Z and using only A-Z, 0-9 and single underscores", app.Name, prefix)
		} else {
			bad(app.Pos, "env prefix %q must start with A-Z and use only A-Z, 0-9 and single underscores", prefix)
		}
	}
	if !token.IsIdentifier(pkg) || token.IsKeyword(pkg) || pkg == "_" {
		bad(app.Pos, "the generated code's package name %q isn't a valid Go package name", pkg)
	}

	m := &Model{Package: pkg, EnvPrefix: prefix, ConfigFile: app.ConfigFile, SearchPaths: app.SearchPaths, Formats: app.Formats,
		AppName: app.Name, AppDesc: app.Desc, app: app, StoreIdx: -1}
	checkConfigFile(app, bad)
	// Every generated identifier, to catch collisions between them.
	// Later milestones generate ConfigCommand (M6.4), Test, All and Values
	// (M6.5); they are claimed now so no schema that generates today breaks
	// when they arrive.
	idents := map[string]ir.Pos{"values": app.Pos, "keys": app.Pos, "root": app.Pos, "app": app.Pos, "BindRoot": app.Pos,
		"ConfigCommand": app.Pos, "Test": app.Pos, "All": app.Pos, "Values": app.Pos}
	claim := func(name string, pos ir.Pos, what string) {
		if prev, ok := idents[name]; ok {
			bad(pos, "%s %s collides with another generated name (from %s)", what, name, prev)
			return
		}
		idents[name] = pos
	}
	nm := newNamer()
	imp := newImporter(app.Schema)
	m.imp = imp
	for _, w := range app.Initialisms {
		if !initialismRE.MatchString(w) {
			bad(app.Pos, "initialism %q must be upper-case letters and digits, starting with a letter, like OTP", w)
			continue
		}
		nm.init[strings.ToLower(w)] = w
	}
	flags, envs, fields, paths := map[string]ir.Pos{}, map[string]ir.Pos{}, map[string]ir.Pos{}, map[string]ir.Pos{}
	shorts := map[string]ir.Pos{}
	groups := map[string]*GroupModel{}
	var groupPaths []string

	tagSet := map[string]*TagModel{}
	for _, t := range app.Tags {
		if !token.IsIdentifier(t.Name) || !token.IsExported(t.Name) {
			bad(t.Pos, "tag name %q must be an exported Go identifier, like Mailer; it names the tag's interface", t.Name)
			// Known, so its keys don't report it as undeclared too.
			tagSet[t.Name] = &TagModel{Name: t.Name}
			continue
		}
		if _, dup := tagSet[t.Name]; dup {
			bad(t.Pos, "tag %s is declared twice", t.Name)
			continue
		}
		if strings.TrimSpace(t.Desc) == "" {
			bad(t.Pos, "tag %s needs a description", t.Name)
		}
		tm := &TagModel{Name: t.Name, Desc: t.Desc}
		claim(t.Name, t.Pos, "tag interface")
		tagSet[t.Name] = tm
		m.Tags = append(m.Tags, tm)
	}
	tagPos := map[string]ir.Pos{}
	for _, t := range app.Tags {
		tagPos[t.Name] = t.Pos
	}

	var walk func(g ir.Group, parent *GroupModel, inherited []string) *GroupModel
	walk = func(g ir.Group, parent *GroupModel, inherited []string) *GroupModel {
		for _, t := range g.Tags {
			if _, ok := tagSet[t]; !ok {
				bad(g.Pos, "group %s has tag %s, which isn't declared", g.Name, t)
			}
		}
		inherited = append(append([]string(nil), inherited...), g.Tags...)
		if !nameRE.MatchString(g.Name) {
			bad(g.Pos, "group name %q must start with a lower-case letter and use only a-z, 0-9 and _", g.Name)
			return nil
		}
		path := g.Name
		if parent != nil {
			path = parent.Path + "." + g.Name
		}
		if _, dup := groups[path]; dup {
			bad(g.Pos, "group %q is declared twice", path)
			return nil
		}
		if strings.TrimSpace(g.Desc) == "" {
			bad(g.Pos, "group %q needs a description", path)
		}
		seg := nm.pascal(g.Name)
		if g.GoName != "" {
			if !token.IsIdentifier(g.GoName) || !token.IsExported(g.GoName) {
				bad(g.Pos, "GoName %q of group %q must be an exported Go identifier, like DB", g.GoName, path)
			}
			seg = g.GoName
		}
		gm := &GroupModel{Name: g.Name, Path: path, Desc: g.Desc, Parent: parent, pos: g.Pos}
		seenComputed := map[string]bool{}
		for _, c := range g.Computed {
			switch {
			case !token.IsIdentifier(c) || !token.IsExported(c):
				bad(g.Pos, "computed method %q of group %q must be an exported Go method name, like DSN", c, path)
			case reservedMethods[c]:
				bad(g.Pos, "computed method %s of group %q is reserved for a method on command types", c, path)
			case seenComputed[c]:
				bad(g.Pos, "group %q lists computed method %s twice", path, c)
			default:
				seenComputed[c] = true
				gm.Computed = append(gm.Computed, &ComputedModel{Name: c, Pos: g.Pos})
			}
		}
		switch {
		case parent != nil:
			gm.Iface = parent.Iface + seg
			gm.lower = parent.lower + seg
		case g.GoName != "":
			gm.Iface, gm.lower = seg, lowerGo(seg)
		default:
			gm.Iface, gm.lower = seg, nm.lowerCamel(g.Name)
		}
		gm.Type = gm.lower + "Group"
		switch {
		case g.FlagPrefix != nil:
			gm.flagPrefix = *g.FlagPrefix
			if gm.flagPrefix != "" && !flagRE.MatchString(gm.flagPrefix) {
				bad(g.Pos, "FlagPrefix %q of group %q must be lower-case words joined by single dashes, or \"\"", gm.flagPrefix, path)
			}
		case parent != nil:
			gm.flagPrefix = joinDash(parent.flagPrefix, dashed(g.Name))
		default:
			gm.flagPrefix = dashed(g.Name)
		}
		claim(gm.Iface, g.Pos, "group interface")
		claim(gm.Type, g.Pos, "group type")
		gm.ValuesType = gm.Iface + "Values"
		claim(gm.ValuesType, g.Pos, "group values type")
		gm.Leaf, gm.ValuesPath = gm.Iface, gm.Iface
		if parent != nil {
			gm.Leaf = strings.TrimPrefix(gm.Iface, parent.Iface)
			gm.ValuesPath = parent.ValuesPath + "." + gm.Leaf
		}
		groups[path] = gm
		groupPaths = append(groupPaths, path)
		paths[path] = g.Pos
		m.Groups = append(m.Groups, gm)

		seen := map[string]bool{}
		for _, k := range g.Keys {
			if !keyNameRE.MatchString(k.Name) {
				bad(k.Pos, "key name %q must be lower-case words of a-z and 0-9 joined by single underscores, with dots between path segments", k.Name)
				continue
			}
			if seen[k.Name] {
				bad(k.Pos, "key %q is declared twice in group %q", k.Name, path)
				continue
			}
			seen[k.Name] = true
			km := &KeyModel{Index: len(m.Keys), Path: path + "." + k.Name, Desc: k.Desc, Pos: k.Pos}
			km.declPath, km.ir, km.Kind, km.FormatHint = km.Path, k, string(k.Kind), k.Format
			checkFormat(k, km.Path, bad)
			if strings.TrimSpace(k.Desc) == "" {
				bad(k.Pos, "key %s needs a description", km.Path)
			}
			km.Leaf = nm.pascal(k.Name)
			km.Field = gm.Iface + km.Leaf
			km.Getter = km.Field
			km.Flag = joinDash(gm.flagPrefix, dashed(k.Name))
			km.Env = prefix + "_" + strings.ToUpper(strings.ReplaceAll(km.Path, ".", "_"))
			if !naming(km, k, app, bad, func(goName string) { km.Leaf = goName; km.Field = gm.Iface + goName; km.Getter = km.Field }) {
				continue
			}
			if k.FileKey != "" {
				km.Path = path + "." + k.FileKey
			}
			if reservedMethods[km.Getter] {
				bad(k.Pos, "getter %s of %s is reserved for a method on command types; rename the key", km.Getter, km.Path)
			}
			if len(k.Problems) > 0 {
				for _, p := range k.Problems {
					bad(k.Pos, "%s: %s", km.Path, p)
				}
				continue
			}
			if err := kindInfo(km, k, imp); err != nil {
				bad(k.Pos, "%v", err)
				continue
			}
			m.keyExtras(km, k, imp, bad)
			km.Required = k.Required
			km.Mutable, km.Epoch = k.Mutable, k.Epoch
			switch {
			case !k.Mutable:
			case k.Kind == ir.KindSecret || k.Kind == ir.KindSecretFile:
				bad(k.Pos, "%s is a secret, which can't be Mutable in v0.1.0: the store isn't encrypted (A10)", km.Path)
			case km.Format == "":
				bad(k.Pos, "%s is a %s key, which can't be Mutable: its value is a file's contents, which a write can't store; use a Path key and read the file", km.Path, k.Kind)
			case app.Store == "":
				bad(k.Pos, "%s is Mutable, but the app has no store; add App.Store(pathKey)", km.Path)
			default:
				m.Mutable = append(m.Mutable, km)
			}
			for _, t := range k.Tags {
				if _, ok := tagSet[t]; !ok {
					bad(k.Pos, "key %s has tag %s, which isn't declared", km.Path, t)
				}
			}
			for _, t := range append(append([]string(nil), inherited...), k.Tags...) {
				if !slices.Contains(km.Tags, t) {
					km.Tags = append(km.Tags, t)
				}
			}
			if !afterKind(km, k, app, prefix, bad) {
				continue
			}
			for _, c := range []struct {
				seen map[string]ir.Pos
				name string
				what string
			}{{flags, km.Flag, "flag --"}, {shorts, km.Short, "short flag -"}, {envs, km.Env, "env var "}, {envs, fileEnv(km, km.Env), "env var "}, {fields, km.Field, "Go name "}, {paths, km.Path, "file key "}} {
				if c.name == "" {
					continue
				}
				if prev, ok := c.seen[c.name]; ok {
					bad(k.Pos, "%s%s of %s collides with another key or group (declared at %s)", c.what, c.name, km.Path, prev)
				}
				c.seen[c.name] = k.Pos
			}
			if k.Deprecated != "" {
				if strings.TrimSpace(k.Deprecated) == "" {
					bad(k.Pos, "deprecated message of %s must not be blank", km.Path)
				}
				km.Deprecated = k.Deprecated
			}
			for _, alias := range k.Aliases {
				segs := strings.Split(alias, ".")
				valid := len(segs) > 1
				if valid {
					for _, s := range segs {
						if !nameRE.MatchString(s) {
							valid = false
							break
						}
					}
				}
				if !valid {
					bad(k.Pos, "alias %q must be a full dotted path whose segments start with a lower-case letter and use only a-z, 0-9 and _", alias)
					continue
				}
				aliasEnv := prefix + "_" + strings.ToUpper(strings.ReplaceAll(alias, ".", "_"))
				aliasFlag := ""
				if km.Flag != "" {
					aliasFlag = dashed(alias)
				}
				for _, c := range []struct {
					seen map[string]ir.Pos
					name string
					what string
				}{{flags, aliasFlag, "flag --"}, {envs, aliasEnv, "env var "}, {envs, fileEnv(km, aliasEnv), "env var "}, {paths, alias, "file key "}} {
					if c.name == "" {
						continue
					}
					if prev, ok := c.seen[c.name]; ok {
						bad(k.Pos, "%s%s of %s collides with another key or group (declared at %s)", c.what, c.name, km.Path, prev)
					}
					c.seen[c.name] = k.Pos
				}
				km.Aliases = append(km.Aliases, AliasModel{
					Path: alias,
					Env:  aliasEnv,
					Flag: aliasFlag,
				})
			}
			gm.Keys = append(gm.Keys, km)
			m.Keys = append(m.Keys, km)
		}
		gm.AllKeys = append(gm.AllKeys, gm.Keys...)
		sibling := map[string]bool{}
		for _, c := range g.Groups {
			if seen[c.Name] || sibling[c.Name] {
				bad(c.Pos, "group %q has two members named %q", path, c.Name)
				continue
			}
			sibling[c.Name] = true
			if cm := walk(c, gm, inherited); cm != nil {
				gm.Children = append(gm.Children, cm)
				gm.AllKeys = append(gm.AllKeys, cm.AllKeys...)
			}
		}
		return gm
	}
	for _, g := range app.Groups {
		walk(g, nil, nil)
	}
	for _, k := range m.Keys {
		for _, t := range k.Tags {
			if tm := tagSet[t]; tm != nil {
				tm.Keys = append(tm.Keys, k)
			}
		}
	}
	for _, tm := range m.Tags {
		if len(tm.Keys) == 0 {
			bad(tagPos[tm.Name], "tag %s isn't on any key; tag keys or groups with .Tags(%s)", tm.Name, tm.Name)
		}
	}
	// A group's fields in Values: its keys' and its nested groups'. Only a
	// key's GoName can make two the same.
	for _, gm := range m.Groups {
		leaves := map[string]bool{}
		for _, k := range gm.Keys {
			leaves[k.Leaf] = true
		}
		for _, c := range gm.Children {
			if leaves[c.Leaf] {
				bad(gm.pos, "group %q has a key and a nested group that are both %s in Values; rename one with GoName", gm.Path, c.Leaf)
			}
		}
	}
	// A computed method can't share a name with a getter or another computed
	// method in its group's interface, embedded groups included.
	// Two getters with one name (GoName) are reported as a Go name
	// collision, so only repeats beyond the getters count; check every
	// group, since a nested group's computed method can clash with a
	// getter or computed method of an ancestor.
	reported := map[string]bool{}
	for _, gm := range m.Groups {
		names := methodNames(gm)
		getters := map[string]int{}
		for _, k := range gm.AllKeys {
			getters[k.Getter]++
		}
		sorted := make([]string, 0, len(names))
		for name, n := range names {
			if n > 1 && n > getters[name] && !reported[name] {
				sorted = append(sorted, name)
			}
		}
		sort.Strings(sorted)
		for _, name := range sorted {
			reported[name] = true
			bad(gm.pos, "group %q's interface has two methods named %s, at least one computed; rename the computed method", gm.Path, name)
		}
	}
	// A key can't sit where the file needs a map: tls and tls.enabled can't
	// both be keys, and a key can't share its path with a group.
	keyPaths := map[string]bool{}
	for _, k := range m.Keys {
		keyPaths[k.Path] = true
		for _, a := range k.Aliases {
			keyPaths[a.Path] = true
		}
	}
	checkMap := func(path string) {
		segs := strings.Split(path, ".")
		for i := 1; i < len(segs); i++ {
			if p := strings.Join(segs[:i], "."); keyPaths[p] {
				bad(paths[path], "file key %s needs %s to be a map, but %s is a key", path, p, p)
			}
		}
	}
	for _, k := range m.Keys {
		checkMap(k.Path)
		for _, a := range k.Aliases {
			checkMap(a.Path)
		}
	}

	checkRules(app, m, bad)

	var globals []*GroupModel
	isGlobal := map[string]bool{}
	for _, o := range app.GlobalOrphans {
		bad(app.Pos, "Global lists group %q (declared at %s), which isn't passed to dsl.App", o.Name, o.Pos)
	}
	for _, name := range app.Global {
		gm, ok := groups[name]
		if !ok {
			bad(app.Pos, "Global lists group %q, which isn't in the dsl.App", name)
			continue
		}
		if isGlobal[name] {
			bad(app.Pos, "Global lists group %q twice", name)
			continue
		}
		isGlobal[name] = true
		globals = append(globals, gm)
		for _, k := range gm.AllKeys {
			k.Global = true
			m.GlobalIdx = append(m.GlobalIdx, k.Index)
		}
	}
	sort.Ints(m.GlobalIdx)

	cmdNames := map[string]bool{}
	// The App.Store key: a static Path key in a group (§7.3).
	if app.Store != "" {
		for _, k := range m.Keys {
			if k.declPath == app.Store && !k.FlagOnly {
				m.StoreIdx = k.Index
			}
		}
		switch {
		case m.StoreIdx < 0:
			bad(app.StorePos, "App.Store's key %s isn't a key of the app", app.Store)
		case m.Keys[m.StoreIdx].ir.Kind != ir.KindPath:
			bad(app.StorePos, "App.Store's key %s must be a Path key, not %s", app.Store, m.Keys[m.StoreIdx].ir.Kind)
		case m.Keys[m.StoreIdx].Mutable:
			bad(app.StorePos, "App.Store's key %s can't be Mutable: the store can't name its own file", app.Store)
		default:
			m.StoreAlias = imp.name("github.com/epistemer/cfgx/store", "store")
		}
	}
	if m.StoreAlias != "" {
		m.Settings = slices.Clone(m.Keys) // the groups' keys; arguments come later
		claim("Key", app.StorePos, "type naming keys")
		for _, k := range m.Settings {
			claim("Key"+k.Getter, k.Pos, "variable naming "+k.Path)
		}
	}
	if len(m.Mutable) > 0 {
		claim("Update", app.StorePos, "type for writes to mutable keys")
		claim("Change", app.StorePos, "type for OnChange")
	}
	for _, c := range app.Commands {
		if !token.IsIdentifier(c.Name) || !token.IsExported(c.Name) {
			bad(c.Pos, "command name %q must be an exported Go identifier, like Serve", c.Name)
			continue
		}
		if cmdNames[c.Name] {
			bad(c.Pos, "command %s is declared twice", c.Name)
			continue
		}
		cmdNames[c.Name] = true
		cm := &CommandModel{Name: c.Name, KeysVar: "keys" + c.Name}
		claim(cm.Name, c.Pos, "command type")
		claim(cm.Name+"Command", c.Pos, "command binder")
		claim(cm.KeysVar, c.Pos, "command key list")
		claim("new"+cm.Name, c.Pos, "command constructor")
		claim("Load"+cm.Name, c.Pos, "command loader")
		for _, o := range c.Orphans {
			bad(c.Pos, "command %s uses group %q (declared at %s), which isn't passed to dsl.App", c.Name, o.Name, o.Pos)
		}
		// Every command gets the Global groups; using one explicitly as well
		// is harmless. A group whose ancestor is also used is reached through
		// that ancestor, so it isn't embedded a second time.
		var chosen []*GroupModel
		used := map[string]bool{}
		for _, gm := range globals {
			used[gm.Path] = true
			chosen = append(chosen, gm)
		}
		for _, u := range c.Uses {
			gm, ok := groups[u]
			if !ok {
				bad(c.Pos, "command %s uses group %q, which isn't in the dsl.App", c.Name, u)
				continue
			}
			if isGlobal[u] {
				warn(c.Pos, "command %s uses group %q, which is Global: every command gets it already, so drop it from Uses", c.Name, u)
				continue
			}
			if used[u] {
				bad(c.Pos, "command %s uses group %q twice", c.Name, u)
				continue
			}
			used[u] = true
			chosen = append(chosen, gm)
		}
		inKeys := map[int]bool{}
		for _, gm := range chosen {
			if hasUsedAncestor(gm, used) {
				continue
			}
			cm.Groups = append(cm.Groups, gm)
			for _, k := range gm.AllKeys {
				if !inKeys[k.Index] {
					inKeys[k.Index] = true
					cm.KeyIdx = append(cm.KeyIdx, k.Index)
				}
			}
		}
		// Keys reached only through a tag get forwarding getters, in table
		// order, and no computed methods (A5).
		usedTag := map[string]bool{}
		for _, t := range c.Tags {
			tm, ok := tagSet[t]
			if !ok {
				bad(c.Pos, "command %s uses tag %s, which isn't declared", c.Name, t)
				continue
			}
			if usedTag[t] {
				bad(c.Pos, "command %s uses tag %s twice", c.Name, t)
				continue
			}
			usedTag[t] = true
			for _, k := range tm.Keys {
				if !inKeys[k.Index] {
					inKeys[k.Index] = true
					cm.KeyIdx = append(cm.KeyIdx, k.Index)
					cm.Forward = append(cm.Forward, k)
				}
			}
		}
		sort.Slice(cm.Forward, func(i, j int) bool { return cm.Forward[i].Index < cm.Forward[j].Index })
		sort.Ints(cm.KeyIdx)

		cmdFlags := map[string]ir.Pos{}
		cmdGetters := map[string]ir.Pos{}
		cmdShorts := map[string]ir.Pos{}
		for _, idx := range cm.KeyIdx {
			k := m.Keys[idx]
			cmdFlags[k.Flag] = k.Pos
			cmdGetters[k.Getter] = k.Pos
			// The engine also binds the flags of RelevantIf conditions.
			for _, c := range k.RelevantIf {
				cmdFlags[m.Keys[c].Flag] = m.Keys[c].Pos
			}
		}
		for _, k := range c.Args {
			if !keyNameRE.MatchString(k.Name) {
				bad(k.Pos, "key name %q must be lower-case words of a-z and 0-9 joined by single underscores, with dots between path segments", k.Name)
				continue
			}
			km := &KeyModel{
				Index:    len(m.Keys),
				Path:     k.Name,
				Desc:     k.Desc,
				FlagOnly: true,
				Pos:      k.Pos,
			}
			if strings.TrimSpace(k.Desc) == "" {
				bad(k.Pos, "key %s needs a description", km.Path)
			}
			km.declPath, km.ir, km.Kind, km.FormatHint = km.Path, k, string(k.Kind), k.Format
			checkFormat(k, km.Path, bad)
			km.Getter = nm.pascal(k.Name)
			km.Field = c.Name + km.Getter
			km.Flag = dashed(k.Name)
			km.Env = ""
			switch {
			case k.Env != "" || k.FileKey != "" || k.Sources != nil:
				bad(k.Pos, "argument %s of %s is flag-only, so Env, Key and Sources don't apply", km.Path, c.Name)
				continue
			case !naming(km, k, app, bad, func(goName string) { km.Getter = goName; km.Field = c.Name + goName }):
				continue
			}
			if km.Short != "" {
				if km.Short == "h" {
					bad(k.Pos, "short flag -h of %s collides with the built-in help flag", km.Path)
				} else if prev, ok := shorts[km.Short]; ok {
					bad(k.Pos, "short flag -%s of %s collides with another key's (declared at %s)", km.Short, km.Path, prev)
				} else if prev, ok := cmdShorts[km.Short]; ok {
					bad(k.Pos, "short flag -%s of %s collides with another flag on %s (declared at %s)", km.Short, km.Path, c.Name, prev)
				}
				cmdShorts[km.Short] = k.Pos
			}
			km.Hidden = k.Hidden

			if reservedMethods[km.Getter] {
				bad(k.Pos, "getter %s of %s is reserved for a method on command types; rename the key", km.Getter, km.Path)
			} else if prev, ok := cmdGetters[km.Getter]; ok {
				bad(k.Pos, "getter %s of %s collides with another getter on %s (declared at %s)", km.Getter, km.Path, c.Name, prev)
			}
			cmdGetters[km.Getter] = k.Pos

			if km.Flag == "help" {
				bad(k.Pos, "flag --help of %s collides with the built-in help flag", km.Path)
			} else if app.ConfigFile != "" && km.Flag == "config" {
				bad(k.Pos, "flag --config of %s collides with the config file flag", km.Path)
			} else if prev, ok := cmdFlags[km.Flag]; ok {
				bad(k.Pos, "flag --%s of %s collides with another flag on %s (declared at %s)", km.Flag, km.Path, c.Name, prev)
			}
			cmdFlags[km.Flag] = k.Pos

			if prev, ok := fields[km.Field]; ok {
				bad(k.Pos, "Go name %s of %s collides with another key or group (declared at %s)", km.Field, km.Path, prev)
			}
			fields[km.Field] = k.Pos

			if len(k.Problems) > 0 {
				for _, p := range k.Problems {
					bad(k.Pos, "%s: %s", km.Path, p)
				}
				continue
			}
			if k.Kind == ir.KindSecret {
				bad(k.Pos, "argument %s of %s is a Secret, which never has a flag, and arguments are flag-only", km.Path, c.Name)
				continue
			}
			if err := kindInfo(km, k, imp); err != nil {
				bad(k.Pos, "%v", err)
				continue
			}
			m.keyExtras(km, k, imp, bad)
			km.Required = k.Required
			if len(k.Aliases) > 0 {
				bad(k.Pos, "aliases aren't supported on arguments")
			}
			if k.Deprecated != "" {
				if strings.TrimSpace(k.Deprecated) == "" {
					bad(k.Pos, "deprecated message of %s must not be blank", km.Path)
				}
				km.Deprecated = k.Deprecated
			}
			if len(k.Tags) > 0 {
				bad(k.Pos, "argument %s of %s has tags, but arguments belong to no interface", km.Path, c.Name)
			}
			if k.Mutable {
				bad(k.Pos, "argument %s of %s can't be Mutable: arguments are flags of one run", km.Path, c.Name)
			}

			cm.Args = append(cm.Args, km)
			cm.KeyIdx = append(cm.KeyIdx, km.Index)
			m.Keys = append(m.Keys, km)
		}
		cm.HasStore = c.WithStore
		for _, i := range cm.KeyIdx {
			cm.HasStore = cm.HasStore || m.Keys[i].Mutable
			cm.HasMutable = cm.HasMutable || m.Keys[i].Mutable
		}
		if c.WithStore && app.Store == "" {
			bad(c.Pos, "command %s uses WithStore, but the app has no store; add App.Store(pathKey)", c.Name)
		}
		if cm.HasStore && m.StoreIdx >= 0 && !slices.Contains(cm.KeyIdx, m.StoreIdx) {
			cm.KeyIdx = append(cm.KeyIdx, m.StoreIdx)
		}
		sort.Ints(cm.KeyIdx)
		// Go promotes a method only if one embedded group has it, so a
		// computed method must be unique on the command type.
		// Getter clashes are reported above; this catches computed ones.
		owner := map[string]string{"Args": "the command"}
		computedBy := map[string]bool{}
		for _, k := range cm.Forward {
			owner[k.Getter] = "the command"
		}
		for _, k := range cm.Args {
			owner[k.Getter] = "the command"
		}
		for _, g := range cm.Groups {
			names := methodNames(g)
			computed := computedNames(g)
			sorted := make([]string, 0, len(names))
			for name := range names {
				sorted = append(sorted, name)
			}
			sort.Strings(sorted)
			for _, name := range sorted {
				if prev, ok := owner[name]; ok && prev != g.Path && (computed[name] || computedBy[name]) {
					bad(c.Pos, "command %s gets method %s from both %s and group %q; Go can't promote it, so rename a computed method", c.Name, name, prev, g.Path)
				}
				owner[name] = g.Path
				computedBy[name] = computedBy[name] || computed[name]
			}
		}
		m.Commands = append(m.Commands, cm)
	}

	if app.Labels {
		m.Labels = true
		// i18n's labels generator declares these in this package (labels/v1
		// reserves them), so cfgx claims them like its own identifiers.
		claim("L10n", app.Pos, "label lookup (App.Labels)")
		claim("l10n", app.Pos, "label table (App.Labels)")
		// Paths are unique: a key is a leaf, so no group, key or other
		// enum value lives under an enum value's path.
		label := func(v, path, text string, pos ir.Pos, what string) {
			if v != "" {
				claim(v, pos, what)
			}
			m.L10n = append(m.L10n, L10nModel{Var: v, Path: path, Key: "settings." + path, Text: text})
		}
		for _, g := range m.Groups {
			label("L10n"+g.Iface, g.Path, g.Desc, g.pos, "label of group "+g.Path)
			for _, k := range g.Keys {
				label("L10n"+k.Getter, k.Path, k.Desc, k.Pos, "label of "+k.Path)
				if !k.ir.EnumLabeled {
					for _, e := range k.Enum {
						label("", k.Path+"."+e.Text, e.Text, k.Pos, "")
					}
				}
			}
		}
	}

	// The packages the getters' types need, such as time.
	m.Imports = imp.imports(len(m.Commands) > 0)

	if len(probs) > 0 {
		return nil, probs
	}
	m.Warnings = warnings
	return m, nil
}

// checkRules resolves the rules' keys and checks them: the right number of
// distinct keys, no non-zero defaults on exclusive rules (A4), and no cycles
// of RelevantIf.
func checkRules(app *ir.App, m *Model, bad func(ir.Pos, string, ...any)) {
	byPath := map[string]*KeyModel{}
	for _, k := range m.Keys {
		byPath[k.declPath] = k
	}
	for _, r := range app.Rules {
		var keys []*KeyModel
		seen := map[string]bool{}
		ok := true
		for _, p := range r.Keys {
			k := byPath[p]
			if k == nil {
				bad(r.Pos, "%s refers to key %s, which doesn't exist", r.Kind, p)
				ok = false
				continue
			}
			if seen[p] {
				bad(r.Pos, "%s lists %s twice", r.Kind, p)
				ok = false
				continue
			}
			seen[p] = true
			keys = append(keys, k)
		}
		if !ok {
			continue
		}
		switch r.Kind {
		case ir.RuleAtMostOne, ir.RuleExactlyOne, ir.RuleAllOrNone:
			if len(keys) < 2 {
				bad(r.Pos, "%s needs at least two keys", r.Kind)
				continue
			}
			for _, k := range keys {
				if k.nonZeroDefault() {
					bad(r.Pos, "%s can't include %s, whose default %s counts as set; rules are value-based (A4), so drop the default", r.Kind, k.Path, k.DefaultText)
				}
			}
		case ir.RuleRequires, ir.RuleRelevantIf:
			if len(keys) != 2 {
				bad(r.Pos, "%s takes two keys", r.Kind)
				continue
			}
			if r.Kind == ir.RuleRelevantIf {
				keys[0].RelevantIf = append(keys[0].RelevantIf, keys[1].Index)
				continue // not a rule the engine checks: it decides loading
			}
		default:
			bad(r.Pos, "unknown rule %q", r.Kind)
			continue
		}
		rm := &RuleModel{Kind: string(r.Kind), Group: r.Group}
		for _, k := range keys {
			rm.Keys = append(rm.Keys, k.Index)
		}
		m.Rules = append(m.Rules, rm)
	}
	// RelevantIf must not loop: a matters if b is set, b if a is set.
	state := map[int]int{} // 1 visiting, 2 done
	onCycle := -1          // a key on the cycle found
	var visit func(i int) bool
	visit = func(i int) bool {
		switch state[i] {
		case 1:
			onCycle = i
			return false
		case 2:
			return true
		}
		state[i] = 1
		for _, c := range m.Keys[i].RelevantIf {
			if !visit(c) {
				return false
			}
		}
		state[i] = 2
		return true
	}
	for _, k := range m.Keys {
		if !visit(k.Index) {
			p := m.Keys[onCycle].Path
			for _, r := range app.Rules {
				if r.Kind == ir.RuleRelevantIf && len(r.Keys) == 2 && r.Keys[0] == p {
					bad(r.Pos, "RelevantIf rules on %s form a cycle", p)
					break
				}
			}
			return
		}
	}
}

// methodNames counts the methods of a group's interface by name: getters and
// computed methods, its descendants' included.
func methodNames(g *GroupModel) map[string]int {
	n := map[string]int{}
	var add func(g *GroupModel)
	add = func(g *GroupModel) {
		for _, k := range g.Keys {
			n[k.Getter]++
		}
		for _, c := range g.Computed {
			n[c.Name]++
		}
		for _, ch := range g.Children {
			add(ch)
		}
	}
	add(g)
	return n
}

// computedNames is the set of computed methods in a group's interface,
// nested groups included.
func computedNames(g *GroupModel) map[string]bool {
	n := map[string]bool{}
	var add func(g *GroupModel)
	add = func(g *GroupModel) {
		for _, c := range g.Computed {
			n[c.Name] = true
		}
		for _, ch := range g.Children {
			add(ch)
		}
	}
	add(g)
	return n
}

func hasUsedAncestor(g *GroupModel, used map[string]bool) bool {
	for p := g.Parent; p != nil; p = p.Parent {
		if used[p.Path] {
			return true
		}
	}
	return false
}

// checkConfigFile checks App.ConfigFile and App.Formats.
func checkConfigFile(app *ir.App, bad func(ir.Pos, string, ...any)) {
	base := app.ConfigFile
	if base == "" {
		if len(app.SearchPaths) > 0 {
			bad(app.Pos, "ConfigFile needs a basename, such as \"config\"")
		}
		if len(app.Formats) > 0 {
			bad(app.Pos, "Formats has no effect without ConfigFile")
		}
		return
	}
	switch {
	case base == "." || base == ".." || strings.ContainsAny(base, `/\`):
		bad(app.Pos, "ConfigFile basename %q must be a file name without a directory; put directories in the search paths", base)
	case strings.HasSuffix(base, ".yaml") || strings.HasSuffix(base, ".yml") || strings.HasSuffix(base, ".json"):
		bad(app.Pos, "ConfigFile basename %q must not have an extension: cfgx tries .yaml, .yml and .json", base)
	}
	for _, p := range app.SearchPaths {
		if strings.TrimSpace(p) == "" {
			bad(app.Pos, "ConfigFile has an empty search path; use \".\" for the working directory")
		}
	}
	seen := map[string]bool{}
	for _, f := range app.Formats {
		if f != "yaml" && f != "json" {
			bad(app.Pos, "unknown config file format %q; use dsl.YAML or dsl.JSON", f)
		}
		if seen[f] {
			bad(app.Pos, "Formats lists %s twice", f)
		}
		seen[f] = true
	}
}

// TopGroups are the groups that aren't nested in another.
func (m *Model) TopGroups() []*GroupModel {
	var out []*GroupModel
	for _, g := range m.Groups {
		if g.Parent == nil {
			out = append(out, g)
		}
	}
	return out
}

// checkFormat checks a key's format hint (A19): only a Text key has one, from
// the closed set, and time.Time, which parses only RFC 3339 date-times, has
// date-time and no other.
func checkFormat(k ir.Key, path string, bad func(ir.Pos, string, ...any)) {
	if k.Format != "" && (k.Kind != ir.KindText || !ir.ValidFormat(k.Format)) {
		bad(k.Pos, "key %s has format %q, which only a Text key may have, and only date-time or date", path, k.Format)
	}
	if k.Kind == ir.KindText && k.Type != nil && k.Type.Path == "time" && k.Type.Name == "Time" && k.Format != "date-time" {
		bad(k.Pos, "key %s is a time.Time, which parses only RFC 3339 date-times; its format is date-time, not %q", path, k.Format)
	}
}
