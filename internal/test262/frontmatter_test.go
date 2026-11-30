package test262

import (
	"reflect"
	"testing"
)

func TestParseMetaInline(t *testing.T) {
	src := `// a comment
/*---
description: addition
esid: sec-addition-operator
flags: [onlyStrict]
includes: [assert.js, sta.js]
features: [Symbol, BigInt]
---*/
var x = 1;`
	m := ParseMeta(src)
	if !m.Found {
		t.Fatal("Found = false, want true")
	}
	if !m.Flag("onlyStrict") || m.Flag("module") {
		t.Errorf("Flags = %v", m.Flags)
	}
	if !reflect.DeepEqual(m.Includes, []string{"assert.js", "sta.js"}) {
		t.Errorf("Includes = %v", m.Includes)
	}
	if !m.HasFeature("Symbol") || !m.HasFeature("BigInt") {
		t.Errorf("Features = %v", m.Features)
	}
	if m.Negative != nil {
		t.Errorf("Negative = %v, want nil", m.Negative)
	}
}

func TestParseMetaNegativeBlockList(t *testing.T) {
	src := `/*---
negative:
  phase: parse
  type: SyntaxError
includes:
  - propertyHelper.js
  - compareArray.js
---*/
throw 1;`
	m := ParseMeta(src)
	if m.Negative == nil || m.Negative.Phase != "parse" || m.Negative.Type != "SyntaxError" {
		t.Fatalf("Negative = %+v, want {parse, SyntaxError}", m.Negative)
	}
	if !reflect.DeepEqual(m.Includes, []string{"propertyHelper.js", "compareArray.js"}) {
		t.Errorf("Includes (block form) = %v", m.Includes)
	}
}

func TestParseMetaNoFrontmatter(t *testing.T) {
	if m := ParseMeta("var x = 1; x + 2"); m.Found {
		t.Errorf("Found = true for a file with no frontmatter")
	}
}

// TestParseMetaCarriageReturnFrontmatter: 12 corpus files are written with CR (or U+2028/U+2029) as
// their only line terminator. Split on "\n" alone, such a block is ONE line, so every key sits
// mid-line and is missed — the file then runs with no includes and dies on a missing harness helper,
// which reads as an engine bug. Ablate by restoring strings.Split(body, "\n").
func TestParseMetaCarriageReturnFrontmatter(t *testing.T) {
	for _, tc := range []struct{ name, eol string }{
		{"CR", "\r"}, {"CRLF", "\r\n"}, {"LS", " "}, {"PS", " "},
	} {
		src := "/*---" + tc.eol + "description: x" + tc.eol +
			"includes: [nativeFunctionMatcher.js]" + tc.eol +
			"flags: [onlyStrict]" + tc.eol + "---*/" + tc.eol + "f();"
		m := ParseMeta(src)
		if !reflect.DeepEqual(m.Includes, []string{"nativeFunctionMatcher.js"}) {
			t.Errorf("%s: Includes = %v", tc.name, m.Includes)
		}
		if !m.Flag("onlyStrict") {
			t.Errorf("%s: onlyStrict flag lost", tc.name)
		}
	}
}
