package runtime

import "testing"

// The comparator's call sequence is observable, and it is V8's TimSort's (node 23 and 26 agree here):
// 45 elements with undefineds mixed in, which the comparator never sees, 39 sorted, past the 8 that
// Array.prototype.sort sorts by binary insertion alone.
func TestSortComparatorSequence(t *testing.T) {
	src := `(function(){ var a=[], log=[]; for(var i=0;i<45;i++){ a.push(i%7===3? undefined : (i*37)%23); } a.sort(function(x,y){ log.push(x+"/"+y); return x-y; }); var h=0, s=log.join(","); for(var i=0;i<s.length;i++){ h=(h*31+s.charCodeAt(i))|0; } return log.length+":"+h+":"+a.join(); })()`
	runTierStringCases(t, []tierStringCase{{"seq45", src, "156:705963171:0,0,1,1,2,3,4,4,5,5,6,6,7,7,8,9,10,10,11,11,12,12,13,13,14,15,15,16,16,17,17,18,18,19,20,21,21,22,22,,,,,,"}})
}
