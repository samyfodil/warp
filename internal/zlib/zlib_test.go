package zlib

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"testing"
)

// The golden streams are CPython 3.12's zlib.compressobj(level, DEFLATED, wbits, memLevel,
// strategy).compress(data) + flush() over the system zlib 1.3.
var golden = []struct {
	data                        string
	level, wbits, mem, strategy int
	want                        string
}{
	{"hello", 6, 15, 8, 0, "789ccb48cdc9c95728cf2fca4901001a0b045d"},
	{"hello", 0, 15, 8, 0, "7801010b00f4ff68656c6c6f20776f726c641a0b045d"},
	{"hello", 1, 15, 8, 0, "7801cb48cdc9c95728cf2fca4901001a0b045d"},
	{"hello", 9, 15, 8, 0, "78dacb48cdc9c95728cf2fca4901001a0b045d"},
	{"hello", 6, -15, 8, 0, "cb48cdc9c95728cf2fca490100"},
	{"hello", 6, 31, 8, 0, "1f8b0800000000000003cb48cdc9c95728cf2fca49010085114a0d0b000000"},
	{"hello", 9, 9, 1, 1, "18d3cb48cdc9c95728cf2fca4901001a0b045d"},
	{"hello", 6, 15, 8, 2, "7801cb48cdc9c95728cf2fca4901001a0b045d"},
	{"hello", 6, 15, 8, 3, "7801cb48cdc9c95728cf2fca4901001a0b045d"},
	{"hello", 6, 15, 8, 4, "7801cb48cdc9c95728cf2fca4901001a0b045d"},
	{"empty", 6, 15, 8, 0, "789c030000000001"},
	{"empty", 0, 15, 8, 0, "7801010000ffff00000001"},
	{"empty", 1, 15, 8, 0, "7801030000000001"},
	{"empty", 9, 15, 8, 0, "78da030000000001"},
	{"empty", 6, -15, 8, 0, "0300"},
	{"empty", 6, 31, 8, 0, "1f8b080000000000000303000000000000000000"},
	{"empty", 9, 9, 1, 1, "18d3030000000001"},
	{"empty", 6, 15, 8, 2, "7801030000000001"},
	{"empty", 6, 15, 8, 3, "7801030000000001"},
	{"empty", 6, 15, 8, 4, "7801030000000001"},
	{"runs", 6, 15, 8, 0, "789c4b4c1c05a360140c7790340a46c12818f600000852f9d7"},
	{"runs", 1, 15, 8, 0, "78014b4c1c05a321301a02c33d049246c168088c86c0b00f01000852f9d7"},
	{"runs", 9, 15, 8, 0, "78da4b4c1c05a360140c7790340a46c12818f600000852f9d7"},
	{"runs", 6, -15, 8, 0, "4b4c1c05a360140c7790340a46c12818f60000"},
	{"runs", 6, 31, 8, 0, "1f8b08000000000000034b4c1c05a360140c7790340a46c12818f6000075462f84d0070000"},
	{"runs", 9, 9, 1, 1, "18d34b4c1c05a360140c7790340a46c12818f600000852f9d7"},
	{"runs", 6, 15, 8, 3, "78014b1c05a360140c7b90340a46c12818f600000852f9d7"},
	{"runs", 6, 15, 8, 4, "78014b4c1c05a360140c7790340a46c12818f600000852f9d7"},
	{"text", 6, 15, 8, 0, "789cedcfb90980401400d1567e09de0756a360b0b088982c58bdb18c91f1a413cd2beb75c69dd316391d7b544b9477a9511a9416a543e95106941165429979f831cdeb9adb62c58a152b56ac58b162c58a152b56ac58b162c58a15fb1bfb0008681797"},
	{"text", 1, 15, 8, 0, "7801ed97cb09803010445b4909c6bf588d82874010f112b07acfcea403dff5416433eeee4cca765fe1c9690f399d4768d650be241a698d74467a238391d1c8646436b2188995a2bdeae86557ced9c7fd1497950ee1cf8a20b4b108c2ccda566541a9246c63991aac47042154882024281184b82882908d2dd1f31050e7f52c82f5c81c613d2208d62382603d2208d683f5484bfced89f70208681797"},
	{"text", 9, 15, 8, 0, "78daedcfb90980401400d1567e09de0756a360b0b088982c58bdb18c91f1a413cd2beb75c69dd316391d7b544b9477a9511a9416a543e95106941165429979f831cdeb9adb62c58a152b56ac58b162c58a152b56ac58b162c58a15fb1bfb0008681797"},
	{"text", 6, -15, 8, 0, "edcfb90980401400d1567e09de0756a360b0b088982c58bdb18c91f1a413cd2beb75c69dd316391d7b544b9477a9511a9416a543e95106941165429979f831cdeb9adb62c58a152b56ac58b162c58a152b56ac58b162c58a15fb1bfb00"},
	{"text", 6, 31, 8, 0, "1f8b0800000000000003edcfb90980401400d1567e09de0756a360b0b088982c58bdb18c91f1a413cd2beb75c69dd316391d7b544b9477a9511a9416a543e95106941165429979f831cdeb9adb62c58a152b56ac58b162c58a152b56ac58b162c58a15fb1bfb00dc70b31c5d150000"},
	{"text", 9, 9, 1, 1, "18d3edcfb90980401400d1567e09de0756a360b0b088982c58bdb18c91f1a413cd2beb75c69dd316391d7b544b9477a9511a9416a543e95106941165429979f831cdeb9adb62c58a152b56ac58b162c58a152b56ac58b162c58a15fb1bfb0008681797"},
	{"text", 6, 15, 8, 4, "78012b4f2c2a50a8cac94c52c8c9cc4b5530b05628471531c41031c21031c61031c11031c51031c31031c710b1c010b1c47421164763bada10d3d9a39e1df5eca867473d3bead951cf8e7a76d4b3a39e1df5eca867473d3bead951cf8e7a76d4b3a39e1df5eca867473d4bb6670108681797"},
}

