package runtime

import "testing"

// TestLoweredRopeIdentity: the lowered tiers must not read a ROPE's header as string content.
//
// `a + b` at or above value.ConsThreshold (32 bytes) builds a TagConsString cell whose body is
// {ConsLen, leftRef, rightRef}: three words of metadata. Two places in the lowered path must not take
// those bytes for characters:
//
//  1. visa.OpStrEq, emitted by lower_ops.go for any rtString/rtString pair. rtString means "this
//     register holds a heap string ref", not that the cell is flat. The op is a raw byte compare
//     (mem.ReadString in the emulator, an inline memcmp in the backend) and cannot flatten, so two
//     ropes would have their ref words compared instead of their characters:
//
//     (function(){ var p=""; for (var i=0;i<4;i++) p+="abcdefghij";
//     var a=p+"x", b=p+"x"; return a===b })()
//     bytecode true   native/emulator FALSE   node/bun true
//
//     String/string equality therefore routes to the SvcStrictEq/SvcAbstractEq oracle.
//
//  2. The service dispatch must not call mem.ReadString directly on refs that can be runtime-built,
//     most visibly SvcSetMemberDyn's computed property key. A freshly built string past 32 bytes is a
//     rope, so `m[p+"k"] = 1` would intern the header bytes as the key and the matching read miss:
//
//     var m={}; var p=""; for (var i=0;i<4;i++) p+="abcdefghij"; m[p+"k"]=1; m[p+"k"]
//     bytecode 1   native/emulator undefined   node/bun 1
//
//     The dispatch uses strContentBE (which flattens first) uniformly; on an already-flat cell that is
//     mem.ReadString plus one tag check.
//
// The corpus cannot see either: test262's strings are short literals, which const-fold to flat cells.
// The shapes below are built with a LOOP so the operands are runtime-built ropes; written as literals
// they pass vacuously on every tier. The equality bug also hides at top level, where `<main>` types the
// operands differently, so the repro must be inside a function body for the lowering to emit OpStrEq.
//
// Ablate (1): restore the `case tb == rtString && tc == rtString` arm emitting visa.OpStrEq in
// internal/compile/lower_ops.go — the strict_equals_* and set_* rows fail on native and emulator.
// Ablate (2): put mem.ReadString back in SvcSetMemberDyn — the computed_key_* rows fail there.
// Every row checked against node 23.11 and bun 1.3.13.
func TestLoweredRopeIdentity(t *testing.T) {
	// rope(n) builds an n*10-byte string with a loop, so it is a real TagConsString at runtime rather
	// than a constant the compiler folds flat.
	const rope = `var p=""; for (var i=0;i<4;i++) p+="abcdefghij";`
	for _, c := range []struct{ name, src, want string }{
		{"strict_equals_two_ropes",
			`(function(){ ` + rope + ` var a=p+"x", b=p+"x"; return ""+(a===b) })()`, "true"},
		{"strict_not_equals_two_ropes",
			`(function(){ ` + rope + ` var a=p+"x", b=p+"x"; return ""+(a!==b) })()`, "false"},
		{"strict_equals_differing_ropes",
			`(function(){ ` + rope + ` var a=p+"x", b=p+"y"; return ""+(a===b) })()`, "false"},
		{"loose_equals_two_ropes",
			`(function(){ ` + rope + ` var a=p+"x", b=p+"x"; return ""+(a==b) })()`, "true"},
		{"rope_equals_itself",
			`(function(){ ` + rope + ` return ""+(p===p) })()`, "true"},
		{"rope_equals_flat_of_same_content",
			`(function(){ ` + rope + ` var a=p+"x"; return ""+(a===String(a)) })()`, "true"},
		// A rope as a COMPUTED property key, set and read back.
		{"computed_key_roundtrip",
			`(function(){ var m={}; ` + rope + ` m[p+"k"]=1; return String(m[p+"k"]) })()`, "1"},
		{"computed_key_distinct_keys",
			`(function(){ var m={}; ` + rope + ` m[p+"a"]=1; m[p+"b"]=2; return m[p+"a"]+","+m[p+"b"] })()`, "1,2"},
		{"computed_key_in_operator",
			`(function(){ var m={}; ` + rope + ` m[p+"k"]=1; return ""+((p+"k") in m) })()`, "true"},
		{"computed_key_own_names",
			`(function(){ var m={}; ` + rope + ` m[p+"k"]=1; return String(Object.getOwnPropertyNames(m).length) })()`, "1"},
		// Rope identity is what Set/Map dedup and lookup are built on.
		{"set_dedups_equal_ropes",
			`(function(){ ` + rope + ` var s=new Set(); s.add(p+"q"); s.add(p+"q"); return String(s.size) })()`, "1"},
		{"map_finds_equal_rope_key",
			`(function(){ ` + rope + ` var m=new Map(); m.set(p+"q",7); return String(m.get(p+"q")) })()`, "7"},
		// Negative space: the relational operators were NOT affected and must stay correct.
		{"relational_on_ropes",
			`(function(){ ` + rope + ` var a=p+"x"; return [a<p+"y", a>p+"w", a<=a, a>=a].join(",") })()`, "true,true,true,true"},
		// Mixed-type equality must keep its coercion, not become a string compare.
		{"mixed_type_equality_unchanged",
			`(function(){ var a="1"; return [a==1, a===1, a!=1].join(",") })()`, "true,false,false"},
		// Short strings stay FLAT (below ConsThreshold) — the path that always worked.
		{"short_flat_strings_unchanged",
			`(function(){ var a="abc", b="abc"; return [a===b, a==="abd"].join(",") })()`, "true,false"},
		// A rope holding an astral character: identity must survive the WTF-8 canonicalisation too.
		{"astral_rope_identity",
			`(function(){ var p=""; for (var i=0;i<4;i++) p+="0123456789";
			              var a=p+"\u{1D306}", b=p+"\u{1D306}"; return ""+(a===b) })()`, "true"},
	} {
		for _, tr := range []struct {
			name string
			opts []Option
		}{{"bytecode", nil}, {"native", []Option{WithNative()}}} {
			if got := evalStrTier(t, c.src, tr.opts...); got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.name, tr.name, got, c.want)
			}
		}
	}
}
