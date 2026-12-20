package builtin

import (
	"sync"

	"github.com/samyfodil/warp/js"
)

// The stages of V8's language features (flag-definitions.h): in progress (experimental, off), staged
// (complete, off but for --harmony and --js-staging) and shipping (on but for --no-harmony-shipping
// and --no-js-shipping).
const (
	featureInProgress = iota
	featureStaged
	featureShipping
)

// engineFeatures are the language features of node v23.11.1's V8 in flag-definitions.h's order
// (HARMONY_INPROGRESS, JAVASCRIPT_INPROGRESS_FEATURES, HARMONY_STAGED, JAVASCRIPT_STAGED_FEATURES,
// HARMONY_SHIPPING, JAVASCRIPT_SHIPPING_FEATURES, with V8_INTL_SUPPORT), each with its flag, its
// stage, and the warp feature its flag switches (0 for one warp has no switch for).
var engineFeatures = []struct {
	flag    string
	stage   int
	feature js.Feature
}{
	{"harmony-weak-refs-with-cleanup-some", featureInProgress, 0},
	{"harmony-temporal", featureInProgress, js.FeatureTemporal},
	{"harmony-shadow-realm", featureInProgress, js.FeatureShadowRealm},
	{"harmony-struct", featureInProgress, 0},
	{"harmony-import-assertions", featureInProgress, 0},
	{"harmony-intl-best-fit-matcher", featureInProgress, 0},
	{"harmony-remove-intl-locale-info-getters", featureInProgress, 0},
	{"js-explicit-resource-management", featureInProgress, js.FeatureExplicitResourceManagement},
	{"js-float16array", featureInProgress, js.FeatureFloat16Array},
	{"js-decorators", featureInProgress, 0},
	{"js-source-phase-imports", featureInProgress, js.FeatureSourcePhaseImports},
	{"harmony-intl-locale-info-func", featureStaged, js.FeatureIntlLocaleInfoFunctions},
	{"js-atomics-pause", featureStaged, js.FeatureAtomicsPause},
	{"harmony-iterator-helpers", featureShipping, js.FeatureIteratorHelpers},
	{"harmony-set-methods", featureShipping, js.FeatureSetMethods},
	{"harmony-import-attributes", featureShipping, js.FeatureImportAttributes},
	{"harmony-intl-duration-format", featureShipping, js.FeatureIntlDurationFormat},
	{"js-regexp-duplicate-named-groups", featureShipping, js.FeatureRegExpDuplicateNamedGroups},
	{"js-regexp-modifiers", featureShipping, js.FeatureRegExpModifiers},
	{"js-promise-try", featureShipping, js.FeaturePromiseTry},
}

// engineImplication is one of V8's flag implications: when the flag when has the value whenVal
// (a string flag: when it is set at all, its default being null), the flag then takes val. A weak
// one leaves a flag the command line or a strong implication set as it is.
type engineImplication struct {
	when    string
	whenVal any
	then    string
	val     any
	weak    bool
}

// engineImplications are V8's implications of the flags for its language features, in
// flag-definitions.h's order: FLAG_INPROGRESS_FEATURES's, FLAG_STAGED_FEATURES's and
// FLAG_SHIPPING_FEATURES's, with --harmony's of --js-staging and --no-harmony-shipping's of
// --no-js-shipping; then --expose-gc-as's of --expose-gc. The rest of V8's implications, which
// change nothing warp's engine reads, are not among them, so V8's help after V8::Initialize differs
// from node's where a flag given sets one off.
var engineImplications = sync.OnceValue(func() []engineImplication {
	var l []engineImplication
	for _, stage := range []int{featureInProgress, featureStaged, featureShipping} {
		for _, f := range engineFeatures {
			if f.stage != stage {
				continue
			}
			switch stage {
			case featureInProgress:
				l = append(l, engineImplication{f.flag, true, "experimental", true, false})
			case featureStaged:
				l = append(l, engineImplication{"harmony", true, f.flag, true, false},
					engineImplication{"js-staging", true, f.flag, true, false})
			case featureShipping:
				l = append(l, engineImplication{"harmony-shipping", false, f.flag, false, false},
					engineImplication{"js-shipping", false, f.flag, false, false})
			}
		}
		switch stage {
		case featureStaged:
			l = append(l, engineImplication{"harmony", true, "js-staging", true, false})
		case featureShipping:
			l = append(l, engineImplication{"harmony-shipping", false, "js-shipping", false, false})
		}
	}
	return append(l, engineImplication{"expose-gc-as", true, "expose-gc", true, false})
})

// enforceImplications is FlagList::EnforceFlagImplications: the implications applied to values over
// and over, in order, until one round changes nothing (ImplicationProcessor). given are the flags
// the command line set.
func enforceImplications(values, given map[string]any) {
	implied := map[string]bool{}
	value := func(name string) any {
		if v, ok := values[name]; ok {
			return v
		}
		return engineView{}.value(name)
	}
	for changed := true; changed; {
		changed = false
		for _, im := range engineImplications() {
			premise := value(im.when) == im.whenVal
			if f, _ := engineFlagNamed(im.when); f.typ == "string" {
				_, premise = values[im.when]
			}
			if !premise {
				continue
			}
			if _, set := given[im.then]; im.weak && (set || implied[im.then]) {
				continue
			}
			if !im.weak {
				implied[im.then] = true
			}
			if value(im.then) != im.val {
				values[im.then] = im.val
				changed = true
			}
		}
	}
}
