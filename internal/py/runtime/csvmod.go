package runtime

import (
	"fmt"
	"math"
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// _csv is docs/56 §7.68, a port of CPython 3.12's Modules/_csv.c: the Dialect type, the reader's
// state machine and the writer, over native records (the _io record, kinds ioCSV*). It replaces
// warp's _csv.py.

const (
	csvNotSet = -1
	csvEOL    = -2
)

const (
	quoteMinimal = iota
	quoteAll
	quoteNonnumeric
	quoteNone
	quoteStrings
	quoteNotnull
)

type csvDialect struct {
	delimiter, escapechar, quotechar      rune
	doublequote, skipinitialspace, strict bool
	lineterminator                        []rune
	quoting                               int
}

// Dialect record fields after the kind.
const (
	cdDelimiter = iota
	cdDoublequote
	cdEscapechar
	cdLineterminator
	cdQuotechar
	cdQuoting
	cdSkipinitialspace
	cdStrict
)

func (r *Runtime) csvClass(name string) Value { return r.hostClasses["_csv."+name] }

func (r *Runtime) csvError(format string, a ...any) error {
	msg, err := r.newStr(fmt.Sprintf(format, a...))
	if err != nil {
		return err
	}
	exc, err := r.call(r.csvClass("Error"), []Value{msg})
	if err != nil {
		return err
	}
	return r.excError(exc)
}

func (r *Runtime) csvDialectOf(v Value) (csvDialect, bool) {
	st, k, ok := r.ioKind(v)
	if !ok || k != ioCSVDialect {
		return csvDialect{}, false
	}
	b := func(i int) bool { return r.ioInt(st, i) != 0 }
	return csvDialect{
		delimiter: rune(r.ioInt(st, cdDelimiter)), escapechar: rune(r.ioInt(st, cdEscapechar)),
		quotechar: rune(r.ioInt(st, cdQuotechar)), doublequote: b(cdDoublequote), skipinitialspace: b(cdSkipinitialspace),
		strict: b(cdStrict), lineterminator: []rune(func() string { s, _ := r.strValue(r.ioField(st, cdLineterminator)); return s }()),
		quoting: r.ioInt(st, cdQuoting),
	}, true
}

var csvDialectKeys = []string{"dialect", "delimiter", "doublequote", "escapechar", "lineterminator", "quotechar", "quoting",
	"skipinitialspace", "strict"}

// csvSetChar is _set_char and _set_char_or_none.
func (r *Runtime) csvSetChar(name string, src Value, dflt rune, orNone bool) (rune, error) {
	switch {
	case src.Kind == 0:
		return dflt, nil
	case orNone && src.Kind == model.KNone:
		return csvNotSet, nil
	case r.unwrap(src).Kind != value.KindString:
		if orNone {
			return 0, raise("TypeError", "\"%s\" must be string or None, not %s", name, r.typeName(src))
		}
		return 0, raise("TypeError", "\"%s\" must be string, not %s", name, r.typeName(src))
	}
	text, _ := r.strValue(src)
	rs := []rune(text)
	if len(rs) != 1 {
		return 0, raise("TypeError", "\"%s\" must be a 1-character string", name)
	}
	return rs[0], nil
}

// newDialect is dialect_new: the dialect argument (a registered name or any object whose
// attributes give the defaults) and the keyword overrides, validated.
func (r *Runtime) newDialect(cls Value, args []Value, kwn []string, kwv []Value) (Value, error) {
	if len(args) > len(csvDialectKeys) {
		return Value{}, raise("TypeError", "function takes at most %d arguments (%d given)", len(csvDialectKeys), len(args)+len(kwn))
	}
	var src [9]Value
	copy(src[:], args)
	for i, k := range kwn {
		j := indexOf(csvDialectKeys, k)
		if j < 0 {
			return Value{}, raise("TypeError", "'%s' is an invalid keyword argument for this function", k)
		}
		if src[j].Kind != 0 {
			return Value{}, raise("TypeError", "argument for function given by name ('%s') and position (%d)", k, j+1)
		}
		src[j] = kwv[i]
	}
	dialect := src[0]
	if dialect.Kind != 0 {
		if dialect.Kind == value.KindString {
			d, err := r.csvGetDialect(dialect)
			if err != nil {
				return Value{}, err
			}
			dialect = d
		}
		reuse := true
		for _, v := range src[1:] {
			reuse = reuse && v.Kind == 0
		}
		if reuse {
			if ok, err := r.isinstance(dialect, r.csvClass("Dialect")); err != nil || ok {
				return dialect, err
			}
		}
		r.hold(dialect)
		for i, k := range csvDialectKeys[1:] {
			if src[i+1].Kind == 0 {
				if v, err := r.getAttr(dialect, k); err == nil {
					src[i+1] = v
					r.hold(v)
				} else if _, isPy := err.(*PyError); !isPy {
					return Value{}, err
				}
			}
		}
	}
	var d csvDialect
	var err error
	if d.delimiter, err = r.csvSetChar("delimiter", src[1], ',', false); err != nil {
		return Value{}, err
	}
	setBool := func(v Value, dflt bool) (bool, error) {
		if v.Kind == 0 {
			return dflt, nil
		}
		return r.truth(v)
	}
	if d.doublequote, err = setBool(src[2], true); err != nil {
		return Value{}, err
	}
	if d.escapechar, err = r.csvSetChar("escapechar", src[3], csvNotSet, true); err != nil {
		return Value{}, err
	}
	lt := src[4]
	switch {
	case lt.Kind == 0:
		if lt, err = r.newStr("\r\n"); err != nil {
			return Value{}, err
		}
		r.hold(lt)
	case lt.Kind == model.KNone:
	case r.unwrap(lt).Kind != value.KindString:
		return Value{}, raise("TypeError", "\"lineterminator\" must be a string")
	}
	if d.quotechar, err = r.csvSetChar("quotechar", src[5], '"', true); err != nil {
		return Value{}, err
	}
	d.quoting = quoteMinimal
	if q := src[6]; q.Kind != 0 {
		if q.Kind != model.KInt && q.Kind != value.KindBigInt {
			return Value{}, raise("TypeError", "\"quoting\" must be an integer")
		}
		n := r.bigOf(q)
		if !n.IsInt64() || n.Int64() > math.MaxInt32 || n.Int64() < math.MinInt32 {
			return Value{}, raise("OverflowError", "Python int too large to convert to C int")
		}
		d.quoting = int(n.Int64())
	}
	if d.skipinitialspace, err = setBool(src[7], false); err != nil {
		return Value{}, err
	}
	if d.strict, err = setBool(src[8], false); err != nil {
		return Value{}, err
	}
	if d.quoting < quoteMinimal || d.quoting > quoteNotnull {
		return Value{}, raise("TypeError", "bad \"quoting\" value")
	}
	if src[5].Kind == model.KNone && src[6].Kind == 0 {
		d.quoting = quoteNone
	}
	if d.quoting != quoteNone && d.quotechar == csvNotSet {
		return Value{}, raise("TypeError", "quotechar must be set if quoting enabled")
	}
	if lt.Kind == model.KNone {
		return Value{}, raise("TypeError", "lineterminator must be set")
	}
	return r.ioNew(cls, ioCSVDialect, rawInt(int64(d.delimiter)), rawInt(int64(b2i(d.doublequote))),
		rawInt(int64(d.escapechar)), lt, rawInt(int64(d.quotechar)), rawInt(int64(d.quoting)),
		rawInt(int64(b2i(d.skipinitialspace))), rawInt(int64(b2i(d.strict))))
}

// csvCallDialect is _call_dialect: Dialect(dialect, **kwargs), Dialect(**kwargs) without one.
func (r *Runtime) csvCallDialect(dialect Value, kwn []string, kwv []Value) (Value, error) {
	var args []Value
	if dialect.Kind != 0 {
		args = []Value{dialect}
	}
	return r.callKw(r.csvClass("Dialect"), args, kwn, kwv)
}

func (r *Runtime) csvGetDialect(name Value) (Value, error) {
	v, ok, err := r.dictGet(mem.Ref(r.csvDialects.Payload), name)
	if err != nil {
		return Value{}, err
	}
	if !ok {
		return Value{}, r.csvError("unknown dialect")
	}
	return v, nil
}

// Reader states.
const (
	csvStartRecord = iota
	csvStartField
	csvEscapedChar
	csvInField
	csvInQuotedField
	csvEscapeInQuotedField
	csvQuoteInQuotedField
	csvEatCRNL
	csvAfterEscapedCRNL
)

// csvParser is a reader's parse state for one record. numeric marks a field that began unquoted
// under QUOTE_NONNUMERIC, which 3.12's reader converts to a float.
type csvParser struct {
	r       *Runtime
	d       csvDialect
	fields  []Value
	field   []rune
	state   int
	numeric bool
}

func (p *csvParser) saveField() error {
	r := p.r
	f, err := r.newStr(string(p.field))
	if err != nil {
		return err
	}
	p.field = p.field[:0]
	if p.numeric {
		p.numeric = false
		r.hold(f)
		if f, err = r.call(typeValue(tyFloat), []Value{f}); err != nil {
			return err
		}
	}
	r.hold(f)
	p.fields = append(p.fields, f)
	return nil
}

func (p *csvParser) addChar(c rune) error {
	if int64(len(p.field)) >= p.r.csvFieldLimit {
		return p.r.csvError("field larger than field limit (%d)", p.r.csvFieldLimit)
	}
	p.field = append(p.field, c)
	return nil
}

// process is parse_process_char.
func (p *csvParser) process(c rune) error {
	d := p.d
	nl := c == '\n' || c == '\r'
	endState := func() int {
		if c == csvEOL {
			return csvStartRecord
		}
		return csvEatCRNL
	}
	switch p.state {
	case csvStartRecord:
		if c == csvEOL {
			return nil
		}
		if nl {
			p.state = csvEatCRNL
			return nil
		}
		p.state = csvStartField
		fallthrough
	case csvStartField:
		switch {
		case nl || c == csvEOL:
			if err := p.saveField(); err != nil {
				return err
			}
			p.state = endState()
		case c == d.quotechar && d.quoting != quoteNone:
			p.state = csvInQuotedField
		case c == d.escapechar:
			p.state = csvEscapedChar
		case c == ' ' && d.skipinitialspace:
		case c == d.delimiter:
			return p.saveField()
		default:
			p.numeric = d.quoting == quoteNonnumeric
			if err := p.addChar(c); err != nil {
				return err
			}
			p.state = csvInField
		}
	case csvEscapedChar:
		if nl {
			if err := p.addChar(c); err != nil {
				return err
			}
			p.state = csvAfterEscapedCRNL
			return nil
		}
		if c == csvEOL {
			c = '\n'
		}
		if err := p.addChar(c); err != nil {
			return err
		}
		p.state = csvInField
	case csvAfterEscapedCRNL, csvInField:
		if p.state == csvAfterEscapedCRNL && c == csvEOL {
			return nil
		}
		switch {
		case nl || c == csvEOL:
			if err := p.saveField(); err != nil {
				return err
			}
			p.state = endState()
		case c == d.escapechar:
			p.state = csvEscapedChar
		case c == d.delimiter:
			if err := p.saveField(); err != nil {
				return err
			}
			p.state = csvStartField
		default:
			if err := p.addChar(c); err != nil {
				return err
			}
			p.state = csvInField
		}
	case csvInQuotedField:
		switch {
		case c == csvEOL:
		case c == d.escapechar:
			p.state = csvEscapeInQuotedField
		case c == d.quotechar && d.quoting != quoteNone:
			if d.doublequote {
				p.state = csvQuoteInQuotedField
			} else {
				p.state = csvInField
			}
		default:
			return p.addChar(c)
		}
	case csvEscapeInQuotedField:
		if c == csvEOL {
			c = '\n'
		}
		if err := p.addChar(c); err != nil {
			return err
		}
		p.state = csvInQuotedField
	case csvQuoteInQuotedField:
		switch {
		case d.quoting != quoteNone && c == d.quotechar:
			if err := p.addChar(c); err != nil {
				return err
			}
			p.state = csvInQuotedField
		case c == d.delimiter:
			if err := p.saveField(); err != nil {
				return err
			}
			p.state = csvStartField
		case nl || c == csvEOL:
			if err := p.saveField(); err != nil {
				return err
			}
			p.state = endState()
		case !d.strict:
			if err := p.addChar(c); err != nil {
				return err
			}
			p.state = csvInField
		default:
			return p.r.csvError("'%c' expected after '%c'", d.delimiter, d.quotechar)
		}
	case csvEatCRNL:
		switch {
		case nl:
		case c == csvEOL:
			p.state = csvStartRecord
		default:
			return p.r.csvError("new-line character seen in unquoted field - do you need to open the file with newline=''?")
		}
	}
	return nil
}

// Reader and writer record fields after the kind.
const (
	crIter = iota
	crDialect
	crLineNum
)

const (
	cwWrite = iota
	cwDialect
)

// csvReaderNext is Reader_iternext.
func (r *Runtime) csvReaderNext(self Value) (Value, error) {
	st, err := r.ioState(self, ioCSVReader, "__next__")
	if err != nil {
		return Value{}, err
	}
	d, _ := r.csvDialectOf(r.ioField(st, crDialect))
	p := &csvParser{r: r, d: d, state: csvStartRecord}
	for {
		line, more, err := r.next(r.ioField(st, crIter))
		if err != nil {
			return Value{}, err
		}
		if !more {
			if len(p.field) != 0 || p.state == csvInQuotedField {
				if d.strict {
					return Value{}, r.csvError("unexpected end of data")
				}
				if err := p.saveField(); err != nil {
					return Value{}, err
				}
				break
			}
			return Value{}, raise("StopIteration", "")
		}
		text, ok := r.strValue(line)
		if !ok {
			return Value{}, r.csvError("iterator should return strings, not %.200s (the file should be opened in text mode)", r.typeName(line))
		}
		r.ioSetInt(st, crLineNum, r.ioInt(st, crLineNum)+1)
		for _, c := range text {
			if err := p.process(c); err != nil {
				return Value{}, err
			}
		}
		if err := p.process(csvEOL); err != nil {
			return Value{}, err
		}
		if p.state == csvStartRecord {
			break
		}
	}
	return r.newList(p.fields)
}

// csvIsNumber is PyNumber_Check.
func (r *Runtime) csvIsNumber(v Value) bool {
	switch v.Kind {
	case model.KInt, model.KBool, value.KindBigInt, model.KFloat, model.KComplex:
		return true
	}
	for _, name := range []string{"__index__", "__int__", "__float__"} {
		if _, ok := r.special(v, name); ok {
			return true
		}
	}
	return false
}

// csvWriteRow is csv_writerow.
func (r *Runtime) csvWriteRow(self, row Value) (Value, error) {
	st, err := r.ioState(self, ioCSVWriter, "writerow")
	if err != nil {
		return Value{}, err
	}
	d, _ := r.csvDialectOf(r.ioField(st, cwDialect))
	it, err := r.getIter(row)
	if err != nil {
		if r.errIs(err, "TypeError") {
			return Value{}, r.csvError("iterable expected, not %.200s", r.typeName(row))
		}
		return Value{}, err
	}
	r.hold(it)
	var rec []rune
	nfields := 0
	nullField := false
	// appendField is join_append: the separator, then the field, quoted or escaped as the
	// dialect says.
	appendField := func(field []rune, quoted bool) error {
		var body []rune
		for _, c := range field {
			wantEscape := false
			if c == d.delimiter || c == d.escapechar || c == d.quotechar || c == '\n' || c == '\r' ||
				strings.ContainsRune(string(d.lineterminator), c) {
				if d.quoting == quoteNone {
					wantEscape = true
				} else {
					if c == d.quotechar {
						if d.doublequote {
							body = append(body, d.quotechar)
						} else {
							wantEscape = true
						}
					} else if c == d.escapechar {
						wantEscape = true
					}
					if !wantEscape {
						quoted = true
					}
				}
				if wantEscape {
					if d.escapechar == csvNotSet {
						return r.csvError("need to escape, but no escapechar set")
					}
					body = append(body, d.escapechar)
				}
			}
			body = append(body, c)
		}
		if nfields > 0 {
			rec = append(rec, d.delimiter)
		}
		if quoted {
			rec = append(rec, d.quotechar)
		}
		rec = append(rec, body...)
		if quoted {
			rec = append(rec, d.quotechar)
		}
		nfields++
		return nil
	}
	for {
		field, more, err := r.next(it)
		if err != nil {
			return Value{}, err
		}
		if !more {
			break
		}
		var quoted bool
		switch d.quoting {
		case quoteNonnumeric:
			quoted = !r.csvIsNumber(field)
		case quoteAll:
			quoted = true
		case quoteStrings:
			quoted = field.Kind == value.KindString
		case quoteNotnull:
			quoted = field.Kind != model.KNone
		}
		nullField = field.Kind == model.KNone
		var text []rune
		switch {
		case nullField:
		case field.Kind == value.KindString:
			text = []rune(r.m.ReadString(mem.Ref(field.Payload)))
		default:
			s, err := r.toStr(field)
			if err != nil {
				return Value{}, err
			}
			text = []rune(s)
		}
		if err := appendField(text, quoted); err != nil {
			return Value{}, err
		}
	}
	if nfields > 0 && len(rec) == 0 {
		if d.quoting == quoteNone || nullField && (d.quoting == quoteStrings || d.quoting == quoteNotnull) {
			return Value{}, r.csvError("single empty field record must be quoted")
		}
		nfields--
		if err := appendField(nil, true); err != nil {
			return Value{}, err
		}
	}
	rec = append(rec, d.lineterminator...)
	line, err := r.newStr(string(rec))
	if err != nil {
		return Value{}, err
	}
	r.hold(line)
	return r.call(r.ioField(st, cwWrite), []Value{line})
}

var csvDialectMembers, csvReaderMembers, csvWriterMembers []member
var csvDialectAttrs, csvReaderAttrs, csvWriterAttrs []nativeAttr

func lazyInit14() {
	csvDialectMembers = []member{
		{"__new__", methodKw("__new__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			if len(args) == 0 || !isClass(args[0]) {
				return Value{}, raise("TypeError", "Dialect.__new__(X): X is not a type object")
			}
			return r.newDialect(args[0], args[1:], kwn, kwv)
		})},
	}
	for _, name := range []string{"__reduce__", "__reduce_ex__"} {
		csvDialectMembers = append(csvDialectMembers, member{name, methodFn(name, func(r *Runtime, args []Value) (Value, error) {
			return Value{}, raise("TypeError", "cannot pickle '%s' instances", r.className(r.classOf(args[0])))
		})})
	}
	getter := func(name string, fn func(r *Runtime, d csvDialect, st mem.Ref) (Value, error)) int {
		return methodFn(name, func(r *Runtime, args []Value) (Value, error) {
			st, err := r.ioState(args[0], ioCSVDialect, name)
			if err != nil {
				return Value{}, err
			}
			d, _ := r.csvDialectOf(args[0])
			return fn(r, d, st)
		})
	}
	charAttr := func(name string, pick func(d csvDialect) rune) nativeAttr {
		return nativeAttr{name, false, getter(name, func(r *Runtime, d csvDialect, st mem.Ref) (Value, error) {
			c := pick(d)
			if c == csvNotSet {
				return None, nil
			}
			return r.newStr(string(c))
		}), -1}
	}
	boolAttr := func(name string, i int) nativeAttr {
		return nativeAttr{name, true, getter(name, func(r *Runtime, d csvDialect, st mem.Ref) (Value, error) {
			return Bool(r.ioInt(st, i) != 0), nil
		}), -1}
	}
	csvDialectAttrs = []nativeAttr{
		boolAttr("skipinitialspace", cdSkipinitialspace), boolAttr("doublequote", cdDoublequote), boolAttr("strict", cdStrict),
		charAttr("delimiter", func(d csvDialect) rune { return d.delimiter }),
		charAttr("escapechar", func(d csvDialect) rune { return d.escapechar }),
		{"lineterminator", false, getter("lineterminator", func(r *Runtime, d csvDialect, st mem.Ref) (Value, error) {
			return r.ioField(st, cdLineterminator), nil
		}), -1},
		charAttr("quotechar", func(d csvDialect) rune { return d.quotechar }),
		{"quoting", false, getter("quoting", func(r *Runtime, d csvDialect, st mem.Ref) (Value, error) {
			return Int(int64(d.quoting)), nil
		}), -1},
	}

	field := func(kind int, name string, i int, isInt bool) nativeAttr {
		return nativeAttr{name, true, methodFn(name, func(r *Runtime, args []Value) (Value, error) {
			st, err := r.ioState(args[0], kind, name)
			if err != nil {
				return Value{}, err
			}
			if isInt {
				return Int(int64(r.ioInt(st, i))), nil
			}
			return r.ioField(st, i), nil
		}), -1}
	}
	csvReaderMembers = []member{
		{"__iter__", methodFn("__iter__", func(r *Runtime, args []Value) (Value, error) { return args[0], nil })},
		{"__next__", methodFn("__next__", func(r *Runtime, args []Value) (Value, error) { return r.csvReaderNext(args[0]) })},
	}
	csvReaderAttrs = []nativeAttr{field(ioCSVReader, "dialect", crDialect, false), field(ioCSVReader, "line_num", crLineNum, true)}
	csvWriterMembers = []member{
		{"writerow", methodFn("writerow", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("writerow", args[1:], 1, 1); err != nil {
				return Value{}, err
			}
			return r.csvWriteRow(args[0], args[1])
		})},
		{"writerows", methodFn("writerows", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("writerows", args[1:], 1, 1); err != nil {
				return Value{}, err
			}
			it, err := r.getIter(args[1])
			if err != nil {
				return Value{}, err
			}
			r.hold(it)
			for {
				row, more, err := r.next(it)
				if err != nil {
					return Value{}, err
				}
				if !more {
					return None, nil
				}
				if _, err := r.csvWriteRow(args[0], row); err != nil {
					return Value{}, err
				}
			}
		})},
	}
	csvWriterAttrs = []nativeAttr{field(ioCSVWriter, "dialect", cwDialect, false)}

	readerID := modFn("_csv", "reader", nil)
	readerKw := func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if err := unpackTuple("", args, 1, 2); err != nil {
			return Value{}, err
		}
		it, err := r.getIter(args[0])
		if err != nil {
			return Value{}, err
		}
		r.hold(it)
		dialect := Value{}
		if len(args) == 2 {
			dialect = args[1]
		}
		d, err := r.csvCallDialect(dialect, kwn, kwv)
		if err != nil {
			return Value{}, err
		}
		r.hold(d)
		return r.ioNew(r.csvClass("Reader"), ioCSVReader, it, d, rawInt(0))
	}
	builtins[readerID].fn = func(r *Runtime, args []Value) (Value, error) { return readerKw(r, args, nil, nil) }
	builtins[readerID].kw = readerKw
	writerID := modFn("_csv", "writer", nil)
	writerKw := func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if err := unpackTuple("", args, 1, 2); err != nil {
			return Value{}, err
		}
		write, err := r.getAttr(args[0], "write")
		if err != nil && !r.errIs(err, "AttributeError") {
			return Value{}, err
		}
		if err != nil || !r.isCallable(write) {
			return Value{}, raise("TypeError", "argument 1 must have a \"write\" method")
		}
		r.hold(write)
		dialect := Value{}
		if len(args) == 2 {
			dialect = args[1]
		}
		d, err := r.csvCallDialect(dialect, kwn, kwv)
		if err != nil {
			return Value{}, err
		}
		r.hold(d)
		return r.ioNew(r.csvClass("Writer"), ioCSVWriter, write, d)
	}
	builtins[writerID].fn = func(r *Runtime, args []Value) (Value, error) { return writerKw(r, args, nil, nil) }
	builtins[writerID].kw = writerKw
	regID := modFn("_csv", "register_dialect", nil)
	regKw := func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if err := unpackTuple("", args, 1, 2); err != nil {
			return Value{}, err
		}
		if r.unwrap(args[0]).Kind != value.KindString {
			return Value{}, raise("TypeError", "dialect name must be a string")
		}
		dialect := Value{}
		if len(args) == 2 {
			dialect = args[1]
		}
		d, err := r.csvCallDialect(dialect, kwn, kwv)
		if err != nil {
			return Value{}, err
		}
		return None, r.dictSet(mem.Ref(r.csvDialects.Payload), args[0], d)
	}
	builtins[regID].fn = func(r *Runtime, args []Value) (Value, error) { return regKw(r, args, nil, nil) }
	builtins[regID].kw = regKw
	modFn("_csv", "unregister_dialect", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("unregister_dialect", args, 1, 1); err != nil {
			return Value{}, err
		}
		ok, err := r.dictDelete(mem.Ref(r.csvDialects.Payload), args[0])
		if err != nil {
			return Value{}, err
		}
		if !ok {
			return Value{}, r.csvError("unknown dialect")
		}
		return None, nil
	})
	modFn("_csv", "get_dialect", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("get_dialect", args, 1, 1); err != nil {
			return Value{}, err
		}
		return r.csvGetDialect(args[0])
	})
	modFn("_csv", "list_dialects", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("list_dialects", args, 0, 0); err != nil {
			return Value{}, err
		}
		keys, _ := r.dictRecords(mem.Ref(r.csvDialects.Payload))
		return r.newList(keys)
	})
	modKw("_csv", "field_size_limit", []string{"new_limit"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		if err := arity("field_size_limit", args, 0, 1); err != nil {
			return Value{}, err
		}
		old := r.csvFieldLimit
		v, ok := kw["new_limit"]
		if len(args) == 1 {
			if ok {
				return Value{}, raise("TypeError", "argument for field_size_limit() given by name ('new_limit') and position (1)")
			}
			v, ok = args[0], true
		}
		if ok {
			if v.Kind != model.KInt && v.Kind != value.KindBigInt {
				return Value{}, raise("TypeError", "limit must be an integer")
			}
			n, ok := r.cLong(r.bigOf(v))
			if !ok {
				return Value{}, raise("OverflowError", "Python int too large to convert to C long")
			}
			r.csvFieldLimit = n
		}
		return Int(old), nil
	})
	spec("_csv").consts = func(r *Runtime) ([]moduleConst, error) {
		bases, err := r.newTuple([]Value{typeValue(typeIDs["Exception"])})
		if err != nil {
			return nil, err
		}
		errCls, err := r.goClassBases("_csv", "Error", bases, nil)
		if err != nil {
			return nil, err
		}
		r.hold(errCls)
		if r.hostClasses == nil {
			r.hostClasses = map[string]Value{}
		}
		r.forever(errCls)
		r.hostClasses["_csv.Error"] = errCls
		classes := []struct {
			name, pyName string
			members      []member
			attrs        []nativeAttr
			native       bool
		}{{"Dialect", "Dialect", csvDialectMembers, csvDialectAttrs, false}, {"Reader", "reader", csvReaderMembers, csvReaderAttrs, true},
			{"Writer", "writer", csvWriterMembers, csvWriterAttrs, true}}
		consts := []moduleConst{{"Error", errCls}}
		for _, c := range classes {
			cls, err := r.goClass("_csv", c.pyName, typeValue(tyObject), c.members)
			if err != nil {
				return nil, err
			}
			r.hold(cls)
			if err := r.addNativeAttrs(cls, c.attrs); err != nil {
				return nil, err
			}
			r.forever(cls)
			r.hostClasses["_csv."+c.name] = cls
			if c.native {
				// The reader and writer types have no tp_new.
				r.markNoNew(cls)
			}
			consts = append(consts, moduleConst{c.name, cls})
		}
		d, err := r.newDict()
		if err != nil {
			return nil, err
		}
		r.forever(d)
		r.csvDialects = d
		version, err := r.newStr("1.0")
		if err != nil {
			return nil, err
		}
		r.hold(version)
		consts = append(consts, moduleConst{"_dialects", d}, moduleConst{"__version__", version})
		for i, n := range []string{"QUOTE_MINIMAL", "QUOTE_ALL", "QUOTE_NONNUMERIC", "QUOTE_NONE", "QUOTE_STRINGS", "QUOTE_NOTNULL"} {
			consts = append(consts, moduleConst{n, Int(int64(i))})
		}
		return consts, nil
	}
}

func init() { lazyInits = append(lazyInits, lazyInit14) }
