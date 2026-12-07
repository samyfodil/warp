package compiler

import "sync"

// The per-function pre-pass scanners (lenlocal.go, splicelocal.go, sralocal.go) each count every
// string of a function's own code in fresh maps: made again for each of tens of thousands of
// functions, they are most of a large program's compile garbage and grow by rehashing. A freed
// scanner keeps its maps, emptied, for the next function.

// keptScan bounds the entries of a scanner map kept for reuse: emptying a map costs its capacity,
// which the largest function it held would otherwise set for every one after.
const keptScan = 1024

func reuse[M ~map[K]V, K comparable, V any](m M) M {
	if m == nil || len(m) > keptScan {
		return make(M)
	}
	clear(m)
	return m
}

var lenLocalScanners, spliceScanners, sraScanners sync.Pool

func newLenLocalScanner() *lenLocalScanner {
	sc, _ := lenLocalScanners.Get().(*lenLocalScanner)
	if sc == nil {
		sc = &lenLocalScanner{}
	}
	*sc = lenLocalScanner{
		strCount:    reuse(sc.strCount),
		lengthReads: reuse(sc.lengthReads),
		declInit:    reuse(sc.declInit),
		declCount:   reuse(sc.declCount),
	}
	return sc
}

func (sc *lenLocalScanner) free() { lenLocalScanners.Put(sc) }

func newSpliceScanner() *spliceScanner {
	sc, _ := spliceScanners.Get().(*spliceScanner)
	if sc == nil {
		sc = &spliceScanner{}
	}
	*sc = spliceScanner{
		strCount:  reuse(sc.strCount),
		callCount: reuse(sc.callCount),
		calls:     reuse(sc.calls),
		declCnt:   reuse(sc.declCnt),
		funcLit:   reuse(sc.funcLit),
		other:     reuse(sc.other),
	}
	return sc
}

func (sc *spliceScanner) free() { spliceScanners.Put(sc) }

// newSRAScanner returns an empty scanner; sinks (may be nil) are the write-only locals of the body.
func newSRAScanner(sinks map[string]bool) *sraScanner {
	sc, _ := sraScanners.Get().(*sraScanner)
	if sc == nil {
		sc = &sraScanner{}
	}
	*sc = sraScanner{
		strCount:    reuse(sc.strCount),
		accCount:    reuse(sc.accCount),
		accesses:    reuse(sc.accesses),
		litDeclCnt:  reuse(sc.litDeclCnt),
		literal:     reuse(sc.literal),
		other:       reuse(sc.other),
		arrDeclCnt:  reuse(sc.arrDeclCnt),
		arrLen:      reuse(sc.arrLen),
		arrDecl:     reuse(sc.arrDecl),
		varDecl:     reuse(sc.varDecl),
		plainAssign: reuse(sc.plainAssign),
		declared:    reuse(sc.declared),
		factoryCall: reuse(sc.factoryCall),
		sinks:       sinks,
	}
	return sc
}

func (sc *sraScanner) free() { sraScanners.Put(sc) }