func goldenData(name string) []byte {
	switch name {
	case "hello":
		return []byte("hello world")
	case "runs":
		return append(bytes.Repeat([]byte("a"), 1000), bytes.Repeat([]byte("b"), 1000)...)
	case "text":
		var b bytes.Buffer
		for i := 0; i < 300; i++ {
			b.WriteString("warp zlib line ")
			b.WriteString([]string{"0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12"}[i%13])
			b.WriteString("; ")
		}
		return b.Bytes()
	}
	return nil
}

// deflate compresses data in one call per out-sized chunk of output, then finishes, in a buffer
// off bytes past an 8-byte boundary.
func deflate(t *testing.T, data []byte, level, wbits, mem, strategy, out, off int) ([]byte, *Deflater) {
	t.Helper()
	size, ret := DeflaterSize(level, Deflated, wbits, mem, strategy)
	if ret != OK {
		t.Fatalf("DeflaterSize: %d", ret)
	}
	d := NewDeflater(make([]byte, size+off)[off:], level, Deflated, wbits, mem, strategy)
	var res []byte
	buf := make([]byte, out)
	for {
		nin, nout, ret := d.Deflate(data, buf, Finish)
		data = data[nin:]
		res = append(res, buf[:nout]...)
		if ret == StreamEnd {
			return res, d
		}
		if ret != OK {
			t.Fatalf("Deflate: %d", ret)
		}
	}
}

func inflate(t *testing.T, data []byte, wbits int) ([]byte, int, string) {
	t.Helper()
	size, ret := InflaterSize(wbits)
	if ret != OK {
		t.Fatalf("InflaterSize: %d", ret)
	}
	s := NewInflater(make([]byte, size+3)[3:], wbits)
	var res []byte
	buf := make([]byte, 100)
	for {
		nin, nout, ret := s.Inflate(data, buf, NoFlush)
		data = data[nin:]
		res = append(res, buf[:nout]...)
		if ret != OK || nin == 0 && nout == 0 {
			return res, ret, s.Msg()
		}
	}
}

