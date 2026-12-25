// Package icudata is the ICU release V8's Intl reads (icu4c's data sources), and the locales the
// generators cover with it: V8 serves exactly the locales ICU has a bundle for, so CLDR data is
// generated for those and no others.
package icudata

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"path"
	"sort"
	"strings"
	"sync"

	"github.com/samyfodil/warp/gen/internal/cldrjson"
)

const (
	Release = "78.3"
	DataZip = "https://github.com/unicode-org/icu/releases/download/release-" + Release + "/icu4c-" + Release + "-data.zip"
)

// Zip is the release's icu4c/source/data tree.
var Zip = sync.OnceValue(func() *zip.Reader {
	data := cldrjson.Fetch(DataZip)
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	cldrjson.Must(err)
	return zr
})

// Bundles is the name of every bundle in the locale tree (data/locales) but root, in ICU's spelling
// (sr_Latn_BA, en_US_POSIX).
var Bundles = sync.OnceValue(func() []string {
	var out []string
	for _, f := range Zip().File {
		dir, file := path.Split(f.Name)
		name, ok := strings.CutSuffix(file, ".txt")
		if ok && strings.HasSuffix(dir, "data/locales/") && name != "root" && name != "res_index" && name != "pool" {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
})

// CLDRLocales is every cldr-json locale (the "full" set) ICU has a bundle for, as cldr-json spells
// it (ca-ES-valencia): the locales whose CLDR data V8 can reach.
var CLDRLocales = sync.OnceValue(func() []string {
	icu := map[string]bool{}
	for _, b := range Bundles() {
		icu[strings.ToLower(strings.ReplaceAll(b, "_", "-"))] = true
	}
	var doc struct {
		AvailableLocales struct {
			Full []string `json:"full"`
		} `json:"availableLocales"`
	}
	cldrjson.Must(json.Unmarshal(cldrjson.Fetch(cldrjson.Repo+"cldr-core/availableLocales.json"), &doc))
	var out []string
	for _, loc := range doc.AvailableLocales.Full {
		if icu[strings.ToLower(loc)] {
			out = append(out, loc)
		}
	}
	sort.Strings(out)
	return out
})

// BaseLocales is CLDRLocales without a region or variant (script subtags kept: zh-Hant), and root
// ("und").
func BaseLocales() []string {
	out := []string{"und"}
	for _, loc := range CLDRLocales() {
		base := loc != "und"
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

// RegionalLocales is CLDRLocales with a region subtag (en-IN, zh-Hant-HK).
func RegionalLocales() []string {
	var out []string
	for _, loc := range CLDRLocales() {
		for _, p := range strings.Split(loc, "-")[1:] {
			if len(p) == 2 || (len(p) == 3 && p[0] >= '0' && p[0] <= '9') {
				out = append(out, loc)
				break
			}
		}
	}
	return out
}
