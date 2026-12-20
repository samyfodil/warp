package runtime

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// A port of ICU's RuleBasedNumberFormat (icu4c i18n/rbnf.cpp, nfrs.cpp, nfrule.cpp, nfsubs.cpp)
// for integers, which is what a date pattern asks of it. A calendar's patterns can name an
// algorithmic numbering system for their numbers — he's hebrew dates write "hebr" numerals, zh's
// chinese days "hanidays" — and ICU formats those with the RBNF rule set the system's description
// names, from its own rbnf bundles (gen/icucal emits both into intl_icu_cal_data.go).
//
// A rule set is a list of rules "base[/radix][>…]: text;" ordered by base value. A number is
// formatted by the last rule whose base does not exceed it; the rule's text holds up to two
// substitutions: << the number divided by the rule's divisor (radix^exponent, the largest power of
// the radix not above the base), >> the remainder, =…= the number itself, each formatted by a named
// rule set ("<%%hebrew-thousands<"), the rule's own set ("<<"), or a decimal-format pattern
// ("=#,##0="). Text in brackets is shorthand for two rules: one without it, at the base, and one
// with it, a value above ("10: 十[>>]" is "10: 十" and "11: 十>>").

type rbnfRule struct {
	base     int64
	radix    int64
	exponent int
	text     string
	subs     []rbnfSub // at most two, in the order they were taken out of the text
	owner    *rbnfSet
	prev     *rbnfRule // the rule before it in its set: what ">>>" formats the remainder with
}

type rbnfSub struct {
	pos      int    // where in the rule's text the substitution's output goes
	op       byte   // '<' quotient, '>' remainder, '=' the number, '|' its absolute value ('>' in "-x")
	set      string // the rule set formatting the result; "" with no pattern is the rule's own
	pattern  string // else a decimal-format pattern
	prevRule bool   // ">>>"
}

type rbnfSet struct {
	rules    []*rbnfRule // the normal rules, base values ascending
	negative *rbnfRule   // "-x"
}

// rbnfRules is one RuleBasedNumberFormat: its rule sets by name, and the locale whose symbols its
// decimal-format substitutions write with.
type rbnfRules struct {
	sets   map[string]*rbnfSet
	locale string
}

const rbnfRecursionLimit = 64

var rbnfCache cldrCache[*rbnfRules]

// rbnfFormat is n written in the algorithmic numbering system nu, as ICU's NumberFormat for
// locale@numbers=nu writes it: by the rule set nu's description names, from the named locale's
// rule group ("zh/SpelloutRules/%spellout-numbering-days") or locale's own NumberingSystemRules
// ("%hebrew"). ok is false for a system that is not algorithmic.
func rbnfFormat(locale, nu string, n int64) (string, bool) {
	desc, ok := icuAlgorithmicNumbering()[nu]
	if !ok {
		return "", false
	}
	bundle, group, set, symLocale := icuRBNFName(locale), "NumberingSystemRules", desc, locale
	if j, k := strings.IndexByte(desc, '/'), strings.LastIndexByte(desc, '/'); j >= 0 && k > j {
		bundle, group, set = desc[:j], desc[j+1:k], desc[k+1:]
		symLocale = strings.ReplaceAll(bundle, "_", "-")
	}
	rb := rbnfCache.get(symLocale+"\x00"+bundle+"/"+group, func() *rbnfRules {
		for b := bundle; b != ""; b = icuRBNFParentOf(b) {
			if text, ok := icuRBNFRules()[b+"/"+group]; ok {
				return &rbnfRules{sets: rbnfParse(text), locale: symLocale}
			}
		}
		return &rbnfRules{sets: map[string]*rbnfSet{}}
	})
	return rb.format(rb.sets[set], n, 0), true
}

// icuRBNFName is the rbnf bundle ures_open opens for a BCP 47 locale, through %%ALIAS links.
func icuRBNFName(tag string) string {
	name := icuLocaleName(tag)
	for range 8 {
		a, ok := icuRBNFAlias()[name]
		if !ok {
			break
		}
		name = a
	}
	return name
}

// icuRBNFParentOf is the rbnf bundle a lookup continues in after name.
func icuRBNFParentOf(name string) string {
	if p, ok := icuRBNFParent()[name]; ok {
		return p
	}
	if i := strings.LastIndexByte(name, '_'); i >= 0 {
		return name[:i]
	}
	if name == "root" {
		return ""
	}
	return "root"
}