func TestGolden(t *testing.T) {
	for _, g := range golden {
		data := goldenData(g.data)
		want, _ := hex.DecodeString(g.want)
		if g.wbits > 15 && len(want) > 9 {
			want[9] = osCode // the goldens were taken on Linux; a gzip header names the host's OS
		}
		for _, out := range []int{1, 7, 1 << 16} {
			got, _ := deflate(t, data, g.level, g.wbits, g.mem, g.strategy, out, out%8)
			if !bytes.Equal(got, want) && !(g.level == 0 && out < 1<<16) {
				t.Errorf("%s level=%d wbits=%d out=%d:\n got %x\nwant %x", g.data, g.level, g.wbits, out, got, want)
			}
			back, ret, msg := inflate(t, got, g.wbits)
			if ret != StreamEnd || !bytes.Equal(back, data) {
				t.Errorf("%s level=%d wbits=%d: inflate ret=%d %q", g.data, g.level, g.wbits, ret, msg)
			}
		}
	}
}

func TestInflateErrors(t *testing.T) {
	for _, c := range []struct {
		in    string
		wbits int
		ret   int
		msg   string
	}{
		{"6761726261676521", 15, DataError, "incorrect header check"},
		{"789ccb48cdc9c90700062c0200", 15, DataError, "incorrect data check"},
		{"789c07", 15, DataError, "invalid block type"},
		{"789ccb48", 15, BufError, ""},
		{"789c", 9, DataError, "invalid window size"},
	} {
		in, _ := hex.DecodeString(c.in)
		if _, ret, msg := inflate(t, in, c.wbits); ret != c.ret || msg != c.msg {
			t.Errorf("%s: ret %d %q, want %d %q", c.in, ret, msg, c.ret, c.msg)
		}
	}
}

// TestCopy continues a copy of a stream in the middle and a stream itself, from buffers aligned
// differently, and checks they write the same bytes.
func TestCopy(t *testing.T) {
	data := goldenData("text")
	size, _ := DeflaterSize(6, Deflated, 15, 8, DefaultStrategy)
	d := NewDeflater(make([]byte, size+1)[1:], 6, Deflated, 15, 8, DefaultStrategy)
	buf := make([]byte, 1<<16)
	_, n1, _ := d.Deflate(data[:2000], buf, NoFlush)
	head := append([]byte(nil), buf[:n1]...)
	c := d.CopyTo(make([]byte, size+6)[6:])
	_, n2, ret := d.Deflate(data[2000:], buf, Finish)
	tail := append([]byte(nil), buf[:n2]...)
	_, n3, ret2 := c.Deflate(data[2000:], buf, Finish)
	if ret != StreamEnd || ret2 != StreamEnd || !bytes.Equal(tail, buf[:n3]) {
		t.Fatalf("copy diverged: %d %d", ret, ret2)
	}
	if back, _, _ := inflate(t, append(head, tail...), 15); !bytes.Equal(back, data) {
		t.Fatal("round trip")
	}

	isize, _ := InflaterSize(15)
	s := NewInflater(make([]byte, isize+5)[5:], 15)
	stream := append(head, tail...)
	out := make([]byte, 1000)
	_, m, _ := s.Inflate(stream[:40], out, NoFlush)
	sc := s.CopyTo(make([]byte, isize+2)[2:])
	rest := make([]byte, len(data))
	_, a, _ := s.Inflate(stream[40:], rest, NoFlush)
	restc := make([]byte, len(data))
	_, b, _ := sc.Inflate(stream[40:], restc, NoFlush)
	if !bytes.Equal(rest[:a], restc[:b]) || !bytes.Equal(append(out[:m], rest[:a]...), data) {
		t.Fatal("inflate copy diverged")
	}
}

func TestDeflateMessages(t *testing.T) {
	size, _ := DeflaterSize(6, Deflated, 15, 8, DefaultStrategy)
	d := NewDeflater(make([]byte, size), 6, Deflated, 15, 8, DefaultStrategy)
	buf := make([]byte, 64)
	if _, _, ret := d.Deflate(nil, buf, SyncFlush); ret != OK || d.Msg() != "" {
		t.Fatalf("first flush: %d %q", ret, d.Msg())
	}
	if _, _, ret := d.Deflate(nil, buf, SyncFlush); ret != BufError || d.Msg() != "buffer error" {
		t.Fatalf("second flush: %d %q", ret, d.Msg())
	}
	if _, _, ret := d.Deflate(nil, buf, Trees); ret != StreamError || d.Msg() != "buffer error" {
		t.Fatalf("bad flush: %d %q", ret, d.Msg())
	}
	for _, args := range [][5]int{{10, 8, 15, 8, 0}, {6, 7, 15, 8, 0}, {6, 8, 16 + 8, 8, 0}, {6, 8, 15, 10, 0}, {6, 8, 15, 8, 5}, {6, 8, -16, 8, 0}} {
		if _, ret := DeflaterSize(args[0], args[1], args[2], args[3], args[4]); ret != StreamError {
			t.Errorf("%v accepted", args)
		}
	}
}

