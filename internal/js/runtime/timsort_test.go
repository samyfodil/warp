package runtime

import "testing"

// TestSortOrder: Array.prototype.sort and toSorted make V8's calls, in V8's order: each comparator
// call's arguments, the default comparison's ToStrings of objects, the order a comparator answering
// at random leaves (which every run, merge and gallop decides), throws, and the undefineds and holes.
// The want is node 26's output (testdata/sort_order.js). Without GC stress: no collection runs while
// sort, a host builtin, is on the stack, and stress at every other safe point takes minutes here.
//
// Ablate: drop the insertSmall branch (asc4..desc7 and the short sorts change); make countAndMakeRun
// return 1 (every larger sort changes); sort with slices.SortStableFunc (all but the shortest change).
func TestSortOrder(t *testing.T) { checkNodeFixtureStress(t, "sort_order", []bool{false}) }
