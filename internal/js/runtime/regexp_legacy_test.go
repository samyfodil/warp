package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestRegExpLegacyStatics checks RegExp.$1, lastMatch, input and the rest against node after every
// kind of match: exec, test, match, matchAll, search, replace and split, on their fast paths and
// their spec paths, in both tiers.
//
// Ablations (each fails it):
//   - no record in reFastScan: g-replace, replace-str-g, replace-fn-g and replaceAll keep the
//     previous match.
//   - no record in reFastSplitPieces: split-ascii-nocap keeps "q".
//   - split records the last piece's separator, not the last exec: split-empty-after shows ",".
//   - split records a search hit at the end of the string: split-end shows "" and "ab".
//   - no record on execRegExpFresh's test hit: lit-test, lit-set-test and sticky-lit keep the
//     earlier match.
func TestRegExpLegacyStatics(t *testing.T) {
	checkNodeFixture(t, "regexp_legacy")
}

// TestRegExpLegacyPerRealm: each realm has its own last match, as V8 keeps one per native context,
// and another realm's getter reads its own realm's. With the record held by value in realmFields,
// the other realm's match is gone once its realm is left: a switch does not copy the fields back.
func TestRegExpLegacyPerRealm(t *testing.T) {
	v := New(mem.New(1<<22, 1<<16))
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	other, err := v.CreateRealm()
	if err != nil {
		t.Fatal(err)
	}
	holdGlobal(v, other)
	if _, err := v.EvalScript("/(main)/.exec('in main')"); err != nil {
		t.Fatal(err)
	}
	if _, err := v.EvalInRealm(other.Ref(), "/(other)/.exec('in other')"); err != nil {
		t.Fatal(err)
	}
	str := func(r value.Value, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		s, err := v.toStringErr(r)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	if got := str(v.EvalScript("RegExp.$1 + ' ' + RegExp.input")); got != "main in main" {
		t.Errorf("main realm: %q, want %q", got, "main in main")
	}
	if got := str(v.EvalInRealm(other.Ref(), "RegExp.$1 + ' ' + RegExp.input")); got != "other in other" {
		t.Errorf("other realm: %q, want %q", got, "other in other")
	}
	get, err := v.EvalInRealm(other.Ref(), "Object.getOwnPropertyDescriptor(RegExp, '$1').get")
	if err != nil {
		t.Fatal(err)
	}
	if got := str(v.Call(get, value.Undefined, nil)); got != "other" {
		t.Errorf("other realm's getter called from main: %q, want %q", got, "other")
	}
}
