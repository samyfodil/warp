package runtime

import (
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/py/parser"
	"github.com/samyfodil/warp/internal/py/pytok"
	"github.com/samyfodil/warp/internal/value"
)

// SyntaxError as CPython's Objects/exceptions.c makes it (docs/56 §7.57): SyntaxError(msg, (filename,
// lineno, offset, text[, end_lineno, end_offset])) keeps those fields and print_file_and_line in a
// private entry; str() is "msg (file, line N)", and the uncaught report shows the line and carets.

const pkSyntaxError = "\x00PySyntaxError"

var synFields = []string{"msg", "filename", "lineno", "offset", "text", "end_lineno", "end_offset", "print_file_and_line"}

func isSyntaxErrorType(id int) bool { return excFamilyOf(id)&famSyntax != 0 }

// synInit sets a SyntaxError's fields from its arguments.
func (r *Runtime) synInit(e Value, args []Value) error {
	fields := []Value{None, None, None, None, None, None, None, None}
	if len(args) >= 1 {
		fields[0] = args[0]
	}
	if len(args) == 2 {
		info, err := r.items(args[1])
		if err != nil {
			return err
		}
		if len(info) < 4 || len(info) > 6 {
			return raise("IndexError", "tuple index out of range")
		}
		copy(fields[1:], info)
	}
	return r.setSynFields(e, fields)
}

func (r *Runtime) setSynFields(e Value, fields []Value) error {
	t, err := r.newTuple(fields)
	if err != nil {
		return err
	}
	ref := mem.Ref(e.Payload)
	if cell, off, ok := r.privateEntry(ref, pkSyntaxError); ok {
		r.heap.WriteCellValue(cell, off+value.PropValueOff, t)
		return nil
	}
	k, err := r.internKey(pkSyntaxError)
	if err != nil {
		return err
	}
	return r.heap.AppendProp(uint32(ref), k, t, value.PropPrivate|value.PropWritable)
}

func (r *Runtime) synFieldsOf(e Value) []Value {
	if cell, off, ok := r.privateEntry(mem.Ref(e.Payload), pkSyntaxError); ok {
		return r.tupleItems(r.heap.EntryRaw(cell, off))
	}
	return nil
}

func (r *Runtime) synAttr(e Value, name string) (Value, bool) {
	i := indexOf(synFields, name)
	if i < 0 || !isSyntaxErrorType(r.excType(mem.Ref(e.Payload))) {
		return Value{}, false
	}
	if fs := r.synFieldsOf(e); fs != nil {
		return fs[i], true
	}
	return None, true
}

func (r *Runtime) setSynAttr(e Value, name string, v Value) (bool, error) {
	i := indexOf(synFields, name)
	if i < 0 || !isSyntaxErrorType(r.excType(mem.Ref(e.Payload))) {
		return false, nil
	}
	fs := r.synFieldsOf(e)
	if fs == nil {
		fs = []Value{None, None, None, None, None, None, None, None}
	}
	fs[i] = v
	return true, r.setSynFields(e, fs)
}

// synStr is SyntaxError_str: msg, then the file's base name and the line when they are known.
func (r *Runtime) synStr(e Value) (string, bool) {
	fs := r.synFieldsOf(e)
	if fs == nil {
		return "", false
	}
	msg := r.str(fs[0])
	file := ""
	if fs[1].Kind == value.KindString {
		file = r.m.ReadString(mem.Ref(fs[1].Payload))
		// my_basename: past the last SEP only.
		file = file[strings.LastIndexByte(file, r.sep())+1:]
	}
	line, haveLine := "", fs[2].Kind == model.KInt
	if haveLine {
		line = strconv.FormatInt(int64(fs[2].Payload), 10)
	}
	switch {
	case file != "" && haveLine:
		return msg + " (" + file + ", line " + line + ")", true
	case file != "":
		return msg + " (" + file + ")", true
	case haveLine:
		return msg + " (line " + line + ")", true
	}
	return msg, true
}

