package bytecode

// RegSpans is the register spans the operand table gives op in an artifact of lang with fields a, b
// and c: each a first register and a count, the ones it reads and the ones it writes.
func RegSpans(lang Lang, op Op, a, b, c int) (reads, writes [][2]int, ok bool) {
	s := specFor(lang, op)
	if s == nil {
		return nil, nil, false
	}
	f := [3]int{a, b, c}
	for _, sp := range s.regs {
		span := [2]int{f[sp.field] + sp.off, sp.n0 + sp.nA*a + sp.nB*b + sp.nC*c}
		if sp.write {
			writes = append(writes, span)
		} else {
			reads = append(reads, span)
		}
	}
	return reads, writes, true
}
