package runtime

import (
	"slices"
	"strings"
	"time"
	"unicode/utf16"
)

// formatRange / formatRangeToParts: a port of ICU's DateIntervalFormat (icu4c i18n/dtitvfmt.cpp and
// dtitvinf.cpp) as V8 drives it. V8 builds the interval formatter from the skeleton of the main
// pattern, in the locale carrying the resolved hour cycle, formats the pair with it, and reads the
// two "span" ranges ICU marks around the fields that occur once per date: a part inside the first
// span is startRange, inside the second endRange, anything else shared. When ICU marks no span (the
// dates agree in every field the pattern shows), V8 formats the start date alone with the main
// pattern, every part shared.

// The interval pattern slots, by the greatest calendar field the two dates differ in.
const (
	dtfIvEra = iota
	dtfIvYear
	dtfIvMonth
	dtfIvDate
	dtfIvAmPm
	dtfIvHour
	dtfIvMinute
	dtfIvSecond
	dtfIvMilli
	dtfIvCount
)

// dtfIvLetters is each slot's pattern letter (fgCalendarFieldToPatternLetter), dtfIvLevels its
// SimpleDateFormat level (fgCalendarFieldToLevel).
var (
	dtfIvLetters = [dtfIvCount]byte{'G', 'y', 'M', 'd', 'a', 'h', 'm', 's', 'S'}
	dtfIvLevels  = [dtfIvCount]int{0, 10, 20, 30, 40, 50, 60, 70, 80}
)

// dtfCharLevel is SimpleDateFormat::getLevelFromChar: the calendar level a pattern letter writes, -1
// for a letter with none.
func dtfCharLevel(c byte) int {
	switch c {
	case 'G', 'O', 'V', 'X', 'Z', 'g', 'l', 'v', 'x', 'z':
		return 0
	case 'U', 'Y', 'r', 'u', 'y':
		return 10
	case 'D', 'L', 'M', 'Q', 'q', 'w':
		return 20
	case 'E', 'F', 'W', 'c', 'd', 'e':
		return 30
	case 'A', 'a':
		return 40
	case 'H', 'K', 'h', 'k':
		return 50
	case 'm':
		return 60
	case 's':
		return 70
	case 'S':
		return 80
	}
	return -1
}

func dtfIsLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// dtfFieldUnitIgnored is SimpleDateFormat::isFieldUnitIgnored: whether every field of pat is coarser
// than the slot's field, so two dates differing only there format alike.
func dtfFieldUnitIgnored(pat string, slot int) bool {
	level := dtfIvLevels[slot]
	inQuote := false
	var prev byte
	count := 0
	for i := 0; i < len(pat); i++ {
		c := pat[i]
		if c != prev && count > 0 {
			if level <= dtfCharLevel(prev) {
				return false
			}
			count = 0
		}
		switch {
		case c == '\'':
			if i+1 < len(pat) && pat[i+1] == '\'' {
				i++
			} else {
				inQuote = !inQuote
			}
		case !inQuote && dtfIsLetter(c):
			prev = c
			count++
		}
	}
	return count == 0 || level > dtfCharLevel(prev)
}

// ── DateIntervalInfo ─────────────────────────────────────────────────────────────────

// dtfIntervalInfo is a locale and calendar's DateIntervalInfo: the intervalFormats patterns per
// skeleton and slot, the skeletons in the order ICU's hash table yields them (which settles
// getBestSkeleton's ties), and the fallback pattern.
type dtfIntervalInfo struct {
	keys       []string
	patterns   map[string]*[dtfIvCount]string
	fallback   string
	laterFirst bool // the fallback writes the later date first
}

var dtfIntervalInfoCache cldrCache[*dtfIntervalInfo]

func dtfIntervalInfoFor(locale, calID string) *dtfIntervalInfo {
	typ := icuCalendarType(calID)
	return dtfIntervalInfoCache.get(locale+"\x00"+typ, func() *dtfIntervalInfo { return dtfBuildIntervalInfo(locale, typ) })
}

// dtfIvSlotOfLetter is DateIntervalSink's validateAndProcessPatternLetter: the slot an intervalFormats
// key fills, -1 for one ICU does not read.
func dtfIvSlotOfLetter(k string) int {
	switch k {
	case "G":
		return dtfIvEra
	case "y":
		return dtfIvYear
	case "M":
		return dtfIvMonth
	case "d":
		return dtfIvDate
	case "a", "B":
		return dtfIvAmPm
	case "h", "H":
		return dtfIvHour
	case "m":
		return dtfIvMinute
	}
	return -1
}

