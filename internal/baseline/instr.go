//go:build arm64 || amd64

package baseline

import "github.com/samyfodil/warp/internal/bytecode"

// InstrTemplate is the template of instruction pc of function fi of art, function self of the VM's
// table, as Link links it on its own (no switch chain, no back-edge check), for code that places it
// at offset at: its kernel jumps join Kernels. covered is CoveredInstrs' answer for the function. It
// is false, recording no kernel jump, for an instruction that hands off. The template is in k's
// buffers until its next one.
func (k *Linker) InstrTemplate(art *bytecode.Artifact, fi, self, pc, at int, covered []bool) (template, bool) {
	fn := &art.Funcs[fi]
	body := art.Code[fn.Entry : fn.Entry+fn.Length]
	propPC, propN, callPC, callN := 0, 0, 0, 0
	if k.at.fn == fn {
		propPC, propN, callPC, callN = k.at.propPC, k.at.propN, k.at.callPC, k.at.callN
	}
	k.at = instrAt{art: art, fn: fn, fi: fi, self: self, body: body, covered: covered, unit: unitOf(art), propPC: propPC, propN: propN,
		callPC: callPC, callN: callN}
	mark := k.tb.KernelsAt(at)
	op, a, b, c := bytecode.DecodeAt(body, pc*bytecode.InstrSize)
	k.fin, k.fbool, k.ftail = 0, false, false
	if !k.instrTemplate(pc, op, a, b, c) {
		k.tb.DropKernels(mark)
		return template{}, false
	}
	return k.t, true
}

// CoveredInstrs is, per instruction of function fi of art, whether a try handler covers it; nil when
// none does.
func (k *Linker) CoveredInstrs(art *bytecode.Artifact, fi int) []bool {
	fn := art.Funcs[fi]
	c := k.coveredInstrs(art.Code[fn.Entry : fn.Entry+fn.Length])
	if c == nil {
		return nil
	}
	return append([]bool(nil), c...)
}

// HandoffTemplate is the template of an instruction with none of its own: an exit to the bytecode
// tier.
func HandoffTemplate() template { return handoff }

// ResetKernels forgets the kernel jumps k holds, for code that places templates of its own
// (InstrTemplate) without a link.
func (k *Linker) ResetKernels() { k.tb.DropKernels(0) }

// FwdReload is the code that loads what instruction f.PC reads from the forward registers there, for
// code that enters it from elsewhere (Linked.FwdIns); it is in k's buffers until k's next template.
func (k *Linker) FwdReload(f FwdIn) ([]byte, bool) {
	t, ok := k.tb.FwdReload(f.Reg, f.Bool)
	return t.Code, ok
}