// lcgWords is a 304129-byte text of words and numbers an LCG picks, big enough for long hash chains,
// lazy matches, window slides and several blocks.
func lcgWords() []byte {
	words := strings.Fields("the of and to in is that it was for on are as with his they at be this from have or by one had not but what all were when we there can an your which their said if do will each about how up out them then she many some so these would other into has more her two like him see time could no make than first been its who now people my made over did down only way find use may water long little very after words called just where most know")
	var b []byte
	x := uint64(1)
	for i := 0; i < 60000; i++ {
		x = (x*1103515245 + 12345) % (1 << 31)
		if i > 0 {
			b = append(b, ' ')
		}
		b = append(b, words[(x>>16)%uint64(len(words))]...)
		if x%7 == 0 {
			b = append(b, ' ')
			b = strconv.AppendUint(b, x%1000, 10)
		}
	}
	return b
}

// lcgGolden are the first 16 bytes of the SHA-256 of CPython's stream for lcgWords at each level,
// with these window, memory and strategy settings.
var lcgGolden = []struct {
	level, wbits, mem, strategy int
	sha                         string
}{
	{-1, 15, 8, 0, "73c0bfc29f87a4c3ebf22aaf089d01cc"},
	{-1, 10, 3, 0, "d6f7ebef0cd9afb6b2692627cd050eed"},
	{-1, 15, 9, 1, "bdda6b62199c73286c2d8f4ebb71465a"},
	{-1, 15, 8, 3, "ed906629820587b491e97b7e02cd88cc"},
	{-1, 15, 8, 4, "84a6fb1de01df43902be3699939dea4c"},
	{-1, -12, 5, 0, "f0bc7d8a73584a63cfdd6e09aec7cc8c"},
	{0, 15, 8, 0, "8e704cbe263f25bd83c3d4ae3e52f07e"},
	{0, 10, 3, 0, "c5e56d68f14e8260f75d70359533238e"},
	{0, 15, 9, 1, "9c45b0175983cfc91f8aeb0c73065243"},
	{0, 15, 8, 3, "8e704cbe263f25bd83c3d4ae3e52f07e"},
	{0, 15, 8, 4, "8e704cbe263f25bd83c3d4ae3e52f07e"},
	{0, -12, 5, 0, "4349d502c4a58a7820116b83bd7938b6"},
	{1, 15, 8, 0, "9d7be3a7858a7b8cc33b5f67c32f0613"},
	{1, 10, 3, 0, "54d918df42868790915430d5e2884eca"},
	{1, 15, 9, 1, "42c9d1d8dd4da52cd308c5434bf7ec8f"},
	{1, 15, 8, 3, "ed906629820587b491e97b7e02cd88cc"},
	{1, 15, 8, 4, "6920621bd20654e38e8e5ee45e6bf7e4"},
	{1, -12, 5, 0, "1aefcd12cef320b81a34af74fcbb4ba9"},
	{2, 15, 8, 0, "3f3762aeda15b582698b9331a2d9e5e8"},
	{2, 10, 3, 0, "bbb2c1aa4cd31cb7236cc6328ab669d3"},
	{2, 15, 9, 1, "afbe20f3508508c10bc7625235b6ea0a"},
	{2, 15, 8, 3, "ed906629820587b491e97b7e02cd88cc"},
	{2, 15, 8, 4, "7a1024093a4b1f0a03862d72b26de02c"},
	{2, -12, 5, 0, "0a8847daf306d12af25dd0f33c1bc0b1"},
	{3, 15, 8, 0, "8662d15cc9bbe277e950b6384fc2616b"},
	{3, 10, 3, 0, "8a2f6595eba0574a2fb061796b6391da"},
	{3, 15, 9, 1, "40bb8105f2793aa647a3aafdf6a6461f"},
	{3, 15, 8, 3, "ed906629820587b491e97b7e02cd88cc"},
	{3, 15, 8, 4, "e26100a16a7f33b1cdeb928f8f6c1c1e"},
	{3, -12, 5, 0, "32278f3ca9573135d19b820603423cad"},
	{4, 15, 8, 0, "0da9842ae48997cf1a12d5370b50fef8"},
	{4, 10, 3, 0, "fdf30dcdc127efb40e83668ca68fb52c"},
	{4, 15, 9, 1, "89ffed8df6add979259bb477345f33c9"},
	{4, 15, 8, 3, "ed906629820587b491e97b7e02cd88cc"},
	{4, 15, 8, 4, "660375d6dc261fa001972dcccc05f87c"},
	{4, -12, 5, 0, "98e3989ec8095e9dc27fdd3c30646df2"},
	{5, 15, 8, 0, "30efa888caaffa2c20c115ec783deeef"},
	{5, 10, 3, 0, "af964bda336559c0f29672deaa56490f"},
	{5, 15, 9, 1, "b4850944e519a7eb30a8b2fba1fff8bf"},
	{5, 15, 8, 3, "ed906629820587b491e97b7e02cd88cc"},
	{5, 15, 8, 4, "0c1da1e5c5511a4632b35de6c34d56b9"},
	{5, -12, 5, 0, "0aaa44f240dfe41e43fd9fd06a435947"},
	{6, 15, 8, 0, "73c0bfc29f87a4c3ebf22aaf089d01cc"},
	{6, 10, 3, 0, "d6f7ebef0cd9afb6b2692627cd050eed"},
	{6, 15, 9, 1, "bdda6b62199c73286c2d8f4ebb71465a"},
	{6, 15, 8, 3, "ed906629820587b491e97b7e02cd88cc"},
	{6, 15, 8, 4, "84a6fb1de01df43902be3699939dea4c"},
	{6, -12, 5, 0, "f0bc7d8a73584a63cfdd6e09aec7cc8c"},
	{7, 15, 8, 0, "1f38481b751ba1f3eaed860d9df67a07"},
	{7, 10, 3, 0, "29087588df5c5d5e81d246a085242ddf"},
	{7, 15, 9, 1, "44946d2c3215b8a11fd703c55275905f"},
	{7, 15, 8, 3, "ed906629820587b491e97b7e02cd88cc"},
	{7, 15, 8, 4, "d11a9c61fba1f7b51ee80d00fddfd8c6"},
	{7, -12, 5, 0, "f764c4952afbc8ed9fa6b7a7fec68053"},
	{8, 15, 8, 0, "0030c5ae30190677d9b8924947aa3ee2"},
	{8, 10, 3, 0, "29087588df5c5d5e81d246a085242ddf"},
	{8, 15, 9, 1, "e540489cb45b2b3ff6835479fcc99600"},
	{8, 15, 8, 3, "ed906629820587b491e97b7e02cd88cc"},
	{8, 15, 8, 4, "f1d299ca58ae7b26004c088b833eba26"},
	{8, -12, 5, 0, "ccc7af804cfc8e760592bff286c98145"},
	{9, 15, 8, 0, "0030c5ae30190677d9b8924947aa3ee2"},
	{9, 10, 3, 0, "29087588df5c5d5e81d246a085242ddf"},
	{9, 15, 9, 1, "e540489cb45b2b3ff6835479fcc99600"},
	{9, 15, 8, 3, "ed906629820587b491e97b7e02cd88cc"},
	{9, 15, 8, 4, "f1d299ca58ae7b26004c088b833eba26"},
	{9, -12, 5, 0, "ccc7af804cfc8e760592bff286c98145"},
}