// dtfBuildIntervalInfo is DateIntervalInfo::initializeData for the ICU calendar type calType: the
// fallback pattern from the calendar's intervalFormats, then DateIntervalSink over the calendar's
// table at each level of the bundle chain, most specific first, taking each (skeleton, field)
// pattern it does not have yet; an intervalFormats that is an alias names the calendar type to
// read next (buddhist's → generic's). The skeletons enter ICU's hash in the order the sink first
// stores a pattern for them, which settles getBestSkeleton's ties.
func dtfBuildIntervalInfo(locale, calType string) *dtfIntervalInfo {
	valid := icuOpen(locale)
	info := &dtfIntervalInfo{patterns: map[string]*[dtfIvCount]string{}, fallback: "{0} – {1}"}
	if r, _, _ := icuLocales.lookup(valid, "calendar", calType, "intervalFormats", "fallback"); r != nil && r.kind == icuString {
		info.fallback = r.str
	}
	info.laterFirst = strings.Index(info.fallback, "{1}") < strings.Index(info.fallback, "{0}")
	var order []string
	loaded := map[string]bool{}
	for typ := calType; typ != "" && !loaded[typ]; {
		loaded[typ] = true
		next := ""
		for _, cal := range icuLocales.allItems(valid, "calendar", typ) {
			formats := cal.get("intervalFormats")
			if formats == nil {
				continue
			}
			if formats.kind == icuAlias {
				t := strings.TrimSuffix(strings.TrimPrefix(formats.str, "/LOCALE/calendar/"), "/intervalFormats")
				if t != formats.str && !strings.Contains(t, "/") {
					next = t
				}
				continue
			}
			for i, skeleton := range formats.keys {
				byLetter := formats.items[i]
				if byLetter.kind != icuTable {
					continue
				}
				for j, l := range byLetter.keys {
					s := dtfIvSlotOfLetter(l)
					if s < 0 || byLetter.items[j].kind != icuString {
						continue
					}
					ps := info.patterns[skeleton]
					if ps == nil {
						ps = new([dtfIvCount]string)
						info.patterns[skeleton] = ps
						order = append(order, skeleton)
					}
					if ps[s] == "" {
						ps[s] = byLetter.items[j].str
					}
				}
			}
		}
		typ = next
	}
	info.keys = dtfUhashOrder(order)
	return info
}

// dtfUhashOrder is the order ICU's UHashtable (common/uhash.cpp) iterates UnicodeString keys put in
// the given order: open addressing over a prime-sized table (127 slots at first, the next prime once
// more than half full), double hashing from (hash ^ 0x4000000) % size by hash % (size-1) + 1, and
// iteration by slot.
func dtfUhashOrder(keys []string) []string {
	primes := [...]int32{7, 13, 31, 61, 127, 251, 509, 1021, 2039, 4093, 8191, 16381, 32749}
	type slot struct {
		key  string
		hash int32
		used bool
	}
	prime := 4
	table := make([]slot, primes[prime])
	find := func(tab []slot, h int32) int32 {
		n := int32(len(tab))
		idx := (h ^ 0x4000000) % n
		jump := int32(0)
		for tab[idx].used {
			if jump == 0 {
				jump = h%(n-1) + 1
			}
			idx = (idx + jump) % n
		}
		return idx
	}
	count := 0
	for _, k := range keys {
		if count > int(float32(len(table))*0.5) && prime+1 < len(primes) {
			prime++
			grown := make([]slot, primes[prime])
			for i := len(table) - 1; i >= 0; i-- {
				if table[i].used {
					grown[find(grown, table[i].hash)] = table[i]
				}
			}
			table = grown
		}
		h := dtfUnicodeStringHash(k)
		table[find(table, h)] = slot{k, h, true}
		count++
	}
	out := make([]string, 0, len(keys))
	for _, s := range table {
		if s.used {
			out = append(out, s.key)
		}
	}
	return out
}

// dtfUnicodeStringHash is UnicodeString::hashCode as uhash stores it: ustr_hashUCharsN over the
// UTF-16 units (every unit for strings under 32 units), 0 taken as 1, the sign bit cleared.
func dtfUnicodeStringHash(s string) int32 {
	u := utf16.Encode([]rune(s))
	var h uint32
	inc := (len(u)-32)/32 + 1
	for i := 0; i < len(u); i += inc {
		h = h*37 + uint32(u[i])
	}
	hc := int32(h)
	if hc == 0 {
		hc = 1
	}
	return hc & 0x7FFFFFFF
}

