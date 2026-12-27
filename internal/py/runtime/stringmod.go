package runtime

import (
	"strconv"
	"strings"
)

// _string, which CPython's string.Formatter is built on (Objects/stringlib/unicode_format.h):
// formatter_parser splits a format string into (literal, field name, format spec, conversion)
// pieces, and formatter_field_name_split a field name into its first part and its (is_attr, key)
// accessors. Each returns an iterator of CPython's type (formatteriterator, fieldnameiterator).

type fmtPiece struct {
	literal              string
	field, spec, convert string
	hasField, hasConvert bool
	expand               bool // the spec holds a replacement field (format_spec_needs_expanding)
}

// formatterParse is MarkupIterator over s, every piece.
func formatterParse(s string) ([]fmtPiece, error) {
	var out []fmtPiece
	it := markupIter{s: []rune(s)}
	for {
		p, ok, err := it.next()
		if err != nil || !ok {
			return out, err
		}
		out = append(out, p)
	}
}

// markupIter is MarkupIterator: a format string's pieces one at a time, so that an error is met
// only when its piece is reached.
type markupIter struct {
	s   []rune
	pos int
}

// next is MarkupIterator_next and parse_field: the literal text up to a field, then the field;
// false at the end.
func (m *markupIter) next() (fmtPiece, bool, error) {
	if m.pos >= len(m.s) {
		return fmtPiece{}, false, nil
	}
	start := m.pos
	var c rune
	markup := false
	for m.pos < len(m.s) {
		c = m.s[m.pos]
		m.pos++
		if c == '{' || c == '}' {
			markup = true
			break
		}
	}
	atEnd := m.pos >= len(m.s)
	n := m.pos - start
	if markup && c == '}' && (atEnd || m.s[m.pos] != c) {
		return fmtPiece{}, false, raise("ValueError", "Single '}' encountered in format string")
	}
	if markup && atEnd && c == '{' {
		return fmtPiece{}, false, raise("ValueError", "Single '{' encountered in format string")
	}
	if !atEnd {
		if m.s[m.pos] == c {
			// An escaped brace: the literal keeps one.
			m.pos++
			markup = false
		} else {
			n--
		}
	}
	p := fmtPiece{literal: string(m.s[start : start+n])}
	if !markup {
		return p, true, nil
	}
	p.hasField = true
	// The field name runs to '}', ':' or '!', a bracketed key taken whole.
	fs := m.pos
	c = 0
name:
	for m.pos < len(m.s) {
		c = m.s[m.pos]
		m.pos++
		switch c {
		case '{':
			return fmtPiece{}, false, raise("ValueError", "unexpected '{' in field name")
		case '[':
			for m.pos < len(m.s) && m.s[m.pos] != ']' {
				m.pos++
			}
		case '}', ':', '!':
			break name
		}
	}
	p.field = string(m.s[fs:max(m.pos-1, fs)])
	if c != '!' && c != ':' {
		if c != '}' {
			return fmtPiece{}, false, raise("ValueError", "expected '}' before end of string")
		}
		return p, true, nil
	}
	if c == '!' {
		if m.pos >= len(m.s) {
			return fmtPiece{}, false, raise("ValueError", "end of string while looking for conversion specifier")
		}
		p.convert, p.hasConvert = string(m.s[m.pos]), true
		m.pos++
		if m.pos < len(m.s) {
			c = m.s[m.pos]
			m.pos++
			if c == '}' {
				return p, true, nil
			}
			if c != ':' {
				return fmtPiece{}, false, raise("ValueError", "expected ':' after conversion specifier")
			}
		}
	}
	ss, depth := m.pos, 1
	for m.pos < len(m.s) {
		c = m.s[m.pos]
		m.pos++
		switch c {
		case '{':
			p.expand = true
			depth++
		case '}':
			if depth--; depth == 0 {
				p.spec = string(m.s[ss : m.pos-1])
				return p, true, nil
			}
		}
	}
	return fmtPiece{}, false, raise("ValueError", "unmatched '{' in format spec")
}

type fieldPart struct {
	attr bool
	key  string
}

// fieldNameSplit is FieldNameIterator: the first part, then each .attr and [key]; on an error,
// the parts before it.
func fieldNameSplit(name string) (string, []fieldPart, error) {
	first := len(name)
	if i := strings.IndexAny(name, ".["); i >= 0 {
		first = i
	}
	var parts []fieldPart
	rest := name[first:]
	for rest != "" {
		switch rest[0] {
		case '.':
			end := len(rest)
			if i := strings.IndexAny(rest[1:], ".["); i >= 0 {
				end = i + 1
			}
			if end == 1 {
				return name[:first], parts, raise("ValueError", "Empty attribute in format string")
			}
			parts = append(parts, fieldPart{true, rest[1:end]})
			rest = rest[end:]
		case '[':
			end := strings.IndexByte(rest, ']')
			if end < 0 {
				return name[:first], parts, raise("ValueError", "Missing ']' in format string")
			}
			if end == 1 {
				return name[:first], parts, raise("ValueError", "Empty attribute in format string")
			}
			parts = append(parts, fieldPart{false, rest[1:end]})
			rest = rest[end+1:]
			if rest != "" && rest[0] != '.' && rest[0] != '[' {
				return name[:first], parts, raise("ValueError", "Only '.' or '[' may follow ']' in format field specifier")
			}
		default:
			return name[:first], parts, raise("ValueError", "Only '.' or '[' may follow ']' in format field specifier")
		}
	}
	return name[:first], parts, nil
}