// ── formatting ──────────────────────────────────────────────────────────────────────────

// format is NFRuleSet::format: the rule for n, applied to n.
func (rb *rbnfRules) format(set *rbnfSet, n int64, depth int) string {
	if set == nil || depth >= rbnfRecursionLimit {
		return ""
	}
	r := set.find(n)
	if r == nil {
		return ""
	}
	return rb.apply(r, n, depth+1)
}

// apply is NFRule::doFormat: the rule's text with each substitution's output inserted at its
// place, the later one first.
func (rb *rbnfRules) apply(r *rbnfRule, n int64, depth int) string {
	out := r.text
	for i := len(r.subs) - 1; i >= 0; i-- {
		s := r.subs[i]
		out = out[:s.pos] + rb.substitute(r, s, n, depth) + out[s.pos:]
	}
	return out
}

func (rb *rbnfRules) substitute(r *rbnfRule, s rbnfSub, n int64, depth int) string {
	div := rbnfPow(r.radix, r.exponent)
	switch s.op {
	case '<':
		n /= div
	case '>':
		n %= div
	case '|':
		if n < 0 {
			n = -n
		}
	}
	switch {
	case s.prevRule:
		if r.prev == nil {
			return ""
		}
		return rb.apply(r.prev, n, depth)
	case s.pattern != "":
		return rbnfDecimal(s.pattern, n, nfLocaleView(rb.locale, "latn").symbols())
	case s.set != "":
		return rb.format(rb.sets[s.set], n, depth)
	}
	return rb.format(r.owner, n, depth)
}

// find is NFRuleSet::findNormalRule: the negative-number rule for a negative n (else n's absolute
// value is looked up), the rule whose base is n, else the last rule below n — or the one before
// that when the "rollback rule" applies.
func (s *rbnfSet) find(n int64) *rbnfRule {
	if n < 0 {
		if s.negative != nil {
			return s.negative
		}
		n = -n
	}
	lo, hi := 0, len(s.rules)
	for lo < hi {
		mid := (lo + hi) / 2
		switch b := s.rules[mid].base; {
		case b == n:
			return s.rules[mid]
		case b > n:
			hi = mid
		default:
			lo = mid + 1
		}
	}
	if hi == 0 {
		return nil
	}
	r := s.rules[hi-1]
	if r.rollsBack(n) {
		if hi == 1 {
			return nil
		}
		r = s.rules[hi-2]
	}
	return r
}

// rollsBack is NFRule::shouldRollBack: "100: << hundred[ >>]" is 100 and 101 internally, and 200
// must be formatted by the rule at 100, not as "two hundred zero" by the one at 101 — a rule with
// a remainder whose base is not a multiple of its divisor yields multiples of the divisor to the
// rule before it.
func (r *rbnfRule) rollsBack(n int64) bool {
	for _, s := range r.subs {
		if s.op == '>' {
			d := rbnfPow(r.radix, r.exponent)
			return n%d == 0 && r.base%d != 0
		}
	}
	return false
}

func rbnfPow(radix int64, exp int) int64 {
	p := int64(1)
	for range exp {
		p *= radix
	}
	return p
}

// rbnfDecimal is a DecimalFormat pattern ("#,##0", "0", "#,##0.00") writing the integer v with the
// symbols sym: its minimum integer digits, its primary and secondary grouping, its minimum
// fraction digits.
func rbnfDecimal(pattern string, v int64, sym nfCLDRSymbols) string {
	pat, _, _ := strings.Cut(pattern, ";")
	intPart, frac, _ := strings.Cut(pat, ".")
	digitsAfter := func(s string) int { return strings.Count(s, "#") + strings.Count(s, "0") }
	primary, secondary := 0, 0
	if i := strings.LastIndexByte(intPart, ','); i >= 0 {
		primary = digitsAfter(intPart[i+1:])
		if j := strings.LastIndexByte(intPart[:i], ','); j >= 0 {
			secondary = digitsAfter(intPart[j+1 : i])
		}
	}
	if secondary == 0 {
		secondary = primary
	}
	neg := v < 0
	if neg {
		v = -v
	}
	digits := strconv.FormatInt(v, 10)
	for len(digits) < strings.Count(intPart, "0") {
		digits = "0" + digits
	}
	var b strings.Builder
	if neg {
		b.WriteString(sym.minus)
	}
	if primary > 0 && len(digits) > primary {
		head := digits[:len(digits)-primary]
		var groups []string
		for len(head) > secondary {
			groups = append([]string{head[len(head)-secondary:]}, groups...)
			head = head[:len(head)-secondary]
		}
		groups = append([]string{head}, groups...)
		b.WriteString(strings.Join(groups, sym.group))
		b.WriteString(sym.group)
		b.WriteString(digits[len(digits)-primary:])
	} else {
		b.WriteString(digits)
	}
	if minFrac := strings.Count(frac, "0"); minFrac > 0 {
		b.WriteString(sym.decimal)
		b.WriteString(strings.Repeat("0", minFrac))
	}
	return b.String()
}