// dtfSkeletonWidths is DateIntervalInfo::parseSkeleton: the count of each letter.
func dtfSkeletonWidths(s string) (w [58]int) {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 'A' && c <= 'z' {
			w[c-'A']++
		}
	}
	return w
}

// bestSkeleton is DateIntervalInfo::getBestSkeleton: the intervalFormats skeleton closest to sk, and
// how it differs: 0 not at all, 1 in field widths, 2 only by the z/v, K/h, k/H or day-period letters
// interval data never spells, -1 in its fields. ok is false when the locale has no skeletons.
func (in *dtfIntervalInfo) bestSkeleton(sk string) (best string, diff int, ok bool) {
	input, replaced := sk, false
	if strings.ContainsAny(sk, "zkKab") {
		input = strings.NewReplacer("z", "v", "k", "H", "K", "h", "a", "", "b", "").Replace(sk)
		replaced = true
	}
	iw := dtfSkeletonWidths(input)
	bestD := int(^uint(0) >> 1)
	for _, k := range in.keys {
		w := dtfSkeletonWidths(k)
		d, fd := 0, 1
		for i := range iw {
			a, b := iw[i], w[i]
			switch {
			case a == b:
			case a == 0 || b == 0:
				fd = -1
				d += 0x1000
			case i+'A' == 'M' && (a <= 2) != (b <= 2):
				d += 0x100
			default:
				d += max(a-b, b-a)
			}
		}
		if d < bestD {
			best, bestD, diff, ok = k, d, fd, true
		}
		if d == 0 {
			diff = 0
			break
		}
	}
	if replaced && diff != -1 {
		diff = 2
	}
	return best, diff, ok
}

func (in *dtfIntervalInfo) pattern(sk string, slot int) string {
	if ps := in.patterns[sk]; ps != nil {
		return ps[slot]
	}
	return ""
}

// ── DateIntervalFormat ───────────────────────────────────────────────────────────────

type dtfIvPattern struct {
	first, second string
	laterFirst    bool
}

// dtfInterval is one DateIntervalFormat.
type dtfInterval struct {
	info                     *dtfIntervalInfo
	skeleton                 string
	pattern                  string // fDateFormat's own pattern
	datePattern, timePattern string // "" = none
	dateTime                 string // the glue of the date to a time range, "" = none
	slots                    [dtfIvCount]dtfIvPattern
	best                     func(skeleton string) string
}

var dtfIntervalCache cldrCache[*dtfInterval]

// dtfIntervalFor is DateIntervalFormat::createInstance(skeleton, locale with -u-hc-<hc>); hc "" for
// a formatter without an hour, decimal the separator of fractional seconds.
func dtfIntervalFor(locale, calID, skeleton, hc, decimal string) *dtfInterval {
	return dtfIntervalCache.get(locale+"\x00"+calID+"\x00"+skeleton+"\x00"+hc+"\x00"+decimal, func() *dtfInterval {
		iv := &dtfInterval{
			info:     dtfIntervalInfoFor(locale, calID),
			skeleton: skeleton,
			best:     func(sk string) string { return dtfBestPattern(locale, calID, sk, hc, decimal) },
		}
		iv.pattern = iv.best(skeleton)
		for i := range iv.slots {
			iv.slots[i].laterFirst = iv.info.laterFirst
		}
		// The date-time glue is gregorian's default one (DateTimePatterns[kDateTime]) whatever the
		// calendar, as initializePattern reads it.
		glue := "{1} {0}"
		if dtp, _, _ := icuLocales.lookup(icuOpen(locale), "calendar", "gregorian", "DateTimePatterns"); dtp != nil && len(dtp.items) > 8 {
			glue = dtp.items[8].first()
		}
		iv.initialize(glue)
		return iv
	})
}

