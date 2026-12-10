package runtime

import "testing"

// JSON.parse and JSON.rawJSON fail with V8's messages: the position in UTF-16 code units with its line
// and column, or the unexpected character quoted with the text around it. The want is node's output.
func TestJSONParseErrorMessages(t *testing.T) {
	const src = `(() => {
  const u = (...cs) => String.fromCharCode(...cs);
  const esc = (s) => s.replace(/[^\x20-\x7e]/g, (c) => '<' + c.charCodeAt(0).toString(16) + '>');
  const r = (f) => { try { return esc(String(f())); } catch (e) { return e.name + ': ' + esc(e.message); } };
  const e1 = u(0xe9), smile = u(0xd83d, 0xde00);
  const cases = ['{bad', '', ' ', '[1,]', '{"a":1,}', '{"a" 1}', '{"a":1 "b"}', '[1 2]', '1 2', 'tru', 'nul', 'x', '"abc', '"a\\qb"', '"a' + u(1) + 'b"',
    '"\\u12x4"', '"\\u12', '"\\ud800\\u12x4"', '"\\', '"\\' + e1 + '"', '"\\' + u(0x101) + '"', '-', '-a', '1e', '1e+', '1.', '1.e5', '01', '-01', '-0x', '0-1',
    '0x10', '[', '{', '{"a"', '{"a":', '{"a":1', '{"a":1,', '[1', '[1,', '"', 'undefined', 'NaN', 'Infinity', '[object Object]',
    '{"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa":bad}', 'abcdefghijklmnopqrstuvwxyz0123456789abcdefghijklmnopq', '[1,\n2,\n x]', u(0x2028), '[1]x',
    '{"a":[1,2,{"b":tru}]}', '"' + u(0xd800), "'a'", '[NaN]', '+1', '.5', '[1,,2]', '{,}', '{"a":1}}', '"\t"', '123abc', 'null x', 'nulls', 'trux', 'tr1e',
    'tr"', 'tr ue', '1\r\n2', '[1,\r\n\r\n 2 x]', '\n\n  [1,\r2,\n3 4]', '{"a":"' + e1.repeat(11) + '" x}', 'aaaaaaaaaa' + smile + 'bbbbbbbbbbbbbbbbbbb',
    'aaaaaaaaa' + smile + 'bbbbbbbbbbbbbbbbbbbbb', 'bbbbbbbbbbbbbbbbbbbbb' + smile + 'x', smile, '[' + smile + ']', '{"' + e1 + '":1 x}', '[1]       x',
    '"' + u(0xd83d) + '"x', '{"a":1}' + u(0xa0), '{"a":1,"b":2,"c":3,"d":4,"e"}', '[10,20,30,40,50,60,70,80,90,100,110,] '];
  const out = cases.map((c) => r(() => JSON.parse(c)));
  for (const c of ['', ' 1', '1 ', '{}', '[bad', '1x', 'tru', '"a"', 'null', '-', '"\\x"']) out.push('raw ' + r(() => JSON.stringify(JSON.rawJSON(c))));
  return out.join('\n');
})()`
	const want = `SyntaxError: Expected property name or '}' in JSON at position 1 (line 1 column 2)
SyntaxError: Unexpected end of JSON input
SyntaxError: Unexpected end of JSON input
SyntaxError: Unexpected token ']', "[1,]" is not valid JSON
SyntaxError: Expected double-quoted property name in JSON at position 7 (line 1 column 8)
SyntaxError: Expected ':' after property name in JSON at position 5 (line 1 column 6)
SyntaxError: Expected ',' or '}' after property value in JSON at position 7 (line 1 column 8)
SyntaxError: Expected ',' or ']' after array element in JSON at position 3 (line 1 column 4)
SyntaxError: Unexpected non-whitespace character after JSON at position 2 (line 1 column 3)
SyntaxError: Unexpected end of JSON input
SyntaxError: Unexpected end of JSON input
SyntaxError: Unexpected token 'x', "x" is not valid JSON
SyntaxError: Unterminated string in JSON at position 4 (line 1 column 5)
SyntaxError: Bad escaped character in JSON at position 3 (line 1 column 4)
SyntaxError: Bad control character in string literal in JSON at position 2 (line 1 column 3)
SyntaxError: Bad Unicode escape in JSON at position 5 (line 1 column 6)
SyntaxError: Bad Unicode escape in JSON at position 5 (line 1 column 6)
SyntaxError: Bad Unicode escape in JSON at position 11 (line 1 column 12)
SyntaxError: Unexpected end of JSON input
SyntaxError: Bad escaped character in JSON at position 2 (line 1 column 3)
SyntaxError: Unexpected token '<101>', ""\<101>"" is not valid JSON
SyntaxError: No number after minus sign in JSON at position 1 (line 1 column 2)
SyntaxError: No number after minus sign in JSON at position 1 (line 1 column 2)
SyntaxError: Exponent part is missing a number in JSON at position 2 (line 1 column 3)
SyntaxError: Exponent part is missing a number in JSON at position 3 (line 1 column 4)
SyntaxError: Unterminated fractional number in JSON at position 2 (line 1 column 3)
SyntaxError: Unterminated fractional number in JSON at position 2 (line 1 column 3)
SyntaxError: Unexpected number in JSON at position 1 (line 1 column 2)
SyntaxError: Unexpected number in JSON at position 2 (line 1 column 3)
SyntaxError: Unexpected non-whitespace character after JSON at position 2 (line 1 column 3)
SyntaxError: Unexpected non-whitespace character after JSON at position 1 (line 1 column 2)
SyntaxError: Unexpected non-whitespace character after JSON at position 1 (line 1 column 2)
SyntaxError: Unexpected end of JSON input
SyntaxError: Expected property name or '}' in JSON at position 1 (line 1 column 2)
SyntaxError: Expected ':' after property name in JSON at position 4 (line 1 column 5)
SyntaxError: Unexpected end of JSON input
SyntaxError: Expected ',' or '}' after property value in JSON at position 6 (line 1 column 7)
SyntaxError: Expected double-quoted property name in JSON at position 7 (line 1 column 8)
SyntaxError: Expected ',' or ']' after array element in JSON at position 2 (line 1 column 3)
SyntaxError: Unexpected end of JSON input
SyntaxError: Unterminated string in JSON at position 1 (line 1 column 2)
SyntaxError: "undefined" is not valid JSON
SyntaxError: "NaN" is not valid JSON
SyntaxError: "Infinity" is not valid JSON
SyntaxError: "[object Object]" is not valid JSON
SyntaxError: Unexpected token 'b', ..."aaaaaaaa":bad}" is not valid JSON
SyntaxError: Unexpected token 'a', "abcdefghij"... is not valid JSON
SyntaxError: Unexpected token 'x', "[1,<a>2,<a> x]" is not valid JSON
SyntaxError: Unexpected token '<2028>', "<2028>" is not valid JSON
SyntaxError: Unexpected non-whitespace character after JSON at position 3 (line 1 column 4)
SyntaxError: Unexpected token '}', ..."2,{"b":tru}]}" is not valid JSON
SyntaxError: Unterminated string in JSON at position 2 (line 1 column 3)
SyntaxError: Unexpected token ''', "'a'" is not valid JSON
SyntaxError: Unexpected token 'N', "[NaN]" is not valid JSON
SyntaxError: Unexpected token '+', "+1" is not valid JSON
SyntaxError: Unexpected token '.', ".5" is not valid JSON
SyntaxError: Unexpected token ',', "[1,,2]" is not valid JSON
SyntaxError: Expected property name or '}' in JSON at position 1 (line 1 column 2)
SyntaxError: Unexpected non-whitespace character after JSON at position 7 (line 1 column 8)
SyntaxError: Bad control character in string literal in JSON at position 1 (line 1 column 2)
SyntaxError: Unexpected non-whitespace character after JSON at position 3 (line 1 column 4)
SyntaxError: Unexpected non-whitespace character after JSON at position 5 (line 1 column 6)
SyntaxError: Unexpected non-whitespace character after JSON at position 4 (line 1 column 5)
SyntaxError: Unexpected token 'x', "trux" is not valid JSON
SyntaxError: Unexpected number in JSON at position 2 (line 1 column 3)
SyntaxError: Unexpected string in JSON at position 2 (line 1 column 3)
SyntaxError: Unexpected token ' ', "tr ue" is not valid JSON
SyntaxError: Unexpected non-whitespace character after JSON at position 3 (line 2 column 1)
SyntaxError: Expected ',' or ']' after array element in JSON at position 10 (line 3 column 4)
SyntaxError: Expected ',' or ']' after array element in JSON at position 13 (line 5 column 3)
SyntaxError: Expected ',' or '}' after property value in JSON at position 19 (line 1 column 20)
SyntaxError: Unexpected token 'a', "aaaaaaaaaa"... is not valid JSON
SyntaxError: Unexpected token 'a', "aaaaaaaaa<d83d>"... is not valid JSON
SyntaxError: Unexpected token 'b', "bbbbbbbbbb"... is not valid JSON
SyntaxError: Unexpected token '<d83d>', "<d83d><de00>" is not valid JSON
SyntaxError: Unexpected token '<d83d>', "[<d83d><de00>]" is not valid JSON
SyntaxError: Expected ',' or '}' after property value in JSON at position 7 (line 1 column 8)
SyntaxError: Unexpected non-whitespace character after JSON at position 10 (line 1 column 11)
SyntaxError: Unexpected non-whitespace character after JSON at position 3 (line 1 column 4)
SyntaxError: Unexpected non-whitespace character after JSON at position 7 (line 1 column 8)
SyntaxError: Expected ':' after property name in JSON at position 28 (line 1 column 29)
SyntaxError: Unexpected token ']', ..."0,100,110,] " is not valid JSON
raw SyntaxError: Invalid value for JSON.rawJSON
raw SyntaxError: Unexpected token ' ', " 1" is not valid JSON
raw SyntaxError: Invalid value for JSON.rawJSON
raw SyntaxError: Unexpected token '{', "{}" is not valid JSON
raw SyntaxError: Unexpected token '[', "[bad" is not valid JSON
raw SyntaxError: Invalid value for JSON.rawJSON
raw SyntaxError: Unexpected end of JSON input
raw "a"
raw null
raw SyntaxError: No number after minus sign in JSON at position 1 (line 1 column 2)
raw SyntaxError: Bad escaped character in JSON at position 2 (line 1 column 3)`
	bc, nat := runStringTiers(t, src)
	if bc != want {
		t.Errorf("bytecode:\n got %s\nwant %s", bc, want)
	}
	if nat != want {
		t.Errorf("native:\n got %s\nwant %s", nat, want)
	}
}
