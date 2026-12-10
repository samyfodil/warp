package runtime

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"sync"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/bytecode"
	shared "github.com/samyfodil/warp/internal/vm"
)

// A perfMap names the machine code the VMs of the process install for Linux perf (WithPerfMap):
// /tmp/perf-PID.map, a line per function, "start size name", the name its JavaScript name, source
// and flat function index; /tmp/perf-PID.ops, the same functions' instruction counts by opcode, for a
// census of where machine-code samples go; /tmp/perf-PID.pcs, where each instruction's code starts in
// them, to attribute samples to instructions (perfMapPCs); and /tmp/perf-PID.tier2, the second tier's
// declines and reverts with their reasons.
type perfMap struct {
	mu                                  sync.Mutex
	mapFile, opsFile, pcsFile, tierFile hostos.File
	lines                               map[*bytecode.Artifact][]int32
	buf                                 []byte
	counts                              [256]int32
}

var (
	perfMapOnce sync.Once
	perfMapProc *perfMap // nil when the files could not be created
)

// WithPerfMap has the VM write a perf map of the machine code it installs (perfMap), its files made
// on host h for h's process: the embedder's own, hostos.Real(), for perf to find them.
func WithPerfMap(h *hostos.Host) Option {
	return func(vm *VM) { vm.perfMapHost = h }
}

// openPerfMap creates the process's perf map files on host h, once.
func openPerfMap(h *hostos.Host) *perfMap {
	perfMapOnce.Do(func() {
		pid := h.Proc.Getpid()
		var files [4]hostos.File
		for i, ext := range []string{"map", "ops", "pcs", "tier2"} {
			f, err := h.FS.OpenFile(fmt.Sprintf("/tmp/perf-%d.%s", pid, ext), os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o666)
			if err != nil {
				for _, g := range files[:i] {
					g.Close()
				}
				return
			}
			files[i] = f
		}
		perfMapProc = &perfMap{mapFile: files[0], opsFile: files[1], pcsFile: files[2], tierFile: files[3], lines: map[*bytecode.Artifact][]int32{}}
	})
	return perfMapProc
}

// PerfMapName adds lines, "start size name" each in hex but the name, to the process's perf map on
// host h: code the VMs did not install, such as the executable's own text once a copy of it on huge
// pages has replaced the file's mapping.
func PerfMapName(h *hostos.Host, lines []byte) {
	p := openPerfMap(h)
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.mapFile.Write(lines)
}

