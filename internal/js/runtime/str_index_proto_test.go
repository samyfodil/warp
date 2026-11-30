package runtime

import "testing"

// A string has an own property only at an index below its length (StringGetOwnProperty); past the
// end [[Get]] continues to String.prototype like any other key. Wants are node v23.11.1's.
func TestStrIndexPastEndReadsPrototype(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"data_property", `(function(){ String.prototype[5]="p"; var s="ab"; var r=s[5]+"|"+"ab"[5]+"|"+s["5"]; delete String.prototype[5]; return r+"|"+String(s[5]); })()`, "p|p|p|undefined"},
		{"getter_sees_wrapper", `(function(){ Object.defineProperty(String.prototype, "3", {get: function(){ return typeof this + this.length; }, configurable: true}); var s="ab"; var r=s[3]; delete String.prototype[3]; return r; })()`, "object2"},
		{"own_char_wins", `(function(){ String.prototype[0]="p"; var s="ab"; var r=s[0]; delete String.prototype[0]; return r; })()`, "a"},
		{"warm_loop", `(function(){ String.prototype[2]="z"; var s="ab"; var o=""; for(var i=0;i<4;i++){ o+=s[i]; } delete String.prototype[2]; return o; })()`, "abzundefined"},
	})
}
