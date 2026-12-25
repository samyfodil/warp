// Command gen/cldr generates the CLDR alias tables used by CanonicalizeUnicodeLocaleId
// (internal/js/runtime/intl_canonicalize.go). It fetches the cldr-json bcp47 keyword files and extracts, per
// Unicode extension key, the type-value canonicalizations:
//
//   - _preferred: a deprecated type value → its preferred replacement (e.g. ca: islamicc→islamic-civil).
//   - _alias:     a legacy long-form alias → the canonical type key, but ONLY when the alias is a valid
//     Unicode type subtag sequence (3-8 alnum per subtag). The timezone key's _alias holds IANA names,
//     which are NOT valid -u-tz- values, so those are skipped (a type value there is a bcp47 short id).
//
// It also emits the supplemental alias tables (language/variant/subdivision/territory/script) and the
// CLDR Add Likely Subtags table, which drive Intl.Locale.prototype.maximize/minimize and the
// likely-subtags resolution of a multi-valued territoryAlias (intl_likely_subtags.go).
//
// The output (internal/js/runtime/intl_cldr_data.go) is checked in — this is committed-output codegen, like
// Go's own unicode tables. Regenerate with:
//
//	go run ./gen/cldr > internal/js/runtime/intl_cldr_data.go && gofmt -w internal/js/runtime/intl_cldr_data.go
//
// The cldr-json release is pinned (cldrRef below) so a rerun reproduces the file byte for byte.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"

	"github.com/samyfodil/warp/gen/internal/lazytab"
)

// cldrRef PINS the cldr-json release. The output of this command is checked in, so "main" would make a
// rerun unreproducible the moment upstream moves; bump this deliberately, the way the tzdata release is
// pinned in gen/tzdata.
const cldrRef = "48.2.1"

const repo = "https://raw.githubusercontent.com/unicode-org/cldr-json/" + cldrRef + "/cldr-json/"

const base = repo + "cldr-bcp47/bcp47/"

// The bcp47 keyword files that carry -u- extension type values. transform_* files are for the -t-
// extension mechanics and use different productions; the tests exercise the -u- keys below.
var files = []string{
	"calendar", "collation", "currency", "measure", "number", "segmentation", "timezone", "variant",
}