// perfMapNote writes the perf map line of flat function idx's code f, at addr for size bytes, its op
// mix and its instructions' code offsets; tier names the code's tier. Files that cannot be created turn
// the map off.
func (vm *VM) perfMapNote(idx int, f *shared.Fn, addr uint64, size int, tier string) {
	p := openPerfMap(vm.perfMapHost)
	if p == nil {
		vm.perfMapHost = nil
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	m := vm.modules[vm.fnMid[idx]]
	fn := &m.art.Funcs[idx-int(m.fnBase)]
	name := fn.Name
	if name == "" {
		name = "<anon>"
	}
	b := p.buf[:0]
	b = strconv.AppendUint(b, addr, 16)
	b = append(b, ' ')
	b = strconv.AppendUint(b, uint64(size), 16)
	b = append(b, " js:"...)
	b = append(b, tier...)
	b = append(b, ':')
	b = append(b, name...)
	b = append(b, ' ')
	b = append(b, m.art.SourceName...)
	if pos, ok := fn.FirstPos(); ok {
		// The first source position, not PosAt(0): a closure's reserved first instruction has none.
		b = append(b, ':')
		b = strconv.AppendInt(b, int64(p.lineOf(m.art, pos)), 10)
	}
	b = append(b, " #"...)
	b = strconv.AppendInt(b, int64(idx), 10)
	b = append(b, '\n')
	p.mapFile.Write(b)

	b = b[:0]
	b = append(b, '#')
	b = strconv.AppendInt(b, int64(idx), 10)
	b = append(b, ' ')
	b = append(b, tier...)
	b = append(b, ' ')
	b = strconv.AppendUint(b, uint64(size), 10)
	body := m.art.Code[fn.Entry : fn.Entry+fn.Length]
	clear(p.counts[:])
	for at := 0; at+bytecode.InstrSize <= len(body); at += bytecode.InstrSize {
		op, _, _, _ := bytecode.DecodeAt(body, at)
		p.counts[byte(op)]++
	}
	for op, c := range p.counts {
		if c > 0 {
			b = append(b, ' ')
			b = append(b, bytecode.Op(op).String()...)
			b = append(b, ':')
			b = strconv.AppendInt(b, int64(c), 10)
		}
	}
	b = append(b, '\n')
	p.opsFile.Write(b)
	p.buf = p.perfMapPCs(b[:0], idx, f, addr, size, tier, fn, body)
}

// perfMapPCs writes the line of /tmp/perf-PID.pcs of flat function idx's code f, at addr for size bytes,
// of proto, whose bytecode is body: "addr size #idx tier kinds", kinds those of async, gen, margs
// (mapped arguments) and eval (an eval body) the function is, joined by commas, or "-"; then
// "off:pc:OP" for each instruction pc, the code from off on being pc's until the next instruction's;
// the baseline code's end as "off:-1:END"; after "cold", the instructions' cold parts the same way
// (Fn.ColdOffs), each up to the next pair's offset in either list; and, after "t2", the second tier's
// bodies' ranges the same way, from Tier2Body. Addresses, sizes and offsets are hex. It returns b.
func (p *perfMap) perfMapPCs(b []byte, idx int, f *shared.Fn, addr uint64, size int, tier string, proto *bytecode.FuncProto, body []byte) []byte {
	b = strconv.AppendUint(b, addr, 16)
	b = append(b, ' ')
	b = strconv.AppendUint(b, uint64(size), 16)
	b = append(b, " #"...)
	b = strconv.AppendInt(b, int64(idx), 10)
	b = append(b, ' ')
	b = append(b, tier...)
	b = append(b, ' ')
	kinds := len(b)
	for _, k := range [...]struct {
		on   bool
		name string
	}{{proto.IsAsync, "async"}, {proto.IsGenerator, "gen"}, {proto.UsesArguments && proto.MappedArgs, "margs"}, {proto.TopLevelEval, "eval"}} {
		if k.on {
			if len(b) > kinds {
				b = append(b, ',')
			}
			b = append(b, k.name...)
		}
	}
	if len(b) == kinds {
		b = append(b, '-')
	}
	op := func(pc int32) string {
		if at := int(pc) * bytecode.InstrSize; at >= 0 && at+bytecode.InstrSize <= len(body) {
			o, _, _, _ := bytecode.DecodeAt(body, at)
			return o.String()
		}
		return "END"
	}
	pair := func(off, pc int32, name string) {
		b = append(b, ' ')
		b = strconv.AppendInt(b, int64(off), 16)
		b = append(b, ':')
		b = strconv.AppendInt(b, int64(pc), 10)
		b = append(b, ':')
		b = append(b, name...)
	}
	for pc, off := range f.Offsets {
		if pc == len(f.Offsets)-1 {
			pair(off, -1, "END")
		} else {
			pair(off, int32(pc), op(int32(pc)))
		}
	}
	if len(f.ColdOffs) > 0 {
		b = append(b, " cold"...)
		for i, off := range f.ColdOffs {
			if pc := f.ColdPCs[i]; pc >= 0 {
				pair(off, pc, op(pc))
			}
		}
	}
	if t := f.Tier2; t != nil {
		b = append(b, " t2"...)
		for i, off := range t.PCOffs {
			pair(off, t.PCs[i], op(t.PCs[i]))
		}
	}
	b = append(b, '\n')
	p.pcsFile.Write(b)
	return b
}

// lineOf is the 1-based line of art's source holding 1-based byte offset pos.
func (p *perfMap) lineOf(art *bytecode.Artifact, pos uint32) int {
	nl, ok := p.lines[art]
	if !ok {
		for i := 0; i < len(art.Source); i++ {
			if art.Source[i] == '\n' {
				nl = append(nl, int32(i))
			}
		}
		p.lines[art] = nl
	}
	i, _ := slices.BinarySearch(nl, int32(pos)-1)
	return i + 1
}

// perfMapTier2 writes a second-tier event of flat function idx, what and why, to /tmp/perf-PID.tier2:
// "#idx name source:line what: why".
func (vm *VM) perfMapTier2(idx int, what, why string) {
	p := openPerfMap(vm.perfMapHost)
	if p == nil {
		vm.perfMapHost = nil
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	m := vm.modules[vm.fnMid[idx]]
	fn := &m.art.Funcs[idx-int(m.fnBase)]
	b := append(p.buf[:0], '#')
	b = strconv.AppendInt(b, int64(idx), 10)
	b = append(b, ' ')
	b = append(b, fn.Name...)
	b = append(b, ' ')
	b = append(b, m.art.SourceName...)
	if pos, ok := fn.PosAt(0); ok {
		b = append(b, ':')
		b = strconv.AppendInt(b, int64(p.lineOf(m.art, pos)), 10)
	}
	b = append(b, ' ')
	b = append(b, what...)
	b = append(b, ": "...)
	b = append(b, why...)
	b = append(b, '\n')
	p.tierFile.Write(b)
	p.buf = b
}