func TestGoldenLarge(t *testing.T) {
	data := lcgWords()
	if sum := sha256.Sum256(data); len(data) != 304129 || hex.EncodeToString(sum[:8]) != "847f640257e26743" {
		t.Fatalf("lcgWords: %d bytes %x", len(data), sum[:8])
	}
	for _, g := range lcgGolden {
		got := cpythonCompressobj(t, data, g.level, g.wbits, g.mem, g.strategy)
		if sum := sha256.Sum256(got); hex.EncodeToString(sum[:16]) != g.sha {
			t.Errorf("level=%d wbits=%d mem=%d strategy=%d: sha %x, want %s", g.level, g.wbits, g.mem, g.strategy, sum[:16], g.sha)
		}
	}
}

// cpythonCompressobj is compressobj(...).compress(data) + flush() as CPython runs them: each call
// writes into output blocks of 32 KiB, 64 KiB, 256 KiB, 1 MiB..., which a stored block follows.
func cpythonCompressobj(t *testing.T, data []byte, level, wbits, mem, strategy int) []byte {
	t.Helper()
	size, ret := DeflaterSize(level, Deflated, wbits, mem, strategy)
	if ret != OK {
		t.Fatalf("DeflaterSize: %d", ret)
	}
	d := NewDeflater(make([]byte, size), level, Deflated, wbits, mem, strategy)
	var res []byte
	call := func(in []byte, flush int) {
		for i, sizes := 0, []int{32 << 10, 64 << 10, 256 << 10, 1 << 20}; ; i++ {
			buf := make([]byte, sizes[min(i, len(sizes)-1)])
			nin, nout, _ := d.Deflate(in, buf, flush)
			in = in[nin:]
			res = append(res, buf[:nout]...)
			if nout < len(buf) {
				return
			}
		}
	}
	call(data, NoFlush)
	call(nil, Finish)
	return res
}

