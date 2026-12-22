package builtin

import (
	"strings"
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
// one leaves a flag the command line or a strong implication set as it is. A warning one is
// DEFINE_DISABLE_FLAG_IMPLICATION's: it turns then off, and says so when then was on.
type engineImplication struct {
	when    string
	whenVal any
	then    string
	val     any
	weak    bool
	warn    bool
}

// engineImplications are V8's implications of the flags for its language features, in
// flag-definitions.h's order: FLAG_INPROGRESS_FEATURES's, FLAG_STAGED_FEATURES's and
// FLAG_SHIPPING_FEATURES's, with --harmony's of --js-staging and --no-harmony-shipping's of
// --no-js-shipping; then --lite-mode's, --jitless's and those of the flags --jitless implies, which
// leave WebAssembly unexposed (expose_wasm); then --expose-gc-as's of --expose-gc, and
// --perf-basic-prof-only-functions' of --perf-basic-prof. The rest of V8's
// implications, which change nothing warp's engine reads, are not among them, so V8's help after
// V8::Initialize differs from node's where a flag given sets one off.
var engineImplications = sync.OnceValue(func() []engineImplication {
	var l []engineImplication
	for _, stage := range []int{featureInProgress, featureStaged, featureShipping} {
		for _, f := range engineFeatures {
			if f.stage != stage {
				continue
			}
			switch stage {
			case featureInProgress:
				l = append(l, engineImplication{f.flag, true, "experimental", true, false, false})
			case featureStaged:
				l = append(l, engineImplication{"harmony", true, f.flag, true, false, false},
					engineImplication{"js-staging", true, f.flag, true, false, false})
			case featureShipping:
				l = append(l, engineImplication{"harmony-shipping", false, f.flag, false, false, false},
					engineImplication{"js-shipping", false, f.flag, false, false, false})
			}
		}
		switch stage {
		case featureStaged:
			l = append(l, engineImplication{"harmony", true, "js-staging", true, false, false})
		case featureShipping:
			l = append(l, engineImplication{"harmony-shipping", false, "js-shipping", false, false, false})
		}
	}
	// The jitless ones of fuzzing's wasm exposure: jitless_and_not_correctness_fuzzer_suppressions
	// is on by default, off without --jitless or with --correctness-fuzzer-suppressions.
	const jitlessWasm = "jitless-and-not-correctness-fuzzer-suppressions"
	l = append(l,
		engineImplication{when: "lite-mode", whenVal: true, then: "jitless", val: true},
		engineImplication{when: "lite-mode", whenVal: true, then: "optimize-for-size", val: true},
		engineImplication{when: "jitless", whenVal: true, then: "track-field-types", val: false},
		engineImplication{when: "jitless", whenVal: true, then: "regexp-interpret-all", val: true},
		engineImplication{when: "jitless", whenVal: true, then: "turbofan", val: false},
		engineImplication{when: "jitless", whenVal: true, then: "sparkplug", val: false},
		engineImplication{when: "jitless", whenVal: true, then: "always-sparkplug", val: false},
		engineImplication{when: "jitless", whenVal: true, then: "maglev", val: false},
		engineImplication{when: "jitless", whenVal: true, then: "interpreted-frames-native-stack", val: false},
		engineImplication{when: "jitless", whenVal: true, then: "concurrent-sparkplug", val: false},
		engineImplication{when: "jitless", whenVal: false, then: jitlessWasm, val: false},
		engineImplication{when: "correctness-fuzzer-suppressions", whenVal: true, then: jitlessWasm, val: false},
		engineImplication{when: jitlessWasm, whenVal: true, then: "expose-wasm", val: false, warn: true},
		engineImplication{when: "jitless", whenVal: true, then: "validate-asm", val: false},
	)
	return append(l, engineImplication{when: "expose-gc-as", whenVal: true, then: "expose-gc", val: true},
		engineImplication{when: "perf-basic-prof-only-functions", whenVal: true, then: "perf-basic-prof", val: true})
})

// enforceImplications is FlagList::EnforceFlagImplications: the implications applied to values over
// and over, in order, until one round changes nothing (ImplicationProcessor). given are the flags
// the command line set. It returns the warnings V8 prints to stderr as it disables a flag.
func enforceImplications(values, given map[string]any) (warnings []string) {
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
			if im.warn && value(im.then) == true {
				warnings = append(warnings, "Warning: disabling flag --"+strings.ReplaceAll(im.then, "-", "_")+" due to conflicting flags")
			}
			if value(im.then) != im.val {
				values[im.then] = im.val
				changed = true
			}
		}
	}
	// A flag the implications left as it started keeps that value, where the value V8 has after
	// initializing with no flags (engineFlag.init) would otherwise stand for it: one the
	// implications of no flags change, as --no-jitless turns jitless_and_not_... off.
	for _, im := range engineImplications() {
		if _, ok := values[im.then]; ok {
			continue
		}
		if f, ok := engineFlagNamed(im.then); ok && f.init != f.start {
			values[im.then] = value(im.then)
		}
	}
	return warnings
}
