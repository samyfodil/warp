#include "textflag.h"
#include "funcdata.h"
#include "go_asm.h"

// The hand-written kernels (hand.go). Entered by a template's jump with DI the window, SI the arena,
// DX the constant pool, CX the packed operands (jitcore.Ops) and R11 the return address; the
// handoff is the HandoffLen bytes before it. They use AX, BX (callNative saves it), CX, R8-R10, R12, R13 and
// X0-X2, and keep R14 (g) and the frame registers. A result is left in AX.

TEXT ·handEntries(SB), NOSPLIT, $0-8
	MOVQ t+0(FP), DI
	LEAQ ·handArith(SB), AX
	MOVQ AX, 0(DI)
	LEAQ ·handCompare(SB), AX
	MOVQ AX, 8(DI)
	LEAQ ·handTruthy(SB), AX
	MOVQ AX, 16(DI)
	LEAQ ·handStrictEq(SB), AX
	MOVQ AX, 24(DI)
	LEAQ ·handGetBox(SB), AX
	MOVQ AX, 32(DI)
	LEAQ ·handSetBox(SB), AX
	MOVQ AX, 40(DI)
	LEAQ ·handGetUpval(SB), AX
	MOVQ AX, 48(DI)
	LEAQ ·handSetUpval(SB), AX
	MOVQ AX, 56(DI)
	LEAQ ·handBoxLocal(SB), AX
	MOVQ AX, 64(DI)
	LEAQ ·handBitwise(SB), AX
	MOVQ AX, 72(DI)
	LEAQ ·handGetProp(SB), AX
	MOVQ AX, 80(DI)
	LEAQ ·handCall(SB), AX
	MOVQ AX, 88(DI)
	LEAQ ·handDefineProp(SB), AX
	MOVQ AX, 96(DI)
	LEAQ ·handGetGlobal(SB), AX
	MOVQ AX, 104(DI)
	LEAQ ·handNewObject(SB), AX
	MOVQ AX, 112(DI)
	LEAQ ·handGetIndex(SB), AX
	MOVQ AX, 120(DI)
	LEAQ ·handSetProp(SB), AX
	MOVQ AX, 128(DI)
	LEAQ ·handMakeFunc(SB), AX
	MOVQ AX, 136(DI)
	LEAQ ·handSetIndex(SB), AX
	MOVQ AX, 144(DI)
	LEAQ ·handSetGlobal(SB), AX
	MOVQ AX, 152(DI)
	LEAQ ·handStrCharCodeAt(SB), AX
	MOVQ AX, 160(DI)
	LEAQ ·handPushHandler(SB), AX
	MOVQ AX, 168(DI)
	LEAQ ·handPopHandler(SB), AX
	MOVQ AX, 176(DI)
	LEAQ ·handInstanceof(SB), AX
	MOVQ AX, 184(DI)
	LEAQ ·handMapGet(SB), AX
	MOVQ AX, 192(DI)
	LEAQ ·handMapHas(SB), AX
	MOVQ AX, 200(DI)
	LEAQ ·handMapSet(SB), AX
	MOVQ AX, 208(DI)
	LEAQ ·handSetHas(SB), AX
	MOVQ AX, 216(DI)
	LEAQ ·handWeakMapGet(SB), AX
	MOVQ AX, 224(DI)
	LEAQ ·handWeakMapHas(SB), AX
	MOVQ AX, 232(DI)
	LEAQ ·handWeakMapSet(SB), AX
	MOVQ AX, 240(DI)
	LEAQ ·handMapDelete(SB), AX
	MOVQ AX, 248(DI)
	LEAQ ·handSetAdd(SB), AX
	MOVQ AX, 256(DI)
	LEAQ ·handContGet(SB), AX
	MOVQ AX, 264(DI)
	LEAQ ·handContSet(SB), AX
	MOVQ AX, 272(DI)
	LEAQ ·handIsArray(SB), AX
	MOVQ AX, 280(DI)
	LEAQ ·handClz32(SB), AX
	MOVQ AX, 288(DI)
	LEAQ ·handToLowerCase(SB), AX
	MOVQ AX, 296(DI)
	LEAQ ·handStartsWith(SB), AX
	MOVQ AX, 304(DI)
	LEAQ ·handEndsWith(SB), AX
	MOVQ AX, 312(DI)
	LEAQ ·handIncludes(SB), AX
	MOVQ AX, 320(DI)
	LEAQ ·handNewArray(SB), AX
	MOVQ AX, 328(DI)
	LEAQ ·handConstruct(SB), AX
	MOVQ AX, 336(DI)
	LEAQ ·handMapNew(SB), AX
	MOVQ AX, 344(DI)
	LEAQ ·handSetNew(SB), AX
	MOVQ AX, 352(DI)
	LEAQ ·handFuncIs(SB), AX
	MOVQ AX, 360(DI)
	LEAQ ·handArrayPlainLen(SB), AX
	MOVQ AX, 368(DI)
	LEAQ ·handForOfGuard(SB), AX
	MOVQ AX, 376(DI)
	LEAQ ·handArrayMethodGuard(SB), AX
	MOVQ AX, 384(DI)
	LEAQ ·handPromiseThen(SB), AX
	MOVQ AX, 392(DI)
	LEAQ ·handFuncCall(SB), AX
	MOVQ AX, 400(DI)
	LEAQ ·handFuncApply(SB), AX
	MOVQ AX, 408(DI)
	LEAQ ·handReflectApply(SB), AX
	MOVQ AX, 416(DI)
	LEAQ ·handArrayPush(SB), AX
	MOVQ AX, 424(DI)
	LEAQ ·handSetCtx(SB), AX
	MOVQ AX, 432(DI)
	LEAQ ·handNewCtx(SB), AX
	MOVQ AX, 440(DI)
	LEAQ ·handCopyCtx(SB), AX
	MOVQ AX, 448(DI)
	LEAQ ·handBoolean(SB), AX
	MOVQ AX, 456(DI)
	LEAQ ·handGetPrototypeOf(SB), AX
	MOVQ AX, 464(DI)
	LEAQ ·handObjectCall(SB), AX
	MOVQ AX, 472(DI)
	LEAQ ·handIn(SB), AX
	MOVQ AX, 480(DI)
	LEAQ ·handIndexOf(SB), AX
	MOVQ AX, 488(DI)
	LEAQ ·handSetClear(SB), AX
	MOVQ AX, 496(DI)
	LEAQ ·handMapClear(SB), AX
	MOVQ AX, 504(DI)
	LEAQ ·handSetDelete(SB), AX
	MOVQ AX, 512(DI)
	LEAQ ·handHasOwnProperty(SB), AX
	MOVQ AX, 520(DI)
	LEAQ ·handObjectHasOwn(SB), AX
	MOVQ AX, 528(DI)
	LEAQ ·handWeakMapNew(SB), AX
	MOVQ AX, 536(DI)
	LEAQ ·handWeakSetNew(SB), AX
	MOVQ AX, 544(DI)
	LEAQ ·handForOfClose(SB), AX
	MOVQ AX, 552(DI)
	LEAQ ·handSetHome(SB), AX
	MOVQ AX, 560(DI)
	LEAQ ·handAppendElem(SB), AX
	MOVQ AX, 568(DI)
	LEAQ ·handObjSpread(SB), AX
	MOVQ AX, 576(DI)
	LEAQ ·handConcatTemplate(SB), AX
	MOVQ AX, 584(DI)
	LEAQ ·handTASet(SB), AX
	MOVQ AX, 592(DI)
	LEAQ ·handEncodeInto(SB), AX
	MOVQ AX, 600(DI)
	LEAQ ·handValidateFunction(SB), AX
	MOVQ AX, 608(DI)
	LEAQ ·handIterNext(SB), AX
	MOVQ AX, 616(DI)
	LEAQ ·handEncode(SB), AX
	MOVQ AX, 624(DI)
	LEAQ ·handU8New(SB), AX
	MOVQ AX, 632(DI)
	LEAQ ·handArrayIncludes(SB), AX
	MOVQ AX, 640(DI)
	LEAQ ·handGetIter(SB), AX
	MOVQ AX, 648(DI)
	LEAQ ·handTraceSync(SB), AX
	MOVQ AX, 656(DI)
	LEAQ ·handContExchange(SB), AX
	MOVQ AX, 664(DI)
	LEAQ ·handRealmBack(SB), AX
	MOVQ AX, 672(DI)
	LEAQ ·handStringCall(SB), AX
	MOVQ AX, 680(DI)
	LEAQ ·handStrCall(SB), AX
	MOVQ AX, 688(DI)
	LEAQ ·handArrayCtor(SB), AX
	MOVQ AX, 696(DI)
	LEAQ ·handSuperCall(SB), AX
	MOVQ AX, 704(DI)
	LEAQ ·handAppendSpread(SB), AX
	MOVQ AX, 712(DI)
	LEAQ ·handIterStep(SB), AX
	MOVQ AX, 720(DI)
	LEAQ ·handIterClose(SB), AX
	MOVQ AX, 728(DI)
	LEAQ ·handMapFor(SB), AX
	MOVQ AX, 736(DI)
	LEAQ ·handIterToArray(SB), AX
	MOVQ AX, 744(DI)
	LEAQ ·handSetForEach(SB), AX
	MOVQ AX, 752(DI)
	LEAQ ·handMapForEach(SB), AX
	MOVQ AX, 760(DI)
	LEAQ ·handIsInteger(SB), AX
	MOVQ AX, 768(DI)
	LEAQ ·handStrValueOf(SB), AX
	MOVQ AX, 776(DI)
	LEAQ ·handStrSlice(SB), AX
	MOVQ AX, 784(DI)
	LEAQ ·handStrSubstring(SB), AX
	MOVQ AX, 792(DI)
	LEAQ ·handNumToString(SB), AX
	MOVQ AX, 800(DI)
	LEAQ ·handStrTrim(SB), AX
	MOVQ AX, 808(DI)
	LEAQ ·handStrTrimStart(SB), AX
	MOVQ AX, 816(DI)
	LEAQ ·handStrTrimEnd(SB), AX
	MOVQ AX, 824(DI)
	LEAQ ·handObjectKeys(SB), AX
	MOVQ AX, 832(DI)
	LEAQ ·handParseInt(SB), AX
	MOVQ AX, 840(DI)
	LEAQ ·handArrayJoin(SB), AX
	MOVQ AX, 848(DI)
	LEAQ ·handPromiseCatch(SB), AX
	MOVQ AX, 856(DI)
	LEAQ ·handPromiseResolve(SB), AX
	MOVQ AX, 864(DI)
	LEAQ ·handEncodeURIComponent(SB), AX
	MOVQ AX, 872(DI)
	LEAQ ·handLastIndexOf(SB), AX
	MOVQ AX, 880(DI)
	LEAQ ·handStrToUpper(SB), AX
	MOVQ AX, 888(DI)
	LEAQ ·handBoxLocals(SB), AX
	MOVQ AX, 896(DI)
	LEAQ ·handFieldBits(SB), AX
	MOVQ AX, 904(DI)
	LEAQ ·handStreamStarted(SB), AX
	MOVQ AX, 912(DI)
	LEAQ ·handWritableStarted(SB), AX
	MOVQ AX, 920(DI)
	LEAQ ·handSinkWrote(SB), AX
	MOVQ AX, 928(DI)
	LEAQ ·handPromiseCtor(SB), AX
	MOVQ AX, 936(DI)
	LEAQ ·handPromiseFinally(SB), AX
	MOVQ AX, 944(DI)
	LEAQ ·handSlotGet(SB), AX
	MOVQ AX, 952(DI)
	LEAQ ·handSlotSet(SB), AX
	MOVQ AX, 960(DI)
	LEAQ ·handQueueCallback(SB), AX
	MOVQ AX, 968(DI)
	LEAQ ·handPipeRead(SB), AX
	MOVQ AX, 976(DI)
	LEAQ ·handQueueJob(SB), AX
	MOVQ AX, 984(DI)
	LEAQ ·handSinkClosed(SB), AX
	MOVQ AX, 992(DI)
	LEAQ ·handIsInstance(SB), AX
	MOVQ AX, 1000(DI)
	LEAQ ·handGetLength(SB), AX
	MOVQ AX, 1008(DI)
	LEAQ ·handMapSize(SB), AX
	MOVQ AX, 1016(DI)
	LEAQ ·handSetSize(SB), AX
	MOVQ AX, 1024(DI)
	LEAQ ·handSetProtoObj(SB), AX
	MOVQ AX, 1032(DI)
	LEAQ ·handGetPrivate(SB), AX
	MOVQ AX, 1040(DI)
	LEAQ ·handSetPrivate(SB), AX
	MOVQ AX, 1048(DI)
	LEAQ ·handFieldGetter(SB), AX
	MOVQ AX, 1056(DI)
	LEAQ ·handFieldRead(SB), AX
	MOVQ AX, 1064(DI)
	LEAQ ·handClosureUpvalBox(SB), AX
	MOVQ AX, 1072(DI)
	LEAQ ·handListAppend(SB), AX
	MOVQ AX, 1080(DI)
	LEAQ ·handPyNewInstance(SB), AX
	MOVQ AX, 1088(DI)
	LEAQ ·handPyStrLower(SB), AX
	MOVQ AX, 1096(DI)
	LEAQ ·handPyStrUpper(SB), AX
	MOVQ AX, 1104(DI)
	LEAQ ·handSiteMiss(SB), AX
	MOVQ AX, 1112(DI)
	LEAQ ·handAddPrivate(SB), AX
	MOVQ AX, 1120(DI)
	LEAQ ·handHasPrivate(SB), AX
	MOVQ AX, 1128(DI)
	LEAQ ·handGetPrivateMethod(SB), AX
	MOVQ AX, 1136(DI)
	LEAQ ·handNewRegExp(SB), AX
	MOVQ AX, 1144(DI)
	LEAQ ·handDeleteIndex(SB), AX
	MOVQ AX, 1152(DI)
	LEAQ ·handToString(SB), AX
	MOVQ AX, 1160(DI)
	LEAQ ·handAsyncEnd(SB), AX
	MOVQ AX, 1168(DI)
	LEAQ ·handCallSpread(SB), AX
	MOVQ AX, 1176(DI)
	LEAQ ·handSuperCallSpread(SB), AX
	MOVQ AX, 1184(DI)
	LEAQ ·handPow(SB), AX
	MOVQ AX, 1192(DI)
	LEAQ ·handGenEnd(SB), AX
	MOVQ AX, 1200(DI)
	LEAQ ·handGenNext(SB), AX
	MOVQ AX, 1208(DI)
	LEAQ ·handYieldStarResume(SB), AX
	MOVQ AX, 1216(DI)
	LEAQ ·handPyGenResume(SB), AX
	MOVQ AX, 1224(DI)
	LEAQ ·handPyPackArgs(SB), AX
	MOVQ AX, 1232(DI)
	LEAQ ·handPyCountedSwap(SB), AX
	MOVQ AX, 1240(DI)
	LEAQ ·handPyIncRef(SB), AX
	MOVQ AX, 1248(DI)
	LEAQ ·handPyAlloc(SB), AX
	MOVQ AX, 1256(DI)
	LEAQ ·handPyAliveRange(SB), AX
	MOVQ AX, 1264(DI)
	LEAQ ·handPyFillElems(SB), AX
	MOVQ AX, 1272(DI)
	LEAQ ·handPyDeathAlive(SB), AX
	MOVQ AX, 1280(DI)
	LEAQ ·handPyDeathRelease(SB), AX
	MOVQ AX, 1288(DI)
	LEAQ ·handGetIC(SB), AX
	MOVQ AX, 1296(DI)
	LEAQ ·handSetIC(SB), AX
	MOVQ AX, 1304(DI)
	RET

// SLOTS leaves slot a's displacement in R10, b's in R8 and c's in R9.
#define SLOTS \
	MOVQ CX, R10; \
	ANDQ $0xFFFF, R10; \
	SHLQ $4, R10; \
	MOVQ CX, R8; \
	SHRQ $16, R8; \
	ANDQ $0xFFFF, R8; \
	SHLQ $4, R8; \
	MOVQ CX, R9; \
	SHRQ $32, R9; \
	ANDQ $0xFFFF, R9; \
	SHLQ $4, R9

// SLOTA leaves slot a's displacement in R10.
#define SLOTA \
	MOVQ CX, R10; \
	ANDQ $0xFFFF, R10; \
	SHLQ $4, R10

#define HANDOFF \
	SUBQ $const_hkHandoffLen, R11; \
	JMP  R11

// REFILL is where a bump that missed asks labRefill to move the allocation buffer on, and bumps
// again from again when it did; the code past it is the miss's.
#define REFILL(again) \
	CALL ·labRefill(SB); \
	JEQ  again

// REMEMBER is mem.Barrier of the cell whose ref is in ref (docs/95): an old cell not yet remembered
// goes in the remembered set, and the code goes on; with no room in the set's buffer it goes to full,
// normally handoff, where Go's barrier grows the buffer. t is scratch.
#define REMEMBER(ref, t, full) \
	TESTB $const_hkOld, const_hkGCFlags(SI)(ref*1); \
	JEQ  9(PC); \
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(ref*1); \
	JNE  7(PC); \
	REMPUSH(ref, t, full)

// REMPUSH is REMEMBER of a cell the caller found old and not remembered.
#define REMPUSH(ref, t, full) \
	MOVL const_hkRemSet(SI), t; \
	CMPL t, const_hkRemSet+4(SI); \
	JCC  full; \
	MOVL ref, (SI)(t*1); \
	ADDL $4, const_hkRemSet(SI); \
	ORB  $const_hkRemembered, const_hkGCFlags(SI)(ref*1)

// PRIMSTR leaves in AX the interned string the realm holds for the undefined, null or Boolean at
// (DI)(slot*1), and hands off for any other kind or while the block is unpublished. It uses BX and R12
// and the label pstr.
#define PRIMSTR(slot) \
	MOVQ (DI)(slot*1), AX; \
	XORL BX, BX; \
	CMPQ AX, $const_hkKindUndef; \
	JEQ  pstr; \
	INCL BX; \
	CMPQ AX, $const_hkKindNull; \
	JEQ  pstr; \
	CMPQ AX, $const_hkKindBool; \
	JNE  handoff; \
	MOVL $const_hkPrimFalse, BX; \
	CMPQ 8(DI)(slot*1), $0; \
	JEQ  pstr; \
	INCL BX; \
pstr: \
	MOVL const_hkRealmProtos(SI), R12; \
	TESTL R12, R12; \
	JEQ  handoff; \
	ADDQ SI, R12; \
	MOVL const_hkPrimStr(R12)(BX*4), AX; \
	TESTL AX, AX; \
	JEQ  handoff

// REALMSWAP stores the running realm's header words in its realm table entry from and loads the
// header words of entry to (hkRealmTab's order, HdrPromiseProto with the stored word), through tmp.
#define REALMSWAP(from, to, tmp) \
	MOVQ const_hkObjectProto(SI), tmp; \
	MOVQ tmp, 0(from); \
	MOVQ const_hkArrayProto(SI), tmp; \
	MOVQ tmp, 8(from); \
	MOVQ const_hkFunctionProto(SI), tmp; \
	MOVQ tmp, 16(from); \
	MOVQ const_hkLegacyCallerAcc(SI), tmp; \
	MOVQ tmp, 24(from); \
	MOVQ const_hkLegacyArgsAcc(SI), tmp; \
	MOVQ tmp, 32(from); \
	MOVQ const_hkGlobalVal(SI), tmp; \
	MOVQ tmp, 40(from); \
	MOVQ const_hkRealmProtos(SI), tmp; \
	MOVQ tmp, 48(from); \
	MOVL const_hkPromiseProto(SI), tmp; \
	SHLQ $32, tmp; \
	ORQ  $1, tmp; \
	MOVQ tmp, const_hkRealmTabValid(from); \
	MOVQ 0(to), tmp; \
	MOVQ tmp, const_hkObjectProto(SI); \
	MOVQ 8(to), tmp; \
	MOVQ tmp, const_hkArrayProto(SI); \
	MOVQ 16(to), tmp; \
	MOVQ tmp, const_hkFunctionProto(SI); \
	MOVQ 24(to), tmp; \
	MOVQ tmp, const_hkLegacyCallerAcc(SI); \
	MOVQ 32(to), tmp; \
	MOVQ tmp, const_hkLegacyArgsAcc(SI); \
	MOVQ 40(to), tmp; \
	MOVQ tmp, const_hkGlobalVal(SI); \
	MOVQ 48(to), tmp; \
	MOVQ tmp, const_hkRealmProtos(SI); \
	MOVQ const_hkRealmTabValid(to), tmp; \
	SHRQ $32, tmp; \
	MOVL tmp, const_hkPromiseProto(SI)

// SHROOT leaves in s the root of the plain capacity of obj's cell from the sweep-gen mirror cell
// (value.MirrorPlainRootsOff), whose roots are the first realm's Object.prototype's: it goes to shnone
// for none, a root of another prototype than obj's, a capacity past PlainExactMax, or no cell yet. t
// is scratch.
#define SHROOT(obj, s, t) \
	MOVL const_hkCellSize(SI)(obj*1), t; \
	SUBL $const_hkEntriesStart, t; \
	MOVL $0xAAAAAAAB, s; \
	IMULQ t, s; \
	SHRQ $36, s; \
	CMPL s, $const_hkPlainExactMax; \
	JHI  shnone; \
	MOVL const_hkSweepMirror(SI), t; \
	TESTL t, t; \
	JEQ  shnone; \
	LEAQ (t)(s*4), t; \
	MOVL const_hkMirrorRoots(SI)(t*1), s; \
	TESTL s, s; \
	JEQ  shnone; \
	MOVL const_hkShapeProto(SI)(s*1), t; \
	CMPL t, const_hkObjProto(SI)(obj*1); \
	JNE  shnone

// SHAPESTEP is an append's shape step (docs/45): the shape an object takes when it gains the entry
// key of the attributes attrs (attrsHi their term of the table's hash, edge what its edge adds to the
// flags but a symbol key's bit: hkDataAttrs, hkDataAttrsHi and hkDataEdge for a data entry), left in
// hkScratch2: its shape's transition for the entry, the one child or the table's way; for an
// unshaped, empty, plain object with the realm's Object.prototype, the realm's root of its capacity
// (SHROOT). An unshaped object otherwise stays so (0). A closed shape (value.ShapeClosed) demotes the
// object, as the bytecode tier's append would. A transition not made yet is made here (SHAPEMAKE)
// when the shape has the object's count; SHAPEMAKE's refusals hand off, and the bytecode tier's
// append makes it. A shape that holds key goes to held: handoff, or shnone for a caller that scans
// for the key. obj is the object's ref, cnt its count; s, t, i and w are scratch.
#define SHAPESTEP(obj, key, cnt, s, t, i, w, attrs, attrsHi, edge, held) \
	MOVL const_hkObjShape(SI)(obj*1), s; \
	TESTL s, s; \
	JNE  shstep; \
	TESTQ cnt, cnt; \
	JNE  shnone; \
	CMPL const_hkObjectRoot(SI), $0; \
	JEQ  shnone; \
	CMPL const_hkObjInt(SI)(obj*1), $0; \
	JNE  shnone; \
	TESTL $const_hkUnshapedFlags, const_hkObjFlags(SI)(obj*1); \
	JNE  shnone; \
	MOVL const_hkObjProto(SI)(obj*1), t; \
	CMPL t, const_hkObjectProto(SI); \
	JNE  shnone; \
	SHROOT(obj, s, t); \
shstep: \
	MOVL const_hkShapeTrans(SI)(s*1), t; \
	TESTL t, t; \
	JEQ  shmiss; \
	CMPB (SI)(t*1), $const_hkTagShape; \
	JNE  shtable; \
	CMPL const_hkShapeKey(SI)(t*1), key; \
	JNE  shmiss; \
	CMPL const_hkShapeAttrs(SI)(t*1), $attrs; \
	JNE  shmiss; \
	JMP  shdone; \
shtable: \
	MOVL const_hkSTCap(SI)(t*1), s; \
	DECL s; \
	MOVL key, i; \
	XORL $attrsHi, i; \
	MOVL $0x9E3779B1, w; \
	IMULL w, i; \
	SHRL $7, i; \
	ANDL s, i; \
shprobe: \
	MOVL i, w; \
	SHLL $4, w; \
	ADDL t, w; \
	CMPL const_hkSTEntries(SI)(w*1), $0; \
	JEQ  shmiss; \
	CMPL const_hkSTEntries(SI)(w*1), key; \
	JNE  shnext; \
	CMPL (const_hkSTEntries+4)(SI)(w*1), $attrs; \
	JEQ  shhit; \
shnext: \
	INCL i; \
	ANDL s, i; \
	JMP  shprobe; \
shmiss: \
	MOVL const_hkObjShape(SI)(obj*1), s; \
	TESTL s, s; \
	JNE  shclosed; \
	SHROOT(obj, s, t); \
shclosed: \
	TESTL $const_hkShapeClosed, const_hkShapeFlags(SI)(s*1); \
	JNE  shnone; \
	CMPL const_hkShapeNProps(SI)(s*1), cnt; \
	JNE  handoff; \
	SHAPEMAKE(key, s, t, i, w, const_hkScratch2, attrs, attrsHi, edge, held, handoff, shdone); \
shhit: \
	MOVL (const_hkSTEntries+8)(SI)(w*1), t; \
	JMP  shdone; \
shnone: \
	XORL t, t; \
shdone: \
	MOVQ t, const_hkScratch2(SI)

// SHAPEFIND leaves in t the transition shape s (a ref, kept) has for the entry key of the attributes
// attrs and goes to found, or goes to miss for none yet: its one child, or its table's way. i and w
// are scratch.
#define SHAPEFIND(key, s, t, i, w, attrs, attrsHi, miss, found) \
	MOVL const_hkShapeTrans(SI)(s*1), t; \
	TESTL t, t; \
	JEQ  miss; \
	CMPB (SI)(t*1), $const_hkTagShape; \
	JNE  sftable; \
	CMPL const_hkShapeKey(SI)(t*1), key; \
	JNE  miss; \
	CMPL const_hkShapeAttrs(SI)(t*1), $attrs; \
	JNE  miss; \
	JMP  found; \
sftable: \
	MOVL key, i; \
	XORL $attrsHi, i; \
	MOVL $0x9E3779B1, w; \
	IMULL w, i; \
	SHRL $7, i; \
sfprobe: \
	MOVL const_hkSTCap(SI)(t*1), w; \
	DECL w; \
	ANDL w, i; \
	MOVL i, w; \
	SHLL $4, w; \
	ADDL t, w; \
	CMPL const_hkSTEntries(SI)(w*1), $0; \
	JEQ  miss; \
	CMPL const_hkSTEntries(SI)(w*1), key; \
	JNE  sfnext; \
	CMPL (const_hkSTEntries+4)(SI)(w*1), $attrs; \
	JNE  sfnext; \
	MOVL (const_hkSTEntries+8)(SI)(w*1), t; \
	JMP  found; \
sfnext: \
	INCL i; \
	JMP  sfprobe

// SHAPEMAKE makes the transition from shape s (a ref, open, with the object's count of entries, kept)
// for the entry key of the attributes attrs, as heap.Heap.ShapeChild makes it, leaves it in t and
// goes to done. It goes to held instead when s holds key on its path (a caller may skip its scan
// for the name on a transition, so an edge must never name a key the object holds), and to off when
// the tree's bound, the budget or the allocation buffer has no room, or the remembered set's buffer is full.
// The child is bump-allocated and written whole and recorded as heap.Heap.shapeTransAdd records it:
// in s's trans word when it has none, in a table with room past the new way (below 3/4 full) at its
// first empty way, or in a table born with it in the same allocation, of 4 ways beside s's one child
// or of twice a full table's ways, which takes that table's children (the tree's root counting the
// born table's bytes, value.ShapeTableBytesOff). The word or the table it changes is remembered
// (REMEMBER) when old; a born table is young. The spill slot tmp keeps the table's way, or the born
// table's size and end, across the allocation, and its second word whether the table grows. key
// is reloaded from the child after a growth's copy; i and w are scratch.
#define SHAPEMAKE(key, s, t, i, w, tmp, attrs, attrsHi, edge, held, off, done) \
	MOVL s, t; \
shwalk: \
	CMPL const_hkShapeKey(SI)(t*1), key; \
	JEQ  held; \
	MOVL const_hkShapeParent(SI)(t*1), t; \
	TESTL t, t; \
	JNE  shwalk; \
	MOVL const_hkShapeTrans(SI)(s*1), t; \
	TESTL t, t; \
	JEQ  shlink; \
	CMPB (SI)(t*1), $const_hkTagShape; \
	JEQ  shpair; \
	MOVL const_hkSTUsed(SI)(t*1), i; \
	LEAL 4(i*4), i; \
	MOVL const_hkSTCap(SI)(t*1), w; \
	LEAL (w)(w*2), w; \
	CMPL i, w; \
	JHI  shgrow; \
	MOVL key, i; \
	XORL $attrsHi, i; \
	MOVL $0x9E3779B1, w; \
	IMULL w, i; \
	SHRL $7, i; \
	MOVL const_hkSTCap(SI)(t*1), w; \
	DECL w; \
	ANDL w, i; \
	SHLL $4, i; \
	SHLL $4, w; \
shtfree: \
	LEAL (t)(i*1), i; \
	CMPL const_hkSTEntries(SI)(i*1), $0; \
	JEQ  shtfound; \
	SUBL t, i; \
	ADDL $16, i; \
	ANDL w, i; \
	JMP  shtfree; \
shtfound: \
	MOVL i, tmp(SI); \
	MOVL $0, (tmp+4)(SI); \
	REMEMBER(t, i, off); \
	JMP  shyoung; \
shpair: \
	MOVL const_hkShapeRoot(SI)(s*1), i; \
	CMPL const_hkShapeCount(SI)(i*1), $const_hkShapeTreeBudget; \
	JCC  off; \
	MOVL const_hkShapeMetaUsed(SI), w; \
	ADDL $const_hkShapePairTotal, w; \
	CMPL w, const_hkShapeMetaLimit(SI); \
	JHI  off; \
	REMEMBER(s, w, off); \
shpbump: \
	MOVQ const_hkHeapNext(SI), t; \
	LEAQ const_hkShapePairTotal(t), w; \
	CMPQ w, const_hkHeapLimit(SI); \
	JHI  shprefill; \
	MOVQ w, const_hkHeapNext(SI); \
	MOVQ $const_hkTrans4Header, w; \
	MOVQ w, const_hkShapeTotal(SI)(t*1); \
	MOVQ $const_hkTrans4Words, w; \
	MOVQ w, (const_hkShapeTotal+const_hkSTCap)(SI)(t*1); \
	MOVQ $0, (const_hkShapeTotal+const_hkSTEntries)(SI)(t*1); \
	MOVQ $0, (const_hkShapeTotal+const_hkSTEntries+8)(SI)(t*1); \
	MOVQ $0, (const_hkShapeTotal+const_hkSTEntries+16)(SI)(t*1); \
	MOVQ $0, (const_hkShapeTotal+const_hkSTEntries+24)(SI)(t*1); \
	MOVQ $0, (const_hkShapeTotal+const_hkSTEntries+32)(SI)(t*1); \
	MOVQ $0, (const_hkShapeTotal+const_hkSTEntries+40)(SI)(t*1); \
	MOVQ $0, (const_hkShapeTotal+const_hkSTEntries+48)(SI)(t*1); \
	MOVQ $0, (const_hkShapeTotal+const_hkSTEntries+56)(SI)(t*1); \
	ADDL $const_hkTrans4Total, const_hkShapeTableBytes(SI)(i*1); \
	ADDL $const_hkTrans4Total, const_hkShapeMetaUsed(SI); \
	JMP  shmade; \
shgrow: \
	MOVL const_hkShapeRoot(SI)(s*1), i; \
	CMPL const_hkShapeCount(SI)(i*1), $const_hkShapeTreeBudget; \
	JCC  off; \
	MOVL const_hkSTCap(SI)(t*1), w; \
	SHLL $5, w; \
	ADDL $(const_hkShapeTotal+const_hkTransHead), w; \
	MOVL w, tmp(SI); \
	MOVL $1, (tmp+4)(SI); \
	ADDL const_hkShapeMetaUsed(SI), w; \
	CMPL w, const_hkShapeMetaLimit(SI); \
	JHI  off; \
	REMEMBER(s, w, off); \
shgbump: \
	MOVQ const_hkHeapNext(SI), t; \
	MOVL tmp(SI), w; \
	ADDQ t, w; \
	CMPQ w, const_hkHeapLimit(SI); \
	JHI  shgrefill; \
	MOVQ w, const_hkHeapNext(SI); \
	MOVL w, tmp(SI); \
	SUBL t, w; \
	SUBL $const_hkShapeTotal, w; \
	ADDL w, const_hkShapeTableBytes(SI)(i*1); \
	ADDL w, const_hkShapeMetaUsed(SI); \
	SHLQ $32, w; \
	ORQ  $const_hkTagShapeTrans, w; \
	MOVQ w, const_hkShapeTotal(SI)(t*1); \
	LEAL (const_hkShapeTotal+const_hkSTCap)(t), w; \
shgzero: \
	MOVQ $0, (SI)(w*1); \
	ADDL $8, w; \
	CMPL w, tmp(SI); \
	JCS  shgzero; \
	JMP  shmade; \
shlink: \
	REMEMBER(s, t, off); \
shyoung: \
	MOVL const_hkShapeRoot(SI)(s*1), i; \
	CMPL const_hkShapeCount(SI)(i*1), $const_hkShapeTreeBudget; \
	JCC  off; \
	MOVL const_hkShapeMetaUsed(SI), w; \
	ADDL $const_hkShapeTotal, w; \
	CMPL w, const_hkShapeMetaLimit(SI); \
	JHI  off; \
shbump: \
	MOVQ const_hkHeapNext(SI), t; \
	LEAQ const_hkShapeTotal(t), w; \
	CMPQ w, const_hkHeapLimit(SI); \
	JHI  shrefill; \
	MOVQ w, const_hkHeapNext(SI); \
shmade: \
	MOVQ $const_hkShapeHeader, w; \
	MOVQ w, (SI)(t*1); \
	INCL const_hkShapeCount(SI)(i*1); \
	ADDL $const_hkShapeTotal, const_hkShapeMetaUsed(SI); \
	MOVL s, const_hkShapeParent(SI)(t*1); \
	MOVL key, const_hkShapeKey(SI)(t*1); \
	MOVL $attrs, const_hkShapeAttrs(SI)(t*1); \
	MOVQ $0, const_hkShapeTrans(SI)(t*1); \
	MOVL i, const_hkShapeRoot(SI)(t*1); \
	MOVQ $0, const_hkShapeLookup(SI)(t*1); \
	MOVL const_hkShapeProto(SI)(s*1), w; \
	MOVL w, const_hkShapeProto(SI)(t*1); \
	MOVL const_hkShapeLayout(SI)(s*1), w; \
	MOVL w, const_hkShapeLayout(SI)(t*1); \
	MOVL const_hkShapeNProps(SI)(s*1), w; \
	INCL w; \
	MOVL w, const_hkShapeNProps(SI)(t*1); \
	MOVBLZX const_hkShapeLayout(SI)(s*1), i; \
	CMPL w, i; \
	JHI  shextent; \
	IMUL3L $const_hkPropEntry, w, i; \
	ADDL $(const_hkShapeDispBase-const_hkPropEntry), i; \
	MOVL i, const_hkShapeValueDisp(SI)(t*1); \
shextent: \
	MOVL const_hkShapeFlags(SI)(s*1), i; \
	ANDL $const_hkShapeInherited, i; \
	ORL  $edge, i; \
	CMPB (SI)(key*1), $const_hkTagSymbol; \
	JNE  shsym; \
	ORL  $const_hkShapeHasSymbol, i; \
shsym: \
	CMPL w, $const_hkMaxShapedProps; \
	JNE  shopen; \
	ORL  $const_hkShapeClosed, i; \
shopen: \
	MOVL i, const_hkShapeFlags(SI)(t*1); \
	MOVL const_hkShapeTrans(SI)(s*1), i; \
	TESTL i, i; \
	JNE  shtput; \
	MOVL t, const_hkShapeTrans(SI)(s*1); \
	JMP  done; \
shtput: \
	CMPB (SI)(i*1), $const_hkTagShape; \
	JEQ  shtpair; \
	CMPL (tmp+4)(SI), $0; \
	JNE  shtgrow; \
	INCL const_hkSTUsed(SI)(i*1); \
	MOVL tmp(SI), w; \
	MOVL key, const_hkSTEntries(SI)(w*1); \
	MOVL $attrs, (const_hkSTEntries+4)(SI)(w*1); \
	MOVL t, (const_hkSTEntries+8)(SI)(w*1); \
	JMP  done; \
shtpair: \
	LEAL const_hkShapeTotal(t), w; \
	MOVL w, const_hkShapeTrans(SI)(s*1); \
	MOVQ s, tmp(SI); \
	MOVL const_hkShapeAttrs(SI)(i*1), s; \
	SHLL $24, s; \
	XORL const_hkShapeKey(SI)(i*1), s; \
	MOVL $0x9E3779B1, w; \
	IMULL w, s; \
	SHRL $7, s; \
	ANDL $3, s; \
	SHLL $4, s; \
	LEAL const_hkShapeTotal(t)(s*1), s; \
	MOVL i, (const_hkSTEntries+8)(SI)(s*1); \
	MOVL const_hkShapeKey(SI)(i*1), w; \
	MOVL w, const_hkSTEntries(SI)(s*1); \
	MOVL const_hkShapeAttrs(SI)(i*1), w; \
	MOVL w, (const_hkSTEntries+4)(SI)(s*1); \
	MOVL key, i; \
	XORL $attrsHi, i; \
	MOVL $0x9E3779B1, w; \
	IMULL w, i; \
	SHRL $7, i; \
	ANDL $3, i; \
	SHLL $4, i; \
	LEAL const_hkShapeTotal(t)(i*1), i; \
	CMPL i, s; \
	JNE  shtpfree; \
	SUBL t, i; \
	ADDL $(16-const_hkShapeTotal), i; \
	ANDL $48, i; \
	LEAL const_hkShapeTotal(t)(i*1), i; \
shtpfree: \
	MOVL key, const_hkSTEntries(SI)(i*1); \
	MOVL $attrs, (const_hkSTEntries+4)(SI)(i*1); \
	MOVL t, (const_hkSTEntries+8)(SI)(i*1); \
	MOVQ tmp(SI), s; \
	JMP  done; \
shtgrow: \
	MOVL const_hkSTCap(SI)(i*1), w; \
	LEAL (w)(w*1), s; \
	MOVL s, (const_hkShapeTotal+const_hkSTCap)(SI)(t*1); \
	MOVL const_hkSTUsed(SI)(i*1), s; \
	INCL s; \
	MOVL s, (const_hkShapeTotal+const_hkSTUsed)(SI)(t*1); \
	SHLL $4, w; \
	ADDL i, w; \
	MOVL w, tmp(SI); \
	MOVL i, s; \
shgcopy: \
	MOVL const_hkSTEntries(SI)(s*1), key; \
	TESTL key, key; \
	JEQ  shgnext; \
	MOVL (const_hkSTEntries+4)(SI)(s*1), i; \
	SHLL $24, i; \
	XORL key, i; \
	MOVL $0x9E3779B1, w; \
	IMULL w, i; \
	SHRL $7, i; \
shgprobe: \
	MOVL (const_hkShapeTotal+const_hkSTCap)(SI)(t*1), w; \
	DECL w; \
	ANDL w, i; \
	MOVL i, w; \
	SHLL $4, w; \
	ADDL t, w; \
	CMPL (const_hkShapeTotal+const_hkSTEntries)(SI)(w*1), $0; \
	JEQ  shgput; \
	INCL i; \
	JMP  shgprobe; \
shgput: \
	MOVL key, (const_hkShapeTotal+const_hkSTEntries)(SI)(w*1); \
	MOVL (const_hkSTEntries+4)(SI)(s*1), key; \
	MOVL key, (const_hkShapeTotal+const_hkSTEntries+4)(SI)(w*1); \
	MOVL (const_hkSTEntries+8)(SI)(s*1), key; \
	MOVL key, (const_hkShapeTotal+const_hkSTEntries+8)(SI)(w*1); \
shgnext: \
	ADDL $16, s; \
	CMPL s, tmp(SI); \
	JCS  shgcopy; \
	MOVL const_hkShapeKey(SI)(t*1), key; \
	MOVL key, i; \
	XORL $attrsHi, i; \
	MOVL $0x9E3779B1, w; \
	IMULL w, i; \
	SHRL $7, i; \
shgprobe2: \
	MOVL (const_hkShapeTotal+const_hkSTCap)(SI)(t*1), w; \
	DECL w; \
	ANDL w, i; \
	MOVL i, w; \
	SHLL $4, w; \
	ADDL t, w; \
	CMPL (const_hkShapeTotal+const_hkSTEntries)(SI)(w*1), $0; \
	JEQ  shgput2; \
	INCL i; \
	JMP  shgprobe2; \
shgput2: \
	MOVL key, (const_hkShapeTotal+const_hkSTEntries)(SI)(w*1); \
	MOVL $attrs, (const_hkShapeTotal+const_hkSTEntries+4)(SI)(w*1); \
	MOVL t, (const_hkShapeTotal+const_hkSTEntries+8)(SI)(w*1); \
	MOVL const_hkShapeParent(SI)(t*1), s; \
	LEAL const_hkShapeTotal(t), w; \
	MOVL w, const_hkShapeTrans(SI)(s*1); \
	JMP  done; \
shrefill: \
	REFILL(shbump); \
	JMP  off; \
shprefill: \
	REFILL(shpbump); \
	JMP  off; \
shgrefill: \
	REFILL(shgbump); \
	JMP  off

// ICFILL makes key's way the first of the inline cache entry e (value.ICEntrySize: its base, its
// fields past a cell header), with handler h and data d: the way holding key moves to the front, else
// every way moves down one and the last drops out, the most recently filled first. A way's handler and
// data are written before its shape. t is scratch; l0-l2 are labels.
#define ICFILL(e, key, h, d, t, l0, l1, l2) \
	CMPL key, const_hkICShape0(SI)(e*1); \
	JEQ  l0; \
	CMPL key, const_hkICShape1(SI)(e*1); \
	JEQ  l1; \
	CMPL key, const_hkICShape2(SI)(e*1); \
	JEQ  l2; \
	MOVL const_hkICData2(SI)(e*1), t; \
	MOVL t, const_hkICData3(SI)(e*1); \
	MOVQ const_hkICShape2(SI)(e*1), t; \
	MOVQ t, const_hkICShape3(SI)(e*1); \
l2: \
	MOVL const_hkICData1(SI)(e*1), t; \
	MOVL t, const_hkICData2(SI)(e*1); \
	MOVQ const_hkICShape1(SI)(e*1), t; \
	MOVQ t, const_hkICShape2(SI)(e*1); \
l1: \
	MOVL const_hkICData0(SI)(e*1), t; \
	MOVL t, const_hkICData1(SI)(e*1); \
	MOVQ const_hkICShape0(SI)(e*1), t; \
	MOVQ t, const_hkICShape1(SI)(e*1); \
l0: \
	MOVL h, const_hkICHand0(SI)(e*1); \
	MOVL d, const_hkICData0(SI)(e*1); \
	MOVL key, const_hkICShape0(SI)(e*1)

// ICEMPTY makes the inline cache entry whose fields start at the address r cold: its words 0 and its
// ways empty (value.ICWayEmpty). It uses X0.
#define ICEMPTY(r) \
	PXOR X0, X0; \
	MOVOU X0, (r); \
	PCMPEQL X0, X0; \
	MOVOU X0, 16(r); \
	MOVOU X0, 32(r); \
	MOVOU X0, 48(r)

// ICDEEPW empties the way of shape word s and handler h in entry e when it is a deep or an absent one
// (ICDEEP); m holds value.ICWayEmpty, t is scratch.
#define ICDEEPW(e, s, h, t, m) \
	MOVL h(SI)(e*1), t; \
	SHRL $const_hkICKindS, t; \
	SUBL $const_hkICDeep, t; \
	CMPL t, $(const_hkICAbsent-const_hkICDeep); \
	MOVL s(SI)(e*1), t; \
	CMOVLLS m, t; \
	MOVL t, s(SI)(e*1)

// ICGUARD readies entry e for a deep or an absent way filled under chain epoch ep: when its guard is
// another epoch, the deep and absent ways that held under it are emptied and the guard becomes ep.
// t and m are scratch; l is a label.
#define ICGUARD(e, ep, t, m, l) \
	CMPL ep, const_hkICGuard(SI)(e*1); \
	JEQ  l; \
	MOVL ep, const_hkICGuard(SI)(e*1); \
	MOVL $-1, m; \
	ICDEEPW(e, const_hkICShape0, const_hkICHand0, t, m); \
	ICDEEPW(e, const_hkICShape1, const_hkICHand1, t, m); \
	ICDEEPW(e, const_hkICShape2, const_hkICHand2, t, m); \
	ICDEEPW(e, const_hkICShape3, const_hkICHand3, t, m); \
l:

// ICWAY leaves in h the handler and in d the data of the way of entry e whose shape word is key, and
// goes to miss when none is. l1-l3 and lh are labels.
#define ICWAY(e, key, h, d, miss, l1, l2, l3, lh) \
	CMPL key, const_hkICShape0(SI)(e*1); \
	JNE  l1; \
	MOVL const_hkICHand0(SI)(e*1), h; \
	MOVL const_hkICData0(SI)(e*1), d; \
	JMP  lh; \
l1: \
	CMPL key, const_hkICShape1(SI)(e*1); \
	JNE  l2; \
	MOVL const_hkICHand1(SI)(e*1), h; \
	MOVL const_hkICData1(SI)(e*1), d; \
	JMP  lh; \
l2: \
	CMPL key, const_hkICShape2(SI)(e*1); \
	JNE  l3; \
	MOVL const_hkICHand2(SI)(e*1), h; \
	MOVL const_hkICData2(SI)(e*1), d; \
	JMP  lh; \
l3: \
	CMPL key, const_hkICShape3(SI)(e*1); \
	JNE  miss; \
	MOVL const_hkICHand3(SI)(e*1), h; \
	MOVL const_hkICData3(SI)(e*1), d; \
lh:

// MEGASET leaves in u the arena offset of the megamorphic cache's set of shape and key (value.MegaSet)
// and goes to none when there is no cache. t is scratch.
#define MEGASET(shape, key, u, t, none) \
	MOVL const_hkMegaIC(SI), u; \
	TESTL u, u; \
	JEQ  none; \
	LEAL (shape)(key*1), t; \
	IMUL3L $-1640531535, t, t; \
	SHRL $(32-const_hkMegaSetBits), t; \
	SHLL $const_hkMegaSetShift, t; \
	ADDL t, u

// MEGAPROBE leaves in slot the arena offset of the megamorphic cache's slot of shape and key (both
// zero-extended), and goes to miss when no slot of their set holds them. t is scratch; hit is a label.
#define MEGAPROBE(shape, key, slot, t, miss, hit) \
	MEGASET(shape, key, slot, t, miss); \
	MOVL key, t; \
	SHLQ $32, t; \
	ORQ  shape, t; \
	CMPQ t, (SI)(slot*1); \
	JEQ  hit; \
	ADDL $const_hkMegaSlot, slot; \
	CMPQ t, (SI)(slot*1); \
	JEQ  hit; \
	ADDL $const_hkMegaSlot, slot; \
	CMPQ t, (SI)(slot*1); \
	JEQ  hit; \
	ADDL $const_hkMegaSlot, slot; \
	CMPQ t, (SI)(slot*1); \
	JNE  miss; \
hit:

// MEGAFILL makes the way (shape, h, d) for key the first slot of its set in the megamorphic cache,
// under the chain epoch, when the inline cache entry e it is filled in has every way used and key is
// pinned: the others move down one and the last drops out. t and u are scratch, and X0; skip is a
// label.
#define MEGAFILL(e, shape, key, h, d, t, u, skip) \
	CMPL const_hkICShape3(SI)(e*1), $-1; \
	JEQ  skip; \
	TESTB $const_hkPinned, const_hkGCFlags(SI)(key*1); \
	JEQ  skip; \
	MEGASET(shape, key, u, t, skip); \
	MOVOU 64(SI)(u*1), X0; \
	MOVOU X0, 96(SI)(u*1); \
	MOVOU 80(SI)(u*1), X0; \
	MOVOU X0, 112(SI)(u*1); \
	MOVOU 32(SI)(u*1), X0; \
	MOVOU X0, 64(SI)(u*1); \
	MOVOU 48(SI)(u*1), X0; \
	MOVOU X0, 80(SI)(u*1); \
	MOVOU (SI)(u*1), X0; \
	MOVOU X0, 32(SI)(u*1); \
	MOVOU 16(SI)(u*1), X0; \
	MOVOU X0, 48(SI)(u*1); \
	MOVL h, const_hkMegaHandler(SI)(u*1); \
	MOVL d, const_hkMegaData(SI)(u*1); \
	MOVL const_hkSweepMirror(SI), t; \
	MOVL const_hkChainEpoch(SI)(t*1), t; \
	MOVL t, const_hkMegaGuard(SI)(u*1); \
	MOVL key, const_hkMegaKey(SI)(u*1); \
	MOVL shape, (SI)(u*1); \
skip:
// handPow: OpPow (hand.go's HandPow), the MathPow kernel entered as handToString enters its own, its
// two arguments copied from slots b and c to R8+32 and R8+48, R8 past the stack pointer.
TEXT ·handPow(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	CMPQ (DI)(R8*1), $const_hkKindNumber
	JNE  handoff
	CMPQ (DI)(R9*1), $const_hkKindNumber
	JNE  handoff
	MOVQ const_hkStackSP(SI), R12
	LEAQ (const_hkFrameHeader+64)(R12), R13
	CMPQ R13, const_hkStackLimit(SI)
	JHI  handoff
	LEAQ const_hkFrameHeader(SI)(R12*1), R12
	SUBQ DI, R12
	MOVOU (DI)(R8*1), X0
	MOVOU X0, 32(DI)(R12*1)
	MOVOU (DI)(R9*1), X0
	MOVOU X0, 48(DI)(R12*1)
	MOVQ R12, R8
	ANDQ $0xFFFF, CX
	MOVQ $2, R9
	SHLQ $32, R9
	ORQ  R9, CX
	MOVQ const_hkJitCore(SI), R9
	MOVQ (const_hkGenMathPow*8)(R9), R9
	JMP  R9
handoff:
	HANDOFF

// handArith: R[a] = R[b] op R[c] for two Numbers, op + - * / % by the selector (0-3, 6), or R[b] + 1
// (4) or R[b] - 1 (5) for a Number, NaN canonical. A Boolean, undefined or null is its Number
// (ToNumber runs no code for them), unless a string makes + a concatenation. % takes two integers
// below 2^62 in magnitude; any other pair is Go's (fmod).
TEXT ·handArith(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	CMPQ (DI)(R8*1), $0
	JEQ  numeric
	// A string + is a concatenation.
	CMPQ (DI)(R8*1), $const_hkKindString
	JNE  bprim
	MOVQ CX, AX
	SHRQ $48, AX
	JNE  handoff
	JMP  ·handConcat(SB)
bprim:
	MOVQ (DI)(R8*1), R12
	CMPQ R12, $const_hkKindBool
	JNE  bnull
	MOVQ 8(DI)(R8*1), R12
	CVTSQ2SD R12, X0
	JMP  first
bnull:
	CMPQ R12, $const_hkKindNull
	JNE  bundef
	XORPS X0, X0
	JMP  first
bundef:
	CMPQ R12, $const_hkKindUndef
	JNE  handoff
	MOVQ $0x7FF8000000000000, R12
	MOVQ R12, X0
	JMP  first
numeric:
	MOVSD 8(DI)(R8*1), X0
first:
	MOVQ CX, AX
	SHRQ $48, AX
	CMPQ AX, $4
	JCS  two
	CMPQ AX, $6
	JEQ  two
	MOVQ $0x3FF0000000000000, R9
	MOVQ R9, X1
	SUBQ $4, AX
	JMP  op
two:
	CMPQ (DI)(R9*1), $0
	JNE  cprim
	MOVSD 8(DI)(R9*1), X1
	JMP  op
cprim:
	MOVQ (DI)(R9*1), R12
	CMPQ R12, $const_hkKindBool
	JNE  cnull
	MOVQ 8(DI)(R9*1), R12
	CVTSQ2SD R12, X1
	JMP  op
cnull:
	CMPQ R12, $const_hkKindNull
	JNE  cundef
	XORPS X1, X1
	JMP  op
cundef:
	CMPQ R12, $const_hkKindUndef
	JNE  handoff
	MOVQ $0x7FF8000000000000, R12
	MOVQ R12, X1
op:
	CMPQ AX, $6
	JEQ  mod
	CMPQ AX, $1
	JEQ  sub
	JHI  muldiv
	ADDSD X1, X0
	JMP  canon
sub:
	SUBSD X1, X0
	JMP  canon
muldiv:
	CMPQ AX, $2
	JNE  div
	MULSD X1, X0
	JMP  canon
div:
	DIVSD X1, X0
canon:
	UCOMISD X0, X0
	JPC  store
	MOVQ $0x7FF8000000000000, AX
	MOVQ AX, X0
store:
	MOVQ $0, (DI)(R10*1)
	MOVSD X0, 8(DI)(R10*1)
	JMP  R11
mod:
	// AX and R8 the integers x and y: the truncated remainder, of x's sign (-0 when it is 0 and x is
	// negative or -0), NaN for a zero y. IDIV's dividend takes DX, the constant pool, kept in R13.
	CVTTSD2SQ X0, AX
	CVTSQ2SD AX, X2
	UCOMISD X0, X2
	JNE  handoff
	JPS  handoff
	MOVQ AX, R8
	SARQ $62, R8
	INCQ R8
	CMPQ R8, $1
	JHI  handoff
	CVTTSD2SQ X1, R8
	CVTSQ2SD R8, X2
	UCOMISD X1, X2
	JNE  handoff
	JPS  handoff
	MOVQ R8, R9
	SARQ $62, R9
	INCQ R9
	CMPQ R9, $1
	JHI  handoff
	TESTQ R8, R8
	JEQ  modnan
	MOVQ DX, R13
	CQO
	IDIVQ R8
	MOVQ DX, AX
	MOVQ R13, DX
	TESTQ AX, AX
	JNE  modrem
	MOVQ X0, AX
	SHRQ $63, AX
	SHLQ $63, AX
	MOVQ AX, X0
	JMP  store
modrem:
	CVTSQ2SD AX, X0
	JMP  store
modnan:
	MOVQ $0x7FF8000000000000, AX
	MOVQ AX, X0
	JMP  store
handoff:
	HANDOFF

// handCompare: R[b] < R[c] (selector bit 0 clear) or R[b] <= R[c] (set) for two Numbers, false with
// NaN: into R[a], or in AX with selector bit 1.
TEXT ·handCompare(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	CMPQ (DI)(R8*1), $0
	JNE  str
	CMPQ (DI)(R9*1), $0
	JNE  handoff
	MOVSD 8(DI)(R9*1), X0
	BTQ  $48, CX
	JCS  le
	UCOMISD 8(DI)(R8*1), X0
	SETHI AL
	JMP  answer
le:
	UCOMISD 8(DI)(R8*1), X0
	SETCC AL
answer:
	MOVBQZX AL, AX
	BTQ  $49, CX
	JCS  done
	MOVQ $const_hkKindBool, (DI)(R10*1)
	MOVQ AX, 8(DI)(R10*1)
done:
	JMP  R11
str:
	CMPQ (DI)(R8*1), $const_hkKindString
	JNE  handoff
	CMPQ (DI)(R9*1), $const_hkKindString
	JNE  handoff
	MOVL 8(DI)(R8*1), R8
	MOVL 8(DI)(R9*1), R9
	CMPB (SI)(R8*1), $const_hkTagConsString
	JNE  aflat
	CMPL const_hkConsRight(SI)(R8*1), $0
	JNE  handoff
	MOVL const_hkConsLeft(SI)(R8*1), R8
aflat:
	CMPB (SI)(R9*1), $const_hkTagConsString
	JNE  bflat
	CMPL const_hkConsRight(SI)(R9*1), $0
	JNE  handoff
	MOVL const_hkConsLeft(SI)(R9*1), R9
bflat:
	MOVL const_hkBody(SI)(R8*1), BX
	MOVL const_hkBody(SI)(R9*1), AX
	MOVL BX, R10
	SUBL AX, R10
	CMPL BX, AX
	CMOVLHI AX, BX
	LEAQ const_hkStrBytes(SI)(R8*1), R8
	LEAQ const_hkStrBytes(SI)(R9*1), R9
bytes:
	TESTL BX, BX
	JEQ  prefix
	MOVBLZX (R8), AX
	CMPB AL, (R9)
	JNE  differ
	INCQ R8
	INCQ R9
	DECL BX
	JMP  bytes
differ:
	MOVBLZX (R9), R10
	MOVL AX, BX
	ORL  R10, BX
	TESTL $0x80, BX
	JNE  handoff
	BTQ  $48, CX
	JCS  sle
	CMPL AX, R10
	SETCS AL
	JMP  sanswer
sle:
	CMPL AX, R10
	SETLS AL
	JMP  sanswer
prefix:
	BTQ  $48, CX
	JCS  ple
	CMPL R10, $0
	SETLT AL
	JMP  sanswer
ple:
	CMPL R10, $0
	SETLE AL
sanswer:
	MOVBQZX AL, AX
	BTQ  $49, CX
	JCS  sdone
	SLOTA
	MOVQ $const_hkKindBool, (DI)(R10*1)
	MOVQ AX, 8(DI)(R10*1)
sdone:
	JMP  R11
handoff:
	HANDOFF

// handTruthy: ToBoolean(R[b]), in AX (selector 0) or negated into R[a] (1).
TEXT ·handTruthy(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R8
	SHRQ $16, R8
	ANDQ $0xFFFF, R8
	SHLQ $4, R8
	MOVQ (DI)(R8*1), AX
	CMPQ AX, $const_hkKindBool
	JEQ  boolean
	CMPQ AX, $const_hkKindUndef
	JEQ  falsy
	CMPQ AX, $const_hkKindNull
	JEQ  falsy
	CMPQ AX, $const_hkKindObject
	JEQ  object
	CMPQ AX, $const_hkKindFunction
	JEQ  object
	CMPQ AX, $const_hkKindSymbol
	JEQ  truthy
	CMPQ AX, $const_hkKindString
	JEQ  str
	TESTQ AX, AX
	JNE  handoff
	MOVSD 8(DI)(R8*1), X0
	XORPD X1, X1
	UCOMISD X1, X0
	JPS  falsy
	JEQ  falsy
truthy:
	MOVL $1, AX
	JMP  answer
boolean:
	MOVQ 8(DI)(R8*1), AX
	JMP  answer
object:
	MOVL 8(DI)(R8*1), AX
	TESTB $const_hkUndetectableAux, const_hkUndetectableByteOff(SI)(AX*1)
	JEQ  truthy
	JMP  falsy
str:
	// A string's length, flat or a concatenation, is the u32 at its body's start.
	MOVQ 8(DI)(R8*1), AX
	MOVL const_hkBody(SI)(AX*1), AX
	TESTL AX, AX
	JNE  truthy
falsy:
	XORL AX, AX
answer:
	BTQ  $48, CX
	JCS  not
	JMP  R11
not:
	XORL $1, AX
	SLOTA
	MOVQ $const_hkKindBool, (DI)(R10*1)
	MOVQ AX, 8(DI)(R10*1)
	JMP  R11
handoff:
	HANDOFF

// handStrictEq: R[a] = R[b] === R[c] (selector bit 0 clear) or !== (set), or the answer in AX with
// selector bit 1. Strings compare by content (a rope that was never flattened hands off), BigInts by
// value, a number and a Smi hand off.
TEXT ·handStrictEq(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVQ (DI)(R8*1), AX
	CMPQ AX, (DI)(R9*1)
	JNE  differ
	TESTQ AX, AX
	JEQ  number
	CMPQ AX, $const_hkKindString
	JEQ  str
	CMPQ AX, $const_hkKindBigInt
	JEQ  bigint
	CMPQ AX, $63
	JHI  handoff
	MOVQ $const_hkIdentityKinds, R10
	BTQ  AX, R10
	JCC  handoff
	MOVQ 8(DI)(R8*1), AX
	CMPQ AX, 8(DI)(R9*1)
	SETEQ AL
	JMP  answer
str:
	MOVL 8(DI)(R8*1), R8
	MOVL 8(DI)(R9*1), R9
	CMPL R8, R9
	JEQ  equal
	CMPB (SI)(R8*1), $const_hkTagConsString
	JNE  aflat
	CMPL const_hkConsRight(SI)(R8*1), $0
	JNE  handoff
	MOVL const_hkConsLeft(SI)(R8*1), R8
aflat:
	CMPB (SI)(R9*1), $const_hkTagConsString
	JNE  bflat
	CMPL const_hkConsRight(SI)(R9*1), $0
	JNE  handoff
	MOVL const_hkConsLeft(SI)(R9*1), R9
bflat:
	CMPL R8, R9
	JEQ  equal
	MOVWLZX const_hkStrAux(SI)(R8*1), AX
	ANDW const_hkStrAux(SI)(R9*1), AX
	TESTL $const_hkStrInterned, AX
	JNE  unequal
	MOVL const_hkBody(SI)(R8*1), BX
	CMPL BX, const_hkBody(SI)(R9*1)
	JNE  unequal
	LEAQ const_hkStrBytes(SI)(R8*1), R8
	LEAQ const_hkStrBytes(SI)(R9*1), R9
	JMP  bytes
bigint:
	MOVL 8(DI)(R8*1), R8
	MOVL 8(DI)(R9*1), R9
	CMPL R8, R9
	JEQ  equal
	MOVQ const_hkBigHead(SI)(R8*1), BX
	CMPQ BX, const_hkBigHead(SI)(R9*1)
	JNE  unequal
	SHRQ $32, BX
	LEAQ const_hkBigBytes(SI)(R8*1), R8
	LEAQ const_hkBigBytes(SI)(R9*1), R9
bytes:
	CMPQ BX, $8
	JB   tail
	MOVQ (R8), AX
	CMPQ AX, (R9)
	JNE  unequal
	ADDQ $8, R8
	ADDQ $8, R9
	SUBQ $8, BX
	JMP  bytes
tail:
	TESTQ BX, BX
	JEQ  equal
	MOVB (R8), AL
	CMPB AL, (R9)
	JNE  unequal
	INCQ R8
	INCQ R9
	DECQ BX
	JMP  tail
equal:
	MOVL $1, AX
	JMP  answer
unequal:
	XORL AX, AX
	JMP  answer
number:
	MOVSD 8(DI)(R8*1), X0
	UCOMISD 8(DI)(R9*1), X0
	SETEQ AL
	SETPC R10B
	ANDB R10B, AL
	JMP  answer
differ:
	CMPQ AX, $63
	JHI  handoff
	MOVQ $const_hkPlainKinds, R10
	BTQ  AX, R10
	JCC  handoff
	MOVQ (DI)(R9*1), AX
	CMPQ AX, $63
	JHI  handoff
	BTQ  AX, R10
	JCC  handoff
	XORL AX, AX
answer:
	MOVBQZX AL, AX
	BTQ  $48, CX
	JCC  store
	XORL $1, AX
store:
	BTQ  $49, CX
	JCC  value
	JMP  R11
value:
	SLOTA
	MOVQ $const_hkKindBool, (DI)(R10*1)
	MOVQ AX, 8(DI)(R10*1)
	JMP  R11

handoff:
	HANDOFF

// handGetBox: R[a] = the value in the box R[b]; the TDZ sentinel hands off.
TEXT ·handGetBox(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	CMPQ (DI)(R8*1), $const_hkKindBox
	JNE  handoff
	MOVQ 8(DI)(R8*1), AX
	CMPQ const_hkBody(SI)(AX*1), $const_hkKindMissing
	JEQ  handoff
	MOVOU const_hkBody(SI)(AX*1), X0
	MOVOU X0, (DI)(R10*1)
	JMP  R11
handoff:
	HANDOFF

// STOREBOX stores the slot at displacement R8 into the box AX, whose ref is in AX: in place for a
// value that is not a reference, or into a young box (mem.Barrier);
// otherwise it hands off.
#define STOREBOX \
	MOVQ (DI)(R8*1), R9; \
	CMPQ R9, $const_hkKindNull; \
	JHI  young; \
	CMPQ R9, $const_hkKindString; \
	JEQ  young; \
store: \
	MOVOU (DI)(R8*1), X0; \
	MOVOU X0, const_hkBody(SI)(AX*1); \
	JMP  R11; \
young: \
	TESTB $const_hkOld, const_hkGCFlags(SI)(AX*1); \
	JEQ  store; \
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(AX*1); \
	JNE  store; \
handoff: \
	HANDOFF

// handSetBox: the box R[a] = R[b].
TEXT ·handSetBox(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	CMPQ (DI)(R10*1), $const_hkKindBox
	JNE  handoff
	MOVQ 8(DI)(R10*1), AX
	STOREBOX

// UPVAL leaves the box of upvalue c (CX) of the function in the slot at displacement R8 in AX.
#define UPVAL \
	CMPQ (DI)(R8*1), $const_hkKindFunction; \
	JNE  handoff; \
	MOVQ 8(DI)(R8*1), AX; \
	MOVL const_hkObjInt(SI)(AX*1), AX; \
	TESTL AX, AX; \
	JEQ  handoff; \
	MOVL const_hkFuncUpvals(SI)(AX*1), AX; \
	TESTL AX, AX; \
	JEQ  handoff; \
	MOVQ CX, R9; \
	SHRQ $32, R9; \
	ANDQ $0xFFFF, R9; \
	LEAQ (AX)(R9*4), AX; \
	MOVL const_hkBody(SI)(AX*1), AX

// handGetUpval: R[a] = upvalue c of the function R[b]; the TDZ sentinel hands off.
TEXT ·handGetUpval(SB), NOSPLIT|NOFRAME, $0-0
	SLOTA
	MOVQ CX, R8
	SHRQ $16, R8
	ANDQ $0xFFFF, R8
	SHLQ $4, R8
	UPVAL
	CMPQ const_hkBody(SI)(AX*1), $const_hkKindMissing
	JEQ  handoff
	MOVOU const_hkBody(SI)(AX*1), X0
	MOVOU X0, (DI)(R10*1)
	JMP  R11
handoff:
	HANDOFF

// handSetUpval: upvalue c of the function R[b] = R[a]; a binding still in its TDZ hands off.
TEXT ·handSetUpval(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R8
	SHRQ $16, R8
	ANDQ $0xFFFF, R8
	SHLQ $4, R8
	UPVAL
	CMPQ const_hkBody(SI)(AX*1), $const_hkKindMissing
	JEQ  handoff
	SLOTA
	MOVQ R10, R8
	STOREBOX

// handBoxLocal: R[a] = a new box holding R[a], bumped from the allocation buffer; a slot that holds a
// box already keeps it.
TEXT ·handBoxLocal(SB), NOSPLIT|NOFRAME, $0-0
	SLOTA
	CMPQ (DI)(R10*1), $const_hkKindBox
	JEQ  done
rebump:
	MOVQ const_hkHeapNext(SI), AX
	LEAQ const_hkBoxTotal(AX), R8
	CMPQ R8, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ R8, const_hkHeapNext(SI)
	MOVQ $const_hkBoxHeader, R9
	MOVQ R9, (SI)(AX*1)
	MOVOU (DI)(R10*1), X0
	MOVOU X0, const_hkBody(SI)(AX*1)
	MOVQ $const_hkKindBox, (DI)(R10*1)
	MOVQ AX, 8(DI)(R10*1)
done:
	JMP  R11
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handBitwise: R[a] = R[b] op R[c] for two Numbers, op & | ^ << >> >>> by the selector, on ToInt32
// of each, or ~R[b] (6, c naming b): a truncation outside the int64 range (and NaN, Infinity) hands
// off. A Boolean is its payload and undefined or null 0, ToInt32 of their Numbers.
TEXT ·handBitwise(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVQ $const_hkInt64Invalid, R12
	CMPQ (DI)(R8*1), $0
	JNE  bprim
	CVTTSD2SQ 8(DI)(R8*1), AX
	CMPQ AX, R12
	JEQ  handoff
second:
	CMPQ (DI)(R9*1), $0
	JNE  cprim
	CVTTSD2SQ 8(DI)(R9*1), R8
	CMPQ R8, R12
	JEQ  handoff
ints:
	MOVQ CX, R9
	SHRQ $48, R9
	MOVQ R8, CX
	CMPQ R9, $1
	JEQ  or
	JCS  and
	CMPQ R9, $3
	JEQ  shl
	JCS  xor
	CMPQ R9, $4
	JEQ  shr
	CMPQ R9, $6
	JEQ  not
	SHRL CX, AX
	MOVL AX, AX
	JMP  num
not:
	NOTL AX
	JMP  signed
and:
	ANDL R8, AX
	JMP  signed
or:
	ORL  R8, AX
	JMP  signed
xor:
	XORL R8, AX
	JMP  signed
shl:
	SHLL CX, AX
	JMP  signed
shr:
	SARL CX, AX
signed:
	MOVLQSX AX, AX
num:
	CVTSQ2SD AX, X0
	MOVQ $0, (DI)(R10*1)
	MOVSD X0, 8(DI)(R10*1)
	JMP  R11
bprim:
	MOVQ (DI)(R8*1), R13
	XORL AX, AX
	CMPQ R13, $const_hkKindUndef
	JEQ  second
	CMPQ R13, $const_hkKindNull
	JEQ  second
	CMPQ R13, $const_hkKindBool
	JNE  handoff
	MOVQ 8(DI)(R8*1), AX
	JMP  second
cprim:
	MOVQ (DI)(R9*1), R13
	XORL R8, R8
	CMPQ R13, $const_hkKindUndef
	JEQ  ints
	CMPQ R13, $const_hkKindNull
	JEQ  ints
	CMPQ R13, $const_hkKindBool
	JNE  handoff
	MOVQ 8(DI)(R9*1), R8
	JMP  ints
handoff:
	HANDOFF

// handGetProp: R[a] = R[b].name, name const c, the key's facts in the selector (KeyLength, KeyTail),
// as the bytecode tier's [[Get]] reads it (opGetProp, readMember): hand_arm64.s's handGetProp, which
// says how. Refs stay arena offsets, addressed through SI; R12 is the level, R13 its depth, BX the key
// and X1 the operands.
TEXT ·handGetProp(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, X1
	MOVQ R8, const_hkScratch1(SI)
	MOVQ CX, R9
	SHRQ $16, R9
	ANDQ $0xFFFF, R9
	SHLQ $4, R9
	MOVQ CX, R10
	SHRQ $32, R10
	ANDQ $0xFFFF, R10
	MOVQ R10, AX
	SHLQ $4, AX
	MOVL 8(DX)(AX*1), BX
	MOVQ (DI)(R9*1), AX
	CMPQ AX, $const_hkKindObject
	JEQ  object
	CMPQ AX, $const_hkKindFunction
	JEQ  fnrecv
	CMPQ AX, $const_hkKindString
	JEQ  string
	TESTQ AX, AX
	JEQ  primitive
	CMPQ AX, $const_hkKindSmi
	JEQ  primitive
	CMPQ AX, $const_hkKindBool
	JEQ  primitive
	JMP  handoff
string:
	BTQ  $48, CX
	JCC  primitive
	MOVL 8(DI)(R9*1), R12
	MOVWLZX const_hkStrAux(SI)(R12*1), R13
	MOVL R13, R8
	ANDL $const_hkAsciiMask, R8
	MOVBLZX (SI)(R12*1), CX
	CMPL CX, $const_hkTagString
	JNE  cons
	MOVL const_hkBody(SI)(R12*1), AX
	CMPL R8, $const_hkAsciiYes
	JEQ  number
	LEAQ const_hkStrBytes(SI)(R12*1), R10
	TESTL R8, R8
	JNE  units
	MOVQ AX, CX
	MOVQ R10, R9
	MOVQ $0x8080808080808080, R8
ascii8:
	CMPQ CX, $8
	JCS  ascii1
	TESTQ R8, (R9)
	JNE  notascii
	ADDQ $8, R9
	SUBQ $8, CX
	JMP  ascii8
ascii1:
	TESTQ CX, CX
	JEQ  isascii
	TESTB $0x80, (R9)
	JNE  notascii
	INCQ R9
	DECQ CX
	JMP  ascii1
isascii:
	ANDL $~const_hkAsciiMask, R13
	ORL  $const_hkAsciiYes, R13
	MOVW R13, const_hkStrAux(SI)(R12*1)
	JMP  number
notascii:
	ANDL $~const_hkAsciiMask, R13
	ORL  $const_hkAsciiNo, R13
	MOVW R13, const_hkStrAux(SI)(R12*1)
units:
	CMPQ AX, $const_hkStrCursorMin
	JCC  handoff
	LEAQ (R10)(AX*1), R9
	XORL AX, AX
unit:
	CMPQ R10, R9
	JCC  number
	MOVBLZX (R10), CX
	INCQ R10
	MOVL CX, R8
	ANDL $0xC0, R8
	CMPL R8, $0x80
	JEQ  continued
	INCQ AX
continued:
	CMPL CX, $0xF0
	JCS  unit
	INCQ AX
	JMP  unit
cons:
	CMPL CX, $const_hkTagConsString
	JNE  handoff
	CMPL R8, $const_hkAsciiYes
	JNE  handoff
	MOVL const_hkConsLen(SI)(R12*1), AX
	JMP  number
primitive:
	MOVL const_hkRealmProtos(SI), R12
	TESTL R12, R12
	JEQ  handoff
	LEAQ (R12)(AX*4), R12
	MOVL const_hkBody(SI)(R12*1), R12
	TESTL R12, R12
	JEQ  handoff
	// The walk starts past the receiver, at its kind's prototype, whose ways it probes first.
	MOVL R12, R10
	MOVQ $(1|const_hkWalkArms), R13
	JMP  ·handPropWalk(SB)
object:
	// The inline cache: a plain receiver's way, then its own entry at the cached index.
	MOVL 8(DI)(R9*1), R12
	CMPL const_hkObjInt(SI)(R12*1), $0
	JNE  walk
	MOVQ R8, R10
	// A shaped receiver: a field way names the value's displacement in the cell, a plain data entry's
	// (docs/45, docs/91).
	MOVL const_hkObjShape(SI)(R12*1), AX
	TESTL AX, AX
	JEQ  ownidx
	ICWAY(R10, AX, CX, R13, rmega, way1, way2, way3, shaped)
	CMPL CX, $const_hkICIndexM
	JHI  shproto
	ADDQ R12, CX
	MOVOU (SI)(CX*1), X0
	MOVQ X1, CX
	BTQ  $const_hkKeyX0Bit, CX
	JCS  inx0
	SLOTA
	MOVOU X0, (DI)(R10*1)
	JMP  R11
shproto:
	// A way past the receiver its shape proves (kinds 2-4): the walk starts at the prototype, its ways
	// keyed by the shape.
	// A kind-7 way's key is a prototype's ref that died and a shape took, which proves nothing.
	SHRL $const_hkICKindS, CX
	CMPL CX, $const_hkICByProto
	JEQ  ownidx
	MOVL const_hkObjProto(SI)(R12*1), CX
	TESTL CX, CX
	JEQ  ownidx
	MOVL AX, R10
	MOVQ CX, R12
	MOVQ $(1|const_hkWalkArms), R13
	JMP  ·handPropWalk(SB)
rmega:
	// Past the ways, the megamorphic cache (docs/91 §3.4).
	MEGAPROBE(AX, BX, CX, R13, ownidx, rmhit)
	MOVL const_hkMegaData(SI)(CX*1), R13
	MOVL const_hkMegaHandler(SI)(CX*1), CX
	JMP  shaped
ownidx:
	// The index's entry, in the direct block while its offset is below the block's size (the cell's
	// size past the entries' start: a plain cell's capacity is its own).
	MOVL const_hkICIndex(SI)(R10*1), AX
	IMUL3Q $const_hkPropEntry, AX, AX
	MOVL const_hkCellSize(SI)(R12*1), CX
	SUBQ $const_hkEntriesStart, CX
	CMPQ AX, CX
	JCC  ownext
	ADDQ R12, AX
	CMPL const_hkEntName(SI)(AX*1), BX
	JNE  walk
	TESTL $(const_hkPropAccessor|const_hkPropHidden), const_hkEntFlags(SI)(AX*1)
	JNE  walk
	LEAQ const_hkEntValue(AX), R10
	JMP  data
ownext:
	// An index past the direct block, below the count: the entry in the extension cell it falls in,
	// AX its offset past the direct block's end.
	SUBQ CX, AX
	MOVL const_hkICIndex(SI)(R10*1), CX
	CMPL CX, const_hkObjCount(SI)(R12*1)
	JCC  walk
	MOVL const_hkObjNext(SI)(R12*1), CX
ocell:
	TESTL CX, CX
	JEQ  walk
	CMPQ AX, $(const_hkExtProps*const_hkPropEntry)
	JCS  oentry
	SUBQ $(const_hkExtProps*const_hkPropEntry), AX
	MOVL const_hkExtNext(SI)(CX*1), CX
	JMP  ocell
oentry:
	LEAQ const_hkExtEntries(CX)(AX*1), AX
	CMPL (SI)(AX*1), BX
	JNE  walk
	TESTL $(const_hkPropAccessor|const_hkPropHidden), 4(SI)(AX*1)
	JNE  walk
	LEAQ const_hkPropValue(AX), R10
	JMP  data
fnrecv:
	// A function's own entries are a plain object's, in a cell its size gives the direct block of,
	// while its internal cell is a function's (a callable proxy's is not): the inline cache's index,
	// which no template probed.
	MOVL 8(DI)(R9*1), R12
	MOVL const_hkObjInt(SI)(R12*1), AX
	MOVBLZX (SI)(AX*1), AX
	CMPL AX, $const_hkTagFuncCell
	JNE  walk
	MOVQ R8, R10
	JMP  ownidx
walk:
	XORL R13, R13
	JMP  ·handPropWalk(SB)
data:
	// R10: the value. A shared slot holds the box the value is in.
	CMPQ (SI)(R10*1), $const_hkKindBox
	JNE  load
	MOVL 8(SI)(R10*1), R10
	ADDQ $const_hkBody, R10
load:
	CMPQ (SI)(R10*1), $const_hkKindMissing
	JEQ  handoff
	MOVOU (SI)(R10*1), X0
	MOVQ X1, CX
	BTQ  $const_hkKeyX0Bit, CX
	JCS  inx0
	SLOTA
	MOVOU X0, (DI)(R10*1)
	JMP  R11
inx0:
	ADDQ $const_hkX0Return, R11
	JMP  R11
number:
	CVTSQ2SD AX, X0
	MOVQ X1, CX
	SLOTA
	MOVQ $0, (DI)(R10*1)
	MOVSD X0, 8(DI)(R10*1)
	JMP  R11
handoff:
	HANDOFF

// handPropWalk is handGetProp's and handGetIndex's [[Get]] from a level of the prototype chain
// (hand_arm64.s's handPropWalk): R12 the level's ref, R13 its depth, BX the key's ref, X1 the operands
// with the selector in its top half; mem.HdrScratch1 the inline cache's cell when the key is a name
// const. With keyHas it is handIn's [[HasProperty]]: slot a is whether the walk finds the key.
TEXT ·handPropWalk(SB), NOSPLIT|NOFRAME, $0-0
	// R13 with hkWalkArms: R12 is the prototype at depth 1 of a primitive or of a shaped receiver a way
	// of its shape names, R10 the key of the ways that answer first.
	BTQ  $const_hkWalkArmsBit, R13
	JCC  level
	ANDQ $(const_hkWalkArms-1), R13
	JMP  arms
level:
	// R12: the level's ref, R13 its depth; R8 its flags, R9 its internal cell.
	MOVL const_hkObjFlags(SI)(R12*1), R8
	TESTL $const_hkObjNamespace, R8
	JNE  handoff
	MOVL const_hkObjInt(SI)(R12*1), R9
	TESTL R9, R9
	JEQ  entries
	MOVBLZX (SI)(R9*1), AX
	CMPL AX, $const_hkTagElements
	JEQ  array
	CMPL AX, $const_hkTagArrayDict
	JEQ  array
	CMPL AX, $const_hkTagTypedArray
	JEQ  typed
	CMPL AX, $const_hkTagFuncCell
	JEQ  function
	CMPL AX, $const_hkTagProxy
	JEQ  proxy
	CMPL AX, $const_hkTagPrimitive
	JEQ  boxed
	CMPL AX, $const_hkTagArguments
	JEQ  numeric
	JMP  entries
proxy:
	// A Proxy's or an intercepted object's [[Get]] is made in place (GoCallProxy), the receiver R[b],
	// the level's ref and the key's in mem.HdrScratch2; an in operator's walk and a global's read hand
	// off.
	MOVQ X1, CX
	BTQ  $const_hkOpsGlobal, CX
	JCS  handoff
	BTQ  $const_hkKeyHasBit, CX
	JCS  handoff
	MOVL BX, AX
	SHLQ $32, AX
	MOVL R12, R9
	ORQ  R9, AX
	MOVQ AX, const_hkScratch2(SI)
	MOVL CX, CX
	BTSQ $const_hkGoCallProxyBit, CX
	MOVQ CX, const_hkScratch1(SI)
	JMP  ·handGoCall(SB)
array:
	MOVQ X1, CX
	BTQ  $48, CX
	JCC  numeric
	MOVL const_hkElemLength(SI)(R9*1), AX
	JMP  number
typed:
	MOVQ X1, CX
	BTQ  $const_hkKeyOwnBit, CX
	JCS  handoff
	SHRQ $48, CX
	TESTL $const_hkTAKeys, CX
	JEQ  numeric
	TESTQ R13, R13
	JNE  numeric
	TESTL $const_hkTAShadowed, R8
	JNE  numeric
	MOVL const_hkObjProto(SI)(R12*1), AX
	TESTL AX, AX
	JEQ  numeric
	MOVL const_hkObjFlags(SI)(AX*1), CX
	ANDL $(const_hkTAKindProto|const_hkTAShadowed), CX
	CMPL CX, $const_hkTAKindProto
	JNE  numeric
tachain:
	MOVL const_hkObjProto(SI)(AX*1), AX
	TESTL AX, AX
	JEQ  numeric
	MOVL const_hkObjFlags(SI)(AX*1), CX
	ANDL $(const_hkTAProto|const_hkTAKindProto|const_hkTAShadowed), CX
	CMPL CX, $const_hkTAKindProto
	JEQ  tachain
	CMPL CX, $const_hkTAProto
	JNE  numeric
	// The getter's answer from the view's slots: its buffer as it is; a length, a byte length or a
	// byte offset 0 on a detached buffer, and handed off over a resizable or shared one or for a
	// length-tracking view.
	MOVQ X1, CX
	BTQ  $(48+const_hkBufferBit), CX
	JCS  tabuffer
	TESTL $1, const_hkTAFlags(SI)(R9*1)
	JNE  handoff
	MOVL const_hkTABuffer(SI)(R9*1), AX
	MOVL const_hkObjInt(SI)(AX*1), AX
	MOVL const_hkABFlags(SI)(AX*1), CX
	XORL AX, AX
	TESTL $const_hkABDetached, CX
	JNE  number
	TESTL $const_hkABNotFixed, CX
	JNE  handoff
	MOVQ X1, CX
	MOVL const_hkTAOffset(SI)(R9*1), AX
	BTQ  $(48+const_hkByteOffsetBit), CX
	JCS  number
	MOVL const_hkTALen(SI)(R9*1), AX
	BTQ  $(48+const_hkByteLengthBit), CX
	JCC  number
	MOVL const_hkTAKind(SI)(R9*1), CX
	SHLL $2, CX
	MOVQ $const_hkTAShifts, R8
	SHRQ CX, R8
	ANDL $0xF, R8
	MOVQ R8, CX
	SHLQ CX, AX
	JMP  number
tabuffer:
	MOVQ X1, CX
	BTQ  $const_hkKeyHasBit, CX
	JCS  has
	MOVL const_hkTABuffer(SI)(R9*1), AX
	SLOTA
	MOVQ $const_hkKindObject, (DI)(R10*1)
	MOVQ AX, 8(DI)(R10*1)
	JMP  R11
function:
	MOVQ X1, CX
	BTQ  $const_hkKeyTailBit, CX
	JCC  fnmeta
	TESTL $const_hkLazyTail, const_hkFuncFlags(SI)(R9*1)
	JNE  handoff
fnmeta:
	// A deferred length or name is an own property: a has-walk finds it there.
	BTQ  $const_hkKeyMetaBit, CX
	JCC  entries
	TESTL $const_hkLazyMeta, const_hkFuncFlags(SI)(R9*1)
	JEQ  entries
	BTQ  $const_hkKeyHasBit, CX
	JCS  has
	// Its value is the one Go noted in the function's native table entry, the name's interned key in
	// the high half; till Go first read them, Go's.
	MOVL const_hkFuncTarget(SI)(R9*1), AX
	CMPL AX, const_hkFnTab+4(SI)
	JCC  handoff
	SHLQ $const_hkFnTabShift, AX
	MOVL const_hkFnTab(SI), R10
	ADDQ R10, AX
	MOVQ const_hkFnTabLazyMeta(SI)(AX*1), AX
	MOVQ AX, R8
	SHRQ $32, R8
	JEQ  handoff
	BTQ  $const_hkKeyLenBit, CX
	JCC  fnname
	MOVL AX, AX
	JMP  number
fnname:
	SLOTA
	MOVQ $const_hkKindString, (DI)(R10*1)
	MOVQ R8, 8(DI)(R10*1)
	JMP  R11
boxed:
	MOVQ X1, CX
	BTQ  $48, CX
	JCS  handoff
numeric:
	MOVQ X1, CX
	BTQ  $51, CX
	JCS  entries
	TESTW $const_hkStrCanonNumeric, const_hkStrAux(SI)(BX*1)
	JNE  handoff
entries:
	MOVL const_hkObjNext(SI)(R12*1), AX
	TESTL AX, AX
	JEQ  hashless
	MOVL const_hkExtHash(SI)(AX*1), AX
	TESTL AX, AX
	JNE  hash
hashless:
	MOVL const_hkObjCount(SI)(R12*1), R8
	TESTL R8, R8
	JEQ  next
	// A plain object's summary of its names (value.ObjNamesShift), taken at its count: a key whose bit
	// it lacks is not its own.
	CMPL R8, $const_hkNamesMax
	JCC  capacity
	CMPL const_hkObjInt(SI)(R12*1), $0
	JNE  capacity
	MOVL const_hkObjFlags(SI)(R12*1), AX
	MOVL AX, CX
	SHRL $const_hkNamesShift, CX
	ANDL $(const_hkNamesMax-1), CX
	CMPL CX, R8
	JNE  capacity
	MOVL BX, CX
	SHRL $3, CX
	ANDL $15, CX
	ADDL $const_hkNamesBits, CX
	BTL  CX, AX
	JCC  next
capacity:
	// The direct block's capacity, from the cell's size (size-32)/24 by a reciprocal multiply.
	MOVL const_hkCellSize(SI)(R12*1), AX
	MOVL $const_hkDirectProps, R9
	CMPL AX, $const_hkObjTotal
	JEQ  scan
	MOVL $const_hkFnDirect, R9
	CMPL AX, $const_hkFnObjTotal
	JEQ  scan
	SUBL $const_hkEntriesStart, AX
	MOVL $0xAAAAAAAB, R9
	IMULQ AX, R9
	SHRQ $36, R9
scan:
	// R10: the block's cell, AX its entry, R9 its capacity, R8 the entries left, CX this block's.
	MOVQ R12, R10
	LEAQ const_hkEntriesStart(R12), AX
block:
	MOVQ R8, CX
	CMPQ CX, R9
	CMOVQHI R9, CX
	SUBQ CX, R8
entry:
	CMPL (SI)(AX*1), BX
	JNE  skip
	TESTL $const_hkPropHidden, 4(SI)(AX*1)
	JEQ  found
skip:
	ADDQ $const_hkPropEntry, AX
	DECQ CX
	JNE  entry
	TESTQ R8, R8
	JEQ  scanned
	CMPQ R10, R12
	JNE  extnext
	MOVL const_hkObjNext(SI)(R10*1), R10
	JMP  linked
extnext:
	MOVL const_hkExtNext(SI)(R10*1), R10
linked:
	TESTL R10, R10
	JEQ  next
	LEAQ const_hkExtEntries(R10), AX
	MOVL $const_hkExtProps, R9
	JMP  block
scanned:
	// The key is none of the level's entries: a plain object of under hkNamesMax entries without a
	// summary of its names at its count takes one. R10: the block's cell, R13 its entry, R9 its
	// capacity, CX this block's entries, R8 the entries left, AX the summary, BX a name's bit; X2-X4
	// keep the depth, the flags and the key.
	MOVL const_hkObjCount(SI)(R12*1), R8
	CMPL R8, $const_hkNamesMax
	JCC  next
	CMPL const_hkObjInt(SI)(R12*1), $0
	JNE  next
	MOVL const_hkObjFlags(SI)(R12*1), AX
	MOVL AX, CX
	SHRL $const_hkNamesShift, CX
	ANDL $(const_hkNamesMax-1), CX
	CMPL CX, R8
	JEQ  next
	MOVQ AX, X3
	MOVQ BX, X4
	MOVQ R13, X2
	MOVL const_hkCellSize(SI)(R12*1), CX
	MOVL $const_hkDirectProps, R9
	CMPL CX, $const_hkObjTotal
	JEQ  nscan
	SUBL $const_hkEntriesStart, CX
	MOVL $0xAAAAAAAB, R9
	IMULQ CX, R9
	SHRQ $36, R9
nscan:
	MOVL R8, AX
	SHLL $const_hkNamesShift, AX
	MOVQ R12, R10
	LEAQ const_hkEntriesStart(R12), R13
nblock:
	MOVQ R8, CX
	CMPQ CX, R9
	CMOVQHI R9, CX
	SUBQ CX, R8
nentry:
	MOVL (SI)(R13*1), BX
	SHRL $3, BX
	ANDL $15, BX
	ADDL $const_hkNamesBits, BX
	BTSL BX, AX
	ADDQ $const_hkPropEntry, R13
	DECQ CX
	JNE  nentry
	TESTQ R8, R8
	JEQ  nstore
	CMPQ R10, R12
	JNE  nextcell
	MOVL const_hkObjNext(SI)(R10*1), R10
	JMP  nlinked
nextcell:
	MOVL const_hkExtNext(SI)(R10*1), R10
nlinked:
	TESTL R10, R10
	JEQ  nkept
	LEAQ const_hkExtEntries(R10), R13
	MOVL $const_hkExtProps, R9
	JMP  nblock
nstore:
	MOVQ X3, CX
	ANDL $((1<<const_hkNamesShift)-1), CX
	ORL  AX, CX
	MOVL CX, const_hkObjFlags(SI)(R12*1)
nkept:
	MOVQ X2, R13
	MOVQ X4, BX
	JMP  next
hash:
	// AX: the index's cell; R8 the buckets left, R9 the mask, CX the bucket; X2 keeps the depth.
	MOVQ R13, X2
	MOVL const_hkPHCap(SI)(AX*1), R8
	LEAL -1(R8), R9
	MOVL $const_hkPHMul, CX
	IMULL BX, CX
	ANDL R9, CX
probe:
	TESTL R8, R8
	JEQ  missed
	IMUL3L $const_hkPHBucket, CX, R13
	ADDL AX, R13
	MOVL const_hkPHBuckets(SI)(R13*1), R10
	TESTL R10, R10
	JEQ  missed
	CMPL R10, BX
	JNE  bump
	MOVL const_hkPHBuckets+4(SI)(R13*1), R10
	ADDL const_hkPHBuckets+8(SI)(R13*1), R10
	ADDL $const_hkBody, R10
	CMPL (SI)(R10*1), BX
	JNE  bump
	TESTL $const_hkPropHidden, 4(SI)(R10*1)
	JNE  bump
	MOVQ R10, AX
	XORL R10, R10
	MOVQ X2, R13
	JMP  found
bump:
	INCL CX
	ANDL R9, CX
	DECL R8
	JMP  probe
missed:
	MOVQ X2, R13
	JMP  next
found:
	// AX: the entry; R10 its block's cell (0 from the hash index). An accessor's getter is called.
	MOVQ X1, CX
	BTQ  $const_hkKeyHasBit, CX
	JCS  has
	// A direct-block hit on a plain receiver is cached, one on its plain prototype in a way keyed by it,
	// one past it in a deep way.
	TESTQ R13, R13
	JNE  protofill
	TESTL $const_hkPropAccessor, 4(SI)(AX*1)
	JNE  getter
	MOVQ X1, CX
	BTQ  $50, CX
	JCS  value
	// A plain receiver's or a function's (handGetProp's fnrecv).
	MOVL const_hkObjInt(SI)(R12*1), CX
	TESTL CX, CX
	JEQ  ownfill
	MOVBLZX (SI)(CX*1), CX
	CMPL CX, $const_hkTagFuncCell
	JNE  value
ownfill:
	// In the direct block when its offset is below the cell's size.
	MOVQ AX, CX
	SUBQ R12, CX
	MOVL const_hkCellSize(SI)(R12*1), R8
	CMPQ CX, R8
	JCC  ownext
	SUBQ $const_hkEntriesStart, CX
	MOVL $0xAAAAAAAB, R8
	IMULQ R8, CX
	SHRQ $36, CX
	MOVQ const_hkScratch1(SI), R8
	MOVL CX, const_hkICIndex(SI)(R8*1)
	// A shaped receiver's non-shared entry takes a field way: the value's displacement in the cell.
	MOVL const_hkObjShape(SI)(R12*1), R9
	TESTL R9, R9
	JEQ  value
	CMPQ const_hkPropValue(SI)(AX*1), $const_hkKindBox
	JEQ  value
	LEAQ const_hkPropValue(AX), R13
	SUBQ R12, R13
	MEGAFILL(R8, R9, BX, R13, $0, CX, R10, wfm)
	ICFILL(R8, R9, R13, $0, CX, wf0, wf1, wf2)
value:
	LEAQ const_hkPropValue(AX), R10
data:
	// R10: the value. A shared slot holds the box the value is in.
	CMPQ (SI)(R10*1), $const_hkKindBox
	JNE  load
	MOVL 8(SI)(R10*1), R10
	ADDQ $const_hkBody, R10
load:
	CMPQ (SI)(R10*1), $const_hkKindMissing
	JEQ  handoff
	MOVOU (SI)(R10*1), X0
	MOVQ X1, CX
	BTQ  $const_hkKeyX0Bit, CX
	JCS  inx0
	SLOTA
	MOVOU X0, (DI)(R10*1)
	JMP  R11
inx0:
	ADDQ $const_hkX0Return, R11
	JMP  R11
ownext:
	// An entry past the direct block takes the index too, counted from the direct block's capacity
	// along the receiver's chain (handGetProp's ownext).
	MOVL const_hkCellSize(SI)(R12*1), R13
	SUBQ $const_hkEntriesStart, R13
	MOVL $0xAAAAAAAB, R8
	IMULQ R8, R13
	SHRQ $36, R13
	MOVL const_hkObjNext(SI)(R12*1), R9
oxcell:
	TESTL R9, R9
	JEQ  value
	MOVQ AX, CX
	SUBQ R9, CX
	SUBQ $const_hkExtEntries, CX
	CMPQ CX, $(const_hkExtProps*const_hkPropEntry)
	JCS  oxfound
	ADDQ $const_hkExtProps, R13
	MOVL const_hkExtNext(SI)(R9*1), R9
	JMP  oxcell
oxfound:
	MOVL $0xAAAAAAAB, R8
	IMULQ R8, CX
	SHRQ $36, CX
	ADDQ R13, CX
	MOVQ const_hkScratch1(SI), R8
	MOVL CX, const_hkICIndex(SI)(R8*1)
	JMP  value
protofill:
	// R13 1: the receiver missed, and its prototype R12 holds the entry AX: a way keyed by the prototype
	// takes its index, in the direct block or past it in the extension cells, as icFill fills it
	// (hand_arm64.s's protofill).
	CMPQ R13, $1
	JNE  chainfound
	MOVQ X1, CX
	BTQ  $50, CX
	JCS  pfdone
	MOVL const_hkObjInt(SI)(R12*1), R8
	TESTL R8, R8
	JEQ  fcap
	MOVBLZX (SI)(R8*1), R8
	CMPL R8, $const_hkTagElements
	JEQ  fint
	CMPL R8, $const_hkTagArrayDict
	JEQ  fint
	CMPL R8, $const_hkTagPrimitive
	JEQ  fint
	CMPL R8, $const_hkTagFuncCell
	JNE  pfdone
fint:
	SHRQ $48, CX
	TESTL $3, CX
	JNE  pfdone
	BTL  $3, CX
	JCS  fcap
	TESTW $const_hkStrCanonNumeric, const_hkStrAux(SI)(BX*1)
	JNE  pfdone
fcap:
	// R9: the direct block's capacity.
	MOVL const_hkCellSize(SI)(R12*1), R8
	MOVL $const_hkDirectProps, R9
	CMPL R8, $const_hkObjTotal
	JEQ  fdirect
	MOVL $const_hkFnDirect, R9
	CMPL R8, $const_hkFnObjTotal
	JEQ  fdirect
	SUBL $const_hkEntriesStart, R8
	MOVL $0xAAAAAAAB, R9
	IMULQ R8, R9
	SHRQ $36, R9
fdirect:
	MOVQ AX, CX
	SUBQ R12, CX
	SUBQ $const_hkEntriesStart, CX
	IMUL3Q $const_hkPropEntry, R9, R10
	CMPQ CX, R10
	JCS  fdiv
	MOVL const_hkObjNext(SI)(R12*1), R10
fcell:
	TESTL R10, R10
	JEQ  pfdone
	MOVQ AX, CX
	SUBQ R10, CX
	SUBQ $const_hkExtEntries, CX
	CMPQ CX, $(const_hkExtProps*const_hkPropEntry)
	JCS  fext
	ADDQ $const_hkExtProps, R9
	MOVL const_hkExtNext(SI)(R10*1), R10
	JMP  fcell
fext:
	MOVL $0xAAAAAAAB, R8
	IMULQ R8, CX
	SHRQ $36, CX
	ADDQ R9, CX
	JMP  farm
fdiv:
	MOVL $0xAAAAAAAB, R8
	IMULQ R8, CX
	SHRQ $36, CX
farm:
	// Keyed by the prototype, kind 7; by the receiver's shape, kind 2, the prototype its data.
	MOVQ const_hkScratch1(SI), R8
	MOVL const_hkWayKey(SI), R10
	CMPL R10, R12
	JNE  fshape
	ORL  $(const_hkICByProto<<const_hkICKindS), CX
	ICFILL(R8, R12, CX, $0, R9, pf0, pf1, pf2)
	JMP  pfdone
fshape:
	ORL  $(const_hkICProto<<const_hkICKindS), CX
	MEGAFILL(R8, R10, BX, CX, R12, R9, R13, psm)
	ICFILL(R8, R10, CX, R12, R9, ps0, ps1, ps2)
pfdone:
	TESTL $const_hkPropAccessor, 4(SI)(AX*1)
	JNE  getter
	JMP  value
next:
	MOVQ X1, CX
	BTQ  $const_hkKeyOwnBit, CX
	JCS  absent
	// R10: the receiver's shape, while it has no internal cell (which may own a numeric name).
	MOVL const_hkObjShape(SI)(R12*1), R10
	CMPL const_hkObjInt(SI)(R12*1), $0
	JEQ  nkey
	XORL R10, R10
nkey:
	MOVL const_hkObjProto(SI)(R12*1), R12
	TESTL R12, R12
	JEQ  undefined
	INCQ R13
	CMPQ R13, $64
	JCC  handoff
	// Past the receiver, the ways keyed by its shape, which proves the receiver lacks the name, or by its
	// prototype may hold the prototype's entry (hand_arm64.s's next).
	CMPQ R13, $1
	JNE  level
	TESTL R10, R10
	CMOVLEQ R12, R10
arms:
	MOVQ X1, CX
	BTQ  $50, CX
	JCS  level
	// The walk's start past the receiver, whose links a deep or an absent way the walk fills marks
	// (chainfill), and the ways' key R10. The way keyed so: CX its handler, R9 its data.
	MOVL R12, const_hkScratch3(SI)
	MOVL R10, const_hkWayKey(SI)
	MOVQ const_hkScratch1(SI), R8
	ICWAY(R8, R10, CX, R9, amega, arm1, arm2, arm3, armhit)
	MOVL CX, R10
	SHRL $const_hkICKindS, R10
	ANDL $const_hkICIndexM, CX
	// Kind 7 only under its prototype's key: a shape's ref that a dead prototype had proves nothing.
	CMPL R10, $const_hkICByProto
	JNE  akind
	CMPL const_hkWayKey(SI), R12
	JNE  level
	JMP  pidx
akind:
	CMPL R10, $const_hkICProto
	JEQ  pidx
	CMPL R10, $const_hkICDeep
	JEQ  chain
	CMPL R10, $const_hkICAbsent
	JEQ  chain
	JMP  level
amega:
	// Past the ways keyed by the receiver's shape, the megamorphic cache's (docs/91 §3.4): R8 its slot,
	// whose guard a deep or an absent way's chain reads as an entry's.
	CMPL R10, R12
	JEQ  level
	MEGAPROBE(R10, BX, R8, CX, level, amhit)
	MOVL const_hkMegaHandler(SI)(R8*1), CX
	MOVL const_hkMegaData(SI)(R8*1), R9
	JMP  armhit
pidx:
	// CX: the arm's index in the prototype R12, its direct block first and then its extension cells
	// (hand_arm64.s's pidx).
	TESTL $const_hkObjNamespace, const_hkObjFlags(SI)(R12*1)
	JNE  level
	MOVL const_hkObjInt(SI)(R12*1), R8
	TESTL R8, R8
	JEQ  pcap
	MOVBLZX (SI)(R8*1), R8
	CMPL R8, $const_hkTagElements
	JEQ  pint
	CMPL R8, $const_hkTagArrayDict
	JEQ  pint
	CMPL R8, $const_hkTagPrimitive
	JEQ  pint
	CMPL R8, $const_hkTagFuncCell
	JNE  level
pint:
	MOVQ X1, R8
	SHRQ $48, R8
	TESTL $3, R8
	JNE  level
	BTL  $3, R8
	JCS  pcap
	TESTW $const_hkStrCanonNumeric, const_hkStrAux(SI)(BX*1)
	JNE  level
pcap:
	MOVL const_hkCellSize(SI)(R12*1), R8
	MOVL $const_hkDirectProps, R9
	CMPL R8, $const_hkObjTotal
	JEQ  pdirect
	MOVL $const_hkFnDirect, R9
	CMPL R8, $const_hkFnObjTotal
	JEQ  pdirect
	SUBL $const_hkEntriesStart, R8
	MOVL $0xAAAAAAAB, R9
	IMULQ R8, R9
	SHRQ $36, R9
pdirect:
	CMPQ CX, R9
	JCC  pext
	IMUL3Q $const_hkPropEntry, CX, AX
	LEAQ const_hkEntriesStart(R12)(AX*1), AX
	JMP  pcheck
pext:
	SUBQ R9, CX
	MOVL const_hkObjNext(SI)(R12*1), R10
pcell:
	TESTL R10, R10
	JEQ  level
	CMPQ CX, $const_hkExtProps
	JCS  pentry
	SUBQ $const_hkExtProps, CX
	MOVL const_hkExtNext(SI)(R10*1), R10
	JMP  pcell
pentry:
	IMUL3Q $const_hkPropEntry, CX, AX
	LEAQ const_hkExtEntries(R10)(AX*1), AX
pcheck:
	CMPL (SI)(AX*1), BX
	JNE  level
	TESTL $const_hkPropHidden, 4(SI)(AX*1)
	JNE  level
	TESTL $const_hkPropAccessor, 4(SI)(AX*1)
	JNE  getter
	JMP  value
chain:
	// R8: the inline cache entry, whose deep or absent way from this prototype holds while the chain
	// epoch is its guard: the name in the holder R9's entry at index CX, still there by name and
	// flags, or nowhere for no holder (hand_arm64.s's chain).
	MOVL const_hkSweepMirror(SI), R10
	MOVL const_hkChainEpoch(SI)(R10*1), R10
	CMPL const_hkICGuard(SI)(R8*1), R10
	JNE  level
	TESTL R9, R9
	JEQ  absent
	MOVL const_hkCellSize(SI)(R9*1), R8
	MOVL $const_hkDirectProps, R10
	CMPL R8, $const_hkObjTotal
	JEQ  cdirect
	MOVL $const_hkFnDirect, R10
	CMPL R8, $const_hkFnObjTotal
	JEQ  cdirect
	SUBL $const_hkEntriesStart, R8
	MOVL $0xAAAAAAAB, R10
	IMULQ R8, R10
	SHRQ $36, R10
cdirect:
	CMPQ CX, R10
	JCC  cext
	IMUL3Q $const_hkPropEntry, CX, AX
	LEAQ const_hkEntriesStart(R9)(AX*1), AX
	JMP  ccheck
cext:
	SUBQ R10, CX
	MOVL const_hkObjNext(SI)(R9*1), R10
ccell:
	TESTL R10, R10
	JEQ  level
	CMPQ CX, $const_hkExtProps
	JCS  centry
	SUBQ $const_hkExtProps, CX
	MOVL const_hkExtNext(SI)(R10*1), R10
	JMP  ccell
centry:
	IMUL3Q $const_hkPropEntry, CX, AX
	LEAQ const_hkExtEntries(R10)(AX*1), AX
ccheck:
	CMPL (SI)(AX*1), BX
	JNE  level
	TESTL $const_hkPropHidden, 4(SI)(AX*1)
	JNE  level
	TESTL $const_hkPropAccessor, 4(SI)(AX*1)
	JNE  getter
	JMP  value
chainfound:
	MOVL R12, R9
	JMP  chainfill
undefined:
	// The chain ended past the receiver's prototype: an absent way records the name.
	TESTQ R13, R13
	JEQ  absent
	XORL R9, R9
chainfill:
	// R9: the holder R13 levels up whose entry AX the walk found, or 0 for none: a deep or an absent
	// way records it from the walk's start (mem.HdrScratch3) when the key is a name const that no
	// internal cell on the way answers (protoKeyOK), marking each link value.ObjAppendProto
	// (hand_arm64.s's chainfill).
	MOVQ X1, CX
	BTQ  $const_hkKeyHasBit, CX
	JCS  cfdone
	SHRQ $48, CX
	TESTL $7, CX
	JNE  cfdone
	BTL  $3, CX
	JCS  cfkey
	TESTW $const_hkStrCanonNumeric, const_hkStrAux(SI)(BX*1)
	JNE  cfdone
cfkey:
	MOVL const_hkSweepMirror(SI), CX
	TESTL CX, CX
	JEQ  cfdone
	MOVL const_hkScratch3(SI), R8
cflink:
	MOVL const_hkObjFlags(SI)(R8*1), CX
	TESTL $const_hkObjNamespace, CX
	JNE  cfdone
	MOVL const_hkObjInt(SI)(R8*1), R10
	TESTL R10, R10
	JEQ  cfplain
	MOVBLZX (SI)(R10*1), R10
	CMPL R10, $const_hkTagElements
	JEQ  cfplain
	CMPL R10, $const_hkTagArrayDict
	JEQ  cfplain
	CMPL R10, $const_hkTagPrimitive
	JEQ  cfplain
	CMPL R10, $const_hkTagFuncCell
	JNE  cfdone
cfplain:
	ORL  $const_hkChainLink, CX
	MOVL CX, const_hkObjFlags(SI)(R8*1)
	CMPL R8, R9
	JEQ  cfindex
	MOVL const_hkObjProto(SI)(R8*1), R8
	TESTL R8, R8
	JNE  cflink
	TESTL R9, R9
	JNE  cfdone
	XORL CX, CX
	JMP  cfarm
cfindex:
	// CX: the entry's index in the holder, its direct block first and then its extension cells.
	MOVL const_hkCellSize(SI)(R9*1), R8
	MOVL $const_hkDirectProps, R13
	CMPL R8, $const_hkObjTotal
	JEQ  cfdirect
	MOVL $const_hkFnDirect, R13
	CMPL R8, $const_hkFnObjTotal
	JEQ  cfdirect
	SUBL $const_hkEntriesStart, R8
	MOVL $0xAAAAAAAB, R13
	IMULQ R8, R13
	SHRQ $36, R13
cfdirect:
	MOVQ AX, CX
	SUBQ R9, CX
	SUBQ $const_hkEntriesStart, CX
	IMUL3Q $const_hkPropEntry, R13, R10
	CMPQ CX, R10
	JCS  cfdiv
	MOVL const_hkObjNext(SI)(R9*1), R10
cfcell:
	TESTL R10, R10
	JEQ  cfdone
	MOVQ AX, CX
	SUBQ R10, CX
	SUBQ $const_hkExtEntries, CX
	CMPQ CX, $(const_hkExtProps*const_hkPropEntry)
	JCS  cfext
	ADDQ $const_hkExtProps, R13
	MOVL const_hkExtNext(SI)(R10*1), R10
	JMP  cfcell
cfext:
	MOVL $0xAAAAAAAB, R8
	IMULQ R8, CX
	SHRQ $36, CX
	ADDQ R13, CX
	JMP  cfarm
cfdiv:
	MOVL $0xAAAAAAAB, R8
	IMULQ R8, CX
	SHRQ $36, CX
cfarm:
	// A deep way for a holder, an absent one for none, keyed by the ways' key, under the epoch.
	MOVQ const_hkScratch1(SI), R8
	ORL  $const_hkICAbsentH, CX
	TESTL R9, R9
	JEQ  cfkind
	XORL $((const_hkICAbsent^const_hkICDeep)<<const_hkICKindS), CX
cfkind:
	MOVL const_hkSweepMirror(SI), R10
	MOVL const_hkChainEpoch(SI)(R10*1), R10
	ICGUARD(R8, R10, R13, R12, cfguard)
	MOVL const_hkWayKey(SI), R10
	CMPL R10, const_hkScratch3(SI)
	JEQ  cfm
	MEGAFILL(R8, R10, BX, CX, R9, R13, R12, cfm)
	ICFILL(R8, R10, CX, R9, R13, cf0, cf1, cf2)
cfdone:
	TESTL R9, R9
	JEQ  absent
	TESTL $const_hkPropAccessor, 4(SI)(AX*1)
	JNE  getter
	JMP  value
absent:
	MOVQ X1, CX
	XORL AX, AX
	BTQ  $const_hkKeyHasBit, CX
	JCS  hasanswer
	SLOTA
	MOVQ $const_hkKindUndef, (DI)(R10*1)
	MOVQ $0, 8(DI)(R10*1)
	JMP  R11
number:
	MOVQ X1, CX
	BTQ  $const_hkKeyHasBit, CX
	JCS  has
	CVTSQ2SD AX, X0
	SLOTA
	MOVQ $0, (DI)(R10*1)
	MOVSD X0, 8(DI)(R10*1)
	JMP  R11
has:
	MOVQ X1, CX
	MOVL $1, AX
hasanswer:
	BTQ  $const_hkKeyOutBit, CX
	JCS  hasout
	SLOTA
	MOVQ $const_hkKindBool, (DI)(R10*1)
	MOVQ AX, 8(DI)(R10*1)
	JMP  R11
hasout:
	MOVQ const_hkStackSP(SI), R10
	LEAQ const_hkFrameHeader(SI)(R10*1), R10
	MOVQ $const_hkKindBool, (R10)
	MOVQ AX, 8(R10)
	JMP  R11
getter:
	JMP  ·handGetterCall(SB)
handoff:
	HANDOFF

// handCall: R[a] = R[b+1](...R[b+2 .. b+2+c]) with this R[b], as the per-function call stub does it
// (codegen's emitCallStub), from the caller's window: a JavaScript function with code in the native
// function table, direct-callable and of the running realm, gets a frame pushed past the top one, its
// parameters, undefined for the missing ones, a zeroed window past them, its call record (the caller
// and the site's resume, R11, with dst a: R10, the record's word1), this (a sloppy callee's undefined
// or null this the global object) and the function, and is entered at its code with HdrCurrent, the
// window and the constant pool its own. Its return stub comes back to R11 with the result in the out
// slot. A sloppy callee with a primitive this, a stack that cannot take the frame, and every other
// callee hand off. R12 is the arena offset of the call site's cache of its callee (0: none), which a
// direct callee of the running realm fills.
TEXT ·handCall(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ R10, const_hkScratch3(SI)
	MOVQ CX, R8
	SHRQ $16, R8
	ANDQ $0xFFFF, R8
	SHLQ $4, R8
	CMPQ 16(DI)(R8*1), $const_hkKindFunction
	JNE  handoff
	// The function object's flags carry the flat id of a JavaScript function; a function whose id
	// they do not name takes it from its FuncCell.
	MOVL 24(DI)(R8*1), AX
	MOVL const_hkObjFlags(SI)(AX*1), R9
	SHRL $const_hkFuncIDShift, R9
	JEQ  fcell
	LEAL -1(R9), AX
fnid:
	CMPL AX, const_hkFnTab+4(SI)
	JCC  handoff
	MOVQ AX, const_hkScratch0(SI)
	SHLQ $const_hkFnTabShift, AX
	MOVL const_hkFnTab(SI), R9
	ADDQ AX, R9
	ADDQ SI, R9
	CMPQ (R9), $0
	JEQ  handoff
	TESTL $const_hkFnNoDirect, const_hkFnTabFlags(R9)
	JNE  nodirect
	MOVBLZX const_hkFnTabFlags+1(R9), AX
	CMPB AL, const_hkRealm(SI)
	JNE  xrealm
	TESTQ R12, R12
	JNE  learn
this:
	TESTL $const_hkFnStrict, const_hkFnTabFlags(R9)
	JNE  thisraw
	MOVQ (DI)(R8*1), AX
	CMPQ AX, $const_hkKindObject
	JEQ  thisraw
	CMPQ AX, $const_hkKindFunction
	JEQ  thisraw
	CMPQ AX, $const_hkKindUndef
	JEQ  thisglob
	CMPQ AX, $const_hkKindNull
	JNE  xhandoff
thisglob:
	// This in X2, its kind then its payload, for the frame's slot.
	MOVQ $const_hkKindObject, AX
	MOVQ AX, X2
	MOVHPS const_hkGlobalVal(SI), X2
	JMP  push
thisraw:
	MOVQ (DI)(R8*1), X2
	MOVHPS 8(DI)(R8*1), X2
push:
	// A callee with neither an arguments register nor a rest parameter goes straight to its frame.
	TESTL $const_hkFnArgsObj, const_hkFnTabFlags(R9)
	JEQ  frame
	MOVL const_hkFnTabFlags(R9), AX
	ANDL $const_hkFnArgsObj, AX
	CMPL AX, $const_hkFnArgsObj
	JEQ  argsobj
	// A rest parameter's array of the arguments past the parameters (holey with any), bumped here,
	// before the frame, as restFromSlice builds it: written to its register once the frame is. AX
	// counts the arguments past, BX is the object, R13 the elements, R12 their size.
	TESTL $const_hkFnRest, const_hkFnTabFlags(R9)
	JEQ  frame
	MOVQ CX, AX
	SHRQ $32, AX
	ANDQ $0xFFFF, AX
	MOVL const_hkFnTabParams(R9), R10
	SUBQ R10, AX
	JGE  past
	XORL AX, AX
past:
	CMPQ AX, $const_hkNewArrayMax
	JHI  xhandoff
	MOVQ AX, R12
	SHLQ $4, R12
	ADDQ $const_hkElemCellBase, R12
rebump:
	MOVQ const_hkHeapNext(SI), BX
	LEAQ const_hkExoObjTotal(BX), R13
	LEAQ (R13)(R12*1), R10
	CMPQ R10, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ R10, const_hkHeapNext(SI)
	MOVQ $const_hkExoObjHeader, R10
	MOVQ R10, (SI)(BX*1)
	MOVQ $0, 8(SI)(BX*1)
	MOVQ $0, 16(SI)(BX*1)
	MOVQ $0, 24(SI)(BX*1)
	MOVQ $0, const_hkEntriesStart(SI)(BX*1)
	MOVL const_hkArrayProto(SI), R10
	MOVL R10, const_hkObjProto(SI)(BX*1)
	MOVL R13, const_hkObjInt(SI)(BX*1)
	MOVQ R12, R10
	SHLQ $32, R10
	ORQ  $const_hkTagElements, R10
	TESTQ AX, AX
	JEQ  rhdr
	ORQ  $(const_hkElemFmtHoley<<24), R10
rhdr:
	MOVQ R10, (SI)(R13*1)
	MOVQ AX, R10
	SHLQ $32, R10
	ORQ  AX, R10
	MOVQ R10, 8(SI)(R13*1)
	MOVQ $0, 16(SI)(R13*1)
	MOVL const_hkFnTabParams(R9), R10
	SHLQ $4, R10
	LEAQ 32(R8)(R10*1), R10
	ADDQ $24, R13
rcopy:
	TESTQ AX, AX
	JEQ  frame
	MOVOU (DI)(R10*1), X0
	MOVOU X0, (SI)(R13*1)
	ADDQ $16, R10
	ADDQ $16, R13
	DECQ AX
	JMP  rcopy
frame:
	MOVQ const_hkStackSP(SI), AX
	MOVL const_hkFnTabFrame(R9), R10
	ADDQ AX, R10
	CMPQ R10, const_hkStackLimit(SI)
	JHI  xhandoff
	// No way back from here: the frame, as mem.PushFrame writes it.
	MOVQ R10, const_hkStackSP(SI)
	// A callee with a call entry (codegen's CallEntry) has the entry write the rest of its frame.
	MOVQ const_hkFnTabCall(R9), R10
	TESTQ R10, R10
	JEQ  generic
	JMP  R10
generic:
	MOVL AX, (SI)(AX*1)
	MOVL const_hkFnTabFrame(R9), R10
	SUBL $const_hkFrameHeader, R10
	SHRL $4, R10
	MOVL R10, 4(SI)(AX*1)
	MOVOU 16(DI)(R8*1), X1
	// The supplied arguments, up to the parameters.
	LEAQ const_hkFrameHeader(SI)(AX*1), R10
	LEAQ 32(DI)(R8*1), R11
	SHRQ $32, CX
	ANDQ $0xFFFF, CX
	MOVQ CX, R8
	MOVL const_hkFnTabParams(R9), CX
	CMPQ CX, R8
	CMOVQHI R8, CX
	TESTQ CX, CX
	JEQ  missing
args:
	MOVOU (R11), X0
	MOVOU X0, (R10)
	ADDQ $16, R11
	ADDQ $16, R10
	DECQ CX
	JNE  args
missing:
	MOVL const_hkFnTabParams(R9), CX
	SUBQ R8, CX
	JLE  zero
undef:
	MOVQ $const_hkKindUndef, (R10)
	MOVQ $0, 8(R10)
	ADDQ $16, R10
	DECQ CX
	JNE  undef
zero:
	TESTL $const_hkFnNoZero, const_hkFnTabFlags(R9)
	JNE  meta
	// R10 is past the parameters: CX the bytes from there to the zero count's end.
	MOVL const_hkFnTabZero(R9), CX
	LEAQ const_hkFrameHeader(SI)(AX*1), R11
	ADDQ R11, CX
	SUBQ R10, CX
	JLE  meta
	XORPS X0, X0
	// Four slots a step, then the last three again, which covers the one to three left; fewer
	// than four in all, one at a time.
	SUBQ $64, CX
	JLT  zslots
zloop:
	MOVOU X0, (R10)
	MOVOU X0, 16(R10)
	MOVOU X0, 32(R10)
	MOVOU X0, 48(R10)
	ADDQ $64, R10
	SUBQ $64, CX
	JGE  zloop
	MOVOU X0, 16(R10)(CX*1)
	MOVOU X0, 32(R10)(CX*1)
	MOVOU X0, 48(R10)(CX*1)
	JMP  meta
zslots:
	ADDQ $64, CX
zslot:
	MOVOU X0, (R10)
	ADDQ $16, R10
	SUBQ $16, CX
	JNE  zslot
meta:
	// The record (caller frame and function, the site's resume and dst), this, the function.
	MOVL const_hkFnTabMeta(R9), CX
	LEAQ const_hkFrameHeader(AX)(CX*1), CX
	MOVQ const_hkScratch3(SI), R10
	MOVQ R10, 8(SI)(CX*1)
	MOVQ const_hkCurrent(SI), R10
	MOVQ R10, (SI)(CX*1)
	MOVOU X2, 16(SI)(CX*1)
	MOVOU X1, 32(SI)(CX*1)
	// An arguments.length-only callee's arguments register holds the count; a rest parameter's
	// register its array, bumped last, so the cursor less its two cells.
	TESTL $const_hkFnArgsObj, const_hkFnTabFlags(R9)
	JEQ  enter
	MOVL const_hkFnTabFlags(R9), CX
	ANDL $const_hkFnArgsObj, CX
	CMPL CX, $const_hkFnArgsObj
	JEQ  argsreg
	TESTL $const_hkFnRest, const_hkFnTabFlags(R9)
	JNE  rest
	TESTL $const_hkFnArgc, const_hkFnTabFlags(R9)
	JEQ  enter
	MOVL const_hkFnTabFlags(R9), CX
	SHRL $16, CX
	SHLQ $4, CX
	LEAQ const_hkFrameHeader(AX)(CX*1), CX
	MOVQ $0, (SI)(CX*1)
	CVTSQ2SD R8, X0
	MOVSD X0, 8(SI)(CX*1)
	JMP  enter
rest:
	MOVL const_hkFnTabParams(R9), CX
	MOVQ R8, R10
	SUBQ CX, R10
	JGE  restsized
	XORL R10, R10
restsized:
	SHLQ $4, R10
	ADDQ $(const_hkExoObjTotal+const_hkElemCellBase), R10
	MOVQ const_hkHeapNext(SI), R12
	SUBQ R10, R12
	MOVL const_hkFnTabFlags(R9), CX
	SHRL $16, CX
	SHLQ $4, CX
	LEAQ const_hkFrameHeader(AX)(CX*1), CX
	MOVQ $const_hkKindObject, (SI)(CX*1)
	MOVQ R12, 8(SI)(CX*1)
enter:
	MOVQ const_hkScratch0(SI), R10
	SHLQ $32, R10
	ORQ  AX, R10
	MOVQ R10, const_hkCurrent(SI)
	LEAQ const_hkFrameHeader(SI)(AX*1), DI
	MOVL const_hkFnTabConsts(R9), DX
	ADDQ SI, DX
	JMP  (R9)
nodirect:
	JMP  ·handAsyncCall(SB)
learn:
	// A call site's cache (R12, its arena offset) learns a callee of the running realm with a site
	// entry (codegen's SiteEntry), given as many arguments as it has parameters.
	LEAQ ·handSiteMiss(SB), AX
	CMPQ AX, const_hkFnTabSite(R9)
	JEQ  this
	MOVQ CX, AX
	SHRQ $32, AX
	ANDL $0xFFFF, AX
	CMPL AX, const_hkFnTabParams(R9)
	JCS  this
	MOVQ const_hkScratch0(SI), AX
	INCL AX
	MOVL AX, (SI)(R12*1)
	JMP  this
fcell:
	MOVL const_hkObjInt(SI)(AX*1), AX
	CMPB (SI)(AX*1), $const_hkTagFuncCell
	JNE  bound
	CMPL const_hkFuncKind(SI)(AX*1), $const_hkFuncKindJS
	JNE  host
	MOVL const_hkFuncTarget(SI)(AX*1), AX
	JMP  fnid
argsreg:
	// An arguments object's register: the cursor less its cells.
	MOVQ const_hkHeapNext(SI), R12
	SUBQ $(const_hkObjTotal+const_hkArgsTotal), R12
	TESTL $const_hkFnStrict, const_hkFnTabFlags(R9)
	JEQ  argsat
	SUBQ $const_hkAccTotal, R12
argsat:
	MOVL const_hkFnTabFlags(R9), CX
	SHRL $16, CX
	SHLQ $4, CX
	LEAQ const_hkFrameHeader(AX)(CX*1), CX
	MOVQ $const_hkKindObject, (SI)(CX*1)
	MOVQ R12, 8(SI)(CX*1)
	JMP  enter
argsobj:
	// An unmapped arguments object of at most hkArgsMax arguments (hand_arm64.s's handCall), bumped
	// before the frame. AX: the count, BX the realm's table, R12 the object, R13 its entries, R10 the
	// arguments' displacement.
	MOVQ CX, AX
	SHRQ $32, AX
	ANDQ $0xFFFF, AX
	CMPQ AX, $const_hkArgsMax
	JHI  xhandoff
	MOVL const_hkRealmProtos(SI), BX
	TESTL BX, BX
	JEQ  xhandoff
	CMPL const_hkArgsValues(SI)(BX*1), $0
	JEQ  xhandoff
rebump2:
	MOVQ const_hkHeapNext(SI), R12
	LEAQ (const_hkObjTotal+const_hkArgsTotal)(R12), R13
	TESTL $const_hkFnStrict, const_hkFnTabFlags(R9)
	JEQ  asized
	CMPL const_hkArgsThrower(SI)(BX*1), $0
	JEQ  xhandoff
	ADDQ $const_hkAccTotal, R13
asized:
	CMPQ R13, const_hkHeapLimit(SI)
	JHI  refill2
	MOVQ R13, const_hkHeapNext(SI)
	MOVQ $const_hkObjHeader, R13
	MOVQ R13, (SI)(R12*1)
	MOVQ $0, 8(SI)(R12*1)
	MOVQ $0, 16(SI)(R12*1)
	MOVQ $0, 24(SI)(R12*1)
	LEAQ const_hkEntriesStart(R12), R13
	MOVL $const_hkDirectProps, R10
azero:
	MOVQ $0, (SI)(R13*1)
	ADDQ $const_hkPropEntry, R13
	DECQ R10
	JNE  azero
	LEAQ 3(AX), R10
	MOVL R10, const_hkObjCount(SI)(R12*1)
	TESTQ AX, AX
	JEQ  aproto
	MOVL $const_hkHasIndexed, const_hkObjFlags(SI)(R12*1)
aproto:
	MOVL const_hkObjectProto(SI), R10
	MOVL R10, const_hkObjProto(SI)(R12*1)
	LEAQ const_hkObjTotal(R12), R10
	MOVL R10, const_hkObjInt(SI)(R12*1)
	MOVQ $const_hkArgsHeader, R13
	MOVQ R13, (SI)(R10*1)
	MOVQ $0, 8(SI)(R10*1)
	LEAQ const_hkEntriesStart(R12), R13
	MOVL const_hkLengthKey(SI), R10
	MOVL R10, (SI)(R13*1)
	MOVL $const_hkWCAttrs, 4(SI)(R13*1)
	MOVQ $0, 8(SI)(R13*1)
	CVTSQ2SD AX, X0
	MOVSD X0, 16(SI)(R13*1)
	ADDQ $const_hkPropEntry, R13
	LEAQ const_hkArgsIdx(BX), BX
	LEAQ 32(R8), R10
aargs:
	TESTQ AX, AX
	JEQ  aiter
	MOVSS (SI)(BX*1), X1
	MOVSS X1, (SI)(R13*1)
	MOVL $const_hkDataAttrs, 4(SI)(R13*1)
	MOVOU (DI)(R10*1), X0
	MOVOU X0, 8(SI)(R13*1)
	ADDQ $4, BX
	ADDQ $16, R10
	ADDQ $const_hkPropEntry, R13
	DECQ AX
	JMP  aargs
aiter:
	MOVL const_hkRealmProtos(SI), BX
	MOVSS const_hkArgsIter(SI)(BX*1), X1
	MOVSS X1, (SI)(R13*1)
	MOVL $const_hkWCAttrs, 4(SI)(R13*1)
	MOVQ $const_hkKindFunction, 8(SI)(R13*1)
	MOVL const_hkArgsValues(SI)(BX*1), R10
	MOVQ R10, 16(SI)(R13*1)
	ADDQ $const_hkPropEntry, R13
	MOVSS const_hkArgsCallee(SI)(BX*1), X1
	MOVSS X1, (SI)(R13*1)
	TESTL $const_hkFnStrict, const_hkFnTabFlags(R9)
	JNE  apoison
	MOVL $const_hkWCAttrs, 4(SI)(R13*1)
	MOVOU 16(DI)(R8*1), X0
	MOVOU X0, 8(SI)(R13*1)
	JMP  frame
apoison:
	MOVL $const_hkPropAccessor, 4(SI)(R13*1)
	MOVQ const_hkHeapNext(SI), R10
	SUBQ $const_hkAccTotal, R10
	MOVQ $0, 8(SI)(R13*1)
	MOVQ R10, 16(SI)(R13*1)
	MOVQ $const_hkAccHeader, AX
	MOVQ AX, (SI)(R10*1)
	MOVL const_hkArgsThrower(SI)(BX*1), AX
	MOVQ $const_hkKindFunction, 8(SI)(R10*1)
	MOVQ AX, 16(SI)(R10*1)
	MOVQ $const_hkKindFunction, 24(SI)(R10*1)
	MOVQ AX, 32(SI)(R10*1)
	JMP  frame
bound:
	// A bound function calls its target with its bound this and its bound arguments before the call's
	// (handCallJS, which makes a host target's call in Go in place); one of Function.prototype.call
	// (uncurryThis) with no bound arguments calls its bound this with the first argument for this, as
	// callBound does (handCallThis). AX: the bound cell, R13 its arguments' elements, R12 their count.
	CMPB (SI)(AX*1), $const_hkTagBound
	JNE  handoff
	MOVL const_hkBoundArgs(SI)(AX*1), R13
	TESTL R13, R13
	JEQ  handoff
	CMPB (SI)(R13*1), $const_hkTagElements
	JNE  handoff
	MOVL const_hkElemLength(SI)(R13*1), R12
	MOVL const_hkBoundThis(SI)(AX*1), R9
	MOVOU const_hkBody(SI)(R9*1), X2
	MOVL const_hkBoundTarget(SI)(AX*1), R9
	MOVL const_hkObjInt(SI)(R9*1), R10
	TESTL R10, R10
	JEQ  handoff
	CMPB (SI)(R10*1), $const_hkTagFuncCell
	JNE  handoff
	CMPL const_hkFuncKind(SI)(R10*1), $const_hkFuncKindHost
	JNE  boundjs
	// A promise resolving function (a realm's resolve or reject target): handResolveFn.
	TESTL $(const_hkFuncPromiseResolve|const_hkFuncPromiseReject), const_hkFuncFlags(SI)(R10*1)
	JEQ  boundhost
	JMP  ·handResolveFn(SB)
boundhost:
	TESTQ R12, R12
	JNE  boundjs
	MOVL const_hkFuncFlags(SI)(R10*1), R10
	SHRL $const_hkNativeShift, R10
	CMPL R10, $(const_hkHandFuncCall+1)
	JNE  bjs
	MOVOU X2, X3
	JMP  ·handCallThis(SB)
boundjs:
	TESTQ R12, R12
	JEQ  bjs
	// The bound arguments, then the call's, copied past the out slot, the stack's free space, from BX
	// (hand_arm64.s's handCall). R10: the call's count, AX the total, R12 the bound left.
	MOVBLZX const_hkElemFmt(SI)(R13*1), AX
	TESTL $const_hkElemStride8, AX
	JNE  handoff
	MOVQ CX, R10
	SHRQ $32, R10
	ANDQ $0xFFFF, R10
	LEAQ (R12)(R10*1), AX
	CMPQ AX, $const_hkNewArrayMax
	JHI  handoff
	MOVQ const_hkStackSP(SI), BX
	ADDQ $(const_hkFrameHeader+64), BX
	MOVQ AX, X0
	SHLQ $4, AX
	ADDQ BX, AX
	CMPQ AX, const_hkStackLimit(SI)
	JHI  handoff
	ADDQ $const_hkElemSlots, R13
	MOVQ BX, AX
bcopy:
	TESTQ R12, R12
	JEQ  ccall
	MOVOU (SI)(R13*1), X1
	MOVOU X1, (SI)(AX*1)
	ADDQ $16, R13
	ADDQ $16, AX
	DECQ R12
	JMP  bcopy
ccall:
	LEAQ 32(R8), R13
ccopy:
	TESTQ R10, R10
	JEQ  cdone
	MOVOU (DI)(R13*1), X1
	MOVOU X1, (SI)(AX*1)
	ADDQ $16, R13
	ADDQ $16, AX
	DECQ R10
	JMP  ccopy
cdone:
	LEAQ -32(SI)(BX*1), R8
	SUBQ DI, R8
	MOVQ $0xFFFF00000000, AX
	NOTQ AX
	ANDQ AX, CX
	MOVQ X0, AX
	SHLQ $32, AX
	ORQ  AX, CX
bjs:
	MOVQ $const_hkKindFunction, AX
	MOVQ AX, X3
	MOVQ R9, X4
	PUNPCKLQDQ X4, X3
	JMP  ·handCallJS(SB)
xrealm:
	// A callee of another realm, AX its realm, the running one also numbered: entered in its realm
	// (10.2.1), the realm table's entry of the running realm taking the header's realm words and the
	// callee's realm's giving them, so that its this and the births of its arguments are its realm's.
	// A handoff past the switch switches back (xhandoff); the record's RealmReturnBit, with the
	// caller's realm in bits 48-55, has the callee's return stub switch back.
	CMPQ AX, $0xFF
	JEQ  handoff
	MOVBLZX const_hkRealm(SI), R10
	CMPQ R10, $0xFF
	JEQ  handoff
	MOVL const_hkRealmTab(SI), R12
	TESTL R12, R12
	JEQ  handoff
	LEAQ const_hkBody(SI)(R12*1), R12
	MOVQ AX, R13
	SHLQ $const_hkRealmTabShift, R13
	ADDQ R12, R13
	CMPQ const_hkRealmTabValid(R13), $0
	JEQ  handoff
	SHLQ $const_hkRealmTabShift, R10
	ADDQ R10, R12
	REALMSWAP(R12, R13, R10)
	MOVQ const_hkScratch3(SI), R12
	MOVBLZX const_hkRealm(SI), R10
	SHLQ $48, R10
	ORQ  R10, R12
	BTSQ $63, R12
	MOVQ R12, const_hkScratch3(SI)
	MOVB AL, const_hkRealm(SI)
	JMP  this
refill:
	REFILL(rebump)
	JMP  xhandoff
refill2:
	REFILL(rebump2)
xhandoff:
	BTQ  $63, const_hkScratch3(SI)
	JCC  handoff
	MOVQ const_hkScratch3(SI), R8
	SHRQ $48, R8
	ANDQ $0xFF, R8
	MOVBLZX const_hkRealm(SI), R9
	MOVL const_hkRealmTab(SI), R12
	LEAQ const_hkBody(SI)(R12*1), R12
	MOVQ R8, R13
	SHLQ $const_hkRealmTabShift, R13
	ADDQ R12, R13
	SHLQ $const_hkRealmTabShift, R9
	ADDQ R9, R12
	REALMSWAP(R12, R13, R10)
	MOVB R8, const_hkRealm(SI)
	JMP  handoff
host:
	// A host function whose flags name a builtin kernel: the kernel finishes the call. A generated
	// one, which leaves the scratch words alone, returns to handNativeLand, the site's return kept in
	// hkScratch2 and the function cell and the operands where handGoCall reads them.
	CMPL const_hkFuncKind(SI)(AX*1), $const_hkFuncKindHost
	JNE  handoff
	MOVL const_hkFuncFlags(SI)(AX*1), R9
	SHRL $const_hkNativeShift, R9
	TESTL R9, R9
	JEQ  hostexit
	CMPL R9, $(const_hkHandGenNext+1)
	JEQ  gennext
	CMPL R9, $const_hkNumHand
	JLS  hostkernel
	MOVQ AX, const_hkScratch0(SI)
	MOVQ CX, const_hkScratch1(SI)
	MOVQ R11, const_hkScratch2(SI)
	LEAQ ·handNativeLand+const_hkHandoffLen(SB), R11
hostkernel:
	MOVL R9, AX
	MOVQ const_hkJitCore(SI), R9
	MOVQ -8(R9)(AX*8), R9
	JMP  R9
gennext:
	MOVQ AX, const_hkScratch0(SI)
	MOVQ CX, const_hkScratch1(SI)
	JMP  ·handGenNextHost(SB)
hostexit:
	MOVQ AX, const_hkScratch0(SI)
	MOVQ CX, const_hkScratch1(SI)
	JMP  ·handGoCall(SB)
handoff:
	HANDOFF

// handGoCall makes in place the call of a host function, entered from handCall with the function
// cell and the operands where a host call's exit leaves them (HdrScratch0 and HdrScratch1), or from
// handConstruct, handCallJS and handGetterCall with theirs (GoCallLayouts). goCall makes it, told
// the arena and the exit's handoff: past an answer the code goes on at R11, moved on as the running
// function's code moved, the window and the constant pool moved with the arena; past a decline it takes the exit, the host call mark set where
// the exit makes the call or ends it. The word above the pushes is the return into the trampoline
// that entered the code, so Go's unwinder walks from goCall through this frame to the trampoline's.
TEXT ·handGoCall(SB), NOSPLIT|NOFRAME, $0-0
	NO_LOCAL_POINTERS
	PUSHQ R11
	PUSHQ DX
	PUSHQ DI
	PUSHQ SI
	PUSHQ $0
	PUSHQ $0
	PUSHQ $0
	MOVQ R11, AX
	SUBQ $const_hkHandoffLen, AX
	PUSHQ AX
	PUSHQ SI
	CALL ·goCall(SB)
	POPQ AX
	POPQ AX
	POPQ SI
	POPQ AX
	POPQ R13
	POPQ R12
	POPQ DI
	POPQ DX
	POPQ R11
	ADDQ R13, R11
	MOVQ SI, R13
	SUBQ R12, R13
	ADDQ R13, DI
	ADDQ R13, DX
	TESTB AL, AL
	JEQ  out
	JMP  R11
declined:
	TESTB $const_hkGoCallLayouts, (const_hkScratch1+7)(SI)
	JNE  out
	MOVB $1, const_hkHostCall(SI)
out:
	HANDOFF

// handDefineProp: R[a].name = R[c] as CreateDataProperty, name const b, for a plain, extensible
// object with no scope or typed-array flags (defineOwnProp): with no entry of the name, its append, the
// entry {name, writable | enumerable | configurable, value} at the count, in the direct block or the
// extension cell it falls in (one born and linked at the chain's end when the count opens it), and the
// count one more; with an unboxed entry of those attributes, the value written over its own, the shape
// kept. A direct-block write takes a young or remembered object (mem.Barrier), one past the direct
// block a young one (whose extension cells are young too). An object with a hash index is asked for
// the name there (hand_arm64.s's); the append that makes the index and everything else hands off. X0
// keeps the count.
TEXT ·handDefineProp(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	CMPQ (DI)(R10*1), $const_hkKindObject
	JNE  handoff
	MOVQ 8(DI)(R10*1), AX
	CMPL const_hkObjInt(SI)(AX*1), $0
	JNE  handoff
	TESTL $(const_hkDefineFlags|const_hkChainLink), const_hkObjFlags(SI)(AX*1)
	JNE  handoff
	// R8: the key, name const b, or slot b's for OpDefineIndex (keyComputed, handSetIndex).
	BTQ  $(48+const_hkKeyComputedBit), CX
	JCS  slotkey
	MOVL 8(DX)(R8*1), R8
	JMP  key
slotkey:
	MOVL 8(DI)(R8*1), R8
key:
	// X2: the hash index's ref, 0 for none (hand_arm64.s's handDefineProp).
	MOVL const_hkObjNext(SI)(AX*1), CX
	TESTL CX, CX
	JEQ  hashless
	MOVL const_hkExtHash(SI)(CX*1), CX
hashless:
	MOVQ CX, X2
	TESTL CX, CX
	MOVL const_hkObjCount(SI)(AX*1), CX
	JNE  keyed
	CMPQ CX, $const_hkAppendMax
	JCC  handoff
keyed:
	MOVQ CX, X0
	SHAPESTEP(AX, R8, CX, BX, R12, R13, R10, const_hkDataAttrs, const_hkDataAttrsHi, const_hkDataEdge, shnone)
	// R12: the direct block's capacity, from the cell's size.
	MOVL const_hkCellSize(SI)(AX*1), R12
	CMPL R12, $const_hkObjTotal
	JNE  sized
	MOVL $const_hkDirectProps, R12
	JMP  scan
sized:
	SUBL $const_hkEntriesStart, R12
	MOVL $0xAAAAAAAB, R13
	IMULQ R13, R12
	SHRQ $36, R12
scan:
	// No entry of the name: R10 the block's cell, BX its entry, R13 the block's entries, CX the
	// entries left. A hashless shaped object needs no scan when its shape has the name's transition:
	// only an append of a name a shape lacks makes an edge from it (docs/45).
	MOVQ X2, R10
	TESTQ R10, R10
	JNE  hprobe
	CMPL const_hkObjShape(SI)(AX*1), $0
	JEQ  scanned
	CMPQ const_hkScratch2(SI), $0
	JNE  place
scanned:
	MOVQ AX, R10
	LEAQ const_hkEntriesStart(AX), BX
	MOVQ R12, R13
	TESTQ CX, CX
	JEQ  place
block:
	CMPQ R13, CX
	CMOVQHI CX, R13
	SUBQ R13, CX
entry:
	CMPL (SI)(BX*1), R8
	JEQ  found
	ADDQ $const_hkPropEntry, BX
	DECQ R13
	JNE  entry
	TESTQ CX, CX
	JEQ  place
	CMPQ R10, AX
	JNE  extnext
	MOVL const_hkObjNext(SI)(R10*1), R10
	JMP  linked
extnext:
	MOVL const_hkExtNext(SI)(R10*1), R10
linked:
	TESTL R10, R10
	JEQ  handoff
	LEAQ const_hkExtEntries(R10), BX
	MOVL $const_hkExtProps, R13
	JMP  block
found:
	// The name's entry BX, in the cell R10.
	CMPL 4(SI)(BX*1), $const_hkDataAttrs
	JNE  handoff
	CMPQ const_hkPropValue(SI)(BX*1), $const_hkKindBox
	JEQ  handoff
	CMPQ R10, AX
	JNE  foundext
	REMEMBER(AX, R10, handoff)
	JMP  over
foundext:
	TESTB $const_hkOld, const_hkGCFlags(SI)(AX*1)
	JNE  handoff
over:
	MOVOU (DI)(R9*1), X1
	MOVOU X1, const_hkPropValue(SI)(BX*1)
	JMP  R11
place:
	// BX: where the entry goes.
	MOVQ X0, CX
	CMPQ CX, R12
	JCC  ext
	REMEMBER(AX, R10, handoff)
direct:
	MOVQ AX, R10
	IMUL3Q $const_hkPropEntry, CX, BX
	ADDQ AX, BX
	ADDQ $const_hkEntriesStart, BX
	JMP  write
ext:
	// The entry's extension cell: block (count-capacity)/ExtProps of the chain (R12), slot the rest
	// (R13); R10 walks the chain, BX the word naming the next cell.
	TESTB $const_hkOld, const_hkGCFlags(SI)(AX*1)
	JNE  handoff
	MOVQ CX, R13
	SUBQ R12, R13
	MOVQ R13, R12
	SHRQ $3, R12
	ANDQ $7, R13
	MOVQ AX, R10
hop:
	CMPQ R10, AX
	JNE  hopext
	LEAQ const_hkObjNext(R10), BX
	JMP  hopread
hopext:
	LEAQ const_hkExtNext(R10), BX
hopread:
	MOVL (SI)(BX*1), CX
	TESTL CX, CX
	JNE  hoplinked
	// The chain ends here: only a new block's first slot opens a cell.
	TESTQ R12, R12
	JNE  handoff
	TESTQ R13, R13
	JNE  handoff
rebump:
	MOVQ const_hkHeapNext(SI), CX
	LEAQ const_hkExtTotal(CX), R10
	CMPQ R10, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ R10, const_hkHeapNext(SI)
	MOVQ $const_hkExtHeader, R10
	MOVQ R10, (SI)(CX*1)
	LEAQ 8(CX), R10
	MOVL $(const_hkExtTotal/8-1), R12
zero:
	MOVQ $0, (SI)(R10*1)
	ADDQ $8, R10
	DECQ R12
	JNE  zero
	MOVL CX, (SI)(BX*1)
hoplinked:
	MOVQ CX, R10
	DECQ R12
	JGE  hop
	IMUL3Q $const_hkPropEntry, R13, BX
	ADDQ R10, BX
	ADDQ $const_hkExtEntries, BX
write:
	MOVL R8, (SI)(BX*1)
	MOVL $const_hkDataAttrs, 4(SI)(BX*1)
	MOVOU (DI)(R9*1), X1
	MOVOU X1, const_hkPropValue(SI)(BX*1)
	INCL const_hkObjCount(SI)(AX*1)
	MOVL const_hkScratch2(SI), CX
	MOVL CX, const_hkObjShape(SI)(AX*1)
	MOVQ X2, CX
	TESTQ CX, CX
	JNE  hput
	JMP  R11
hprobe:
	// The name absent from the index R10, which has room: R13 the bucket, BX the mask.
	MOVL const_hkPHUsed(SI)(R10*1), R13
	INCL R13
	SHLL $2, R13
	MOVL const_hkPHCap(SI)(R10*1), BX
	LEAL (BX)(BX*2), BX
	CMPL R13, BX
	JCC  handoff
	MOVL const_hkPHCap(SI)(R10*1), BX
	DECL BX
	MOVL R8, R13
	IMUL3L $-1640531535, R13, R13
	ANDL BX, R13
	MOVQ R12, X1
hbucket:
	LEAQ (R13)(R13*2), R12
	SHLQ $2, R12
	ADDQ R10, R12
	MOVL const_hkPHBuckets(SI)(R12*1), CX
	TESTL CX, CX
	JEQ  hroom
	CMPL CX, R8
	JEQ  hfound
	INCL R13
	ANDL BX, R13
	JMP  hbucket
hfound:
	MOVL (const_hkPHBuckets+4)(SI)(R12*1), R10
	MOVL (const_hkPHBuckets+8)(SI)(R12*1), BX
	LEAQ const_hkBody(R10)(BX*1), BX
	CMPL (SI)(BX*1), R8
	JNE  handoff
	JMP  found
hroom:
	MOVQ X1, R12
	JMP  place
hput:
	// The entry BX of the cell R10 into the probe's first empty bucket (CX the index, AX the bucket).
	MOVL const_hkPHCap(SI)(CX*1), R12
	DECL R12
	MOVL R8, R13
	IMUL3L $-1640531535, R13, R13
	ANDL R12, R13
hslot:
	LEAQ (R13)(R13*2), AX
	SHLQ $2, AX
	ADDQ CX, AX
	CMPL const_hkPHBuckets(SI)(AX*1), $0
	JEQ  hfree
	INCL R13
	ANDL R12, R13
	JMP  hslot
hfree:
	MOVL R8, const_hkPHBuckets(SI)(AX*1)
	MOVL R10, const_hkPHBuckets+4(SI)(AX*1)
	SUBQ R10, BX
	SUBQ $const_hkBody, BX
	MOVL BX, const_hkPHBuckets+8(SI)(AX*1)
	INCL const_hkPHUsed(SI)(CX*1)
	JMP  R11
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handGetGlobal: R[a] = the global name const b, through the module's global box cache, whose cell
// R8 holds: an entry of the live generation names the binding's box, whose value it reads, or an
// accessor's cell, whose getter handGetterCall calls with this the global object (an undefined getter
// answers undefined), or for a realm whose global forwards its reads, the {kind, payload} it reads,
// the forward object reading as the global. A stale entry and the TDZ sentinel hand off, and the step
// recaches (maybeCacheGlobal).
TEXT ·handGetGlobal(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R9
	SHRQ $16, R9
	ANDQ $0xFFFF, R9
	LEAQ (R8)(R9*8), R9
	MOVL const_hkGCacheSeen(SI)(R9*1), AX
	ANDL $const_hkGCacheDataMask, AX
	CMPL AX, const_hkGCacheGen(SI)(R8*1)
	JNE  accessor
	MOVL const_hkGCacheBox(SI)(R9*1), AX
	CMPQ const_hkBody(SI)(AX*1), $const_hkKindMissing
	JEQ  handoff
	MOVOU const_hkBody(SI)(AX*1), X0
	SLOTA
	MOVOU X0, (DI)(R10*1)
	JMP  R11
accessor:
	MOVL const_hkGCacheGen(SI)(R8*1), AX
	ORL  $const_hkGCacheAccessor, AX
	CMPL AX, const_hkGCacheSeen(SI)(R9*1)
	JNE  forward
	MOVL const_hkGCacheBox(SI)(R9*1), AX
	CMPQ const_hkAccGetter(SI)(AX*1), $const_hkKindUndef
	JEQ  undef
	BTSQ $const_hkOpsGlobal, CX
	MOVQ CX, X1
	JMP  ·handGetterCall(SB)
undef:
	SLOTA
	MOVQ $const_hkKindUndef, (DI)(R10*1)
	MOVQ $0, 8(DI)(R10*1)
	JMP  R11
forward:
	ORL  $const_hkGCacheWritable, AX
	CMPL AX, const_hkGCacheSeen(SI)(R9*1)
	JNE  handoff
	MOVL const_hkGCacheBox(SI)(R9*1), R9
	MOVQ const_hkBody(SI)(R9*1), AX
	CMPQ AX, $const_hkKindMissing
	JEQ  handoff
	MOVQ (const_hkBody+8)(SI)(R9*1), R9
	CMPQ AX, $const_hkKindObject
	JNE  fstore
	MOVL const_hkGCacheForward(SI)(R8*1), R12
	CMPQ R12, R9
	JNE  fstore
	MOVQ const_hkGlobalVal(SI), R9
fstore:
	SLOTA
	MOVQ AX, (DI)(R10*1)
	MOVQ R9, 8(DI)(R10*1)
	JMP  R11
handoff:
	HANDOFF

// handSetGlobal: the global name const a = R[b], an assignment, through the module's global box
// cache, whose cell R8 holds: an entry of the live generation with the writable bit names a writable
// data binding's box, which takes the value in place (a reference only into a young box). A stale or
// non-writable entry, and a lexical binding's box still in its dead zone, hand off.
TEXT ·handSetGlobal(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R9
	ANDQ $0xFFFF, R9
	LEAQ (R8)(R9*8), R9
	MOVL const_hkGCacheGen(SI)(R8*1), AX
	ORL  $const_hkGCacheWritable, AX
	CMPL AX, const_hkGCacheSeen(SI)(R9*1)
	JNE  handoff
	MOVL const_hkGCacheBox(SI)(R9*1), AX
	CMPQ const_hkBody(SI)(AX*1), $const_hkKindMissing
	JEQ  handoff
	MOVQ CX, R8
	SHRQ $16, R8
	ANDQ $0xFFFF, R8
	SHLQ $4, R8
	STOREBOX

// handNewObject: R[a] = a new empty plain object of direct capacity b (value.PlainCap), bumped from
// the allocation buffer: its header, the header words and each direct entry's name and flags zeroed
// (what a reader looks at before an append writes the rest), its prototype Object.prototype. A full
// buffer hands off.
TEXT ·handNewObject(SB), NOSPLIT|NOFRAME, $0-0
	SLOTA
	MOVQ CX, R9
	SHRQ $16, R9
	ANDQ $0xFFFF, R9
	IMUL3Q $const_hkPropEntry, R9, R9
	ADDQ $const_hkEntriesStart, R9
rebump:
	MOVQ const_hkHeapNext(SI), AX
	LEAQ (AX)(R9*1), R8
	CMPQ R8, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ R8, const_hkHeapNext(SI)
	SHLQ $32, R9
	ORQ  $const_hkTagObject, R9
	MOVQ R9, (SI)(AX*1)
	MOVQ $0, 8(SI)(AX*1)
	MOVQ $0, 16(SI)(AX*1)
	MOVQ $0, 24(SI)(AX*1)
	LEAQ const_hkEntriesStart(AX), R8
	SHRQ $16, CX
	ANDQ $0xFFFF, CX
zero:
	MOVQ $0, (SI)(R8*1)
	ADDQ $const_hkPropEntry, R8
	DECQ CX
	JNE  zero
	MOVL const_hkObjectProto(SI), R9
	MOVL R9, const_hkObjProto(SI)(AX*1)
	MOVQ $const_hkKindObject, (DI)(R10*1)
	MOVQ AX, 8(DI)(R10*1)
	JMP  R11
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handGetLength: handGetProp for the name "length" (hand_arm64.s's handGetLength): an array's, a
// typed array's or a flat ASCII string's length, anything else handGetProp's.
TEXT ·handGetLength(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R9
	SHRQ $16, R9
	ANDQ $0xFFFF, R9
	SHLQ $4, R9
	MOVQ (DI)(R9*1), AX
	CMPQ AX, $const_hkKindObject
	JNE  string
	MOVL 8(DI)(R9*1), R12
	MOVL const_hkObjInt(SI)(R12*1), R9
	TESTL R9, R9
	JEQ  generic
	MOVBLZX (SI)(R9*1), AX
	CMPL AX, $const_hkTagElements
	JEQ  array
	CMPL AX, $const_hkTagTypedArray
	JEQ  typed
	CMPL AX, $const_hkTagArrayDict
	JNE  generic
array:
	MOVL const_hkElemLength(SI)(R9*1), AX
	JMP  number
typed:
	TESTL $const_hkTAShadowed, const_hkObjFlags(SI)(R12*1)
	JNE  generic
	MOVL const_hkObjProto(SI)(R12*1), AX
	TESTL AX, AX
	JEQ  generic
	MOVL const_hkObjFlags(SI)(AX*1), R13
	ANDL $(const_hkTAKindProto|const_hkTAShadowed), R13
	CMPL R13, $const_hkTAKindProto
	JNE  generic
	// Up the kind prototypes (a subclass's, Buffer.prototype) to %TypedArray%.prototype.
chain:
	MOVL const_hkObjProto(SI)(AX*1), AX
	TESTL AX, AX
	JEQ  generic
	MOVL const_hkObjFlags(SI)(AX*1), R13
	ANDL $(const_hkTAProto|const_hkTAKindProto|const_hkTAShadowed), R13
	CMPL R13, $const_hkTAKindProto
	JEQ  chain
	CMPL R13, $const_hkTAProto
	JNE  generic
	TESTL $1, const_hkTAFlags(SI)(R9*1)
	JNE  generic
	MOVL const_hkTABuffer(SI)(R9*1), AX
	MOVL const_hkObjInt(SI)(AX*1), AX
	MOVL const_hkABFlags(SI)(AX*1), R13
	XORL AX, AX
	TESTL $const_hkABDetached, R13
	JNE  number
	TESTL $const_hkABNotFixed, R13
	JNE  generic
	MOVL const_hkTALen(SI)(R9*1), AX
number:
	CVTSQ2SD AX, X0
	SLOTA
	MOVQ $0, (DI)(R10*1)
	MOVSD X0, 8(DI)(R10*1)
	JMP  R11
string:
	CMPQ AX, $const_hkKindString
	JNE  generic
	MOVL 8(DI)(R9*1), R12
	CMPB (SI)(R12*1), $const_hkTagString
	JNE  generic
	MOVWLZX const_hkStrAux(SI)(R12*1), AX
	ANDL $const_hkAsciiMask, AX
	CMPL AX, $const_hkAsciiYes
	JNE  generic
	MOVL const_hkBody(SI)(R12*1), AX
	JMP  number
generic:
	JMP  ·handGetProp(SB)

// handGetIndex: R[a] = R[b][R[c]], as the bytecode tier's opGetIndex reads it: hand_arm64.s's
// handGetIndex, which says what it answers. Refs stay arena offsets, addressed through SI.
TEXT ·handGetIndex(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, X1
	SLOTS
	BTQ  $48, CX
	JCS  has
	MOVQ (DI)(R8*1), AX
	CMPQ AX, $const_hkKindString
	JEQ  string
	CMPQ AX, $const_hkKindObject
	JEQ  object
	CMPQ AX, $const_hkKindFunction
	JNE  handoff
object:
	MOVL 8(DI)(R8*1), R12
	MOVQ (DI)(R9*1), AX
	TESTQ AX, AX
	JEQ  number
	CMPQ AX, $const_hkKindSymbol
	JEQ  symbol
	CMPQ AX, $const_hkKindString
	JNE  handoff
	// A name, flat: its interned cell (the key's own, or the intern table's), a property read unless
	// it is a canonical numeric string.
	MOVL 8(DI)(R9*1), BX
	CMPB (SI)(BX*1), $const_hkTagString
	JEQ  flatkey
	CMPB (SI)(BX*1), $const_hkTagConsString
	JNE  handoff
	CMPL const_hkConsRight(SI)(BX*1), $0
	JNE  handoff
	MOVL const_hkConsLeft(SI)(BX*1), BX
	CMPB (SI)(BX*1), $const_hkTagString
	JNE  handoff
flatkey:
	MOVWLZX const_hkStrAux(SI)(BX*1), AX
	TESTL $const_hkStrInterned, AX
	JEQ  intern
canon:
	// A canonical numeric string walks uncached (hand_arm64.s's handGetIndex).
	TESTL $const_hkStrCanonNumeric, AX
	JNE  named
	// CX: the name's selector (hand_arm64.s's handGetIndex).
	XORL CX, CX
	CMPL const_hkLengthKey(SI), BX
	JNE  ktail
	MOVL $(const_hkKeyLength|const_hkKeyMeta), CX
	JMP  keyed
ktail:
	MOVL const_hkBody(SI)(BX*1), AX
	CMPL AX, $4
	JEQ  ktmeta
	CMPL AX, $6
	JEQ  ktfirst
	CMPL AX, $9
	JNE  keyed
ktfirst:
	MOVBLZX const_hkStrBytes(SI)(BX*1), AX
	CMPL AX, $99
	JEQ  ktset
	CMPL AX, $97
	JEQ  ktset
	CMPL AX, $112
	JNE  keyed
ktset:
	ORL  $const_hkKeyTail, CX
	JMP  keyed
ktmeta:
	CMPL const_hkNameKey(SI), BX
	JNE  keyed
	ORL  $const_hkKeyMeta, CX
keyed:
	// The keyed inline cache (mem.HdrKeyedIC): the key's entry R8 (an IC entry's base, index R9).
	MOVL const_hkKeyedIC(SI), R10
	TESTL R10, R10
	JNE  kentry
	MOVL CX, AX
	ORL  $const_hkKeyComputed, AX
	JMP  walk
kentry:
	MOVL $const_hkPHMul, R9
	IMULL BX, R9
	SHRL $const_hkKeyedShift, R9
	IMUL3Q $const_hkICEntry, R9, R8
	ADDQ R10, R8
	LEAQ const_hkKeyedKeys(R10)(R9*4), R13
	CMPL (SI)(R13*1), BX
	JEQ  kprobe
	MOVL BX, (SI)(R13*1)
	LEAQ const_hkBody(SI)(R8*1), R13
	ICEMPTY(R13)
	JMP  kwalk
kprobe:
	// A plain receiver's or a function's (handGetProp's fnrecv).
	MOVL const_hkObjInt(SI)(R12*1), AX
	TESTL AX, AX
	JEQ  kplain
	MOVBLZX (SI)(AX*1), AX
	CMPL AX, $const_hkTagFuncCell
	JNE  kwalk
kplain:
	// The index's entry, in the direct block while its offset is below the block's size (the cell's
	// size past the entries' start: a plain cell's capacity is its own).
	MOVL const_hkCellSize(SI)(R12*1), R13
	SUBQ $const_hkEntriesStart, R13
	MOVL const_hkICIndex(SI)(R8*1), AX
	IMUL3Q $const_hkPropEntry, AX, AX
	CMPQ AX, R13
	JCC  kext
	ADDQ R12, AX
	CMPL const_hkEntName(SI)(AX*1), BX
	JNE  kwalk
kown:
	TESTL $(const_hkPropAccessor|const_hkPropHidden), const_hkEntFlags(SI)(AX*1)
	JNE  kwalk
	LEAQ const_hkEntValue(AX), R13
	JMP  kvalue
kext:
	// An index past the direct block, below the count: the entry in the extension cell it falls in,
	// AX its offset past the direct block's end (handGetProp's ownext).
	SUBQ R13, AX
	MOVL const_hkICIndex(SI)(R8*1), R13
	CMPL R13, const_hkObjCount(SI)(R12*1)
	JCC  kwalk
	MOVL const_hkObjNext(SI)(R12*1), R13
kcell:
	TESTL R13, R13
	JEQ  kwalk
	CMPQ AX, $(const_hkExtProps*const_hkPropEntry)
	JCS  kxentry
	SUBQ $(const_hkExtProps*const_hkPropEntry), AX
	MOVL const_hkExtNext(SI)(R13*1), R13
	JMP  kcell
kxentry:
	LEAQ const_hkExtEntries(R13)(AX*1), AX
	CMPL (SI)(AX*1), BX
	JNE  kwalk
	TESTL $(const_hkPropAccessor|const_hkPropHidden), 4(SI)(AX*1)
	JNE  kwalk
	LEAQ const_hkPropValue(AX), R13
kvalue:
	CMPQ (SI)(R13*1), $const_hkKindBox
	JNE  kload
	MOVL 8(SI)(R13*1), R13
	ADDQ $const_hkBody, R13
kload:
	CMPQ (SI)(R13*1), $const_hkKindMissing
	JEQ  handoff
	MOVOU (SI)(R13*1), X0
	MOVQ X1, CX
	SLOTA
	MOVOU X0, (DI)(R10*1)
	JMP  R11
kwalk:
	IMUL3Q $const_hkICEntry, R9, AX
	ADDQ R10, AX
	MOVQ AX, const_hkScratch1(SI)
	MOVQ X1, AX
	MOVL AX, AX
	SHLQ $32, R9
	ORQ  R9, AX
	SHLQ $48, CX
	ORQ  CX, AX
	MOVQ AX, X1
	XORL R13, R13
	JMP  ·handPropWalk(SB)
named:
	MOVL $(const_hkKeyComputed|const_hkKeyTail), AX
	CMPL const_hkNameKey(SI), BX
	JEQ  nmeta
	CMPL const_hkLengthKey(SI), BX
	JNE  walk
	ORL  $const_hkKeyLength, AX
nmeta:
	ORL  $const_hkKeyMeta, AX
walk:
	// Slots a and b kept: the receiver is a getter's this.
	MOVQ X1, CX
	MOVL CX, CX
	SHLQ $48, AX
	ORQ  AX, CX
	MOVQ CX, X1
	XORL R13, R13
	JMP  ·handPropWalk(SB)
intern:
	// The intern table (mem.HdrInternHash) probed as internHashLookup does: the FNV-1a hash of the
	// bytes, then each bucket's hash and the name it holds. A name it lacks is no object's property
	// name: the walk finds nothing, unless the name could be a canonical numeric string (it starts
	// with a digit, '-', 'I' or 'N'), which hands off. R10: the index, AX the hash, R9 the bucket, R13
	// the probes left; X2-X4 keep those three over a compare.
	MOVL const_hkInternHash(SI), R10
	TESTL R10, R10
	JEQ  handoff
	MOVL const_hkBody(SI)(BX*1), CX
	LEAQ const_hkStrBytes(SI)(BX*1), R8
	MOVL $const_hkFNVBasis, AX
ihash:
	TESTQ CX, CX
	JEQ  iprobe
	MOVBLZX (R8), R9
	XORL R9, AX
	IMUL3L $const_hkFNVPrime, AX, AX
	INCQ R8
	DECQ CX
	JMP  ihash
iprobe:
	MOVL const_hkIHCap(SI)(R10*1), R13
	LEAL -1(R13), R9
	ANDL AX, R9
ibucket:
	TESTL R13, R13
	JEQ  iabsent
	LEAQ const_hkIHBuckets(R10)(R9*8), R8
	MOVL 4(SI)(R8*1), CX
	TESTL CX, CX
	JEQ  iabsent
	CMPL (SI)(R8*1), AX
	JNE  inext
	// The bucket's name (CX) against the key: lengths, then bytes.
	MOVL const_hkBody(SI)(CX*1), R8
	CMPL R8, const_hkBody(SI)(BX*1)
	JNE  inext
	MOVQ AX, X2
	MOVQ R9, X3
	MOVQ R13, X4
	LEAQ const_hkStrBytes(SI)(CX*1), AX
	LEAQ const_hkStrBytes(SI)(BX*1), R9
icmp:
	TESTQ R8, R8
	JEQ  ifound
	MOVBLZX (AX), R13
	CMPB R13, (R9)
	JNE  imiss
	INCQ AX
	INCQ R9
	DECQ R8
	JMP  icmp
imiss:
	MOVQ X2, AX
	MOVQ X3, R9
	MOVQ X4, R13
inext:
	INCL R9
	MOVL const_hkIHCap(SI)(R10*1), R8
	DECL R8
	ANDL R8, R9
	DECL R13
	JMP  ibucket
ifound:
	MOVQ CX, BX
	MOVQ X1, AX
	BTQ  $63, AX
	JCS  named
	MOVWLZX const_hkStrAux(SI)(BX*1), AX
	JMP  canon
iabsent:
	MOVQ X1, AX
	BTQ  $63, AX
	JCS  nabsent
	MOVL const_hkBody(SI)(BX*1), CX
	TESTL CX, CX
	JEQ  named
	MOVBLZX const_hkStrBytes(SI)(BX*1), CX
	LEAL -48(CX), AX
	CMPL AX, $10
	JCS  handoff
	CMPL CX, $45
	JEQ  handoff
	CMPL CX, $73
	JEQ  handoff
	CMPL CX, $78
	JEQ  handoff
	JMP  named
symbol:
	// A private symbol's element is a hidden own one (privateSymGet).
	MOVL 8(DI)(R9*1), BX
	TESTW $const_hkSymPrivate, const_hkStrAux(SI)(BX*1)
	JNE  private
	MOVL $const_hkKeySymbol, CX
	JMP  keyed
private:
	JMP  ·handPrivSymGet(SB)
number:
	// R13: the index, from a Number that is one.
	MOVSD 8(DI)(R9*1), X0
	CVTTSD2SQ X0, R13
	CVTSQ2SD R13, X2
	UCOMISD X0, X2
	JNE  handoff
	JPS  handoff
	TESTQ R13, R13
	JLT  handoff
	MOVL $0xFFFFFFFF, AX
	CMPQ R13, AX
	JCC  handoff
	MOVL const_hkObjInt(SI)(R12*1), AX
	TESTL AX, AX
	JEQ  plain
	MOVBLZX (SI)(AX*1), CX
	CMPL CX, $const_hkTagTypedArray
	JEQ  typed
	CMPL CX, $const_hkTagArguments
	JEQ  args
	CMPL CX, $const_hkTagElements
	JNE  handoff
	MOVL const_hkElemLength(SI)(AX*1), CX
	CMPQ R13, CX
	JCC  absent
	MOVL const_hkElemCap(SI)(AX*1), CX
	CMPQ R13, CX
	JCC  handoff
	MOVBLZX const_hkElemFmt(SI)(AX*1), CX
	TESTL $const_hkElemStride8, CX
	JNE  stride8
	SHLQ $4, R13
	ADDQ AX, R13
	MOVQ const_hkElemSlots(SI)(R13*1), R9
	CMPQ R9, $const_hkKindMissing
	JEQ  absent
	CMPQ R9, $const_hkKindElemDesc
	JEQ  handoff
	CMPQ R9, $const_hkKindSmi
	JEQ  handoff
	MOVOU const_hkElemSlots(SI)(R13*1), X0
	MOVOU X0, (DI)(R10*1)
	JMP  R11
stride8:
	SHLQ $3, R13
	ADDQ AX, R13
	MOVQ const_hkElemSlots8(SI)(R13*1), R9
	TESTL $const_hkElemDouble, CX
	JNE  store
	MOVLQSX R9, R9
	JMP  int
absent:
	// Past the length or at a hole: undefined while neither the array nor its prototype's chain
	// holds an indexed property.
	TESTL $const_hkHasIndexed, const_hkObjFlags(SI)(R12*1)
	JNE  handoff
	MOVL const_hkObjProto(SI)(R12*1), CX
	CMPL const_hkIdxFreeProto(SI), CX
	JEQ  undefined
	// Or proved now, as handSetIndex's hole proves it, and named there.
	MOVL CX, AX
chain:
	TESTL AX, AX
	JEQ  clean
	TESTL $const_hkHasIndexed, const_hkObjFlags(SI)(AX*1)
	JNE  handoff
	MOVL const_hkObjInt(SI)(AX*1), BX
	TESTL BX, BX
	JEQ  up
	CMPB (SI)(BX*1), $const_hkTagElements
	JNE  handoff
	CMPL const_hkElemLength(SI)(BX*1), $0
	JNE  handoff
up:
	MOVL const_hkObjProto(SI)(AX*1), AX
	JMP  chain
clean:
	MOVQ CX, const_hkIdxFreeProto(SI)
undefined:
	MOVQ $const_hkKindUndef, (DI)(R10*1)
	MOVQ $0, 8(DI)(R10*1)
	JMP  R11
typed:
	// AX: the view's cell, R13 the index; CX its buffer's cell.
	TESTL $1, const_hkTAFlags(SI)(AX*1)
	JNE  handoff
	MOVL const_hkTABuffer(SI)(AX*1), CX
	MOVL const_hkObjInt(SI)(CX*1), CX
	MOVL const_hkABFlags(SI)(CX*1), R9
	TESTL $const_hkABDetached, R9
	JNE  undefined
	TESTL $const_hkABNotInline, R9
	JNE  handoff
	MOVL const_hkTALen(SI)(AX*1), R9
	CMPQ R13, R9
	JCC  undefined
	MOVL const_hkTAOffset(SI)(AX*1), R9
	LEAQ const_hkABData(CX)(R9*1), CX
	MOVL const_hkTAKind(SI)(AX*1), R9
	CMPL R9, $const_hkTAUint8
	JEQ  u8
	CMPL R9, $const_hkTAInt8
	JEQ  i8
	CMPL R9, $const_hkTAUint8Clamped
	JEQ  u8
	CMPL R9, $const_hkTAInt16
	JEQ  i16
	CMPL R9, $const_hkTAUint16
	JEQ  u16
	CMPL R9, $const_hkTAInt32
	JEQ  i32
	CMPL R9, $const_hkTAUint32
	JEQ  u32
	CMPL R9, $const_hkTAFloat32
	JEQ  f32
	CMPL R9, $const_hkTAFloat64
	JNE  handoff
	LEAQ (CX)(R13*8), CX
	MOVQ (SI)(CX*1), R9
	JMP  store
f32:
	LEAQ (CX)(R13*4), CX
	MOVSS (SI)(CX*1), X0
	CVTSS2SD X0, X0
	MOVQ X0, R9
	JMP  store
u8:
	ADDQ R13, CX
	MOVBLZX (SI)(CX*1), R9
	JMP  int
i8:
	ADDQ R13, CX
	MOVBQSX (SI)(CX*1), R9
	JMP  int
u16:
	LEAQ (CX)(R13*2), CX
	MOVWLZX (SI)(CX*1), R9
	JMP  int
i16:
	LEAQ (CX)(R13*2), CX
	MOVWQSX (SI)(CX*1), R9
	JMP  int
u32:
	LEAQ (CX)(R13*4), CX
	MOVL (SI)(CX*1), R9
	JMP  int
i32:
	LEAQ (CX)(R13*4), CX
	MOVLQSX (SI)(CX*1), R9
int:
	CVTSQ2SD R9, X0
	MOVQ X0, R9
store:
	MOVQ $0, (DI)(R10*1)
	MOVQ R9, 8(DI)(R10*1)
	JMP  R11
string:
	// An ASCII string's character at an index below its length, from the one-character table.
	CMPQ (DI)(R9*1), $0
	JNE  handoff
	MOVSD 8(DI)(R9*1), X0
	CVTTSD2SQ X0, R13
	CVTSQ2SD R13, X2
	UCOMISD X0, X2
	JNE  handoff
	JPS  handoff
	TESTQ R13, R13
	JLT  handoff
	MOVL 8(DI)(R8*1), AX
	CMPB (SI)(AX*1), $const_hkTagString
	JNE  handoff
	MOVL const_hkBody(SI)(AX*1), CX
	CMPQ R13, CX
	JCC  past
	MOVWLZX const_hkStrAux(SI)(AX*1), CX
	ANDL $const_hkAsciiMask, CX
	CMPL CX, $const_hkAsciiYes
	JNE  handoff
	ADDQ R13, AX
	MOVBLZX const_hkStrBytes(SI)(AX*1), AX
	MOVL const_hkCharTable(SI), CX
	TESTL CX, CX
	JEQ  handoff
	LEAQ (CX)(AX*4), CX
	MOVL const_hkBody(SI)(CX*1), CX
	TESTL CX, CX
	JEQ  handoff
	MOVQ $const_hkKindString, (DI)(R10*1)
	MOVQ CX, 8(DI)(R10*1)
	JMP  R11
past:
	// At or past its length in bytes, which no string has fewer of than code units: undefined while
	// %String.prototype%, a String of "", and its chain hold no indexed property.
	MOVL const_hkRealmProtos(SI), CX
	TESTL CX, CX
	JEQ  handoff
	MOVL const_hkRealmStringProto(SI)(CX*1), AX
	TESTL AX, AX
	JEQ  handoff
	TESTL $const_hkHasIndexed, const_hkObjFlags(SI)(AX*1)
	JNE  handoff
	MOVL const_hkObjProto(SI)(AX*1), CX
	CMPL const_hkIdxFreeProto(SI), CX
	JEQ  undefined
	MOVL CX, AX
	JMP  chain
args:
	// An arguments object's index i: the entry its birth put at i+1 (buildArgsObject), in the direct
	// block, while that entry is still named i and data, a mapped one's value through its box.
	CMPQ R13, $(const_hkDirectProps-1)
	JCC  handoff
	LEAQ 1(R13), CX
	CMPL CX, const_hkObjCount(SI)(R12*1)
	JCC  handoff
	IMUL3Q $const_hkPropEntry, CX, CX
	LEAQ const_hkEntriesStart(R12)(CX*1), CX
	MOVL (SI)(CX*1), AX
	CMPL const_hkBody(SI)(AX*1), $1
	JNE  handoff
	MOVBLZX const_hkStrBytes(SI)(AX*1), AX
	SUBL $48, AX
	CMPQ AX, R13
	JNE  handoff
	TESTL $(const_hkPropAccessor|const_hkPropHidden), 4(SI)(CX*1)
	JNE  handoff
	ADDQ $const_hkPropValue, CX
	CMPQ (SI)(CX*1), $const_hkKindBox
	JNE  argvalue
	MOVL 8(SI)(CX*1), CX
	ADDQ $const_hkBody, CX
argvalue:
	CMPQ (SI)(CX*1), $const_hkKindMissing
	JEQ  handoff
	MOVOU (SI)(CX*1), X0
	MOVOU X0, (DI)(R10*1)
	JMP  R11
has:
	// Selector 1 is OpArrayHas (hand_arm64.s's handGetIndex).
	CMPQ (DI)(R8*1), $const_hkKindObject
	JNE  handoff
	CMPQ (DI)(R9*1), $0
	JNE  handoff
	MOVSD 8(DI)(R9*1), X0
	CVTTSD2SQ X0, R13
	TESTQ R13, R13
	JLT  handoff
	CVTSQ2SD R13, X2
	UCOMISD X0, X2
	JNE  handoff
	JPS  handoff
	MOVL $0xFFFFFFFF, AX
	CMPQ R13, AX
	JCC  handoff
	MOVL 8(DI)(R8*1), R12
	MOVL const_hkObjInt(SI)(R12*1), AX
	TESTL AX, AX
	JEQ  handoff
	CMPB (SI)(AX*1), $const_hkTagElements
	JNE  handoff
	CMPL R13, const_hkElemLength(SI)(AX*1)
	JCC  hgone
	CMPL R13, const_hkElemCap(SI)(AX*1)
	JCC  handoff
	TESTB $const_hkElemStride8, const_hkElemFmt(SI)(AX*1)
	JNE  hyes
	SHLQ $4, R13
	ADDQ AX, R13
	CMPQ const_hkElemSlots(SI)(R13*1), $const_hkKindMissing
	JEQ  hgone
hyes:
	MOVL $1, AX
	JMP  hset
hgone:
	TESTL $const_hkHasIndexed, const_hkObjFlags(SI)(R12*1)
	JNE  handoff
	MOVL const_hkObjProto(SI)(R12*1), CX
	CMPL const_hkIdxFreeProto(SI), CX
	JEQ  hno
	MOVL CX, AX
hchain:
	TESTL AX, AX
	JEQ  hclean
	TESTL $const_hkHasIndexed, const_hkObjFlags(SI)(AX*1)
	JNE  handoff
	MOVL const_hkObjInt(SI)(AX*1), BX
	TESTL BX, BX
	JEQ  hup
	CMPB (SI)(BX*1), $const_hkTagElements
	JNE  handoff
	CMPL const_hkElemLength(SI)(BX*1), $0
	JNE  handoff
hup:
	MOVL const_hkObjProto(SI)(AX*1), AX
	JMP  hchain
hclean:
	MOVQ CX, const_hkIdxFreeProto(SI)
hno:
	XORL AX, AX
hset:
	MOVQ $const_hkKindBool, (DI)(R10*1)
	MOVQ AX, 8(DI)(R10*1)
	JMP  R11
plain:
	// A plain object's index is a name (hand_arm64.s's handGetIndex), bit 63 of X1 marking the search.
	MOVL const_hkObjProto(SI)(R12*1), CX
	CMPL const_hkIdxFreeProto(SI), CX
	JEQ  digits
	MOVL CX, AX
pchain:
	TESTL AX, AX
	JEQ  pclean
	TESTL $const_hkHasIndexed, const_hkObjFlags(SI)(AX*1)
	JNE  handoff
	MOVL const_hkObjInt(SI)(AX*1), BX
	TESTL BX, BX
	JEQ  pup
	CMPB (SI)(BX*1), $const_hkTagElements
	JNE  handoff
	CMPL const_hkElemLength(SI)(BX*1), $0
	JNE  handoff
pup:
	MOVL const_hkObjProto(SI)(AX*1), AX
	JMP  pchain
pclean:
	MOVQ CX, const_hkIdxFreeProto(SI)
digits:
	// The digits of R13 in a string cell at hkScratch0 (BX), CX of them: n/10 as n*0xCCCCCCCD>>35.
	MOVQ R13, AX
	MOVL $1, CX
	MOVL $0xCCCCCCCD, R8
dcount:
	IMULQ R8, AX
	SHRQ $35, AX
	TESTQ AX, AX
	JEQ  dput0
	INCL CX
	JMP  dcount
dput0:
	MOVL $const_hkScratch0, BX
	MOVL CX, const_hkBody(SI)(BX*1)
	LEAQ const_hkStrBytes(BX)(CX*1), R9
	MOVQ R13, AX
dput:
	MOVQ AX, R10
	IMULQ R8, AX
	SHRQ $35, AX
	LEAQ (AX)(AX*4), R13
	SHLQ $1, R13
	SUBQ R13, R10
	ADDL $48, R10
	DECQ R9
	MOVB R10, (SI)(R9*1)
	TESTQ AX, AX
	JNE  dput
	MOVQ X1, AX
	BTSQ $63, AX
	MOVQ AX, X1
	JMP  intern
nabsent:
	ANDQ $0xFFFF, AX
	SHLQ $4, AX
	MOVQ $const_hkKindUndef, (DI)(AX*1)
	MOVQ $0, 8(DI)(AX*1)
	JMP  R11
handoff:
	HANDOFF

// handSetIndex: R[a][R[b]] = R[c] for an array (its internal cell an elements cell, the object no
// protector watches) and a Number that is an index below its length and capacity holding an element,
// as setArrayElem does: a 16-byte slot written as is (a value other than a Number marking the format
// holey, a reference only into a young cell, mem.Barrier), a double cell's 8-byte slot a Number's f64;
// or one at the length, appended (handAppend). A hole, an element descriptor, an int32 cell, an index
// past the length and every other case hand off.
TEXT ·handSetIndex(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	BTQ  $48, CX
	JCS  define
	// A symbol key, not a private one, is a property write (handPropSet).
	CMPQ (DI)(R8*1), $const_hkKindString
	JEQ  name
	CMPQ (DI)(R8*1), $const_hkKindSymbol
	JNE  element
	MOVL 8(DI)(R8*1), BX
	TESTW $const_hkSymPrivate, const_hkStrAux(SI)(BX*1)
	JNE  private
	MOVL $const_hkKeySymbol, AX
	JMP  sset
private:
	JMP  ·handPrivSymSet(SB)
name:
	// So is an interned name, as handSetProp writes a name const, unless it is a canonical numeric string
	// (an index, whose append the bytecode tier marks): "length" and "return" (any 6-byte name starting
	// with 'r'), whose appends it watches too, are written but never appended (KeyNoAppend). A name of 6
	// or 9 bytes from 'c', 'a' or 'p' may be a lazy function's tail key (KeyTail), "length" and a name
	// of 4 bytes from 'n' its meta key (KeyMeta).
	MOVL 8(DI)(R8*1), BX
	CMPB (SI)(BX*1), $const_hkTagString
	JNE  internkey
	TESTW $const_hkStrInterned, const_hkStrAux(SI)(BX*1)
	JEQ  internkey
	TESTW $const_hkStrCanonNumeric, const_hkStrAux(SI)(BX*1)
	JNE  handoff
	XORL AX, AX
	MOVL const_hkBody(SI)(BX*1), R12
	MOVBLZX const_hkStrBytes(SI)(BX*1), R13
	CMPL BX, const_hkLengthKey(SI)
	JEQ  slength
	CMPL R12, $4
	JEQ  four
	CMPL R12, $6
	JEQ  six
	CMPL R12, $9
	JNE  sset
	JMP  stail
four:
	CMPL BX, const_hkNameKey(SI)
	JNE  sset
	ORL  $const_hkKeyMeta, AX
	JMP  sset
slength:
	ORL  $const_hkKeyMeta, AX
	JMP  noappend
six:
	CMPL R13, $114
	JEQ  noappend
stail:
	CMPL R13, $99
	JEQ  tail
	CMPL R13, $97
	JEQ  tail
	CMPL R13, $112
	JNE  sset
tail:
	ORL  $const_hkKeyTail, AX
	JMP  sset
noappend:
	ORL  $const_hkKeyNoAppend, AX
	JMP  sset
internkey:
	LEAQ ·handSetIndex(SB), AX
	JMP  ·handInternKey(SB)
sset:
	// The keyed inline cache (hand_arm64.s's handSetIndex): the key's entry R9, taken as a named
	// site's.
	MOVL const_hkKeyedIC(SI), R10
	TESTL R10, R10
	JNE  sentry
	ORL  $const_hkKeyComputed, AX
	SHLQ $48, AX
	MOVQ $0xFFFFFFFFFFFF, R12
	ANDQ R12, CX
	ORQ  AX, CX
	JMP  ·handPropSet(SB)
sentry:
	MOVL $const_hkPHMul, R9
	IMULL BX, R9
	SHRL $const_hkKeyedShift, R9
	LEAQ const_hkKeyedKeys(R10)(R9*4), R13
	CMPL (SI)(R13*1), BX
	JEQ  sheld
	MOVL BX, (SI)(R13*1)
	IMUL3Q $const_hkICEntry, R9, R13
	ADDQ R10, R13
	LEAQ const_hkBody(SI)(R13*1), R13
	ICEMPTY(R13)
sheld:
	IMUL3Q $const_hkICEntry, R9, R12
	ADDQ R10, R12
	MOVQ R12, const_hkScratch1(SI)
	MOVQ $0x0000FFFF0000FFFF, R12
	ANDQ R12, CX
	SHLQ $16, R9
	ORQ  R9, CX
	SHLQ $48, AX
	ORQ  AX, CX
	JMP  ·handPropSet(SB)
define:
	// OpDefineIndex of an interned name or a symbol (hand_arm64.s's handSetIndex).
	CMPQ (DI)(R8*1), $const_hkKindSymbol
	JEQ  dsym
	CMPQ (DI)(R8*1), $const_hkKindString
	JNE  element
	MOVL 8(DI)(R8*1), BX
	CMPB (SI)(BX*1), $const_hkTagString
	JNE  handoff
	TESTW $const_hkStrInterned, const_hkStrAux(SI)(BX*1)
	JEQ  handoff
	TESTW $const_hkStrCanonNumeric, const_hkStrAux(SI)(BX*1)
	JNE  handoff
	CMPL BX, const_hkLengthKey(SI)
	JEQ  handoff
	CMPL const_hkBody(SI)(BX*1), $6
	JNE  dkey
	CMPB const_hkStrBytes(SI)(BX*1), $114
	JEQ  handoff
	JMP  dkey
dsym:
	MOVL 8(DI)(R8*1), BX
	TESTW $const_hkSymPrivate, const_hkStrAux(SI)(BX*1)
	JNE  handoff
dkey:
	MOVQ $0xFFFFFFFFFFFF, AX
	ANDQ AX, CX
	MOVQ $(const_hkKeyComputed<<48), AX
	ORQ  AX, CX
	JMP  ·handDefineProp(SB)
element:
	// R12: the operands; R13 the array.
	CMPQ (DI)(R10*1), $const_hkKindObject
	JNE  handoff
	CMPQ (DI)(R8*1), $0
	JNE  handoff
	MOVQ CX, R12
	MOVL 8(DI)(R10*1), R13
	MOVQ 8(DI)(R10*1), AX
	TESTL $const_hkSetFlags, const_hkObjFlags(SI)(AX*1)
	JNE  handoff
	MOVL const_hkObjInt(SI)(AX*1), AX
	TESTL AX, AX
	JEQ  handoff
	CMPB (SI)(AX*1), $const_hkTagElements
	JNE  typed
	MOVSD 8(DI)(R8*1), X0
	CVTTSD2SQ X0, R8
	TESTQ R8, R8
	JLT  handoff
	CVTSQ2SD R8, X1
	UCOMISD X0, X1
	JNE  handoff
	JPS  handoff
	MOVL const_hkElemLength(SI)(AX*1), CX
	CMPQ R8, CX
	JEQ  append
	JHI  handoff
	MOVL const_hkElemCap(SI)(AX*1), CX
	CMPQ R8, CX
	JCC  handoff
	MOVBLZX const_hkElemFmt(SI)(AX*1), CX
	TESTL $const_hkElemStride8, CX
	JNE  stride8
	MOVQ R8, R10
	SHLQ $4, R10
	ADDQ AX, R10
	MOVQ const_hkElemSlots(SI)(R10*1), R8
	CMPQ R8, $const_hkKindMissing
	JEQ  hole
	CMPQ R8, $const_hkKindElemDesc
	JEQ  handoff
present:
	// The value: a Number keeps the format; anything else marks it holey, and a reference goes only
	// into a young cell.
	MOVQ (DI)(R9*1), R8
	TESTQ R8, R8
	JEQ  store
	CMPQ R8, $const_hkKindNull
	JHI  young
	CMPQ R8, $const_hkKindString
	JNE  holey
young:
	TESTB $const_hkOld, const_hkGCFlags(SI)(AX*1)
	JEQ  holey
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(AX*1)
	JEQ  handoff
holey:
	ORB  $const_hkElemHoley, const_hkElemFmt(SI)(AX*1)
store:
	MOVOU (DI)(R9*1), X0
	MOVOU X0, const_hkElemSlots(SI)(R10*1)
	JMP  R11
stride8:
	TESTL $const_hkElemDouble, CX
	JEQ  handoff
	CMPQ (DI)(R9*1), $0
	JNE  handoff
	LEAQ (AX)(R8*8), AX
	MOVQ 8(DI)(R9*1), CX
	MOVQ CX, const_hkElemSlots8(SI)(AX*1)
	JMP  R11
hole:
	TESTL $(const_hkObjNonExt|const_hkHasIndexed), const_hkObjFlags(SI)(R13*1)
	JNE  handoff
	BTQ  $48, R12
	JCS  present
	MOVL const_hkObjProto(SI)(R13*1), R13
	CMPL const_hkIdxFreeProto(SI), R13
	JEQ  present
	MOVL R13, R8
chain:
	TESTL R8, R8
	JEQ  clean
	TESTL $const_hkHasIndexed, const_hkObjFlags(SI)(R8*1)
	JNE  handoff
	MOVL const_hkObjInt(SI)(R8*1), BX
	TESTL BX, BX
	JEQ  up
	CMPB (SI)(BX*1), $const_hkTagElements
	JNE  handoff
	CMPL const_hkElemLength(SI)(BX*1), $0
	JNE  handoff
up:
	MOVL const_hkObjProto(SI)(R8*1), R8
	JMP  chain
clean:
	MOVQ R13, const_hkIdxFreeProto(SI)
	JMP  present
	// An element at the length: handAppend, whose answer goes unread.
append:
	MOVL 8(DI)(R10*1), BX
	MOVOU (DI)(R9*1), X0
	MOVQ (DI)(R9*1), R12
	JMP  ·handAppend(SB)
typed:
	// A typed array's element, a Number converted for its kind (ToInt32's wrap for the integer kinds,
	// ToUint8Clamp, a narrowed float): an index past the length or a detached buffer writes nothing;
	// a resizable, shared, external or immutable buffer, a length-tracking view, a Float16 or BigInt
	// view, a Number past an int64 and every other value hand off. AX: the view's cell.
	BTQ  $48, R12
	JCS  handoff
	CMPB (SI)(AX*1), $const_hkTagTypedArray
	JNE  handoff
	MOVSD 8(DI)(R8*1), X0
	CVTTSD2SQ X0, R8
	TESTQ R8, R8
	JLT  handoff
	CVTSQ2SD R8, X1
	UCOMISD X0, X1
	JNE  handoff
	JPS  handoff
	CMPQ (DI)(R9*1), $0
	JNE  handoff
	TESTL $1, const_hkTAFlags(SI)(AX*1)
	JNE  handoff
	MOVL const_hkTABuffer(SI)(AX*1), CX
	MOVL const_hkObjInt(SI)(CX*1), CX
	MOVL const_hkABFlags(SI)(CX*1), R10
	TESTL $const_hkABDetached, R10
	JNE  written
	TESTL $const_hkABNoWrite, R10
	JNE  handoff
	MOVL const_hkTALen(SI)(AX*1), R10
	CMPQ R8, R10
	JCC  written
	MOVL const_hkTAOffset(SI)(AX*1), R10
	LEAQ const_hkABData(CX)(R10*1), CX
	ADDQ SI, CX
	MOVSD 8(DI)(R9*1), X0
	MOVL const_hkTAKind(SI)(AX*1), R10
	CMPL R10, $const_hkTAFloat64
	JEQ  f64
	CMPL R10, $const_hkTAFloat32
	JEQ  f32
	CMPL R10, $const_hkTAUint8Clamped
	JEQ  clamped
	CMPL R10, $const_hkTAUint32
	JHI  handoff
	CVTTSD2SQ X0, R12
	MOVQ $0x8000000000000000, R13
	CMPQ R12, R13
	JEQ  handoff
	CMPL R10, $const_hkTAUint8
	JLS  i8
	CMPL R10, $const_hkTAUint16
	JLS  i16
	MOVL R12, (CX)(R8*4)
	JMP  R11
i16:
	MOVW R12, (CX)(R8*2)
	JMP  R11
i8:
	MOVB R12, (CX)(R8*1)
	JMP  R11
f64:
	MOVSD X0, (CX)(R8*8)
	JMP  R11
f32:
	CVTSD2SS X0, X1
	MOVSS X1, (CX)(R8*4)
	JMP  R11
clamped:
	XORL R12, R12
	XORPS X1, X1
	UCOMISD X1, X0
	JLS  byte
	JPS  byte
	MOVL $255, R12
	MOVSD $(255.0), X1
	UCOMISD X1, X0
	JCC  byte
	CVTSD2SL X0, R12
byte:
	MOVB R12, (CX)(R8*1)
written:
	JMP  R11
handoff:
	HANDOFF

// handSetProp: R[a].name = R[c], name const b, as [[Set]] does it (the bytecode tier's opSetProp)
// for a plain object or a function, neither a module namespace nor one a protector watches. An own
// writable data property, found through the site's inline cache entry (R8: the entry's base), which a
// direct-block hit fills, or in the direct block, the extension cells or the hash index, is written
// in place. A plain object lacking the key gains it after its last entry, in its direct block or an
// extension cell (a young object's), when no level of its chain has the key as an accessor or a
// read-only property (a proxy, a namespace or a canonical numeric key hands off), it is extensible,
// it has no hash index nor enough entries for one, and the linker allows the key (KeyNoAppend: an
// index-like name, "length", "return"). A reference goes only into a young or remembered cell
// (mem.Barrier). Everything else hands off.
TEXT ·handSetProp(SB), NOSPLIT|NOFRAME, $0-0
	MOVL R8, const_hkScratch1(SI)
	MOVQ CX, R9
	SHRQ $16, R9
	ANDQ $0xFFFF, R9
	SHLQ $4, R9
	MOVL 8(DX)(R9*1), BX
	BTQ  $48, CX
	JCS  length
walk:
	JMP  ·handPropSet(SB)
length:
	// "length" (KeyLength) of a genuine array, extensible and unwatched, whose own properties are
	// named by no index and whose length is writable: it shrinks to a uint32 Number no greater than its
	// length, as arrayShrinkTo does. A packed one's capacity is capped there too; in one that may hold
	// anything but numbers, the slots let go become holes, unless one is an element's descriptor (which
	// may stop the truncation). A growth and anything else hands off; a receiver that is no such array
	// takes the ordinary [[Set]]. R10: the elements, R12 the length.
	MOVQ CX, R9
	ANDQ $0xFFFF, R9
	SHLQ $4, R9
	CMPQ (DI)(R9*1), $const_hkKindObject
	JNE  walk
	MOVL 8(DI)(R9*1), AX
	MOVL const_hkObjInt(SI)(AX*1), R10
	TESTL R10, R10
	JEQ  walk
	CMPB (SI)(R10*1), $const_hkTagElements
	JNE  walk
	TESTL $(const_hkSetFlags|const_hkObjNonExt|const_hkHasIndexed), const_hkObjFlags(SI)(AX*1)
	JNE  handoff
	TESTL $const_hkArrayLenRO, const_hkElemFlags(SI)(R10*1)
	JNE  handoff
	MOVQ CX, R9
	SHRQ $32, R9
	ANDQ $0xFFFF, R9
	SHLQ $4, R9
	CMPQ (DI)(R9*1), $0
	JNE  handoff
	MOVSD 8(DI)(R9*1), X0
	CVTTSD2SQ X0, R12
	TESTQ R12, R12
	JLT  handoff
	MOVL $0xFFFFFFFF, R13
	CMPQ R12, R13
	JHI  handoff
	CVTSQ2SD R12, X1
	UCOMISD X0, X1
	JNE  handoff
	JPS  handoff
	CMPL R12, const_hkElemLength(SI)(R10*1)
	JHI  handoff
	TESTB $const_hkElemHoley, const_hkElemFmt(SI)(R10*1)
	JNE  holey
	MOVL R12, const_hkElemLength(SI)(R10*1)
	CMPL R12, const_hkElemCap(SI)(R10*1)
	JCC  done
	MOVL R12, const_hkElemCap(SI)(R10*1)
done:
	JMP  R11
holey:
	// R13: the end of the slots in use, the length or the capacity if less. AX walks from the new
	// length to it twice: for an element's descriptor, then making each slot a hole.
	MOVL const_hkElemLength(SI)(R10*1), R13
	CMPL R13, const_hkElemCap(SI)(R10*1)
	JLS  scan0
	MOVL const_hkElemCap(SI)(R10*1), R13
scan0:
	MOVQ R12, AX
scan:
	CMPQ AX, R13
	JCC  fill0
	MOVQ AX, R9
	SHLQ $4, R9
	ADDQ R10, R9
	CMPQ const_hkElemSlots(SI)(R9*1), $const_hkKindElemDesc
	JEQ  handoff
	INCQ AX
	JMP  scan
fill0:
	MOVQ R12, AX
fill:
	CMPQ AX, R13
	JCC  cut
	MOVQ AX, R9
	SHLQ $4, R9
	ADDQ R10, R9
	MOVQ $const_hkKindMissing, const_hkElemSlots(SI)(R9*1)
	MOVQ $0, const_hkElemSlots+8(SI)(R9*1)
	INCQ AX
	JMP  fill
cut:
	MOVL R12, const_hkElemLength(SI)(R10*1)
	JMP  R11
handoff:
	HANDOFF

// handPropSet is handSetProp's and handSetIndex's [[Set]]: CX the ops (the receiver's slot in a, the
// value's in c, the selector in the top half: KeyTail, keyComputed, keySymbol, KeyNoAppend), BX the
// key, mem.HdrScratch1 the inline cache's cell when the key is a name const. R12 is the level looked
// up, X0 0 for the receiver and the depth up its chain after, X1 the ops, X2 the receiver.
TEXT ·handPropSet(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, X1
	MOVQ CX, R9
	ANDQ $0xFFFF, R9
	SHLQ $4, R9
	MOVL 8(DI)(R9*1), R12
	MOVQ R12, X2
	XORL R13, R13
	MOVQ R13, X0
	// Only an object or a function is a cell: a primitive's payload is no ref to read its flags at.
	CMPQ (DI)(R9*1), $const_hkKindObject
	JEQ  object
	CMPQ (DI)(R9*1), $const_hkKindFunction
	JNE  handoff
	TESTL $const_hkSetFlags, const_hkObjFlags(SI)(R12*1)
	JNE  handoff
	MOVL const_hkObjInt(SI)(R12*1), AX
	TESTL AX, AX
	JEQ  handoff
	CMPB (SI)(AX*1), $const_hkTagFuncCell
	JNE  handoff
	// A lazy function's tail or meta key materializes on the bytecode tier.
	BTQ  $const_hkKeyTailBit, CX
	JCC  fnmeta
	TESTL $const_hkLazyTail, const_hkFuncFlags(SI)(AX*1)
	JNE  handoff
fnmeta:
	BTQ  $const_hkKeyMetaBit, CX
	JCC  own
	TESTL $const_hkLazyMeta, const_hkFuncFlags(SI)(AX*1)
	JNE  handoff
	JMP  own
object:
	TESTL $const_hkSetFlags, const_hkObjFlags(SI)(R12*1)
	JNE  handoff
	// A promise's or a regexp's named properties are an ordinary object's (value.NamedOrdinaryCells):
	// its own entries, with no cached index.
	MOVL const_hkObjInt(SI)(R12*1), AX
	TESTL AX, AX
	JEQ  ordinary
	MOVBLZX (SI)(AX*1), AX
	CMPL AX, $64
	JCC  handoff
	MOVQ $const_hkNamedOrdinary, R9
	BTQ  AX, R9
	JCC  handoff
	JMP  own
ordinary:
	BTQ  $(48+const_hkKeyComputedBit), CX
	JCS  own
	MOVL const_hkScratch1(SI), R10
	// A shaped receiver's field way, whose entry the write checks as it would a found one's.
	MOVL const_hkObjShape(SI)(R12*1), AX
	TESTL AX, AX
	JEQ  oindex
	ICWAY(R10, AX, R9, R13, oindex, sp1, sp2, sp3, sphit)
	CMPL R9, $const_hkICIndexM
	JHI  oindex
	LEAQ (-const_hkPropValue)(R12)(R9*1), AX
	MOVQ R12, R10
	JMP  write
oindex:
	// The cached index's entry, while it lies in the cell's direct block.
	MOVL const_hkICIndex(SI)(R10*1), AX
	IMUL3Q $const_hkPropEntry, AX, AX
	MOVL const_hkCellSize(SI)(R12*1), R8
	SUBQ $const_hkEntriesStart, R8
	CMPQ AX, R8
	JCC  own
	LEAQ const_hkEntriesStart(R12)(AX*1), AX
	CMPL (SI)(AX*1), BX
	JNE  own
	MOVQ R12, R10
	JMP  shapeway
own:
	// The level R12's own entry named BX: AX its offset, R10 its block's cell, to found or miss.
	MOVL const_hkObjNext(SI)(R12*1), AX
	TESTL AX, AX
	JEQ  ownhashless
	MOVL const_hkExtHash(SI)(AX*1), AX
	TESTL AX, AX
	JNE  hash
ownhashless:
	MOVL const_hkObjCount(SI)(R12*1), R8
	TESTL R8, R8
	JEQ  miss
	MOVL const_hkCellSize(SI)(R12*1), AX
	MOVL $const_hkDirectProps, R9
	CMPL AX, $const_hkObjTotal
	JEQ  scan
	MOVL $const_hkFnDirect, R9
	CMPL AX, $const_hkFnObjTotal
	JEQ  scan
	SUBL $const_hkEntriesStart, AX
	MOVL $0xAAAAAAAB, R9
	IMULQ AX, R9
	SHRQ $36, R9
scan:
	// R10: the block's cell, AX its entry, R9 its capacity, R8 the entries left, CX this block's.
	MOVQ R12, R10
	LEAQ const_hkEntriesStart(R12), AX
block:
	MOVQ R8, CX
	CMPQ CX, R9
	CMOVQHI R9, CX
	SUBQ CX, R8
entry:
	CMPL (SI)(AX*1), BX
	JNE  skip
	TESTL $const_hkPropHidden, 4(SI)(AX*1)
	JEQ  found
skip:
	ADDQ $const_hkPropEntry, AX
	DECQ CX
	JNE  entry
	TESTQ R8, R8
	JEQ  miss
	CMPQ R10, R12
	JNE  extnext
	MOVL const_hkObjNext(SI)(R10*1), R10
	JMP  linked
extnext:
	MOVL const_hkExtNext(SI)(R10*1), R10
linked:
	TESTL R10, R10
	JEQ  miss
	LEAQ const_hkExtEntries(R10), AX
	MOVL $const_hkExtProps, R9
	JMP  block
hash:
	// AX: the index's cell, moved to R12 (X3 keeps the level); R8 the buckets left, R9 the mask, CX
	// the bucket.
	MOVQ R12, X3
	MOVQ AX, R12
	MOVL const_hkPHCap(SI)(R12*1), R8
	LEAL -1(R8), R9
	MOVL $const_hkPHMul, CX
	IMULL BX, CX
	ANDL R9, CX
probe:
	TESTL R8, R8
	JEQ  hmiss
	IMUL3L $const_hkPHBucket, CX, R13
	ADDL R12, R13
	MOVL const_hkPHBuckets(SI)(R13*1), R10
	TESTL R10, R10
	JEQ  hmiss
	CMPL R10, BX
	JNE  bump
	MOVL const_hkPHBuckets+4(SI)(R13*1), R10
	MOVL const_hkPHBuckets+8(SI)(R13*1), AX
	ADDL R10, AX
	ADDL $const_hkBody, AX
	CMPL (SI)(AX*1), BX
	JNE  bump
	TESTL $const_hkPropHidden, 4(SI)(AX*1)
	JNE  bump
	MOVQ X3, R12
	JMP  found
bump:
	INCL CX
	ANDL R9, CX
	DECL R8
	JMP  probe
hmiss:
	MOVQ X3, R12
	JMP  miss
found:
	MOVQ X0, R13
	TESTQ R13, R13
	JNE  inherited
	// An own entry: a direct-block hit on a plain object fills the site's inline cache entry.
	MOVQ X1, CX
	BTQ  $(48+const_hkKeyComputedBit), CX
	JCS  write
	CMPQ R10, R12
	JNE  write
	CMPL const_hkObjInt(SI)(R12*1), $0
	JNE  write
	MOVQ AX, R13
	SUBQ R12, R13
	SUBQ $const_hkEntriesStart, R13
	MOVL $0xAAAAAAAB, R9
	IMULQ R13, R9
	SHRQ $36, R9
	CMPQ R9, $const_hkDirectProps
	JCC  shapeway
	MOVL const_hkScratch1(SI), CX
	MOVL R9, const_hkICIndex(SI)(CX*1)
shapeway:
	// A shaped receiver's writable data entry AX in its direct block, no shared slot, takes a field way:
	// its value's displacement in the cell (the template's write takes it, docs/45, docs/91).
	MOVL const_hkObjShape(SI)(R12*1), R13
	TESTL R13, R13
	JEQ  write
	MOVL 4(SI)(AX*1), R9
	TESTL $const_hkPropNotData, R9
	JNE  write
	TESTL $1, R9
	JEQ  write
	CMPQ const_hkPropValue(SI)(AX*1), $const_hkKindBox
	JEQ  write
	MOVL const_hkScratch1(SI), CX
	LEAQ const_hkPropValue(AX), R9
	SUBQ R12, R9
	ICFILL(CX, R13, R9, $0, R8, sw0, sw1, sw2)
write:
	// AX: the entry, R10 its block's cell.
	MOVL 4(SI)(AX*1), R13
	TESTL $const_hkPropNotData, R13
	JNE  handoff
	TESTL $1, R13
	JEQ  handoff
	CMPQ const_hkPropValue(SI)(AX*1), $const_hkKindBox
	JEQ  handoff
	MOVQ X1, CX
	SHRQ $32, CX
	ANDQ $0xFFFF, CX
	SHLQ $4, CX
	MOVQ (DI)(CX*1), R9
	CMPQ R9, $const_hkKindNull
	JHI  young
	CMPQ R9, $const_hkKindString
	JNE  store
young:
	REMEMBER(R10, R13, handoff)
store:
	MOVOU (DI)(CX*1), X0
	MOVOU X0, const_hkPropValue(SI)(AX*1)
	JMP  R11
inherited:
	// A level's own entry: an accessor or a read-only property hands off, a writable one is shadowed.
	TESTL $const_hkPropAccessor, 4(SI)(AX*1)
	JNE  handoff
	TESTL $1, 4(SI)(AX*1)
	JEQ  handoff
	JMP  append
miss:
	MOVQ X0, R13
	TESTQ R13, R13
	JNE  up
	// The receiver lacks the key: only a plain object or a named-ordinary one gains it, checked up
	// its chain.
	MOVL const_hkObjInt(SI)(R12*1), AX
	TESTL AX, AX
	JEQ  gains
	MOVBLZX (SI)(AX*1), AX
	CMPL AX, $64
	JCC  handoff
	MOVQ $const_hkNamedOrdinary, R9
	BTQ  AX, R9
	JCC  handoff
gains:
	MOVQ X1, CX
	BTQ  $(48+const_hkNoAppendBit), CX
	JCS  handoff
	BTQ  $(48+const_hkKeySymbolBit), CX
	JCS  symbol
	TESTW $const_hkStrCanonNumeric, const_hkStrAux(SI)(BX*1)
	JNE  handoff
symbol:
	TESTL $(const_hkDefineFlags|const_hkChainLink), const_hkObjFlags(SI)(R12*1)
	JNE  handoff
	MOVL const_hkObjNext(SI)(R12*1), R13
	TESTL R13, R13
	JEQ  apphashless
	CMPL const_hkExtHash(SI)(R13*1), $0
	JNE  handoff
apphashless:
	// An absent way (handPropWalk's chain): from the receiver's prototype the key is nowhere while the
	// chain epoch is the guard, so the entry is appended with no walk.
	MOVQ X1, CX
	BTQ  $(48+const_hkKeyComputedBit), CX
	JCS  up
	MOVL const_hkObjProto(SI)(R12*1), R8
	TESTL R8, R8
	JEQ  append
	MOVL const_hkScratch1(SI), R10
	ICWAY(R10, R8, R9, R13, up, sa1, sa2, sa3, sahit)
	SHRL $const_hkICKindS, R9
	CMPL R9, $const_hkICAbsent
	JNE  up
	MOVL const_hkSweepMirror(SI), R9
	MOVL const_hkChainEpoch(SI)(R9*1), R9
	CMPL const_hkICGuard(SI)(R10*1), R9
	JNE  up
	JMP  append
up:
	MOVL const_hkObjProto(SI)(R12*1), R12
	TESTL R12, R12
	JEQ  upend
	MOVQ X0, R13
	INCQ R13
	CMPQ R13, $64
	JCC  handoff
	MOVQ R13, X0
	TESTL $const_hkObjNamespace, const_hkObjFlags(SI)(R12*1)
	JNE  handoff
	// A lazy function's tail key materializes on the bytecode tier.
	MOVL const_hkObjInt(SI)(R12*1), AX
	TESTL AX, AX
	JEQ  own
	CMPB (SI)(AX*1), $const_hkTagProxy
	JEQ  handoff
	CMPB (SI)(AX*1), $const_hkTagTypedArray
	JEQ  handoff
	CMPB (SI)(AX*1), $const_hkTagFuncCell
	JNE  own
	MOVQ X1, CX
	BTQ  $const_hkKeyTailBit, CX
	JCC  upmeta
	TESTL $const_hkLazyTail, const_hkFuncFlags(SI)(AX*1)
	JNE  handoff
upmeta:
	BTQ  $const_hkKeyMetaBit, CX
	JCC  own
	TESTL $const_hkLazyMeta, const_hkFuncFlags(SI)(AX*1)
	JNE  handoff
	JMP  own
upend:
	// The chain ended with no link holding the key: an absent way records it from the
	// receiver's prototype on (hand_arm64.s's upend).
	MOVQ X0, R13
	TESTQ R13, R13
	JEQ  append
	MOVQ X1, CX
	SHRQ $48, CX
	TESTL $7, CX
	JNE  append
	MOVL const_hkSweepMirror(SI), R8
	TESTL R8, R8
	JEQ  append
	MOVQ X2, R8
	MOVL const_hkObjProto(SI)(R8*1), R8
	MOVL R8, R9
sflink:
	MOVL const_hkObjFlags(SI)(R9*1), CX
	TESTL $const_hkObjNamespace, CX
	JNE  append
	MOVL const_hkObjInt(SI)(R9*1), R10
	TESTL R10, R10
	JEQ  splain
	MOVBLZX (SI)(R10*1), R10
	CMPL R10, $const_hkTagElements
	JEQ  splain
	CMPL R10, $const_hkTagArrayDict
	JEQ  splain
	CMPL R10, $const_hkTagPrimitive
	JEQ  splain
	CMPL R10, $const_hkTagFuncCell
	JNE  append
splain:
	ORL  $const_hkChainLink, CX
	MOVL CX, const_hkObjFlags(SI)(R9*1)
	MOVL const_hkObjProto(SI)(R9*1), R9
	TESTL R9, R9
	JNE  sflink
	MOVL const_hkScratch1(SI), R10
	MOVL const_hkSweepMirror(SI), R9
	MOVL const_hkChainEpoch(SI)(R9*1), R9
	ICGUARD(R10, R9, CX, R13, sfguard)
	ICFILL(R10, R8, $const_hkICAbsentH, $0, CX, sf0, sf1, sf2)
append:
	// AX: where the entry goes, as handDefineProp places it: the direct block while it has room (its
	// capacity, R9, from the cell's size), a young or remembered object; else, a young object's, the
	// extension cell its index falls in, one born and linked when the count opens it. Past hkAppendMax
	// entries (the hash index's threshold) the bytecode tier appends.
	MOVQ X2, R12
	MOVL const_hkObjCount(SI)(R12*1), R8
	CMPQ R8, $const_hkAppendMax
	JCC  handoff
	SHAPESTEP(R12, BX, R8, AX, R9, R10, R13, const_hkDataAttrs, const_hkDataAttrsHi, const_hkDataEdge, handoff)
	MOVL const_hkCellSize(SI)(R12*1), AX
	MOVL $const_hkDirectProps, R9
	CMPL AX, $const_hkObjTotal
	JEQ  room
	SUBL $const_hkEntriesStart, AX
	MOVL $0xAAAAAAAB, R9
	IMULQ AX, R9
	SHRQ $36, R9
room:
	CMPQ R8, R9
	JCC  ext
	REMEMBER(R12, AX, handoff)
direct:
	IMUL3Q $const_hkPropEntry, R8, AX
	ADDQ R12, AX
	ADDQ $const_hkEntriesStart, AX
	JMP  put
ext:
	// Block (count-capacity)/ExtProps of the chain (R9), slot the rest (R13); R10 walks the chain,
	// AX the word naming the next cell.
	TESTB $const_hkOld, const_hkGCFlags(SI)(R12*1)
	JNE  handoff
	MOVQ R8, R13
	SUBQ R9, R13
	MOVQ R13, R9
	SHRQ $3, R9
	ANDQ $7, R13
	MOVQ R12, R10
hop:
	CMPQ R10, R12
	JNE  hopext
	LEAQ const_hkObjNext(R10), AX
	JMP  hopread
hopext:
	LEAQ const_hkExtNext(R10), AX
hopread:
	MOVL (SI)(AX*1), CX
	TESTL CX, CX
	JNE  hoplinked
	// The chain ends here: only a new block's first slot opens a cell.
	TESTQ R9, R9
	JNE  handoff
	TESTQ R13, R13
	JNE  handoff
rebump:
	MOVQ const_hkHeapNext(SI), CX
	LEAQ const_hkExtTotal(CX), R10
	CMPQ R10, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ R10, const_hkHeapNext(SI)
	MOVQ $const_hkExtHeader, R10
	MOVQ R10, (SI)(CX*1)
	LEAQ 8(CX), R10
	MOVL $(const_hkExtTotal/8-1), R9
zero:
	MOVQ $0, (SI)(R10*1)
	ADDQ $8, R10
	DECQ R9
	JNE  zero
	MOVL CX, (SI)(AX*1)
hoplinked:
	MOVQ CX, R10
	DECQ R9
	JGE  hop
	IMUL3Q $const_hkPropEntry, R13, AX
	ADDQ R10, AX
	ADDQ $const_hkExtEntries, AX
put:
	MOVL BX, (SI)(AX*1)
	MOVL $const_hkDataAttrs, 4(SI)(AX*1)
	MOVQ X1, CX
	SHRQ $32, CX
	ANDQ $0xFFFF, CX
	SHLQ $4, CX
	MOVOU (DI)(CX*1), X0
	MOVOU X0, const_hkPropValue(SI)(AX*1)
	INCL R8
	MOVL R8, const_hkObjCount(SI)(R12*1)
	MOVL const_hkScratch2(SI), CX
	MOVL CX, const_hkObjShape(SI)(R12*1)
	JMP  R11
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handMakeFunc: R[a] = a new JavaScript function: a birth of R9's low 16 bits of bytes bumped from
// the allocation buffer, of which it writes the function object (no properties yet, its length and
// name deferred to its first look at them; its flags the flat id; its prototype Function.prototype,
// or AsyncFunction.prototype for an async function (selector 1); its internal cell the FuncCell after
// it) and the FuncCell (the function of flat id CX's b | c<<16, no upvalues, the lazy-meta flag, and
// the lazy-tail flag when R9's bit 31 is set), as vm.newFunction does. The rest of the birth is the
// site's, its ref in AX. A full buffer, and the prototype not yet made, hand off.
TEXT ·handMakeFunc(SB), NOSPLIT|NOFRAME, $0-0
	MOVL const_hkFunctionProto(SI), R12
	BTQ  $48, CX
	JCC  proto
	MOVL const_hkAsyncFnProto(SI), R12
proto:
	TESTL R12, R12
	JEQ  handoff
	MOVQ CX, X2
	MOVQ R9, X1
rebump:
	MOVQ const_hkHeapNext(SI), AX
	ANDL $0xFFFF, R9
	ADDQ AX, R9
	CMPQ R9, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ R9, const_hkHeapNext(SI)
	// The function object.
	MOVQ $const_hkLazyFnObjHeader, R9
	MOVQ R9, (SI)(AX*1)
	// Its count, none, and its flags, the flat id plus one (none past the flags' room).
	MOVQ X2, R9
	SHRQ $16, R9
	MOVL R9, R9
	CMPQ R9, $const_hkFuncIDMax
	JLS  fnid
	MOVQ $-1, R9
fnid:
	INCQ R9
	SHLQ $(32+const_hkFuncIDShift), R9
	MOVQ R9, const_hkObjCount(SI)(AX*1)
	MOVL R12, R9
	SHLQ $32, R9
	MOVQ R9, const_hkObjNext(SI)(AX*1)
	LEAQ const_hkLazyFnObjTotal(AX), R9
	MOVQ R9, const_hkObjInt(SI)(AX*1)
	MOVQ $0, const_hkEntName(SI)(AX*1)
	// The FuncCell.
	MOVQ $const_hkFnCellHeader, R9
	MOVQ R9, const_hkLazyFnObjTotal(SI)(AX*1)
	MOVQ X2, R9
	SHRQ $16, R9
	SHLQ $32, R9
	ORQ  $const_hkFuncKindJS, R9
	MOVQ R9, const_hkLazyFnObjTotal+const_hkBody(SI)(AX*1)
	MOVQ $0, const_hkLazyFnObjTotal+const_hkBody+8(SI)(AX*1)
	MOVQ X1, R9
	SHRL $31, R9
	IMUL3L $const_hkLazyTail, R9, R9
	ORL  $const_hkLazyMeta, R9
	MOVQ R9, const_hkLazyFnObjTotal+const_hkBody+16(SI)(AX*1)
	MOVQ $0, const_hkLazyFnObjTotal+const_hkBody+24(SI)(AX*1)
	MOVQ X2, CX
	SLOTA
	MOVQ $const_hkKindFunction, (DI)(R10*1)
	MOVQ AX, 8(DI)(R10*1)
	JMP  R11
refill:
	MOVQ X1, R9
	REFILL(rebump)
handoff:
	HANDOFF

// handStrCharCodeAt: String.prototype.charCodeAt over the call's frame at window displacement R8
// (this, the function, the arguments; their count in the ops): a string this, flat or a flattened
// rope, whose bytes are ASCII (an unknown string's are classified once, in its Aux), at a Number
// position or none. The answer goes to out slot 0. A non-ASCII string, an unknown one of more than
// hkScanMax bytes, a rope, a position to coerce and any other this hand the call off.
TEXT ·handStrCharCodeAt(SB), NOSPLIT|NOFRAME, $0-0
	CMPQ (DI)(R8*1), $const_hkKindString
	JNE  handoff
	MOVL 8(DI)(R8*1), AX
	CMPB (SI)(AX*1), $const_hkTagConsString
	JNE  flat
	CMPL const_hkConsRight(SI)(AX*1), $0
	JNE  handoff
	MOVL const_hkConsLeft(SI)(AX*1), AX
flat:
	MOVWLZX const_hkStrAux(SI)(AX*1), BX
	MOVL BX, R9
	ANDL $const_hkAsciiMask, R9
	CMPL R9, $const_hkAsciiYes
	JEQ  ascii
	TESTL R9, R9
	JNE  handoff
	MOVL const_hkBody(SI)(AX*1), R10
	CMPQ R10, $const_hkScanMax
	JHI  handoff
	LEAQ const_hkStrBytes(SI)(AX*1), R9
	MOVQ $0x8080808080808080, R12
scan:
	CMPQ R10, $8
	JB   scantail
	TESTQ R12, (R9)
	JNE  nonascii
	ADDQ $8, R9
	SUBQ $8, R10
	JMP  scan
scantail:
	TESTQ R10, R10
	JEQ  isascii
	TESTB $0x80, (R9)
	JNE  nonascii
	INCQ R9
	DECQ R10
	JMP  scantail
nonascii:
	ORL  $const_hkAsciiNo, BX
	MOVW BX, const_hkStrAux(SI)(AX*1)
	JMP  handoff
isascii:
	ORL  $const_hkAsciiYes, BX
	MOVW BX, const_hkStrAux(SI)(AX*1)
ascii:
	// The position: none is 0, a Number truncates (NaN to 0), anything else hands off.
	XORL R10, R10
	MOVQ CX, R9
	SHRQ $32, R9
	TESTW R9, R9
	JEQ  index
	MOVQ 32(DI)(R8*1), R9
	CMPQ R9, $const_hkKindUndef
	JEQ  index
	TESTQ R9, R9
	JNE  handoff
	MOVSD 40(DI)(R8*1), X0
	UCOMISD X0, X0
	JPS  index
	CVTTSD2SQ X0, R10
index:
	MOVQ const_hkStackSP(SI), R9
	ADDQ SI, R9
	MOVQ $0, const_hkFrameHeader(R9)
	MOVL const_hkBody(SI)(AX*1), R12
	CMPQ R10, R12
	JCC  nan
	LEAQ const_hkStrBytes(SI)(AX*1), AX
	MOVBLZX (AX)(R10*1), AX
	CVTSQ2SD AX, X0
	MOVSD X0, const_hkFrameHeader+8(R9)
	JMP  R11
nan:
	MOVQ $0x7FF8000000000000, AX
	MOVQ AX, const_hkFrameHeader+8(R9)
	JMP  R11
handoff:
	HANDOFF

// handPushHandler: a try handler record (value.Hdlr*) for the running frame and function (HdrCurrent)
// at the handler stack's top. A full stack, or none yet, hands off to grow it.
TEXT ·handPushHandler(SB), NOSPLIT|NOFRAME, $0-0
	MOVL const_hkHandlerSP(SI), AX
	CMPL AX, const_hkHandlerSP+4(SI)
	JCC  handoff
	MOVL const_hkHandlerStack(SI), R8
	SHLQ $4, AX
	ADDQ AX, R8
	MOVQ DI, R9
	SUBQ SI, R9
	SUBQ $const_hkFrameHeader, R9
	MOVL R9, const_hkHdlrFrame(SI)(R8*1)
	MOVL const_hkCurrent+4(SI), R9
	MOVL R9, const_hkHdlrFunc(SI)(R8*1)
	MOVQ CX, R9
	SHRQ $16, R9
	ANDL $0xFFFF0000, R9
	MOVQ CX, R10
	ANDL $0xFFFF, R10
	ORL  R10, R9
	MOVL R9, const_hkHdlrCatchPC(SI)(R8*1)
	MOVQ CX, R9
	SHRQ $16, R9
	ANDL $0xFFFF, R9
	BTQ  $48, CX
	JCC  bind
	ORL  $const_hkFinallyBit, R9
bind:
	MOVL R9, const_hkHdlrCatchReg(SI)(R8*1)
	INCL const_hkHandlerSP(SI)
	JMP  R11
handoff:
	HANDOFF

// handPopHandler: the handler stack's depth less one, none below zero.
TEXT ·handPopHandler(SB), NOSPLIT|NOFRAME, $0-0
	CMPL const_hkHandlerSP(SI), $0
	JEQ  done
	DECL const_hkHandlerSP(SI)
done:
	JMP  R11

// handInstanceof: R[a] = R[b] instanceof R[c]. c a function (not bound, not a proxy) with no
// Symbol.hasInstance of its own or on its chain short of the running realm's Function.prototype,
// whose own is the intrinsic (non-writable, non-configurable): OrdinaryHasInstance, c's own data
// "prototype" an object, b's chain walked to it. Anything else hands off. X0 keeps the depth.
TEXT ·handInstanceof(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	LEAQ (DI)(R10*1), R10
	LEAQ (DI)(R8*1), R8
	LEAQ (DI)(R9*1), R9
	JMP  ·handInstanceofCore(SB)

// handInstanceofCore is handInstanceof with R10, R8 and R9 the addresses of slots a, b and c, kept
// in X3 and X4.
TEXT ·handInstanceofCore(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ R10, X3
	MOVQ R8, X4
	CMPQ (R9), $const_hkKindFunction
	JNE  handoff
	MOVL 8(R9), R12
	MOVL const_hkObjInt(SI)(R12*1), AX
	TESTL AX, AX
	JEQ  handoff
	CMPB (SI)(AX*1), $const_hkTagFuncCell
	JNE  handoff
	MOVL R12, const_hkScratch1(SI)
	// R12: the level, BX the key.
	MOVL const_hkHasInstanceSym(SI), BX
	TESTL BX, BX
	JEQ  handoff
	XORL R13, R13
	MOVQ R13, X0
hilevel:
	CMPL R12, const_hkFunctionProto(SI)
	JEQ  ordinary
	JMP  own
himiss:
	MOVL const_hkObjProto(SI)(R12*1), R12
	TESTL R12, R12
	JEQ  ordinary
	MOVQ X0, R13
	INCQ R13
	CMPQ R13, $64
	JCC  handoff
	MOVQ R13, X0
	JMP  hilevel
ordinary:
	MOVQ X4, CX
	MOVQ (CX), AX
	CMPQ AX, $const_hkKindObject
	JEQ  getproto
	CMPQ AX, $const_hkKindFunction
	JNE  no
getproto:
	MOVL const_hkPrototypeKey(SI), BX
	TESTL BX, BX
	JEQ  handoff
	MOVL const_hkScratch1(SI), R12
own:
	// The level's own entry named BX into AX, to found or miss.
	TESTL $const_hkObjNamespace, const_hkObjFlags(SI)(R12*1)
	JNE  handoff
	MOVL const_hkObjInt(SI)(R12*1), AX
	TESTL AX, AX
	JEQ  ownentries
	CMPB (SI)(AX*1), $const_hkTagProxy
	JEQ  handoff
ownentries:
	MOVL const_hkObjNext(SI)(R12*1), AX
	TESTL AX, AX
	JEQ  ownhashless
	MOVL const_hkExtHash(SI)(AX*1), AX
	TESTL AX, AX
	JNE  ownhash
ownhashless:
	MOVL const_hkObjCount(SI)(R12*1), R8
	TESTL R8, R8
	JEQ  miss
	MOVL const_hkCellSize(SI)(R12*1), AX
	MOVL $const_hkDirectProps, R9
	CMPL AX, $const_hkObjTotal
	JEQ  ownscan
	MOVL $const_hkFnDirect, R9
	CMPL AX, $const_hkFnObjTotal
	JEQ  ownscan
	SUBL $const_hkEntriesStart, AX
	MOVL $0xAAAAAAAB, R9
	IMULQ AX, R9
	SHRQ $36, R9
ownscan:
	// R10: the block's cell, AX its entry, R9 its capacity, R8 the entries left, CX this block's.
	MOVQ R12, R10
	LEAQ const_hkEntriesStart(R12), AX
ownblock:
	MOVQ R8, CX
	CMPQ CX, R9
	CMOVQHI R9, CX
	SUBQ CX, R8
ownentry:
	CMPL (SI)(AX*1), BX
	JNE  ownskip
	TESTL $const_hkPropHidden, 4(SI)(AX*1)
	JEQ  found
ownskip:
	ADDQ $const_hkPropEntry, AX
	DECQ CX
	JNE  ownentry
	TESTQ R8, R8
	JEQ  miss
	CMPQ R10, R12
	JNE  ownext
	MOVL const_hkObjNext(SI)(R10*1), R10
	JMP  ownlinked
ownext:
	MOVL const_hkExtNext(SI)(R10*1), R10
ownlinked:
	TESTL R10, R10
	JEQ  miss
	LEAQ const_hkExtEntries(R10), AX
	MOVL $const_hkExtProps, R9
	JMP  ownblock
ownhash:
	// AX: the index's cell; R8 the buckets left, R9 the mask, CX the bucket.
	MOVL const_hkPHCap(SI)(AX*1), R8
	LEAL -1(R8), R9
	MOVL $const_hkPHMul, CX
	IMULL BX, CX
	ANDL R9, CX
ownprobe:
	TESTL R8, R8
	JEQ  miss
	IMUL3L $const_hkPHBucket, CX, R13
	ADDL AX, R13
	MOVL const_hkPHBuckets(SI)(R13*1), R10
	TESTL R10, R10
	JEQ  miss
	CMPL R10, BX
	JNE  ownbump
	MOVL const_hkPHBuckets+4(SI)(R13*1), R10
	ADDL const_hkPHBuckets+8(SI)(R13*1), R10
	ADDL $const_hkBody, R10
	CMPL (SI)(R10*1), BX
	JNE  ownbump
	TESTL $const_hkPropHidden, 4(SI)(R10*1)
	JNE  ownbump
	MOVQ R10, AX
	JMP  found
ownbump:
	INCL CX
	ANDL R9, CX
	DECL R8
	JMP  ownprobe
miss:
	// A level with no Symbol.hasInstance of its own goes on up. A function with no own "prototype"
	// hands off unless its tail is lazy: a prototype still to make is on no chain, so the walk (which
	// still meets any proxy on it) matches nothing.
	CMPL BX, const_hkPrototypeKey(SI)
	JNE  himiss
	MOVL const_hkObjInt(SI)(R12*1), AX
	TESTL $const_hkLazyTail, const_hkFuncFlags(SI)(AX*1)
	JEQ  handoff
	XORL BX, BX
	JMP  walk
found:
	// A Symbol.hasInstance short of Function.prototype hands off; "prototype" must be an object.
	CMPL BX, const_hkPrototypeKey(SI)
	JNE  handoff
	TESTL $const_hkPropAccessor, 4(SI)(AX*1)
	JNE  handoff
	MOVQ const_hkPropValue(SI)(AX*1), R9
	CMPQ R9, $const_hkKindObject
	JEQ  chain
	CMPQ R9, $const_hkKindFunction
	JNE  handoff
chain:
	MOVL const_hkPropValue+8(SI)(AX*1), BX
walk:
	MOVQ X4, CX
	MOVL 8(CX), R12
	XORL R13, R13
up:
	TESTL $const_hkObjNamespace, const_hkObjFlags(SI)(R12*1)
	JNE  handoff
	MOVL const_hkObjInt(SI)(R12*1), AX
	TESTL AX, AX
	JEQ  plain
	CMPB (SI)(AX*1), $const_hkTagProxy
	JEQ  handoff
plain:
	MOVL const_hkObjProto(SI)(R12*1), R12
	TESTL R12, R12
	JEQ  no
	CMPL R12, BX
	JEQ  yes
	INCQ R13
	CMPQ R13, $1024
	JCC  handoff
	JMP  up
yes:
	MOVL $1, AX
	JMP  answer
no:
	XORL AX, AX
answer:
	MOVQ X3, R10
	MOVQ $const_hkKindBool, (R10)
	MOVQ AX, 8(R10)
	JMP  R11
handoff:
	HANDOFF

// The Map, Set and WeakMap builtins' kernels: handTable with R9 its mode, the operation in the low
// byte (0 get, 1 has, 2 set or add, 3 delete), the brand (the table's tag) in the next, and bit 16 for a key that must
// be held weakly.
TEXT ·handMapGet(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $(const_hkTagMapTable<<8), R9
	JMP  ·handTable(SB)

TEXT ·handMapHas(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $(1|const_hkTagMapTable<<8), R9
	JMP  ·handTable(SB)

TEXT ·handMapSet(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $(2|const_hkTagMapTable<<8), R9
	JMP  ·handTable(SB)

TEXT ·handSetHas(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $(1|const_hkTagSetTable<<8), R9
	JMP  ·handTable(SB)

TEXT ·handWeakMapGet(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $(const_hkTagWeakMapTable<<8), R9
	JMP  ·handTable(SB)

TEXT ·handWeakMapHas(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $(1|const_hkTagWeakMapTable<<8), R9
	JMP  ·handTable(SB)

TEXT ·handWeakMapSet(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $(2|const_hkTagWeakMapTable<<8|1<<16), R9
	JMP  ·handTable(SB)

TEXT ·handMapDelete(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $(3|const_hkTagMapTable<<8), R9
	JMP  ·handTable(SB)

TEXT ·handSetAdd(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $(2|const_hkTagSetTable<<8), R9
	JMP  ·handTable(SB)

TEXT ·handSetDelete(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $(3|const_hkTagSetTable<<8), R9
	JMP  ·handTable(SB)

TEXT ·handSetClear(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $(4|const_hkTagSetTable<<8), R9
	JMP  ·handTable(SB)

TEXT ·handMapClear(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $(4|const_hkTagMapTable<<8), R9
	JMP  ·handTable(SB)

// handTable: a get, has, set, delete (3) or clear (4) on the table of the call's this (frame at window displacement R8) whose
// tag is the brand, as vm.htFind and htInsert do it: the key hashed as vm.hashValue does (a Number's
// bits with -0 as +0 and one hash for NaN, FNV-32 of a string's bytes, the kind and payload of any
// other), its bucket's chain walked by SameValueZero. A set overwrites the value it finds or appends
// the entry and links it, with room in the data region, into a young or remembered table
// (mem.Barrier). A BigInt key, a rope not yet flattened (the key or a stored one met in the chain), a
// full table, a key a WeakMap cannot hold and any other this hand the call off. X1 keeps the ops, X2
// the mode, X3 the frame's displacement; mem.HdrScratch1 the bucket's offset.
TEXT ·handTable(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ R9, X2
	MOVQ CX, X1
	MOVQ R8, X3
	CMPQ (DI)(R8*1), $const_hkKindObject
	JNE  handoff
	MOVL 8(DI)(R8*1), AX
	MOVL const_hkObjInt(SI)(AX*1), AX
	TESTL AX, AX
	JEQ  handoff
	MOVBLZX (SI)(AX*1), BX
	SHRQ $8, R9
	ANDQ $0xFF, R9
	CMPQ BX, R9
	JNE  handoff
	// AX: the table's cell, BX the stride.
	MOVL const_hkHTStride(SI)(AX*1), BX
	CMPL BX, $const_hkHTMapStride
	JEQ  stride
	CMPL BX, $const_hkHTSetStride
	JNE  handoff
stride:
	MOVQ X2, R9
	CMPB R9, $4
	JEQ  clear
	CMPB R9, $5
	JEQ  foreach
keyed:
	// R12, R13: the key, undefined when none was passed; R9 its hash.
	MOVQ $const_hkKindUndef, R12
	XORL R13, R13
	MOVQ CX, R9
	SHRQ $32, R9
	TESTW R9, R9
	JEQ  hashkey
	MOVQ 32(DI)(R8*1), R12
	MOVQ 40(DI)(R8*1), R13
hashkey:
	MOVQ X2, R9
	TESTQ R12, R12
	JEQ  number
	CMPQ R12, $const_hkKindString
	JEQ  string
	CMPQ R12, $const_hkKindBigInt
	JEQ  handoff
	CMPQ R12, $const_hkKindSmi
	JEQ  handoff
	BTQ  $16, R9
	JCC  identity
	CMPQ R12, $const_hkKindObject
	JEQ  identity
	CMPQ R12, $const_hkKindFunction
	JNE  handoff
identity:
	MOVQ R12, R9
	MOVQ R9, R10
	SHRQ $33, R10
	XORQ R10, R9
	MOVQ $const_hkMix64, R10
	IMULQ R10, R9
	MOVQ R9, R10
	SHRQ $33, R10
	XORQ R10, R9
	MOVQ R13, CX
	MOVQ CX, R10
	SHRQ $33, R10
	XORQ R10, CX
	MOVQ $const_hkMix64, R10
	IMULQ R10, CX
	MOVQ CX, R10
	SHRQ $33, R10
	XORQ R10, CX
	XORQ CX, R9
	JMP  bucket
number:
	BTQ  $16, R9
	JCS  handoff
	MOVQ R13, X0
	UCOMISD X0, X0
	JPS  nan
	XORPS X4, X4
	UCOMISD X4, X0
	JNE  bits
	XORL R13, R13
	XORL R9, R9
	JMP  bucket
nan:
	MOVL $0x7ff80000, R9
	JMP  bucket
bits:
	MOVQ R13, R9
	MOVQ R9, R10
	SHRQ $33, R10
	XORQ R10, R9
	MOVQ $const_hkMix64, R10
	IMULQ R10, R9
	MOVQ R9, R10
	SHRQ $33, R10
	XORQ R10, R9
	JMP  bucket
string:
	BTQ  $16, R9
	JCS  handoff
	CMPB (SI)(R13*1), $const_hkTagConsString
	JNE  sflat
	CMPL const_hkConsRight(SI)(R13*1), $0
	JNE  handoff
	MOVL const_hkConsLeft(SI)(R13*1), R13
sflat:
	MOVL const_hkBody(SI)(R13*1), CX
	LEAQ const_hkStrBytes(SI)(R13*1), R10
	MOVL $const_hkFNVBasis, R9
fnv:
	TESTQ CX, CX
	JEQ  bucket
	MOVBLZX (R10), R8
	XORL R8, R9
	IMUL3L $const_hkFNVPrime, R9, R9
	INCQ R10
	DECQ CX
	JMP  fnv
bucket:
	// R9 the data region, R10 the chains, CX the entry's index, R8 its offset.
	MOVL const_hkHTBucketCnt(SI)(AX*1), CX
	LEAL -1(CX), R10
	ANDL R10, R9
	LEAQ const_hkHTBuckets(AX)(R9*4), R10
	MOVQ R10, const_hkScratch1(SI)
	LEAL (const_hkHTHeaderSize+7)(CX*4), R9
	ANDL $-8, R9
	ADDQ AX, R9
	ADDQ $const_hkBody, R9
	MOVL const_hkHTDataCap(SI)(AX*1), R10
	IMULQ BX, R10
	ADDQ R9, R10
	MOVQ const_hkScratch1(SI), CX
	MOVL (SI)(CX*1), CX
chain:
	CMPL CX, $-1
	JEQ  absent
	MOVQ CX, R8
	IMULQ BX, R8
	ADDQ R9, R8
	CMPQ (SI)(R8*1), R12
	JNE  next
	CMPQ 8(SI)(R8*1), R13
	JEQ  hit
	TESTQ R12, R12
	JEQ  numeq
	CMPQ R12, $const_hkKindString
	JEQ  streq
	JMP  next
numeq:
	// Two Numbers with other bits are SameValueZero only as two NaNs.
	MOVQ 8(SI)(R8*1), X4
	UCOMISD X4, X4
	JPC  next
	UCOMISD X0, X0
	JPS  hit
	JMP  next
streq:
	// The stored string, flat or a flattened rope, against the key's; X4-X7 keep the index, the
	// chains, the stride and the data region meanwhile.
	MOVQ CX, X4
	MOVQ R10, X5
	MOVQ BX, X6
	MOVQ R9, X7
	MOVL 8(SI)(R8*1), R10
	CMPB (SI)(R10*1), $const_hkTagConsString
	JNE  stflat
	CMPL const_hkConsRight(SI)(R10*1), $0
	JNE  handoff
	MOVL const_hkConsLeft(SI)(R10*1), R10
	CMPL R10, R13
	JEQ  steq
stflat:
	MOVWLZX const_hkStrAux(SI)(R10*1), CX
	ANDW const_hkStrAux(SI)(R13*1), CX
	TESTL $const_hkStrInterned, CX
	JNE  stne
	MOVL const_hkBody(SI)(R10*1), CX
	CMPL CX, const_hkBody(SI)(R13*1)
	JNE  stne
	LEAQ const_hkStrBytes(SI)(R10*1), R10
	LEAQ const_hkStrBytes(SI)(R13*1), BX
stcmp8:
	CMPQ CX, $8
	JB   stcmp1
	MOVQ (R10), R9
	CMPQ R9, (BX)
	JNE  stne
	ADDQ $8, R10
	ADDQ $8, BX
	SUBQ $8, CX
	JMP  stcmp8
stcmp1:
	TESTQ CX, CX
	JEQ  steq
	MOVBLZX (R10), R9
	CMPB R9, (BX)
	JNE  stne
	INCQ R10
	INCQ BX
	DECQ CX
	JMP  stcmp1
steq:
	MOVQ X4, CX
	MOVQ X5, R10
	MOVQ X6, BX
	MOVQ X7, R9
	JMP  hit
stne:
	MOVQ X4, CX
	MOVQ X5, R10
	MOVQ X6, BX
	MOVQ X7, R9
next:
	LEAQ (R10)(CX*4), CX
	MOVL (SI)(CX*1), CX
	JMP  chain
hit:
	// R8: the entry; CX the out slot's frame.
	MOVQ const_hkStackSP(SI), CX
	ADDQ SI, CX
	MOVQ X2, R9
	ANDQ $0xFF, R9
	JEQ  value
	CMPQ R9, $1
	JEQ  yes
	CMPQ R9, $3
	JEQ  delete
	// A set: the value overwritten, into a young or remembered table, this the answer; an add finds
	// nothing to write.
	CMPL BX, $const_hkHTMapStride
	JNE  this
	TESTB $const_hkOld, const_hkGCFlags(SI)(AX*1)
	JEQ  setyoung
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(AX*1)
	JEQ  handoff
setyoung:
	ADDQ $16, R8
	JMP  put
value:
	MOVOU 16(SI)(R8*1), X4
	MOVOU X4, const_hkFrameHeader(CX)
	JMP  R11
delete:
	// The entry tombstoned in place (vm.htDelete): a missing key, an undefined value, one fewer live.
	MOVQ $const_hkKindMissing, (SI)(R8*1)
	MOVQ $0, 8(SI)(R8*1)
	CMPL BX, $const_hkHTMapStride
	JNE  shrink
	MOVQ $const_hkKindUndef, 16(SI)(R8*1)
	MOVQ $0, 24(SI)(R8*1)
shrink:
	DECL const_hkHTSize(SI)(AX*1)
yes:
	MOVL $1, R9
	JMP  boolean
absent:
	MOVQ const_hkStackSP(SI), CX
	ADDQ SI, CX
	MOVQ X2, R8
	ANDQ $0xFF, R8
	JEQ  undef
	CMPQ R8, $2
	JEQ  append
	XORL R9, R9
boolean:
	MOVQ $const_hkKindBool, const_hkFrameHeader(CX)
	MOVQ R9, const_hkFrameHeader+8(CX)
	JMP  R11
undef:
	MOVQ $const_hkKindUndef, const_hkFrameHeader(CX)
	MOVQ $0, const_hkFrameHeader+8(CX)
	JMP  R11
append:
	// The entry at the data region's end, linked at its bucket's head; a full region grows on the
	// bytecode tier.
	MOVL const_hkHTUsed(SI)(AX*1), CX
	CMPL CX, const_hkHTDataCap(SI)(AX*1)
	JCC  handoff
	TESTB $const_hkOld, const_hkGCFlags(SI)(AX*1)
	JEQ  addyoung
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(AX*1)
	JEQ  handoff
addyoung:
	MOVQ CX, R8
	IMULQ BX, R8
	ADDQ R9, R8
	MOVQ R12, (SI)(R8*1)
	MOVQ R13, 8(SI)(R8*1)
	MOVQ const_hkScratch1(SI), R9
	MOVL (SI)(R9*1), R12
	LEAQ (R10)(CX*4), R13
	MOVL R12, (SI)(R13*1)
	MOVL CX, (SI)(R9*1)
	INCL CX
	MOVL CX, const_hkHTUsed(SI)(AX*1)
	INCL const_hkHTSize(SI)(AX*1)
	ADDQ $16, R8
	MOVQ const_hkStackSP(SI), CX
	ADDQ SI, CX
	CMPL BX, $const_hkHTMapStride
	JNE  this
put:
	// R8: where the value goes (args[1], undefined when it was not passed); CX the out slot's frame.
	MOVQ X1, R10
	SHRQ $32, R10
	ANDQ $0xFFFF, R10
	CMPQ R10, $2
	JCS  undefval
	MOVQ X3, R9
	MOVOU 48(DI)(R9*1), X4
	MOVOU X4, (SI)(R8*1)
	JMP  this
undefval:
	MOVQ $const_hkKindUndef, (SI)(R8*1)
	MOVQ $0, 8(SI)(R8*1)
this:
	MOVQ X3, R9
	MOVOU (DI)(R9*1), X4
	MOVOU X4, const_hkFrameHeader(CX)
	JMP  R11
clear:
	// htClear's: each used entry's key Missing and a Map's value undefined, each bucket empty, the size
	// 0. Used stays: the bound an iterator made before reads, which sees the entries gone.
	MOVL const_hkHTUsed(SI)(AX*1), R9
	MOVL const_hkHTBucketCnt(SI)(AX*1), R10
	LEAQ (const_hkHTHeaderSize+7)(R10*4), R12
	ANDQ $~7, R12
	ADDQ AX, R12
centry:
	TESTQ R9, R9
	JEQ  cbuckets
	MOVQ $const_hkKindMissing, const_hkBody(SI)(R12*1)
	MOVQ $0, (const_hkBody+8)(SI)(R12*1)
	CMPL BX, $const_hkHTMapStride
	JNE  cnext
	MOVQ $const_hkKindUndef, (const_hkBody+16)(SI)(R12*1)
	MOVQ $0, (const_hkBody+24)(SI)(R12*1)
cnext:
	ADDQ BX, R12
	DECQ R9
	JMP  centry
cbuckets:
	LEAQ const_hkHTBuckets(AX), R12
cbucket:
	TESTQ R10, R10
	JEQ  cleared
	MOVL $const_hkHTEmpty, (SI)(R12*1)
	ADDQ $4, R12
	DECQ R10
	JMP  cbucket
cleared:
	MOVL $0, const_hkHTSize(SI)(AX*1)
	MOVQ const_hkStackSP(SI), AX
	LEAQ const_hkFrameHeader(SI)(AX*1), AX
	MOVQ $const_hkKindUndef, (AX)
	MOVQ $0, 8(AX)
	JMP  R11
foreach:
	// forEach (5) of a table with no entry (hand_arm64.s's handTable).
	MOVQ X1, R12
	SHRQ $32, R12
	TESTW R12, R12
	JEQ  handoff
	CMPQ 32(DI)(R8*1), $const_hkKindFunction
	JNE  handoff
	CMPL const_hkHTSize(SI)(AX*1), $0
	JNE  handoff
	MOVQ const_hkStackSP(SI), AX
	LEAQ const_hkFrameHeader(SI)(AX*1), AX
	MOVQ $const_hkKindUndef, (AX)
	MOVQ $0, 8(AX)
	JMP  R11
handoff:
	HANDOFF

// OUTSLOT leaves out slot 0's address, where a builtin kernel's answer goes, in r.
#define OUTSLOT(r) \
	MOVQ const_hkStackSP(SI), r; \
	LEAQ const_hkFrameHeader(SI)(r*1), r

// handContGet: the continuation-preserved data (mem.HdrContinuation).
TEXT ·handContGet(SB), NOSPLIT|NOFRAME, $0-0
	OUTSLOT(AX)
	MOVOU const_hkContinuation(SI), X0
	MOVOU X0, (AX)
	JMP  R11

// handContSet: the continuation-preserved data replaced by the first argument (undefined when none);
// the answer undefined.
TEXT ·handContSet(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R9
	SHRQ $32, R9
	TESTW R9, R9
	JEQ  none
	MOVOU 32(DI)(R8*1), X0
	MOVOU X0, const_hkContinuation(SI)
	JMP  done
none:
	MOVQ $const_hkKindUndef, const_hkContinuation(SI)
	MOVQ $0, const_hkContinuation+8(SI)
done:
	OUTSLOT(AX)
	MOVQ $const_hkKindUndef, (AX)
	MOVQ $0, 8(AX)
	JMP  R11

// handIsArray: Array.isArray of the first argument: an object whose internal cell is an elements cell
// or an array dictionary; a proxy hands off.
TEXT ·handIsArray(SB), NOSPLIT|NOFRAME, $0-0
	XORL BX, BX
	MOVQ CX, R9
	SHRQ $32, R9
	TESTW R9, R9
	JEQ  answer
	MOVQ 32(DI)(R8*1), R9
	CMPQ R9, $const_hkKindObject
	JEQ  object
	CMPQ R9, $const_hkKindFunction
	JNE  answer
object:
	MOVL 40(DI)(R8*1), R9
	MOVL const_hkObjInt(SI)(R9*1), R9
	TESTL R9, R9
	JEQ  answer
	MOVBLZX (SI)(R9*1), R9
	CMPL R9, $const_hkTagProxy
	JEQ  handoff
	CMPL R9, $const_hkTagElements
	JEQ  yes
	CMPL R9, $const_hkTagArrayDict
	JNE  answer
yes:
	MOVL $1, BX
answer:
	OUTSLOT(AX)
	MOVQ $const_hkKindBool, (AX)
	MOVQ BX, 8(AX)
	JMP  R11
handoff:
	HANDOFF

// handClz32: Math.clz32 of the first argument: a Number truncated, its low 32 bits counted (ToUint32);
// undefined or none is 32. A Number past an int64 or NaN and any other kind hand off.
TEXT ·handClz32(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $32, BX
	MOVQ CX, R9
	SHRQ $32, R9
	TESTW R9, R9
	JEQ  answer
	MOVQ 32(DI)(R8*1), R9
	CMPQ R9, $const_hkKindUndef
	JEQ  answer
	TESTQ R9, R9
	JNE  handoff
	MOVSD 40(DI)(R8*1), X0
	CVTTSD2SQ X0, R9
	MOVQ $0x8000000000000000, R10
	CMPQ R9, R10
	JEQ  handoff
	TESTL R9, R9
	JEQ  answer
	BSRL R9, R9
	MOVL $31, BX
	SUBL R9, BX
answer:
	CVTSQ2SD BX, X0
	OUTSLOT(AX)
	MOVQ $0, (AX)
	MOVSD X0, 8(AX)
	JMP  R11
handoff:
	HANDOFF

// handToLowerCase: a string this, flat or a flattened rope, of ASCII bytes and no capital letter is
// its own lower case. Anything else hands off.
TEXT ·handToLowerCase(SB), NOSPLIT|NOFRAME, $0-0
	CMPQ (DI)(R8*1), $const_hkKindString
	JNE  handoff
	MOVL 8(DI)(R8*1), AX
	CMPB (SI)(AX*1), $const_hkTagConsString
	JNE  flat
	CMPL const_hkConsRight(SI)(AX*1), $0
	JNE  handoff
	MOVL const_hkConsLeft(SI)(AX*1), AX
flat:
	MOVWLZX const_hkStrAux(SI)(AX*1), BX
	MOVL BX, R9
	ANDL $const_hkAsciiMask, R9
	CMPL R9, $const_hkAsciiNo
	JEQ  handoff
	MOVL const_hkBody(SI)(AX*1), R10
	LEAQ const_hkStrBytes(SI)(AX*1), R9
scan:
	TESTQ R10, R10
	JEQ  lower
	MOVBLZX (R9), R12
	TESTL $0x80, R12
	JNE  nonascii
	SUBL $65, R12
	CMPL R12, $26
	JCS  handoff
	INCQ R9
	DECQ R10
	JMP  scan
nonascii:
	ORL  $const_hkAsciiNo, BX
	MOVW BX, const_hkStrAux(SI)(AX*1)
	JMP  handoff
lower:
	ORL  $const_hkAsciiYes, BX
	MOVW BX, const_hkStrAux(SI)(AX*1)
	OUTSLOT(AX)
	MOVOU (DI)(R8*1), X0
	MOVOU X0, (AX)
	JMP  R11
handoff:
	HANDOFF

TEXT ·handStartsWith(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $0, R9
	JMP  ·handStrSearch(SB)

TEXT ·handEndsWith(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $1, R9
	JMP  ·handStrSearch(SB)

TEXT ·handIncludes(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $2, R9
	JMP  ·handStrSearch(SB)

TEXT ·handIndexOf(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $3, R9
	JMP  ·handStrSearch(SB)

TEXT ·handLastIndexOf(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $4, R9
	JMP  ·handStrSearch(SB)

// handStrSearch: startsWith (R9 0), endsWith (1), includes (2), indexOf (3) or lastIndexOf (4) of a
// string this, flat or a flattened rope, and one string argument of ASCII bytes (an unknown one classified once): a
// byte compare, since ASCII bytes never fall inside another character's encoding. indexOf's answer is
// a byte offset, so this must be ASCII too (classified as the argument is). A position argument, a
// non-ASCII search string, a rope and any other operand hand off. X0 keeps the mode.
TEXT ·handStrSearch(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ R9, X0
	MOVQ CX, R9
	SHRQ $32, R9
	CMPW R9, $1
	JNE  handoff
	CMPQ (DI)(R8*1), $const_hkKindString
	JNE  handoff
	CMPQ 32(DI)(R8*1), $const_hkKindString
	JNE  handoff
	// AX: this's cell, BX the search string's.
	MOVL 8(DI)(R8*1), AX
	CMPB (SI)(AX*1), $const_hkTagConsString
	JNE  thisflat
	CMPL const_hkConsRight(SI)(AX*1), $0
	JNE  handoff
	MOVL const_hkConsLeft(SI)(AX*1), AX
thisflat:
	MOVL 40(DI)(R8*1), BX
	CMPB (SI)(BX*1), $const_hkTagConsString
	JNE  argflat
	CMPL const_hkConsRight(SI)(BX*1), $0
	JNE  handoff
	MOVL const_hkConsLeft(SI)(BX*1), BX
argflat:
	MOVWLZX const_hkStrAux(SI)(BX*1), R9
	MOVL R9, R10
	ANDL $const_hkAsciiMask, R10
	CMPL R10, $const_hkAsciiYes
	JEQ  ascii
	TESTL R10, R10
	JNE  handoff
	MOVL const_hkBody(SI)(BX*1), R10
	CMPQ R10, $const_hkScanMax
	JHI  handoff
	LEAQ const_hkStrBytes(SI)(BX*1), R12
classify:
	TESTQ R10, R10
	JEQ  isascii
	TESTB $0x80, (R12)
	JNE  nonascii
	INCQ R12
	DECQ R10
	JMP  classify
nonascii:
	ORL  $const_hkAsciiNo, R9
	MOVW R9, const_hkStrAux(SI)(BX*1)
	JMP  handoff
isascii:
	ORL  $const_hkAsciiYes, R9
	MOVW R9, const_hkStrAux(SI)(BX*1)
ascii:
	MOVQ X0, R9
	CMPQ R9, $3
	JCS  counts
	MOVWLZX const_hkStrAux(SI)(AX*1), R9
	MOVL R9, R10
	ANDL $const_hkAsciiMask, R10
	CMPL R10, $const_hkAsciiYes
	JEQ  counts
	TESTL R10, R10
	JNE  handoff
	MOVL const_hkBody(SI)(AX*1), R10
	CMPQ R10, $const_hkScanMax
	JHI  handoff
	LEAQ const_hkStrBytes(SI)(AX*1), R12
tclassify:
	TESTQ R10, R10
	JEQ  tascii
	TESTB $0x80, (R12)
	JNE  tnonascii
	INCQ R12
	DECQ R10
	JMP  tclassify
tnonascii:
	ORL  $const_hkAsciiNo, R9
	MOVW R9, const_hkStrAux(SI)(AX*1)
	JMP  handoff
tascii:
	ORL  $const_hkAsciiYes, R9
	MOVW R9, const_hkStrAux(SI)(AX*1)
counts:
	// R10: the search string's byte count; R12 the first candidate, R13 the last; CX the answer. A
	// search string of more than hkScanMax bytes, or a search over every candidate of more than
	// hkScanMax byte compares, is left to Go.
	MOVL const_hkBody(SI)(BX*1), R10
	MOVL const_hkBody(SI)(AX*1), R13
	CMPQ R10, $const_hkScanMax
	JHI  handoff
	MOVQ X0, R9
	CMPQ R9, $2
	JCS  scanok
	MOVQ R10, R9
	IMULQ R13, R9
	CMPQ R9, $const_hkScanMax
	JHI  handoff
scanok:
	XORL CX, CX
	CMPQ R13, R10
	JCS  answer
	SUBQ R10, R13
	XORL R12, R12
	MOVQ X0, R9
	CMPQ R9, $1
	JEQ  fromlast
	CMPQ R9, $4
	JNE  start
fromlast:
	MOVQ R13, R12
	JMP  candidate
start:
	TESTQ R9, R9
	JNE  candidate
	XORL R13, R13
candidate:
	// this's bytes from R12 against the search string's: R9 and R8 walk them, R11's slot in X1.
	MOVQ R11, X1
	LEAQ const_hkStrBytes(SI)(AX*1), R9
	ADDQ R12, R9
	LEAQ const_hkStrBytes(SI)(BX*1), R8
	MOVQ R10, R11
cmp:
	TESTQ R11, R11
	JEQ  found
	MOVBLZX (R9), CX
	CMPB CL, (R8)
	JNE  miss
	INCQ R9
	INCQ R8
	DECQ R11
	JMP  cmp
miss:
	MOVQ X1, R11
	XORL CX, CX
	MOVQ X0, R9
	CMPQ R9, $4
	JEQ  back
	INCQ R12
	CMPQ R12, R13
	JLS  candidate
	JMP  answer
back:
	TESTQ R12, R12
	JEQ  answer
	DECQ R12
	JMP  candidate
found:
	MOVQ X1, R11
	MOVL $1, CX
answer:
	OUTSLOT(AX)
	MOVQ X0, R9
	CMPQ R9, $3
	JCC  index
	MOVQ $const_hkKindBool, (AX)
	MOVQ CX, 8(AX)
	JMP  R11
index:
	MOVQ $-1, R9
	TESTQ CX, CX
	CMOVQNE R12, R9
	CVTSQ2SD R9, X0
	MOVQ $0, (AX)
	MOVSD X0, 8(AX)
	JMP  R11
handoff:
	HANDOFF

// handNewArray: R[a] = [R[b], ..., R[b+c-1]], as OpNewArray's step makes it: an object of the
// running realm's Array.prototype over an elements cell of exactly c slots, a nonempty all-Number
// literal born in the double format (raw f64 payloads), any other holey once it holds another kind,
// both cells bumped from the allocation buffer. More than hkNewArrayMax elements, a Smi and a full
// buffer hand off.
TEXT ·handNewArray(SB), NOSPLIT|NOFRAME, $0-0
	BTQ  $50, CX
	JCS  enum
	SLOTS
	BTQ  $49, CX
	JCS  enum
	BTQ  $48, CX
	JCS  create
	MOVQ CX, R12
	SHRQ $32, R12
	ANDQ $0xFFFF, R12
	CMPQ R12, $const_hkNewArrayMax
	JHI  handoff
	// BX: the format.
	XORL BX, BX
	TESTQ R12, R12
	JEQ  sized
	MOVL $const_hkElemFmtDouble, BX
	MOVQ R8, R9
	MOVQ R12, R13
kinds:
	MOVQ (DI)(R9*1), AX
	CMPQ AX, $const_hkKindSmi
	JEQ  handoff
	TESTQ AX, AX
	JEQ  number
	MOVL $const_hkElemFmtHoley, BX
number:
	ADDQ $16, R9
	DECQ R13
	JNE  kinds
sized:
	// AX: the object, R9 the elements cell, R13 its size.
	MOVQ R12, R13
	SHLQ $4, R13
	ADDQ $const_hkElemCellBase, R13
rebump:
	MOVQ const_hkHeapNext(SI), AX
	LEAQ const_hkExoObjTotal(AX), R9
	LEAQ (R9)(R13*1), CX
	CMPQ CX, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ CX, const_hkHeapNext(SI)
	// The elements: header (tag, format, size), length and capacity, flags 0.
	MOVQ R13, CX
	SHLQ $32, CX
	MOVQ BX, R13
	SHLQ $24, R13
	ORQ  R13, CX
	ORQ  $const_hkTagElements, CX
	MOVQ CX, (SI)(R9*1)
	MOVQ R12, CX
	SHLQ $32, CX
	ORQ  R12, CX
	MOVQ CX, 8(SI)(R9*1)
	MOVQ $0, 16(SI)(R9*1)
	// The object, an exotic cell of one direct entry, its internal cell the elements.
	MOVQ $const_hkExoObjHeader, CX
	MOVQ CX, (SI)(AX*1)
	MOVQ $0, 8(SI)(AX*1)
	MOVQ $0, 16(SI)(AX*1)
	MOVQ $0, 24(SI)(AX*1)
	MOVQ $0, const_hkEntriesStart(SI)(AX*1)
	MOVL const_hkArrayProto(SI), CX
	MOVL CX, const_hkObjProto(SI)(AX*1)
	MOVL R9, const_hkObjInt(SI)(AX*1)
	// The slots: CX walks them, R8 the values (-1 for ArrayCreate's holes, -2 for OpEnumKeys' keys),
	// R13 counts.
	LEAQ 24(R9), CX
	MOVQ R12, R13
	CMPQ R8, $-1
	JEQ  holes
	CMPQ R8, $-2
	JEQ  efill
	CMPL BX, $const_hkElemFmtDouble
	JEQ  doubles
pairs:
	TESTQ R13, R13
	JEQ  done
	MOVOU (DI)(R8*1), X0
	MOVOU X0, (SI)(CX*1)
	ADDQ $16, R8
	ADDQ $16, CX
	DECQ R13
	JMP  pairs
doubles:
	// The pad word, the payloads, and the rest of the slot region zeroed.
	MOVQ $0, (SI)(CX*1)
	ADDQ $8, CX
payload:
	TESTQ R13, R13
	JEQ  rest
	MOVQ 8(DI)(R8*1), BX
	MOVQ BX, (SI)(CX*1)
	ADDQ $16, R8
	ADDQ $8, CX
	DECQ R13
	JMP  payload
rest:
	LEAQ -1(R12), R13
clear:
	TESTQ R13, R13
	JEQ  done
	MOVQ $0, (SI)(CX*1)
	ADDQ $8, CX
	DECQ R13
	JMP  clear
done:
	MOVQ $const_hkKindObject, (DI)(R10*1)
	MOVQ AX, 8(DI)(R10*1)
	JMP  R11
create:
	// Selector 1 is OpArrayCreate (hand_arm64.s's handNewArray).
	CMPQ (DI)(R8*1), $0
	JNE  handoff
	MOVSD 8(DI)(R8*1), X0
	CVTTSD2SQ X0, R12
	CVTSQ2SD R12, X1
	UCOMISD X0, X1
	JNE  handoff
	JPS  handoff
	TESTQ R12, R12
	JLT  handoff
	CMPQ R12, $const_hkNewArrayMax
	JHI  handoff
	MOVQ $-1, R8
	XORL BX, BX
	TESTQ R12, R12
	JEQ  sized
	MOVL $const_hkElemFmtHoley, BX
	JMP  sized
holes:
	TESTQ R13, R13
	JEQ  done
	MOVQ $const_hkKindMissing, (SI)(CX*1)
	MOVQ $0, 8(SI)(CX*1)
	ADDQ $16, CX
	DECQ R13
	JMP  holes
enum:
	// Selector 2 is OpEnumKeys (hand_arm64.s's handNewArray). AX: the object, kept in hkScratch3; R12
	// its enumerable string keys, counted over its own cell's entries and then its extension cells':
	// R9 the entry, R8 the entries left in its block, R13 in all, hkScratch2 the word that links the
	// next block.
	CMPQ (DI)(R8*1), $const_hkKindObject
	JNE  handoff
	MOVL 8(DI)(R8*1), AX
	CMPL const_hkObjInt(SI)(AX*1), $0
	JNE  handoff
	TESTL $(const_hkHasIndexed|const_hkObjBoxedProps|const_hkObjNamespace), const_hkObjFlags(SI)(AX*1)
	JNE  handoff
	MOVQ AX, const_hkScratch3(SI)
	XORL R12, R12
	MOVL const_hkObjCount(SI)(AX*1), R13
	LEAQ const_hkObjNext(AX), R9
	MOVQ R9, const_hkScratch2(SI)
	LEAQ const_hkEntriesStart(AX), R9
	MOVL const_hkCellSize(SI)(AX*1), R8
	SUBQ $const_hkEntriesStart, R8
	MOVL $0xAAAAAAAB, BX
	IMULQ BX, R8
	SHRQ $36, R8
	CMPQ R13, R8
	CMOVQCS R13, R8
ecount:
	TESTQ R8, R8
	JNE  ecentry
	TESTQ R13, R13
	JEQ  ecounted
	MOVQ const_hkScratch2(SI), R9
	MOVL (SI)(R9*1), R9
	TESTL R9, R9
	JEQ  handoff
	LEAQ const_hkExtNext(R9), R8
	MOVQ R8, const_hkScratch2(SI)
	LEAQ const_hkExtEntries(R9), R9
	MOVQ $const_hkExtProps, R8
	CMPQ R13, R8
	CMOVQCS R13, R8
	JMP  ecount
ecentry:
	MOVL 4(SI)(R9*1), BX
	TESTL $const_hkPropHidden, BX
	JNE  enext
	TESTL $const_hkPropEnumerable, BX
	JEQ  enext
	MOVL (SI)(R9*1), BX
	CMPB (SI)(BX*1), $const_hkTagString
	JNE  enext
	INCQ R12
enext:
	ADDQ $const_hkPropEntry, R9
	DECQ R8
	DECQ R13
	JMP  ecount
ecounted:
	CMPQ R12, $const_hkNewArrayMax
	JHI  handoff
echain:
	// AX: each object up the chain, walked block by block: R9 the entry, BX the entries left in its
	// block, R13 in all, hkScratch2 the word that links the next.
	BTQ  $50, CX
	JCS  eborn
	MOVL const_hkObjProto(SI)(AX*1), AX
elevel:
	TESTL AX, AX
	JEQ  eborn
	CMPL const_hkObjInt(SI)(AX*1), $0
	JNE  handoff
	TESTL $(const_hkHasIndexed|const_hkObjBoxedProps|const_hkObjNamespace), const_hkObjFlags(SI)(AX*1)
	JNE  handoff
	MOVL const_hkObjCount(SI)(AX*1), R13
	MOVL const_hkCellSize(SI)(AX*1), BX
	SUBQ $const_hkEntriesStart, BX
	MOVL $0xAAAAAAAB, CX
	IMULQ CX, BX
	SHRQ $36, BX
	LEAQ const_hkObjNext(AX), CX
	MOVQ CX, const_hkScratch2(SI)
	LEAQ const_hkEntriesStart(AX), R9
	CMPQ R13, BX
	CMOVQCS R13, BX
eblock:
	TESTQ BX, BX
	JNE  eentry
	TESTQ R13, R13
	JEQ  eup
	MOVQ const_hkScratch2(SI), CX
	MOVL (SI)(CX*1), CX
	TESTL CX, CX
	JEQ  handoff
	LEAQ const_hkExtEntries(CX), R9
	LEAQ const_hkExtNext(CX), CX
	MOVQ CX, const_hkScratch2(SI)
	MOVQ $const_hkExtProps, BX
	CMPQ R13, BX
	CMOVQCS R13, BX
	JMP  eblock
eentry:
	MOVL 4(SI)(R9*1), CX
	TESTL $const_hkPropHidden, CX
	JNE  eskip
	TESTL $const_hkPropEnumerable, CX
	JNE  handoff
eskip:
	ADDQ $const_hkPropEntry, R9
	DECQ BX
	DECQ R13
	JMP  eblock
eup:
	MOVL const_hkObjProto(SI)(AX*1), AX
	JMP  elevel
eborn:
	MOVQ $-2, R8
	XORL BX, BX
	TESTQ R12, R12
	JEQ  sized
	MOVL $const_hkElemFmtHoley, BX
	JMP  sized
efill:
	// The keys again, over the same blocks: R12 the entry, R8 the entries left in its block, R13 in
	// all, R9 the word that links the next block.
	MOVQ const_hkScratch3(SI), R12
	MOVL const_hkObjCount(SI)(R12*1), R13
	LEAQ const_hkObjNext(R12), R9
	MOVL const_hkCellSize(SI)(R12*1), R8
	SUBQ $const_hkEntriesStart, R8
	MOVL $0xAAAAAAAB, BX
	IMULQ BX, R8
	SHRQ $36, R8
	CMPQ R13, R8
	CMOVQCS R13, R8
	LEAQ const_hkEntriesStart(R12), R12
efloop:
	TESTQ R8, R8
	JNE  efentry
	TESTQ R13, R13
	JEQ  done
	MOVL (SI)(R9*1), R12
	TESTL R12, R12
	JEQ  handoff
	LEAQ const_hkExtNext(R12), R9
	LEAQ const_hkExtEntries(R12), R12
	MOVQ $const_hkExtProps, R8
	CMPQ R13, R8
	CMOVQCS R13, R8
	JMP  efloop
efentry:
	MOVL 4(SI)(R12*1), BX
	TESTL $const_hkPropHidden, BX
	JNE  efnext
	TESTL $const_hkPropEnumerable, BX
	JEQ  efnext
	MOVL (SI)(R12*1), BX
	CMPB (SI)(BX*1), $const_hkTagString
	JNE  efnext
	MOVQ $const_hkKindString, (SI)(CX*1)
	MOVQ BX, 8(SI)(CX*1)
	ADDQ $16, CX
efnext:
	ADDQ $const_hkPropEntry, R12
	DECQ R8
	DECQ R13
	JMP  efloop
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handConcat: R[a] = R[b] + R[c] for two strings, as concatStrRefs joins them: an empty side gives
// the other; a result of hkConsThreshold bytes or more is a rope (ASCII when both sides are known to
// be), a smaller one of two flat or flattened ASCII strings a fresh flat copy; both bumped from the
// allocation buffer. A small join of a non-ASCII or unknown side (whose surrogate seam concatStrRefs
// repairs), a rope to flatten and a full buffer hand off.
TEXT ·handConcat(SB), NOSPLIT|NOFRAME, $0-0
again:
	CMPQ (DI)(R9*1), $const_hkKindString
	JNE  convert
	// AX: the left string, BX the right; R12, R13 their byte counts.
	MOVL 8(DI)(R8*1), AX
	MOVL 8(DI)(R9*1), BX
	MOVL const_hkBody(SI)(AX*1), R12
	MOVL const_hkBody(SI)(BX*1), R13
	TESTL R12, R12
	JEQ  right
	TESTL R13, R13
	JEQ  left
	LEAQ (R12)(R13*1), CX
	CMPQ CX, $const_hkConsThreshold
	JCS  flat
	// A rope: its length, its sides, and ASCII when both are known to be.
rebump:
	MOVQ const_hkHeapNext(SI), R12
	LEAQ const_hkConsTotal(R12), R13
	CMPQ R13, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ R13, const_hkHeapNext(SI)
	MOVQ $const_hkConsHeader, R13
	MOVWLZX const_hkStrAux(SI)(AX*1), R8
	ANDL $const_hkAsciiMask, R8
	CMPL R8, $const_hkAsciiYes
	JNE  store
	MOVWLZX const_hkStrAux(SI)(BX*1), R8
	ANDL $const_hkAsciiMask, R8
	CMPL R8, $const_hkAsciiYes
	JNE  store
	ORQ  $(const_hkAsciiYes<<16), R13
store:
	MOVQ R13, (SI)(R12*1)
	MOVL CX, 8(SI)(R12*1)
	MOVL AX, 12(SI)(R12*1)
	MOVQ BX, 16(SI)(R12*1)
	JMP  answer
flat:
	// Both sides flat (a flattened rope's flat cell) and ASCII.
	CMPB (SI)(AX*1), $const_hkTagConsString
	JNE  lflat
	CMPL const_hkConsRight(SI)(AX*1), $0
	JNE  handoff
	MOVL const_hkConsLeft(SI)(AX*1), AX
lflat:
	CMPB (SI)(BX*1), $const_hkTagConsString
	JNE  rflat
	CMPL const_hkConsRight(SI)(BX*1), $0
	JNE  handoff
	MOVL const_hkConsLeft(SI)(BX*1), BX
rflat:
	MOVWLZX const_hkStrAux(SI)(AX*1), R8
	ANDL $const_hkAsciiMask, R8
	CMPL R8, $const_hkAsciiYes
	JNE  handoff
	MOVWLZX const_hkStrAux(SI)(BX*1), R8
	ANDL $const_hkAsciiMask, R8
	CMPL R8, $const_hkAsciiYes
	JNE  handoff
	// R8: the cell's size, the bytes rounded up to a word; R12 the cell.
	LEAQ (const_hkStrCellBase+7)(CX), R8
	ANDQ $-8, R8
rebump2:
	MOVQ const_hkHeapNext(SI), R12
	LEAQ (R12)(R8*1), R13
	CMPQ R13, const_hkHeapLimit(SI)
	JHI  refill2
	MOVQ R13, const_hkHeapNext(SI)
	SHLQ $32, R8
	MOVQ $const_hkStrHeader, R13
	ORQ  R8, R13
	MOVQ R13, (SI)(R12*1)
	MOVL CX, 8(SI)(R12*1)
	MOVL CX, 12(SI)(R12*1)
	// The bytes: R8 the destination, R13 the source, CX the count.
	LEAQ const_hkStrCellBase(SI)(R12*1), R8
	LEAQ const_hkStrBytes(SI)(AX*1), R13
	MOVL const_hkBody(SI)(AX*1), CX
lcopy:
	TESTQ CX, CX
	JEQ  rstart
	MOVB (R13), AX
	MOVB AX, (R8)
	INCQ R13
	INCQ R8
	DECQ CX
	JMP  lcopy
rstart:
	LEAQ const_hkStrBytes(SI)(BX*1), R13
	MOVL const_hkBody(SI)(BX*1), CX
rcopy:
	TESTQ CX, CX
	JEQ  answer
	MOVB (R13), AX
	MOVB AX, (R8)
	INCQ R13
	INCQ R8
	DECQ CX
	JMP  rcopy
answer:
	MOVQ $const_hkKindString, (DI)(R10*1)
	MOVQ R12, 8(DI)(R10*1)
	JMP  R11
left:
	MOVOU (DI)(R8*1), X0
	MOVOU X0, (DI)(R10*1)
	JMP  R11
right:
	MOVOU (DI)(R9*1), X0
	MOVOU X0, (DI)(R10*1)
	JMP  R11
convert:
	// The right side is ToString'd into out slot 0, which stands for slot c from here on. A Number
	// is Number.prototype.toString's answer, entered as a call of it on slot c, returning to
	// handConcatConv with the operands in the scratch words.
	MOVQ (DI)(R9*1), AX
	TESTQ AX, AX
	JNE  primitive
	MOVQ R11, const_hkScratch0(SI)
	MOVQ CX, const_hkScratch1(SI)
	LEAQ ·handConcatConv(SB), R11
	ADDQ $const_hkHandoffLen, R11
	MOVQ R9, R8
	XORL CX, CX
	MOVQ const_hkJitCore(SI), AX
	MOVQ (const_hkGenNumberToString*8)(AX), AX
	JMP  AX
primitive:
	PRIMSTR(R9)
	OUTSLOT(R13)
	MOVQ $const_hkKindString, (R13)
	MOVQ AX, 8(R13)
	MOVQ R13, R9
	SUBQ DI, R9
	JMP  again
refill:
	REFILL(rebump)
	JMP  handoff
refill2:
	REFILL(rebump2)
handoff:
	HANDOFF

// handConcatConv: where the Number's string returns to handConcat: its first HandoffLen bytes are the
// decline, the handoff of the site handConcat was entered from (the saved return address less
// HandoffLen: mov r11, [rsi+hkScratch0]; sub r11, 11; jmp r11), the rest takes the answer in out slot 0
// for slot c and concatenates.
TEXT ·handConcatConv(SB), NOSPLIT|NOFRAME, $0-0
	BYTE $0x4C; BYTE $0x8B; BYTE $0x5E; BYTE $const_hkScratch0
	BYTE $0x49; BYTE $0x83; BYTE $0xEB; BYTE $const_hkHandoffLen
	BYTE $0x41; BYTE $0xFF; BYTE $0xE3
	MOVQ const_hkScratch0(SI), R11
	MOVQ const_hkScratch1(SI), CX
	SLOTS
	OUTSLOT(R9)
	SUBQ DI, R9
	JMP  ·handConcat(SB)

// handToString: OpToString of a Number, undefined, null or a Boolean, answered in out slot 0, which
// the template's landing copies into slot a. A Number is Number.prototype.toString's answer, entered as
// a call of it on slot b with no argument; the others are the realm's interned strings.
TEXT ·handToString(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R8
	SHRQ $16, R8
	ANDQ $0xFFFF, R8
	SHLQ $4, R8
	CMPQ (DI)(R8*1), $0
	JEQ  number
	PRIMSTR(R8)
	OUTSLOT(R9)
	MOVQ $const_hkKindString, (R9)
	MOVQ AX, 8(R9)
	JMP  R11
number:
	XORL CX, CX
	MOVQ const_hkJitCore(SI), AX
	MOVQ (const_hkGenNumberToString*8)(AX), AX
	JMP  AX
handoff:
	HANDOFF

// handConstruct: R[a] = new R[b+1](...R[b+2 .. b+2+c]): a host constructor whose flags name a
// constructing kernel (HandMapNew, HandSetNew) runs it with R8 the call's frame displacement, as
// handCall enters a builtin, the selector's bit 0 saying construct; a JavaScript base constructor as
// hand_arm64.s's does. Every other constructor hands off.
TEXT ·handConstruct(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R8
	SHRQ $16, R8
	ANDQ $0xFFFF, R8
	SHLQ $4, R8
	CMPQ 16(DI)(R8*1), $const_hkKindFunction
	JNE  handoff
	MOVL 24(DI)(R8*1), AX
	MOVL const_hkObjInt(SI)(AX*1), AX
	TESTL AX, AX
	JEQ  handoff
	CMPB (SI)(AX*1), $const_hkTagFuncCell
	JNE  handoff
	CMPL const_hkFuncKind(SI)(AX*1), $const_hkFuncKindHost
	JNE  js
	MOVQ AX, R9
	MOVL const_hkFuncFlags(SI)(AX*1), AX
	SHRL $const_hkNativeShift, AX
	JEQ  gocall
	DECL AX
	CMPL AX, $const_hkHandMapNew
	JEQ  run
	CMPL AX, $const_hkHandWeakMapNew
	JEQ  run
	CMPL AX, $const_hkHandWeakSetNew
	JEQ  run
	CMPL AX, $const_hkHandU8New
	JEQ  run
	CMPL AX, $const_hkHandArrayCtor
	JEQ  run
	CMPL AX, $const_hkHandPromiseCtor
	JEQ  run
	CMPL AX, $const_hkHandSetNew
	JNE  handoff
run:
	BTSQ $48, CX
	MOVQ const_hkJitCore(SI), R9
	MOVQ (R9)(AX*8), R9
	JMP  R9
gocall:
	// Any other host constructor Go makes in place (handGoCall).
	MOVQ R9, const_hkScratch0(SI)
	BTSQ $const_hkGoCallConstructBit, CX
	MOVQ CX, const_hkScratch1(SI)
	JMP  ·handGoCall(SB)
js:
	CMPL const_hkFuncKind(SI)(AX*1), $const_hkFuncKindJS
	JNE  handoff
	TESTL $const_hkLazyTail, const_hkFuncFlags(SI)(AX*1)
	JNE  handoff
	MOVL const_hkFuncTarget(SI)(AX*1), AX
	CMPL AX, const_hkFnTab+4(SI)
	JCC  handoff
	SHLQ $const_hkFnTabShift, AX
	MOVL const_hkFnTab(SI), R9
	ADDQ AX, R9
	ADDQ SI, R9
	CMPQ (R9), $0
	JEQ  handoff
	MOVL 24(DI)(R8*1), R10
	MOVL const_hkObjInt(SI)(R10*1), R10
	TESTL $const_hkDerivedEnter, const_hkFuncFlags(SI)(R10*1)
	JNE  derived
	TESTL $const_hkFnPlainCtor, const_hkFnTabFlags(R9)
	JEQ  handoff
	// BX: the prototype, the constructor's "prototype" entry among its direct ones or, past the end of
	// its cell (a function born with its length and name deferred has room for one), the first
	// extension block's, data and an object. R12 is the block, R10 its entry, AX its end, R9 the
	// entries left.
	MOVL 24(DI)(R8*1), R12
	MOVL const_hkPrototypeKey(SI), R13
	LEAQ const_hkEntriesStart(R12), R10
	MOVL const_hkCellSize(SI)(R12*1), AX
	ADDQ R12, AX
	MOVL const_hkObjCount(SI)(R12*1), R9
protoscan:
	TESTQ R9, R9
	JEQ  handoff
	LEAQ const_hkPropEntry(R10), BX
	CMPQ BX, AX
	JHI  protonext
	CMPL (SI)(R10*1), R13
	JEQ  protofound
	ADDQ $const_hkPropEntry, R10
	DECQ R9
	JMP  protoscan
protonext:
	CMPL R12, 24(DI)(R8*1)
	JNE  handoff
	MOVL const_hkObjNext(SI)(R12*1), R12
	TESTL R12, R12
	JEQ  handoff
	LEAQ const_hkExtEntries(R12), R10
	LEAQ (const_hkExtEntries+const_hkExtProps*const_hkPropEntry)(R12), AX
	JMP  protoscan
protofound:
	TESTL $(const_hkPropAccessor|const_hkPropHidden), 4(SI)(R10*1)
	JNE  handoff
	MOVQ const_hkPropValue(SI)(R10*1), AX
	CMPQ AX, $const_hkKindObject
	JEQ  protook
	CMPQ AX, $const_hkKindFunction
	JNE  handoff
protook:
	MOVL (const_hkPropValue+8)(SI)(R10*1), BX
	// The instance, as handNewObject births one, of that prototype, of the constructor's instance
	// capacity (value.FuncFlagCtorCapShift); before its first construct has taken it, Go does.
	MOVL 24(DI)(R8*1), R10
	MOVL const_hkObjInt(SI)(R10*1), R10
	MOVL const_hkFuncFlags(SI)(R10*1), R10
	SHRL $const_hkCtorCapShift, R10
	TESTL R10, R10
	JEQ  handoff
	IMUL3Q $const_hkPropEntry, R10, R9
	ADDQ $const_hkEntriesStart, R9
rebump:
	MOVQ const_hkHeapNext(SI), AX
	LEAQ (AX)(R9*1), R12
	CMPQ R12, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ R12, const_hkHeapNext(SI)
	SHLQ $32, R9
	ORQ  $const_hkTagObject, R9
	MOVQ R9, (SI)(AX*1)
	MOVQ $0, 8(SI)(AX*1)
	MOVQ $0, 16(SI)(AX*1)
	MOVQ $0, 24(SI)(AX*1)
	LEAQ const_hkEntriesStart(AX), R9
izero:
	MOVQ $0, (SI)(R9*1)
	ADDQ $const_hkPropEntry, R9
	DECQ R10
	JNE  izero
	MOVL BX, const_hkObjProto(SI)(AX*1)
	// The constructor's instance root (value.FuncCtorShapeOff), while it is still its prototype's.
	MOVL 24(DI)(R8*1), R10
	MOVL const_hkObjInt(SI)(R10*1), R10
	MOVL const_hkFuncCtorShape(SI)(R10*1), R10
	TESTL R10, R10
	JEQ  ishaped
	CMPL const_hkShapeProto(SI)(R10*1), BX
	JNE  ishaped
	MOVL R10, const_hkObjShape(SI)(AX*1)
ishaped:
	MOVQ $const_hkKindObject, (DI)(R8*1)
	MOVQ AX, 8(DI)(R8*1)
	MOVOU (DI)(R8*1), X2
	MOVOU 16(DI)(R8*1), X3
	BTSQ $48, CX
	JMP  ·handCallJS(SB)
derived:
	// A derived constructor whose returns give its result (hand_arm64.s's handConstruct).
	MOVBLZX const_hkFnTabFlags+1(R9), AX
	CMPB AL, const_hkRealm(SI)
	JNE  handoff
	MOVQ $const_hkKindMissing, (DI)(R8*1)
	MOVQ $0, 8(DI)(R8*1)
	MOVOU (DI)(R8*1), X2
	MOVOU 16(DI)(R8*1), X3
	MOVOU X3, X5
	BTSQ $48, CX
	BTSQ $50, CX
	JMP  ·handCallJS(SB)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

TEXT ·handMapNew(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $const_hkTagMapTable, BX
	MOVL $const_hkHTMapStride, R12
	MOVL $const_hkMapTableTotal, R13
	JMP  ·handCollectionNew(SB)

TEXT ·handSetNew(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $const_hkTagSetTable, BX
	MOVL $const_hkHTSetStride, R12
	MOVL $const_hkSetTableTotal, R13
	JMP  ·handCollectionNew(SB)

TEXT ·handWeakMapNew(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $const_hkTagWeakMapTable, BX
	MOVL $const_hkHTMapStride, R12
	MOVL $const_hkMapTableTotal, R13
	JMP  ·handCollectionNew(SB)

TEXT ·handWeakSetNew(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $const_hkTagWeakSetTable, BX
	MOVL $const_hkHTSetStride, R12
	MOVL $const_hkSetTableTotal, R13
	JMP  ·handCollectionNew(SB)

// handCollectionNew: new Map(), new Set(), new WeakMap() or new WeakSet() (BX the table's tag, R12 its
// stride, R13 its cell's size) with no iterable (none, undefined or null), constructed (the selector's
// bit 0): an object of the constructor's own data "prototype" over an empty table of hkHTInitCap
// buckets and entries, as hostMapCtor's construct makes them, both bumped from the allocation buffer.
// new Map(m) and new Set(s) copy the table of m (s) when iterating it and adding each entry is
// unobservable: m is a Map of the realm's %Map.prototype% with no own property while the Map
// protocol's latch is clear, its table has no deleted entry, and the new object's prototype is
// %Map.prototype%, whose "set" is still the intrinsic adder (the realm's copy block, X1).
// new Map(a) and new Set(a) of an array a read its elements when iterating it is unobservable: a is a
// genuine array of the realm's %Array.prototype% with no own property while the Array-values
// protocol's latches are clear (handForOfGuard's), at most hkCollNewMax elements, each present, in a
// 16-byte or an unboxed double format; a Map's elements are each an array of that prototype with
// elements 0 and 1 present, and every key but a BigInt, a Smi and a rope not yet flattened hashes in
// machine code. All of it is checked before anything is written, then the table is allocated with
// room for the length, so that it never grows, and each entry is inserted as handTable's set does
// (X0 the elements, X2 the capacity, X3 set). A call, any other iterable, a prototype found
// elsewhere and a full buffer hand off.
TEXT ·handCollectionNew(SB), NOSPLIT|NOFRAME, $0-0
	BTQ  $48, CX
	JCC  handoff
	MOVQ CX, R9
	SHRQ $32, R9
	TESTW R9, R9
	JEQ  empty
	MOVQ 32(DI)(R8*1), R9
	CMPQ R9, $const_hkKindUndef
	JEQ  empty
	CMPQ R9, $const_hkKindNull
	JEQ  empty
	CMPQ R9, $const_hkKindObject
	JNE  handoff
	// X0: the table to copy, R13 its size; X1 the realm's copy block for it.
	MOVL const_hkRealmProtos(SI), R9
	TESTL R9, R9
	JEQ  handoff
	ADDQ $const_hkCollMap, R9
	CMPL BX, $const_hkTagMapTable
	JEQ  block
	ADDQ $const_hkCollSize, R9
	CMPL BX, $const_hkTagSetTable
	JNE  handoff
block:
	MOVL 40(DI)(R8*1), AX
	MOVL const_hkObjInt(SI)(AX*1), R10
	TESTL R10, R10
	JEQ  handoff
	CMPB (SI)(R10*1), $const_hkTagElements
	JEQ  array
	MOVL const_hkCollProto(SI)(R9*1), R10
	TESTL R10, R10
	JEQ  handoff
	CMPL const_hkObjProto(SI)(AX*1), R10
	JNE  handoff
	CMPL const_hkObjCount(SI)(AX*1), $0
	JNE  handoff
	MOVL const_hkCollIterP(SI)(R9*1), R10
	TESTL $const_hkForOfPatched, const_hkObjFlags(SI)(R10*1)
	JNE  handoff
	MOVL const_hkObjInt(SI)(AX*1), AX
	TESTL AX, AX
	JEQ  handoff
	CMPB (SI)(AX*1), BL
	JNE  handoff
	CMPL const_hkHTStride(SI)(AX*1), R12
	JNE  handoff
	MOVL const_hkHTSize(SI)(AX*1), R10
	CMPL const_hkHTUsed(SI)(AX*1), R10
	JNE  handoff
	MOVL 4(SI)(AX*1), R13
	MOVQ AX, X0
	MOVQ R9, X1
	PXOR X3, X3
	JMP  proto
array:
	// R10: the array's elements, R9 the copy block; the tag and stride wait in hkScratch3, the frame's
	// displacement in hkScratch2.
	MOVQ R9, X1
	MOVQ R8, const_hkScratch2(SI)
	MOVQ R12, CX
	SHLQ $32, CX
	ORQ  BX, CX
	MOVQ CX, const_hkScratch3(SI)
	MOVL const_hkRealmProtos(SI), R13
	MOVL const_hkCollArrProto(SI)(R13*1), R8
	TESTL R8, R8
	JEQ  handoff
	CMPL const_hkObjProto(SI)(AX*1), R8
	JNE  handoff
	CMPL const_hkObjCount(SI)(AX*1), $0
	JNE  handoff
	MOVL const_hkCollArrIterP(SI)(R13*1), R9
	TESTL $const_hkForOfLatches, const_hkObjFlags(SI)(R9*1)
	JNE  handoff
	MOVL const_hkCollArrIteratorP(SI)(R13*1), R12
	MOVL const_hkCollArrObjectP(SI)(R13*1), R13
achain:
	MOVL const_hkObjProto(SI)(R9*1), R9
	TESTL R9, R9
	JEQ  asource
	CMPL R9, R12
	JEQ  achain
	CMPL R9, R13
	JEQ  achain
	JMP  handoff
asource:
	// CX: the length; R9 the format; R8 the array prototype of a Map's entries.
	MOVL const_hkElemLength(SI)(R10*1), CX
	CMPL CX, const_hkElemCap(SI)(R10*1)
	JHI  handoff
	CMPL CX, $const_hkCollNewMax
	JHI  handoff
	MOVBLZX const_hkElemFmt(SI)(R10*1), R9
	CMPQ R9, $const_hkElemFmtHoley
	JLS  afmt
	CMPQ R9, $const_hkElemFmtDouble
	JNE  handoff
afmt:
	XORL AX, AX
aloop:
	CMPQ AX, CX
	JEQ  avalid
	CMPQ R9, $const_hkElemFmtDouble
	JEQ  adouble
	MOVQ AX, R13
	SHLQ $4, R13
	ADDQ R10, R13
	MOVQ const_hkElemSlots(SI)(R13*1), R12
	MOVQ const_hkElemSlots+8(SI)(R13*1), BX
	CMPL const_hkScratch3(SI), $const_hkTagMapTable
	JNE  akey
	// A Map's entry: an array of the prototype whose elements 0 and 1 are present.
	CMPQ R12, $const_hkKindObject
	JNE  handoff
	CMPL const_hkObjProto(SI)(BX*1), R8
	JNE  handoff
	MOVL const_hkObjInt(SI)(BX*1), R13
	TESTL R13, R13
	JEQ  handoff
	CMPB (SI)(R13*1), $const_hkTagElements
	JNE  handoff
	CMPL const_hkElemLength(SI)(R13*1), $2
	JCS  handoff
	CMPL const_hkElemCap(SI)(R13*1), $2
	JCS  handoff
	MOVBLZX const_hkElemFmt(SI)(R13*1), R12
	CMPQ R12, $const_hkElemFmtDouble
	JEQ  anext
	CMPQ R12, $const_hkElemFmtHoley
	JHI  handoff
	MOVQ const_hkElemSlots+16(SI)(R13*1), R12
	CMPQ R12, $const_hkKindMissing
	JEQ  handoff
	CMPQ R12, $const_hkKindElemDesc
	JEQ  handoff
	MOVQ const_hkElemSlots(SI)(R13*1), R12
	MOVQ const_hkElemSlots+8(SI)(R13*1), BX
akey:
	// The key, R12 its kind and BX its payload: present, and one the kernel hashes.
	CMPQ R12, $const_hkKindMissing
	JEQ  handoff
	CMPQ R12, $const_hkKindElemDesc
	JEQ  handoff
	CMPQ R12, $const_hkKindBigInt
	JEQ  handoff
	CMPQ R12, $const_hkKindSmi
	JEQ  handoff
	CMPQ R12, $const_hkKindString
	JNE  anext
	CMPB (SI)(BX*1), $const_hkTagConsString
	JNE  anext
	CMPL const_hkConsRight(SI)(BX*1), $0
	JNE  handoff
	JMP  anext
adouble:
	// Unboxed numbers are keys of a Set and never an entry.
	CMPL const_hkScratch3(SI), $const_hkTagMapTable
	JEQ  handoff
anext:
	INCQ AX
	JMP  aloop
avalid:
	// R13: the capacity, a power of two holding the length, and then the table's size; R12 the stride.
	MOVQ const_hkScratch3(SI), BX
	MOVQ BX, R12
	SHRQ $32, R12
	MOVL BX, BX
	MOVQ const_hkScratch2(SI), R8
	MOVL $const_hkHTInitCap, R13
acap:
	CMPQ R13, CX
	JCC  acapok
	SHLQ $1, R13
	JMP  acap
acapok:
	MOVQ R13, X2
	LEAQ 8(R12), R9
	IMULQ R13, R9
	ADDQ $const_hkCollTableBase, R9
	MOVQ R9, R13
	MOVQ R10, X0
	MOVL $1, R9
	MOVQ R9, X3
	JMP  proto
empty:
	PXOR X0, X0
	PXOR X3, X3
	MOVL $const_hkHTInitCap, R9
	MOVQ R9, X2
proto:
	// R10: the constructor's own "prototype" (its direct block), an object.
	MOVL const_hkPrototypeKey(SI), R9
	TESTL R9, R9
	JEQ  handoff
	MOVL 24(DI)(R8*1), AX
	MOVL const_hkObjCount(SI)(AX*1), CX
	CMPQ CX, $const_hkFnDirect
	JLS  scan
	MOVL $const_hkFnDirect, CX
scan:
	LEAQ const_hkEntriesStart(AX), R10
look:
	TESTQ CX, CX
	JEQ  handoff
	CMPL (SI)(R10*1), R9
	JEQ  found
	ADDQ $const_hkPropEntry, R10
	DECQ CX
	JMP  look
found:
	TESTL $const_hkPropNotData, 4(SI)(R10*1)
	JNE  handoff
	CMPQ const_hkPropValue(SI)(R10*1), $const_hkKindObject
	JNE  handoff
	MOVL const_hkPropValue+8(SI)(R10*1), R10
	MOVQ X0, R9
	TESTQ R9, R9
	JEQ  alloc
	// A copy's adder: the new object's prototype is the block's, whose "set" ("add") entry still holds
	// the intrinsic.
	MOVQ X1, AX
	CMPL const_hkCollProto(SI)(AX*1), R10
	JNE  handoff
	MOVL const_hkCollProbe(SI)(AX*1), R9
	MOVL const_hkCollKey(SI)(AX*1), CX
	CMPL const_hkProbeName(SI)(R9*1), CX
	JNE  handoff
	TESTL $const_hkPropNotData, const_hkProbeFlags(SI)(R9*1)
	JNE  handoff
	CMPQ const_hkProbeValue(SI)(R9*1), $const_hkKindFunction
	JNE  handoff
	MOVL const_hkCollFn(SI)(AX*1), CX
	CMPL const_hkProbeValue+8(SI)(R9*1), CX
	JNE  handoff
alloc:
	// AX: the object, R9 the table.
rebump:
	MOVQ const_hkHeapNext(SI), AX
	LEAQ const_hkExoObjTotal(AX), R9
	LEAQ (R9)(R13*1), CX
	CMPQ CX, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ CX, const_hkHeapNext(SI)
	MOVQ $const_hkExoObjHeader, CX
	MOVQ CX, (SI)(AX*1)
	MOVQ $0, 8(SI)(AX*1)
	MOVQ $0, 16(SI)(AX*1)
	MOVQ $0, 24(SI)(AX*1)
	LEAQ const_hkEntriesStart(AX), CX
	MOVL $const_hkExoDirect, R8
zero:
	MOVQ $0, (SI)(CX*1)
	ADDQ $const_hkPropEntry, CX
	DECQ R8
	JNE  zero
	MOVL R10, const_hkObjProto(SI)(AX*1)
	MOVL R9, const_hkObjInt(SI)(AX*1)
	MOVQ R13, CX
	SHLQ $32, CX
	ORQ  BX, CX
	MOVQ CX, (SI)(R9*1)
	LEAQ 8(R9), CX
	MOVQ R13, R8
	SHRQ $3, R8
	DECQ R8
	MOVQ X3, R10
	TESTQ R10, R10
	JNE  tzero
	MOVQ X0, R10
	TESTQ R10, R10
	JEQ  tzero
	// A copy: the source's body, its buckets, entries and chains, word for word.
	ADDQ $8, R10
tcopy:
	MOVQ (SI)(R10*1), BX
	MOVQ BX, (SI)(CX*1)
	ADDQ $8, R10
	ADDQ $8, CX
	DECQ R8
	JNE  tcopy
	JMP  done
	// The table: its header and body zeroed, then its capacity (X2), bucket count and stride, the
	// buckets empty.
tzero:
	MOVQ $0, (SI)(CX*1)
	ADDQ $8, CX
	DECQ R8
	JNE  tzero
	MOVQ X2, R10
	MOVL R10, const_hkHTDataCap(SI)(R9*1)
	MOVL R10, const_hkHTBucketCnt(SI)(R9*1)
	MOVL R12, const_hkHTStride(SI)(R9*1)
	LEAQ const_hkHTBuckets(R9), CX
	MOVQ R10, R8
buckets:
	MOVL $-1, (SI)(CX*1)
	ADDQ $4, CX
	DECQ R8
	JNE  buckets
done:
	MOVQ X3, R10
	TESTQ R10, R10
	JNE  fill
	OUTSLOT(CX)
	MOVQ $const_hkKindObject, (CX)
	MOVQ AX, 8(CX)
	JMP  R11
fill:
	// The array's entries in order, as handTable's set makes them: AX the table, BX its stride;
	// hkScratch0 keeps the object, hkScratch2 the index and hkScratch3 the elements. A Map's value is
	// held in X1 (kind) and X2 (payload), the key in R12 and R13.
	MOVQ AX, const_hkScratch0(SI)
	MOVQ X0, R10
	MOVQ R10, const_hkScratch3(SI)
	MOVQ $0, const_hkScratch2(SI)
	MOVQ R12, BX
	MOVQ R9, AX
floop:
	MOVQ const_hkScratch3(SI), R10
	MOVQ const_hkScratch2(SI), R9
	CMPL R9, const_hkElemLength(SI)(R10*1)
	JEQ  fdone
	MOVBLZX const_hkElemFmt(SI)(R10*1), R8
	CMPQ R8, $const_hkElemFmtDouble
	JEQ  fdouble
	SHLQ $4, R9
	ADDQ R10, R9
	MOVQ const_hkElemSlots(SI)(R9*1), R12
	MOVQ const_hkElemSlots+8(SI)(R9*1), R13
	JMP  fgot
fdouble:
	SHLQ $3, R9
	ADDQ R10, R9
	XORL R12, R12
	MOVQ const_hkElemSlots8(SI)(R9*1), R13
fgot:
	CMPQ BX, $const_hkHTMapStride
	JNE  fkey
	MOVL const_hkObjInt(SI)(R13*1), R10
	MOVBLZX const_hkElemFmt(SI)(R10*1), R8
	CMPQ R8, $const_hkElemFmtDouble
	JEQ  fpair
	MOVQ const_hkElemSlots+16(SI)(R10*1), R8
	MOVQ R8, X1
	MOVQ const_hkElemSlots+24(SI)(R10*1), R8
	MOVQ R8, X2
	MOVQ const_hkElemSlots(SI)(R10*1), R12
	MOVQ const_hkElemSlots+8(SI)(R10*1), R13
	JMP  fkey
fpair:
	PXOR X1, X1
	MOVQ const_hkElemSlots8+8(SI)(R10*1), R8
	MOVQ R8, X2
	XORL R12, R12
	MOVQ const_hkElemSlots8(SI)(R10*1), R13
fkey:
	TESTQ R12, R12
	JEQ  fnumber
	CMPQ R12, $const_hkKindString
	JEQ  fstring
	MOVQ R12, R9
	MOVQ R9, R10
	SHRQ $33, R10
	XORQ R10, R9
	MOVQ $const_hkMix64, R10
	IMULQ R10, R9
	MOVQ R9, R10
	SHRQ $33, R10
	XORQ R10, R9
	MOVQ R13, CX
	MOVQ CX, R10
	SHRQ $33, R10
	XORQ R10, CX
	MOVQ $const_hkMix64, R10
	IMULQ R10, CX
	MOVQ CX, R10
	SHRQ $33, R10
	XORQ R10, CX
	XORQ CX, R9
	JMP  fbucket
fnumber:
	MOVQ R13, X0
	UCOMISD X0, X0
	JPS  fnan
	XORPS X4, X4
	UCOMISD X4, X0
	JNE  fbits
	XORL R13, R13
	XORL R9, R9
	JMP  fbucket
fnan:
	MOVL $0x7ff80000, R9
	JMP  fbucket
fbits:
	MOVQ R13, R9
	MOVQ R9, R10
	SHRQ $33, R10
	XORQ R10, R9
	MOVQ $const_hkMix64, R10
	IMULQ R10, R9
	MOVQ R9, R10
	SHRQ $33, R10
	XORQ R10, R9
	JMP  fbucket
fstring:
	CMPB (SI)(R13*1), $const_hkTagConsString
	JNE  fsflat
	MOVL const_hkConsLeft(SI)(R13*1), R13
fsflat:
	MOVL const_hkBody(SI)(R13*1), CX
	LEAQ const_hkStrBytes(SI)(R13*1), R10
	MOVL $const_hkFNVBasis, R9
ffnv:
	TESTQ CX, CX
	JEQ  fbucket
	MOVBLZX (R10), R8
	XORL R8, R9
	IMUL3L $const_hkFNVPrime, R9, R9
	INCQ R10
	DECQ CX
	JMP  ffnv
fbucket:
	// R9 the data region, R10 the chains, CX the entry's index, R8 its offset.
	MOVL const_hkHTBucketCnt(SI)(AX*1), CX
	LEAL -1(CX), R10
	ANDL R10, R9
	LEAQ const_hkHTBuckets(AX)(R9*4), R10
	MOVQ R10, const_hkScratch1(SI)
	LEAL (const_hkHTHeaderSize+7)(CX*4), R9
	ANDL $-8, R9
	ADDQ AX, R9
	ADDQ $const_hkBody, R9
	MOVL const_hkHTDataCap(SI)(AX*1), R10
	IMULQ BX, R10
	ADDQ R9, R10
	MOVQ const_hkScratch1(SI), CX
	MOVL (SI)(CX*1), CX
fchain:
	CMPL CX, $-1
	JEQ  fabsent
	MOVQ CX, R8
	IMULQ BX, R8
	ADDQ R9, R8
	CMPQ (SI)(R8*1), R12
	JNE  fnextlink
	CMPQ 8(SI)(R8*1), R13
	JEQ  fhit
	TESTQ R12, R12
	JEQ  fnumeq
	CMPQ R12, $const_hkKindString
	JEQ  fstreq
	JMP  fnextlink
fnumeq:
	// Two Numbers with other bits are SameValueZero only as two NaNs.
	MOVQ 8(SI)(R8*1), X4
	UCOMISD X4, X4
	JPC  fnextlink
	UCOMISD X0, X0
	JPS  fhit
	JMP  fnextlink
fstreq:
	// The stored string, flat as every one this loop stores is, against the key's; X4-X7 keep the
	// index, the chains, the stride and the data region meanwhile.
	MOVQ CX, X4
	MOVQ R10, X5
	MOVQ BX, X6
	MOVQ R9, X7
	MOVL 8(SI)(R8*1), R10
	MOVWLZX const_hkStrAux(SI)(R10*1), CX
	ANDW const_hkStrAux(SI)(R13*1), CX
	TESTL $const_hkStrInterned, CX
	JNE  fstne
	MOVL const_hkBody(SI)(R10*1), CX
	CMPL CX, const_hkBody(SI)(R13*1)
	JNE  fstne
	LEAQ const_hkStrBytes(SI)(R10*1), R10
	LEAQ const_hkStrBytes(SI)(R13*1), BX
fstcmp8:
	CMPQ CX, $8
	JB   fstcmp1
	MOVQ (R10), R9
	CMPQ R9, (BX)
	JNE  fstne
	ADDQ $8, R10
	ADDQ $8, BX
	SUBQ $8, CX
	JMP  fstcmp8
fstcmp1:
	TESTQ CX, CX
	JEQ  fsteq
	MOVBLZX (R10), R9
	CMPB R9, (BX)
	JNE  fstne
	INCQ R10
	INCQ BX
	DECQ CX
	JMP  fstcmp1
fsteq:
	MOVQ X4, CX
	MOVQ X5, R10
	MOVQ X6, BX
	MOVQ X7, R9
	JMP  fhit
fstne:
	MOVQ X4, CX
	MOVQ X5, R10
	MOVQ X6, BX
	MOVQ X7, R9
fnextlink:
	LEAQ (R10)(CX*4), CX
	MOVL (SI)(CX*1), CX
	JMP  fchain
fhit:
	// A Map's value is overwritten, a Set has nothing to write.
	CMPQ BX, $const_hkHTMapStride
	JNE  fnext
	MOVQ X1, R9
	MOVQ R9, 16(SI)(R8*1)
	MOVQ X2, R9
	MOVQ R9, 24(SI)(R8*1)
	JMP  fnext
fabsent:
	MOVL const_hkHTUsed(SI)(AX*1), CX
	MOVQ CX, R8
	IMULQ BX, R8
	ADDQ R9, R8
	MOVQ R12, (SI)(R8*1)
	MOVQ R13, 8(SI)(R8*1)
	CMPQ BX, $const_hkHTMapStride
	JNE  flink
	MOVQ X1, R12
	MOVQ R12, 16(SI)(R8*1)
	MOVQ X2, R12
	MOVQ R12, 24(SI)(R8*1)
flink:
	MOVQ const_hkScratch1(SI), R9
	MOVL (SI)(R9*1), R12
	LEAQ (R10)(CX*4), R13
	MOVL R12, (SI)(R13*1)
	MOVL CX, (SI)(R9*1)
	INCL CX
	MOVL CX, const_hkHTUsed(SI)(AX*1)
	INCL const_hkHTSize(SI)(AX*1)
fnext:
	INCQ const_hkScratch2(SI)
	JMP  floop
fdone:
	OUTSLOT(CX)
	MOVQ $const_hkKindObject, (CX)
	MOVQ const_hkScratch0(SI), AX
	MOVQ AX, 8(CX)
	JMP  R11
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handNewRegExp: R[a] = the RegExp object a literal evaluates to, as reLitObject makes it: an object of
// the realm's %RegExp.prototype% over the literal's shared cell, found in the VM's literal table by the
// pattern and flags constants b and c, with its own lastIndex 0. A literal the table lacks, a realm
// with no table or no %RegExp.prototype% and a full buffer hand off.
TEXT ·handNewRegExp(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVL const_hkRealmProtos(SI), R12
	TESTL R12, R12
	JEQ  handoff
	MOVL const_hkReLit(SI)(R12*1), R13
	TESTL R13, R13
	JEQ  handoff
	MOVL 8(DX)(R8*1), AX
	MOVL 8(DX)(R9*1), BX
	// R8: value.ReLitHash(AX, BX), then the slot index.
	IMUL3L $const_hkReLitHashK, AX, R8
	XORL BX, R8
	MOVL R8, R9
	SHRL $15, R9
	XORL R9, R8
	MOVL const_hkReLitMask(SI)(R13*1), CX
probe:
	ANDL CX, R8
	LEAQ (R8)(R8*2), R9
	LEAQ const_hkReLitSlots(R13)(R9*4), R9
	CMPL (SI)(R9*1), AX
	JNE  other
	CMPL 4(SI)(R9*1), BX
	JEQ  hit
	JMP  next
other:
	CMPL (SI)(R9*1), $0
	JEQ  handoff
next:
	INCL R8
	JMP  probe
hit:
	MOVL const_hkReLitCell(SI)(R9*1), BX
	MOVL const_hkReProto(SI)(R12*1), R8
	TESTL R8, R8
	JEQ  handoff
	MOVL const_hkReLitLast(SI)(R13*1), R9
	TESTL R9, R9
	JEQ  handoff
rebump:
	MOVQ const_hkHeapNext(SI), AX
	LEAQ const_hkExoObjTotal(AX), CX
	CMPQ CX, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ CX, const_hkHeapNext(SI)
	MOVQ $const_hkExoObjHeader, CX
	MOVQ CX, (SI)(AX*1)
	MOVQ $1, const_hkObjCount(SI)(AX*1) // one property, no object flags
	MOVQ $0, 16(SI)(AX*1)
	MOVQ $0, 24(SI)(AX*1)
	MOVL R8, const_hkObjProto(SI)(AX*1)
	MOVL BX, const_hkObjInt(SI)(AX*1)
	MOVL R9, const_hkEntriesStart(SI)(AX*1)
	MOVL $const_hkPropWritable, const_hkEntriesStart+4(SI)(AX*1)
	MOVQ $const_hkKindNumber, const_hkEntriesStart+const_hkPropValue(SI)(AX*1)
	MOVQ $0, const_hkEntriesStart+const_hkPropValue+8(SI)(AX*1)
	MOVQ $const_hkKindObject, (DI)(R10*1)
	MOVQ AX, 8(DI)(R10*1)
	JMP  R11
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handFuncIs: R[a] = Bool(R[b] is an ordinary JavaScript function whose code is flat function
// c|selector<<16), the guard of a spliced call (vm.funcRuns).
TEXT ·handFuncIs(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	XORL AX, AX
	CMPQ (DI)(R8*1), $const_hkKindFunction
	JNE  answer
	MOVL 8(DI)(R8*1), BX
	MOVL const_hkObjInt(SI)(BX*1), BX
	TESTL BX, BX
	JEQ  answer
	CMPB (SI)(BX*1), $const_hkTagFuncCell
	JNE  answer
	CMPL const_hkFuncKind(SI)(BX*1), $const_hkFuncKindJS
	JNE  answer
	MOVQ CX, R9
	SHRQ $32, R9
	MOVQ R9, R12
	ANDL $0xFFFF, R9
	SHRQ $16, R12
	ANDL $0xFF, R12
	SHLL $16, R12
	ORL  R12, R9
	CMPL const_hkFuncTarget(SI)(BX*1), R9
	SETEQ AL
answer:
	MOVQ $const_hkKindBool, (DI)(R10*1)
	MOVQ AX, 8(DI)(R10*1)
	JMP  R11

// handArrayPlainLen: R[a] = the length of the array in slot b, -1 for anything else (arrayPlainLen):
// a holey-format array's slots below the length are scanned, a hole or an element descriptor answering -1.
TEXT ·handArrayPlainLen(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVQ (DI)(R8*1), AX
	SUBQ $const_hkKindObject, AX
	CMPQ AX, $1
	JHI  none
	MOVL 8(DI)(R8*1), AX
	MOVL const_hkObjInt(SI)(AX*1), AX
	TESTL AX, AX
	JEQ  none
	CMPB (SI)(AX*1), $const_hkTagElements
	JNE  none
	MOVL const_hkElemLength(SI)(AX*1), CX
	CMPL CX, const_hkElemCap(SI)(AX*1)
	JHI  none
	TESTB $const_hkElemHoley, const_hkElemFmt(SI)(AX*1)
	JEQ  plain
	LEAQ const_hkElemSlots(SI)(AX*1), R9
	MOVL CX, R12
scan:
	TESTL R12, R12
	JEQ  plain
	MOVQ (R9), R13
	CMPQ R13, $const_hkKindMissing
	JEQ  none
	CMPQ R13, $const_hkKindElemDesc
	JEQ  none
	ADDQ $16, R9
	DECL R12
	JMP  scan
plain:
	CVTSQ2SD CX, X0
	MOVQ $0, (DI)(R10*1)
	MOVSD X0, 8(DI)(R10*1)
	JMP  R11
none:
	MOVQ $0, (DI)(R10*1)
	MOVQ $const_hkNumMinusOne, AX
	MOVQ AX, 8(DI)(R10*1)
	JMP  R11

// handForOfGuard: R[a] = Bool(a for-of over R[b] may take the indexed fast path), R8 the module's
// for-of table cell (vm.forOfArrayFastEligible): a genuine array of the table's Array.prototype, the
// iterator protocol's latches clear on %ArrayIteratorPrototype% and its chain the intrinsic one. An
// array of another realm's %Array.prototype% (a watched array) is on the same terms: every realm's
// mirror bits are set together, and a reparented prototype of any realm's protocol latches them. An
// unarmed table, another watched prototype and an array with own properties, where the bytecode tier
// looks for an own @@iterator, hand off.
TEXT ·handForOfGuard(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ R8, BX
	SLOTA
	MOVQ CX, R9
	SHRQ $16, R9
	ANDQ $0xFFFF, R9
	SHLQ $4, R9
	MOVL const_hkForOfArmed(SI)(BX*1), AX
	TESTL AX, AX
	JEQ  handoff
	XORL R12, R12
	CMPQ (DI)(R9*1), $const_hkKindObject
	JNE  answer
	MOVL 8(DI)(R9*1), AX
	MOVL const_hkObjInt(SI)(AX*1), R8
	TESTL R8, R8
	JEQ  answer
	MOVBLZX (SI)(R8*1), R8
	CMPL R8, $const_hkTagElements
	JEQ  array
	CMPL R8, $const_hkTagArrayDict
	JNE  answer
array:
	MOVL const_hkForOfArrayProto(SI)(BX*1), R8
	CMPL const_hkObjProto(SI)(AX*1), R8
	JNE  foreign
same:
	CMPL const_hkObjCount(SI)(AX*1), $0
	JNE  handoff
	MOVL const_hkForOfIterProto(SI)(BX*1), R8
	TESTL $const_hkForOfLatches, const_hkObjFlags(SI)(R8*1)
	JNE  answer
	MOVL const_hkForOfIteratorP(SI)(BX*1), R13
	MOVL const_hkForOfObjectP(SI)(BX*1), R9
chain:
	MOVL const_hkObjProto(SI)(R8*1), R8
	TESTL R8, R8
	JEQ  yes
	CMPL R8, R13
	JEQ  chain
	CMPL R8, R9
	JEQ  chain
	JMP  answer
yes:
	MOVL $1, R12
answer:
	MOVQ $const_hkKindBool, (DI)(R10*1)
	MOVQ R12, 8(DI)(R10*1)
	JMP  R11
foreign:
	// Another prototype: another realm's %Array.prototype% (watched, an array) is pristine on the same
	// latches; a subclass's prototype is no.
	MOVL const_hkObjProto(SI)(AX*1), R8
	TESTL $const_hkObjWatched, const_hkObjFlags(SI)(R8*1)
	JEQ  answer
	MOVL const_hkObjInt(SI)(R8*1), R8
	TESTL R8, R8
	JEQ  handoff
	CMPB (SI)(R8*1), $const_hkTagElements
	JEQ  same
handoff:
	HANDOFF

// handArrayMethodGuard: R[a] = Bool(reading the method whose words start at byte c of the for-of
// table cell, R8, off R[b] gives the intrinsic: vm.arrayMethodPristine): a genuine array of the
// table's Array.prototype and the prototype's recorded entry still the method's data property holding
// the intrinsic. An unarmed method, an array with own properties, and an entry that no longer matches
// (moved, or changed: the bytecode tier reads it live) hand off.
TEXT ·handArrayMethodGuard(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ R8, BX
	SLOTA
	MOVQ CX, R9
	SHRQ $16, R9
	ANDQ $0xFFFF, R9
	SHLQ $4, R9
	MOVQ CX, R12
	SHRQ $32, R12
	ANDQ $0xFFFF, R12
	ADDQ BX, R12
	MOVL const_hkMethodProbe(SI)(R12*1), R13
	TESTL R13, R13
	JEQ  handoff
	MOVL const_hkForOfArrayProto(SI)(BX*1), R8
	TESTL R8, R8
	JEQ  handoff
	CMPQ (DI)(R9*1), $const_hkKindObject
	JNE  no
	MOVL 8(DI)(R9*1), AX
	MOVL const_hkObjInt(SI)(AX*1), R9
	TESTL R9, R9
	JEQ  no
	MOVBLZX (SI)(R9*1), R9
	CMPL R9, $const_hkTagElements
	JEQ  array
	CMPL R9, $const_hkTagArrayDict
	JNE  no
array:
	CMPL const_hkObjProto(SI)(AX*1), R8
	JNE  no
	CMPL const_hkObjCount(SI)(AX*1), $0
	JNE  handoff
	MOVL const_hkMethodKey(SI)(R12*1), R9
	CMPL const_hkProbeName(SI)(R13*1), R9
	JNE  handoff
	TESTL $const_hkPropNotData, const_hkProbeFlags(SI)(R13*1)
	JNE  handoff
	MOVQ const_hkProbeValue(SI)(R13*1), R9
	SUBQ $const_hkKindObject, R9
	CMPQ R9, $1
	JHI  handoff
	MOVL const_hkMethodFn(SI)(R12*1), R9
	CMPL const_hkProbeValue+8(SI)(R13*1), R9
	JNE  handoff
	BTQ  $48, CX
	JCC  yes
	// Selector 1: map's species (hand_arm64.s's handArrayMethodGuard), X2 the fold table's slice row.
	MOVQ X2, BX
	CMPL const_hkSliceArrayProto(SI)(BX*1), R8
	JNE  handoff
	MOVL const_hkSliceCtorEntry(SI)(BX*1), R9
	TESTL R9, R9
	JEQ  handoff
	MOVL const_hkSliceCtorKey(SI)(BX*1), AX
	CMPL const_hkProbeName(SI)(R9*1), AX
	JNE  handoff
	TESTL $const_hkSpeciesBad, const_hkProbeFlags(SI)(R9*1)
	JNE  handoff
	CMPQ const_hkProbeValue(SI)(R9*1), $const_hkKindFunction
	JNE  handoff
	MOVL const_hkSliceArrayCtor(SI)(BX*1), AX
	CMPL const_hkProbeValue+8(SI)(R9*1), AX
	JNE  handoff
	MOVL const_hkSliceSpecEntry(SI)(BX*1), R9
	TESTL R9, R9
	JEQ  handoff
	MOVL const_hkSliceSpecKey(SI)(BX*1), AX
	CMPL const_hkProbeName(SI)(R9*1), AX
	JNE  handoff
	MOVL const_hkProbeFlags(SI)(R9*1), AX
	ANDL $const_hkSpeciesBad, AX
	CMPL AX, $const_hkPropAccessor
	JNE  handoff
	MOVL const_hkProbeValue+8(SI)(R9*1), R9
	CMPQ const_hkAccGetter(SI)(R9*1), $const_hkKindFunction
	JNE  handoff
	MOVL const_hkSliceSpecGetter(SI)(BX*1), AX
	CMPL const_hkAccGetter+8(SI)(R9*1), AX
	JNE  handoff
yes:
	MOVL $1, R9
	JMP  answer
no:
	XORL R9, R9
answer:
	MOVQ $const_hkKindBool, (DI)(R10*1)
	MOVQ R9, 8(DI)(R10*1)
	JMP  R11
handoff:
	HANDOFF

// handGetterCall: R[a] = the getter of the accessor entry AX a property read of R[b] found (X1 the
// operands), called with this R[b] and no arguments as handCall calls: a JavaScript function with code,
// direct-callable, of the running realm, that takes no argument count or rest array. Its call record
// resumes at the read's landing (GetterLanding from R11), which takes the result from the out slot.
// Anything else hands off, as handCall's checks do. With the operands' hkOpsGlobal bit
// (handGetGlobal), AX is the accessor cell of a global and this the global object; such a getter of
// another realm hands off.
TEXT ·handGetterCall(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ X1, CX
	BTQ  $const_hkOpsGlobal, CX
	JCS  acc
	MOVL const_hkPropValue+8(SI)(AX*1), AX
acc:
	CMPQ const_hkBody(SI)(AX*1), $const_hkKindFunction
	JNE  handoff
	MOVL const_hkBody+8(SI)(AX*1), BX
	MOVL const_hkObjFlags(SI)(BX*1), AX
	SHRL $const_hkFuncIDShift, AX
	JEQ  fcell
	DECL AX
fnid:
	CMPL AX, const_hkFnTab+4(SI)
	JCC  handoff
	MOVQ AX, const_hkScratch0(SI)
	SHLQ $const_hkFnTabShift, AX
	MOVL const_hkFnTab(SI), R9
	ADDQ AX, R9
	ADDQ SI, R9
	CMPQ (R9), $0
	JEQ  handoff
	TESTL $const_hkGetterNoCall, const_hkFnTabFlags(R9)
	JNE  handoff
	MOVBLZX const_hkFnTabFlags+1(R9), AX
	CMPB AL, const_hkRealm(SI)
	JNE  xrealm
	// A getter whose code only returns an upvalue (FnTabUpvalShift) answers its box's value with no
	// frame; its upvalue still in its dead zone is called, to throw.
	MOVL const_hkFnTabFlags(R9), AX
	SHRL $const_hkFnUpvalShift, AX
	JNE  upval
call:
	// The callee's record word1: the read's landing in the caller's code, and dst.
	MOVL const_hkCurrent+4(SI), R10
	SHLQ $const_hkFnTabShift, R10
	ADDL const_hkFnTab(SI), R10
	LEAQ const_hkGetterLanding(R11), AX
	SUBQ (SI)(R10*1), AX
	MOVQ CX, R10
	ANDQ $0xFFFF, R10
	SHLQ $32, R10
	ORQ  R10, AX
	MOVQ AX, const_hkScratch3(SI)
this:
	// this: the receiver.
	BTQ  $const_hkOpsGlobal, CX
	JCS  thisglob
	MOVQ CX, R8
	SHRQ $16, R8
	ANDQ $0xFFFF, R8
	SHLQ $4, R8
	TESTL $const_hkFnStrict, const_hkFnTabFlags(R9)
	JNE  thisraw
	MOVQ (DI)(R8*1), AX
	CMPQ AX, $const_hkKindObject
	JEQ  thisraw
	CMPQ AX, $const_hkKindFunction
	JEQ  thisraw
	CMPQ AX, $const_hkKindUndef
	JEQ  thisglob
	CMPQ AX, $const_hkKindNull
	JNE  xhandoff
thisglob:
	MOVQ $const_hkKindObject, AX
	MOVQ AX, const_hkScratch1(SI)
	MOVQ const_hkGlobalVal(SI), AX
	MOVQ AX, const_hkScratch2(SI)
	JMP  frame
thisraw:
	MOVQ (DI)(R8*1), AX
	MOVQ AX, const_hkScratch1(SI)
	MOVQ 8(DI)(R8*1), AX
	MOVQ AX, const_hkScratch2(SI)
frame:
	MOVQ const_hkStackSP(SI), AX
	MOVL const_hkFnTabFrame(R9), R10
	ADDQ AX, R10
	CMPQ R10, const_hkStackLimit(SI)
	JHI  xhandoff
	// No way back from here: the frame, as mem.PushFrame writes it.
	MOVQ R10, const_hkStackSP(SI)
	MOVL AX, (SI)(AX*1)
	MOVL const_hkFnTabFrame(R9), R10
	SUBL $const_hkFrameHeader, R10
	SHRL $4, R10
	MOVL R10, 4(SI)(AX*1)
	// Every parameter undefined.
	LEAQ const_hkFrameHeader(SI)(AX*1), R10
	MOVL const_hkFnTabParams(R9), CX
	TESTQ CX, CX
	JEQ  zero
undef:
	MOVQ $const_hkKindUndef, (R10)
	MOVQ $0, 8(R10)
	ADDQ $16, R10
	DECQ CX
	JNE  undef
zero:
	TESTL $const_hkFnNoZero, const_hkFnTabFlags(R9)
	JNE  meta
	// R10 is past the parameters: CX the bytes from there to the zero count's end.
	MOVL const_hkFnTabZero(R9), CX
	LEAQ const_hkFrameHeader(SI)(AX*1), R11
	ADDQ R11, CX
	SUBQ R10, CX
	JLE  meta
	XORPS X0, X0
	// Four slots a step, then the last three again, which covers the one to three left; fewer
	// than four in all, one at a time.
	SUBQ $64, CX
	JLT  zslots
zloop:
	MOVOU X0, (R10)
	MOVOU X0, 16(R10)
	MOVOU X0, 32(R10)
	MOVOU X0, 48(R10)
	ADDQ $64, R10
	SUBQ $64, CX
	JGE  zloop
	MOVOU X0, 16(R10)(CX*1)
	MOVOU X0, 32(R10)(CX*1)
	MOVOU X0, 48(R10)(CX*1)
	JMP  meta
zslots:
	ADDQ $64, CX
zslot:
	MOVOU X0, (R10)
	ADDQ $16, R10
	SUBQ $16, CX
	JNE  zslot
meta:
	// The record (caller frame and function, the landing and dst), this, the getter.
	MOVL const_hkFnTabMeta(R9), CX
	LEAQ const_hkFrameHeader(AX)(CX*1), CX
	MOVQ const_hkScratch3(SI), R10
	MOVQ R10, 8(SI)(CX*1)
	MOVQ const_hkCurrent(SI), R10
	MOVQ R10, (SI)(CX*1)
	MOVOU const_hkScratch1(SI), X0
	MOVOU X0, 16(SI)(CX*1)
	MOVQ $const_hkKindFunction, 32(SI)(CX*1)
	MOVQ BX, 40(SI)(CX*1)
	MOVQ const_hkScratch0(SI), R10
	SHLQ $32, R10
	ORQ  AX, R10
	MOVQ R10, const_hkCurrent(SI)
	LEAQ const_hkFrameHeader(SI)(AX*1), DI
	MOVL const_hkFnTabConsts(R9), DX
	ADDQ SI, DX
	JMP  (R9)
xrealm:
	// A getter of another realm, entered in its realm as handCall's xrealm enters a callee.
	BTQ  $const_hkOpsGlobal, CX
	JCS  handoff
	CMPQ AX, $0xFF
	JEQ  handoff
	MOVBLZX const_hkRealm(SI), R10
	CMPQ R10, $0xFF
	JEQ  handoff
	MOVL const_hkRealmTab(SI), R12
	TESTL R12, R12
	JEQ  handoff
	LEAQ const_hkBody(SI)(R12*1), R12
	MOVQ AX, R13
	SHLQ $const_hkRealmTabShift, R13
	ADDQ R12, R13
	CMPQ const_hkRealmTabValid(R13), $0
	JEQ  handoff
	SHLQ $const_hkRealmTabShift, R10
	ADDQ R10, R12
	REALMSWAP(R12, R13, R10)
	MOVL const_hkCurrent+4(SI), R10
	SHLQ $const_hkFnTabShift, R10
	ADDL const_hkFnTab(SI), R10
	LEAQ const_hkGetterLanding(R11), R12
	SUBQ (SI)(R10*1), R12
	MOVQ CX, R10
	ANDQ $0xFFFF, R10
	SHLQ $32, R10
	ORQ  R10, R12
	MOVBLZX const_hkRealm(SI), R10
	SHLQ $48, R10
	ORQ  R10, R12
	BTSQ $63, R12
	MOVQ R12, const_hkScratch3(SI)
	MOVB AL, const_hkRealm(SI)
	JMP  this
xhandoff:
	BTQ  $63, const_hkScratch3(SI)
	JCC  handoff
	MOVQ const_hkScratch3(SI), R8
	SHRQ $48, R8
	ANDQ $0xFF, R8
	MOVBLZX const_hkRealm(SI), R9
	MOVL const_hkRealmTab(SI), R12
	LEAQ const_hkBody(SI)(R12*1), R12
	MOVQ R8, R13
	SHLQ $const_hkRealmTabShift, R13
	ADDQ R12, R13
	SHLQ $const_hkRealmTabShift, R9
	ADDQ R9, R12
	REALMSWAP(R12, R13, R10)
	MOVB R8, const_hkRealm(SI)
	JMP  handoff
fcell:
	MOVL const_hkObjInt(SI)(BX*1), AX
	CMPB (SI)(AX*1), $const_hkTagFuncCell
	JNE  handoff
	CMPL const_hkFuncKind(SI)(AX*1), $const_hkFuncKindJS
	JNE  host
	MOVL const_hkFuncTarget(SI)(AX*1), AX
	JMP  fnid
host:
	// A slot accessor's getter (HandSlotGet) answers its box's value with no call; an empty box hands
	// off, to load it. A collection's size getter answers its count, and any other getter with a
	// kernel runs it.
	CMPL const_hkFuncKind(SI)(AX*1), $const_hkFuncKindHost
	JNE  handoff
	MOVL const_hkFuncFlags(SI)(AX*1), R10
	SHRL $const_hkNativeShift, R10
	CMPL R10, $(const_hkHandMapSize+1)
	JEQ  mapsize
	CMPL R10, $(const_hkHandSetSize+1)
	JEQ  setsize
	CMPL R10, $(const_hkHandFieldGetter+1)
	JEQ  fieldget
	CMPL R10, $(const_hkHandFieldRead+1)
	JEQ  fieldread
	CMPL R10, $(const_hkHandSlotGet+1)
	JNE  kernel
	MOVL const_hkFuncUpvals(SI)(AX*1), AX
	MOVL const_hkBody(SI)(AX*1), AX
	CMPQ const_hkBody(SI)(AX*1), $const_hkKindMissing
	JEQ  handoff
	MOVOU const_hkBody(SI)(AX*1), X0
	SLOTA
	MOVOU X0, (DI)(R10*1)
	JMP  R11
kernel:
	// Any other getter with a generated kernel (docs/76), which leaves the scratch words alone, runs it
	// as a call of no arguments with this R[b], returning to handGetterKernelRet, the read's resume
	// kept in mem.HdrScratch2 and the operands of its call in place (GoCallGetter) in the others, for
	// a decline; one with a hand kernel of no arm here is made in place; a global's getter hands off.
	TESTL R10, R10
	JEQ  gocall
	CMPL R10, $const_hkNumHand
	JLS  gocall
	BTQ  $const_hkOpsGlobal, CX
	JCS  handoff
	MOVQ R11, const_hkScratch2(SI)
	MOVQ AX, const_hkScratch0(SI)
	MOVL CX, CX
	MOVQ CX, R9
	BTSQ $const_hkGoCallGetterBit, R9
	MOVQ R9, const_hkScratch1(SI)
	LEAQ ·handGetterKernelRet+const_hkHandoffLen(SB), R11
	MOVL CX, R8
	SHRL $16, R8
	SHLL $4, R8
	MOVL R10, AX
	MOVQ const_hkJitCore(SI), R9
	MOVQ -8(R9)(AX*8), R9
	JMP  R9
gocall:
	// A getter with no kernel is made in place (GoCallGetter); a global's hands off.
	BTQ  $const_hkOpsGlobal, CX
	JCS  handoff
	MOVQ AX, const_hkScratch0(SI)
	MOVL CX, CX
	BTSQ $const_hkGoCallGetterBit, CX
	MOVQ CX, const_hkScratch1(SI)
	JMP  ·handGoCall(SB)
fieldget:
	JMP  ·handFieldGet(SB)
fieldread:
	JMP  ·handFieldReadGet(SB)
mapsize:
	MOVL $const_hkTagMapTable, R12
	JMP  size
setsize:
	MOVL $const_hkTagSetTable, R12
size:
	// The receiver R[b] (a global's getter hands off): an object whose table cell has tag R12.
	BTQ  $const_hkOpsGlobal, CX
	JCS  handoff
	MOVQ CX, R8
	SHRQ $16, R8
	ANDQ $0xFFFF, R8
	SHLQ $4, R8
	CMPQ (DI)(R8*1), $const_hkKindObject
	JNE  handoff
	MOVL 8(DI)(R8*1), R8
	MOVL const_hkObjInt(SI)(R8*1), R8
	TESTL R8, R8
	JEQ  handoff
	MOVBLZX (SI)(R8*1), R9
	CMPL R9, R12
	JNE  handoff
	MOVL const_hkHTSize(SI)(R8*1), R8
	CVTSQ2SD R8, X0
	SLOTA
	MOVQ $const_hkKindNumber, (DI)(R10*1)
	MOVSD X0, 8(DI)(R10*1)
	JMP  R11
upval:
	MOVL const_hkObjInt(SI)(BX*1), R10
	TESTL R10, R10
	JEQ  call
	MOVL const_hkFuncUpvals(SI)(R10*1), R10
	TESTL R10, R10
	JEQ  call
	LEAQ -4(R10)(AX*4), R10
	MOVL const_hkBody(SI)(R10*1), AX
	CMPQ const_hkBody(SI)(AX*1), $const_hkKindMissing
	JEQ  call
	MOVOU const_hkBody(SI)(AX*1), X0
	SLOTA
	MOVOU X0, (DI)(R10*1)
	JMP  R11
handoff:
	HANDOFF

// handPromiseThen: Promise.prototype.then(onFulfilled, onRejected) on a promise of the running realm
// while its protector holds (mem.HdrPromiseProto, the receiver's prototype, the receiver with no own
// property), so that SpeciesConstructor is %Promise%: hostPromiseThen's %Promise% path, the derived
// promise's object and cell and the reaction bumped from the allocation buffer, the reaction joining
// the promise's list while it is pending and the job queue once it is settled, the promise handled
// from then on. A rejected promise not yet handled (the host's rejection tracking), a tail or promise
// an old cell outside the remembered set (mem.Barrier), a full buffer and anything else hand off.
TEXT ·handPromiseThen(SB), NOSPLIT|NOFRAME, $0-0
	CMPQ (DI)(R8*1), $const_hkKindObject
	JNE  handoff
	MOVL 8(DI)(R8*1), AX
	MOVL const_hkPromiseProto(SI), BX
	TESTL BX, BX
	JEQ  handoff
	CMPL const_hkObjProto(SI)(AX*1), BX
	JNE  handoff
	CMPL const_hkObjCount(SI)(AX*1), $0
	JNE  handoff
	// AX: the promise's cell.
	MOVL const_hkObjInt(SI)(AX*1), AX
	TESTL AX, AX
	JEQ  handoff
	CMPB (SI)(AX*1), $const_hkTagPromise
	JNE  handoff
	MOVL const_hkPromState(SI)(AX*1), BX
	TESTL BX, BX
	JNE  settled
	// Pending: R9 the promise's tail word, written with its head word.
	LEAQ const_hkPromTail(AX), R9
	TESTB $const_hkOld, const_hkGCFlags(SI)(AX*1)
	JEQ  tail
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(AX*1)
	JEQ  handoff
	JMP  tail
settled:
	// Settled: R9 the job queue's tail word.
	TESTL $const_hkPromHandled, (SI)(AX*1)
	JNE  queued
	CMPL BX, $const_hkPromRejected
	JEQ  handoff
queued:
	MOVL $const_hkJobTail, R9
tail:
	// BX: the tail, whose next word takes the reaction.
	MOVL (SI)(R9*1), BX
	TESTL BX, BX
	JEQ  alloc
	TESTB $const_hkOld, const_hkGCFlags(SI)(BX*1)
	JEQ  alloc
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(BX*1)
	JEQ  handoff
alloc:
	// R10: the derived promise's object, R12 its cell, R13 the reaction.
rebump:
	MOVQ const_hkHeapNext(SI), R10
	LEAQ const_hkExoObjTotal(R10), R12
	LEAQ const_hkPromTotal(R12), R13
	LEAQ const_hkReactTotal(R13), BX
	CMPQ BX, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ BX, const_hkHeapNext(SI)
	ORL  $const_hkPromHandled, (SI)(AX*1)
	// The object: an exotic cell of one direct entry, of %Promise.prototype% over the cell.
	MOVQ $const_hkExoObjHeader, BX
	MOVQ BX, (SI)(R10*1)
	MOVQ $0, 8(SI)(R10*1)
	MOVQ $0, 16(SI)(R10*1)
	MOVQ $0, 24(SI)(R10*1)
	MOVQ $0, const_hkEntriesStart(SI)(R10*1)
	MOVL const_hkPromiseProto(SI), BX
	MOVL BX, const_hkObjProto(SI)(R10*1)
	MOVL R12, const_hkObjInt(SI)(R10*1)
	// The cell: pending, its list empty, its object R10.
	MOVQ $const_hkPromHeader, BX
	MOVQ BX, (SI)(R12*1)
	MOVQ $0, 8(SI)(R12*1)
	MOVQ R10, BX
	SHLQ $32, BX
	MOVQ BX, 16(SI)(R12*1)
	MOVQ $0, 24(SI)(R12*1)
	MOVQ $0, 32(SI)(R12*1)
	// The reaction: of the promise's cell AX, settling R12, its handlers the arguments (undefined when
	// not passed), the continuation data current.
	MOVQ $const_hkReactHeader, BX
	MOVQ BX, (SI)(R13*1)
	MOVQ AX, BX
	SHLQ $32, BX
	MOVQ BX, 8(SI)(R13*1)
	MOVQ R12, BX
	SHLQ $32, BX
	MOVQ BX, 16(SI)(R13*1)
	MOVQ $0, 24(SI)(R13*1)
	MOVQ $const_hkKindUndef, const_hkReactFulfill(SI)(R13*1)
	MOVQ $0, const_hkReactFulfill+8(SI)(R13*1)
	MOVQ $const_hkKindUndef, const_hkReactReject(SI)(R13*1)
	MOVQ $0, const_hkReactReject+8(SI)(R13*1)
	SHRQ $32, CX
	TESTW CX, CX
	JEQ  ctx
	BTL  $31, CX
	JCS  catch
	MOVOU 32(DI)(R8*1), X0
	MOVOU X0, const_hkReactFulfill(SI)(R13*1)
	CMPW CX, $1
	JEQ  ctx
	MOVOU 48(DI)(R8*1), X0
	MOVOU X0, const_hkReactReject(SI)(R13*1)
	JMP  ctx
catch:
	// handPromiseCatch's: the argument the onRejected handler.
	MOVOU 32(DI)(R8*1), X0
	MOVOU X0, const_hkReactReject(SI)(R13*1)
ctx:
	MOVOU const_hkContinuation(SI), X0
	MOVOU X0, const_hkReactCtx(SI)(R13*1)
	MOVL (SI)(R9*1), BX
	MOVL R13, (SI)(R9*1)
	TESTL BX, BX
	JNE  link
	MOVL R13, -4(SI)(R9*1)
	JMP  answer
link:
	MOVL R13, const_hkReactNext(SI)(BX*1)
answer:
	OUTSLOT(BX)
	MOVQ $const_hkKindObject, (BX)
	MOVQ R10, 8(BX)
	JMP  R11
refill:
	REFILL(rebump)
handoff:
	HANDOFF

#include "asynccall_amd64.h"
#include "gencall_amd64.h"
#include "pygen_amd64.h"

// handCallSpread: OpCallSpread (hand.go's HandCallSpread). R8: slot b's displacement, R9 the
// elements, BX their count, AX the copy's end, R13 the count left.
TEXT ·handCallSpread(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R8
	SHRQ $16, R8
	ANDQ $0xFFFF, R8
	SHLQ $4, R8
	CMPQ 32(DI)(R8*1), $const_hkKindObject
	JNE  handoff
	MOVL 40(DI)(R8*1), R9
	MOVL const_hkObjInt(SI)(R9*1), R9
	TESTL R9, R9
	JEQ  handoff
	CMPB (SI)(R9*1), $const_hkTagElements
	JNE  handoff
	MOVL const_hkElemLength(SI)(R9*1), BX
	CMPL BX, const_hkElemCap(SI)(R9*1)
	JHI  handoff
	MOVQ CX, AX
	SHRQ $32, AX
	ANDQ $0xFFFF, AX
	CMPQ BX, AX
	JHI  handoff
	MOVOU (DI)(R8*1), X0
	MOVOU X0, 48(DI)(R8*1)
	MOVOU 16(DI)(R8*1), X0
	MOVOU X0, 64(DI)(R8*1)
	LEAQ const_hkElemCellBase(SI)(R9*1), R9
	LEAQ 80(DI)(R8*1), AX
	MOVQ BX, R13
	MOVBLZX const_hkElemFmt-const_hkElemCellBase(R9), R12
	CMPQ R12, $const_hkElemFmtHoley
	JLS  copy
	CMPQ R12, $const_hkElemFmtDouble
	JEQ  dcopy
	CMPQ R12, $const_hkElemFmtInt32
	JNE  handoff
icopy:
	TESTQ R13, R13
	JEQ  call
	CVTSQ2SD 8(R9), X0
	MOVQ $const_hkKindNumber, (AX)
	MOVSD X0, 8(AX)
	ADDQ $8, R9
	ADDQ $16, AX
	DECQ R13
	JMP  icopy
dcopy:
	TESTQ R13, R13
	JEQ  call
	MOVQ 8(R9), R12
	MOVQ $const_hkKindNumber, (AX)
	MOVQ R12, 8(AX)
	ADDQ $8, R9
	ADDQ $16, AX
	DECQ R13
	JMP  dcopy
copy:
	TESTQ R13, R13
	JEQ  call
	MOVQ (R9), R12
	CMPQ R12, $const_hkKindMissing
	JEQ  handoff
	CMPQ R12, $const_hkKindElemDesc
	JEQ  handoff
	MOVOU (R9), X0
	MOVOU X0, (AX)
	ADDQ $16, R9
	ADDQ $16, AX
	DECQ R13
	JMP  copy
call:
	ANDQ $0xFFFF, CX
	SHRQ $4, R8
	ADDQ $3, R8
	SHLQ $16, R8
	ORQ  R8, CX
	SHLQ $32, BX
	ORQ  BX, CX
	XORL R12, R12
	JMP  ·handCall(SB)
handoff:
	HANDOFF

// handCallJS: the call of the JavaScript function in X3 with this in X2 and the c arguments from
// R8+32 (a displacement from the window), as handCall's JS arm makes it: the forwarding builtins'
// (Function.prototype.call and apply, Reflect.apply) last act. A host function with no kernel of its
// own Go calls in place (handGoCall), this in the out slot. Any other callee handCall's arms would
// not enter hands off, nothing written but the scratch words.
TEXT ·handCallJS(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ X3, AX
	CMPQ AX, $const_hkKindFunction
	JNE  handoff
	MOVHLPS X3, X4
	MOVQ X4, AX
	MOVL const_hkObjFlags(SI)(AX*1), R9
	SHRL $const_hkFuncIDShift, R9
	JEQ  fcell
	LEAL -1(R9), AX
fnid:
	CMPL AX, const_hkFnTab+4(SI)
	JCC  handoff
	MOVQ AX, const_hkScratch0(SI)
	SHLQ $const_hkFnTabShift, AX
	MOVL const_hkFnTab(SI), R9
	ADDQ AX, R9
	ADDQ SI, R9
	CMPQ (R9), $0
	JEQ  handoff
	BTQ  $48, CX
	JCS  ctorflags
	TESTL $const_hkFnNoDirect, const_hkFnTabFlags(R9)
	JNE  handoff
	JMP  flagsok
ctorflags:
	// A construct (handConstruct): a constructor its entry says a call with a fresh this makes, or a
	// derived one entered with this unbound (selector bit 50).
	BTQ  $50, CX
	JCS  flagsok
	TESTL $const_hkFnPlainCtor, const_hkFnTabFlags(R9)
	JEQ  handoff
flagsok:
	// An arguments object is handCall's birth alone.
	MOVL const_hkFnTabFlags(R9), AX
	ANDL $const_hkFnArgsObj, AX
	CMPL AX, $const_hkFnArgsObj
	JEQ  handoff
	MOVBLZX const_hkFnTabFlags+1(R9), AX
	CMPB AL, const_hkRealm(SI)
	JNE  xrealm
	// The callee's record word1: the site's offset in the caller's code, and dst.
	MOVL const_hkCurrent+4(SI), R10
	SHLQ $const_hkFnTabShift, R10
	ADDL const_hkFnTab(SI), R10
	MOVQ R11, AX
	SUBQ (SI)(R10*1), AX
	MOVQ CX, R10
	ANDQ $0xFFFF, R10
	SHLQ $32, R10
	ORQ  R10, AX
	// A promise executor (handPromiseCtor, selector bit 51) returns to the construct's landing.
	BTQ  $51, CX
	JCC  record
	ADDQ $const_hkConstructLanding, AX
	BTSQ $62, AX
record:
	MOVQ AX, const_hkScratch3(SI)
this:
	TESTL $const_hkFnStrict, const_hkFnTabFlags(R9)
	JNE  thisraw
	MOVQ X2, AX
	CMPQ AX, $const_hkKindObject
	JEQ  thisraw
	CMPQ AX, $const_hkKindFunction
	JEQ  thisraw
	CMPQ AX, $const_hkKindUndef
	JEQ  thisglob
	CMPQ AX, $const_hkKindNull
	JNE  xhandoff
thisglob:
	// Built in X2 and stored as one word pair: the frame takes this with a 16-byte load.
	MOVQ $const_hkKindObject, AX
	MOVQ AX, X2
	MOVHPS const_hkGlobalVal(SI), X2
thisraw:
	MOVOU X2, const_hkScratch1(SI)
push:
	// A rest parameter's array of the arguments past the parameters (holey with any), bumped here,
	// before the frame, as restFromSlice builds it: written to its register once the frame is. AX
	// counts the arguments past, BX is the object, R13 the elements, R12 their size.
	TESTL $const_hkFnRest, const_hkFnTabFlags(R9)
	JEQ  frame
	MOVQ CX, AX
	SHRQ $32, AX
	ANDQ $0xFFFF, AX
	MOVL const_hkFnTabParams(R9), R10
	SUBQ R10, AX
	JGE  past
	XORL AX, AX
past:
	CMPQ AX, $const_hkNewArrayMax
	JHI  xhandoff
	MOVQ AX, R12
	SHLQ $4, R12
	ADDQ $const_hkElemCellBase, R12
rebump:
	MOVQ const_hkHeapNext(SI), BX
	LEAQ const_hkExoObjTotal(BX), R13
	LEAQ (R13)(R12*1), R10
	CMPQ R10, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ R10, const_hkHeapNext(SI)
	MOVQ $const_hkExoObjHeader, R10
	MOVQ R10, (SI)(BX*1)
	MOVQ $0, 8(SI)(BX*1)
	MOVQ $0, 16(SI)(BX*1)
	MOVQ $0, 24(SI)(BX*1)
	MOVQ $0, const_hkEntriesStart(SI)(BX*1)
	MOVL const_hkArrayProto(SI), R10
	MOVL R10, const_hkObjProto(SI)(BX*1)
	MOVL R13, const_hkObjInt(SI)(BX*1)
	MOVQ R12, R10
	SHLQ $32, R10
	ORQ  $const_hkTagElements, R10
	TESTQ AX, AX
	JEQ  rhdr
	ORQ  $(const_hkElemFmtHoley<<24), R10
rhdr:
	MOVQ R10, (SI)(R13*1)
	MOVQ AX, R10
	SHLQ $32, R10
	ORQ  AX, R10
	MOVQ R10, 8(SI)(R13*1)
	MOVQ $0, 16(SI)(R13*1)
	MOVL const_hkFnTabParams(R9), R10
	SHLQ $4, R10
	LEAQ 32(R8)(R10*1), R10
	ADDQ $24, R13
rcopy:
	TESTQ AX, AX
	JEQ  frame
	MOVOU (DI)(R10*1), X0
	MOVOU X0, (SI)(R13*1)
	ADDQ $16, R10
	ADDQ $16, R13
	DECQ AX
	JMP  rcopy
frame:
	MOVQ const_hkStackSP(SI), AX
	MOVL const_hkFnTabFrame(R9), R10
	ADDQ AX, R10
	CMPQ R10, const_hkStackLimit(SI)
	JHI  xhandoff
	// No way back from here: the frame, as mem.PushFrame writes it.
	MOVQ R10, const_hkStackSP(SI)
	BTQ  $51, CX
	JCC  pushed
	// A promise executor's reject, the second argument, to the construct's slot b+1.
	MOVQ CX, R10
	SHRQ $16, R10
	ANDQ $0xFFFF, R10
	SHLQ $4, R10
	MOVOU 48(DI)(R8*1), X0
	MOVOU X0, 16(DI)(R10*1)
pushed:
	MOVL AX, (SI)(AX*1)
	MOVL const_hkFnTabFrame(R9), R10
	SUBL $const_hkFrameHeader, R10
	SHRL $4, R10
	MOVL R10, 4(SI)(AX*1)
	MOVOU X3, X1
	// The supplied arguments, up to the parameters.
	LEAQ const_hkFrameHeader(SI)(AX*1), R10
	LEAQ 32(DI)(R8*1), R11
	SHRQ $32, CX
	ANDQ $0xFFFF, CX
	MOVQ CX, R8
	MOVL const_hkFnTabParams(R9), CX
	CMPQ CX, R8
	CMOVQHI R8, CX
	TESTQ CX, CX
	JEQ  missing
args:
	MOVOU (R11), X0
	MOVOU X0, (R10)
	ADDQ $16, R11
	ADDQ $16, R10
	DECQ CX
	JNE  args
missing:
	MOVL const_hkFnTabParams(R9), CX
	SUBQ R8, CX
	JLE  zero
undef:
	MOVQ $const_hkKindUndef, (R10)
	MOVQ $0, 8(R10)
	ADDQ $16, R10
	DECQ CX
	JNE  undef
zero:
	TESTL $const_hkFnNoZero, const_hkFnTabFlags(R9)
	JNE  meta
	// R10 is past the parameters: CX the bytes from there to the zero count's end.
	MOVL const_hkFnTabZero(R9), CX
	LEAQ const_hkFrameHeader(SI)(AX*1), R11
	ADDQ R11, CX
	SUBQ R10, CX
	JLE  meta
	XORPS X0, X0
	// Four slots a step, then the last three again, which covers the one to three left; fewer
	// than four in all, one at a time.
	SUBQ $64, CX
	JLT  zslots
zloop:
	MOVOU X0, (R10)
	MOVOU X0, 16(R10)
	MOVOU X0, 32(R10)
	MOVOU X0, 48(R10)
	ADDQ $64, R10
	SUBQ $64, CX
	JGE  zloop
	MOVOU X0, 16(R10)(CX*1)
	MOVOU X0, 32(R10)(CX*1)
	MOVOU X0, 48(R10)(CX*1)
	JMP  meta
zslots:
	ADDQ $64, CX
zslot:
	MOVOU X0, (R10)
	ADDQ $16, R10
	SUBQ $16, CX
	JNE  zslot
meta:
	// The record (caller frame and function, the site's resume and dst), this, the function.
	MOVL const_hkFnTabMeta(R9), CX
	LEAQ const_hkFrameHeader(AX)(CX*1), CX
	MOVQ const_hkScratch3(SI), R10
	MOVQ R10, 8(SI)(CX*1)
	MOVQ const_hkCurrent(SI), R10
	MOVQ R10, (SI)(CX*1)
	MOVQ const_hkScratch1(SI), R10
	MOVQ R10, 16(SI)(CX*1)
	MOVQ const_hkScratch2(SI), R10
	MOVQ R10, 24(SI)(CX*1)
	MOVOU X1, 32(SI)(CX*1)
	// An unbound this is a derived constructor's construct: new.target (X5), in the slot
	// past it, which a frame of four metadata slots has.
	CMPQ const_hkScratch1(SI), $const_hkKindMissing
	JNE  nont
	MOVL const_hkFnTabFrame(R9), R10
	SUBL const_hkFnTabMeta(R9), R10
	CMPL R10, $(const_hkFrameHeader+64)
	JCS  nont
	MOVOU X5, 48(SI)(CX*1)
nont:
	// An arguments.length-only callee's arguments register holds the count; a rest parameter's
	// register its array, bumped last, so the cursor less its two cells.
	TESTL $const_hkFnRest, const_hkFnTabFlags(R9)
	JNE  rest
	TESTL $const_hkFnArgc, const_hkFnTabFlags(R9)
	JEQ  enter
	MOVL const_hkFnTabFlags(R9), CX
	SHRL $16, CX
	SHLQ $4, CX
	LEAQ const_hkFrameHeader(AX)(CX*1), CX
	MOVQ $0, (SI)(CX*1)
	CVTSQ2SD R8, X0
	MOVSD X0, 8(SI)(CX*1)
	JMP  enter
rest:
	MOVL const_hkFnTabParams(R9), CX
	MOVQ R8, R10
	SUBQ CX, R10
	JGE  restsized
	XORL R10, R10
restsized:
	SHLQ $4, R10
	ADDQ $(const_hkExoObjTotal+const_hkElemCellBase), R10
	MOVQ const_hkHeapNext(SI), R12
	SUBQ R10, R12
	MOVL const_hkFnTabFlags(R9), CX
	SHRL $16, CX
	SHLQ $4, CX
	LEAQ const_hkFrameHeader(AX)(CX*1), CX
	MOVQ $const_hkKindObject, (SI)(CX*1)
	MOVQ R12, 8(SI)(CX*1)
enter:
	MOVQ const_hkScratch0(SI), R10
	SHLQ $32, R10
	ORQ  AX, R10
	MOVQ R10, const_hkCurrent(SI)
	LEAQ const_hkFrameHeader(SI)(AX*1), DI
	MOVL const_hkFnTabConsts(R9), DX
	ADDQ SI, DX
	JMP  (R9)
xrealm:
	// A callee of another realm, as handCall's xrealm enters one; a construct's this is an object of
	// the constructor's own prototype, which is no realm's intrinsic. A promise executor's hands off.
	BTQ  $51, CX
	JCS  handoff
	CMPQ AX, $0xFF
	JEQ  handoff
	MOVBLZX const_hkRealm(SI), R10
	CMPQ R10, $0xFF
	JEQ  handoff
	MOVL const_hkRealmTab(SI), R12
	TESTL R12, R12
	JEQ  handoff
	LEAQ const_hkBody(SI)(R12*1), R12
	MOVQ AX, R13
	SHLQ $const_hkRealmTabShift, R13
	ADDQ R12, R13
	CMPQ const_hkRealmTabValid(R13), $0
	JEQ  handoff
	SHLQ $const_hkRealmTabShift, R10
	ADDQ R10, R12
	REALMSWAP(R12, R13, R10)
	MOVL const_hkCurrent+4(SI), R10
	SHLQ $const_hkFnTabShift, R10
	ADDL const_hkFnTab(SI), R10
	MOVQ R11, R12
	SUBQ (SI)(R10*1), R12
	MOVQ CX, R10
	ANDQ $0xFFFF, R10
	SHLQ $32, R10
	ORQ  R10, R12
	MOVBLZX const_hkRealm(SI), R10
	SHLQ $48, R10
	ORQ  R10, R12
	BTSQ $63, R12
	MOVQ R12, const_hkScratch3(SI)
	MOVB AL, const_hkRealm(SI)
	JMP  this
refill:
	REFILL(rebump)
xhandoff:
	BTQ  $63, const_hkScratch3(SI)
	JCC  handoff
	MOVQ const_hkScratch3(SI), R8
	SHRQ $48, R8
	ANDQ $0xFF, R8
	MOVBLZX const_hkRealm(SI), R9
	MOVL const_hkRealmTab(SI), R12
	LEAQ const_hkBody(SI)(R12*1), R12
	MOVQ R8, R13
	SHLQ $const_hkRealmTabShift, R13
	ADDQ R12, R13
	SHLQ $const_hkRealmTabShift, R9
	ADDQ R9, R12
	REALMSWAP(R12, R13, R10)
	MOVB R8, const_hkRealm(SI)
	JMP  handoff
fcell:
	MOVL const_hkObjInt(SI)(AX*1), AX
	CMPB (SI)(AX*1), $const_hkTagFuncCell
	JNE  handoff
	CMPL const_hkFuncKind(SI)(AX*1), $const_hkFuncKindJS
	JNE  host
	MOVL const_hkFuncTarget(SI)(AX*1), AX
	JMP  fnid
host:
	CMPL const_hkFuncKind(SI)(AX*1), $const_hkFuncKindHost
	JNE  handoff
	MOVL const_hkFuncFlags(SI)(AX*1), R9
	SHRL $const_hkNativeShift, R9
	JNE  handoff
	MOVQ CX, R9
	SHRQ $48, R9
	JNE  handoff
	MOVQ AX, const_hkScratch0(SI)
	OUTSLOT(R9)
	MOVOU X2, (R9)
	LEAQ 32(DI)(R8*1), R9
	SUBQ SI, R9
	MOVQ R9, const_hkScratch2(SI)
	BTSQ $const_hkGoCallForwardBit, CX
	MOVQ CX, const_hkScratch1(SI)
	JMP  ·handGoCall(SB)
handoff:
	HANDOFF

// handFuncCall: Function.prototype.call(thisArg, ...args): handCallThis with the receiver the function.
TEXT ·handFuncCall(SB), NOSPLIT|NOFRAME, $0-0
	MOVOU (DI)(R8*1), X3
	JMP  ·handCallThis(SB)

// handCallThis: the function in X3 called with the operands of the call at window displacement R8
// from its first argument on, that argument its this: hand_arm64.s's.
TEXT ·handCallThis(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ X3, AX
	CMPQ AX, $const_hkKindFunction
	JNE  js
	MOVHLPS X3, X4
	MOVQ X4, AX
	MOVL AX, AX
	MOVL const_hkObjInt(SI)(AX*1), AX
	TESTL AX, AX
	JEQ  js
	CMPB (SI)(AX*1), $const_hkTagFuncCell
	JNE  js
	CMPL const_hkFuncKind(SI)(AX*1), $const_hkFuncKindHost
	JNE  js
	MOVL const_hkFuncFlags(SI)(AX*1), BX
	SHRL $const_hkNativeShift, BX
	TESTL BX, BX
	JEQ  js
	DECL BX
	CMPL BX, $const_hkHandFuncCall
	JEQ  js
	CMPL BX, $const_hkHandFuncApply
	JEQ  js
	CMPL BX, $const_hkHandReflect
	JEQ  js
	CMPL BX, $const_hkHandMapNew
	JEQ  js
	CMPL BX, $const_hkHandSetNew
	JEQ  js
	CMPL BX, $const_hkHandWeakMapNew
	JEQ  js
	CMPL BX, $const_hkHandWeakSetNew
	JEQ  js
	CMPL BX, $const_hkHandU8New
	JEQ  js
	// R9: the arguments; R10 the copy, past the out slot; R12 its end against the stack's limit.
	MOVQ CX, R9
	SHRQ $32, R9
	ANDQ $0xFFFF, R9
	MOVQ const_hkStackSP(SI), R10
	ADDQ $(const_hkFrameHeader+16), R10
	MOVQ R9, R12
	SHLQ $4, R12
	LEAQ 16(R10)(R12*1), R12
	CMPQ R12, const_hkStackLimit(SI)
	JHI  handoff
	ADDQ SI, R10
	SUBQ DI, R10
	MOVQ $const_hkKindUndef, R13
	MOVQ R13, X0
	TESTQ R9, R9
	JEQ  fwdthis
	MOVOU 32(DI)(R8*1), X0
	DECQ R9
	MOVQ $(1<<32), R13
	SUBQ R13, CX
fwdthis:
	MOVOU X0, (DI)(R10*1)
	MOVOU X3, 16(DI)(R10*1)
	LEAQ 48(R8), R12
	LEAQ 32(R10), R13
fwdcopy:
	TESTQ R9, R9
	JEQ  fwdrun
	MOVOU (DI)(R12*1), X0
	MOVOU X0, (DI)(R13*1)
	ADDQ $16, R12
	ADDQ $16, R13
	DECQ R9
	JMP  fwdcopy
fwdrun:
	MOVQ R10, R8
	MOVQ const_hkJitCore(SI), R9
	MOVQ (R9)(BX*8), R9
	JMP  R9
js:
	MOVQ $const_hkKindUndef, AX
	MOVQ AX, X2
	MOVQ CX, AX
	SHRQ $32, AX
	TESTW AX, AX
	JEQ  this
	MOVOU 32(DI)(R8*1), X2
	MOVQ $(1<<32), AX
	SUBQ AX, CX
this:
	ADDQ $16, R8
	JMP  ·handCallJS(SB)
handoff:
	HANDOFF

// handFuncApply: Function.prototype.apply(thisArg, list): handApplyList with the receiver the
// callee and thisArg (undefined when not passed) its this.
TEXT ·handFuncApply(SB), NOSPLIT|NOFRAME, $0-0
	MOVOU (DI)(R8*1), X3
	MOVQ $const_hkKindUndef, AX
	MOVQ AX, X2
	MOVQ $const_hkKindUndef, R10
	MOVQ CX, AX
	SHRQ $32, AX
	ANDQ $0xFFFF, AX
	JEQ  this
	MOVOU 32(DI)(R8*1), X2
	CMPQ AX, $1
	JEQ  this
	MOVQ 48(DI)(R8*1), R10
	MOVQ 56(DI)(R8*1), R12
this:
	JMP  ·handApplyList(SB)

// handReflectApply: Reflect.apply(target, thisArg, list), list an object: handApplyList with target
// the callee and thisArg its this. Fewer arguments hand off.
TEXT ·handReflectApply(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, AX
	SHRQ $32, AX
	ANDQ $0xFFFF, AX
	CMPQ AX, $3
	JCS  handoff
	MOVOU 32(DI)(R8*1), X3
	MOVOU 48(DI)(R8*1), X2
	MOVQ 64(DI)(R8*1), R10
	MOVQ 72(DI)(R8*1), R12
	CMPQ R10, $const_hkKindObject
	JNE  handoff
	JMP  ·handApplyList(SB)
handoff:
	HANDOFF

// handApplyList: handCallJS with the arguments CreateListFromArrayLike makes of the list in R10/R12:
// none for undefined or null, an array's elements when its elements are 16-byte slots, none of them
// below its length a hole or an accessor. Anything else hands off.
TEXT ·handApplyList(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ $0xFFFF00000000, AX
	NOTQ AX
	ANDQ AX, CX
	CMPQ R10, $const_hkKindUndef
	JEQ  call
	CMPQ R10, $const_hkKindNull
	JEQ  call
	CMPQ R10, $const_hkKindObject
	JNE  handoff
	MOVQ R12, R13
	MOVL const_hkObjInt(SI)(R12*1), R12
	TESTL R12, R12
	JEQ  handoff
	CMPB (SI)(R12*1), $const_hkTagArguments
	JEQ  argslist
	CMPB (SI)(R12*1), $const_hkTagElements
	JNE  handoff
	MOVBLZX const_hkElemFmt(SI)(R12*1), AX
	CMPQ AX, $const_hkElemFmtHoley
	JHI  handoff
	MOVL const_hkElemLength(SI)(R12*1), BX
	CMPQ BX, $0xFFFF
	JHI  handoff
	ADDQ $const_hkElemCellBase, R12
	TESTQ AX, AX
	JEQ  list
	MOVQ BX, R13
	MOVQ R12, R9
scan:
	TESTQ R13, R13
	JEQ  list
	CMPQ (SI)(R9*1), $const_hkKindMissing
	JEQ  handoff
	CMPQ (SI)(R9*1), $const_hkKindElemDesc
	JEQ  handoff
	ADDQ $16, R9
	DECQ R13
	JMP  scan
list:
	LEAQ -32(SI)(R12*1), R8
	SUBQ DI, R8
	SHLQ $32, BX
	ORQ  BX, CX
call:
	JMP  applied
argslist:
	// An arguments object's list (hand_arm64.s's handApplyList). R13: the object, BX the length, R10
	// the copy, R12 its cursor, R9 the index keys, AX the count left.
	MOVL const_hkEntName(SI)(R13*1), AX
	CMPL AX, const_hkLengthKey(SI)
	JNE  handoff
	TESTL $(const_hkPropAccessor|const_hkPropHidden), const_hkEntFlags(SI)(R13*1)
	JNE  handoff
	CMPQ const_hkEntValue(SI)(R13*1), $0
	JNE  handoff
	MOVSD (const_hkEntValue+8)(SI)(R13*1), X0
	CVTTSD2SQ X0, BX
	CVTSQ2SD BX, X1
	UCOMISD X0, X1
	JNE  handoff
	JPS  handoff
	CMPQ BX, $const_hkArgsMax
	JHI  handoff
	CMPL const_hkObjCount(SI)(R13*1), BX
	JLS  handoff
	MOVQ const_hkStackSP(SI), R10
	ADDQ $(const_hkFrameHeader+64), R10
	MOVQ BX, AX
	SHLQ $4, AX
	ADDQ R10, AX
	CMPQ AX, const_hkStackLimit(SI)
	JHI  handoff
	MOVQ R10, R12
	MOVL const_hkRealmProtos(SI), R9
	TESTL R9, R9
	JEQ  handoff
	ADDQ $const_hkArgsIdx, R9
	ADDQ $(const_hkEntriesStart+const_hkPropEntry), R13
	MOVQ BX, AX
acopy:
	TESTQ AX, AX
	JEQ  alist
	MOVL (SI)(R9*1), R8
	CMPL R8, (SI)(R13*1)
	JNE  handoff
	TESTL $(const_hkPropAccessor|const_hkPropHidden), 4(SI)(R13*1)
	JNE  handoff
	CMPQ 8(SI)(R13*1), $const_hkKindBox
	JEQ  handoff
	MOVOU 8(SI)(R13*1), X0
	MOVOU X0, (SI)(R12*1)
	ADDQ $4, R9
	ADDQ $const_hkPropEntry, R13
	ADDQ $16, R12
	DECQ AX
	JMP  acopy
alist:
	LEAQ -32(SI)(R10*1), R8
	SUBQ DI, R8
	SHLQ $32, BX
	ORQ  BX, CX
	JMP  applied
applied:
	// A host target whose builtin kernel pushes no frame of its own runs it (hand_arm64.s's
	// handApplyList): this, itself and the list copied past the out slot. BX: the kernel, R9 the
	// count, R10 the copy's displacement, R12 the list's, R13 the copy's cursor.
	MOVQ X3, AX
	CMPQ AX, $const_hkKindFunction
	JNE  tojs
	MOVHLPS X3, X4
	MOVQ X4, AX
	MOVL AX, AX
	MOVL const_hkObjInt(SI)(AX*1), AX
	TESTL AX, AX
	JEQ  tojs
	CMPB (SI)(AX*1), $const_hkTagFuncCell
	JNE  tojs
	CMPL const_hkFuncKind(SI)(AX*1), $const_hkFuncKindHost
	JNE  tojs
	MOVL const_hkFuncFlags(SI)(AX*1), BX
	SHRL $const_hkNativeShift, BX
	TESTL BX, BX
	JEQ  tojs
	DECL BX
	CMPL BX, $const_hkHandFuncCall
	JEQ  tojs
	CMPL BX, $const_hkHandFuncApply
	JEQ  tojs
	CMPL BX, $const_hkHandReflect
	JEQ  tojs
	CMPL BX, $const_hkHandMapNew
	JEQ  tojs
	CMPL BX, $const_hkHandSetNew
	JEQ  tojs
	CMPL BX, $const_hkHandWeakMapNew
	JEQ  tojs
	CMPL BX, $const_hkHandWeakSetNew
	JEQ  tojs
	CMPL BX, $const_hkHandU8New
	JEQ  tojs
	MOVQ CX, R9
	SHRQ $32, R9
	ANDQ $0xFFFF, R9
	MOVQ const_hkStackSP(SI), R10
	ADDQ $(const_hkFrameHeader+16), R10
	MOVQ R9, R12
	SHLQ $4, R12
	LEAQ 32(R10)(R12*1), R12
	CMPQ R12, const_hkStackLimit(SI)
	JHI  handoff
	ADDQ SI, R10
	SUBQ DI, R10
	MOVOU X2, (DI)(R10*1)
	MOVOU X3, 16(DI)(R10*1)
	LEAQ 32(R8), R12
	LEAQ 32(R10), R13
acopy2:
	TESTQ R9, R9
	JEQ  arun
	MOVOU (DI)(R12*1), X0
	MOVOU X0, (DI)(R13*1)
	ADDQ $16, R12
	ADDQ $16, R13
	DECQ R9
	JMP  acopy2
arun:
	MOVQ R10, R8
	MOVQ const_hkJitCore(SI), R9
	MOVQ (R9)(BX*8), R9
	JMP  R9
tojs:
	JMP  ·handCallJS(SB)
handoff:
	HANDOFF

// handArrayPush: Array.prototype.push(x) of one element on an array: handAppend. More or fewer
// arguments hand off.
TEXT ·handArrayPush(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, AX
	SHRQ $32, AX
	CMPW AX, $1
	JNE  handoff
	CMPQ (DI)(R8*1), $const_hkKindObject
	JNE  handoff
	MOVL 8(DI)(R8*1), BX
	MOVOU 32(DI)(R8*1), X0
	MOVQ 32(DI)(R8*1), R12
	JMP  ·handAppend(SB)
handoff:
	HANDOFF

// handAppend: the element in X0 (its kind in R12) appended to the array BX as hostArrayPush does, for
// handArrayPush and for handSetIndex's store at the length: an object with no define flag (an
// extensible one no protector watches) whose length is writable and whose prototype chain is the
// pristine one arrayPushFold's pushChainClean asks for, its elements 16-byte slots or unboxed doubles (a
// Number only). The element goes at the length, a value other than a Number marking a packed cell
// holey, and the length grows by one. A full cell is regrown first as growElements does: twice the
// capacity, at least 4, bumped from the allocation buffer with the format and flags carried, the
// elements copied and a 16-byte cell's tail holes. The new length is the out slot's answer. An empty
// array's first element drops the indexed-prototype memo (mem.HdrIdxFreeProto), as growElemLength
// does: the array may be a prototype. A sparse array (a length past the capacity), a reference into an
// old cell outside the remembered set, an int32 cell, a full buffer and everything else hand off.
TEXT ·handAppend(SB), NOSPLIT|NOFRAME, $0-0
	// R9: the array's elements.
	TESTL $const_hkDefineFlags, const_hkObjFlags(SI)(BX*1)
	JNE  handoff
	// The chain pushChainClean asks for: %Array.prototype% with no element over %Object.prototype%
	// with no indexed entry over null.
	MOVL const_hkObjProto(SI)(BX*1), AX
	MOVL const_hkArrayProto(SI), R9
	TESTL R9, R9
	JEQ  handoff
	CMPL AX, R9
	JNE  handoff
	MOVL const_hkObjInt(SI)(AX*1), R9
	TESTL R9, R9
	JEQ  handoff
	CMPB (SI)(R9*1), $const_hkTagElements
	JNE  handoff
	CMPL const_hkElemLength(SI)(R9*1), $0
	JNE  handoff
	MOVL const_hkObjProto(SI)(AX*1), AX
	CMPL AX, const_hkObjectProto(SI)
	JNE  handoff
	CMPL const_hkObjProto(SI)(AX*1), $0
	JNE  handoff
	TESTL $const_hkHasIndexed, const_hkObjFlags(SI)(AX*1)
	JNE  handoff
	MOVL const_hkObjInt(SI)(BX*1), R9
	TESTL R9, R9
	JEQ  handoff
	CMPB (SI)(R9*1), $const_hkTagElements
	JNE  handoff
	TESTL $const_hkArrayLenRO, const_hkElemFlags(SI)(R9*1)
	JNE  handoff
	// R13: the format the cell takes; R10 the length.
	CMPQ R12, $const_hkKindMissing
	JEQ  handoff
	CMPQ R12, $const_hkKindElemDesc
	JEQ  handoff
	CMPQ R12, $const_hkKindSmi
	JEQ  handoff
	MOVBLZX const_hkElemFmt(SI)(R9*1), R13
	MOVL const_hkElemLength(SI)(R9*1), R10
	CMPQ R13, $const_hkElemFmtDouble
	JEQ  double
	CMPQ R13, $const_hkElemHoley
	JHI  handoff
	TESTQ R12, R12
	JEQ  fmt
	ORQ  $const_hkElemHoley, R13
fmt:
	CMPL R10, const_hkElemCap(SI)(R9*1)
	JHI  handoff
	JEQ  grow
	// In place: a reference only into a young or remembered cell.
	CMPQ R12, $const_hkKindNull
	JHI  ref
	CMPQ R12, $const_hkKindString
	JNE  store
ref:
	TESTB $const_hkOld, const_hkGCFlags(SI)(R9*1)
	JEQ  store
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(R9*1)
	JEQ  handoff
store:
	MOVB R13, const_hkElemFmt(SI)(R9*1)
	MOVQ R10, AX
	SHLQ $4, AX
	ADDQ R9, AX
	MOVOU X0, const_hkElemSlots(SI)(AX*1)
	JMP  length
double:
	TESTQ R12, R12
	JNE  handoff
	CMPL R10, const_hkElemCap(SI)(R9*1)
	JHI  handoff
	JEQ  grow
	LEAQ (R9)(R10*8), AX
	MOVHPS X0, const_hkElemSlots8(SI)(AX*1)
length:
	TESTL R10, R10
	JNE  grown
	MOVQ $0, const_hkIdxFreeProto(SI)
grown:
	INCL R10
	MOVL R10, const_hkElemLength(SI)(R9*1)
answer:
	CVTSQ2SD R10, X1
	OUTSLOT(AX)
	MOVQ $0, (AX)
	MOVSD X1, 8(AX)
	JMP  R11
grow:
	// The array takes the new cell's ref: a young or remembered array.
	TESTB $const_hkOld, const_hkGCFlags(SI)(BX*1)
	JEQ  young
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(BX*1)
	JEQ  handoff
young:
	// CX: the new capacity, R12 the new cell, AX its size.
	MOVL const_hkElemCap(SI)(R9*1), CX
	SHLL $1, CX
	CMPL CX, $4
	JCC  capped
	MOVL $4, CX
capped:
	CMPL CX, $const_hkMaxDense
	JHI  handoff
	MOVL CX, AX
	SHLQ $4, AX
	ADDQ $const_hkElemCellBase, AX
rebump:
	MOVQ const_hkHeapNext(SI), R12
	LEAQ (R12)(AX*1), R8
	CMPQ R8, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ R8, const_hkHeapNext(SI)
	SHLQ $32, AX
	MOVQ R13, R8
	SHLQ $24, R8
	ORQ  R8, AX
	ORQ  $const_hkTagElements, AX
	MOVQ AX, (SI)(R12*1)
	MOVQ CX, AX
	SHLQ $32, AX
	ORQ  R10, AX
	MOVQ AX, 8(SI)(R12*1)
	MOVL const_hkElemFlags(SI)(R9*1), AX
	MOVQ AX, 16(SI)(R12*1)
	CMPQ R13, $const_hkElemFmtDouble
	JEQ  copy8
	// AX: the byte offset of the slot copied, CX the copy's end.
	XORL AX, AX
	MOVQ R10, CX
	SHLQ $4, CX
copy16:
	CMPQ AX, CX
	JEQ  put16
	LEAQ (R9)(AX*1), R8
	MOVOU const_hkElemSlots(SI)(R8*1), X1
	LEAQ (R12)(AX*1), R8
	MOVOU X1, const_hkElemSlots(SI)(R8*1)
	ADDQ $16, AX
	JMP  copy16
put16:
	LEAQ (R12)(AX*1), R8
	MOVOU X0, const_hkElemSlots(SI)(R8*1)
	MOVL const_hkElemCap(SI)(R12*1), CX
	SHLQ $4, CX
	ADDQ $16, AX
holes:
	CMPQ AX, CX
	JCC  link
	LEAQ (R12)(AX*1), R8
	MOVQ $const_hkKindMissing, const_hkElemSlots(SI)(R8*1)
	MOVQ $0, const_hkElemSlots+8(SI)(R8*1)
	ADDQ $16, AX
	JMP  holes
copy8:
	XORL AX, AX
	MOVQ R10, CX
	SHLQ $3, CX
c8:
	CMPQ AX, CX
	JEQ  put8
	LEAQ (R9)(AX*1), R8
	MOVQ const_hkElemSlots8(SI)(R8*1), R13
	LEAQ (R12)(AX*1), R8
	MOVQ R13, const_hkElemSlots8(SI)(R8*1)
	ADDQ $8, AX
	JMP  c8
put8:
	LEAQ (R12)(AX*1), R8
	MOVHPS X0, const_hkElemSlots8(SI)(R8*1)
link:
	MOVL R12, const_hkObjInt(SI)(BX*1)
	TESTL R10, R10
	JNE  regrown
	MOVQ $0, const_hkIdxFreeProto(SI)
regrown:
	INCL R10
	MOVL R10, const_hkElemLength(SI)(R12*1)
	JMP  answer
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handSetCtx: slot c of the context R[a] = R[b], as STOREBOX stores into a box.
TEXT ·handSetCtx(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	CMPQ (DI)(R10*1), $const_hkKindContext
	JNE  handoff
	MOVQ 8(DI)(R10*1), AX
	LEAQ (AX)(R9*1), R10
	MOVQ (DI)(R8*1), R9
	CMPQ R9, $const_hkKindNull
	JHI  young
	CMPQ R9, $const_hkKindString
	JEQ  young
store:
	MOVOU (DI)(R8*1), X0
	MOVOU X0, const_hkCtxSlots(SI)(R10*1)
	JMP  R11
young:
	TESTB $const_hkOld, const_hkGCFlags(SI)(AX*1)
	JEQ  store
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(AX*1)
	JNE  store
handoff:
	HANDOFF

// handNewCtx: R[a] = a new context of c undefined slots whose parent is the context in R[b] (none
// when R[b] holds no context), bumped from the allocation buffer.
TEXT ·handNewCtx(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
rebump:
	MOVQ const_hkHeapNext(SI), AX
	LEAQ const_hkCtxSlots(AX)(R9*1), R12
	CMPQ R12, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ R12, const_hkHeapNext(SI)
	LEAQ const_hkCtxSlots(R9), R13
	SHLQ $32, R13
	ORQ  $const_hkCtxTag, R13
	MOVQ R13, (SI)(AX*1)
	XORL R13, R13
	CMPQ (DI)(R8*1), $const_hkKindContext
	JNE  noparent
	MOVL 8(DI)(R8*1), R13
noparent:
	MOVL R13, const_hkCtxParent(SI)(AX*1)
	MOVQ R9, R13
	SHRQ $4, R13
	MOVL R13, const_hkCtxLen(SI)(AX*1)
	LEAQ const_hkCtxSlots(SI)(AX*1), R12
	LEAQ (R12)(R9*1), R13
fill:
	CMPQ R12, R13
	JEQ  done
	MOVQ $const_hkKindUndef, (R12)
	MOVQ $0, 8(R12)
	ADDQ $16, R12
	JMP  fill
done:
	MOVQ $const_hkKindContext, (DI)(R10*1)
	MOVQ AX, 8(DI)(R10*1)
	JMP  R11
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handCopyCtx: R[a] = a copy of the context R[b], its parent and its slots, bumped from the
// allocation buffer.
TEXT ·handCopyCtx(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	CMPQ (DI)(R8*1), $const_hkKindContext
	JNE  handoff
	MOVL 8(DI)(R8*1), BX
	MOVL const_hkCtxLen(SI)(BX*1), R9
	SHLQ $4, R9
rebump:
	MOVQ const_hkHeapNext(SI), AX
	LEAQ const_hkCtxSlots(AX)(R9*1), R12
	CMPQ R12, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ R12, const_hkHeapNext(SI)
	LEAQ const_hkCtxSlots(R9), R13
	SHLQ $32, R13
	ORQ  $const_hkCtxTag, R13
	MOVQ R13, (SI)(AX*1)
	MOVQ const_hkCtxParent(SI)(BX*1), R13
	MOVQ R13, const_hkCtxParent(SI)(AX*1)
	LEAQ const_hkCtxSlots(SI)(BX*1), R12
	LEAQ const_hkCtxSlots(SI)(AX*1), R13
	LEAQ (R13)(R9*1), R9
copy:
	CMPQ R13, R9
	JEQ  done
	MOVOU (R12), X0
	MOVOU X0, (R13)
	ADDQ $16, R12
	ADDQ $16, R13
	JMP  copy
done:
	MOVQ $const_hkKindContext, (DI)(R10*1)
	MOVQ AX, 8(DI)(R10*1)
	JMP  R11
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handBoolean: Boolean called as a function, ToBoolean of the first argument (none is undefined), as
// handTruthy reads it; any other kind hands off.
TEXT ·handBoolean(SB), NOSPLIT|NOFRAME, $0-0
	XORL BX, BX
	MOVQ CX, R9
	SHRQ $32, R9
	TESTW R9, R9
	JEQ  answer
	MOVQ 32(DI)(R8*1), R9
	CMPQ R9, $const_hkKindBool
	JEQ  boolean
	CMPQ R9, $const_hkKindUndef
	JEQ  answer
	CMPQ R9, $const_hkKindNull
	JEQ  answer
	CMPQ R9, $const_hkKindObject
	JEQ  object
	CMPQ R9, $const_hkKindFunction
	JEQ  object
	CMPQ R9, $const_hkKindSymbol
	JEQ  truthy
	CMPQ R9, $const_hkKindString
	JEQ  str
	TESTQ R9, R9
	JNE  handoff
	MOVSD 40(DI)(R8*1), X0
	XORPS X1, X1
	UCOMISD X1, X0
	JPS  answer
	JEQ  answer
truthy:
	MOVL $1, BX
	JMP  answer
boolean:
	MOVQ 40(DI)(R8*1), BX
	JMP  answer
object:
	MOVL 40(DI)(R8*1), R9
	TESTB $const_hkUndetectableAux, const_hkUndetectableByteOff(SI)(R9*1)
	JEQ  truthy
	JMP  answer
str:
	// A string's length, flat or a concatenation, is the u32 at its body's start.
	MOVL 40(DI)(R8*1), R9
	CMPL const_hkBody(SI)(R9*1), $0
	JNE  truthy
answer:
	OUTSLOT(AX)
	MOVQ $const_hkKindBool, (AX)
	MOVQ BX, 8(AX)
	JMP  R11
handoff:
	HANDOFF

// handGetPrototypeOf: Object.getPrototypeOf of an object or a function, its [[Prototype]] (null for
// none), a function when its cell is a function's, bound or wrapped one; a proxy, on either side, and
// every other argument (ToObject's) hand off.
TEXT ·handGetPrototypeOf(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R9
	SHRQ $32, R9
	TESTW R9, R9
	JEQ  handoff
	MOVQ 32(DI)(R8*1), R9
	CMPQ R9, $const_hkKindObject
	JEQ  object
	CMPQ R9, $const_hkKindFunction
	JNE  handoff
object:
	MOVL 40(DI)(R8*1), R9
	MOVL const_hkObjInt(SI)(R9*1), R10
	TESTL R10, R10
	JEQ  plain
	CMPB (SI)(R10*1), $const_hkTagProxy
	JEQ  handoff
plain:
	MOVL const_hkObjProto(SI)(R9*1), BX
	MOVQ $const_hkKindNull, R12
	TESTL BX, BX
	JEQ  answer
	MOVQ $const_hkKindObject, R12
	MOVL const_hkObjInt(SI)(BX*1), R10
	TESTL R10, R10
	JEQ  answer
	MOVBLZX (SI)(R10*1), R10
	CMPL R10, $const_hkTagProxy
	JEQ  handoff
	CMPL R10, $const_hkTagFuncCell
	JEQ  function
	CMPL R10, $const_hkTagBound
	JEQ  function
	CMPL R10, $const_hkTagWrapped
	JNE  answer
function:
	MOVQ $const_hkKindFunction, R12
answer:
	OUTSLOT(AX)
	MOVQ R12, (AX)
	MOVQ BX, 8(AX)
	JMP  R11
handoff:
	HANDOFF

// handObjectCall: Object called as a function with an object or a function, which it answers; every
// other argument (a new object or ToObject's wrapper) hands off.
TEXT ·handObjectCall(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R9
	SHRQ $32, R9
	TESTW R9, R9
	JEQ  handoff
	MOVQ 32(DI)(R8*1), R9
	CMPQ R9, $const_hkKindObject
	JEQ  answer
	CMPQ R9, $const_hkKindFunction
	JNE  handoff
answer:
	MOVOU 32(DI)(R8*1), X0
	OUTSLOT(AX)
	MOVOU X0, (AX)
	JMP  R11
handoff:
	HANDOFF

// handIn: R[a] = R[b] in R[c] for an object or function c and an interned name b that is not a
// canonical numeric string: handPropWalk's walk from c with keyHas, which answers whether it finds the
// name, KeyTail only for a name a lazy function's tail holds (the function-meta cell R13 names them).
// Any other key (a computed string not interned, a symbol, a number) and any other c hand off.
TEXT ·handIn(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, X1
	SLOTS
	MOVQ (DI)(R9*1), AX
	CMPQ AX, $const_hkKindObject
	JEQ  object
	CMPQ AX, $const_hkKindFunction
	JNE  handoff
object:
	MOVQ (DI)(R8*1), AX
	CMPQ AX, $const_hkKindSymbol
	JEQ  symbol
	CMPQ AX, $const_hkKindString
	JNE  handoff
	MOVL 8(DI)(R9*1), R12
	MOVL 8(DI)(R8*1), BX
	CMPB (SI)(BX*1), $const_hkTagString
	JNE  internkey
	MOVWLZX const_hkStrAux(SI)(BX*1), AX
	TESTL $const_hkStrInterned, AX
	JEQ  internkey
	// Selector bit 0 is OpForInAlive's: a proxy on c's chain hands off (hand_arm64.s's handIn).
	BTQ  $48, CX
	JCC  keyok
	MOVQ R12, AX
chain:
	MOVL const_hkObjInt(SI)(AX*1), R8
	TESTL R8, R8
	JEQ  up
	CMPB (SI)(R8*1), $const_hkTagProxy
	JEQ  handoff
up:
	MOVL const_hkObjProto(SI)(AX*1), AX
	TESTL AX, AX
	JNE  chain
keyok:
	// The keyed inline cache, probed only (hand_arm64.s's handIn).
	MOVL const_hkKeyedIC(SI), R10
	TESTL R10, R10
	JEQ  kmiss
	MOVL $const_hkPHMul, R9
	IMULL BX, R9
	SHRL $const_hkKeyedShift, R9
	LEAQ const_hkKeyedKeys(R10)(R9*4), R8
	CMPL (SI)(R8*1), BX
	JNE  kmiss
	CMPL const_hkObjInt(SI)(R12*1), $0
	JNE  kmiss
	IMUL3Q $const_hkICEntry, R9, R8
	ADDQ R10, R8
	// The index's entry, while its offset lies in the cell's direct block.
	MOVL const_hkICIndex(SI)(R8*1), AX
	IMUL3Q $const_hkPropEntry, AX, AX
	MOVL const_hkCellSize(SI)(R12*1), R8
	SUBQ $const_hkEntriesStart, R8
	CMPQ AX, R8
	JCC  kmiss
	ADDQ R12, AX
	CMPL const_hkEntName(SI)(AX*1), BX
	JNE  kmiss
	TESTL $const_hkPropHidden, const_hkEntFlags(SI)(AX*1)
	JNE  kmiss
	MOVQ X1, CX
	SLOTA
	MOVQ $const_hkKindBool, (DI)(R10*1)
	MOVQ $1, 8(DI)(R10*1)
	JMP  R11
kmiss:
	MOVL $(const_hkKeyComputed|const_hkKeyHas), AX
	CMPL const_hkFnMetaPrototype(SI)(R13*1), BX
	JEQ  tail
	CMPL const_hkFnMetaCaller(SI)(R13*1), BX
	JEQ  tail
	CMPL const_hkFnMetaArguments(SI)(R13*1), BX
	JEQ  tail
	CMPL const_hkFnMetaName(SI)(R13*1), BX
	JNE  length
	ORL  $const_hkKeyMeta, AX
	JMP  walk
tail:
	ORL  $const_hkKeyTail, AX
	JMP  walk
length:
	CMPL const_hkLengthKey(SI), BX
	JNE  walk
	ORL  $(const_hkKeyLength|const_hkKeyMeta), AX
walk:
	MOVQ X1, CX
	ANDQ $0xFFFF, CX
	SHLQ $48, AX
	ORQ  AX, CX
	MOVQ CX, X1
	XORL R13, R13
	JMP  ·handPropWalk(SB)
symbol:
	// A symbol key: a private one's element is a hidden own one, a public one a walk with keySymbol.
	MOVL 8(DI)(R8*1), BX
	TESTW $const_hkSymPrivate, const_hkStrAux(SI)(BX*1)
	JNE  private
	MOVL 8(DI)(R9*1), R12
	MOVL $(const_hkKeyComputed|const_hkKeySymbol|const_hkKeyHas), AX
	JMP  walk
private:
	JMP  ·handPrivSymHas(SB)
internkey:
	LEAQ ·handIn(SB), AX
	JMP  ·handInternKey(SB)
handoff:
	HANDOFF

// handHasOwnProperty: Object.prototype.hasOwnProperty(key): hand_arm64.s's.
TEXT ·handHasOwnProperty(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R9
	SHRQ $32, R9
	TESTW R9, R9
	JEQ  handoff
	MOVQ (DI)(R8*1), AX
	MOVL 8(DI)(R8*1), R12
	LEAQ 32(R8), R9
	JMP  ·handOwnKey(SB)
handoff:
	HANDOFF

// handObjectHasOwn: Object.hasOwn(object, key): hand_arm64.s's.
TEXT ·handObjectHasOwn(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R9
	SHRQ $32, R9
	CMPW R9, $2
	JCS  handoff
	MOVQ 32(DI)(R8*1), AX
	MOVL 40(DI)(R8*1), R12
	LEAQ 48(R8), R9
	JMP  ·handOwnKey(SB)
handoff:
	HANDOFF

// handOwnKey: whether the object or function R12 (its kind in AX) has an own entry of the interned
// name or the symbol in the slot at window displacement R9: hand_arm64.s's.
TEXT ·handOwnKey(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, X1
	CMPQ AX, $const_hkKindObject
	JEQ  object
	CMPQ AX, $const_hkKindFunction
	JNE  handoff
object:
	CMPQ (DI)(R9*1), $const_hkKindSymbol
	JEQ  symbol
	CMPQ (DI)(R9*1), $const_hkKindString
	JNE  handoff
	MOVL 8(DI)(R9*1), BX
	CMPB (SI)(BX*1), $const_hkTagString
	JNE  handoff
	MOVWLZX const_hkStrAux(SI)(BX*1), AX
	TESTL $const_hkStrInterned, AX
	JEQ  handoff
	TESTL $const_hkStrCanonNumeric, AX
	JNE  handoff
	MOVL $(const_hkKeyComputed|const_hkKeyTail|const_hkKeyHas|const_hkKeyOwn|const_hkKeyOut), AX
	CMPL const_hkNameKey(SI), BX
	JEQ  ometa
	CMPL const_hkLengthKey(SI), BX
	JNE  walk
	ORL  $const_hkKeyLength, AX
ometa:
	ORL  $const_hkKeyMeta, AX
walk:
	MOVQ X1, CX
	ANDQ $0xFFFF, CX
	SHLQ $48, AX
	ORQ  AX, CX
	MOVQ CX, X1
	XORL R13, R13
	JMP  ·handPropWalk(SB)
symbol:
	MOVL 8(DI)(R9*1), BX
	TESTW $const_hkSymPrivate, const_hkStrAux(SI)(BX*1)
	JNE  handoff
	MOVL $(const_hkKeyComputed|const_hkKeySymbol|const_hkKeyHas|const_hkKeyOwn|const_hkKeyOut), AX
	JMP  walk
handoff:
	HANDOFF

// handForOfClose: OpForOfFastClose, nothing while R8's for-of table's %ArrayIteratorPrototype% has
// no `return` latched (hand_arm64.s's handForOfClose); latched or unarmed, the bytecode tier closes.
TEXT ·handForOfClose(SB), NOSPLIT|NOFRAME, $0-0
	MOVL const_hkForOfIterProto(SI)(R8*1), AX
	TESTL AX, AX
	JEQ  handoff
	TESTL $const_hkIterReturnDef, const_hkObjFlags(SI)(AX*1)
	JNE  handoff
	JMP  R11
handoff:
	HANDOFF

// handSetHome: OpSetHome, R[a]'s [[HomeObject]] R[b] when R[a] is a function and R[b] an object,
// as the bytecode tier's step stamps it (hand_arm64.s's handSetHome).
TEXT ·handSetHome(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVQ (DI)(R10*1), AX
	CMPQ AX, $const_hkKindFunction
	JEQ  fn
	CMPQ AX, $const_hkKindObject
	JNE  done
fn:
	MOVL 8(DI)(R10*1), AX
	MOVL const_hkObjInt(SI)(AX*1), AX
	TESTL AX, AX
	JEQ  done
	CMPB (SI)(AX*1), $const_hkTagFuncCell
	JNE  done
	MOVQ (DI)(R8*1), BX
	CMPQ BX, $const_hkKindFunction
	JEQ  home
	CMPQ BX, $const_hkKindObject
	JNE  done
home:
	TESTB $const_hkOld, const_hkGCFlags(SI)(AX*1)
	JEQ  store
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(AX*1)
	JEQ  handoff
store:
	MOVL 8(DI)(R8*1), BX
	MOVL BX, const_hkFuncHome(SI)(AX*1)
done:
	JMP  R11
handoff:
	HANDOFF

// SFIELDS leaves in ctx the ref of the internal fields' context of the object whose ref is obj,
// handing off when its first entry is not them (the private entry named key); ctx is not obj.
#define SFIELDS(obj, key, ctx) \
	CMPL const_hkObjCount(SI)(obj*1), $0; \
	JEQ  handoff; \
	MOVL const_hkEntName(SI)(obj*1), ctx; \
	CMPL ctx, key; \
	JNE  handoff; \
	MOVL const_hkEntFlags(SI)(obj*1), ctx; \
	ANDL $const_hkPropHidden, ctx; \
	CMPL ctx, $const_hkPropPrivate; \
	JNE  handoff; \
	CMPQ const_hkEntValue(SI)(obj*1), $const_hkKindContext; \
	JNE  handoff; \
	MOVL (const_hkEntValue+8)(SI)(obj*1), ctx

// SFIELD leaves in slot field i's offset from hkCtxSlots in the context ctx, handing off past its
// end; slot is not i.
#define SFIELD(ctx, i, slot) \
	MOVL const_hkCtxLen(SI)(ctx*1), slot; \
	CMPQ i, slot; \
	JCC  handoff; \
	MOVQ i, slot; \
	SHLQ $4, slot; \
	ADDQ ctx, slot

// SDATA is the integer of the Number at byte off of the data's slots (FASTDATA's R9) in r.
#define SDATA(off, r) \
	CVTTSD2SQ (const_hkElemCellBase+off)(SI)(R9*1), r

// GETTERMISS makes in place the getter's call a field getter's read does not answer (GoCallGetter):
// the getter's cell in hkScratch0, the read's operands in X0.
#define GETTERMISS \
	MOVQ X0, CX; \
	MOVL CX, CX; \
	BTSQ $const_hkGoCallGetterBit, CX; \
	MOVQ CX, const_hkScratch1(SI); \
	JMP  ·handGoCall(SB)

// PROPSCAN finds the own entry named by the string ref in BX among the first hkPrivScanMax entries of
// the object whose ref is in R12, whose flags masked by mask are want, and reaches found with its
// offset in R10; with none among them it goes to absent. It clobbers AX, CX, R8, R12 and R13.
#define PROPSCAN(mask, want, absent) \
count: \
	MOVL const_hkObjCount(SI)(R12*1), R13; \
	TESTL R13, R13; \
	JEQ  absent; \
	CMPL R13, $const_hkPrivScanMax; \
	JLS  counted; \
	MOVL $const_hkPrivScanMax, R13; \
counted: \
	MOVL const_hkCellSize(SI)(R12*1), AX; \
	LEAQ (const_hkEntriesStart+const_hkDirectProps*const_hkPropEntry)(R12), CX; \
	CMPL AX, $const_hkObjTotal; \
	JEQ  scan; \
	LEAQ (const_hkEntriesStart+const_hkFnDirect*const_hkPropEntry)(R12), CX; \
	CMPL AX, $const_hkFnObjTotal; \
	JEQ  scan; \
	LEAQ (R12)(AX*1), CX; \
scan: \
	LEAQ const_hkEntriesStart(R12), R10; \
	MOVL $const_hkObjNext, R8; \
entry: \
	LEAQ const_hkPropEntry(R10), AX; \
	CMPQ AX, CX; \
	JHI  nextblock; \
	CMPL (SI)(R10*1), BX; \
	JNE  skip; \
	MOVL 4(SI)(R10*1), AX; \
	ANDL $mask, AX; \
	CMPL AX, $want; \
	JEQ  found; \
skip: \
	ADDQ $const_hkPropEntry, R10; \
	DECL R13; \
	JNE  entry; \
	JMP  absent; \
nextblock: \
	LEAQ (R12)(R8*1), AX; \
	MOVL (SI)(AX*1), R12; \
	TESTL R12, R12; \
	JEQ  absent; \
	LEAQ const_hkExtEntries(R12), R10; \
	LEAQ (const_hkExtEntries+const_hkExtProps*const_hkPropEntry)(R12), CX; \
	MOVL $const_hkExtNext, R8; \
	JMP  entry

// PRIVSCAN finds the own private element keyed by the string in the slot at displacement R9 of the
// object or function in the slot at R8 whose flags masked by mask are private (privateEntry's for
// hkPropHidden) by a walk of at most hkPrivScanMax entries, and reaches found with the entry's
// offset in R10; with none among them it goes to absent, and anything else hands off. It clobbers
// AX, BX, CX, R8, R12 and R13.
#define PRIVSCAN(mask, absent) \
	MOVQ (DI)(R8*1), AX; \
	CMPQ AX, $const_hkKindObject; \
	JEQ  obj; \
	CMPQ AX, $const_hkKindFunction; \
	JNE  handoff; \
obj: \
	CMPQ (DI)(R9*1), $const_hkKindString; \
	JNE  handoff; \
	MOVL 8(DI)(R9*1), BX; \
	MOVL 8(DI)(R8*1), R12; \
	PROPSCAN(mask, const_hkPropPrivate, absent)

// handGetPrivate: OpGetPrivate, R[a] = R[b].#k for the private key string in R[c]: the value in the
// box of R[b]'s own private data element keyed k (privateEntry), found by a walk of its first
// hkPrivScanMax entries. An absent element (the TypeError), one past them and anything else hand off.
TEXT ·handGetPrivate(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVQ R10, X0
	PRIVSCAN(const_hkPropHidden, handoff)
found:
	CMPQ const_hkPropValue(SI)(R10*1), $const_hkKindBox
	JNE  handoff
	MOVL (const_hkPropValue+8)(SI)(R10*1), AX
	MOVOU const_hkBody(SI)(AX*1), X1
	MOVQ X0, R10
	MOVOU X1, (DI)(R10*1)
	JMP  R11
handoff:
	HANDOFF

// handSetPrivate: OpSetPrivate, R[a].#k = R[c] for the private key string in R[b], into the box of
// R[a]'s own private data element keyed k, as handGetPrivate finds it; a store the box's barrier
// needs (STOREBOX) and anything handGetPrivate hands off hand off.
TEXT ·handSetPrivate(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVQ R9, X0
	MOVQ R8, R9
	MOVQ R10, R8
	PRIVSCAN(const_hkPropHidden, handoff)
found:
	CMPQ const_hkPropValue(SI)(R10*1), $const_hkKindBox
	JNE  handoff
	MOVL (const_hkPropValue+8)(SI)(R10*1), AX
	MOVQ X0, R8
	STOREBOX

// handAddPrivate: OpAddPrivate, R[a].#k = R[c] installed as R[a]'s new private element for the
// private key string in R[b] (addPrivate): the entry {k, private | writable, a new box holding R[c]}
// appended as handDefineProp appends one, to the objects it takes that have no hash index. An
// element of the key already there (privateAddGuard's TypeError) and everything else hand off.
TEXT ·handAddPrivate(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	CMPQ (DI)(R10*1), $const_hkKindObject
	JNE  handoff
	MOVQ (DI)(R8*1), AX
	CMPQ AX, $const_hkKindString
	JEQ  keykind
	CMPQ AX, $const_hkKindSymbol
	JNE  handoff
keykind:
	MOVQ 8(DI)(R10*1), AX
	CMPL const_hkObjInt(SI)(AX*1), $0
	JNE  handoff
	TESTL $(const_hkDefineFlags|const_hkChainLink), const_hkObjFlags(SI)(AX*1)
	JNE  handoff
	MOVL 8(DI)(R8*1), R8
	MOVL const_hkObjNext(SI)(AX*1), CX
	TESTL CX, CX
	JEQ  hashless
	CMPL const_hkExtHash(SI)(CX*1), $0
	JNE  handoff
hashless:
	MOVL const_hkObjCount(SI)(AX*1), CX
	CMPQ CX, $const_hkAppendMax
	JCC  handoff
	MOVQ CX, X0
	SHAPESTEP(AX, R8, CX, BX, R12, R13, R10, const_hkPrivAttrs, const_hkPrivAttrsHi, const_hkPrivEdge, handoff)
	// R12: the direct block's capacity, from the cell's size.
	MOVL const_hkCellSize(SI)(AX*1), R12
	CMPL R12, $const_hkObjTotal
	JNE  sized
	MOVL $const_hkDirectProps, R12
	JMP  scan
sized:
	SUBL $const_hkEntriesStart, R12
	MOVL $0xAAAAAAAB, R13
	IMULQ R13, R12
	SHRQ $36, R12
scan:
	// No entry of the key, as handDefineProp finds none.
	CMPL const_hkObjShape(SI)(AX*1), $0
	JEQ  scanned
	CMPQ const_hkScratch2(SI), $0
	JNE  place
scanned:
	MOVQ AX, R10
	LEAQ const_hkEntriesStart(AX), BX
	MOVQ R12, R13
	TESTQ CX, CX
	JEQ  place
block:
	CMPQ R13, CX
	CMOVQHI CX, R13
	SUBQ R13, CX
entry:
	CMPL (SI)(BX*1), R8
	JEQ  handoff
	ADDQ $const_hkPropEntry, BX
	DECQ R13
	JNE  entry
	TESTQ CX, CX
	JEQ  place
	CMPQ R10, AX
	JNE  extnext
	MOVL const_hkObjNext(SI)(R10*1), R10
	JMP  linked
extnext:
	MOVL const_hkExtNext(SI)(R10*1), R10
linked:
	TESTL R10, R10
	JEQ  handoff
	LEAQ const_hkExtEntries(R10), BX
	MOVL $const_hkExtProps, R13
	JMP  block
place:
	// X3: a new box holding R[c], bumped from the allocation buffer.
rebump2:
	MOVQ const_hkHeapNext(SI), BX
	LEAQ const_hkBoxTotal(BX), R13
	CMPQ R13, const_hkHeapLimit(SI)
	JHI  refill2
	MOVQ R13, const_hkHeapNext(SI)
	MOVQ $const_hkBoxHeader, R13
	MOVQ R13, (SI)(BX*1)
	MOVOU (DI)(R9*1), X1
	MOVOU X1, const_hkBody(SI)(BX*1)
	MOVQ BX, X3
	// BX: where the entry goes.
	MOVQ X0, CX
	CMPQ CX, R12
	JCC  ext
	REMEMBER(AX, R10, handoff)
direct:
	MOVQ AX, R10
	IMUL3Q $const_hkPropEntry, CX, BX
	ADDQ AX, BX
	ADDQ $const_hkEntriesStart, BX
	JMP  write
ext:
	// The entry's extension cell: block (count-capacity)/ExtProps of the chain (R12), slot the rest
	// (R13); R10 walks the chain, BX the word naming the next cell.
	TESTB $const_hkOld, const_hkGCFlags(SI)(AX*1)
	JNE  handoff
	MOVQ CX, R13
	SUBQ R12, R13
	MOVQ R13, R12
	SHRQ $3, R12
	ANDQ $7, R13
	MOVQ AX, R10
hop:
	CMPQ R10, AX
	JNE  hopext
	LEAQ const_hkObjNext(R10), BX
	JMP  hopread
hopext:
	LEAQ const_hkExtNext(R10), BX
hopread:
	MOVL (SI)(BX*1), CX
	TESTL CX, CX
	JNE  hoplinked
	// The chain ends here: only a new block's first slot opens a cell.
	TESTQ R12, R12
	JNE  handoff
	TESTQ R13, R13
	JNE  handoff
rebump:
	MOVQ const_hkHeapNext(SI), CX
	LEAQ const_hkExtTotal(CX), R10
	CMPQ R10, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ R10, const_hkHeapNext(SI)
	MOVQ $const_hkExtHeader, R10
	MOVQ R10, (SI)(CX*1)
	LEAQ 8(CX), R10
	MOVL $(const_hkExtTotal/8-1), R12
zero:
	MOVQ $0, (SI)(R10*1)
	ADDQ $8, R10
	DECQ R12
	JNE  zero
	MOVL CX, (SI)(BX*1)
hoplinked:
	MOVQ CX, R10
	DECQ R12
	JGE  hop
	IMUL3Q $const_hkPropEntry, R13, BX
	ADDQ R10, BX
	ADDQ $const_hkExtEntries, BX
write:
	MOVL R8, (SI)(BX*1)
	MOVL $const_hkPrivFlags, 4(SI)(BX*1)
	MOVQ $const_hkKindBox, const_hkPropValue(SI)(BX*1)
	MOVQ X3, CX
	MOVQ CX, (const_hkPropValue+8)(SI)(BX*1)
	INCL const_hkObjCount(SI)(AX*1)
	MOVL const_hkScratch2(SI), CX
	MOVL CX, const_hkObjShape(SI)(AX*1)
	JMP  R11
refill:
	REFILL(rebump)
	JMP  handoff
refill2:
	REFILL(rebump2)
handoff:
	HANDOFF

// handHasPrivate: OpHasPrivate and OpHasPrivateMethod, R[a] = #k in R[b] for the private key string
// in R[c]: whether the object or function R[b] has an own private element keyed k, found by a walk of
// all its entries. A field's entry holds a box as every private element's does, so finding the entry
// answers privateEntry as it answers privateMethod. A primitive (the TypeError), more than
// hkPrivScanMax entries and anything else hand off.
TEXT ·handHasPrivate(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVQ R10, X0
	MOVQ R8, X2
	PRIVSCAN(const_hkPropHidden, absent)
found:
	MOVL $1, AX
	JMP  answer
absent:
	MOVQ X2, R8
	MOVL 8(DI)(R8*1), R12
	CMPL const_hkObjCount(SI)(R12*1), $const_hkPrivScanMax
	JHI  handoff
no:
	XORL AX, AX
answer:
	MOVQ X0, R10
	MOVQ $const_hkKindBool, (DI)(R10*1)
	MOVQ AX, 8(DI)(R10*1)
	JMP  R11
handoff:
	HANDOFF

// handInternKey: hand_arm64.s's, the kernel to enter again in AX, the key's slot at displacement R8, and
// R13 (handIn's function-meta cell) kept.
TEXT ·handInternKey(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ AX, X0
	MOVQ CX, X1
	MOVQ R8, X5
	MOVL 8(DI)(R8*1), BX
	CMPB (SI)(BX*1), $const_hkTagString
	JEQ  flat
	CMPB (SI)(BX*1), $const_hkTagConsString
	JNE  handoff
	CMPL const_hkConsRight(SI)(BX*1), $0
	JNE  handoff
	MOVL const_hkConsLeft(SI)(BX*1), BX
	CMPB (SI)(BX*1), $const_hkTagString
	JNE  handoff
flat:
	TESTW $const_hkStrInterned, const_hkStrAux(SI)(BX*1)
	JNE  resolved
	// The intern table probed as handGetIndex's intern does: R10 the table, AX the hash, R9 the
	// bucket, R12 the probes left; X2-X4 keep those three over a compare.
	MOVL const_hkInternHash(SI), R10
	TESTL R10, R10
	JEQ  handoff
	MOVL const_hkBody(SI)(BX*1), CX
	LEAQ const_hkStrBytes(SI)(BX*1), R8
	MOVL $const_hkFNVBasis, AX
ihash:
	TESTQ CX, CX
	JEQ  iprobe
	MOVBLZX (R8), R9
	XORL R9, AX
	IMUL3L $const_hkFNVPrime, AX, AX
	INCQ R8
	DECQ CX
	JMP  ihash
iprobe:
	MOVL const_hkIHCap(SI)(R10*1), R12
	LEAL -1(R12), R9
	ANDL AX, R9
ibucket:
	TESTL R12, R12
	JEQ  handoff
	LEAQ const_hkIHBuckets(R10)(R9*8), R8
	MOVL 4(SI)(R8*1), CX
	TESTL CX, CX
	JEQ  handoff
	CMPL (SI)(R8*1), AX
	JNE  inext
	MOVL const_hkBody(SI)(CX*1), R8
	CMPL R8, const_hkBody(SI)(BX*1)
	JNE  inext
	MOVQ AX, X2
	MOVQ R9, X3
	MOVQ R12, X4
	LEAQ const_hkStrBytes(SI)(CX*1), AX
	LEAQ const_hkStrBytes(SI)(BX*1), R9
icmp:
	TESTQ R8, R8
	JEQ  ifound
	MOVBLZX (AX), R12
	CMPB R12, (R9)
	JNE  imiss
	INCQ AX
	INCQ R9
	DECQ R8
	JMP  icmp
imiss:
	MOVQ X2, AX
	MOVQ X3, R9
	MOVQ X4, R12
inext:
	INCL R9
	MOVL const_hkIHCap(SI)(R10*1), R8
	DECL R8
	ANDL R8, R9
	DECL R12
	JMP  ibucket
ifound:
	MOVL CX, BX
	TESTW $const_hkStrInterned, const_hkStrAux(SI)(BX*1)
	JEQ  handoff
resolved:
	MOVQ X1, CX
	MOVQ X5, R8
	MOVL BX, 8(DI)(R8*1)
	MOVQ X0, AX
	JMP  AX
handoff:
	HANDOFF

// handDeleteIndex: R[a] = delete R[b][R[c]] for a plain object b (no internal cell, no property index,
// no watched, chain-link, scope, non-extensible or module-namespace flag) and an interned name that is
// not a canonical numeric string, or a public symbol: true when it has no such own property; else its
// entry, when configurable, shifted out as heap.Heap.RemoveEntry shifts it, the later entries one
// down across the object's cell and its extension cells (the shape returns to its parent for the last
// entry and is dropped for any other, the summary of the names is forgotten), into an object and
// cells young or already remembered. A non-configurable property, an exotic or hashed object and
// every other receiver or key hand off.
TEXT ·handDeleteIndex(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	// Selector 1 is OpDeleteProp's: the key the name constant c, R9 its offset from the window.
	BTQ  $48, CX
	JCC  keyed
	ADDQ DX, R9
	SUBQ DI, R9
keyed:
	CMPQ (DI)(R8*1), $const_hkKindObject
	JNE  handoff
	MOVQ (DI)(R9*1), AX
	CMPQ AX, $const_hkKindSymbol
	JEQ  symbol
	CMPQ AX, $const_hkKindString
	JNE  handoff
	MOVL 8(DI)(R9*1), BX
	CMPB (SI)(BX*1), $const_hkTagString
	JNE  internkey
	MOVWLZX const_hkStrAux(SI)(BX*1), AX
	TESTL $const_hkStrInterned, AX
	JEQ  internkey
	TESTL $const_hkStrCanonNumeric, AX
	JNE  handoff
	JMP  object
internkey:
	BTQ  $48, CX
	JCS  handoff
	MOVQ R9, R8
	LEAQ ·handDeleteIndex(SB), AX
	JMP  ·handInternKey(SB)
symbol:
	MOVL 8(DI)(R9*1), BX
	TESTW $const_hkSymPrivate, const_hkStrAux(SI)(BX*1)
	JNE  handoff
object:
	// R12: the object; CX the entry, R8 the entries left in its block, R13 in all, R9 the block's cell.
	MOVL 8(DI)(R8*1), R12
	TESTL $(const_hkDefineFlags|const_hkChainLink|const_hkObjNamespace), const_hkObjFlags(SI)(R12*1)
	JNE  handoff
	CMPL const_hkObjInt(SI)(R12*1), $0
	JNE  handoff
	MOVL const_hkObjNext(SI)(R12*1), AX
	TESTL AX, AX
	JEQ  direct
	CMPL const_hkExtHash(SI)(AX*1), $0
	JNE  handoff
direct:
	MOVL const_hkObjCount(SI)(R12*1), R13
	MOVL const_hkCellSize(SI)(R12*1), R8
	SUBQ $const_hkEntriesStart, R8
	MOVL $0xAAAAAAAB, AX
	IMULQ AX, R8
	SHRQ $36, R8
	LEAQ const_hkEntriesStart(R12), CX
	MOVQ R12, R9
scan:
	TESTL R13, R13
	JEQ  absent
	TESTL R8, R8
	JNE  probe
	CMPQ R9, R12
	JEQ  scanobj
	MOVL const_hkExtNext(SI)(R9*1), R9
	JMP  scanext
scanobj:
	MOVL const_hkObjNext(SI)(R9*1), R9
scanext:
	TESTL R9, R9
	JEQ  handoff
	LEAQ const_hkExtEntries(R9), CX
	MOVL $const_hkExtProps, R8
probe:
	CMPL (SI)(CX*1), BX
	JNE  next
	TESTL $const_hkPropHidden, 4(SI)(CX*1)
	JEQ  found
next:
	ADDQ $const_hkPropEntry, CX
	DECL R8
	DECL R13
	JMP  scan
absent:
	MOVQ $const_hkKindBool, (DI)(R10*1)
	MOVQ $1, 8(DI)(R10*1)
	JMP  R11
found:
	// The object and every cell from the entry's block on take the shift's writes: each young or
	// already remembered.
	TESTL $const_hkPropConfigurable, 4(SI)(CX*1)
	JEQ  handoff
	TESTB $const_hkOld, const_hkGCFlags(SI)(R12*1)
	JEQ  young
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(R12*1)
	JEQ  handoff
young:
	MOVQ R9, AX
gated:
	TESTB $const_hkOld, const_hkGCFlags(SI)(AX*1)
	JEQ  gatednext
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(AX*1)
	JEQ  handoff
gatednext:
	CMPQ AX, R12
	JEQ  gatedobj
	MOVL const_hkExtNext(SI)(AX*1), AX
	JMP  gatedlink
gatedobj:
	MOVL const_hkObjNext(SI)(AX*1), AX
gatedlink:
	TESTL AX, AX
	JNE  gated
	MOVL const_hkObjShape(SI)(R12*1), AX
	TESTL AX, AX
	JEQ  shift
	CMPL R13, $1
	JNE  demote
	MOVL const_hkShapeParent(SI)(AX*1), AX
	JMP  setshape
demote:
	XORL AX, AX
setshape:
	MOVL AX, const_hkObjShape(SI)(R12*1)
shift:
	// Each later entry one down, from the next block's first into this block's last.
	CMPL R13, $1
	JEQ  clear
	CMPL R8, $1
	JNE  sameblock
	CMPQ R9, R12
	JEQ  shiftobj
	MOVL const_hkExtNext(SI)(R9*1), R9
	JMP  shiftext
shiftobj:
	MOVL const_hkObjNext(SI)(R9*1), R9
shiftext:
	LEAQ const_hkExtEntries(R9), AX
	MOVL $(const_hkExtProps+1), R8
	JMP  move
sameblock:
	LEAQ const_hkPropEntry(CX), AX
move:
	MOVQ (SI)(AX*1), BX
	MOVQ BX, (SI)(CX*1)
	MOVOU const_hkPropValue(SI)(AX*1), X0
	MOVOU X0, const_hkPropValue(SI)(CX*1)
	MOVQ AX, CX
	DECL R8
	DECL R13
	JMP  shift
clear:
	MOVQ $0, (SI)(CX*1)
	PXOR X0, X0
	MOVOU X0, const_hkPropValue(SI)(CX*1)
	DECL const_hkObjCount(SI)(R12*1)
	ANDL $const_hkNamesKeep, const_hkObjFlags(SI)(R12*1)
	MOVQ $const_hkKindBool, (DI)(R10*1)
	MOVQ $1, 8(DI)(R10*1)
	JMP  R11
handoff:
	HANDOFF

// handPrivSymGet: handGetIndex's read of a private symbol, as privateSymGet reads it: the value in the
// box of the object's or function's own private element keyed by the symbol, found by a walk of its
// first hkPrivScanMax entries, undefined when it has none and no more entries than that. The chain, an
// accessor and a proxy's trap are never asked.
TEXT ·handPrivSymGet(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVQ R10, X0
	MOVQ R8, X2
	MOVL 8(DI)(R9*1), BX
	MOVL 8(DI)(R8*1), R12
	PROPSCAN(const_hkPropHidden, const_hkPropPrivate, absent)
found:
	CMPQ const_hkPropValue(SI)(R10*1), $const_hkKindBox
	JNE  handoff
	MOVL (const_hkPropValue+8)(SI)(R10*1), AX
	MOVOU const_hkBody(SI)(AX*1), X1
	MOVQ X0, R10
	MOVOU X1, (DI)(R10*1)
	JMP  R11
absent:
	MOVQ X2, R8
	MOVL 8(DI)(R8*1), R12
	CMPL const_hkObjCount(SI)(R12*1), $const_hkPrivScanMax
	JHI  handoff
	MOVQ X0, R10
	MOVQ $const_hkKindUndef, (DI)(R10*1)
	MOVQ $0, 8(DI)(R10*1)
	JMP  R11
handoff:
	HANDOFF

// handPrivSymSet: handSetIndex's write of a private symbol, as privateSymSet writes it, to an object:
// into the box of its own writable private data element, as handSetPrivate stores into one; with none
// among its first hkPrivScanMax entries and no more than that, handAddPrivate's append, whose element
// is a private symbol's added one too. A read-only or accessor element hands off, and so does an add
// to a non-extensible object, which handAddPrivate refuses.
TEXT ·handPrivSymSet(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	CMPQ (DI)(R10*1), $const_hkKindObject
	JNE  handoff
	MOVQ CX, X1
	MOVQ R9, X0
	MOVQ R10, X2
	MOVL 8(DI)(R8*1), BX
	MOVL 8(DI)(R10*1), R12
	PROPSCAN(const_hkPropHidden, const_hkPropPrivate, absent)
found:
	CMPQ const_hkPropValue(SI)(R10*1), $const_hkKindBox
	JNE  handoff
	TESTL $const_hkPropWritable, 4(SI)(R10*1)
	JEQ  handoff
	MOVL (const_hkPropValue+8)(SI)(R10*1), AX
	MOVQ X0, R8
	STOREBOX
absent:
	MOVQ X2, R10
	MOVL 8(DI)(R10*1), R12
	CMPL const_hkObjCount(SI)(R12*1), $const_hkPrivScanMax
	JHI  handoff
	MOVQ X1, CX
	JMP  ·handAddPrivate(SB)

// handPrivSymHas: handIn's test of a private symbol, as privateSymHas tests it, of an object or
// function: whether it has an own private element keyed by the symbol, found as handPrivSymGet finds
// it.
TEXT ·handPrivSymHas(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVQ R10, X0
	MOVQ R9, X2
	MOVL 8(DI)(R8*1), BX
	MOVL 8(DI)(R9*1), R12
	PROPSCAN(const_hkPropHidden, const_hkPropPrivate, absent)
found:
	MOVL $1, AX
	JMP  answer
absent:
	MOVQ X2, R9
	MOVL 8(DI)(R9*1), R12
	CMPL const_hkObjCount(SI)(R12*1), $const_hkPrivScanMax
	JHI  handoff
	XORL AX, AX
answer:
	MOVQ X0, R10
	MOVQ $const_hkKindBool, (DI)(R10*1)
	MOVQ AX, 8(DI)(R10*1)
	JMP  R11
handoff:
	HANDOFF

// handGetPrivateMethod: OpGetPrivateMethod, R[a] = R[b].#m for the private key string in R[c]
// (getPrivateMethod): the function of R[b]'s own private method keyed m, in the entry or its box, or
// what its private accessor's getter returns (handGetterCall), found as handGetPrivate finds an
// element. An absent member (the TypeError) and anything else hand off.
TEXT ·handGetPrivateMethod(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVQ R10, X0
	MOVQ CX, X1
	PRIVSCAN(const_hkPropHidden, handoff)
found:
	TESTL $const_hkPropAccessor, 4(SI)(R10*1)
	JNE  getter
	MOVOU const_hkPropValue(SI)(R10*1), X2
	CMPQ const_hkPropValue(SI)(R10*1), $const_hkKindBox
	JNE  answer
	MOVL (const_hkPropValue+8)(SI)(R10*1), AX
	MOVOU const_hkBody(SI)(AX*1), X2
answer:
	MOVQ X0, R10
	MOVOU X2, (DI)(R10*1)
	JMP  R11
getter:
	MOVQ R10, AX
	JMP  ·handGetterCall(SB)
handoff:
	HANDOFF

// handFieldGetter: the native builtin of a field-test getter (js.FastFieldTest) called as a function,
// which hands off to its Go function; handGetterCall runs the getter in handFieldGet.
TEXT ·handFieldGetter(SB), NOSPLIT|NOFRAME, $0-0
	HANDOFF

// handFieldGet: a property read's call of a field-test getter (js.FastFieldTest), AX the getter's
// function cell, CX the read's operands and R11 its return: R[a] is the Boolean
// (bits & data[2]) == data[3] && (bits & data[4]) != data[5], bits the Number in the internal field
// data[1] of the object that is the plain own property data[0] of R[b], an object whose first entry is
// its internal fields (the private entry named data's key); with a second property named at data[7],
// the test holds on that one's object too. Anything else Go makes in place (GETTERMISS); a global's
// read hands off.
TEXT ·handFieldGet(SB), NOSPLIT|NOFRAME, $0-0
	BTQ  $const_hkOpsGlobal, CX
	JCS  global
	MOVQ AX, const_hkScratch0(SI)
	MOVQ CX, X0
	MOVL const_hkFastData(SI)(AX*1), R9
	TESTL R9, R9
	JEQ  handoff
	MOVL const_hkObjInt(SI)(R9*1), R9
	TESTL R9, R9
	JEQ  handoff
	CMPB (SI)(R9*1), $const_hkTagElements
	JNE  handoff
	TESTB $const_hkElemStride8, const_hkElemFmt(SI)(R9*1)
	JNE  handoff
	CMPL const_hkElemLength(SI)(R9*1), $8
	JCS  handoff
	XORL AX, AX
	MOVQ AX, X2
	MOVL (const_hkElemCellBase+24)(SI)(R9*1), BX
pass:
	MOVQ X0, CX
	SHRQ $16, CX
	ANDQ $0xFFFF, CX
	SHLQ $4, CX
	CMPQ (DI)(CX*1), $const_hkKindObject
	JNE  handoff
	MOVL 8(DI)(CX*1), R12
	PROPSCAN(const_hkPropNotPlain, 0, handoff)
found:
	CMPQ const_hkPropValue(SI)(R10*1), $const_hkKindObject
	JNE  handoff
	MOVL (const_hkPropValue+8)(SI)(R10*1), AX
	MOVL (const_hkElemCellBase+8)(SI)(R9*1), BX
	SFIELDS(AX, BX, R10)
	// The state has the number of fields this pass's property is to have: data[7], or data[8] on the second.
	MOVQ X2, BX
	SHLQ $4, BX
	ADDQ R9, BX
	MOVL const_hkCtxLen(SI)(R10*1), AX
	CVTTSD2SQ (const_hkElemCellBase+120)(SI)(BX*1), BX
	CMPQ AX, BX
	JNE  handoff
	SDATA(40, CX)
	SFIELD(R10, CX, R12)
	CMPQ const_hkCtxSlots(SI)(R12*1), $const_hkKindNumber
	JNE  handoff
	CVTTSD2SQ (const_hkCtxSlots+8)(SI)(R12*1), R12
	SDATA(56, AX)
	SDATA(72, BX)
	MOVQ R12, R13
	ANDQ AX, R13
	CMPQ R13, BX
	JNE  no
	SDATA(88, AX)
	SDATA(104, BX)
	ANDQ AX, R12
	CMPQ R12, BX
	JEQ  no
	// The test holds on this state: with a second state's property named last in the data, it must
	// hold there too.
	MOVQ X2, AX
	TESTQ AX, AX
	JNE  yes
	CMPL const_hkElemLength(SI)(R9*1), $10
	JCS  yes
	MOVL (const_hkElemCellBase+152)(SI)(R9*1), BX
	MOVL $1, AX
	MOVQ AX, X2
	JMP  pass
yes:
	MOVL $1, R13
	JMP  answer
no:
	XORL R13, R13
answer:
	MOVQ X0, CX
	SLOTA
	MOVQ $const_hkKindBool, (DI)(R10*1)
	MOVQ R13, 8(DI)(R10*1)
	JMP  R11
handoff:
	GETTERMISS
global:
	HANDOFF

// handFieldRead: the native builtin of a cached-field getter (js.FastFieldRead) called as a function,
// which hands off to its Go function; handGetterCall runs the getter in handFieldReadGet.
TEXT ·handFieldRead(SB), NOSPLIT|NOFRAME, $0-0
	HANDOFF

// handFieldReadGet: a property read's call of a cached-field getter (js.FastFieldRead), AX the getter's
// function cell, CX the read's operands and R11 its return: R[a] is the internal field data[1] of R[b],
// an object whose first entry is its internal fields (the private entry named data's key), once the
// field is not undefined. Anything else Go makes in place (GETTERMISS); a global's read hands off.
TEXT ·handFieldReadGet(SB), NOSPLIT|NOFRAME, $0-0
	BTQ  $const_hkOpsGlobal, CX
	JCS  global
	MOVQ AX, const_hkScratch0(SI)
	MOVQ CX, X0
	MOVL const_hkFastData(SI)(AX*1), R9
	TESTL R9, R9
	JEQ  handoff
	MOVL const_hkObjInt(SI)(R9*1), R9
	TESTL R9, R9
	JEQ  handoff
	CMPB (SI)(R9*1), $const_hkTagElements
	JNE  handoff
	TESTB $const_hkElemStride8, const_hkElemFmt(SI)(R9*1)
	JNE  handoff
	CMPL const_hkElemLength(SI)(R9*1), $5
	JCS  handoff
	SHRQ $16, CX
	ANDQ $0xFFFF, CX
	SHLQ $4, CX
	CMPQ (DI)(CX*1), $const_hkKindObject
	JNE  handoff
	MOVL 8(DI)(CX*1), AX
	MOVL (const_hkElemCellBase+8)(SI)(R9*1), BX
	SFIELDS(AX, BX, R10)
	// The object has the data's number of fields and its brand in the data's brand field.
	SDATA(40, BX)
	MOVL const_hkCtxLen(SI)(R10*1), R13
	CMPQ R13, BX
	JNE  handoff
	SDATA(56, BX)
	SFIELD(R10, BX, R13)
	MOVQ (const_hkElemCellBase+64)(SI)(R9*1), AX
	CMPQ const_hkCtxSlots(SI)(R13*1), AX
	JNE  handoff
	MOVQ (const_hkElemCellBase+72)(SI)(R9*1), AX
	CMPQ (const_hkCtxSlots+8)(SI)(R13*1), AX
	JNE  handoff
	SDATA(24, CX)
	SFIELD(R10, CX, R12)
	CMPQ const_hkCtxSlots(SI)(R12*1), $const_hkKindUndef
	JEQ  handoff
	MOVOU const_hkCtxSlots(SI)(R12*1), X1
	MOVQ X0, CX
	SLOTA
	MOVOU X1, (DI)(R10*1)
	JMP  R11
handoff:
	GETTERMISS
global:
	HANDOFF

// handClosureUpvalBox: OpClosureUpvalBox, R[a] = the box of upvalue c of the JavaScript function in
// R[b]: the closure splice's guard has proven R[b] runs the function whose upvalue c it names, so a
// host or bound function, a function with no upvalues, an upvalue past the array's count (its
// header's Aux) and anything else hand off.
TEXT ·handClosureUpvalBox(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	CMPQ (DI)(R8*1), $const_hkKindFunction
	JNE  handoff
	MOVL 8(DI)(R8*1), AX
	MOVL const_hkObjInt(SI)(AX*1), AX
	TESTL AX, AX
	JEQ  handoff
	CMPB (SI)(AX*1), $const_hkTagFuncCell
	JNE  handoff
	CMPL const_hkFuncKind(SI)(AX*1), $const_hkFuncKindJS
	JNE  handoff
	MOVL const_hkFuncUpvals(SI)(AX*1), AX
	TESTL AX, AX
	JEQ  handoff
	MOVQ R9, BX
	SHRQ $4, BX
	CMPW BX, const_hkCellAux(SI)(AX*1)
	JAE  handoff
	SHRQ $2, R9
	ADDQ R9, AX
	MOVL const_hkBody(SI)(AX*1), AX
	MOVQ $const_hkKindBox, (DI)(R10*1)
	MOVQ AX, 8(DI)(R10*1)
	JMP  R11
handoff:
	HANDOFF

// handListAppend: list.append(x) of one argument on a Python list (KList) with room in its elements
// cell, as the PyListAppend template appends: the element counted one reference more, over the
// uncounted hole past the end, and the length one more; the answer is None. A full list (it grows into
// a new cell), an old elements cell (Go stores into it through mem.Barrier), a dead object (which
// counting would revive), another count of arguments and any other receiver hand off.
TEXT ·handListAppend(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, AX
	SHRQ $32, AX
	CMPW AX, $1
	JNE  handoff
	CMPQ (DI)(R8*1), $const_hkPyKList
	JNE  handoff
	MOVL 8(DI)(R8*1), BX
	MOVL const_hkObjInt(SI)(BX*1), R9
	MOVL const_hkElemLength(SI)(R9*1), R10
	CMPL R10, const_hkElemCap(SI)(R9*1)
	JAE  handoff
	TESTB $const_hkOld, const_hkGCFlags(SI)(R9*1)
	JNE  handoff
	SHLQ $4, R10
	LEAQ const_hkElemSlots(SI)(R9*1), AX
	ADDQ AX, R10
	MOVQ (R10), AX
	CMPQ AX, $63
	JHI  handoff
	MOVQ $const_hkPyUncounted, BX
	BTQ  AX, BX
	JCC  handoff
	MOVQ 32(DI)(R8*1), R12
	MOVQ 40(DI)(R8*1), R13
	TESTQ R13, R13
	JEQ  store
	CMPQ R12, $63
	JHI  high
	MOVQ $const_hkPyCountedLow, BX
	BTQ  R12, BX
	JCC  store
	JMP  counted
high:
	LEAQ -0x80(R12), AX
	CMPQ AX, $63
	JHI  store
	MOVQ $const_hkPyCountedHigh, BX
	BTQ  AX, BX
	JCC  store
counted:
	MOVQ -const_hkCellPrefix(SI)(R13*1), AX
	TESTQ $const_hkPyRCImmortalDead, AX
	JNE  special
	ADDQ $const_hkPyRCOne, AX
	MOVQ AX, -const_hkCellPrefix(SI)(R13*1)
	JMP  store
special:
	TESTQ $const_hkPyRCImmortal, AX
	JEQ  handoff
store:
	MOVQ R12, (R10)
	MOVQ R13, 8(R10)
	MOVL const_hkElemLength(SI)(R9*1), AX
	INCL AX
	MOVL AX, const_hkElemLength(SI)(R9*1)
	OUTSLOT(AX)
	MOVQ $const_hkPyKNone, (AX)
	MOVQ $0, 8(AX)
	JMP  R11
handoff:
	HANDOFF

// handSetProtoObj: OpSetProtoObj of an object literal's `__proto__: R[b]`, R[a] the literal's plain
// object, which no code has seen: its prototype word R[b] for an object or a function, 0 for null,
// left for anything else, as opSetProtoObj does with no cache to retire; a new prototype demotes a
// shaped object (heap.ShapeDemote). A chain link hands off.
TEXT ·handSetProtoObj(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	CMPQ (DI)(R10*1), $const_hkKindObject
	JNE  handoff
	MOVL 8(DI)(R10*1), AX
	CMPL const_hkObjInt(SI)(AX*1), $0
	JNE  handoff
	TESTL $const_hkChainLink, const_hkObjFlags(SI)(AX*1)
	JNE  handoff
	MOVQ (DI)(R8*1), BX
	CMPQ BX, $const_hkKindObject
	JEQ  proto
	CMPQ BX, $const_hkKindFunction
	JEQ  proto
	CMPQ BX, $const_hkKindNull
	JNE  done
	MOVL $0, const_hkObjProto(SI)(AX*1)
	MOVL $0, const_hkObjShape(SI)(AX*1)
	JMP  R11
proto:
	REMEMBER(AX, BX, handoff)
	MOVL 8(DI)(R8*1), BX
	MOVL BX, const_hkObjProto(SI)(AX*1)
	MOVL $0, const_hkObjShape(SI)(AX*1)
done:
	JMP  R11
handoff:
	HANDOFF

// handAppendElem: OpAppendElem, R[b] appended to the array literal R[a]: handAppend.
TEXT ·handAppendElem(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	CMPQ (DI)(R10*1), $const_hkKindObject
	JNE  handoff
	MOVL 8(DI)(R10*1), BX
	MOVOU (DI)(R8*1), X0
	MOVQ (DI)(R8*1), R12
	JMP  ·handAppend(SB)
handoff:
	HANDOFF

// handObjSpread: OpSpread, CopyDataProperties of R[b] into the plain object R[a] a literal or an object
// rest is making, less the excluded keys R[c-1] when c is not 0 (hand_arm64.s's handObjSpread).
TEXT ·handObjSpread(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVQ (DI)(R8*1), AX
	CMPQ AX, $const_hkKindObject
	JEQ  object
	CMPQ AX, $const_hkKindString
	JEQ  handoff
	CMPQ AX, $const_hkKindNull
	JLS  done
	CMPQ AX, $const_hkKindSymbol
	JEQ  done
	CMPQ AX, $const_hkKindBigInt
	JEQ  done
	CMPQ AX, $const_hkKindSmi
	JEQ  done
	JMP  handoff
object:
	// A plain source with no entries copies nothing, whatever the target.
	MOVL 8(DI)(R8*1), AX
	CMPL const_hkObjInt(SI)(AX*1), $0
	JNE  target
	CMPL const_hkObjCount(SI)(AX*1), $0
	JNE  target
	TESTL $(const_hkObjBoxedProps|const_hkObjNamespace), const_hkObjFlags(SI)(AX*1)
	JEQ  done
target:
	// BX: the target, young and plain; R10 its entry count, then the count the copy leaves.
	CMPQ (DI)(R10*1), $const_hkKindObject
	JNE  handoff
	MOVL 8(DI)(R10*1), BX
	TESTB $const_hkOld, const_hkGCFlags(SI)(BX*1)
	JNE  handoff
	MOVL const_hkObjCount(SI)(BX*1), R10
	CMPQ R10, $const_hkDirectProps
	JHI  handoff
	CMPL const_hkObjNext(SI)(BX*1), $0
	JNE  handoff
	CMPL const_hkObjInt(SI)(BX*1), $0
	JNE  handoff
	// A shaped target takes a shape step for each entry the copy appends; one whose entries hold
	// shared slots, which a merge would write over, is Go's.
	MOVL const_hkObjShape(SI)(BX*1), AX
	TESTL AX, AX
	JEQ  unshaped
	TESTL $const_hkShapeHasShared, const_hkShapeFlags(SI)(AX*1)
	JNE  handoff
unshaped:
	TESTL $const_hkDefineFlags, const_hkObjFlags(SI)(BX*1)
	JNE  handoff
	CMPL const_hkCellSize(SI)(BX*1), $const_hkObjTotal
	JNE  handoff
	// R12: the source, plain; R13 its entry count.
	MOVL 8(DI)(R8*1), R12
	CMPL const_hkObjInt(SI)(R12*1), $0
	JNE  handoff
	TESTL $(const_hkObjBoxedProps|const_hkObjNamespace), const_hkObjFlags(SI)(R12*1)
	JNE  handoff
	MOVL const_hkObjCount(SI)(R12*1), R13
	// The excluded keys' slots, from hkScratch0 to hkScratch1, each an interned name.
	MOVQ $0, const_hkScratch0(SI)
	MOVQ $0, const_hkScratch1(SI)
	TESTQ R9, R9
	JEQ  excluded
	CMPQ -16(DI)(R9*1), $const_hkKindObject
	JNE  handoff
	MOVL -8(DI)(R9*1), AX
	MOVL const_hkObjInt(SI)(AX*1), AX
	TESTL AX, AX
	JEQ  handoff
	CMPB (SI)(AX*1), $const_hkTagElements
	JNE  handoff
	TESTB $const_hkElemStride8, const_hkElemFmt(SI)(AX*1)
	JNE  handoff
	MOVL const_hkElemLength(SI)(AX*1), R9
	SHLQ $4, R9
	LEAQ const_hkElemSlots(AX), AX
	ADDQ AX, R9
	MOVQ AX, const_hkScratch0(SI)
	MOVQ R9, const_hkScratch1(SI)
xkey:
	CMPQ AX, R9
	JEQ  excluded
	CMPQ (SI)(AX*1), $const_hkKindString
	JNE  handoff
	MOVL 8(SI)(AX*1), CX
	CMPB (SI)(CX*1), $const_hkTagString
	JNE  handoff
	TESTW $const_hkStrInterned, const_hkStrAux(SI)(CX*1)
	JEQ  handoff
	ADDQ $16, AX
	JMP  xkey
excluded:
	// CX: the end of the target's entries. The source's entries are walked block by block: R8 the
	// entry, R9 the entries left in its block, R13 in all, hkScratch2 the word that links the next.
	LEAQ (R10)(R10*2), CX
	SHLQ $3, CX
	LEAQ const_hkEntriesStart(BX)(CX*1), CX
	MOVQ R12, X1
	MOVL const_hkCellSize(SI)(R12*1), R9
	SUBQ $const_hkEntriesStart, R9
	MOVL $0xAAAAAAAB, AX
	IMULQ AX, R9
	SHRQ $36, R9
	LEAQ const_hkObjNext(R12), AX
	MOVQ AX, const_hkScratch2(SI)
	LEAQ const_hkEntriesStart(R12), R8
	CMPQ R13, R9
	CMOVQCS R13, R9
vet:
	TESTQ R9, R9
	JNE  ventry
	TESTQ R13, R13
	JEQ  room
	MOVQ const_hkScratch2(SI), AX
	MOVL (SI)(AX*1), AX
	TESTL AX, AX
	JEQ  handoff
	LEAQ const_hkExtEntries(AX), R8
	LEAQ const_hkExtNext(AX), AX
	MOVQ AX, const_hkScratch2(SI)
	MOVQ $const_hkExtProps, R9
	CMPQ R13, R9
	CMOVQCS R13, R9
	JMP  vet
ventry:
	MOVL 4(SI)(R8*1), AX
	TESTL $const_hkPropHidden, AX
	JNE  vnext
	TESTL $const_hkPropAccessor, AX
	JNE  handoff
	CMPQ const_hkPropValue(SI)(R8*1), $const_hkKindBox
	JEQ  handoff
	MOVL (SI)(R8*1), AX
	CMPB (SI)(AX*1), $const_hkTagString
	JNE  handoff
	TESTW $const_hkStrCanonNumeric, const_hkStrAux(SI)(AX*1)
	JNE  handoff
	MOVQ const_hkScratch0(SI), R12
vexcl:
	CMPQ R12, const_hkScratch1(SI)
	JEQ  vkept
	CMPL 8(SI)(R12*1), AX
	JEQ  vnext
	ADDQ $16, R12
	JMP  vexcl
vkept:
	TESTL $const_hkPropEnumerable, 4(SI)(R8*1)
	JEQ  vnext
	LEAQ const_hkEntriesStart(BX), R12
vscan:
	CMPQ R12, CX
	JEQ  vnew
	CMPL (SI)(R12*1), AX
	JEQ  vhit
	ADDQ $const_hkPropEntry, R12
	JMP  vscan
vhit:
	CMPL 4(SI)(R12*1), $const_hkPropDefaultData
	JNE  handoff
	JMP  vnext
vnew:
	INCQ R10
vnext:
	ADDQ $const_hkPropEntry, R8
	DECQ R9
	DECQ R13
	JMP  vet
room:
	// Past the direct block the entries go in extension cells born here, linked in a row; past
	// hkAppendMax the hash index is the bytecode tier's to make.
	CMPQ R10, $const_hkAppendMax
	JHI  handoff
	MOVQ R10, AX
	SUBQ $const_hkDirectProps, AX
	JLS  copy
	ADDQ $7, AX
	SHRQ $3, AX
	IMUL3Q $const_hkExtTotal, AX, R9
rebump:
	MOVQ const_hkHeapNext(SI), R12
	ADDQ R12, R9
	CMPQ R9, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ R9, const_hkHeapNext(SI)
	MOVL R12, const_hkObjNext(SI)(BX*1)
cell:
	MOVQ $const_hkExtHeader, R9
	MOVQ R9, (SI)(R12*1)
	MOVQ $(const_hkExtTotal/8-1), R9
	LEAQ 8(R12), R8
czero:
	MOVQ $0, (SI)(R8*1)
	ADDQ $8, R8
	DECQ R9
	JNE  czero
	DECQ AX
	JEQ  copy
	LEAQ const_hkExtTotal(R12), R9
	MOVL R9, const_hkExtNext(SI)(R12*1)
	MOVQ R9, R12
	JMP  cell
copy:
	// The source walked again; R10 the target's count as the entries land.
	MOVQ X1, R12
	MOVL const_hkObjCount(SI)(R12*1), R13
	MOVL const_hkCellSize(SI)(R12*1), R9
	SUBQ $const_hkEntriesStart, R9
	MOVL $0xAAAAAAAB, AX
	IMULQ AX, R9
	SHRQ $36, R9
	LEAQ const_hkObjNext(R12), AX
	MOVQ AX, const_hkScratch2(SI)
	LEAQ const_hkEntriesStart(R12), R8
	CMPQ R13, R9
	CMOVQCS R13, R9
	MOVL const_hkObjCount(SI)(BX*1), R10
	// X1: the target's shape as the entries land, 0 for none.
	MOVL const_hkObjShape(SI)(BX*1), AX
	MOVQ AX, X1
centry:
	TESTQ R9, R9
	JNE  cent
	TESTQ R13, R13
	JEQ  counted
	MOVQ const_hkScratch2(SI), AX
	MOVL (SI)(AX*1), AX
	LEAQ const_hkExtEntries(AX), R8
	LEAQ const_hkExtNext(AX), AX
	MOVQ AX, const_hkScratch2(SI)
	MOVQ $const_hkExtProps, R9
	CMPQ R13, R9
	CMOVQCS R13, R9
	JMP  centry
cent:
	MOVL 4(SI)(R8*1), AX
	TESTL $const_hkPropHidden, AX
	JNE  cnext
	TESTL $const_hkPropEnumerable, AX
	JEQ  cnext
	MOVL (SI)(R8*1), AX
	MOVOU const_hkPropValue(SI)(R8*1), X0
	MOVQ const_hkScratch0(SI), R12
cexcl:
	CMPQ R12, const_hkScratch1(SI)
	JEQ  ckept
	CMPL 8(SI)(R12*1), AX
	JEQ  cnext
	ADDQ $16, R12
	JMP  cexcl
ckept:
	LEAQ const_hkEntriesStart(BX), R12
cscan:
	CMPQ R12, CX
	JEQ  cappend
	CMPL (SI)(R12*1), AX
	JEQ  chit
	ADDQ $const_hkPropEntry, R12
	JMP  cscan
chit:
	MOVOU X0, const_hkPropValue(SI)(R12*1)
	JMP  cnext
cappend:
	// R12: entry R10, in the direct block or extension cell (R10-DirectProps)/ExtProps.
	CMPQ R10, $const_hkDirectProps
	JCC  cext
	LEAQ (R10)(R10*2), R12
	SHLQ $3, R12
	LEAQ const_hkEntriesStart(BX)(R12*1), R12
	JMP  cput
cext:
	MOVQ R9, X2
	MOVQ R10, R9
	SUBQ $const_hkDirectProps, R9
	MOVQ R9, R12
	ANDQ $7, R9
	LEAQ (R9)(R9*2), R9
	SHLQ $3, R9
	SHRQ $3, R12
	IMUL3Q $const_hkExtTotal, R12, R12
	ADDQ R9, R12
	MOVL const_hkObjNext(SI)(BX*1), R9
	ADDQ R9, R12
	ADDQ $const_hkExtEntries, R12
	MOVQ X2, R9
cput:
	MOVL AX, (SI)(R12*1)
	MOVL $const_hkPropDefaultData, 4(SI)(R12*1)
	MOVOU X0, const_hkPropValue(SI)(R12*1)
	INCQ R10
	// The shape's transition for the entry, found or made (SHAPEMAKE, CX the child); one it cannot
	// make, past the vetting, demotes the target (0). R8 and R9 wait in X0 and X2, and CX, the end
	// of the target's entries, is found again from its count, which the copy has not moved.
	MOVQ X1, R12
	TESTQ R12, R12
	JEQ  cnext
	MOVQ R8, X0
	MOVQ R9, X2
	SHAPEFIND(AX, R12, CX, R8, R9, const_hkDataAttrs, const_hkDataAttrsHi, cmiss, cstep)
cmiss:
	TESTL $const_hkShapeClosed, const_hkShapeFlags(SI)(R12*1)
	JNE  cdemote
	SHAPEMAKE(AX, R12, CX, R8, R9, const_hkScratch3, const_hkDataAttrs, const_hkDataAttrsHi, const_hkDataEdge, cdemote, cdemote, cstep)
cdemote:
	XORL CX, CX
cstep:
	MOVQ CX, X1
	MOVQ X0, R8
	MOVQ X2, R9
	MOVL const_hkObjCount(SI)(BX*1), CX
	LEAQ (CX)(CX*2), CX
	SHLQ $3, CX
	LEAQ const_hkEntriesStart(BX)(CX*1), CX
cnext:
	ADDQ $const_hkPropEntry, R8
	DECQ R9
	DECQ R13
	JMP  centry
counted:
	MOVL R10, const_hkObjCount(SI)(BX*1)
	MOVQ X1, AX
	MOVL AX, const_hkObjShape(SI)(BX*1)
done:
	JMP  R11
refill:
	SUBQ R12, R9
	REFILL(rebump)
handoff:
	HANDOFF

// handConcatTemplate: OpConcatTemplate, R[a] = the template literal of the selector's N substitutions
// from slot c between N+1 constant segments whose pool indices R12 and R13 pack (hand_arm64.s's
// handConcatTemplate).
TEXT ·handConcatTemplate(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVQ CX, X0
	MOVQ R12, X1
	MOVQ R13, X2
	// CX: the parts left, 2N+1, a segment when odd; BX the total.
	SHRQ $48, CX
	ANDQ $0xFF, CX
	LEAQ 1(CX)(CX*1), CX
	XORL BX, BX
vpart:
	TESTQ $1, CX
	JEQ  vsub
	MOVQ R12, AX
	ANDQ $0xFFFF, AX
	SHRQ $16, R13, R12
	SHRQ $16, R13
	SHLQ $4, AX
	CMPQ (DX)(AX*1), $const_hkKindString
	JNE  handoff
	MOVL 8(DX)(AX*1), AX
	JMP  vcell
vsub:
	CMPQ (DI)(R9*1), $const_hkKindString
	JNE  handoff
	MOVL 8(DI)(R9*1), AX
	ADDQ $16, R9
vcell:
	CMPB (SI)(AX*1), $const_hkTagConsString
	JNE  vflat
	CMPL const_hkConsRight(SI)(AX*1), $0
	JNE  handoff
	MOVL const_hkConsLeft(SI)(AX*1), AX
vflat:
	MOVL const_hkBody(SI)(AX*1), R8
	TESTL R8, R8
	JEQ  vnext
	ADDQ R8, BX
	MOVWLZX const_hkStrAux(SI)(AX*1), R10
	ANDL $const_hkAsciiMask, R10
	CMPL R10, $const_hkAsciiYes
	JEQ  vnext
	TESTL R10, R10
	JNE  handoff
	LEAQ const_hkStrBytes(AX), R10
vscan:
	TESTB $0x80, (SI)(R10*1)
	JNE  handoff
	INCQ R10
	DECQ R8
	JNE  vscan
	ORW  $const_hkAsciiYes, const_hkStrAux(SI)(AX*1)
vnext:
	DECQ CX
	JNE  vpart
	TESTQ BX, BX
	JEQ  empty
	CMPQ BX, $const_hkTemplateFlat
	JCC  handoff
	// R8: the cell's size, the bytes rounded up to a word; AX the cell, then in X1.
	LEAQ (const_hkStrCellBase+7)(BX), R8
	ANDQ $-8, R8
rebump:
	MOVQ const_hkHeapNext(SI), AX
	LEAQ (AX)(R8*1), R10
	CMPQ R10, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ R10, const_hkHeapNext(SI)
	SHLQ $32, R8
	MOVQ $const_hkStrHeader, R10
	ORQ  R8, R10
	MOVQ R10, (SI)(AX*1)
	MOVL BX, 8(SI)(AX*1)
	MOVL BX, 12(SI)(AX*1)
	// R10: where the bytes go; R9 the substitution's slot; CX the parts left.
	LEAQ const_hkStrCellBase(AX), R10
	MOVQ X1, R12
	MOVQ X2, R13
	MOVQ AX, X1
	MOVQ X0, CX
	MOVQ CX, R9
	SHRQ $32, R9
	ANDQ $0xFFFF, R9
	SHLQ $4, R9
	SHRQ $48, CX
	ANDQ $0xFF, CX
	LEAQ 1(CX)(CX*1), CX
cpart:
	TESTQ $1, CX
	JEQ  csub
	MOVQ R12, BX
	ANDQ $0xFFFF, BX
	SHRQ $16, R13, R12
	SHRQ $16, R13
	SHLQ $4, BX
	MOVL 8(DX)(BX*1), BX
	JMP  ccell
csub:
	MOVL 8(DI)(R9*1), BX
	ADDQ $16, R9
ccell:
	CMPB (SI)(BX*1), $const_hkTagConsString
	JNE  cflat
	MOVL const_hkConsLeft(SI)(BX*1), BX
cflat:
	MOVL const_hkBody(SI)(BX*1), R8
	ADDQ $const_hkStrBytes, BX
cbytes:
	CMPQ R8, $8
	JCS  ctail
	MOVQ (SI)(BX*1), AX
	MOVQ AX, (SI)(R10*1)
	ADDQ $8, BX
	ADDQ $8, R10
	SUBQ $8, R8
	JMP  cbytes
ctail:
	TESTQ R8, R8
	JEQ  cnext
	MOVB (SI)(BX*1), AX
	MOVB AX, (SI)(R10*1)
	INCQ BX
	INCQ R10
	DECQ R8
	JMP  ctail
cnext:
	DECQ CX
	JNE  cpart
	MOVQ X0, R10
	ANDQ $0xFFFF, R10
	SHLQ $4, R10
	MOVQ X1, AX
	MOVQ $const_hkKindString, (DI)(R10*1)
	MOVQ AX, 8(DI)(R10*1)
	JMP  R11
empty:
	MOVQ X0, R10
	ANDQ $0xFFFF, R10
	SHLQ $4, R10
	MOVQ X1, AX
	ANDQ $0xFFFF, AX
	SHLQ $4, AX
	MOVOU (DX)(AX*1), X0
	MOVOU X0, (DI)(R10*1)
	JMP  R11
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handTASet: %TypedArray%.prototype.set of a typed array source of the same one-byte kind into this
// (hand_arm64.s's handTASet).
TEXT ·handTASet(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R9
	SHRQ $32, R9
	ANDQ $0xFFFF, R9
	JEQ  handoff
	// BX: the offset.
	XORL BX, BX
	CMPQ R9, $1
	JEQ  views
	MOVQ 48(DI)(R8*1), R9
	CMPQ R9, $const_hkKindUndef
	JEQ  views
	TESTQ R9, R9
	JNE  handoff
	MOVSD 56(DI)(R8*1), X0
	CVTTSD2SQ X0, BX
	CVTSQ2SD BX, X1
	UCOMISD X0, X1
	JNE  handoff
	JPS  handoff
	TESTQ BX, BX
	JLT  handoff
views:
	// R9: the target's view cell, R10 the source's.
	CMPQ (DI)(R8*1), $const_hkKindObject
	JNE  handoff
	MOVL 8(DI)(R8*1), R9
	MOVL const_hkObjInt(SI)(R9*1), R9
	TESTL R9, R9
	JEQ  handoff
	CMPB (SI)(R9*1), $const_hkTagTypedArray
	JNE  handoff
	CMPQ 32(DI)(R8*1), $const_hkKindObject
	JNE  handoff
	MOVL 40(DI)(R8*1), R10
	MOVL const_hkObjInt(SI)(R10*1), R10
	TESTL R10, R10
	JEQ  handoff
	CMPB (SI)(R10*1), $const_hkTagTypedArray
	JNE  handoff
	MOVL const_hkTAKind(SI)(R9*1), AX
	CMPL AX, const_hkTAKind(SI)(R10*1)
	JNE  handoff
	CMPL AX, $const_hkTAUint8Clamped
	JHI  handoff
	TESTL $1, const_hkTAFlags(SI)(R9*1)
	JNE  handoff
	TESTL $1, const_hkTAFlags(SI)(R10*1)
	JNE  handoff
	// R12: the target's buffer cell, R13 the source's.
	MOVL const_hkTABuffer(SI)(R9*1), R12
	MOVL const_hkObjInt(SI)(R12*1), R12
	TESTL $(const_hkABDetached|const_hkABNoWrite), const_hkABFlags(SI)(R12*1)
	JNE  handoff
	MOVL const_hkTABuffer(SI)(R10*1), R13
	MOVL const_hkObjInt(SI)(R13*1), R13
	TESTL $(const_hkABDetached|const_hkABNotInline), const_hkABFlags(SI)(R13*1)
	JNE  handoff
	// CX: the count, which fits at the offset; R12 where the bytes go, R13 where they come from. A move
	// of more than hkScanMax bytes is left to Go, which polls the interrupt word.
	MOVL const_hkTALen(SI)(R10*1), CX
	LEAQ (BX)(CX*1), AX
	MOVL const_hkTALen(SI)(R9*1), R8
	CMPQ AX, R8
	JHI  handoff
	CMPQ CX, $const_hkScanMax
	JHI  handoff
	MOVL const_hkTAOffset(SI)(R9*1), AX
	LEAQ const_hkABData(R12)(AX*1), R12
	ADDQ BX, R12
	MOVL const_hkTAOffset(SI)(R10*1), AX
	LEAQ const_hkABData(R13)(AX*1), R13
	CMPQ R12, R13
	JHI  backward
forward:
	CMPQ CX, $8
	JCS  ftail
	MOVQ (SI)(R13*1), AX
	MOVQ AX, (SI)(R12*1)
	ADDQ $8, R13
	ADDQ $8, R12
	SUBQ $8, CX
	JMP  forward
ftail:
	TESTQ CX, CX
	JEQ  answer
	MOVB (SI)(R13*1), AX
	MOVB AX, (SI)(R12*1)
	INCQ R13
	INCQ R12
	DECQ CX
	JMP  ftail
backward:
	ADDQ CX, R12
	ADDQ CX, R13
bwd:
	CMPQ CX, $8
	JCS  btail
	SUBQ $8, R13
	SUBQ $8, R12
	SUBQ $8, CX
	MOVQ (SI)(R13*1), AX
	MOVQ AX, (SI)(R12*1)
	JMP  bwd
btail:
	TESTQ CX, CX
	JEQ  answer
	DECQ R13
	DECQ R12
	DECQ CX
	MOVB (SI)(R13*1), AX
	MOVB AX, (SI)(R12*1)
	JMP  btail
answer:
	OUTSLOT(AX)
	MOVQ $const_hkKindUndef, (AX)
	MOVQ $0, 8(AX)
	JMP  R11
handoff:
	HANDOFF

// FASTDATA leaves the elements cell of the data of the function the call at R8 calls (hand_arm64.s's
// FASTDATA) in r, handing off when it has none of at least n slots.
#define FASTDATA(r, n) \
	MOVL 24(DI)(R8*1), r; \
	MOVL const_hkObjInt(SI)(r*1), r; \
	MOVL const_hkFastData(SI)(r*1), r; \
	TESTL r, r; \
	JEQ  handoff; \
	MOVL const_hkObjInt(SI)(r*1), r; \
	TESTL r, r; \
	JEQ  handoff; \
	CMPB (SI)(r*1), $const_hkTagElements; \
	JNE  handoff; \
	TESTB $const_hkElemStride8, const_hkElemFmt(SI)(r*1); \
	JNE  handoff; \
	CMPL const_hkElemLength(SI)(r*1), $n; \
	JCS  handoff

// BRAND is hand_arm64.s's BRAND for the call at R8, with BX and R9 scratch.
#define BRAND(d) \
	CMPQ (DI)(R8*1), $const_hkKindObject; \
	JNE  handoff; \
	MOVL 8(DI)(R8*1), BX; \
	CMPB (SI)(BX*1), $const_hkTagObject; \
	JNE  handoff; \
	CMPL const_hkObjCount(SI)(BX*1), $0; \
	JEQ  handoff; \
	MOVL const_hkEntriesStart(SI)(BX*1), R9; \
	CMPL R9, (const_hkElemSlots+8)(SI)(d*1); \
	JNE  handoff; \
	MOVL (const_hkEntriesStart+4)(SI)(BX*1), R9; \
	ANDL $const_hkPropHidden, R9; \
	CMPL R9, $const_hkPropPrivate; \
	JNE  handoff

// handEncodeInto: TextEncoder.prototype.encodeInto (js.FastEncodeInto) over the call's frame at R8:
// hand_arm64.s's handEncodeInto, which says what it answers.
TEXT ·handEncodeInto(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R9
	SHRQ $32, R9
	ANDQ $0xFFFF, R9
	CMPQ R9, $2
	JCS  handoff
	FASTDATA(AX, 3)
	BRAND(AX)
	// R9: the source's bytes, R10 how many.
	CMPQ 32(DI)(R8*1), $const_hkKindString
	JNE  handoff
	MOVL 40(DI)(R8*1), R9
	MOVBLZX (SI)(R9*1), BX
	CMPL BX, $const_hkTagConsString
	JNE  flat
	CMPL const_hkConsRight(SI)(R9*1), $0
	JNE  handoff
	MOVL const_hkConsLeft(SI)(R9*1), R9
	MOVBLZX (SI)(R9*1), BX
flat:
	CMPL BX, $const_hkTagString
	JNE  handoff
	MOVL const_hkBody(SI)(R9*1), R10
	LEAQ const_hkStrBytes(SI)(R9*1), R9
	// R12: where the bytes go, R13 how many fit; X1 the first.
	CMPQ 48(DI)(R8*1), $const_hkKindObject
	JNE  handoff
	MOVL 56(DI)(R8*1), R12
	MOVL const_hkObjInt(SI)(R12*1), R12
	TESTL R12, R12
	JEQ  handoff
	CMPB (SI)(R12*1), $const_hkTagTypedArray
	JNE  handoff
	CMPL const_hkTAKind(SI)(R12*1), $const_hkTAUint8
	JNE  handoff
	TESTL $1, const_hkTAFlags(SI)(R12*1)
	JNE  handoff
	MOVL const_hkTABuffer(SI)(R12*1), R13
	MOVL const_hkObjInt(SI)(R13*1), R13
	TESTL $(const_hkABDetached|const_hkABNoWrite), const_hkABFlags(SI)(R13*1)
	JNE  handoff
	MOVL const_hkTAOffset(SI)(R12*1), BX
	LEAQ const_hkABData(SI)(R13*1), R13
	ADDQ BX, R13
	MOVL const_hkTALen(SI)(R12*1), BX
	MOVQ R13, R12
	MOVQ BX, R13
	MOVQ R12, X1
	// BX: the UTF-16 units read.
	XORL BX, BX
	MOVQ $0x8080808080808080, CX
loop:
	TESTQ R10, R10
	JEQ  done
	CMPQ R10, $8
	JCS  one
	CMPQ R13, $8
	JCS  one
	MOVQ (R9), AX
	TESTQ CX, AX
	JNE  one
	MOVQ AX, (R12)
	ADDQ $8, R9
	ADDQ $8, R12
	SUBQ $8, R10
	SUBQ $8, R13
	ADDQ $8, BX
	JMP  loop
one:
	MOVBLZX (R9), AX
	CMPL AX, $0x80
	JCC  multi
	TESTQ R13, R13
	JEQ  done
	MOVB AX, (R12)
	INCQ R9
	INCQ R12
	DECQ R10
	DECQ R13
	INCQ BX
	JMP  loop
multi:
	CMPL AX, $0xE0
	JCC  three
	CMPQ R13, $2
	JCS  done
	MOVWLZX (R9), AX
	MOVW AX, (R12)
	ADDQ $2, R9
	ADDQ $2, R12
	SUBQ $2, R10
	SUBQ $2, R13
	INCQ BX
	JMP  loop
three:
	CMPL AX, $0xF0
	JCC  four
	CMPQ R13, $3
	JCS  done
	CMPL AX, $0xED
	JNE  copy3
	CMPB 1(R9), $0xA0
	JCS  copy3
	MOVW $0xBFEF, (R12)
	MOVB $0xBD, 2(R12)
	JMP  adv3
copy3:
	MOVWLZX (R9), AX
	MOVW AX, (R12)
	MOVBLZX 2(R9), AX
	MOVB AX, 2(R12)
adv3:
	ADDQ $3, R9
	ADDQ $3, R12
	SUBQ $3, R10
	SUBQ $3, R13
	INCQ BX
	JMP  loop
four:
	CMPQ R13, $4
	JCS  done
	MOVL (R9), AX
	MOVL AX, (R12)
	ADDQ $4, R9
	ADDQ $4, R12
	SUBQ $4, R10
	SUBQ $4, R13
	ADDQ $2, BX
	JMP  loop
done:
	// R12: the bytes written; R13 the answer's cell; AX the data again.
	MOVQ X1, AX
	SUBQ AX, R12
rebump:
	MOVQ const_hkHeapNext(SI), R13
	LEAQ const_hkObj2Total(R13), R9
	CMPQ R9, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ R9, const_hkHeapNext(SI)
	MOVQ $const_hkObj2Header, R9
	MOVQ R9, (SI)(R13*1)
	MOVQ $0, 8(SI)(R13*1)
	MOVQ $0, 16(SI)(R13*1)
	MOVQ $0, 24(SI)(R13*1)
	LEAQ const_hkEntriesStart(R13), R9
	MOVL $2, CX
zero:
	MOVQ $0, (SI)(R9*1)
	ADDQ $const_hkPropEntry, R9
	DECQ CX
	JNE  zero
	MOVL const_hkObjectProto(SI), R9
	MOVL R9, const_hkObjProto(SI)(R13*1)
	FASTDATA(AX, 3)
	MOVL (const_hkElemSlots+24)(SI)(AX*1), R9
	MOVL R9, const_hkEntriesStart(SI)(R13*1)
	MOVL $const_hkDataAttrs, (const_hkEntriesStart+4)(SI)(R13*1)
	MOVQ $const_hkKindNumber, (const_hkEntriesStart+const_hkPropValue)(SI)(R13*1)
	CVTSQ2SD BX, X0
	MOVSD X0, (const_hkEntriesStart+const_hkPropValue+8)(SI)(R13*1)
	MOVL (const_hkElemSlots+40)(SI)(AX*1), R9
	MOVL R9, (const_hkEntriesStart+const_hkPropEntry)(SI)(R13*1)
	MOVL $const_hkDataAttrs, (const_hkEntriesStart+const_hkPropEntry+4)(SI)(R13*1)
	MOVQ $const_hkKindNumber, (const_hkEntriesStart+const_hkPropEntry+const_hkPropValue)(SI)(R13*1)
	CVTSQ2SD R12, X0
	MOVSD X0, (const_hkEntriesStart+const_hkPropEntry+const_hkPropValue+8)(SI)(R13*1)
	MOVL $2, const_hkObjCount(SI)(R13*1)
	OUTSLOT(AX)
	MOVQ $const_hkKindObject, (AX)
	MOVQ R13, 8(AX)
	JMP  R11
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handValidateFunction: a validator of its first argument (js.FastValidateFunction): hand_arm64.s's
// handValidateFunction.
TEXT ·handValidateFunction(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R9
	SHRQ $32, R9
	ANDQ $0xFFFF, R9
	JEQ  handoff
	CMPQ 32(DI)(R8*1), $const_hkKindFunction
	JNE  handoff
	OUTSLOT(AX)
	MOVQ $const_hkKindUndef, (AX)
	MOVQ $0, 8(AX)
	JMP  R11
handoff:
	HANDOFF

// ITERSLOT leaves in box the ref of the box the iterator R13 holds in its entry at byte off of its
// direct block, which must be the private slot whose key is the word at byte koff of the table words
// at R9 (hand_arm64.s's ITERSLOT).
#define ITERSLOT(off, koff, box) \
	MOVL (const_hkEntName+off)(SI)(R13*1), R8; \
	CMPL R8, koff(SI)(R9*1); \
	JNE  handoff; \
	MOVL (const_hkEntFlags+off)(SI)(R13*1), R8; \
	ANDL $const_hkPropHidden, R8; \
	CMPL R8, $const_hkPropPrivate; \
	JNE  handoff; \
	CMPQ (const_hkEntValue+off)(SI)(R13*1), $const_hkKindBox; \
	JNE  handoff; \
	MOVL (const_hkEntValue+8+off)(SI)(R13*1), box

// handIterNext: out slot 0 = the VM's scratch iterator result holding one step of the iterator R[b]
// whose cached next R[c] is a built-in one, a generator's step resumed in machine code (handGenResume),
// any other next in R[b+1] called (handCall), R8 the
// module's for-of table cell's ref and R12 the scratch result's mirror cell's (hand_arm64.s's
// handIterNext). mem.HdrScratch0 keeps the table, HdrScratch1 the scratch result and HdrScratch2 a
// collection iterator's target box.
TEXT ·handIterNext(SB), NOSPLIT|NOFRAME, $0-0
	MOVL R8, BX
	MOVQ BX, const_hkScratch0(SI)
	MOVL const_hkBody(SI)(R12*1), AX
	SLOTS
	CMPQ (DI)(R9*1), $const_hkKindFunction
	JNE  handoff
	MOVL 8(DI)(R9*1), R12
	CMPL R12, const_hkForOfNextFn(SI)(BX*1)
	JEQ  builtin
	CMPL R12, const_hkForOfMapNext(SI)(BX*1)
	JEQ  builtin
	CMPL R12, const_hkForOfSetNext(SI)(BX*1)
	JEQ  builtin
	CMPL R12, const_hkForOfGenNext(SI)(BX*1)
	JEQ  gen
	// next() called: the window from slot b, this, then the function (c is b+1), no arguments.
	MOVQ CX, R10
	SHRQ $16, R10
	ANDQ $0xFFFF, R10
	INCQ R10
	MOVQ CX, R13
	SHRQ $32, R13
	ANDQ $0xFFFF, R13
	CMPQ R10, R13
	JNE  handoff
	MOVL CX, CX
	BTSQ $62, CX
	// handCall's R10, the callee's record word1: the resume's offset in the caller's code, and dst.
	MOVL const_hkCurrent+4(SI), R10
	SHLQ $const_hkFnTabShift, R10
	ADDL const_hkFnTab(SI), R10
	MOVQ R11, AX
	SUBQ (SI)(R10*1), AX
	MOVQ CX, R10
	ANDQ $0xFFFF, R10
	SHLQ $32, R10
	ORQ  AX, R10
	XORL R12, R12
	JMP  ·handCall(SB)
gen:
	// A generator's step, its body resumed in machine code (handGenResume) with no value, the step's
	// result the scratch result's, which takes a reference while young or remembered.
	CMPQ (DI)(R8*1), $const_hkKindObject
	JNE  handoff
	TESTL AX, AX
	JEQ  handoff
	TESTB $const_hkOld, const_hkGCFlags(SI)(AX*1)
	JEQ  gscratch
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(AX*1)
	JEQ  handoff
gscratch:
	MOVL 8(DI)(R8*1), R13
	MOVQ AX, R12
	// R10: the resume's record word1, the resume's offset in the caller's code and dst.
	MOVL const_hkCurrent+4(SI), R10
	SHLQ $const_hkFnTabShift, R10
	ADDL const_hkFnTab(SI), R10
	MOVQ R11, AX
	SUBQ (SI)(R10*1), AX
	MOVQ CX, R10
	ANDQ $0xFFFF, R10
	SHLQ $32, R10
	ORQ  AX, R10
	MOVQ $const_hkKindUndef, AX
	MOVQ AX, X1
	JMP  ·handGenResume(SB)
builtin:
	CMPQ (DI)(R8*1), $const_hkKindObject
	JNE  handoff
	MOVL 8(DI)(R8*1), R13
	CMPL const_hkObjCount(SI)(R13*1), $3
	JCS  handoff
	// AX: the scratch result, which takes a reference while young or remembered.
	TESTL AX, AX
	JEQ  handoff
	TESTB $const_hkOld, const_hkGCFlags(SI)(AX*1)
	JEQ  brand
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(AX*1)
	JEQ  handoff
brand:
	MOVQ AX, const_hkScratch1(SI)
	CMPL R12, const_hkForOfNextFn(SI)(BX*1)
	JEQ  array
	LEAQ const_hkForOfMapKeys(BX), R9
	MOVL $1, CX
	CMPL R12, const_hkForOfMapNext(SI)(BX*1)
	JEQ  coll
	LEAQ const_hkForOfSetKeys(BX), R9
	XORL CX, CX
	CMPL R12, const_hkForOfSetNext(SI)(BX*1)
	JNE  handoff
coll:
	// AX, R12 and R13: the target, cursor and kind boxes; CX 1 for a Map.
	ITERSLOT(0, 0, AX)
	ITERSLOT(24, 4, R12)
	ITERSLOT(48, 8, R13)
	CMPQ const_hkBody(SI)(R13*1), $0
	JNE  handoff
	MOVSD (const_hkBody+8)(SI)(R13*1), X0
	CVTTSD2SQ X0, R13
	CMPQ R13, $2
	JHI  handoff
	CMPQ const_hkBody(SI)(R12*1), $0
	JNE  handoff
	MOVSD (const_hkBody+8)(SI)(R12*1), X1
	CVTTSD2SQ X1, R9
	MOVQ const_hkBody(SI)(AX*1), R8
	CMPQ R8, $const_hkKindUndef
	JEQ  done
	CMPQ R8, $const_hkKindObject
	JNE  handoff
	MOVL (const_hkBody+8)(SI)(AX*1), R8
	MOVL const_hkObjInt(SI)(R8*1), R8
	TESTL R8, R8
	JEQ  handoff
	// R13: the kind, the Map bit at 8; the target box spilled.
	SHLQ $8, CX
	ORQ  CX, R13
	MOVQ AX, const_hkScratch2(SI)
	MOVL const_hkHTStride(SI)(R8*1), CX
	CMPL CX, $const_hkHTMapStride
	JEQ  geom
	CMPL CX, $const_hkHTSetStride
	JNE  handoff
geom:
	// BX: the data region, CX the stride, AX the used count, R9 the cursor.
	MOVL const_hkHTUsed(SI)(R8*1), AX
	MOVL const_hkHTBucketCnt(SI)(R8*1), BX
	LEAQ (const_hkHTHeaderSize+7)(BX*4), BX
	ANDQ $-8, BX
	ADDQ R8, BX
	ADDQ $const_hkBody, BX
scan:
	CMPQ R9, AX
	JCC  exhausted
	MOVQ R9, R8
	IMULQ CX, R8
	ADDQ BX, R8
	CMPQ (SI)(R8*1), $const_hkKindMissing
	JNE  found
	INCQ R9
	JMP  scan
found:
	// R8: the entry; a keys step is its key, a values step a Map's value or a Set's key.
	INCQ R9
	MOVQ R13, CX
	ANDL $0xFF, CX
	CMPL CX, $2
	JEQ  pair
	TESTL CX, CX
	JEQ  fkey
	BTL  $8, R13
	JCC  fkey
	MOVQ 16(SI)(R8*1), AX
	MOVQ 24(SI)(R8*1), CX
	JMP  advance
fkey:
	MOVQ (SI)(R8*1), AX
	MOVQ 8(SI)(R8*1), CX
	JMP  advance
pair:
	// AX: the pair's object, BX its elements cell, both bumped from the allocation buffer.
	MOVOU (SI)(R8*1), X0
	MOVOU X0, X1
	BTL  $8, R13
	JCC  palloc
	MOVOU 16(SI)(R8*1), X1
palloc:
	MOVQ const_hkHeapNext(SI), AX
	LEAQ const_hkObjTotal(AX), BX
	LEAQ const_hkPairElemTotal(BX), CX
	CMPQ CX, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ CX, const_hkHeapNext(SI)
	MOVQ $const_hkObjHeader, CX
	MOVQ CX, (SI)(AX*1)
	MOVQ $0, 8(SI)(AX*1)
	MOVQ $0, 16(SI)(AX*1)
	MOVQ $0, 24(SI)(AX*1)
	LEAQ const_hkEntriesStart(AX), CX
	MOVL $const_hkDirectProps, R13
pzero:
	MOVQ $0, (SI)(CX*1)
	ADDQ $const_hkPropEntry, CX
	DECQ R13
	JNE  pzero
	MOVQ const_hkScratch0(SI), CX
	MOVL const_hkForOfPairProto(SI)(CX*1), CX
	MOVL CX, const_hkObjProto(SI)(AX*1)
	MOVL BX, const_hkObjInt(SI)(AX*1)
	MOVQ $const_hkPairElemHeader, CX
	MOVQ CX, (SI)(BX*1)
	MOVQ $0x200000002, CX
	MOVQ CX, 8(SI)(BX*1)
	MOVQ $0, 16(SI)(BX*1)
	MOVOU X0, const_hkElemSlots(SI)(BX*1)
	MOVOU X1, (const_hkElemSlots+16)(SI)(BX*1)
	MOVQ AX, CX
	MOVQ $const_hkKindObject, AX
advance:
	CVTSQ2SD R9, X2
	MOVQ $0, const_hkBody(SI)(R12*1)
	MOVSD X2, (const_hkBody+8)(SI)(R12*1)
	XORL R9, R9
	JMP  result
exhausted:
	CVTSQ2SD AX, X2
	MOVQ $0, const_hkBody(SI)(R12*1)
	MOVSD X2, (const_hkBody+8)(SI)(R12*1)
	MOVQ const_hkScratch2(SI), CX
	MOVQ $const_hkKindUndef, const_hkBody(SI)(CX*1)
	MOVQ $0, (const_hkBody+8)(SI)(CX*1)
	JMP  done
array:
	// AX, R12 and R13: the array, cursor and kind boxes; a values kind only.
	LEAQ const_hkForOfArrayKeys(BX), R9
	ITERSLOT(0, 0, AX)
	ITERSLOT(24, 4, R12)
	ITERSLOT(48, 8, R13)
	CMPQ const_hkBody(SI)(R13*1), $0
	JNE  handoff
	CMPQ (const_hkBody+8)(SI)(R13*1), $0
	JNE  handoff
	CMPQ const_hkBody(SI)(R12*1), $0
	JNE  handoff
	MOVSD (const_hkBody+8)(SI)(R12*1), X1
	CVTTSD2SQ X1, R9
	MOVQ const_hkBody(SI)(AX*1), R8
	CMPQ R8, $const_hkKindUndef
	JEQ  done
	CMPQ R8, $const_hkKindObject
	JNE  handoff
	MOVL (const_hkBody+8)(SI)(AX*1), R8
	MOVL const_hkObjInt(SI)(R8*1), R8
	TESTL R8, R8
	JEQ  handoff
	CMPB (SI)(R8*1), $const_hkTagElements
	JNE  handoff
	CMPL R9, const_hkElemLength(SI)(R8*1)
	JCC  arrdone
	CMPL R9, const_hkElemCap(SI)(R8*1)
	JCC  handoff
	MOVBLZX const_hkElemFmt(SI)(R8*1), CX
	TESTL $const_hkElemStride8, CX
	JNE  arr8
	MOVQ R9, R13
	SHLQ $4, R13
	ADDQ R13, R8
	MOVQ const_hkElemSlots(SI)(R8*1), AX
	CMPQ AX, $const_hkKindMissing
	JEQ  handoff
	CMPQ AX, $const_hkKindElemDesc
	JEQ  handoff
	CMPQ AX, $const_hkKindSmi
	JEQ  handoff
	MOVQ (const_hkElemSlots+8)(SI)(R8*1), CX
	INCQ R9
	JMP  advance
arr8:
	LEAQ (R8)(R9*8), R8
	MOVQ const_hkElemSlots8(SI)(R8*1), R13
	INCQ R9
	TESTL $const_hkElemDouble, CX
	JNE  a8
	MOVLQSX R13, R13
	CVTSQ2SD R13, X0
	MOVQ X0, R13
a8:
	XORL AX, AX
	MOVQ R13, CX
	JMP  advance
arrdone:
	MOVQ $const_hkKindUndef, const_hkBody(SI)(AX*1)
	MOVQ $0, (const_hkBody+8)(SI)(AX*1)
done:
	MOVQ $const_hkKindUndef, AX
	XORL CX, CX
	MOVL $1, R9
result:
	MOVQ const_hkScratch1(SI), R8
	MOVQ AX, const_hkEntValue(SI)(R8*1)
	MOVQ CX, (const_hkEntValue+8)(SI)(R8*1)
	MOVQ $const_hkKindBool, (const_hkEntValue+const_hkPropEntry)(SI)(R8*1)
	MOVQ R9, (const_hkEntValue+const_hkPropEntry+8)(SI)(R8*1)
	OUTSLOT(R10)
	MOVQ $const_hkKindObject, (R10)
	MOVQ R8, 8(R10)
	JMP  R11
refill:
	REFILL(palloc)
handoff:
	HANDOFF

// handEncode: TextEncoder.prototype.encode (js.FastEncode) over the call's frame at R8: hand_arm64.s's
// handEncode.
TEXT ·handEncode(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R9
	SHRQ $32, R9
	ANDQ $0xFFFF, R9
	JEQ  handoff
	FASTDATA(AX, 3)
	BRAND(AX)
	// R9: the source's bytes, R10 how many.
	CMPQ 32(DI)(R8*1), $const_hkKindString
	JNE  handoff
	MOVL 40(DI)(R8*1), R9
	MOVBLZX (SI)(R9*1), BX
	CMPL BX, $const_hkTagConsString
	JNE  flat
	CMPL const_hkConsRight(SI)(R9*1), $0
	JNE  handoff
	MOVL const_hkConsLeft(SI)(R9*1), R9
	MOVBLZX (SI)(R9*1), BX
flat:
	CMPL BX, $const_hkTagString
	JNE  handoff
	MOVL const_hkBody(SI)(R9*1), R10
	CMPQ R10, $const_hkEncodeMax
	JHI  handoff
	LEAQ const_hkStrBytes(SI)(R9*1), R9
	// R12: the buffer cell's size; R13 the Uint8Array's ref, BX the cell being born.
	LEAQ (const_hkABData+7)(R10), R12
	ANDQ $-8, R12
rebump:
	MOVQ const_hkHeapNext(SI), R13
	LEAQ (2*const_hkExoObjTotal+const_hkTATotal)(R13)(R12*1), BX
	CMPQ BX, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ BX, const_hkHeapNext(SI)
	MOVQ R13, BX
	MOVQ $const_hkExoObjHeader, CX
	MOVQ CX, (SI)(BX*1)
	MOVQ $0, 8(SI)(BX*1)
	MOVQ $0, 16(SI)(BX*1)
	MOVQ $0, 24(SI)(BX*1)
	LEAQ const_hkEntriesStart(BX), CX
	MOVL $const_hkExoDirect, R8
zero1:
	MOVQ $0, (SI)(CX*1)
	ADDQ $const_hkPropEntry, CX
	DECQ R8
	JNE  zero1
	MOVL (const_hkElemSlots+24)(SI)(AX*1), CX
	MOVL CX, const_hkObjProto(SI)(BX*1)
	LEAQ const_hkExoObjTotal(BX), CX
	MOVL CX, const_hkObjInt(SI)(BX*1)
	// The view's cell.
	ADDQ $const_hkExoObjTotal, BX
	MOVQ $const_hkTAHeader, CX
	MOVQ CX, (SI)(BX*1)
	MOVL $0, const_hkTAOffset(SI)(BX*1)
	MOVL R10, const_hkTALen(SI)(BX*1)
	LEAQ const_hkTATotal(BX), CX
	MOVL CX, const_hkTABuffer(SI)(BX*1)
	MOVL $const_hkTAUint8, const_hkTAKind(SI)(BX*1)
	MOVQ $0, const_hkTAFlags(SI)(BX*1)
	// The buffer.
	ADDQ $const_hkTATotal, BX
	MOVQ $const_hkExoObjHeader, CX
	MOVQ CX, (SI)(BX*1)
	MOVQ $0, 8(SI)(BX*1)
	MOVQ $0, 16(SI)(BX*1)
	MOVQ $0, 24(SI)(BX*1)
	LEAQ const_hkEntriesStart(BX), CX
	MOVL $const_hkExoDirect, R8
zero2:
	MOVQ $0, (SI)(CX*1)
	ADDQ $const_hkPropEntry, CX
	DECQ R8
	JNE  zero2
	MOVL (const_hkElemSlots+40)(SI)(AX*1), CX
	MOVL CX, const_hkObjProto(SI)(BX*1)
	LEAQ const_hkExoObjTotal(BX), CX
	MOVL CX, const_hkObjInt(SI)(BX*1)
	// Its cell, the last word zeroed for the padding; R12 where the bytes go.
	ADDQ $const_hkExoObjTotal, BX
	LEAQ (SI)(BX*1), CX
	MOVQ $0, -8(CX)(R12*1)
	MOVQ R12, R8
	SHLQ $32, R8
	ORQ  $const_hkTagArrayBuffer, R8
	MOVQ R8, (CX)
	MOVL R10, const_hkABByteLen(CX)
	MOVL $0, const_hkABFlags(CX)
	MOVL R10, const_hkABMax(CX)
	LEAQ const_hkABData(CX), R12
	MOVQ $0x8080808080808080, CX
copy:
	CMPQ R10, $8
	JCS  one
	MOVQ (R9), AX
	TESTQ CX, AX
	JNE  one
	MOVQ AX, (R12)
	ADDQ $8, R9
	ADDQ $8, R12
	SUBQ $8, R10
	JMP  copy
one:
	TESTQ R10, R10
	JEQ  done
	MOVBLZX (R9), AX
	CMPL AX, $0xED
	JNE  plain
	CMPB 1(R9), $0xA0
	JCS  plain
	MOVW $0xBFEF, (R12)
	MOVB $0xBD, 2(R12)
	ADDQ $3, R9
	ADDQ $3, R12
	SUBQ $3, R10
	JMP  copy
plain:
	MOVB AX, (R12)
	INCQ R9
	INCQ R12
	DECQ R10
	JMP  copy
done:
	OUTSLOT(AX)
	MOVQ $const_hkKindObject, (AX)
	MOVQ R13, 8(AX)
	JMP  R11
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handU8New: new Uint8Array(buffer[, byteOffset[, length]]) over an ArrayBuffer, and new
// Uint8Array(n) over a new one (hand_arm64.s's handU8New). R12: the buffer object, R13 its byte
// length, R9 the offset, R10 the length.
TEXT ·handU8New(SB), NOSPLIT|NOFRAME, $0-0
	BTQ  $48, CX
	JCC  handoff
	MOVQ CX, BX
	SHRQ $32, BX
	ANDQ $0xFFFF, BX
	JEQ  handoff
	CMPQ 32(DI)(R8*1), $const_hkKindObject
	JNE  length
	MOVL 40(DI)(R8*1), R12
	MOVL const_hkObjInt(SI)(R12*1), AX
	TESTL AX, AX
	JEQ  handoff
	CMPB (SI)(AX*1), $const_hkTagArrayBuffer
	JNE  handoff
	TESTL $(const_hkABDetached|const_hkABNotFixed), const_hkABFlags(SI)(AX*1)
	JNE  handoff
	MOVL const_hkABByteLen(SI)(AX*1), R13
	XORL R9, R9
	CMPQ BX, $2
	JCS  rest
	MOVQ 48(DI)(R8*1), AX
	CMPQ AX, $const_hkKindUndef
	JEQ  offset
	TESTQ AX, AX
	JNE  handoff
	MOVSD 56(DI)(R8*1), X0
	CVTTSD2SQ X0, R9
	CVTSQ2SD R9, X1
	UCOMISD X0, X1
	JNE  handoff
	JPS  handoff
	TESTQ R9, R9
	JLT  handoff
offset:
	CMPQ R9, R13
	JHI  handoff
	CMPQ BX, $3
	JCS  rest
	MOVQ 64(DI)(R8*1), AX
	CMPQ AX, $const_hkKindUndef
	JEQ  rest
	TESTQ AX, AX
	JNE  handoff
	MOVSD 72(DI)(R8*1), X0
	CVTTSD2SQ X0, R10
	CVTSQ2SD R10, X1
	UCOMISD X0, X1
	JNE  handoff
	JPS  handoff
	TESTQ R10, R10
	JLT  handoff
	LEAQ (R9)(R10*1), AX
	CMPQ AX, R13
	JHI  handoff
	JMP  proto
rest:
	MOVQ R13, R10
	SUBQ R9, R10
proto:
	// BX: the constructor's own "prototype" (its direct block), an object.
	MOVL const_hkPrototypeKey(SI), BX
	TESTL BX, BX
	JEQ  handoff
	MOVL 24(DI)(R8*1), AX
	MOVL const_hkObjCount(SI)(AX*1), CX
	CMPQ CX, $const_hkFnDirect
	JLS  scan
	MOVL $const_hkFnDirect, CX
scan:
	LEAQ const_hkEntriesStart(AX), R8
look:
	TESTQ CX, CX
	JEQ  handoff
	CMPL (SI)(R8*1), BX
	JEQ  found
	ADDQ $const_hkPropEntry, R8
	DECQ CX
	JMP  look
found:
	TESTL $const_hkPropNotData, 4(SI)(R8*1)
	JNE  handoff
	CMPQ const_hkPropValue(SI)(R8*1), $const_hkKindObject
	JNE  handoff
	MOVL const_hkPropValue+8(SI)(R8*1), BX
	// AX: the object, R8 the view cell.
rebump:
	MOVQ const_hkHeapNext(SI), AX
	LEAQ const_hkExoObjTotal(AX), R8
	LEAQ const_hkTATotal(R8), CX
	CMPQ CX, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ CX, const_hkHeapNext(SI)
	MOVQ $const_hkExoObjHeader, CX
	MOVQ CX, (SI)(AX*1)
	MOVQ $0, 8(SI)(AX*1)
	MOVQ $0, 16(SI)(AX*1)
	MOVQ $0, 24(SI)(AX*1)
	LEAQ const_hkEntriesStart(AX), CX
	MOVL $const_hkExoDirect, R13
uzero:
	MOVQ $0, (SI)(CX*1)
	ADDQ $const_hkPropEntry, CX
	DECQ R13
	JNE  uzero
	MOVL BX, const_hkObjProto(SI)(AX*1)
	MOVL R8, const_hkObjInt(SI)(AX*1)
	MOVQ $const_hkTAHeader, CX
	MOVQ CX, (SI)(R8*1)
	MOVL R9, const_hkTAOffset(SI)(R8*1)
	MOVL R10, const_hkTALen(SI)(R8*1)
	MOVL R12, const_hkTABuffer(SI)(R8*1)
	MOVL $const_hkTAUint8, const_hkTAKind(SI)(R8*1)
	MOVQ $0, const_hkTAFlags(SI)(R8*1)
	OUTSLOT(CX)
	MOVQ $const_hkKindObject, (CX)
	MOVQ AX, 8(CX)
	JMP  R11
length:
	// R10: n, a Number or a Smi that is an index of at most hkU8LenMax.
	MOVQ 32(DI)(R8*1), AX
	MOVQ 40(DI)(R8*1), R10
	CMPQ AX, $const_hkKindSmi
	JEQ  index
	TESTQ AX, AX
	JNE  handoff
	MOVQ R10, X0
	CVTTSD2SQ X0, R10
	CVTSQ2SD R10, X1
	UCOMISD X0, X1
	JNE  handoff
	JPS  handoff
index:
	TESTQ R10, R10
	JLT  handoff
	CMPQ R10, $const_hkU8LenMax
	JHI  handoff
	// AX: the fast data, whose slot 0 is %ArrayBuffer.prototype%; R13 the buffer cell's size, and
	// room for the buffer, its cell, the view and its cell.
	FASTDATA(AX, 1)
	CMPQ const_hkElemSlots(SI)(AX*1), $const_hkKindObject
	JNE  handoff
	LEAQ (const_hkABData+7)(R10), R13
	ANDQ $-8, R13
rebump2:
	MOVQ const_hkHeapNext(SI), R12
	LEAQ (2*const_hkExoObjTotal+const_hkTATotal)(R12)(R13*1), R9
	CMPQ R9, const_hkHeapLimit(SI)
	JHI  refill2
	MOVQ $const_hkExoObjHeader, R9
	MOVQ R9, (SI)(R12*1)
	MOVQ $0, 8(SI)(R12*1)
	MOVQ $0, 16(SI)(R12*1)
	MOVQ $0, 24(SI)(R12*1)
	LEAQ const_hkEntriesStart(R12), R9
	MOVL $const_hkExoDirect, BX
bzero:
	MOVQ $0, (SI)(R9*1)
	ADDQ $const_hkPropEntry, R9
	DECQ BX
	JNE  bzero
	MOVL (const_hkElemSlots+8)(SI)(AX*1), R9
	MOVL R9, const_hkObjProto(SI)(R12*1)
	LEAQ const_hkExoObjTotal(R12), AX
	MOVL AX, const_hkObjInt(SI)(R12*1)
	// The buffer's cell, its body zeroed, then its byte length and capacity n.
	MOVQ R13, R9
	SHLQ $32, R9
	ORQ  $const_hkTagArrayBuffer, R9
	MOVQ R9, (SI)(AX*1)
	LEAQ 8(AX), R9
	LEAQ (AX)(R13*1), BX
dzero:
	MOVQ $0, (SI)(R9*1)
	ADDQ $8, R9
	CMPQ R9, BX
	JCS  dzero
	MOVL R10, const_hkABByteLen(SI)(AX*1)
	MOVL R10, const_hkABMax(SI)(AX*1)
	MOVQ BX, const_hkHeapNext(SI)
	XORL R9, R9
	JMP  proto
refill:
	REFILL(rebump)
	JMP  handoff
refill2:
	REFILL(rebump2)
handoff:
	HANDOFF

// handArrayIncludes: Array.prototype.includes(x) with no fromIndex (hand_arm64.s's
// handArrayIncludes). R9, R10: the search value; AX the elements cell, BX the elements left, R12 the
// next slot.
TEXT ·handArrayIncludes(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, BX
	SHRQ $32, BX
	ANDQ $0xFFFF, BX
	CMPQ BX, $1
	JHI  handoff
	MOVQ $const_hkKindUndef, R9
	XORL R10, R10
	TESTQ BX, BX
	JEQ  this
	MOVQ 32(DI)(R8*1), R9
	MOVQ 40(DI)(R8*1), R10
this:
	CMPQ (DI)(R8*1), $const_hkKindObject
	JNE  handoff
	MOVL 8(DI)(R8*1), AX
	MOVL const_hkObjInt(SI)(AX*1), AX
	TESTL AX, AX
	JEQ  handoff
	CMPB (SI)(AX*1), $const_hkTagElements
	JNE  handoff
	MOVL const_hkElemLength(SI)(AX*1), BX
	CMPL BX, const_hkElemCap(SI)(AX*1)
	JHI  handoff
	CMPQ BX, $(const_hkScanMax>>4)
	JHI  handoff
	MOVBLZX const_hkElemFmt(SI)(AX*1), CX
	TESTL $const_hkElemStride8, CX
	JNE  packed8
	LEAQ const_hkElemSlots(AX), R12
	TESTQ R9, R9
	JEQ  number
	CMPQ R9, $const_hkKindString
	JEQ  string
	CMPQ R9, $63
	JHI  handoff
	MOVQ $const_hkIdentityKinds, R13
	BTQ  R9, R13
	JCC  handoff
ident:
	TESTQ BX, BX
	JEQ  absent
	MOVQ (SI)(R12*1), R13
	CMPQ R13, R9
	JNE  iother
	CMPQ 8(SI)(R12*1), R10
	JEQ  present
	JMP  inext
iother:
	CMPQ R13, $const_hkKindMissing
	JEQ  handoff
	CMPQ R13, $const_hkKindElemDesc
	JEQ  handoff
inext:
	ADDQ $16, R12
	DECQ BX
	JMP  ident
number:
	MOVQ R10, X0
	UCOMISD X0, X0
	JPS  nan
nloop:
	TESTQ BX, BX
	JEQ  absent
	MOVQ (SI)(R12*1), R13
	TESTQ R13, R13
	JNE  nother
	MOVSD 8(SI)(R12*1), X1
	UCOMISD X0, X1
	JPS  nnext
	JEQ  present
	JMP  nnext
nother:
	CMPQ R13, $const_hkKindMissing
	JEQ  handoff
	CMPQ R13, $const_hkKindElemDesc
	JEQ  handoff
	CMPQ R13, $const_hkKindSmi
	JEQ  handoff
nnext:
	ADDQ $16, R12
	DECQ BX
	JMP  nloop
nan:
	TESTQ BX, BX
	JEQ  absent
	MOVQ (SI)(R12*1), R13
	TESTQ R13, R13
	JNE  nanother
	MOVSD 8(SI)(R12*1), X1
	UCOMISD X1, X1
	JPS  present
	JMP  nannext
nanother:
	CMPQ R13, $const_hkKindMissing
	JEQ  handoff
	CMPQ R13, $const_hkKindElemDesc
	JEQ  handoff
nannext:
	ADDQ $16, R12
	DECQ BX
	JMP  nan
string:
	// R10: the search string's flat cell, a flattened rope's left.
	CMPB (SI)(R10*1), $const_hkTagConsString
	JNE  sloop
	CMPL const_hkConsRight(SI)(R10*1), $0
	JNE  handoff
	MOVL const_hkConsLeft(SI)(R10*1), R10
sloop:
	TESTQ BX, BX
	JEQ  absent
	MOVQ (SI)(R12*1), R13
	CMPQ R13, $const_hkKindString
	JEQ  scmp
	CMPQ R13, $const_hkKindMissing
	JEQ  handoff
	CMPQ R13, $const_hkKindElemDesc
	JEQ  handoff
	JMP  snext
scmp:
	// R13: the element's flat cell.
	MOVL 8(SI)(R12*1), R13
	CMPQ R13, R10
	JEQ  present
	CMPB (SI)(R13*1), $const_hkTagConsString
	JNE  sflat
	CMPL const_hkConsRight(SI)(R13*1), $0
	JNE  handoff
	MOVL const_hkConsLeft(SI)(R13*1), R13
	CMPQ R13, R10
	JEQ  present
sflat:
	// Two interned strings differ; else the lengths, then the bytes.
	MOVWLZX const_hkStrAux(SI)(R13*1), CX
	ANDW const_hkStrAux(SI)(R10*1), CX
	TESTL $const_hkStrInterned, CX
	JNE  snext
	MOVL const_hkBody(SI)(R13*1), CX
	CMPL CX, const_hkBody(SI)(R10*1)
	JNE  snext
	LEAQ const_hkStrBytes(R13), R13
	LEAQ const_hkStrBytes(R10), R8
sbytes:
	TESTQ CX, CX
	JEQ  present
	MOVBLZX (SI)(R13*1), R9
	CMPB R9, (SI)(R8*1)
	JNE  snext
	INCQ R13
	INCQ R8
	DECQ CX
	JMP  sbytes
snext:
	ADDQ $16, R12
	DECQ BX
	JMP  sloop
packed8:
	TESTL $const_hkElemDouble, CX
	JEQ  handoff
	TESTQ R9, R9
	JNE  absent
	LEAQ const_hkElemSlots8(AX), R12
	MOVQ R10, X0
	UCOMISD X0, X0
	JPS  dnan
dloop:
	TESTQ BX, BX
	JEQ  absent
	MOVSD (SI)(R12*1), X1
	UCOMISD X0, X1
	JPS  dnext
	JEQ  present
dnext:
	ADDQ $8, R12
	DECQ BX
	JMP  dloop
dnan:
	TESTQ BX, BX
	JEQ  absent
	MOVSD (SI)(R12*1), X1
	UCOMISD X1, X1
	JPS  present
	ADDQ $8, R12
	DECQ BX
	JMP  dnan
present:
	MOVL $1, R9
	JMP  answer
absent:
	XORL R9, R9
answer:
	OUTSLOT(AX)
	MOVQ $const_hkKindBool, (AX)
	MOVQ R9, 8(AX)
	JMP  R11
handoff:
	HANDOFF

// handGetIter: R[a] = GetIterator(R[b]) for an array whose iteration is the intrinsic one, with c's
// bit 1 its next into R[a+1] (hand_arm64.s's handGetIter). R8: the module's for-of table cell's ref,
// in BX; X1 keeps slot a's displacement and X2 c's bit 1.
TEXT ·handGetIter(SB), NOSPLIT|NOFRAME, $0-0
	MOVL R8, BX
	SLOTS
	MOVQ R10, X1
	MOVQ CX, R12
	SHRQ $32, R12
	ANDQ $2, R12
	MOVQ R12, X2
	CMPL const_hkForOfArmed(SI)(BX*1), $0
	JEQ  handoff
	CMPQ (DI)(R8*1), $const_hkKindObject
	JNE  handoff
	MOVL 8(DI)(R8*1), R13
	MOVL const_hkObjInt(SI)(R13*1), AX
	TESTL AX, AX
	JEQ  coll
	CMPB (SI)(AX*1), $const_hkTagElements
	JNE  handoff
	MOVL const_hkObjProto(SI)(R13*1), AX
	CMPL AX, const_hkForOfArrayProto(SI)(BX*1)
	JNE  handoff
	CMPL const_hkObjCount(SI)(R13*1), $0
	JNE  handoff
	MOVL const_hkForOfIterProto(SI)(BX*1), R12
	TESTL $const_hkForOfPatched, const_hkObjFlags(SI)(R12*1)
	JNE  handoff
	CMPL const_hkForOfNextFn(SI)(BX*1), $0
	JEQ  handoff
	// AX: the iterator, R9 its boxes.
rebump:
	MOVQ const_hkHeapNext(SI), AX
	LEAQ const_hkObj4Total(AX), R9
	LEAQ (3*const_hkBoxTotal)(R9), CX
	CMPQ CX, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ CX, const_hkHeapNext(SI)
	MOVQ $const_hkObj4Header, CX
	MOVQ CX, (SI)(AX*1)
	MOVQ $0, 8(SI)(AX*1)
	MOVQ $0, 16(SI)(AX*1)
	MOVQ $0, 24(SI)(AX*1)
	LEAQ const_hkEntriesStart(AX), CX
	MOVL $4, R8
gzero:
	MOVQ $0, (SI)(CX*1)
	ADDQ $const_hkPropEntry, CX
	DECQ R8
	JNE  gzero
	MOVL $3, const_hkObjCount(SI)(AX*1)
	MOVL R12, const_hkObjProto(SI)(AX*1)
	// The slots: each its key, its flags and a box, the boxes' values 0.
	MOVL const_hkForOfNextFn(SI)(BX*1), R12
	LEAQ const_hkForOfArrayKeys(BX), BX
	LEAQ const_hkEntriesStart(AX), CX
	MOVL $3, R8
gslot:
	MOVSS (SI)(BX*1), X0
	MOVSS X0, (SI)(CX*1)
	MOVL $const_hkPrivSlot, 4(SI)(CX*1)
	MOVQ $const_hkKindBox, 8(SI)(CX*1)
	MOVQ R9, 16(SI)(CX*1)
	MOVQ $const_hkBoxHeader, R10
	MOVQ R10, (SI)(R9*1)
	MOVQ $0, 8(SI)(R9*1)
	MOVQ $0, 16(SI)(R9*1)
	ADDQ $4, BX
	ADDQ $const_hkPropEntry, CX
	ADDQ $const_hkBoxTotal, R9
	DECQ R8
	JNE  gslot
	// The first box holds the array.
	SUBQ $(3*const_hkBoxTotal), R9
	MOVQ $const_hkKindObject, 8(SI)(R9*1)
	MOVQ R13, 16(SI)(R9*1)
	MOVQ X1, R10
	MOVQ $const_hkKindObject, (DI)(R10*1)
	MOVQ AX, 8(DI)(R10*1)
	MOVQ X2, CX
	TESTQ CX, CX
	JEQ  done
	MOVQ $const_hkKindFunction, 16(DI)(R10*1)
	MOVQ R12, 24(DI)(R10*1)
done:
	JMP  R11
coll:
	// A Map or Set iterator of the table's protocols (hand_arm64.s): itself; CX its next.
	CMPL const_hkObjCount(SI)(R13*1), $3
	JNE  handoff
	MOVL const_hkObjProto(SI)(R13*1), AX
	CMPL AX, const_hkForOfMapIterP(SI)(BX*1)
	JNE  setit
	LEAQ const_hkForOfMapKeys(BX), R9
	MOVL const_hkForOfMapNext(SI)(BX*1), CX
	JMP  brand
setit:
	CMPL AX, const_hkForOfSetIterP(SI)(BX*1)
	JNE  handoff
	LEAQ const_hkForOfSetKeys(BX), R9
	MOVL const_hkForOfSetNext(SI)(BX*1), CX
brand:
	TESTL AX, AX
	JEQ  handoff
	TESTL CX, CX
	JEQ  handoff
	CMPL const_hkForOfSetProto(SI)(BX*1), $0
	JEQ  handoff
	TESTL $const_hkForOfPatched, const_hkObjFlags(SI)(AX*1)
	JNE  handoff
	ITERSLOT(0, 0, AX)
	ITERSLOT(24, 4, AX)
	ITERSLOT(48, 8, AX)
	MOVQ $const_hkKindObject, (DI)(R10*1)
	MOVQ R13, 8(DI)(R10*1)
	TESTQ R12, R12
	JEQ  done
	MOVQ $const_hkKindFunction, 16(DI)(R10*1)
	MOVQ CX, 24(DI)(R10*1)
	JMP  R11
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// DIRECT, PLAIN and GETTERIS are hand_arm64.s's, refs arena offsets addressed through SI, with CX
// scratch.
#define DIRECT(obj, cnt) \
	MOVL const_hkObjCount(SI)(obj*1), cnt; \
	IMUL3Q $const_hkPropEntry, cnt, CX; \
	ADDQ $const_hkEntriesStart, CX; \
	CMPL CX, const_hkCellSize(SI)(obj*1); \
	JHI  handoff

#define PLAIN(obj) \
	CMPB (SI)(obj*1), $const_hkTagObject; \
	JNE  handoff; \
	CMPL const_hkObjInt(SI)(obj*1), $0; \
	JNE  handoff

#define GETTERIS(e, g) \
	MOVL 4(SI)(e*1), CX; \
	ANDL $const_hkPropNotData, CX; \
	CMPL CX, $const_hkPropAccessor; \
	JNE  handoff; \
	MOVL (const_hkPropValue+8)(SI)(e*1), CX; \
	CMPQ const_hkBody(SI)(CX*1), $const_hkKindFunction; \
	JNE  handoff; \
	CMPL g, (const_hkBody+8)(SI)(CX*1); \
	JNE  handoff

// handTraceSync: TracingChannel.prototype.traceSync with no subscribers (js.FastTraceSync), a forward
// to handCallJS: hand_arm64.s's handTraceSync. X1 keeps the operands, X0 the frame's displacement
// and X2 the prototype's slot while the checks use CX and R8.
TEXT ·handTraceSync(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R9
	SHRQ $32, R9
	ANDQ $0xFFFF, R9
	JEQ  handoff
	MOVQ CX, X1
	FASTDATA(AX, 11)
	MOVQ R8, X0
	// BX: the name hasSubscribers. Each prototype's walk: R10 the block, R13 its entry, R12 the
	// entries left, CX the block's direct end and R9 its link to the next block.
	MOVL (const_hkElemSlots+6*16+8)(SI)(AX*1), BX
	MOVQ $(const_hkElemSlots+7*16+8), R8
	MOVQ R8, X2
proto:
	MOVQ X2, R8
	ADDQ AX, R8
	MOVL (SI)(R8*1), R10
	MOVL const_hkObjCount(SI)(R10*1), R12
	CMPQ R12, $const_hkPrivScanMax
	JHI  handoff
	MOVL const_hkCellSize(SI)(R10*1), R9
	LEAQ (const_hkEntriesStart+const_hkDirectProps*const_hkPropEntry)(R10), CX
	CMPL R9, $const_hkObjTotal
	JEQ  cellend
	LEAQ (const_hkEntriesStart+const_hkFnDirect*const_hkPropEntry)(R10), CX
	CMPL R9, $const_hkFnObjTotal
	JEQ  cellend
	LEAQ (R10)(R9*1), CX
cellend:
	LEAQ const_hkEntriesStart(R10), R13
	MOVL $const_hkObjNext, R9
entry:
	TESTQ R12, R12
	JEQ  handoff
	LEAQ const_hkPropEntry(R13), R8
	CMPQ R8, CX
	JHI  nextblock
	CMPL BX, (SI)(R13*1)
	JEQ  found
	ADDQ $const_hkPropEntry, R13
	DECQ R12
	JMP  entry
nextblock:
	LEAQ (R10)(R9*1), R8
	MOVL (SI)(R8*1), R10
	TESTL R10, R10
	JEQ  handoff
	LEAQ const_hkExtEntries(R10), R13
	LEAQ (const_hkExtEntries+const_hkExtProps*const_hkPropEntry)(R10), CX
	MOVL $const_hkExtNext, R9
	JMP  entry
found:
	// The getter the entry must hold is the next slot's.
	MOVQ X2, R8
	ADDQ AX, R8
	MOVL 16(SI)(R8*1), R9
	GETTERIS(R13, R9)
	MOVQ X2, R8
	CMPQ R8, $(const_hkElemSlots+9*16+8)
	JEQ  receiver
	MOVQ $(const_hkElemSlots+9*16+8), R8
	MOVQ R8, X2
	JMP  proto
receiver:
	MOVQ X0, R8
	// The receiver, R10.
	CMPQ (DI)(R8*1), $const_hkKindObject
	JNE  handoff
	MOVL 8(DI)(R8*1), R10
	PLAIN(R10)
	DIRECT(R10, R12)
	CMPQ R12, $5
	JNE  handoff
	MOVL const_hkObjProto(SI)(R10*1), R9
	CMPL R9, (const_hkElemSlots+7*16+8)(SI)(AX*1)
	JNE  handoff
	// Each channel: R13 its entry, R9 its name's slot, R12 the channels left.
	LEAQ const_hkEntriesStart(R10), R13
	LEAQ (const_hkElemSlots+16+8)(AX), R9
	MOVQ $5, R12
chan:
	MOVL (SI)(R9*1), CX
	CMPL CX, (SI)(R13*1)
	JNE  handoff
	TESTL $const_hkPropNotData, 4(SI)(R13*1)
	JNE  handoff
	MOVQ const_hkPropValue(SI)(R13*1), CX
	CMPQ CX, $const_hkKindUndef
	JEQ  nextch
	CMPQ CX, $const_hkKindNull
	JEQ  nextch
	CMPQ CX, $const_hkKindObject
	JNE  handoff
	MOVL (const_hkPropValue+8)(SI)(R13*1), R10
	PLAIN(R10)
	MOVL const_hkObjProto(SI)(R10*1), CX
	CMPL CX, (const_hkElemSlots+9*16+8)(SI)(AX*1)
	JNE  handoff
	DIRECT(R10, R8)
	ADDQ $const_hkEntriesStart, R10
own:
	TESTQ R8, R8
	JEQ  nextch
	CMPL BX, (SI)(R10*1)
	JEQ  handoff
	ADDQ $const_hkPropEntry, R10
	DECQ R8
	JMP  own
nextch:
	ADDQ $const_hkPropEntry, R13
	ADDQ $16, R9
	DECQ R12
	JNE  chan
	// The forward: fn in X3, thisArg (undefined when missing) in X2, the arguments past it from R8+32.
	MOVQ X0, R8
	MOVQ X1, CX
	MOVOU 32(DI)(R8*1), X3
	MOVQ CX, R9
	SHRQ $32, R9
	ANDQ $0xFFFF, R9
	CMPQ R9, $3
	JCS  few
	MOVOU 64(DI)(R8*1), X2
	MOVQ $(3<<32), R9
	SUBQ R9, CX
	ADDQ $48, R8
	JMP  ·handCallJS(SB)
few:
	MOVQ $const_hkKindUndef, R9
	MOVQ R9, X2
	MOVQ $0xFFFF00000000, R9
	NOTQ R9
	ANDQ R9, CX
	JMP  ·handCallJS(SB)
handoff:
	HANDOFF

// RELINDEX is hand_arm64.s's for a length in R13, BX scratch.
#define RELINDEX(x) \
	LEAQ (R13)(x*1), BX; \
	TESTQ x, x; \
	CMOVQLT BX, x; \
	XORL BX, BX; \
	TESTQ x, x; \
	CMOVQLT BX, x; \
	CMPQ x, R13; \
	CMOVQGT R13, x

// handContExchange: the continuation-preserved data replaced by the first argument (undefined when
// none); the answer the data it replaced.
TEXT ·handContExchange(SB), NOSPLIT|NOFRAME, $0-0
	MOVOU const_hkContinuation(SI), X1
	MOVQ CX, R9
	SHRQ $32, R9
	TESTW R9, R9
	JEQ  none
	MOVOU 32(DI)(R8*1), X0
	MOVOU X0, const_hkContinuation(SI)
	JMP  done
none:
	MOVQ $const_hkKindUndef, const_hkContinuation(SI)
	MOVQ $0, const_hkContinuation+8(SI)
done:
	OUTSLOT(AX)
	MOVOU X1, (AX)
	JMP  R11

// handRealmBack: the return stub's switch back from a callee the call kernel entered in another realm
// (RealmReturnBit) to the caller's, which the record's word1 R10 names in bits 48-55: the running
// realm's table entry takes the header's realm words and the caller's realm's gives them. Back to R11;
// AX, DI and R10 kept.
TEXT ·handRealmBack(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ R10, R8
	SHRQ $48, R8
	ANDQ $0xFF, R8
	MOVBLZX const_hkRealm(SI), R9
	MOVL const_hkRealmTab(SI), R12
	LEAQ const_hkBody(SI)(R12*1), R12
	MOVQ R8, R13
	SHLQ $const_hkRealmTabShift, R13
	ADDQ R12, R13
	SHLQ $const_hkRealmTabShift, R9
	ADDQ R9, R12
	REALMSWAP(R12, R13, CX)
	MOVB R8, const_hkRealm(SI)
	JMP  R11

// handStringCall: String called as a function (HandStringCall): hand_arm64.s's handStringCall.
TEXT ·handStringCall(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R9
	SHRQ $32, R9
	TESTW R9, R9
	JEQ  handoff
	CMPQ 32(DI)(R8*1), $const_hkKindString
	JNE  handoff
	MOVOU 32(DI)(R8*1), X0
	OUTSLOT(AX)
	MOVOU X0, (AX)
	JMP  R11
handoff:
	HANDOFF

// handStrCall: OpStrCall (HandStrCall), the global box cache cell's ref in R8: hand_arm64.s's
// handStrCall.
TEXT ·handStrCall(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R9
	SHRQ $16, R9
	ANDQ $0xFFFF, R9
	SHLQ $4, R9
	MOVQ CX, R10
	SHRQ $32, R10
	ANDQ $0xFFFF, R10
	LEAQ (R8)(R10*8), R10
	MOVL const_hkGCacheSeen(SI)(R10*1), AX
	ANDL $const_hkGCacheDataMask, AX
	CMPL AX, const_hkGCacheGen(SI)(R8*1)
	JEQ  binding
	MOVL const_hkGCacheGen(SI)(R8*1), AX
	ORL  $const_hkGCacheForwardBits, AX
	CMPL AX, const_hkGCacheSeen(SI)(R10*1)
	JNE  handoff
binding:
	MOVL const_hkGCacheBox(SI)(R10*1), AX
	CMPQ const_hkBody(SI)(AX*1), $const_hkKindFunction
	JNE  handoff
	MOVL (const_hkBody+8)(SI)(AX*1), AX
	MOVL const_hkObjInt(SI)(AX*1), AX
	TESTL AX, AX
	JEQ  handoff
	CMPB (SI)(AX*1), $const_hkTagFuncCell
	JNE  handoff
	CMPL const_hkFuncKind(SI)(AX*1), $const_hkFuncKindHost
	JNE  handoff
	MOVL const_hkFuncFlags(SI)(AX*1), AX
	SHRL $const_hkNativeShift, AX
	CMPL AX, $(const_hkHandStringCall+1)
	JNE  handoff
	CMPQ (DI)(R9*1), $const_hkKindString
	JNE  other
	MOVOU (DI)(R9*1), X0
	OUTSLOT(R10)
	MOVOU X0, (R10)
	JMP  R11
other:
	JMP  ·handToString(SB)
handoff:
	HANDOFF

// handArrayCtor: Array called or constructed (HandArrayCtor), R8 the call's this slot's displacement:
// hand_arm64.s's handArrayCtor.
TEXT ·handArrayCtor(SB), NOSPLIT|NOFRAME, $0-0
	// R10: the constructor's own "prototype".
	MOVL const_hkPrototypeKey(SI), R9
	TESTL R9, R9
	JEQ  handoff
	MOVL 24(DI)(R8*1), AX
	MOVL const_hkObjCount(SI)(AX*1), R13
	CMPQ R13, $const_hkFnDirect
	JLS  scan
	MOVL $const_hkFnDirect, R13
scan:
	LEAQ const_hkEntriesStart(AX), R10
look:
	TESTQ R13, R13
	JEQ  handoff
	CMPL (SI)(R10*1), R9
	JEQ  found
	ADDQ $const_hkPropEntry, R10
	DECQ R13
	JMP  look
found:
	TESTL $const_hkPropNotData, 4(SI)(R10*1)
	JNE  handoff
	CMPQ const_hkPropValue(SI)(R10*1), $const_hkKindObject
	JNE  handoff
	MOVL const_hkPropValue+8(SI)(R10*1), R10
	// R12: the element count, BX the format, R8 the first item's displacement (-1 for holes).
	MOVQ CX, R12
	SHRQ $32, R12
	ANDQ $0xFFFF, R12
	ADDQ $32, R8
	CMPQ R12, $1
	JNE  items
	CMPQ (DI)(R8*1), $0
	JNE  items
	MOVSD 8(DI)(R8*1), X0
	CVTTSD2SQ X0, R12
	CVTSQ2SD R12, X1
	UCOMISD X0, X1
	JNE  handoff
	JPS  handoff
	TESTQ R12, R12
	JLT  handoff
	CMPQ R12, $const_hkNewArrayMax
	JHI  handoff
	MOVQ $-1, R8
	XORL BX, BX
	TESTQ R12, R12
	JEQ  sized
	MOVL $const_hkElemFmtHoley, BX
	JMP  sized
items:
	CMPQ R12, $const_hkNewArrayMax
	JHI  handoff
	XORL BX, BX
	TESTQ R12, R12
	JEQ  sized
	MOVL $const_hkElemFmtDouble, BX
	MOVQ R8, R9
	MOVQ R12, R13
kinds:
	MOVQ (DI)(R9*1), AX
	CMPQ AX, $const_hkKindSmi
	JEQ  handoff
	TESTQ AX, AX
	JEQ  number
	MOVL $const_hkElemFmtHoley, BX
number:
	ADDQ $16, R9
	DECQ R13
	JNE  kinds
sized:
	// AX: the object, R9 the elements cell, R13 its size.
	MOVQ R12, R13
	SHLQ $4, R13
	ADDQ $const_hkElemCellBase, R13
rebump:
	MOVQ const_hkHeapNext(SI), AX
	LEAQ const_hkExoObjTotal(AX), R9
	LEAQ (R9)(R13*1), CX
	CMPQ CX, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ CX, const_hkHeapNext(SI)
	MOVQ R13, CX
	SHLQ $32, CX
	MOVQ BX, R13
	SHLQ $24, R13
	ORQ  R13, CX
	ORQ  $const_hkTagElements, CX
	MOVQ CX, (SI)(R9*1)
	MOVQ R12, CX
	SHLQ $32, CX
	ORQ  R12, CX
	MOVQ CX, 8(SI)(R9*1)
	MOVQ $0, 16(SI)(R9*1)
	MOVQ $const_hkExoObjHeader, CX
	MOVQ CX, (SI)(AX*1)
	MOVQ $0, 8(SI)(AX*1)
	MOVQ $0, 16(SI)(AX*1)
	MOVQ $0, 24(SI)(AX*1)
	MOVQ $0, const_hkEntriesStart(SI)(AX*1)
	MOVL R10, const_hkObjProto(SI)(AX*1)
	MOVL R9, const_hkObjInt(SI)(AX*1)
	// The slots: CX walks them, R8 the items, R13 counts.
	LEAQ 24(R9), CX
	MOVQ R12, R13
	CMPQ R8, $-1
	JEQ  holes
	CMPL BX, $const_hkElemFmtDouble
	JEQ  doubles
pairs:
	TESTQ R13, R13
	JEQ  done
	MOVOU (DI)(R8*1), X0
	MOVOU X0, (SI)(CX*1)
	ADDQ $16, R8
	ADDQ $16, CX
	DECQ R13
	JMP  pairs
doubles:
	// The pad word, the payloads, and the rest of the slot region zeroed.
	MOVQ $0, (SI)(CX*1)
	ADDQ $8, CX
payload:
	TESTQ R13, R13
	JEQ  rest
	MOVQ 8(DI)(R8*1), BX
	MOVQ BX, (SI)(CX*1)
	ADDQ $16, R8
	ADDQ $8, CX
	DECQ R13
	JMP  payload
rest:
	LEAQ -1(R12), R13
clear:
	TESTQ R13, R13
	JEQ  done
	MOVQ $0, (SI)(CX*1)
	ADDQ $8, CX
	DECQ R13
	JMP  clear
holes:
	TESTQ R13, R13
	JEQ  done
	MOVQ $const_hkKindMissing, (SI)(CX*1)
	MOVQ $0, 8(SI)(CX*1)
	ADDQ $16, CX
	DECQ R13
	JMP  holes
done:
	OUTSLOT(CX)
	MOVQ $const_hkKindObject, (CX)
	MOVQ AX, 8(CX)
	JMP  R11
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handSuperCallSpread: OpSuperCallSpread (hand.go's HandSuperCallSpread), R10 the derived
// constructor's this slot's displacement, kept for handSuperCall. R8: slot b's displacement, then
// slot a+1's; R9 the elements, BX their count, AX the copy's end, R13 the count left.
TEXT ·handSuperCallSpread(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R8
	SHRQ $16, R8
	ANDQ $0xFFFF, R8
	SHLQ $4, R8
	CMPQ (DI)(R8*1), $const_hkKindObject
	JNE  handoff
	MOVL 8(DI)(R8*1), R9
	MOVL const_hkObjInt(SI)(R9*1), R9
	TESTL R9, R9
	JEQ  handoff
	CMPB (SI)(R9*1), $const_hkTagElements
	JNE  handoff
	MOVL const_hkElemLength(SI)(R9*1), BX
	CMPL BX, const_hkElemCap(SI)(R9*1)
	JHI  handoff
	MOVQ CX, AX
	SHRQ $32, AX
	ANDQ $0xFFFF, AX
	CMPQ BX, AX
	JHI  handoff
	MOVQ CX, R8
	ANDQ $0xFFFF, R8
	INCQ R8
	SHLQ $4, R8
	LEAQ const_hkElemCellBase(SI)(R9*1), R9
	LEAQ (DI)(R8*1), AX
	MOVQ BX, R13
	MOVBLZX const_hkElemFmt-const_hkElemCellBase(R9), R12
	CMPQ R12, $const_hkElemFmtHoley
	JLS  copy
	CMPQ R12, $const_hkElemFmtDouble
	JEQ  dcopy
	CMPQ R12, $const_hkElemFmtInt32
	JNE  handoff
icopy:
	TESTQ R13, R13
	JEQ  call
	CVTSQ2SD 8(R9), X0
	MOVQ $const_hkKindNumber, (AX)
	MOVSD X0, 8(AX)
	ADDQ $8, R9
	ADDQ $16, AX
	DECQ R13
	JMP  icopy
dcopy:
	TESTQ R13, R13
	JEQ  call
	MOVQ 8(R9), R12
	MOVQ $const_hkKindNumber, (AX)
	MOVQ R12, 8(AX)
	ADDQ $8, R9
	ADDQ $16, AX
	DECQ R13
	JMP  dcopy
copy:
	TESTQ R13, R13
	JEQ  call
	MOVQ (R9), R12
	CMPQ R12, $const_hkKindMissing
	JEQ  handoff
	CMPQ R12, $const_hkKindElemDesc
	JEQ  handoff
	MOVOU (R9), X0
	MOVOU X0, (AX)
	ADDQ $16, R9
	ADDQ $16, AX
	DECQ R13
	JMP  copy
call:
	ANDQ $0xFFFF, CX
	SHRQ $4, R8
	SHLQ $16, R8
	ORQ  R8, CX
	SHLQ $32, BX
	ORQ  BX, CX
	JMP  ·handSuperCall(SB)
handoff:
	HANDOFF

// handSuperCall: super(R[b], ..., R[b+c-1]) into slot a (HandSuperCall), R10 the displacement of the
// derived constructor's this slot: hand_arm64.s's handSuperCall, the arguments R8+32 past the window.
TEXT ·handSuperCall(SB), NOSPLIT|NOFRAME, $0-0
	CMPQ (DI)(R10*1), $const_hkKindMissing
	JNE  handoff
	CMPQ 16(DI)(R10*1), $const_hkKindFunction
	JNE  handoff
	CMPQ 32(DI)(R10*1), $const_hkKindFunction
	JNE  handoff
	// R12: the super-constructor.
	MOVL 24(DI)(R10*1), AX
	MOVL const_hkObjProto(SI)(AX*1), R12
	TESTL R12, R12
	JEQ  handoff
	// BX: new.target's own "prototype", among its direct ones: one whose cell has room for fewer than
	// a function's (born with its length and name deferred) hands off.
	MOVL 40(DI)(R10*1), AX
	CMPL const_hkCellSize(SI)(AX*1), $const_hkFnObjTotal
	JCS  handoff
	MOVL const_hkPrototypeKey(SI), R13
	LEAQ const_hkEntriesStart(AX), R8
	MOVL const_hkObjCount(SI)(AX*1), R9
	CMPQ R9, $const_hkFnDirect
	JLS  protoscan
	MOVL $const_hkFnDirect, R9
protoscan:
	TESTQ R9, R9
	JEQ  handoff
	CMPL (SI)(R8*1), R13
	JEQ  protofound
	ADDQ $const_hkPropEntry, R8
	DECQ R9
	JMP  protoscan
protofound:
	TESTL $(const_hkPropAccessor|const_hkPropHidden), 4(SI)(R8*1)
	JNE  handoff
	CMPQ const_hkPropValue(SI)(R8*1), $const_hkKindObject
	JNE  handoff
	MOVL (const_hkPropValue+8)(SI)(R8*1), BX
	MOVL const_hkObjInt(SI)(R12*1), AX
	TESTL AX, AX
	JEQ  handoff
	CMPB (SI)(AX*1), $const_hkTagFuncCell
	JNE  handoff
	CMPL const_hkFuncKind(SI)(AX*1), $const_hkFuncKindHost
	JEQ  host
	CMPL const_hkFuncKind(SI)(AX*1), $const_hkFuncKindJS
	JNE  handoff
	TESTL $const_hkLazyTail, const_hkFuncFlags(SI)(AX*1)
	JNE  handoff
	MOVL const_hkFuncTarget(SI)(AX*1), AX
	CMPL AX, const_hkFnTab+4(SI)
	JCC  handoff
	SHLQ $const_hkFnTabShift, AX
	MOVL const_hkFnTab(SI), R9
	ADDQ AX, R9
	ADDQ SI, R9
	CMPQ (R9), $0
	JEQ  handoff
	MOVL const_hkObjInt(SI)(R12*1), AX
	TESTL $const_hkDerivedEnter, const_hkFuncFlags(SI)(AX*1)
	JNE  sderived
	TESTL $const_hkFnPlainCtor, const_hkFnTabFlags(R9)
	JEQ  handoff
	// AX: the instance, as handNewObject births one.
	// A derived new.target's first super call is Go's, which notes its root (noteDerived).
	// R13: the instance's direct capacity, new.target's (derivedInstanceCap).
	MOVL 40(DI)(R10*1), R9
	MOVL const_hkObjInt(SI)(R9*1), R9
	TESTL R9, R9
	JEQ  plain
	CMPB (SI)(R9*1), $const_hkTagFuncCell
	JNE  plain
	CMPL const_hkFuncKind(SI)(R9*1), $const_hkFuncKindJS
	JNE  plain
	MOVL const_hkFuncFlags(SI)(R9*1), R13
	TESTL $const_hkDerivedChecked, R13
	JEQ  plain
	SHRL $const_hkCtorCapShift, R13
	JEQ  handoff
	JMP  rebump
plain:
	MOVL $const_hkSuperCap, R13
rebump:
	IMUL3Q $const_hkPropEntry, R13, R9
	ADDQ $const_hkEntriesStart, R9
	MOVQ const_hkHeapNext(SI), AX
	LEAQ (AX)(R9*1), R8
	CMPQ R8, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ R8, const_hkHeapNext(SI)
	SHLQ $32, R9
	ORQ  $const_hkTagObject, R9
	MOVQ R9, (SI)(AX*1)
	MOVQ $0, 8(SI)(AX*1)
	MOVQ $0, 16(SI)(AX*1)
	MOVQ $0, 24(SI)(AX*1)
	LEAQ const_hkEntriesStart(AX), R9
	MOVQ R13, R8
izero:
	MOVQ $0, (SI)(R9*1)
	ADDQ $const_hkPropEntry, R9
	DECQ R8
	JNE  izero
	MOVL BX, const_hkObjProto(SI)(AX*1)
	// new.target's root (value.FuncCtorShapeOff, noteDerived) of this capacity, while it is its
	// prototype's.
	MOVL 40(DI)(R10*1), R9
	MOVL const_hkObjInt(SI)(R9*1), R9
	TESTL R9, R9
	JEQ  sshaped
	CMPB (SI)(R9*1), $const_hkTagFuncCell
	JNE  sshaped
	MOVL const_hkFuncCtorShape(SI)(R9*1), R9
	TESTL R9, R9
	JEQ  sshaped
	CMPL const_hkShapeProto(SI)(R9*1), BX
	JNE  sshaped
	LEAQ (const_hkSuperLayout-const_hkSuperCap)(R13), R8
	CMPL const_hkShapeLayout(SI)(R9*1), R8
	JNE  sshaped
	MOVL R9, const_hkObjShape(SI)(AX*1)
sshaped:
	MOVQ CX, R9
	ANDQ $0xFFFF, R9
	SHLQ $4, R9
	MOVQ $const_hkKindObject, (DI)(R9*1)
	MOVQ AX, 8(DI)(R9*1)
	MOVOU (DI)(R9*1), X2
	MOVQ $const_hkKindFunction, R13
	MOVQ R13, X3
	MOVQ R12, X4
	PUNPCKLQDQ X4, X3
	MOVQ CX, R8
	SHRQ $16, R8
	ANDQ $0xFFFF, R8
	SHLQ $4, R8
	SUBQ $32, R8
	BTSQ $48, CX
	JMP  ·handCallJS(SB)
sderived:
	// A derived super-constructor of the running realm, entered with this unbound as handConstruct
	// enters one, new.target the frame's (X5, for handCallJS's frame).
	MOVBLZX const_hkFnTabFlags+1(R9), AX
	CMPB AL, const_hkRealm(SI)
	JNE  handoff
	MOVOU 32(DI)(R10*1), X5
	MOVQ CX, R9
	ANDQ $0xFFFF, R9
	SHLQ $4, R9
	MOVQ $const_hkKindMissing, (DI)(R9*1)
	MOVQ $0, 8(DI)(R9*1)
	MOVOU (DI)(R9*1), X2
	MOVQ $const_hkKindFunction, R13
	MOVQ R13, X3
	MOVQ R12, X4
	PUNPCKLQDQ X4, X3
	MOVQ CX, R8
	SHRQ $16, R8
	ANDQ $0xFFFF, R8
	SHLQ $4, R8
	SUBQ $32, R8
	BTSQ $48, CX
	BTSQ $50, CX
	JMP  ·handCallJS(SB)
host:
	MOVL const_hkFuncFlags(SI)(AX*1), AX
	SHRL $const_hkNativeShift, AX
	DECL AX
	CMPL AX, $const_hkHandMapNew
	JEQ  hrun
	CMPL AX, $const_hkHandSetNew
	JEQ  hrun
	CMPL AX, $const_hkHandWeakMapNew
	JEQ  hrun
	CMPL AX, $const_hkHandWeakSetNew
	JNE  handoff
hrun:
	// R8: the copy's this slot past the out slot, a displacement from the window.
	MOVQ const_hkStackSP(SI), R9
	LEAQ (const_hkFrameHeader+48)(R9), R13
	CMPQ R13, const_hkStackLimit(SI)
	JHI  handoff
	LEAQ const_hkFrameHeader(SI)(R9*1), R8
	SUBQ DI, R8
	MOVOU 32(DI)(R10*1), X0
	MOVOU X0, 16(DI)(R8*1)
	MOVQ CX, R9
	SHRQ $32, R9
	TESTW R9, R9
	JEQ  hgo
	MOVQ CX, R9
	SHRQ $16, R9
	ANDQ $0xFFFF, R9
	SHLQ $4, R9
	MOVOU (DI)(R9*1), X0
	MOVOU X0, 32(DI)(R8*1)
hgo:
	BTSQ $48, CX
	MOVQ const_hkJitCore(SI), R9
	MOVQ (R9)(AX*8), R9
	JMP  R9
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handAppendSpread: OpAppendSpread, the elements of R[b] appended to the array R[a] a literal or a
// spread call is building, as opAppendSpread's dense copy, R8 the module's for-of table cell's ref.
// The source is an array of the table's Array.prototype with no own properties while the table's
// %ArrayIteratorPrototype% has its protocol latches clear and its chain is the intrinsic one (the
// pristine Array-values protocol, as handForOfGuard asks), every slot below its length, at most
// hkSpreadMax, present and no element descriptor; or a Set of the table's %Set.prototype% with no own
// properties while %SetIteratorPrototype% has the Set protocol's latch clear, whose live keys go in
// the table's order. An empty one appends nothing. The target is an
// extensible array whose length is writable, its elements 16-byte slots: they go at its length, a
// holey source marking the target holey and an unboxed double source's elements becoming Numbers, and
// the length grows by their count. A full cell is regrown first as handAppend regrows: twice the
// capacity, at least the new length and at least 4. A reference into an old cell outside the
// remembered set, a full buffer and everything else hand off before anything is written.
TEXT ·handAppendSpread(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ R8, BX
	SLOTA
	MOVQ CX, R9
	SHRQ $16, R9
	ANDQ $0xFFFF, R9
	SHLQ $4, R9
	CMPL const_hkForOfArmed(SI)(BX*1), $0
	JEQ  handoff
	CMPQ (DI)(R9*1), $const_hkKindObject
	JNE  handoff
	MOVL 8(DI)(R9*1), AX
	CMPL const_hkObjCount(SI)(AX*1), $0
	JNE  handoff
	// R9: the source's elements' ref (a Set's table), CX their count.
	MOVL const_hkObjInt(SI)(AX*1), R9
	TESTL R9, R9
	JEQ  handoff
	CMPB (SI)(R9*1), $const_hkTagElements
	JNE  set
	MOVL const_hkObjProto(SI)(AX*1), R12
	CMPL R12, const_hkForOfArrayProto(SI)(BX*1)
	JNE  handoff
	MOVL const_hkForOfIterProto(SI)(BX*1), AX
	TESTL $const_hkForOfLatches, const_hkObjFlags(SI)(AX*1)
	JNE  handoff
chain:
	MOVL const_hkObjProto(SI)(AX*1), AX
	TESTL AX, AX
	JEQ  source
	CMPL AX, const_hkForOfIteratorP(SI)(BX*1)
	JEQ  chain
	CMPL AX, const_hkForOfObjectP(SI)(BX*1)
	JEQ  chain
	JMP  handoff
source:
	MOVL const_hkElemLength(SI)(R9*1), CX
	CMPL CX, const_hkElemCap(SI)(R9*1)
	JHI  handoff
	TESTL CX, CX
	JEQ  done
	CMPL CX, $const_hkSpreadMax
	JHI  handoff
	// BX: the source's format; a holey one's slots are scanned.
	MOVBLZX const_hkElemFmt(SI)(R9*1), BX
	CMPQ BX, $const_hkElemFmtDouble
	JEQ  target
	CMPQ BX, $const_hkElemHoley
	JHI  handoff
	JNE  target
	LEAQ const_hkElemSlots(SI)(R9*1), AX
	MOVL CX, R12
scan:
	TESTL R12, R12
	JEQ  target
	MOVQ (AX), R13
	CMPQ R13, $const_hkKindMissing
	JEQ  handoff
	CMPQ R13, $const_hkKindElemDesc
	JEQ  handoff
	ADDQ $16, AX
	DECL R12
	JMP  scan
set:
	// A Set of the table's %Set.prototype% while its protocol's latch is clear: its live keys, the
	// table's size of them.
	CMPB (SI)(R9*1), $const_hkTagSetTable
	JNE  handoff
	MOVL const_hkObjProto(SI)(AX*1), R12
	MOVL const_hkForOfSetProto(SI)(BX*1), R13
	TESTL R13, R13
	JEQ  handoff
	CMPL R12, R13
	JNE  handoff
	MOVL const_hkForOfSetIterP(SI)(BX*1), R12
	TESTL $const_hkForOfPatched, const_hkObjFlags(SI)(R12*1)
	JNE  handoff
	CMPL const_hkHTStride(SI)(R9*1), $const_hkHTSetStride
	JNE  handoff
	MOVL const_hkHTSize(SI)(R9*1), CX
	TESTL CX, CX
	JEQ  done
	CMPL CX, $const_hkSpreadMax
	JHI  handoff
	MOVL $const_hkSpreadSetKeys, BX
target:
	// R10: the target, R8 its elements' ref, R13 the format they take, R12 the new length.
	CMPQ (DI)(R10*1), $const_hkKindObject
	JNE  handoff
	MOVL 8(DI)(R10*1), R10
	TESTL $const_hkDefineFlags, const_hkObjFlags(SI)(R10*1)
	JNE  handoff
	MOVL const_hkObjInt(SI)(R10*1), R8
	TESTL R8, R8
	JEQ  handoff
	CMPB (SI)(R8*1), $const_hkTagElements
	JNE  handoff
	TESTL $const_hkArrayLenRO, const_hkElemFlags(SI)(R8*1)
	JNE  handoff
	MOVBLZX const_hkElemFmt(SI)(R8*1), R13
	CMPQ R13, $const_hkElemHoley
	JHI  handoff
	CMPQ BX, $const_hkElemFmtDouble
	JEQ  fmtok
	MOVQ BX, AX
	ANDQ $const_hkElemHoley, AX
	ORQ  AX, R13
fmtok:
	MOVL const_hkElemLength(SI)(R8*1), AX
	CMPL AX, const_hkElemCap(SI)(R8*1)
	JHI  handoff
	LEAQ (AX)(CX*1), R12
	CMPQ R12, $const_hkMaxDense
	JHI  handoff
	CMPL R12, const_hkElemCap(SI)(R8*1)
	JHI  grow
	// In place: a holey source's references only into a young or remembered cell.
	TESTQ $const_hkElemHoley, BX
	JEQ  inplace
	TESTB $const_hkOld, const_hkGCFlags(SI)(R8*1)
	JEQ  inplace
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(R8*1)
	JEQ  handoff
inplace:
	MOVB R13, const_hkElemFmt(SI)(R8*1)
	MOVL R12, const_hkElemLength(SI)(R8*1)
	MOVQ R12, AX
	SUBQ CX, AX
	SHLQ $4, AX
	ADDQ R8, AX
	LEAQ const_hkElemSlots(SI)(AX*1), AX
	XORL R8, R8
	JMP  copy
grow:
	// The array takes the new cell's ref: a young or remembered array.
	TESTB $const_hkOld, const_hkGCFlags(SI)(R10*1)
	JEQ  young
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(R10*1)
	JEQ  handoff
young:
	// AX: the new capacity.
	MOVL const_hkElemCap(SI)(R8*1), AX
	SHLL $1, AX
	CMPL AX, R12
	JCC  atleast
	MOVL R12, AX
atleast:
	CMPL AX, $4
	JCC  four
	MOVL $4, AX
four:
	CMPL AX, $const_hkMaxDense
	JLS  capped
	MOVL $const_hkMaxDense, AX
capped:
	// hkScratch0: the source's format, hkScratch1 the target; BX the new cell, R10 its size.
	MOVQ BX, const_hkScratch0(SI)
	MOVQ R10, const_hkScratch1(SI)
	MOVQ AX, R10
	SHLQ $4, R10
	ADDQ $const_hkElemCellBase, R10
rebump:
	MOVQ const_hkHeapNext(SI), BX
	ADDQ BX, R10
	CMPQ R10, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ R10, const_hkHeapNext(SI)
	SUBQ BX, R10
	SHLQ $32, R10
	SHLQ $24, R13
	ORQ  R13, R10
	ORQ  $const_hkTagElements, R10
	MOVQ R10, (SI)(BX*1)
	MOVQ AX, R10
	SHLQ $32, R10
	ORQ  R12, R10
	MOVQ R10, 8(SI)(BX*1)
	MOVL const_hkElemFlags(SI)(R8*1), R10
	MOVQ R10, 16(SI)(BX*1)
	// The old slots: R8 their address, R10 the copy's, R13 their count.
	LEAQ const_hkElemSlots(SI)(R8*1), R8
	LEAQ const_hkElemSlots(SI)(BX*1), R10
	MOVQ R12, R13
	SUBQ CX, R13
old:
	TESTQ R13, R13
	JEQ  linked
	MOVOU (R8), X0
	MOVOU X0, (R10)
	ADDQ $16, R8
	ADDQ $16, R10
	DECQ R13
	JMP  old
linked:
	MOVQ const_hkScratch1(SI), R8
	MOVL BX, const_hkObjInt(SI)(R8*1)
	MOVQ R10, AX
	MOVQ BX, R8
	MOVQ const_hkScratch0(SI), BX
copy:
	// AX: the first slot appended (an address); R8 the regrown cell's ref, or 0.
	MOVQ R12, R13
	SUBQ CX, R13
	JNE  copying
	MOVQ $0, const_hkIdxFreeProto(SI)
copying:
	CMPQ BX, $const_hkElemFmtDouble
	JEQ  doubles
	TESTQ $8, BX
	JNE  keys
	LEAQ const_hkElemSlots(SI)(R9*1), R9
c16:
	TESTL CX, CX
	JEQ  copied
	MOVOU (R9), X0
	MOVOU X0, (AX)
	ADDQ $16, R9
	ADDQ $16, AX
	DECL CX
	JMP  c16
doubles:
	LEAQ const_hkElemSlots8(SI)(R9*1), R9
cd:
	TESTL CX, CX
	JEQ  copied
	MOVQ (R9), R13
	MOVQ $0, (AX)
	MOVQ R13, 8(AX)
	ADDQ $8, R9
	ADDQ $16, AX
	DECL CX
	JMP  cd
keys:
	// R9: the data region's next entry (an address), R13 the used entries left; tombstones skipped.
	MOVL const_hkHTUsed(SI)(R9*1), R13
	MOVL const_hkHTBucketCnt(SI)(R9*1), R10
	SHLQ $2, R10
	ADDQ $(const_hkHTHeaderSize+7), R10
	ANDQ $-8, R10
	ADDQ R9, R10
	LEAQ const_hkBody(SI)(R10*1), R9
key:
	TESTL CX, CX
	JEQ  copied
	TESTL R13, R13
	JEQ  copied
	CMPQ (R9), $const_hkKindMissing
	JEQ  skip
	MOVOU (R9), X0
	MOVOU X0, (AX)
	ADDQ $16, AX
	DECL CX
skip:
	ADDQ $16, R9
	DECL R13
	JMP  key
copied:
	TESTL R8, R8
	JEQ  done
	// The regrown cell's tail: holes.
	MOVL const_hkElemCap(SI)(R8*1), CX
	SUBL R12, CX
holes:
	TESTL CX, CX
	JEQ  done
	MOVQ $const_hkKindMissing, (AX)
	MOVQ $0, 8(AX)
	ADDQ $16, AX
	DECL CX
	JMP  holes
done:
	JMP  R11
refill:
	SUBQ BX, R10
	REFILL(rebump)
handoff:
	HANDOFF

// handIterStep: OpIterStep, one step of an array pattern over the iterator R[b] whose cached next
// R[b+1] is %ArrayIteratorPrototype%.next (the table's): R[a] = the value and R[c] = Bool(done), R8 the
// module's for-of table cell's ref (hand_arm64.s's handIterStep).
TEXT ·handIterStep(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ R8, BX
	SLOTS
	MOVQ R9, R12
	CMPQ (DI)(R12*1), $const_hkKindUndef
	JEQ  live
	CMPQ (DI)(R12*1), $const_hkKindBool
	JNE  handoff
	CMPQ 8(DI)(R12*1), $0
	JNE  finished
live:
	CMPQ 16(DI)(R8*1), $const_hkKindFunction
	JNE  handoff
	MOVL 24(DI)(R8*1), AX
	CMPL AX, const_hkForOfNextFn(SI)(BX*1)
	JNE  handoff
	CMPQ (DI)(R8*1), $const_hkKindObject
	JNE  handoff
	MOVL 8(DI)(R8*1), R13
	CMPL const_hkObjCount(SI)(R13*1), $3
	JCS  handoff
	// AX, BX and R13: the array, cursor and kind boxes; a values kind only.
	LEAQ const_hkForOfArrayKeys(BX), R9
	ITERSLOT(0, 0, AX)
	ITERSLOT(24, 4, BX)
	ITERSLOT(48, 8, R13)
	CMPQ const_hkBody(SI)(R13*1), $0
	JNE  handoff
	CMPQ (const_hkBody+8)(SI)(R13*1), $0
	JNE  handoff
	CMPQ const_hkBody(SI)(BX*1), $0
	JNE  handoff
	MOVSD (const_hkBody+8)(SI)(BX*1), X1
	CVTTSD2SQ X1, R9
	MOVQ const_hkBody(SI)(AX*1), R8
	CMPQ R8, $const_hkKindUndef
	JEQ  finished
	CMPQ R8, $const_hkKindObject
	JNE  handoff
	MOVL (const_hkBody+8)(SI)(AX*1), R8
	MOVL const_hkObjInt(SI)(R8*1), R8
	TESTL R8, R8
	JEQ  handoff
	CMPB (SI)(R8*1), $const_hkTagElements
	JNE  handoff
	CMPL R9, const_hkElemLength(SI)(R8*1)
	JCC  arrdone
	CMPL R9, const_hkElemCap(SI)(R8*1)
	JCC  handoff
	MOVBLZX const_hkElemFmt(SI)(R8*1), CX
	TESTL $const_hkElemStride8, CX
	JNE  arr8
	MOVQ R9, R13
	SHLQ $4, R13
	ADDQ R13, R8
	MOVQ const_hkElemSlots(SI)(R8*1), R13
	CMPQ R13, $const_hkKindMissing
	JEQ  handoff
	CMPQ R13, $const_hkKindElemDesc
	JEQ  handoff
	CMPQ R13, $const_hkKindSmi
	JEQ  handoff
	MOVQ (const_hkElemSlots+8)(SI)(R8*1), CX
	INCQ R9
	JMP  advance
arr8:
	LEAQ (R8)(R9*8), R8
	MOVQ const_hkElemSlots8(SI)(R8*1), R8
	INCQ R9
	TESTL $const_hkElemDouble, CX
	JNE  a8
	MOVLQSX R8, R8
	CVTSQ2SD R8, X0
	MOVQ X0, R8
a8:
	XORL R13, R13
	MOVQ R8, CX
advance:
	// R13 and CX: the value; R9 the cursor past it.
	CVTSQ2SD R9, X0
	MOVQ $0, const_hkBody(SI)(BX*1)
	MOVSD X0, (const_hkBody+8)(SI)(BX*1)
	MOVQ R13, (DI)(R10*1)
	MOVQ CX, 8(DI)(R10*1)
	MOVQ $const_hkKindBool, (DI)(R12*1)
	MOVQ $0, 8(DI)(R12*1)
	JMP  R11
arrdone:
	MOVQ $const_hkKindUndef, const_hkBody(SI)(AX*1)
	MOVQ $0, (const_hkBody+8)(SI)(AX*1)
finished:
	MOVQ $const_hkKindUndef, (DI)(R10*1)
	MOVQ $0, 8(DI)(R10*1)
	MOVQ $const_hkKindBool, (DI)(R12*1)
	MOVQ $1, 8(DI)(R12*1)
	JMP  R11
handoff:
	HANDOFF

// handIterClose: OpIterClose, IteratorClose of the iterator R[a] unless R[b] is true (done) and c's
// bit 0 does not force it, R8 the module's for-of table cell's ref (hand_arm64.s's handIterClose).
TEXT ·handIterClose(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ R8, BX
	SLOTS
	BTQ  $32, CX
	JCS  close
	CMPQ (DI)(R8*1), $const_hkKindUndef
	JEQ  close
	CMPQ (DI)(R8*1), $const_hkKindBool
	JNE  handoff
	CMPQ 8(DI)(R8*1), $0
	JNE  done
close:
	CMPQ (DI)(R10*1), $const_hkKindObject
	JNE  handoff
	MOVL 8(DI)(R10*1), R13
	CMPL const_hkObjCount(SI)(R13*1), $3
	JNE  handoff
	MOVL const_hkObjProto(SI)(R13*1), AX
	MOVL const_hkForOfIterProto(SI)(BX*1), R12
	TESTL R12, R12
	JEQ  handoff
	CMPL AX, R12
	JNE  handoff
	LEAQ const_hkForOfArrayKeys(BX), R9
	ITERSLOT(0, 0, R12)
	ITERSLOT(24, 4, R12)
	ITERSLOT(48, 8, R12)
	TESTL $const_hkIterReturnDef, const_hkObjFlags(SI)(AX*1)
	JNE  handoff
chain:
	MOVL const_hkObjProto(SI)(AX*1), AX
	TESTL AX, AX
	JEQ  done
	CMPL AX, const_hkForOfIteratorP(SI)(BX*1)
	JEQ  chain
	CMPL AX, const_hkForOfObjectP(SI)(BX*1)
	JEQ  chain
	JMP  handoff
done:
	JMP  R11
handoff:
	HANDOFF

// handMapFor: the Map for-of fast path's ops, R8 the module's for-of table cell's ref for selector 0
// (hand_arm64.s's handMapFor).
TEXT ·handMapFor(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ R8, BX
	SLOTS
	BTQ  $48, CX
	JCS  cursor
	BTQ  $49, CX
	JCS  cursor
	MOVL const_hkForOfMapProto(SI)(BX*1), R13
	TESTL R13, R13
	JEQ  handoff
	XORL R12, R12
	CMPQ (DI)(R8*1), $const_hkKindObject
	JNE  answer
	MOVL 8(DI)(R8*1), AX
	MOVL const_hkObjInt(SI)(AX*1), R9
	TESTL R9, R9
	JEQ  answer
	CMPB (SI)(R9*1), $const_hkTagMapTable
	JNE  answer
	CMPL const_hkObjCount(SI)(AX*1), $0
	JNE  handoff
	CMPL const_hkObjProto(SI)(AX*1), R13
	JNE  answer
	MOVL const_hkForOfMapIterP(SI)(BX*1), AX
	TESTL $const_hkForOfLatches, const_hkObjFlags(SI)(AX*1)
	JNE  answer
chain:
	MOVL const_hkObjProto(SI)(AX*1), AX
	TESTL AX, AX
	JEQ  yes
	CMPL AX, const_hkForOfMapUp(SI)(BX*1)
	JEQ  chain
	CMPL AX, const_hkForOfMapObjP(SI)(BX*1)
	JEQ  chain
	JMP  answer
yes:
	ORW  $const_hkHTFastIterated, 2(SI)(R9*1)
	MOVL $1, R12
answer:
	MOVQ $const_hkKindBool, (DI)(R10*1)
	MOVQ R12, 8(DI)(R10*1)
	JMP  R11
cursor:
	// R12: the cursor R[c] as an integer, -1 for a negative or NaN Number.
	MOVQ (DI)(R9*1), AX
	TESTQ AX, AX
	JEQ  num
	CMPQ AX, $const_hkKindSmi
	JNE  handoff
	MOVLQSX 8(DI)(R9*1), R12
	JMP  table
num:
	MOVSD 8(DI)(R9*1), X0
	XORPS X1, X1
	MOVQ $-1, R12
	UCOMISD X1, X0
	JCS  table
	CVTTSD2SQ X0, R12
	CVTSQ2SD R12, X1
	UCOMISD X1, X0
	JNE  handoff
table:
	// R13: R[b]'s Map table, 0 for anything else; AX its data region, BX the stride, R9 the used count.
	XORL R13, R13
	CMPQ (DI)(R8*1), $const_hkKindObject
	JNE  pick
	MOVL 8(DI)(R8*1), AX
	MOVL const_hkObjInt(SI)(AX*1), R13
	TESTL R13, R13
	JEQ  pick
	CMPB (SI)(R13*1), $const_hkTagMapTable
	JEQ  geom
	XORL R13, R13
	JMP  pick
geom:
	MOVL const_hkHTStride(SI)(R13*1), BX
	MOVL const_hkHTUsed(SI)(R13*1), R9
	MOVL const_hkHTBucketCnt(SI)(R13*1), AX
	SHLQ $2, AX
	ADDQ $(const_hkHTHeaderSize+7), AX
	ANDQ $-8, AX
	ADDQ R13, AX
	ADDQ $const_hkBody, AX
pick:
	BTQ  $49, CX
	JCS  kv
	// The next live index's successor, or 0, in CX.
	XORL CX, CX
	TESTL R13, R13
	JEQ  next
	TESTQ R12, R12
	JLT  next
scan:
	CMPQ R12, R9
	JCC  next
	MOVQ R12, R8
	IMULQ BX, R8
	ADDQ AX, R8
	INCQ R12
	CMPQ (SI)(R8*1), $const_hkKindMissing
	JEQ  scan
	MOVQ R12, CX
next:
	CVTSQ2SD CX, X0
	MOVQ $0, (DI)(R10*1)
	MOVSD X0, 8(DI)(R10*1)
	JMP  R11
kv:
	// Entry R12-1 of a Map stride, live: its key and value; else two undefineds.
	TESTL R13, R13
	JEQ  undef
	CMPL BX, $const_hkHTMapStride
	JNE  undef
	TESTQ R12, R12
	JLE  undef
	CMPQ R12, R9
	JHI  undef
	DECQ R12
	IMULQ BX, R12
	ADDQ AX, R12
	CMPQ (SI)(R12*1), $const_hkKindMissing
	JEQ  undef
	MOVOU (SI)(R12*1), X0
	MOVOU X0, (DI)(R10*1)
	MOVOU 16(SI)(R12*1), X0
	MOVOU X0, 16(DI)(R10*1)
	JMP  R11
undef:
	MOVQ $const_hkKindUndef, (DI)(R10*1)
	MOVQ $0, 8(DI)(R10*1)
	MOVQ $const_hkKindUndef, 16(DI)(R10*1)
	MOVQ $0, 24(DI)(R10*1)
	JMP  R11
handoff:
	HANDOFF

// handIterToArray: OpIterToArray, an array pattern's rest over the iterator R[b] whose cached next
// R[b+1] is %ArrayIteratorPrototype%.next (the table's): R[a] = a new array of the values left and
// R[c] = true, R8 the module's for-of table cell's ref (hand_arm64.s's handIterToArray).
// mem.HdrScratch0 keeps the cursor box (0: nothing to finish), HdrScratch1 the array box and
// HdrScratch2 the cursor.
TEXT ·handIterToArray(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ R8, BX
	SLOTS
	MOVQ R9, R12
	XORL CX, CX
	XORL AX, AX
	MOVQ $0, const_hkScratch0(SI)
	CMPQ (DI)(R12*1), $const_hkKindUndef
	JEQ  live
	CMPQ (DI)(R12*1), $const_hkKindBool
	JNE  handoff
	CMPQ 8(DI)(R12*1), $0
	JNE  alloc
live:
	CMPQ 16(DI)(R8*1), $const_hkKindFunction
	JNE  handoff
	MOVL 24(DI)(R8*1), R13
	CMPL R13, const_hkForOfNextFn(SI)(BX*1)
	JNE  handoff
	CMPQ (DI)(R8*1), $const_hkKindObject
	JNE  handoff
	MOVL 8(DI)(R8*1), R13
	CMPL const_hkObjCount(SI)(R13*1), $3
	JCS  handoff
	// AX, BX and R13: the array, cursor and kind boxes; a values kind only.
	LEAQ const_hkForOfArrayKeys(BX), R9
	ITERSLOT(0, 0, AX)
	ITERSLOT(24, 4, BX)
	ITERSLOT(48, 8, R13)
	CMPQ const_hkBody(SI)(R13*1), $0
	JNE  handoff
	CMPQ (const_hkBody+8)(SI)(R13*1), $0
	JNE  handoff
	CMPQ const_hkBody(SI)(BX*1), $0
	JNE  handoff
	MOVSD (const_hkBody+8)(SI)(BX*1), X1
	CVTTSD2SQ X1, R13
	MOVQ R13, const_hkScratch2(SI)
	MOVQ AX, const_hkScratch1(SI)
	CMPQ const_hkBody(SI)(AX*1), $const_hkKindUndef
	JNE  array
	XORL AX, AX
	JMP  alloc
array:
	// R9: the array's elements, CX the values left, AX their format.
	MOVQ BX, const_hkScratch0(SI)
	CMPQ const_hkBody(SI)(AX*1), $const_hkKindObject
	JNE  handoff
	MOVL (const_hkBody+8)(SI)(AX*1), R9
	MOVL const_hkObjInt(SI)(R9*1), R9
	TESTL R9, R9
	JEQ  handoff
	CMPB (SI)(R9*1), $const_hkTagElements
	JNE  handoff
	MOVL const_hkElemLength(SI)(R9*1), CX
	CMPL CX, const_hkElemCap(SI)(R9*1)
	JHI  handoff
	XORL AX, AX
	CMPQ R13, CX
	JCC  zero
	SUBQ R13, CX
	CMPQ CX, $const_hkSpreadMax
	JHI  handoff
	MOVBLZX const_hkElemFmt(SI)(R9*1), AX
	CMPQ AX, $const_hkElemFmtDouble
	JEQ  alloc
	CMPQ AX, $const_hkElemHoley
	JHI  handoff
	JNE  alloc
	MOVQ R13, R8
	SHLQ $4, R8
	ADDQ R9, R8
	LEAQ const_hkElemSlots(SI)(R8*1), R8
	MOVQ CX, BX
scan:
	TESTQ BX, BX
	JEQ  alloc
	CMPQ (R8), $const_hkKindMissing
	JEQ  handoff
	CMPQ (R8), $const_hkKindElemDesc
	JEQ  handoff
	CMPQ (R8), $const_hkKindSmi
	JEQ  handoff
	ADDQ $16, R8
	DECQ BX
	JMP  scan
zero:
	XORL CX, CX
alloc:
	// R8: the new array, R13 its elements cell, BX the cell's size then its header.
	MOVQ CX, BX
	SHLQ $4, BX
	ADDQ $const_hkElemCellBase, BX
rebump:
	MOVQ const_hkHeapNext(SI), R8
	LEAQ const_hkExoObjTotal(R8), R13
	ADDQ R13, BX
	CMPQ BX, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ BX, const_hkHeapNext(SI)
	SUBQ R13, BX
	SHLQ $32, BX
	ORQ  $const_hkTagElements, BX
	CMPQ AX, $const_hkElemHoley
	JNE  packed
	ORQ  $(const_hkElemHoley<<24), BX
packed:
	MOVQ BX, (SI)(R13*1)
	MOVQ CX, BX
	SHLQ $32, BX
	ORQ  CX, BX
	MOVQ BX, 8(SI)(R13*1)
	MOVQ $0, 16(SI)(R13*1)
	MOVQ $const_hkExoObjHeader, BX
	MOVQ BX, (SI)(R8*1)
	MOVQ $0, 8(SI)(R8*1)
	MOVQ $0, 16(SI)(R8*1)
	MOVQ $0, 24(SI)(R8*1)
	MOVQ $0, const_hkEntriesStart(SI)(R8*1)
	MOVL const_hkArrayProto(SI), BX
	MOVL BX, const_hkObjProto(SI)(R8*1)
	MOVL R13, const_hkObjInt(SI)(R8*1)
	// The iterator finished (nothing hands off now): BX the cursor box.
	MOVQ const_hkScratch0(SI), BX
	TESTQ BX, BX
	JEQ  copy
	TESTQ CX, CX
	JEQ  release
	CVTSQ2SD const_hkScratch2(SI), X0
	CVTSQ2SD CX, X1
	ADDSD X1, X0
	MOVQ $0, const_hkBody(SI)(BX*1)
	MOVSD X0, (const_hkBody+8)(SI)(BX*1)
release:
	MOVQ const_hkScratch1(SI), BX
	MOVQ $const_hkKindUndef, const_hkBody(SI)(BX*1)
	MOVQ $0, (const_hkBody+8)(SI)(BX*1)
copy:
	// BX: the next value (an address), R13 its slot's.
	TESTQ CX, CX
	JEQ  done
	MOVQ const_hkScratch2(SI), BX
	LEAQ const_hkElemSlots(SI)(R13*1), R13
	CMPQ AX, $const_hkElemFmtDouble
	JEQ  c8
	SHLQ $4, BX
	ADDQ R9, BX
	LEAQ const_hkElemSlots(SI)(BX*1), BX
c16:
	TESTQ CX, CX
	JEQ  done
	MOVOU (BX), X0
	MOVOU X0, (R13)
	ADDQ $16, BX
	ADDQ $16, R13
	DECQ CX
	JMP  c16
c8:
	SHLQ $3, BX
	ADDQ R9, BX
	LEAQ const_hkElemSlots8(SI)(BX*1), BX
c8loop:
	TESTQ CX, CX
	JEQ  done
	MOVQ (BX), AX
	MOVQ $0, (R13)
	MOVQ AX, 8(R13)
	ADDQ $8, BX
	ADDQ $16, R13
	DECQ CX
	JMP  c8loop
done:
	MOVQ $const_hkKindObject, (DI)(R10*1)
	MOVQ R8, 8(DI)(R10*1)
	MOVQ $const_hkKindBool, (DI)(R12*1)
	MOVQ $1, 8(DI)(R12*1)
	JMP  R11
refill:
	SUBQ R13, BX
	REFILL(rebump)
handoff:
	HANDOFF

TEXT ·handSetForEach(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $(5|const_hkTagSetTable<<8), R9
	JMP  ·handTable(SB)

TEXT ·handMapForEach(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $(5|const_hkTagMapTable<<8), R9
	JMP  ·handTable(SB)

// handIsInteger: Number.isInteger(x) (hand_arm64.s's handIsInteger). A Number truncates to an int64
// that converts back to it; one past the int64 range (0x8000000000000000) is integral unless it is
// NaN or an infinity (the exponent all ones). R9, R10: x; BX the answer.
TEXT ·handIsInteger(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ $const_hkKindUndef, R9
	XORL R10, R10
	MOVQ CX, BX
	SHRQ $32, BX
	TESTW BX, BX
	JEQ  kind
	MOVQ 32(DI)(R8*1), R9
	MOVQ 40(DI)(R8*1), R10
kind:
	XORL BX, BX
	TESTQ R9, R9
	JEQ  number
	CMPQ R9, $const_hkKindFunction
	JHI  handoff
	JMP  answer
number:
	MOVQ R10, X0
	CVTTSD2SQ X0, AX
	MOVQ $0x8000000000000000, R12
	CMPQ AX, R12
	JEQ  big
	CVTSQ2SD AX, X1
	UCOMISD X0, X1
	JNE  answer
	JPS  answer
	MOVL $1, BX
	JMP  answer
big:
	MOVQ R10, AX
	SHRQ $52, AX
	ANDQ $0x7FF, AX
	CMPQ AX, $0x7FF
	JEQ  answer
	MOVL $1, BX
answer:
	OUTSLOT(AX)
	MOVQ $const_hkKindBool, (AX)
	MOVQ BX, 8(AX)
	JMP  R11
handoff:
	HANDOFF

// handStrValueOf: String.prototype.toString and valueOf of a String this (hand_arm64.s's
// handStrValueOf).
TEXT ·handStrValueOf(SB), NOSPLIT|NOFRAME, $0-0
	CMPQ (DI)(R8*1), $const_hkKindString
	JNE  handoff
	MOVOU (DI)(R8*1), X0
	OUTSLOT(AX)
	MOVOU X0, (AX)
	JMP  R11
handoff:
	HANDOFF

TEXT ·handStrSlice(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $0, R9
	JMP  ·handStrRange(SB)

TEXT ·handStrSubstring(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $1, R9
	JMP  ·handStrRange(SB)

TEXT ·handStrTrim(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $2, R9
	JMP  ·handStrRange(SB)

TEXT ·handStrTrimStart(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $3, R9
	JMP  ·handStrRange(SB)

TEXT ·handStrTrimEnd(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $4, R9
	JMP  ·handStrRange(SB)

TEXT ·handStrToUpper(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $5, R9
	JMP  ·handStrRange(SB)

// handStrRange: String.prototype.slice (R9 0), substring (1), trim (2), trimStart (3), trimEnd (4) or
// toUpperCase (5) (hand_arm64.s's handStrRange). A
// position out of the int64 range (CVTTSD2SQ's 0x8000000000000000: NaN, an infinity) hands off. AX:
// the flat cell, BX the length, R12 the start, R13 the end.
TEXT ·handStrRange(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ R9, X2
	CMPQ (DI)(R8*1), $const_hkKindString
	JNE  handoff
	MOVL 8(DI)(R8*1), AX
	CMPB (SI)(AX*1), $const_hkTagConsString
	JNE  flat
	CMPL const_hkConsRight(SI)(AX*1), $0
	JNE  handoff
	MOVL const_hkConsLeft(SI)(AX*1), AX
flat:
	MOVWLZX const_hkStrAux(SI)(AX*1), BX
	MOVL BX, R9
	ANDL $const_hkAsciiMask, R9
	CMPL R9, $const_hkAsciiYes
	JEQ  ascii
	TESTL R9, R9
	JNE  handoff
	MOVL const_hkBody(SI)(AX*1), R10
	CMPQ R10, $const_hkScanMax
	JHI  handoff
	LEAQ const_hkStrBytes(SI)(AX*1), R9
	MOVQ $0x8080808080808080, R12
scan:
	CMPQ R10, $8
	JB   scantail
	TESTQ R12, (R9)
	JNE  nonascii
	ADDQ $8, R9
	SUBQ $8, R10
	JMP  scan
scantail:
	TESTQ R10, R10
	JEQ  isascii
	TESTB $0x80, (R9)
	JNE  nonascii
	INCQ R9
	DECQ R10
	JMP  scantail
nonascii:
	ORL  $const_hkAsciiNo, BX
	MOVW BX, const_hkStrAux(SI)(AX*1)
	JMP  handoff
isascii:
	ORL  $const_hkAsciiYes, BX
	MOVW BX, const_hkStrAux(SI)(AX*1)
ascii:
	MOVL const_hkBody(SI)(AX*1), BX
	CMPQ BX, $const_hkScanMax
	JHI  handoff
	XORL R12, R12
	MOVQ BX, R13
	MOVQ X2, R9
	CMPQ R9, $5
	JEQ  upper
	CMPQ R9, $2
	JAE  trim
	MOVQ CX, R10
	SHRQ $32, R10
	ANDQ $0xFFFF, R10
	MOVQ $0x8000000000000000, CX
	TESTQ R10, R10
	JEQ  order
	MOVQ 32(DI)(R8*1), R9
	CMPQ R9, $const_hkKindUndef
	JEQ  end
	TESTQ R9, R9
	JNE  handoff
	CVTTSD2SQ 40(DI)(R8*1), R12
	CMPQ R12, CX
	JEQ  handoff
end:
	CMPQ R10, $1
	JEQ  order
	MOVQ 48(DI)(R8*1), R9
	CMPQ R9, $const_hkKindUndef
	JEQ  order
	TESTQ R9, R9
	JNE  handoff
	CVTTSD2SQ 56(DI)(R8*1), R13
	CMPQ R13, CX
	JEQ  handoff
order:
	XORL CX, CX
	MOVQ X2, R9
	TESTQ R9, R9
	JNE  substring
	TESTQ R12, R12
	JGE  spos
	ADDQ BX, R12
	CMOVQLT CX, R12
	JMP  send
spos:
	CMPQ R12, BX
	CMOVQGT BX, R12
send:
	TESTQ R13, R13
	JGE  epos
	ADDQ BX, R13
	CMOVQLT CX, R13
	JMP  sized
epos:
	CMPQ R13, BX
	CMOVQGT BX, R13
	JMP  sized
upper:
	LEAQ const_hkStrBytes(SI)(AX*1), R10
	MOVQ BX, CX
uscan:
	TESTQ CX, CX
	JEQ  sized
	MOVBLZX (R10), R9
	SUBL $97, R9
	CMPL R9, $26
	JCS  ucopy
	INCQ R10
	DECQ CX
	JMP  uscan
ucopy:
	// R13: the bytes; R10 the cell's size; R8 the cell; R9 where its bytes go, AX where they come from.
	MOVQ BX, R13
	LEAQ (const_hkStrCellBase+7)(R13), R10
	ANDQ $~7, R10
rebump:
	MOVQ const_hkHeapNext(SI), R8
	LEAQ (R8)(R10*1), R9
	CMPQ R9, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ R9, const_hkHeapNext(SI)
	LEAQ (SI)(R8*1), R9
	MOVQ R10, BX
	SHLQ $32, BX
	MOVQ $const_hkStrHeader, CX
	ORQ  CX, BX
	MOVQ BX, (R9)
	MOVQ R13, BX
	SHLQ $32, BX
	ORQ  R13, BX
	MOVQ BX, 8(R9)
	ADDQ $const_hkStrCellBase, R9
	LEAQ const_hkStrBytes(SI)(AX*1), AX
ucase:
	TESTQ R13, R13
	JEQ  done
	MOVBLZX (AX), CX
	MOVL CX, BX
	SUBL $97, BX
	CMPL BX, $26
	JCC  ukeep
	SUBL $32, CX
ukeep:
	MOVB CX, (R9)
	INCQ AX
	INCQ R9
	DECQ R13
	JMP  ucase
trim:
	LEAQ const_hkStrBytes(SI)(AX*1), R10
	CMPQ R9, $4
	JEQ  tend
tstart:
	CMPQ R12, R13
	JAE  tend
	MOVBLZX (R10)(R12*1), CX
	CMPL CX, $32
	JEQ  tsnext
	SUBL $9, CX
	CMPL CX, $5
	JAE  tend
tsnext:
	INCQ R12
	JMP  tstart
tend:
	CMPQ R9, $3
	JEQ  sized
tloop:
	CMPQ R12, R13
	JAE  sized
	MOVBLZX -1(R10)(R13*1), CX
	CMPL CX, $32
	JEQ  tenext
	SUBL $9, CX
	CMPL CX, $5
	JAE  sized
tenext:
	DECQ R13
	JMP  tloop
substring:
	TESTQ R12, R12
	CMOVQLT CX, R12
	CMPQ R12, BX
	CMOVQGT BX, R12
	TESTQ R13, R13
	CMOVQLT CX, R13
	CMPQ R13, BX
	CMOVQGT BX, R13
	CMPQ R12, R13
	JLE  sized
	XCHGQ R12, R13
sized:
	CMPQ R13, R12
	CMOVQLT R12, R13
	TESTQ R12, R12
	JNE  cut
	CMPQ R13, BX
	JNE  cut
	MOVOU (DI)(R8*1), X0
	OUTSLOT(R9)
	MOVOU X0, (R9)
	JMP  R11
cut:
	// R13: the bytes; R10 the cell's size; R8 the cell; R9 where its bytes go, AX where they come from.
	SUBQ R12, R13
	LEAQ (const_hkStrCellBase+7)(R13), R10
	ANDQ $~7, R10
rebump2:
	MOVQ const_hkHeapNext(SI), R8
	LEAQ (R8)(R10*1), R9
	CMPQ R9, const_hkHeapLimit(SI)
	JHI  refill2
	MOVQ R9, const_hkHeapNext(SI)
	LEAQ (SI)(R8*1), R9
	MOVQ R10, BX
	SHLQ $32, BX
	MOVQ $const_hkStrHeader, CX
	ORQ  CX, BX
	MOVQ BX, (R9)
	MOVQ R13, BX
	SHLQ $32, BX
	ORQ  R13, BX
	MOVQ BX, 8(R9)
	ADDQ $const_hkStrCellBase, R9
	LEAQ const_hkStrBytes(SI)(AX*1), AX
	ADDQ R12, AX
copy8:
	CMPQ R13, $8
	JB   copy1
	MOVQ (AX), BX
	MOVQ BX, (R9)
	ADDQ $8, AX
	ADDQ $8, R9
	SUBQ $8, R13
	JMP  copy8
copy1:
	TESTQ R13, R13
	JEQ  done
	MOVB (AX), BX
	MOVB BX, (R9)
	INCQ AX
	INCQ R9
	DECQ R13
	JMP  copy1
done:
	OUTSLOT(R9)
	MOVQ $const_hkKindString, (R9)
	MOVQ R8, 8(R9)
	JMP  R11
refill:
	REFILL(rebump)
	JMP  handoff
refill2:
	REFILL(rebump2)
handoff:
	HANDOFF

// handNumToString: Number.prototype.toString(radix) (hand_arm64.s's handNumToString). DX, the
// constant pool, is kept in X1 across the divisions. R9: the radix, R10 the value, R12 its magnitude.
TEXT ·handNumToString(SB), NOSPLIT|NOFRAME, $0-0
	CMPQ (DI)(R8*1), $0
	JNE  handoff
	MOVQ CX, R9
	SHRQ $32, R9
	TESTW R9, R9
	JEQ  handoff
	CMPQ 32(DI)(R8*1), $0
	JNE  handoff
	MOVSD 40(DI)(R8*1), X0
	CVTTSD2SQ X0, R9
	CVTSQ2SD R9, X2
	UCOMISD X0, X2
	JNE  handoff
	JPS  handoff
	CMPQ R9, $2
	JLT  handoff
	CMPQ R9, $36
	JGT  handoff
	MOVSD 8(DI)(R8*1), X0
	CVTTSD2SQ X0, R10
	CVTSQ2SD R10, X2
	UCOMISD X0, X2
	JNE  handoff
	JPS  handoff
	MOVQ R10, R12
	NEGQ R12
	CMOVQLT R10, R12
	MOVQ $(1<<53), R13
	CMPQ R12, R13
	JCC  handoff
	// BX: the digits.
	MOVQ DX, X1
	MOVL $1, BX
	MOVQ R12, AX
count:
	XORL DX, DX
	DIVQ R9
	TESTQ AX, AX
	JEQ  counted
	INCQ BX
	JMP  count
counted:
	// CX: the length, the digits and a sign; R13 the cell's size; R8 the cell; BX past its bytes.
	MOVQ BX, CX
	TESTQ R10, R10
	JGE  sized
	INCQ CX
sized:
	LEAQ (const_hkStrCellBase+7)(CX), R13
	ANDQ $~7, R13
rebump:
	MOVQ const_hkHeapNext(SI), R8
	LEAQ (R8)(R13*1), BX
	CMPQ BX, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ BX, const_hkHeapNext(SI)
	LEAQ (SI)(R8*1), BX
	SHLQ $32, R13
	MOVQ $const_hkStrHeader, AX
	ORQ  AX, R13
	MOVQ R13, (BX)
	MOVQ CX, R13
	SHLQ $32, R13
	ORQ  CX, R13
	MOVQ R13, 8(BX)
	LEAQ const_hkStrCellBase(BX)(CX*1), BX
	MOVQ R12, AX
fill:
	XORL DX, DX
	DIVQ R9
	ADDQ $48, DX
	CMPQ DX, $57
	JLS  digit
	ADDQ $39, DX
digit:
	DECQ BX
	MOVB DX, (BX)
	TESTQ AX, AX
	JNE  fill
	TESTQ R10, R10
	JGE  done
	DECQ BX
	MOVB $45, (BX)
done:
	MOVQ X1, DX
	OUTSLOT(R9)
	MOVQ $const_hkKindString, (R9)
	MOVQ R8, 8(R9)
	JMP  R11
refill:
	REFILL(rebump)
full:
	MOVQ X1, DX
handoff:
	HANDOFF

// handObjectKeys: Object.keys(o) (hand_arm64.s's handObjectKeys), a call from the function's realm
// only. R8: the argument's displacement, R10 out slot 0's.
TEXT ·handObjectKeys(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R9
	SHRQ $32, R9
	TESTW R9, R9
	JEQ  handoff
	MOVL 24(DI)(R8*1), R9
	MOVL const_hkObjInt(SI)(R9*1), R9
	MOVL const_hkFuncFlags(SI)(R9*1), R9
	SHRL $const_hkFuncRealmShift, R9
	ANDL $0xFF, R9
	MOVBLZX const_hkRealm(SI), R10
	INCL R10
	CMPL R9, R10
	JNE  handoff
	ADDQ $32, R8
	MOVQ const_hkStackSP(SI), R10
	LEAQ const_hkFrameHeader(SI)(R10*1), R10
	SUBQ DI, R10
	MOVQ $(3<<49), CX
	JMP  ·handNewArray(SB)
handoff:
	HANDOFF

// handParseInt: parseInt(string, radix) (hand_arm64.s's handParseInt). R10: 1 while "0x" would read as
// hex; R12 1 for a '-'; R9 the bytes left, AX the next one; R13 the value, BX the digits.
TEXT ·handParseInt(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R9
	SHRQ $32, R9
	ANDQ $0xFFFF, R9
	TESTQ R9, R9
	JEQ  handoff
	MOVL $1, R10
	CMPQ R9, $1
	JEQ  str
	MOVQ 48(DI)(R8*1), BX
	CMPQ BX, $const_hkKindUndef
	JEQ  str
	TESTQ BX, BX
	JNE  handoff
	MOVQ 56(DI)(R8*1), BX
	TESTQ BX, BX
	JEQ  str
	MOVQ $0x4024000000000000, R12
	CMPQ BX, R12
	JNE  handoff
	XORL R10, R10
str:
	CMPQ 32(DI)(R8*1), $const_hkKindString
	JNE  handoff
	MOVL 40(DI)(R8*1), AX
	CMPB (SI)(AX*1), $const_hkTagConsString
	JNE  flat
	CMPL const_hkConsRight(SI)(AX*1), $0
	JNE  handoff
	MOVL const_hkConsLeft(SI)(AX*1), AX
flat:
	MOVL const_hkBody(SI)(AX*1), R9
	LEAQ const_hkStrBytes(SI)(AX*1), AX
	XORL R12, R12
	TESTQ R9, R9
	JEQ  handoff
	MOVBLZX (AX), CX
	CMPL CX, $45
	JEQ  minus
	CMPL CX, $43
	JNE  prefix
	JMP  sign
minus:
	MOVL $1, R12
sign:
	INCQ AX
	DECQ R9
	JEQ  handoff
prefix:
	TESTQ R10, R10
	JEQ  digits
	CMPB (AX), $48
	JNE  digits
	CMPQ R9, $2
	JB   digits
	MOVBLZX 1(AX), CX
	ORL  $0x20, CX
	CMPL CX, $120
	JEQ  handoff
digits:
	XORL R13, R13
	XORL BX, BX
dloop:
	TESTQ R9, R9
	JEQ  dend
	MOVBLZX (AX), CX
	SUBL $48, CX
	CMPL CX, $10
	JAE  dend
	LEAQ (R13)(R13*4), R13
	SHLQ $1, R13
	ADDQ CX, R13
	INCQ BX
	CMPQ BX, $15
	JHI  handoff
	INCQ AX
	DECQ R9
	JMP  dloop
dend:
	TESTQ BX, BX
	JEQ  handoff
	CVTSQ2SD R13, X0
	TESTQ R12, R12
	JEQ  answer
	MOVQ X0, R13
	BTCQ $63, R13
	MOVQ R13, X0
answer:
	OUTSLOT(R9)
	MOVQ $0, (R9)
	MOVSD X0, 8(R9)
	JMP  R11
handoff:
	HANDOFF

// handArrayJoin: Array.prototype.join(separator) (hand_arm64.s's handArrayJoin). X0: the separator's
// bytes' address, X1 its length, X2 its first byte; AX the first slot's address, R13 the elements.
TEXT ·handArrayJoin(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $1, AX
	MOVQ AX, X1
	MOVL $44, AX
	MOVQ AX, X2
	MOVQ CX, R9
	SHRQ $32, R9
	TESTW R9, R9
	JEQ  this
	MOVQ 32(DI)(R8*1), R9
	CMPQ R9, $const_hkKindUndef
	JEQ  this
	CMPQ R9, $const_hkKindString
	JNE  handoff
	MOVL 40(DI)(R8*1), AX
	CMPB (SI)(AX*1), $const_hkTagConsString
	JNE  sflat
	CMPL const_hkConsRight(SI)(AX*1), $0
	JNE  handoff
	MOVL const_hkConsLeft(SI)(AX*1), AX
sflat:
	MOVWLZX const_hkStrAux(SI)(AX*1), R9
	ANDL $const_hkAsciiMask, R9
	CMPL R9, $const_hkAsciiYes
	JNE  handoff
	MOVL const_hkBody(SI)(AX*1), R9
	MOVQ R9, X1
	LEAQ const_hkStrBytes(SI)(AX*1), R9
	MOVQ R9, X0
	MOVBLZX (R9), R9
	MOVQ R9, X2
this:
	CMPQ (DI)(R8*1), $const_hkKindObject
	JNE  handoff
	MOVL 8(DI)(R8*1), AX
	MOVL const_hkObjInt(SI)(AX*1), AX
	TESTL AX, AX
	JEQ  handoff
	CMPB (SI)(AX*1), $const_hkTagElements
	JNE  handoff
	MOVL const_hkElemLength(SI)(AX*1), R13
	CMPL R13, const_hkElemCap(SI)(AX*1)
	JHI  handoff
	CMPQ R13, $const_hkTemplateFlat
	JHI  handoff
	MOVBLZX const_hkElemFmt(SI)(AX*1), CX
	TESTL $const_hkElemStride8, CX
	JNE  handoff
	LEAQ const_hkElemSlots(SI)(AX*1), AX
	// The parts' bytes in R10: R12 the slot, R9 the elements left.
	XORL R10, R10
	MOVQ AX, R12
	MOVQ R13, R9
measure:
	TESTQ R9, R9
	JEQ  measured
	MOVQ (R12), BX
	CMPQ BX, $const_hkKindString
	JEQ  mstr
	CMPQ BX, $const_hkKindUndef
	JEQ  mnext
	CMPQ BX, $const_hkKindNull
	JEQ  mnext
	JMP  handoff
mstr:
	MOVL 8(R12), BX
	CMPB (SI)(BX*1), $const_hkTagConsString
	JNE  mflat
	CMPL const_hkConsRight(SI)(BX*1), $0
	JNE  handoff
	MOVL const_hkConsLeft(SI)(BX*1), BX
mflat:
	MOVWLZX const_hkStrAux(SI)(BX*1), CX
	ANDL $const_hkAsciiMask, CX
	CMPL CX, $const_hkAsciiYes
	JNE  handoff
	MOVL const_hkBody(SI)(BX*1), CX
	ADDQ CX, R10
mnext:
	ADDQ $16, R12
	DECQ R9
	JMP  measure
measured:
	CMPQ R13, $1
	JNE  total
	CMPQ (AX), $const_hkKindString
	JNE  total
	MOVOU (AX), X0
	OUTSLOT(R9)
	MOVOU X0, (R9)
	JMP  R11
total:
	TESTQ R13, R13
	JEQ  sized
	LEAQ -1(R13), R9
	MOVQ X1, BX
	IMULQ BX, R9
	ADDQ R9, R10
sized:
	CMPQ R10, $const_hkTemplateFlat
	JAE  handoff
	// R9: the cell's size; R8 the cell; R12 where the bytes go.
	LEAQ (const_hkStrCellBase+7)(R10), R9
	ANDQ $~7, R9
rebump:
	MOVQ const_hkHeapNext(SI), R8
	LEAQ (R8)(R9*1), R12
	CMPQ R12, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ R12, const_hkHeapNext(SI)
	LEAQ (SI)(R8*1), R12
	SHLQ $32, R9
	MOVQ $const_hkStrHeader, BX
	ORQ  BX, R9
	MOVQ R9, (R12)
	MOVQ R10, R9
	SHLQ $32, R9
	ORQ  R10, R9
	MOVQ R9, 8(R12)
	ADDQ $const_hkStrCellBase, R12
	// AX: the slot, R13 the elements left; R9 a part's bytes left, BX the next one, CX a byte.
	TESTQ R13, R13
	JEQ  done
	JMP  part
sep:
	MOVQ X1, R9
	TESTQ R9, R9
	JEQ  part
	CMPQ R9, $1
	JNE  seplong
	MOVQ X2, CX
	MOVB CX, (R12)
	INCQ R12
	JMP  part
seplong:
	MOVQ X0, BX
sepcopy:
	MOVB (BX), CX
	MOVB CX, (R12)
	INCQ BX
	INCQ R12
	DECQ R9
	JNE  sepcopy
part:
	CMPQ (AX), $const_hkKindString
	JNE  pnext
	MOVL 8(AX), BX
	CMPB (SI)(BX*1), $const_hkTagConsString
	JNE  pflat
	MOVL const_hkConsLeft(SI)(BX*1), BX
pflat:
	MOVL const_hkBody(SI)(BX*1), R9
	LEAQ const_hkStrBytes(SI)(BX*1), BX
pcopy8:
	CMPQ R9, $8
	JB   pcopy1
	MOVQ (BX), CX
	MOVQ CX, (R12)
	ADDQ $8, BX
	ADDQ $8, R12
	SUBQ $8, R9
	JMP  pcopy8
pcopy1:
	TESTQ R9, R9
	JEQ  pnext
	MOVB (BX), CX
	MOVB CX, (R12)
	INCQ BX
	INCQ R12
	DECQ R9
	JMP  pcopy1
pnext:
	ADDQ $16, AX
	DECQ R13
	JNE  sep
done:
	OUTSLOT(R9)
	MOVQ $const_hkKindString, (R9)
	MOVQ R8, 8(R9)
	JMP  R11
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handPromiseCatch: Promise.prototype.catch(onRejected), handPromiseThen with CX's bit 63 telling it
// the argument is the onRejected handler (hand_arm64.s's handPromiseCatch).
TEXT ·handPromiseCatch(SB), NOSPLIT|NOFRAME, $0-0
	BTSQ $63, CX
	JMP  ·handPromiseThen(SB)

// handPromiseResolve: Promise.resolve(x), hand_arm64.s's handPromiseResolve.
TEXT ·handPromiseResolve(SB), NOSPLIT|NOFRAME, $0-0
	FASTDATA(AX, 2)
	CMPQ (DI)(R8*1), $const_hkKindFunction
	JNE  handoff
	MOVL 8(DI)(R8*1), BX
	CMPL BX, const_hkElemCellBase+8(SI)(AX*1)
	JNE  handoff
	// R9: the realm's %Promise.prototype%.
	MOVL const_hkPromiseProto(SI), R9
	TESTL R9, R9
	JEQ  handoff
	CMPL R9, const_hkElemCellBase+24(SI)(AX*1)
	JNE  handoff
	// R10, R12: x.
	MOVQ $const_hkKindUndef, R10
	XORL R12, R12
	SHRQ $32, CX
	TESTW CX, CX
	JEQ  prim
	MOVQ 32(DI)(R8*1), R10
	MOVQ 40(DI)(R8*1), R12
	CMPQ R10, $const_hkKindFunction
	JEQ  handoff
	CMPQ R10, $const_hkKindObject
	JNE  prim
	CMPL const_hkObjProto(SI)(R12*1), R9
	JNE  handoff
	CMPL const_hkObjCount(SI)(R12*1), $0
	JNE  handoff
	MOVL const_hkObjInt(SI)(R12*1), BX
	TESTL BX, BX
	JEQ  handoff
	CMPB (SI)(BX*1), $const_hkTagPromise
	JNE  handoff
	OUTSLOT(BX)
	MOVQ R10, (BX)
	MOVQ R12, 8(BX)
	JMP  R11
prim:
	// R13: the promise's object, BX its cell.
rebump:
	MOVQ const_hkHeapNext(SI), R13
	LEAQ const_hkExoObjTotal(R13), BX
	LEAQ const_hkPromTotal(BX), AX
	CMPQ AX, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ AX, const_hkHeapNext(SI)
	MOVQ $const_hkExoObjHeader, AX
	MOVQ AX, (SI)(R13*1)
	MOVQ $0, 8(SI)(R13*1)
	MOVQ $0, 16(SI)(R13*1)
	MOVQ $0, 24(SI)(R13*1)
	MOVQ $0, const_hkEntriesStart(SI)(R13*1)
	MOVL R9, const_hkObjProto(SI)(R13*1)
	MOVL BX, const_hkObjInt(SI)(R13*1)
	// The cell: fulfilled with x, its list empty, its object R13.
	MOVQ $const_hkPromHeader, AX
	MOVQ AX, (SI)(BX*1)
	MOVQ $const_hkPromFulfilled, 8(SI)(BX*1)
	MOVQ R13, AX
	SHLQ $32, AX
	MOVQ AX, 16(SI)(BX*1)
	MOVQ R10, 24(SI)(BX*1)
	MOVQ R12, 32(SI)(BX*1)
	OUTSLOT(AX)
	MOVQ $const_hkKindObject, (AX)
	MOVQ R13, 8(AX)
	JMP  R11
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handResolveFn: a call of a promise resolving function (handCall's bound arm: AX the bound cell, R13
// its arguments' elements, R12 their count, R10 the target's function cell), hand_arm64.s's
// handResolveFn.
TEXT ·handResolveFn(SB), NOSPLIT|NOFRAME, $0-0
	CMPL const_hkPromiseProto(SI), $0
	JEQ  handoff
	// BX: the state the function settles with.
	MOVL $const_hkPromFulfilled, BX
	TESTL $const_hkFuncPromiseResolve, const_hkFuncFlags(SI)(R10*1)
	JNE  args
	MOVL $const_hkPromRejected, BX
args:
	CMPQ R12, $2
	JNE  handoff
	// R12: the target's function cell.
	MOVQ R10, R12
	TESTB $const_hkElemStride8, const_hkElemFmt(SI)(R13*1)
	JNE  handoff
	CMPQ const_hkElemCellBase(SI)(R13*1), $const_hkKindObject
	JNE  handoff
	// R9: the promise's cell.
	MOVL const_hkElemCellBase+8(SI)(R13*1), R9
	MOVL const_hkObjInt(SI)(R9*1), R9
	TESTL R9, R9
	JEQ  handoff
	CMPB (SI)(R9*1), $const_hkTagPromise
	JNE  handoff
	// R10: the box.
	CMPQ const_hkElemCellBase+16(SI)(R13*1), $const_hkKindBox
	JNE  handoff
	MOVL const_hkElemCellBase+24(SI)(R13*1), R10
	CMPQ const_hkBody(SI)(R10*1), $const_hkKindBool
	JNE  handoff
	// X0: the argument.
	MOVQ $const_hkKindUndef, AX
	MOVQ AX, X0
	SHRQ $32, CX
	TESTW CX, CX
	JEQ  value
	MOVOU 32(DI)(R8*1), X0
value:
	CMPQ const_hkBody+8(SI)(R10*1), $0
	JEQ  unresolved
	// Called after its promise was resolved: a promise reject callback hears of that in Go.
	CMPB const_hkRejectCallback(SI), $0
	JNE  handoff
	JMP  answer
unresolved:
	CMPL const_hkPromState(SI)(R9*1), $0
	JNE  flip
	MOVQ X0, AX
	CMPL BX, $const_hkPromFulfilled
	JNE  rejecting
	CMPQ AX, $const_hkKindObject
	JEQ  adopt
	CMPQ AX, $const_hkKindFunction
	JEQ  handoff
	JMP  barrier
adopt:
	// resolve(v), v a plain promise of the running realm other than the promise: its
	// PromiseResolveThenableJob, as hand_arm64.s's handResolveFn queues it. AX: v.
	MOVHLPS X0, X1
	MOVQ X1, AX
	CMPL AX, const_hkElemCellBase+8(SI)(R13*1)
	JEQ  handoff
	MOVL const_hkPromiseProto(SI), CX
	CMPL CX, const_hkObjProto(SI)(AX*1)
	JNE  handoff
	CMPL const_hkObjCount(SI)(AX*1), $0
	JNE  handoff
	MOVL const_hkObjInt(SI)(AX*1), CX
	TESTL CX, CX
	JEQ  handoff
	CMPB (SI)(CX*1), $const_hkTagPromise
	JNE  handoff
	// R12: the target's data's elements, its then first.
	MOVL const_hkFastData(SI)(R12*1), R12
	TESTL R12, R12
	JEQ  handoff
	MOVL const_hkObjInt(SI)(R12*1), R12
	TESTL R12, R12
	JEQ  handoff
	CMPQ const_hkElemCellBase(SI)(R12*1), $const_hkKindFunction
	JNE  handoff
	// R13: the job queue's tail, young or remembered.
	MOVL const_hkJobTail(SI), R13
	TESTL R13, R13
	JEQ  rnew
	TESTB $const_hkOld, const_hkGCFlags(SI)(R13*1)
	JEQ  rnew
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(R13*1)
	JEQ  handoff
rnew:
	// AX: the reaction.
rebump:
	MOVQ const_hkHeapNext(SI), AX
	LEAQ const_hkReactTotal(AX), CX
	CMPQ CX, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ CX, const_hkHeapNext(SI)
	MOVQ $const_hkReactHeader, CX
	MOVQ CX, (SI)(AX*1)
	MOVQ $const_hkReactResolveThenable, 8(SI)(AX*1)
	MOVQ R9, CX
	SHLQ $32, CX
	MOVQ CX, 16(SI)(AX*1)
	MOVQ $0, 24(SI)(AX*1)
	MOVOU const_hkElemCellBase(SI)(R12*1), X1
	MOVOU X1, const_hkReactFulfill(SI)(AX*1)
	MOVOU X0, const_hkReactReject(SI)(AX*1)
	MOVOU const_hkContinuation(SI), X1
	MOVOU X1, const_hkReactCtx(SI)(AX*1)
	TESTL R13, R13
	JNE  rlink
	MOVL AX, const_hkJobHead(SI)
	JMP  rtail
rlink:
	MOVL AX, const_hkReactNext(SI)(R13*1)
rtail:
	MOVL AX, const_hkJobTail(SI)
	JMP  flip
rejecting:
	TESTL $const_hkPromHandled, (SI)(R9*1)
	JEQ  handoff
barrier:
	// The promise young or remembered; R12 its reactions' head, R13 the job queue's tail, young or
	// remembered when they join it.
	TESTB $const_hkOld, const_hkGCFlags(SI)(R9*1)
	JEQ  pyoung
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(R9*1)
	JEQ  handoff
pyoung:
	MOVL const_hkPromHead(SI)(R9*1), R12
	MOVL const_hkJobTail(SI), R13
	TESTL R12, R12
	JEQ  commit
	TESTL R13, R13
	JEQ  commit
	TESTB $const_hkOld, const_hkGCFlags(SI)(R13*1)
	JEQ  commit
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(R13*1)
	JEQ  handoff
commit:
	MOVQ $const_hkKindBool, const_hkBody(SI)(R10*1)
	MOVQ $1, const_hkBody+8(SI)(R10*1)
	MOVL BX, const_hkPromState(SI)(R9*1)
	MOVOU X0, const_hkPromResult(SI)(R9*1)
	TESTL R12, R12
	JEQ  answer
	MOVL const_hkPromTail(SI)(R9*1), CX
	MOVL $0, const_hkPromHead(SI)(R9*1)
	MOVL $0, const_hkPromTail(SI)(R9*1)
	TESTL R13, R13
	JNE  link
	MOVL R12, const_hkJobHead(SI)
	JMP  tail
link:
	MOVL R12, const_hkReactNext(SI)(R13*1)
tail:
	MOVL CX, const_hkJobTail(SI)
	JMP  answer
flip:
	MOVQ $const_hkKindBool, const_hkBody(SI)(R10*1)
	MOVQ $1, const_hkBody+8(SI)(R10*1)
answer:
	OUTSLOT(AX)
	MOVQ $const_hkKindUndef, (AX)
	MOVQ $0, 8(AX)
	JMP  R11
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handEncodeURIComponent: encodeURIComponent(s) with nothing to escape (hand_arm64.s's
// handEncodeURIComponent). R10, R12: the unreserved bytes' maps; R9 the bytes left, AX the next.
TEXT ·handEncodeURIComponent(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R9
	SHRQ $32, R9
	TESTW R9, R9
	JEQ  handoff
	CMPQ 32(DI)(R8*1), $const_hkKindString
	JNE  handoff
	MOVL 40(DI)(R8*1), AX
	CMPB (SI)(AX*1), $const_hkTagConsString
	JNE  flat
	CMPL const_hkConsRight(SI)(AX*1), $0
	JNE  handoff
	MOVL const_hkConsLeft(SI)(AX*1), AX
flat:
	MOVL const_hkBody(SI)(AX*1), R9
	CMPQ R9, $const_hkScanMax
	JHI  handoff
	LEAQ const_hkStrBytes(SI)(AX*1), AX
	MOVQ $0x03ff678200000000, R10
	MOVQ $0x47fffffe87fffffe, R12
scan:
	TESTQ R9, R9
	JEQ  same
	MOVBLZX (AX), CX
	CMPL CX, $128
	JAE  handoff
	CMPL CX, $64
	JAE  high
	BTQ  CX, R10
	JCC  handoff
	JMP  next
high:
	SUBL $64, CX
	BTQ  CX, R12
	JCC  handoff
next:
	INCQ AX
	DECQ R9
	JMP  scan
same:
	MOVOU 32(DI)(R8*1), X0
	OUTSLOT(AX)
	MOVOU X0, (AX)
	JMP  R11
handoff:
	HANDOFF

// handBoxLocals: R[a .. a+b-1] each a new box holding it, bumped from the allocation buffer after one
// check of its room for b boxes (none hands off); a slot that holds a box already keeps it.
TEXT ·handBoxLocals(SB), NOSPLIT|NOFRAME, $0-0
	SLOTA
	MOVQ  CX, R12
	SHRQ  $16, R12
	ANDQ  $0xFFFF, R12
	JEQ   done
rebump:
	MOVQ  const_hkHeapNext(SI), AX
	IMUL3Q $const_hkBoxTotal, R12, R8
	ADDQ  AX, R8
	CMPQ  R8, const_hkHeapLimit(SI)
	JHI   refill
	MOVQ  $const_hkBoxHeader, R9
loop:
	CMPQ  (DI)(R10*1), $const_hkKindBox
	JEQ   next
	MOVQ  R9, (SI)(AX*1)
	MOVOU (DI)(R10*1), X0
	MOVOU X0, const_hkBody(SI)(AX*1)
	MOVQ  $const_hkKindBox, (DI)(R10*1)
	MOVQ  AX, 8(DI)(R10*1)
	ADDQ  $const_hkBoxTotal, AX
next:
	ADDQ  $16, R10
	DECQ  R12
	JNZ   loop
	MOVQ  AX, const_hkHeapNext(SI)
done:
	JMP   R11
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handFieldBits: a step on its first argument's internal field data[1], a Number of flag bits
// (hand_arm64.s's handFieldBits).
TEXT ·handFieldBits(SB), NOSPLIT|NOFRAME, $0-0
	FASTDATA(R9, 4)
	MOVQ CX, R10
	SHRQ $32, R10
	ANDQ $0xFFFF, R10
	JEQ  handoff
	CMPQ 32(DI)(R8*1), $const_hkKindObject
	JNE  handoff
	MOVL 40(DI)(R8*1), R10
	CMPL const_hkObjCount(SI)(R10*1), $0
	JEQ  handoff
	MOVL const_hkEntName(SI)(R10*1), R12
	CMPL R12, (const_hkElemCellBase+8)(SI)(R9*1)
	JNE  handoff
	MOVL const_hkEntFlags(SI)(R10*1), R12
	ANDL $const_hkPropHidden, R12
	CMPL R12, $const_hkPropPrivate
	JNE  handoff
	CMPQ const_hkEntValue(SI)(R10*1), $const_hkKindContext
	JNE  handoff
	MOVL (const_hkEntValue+8)(SI)(R10*1), R10
	// R10: the field's slot less hkCtxSlots, R12 its flags, R13 the bits.
	CVTTSD2SQ (const_hkElemCellBase+24)(SI)(R9*1), R12
	MOVL const_hkCtxLen(SI)(R10*1), R13
	CMPQ R12, R13
	JCC  handoff
	SHLQ $4, R12
	ADDQ R12, R10
	CMPQ const_hkCtxSlots(SI)(R10*1), $const_hkKindNumber
	JNE  handoff
	CVTTSD2SQ (const_hkCtxSlots+8)(SI)(R10*1), R12
	CVTTSD2SQ (const_hkElemCellBase+56)(SI)(R9*1), R13
	TESTQ R13, R12
	JNE  handoff
	CVTTSD2SQ (const_hkElemCellBase+40)(SI)(R9*1), R13
	NOTQ R13
	ANDQ R13, R12
	CVTSQ2SD R12, X0
	MOVSD X0, (const_hkCtxSlots+8)(SI)(R10*1)
	OUTSLOT(AX)
	MOVQ $const_hkKindUndef, (AX)
	MOVQ $0, 8(AX)
	JMP  R11
handoff:
	HANDOFF

// handStreamStarted: a readable stream controller's start step (hand_arm64.s's handStreamStarted).
TEXT ·handStreamStarted(SB), NOSPLIT|NOFRAME, $0-0
	FASTDATA(R9, 10)
	MOVQ CX, R10
	SHRQ $32, R10
	ANDQ $0xFFFF, R10
	JEQ  handoff
	CMPQ 32(DI)(R8*1), $const_hkKindObject
	JNE  handoff
	// BX: the key, R10 the controller's fields, R12 its flags' slot, R13 the flags it is to have.
	MOVL 40(DI)(R8*1), AX
	MOVL (const_hkElemCellBase+8)(SI)(R9*1), BX
	SFIELDS(AX, BX, R10)
	SDATA(24, CX)
	SFIELD(R10, CX, R12)
	CMPQ const_hkCtxSlots(SI)(R12*1), $const_hkKindNumber
	JNE  handoff
	CVTTSD2SQ (const_hkCtxSlots+8)(SI)(R12*1), R13
	SDATA(40, CX)
	ORQ  CX, R13
	SDATA(56, CX)
	TESTQ CX, R13
	JNE  answer
	// R8: the stream's fields.
	SDATA(72, CX)
	SFIELD(R10, CX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindObject
	JNE  handoff
	MOVL (const_hkCtxSlots+8)(SI)(AX*1), AX
	SFIELDS(AX, BX, R8)
	SDATA(24, CX)
	SFIELD(R8, CX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindNumber
	JNE  handoff
	CVTTSD2SQ (const_hkCtxSlots+8)(SI)(AX*1), AX
	SDATA(88, CX)
	ANDQ CX, AX
	SDATA(104, CX)
	CMPQ AX, CX
	JNE  answer
	SDATA(120, CX)
	SFIELD(R8, CX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindUndef
	JEQ  hwm
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindObject
	JNE  handoff
	MOVL (const_hkCtxSlots+8)(SI)(AX*1), AX
	SFIELDS(AX, BX, R8)
	SDATA(136, CX)
	SFIELD(R8, CX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindNumber
	JNE  handoff
	MOVSD (const_hkCtxSlots+8)(SI)(AX*1), X0
	XORPD X1, X1
	UCOMISD X1, X0
	JHI  handoff
hwm:
	SDATA(152, CX)
	SFIELD(R10, CX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindNumber
	JNE  handoff
	MOVSD (const_hkCtxSlots+8)(SI)(AX*1), X0
	XORPD X1, X1
	UCOMISD X1, X0
	JHI  handoff
answer:
	CVTSQ2SD R13, X0
	MOVSD X0, (const_hkCtxSlots+8)(SI)(R12*1)
	OUTSLOT(AX)
	MOVQ $const_hkKindUndef, (AX)
	MOVQ $0, 8(AX)
	JMP  R11
handoff:
	HANDOFF

// handWritableStarted: a writable stream controller's start step (hand_arm64.s's
// handWritableStarted).
TEXT ·handWritableStarted(SB), NOSPLIT|NOFRAME, $0-0
	FASTDATA(R9, 9)
	MOVQ CX, R10
	SHRQ $32, R10
	ANDQ $0xFFFF, R10
	JEQ  handoff
	CMPQ 32(DI)(R8*1), $const_hkKindObject
	JNE  handoff
	// BX: the key, R10 the controller's fields, R12 its flags' slot, R13 the flags it is to have.
	MOVL 40(DI)(R8*1), AX
	MOVL (const_hkElemCellBase+8)(SI)(R9*1), BX
	SFIELDS(AX, BX, R10)
	SDATA(24, CX)
	SFIELD(R10, CX, R12)
	CMPQ const_hkCtxSlots(SI)(R12*1), $const_hkKindNumber
	JNE  handoff
	CVTTSD2SQ (const_hkCtxSlots+8)(SI)(R12*1), R13
	SDATA(40, CX)
	ORQ  CX, R13
	// R8: the stream's fields.
	SDATA(56, CX)
	SFIELD(R10, CX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindObject
	JNE  handoff
	MOVL (const_hkCtxSlots+8)(SI)(AX*1), AX
	SFIELDS(AX, BX, R8)
	SDATA(72, CX)
	SFIELD(R8, CX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindUndef
	JNE  answer
	SDATA(24, CX)
	SFIELD(R8, CX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindNumber
	JNE  handoff
	CVTTSD2SQ (const_hkCtxSlots+8)(SI)(AX*1), AX
	SDATA(88, CX)
	ANDQ CX, AX
	SDATA(104, CX)
	CMPQ AX, CX
	JEQ  handoff
	SDATA(120, CX)
	SFIELD(R10, CX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindNumber
	JNE  handoff
	SDATA(136, CX)
	SFIELD(R10, CX, R8)
	CMPQ const_hkCtxSlots(SI)(R8*1), $const_hkKindNumber
	JNE  handoff
	MOVSD (const_hkCtxSlots+8)(SI)(AX*1), X0
	UCOMISD (const_hkCtxSlots+8)(SI)(R8*1), X0
	JNE  handoff
	JPS  handoff
answer:
	CVTSQ2SD R13, X0
	MOVSD X0, (const_hkCtxSlots+8)(SI)(R12*1)
	OUTSLOT(AX)
	MOVQ $const_hkKindUndef, (AX)
	MOVQ $0, 8(AX)
	JMP  R11
handoff:
	HANDOFF

// SPROMISE leaves in cell the ref of the promise cell of the object whose ref is obj, handing off
// unless it is pending.
#define SPROMISE(obj, cell) \
	MOVL const_hkObjInt(SI)(obj*1), cell; \
	TESTL cell, cell; \
	JEQ  handoff; \
	CMPB (SI)(cell*1), $const_hkTagPromise; \
	JNE  handoff; \
	CMPL const_hkPromState(SI)(cell*1), $0; \
	JNE  handoff

// SREMEMBERED hands off when the cell whose ref is ref is old and not in the remembered set
// (mem.Barrier).
#define SREMEMBERED(ref) \
	TESTB $const_hkOld, const_hkGCFlags(SI)(ref*1); \
	JEQ  3(PC); \
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(ref*1); \
	JEQ  handoff

// SSETTLE fulfills the pending promise cell cell with undefined, its reactions joining the job queue
// (handResolveFn's commit); AX, R12 and R13 are scratch.
#define SSETTLE(cell, done, link, joined) \
	MOVL $const_hkPromFulfilled, const_hkPromState(SI)(cell*1); \
	MOVQ $const_hkKindUndef, const_hkPromResult(SI)(cell*1); \
	MOVQ $0, (const_hkPromResult+8)(SI)(cell*1); \
	MOVL const_hkPromHead(SI)(cell*1), R12; \
	TESTL R12, R12; \
	JEQ  done; \
	MOVL const_hkPromTail(SI)(cell*1), AX; \
	MOVL $0, const_hkPromHead(SI)(cell*1); \
	MOVL $0, const_hkPromTail(SI)(cell*1); \
	MOVL const_hkJobTail(SI), R13; \
	TESTL R13, R13; \
	JNE  link; \
	MOVL R12, const_hkJobHead(SI); \
	JMP  joined; \
link: \
	MOVL R12, const_hkReactNext(SI)(R13*1); \
joined: \
	MOVL AX, const_hkJobTail(SI); \
done:

// handSinkWrote: a writable stream controller's steps when its sink's write fulfills
// (hand_arm64.s's handSinkWrote). HdrScratch0 keeps the write's promise cell, HdrScratch1 the
// queue's elements cell, HdrScratch2 the ready promise's cell (0 for none) across the checks.
TEXT ·handSinkWrote(SB), NOSPLIT|NOFRAME, $0-0
	CMPL const_hkPromiseProto(SI), $0
	JEQ  handoff
	FASTDATA(R9, 17)
	MOVQ CX, R10
	SHRQ $32, R10
	ANDQ $0xFFFF, R10
	JEQ  handoff
	CMPQ 32(DI)(R8*1), $const_hkKindObject
	JNE  handoff
	// BX: the key, R10 the controller's fields, R8 its stream's.
	MOVL 40(DI)(R8*1), AX
	MOVL (const_hkElemCellBase+8)(SI)(R9*1), BX
	SFIELDS(AX, BX, R10)
	SDATA(24, CX)
	SFIELD(R10, CX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindObject
	JNE  handoff
	MOVL (const_hkCtxSlots+8)(SI)(AX*1), AX
	SFIELDS(AX, BX, R8)
	SDATA(40, CX)
	SFIELD(R8, CX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindObject
	JNE  handoff
	MOVL (const_hkCtxSlots+8)(SI)(AX*1), AX
	SPROMISE(AX, CX)
	MOVQ CX, const_hkScratch0(SI)
	// No close queued or in flight; the stream writable, R13 its flags.
	SDATA(56, CX)
	SFIELD(R8, CX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindUndef
	JNE  handoff
	SDATA(72, CX)
	SFIELD(R8, CX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindUndef
	JNE  handoff
	SDATA(88, CX)
	SFIELD(R8, CX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindNumber
	JNE  handoff
	CVTTSD2SQ (const_hkCtxSlots+8)(SI)(AX*1), R13
	SDATA(104, CX)
	MOVQ R13, AX
	ANDQ CX, AX
	SDATA(120, CX)
	CMPQ AX, CX
	JNE  handoff
	// The queue: no sizes, its head its last entry (R12 its count), its array's elements cell as long.
	SDATA(216, CX)
	SFIELD(R10, CX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindUndef
	JNE  handoff
	SDATA(168, CX)
	SFIELD(R10, CX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindNumber
	JNE  handoff
	CVTTSD2SQ (const_hkCtxSlots+8)(SI)(AX*1), R12
	INCQ R12
	SDATA(184, CX)
	SFIELD(R10, CX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindNumber
	JNE  handoff
	CVTTSD2SQ (const_hkCtxSlots+8)(SI)(AX*1), AX
	CMPQ R12, AX
	JNE  handoff
	SDATA(152, CX)
	SFIELD(R10, CX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindObject
	JNE  handoff
	MOVL (const_hkCtxSlots+8)(SI)(AX*1), AX
	MOVL const_hkObjInt(SI)(AX*1), AX
	TESTL AX, AX
	JEQ  handoff
	CMPB (SI)(AX*1), $const_hkTagElements
	JNE  handoff
	TESTB $const_hkElemStride8, const_hkElemFmt(SI)(AX*1)
	JNE  handoff
	MOVL const_hkElemLength(SI)(AX*1), CX
	CMPQ CX, R12
	JNE  handoff
	MOVQ AX, const_hkScratch1(SI)
	// X2: the total less the write's size 1, not below 0; R12 whether the high-water mark less it is
	// not positive (backpressure), AX whether the stream has backpressure now.
	SDATA(200, CX)
	SFIELD(R10, CX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindNumber
	JNE  handoff
	MOVSD (const_hkCtxSlots+8)(SI)(AX*1), X2
	MOVQ $0x3FF0000000000000, AX
	MOVQ AX, X0
	SUBSD X0, X2
	XORPD X0, X0
	UCOMISD X0, X2
	JCC  total
	XORPD X2, X2
total:
	SDATA(232, CX)
	SFIELD(R10, CX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindNumber
	JNE  handoff
	MOVSD (const_hkCtxSlots+8)(SI)(AX*1), X0
	SUBSD X2, X0
	XORPD X1, X1
	UCOMISD X0, X1
	SETCC AL
	MOVBQZX AL, R12
	SDATA(136, CX)
	XORL AX, AX
	TESTQ CX, R13
	SETNE AL
	// R13: the flags the stream is to have; HdrScratch2 the writer's ready promise cell to fulfill.
	MOVQ CX, BX
	NOTQ BX
	ANDQ BX, R13
	TESTQ R12, R12
	JEQ  ready
	ORQ  CX, R13
ready:
	MOVQ $0, const_hkScratch2(SI)
	CMPQ AX, R12
	JEQ  barrier
	SDATA(248, CX)
	SFIELD(R8, CX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindUndef
	JEQ  barrier
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindObject
	JNE  handoff
	TESTQ R12, R12
	JNE  handoff
	MOVL (const_hkCtxSlots+8)(SI)(AX*1), AX
	MOVL (const_hkElemCellBase+8)(SI)(R9*1), BX
	SFIELDS(AX, BX, CX)
	SDATA(264, BX)
	SFIELD(CX, BX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindObject
	JNE  handoff
	MOVL (const_hkCtxSlots+8)(SI)(AX*1), AX
	SPROMISE(AX, CX)
	MOVQ CX, const_hkScratch2(SI)
barrier:
	// The promises (CX, BX) young or remembered, and the job queue's tail each one's reactions join
	// (the queue's, then the write's last reaction), R12.
	MOVQ const_hkScratch0(SI), CX
	SREMEMBERED(CX)
	MOVQ const_hkScratch2(SI), BX
	TESTL BX, BX
	JEQ  wtail
	SREMEMBERED(BX)
wtail:
	MOVL const_hkJobTail(SI), R12
	CMPL const_hkPromHead(SI)(CX*1), $0
	JEQ  rtail
	TESTL R12, R12
	JEQ  wlast
	SREMEMBERED(R12)
wlast:
	MOVL const_hkPromTail(SI)(CX*1), R12
rtail:
	TESTL BX, BX
	JEQ  commit
	CMPL const_hkPromHead(SI)(BX*1), $0
	JEQ  commit
	TESTL R12, R12
	JEQ  commit
	SREMEMBERED(R12)
commit:
	// The stream's flags, the write no longer in flight, the queue empty (its slots holes, its
	// length, head and count 0, its total X2).
	SDATA(88, AX)
	SFIELD(R8, AX, R12)
	CVTSQ2SD R13, X0
	MOVSD X0, (const_hkCtxSlots+8)(SI)(R12*1)
	SDATA(40, AX)
	SFIELD(R8, AX, R12)
	MOVQ $const_hkKindUndef, const_hkCtxSlots(SI)(R12*1)
	MOVQ $0, (const_hkCtxSlots+8)(SI)(R12*1)
	MOVQ const_hkScratch1(SI), R8
	MOVL const_hkElemLength(SI)(R8*1), R13
	LEAQ const_hkElemCellBase(R8), R12
holes:
	TESTQ R13, R13
	JEQ  emptied
	MOVQ $const_hkKindMissing, (SI)(R12*1)
	MOVQ $0, 8(SI)(R12*1)
	ADDQ $16, R12
	DECQ R13
	JMP  holes
emptied:
	MOVL $0, const_hkElemLength(SI)(R8*1)
	SDATA(168, AX)
	SFIELD(R10, AX, R12)
	MOVQ $0, const_hkCtxSlots(SI)(R12*1)
	MOVQ $0, (const_hkCtxSlots+8)(SI)(R12*1)
	SDATA(184, AX)
	SFIELD(R10, AX, R12)
	MOVQ $0, const_hkCtxSlots(SI)(R12*1)
	MOVQ $0, (const_hkCtxSlots+8)(SI)(R12*1)
	SDATA(200, AX)
	SFIELD(R10, AX, R12)
	MOVSD X2, (const_hkCtxSlots+8)(SI)(R12*1)
	// The write's promise fulfilled, its reactions joining the job queue, then the ready promise's.
	SSETTLE(CX, wdone, wlink, wjoined)
	TESTL BX, BX
	JEQ  answer
	SSETTLE(BX, rdone, rlink, rjoined)
answer:
	OUTSLOT(AX)
	MOVQ $const_hkKindUndef, (AX)
	MOVQ $0, 8(AX)
	JMP  R11
handoff:
	HANDOFF

// PCTORCOPY copies the 16 bytes at o in the object at BX to o in both resolving functions' objects of
// the block at R12 (handPromiseCtor).
#define PCTORCOPY(o) \
	MOVOU o(BX), X0; \
	MOVOU X0, (const_hkPctorResolve+o)(R12); \
	MOVOU X0, (const_hkPctorReject+o)(R12)

// handPromiseCtor: new Promise(executor), hand_arm64.s's handPromiseCtor (R8 slot b's displacement,
// AX the data's elements).
TEXT ·handPromiseCtor(SB), NOSPLIT|NOFRAME, $0-0
	BTQ  $48, CX
	JCC  handoff
	MOVQ CX, AX
	SHRQ $32, AX
	TESTW AX, AX
	JEQ  handoff
	CMPQ 32(DI)(R8*1), $const_hkKindFunction
	JNE  handoff
	FASTDATA(AX, const_hkPctorData)
	// R9: the realm's %Promise.prototype%, the data's.
	MOVL const_hkPromiseProto(SI), R9
	TESTL R9, R9
	JEQ  handoff
	CMPL R9, const_hkElemCellBase+8(SI)(AX*1)
	JNE  handoff
	// R10: the arguments' copy past the out slot, the stack's room checked.
	MOVQ const_hkStackSP(SI), R10
	ADDQ $(const_hkFrameHeader+16), R10
	LEAQ 32(R10), BX
	CMPQ BX, const_hkStackLimit(SI)
	JHI  handoff
	// R13: the block, R12 its address.
rebump:
	MOVQ const_hkHeapNext(SI), R13
	LEAQ const_hkPctorTotal(R13), BX
	CMPQ BX, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ BX, const_hkHeapNext(SI)
	LEAQ (SI)(R13*1), R12
	// The promise's object, of %Promise.prototype% over its cell, and the cell, pending.
	MOVQ $const_hkExoObjHeader, BX
	MOVQ BX, (R12)
	MOVQ $0, 8(R12)
	MOVQ $0, 16(R12)
	MOVQ $0, 24(R12)
	MOVQ $0, const_hkEntriesStart(R12)
	MOVL R9, const_hkObjProto(R12)
	LEAQ const_hkPctorProm(R13), BX
	MOVL BX, const_hkObjInt(R12)
	MOVQ $const_hkPromHeader, BX
	MOVQ BX, const_hkPctorProm(R12)
	MOVQ $0, (const_hkPctorProm+8)(R12)
	MOVQ R13, BX
	SHLQ $32, BX
	MOVQ BX, (const_hkPctorProm+16)(R12)
	MOVQ $0, (const_hkPctorProm+24)(R12)
	MOVQ $0, (const_hkPctorProm+32)(R12)
	// The box, false; the arguments, the promise and the box.
	MOVQ $const_hkBoxHeader, BX
	MOVQ BX, const_hkPctorBox(R12)
	MOVQ $const_hkKindBool, (const_hkPctorBox+8)(R12)
	MOVQ $0, (const_hkPctorBox+16)(R12)
	MOVQ $const_hkPctorArgsHeader, BX
	MOVQ BX, const_hkPctorArgs(R12)
	MOVQ $(2|2<<32), BX
	MOVQ BX, (const_hkPctorArgs+8)(R12)
	MOVQ $0, (const_hkPctorArgs+16)(R12)
	MOVQ $const_hkKindObject, (const_hkPctorArgs+24)(R12)
	MOVQ R13, (const_hkPctorArgs+32)(R12)
	MOVQ $const_hkKindBox, (const_hkPctorArgs+40)(R12)
	LEAQ const_hkPctorBox(R13), BX
	MOVQ BX, (const_hkPctorArgs+48)(R12)
	// The functions: a fresh header and the data's function's body each, over its bound cell.
	MOVL const_hkElemCellBase+56(SI)(AX*1), BX
	ADDQ SI, BX
	MOVQ $const_hkFnObjHeader, R9
	MOVQ R9, const_hkPctorResolve(R12)
	MOVQ R9, const_hkPctorReject(R12)
	PCTORCOPY(8)
	PCTORCOPY(24)
	PCTORCOPY(40)
	PCTORCOPY(56)
	PCTORCOPY(72)
	PCTORCOPY(88)
	LEAQ const_hkPctorResolveBound(R13), R9
	MOVL R9, (const_hkPctorResolve+const_hkObjInt)(R12)
	LEAQ const_hkPctorRejectBound(R13), R9
	MOVL R9, (const_hkPctorReject+const_hkObjInt)(R12)
	// The bound cells: the realm's resolve or reject target, the undefined this, the arguments.
	MOVQ $const_hkPctorBoundHeader, R9
	MOVQ R9, const_hkPctorResolveBound(R12)
	MOVQ R9, const_hkPctorRejectBound(R12)
	MOVL const_hkElemCellBase+72(SI)(AX*1), BX
	SHLQ $32, BX
	MOVL const_hkElemCellBase+24(SI)(AX*1), R9
	ORQ  BX, R9
	MOVQ R9, (const_hkPctorResolveBound+8)(R12)
	MOVL const_hkElemCellBase+40(SI)(AX*1), R9
	ORQ  BX, R9
	MOVQ R9, (const_hkPctorRejectBound+8)(R12)
	LEAQ const_hkPctorArgs(R13), R9
	MOVQ R9, (const_hkPctorResolveBound+16)(R12)
	MOVQ R9, (const_hkPctorRejectBound+16)(R12)
	// The promise in slot b; the executor called with this undefined and the two functions.
	MOVQ $const_hkKindObject, (DI)(R8*1)
	MOVQ R13, 8(DI)(R8*1)
	MOVOU 32(DI)(R8*1), X3
	MOVQ $const_hkKindUndef, BX
	MOVQ BX, X2
	ADDQ SI, R10
	MOVQ $const_hkKindFunction, (R10)
	LEAQ const_hkPctorResolve(R13), BX
	MOVQ BX, 8(R10)
	MOVQ $const_hkKindFunction, 16(R10)
	LEAQ const_hkPctorReject(R13), BX
	MOVQ BX, 24(R10)
	SUBQ DI, R10
	LEAQ -32(R10), R8
	MOVL CX, CX
	MOVQ $(2<<32|1<<51), BX
	ORQ  BX, CX
	JMP  ·handCallJS(SB)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// PFINCOPY copies the 16 bytes at o in the object at BX to o in both thunks' objects of the block at
// R12 (handPromiseFinally).
#define PFINCOPY(o) \
	MOVOU o(BX), X0; \
	MOVOU X0, (const_hkPfinThen+o)(R12); \
	MOVOU X0, (const_hkPfinCatch+o)(R12)

// handPromiseFinally: Promise.prototype.finally(onFinally), hand_arm64.s's handPromiseFinally (R8
// the operands' displacement, AX the data's elements).
TEXT ·handPromiseFinally(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, AX
	SHRQ $32, AX
	TESTW AX, AX
	JEQ  handoff
	CMPQ 32(DI)(R8*1), $const_hkKindFunction
	JNE  handoff
	CMPQ (DI)(R8*1), $const_hkKindObject
	JNE  handoff
	FASTDATA(AX, const_hkPfinData)
	// R9: the realm's %Promise.prototype%, the data's and the receiver's prototype.
	MOVL const_hkPromiseProto(SI), R9
	TESTL R9, R9
	JEQ  handoff
	CMPL R9, const_hkElemCellBase+8(SI)(AX*1)
	JNE  handoff
	MOVL 8(DI)(R8*1), BX
	CMPL R9, const_hkObjProto(SI)(BX*1)
	JNE  handoff
	// R10: the operands' copy past the out slot, the stack's room checked.
	MOVQ const_hkStackSP(SI), R10
	ADDQ $(const_hkFrameHeader+16), R10
	LEAQ 64(R10), BX
	CMPQ BX, const_hkStackLimit(SI)
	JHI  handoff
	// R13: the block, R12 its address.
rebump:
	MOVQ const_hkHeapNext(SI), R13
	LEAQ const_hkPfinTotal(R13), BX
	CMPQ BX, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ BX, const_hkHeapNext(SI)
	LEAQ (SI)(R13*1), R12
	// The thunks' objects: a fresh header and the data's thunk's body each, over its bound cell.
	MOVL const_hkElemCellBase+56(SI)(AX*1), BX
	ADDQ SI, BX
	MOVQ $const_hkFnObjHeader, R9
	MOVQ R9, const_hkPfinThen(R12)
	MOVQ R9, const_hkPfinCatch(R12)
	PFINCOPY(8)
	PFINCOPY(24)
	PFINCOPY(40)
	PFINCOPY(56)
	PFINCOPY(72)
	PFINCOPY(88)
	LEAQ const_hkPfinThenBound(R13), R9
	MOVL R9, (const_hkPfinThen+const_hkObjInt)(R12)
	LEAQ const_hkPfinCatchBound(R13), R9
	MOVL R9, (const_hkPfinCatch+const_hkObjInt)(R12)
	// The bound cells: the realm's finally thunk, the undefined this, the arguments.
	MOVQ $const_hkPctorBoundHeader, R9
	MOVQ R9, const_hkPfinThenBound(R12)
	MOVQ R9, const_hkPfinCatchBound(R12)
	MOVL const_hkElemCellBase+72(SI)(AX*1), BX
	SHLQ $32, BX
	MOVL const_hkElemCellBase+40(SI)(AX*1), R9
	ORQ  BX, R9
	MOVQ R9, (const_hkPfinThenBound+8)(R12)
	MOVQ R9, (const_hkPfinCatchBound+8)(R12)
	LEAQ const_hkPfinThenArgs(R13), R9
	MOVQ R9, (const_hkPfinThenBound+16)(R12)
	LEAQ const_hkPfinCatchArgs(R13), R9
	MOVQ R9, (const_hkPfinCatchBound+16)(R12)
	// The arguments: onFinally, %Promise%, isCatch.
	MOVQ $const_hkPfinArgsHeader, R9
	MOVQ R9, const_hkPfinThenArgs(R12)
	MOVQ R9, const_hkPfinCatchArgs(R12)
	MOVQ $(3|3<<32), R9
	MOVQ R9, (const_hkPfinThenArgs+8)(R12)
	MOVQ R9, (const_hkPfinCatchArgs+8)(R12)
	MOVQ $0, (const_hkPfinThenArgs+16)(R12)
	MOVQ $0, (const_hkPfinCatchArgs+16)(R12)
	MOVOU 32(DI)(R8*1), X0
	MOVOU X0, (const_hkPfinThenArgs+24)(R12)
	MOVOU X0, (const_hkPfinCatchArgs+24)(R12)
	MOVOU const_hkElemCellBase+16(SI)(AX*1), X0
	MOVOU X0, (const_hkPfinThenArgs+40)(R12)
	MOVOU X0, (const_hkPfinCatchArgs+40)(R12)
	MOVQ $const_hkKindBool, (const_hkPfinThenArgs+56)(R12)
	MOVQ $0, (const_hkPfinThenArgs+64)(R12)
	MOVQ $const_hkKindBool, (const_hkPfinCatchArgs+56)(R12)
	MOVQ $1, (const_hkPfinCatchArgs+64)(R12)
	// then(thenFinally, catchFinally) on the receiver.
	ADDQ SI, R10
	MOVOU (DI)(R8*1), X0
	MOVOU X0, (R10)
	MOVQ $const_hkKindFunction, 32(R10)
	LEAQ const_hkPfinThen(R13), R9
	MOVQ R9, 40(R10)
	MOVQ $const_hkKindFunction, 48(R10)
	LEAQ const_hkPfinCatch(R13), R9
	MOVQ R9, 56(R10)
	SUBQ DI, R10
	MOVQ R10, R8
	MOVL CX, CX
	MOVQ $(2<<32), R9
	ORQ  R9, CX
	JMP  ·handPromiseThen(SB)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// SLOTBOX leaves the ref of the box the function the call at R8 calls closes over (its upvalue 0) in
// AX.
#define SLOTBOX \
	MOVL 24(DI)(R8*1), AX; \
	MOVL const_hkObjInt(SI)(AX*1), AX; \
	MOVL const_hkFuncUpvals(SI)(AX*1), AX; \
	MOVL const_hkBody(SI)(AX*1), AX

// handSlotGet: the value of the box an accessor's getter closes over (VM.NewSlotAccessor); an empty
// box, a lazy value not loaded yet, hands off.
TEXT ·handSlotGet(SB), NOSPLIT|NOFRAME, $0-0
	SLOTBOX
	CMPQ const_hkBody(SI)(AX*1), $const_hkKindMissing
	JEQ  handoff
	MOVOU const_hkBody(SI)(AX*1), X0
	OUTSLOT(R9)
	MOVOU X0, (R9)
	JMP  R11
handoff:
	HANDOFF

// handSlotSet: the box an accessor's setter closes over (VM.NewSlotAccessor) = the first argument,
// undefined when none; the answer undefined. A ref into an old box outside the remembered set
// hands off (mem.Barrier).
TEXT ·handSlotSet(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ $const_hkKindUndef, R9
	MOVQ R9, X0
	MOVQ CX, R10
	SHRQ $32, R10
	TESTW R10, R10
	JEQ  box
	MOVOU 32(DI)(R8*1), X0
	MOVQ 32(DI)(R8*1), R9
box:
	SLOTBOX
	CMPQ R9, $const_hkKindNull
	JHI  young
	CMPQ R9, $const_hkKindString
	JEQ  young
store:
	MOVOU X0, const_hkBody(SI)(AX*1)
	OUTSLOT(R9)
	MOVQ $const_hkKindUndef, (R9)
	MOVQ $0, 8(R9)
	JMP  R11
young:
	TESTB $const_hkOld, const_hkGCFlags(SI)(AX*1)
	JEQ  store
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(AX*1)
	JNE  store
handoff:
	HANDOFF

// handQueueCallback is hand_arm64.s's: a callback queue's enqueue (js.FastQueueCallback).
TEXT ·handQueueCallback(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R9
	SHRQ $32, R9
	CMPW R9, $1
	JNE  handoff
	CMPQ 32(DI)(R8*1), $const_hkKindFunction
	JNE  handoff
	FASTDATA(AX, 2)
	CMPQ (const_hkElemSlots+16)(SI)(AX*1), $const_hkKindObject
	JNE  handoff
	MOVL (const_hkElemSlots+24)(SI)(AX*1), BX
	MOVL const_hkObjInt(SI)(BX*1), BX
	TESTL BX, BX
	JEQ  handoff
	CMPB (SI)(BX*1), $const_hkTagElements
	JNE  handoff
	CMPB const_hkElemFmt(SI)(BX*1), $const_hkElemHoley
	JHI  handoff
	MOVL const_hkElemLength(SI)(BX*1), R10
	LEAL 3(R10), R12
	CMPL R12, const_hkElemCap(SI)(BX*1)
	JHI  handoff
	MOVQ const_hkContinuation(SI), R13
	CMPQ R13, $const_hkKindMissing
	JEQ  handoff
	CMPQ R13, $const_hkKindElemDesc
	JEQ  handoff
	CMPQ R13, $const_hkKindSmi
	JEQ  handoff
	// The callback is a reference: a young or remembered cell only.
	TESTB $const_hkOld, const_hkGCFlags(SI)(BX*1)
	JEQ  store
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(BX*1)
	JEQ  handoff
store:
	MOVB $const_hkElemHoley, const_hkElemFmt(SI)(BX*1)
	SHLQ $4, R10
	ADDQ BX, R10
	MOVOU 32(DI)(R8*1), X0
	MOVOU X0, const_hkElemSlots(SI)(R10*1)
	MOVQ $const_hkKindUndef, (const_hkElemSlots+16)(SI)(R10*1)
	MOVQ $0, (const_hkElemSlots+24)(SI)(R10*1)
	MOVOU const_hkContinuation(SI), X0
	MOVOU X0, (const_hkElemSlots+32)(SI)(R10*1)
	MOVL R12, const_hkElemLength(SI)(BX*1)
	OUTSLOT(R9)
	MOVQ $const_hkKindUndef, (R9)
	MOVQ $0, 8(R9)
	JMP  R11
handoff:
	HANDOFF

// SSLOTKIND hands off unless the context slot at slot (an offset from hkCtxSlots) is of kind k.
#define SSLOTKIND(slot, k) \
	CMPQ const_hkCtxSlots(SI)(slot*1), $k; \
	JNE  handoff

// handPipeRead: a pipe's read once its writer is ready (hand_arm64.s's handPipeRead). HdrScratch0
// keeps the state's ref, HdrScratch1 the controller's, HdrScratch2 the requests' elements cell; the
// commit finds the fields again from them.
TEXT ·handPipeRead(SB), NOSPLIT|NOFRAME, $0-0
	CMPL const_hkPromiseProto(SI), $0
	JEQ  handoff
	FASTDATA(R9, 26)
	MOVQ CX, R10
	SHRQ $32, R10
	ANDQ $0xFFFF, R10
	JEQ  handoff
	CMPQ 32(DI)(R8*1), $const_hkKindObject
	JNE  handoff
	// BX: the key, R10 the state's fields.
	MOVL 40(DI)(R8*1), AX
	MOVQ AX, const_hkScratch0(SI)
	MOVL (const_hkElemCellBase+8)(SI)(R9*1), BX
	SFIELDS(AX, BX, R10)
	SDATA(24, CX)
	SFIELD(R10, CX, AX)
	SSLOTKIND(AX, const_hkKindNumber)
	CVTTSD2SQ (const_hkCtxSlots+8)(SI)(AX*1), AX
	SDATA(40, CX)
	TESTQ CX, AX
	JNE  answer
	// R12: the reader's fields, R13 its stream's: readable, not bytes.
	SDATA(56, CX)
	SFIELD(R10, CX, AX)
	SSLOTKIND(AX, const_hkKindObject)
	MOVL (const_hkCtxSlots+8)(SI)(AX*1), AX
	SFIELDS(AX, BX, R12)
	SDATA(72, CX)
	SFIELD(R12, CX, AX)
	SSLOTKIND(AX, const_hkKindObject)
	MOVL (const_hkCtxSlots+8)(SI)(AX*1), AX
	SFIELDS(AX, BX, R13)
	SDATA(24, CX)
	SFIELD(R13, CX, AX)
	SSLOTKIND(AX, const_hkKindNumber)
	CVTTSD2SQ (const_hkCtxSlots+8)(SI)(AX*1), AX
	SDATA(120, CX)
	TESTQ CX, AX
	JNE  handoff
	SDATA(88, CX)
	ANDQ CX, AX
	SDATA(104, CX)
	CMPQ AX, CX
	JNE  handoff
	// The stream's reader the state's.
	SDATA(56, CX)
	SFIELD(R13, CX, AX)
	SSLOTKIND(AX, const_hkKindObject)
	MOVL (const_hkCtxSlots+8)(SI)(AX*1), AX
	SFIELD(R10, CX, R8)
	CMPL (const_hkCtxSlots+8)(SI)(R8*1), AX
	JNE  handoff
	// R10: the controller's fields; its queue empty.
	SDATA(152, CX)
	SFIELD(R13, CX, AX)
	SSLOTKIND(AX, const_hkKindObject)
	MOVL (const_hkCtxSlots+8)(SI)(AX*1), AX
	MOVQ AX, const_hkScratch1(SI)
	SFIELDS(AX, BX, R10)
	SDATA(168, CX)
	SFIELD(R10, CX, AX)
	SSLOTKIND(AX, const_hkKindNumber)
	MOVSD (const_hkCtxSlots+8)(SI)(AX*1), X0
	SDATA(184, CX)
	SFIELD(R10, CX, AX)
	SSLOTKIND(AX, const_hkKindNumber)
	UCOMISD (const_hkCtxSlots+8)(SI)(AX*1), X0
	JNE  handoff
	JPS  handoff
	// The requests' elements cell: room for one more, young or remembered.
	SDATA(200, CX)
	SFIELD(R12, CX, AX)
	SSLOTKIND(AX, const_hkKindObject)
	MOVL (const_hkCtxSlots+8)(SI)(AX*1), AX
	MOVL const_hkObjInt(SI)(AX*1), AX
	TESTL AX, AX
	JEQ  handoff
	SREMEMBERED(AX)
	CMPB (SI)(AX*1), $const_hkTagElements
	JNE  handoff
	TESTB $const_hkElemStride8, const_hkElemFmt(SI)(AX*1)
	JNE  handoff
	MOVL const_hkElemLength(SI)(AX*1), CX
	CMPL CX, const_hkElemCap(SI)(AX*1)
	JCC  handoff
	MOVQ AX, const_hkScratch2(SI)
	SDATA(216, CX)
	SFIELD(R12, CX, AX)
	SSLOTKIND(AX, const_hkKindNumber)
	// R13: the controller's flags; R12 which pull it makes (0 none, 1 again, 2 the transform's).
	SDATA(24, CX)
	SFIELD(R10, CX, AX)
	SSLOTKIND(AX, const_hkKindNumber)
	CVTTSD2SQ (const_hkCtxSlots+8)(SI)(AX*1), R13
	XORL R12, R12
	SDATA(232, CX)
	TESTQ CX, R13
	JNE  commit
	SDATA(248, CX)
	TESTQ CX, R13
	JEQ  commit
	MOVL $1, R12
	SDATA(264, CX)
	TESTQ CX, R13
	JNE  commit
	MOVL $2, R12
	// The transform's pull: R10 its fields.
	SDATA(296, CX)
	SFIELD(R10, CX, AX)
	SSLOTKIND(AX, const_hkKindNumber)
	MOVSD (const_hkCtxSlots+8)(SI)(AX*1), X0
	UCOMISD (const_hkElemCellBase+312)(SI)(R9*1), X0
	JNE  handoff
	JPS  handoff
	SDATA(328, CX)
	SFIELD(R10, CX, AX)
	SSLOTKIND(AX, const_hkKindObject)
	MOVL (const_hkCtxSlots+8)(SI)(AX*1), AX
	SFIELDS(AX, BX, R10)
	SREMEMBERED(R10)
	SDATA(24, CX)
	SFIELD(R10, CX, AX)
	SSLOTKIND(AX, const_hkKindNumber)
	// The backpressure-change promise: undefined or pending, young or remembered, as is the job queue's
	// tail its reactions join.
	SDATA(344, CX)
	SFIELD(R10, CX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindUndef
	JEQ  room
	SSLOTKIND(AX, const_hkKindObject)
	MOVL (const_hkCtxSlots+8)(SI)(AX*1), AX
	SPROMISE(AX, CX)
	SREMEMBERED(CX)
	CMPL const_hkPromHead(SI)(CX*1), $0
	JEQ  room
	MOVL const_hkJobTail(SI), AX
	TESTL AX, AX
	JEQ  room
	SREMEMBERED(AX)
room:
	MOVQ const_hkHeapNext(SI), AX
	ADDQ $(const_hkExoObjTotal+const_hkPromTotal+const_hkReactTotal), AX
	CMPQ AX, const_hkHeapLimit(SI)
	JHI  refill
commit:
	// X2: the pull. The stream disturbed; the state pushed on the requests, their count one more.
	MOVQ R12, X2
	MOVQ const_hkScratch0(SI), AX
	SFIELDS(AX, BX, R10)
	SDATA(56, CX)
	SFIELD(R10, CX, AX)
	MOVL (const_hkCtxSlots+8)(SI)(AX*1), AX
	SFIELDS(AX, BX, R12)
	SDATA(72, CX)
	SFIELD(R12, CX, AX)
	MOVL (const_hkCtxSlots+8)(SI)(AX*1), AX
	SFIELDS(AX, BX, R10)
	SDATA(24, CX)
	SFIELD(R10, CX, AX)
	CVTTSD2SQ (const_hkCtxSlots+8)(SI)(AX*1), R8
	SDATA(136, CX)
	ORQ  CX, R8
	CVTSQ2SD R8, X0
	MOVSD X0, (const_hkCtxSlots+8)(SI)(AX*1)
	MOVQ const_hkScratch2(SI), AX
	MOVL const_hkElemLength(SI)(AX*1), CX
	MOVQ CX, R8
	SHLQ $4, R8
	ADDQ AX, R8
	MOVQ $const_hkKindObject, const_hkElemSlots(SI)(R8*1)
	MOVQ const_hkScratch0(SI), R10
	MOVQ R10, (const_hkElemSlots+8)(SI)(R8*1)
	INCL CX
	MOVL CX, const_hkElemLength(SI)(AX*1)
	SDATA(216, CX)
	SFIELD(R12, CX, AX)
	MOVSD (const_hkCtxSlots+8)(SI)(AX*1), X0
	MOVQ $0x3FF0000000000000, R8
	MOVQ R8, X1
	ADDSD X1, X0
	MOVSD X0, (const_hkCtxSlots+8)(SI)(AX*1)
	// The controller's flags: pull again, pulling, or as they were; R10 its fields.
	MOVQ X2, R12
	TESTQ R12, R12
	JEQ  answer
	SDATA(280, CX)
	CMPQ R12, $1
	JEQ  flags
	SDATA(264, CX)
flags:
	ORQ  CX, R13
	MOVQ const_hkScratch1(SI), AX
	SFIELDS(AX, BX, R10)
	SDATA(24, CX)
	SFIELD(R10, CX, AX)
	CVTSQ2SD R13, X0
	MOVSD X0, (const_hkCtxSlots+8)(SI)(AX*1)
	CMPQ R12, $1
	JEQ  answer
	// The transform: R10 its fields, X2 its backpressure-change slot; the old promise fulfilled.
	SDATA(328, CX)
	SFIELD(R10, CX, AX)
	MOVL (const_hkCtxSlots+8)(SI)(AX*1), AX
	SFIELDS(AX, BX, R10)
	SDATA(344, CX)
	SFIELD(R10, CX, R12)
	MOVQ R12, X2
	CMPQ const_hkCtxSlots(SI)(R12*1), $const_hkKindObject
	JNE  alloc
	MOVL (const_hkCtxSlots+8)(SI)(R12*1), AX
	MOVL const_hkObjInt(SI)(AX*1), CX
	SSETTLE(CX, odone, olink, ojoined)
alloc:
	// AX: the new promise's object, CX its cell, R8 the reaction, bumped from the buffer.
	MOVQ const_hkHeapNext(SI), AX
	LEAQ const_hkExoObjTotal(AX), CX
	LEAQ const_hkPromTotal(CX), R8
	LEAQ const_hkReactTotal(R8), R12
	MOVQ R12, const_hkHeapNext(SI)
	MOVQ $const_hkExoObjHeader, R12
	MOVQ R12, (SI)(AX*1)
	MOVQ $0, 8(SI)(AX*1)
	MOVQ $0, 16(SI)(AX*1)
	MOVQ $0, 24(SI)(AX*1)
	MOVQ $0, const_hkEntriesStart(SI)(AX*1)
	MOVL const_hkPromiseProto(SI), R12
	MOVL R12, const_hkObjProto(SI)(AX*1)
	MOVL CX, const_hkObjInt(SI)(AX*1)
	// The cell: pending and handled, its list the reaction, its object AX.
	MOVQ $(const_hkPromHeader|const_hkPromHandled), R12
	MOVQ R12, (SI)(CX*1)
	MOVQ R8, R12
	SHLQ $32, R12
	MOVQ R12, 8(SI)(CX*1)
	MOVQ AX, R12
	SHLQ $32, R12
	ORQ  R8, R12
	MOVQ R12, 16(SI)(CX*1)
	MOVQ $0, 24(SI)(CX*1)
	MOVQ $0, 32(SI)(CX*1)
	// The reaction: a ReactBoundOne of the controller on the cell, its handlers data[24] and data[25].
	MOVQ $const_hkReactHeader, R12
	MOVQ R12, (SI)(R8*1)
	MOVQ CX, R12
	SHLQ $32, R12
	ORQ  $const_hkReactBoundOne, R12
	MOVQ R12, 8(SI)(R8*1)
	MOVQ $0, 16(SI)(R8*1)
	MOVQ const_hkScratch1(SI), R12
	MOVQ R12, 24(SI)(R8*1)
	MOVOU (const_hkElemCellBase+384)(SI)(R9*1), X0
	MOVOU X0, const_hkReactFulfill(SI)(R8*1)
	MOVOU (const_hkElemCellBase+400)(SI)(R9*1), X0
	MOVOU X0, const_hkReactReject(SI)(R8*1)
	MOVOU const_hkContinuation(SI), X0
	MOVOU X0, const_hkReactCtx(SI)(R8*1)
	// The transform's backpressure-change promise the new one; its flags.
	MOVQ X2, R12
	MOVQ $const_hkKindObject, const_hkCtxSlots(SI)(R12*1)
	MOVQ AX, (const_hkCtxSlots+8)(SI)(R12*1)
	SDATA(24, CX)
	SFIELD(R10, CX, AX)
	CVTTSD2SQ (const_hkCtxSlots+8)(SI)(AX*1), R13
	SDATA(360, CX)
	NOTQ CX
	ANDQ CX, R13
	SDATA(376, CX)
	ORQ  CX, R13
	CVTSQ2SD R13, X0
	MOVSD X0, (const_hkCtxSlots+8)(SI)(AX*1)
answer:
	OUTSLOT(AX)
	MOVQ $const_hkKindUndef, (AX)
	MOVQ $0, 8(AX)
	JMP  R11
refill:
	REFILL(room)
handoff:
	HANDOFF

// handQueueJob: a callable job's enqueue (hand_arm64.s's handQueueJob).
TEXT ·handQueueJob(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R9
	SHRQ $32, R9
	CMPW R9, $1
	JNE  handoff
	CMPQ 32(DI)(R8*1), $const_hkKindFunction
	JNE  handoff
	// R13: the job queue's tail, young or remembered.
	MOVL const_hkJobTail(SI), R13
	TESTL R13, R13
	JEQ  alloc
	TESTB $const_hkOld, const_hkGCFlags(SI)(R13*1)
	JEQ  alloc
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(R13*1)
	JEQ  handoff
alloc:
	// AX: the reaction.
rebump:
	MOVQ const_hkHeapNext(SI), AX
	LEAQ const_hkReactTotal(AX), CX
	CMPQ CX, const_hkHeapLimit(SI)
	JHI  refill
	MOVQ CX, const_hkHeapNext(SI)
	MOVQ $const_hkReactHeader, CX
	MOVQ CX, (SI)(AX*1)
	MOVQ $const_hkReactCallback, 8(SI)(AX*1)
	MOVQ $0, 16(SI)(AX*1)
	MOVQ $0, 24(SI)(AX*1)
	MOVOU 32(DI)(R8*1), X0
	MOVOU X0, const_hkReactFulfill(SI)(AX*1)
	MOVQ $const_hkKindUndef, const_hkReactReject(SI)(AX*1)
	MOVQ $0, (const_hkReactReject+8)(SI)(AX*1)
	MOVOU const_hkContinuation(SI), X0
	MOVOU X0, const_hkReactCtx(SI)(AX*1)
	TESTL R13, R13
	JNE  link
	MOVL AX, const_hkJobHead(SI)
	JMP  tail
link:
	MOVL AX, const_hkReactNext(SI)(R13*1)
tail:
	MOVL AX, const_hkJobTail(SI)
	OUTSLOT(R9)
	MOVQ $const_hkKindUndef, (R9)
	MOVQ $0, 8(R9)
	JMP  R11
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handSinkClosed: a writable stream's steps when its sink's close fulfills (hand_arm64.s's
// handSinkClosed). HdrScratch0 keeps the close's promise cell, HdrScratch2 the writer's closed
// promise cell (0 for none) across the checks.
TEXT ·handSinkClosed(SB), NOSPLIT|NOFRAME, $0-0
	CMPL const_hkPromiseProto(SI), $0
	JEQ  handoff
	FASTDATA(R9, 8)
	MOVQ CX, R10
	SHRQ $32, R10
	ANDQ $0xFFFF, R10
	JEQ  handoff
	CMPQ 32(DI)(R8*1), $const_hkKindObject
	JNE  handoff
	// BX: the key, R8 the stream's fields.
	MOVL 40(DI)(R8*1), AX
	MOVL (const_hkElemCellBase+8)(SI)(R9*1), BX
	SFIELDS(AX, BX, R8)
	SDATA(24, CX)
	SFIELD(R8, CX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindObject
	JNE  handoff
	MOVL (const_hkCtxSlots+8)(SI)(AX*1), AX
	SPROMISE(AX, CX)
	MOVQ CX, const_hkScratch0(SI)
	// The stream writable; R13 the flags it is to have, closed.
	SDATA(40, CX)
	SFIELD(R8, CX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindNumber
	JNE  handoff
	CVTTSD2SQ (const_hkCtxSlots+8)(SI)(AX*1), R13
	SDATA(56, CX)
	MOVQ R13, AX
	ANDQ CX, AX
	NOTQ CX
	ANDQ CX, R13
	SDATA(72, CX)
	CMPQ AX, CX
	JNE  handoff
	SDATA(88, CX)
	ORQ  CX, R13
	MOVQ $0, const_hkScratch2(SI)
	SDATA(104, CX)
	SFIELD(R8, CX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindUndef
	JEQ  barrier
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindObject
	JNE  handoff
	MOVL (const_hkCtxSlots+8)(SI)(AX*1), AX
	SFIELDS(AX, BX, R10)
	SDATA(120, CX)
	SFIELD(R10, CX, AX)
	CMPQ const_hkCtxSlots(SI)(AX*1), $const_hkKindObject
	JNE  handoff
	MOVL (const_hkCtxSlots+8)(SI)(AX*1), AX
	SPROMISE(AX, CX)
	MOVQ CX, const_hkScratch2(SI)
barrier:
	// The promises (CX, BX) young or remembered, and the job queue's tail each one's reactions join
	// (the queue's, then the close's last reaction), R12.
	MOVQ const_hkScratch0(SI), CX
	SREMEMBERED(CX)
	MOVQ const_hkScratch2(SI), BX
	TESTL BX, BX
	JEQ  ctail
	SREMEMBERED(BX)
ctail:
	MOVL const_hkJobTail(SI), R12
	CMPL const_hkPromHead(SI)(CX*1), $0
	JEQ  wtail
	TESTL R12, R12
	JEQ  clast
	SREMEMBERED(R12)
clast:
	MOVL const_hkPromTail(SI)(CX*1), R12
wtail:
	TESTL BX, BX
	JEQ  commit
	CMPL const_hkPromHead(SI)(BX*1), $0
	JEQ  commit
	TESTL R12, R12
	JEQ  commit
	SREMEMBERED(R12)
commit:
	// The close no longer in flight, the stream closed.
	SDATA(24, AX)
	SFIELD(R8, AX, R12)
	MOVQ $const_hkKindUndef, const_hkCtxSlots(SI)(R12*1)
	MOVQ $0, (const_hkCtxSlots+8)(SI)(R12*1)
	SDATA(40, AX)
	SFIELD(R8, AX, R12)
	CVTSQ2SD R13, X0
	MOVSD X0, (const_hkCtxSlots+8)(SI)(R12*1)
	// The close's promise fulfilled, its reactions joining the job queue, then the closed promise's.
	SSETTLE(CX, cdone, clink, cjoined)
	TESTL BX, BX
	JEQ  answer
	SSETTLE(BX, wdone, wlink, wjoined)
answer:
	OUTSLOT(AX)
	MOVQ $const_hkKindUndef, (AX)
	MOVQ $0, 8(AX)
	JMP  R11
handoff:
	HANDOFF

// handIsInstance: hand_arm64.s's handIsInstance.
TEXT ·handIsInstance(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ CX, R9
	SHRQ $32, R9
	TESTW R9, R9
	JEQ  handoff
	FASTDATA(AX, 2)
	OUTSLOT(R10)
	LEAQ 32(DI)(R8*1), R8
	LEAQ (const_hkElemSlots+16)(SI)(AX*1), R9
	JMP  ·handInstanceofCore(SB)
handoff:
	HANDOFF

// handMapSize: get Map.prototype.size of a Map (HandMapSize): its table's live count. Anything else
// hands off.
TEXT ·handMapSize(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $const_hkTagMapTable, R12
	JMP  ·handCollSize(SB)

// handSetSize: get Set.prototype.size of a Set (HandSetSize), as handMapSize.
TEXT ·handSetSize(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $const_hkTagSetTable, R12
	JMP  ·handCollSize(SB)

// handCollSize: the live count of the receiver's table cell, whose tag must be R12.
TEXT ·handCollSize(SB), NOSPLIT|NOFRAME, $0-0
	CMPQ (DI)(R8*1), $const_hkKindObject
	JNE  handoff
	MOVL 8(DI)(R8*1), R9
	MOVL const_hkObjInt(SI)(R9*1), R9
	TESTL R9, R9
	JEQ  handoff
	MOVBLZX (SI)(R9*1), R10
	CMPL R10, R12
	JNE  handoff
	MOVL const_hkHTSize(SI)(R9*1), R9
	CVTSQ2SD R9, X0
	OUTSLOT(AX)
	MOVQ $const_hkKindNumber, (AX)
	MOVSD X0, 8(AX)
	JMP  R11
handoff:
	HANDOFF

// handPyNewInstance: an instance of a Python class made from its construct plan (mem.PyCtor*), whose
// body R10 is, for the call template that calls its __init__ (py/runtime noteCtorPlan): a block of the
// plan's bytes off its free list or out of the allocation buffer, as the templates' allocations take
// one, its prefix word holding two references (the call's slot b and __init__'s self), the plan's
// mold copied into it, its class counted once more (the instance holds two references to it, slot b's
// passing to it), and its birth logged, and, when the plan names slot values, their tuple, the block's
// rest, named by the instance and its birth logged. R10 is then the instance. A full births log,
// allocation off and a full buffer hand off. It uses AX, CX, R9, R12, R13 and X0.
TEXT ·handPyNewInstance(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ const_hkBirthLog(SI), AX
	MOVQ AX, CX
	SHRQ $32, CX
	INCL CX
	MOVL AX, R9
	CMPL CX, const_hkBirthLogRoom(SI)(R9*1)
	JAE  handoff
	MOVQ const_hkPrefixLimit(SI), R9
	TESTQ R9, R9
	JEQ  handoff
	MOVL const_hkCtorFree(SI)(R10*1), R13
	TESTL R13, R13
	JEQ  buffer
	MOVL AX, R12
	ADDQ R12, R13
	MOVL (SI)(R13*1), R12
	TESTL R12, R12
	JEQ  buffer
	MOVL const_hkFreeLink(SI)(R12*1), R9
	MOVL R9, (SI)(R13*1)
	MOVL AX, R13
	MOVL const_hkCtorTotal(SI)(R10*1), R9
	ADDQ R9, const_hkFreePopped(SI)(R13*1)
	JMP  got
buffer:
	MOVQ const_hkHeapNext(SI), R12
	MOVL const_hkCtorTotal(SI)(R10*1), R13
	ADDQ R12, R13
	CMPQ R13, const_hkPrefixLimit(SI)
	JHI  refill
	MOVQ R13, const_hkHeapNext(SI)
got:
	MOVQ $const_hkPyPrefixTwo, R9
	MOVQ R9, (SI)(R12*1)
	ADDQ $const_hkCellPrefix, R12
	MOVL const_hkCtorTotal(SI)(R10*1), CX
	SUBL $const_hkCellPrefix, CX
	LEAQ const_hkCtorMold(SI)(R10*1), R13
	LEAQ (SI)(R12*1), R9
copy:
	CMPL CX, $16
	JB   tail
	MOVOU (R13), X0
	MOVOU X0, (R9)
	ADDQ $16, R13
	ADDQ $16, R9
	SUBL $16, CX
	JMP  copy
tail:
	TESTL CX, CX
	JEQ  copied
	MOVQ (R13), CX
	MOVQ CX, (R9)
copied:
	MOVL const_hkCtorClass(SI)(R10*1), CX
	MOVQ -const_hkCellPrefix(SI)(CX*1), R9
	TESTQ $const_hkPyRCImmortal, R9
	JNE  classed
	ADDQ $const_hkPyRCOne, R9
	MOVQ R9, -const_hkCellPrefix(SI)(CX*1)
classed:
	MOVQ AX, CX
	SHRQ $32, CX
	MOVL AX, R9
	LEAQ (R9)(CX*4), R13
	MOVL R12, (SI)(R13*1)
	MOVQ $0x100000000, R9
	ADDQ R9, AX
	MOVL const_hkCtorSlots(SI)(R10*1), CX
	TESTL CX, CX
	JEQ  logged
	MOVL CX, R9
	SHRL $16, R9
	ADDL R12, R9
	ANDL $0xFFFF, CX
	ADDL R12, CX
	MOVL R9, (SI)(CX*1)
	MOVL R9, 4(SI)(R13*1)
	MOVQ $0x100000000, R9
	ADDQ R9, AX
logged:
	MOVQ AX, const_hkBirthLog(SI)
	MOVQ R12, R10
	JMP  R11
refill:
	REFILL(buffer)
handoff:
	HANDOFF

// handPyPackArgs: the *args tuple of a Python call (FnTabFlagPyVarArgs), R9 the callee's entry, R10
// the window offset of the call's first argument and R12 the argument count n. More arguments than
// the entry's P parameters make a tuple of the n-P past them, born as a call template's tuple is
// (pyElemsBirth: one reference, its birth logged) off its class's free list or out of the allocation
// buffer, each argument's reference moved into it and its slot emptied; the tuple takes the first
// one's slot. n <= P, a full births log, allocation off and a full buffer hand off before any write.
// It uses AX, CX, R9, R10, R12, R13, X0 and X1.
TEXT ·handPyPackArgs(SB), NOSPLIT|NOFRAME, $0-0
	MOVL const_hkFnTabParams(SI)(R9*1), R13
	SUBL R13, R12
	JLS  handoff
	SHLL $4, R13
	ADDL R13, R10
	MOVQ const_hkBirthLog(SI), AX
	MOVQ AX, CX
	SHRQ $32, CX
	MOVL AX, R9
	CMPL CX, const_hkBirthLogRoom(SI)(R9*1)
	JAE  handoff
	CMPQ const_hkPrefixLimit(SI), $0
	JEQ  handoff
	// R9: the block's bytes, the class of its free list in CX.
	MOVL R12, R9
	SHLL $4, R9
	ADDL $const_hkPyElemsBase, R9
	MOVL R9, CX
	SHRL $3, CX
	CMPL CX, $const_hkFreeArenaMax
	JHI  buffer
	MOVL AX, R13
	LEAQ const_hkFreeHeadsBase(R13)(CX*4), R13
	MOVL (SI)(R13*1), CX
	TESTL CX, CX
	JEQ  buffer
	MOVL const_hkFreeLink(SI)(CX*1), R12
	MOVL R12, (SI)(R13*1)
	MOVL AX, R13
	ADDQ R9, const_hkFreePopped(SI)(R13*1)
	MOVL CX, R12
	JMP  got
buffer:
	MOVQ const_hkHeapNext(SI), R12
	LEAQ (R12)(R9*1), R13
	CMPQ R13, const_hkPrefixLimit(SI)
	JHI  refill
	MOVQ R13, const_hkHeapNext(SI)
got:
	// R12: the block, then its cell; R9 the count of items.
	MOVQ $const_hkPyPrefixOne, R13
	MOVQ R13, (SI)(R12*1)
	ADDQ $const_hkCellPrefix, R12
	LEAQ -const_hkCellPrefix(R9), R13
	SHLQ $32, R13
	MOVQ $const_hkPyElemsHeader, CX
	ORQ  CX, R13
	MOVQ R13, (SI)(R12*1)
	SUBL $const_hkPyElemsBase, R9
	SHRL $4, R9
	MOVQ R9, R13
	SHLQ $32, R13
	ORQ  R9, R13
	MOVQ R13, const_hkElemLength(SI)(R12*1)
	MOVQ $0, const_hkElemFlags(SI)(R12*1)
	MOVQ AX, CX
	SHRQ $32, CX
	MOVL AX, R13
	LEAQ (R13)(CX*4), R13
	MOVL R12, (SI)(R13*1)
	MOVQ $0x100000000, R13
	ADDQ R13, AX
	MOVQ AX, const_hkBirthLog(SI)
	LEAQ const_hkElemSlots(SI)(R12*1), R13
	LEAQ (DI)(R10*1), CX
	PXOR X1, X1
move:
	MOVOU (CX), X0
	MOVOU X0, (R13)
	MOVOU X1, (CX)
	ADDQ $16, CX
	ADDQ $16, R13
	DECL R9
	JNE  move
	MOVQ $const_hkPyKTuple, (DI)(R10*1)
	MOVQ R12, 8(DI)(R10*1)
	JMP  R11
refill:
	REFILL(buffer)
handoff:
	HANDOFF

// handPyStrLower and handPyStrUpper: str.lower() and str.upper() (handPyStrCase), R9 the first
// letter the case mapping changes.
TEXT ·handPyStrLower(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $65, R9
	JMP  ·handPyStrCase(SB)

TEXT ·handPyStrUpper(SB), NOSPLIT|NOFRAME, $0-0
	MOVL $97, R9
	JMP  ·handPyStrCase(SB)

// handPyStrCase: the case mapping of a Python str of ASCII bytes, whose letters from R9 on flip: the
// str itself when none does, else a new str, a StringSlot cell of count zero (the template's count
// is its one) off its class's free list or out of the paced allocation buffer, as handPyNewInstance
// takes a block. A str of a non-ASCII byte (classified once), any other operand, allocation off and
// a full buffer hand off.
TEXT ·handPyStrCase(SB), NOSPLIT|NOFRAME, $0-0
	CMPQ (DI)(R8*1), $const_hkKindString
	JNE  handoff
	MOVL 8(DI)(R8*1), AX
	CMPB (SI)(AX*1), $const_hkTagString
	JNE  handoff
	MOVWLZX const_hkStrAux(SI)(AX*1), BX
	MOVL BX, R10
	ANDL $const_hkAsciiMask, R10
	CMPL R10, $const_hkAsciiNo
	JEQ  handoff
	MOVL const_hkBody(SI)(AX*1), R10
	LEAQ const_hkStrBytes(SI)(AX*1), R12
	XORL R13, R13
scan:
	TESTQ R10, R10
	JEQ  scanned
	MOVBLZX (R12), CX
	TESTL $0x80, CX
	JNE  nonascii
	SUBL R9, CX
	CMPL CX, $26
	ADCL $0, R13
	INCQ R12
	DECQ R10
	JMP  scan
nonascii:
	ORL  $const_hkAsciiNo, BX
	MOVW BX, const_hkStrAux(SI)(AX*1)
	JMP  handoff
scanned:
	ORL  $const_hkAsciiYes, BX
	MOVW BX, const_hkStrAux(SI)(AX*1)
	TESTL R13, R13
	JNE  alloc
	OUTSLOT(AX)
	MOVOU (DI)(R8*1), X0
	MOVOU X0, (AX)
	JMP  R11
alloc:
	// R10: the length, R12 the block's bytes, R13 the ceiling, CX the births log's body.
	MOVL const_hkBody(SI)(AX*1), R10
	LEAQ (const_hkPyStrFixed+7)(R10), R12
	ANDQ $~7, R12
	MOVQ const_hkPrefixLimit(SI), R13
	TESTQ R13, R13
	JEQ  handoff
	MOVQ const_hkBirthLog(SI), CX
	MOVL CX, CX
	TESTL CX, CX
	JEQ  handoff
	MOVQ R12, BX
	SHRQ $3, BX
	CMPQ BX, $const_hkFreeArenaMin
	JB   buffer
	CMPQ BX, $const_hkFreeArenaMax
	JA   buffer
	LEAQ const_hkFreeHeadsBase(CX)(BX*4), BX
	MOVL (SI)(BX*1), R8
	TESTL R8, R8
	JEQ  buffer
	MOVL const_hkFreeLink(SI)(R8*1), R13
	MOVL R13, (SI)(BX*1)
	ADDQ R12, const_hkFreePopped(SI)(CX*1)
	JMP  got
buffer:
	MOVQ const_hkHeapNext(SI), R8
	LEAQ (R8)(R12*1), BX
	CMPQ BX, const_hkPrefixLimit(SI)
	JHI  refill
	MOVQ BX, const_hkHeapNext(SI)
got:
	// R8: the block, then its cell.
	MOVQ $const_hkPyPrefixZero, BX
	MOVQ BX, (SI)(R8*1)
	ADDQ $const_hkCellPrefix, R8
	LEAQ -const_hkCellPrefix(R12), BX
	SHLQ $32, BX
	MOVQ $const_hkPyStrHeader, CX
	ORQ  CX, BX
	MOVQ BX, (SI)(R8*1)
	MOVQ R10, BX
	SHLQ $32, BX
	ORQ  R10, BX
	MOVQ BX, const_hkBody(SI)(R8*1)
	LEAQ (SI)(R8*1), BX
	MOVQ $0, -16(BX)(R12*1)
	LEAQ const_hkStrBytes(SI)(AX*1), AX
	LEAQ const_hkStrBytes(SI)(R8*1), R12
flip:
	TESTQ R10, R10
	JEQ  made
	MOVBLZX (AX), CX
	MOVL CX, BX
	SUBL R9, BX
	CMPL BX, $26
	JAE  keep
	XORL $0x20, CX
keep:
	MOVB CX, (R12)
	INCQ AX
	INCQ R12
	DECQ R10
	JMP  flip
made:
	OUTSLOT(AX)
	MOVQ $const_hkKindString, (AX)
	MOVQ R8, 8(AX)
	JMP  R11
refill:
	REFILL(buffer)
handoff:
	HANDOFF

// handGetterKernelRet is where a getter's kernel that handGetterCall runs returns, HandoffLen bytes
// in: its answer, in the out slot, to the read's landing (GetterLanding); its decline, at the start,
// made in place (handGoCall, the getter's operands in the scratch words). The decline's two
// instructions and the 2-byte nop are HandoffLen bytes.
TEXT ·handGetterKernelRet(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ const_hkScratch2(SI), R11
	JMP  ·handGoCall(SB)
	BYTE $0x66; BYTE $0x90
	MOVQ const_hkScratch2(SI), R11
	ADDQ $const_hkGetterLanding, R11
	JMP  R11

// handNativeLand is where a builtin kernel handCall runs returns, HandoffLen bytes in: its answer to
// the site's return (hkScratch2); its decline, at the start, made in place (handGoCall). The
// decline's two instructions and the 2-byte nop are HandoffLen bytes.
TEXT ·handNativeLand(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ const_hkScratch2(SI), R11
	JMP  ·handNativeDecline(SB)
	BYTE $0x66; BYTE $0x90
	MOVQ const_hkScratch2(SI), R11
	JMP  R11

// nativeLandKernel is handNativeLand's address.
TEXT ·nativeLandKernel(SB), NOSPLIT, $0-8
	MOVQ $·handNativeLand(SB), AX
	MOVQ AX, ret+0(FP)
	RET


// handNativeDecline is handNativeLand's decline: a builtin kernel's call of a JavaScript function
// (coreout.OutCallJS) machine code makes once the continuation's function is (handKernelCall); any
// other Go makes in place (handGoCall), the run made again there from its start.
TEXT ·handNativeDecline(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ const_hkCoreOut(SI), AX
	CMPL AX, $const_hkOutCallJS
	JNE  gocall
	MOVQ $0, const_hkCoreOut(SI)
	CMPL const_hkKernelCont(SI), $0
	JEQ  gocall
	JMP  ·handKernelCall(SB)
gocall:
	JMP  ·handGoCall(SB)

// handKernelLand is where a kernel handKernelResume runs again returns, HandoffLen bytes in: its
// answer, the run pending no more, to the call site's resume (hkScratch2); its decline, at the
// start (handKernelDecline). The decline's two instructions and the 2-byte nop are HandoffLen bytes.
TEXT ·handKernelLand(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ const_hkScratch2(SI), R11
	JMP  ·handKernelDecline(SB)
	BYTE $0x66; BYTE $0x90
	MOVL $0, const_hkCorePending(SI)
	MOVQ $0, const_hkCoreOut(SI)
	MOVQ const_hkScratch2(SI), R11
	JMP  R11

// handKernelDecline is handKernelLand's decline: a JavaScript call machine code makes
// (handKernelCall); anything else Go goes on with in place (handGoCall), running the kernel again
// with the run's header words (mem.HdrCorePending).
TEXT ·handKernelDecline(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ const_hkCoreOut(SI), AX
	MOVQ $0, const_hkCoreOut(SI)
	CMPL AX, $const_hkOutCallJS
	JEQ  call
	JMP  ·handGoCall(SB)
call:
	JMP  ·handKernelCall(SB)

// handKernelCall makes a builtin kernel's call of a JavaScript function laid out in the out slots
// (coreout.OutCallJS, AX the outcome word, the count in its high half), R11 the call site's resume:
// a frame of the continuation's function (mem.HdrKernelCont) over them, slot 0 the builtin's
// function cell, the pending run's word (mem.HdrCorePending, cleared while the callee runs) and the
// count, slot CallJSOps the builtin call's operands, its record the builtin's caller and the call
// site's resume with dst, this and the function the builtin call's, the rest of it zeroed; the
// callee entered from it (handCallJS), returning to handKernelResume. A callee but a JavaScript
// function's, another realm and a full stack leave the call to Go (handGoCall).
TEXT ·handKernelCall(SB), NOSPLIT|NOFRAME, $0-0
	SHRQ $32, AX
	MOVQ const_hkStackSP(SI), BX
	LEAQ const_hkFrameHeader(SI)(BX*1), R12
	CMPQ const_hkCJFn(R12), $const_hkKindFunction
	JNE  togo
	MOVL const_hkCJFn+8(R12), R10
	MOVL const_hkObjFlags(SI)(R10*1), R10
	SHRL $const_hkFuncIDShift, R10
	JEQ  togo
	MOVL const_hkKernelCont(SI), R9
	DECL R9
	SHLQ $const_hkFnTabShift, R9
	MOVL const_hkFnTab(SI), R10
	ADDQ R10, R9
	ADDQ SI, R9
	MOVBLZX const_hkFnTabFlags+1(R9), R10
	CMPB R10, const_hkRealm(SI)
	JNE  togo
	MOVL const_hkFnTabFrame(R9), R10
	ADDQ BX, R10
	CMPQ R10, const_hkStackLimit(SI)
	JHI  togo
	MOVQ R10, const_hkStackSP(SI)
	MOVL BX, (SI)(BX*1)
	MOVL const_hkFnTabFrame(R9), R13
	SUBL $const_hkFrameHeader, R13
	SHRL $4, R13
	MOVL R13, 4(SI)(BX*1)
	// The window past the arguments, to the frame's end, zeroed.
	ADDQ SI, R10
	MOVQ AX, R13
	SHLQ $4, R13
	LEAQ const_hkCJArgs(R12)(R13*1), R13
	PXOR X0, X0
zero:
	CMPQ R13, R10
	JCC  zeroed
	MOVOU X0, (R13)
	ADDQ $16, R13
	JMP  zero
zeroed:
	MOVL const_hkScratch0(SI), R10
	MOVL const_hkCorePending(SI), R13
	ANDL $0xFFFF, R13
	SHLQ $32, R13
	ORQ  R13, R10
	MOVQ AX, R13
	SHLQ $48, R13
	ORQ  R13, R10
	MOVQ $0, (R12)
	MOVQ R10, 8(R12)
	MOVL $0, const_hkCorePending(SI)
	MOVQ $0, const_hkCJOps(R12)
	MOVQ const_hkScratch1(SI), R10
	MOVQ R10, const_hkCJOps+8(R12)
	MOVL const_hkFnTabMeta(R9), R13
	ADDQ R12, R13
	MOVQ const_hkCurrent(SI), CX
	MOVQ CX, (R13)
	SHRQ $32, CX
	SHLQ $const_hkFnTabShift, CX
	MOVL const_hkFnTab(SI), R10
	ADDQ R10, CX
	MOVQ R11, R10
	SUBQ (SI)(CX*1), R10
	MOVQ const_hkScratch1(SI), CX
	ANDQ $0xFFFF, CX
	SHLQ $32, CX
	ORQ  CX, R10
	MOVQ R10, 8(R13)
	MOVOU (DI)(R8*1), X0
	MOVOU X0, 16(R13)
	MOVOU 16(DI)(R8*1), X0
	MOVOU X0, 32(R13)
	MOVL const_hkKernelCont(SI), CX
	DECL CX
	SHLQ $32, CX
	ORQ  BX, CX
	MOVQ CX, const_hkCurrent(SI)
	MOVQ R12, DI
	MOVL const_hkFnTabConsts(R9), DX
	ADDQ SI, DX
	MOVOU const_hkCJFn(DI), X3
	MOVOU const_hkCJThis(DI), X2
	MOVQ AX, CX
	SHLQ $32, CX
	MOVQ $const_hkCJThis, R8
	MOVQ (R9), R11
	ADDQ $const_hkHandoffLen, R11
	JMP  ·handCallJS(SB)
togo:
	JMP  ·handGoCall(SB)

// KCPOP pops the continuation frame whose window DI is: the builtin call's function cell, operands
// and the call site's resume to the scratch words (hkScratch0 to hkScratch2; the resume in R11 too),
// HdrCurrent, the window and the constant pool its caller's, CX the operands.
#define KCPOP \
	MOVL 8(DI), AX; \
	MOVQ AX, const_hkScratch0(SI); \
	MOVQ const_hkCJOps+8(DI), CX; \
	MOVQ CX, const_hkScratch1(SI); \
	MOVL const_hkKernelCont(SI), R9; \
	DECL R9; \
	SHLQ $const_hkFnTabShift, R9; \
	MOVL const_hkFnTab(SI), R10; \
	ADDQ R10, R9; \
	MOVL const_hkFnTabMeta(SI)(R9*1), R10; \
	ADDQ DI, R10; \
	LEAQ -const_hkFrameHeader(DI), R12; \
	SUBQ SI, R12; \
	MOVQ R12, const_hkStackSP(SI); \
	MOVQ (R10), AX; \
	MOVQ AX, const_hkCurrent(SI); \
	MOVQ 8(R10), BX; \
	MOVL AX, R12; \
	LEAQ const_hkFrameHeader(SI)(R12*1), DI; \
	SHRQ $32, AX; \
	SHLQ $const_hkFnTabShift, AX; \
	MOVL const_hkFnTab(SI), R12; \
	ADDQ R12, AX; \
	MOVL const_hkFnTabConsts(SI)(AX*1), DX; \
	ADDQ SI, DX; \
	MOVL BX, BX; \
	ADDQ (SI)(AX*1), BX; \
	MOVQ BX, const_hkScratch2(SI); \
	MOVQ BX, R11

// handKernelResume is where a continuation frame's call returns, its answer in the out slot past the
// frame: the kernel run again (coreout.InResume) with the frame's state, aux and first operand and
// the answer, the frame popped, the run pending (mem.HdrCorePending) until it ends at
// handKernelLand.
TEXT ·handKernelResume(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ const_hkStackSP(SI), AX
	MOVOU const_hkFrameHeader(SI)(AX*1), X0
	MOVOU X0, const_hkCoreCallX(SI)
	MOVQ const_hkCJState+8(DI), AX
	MOVQ AX, const_hkCoreResume(SI)
	MOVQ const_hkCJAux+8(DI), AX
	MOVQ AX, const_hkCoreResumeAux(SI)
	MOVOU const_hkCJFirst(DI), X0
	MOVOU X0, const_hkCoreCallY(SI)
	MOVL $const_hkInResume, AX
	MOVQ AX, const_hkCoreOut(SI)
	KCPOP
	MOVL const_hkScratch0(SI), AX
	MOVL const_hkFuncFlags(SI)(AX*1), R9
	SHRL $const_hkNativeShift, R9
	MOVL R9, const_hkCorePending(SI)
	MOVQ CX, R8
	SHRQ $16, R8
	ANDQ $0xFFFF, R8
	SHLQ $4, R8
	LEAQ ·handKernelLand+const_hkHandoffLen(SB), R11
	MOVQ const_hkJitCore(SI), R10
	MOVQ -8(R10)(R9*8), R10
	JMP  R10

// handKernelHandoff is where a continuation frame's call hands off: the frame popped, the pending
// run's word back, and the run Go's, in place (handGoCall).
TEXT ·handKernelHandoff(SB), NOSPLIT|NOFRAME, $0-0
	MOVL 12(DI), AX
	ANDL $0xFFFF, AX
	MOVL AX, const_hkCorePending(SI)
	KCPOP
	JMP  ·handGoCall(SB)

// kernelResumeKernel is handKernelResume's address.
TEXT ·kernelResumeKernel(SB), NOSPLIT, $0-8
	MOVQ $·handKernelResume(SB), AX
	MOVQ AX, ret+0(FP)
	RET

// kernelHandoffKernel is handKernelHandoff's address.
TEXT ·kernelHandoffKernel(SB), NOSPLIT, $0-8
	MOVQ $·handKernelHandoff(SB), AX
	MOVQ AX, ret+0(FP)
	RET

// kernelLandKernel is handKernelLand's address.
TEXT ·kernelLandKernel(SB), NOSPLIT, $0-8
	MOVQ $·handKernelLand(SB), AX
	MOVQ AX, ret+0(FP)
	RET
// getterKernelRetKernel is handGetterKernelRet's address.
TEXT ·getterKernelRetKernel(SB), NOSPLIT, $0-8
	MOVQ $·handGetterKernelRet(SB), AX
	MOVQ AX, ret+0(FP)
	RET

// handSiteMiss: the call-site entry (mem.FnTabSiteOff) of a function with none of its own, back to
// the call site's miss path, whose address its jump left in R11.
TEXT ·handSiteMiss(SB), NOSPLIT|NOFRAME, $0-0
	JMP  R11

// labRefill moves an interior allocation buffer that ran out on to the refill batch's next block
// (mem.HdrLabBatch), as Go's alloc does (mem.Memory.advanceLAB): what the buffer had left becomes a
// free block, its size noted in the block's entry for Go, and the ceiling the inline allocators read
// is the block's end. A bump that missed calls it and bumps again with ZF set; with ZF clear, no
// next block, or a ceiling below the buffer's end (a collection due), the bump's miss goes to Go. It
// keeps every register but the flags.
TEXT ·labRefill(SB), NOSPLIT|NOFRAME, $0-0
	PUSHQ AX
	PUSHQ BX
	PUSHQ R8
	PUSHQ R9
	PUSHQ R10
	// BX: the next entry; R9: the ceiling word; R8: the buffer's end.
	MOVL  const_hkLabBatch(SI), BX
	CMPL  BX, const_hkLabBatch+4(SI)
	JAE   none
	MOVWQZX const_hkLabFlags+2(SI), R9
	MOVQ  const_hkLabEnd(SI), R8
	CMPQ  R8, (SI)(R9*1)
	JNE   none
	// The remainder [AX, R8), if any, a free block of the buffer's flags.
	MOVQ  const_hkHeapNext(SI), AX
	SUBQ  AX, R8
	MOVL  R8, 8(SI)(BX*1)
	JEQ   move
	SHLQ  $32, R8
	MOVBQZX const_hkLabFlags(SI), R10
	SHLQ  $8, R10
	ORQ   R10, R8
	MOVQ  R8, (SI)(AX*1)
move:
	MOVL  (SI)(BX*1), AX
	MOVQ  AX, const_hkHeapNext(SI)
	MOVL  4(SI)(BX*1), R8
	ADDQ  AX, R8
	MOVQ  R8, (SI)(R9*1)
	MOVQ  R8, const_hkLabEnd(SI)
	MOVB  12(SI)(BX*1), R10
	MOVB  R10, const_hkLabFlags(SI)
	ADDL  $const_hkLabEntrySize, BX
	MOVL  BX, const_hkLabBatch(SI)
	XORL  AX, AX
	JMP   out
none:
	TESTQ SI, SI
out:
	POPQ  R10
	POPQ  R9
	POPQ  R8
	POPQ  BX
	POPQ  AX
	RET

// goCallKernel is handGoCall's address (HdrGoCall).
TEXT ·goCallKernel(SB), NOSPLIT, $0-8
	MOVQ $·handGoCall(SB), AX
	MOVQ AX, ret+0(FP)
	RET

// labRefillKernel is labRefill's address (HdrLabCall).
TEXT ·labRefillKernel(SB), NOSPLIT, $0-8
	MOVQ $·labRefill(SB), AX
	MOVQ AX, ret+0(FP)
	RET

// handPyCountedSwap: HandPyCountedSwap, entered by CALL, returning by RET. The old value is BX, R8,
// the new one R12, R13. Uses R11.
TEXT ·handPyCountedSwap(SB), NOSPLIT|NOFRAME, $0-0
	TESTB $const_hkPyKindCounted, const_hkHdrPyCounted(SI)(BX*1)
	JEQ  incref
	TESTQ R8, R8
	JEQ  incref
	MOVQ -const_hkCellPrefix(SI)(R8*1), R11
	TESTQ $const_hkPyRCImmortal, R11
	JNE  incref
	CMPQ R11, $(2*const_hkPyRCOne)
	JCS  fail
incref:
	TESTB $const_hkPyKindCounted, const_hkHdrPyCounted(SI)(R12*1)
	JEQ  decref
	TESTQ R13, R13
	JEQ  decref
	MOVQ -const_hkCellPrefix(SI)(R13*1), R11
	TESTQ $const_hkPyRCImmortalDead, R11
	JNE  special
	ADDQ $const_hkPyRCOne, R11
	MOVQ R11, -const_hkCellPrefix(SI)(R13*1)
	JMP  decref
special:
	TESTQ $const_hkPyRCImmortal, R11
	JEQ  fail
decref:
	TESTB $const_hkPyKindCounted, const_hkHdrPyCounted(SI)(BX*1)
	JEQ  done
	TESTQ R8, R8
	JEQ  done
	MOVQ -const_hkCellPrefix(SI)(R8*1), R11
	TESTQ $const_hkPyRCImmortal, R11
	JNE  done
	SUBQ $const_hkPyRCOne, R11
	MOVQ R11, -const_hkCellPrefix(SI)(R8*1)
done:
	XORL R11, R11
	RET
fail:
	TESTQ SP, SP
	RET

// handPyIncRef: HandPyIncRef, entered by CALL, returning by RET. Uses no register.
TEXT ·handPyIncRef(SB), NOSPLIT|NOFRAME, $0-0
	TESTB $const_hkPyKindCounted, const_hkHdrPyCounted(SI)(R12*1)
	JEQ  done
	TESTQ R13, R13
	JEQ  done
	TESTQ $const_hkPyRCImmortalDead, -const_hkCellPrefix(SI)(R13*1)
	JNE  special
	ADDQ $const_hkPyRCOne, -const_hkCellPrefix(SI)(R13*1)
done:
	CMPQ R13, R13
	RET
special:
	TESTQ $const_hkPyRCImmortal, -const_hkCellPrefix(SI)(R13*1)
	JNE  done
	TESTQ SP, SP
	RET

// handPyAlloc: HandPyAlloc, entered by CALL, returning by RET.
TEXT ·handPyAlloc(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ const_hkBirthLog(SI), AX
	MOVQ AX, CX
	SHRQ $32, CX
	MOVL AX, R9
	CMPL CX, const_hkBirthLogRoom(SI)(R9*1)
	JAE  fail
	CMPQ const_hkPrefixLimit(SI), $0
	JEQ  fail
again:
	// R12: the bytes the buffer gives, for the blocks no free list has.
	XORL R12, R12
	MOVQ R10, R13
	SHRQ $3, R13
	CMPQ R13, $const_hkFreeArenaMin
	JB   bufA
	CMPQ R13, $const_hkFreeArenaMax
	JA   bufA
	LEAQ const_hkFreeHeadsBase(R9)(R13*4), R13
	CMPL (SI)(R13*1), $0
	JNE  needB
bufA:
	ADDQ R10, R12
needB:
	TESTQ R11, R11
	JEQ  room
	MOVQ R11, R13
	SHRQ $3, R13
	CMPQ R13, $const_hkFreeArenaMin
	JB   bufB
	CMPQ R13, $const_hkFreeArenaMax
	JA   bufB
	LEAQ const_hkFreeHeadsBase(R9)(R13*4), R13
	CMPL (SI)(R13*1), $0
	JNE  room
bufB:
	ADDQ R11, R12
room:
	ADDQ const_hkHeapNext(SI), R12
	CMPQ R12, const_hkPrefixLimit(SI)
	JHI  refill
	MOVQ R10, R13
	SHRQ $3, R13
	CMPQ R13, $const_hkFreeArenaMin
	JB   bumpA
	CMPQ R13, $const_hkFreeArenaMax
	JA   bumpA
	LEAQ const_hkFreeHeadsBase(R9)(R13*4), R13
	MOVL (SI)(R13*1), R12
	TESTL R12, R12
	JEQ  bumpA
	ADDQ R10, const_hkFreePopped(SI)(R9*1)
	MOVL const_hkFreeLink(SI)(R12*1), R10
	MOVL R10, (SI)(R13*1)
	MOVQ R12, R10
	JMP  takeB
bumpA:
	MOVQ const_hkHeapNext(SI), R12
	ADDQ R10, const_hkHeapNext(SI)
	MOVQ R12, R10
takeB:
	TESTQ R11, R11
	JEQ  done
	MOVQ R11, R13
	SHRQ $3, R13
	CMPQ R13, $const_hkFreeArenaMin
	JB   bumpB
	CMPQ R13, $const_hkFreeArenaMax
	JA   bumpB
	LEAQ const_hkFreeHeadsBase(R9)(R13*4), R13
	MOVL (SI)(R13*1), R12
	TESTL R12, R12
	JEQ  bumpB
	ADDQ R11, const_hkFreePopped(SI)(R9*1)
	MOVL const_hkFreeLink(SI)(R12*1), R11
	MOVL R11, (SI)(R13*1)
	MOVQ R12, R11
	JMP  done
bumpB:
	MOVQ const_hkHeapNext(SI), R12
	ADDQ R11, const_hkHeapNext(SI)
	MOVQ R12, R11
done:
	CMPQ AX, AX
	RET
refill:
	CALL ·labRefill(SB)
	JEQ  again
fail:
	TESTQ SP, SP
	RET

// handPyAliveRange: HandPyAliveRange, entered by CALL, returning by RET.
TEXT ·handPyAliveRange(SB), NOSPLIT|NOFRAME, $0-0
loop:
	MOVQ (DI)(R12*1), R9
	TESTB $const_hkPyKindCounted, const_hkHdrPyCounted(SI)(R9*1)
	JEQ  next
	MOVQ 8(DI)(R12*1), R9
	TESTQ R9, R9
	JEQ  next
	MOVQ -const_hkCellPrefix(SI)(R9*1), R9
	ANDQ $const_hkPyRCImmortalDead, R9
	CMPQ R9, $const_hkPyRCDead
	JEQ  dead
next:
	ADDQ $16, R12
	DECQ R13
	JNE  loop
	RET
dead:
	TESTQ SP, SP
	RET

// handPyFillElems: HandPyFillElems, entered by CALL, returning by RET.
TEXT ·handPyFillElems(SB), NOSPLIT|NOFRAME, $0-0
	LEAQ const_hkPyElemKind(SI)(R11*1), R11
loop:
	MOVQ (DI)(R12*1), AX
	MOVQ 8(DI)(R12*1), CX
	SHRQ $1, R9
	JCS  moved
	TESTB $const_hkPyKindCounted, const_hkHdrPyCounted(SI)(AX*1)
	JEQ  store
	TESTQ CX, CX
	JEQ  store
	MOVQ -const_hkCellPrefix(SI)(CX*1), R8
	TESTQ $const_hkPyRCImmortal, R8
	JNE  store
	ADDQ $const_hkPyRCOne, R8
	MOVQ R8, -const_hkCellPrefix(SI)(CX*1)
	JMP  store
moved:
	MOVQ $0, (DI)(R12*1)
	MOVQ $0, 8(DI)(R12*1)
store:
	MOVQ AX, (R11)
	MOVQ CX, 8(R11)
	ADDQ $16, R11
	ADDQ $16, R12
	DECQ R13
	JNE  loop
	RET

// handPyDeathAlive: HandPyDeathAlive, entered by CALL, returning by RET.
TEXT ·handPyDeathAlive(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ  (DI)(R12*1), R11
	TESTB $const_hkPyKindCounted, const_hkHdrPyCounted(SI)(R11*1)
	JEQ   alive
	MOVQ  8(DI)(R12*1), R11
	TESTQ R11, R11
	JEQ   alive
	MOVQ  -const_hkCellPrefix(SI)(R11*1), R11
	TESTQ $const_hkPyRCImmortal, R11
	JNE   alive
	CMPQ  R11, R13
	JCS   dying
alive:
	CMPQ AX, AX
	RET
dying:
	TESTQ SP, SP
	RET

// handPyDeathRelease: HandPyDeathRelease, entered by CALL, returning by RET.
TEXT ·handPyDeathRelease(SB), NOSPLIT|NOFRAME, $0-0
	MOVQ  (DI)(R12*1), R11
	TESTB $const_hkPyKindCounted, const_hkHdrPyCounted(SI)(R11*1)
	JEQ   unbind
	MOVQ  8(DI)(R12*1), R13
	TESTQ R13, R13
	JEQ   unbind
	MOVQ  -const_hkCellPrefix(SI)(R13*1), R11
	TESTQ $const_hkPyRCImmortal, R11
	JNE   unbind
	SUBQ  $const_hkPyRCOne, R11
	MOVQ  R11, -const_hkCellPrefix(SI)(R13*1)
unbind:
	MOVQ $0, (DI)(R12*1)
	MOVQ $0, 8(DI)(R12*1)
	RET

// handGetIC is a property read's inline cache past the template's way 0, for a shaped receiver
// (docs/96): R12 its ref, BX the key, R8 the site's entry, R11 where a miss returns. A hit leaves the
// value in X0 and returns ICReturn bytes past R11. A way past the receiver holds as handPropWalk's
// arms hold it; one whose holder is not a plain object with the entry in its direct block misses.
// It uses CX, R9, R10 and X0.
TEXT ·handGetIC(SB), NOSPLIT|NOFRAME, $0-0
	MOVL const_hkObjShape(SI)(R12*1), CX
	TESTL CX, CX
	JEQ  miss
	ICWAY(R8, CX, R9, R10, miss, gic1, gic2, gic3, gicway)
	CMPL R9, $const_hkICIndexM
	JHI  past
	ADDQ R12, R9
	MOVOU (SI)(R9*1), X0
	ADDQ $const_hkICReturn, R11
	JMP  R11
past:
	CMPL const_hkObjInt(SI)(R12*1), $0
	JNE  miss
	MOVL R9, CX
	SHRL $const_hkICKindS, CX
	ANDL $const_hkICIndexM, R9
	CMPL CX, $const_hkICProto
	JEQ  holder
	// A deep or an absent way holds while the chain epoch is its guard.
	MOVL const_hkSweepMirror(SI), R12
	MOVL const_hkChainEpoch(SI)(R12*1), R12
	CMPL const_hkICGuard(SI)(R8*1), R12
	JNE  miss
	CMPL CX, $const_hkICAbsent
	JEQ  absent
	CMPL CX, $const_hkICDeep
	JNE  miss
	TESTL R10, R10
	JEQ  miss
holder:
	// R10: the holder, R9 the entry's index in it, checked by name and flags.
	TESTL $const_hkObjNamespace, const_hkObjFlags(SI)(R10*1)
	JNE  miss
	CMPL const_hkObjInt(SI)(R10*1), $0
	JNE  miss
	IMUL3Q $const_hkPropEntry, R9, R9
	MOVL const_hkCellSize(SI)(R10*1), CX
	SUBQ $const_hkEntriesStart, CX
	CMPQ R9, CX
	JCC  miss
	ADDQ R10, R9
	CMPL const_hkEntName(SI)(R9*1), BX
	JNE  miss
	TESTL $(const_hkPropAccessor|const_hkPropHidden), const_hkEntFlags(SI)(R9*1)
	JNE  miss
	// A box or the hole is the kernel's.
	MOVQ const_hkEntValue(SI)(R9*1), CX
	CMPQ CX, $const_hkKindBox
	JEQ  miss
	CMPQ CX, $const_hkKindMissing
	JEQ  miss
	MOVOU const_hkEntValue(SI)(R9*1), X0
	ADDQ $const_hkICReturn, R11
	JMP  R11
absent:
	MOVQ $const_hkKindUndef, CX
	MOVQ CX, X0
	ADDQ $const_hkICReturn, R11
miss:
	JMP  R11

// handSetIC is a property write's field ways past the template's way 0 (docs/96): R12 the receiver's
// ref, BX the value's slot offset, R8 the site's entry, R11 where a miss returns. It stores into a
// writable entry that needs no barrier and returns ICReturn bytes past R11. It uses CX, R9, R10 and
// X0.
TEXT ·handSetIC(SB), NOSPLIT|NOFRAME, $0-0
	MOVL const_hkObjShape(SI)(R12*1), CX
	TESTL CX, CX
	JEQ  miss
	ICWAY(R8, CX, R9, R10, miss, sic1, sic2, sic3, sicway)
	CMPL R9, $const_hkICIndexM
	JHI  miss
	ADDQ R12, R9
	TESTB $const_hkPropWritable, (const_hkEntFlags-const_hkEntValue)(SI)(R9*1)
	JEQ  miss
	MOVQ (DI)(BX*1), CX
	CMPQ CX, $const_hkKindNull
	JHI  ref
	CMPQ CX, $const_hkKindString
	JNE  store
ref:
	TESTB $const_hkOld, const_hkGCFlags(SI)(R12*1)
	JEQ  store
	TESTB $const_hkRemembered, const_hkGCFlags(SI)(R12*1)
	JEQ  miss
store:
	MOVOU (DI)(BX*1), X0
	MOVOU X0, (SI)(R9*1)
	ADDQ $const_hkICReturn, R11
miss:
	JMP  R11