// initialize is initializePattern: the interval patterns of the date and the time halves, and the
// fallbacks for the fields the skeleton lacks.
func (iv *dtfInterval) initialize(glue string) {
	date, normDate, timeSk, normTime := dtfIvDateTimeSkeleton(iv.normalizeHour(iv.skeleton))
	if timeSk != "" && date != "" && len(glue) >= 3 {
		iv.dateTime = glue
	}
	found := iv.setSeparate(normDate, normTime)
	switch {
	case !found || date == "":
		if timeSk == "" || date != "" {
			return
		}
		p := iv.best("yMd" + timeSk)
		for _, s := range []int{dtfIvDate, dtfIvMonth, dtfIvYear} {
			iv.setPatternInfo(s, "", p, iv.info.laterFirst)
		}
		iv.setPatternInfo(dtfIvEra, "", iv.best("GyMd"+timeSk), iv.info.laterFirst)
	case timeSk == "":
	default:
		sk := iv.skeleton
		for _, s := range []int{dtfIvDate, dtfIvMonth, dtfIvYear, dtfIvEra} {
			if l := dtfIvLetters[s]; strings.IndexByte(date, l) < 0 {
				sk = string(l) + sk
				iv.setPatternInfo(s, "", iv.best(sk), iv.info.laterFirst)
			}
		}
		if iv.dateTime == "" {
			return
		}
		datePat := iv.best(date)
		for _, s := range []int{dtfIvAmPm, dtfIvHour, dtfIvMinute} {
			if p := iv.slots[s]; p.first != "" {
				iv.setIntervalPatternOrdered(s, dtpgFormat(iv.dateTime, p.first+p.second, datePat), p.laterFirst)
			}
		}
	}
}

func (iv *dtfInterval) setPatternInfo(slot int, first, second string, laterFirst bool) {
	iv.slots[slot] = dtfIvPattern{first, second, laterFirst}
}

// setIntervalPatternOrdered splits an interval pattern into the part the first date fills and the
// part the second does, at the first repeated field; a "latestFirst:" or "earliestFirst:" prefix
// overrides the order.
func (iv *dtfInterval) setIntervalPatternOrdered(slot int, pat string, laterFirst bool) {
	if p, ok := strings.CutPrefix(pat, "latestFirst:"); ok {
		pat, laterFirst = p, true
	} else if p, ok := strings.CutPrefix(pat, "earliestFirst:"); ok {
		pat, laterFirst = p, false
	}
	at := dtfIvSplitPoint(pat)
	iv.setPatternInfo(slot, pat[:at], pat[at:], laterFirst)
}

// setSeparate is setSeparateDateTimePtn: the interval patterns of the normalized date skeleton when
// there is no time, else of the time skeleton; false when the locale's interval data has no
// skeleton with the same fields.
func (iv *dtfInterval) setSeparate(date, timeSk string) bool {
	sk := date
	if timeSk != "" {
		sk = timeSk
	}
	best, diff, ok := iv.info.bestSkeleton(sk)
	if !ok {
		return false
	}
	if date != "" {
		iv.datePattern = iv.best(date)
	}
	if timeSk != "" {
		iv.timePattern = iv.best(timeSk)
	}
	if diff == -1 {
		return false
	}
	if timeSk == "" {
		var ext, extBest string
		iv.setIntervalPattern(dtfIvDate, sk, best, diff, &ext, &extBest)
		if iv.setIntervalPattern(dtfIvMonth, sk, best, diff, &ext, &extBest) {
			sk, best = ext, extBest
		}
		iv.setIntervalPattern(dtfIvYear, sk, best, diff, &ext, &extBest)
		iv.setIntervalPattern(dtfIvEra, sk, best, diff, &ext, &extBest)
		return true
	}
	iv.setIntervalPattern(dtfIvMinute, sk, best, diff, nil, nil)
	iv.setIntervalPattern(dtfIvHour, sk, best, diff, nil, nil)
	iv.setIntervalPattern(dtfIvAmPm, sk, best, diff, nil, nil)
	return true
}

// setIntervalPattern is the skeleton form of setIntervalPattern: the best skeleton's pattern for the
// slot, widened to the requested field widths. A date slot the best skeleton has no pattern for is
// looked up with the slot's letter prefixed to both skeletons ("yMMMM" from "yMMM"); it answers
// whether that extension found the pattern.
func (iv *dtfInterval) setIntervalPattern(slot int, sk, best string, diff int, ext, extBest *string) bool {
	pat := iv.info.pattern(best, slot)
	if pat == "" {
		if dtfFieldUnitIgnored(best, slot) {
			return false
		}
		if slot == dtfIvAmPm {
			if pat = iv.info.pattern(best, dtfIvHour); pat != "" {
				iv.setIntervalPatternOrdered(slot, dtfAdjustFieldWidth(sk, best, pat, diff), iv.info.laterFirst)
			}
			return false
		}
		if ext != nil {
			l := string(dtfIvLetters[slot])
			*ext, *extBest = l+sk, l+best
			pat = iv.info.pattern(*extBest, slot)
			if pat == "" && diff == 0 {
				if tmp, d, ok := iv.info.bestSkeleton(*extBest); ok && d != -1 {
					pat, best, diff = iv.info.pattern(tmp, slot), tmp, d
				}
			}
		}
	}
	if pat == "" {
		return false
	}
	if diff != 0 {
		pat = dtfAdjustFieldWidth(sk, best, pat, diff)
	}
	iv.setIntervalPatternOrdered(slot, pat, iv.info.laterFirst)
	return ext != nil && *ext != ""
}

