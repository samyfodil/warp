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
// WHICH locales: the same set gen/cldrdates uses — the BASE (region-free) locales CLDR rates at
// "modern" coverage, plus root ("und"). Region variants are served by their parent at run time;
// CLDR carries no per-region relative-time deltas for them to lose.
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

func main() {
	locales := modernBaseLocales()
	fmt.Fprintf(os.Stderr, "locales: %d\n", len(locales))

	data := map[string]localeData{}
	var mu sync.Mutex
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for _, loc := range locales {
		wg.Add(1)
		go func(loc string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			ld := fetchLocale(loc)
			mu.Lock()
			data[loc] = ld
			mu.Unlock()
		}(loc)
	}
	wg.Wait()
	emit(locales, data)
}

func fetchLocale(loc string) localeData {
	doc := fetchJSON(repo + "cldr-dates-full/main/" + loc + "/dateFields.json")
	fields := dig(doc, "main", loc, "dates", "fields")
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
	return ld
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

func emit(locales []string, data map[string]localeData) {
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
	b.WriteString("}\n")
	src, err := lazytab.Rewrite([]byte(b.String()))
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

// modernBaseLocales: region-free locales at modern coverage + "und" (same rule as gen/cldrdates).
func modernBaseLocales() []string {
	var doc struct {
		Levels map[string]string `json:"effectiveCoverageLevels"`
	}
	must(json.Unmarshal(fetch(repo+"cldr-core/coverageLevels.json"), &doc))
	set := map[string]bool{"und": true}
	for loc, lv := range doc.Levels {
		if lv != "modern" {
			continue
		}
		parts := strings.Split(loc, "-")
		ok := true
		for _, p := range parts[1:] {
			if len(p) != 4 { // only script subtags survive; regions (2-3) and variants (5+) drop
				ok = false
			}
		}
		if ok {
			set[loc] = true
		}
	}
	out := make([]string, 0, len(set))
	for l := range set {
		out = append(out, l)
	}
	sort.Strings(out)
	return out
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
