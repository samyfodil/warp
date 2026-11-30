package runtime

import "testing"

// The comparator's call sequence is observable. It is pinned to what sort.SliceStable produced before
// sortValues moved to slices.SortStableFunc: 45 elements, so the 20-element insertion blocks and the
// merge phase both run, with undefineds mixed in.
func TestSortComparatorSequence(t *testing.T) {
	src := `(function(){ var a=[], log=[]; for(var i=0;i<45;i++){ a.push(i%7===3? undefined : (i*37)%23); } a.sort(function(x,y){ log.push(x+"/"+y); return x-y; }); var h=0, s=log.join(","); for(var i=0;i<s.length;i++){ h=(h*31+s.charCodeAt(i))|0; } return log.length+":"+h+":"+a.join(); })()`
	runTierStringCases(t, []tierStringCase{{"seq45", src, "199:-940020857:0,0,1,1,2,3,4,4,5,5,6,6,7,7,8,9,10,10,11,11,12,12,13,13,14,15,15,16,16,17,17,18,18,19,20,21,21,22,22,,,,,,"}})
}
