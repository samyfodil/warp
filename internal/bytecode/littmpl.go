package bytecode

// Object-literal boilerplate: per literal site, a template image of the object cell as the
// literal's template range leaves it; a range of more than value.DirectProps keys is born in one
// exact-fit cell rather than the plain cell plus an extension cell. The lowering block-copies the
// image over a fresh cell and the VM (SvcNewObjectLit) builds the images; both call this file, so
// the layout they agree on is one function of the bytecode.

import (
	"encoding/binary"
	"math"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// LitTemplateFnBudget bounds one function's template body: a site whose image would end past it gets
// no template, and neither does any later site of the function.
const LitTemplateFnBudget = 64 << 10

// LitTemplateMaxKeys is the longest template range. A range of more than value.DirectProps keys
// is born in one object cell sized to hold exactly its keys (LitCap); past this bound the per-key
// arm appends into extension cells.
const LitTemplateMaxKeys = 16

// litObjEntries is the cell-relative displacement of direct entry 0.
const litObjEntries = mem.CellHeaderSize + value.ObjEntriesOff

// LitCap is the direct-block capacity of the object cell a k-key template range is born in:
// value.DirectProps for k <= DirectProps, else exactly k. Every plain object cell keeps at least
// DirectProps direct slots, which readers that probe a direct entry below DirectProps without a
// bounds check rely on.
func LitCap(k int) int { return max(k, value.DirectProps) }

// LitCapSlack is LitCap with slack spare entries for the keys appended right after the range
// (LitPlan.Slack): max(k + slack, DirectProps).
func LitCapSlack(k, slack int) int { return max(k+slack, value.DirectProps) }

// LitCellTotal is the byte size (header included) of the object cell a k-key range is born in. Its
// body is ObjEntriesOff plus LitCap(k) entries, a multiple of 8, so mem.Alloc of that body returns
// exactly this size and every reader recovers the capacity from the header Size (vm.directCap).
func LitCellTotal(k int) int { return litCellTotalCap(LitCap(k)) }

// litCellTotalCap is the byte size of an object cell of direct capacity cap.
func litCellTotalCap(cap int) int {
	return mem.CellHeaderSize + value.ObjEntriesOff + cap*value.PropEntrySize
}

// LitKey is one OpDefineProp of a template range.
type LitKey struct {
	Name  uint16      // the name constant (OpDefineProp's B)
	PC    int         // the OpDefineProp's byte offset
	Const bool        // the value is a literal the image holds; else the lowering patches it
	Value value.Value // a Const value's image words (a string's payload is resolved by the VM); a dynamic one's placeholder
	SRef  int         // >= 0: the value is string constant SRef (its interned ref fills the payload)
}

// LitPlan is one literal site: its template range and its image's placement in the function's
// template body.
type LitPlan struct {
	PC      int    // byte offset of the OpNewObject
	Reg     uint16 // the literal's register
	Props   int    // the OpNewObject's count of known properties (its B)
	Keys    []LitKey
	IdxLike bool // some key may be an array index: the image sets value.ObjHasIndexedEntry
	Off     int  // byte offset of this site's image in the function's template body (16-aligned)
	N       int  // image bytes: a prefix of the object cell, a multiple of 8
	// Slack is how many keys the code appends to the literal right after its range: the
	// cell holds that many direct entries past the range's keys, unused (zero) at birth.
	Slack int
}

// Cap is the direct capacity of the cell the site's literal is born in: the size class
// value.PlainCap gives a plain birth of max(Props, keys+Slack) properties, so a template birth and an
// OpNewObject birth of one site share a capacity (and so a shape root); past PlainExactMax,
// LitCapSlack(keys, Slack). Either holds every key of the range and its slack.
func (p *LitPlan) Cap() int {
	if n := max(p.Props, len(p.Keys)+p.Slack); n <= value.PlainExactMax {
		return value.PlainCap(n)
	}
	return LitCapSlack(len(p.Keys), p.Slack)
}

// CellTotal is the byte size (header included) of that cell.
func (p *LitPlan) CellTotal() int { return litCellTotalCap(p.Cap()) }

// LitEntryDisp is key i's entry displacement from the object cell ref (equivalently from the start
// of the site's image). Every key of a range is a direct entry: the cell is sized to hold them all.
func LitEntryDisp(i int) int { return litObjEntries + i*value.PropEntrySize }

// litImageLen is the image size of a k-key range born in a cell of capacity cap. A plain cell (cap =
// DirectProps): the prefix that holds the header words and the k entries, rounded up to 16 bytes
// (the lowering zeroes the name words of the unused entries past it). An exact-fit cell: the whole
// cell, its slack entries zero, so the copy is every byte of it: a multiple of 8, not always of 16
// (visa.OpBlockCopy moves an 8-byte tail).
func litImageLen(k, cap int) int {
	if cap <= value.DirectProps {
		return (litObjEntries + k*value.PropEntrySize + 15) &^ 15
	}
	return litCellTotalCap(cap)
}

// litRangeOp admits an instruction into a template range: an op whose register operands are fully
// known here and none of which is the literal's register r, or a method's [[HomeObject]] store into
// r. Anything else ends the range: the list is a whitelist, so an op it does not know can only make
// a range shorter (nothing in the range may observe r). fn is the function an OpMakeClosure names.
func litRangeOp(art *Artifact, op Op, a, b, c, r uint16, fn int) bool {
	switch op {
	case OpLoadConst, OpLoadUndef, OpLoadSmallInt, OpLoadHole, OpMakeFunc, OpNewObject, OpLoadThis,
		OpGetGlobal, OpGetUpval, OpNewArrayRes:
		return a != r // writes A; B/C are constants, indices or counts
	case OpMakeClosure:
		if a == r || fn >= len(art.Funcs) {
			return false
		}
		for _, u := range art.Funcs[fn].Upvalues {
			if u.FromParentLocal && u.Index == r {
				return false // it reads the parent's R[Index]
			}
		}
		return true
	case OpMov, OpNeg, OpNot, OpBitNot, OpToNum, OpTypeof, OpGetBox:
		return a != r && b != r
	case OpGetProp: // C is a name constant
		return a != r && b != r
	case OpAdd, OpSub, OpMul, OpDiv, OpMod, OpPow, OpBitAnd, OpBitOr, OpBitXor, OpShl, OpShr, OpUShr,
		OpEq, OpNeq, OpStrictEq, OpStrictNeq, OpLt, OpLte, OpGt, OpGte, OpGetIndex:
		return a != r && b != r && c != r
	case OpSetHome: // A = the function, B = its home object
		return a != r
	case OpSetFnName: // A = the function, B = the key register, C = a prefix id
		return a != r && b != r
	case OpDefineProp, OpSetProp: // a NESTED literal's key (A = that object, B = a name constant)
		return a != r && c != r
	case OpCall: // reads R[B..B+C+1], writes R[A]
		return a != r && b > r
	case OpNewArray: // reads R[B..B+C), writes R[A]
		return a != r && (c == 0 || b > r)
	}
	return false
}

// litJumpOp reports a bytecode branch (compile.isControlJump's set).
func litJumpOp(op Op) bool {
	switch op {
	case OpJump, OpJumpIfTrue, OpJumpIfFalse, OpJumpIfNotNullish,
		OpJumpIfNotLt, OpJumpIfNotLte, OpJumpIfNotGt, OpJumpIfNotGte, OpJumpIfStrictEq, OpJumpIfStrictNeq:
		return true
	}
	return false
}

// LitTemplatePlans returns function fi's template sites in pc order: for each
// OpNewObject, the straight run of OpDefineProps of its register that no branch target, handler
// target or suspension point interrupts, up to LitTemplateMaxKeys distinct string keys; a run of
// none ({} and the like) is a site too, whose image is the empty cell. A pure function of the
// bytecode: the lowering and the VM both call it.
func LitTemplatePlans(art *Artifact, fi int) []LitPlan {
	fn := art.Funcs[fi]
	body := art.Code[fn.Entry : fn.Entry+fn.Length]
	targets := map[int]bool{}
	hasLit := false
	for pc := 0; pc < len(body); pc += InstrSize {
		op, _, _, _ := DecodeAt(body, pc)
		if op == OpNewObject {
			hasLit = true
		}
		if litJumpOp(op) || op == OpPushHandler {
			targets[TargetAt(body, pc)] = true
		}
	}
	if !hasLit {
		return nil
	}
	var plans []LitPlan
	off := 0
	for pc := 0; pc < len(body); pc += InstrSize {
		op, r, props, _ := DecodeAt(body, pc)
		if op != OpNewObject {
			continue
		}
		p := LitPlan{PC: pc, Reg: r, Props: int(props)}
		seen := map[uint16]bool{}
		q := pc + InstrSize
		for ; q < len(body) && len(p.Keys) < LitTemplateMaxKeys && !targets[q]; q += InstrSize {
			qop, qa, qb, qc := DecodeAt(body, q)
			if qop != OpDefineProp || qa != r {
				if !litRangeOp(art, qop, qa, qb, qc, r, FuncAt(body, q)) {
					break
				}
				continue
			}
			if seen[qb] || qc == r || int(qb) >= len(art.Constants) || !art.Constants[qb].IsStringConst() ||
				int(art.Constants[qb].StringConstIndex()) >= len(art.Strings) {
				break
			}
			name := art.Strings[art.Constants[qb].StringConstIndex()]
			k := LitKey{Name: qb, PC: q, Value: value.Undefined, SRef: -1}
			// A literal value: the instruction right before, inside the range, writes qc with a constant.
			if pp := q - InstrSize; pp > pc {
				if pop, pa, pb, _ := DecodeAt(body, pp); pa == qc {
					switch pop {
					case OpLoadSmallInt:
						k.Const, k.Value = true, value.Value{Kind: value.KindNumber, Payload: math.Float64bits(float64(int16(pb)))}
					case OpLoadUndef:
						k.Const = true
					case OpLoadConst:
						if int(pb) < len(art.Constants) {
							switch kc := art.Constants[pb]; {
							case kc.IsNumber():
								// The lowering's own OpLoadConst bits: an FConst of k.Number(), kind Number.
								k.Const, k.Value = true, value.Value{Kind: value.KindNumber, Payload: math.Float64bits(kc.Number())}
							case kc.IsBool(), kc.Kind == value.KindNull:
								k.Const, k.Value = true, kc
							case kc.IsStringConst():
								k.Const, k.Value, k.SRef = true, value.Value{Kind: value.KindString, Payload: 0}, int(pb)
							}
						}
					}
				}
			}
			if !k.Const && enableLitNumberSlot {
				// A dynamic value's placeholder is the Number 0, so a value the lowering knows is a
				// number patches only its payload (lowerLitTemplateKey); any other value writes both
				// words. The placeholder is a valid non-reference value either way.
				k.Value = value.Value{Kind: value.KindNumber, Payload: 0}
			}
			seen[qb] = true
			p.Keys = append(p.Keys, k)
			// Over-approximate, as the per-key append arm does: every canonical index string starts
			// with a digit.
			if len(name) == 0 || name[0] >= '0' && name[0] <= '9' {
				p.IdxLike = true
			}
		}
		p.Slack = litSlack(art, body, targets, q, r, seen, len(p.Keys))
		p.Off, p.N = off, litImageLen(len(p.Keys), p.Cap())
		if p.Off+p.N > LitTemplateFnBudget {
			break
		}
		off += (p.N + 15) &^ 15 // the next image starts 16-aligned
		plans = append(plans, p)
	}
	return plans
}

// enableLitNumberSlot gates the Number placeholder of a dynamic key's image words (lowerLitTemplateKey
// stores only the payload of a value it knows is a number). Off, the placeholder is undefined and
// every dynamic value stores both words.
var enableLitNumberSlot = true

// SetLitNumberSlotForTest toggles enableLitNumberSlot (ablation / A/B knob). The lowering reads it
// through LitNumberSlot, so the image and the patches always agree.
func SetLitNumberSlotForTest(v bool) (restore func()) {
	old := enableLitNumberSlot
	enableLitNumberSlot = v
	return func() { enableLitNumberSlot = old }
}

// LitNumberSlot reports whether a dynamic key's image words hold the Number placeholder.
func LitNumberSlot() bool { return enableLitNumberSlot }

// enableLitSlack gates LitPlan.Slack. Off, every plan's Slack is 0.
var enableLitSlack = true

// SetLitSlackForTest toggles enableLitSlack (ablation / A/B knob).
func SetLitSlackForTest(v bool) (restore func()) {
	old := enableLitSlack
	enableLitSlack = v
	return func() { enableLitSlack = old }
}

// litSlack counts the keys appended to the literal of register r right after its range:
// from q, the instruction that ended the range, forward inside the same block, it follows the
// registers holding the literal (r and its OpMov copies) and counts each OpSetProp of one of them
// with a string key that is not a range key (keys), not counted yet and that the inline append
// would take (no index-like key, no "length" or "return", no internal name), across a short list of
// ops; anything else ends the count, as do k + slack reaching LitTemplateMaxKeys and a branch or
// handler target. It sizes the cell and nothing else: spare direct entries are unobservable, so the
// count needs no soundness argument.
func litSlack(art *Artifact, body []byte, targets map[int]bool, q int, r uint16, keys map[uint16]bool, k int) int {
	if !enableLitSlack {
		return 0
	}
	alias := map[uint16]bool{r: true}
	seen := map[uint16]bool{}
	slack := 0
	for ; q < len(body) && k+slack < LitTemplateMaxKeys && !targets[q]; q += InstrSize {
		op, a, b, _ := DecodeAt(body, q)
		switch op {
		case OpSetProp: // A = the object, B = the name constant, C = the value; writes no register
			if alias[a] && !keys[b] && !seen[b] && litSlackKey(art, b) {
				seen[b] = true
				slack++
			}
			continue
		case OpMov:
			if alias[b] {
				alias[a] = true
			} else {
				delete(alias, a)
			}
			continue
		case OpLoadConst, OpLoadUndef, OpLoadSmallInt, OpGetGlobal, OpGetUpval, OpGetBox, OpGetProp,
			OpNeg, OpNot, OpBitNot, OpToNum, OpTypeof,
			OpAdd, OpSub, OpMul, OpDiv, OpMod, OpPow, OpBitAnd, OpBitOr, OpBitXor, OpShl, OpShr, OpUShr,
			OpEq, OpNeq, OpStrictEq, OpStrictNeq, OpLt, OpLte, OpGt, OpGte: // write A
			delete(alias, a)
			if len(alias) > 0 {
				continue
			}
		}
		break
	}
	return slack
}

// litSlackKey reports whether name constant c is a key the inline append takes (compile's
// setAppendKeyOK): a string that is not empty, "length" or "return", not an internal name, and does
// not start with a digit.
func litSlackKey(art *Artifact, c uint16) bool {
	if int(c) >= len(art.Constants) || !art.Constants[c].IsStringConst() ||
		int(art.Constants[c].StringConstIndex()) >= len(art.Strings) {
		return false
	}
	name := art.Strings[art.Constants[c].StringConstIndex()]
	return name != "" && name != "length" && name != "return" && name[0] != 0 && (name[0] < '0' || name[0] > '9')
}

// LitTemplateRef is one interned ref an image needs: the u32 at byte Off of the image takes the low
// 32 bits of the resolved payload of constant-pool slot Const (an interned name or string constant).
type LitTemplateRef struct {
	Off   int
	Const uint16
}

// LitTemplateImage returns function fi's template body — every site's image, at its plan's Off —
// with the refs the VM must resolve into it, and the plans. A function with no site returns nil.
func LitTemplateImage(art *Artifact, fi int) (img []byte, refs []LitTemplateRef, plans []LitPlan) {
	plans = LitTemplatePlans(art, fi)
	if len(plans) == 0 {
		return nil, nil, nil
	}
	last := plans[len(plans)-1]
	img = make([]byte, last.Off+last.N)
	put64 := func(at int, v uint64) { binary.LittleEndian.PutUint64(img[at:], v) }
	put32 := func(at int, v uint32) { binary.LittleEndian.PutUint32(img[at:], v) }
	for _, p := range plans {
		b := p.Off
		// The header word: tag, the capacity byte (value.ObjCapExtraByteOff: entries past DirectProps,
		// 0 for a cell of at most DirectProps), size.
		extra := uint64(max(p.Cap()-value.DirectProps, 0))
		put64(b, uint64(value.TagObject)|extra<<(8*value.ObjCapExtraByteOff)|uint64(p.CellTotal())<<32)
		put32(b+mem.CellHeaderSize+value.ObjCountOff, uint32(len(p.Keys)))
		if p.IdxLike {
			put32(b+mem.CellHeaderSize+value.ObjFlagsOff, value.ObjHasIndexedEntry)
		}
		for i, key := range p.Keys {
			at := b + LitEntryDisp(i)
			put64(at+value.PropNameOff, uint64(value.DefaultDataAttrs)<<32)
			refs = append(refs, LitTemplateRef{at + value.PropNameOff, key.Name})
			put64(at+value.PropValueOff, key.Value.Kind)
			put64(at+value.PropValueOff+8, key.Value.Payload)
			if key.SRef >= 0 {
				refs = append(refs, LitTemplateRef{at + value.PropValueOff + 8, uint16(key.SRef)})
			}
		}
	}
	return img, refs, plans
}
