package runtime

import (
	"slices"
	"strings"
)

// ICU's resource-bundle lookup (uresbund.cpp) over the tables gen/icucal emits
// (intl_icu_cal_data.go). V8 formats dates with ICU, whose SimpleDateFormat, DateFormatSymbols,
// DateTimePatternGenerator, DateIntervalInfo and TimeZoneNames read their patterns and names
// through this lookup, so Intl.DateTimeFormat reads them the same way: a resource is looked for in
// the bundle the locale opens and then along its parent chain, and a "/LOCALE/…" alias met on the
// way (root aliases a buddhist calendar's DateTimePatterns to the generic calendar's) is looked up
// again from the bundle the lookup was opened on.

type icuKind uint8

const (
	icuTable icuKind = iota
	icuArray
	icuString
	icuAlias
)

// icuRes is one resource: a table (keys sorted, items in key order), an array, a string, or an
// alias, whose str is its target path.
type icuRes struct {
	kind  icuKind
	str   string
	keys  []string
	items []*icuRes
}

// get is a table's item under key, nil when it has none (or is not a table).
func (r *icuRes) get(key string) *icuRes {
	if r == nil || r.kind != icuTable {
		return nil
	}
	if i, ok := slices.BinarySearch(r.keys, key); ok {
		return r.items[i]
	}
	return nil
}

// strs is an array of strings; an element that is itself an array (a pattern with its numbering
// override) gives its first string.
func (r *icuRes) strs() []string {
	if r == nil || r.kind != icuArray {
		return nil
	}
	out := make([]string, len(r.items))
	for i, it := range r.items {
		out[i] = it.first()
	}
	return out
}

// first is a string's value, or an array's first string.
func (r *icuRes) first() string {
	switch {
	case r == nil:
		return ""
	case r.kind == icuString:
		return r.str
	case r.kind == icuArray && len(r.items) > 0:
		return r.items[0].first()
	}
	return ""
}

// ── bundles ──────────────────────────────────────────────────────────────────────────────

// icuTree is one of ICU's bundle trees, holding the one table of each bundle gen/icucal emits:
// the locale tree's calendars, the zone tree's zone strings, the region tree's region names. The
// zone and region trees share the locale tree's links.
type icuTree struct {
	key   string
	text  func() map[string]string
	cache cldrCache[*icuRes]
}

var (
	icuLocales = &icuTree{key: "calendar", text: icuCalendarText}
	icuZones   = &icuTree{key: "zoneStrings", text: icuZoneText}
	icuRegions = &icuTree{key: "Countries", text: icuRegionText}
)

// bundle is a bundle's top-level table, holding just the tree's table (empty for a bundle without
// one, or one not shipped, which looks up the same as an empty one).
func (t *icuTree) bundle(name string) *icuRes {
	return t.cache.get(name, func() *icuRes {
		top := &icuRes{kind: icuTable}
		if text, ok := t.text()[name]; ok {
			if r, ok := icuParse(text); ok {
				top.keys, top.items = []string{t.key}, []*icuRes{r}
			}
		}
		return top
	})
}