// normalizeHour is normalizeHourMetacharacters: the skeleton's hour and day-period fields become the
// hour letter the locale writes for that hour letter, followed, for a 12-hour letter, by the day
// period it writes (or the skeleton's), one, three or five wide as the fields were.
func (iv *dtfInterval) normalizeHour(sk string) string {
	var hourMeta, dayPeriod byte
	hourStart, hourLen, dpStart, dpLen := 0, 0, 0, 0
scan:
	for i := 0; i < len(sk); i++ {
		switch c := sk[i]; {
		case strings.IndexByte("jJChHkK", c) >= 0:
			if hourMeta == 0 {
				hourMeta, hourStart = c, i
			}
			hourLen++
		case c == 'a' || c == 'b' || c == 'B':
			if dayPeriod == 0 {
				dayPeriod, dpStart = c, i
			}
			dpLen++
		default:
			if hourMeta != 0 && dayPeriod != 0 {
				break scan
			}
		}
	}
	if hourMeta == 0 {
		return sk
	}
	conv := iv.best(string(hourMeta))
	for {
		q := strings.IndexByte(conv, '\'')
		if q < 0 {
			break
		}
		r := strings.IndexByte(conv[q+1:], '\'')
		if r < 0 {
			conv = conv[:q] + conv[q+1:]
			continue
		}
		conv = conv[:q] + conv[q+1+r+1:]
	}
	hourChar := byte('H')
	switch {
	case strings.IndexByte(conv, 'h') >= 0:
		hourChar = 'h'
	case strings.IndexByte(conv, 'K') >= 0:
		hourChar = 'K'
	case strings.IndexByte(conv, 'k') >= 0:
		hourChar = 'k'
	}
	switch {
	case strings.IndexByte(conv, 'b') >= 0:
		dayPeriod = 'b'
	case strings.IndexByte(conv, 'B') >= 0:
		dayPeriod = 'B'
	case dayPeriod == 0:
		dayPeriod = 'a'
	}
	repl := string(hourChar)
	if hourChar != 'H' && hourChar != 'k' {
		n := 1
		switch {
		case dpLen >= 5 || hourLen >= 5:
			n = 5
		case dpLen >= 3 || hourLen >= 3:
			n = 3
		}
		repl += strings.Repeat(string(dayPeriod), n)
	}
	out := sk[:hourStart] + repl + sk[hourStart+hourLen:]
	if dpStart > hourStart {
		dpStart += len(repl) - hourLen
	}
	return out[:dpStart] + out[dpStart+dpLen:]
}

// dtfIvDateTimeSkeleton is getDateTimeSkeleton: the skeleton's date and time fields, each also in the
// normalized form interval data is keyed by (one y run, M or the name width, E or the long width,
// one d; one hour letter, m, z, v).
func dtfIvDateTimeSkeleton(sk string) (date, normDate, timeSk, normTime string) {
	var d, nd, t, nt strings.Builder
	var eCount, dCount, mCount, yCount, minCount, vCount, zCount int
	var hourChar byte
	for i := 0; i < len(sk); i++ {
		c := sk[i]
		switch c {
		case 'E':
			d.WriteByte(c)
			eCount++
		case 'd':
			d.WriteByte(c)
			dCount++
		case 'M':
			d.WriteByte(c)
			mCount++
		case 'y':
			d.WriteByte(c)
			yCount++
		case 'G', 'Y', 'u', 'Q', 'q', 'L', 'l', 'W', 'w', 'D', 'F', 'g', 'e', 'c', 'U', 'r':
			nd.WriteByte(c)
			d.WriteByte(c)
		case 'h', 'H', 'k', 'K':
			t.WriteByte(c)
			if hourChar == 0 {
				hourChar = c
			}
		case 'm':
			t.WriteByte(c)
			minCount++
		case 'z':
			zCount++
			t.WriteByte(c)
		case 'v':
			vCount++
			t.WriteByte(c)
		case 'a', 'V', 'Z', 'j', 's', 'S', 'A', 'b', 'B':
			t.WriteByte(c)
			nt.WriteByte(c)
		}
	}
	nd.WriteString(strings.Repeat("y", yCount))
	switch {
	case mCount >= 3:
		nd.WriteString(strings.Repeat("M", min(mCount, 5)))
	case mCount > 0:
		nd.WriteByte('M')
	}
	switch {
	case eCount > 3:
		nd.WriteString(strings.Repeat("E", min(eCount, 5)))
	case eCount > 0:
		nd.WriteByte('E')
	}
	if dCount > 0 {
		nd.WriteByte('d')
	}
	if hourChar != 0 {
		nt.WriteByte(hourChar)
	}
	if minCount > 0 {
		nt.WriteByte('m')
	}
	if zCount > 0 {
		nt.WriteByte('z')
	}
	if vCount > 0 {
		nt.WriteByte('v')
	}
	return d.String(), nd.String(), t.String(), nt.String()
}

