package util

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internal/constants: the character codes node's lib compares with, and the platform's EOL.
func init() { builtin.RegisterInternal("internal/constants", loadConstants) }

var charCodes = []struct {
	name string
	code int
}{
	{"CHAR_UPPERCASE_A", 'A'}, {"CHAR_LOWERCASE_A", 'a'}, {"CHAR_UPPERCASE_Z", 'Z'}, {"CHAR_LOWERCASE_Z", 'z'},
	{"CHAR_UPPERCASE_C", 'C'}, {"CHAR_LOWERCASE_B", 'b'}, {"CHAR_LOWERCASE_E", 'e'}, {"CHAR_LOWERCASE_N", 'n'},
	{"CHAR_DOT", '.'}, {"CHAR_FORWARD_SLASH", '/'}, {"CHAR_BACKWARD_SLASH", '\\'}, {"CHAR_VERTICAL_LINE", '|'},
	{"CHAR_COLON", ':'}, {"CHAR_QUESTION_MARK", '?'}, {"CHAR_UNDERSCORE", '_'}, {"CHAR_LINE_FEED", '\n'},
	{"CHAR_CARRIAGE_RETURN", '\r'}, {"CHAR_TAB", '\t'}, {"CHAR_FORM_FEED", '\f'}, {"CHAR_EXCLAMATION_MARK", '!'},
	{"CHAR_HASH", '#'}, {"CHAR_SPACE", ' '}, {"CHAR_NO_BREAK_SPACE", 0xA0}, {"CHAR_ZERO_WIDTH_NOBREAK_SPACE", 0xFEFF},
	{"CHAR_LEFT_SQUARE_BRACKET", '['}, {"CHAR_RIGHT_SQUARE_BRACKET", ']'}, {"CHAR_LEFT_ANGLE_BRACKET", '<'},
	{"CHAR_RIGHT_ANGLE_BRACKET", '>'}, {"CHAR_LEFT_CURLY_BRACKET", '{'}, {"CHAR_RIGHT_CURLY_BRACKET", '}'},
	{"CHAR_HYPHEN_MINUS", '-'}, {"CHAR_PLUS", '+'}, {"CHAR_DOUBLE_QUOTE", '"'}, {"CHAR_SINGLE_QUOTE", '\''},
	{"CHAR_PERCENT", '%'}, {"CHAR_SEMICOLON", ';'}, {"CHAR_CIRCUMFLEX_ACCENT", '^'}, {"CHAR_GRAVE_ACCENT", '`'},
	{"CHAR_AT", '@'}, {"CHAR_AMPERSAND", '&'}, {"CHAR_EQUAL", '='}, {"CHAR_0", '0'}, {"CHAR_9", '9'},
}

func loadConstants(r *js.Runtime, module js.Value) error {
	args := make([]any, 0, 2*len(charCodes)+2)
	for _, c := range charCodes {
		args = append(args, c.name, r.Number(float64(c.code)))
	}
	eol := "\n"
	if goutil.Platform() == "win32" {
		eol = "\r\n"
	}
	eolValue, err := r.ToValue(eol)
	if err != nil {
		return err
	}
	args = append(args, "EOL", eolValue)
	exports, err := goutil.NewLib(r).Scope(args...)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}
