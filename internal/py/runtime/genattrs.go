package runtime

import (
	"strings"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// A generator's, coroutine's and async generator's attributes are docs/56 §7.77: __name__ and
// __qualname__ (the code's, until assigned), and the gi_, cr_ or ag_ code, frame, running,
// suspended and delegate (yieldfrom, await). A suspended one's frame is a snapshot of its parked
// registers with no f_back; a running one's is its live frame, which genLive finds.

const (
	pkGenName     = "\x00PyGenName"
	pkGenQualname = "\x00PyGenQualname"
	pkCoroOrigin  = "\x00PyCoroOrigin"
	pkGenCode     = "\x00PyGenCode"
)

// genLive is a running generator's TagGenerator cell and the frame it runs in.
type genLive struct {
	cell, frame mem.Ref
	// ag is the object of an async generator, whose running flag a panic's unwinding clears; else 0.
	ag mem.Ref
}

func genPrefix(kind uint64) string {
	switch kind {
	case model.KCoro:
		return "cr_"
	case model.KAsyncGen:
		return "ag_"
	}
	return "gi_"
}

// genQualname is the generator's __qualname__.
func (r *Runtime) genQualname(g Value) string {
	if v, ok := r.fnProp(g, pkGenQualname); ok {
		return r.m.ReadString(mem.Ref(v.Payload))
	}
	return strings.TrimPrefix(r.fn(r.genFunc(r.genCell(g))).Name, "<module ")
}

// genAttr is attribute name of generator-like g, ok false for a name it does not have.
// genCode is a generator's code: what its function had when called.
func (r *Runtime) genCode(g Value) (Value, error) {
	if c, ok := r.fnProp(g, pkGenCode); ok {
		return c, nil
	}
	return r.codeObject(r.genFunc(r.genCell(g)))
}

func (r *Runtime) genAttr(g Value, name string) (Value, bool, error) {
	cell := r.genCell(g)
	fi := r.genFunc(cell)
	state := r.genState(cell)
	switch name {
	case "__name__":
		if v, ok := r.fnProp(g, pkGenName); ok {
			return v, true, nil
		}
		v, err := r.newStr(r.coName(fi))
		return v, true, err
	case "__qualname__":
		v, err := r.newStr(r.genQualname(g))
		return v, true, err
	}
	p := genPrefix(g.Kind)
	if !strings.HasPrefix(name, p) {
		return Value{}, false, nil
	}
	switch name[len(p):] {
	case "code":
		v, err := r.genCode(g)
		return v, true, err
	case "running":
		return Bool(state == genRunning), true, nil
	case "suspended":
		return Bool(state == genSuspended || state == genSuspendedFrom || state == genSuspendedJump), true, nil
	case "yieldfrom", "await":
		if (name[len(p):] == "yieldfrom") != (g.Kind == model.KGen) {
			return Value{}, false, nil
		}
		if state != genSuspendedFrom {
			return None, true, nil
		}
		code := r.unitOf(fi).art.Code[r.fn(fi).Entry:]
		_, _, b, _ := bytecode.DecodeAt(code, int(r.m.ReadU32(cell, value.GenPcOff))*bytecode.InstrSize)
		return r.get(mem.Ref(r.m.ReadU32(cell, value.GenFrameOff)), int(b)), true, nil
	case "frame":
		v, err := r.genFrame(g, cell, fi, state)
		return v, true, err
	case "origin":
		if g.Kind == model.KCoro {
			v, ok := r.fnProp(g, pkCoroOrigin)
			if !ok {
				v = None
			}
			return v, true, nil
		}
	}
	return Value{}, false, nil
}

// genFrame is gi_frame: None once the generator finished, its live frame while it runs, else a
// snapshot of its parked frame at the line it will resume from (the def line before it starts).
func (r *Runtime) genFrame(g Value, cell mem.Ref, fi int, state uint32) (Value, error) {
	if state == genDone {
		return None, nil
	}
	if state == genRunning {
		for i := len(r.genLive) - 1; i >= 0; i-- {
			if r.genLive[i].cell != cell {
				continue
			}
			for j := range r.frames {
				if r.frames[j].frame == r.genLive[i].frame {
					return r.liveFrame(j)
				}
			}
		}
	}
	regs := mem.Ref(r.m.ReadU32(cell, value.GenFrameOff))
	line, at := r.lineAt(fi, -1), -1
	switch pc := int(r.m.ReadU32(cell, value.GenPcOff)); state {
	case genSuspended:
		line, at = r.lineAt(fi, pc-1), pc-1
	case genSuspendedFrom, genSuspendedJump:
		line, at = r.lineAt(fi, pc), pc
	}
	locals, err := r.newDict()
	if err != nil {
		return Value{}, err
	}
	if err := r.localsInto(locals, fi, regs, -1); err != nil {
		return Value{}, err
	}
	// The generator keeps one frame object, brought up to date here.
	if f := r.get(regs, genFrameSlot(r, fi)); f.Kind != 0 {
		r.setTbAttr(f, "f_lineno", Int(int64(line)))
		r.setTbAttr(f, "f_lasti", lasti(at))
		r.setTbAttr(f, "f_locals", locals)
		return f, nil
	}
	f, err := r.frameObject(fi, line, at, r.fnGlobals(r.get(regs, int(r.fn(fi).NumRegs))), r.fnBuiltins(r.get(regs, int(r.fn(fi).NumRegs))), locals, Value{})
	if err != nil {
		return Value{}, err
	}
	r.set(regs, genFrameSlot(r, fi), f)
	r.setFrameGen(f, g)
	return f, nil
}

// setGenAttr assigns a generator's __name__ or __qualname__; ok false for another name.
func (r *Runtime) setGenAttr(g Value, name string, v Value) (bool, error) {
	key := map[string]string{"__name__": pkGenName, "__qualname__": pkGenQualname}[name]
	if key == "" {
		if _, ok, err := r.genAttr(g, name); ok || err != nil {
			return true, raise("AttributeError", "attribute '%s' of '%s' objects is not writable", name, r.typeName(g))
		}
		return false, nil
	}
	if r.unwrap(v).Kind != value.KindString {
		return true, raise("TypeError", "%s must be set to a string object", name)
	}
	return true, r.setFnProp(g, key, r.unwrap(v))
}

// genStopped drops a generator's genLive entry when its resume returns; threads interleave
// resumes, so it need not be the last.
func (r *Runtime) genStopped(cell, frame mem.Ref) {
	for i := len(r.genLive) - 1; i >= 0; i-- {
		if r.genLive[i].cell == cell && r.genLive[i].frame == frame {
			r.genLive = append(r.genLive[:i], r.genLive[i+1:]...)
			return
		}
	}
}

// recordCoroOrigin is compute_cr_origin: the (filename, lineno, function) of the frames that made
// coroutine g, innermost first, as many as sys.set_coroutine_origin_tracking_depth allows. The top
// frame is the call that binds g's arguments, not one of them.
func (r *Runtime) recordCoroOrigin(g Value) error {
	var rows []Value
	for i := len(r.frames) - 2; i >= 0 && len(rows) < r.coroOriginDepth; i-- {
		f := r.frames[i]
		file, err := r.newStr(r.fileOf(f.fi))
		if err != nil {
			return err
		}
		r.hold(file)
		name, err := r.newStr(r.coName(f.fi))
		if err != nil {
			return err
		}
		r.hold(name)
		row, err := r.newTuple([]Value{file, Int(int64(r.lineAt(f.fi, f.pc))), name})
		if err != nil {
			return err
		}
		r.hold(row)
		rows = append(rows, row)
	}
	t, err := r.newTuple(rows)
	if err != nil {
		return err
	}
	return r.setFnProp(g, pkCoroOrigin, t)
}