// dtfIvSplitPoint is splitPatternInto2Part: where the first repeated field starts.
func dtfIvSplitPoint(pat string) int {
	var repeated [58]bool
	inQuote, found := false, false
	var prev byte
	count := 0
	i := 0
	for ; i < len(pat); i++ {
		c := pat[i]
		if c != prev && count > 0 {
			if repeated[prev-'A'] {
				found = true
				break
			}
			repeated[prev-'A'] = true
			count = 0
		}
		switch {
		case c == '\'':
			if i+1 < len(pat) && pat[i+1] == '\'' {
				i++
			} else {
				inQuote = !inQuote
			}
		case !inQuote && dtfIsLetter(c):
			prev = c
			count++
		}
	}
	if count > 0 && !found && !repeated[prev-'A'] {
		count = 0
	}
	return i - count
}

// dtfFindReplaceInPattern replaces old outside the pattern's quoted text.
func dtfFindReplaceInPattern(pat, old, repl string) string {
	var b strings.Builder
	for {
		q := strings.IndexByte(pat, '\'')
		if q < 0 {
			break
		}
		r := strings.IndexByte(pat[q+1:], '\'')
		end := len(pat) - 1
		if r >= 0 {
			end = q + 1 + r
		}
		b.WriteString(strings.ReplaceAll(pat[:q], old, repl))
		b.WriteString(pat[q : end+1])
		pat = pat[end+1:]
	}
	b.WriteString(strings.ReplaceAll(pat, old, repl))
	return b.String()
}

// dtfAdjustFieldWidth is adjustFieldWidth: the interval pattern found by best, with the letters the
// request spells differently (diff 2) put back and each field the best skeleton has at the pattern's
// width widened to the requested one. It never narrows.
func dtfAdjustFieldWidth(input, best, pat string, diff int) string {
	iw, bw := dtfSkeletonWidths(input), dtfSkeletonWidths(best)
	if diff == 2 {
		for _, r := range [...][3]string{{"z", "v", "z"}, {"K", "h", "K"}, {"k", "H", "k"}, {"b", "a", "b"}} {
			if strings.Contains(input, r[0]) {
				pat = dtfFindReplaceInPattern(pat, r[1], r[2])
			}
		}
	}
	for _, c := range []byte{'a', 'b'} {
		if strings.IndexByte(pat, c) >= 0 && bw[c-'A'] == 0 {
			bw[c-'A'] = 1
		}
	}
	out := []byte(pat)
	widen := func(at int, prev byte, count int) int {
		sc := prev
		if sc == 'L' {
			sc = 'M'
		}
		if f, in := bw[sc-'A'], iw[sc-'A']; f == count && in > f {
			ins := []byte(strings.Repeat(string(prev), in-f))
			out = slices.Insert(out, at, ins...)
			return len(ins)
		}
		return 0
	}
	inQuote := false
	var prev byte
	count := 0
	for i := 0; i < len(out); i++ {
		c := out[i]
		if c != prev && count > 0 {
			i += widen(i, prev, count)
			count = 0
			c = out[i]
		}
		switch {
		case c == '\'':
			if i+1 < len(out) && out[i+1] == '\'' {
				i++
			} else {
				inQuote = !inQuote
			}
		case !inQuote && dtfIsLetter(c):
			prev = c
			count++
		}
	}
	if count > 0 {
		widen(len(out), prev, count)
	}
	return string(out)
}

// ── formatting ───────────────────────────────────────────────────────────────────────

// dtfIvSeg is one formatted field (ch its pattern letter) or literal (ch 0) of a range.
type dtfIvSeg struct {
	part dtfPart
	ch   byte
}