// fieldKey is a part's key: an int when it is all digits, as get_integer reads it.
func (r *Runtime) fieldKey(s string) (Value, error) {
	if s != "" && strings.Trim(s, "0123456789") == "" {
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return Int(n), nil
		}
		return Value{}, raise("ValueError", "Too many decimal digits in format string")
	}
	return r.newStr(s)
}

// nativeIter makes an instance of the native iterator class name (in builtins: _string's
// formatteriterator, the context's keys) over items.
func (r *Runtime) nativeIter(name string, items []Value) (Value, error) {
	cls, err := r.nativeIterClass(name)
	if err != nil {
		return Value{}, err
	}
	l, err := r.newList(items)
	if err != nil {
		return Value{}, err
	}
	r.hold(l)
	it, err := r.getIter(l)
	if err != nil {
		return Value{}, err
	}
	r.hold(it)
	return r.ioNew(cls, ioStringIter, it)
}

func (r *Runtime) nativeIterClass(name string) (Value, error) {
	if c, ok := r.hostClasses["builtins."+name]; ok {
		return c, nil
	}
	c, err := r.goClass("builtins", name, typeValue(tyObject), nativeIterMembers)
	if err != nil {
		return Value{}, err
	}
	if r.hostClasses == nil {
		r.hostClasses = map[string]Value{}
	}
	r.forever(c)
	r.hostClasses["builtins."+name] = c
	return c, nil
}

var nativeIterMembers []member

func lazyInit93() {
	nativeIterMembers = []member{
		{"__iter__", methodFn("__iter__", func(r *Runtime, args []Value) (Value, error) { return args[0], nil })},
		{"__next__", methodFn("__next__", func(r *Runtime, args []Value) (Value, error) {
			st, _, ok := r.ioKind(args[0])
			if !ok {
				return Value{}, raise("TypeError", "descriptor '__next__' requires a formatter iterator")
			}
			v, more, err := r.next(r.ioField(st, 0))
			if err != nil {
				return Value{}, err
			}
			if !more {
				return Value{}, raise("StopIteration", "")
			}
			return v, nil
		})},
	}
	modFn("_string", "formatter_parser", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("formatter_parser", args, 1, 1); err != nil {
			return Value{}, err
		}
		text, ok := r.strValue(args[0])
		if !ok {
			return Value{}, raise("TypeError", "expected str, got %s", r.typeName(args[0]))
		}
		pieces, err := formatterParse(text)
		if err != nil {
			return Value{}, err
		}
		items := make([]Value, len(pieces))
		for i, p := range pieces {
			fields := []Value{None, None, None, None}
			var err error
			if fields[0], err = r.newStr(p.literal); err != nil {
				return Value{}, err
			}
			if p.hasField {
				if fields[1], err = r.newStr(p.field); err != nil {
					return Value{}, err
				}
				if fields[2], err = r.newStr(p.spec); err != nil {
					return Value{}, err
				}
				if p.hasConvert {
					if fields[3], err = r.newStr(p.convert); err != nil {
						return Value{}, err
					}
				}
			}
			for _, f := range fields {
				r.hold(f)
			}
			if items[i], err = r.newTuple(fields); err != nil {
				return Value{}, err
			}
			r.hold(items[i])
		}
		return r.nativeIter("formatteriterator", items)
	})
	modFn("_string", "formatter_field_name_split", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("formatter_field_name_split", args, 1, 1); err != nil {
			return Value{}, err
		}
		text, ok := r.strValue(args[0])
		if !ok {
			return Value{}, raise("TypeError", "expected str, got %s", r.typeName(args[0]))
		}
		first, parts, err := fieldNameSplit(text)
		if err != nil {
			return Value{}, err
		}
		fv, err := r.fieldKey(first)
		if err != nil {
			return Value{}, err
		}
		if first == "" {
			if fv, err = r.newStr(""); err != nil {
				return Value{}, err
			}
		}
		r.hold(fv)
		items := make([]Value, len(parts))
		for i, p := range parts {
			k := Value{}
			if p.attr {
				k, err = r.newStr(p.key)
			} else {
				k, err = r.fieldKey(p.key)
			}
			if err != nil {
				return Value{}, err
			}
			r.hold(k)
			if items[i], err = r.newTuple([]Value{Bool(p.attr), k}); err != nil {
				return Value{}, err
			}
			r.hold(items[i])
		}
		it, err := r.nativeIter("fieldnameiterator", items)
		if err != nil {
			return Value{}, err
		}
		return r.newTuple([]Value{fv, it})
	})
}

func init() { lazyInits = append(lazyInits, lazyInit93) }
