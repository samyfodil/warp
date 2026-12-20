// Command gen/cldrfields generates the CLDR relative-time data Intl.RelativeTimeFormat reads
// (internal/js/runtime/intl_rtf_cldr_data.go). Like gen/cldr and gen/cldrdates it fetches the PINNED
// cldr-json release and emits committed Go source: golang.org/x/text has no relative-time package at
// all, so CLDR itself is the only source.
//
// WHAT is emitted, per locale and per style (long / short / narrow), for the eight units
// Intl.RelativeTimeFormat accepts (year, quarter, month, week, day, hour, minute, second):
//   - the relativeTime future/past patterns keyed by CLDR plural category ("za {0} sekundy"),
//     which is what numeric:"always" formats with;
//   - the relative-type-N literals ("yesterday", "w zeszłym mies."), which is what numeric:"auto"
//     substitutes for a small integer offset.
//
// And per locale, the date fields' display names (cldrFieldDisplayNames): Intl.DisplayNames'
// dateTimeField names, and the field names DateTimeFormat's pattern generator writes into an
// appendItems pattern.
//
// WHICH locales: every locale ICU has a bundle for (icudata), plus root ("und"). A base locale's
// tables are whole; a regional locale (en-GB, fr-CA) keeps only the units and names that differ from
// its CLDR parent's (en-GB's is en-001), which the runtime reads for the rest.
//
// A style whose cell is IDENTICAL to the next wider style's is dropped, and the runtime falls back
// narrow → short → long → next locale in the chain. That is the same answer with a third of the
// table: most locales spell at least some units the same way at every width.
//
// Regenerate with:
//
//	go run ./gen/cldrfields > internal/js/runtime/intl_rtf_cldr_data.go && gofmt -w internal/js/runtime/intl_rtf_cldr_data.go
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/samyfodil/warp/gen/internal/cldrjson"
	"github.com/samyfodil/warp/gen/internal/icudata"
	"github.com/samyfodil/warp/gen/internal/lazytab"
)

// cldrRef PINS the cldr-json release, same value and same reasoning as gen/cldr's.
const cldrRef = "48.2.1"

const repo = "https://raw.githubusercontent.com/unicode-org/cldr-json/" + cldrRef + "/cldr-json/"

// rtfUnits are the units Intl.RelativeTimeFormat's `unit` argument accepts; CLDR carries many more
// date fields (era, weekday, dayOfYear, …) that the service can never be asked for.
var rtfUnits = []string{"year", "quarter", "month", "week", "day", "hour", "minute", "second"}

// styleSuffix indexes the three style widths onto the CLDR field-key suffix. Index order matches the
// runtime's rtfStyleIndex: 0 long, 1 short, 2 narrow.
var styleSuffix = [3]string{"", "-short", "-narrow"}

type unitData struct {
	future, past map[string]string // plural count → pattern
	auto         map[int]string    // relative-type-N → literal
}

func (u *unitData) empty() bool { return len(u.future) == 0 && len(u.past) == 0 && len(u.auto) == 0 }

func (u *unitData) equal(v *unitData) bool {
	if u == nil || v == nil {
		return u == v
	}
	return sameStrMap(u.future, v.future) && sameStrMap(u.past, v.past) && sameIntMap(u.auto, v.auto)
}

// localeData is one locale's three style tables, each unit → cell.
type localeData [3]map[string]*unitData

func (ld localeData) empty() bool { return len(ld[0])+len(ld[1])+len(ld[2]) == 0 }

// nameFields are the CLDR date fields whose display names are emitted: the fields ICU's
// DateTimePatternGenerator names in its appendItems ("2024 (day: 4)"), which include every
// Intl.DisplayNames dateTimeField code's.
var nameFields = []string{"era", "year", "quarter", "month", "week", "weekOfMonth", "weekday", "dayOfYear",
	"weekdayOfMonth", "day", "dayperiod", "hour", "minute", "second", "zone"}

// fieldNames is one locale's display name per field, [long, short, narrow]; a narrower name equal to
// the next wider one is left empty.
type fieldNames map[string][3]string

func main() {
	locales := icudata.BaseLocales()
	fmt.Fprintf(os.Stderr, "locales: %d\n", len(locales))

	data, names := fetchAll(locales)

	// cldr-json's data is resolved: a regional locale's tables are what the runtime must answer for
	// it, and its nearest fetched parent's are what the runtime answers without an entry.
	regional := icudata.RegionalLocales()
	fmt.Fprintf(os.Stderr, "regional locales: %d\n", len(regional))
	full, fullNames := fetchAll(regional)
	all := locales
	for _, loc := range regional {
		pd, pn := parentTables(loc, full, data, fullNames, names)
		ld, fn := diffUnits(full[loc], pd), diffNames(fullNames[loc], pn)
		if ld.empty() && len(fn) == 0 {
			continue
		}
		data[loc], names[loc] = ld, fn
		all = append(all, loc)
	}
	sort.Strings(all)
	emit(all, data, names)
}

