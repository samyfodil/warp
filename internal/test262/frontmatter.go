// Package test262 is a conformance runner for the official ECMAScript test suite
// (github.com/tc39/test262). It runs real test files on this engine, providing the test harness
// (assert, Test262Error) as Go host builtins rather than the standard JS harness.
package test262

import (
	"regexp"
	"slices"
	"strings"
)

// Negative describes a test that is expected to fail: phase is where the failure must
// occur (parse | resolution | runtime) and Type is the error constructor name.
type Negative struct {
	Phase string
	Type  string
}

// Meta is the subset of a test's YAML frontmatter the runner acts on. test262 metadata
// lives in a single `/*--- ... ---*/` block; we parse only the fields that change how a
// test is run or classified.
type Meta struct {
	Found    bool      // a frontmatter block was present
	Flags    []string  // onlyStrict, noStrict, raw, module, async, generated, ...
	Includes []string  // harness files the test depends on (assert.js, sta.js, ...)
	Features []string  // language features (BigInt, class, ...) — used to skip
	Negative *Negative // non-nil when the test must fail
}

// Flag reports whether the test carries the named flag.
func (m Meta) Flag(name string) bool { return slices.Contains(m.Flags, name) }

// HasFeature reports whether the test lists the named feature.
func (m Meta) HasFeature(name string) bool { return slices.Contains(m.Features, name) }

var frontmatterRe = regexp.MustCompile(`(?s)/\*---(.*?)---\*/`)

var lineTerminators = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u2028", "\n", "\u2029", "\n")

// ParseMeta extracts the frontmatter Meta from a test's source. A missing block yields
// Meta{Found:false}; the parse is best-effort and never errors (a malformed block just
// yields empty fields), since the runner must keep going across thousands of files.
func ParseMeta(src string) Meta {
	loc := frontmatterRe.FindStringSubmatch(src)
	if loc == nil {
		return Meta{}
	}
	body := loc[1]
	m := Meta{Found: true}

	// Split on any JS line terminator, not just \n: a handful of tests are written with CR (or
	// U+2028/U+2029) as their ONLY terminator, and against a \n-split those files are a single line,
	// so every `includes:`/`flags:` key sits mid-line and is silently missed. That reads as an engine
	// bug — the test then dies on a missing harness helper — rather than as an unparsed frontmatter.
	lines := strings.Split(lineTerminators.Replace(body), "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "flags:"):
			m.Flags = parseList(trimmed[len("flags:"):], lines, &i)
		case strings.HasPrefix(trimmed, "includes:"):
			m.Includes = parseList(trimmed[len("includes:"):], lines, &i)
		case strings.HasPrefix(trimmed, "features:"):
			m.Features = parseList(trimmed[len("features:"):], lines, &i)
		case strings.HasPrefix(trimmed, "negative:"):
			m.Negative = parseNegative(lines, &i)
		}
	}
	return m
}

// parseList reads a YAML list that is either inline (`[a, b, c]`) on the rest of the key
// line, or a block of `  - item` lines that follow. i points at the key line and is
// advanced past any consumed block-list lines.
func parseList(rest string, lines []string, i *int) []string {
	rest = strings.TrimSpace(rest)
	if strings.HasPrefix(rest, "[") {
		return splitInline(rest)
	}
	// Block form: consume the following more-indented `- item` lines.
	var out []string
	for j := *i + 1; j < len(lines); j++ {
		t := strings.TrimSpace(lines[j])
		if strings.HasPrefix(t, "- ") {
			out = append(out, strings.TrimSpace(t[2:]))
			*i = j
			continue
		}
		if t == "" {
			continue // blank line inside a block list
		}
		break // a non-list line ends the block
	}
	return out
}

// splitInline parses `[a, b, c]` (or a bare `a, b`) into trimmed, unquoted items.
func splitInline(s string) []string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out []string
	for part := range strings.SplitSeq(s, ",") {
		item := strings.TrimSpace(part)
		item = strings.Trim(item, `"'`)
		if item != "" {
			out = append(out, item)
		}
	}
	return out
}

// parseNegative reads the indented `phase:`/`type:` map under a `negative:` key. i points
// at the `negative:` line and is advanced past the consumed map lines.
func parseNegative(lines []string, i *int) *Negative {
	neg := &Negative{}
	for j := *i + 1; j < len(lines); j++ {
		t := strings.TrimSpace(lines[j])
		switch {
		case strings.HasPrefix(t, "phase:"):
			neg.Phase = strings.TrimSpace(strings.Trim(strings.TrimSpace(t[len("phase:"):]), `"'`))
			*i = j
		case strings.HasPrefix(t, "type:"):
			neg.Type = strings.TrimSpace(strings.Trim(strings.TrimSpace(t[len("type:"):]), `"'`))
			*i = j
		case t == "":
			continue
		default:
			return neg // a non-indented/other key ends the map
		}
	}
	return neg
}
