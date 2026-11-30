package runtime

import "testing"

// Tier battery for compile.lowerGetIndexString — the `s[i]` computed-element-read fast path over a
// STATICALLY string-typed receiver (internal/compile/lower_object.go). Every row runs on all three
// tiers (bytecode VM, emulator, native) and every `want` is what node v23.11.1 prints for the same
// source. The refusal surface matters as much as the accept set: an out-of-range index, a negative or
// fractional one, NaN, a non-ASCII string, and a never-flattened rope must all still answer correctly
// through the unchanged SvcGetIndex fallback.
func TestStrIndexReadTiers(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"first", `(function(){var s="hello";return s[0];})()`, "h"},
		{"last", `(function(){var s="hello";return s[4];})()`, "o"},
		{"middle_warm", `(function(){var s="0123456789";var out="";for(var i=0;i<10;i++){out+=s[i];}return out;})()`, "0123456789"},
		{"out_of_range", `(function(){var s="hi";return String(s[5])+"|"+String(s[2])+"|"+String(s[100]);})()`, "undefined|undefined|undefined"},
		{"negative", `(function(){var s="hi";return String(s[-1])+"|"+String(s[-100]);})()`, "undefined|undefined"},
		{"fractional", `(function(){var s="hello";return String(s[1.5])+"|"+String(s[0.5]);})()`, "undefined|undefined"},
		{"nan_index", `(function(){var s="hi";return String(s[NaN]);})()`, "undefined"},
		{"neg_zero_index", `(function(){var s="hi";return s[-0];})()`, "h"},
		{"empty_string", `(function(){var s="";return String(s[0]);})()`, "undefined"},
		{"non_ascii", `(function(){var s="héllo";return s[0]+"|"+s[1]+"|"+s[4]+"|"+s.length;})()`, "h|é|o|5"},
		{"non_ascii_warm", `(function(){var s="ééé";var out="";for(var i=0;i<3;i++){out+=s[i];}return out;})()`, "ééé"},
		{"rope_cons", `(function(){var s="";for(var i=0;i<10;i++){s+="abcdefgh";}return s[4]+"|"+s[79]+"|"+String(s[80])+"|"+s.length;})()`, "e|h|undefined|80"},
		{"rope_cons_warm", `(function(){var s="";for(var i=0;i<10;i++){s+="abcdefgh";}var out="";for(var i=0;i<800;i++){out+=s[i%80];}return out.length+"|"+out.slice(0,8);})()`, "800|abcdefgh"},
		{"runtime_string_recv", `(function(){function f(x){return x[2];}return f("abcdef")+"|"+f("xyz");})()`, "c|z"},
		{"boxed_string_recv", `(function(){var s=new String("abc");return String(s[0]);})()`, "a"},
		{"computed_key_from_expr", `(function(){var s="abcdef";var i=1;return s[i+1]+"|"+s[i*2];})()`, "c|c"},
		{"assign_and_reuse", `(function(){var s="abcdef";var t=s[2];var u=String(t-0);return t+"|"+u+"|"+t;})()`, "c|NaN|c"},
		{"keys_are_strings_not_numbers", `(function(){var s="abc";var v=s[1];return (typeof v)+"|"+v;})()`, "string|b"},
		{"loop_over_digits_chartable_reuse", `(function(){var s="0123456789";var same=true;for(var i=0;i<10;i++){for(var j=0;j<10;j++){if(i===j){if(s[i]!==s[j])same=false;}}}return same+"|"+(s[3]===s[3]);})()`, "true|true"},
	})
}