type dtfIvRenderer func(out []dtfIvSeg, pat string, f dtfDateFields) []dtfIvSeg

func dtfIvLiteral(out []dtfIvSeg, s string) []dtfIvSeg {
	if s == "" {
		return out
	}
	return append(out, dtfIvSeg{dtfPart{"literal", s}, 0})
}

// dtfIvGreatestDiff is the greatest calendar field the dates differ in, -1 for none.
func dtfIvGreatestDiff(a, b dtfDateFields) int {
	switch {
	case a.eraIdx != b.eraIdx || a.eraCode != b.eraCode:
		return dtfIvEra
	case a.year != b.year:
		return dtfIvYear
	case a.month != b.month || a.monthCode != b.monthCode:
		return dtfIvMonth
	case a.day != b.day:
		return dtfIvDate
	case (a.hour < 12) != (b.hour < 12):
		return dtfIvAmPm
	case a.hour%12 != b.hour%12:
		return dtfIvHour
	case a.minute != b.minute:
		return dtfIvMinute
	case a.second != b.second:
		return dtfIvSecond
	case a.ms != b.ms:
		return dtfIvMilli
	}
	return -1
}

// format is formatImpl: the range's segments and which date the first span belongs to, -1 when the
// output is a single date.
func (iv *dtfInterval) format(a, b dtfDateFields, render dtfIvRenderer) ([]dtfIvSeg, int) {
	slot := dtfIvGreatestDiff(a, b)
	if slot < 0 {
		return render(nil, iv.pattern, a), -1
	}
	sameDay := slot >= dtfIvAmPm
	p := iv.slots[slot]
	switch {
	case p.first == "" && p.second == "":
		if dtfFieldUnitIgnored(iv.pattern, slot) {
			return render(nil, iv.pattern, a), -1
		}
		return iv.fallbackFormat(iv.pattern, a, b, sameDay, render)
	case p.first == "":
		return iv.fallbackFormat(p.second, a, b, sameDay, render)
	}
	first, second, firstIndex := a, b, 0
	if p.laterFirst {
		first, second, firstIndex = b, a, 1
	}
	out := render(nil, p.first, first)
	if p.second != "" {
		out = render(out, p.second, second)
	}
	return out, firstIndex
}

// fallbackFormat: a range within one day of a formatter showing both a date and a time is the date
// glued to the time range; any other is the whole pattern for each date, joined by the fallback.
func (iv *dtfInterval) fallbackFormat(pat string, a, b dtfDateFields, sameDay bool, render dtfIvRenderer) ([]dtfIvSeg, int) {
	if !(sameDay && iv.datePattern != "" && iv.timePattern != "" && iv.dateTime != "") {
		return iv.fallbackRange(nil, pat, a, b, render)
	}
	glue := iv.dateTime
	i0, i1 := strings.Index(glue, "{0}"), strings.Index(glue, "{1}")
	var out []dtfIvSeg
	firstIndex := 0
	if i0 < i1 {
		out = dtfIvLiteral(out, glue[:i0])
		out, firstIndex = iv.fallbackRange(out, iv.timePattern, a, b, render)
		out = dtfIvLiteral(out, glue[i0+3:i1])
		out = render(out, iv.datePattern, a)
		return dtfIvLiteral(out, glue[i1+3:]), firstIndex
	}
	out = dtfIvLiteral(out, glue[:i1])
	out = render(out, iv.datePattern, a)
	out = dtfIvLiteral(out, glue[i1+3:i0])
	out, firstIndex = iv.fallbackRange(out, iv.timePattern, a, b, render)
	return dtfIvLiteral(out, glue[i0+3:]), firstIndex
}

func (iv *dtfInterval) fallbackRange(out []dtfIvSeg, pat string, a, b dtfDateFields, render dtfIvRenderer) ([]dtfIvSeg, int) {
	fb := iv.info.fallback
	i0, i1 := strings.Index(fb, "{0}"), strings.Index(fb, "{1}")
	if i0 < i1 {
		out = dtfIvLiteral(out, fb[:i0])
		out = render(out, pat, a)
		out = dtfIvLiteral(out, fb[i0+3:i1])
		out = render(out, pat, b)
		return dtfIvLiteral(out, fb[i1+3:]), 0
	}
	out = dtfIvLiteral(out, fb[:i1])
	out = render(out, pat, b)
	out = dtfIvLiteral(out, fb[i1+3:i0])
	out = render(out, pat, a)
	return dtfIvLiteral(out, fb[i0+3:]), 1
}