// ── rule syntax ─────────────────────────────────────────────────────────────────────────

// rbnfParse is RuleBasedNumberFormat::init over a rule description: the whitespace that begins a
// rule dropped, the lenient-parse rules set aside, the rule sets split at each ";%".
func rbnfParse(desc string) map[string]*rbnfSet {
	desc = rbnfStripWhitespace(desc)
	if lp := strings.Index(desc, "%%lenient-parse:"); lp >= 0 && (lp == 0 || desc[lp-1] == ';') {
		end := len(desc) - 1
		if e := strings.Index(desc[lp:], ";%"); e >= 0 {
			end = lp + e
		}
		desc = desc[:lp] + desc[end+1:]
	}
	sets := map[string]*rbnfSet{}
	for start := 0; start < len(desc); {
		piece := desc[start:]
		if p := strings.Index(piece, ";%"); p >= 0 {
			piece = piece[:p+1]
		}
		start += len(piece)
		name := "%default"
		if strings.HasPrefix(piece, "%") {
			colon := strings.IndexByte(piece, ':')
			if colon < 0 {
				continue
			}
			name = piece[:colon]
			piece = strings.TrimLeftFunc(piece[colon+1:], rbnfIsWhite)
		}
		set := &rbnfSet{}
		sets[name] = set
		set.parseRules(piece)
	}
	return sets
}

// rbnfStripWhitespace is RuleBasedNumberFormat::stripWhitespace: the white space at the start of
// each rule removed.
func rbnfStripWhitespace(s string) string {
	var b strings.Builder
	for len(s) > 0 {
		s = strings.TrimLeftFunc(s, rbnfIsWhite)
		p := strings.IndexByte(s, ';')
		if p < 0 {
			b.WriteString(s)
			break
		}
		b.WriteString(s[:p+1])
		s = s[p+1:]
	}
	return b.String()
}

func rbnfIsWhite(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0x85, 0x200E, 0x200F, 0x2028, 0x2029:
		return true
	}
	return false
}

// parseRules is NFRuleSet::parseRules: each ';'-terminated rule made into one or two rules, then
// the rules without a base value given the one after their predecessor's.
func (s *rbnfSet) parseRules(desc string) {
	for len(desc) > 0 {
		rule := desc
		if p := strings.IndexByte(desc, ';'); p >= 0 {
			rule, desc = desc[:p], desc[p+1:]
		} else {
			desc = ""
		}
		var prev *rbnfRule
		if len(s.rules) > 0 {
			prev = s.rules[len(s.rules)-1]
		}
		s.makeRules(rule, prev)
	}
	next := int64(0)
	for _, r := range s.rules {
		if r.base == 0 {
			r.setBase(next)
		} else {
			next = r.base
		}
		next++
	}
}

// makeRules is NFRule::makeRules: the descriptor read, and a bracketed span turned into the pair of
// rules it stands for when the base is a multiple of the divisor.
func (s *rbnfSet) makeRules(desc string, prev *rbnfRule) {
	r := &rbnfRule{radix: 10, owner: s, prev: prev}
	body, special := r.parseDescriptor(desc)
	b1 := strings.IndexByte(body, '[')
	b2 := -1
	if b1 >= 0 {
		b2 = strings.IndexByte(body, ']')
	}
	if b2 < 0 || b1 > b2 || special != 0 {
		r.extractSubstitutions(body, special == '-')
	} else {
		if r.base > 0 && r.base%rbnfPow(r.radix, r.exponent) == 0 {
			r2 := &rbnfRule{base: r.base, radix: r.radix, exponent: r.exponent, owner: s, prev: prev}
			r.base++
			r2.extractSubstitutions(body[:b1]+body[b2+1:], false)
			s.rules = append(s.rules, r2)
		}
		r.extractSubstitutions(body[:b1]+body[b1+1:b2]+body[b2+1:], false)
	}
	switch special {
	case 0:
		s.rules = append(s.rules, r)
	case '-':
		s.negative = r
	}
}