func main() {
	// key → (aliasValue → canonicalValue)
	out := map[string]map[string]string{}
	for _, f := range files {
		raw := fetch(base + f + ".json")
		var doc struct {
			Keyword struct {
				U map[string]json.RawMessage `json:"u"`
			} `json:"keyword"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			fatal("parse %s: %v", f, err)
		}
		for key, body := range doc.Keyword.U {
			var types map[string]json.RawMessage
			if err := json.Unmarshal(body, &types); err != nil {
				continue
			}
			m := out[key]
			if m == nil {
				m = map[string]string{}
			}
			for typeName, tbody := range types {
				if strings.HasPrefix(typeName, "_") { // key-level metadata (_alias/_description/...)
					continue
				}
				var meta struct {
					Alias     string `json:"_alias"`
					Preferred string `json:"_preferred"`
				}
				_ = json.Unmarshal(tbody, &meta)
				// The canonical value for this type is its _preferred (if deprecated), else the type key.
				canonical := typeName
				if meta.Preferred != "" && validType(meta.Preferred) {
					canonical = meta.Preferred
					if validType(typeName) {
						m[typeName] = canonical // deprecated type → preferred
					}
				}
				// _alias holds legacy spellings for this type — they canonicalize to the same canonical value
				// (NOT back to a deprecated key, which would form a cycle). validType filters out the invalid
				// forms (e.g. the timezone key's IANA _alias "America/Panama" — has "/", too long — while its
				// short POSIX aliases "EST"/"GMT0"/"UCT" are valid -u-tz- values that must canonicalize).
				for _, a := range strings.Fields(meta.Alias) {
					a = strings.ToLower(a)
					if validType(a) && a != canonical {
						m[a] = canonical
					}
				}
			}
			if len(m) > 0 {
				out[key] = m
			}
		}
	}

	// Supplemental aliases (cldr-core): complex (multi-subtag) language aliases, variant aliases, and
	// subdivision aliases — the CLDR replacements x/text does not apply.
	var sup struct {
		Supplemental struct {
			Metadata struct {
				Alias struct {
					Language map[string]struct {
						R string `json:"_replacement"`
					} `json:"languageAlias"`
					Variant map[string]struct {
						R string `json:"_replacement"`
					} `json:"variantAlias"`
					Subdivision map[string]struct {
						R string `json:"_replacement"`
					} `json:"subdivisionAlias"`
					Territory map[string]struct {
						R string `json:"_replacement"`
					} `json:"territoryAlias"`
					Script map[string]struct {
						R string `json:"_replacement"`
					} `json:"scriptAlias"`
				} `json:"alias"`
			} `json:"metadata"`
		} `json:"supplemental"`
	}
	if err := json.Unmarshal(fetch(repo+"cldr-core/supplemental/aliases.json"), &sup); err != nil {
		fatal("parse aliases.json: %v", err)
	}
	complexLang := map[string]string{} // multi-subtag keys (sgn-gr, i-klingon, und-hepburn-heploc)
	simpleLang := map[string]string{}  // language-only keys (cnr → sr-ME, mo → ro)
	for k, v := range sup.Supplemental.Metadata.Alias.Language {
		if v.R == "" {
			continue
		}
		repl := strings.ToLower(firstField(v.R))
		if strings.Contains(k, "-") {
			complexLang[strings.ToLower(k)] = repl
		} else {
			simpleLang[strings.ToLower(k)] = repl
		}
	}
	variantAlias := map[string]string{}
	for k, v := range sup.Supplemental.Metadata.Alias.Variant {
		if v.R != "" {
			variantAlias[strings.ToLower(k)] = strings.ToLower(firstField(v.R))
		}
	}
	subdivAlias := map[string]string{}
	for k, v := range sup.Supplemental.Metadata.Alias.Subdivision {
		if v.R != "" {
			subdivAlias[strings.ToLower(k)] = strings.ToLower(firstField(v.R))
		}
	}
	// territoryAlias: a deprecated region → its replacement(s). UTS 35 §3.2.1: with a single
	// replacement, use it; with several, use the likely territory for the base language (and script, if
	// present) when that territory is in the list, else the first. So both shapes are emitted — the flat
	// map for the common single-valued case, and the multi-valued list for the ones that need
	// likely-subtags resolution (SU → RU AM AZ …, AN → CW SX BQ, 890 → RS ME).
	territoryAlias := map[string]string{}
	territoryAliasMulti := map[string][]string{}
	for k, v := range sup.Supplemental.Metadata.Alias.Territory {
		if v.R == "" {
			continue
		}
		key := strings.ToUpper(k)
		fields := strings.Fields(strings.ToUpper(v.R))
		territoryAlias[key] = fields[0]
		if len(fields) > 1 {
			territoryAliasMulti[key] = fields
		}
	}

	// likelySubtags: the CLDR Add Likely Subtags table. Keys are already canonical (lowercase language,
	// title-case script, upper-case region); values are always a full lang-Script-Region.
	var likelyDoc struct {
		Supplemental struct {
			LikelySubtags map[string]string `json:"likelySubtags"`
		} `json:"supplemental"`
	}
	if err := json.Unmarshal(fetch(repo+"cldr-core/supplemental/likelySubtags.json"), &likelyDoc); err != nil {
		fatal("parse likelySubtags.json: %v", err)
	}
	likely := likelyDoc.Supplemental.LikelySubtags
	if len(likely) == 0 {
		fatal("likelySubtags.json produced no entries")
	}
	// parentLocales: the locales whose fallback parent is not their truncation (en-GB → en-001,
	// pt-MO → pt-PT, es-MX → es-419); "root" is spelled "und".
	var parentDoc struct {
		Supplemental struct {
			ParentLocales struct {
				ParentLocale map[string]string `json:"parentLocale"`
			} `json:"parentLocales"`
		} `json:"supplemental"`
	}
	if err := json.Unmarshal(fetch(repo+"cldr-core/supplemental/parentLocales.json"), &parentDoc); err != nil {
		fatal("parse parentLocales.json: %v", err)
	}
	parents := map[string]string{}
	for k, v := range parentDoc.Supplemental.ParentLocales.ParentLocale {
		if v == "root" {
			v = "und"
		}
		parents[k] = v
	}
	if len(parents) == 0 {
		fatal("parentLocales.json produced no entries")
	}
	// scriptAlias: a deprecated script (title-case) → replacement (Qaai → Zinh).
	scriptAlias := map[string]string{}
	for k, v := range sup.Supplemental.Metadata.Alias.Script {
		if v.R != "" {
			scriptAlias[k] = firstField(v.R)
		}
	}

	// Emit deterministic Go source.
	var b strings.Builder
	b.WriteString("// Code generated by gen/cldr; DO NOT EDIT.\n")
	b.WriteString("// CLDR canonicalization data for CanonicalizeUnicodeLocaleId (intl_canonicalize.go).\n")
	b.WriteString("package runtime\n\n")
	emitFlat(&b, "cldrLangAlias", "simple language subtag → replacement language_id (may carry script/region)", simpleLang)
	emitFlat(&b, "cldrComplexLangAlias", "complex (multi-subtag) language_id → replacement (lowercased)", complexLang)
	emitFlat(&b, "cldrVariantAlias", "variant subtag alias → replacement", variantAlias)
	emitFlat(&b, "cldrSubdivisionAlias", "-u-sd- subdivision value alias → replacement", subdivAlias)
	emitFlat(&b, "cldrTerritoryAlias", "deprecated region (upper) → first replacement region", territoryAlias)
	emitList(&b, "cldrTerritoryAliasMulti", "deprecated region (upper) → its FULL replacement list, for the\n// regions whose replacement is multi-valued and must be resolved through likely subtags. Regions\n// absent here are single-valued; cldrTerritoryAlias alone answers those", territoryAliasMulti)
	emitFlat(&b, "cldrScriptAlias", "deprecated script (title-case) → replacement script", scriptAlias)
	emitFlat(&b, "cldrLikelySubtags", "CLDR Add Likely Subtags: a partial language id\n// (lang, lang-Script, lang-REGION or und-Script) → the full lang-Script-Region it most likely denotes", likely)
	emitFlat(&b, "cldrParentLocales", "CLDR parentLocales: a locale → its fallback parent, where that is not its\n// truncation (en-GB → en-001); \"und\" is root", parents)
	b.WriteString("// cldrTypeAliases[key][aliasValue] = canonicalValue for a Unicode -u- extension keyword.\n")
	b.WriteString("var cldrTypeAliases = map[string]map[string]string{\n")
	keys := make([]string, 0, len(out))
	for k := range out {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		m := out[k]
		aliases := make([]string, 0, len(m))
		for a := range m {
			aliases = append(aliases, a)
		}
		sort.Strings(aliases)
		fmt.Fprintf(&b, "\t%q: {\n", k)
		for _, a := range aliases {
			fmt.Fprintf(&b, "\t\t%q: %q,\n", a, m[a])
		}
		b.WriteString("\t},\n")
	}
	b.WriteString("}\n")
	src, err := lazytab.Rewrite([]byte(b.String()))
	if err != nil {
		panic(err)
	}
	os.Stdout.Write(src)
}

// firstField returns the first space-separated token (a CLDR _replacement may list several; the first is
// the preferred canonical value).
func firstField(s string) string {
	if i := strings.IndexByte(s, ' '); i >= 0 {
		return s[:i]
	}
	return s
}

// emitFlat writes a sorted `var name = map[string]string{...}` block with a doc comment.
func emitFlat(b *strings.Builder, name, doc string, m map[string]string) {
	fmt.Fprintf(b, "// %s: %s.\n", name, doc)
	fmt.Fprintf(b, "var %s = map[string]string{\n", name)
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(b, "\t%q: %q,\n", k, m[k])
	}
	b.WriteString("}\n\n")
}

// emitList writes a sorted `var name = map[string][]string{...}` block with a doc comment.
func emitList(b *strings.Builder, name, doc string, m map[string][]string) {
	fmt.Fprintf(b, "// %s: %s.\n", name, doc)
	fmt.Fprintf(b, "var %s = map[string][]string{\n", name)
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(b, "\t%q: {", k)
		for i, v := range m[k] {
			if i > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(b, "%q", v)
		}
		b.WriteString("},\n")
	}
	b.WriteString("}\n\n")
}

// validType reports whether s is a valid Unicode type value (one or more 3-8 alnum subtags).
func validType(s string) bool {
	if s == "" {
		return false
	}
	for _, t := range strings.Split(s, "-") {
		if len(t) < 3 || len(t) > 8 {
			return false
		}
		for i := 0; i < len(t); i++ {
			c := t[i] | 0x20
			if !((c >= 'a' && c <= 'z') || (t[i] >= '0' && t[i] <= '9')) {
				return false
			}
		}
	}
	return true
}

func fetch(url string) []byte {
	resp, err := http.Get(url)
	if err != nil {
		fatal("fetch %s: %v", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		fatal("fetch %s: status %d", url, resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		fatal("read %s: %v", url, err)
	}
	return data
}

func fatal(format string, a ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", a...)
	os.Exit(1)
}
