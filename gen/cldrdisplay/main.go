// Command gen/cldrdisplay generates the CLDR display-name data Intl.DisplayNames answers the
// currency and calendar types with (internal/js/runtime/intl_display_cldr_data.go). x/text/language/display
// covers languages, regions and scripts and nothing else, so those two types had no data at all:
// of() fell through to the code, and with fallback "none" it answered undefined for EVERY input.
//
// WHAT is emitted:
//   - currency display names (cldr-numbers-full/<loc>/currencies.json, the "displayName" field);
//   - calendar display names (cldr-localenames-full/<loc>/localeDisplayNames.json, types.calendar),
//     rekeyed from CLDR's type names to the BCP-47 ones DisplayNames is asked for (gregorian →
//     gregory, ethiopic-amete-alem → ethioaa);
//   - dnCurrencyCodes, the currency universe: CLDR's root carries no currency names at all (und's
//     currencies.json does not even list AED), so the ENGLISH table is what "a currency this
//     implementation can name" means, and that is what Intl.supportedValuesOf("currency") reports.
//
// WHICH locales: the same modern-coverage base set the other CLDR generators use, plus root.
// Per-locale entries that repeat the fallback parent's are dropped; the runtime walks the same
// truncation chain, so the answer is unchanged.
//
// Regenerate with:
//
//	go run ./gen/cldrdisplay > internal/js/runtime/intl_display_cldr_data.go && gofmt -w internal/js/runtime/intl_display_cldr_data.go
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"

	"github.com/samyfodil/warp/gen/internal/lazytab"
)

// cldrRef PINS the cldr-json release, same value and same reasoning as gen/cldr's.
const cldrRef = "48.2.1"

const repo = "https://raw.githubusercontent.com/unicode-org/cldr-json/" + cldrRef + "/cldr-json/"

// calendarBCP47 renames CLDR's calendar type keys to the BCP-47 -u-ca- values DisplayNames.of takes.
// The unlisted keys already agree (buddhist, chinese, hebrew, …).
var calendarBCP47 = map[string]string{
	"gregorian":           "gregory",
	"ethiopic-amete-alem": "ethioaa",
	"islamicc":            "islamic-civil",
}

type localeData struct {
	currencies map[string]string
	calendars  map[string]string
}

func main() {
	locales := modernBaseLocales()
	fmt.Fprintf(os.Stderr, "locales: %d\n", len(locales))

	data := map[string]*localeData{}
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

	universe := map[string]bool{}
	if en := data["en"]; en != nil {
		for code := range en.currencies {
			universe[code] = true
		}
	}
	if len(universe) == 0 {
		fatal("no english currency names: the universe would be empty")
	}
	for _, ld := range data { // a code English cannot name is not a currency we claim to support
		for code := range ld.currencies {
			if !universe[code] {
				delete(ld.currencies, code)
			}
		}
	}
	dedup(locales, data)
	emit(locales, data, universe)
}

func fetchLocale(loc string) *localeData {
	ld := &localeData{currencies: map[string]string{}, calendars: map[string]string{}}
	cj := fetchJSON(repo + "cldr-numbers-full/main/" + loc + "/currencies.json")
	if m, ok := dig(cj, "main", loc, "numbers", "currencies").(map[string]any); ok {
		for code, v := range m {
			if n := str(dig(v, "displayName")); n != "" {
				ld.currencies[code] = n
			}
		}
	}
	lj := fetchJSON(repo + "cldr-localenames-full/main/" + loc + "/localeDisplayNames.json")
	if m, ok := dig(lj, "main", loc, "localeDisplayNames", "types", "calendar").(map[string]any); ok {
		for typ, v := range m {
			if strings.Contains(typ, "-alt-") {
				continue
			}
			n := str(v)
			if n == "" {
				continue
			}
			if b, ok := calendarBCP47[typ]; ok {
				typ = b
			}
			ld.calendars[typ] = n
		}
	}
	return ld
}

// dedup drops an entry a locale's FALLBACK PARENT already spells the same way, deepest locale first
// against the parent's ORIGINAL table so dropping a parent's entry never changes what a child reads.
func dedup(locales []string, data map[string]*localeData) {
	snap := map[string]localeData{}
	for loc, ld := range data {
		cur := map[string]string{}
		cal := map[string]string{}
		for k, v := range ld.currencies {
			cur[k] = v
		}
		for k, v := range ld.calendars {
			cal[k] = v
		}
		snap[loc] = localeData{cur, cal}
	}
	deep := append([]string(nil), locales...)
	sort.Slice(deep, func(i, j int) bool { return strings.Count(deep[i], "-") > strings.Count(deep[j], "-") })
	for _, loc := range deep {
		if loc == "und" {
			continue
		}
		parent := "und"
		if i := strings.LastIndexByte(loc, '-'); i > 0 {
			parent = loc[:i]
		}
		ld, p := data[loc], snap[parent]
		if ld == nil {
			continue
		}
		for k, v := range ld.currencies {
			if p.currencies[k] == v {
				delete(ld.currencies, k)
			}
		}
		for k, v := range ld.calendars {
			if p.calendars[k] == v {
				delete(ld.calendars, k)
			}
		}
	}
}

func emit(locales []string, data map[string]*localeData, universe map[string]bool) {
	var b strings.Builder
	b.WriteString("// Code generated by gen/cldrdisplay; DO NOT EDIT.\n")
	b.WriteString("// CLDR currency and calendar display names for Intl.DisplayNames (intl_displaynames.go).\n")
	b.WriteString("package runtime\n\n")

	b.WriteString("// dnCurrencyCodes is AvailableCurrencies(): the currencies this implementation can name.\n")
	b.WriteString("// CLDR's root has no currency names, so the English table defines the universe.\n")
	b.WriteString("var dnCurrencyCodes = []string{\n")
	codes := make([]string, 0, len(universe))
	for c := range universe {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	for _, c := range codes {
		fmt.Fprintf(&b, "%q,\n", c)
	}
	b.WriteString("}\n\n")

	emitTable(&b, "dnCurrencyNames", "currency code → display name", locales, data,
		func(ld *localeData) map[string]string { return ld.currencies })
	b.WriteString("\n")
	emitTable(&b, "dnCalendarNames", "BCP-47 calendar type → display name", locales, data,
		func(ld *localeData) map[string]string { return ld.calendars })
	src, err := lazytab.Rewrite([]byte(b.String()))
	if err != nil {
		panic(err)
	}
	os.Stdout.Write(src)
}

func emitTable(b *strings.Builder, name, what string, locales []string, data map[string]*localeData, pick func(*localeData) map[string]string) {
	fmt.Fprintf(b, "// %s maps a CLDR locale to its %s. Entries a locale spells the same way as its\n", name, what)
	b.WriteString("// fallback parent are absent; the runtime walks the chain to root.\n")
	fmt.Fprintf(b, "var %s = map[string]map[string]string{\n", name)
	for _, loc := range locales {
		ld := data[loc]
		if ld == nil || len(pick(ld)) == 0 {
			continue
		}
		m := pick(ld)
		fmt.Fprintf(b, "%q: {", loc)
		for _, k := range sortedKeys(m) {
			fmt.Fprintf(b, "%q: %q, ", k, m[k])
		}
		b.WriteString("},\n")
	}
	b.WriteString("}\n")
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
			if len(p) != 4 {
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

func sortedKeys[M ~map[string]V, V any](m M) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func str(v any) string { s, _ := v.(string); return s }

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
