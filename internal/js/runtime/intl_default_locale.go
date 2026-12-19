package runtime

import (
	"strings"

	"golang.org/x/text/language"
)

// defaultLocale is DefaultLocale() (ECMA-402): the host's default locale as V8 takes it from ICU
// (hostos.Host.LocaleID), resolved once per VM as V8 keeps it per isolate. Every service falls
// back to it when no requested locale has data, and reports it as it is even when it has none
// ("xx-YY", "und"): its formats then come from the data the tag's language matches, else the root.
func (vm *VM) defaultLocale() string {
	if vm.locale == "" {
		vm.locale = defaultLocaleTag(vm.Host().LocaleID())
	}
	return vm.locale
}

// DefaultLocale is the VM's DefaultLocale() (v8::Isolate::GetDefaultLocale).
func (vm *VM) DefaultLocale() string { return vm.defaultLocale() }

// The deprecated language and region subtags uloc_toLanguageTag replaces.
var (
	deprecatedLanguages = map[string]string{"in": "id", "iw": "he", "ji": "yi", "jw": "jv", "mo": "ro"}
	deprecatedRegions   = map[string]string{"BU": "MM", "DD": "DE", "FX": "FR", "TP": "TL", "YD": "YE", "ZR": "CD"}
)

// defaultLocaleTag is V8's Intl::DefaultLocale of the ICU locale id names. ICU reads id as its
// canonical form: subtags separated by '_' or '-', a language (lowercase, "root" none, an ISO 639-2
// code with a two-letter one made that), a four-letter script, a two- or three-character country
// (uppercase, an ISO 3166 alpha-3 code made alpha-2; an empty one is a placeholder) and variants
// (uppercase). "en_US_POSIX" and "c" are "en-US"; any other is its BCP 47 tag as
// uloc_toLanguageTag writes it: an invalid language is "und", an invalid region is dropped,
// deprecated subtags are replaced, a lone POSIX variant is "-u-va-posix", and from the first
// variant BCP 47 has no form for on, the variants are a private-use "-x-lvariant-" sequence, cut at
// one no subtag can hold.
func defaultLocaleTag(id string) string {
	segs := strings.Split(strings.ReplaceAll(id, "-", "_"), "_")
	lang, rest := strings.ToLower(segs[0]), segs[1:]
	if lang == "x" && len(rest) > 0 {
		return "und-x-" + privateUse(rest)
	}
	if lang == "root" {
		lang = ""
	}
	if len(lang) == 3 && isAlphaSubtag(lang) {
		if b, err := language.ParseBase(lang); err == nil && len(b.String()) == 2 {
			lang = b.String()
		}
	}
	var script, region string
	if len(rest) > 0 && len(rest[0]) == 4 && isAlphaSubtag(rest[0]) {
		script, rest = strings.ToUpper(rest[0][:1])+strings.ToLower(rest[0][1:]), rest[1:]
	}
	if len(rest) > 0 && (len(rest[0]) <= 3 && len(rest[0]) != 1) {
		region, rest = strings.ToUpper(rest[0]), rest[1:]
		if len(region) == 3 && isAlphaSubtag(region) {
			if r, err := language.ParseRegion(region); err == nil && len(r.String()) == 2 {
				region = r.String()
			}
		}
	}
	var variants []string
	for _, v := range rest {
		if v != "" {
			variants = append(variants, strings.ToUpper(v))
		}
	}
	name := lang
	if script != "" {
		name += "_" + script
	}
	if region != "" || len(variants) > 0 {
		name += "_" + region
	}
	if len(variants) > 0 {
		name += "_" + strings.Join(variants, "_")
	}
	if name == "en_US_POSIX" || name == "c" {
		return "en-US"
	}

	var b strings.Builder
	if len(lang) >= 2 && len(lang) <= 8 && isAlphaSubtag(lang) {
		if d, ok := deprecatedLanguages[lang]; ok {
			lang = d
		}
		b.WriteString(lang)
	} else {
		b.WriteString("und")
	}
	if script != "" {
		b.WriteString("-" + script)
	}
	if (len(region) == 2 && isAlphaSubtag(region)) || (len(region) == 3 && isDigitSubtag(region)) {
		if d, ok := deprecatedRegions[region]; ok {
			region = d
		}
		b.WriteString("-" + region)
	}
	if len(variants) == 1 && variants[0] == "POSIX" {
		b.WriteString("-u-va-posix")
		return b.String()
	}
	for i, v := range variants {
		v = strings.ToLower(v)
		if !isVariantSubtag(v) {
			if pu := privateUse(variants[i:]); pu != "" {
				b.WriteString("-x-lvariant-" + pu)
			}
			break
		}
		b.WriteString("-" + v)
	}
	return b.String()
}

// privateUse is subtags lowercased and joined by '-', up to the first that is empty or no private
// use subtag (one to eight alphanumerics).
func privateUse(subtags []string) string {
	var out []string
	for _, s := range subtags {
		if s == "" || len(s) > 8 || !isAlnumSubtag(s) {
			break
		}
		out = append(out, strings.ToLower(s))
	}
	return strings.Join(out, "-")
}

// isVariantSubtag is whether s is a BCP 47 variant: five to eight alphanumerics, or four starting
// with a digit.
func isVariantSubtag(s string) bool {
	switch {
	case len(s) >= 5 && len(s) <= 8:
		return isAlnumSubtag(s)
	case len(s) == 4:
		return s[0] >= '0' && s[0] <= '9' && isAlnumSubtag(s)
	}
	return false
}

func isAlphaSubtag(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i] | 0x20; c < 'a' || c > 'z' {
			return false
		}
	}
	return s != ""
}

func isDigitSubtag(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

func isAlnumSubtag(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i] | 0x20; (c < 'a' || c > 'z') && (s[i] < '0' || s[i] > '9') {
			return false
		}
	}
	return s != ""
}
