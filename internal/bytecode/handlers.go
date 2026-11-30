package bytecode

// A HandlerSite is an installed exception handler: the instruction it continues at and the register
// that receives the exception.
type HandlerSite struct {
	PC  int
	Reg uint16
}

// HandlerMap is a function's handler stack at each instruction, which structured try blocks make the
// same on every path that reaches it.
type HandlerMap struct {
	at    []int32
	nodes []handlerNode
}

type handlerNode struct {
	parent int32
	site   HandlerSite
}

// HandlerStacks is the handler stack words' instructions run with, or nil when the function installs
// none or two paths reach an instruction with different stacks, or a pop finds none.
func HandlerStacks(words []uint64) *HandlerMap {
	m := &HandlerMap{at: make([]int32, len(words)), nodes: []handlerNode{{parent: -1}}}
	pushes := false
	for pc, w := range words {
		m.at[pc] = -1
		if WordOp(w) == OpPushHandler {
			pushes = true
		}
	}
	if !pushes {
		return nil
	}
	intern := map[handlerNode]int32{}
	type item struct {
		pc    int
		stack int32
	}
	work := []item{{0, 0}}
	for len(work) > 0 {
		it := work[len(work)-1]
		work = work[:len(work)-1]
		if it.pc >= len(words) {
			continue
		}
		if m.at[it.pc] >= 0 {
			if m.at[it.pc] != it.stack {
				return nil
			}
			continue
		}
		m.at[it.pc] = it.stack
		w := words[it.pc]
		op := WordOp(w)
		next := item{it.pc + 1, it.stack}
		switch {
		case op == OpReturn, op == OpThrow, op == OpPyRaise, op == OpPyAssertFail:
		case op == OpJump:
			work = append(work, item{WordTarget(w), it.stack})
		case op == OpPushHandler:
			n := handlerNode{it.stack, HandlerSite{WordTarget(w), uint16(w >> 32)}}
			id, ok := intern[n]
			if !ok {
				id = int32(len(m.nodes))
				m.nodes = append(m.nodes, n)
				intern[n] = id
			}
			work = append(work, item{WordTarget(w), it.stack}, item{it.pc + 1, id})
		case op == OpPopHandler:
			if it.stack == 0 {
				return nil
			}
			work = append(work, item{it.pc + 1, m.nodes[it.stack].parent})
		case op.HasTarget():
			work = append(work, item{WordTarget(w), it.stack}, next)
		default:
			work = append(work, next)
		}
	}
	return m
}

// Same reports whether instructions a and b run with the same handler stack.
func (m *HandlerMap) Same(a, b int) bool {
	return a >= 0 && b >= 0 && a < len(m.at) && b < len(m.at) && m.at[a] >= 0 && m.at[a] == m.at[b]
}

// Stack appends the handlers installed at instruction pc to dst, the outermost first.
func (m *HandlerMap) Stack(dst []HandlerSite, pc int) []HandlerSite {
	if pc < 0 || pc >= len(m.at) || m.at[pc] < 0 {
		return dst
	}
	n := len(dst)
	for id := m.at[pc]; id > 0; id = m.nodes[id].parent {
		dst = append(dst, m.nodes[id].site)
	}
	for i, j := n, len(dst)-1; i < j; i, j = i+1, j-1 {
		dst[i], dst[j] = dst[j], dst[i]
	}
	return dst
}