// parseDescriptor is NFRule::parseRuleDescriptor: the base value, radix and exponent of a normal
// rule ("1000: …", "10000/1000: …", "100>: …"), or which special rule it is: '-' for "-x", 'x'
// for the fraction, NaN and infinity rules, which an integer never reaches. It returns the rule's
// body, a leading apostrophe (which protects leading white space) removed.
func (r *rbnfRule) parseDescriptor(desc string) (body string, special byte) {
	body = desc
	if colon := strings.IndexByte(desc, ':'); colon >= 0 {
		d := desc[:colon]
		body = strings.TrimLeftFunc(desc[colon+1:], rbnfIsWhite)
		switch {
		case d != "" && d[0] >= '0' && d[0] <= '9' && d[len(d)-1] != 'x':
			r.parseBase(d)
		case strings.HasPrefix(d, "-x"):
			special = '-'
		case utf8.RuneCountInString(d) == 3:
			first, last := d[0], d[len(d)-1]
			if first == '0' && last == 'x' || first == 'x' && (last == 'x' || last == '0') || d == "NaN" || d == "Inf" {
				special = 'x'
			}
		}
	}
	return strings.TrimPrefix(body, "'"), special
}

func (r *rbnfRule) parseBase(d string) {
	i := 0
	read := func() int64 {
		v := int64(0)
		for ; i < len(d) && d[i] != '/' && d[i] != '>'; i++ {
			if c := d[i]; c >= '0' && c <= '9' {
				v = v*10 + int64(c-'0')
			}
		}
		return v
	}
	r.setBase(read())
	if i < len(d) && d[i] == '/' {
		i++
		if radix := read(); radix != 0 {
			r.radix = radix
			r.exponent = r.expectedExponent()
		}
	}
	for ; i < len(d) && d[i] == '>' && r.exponent > 0; i++ {
		r.exponent--
	}
}

// setBase is NFRule::setBaseValue: a new base resets the radix to 10 and the exponent to match.
func (r *rbnfRule) setBase(v int64) {
	r.base, r.radix, r.exponent = v, 10, 0
	if v >= 1 {
		r.exponent = r.expectedExponent()
	}
}

// expectedExponent is the largest power of the radix not above the base, computed as ICU does.
func (r *rbnfRule) expectedExponent() int {
	if r.radix == 0 || r.base < 1 {
		return 0
	}
	e := int(math.Log(float64(r.base)) / math.Log(float64(r.radix)))
	if rbnfPow(r.radix, e+1) <= r.base {
		e++
	}
	return e
}

var rbnfSubPrefixes = [...]string{"<<", "<%", "<#", "<0", ">>", ">%", ">#", ">0", "=%", "=#", "=0"}

// extractSubstitutions is NFRule::extractSubstitutions: up to two substitution tokens taken out of
// text, each recorded at the place it held.
func (r *rbnfRule) extractSubstitutions(text string, negative bool) {
	r.text = text
	for range 2 {
		start := -1
		for _, p := range rbnfSubPrefixes {
			if i := strings.Index(r.text, p); i >= 0 && (start < 0 || i < start) {
				start = i
			}
		}
		if start < 0 {
			return
		}
		var end int
		if strings.Index(r.text, ">>>") == start {
			end = start + 2
		} else {
			c := r.text[start]
			e := strings.IndexByte(r.text[start+1:], c)
			if e < 0 {
				return
			}
			end = start + 1 + e
			if c == '<' && end < len(r.text)-1 && r.text[end+1] == c {
				end++
			}
		}
		tok := r.text[start : end+1]
		sub := rbnfSub{pos: start, op: tok[0]}
		if sub.op == '>' && negative {
			sub.op = '|'
		}
		inner := tok[1 : len(tok)-1]
		switch {
		case inner == "":
		case inner[0] == '%':
			sub.set = inner
		case inner[0] == '#' || inner[0] == '0':
			sub.pattern = inner
		case inner[0] == '>':
			sub.prevRule = true
		}
		r.text = r.text[:start] + r.text[end+1:]
		r.subs = append(r.subs, sub)
	}
}
