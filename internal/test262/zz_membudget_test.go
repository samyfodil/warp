package test262

import "testing"

// TestCorpusMemBudget pins the WARP_CAP_MEM -> soft-limit / default-parallelism logic. The soft limit
// must never exceed the cap, and the default worker count must shrink with the budget. Pure arithmetic
// over env vars (no corpus run).
func TestCorpusMemBudget(t *testing.T) {
	cases := []struct {
		cap        string
		wantLimit  int64 // Go soft memory limit (bytes)
		wantMaxPar int   // default parallelism must be ≤ this (also bounded by NumCPU)
	}{
		{"", 3 << 30, 8},      // unset → 75% of scripts/cap's own 4G default
		{"2G", 1536 << 20, 1}, // 75% of 2 GiB = 1.5 GiB soft; 1.5/1.5 = 1 worker
		{"4G", 3 << 30, 2},    // 3 GiB soft; 3/1.5 = 2 workers
		{"8G", 6 << 30, 4},    // 6 GiB soft; 6/1.5 = 4 workers
		{"16G", 12 << 30, 8},  // 12 GiB soft; 12/1.5 = 8 (also the hard cap)
	}
	for _, tc := range cases {
		t.Run(tc.cap, func(t *testing.T) {
			t.Setenv("WARP_CAP_MEM", tc.cap)
			t.Setenv("ZZ_CORPUS_PAR", "") // ensure the default path, not an override
			if got := corpusMemLimitBytes(); got != tc.wantLimit {
				t.Errorf("corpusMemLimitBytes(cap=%q) = %d, want %d", tc.cap, got, tc.wantLimit)
			}
			// Soft limit must never exceed the hard cgroup cap (the OOM-on-startup bug).
			if cap := parseCapBytes(tc.cap); cap > 0 && corpusMemLimitBytes() > cap {
				t.Errorf("soft limit %d exceeds hard cap %d for %q", corpusMemLimitBytes(), cap, tc.cap)
			}
			if got := corpusParallelism(); got > tc.wantMaxPar {
				t.Errorf("corpusParallelism(cap=%q) = %d, want ≤ %d", tc.cap, got, tc.wantMaxPar)
			}
		})
	}
}
