package runtime

import (
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ICU's time-zone names, as SimpleDateFormat writes a pattern's zone fields: TimeZoneFormat
// (i18n/tzfmt.cpp) with its TimeZoneNamesImpl (tznames_impl.cpp) and TZGNCore (tzgnames.cpp),
// over ZoneMeta (zonemeta.cpp). Names come from ICU's zone bundles (icuZones), region names from
// its region bundles (icuRegions), and the zone metadata from misc/timezoneTypes, zoneinfo64 and
// metaZones (gen/icucal).

// icuMzSpan is a zone's metazone over [from, to), in Unix seconds.
type icuMzSpan struct {
	mz       string
	from, to int64
}

// The name types ZNames keeps, in icuTZNameKeys' order.
const (
	icuTZLongGeneric = iota
	icuTZLongStandard
	icuTZLongDaylight
	icuTZShortGeneric
	icuTZShortStandard
	icuTZShortDaylight
	icuTZExemplar
)

var icuTZNameKeys = [...]string{"lg", "ls", "ld", "sg", "ss", "sd", "ec"}

// icuDSTCheckRange is TZGNCore's kDstCheckRange: how near daylight time must be for a zone on
// standard time to count as one that observes it.
const icuDSTCheckRange = 184 * 24 * time.Hour

// ── ZoneMeta ─────────────────────────────────────────────────────────────────────────────

// icuCanonicalZone is getCanonicalCLDRID: the CLDR canonical ID of a zone ICU knows
// ("Asia/Calcutta" for Asia/Kolkata), "" for one it does not, a custom offset zone among them.
func icuCanonicalZone(id string) string {
	if c, ok := icuZoneCanonical()[id]; ok {
		return c
	}
	if _, ok := icuZoneRegion()[id]; ok {
		return id
	}
	return ""
}

// icuMetazone is getMetazoneID: the metazone a canonical zone is in at t, "" for none.
func icuMetazone(zone string, t time.Time) string {
	sec := t.Unix()
	for _, s := range icuZoneMetazones()[zone] {
		if s.from <= sec && sec < s.to {
			return s.mz
		}
	}
	return ""
}

// icuReferenceZone is getZoneIdByMetazone: the metazone's zone for region, else the world's.
func icuReferenceZone(mz, region string) string {
	zones := icuMetazoneRefZones()[mz]
	if z, ok := zones[region]; ok && (len(region) == 2 || len(region) == 3) {
		return z
	}
	return zones["001"]
}

// icuZonesByRegion is createTimeZoneIDEnumeration(UCAL_ZONE_TYPE_CANONICAL, region) for every
// region: its canonical zones but Etc/Unknown, sorted; "001" holds the zones of no region
// (Etc/GMT+5). A region's location zones (UCAL_ZONE_TYPE_CANONICAL_LOCATION) are the same but for
// 001's.
var icuZonesByRegion = sync.OnceValue(func() map[string][]string {
	m := map[string][]string{}
	for zone, region := range icuZoneRegion() {
		if zone != "Etc/Unknown" {
			m[region] = append(m[region], zone)
		}
	}
	for _, zones := range m {
		slices.Sort(zones)
	}
	return m
})

// icuZoneCountry is getCanonicalCountry: a canonical zone's region, "" for a zone of none, and
// whether the zone stands for it — the region's only zone, or its primary one.
func icuZoneCountry(zone string) (string, bool) {
	region := icuZoneRegion()[zone]
	if region == "" || region == "001" {
		return "", false
	}
	return region, len(icuZonesByRegion()[region]) == 1 || icuPrimaryZones()[region] == zone
}

// ── offsets ──────────────────────────────────────────────────────────────────────────────

// icuZoneOffsets is the raw and daylight-saving offsets, in seconds, of t's zone at t, as ICU's
// zone data splits them. ICU builds that data from tzdata's rearguard form, in which daylight time
// is never negative, so a zone the main form gives a negative one (Europe/Dublin, on "daylight"
// time an hour back in winter) is turned round: standard time in winter, daylight time in summer.
func icuZoneOffsets(t time.Time) (raw, dst int) {
	_, off := t.Zone()
	if !t.IsDST() {
		start, end := t.ZoneBounds()
		for _, u := range [2]time.Time{start.Add(-time.Second), end} {
			if _, o := u.Zone(); !u.IsZero() && u.IsDST() && o < off {
				return o, off - o
			}
		}
		return off, 0
	}
	std, ok := icuNearestStandard(t)
	switch {
	case !ok:
		return off - 3600, 3600
	case std > off:
		return off, 0
	}
	return std, off - std
}

// icuNearestStandard is the offset of the period of t's zone on standard time nearest t, the
// earlier first.
func icuNearestStandard(t time.Time) (int, bool) {
	for u, i := t, 0; i < 8; i++ {
		start, _ := u.ZoneBounds()
		if start.IsZero() {
			break
		}
		if u = start.Add(-time.Second); !u.IsDST() {
			_, off := u.Zone()
			return off, true
		}
	}
	for u, i := t, 0; i < 8; i++ {
		_, end := u.ZoneBounds()
		if end.IsZero() {
			break
		}
		if u = end; !u.IsDST() {
			_, off := u.Zone()
			return off, true
		}
	}
	return 0, false
}

// icuTransitions is the transitions of t's zone around t that change its offsets: the last at or
// before t and the first after it, each the zero time when there is none.
func icuTransitions(t time.Time) (prev, next time.Time) {
	raw, dst := icuZoneOffsets(t)
	for u, i := t, 0; i < 16; i++ {
		start, _ := u.ZoneBounds()
		if start.IsZero() {
			break
		}
		if r, d := icuZoneOffsets(start.Add(-time.Second)); r != raw || d != dst {
			prev = start
			break
		}
		u = start.Add(-time.Second)
	}
	for u, i := t, 0; i < 16; i++ {
		_, end := u.ZoneBounds()
		if end.IsZero() {
			break
		}
		if r, d := icuZoneOffsets(end); r != raw || d != dst {
			next = end
			break
		}
		u = end
	}
	return prev, next
}

// icuDSTAround is TZGNCore's check that a zone on standard time at t observes daylight time: the
// transition at or before t is within icuDSTCheckRange and leaves daylight time, or the next one
// is and enters it.
func icuDSTAround(t time.Time) bool {
	prev, next := icuTransitions(t)
	if !prev.IsZero() && t.Sub(prev) < icuDSTCheckRange {
		if _, d := icuZoneOffsets(prev.Add(-time.Second)); d != 0 {
			return true
		}
	}
	if !next.IsZero() && next.Sub(t) < icuDSTCheckRange {
		if _, d := icuZoneOffsets(next); d != 0 {
			return true
		}
	}
	return false
}

// ── TimeZoneNames ────────────────────────────────────────────────────────────────────────

var icuZNamesCache cldrCache[[7]string]

// icuTimeZoneNames is the ZNames of a canonical zone in the zone bundle valid; a zone without an
// exemplar city gets the last segment of its ID (getDefaultExemplarLocationName).
func icuTimeZoneNames(valid, zone string) [7]string {
	return icuZNamesCache.get(valid+"\x00"+zone, func() [7]string {
		names, set := icuZNames(valid, strings.ReplaceAll(zone, "/", ":"))
		if !set[icuTZExemplar] && !strings.HasPrefix(zone, "Etc/") && !strings.HasPrefix(zone, "SystemV/") && strings.Index(zone, "Riyadh8") <= 0 {
			if i := strings.LastIndexByte(zone, '/'); i > 0 && i+1 < len(zone) {
				names[icuTZExemplar] = strings.ReplaceAll(zone[i+1:], "_", " ")
			}
		}
		return names
	})
}

// icuMetaZoneNames is the ZNames of a metazone in the zone bundle valid.
func icuMetaZoneNames(valid, mz string) [7]string {
	return icuZNamesCache.get(valid+"\x00meta:"+mz, func() [7]string {
		names, _ := icuZNames(valid, "meta:"+mz)
		return names
	})
}

// icuZNames is what ZNamesLoader gathers for a zoneStrings key: each name type's first value down
// the bundle chain, "∅∅∅" standing for none, and which types a bundle set.
func icuZNames(valid, key string) (names [7]string, set [7]bool) {
	for _, level := range icuZones.allItems(valid, "zoneStrings", key) {
		for i, k := range level.keys {
			t := slices.Index(icuTZNameKeys[:], k)
			if t < 0 || set[t] {
				continue
			}
			set[t] = true
			if v := level.items[i].first(); v != "∅∅∅" {
				names[t] = v
			}
		}
	}
	return names, set
}

// icuZoneDisplayName is TimeZoneNamesImpl::getDisplayName: the canonical zone's own name of the
// type, else its metazone's at t.
func icuZoneDisplayName(valid, zone string, typ int, t time.Time) string {
	if n := icuTimeZoneNames(valid, zone)[typ]; n != "" {
		return n
	}
	if mz := icuMetazone(zone, t); mz != "" {
		return icuMetaZoneNames(valid, mz)[typ]
	}
	return ""
}

// ── TimeZoneFormat ───────────────────────────────────────────────────────────────────────

// icuTZFormat is a locale's TimeZoneFormat with its TimeZoneGenericNames.
type icuTZFormat struct {
	valid                        string
	gmtPrefix, gmtSuffix         string
	offsetPats                   [2][3]string // [positive, negative][H, HM, HMS]
	digits                       string       // the numbering system offsets are written in
	region                       string       // the target region
	regionFormat, fallbackFormat string
}

var icuTZFormatCache cldrCache[*icuTZFormat]

// icuTimeZoneFormat is the TimeZoneFormat of a locale whose numbers are written in nu.
func icuTimeZoneFormat(locale, nu string) *icuTZFormat {
	return icuTZFormatCache.get(locale+"\x00"+nu, func() *icuTZFormat {
		valid := icuOpen(locale)
		str := func(key string) string {
			r, _, _ := icuZones.lookup(valid, "zoneStrings", key)
			return r.first()
		}
		f := &icuTZFormat{
			valid:          valid,
			offsetPats:     [2][3]string{{"+H", "+H:mm", "+H:mm:ss"}, {"-H", "-H:mm", "-H:mm:ss"}},
			regionFormat:   "{0}",
			fallbackFormat: "{1} ({0})",
		}
		gmt := str("gmtFormat")
		pre, suf, ok := strings.Cut(gmt, "{0}")
		if !ok {
			pre, suf = "GMT", ""
		}
		f.gmtPrefix, f.gmtSuffix = icuUnquote(pre), icuUnquote(suf)
		if pos, neg, ok := strings.Cut(str("hourFormat"), ";"); ok {
			ph, ok1 := icuTruncateOffset(pos)
			nh, ok2 := icuTruncateOffset(neg)
			phms, ok3 := icuExpandOffset(pos)
			nhms, ok4 := icuExpandOffset(neg)
			if ok1 && ok2 && ok3 && ok4 {
				f.offsetPats = [2][3]string{{ph, pos, phms}, {nh, neg, nhms}}
			}
		}
		if _, algorithmic := icuAlgorithmicNumbering()[nu]; !algorithmic {
			f.digits = nu
		}
		if p := str("regionFormat"); p != "" {
			f.regionFormat = p
		}
		if p := str("fallbackFormat"); p != "" {
			f.fallbackFormat = p
		}
		if l, ok := canonicalizeUnicodeLocale(locale); ok {
			f.region = l.region
			if f.region == "" {
				l.maximize()
				f.region = l.region
			}
		}
		return f
	})
}

// field is SimpleDateFormat's zone field c of width n for the zone ID at t, which is in that zone.
func (f *icuTZFormat) field(c byte, n int, id string, t time.Time) string {
	zone := icuCanonicalZone(id)
	_, off := t.Zone()
	switch {
	case c == 'z':
		long := n >= 4
		name := ""
		if zone != "" {
			std, dlt := icuTZShortStandard, icuTZShortDaylight
			if long {
				std, dlt = icuTZLongStandard, icuTZLongDaylight
			}
			if _, dst := icuZoneOffsets(t); dst != 0 {
				std = dlt
			}
			name = icuZoneDisplayName(f.valid, zone, std, t)
		}
		if name == "" {
			name = f.localizedGMT(off, !long)
		}
		return name
	case c == 'v' && (n == 1 || n == 4):
		name := ""
		if zone != "" {
			if name = f.genericNonLocation(zone, n == 4, t); name == "" {
				name = f.genericLocation(zone)
			}
		}
		if name == "" {
			name = f.localizedGMT(off, n == 1)
		}
		return name
	case c == 'V' && n == 3:
		if zone != "" {
			if city := icuTimeZoneNames(f.valid, zone)[icuTZExemplar]; city != "" {
				return city
			}
		}
		if city := icuTimeZoneNames(f.valid, "Etc/Unknown")[icuTZExemplar]; city != "" {
			return city
		}
		return "Unknown"
	case c == 'V' && n == 4:
		name := ""
		if zone != "" {
			name = f.genericLocation(zone)
		}
		if name == "" {
			name = f.localizedGMT(off, false)
		}
		return name
	case c == 'O' && (n == 1 || n == 4):
		return f.localizedGMT(off, n == 1)
	case c == 'Z' && n < 4:
		return icuISOOffset(off, true, false, false, false)
	case c == 'Z' && n == 5:
		return icuISOOffset(off, false, true, false, false)
	case c == 'Z':
		return f.localizedGMT(off, false)
	case (c == 'X' || c == 'x') && n <= 5:
		utc := c == 'X'
		switch n {
		case 1:
			return icuISOOffset(off, true, utc, true, true)
		case 2:
			return icuISOOffset(off, true, utc, false, true)
		case 3:
			return icuISOOffset(off, false, utc, false, true)
		case 4:
			return icuISOOffset(off, true, utc, false, false)
		}
		return icuISOOffset(off, false, utc, false, false)
	}
	return ""
}

// localizedGMT is formatOffsetLocalizedGMT: the offset (seconds) in the gmtFormat, by the
// hourFormat pattern for its sign and precision, its hours at least two digits long unless short.
func (f *icuTZFormat) localizedGMT(offset int, short bool) string {
	neg := 0
	if offset < 0 {
		offset, neg = -offset, 1
	}
	h, m, s := offset/3600, offset/60%60, offset%60
	k := 0
	switch {
	case s != 0:
		k = 2
	case m != 0 || !short:
		k = 1
	}
	hourDigits := 2
	if short {
		hourDigits = 1
	}
	var b strings.Builder
	b.WriteString(f.gmtPrefix)
	digits := func(n, min int) {
		d := strconv.Itoa(n)
		if len(d) < min {
			d = "0" + d
		}
		b.WriteString(localizeDigits(d, f.digits))
	}
	pat := f.offsetPats[neg][k]
	quoted := false
	for i := 0; i < len(pat); i++ {
		c := pat[i]
		switch {
		case c == '\'':
			if i+1 < len(pat) && pat[i+1] == '\'' {
				b.WriteByte('\'')
				i++
			} else {
				quoted = !quoted
			}
		case quoted || (c != 'H' && c != 'm' && c != 's'):
			b.WriteByte(c)
		default:
			for i+1 < len(pat) && pat[i+1] == c {
				i++
			}
			switch c {
			case 'H':
				digits(h, hourDigits)
			case 'm':
				digits(m, 2)
			default:
				digits(s, 2)
			}
		}
	}
	b.WriteString(f.gmtSuffix)
	return b.String()
}

// icuISOOffset is formatOffsetISO8601: ±HH[[:]mm[[:]ss]] — the minutes kept unless short and zero,
// the seconds unless zero or ignored — or "Z" for a zero offset when utc is asked for.
func icuISOOffset(offset int, basic, utc, short, ignoreSeconds bool) string {
	abs := max(offset, -offset)
	if utc && (abs == 0 || (ignoreSeconds && abs < 60)) {
		return "Z"
	}
	fields := [3]int{abs / 3600, abs / 60 % 60, abs % 60}
	last := 2
	if ignoreSeconds {
		last = 1
	}
	min := 1
	if short {
		min = 0
	}
	for last > min && fields[last] == 0 {
		last--
	}
	sign := "+"
	if offset < 0 && slices.ContainsFunc(fields[:last+1], func(v int) bool { return v != 0 }) {
		sign = "-"
	}
	var b strings.Builder
	b.WriteString(sign)
	for i := 0; i <= last; i++ {
		if !basic && i > 0 {
			b.WriteByte(':')
		}
		b.WriteByte(byte('0' + fields[i]/10))
		b.WriteByte(byte('0' + fields[i]%10))
	}
	return b.String()
}

// icuTruncateOffset is truncateOffsetPattern: an hour-minute offset pattern cut after its hours.
func icuTruncateOffset(hm string) (string, bool) {
	mm := strings.Index(hm, "mm")
	if mm < 0 {
		return "", false
	}
	if i := strings.LastIndex(hm[:mm], "HH"); i >= 0 {
		return hm[:i+2], true
	}
	if i := strings.LastIndexByte(hm[:mm], 'H'); i >= 0 {
		return hm[:i+1], true
	}
	return "", false
}

// icuExpandOffset is expandOffsetPattern: an hour-minute offset pattern with seconds after its
// minutes, set off as the minutes are from the hours.
func icuExpandOffset(hm string) (string, bool) {
	mm := strings.Index(hm, "mm")
	if mm < 0 {
		return "", false
	}
	sep := ""
	if h := strings.LastIndexByte(hm[:mm], 'H'); h >= 0 {
		sep = hm[h+1 : mm]
	}
	return hm[:mm+2] + sep + "ss" + hm[mm+2:], true
}

// icuUnquote is TimeZoneFormat::unquote: a pattern's quoting removed, a doubled quote standing
// for one.
func icuUnquote(s string) string {
	if !strings.Contains(s, "'") {
		return s
	}
	var b strings.Builder
	prevQuote := false
	for i := 0; i < len(s); i++ {
		if s[i] != '\'' {
			b.WriteByte(s[i])
			prevQuote = false
			continue
		}
		if prevQuote {
			b.WriteByte('\'')
		}
		prevQuote = !prevQuote
	}
	return b.String()
}

// ── TimeZoneGenericNames ─────────────────────────────────────────────────────────────────

// regionName is LocaleDisplayNames' regionDisplayName with substitution: the region's name in the
// locale, else its code.
func (f *icuTZFormat) regionName(region string) string {
	if r, _, _ := icuRegions.lookup(f.valid, "Countries", region); r != nil && r.kind == icuString {
		return r.str
	}
	return region
}

// genericLocation is getGenericLocationName: the regionFormat of the zone's region, for the zone
// that stands for it, else of its exemplar city; "" for a zone of no region.
func (f *icuTZFormat) genericLocation(zone string) string {
	region, primary := icuZoneCountry(zone)
	switch {
	case region == "":
		return ""
	case primary:
		return dtpgFormat(f.regionFormat, f.regionName(region))
	}
	return dtpgFormat(f.regionFormat, icuTimeZoneNames(f.valid, zone)[icuTZExemplar])
}

// genericNonLocation is formatGenericNonLocationName: the zone's own generic name; else, for a zone
// on standard time with no daylight time around, its standard name when that differs from its
// metazone's generic one; else that generic name, qualified by the zone's location when the
// metazone's reference zone for the target region keeps other offsets at the time.
func (f *icuTZFormat) genericNonLocation(zone string, long bool, t time.Time) string {
	gen, std := icuTZShortGeneric, icuTZShortStandard
	if long {
		gen, std = icuTZLongGeneric, icuTZLongStandard
	}
	if n := icuTimeZoneNames(f.valid, zone)[gen]; n != "" {
		return n
	}
	mz := icuMetazone(zone, t)
	if mz == "" {
		return ""
	}
	mzName := icuMetaZoneNames(f.valid, mz)[gen]
	raw, dst := icuZoneOffsets(t)
	if dst == 0 && !icuDSTAround(t) {
		if s := icuZoneDisplayName(f.valid, zone, std, t); s != "" && !strings.EqualFold(s, mzName) {
			return s
		}
	}
	if mzName == "" {
		return ""
	}
	golden := icuReferenceZone(mz, f.region)
	if golden == "" || golden == zone {
		return mzName
	}
	loc, err := loadLocation(golden)
	if err != nil {
		return mzName
	}
	wall := time.Unix(t.Unix()+int64(raw+dst), 0).UTC()
	g := time.Date(wall.Year(), wall.Month(), wall.Day(), wall.Hour(), wall.Minute(), wall.Second(), 0, loc)
	if raw1, dst1 := icuZoneOffsets(g); raw1 != raw || dst1 != dst {
		return f.partialLocation(zone, mz, mzName)
	}
	return mzName
}

// partialLocation is getPartialLocationName: the metazone's generic name qualified, by the
// fallbackFormat, with the zone's region when the zone is the metazone's reference zone there,
// else with its exemplar city (its ID, for a zone of no region and no city).
func (f *icuTZFormat) partialLocation(zone, mz, mzName string) string {
	location := icuTimeZoneNames(f.valid, zone)[icuTZExemplar]
	if region, _ := icuZoneCountry(zone); region != "" {
		if icuReferenceZone(mz, region) == zone {
			location = f.regionName(region)
		}
	} else if location == "" {
		location = zone
	}
	return dtpgFormat(f.fallbackFormat, location, mzName)
}

// localZoneName is the name V8's ICU time-zone cache gives Date.prototype.toString: TimeZone::
// getDisplayName(daylight, LONG) in the locale — the zone's long standard or daylight name as of
// now, else the localized GMT of its current raw offset, with the daylight saving added for a
// daylight name when the zone observes daylight time this year.
func (f *icuTZFormat) localZoneName(id string, daylight bool, now time.Time) string {
	typ := icuTZLongStandard
	if daylight {
		typ = icuTZLongDaylight
	}
	if zone := icuCanonicalZone(id); zone != "" {
		if n := icuZoneDisplayName(f.valid, zone, typ, now); n != "" {
			return n
		}
	}
	raw, _ := icuZoneOffsets(now)
	if daylight {
		raw += icuYearDST(now)
	}
	return f.localizedGMT(raw, false)
}

// icuYearDST is the daylight saving of the first daylight time in now's year in its zone, 0 for a
// year without.
func icuYearDST(now time.Time) int {
	y := now.Year()
	for u := time.Date(y, 1, 1, 0, 0, 0, 0, now.Location()); u.Year() == y; {
		if _, d := icuZoneOffsets(u); d != 0 {
			return d
		}
		_, end := u.ZoneBounds()
		if end.IsZero() {
			break
		}
		u = end
	}
	return 0
}