// TestInflateChunked inflates streams through every split of input and output sizes, so decoding
// enters and leaves the fast path at every boundary, and checks a match that reaches before the
// stream's start fails as zlib fails.
func TestInflateChunked(t *testing.T) {
	random := make([]byte, 40<<10)
	for i, x := range random {
		random[i] = byte(uint32(i)*2654435761>>13) ^ x
	}
	inputs := map[string][]byte{"words": lcgWords()[:120<<10], "page": benchPage(), "random": random, "runs": goldenData("runs")}
	for name, data := range inputs {
		for _, level := range []int{1, 6, 9} {
			for _, wbits := range []int{15, 31, -15, 9} {
				stream := deflateAll(t, data, level, wbits, nil)
				for _, inStep := range []int{1, 7, 300, 1 << 20} {
					for _, outStep := range []int{1, 257, 258, 4099, 1 << 20} {
						if inStep < 7 && outStep < 258 && len(data) > 20000 {
							continue
						}
						got, ret, msg := inflateSteps(stream, wbits, inStep, outStep)
						if ret != StreamEnd || !bytes.Equal(got, data) {
							t.Fatalf("%s level=%d wbits=%d in=%d out=%d: ret %d %q, %d of %d bytes, equal %v",
								name, level, wbits, inStep, outStep, ret, msg, len(got), len(data), bytes.Equal(got, data))
						}
					}
				}
			}
		}
	}
	data := benchPage()
	stream := deflateAll(t, data, 6, -15, data[:8000])
	for _, inStep := range []int{1, 1 << 20} {
		if _, ret, msg := inflateSteps(stream, -15, inStep, 1<<20); ret != DataError || msg != "invalid distance too far back" {
			t.Errorf("in=%d: ret %d %q, want too far back", inStep, ret, msg)
		}
	}
}

func deflateAll(t *testing.T, data []byte, level, wbits int, dict []byte) []byte {
	t.Helper()
	size, ret := DeflaterSize(level, Deflated, wbits, DefMemLevel, DefaultStrategy)
	if ret != OK {
		t.Fatalf("DeflaterSize: %d", ret)
	}
	d := NewDeflater(make([]byte, size), level, Deflated, wbits, DefMemLevel, DefaultStrategy)
	if dict != nil {
		d.SetDictionary(dict)
	}
	out := make([]byte, len(data)+len(data)/100+1024)
	if _, n, ret := d.Deflate(data, out, Finish); ret != StreamEnd {
		t.Fatalf("Deflate: %d", ret)
	} else {
		return out[:n]
	}
	return nil
}

func inflateSteps(stream []byte, wbits, inStep, outStep int) ([]byte, int, string) {
	size, _ := InflaterSize(wbits)
	s := NewInflater(make([]byte, size), wbits)
	var got []byte
	buf := make([]byte, outStep)
	for {
		in := stream[:min(len(stream), inStep)]
		nin, nout, ret := s.Inflate(in, buf, NoFlush)
		stream = stream[nin:]
		got = append(got, buf[:nout]...)
		if ret != OK {
			return got, ret, s.Msg()
		}
		if nin == 0 && nout == 0 {
			return got, BufError, s.Msg()
		}
	}
}
