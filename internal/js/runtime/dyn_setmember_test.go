package runtime

import "testing"

// TestDynSetMemberLowered covers `obj[k] = v` where k is a COMPUTED string: the SvcSetMemberDyn /
// SvcSetMemberDynStrict path the amd64 backend must accept. A Supported() refusal falls back to bytecode
// with correct answers, so no corpus file would catch it; these pin the values with the services emitted.
func TestDynSetMemberLowered(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"computed string key", `(function(){var o={};var k="a"+"b";o[k]=7;return String(o.ab)})()`, "7"},
		{"key built from a number", `(function(){var o={};var k="x"+String(1);o[k]=7;return String(o.x1)})()`, "7"},
		{"strict mode", `(function(){"use strict";var o={};var k="a"+"b";o[k]=7;return String(o.ab)})()`, "7"},
		{"overwrite through a computed key", `(function(){var o={ab:1};var k="a"+"b";o[k]=2;return String(o.ab)})()`, "2"},
		{"read back through the same key", `(function(){var o={};var k="a"+"b";o[k]=5;return String(o[k])})()`, "5"},
		// the key must be interned to its canonical ref, or a later by-ref lookup misses.
		{"canonical key interning", `(function(){var o={};var k1="a"+"b";var k2="ab";o[k1]=9;return String(o[k2])+String(o.ab)})()`, "99"},
		{"in a loop", `(function(){var o={};for(var i=0;i<3;i=i+1){var k="k"+i;o[k]=i}return String(o.k0)+String(o.k1)+String(o.k2)})()`, "012"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bc, nat := runStringTiers(t, tc.src)
			if bc != nat {
				t.Fatalf("tier divergence: bytecode=%q native=%q", bc, nat)
			}
			if bc != tc.want {
				t.Fatalf("got %q, want %q", bc, tc.want)
			}
		})
	}
}