// parentTables is the tables of loc's nearest fetched ancestor, regional or base.
func parentTables(loc string, full, base map[string]localeData, fullNames, baseNames map[string]fieldNames) (localeData, fieldNames) {
	for p := cldrjson.Parent(loc); p != ""; p = cldrjson.Parent(p) {
		if d, ok := full[p]; ok {
			return d, fullNames[p]
		}
		if d, ok := base[p]; ok {
			return d, baseNames[p]
		}
	}
	return localeData{}, nil
}

func fetchAll(locales []string) (map[string]localeData, map[string]fieldNames) {
	data := map[string]localeData{}
	names := map[string]fieldNames{}
	var mu sync.Mutex
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for _, loc := range locales {
		wg.Add(1)
		go func(loc string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			ld, fn := fetchLocale(loc)
			mu.Lock()
			data[loc], names[loc] = ld, fn
			mu.Unlock()
		}(loc)
	}
	wg.Wait()
	return data, names
}

// diffUnits is the units of ld whose cells differ from parent's at some width, each with all its
// widths, so a lookup that finds the unit in ld never needs the parent's.
func diffUnits(ld, parent localeData) localeData {
	var out localeData
	for _, unit := range rtfUnits {
		same := true
		for si := range ld {
			if !ld[si][unit].equal(parent[si][unit]) {
				same = false
			}
		}
		if same {
			continue
		}
		for si := range ld {
			if u, ok := ld[si][unit]; ok {
				if out[si] == nil {
					out[si] = map[string]*unitData{}
				}
				out[si][unit] = u
			}
		}
	}
	return out
}

func diffNames(fn, parent fieldNames) fieldNames {
	out := fieldNames{}
	for f, n := range fn {
		if parent[f] != n {
			out[f] = n
		}
	}
	return out
}

func fetchLocale(loc string) (localeData, fieldNames) {
	doc := fetchJSON(repo + "cldr-dates-full/main/" + loc + "/dateFields.json")
	fields := dig(doc, "main", loc, "dates", "fields")
	fn := fieldNames{}
	for _, f := range nameFields {
		var n [3]string
		for si, suffix := range styleSuffix {
			n[si] = str(dig(fields, f+suffix, "displayName"))
		}
		for si := 2; si >= 1; si-- {
			if n[si] == n[si-1] {
				n[si] = ""
			}
		}
		if n != ([3]string{}) {
			fn[f] = n
		}
	}
	var ld localeData
	for si, suffix := range styleSuffix {
		ld[si] = map[string]*unitData{}
		for _, unit := range rtfUnits {
			f := dig(fields, unit+suffix)
			if f == nil {
				continue
			}
			u := &unitData{
				future: countMap(dig(f, "relativeTime-type-future")),
				past:   countMap(dig(f, "relativeTime-type-past")),
				auto:   autoMap(f),
			}
			if u.empty() {
				continue
			}
			ld[si][unit] = u
		}
	}
	// Drop a narrower style's cell when it says exactly what the wider one says; the runtime falls
	// back narrow → short → long, so the answer is unchanged.
	for si := 2; si >= 1; si-- {
		for _, unit := range rtfUnits {
			for wi := si - 1; wi >= 0; wi-- {
				if w, ok := ld[wi][unit]; ok {
					if w.equal(ld[si][unit]) {
						delete(ld[si], unit)
					}
					break
				}
			}
		}
	}
	return ld, fn
}