// dtfPartitionRange is V8's formatRangeToParts over the ported DateIntervalFormat.
func (vm *VM) dtfPartitionRange(ref uint32, ta, tb float64, kind dtfFormatKind) ([]dtfPart, []string) {
	locale := vm.slotStr(ref, dtfLocale, "und")
	calID := vm.slotStr(ref, dtfCalendar, "gregory")
	data := dtfCalendarView(locale, calID)
	hc := ""
	_, hasHour := vm.getSlot(ref, dtfHour)
	if _, hasTS := vm.getSlot(ref, dtfTimeStyle); hasHour || hasTS {
		hc = vm.slotStr(ref, dtfHourCycle, "h23")
	}
	loc := time.UTC
	if !kind.isPlain() {
		if l, err := dtfLoadZone(vm.slotStr(ref, dtfTimeZone, "UTC")); err == nil {
			loc = l
		}
	}
	fa := dtfComputeFields(time.UnixMilli(int64(ta)).In(loc), calID)
	fb := dtfComputeFields(time.UnixMilli(int64(tb)).In(loc), calID)
	pat, _ := vm.dtfPattern(ref, kind)
	iv := dtfIntervalFor(locale, calID, dtpgStaticSkeleton(pat), hc, vm.dtfDecimal(ref, locale))
	// ICU's interval formatter applies each part's pattern to a SimpleDateFormat of its own, which
	// carries no style overrides — only what the part's pattern itself sets up.
	render := func(out []dtfIvSeg, pat string, f dtfDateFields) []dtfIvSeg {
		ovr := dtfOverrides(locale, calID, pat, "", "")
		for _, tk := range dtfTokenize(pat) {
			if tk.ch == 0 {
				out = dtfIvLiteral(out, tk.lit)
				continue
			}
			for _, p := range vm.dtfRenderPattern(strings.Repeat(string(tk.ch), tk.n), data, calID, f, ref, ovr) {
				out = append(out, dtfIvSeg{p, tk.ch})
			}
		}
		return out
	}
	segs, firstIndex := iv.format(fa, fb, render)
	if firstIndex >= 0 {
		if parts, sources, ok := dtfIvParts(segs, firstIndex); ok {
			return vm.dtfFinishParts(ref, parts), sources
		}
	}
	parts := vm.dtfPartition(ref, ta, kind)
	return parts, dtfSameSources(len(parts), "shared")
}

// dtfIvParts is V8's FormattedDateIntervalToJSArray over ICU's output: the text between fields
// merged into one literal part, and each part's source from the span it lies in. ICU puts the spans
// around the first and the last occurrence of the fields that occur twice (addOverlapSpans); ok is
// false when no field does.
func dtfIvParts(segs []dtfIvSeg, firstIndex int) (parts []dtfPart, sources []string, ok bool) {
	starts := make([]int, len(segs)+1)
	for i, s := range segs {
		starts[i+1] = starts[i] + len(s.part.val)
	}
	s1a, s1b, s2a, s2b := int(^uint(0)>>1), 0, int(^uint(0)>>1), 0
	for i, s := range segs {
		if s.ch == 0 {
			continue
		}
		for j := i + 1; j < len(segs); j++ {
			if segs[j].ch == s.ch {
				s1a, s1b = min(s1a, starts[i]), max(s1b, starts[i+1])
				s2a, s2b = min(s2a, starts[j]), max(s2b, starts[j+1])
				ok = true
				break
			}
		}
	}
	if !ok {
		return nil, nil, false
	}
	var span [2][2]int
	span[firstIndex] = [2]int{s1a, s1b}
	span[1-firstIndex] = [2]int{s2a, s2b}
	source := func(start, limit int) string {
		for k, name := range [2]string{"startRange", "endRange"} {
			if span[k][0] <= start && limit <= span[k][1] {
				return name
			}
		}
		return "shared"
	}
	var lit strings.Builder
	litStart := 0
	flush := func(end int) {
		if lit.Len() > 0 {
			parts = append(parts, dtfPart{"literal", lit.String()})
			sources = append(sources, source(litStart, end))
			lit.Reset()
		}
	}
	for i, s := range segs {
		if s.ch == 0 || s.part.typ == "literal" {
			if lit.Len() == 0 {
				litStart = starts[i]
			}
			lit.WriteString(s.part.val)
			continue
		}
		flush(starts[i])
		parts = append(parts, s.part)
		sources = append(sources, source(starts[i], starts[i+1]))
	}
	flush(starts[len(segs)])
	return parts, sources, true
}
