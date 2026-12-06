package bytecode

import (
	"bytes"
	"math/rand/v2"
	"testing"
	"time"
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

// TestPositionsCorrupt reads tables no encoder writes, a varint cut short and one too long for 64
// bits, which a .warp file can hold: PosAt and FirstPos answer from the rows before the bad one, as
// neither spins on a row that decodes to nothing nor slices past one that decodes to an error.
func TestPositionsCorrupt(t *testing.T) {
	good := EncodePositions([]PosEntry{{IP: 0, Pos: 7}, {IP: 2, Pos: 9}})
	for _, c := range []struct {
		name string
		tail []byte
	}{
		{"cut ip", []byte{0x80}},
		{"cut pos", []byte{0x01, 0x80}},
		{"long ip", bytes.Repeat([]byte{0xff}, 11)},
		{"long pos", append([]byte{0x01}, bytes.Repeat([]byte{0xff}, 11)...)},
	} {
		for _, head := range [][]byte{nil, good} {
			f := FuncProto{Positions: append(append([]byte(nil), head...), c.tail...)}
			done := make(chan struct{})
			go func() {
				defer close(done)
				first, ok := f.FirstPos()
				if ok != (head != nil) || ok && first != 7 {
					t.Errorf("%s after %d rows: FirstPos = %d %v", c.name, len(head)/2, first, ok)
				}
				want, wantOK := uint32(0), false
				if head != nil {
					want, wantOK = 9, true
				}
				if pos, ok := f.PosAt(5); pos != want || ok != wantOK {
					t.Errorf("%s after %d rows: PosAt(5) = %d %v, want %d %v", c.name, len(head)/2, pos, ok, want, wantOK)
				}
			}()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatalf("%s after %d rows: still reading the table after 5 s", c.name, len(head)/2)
			}
		}
	}
}
