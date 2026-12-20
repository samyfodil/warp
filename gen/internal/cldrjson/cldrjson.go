// Package cldrjson is what the CLDR generators share: the pinned cldr-json release, fetching from
// it, walking its documents, and the modern-coverage locale sets they emit.
package cldrjson

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
)

// Ref pins the cldr-json release every generator reads.
const Ref = "48.2.1"

// Repo is the root of the pinned release's packages ("cldr-core/...", "cldr-misc-full/...").
const Repo = "https://raw.githubusercontent.com/unicode-org/cldr-json/" + Ref + "/cldr-json/"

var client = &http.Client{}

// Fetch is the body at url, retried a few times; it exits the generator when it cannot be had.
func Fetch(url string) []byte {
	for attempt := 0; ; attempt++ {
		resp, err := client.Get(url)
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
			Fatal("fetch %s: %v", url, err)
		}
	}
}

// FetchJSON is the JSON document at url, decoded generically.
func FetchJSON(url string) any {
	var v any
	Must(json.Unmarshal(Fetch(url), &v))
	return v
}

// Dig walks v through the object keys of path; nil when one is missing.
func Dig(v any, path ...string) any {
	for _, p := range path {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[p]
	}
	return v
}

// Str is v as a string, "" when it is not one.
func Str(v any) string {
	s, _ := v.(string)
	return s
}

var (
	modernOnce sync.Once
	modern     []string
)

// Modern is every locale CLDR rates at modern coverage.
func Modern() []string {
	modernOnce.Do(func() {
		var doc struct {
			Levels map[string]string `json:"effectiveCoverageLevels"`
		}
		Must(json.Unmarshal(Fetch(Repo+"cldr-core/coverageLevels.json"), &doc))
		for loc, lv := range doc.Levels {
			if lv == "modern" {
				modern = append(modern, loc)
			}
		}
		sort.Strings(modern)
	})
	return modern
}

// BaseLocales is the modern locales without a region or variant (script subtags kept: zh-Hant), and
// root ("und").
func BaseLocales() []string {
	out := []string{"und"}
	for _, loc := range Modern() {
		if loc == "und" {
			continue
		}
		base := true
		for _, p := range strings.Split(loc, "-")[1:] {
			if len(p) != 4 {
				base = false
			}
		}
		if base {
			out = append(out, loc)
		}
	}
	sort.Strings(out)
	return out
}

// RegionalLocales is the modern locales with a region subtag (en-IN, zh-Hant-HK).
func RegionalLocales() []string {
	var out []string
	for _, loc := range Modern() {
		for _, p := range strings.Split(loc, "-")[1:] {
			if len(p) == 2 || (len(p) == 3 && p[0] >= '0' && p[0] <= '9') {
				out = append(out, loc)
				break
			}
		}
	}
	return out
}

// SortedKeys is m's keys in order.
func SortedKeys[M ~map[string]V, V any](m M) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Must exits the generator on err.
func Must(err error) {
	if err != nil {
		Fatal("%v", err)
	}
}

// Fatal reports the failure and exits the generator.
func Fatal(format string, a ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", a...)
	os.Exit(1)
}

var (
	parentsOnce sync.Once
	parents     map[string]string
)

// Parent is loc's fallback parent: CLDR's parentLocales entry (en-GB → en-001, pt-MO → pt-PT), else
// its truncation; root ("und") for a bare language, "" for root itself.
func Parent(loc string) string {
	parentsOnce.Do(func() {
		var doc struct {
			Supplemental struct {
				ParentLocales struct {
					ParentLocale map[string]string `json:"parentLocale"`
				} `json:"parentLocales"`
			} `json:"supplemental"`
		}
		Must(json.Unmarshal(Fetch(Repo+"cldr-core/supplemental/parentLocales.json"), &doc))
		parents = doc.Supplemental.ParentLocales.ParentLocale
	})
	if loc == "und" {
		return ""
	}
	if p, ok := parents[loc]; ok {
		if p == "root" {
			return "und"
		}
		return p
	}
	if i := strings.LastIndexByte(loc, '-'); i >= 0 {
		return loc[:i]
	}
	return "und"
}

// Ancestor is the nearest locale up loc's parent chain that has reports holding, "" for none.
func Ancestor(loc string, has func(string) bool) string {
	for p := Parent(loc); p != ""; p = Parent(p) {
		if has(p) {
			return p
		}
	}
	return ""
}