// synReport is print_exception_file_and_line for an uncaught SyntaxError: the file and line, the
// source text and carets under offset..end_offset (print_error_text); ok is false for an exception
// that is not one or whose fields parse_syntax_error refuses. msg is what the last line shows.
func (r *Runtime) synReport(e Value) (head string, msg Value, ok bool) {
	if !isSyntaxErrorType(r.excType(mem.Ref(e.Payload))) {
		return "", Value{}, false
	}
	fs := r.synFieldsOf(e)
	if fs == nil {
		return "", Value{}, false
	}
	asInt := func(v Value) (int, bool) {
		if v.Kind == model.KInt || v.Kind == model.KBool {
			return int(int64(v.Payload)), true
		}
		return 0, false
	}
	file := "<string>"
	if fs[1].Kind != model.KNone {
		file = r.str(fs[1])
	}
	lineno, ok := asInt(fs[2])
	if !ok {
		return "", Value{}, false
	}
	offset := -1
	if fs[3].Kind != model.KNone {
		if offset, ok = asInt(fs[3]); !ok {
			return "", Value{}, false
		}
	}
	endLineno, endOffset := lineno, -1
	if r.excType(mem.Ref(e.Payload)) == typeIDs["SyntaxError"] {
		if fs[5].Kind != model.KNone {
			if endLineno, ok = asInt(fs[5]); !ok {
				return "", Value{}, false
			}
		}
		if fs[6].Kind != model.KNone {
			if endOffset, ok = asInt(fs[6]); !ok {
				return "", Value{}, false
			}
		}
	}
	var sb strings.Builder
	sb.WriteString("  File \"" + file + "\", line " + strconv.Itoa(lineno) + "\n")
	if fs[4].Kind != model.KNone {
		text := r.str(fs[4])
		// An error spanning lines is highlighted to the end of its first; the carets stop at the
		// end of the text.
		if endLineno > lineno {
			endOffset = len(text)
		}
		endOffset = min(endOffset, len(text)+1)
		printErrorText(&sb, offset, endOffset, text)
	}
	return sb.String(), fs[0], true
}

// printErrorText is print_error_text: text after its leading whitespace, from the line offset is
// on, and a caret line under offset, end_offset - offset carets long (one at least), unless offset
// points left of the text. Offsets count characters and are applied to bytes, as CPython does.
func printErrorText(sb *strings.Builder, offset, endOffset int, text string) {
	carets := 1
	if endOffset > 0 && endOffset > offset {
		carets = endOffset - offset
	}
	offset--
	for text != "" && (text[0] == ' ' || text[0] == '\t' || text[0] == '\f') {
		text = text[1:]
		offset--
	}
	n := len(text)
	if n > 0 && text[n-1] == '\n' {
		n--
	}
	offset = min(offset, n)
	for {
		nl := strings.IndexByte(text, '\n')
		if nl < 0 || nl >= offset {
			break
		}
		nl++
		text, n, offset = text[nl:], n-nl, offset-nl
	}
	sb.WriteString("    " + text)
	if n >= len(text) || text[n] != '\n' {
		sb.WriteString("\n")
	}
	if offset < 0 {
		return
	}
	sb.WriteString("    " + strings.Repeat(" ", offset) + strings.Repeat("^", carets) + "\n")
}