// icuParentBundle is the bundle a lookup in name continues in: its %%Parent, else its name
// truncated at the last '_' (sr_Latn_ME → sr_Latn → sr), root after a bare language, "" after root.
func icuParentBundle(name string) string {
	if p, ok := icuBundleParent()[name]; ok {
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

// icuOpen is the bundle ures_open opens for a BCP 47 locale: its ICU name, through %%ALIAS links
// (zh_TW → zh_Hant_TW).
func icuOpen(tag string) string {
	name := icuLocaleName(tag)
	for range 8 {
		a, ok := icuBundleAlias()[name]
		if !ok {
			break
		}
		name = a
	}
	return name
}

// icuLocaleName is a BCP 47 locale's ICU locale name: zh-Hant-TW → zh_Hant_TW, und → root.
// Unicode extensions are not part of it.
func icuLocaleName(tag string) string {
	if i := strings.Index(tag, "-u-"); i >= 0 {
		tag = tag[:i]
	}
	if i := strings.Index(tag, "-x-"); i >= 0 {
		tag = tag[:i]
	}
	if tag == "und" || tag == "" {
		return "root"
	}
	parts := strings.Split(tag, "-")
	parts[0] = strings.ToLower(parts[0])
	for i := 1; i < len(parts); i++ {
		if p := parts[i]; len(p) == 4 && p[0] > '9' {
			parts[i] = strings.ToUpper(p[:1]) + strings.ToLower(p[1:])
		} else {
			parts[i] = strings.ToUpper(p)
		}
	}
	name := strings.Join(parts, "_")
	if strings.HasPrefix(name, "und_") {
		name = "root" + name[3:]
	}
	return name
}

// ── lookup ───────────────────────────────────────────────────────────────────────────────

// lookup is ures_getByKeyWithFallback on the bundle valid: path looked for in valid, then along
// its parent chain. An alias met on the way is resolved, with the rest of the path after it, from
// valid again — "/LOCALE/" means the locale the lookup was opened on. It also reports the bundle
// the resource was found in and its path there (an alias's target), where
// ures_getAllItemsWithFallback continues.
func (t *icuTree) lookup(valid string, path ...string) (*icuRes, string, []string) {
	return t.lookupFrom(valid, valid, path, 0)
}

func (t *icuTree) lookupFrom(valid, start string, path []string, depth int) (*icuRes, string, []string) {
	if depth > 16 { // ICU stops alias chains at URES_MAX_ALIAS_LEVEL; the data has no loops
		return nil, "", nil
	}
	for b := start; b != ""; b = icuParentBundle(b) {
		r := t.bundle(b)
		for i, k := range path {
			if r = r.get(k); r == nil {
				break
			}
			if r.kind == icuAlias {
				target, ok := strings.CutPrefix(r.str, "/LOCALE/")
				if !ok {
					return nil, "", nil
				}
				return t.lookupFrom(valid, valid, append(strings.Split(target, "/"), path[i+1:]...), depth+1)
			}
		}
		if r != nil {
			return r, b, path
		}
	}
	return nil, "", nil
}

// resolve is r with an alias followed from valid, as ures_getAllChildrenWithFallback does for a
// table's items.
func (t *icuTree) resolve(valid string, r *icuRes) *icuRes {
	if r == nil || r.kind != icuAlias {
		return r
	}
	target, ok := strings.CutPrefix(r.str, "/LOCALE/")
	if !ok {
		return nil
	}
	v, _, _ := t.lookup(valid, strings.Split(target, "/")...)
	return v
}

// allItems is the tables ures_getAllItemsWithFallback hands a sink, most specific first: the
// table at path, then the table at the same path (an alias's target, when one was followed) looked
// up again from the parent of the bundle each was found in, up to root. A sink keeps the first
// value it meets for a key.
func (t *icuTree) allItems(valid string, path ...string) []*icuRes {
	var levels []*icuRes
	r, b, p := t.lookup(valid, path...)
	for r != nil {
		levels = append(levels, r)
		parent := icuParentBundle(b)
		if parent == "" {
			break
		}
		r, b, p = t.lookupFrom(valid, parent, p, 0)
	}
	return levels
}

// icuCalendarType is the ICU calendar type (the resource key) of a Unicode calendar identifier.
func icuCalendarType(calendarID string) string {
	switch calendarID {
	case "", "gregory":
		return "gregorian"
	case "ethioaa":
		return "ethiopic-amete-alem"
	case "islamicc":
		return "islamic-civil"
	}
	return calendarID
}

// icuCalendarRes is CalendarData::getByKey: the calendar's resource at path, else gregorian's.
func icuCalendarRes(valid, calType string, path ...string) *icuRes {
	if calType != "gregorian" {
		if r, _, _ := icuLocales.lookup(valid, append([]string{"calendar", calType}, path...)...); r != nil {
			return r
		}
	}
	r, _, _ := icuLocales.lookup(valid, append([]string{"calendar", "gregorian"}, path...)...)
	return r
}

// ── text syntax ──────────────────────────────────────────────────────────────────────────

// icuParse reads a table's content in gen/icucal's normalized form of genrb's syntax: items
// key{…} or key:alias{"…"} (a key may hold ':', as a zone's "Europe:London" does); a string "…";
// an array of strings and nested arrays, each element followed by a comma; quotes and backslashes
// in a string escaped with a backslash.
func icuParse(s string) (*icuRes, bool) {
	p := icuParser{s: s, ok: true}
	t := p.table()
	return t, p.ok && p.i == len(s)
}

type icuParser struct {
	s  string
	i  int
	ok bool
}

func (p *icuParser) table() *icuRes {
	t := &icuRes{kind: icuTable}
	for p.ok && p.i < len(p.s) && p.s[p.i] != '}' {
		j := p.i
		for j < len(p.s) && p.s[j] != '{' {
			j++
		}
		key := p.s[p.i:j]
		p.i = j
		p.expect('{')
		var v *icuRes
		if k, ok := strings.CutSuffix(key, ":alias"); ok {
			key = k
			v = &icuRes{kind: icuAlias, str: p.str()}
			p.expect('}')
		} else {
			v = p.value()
		}
		t.keys = append(t.keys, key)
		t.items = append(t.items, v)
	}
	return t
}

// value reads what follows an opening brace, through the closing one.
func (p *icuParser) value() *icuRes {
	if !p.ok || p.i >= len(p.s) {
		p.ok = false
		return nil
	}
	switch p.s[p.i] {
	case '}':
		p.i++
		return &icuRes{kind: icuTable}
	case '"':
		s := p.str()
		if p.i < len(p.s) && p.s[p.i] == '}' {
			p.i++
			return &icuRes{kind: icuString, str: s}
		}
		a := &icuRes{kind: icuArray, items: []*icuRes{{kind: icuString, str: s}}}
		p.expect(',')
		return p.elements(a)
	case '{':
		return p.elements(&icuRes{kind: icuArray})
	}
	t := p.table()
	p.expect('}')
	return t
}

func (p *icuParser) elements(a *icuRes) *icuRes {
	for p.ok && p.i < len(p.s) && p.s[p.i] != '}' {
		if p.s[p.i] == '{' {
			p.i++
			a.items = append(a.items, p.value())
		} else {
			a.items = append(a.items, &icuRes{kind: icuString, str: p.str()})
		}
		p.expect(',')
	}
	p.expect('}')
	return a
}

func (p *icuParser) str() string {
	if !p.ok || p.i >= len(p.s) || p.s[p.i] != '"' {
		p.ok = false
		return ""
	}
	start := p.i + 1
	escaped := false
	j := start
	for ; j < len(p.s) && p.s[j] != '"'; j++ {
		if p.s[j] == '\\' {
			escaped = true
			j++
		}
	}
	if j >= len(p.s) {
		p.ok = false
		return ""
	}
	p.i = j + 1
	if !escaped {
		return p.s[start:j]
	}
	var b strings.Builder
	for k := start; k < j; k++ {
		if p.s[k] == '\\' {
			k++
		}
		b.WriteByte(p.s[k])
	}
	return b.String()
}

func (p *icuParser) expect(c byte) {
	if !p.ok || p.i >= len(p.s) || p.s[p.i] != c {
		p.ok = false
		return
	}
	p.i++
}
