package runtime

import (
	"strings"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/py/parser"
	"github.com/samyfodil/warp/internal/unicodedb"
)

// The indicator line under a traceback's source line, as Python/traceback.c's tb_displayline
// draws it (PEP 657): carets under the failing instruction's columns, a binary operator or a
// subscript picked out with ^ among ~, none when the carets would span the whole line.

// tracebackIndent is _TRACEBACK_SOURCE_LINE_INDENT, the spaces a source line is shown after.
const tracebackIndent = 4

func isTBSpace(c rune) bool { return c == ' ' || c == '\t' || c == '\f' }

// byteToChar is _PyPegen_byte_offset_to_character_offset_raw: the characters in the first col
// bytes of s, col clamped to one past its end (that one byte counting as a character).
func byteToChar(s string, col int) int {
	if col > len(s) {
		return utf8.RuneCountInString(s) + min(col-len(s), 1)
	}
	return utf8.RuneCountInString(strings.ToValidUTF8(s[:col], "�"))
}

// displayWidth is _PyPegen_calculate_display_width: the columns the first n characters of line
// take on a terminal, a wide or fullwidth one two.
func displayWidth(line []rune, n int) int {
	n = min(n, len(line))
	w := 0
	for _, c := range line[:n] {
		if c < utf8.RuneSelf {
			w++
			continue
		}
		switch unicodedb.EastAsianWidth(c) {
		case "W", "F":
			w += 2
		default:
			w++
		}
	}
	return w
}

// caretAnchors is extract_anchors_from_line: within line's characters [start, end), the operator
// of a binary operation or the brackets of a subscript, as character offsets in line; ok false when
// the segment is neither.
func caretAnchors(line []rune, start, end int) (left, right int, primary, secondary string, ok bool) {
	end = min(end, len(line))
	if start < 0 || start >= end {
		return 0, 0, "", "", false
	}
	seg := string(line[start:end])
	m, err := parser.ParseTree(seg, parser.Options{})
	if err != nil || len(m.Body) != 1 {
		return 0, 0, "", "", false
	}
	es, isExpr := m.Body[0].(*parser.ExprStmt)
	if !isExpr {
		return 0, 0, "", "", false
	}
	white := func(i int) bool { return i < len(seg) && (seg[i] == ' ' || seg[i] == '\t' || seg[i] == '\f') }
	switch e := es.Value.(type) {
	case *parser.BinOp:
		ls, _ := parser.SpanOf(e.Left)
		rs, _ := parser.SpanOf(e.Right)
		left, right = -1, -1
		primary, secondary = "^", "^"
		for i := int(ls.End); i < int(rs.Start); i++ {
			if white(i) {
				continue
			}
			left, right = i, i+1
			// A two-character operator (//, **, <<).
			if i+1 < int(rs.Start) && !white(i+1) {
				right++
			}
			if i+1 < int(rs.Start) && seg[i] == ')' {
				continue
			}
			primary, secondary = "~", "^"
			break
		}
		if left < 0 {
			return 0, 0, "", "", false
		}
	case *parser.Subscript:
		vs, _ := parser.SpanOf(e.Value)
		is, _ := parser.SpanOf(e.Index)
		left, right = int(vs.End), int(is.End)+1
		for left < len(seg) && (white(left) || seg[left] != '[') {
			left++
		}
		for right < len(seg) && (white(right) || seg[right] != ']') {
			right++
		}
		if right < len(seg) {
			right++
		}
		primary, secondary = "~", "^"
	default:
		return 0, 0, "", "", false
	}
	return byteToChar(seg, left) + start, byteToChar(seg, right) + start, primary, secondary, true
}

// caretLine is the indicator line for a frame that shows source line full (no trailing newline)
// and failed at instruction pc of function fi, "" when there is none to draw.
func (r *Runtime) caretLine(fi, pc int, full string) string {
	if pc < 0 {
		return ""
	}
	startLine, endLine, startCol, endCol := r.position(fi, pc)
	if startLine < 0 || endLine < 0 || startCol < 0 || endCol < 0 {
		return ""
	}
	line := []rune(full)
	leading := 0
	for leading < len(line) && isTBSpace(line[leading]) {
		leading++
	}
	truncation := leading - tracebackIndent
	start, end := byteToChar(full, startCol), byteToChar(full, endCol)
	left, right := -1, -1
	primary, secondary := "^", "^"
	if startLine == endLine {
		if l, rt, p, s, ok := caretAnchors(line, start, end); ok {
			left, right, primary, secondary = l, rt, p, s
		}
	} else {
		// Past the first line of a multi-line one: up to the line's last non-whitespace character.
		i := len(line)
		for i--; i >= 0 && isTBSpace(line[i]); i-- {
		}
		end = i + 1
	}
	secondaries := left != -1 || right != -1
	if end-start == len(line)-truncation-tracebackIndent && !secondaries {
		return ""
	}
	dpStart, dpEnd := displayWidth(line, start), displayWidth(line, end)
	dpLeft, dpRight := -1, -1
	if secondaries {
		dpLeft, dpRight = displayWidth(line, left), displayWidth(line, right)
	}
	var sb strings.Builder
	for off := truncation + 1; off <= dpEnd; off++ {
		switch {
		case off <= dpStart:
			sb.WriteByte(' ')
		case secondaries && dpLeft < off && off <= dpRight:
			sb.WriteString(secondary)
		default:
			sb.WriteString(primary)
		}
	}
	return sb.String() + "\n"
}