// countMap reads a relativeTime-type-{future,past} object into count → pattern.
func countMap(v any) map[string]string {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	out := map[string]string{}
	for k, val := range m {
		const pfx = "relativeTimePattern-count-"
		if !strings.HasPrefix(k, pfx) {
			continue
		}
		if s, ok := val.(string); ok {
			out[strings.TrimPrefix(k, pfx)] = s
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// autoMap reads the relative-type-N literals (numeric:"auto") into offset → literal.
func autoMap(v any) map[int]string {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	out := map[int]string{}
	for k, val := range m {
		const pfx = "relative-type-"
		if !strings.HasPrefix(k, pfx) {
			continue
		}
		n, err := strconv.Atoi(strings.TrimPrefix(k, pfx))
		if err != nil {
			continue
		}
		if s, ok := val.(string); ok {
			out[n] = s
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func emit(locales []string, data map[string]localeData, names map[string]fieldNames) {
	var b strings.Builder
	b.WriteString("// Code generated by gen/cldrfields; DO NOT EDIT.\n")
	b.WriteString("// CLDR relative-time data for Intl.RelativeTimeFormat (intl_relativetimeformat.go).\n")
	b.WriteString("package runtime\n\n")
	b.WriteString("// rtfCLDRLocales maps a CLDR locale to its three style tables (long, short, narrow); a unit\n")
	b.WriteString("// missing from a narrower table is spelled the same as in the next wider one.\n")
	b.WriteString("var rtfCLDRLocales = map[string]*rtfCLDRLocale{\n")
	for _, loc := range locales {
		ld, ok := data[loc]
		if !ok {
			continue
		}
		fmt.Fprintf(&b, "%q: {styles: [3]map[string]*rtfCLDRUnit{\n", loc)
		for si := 0; si < 3; si++ {
			if len(ld[si]) == 0 {
				b.WriteString("nil,\n")
				continue
			}
			b.WriteString("{\n")
			for _, unit := range sortedKeys(ld[si]) {
				u := ld[si][unit]
				fmt.Fprintf(&b, "%q: {", unit)
				if len(u.future) > 0 {
					b.WriteString("future: ")
					emitStrMap(&b, u.future)
					b.WriteString(", ")
				}
				if len(u.past) > 0 {
					b.WriteString("past: ")
					emitStrMap(&b, u.past)
					b.WriteString(", ")
				}
				if len(u.auto) > 0 {
					b.WriteString("auto: map[int]string{")
					keys := make([]int, 0, len(u.auto))
					for k := range u.auto {
						keys = append(keys, k)
					}
					sort.Ints(keys)
					for _, k := range keys {
						fmt.Fprintf(&b, "%d: %q, ", k, u.auto[k])
					}
					b.WriteString("}")
				}
				b.WriteString("},\n")
			}
			b.WriteString("},\n")
		}
		b.WriteString("}},\n")
	}
	b.WriteString("}\n\n")
	b.WriteString("// cldrFieldDisplayNames maps a CLDR locale to its date fields' display names, [long, short,\n")
	b.WriteString("// narrow]; an empty narrower name is spelled the same as the next wider one.\n")
	b.WriteString("var cldrFieldDisplayNames = map[string]*cldrFieldNames{\n")
	for _, loc := range locales {
		if len(names[loc]) == 0 {
			continue
		}
		fmt.Fprintf(&b, "%q: {", loc)
		for _, f := range sortedKeys(names[loc]) {
			fmt.Fprintf(&b, "%q: %#v, ", f, names[loc][f])
		}
		b.WriteString("},\n")
	}
	b.WriteString("}\n")
	src, err := lazytab.Rewrite([]byte(b.String()), "cldrFieldDisplayNames")
	if err != nil {
		panic(err)
	}
	os.Stdout.Write(src)
}

func emitStrMap(b *strings.Builder, m map[string]string) {
	b.WriteString("map[string]string{")
	for _, k := range sortedKeys(m) {
		fmt.Fprintf(b, "%q: %q, ", k, m[k])
	}
	b.WriteString("}")
}

// ── plumbing ─────────────────────────────────────────────────────────────────────────

func sameStrMap(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func sameIntMap(a, b map[int]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func sortedKeys[M ~map[string]V, V any](m M) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func dig(v any, path ...string) any {
	for _, p := range path {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[p]
	}
	return v
}

func fetchJSON(url string) any {
	var v any
	must(json.Unmarshal(fetch(url), &v))
	return v
}

var fetchClient = &http.Client{}

func fetch(url string) []byte {
	for attempt := 0; ; attempt++ {
		resp, err := fetchClient.Get(url)
		if err == nil && resp.StatusCode == 200 {
			data, rerr := io.ReadAll(resp.Body)
			resp.Body.Close()
			if rerr == nil {
				return data
			}
			err = rerr
		} else if err == nil {
			resp.Body.Close()
			err = fmt.Errorf("status %d", resp.StatusCode)
		}
		if attempt >= 3 {
			fatal("fetch %s: %v", url, err)
		}
	}
}

func must(err error) {
	if err != nil {
		fatal("%v", err)
	}
}

func fatal(format string, a ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", a...)
	os.Exit(1)
}

func str(v any) string { s, _ := v.(string); return s }