// syntaxErr is the SyntaxError a failed compile of src (named filename) raises; text is the line,
// ending in a newline as the tokenizer sees it when the input is file input (eval false: CPython
// adds one only to that).
func (r *Runtime) syntaxErr(err error, filename, src string, eval bool) error {
	msg, line, col := err.Error(), 0, 0
	var where *parser.Span
	switch e := err.(type) {
	case *parser.SyntaxError:
		if d := e.Decode; d != nil {
			return r.decodeError(d)
		}
		if e.Cause != nil {
			return e.Cause
		}
		msg, line, col, where = e.Msg, int(e.Line), e.Col, e.Where
	case interface{ Position() (string, int) }:
		msg, line = e.Position()
	}
	m, merr := r.newStr(msg)
	if merr != nil {
		return merr
	}
	info := []Value{None, None, None, None}
	if info[0], merr = r.newStr(filename); merr != nil {
		return merr
	}
	if se, ok := err.(*parser.SyntaxError); ok && where != nil && col == 0 {
		return r.rangedErr(m, info, filename, src, line, *where, se.Compile, eval)
	}
	if se, ok := err.(*parser.SyntaxError); col > 0 || ok && se.Exact {
		info[2] = Int(int64(col))
	}
	if line > 0 {
		info[1] = Int(int64(line))
		lines := strings.SplitAfter(src, "\n")
		se, _ := err.(*parser.SyntaxError)
		// A file's error shows the file's line, as pegen's does for file input.
		if text, ok := r.programText(filename, line); ok && !eval {
			if info[3], merr = r.newStr(text); merr != nil {
				return merr
			}
		} else if se != nil && se.HasText {
			if info[3], merr = r.newStr(se.Text); merr != nil {
				return merr
			}
		} else if line <= len(lines) {
			text := pytok.DecodeReplace([]byte(lines[line-1]))
			if !eval && !strings.HasSuffix(text, "\n") {
				text += "\n"
			}
			if info[3], merr = r.newStr(text); merr != nil {
				return merr
			}
		}
	}
	typ := "SyntaxError"
	if se, ok := err.(*parser.SyntaxError); ok {
		if se.EndLine != 0 {
			info = append(info, Int(int64(se.EndLine)), Int(int64(se.EndCol)))
		}
		if se.Type != "" {
			typ = se.Type
		}
	}
	t, terr := r.newTuple(info)
	if terr != nil {
		return terr
	}
	e, xerr := r.newExc(typeIDs[typ], []Value{m, t})
	if xerr != nil {
		return xerr
	}
	return r.excError(e)
}

// rangedErr is a SyntaxError over range w, as PyErr_RangedSyntaxLocationObject and pegen's
// RAISE_ERROR_KNOWN_LOCATION make it: its text the line read from the file named, else for a parse
// error (not compile) the source's line, else None. From source, w holds byte offsets into src;
// from a tree built from node objects, its 1-based column offsets on line.
func (r *Runtime) rangedErr(msg Value, info []Value, filename, src string, line int, w parser.Span, compile, eval bool) error {
	endLine, col, endCol := line, int(w.Start), int(w.End)
	if src != "" && int(w.End) <= len(src) {
		lines := parser.NewLines(src)
		charCol := func(off int) (int, int) {
			l, c := lines.At(off)
			return l, utf8.RuneCountInString(src[off-c:off]) + 1
		}
		line, col = charCol(int(w.Start))
		endLine, endCol = charCol(int(w.End))
	}
	info[1], info[2] = Int(int64(line)), Int(int64(col))
	info = append(info, Int(int64(endLine)), Int(int64(endCol)))
	text, ok := r.programText(filename, line)
	if lines := strings.SplitAfter(src, "\n"); !ok && !compile && line <= len(lines) {
		text, ok = pytok.DecodeReplace([]byte(lines[line-1])), true
		if !eval && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
	}
	if ok {
		t, err := r.newStr(text)
		if err != nil {
			return err
		}
		info[3] = t
	}
	t, err := r.newTuple(info)
	if err != nil {
		return err
	}
	e, err := r.newExc(typeIDs["SyntaxError"], []Value{msg, t})
	if err != nil {
		return err
	}
	return r.excError(e)
}

// programText is PyErr_ProgramTextObject: line of the file named, read through the host.
func (r *Runtime) programText(filename string, line int) (string, bool) {
	if filename == "" || filename[0] == '<' || line < 1 {
		return "", false
	}
	f, err := r.hostOS().FS.Open(r.resolve(filename))
	if err != nil {
		return "", false
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		return "", false
	}
	lines := strings.SplitAfter(string(b), "\n")
	if line > len(lines) || lines[line-1] == "" {
		return "", false
	}
	return strings.ToValidUTF8(lines[line-1], "\uFFFD"), true
}
