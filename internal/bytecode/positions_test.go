package bytecode

import (
	"math/rand/v2"
	"testing"
)

// TestPositionsAnswerAsTheirRows checks PosAt over an encoded table against a search of the rows it
// was made from, with positions that go back as well as forward and gaps of every width a varint
// takes.
func TestPositionsAnswerAsTheirRows(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for trial := range 200 {
		var rows []PosEntry
		ip, pos := uint32(r.IntN(3)), uint32(1+r.IntN(1<<20))
		for range r.IntN(300) {
			rows = append(rows, PosEntry{IP: ip, Pos: pos})
			ip += 1 + uint32(r.IntN(1<<uint(r.IntN(20))))
			pos = uint32(max(1, int64(pos)+int64(r.IntN(1<<16))-1<<15))
		}
		f := FuncProto{Positions: EncodePositions(rows)}
		if first, ok := f.FirstPos(); ok != (len(rows) > 0) || ok && first != rows[0].Pos {
			t.Fatalf("trial %d: FirstPos %d %v, rows start %v", trial, first, ok, rows[:min(1, len(rows))])
		}
		qs := []int{0, int(ip) + 1}
		for _, row := range rows {
			qs = append(qs, int(row.IP)-1, int(row.IP), int(row.IP)+1)
		}
		for _, q := range qs {
			want, wantOK := uint32(0), false
			for _, row := range rows {
				if int(row.IP) > q {
					break
				}
				want, wantOK = row.Pos, true
			}
			if got, ok := f.PosAt(q); got != want || ok != wantOK {
				t.Fatalf("trial %d: PosAt(%d) = %d %v, rows say %d %v", trial, q, got, ok, want, wantOK)
			}
		}
	}
}
