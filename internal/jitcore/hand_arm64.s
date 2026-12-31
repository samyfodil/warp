#include "textflag.h"
#include "funcdata.h"
#include "go_asm.h"

// The hand-written kernels (hand.go). Entered by a template's BR with R0 the window, R1 the arena,
// R2 the constant pool, R9 the packed operands (jitcore.Ops) and R17 the return address; they return
// there, or to the site's handoff 4 bytes past it. They use R3-R15 and F0-F1 (template code keeps no
// value in a register across an instruction), and keep R28 (g), R30, R27 and the frame registers. A
// result is left in R9.

TEXT ·handEntries(SB), NOSPLIT, $0-8
	MOVD t+0(FP), R3
	MOVD $·handArith(SB), R4
	MOVD R4, 0(R3)
	MOVD $·handCompare(SB), R4
	MOVD R4, 8(R3)
	MOVD $·handTruthy(SB), R4
	MOVD R4, 16(R3)
	MOVD $·handStrictEq(SB), R4
	MOVD R4, 24(R3)
	MOVD $·handGetBox(SB), R4
	MOVD R4, 32(R3)
	MOVD $·handSetBox(SB), R4
	MOVD R4, 40(R3)
	MOVD $·handGetUpval(SB), R4
	MOVD R4, 48(R3)
	MOVD $·handSetUpval(SB), R4
	MOVD R4, 56(R3)
	MOVD $·handBoxLocal(SB), R4
	MOVD R4, 64(R3)
	MOVD $·handBitwise(SB), R4
	MOVD R4, 72(R3)
	MOVD $·handGetProp(SB), R4
	MOVD R4, 80(R3)
	MOVD $·handCall(SB), R4
	MOVD R4, 88(R3)
	MOVD $·handDefineProp(SB), R4
	MOVD R4, 96(R3)
	MOVD $·handGetGlobal(SB), R4
	MOVD R4, 104(R3)
	MOVD $·handNewObject(SB), R4
	MOVD R4, 112(R3)
	MOVD $·handGetIndex(SB), R4
	MOVD R4, 120(R3)
	MOVD $·handSetProp(SB), R4
	MOVD R4, 128(R3)
	MOVD $·handMakeFunc(SB), R4
	MOVD R4, 136(R3)
	MOVD $·handSetIndex(SB), R4
	MOVD R4, 144(R3)
	MOVD $·handSetGlobal(SB), R4
	MOVD R4, 152(R3)
	MOVD $·handStrCharCodeAt(SB), R4
	MOVD R4, 160(R3)
	MOVD $·handPushHandler(SB), R4
	MOVD R4, 168(R3)
	MOVD $·handPopHandler(SB), R4
	MOVD R4, 176(R3)
	MOVD $·handInstanceof(SB), R4
	MOVD R4, 184(R3)
	MOVD $·handMapGet(SB), R4
	MOVD R4, 192(R3)
	MOVD $·handMapHas(SB), R4
	MOVD R4, 200(R3)
	MOVD $·handMapSet(SB), R4
	MOVD R4, 208(R3)
	MOVD $·handSetHas(SB), R4
	MOVD R4, 216(R3)
	MOVD $·handWeakMapGet(SB), R4
	MOVD R4, 224(R3)
	MOVD $·handWeakMapHas(SB), R4
	MOVD R4, 232(R3)
	MOVD $·handWeakMapSet(SB), R4
	MOVD R4, 240(R3)
	MOVD $·handMapDelete(SB), R4
	MOVD R4, 248(R3)
	MOVD $·handSetAdd(SB), R4
	MOVD R4, 256(R3)
	MOVD $·handContGet(SB), R4
	MOVD R4, 264(R3)
	MOVD $·handContSet(SB), R4
	MOVD R4, 272(R3)
	MOVD $·handIsArray(SB), R4
	MOVD R4, 280(R3)
	MOVD $·handClz32(SB), R4
	MOVD R4, 288(R3)
	MOVD $·handToLowerCase(SB), R4
	MOVD R4, 296(R3)
	MOVD $·handStartsWith(SB), R4
	MOVD R4, 304(R3)
	MOVD $·handEndsWith(SB), R4
	MOVD R4, 312(R3)
	MOVD $·handIncludes(SB), R4
	MOVD R4, 320(R3)
	MOVD $·handNewArray(SB), R4
	MOVD R4, 328(R3)
	MOVD $·handConstruct(SB), R4
	MOVD R4, 336(R3)
	MOVD $·handMapNew(SB), R4
	MOVD R4, 344(R3)
	MOVD $·handSetNew(SB), R4
	MOVD R4, 352(R3)
	MOVD $·handFuncIs(SB), R4
	MOVD R4, 360(R3)
	MOVD $·handArrayPlainLen(SB), R4
	MOVD R4, 368(R3)
	MOVD $·handForOfGuard(SB), R4
	MOVD R4, 376(R3)
	MOVD $·handArrayMethodGuard(SB), R4
	MOVD R4, 384(R3)
	MOVD $·handPromiseThen(SB), R4
	MOVD R4, 392(R3)
	MOVD $·handFuncCall(SB), R4
	MOVD R4, 400(R3)
	MOVD $·handFuncApply(SB), R4
	MOVD R4, 408(R3)
	MOVD $·handReflectApply(SB), R4
	MOVD R4, 416(R3)
	MOVD $·handArrayPush(SB), R4
	MOVD R4, 424(R3)
	MOVD $·handSetCtx(SB), R4
	MOVD R4, 432(R3)
	MOVD $·handNewCtx(SB), R4
	MOVD R4, 440(R3)
	MOVD $·handCopyCtx(SB), R4
	MOVD R4, 448(R3)
	MOVD $·handBoolean(SB), R4
	MOVD R4, 456(R3)
	MOVD $·handGetPrototypeOf(SB), R4
	MOVD R4, 464(R3)
	MOVD $·handObjectCall(SB), R4
	MOVD R4, 472(R3)
	MOVD $·handIn(SB), R4
	MOVD R4, 480(R3)
	MOVD $·handIndexOf(SB), R4
	MOVD R4, 488(R3)
	MOVD $·handSetClear(SB), R4
	MOVD R4, 496(R3)
	MOVD $·handMapClear(SB), R4
	MOVD R4, 504(R3)
	MOVD $·handSetDelete(SB), R4
	MOVD R4, 512(R3)
	MOVD $·handHasOwnProperty(SB), R4
	MOVD R4, 520(R3)
	MOVD $·handObjectHasOwn(SB), R4
	MOVD R4, 528(R3)
	MOVD $·handWeakMapNew(SB), R4
	MOVD R4, 536(R3)
	MOVD $·handWeakSetNew(SB), R4
	MOVD R4, 544(R3)
	MOVD $·handForOfClose(SB), R4
	MOVD R4, 552(R3)
	MOVD $·handSetHome(SB), R4
	MOVD R4, 560(R3)
	MOVD $·handAppendElem(SB), R4
	MOVD R4, 568(R3)
	MOVD $·handObjSpread(SB), R4
	MOVD R4, 576(R3)
	MOVD $·handConcatTemplate(SB), R4
	MOVD R4, 584(R3)
	MOVD $·handTASet(SB), R4
	MOVD R4, 592(R3)
	MOVD $·handEncodeInto(SB), R4
	MOVD R4, 600(R3)
	MOVD $·handValidateFunction(SB), R4
	MOVD R4, 608(R3)
	MOVD $·handIterNext(SB), R4
	MOVD R4, 616(R3)
	MOVD $·handEncode(SB), R4
	MOVD R4, 624(R3)
	MOVD $·handU8New(SB), R4
	MOVD R4, 632(R3)
	MOVD $·handArrayIncludes(SB), R4
	MOVD R4, 640(R3)
	MOVD $·handGetIter(SB), R4
	MOVD R4, 648(R3)
	MOVD $·handTraceSync(SB), R4
	MOVD R4, 656(R3)
	MOVD $·handContExchange(SB), R4
	MOVD R4, 664(R3)
	MOVD $·handRealmBack(SB), R4
	MOVD R4, 672(R3)
	MOVD $·handStringCall(SB), R4
	MOVD R4, 680(R3)
	MOVD $·handStrCall(SB), R4
	MOVD R4, 688(R3)
	MOVD $·handArrayCtor(SB), R4
	MOVD R4, 696(R3)
	MOVD $·handSuperCall(SB), R4
	MOVD R4, 704(R3)
	MOVD $·handAppendSpread(SB), R4
	MOVD R4, 712(R3)
	MOVD $·handIterStep(SB), R4
	MOVD R4, 720(R3)
	MOVD $·handIterClose(SB), R4
	MOVD R4, 728(R3)
	MOVD $·handMapFor(SB), R4
	MOVD R4, 736(R3)
	MOVD $·handIterToArray(SB), R4
	MOVD R4, 744(R3)
	MOVD $·handSetForEach(SB), R4
	MOVD R4, 752(R3)
	MOVD $·handMapForEach(SB), R4
	MOVD R4, 760(R3)
	MOVD $·handIsInteger(SB), R4
	MOVD R4, 768(R3)
	MOVD $·handStrValueOf(SB), R4
	MOVD R4, 776(R3)
	MOVD $·handStrSlice(SB), R4
	MOVD R4, 784(R3)
	MOVD $·handStrSubstring(SB), R4
	MOVD R4, 792(R3)
	MOVD $·handNumToString(SB), R4
	MOVD R4, 800(R3)
	MOVD $·handStrTrim(SB), R4
	MOVD R4, 808(R3)
	MOVD $·handStrTrimStart(SB), R4
	MOVD R4, 816(R3)
	MOVD $·handStrTrimEnd(SB), R4
	MOVD R4, 824(R3)
	MOVD $·handObjectKeys(SB), R4
	MOVD R4, 832(R3)
	MOVD $·handParseInt(SB), R4
	MOVD R4, 840(R3)
	MOVD $·handArrayJoin(SB), R4
	MOVD R4, 848(R3)
	MOVD $·handPromiseCatch(SB), R4
	MOVD R4, 856(R3)
	MOVD $·handPromiseResolve(SB), R4
	MOVD R4, 864(R3)
	MOVD $·handEncodeURIComponent(SB), R4
	MOVD R4, 872(R3)
	MOVD $·handLastIndexOf(SB), R4
	MOVD R4, 880(R3)
	MOVD $·handStrToUpper(SB), R4
	MOVD R4, 888(R3)
	MOVD $·handBoxLocals(SB), R4
	MOVD R4, 896(R3)
	MOVD $·handFieldBits(SB), R4
	MOVD R4, 904(R3)
	MOVD $·handStreamStarted(SB), R4
	MOVD R4, 912(R3)
	MOVD $·handWritableStarted(SB), R4
	MOVD R4, 920(R3)
	MOVD $·handSinkWrote(SB), R4
	MOVD R4, 928(R3)
	MOVD $·handPromiseCtor(SB), R4
	MOVD R4, 936(R3)
	MOVD $·handPromiseFinally(SB), R4
	MOVD R4, 944(R3)
	MOVD $·handSlotGet(SB), R4
	MOVD R4, 952(R3)
	MOVD $·handSlotSet(SB), R4
	MOVD R4, 960(R3)
	MOVD $·handQueueCallback(SB), R4
	MOVD R4, 968(R3)
	MOVD $·handPipeRead(SB), R4
	MOVD R4, 976(R3)
	MOVD $·handQueueJob(SB), R4
	MOVD R4, 984(R3)
	MOVD $·handSinkClosed(SB), R4
	MOVD R4, 992(R3)
	MOVD $·handIsInstance(SB), R4
	MOVD R4, 1000(R3)
	MOVD $·handGetLength(SB), R4
	MOVD R4, 1008(R3)
	MOVD $·handMapSize(SB), R4
	MOVD R4, 1016(R3)
	MOVD $·handSetSize(SB), R4
	MOVD R4, 1024(R3)
	MOVD $·handSetProtoObj(SB), R4
	MOVD R4, 1032(R3)
	MOVD $·handGetPrivate(SB), R4
	MOVD R4, 1040(R3)
	MOVD $·handSetPrivate(SB), R4
	MOVD R4, 1048(R3)
	MOVD $·handFieldGetter(SB), R4
	MOVD R4, 1056(R3)
	MOVD $·handFieldRead(SB), R4
	MOVD R4, 1064(R3)
	MOVD $·handClosureUpvalBox(SB), R4
	MOVD R4, 1072(R3)
	MOVD $·handListAppend(SB), R4
	MOVD R4, 1080(R3)
	MOVD $·handPyNewInstance(SB), R4
	MOVD R4, 1088(R3)
	MOVD $·handPyStrLower(SB), R4
	MOVD R4, 1096(R3)
	MOVD $·handPyStrUpper(SB), R4
	MOVD R4, 1104(R3)
	MOVD $·handSiteMiss(SB), R4
	MOVD R4, 1112(R3)
	MOVD $·handAddPrivate(SB), R4
	MOVD R4, 1120(R3)
	MOVD $·handHasPrivate(SB), R4
	MOVD R4, 1128(R3)
	MOVD $·handGetPrivateMethod(SB), R4
	MOVD R4, 1136(R3)
	MOVD $·handNewRegExp(SB), R4
	MOVD R4, 1144(R3)
	MOVD $·handDeleteIndex(SB), R4
	MOVD R4, 1152(R3)
	MOVD $·handToString(SB), R4
	MOVD R4, 1160(R3)
	MOVD $·handAsyncEnd(SB), R4
	MOVD R4, 1168(R3)
	MOVD $·handCallSpread(SB), R4
	MOVD R4, 1176(R3)
	MOVD $·handSuperCallSpread(SB), R4
	MOVD R4, 1184(R3)
	MOVD $·handPow(SB), R4
	MOVD R4, 1192(R3)
	MOVD $·handGenEnd(SB), R4
	MOVD R4, 1200(R3)
	MOVD $·handGenNext(SB), R4
	MOVD R4, 1208(R3)
	MOVD $·handYieldStarResume(SB), R4
	MOVD R4, 1216(R3)
	MOVD $·handPyGenResume(SB), R4
	MOVD R4, 1224(R3)
	MOVD $·handPyPackArgs(SB), R4
	MOVD R4, 1232(R3)
	MOVD $·handPyCountedSwap(SB), R4
	MOVD R4, 1240(R3)
	MOVD $·handPyIncRef(SB), R4
	MOVD R4, 1248(R3)
	MOVD $·handPyAlloc(SB), R4
	MOVD R4, 1256(R3)
	MOVD $·handPyAliveRange(SB), R4
	MOVD R4, 1264(R3)
	MOVD $·handPyFillElems(SB), R4
	MOVD R4, 1272(R3)
	MOVD $·handPyDeathAlive(SB), R4
	MOVD R4, 1280(R3)
	MOVD $·handPyDeathRelease(SB), R4
	MOVD R4, 1288(R3)
	MOVD $·handGetIC(SB), R4
	MOVD R4, 1296(R3)
	MOVD $·handSetIC(SB), R4
	MOVD R4, 1304(R3)
	RET

// SLOTS leaves slot a's address in R10, b's in R11 and c's in R12.
#define SLOTS \
	AND $0xFFFF, R9, R10; \
	ADD R10<<4, R0, R10; \
	LSR $16, R9, R11; \
	AND $0xFFFF, R11, R11; \
	ADD R11<<4, R0, R11; \
	LSR $32, R9, R12; \
	AND $0xFFFF, R12, R12; \
	ADD R12<<4, R0, R12

// SLOTA leaves slot a's address in R10.
#define SLOTA \
	AND $0xFFFF, R9, R10; \
	ADD R10<<4, R0, R10

#define HANDOFF \
	ADD  $4, R17, R17; \
	JMP  (R17)

// REFILL: hand_amd64.s's.
#define REFILL(again) \
	MOVD R30, const_hkLabSave(R1); \
	CALL ·labRefill(SB); \
	MOVD const_hkLabSave(R1), R30; \
	BEQ  again

// REMEMBER and REMPUSH: hand_amd64.s's, with t and u scratch.
#define REMEMBER(ref, t, u, full) \
	ADD  ref, R1, u; \
	MOVBU const_hkGCFlags(u), t; \
	TBZ  $const_hkOldBit, t, 13(PC); \
	TBNZ $const_hkRememberedBit, t, 12(PC); \
	REMPUSH(ref, t, u, full)

#define REMPUSH(ref, t, u, full) \
	MOVWU const_hkRemSet(R1), t; \
	MOVWU const_hkRemSet+4(R1), u; \
	CMP  u, t; \
	BHS  full; \
	MOVW ref, (R1)(t); \
	ADD  $4, t, t; \
	MOVW t, const_hkRemSet(R1); \
	ADD  ref, R1, u; \
	MOVBU const_hkGCFlags(u), t; \
	ORR  $const_hkRemembered, t, t; \
	MOVB t, const_hkGCFlags(u)

// PRIMSTR leaves in R3 the interned string the realm holds for the undefined, null or Boolean at
// slot's address, and hands off for any other kind or while the block is unpublished. It uses R4 and
// the label pstr.
#define PRIMSTR(slot) \
	MOVD (slot), R3; \
	MOVD ZR, R4; \
	CMP  $const_hkKindUndef, R3; \
	BEQ  pstr; \
	MOVD $1, R4; \
	CMP  $const_hkKindNull, R3; \
	BEQ  pstr; \
	CMP  $const_hkKindBool, R3; \
	BNE  handoff; \
	MOVD 8(slot), R3; \
	MOVD $const_hkPrimFalse, R4; \
	CBZ  R3, pstr; \
	ADD  $1, R4, R4; \
pstr: \
	MOVWU const_hkRealmProtos(R1), R3; \
	CBZW R3, handoff; \
	ADD  R3, R1, R3; \
	ADD  R4<<2, R3, R3; \
	MOVWU const_hkPrimStr(R3), R3; \
	CBZW R3, handoff

// REALMSWAP stores the running realm's header words in its realm table entry from and loads the
// header words of entry to (hkRealmTab's order, HdrPromiseProto with the stored word), using R4 and R8.
#define REALMSWAP(from, to) \
	LDP  const_hkObjectProto(R1), (R4, R8); \
	STP  (R4, R8), (from); \
	LDP  const_hkFunctionProto(R1), (R4, R8); \
	STP  (R4, R8), 16(from); \
	MOVD const_hkLegacyArgsAcc(R1), R4; \
	MOVD const_hkGlobalVal(R1), R8; \
	STP  (R4, R8), 32(from); \
	MOVD const_hkRealmProtos(R1), R4; \
	MOVWU const_hkPromiseProto(R1), R8; \
	LSL  $32, R8, R8; \
	ORR  $1, R8, R8; \
	STP  (R4, R8), 48(from); \
	LDP  (to), (R4, R8); \
	STP  (R4, R8), const_hkObjectProto(R1); \
	LDP  16(to), (R4, R8); \
	STP  (R4, R8), const_hkFunctionProto(R1); \
	LDP  32(to), (R4, R8); \
	MOVD R4, const_hkLegacyArgsAcc(R1); \
	MOVD R8, const_hkGlobalVal(R1); \
	LDP  48(to), (R4, R8); \
	MOVD R4, const_hkRealmProtos(R1); \
	LSR  $32, R8, R8; \
	MOVW R8, const_hkPromiseProto(R1)

// SHROOT leaves in s the root of the plain capacity of the cell at obj from the sweep-gen mirror cell
// (value.MirrorPlainRootsOff), whose roots are the first realm's Object.prototype's: it goes to shnone
// for none, a root of another prototype than obj's, a capacity past PlainExactMax, or no cell yet. t
// and w are scratch.
#define SHROOT(obj, s, t, w) \
	MOVWU const_hkCellSize(obj), t; \
	SUB  $const_hkEntriesStart, t, t; \
	MOVD $0xAAAAAAAB, w; \
	MUL  w, t, t; \
	LSR  $36, t, t; \
	CMP  $const_hkPlainExactMax, t; \
	BHI  shnone; \
	MOVWU const_hkSweepMirror(R1), w; \
	CBZ  w, shnone; \
	ADD  w, R1, w; \
	ADD  t<<2, w, w; \
	MOVWU const_hkMirrorRoots(w), s; \
	CBZ  s, shnone; \
	ADD  s, R1, w; \
	MOVWU const_hkShapeProto(w), w; \
	MOVWU const_hkObjProto(obj), t; \
	CMP  w, t; \
	BNE  shnone

// SHAPESTEP is an append's shape step (docs/45), hand_amd64.s's, the transition it makes too
// (SHAPEMAKE). obj is the object's address, cnt its count; s, t, i, w and m are scratch.
#define SHAPESTEP(obj, key, cnt, s, t, i, w, m, attrs, attrsHi, edge, held) \
	MOVWU const_hkObjShape(obj), s; \
	CBNZ s, shstep; \
	CBNZ cnt, shnone; \
	MOVWU const_hkObjectRoot(R1), t; \
	CBZ  t, shnone; \
	MOVWU const_hkObjInt(obj), t; \
	CBNZ t, shnone; \
	MOVWU const_hkObjFlags(obj), t; \
	MOVD $const_hkUnshapedFlags, w; \
	TST  w, t; \
	BNE  shnone; \
	MOVWU const_hkObjProto(obj), t; \
	MOVWU const_hkObjectProto(R1), w; \
	CMP  w, t; \
	BNE  shnone; \
	SHROOT(obj, s, t, w); \
shstep: \
	ADD  s, R1, t; \
	MOVWU const_hkShapeTrans(t), t; \
	CBZ  t, shmiss; \
	ADD  t, R1, w; \
	MOVBU (w), i; \
	CMP  $const_hkTagShape, i; \
	BNE  shtable; \
	MOVWU const_hkShapeKey(w), i; \
	CMP  key, i; \
	BNE  shmiss; \
	MOVWU const_hkShapeAttrs(w), i; \
	CMP  $attrs, i; \
	BNE  shmiss; \
	B    shdone; \
shtable: \
	MOVWU const_hkSTCap(w), m; \
	SUB  $1, m, m; \
	EORW $attrsHi, key, i; \
	MOVW $0x9E3779B1, s; \
	MULW s, i, i; \
	LSRW $7, i, i; \
	AND  m, i, i; \
shprobe: \
	ADD  i<<4, w, s; \
	MOVWU const_hkSTEntries(s), t; \
	CBZ  t, shmiss; \
	CMP  key, t; \
	BNE  shnext; \
	MOVWU (const_hkSTEntries+4)(s), t; \
	CMP  $attrs, t; \
	BEQ  shhit; \
shnext: \
	ADD  $1, i, i; \
	AND  m, i, i; \
	B    shprobe; \
shmiss: \
	MOVWU const_hkObjShape(obj), s; \
	CBNZ s, shclosed; \
	SHROOT(obj, s, t, w); \
shclosed: \
	ADD  s, R1, t; \
	MOVWU const_hkShapeFlags(t), i; \
	TBNZ $const_hkShapeClosedBit, i, shnone; \
	MOVWU const_hkShapeNProps(t), i; \
	CMP  cnt, i; \
	BNE  handoff; \
	SHAPEMAKE(key, s, t, i, w, m, const_hkScratch2, attrs, attrsHi, edge, held, handoff, shdone); \
shhit: \
	MOVWU (const_hkSTEntries+8)(s), t; \
	B    shdone; \
shnone: \
	MOVD ZR, t; \
shdone: \
	MOVD t, const_hkScratch2(R1)

// SHAPEFIND: hand_amd64.s's, s a ref (kept), the child's ref left in t; i, w and m are scratch.
#define SHAPEFIND(key, s, t, i, w, m, attrs, attrsHi, miss, found) \
	ADD  s, R1, t; \
	MOVWU const_hkShapeTrans(t), t; \
	CBZ  t, miss; \
	ADD  t, R1, w; \
	MOVBU (w), i; \
	CMP  $const_hkTagShape, i; \
	BNE  sftable; \
	MOVWU const_hkShapeKey(w), i; \
	CMP  key, i; \
	BNE  miss; \
	MOVWU const_hkShapeAttrs(w), i; \
	CMP  $attrs, i; \
	BNE  miss; \
	B    found; \
sftable: \
	EORW $attrsHi, key, i; \
	MOVW $0x9E3779B1, m; \
	MULW m, i, i; \
	LSRW $7, i, i; \
sfprobe: \
	MOVWU const_hkSTCap(w), m; \
	SUB  $1, m, m; \
	AND  m, i, i; \
	ADD  i<<4, w, t; \
	MOVWU const_hkSTEntries(t), m; \
	CBZ  m, miss; \
	CMP  key, m; \
	BNE  sfnext; \
	MOVWU (const_hkSTEntries+4)(t), m; \
	CMP  $attrs, m; \
	BNE  sfnext; \
	MOVWU (const_hkSTEntries+8)(t), t; \
	B    found; \
sfnext: \
	ADD  $1, i, i; \
	B    sfprobe

// SHAPEMAKE: hand_amd64.s's, s the parent's ref and t its address in, the child's ref left in t;
// s, i, w and m are scratch.
#define SHAPEMAKE(key, s, t, i, w, m, tmp, attrs, attrsHi, edge, held, off, done) \
	MOVD t, w; \
shwalk: \
	MOVWU const_hkShapeKey(w), i; \
	CMP  key, i; \
	BEQ  held; \
	MOVWU const_hkShapeParent(w), i; \
	ADD  i, R1, w; \
	CBNZ i, shwalk; \
	MOVWU const_hkShapeTrans(t), i; \
	CBZ  i, shlink; \
	ADD  i, R1, w; \
	MOVBU (w), m; \
	CMP  $const_hkTagShape, m; \
	BEQ  shpair; \
	MOVWU const_hkSTUsed(w), m; \
	ADD  $1, m, m; \
	LSL  $2, m, m; \
	MOVWU const_hkSTCap(w), s; \
	ADD  s<<1, s, s; \
	CMP  s, m; \
	BHI  shgrow; \
	MOVWU const_hkSTCap(w), m; \
	SUB  $1, m, m; \
	EORW $attrsHi, key, i; \
	MOVW $0x9E3779B1, s; \
	MULW s, i, i; \
	LSRW $7, i, i; \
	AND  m, i, i; \
shtfree: \
	ADD  i<<4, w, s; \
	MOVWU const_hkSTEntries(s), s; \
	CBZ  s, shtfound; \
	ADD  $1, i, i; \
	AND  m, i, i; \
	B    shtfree; \
shtfound: \
	ADD  i<<4, w, s; \
	SUB  R1, s, s; \
	MOVW s, tmp(R1); \
	MOVW ZR, (tmp+4)(R1); \
	SUB  R1, w, s; \
	REMEMBER(s, i, m, off); \
	B    shyoung; \
shpair: \
	MOVWU const_hkShapeRoot(t), i; \
	ADD  i, R1, m; \
	MOVWU const_hkShapeCount(m), w; \
	CMP  $const_hkShapeTreeBudget, w; \
	BHS  off; \
	MOVWU const_hkShapeMetaUsed(R1), w; \
	ADD  $const_hkShapePairTotal, w, w; \
	MOVWU const_hkShapeMetaLimit(R1), i; \
	CMP  i, w; \
	BHI  off; \
	REMEMBER(s, i, w, off); \
shpbump: \
	MOVD const_hkHeapNext(R1), i; \
	ADD  $const_hkShapePairTotal, i, w; \
	MOVD const_hkHeapLimit(R1), s; \
	CMP  s, w; \
	BHI  shprefill; \
	MOVD w, const_hkHeapNext(R1); \
	ADD  i, R1, w; \
	MOVD $const_hkTrans4Header, s; \
	MOVD s, const_hkShapeTotal(w); \
	MOVD $const_hkTrans4Words, s; \
	MOVD s, (const_hkShapeTotal+const_hkSTCap)(w); \
	STP  (ZR, ZR), (const_hkShapeTotal+const_hkSTEntries)(w); \
	STP  (ZR, ZR), (const_hkShapeTotal+const_hkSTEntries+16)(w); \
	STP  (ZR, ZR), (const_hkShapeTotal+const_hkSTEntries+32)(w); \
	STP  (ZR, ZR), (const_hkShapeTotal+const_hkSTEntries+48)(w); \
	MOVWU const_hkShapeTableBytes(m), s; \
	ADD  $const_hkTrans4Total, s, s; \
	MOVW s, const_hkShapeTableBytes(m); \
	MOVWU const_hkShapeMetaUsed(R1), s; \
	ADD  $const_hkTrans4Total, s, s; \
	MOVW s, const_hkShapeMetaUsed(R1); \
	B    shmade; \
shgrow: \
	MOVWU const_hkShapeRoot(t), i; \
	ADD  i, R1, m; \
	MOVWU const_hkShapeCount(m), s; \
	CMP  $const_hkShapeTreeBudget, s; \
	BHS  off; \
	MOVWU const_hkSTCap(w), s; \
	LSL  $5, s, s; \
	ADD  $(const_hkShapeTotal+const_hkTransHead), s, s; \
	MOVW s, tmp(R1); \
	MOVD $1, i; \
	MOVW i, (tmp+4)(R1); \
	MOVWU const_hkShapeMetaUsed(R1), i; \
	ADD  s, i, i; \
	MOVWU const_hkShapeMetaLimit(R1), s; \
	CMP  s, i; \
	BHI  off; \
	SUB  R1, t, s; \
	REMEMBER(s, i, w, off); \
shgbump: \
	MOVD const_hkHeapNext(R1), i; \
	MOVWU tmp(R1), w; \
	ADD  i, w, w; \
	MOVD const_hkHeapLimit(R1), s; \
	CMP  s, w; \
	BHI  shgrefill; \
	MOVD w, const_hkHeapNext(R1); \
	SUB  i, w, s; \
	SUB  $const_hkShapeTotal, s, s; \
	MOVWU const_hkShapeTableBytes(m), w; \
	ADD  s, w, w; \
	MOVW w, const_hkShapeTableBytes(m); \
	MOVWU const_hkShapeMetaUsed(R1), w; \
	ADD  s, w, w; \
	MOVW w, const_hkShapeMetaUsed(R1); \
	ADD  i, R1, w; \
	LSL  $32, s, s; \
	ORR  $const_hkTagShapeTrans, s, s; \
	MOVD s, const_hkShapeTotal(w); \
	MOVWU tmp(R1), s; \
shgzero: \
	SUB  $8, s, s; \
	MOVD ZR, (w)(s); \
	CMP  $(const_hkShapeTotal+8), s; \
	BHI  shgzero; \
	B    shmade; \
shlink: \
	REMEMBER(s, i, w, off); \
shyoung: \
	MOVWU const_hkShapeRoot(t), i; \
	ADD  i, R1, m; \
	MOVWU const_hkShapeCount(m), w; \
	CMP  $const_hkShapeTreeBudget, w; \
	BHS  off; \
	MOVWU const_hkShapeMetaUsed(R1), w; \
	ADD  $const_hkShapeTotal, w, w; \
	MOVWU const_hkShapeMetaLimit(R1), i; \
	CMP  i, w; \
	BHI  off; \
shbump: \
	MOVD const_hkHeapNext(R1), i; \
	ADD  $const_hkShapeTotal, i, w; \
	MOVD const_hkHeapLimit(R1), s; \
	CMP  s, w; \
	BHI  shrefill; \
	MOVD w, const_hkHeapNext(R1); \
	ADD  i, R1, w; \
shmade: \
	MOVD $const_hkShapeHeader, s; \
	MOVD s, (w); \
	MOVWU const_hkShapeCount(m), s; \
	ADD  $1, s, s; \
	MOVW s, const_hkShapeCount(m); \
	MOVWU const_hkShapeMetaUsed(R1), s; \
	ADD  $const_hkShapeTotal, s, s; \
	MOVW s, const_hkShapeMetaUsed(R1); \
	SUB  R1, m, s; \
	MOVW s, const_hkShapeRoot(w); \
	SUB  R1, t, s; \
	MOVW s, const_hkShapeParent(w); \
	MOVW key, const_hkShapeKey(w); \
	MOVD $attrs, s; \
	MOVW s, const_hkShapeAttrs(w); \
	MOVD ZR, const_hkShapeTrans(w); \
	MOVD ZR, const_hkShapeLookup(w); \
	MOVWU const_hkShapeProto(t), s; \
	MOVW s, const_hkShapeProto(w); \
	MOVWU const_hkShapeLayout(t), s; \
	MOVW s, const_hkShapeLayout(w); \
	MOVWU const_hkShapeNProps(t), m; \
	ADD  $1, m, m; \
	MOVW m, const_hkShapeNProps(w); \
	MOVBU const_hkShapeLayout(t), s; \
	CMP  s, m; \
	BHI  shextent; \
	MOVD $const_hkPropEntry, s; \
	MUL  m, s, s; \
	ADD  $(const_hkShapeDispBase-const_hkPropEntry), s, s; \
	MOVW s, const_hkShapeValueDisp(w); \
shextent: \
	MOVWU const_hkShapeFlags(t), s; \
	AND  $const_hkShapeInherited, s, s; \
	CMP  $const_hkMaxShapedProps, m; \
	BNE  shopen; \
	ORR  $const_hkShapeClosed, s, s; \
shopen: \
	MOVD $edge, m; \
	ORR  m, s, s; \
	ADD  key, R1, m; \
	MOVBU (m), m; \
	CMP  $const_hkTagSymbol, m; \
	BNE  shsym; \
	ORR  $const_hkShapeHasSymbol, s, s; \
shsym: \
	MOVW s, const_hkShapeFlags(w); \
	MOVWU const_hkShapeTrans(t), m; \
	CBNZ m, shtput; \
	MOVW i, const_hkShapeTrans(t); \
	MOVD i, t; \
	B    done; \
shtput: \
	ADD  m, R1, m; \
	MOVBU (m), s; \
	CMP  $const_hkTagShape, s; \
	BEQ  shtpair; \
	MOVWU (tmp+4)(R1), s; \
	CBNZ s, shtgrow; \
	MOVWU const_hkSTUsed(m), s; \
	ADD  $1, s, s; \
	MOVW s, const_hkSTUsed(m); \
	MOVWU tmp(R1), s; \
	ADD  s, R1, s; \
	MOVW key, const_hkSTEntries(s); \
	MOVD $attrs, m; \
	MOVW m, (const_hkSTEntries+4)(s); \
	MOVW i, (const_hkSTEntries+8)(s); \
	MOVD i, t; \
	B    done; \
shtpair: \
	ADD  $const_hkShapeTotal, i, s; \
	MOVW s, const_hkShapeTrans(t); \
	ADD  $const_hkShapeTotal, w, w; \
	MOVWU const_hkShapeAttrs(m), s; \
	MOVWU const_hkShapeKey(m), t; \
	EORW s<<24, t, s; \
	MOVW $0x9E3779B1, t; \
	MULW t, s, s; \
	LSRW $7, s, s; \
	AND  $3, s, s; \
	ADD  s<<4, w, s; \
	MOVWU const_hkShapeKey(m), t; \
	MOVW t, const_hkSTEntries(s); \
	MOVWU const_hkShapeAttrs(m), t; \
	MOVW t, (const_hkSTEntries+4)(s); \
	SUB  R1, m, t; \
	MOVW t, (const_hkSTEntries+8)(s); \
	EORW $attrsHi, key, t; \
	MOVW $0x9E3779B1, m; \
	MULW m, t, t; \
	LSRW $7, t, t; \
	AND  $3, t, t; \
	ADD  t<<4, w, t; \
	CMP  s, t; \
	BNE  shtpfree; \
	SUB  w, t, t; \
	ADD  $16, t, t; \
	AND  $48, t, t; \
	ADD  t, w, t; \
shtpfree: \
	MOVW key, const_hkSTEntries(t); \
	MOVD $attrs, m; \
	MOVW m, (const_hkSTEntries+4)(t); \
	MOVW i, (const_hkSTEntries+8)(t); \
	MOVD i, t; \
	B    done; \
shtgrow: \
	ADD  $const_hkShapeTotal, w, w; \
	MOVWU const_hkSTCap(m), s; \
	LSL  $1, s, s; \
	MOVW s, const_hkSTCap(w); \
	MOVWU const_hkSTUsed(m), s; \
	ADD  $1, s, s; \
	MOVW s, const_hkSTUsed(w); \
	MOVD ZR, s; \
shgcopy: \
	MOVWU const_hkSTCap(m), key; \
	LSL  $4, key, key; \
	CMP  key, s; \
	BHS  shgdone; \
	ADD  s, m, key; \
	MOVWU const_hkSTEntries(key), t; \
	CBZ  t, shgnext; \
	MOVWU (const_hkSTEntries+4)(key), i; \
	EORW i<<24, t, i; \
	MOVW $0x9E3779B1, key; \
	MULW key, i, i; \
	LSRW $7, i, i; \
shgprobe: \
	MOVWU const_hkSTCap(w), key; \
	SUB  $1, key, key; \
	AND  key, i, i; \
	ADD  i<<4, w, key; \
	MOVWU const_hkSTEntries(key), key; \
	CBZ  key, shgput; \
	ADD  $1, i, i; \
	B    shgprobe; \
shgput: \
	ADD  i<<4, w, key; \
	MOVW t, const_hkSTEntries(key); \
	ADD  s, m, i; \
	MOVWU (const_hkSTEntries+4)(i), t; \
	MOVW t, (const_hkSTEntries+4)(key); \
	MOVWU (const_hkSTEntries+8)(i), t; \
	MOVW t, (const_hkSTEntries+8)(key); \
shgnext: \
	ADD  $16, s, s; \
	B    shgcopy; \
shgdone: \
	SUB  $const_hkShapeTotal, w, m; \
	MOVWU const_hkShapeKey(m), key; \
	SUB  R1, m, i; \
	EORW $attrsHi, key, s; \
	MOVW $0x9E3779B1, t; \
	MULW t, s, s; \
	LSRW $7, s, s; \
shgprobe2: \
	MOVWU const_hkSTCap(w), t; \
	SUB  $1, t, t; \
	AND  t, s, s; \
	ADD  s<<4, w, t; \
	MOVWU const_hkSTEntries(t), t; \
	CBZ  t, shgput2; \
	ADD  $1, s, s; \
	B    shgprobe2; \
shgput2: \
	ADD  s<<4, w, t; \
	MOVW key, const_hkSTEntries(t); \
	MOVD $attrs, s; \
	MOVW s, (const_hkSTEntries+4)(t); \
	MOVW i, (const_hkSTEntries+8)(t); \
	MOVWU const_hkShapeParent(m), s; \
	ADD  s, R1, s; \
	SUB  R1, w, t; \
	MOVW t, const_hkShapeTrans(s); \
	MOVD i, t; \
	B    done; \
shrefill: \
	REFILL(shbump); \
	B    off; \
shprefill: \
	REFILL(shpbump); \
	B    off; \
shgrefill: \
	REFILL(shgbump); \
	B    off

// ICFILL: hand_amd64.s's, e the entry's base address, h and d registers (ZR for 0).
#define ICFILL(e, key, h, d, t, l0, l1, l2) \
	MOVWU const_hkICShape0(e), t; \
	CMPW key, t; \
	BEQ  l0; \
	MOVWU const_hkICShape1(e), t; \
	CMPW key, t; \
	BEQ  l1; \
	MOVWU const_hkICShape2(e), t; \
	CMPW key, t; \
	BEQ  l2; \
	MOVWU const_hkICData2(e), t; \
	MOVW t, const_hkICData3(e); \
	MOVD const_hkICShape2(e), t; \
	MOVD t, const_hkICShape3(e); \
l2: \
	MOVWU const_hkICData1(e), t; \
	MOVW t, const_hkICData2(e); \
	MOVD const_hkICShape1(e), t; \
	MOVD t, const_hkICShape2(e); \
l1: \
	MOVWU const_hkICData0(e), t; \
	MOVW t, const_hkICData1(e); \
	MOVD const_hkICShape0(e), t; \
	MOVD t, const_hkICShape1(e); \
l0: \
	MOVW h, const_hkICHand0(e); \
	MOVW d, const_hkICData0(e); \
	MOVW key, const_hkICShape0(e)

// ICEMPTY: hand_amd64.s's, t scratch.
#define ICEMPTY(r, t) \
	STP  (ZR, ZR), (r); \
	MOVD $-1, t; \
	STP  (t, t), 16(r); \
	STP  (t, t), 32(r); \
	STP  (t, t), 48(r)

// ICDEEPW: hand_amd64.s's.
#define ICDEEPW(e, s, h, t, m) \
	MOVWU h(e), t; \
	LSRW $const_hkICKindS, t, t; \
	SUB  $const_hkICDeep, t, t; \
	CMPW $(const_hkICAbsent-const_hkICDeep), t; \
	MOVWU s(e), t; \
	CSELW LS, m, t, t; \
	MOVW t, s(e)

// ICGUARD: hand_amd64.s's.
#define ICGUARD(e, ep, t, m, l) \
	MOVWU const_hkICGuard(e), t; \
	CMPW ep, t; \
	BEQ  l; \
	MOVW ep, const_hkICGuard(e); \
	MOVD $-1, m; \
	ICDEEPW(e, const_hkICShape0, const_hkICHand0, t, m); \
	ICDEEPW(e, const_hkICShape1, const_hkICHand1, t, m); \
	ICDEEPW(e, const_hkICShape2, const_hkICHand2, t, m); \
	ICDEEPW(e, const_hkICShape3, const_hkICHand3, t, m); \
l:

// ICWAY: hand_amd64.s's.
#define ICWAY(e, key, h, d, miss, l1, l2, l3, lh) \
	MOVWU const_hkICShape0(e), h; \
	CMPW key, h; \
	BNE  l1; \
	MOVWU const_hkICHand0(e), h; \
	MOVWU const_hkICData0(e), d; \
	B    lh; \
l1: \
	MOVWU const_hkICShape1(e), h; \
	CMPW key, h; \
	BNE  l2; \
	MOVWU const_hkICHand1(e), h; \
	MOVWU const_hkICData1(e), d; \
	B    lh; \
l2: \
	MOVWU const_hkICShape2(e), h; \
	CMPW key, h; \
	BNE  l3; \
	MOVWU const_hkICHand2(e), h; \
	MOVWU const_hkICData2(e), d; \
	B    lh; \
l3: \
	MOVWU const_hkICShape3(e), h; \
	CMPW key, h; \
	BNE  miss; \
	MOVWU const_hkICHand3(e), h; \
	MOVWU const_hkICData3(e), d; \
lh:

// MEGASET: hand_amd64.s's, u the set's address.
#define MEGASET(shape, key, u, t, none) \
	ADDW key, shape, t; \
	MOVW $-1640531535, u; \
	MULW u, t, t; \
	LSRW $(32-const_hkMegaSetBits), t, t; \
	MOVWU const_hkMegaIC(R1), u; \
	CBZW u, none; \
	ADD  t<<const_hkMegaSetShift, u, u; \
	ADD  R1, u, u

// MEGAPROBE: hand_amd64.s's, slot the slot's address; v is scratch.
#define MEGAPROBE(shape, key, slot, t, v, miss, hit) \
	MEGASET(shape, key, slot, t, miss); \
	MOVWU shape, t; \
	ORR  key<<32, t, t; \
	MOVD (slot), v; \
	CMP  v, t; \
	BEQ  hit; \
	ADD  $const_hkMegaSlot, slot, slot; \
	MOVD (slot), v; \
	CMP  v, t; \
	BEQ  hit; \
	ADD  $const_hkMegaSlot, slot, slot; \
	MOVD (slot), v; \
	CMP  v, t; \
	BEQ  hit; \
	ADD  $const_hkMegaSlot, slot, slot; \
	MOVD (slot), v; \
	CMP  v, t; \
	BNE  miss; \
hit:

// MEGAFILL: hand_amd64.s's, e the entry's address, h and d registers (ZR for 0); v is scratch.
#define MEGAFILL(e, shape, key, h, d, t, u, v, skip) \
	MOVWU const_hkICShape3(e), t; \
	CMNW $1, t; \
	BEQ  skip; \
	ADD  key, R1, t; \
	MOVBU const_hkGCFlags(t), t; \
	TSTW $const_hkPinned, t; \
	BEQ  skip; \
	MEGASET(shape, key, u, t, skip); \
	LDP  64(u), (t, v); \
	STP  (t, v), 96(u); \
	LDP  80(u), (t, v); \
	STP  (t, v), 112(u); \
	LDP  32(u), (t, v); \
	STP  (t, v), 64(u); \
	LDP  48(u), (t, v); \
	STP  (t, v), 80(u); \
	LDP  (u), (t, v); \
	STP  (t, v), 32(u); \
	LDP  16(u), (t, v); \
	STP  (t, v), 48(u); \
	MOVW h, const_hkMegaHandler(u); \
	MOVW d, const_hkMegaData(u); \
	MOVWU const_hkSweepMirror(R1), t; \
	ADD  t, R1, t; \
	MOVWU const_hkChainEpoch(t), t; \
	MOVW t, const_hkMegaGuard(u); \
	MOVW key, const_hkMegaKey(u); \
	MOVW shape, (u); \
skip:
// handPow: hand_amd64.s's, R3 the copy's base: the arguments at 32(R3) and 48(R3).
TEXT ·handPow(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVD (R11), R7
	CMP  $const_hkKindNumber, R7
	BNE  handoff
	MOVD (R12), R7
	CMP  $const_hkKindNumber, R7
	BNE  handoff
	MOVD const_hkStackSP(R1), R3
	ADD  $(const_hkFrameHeader+64), R3, R14
	MOVD const_hkStackLimit(R1), R15
	CMP  R15, R14
	BHI  handoff
	ADD  R1, R3, R3
	ADD  $const_hkFrameHeader, R3, R3
	LDP  (R11), (R14, R15)
	STP  (R14, R15), 32(R3)
	LDP  (R12), (R14, R15)
	STP  (R14, R15), 48(R3)
	AND  $0xFFFF, R9, R9
	ORR  $(2<<32), R9, R9
	MOVD const_hkJitCore(R1), R16
	MOVD (const_hkGenMathPow*8)(R16), R16
	JMP  (R16)
handoff:
	HANDOFF

// handArith: R[a] = R[b] op R[c] for two Numbers, op + - * / % by the selector (0-3, 6), or R[b] + 1
// (4) or R[b] - 1 (5) for a Number, NaN canonical. A Boolean, undefined or null is its Number
// (ToNumber runs no code for them), unless a string makes + a concatenation. % takes two integers
// below 2^62 in magnitude; any other pair is Go's (fmod).
TEXT ·handArith(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVD (R11), R13
	CBZ  R13, numeric
	// A string + is a concatenation.
	CMP  $const_hkKindString, R13
	BNE  bprim
	LSR  $48, R9, R13
	CBNZ R13, handoff
	B    ·handConcat(SB)
bprim:
	CMP  $const_hkKindBool, R13
	BNE  bnull
	MOVD 8(R11), R14
	SCVTFD R14, F0
	B    first
bnull:
	CMP  $const_hkKindNull, R13
	BNE  bundef
	FMOVD ZR, F0
	B    first
bundef:
	CMP  $const_hkKindUndef, R13
	BNE  handoff
	MOVD $0x7FF8000000000000, R14
	FMOVD R14, F0
	B    first
numeric:
	FMOVD 8(R11), F0
first:
	LSR  $48, R9, R13
	CMP  $4, R13
	BLO  two
	CMP  $6, R13
	BEQ  two
	FMOVD $(1.0), F1
	SUB  $4, R13, R13
	B    op
two:
	MOVD (R12), R14
	CBNZ R14, cprim
	FMOVD 8(R12), F1
	B    op
cprim:
	CMP  $const_hkKindBool, R14
	BNE  cnull
	MOVD 8(R12), R14
	SCVTFD R14, F1
	B    op
cnull:
	CMP  $const_hkKindNull, R14
	BNE  cundef
	FMOVD ZR, F1
	B    op
cundef:
	CMP  $const_hkKindUndef, R14
	BNE  handoff
	MOVD $0x7FF8000000000000, R14
	FMOVD R14, F1
op:
	CBZ  R13, add
	CMP  $1, R13
	BEQ  sub
	CMP  $2, R13
	BEQ  mul
	CMP  $6, R13
	BEQ  mod
	FDIVD F1, F0, F0
	B    canon
mul:
	FMULD F1, F0, F0
	B    canon
sub:
	FSUBD F1, F0, F0
	B    canon
add:
	FADDD F1, F0, F0
canon:
	FCMPD F0, F0
	BVC  store
	MOVD $0x7FF8000000000000, R13
	FMOVD R13, F0
store:
	MOVD ZR, (R10)
	FMOVD F0, 8(R10)
	JMP  (R17)
mod:
	// R13 and R14 the integers x and y, R11 x's bits: the truncated remainder, of x's sign (-0 when
	// it is 0 and x is negative or -0), NaN for a zero y.
	FMOVD F0, R11
	FMOVD F1, R12
	FCVTZSD F0, R13
	SCVTFD R13, F1
	FCMPD F1, F0
	BNE  handoff
	ASR  $62, R13, R14
	ADD  $1, R14, R14
	CMP  $1, R14
	BHI  handoff
	FMOVD R12, F0
	FCVTZSD F0, R14
	SCVTFD R14, F1
	FCMPD F1, F0
	BNE  handoff
	ASR  $62, R14, R15
	ADD  $1, R15, R15
	CMP  $1, R15
	BHI  handoff
	CBZ  R14, modnan
	SDIV R14, R13, R15
	MSUB R14, R13, R15, R15
	CBNZ R15, modrem
	AND  $0x8000000000000000, R11, R11
	FMOVD R11, F0
	B    store
modrem:
	SCVTFD R15, F0
	B    store
modnan:
	MOVD $0x7FF8000000000000, R13
	FMOVD R13, F0
	B    store
handoff:
	HANDOFF

// handCompare: R[b] < R[c] (selector bit 0 clear) or R[b] <= R[c] (set) for two Numbers, false with
// NaN, or for two flat strings whose first differing byte is ASCII on both sides (byte order is code
// unit order there): into R[a], or in R9 with selector bit 1.
TEXT ·handCompare(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVD (R11), R13
	CBNZ R13, str
	MOVD (R12), R13
	CBNZ R13, handoff
	FMOVD 8(R11), F0
	FMOVD 8(R12), F1
	FCMPD F1, F0
	TBNZ $48, R9, le
	CSET MI, R13
	B    answer
le:
	CSET LS, R13
	B    answer
str:
	CMP  $const_hkKindString, R13
	BNE  handoff
	MOVD (R12), R14
	CMP  $const_hkKindString, R14
	BNE  handoff
	MOVWU 8(R11), R13
	MOVWU 8(R12), R14
	ADD  R13, R1, R3
	MOVBU (R3), R5
	CMP  $const_hkTagConsString, R5
	BNE  aflat
	MOVWU const_hkConsRight(R3), R5
	CBNZ R5, handoff
	MOVWU const_hkConsLeft(R3), R13
	ADD  R13, R1, R3
aflat:
	ADD  R14, R1, R4
	MOVBU (R4), R5
	CMP  $const_hkTagConsString, R5
	BNE  bflat
	MOVWU const_hkConsRight(R4), R5
	CBNZ R5, handoff
	MOVWU const_hkConsLeft(R4), R14
	ADD  R14, R1, R4
bflat:
	MOVWU const_hkBody(R3), R5
	MOVWU const_hkBody(R4), R6
	CMP  R6, R5
	CSEL LO, R5, R6, R7
	ADD  $const_hkStrBytes, R3, R3
	ADD  $const_hkStrBytes, R4, R4
bytes:
	CBZ  R7, prefix
	MOVBU.P 1(R3), R13
	MOVBU.P 1(R4), R14
	CMP  R14, R13
	BNE  differ
	SUB  $1, R7, R7
	B    bytes
differ:
	ORR  R14, R13, R15
	TBNZ $7, R15, handoff
	CMP  R14, R13
	B    order
prefix:
	CMP  R6, R5
order:
	TBNZ $48, R9, sle
	CSET LO, R13
	B    answer
sle:
	CSET LS, R13
answer:
	TBNZ $49, R9, jump
	MOVD $const_hkKindBool, R14
	MOVD R14, (R10)
	MOVD R13, 8(R10)
	JMP  (R17)
jump:
	MOVD R13, R9
	JMP  (R17)
handoff:
	HANDOFF

// handTruthy: ToBoolean(R[b]), in R9 (selector 0) or negated into R[a] (1).
TEXT ·handTruthy(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $16, R9, R11
	AND  $0xFFFF, R11, R11
	ADD  R11<<4, R0, R11
	MOVD (R11), R13
	CMP  $const_hkKindBool, R13
	BEQ  boolean
	CMP  $const_hkKindUndef, R13
	BEQ  falsy
	CMP  $const_hkKindNull, R13
	BEQ  falsy
	CMP  $const_hkKindObject, R13
	BEQ  object
	CMP  $const_hkKindFunction, R13
	BEQ  object
	CMP  $const_hkKindSymbol, R13
	BEQ  truthy
	CMP  $const_hkKindString, R13
	BEQ  str
	CBNZ R13, handoff
	FMOVD 8(R11), F0
	FCMPD $(0.0), F0
	BVS  falsy
	BEQ  falsy
truthy:
	MOVD $1, R13
	B    answer
boolean:
	MOVD 8(R11), R13
	B    answer
object:
	MOVWU 8(R11), R14
	ADD  R14, R1, R14
	MOVBU const_hkUndetectableByteOff(R14), R14
	TBZ  $0, R14, truthy
	B    falsy
str:
	// A string's length, flat or a concatenation, is the u32 at its body's start.
	MOVD 8(R11), R14
	ADD  R14, R1, R14
	MOVWU const_hkBody(R14), R13
	CBNZ R13, truthy
falsy:
	MOVD ZR, R13
answer:
	TBNZ $48, R9, not
	MOVD R13, R9
	JMP  (R17)
not:
	EOR  $1, R13, R13
	SLOTA
	MOVD $const_hkKindBool, R14
	MOVD R14, (R10)
	MOVD R13, 8(R10)
	JMP  (R17)
handoff:
	HANDOFF

// handStrictEq: R[a] = R[b] === R[c] (selector bit 0 clear) or !== (set), or the answer in R9 with
// selector bit 1. Strings compare by content (a rope that was never flattened hands off), BigInts by
// value, a number and a Smi hand off.
TEXT ·handStrictEq(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVD (R11), R13
	MOVD (R12), R14
	CMP  R14, R13
	BNE  differ
	CBZ  R13, number
	CMP  $const_hkKindString, R13
	BEQ  str
	CMP  $const_hkKindBigInt, R13
	BEQ  bigint
	CMP  $63, R13
	BHI  handoff
	MOVD $const_hkIdentityKinds, R15
	LSR  R13, R15, R15
	TBZ  $0, R15, handoff
	MOVD 8(R11), R13
	MOVD 8(R12), R14
	CMP  R14, R13
	CSET EQ, R13
	B    answer
str:
	MOVWU 8(R11), R13
	MOVWU 8(R12), R14
	CMP  R14, R13
	BEQ  equal
	ADD  R13, R1, R3
	MOVBU (R3), R5
	CMP  $const_hkTagConsString, R5
	BNE  aflat
	MOVWU const_hkConsRight(R3), R5
	CBNZ R5, handoff
	MOVWU const_hkConsLeft(R3), R13
	ADD  R13, R1, R3
aflat:
	ADD  R14, R1, R4
	MOVBU (R4), R5
	CMP  $const_hkTagConsString, R5
	BNE  bflat
	MOVWU const_hkConsRight(R4), R5
	CBNZ R5, handoff
	MOVWU const_hkConsLeft(R4), R14
	ADD  R14, R1, R4
bflat:
	CMP  R14, R13
	BEQ  equal
	MOVHU const_hkStrAux(R3), R5
	MOVHU const_hkStrAux(R4), R6
	AND  R6, R5, R5
	AND  $const_hkStrInterned, R5, R5
	CBNZ R5, unequal
	MOVWU const_hkBody(R3), R5
	MOVWU const_hkBody(R4), R6
	CMP  R6, R5
	BNE  unequal
	ADD  $const_hkStrBytes, R3, R3
	ADD  $const_hkStrBytes, R4, R4
	B    bytes
bigint:
	MOVWU 8(R11), R13
	MOVWU 8(R12), R14
	CMP  R14, R13
	BEQ  equal
	ADD  R13, R1, R3
	ADD  R14, R1, R4
	MOVD const_hkBigHead(R3), R5
	MOVD const_hkBigHead(R4), R6
	CMP  R6, R5
	BNE  unequal
	LSR  $32, R5, R5
	ADD  $const_hkBigBytes, R3, R3
	ADD  $const_hkBigBytes, R4, R4
bytes:
	CMP  $8, R5
	BLO  tail
	MOVD.P 8(R3), R6
	MOVD.P 8(R4), R7
	CMP  R7, R6
	BNE  unequal
	SUB  $8, R5, R5
	B    bytes
tail:
	CBZ  R5, equal
	MOVBU.P 1(R3), R6
	MOVBU.P 1(R4), R7
	CMP  R7, R6
	BNE  unequal
	SUB  $1, R5, R5
	B    tail
equal:
	MOVD $1, R13
	B    answer
unequal:
	MOVD ZR, R13
	B    answer
number:
	FMOVD 8(R11), F0
	FMOVD 8(R12), F1
	FCMPD F1, F0
	CSET EQ, R13
	B    answer
differ:
	CMP  $63, R13
	BHI  handoff
	CMP  $63, R14
	BHI  handoff
	MOVD $const_hkPlainKinds, R15
	LSR  R13, R15, R13
	TBZ  $0, R13, handoff
	LSR  R14, R15, R14
	TBZ  $0, R14, handoff
	MOVD ZR, R13
answer:
	TBZ  $48, R9, store
	EOR  $1, R13, R13
store:
	TBNZ $49, R9, jump
	MOVD $const_hkKindBool, R14
	MOVD R14, (R10)
	MOVD R13, 8(R10)
	JMP  (R17)
jump:
	MOVD R13, R9
	JMP  (R17)
handoff:
	HANDOFF

// handGetBox: R[a] = the value in the box R[b]; the TDZ sentinel hands off.
TEXT ·handGetBox(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVD (R11), R13
	CMP  $const_hkKindBox, R13
	BNE  handoff
	MOVD 8(R11), R13
	ADD  R13, R1, R13
	MOVD const_hkBody(R13), R14
	CMP  $const_hkKindMissing, R14
	BEQ  handoff
	LDP  const_hkBody(R13), (R14, R15)
	STP  (R14, R15), (R10)
	JMP  (R17)
handoff:
	HANDOFF

// STOREBOX stores the slot at address R11 into the box whose ref is in R13 and address in R14: in
// place for a value that is not a reference, or into a young box
// (mem.Barrier); otherwise it hands off.
#define STOREBOX \
	MOVD (R11), R15; \
	CMP  $const_hkKindNull, R15; \
	BHI  young; \
	CMP  $const_hkKindString, R15; \
	BEQ  young; \
store: \
	LDP  (R11), (R15, R12); \
	STP  (R15, R12), const_hkBody(R14); \
	JMP  (R17); \
young: \
	ADD  R13, R1, R15; \
	MOVBU const_hkGCFlags(R15), R15; \
	TBZ  $const_hkOldBit, R15, store; \
	MOVBU const_hkGCFlags(R14), R15; \
	TBNZ $const_hkRememberedBit, R15, store; \
handoff: \
	HANDOFF

// handSetBox: the box R[a] = R[b].
TEXT ·handSetBox(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVD (R10), R13
	CMP  $const_hkKindBox, R13
	BNE  handoff
	MOVD 8(R10), R13
	ADD  R13, R1, R14
	STOREBOX

// UPVAL leaves the box of upvalue c (R9) of the function in the slot at address R12 in R13, its
// address in R14.
#define UPVAL \
	MOVD (R12), R13; \
	CMP  $const_hkKindFunction, R13; \
	BNE  handoff; \
	MOVD 8(R12), R13; \
	ADD  R13, R1, R13; \
	MOVWU const_hkObjInt(R13), R13; \
	CBZ  R13, handoff; \
	ADD  R13, R1, R13; \
	MOVWU const_hkFuncUpvals(R13), R13; \
	CBZ  R13, handoff; \
	ADD  R13, R1, R13; \
	LSR  $32, R9, R14; \
	AND  $0xFFFF, R14, R14; \
	ADD  R14<<2, R13, R13; \
	MOVWU const_hkBody(R13), R13; \
	ADD  R13, R1, R14

// FNSLOT leaves slot b's address in R12.
#define FNSLOT \
	LSR  $16, R9, R12; \
	AND  $0xFFFF, R12, R12; \
	ADD  R12<<4, R0, R12

// handGetUpval: R[a] = upvalue c of the function R[b]; the TDZ sentinel hands off.
TEXT ·handGetUpval(SB), NOSPLIT|NOFRAME, $0-0
	SLOTA
	FNSLOT
	UPVAL
	MOVD const_hkBody(R14), R15
	CMP  $const_hkKindMissing, R15
	BEQ  handoff
	LDP  const_hkBody(R14), (R15, R12)
	STP  (R15, R12), (R10)
	JMP  (R17)
handoff:
	HANDOFF

// handSetUpval: upvalue c of the function R[b] = R[a]; a binding still in its TDZ hands off.
TEXT ·handSetUpval(SB), NOSPLIT|NOFRAME, $0-0
	FNSLOT
	UPVAL
	MOVD const_hkBody(R14), R15
	CMP  $const_hkKindMissing, R15
	BEQ  handoff
	AND  $0xFFFF, R9, R11
	ADD  R11<<4, R0, R11
	STOREBOX

// handBoxLocal: R[a] = a new box holding R[a], bumped from the allocation buffer; a slot that holds a
// box already keeps it.
TEXT ·handBoxLocal(SB), NOSPLIT|NOFRAME, $0-0
	SLOTA
	MOVD (R10), R13
	CMP  $const_hkKindBox, R13
	BEQ  done
rebump:
	MOVD const_hkHeapNext(R1), R13
	ADD  $const_hkBoxTotal, R13, R14
	MOVD const_hkHeapLimit(R1), R15
	CMP  R15, R14
	BHI  refill
	MOVD R14, const_hkHeapNext(R1)
	ADD  R13, R1, R14
	MOVD $const_hkBoxHeader, R15
	MOVD R15, (R14)
	LDP  (R10), (R15, R12)
	STP  (R15, R12), const_hkBody(R14)
	MOVD $const_hkKindBox, R15
	MOVD R15, (R10)
	MOVD R13, 8(R10)
done:
	JMP  (R17)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handBitwise: R[a] = R[b] op R[c] for two Numbers, op & | ^ << >> >>> by the selector, on ToInt32
// of each: a truncation that saturates (outside the int64 range, Infinity) hands off. A Boolean is its
// payload and undefined or null 0, ToInt32 of their Numbers.
TEXT ·handBitwise(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVD (R11), R13
	CBNZ R13, bprim
	FMOVD 8(R11), F0
	FCVTZSD F0, R13
	MOVD $0x7FFFFFFFFFFFFFFF, R15
	CMP  R15, R13
	BEQ  handoff
	ADD  $1, R15, R15
	CMP  R15, R13
	BEQ  handoff
second:
	MOVD (R12), R14
	CBNZ R14, cprim
	FMOVD 8(R12), F1
	FCVTZSD F1, R14
	MOVD $0x7FFFFFFFFFFFFFFF, R15
	CMP  R15, R14
	BEQ  handoff
	ADD  $1, R15, R15
	CMP  R15, R14
	BEQ  handoff
ints:
	LSR  $48, R9, R15
	CBZ  R15, and
	CMP  $2, R15
	BLO  or
	BEQ  xor
	CMP  $4, R15
	BLO  shl
	BEQ  shr
	CMP  $6, R15
	BEQ  not
	LSRW R14, R13, R13
	B    num
not:
	MVNW R13, R13
	B    signed
and:
	ANDW R14, R13, R13
	B    signed
or:
	ORRW R14, R13, R13
	B    signed
xor:
	EORW R14, R13, R13
	B    signed
shl:
	LSLW R14, R13, R13
	B    signed
shr:
	ASRW R14, R13, R13
signed:
	SXTW R13, R13
num:
	SCVTFD R13, F0
	MOVD ZR, (R10)
	FMOVD F0, 8(R10)
	JMP  (R17)
bprim:
	CMP  $const_hkKindUndef, R13
	BEQ  bzero
	CMP  $const_hkKindNull, R13
	BEQ  bzero
	CMP  $const_hkKindBool, R13
	BNE  handoff
	MOVD 8(R11), R13
	B    second
bzero:
	MOVD ZR, R13
	B    second
cprim:
	CMP  $const_hkKindUndef, R14
	BEQ  czero
	CMP  $const_hkKindNull, R14
	BEQ  czero
	CMP  $const_hkKindBool, R14
	BNE  handoff
	MOVD 8(R12), R14
	B    ints
czero:
	MOVD ZR, R14
	B    ints
handoff:
	HANDOFF

// handGetProp: R[a] = R[b].name, name const c, the key's facts in the selector (KeyLength, KeyTail),
// as the bytecode tier's [[Get]] reads it (opGetProp, readMember). A plain object's own entry the
// site's inline cache entry (R15: the entry's base, its fields at base+hkIC*) names is read at once; anything else walks the prototype chain
// from the receiver, or from a primitive's wrapper prototype (the realm's table, mem.HdrRealmProtos), a
// level at a time. At each level an array's length, a typed array's through the length protector
// (ObjTALengthShadowed), then the level's entries: its direct block, its extension cells, or its hash
// index. A data property's value is the answer, a shared slot's through its box; past the chain's end
// the answer is undefined, and a direct-block hit on a plain receiver is cached. A getter, a proxy, a
// module namespace, a canonical numeric key on an exotic level, a lazy function's tail key, a boxed
// primitive's length, a string's length not known to be ASCII, a view over a resizable or shared
// buffer, an uninitialized binding and a null or undefined receiver hand off.
TEXT ·handGetProp(SB), NOSPLIT|NOFRAME, $0-0
	MOVD R15, const_hkScratch1(R1)
	LSR  $16, R9, R11
	AND  $0xFFFF, R11, R11
	ADD  R11<<4, R0, R11
	LSR  $32, R9, R12
	AND  $0xFFFF, R12, R13
	ADD  R13<<4, R2, R12
	MOVWU 8(R12), R12
	MOVD (R11), R14
	CMP  $const_hkKindObject, R14
	BEQ  object
	CMP  $const_hkKindFunction, R14
	BEQ  fnrecv
	CMP  $const_hkKindString, R14
	BEQ  string
	CBZ  R14, primitive
	CMP  $const_hkKindSmi, R14
	BEQ  primitive
	CMP  $const_hkKindBool, R14
	BEQ  primitive
	B    handoff
string:
	LSR  $48, R9, R3
	TBZ  $0, R3, primitive
	// A string's length: its byte count when it is all ASCII, which an unknown string's bytes are
	// scanned for once (the cell records it), else its UTF-16 units counted.
	MOVWU 8(R11), R3
	ADD  R3, R1, R3
	MOVHU const_hkStrAux(R3), R5
	AND  $const_hkAsciiMask, R5, R6
	MOVBU (R3), R14
	CMP  $const_hkTagString, R14
	BNE  cons
	MOVWU const_hkBody(R3), R13
	CMP  $const_hkAsciiYes, R6
	BEQ  number
	ADD  $const_hkStrBytes, R3, R10
	CBNZ R6, units
	MOVD R13, R8
	MOVD R10, R11
	MOVD $0x8080808080808080, R14
ascii8:
	CMP  $8, R8
	BLO  ascii1
	MOVD.P 8(R11), R15
	TST  R14, R15
	BNE  notascii
	SUB  $8, R8, R8
	B    ascii8
ascii1:
	CBZ  R8, isascii
	MOVBU.P 1(R11), R15
	TST  $0x80, R15
	BNE  notascii
	SUB  $1, R8, R8
	B    ascii1
isascii:
	BIC  $const_hkAsciiMask, R5, R5
	ORR  $const_hkAsciiYes, R5, R5
	MOVH R5, const_hkStrAux(R3)
	B    number
notascii:
	BIC  $const_hkAsciiMask, R5, R5
	ORR  $const_hkAsciiNo, R5, R5
	MOVH R5, const_hkStrAux(R3)
units:
	// R10: the bytes, R13 their count. A byte that does not continue a sequence is a unit, and a
	// four-byte sequence's first byte one more. Go counts a long string's, keeping the count.
	CMP  $const_hkStrCursorMin, R13
	BHS  handoff
	ADD  R13, R10, R11
	MOVD ZR, R8
unit:
	CMP  R11, R10
	BHS  counted
	MOVBU.P 1(R10), R15
	AND  $0xC0, R15, R14
	CMP  $0x80, R14
	CINC NE, R8, R8
	CMP  $0xF0, R15
	CINC HS, R8, R8
	B    unit
counted:
	MOVD R8, R13
	B    number
cons:
	CMP  $const_hkTagConsString, R14
	BNE  handoff
	CMP  $const_hkAsciiYes, R6
	BNE  handoff
	MOVWU const_hkConsLen(R3), R13
	B    number
primitive:
	MOVWU const_hkRealmProtos(R1), R4
	CBZ  R4, handoff
	ADD  R4, R1, R4
	ADD  R14<<2, R4, R4
	MOVWU const_hkBody(R4), R4
	CBZ  R4, handoff
	// The walk starts past the receiver, at its kind's prototype, whose ways it probes first.
	MOVW R4, R10
	MOVD $(1|const_hkWalkArms), R7
	B    ·handPropWalk(SB)
object:
	// The inline cache: a plain receiver's way, then its own entry at the cached index.
	MOVWU 8(R11), R4
	ADD  R4, R1, R3
	MOVWU const_hkObjInt(R3), R5
	CBNZ R5, receiver
	ADD  R15, R1, R14
	// A shaped receiver: a field way names the value's displacement in the cell, a plain data entry's
	// (docs/45, docs/91).
	MOVWU const_hkObjShape(R3), R6
	CBZ  R6, ownidx
	ICWAY(R14, R6, R5, R13, rmega, way1, way2, way3, shaped)
	TSTW $const_hkICKindM, R5
	BNE  shproto
	ADD  R5, R3, R13
	LDP  (R13), (R14, R15)
	TBNZ $const_hkKeyX0Bit, R9, inx0
	SLOTA
	STP  (R14, R15), (R10)
	JMP  (R17)
shproto:
	// hand_amd64.s's shproto: the walk starts at the prototype, its ways keyed by the shape.
	LSRW $const_hkICKindS, R5, R5
	CMP  $const_hkICByProto, R5
	BEQ  ownidx
	MOVWU const_hkObjProto(R3), R5
	CBZ  R5, ownidx
	MOVW R6, R10
	MOVW R5, R4
	MOVD $(1|const_hkWalkArms), R7
	B    ·handPropWalk(SB)
rmega:
	// Past the ways, the megamorphic cache (hand_amd64.s's rmega).
	MEGAPROBE(R6, R12, R5, R13, R15, ownidx, rmhit)
	MOVWU const_hkMegaData(R5), R13
	MOVWU const_hkMegaHandler(R5), R5
	B    shaped
ownidx:
	// The index's entry, in the direct block while its offset is below the block's size (the cell's
	// size past the entries' start: a plain cell's capacity is its own).
	MOVWU const_hkICIndex(R14), R5
	MOVD $const_hkPropEntry, R6
	MUL  R6, R5, R13
	MOVWU const_hkCellSize(R3), R6
	SUB  $const_hkEntriesStart, R6, R6
	CMP  R6, R13
	BHS  ownext
	ADD  R3, R13, R10
	ADD  $const_hkEntriesStart, R10, R10
	MOVWU (R10), R5
	CMP  R12, R5
	BNE  receiver
	MOVWU 4(R10), R5
	TST  $(const_hkPropAccessor|const_hkPropHidden), R5
	BEQ  data
	B    receiver
ownext:
	// An index past the direct block, below the count: the entry in the extension cell it falls in,
	// R13 its offset past the direct block's end.
	MOVWU const_hkObjCount(R3), R15
	CMP  R15, R5
	BHS  receiver
	SUB  R6, R13, R13
	MOVWU const_hkObjNext(R3), R6
ocell:
	CBZ  R6, receiver
	ADD  R6, R1, R6
	CMP  $(const_hkExtProps*const_hkPropEntry), R13
	BLO  oentry
	SUB  $(const_hkExtProps*const_hkPropEntry), R13, R13
	MOVWU const_hkExtNext(R6), R6
	B    ocell
oentry:
	ADD  R6, R13, R10
	ADD  $const_hkExtEntries, R10, R10
	MOVWU (R10), R5
	CMP  R12, R5
	BNE  receiver
	MOVWU 4(R10), R5
	TST  $(const_hkPropAccessor|const_hkPropHidden), R5
	BEQ  data
	B    receiver
fnrecv:
	// A function's own entries are a plain object's, in a cell its size gives the direct block of,
	// while its internal cell is a function's (a callable proxy's is not): the inline cache's index,
	// which no template probed.
	MOVWU 8(R11), R4
	ADD  R4, R1, R3
	MOVWU const_hkObjInt(R3), R5
	ADD  R5, R1, R5
	MOVBU (R5), R5
	CMP  $const_hkTagFuncCell, R5
	BNE  receiver
	ADD  R15, R1, R14
	B    ownidx
receiver:
	MOVWU 8(R11), R4
	MOVD ZR, R7
	B    ·handPropWalk(SB)
data:
	ADD  $const_hkPropValue, R10, R13
	MOVD (R13), R14
	CMP  $const_hkKindBox, R14
	BNE  load
	MOVWU 8(R13), R13
	ADD  R13, R1, R13
	ADD  $const_hkBody, R13, R13
load:
	MOVD (R13), R14
	CMP  $const_hkKindMissing, R14
	BEQ  handoff
	LDP  (R13), (R14, R15)
	TBNZ $const_hkKeyX0Bit, R9, inx0
	SLOTA
	STP  (R14, R15), (R10)
	JMP  (R17)
inx0:
	ADD  $const_hkX0Return, R17
	JMP  (R17)
number:
	UCVTFWD R13, F0
	SLOTA
	MOVD ZR, (R10)
	FMOVD F0, 8(R10)
	JMP  (R17)
handoff:
	HANDOFF

// handPropWalk is handGetProp's and handGetIndex's [[Get]] from a level of the prototype chain: R4
// the level's ref, R7 its depth (0 the receiver's), R12 the key's ref, the selector in R9's top half
// (KeyLength, KeyTail, keyComputed, keySymbol, keyHas) and slot a in its low; mem.HdrScratch1 the
// inline cache's cell when the key is a name const. With keyHas it is handIn's [[HasProperty]]: slot a
// is whether the walk finds the key; with keyOwn too it is [[GetOwnProperty]]'s (hasOwnProperty), a
// typed array handing off, whose length is its prototype's; keyOut answers in the out slot.
TEXT ·handPropWalk(SB), NOSPLIT|NOFRAME, $0-0
	// R7 with hkWalkArms: R4 is the prototype at depth 1 of a primitive or of a shaped receiver a way of
	// its shape names, R10 the key of the ways that answer first.
	TBZ  $const_hkWalkArmsBit, R7, level
	AND  $(const_hkWalkArms-1), R7, R7
	ADD  R4, R1, R3
	B    arms
level:
	// R4: the level's ref, R3 its cell, R7 its depth; R5 its flags, R6 its internal cell.
	ADD  R4, R1, R3
	MOVWU const_hkObjFlags(R3), R5
	TST  $const_hkObjNamespace, R5
	BNE  handoff
	MOVWU const_hkObjInt(R3), R6
	CBZ  R6, entries
	ADD  R6, R1, R6
	MOVBU (R6), R13
	CMP  $const_hkTagElements, R13
	BEQ  array
	CMP  $const_hkTagArrayDict, R13
	BEQ  array
	CMP  $const_hkTagTypedArray, R13
	BEQ  typed
	CMP  $const_hkTagFuncCell, R13
	BEQ  function
	CMP  $const_hkTagProxy, R13
	BEQ  proxy
	CMP  $const_hkTagPrimitive, R13
	BEQ  boxed
	CMP  $const_hkTagArguments, R13
	BEQ  numeric
	B    entries
proxy:
	// A Proxy's or an intercepted object's [[Get]] is made in place (GoCallProxy), the receiver R[b],
	// the level's ref and the key's in mem.HdrScratch2; an in operator's walk and a global's read hand
	// off.
	TBNZ $const_hkOpsGlobal, R9, handoff
	TBNZ $const_hkKeyHasBit, R9, handoff
	MOVWU R12, R7
	LSL  $32, R7, R7
	MOVWU R4, R8
	ORR  R8, R7, R7
	MOVD R7, const_hkScratch2(R1)
	MOVWU R9, R9
	ORR  $(1<<const_hkGoCallProxyBit), R9, R9
	MOVD R9, const_hkScratch1(R1)
	MOVD const_hkGoCall(R1), R16
	JMP  (R16)
array:
	LSR  $48, R9, R13
	TBZ  $0, R13, numeric
	MOVWU const_hkElemLength(R6), R13
	B    number
typed:
	TBNZ $const_hkKeyOwnBit, R9, handoff
	LSR  $48, R9, R13
	AND  $const_hkTAKeys, R13, R13
	CBZ  R13, numeric
	// The intrinsic getter answers when the lookup provably ends there: the view and its kind
	// prototype unshadowed, and that prototype's prototype %TypedArray%.prototype, unshadowed.
	CBNZ R7, numeric
	TST  $const_hkTAShadowed, R5
	BNE  numeric
	MOVWU const_hkObjProto(R3), R13
	CBZ  R13, numeric
	ADD  R13, R1, R13
	MOVWU const_hkObjFlags(R13), R14
	AND  $(const_hkTAKindProto|const_hkTAShadowed), R14, R14
	CMP  $const_hkTAKindProto, R14
	BNE  numeric
tachain:
	MOVWU const_hkObjProto(R13), R13
	CBZ  R13, numeric
	ADD  R13, R1, R13
	MOVWU const_hkObjFlags(R13), R14
	AND  $(const_hkTAProto|const_hkTAKindProto|const_hkTAShadowed), R14, R14
	CMP  $const_hkTAKindProto, R14
	BEQ  tachain
	CMP  $const_hkTAProto, R14
	BNE  numeric
	// The getter's answer from the view's slots: its buffer as it is; a length, a byte length or a
	// byte offset 0 on a detached buffer, and handed off over a resizable or shared one or for a
	// length-tracking view.
	LSR  $48, R9, R14
	TBNZ $const_hkBufferBit, R14, tabuffer
	MOVWU const_hkTAFlags(R6), R13
	TBNZ $0, R13, handoff
	MOVWU const_hkTABuffer(R6), R13
	ADD  R13, R1, R13
	MOVWU const_hkObjInt(R13), R13
	ADD  R13, R1, R13
	MOVWU const_hkABFlags(R13), R15
	MOVD ZR, R13
	TST  $const_hkABDetached, R15
	BNE  number
	TST  $const_hkABNotFixed, R15
	BNE  handoff
	MOVWU const_hkTAOffset(R6), R13
	TBNZ $const_hkByteOffsetBit, R14, number
	MOVWU const_hkTALen(R6), R13
	TBZ  $const_hkByteLengthBit, R14, number
	MOVWU const_hkTAKind(R6), R14
	LSL  $2, R14, R14
	MOVD $const_hkTAShifts, R15
	LSR  R14, R15, R15
	AND  $0xF, R15, R15
	LSL  R15, R13, R13
	B    number
tabuffer:
	TBNZ $const_hkKeyHasBit, R9, has
	MOVWU const_hkTABuffer(R6), R13
	SLOTA
	MOVD $const_hkKindObject, R14
	STP  (R14, R13), (R10)
	JMP  (R17)
function:
	// A function whose tail or meta is still lazy materializes it on the bytecode tier.
	LSR  $48, R9, R13
	TBZ  $1, R13, fnmeta
	MOVWU const_hkFuncFlags(R6), R13
	TST  $const_hkLazyTail, R13
	BNE  handoff
	LSR  $48, R9, R13
fnmeta:
	// A deferred length or name is an own property: a has-walk finds it there.
	TBZ  $11, R13, entries
	TBNZ $8, R13, fnhas
	MOVWU const_hkFuncFlags(R6), R13
	TST  $const_hkLazyMeta, R13
	BNE  fnlazy
	B    entries
fnlazy:
	// Its value is the one Go noted in the function's native table entry, the name's interned key in
	// the high half; till Go first read them, Go's.
	MOVWU const_hkFuncTarget(R6), R13
	MOVWU const_hkFnTab+4(R1), R14
	CMP  R14, R13
	BHS  handoff
	MOVWU const_hkFnTab(R1), R14
	ADD  R1, R14, R14
	ADD  R13<<const_hkFnTabShift, R14, R14
	MOVD const_hkFnTabLazyMeta(R14), R14
	LSR  $32, R14, R15
	CBZ  R15, handoff
	MOVWU R14, R13
	TBNZ $const_hkKeyLenBit, R9, number
	SLOTA
	MOVD $const_hkKindString, R13
	STP  (R13, R15), (R10)
	JMP  (R17)
fnhas:
	MOVWU const_hkFuncFlags(R6), R13
	TST  $const_hkLazyMeta, R13
	BNE  has
	B    entries
boxed:
	LSR  $48, R9, R13
	TBNZ $0, R13, handoff
numeric:
	LSR  $48, R9, R13
	TBNZ $3, R13, entries
	ADD  R12, R1, R13
	MOVHU const_hkStrAux(R13), R13
	TST  $const_hkStrCanonNumeric, R13
	BNE  handoff
entries:
	MOVWU const_hkObjNext(R3), R13
	CBZ  R13, hashless
	ADD  R13, R1, R13
	MOVWU const_hkExtHash(R13), R13
	CBNZ R13, hash
hashless:
	MOVWU const_hkObjCount(R3), R5
	CBZ  R5, next
	// A plain object's summary of its names (value.ObjNamesShift), taken at its count: a key whose bit
	// it lacks is not its own.
	CMP  $const_hkNamesMax, R5
	BHS  capacity
	MOVWU const_hkObjInt(R3), R13
	CBNZ R13, capacity
	MOVWU const_hkObjFlags(R3), R13
	UBFX $const_hkNamesShift, R13, $const_hkNamesStampBits, R14
	CMP  R5, R14
	BNE  capacity
	UBFX $3, R12, $4, R14
	ADD  $const_hkNamesBits, R14, R14
	LSR  R14, R13, R13
	TBZ  $0, R13, next
capacity:
	// The direct block's capacity, from the cell's size.
	MOVWU const_hkCellSize(R3), R13
	MOVD $const_hkDirectProps, R6
	CMP  $const_hkObjTotal, R13
	BEQ  scan
	MOVD $const_hkFnDirect, R6
	CMP  $const_hkFnObjTotal, R13
	BEQ  scan
	SUB  $const_hkEntriesStart, R13, R13
	MOVD $const_hkPropEntry, R6
	UDIV R6, R13, R6
scan:
	// R11: the block's cell, R10 its entry, R15 the cell's next-block word, R8 the entries seen.
	MOVD R3, R11
	ADD  $const_hkEntriesStart, R3, R10
	MOVD $const_hkObjNext, R15
	MOVD ZR, R8
block:
	SUB  R8, R5, R13
	CMP  R6, R13
	CSEL LO, R13, R6, R14
	ADD  R14, R8, R8
entry:
	MOVWU (R10), R13
	CMP  R12, R13
	BNE  skip
	MOVWU 4(R10), R13
	TST  $const_hkPropHidden, R13
	BEQ  found
skip:
	ADD  $const_hkPropEntry, R10, R10
	SUBS $1, R14, R14
	BNE  entry
	CMP  R5, R8
	BHS  scanned
	MOVWU (R11)(R15), R11
	CBZ  R11, next
	ADD  R11, R1, R11
	ADD  $const_hkExtEntries, R11, R10
	MOVD $const_hkExtProps, R6
	MOVD $const_hkExtNext, R15
	B    block
scanned:
	// The key is none of the level's R5 entries: a plain object of under hkNamesMax entries without a
	// summary of its names at its count takes one. R11: the block's cell, R10 its entry, R6 its
	// capacity, R15 this block's entries, R8 the entries left, R14 the summary, R16 the flags.
	CMP  $const_hkNamesMax, R5
	BHS  next
	MOVWU const_hkObjInt(R3), R13
	CBNZ R13, next
	MOVWU const_hkObjFlags(R3), R16
	UBFX $const_hkNamesShift, R16, $const_hkNamesStampBits, R13
	CMP  R5, R13
	BEQ  next
	MOVWU const_hkCellSize(R3), R13
	MOVD $const_hkDirectProps, R6
	CMP  $const_hkObjTotal, R13
	BEQ  nscan
	SUB  $const_hkEntriesStart, R13, R13
	MOVD $const_hkPropEntry, R6
	UDIV R6, R13, R6
nscan:
	LSL  $const_hkNamesShift, R5, R14
	MOVD R5, R8
	MOVD R3, R11
	ADD  $const_hkEntriesStart, R3, R10
nblock:
	CMP  R6, R8
	CSEL LO, R8, R6, R15
	SUB  R15, R8, R8
nentry:
	MOVWU (R10), R13
	UBFX $3, R13, $4, R13
	ADD  $const_hkNamesBits, R13, R13
	MOVD $1, R5
	LSL  R13, R5, R5
	ORR  R5, R14, R14
	ADD  $const_hkPropEntry, R10, R10
	SUBS $1, R15, R15
	BNE  nentry
	CBZ  R8, nstore
	CMP  R3, R11
	BNE  nextcell
	MOVWU const_hkObjNext(R11), R11
	B    nlinked
nextcell:
	MOVWU const_hkExtNext(R11), R11
nlinked:
	CBZ  R11, next
	ADD  R11, R1, R11
	ADD  $const_hkExtEntries, R11, R10
	MOVD $const_hkExtProps, R6
	B    nblock
nstore:
	AND  $((1<<const_hkNamesShift)-1), R16, R16
	ORR  R14, R16, R16
	MOVW R16, const_hkObjFlags(R3)
	B    next
hash:
	// R13: the index's cell; R5 its capacity, R6 the mask, R8 the start, R14 the probe.
	ADD  R13, R1, R13
	MOVWU const_hkPHCap(R13), R5
	SUB  $1, R5, R6
	MOVD $const_hkPHMul, R14
	MULW R12, R14, R8
	AND  R6, R8, R8
	MOVD ZR, R14
probe:
	CMP  R5, R14
	BHS  next
	ADD  R14, R8, R11
	AND  R6, R11, R11
	MOVD $const_hkPHBucket, R10
	MADD R10, R13, R11, R10
	ADD  $const_hkPHBuckets, R10, R10
	MOVWU (R10), R11
	CBZ  R11, next
	CMP  R12, R11
	BNE  bump
	MOVWU 4(R10), R11
	MOVWU 8(R10), R15
	ADD  R11, R1, R11
	ADD  R15, R11, R11
	ADD  $const_hkBody, R11, R11
	MOVWU (R11), R15
	CMP  R12, R15
	BNE  bump
	MOVWU 4(R11), R15
	TST  $const_hkPropHidden, R15
	BNE  bump
	MOVD R11, R10
	MOVD ZR, R11
	B    found
bump:
	ADD  $1, R14, R14
	B    probe
found:
	// R10: the entry; R11 its block's cell (0 from the hash index). An accessor's getter is called.
	TBNZ $const_hkKeyHasBit, R9, has
	// A direct-block hit on a plain receiver is cached, one on its plain prototype in a way keyed by it,
	// one past it in a deep way.
	CBNZ R7, protofill
	MOVWU 4(R10), R13
	TST  $const_hkPropAccessor, R13
	BNE  getter
	LSR  $48, R9, R13
	TBNZ $2, R13, data
	// A plain receiver's or a function's (handGetProp's fnrecv).
	MOVWU const_hkObjInt(R3), R13
	CBZ  R13, ownfill
	ADD  R13, R1, R13
	MOVBU (R13), R13
	CMP  $const_hkTagFuncCell, R13
	BNE  data
ownfill:
	// In the direct block when its offset is below the cell's size.
	SUB  R3, R10, R13
	MOVWU const_hkCellSize(R3), R14
	CMP  R14, R13
	BHS  ownext
	SUB  $const_hkEntriesStart, R13, R13
	MOVD $const_hkPropEntry, R14
	UDIV R14, R13, R13
	MOVD const_hkScratch1(R1), R14
	ADD  R14, R1, R14
	MOVW R13, const_hkICIndex(R14)
	// A shaped receiver's non-shared entry takes a field way: the value's displacement in the cell.
	MOVWU const_hkObjShape(R3), R5
	CBZ  R5, data
	MOVD const_hkPropValue(R10), R6
	CMP  $const_hkKindBox, R6
	BEQ  data
	SUB  R3, R10, R6
	ADD  $const_hkPropValue, R6, R6
	MEGAFILL(R14, R5, R12, R6, ZR, R15, R13, R16, wfm)
	ICFILL(R14, R5, R6, ZR, R15, wf0, wf1, wf2)
data:
	ADD  $const_hkPropValue, R10, R13
	MOVD (R13), R14
	CMP  $const_hkKindBox, R14
	BNE  load
	MOVWU 8(R13), R13
	ADD  R13, R1, R13
	ADD  $const_hkBody, R13, R13
load:
	MOVD (R13), R14
	CMP  $const_hkKindMissing, R14
	BEQ  handoff
	LDP  (R13), (R14, R15)
	TBNZ $const_hkKeyX0Bit, R9, inx0
	SLOTA
	STP  (R14, R15), (R10)
	JMP  (R17)
inx0:
	ADD  $const_hkX0Return, R17
	JMP  (R17)
ownext:
	// An entry past the direct block takes the index too, counted from the direct block's capacity
	// along the receiver's chain (handGetProp's ownext).
	MOVWU const_hkCellSize(R3), R15
	SUB  $const_hkEntriesStart, R15, R15
	MOVD $const_hkPropEntry, R14
	UDIV R14, R15, R5
	MOVWU const_hkObjNext(R3), R15
oxcell:
	CBZ  R15, data
	ADD  R15, R1, R15
	SUB  R15, R10, R13
	SUB  $const_hkExtEntries, R13, R13
	UDIV R14, R13, R13
	CMP  $const_hkExtProps, R13
	BLO  oxfound
	ADD  $const_hkExtProps, R5, R5
	MOVWU const_hkExtNext(R15), R15
	B    oxcell
oxfound:
	ADD  R5, R13, R13
	MOVD const_hkScratch1(R1), R14
	ADD  R14, R1, R14
	MOVW R13, const_hkICIndex(R14)
	B    data
protofill:
	// R7 1: the receiver missed, and its prototype R4 (cell R3) holds the entry R10: a way keyed by the
	// prototype takes its index, in the direct block or past it in the extension cells, as icFill
	// fills it. A prototype with an internal cell is cached but for the keys the cell answers
	// (protoKeyOK).
	CMP  $1, R7
	BNE  chainfound
	LSR  $48, R9, R13
	TBNZ $2, R13, pfdone
	MOVWU const_hkObjInt(R3), R15
	CBZ  R15, fcap
	ADD  R15, R1, R15
	MOVBU (R15), R15
	CMP  $const_hkTagElements, R15
	BEQ  fint
	CMP  $const_hkTagArrayDict, R15
	BEQ  fint
	CMP  $const_hkTagPrimitive, R15
	BEQ  fint
	CMP  $const_hkTagFuncCell, R15
	BNE  pfdone
fint:
	TST  $3, R13
	BNE  pfdone
	TBNZ $3, R13, fcap
	ADD  R12, R1, R15
	MOVHU const_hkStrAux(R15), R15
	TST  $const_hkStrCanonNumeric, R15
	BNE  pfdone
fcap:
	MOVWU const_hkCellSize(R3), R15
	MOVD $const_hkDirectProps, R5
	CMP  $const_hkObjTotal, R15
	BEQ  fdirect
	MOVD $const_hkFnDirect, R5
	CMP  $const_hkFnObjTotal, R15
	BEQ  fdirect
	SUB  $const_hkEntriesStart, R15, R15
	MOVD $const_hkPropEntry, R5
	UDIV R5, R15, R5
fdirect:
	SUB  R3, R10, R13
	SUB  $const_hkEntriesStart, R13, R13
	MOVD $const_hkPropEntry, R14
	UDIV R14, R13, R13
	CMP  R5, R13
	BLO  farm
	MOVWU const_hkObjNext(R3), R15
fcell:
	CBZ  R15, pfdone
	ADD  R15, R1, R15
	SUB  R15, R10, R13
	SUB  $const_hkExtEntries, R13, R13
	UDIV R14, R13, R13
	CMP  $const_hkExtProps, R13
	BLO  fext
	ADD  $const_hkExtProps, R5, R5
	MOVWU const_hkExtNext(R15), R15
	B    fcell
fext:
	ADD  R5, R13, R13
farm:
	// Keyed by the prototype, kind 7; by the receiver's shape, kind 2, the prototype its data.
	MOVD const_hkScratch1(R1), R14
	ADD  R14, R1, R14
	MOVWU const_hkWayKey(R1), R5
	CMPW R4, R5
	BNE  fshape
	ORRW $(const_hkICByProto<<const_hkICKindS), R13, R6
	ICFILL(R14, R4, R6, ZR, R15, pf0, pf1, pf2)
	B    pfdone
fshape:
	ORRW $(const_hkICProto<<const_hkICKindS), R13, R6
	MEGAFILL(R14, R5, R12, R6, R4, R15, R13, R16, psm)
	ICFILL(R14, R5, R6, R4, R15, ps0, ps1, ps2)
pfdone:
	MOVWU 4(R10), R13
	TST  $const_hkPropAccessor, R13
	BNE  getter
	B    data
next:
	TBNZ $const_hkKeyOwnBit, R9, absent
	// R10: the receiver's shape, while it has no internal cell (which may own a numeric name).
	MOVWU const_hkObjShape(R3), R10
	MOVWU const_hkObjInt(R3), R13
	CBZ  R13, nkey
	MOVD ZR, R10
nkey:
	MOVWU const_hkObjProto(R3), R4
	CBZ  R4, undefined
	ADD  $1, R7, R7
	CMP  $64, R7
	BHS  handoff
	// Past the receiver, the ways keyed by its shape, which proves the receiver lacks the name, or by its
	// prototype may hold the prototype's entry: the entry at the way's index, the key with a data value
	// (icProbeProto's way).
	CMP  $1, R7
	BNE  level
	CMPW $0, R10
	CSELW EQ, R4, R10, R10
arms:
	LSR  $48, R9, R13
	TBNZ $2, R13, level
	// The walk's start past the receiver, whose links a deep or an absent way the walk fills marks
	// (chainfill), and the ways' key R10. The way keyed so: R13 its handler, R8 its data.
	MOVW R4, const_hkScratch3(R1)
	MOVW R10, const_hkWayKey(R1)
	MOVD const_hkScratch1(R1), R14
	ADD  R14, R1, R14
	ICWAY(R14, R10, R13, R8, amega, arm1, arm2, arm3, armhit)
	LSRW $const_hkICKindS, R13, R15
	ANDW $const_hkICIndexM, R13, R13
	// Kind 7 only under its prototype's key (hand_amd64.s's arms).
	CMP  $const_hkICByProto, R15
	BNE  akind
	CMPW R4, R10
	BNE  level
	B    pidx
akind:
	CMP  $const_hkICProto, R15
	BEQ  pidx
	CMP  $const_hkICDeep, R15
	BEQ  chain
	CMP  $const_hkICAbsent, R15
	BEQ  chain
	B    level
amega:
	// The megamorphic cache's way (hand_amd64.s's amega): R14 its slot, whose guard chain reads.
	CMPW R4, R10
	BEQ  level
	MEGAPROBE(R10, R12, R14, R15, R16, level, amhit)
	MOVWU const_hkMegaHandler(R14), R13
	MOVWU const_hkMegaData(R14), R8
	B    armhit
pidx:
	// R13: the arm's index in the prototype, its direct block first and then its extension cells.
	ADD  R4, R1, R6
	MOVWU const_hkObjFlags(R6), R15
	TST  $const_hkObjNamespace, R15
	BNE  level
	MOVWU const_hkObjInt(R6), R15
	CBZ  R15, pcap
	ADD  R15, R1, R15
	MOVBU (R15), R15
	CMP  $const_hkTagElements, R15
	BEQ  pint
	CMP  $const_hkTagArrayDict, R15
	BEQ  pint
	CMP  $const_hkTagPrimitive, R15
	BEQ  pint
	CMP  $const_hkTagFuncCell, R15
	BNE  level
pint:
	// protoKeyOK: an internal cell answers a length, a function's lazy tail and a canonical numeric key.
	LSR  $48, R9, R15
	TST  $3, R15
	BNE  level
	TBNZ $3, R15, pcap
	ADD  R12, R1, R15
	MOVHU const_hkStrAux(R15), R15
	TST  $const_hkStrCanonNumeric, R15
	BNE  level
pcap:
	MOVWU const_hkCellSize(R6), R15
	MOVD $const_hkDirectProps, R5
	CMP  $const_hkObjTotal, R15
	BEQ  pdirect
	MOVD $const_hkFnDirect, R5
	CMP  $const_hkFnObjTotal, R15
	BEQ  pdirect
	SUB  $const_hkEntriesStart, R15, R15
	MOVD $const_hkPropEntry, R5
	UDIV R5, R15, R5
pdirect:
	CMP  R5, R13
	BHS  pext
	MOVD $const_hkPropEntry, R15
	MADD R15, R6, R13, R10
	ADD  $const_hkEntriesStart, R10, R10
	B    pcheck
pext:
	SUB  R5, R13, R13
	MOVWU const_hkObjNext(R6), R15
pcell:
	CBZ  R15, level
	ADD  R15, R1, R15
	CMP  $const_hkExtProps, R13
	BLO  pentry
	SUB  $const_hkExtProps, R13, R13
	MOVWU const_hkExtNext(R15), R15
	B    pcell
pentry:
	MOVD $const_hkPropEntry, R5
	MADD R5, R15, R13, R10
	ADD  $const_hkExtEntries, R10, R10
pcheck:
	MOVWU (R10), R13
	CMP  R12, R13
	BNE  level
	MOVWU 4(R10), R13
	TST  $const_hkPropHidden, R13
	BNE  level
	TST  $const_hkPropAccessor, R13
	BNE  getter
	B    data
chain:
	// R14: the inline cache entry, whose deep or absent way from this prototype holds while the chain
	// epoch is its guard: the name in the holder R8's entry at index R13, its direct block first and
	// then its extension cells, still there by name and flags; or nowhere, for no holder.
	MOVWU const_hkSweepMirror(R1), R15
	ADD  R15, R1, R15
	MOVWU const_hkChainEpoch(R15), R15
	MOVWU const_hkICGuard(R14), R6
	CMP  R15, R6
	BNE  level
	CBZ  R8, absent
	ADD  R8, R1, R6
	MOVWU const_hkCellSize(R6), R15
	MOVD $const_hkDirectProps, R5
	CMP  $const_hkObjTotal, R15
	BEQ  cdirect
	MOVD $const_hkFnDirect, R5
	CMP  $const_hkFnObjTotal, R15
	BEQ  cdirect
	SUB  $const_hkEntriesStart, R15, R15
	MOVD $const_hkPropEntry, R5
	UDIV R5, R15, R5
cdirect:
	CMP  R5, R13
	BHS  cext
	MOVD $const_hkPropEntry, R15
	MADD R15, R6, R13, R10
	ADD  $const_hkEntriesStart, R10, R10
	B    ccheck
cext:
	SUB  R5, R13, R13
	MOVWU const_hkObjNext(R6), R15
ccell:
	CBZ  R15, level
	ADD  R15, R1, R15
	CMP  $const_hkExtProps, R13
	BLO  centry
	SUB  $const_hkExtProps, R13, R13
	MOVWU const_hkExtNext(R15), R15
	B    ccell
centry:
	MOVD $const_hkPropEntry, R5
	MADD R5, R15, R13, R10
	ADD  $const_hkExtEntries, R10, R10
ccheck:
	MOVWU (R10), R13
	CMP  R12, R13
	BNE  level
	MOVWU 4(R10), R13
	TST  $const_hkPropHidden, R13
	BNE  level
	TST  $const_hkPropAccessor, R13
	BNE  getter
	B    data
chainfound:
	MOVD R4, R8
	B    chainfill
undefined:
	// The chain ended past the receiver's prototype: an absent way records the name.
	CBZ  R7, absent
	MOVD ZR, R8
chainfill:
	// R8: the holder R7 levels up whose entry R10 (in cell R3) the walk found, or 0 for none: a deep
	// or an absent way records it from the walk's start (mem.HdrScratch3) when the key is a name const
	// that no internal cell on the way answers (protoKeyOK), and marks each link value.ObjAppendProto,
	// which makes a new entry or prototype there bump the chain epoch the way holds under.
	TBNZ $const_hkKeyHasBit, R9, cfdone
	LSR  $48, R9, R13
	TST  $7, R13
	BNE  cfdone
	TBNZ $3, R13, cfkey
	ADD  R12, R1, R13
	MOVHU const_hkStrAux(R13), R13
	TST  $const_hkStrCanonNumeric, R13
	BNE  cfdone
cfkey:
	MOVWU const_hkSweepMirror(R1), R13
	CBZ  R13, cfdone
	MOVWU const_hkScratch3(R1), R6
cflink:
	ADD  R6, R1, R15
	MOVWU const_hkObjFlags(R15), R14
	TST  $const_hkObjNamespace, R14
	BNE  cfdone
	MOVWU const_hkObjInt(R15), R13
	CBZ  R13, cfplain
	ADD  R13, R1, R13
	MOVBU (R13), R13
	CMP  $const_hkTagElements, R13
	BEQ  cfplain
	CMP  $const_hkTagArrayDict, R13
	BEQ  cfplain
	CMP  $const_hkTagPrimitive, R13
	BEQ  cfplain
	CMP  $const_hkTagFuncCell, R13
	BNE  cfdone
cfplain:
	ORR  $const_hkChainLink, R14, R14
	MOVW R14, const_hkObjFlags(R15)
	CMP  R6, R8
	BEQ  cfindex
	MOVWU const_hkObjProto(R15), R6
	CBNZ R6, cflink
	CBNZ R8, cfdone
	MOVD ZR, R13
	B    cfarm
cfindex:
	// R13: the entry's index in the holder, its direct block first and then its extension cells.
	MOVWU const_hkCellSize(R3), R15
	MOVD $const_hkDirectProps, R5
	CMP  $const_hkObjTotal, R15
	BEQ  cfdirect
	MOVD $const_hkFnDirect, R5
	CMP  $const_hkFnObjTotal, R15
	BEQ  cfdirect
	SUB  $const_hkEntriesStart, R15, R15
	MOVD $const_hkPropEntry, R5
	UDIV R5, R15, R5
cfdirect:
	SUB  R3, R10, R13
	SUB  $const_hkEntriesStart, R13, R13
	MOVD $const_hkPropEntry, R14
	UDIV R14, R13, R13
	CMP  R5, R13
	BLO  cfarm
	MOVWU const_hkObjNext(R3), R15
cfcell:
	CBZ  R15, cfdone
	ADD  R15, R1, R15
	SUB  R15, R10, R13
	SUB  $const_hkExtEntries, R13, R13
	UDIV R14, R13, R13
	CMP  $const_hkExtProps, R13
	BLO  cfext
	ADD  $const_hkExtProps, R5, R5
	MOVWU const_hkExtNext(R15), R15
	B    cfcell
cfext:
	ADD  R5, R13, R13
cfarm:
	// A deep way for a holder, an absent one for none, keyed by the ways' key, under the epoch.
	MOVD const_hkScratch1(R1), R14
	ADD  R14, R1, R14
	ORRW $const_hkICAbsentH, R13, R6
	CBZ  R8, cfkind
	EORW $((const_hkICAbsent^const_hkICDeep)<<const_hkICKindS), R6, R6
cfkind:
	MOVWU const_hkSweepMirror(R1), R15
	ADD  R15, R1, R15
	MOVWU const_hkChainEpoch(R15), R15
	ICGUARD(R14, R15, R5, R13, cfguard)
	MOVWU const_hkWayKey(R1), R15
	MOVWU const_hkScratch3(R1), R13
	CMPW R13, R15
	BEQ  cfm
	MEGAFILL(R14, R15, R12, R6, R8, R5, R13, R16, cfm)
	ICFILL(R14, R15, R6, R8, R5, cf0, cf1, cf2)
cfdone:
	CBZ  R8, absent
	MOVWU 4(R10), R13
	TST  $const_hkPropAccessor, R13
	BNE  getter
	B    data
absent:
	MOVD ZR, R13
	TBNZ $const_hkKeyHasBit, R9, hasanswer
	SLOTA
	MOVD $const_hkKindUndef, R13
	MOVD R13, (R10)
	MOVD ZR, 8(R10)
	JMP  (R17)
number:
	TBNZ $const_hkKeyHasBit, R9, has
	UCVTFWD R13, F0
	SLOTA
	MOVD ZR, (R10)
	FMOVD F0, 8(R10)
	JMP  (R17)
has:
	MOVD $1, R13
hasanswer:
	TBNZ $const_hkKeyOutBit, R9, hasout
	SLOTA
	MOVD $const_hkKindBool, R14
	STP  (R14, R13), (R10)
	JMP  (R17)
hasout:
	MOVD const_hkStackSP(R1), R10
	ADD  R10, R1, R10
	ADD  $const_hkFrameHeader, R10, R10
	MOVD $const_hkKindBool, R14
	STP  (R14, R13), (R10)
	JMP  (R17)
getter:
	B    ·handGetterCall(SB)
handoff:
	HANDOFF

// handCall: R[a] = R[b+1](...R[b+2 .. b+2+c]) with this R[b], as the per-function call stub does it
// (codegen's emitCallStub), from the caller's window: a JavaScript function with code in the native
// function table, direct-callable and of the running realm, gets a frame pushed past the top one, its
// parameters, undefined for the missing ones, a zeroed window past them, its call record (the caller
// and the site's resume, R17, with dst a: R14, the record's word1), this (a sloppy callee's undefined or null this the global
// object) and the function, and is entered at its code with HdrCurrent, the window and the constant
// pool its own. Its return stub comes back to R17 with the result in the out slot. A sloppy callee
// with a primitive this, a stack that cannot take the frame, and every other callee hand off. R15 is
// the arena offset of the call site's cache of its callee (0: none), which a direct callee of the
// running realm fills.
TEXT ·handCall(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $16, R9, R3
	AND  $0xFFFF, R3, R3
	ADD  R3<<4, R0, R3
	MOVD 16(R3), R7
	CMP  $const_hkKindFunction, R7
	BNE  handoff
	// The function object's flags carry the flat id of a JavaScript function; a function whose id
	// they do not name takes it from its FuncCell.
	MOVWU 24(R3), R4
	ADD  R4, R1, R4
	MOVWU const_hkObjFlags(R4), R5
	LSRW $const_hkFuncIDShift, R5, R5
	CBZW R5, fcell
	SUBW $1, R5, R5
fnid:
	MOVWU const_hkFnTab+4(R1), R7
	CMP  R7, R5
	BHS  handoff
	MOVWU const_hkFnTab(R1), R6
	ADD  R1, R6, R6
	ADD  R5<<const_hkFnTabShift, R6, R6
	MOVD (R6), R7
	CBZ  R7, handoff
	MOVWU const_hkFnTabFlags(R6), R10
	MOVD $const_hkFnNoDirect, R7
	TST  R7, R10
	BNE  nodirect
	MOVBU const_hkFnTabFlags+1(R6), R7
	MOVBU const_hkRealm(R1), R11
	CMP  R11, R7
	BNE  xrealm
	CBNZ R15, learn
this:
	TBNZ $0, R10, thisraw
	MOVD (R3), R7
	CMP  $const_hkKindObject, R7
	BEQ  thisraw
	CMP  $const_hkKindFunction, R7
	BEQ  thisraw
	CMP  $const_hkKindUndef, R7
	BEQ  thisglob
	CMP  $const_hkKindNull, R7
	BNE  xhandoff
thisglob:
	MOVD $const_hkKindObject, R12
	MOVD const_hkGlobalVal(R1), R13
	B    push
thisraw:
	LDP  (R3), (R12, R13)
push:
	// A callee with neither an arguments register (bit 3) nor a rest parameter (bit 7) goes straight
	// to its frame.
	TBNZ $3, R10, special
	TBZ  $7, R10, frame
special:
	MOVD $const_hkFnArgsObj, R7
	AND  R7, R10, R7
	CMP  $const_hkFnArgsObj, R7
	BEQ  argsobj
	// A rest parameter's array of the arguments past the parameters (holey with any), bumped here,
	// before the frame, as restFromSlice builds it: written to its register once the frame is.
	TBZ  $7, R10, frame
	LSR  $32, R9, R4
	AND  $0xFFFF, R4, R4
	MOVWU const_hkFnTabParams(R6), R7
	SUBS R7, R4, R8
	CSEL LT, ZR, R8, R8
	CMP  $const_hkNewArrayMax, R8
	BHI  xhandoff
	LSL  $4, R8, R11
	ADD  $const_hkElemCellBase, R11, R11
rebump:
	MOVD const_hkHeapNext(R1), R15
	ADD  $const_hkExoObjTotal, R15, R16
	ADD  R11, R16, R4
	MOVD const_hkHeapLimit(R1), R7
	CMP  R7, R4
	BHI  refill
	MOVD R4, const_hkHeapNext(R1)
	ADD  R15, R1, R4
	MOVD $const_hkExoObjHeader, R7
	MOVD R7, (R4)
	STP  (ZR, ZR), 8(R4)
	MOVD ZR, 24(R4)
	MOVD ZR, const_hkEntriesStart(R4)
	MOVWU const_hkArrayProto(R1), R7
	MOVW R7, const_hkObjProto(R4)
	MOVW R16, const_hkObjInt(R4)
	ADD  R16, R1, R4
	MOVD $const_hkTagElements, R7
	CBZ  R8, rhdr
	ORR  $(const_hkElemFmtHoley<<24), R7, R7
rhdr:
	ORR  R11<<32, R7, R7
	MOVD R7, (R4)
	ORR  R8<<32, R8, R7
	MOVD R7, 8(R4)
	MOVD ZR, 16(R4)
	ADD  $24, R4, R4
	MOVWU const_hkFnTabParams(R6), R7
	ADD  R7<<4, R3, R7
	ADD  $32, R7, R7
rcopy:
	CBZ  R8, frame
	LDP.P 16(R7), (R11, R15)
	STP.P (R11, R15), 16(R4)
	SUB  $1, R8, R8
	B    rcopy
frame:
	MOVD const_hkStackSP(R1), R8
	MOVWU const_hkFnTabFrame(R6), R7
	ADD  R8, R7, R7
	MOVD const_hkStackLimit(R1), R11
	CMP  R11, R7
	BHI  xhandoff
	// No way back from here: the frame, as mem.PushFrame writes it.
	MOVD R7, const_hkStackSP(R1)
	// A callee with a call entry (codegen's CallEntry) has the entry write the rest of its frame.
	MOVD const_hkFnTabCall(R6), R7
	CBZ  R7, generic
	JMP  (R7)
generic:
	ADD  R8, R1, R11
	MOVW R8, (R11)
	MOVWU const_hkFnTabFrame(R6), R7
	SUB  $const_hkFrameHeader, R7, R7
	LSR  $4, R7, R7
	MOVW R7, 4(R11)
	ADD  $const_hkFrameHeader, R11, R11
	// The supplied arguments, up to the parameters.
	ADD  $32, R3, R15
	LSR  $32, R9, R4
	AND  $0xFFFF, R4, R4
	MOVWU const_hkFnTabParams(R6), R7
	CMP  R4, R7
	CSEL HI, R4, R7, R10
	MOVD R11, R7
	CBZ  R10, missing
args:
	LDP.P 16(R15), (R9, R17)
	STP.P (R9, R17), 16(R7)
	SUB  $1, R10, R10
	CBNZ R10, args
missing:
	MOVWU const_hkFnTabParams(R6), R10
	SUBS R4, R10, R10
	BLE  zero
	MOVD $const_hkKindUndef, R9
undef:
	STP.P (R9, ZR), 16(R7)
	SUB  $1, R10, R10
	CBNZ R10, undef
zero:
	MOVWU const_hkFnTabFlags(R6), R10
	TBNZ $1, R10, meta
	// R7 is past the parameters: R10 the bytes from there to the zero count's end.
	MOVWU const_hkFnTabZero(R6), R9
	ADD  R9, R11, R9
	SUBS R7, R9, R10
	BLE  meta
	// Four slots a step, then the last three again, which covers the one to three left; fewer
	// than four in all, one at a time.
	SUBS $64, R10, R10
	BLT  zslots
zloop:
	STP  (ZR, ZR), (R7)
	STP  (ZR, ZR), 16(R7)
	STP  (ZR, ZR), 32(R7)
	STP  (ZR, ZR), 48(R7)
	ADD  $64, R7, R7
	SUBS $64, R10, R10
	BGE  zloop
	ADD  R10, R7, R7
	STP  (ZR, ZR), 16(R7)
	STP  (ZR, ZR), 32(R7)
	STP  (ZR, ZR), 48(R7)
	B    meta
zslots:
	ADDS $64, R10, R10
zslot:
	STP.P (ZR, ZR), 16(R7)
	SUBS $16, R10, R10
	BNE  zslot
meta:
	// The record (caller frame and function, the site's resume and dst), this, the function.
	MOVWU const_hkFnTabMeta(R6), R10
	ADD  R10, R11, R10
	MOVD const_hkCurrent(R1), R9
	STP  (R9, R14), (R10)
	STP  (R12, R13), 16(R10)
	LDP  16(R3), (R9, R17)
	STP  (R9, R17), 32(R10)
	// An arguments.length-only callee's arguments register holds the count; a rest parameter's
	// register its array, bumped last, so the cursor less its two cells; an arguments object's, the
	// cursor less its cells.
	MOVWU const_hkFnTabFlags(R6), R10
	TBNZ $3, R10, specialreg
	TBZ  $7, R10, enter
specialreg:
	MOVD $const_hkFnArgsObj, R7
	AND  R7, R10, R7
	CMP  $const_hkFnArgsObj, R7
	BEQ  argsreg
	TBNZ $7, R10, rest
	TBZ  $3, R10, enter
	LSR  $16, R10, R10
	ADD  R10<<4, R11, R10
	SCVTFD R4, F0
	MOVD ZR, (R10)
	FMOVD F0, 8(R10)
	B    enter
rest:
	MOVWU const_hkFnTabParams(R6), R7
	SUBS R7, R4, R7
	CSEL LT, ZR, R7, R7
	LSL  $4, R7, R7
	ADD  $(const_hkExoObjTotal+const_hkElemCellBase), R7, R7
	MOVD const_hkHeapNext(R1), R15
	SUB  R7, R15, R15
	LSR  $16, R10, R10
	ADD  R10<<4, R11, R10
	MOVD $const_hkKindObject, R7
	STP  (R7, R15), (R10)
enter:
	ORR  R5<<32, R8, R9
	MOVD R9, const_hkCurrent(R1)
	MOVD R11, R0
	MOVWU const_hkFnTabConsts(R6), R2
	ADD  R1, R2, R2
	MOVD (R6), R9
	JMP  (R9)
nodirect:
	B    ·handAsyncCall(SB)
learn:
	// hand_amd64.s's, R15 the cache.
	MOVD $·handSiteMiss(SB), R7
	MOVD const_hkFnTabSite(R6), R11
	CMP  R7, R11
	BEQ  this
	LSR  $32, R9, R7
	AND  $0xFFFF, R7, R7
	MOVWU const_hkFnTabParams(R6), R11
	CMP  R11, R7
	BLO  this
	ADDW $1, R5, R7
	MOVW R7, (R1)(R15)
	B    this
fcell:
	MOVWU const_hkObjInt(R4), R4
	ADD  R4, R1, R4
	MOVBU (R4), R7
	CMP  $const_hkTagFuncCell, R7
	BNE  bound
	MOVWU const_hkFuncKind(R4), R7
	CMP  $const_hkFuncKindJS, R7
	BNE  host
	MOVWU const_hkFuncTarget(R4), R5
	B    fnid
argsreg:
	MOVD const_hkHeapNext(R1), R15
	SUB  $(const_hkObjTotal+const_hkArgsTotal), R15, R15
	TBZ  $0, R10, argsat
	SUB  $const_hkAccTotal, R15, R15
argsat:
	LSR  $16, R10, R10
	ADD  R10<<4, R11, R10
	MOVD $const_hkKindObject, R7
	STP  (R7, R15), (R10)
	B    enter
argsobj:
	// An unmapped arguments object of at most hkArgsMax arguments, as buildArgsObject makes it: an
	// object of the realm's Object.prototype holding length, the arguments, @@iterator and callee
	// (a strict callee's %ThrowTypeError% accessor, a sloppy one's function), with its brand cell and
	// a strict callee's accessor cell after it, bumped before the frame. R4: the count, R7 the realm's
	// table, R16 the object, R11 its entries.
	LSR  $32, R9, R4
	AND  $0xFFFF, R4, R4
	CMP  $const_hkArgsMax, R4
	BHI  xhandoff
	MOVWU const_hkRealmProtos(R1), R7
	CBZ  R7, xhandoff
	ADD  R7, R1, R7
	MOVWU const_hkArgsValues(R7), R8
	CBZ  R8, xhandoff
rebump2:
	MOVD const_hkHeapNext(R1), R15
	ADD  $(const_hkObjTotal+const_hkArgsTotal), R15, R16
	TBZ  $0, R10, asized
	MOVWU const_hkArgsThrower(R7), R8
	CBZ  R8, xhandoff
	ADD  $const_hkAccTotal, R16, R16
asized:
	MOVD const_hkHeapLimit(R1), R8
	CMP  R8, R16
	BHI  refill2
	MOVD R16, const_hkHeapNext(R1)
	ADD  R15, R1, R16
	MOVD $const_hkObjHeader, R8
	MOVD R8, (R16)
	STP  (ZR, ZR), 8(R16)
	MOVD ZR, 24(R16)
	ADD  $const_hkEntriesStart, R16, R11
	MOVD $const_hkDirectProps, R8
azero:
	MOVD ZR, (R11)
	ADD  $const_hkPropEntry, R11, R11
	SUB  $1, R8, R8
	CBNZ R8, azero
	ADD  $3, R4, R8
	MOVW R8, const_hkObjCount(R16)
	CBZ  R4, aproto
	MOVD $const_hkHasIndexed, R8
	MOVW R8, const_hkObjFlags(R16)
aproto:
	MOVWU const_hkObjectProto(R1), R8
	MOVW R8, const_hkObjProto(R16)
	ADD  $const_hkObjTotal, R15, R8
	MOVW R8, const_hkObjInt(R16)
	ADD  R8, R1, R11
	MOVD $const_hkArgsHeader, R8
	MOVD R8, (R11)
	MOVD ZR, 8(R11)
	ADD  $const_hkEntriesStart, R16, R11
	MOVWU const_hkLengthKey(R1), R8
	MOVD $(const_hkWCAttrs<<32), R16
	ORR  R16, R8, R8
	MOVD R8, (R11)
	SCVTFD R4, F0
	FMOVD F0, R8
	STP  (ZR, R8), 8(R11)
	ADD  $const_hkPropEntry, R11, R11
	ADD  $32, R3, R15
	ADD  $const_hkArgsIdx, R7, R16
aargs:
	CBZ  R4, aiter
	MOVWU.P 4(R16), R8
	MOVD $(const_hkDataAttrs<<32), R10
	ORR  R10, R8, R8
	MOVD R8, (R11)
	LDP.P 16(R15), (R8, R10)
	STP  (R8, R10), 8(R11)
	ADD  $const_hkPropEntry, R11, R11
	SUB  $1, R4, R4
	B    aargs
aiter:
	MOVWU const_hkArgsIter(R7), R8
	MOVD $(const_hkWCAttrs<<32), R10
	ORR  R10, R8, R8
	MOVD R8, (R11)
	MOVWU const_hkArgsValues(R7), R8
	MOVD $const_hkKindFunction, R10
	STP  (R10, R8), 8(R11)
	ADD  $const_hkPropEntry, R11, R11
	MOVWU const_hkArgsCallee(R7), R8
	MOVWU const_hkFnTabFlags(R6), R10
	TBNZ $0, R10, apoison
	MOVD $(const_hkWCAttrs<<32), R10
	ORR  R10, R8, R8
	MOVD R8, (R11)
	LDP  16(R3), (R8, R10)
	STP  (R8, R10), 8(R11)
	B    frame
apoison:
	MOVD $(const_hkPropAccessor<<32), R10
	ORR  R10, R8, R8
	MOVD R8, (R11)
	MOVD const_hkHeapNext(R1), R8
	SUB  $const_hkAccTotal, R8, R8
	STP  (ZR, R8), 8(R11)
	ADD  R8, R1, R11
	MOVD $const_hkAccHeader, R10
	MOVD R10, (R11)
	MOVWU const_hkArgsThrower(R7), R8
	MOVD $const_hkKindFunction, R10
	STP  (R10, R8), 8(R11)
	STP  (R10, R8), 24(R11)
	B    frame
bound:
	// A bound function calls its target with its bound this and its bound arguments before the call's
	// (handCallJS, which makes a host target's call in Go in place); one of Function.prototype.call
	// (uncurryThis) with no bound arguments calls its bound this with the first argument for this, as
	// callBound does (handCallThis). R4: the bound cell, R13 its arguments' elements, R12 their count.
	CMP  $const_hkTagBound, R7
	BNE  handoff
	MOVWU const_hkBoundArgs(R4), R5
	CBZ  R5, handoff
	ADD  R5, R1, R13
	MOVBU (R13), R6
	CMP  $const_hkTagElements, R6
	BNE  handoff
	MOVWU const_hkElemLength(R13), R12
	MOVWU const_hkBoundThis(R4), R5
	ADD  R5, R1, R5
	LDP  const_hkBody(R5), (R10, R11)
	MOVWU const_hkBoundTarget(R4), R5
	ADD  R5, R1, R6
	MOVWU const_hkObjInt(R6), R6
	CBZ  R6, handoff
	ADD  R6, R1, R6
	MOVBU (R6), R7
	CMP  $const_hkTagFuncCell, R7
	BNE  handoff
	MOVWU const_hkFuncKind(R6), R7
	CMP  $const_hkFuncKindHost, R7
	BNE  boundjs
	// A promise resolving function (a realm's resolve or reject target): handResolveFn.
	MOVWU const_hkFuncFlags(R6), R7
	TST  $(const_hkFuncPromiseResolve|const_hkFuncPromiseReject), R7
	BEQ  boundhost
	B    ·handResolveFn(SB)
boundhost:
	CBNZ R12, boundjs
	MOVWU const_hkFuncFlags(R6), R7
	LSR  $const_hkNativeShift, R7, R7
	CMP  $(const_hkHandFuncCall+1), R7
	BNE  bjs
	B    ·handCallThis(SB)
boundjs:
	CBZ  R12, bjs
	// The bound arguments, then the call's, copied past the out slot, the stack's free space, from R8:
	// at most hkNewArrayMax, of 16-byte slots. R14: the call's count, R15 the total, R16 the copy's end.
	MOVBU const_hkElemFmt(R13), R7
	MOVD $const_hkElemStride8, R8
	TST  R8, R7
	BNE  handoff
	LSR  $32, R9, R14
	AND  $0xFFFF, R14, R14
	ADD  R12, R14, R15
	CMP  $const_hkNewArrayMax, R15
	BHI  handoff
	MOVD const_hkStackSP(R1), R8
	ADD  $(const_hkFrameHeader+64), R8, R8
	ADD  R15<<4, R8, R7
	MOVD const_hkStackLimit(R1), R16
	CMP  R16, R7
	BHI  handoff
	ADD  R1, R8, R8
	MOVD R8, R16
	ADD  $const_hkElemSlots, R13, R7
bcopy:
	CBZ  R12, ccall
	LDP.P 16(R7), (R6, R13)
	STP.P (R6, R13), 16(R16)
	SUB  $1, R12, R12
	B    bcopy
ccall:
	ADD  $32, R3, R7
ccopy:
	CBZ  R14, cdone
	LDP.P 16(R7), (R6, R13)
	STP.P (R6, R13), 16(R16)
	SUB  $1, R14, R14
	B    ccopy
cdone:
	SUB  $32, R8, R3
	MOVD $(0xFFFF<<32), R7
	BIC  R7, R9, R9
	ORR  R15<<32, R9, R9
bjs:
	MOVD $const_hkKindFunction, R7
	STP  (R7, R5), const_hkScratch2(R1)
	STP  (R10, R11), const_hkScratch0(R1)
	B    ·handCallJS(SB)
xrealm:
	// A callee of another realm, R7 its realm and R11 the running one, both numbered: entered in its
	// realm (10.2.1), the realm table's entry of the running realm taking the header's realm words and
	// the callee's realm's giving them, so that its this and the births of its arguments are its
	// realm's. A handoff past the switch switches back (xhandoff); the record's RealmReturnBit, with the
	// caller's realm in bits 48-55, has the callee's return stub switch back.
	CMP  $0xFF, R7
	BEQ  handoff
	CMP  $0xFF, R11
	BEQ  handoff
	MOVD R11, R15
	MOVWU const_hkRealmTab(R1), R12
	CBZW R12, handoff
	ADD  R12, R1, R12
	ADD  $const_hkBody, R12, R12
	ADD  R7<<const_hkRealmTabShift, R12, R13
	MOVD const_hkRealmTabValid(R13), R8
	CBZ  R8, handoff
	ADD  R11<<const_hkRealmTabShift, R12, R12
	REALMSWAP(R12, R13)
	MOVB R7, const_hkRealm(R1)
	ORR  R15<<48, R14, R14
	ORR  $(1<<63), R14, R14
	B    this
refill:
	REFILL(rebump)
	B    xhandoff
refill2:
	REFILL(rebump2)
xhandoff:
	TBZ  $63, R14, handoff
	LSR  $48, R14, R7
	AND  $0xFF, R7, R7
	MOVBU const_hkRealm(R1), R11
	MOVWU const_hkRealmTab(R1), R12
	ADD  R12, R1, R12
	ADD  $const_hkBody, R12, R12
	ADD  R7<<const_hkRealmTabShift, R12, R13
	ADD  R11<<const_hkRealmTabShift, R12, R12
	REALMSWAP(R12, R13)
	MOVB R7, const_hkRealm(R1)
	B    handoff
host:
	// A host function whose flags name a builtin kernel: the kernel finishes the call. A generated
	// one, which leaves the scratch words alone, returns to handNativeLand, the site's return kept in
	// hkScratch2 and the function cell and the operands where handGoCall reads them.
	CMP  $const_hkFuncKindHost, R7
	BNE  handoff
	MOVWU const_hkFuncFlags(R4), R16
	LSR  $const_hkNativeShift, R16, R7
	CBZ  R7, hostexit
	SUB  $1, R7, R7
	CMP  $const_hkHandGenNext, R7
	BEQ  gennext
	MOVD const_hkJitCore(R1), R16
	MOVD (R16)(R7<<3), R16
	CMP  $const_hkNumHand, R7
	BLO  hostkernel
	SUB  R1, R4, R7
	MOVD R7, const_hkScratch0(R1)
	MOVD R9, const_hkScratch1(R1)
	MOVD R17, const_hkScratch2(R1)
	MOVD $·handNativeLand(SB), R17
hostkernel:
	JMP  (R16)
gennext:
	SUB  R1, R4, R7
	MOVD R7, const_hkScratch0(R1)
	MOVD R9, const_hkScratch1(R1)
	B    ·handGenNextHost(SB)
hostexit:
	SUB  R1, R4, R7
	MOVD R7, const_hkScratch0(R1)
	MOVD R9, const_hkScratch1(R1)
	MOVD const_hkGoCall(R1), R16
	JMP  (R16)
handoff:
	HANDOFF

// handDefineProp: R[a].name = R[c] as CreateDataProperty, name const b (or, keyComputed, handSetIndex's
// OpDefineIndex, slot b's interned name or symbol), for a plain, extensible object with no scope or
// typed-array flags (defineOwnProp): with no entry of the name, its append, the entry {name, writable |
// enumerable | configurable, value} at the count, in the direct block or the extension cell it falls in
// (one born and linked at the chain's end when the count opens it), and the count one more; with an
// unboxed entry of those attributes, the value written over its own, the shape kept. A direct-block
// write takes a young or remembered object (mem.Barrier), one past the direct block a young one (whose
// extension cells are young too). An object with a hash index (past hkAppendMax entries) is asked for
// the name there, and an appended entry put in it as phPut puts it, at its probe's first empty bucket,
// unless that would load the index past 3/4 (a rehash). The append that makes the index, and
// everything else, hands off.
TEXT ·handDefineProp(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVD (R10), R13
	CMP  $const_hkKindObject, R13
	BNE  handoff
	MOVWU 8(R10), R3
	ADD  R3, R1, R4
	MOVWU const_hkObjInt(R4), R13
	CBNZ R13, handoff
	MOVWU const_hkObjFlags(R4), R13
	MOVD $(const_hkDefineFlags|const_hkChainLink), R14
	TST  R14, R13
	BNE  handoff
	// R10: the hash index's ref, 0 for none.
	MOVWU const_hkObjNext(R4), R13
	MOVD ZR, R10
	CBZ  R13, hashless
	ADD  R13, R1, R13
	MOVWU const_hkExtHash(R13), R10
hashless:
	MOVWU const_hkObjCount(R4), R6
	CBNZ R10, keyed
	CMP  $const_hkAppendMax, R6
	BHS  handoff
keyed:
	// R5: the key, name const b, or slot b's for OpDefineIndex (keyComputed, handSetIndex).
	TBNZ $(48+const_hkKeyComputedBit), R9, slotkey
	LSR  $16, R9, R5
	AND  $0xFFFF, R5, R5
	ADD  R5<<4, R2, R5
	MOVWU 8(R5), R5
	B    key
slotkey:
	MOVWU 8(R11), R5
key:
	SHAPESTEP(R4, R5, R6, R13, R14, R15, R16, R7, const_hkDataAttrs, const_hkDataAttrsHi, const_hkDataEdge, shnone)
	// R8: the direct block's capacity, from the cell's size.
	MOVWU const_hkCellSize(R4), R13
	MOVD $const_hkDirectProps, R8
	CMP  $const_hkObjTotal, R13
	BEQ  scan
	SUB  $const_hkEntriesStart, R13, R13
	MOVD $const_hkPropEntry, R8
	UDIV R8, R13, R8
scan:
	// No entry of the name: R11 the block's cell, R7 its entry, R15 the next word, R14 the block's
	// entries, R16 the entries left. A hashless shaped object needs no scan when its shape has the
	// name's transition: only an append of a name a shape lacks makes an edge from it (docs/45).
	CBNZ R10, hprobe
	MOVWU const_hkObjShape(R4), R13
	CBZ  R13, scanned
	MOVD const_hkScratch2(R1), R13
	CBNZ R13, place
scanned:
	MOVD R4, R11
	ADD  $const_hkEntriesStart, R4, R7
	MOVD $const_hkObjNext, R15
	MOVD R6, R16
	MOVD R8, R13
	CBZ  R16, place
block:
	CMP  R13, R16
	CSEL LO, R16, R13, R14
	SUB  R14, R16, R16
entry:
	MOVWU (R7), R13
	CMP  R5, R13
	BEQ  found
	ADD  $const_hkPropEntry, R7, R7
	SUBS $1, R14, R14
	BNE  entry
	CBZ  R16, place
	MOVWU (R11)(R15), R11
	CBZ  R11, handoff
	ADD  R11, R1, R11
	ADD  $const_hkExtEntries, R11, R7
	MOVD $const_hkExtProps, R13
	MOVD $const_hkExtNext, R15
	B    block
found:
	// The name's entry R7, in the cell R11.
	MOVWU 4(R7), R13
	CMP  $const_hkDataAttrs, R13
	BNE  handoff
	MOVD const_hkPropValue(R7), R13
	CMP  $const_hkKindBox, R13
	BEQ  handoff
	CMP  R4, R11
	BNE  foundext
	REMEMBER(R3, R13, R11, handoff)
	B    over
foundext:
	MOVBU const_hkGCFlags(R4), R13
	TBNZ $const_hkOldBit, R13, handoff
over:
	LDP  (R12), (R13, R14)
	STP  (R13, R14), const_hkPropValue(R7)
	JMP  (R17)
place:
	// R7: where the entry goes.
	CMP  R8, R6
	BHS  ext
	REMEMBER(R3, R13, R11, handoff)
direct:
	MOVD R4, R11
	MOVD $const_hkPropEntry, R13
	MADD R13, R4, R6, R7
	ADD  $const_hkEntriesStart, R7, R7
	B    write
ext:
	// The entry's extension cell: block (count-capacity)/ExtProps of the chain, slot the rest.
	MOVBU const_hkGCFlags(R4), R13
	TBNZ $const_hkOldBit, R13, handoff
	SUB  R8, R6, R13
	LSR  $3, R13, R14
	AND  $7, R13, R16
	MOVD R4, R11
	MOVD $const_hkObjNext, R15
hop:
	MOVWU (R11)(R15), R13
	CBNZ R13, linked
	// The chain ends here: only a new block's first slot opens a cell.
	CBNZ R14, handoff
	CBNZ R16, handoff
rebump:
	MOVD const_hkHeapNext(R1), R13
	ADD  $const_hkExtTotal, R13, R7
	MOVD const_hkHeapLimit(R1), R12
	CMP  R12, R7
	BHI  refill
	MOVD R7, const_hkHeapNext(R1)
	ADD  R13, R1, R7
	MOVD $const_hkExtHeader, R12
	MOVD R12, (R7)
	ADD  $8, R7, R7
	MOVD $(const_hkExtTotal/8-1), R12
zero:
	MOVD.P ZR, 8(R7)
	SUB  $1, R12, R12
	CBNZ R12, zero
	MOVW R13, (R11)(R15)
	// R12 again the value's slot.
	LSR  $32, R9, R12
	AND  $0xFFFF, R12, R12
	ADD  R12<<4, R0, R12
linked:
	ADD  R13, R1, R11
	MOVD $const_hkExtNext, R15
	SUBS $1, R14, R14
	BPL  hop
	MOVD $const_hkPropEntry, R13
	MADD R13, R11, R16, R7
	ADD  $const_hkExtEntries, R7, R7
write:
	MOVW R5, (R7)
	MOVD $const_hkDataAttrs, R14
	MOVW R14, 4(R7)
	LDP  (R12), (R13, R14)
	STP  (R13, R14), const_hkPropValue(R7)
	ADD  $1, R6, R6
	MOVW R6, const_hkObjCount(R4)
	MOVWU const_hkScratch2(R1), R13
	MOVW R13, const_hkObjShape(R4)
	CBNZ R10, hput
	JMP  (R17)
hprobe:
	// The name absent from the index, which has room: R13 the index, R14 its mask, R15 the bucket.
	ADD  R10, R1, R13
	MOVWU const_hkPHUsed(R13), R14
	ADD  $1, R14, R14
	LSL  $2, R14, R14
	MOVWU const_hkPHCap(R13), R16
	ADD  R16<<1, R16, R15
	CMP  R15, R14
	BHS  handoff
	SUB  $1, R16, R14
	MOVW $const_hkPHMul, R15
	MULW R15, R5, R15
	AND  R14, R15, R15
hbucket:
	MOVD $const_hkPHBucket, R16
	MADD R16, R13, R15, R16
	MOVWU const_hkPHBuckets(R16), R7
	CBZ  R7, place
	CMP  R5, R7
	BEQ  hfound
	ADD  $1, R15, R15
	AND  R14, R15, R15
	B    hbucket
hfound:
	MOVWU (const_hkPHBuckets+4)(R16), R11
	ADD  R11, R1, R11
	MOVWU (const_hkPHBuckets+8)(R16), R7
	ADD  R11, R7, R7
	ADD  $const_hkBody, R7, R7
	MOVWU (R7), R13
	CMP  R5, R13
	BNE  handoff
	B    found
hput:
	// The entry R7 of the cell R11 into the probe's first empty bucket.
	ADD  R10, R1, R13
	MOVWU const_hkPHCap(R13), R14
	SUB  $1, R14, R14
	MOVW $const_hkPHMul, R15
	MULW R15, R5, R15
	AND  R14, R15, R15
hslot:
	MOVD $const_hkPHBucket, R16
	MADD R16, R13, R15, R16
	MOVWU const_hkPHBuckets(R16), R6
	CBZ  R6, hfree
	ADD  $1, R15, R15
	AND  R14, R15, R15
	B    hslot
hfree:
	MOVW R5, const_hkPHBuckets(R16)
	SUB  R1, R11, R6
	MOVW R6, (const_hkPHBuckets+4)(R16)
	SUB  R11, R7, R6
	SUB  $const_hkBody, R6, R6
	MOVW R6, (const_hkPHBuckets+8)(R16)
	MOVWU const_hkPHUsed(R13), R6
	ADD  $1, R6, R6
	MOVW R6, const_hkPHUsed(R13)
	JMP  (R17)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handGetGlobal: R[a] = the global name const b, through the module's global box cache, whose cell
// R15 holds: an entry of the live generation names the binding's box, whose value it reads, or an
// accessor's cell, whose getter handGetterCall calls with this the global object (an undefined getter
// answers undefined), or for a realm whose global forwards its reads, the {kind, payload} it reads,
// the forward object reading as the global. A stale entry and the TDZ sentinel hand off, and the step
// recaches (maybeCacheGlobal).
TEXT ·handGetGlobal(SB), NOSPLIT|NOFRAME, $0-0
	ADD  R15, R1, R15
	LSR  $16, R9, R13
	AND  $0xFFFF, R13, R13
	ADD  R13<<3, R15, R13
	MOVWU const_hkGCacheSeen(R13), R14
	AND  $const_hkGCacheDataMask, R14, R11
	MOVWU const_hkGCacheGen(R15), R12
	CMP  R12, R11
	BNE  accessor
	MOVWU const_hkGCacheBox(R13), R13
	ADD  R13, R1, R13
	MOVD const_hkBody(R13), R14
	CMP  $const_hkKindMissing, R14
	BEQ  handoff
	LDP  const_hkBody(R13), (R14, R12)
	SLOTA
	STP  (R14, R12), (R10)
	JMP  (R17)
accessor:
	ORR  $const_hkGCacheAccessor, R12, R12
	CMP  R12, R14
	BNE  forward
	MOVWU const_hkGCacheBox(R13), R4
	ADD  R4, R1, R11
	MOVD const_hkAccGetter(R11), R12
	CMP  $const_hkKindUndef, R12
	BEQ  undef
	ORR  $(1<<const_hkOpsGlobal), R9, R9
	B    ·handGetterCall(SB)
undef:
	SLOTA
	MOVD $const_hkKindUndef, R14
	STP  (R14, ZR), (R10)
	JMP  (R17)
forward:
	ORR  $const_hkGCacheWritable, R12, R12
	CMP  R12, R14
	BNE  handoff
	MOVWU const_hkGCacheBox(R13), R13
	ADD  R13, R1, R13
	LDP  const_hkBody(R13), (R14, R12)
	CMP  $const_hkKindMissing, R14
	BEQ  handoff
	CMP  $const_hkKindObject, R14
	BNE  fstore
	MOVWU const_hkGCacheForward(R15), R11
	CMP  R11, R12
	BNE  fstore
	MOVD const_hkGlobalVal(R1), R12
fstore:
	SLOTA
	STP  (R14, R12), (R10)
	JMP  (R17)
handoff:
	HANDOFF

// handSetGlobal: the global name const a = R[b], an assignment, through the module's global box
// cache, whose cell R15 holds: an entry of the live generation with the writable bit names a writable
// data binding's box, which takes the value in place (a reference only into a young box). A stale or
// non-writable entry, and a lexical binding's box still in its dead zone, hand off.
TEXT ·handSetGlobal(SB), NOSPLIT|NOFRAME, $0-0
	ADD  R15, R1, R15
	AND  $0xFFFF, R9, R13
	ADD  R13<<3, R15, R13
	MOVWU const_hkGCacheGen(R15), R12
	ORR  $const_hkGCacheWritable, R12, R12
	MOVWU const_hkGCacheSeen(R13), R14
	CMP  R12, R14
	BNE  handoff
	MOVWU const_hkGCacheBox(R13), R13
	ADD  R13, R1, R14
	MOVD const_hkBody(R14), R12
	CMP  $const_hkKindMissing, R12
	BEQ  handoff
	LSR  $16, R9, R11
	AND  $0xFFFF, R11, R11
	ADD  R11<<4, R0, R11
	STOREBOX

// handNewObject: R[a] = a new empty plain object of direct capacity b (value.PlainCap), bumped from
// the allocation buffer: its header, the header words and each direct entry's name and flags zeroed
// (what a reader looks at before an append writes the rest), its prototype Object.prototype. A full
// buffer hands off.
TEXT ·handNewObject(SB), NOSPLIT|NOFRAME, $0-0
	SLOTA
	UBFX $16, R9, $16, R12
	MOVD $const_hkPropEntry, R16
	MUL  R16, R12, R16
	ADD  $const_hkEntriesStart, R16, R16
rebump:
	MOVD const_hkHeapNext(R1), R13
	ADD  R16, R13, R14
	MOVD const_hkHeapLimit(R1), R15
	CMP  R15, R14
	BHI  refill
	MOVD R14, const_hkHeapNext(R1)
	ADD  R13, R1, R14
	LSL  $32, R16, R15
	ORR  $const_hkTagObject, R15, R15
	MOVD R15, (R14)
	STP  (ZR, ZR), 8(R14)
	MOVD ZR, 24(R14)
	ADD  $const_hkEntriesStart, R14, R11
zero:
	MOVD ZR, (R11)
	ADD  $const_hkPropEntry, R11, R11
	SUB  $1, R12, R12
	CBNZ R12, zero
	MOVWU const_hkObjectProto(R1), R15
	MOVW R15, const_hkObjProto(R14)
	MOVD $const_hkKindObject, R15
	STP  (R15, R13), (R10)
	JMP  (R17)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handGetLength: handGetProp for the name "length" (KeyLength), the template having probed a plain
// receiver's own entry: an array's length, a typed array's as handPropWalk's typed level answers it
// (the view, its kind prototype and %TypedArray%.prototype unshadowed, over a fixed-length buffer, 0
// when it is detached) and a flat string's known to be ASCII, its byte count. Anything else is
// handGetProp's, with the registers it is called with.
TEXT ·handGetLength(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $16, R9, R11
	AND  $0xFFFF, R11, R11
	ADD  R11<<4, R0, R11
	MOVD (R11), R14
	CMP  $const_hkKindObject, R14
	BNE  string
	MOVWU 8(R11), R3
	ADD  R3, R1, R3
	MOVWU const_hkObjInt(R3), R6
	CBZ  R6, generic
	ADD  R6, R1, R6
	MOVBU (R6), R13
	CMP  $const_hkTagElements, R13
	BEQ  array
	CMP  $const_hkTagTypedArray, R13
	BEQ  typed
	CMP  $const_hkTagArrayDict, R13
	BNE  generic
array:
	MOVWU const_hkElemLength(R6), R13
	B    number
typed:
	MOVWU const_hkObjFlags(R3), R5
	TST  $const_hkTAShadowed, R5
	BNE  generic
	MOVWU const_hkObjProto(R3), R13
	CBZ  R13, generic
	ADD  R13, R1, R13
	MOVWU const_hkObjFlags(R13), R14
	AND  $(const_hkTAKindProto|const_hkTAShadowed), R14, R14
	CMP  $const_hkTAKindProto, R14
	BNE  generic
	// Up the kind prototypes (a subclass's, Buffer.prototype) to %TypedArray%.prototype.
chain:
	MOVWU const_hkObjProto(R13), R13
	CBZ  R13, generic
	ADD  R13, R1, R13
	MOVWU const_hkObjFlags(R13), R14
	AND  $(const_hkTAProto|const_hkTAKindProto|const_hkTAShadowed), R14, R14
	CMP  $const_hkTAKindProto, R14
	BEQ  chain
	CMP  $const_hkTAProto, R14
	BNE  generic
	MOVWU const_hkTAFlags(R6), R13
	TBNZ $0, R13, generic
	MOVWU const_hkTABuffer(R6), R13
	ADD  R13, R1, R13
	MOVWU const_hkObjInt(R13), R13
	ADD  R13, R1, R13
	MOVWU const_hkABFlags(R13), R14
	MOVD ZR, R13
	TST  $const_hkABDetached, R14
	BNE  number
	TST  $const_hkABNotFixed, R14
	BNE  generic
	MOVWU const_hkTALen(R6), R13
number:
	UCVTFWD R13, F0
	SLOTA
	MOVD ZR, (R10)
	FMOVD F0, 8(R10)
	JMP  (R17)
string:
	CMP  $const_hkKindString, R14
	BNE  generic
	MOVWU 8(R11), R3
	ADD  R3, R1, R3
	MOVBU (R3), R14
	CMP  $const_hkTagString, R14
	BNE  generic
	MOVHU const_hkStrAux(R3), R5
	AND  $const_hkAsciiMask, R5, R5
	CMP  $const_hkAsciiYes, R5
	BNE  generic
	MOVWU const_hkBody(R3), R13
	B    number
generic:
	B    ·handGetProp(SB)

// handGetIndex: R[a] = R[b][R[c]], as the bytecode tier's opGetIndex reads it. A Number key that is
// an index: an array's element (a 16-byte slot as it is, an 8-byte one as the Number its format holds),
// undefined past its length or at a hole while no prototype holds an indexed property
// (mem.HdrIdxFreeProto), a typed array's element as a Number, undefined past its length or on a detached
// buffer, an ASCII string's character from the one-character table, an arguments object's index
// below DirectProps-1 from the entry its birth made, and a plain object's property its canonical
// string names, while no prototype holds an indexed property. A symbol key or an interned string
// key reads as a property ([[Get]], handPropWalk, whose exotic levels hand a canonical numeric one off);
// a private symbol hands off. An element
// descriptor, a sparse array, a BigInt or Float16 view, a view over a resizable or shared buffer, a
// string not known to be ASCII and every other case hand off.
TEXT ·handGetIndex(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	TBNZ $48, R9, has
	MOVD (R11), R13
	MOVD (R12), R14
	CMP  $const_hkKindString, R13
	BEQ  string
	CMP  $const_hkKindObject, R13
	BEQ  object
	CMP  $const_hkKindFunction, R13
	BNE  handoff
object:
	MOVWU 8(R11), R4
	CBZ  R14, number
	CMP  $const_hkKindSymbol, R14
	BEQ  symbol
	CMP  $const_hkKindString, R14
	BNE  handoff
	// A name, flat: its interned cell (the key's own, or the intern table's), a property read unless
	// it is a canonical numeric string.
	MOVWU 8(R12), R12
	ADD  R12, R1, R13
	MOVBU (R13), R15
	CMP  $const_hkTagString, R15
	BEQ  flatkey
	CMP  $const_hkTagConsString, R15
	BNE  handoff
	MOVWU const_hkConsRight(R13), R15
	CBNZ R15, handoff
	MOVWU const_hkConsLeft(R13), R12
	ADD  R12, R1, R13
	MOVBU (R13), R15
	CMP  $const_hkTagString, R15
	BNE  handoff
flatkey:
	MOVHU const_hkStrAux(R13), R15
	TST  $const_hkStrInterned, R15
	BEQ  intern
canon:
	// A canonical numeric string walks uncached: an exotic level hands it off (handPropWalk's numeric).
	TST  $const_hkStrCanonNumeric, R15
	BNE  named
	// R5: the name's selector, KeyLength for "length", KeyTail for one that may be a lazy function's
	// tail key (6 or 9 bytes from 'c', 'a' or 'p').
	MOVD ZR, R5
	MOVWU const_hkLengthKey(R1), R15
	CMP  R15, R12
	BNE  ktail
	MOVD $(const_hkKeyLength|const_hkKeyMeta), R5
	B    keyed
ktail:
	MOVWU const_hkBody(R13), R15
	CMP  $4, R15
	BEQ  ktmeta
	CMP  $6, R15
	BEQ  ktfirst
	CMP  $9, R15
	BNE  keyed
ktfirst:
	MOVBU const_hkStrBytes(R13), R15
	CMP  $99, R15
	BEQ  ktset
	CMP  $97, R15
	BEQ  ktset
	CMP  $112, R15
	BNE  keyed
ktset:
	ORR  $const_hkKeyTail, R5, R5
	B    keyed
ktmeta:
	MOVWU const_hkNameKey(R1), R15
	CMP  R15, R12
	BNE  keyed
	ORR  $const_hkKeyMeta, R5, R5
keyed:
	// The keyed inline cache (mem.HdrKeyedIC): the key's entry R6 (an IC entry's base, index R16), a
	// plain receiver's own entry at either own index answering at once, the walk taking it as a named
	// site's (mem.HdrScratch1, the entry's base); an entry another key holds is claimed cold.
	MOVWU const_hkKeyedIC(R1), R15
	CBNZ R15, kentry
	ORR  $const_hkKeyComputed, R5, R13
	B    walk
kentry:
	MOVD $const_hkPHMul, R16
	MULW R12, R16, R16
	LSRW $const_hkKeyedShift, R16, R16
	MOVD $const_hkICEntry, R6
	MUL  R16, R6, R6
	ADD  R15, R6, R6
	ADD  R6, R1, R6
	ADD  R15, R1, R14
	ADD  $const_hkKeyedKeys, R14, R14
	MOVWU (R14)(R16<<2), R13
	CMP  R12, R13
	BEQ  kprobe
	MOVW R12, (R14)(R16<<2)
	ADD  $const_hkBody, R6, R13
	ICEMPTY(R13, R14)
	B    kwalk
kprobe:
	ADD  R4, R1, R3
	// A plain receiver's or a function's (handGetProp's fnrecv).
	MOVWU const_hkObjInt(R3), R13
	CBZ  R13, kplain
	ADD  R13, R1, R13
	MOVBU (R13), R13
	CMP  $const_hkTagFuncCell, R13
	BNE  kwalk
kplain:
	// The index's entry, in the direct block while its offset is below the block's size (the cell's
	// size past the entries' start: a plain cell's capacity is its own).
	MOVWU const_hkCellSize(R3), R14
	SUB  $const_hkEntriesStart, R14, R14
	MOVD $const_hkPropEntry, R7
	MOVWU const_hkICIndex(R6), R13
	MUL  R7, R13, R13
	CMP  R14, R13
	BHS  kext
	ADD  R3, R13, R10
	ADD  $const_hkEntriesStart, R10, R10
	MOVWU (R10), R13
	CMP  R12, R13
	BEQ  kown
	B    kwalk
kext:
	// An index past the direct block, below the count: the entry in the extension cell it falls in,
	// R13 its offset past the direct block's end (handGetProp's ownext).
	SUB  R14, R13, R13
	MOVWU const_hkICIndex(R6), R10
	MOVWU const_hkObjCount(R3), R14
	CMP  R14, R10
	BHS  kwalk
	MOVWU const_hkObjNext(R3), R14
kcell:
	CBZ  R14, kwalk
	ADD  R14, R1, R14
	CMP  $(const_hkExtProps*const_hkPropEntry), R13
	BLO  kxentry
	SUB  $(const_hkExtProps*const_hkPropEntry), R13, R13
	MOVWU const_hkExtNext(R14), R14
	B    kcell
kxentry:
	ADD  R14, R13, R10
	ADD  $const_hkExtEntries, R10, R10
	MOVWU (R10), R13
	CMP  R12, R13
	BNE  kwalk
kown:
	MOVWU 4(R10), R13
	TST  $(const_hkPropAccessor|const_hkPropHidden), R13
	BNE  kwalk
	ADD  $const_hkPropValue, R10, R13
	MOVD (R13), R14
	CMP  $const_hkKindBox, R14
	BNE  kload
	MOVWU 8(R13), R13
	ADD  R13, R1, R13
	ADD  $const_hkBody, R13, R13
kload:
	MOVD (R13), R14
	CMP  $const_hkKindMissing, R14
	BEQ  handoff
	LDP  (R13), (R14, R15)
	SLOTA
	STP  (R14, R15), (R10)
	JMP  (R17)
kwalk:
	MOVD $const_hkICEntry, R13
	MADD R13, R15, R16, R13
	MOVD R13, const_hkScratch1(R1)
	AND  $0xFFFFFFFF, R9, R9
	ORR  R16<<32, R9, R9
	ORR  R5<<48, R9, R9
	MOVD ZR, R7
	B    ·handPropWalk(SB)
named:
	MOVD $(const_hkKeyComputed|const_hkKeyTail), R13
	MOVWU const_hkNameKey(R1), R15
	CMP  R15, R12
	BEQ  nmeta
	MOVWU const_hkLengthKey(R1), R15
	CMP  R15, R12
	BNE  walk
	ORR  $const_hkKeyLength, R13, R13
nmeta:
	ORR  $const_hkKeyMeta, R13, R13
walk:
	// Slots a and b kept: the receiver is a getter's this.
	AND  $0xFFFFFFFF, R9, R9
	ORR  R13<<48, R9, R9
	MOVD ZR, R7
	B    ·handPropWalk(SB)
intern:
	// The intern table (mem.HdrInternHash) probed as internHashLookup does: the FNV-1a hash of the
	// bytes, then each bucket's hash and the name it holds. A name it lacks is no object's property
	// name: the walk finds nothing, unless the name could be a canonical numeric string (it starts
	// with a digit, '-', 'I' or 'N'), which hands off. R5: the index, R8 the hash, R15 the bucket.
	MOVWU const_hkInternHash(R1), R5
	CBZ  R5, handoff
	ADD  R5, R1, R5
	MOVWU const_hkBody(R13), R6
	ADD  $const_hkStrBytes, R13, R7
	MOVD $const_hkFNVBasis, R8
	MOVD $const_hkFNVPrime, R10
ihash:
	CBZ  R6, iprobe
	MOVBU.P 1(R7), R11
	EORW R11, R8, R8
	MULW R10, R8, R8
	SUB  $1, R6, R6
	B    ihash
iprobe:
	MOVWU const_hkIHCap(R5), R16
	SUB  $1, R16, R14
	AND  R14, R8, R15
ibucket:
	CBZ  R16, iabsent
	ADD  R15<<3, R5, R3
	MOVWU (const_hkIHBuckets+4)(R3), R6
	CBZ  R6, iabsent
	MOVWU const_hkIHBuckets(R3), R7
	CMP  R8, R7
	BNE  inext
	// The bucket's name against the key: lengths, then bytes.
	ADD  R6, R1, R3
	MOVWU const_hkBody(R3), R7
	MOVWU const_hkBody(R13), R10
	CMP  R10, R7
	BNE  inext
	ADD  $const_hkStrBytes, R3, R3
	ADD  $const_hkStrBytes, R13, R10
icmp:
	CBZ  R7, ifound
	MOVBU.P 1(R3), R11
	MOVBU.P 1(R10), R14
	CMP  R14, R11
	BNE  imiss
	SUB  $1, R7, R7
	B    icmp
imiss:
	MOVWU const_hkIHCap(R5), R14
	SUB  $1, R14, R14
inext:
	ADD  $1, R15, R15
	AND  R14, R15, R15
	SUB  $1, R16, R16
	B    ibucket
ifound:
	MOVD R6, R12
	TBNZ $63, R9, named
	ADD  R12, R1, R13
	MOVHU const_hkStrAux(R13), R15
	B    canon
iabsent:
	TBNZ $63, R9, nabsent
	MOVWU const_hkBody(R13), R6
	CBZ  R6, named
	MOVBU const_hkStrBytes(R13), R6
	SUB  $48, R6, R7
	CMP  $10, R7
	BLO  handoff
	CMP  $45, R6
	BEQ  handoff
	CMP  $73, R6
	BEQ  handoff
	CMP  $78, R6
	BEQ  handoff
	B    named
symbol:
	// A private symbol's element is a hidden own one (privateSymGet).
	MOVWU 8(R12), R12
	ADD  R12, R1, R13
	MOVHU const_hkStrAux(R13), R15
	TST  $const_hkSymPrivate, R15
	BNE  private
	MOVD $const_hkKeySymbol, R5
	B    keyed
private:
	B    ·handPrivSymGet(SB)
number:
	// R14: the index, from a Number that is one.
	FMOVD 8(R12), F0
	FCVTZSD F0, R14
	SCVTFD R14, F1
	FCMPD F1, F0
	BNE  handoff
	TBNZ $63, R14, handoff
	MOVD $0xFFFFFFFF, R15
	CMP  R15, R14
	BHS  handoff
	ADD  R4, R1, R3
	MOVWU const_hkObjInt(R3), R13
	CBZ  R13, plain
	ADD  R13, R1, R13
	MOVBU (R13), R15
	CMP  $const_hkTagTypedArray, R15
	BEQ  typed
	CMP  $const_hkTagArguments, R15
	BEQ  args
	CMP  $const_hkTagElements, R15
	BNE  handoff
	MOVWU const_hkElemLength(R13), R15
	CMP  R15, R14
	BHS  absent
	MOVWU const_hkElemCap(R13), R15
	CMP  R15, R14
	BHS  handoff
	MOVBU const_hkElemFmt(R13), R15
	MOVD $const_hkElemStride8, R12
	TST  R12, R15
	BNE  stride8
	ADD  R14<<4, R13, R13
	MOVD const_hkElemSlots(R13), R12
	CMP  $const_hkKindMissing, R12
	BEQ  absent
	CMP  $const_hkKindElemDesc, R12
	BEQ  handoff
	CMP  $const_hkKindSmi, R12
	BEQ  handoff
	ADD  $const_hkElemSlots, R13, R13
	LDP  (R13), (R12, R14)
	STP  (R12, R14), (R10)
	JMP  (R17)
stride8:
	ADD  R14<<3, R13, R13
	MOVD const_hkElemSlots8(R13), R12
	TBNZ $1, R15, double
	SXTW R12, R12
	SCVTFD R12, F0
	FMOVD F0, R12
double:
	STP  (ZR, R12), (R10)
	JMP  (R17)
absent:
	// Past the length or at a hole: undefined while neither the array nor its prototype's chain
	// holds an indexed property.
	MOVWU const_hkObjFlags(R3), R15
	TST  $const_hkHasIndexed, R15
	BNE  handoff
	MOVWU const_hkObjProto(R3), R15
	MOVWU const_hkIdxFreeProto(R1), R12
	CMP  R12, R15
	BEQ  undefined
	// Or proved now, as handSetIndex's hole proves it, and named there.
	MOVD R15, R12
chain:
	CBZ  R12, clean
	ADD  R12, R1, R12
	MOVWU const_hkObjFlags(R12), R13
	TST  $const_hkHasIndexed, R13
	BNE  handoff
	MOVWU const_hkObjInt(R12), R13
	CBZ  R13, up
	ADD  R13, R1, R13
	MOVBU (R13), R14
	CMP  $const_hkTagElements, R14
	BNE  handoff
	MOVWU const_hkElemLength(R13), R14
	CBNZ R14, handoff
up:
	MOVWU const_hkObjProto(R12), R12
	B    chain
clean:
	MOVD R15, const_hkIdxFreeProto(R1)
undefined:
	MOVD $const_hkKindUndef, R12
	STP  (R12, ZR), (R10)
	JMP  (R17)
typed:
	// R13: the view's cell, R14 the index. Its buffer: detached reads undefined; a resizable,
	// shared or external one, or a length-tracking view, hands off.
	MOVWU const_hkTAFlags(R13), R15
	TBNZ $0, R15, handoff
	MOVWU const_hkTABuffer(R13), R15
	ADD  R15, R1, R15
	MOVWU const_hkObjInt(R15), R15
	ADD  R15, R1, R15
	MOVWU const_hkABFlags(R15), R12
	TST  $const_hkABDetached, R12
	BNE  undefined
	TST  $const_hkABNotInline, R12
	BNE  handoff
	MOVWU const_hkTALen(R13), R12
	CMP  R12, R14
	BHS  undefined
	MOVWU const_hkTAOffset(R13), R12
	ADD  $const_hkABData, R15, R15
	ADD  R12, R15, R15
	MOVWU const_hkTAKind(R13), R12
	CMP  $const_hkTAUint8, R12
	BEQ  u8
	CMP  $const_hkTAInt8, R12
	BEQ  i8
	CMP  $const_hkTAUint8Clamped, R12
	BEQ  u8
	CMP  $const_hkTAInt16, R12
	BEQ  i16
	CMP  $const_hkTAUint16, R12
	BEQ  u16
	CMP  $const_hkTAInt32, R12
	BEQ  i32
	CMP  $const_hkTAUint32, R12
	BEQ  u32
	CMP  $const_hkTAFloat32, R12
	BEQ  f32
	CMP  $const_hkTAFloat64, R12
	BNE  handoff
	MOVD (R15)(R14<<3), R12
	B    store
f32:
	ADD  R14<<2, R15, R15
	FMOVS (R15), F0
	FCVTSD F0, F0
	FMOVD F0, R12
	B    store
u8:
	MOVBU (R15)(R14), R12
	B    int
i8:
	MOVB (R15)(R14), R12
	B    int
u16:
	ADD  R14<<1, R15, R15
	MOVHU (R15), R12
	B    int
i16:
	ADD  R14<<1, R15, R15
	MOVH (R15), R12
	B    int
u32:
	MOVWU (R15)(R14<<2), R12
	B    int
i32:
	MOVW (R15)(R14<<2), R12
int:
	SCVTFD R12, F0
	FMOVD F0, R12
store:
	STP  (ZR, R12), (R10)
	JMP  (R17)
string:
	// An ASCII string's character at an index below its length, from the one-character table.
	CBNZ R14, handoff
	FMOVD 8(R12), F0
	FCVTZSD F0, R14
	SCVTFD R14, F1
	FCMPD F1, F0
	BNE  handoff
	TBNZ $63, R14, handoff
	MOVWU 8(R11), R13
	ADD  R13, R1, R13
	MOVBU (R13), R15
	CMP  $const_hkTagString, R15
	BNE  handoff
	MOVWU const_hkBody(R13), R15
	CMP  R15, R14
	BHS  past
	MOVHU const_hkStrAux(R13), R15
	AND  $const_hkAsciiMask, R15, R15
	CMP  $const_hkAsciiYes, R15
	BNE  handoff
	ADD  $const_hkStrBytes, R13, R13
	MOVBU (R13)(R14), R14
	MOVWU const_hkCharTable(R1), R13
	CBZ  R13, handoff
	ADD  R13, R1, R13
	ADD  R14<<2, R13, R13
	MOVWU const_hkBody(R13), R13
	CBZ  R13, handoff
	MOVD $const_hkKindString, R12
	STP  (R12, R13), (R10)
	JMP  (R17)
past:
	// At or past its length in bytes, which no string has fewer of than code units: undefined while
	// %String.prototype%, a String of "", and its chain hold no indexed property.
	MOVWU const_hkRealmProtos(R1), R12
	CBZ  R12, handoff
	ADD  R12, R1, R12
	MOVWU const_hkRealmStringProto(R12), R12
	CBZ  R12, handoff
	ADD  R12, R1, R12
	MOVWU const_hkObjFlags(R12), R13
	TST  $const_hkHasIndexed, R13
	BNE  handoff
	MOVWU const_hkObjProto(R12), R15
	MOVWU const_hkIdxFreeProto(R1), R12
	CMP  R12, R15
	BEQ  undefined
	MOVD R15, R12
	B    chain
args:
	// An arguments object's index i: the entry its birth put at i+1 (buildArgsObject), in the direct
	// block, while that entry is still named i and data, a mapped one's value through its box.
	CMP  $(const_hkDirectProps-1), R14
	BHS  handoff
	ADD  $1, R14, R15
	MOVWU const_hkObjCount(R3), R13
	CMP  R13, R15
	BHS  handoff
	MOVD $const_hkPropEntry, R13
	MADD R13, R3, R15, R13
	ADD  $const_hkEntriesStart, R13, R13
	MOVWU (R13), R15
	ADD  R15, R1, R15
	MOVWU const_hkBody(R15), R12
	CMP  $1, R12
	BNE  handoff
	MOVBU const_hkStrBytes(R15), R12
	SUB  $48, R12, R12
	CMP  R14, R12
	BNE  handoff
	MOVWU 4(R13), R12
	TST  $(const_hkPropAccessor|const_hkPropHidden), R12
	BNE  handoff
	ADD  $const_hkPropValue, R13, R13
	MOVD (R13), R12
	CMP  $const_hkKindBox, R12
	BNE  argvalue
	MOVWU 8(R13), R13
	ADD  R13, R1, R13
	ADD  $const_hkBody, R13, R13
argvalue:
	LDP  (R13), (R12, R14)
	CMP  $const_hkKindMissing, R12
	BEQ  handoff
	STP  (R12, R14), (R10)
	JMP  (R17)
has:
	// Selector 1 is OpArrayHas: HasProperty of the array R[b] at the Number index R[c], true for an
	// element, false at a hole or past the length while no prototype holds an indexed property (proved
	// as absent proves it); a sparse tail and every other case hand off.
	MOVD (R11), R13
	CMP  $const_hkKindObject, R13
	BNE  handoff
	MOVD (R12), R13
	CBNZ R13, handoff
	FMOVD 8(R12), F0
	FCVTZSD F0, R14
	SCVTFD R14, F1
	FCMPD F1, F0
	BNE  handoff
	TBNZ $63, R14, handoff
	MOVD $0xFFFFFFFF, R15
	CMP  R15, R14
	BHS  handoff
	MOVWU 8(R11), R3
	ADD  R3, R1, R3
	MOVWU const_hkObjInt(R3), R13
	CBZ  R13, handoff
	ADD  R13, R1, R13
	MOVBU (R13), R15
	CMP  $const_hkTagElements, R15
	BNE  handoff
	MOVWU const_hkElemLength(R13), R15
	CMP  R15, R14
	BHS  hgone
	MOVWU const_hkElemCap(R13), R15
	CMP  R15, R14
	BHS  handoff
	MOVBU const_hkElemFmt(R13), R15
	MOVD $const_hkElemStride8, R12
	TST  R12, R15
	BNE  hyes
	ADD  R14<<4, R13, R13
	MOVD const_hkElemSlots(R13), R12
	CMP  $const_hkKindMissing, R12
	BEQ  hgone
hyes:
	MOVD $1, R14
	B    hset
hgone:
	MOVWU const_hkObjFlags(R3), R15
	TST  $const_hkHasIndexed, R15
	BNE  handoff
	MOVWU const_hkObjProto(R3), R15
	MOVWU const_hkIdxFreeProto(R1), R12
	CMP  R12, R15
	BEQ  hno
	MOVD R15, R12
hchain:
	CBZ  R12, hclean
	ADD  R12, R1, R12
	MOVWU const_hkObjFlags(R12), R13
	TST  $const_hkHasIndexed, R13
	BNE  handoff
	MOVWU const_hkObjInt(R12), R13
	CBZ  R13, hup
	ADD  R13, R1, R13
	MOVBU (R13), R14
	CMP  $const_hkTagElements, R14
	BNE  handoff
	MOVWU const_hkElemLength(R13), R14
	CBNZ R14, handoff
hup:
	MOVWU const_hkObjProto(R12), R12
	B    hchain
hclean:
	MOVD R15, const_hkIdxFreeProto(R1)
hno:
	MOVD ZR, R14
hset:
	MOVD $const_hkKindBool, R12
	STP  (R12, R14), (R10)
	JMP  (R17)
plain:
	// A plain object's index is a name, the canonical string of R14: read as a property, its interned
	// cell found as a string key's is (bit 63 of R9 marking the search), while no prototype holds an
	// indexed property whose element would answer first, proved as absent proves it. A name the intern
	// table lacks is no object's property: undefined.
	MOVWU const_hkObjProto(R3), R15
	MOVWU const_hkIdxFreeProto(R1), R12
	CMP  R12, R15
	BEQ  digits
	MOVD R15, R12
pchain:
	CBZ  R12, pclean
	ADD  R12, R1, R12
	MOVWU const_hkObjFlags(R12), R13
	TST  $const_hkHasIndexed, R13
	BNE  handoff
	MOVWU const_hkObjInt(R12), R13
	CBZ  R13, pup
	ADD  R13, R1, R13
	MOVBU (R13), R6
	CMP  $const_hkTagElements, R6
	BNE  handoff
	MOVWU const_hkElemLength(R13), R6
	CBNZ R6, handoff
pup:
	MOVWU const_hkObjProto(R12), R12
	B    pchain
pclean:
	MOVD R15, const_hkIdxFreeProto(R1)
digits:
	// The digits of R14 in a string cell at hkScratch0 (R13), R6 of them.
	MOVD $10, R8
	MOVD R14, R7
	MOVD $1, R6
dcount:
	UDIV R8, R7, R7
	CBZ  R7, dput0
	ADD  $1, R6, R6
	B    dcount
dput0:
	ADD  $const_hkScratch0, R1, R13
	MOVW R6, const_hkBody(R13)
	ADD  $const_hkStrBytes, R13, R7
	ADD  R6, R7, R7
	MOVD R14, R15
dput:
	UDIV R8, R15, R16
	MSUB R8, R15, R16, R11
	ADD  $48, R11, R11
	MOVB.W R11, -1(R7)
	MOVD R16, R15
	CBNZ R15, dput
	ORR  $0x8000000000000000, R9, R9
	B    intern
nabsent:
	AND  $0xFFFF, R9, R10
	ADD  R10<<4, R0, R10
	MOVD $const_hkKindUndef, R12
	STP  (R12, ZR), (R10)
	JMP  (R17)
handoff:
	HANDOFF

// handSetIndex: R[a][R[b]] = R[c] for an array (its internal cell an elements cell, the object no
// protector watches) and a Number that is an index below its length and capacity holding an element,
// as setArrayElem does: a 16-byte slot written as is (a value other than a Number marking the format
// holey, a reference only into a young cell, mem.Barrier), a double cell's 8-byte slot a Number's f64;
// or one at the length, appended (handAppend). A hole takes a new element, of an extensible array with
// no named index entry and, for [[Set]], a prototype chain that holds no indexed property: the one
// mem.HdrIdxFreeProto names, or one proved now as chainHasIndexed proves it (an object with an indexed
// entry or with an internal cell other than an empty elements cell counts), then named there.
// Selector 1 is OpDefineIndex's CreateDataPropertyOrThrow: of an array's element, its hole asking
// nothing of the chain, or of an interned name's or a symbol's property (handDefineProp). An element
// descriptor, an int32 cell, an index past the length and every other case hand off.
TEXT ·handSetIndex(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	TBNZ $48, R9, define
	// A symbol key, not a private one, is a property write (handPropSet).
	MOVD (R11), R13
	CMP  $const_hkKindString, R13
	BEQ  name
	CMP  $const_hkKindSymbol, R13
	BNE  element
	MOVWU 8(R11), R5
	ADD  R5, R1, R13
	MOVHU const_hkStrAux(R13), R13
	TST  $const_hkSymPrivate, R13
	BNE  private
	MOVD $const_hkKeySymbol, R7
	B    sset
private:
	B    ·handPrivSymSet(SB)
name:
	// So is an interned name, as handSetProp writes a name const, unless it is a canonical numeric string
	// (an index, whose append the bytecode tier marks): "length" and "return" (any 6-byte name starting
	// with 'r'), whose appends it watches too, are written but never appended (KeyNoAppend). A name of 6
	// or 9 bytes from 'c', 'a' or 'p' may be a lazy function's tail key (KeyTail).
	MOVWU 8(R11), R5
	ADD  R5, R1, R13
	MOVBU (R13), R14
	CMP  $const_hkTagString, R14
	BNE  internkey
	MOVHU const_hkStrAux(R13), R14
	TST  $const_hkStrInterned, R14
	BEQ  internkey
	TST  $const_hkStrCanonNumeric, R14
	BNE  handoff
	MOVD ZR, R7
	MOVWU const_hkBody(R13), R15
	MOVBU const_hkStrBytes(R13), R6
	MOVWU const_hkLengthKey(R1), R14
	CMP  R14, R5
	BEQ  slength
	CMP  $4, R15
	BEQ  four
	CMP  $6, R15
	BEQ  six
	CMP  $9, R15
	BNE  sset
	B    stail
four:
	MOVWU const_hkNameKey(R1), R14
	CMP  R14, R5
	BNE  sset
	ORR  $const_hkKeyMeta, R7, R7
	B    sset
slength:
	ORR  $const_hkKeyMeta, R7, R7
	B    noappend
six:
	CMP  $114, R6
	BEQ  noappend
stail:
	CMP  $99, R6
	BEQ  tail
	CMP  $97, R6
	BEQ  tail
	CMP  $112, R6
	BNE  sset
tail:
	ORR  $const_hkKeyTail, R7, R7
	B    sset
noappend:
	ORR  $const_hkKeyNoAppend, R7, R7
	B    sset
internkey:
	MOVD $·handSetIndex(SB), R3
	B    ·handInternKey(SB)
sset:
	// The keyed inline cache (handGetIndex's): the key's entry R16, claimed cold when another key holds
	// it, taken as a named site's (mem.HdrScratch1, the entry's base).
	MOVWU const_hkKeyedIC(R1), R15
	CBNZ R15, sentry
	ORR  $const_hkKeyComputed, R7, R7
	AND  $0xFFFFFFFFFFFF, R9, R9
	ORR  R7<<48, R9, R9
	B    ·handPropSet(SB)
sentry:
	MOVD $const_hkPHMul, R16
	MULW R5, R16, R16
	LSRW $const_hkKeyedShift, R16, R16
	ADD  R15, R1, R14
	ADD  $const_hkKeyedKeys, R14, R14
	MOVWU (R14)(R16<<2), R13
	CMP  R5, R13
	BEQ  sheld
	MOVW R5, (R14)(R16<<2)
	MOVD $const_hkICEntry, R13
	MUL  R16, R13, R13
	ADD  R15, R13, R13
	ADD  R13, R1, R13
	ADD  $const_hkBody, R13, R13
	ICEMPTY(R13, R14)
sheld:
	MOVD $const_hkICEntry, R13
	MADD R13, R15, R16, R13
	MOVD R13, const_hkScratch1(R1)
	MOVD $0x0000FFFF0000FFFF, R13
	AND  R13, R9, R9
	ORR  R16<<16, R9, R9
	ORR  R7<<48, R9, R9
	B    ·handPropSet(SB)
define:
	// OpDefineIndex of an interned name or a symbol, neither an index nor a key the bytecode tier
	// watches (KeyNoAppend's), is CreateDataProperty's append of handDefineProp, the key from slot b.
	MOVD (R11), R13
	CMP  $const_hkKindSymbol, R13
	BEQ  dsym
	CMP  $const_hkKindString, R13
	BNE  element
	MOVWU 8(R11), R5
	ADD  R5, R1, R13
	MOVBU (R13), R14
	CMP  $const_hkTagString, R14
	BNE  handoff
	MOVHU const_hkStrAux(R13), R14
	TST  $const_hkStrInterned, R14
	BEQ  handoff
	TST  $const_hkStrCanonNumeric, R14
	BNE  handoff
	MOVWU const_hkLengthKey(R1), R14
	CMP  R14, R5
	BEQ  handoff
	MOVWU const_hkBody(R13), R15
	MOVBU const_hkStrBytes(R13), R6
	CMP  $6, R15
	BNE  dkey
	CMP  $114, R6
	BEQ  handoff
	B    dkey
dsym:
	MOVWU 8(R11), R5
	ADD  R5, R1, R13
	MOVHU const_hkStrAux(R13), R13
	TST  $const_hkSymPrivate, R13
	BNE  handoff
dkey:
	AND  $0xFFFFFFFFFFFF, R9, R9
	ORR  $(const_hkKeyComputed<<48), R9, R9
	B    ·handDefineProp(SB)
element:
	MOVD (R10), R13
	CMP  $const_hkKindObject, R13
	BNE  handoff
	MOVD (R11), R13
	CBNZ R13, handoff
	MOVWU 8(R10), R13
	ADD  R13, R1, R13
	MOVWU const_hkObjFlags(R13), R14
	MOVD $const_hkSetFlags, R15
	TST  R15, R14
	BNE  handoff
	MOVWU const_hkObjInt(R13), R3
	CBZ  R3, handoff
	ADD  R3, R1, R13
	MOVBU (R13), R14
	CMP  $const_hkTagElements, R14
	BNE  typed
	FMOVD 8(R11), F0
	FCVTZSD F0, R14
	SCVTFD R14, F1
	FCMPD F1, F0
	BNE  handoff
	TBNZ $63, R14, handoff
	MOVWU const_hkElemLength(R13), R15
	CMP  R15, R14
	BEQ  append
	BHI  handoff
	MOVWU const_hkElemCap(R13), R15
	CMP  R15, R14
	BHS  handoff
	MOVBU const_hkElemFmt(R13), R15
	MOVD $const_hkElemStride8, R4
	TST  R4, R15
	BNE  stride8
	ADD  R14<<4, R13, R5
	MOVD const_hkElemSlots(R5), R4
	CMP  $const_hkKindMissing, R4
	BEQ  hole
	CMP  $const_hkKindElemDesc, R4
	BEQ  handoff
present:
	// The value: a Number keeps the format; anything else marks it holey, and a reference goes only
	// into a young cell.
	MOVD (R12), R4
	CBZ  R4, store
	CMP  $const_hkKindNull, R4
	BHI  young
	CMP  $const_hkKindString, R4
	BNE  holey
young:
	ADD  R3, R1, R4
	MOVBU const_hkGCFlags(R4), R4
	TBZ  $const_hkOldBit, R4, holey
	ADD  R3, R1, R4
	MOVBU const_hkGCFlags(R4), R4
	TBZ  $const_hkRememberedBit, R4, handoff
holey:
	ORR  $const_hkElemHoley, R15, R15
	MOVB R15, const_hkElemFmt(R13)
store:
	ADD  $const_hkElemSlots, R5, R5
	LDP  (R12), (R6, R7)
	STP  (R6, R7), (R5)
	JMP  (R17)
stride8:
	TBZ  $1, R15, handoff
	MOVD (R12), R4
	CBNZ R4, handoff
	ADD  R14<<3, R13, R5
	MOVD 8(R12), R6
	MOVD R6, const_hkElemSlots8(R5)
	JMP  (R17)
hole:
	MOVWU 8(R10), R6
	ADD  R6, R1, R6
	MOVWU const_hkObjFlags(R6), R7
	MOVD $(const_hkObjNonExt|const_hkHasIndexed), R8
	TST  R8, R7
	BNE  handoff
	TBNZ $48, R9, present
	MOVWU const_hkObjProto(R6), R6
	MOVWU const_hkIdxFreeProto(R1), R7
	CMP  R7, R6
	BEQ  present
	MOVD R6, R7
chain:
	CBZ  R7, clean
	ADD  R7, R1, R7
	MOVWU const_hkObjFlags(R7), R8
	TST  $const_hkHasIndexed, R8
	BNE  handoff
	MOVWU const_hkObjInt(R7), R8
	CBZ  R8, up
	ADD  R8, R1, R8
	MOVBU (R8), R16
	CMP  $const_hkTagElements, R16
	BNE  handoff
	MOVWU const_hkElemLength(R8), R16
	CBNZ R16, handoff
up:
	MOVWU const_hkObjProto(R7), R7
	B    chain
clean:
	MOVD R6, const_hkIdxFreeProto(R1)
	B    present
	// An element at the length: handAppend, whose answer goes unread.
append:
	MOVWU 8(R10), R4
	LDP  (R12), (R12, R13)
	B    ·handAppend(SB)
typed:
	// A typed array's element, a Number converted for its kind (ToInt32's wrap for the integer kinds,
	// ToUint8Clamp, a narrowed float): an index past the length or a detached buffer writes nothing;
	// a resizable, shared, external or immutable buffer, a length-tracking view, a Float16 or BigInt
	// view, a Number past an int64 and every other value hand off. R13: the view's cell.
	TBNZ $48, R9, handoff
	CMP  $const_hkTagTypedArray, R14
	BNE  handoff
	FMOVD 8(R11), F0
	FCVTZSD F0, R14
	SCVTFD R14, F1
	FCMPD F1, F0
	BNE  handoff
	TBNZ $63, R14, handoff
	MOVD (R12), R15
	CBNZ R15, handoff
	MOVWU const_hkTAFlags(R13), R15
	TBNZ $0, R15, handoff
	MOVWU const_hkTABuffer(R13), R15
	ADD  R15, R1, R15
	MOVWU const_hkObjInt(R15), R15
	ADD  R15, R1, R15
	MOVWU const_hkABFlags(R15), R4
	TST  $const_hkABDetached, R4
	BNE  written
	MOVD $const_hkABNoWrite, R5
	TST  R5, R4
	BNE  handoff
	MOVWU const_hkTALen(R13), R4
	CMP  R4, R14
	BHS  written
	MOVWU const_hkTAOffset(R13), R4
	ADD  $const_hkABData, R15, R15
	ADD  R4, R15, R15
	FMOVD 8(R12), F0
	MOVWU const_hkTAKind(R13), R4
	CMP  $const_hkTAFloat64, R4
	BEQ  f64
	CMP  $const_hkTAFloat32, R4
	BEQ  f32
	CMP  $const_hkTAUint8Clamped, R4
	BEQ  clamped
	CMP  $const_hkTAUint32, R4
	BHI  handoff
	FCVTZSD F0, R5
	MOVD $0x7FFFFFFFFFFFFFFF, R6
	CMP  R6, R5
	BEQ  handoff
	ADD  $1, R6, R6
	CMP  R6, R5
	BEQ  handoff
	CMP  $const_hkTAUint8, R4
	BLS  i8
	CMP  $const_hkTAUint16, R4
	BLS  i16
	MOVW R5, (R15)(R14<<2)
	JMP  (R17)
i16:
	MOVH R5, (R15)(R14<<1)
	JMP  (R17)
i8:
	MOVB R5, (R15)(R14)
	JMP  (R17)
f64:
	FMOVD F0, (R15)(R14<<3)
	JMP  (R17)
f32:
	FCVTDS F0, F1
	FMOVS F1, (R15)(R14<<2)
	JMP  (R17)
clamped:
	MOVD ZR, R5
	FMOVD ZR, F1
	FCMPD F1, F0
	BLE  byte
	MOVD $255, R5
	SCVTFD R5, F1
	FCMPD F1, F0
	BGE  byte
	FRINTND F0, F0
	FCVTZSD F0, R5
byte:
	MOVB R5, (R15)(R14)
written:
	JMP  (R17)
handoff:
	HANDOFF

// handSetProp: R[a].name = R[c], name const b, as [[Set]] does it (the bytecode tier's opSetProp)
// for a plain object or a function, neither a module namespace nor one a protector watches. An own
// writable data property, found through the site's inline cache entry (R15: the entry's base), which a
// direct-block hit fills, or in the direct block, the extension cells or the hash index, is written
// in place. A plain object lacking the key gains it after its last entry, in its direct block or an
// extension cell (a young object's), when no level of its chain has the key as an accessor or a
// read-only property (a proxy, a namespace or a canonical numeric key hands off), it is extensible,
// it has no hash index nor enough entries for one, and the linker allows the key (KeyNoAppend: an
// index-like name, "length", "return"). A reference goes only into a young or remembered cell
// (mem.Barrier). Everything else hands off.
TEXT ·handSetProp(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVW R15, const_hkScratch1(R1)
	LSR  $16, R9, R5
	AND  $0xFFFF, R5, R5
	ADD  R5<<4, R2, R5
	MOVWU 8(R5), R5
	LSR  $48, R9, R13
	TST  $const_hkKeyLength, R13
	BNE  length
walk:
	B    ·handPropSet(SB)
length:
	// "length" (KeyLength) of a genuine array, extensible and unwatched, whose own properties are
	// named by no index and whose length is writable: it shrinks to a uint32 Number no greater than its
	// length, as arrayShrinkTo does. A packed one's capacity is capped there too; in one that may hold
	// anything but numbers, the slots let go become holes, unless one is an element's descriptor (which
	// may stop the truncation). A growth and anything else hands off; a receiver that is no such array
	// takes the ordinary [[Set]]. R6: the elements, R14 the length.
	MOVD (R10), R13
	CMP  $const_hkKindObject, R13
	BNE  walk
	MOVWU 8(R10), R3
	ADD  R3, R1, R4
	MOVWU const_hkObjInt(R4), R6
	CBZ  R6, walk
	ADD  R6, R1, R6
	MOVBU (R6), R13
	CMP  $const_hkTagElements, R13
	BNE  walk
	MOVWU const_hkObjFlags(R4), R13
	MOVD $(const_hkSetFlags|const_hkObjNonExt|const_hkHasIndexed), R14
	TST  R14, R13
	BNE  handoff
	MOVWU const_hkElemFlags(R6), R13
	TST  $const_hkArrayLenRO, R13
	BNE  handoff
	MOVD (R12), R13
	CBNZ R13, handoff
	FMOVD 8(R12), F0
	FCVTZUD F0, R14
	MOVD $0xFFFFFFFF, R15
	CMP  R15, R14
	BHI  handoff
	UCVTFD R14, F1
	FCMPD F0, F1
	BNE  handoff
	MOVWU const_hkElemLength(R6), R15
	CMP  R15, R14
	BHI  handoff
	MOVBU const_hkElemFmt(R6), R13
	TST  $const_hkElemHoley, R13
	BNE  holey
	MOVW R14, const_hkElemLength(R6)
	MOVWU const_hkElemCap(R6), R15
	CMP  R15, R14
	BHS  done
	MOVW R14, const_hkElemCap(R6)
done:
	JMP  (R17)
holey:
	// R15: the end of the slots in use, the length or the capacity if less. R7 walks from the new
	// length to it twice: for an element's descriptor, then making each slot a hole.
	MOVWU const_hkElemCap(R6), R13
	CMP  R13, R15
	BLS  scan0
	MOVD R13, R15
scan0:
	ADD  $const_hkElemSlots, R6, R8
	MOVD R14, R7
scan:
	CMP  R15, R7
	BHS  fill0
	ADD  R7<<4, R8, R13
	MOVD (R13), R13
	CMP  $const_hkKindElemDesc, R13
	BEQ  handoff
	ADD  $1, R7, R7
	B    scan
fill0:
	MOVD R14, R7
	MOVD $const_hkKindMissing, R13
fill:
	CMP  R15, R7
	BHS  cut
	ADD  R7<<4, R8, R3
	STP  (R13, ZR), (R3)
	ADD  $1, R7, R7
	B    fill
cut:
	MOVW R14, const_hkElemLength(R6)
	JMP  (R17)
handoff:
	HANDOFF

// handPropSet is handSetProp's and handSetIndex's [[Set]]: R10 the receiver's slot, R12 the value's,
// R5 the key, the selector in R9's top half (KeyTail, keyComputed, keySymbol, KeyNoAppend) and
// mem.HdrScratch1 the inline cache's cell, the entry's index in b, when the key is a name const or one
// of the keyed inline cache's (no keyComputed). R7 is the level looked up,
// R16 0 for the receiver and the depth up its chain after.
TEXT ·handPropSet(SB), NOSPLIT|NOFRAME, $0-0
	// R3: the object, R4 its cell, R5 the key, R12 the value's slot.
	MOVD (R10), R13
	MOVWU 8(R10), R3
	ADD  R3, R1, R4
	MOVD ZR, R16
	MOVD R3, R7
	// Only an object or a function is a cell: a primitive's payload is no ref to read its flags at.
	CMP  $const_hkKindObject, R13
	BEQ  object
	CMP  $const_hkKindFunction, R13
	BNE  handoff
	MOVWU const_hkObjFlags(R4), R6
	MOVD $const_hkSetFlags, R14
	TST  R14, R6
	BNE  handoff
	MOVWU const_hkObjInt(R4), R13
	CBZ  R13, handoff
	ADD  R13, R1, R13
	MOVBU (R13), R14
	CMP  $const_hkTagFuncCell, R14
	BNE  handoff
	// A lazy function's tail or meta key materializes on the bytecode tier.
	LSR  $48, R9, R14
	TBZ  $1, R14, fnmeta
	MOVWU const_hkFuncFlags(R13), R14
	TST  $const_hkLazyTail, R14
	BNE  handoff
	LSR  $48, R9, R14
fnmeta:
	TBZ  $11, R14, own
	MOVWU const_hkFuncFlags(R13), R14
	TST  $const_hkLazyMeta, R14
	BNE  handoff
	B    own
object:
	MOVWU const_hkObjFlags(R4), R6
	MOVD $const_hkSetFlags, R14
	TST  R14, R6
	BNE  handoff
	// A promise's or a regexp's named properties are an ordinary object's (value.NamedOrdinaryCells):
	// its own entries, with no cached index.
	MOVWU const_hkObjInt(R4), R13
	CBZ  R13, ordinary
	ADD  R13, R1, R13
	MOVBU (R13), R14
	CMP  $64, R14
	BHS  handoff
	MOVD $const_hkNamedOrdinary, R13
	LSR  R14, R13, R13
	TBZ  $0, R13, handoff
	B    own
ordinary:
	LSR  $48, R9, R13
	TBNZ $const_hkKeyComputedBit, R13, own
	MOVWU const_hkScratch1(R1), R6
	ADD  R6, R1, R6
	// A shaped receiver's field way, whose entry the write checks as it would a found one's.
	MOVWU const_hkObjShape(R4), R13
	CBZ  R13, oindex
	ICWAY(R6, R13, R8, R14, oindex, sp1, sp2, sp3, sphit)
	TSTW $const_hkICKindM, R8
	BNE  oindex
	ADD  R8, R4, R6
	SUB  $const_hkPropValue, R6, R6
	MOVD R3, R11
	B    write
oindex:
	// The cached index's entry, while it lies in the cell's direct block.
	MOVWU const_hkICIndex(R6), R6
	MOVD $const_hkPropEntry, R8
	MUL  R8, R6, R6
	MOVWU const_hkCellSize(R4), R8
	SUB  $const_hkEntriesStart, R8, R8
	CMP  R8, R6
	BHS  own
	ADD  R4, R6, R6
	ADD  $const_hkEntriesStart, R6, R6
	MOVWU (R6), R13
	CMP  R5, R13
	BNE  own
	MOVD R3, R11
	B    shapeway
own:
	// The level R7's own entry named R5: R6 its address, R11 its block's cell, to found or miss.
	ADD  R7, R1, R10
	MOVWU const_hkObjNext(R10), R13
	CBZ  R13, ownhashless
	ADD  R13, R1, R13
	MOVWU const_hkExtHash(R13), R13
	CBNZ R13, hash
ownhashless:
	MOVWU const_hkObjCount(R10), R6
	CBZ  R6, miss
	MOVWU const_hkCellSize(R10), R13
	MOVD $const_hkDirectProps, R8
	CMP  $const_hkObjTotal, R13
	BEQ  scan
	MOVD $const_hkFnDirect, R8
	CMP  $const_hkFnObjTotal, R13
	BEQ  scan
	SUB  $const_hkEntriesStart, R13, R13
	MOVD $const_hkPropEntry, R8
	UDIV R8, R13, R8
scan:
	// R10: the block's cell, R13 its entry, R8 its capacity, R6 the entries left, R15 the next word.
	ADD  $const_hkEntriesStart, R10, R13
	MOVD $const_hkObjNext, R15
block:
	CMP  R8, R6
	CSEL LO, R6, R8, R14
	SUB  R14, R6, R6
entry:
	MOVWU (R13), R8
	CMP  R5, R8
	BNE  skip
	MOVWU 4(R13), R8
	TST  $const_hkPropHidden, R8
	BEQ  linear
skip:
	ADD  $const_hkPropEntry, R13, R13
	SUBS $1, R14, R14
	BNE  entry
	CBZ  R6, miss
	MOVWU (R10)(R15), R10
	CBZ  R10, miss
	ADD  R10, R1, R10
	ADD  $const_hkExtEntries, R10, R13
	MOVD $const_hkExtProps, R8
	MOVD $const_hkExtNext, R15
	B    block
linear:
	MOVD R13, R6
	SUB  R1, R10, R11
	B    found
hash:
	// R13: the index's cell; R10 its capacity, R14 the probe, R8 the start.
	ADD  R13, R1, R13
	MOVWU const_hkPHCap(R13), R10
	MOVD $const_hkPHMul, R14
	MULW R5, R14, R8
	MOVD ZR, R14
probe:
	CMP  R10, R14
	BHS  miss
	ADD  R14, R8, R11
	SUB  $1, R10, R6
	AND  R6, R11, R11
	MOVD $const_hkPHBucket, R15
	MADD R15, R13, R11, R15
	ADD  $const_hkPHBuckets, R15, R15
	MOVWU (R15), R11
	CBZ  R11, miss
	CMP  R5, R11
	BNE  bump
	MOVWU 4(R15), R11
	MOVWU 8(R15), R6
	ADD  R11, R6, R6
	ADD  R1, R6, R6
	ADD  $const_hkBody, R6, R6
	MOVWU (R6), R15
	CMP  R5, R15
	BNE  bump
	MOVWU 4(R6), R15
	TST  $const_hkPropHidden, R15
	BEQ  found
bump:
	ADD  $1, R14, R14
	B    probe
found:
	CBNZ R16, inherited
	// An own entry: a direct-block hit on a plain object fills the site's inline cache entry.
	LSR  $48, R9, R13
	TBNZ $const_hkKeyComputedBit, R13, write
	CMP  R3, R11
	BNE  write
	MOVWU const_hkObjInt(R4), R13
	CBNZ R13, write
	SUB  R4, R6, R13
	SUB  $const_hkEntriesStart, R13, R13
	MOVD $const_hkPropEntry, R14
	UDIV R14, R13, R13
	CMP  $const_hkDirectProps, R13
	BHS  shapeway
	MOVWU const_hkScratch1(R1), R14
	ADD  R14, R1, R14
	MOVW R13, const_hkICIndex(R14)
shapeway:
	// A shaped receiver's writable data entry R6 in its direct block, no shared slot, takes a field way:
	// its value's displacement in the cell (the template's write takes it, docs/45, docs/91).
	MOVWU const_hkObjShape(R4), R13
	CBZ  R13, write
	MOVWU 4(R6), R14
	MOVD $const_hkPropNotData, R8
	TST  R8, R14
	BNE  write
	TBZ  $0, R14, write
	MOVD const_hkPropValue(R6), R14
	CMP  $const_hkKindBox, R14
	BEQ  write
	MOVWU const_hkScratch1(R1), R14
	ADD  R14, R1, R14
	SUB  R4, R6, R15
	ADD  $const_hkPropValue, R15, R15
	ICFILL(R14, R13, R15, ZR, R8, sw0, sw1, sw2)
write:
	// R6: the entry, R11 its block's cell.
	MOVWU 4(R6), R13
	MOVD $const_hkPropNotData, R14
	TST  R14, R13
	BNE  handoff
	TBZ  $0, R13, handoff
	ADD  $const_hkPropValue, R6, R6
	MOVD (R6), R13
	CMP  $const_hkKindBox, R13
	BEQ  handoff
	MOVD (R12), R13
	CMP  $const_hkKindNull, R13
	BHI  young
	CMP  $const_hkKindString, R13
	BNE  store
young:
	REMEMBER(R11, R13, R14, handoff)
store:
	LDP  (R12), (R13, R14)
	STP  (R13, R14), (R6)
	JMP  (R17)
inherited:
	// A level's own entry: an accessor or a read-only property hands off, a writable one is shadowed.
	MOVWU 4(R6), R13
	TST  $const_hkPropAccessor, R13
	BNE  handoff
	TBZ  $0, R13, handoff
	B    append
miss:
	CBNZ R16, up
	// The receiver lacks the key: only a plain object or a named-ordinary one gains it, checked up
	// its chain.
	MOVWU const_hkObjInt(R4), R13
	CBZ  R13, gains
	ADD  R13, R1, R13
	MOVBU (R13), R13
	CMP  $64, R13
	BHS  handoff
	MOVD $const_hkNamedOrdinary, R14
	LSR  R13, R14, R14
	TBZ  $0, R14, handoff
gains:
	LSR  $48, R9, R13
	TBNZ $const_hkNoAppendBit, R13, handoff
	TBNZ $const_hkKeySymbolBit, R13, symbol
	ADD  R5, R1, R13
	MOVHU const_hkStrAux(R13), R13
	TST  $const_hkStrCanonNumeric, R13
	BNE  handoff
symbol:
	MOVWU const_hkObjFlags(R4), R13
	MOVD $(const_hkDefineFlags|const_hkChainLink), R14
	TST  R14, R13
	BNE  handoff
	MOVWU const_hkObjNext(R4), R13
	CBZ  R13, apphashless
	ADD  R13, R1, R13
	MOVWU const_hkExtHash(R13), R13
	CBNZ R13, handoff
apphashless:
	MOVD $1, R16
	MOVD R3, R7
	// An absent way (handPropWalk's chain): from the receiver's prototype the key is nowhere while the
	// chain epoch is the guard, so the entry is appended with no walk.
	LSR  $48, R9, R13
	TBNZ $const_hkKeyComputedBit, R13, up
	MOVWU const_hkObjProto(R4), R8
	CBZ  R8, append
	MOVWU const_hkScratch1(R1), R14
	ADD  R14, R1, R14
	ICWAY(R14, R8, R13, R15, up, sa1, sa2, sa3, sahit)
	LSRW $const_hkICKindS, R13, R13
	CMP  $const_hkICAbsent, R13
	BNE  up
	MOVWU const_hkSweepMirror(R1), R13
	ADD  R13, R1, R13
	MOVWU const_hkChainEpoch(R13), R13
	MOVWU const_hkICGuard(R14), R15
	CMP  R13, R15
	BNE  up
	B    append
up:
	ADD  R7, R1, R13
	MOVWU const_hkObjProto(R13), R7
	CBZ  R7, upend
	ADD  $1, R16, R16
	CMP  $64, R16
	BHS  handoff
	ADD  R7, R1, R13
	MOVWU const_hkObjFlags(R13), R14
	TST  $const_hkObjNamespace, R14
	BNE  handoff
	// A lazy function's tail key materializes on the bytecode tier.
	MOVWU const_hkObjInt(R13), R14
	CBZ  R14, own
	ADD  R14, R1, R14
	MOVBU (R14), R15
	CMP  $const_hkTagProxy, R15
	BEQ  handoff
	CMP  $const_hkTagTypedArray, R15
	BEQ  handoff
	CMP  $const_hkTagFuncCell, R15
	BNE  own
	LSR  $48, R9, R15
	TBZ  $1, R15, upmeta
	MOVWU const_hkFuncFlags(R14), R15
	TST  $const_hkLazyTail, R15
	BNE  handoff
	LSR  $48, R9, R15
upmeta:
	TBZ  $11, R15, own
	MOVWU const_hkFuncFlags(R14), R15
	TST  $const_hkLazyMeta, R15
	BNE  handoff
	B    own
upend:
	// The chain ended with no link holding the key: an absent way records it from the
	// receiver's prototype on, marking each link as handPropWalk's chainfill does.
	CMP  $2, R16
	BLO  append
	LSR  $48, R9, R13
	TST  $7, R13
	BNE  append
	MOVWU const_hkSweepMirror(R1), R13
	CBZ  R13, append
	MOVWU const_hkObjProto(R4), R6
	MOVD R6, R8
sflink:
	ADD  R8, R1, R15
	MOVWU const_hkObjFlags(R15), R14
	TST  $const_hkObjNamespace, R14
	BNE  append
	MOVWU const_hkObjInt(R15), R13
	CBZ  R13, splain
	ADD  R13, R1, R13
	MOVBU (R13), R13
	CMP  $const_hkTagElements, R13
	BEQ  splain
	CMP  $const_hkTagArrayDict, R13
	BEQ  splain
	CMP  $const_hkTagPrimitive, R13
	BEQ  splain
	CMP  $const_hkTagFuncCell, R13
	BNE  append
splain:
	ORR  $const_hkChainLink, R14, R14
	MOVW R14, const_hkObjFlags(R15)
	MOVWU const_hkObjProto(R15), R8
	CBNZ R8, sflink
	MOVWU const_hkScratch1(R1), R14
	ADD  R14, R1, R14
	MOVWU const_hkSweepMirror(R1), R15
	ADD  R15, R1, R15
	MOVWU const_hkChainEpoch(R15), R15
	ICGUARD(R14, R15, R13, R8, sfguard)
	MOVD $const_hkICAbsentH, R15
	ICFILL(R14, R6, R15, ZR, R13, sf0, sf1, sf2)
append:
	// R7: where the entry goes, as handDefineProp places it: the direct block while it has room (its
	// capacity, R8, from the cell's size), a young or remembered object; else, a young object's, the
	// extension cell its index falls in, one born and linked when the count opens it. Past hkAppendMax
	// entries (the hash index's threshold) the bytecode tier appends.
	MOVWU const_hkObjCount(R4), R6
	CMP  $const_hkAppendMax, R6
	BHS  handoff
	SHAPESTEP(R4, R5, R6, R13, R14, R15, R16, R7, const_hkDataAttrs, const_hkDataAttrsHi, const_hkDataEdge, handoff)
	MOVWU const_hkCellSize(R4), R13
	MOVD $const_hkDirectProps, R8
	CMP  $const_hkObjTotal, R13
	BEQ  room
	SUB  $const_hkEntriesStart, R13, R13
	MOVD $const_hkPropEntry, R8
	UDIV R8, R13, R8
room:
	CMP  R8, R6
	BHS  ext
	MOVBU const_hkGCFlags(R4), R13
	TBZ  $const_hkOldBit, R13, direct
	TBNZ $const_hkRememberedBit, R13, direct
	SUB  R1, R4, R7
	REMPUSH(R7, R13, R14, handoff)
direct:
	MOVD $const_hkPropEntry, R14
	MADD R14, R4, R6, R7
	ADD  $const_hkEntriesStart, R7, R7
	B    put
ext:
	// Block (count-capacity)/ExtProps of the chain (R14), slot the rest (R16); R11 walks the chain,
	// R15 the offset of the word naming the next cell.
	MOVBU const_hkGCFlags(R4), R13
	TBNZ $const_hkOldBit, R13, handoff
	SUB  R8, R6, R13
	LSR  $3, R13, R14
	AND  $7, R13, R16
	MOVD R4, R11
	MOVD $const_hkObjNext, R15
hop:
	MOVWU (R11)(R15), R13
	CBNZ R13, linked
	// The chain ends here: only a new block's first slot opens a cell.
	CBNZ R14, handoff
	CBNZ R16, handoff
rebump:
	MOVD const_hkHeapNext(R1), R13
	ADD  $const_hkExtTotal, R13, R7
	MOVD const_hkHeapLimit(R1), R10
	CMP  R10, R7
	BHI  refill
	MOVD R7, const_hkHeapNext(R1)
	ADD  R13, R1, R7
	MOVD $const_hkExtHeader, R10
	MOVD R10, (R7)
	ADD  $8, R7, R7
	MOVD $(const_hkExtTotal/8-1), R10
zero:
	MOVD.P ZR, 8(R7)
	SUB  $1, R10, R10
	CBNZ R10, zero
	MOVW R13, (R11)(R15)
linked:
	ADD  R13, R1, R11
	MOVD $const_hkExtNext, R15
	SUBS $1, R14, R14
	BPL  hop
	MOVD $const_hkPropEntry, R13
	MADD R13, R11, R16, R7
	ADD  $const_hkExtEntries, R7, R7
put:
	MOVW R5, (R7)
	MOVD $const_hkDataAttrs, R14
	MOVW R14, 4(R7)
	LDP  (R12), (R13, R14)
	STP  (R13, R14), const_hkPropValue(R7)
	ADD  $1, R6, R6
	MOVW R6, const_hkObjCount(R4)
	MOVWU const_hkScratch2(R1), R13
	MOVW R13, const_hkObjShape(R4)
	JMP  (R17)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handMakeFunc: R[a] = a new JavaScript function: a birth of R12's low 16 bits of bytes bumped from
// the allocation buffer, of which it writes the function object (no properties yet, its length and
// name deferred to its first look at them; its flags the flat id; its prototype Function.prototype,
// or AsyncFunction.prototype for an async function (selector 1); its internal cell the FuncCell after
// it) and the FuncCell (the function of flat id R9's b | c<<16, no upvalues, the lazy-meta flag, and
// the lazy-tail flag when R12's bit 31 is set), as vm.newFunction does. The rest of the birth is the
// site's, its ref in R9. A full buffer, and the prototype not yet made, hand off.
TEXT ·handMakeFunc(SB), NOSPLIT|NOFRAME, $0-0
	MOVWU const_hkFunctionProto(R1), R3
	TBZ  $48, R9, proto
	MOVWU const_hkAsyncFnProto(R1), R3
proto:
	CBZ  R3, handoff
rebump:
	MOVD const_hkHeapNext(R1), R4
	AND  $0xFFFF, R12, R5
	ADD  R4, R5, R5
	MOVD const_hkHeapLimit(R1), R6
	CMP  R6, R5
	BHI  refill
	MOVD R5, const_hkHeapNext(R1)
	ADD  R4, R1, R5
	// The function object.
	MOVD $const_hkLazyFnObjHeader, R6
	MOVD R6, (R5)
	// Its count, none, and its flags, the flat id plus one (none past the flags' room).
	LSR  $16, R9, R6
	MOVWU R6, R6
	MOVD $const_hkFuncIDMax, R7
	CMP  R7, R6
	CSINV LS, R6, ZR, R6
	ADD  $1, R6, R6
	LSL  $(32+const_hkFuncIDShift), R6, R6
	MOVD R6, const_hkObjCount(R5)
	LSL  $32, R3, R6
	MOVD R6, const_hkObjNext(R5)
	ADD  $const_hkLazyFnObjTotal, R4, R6
	MOVD R6, const_hkObjInt(R5)
	MOVD ZR, const_hkEntName(R5)
	// The FuncCell.
	ADD  $const_hkLazyFnObjTotal, R5, R6
	MOVD $const_hkFnCellHeader, R7
	MOVD R7, (R6)
	LSR  $16, R9, R7
	LSL  $32, R7, R7
	ORR  $const_hkFuncKindJS, R7, R7
	MOVD R7, const_hkBody(R6)
	MOVD ZR, const_hkBody+8(R6)
	LSR  $31, R12, R7
	AND  $1, R7, R7
	MOVD $const_hkLazyTail, R8
	MUL  R8, R7, R7
	ORR  $const_hkLazyMeta, R7, R7
	MOVD R7, const_hkBody+16(R6)
	MOVD ZR, const_hkBody+24(R6)
	SLOTA
	MOVD $const_hkKindFunction, R7
	STP  (R7, R4), (R10)
	MOVD R4, R9
	JMP  (R17)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handStrCharCodeAt: String.prototype.charCodeAt over the call's frame at R3 (this, the function,
// the arguments; their count in the ops): a string this, flat or a flattened rope, whose bytes are
// ASCII (an unknown string's are classified once, in its Aux), at a Number position or none. The
// answer goes to out slot 0. A non-ASCII string, an unknown one of more than hkScanMax bytes, a rope,
// a position to coerce and any other this hand the call off.
TEXT ·handStrCharCodeAt(SB), NOSPLIT|NOFRAME, $0-0
	MOVD (R3), R4
	CMP  $const_hkKindString, R4
	BNE  handoff
	MOVWU 8(R3), R4
	ADD  R4, R1, R4
	MOVBU (R4), R5
	CMP  $const_hkTagConsString, R5
	BNE  flat
	MOVWU const_hkConsRight(R4), R5
	CBNZ R5, handoff
	MOVWU const_hkConsLeft(R4), R5
	ADD  R5, R1, R4
flat:
	MOVHU const_hkStrAux(R4), R5
	AND  $const_hkAsciiMask, R5, R6
	CMP  $const_hkAsciiYes, R6
	BEQ  ascii
	CBNZ R6, handoff
	MOVWU const_hkBody(R4), R7
	CMP  $const_hkScanMax, R7
	BHI  handoff
	ADD  $const_hkStrBytes, R4, R8
scan:
	CMP  $8, R7
	BLO  scantail
	MOVD.P 8(R8), R10
	TST  $0x8080808080808080, R10
	BNE  nonascii
	SUB  $8, R7, R7
	B    scan
scantail:
	CBZ  R7, isascii
	MOVBU.P 1(R8), R10
	TBNZ $7, R10, nonascii
	SUB  $1, R7, R7
	B    scantail
nonascii:
	ORR  $const_hkAsciiNo, R5, R5
	MOVH R5, const_hkStrAux(R4)
	B    handoff
isascii:
	ORR  $const_hkAsciiYes, R5, R5
	MOVH R5, const_hkStrAux(R4)
ascii:
	// The position: none is 0, a Number truncates (NaN to 0), anything else hands off.
	MOVD ZR, R6
	LSR  $32, R9, R5
	ANDS $0xFFFF, R5, R5
	BEQ  index
	MOVD 32(R3), R5
	CMP  $const_hkKindUndef, R5
	BEQ  index
	CBNZ R5, handoff
	FMOVD 40(R3), F0
	FCVTZSD F0, R6
index:
	MOVD const_hkStackSP(R1), R8
	ADD  R8, R1, R8
	MOVD ZR, const_hkFrameHeader(R8)
	MOVWU const_hkBody(R4), R7
	CMP  R7, R6
	BHS  nan
	ADD  $const_hkStrBytes, R4, R4
	MOVBU (R4)(R6), R5
	UCVTFD R5, F0
	FMOVD F0, const_hkFrameHeader+8(R8)
	JMP  (R17)
nan:
	MOVD $0x7FF8000000000000, R5
	MOVD R5, const_hkFrameHeader+8(R8)
	JMP  (R17)
handoff:
	HANDOFF

// handPushHandler: a try handler record (value.Hdlr*) for the running frame and function (HdrCurrent)
// at the handler stack's top. A full stack, or none yet, hands off to grow it.
TEXT ·handPushHandler(SB), NOSPLIT|NOFRAME, $0-0
	MOVWU const_hkHandlerSP(R1), R3
	MOVWU const_hkHandlerSP+4(R1), R4
	CMP  R4, R3
	BHS  handoff
	MOVWU const_hkHandlerStack(R1), R5
	ADD  R5, R1, R5
	ADD  R3<<4, R5, R5
	SUB  R1, R0, R6
	SUB  $const_hkFrameHeader, R6, R6
	MOVW R6, const_hkHdlrFrame(R5)
	MOVWU const_hkCurrent+4(R1), R6
	MOVW R6, const_hkHdlrFunc(R5)
	AND  $0xFFFF, R9, R6
	LSR  $32, R9, R7
	AND  $0xFFFF, R7, R7
	ORR  R7<<16, R6, R6
	MOVW R6, const_hkHdlrCatchPC(R5)
	LSR  $16, R9, R6
	AND  $0xFFFF, R6, R6
	TBZ  $48, R9, bind
	ORR  $const_hkFinallyBit, R6, R6
bind:
	MOVW R6, const_hkHdlrCatchReg(R5)
	ADD  $1, R3, R3
	MOVW R3, const_hkHandlerSP(R1)
	JMP  (R17)
handoff:
	HANDOFF

// handPopHandler: the handler stack's depth less one, none below zero.
TEXT ·handPopHandler(SB), NOSPLIT|NOFRAME, $0-0
	MOVWU const_hkHandlerSP(R1), R3
	CBZ  R3, done
	SUB  $1, R3, R3
	MOVW R3, const_hkHandlerSP(R1)
done:
	JMP  (R17)

// handInstanceof: R[a] = R[b] instanceof R[c]. c a function (not bound, not a proxy) with no
// Symbol.hasInstance of its own or on its chain short of the running realm's Function.prototype,
// whose own is the intrinsic (non-writable, non-configurable): OrdinaryHasInstance, c's own data
// "prototype" an object, b's chain walked to it. Anything else hands off.
TEXT ·handInstanceof(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	B    ·handInstanceofCore(SB)

// handInstanceofCore is handInstanceof with R10, R11 and R12 the addresses of slots a, b and c.
TEXT ·handInstanceofCore(SB), NOSPLIT|NOFRAME, $0-0
	MOVD (R12), R13
	CMP  $const_hkKindFunction, R13
	BNE  handoff
	MOVWU 8(R12), R4
	ADD  R4, R1, R13
	MOVWU const_hkObjInt(R13), R13
	CBZ  R13, handoff
	ADD  R13, R1, R13
	MOVBU (R13), R14
	CMP  $const_hkTagFuncCell, R14
	BNE  handoff
	MOVW R4, const_hkScratch1(R1)
	// R4: the level, R12 the key, R7 the depth, R16 the phase (0 Symbol.hasInstance, 1 "prototype").
	MOVWU const_hkHasInstanceSym(R1), R12
	CBZ  R12, handoff
	MOVD ZR, R7
	MOVD ZR, R16
hilevel:
	MOVWU const_hkFunctionProto(R1), R13
	CMP  R13, R4
	BEQ  ordinary
	B    own
himiss:
	ADD  R4, R1, R13
	MOVWU const_hkObjProto(R13), R4
	CBZ  R4, ordinary
	ADD  $1, R7, R7
	CMP  $64, R7
	BHS  handoff
	B    hilevel
ordinary:
	MOVD (R11), R13
	CMP  $const_hkKindObject, R13
	BEQ  getproto
	CMP  $const_hkKindFunction, R13
	BNE  no
getproto:
	MOVWU const_hkPrototypeKey(R1), R12
	CBZ  R12, handoff
	MOVWU const_hkScratch1(R1), R4
	MOVD $1, R16
own:
	// R4's own entry named R12 into R13, to found or miss by the phase.
	ADD  R4, R1, R5
	MOVWU const_hkObjFlags(R5), R6
	TST  $const_hkObjNamespace, R6
	BNE  handoff
	MOVWU const_hkObjInt(R5), R6
	CBZ  R6, ownentries
	ADD  R6, R1, R6
	MOVBU (R6), R6
	CMP  $const_hkTagProxy, R6
	BEQ  handoff
ownentries:
	MOVWU const_hkObjNext(R5), R13
	CBZ  R13, ownhashless
	ADD  R13, R1, R13
	MOVWU const_hkExtHash(R13), R13
	CBNZ R13, ownhash
ownhashless:
	MOVWU const_hkObjCount(R5), R6
	CBZ  R6, miss
	MOVWU const_hkCellSize(R5), R13
	MOVD $const_hkDirectProps, R8
	CMP  $const_hkObjTotal, R13
	BEQ  ownscan
	MOVD $const_hkFnDirect, R8
	CMP  $const_hkFnObjTotal, R13
	BEQ  ownscan
	SUB  $const_hkEntriesStart, R13, R13
	MOVD $const_hkPropEntry, R8
	UDIV R8, R13, R8
ownscan:
	// R5: the block's cell, R13 its entry, R8 its capacity, R6 the entries left, R15 the next word.
	ADD  $const_hkEntriesStart, R5, R13
	MOVD $const_hkObjNext, R15
ownblock:
	CMP  R8, R6
	CSEL LO, R6, R8, R14
	SUB  R14, R6, R6
ownentry:
	MOVWU (R13), R8
	CMP  R12, R8
	BNE  ownskip
	MOVWU 4(R13), R8
	TST  $const_hkPropHidden, R8
	BEQ  found
ownskip:
	ADD  $const_hkPropEntry, R13, R13
	SUBS $1, R14, R14
	BNE  ownentry
	CBZ  R6, miss
	MOVWU (R5)(R15), R5
	CBZ  R5, miss
	ADD  R5, R1, R5
	ADD  $const_hkExtEntries, R5, R13
	MOVD $const_hkExtProps, R8
	MOVD $const_hkExtNext, R15
	B    ownblock
ownhash:
	// R13: the index's cell; R5 its capacity, R6 the mask, R8 the start, R14 the probe.
	ADD  R13, R1, R13
	MOVWU const_hkPHCap(R13), R5
	SUB  $1, R5, R6
	MOVD $const_hkPHMul, R14
	MULW R12, R14, R8
	AND  R6, R8, R8
	MOVD ZR, R14
ownprobe:
	CMP  R5, R14
	BHS  miss
	ADD  R14, R8, R3
	AND  R6, R3, R3
	MOVD $const_hkPHBucket, R15
	MADD R15, R13, R3, R15
	ADD  $const_hkPHBuckets, R15, R15
	MOVWU (R15), R3
	CBZ  R3, miss
	CMP  R12, R3
	BNE  ownbump
	MOVWU 4(R15), R3
	MOVWU 8(R15), R15
	ADD  R3, R1, R3
	ADD  R15, R3, R3
	ADD  $const_hkBody, R3, R3
	MOVWU (R3), R15
	CMP  R12, R15
	BNE  ownbump
	MOVWU 4(R3), R15
	TST  $const_hkPropHidden, R15
	BNE  ownbump
	MOVD R3, R13
	B    found
ownbump:
	ADD  $1, R14, R14
	B    ownprobe
miss:
	// A level with no Symbol.hasInstance of its own goes on up. A function with no own "prototype"
	// hands off unless its tail is lazy: a prototype still to make is on no chain, so the walk (which
	// still meets any proxy on it) matches nothing.
	CBZ  R16, himiss
	ADD  R4, R1, R5
	MOVWU const_hkObjInt(R5), R6
	ADD  R6, R1, R6
	MOVWU const_hkFuncFlags(R6), R6
	TST  $const_hkLazyTail, R6
	BEQ  handoff
	MOVD ZR, R12
	B    walk
found:
	// A Symbol.hasInstance short of Function.prototype hands off; "prototype" must be an object.
	CBZ  R16, handoff
	MOVWU 4(R13), R14
	TST  $const_hkPropAccessor, R14
	BNE  handoff
	MOVD const_hkPropValue(R13), R14
	CMP  $const_hkKindObject, R14
	BEQ  chain
	CMP  $const_hkKindFunction, R14
	BNE  handoff
chain:
	MOVWU const_hkPropValue+8(R13), R12
walk:
	MOVWU 8(R11), R4
	MOVD ZR, R7
up:
	ADD  R4, R1, R5
	MOVWU const_hkObjFlags(R5), R6
	TST  $const_hkObjNamespace, R6
	BNE  handoff
	MOVWU const_hkObjInt(R5), R6
	CBZ  R6, plain
	ADD  R6, R1, R6
	MOVBU (R6), R6
	CMP  $const_hkTagProxy, R6
	BEQ  handoff
plain:
	MOVWU const_hkObjProto(R5), R4
	CBZ  R4, no
	CMP  R12, R4
	BEQ  yes
	ADD  $1, R7, R7
	CMP  $1024, R7
	BHS  handoff
	B    up
yes:
	MOVD $1, R13
	B    answer
no:
	MOVD ZR, R13
answer:
	MOVD $const_hkKindBool, R14
	MOVD R14, (R10)
	MOVD R13, 8(R10)
	JMP  (R17)
handoff:
	HANDOFF

// The Map, Set and WeakMap builtins' kernels: handTable with R16 its mode, the operation in the low
// byte (0 get, 1 has, 2 set or add, 3 delete), the brand (the table's tag) in the next, and bit 16 for a key that must
// be held weakly.
TEXT ·handMapGet(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $(const_hkTagMapTable<<8), R16
	B    ·handTable(SB)

TEXT ·handMapHas(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $(1|const_hkTagMapTable<<8), R16
	B    ·handTable(SB)

TEXT ·handMapSet(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $(2|const_hkTagMapTable<<8), R16
	B    ·handTable(SB)

TEXT ·handSetHas(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $(1|const_hkTagSetTable<<8), R16
	B    ·handTable(SB)

TEXT ·handWeakMapGet(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $(const_hkTagWeakMapTable<<8), R16
	B    ·handTable(SB)

TEXT ·handWeakMapHas(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $(1|const_hkTagWeakMapTable<<8), R16
	B    ·handTable(SB)

TEXT ·handWeakMapSet(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $(2|const_hkTagWeakMapTable<<8|1<<16), R16
	B    ·handTable(SB)

TEXT ·handMapDelete(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $(3|const_hkTagMapTable<<8), R16
	B    ·handTable(SB)

TEXT ·handSetAdd(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $(2|const_hkTagSetTable<<8), R16
	B    ·handTable(SB)

TEXT ·handSetDelete(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $(3|const_hkTagSetTable<<8), R16
	B    ·handTable(SB)

TEXT ·handSetClear(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $(4|const_hkTagSetTable<<8), R16
	B    ·handTable(SB)

TEXT ·handMapClear(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $(4|const_hkTagMapTable<<8), R16
	B    ·handTable(SB)

// handTable: a get, has, set, delete (3) or clear (4) on the table of the call's this (frame at R3) whose tag is the brand,
// as vm.htFind and htInsert do it: the key hashed as vm.hashValue does (a Number's bits with -0 as +0
// and one hash for NaN, FNV-32 of a string's bytes, the kind and payload of any other), its bucket's
// chain walked by SameValueZero. A set overwrites the value it finds or appends the entry and links it,
// with room in the data region, into a young or remembered table (mem.Barrier). A BigInt key, a rope
// not yet flattened (the key or a stored one met in the chain), a full table, a key a WeakMap cannot
// hold and any other this hand the call off. mem.HdrScratch1 keeps the bucket's address.
TEXT ·handTable(SB), NOSPLIT|NOFRAME, $0-0
	MOVD (R3), R4
	CMP  $const_hkKindObject, R4
	BNE  handoff
	MOVWU 8(R3), R4
	ADD  R4, R1, R4
	MOVWU const_hkObjInt(R4), R5
	CBZ  R5, handoff
	ADD  R5, R1, R5
	MOVBU (R5), R6
	LSR  $8, R16, R7
	AND  $0xFF, R7, R7
	CMP  R7, R6
	BNE  handoff
	// R5: the table's cell, R6 the stride.
	MOVWU const_hkHTStride(R5), R6
	CMP  $const_hkHTMapStride, R6
	BEQ  stride
	CMP  $const_hkHTSetStride, R6
	BNE  handoff
stride:
	AND  $0xFF, R16, R7
	CMP  $4, R7
	BEQ  clear
	CMP  $5, R7
	BEQ  foreach
keyed:
	// R10, R11: the key, undefined when none was passed; R12 its hash.
	MOVD $const_hkKindUndef, R10
	MOVD ZR, R11
	LSR  $32, R9, R7
	ANDS $0xFFFF, R7, R7
	BEQ  hashkey
	LDP  32(R3), (R10, R11)
hashkey:
	CBZ  R10, number
	CMP  $const_hkKindString, R10
	BEQ  string
	CMP  $const_hkKindBigInt, R10
	BEQ  handoff
	CMP  $const_hkKindSmi, R10
	BEQ  handoff
	TBZ  $16, R16, identity
	CMP  $const_hkKindObject, R10
	BEQ  identity
	CMP  $const_hkKindFunction, R10
	BNE  handoff
identity:
	MOVD $const_hkMix64, R14
	EOR  R10>>33, R10, R12
	MUL  R14, R12, R12
	EOR  R12>>33, R12, R12
	EOR  R11>>33, R11, R13
	MUL  R14, R13, R13
	EOR  R13>>33, R13, R13
	EOR  R13, R12, R12
	B    bucket
number:
	TBNZ $16, R16, handoff
	FMOVD R11, F0
	FCMPD F0, F0
	BVS  nan
	FCMPD $(0.0), F0
	BNE  bits
	MOVD ZR, R11
	MOVD ZR, R12
	B    bucket
nan:
	MOVD $0x7ff80000, R12
	B    bucket
bits:
	MOVD $const_hkMix64, R14
	EOR  R11>>33, R11, R12
	MUL  R14, R12, R12
	EOR  R12>>33, R12, R12
	B    bucket
string:
	TBNZ $16, R16, handoff
	ADD  R11, R1, R13
	MOVBU (R13), R14
	CMP  $const_hkTagConsString, R14
	BNE  sflat
	MOVWU const_hkConsRight(R13), R14
	CBNZ R14, handoff
	MOVWU const_hkConsLeft(R13), R11
	ADD  R11, R1, R13
sflat:
	MOVWU const_hkBody(R13), R14
	ADD  $const_hkStrBytes, R13, R15
	MOVD $const_hkFNVBasis, R12
	MOVD $const_hkFNVPrime, R7
fnv:
	CBZ  R14, bucket
	MOVBU.P 1(R15), R8
	EORW R8, R12, R12
	MULW R7, R12, R12
	SUB  $1, R14, R14
	B    fnv
bucket:
	// R13: the bucket's address, R8 its chain's head, R7 the data region, R14 the chains.
	MOVWU const_hkHTBucketCnt(R5), R7
	SUB  $1, R7, R8
	AND  R8, R12, R12
	ADD  $const_hkHTBuckets, R5, R13
	ADD  R12<<2, R13, R13
	MOVD R13, const_hkScratch1(R1)
	MOVWU (R13), R8
	LSL  $2, R7, R7
	ADD  $(const_hkHTHeaderSize+7), R7, R7
	AND  $0xFFFFFFFFFFFFFFF8, R7, R7
	ADD  R5, R7, R7
	ADD  $const_hkBody, R7, R7
	MOVWU const_hkHTDataCap(R5), R14
	MADD R6, R7, R14, R14
chain:
	// R8: the entry's index, R15 its address.
	ADDW $1, R8, R15
	CBZW R15, absent
	MADD R6, R7, R8, R15
	MOVD (R15), R4
	CMP  R4, R10
	BNE  next
	MOVD 8(R15), R4
	CMP  R4, R11
	BEQ  hit
	CBZ  R10, numeq
	CMP  $const_hkKindString, R10
	BEQ  streq
	B    next
numeq:
	// Two Numbers with other bits are SameValueZero only as two NaNs.
	FMOVD R4, F1
	FCMPD F1, F1
	BVC  next
	FCMPD F0, F0
	BVS  hit
	B    next
streq:
	// R4: the stored string, flat or a flattened rope; R12 the key's cell. R6 and R14 serve the
	// compare and are restored after.
	ADD  R4, R1, R4
	MOVBU (R4), R12
	CMP  $const_hkTagConsString, R12
	BNE  stflat
	MOVWU const_hkConsRight(R4), R12
	CBNZ R12, handoff
	MOVWU const_hkConsLeft(R4), R4
	CMP  R4, R11
	BEQ  hit
	ADD  R4, R1, R4
stflat:
	ADD  R11, R1, R12
	MOVHU const_hkStrAux(R12), R6
	MOVHU const_hkStrAux(R4), R14
	AND  R14, R6, R6
	AND  $const_hkStrInterned, R6, R6
	CBNZ R6, unequal
	MOVWU const_hkBody(R12), R6
	MOVWU const_hkBody(R4), R14
	CMP  R14, R6
	BNE  unequal
	ADD  $const_hkStrBytes, R12, R12
	ADD  $const_hkStrBytes, R4, R4
cmp8:
	CMP  $8, R6
	BLO  cmp1
	MOVD.P 8(R12), R14
	MOVD.P 8(R4), R13
	CMP  R13, R14
	BNE  unequal
	SUB  $8, R6, R6
	B    cmp8
cmp1:
	CBZ  R6, equal
	MOVBU.P 1(R12), R14
	MOVBU.P 1(R4), R13
	CMP  R13, R14
	BNE  unequal
	SUB  $1, R6, R6
	B    cmp1
equal:
	MOVWU const_hkHTStride(R5), R6
	B    hit
unequal:
	MOVWU const_hkHTStride(R5), R6
	MOVWU const_hkHTDataCap(R5), R14
	MADD R6, R7, R14, R14
next:
	MOVWU (R14)(R8<<2), R8
	B    chain
hit:
	// R15: the entry.
	MOVD const_hkStackSP(R1), R12
	ADD  R12, R1, R12
	ADD  $const_hkFrameHeader, R12, R12
	AND  $0xFF, R16, R4
	CBZ  R4, value
	CMP  $1, R4
	BEQ  yes
	CMP  $3, R4
	BEQ  delete
	// A set: the value overwritten, into a young or remembered table, this the answer; an add finds
	// nothing to write.
	CMP  $const_hkHTMapStride, R6
	BNE  this
	MOVBU const_hkGCFlags(R5), R4
	TBZ  $const_hkOldBit, R4, setyoung
	TBZ  $const_hkRememberedBit, R4, handoff
setyoung:
	ADD  $16, R15, R15
	B    put
value:
	LDP  16(R15), (R4, R13)
	STP  (R4, R13), (R12)
	JMP  (R17)
delete:
	// The entry tombstoned in place (vm.htDelete): a missing key, an undefined value, one fewer live.
	MOVD $const_hkKindMissing, R4
	STP  (R4, ZR), (R15)
	CMP  $const_hkHTMapStride, R6
	BNE  shrink
	MOVD $const_hkKindUndef, R4
	STP  (R4, ZR), 16(R15)
shrink:
	MOVWU const_hkHTSize(R5), R4
	SUB  $1, R4, R4
	MOVW R4, const_hkHTSize(R5)
yes:
	MOVD $1, R13
	B    boolean
absent:
	MOVD const_hkStackSP(R1), R12
	ADD  R12, R1, R12
	ADD  $const_hkFrameHeader, R12, R12
	AND  $0xFF, R16, R4
	CBZ  R4, undef
	CMP  $2, R4
	BEQ  append
	MOVD ZR, R13
boolean:
	MOVD $const_hkKindBool, R4
	STP  (R4, R13), (R12)
	JMP  (R17)
undef:
	MOVD $const_hkKindUndef, R4
	STP  (R4, ZR), (R12)
	JMP  (R17)
append:
	// The entry at the data region's end, linked at its bucket's head; a full region grows on the
	// bytecode tier.
	MOVWU const_hkHTUsed(R5), R8
	MOVWU const_hkHTDataCap(R5), R4
	CMP  R4, R8
	BHS  handoff
	MOVBU const_hkGCFlags(R5), R4
	TBZ  $const_hkOldBit, R4, addyoung
	TBZ  $const_hkRememberedBit, R4, handoff
addyoung:
	MADD R6, R7, R8, R15
	STP  (R10, R11), (R15)
	MOVD const_hkScratch1(R1), R13
	MOVWU (R13), R4
	MOVW R4, (R14)(R8<<2)
	MOVW R8, (R13)
	ADD  $1, R8, R8
	MOVW R8, const_hkHTUsed(R5)
	MOVWU const_hkHTSize(R5), R4
	ADD  $1, R4, R4
	MOVW R4, const_hkHTSize(R5)
	ADD  $16, R15, R15
	CMP  $const_hkHTMapStride, R6
	BNE  this
put:
	// R15: where the value goes (args[1], undefined when it was not passed).
	MOVD $const_hkKindUndef, R4
	MOVD ZR, R13
	LSR  $32, R9, R7
	AND  $0xFFFF, R7, R7
	CMP  $2, R7
	BLO  store
	LDP  48(R3), (R4, R13)
store:
	STP  (R4, R13), (R15)
this:
	LDP  (R3), (R4, R13)
	STP  (R4, R13), (R12)
	JMP  (R17)
clear:
	// htClear's: each used entry's key Missing and a Map's value undefined, each bucket empty, the size
	// 0. Used stays: the bound an iterator made before reads, which sees the entries gone.
	MOVWU const_hkHTUsed(R5), R7
	MOVWU const_hkHTBucketCnt(R5), R8
	LSL  $2, R8, R10
	ADD  $(const_hkHTHeaderSize+7), R10, R10
	AND  $~7, R10, R10
	ADD  $const_hkBody, R10, R10
	ADD  R5, R10, R10
	MOVD $const_hkKindMissing, R11
	MOVD $const_hkKindUndef, R12
centry:
	CBZ  R7, cbuckets
	STP  (R11, ZR), (R10)
	CMP  $const_hkHTMapStride, R6
	BNE  cnext
	STP  (R12, ZR), 16(R10)
cnext:
	ADD  R6, R10, R10
	SUB  $1, R7, R7
	B    centry
cbuckets:
	ADD  $const_hkHTBuckets, R5, R10
	MOVW $const_hkHTEmpty, R11
cbucket:
	CBZ  R8, cleared
	MOVW R11, (R10)
	ADD  $4, R10, R10
	SUB  $1, R8, R8
	B    cbucket
cleared:
	MOVW ZR, const_hkHTSize(R5)
	MOVD const_hkStackSP(R1), R4
	ADD  R4, R1, R4
	ADD  $const_hkFrameHeader, R4, R4
	STP  (R12, ZR), (R4)
	JMP  (R17)
foreach:
	// forEach (5) of a table with no entry visits none and answers undefined: a function callback
	// (IsCallable) is then never called. A callback of another kind, and a table with entries, hand off.
	LSR  $32, R9, R7
	ANDS $0xFFFF, R7, R7
	BEQ  handoff
	MOVD 32(R3), R7
	CMP  $const_hkKindFunction, R7
	BNE  handoff
	MOVWU const_hkHTSize(R5), R7
	CBNZ R7, handoff
	MOVD const_hkStackSP(R1), R4
	ADD  R4, R1, R4
	ADD  $const_hkFrameHeader, R4, R4
	MOVD $const_hkKindUndef, R12
	STP  (R12, ZR), (R4)
	JMP  (R17)
handoff:
	HANDOFF

// OUTSLOT leaves out slot 0's address, where a builtin kernel's answer goes, in r.
#define OUTSLOT(r) \
	MOVD const_hkStackSP(R1), r; \
	ADD  r, R1, r; \
	ADD  $const_hkFrameHeader, r, r

// handContGet: the continuation-preserved data (mem.HdrContinuation).
TEXT ·handContGet(SB), NOSPLIT|NOFRAME, $0-0
	OUTSLOT(R4)
	LDP  const_hkContinuation(R1), (R5, R6)
	STP  (R5, R6), (R4)
	JMP  (R17)

// handContSet: the continuation-preserved data replaced by the first argument (undefined when none);
// the answer undefined.
TEXT ·handContSet(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $const_hkKindUndef, R5
	MOVD ZR, R6
	LSR  $32, R9, R7
	ANDS $0xFFFF, R7, R7
	BEQ  set
	LDP  32(R3), (R5, R6)
set:
	STP  (R5, R6), const_hkContinuation(R1)
	OUTSLOT(R4)
	MOVD $const_hkKindUndef, R5
	STP  (R5, ZR), (R4)
	JMP  (R17)

// handIsArray: Array.isArray of the first argument: an object whose internal cell is an elements cell
// or an array dictionary; a proxy hands off.
TEXT ·handIsArray(SB), NOSPLIT|NOFRAME, $0-0
	OUTSLOT(R4)
	MOVD ZR, R7
	LSR  $32, R9, R5
	ANDS $0xFFFF, R5, R5
	BEQ  answer
	MOVD 32(R3), R5
	CMP  $const_hkKindObject, R5
	BEQ  object
	CMP  $const_hkKindFunction, R5
	BNE  answer
object:
	MOVWU 40(R3), R5
	ADD  R5, R1, R5
	MOVWU const_hkObjInt(R5), R5
	CBZ  R5, answer
	ADD  R5, R1, R5
	MOVBU (R5), R5
	CMP  $const_hkTagProxy, R5
	BEQ  handoff
	CMP  $const_hkTagElements, R5
	BEQ  yes
	CMP  $const_hkTagArrayDict, R5
	BNE  answer
yes:
	MOVD $1, R7
answer:
	MOVD $const_hkKindBool, R5
	STP  (R5, R7), (R4)
	JMP  (R17)
handoff:
	HANDOFF

// handClz32: Math.clz32 of the first argument: a Number truncated, its low 32 bits counted (ToUint32);
// undefined or none is 32. A Number past an int64 and any other kind hand off.
TEXT ·handClz32(SB), NOSPLIT|NOFRAME, $0-0
	OUTSLOT(R4)
	MOVD $32, R6
	LSR  $32, R9, R5
	ANDS $0xFFFF, R5, R5
	BEQ  answer
	MOVD 32(R3), R5
	CMP  $const_hkKindUndef, R5
	BEQ  answer
	CBNZ R5, handoff
	FMOVD 40(R3), F0
	FCVTZSD F0, R5
	MOVD $0x7FFFFFFFFFFFFFFF, R7
	CMP  R7, R5
	BEQ  handoff
	ADD  $1, R7, R7
	CMP  R7, R5
	BEQ  handoff
	CLZW R5, R6
answer:
	SCVTFD R6, F0
	MOVD ZR, (R4)
	FMOVD F0, 8(R4)
	JMP  (R17)
handoff:
	HANDOFF

// handToLowerCase: a string this, flat or a flattened rope, of ASCII bytes and no capital letter is
// its own lower case. Anything else hands off.
TEXT ·handToLowerCase(SB), NOSPLIT|NOFRAME, $0-0
	MOVD (R3), R4
	CMP  $const_hkKindString, R4
	BNE  handoff
	MOVWU 8(R3), R4
	ADD  R4, R1, R4
	MOVBU (R4), R5
	CMP  $const_hkTagConsString, R5
	BNE  flat
	MOVWU const_hkConsRight(R4), R5
	CBNZ R5, handoff
	MOVWU const_hkConsLeft(R4), R5
	ADD  R5, R1, R4
flat:
	MOVHU const_hkStrAux(R4), R5
	AND  $const_hkAsciiMask, R5, R6
	CMP  $const_hkAsciiNo, R6
	BEQ  handoff
	MOVWU const_hkBody(R4), R7
	ADD  $const_hkStrBytes, R4, R8
scan:
	CBZ  R7, lower
	MOVBU.P 1(R8), R10
	TBNZ $7, R10, nonascii
	SUB  $65, R10, R10
	CMP  $26, R10
	BLO  handoff
	SUB  $1, R7, R7
	B    scan
nonascii:
	ORR  $const_hkAsciiNo, R5, R5
	MOVH R5, const_hkStrAux(R4)
	B    handoff
lower:
	ORR  $const_hkAsciiYes, R5, R5
	MOVH R5, const_hkStrAux(R4)
	OUTSLOT(R4)
	LDP  (R3), (R5, R6)
	STP  (R5, R6), (R4)
	JMP  (R17)
handoff:
	HANDOFF

TEXT ·handStartsWith(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $0, R16
	B    ·handStrSearch(SB)

TEXT ·handEndsWith(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $1, R16
	B    ·handStrSearch(SB)

TEXT ·handIncludes(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $2, R16
	B    ·handStrSearch(SB)

TEXT ·handIndexOf(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $3, R16
	B    ·handStrSearch(SB)

TEXT ·handLastIndexOf(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $4, R16
	B    ·handStrSearch(SB)

// handStrSearch: startsWith (R16 0), endsWith (1), includes (2), indexOf (3) or lastIndexOf (4, the
// candidates from the last down) of a string this, flat or a flattened rope, and one string argument
// of ASCII bytes (an unknown one classified once): a byte compare, since ASCII bytes never fall inside
// another character's encoding. indexOf's and lastIndexOf's answer is a byte offset, so this must be
// ASCII too (classified as the argument is). A position argument, a
// non-ASCII search string, a rope and any other operand hand off.
TEXT ·handStrSearch(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $32, R9, R4
	AND  $0xFFFF, R4, R4
	CMP  $1, R4
	BNE  handoff
	MOVD (R3), R4
	CMP  $const_hkKindString, R4
	BNE  handoff
	MOVD 32(R3), R4
	CMP  $const_hkKindString, R4
	BNE  handoff
	// R5: this's cell, R7 the search string's.
	MOVWU 8(R3), R5
	ADD  R5, R1, R5
	MOVBU (R5), R4
	CMP  $const_hkTagConsString, R4
	BNE  thisflat
	MOVWU const_hkConsRight(R5), R4
	CBNZ R4, handoff
	MOVWU const_hkConsLeft(R5), R4
	ADD  R4, R1, R5
thisflat:
	MOVWU 40(R3), R7
	ADD  R7, R1, R7
	MOVBU (R7), R4
	CMP  $const_hkTagConsString, R4
	BNE  argflat
	MOVWU const_hkConsRight(R7), R4
	CBNZ R4, handoff
	MOVWU const_hkConsLeft(R7), R4
	ADD  R4, R1, R7
argflat:
	MOVHU const_hkStrAux(R7), R4
	AND  $const_hkAsciiMask, R4, R6
	CMP  $const_hkAsciiYes, R6
	BEQ  ascii
	CBNZ R6, handoff
	MOVWU const_hkBody(R7), R6
	CMP  $const_hkScanMax, R6
	BHI  handoff
	ADD  $const_hkStrBytes, R7, R8
classify:
	CBZ  R6, isascii
	MOVBU.P 1(R8), R10
	TBNZ $7, R10, nonascii
	SUB  $1, R6, R6
	B    classify
nonascii:
	ORR  $const_hkAsciiNo, R4, R4
	MOVH R4, const_hkStrAux(R7)
	B    handoff
isascii:
	ORR  $const_hkAsciiYes, R4, R4
	MOVH R4, const_hkStrAux(R7)
ascii:
	CMP  $3, R16
	BLO  counts
	MOVHU const_hkStrAux(R5), R4
	AND  $const_hkAsciiMask, R4, R6
	CMP  $const_hkAsciiYes, R6
	BEQ  counts
	CBNZ R6, handoff
	MOVWU const_hkBody(R5), R6
	CMP  $const_hkScanMax, R6
	BHI  handoff
	ADD  $const_hkStrBytes, R5, R8
tclassify:
	CBZ  R6, tascii
	MOVBU.P 1(R8), R10
	TBNZ $7, R10, tnonascii
	SUB  $1, R6, R6
	B    tclassify
tnonascii:
	ORR  $const_hkAsciiNo, R4, R4
	MOVH R4, const_hkStrAux(R5)
	B    handoff
tascii:
	ORR  $const_hkAsciiYes, R4, R4
	MOVH R4, const_hkStrAux(R5)
counts:
	// R8: this's byte count, R10 the search string's; R11 the first candidate, R12 the last. A search
	// string of more than hkScanMax bytes, or a search over every candidate (includes, indexOf,
	// lastIndexOf) of more than hkScanMax byte compares, is left to Go, which polls the interrupt word.
	MOVWU const_hkBody(R5), R8
	MOVWU const_hkBody(R7), R10
	CMP  $const_hkScanMax, R10
	BHI  handoff
	CMP  $2, R16
	BLO  scanok
	MUL  R8, R10, R6
	CMP  $const_hkScanMax, R6
	BHI  handoff
scanok:
	ADD  $const_hkStrBytes, R5, R5
	ADD  $const_hkStrBytes, R7, R7
	MOVD ZR, R13
	CMP  R10, R8
	BLO  answer
	SUB  R10, R8, R12
	MOVD ZR, R11
	CMP  $1, R16
	BEQ  fromlast
	CMP  $4, R16
	BNE  start
fromlast:
	MOVD R12, R11
	B    candidate
start:
	CBNZ R16, candidate
	MOVD ZR, R12
candidate:
	// this's bytes from R11 against the search string's.
	ADD  R11, R5, R14
	MOVD R7, R15
	MOVD R10, R6
cmp:
	CBZ  R6, found
	MOVBU.P 1(R14), R4
	MOVBU.P 1(R15), R8
	CMP  R8, R4
	BNE  miss
	SUB  $1, R6, R6
	B    cmp
miss:
	CMP  $4, R16
	BEQ  back
	ADD  $1, R11, R11
	CMP  R12, R11
	BLS  candidate
	B    answer
back:
	CBZ  R11, answer
	SUB  $1, R11, R11
	B    candidate
found:
	MOVD $1, R13
answer:
	OUTSLOT(R4)
	CMP  $3, R16
	BHS  index
	MOVD $const_hkKindBool, R5
	STP  (R5, R13), (R4)
	JMP  (R17)
index:
	SCVTFD R11, F0
	CBNZ R13, indexed
	FMOVD $(-1.0), F0
indexed:
	MOVD ZR, (R4)
	FMOVD F0, 8(R4)
	JMP  (R17)
handoff:
	HANDOFF

// handNewArray: R[a] = [R[b], ..., R[b+c-1]], as OpNewArray's step makes it: an object of the
// running realm's Array.prototype over an elements cell of exactly c slots, a nonempty all-Number
// literal born in the double format (raw f64 payloads), any other holey once it holds another kind,
// both cells bumped from the allocation buffer. Selector 1 is OpArrayCreate, ArrayCreate(R[b]) of a
// Number length: its elements holes, the cell holey (packed when empty). Selector 2 is OpEnumKeys,
// for-in's keys of a plain object R[b] with only its direct block and no index key: its own enumerable
// string keys in order, while every object up its chain is plain, with no index key and no enumerable
// entry (so adds no key); handObjectKeys enters it with bit 50 set, R10 and R11 its slots, for the
// keys alone. More than hkNewArrayMax elements, a Smi and a full buffer hand off.
TEXT ·handNewArray(SB), NOSPLIT|NOFRAME, $0-0
	TBNZ $50, R9, enum
	SLOTS
	TBNZ $49, R9, enum
	TBNZ $48, R9, create
	LSR  $32, R9, R4
	AND  $0xFFFF, R4, R4
	CMP  $const_hkNewArrayMax, R4
	BHI  handoff
	// R6: the format.
	MOVD ZR, R6
	CBZ  R4, sized
	MOVD $const_hkElemFmtDouble, R6
	MOVD R11, R7
	MOVD R4, R8
kinds:
	MOVD (R7), R12
	CMP  $const_hkKindSmi, R12
	BEQ  handoff
	CBZ  R12, number
	MOVD $const_hkElemFmtHoley, R6
number:
	ADD  $16, R7, R7
	SUBS $1, R8, R8
	BNE  kinds
sized:
	// R13: the object, R14 the elements cell, R5 its size.
	LSL  $4, R4, R5
	ADD  $const_hkElemCellBase, R5, R5
rebump:
	MOVD const_hkHeapNext(R1), R13
	ADD  $const_hkExoObjTotal, R13, R14
	ADD  R5, R14, R15
	MOVD const_hkHeapLimit(R1), R7
	CMP  R7, R15
	BHI  refill
	MOVD R15, const_hkHeapNext(R1)
	ADD  R13, R1, R7
	MOVD $const_hkExoObjHeader, R8
	MOVD R8, (R7)
	STP  (ZR, ZR), 8(R7)
	MOVD ZR, 24(R7)
	MOVD ZR, const_hkEntriesStart(R7)
	MOVWU const_hkArrayProto(R1), R8
	MOVW R8, const_hkObjProto(R7)
	MOVW R14, const_hkObjInt(R7)
	ADD  R14, R1, R7
	MOVD $const_hkTagElements, R8
	ORR  R6<<24, R8, R8
	ORR  R5<<32, R8, R8
	MOVD R8, (R7)
	ORR  R4<<32, R4, R8
	MOVD R8, 8(R7)
	MOVD ZR, 16(R7)
	ADD  $24, R7, R8
	MOVD R11, R12
	MOVD R4, R15
	TBNZ $48, R9, holes
	TBNZ $49, R9, efill
	CMP  $const_hkElemFmtDouble, R6
	BEQ  doubles
pairs:
	CBZ  R15, done
	LDP.P 16(R12), (R3, R5)
	STP.P (R3, R5), 16(R8)
	SUB  $1, R15, R15
	B    pairs
doubles:
	// The pad word, the payloads, and the rest of the slot region zeroed.
	MOVD.P ZR, 8(R8)
payload:
	CBZ  R15, rest
	MOVD 8(R12), R3
	MOVD.P R3, 8(R8)
	ADD  $16, R12, R12
	SUB  $1, R15, R15
	B    payload
rest:
	SUB  $1, R4, R15
clear:
	CBZ  R15, done
	MOVD.P ZR, 8(R8)
	SUB  $1, R15, R15
	B    clear
done:
	MOVD $const_hkKindObject, R8
	STP  (R8, R13), (R10)
	JMP  (R17)
create:
	MOVD (R11), R4
	CBNZ R4, handoff
	FMOVD 8(R11), F0
	FCVTZSD F0, R4
	SCVTFD R4, F1
	FCMPD F1, F0
	BNE  handoff
	TBNZ $63, R4, handoff
	CMP  $const_hkNewArrayMax, R4
	BHI  handoff
	MOVD ZR, R6
	CBZ  R4, sized
	MOVD $const_hkElemFmtHoley, R6
	B    sized
holes:
	MOVD $const_hkKindMissing, R3
hfill:
	CBZ  R15, done
	STP.P (R3, ZR), 16(R8)
	SUB  $1, R15, R15
	B    hfill
enum:
	// R3: the object; R4 its enumerable string keys, counted over its own cell's entries and then its
	// extension cells': R6 the entry, R7 the entries left in its block, R5 in all, R8 the word that
	// links the next block.
	MOVD (R11), R13
	CMP  $const_hkKindObject, R13
	BNE  handoff
	MOVWU 8(R11), R3
	ADD  R3, R1, R3
	MOVWU const_hkObjInt(R3), R13
	CBNZ R13, handoff
	MOVWU const_hkObjFlags(R3), R13
	MOVD $(const_hkHasIndexed|const_hkObjBoxedProps|const_hkObjNamespace), R14
	TST  R14, R13
	BNE  handoff
	MOVWU const_hkObjCount(R3), R5
	ADD  $const_hkEntriesStart, R3, R6
	ADD  $const_hkObjNext, R3, R8
	MOVD ZR, R4
	MOVWU const_hkCellSize(R3), R13
	MOVD $const_hkDirectProps, R7
	CMP  $const_hkObjTotal, R13
	BEQ  edirect
	SUB  $const_hkEntriesStart, R13, R13
	MOVD $const_hkPropEntry, R7
	UDIV R7, R13, R7
edirect:
	CMP  R7, R5
	CSEL LO, R5, R7, R7
ecount:
	CBNZ R7, ecentry
	CBZ  R5, ecounted
	MOVWU (R8), R13
	CBZ  R13, handoff
	ADD  R13, R1, R13
	ADD  $const_hkExtEntries, R13, R6
	ADD  $const_hkExtNext, R13, R8
	MOVD $const_hkExtProps, R7
	CMP  R7, R5
	CSEL LO, R5, R7, R7
	B    ecount
ecentry:
	MOVWU 4(R6), R13
	TST  $const_hkPropHidden, R13
	BNE  enext
	TST  $const_hkPropEnumerable, R13
	BEQ  enext
	MOVWU (R6), R14
	ADD  R14, R1, R14
	MOVBU (R14), R15
	CMP  $const_hkTagString, R15
	BNE  enext
	ADD  $1, R4, R4
enext:
	ADD  $const_hkPropEntry, R6, R6
	SUB  $1, R7, R7
	SUB  $1, R5, R5
	B    ecount
ecounted:
	CMP  $const_hkNewArrayMax, R4
	BHI  handoff
echain:
	// R12: each object up the chain, walked block by block: R6 the entry, R7 the entries left in its
	// block, R5 in all, R8 the word that links the next.
	TBNZ $50, R9, eborn
	MOVWU const_hkObjProto(R3), R12
elevel:
	CBZ  R12, eborn
	ADD  R12, R1, R12
	MOVWU const_hkObjInt(R12), R13
	CBNZ R13, handoff
	MOVWU const_hkObjFlags(R12), R13
	MOVD $(const_hkHasIndexed|const_hkObjBoxedProps|const_hkObjNamespace), R14
	TST  R14, R13
	BNE  handoff
	MOVWU const_hkObjCount(R12), R5
	MOVWU const_hkCellSize(R12), R13
	MOVD $const_hkDirectProps, R7
	CMP  $const_hkObjTotal, R13
	BEQ  ecap
	SUB  $const_hkEntriesStart, R13, R13
	MOVD $const_hkPropEntry, R7
	UDIV R7, R13, R7
ecap:
	ADD  $const_hkEntriesStart, R12, R6
	ADD  $const_hkObjNext, R12, R8
	CMP  R7, R5
	CSEL LO, R5, R7, R7
eblock:
	CBNZ R7, eentry
	CBZ  R5, eup
	MOVWU (R8), R13
	CBZ  R13, handoff
	ADD  R13, R1, R13
	ADD  $const_hkExtEntries, R13, R6
	ADD  $const_hkExtNext, R13, R8
	MOVD $const_hkExtProps, R7
	CMP  R7, R5
	CSEL LO, R5, R7, R7
	B    eblock
eentry:
	MOVWU 4(R6), R13
	TST  $const_hkPropHidden, R13
	BNE  eskip
	TST  $const_hkPropEnumerable, R13
	BNE  handoff
eskip:
	ADD  $const_hkPropEntry, R6, R6
	SUB  $1, R7, R7
	SUB  $1, R5, R5
	B    eblock
eup:
	MOVWU const_hkObjProto(R12), R12
	B    elevel
eborn:
	MOVD ZR, R6
	CBZ  R4, sized
	MOVD $const_hkElemFmtHoley, R6
	B    sized
efill:
	// The keys again, over the same blocks, into the slots at R8 (R13 the array, kept): R6 the entry,
	// R7 the entries left in its block, R5 in all, R12 the word that links the next block.
	MOVWU 8(R11), R3
	ADD  R3, R1, R3
	MOVWU const_hkObjCount(R3), R5
	ADD  $const_hkEntriesStart, R3, R6
	ADD  $const_hkObjNext, R3, R12
	MOVWU const_hkCellSize(R3), R14
	MOVD $const_hkDirectProps, R7
	CMP  $const_hkObjTotal, R14
	BEQ  fdirect
	SUB  $const_hkEntriesStart, R14, R14
	MOVD $const_hkPropEntry, R7
	UDIV R7, R14, R7
fdirect:
	CMP  R7, R5
	CSEL LO, R5, R7, R7
	MOVD $const_hkKindString, R3
efloop:
	CBNZ R7, efentry
	CBZ  R5, done
	MOVWU (R12), R14
	CBZ  R14, handoff
	ADD  R14, R1, R14
	ADD  $const_hkExtEntries, R14, R6
	ADD  $const_hkExtNext, R14, R12
	MOVD $const_hkExtProps, R7
	CMP  R7, R5
	CSEL LO, R5, R7, R7
	B    efloop
efentry:
	MOVWU 4(R6), R16
	TST  $const_hkPropHidden, R16
	BNE  efnext
	TST  $const_hkPropEnumerable, R16
	BEQ  efnext
	MOVWU (R6), R14
	ADD  R14, R1, R15
	MOVBU (R15), R15
	CMP  $const_hkTagString, R15
	BNE  efnext
	STP.P (R3, R14), 16(R8)
efnext:
	ADD  $const_hkPropEntry, R6, R6
	SUB  $1, R7, R7
	SUB  $1, R5, R5
	B    efloop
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
	MOVD (R12), R14
	CMP  $const_hkKindString, R14
	BNE  convert
	MOVWU 8(R11), R3
	MOVWU 8(R12), R4
	ADD  R3, R1, R5
	ADD  R4, R1, R6
	MOVWU const_hkBody(R5), R7
	MOVWU const_hkBody(R6), R8
	CBZ  R7, right
	CBZ  R8, left
	ADD  R7, R8, R15
	CMP  $const_hkConsThreshold, R15
	BLO  flat
	// A rope: its length, its sides, and ASCII when both are known to be.
rebump:
	MOVD const_hkHeapNext(R1), R13
	ADD  $const_hkConsTotal, R13, R14
	MOVD const_hkHeapLimit(R1), R16
	CMP  R16, R14
	BHI  refill
	MOVD R14, const_hkHeapNext(R1)
	MOVD $const_hkConsHeader, R14
	MOVHU const_hkStrAux(R5), R7
	MOVHU const_hkStrAux(R6), R8
	AND  $const_hkAsciiMask, R7, R7
	AND  $const_hkAsciiMask, R8, R8
	CMP  $const_hkAsciiYes, R7
	BNE  store
	CMP  $const_hkAsciiYes, R8
	BNE  store
	ORR  $(const_hkAsciiYes<<16), R14, R14
store:
	ADD  R13, R1, R16
	MOVD R14, (R16)
	ORR  R3<<32, R15, R14
	MOVD R14, 8(R16)
	MOVD R4, 16(R16)
	B    answer
flat:
	// Both sides flat (a flattened rope's flat cell) and ASCII.
	MOVBU (R5), R14
	CMP  $const_hkTagConsString, R14
	BNE  lflat
	MOVWU const_hkConsRight(R5), R14
	CBNZ R14, handoff
	MOVWU const_hkConsLeft(R5), R14
	ADD  R14, R1, R5
lflat:
	MOVBU (R6), R14
	CMP  $const_hkTagConsString, R14
	BNE  rflat
	MOVWU const_hkConsRight(R6), R14
	CBNZ R14, handoff
	MOVWU const_hkConsLeft(R6), R14
	ADD  R14, R1, R6
rflat:
	MOVHU const_hkStrAux(R5), R14
	AND  $const_hkAsciiMask, R14, R14
	CMP  $const_hkAsciiYes, R14
	BNE  handoff
	MOVHU const_hkStrAux(R6), R14
	AND  $const_hkAsciiMask, R14, R14
	CMP  $const_hkAsciiYes, R14
	BNE  handoff
	// R16: the cell's size, the bytes rounded up to a word.
	ADD  $(const_hkStrCellBase+7), R15, R16
	AND  $0xFFFFFFFFFFFFFFF8, R16, R16
rebump2:
	MOVD const_hkHeapNext(R1), R13
	ADD  R16, R13, R14
	MOVD const_hkHeapLimit(R1), R3
	CMP  R3, R14
	BHI  refill2
	MOVD R14, const_hkHeapNext(R1)
	ADD  R13, R1, R14
	MOVD $const_hkStrHeader, R3
	ORR  R16<<32, R3, R3
	MOVD R3, (R14)
	ORR  R15<<32, R15, R3
	MOVD R3, 8(R14)
	ADD  $const_hkStrCellBase, R14, R14
	ADD  $const_hkStrBytes, R5, R5
	ADD  $const_hkStrBytes, R6, R6
lcopy:
	CBZ  R7, rcopy
	MOVBU.P 1(R5), R3
	MOVB.P R3, 1(R14)
	SUB  $1, R7, R7
	B    lcopy
rcopy:
	CBZ  R8, answer
	MOVBU.P 1(R6), R3
	MOVB.P R3, 1(R14)
	SUB  $1, R8, R8
	B    rcopy
answer:
	MOVD $const_hkKindString, R14
	STP  (R14, R13), (R10)
	JMP  (R17)
left:
	LDP  (R11), (R13, R14)
	STP  (R13, R14), (R10)
	JMP  (R17)
right:
	LDP  (R12), (R13, R14)
	STP  (R13, R14), (R10)
	JMP  (R17)
convert:
	// The right side is ToString'd into out slot 0, which stands for slot c from here on. A Number
	// is Number.prototype.toString's answer, entered as a call of it on slot c, returning to
	// handConcatConv with the operands in the scratch words.
	CBNZ R14, primitive
	MOVD R17, const_hkScratch0(R1)
	MOVD R9, const_hkScratch1(R1)
	MOVD $·handConcatConv(SB), R17
	MOVD R12, R3
	MOVD ZR, R9
	MOVD const_hkJitCore(R1), R4
	MOVD (const_hkGenNumberToString*8)(R4), R4
	JMP  (R4)
primitive:
	PRIMSTR(R12)
	OUTSLOT(R12)
	MOVD $const_hkKindString, R4
	STP  (R4, R3), (R12)
	B    again
refill:
	REFILL(rebump)
	B    handoff
refill2:
	REFILL(rebump2)
handoff:
	HANDOFF

// handConcatConv: where the Number's string returns to handConcat: the answer is its first
// instruction, the decline the ones after it, the handoff of the site handConcat was entered from; the
// rest takes the answer in out slot 0 for slot c and concatenates.
TEXT ·handConcatConv(SB), NOSPLIT|NOFRAME, $0-0
	B    answer
	MOVD const_hkScratch0(R1), R17
	HANDOFF
answer:
	MOVD const_hkScratch0(R1), R17
	MOVD const_hkScratch1(R1), R9
	SLOTS
	OUTSLOT(R12)
	B    ·handConcat(SB)

// handToString: OpToString of a Number, undefined, null or a Boolean, answered in out slot 0, which
// the template's landing copies into slot a. A Number is Number.prototype.toString's answer, entered as
// a call of it on slot b with no argument; the others are the realm's interned strings.
TEXT ·handToString(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $16, R9, R11
	AND  $0xFFFF, R11, R11
	ADD  R11<<4, R0, R11
	MOVD (R11), R14
	CBZ  R14, number
	PRIMSTR(R11)
	OUTSLOT(R5)
	MOVD $const_hkKindString, R4
	STP  (R4, R3), (R5)
	JMP  (R17)
number:
	MOVD R11, R3
	MOVD ZR, R9
	MOVD const_hkJitCore(R1), R4
	MOVD (const_hkGenNumberToString*8)(R4), R4
	JMP  (R4)
handoff:
	HANDOFF

// handConstruct: R[a] = new R[b+1](...R[b+2 .. b+2+c]): a host constructor whose flags name a
// constructing kernel (HandMapNew, HandSetNew) runs it with R3 the call's frame, as handCall enters a
// builtin, the selector's bit 0 saying construct. A JavaScript base constructor its table entry marks
// (FnTabFlagPlainCtor) gets this, an object of its own data "prototype", in slot b and runs as
// handCallJS calls, in its construct mode; the template takes the instance from slot b unless the
// constructor returned an object. A lazy function's prototype not yet made, and every other
// constructor, hand off.
TEXT ·handConstruct(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $16, R9, R3
	AND  $0xFFFF, R3, R3
	ADD  R3<<4, R0, R3
	MOVD 16(R3), R7
	CMP  $const_hkKindFunction, R7
	BNE  handoff
	MOVWU 24(R3), R4
	ADD  R4, R1, R4
	MOVWU const_hkObjInt(R4), R4
	CBZ  R4, handoff
	ADD  R4, R1, R4
	MOVBU (R4), R7
	CMP  $const_hkTagFuncCell, R7
	BNE  handoff
	MOVWU const_hkFuncKind(R4), R7
	CMP  $const_hkFuncKindHost, R7
	BNE  js
	MOVWU const_hkFuncFlags(R4), R7
	LSR  $const_hkNativeShift, R7, R7
	CBZ  R7, gocall
	SUB  $1, R7, R7
	CMP  $const_hkHandMapNew, R7
	BEQ  run
	CMP  $const_hkHandWeakMapNew, R7
	BEQ  run
	CMP  $const_hkHandWeakSetNew, R7
	BEQ  run
	CMP  $const_hkHandU8New, R7
	BEQ  run
	CMP  $const_hkHandArrayCtor, R7
	BEQ  run
	CMP  $const_hkHandPromiseCtor, R7
	BEQ  run
	CMP  $const_hkHandSetNew, R7
	BNE  handoff
run:
	ORR  $(1<<48), R9, R9
	MOVD const_hkJitCore(R1), R16
	MOVD (R16)(R7<<3), R16
	JMP  (R16)
gocall:
	// Any other host constructor Go makes in place (handGoCall).
	SUB  R1, R4, R7
	MOVD R7, const_hkScratch0(R1)
	ORR  $(1<<const_hkGoCallConstructBit), R9, R9
	MOVD R9, const_hkScratch1(R1)
	MOVD const_hkGoCall(R1), R16
	JMP  (R16)
js:
	CMP  $const_hkFuncKindJS, R7
	BNE  handoff
	MOVWU const_hkFuncFlags(R4), R7
	TST  $const_hkLazyTail, R7
	BNE  handoff
	MOVWU const_hkFuncTarget(R4), R5
	MOVWU const_hkFnTab+4(R1), R7
	CMP  R7, R5
	BHS  handoff
	MOVWU const_hkFnTab(R1), R6
	ADD  R1, R6, R6
	ADD  R5<<const_hkFnTabShift, R6, R6
	MOVD (R6), R7
	CBZ  R7, handoff
	MOVWU const_hkFuncFlags(R4), R7
	TBNZ $const_hkDerivedEnterBit, R7, derived
	MOVWU const_hkFnTabFlags(R6), R7
	TST  $const_hkFnPlainCtor, R7
	BEQ  handoff
	// R8: the prototype, the constructor's "prototype" entry among its direct ones or, past the end of
	// its cell (a function born with its length and name deferred has room for one), the first
	// extension block's, data and an object. R5 is the block, R10 its entry, R14 its end, R11 the
	// entries left.
	MOVWU 24(R3), R5
	ADD  R5, R1, R5
	MOVWU const_hkPrototypeKey(R1), R12
	ADD  $const_hkEntriesStart, R5, R10
	MOVWU const_hkCellSize(R5), R14
	ADD  R5, R14, R14
	MOVWU const_hkObjCount(R5), R11
protoscan:
	CBZ  R11, handoff
	ADD  $const_hkPropEntry, R10, R13
	CMP  R14, R13
	BHI  protonext
	MOVWU (R10), R13
	CMP  R12, R13
	BEQ  protofound
	ADD  $const_hkPropEntry, R10, R10
	SUB  $1, R11, R11
	B    protoscan
protonext:
	MOVWU 24(R3), R13
	ADD  R13, R1, R13
	CMP  R13, R5
	BNE  handoff
	MOVWU const_hkObjNext(R5), R5
	CBZ  R5, handoff
	ADD  R5, R1, R5
	ADD  $const_hkExtEntries, R5, R10
	ADD  $(const_hkExtEntries+const_hkExtProps*const_hkPropEntry), R5, R14
	B    protoscan
protofound:
	MOVWU 4(R10), R13
	TST  $(const_hkPropAccessor|const_hkPropHidden), R13
	BNE  handoff
	MOVD const_hkPropValue(R10), R13
	CMP  $const_hkKindObject, R13
	BEQ  protook
	CMP  $const_hkKindFunction, R13
	BNE  handoff
protook:
	MOVWU (const_hkPropValue+8)(R10), R8
	// The instance, as handNewObject births one, of that prototype, of the constructor's instance
	// capacity (value.FuncFlagCtorCapShift); before its first construct has taken it, Go does.
	MOVWU const_hkFuncFlags(R4), R12
	LSR  $const_hkCtorCapShift, R12, R12
	CBZ  R12, handoff
	MOVD $const_hkPropEntry, R16
	MUL  R16, R12, R16
	ADD  $const_hkEntriesStart, R16, R16
rebump:
	MOVD const_hkHeapNext(R1), R13
	ADD  R16, R13, R14
	MOVD const_hkHeapLimit(R1), R15
	CMP  R15, R14
	BHI  refill
	MOVD R14, const_hkHeapNext(R1)
	ADD  R13, R1, R14
	LSL  $32, R16, R15
	ORR  $const_hkTagObject, R15, R15
	MOVD R15, (R14)
	STP  (ZR, ZR), 8(R14)
	MOVD ZR, 24(R14)
	ADD  $const_hkEntriesStart, R14, R11
izero:
	MOVD ZR, (R11)
	ADD  $const_hkPropEntry, R11, R11
	SUB  $1, R12, R12
	CBNZ R12, izero
	MOVW R8, const_hkObjProto(R14)
	// The constructor's instance root (value.FuncCtorShapeOff), while it is still its prototype's.
	MOVWU const_hkFuncCtorShape(R4), R12
	CBZ  R12, ishaped
	ADD  R12, R1, R11
	MOVWU const_hkShapeProto(R11), R11
	CMPW R8, R11
	BNE  ishaped
	MOVW R12, const_hkObjShape(R14)
ishaped:
	MOVD $const_hkKindObject, R15
	STP  (R15, R13), (R3)
	STP  (R15, R13), const_hkScratch0(R1)
	LDP  16(R3), (R14, R15)
	STP  (R14, R15), const_hkScratch2(R1)
	ORR  $(1<<48), R9, R9
	B    ·handCallJS(SB)
derived:
	// A derived constructor whose returns give its result (value.FuncFlagDerivedEnter), of the running
	// realm: entered with this unbound (selector bit 50), handCallJS's frame keeping new.target, the
	// constructor; its instance is what super() binds.
	MOVBU const_hkFnTabFlags+1(R6), R7
	MOVBU const_hkRealm(R1), R11
	CMP  R11, R7
	BNE  handoff
	LDP  16(R3), (R14, R15)
	STP  (R14, R15), const_hkScratch2(R1)
	FMOVD R14, F5
	FMOVD R15, F6
	MOVD $const_hkKindMissing, R15
	STP  (R15, ZR), (R3)
	STP  (R15, ZR), const_hkScratch0(R1)
	ORR  $(1<<48), R9, R9
	ORR  $(1<<50), R9, R9
	B    ·handCallJS(SB)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

TEXT ·handMapNew(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $const_hkTagMapTable, R4
	MOVD $const_hkHTMapStride, R5
	MOVD $const_hkMapTableTotal, R6
	B    ·handCollectionNew(SB)

TEXT ·handSetNew(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $const_hkTagSetTable, R4
	MOVD $const_hkHTSetStride, R5
	MOVD $const_hkSetTableTotal, R6
	B    ·handCollectionNew(SB)

TEXT ·handWeakMapNew(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $const_hkTagWeakMapTable, R4
	MOVD $const_hkHTMapStride, R5
	MOVD $const_hkMapTableTotal, R6
	B    ·handCollectionNew(SB)

TEXT ·handWeakSetNew(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $const_hkTagWeakSetTable, R4
	MOVD $const_hkHTSetStride, R5
	MOVD $const_hkSetTableTotal, R6
	B    ·handCollectionNew(SB)

// handCollectionNew: new Map(), new Set(), new WeakMap() or new WeakSet() (R4 the table's tag, R5 its
// stride, R6 its cell's size) with no iterable (none, undefined or null), constructed (the selector's
// bit 0): an object of the constructor's own data "prototype" over an empty table of hkHTInitCap
// buckets and entries, as hostMapCtor's construct makes them, both bumped from the allocation buffer.
// new Map(m) and new Set(s) copy the table of m (s) when iterating it and adding each entry is
// unobservable (hand_amd64.s; R15 the realm's copy block). new Map(a) and new Set(a) of an array a
// read its elements when that is unobservable, all of it checked before anything is written, then
// insert each entry into a table with room for the length (hand_amd64.s; R16 the table's capacity,
// R9 the elements' ref). A call, any other iterable, a prototype found elsewhere and a full buffer
// hand off.
TEXT ·handCollectionNew(SB), NOSPLIT|NOFRAME, $0-0
	TBZ  $48, R9, handoff
	LSR  $32, R9, R7
	AND  $0xFFFF, R7, R7
	MOVD ZR, R9
	MOVD ZR, R16
	CBZ  R7, empty
	MOVD 32(R3), R7
	CMP  $const_hkKindUndef, R7
	BEQ  empty
	CMP  $const_hkKindNull, R7
	BEQ  empty
	CMP  $const_hkKindObject, R7
	BNE  handoff
	// R9: the table to copy, R6 its size; R15 the realm's copy block for it.
	MOVWU const_hkRealmProtos(R1), R15
	CBZW R15, handoff
	ADD  R15, R1, R15
	ADD  $const_hkCollMap, R15, R15
	CMP  $const_hkTagMapTable, R4
	BEQ  block
	ADD  $const_hkCollSize, R15, R15
	CMP  $const_hkTagSetTable, R4
	BNE  handoff
block:
	MOVWU 40(R3), R7
	ADD  R7, R1, R7
	MOVWU const_hkObjInt(R7), R10
	CBZW R10, handoff
	ADD  R10, R1, R10
	MOVBU (R10), R11
	CMP  $const_hkTagElements, R11
	BEQ  array
	MOVWU const_hkCollProto(R15), R10
	CBZW R10, handoff
	MOVWU const_hkObjProto(R7), R11
	CMPW R10, R11
	BNE  handoff
	MOVWU const_hkObjCount(R7), R11
	CBNZW R11, handoff
	MOVWU const_hkCollIterP(R15), R10
	ADD  R10, R1, R10
	MOVWU const_hkObjFlags(R10), R11
	MOVD $const_hkForOfPatched, R12
	TST  R12, R11
	BNE  handoff
	MOVWU const_hkObjInt(R7), R9
	CBZW R9, handoff
	ADD  R9, R1, R7
	MOVBU (R7), R11
	CMP  R4, R11
	BNE  handoff
	MOVWU const_hkHTStride(R7), R11
	CMP  R5, R11
	BNE  handoff
	MOVWU const_hkHTSize(R7), R11
	MOVWU const_hkHTUsed(R7), R12
	CMPW R11, R12
	BNE  handoff
	MOVWU 4(R7), R6
	B    proto
array:
	// R7: the array, R10 its elements (addresses), R15 the copy block.
	MOVWU const_hkRealmProtos(R1), R11
	ADD  R11, R1, R11
	MOVWU const_hkCollArrProto(R11), R12
	CBZW R12, handoff
	MOVWU const_hkObjProto(R7), R13
	CMPW R12, R13
	BNE  handoff
	MOVWU const_hkObjCount(R7), R13
	CBNZW R13, handoff
	MOVWU const_hkCollArrIterP(R11), R13
	ADD  R13, R1, R14
	MOVWU const_hkObjFlags(R14), R14
	TST  $const_hkForOfLatches, R14
	BNE  handoff
	MOVWU const_hkCollArrIteratorP(R11), R14
	MOVWU const_hkCollArrObjectP(R11), R11
achain:
	ADD  R13, R1, R8
	MOVWU const_hkObjProto(R8), R13
	CBZW R13, asource
	CMPW R14, R13
	BEQ  achain
	CMPW R11, R13
	BEQ  achain
	B    handoff
asource:
	// R13: the length; R14 the format; R12 the array prototype of a Map's entries.
	MOVWU const_hkElemLength(R10), R13
	MOVWU const_hkElemCap(R10), R14
	CMP  R14, R13
	BHI  handoff
	CMP  $const_hkCollNewMax, R13
	BHI  handoff
	MOVBU const_hkElemFmt(R10), R14
	CMP  $const_hkElemFmtHoley, R14
	BLS  afmt
	CMP  $const_hkElemFmtDouble, R14
	BNE  handoff
afmt:
	MOVD ZR, R8
aloop:
	CMP  R13, R8
	BEQ  avalid
	CMP  $const_hkElemFmtDouble, R14
	BEQ  adouble
	LSL  $4, R8, R9
	ADD  R10, R9, R9
	MOVD const_hkElemSlots(R9), R7
	MOVD const_hkElemSlots+8(R9), R11
	CMP  $const_hkTagMapTable, R4
	BNE  akey
	// A Map's entry: an array of the prototype whose elements 0 and 1 are present.
	CMP  $const_hkKindObject, R7
	BNE  handoff
	ADD  R11, R1, R11
	MOVWU const_hkObjProto(R11), R7
	CMPW R12, R7
	BNE  handoff
	MOVWU const_hkObjInt(R11), R7
	CBZW R7, handoff
	ADD  R7, R1, R7
	MOVBU (R7), R9
	CMP  $const_hkTagElements, R9
	BNE  handoff
	MOVWU const_hkElemLength(R7), R9
	CMP  $2, R9
	BLO  handoff
	MOVWU const_hkElemCap(R7), R9
	CMP  $2, R9
	BLO  handoff
	MOVBU const_hkElemFmt(R7), R9
	CMP  $const_hkElemFmtDouble, R9
	BEQ  anext
	CMP  $const_hkElemFmtHoley, R9
	BHI  handoff
	MOVD const_hkElemSlots+16(R7), R9
	CMP  $const_hkKindMissing, R9
	BEQ  handoff
	CMP  $const_hkKindElemDesc, R9
	BEQ  handoff
	LDP  const_hkElemSlots(R7), (R9, R11)
	MOVD R9, R7
akey:
	// The key, R7 its kind and R11 its payload: present, and one the kernel hashes.
	CMP  $const_hkKindMissing, R7
	BEQ  handoff
	CMP  $const_hkKindElemDesc, R7
	BEQ  handoff
	CMP  $const_hkKindBigInt, R7
	BEQ  handoff
	CMP  $const_hkKindSmi, R7
	BEQ  handoff
	CMP  $const_hkKindString, R7
	BNE  anext
	ADD  R11, R1, R9
	MOVBU (R9), R7
	CMP  $const_hkTagConsString, R7
	BNE  anext
	MOVWU const_hkConsRight(R9), R7
	CBNZ R7, handoff
	B    anext
adouble:
	// Unboxed numbers are keys of a Set and never an entry.
	CMP  $const_hkTagMapTable, R4
	BEQ  handoff
anext:
	ADD  $1, R8, R8
	B    aloop
avalid:
	// R16: the capacity, a power of two holding the length; R6 the table's size, R9 the elements' ref.
	MOVD $const_hkHTInitCap, R16
acap:
	CMP  R13, R16
	BHS  acapok
	LSL  $1, R16, R16
	B    acap
acapok:
	ADD  $8, R5, R6
	MUL  R16, R6, R6
	ADD  $const_hkCollTableBase, R6, R6
	SUB  R1, R10, R9
	B    proto
empty:
proto:
	// R8: the constructor's own "prototype" (its direct block), an object.
	MOVWU const_hkPrototypeKey(R1), R11
	CBZ  R11, handoff
	MOVWU 24(R3), R7
	ADD  R7, R1, R7
	MOVWU const_hkObjCount(R7), R10
	CMP  $const_hkFnDirect, R10
	BLS  scan
	MOVD $const_hkFnDirect, R10
scan:
	ADD  $const_hkEntriesStart, R7, R12
look:
	CBZ  R10, handoff
	MOVWU (R12), R13
	CMP  R11, R13
	BEQ  found
	ADD  $const_hkPropEntry, R12, R12
	SUB  $1, R10, R10
	B    look
found:
	MOVWU 4(R12), R13
	MOVD $const_hkPropNotData, R14
	TST  R14, R13
	BNE  handoff
	MOVD const_hkPropValue(R12), R13
	CMP  $const_hkKindObject, R13
	BNE  handoff
	MOVWU const_hkPropValue+8(R12), R8
	CBZ  R9, alloc
	// A copy's or an array's adder: the new object's prototype is the block's, whose "set" ("add") entry still holds
	// the intrinsic.
	MOVWU const_hkCollProto(R15), R10
	CMPW R8, R10
	BNE  handoff
	MOVWU const_hkCollProbe(R15), R10
	ADD  R10, R1, R10
	MOVWU const_hkCollKey(R15), R11
	MOVWU const_hkProbeName(R10), R12
	CMPW R11, R12
	BNE  handoff
	MOVWU const_hkProbeFlags(R10), R12
	MOVD $const_hkPropNotData, R11
	TST  R11, R12
	BNE  handoff
	MOVD const_hkProbeValue(R10), R12
	CMP  $const_hkKindFunction, R12
	BNE  handoff
	MOVWU const_hkCollFn(R15), R11
	MOVWU const_hkProbeValue+8(R10), R12
	CMPW R11, R12
	BNE  handoff
alloc:
	// R13: the object, R14 the table.
rebump:
	MOVD const_hkHeapNext(R1), R13
	ADD  $const_hkExoObjTotal, R13, R14
	ADD  R6, R14, R15
	MOVD const_hkHeapLimit(R1), R7
	CMP  R7, R15
	BHI  refill
	MOVD R15, const_hkHeapNext(R1)
	ADD  R13, R1, R7
	MOVD $const_hkExoObjHeader, R10
	MOVD R10, (R7)
	STP  (ZR, ZR), 8(R7)
	MOVD ZR, 24(R7)
	ADD  $const_hkEntriesStart, R7, R10
	MOVD $const_hkExoDirect, R12
zero:
	MOVD ZR, (R10)
	ADD  $const_hkPropEntry, R10, R10
	SUB  $1, R12, R12
	CBNZ R12, zero
	MOVW R8, const_hkObjProto(R7)
	MOVW R14, const_hkObjInt(R7)
	ADD  R14, R1, R7
	ORR  R6<<32, R4, R10
	MOVD R10, (R7)
	ADD  $8, R7, R10
	LSR  $3, R6, R12
	SUB  $1, R12, R12
	CBNZ R16, tzero
	CBZ  R9, tzero
	// A copy: the source's body, its buckets, entries and chains, word for word.
	ADD  R9, R1, R15
	ADD  $8, R15, R15
tcopy:
	MOVD.P 8(R15), R11
	MOVD.P R11, 8(R10)
	SUB  $1, R12, R12
	CBNZ R12, tcopy
	B    done
	// The table: its header and body zeroed, then its capacity (R16, or hkHTInitCap), bucket count and
	// stride, the buckets empty.
tzero:
	MOVD.P ZR, 8(R10)
	SUB  $1, R12, R12
	CBNZ R12, tzero
	MOVD R16, R15
	CBNZ R16, tcap
	MOVD $const_hkHTInitCap, R15
tcap:
	MOVW R15, const_hkHTDataCap(R7)
	MOVW R15, const_hkHTBucketCnt(R7)
	MOVW R5, const_hkHTStride(R7)
	MOVD $-1, R10
	ADD  $const_hkHTBuckets, R7, R12
buckets:
	MOVW.P R10, 4(R12)
	SUB  $1, R15, R15
	CBNZ R15, buckets
done:
	CBNZ R16, fill
	OUTSLOT(R7)
	MOVD $const_hkKindObject, R10
	STP  (R10, R13), (R7)
	JMP  (R17)
fill:
	// The array's entries in order, as handTable's set makes them: R5 the table, R6 its stride, R9 the
	// elements, R3 the index; hkScratch0 keeps the object, hkScratch2 and hkScratch3 a Map's value, R10
	// and R11 the key.
	MOVD R13, const_hkScratch0(R1)
	MOVD R5, R6
	MOVD R7, R5
	ADD  R9, R1, R9
	MOVD ZR, R3
floop:
	MOVWU const_hkElemLength(R9), R4
	CMP  R4, R3
	BEQ  fdone
	MOVBU const_hkElemFmt(R9), R7
	CMP  $const_hkElemFmtDouble, R7
	BEQ  fdouble
	LSL  $4, R3, R7
	ADD  R9, R7, R7
	LDP  const_hkElemSlots(R7), (R10, R11)
	B    fgot
fdouble:
	LSL  $3, R3, R7
	ADD  R9, R7, R7
	MOVD ZR, R10
	MOVD const_hkElemSlots8(R7), R11
fgot:
	CMP  $const_hkHTMapStride, R6
	BNE  fkey
	ADD  R11, R1, R7
	MOVWU const_hkObjInt(R7), R7
	ADD  R7, R1, R7
	MOVBU const_hkElemFmt(R7), R4
	CMP  $const_hkElemFmtDouble, R4
	BEQ  fpair
	LDP  const_hkElemSlots+16(R7), (R4, R8)
	STP  (R4, R8), const_hkScratch2(R1)
	LDP  const_hkElemSlots(R7), (R10, R11)
	B    fkey
fpair:
	MOVD ZR, R4
	MOVD const_hkElemSlots8+8(R7), R8
	STP  (R4, R8), const_hkScratch2(R1)
	MOVD ZR, R10
	MOVD const_hkElemSlots8(R7), R11
fkey:
	CBZ  R10, fnumber
	CMP  $const_hkKindString, R10
	BEQ  fstring
	MOVD $const_hkMix64, R14
	EOR  R10>>33, R10, R12
	MUL  R14, R12, R12
	EOR  R12>>33, R12, R12
	EOR  R11>>33, R11, R13
	MUL  R14, R13, R13
	EOR  R13>>33, R13, R13
	EOR  R13, R12, R12
	B    fbucket
fnumber:
	FMOVD R11, F0
	FCMPD F0, F0
	BVS  fnan
	FCMPD $(0.0), F0
	BNE  fbits
	MOVD ZR, R11
	MOVD ZR, R12
	B    fbucket
fnan:
	MOVD $0x7ff80000, R12
	B    fbucket
fbits:
	MOVD $const_hkMix64, R14
	EOR  R11>>33, R11, R12
	MUL  R14, R12, R12
	EOR  R12>>33, R12, R12
	B    fbucket
fstring:
	ADD  R11, R1, R13
	MOVBU (R13), R14
	CMP  $const_hkTagConsString, R14
	BNE  fsflat
	MOVWU const_hkConsLeft(R13), R11
	ADD  R11, R1, R13
fsflat:
	MOVWU const_hkBody(R13), R14
	ADD  $const_hkStrBytes, R13, R15
	MOVD $const_hkFNVBasis, R12
	MOVD $const_hkFNVPrime, R7
ffnv:
	CBZ  R14, fbucket
	MOVBU.P 1(R15), R8
	EORW R8, R12, R12
	MULW R7, R12, R12
	SUB  $1, R14, R14
	B    ffnv
fbucket:
	// R13: the bucket's address, R8 its chain's head, R7 the data region, R14 the chains.
	MOVWU const_hkHTBucketCnt(R5), R7
	SUB  $1, R7, R8
	AND  R8, R12, R12
	ADD  $const_hkHTBuckets, R5, R13
	ADD  R12<<2, R13, R13
	MOVD R13, const_hkScratch1(R1)
	MOVWU (R13), R8
	LSL  $2, R7, R7
	ADD  $(const_hkHTHeaderSize+7), R7, R7
	AND  $0xFFFFFFFFFFFFFFF8, R7, R7
	ADD  R5, R7, R7
	ADD  $const_hkBody, R7, R7
	MOVWU const_hkHTDataCap(R5), R14
	MADD R6, R7, R14, R14
fchain:
	// R8: the entry's index, R15 its address.
	ADDW $1, R8, R15
	CBZW R15, fabsent
	MADD R6, R7, R8, R15
	MOVD (R15), R4
	CMP  R4, R10
	BNE  fnextlink
	MOVD 8(R15), R4
	CMP  R4, R11
	BEQ  fhit
	CBZ  R10, fnumeq
	CMP  $const_hkKindString, R10
	BEQ  fstreq
	B    fnextlink
fnumeq:
	// Two Numbers with other bits are SameValueZero only as two NaNs.
	FMOVD R4, F1
	FCMPD F1, F1
	BVC  fnextlink
	FCMPD F0, F0
	BVS  fhit
	B    fnextlink
fstreq:
	// R4: the stored string, flat as every one this loop stores is; R12 the key's cell. R6 and R14
	// serve the compare and are restored after.
	ADD  R4, R1, R4
	ADD  R11, R1, R12
	MOVHU const_hkStrAux(R12), R6
	MOVHU const_hkStrAux(R4), R14
	AND  R14, R6, R6
	AND  $const_hkStrInterned, R6, R6
	CBNZ R6, funequal
	MOVWU const_hkBody(R12), R6
	MOVWU const_hkBody(R4), R14
	CMP  R14, R6
	BNE  funequal
	ADD  $const_hkStrBytes, R12, R12
	ADD  $const_hkStrBytes, R4, R4
fcmp8:
	CMP  $8, R6
	BLO  fcmp1
	MOVD.P 8(R12), R14
	MOVD.P 8(R4), R13
	CMP  R13, R14
	BNE  funequal
	SUB  $8, R6, R6
	B    fcmp8
fcmp1:
	CBZ  R6, fequal
	MOVBU.P 1(R12), R14
	MOVBU.P 1(R4), R13
	CMP  R13, R14
	BNE  funequal
	SUB  $1, R6, R6
	B    fcmp1
fequal:
	MOVWU const_hkHTStride(R5), R6
	B    fhit
funequal:
	MOVWU const_hkHTStride(R5), R6
	MOVWU const_hkHTDataCap(R5), R14
	MADD R6, R7, R14, R14
fnextlink:
	MOVWU (R14)(R8<<2), R8
	B    fchain
fhit:
	// A Map's value is overwritten, a Set has nothing to write.
	CMP  $const_hkHTMapStride, R6
	BNE  fnext
	LDP  const_hkScratch2(R1), (R4, R13)
	STP  (R4, R13), 16(R15)
	B    fnext
fabsent:
	MOVWU const_hkHTUsed(R5), R8
	MADD R6, R7, R8, R15
	STP  (R10, R11), (R15)
	CMP  $const_hkHTMapStride, R6
	BNE  flink
	LDP  const_hkScratch2(R1), (R4, R13)
	STP  (R4, R13), 16(R15)
flink:
	MOVD const_hkScratch1(R1), R13
	MOVWU (R13), R4
	MOVW R4, (R14)(R8<<2)
	MOVW R8, (R13)
	ADD  $1, R8, R8
	MOVW R8, const_hkHTUsed(R5)
	MOVWU const_hkHTSize(R5), R4
	ADD  $1, R4, R4
	MOVW R4, const_hkHTSize(R5)
fnext:
	ADD  $1, R3, R3
	B    floop
fdone:
	OUTSLOT(R7)
	MOVD $const_hkKindObject, R10
	MOVD const_hkScratch0(R1), R13
	STP  (R10, R13), (R7)
	JMP  (R17)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handNewRegExp: R[a] = the RegExp object a literal evaluates to, as reLitObject makes it: an object of
// the realm's %RegExp.prototype% over the literal's shared cell, found in the VM's literal table by the
// pattern and flags constants b and c, with its own lastIndex 0. A literal the table lacks, a realm
// with no table or no %RegExp.prototype% and a full buffer hand off.
TEXT ·handNewRegExp(SB), NOSPLIT|NOFRAME, $0-0
	SLOTA
	MOVWU const_hkRealmProtos(R1), R12
	CBZW R12, handoff
	ADD  R12, R1, R12
	MOVWU const_hkReLit(R12), R13
	CBZW R13, handoff
	ADD  R13, R1, R13
	LSR  $16, R9, R3
	AND  $0xFFFF, R3, R3
	ADD  R3<<4, R2, R3
	MOVWU 8(R3), R3
	LSR  $32, R9, R4
	AND  $0xFFFF, R4, R4
	ADD  R4<<4, R2, R4
	MOVWU 8(R4), R4
	// R5: value.ReLitHash(R3, R4), then the slot index.
	MOVW $const_hkReLitHashK, R5
	MULW R5, R3, R5
	EORW R4, R5, R5
	EORW R5>>15, R5, R5
	MOVWU const_hkReLitMask(R13), R6
probe:
	ANDW R6, R5, R5
	ADD  R5<<1, R5, R7
	ADD  R7<<2, R13, R7
	MOVWU const_hkReLitSlots(R7), R8
	CMPW R3, R8
	BNE  other
	MOVWU const_hkReLitSlots+4(R7), R8
	CMPW R4, R8
	BEQ  hit
	B    next
other:
	CBZW R8, handoff
next:
	ADDW $1, R5, R5
	B    probe
hit:
	MOVWU const_hkReLitSlots+const_hkReLitCell(R7), R7
	MOVWU const_hkReProto(R12), R8
	CBZW R8, handoff
	MOVWU const_hkReLitLast(R13), R6
	CBZW R6, handoff
rebump:
	MOVD const_hkHeapNext(R1), R3
	ADD  $const_hkExoObjTotal, R3, R4
	MOVD const_hkHeapLimit(R1), R5
	CMP  R5, R4
	BHI  refill
	MOVD R4, const_hkHeapNext(R1)
	ADD  R3, R1, R4
	MOVD $const_hkExoObjHeader, R5
	MOVD $1, R13
	STP  (R5, R13), (R4) // the header; one property, no object flags
	STP  (ZR, ZR), 16(R4)
	MOVW R8, const_hkObjProto(R4)
	MOVW R7, const_hkObjInt(R4)
	MOVD $const_hkPropWritable, R5
	ORR  R5<<32, R6, R5
	MOVD $const_hkKindNumber, R6
	STP  (R5, R6), const_hkEntriesStart(R4)
	MOVD ZR, const_hkEntriesStart+const_hkPropValue+8(R4)
	MOVD $const_hkKindObject, R5
	STP  (R5, R3), (R10)
	JMP  (R17)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handFuncIs: R[a] = Bool(R[b] is an ordinary JavaScript function whose code is flat function
// c|selector<<16), the guard of a spliced call (vm.funcRuns).
TEXT ·handFuncIs(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVD ZR, R13
	MOVD (R11), R14
	CMP  $const_hkKindFunction, R14
	BNE  answer
	MOVWU 8(R11), R14
	ADD  R14, R1, R14
	MOVWU const_hkObjInt(R14), R14
	CBZ  R14, answer
	ADD  R14, R1, R14
	MOVBU (R14), R15
	CMP  $const_hkTagFuncCell, R15
	BNE  answer
	MOVWU const_hkFuncKind(R14), R15
	CMP  $const_hkFuncKindJS, R15
	BNE  answer
	MOVWU const_hkFuncTarget(R14), R15
	LSR  $32, R9, R16
	AND  $0xFFFF, R16, R16
	LSR  $48, R9, R7
	AND  $0xFF, R7, R7
	ORR  R7<<16, R16, R16
	CMP  R16, R15
	CSET EQ, R13
answer:
	MOVD $const_hkKindBool, R14
	STP  (R14, R13), (R10)
	JMP  (R17)

// handArrayPlainLen: R[a] = the length of the array in slot b, -1 for anything else (arrayPlainLen):
// a holey-format array's slots below the length are scanned, a hole or an element descriptor answering -1.
TEXT ·handArrayPlainLen(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVD (R11), R13
	SUB  $const_hkKindObject, R13, R13
	CMP  $1, R13
	BHI  none
	MOVWU 8(R11), R13
	ADD  R13, R1, R13
	MOVWU const_hkObjInt(R13), R13
	CBZ  R13, none
	ADD  R13, R1, R13
	MOVBU (R13), R14
	CMP  $const_hkTagElements, R14
	BNE  none
	MOVWU const_hkElemLength(R13), R14
	MOVWU const_hkElemCap(R13), R15
	CMP  R15, R14
	BHI  none
	MOVBU const_hkElemFmt(R13), R15
	TST  $const_hkElemHoley, R15
	BEQ  plain
	ADD  $const_hkElemSlots, R13, R15
	MOVD R14, R16
scan:
	CBZ  R16, plain
	MOVD (R15), R7
	CMP  $const_hkKindMissing, R7
	BEQ  none
	CMP  $const_hkKindElemDesc, R7
	BEQ  none
	ADD  $16, R15
	SUB  $1, R16
	B    scan
plain:
	SCVTFD R14, F0
	MOVD ZR, (R10)
	FMOVD F0, 8(R10)
	JMP  (R17)
none:
	MOVD ZR, (R10)
	MOVD $const_hkNumMinusOne, R13
	MOVD R13, 8(R10)
	JMP  (R17)

// handForOfGuard: R[a] = Bool(a for-of over R[b] may take the indexed fast path), R15 the module's
// for-of table cell (vm.forOfArrayFastEligible): a genuine array of the table's Array.prototype, the
// iterator protocol's latches clear on %ArrayIteratorPrototype% and its chain the intrinsic one. An
// array of another realm's %Array.prototype% (a watched array) is on the same terms: every realm's
// mirror bits are set together, and a reparented prototype of any realm's protocol latches them. An
// unarmed table, another watched prototype and an array with own properties, where the bytecode tier
// looks for an own @@iterator, hand off.
TEXT ·handForOfGuard(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	ADD  R15, R1, R15
	MOVWU const_hkForOfArmed(R15), R13
	CBZ  R13, handoff
	MOVD ZR, R12
	MOVD (R11), R13
	CMP  $const_hkKindObject, R13
	BNE  answer
	MOVWU 8(R11), R13
	ADD  R13, R1, R13
	MOVWU const_hkObjInt(R13), R14
	CBZ  R14, answer
	ADD  R14, R1, R14
	MOVBU (R14), R14
	CMP  $const_hkTagElements, R14
	BEQ  array
	CMP  $const_hkTagArrayDict, R14
	BNE  answer
array:
	MOVWU const_hkObjProto(R13), R14
	MOVWU const_hkForOfArrayProto(R15), R16
	CMP  R16, R14
	BNE  foreign
same:
	MOVWU const_hkObjCount(R13), R14
	CBNZ R14, handoff
	MOVWU const_hkForOfIterProto(R15), R13
	ADD  R13, R1, R14
	MOVWU const_hkObjFlags(R14), R14
	TST  $const_hkForOfLatches, R14
	BNE  answer
	MOVWU const_hkForOfIteratorP(R15), R16
	MOVWU const_hkForOfObjectP(R15), R15
chain:
	ADD  R13, R1, R14
	MOVWU const_hkObjProto(R14), R13
	CBZ  R13, yes
	CMP  R16, R13
	BEQ  chain
	CMP  R15, R13
	BEQ  chain
	B    answer
yes:
	MOVD $1, R12
answer:
	MOVD $const_hkKindBool, R13
	MOVD R13, (R10)
	MOVD R12, 8(R10)
	JMP  (R17)
foreign:
	// Another prototype: another realm's %Array.prototype% (watched, an array) is pristine on the same
	// latches; a subclass's prototype is no.
	ADD  R14, R1, R14
	MOVWU const_hkObjFlags(R14), R16
	TST  $const_hkObjWatched, R16
	BEQ  answer
	MOVWU const_hkObjInt(R14), R16
	CBZ  R16, handoff
	ADD  R16, R1, R16
	MOVBU (R16), R16
	CMP  $const_hkTagElements, R16
	BEQ  same
handoff:
	HANDOFF

// handArrayMethodGuard: R[a] = Bool(reading the method whose words start at byte c of the for-of
// table cell, R15, off R[b] gives the intrinsic: vm.arrayMethodPristine): a genuine array of the
// table's Array.prototype and the prototype's recorded entry still the method's data property holding
// the intrinsic. Selector 1 is map's, whose species must be the default too: X3 the slice row of the
// fold table cell, whose recorded entries are read as vm.arraySpeciesDefaultFold reads them (S1-S6),
// and whose Array.prototype must be the table's. An unarmed method, an array with own properties,
// and an entry that no longer matches (moved, or changed: the bytecode tier reads it live) hand off.
TEXT ·handArrayMethodGuard(SB), NOSPLIT|NOFRAME, $0-0
	SLOTA
	LSR  $16, R9, R11
	AND  $0xFFFF, R11, R11
	ADD  R11<<4, R0, R11
	LSR  $32, R9, R12
	AND  $0xFFFF, R12, R12
	ADD  R15, R12, R12
	ADD  R12, R1, R12
	MOVWU const_hkMethodProbe(R12), R13
	CBZ  R13, handoff
	ADD  R13, R1, R13
	ADD  R15, R1, R15
	MOVWU const_hkForOfArrayProto(R15), R16
	CBZ  R16, handoff
	MOVD ZR, R15
	MOVD (R11), R14
	CMP  $const_hkKindObject, R14
	BNE  answer
	MOVWU 8(R11), R14
	ADD  R14, R1, R14
	MOVWU const_hkObjInt(R14), R11
	CBZ  R11, answer
	ADD  R11, R1, R11
	MOVBU (R11), R11
	CMP  $const_hkTagElements, R11
	BEQ  array
	CMP  $const_hkTagArrayDict, R11
	BNE  answer
array:
	MOVWU const_hkObjProto(R14), R11
	CMP  R16, R11
	BNE  answer
	MOVWU const_hkObjCount(R14), R11
	CBNZ R11, handoff
	MOVWU const_hkMethodKey(R12), R11
	MOVWU const_hkProbeName(R13), R14
	CMP  R11, R14
	BNE  handoff
	MOVWU const_hkProbeFlags(R13), R14
	TST  $const_hkPropNotData, R14
	BNE  handoff
	MOVD const_hkProbeValue(R13), R14
	SUB  $const_hkKindObject, R14, R14
	CMP  $1, R14
	BHI  handoff
	MOVWU const_hkMethodFn(R12), R11
	MOVWU const_hkProbeValue+8(R13), R14
	CMP  R11, R14
	BNE  handoff
	TBZ  $48, R9, yes
	ADD  R3, R1, R3
	MOVWU const_hkSliceArrayProto(R3), R11
	CMP  R16, R11
	BNE  handoff
	MOVWU const_hkSliceCtorEntry(R3), R11
	CBZ  R11, handoff
	ADD  R11, R1, R11
	MOVWU const_hkProbeName(R11), R12
	MOVWU const_hkSliceCtorKey(R3), R13
	CMP  R13, R12
	BNE  handoff
	MOVWU const_hkProbeFlags(R11), R12
	TST  $const_hkSpeciesBad, R12
	BNE  handoff
	MOVD const_hkProbeValue(R11), R12
	CMP  $const_hkKindFunction, R12
	BNE  handoff
	MOVWU const_hkProbeValue+8(R11), R12
	MOVWU const_hkSliceArrayCtor(R3), R13
	CMP  R13, R12
	BNE  handoff
	MOVWU const_hkSliceSpecEntry(R3), R11
	CBZ  R11, handoff
	ADD  R11, R1, R11
	MOVWU const_hkProbeName(R11), R12
	MOVWU const_hkSliceSpecKey(R3), R13
	CMP  R13, R12
	BNE  handoff
	MOVWU const_hkProbeFlags(R11), R12
	AND  $const_hkSpeciesBad, R12, R12
	CMP  $const_hkPropAccessor, R12
	BNE  handoff
	MOVWU const_hkProbeValue+8(R11), R12
	ADD  R12, R1, R12
	MOVD const_hkAccGetter(R12), R13
	CMP  $const_hkKindFunction, R13
	BNE  handoff
	MOVWU const_hkAccGetter+8(R12), R13
	MOVWU const_hkSliceSpecGetter(R3), R14
	CMP  R14, R13
	BNE  handoff
yes:
	MOVD $1, R15
answer:
	MOVD $const_hkKindBool, R14
	MOVD R14, (R10)
	MOVD R15, 8(R10)
	JMP  (R17)
handoff:
	HANDOFF

// handGetterCall: R[a] = the getter of the accessor entry R10 a property read of R[b] found, called
// with this R[b] and no arguments as handCall calls: a JavaScript function with code, direct-callable,
// of the running realm, that takes no argument count or rest array. Its call record resumes at the
// read's landing (GetterLanding from R17), which takes the result from the out slot. Anything else
// hands off, as handCall's checks do. With the ops' hkOpsGlobal bit (handGetGlobal), R4 is the
// accessor cell of a global and this the global object; such a getter of another realm hands off.
TEXT ·handGetterCall(SB), NOSPLIT|NOFRAME, $0-0
	TBNZ $const_hkOpsGlobal, R9, acc
	MOVWU const_hkPropValue+8(R10), R4
acc:
	ADD  R4, R1, R4
	MOVD const_hkBody(R4), R7
	CMP  $const_hkKindFunction, R7
	BNE  handoff
	MOVWU const_hkBody+8(R4), R16
	ADD  R16, R1, R4
	MOVWU const_hkObjFlags(R4), R5
	LSRW $const_hkFuncIDShift, R5, R5
	CBZW R5, fcell
	SUBW $1, R5, R5
fnid:
	MOVWU const_hkFnTab+4(R1), R7
	CMP  R7, R5
	BHS  handoff
	MOVWU const_hkFnTab(R1), R6
	ADD  R1, R6, R6
	ADD  R5<<const_hkFnTabShift, R6, R6
	MOVD (R6), R7
	CBZ  R7, handoff
	MOVWU const_hkFnTabFlags(R6), R10
	MOVD $const_hkGetterNoCall, R7
	TST  R7, R10
	BNE  handoff
	MOVBU const_hkFnTabFlags+1(R6), R7
	MOVBU const_hkRealm(R1), R11
	CMP  R11, R7
	BNE  xrealm
	// A getter whose code only returns an upvalue (FnTabUpvalShift) answers its box's value with no
	// frame; its upvalue still in its dead zone is called, to throw.
	LSRW $const_hkFnUpvalShift, R10, R7
	CBNZW R7, upval
call:
	// The callee's record word1: the read's landing in the caller's code, and dst.
	MOVWU const_hkCurrent+4(R1), R11
	MOVWU const_hkFnTab(R1), R7
	ADD  R1, R7, R7
	ADD  R11<<const_hkFnTabShift, R7, R7
	MOVD (R7), R7
	ADD  $const_hkGetterLanding, R17, R14
	SUB  R7, R14, R14
	AND  $0xFFFF, R9, R7
	ORR  R7<<32, R14, R14
this:
	// this: the receiver.
	TBNZ $const_hkOpsGlobal, R9, thisglob
	LSR  $16, R9, R3
	AND  $0xFFFF, R3, R3
	ADD  R3<<4, R0, R3
	TBNZ $0, R10, thisraw
	MOVD (R3), R7
	CMP  $const_hkKindObject, R7
	BEQ  thisraw
	CMP  $const_hkKindFunction, R7
	BEQ  thisraw
	CMP  $const_hkKindUndef, R7
	BEQ  thisglob
	CMP  $const_hkKindNull, R7
	BNE  xhandoff
thisglob:
	MOVD $const_hkKindObject, R12
	MOVD const_hkGlobalVal(R1), R13
	B    frame
thisraw:
	LDP  (R3), (R12, R13)
frame:
	MOVD const_hkStackSP(R1), R8
	MOVWU const_hkFnTabFrame(R6), R7
	ADD  R8, R7, R7
	MOVD const_hkStackLimit(R1), R11
	CMP  R11, R7
	BHI  xhandoff
	// No way back from here: the frame, as mem.PushFrame writes it.
	MOVD R7, const_hkStackSP(R1)
	ADD  R8, R1, R11
	MOVW R8, (R11)
	MOVWU const_hkFnTabFrame(R6), R7
	SUB  $const_hkFrameHeader, R7, R7
	LSR  $4, R7, R7
	MOVW R7, 4(R11)
	ADD  $const_hkFrameHeader, R11, R11
	// Every parameter undefined.
	MOVD R11, R7
	MOVWU const_hkFnTabParams(R6), R10
	CBZ  R10, zero
	MOVD $const_hkKindUndef, R9
undef:
	STP  (R9, ZR), (R7)
	ADD  $16, R7, R7
	SUB  $1, R10, R10
	CBNZ R10, undef
zero:
	MOVWU const_hkFnTabFlags(R6), R10
	TBNZ $1, R10, meta
	// R7 is past the parameters: R10 the bytes from there to the zero count's end.
	MOVWU const_hkFnTabZero(R6), R9
	ADD  R9, R11, R9
	SUBS R7, R9, R10
	BLE  meta
	// Four slots a step, then the last three again, which covers the one to three left; fewer
	// than four in all, one at a time.
	SUBS $64, R10, R10
	BLT  zslots
zloop:
	STP  (ZR, ZR), (R7)
	STP  (ZR, ZR), 16(R7)
	STP  (ZR, ZR), 32(R7)
	STP  (ZR, ZR), 48(R7)
	ADD  $64, R7, R7
	SUBS $64, R10, R10
	BGE  zloop
	ADD  R10, R7, R7
	STP  (ZR, ZR), 16(R7)
	STP  (ZR, ZR), 32(R7)
	STP  (ZR, ZR), 48(R7)
	B    meta
zslots:
	ADDS $64, R10, R10
zslot:
	STP.P (ZR, ZR), 16(R7)
	SUBS $16, R10, R10
	BNE  zslot
meta:
	// The record (caller frame and function, the landing and dst), this, the getter.
	MOVWU const_hkFnTabMeta(R6), R10
	ADD  R10, R11, R10
	MOVD const_hkCurrent(R1), R9
	STP  (R9, R14), (R10)
	STP  (R12, R13), 16(R10)
	MOVD $const_hkKindFunction, R9
	STP  (R9, R16), 32(R10)
	ORR  R5<<32, R8, R9
	MOVD R9, const_hkCurrent(R1)
	MOVD R11, R0
	MOVWU const_hkFnTabConsts(R6), R2
	ADD  R1, R2, R2
	MOVD (R6), R9
	JMP  (R9)
xrealm:
	// A getter of another realm, entered in its realm as handCall's xrealm enters a callee.
	TBNZ $const_hkOpsGlobal, R9, handoff
	CMP  $0xFF, R7
	BEQ  handoff
	CMP  $0xFF, R11
	BEQ  handoff
	MOVD R11, R15
	MOVWU const_hkRealmTab(R1), R12
	CBZW R12, handoff
	ADD  R12, R1, R12
	ADD  $const_hkBody, R12, R12
	ADD  R7<<const_hkRealmTabShift, R12, R13
	MOVD const_hkRealmTabValid(R13), R8
	CBZ  R8, handoff
	ADD  R11<<const_hkRealmTabShift, R12, R12
	REALMSWAP(R12, R13)
	MOVB R7, const_hkRealm(R1)
	MOVWU const_hkCurrent+4(R1), R11
	MOVWU const_hkFnTab(R1), R7
	ADD  R1, R7, R7
	ADD  R11<<const_hkFnTabShift, R7, R7
	MOVD (R7), R7
	ADD  $const_hkGetterLanding, R17, R14
	SUB  R7, R14, R14
	AND  $0xFFFF, R9, R7
	ORR  R7<<32, R14, R14
	ORR  R15<<48, R14, R14
	ORR  $(1<<63), R14, R14
	B    this
xhandoff:
	TBZ  $63, R14, handoff
	LSR  $48, R14, R7
	AND  $0xFF, R7, R7
	MOVBU const_hkRealm(R1), R11
	MOVWU const_hkRealmTab(R1), R12
	ADD  R12, R1, R12
	ADD  $const_hkBody, R12, R12
	ADD  R7<<const_hkRealmTabShift, R12, R13
	ADD  R11<<const_hkRealmTabShift, R12, R12
	REALMSWAP(R12, R13)
	MOVB R7, const_hkRealm(R1)
	B    handoff
fcell:
	MOVWU const_hkObjInt(R4), R4
	ADD  R4, R1, R4
	MOVBU (R4), R7
	CMP  $const_hkTagFuncCell, R7
	BNE  handoff
	MOVWU const_hkFuncKind(R4), R7
	CMP  $const_hkFuncKindJS, R7
	BNE  host
	MOVWU const_hkFuncTarget(R4), R5
	B    fnid
host:
	// A slot accessor's getter (HandSlotGet) answers its box's value with no call; an empty box hands
	// off, to load it. A collection's size getter answers its count, and any other getter with a
	// kernel runs it.
	CMP  $const_hkFuncKindHost, R7
	BNE  handoff
	MOVWU const_hkFuncFlags(R4), R7
	LSR  $const_hkNativeShift, R7, R7
	CMP  $(const_hkHandMapSize+1), R7
	BEQ  mapsize
	CMP  $(const_hkHandSetSize+1), R7
	BEQ  setsize
	CMP  $(const_hkHandFieldGetter+1), R7
	BEQ  fieldget
	CMP  $(const_hkHandFieldRead+1), R7
	BEQ  fieldread
	CMP  $(const_hkHandSlotGet+1), R7
	BNE  kernel
	MOVWU const_hkFuncUpvals(R4), R11
	ADD  R11, R1, R11
	MOVWU const_hkBody(R11), R11
	ADD  R11, R1, R11
	LDP  const_hkBody(R11), (R12, R13)
	CMP  $const_hkKindMissing, R12
	BEQ  handoff
	SLOTA
	STP  (R12, R13), (R10)
	JMP  (R17)
kernel:
	// Any other getter with a generated kernel (docs/76), which leaves the scratch words alone, runs it
	// as a call of no arguments with this R[b], returning to handGetterKernelRet, the read's resume
	// kept in mem.HdrScratch2 and the operands of its call in place (GoCallGetter) in the others, for
	// a decline; one with a hand kernel of no arm here is made in place; a global's getter hands off.
	CBZ  R7, gocall
	CMP  $const_hkNumHand, R7
	BLS  gocall
	TBNZ $const_hkOpsGlobal, R9, handoff
	MOVD R17, const_hkScratch2(R1)
	MOVWU R9, R9
	SUB  R1, R4, R16
	MOVD R16, const_hkScratch0(R1)
	ORR  $(1<<const_hkGoCallGetterBit), R9, R16
	MOVD R16, const_hkScratch1(R1)
	LSR  $16, R9, R3
	ADD  R3<<4, R0, R3
	SUB  $1, R7, R7
	MOVD const_hkJitCore(R1), R16
	MOVD (R16)(R7<<3), R16
	MOVD $·handGetterKernelRet(SB), R17
	JMP  (R16)
gocall:
	// A getter with no kernel is made in place (GoCallGetter); a global's hands off.
	TBNZ $const_hkOpsGlobal, R9, handoff
	SUB  R1, R4, R7
	MOVD R7, const_hkScratch0(R1)
	MOVWU R9, R9
	ORR  $(1<<const_hkGoCallGetterBit), R9, R9
	MOVD R9, const_hkScratch1(R1)
	MOVD const_hkGoCall(R1), R16
	JMP  (R16)
fieldget:
	B    ·handFieldGet(SB)
fieldread:
	B    ·handFieldReadGet(SB)
mapsize:
	MOVD $const_hkTagMapTable, R12
	B    size
setsize:
	MOVD $const_hkTagSetTable, R12
size:
	// The receiver R[b] (a global's getter hands off): an object whose table cell has tag R12.
	TBNZ $const_hkOpsGlobal, R9, handoff
	LSR  $16, R9, R8
	AND  $0xFFFF, R8, R8
	ADD  R8<<4, R0, R8
	MOVD (R8), R5
	CMP  $const_hkKindObject, R5
	BNE  handoff
	MOVWU 8(R8), R5
	ADD  R5, R1, R5
	MOVWU const_hkObjInt(R5), R5
	CBZ  R5, handoff
	ADD  R5, R1, R5
	MOVBU (R5), R6
	CMP  R12, R6
	BNE  handoff
	MOVWU const_hkHTSize(R5), R5
	SCVTFD R5, F0
	SLOTA
	MOVD $const_hkKindNumber, R6
	MOVD R6, (R10)
	FMOVD F0, 8(R10)
	JMP  (R17)
upval:
	ADD  R16, R1, R11
	MOVWU const_hkObjInt(R11), R11
	CBZW R11, call
	ADD  R11, R1, R11
	MOVWU const_hkFuncUpvals(R11), R11
	CBZW R11, call
	ADD  R11, R1, R11
	SUBW $1, R7, R7
	ADD  R7<<2, R11, R11
	MOVWU const_hkBody(R11), R11
	ADD  R11, R1, R11
	LDP  const_hkBody(R11), (R12, R13)
	CMP  $const_hkKindMissing, R12
	BEQ  call
	SLOTA
	STP  (R12, R13), (R10)
	JMP  (R17)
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
	MOVD (R3), R4
	CMP  $const_hkKindObject, R4
	BNE  handoff
	MOVWU 8(R3), R4
	ADD  R4, R1, R4
	MOVWU const_hkPromiseProto(R1), R5
	CBZ  R5, handoff
	MOVWU const_hkObjProto(R4), R6
	CMP  R5, R6
	BNE  handoff
	MOVWU const_hkObjCount(R4), R6
	CBNZ R6, handoff
	// R7: the promise's cell, R8 its address, R10 its tag word.
	MOVWU const_hkObjInt(R4), R7
	CBZ  R7, handoff
	ADD  R7, R1, R8
	MOVWU (R8), R10
	AND  $0xFF, R10, R6
	CMP  $const_hkTagPromise, R6
	BNE  handoff
	MOVWU const_hkPromState(R8), R6
	CBNZ R6, settled
	// Pending: R11 the promise's tail word, written with its head word.
	ADD  $const_hkPromTail, R7, R11
	MOVBU const_hkGCFlags(R8), R6
	TBZ  $const_hkOldBit, R6, tail
	TBZ  $const_hkRememberedBit, R6, handoff
	B    tail
settled:
	// Settled: R11 the job queue's tail word.
	MOVD $const_hkPromHandled, R12
	TST  R12, R10
	BNE  queued
	CMP  $const_hkPromRejected, R6
	BEQ  handoff
queued:
	MOVD $const_hkJobTail, R11
tail:
	// R12: the tail, whose next word takes the reaction.
	MOVWU (R1)(R11), R12
	CBZ  R12, alloc
	ADD  R12, R1, R6
	MOVBU const_hkGCFlags(R6), R6
	TBZ  $const_hkOldBit, R6, alloc
	TBZ  $const_hkRememberedBit, R6, handoff
alloc:
	// R13: the derived promise's object, R15 its cell, R5 the reaction.
rebump:
	MOVD const_hkHeapNext(R1), R13
	ADD  $const_hkExoObjTotal, R13, R15
	ADD  $const_hkPromTotal, R15, R5
	ADD  $const_hkReactTotal, R5, R6
	MOVD const_hkHeapLimit(R1), R14
	CMP  R14, R6
	BHI  refill
	MOVD R6, const_hkHeapNext(R1)
	MOVD $const_hkPromHandled, R6
	ORR  R6, R10, R10
	MOVW R10, (R8)
	// The object: an exotic cell of one direct entry, of %Promise.prototype% over the cell.
	ADD  R13, R1, R4
	MOVD $const_hkExoObjHeader, R6
	MOVD R6, (R4)
	STP  (ZR, ZR), 8(R4)
	MOVD ZR, 24(R4)
	MOVD ZR, const_hkEntriesStart(R4)
	MOVWU const_hkPromiseProto(R1), R6
	MOVW R6, const_hkObjProto(R4)
	MOVW R15, const_hkObjInt(R4)
	// The cell: pending, its list empty, its object R13.
	ADD  R15, R1, R4
	MOVD $const_hkPromHeader, R6
	MOVD R6, (R4)
	LSL  $32, R13, R6
	STP  (ZR, R6), 8(R4)
	STP  (ZR, ZR), 24(R4)
	// The reaction: of the promise's cell R7, settling R15, its handlers the arguments (undefined when
	// not passed), the continuation data current.
	ADD  R5, R1, R4
	MOVD $const_hkReactHeader, R6
	MOVD R6, (R4)
	LSL  $32, R7, R6
	LSL  $32, R15, R10
	STP  (R6, R10), 8(R4)
	MOVD ZR, 24(R4)
	MOVD $const_hkKindUndef, R6
	STP  (R6, ZR), const_hkReactFulfill(R4)
	STP  (R6, ZR), const_hkReactReject(R4)
	LSR  $32, R9, R14
	ANDS $0xFFFF, R14, R14
	BEQ  ctx
	TBNZ $63, R9, catch
	LDP  32(R3), (R6, R10)
	STP  (R6, R10), const_hkReactFulfill(R4)
	CMP  $1, R14
	BEQ  ctx
	LDP  48(R3), (R6, R10)
	STP  (R6, R10), const_hkReactReject(R4)
	B    ctx
catch:
	// handPromiseCatch's: the argument the onRejected handler.
	LDP  32(R3), (R6, R10)
	STP  (R6, R10), const_hkReactReject(R4)
ctx:
	LDP  const_hkContinuation(R1), (R6, R10)
	STP  (R6, R10), const_hkReactCtx(R4)
	MOVW R5, (R1)(R11)
	CBNZ R12, link
	SUB  $4, R11, R11
	MOVW R5, (R1)(R11)
	B    answer
link:
	ADD  R12, R1, R6
	MOVW R5, const_hkReactNext(R6)
answer:
	OUTSLOT(R6)
	MOVD $const_hkKindObject, R10
	STP  (R10, R13), (R6)
	JMP  (R17)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

#include "asynccall_arm64.h"
#include "gencall_arm64.h"
#include "pygen_arm64.h"

// handCallSpread: OpCallSpread (hand.go's HandCallSpread). R3: slot b, R4 its address, R5 the
// elements, R6 their count, R8 the copy's end, R12 the count left.
TEXT ·handCallSpread(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $16, R9, R3
	AND  $0xFFFF, R3, R3
	ADD  R3<<4, R0, R4
	MOVD 32(R4), R7
	CMP  $const_hkKindObject, R7
	BNE  handoff
	MOVWU 40(R4), R5
	ADD  R5, R1, R5
	MOVWU const_hkObjInt(R5), R5
	CBZ  R5, handoff
	ADD  R5, R1, R5
	MOVBU (R5), R7
	CMP  $const_hkTagElements, R7
	BNE  handoff
	MOVBU const_hkElemFmt(R5), R13
	MOVWU const_hkElemLength(R5), R6
	MOVWU const_hkElemCap(R5), R7
	CMP  R7, R6
	BHI  handoff
	LSR  $32, R9, R7
	AND  $0xFFFF, R7, R7
	CMP  R7, R6
	BHI  handoff
	LDP  (R4), (R10, R11)
	STP  (R10, R11), 48(R4)
	LDP  16(R4), (R10, R11)
	STP  (R10, R11), 64(R4)
	ADD  $const_hkElemCellBase, R5, R5
	ADD  $80, R4, R8
	MOVD R6, R12
	MOVD $const_hkKindNumber, R10
	CMP  $const_hkElemFmtHoley, R13
	BLS  copy
	CMP  $const_hkElemFmtDouble, R13
	BEQ  dcopy
	CMP  $const_hkElemFmtInt32, R13
	BNE  handoff
icopy:
	CBZ  R12, call
	MOVD 8(R5), R11
	SCVTFD R11, F0
	FMOVD F0, R11
	STP  (R10, R11), (R8)
	ADD  $8, R5, R5
	ADD  $16, R8, R8
	SUB  $1, R12, R12
	B    icopy
dcopy:
	CBZ  R12, call
	MOVD 8(R5), R11
	STP  (R10, R11), (R8)
	ADD  $8, R5, R5
	ADD  $16, R8, R8
	SUB  $1, R12, R12
	B    dcopy
copy:
	CBZ  R12, call
	LDP  (R5), (R10, R11)
	CMP  $const_hkKindMissing, R10
	BEQ  handoff
	CMP  $const_hkKindElemDesc, R10
	BEQ  handoff
	STP  (R10, R11), (R8)
	ADD  $16, R5, R5
	ADD  $16, R8, R8
	SUB  $1, R12, R12
	B    copy
call:
	AND  $0xFFFF, R9, R9
	ADD  $3, R3, R3
	ORR  R3<<16, R9, R9
	ORR  R6<<32, R9, R9
	MOVD ZR, R15
	B    ·handCall(SB)
handoff:
	HANDOFF

// handCallJS: the call of the JavaScript function in the scratch words hkScratch2 with this in
// hkScratch0 and the c arguments from R3+32, as handCall's JS arm makes it: the forwarding builtins'
// (Function.prototype.call and apply, Reflect.apply) last act. A host function with no kernel of its
// own Go calls in place (handGoCall), this in the out slot. Any other callee handCall's arms would
// not enter hands off, nothing written but the scratch words.
TEXT ·handCallJS(SB), NOSPLIT|NOFRAME, $0-0
	MOVD const_hkScratch2(R1), R7
	CMP  $const_hkKindFunction, R7
	BNE  handoff
	MOVWU const_hkScratch2+8(R1), R4
	ADD  R4, R1, R4
	MOVWU const_hkObjFlags(R4), R5
	LSRW $const_hkFuncIDShift, R5, R5
	CBZW R5, fcell
	SUBW $1, R5, R5
fnid:
	MOVWU const_hkFnTab+4(R1), R7
	CMP  R7, R5
	BHS  handoff
	MOVWU const_hkFnTab(R1), R6
	ADD  R1, R6, R6
	ADD  R5<<const_hkFnTabShift, R6, R6
	MOVD (R6), R7
	CBZ  R7, handoff
	MOVWU const_hkFnTabFlags(R6), R10
	TBNZ $48, R9, ctorflags
	MOVD $const_hkFnNoDirect, R7
	TST  R7, R10
	BNE  handoff
	B    flagsok
ctorflags:
	// A construct (handConstruct): a constructor its entry says a call with a fresh this makes, or a
	// derived one entered with this unbound (selector bit 50).
	TBNZ $50, R9, flagsok
	TST  $const_hkFnPlainCtor, R10
	BEQ  handoff
flagsok:
	// An arguments object is handCall's birth alone.
	MOVD $const_hkFnArgsObj, R7
	AND  R7, R10, R7
	CMP  $const_hkFnArgsObj, R7
	BEQ  handoff
	MOVBU const_hkFnTabFlags+1(R6), R7
	MOVBU const_hkRealm(R1), R11
	CMP  R11, R7
	BNE  xrealm
	// The callee's record word1: the site's offset in the caller's code, and dst.
	MOVWU const_hkCurrent+4(R1), R11
	MOVWU const_hkFnTab(R1), R7
	ADD  R1, R7, R7
	ADD  R11<<const_hkFnTabShift, R7, R7
	MOVD (R7), R7
	SUB  R7, R17, R14
	AND  $0xFFFF, R9, R7
	ORR  R7<<32, R14, R14
	// A promise executor (handPromiseCtor, selector bit 51) returns to the construct's landing.
	TBZ  $51, R9, this
	ADD  $const_hkConstructLanding, R14, R14
	ORR  $const_hkExecutorReturnBit, R14, R14
this:
	TBNZ $0, R10, thisraw
	MOVD const_hkScratch0(R1), R7
	CMP  $const_hkKindObject, R7
	BEQ  thisraw
	CMP  $const_hkKindFunction, R7
	BEQ  thisraw
	CMP  $const_hkKindUndef, R7
	BEQ  thisglob
	CMP  $const_hkKindNull, R7
	BNE  xhandoff
thisglob:
	MOVD $const_hkKindObject, R12
	MOVD const_hkGlobalVal(R1), R13
	B    push
thisraw:
	LDP  const_hkScratch0(R1), (R12, R13)
push:
	// A rest parameter's array of the arguments past the parameters (holey with any), bumped here,
	// before the frame, as restFromSlice builds it: written to its register once the frame is.
	TBZ  $7, R10, frame
	LSR  $32, R9, R4
	AND  $0xFFFF, R4, R4
	MOVWU const_hkFnTabParams(R6), R7
	SUBS R7, R4, R8
	CSEL LT, ZR, R8, R8
	CMP  $const_hkNewArrayMax, R8
	BHI  xhandoff
	LSL  $4, R8, R11
	ADD  $const_hkElemCellBase, R11, R11
rebump:
	MOVD const_hkHeapNext(R1), R15
	ADD  $const_hkExoObjTotal, R15, R16
	ADD  R11, R16, R4
	MOVD const_hkHeapLimit(R1), R7
	CMP  R7, R4
	BHI  refill
	MOVD R4, const_hkHeapNext(R1)
	ADD  R15, R1, R4
	MOVD $const_hkExoObjHeader, R7
	MOVD R7, (R4)
	STP  (ZR, ZR), 8(R4)
	MOVD ZR, 24(R4)
	MOVD ZR, const_hkEntriesStart(R4)
	MOVWU const_hkArrayProto(R1), R7
	MOVW R7, const_hkObjProto(R4)
	MOVW R16, const_hkObjInt(R4)
	ADD  R16, R1, R4
	MOVD $const_hkTagElements, R7
	CBZ  R8, rhdr
	ORR  $(const_hkElemFmtHoley<<24), R7, R7
rhdr:
	ORR  R11<<32, R7, R7
	MOVD R7, (R4)
	ORR  R8<<32, R8, R7
	MOVD R7, 8(R4)
	MOVD ZR, 16(R4)
	ADD  $24, R4, R4
	MOVWU const_hkFnTabParams(R6), R7
	ADD  R7<<4, R3, R7
	ADD  $32, R7, R7
rcopy:
	CBZ  R8, frame
	LDP.P 16(R7), (R11, R15)
	STP.P (R11, R15), 16(R4)
	SUB  $1, R8, R8
	B    rcopy
frame:
	MOVD const_hkStackSP(R1), R8
	MOVWU const_hkFnTabFrame(R6), R7
	ADD  R8, R7, R7
	MOVD const_hkStackLimit(R1), R11
	CMP  R11, R7
	BHI  xhandoff
	// No way back from here: the frame, as mem.PushFrame writes it.
	MOVD R7, const_hkStackSP(R1)
	TBZ  $51, R9, pushed
	// A promise executor's reject, the second argument, to the construct's slot b+1.
	LSR  $16, R9, R4
	AND  $0xFFFF, R4, R4
	ADD  R4<<4, R0, R4
	LDP  48(R3), (R7, R15)
	STP  (R7, R15), 16(R4)
pushed:
	ADD  R8, R1, R11
	MOVW R8, (R11)
	MOVWU const_hkFnTabFrame(R6), R7
	SUB  $const_hkFrameHeader, R7, R7
	LSR  $4, R7, R7
	MOVW R7, 4(R11)
	ADD  $const_hkFrameHeader, R11, R11
	// The supplied arguments, up to the parameters.
	ADD  $32, R3, R15
	LSR  $32, R9, R4
	AND  $0xFFFF, R4, R4
	MOVWU const_hkFnTabParams(R6), R7
	CMP  R4, R7
	CSEL HI, R4, R7, R10
	MOVD R11, R7
	CBZ  R10, missing
args:
	LDP  (R15), (R9, R17)
	STP  (R9, R17), (R7)
	ADD  $16, R15, R15
	ADD  $16, R7, R7
	SUB  $1, R10, R10
	CBNZ R10, args
missing:
	MOVWU const_hkFnTabParams(R6), R10
	SUBS R4, R10, R10
	BLE  zero
	MOVD $const_hkKindUndef, R9
undef:
	STP  (R9, ZR), (R7)
	ADD  $16, R7, R7
	SUB  $1, R10, R10
	CBNZ R10, undef
zero:
	MOVWU const_hkFnTabFlags(R6), R10
	TBNZ $1, R10, meta
	// R7 is past the parameters: R10 the bytes from there to the zero count's end.
	MOVWU const_hkFnTabZero(R6), R9
	ADD  R9, R11, R9
	SUBS R7, R9, R10
	BLE  meta
	// Four slots a step, then the last three again, which covers the one to three left; fewer
	// than four in all, one at a time.
	SUBS $64, R10, R10
	BLT  zslots
zloop:
	STP  (ZR, ZR), (R7)
	STP  (ZR, ZR), 16(R7)
	STP  (ZR, ZR), 32(R7)
	STP  (ZR, ZR), 48(R7)
	ADD  $64, R7, R7
	SUBS $64, R10, R10
	BGE  zloop
	ADD  R10, R7, R7
	STP  (ZR, ZR), 16(R7)
	STP  (ZR, ZR), 32(R7)
	STP  (ZR, ZR), 48(R7)
	B    meta
zslots:
	ADDS $64, R10, R10
zslot:
	STP.P (ZR, ZR), 16(R7)
	SUBS $16, R10, R10
	BNE  zslot
meta:
	// The record (caller frame and function, the site's resume and dst), this, the function.
	MOVWU const_hkFnTabMeta(R6), R10
	ADD  R10, R11, R10
	MOVD const_hkCurrent(R1), R9
	STP  (R9, R14), (R10)
	STP  (R12, R13), 16(R10)
	LDP  const_hkScratch2(R1), (R9, R17)
	STP  (R9, R17), 32(R10)
	// An unbound this is a derived constructor's construct: new.target (F5 and F6), in the slot
	// past it, which a frame of four metadata slots has.
	CMP  $const_hkKindMissing, R12
	BNE  nont
	MOVWU const_hkFnTabFrame(R6), R15
	MOVWU const_hkFnTabMeta(R6), R16
	SUB  R16, R15, R15
	CMP  $(const_hkFrameHeader+64), R15
	BLO  nont
	FMOVD F5, R9
	FMOVD F6, R17
	STP  (R9, R17), 48(R10)
nont:
	// An arguments.length-only callee's arguments register holds the count; a rest parameter's
	// register its array, bumped last, so the cursor less its two cells.
	MOVWU const_hkFnTabFlags(R6), R10
	TBNZ $7, R10, rest
	TBZ  $3, R10, enter
	LSR  $16, R10, R10
	ADD  R10<<4, R11, R10
	SCVTFD R4, F0
	MOVD ZR, (R10)
	FMOVD F0, 8(R10)
	B    enter
rest:
	MOVWU const_hkFnTabParams(R6), R7
	SUBS R7, R4, R7
	CSEL LT, ZR, R7, R7
	LSL  $4, R7, R7
	ADD  $(const_hkExoObjTotal+const_hkElemCellBase), R7, R7
	MOVD const_hkHeapNext(R1), R15
	SUB  R7, R15, R15
	LSR  $16, R10, R10
	ADD  R10<<4, R11, R10
	MOVD $const_hkKindObject, R7
	STP  (R7, R15), (R10)
enter:
	ORR  R5<<32, R8, R9
	MOVD R9, const_hkCurrent(R1)
	MOVD R11, R0
	MOVWU const_hkFnTabConsts(R6), R2
	ADD  R1, R2, R2
	MOVD (R6), R9
	JMP  (R9)
xrealm:
	// A callee of another realm, as handCall's xrealm enters one; a construct's this is an object of
	// the constructor's own prototype, which is no realm's intrinsic. A promise executor's hands off.
	TBNZ $51, R9, handoff
	CMP  $0xFF, R7
	BEQ  handoff
	CMP  $0xFF, R11
	BEQ  handoff
	MOVD R11, R15
	MOVWU const_hkRealmTab(R1), R12
	CBZW R12, handoff
	ADD  R12, R1, R12
	ADD  $const_hkBody, R12, R12
	ADD  R7<<const_hkRealmTabShift, R12, R13
	MOVD const_hkRealmTabValid(R13), R8
	CBZ  R8, handoff
	ADD  R11<<const_hkRealmTabShift, R12, R12
	REALMSWAP(R12, R13)
	MOVB R7, const_hkRealm(R1)
	MOVWU const_hkCurrent+4(R1), R11
	MOVWU const_hkFnTab(R1), R7
	ADD  R1, R7, R7
	ADD  R11<<const_hkFnTabShift, R7, R7
	MOVD (R7), R7
	SUB  R7, R17, R14
	AND  $0xFFFF, R9, R7
	ORR  R7<<32, R14, R14
	ORR  R15<<48, R14, R14
	ORR  $(1<<63), R14, R14
	B    this
refill:
	REFILL(rebump)
xhandoff:
	TBZ  $63, R14, handoff
	LSR  $48, R14, R7
	AND  $0xFF, R7, R7
	MOVBU const_hkRealm(R1), R11
	MOVWU const_hkRealmTab(R1), R12
	ADD  R12, R1, R12
	ADD  $const_hkBody, R12, R12
	ADD  R7<<const_hkRealmTabShift, R12, R13
	ADD  R11<<const_hkRealmTabShift, R12, R12
	REALMSWAP(R12, R13)
	MOVB R7, const_hkRealm(R1)
	B    handoff
fcell:
	MOVWU const_hkObjInt(R4), R4
	ADD  R4, R1, R4
	MOVBU (R4), R7
	CMP  $const_hkTagFuncCell, R7
	BNE  handoff
	MOVWU const_hkFuncKind(R4), R7
	CMP  $const_hkFuncKindJS, R7
	BNE  host
	MOVWU const_hkFuncTarget(R4), R5
	B    fnid
host:
	CMP  $const_hkFuncKindHost, R7
	BNE  handoff
	MOVWU const_hkFuncFlags(R4), R7
	LSR  $const_hkNativeShift, R7, R7
	CBNZ R7, handoff
	LSR  $48, R9, R7
	CBNZ R7, handoff
	OUTSLOT(R7)
	LDP  const_hkScratch0(R1), (R5, R6)
	STP  (R5, R6), (R7)
	SUB  R1, R4, R7
	MOVD R7, const_hkScratch0(R1)
	ADD  $32, R3, R7
	SUB  R1, R7, R7
	MOVD R7, const_hkScratch2(R1)
	ORR  $(1<<const_hkGoCallForwardBit), R9, R9
	MOVD R9, const_hkScratch1(R1)
	MOVD const_hkGoCall(R1), R16
	JMP  (R16)
handoff:
	HANDOFF

// handFuncCall: Function.prototype.call(thisArg, ...args): handCallThis with the receiver the function.
TEXT ·handFuncCall(SB), NOSPLIT|NOFRAME, $0-0
	LDP  (R3), (R10, R11)
	B    ·handCallThis(SB)

// handCallThis: the function R10:R11 called with the operands of the call at R3 from its first
// argument on, that argument its this (undefined when there is none): Function.prototype.call's call,
// and a bound one's (uncurryThis). A host function with a builtin kernel that pushes no frame of its
// own (not call, apply, Reflect.apply or a constructing one) runs that kernel, its operands -- this,
// the function, the rest -- copied past the out slot, the stack's free space, for it to read: the
// caller's stay as the source wrote them, so a handoff steps the call itself. Anything else is
// handCallJS's.
TEXT ·handCallThis(SB), NOSPLIT|NOFRAME, $0-0
	CMP  $const_hkKindFunction, R10
	BNE  js
	MOVWU R11, R5
	ADD  R5, R1, R5
	MOVWU const_hkObjInt(R5), R5
	CBZ  R5, js
	ADD  R5, R1, R5
	MOVBU (R5), R6
	CMP  $const_hkTagFuncCell, R6
	BNE  js
	MOVWU const_hkFuncKind(R5), R6
	CMP  $const_hkFuncKindHost, R6
	BNE  js
	MOVWU const_hkFuncFlags(R5), R6
	LSR  $const_hkNativeShift, R6, R6
	CBZ  R6, js
	SUB  $1, R6, R6
	CMP  $const_hkHandFuncCall, R6
	BEQ  js
	CMP  $const_hkHandFuncApply, R6
	BEQ  js
	CMP  $const_hkHandReflect, R6
	BEQ  js
	CMP  $const_hkHandMapNew, R6
	BEQ  js
	CMP  $const_hkHandSetNew, R6
	BEQ  js
	CMP  $const_hkHandWeakMapNew, R6
	BEQ  js
	CMP  $const_hkHandWeakSetNew, R6
	BEQ  js
	CMP  $const_hkHandU8New, R6
	BEQ  js
	// R7: the arguments; R8 the copy, past the out slot; R14 its end against the stack's limit.
	LSR  $32, R9, R7
	AND  $0xFFFF, R7, R7
	MOVD const_hkStackSP(R1), R8
	ADD  $(const_hkFrameHeader+16), R8, R8
	ADD  $16, R8, R14
	ADD  R7<<4, R14, R14
	MOVD const_hkStackLimit(R1), R15
	CMP  R15, R14
	BHI  handoff
	ADD  R1, R8, R8
	MOVD $const_hkKindUndef, R12
	MOVD ZR, R13
	CBZ  R7, fwdthis
	LDP  32(R3), (R12, R13)
	SUB  $1, R7, R7
	MOVD $(1<<32), R14
	SUB  R14, R9, R9
fwdthis:
	STP  (R12, R13), (R8)
	STP  (R10, R11), 16(R8)
	ADD  $48, R3, R12
	ADD  $32, R8, R13
fwdcopy:
	CBZ  R7, fwdrun
	LDP.P 16(R12), (R14, R15)
	STP.P (R14, R15), 16(R13)
	SUB  $1, R7, R7
	B    fwdcopy
fwdrun:
	MOVD R8, R3
	MOVD const_hkJitCore(R1), R16
	MOVD (R16)(R6<<3), R16
	JMP  (R16)
js:
	STP  (R10, R11), const_hkScratch2(R1)
	MOVD $const_hkKindUndef, R5
	MOVD ZR, R6
	LSR  $32, R9, R7
	ANDS $0xFFFF, R7, R7
	BEQ  this
	LDP  32(R3), (R5, R6)
	MOVD $(1<<32), R7
	SUB  R7, R9, R9
this:
	STP  (R5, R6), const_hkScratch0(R1)
	ADD  $16, R3, R3
	B    ·handCallJS(SB)
handoff:
	HANDOFF

// handFuncApply: Function.prototype.apply(thisArg, list): handApplyList with the receiver the
// callee and thisArg (undefined when not passed) its this.
TEXT ·handFuncApply(SB), NOSPLIT|NOFRAME, $0-0
	LDP  (R3), (R5, R6)
	STP  (R5, R6), const_hkScratch2(R1)
	MOVD $const_hkKindUndef, R5
	MOVD ZR, R6
	MOVD $const_hkKindUndef, R10
	LSR  $32, R9, R7
	AND  $0xFFFF, R7, R7
	CBZ  R7, this
	LDP  32(R3), (R5, R6)
	CMP  $1, R7
	BEQ  this
	LDP  48(R3), (R10, R11)
this:
	STP  (R5, R6), const_hkScratch0(R1)
	B    ·handApplyList(SB)

// handReflectApply: Reflect.apply(target, thisArg, list), list an object: handApplyList with target
// the callee and thisArg its this. Fewer arguments hand off.
TEXT ·handReflectApply(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $32, R9, R7
	AND  $0xFFFF, R7, R7
	CMP  $3, R7
	BLO  handoff
	LDP  32(R3), (R5, R6)
	STP  (R5, R6), const_hkScratch2(R1)
	LDP  48(R3), (R5, R6)
	STP  (R5, R6), const_hkScratch0(R1)
	LDP  64(R3), (R10, R11)
	CMP  $const_hkKindObject, R10
	BNE  handoff
	B    ·handApplyList(SB)
handoff:
	HANDOFF

// handApplyList: handCallJS with the arguments CreateListFromArrayLike makes of the list in R10/R11:
// none for undefined or null, an array's elements when its elements are 16-byte slots, none of them
// below its length a hole or an accessor, or an arguments object's as its birth laid them out: its
// length entry first, a Number of at most hkArgsMax, then its indexes' data entries in order, their
// values copied past the out slot, the stack's free space. Anything else hands off.
TEXT ·handApplyList(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $(0xFFFF<<32), R7
	BIC  R7, R9, R9
	CMP  $const_hkKindUndef, R10
	BEQ  call
	CMP  $const_hkKindNull, R10
	BEQ  call
	CMP  $const_hkKindObject, R10
	BNE  handoff
	ADD  R11, R1, R4
	MOVWU const_hkObjInt(R4), R11
	CBZ  R11, handoff
	ADD  R11, R1, R11
	MOVBU (R11), R7
	CMP  $const_hkTagArguments, R7
	BEQ  argslist
	CMP  $const_hkTagElements, R7
	BNE  handoff
	MOVBU const_hkElemFmt(R11), R7
	CMP  $const_hkElemFmtHoley, R7
	BHI  handoff
	MOVWU const_hkElemLength(R11), R8
	CMP  $0xFFFF, R8
	BHI  handoff
	ADD  $const_hkElemCellBase, R11, R12
	CBZ  R7, list
	MOVD R8, R13
	MOVD R12, R14
scan:
	CBZ  R13, list
	MOVD (R14), R15
	CMP  $const_hkKindMissing, R15
	BEQ  handoff
	CMP  $const_hkKindElemDesc, R15
	BEQ  handoff
	ADD  $16, R14, R14
	SUB  $1, R13, R13
	B    scan
list:
	SUB  $32, R12, R3
	ORR  R8<<32, R9, R9
call:
	B    applied
argslist:
	// R4: the object, R8 the length, R13 the copy, R14 the index keys, R15 the entry.
	MOVWU const_hkEntName(R4), R7
	MOVWU const_hkLengthKey(R1), R8
	CMP  R8, R7
	BNE  handoff
	MOVWU const_hkEntFlags(R4), R7
	TST  $(const_hkPropAccessor|const_hkPropHidden), R7
	BNE  handoff
	LDP  const_hkEntValue(R4), (R7, R8)
	CBNZ R7, handoff
	FMOVD R8, F0
	FCVTZUD F0, R8
	UCVTFD R8, F1
	FCMPD F1, F0
	BNE  handoff
	CMP  $const_hkArgsMax, R8
	BHI  handoff
	MOVWU const_hkObjCount(R4), R7
	CMP  R8, R7
	BLS  handoff
	MOVD const_hkStackSP(R1), R13
	ADD  $(const_hkFrameHeader+64), R13, R13
	ADD  R8<<4, R13, R14
	MOVD const_hkStackLimit(R1), R15
	CMP  R15, R14
	BHI  handoff
	ADD  R1, R13, R13
	MOVWU const_hkRealmProtos(R1), R14
	CBZ  R14, handoff
	ADD  R14, R1, R14
	ADD  $const_hkArgsIdx, R14, R14
	ADD  $(const_hkEntriesStart+const_hkPropEntry), R4, R15
	MOVD R13, R5
	MOVD R8, R6
acopy:
	CBZ  R6, alist
	MOVWU (R15), R7
	MOVWU.P 4(R14), R16
	CMP  R16, R7
	BNE  handoff
	MOVWU 4(R15), R7
	TST  $(const_hkPropAccessor|const_hkPropHidden), R7
	BNE  handoff
	LDP  8(R15), (R7, R16)
	CMP  $const_hkKindBox, R7
	BEQ  handoff
	STP.P (R7, R16), 16(R5)
	ADD  $const_hkPropEntry, R15, R15
	SUB  $1, R6, R6
	B    acopy
alist:
	SUB  $32, R13, R3
	ORR  R8<<32, R9, R9
	B    applied
applied:
	// A host target whose builtin kernel pushes no frame of its own (handCallThis's) runs it on this,
	// itself and the list, copied past the out slot, the stack's free space; any other is handCallJS's.
	MOVD const_hkScratch2(R1), R7
	CMP  $const_hkKindFunction, R7
	BNE  tojs
	MOVWU const_hkScratch2+8(R1), R5
	ADD  R5, R1, R5
	MOVWU const_hkObjInt(R5), R5
	CBZ  R5, tojs
	ADD  R5, R1, R5
	MOVBU (R5), R6
	CMP  $const_hkTagFuncCell, R6
	BNE  tojs
	MOVWU const_hkFuncKind(R5), R6
	CMP  $const_hkFuncKindHost, R6
	BNE  tojs
	MOVWU const_hkFuncFlags(R5), R6
	LSR  $const_hkNativeShift, R6, R6
	CBZ  R6, tojs
	SUB  $1, R6, R6
	CMP  $const_hkHandFuncCall, R6
	BEQ  tojs
	CMP  $const_hkHandFuncApply, R6
	BEQ  tojs
	CMP  $const_hkHandReflect, R6
	BEQ  tojs
	CMP  $const_hkHandMapNew, R6
	BEQ  tojs
	CMP  $const_hkHandSetNew, R6
	BEQ  tojs
	CMP  $const_hkHandWeakMapNew, R6
	BEQ  tojs
	CMP  $const_hkHandWeakSetNew, R6
	BEQ  tojs
	CMP  $const_hkHandU8New, R6
	BEQ  tojs
	// R7: the list's count; R8 the copy, R14 its end against the stack's limit.
	LSR  $32, R9, R7
	AND  $0xFFFF, R7, R7
	MOVD const_hkStackSP(R1), R8
	ADD  $(const_hkFrameHeader+16), R8, R8
	ADD  $32, R8, R14
	ADD  R7<<4, R14, R14
	MOVD const_hkStackLimit(R1), R15
	CMP  R15, R14
	BHI  handoff
	ADD  R1, R8, R8
	LDP  const_hkScratch0(R1), (R12, R13)
	STP  (R12, R13), (R8)
	LDP  const_hkScratch2(R1), (R12, R13)
	STP  (R12, R13), 16(R8)
	ADD  $32, R3, R12
	ADD  $32, R8, R13
acopy2:
	CBZ  R7, arun
	LDP.P 16(R12), (R14, R15)
	STP.P (R14, R15), 16(R13)
	SUB  $1, R7, R7
	B    acopy2
arun:
	MOVD R8, R3
	MOVD const_hkJitCore(R1), R16
	MOVD (R16)(R6<<3), R16
	JMP  (R16)
tojs:
	B    ·handCallJS(SB)
handoff:
	HANDOFF

// handArrayPush: Array.prototype.push(x) of one element on an array: handAppend. More or fewer
// arguments hand off.
TEXT ·handArrayPush(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $32, R9, R4
	AND  $0xFFFF, R4, R4
	CMP  $1, R4
	BNE  handoff
	MOVD (R3), R4
	CMP  $const_hkKindObject, R4
	BNE  handoff
	MOVWU 8(R3), R4
	LDP  32(R3), (R12, R13)
	B    ·handAppend(SB)
handoff:
	HANDOFF

// handAppend: the element in R12/R13 appended to the array R4 as hostArrayPush does, for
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
	// R5: the array's address, R6 its elements, R7 theirs.
	ADD  R4, R1, R5
	MOVWU const_hkObjFlags(R5), R6
	MOVD $const_hkDefineFlags, R7
	TST  R7, R6
	BNE  handoff
	// The chain pushChainClean asks for: %Array.prototype% with no element over %Object.prototype%
	// with no indexed entry over null.
	MOVWU const_hkObjProto(R5), R6
	MOVWU const_hkArrayProto(R1), R7
	CBZ  R7, handoff
	CMP  R7, R6
	BNE  handoff
	ADD  R6, R1, R6
	MOVWU const_hkObjInt(R6), R7
	CBZ  R7, handoff
	ADD  R7, R1, R7
	MOVBU (R7), R8
	CMP  $const_hkTagElements, R8
	BNE  handoff
	MOVWU const_hkElemLength(R7), R8
	CBNZ R8, handoff
	MOVWU const_hkObjProto(R6), R7
	MOVWU const_hkObjectProto(R1), R8
	CMP  R8, R7
	BNE  handoff
	ADD  R7, R1, R7
	MOVWU const_hkObjProto(R7), R8
	CBNZ R8, handoff
	MOVWU const_hkObjFlags(R7), R8
	MOVD $const_hkHasIndexed, R10
	TST  R10, R8
	BNE  handoff
	MOVWU const_hkObjInt(R5), R6
	CBZ  R6, handoff
	ADD  R6, R1, R7
	MOVBU (R7), R8
	CMP  $const_hkTagElements, R8
	BNE  handoff
	MOVWU const_hkElemFlags(R7), R8
	MOVD $const_hkArrayLenRO, R10
	TST  R10, R8
	BNE  handoff
	// R14: the format the cell takes; R10 the length, R11 the capacity.
	CMP  $const_hkKindMissing, R12
	BEQ  handoff
	CMP  $const_hkKindElemDesc, R12
	BEQ  handoff
	CMP  $const_hkKindSmi, R12
	BEQ  handoff
	MOVBU const_hkElemFmt(R7), R14
	MOVWU const_hkElemLength(R7), R10
	MOVWU const_hkElemCap(R7), R11
	CMP  $const_hkElemFmtDouble, R14
	BEQ  double
	CMP  $const_hkElemHoley, R14
	BHI  handoff
	CBZ  R12, fmt
	ORR  $const_hkElemHoley, R14, R14
fmt:
	CMP  R11, R10
	BHI  handoff
	BEQ  grow
	// In place: a reference only into a young or remembered cell.
	CMP  $const_hkKindNull, R12
	BHI  ref
	CMP  $const_hkKindString, R12
	BNE  store
ref:
	ADD  R6, R1, R15
	MOVBU const_hkGCFlags(R15), R15
	TBZ  $const_hkOldBit, R15, store
	MOVBU const_hkGCFlags(R7), R15
	TBZ  $const_hkRememberedBit, R15, handoff
store:
	MOVB R14, const_hkElemFmt(R7)
	ADD  R10<<4, R7, R15
	STP  (R12, R13), const_hkElemSlots(R15)
	B    length
double:
	CBNZ R12, handoff
	CMP  R11, R10
	BHI  handoff
	BEQ  grow
	ADD  R10<<3, R7, R15
	MOVD R13, const_hkElemSlots8(R15)
length:
	CBNZ R10, grown
	MOVD ZR, const_hkIdxFreeProto(R1)
grown:
	ADD  $1, R10, R10
	MOVW R10, const_hkElemLength(R7)
answer:
	SCVTFD R10, F0
	FMOVD F0, R15
	OUTSLOT(R16)
	STP  (ZR, R15), (R16)
	JMP  (R17)
grow:
	// The array takes the new cell's ref: a young or remembered array.
	ADD  R4, R1, R15
	MOVBU const_hkGCFlags(R15), R15
	TBZ  $const_hkOldBit, R15, young
	MOVBU const_hkGCFlags(R5), R15
	TBZ  $const_hkRememberedBit, R15, handoff
young:
	// R9: the new capacity, R15 the new cell, R16 its address.
	LSL  $1, R11, R9
	CMP  $4, R9
	BHS  capped
	MOVD $4, R9
capped:
	MOVD $const_hkMaxDense, R15
	CMP  R15, R9
	BHI  handoff
	LSL  $4, R9, R16
	ADD  $const_hkElemCellBase, R16, R16
rebump:
	MOVD const_hkHeapNext(R1), R15
	ADD  R16, R15, R8
	MOVD const_hkHeapLimit(R1), R5
	CMP  R5, R8
	BHI  refill
	MOVD R8, const_hkHeapNext(R1)
	MOVD $const_hkTagElements, R8
	ORR  R14<<24, R8, R8
	ORR  R16<<32, R8, R8
	ADD  R15, R1, R16
	MOVD R8, (R16)
	ORR  R9<<32, R10, R8
	MOVD R8, 8(R16)
	MOVWU const_hkElemFlags(R7), R8
	MOVD R8, 16(R16)
	CMP  $const_hkElemFmtDouble, R14
	BEQ  copy8
	ADD  $const_hkElemSlots, R7, R5
	ADD  $const_hkElemSlots, R16, R8
	MOVD R10, R6
copy16:
	CBZ  R6, put16
	LDP.P 16(R5), (R11, R3)
	STP.P (R11, R3), 16(R8)
	SUB  $1, R6, R6
	B    copy16
put16:
	STP.P (R12, R13), 16(R8)
	SUB  R10, R9, R6
	SUB  $1, R6, R6
	MOVD $const_hkKindMissing, R11
holes:
	CBZ  R6, link
	STP.P (R11, ZR), 16(R8)
	SUB  $1, R6, R6
	B    holes
copy8:
	ADD  $const_hkElemSlots8, R7, R5
	ADD  $const_hkElemSlots8, R16, R8
	MOVD R10, R6
c8:
	CBZ  R6, put8
	MOVD.P 8(R5), R11
	MOVD.P R11, 8(R8)
	SUB  $1, R6, R6
	B    c8
put8:
	MOVD R13, (R8)
link:
	ADD  R4, R1, R5
	MOVW R15, const_hkObjInt(R5)
	CBNZ R10, regrown
	MOVD ZR, const_hkIdxFreeProto(R1)
regrown:
	ADD  $1, R10, R10
	MOVW R10, const_hkElemLength(R16)
	B    answer
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handSetCtx: slot c of the context R[a] = R[b], as STOREBOX stores into a box.
TEXT ·handSetCtx(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVD (R10), R13
	CMP  $const_hkKindContext, R13
	BNE  handoff
	MOVD 8(R10), R13
	LSR  $32, R9, R12
	AND  $0xFFFF, R12, R12
	ADD  R13, R1, R14
	ADD  R12<<4, R14, R10
	MOVD (R11), R15
	CMP  $const_hkKindNull, R15
	BHI  young
	CMP  $const_hkKindString, R15
	BEQ  young
store:
	LDP  (R11), (R15, R12)
	STP  (R15, R12), const_hkCtxSlots(R10)
	JMP  (R17)
young:
	ADD  R13, R1, R15
	MOVBU const_hkGCFlags(R15), R15
	TBZ  $const_hkOldBit, R15, store
	MOVBU const_hkGCFlags(R14), R15
	TBNZ $const_hkRememberedBit, R15, store
handoff:
	HANDOFF

// handNewCtx: R[a] = a new context of c undefined slots whose parent is the context in R[b] (none
// when R[b] holds no context), bumped from the allocation buffer.
TEXT ·handNewCtx(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	LSR  $32, R9, R12
	AND  $0xFFFF, R12, R12
	LSL  $4, R12, R12
rebump:
	MOVD const_hkHeapNext(R1), R13
	ADD  $const_hkCtxSlots, R13, R14
	ADD  R12, R14, R14
	MOVD const_hkHeapLimit(R1), R15
	CMP  R15, R14
	BHI  refill
	MOVD R14, const_hkHeapNext(R1)
	ADD  R13, R1, R14
	ADD  $const_hkCtxSlots, R12, R15
	LSL  $32, R15, R15
	MOVD $const_hkCtxTag, R3
	ORR  R3, R15, R15
	MOVD R15, (R14)
	MOVD $0, R15
	MOVD (R11), R3
	CMP  $const_hkKindContext, R3
	BNE  noparent
	MOVWU 8(R11), R15
noparent:
	MOVW R15, const_hkCtxParent(R14)
	LSR  $4, R12, R15
	MOVW R15, const_hkCtxLen(R14)
	ADD  $const_hkCtxSlots, R14, R3
	ADD  R12, R3, R4
	MOVD $const_hkKindUndef, R5
	MOVD $0, R6
fill:
	CMP  R4, R3
	BEQ  done
	STP  (R5, R6), (R3)
	ADD  $16, R3, R3
	B    fill
done:
	MOVD $const_hkKindContext, R15
	MOVD R15, (R10)
	MOVD R13, 8(R10)
	JMP  (R17)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handCopyCtx: R[a] = a copy of the context R[b], its parent and its slots, bumped from the
// allocation buffer.
TEXT ·handCopyCtx(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVD (R11), R13
	CMP  $const_hkKindContext, R13
	BNE  handoff
	MOVD 8(R11), R13
	ADD  R13, R1, R3
	MOVWU const_hkCtxLen(R3), R12
	LSL  $4, R12, R12
rebump:
	MOVD const_hkHeapNext(R1), R13
	ADD  $const_hkCtxSlots, R13, R14
	ADD  R12, R14, R14
	MOVD const_hkHeapLimit(R1), R15
	CMP  R15, R14
	BHI  refill
	MOVD R14, const_hkHeapNext(R1)
	ADD  R13, R1, R14
	ADD  $const_hkCtxSlots, R12, R15
	LSL  $32, R15, R15
	MOVD $const_hkCtxTag, R4
	ORR  R4, R15, R15
	MOVD R15, (R14)
	MOVD const_hkCtxParent(R3), R15
	MOVD R15, const_hkCtxParent(R14)
	ADD  $const_hkCtxSlots, R3, R4
	ADD  $const_hkCtxSlots, R14, R5
	ADD  R12, R5, R6
copy:
	CMP  R6, R5
	BEQ  done
	LDP  (R4), (R7, R8)
	STP  (R7, R8), (R5)
	ADD  $16, R4, R4
	ADD  $16, R5, R5
	B    copy
done:
	MOVD $const_hkKindContext, R15
	MOVD R15, (R10)
	MOVD R13, 8(R10)
	JMP  (R17)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handBoolean: Boolean called as a function, ToBoolean of the first argument (none is undefined), as
// handTruthy reads it; any other kind hands off.
TEXT ·handBoolean(SB), NOSPLIT|NOFRAME, $0-0
	MOVD ZR, R13
	LSR  $32, R9, R5
	ANDS $0xFFFF, R5, R5
	BEQ  answer
	MOVD 32(R3), R5
	CMP  $const_hkKindBool, R5
	BEQ  boolean
	CMP  $const_hkKindUndef, R5
	BEQ  answer
	CMP  $const_hkKindNull, R5
	BEQ  answer
	CMP  $const_hkKindObject, R5
	BEQ  object
	CMP  $const_hkKindFunction, R5
	BEQ  object
	CMP  $const_hkKindSymbol, R5
	BEQ  truthy
	CMP  $const_hkKindString, R5
	BEQ  str
	CBNZ R5, handoff
	FMOVD 40(R3), F0
	FCMPD $(0.0), F0
	BVS  answer
	BEQ  answer
truthy:
	MOVD $1, R13
	B    answer
boolean:
	MOVD 40(R3), R13
	B    answer
object:
	MOVWU 40(R3), R14
	ADD  R14, R1, R14
	MOVBU const_hkUndetectableByteOff(R14), R14
	TBZ  $0, R14, truthy
	B    answer
str:
	// A string's length, flat or a concatenation, is the u32 at its body's start.
	MOVD 40(R3), R14
	ADD  R14, R1, R14
	MOVWU const_hkBody(R14), R14
	CBNZ R14, truthy
answer:
	OUTSLOT(R4)
	MOVD $const_hkKindBool, R5
	STP  (R5, R13), (R4)
	JMP  (R17)
handoff:
	HANDOFF

// handGetPrototypeOf: Object.getPrototypeOf of an object or a function, its [[Prototype]] (null for
// none), a function when its cell is a function's, bound or wrapped one; a proxy, on either side, and
// every other argument (ToObject's) hand off.
TEXT ·handGetPrototypeOf(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $32, R9, R5
	ANDS $0xFFFF, R5, R5
	BEQ  handoff
	MOVD 32(R3), R5
	CMP  $const_hkKindObject, R5
	BEQ  object
	CMP  $const_hkKindFunction, R5
	BNE  handoff
object:
	MOVWU 40(R3), R5
	ADD  R5, R1, R5
	MOVWU const_hkObjInt(R5), R6
	CBZ  R6, plain
	ADD  R6, R1, R6
	MOVBU (R6), R6
	CMP  $const_hkTagProxy, R6
	BEQ  handoff
plain:
	OUTSLOT(R4)
	MOVWU const_hkObjProto(R5), R7
	MOVD $const_hkKindNull, R5
	CBZ  R7, answer
	ADD  R7, R1, R6
	MOVD $const_hkKindObject, R5
	MOVWU const_hkObjInt(R6), R6
	CBZ  R6, answer
	ADD  R6, R1, R6
	MOVBU (R6), R6
	CMP  $const_hkTagProxy, R6
	BEQ  handoff
	CMP  $const_hkTagFuncCell, R6
	BEQ  function
	CMP  $const_hkTagBound, R6
	BEQ  function
	CMP  $const_hkTagWrapped, R6
	BNE  answer
function:
	MOVD $const_hkKindFunction, R5
answer:
	STP  (R5, R7), (R4)
	JMP  (R17)
handoff:
	HANDOFF

// handObjectCall: Object called as a function with an object or a function, which it answers; every
// other argument (a new object or ToObject's wrapper) hands off.
TEXT ·handObjectCall(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $32, R9, R5
	ANDS $0xFFFF, R5, R5
	BEQ  handoff
	LDP  32(R3), (R5, R6)
	CMP  $const_hkKindObject, R5
	BEQ  answer
	CMP  $const_hkKindFunction, R5
	BNE  handoff
answer:
	OUTSLOT(R4)
	STP  (R5, R6), (R4)
	JMP  (R17)
handoff:
	HANDOFF

// handIn: R[a] = R[b] in R[c] for an object or function c and an interned name b: c's own entry at the
// keyed inline cache's own index, else handPropWalk's walk from c with keyHas, which answers whether
// it finds the name (and hands a canonical numeric one off at a level where it could be an element),
// KeyTail only for a name a lazy function's tail holds (the function-meta cell R15 names them).
// Any other key (a computed string not interned, a symbol, a number) and any other c hand off. Selector
// bit 0 is OpForInAlive's: a proxy anywhere on c's chain hands off to the trap-aware visit.
TEXT ·handIn(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVD (R12), R13
	CMP  $const_hkKindObject, R13
	BEQ  object
	CMP  $const_hkKindFunction, R13
	BNE  handoff
object:
	MOVD (R11), R13
	CMP  $const_hkKindSymbol, R13
	BEQ  symbol
	CMP  $const_hkKindString, R13
	BNE  handoff
	MOVWU 8(R12), R4
	MOVWU 8(R11), R12
	ADD  R12, R1, R13
	MOVBU (R13), R14
	CMP  $const_hkTagString, R14
	BNE  internkey
	MOVHU const_hkStrAux(R13), R14
	TST  $const_hkStrInterned, R14
	BEQ  internkey
	TBZ  $48, R9, keyok
	MOVD R4, R5
chain:
	ADD  R5, R1, R6
	MOVWU const_hkObjInt(R6), R7
	CBZ  R7, up
	ADD  R7, R1, R7
	MOVBU (R7), R7
	CMP  $const_hkTagProxy, R7
	BEQ  handoff
up:
	MOVWU const_hkObjProto(R6), R5
	CBNZ R5, chain
keyok:
	// The keyed inline cache (handGetIndex's), probed only: a plain object c's own entry at the key's
	// index answers.
	MOVWU const_hkKeyedIC(R1), R16
	CBZ  R16, kmiss
	MOVD $const_hkPHMul, R6
	MULW R12, R6, R6
	LSRW $const_hkKeyedShift, R6, R6
	ADD  R16, R1, R14
	ADD  $const_hkKeyedKeys, R14, R5
	MOVWU (R5)(R6<<2), R13
	CMP  R12, R13
	BNE  kmiss
	ADD  R4, R1, R3
	MOVWU const_hkObjInt(R3), R13
	CBNZ R13, kmiss
	MOVD $const_hkICEntry, R13
	MADD R13, R14, R6, R14
	// The index's entry, while its offset lies in the cell's direct block.
	MOVWU const_hkICIndex(R14), R13
	MOVD $const_hkPropEntry, R7
	MUL  R7, R13, R13
	MOVWU const_hkCellSize(R3), R7
	SUB  $const_hkEntriesStart, R7, R7
	CMP  R7, R13
	BHS  kmiss
	ADD  R3, R13, R10
	ADD  $const_hkEntriesStart, R10, R10
	MOVWU (R10), R13
	CMP  R12, R13
	BNE  kmiss
	MOVWU 4(R10), R13
	TST  $const_hkPropHidden, R13
	BNE  kmiss
	SLOTA
	MOVD $const_hkKindBool, R14
	MOVD $1, R13
	STP  (R14, R13), (R10)
	JMP  (R17)
kmiss:
	MOVD $(const_hkKeyComputed|const_hkKeyHas), R13
	ADD  R15, R1, R15
	MOVWU const_hkFnMetaPrototype(R15), R14
	CMP  R14, R12
	BEQ  tail
	MOVWU const_hkFnMetaCaller(R15), R14
	CMP  R14, R12
	BEQ  tail
	MOVWU const_hkFnMetaArguments(R15), R14
	CMP  R14, R12
	BEQ  tail
	MOVWU const_hkFnMetaName(R15), R14
	CMP  R14, R12
	BNE  length
	ORR  $const_hkKeyMeta, R13, R13
	B    walk
tail:
	ORR  $const_hkKeyTail, R13, R13
	B    walk
length:
	MOVWU const_hkLengthKey(R1), R14
	CMP  R14, R12
	BNE  walk
	ORR  $(const_hkKeyLength|const_hkKeyMeta), R13, R13
walk:
	AND  $0xFFFF, R9, R9
	ORR  R13<<48, R9, R9
	MOVD ZR, R7
	B    ·handPropWalk(SB)
symbol:
	// A symbol key: a private one's element is a hidden own one, a public one a walk with keySymbol.
	MOVWU 8(R12), R4
	MOVWU 8(R11), R12
	ADD  R12, R1, R13
	MOVHU const_hkStrAux(R13), R14
	TST  $const_hkSymPrivate, R14
	BNE  private
	MOVD $(const_hkKeyComputed|const_hkKeySymbol|const_hkKeyHas), R13
	B    walk
private:
	B    ·handPrivSymHas(SB)
internkey:
	MOVD $·handIn(SB), R3
	B    ·handInternKey(SB)
handoff:
	HANDOFF

// handHasOwnProperty: Object.prototype.hasOwnProperty(key) of an object or function this and an
// interned name key that is not a canonical numeric string: handOwnKey. Any other this or key hands
// off (ToObject's and ToPropertyKey's), as does no key.
TEXT ·handHasOwnProperty(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $32, R9, R5
	ANDS $0xFFFF, R5, R5
	BEQ  handoff
	MOVD (R3), R13
	MOVWU 8(R3), R4
	ADD  $32, R3, R11
	B    ·handOwnKey(SB)
handoff:
	HANDOFF

// handObjectHasOwn: Object.hasOwn(object, key), as handHasOwnProperty with object for this.
TEXT ·handObjectHasOwn(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $32, R9, R5
	AND  $0xFFFF, R5, R5
	CMP  $2, R5
	BLO  handoff
	MOVD 32(R3), R13
	MOVWU 40(R3), R4
	ADD  $48, R3, R11
	B    ·handOwnKey(SB)
handoff:
	HANDOFF

// handOwnKey: whether the object or function R4 (its kind in R13) has an own entry of the interned
// name or the symbol in the slot at R11: handPropWalk's walk of it alone (keyHas, keyOwn), answering
// in the out slot (keyOut), KeyTail for any name, so a lazy function's tail materializes on the
// bytecode tier. A private symbol's element is a hidden one: it hands off.
TEXT ·handOwnKey(SB), NOSPLIT|NOFRAME, $0-0
	CMP  $const_hkKindObject, R13
	BEQ  object
	CMP  $const_hkKindFunction, R13
	BNE  handoff
object:
	MOVD (R11), R13
	CMP  $const_hkKindSymbol, R13
	BEQ  symbol
	CMP  $const_hkKindString, R13
	BNE  handoff
	MOVWU 8(R11), R12
	ADD  R12, R1, R13
	MOVBU (R13), R14
	CMP  $const_hkTagString, R14
	BNE  handoff
	MOVHU const_hkStrAux(R13), R14
	TST  $const_hkStrInterned, R14
	BEQ  handoff
	TST  $const_hkStrCanonNumeric, R14
	BNE  handoff
	MOVD $(const_hkKeyComputed|const_hkKeyTail|const_hkKeyHas|const_hkKeyOwn|const_hkKeyOut), R13
	MOVWU const_hkNameKey(R1), R14
	CMP  R14, R12
	BEQ  ometa
	MOVWU const_hkLengthKey(R1), R14
	CMP  R14, R12
	BNE  walk
	ORR  $const_hkKeyLength, R13, R13
ometa:
	ORR  $const_hkKeyMeta, R13, R13
walk:
	AND  $0xFFFF, R9, R9
	ORR  R13<<48, R9, R9
	MOVD ZR, R7
	B    ·handPropWalk(SB)
symbol:
	MOVWU 8(R11), R12
	ADD  R12, R1, R13
	MOVHU const_hkStrAux(R13), R14
	TST  $const_hkSymPrivate, R14
	BNE  handoff
	MOVD $(const_hkKeyComputed|const_hkKeySymbol|const_hkKeyHas|const_hkKeyOwn|const_hkKeyOut), R13
	B    walk
handoff:
	HANDOFF

// handForOfClose: OpForOfFastClose, nothing while R15's for-of table's %ArrayIteratorPrototype% has
// no `return` latched (value.ObjIterReturnDefined, set-only and on every realm's prototype together);
// latched, or the table unarmed, the bytecode tier closes the elided iterator.
TEXT ·handForOfClose(SB), NOSPLIT|NOFRAME, $0-0
	ADD  R15, R1, R15
	MOVWU const_hkForOfIterProto(R15), R13
	CBZ  R13, handoff
	ADD  R13, R1, R13
	MOVWU const_hkObjFlags(R13), R13
	TST  $const_hkIterReturnDef, R13
	BNE  handoff
	JMP  (R17)
handoff:
	HANDOFF

// handSetHome: OpSetHome, R[a]'s [[HomeObject]] R[b] when R[a] is a function (an object whose internal
// cell is a function cell) and R[b] an object, a raw store as the bytecode tier's step makes it;
// anything else is left.
TEXT ·handSetHome(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVD (R10), R13
	CMP  $const_hkKindFunction, R13
	BEQ  fn
	CMP  $const_hkKindObject, R13
	BNE  done
fn:
	MOVWU 8(R10), R13
	ADD  R13, R1, R13
	MOVWU const_hkObjInt(R13), R13
	CBZ  R13, done
	ADD  R13, R1, R13
	MOVBU (R13), R14
	CMP  $const_hkTagFuncCell, R14
	BNE  done
	MOVD (R11), R14
	CMP  $const_hkKindFunction, R14
	BEQ  home
	CMP  $const_hkKindObject, R14
	BNE  done
home:
	MOVBU const_hkGCFlags(R13), R15
	TBZ  $const_hkOldBit, R15, store
	TBZ  $const_hkRememberedBit, R15, handoff
store:
	MOVWU 8(R11), R14
	MOVW R14, const_hkFuncHome(R13)
done:
	JMP  (R17)
handoff:
	HANDOFF

// SFIELDS leaves in ctx the address of the internal fields' context of the object whose ref is obj,
// handing off when its first entry is not them (the private entry named key); t is scratch, ctx not
// obj.
#define SFIELDS(obj, key, ctx, t) \
	ADD  obj, R1, ctx; \
	MOVWU const_hkObjCount(ctx), t; \
	CBZW t, handoff; \
	MOVWU const_hkEntName(ctx), t; \
	CMPW key, t; \
	BNE  handoff; \
	MOVWU const_hkEntFlags(ctx), t; \
	AND  $const_hkPropHidden, t, t; \
	CMP  $const_hkPropPrivate, t; \
	BNE  handoff; \
	MOVD const_hkEntValue(ctx), t; \
	CMP  $const_hkKindContext, t; \
	BNE  handoff; \
	MOVWU (const_hkEntValue+8)(ctx), ctx; \
	ADD  ctx, R1, ctx

// SFIELD leaves in slot the address of field i of the context at ctx, handing off past its end.
#define SFIELD(ctx, i, slot, t) \
	MOVWU const_hkCtxLen(ctx), t; \
	CMP  t, i; \
	BHS  handoff; \
	ADD  i<<4, ctx, slot; \
	ADD  $const_hkCtxSlots, slot, slot

// SDATA is the integer of the Number at byte off of the data's slots (FASTDATA's R4) in r.
#define SDATA(off, r) \
	FMOVD (const_hkElemCellBase+off)(R4), F0; \
	FCVTZSD F0, r

// GETTERMISS makes in place the getter's call a field getter's read does not answer (GoCallGetter):
// the getter's cell in hkScratch0, the read's operands in R9.
#define GETTERMISS \
	MOVWU R9, R9; \
	ORR  $(1<<const_hkGoCallGetterBit), R9, R9; \
	MOVD R9, const_hkScratch1(R1); \
	MOVD const_hkGoCall(R1), R16; \
	JMP  (R16)

// SKIND hands off unless the value at slot is of kind k.
#define SKIND(slot, k, t) \
	MOVD (slot), t; \
	CMP  $k, t; \
	BNE  handoff

// PROPSCAN finds the own entry named by the string ref in R4 among the first hkPrivScanMax entries of
// the object whose ref is in R5, whose flags masked by mask are want, and reaches found with its
// address in R8; with none among them it goes to absent. It clobbers R3-R8 and R15.
#define PROPSCAN(mask, want, absent) \
	ADD  R5, R1, R3; \
	MOVWU const_hkObjCount(R3), R5; \
	CBZ  R5, absent; \
	CMP  $const_hkPrivScanMax, R5; \
	BLS  counted; \
	MOVD $const_hkPrivScanMax, R5; \
counted: \
	MOVWU const_hkCellSize(R3), R6; \
	ADD  $(const_hkEntriesStart+const_hkDirectProps*const_hkPropEntry), R3, R7; \
	CMP  $const_hkObjTotal, R6; \
	BEQ  scan; \
	ADD  $(const_hkEntriesStart+const_hkFnDirect*const_hkPropEntry), R3, R7; \
	CMP  $const_hkFnObjTotal, R6; \
	BEQ  scan; \
	ADD  R6, R3, R7; \
scan: \
	ADD  $const_hkEntriesStart, R3, R8; \
	MOVD $const_hkObjNext, R15; \
entry: \
	ADD  $const_hkPropEntry, R8, R6; \
	CMP  R7, R6; \
	BHI  nextblock; \
	MOVWU (R8), R6; \
	CMP  R4, R6; \
	BNE  skip; \
	MOVWU 4(R8), R6; \
	AND  $mask, R6, R6; \
	CMP  $want, R6; \
	BEQ  found; \
skip: \
	ADD  $const_hkPropEntry, R8, R8; \
	SUBS $1, R5, R5; \
	BNE  entry; \
	B    absent; \
nextblock: \
	MOVWU (R3)(R15), R3; \
	CBZ  R3, absent; \
	ADD  R3, R1, R3; \
	ADD  $const_hkExtEntries, R3, R8; \
	ADD  $(const_hkExtEntries+const_hkExtProps*const_hkPropEntry), R3, R7; \
	MOVD $const_hkExtNext, R15; \
	B    entry

// PRIVSCAN finds the own private element keyed by the string in the slot at R12 of the object or
// function in the slot at R11 whose flags masked by mask are private (privateEntry's for
// hkPropHidden) by a walk of at most hkPrivScanMax entries, and reaches found with the entry's
// address in R8; with none among them it goes to absent, and anything else hands off. It clobbers
// R3-R8 and R15.
#define PRIVSCAN(mask, absent) \
	MOVD (R11), R13; \
	CMP  $const_hkKindObject, R13; \
	BEQ  obj; \
	CMP  $const_hkKindFunction, R13; \
	BNE  handoff; \
obj: \
	MOVD (R12), R13; \
	CMP  $const_hkKindString, R13; \
	BNE  handoff; \
	MOVWU 8(R12), R4; \
	MOVWU 8(R11), R5; \
	PROPSCAN(mask, const_hkPropPrivate, absent)

// handGetPrivate: OpGetPrivate, R[a] = R[b].#k for the private key string in R[c]: the value in the
// box of R[b]'s own private data element keyed k (privateEntry), found by a walk of its first
// hkPrivScanMax entries. An absent element (the TypeError), one past them and anything else hand off.
TEXT ·handGetPrivate(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	PRIVSCAN(const_hkPropHidden, handoff)
found:
	MOVD const_hkPropValue(R8), R6
	CMP  $const_hkKindBox, R6
	BNE  handoff
	MOVWU (const_hkPropValue+8)(R8), R6
	ADD  R6, R1, R6
	LDP  const_hkBody(R6), (R13, R14)
	STP  (R13, R14), (R10)
	JMP  (R17)
handoff:
	HANDOFF

// handSetPrivate: OpSetPrivate, R[a].#k = R[c] for the private key string in R[b], into the box of
// R[a]'s own private data element keyed k, as handGetPrivate finds it; a store the box's barrier
// needs (STOREBOX) and anything handGetPrivate hands off hand off.
TEXT ·handSetPrivate(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVD R12, R14
	MOVD R11, R12
	MOVD R10, R11
	PRIVSCAN(const_hkPropHidden, handoff)
found:
	MOVD const_hkPropValue(R8), R6
	CMP  $const_hkKindBox, R6
	BNE  handoff
	MOVWU (const_hkPropValue+8)(R8), R13
	MOVD R14, R11
	ADD  R13, R1, R14
	STOREBOX

// handAddPrivate: OpAddPrivate, R[a].#k = R[c] installed as R[a]'s new private element for the
// private key string in R[b] (addPrivate): the entry {k, private | writable, a new box holding R[c]}
// appended as handDefineProp appends one, to the objects it takes that have no hash index. An
// element of the key already there (privateAddGuard's TypeError) and everything else hand off.
TEXT ·handAddPrivate(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVD (R10), R13
	CMP  $const_hkKindObject, R13
	BNE  handoff
	MOVD (R11), R13
	CMP  $const_hkKindString, R13
	BEQ  keykind
	CMP  $const_hkKindSymbol, R13
	BNE  handoff
keykind:
	MOVWU 8(R10), R3
	ADD  R3, R1, R4
	MOVWU const_hkObjInt(R4), R13
	CBNZ R13, handoff
	MOVWU const_hkObjFlags(R4), R13
	MOVD $(const_hkDefineFlags|const_hkChainLink), R14
	TST  R14, R13
	BNE  handoff
	MOVWU const_hkObjNext(R4), R13
	CBZ  R13, hashless
	ADD  R13, R1, R13
	MOVWU const_hkExtHash(R13), R13
	CBNZ R13, handoff
hashless:
	MOVWU const_hkObjCount(R4), R6
	CMP  $const_hkAppendMax, R6
	BHS  handoff
	MOVWU 8(R11), R5
	SHAPESTEP(R4, R5, R6, R13, R14, R15, R16, R7, const_hkPrivAttrs, const_hkPrivAttrsHi, const_hkPrivEdge, handoff)
	// R8: the direct block's capacity, from the cell's size.
	MOVWU const_hkCellSize(R4), R13
	MOVD $const_hkDirectProps, R8
	CMP  $const_hkObjTotal, R13
	BEQ  scan
	SUB  $const_hkEntriesStart, R13, R13
	MOVD $const_hkPropEntry, R8
	UDIV R8, R13, R8
scan:
	// No entry of the key, as handDefineProp finds none.
	MOVWU const_hkObjShape(R4), R13
	CBZ  R13, scanned
	MOVD const_hkScratch2(R1), R13
	CBNZ R13, place
scanned:
	MOVD R4, R11
	ADD  $const_hkEntriesStart, R4, R7
	MOVD $const_hkObjNext, R15
	MOVD R6, R16
	MOVD R8, R13
	CBZ  R16, place
block:
	CMP  R13, R16
	CSEL LO, R16, R13, R14
	SUB  R14, R16, R16
entry:
	MOVWU (R7), R13
	CMP  R5, R13
	BEQ  handoff
	ADD  $const_hkPropEntry, R7, R7
	SUBS $1, R14, R14
	BNE  entry
	CBZ  R16, place
	MOVWU (R11)(R15), R11
	CBZ  R11, handoff
	ADD  R11, R1, R11
	ADD  $const_hkExtEntries, R11, R7
	MOVD $const_hkExtProps, R13
	MOVD $const_hkExtNext, R15
	B    block
place:
	// R10: a new box holding R[c], bumped from the allocation buffer.
rebump2:
	MOVD const_hkHeapNext(R1), R10
	ADD  $const_hkBoxTotal, R10, R13
	MOVD const_hkHeapLimit(R1), R14
	CMP  R14, R13
	BHI  refill2
	MOVD R13, const_hkHeapNext(R1)
	ADD  R10, R1, R13
	MOVD $const_hkBoxHeader, R14
	MOVD R14, (R13)
	LDP  (R12), (R14, R15)
	STP  (R14, R15), const_hkBody(R13)
	// R7: where the entry goes.
	CMP  R8, R6
	BHS  ext
	REMEMBER(R3, R13, R11, handoff)
direct:
	MOVD R4, R11
	MOVD $const_hkPropEntry, R13
	MADD R13, R4, R6, R7
	ADD  $const_hkEntriesStart, R7, R7
	B    write
ext:
	// The entry's extension cell: block (count-capacity)/ExtProps of the chain, slot the rest.
	MOVBU const_hkGCFlags(R4), R13
	TBNZ $const_hkOldBit, R13, handoff
	SUB  R8, R6, R13
	LSR  $3, R13, R14
	AND  $7, R13, R16
	MOVD R4, R11
	MOVD $const_hkObjNext, R15
hop:
	MOVWU (R11)(R15), R13
	CBNZ R13, linked
	// The chain ends here: only a new block's first slot opens a cell.
	CBNZ R14, handoff
	CBNZ R16, handoff
rebump:
	MOVD const_hkHeapNext(R1), R13
	ADD  $const_hkExtTotal, R13, R7
	MOVD const_hkHeapLimit(R1), R12
	CMP  R12, R7
	BHI  refill
	MOVD R7, const_hkHeapNext(R1)
	ADD  R13, R1, R7
	MOVD $const_hkExtHeader, R12
	MOVD R12, (R7)
	ADD  $8, R7, R7
	MOVD $(const_hkExtTotal/8-1), R12
zero:
	MOVD.P ZR, 8(R7)
	SUB  $1, R12, R12
	CBNZ R12, zero
	MOVW R13, (R11)(R15)
linked:
	ADD  R13, R1, R11
	MOVD $const_hkExtNext, R15
	SUBS $1, R14, R14
	BPL  hop
	MOVD $const_hkPropEntry, R13
	MADD R13, R11, R16, R7
	ADD  $const_hkExtEntries, R7, R7
write:
	MOVW R5, (R7)
	MOVD $const_hkPrivFlags, R14
	MOVW R14, 4(R7)
	MOVD $const_hkKindBox, R13
	STP  (R13, R10), const_hkPropValue(R7)
	ADD  $1, R6, R6
	MOVW R6, const_hkObjCount(R4)
	MOVWU const_hkScratch2(R1), R13
	MOVW R13, const_hkObjShape(R4)
	JMP  (R17)
refill:
	REFILL(rebump)
	B    handoff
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
	PRIVSCAN(const_hkPropHidden, absent)
found:
	MOVD $1, R14
	B    answer
absent:
	MOVWU 8(R11), R5
	ADD  R5, R1, R3
	MOVWU const_hkObjCount(R3), R5
	CMP  $const_hkPrivScanMax, R5
	BHI  handoff
no:
	MOVD ZR, R14
answer:
	MOVD $const_hkKindBool, R13
	STP  (R13, R14), (R10)
	JMP  (R17)
handoff:
	HANDOFF

// handInternKey: a string key of handSetIndex or handIn that is not an interned cell, replaced in its
// slot (R11, slot b) by the interned cell holding its bytes, or by the flat cell a flattened rope
// caches, and the kernel in R3 entered again with its registers as they were. The string is the same
// value to every reader, so the slot may be rewritten. A key the intern table lacks (a new property
// name, whose interning allocates) and a rope not yet flattened hand off. R15, the kernel's own
// input, and R9, R17 are kept.
TEXT ·handInternKey(SB), NOSPLIT|NOFRAME, $0-0
	FMOVD R3, F0
	MOVWU 8(R11), R12
	ADD  R12, R1, R13
	MOVBU (R13), R14
	CMP  $const_hkTagString, R14
	BEQ  flat
	CMP  $const_hkTagConsString, R14
	BNE  handoff
	MOVWU const_hkConsRight(R13), R14
	CBNZ R14, handoff
	MOVWU const_hkConsLeft(R13), R12
	ADD  R12, R1, R13
	MOVBU (R13), R14
	CMP  $const_hkTagString, R14
	BNE  handoff
flat:
	MOVHU const_hkStrAux(R13), R14
	TST  $const_hkStrInterned, R14
	BNE  resolved
	// The intern table probed as handGetIndex's intern does: R5 the table, R8 the hash, R7 the bucket,
	// R16 the probes left, R14 the mask.
	MOVWU const_hkInternHash(R1), R5
	CBZ  R5, handoff
	ADD  R5, R1, R5
	MOVWU const_hkBody(R13), R6
	ADD  $const_hkStrBytes, R13, R10
	MOVD $const_hkFNVBasis, R8
	MOVD $const_hkFNVPrime, R3
ihash:
	CBZ  R6, iprobe
	MOVBU.P 1(R10), R12
	EORW R12, R8, R8
	MULW R3, R8, R8
	SUB  $1, R6, R6
	B    ihash
iprobe:
	MOVWU const_hkIHCap(R5), R16
	SUB  $1, R16, R14
	AND  R14, R8, R7
ibucket:
	CBZ  R16, handoff
	ADD  R7<<3, R5, R4
	MOVWU (const_hkIHBuckets+4)(R4), R6
	CBZ  R6, handoff
	MOVWU const_hkIHBuckets(R4), R12
	CMP  R8, R12
	BNE  inext
	ADD  R6, R1, R4
	MOVWU const_hkBody(R4), R12
	MOVWU const_hkBody(R13), R10
	CMP  R10, R12
	BNE  inext
	FMOVD R6, F1
	MOVD R12, R6
	ADD  $const_hkStrBytes, R4, R4
	ADD  $const_hkStrBytes, R13, R10
icmp:
	CBZ  R6, ifound
	MOVBU.P 1(R4), R12
	MOVBU.P 1(R10), R3
	CMP  R3, R12
	BNE  inext
	SUB  $1, R6, R6
	B    icmp
inext:
	ADD  $1, R7, R7
	AND  R14, R7, R7
	SUB  $1, R16, R16
	B    ibucket
ifound:
	FMOVD F1, R12
	ADD  R12, R1, R4
	MOVHU const_hkStrAux(R4), R4
	TST  $const_hkStrInterned, R4
	BEQ  handoff
resolved:
	MOVW R12, 8(R11)
	FMOVD F0, R3
	JMP  (R3)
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
	// Selector 1 is OpDeleteProp's: the key the name constant c.
	TBZ  $48, R9, keyed
	LSR  $32, R9, R12
	AND  $0xFFFF, R12, R12
	ADD  R12<<4, R2, R12
keyed:
	MOVD (R11), R13
	CMP  $const_hkKindObject, R13
	BNE  handoff
	MOVD (R12), R13
	CMP  $const_hkKindSymbol, R13
	BEQ  symbol
	CMP  $const_hkKindString, R13
	BNE  handoff
	MOVWU 8(R12), R5
	ADD  R5, R1, R13
	MOVBU (R13), R14
	CMP  $const_hkTagString, R14
	BNE  internkey
	MOVHU const_hkStrAux(R13), R14
	TST  $const_hkStrInterned, R14
	BEQ  internkey
	TST  $const_hkStrCanonNumeric, R14
	BNE  handoff
	B    object
internkey:
	TBNZ $48, R9, handoff
	MOVD R12, R11
	MOVD $·handDeleteIndex(SB), R3
	B    ·handInternKey(SB)
symbol:
	MOVWU 8(R12), R5
	ADD  R5, R1, R13
	MOVHU const_hkStrAux(R13), R14
	TST  $const_hkSymPrivate, R14
	BNE  handoff
object:
	// R3: the object; R7 the entry, R8 the entries left in its block, R6 in all, R15 the block's cell.
	MOVWU 8(R11), R4
	ADD  R4, R1, R3
	MOVWU const_hkObjFlags(R3), R13
	MOVD $(const_hkDefineFlags|const_hkChainLink|const_hkObjNamespace), R14
	TST  R14, R13
	BNE  handoff
	MOVWU const_hkObjInt(R3), R13
	CBNZ R13, handoff
	MOVWU const_hkObjNext(R3), R13
	CBZ  R13, direct
	ADD  R13, R1, R13
	MOVWU const_hkExtHash(R13), R13
	CBNZ R13, handoff
direct:
	MOVWU const_hkObjCount(R3), R6
	MOVWU const_hkCellSize(R3), R8
	SUB  $const_hkEntriesStart, R8, R8
	MOVD $const_hkPropEntry, R13
	UDIV R13, R8, R8
	ADD  $const_hkEntriesStart, R3, R7
	MOVD R3, R15
scan:
	CBZ  R6, absent
	CBNZ R8, probe
	CMP  R3, R15
	BEQ  scanobj
	MOVWU const_hkExtNext(R15), R15
	B    scanext
scanobj:
	MOVWU const_hkObjNext(R15), R15
scanext:
	CBZ  R15, handoff
	ADD  R15, R1, R15
	ADD  $const_hkExtEntries, R15, R7
	MOVD $const_hkExtProps, R8
probe:
	MOVWU (R7), R13
	CMP  R5, R13
	BNE  next
	MOVWU 4(R7), R13
	TST  $const_hkPropHidden, R13
	BEQ  found
next:
	ADD  $const_hkPropEntry, R7, R7
	SUB  $1, R8, R8
	SUB  $1, R6, R6
	B    scan
absent:
	MOVD $const_hkKindBool, R13
	MOVD $1, R14
	STP  (R13, R14), (R10)
	JMP  (R17)
found:
	// The object and every cell from the entry's block on take the shift's writes: each young or
	// already remembered.
	MOVWU 4(R7), R13
	TST  $const_hkPropConfigurable, R13
	BEQ  handoff
	MOVBU const_hkGCFlags(R3), R13
	TBZ  $const_hkOldBit, R13, young
	TBZ  $const_hkRememberedBit, R13, handoff
young:
	MOVD R15, R14
gated:
	MOVBU const_hkGCFlags(R14), R13
	TBZ  $const_hkOldBit, R13, gatednext
	TBZ  $const_hkRememberedBit, R13, handoff
gatednext:
	CMP  R3, R14
	BEQ  gatedobj
	MOVWU const_hkExtNext(R14), R14
	B    gatedlink
gatedobj:
	MOVWU const_hkObjNext(R14), R14
gatedlink:
	CBZ  R14, shape
	ADD  R14, R1, R14
	B    gated
shape:
	MOVWU const_hkObjShape(R3), R13
	CBZ  R13, shift
	CMP  $1, R6
	BNE  demote
	ADD  R13, R1, R13
	MOVWU const_hkShapeParent(R13), R13
	B    setshape
demote:
	MOVD ZR, R13
setshape:
	MOVW R13, const_hkObjShape(R3)
shift:
	// Each later entry one down, from the next block's first into this block's last.
	CMP  $1, R6
	BEQ  clear
	CMP  $1, R8
	BNE  sameblock
	CMP  R3, R15
	BEQ  shiftobj
	MOVWU const_hkExtNext(R15), R15
	B    shiftext
shiftobj:
	MOVWU const_hkObjNext(R15), R15
shiftext:
	ADD  R15, R1, R15
	ADD  $const_hkExtEntries, R15, R14
	MOVD $(const_hkExtProps+1), R8
	B    move
sameblock:
	ADD  $const_hkPropEntry, R7, R14
move:
	MOVD (R14), R13
	MOVD R13, (R7)
	LDP  const_hkPropValue(R14), (R12, R13)
	STP  (R12, R13), const_hkPropValue(R7)
	MOVD R14, R7
	SUB  $1, R8, R8
	SUB  $1, R6, R6
	B    shift
clear:
	MOVD ZR, (R7)
	STP  (ZR, ZR), const_hkPropValue(R7)
	MOVWU const_hkObjCount(R3), R13
	SUB  $1, R13, R13
	MOVW R13, const_hkObjCount(R3)
	MOVWU const_hkObjFlags(R3), R13
	AND  $const_hkNamesKeep, R13, R13
	MOVW R13, const_hkObjFlags(R3)
	MOVD $const_hkKindBool, R13
	MOVD $1, R14
	STP  (R13, R14), (R10)
	JMP  (R17)
handoff:
	HANDOFF

// handPrivSymGet: handGetIndex's read of a private symbol, as privateSymGet reads it: the value in the
// box of the object's or function's own private element keyed by the symbol, found by a walk of its
// first hkPrivScanMax entries, undefined when it has none and no more entries than that. The chain, an
// accessor and a proxy's trap are never asked.
TEXT ·handPrivSymGet(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVWU 8(R12), R4
	MOVWU 8(R11), R5
	PROPSCAN(const_hkPropHidden, const_hkPropPrivate, absent)
found:
	MOVD const_hkPropValue(R8), R6
	CMP  $const_hkKindBox, R6
	BNE  handoff
	MOVWU (const_hkPropValue+8)(R8), R6
	ADD  R6, R1, R6
	LDP  const_hkBody(R6), (R13, R14)
	STP  (R13, R14), (R10)
	JMP  (R17)
absent:
	MOVWU 8(R11), R5
	ADD  R5, R1, R3
	MOVWU const_hkObjCount(R3), R5
	CMP  $const_hkPrivScanMax, R5
	BHI  handoff
	MOVD $const_hkKindUndef, R13
	STP  (R13, ZR), (R10)
	JMP  (R17)
handoff:
	HANDOFF

// handPrivSymSet: handSetIndex's write of a private symbol, as privateSymSet writes it, to an object:
// into the box of its own writable private data element, as handSetPrivate stores into one; with none
// among its first hkPrivScanMax entries and no more than that, handAddPrivate's append, whose element
// is a private symbol's added one too. A read-only or accessor element hands off, and so does an add
// to a non-extensible object, which handAddPrivate refuses.
TEXT ·handPrivSymSet(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVD (R10), R13
	CMP  $const_hkKindObject, R13
	BNE  handoff
	MOVWU 8(R11), R4
	MOVWU 8(R10), R5
	PROPSCAN(const_hkPropHidden, const_hkPropPrivate, absent)
found:
	MOVD const_hkPropValue(R8), R6
	CMP  $const_hkKindBox, R6
	BNE  handoff
	MOVWU 4(R8), R6
	TST  $const_hkPropWritable, R6
	BEQ  handoff
	MOVWU (const_hkPropValue+8)(R8), R13
	MOVD R12, R11
	ADD  R13, R1, R14
	STOREBOX
absent:
	MOVWU 8(R10), R5
	ADD  R5, R1, R3
	MOVWU const_hkObjCount(R3), R5
	CMP  $const_hkPrivScanMax, R5
	BHI  handoff
	B    ·handAddPrivate(SB)

// handPrivSymHas: handIn's test of a private symbol, as privateSymHas tests it, of an object or
// function: whether it has an own private element keyed by the symbol, found as handPrivSymGet finds
// it.
TEXT ·handPrivSymHas(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVWU 8(R11), R4
	MOVWU 8(R12), R5
	PROPSCAN(const_hkPropHidden, const_hkPropPrivate, absent)
found:
	MOVD $1, R14
	B    answer
absent:
	MOVWU 8(R12), R5
	ADD  R5, R1, R3
	MOVWU const_hkObjCount(R3), R5
	CMP  $const_hkPrivScanMax, R5
	BHI  handoff
	MOVD ZR, R14
answer:
	MOVD $const_hkKindBool, R13
	STP  (R13, R14), (R10)
	JMP  (R17)
handoff:
	HANDOFF

// handGetPrivateMethod: OpGetPrivateMethod, R[a] = R[b].#m for the private key string in R[c]
// (getPrivateMethod): the function of R[b]'s own private method keyed m, in the entry or its box, or
// what its private accessor's getter returns (handGetterCall), found as handGetPrivate finds an
// element. An absent member (the TypeError) and anything else hand off.
TEXT ·handGetPrivateMethod(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	PRIVSCAN(const_hkPropHidden, handoff)
found:
	MOVWU 4(R8), R6
	AND  $const_hkPropAccessor, R6, R6
	CBNZ R6, getter
	MOVD const_hkPropValue(R8), R13
	CMP  $const_hkKindBox, R13
	BNE  raw
	MOVWU (const_hkPropValue+8)(R8), R6
	ADD  R6, R1, R6
	LDP  const_hkBody(R6), (R13, R14)
	B    answer
raw:
	LDP  const_hkPropValue(R8), (R13, R14)
answer:
	STP  (R13, R14), (R10)
	JMP  (R17)
getter:
	MOVD R8, R10
	B    ·handGetterCall(SB)
handoff:
	HANDOFF

// handFieldGetter: the native builtin of a field-test getter (js.FastFieldTest) called as a function,
// which hands off to its Go function; handGetterCall runs the getter in handFieldGet.
TEXT ·handFieldGetter(SB), NOSPLIT|NOFRAME, $0-0
	HANDOFF

// handFieldGet: a property read's call of a field-test getter (js.FastFieldTest), R4 the getter's
// function cell, R9 the read's operands and R17 its return: R[a] is the Boolean
// (bits & data[2]) == data[3] && (bits & data[4]) != data[5], bits the Number in the internal field
// data[1] of the object that is the plain own property data[0] of R[b], an object whose first entry is
// its internal fields (the private entry named data's key); with a second property named at data[7],
// the test holds on that one's object too. Anything else Go makes in place (GETTERMISS); a global's
// read hands off.
TEXT ·handFieldGet(SB), NOSPLIT|NOFRAME, $0-0
	TBNZ $const_hkOpsGlobal, R9, global
	SUB  R1, R4, R5
	MOVD R5, const_hkScratch0(R1)
	MOVWU const_hkFastData(R4), R13
	CBZ  R13, handoff
	ADD  R13, R1, R13
	MOVWU const_hkObjInt(R13), R13
	CBZ  R13, handoff
	ADD  R13, R1, R13
	MOVBU (R13), R5
	CMP  $const_hkTagElements, R5
	BNE  handoff
	MOVBU const_hkElemFmt(R13), R5
	TST  $const_hkElemStride8, R5
	BNE  handoff
	MOVWU const_hkElemLength(R13), R5
	CMP  $8, R5
	BLO  handoff
	MOVD $0, R5
	FMOVD R5, F2
	MOVWU (const_hkElemCellBase+24)(R13), R4
pass:
	LSR  $16, R9, R8
	AND  $0xFFFF, R8, R8
	ADD  R8<<4, R0, R8
	MOVD (R8), R5
	CMP  $const_hkKindObject, R5
	BNE  handoff
	MOVWU 8(R8), R5
	PROPSCAN(const_hkPropNotPlain, 0, handoff)
found:
	MOVD const_hkPropValue(R8), R5
	CMP  $const_hkKindObject, R5
	BNE  handoff
	MOVWU (const_hkPropValue+8)(R8), R5
	MOVWU (const_hkElemCellBase+8)(R13), R7
	SFIELDS(R5, R7, R6, R3)
	// The state has the number of fields this pass's property is to have: data[7], or data[8] on the second.
	FMOVD F2, R5
	LSL  $4, R5, R5
	ADD  R13, R5, R5
	FMOVD (const_hkElemCellBase+120)(R5), F0
	FCVTZSD F0, R5
	MOVWU const_hkCtxLen(R6), R7
	CMP  R5, R7
	BNE  handoff
	MOVD R13, R4
	SDATA(40, R7)
	SFIELD(R6, R7, R14, R8)
	SKIND(R14, const_hkKindNumber, R8)
	FMOVD 8(R14), F1
	FCVTZSD F1, R12
	SDATA(56, R5)
	SDATA(72, R7)
	AND  R5, R12, R3
	CMP  R7, R3
	BNE  no
	SDATA(88, R5)
	SDATA(104, R7)
	AND  R5, R12, R3
	CMP  R7, R3
	BEQ  no
	// The test holds on this state: with a second state's property named last in the data, it must
	// hold there too.
	FMOVD F2, R5
	CBNZ R5, yes
	MOVWU const_hkElemLength(R13), R5
	CMP  $10, R5
	BLO  yes
	MOVWU (const_hkElemCellBase+152)(R13), R4
	MOVD $1, R5
	FMOVD R5, F2
	B    pass
yes:
	MOVD $1, R3
	B    answer
no:
	MOVD $0, R3
answer:
	SLOTA
	MOVD $const_hkKindBool, R5
	STP  (R5, R3), (R10)
	JMP  (R17)
handoff:
	GETTERMISS
global:
	HANDOFF

// handFieldRead: the native builtin of a cached-field getter (js.FastFieldRead) called as a function,
// which hands off to its Go function; handGetterCall runs the getter in handFieldReadGet.
TEXT ·handFieldRead(SB), NOSPLIT|NOFRAME, $0-0
	HANDOFF

// handFieldReadGet: a property read's call of a cached-field getter (js.FastFieldRead), R4 the getter's
// function cell, R9 the read's operands and R17 its return: R[a] is the internal field data[1] of R[b],
// an object whose first entry is its internal fields (the private entry named data's key), once the
// field is not undefined. Anything else Go makes in place (GETTERMISS); a global's read hands off.
TEXT ·handFieldReadGet(SB), NOSPLIT|NOFRAME, $0-0
	TBNZ $const_hkOpsGlobal, R9, global
	SUB  R1, R4, R5
	MOVD R5, const_hkScratch0(R1)
	MOVWU const_hkFastData(R4), R13
	CBZ  R13, handoff
	ADD  R13, R1, R13
	MOVWU const_hkObjInt(R13), R13
	CBZ  R13, handoff
	ADD  R13, R1, R13
	MOVBU (R13), R5
	CMP  $const_hkTagElements, R5
	BNE  handoff
	MOVBU const_hkElemFmt(R13), R5
	TST  $const_hkElemStride8, R5
	BNE  handoff
	MOVWU const_hkElemLength(R13), R5
	CMP  $5, R5
	BLO  handoff
	LSR  $16, R9, R8
	AND  $0xFFFF, R8, R8
	ADD  R8<<4, R0, R8
	MOVD (R8), R5
	CMP  $const_hkKindObject, R5
	BNE  handoff
	MOVWU 8(R8), R5
	MOVWU (const_hkElemCellBase+8)(R13), R7
	SFIELDS(R5, R7, R6, R3)
	// The object has the data's number of fields and its brand in the data's brand field.
	MOVD R13, R4
	SDATA(40, R7)
	MOVWU const_hkCtxLen(R6), R5
	CMP  R7, R5
	BNE  handoff
	SDATA(56, R7)
	SFIELD(R6, R7, R14, R8)
	LDP  (R14), (R5, R3)
	LDP  (const_hkElemCellBase+64)(R13), (R7, R8)
	CMP  R7, R5
	BNE  handoff
	CMP  R8, R3
	BNE  handoff
	SDATA(24, R7)
	SFIELD(R6, R7, R14, R8)
	MOVD (R14), R5
	CMP  $const_hkKindUndef, R5
	BEQ  handoff
	LDP  (R14), (R5, R3)
	SLOTA
	STP  (R5, R3), (R10)
	JMP  (R17)
handoff:
	GETTERMISS
global:
	HANDOFF

// handClosureUpvalBox: OpClosureUpvalBox, R[a] = the box of upvalue c of the JavaScript function in
// R[b]: the closure splice's guard has proven R[b] runs the function whose upvalue c it names, so a
// host or bound function, a function with no upvalues, an upvalue past the array's count (its
// header's Aux) and anything else hand off.
TEXT ·handClosureUpvalBox(SB), NOSPLIT|NOFRAME, $0-0
	SLOTA
	LSR  $16, R9, R11
	AND  $0xFFFF, R11, R11
	ADD  R11<<4, R0, R11
	LSR  $32, R9, R12
	AND  $0xFFFF, R12, R12
	MOVD (R11), R5
	CMP  $const_hkKindFunction, R5
	BNE  handoff
	MOVWU 8(R11), R5
	ADD  R5, R1, R5
	MOVWU const_hkObjInt(R5), R5
	CBZ  R5, handoff
	ADD  R5, R1, R5
	MOVBU (R5), R6
	CMP  $const_hkTagFuncCell, R6
	BNE  handoff
	MOVWU const_hkFuncKind(R5), R6
	CMP  $const_hkFuncKindJS, R6
	BNE  handoff
	MOVWU const_hkFuncUpvals(R5), R6
	CBZ  R6, handoff
	ADD  R6, R1, R6
	MOVHU const_hkCellAux(R6), R7
	CMP  R7, R12
	BHS  handoff
	ADD  R12<<2, R6, R6
	MOVWU const_hkBody(R6), R6
	MOVD $const_hkKindBox, R5
	STP  (R5, R6), (R10)
	JMP  (R17)
handoff:
	HANDOFF

// handListAppend: list.append(x) of one argument on a Python list (KList) with room in its elements
// cell, as the PyListAppend template appends: the element counted one reference more, over the
// uncounted hole past the end, and the length one more; the answer is None. A full list (it grows into
// a new cell), an old elements cell (Go stores into it through mem.Barrier), a dead object (which
// counting would revive), another count of arguments and any other receiver hand off.
TEXT ·handListAppend(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $32, R9, R4
	AND  $0xFFFF, R4, R4
	CMP  $1, R4
	BNE  handoff
	MOVD (R3), R4
	CMP  $const_hkPyKList, R4
	BNE  handoff
	MOVWU 8(R3), R4
	ADD  R4, R1, R4
	MOVWU const_hkObjInt(R4), R5
	ADD  R5, R1, R5
	MOVWU const_hkElemLength(R5), R6
	MOVWU const_hkElemCap(R5), R7
	CMP  R7, R6
	BHS  handoff
	MOVBU const_hkGCFlags(R5), R10
	TBNZ $const_hkOldBit, R10, handoff
	LSL  $4, R6, R8
	ADD  R5, R8, R8
	ADD  $const_hkElemSlots, R8, R8
	MOVD (R8), R10
	CMP  $63, R10
	BHI  handoff
	MOVD $const_hkPyUncounted, R11
	LSR  R10, R11, R11
	TBZ  $0, R11, handoff
	LDP  32(R3), (R12, R13)
	CBZ  R13, store
	CMP  $63, R12
	BHI  high
	MOVD $const_hkPyCountedLow, R10
	LSR  R12, R10, R10
	TBZ  $0, R10, store
	B    counted
high:
	SUB  $0x80, R12, R10
	CMP  $63, R10
	BHI  store
	MOVD $const_hkPyCountedHigh, R11
	LSR  R10, R11, R11
	TBZ  $0, R11, store
counted:
	ADD  R13, R1, R10
	SUB  $const_hkCellPrefix, R10, R10
	MOVD (R10), R11
	MOVD $const_hkPyRCImmortalDead, R14
	TST  R14, R11
	BNE  special
	MOVD $const_hkPyRCOne, R14
	ADD  R14, R11, R11
	MOVD R11, (R10)
	B    store
special:
	TBZ  $8, R11, handoff
store:
	STP  (R12, R13), (R8)
	ADD  $1, R6, R6
	MOVW R6, const_hkElemLength(R5)
	OUTSLOT(R4)
	MOVD $const_hkPyKNone, R10
	STP  (R10, ZR), (R4)
	JMP  (R17)
handoff:
	HANDOFF

// handSetProtoObj: OpSetProtoObj of an object literal's `__proto__: R[b]`, R[a] the literal's plain
// object, which no code has seen: its prototype word R[b] for an object or a function, 0 for null,
// left for anything else, as opSetProtoObj does with no cache to retire; a new prototype demotes a
// shaped object (hand_amd64.s's). A chain link hands off.
TEXT ·handSetProtoObj(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVD (R10), R13
	CMP  $const_hkKindObject, R13
	BNE  handoff
	MOVWU 8(R10), R13
	ADD  R13, R1, R13
	MOVWU const_hkObjInt(R13), R14
	CBNZW R14, handoff
	MOVWU const_hkObjFlags(R13), R14
	TSTW $const_hkChainLink, R14
	BNE  handoff
	MOVD (R11), R14
	CMP  $const_hkKindObject, R14
	BEQ  proto
	CMP  $const_hkKindFunction, R14
	BEQ  proto
	CMP  $const_hkKindNull, R14
	BNE  done
	MOVW ZR, const_hkObjProto(R13)
	MOVW ZR, const_hkObjShape(R13)
	JMP  (R17)
proto:
	MOVWU 8(R10), R15
	REMEMBER(R15, R14, R12, handoff)
	MOVWU 8(R11), R14
	MOVW R14, const_hkObjProto(R13)
	MOVW ZR, const_hkObjShape(R13)
done:
	JMP  (R17)
handoff:
	HANDOFF

// handAppendElem: OpAppendElem, R[b] appended to the array literal R[a] being built: handAppend, whose
// pristine-chain push is the literal's CreateDataProperty; anything else hands off.
TEXT ·handAppendElem(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVD (R10), R4
	CMP  $const_hkKindObject, R4
	BNE  handoff
	MOVWU 8(R10), R4
	LDP  (R11), (R12, R13)
	B    ·handAppend(SB)
handoff:
	HANDOFF

// handObjSpread: OpSpread, CopyDataProperties of R[b] into the plain object R[a] a literal or an object
// rest is making, less the excluded keys when c is not 0: R[c-1], an array of interned names (a rest's
// excludedNames). A primitive other than a string, and a plain object with no entries, copy nothing.
// A plain source (no internal cell or boxed slot) whose own entries, in its direct block and
// extension cells, are string-keyed data properties, no key a canonical index, gives R[a] its
// enumerable ones in their order, writable, enumerable and configurable: a key R[a] has already, as a
// plain data entry, takes the value in place, and the others append, past the direct block into
// extension cells born for them. No getter runs, so that is CopyDataProperties' result. Excluded keys
// of any other kind, any other source or entry, a key the target has as anything but a plain data
// entry, a result past hkAppendMax entries (the hash index's), and a target that is not a young plain
// object with only its direct block hand off, the entries all vetted before one is copied so the step
// finds the target as it was. A shaped target takes its shape's transition for each appended entry,
// made when the tree lacks it (SHAPEMAKE); one past the vetting it cannot make demotes the target, and
// a target whose entries hold shared slots, which a merge would write over, hands off.
TEXT ·handObjSpread(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	MOVD (R11), R13
	CMP  $const_hkKindObject, R13
	BEQ  object
	CMP  $const_hkKindString, R13
	BEQ  handoff
	CMP  $const_hkKindNull, R13
	BLS  done
	CMP  $const_hkKindSymbol, R13
	BEQ  done
	CMP  $const_hkKindBigInt, R13
	BEQ  done
	CMP  $const_hkKindSmi, R13
	BEQ  done
	B    handoff
object:
	// A plain source with no entries copies nothing, whatever the target.
	MOVWU 8(R11), R4
	ADD  R4, R1, R4
	MOVWU const_hkObjInt(R4), R13
	CBNZ R13, target
	MOVWU const_hkObjCount(R4), R13
	CBNZ R13, target
	MOVWU const_hkObjFlags(R4), R13
	TST  $(const_hkObjBoxedProps|const_hkObjNamespace), R13
	BEQ  done
target:
	// R3: the target, young and plain, its entries in its direct block; R12 their count.
	MOVD (R10), R13
	CMP  $const_hkKindObject, R13
	BNE  handoff
	MOVWU 8(R10), R3
	ADD  R3, R1, R3
	MOVBU const_hkGCFlags(R3), R13
	TBNZ $const_hkOldBit, R13, handoff
	MOVWU const_hkObjCount(R3), R12
	CMP  $const_hkDirectProps, R12
	BHI  handoff
	MOVWU const_hkObjNext(R3), R13
	CBNZ R13, handoff
	MOVWU const_hkObjInt(R3), R13
	CBNZ R13, handoff
	MOVWU const_hkObjShape(R3), R13
	CBZ  R13, unshaped
	ADD  R13, R1, R13
	MOVWU const_hkShapeFlags(R13), R13
	TST  $const_hkShapeHasShared, R13
	BNE  handoff
unshaped:
	MOVWU const_hkObjFlags(R3), R13
	TST  $const_hkDefineFlags, R13
	BNE  handoff
	MOVWU const_hkCellSize(R3), R13
	CMP  $const_hkObjTotal, R13
	BNE  handoff
	// R4: the source, plain; R5 its entry count.
	MOVWU 8(R11), R4
	ADD  R4, R1, R4
	MOVWU const_hkObjInt(R4), R13
	CBNZ R13, handoff
	MOVWU const_hkObjFlags(R4), R13
	TST  $(const_hkObjBoxedProps|const_hkObjNamespace), R13
	BNE  handoff
	MOVWU const_hkObjCount(R4), R5
	// The excluded keys' slots, from hkScratch0 to hkScratch1, each an interned name.
	MOVD ZR, const_hkScratch0(R1)
	MOVD ZR, const_hkScratch1(R1)
	LSR  $32, R9, R13
	AND  $0xFFFF, R13, R13
	CBZ  R13, excluded
	ADD  R13<<4, R0, R13
	MOVD -16(R13), R14
	CMP  $const_hkKindObject, R14
	BNE  handoff
	MOVWU -8(R13), R14
	ADD  R14, R1, R14
	MOVWU const_hkObjInt(R14), R14
	CBZ  R14, handoff
	ADD  R14, R1, R14
	MOVBU (R14), R15
	CMP  $const_hkTagElements, R15
	BNE  handoff
	MOVBU const_hkElemFmt(R14), R15
	MOVD $const_hkElemStride8, R16
	TST  R16, R15
	BNE  handoff
	MOVWU const_hkElemLength(R14), R15
	ADD  $const_hkElemSlots, R14, R16
	MOVD R16, const_hkScratch0(R1)
	ADD  R15<<4, R16, R15
	MOVD R15, const_hkScratch1(R1)
xkey:
	CMP  R15, R16
	BEQ  excluded
	MOVD (R16), R13
	CMP  $const_hkKindString, R13
	BNE  handoff
	MOVWU 8(R16), R13
	ADD  R13, R1, R13
	MOVBU (R13), R14
	CMP  $const_hkTagString, R14
	BNE  handoff
	MOVHU const_hkStrAux(R13), R14
	TST  $const_hkStrInterned, R14
	BEQ  handoff
	ADD  $16, R16, R16
	B    xkey
excluded:
	// R11: the end of the target's entries; R8 the count the copy leaves. The source's entries are
	// walked block by block: R6 the entry, R7 the entries left in its block, R5 in all, R12 the word
	// that links the next block.
	MOVD $const_hkPropEntry, R13
	MUL  R12, R13, R13
	ADD  $const_hkEntriesStart, R3, R11
	ADD  R13, R11, R11
	MOVD R12, R8
	MOVWU const_hkCellSize(R4), R13
	MOVD $const_hkDirectProps, R7
	CMP  $const_hkObjTotal, R13
	BEQ  vcap
	SUB  $const_hkEntriesStart, R13, R13
	MOVD $const_hkPropEntry, R7
	UDIV R7, R13, R7
vcap:
	ADD  $const_hkEntriesStart, R4, R6
	ADD  $const_hkObjNext, R4, R12
	CMP  R7, R5
	CSEL LO, R5, R7, R7
vet:
	CBNZ R7, ventry
	CBZ  R5, room
	MOVWU (R12), R13
	CBZ  R13, handoff
	ADD  R13, R1, R13
	ADD  $const_hkExtEntries, R13, R6
	ADD  $const_hkExtNext, R13, R12
	MOVD $const_hkExtProps, R7
	CMP  R7, R5
	CSEL LO, R5, R7, R7
	B    vet
ventry:
	MOVWU 4(R6), R13
	TST  $const_hkPropHidden, R13
	BNE  vnext
	TST  $const_hkPropAccessor, R13
	BNE  handoff
	MOVD const_hkPropValue(R6), R14
	CMP  $const_hkKindBox, R14
	BEQ  handoff
	MOVWU (R6), R14
	ADD  R14, R1, R16
	MOVBU (R16), R15
	CMP  $const_hkTagString, R15
	BNE  handoff
	MOVHU const_hkStrAux(R16), R15
	TST  $const_hkStrCanonNumeric, R15
	BNE  handoff
	MOVD const_hkScratch0(R1), R15
	MOVD const_hkScratch1(R1), R16
vexcl:
	CMP  R16, R15
	BEQ  vkept
	MOVWU 8(R15), R13
	CMP  R13, R14
	BEQ  vnext
	ADD  $16, R15, R15
	B    vexcl
vkept:
	MOVWU 4(R6), R13
	TST  $const_hkPropEnumerable, R13
	BEQ  vnext
	ADD  $const_hkEntriesStart, R3, R15
vscan:
	CMP  R11, R15
	BEQ  vnew
	MOVWU (R15), R16
	CMP  R16, R14
	BEQ  vhit
	ADD  $const_hkPropEntry, R15, R15
	B    vscan
vhit:
	MOVWU 4(R15), R16
	CMP  $const_hkPropDefaultData, R16
	BNE  handoff
	B    vnext
vnew:
	ADD  $1, R8, R8
vnext:
	ADD  $const_hkPropEntry, R6, R6
	SUB  $1, R7, R7
	SUB  $1, R5, R5
	B    vet
room:
	// Past the direct block the entries go in extension cells born here, linked in a row; past
	// hkAppendMax the hash index is the bytecode tier's to make.
	CMP  $const_hkAppendMax, R8
	BHI  handoff
	SUBS $const_hkDirectProps, R8, R13
	BLS  copy
	ADD  $7, R13, R13
	LSR  $3, R13, R13
	MOVD $const_hkExtTotal, R14
	MUL  R13, R14, R14
rebump:
	MOVD const_hkHeapNext(R1), R15
	ADD  R15, R14, R16
	MOVD const_hkHeapLimit(R1), R6
	CMP  R6, R16
	BHI  refill
	MOVD R16, const_hkHeapNext(R1)
	MOVW R15, const_hkObjNext(R3)
	ADD  R15, R1, R6
cell:
	MOVD $const_hkExtHeader, R14
	MOVD R14, (R6)
	ADD  $8, R6, R16
	MOVD $(const_hkExtTotal/8-1), R14
czero:
	MOVD.P ZR, 8(R16)
	SUB  $1, R14, R14
	CBNZ R14, czero
	SUBS $1, R13, R13
	BEQ  copy
	ADD  $const_hkExtTotal, R15, R15
	MOVW R15, const_hkExtNext(R6)
	ADD  $const_hkExtTotal, R6, R6
	B    cell
copy:
	// The source walked again; R8 the target's count as the entries land.
	MOVWU const_hkObjCount(R4), R5
	MOVWU const_hkCellSize(R4), R13
	MOVD $const_hkDirectProps, R7
	CMP  $const_hkObjTotal, R13
	BEQ  ccap
	SUB  $const_hkEntriesStart, R13, R13
	MOVD $const_hkPropEntry, R7
	UDIV R7, R13, R7
ccap:
	ADD  $const_hkEntriesStart, R4, R6
	ADD  $const_hkObjNext, R4, R12
	CMP  R7, R5
	CSEL LO, R5, R7, R7
	MOVWU const_hkObjCount(R3), R8
	// R9: the target's shape as the entries land, 0 for none.
	MOVWU const_hkObjShape(R3), R9
centry:
	CBNZ R7, cent
	CBZ  R5, counted
	MOVWU (R12), R13
	ADD  R13, R1, R13
	ADD  $const_hkExtEntries, R13, R6
	ADD  $const_hkExtNext, R13, R12
	MOVD $const_hkExtProps, R7
	CMP  R7, R5
	CSEL LO, R5, R7, R7
	B    centry
cent:
	MOVWU 4(R6), R13
	TST  $const_hkPropHidden, R13
	BNE  cnext
	TST  $const_hkPropEnumerable, R13
	BEQ  cnext
	MOVWU (R6), R14
	MOVD const_hkScratch0(R1), R15
	MOVD const_hkScratch1(R1), R16
cexcl:
	CMP  R16, R15
	BEQ  ckept
	MOVWU 8(R15), R13
	CMP  R13, R14
	BEQ  cnext
	ADD  $16, R15, R15
	B    cexcl
ckept:
	ADD  $const_hkEntriesStart, R3, R15
cscan:
	CMP  R11, R15
	BEQ  cappend
	MOVWU (R15), R16
	CMP  R16, R14
	BEQ  chit
	ADD  $const_hkPropEntry, R15, R15
	B    cscan
chit:
	LDP  const_hkPropValue(R6), (R14, R16)
	STP  (R14, R16), const_hkPropValue(R15)
	B    cnext
cappend:
	// R15: entry R8, in the direct block or extension cell (R8-DirectProps)/ExtProps.
	CMP  $const_hkDirectProps, R8
	BHS  cext
	MOVD $const_hkPropEntry, R13
	MADD R13, R3, R8, R15
	ADD  $const_hkEntriesStart, R15, R15
	B    cput
cext:
	SUB  $const_hkDirectProps, R8, R13
	LSR  $3, R13, R16
	AND  $7, R13, R13
	MOVD $const_hkExtTotal, R15
	MUL  R15, R16, R16
	MOVWU const_hkObjNext(R3), R15
	ADD  R15, R16, R16
	ADD  R16, R1, R16
	MOVD $const_hkPropEntry, R15
	MADD R15, R16, R13, R15
	ADD  $const_hkExtEntries, R15, R15
cput:
	MOVW R14, (R15)
	MOVD $const_hkPropDefaultData, R13
	MOVW R13, 4(R15)
	LDP  const_hkPropValue(R6), (R13, R16)
	STP  (R13, R16), const_hkPropValue(R15)
	ADD  $1, R8, R8
	// The shape's transition for the entry, found or made (SHAPEMAKE); one it cannot make, past the
	// vetting, demotes the target (0).
	CBZ  R9, cnext
	SHAPEFIND(R14, R9, R10, R13, R15, R16, const_hkDataAttrs, const_hkDataAttrsHi, cmiss, cstep)
cmiss:
	ADD  R9, R1, R10
	MOVWU const_hkShapeFlags(R10), R13
	TBNZ $const_hkShapeClosedBit, R13, cdemote
	SHAPEMAKE(R14, R9, R10, R13, R15, R16, const_hkScratch2, const_hkDataAttrs, const_hkDataAttrsHi, const_hkDataEdge, cdemote, cdemote, cstep)
cdemote:
	MOVD ZR, R10
cstep:
	MOVD R10, R9
cnext:
	ADD  $const_hkPropEntry, R6, R6
	SUB  $1, R7, R7
	SUB  $1, R5, R5
	B    centry
counted:
	MOVW R8, const_hkObjCount(R3)
	MOVW R9, const_hkObjShape(R3)
done:
	JMP  (R17)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handConcatTemplate: OpConcatTemplate, R[a] = the template literal of the selector's N substitutions
// R[c .. c+N), strings already, between N+1 constant segments whose pool indices R3 (the first four)
// and R4 (the rest) pack 16 bits each, as concatTemplate joins them. Parts that are all ASCII, flat
// or a flattened rope's flat cell, joining below hkTemplateFlat bytes, make one fresh flat string
// bumped from the allocation buffer; a part whose ASCII state is not yet known is scanned and marked.
// Empty parts give the first segment. Any other part, a longer result and a full buffer hand off.
TEXT ·handConcatTemplate(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	// R5: the last part's index, 2N; R16 the part's, a segment when even; R7 the total.
	LSR  $48, R9, R5
	AND  $0xFF, R5, R5
	LSL  $1, R5, R5
	MOVD ZR, R16
	MOVD ZR, R7
	MOVD R3, R13
	MOVD R4, R14
	MOVD R12, R6
vpart:
	TBNZ $0, R16, vsub
	AND  $0xFFFF, R13, R15
	EXTR $16, R13, R14, R13
	LSR  $16, R14, R14
	ADD  R15<<4, R2, R15
	MOVD (R15), R8
	CMP  $const_hkKindString, R8
	BNE  handoff
	MOVWU 8(R15), R15
	B    vcell
vsub:
	MOVD (R6), R8
	CMP  $const_hkKindString, R8
	BNE  handoff
	MOVWU 8(R6), R15
	ADD  $16, R6, R6
vcell:
	ADD  R15, R1, R15
	MOVBU (R15), R8
	CMP  $const_hkTagConsString, R8
	BNE  vflat
	MOVWU const_hkConsRight(R15), R8
	CBNZ R8, handoff
	MOVWU const_hkConsLeft(R15), R8
	ADD  R8, R1, R15
vflat:
	MOVWU const_hkBody(R15), R8
	CBZ  R8, vnext
	ADD  R8, R7, R7
	MOVHU const_hkStrAux(R15), R11
	AND  $const_hkAsciiMask, R11, R11
	CMP  $const_hkAsciiYes, R11
	BEQ  vnext
	CBNZ R11, handoff
	ADD  $const_hkStrBytes, R15, R10
vscan:
	MOVBU.P 1(R10), R11
	TBNZ $7, R11, handoff
	SUB  $1, R8, R8
	CBNZ R8, vscan
	MOVHU const_hkStrAux(R15), R11
	ORR  $const_hkAsciiYes, R11, R11
	MOVH R11, const_hkStrAux(R15)
vnext:
	CMP  R5, R16
	BEQ  sized
	ADD  $1, R16, R16
	B    vpart
sized:
	CBZ  R7, empty
	CMP  $const_hkTemplateFlat, R7
	BHS  handoff
	// R16: the cell's size, the bytes rounded up to a word; R13 the string; R14 where its bytes go.
	ADD  $(const_hkStrCellBase+7), R7, R16
	AND  $0xFFFFFFFFFFFFFFF8, R16, R16
rebump:
	MOVD const_hkHeapNext(R1), R13
	ADD  R16, R13, R14
	MOVD const_hkHeapLimit(R1), R15
	CMP  R15, R14
	BHI  refill
	MOVD R14, const_hkHeapNext(R1)
	ADD  R13, R1, R14
	MOVD $const_hkStrHeader, R15
	ORR  R16<<32, R15, R15
	MOVD R15, (R14)
	ORR  R7<<32, R7, R15
	MOVD R15, 8(R14)
	ADD  $const_hkStrCellBase, R14, R14
	MOVD ZR, R16
	MOVD R12, R6
cpart:
	TBNZ $0, R16, csub
	AND  $0xFFFF, R3, R15
	EXTR $16, R3, R4, R3
	LSR  $16, R4, R4
	ADD  R15<<4, R2, R15
	MOVWU 8(R15), R15
	B    ccell
csub:
	MOVWU 8(R6), R15
	ADD  $16, R6, R6
ccell:
	ADD  R15, R1, R15
	MOVBU (R15), R8
	CMP  $const_hkTagConsString, R8
	BNE  cflat
	MOVWU const_hkConsLeft(R15), R8
	ADD  R8, R1, R15
cflat:
	MOVWU const_hkBody(R15), R8
	ADD  $const_hkStrBytes, R15, R15
cbytes:
	CMP  $8, R8
	BLO  ctail
	MOVD.P 8(R15), R7
	MOVD.P R7, 8(R14)
	SUB  $8, R8, R8
	B    cbytes
ctail:
	CBZ  R8, cnext
	MOVBU.P 1(R15), R7
	MOVB.P R7, 1(R14)
	SUB  $1, R8, R8
	B    ctail
cnext:
	CMP  R5, R16
	BEQ  answer
	ADD  $1, R16, R16
	B    cpart
answer:
	AND  $0xFFFF, R9, R10
	ADD  R10<<4, R0, R10
	MOVD $const_hkKindString, R7
	STP  (R7, R13), (R10)
	JMP  (R17)
empty:
	AND  $0xFFFF, R3, R15
	ADD  R15<<4, R2, R15
	AND  $0xFFFF, R9, R10
	ADD  R10<<4, R0, R10
	LDP  (R15), (R13, R14)
	STP  (R13, R14), (R10)
	JMP  (R17)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handTASet: %TypedArray%.prototype.set of a typed array source into this, both of the one kind, a
// one-byte one (Int8, Uint8, Uint8Clamped), at the second argument's offset (an integral Number, none
// or undefined being 0): the source's bytes move into the target as memmove moves them, so a source
// over the target's own buffer copies as through a temporary, and the answer is undefined. A detached,
// resizable, shared, external or (the target's) immutable buffer, a length-tracking view, a source
// that does not fit (the RangeError), and any other kind or argument hand off.
TEXT ·handTASet(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $32, R9, R5
	AND  $0xFFFF, R5, R5
	CBZ  R5, handoff
	// R6: the offset.
	MOVD ZR, R6
	CMP  $1, R5
	BEQ  views
	MOVD 48(R3), R7
	CMP  $const_hkKindUndef, R7
	BEQ  views
	CBNZ R7, handoff
	FMOVD 56(R3), F0
	FCVTZSD F0, R6
	SCVTFD R6, F1
	FCMPD F1, F0
	BNE  handoff
	TBNZ $63, R6, handoff
views:
	// R7: the target's view cell, R8 the source's.
	MOVD (R3), R7
	CMP  $const_hkKindObject, R7
	BNE  handoff
	MOVWU 8(R3), R7
	ADD  R7, R1, R7
	MOVWU const_hkObjInt(R7), R7
	CBZ  R7, handoff
	ADD  R7, R1, R7
	MOVBU (R7), R10
	CMP  $const_hkTagTypedArray, R10
	BNE  handoff
	MOVD 32(R3), R8
	CMP  $const_hkKindObject, R8
	BNE  handoff
	MOVWU 40(R3), R8
	ADD  R8, R1, R8
	MOVWU const_hkObjInt(R8), R8
	CBZ  R8, handoff
	ADD  R8, R1, R8
	MOVBU (R8), R10
	CMP  $const_hkTagTypedArray, R10
	BNE  handoff
	MOVWU const_hkTAKind(R7), R10
	MOVWU const_hkTAKind(R8), R11
	CMP  R10, R11
	BNE  handoff
	CMP  $const_hkTAUint8Clamped, R10
	BHI  handoff
	MOVWU const_hkTAFlags(R7), R10
	TBNZ $0, R10, handoff
	MOVWU const_hkTAFlags(R8), R10
	TBNZ $0, R10, handoff
	// R12: the target's buffer cell, R13 the source's.
	MOVWU const_hkTABuffer(R7), R12
	ADD  R12, R1, R12
	MOVWU const_hkObjInt(R12), R12
	ADD  R12, R1, R12
	MOVWU const_hkABFlags(R12), R10
	MOVD $(const_hkABDetached|const_hkABNoWrite), R11
	TST  R11, R10
	BNE  handoff
	MOVWU const_hkTABuffer(R8), R13
	ADD  R13, R1, R13
	MOVWU const_hkObjInt(R13), R13
	ADD  R13, R1, R13
	MOVWU const_hkABFlags(R13), R10
	MOVD $(const_hkABDetached|const_hkABNotInline), R11
	TST  R11, R10
	BNE  handoff
	// R14: the count, which fits at the offset; R12 where the bytes go, R13 where they come from. A move
	// of more than hkScanMax bytes is left to Go, which polls the interrupt word.
	MOVWU const_hkTALen(R8), R14
	MOVWU const_hkTALen(R7), R15
	ADD  R6, R14, R10
	CMP  R15, R10
	BHI  handoff
	CMP  $const_hkScanMax, R14
	BHI  handoff
	MOVWU const_hkTAOffset(R7), R10
	ADD  $const_hkABData, R12, R12
	ADD  R10, R12, R12
	ADD  R6, R12, R12
	MOVWU const_hkTAOffset(R8), R10
	ADD  $const_hkABData, R13, R13
	ADD  R10, R13, R13
	CMP  R13, R12
	BHI  backward
forward:
	CMP  $8, R14
	BLO  ftail
	MOVD.P 8(R13), R10
	MOVD.P R10, 8(R12)
	SUB  $8, R14, R14
	B    forward
ftail:
	CBZ  R14, answer
	MOVBU.P 1(R13), R10
	MOVB.P R10, 1(R12)
	SUB  $1, R14, R14
	B    ftail
backward:
	ADD  R14, R12, R12
	ADD  R14, R13, R13
bwd:
	CMP  $8, R14
	BLO  btail
	MOVD.W -8(R13), R10
	MOVD.W R10, -8(R12)
	SUB  $8, R14, R14
	B    bwd
btail:
	CBZ  R14, answer
	MOVBU.W -1(R13), R10
	MOVB.W R10, -1(R12)
	SUB  $1, R14, R14
	B    btail
answer:
	OUTSLOT(R4)
	MOVD $const_hkKindUndef, R10
	STP  (R10, ZR), (R4)
	JMP  (R17)
handoff:
	HANDOFF

// FASTDATA leaves the elements cell of the data of the function the call at R3 calls (its cell's
// FuncFastDataOff, an array of 16-byte slots) in r, handing off when it has none of at least n slots;
// t is scratch.
#define FASTDATA(r, n, t) \
	MOVWU 24(R3), r; \
	ADD  r, R1, r; \
	MOVWU const_hkObjInt(r), r; \
	ADD  r, R1, r; \
	MOVWU const_hkFastData(r), r; \
	CBZ  r, handoff; \
	ADD  r, R1, r; \
	MOVWU const_hkObjInt(r), r; \
	CBZ  r, handoff; \
	ADD  r, R1, r; \
	MOVBU (r), t; \
	CMP  $const_hkTagElements, t; \
	BNE  handoff; \
	MOVBU const_hkElemFmt(r), t; \
	TST  $const_hkElemStride8, t; \
	BNE  handoff; \
	MOVWU const_hkElemLength(r), t; \
	CMP  $n, t; \
	BLO  handoff

// BRAND hands off unless the call at R3's receiver is a plain object whose first own entry is the
// private brand named in slot 0 of the data elements cell d (a brand its constructor set first);
// R6-R8 are scratch.
#define BRAND(d) \
	MOVD (R3), R6; \
	CMP  $const_hkKindObject, R6; \
	BNE  handoff; \
	MOVWU 8(R3), R6; \
	ADD  R6, R1, R6; \
	MOVBU (R6), R7; \
	CMP  $const_hkTagObject, R7; \
	BNE  handoff; \
	MOVWU const_hkObjCount(R6), R7; \
	CBZ  R7, handoff; \
	MOVWU const_hkEntriesStart(R6), R7; \
	MOVWU (const_hkElemSlots+8)(d), R8; \
	CMP  R8, R7; \
	BNE  handoff; \
	MOVWU (const_hkEntriesStart+4)(R6), R7; \
	AND  $const_hkPropHidden, R7, R7; \
	CMP  $const_hkPropPrivate, R7; \
	BNE  handoff

// handEncodeInto: TextEncoder.prototype.encodeInto (js.FastEncodeInto) over the call's frame at R3: a
// plain object receiver whose first own entry is the private brand named in the data's slot 0, a
// string source, flat or a flattened rope, and a Uint8Array destination, not length-tracking, over a
// fixed, inline, writable buffer. As much of the source as fits goes in as UTF-8, whole code points
// only, a lone surrogate (WTF-8's ED A0..BF xx) as U+FFFD (EF BF BD); the answer is a new plain
// object of two entries, named by the data's slots 1 and 2: the UTF-16 units read and the bytes
// written. A full allocation buffer and anything else hand off, the Go function then writing the same
// bytes again.
TEXT ·handEncodeInto(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $32, R9, R5
	AND  $0xFFFF, R5, R5
	CMP  $2, R5
	BLO  handoff
	FASTDATA(R4, 3, R6)
	BRAND(R4)
	// R10: the source's bytes, R11 how many.
	MOVD 32(R3), R7
	CMP  $const_hkKindString, R7
	BNE  handoff
	MOVWU 40(R3), R7
	ADD  R7, R1, R7
	MOVBU (R7), R8
	CMP  $const_hkTagConsString, R8
	BNE  flat
	MOVWU const_hkConsRight(R7), R8
	CBNZ R8, handoff
	MOVWU const_hkConsLeft(R7), R8
	ADD  R8, R1, R7
	MOVBU (R7), R8
flat:
	CMP  $const_hkTagString, R8
	BNE  handoff
	MOVWU const_hkBody(R7), R11
	ADD  $const_hkStrBytes, R7, R10
	// R12: where the bytes go, R13 how many fit; R5 the first.
	MOVD 48(R3), R8
	CMP  $const_hkKindObject, R8
	BNE  handoff
	MOVWU 56(R3), R8
	ADD  R8, R1, R8
	MOVWU const_hkObjInt(R8), R8
	CBZ  R8, handoff
	ADD  R8, R1, R8
	MOVBU (R8), R12
	CMP  $const_hkTagTypedArray, R12
	BNE  handoff
	MOVWU const_hkTAKind(R8), R12
	CMP  $const_hkTAUint8, R12
	BNE  handoff
	MOVWU const_hkTAFlags(R8), R12
	TBNZ $0, R12, handoff
	MOVWU const_hkTABuffer(R8), R12
	ADD  R12, R1, R12
	MOVWU const_hkObjInt(R12), R12
	ADD  R12, R1, R12
	MOVWU const_hkABFlags(R12), R13
	MOVD $(const_hkABDetached|const_hkABNoWrite), R14
	TST  R14, R13
	BNE  handoff
	MOVWU const_hkTAOffset(R8), R13
	ADD  $const_hkABData, R12, R12
	ADD  R13, R12, R12
	MOVWU const_hkTALen(R8), R13
	MOVD R12, R5
	// R6: the UTF-16 units read.
	MOVD ZR, R6
	MOVD $0x8080808080808080, R15
loop:
	CBZ  R11, done
	CMP  $8, R11
	BLO  one
	CMP  $8, R13
	BLO  one
	MOVD (R10), R7
	TST  R15, R7
	BNE  one
	MOVD R7, (R12)
	ADD  $8, R10, R10
	ADD  $8, R12, R12
	SUB  $8, R11, R11
	SUB  $8, R13, R13
	ADD  $8, R6, R6
	B    loop
one:
	MOVBU (R10), R7
	TBNZ $7, R7, multi
	CBZ  R13, done
	MOVB R7, (R12)
	MOVD $1, R14
	MOVD $1, R8
	B    next
multi:
	CMP  $0xE0, R7
	BHS  three
	MOVD $2, R14
	CMP  R14, R13
	BLO  done
	MOVHU (R10), R7
	MOVH R7, (R12)
	MOVD $1, R8
	B    next
three:
	CMP  $0xF0, R7
	BHS  four
	MOVD $3, R14
	CMP  R14, R13
	BLO  done
	CMP  $0xED, R7
	BNE  copy3
	MOVBU 1(R10), R8
	CMP  $0xA0, R8
	BLO  copy3
	MOVD $0xBFEF, R7
	MOVD $0xBD, R8
	B    put3
copy3:
	MOVHU (R10), R7
	MOVBU 2(R10), R8
put3:
	MOVH R7, (R12)
	MOVB R8, 2(R12)
	MOVD $3, R14
	MOVD $1, R8
	B    next
four:
	MOVD $4, R14
	CMP  R14, R13
	BLO  done
	MOVWU (R10), R7
	MOVW R7, (R12)
	MOVD $2, R8
next:
	// R14 bytes went in for R8 units.
	ADD  R14, R10, R10
	ADD  R14, R12, R12
	SUB  R14, R11, R11
	SUB  R14, R13, R13
	ADD  R8, R6, R6
	B    loop
done:
	// R7: the bytes written; R13 the answer's cell.
	SUB  R5, R12, R7
rebump:
	MOVD const_hkHeapNext(R1), R13
	ADD  $const_hkObj2Total, R13, R14
	MOVD const_hkHeapLimit(R1), R15
	CMP  R15, R14
	BHI  refill
	MOVD R14, const_hkHeapNext(R1)
	ADD  R13, R1, R14
	MOVD $const_hkObj2Header, R15
	MOVD R15, (R14)
	STP  (ZR, ZR), 8(R14)
	MOVD ZR, 24(R14)
	ADD  $const_hkEntriesStart, R14, R11
	MOVD $2, R12
zero:
	MOVD ZR, (R11)
	ADD  $const_hkPropEntry, R11, R11
	SUB  $1, R12, R12
	CBNZ R12, zero
	MOVWU const_hkObjectProto(R1), R15
	MOVW R15, const_hkObjProto(R14)
	ADD  $const_hkEntriesStart, R14, R11
	MOVD $const_hkDataAttrs, R12
	MOVWU (const_hkElemSlots+24)(R4), R15
	MOVW R15, (R11)
	MOVW R12, 4(R11)
	SCVTFD R6, F0
	FMOVD F0, R15
	MOVD $const_hkKindNumber, R10
	STP  (R10, R15), const_hkPropValue(R11)
	ADD  $const_hkPropEntry, R11, R11
	MOVWU (const_hkElemSlots+40)(R4), R15
	MOVW R15, (R11)
	MOVW R12, 4(R11)
	SCVTFD R7, F0
	FMOVD F0, R15
	STP  (R10, R15), const_hkPropValue(R11)
	MOVD $2, R12
	MOVW R12, const_hkObjCount(R14)
	OUTSLOT(R5)
	MOVD $const_hkKindObject, R12
	STP  (R12, R13), (R5)
	JMP  (R17)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handValidateFunction: a validator of its first argument (js.FastValidateFunction), as node's
// validateFunction: undefined for a function; anything else, a callable proxy among them, hands off to
// the Go function, which throws.
TEXT ·handValidateFunction(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $32, R9, R5
	ANDS $0xFFFF, R5, R5
	BEQ  handoff
	MOVD 32(R3), R5
	CMP  $const_hkKindFunction, R5
	BNE  handoff
	OUTSLOT(R4)
	MOVD $const_hkKindUndef, R5
	STP  (R5, ZR), (R4)
	JMP  (R17)
handoff:
	HANDOFF

// ITERSLOT leaves in box the address of the box the iterator at R4 holds in its entry at byte off of
// its direct block, which must be the private slot whose key is the word at byte koff of R6.
#define ITERSLOT(off, koff, box) \
	MOVWU (const_hkEntName+off)(R4), R7; \
	MOVWU koff(R6), R8; \
	CMP  R8, R7; \
	BNE  handoff; \
	MOVWU (const_hkEntFlags+off)(R4), R7; \
	AND  $const_hkPropHidden, R7, R7; \
	CMP  $const_hkPropPrivate, R7; \
	BNE  handoff; \
	MOVD (const_hkEntValue+off)(R4), R7; \
	CMP  $const_hkKindBox, R7; \
	BNE  handoff; \
	MOVWU (const_hkEntValue+8+off)(R4), box; \
	ADD  box, R1, box

// handIterNext: out slot 0 = the VM's scratch iterator result holding one step of the iterator R[b]
// whose cached next R[c] is %ArrayIteratorPrototype%.next or the table's realm's
// %MapIteratorPrototype%.next or %SetIteratorPrototype%.next, as builtinIterNextScratch steps it, R15
// the module's for-of table cell's ref, R14 the scratch result's mirror cell's; any other next in R[b+1]
// is called with this R[b] and no arguments (handCall), its result coming back to the out slot, which
// the ITERRESULTCHECK after the step tests; a generator's step resumes its body in machine code
// (handGenResume), which ends it in the scratch result. An array iterator's values step reads a present element of a genuine array below its
// length and capacity, and at the length finishes the iterator; a Map or Set iterator's step scans the
// table from its cursor past tombstones to a keys, values or entries step (a pair of the table's
// realm's Array.prototype, bumped from the allocation buffer), or at the table's end finishes the
// iterator, releasing the collection. A receiver whose first three entries are not the brand's private
// slots, another next or kind, a hole, an element descriptor, a typed array, an index at or past the
// capacity, a scratch result neither young nor remembered and a full buffer hand off.
TEXT ·handIterNext(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	ADD  R15, R1, R15
	MOVD R15, const_hkScratch0(R1)
	MOVD (R12), R3
	CMP  $const_hkKindFunction, R3
	BNE  handoff
	MOVWU 8(R12), R3
	MOVWU const_hkForOfNextFn(R15), R6
	CMP  R6, R3
	BEQ  builtin
	MOVWU const_hkForOfMapNext(R15), R6
	CMP  R6, R3
	BEQ  builtin
	MOVWU const_hkForOfSetNext(R15), R6
	CMP  R6, R3
	BEQ  builtin
	MOVWU const_hkForOfGenNext(R15), R6
	CMP  R6, R3
	BEQ  gen
	// next() called: the window from slot b, this, then the function (c is b+1), no arguments.
	LSR  $16, R9, R6
	AND  $0xFFFF, R6, R6
	ADD  $1, R6, R6
	LSR  $32, R9, R7
	AND  $0xFFFF, R7, R7
	CMP  R6, R7
	BNE  handoff
	MOVD $0xFFFFFFFF, R6
	AND  R6, R9, R9
	ORR  $(1<<62), R9, R9
	// handCall's R14, the callee's record word1: the resume's offset in the caller's code, and dst.
	MOVWU const_hkCurrent+4(R1), R11
	MOVWU const_hkFnTab(R1), R7
	ADD  R1, R7, R7
	ADD  R11<<const_hkFnTabShift, R7, R7
	MOVD (R7), R7
	SUB  R7, R17, R14
	AND  $0xFFFF, R9, R7
	ORR  R7<<32, R14, R14
	MOVD ZR, R15
	B    ·handCall(SB)
gen:
	// A generator's step, its body resumed in machine code (handGenResume) with no value, the step's
	// result the scratch result's (R15), which takes a reference while young or remembered.
	MOVD (R11), R4
	CMP  $const_hkKindObject, R4
	BNE  handoff
	ADD  R14, R1, R14
	MOVWU const_hkBody(R14), R15
	CBZ  R15, handoff
	ADD  R15, R1, R6
	MOVBU const_hkGCFlags(R6), R6
	TBZ  $const_hkOldBit, R6, gscratch
	TBZ  $const_hkRememberedBit, R6, handoff
gscratch:
	MOVWU 8(R11), R13
	// R14: the resume's record word1, the resume's offset in the caller's code and dst.
	MOVWU const_hkCurrent+4(R1), R11
	MOVWU const_hkFnTab(R1), R7
	ADD  R1, R7, R7
	ADD  R11<<const_hkFnTabShift, R7, R7
	MOVD (R7), R7
	SUB  R7, R17, R14
	AND  $0xFFFF, R9, R7
	ORR  R7<<32, R14, R14
	MOVD $const_hkKindUndef, R21
	MOVD ZR, R22
	B    ·handGenResume(SB)
builtin:
	MOVD (R11), R4
	CMP  $const_hkKindObject, R4
	BNE  handoff
	MOVWU 8(R11), R4
	ADD  R4, R1, R4
	MOVWU const_hkObjCount(R4), R5
	CMP  $3, R5
	BLO  handoff
	// R13: the scratch result's ref, R5 its address, which takes a reference while young or remembered.
	ADD  R14, R1, R14
	MOVWU const_hkBody(R14), R13
	CBZ  R13, handoff
	ADD  R13, R1, R5
	ADD  R13, R1, R6
	MOVBU const_hkGCFlags(R6), R6
	TBZ  $const_hkOldBit, R6, brand
	MOVBU const_hkGCFlags(R5), R6
	TBZ  $const_hkRememberedBit, R6, handoff
brand:
	MOVWU const_hkForOfNextFn(R15), R6
	CMP  R6, R3
	BEQ  array
	ADD  $const_hkForOfMapKeys, R15, R6
	MOVWU const_hkForOfMapNext(R15), R7
	CMP  R7, R3
	MOVD $1, R3
	BEQ  coll
	ADD  $const_hkForOfSetKeys, R15, R6
	MOVWU const_hkForOfSetNext(R15), R7
	MOVWU 8(R12), R3
	CMP  R7, R3
	BNE  handoff
	MOVD ZR, R3
coll:
	// R3: 1 for a Map; R11, R12 and R14 the target, cursor and kind boxes.
	ITERSLOT(0, 0, R11)
	ITERSLOT(24, 4, R12)
	ITERSLOT(48, 8, R14)
	LDP  const_hkBody(R14), (R7, R8)
	CBNZ R7, handoff
	FMOVD R8, F0
	FCVTZUD F0, R14
	CMP  $2, R14
	BHI  handoff
	MOVD const_hkBody(R12), R7
	CBNZ R7, handoff
	FMOVD (const_hkBody+8)(R12), F0
	FCVTZUD F0, R9
	MOVD const_hkBody(R11), R7
	CMP  $const_hkKindUndef, R7
	BEQ  done
	CMP  $const_hkKindObject, R7
	BNE  handoff
	MOVWU (const_hkBody+8)(R11), R7
	ADD  R7, R1, R7
	MOVWU const_hkObjInt(R7), R8
	CBZ  R8, handoff
	ADD  R8, R1, R8
	MOVWU const_hkHTStride(R8), R6
	CMP  $const_hkHTMapStride, R6
	BEQ  geom
	CMP  $const_hkHTSetStride, R6
	BNE  handoff
geom:
	// R4: the data region, R6 the stride, R7 the used count, R9 the cursor, R14 the kind.
	MOVWU const_hkHTUsed(R8), R7
	MOVWU const_hkHTBucketCnt(R8), R4
	LSL  $2, R4, R4
	ADD  $(const_hkHTHeaderSize+7), R4, R4
	AND  $0xFFFFFFFFFFFFFFF8, R4, R4
	ADD  R8, R4, R4
	ADD  $const_hkBody, R4, R4
scan:
	CMP  R7, R9
	BHS  exhausted
	MADD R6, R4, R9, R8
	MOVD (R8), R8
	CMP  $const_hkKindMissing, R8
	BNE  found
	ADD  $1, R9, R9
	B    scan
found:
	// R8: the entry's address; a keys step is its key, a values step a Map's value or a Set's key.
	MADD R6, R4, R9, R8
	ADD  $1, R9, R9
	CMP  $2, R14
	BEQ  pair
	CBZ  R14, fkey
	CBZ  R3, fkey
	LDP  16(R8), (R4, R8)
	B    advance
fkey:
	LDP  (R8), (R4, R8)
	B    advance
pair:
	// R11: the pair's object, R6 its elements cell, both bumped from the allocation buffer.
rebump:
	MOVD const_hkHeapNext(R1), R11
	ADD  $const_hkObjTotal, R11, R6
	ADD  $const_hkPairElemTotal, R6, R7
	MOVD const_hkHeapLimit(R1), R14
	CMP  R14, R7
	BHI  refill
	MOVD R7, const_hkHeapNext(R1)
	ADD  R11, R1, R15
	MOVD $const_hkObjHeader, R7
	MOVD R7, (R15)
	STP  (ZR, ZR), 8(R15)
	MOVD ZR, 24(R15)
	ADD  $const_hkEntriesStart, R15, R7
	MOVD $const_hkDirectProps, R14
pzero:
	MOVD ZR, (R7)
	ADD  $const_hkPropEntry, R7, R7
	SUB  $1, R14, R14
	CBNZ R14, pzero
	MOVD const_hkScratch0(R1), R7
	MOVWU const_hkForOfPairProto(R7), R7
	MOVW R7, const_hkObjProto(R15)
	MOVW R6, const_hkObjInt(R15)
	ADD  R6, R1, R15
	MOVD $const_hkPairElemHeader, R7
	MOVD R7, (R15)
	MOVD $0x200000002, R7
	MOVD R7, 8(R15)
	MOVD ZR, 16(R15)
	LDP  (R8), (R6, R7)
	STP  (R6, R7), const_hkElemSlots(R15)
	CBZ  R3, pset
	LDP  16(R8), (R6, R7)
pset:
	STP  (R6, R7), (const_hkElemSlots+16)(R15)
	MOVD $const_hkKindObject, R4
	MOVD R11, R8
advance:
	UCVTFD R9, F0
	FMOVD F0, R6
	STP  (ZR, R6), const_hkBody(R12)
	B    step
exhausted:
	UCVTFD R7, F0
	FMOVD F0, R6
	STP  (ZR, R6), const_hkBody(R12)
	MOVD $const_hkKindUndef, R6
	STP  (R6, ZR), const_hkBody(R11)
	B    done
array:
	// R11, R12 and R14 the array, cursor and kind boxes; a values kind only.
	ADD  $const_hkForOfArrayKeys, R15, R6
	ITERSLOT(0, 0, R11)
	ITERSLOT(24, 4, R12)
	ITERSLOT(48, 8, R14)
	LDP  const_hkBody(R14), (R7, R8)
	ORR  R7, R8, R7
	CBNZ R7, handoff
	MOVD const_hkBody(R12), R7
	CBNZ R7, handoff
	FMOVD (const_hkBody+8)(R12), F0
	FCVTZUD F0, R9
	MOVD const_hkBody(R11), R7
	CMP  $const_hkKindUndef, R7
	BEQ  done
	CMP  $const_hkKindObject, R7
	BNE  handoff
	MOVWU (const_hkBody+8)(R11), R7
	ADD  R7, R1, R7
	MOVWU const_hkObjInt(R7), R8
	CBZ  R8, handoff
	ADD  R8, R1, R8
	MOVBU (R8), R7
	CMP  $const_hkTagElements, R7
	BNE  handoff
	MOVWU const_hkElemLength(R8), R7
	CMP  R7, R9
	BHS  arrdone
	MOVWU const_hkElemCap(R8), R7
	CMP  R7, R9
	BHS  handoff
	MOVBU const_hkElemFmt(R8), R7
	MOVD $const_hkElemStride8, R6
	TST  R6, R7
	BNE  arr8
	ADD  R9<<4, R8, R8
	LDP  const_hkElemSlots(R8), (R4, R8)
	CMP  $const_hkKindMissing, R4
	BEQ  handoff
	CMP  $const_hkKindElemDesc, R4
	BEQ  handoff
	CMP  $const_hkKindSmi, R4
	BEQ  handoff
	ADD  $1, R9, R9
	B    advance
arr8:
	ADD  R9<<3, R8, R8
	MOVD const_hkElemSlots8(R8), R8
	MOVD ZR, R4
	ADD  $1, R9, R9
	TBNZ $1, R7, advance
	SXTW R8, R8
	SCVTFD R8, F0
	FMOVD F0, R8
	B    advance
arrdone:
	MOVD $const_hkKindUndef, R7
	STP  (R7, ZR), const_hkBody(R11)
done:
	MOVD $const_hkKindUndef, R4
	MOVD ZR, R8
	MOVD $1, R6
	B    result
step:
	MOVD ZR, R6
result:
	STP  (R4, R8), const_hkEntValue(R5)
	MOVD $const_hkKindBool, R7
	STP  (R7, R6), (const_hkEntValue+const_hkPropEntry)(R5)
	OUTSLOT(R10)
	MOVD $const_hkKindObject, R7
	STP  (R7, R13), (R10)
	JMP  (R17)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handEncode: TextEncoder.prototype.encode (js.FastEncode) over the call's frame at R3: a receiver
// BRAND passes and a string source, flat or a flattened rope, of at most hkEncodeMax bytes. The answer
// is a new Uint8Array over a new ArrayBuffer (their prototypes the data's slots 1 and 2), the four
// cells bumped together, holding the source's UTF-8: its WTF-8 bytes, a lone surrogate's (ED A0..BF
// xx) replaced by U+FFFD's three. Anything else hands off.
TEXT ·handEncode(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $32, R9, R5
	AND  $0xFFFF, R5, R5
	CBZ  R5, handoff
	FASTDATA(R4, 3, R6)
	BRAND(R4)
	// R10: the source's bytes, R11 how many.
	MOVD 32(R3), R7
	CMP  $const_hkKindString, R7
	BNE  handoff
	MOVWU 40(R3), R7
	ADD  R7, R1, R7
	MOVBU (R7), R8
	CMP  $const_hkTagConsString, R8
	BNE  flat
	MOVWU const_hkConsRight(R7), R8
	CBNZ R8, handoff
	MOVWU const_hkConsLeft(R7), R8
	ADD  R8, R1, R7
	MOVBU (R7), R8
flat:
	CMP  $const_hkTagString, R8
	BNE  handoff
	MOVWU const_hkBody(R7), R11
	CMP  $const_hkEncodeMax, R11
	BHI  handoff
	ADD  $const_hkStrBytes, R7, R10
	// R12: the buffer cell's size; R13 the Uint8Array's ref, R5 the cell being born.
	ADD  $(const_hkABData+7), R11, R12
	LSR  $3, R12, R12
	LSL  $3, R12, R12
rebump:
	MOVD const_hkHeapNext(R1), R13
	ADD  R13, R12, R14
	ADD  $(2*const_hkExoObjTotal+const_hkTATotal), R14, R14
	MOVD const_hkHeapLimit(R1), R15
	CMP  R15, R14
	BHI  refill
	MOVD R14, const_hkHeapNext(R1)
	ADD  R13, R1, R5
	MOVWU (const_hkElemSlots+24)(R4), R14
	ADD  $const_hkExoObjTotal, R13, R15
	MOVD $const_hkExoObjHeader, R6
	MOVD R6, (R5)
	STP  (ZR, ZR), 8(R5)
	MOVD ZR, 24(R5)
	ADD  $const_hkEntriesStart, R5, R6
	MOVD $const_hkExoDirect, R7
zero1:
	MOVD ZR, (R6)
	ADD  $const_hkPropEntry, R6, R6
	SUB  $1, R7, R7
	CBNZ R7, zero1
	MOVW R14, const_hkObjProto(R5)
	MOVW R15, const_hkObjInt(R5)
	// The view's cell; R15 the buffer's ref.
	ADD  $const_hkExoObjTotal, R5, R5
	MOVD $const_hkTAHeader, R6
	MOVD R6, (R5)
	MOVW ZR, const_hkTAOffset(R5)
	MOVW R11, const_hkTALen(R5)
	ADD  $const_hkTATotal, R15, R15
	MOVW R15, const_hkTABuffer(R5)
	MOVD $const_hkTAUint8, R6
	MOVW R6, const_hkTAKind(R5)
	MOVW ZR, const_hkTAFlags(R5)
	MOVW ZR, (const_hkTAFlags+4)(R5)
	// The buffer; R15 its cell's ref.
	ADD  $const_hkTATotal, R5, R5
	MOVWU (const_hkElemSlots+40)(R4), R14
	ADD  $const_hkExoObjTotal, R15, R15
	MOVD $const_hkExoObjHeader, R6
	MOVD R6, (R5)
	STP  (ZR, ZR), 8(R5)
	MOVD ZR, 24(R5)
	ADD  $const_hkEntriesStart, R5, R6
	MOVD $const_hkExoDirect, R7
zero2:
	MOVD ZR, (R6)
	ADD  $const_hkPropEntry, R6, R6
	SUB  $1, R7, R7
	CBNZ R7, zero2
	MOVW R14, const_hkObjProto(R5)
	MOVW R15, const_hkObjInt(R5)
	// Its cell, the last word zeroed for the padding; R12 where the bytes go.
	ADD  $const_hkExoObjTotal, R5, R5
	ADD  R12, R5, R6
	MOVD ZR, -8(R6)
	MOVD $const_hkTagArrayBuffer, R6
	ORR  R12<<32, R6, R6
	MOVD R6, (R5)
	MOVW R11, const_hkABByteLen(R5)
	MOVW ZR, const_hkABFlags(R5)
	MOVW R11, const_hkABMax(R5)
	ADD  $const_hkABData, R5, R12
	MOVD $0x8080808080808080, R15
copy:
	CMP  $8, R11
	BLO  one
	MOVD (R10), R7
	TST  R15, R7
	BNE  one
	MOVD R7, (R12)
	ADD  $8, R10, R10
	ADD  $8, R12, R12
	SUB  $8, R11, R11
	B    copy
one:
	CBZ  R11, done
	MOVBU (R10), R7
	CMP  $0xED, R7
	BNE  plain
	MOVBU 1(R10), R8
	CMP  $0xA0, R8
	BLO  plain
	MOVD $0xBFEF, R7
	MOVH R7, (R12)
	MOVD $0xBD, R7
	MOVB R7, 2(R12)
	ADD  $3, R10, R10
	ADD  $3, R12, R12
	SUB  $3, R11, R11
	B    copy
plain:
	MOVB R7, (R12)
	ADD  $1, R10, R10
	ADD  $1, R12, R12
	SUB  $1, R11, R11
	B    copy
done:
	OUTSLOT(R5)
	MOVD $const_hkKindObject, R6
	STP  (R6, R13), (R5)
	JMP  (R17)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handU8New: new Uint8Array(buffer[, byteOffset[, length]]) over an ArrayBuffer, constructed (the
// selector's bit 0), as taFromBuffer views it: an object of the constructor's own data "prototype"
// over a fresh view cell of the buffer at the offset (0 when absent or undefined) for the length
// (the rest of the buffer when absent or undefined), both bumped from the allocation buffer, into the
// out slot; new Uint8Array(n) for an index n of at most hkU8LenMax, a Number or a Smi, as taFromLength
// makes it: the view over a new zeroed ArrayBuffer of n bytes, of %ArrayBuffer.prototype% (slot 0 of
// the constructor's fast data), the four cells bumped together. A detached, resizable or shared
// buffer, an offset or length that is not a Number holding an index, a view past the buffer's end
// (the RangeErrors), any other first argument, a longer n, no fast data and a full buffer hand off.
TEXT ·handU8New(SB), NOSPLIT|NOFRAME, $0-0
	TBZ  $48, R9, handoff
	LSR  $32, R9, R4
	AND  $0xFFFF, R4, R4
	CBZ  R4, handoff
	MOVD 32(R3), R7
	CMP  $const_hkKindObject, R7
	BNE  length
	// R5: the buffer object, R6 its byte length.
	MOVWU 40(R3), R5
	ADD  R5, R1, R7
	MOVWU const_hkObjInt(R7), R7
	CBZ  R7, handoff
	ADD  R7, R1, R7
	MOVBU (R7), R8
	CMP  $const_hkTagArrayBuffer, R8
	BNE  handoff
	MOVWU const_hkABFlags(R7), R8
	TST  $(const_hkABDetached|const_hkABNotFixed), R8
	BNE  handoff
	MOVWU const_hkABByteLen(R7), R6
	// R10: the offset, R11 the length.
	MOVD ZR, R10
	CMP  $2, R4
	BLO  rest
	LDP  48(R3), (R7, R8)
	CMP  $const_hkKindUndef, R7
	BEQ  offset
	CBNZ R7, handoff
	FMOVD R8, F0
	FCVTZUD F0, R10
	UCVTFD R10, F1
	FCMPD F1, F0
	BNE  handoff
offset:
	CMP  R10, R6
	BLO  handoff
	CMP  $3, R4
	BLO  rest
	LDP  64(R3), (R7, R8)
	CMP  $const_hkKindUndef, R7
	BEQ  rest
	CBNZ R7, handoff
	FMOVD R8, F0
	FCVTZUD F0, R11
	UCVTFD R11, F1
	FCMPD F1, F0
	BNE  handoff
	ADD  R10, R11, R7
	CMP  R7, R6
	BLO  handoff
	B    proto
rest:
	SUB  R10, R6, R11
proto:
	// R8: the constructor's own "prototype" (its direct block), an object.
	MOVWU const_hkPrototypeKey(R1), R12
	CBZ  R12, handoff
	MOVWU 24(R3), R7
	ADD  R7, R1, R7
	MOVWU const_hkObjCount(R7), R13
	CMP  $const_hkFnDirect, R13
	BLS  scan
	MOVD $const_hkFnDirect, R13
scan:
	ADD  $const_hkEntriesStart, R7, R14
look:
	CBZ  R13, handoff
	MOVWU (R14), R15
	CMP  R12, R15
	BEQ  found
	ADD  $const_hkPropEntry, R14, R14
	SUB  $1, R13, R13
	B    look
found:
	MOVWU 4(R14), R15
	MOVD $const_hkPropNotData, R13
	TST  R13, R15
	BNE  handoff
	MOVD const_hkPropValue(R14), R15
	CMP  $const_hkKindObject, R15
	BNE  handoff
	MOVWU const_hkPropValue+8(R14), R8
	// R13: the object, R14 the view cell.
rebump:
	MOVD const_hkHeapNext(R1), R13
	ADD  $const_hkExoObjTotal, R13, R14
	ADD  $const_hkTATotal, R14, R15
	MOVD const_hkHeapLimit(R1), R7
	CMP  R7, R15
	BHI  refill
	MOVD R15, const_hkHeapNext(R1)
	ADD  R13, R1, R7
	MOVD $const_hkExoObjHeader, R12
	MOVD R12, (R7)
	STP  (ZR, ZR), 8(R7)
	MOVD ZR, 24(R7)
	ADD  $const_hkEntriesStart, R7, R12
	MOVD $const_hkExoDirect, R15
uzero:
	MOVD ZR, (R12)
	ADD  $const_hkPropEntry, R12, R12
	SUB  $1, R15, R15
	CBNZ R15, uzero
	MOVW R8, const_hkObjProto(R7)
	MOVW R14, const_hkObjInt(R7)
	ADD  R14, R1, R7
	MOVD $const_hkTAHeader, R12
	MOVD R12, (R7)
	MOVW R10, const_hkTAOffset(R7)
	MOVW R11, const_hkTALen(R7)
	MOVW R5, const_hkTABuffer(R7)
	MOVD $const_hkTAUint8, R12
	MOVW R12, const_hkTAKind(R7)
	MOVD ZR, const_hkTAFlags(R7)
	OUTSLOT(R7)
	MOVD $const_hkKindObject, R12
	STP  (R12, R13), (R7)
	JMP  (R17)
length:
	// R11: n, a Number or a Smi that is an index of at most hkU8LenMax.
	LDP  32(R3), (R7, R11)
	CMP  $const_hkKindSmi, R7
	BEQ  index
	CBNZ R7, handoff
	FMOVD R11, F0
	FCVTZUD F0, R11
	UCVTFD R11, F1
	FCMPD F1, F0
	BNE  handoff
index:
	TBNZ $63, R11, handoff
	MOVD $const_hkU8LenMax, R7
	CMP  R7, R11
	BHI  handoff
	// R4: the fast data, whose slot 0 is %ArrayBuffer.prototype%; R12 the buffer cell's size, R5 the
	// buffer's ref, with room for it, its cell, the view and its cell.
	FASTDATA(R4, 1, R6)
	MOVD const_hkElemSlots(R4), R7
	CMP  $const_hkKindObject, R7
	BNE  handoff
	ADD  $(const_hkABData+7), R11, R12
	AND  $-8, R12, R12
rebump2:
	MOVD const_hkHeapNext(R1), R5
	ADD  $(2*const_hkExoObjTotal+const_hkTATotal), R5, R7
	ADD  R12, R7, R7
	MOVD const_hkHeapLimit(R1), R6
	CMP  R6, R7
	BHI  refill2
	ADD  R5, R1, R7
	MOVD $const_hkExoObjHeader, R6
	MOVD R6, (R7)
	STP  (ZR, ZR), 8(R7)
	MOVD ZR, 24(R7)
	ADD  $const_hkEntriesStart, R7, R6
	MOVD $const_hkExoDirect, R13
bzero:
	MOVD ZR, (R6)
	ADD  $const_hkPropEntry, R6, R6
	SUB  $1, R13, R13
	CBNZ R13, bzero
	MOVWU (const_hkElemSlots+8)(R4), R6
	MOVW R6, const_hkObjProto(R7)
	ADD  $const_hkExoObjTotal, R5, R13
	MOVW R13, const_hkObjInt(R7)
	// The buffer's cell, its body zeroed, then its byte length and capacity n.
	ADD  R13, R1, R7
	MOVD $const_hkTagArrayBuffer, R6
	ORR  R12<<32, R6, R6
	MOVD R6, (R7)
	ADD  R12, R7, R14
	ADD  $8, R7, R6
dzero:
	MOVD ZR, (R6)
	ADD  $8, R6, R6
	CMP  R14, R6
	BLO  dzero
	MOVW R11, const_hkABByteLen(R7)
	MOVW R11, const_hkABMax(R7)
	SUB  R1, R14, R14
	MOVD R14, const_hkHeapNext(R1)
	MOVD ZR, R10
	B    proto
refill:
	REFILL(rebump)
	B    handoff
refill2:
	REFILL(rebump2)
handoff:
	HANDOFF

// handArrayIncludes: Array.prototype.includes(x) with no fromIndex on an array (its internal cell an
// elements cell) of 16-byte slots or unboxed doubles, the elements below its length compared by
// SameValueZero: a Number by value (NaN to NaN, -0 to +0), a string by content, an identity kind by
// its payload; a double cell holds no other kind. The answer goes to out slot 0. A hole, an element
// descriptor or a Smi met before a match, a BigInt, a rope not flattened, a length past the capacity
// or past hkScanMax bytes of slots, an int32 cell, a fromIndex and any other this hand the call off.
TEXT ·handArrayIncludes(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $32, R9, R4
	AND  $0xFFFF, R4, R4
	CMP  $1, R4
	BHI  handoff
	// R10, R11: the search value, undefined when none.
	MOVD $const_hkKindUndef, R10
	MOVD ZR, R11
	CBZ  R4, this
	LDP  32(R3), (R10, R11)
this:
	MOVD (R3), R7
	CMP  $const_hkKindObject, R7
	BNE  handoff
	MOVWU 8(R3), R7
	ADD  R7, R1, R7
	MOVWU const_hkObjInt(R7), R7
	CBZ  R7, handoff
	ADD  R7, R1, R7
	MOVBU (R7), R8
	CMP  $const_hkTagElements, R8
	BNE  handoff
	// R12: the elements left, R13 the format, R14 the next slot.
	MOVWU const_hkElemLength(R7), R12
	MOVWU const_hkElemCap(R7), R8
	CMP  R8, R12
	BHI  handoff
	CMP  $(const_hkScanMax>>4), R12
	BHI  handoff
	MOVBU const_hkElemFmt(R7), R13
	MOVD $const_hkElemStride8, R8
	TST  R8, R13
	BNE  packed8
	ADD  $const_hkElemSlots, R7, R14
	CBZ  R10, number
	CMP  $const_hkKindString, R10
	BEQ  string
	CMP  $63, R10
	BHI  handoff
	MOVD $const_hkIdentityKinds, R8
	LSR  R10, R8, R8
	TBZ  $0, R8, handoff
ident:
	CBZ  R12, absent
	LDP.P 16(R14), (R5, R6)
	CMP  R10, R5
	BNE  iother
	CMP  R11, R6
	BEQ  present
	B    inext
iother:
	CMP  $const_hkKindMissing, R5
	BEQ  handoff
	CMP  $const_hkKindElemDesc, R5
	BEQ  handoff
inext:
	SUB  $1, R12, R12
	B    ident
number:
	FMOVD R11, F0
	FCMPD F0, F0
	BVS  nan
nloop:
	CBZ  R12, absent
	LDP.P 16(R14), (R5, R6)
	CBNZ R5, nother
	FMOVD R6, F1
	FCMPD F1, F0
	BEQ  present
	B    nnext
nother:
	CMP  $const_hkKindMissing, R5
	BEQ  handoff
	CMP  $const_hkKindElemDesc, R5
	BEQ  handoff
	CMP  $const_hkKindSmi, R5
	BEQ  handoff
nnext:
	SUB  $1, R12, R12
	B    nloop
nan:
	CBZ  R12, absent
	LDP.P 16(R14), (R5, R6)
	CBNZ R5, nanother
	FMOVD R6, F1
	FCMPD F1, F1
	BVS  present
	B    nannext
nanother:
	CMP  $const_hkKindMissing, R5
	BEQ  handoff
	CMP  $const_hkKindElemDesc, R5
	BEQ  handoff
nannext:
	SUB  $1, R12, R12
	B    nan
string:
	// R11: the search string's flat cell, a flattened rope's left; R16 its address.
	ADD  R11, R1, R16
	MOVBU (R16), R8
	CMP  $const_hkTagConsString, R8
	BNE  sloop
	MOVWU const_hkConsRight(R16), R8
	CBNZ R8, handoff
	MOVWU const_hkConsLeft(R16), R11
	ADD  R11, R1, R16
sloop:
	CBZ  R12, absent
	LDP.P 16(R14), (R5, R6)
	CMP  $const_hkKindString, R5
	BEQ  scmp
	CMP  $const_hkKindMissing, R5
	BEQ  handoff
	CMP  $const_hkKindElemDesc, R5
	BEQ  handoff
	B    snext
scmp:
	CMP  R11, R6
	BEQ  present
	ADD  R6, R1, R8
	MOVBU (R8), R15
	CMP  $const_hkTagConsString, R15
	BNE  sflat
	MOVWU const_hkConsRight(R8), R15
	CBNZ R15, handoff
	MOVWU const_hkConsLeft(R8), R6
	CMP  R11, R6
	BEQ  present
	ADD  R6, R1, R8
sflat:
	// Two interned strings differ; else the lengths, then the bytes (a string is its bytes).
	MOVHU const_hkStrAux(R8), R15
	MOVHU const_hkStrAux(R16), R5
	AND  R5, R15, R15
	TST  $const_hkStrInterned, R15
	BNE  snext
	MOVWU const_hkBody(R8), R15
	MOVWU const_hkBody(R16), R5
	CMP  R5, R15
	BNE  snext
	ADD  $const_hkStrBytes, R8, R8
	ADD  $const_hkStrBytes, R16, R4
sbytes:
	CBZ  R15, present
	MOVBU.P 1(R8), R5
	MOVBU.P 1(R4), R6
	CMP  R6, R5
	BNE  snext
	SUB  $1, R15, R15
	B    sbytes
snext:
	SUB  $1, R12, R12
	B    sloop
packed8:
	TST  $const_hkElemDouble, R13
	BEQ  handoff
	CBNZ R10, absent
	ADD  $const_hkElemSlots8, R7, R14
	FMOVD R11, F0
	FCMPD F0, F0
	BVS  dnan
dloop:
	CBZ  R12, absent
	FMOVD.P 8(R14), F1
	FCMPD F1, F0
	BEQ  present
	SUB  $1, R12, R12
	B    dloop
dnan:
	CBZ  R12, absent
	FMOVD.P 8(R14), F1
	FCMPD F1, F1
	BVS  present
	SUB  $1, R12, R12
	B    dnan
present:
	MOVD $1, R6
	B    answer
absent:
	MOVD ZR, R6
answer:
	OUTSLOT(R7)
	MOVD $const_hkKindBool, R5
	STP  (R5, R6), (R7)
	JMP  (R17)
handoff:
	HANDOFF

// handGetIter: R[a] = GetIterator(R[b]) for a genuine array of the table's Array.prototype with no
// own properties while the table's %ArrayIteratorPrototype% has its protocol latch clear (its
// @@iterator and next the intrinsics), as newArrayIterator makes it: an object of
// %ArrayIteratorPrototype% holding the array, a zero cursor and the values kind in its three private
// slots' boxes, all bumped from the allocation buffer; with c's bit 1, its next
// (%ArrayIteratorPrototype%.next) into R[a+1]. A Map or Set iterator of the table's protocols, its
// three entries the brand's slots, is its own iterator while the protocol's latch is clear, its next
// the protocol's. R15: the module's for-of table cell's ref. An unarmed table, another source and a
// full buffer hand off.
TEXT ·handGetIter(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	LSR  $32, R9, R3
	AND  $2, R3, R3
	ADD  R15, R1, R15
	MOVWU const_hkForOfArmed(R15), R13
	CBZ  R13, handoff
	MOVD (R11), R13
	CMP  $const_hkKindObject, R13
	BNE  handoff
	MOVWU 8(R11), R5
	ADD  R5, R1, R13
	MOVWU const_hkObjInt(R13), R14
	CBZ  R14, coll
	ADD  R14, R1, R14
	MOVBU (R14), R14
	CMP  $const_hkTagElements, R14
	BNE  handoff
	MOVWU const_hkObjProto(R13), R14
	MOVWU const_hkForOfArrayProto(R15), R16
	CMP  R16, R14
	BNE  handoff
	MOVWU const_hkObjCount(R13), R14
	CBNZ R14, handoff
	MOVWU const_hkForOfIterProto(R15), R6
	ADD  R6, R1, R14
	MOVWU const_hkObjFlags(R14), R14
	TST  $const_hkForOfPatched, R14
	BNE  handoff
	MOVWU const_hkForOfNextFn(R15), R7
	CBZ  R7, handoff
	// R13: the iterator, R14 its first box, the next two after it.
rebump:
	MOVD const_hkHeapNext(R1), R13
	ADD  $const_hkObj4Total, R13, R14
	ADD  $(3*const_hkBoxTotal), R14, R8
	MOVD const_hkHeapLimit(R1), R16
	CMP  R16, R8
	BHI  refill
	MOVD R8, const_hkHeapNext(R1)
	ADD  R13, R1, R8
	MOVD $const_hkObj4Header, R16
	MOVD R16, (R8)
	STP  (ZR, ZR), 8(R8)
	MOVD ZR, 24(R8)
	ADD  $const_hkEntriesStart, R8, R4
	MOVD $4, R16
gzero:
	MOVD ZR, (R4)
	ADD  $const_hkPropEntry, R4, R4
	SUB  $1, R16, R16
	CBNZ R16, gzero
	MOVD $3, R16
	MOVW R16, const_hkObjCount(R8)
	MOVW R6, const_hkObjProto(R8)
	// The slots: the array, the cursor 0 and the values kind 0, each its key and a box.
	ADD  $const_hkEntriesStart, R8, R4
	ADD  $const_hkForOfArrayKeys, R15, R6
	MOVD $(const_hkPrivSlot<<32), R12
	MOVD $const_hkKindBox, R16
	MOVD $3, R9
gslot:
	MOVWU.P 4(R6), R8
	ORR  R12, R8, R8
	MOVD R8, (R4)
	STP  (R16, R14), 8(R4)
	ADD  R14, R1, R8
	MOVD $const_hkBoxHeader, R11
	MOVD R11, (R8)
	STP  (ZR, ZR), const_hkBody(R8)
	ADD  $const_hkPropEntry, R4, R4
	ADD  $const_hkBoxTotal, R14, R14
	SUB  $1, R9, R9
	CBNZ R9, gslot
	// The first box holds the array.
	SUB  $(3*const_hkBoxTotal), R14, R14
	ADD  R14, R1, R8
	MOVD $const_hkKindObject, R16
	STP  (R16, R5), const_hkBody(R8)
	STP  (R16, R13), (R10)
	CBZ  R3, done
	MOVD $const_hkKindFunction, R16
	STP  (R16, R7), 16(R10)
done:
	JMP  (R17)
coll:
	// A Map or Set iterator of the table's, its three entries the brand's slots, while the protocol's
	// latch (which also covers %Iterator.prototype%[@@iterator]) is clear: itself, its next the
	// protocol's.
	MOVWU const_hkObjCount(R13), R14
	CMP  $3, R14
	BNE  handoff
	MOVWU const_hkObjProto(R13), R14
	MOVWU const_hkForOfMapIterP(R15), R16
	ADD  $const_hkForOfMapKeys, R15, R6
	MOVWU const_hkForOfMapNext(R15), R7
	CMP  R16, R14
	BEQ  brand
	MOVWU const_hkForOfSetIterP(R15), R16
	ADD  $const_hkForOfSetKeys, R15, R6
	MOVWU const_hkForOfSetNext(R15), R7
	CMP  R16, R14
	BNE  handoff
brand:
	CBZ  R16, handoff
	CBZ  R7, handoff
	MOVWU const_hkForOfSetProto(R15), R14
	CBZ  R14, handoff
	ADD  R16, R1, R14
	MOVWU const_hkObjFlags(R14), R14
	TST  $const_hkForOfPatched, R14
	BNE  handoff
	MOVD R7, R12
	MOVD R13, R4
	ITERSLOT(0, 0, R14)
	ITERSLOT(24, 4, R14)
	ITERSLOT(48, 8, R14)
	MOVD $const_hkKindObject, R16
	STP  (R16, R5), (R10)
	CBZ  R3, done
	MOVD $const_hkKindFunction, R16
	STP  (R16, R12), 16(R10)
	JMP  (R17)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// DIRECT leaves the entry count of the object at obj in cnt, handing off unless every entry is in its
// cell's direct block; t and u are scratch.
#define DIRECT(obj, cnt, t, u) \
	MOVWU const_hkObjCount(obj), cnt; \
	MOVD $const_hkPropEntry, t; \
	MUL  cnt, t, t; \
	ADD  $const_hkEntriesStart, t, t; \
	MOVWU const_hkCellSize(obj), u; \
	CMP  u, t; \
	BHI  handoff

// PLAIN hands off unless the cell at obj is an object's with no internal cell; t is scratch.
#define PLAIN(obj, t) \
	MOVBU (obj), t; \
	CMP  $const_hkTagObject, t; \
	BNE  handoff; \
	MOVWU const_hkObjInt(obj), t; \
	CBNZ t, handoff

// GETTERIS hands off unless the entry at e is an accessor whose getter is the function of ref g; t
// and u are scratch.
#define GETTERIS(e, g, t, u) \
	MOVWU 4(e), t; \
	MOVD $const_hkPropNotData, u; \
	AND  u, t, t; \
	CMP  $const_hkPropAccessor, t; \
	BNE  handoff; \
	MOVWU (const_hkPropValue+8)(e), t; \
	ADD  t, R1, t; \
	MOVD const_hkBody(t), u; \
	CMP  $const_hkKindFunction, u; \
	BNE  handoff; \
	MOVWU (const_hkBody+8)(t), u; \
	CMP  g, u; \
	BNE  handoff

// handTraceSync: TracingChannel.prototype.traceSync(fn, context, thisArg, ...args) (js.FastTraceSync)
// with no subscribers, a forward: fn called with thisArg and the arguments from the fourth on, as
// handCallJS calls. No subscribers is what the intrinsic getters answer, which these prove: the
// receiver a plain object of exactly five entries, data entries named by the data's slots 1-5, its
// prototype slot 7, whose hasSubscribers (the name in slot 6, found among its entries and extension
// blocks) is the accessor of getter slot 8; each channel undefined, null or a plain object with no
// own hasSubscribers whose prototype is slot 9, whose hasSubscribers is the accessor of getter slot
// 10 (an inactive channel's, which answers false). Anything else hands off, as does a fn handCallJS
// would not enter.
TEXT ·handTraceSync(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $32, R9, R5
	AND  $0xFFFF, R5, R5
	CBZ  R5, handoff
	FASTDATA(R4, 11, R6)
	// R12: the name hasSubscribers. R6 a prototype's slot, the getter its entry must hold the next
	// slot's. Its walk: R10 the block, R13 its entry, R11 the entries left, R7 the block's direct end
	// and R15 its link to the next block.
	MOVWU (const_hkElemSlots+6*16+8)(R4), R12
	ADD  $(const_hkElemSlots+7*16+8), R4, R6
proto:
	MOVWU (R6), R10
	ADD  R10, R1, R10
	MOVWU const_hkObjCount(R10), R11
	CMP  $const_hkPrivScanMax, R11
	BHI  handoff
	MOVWU const_hkCellSize(R10), R14
	ADD  $(const_hkEntriesStart+const_hkDirectProps*const_hkPropEntry), R10, R7
	CMP  $const_hkObjTotal, R14
	BEQ  cellend
	ADD  $(const_hkEntriesStart+const_hkFnDirect*const_hkPropEntry), R10, R7
	CMP  $const_hkFnObjTotal, R14
	BEQ  cellend
	ADD  R14, R10, R7
cellend:
	ADD  $const_hkEntriesStart, R10, R13
	MOVD $const_hkObjNext, R15
entry:
	CBZ  R11, handoff
	ADD  $const_hkPropEntry, R13, R14
	CMP  R7, R14
	BHI  nextblock
	MOVWU (R13), R14
	CMP  R12, R14
	BEQ  found
	ADD  $const_hkPropEntry, R13, R13
	SUB  $1, R11, R11
	B    entry
nextblock:
	MOVWU (R10)(R15), R10
	CBZ  R10, handoff
	ADD  R10, R1, R10
	ADD  $const_hkExtEntries, R10, R13
	ADD  $(const_hkExtEntries+const_hkExtProps*const_hkPropEntry), R10, R7
	MOVD $const_hkExtNext, R15
	B    entry
found:
	MOVWU 16(R6), R5
	GETTERIS(R13, R5, R14, R15)
	ADD  $(const_hkElemSlots+9*16+8), R4, R14
	CMP  R14, R6
	BEQ  receiver
	MOVD R14, R6
	B    proto
receiver:
	// The receiver, R6.
	MOVD (R3), R6
	CMP  $const_hkKindObject, R6
	BNE  handoff
	MOVWU 8(R3), R6
	ADD  R6, R1, R6
	PLAIN(R6, R7)
	DIRECT(R6, R11, R14, R15)
	CMP  $5, R11
	BNE  handoff
	MOVWU const_hkObjProto(R6), R7
	MOVWU (const_hkElemSlots+7*16+8)(R4), R8
	CMP  R8, R7
	BNE  handoff
	// Each channel: R13 its entry, R8 its name's slot, R11 the channels left.
	ADD  $const_hkEntriesStart, R6, R13
	ADD  $(const_hkElemSlots+16+8), R4, R8
	MOVD $5, R11
chan:
	MOVWU (R13), R14
	MOVWU (R8), R15
	CMP  R15, R14
	BNE  handoff
	MOVWU 4(R13), R14
	MOVD $const_hkPropNotData, R15
	TST  R15, R14
	BNE  handoff
	MOVD const_hkPropValue(R13), R14
	CMP  $const_hkKindUndef, R14
	BEQ  nextch
	CMP  $const_hkKindNull, R14
	BEQ  nextch
	CMP  $const_hkKindObject, R14
	BNE  handoff
	MOVWU (const_hkPropValue+8)(R13), R10
	ADD  R10, R1, R10
	PLAIN(R10, R14)
	MOVWU const_hkObjProto(R10), R14
	MOVWU (const_hkElemSlots+9*16+8)(R4), R15
	CMP  R15, R14
	BNE  handoff
	DIRECT(R10, R7, R14, R15)
	ADD  $const_hkEntriesStart, R10, R10
own:
	CBZ  R7, nextch
	MOVWU (R10), R14
	CMP  R12, R14
	BEQ  handoff
	ADD  $const_hkPropEntry, R10, R10
	SUB  $1, R7, R7
	B    own
nextch:
	ADD  $const_hkPropEntry, R13, R13
	ADD  $16, R8, R8
	SUB  $1, R11, R11
	CBNZ R11, chan
	// The forward: fn in hkScratch2, thisArg (undefined when missing) in hkScratch0, the arguments
	// past it from R3+32.
	LDP  32(R3), (R10, R11)
	STP  (R10, R11), const_hkScratch2(R1)
	LSR  $32, R9, R5
	AND  $0xFFFF, R5, R5
	CMP  $3, R5
	BLO  few
	LDP  64(R3), (R10, R11)
	STP  (R10, R11), const_hkScratch0(R1)
	MOVD $(3<<32), R7
	SUB  R7, R9, R9
	ADD  $48, R3, R3
	B    ·handCallJS(SB)
few:
	MOVD $const_hkKindUndef, R10
	STP  (R10, ZR), const_hkScratch0(R1)
	MOVD $(0xFFFF<<32), R7
	BIC  R7, R9, R9
	B    ·handCallJS(SB)
handoff:
	HANDOFF

// RELINDEX clamps the integer in x as relativeIndex does for a length in R5: from the end when
// negative, into [0, length]; t is scratch.
#define RELINDEX(x, t) \
	ADD  R5, x, t; \
	CMP  $0, x; \
	CSEL LT, t, x, x; \
	CMP  $0, x; \
	CSEL LT, ZR, x, x; \
	CMP  R5, x; \
	CSEL GT, R5, x, x

// handContExchange: the continuation-preserved data replaced by the first argument (undefined when
// none); the answer the data it replaced.
TEXT ·handContExchange(SB), NOSPLIT|NOFRAME, $0-0
	LDP  const_hkContinuation(R1), (R7, R8)
	MOVD $const_hkKindUndef, R5
	MOVD ZR, R6
	LSR  $32, R9, R10
	ANDS $0xFFFF, R10, R10
	BEQ  set
	LDP  32(R3), (R5, R6)
set:
	STP  (R5, R6), const_hkContinuation(R1)
	OUTSLOT(R4)
	STP  (R7, R8), (R4)
	JMP  (R17)

// handRealmBack: the return stub's switch back from a callee the call kernel entered in another realm
// (RealmReturnBit) to the caller's, which the record's word1 R6 names in bits 48-55: the running realm's
// table entry takes the header's realm words and the caller's realm's gives them. Back to R17.
TEXT ·handRealmBack(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $48, R6, R7
	AND  $0xFF, R7, R7
	MOVBU const_hkRealm(R1), R11
	MOVWU const_hkRealmTab(R1), R12
	ADD  R12, R1, R12
	ADD  $const_hkBody, R12, R12
	ADD  R7<<const_hkRealmTabShift, R12, R13
	ADD  R11<<const_hkRealmTabShift, R12, R12
	REALMSWAP(R12, R13)
	MOVB R7, const_hkRealm(R1)
	JMP  (R17)

// handStringCall: String called as a function (HandStringCall) with a String first argument, which is
// the answer; no argument and every other kind hand off.
TEXT ·handStringCall(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $32, R9, R5
	ANDS $0xFFFF, R5, R5
	BEQ  handoff
	LDP  32(R3), (R5, R13)
	CMP  $const_hkKindString, R5
	BNE  handoff
	OUTSLOT(R4)
	STP  (R5, R13), (R4)
	JMP  (R17)
handoff:
	HANDOFF

// handStrCall: String(R[b]) into out slot 0 (OpStrCall), which the template's landing copies into
// slot a, while the global name const c names, through the module's global box cache (R15's cell: a
// data entry or a forwarded one, read as handGetGlobal reads them), a binding holding an intrinsic
// %String% (its function cell's native kernel is handStringCall): a String R[b] itself, any other
// value as handToString answers it. Anything else hands off.
TEXT ·handStrCall(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	ADD  R15, R1, R15
	LSR  $32, R9, R13
	AND  $0xFFFF, R13, R13
	ADD  R13<<3, R15, R13
	MOVWU const_hkGCacheSeen(R13), R14
	AND  $const_hkGCacheDataMask, R14, R8
	MOVWU const_hkGCacheGen(R15), R12
	CMP  R12, R8
	BEQ  binding
	ORR  $const_hkGCacheForwardBits, R12, R12
	CMP  R12, R14
	BNE  handoff
binding:
	MOVWU const_hkGCacheBox(R13), R13
	ADD  R13, R1, R13
	LDP  const_hkBody(R13), (R14, R12)
	CMP  $const_hkKindFunction, R14
	BNE  handoff
	ADD  R12, R1, R12
	MOVWU const_hkObjInt(R12), R12
	CBZ  R12, handoff
	ADD  R12, R1, R12
	MOVBU (R12), R14
	CMP  $const_hkTagFuncCell, R14
	BNE  handoff
	MOVWU const_hkFuncKind(R12), R14
	CMP  $const_hkFuncKindHost, R14
	BNE  handoff
	MOVWU const_hkFuncFlags(R12), R14
	LSR  $const_hkNativeShift, R14, R14
	CMP  $(const_hkHandStringCall+1), R14
	BNE  handoff
	LDP  (R11), (R14, R12)
	CMP  $const_hkKindString, R14
	BNE  other
	OUTSLOT(R13)
	STP  (R14, R12), (R13)
	JMP  (R17)
other:
	B    ·handToString(SB)
handoff:
	HANDOFF

// handArrayCtor: Array called or constructed (HandArrayCtor), a native builtin, with R3 the call's
// this slot: Array(n) of a Number n, an array of n holes (packed when empty), as OpArrayCreate's
// handNewArray makes it, and Array(...items) of no item, several, or one that is not a Number, an
// array of the items as handNewArray births a literal's, either an object of the constructor's own
// "prototype" (its direct block, an object), into the out slot. A length that is not a uint32, more
// than hkNewArrayMax elements, a Smi, a prototype found elsewhere and a full buffer hand off.
TEXT ·handArrayCtor(SB), NOSPLIT|NOFRAME, $0-0
	// R8: the constructor's own "prototype".
	MOVWU const_hkPrototypeKey(R1), R11
	CBZ  R11, handoff
	MOVWU 24(R3), R7
	ADD  R7, R1, R7
	MOVWU const_hkObjCount(R7), R10
	CMP  $const_hkFnDirect, R10
	BLS  scan
	MOVD $const_hkFnDirect, R10
scan:
	ADD  $const_hkEntriesStart, R7, R12
look:
	CBZ  R10, handoff
	MOVWU (R12), R13
	CMP  R11, R13
	BEQ  found
	ADD  $const_hkPropEntry, R12, R12
	SUB  $1, R10, R10
	B    look
found:
	MOVWU 4(R12), R13
	MOVD $const_hkPropNotData, R14
	TST  R14, R13
	BNE  handoff
	MOVD const_hkPropValue(R12), R13
	CMP  $const_hkKindObject, R13
	BNE  handoff
	MOVWU const_hkPropValue+8(R12), R8
	// R4: the element count, R6 the format, R5 set for holes, R11 the first item.
	LSR  $32, R9, R4
	AND  $0xFFFF, R4, R4
	ADD  $32, R3, R11
	MOVD ZR, R5
	CMP  $1, R4
	BNE  items
	MOVD (R11), R7
	CBNZ R7, items
	FMOVD 8(R11), F0
	FCVTZSD F0, R4
	SCVTFD R4, F1
	FCMPD F1, F0
	BNE  handoff
	TBNZ $63, R4, handoff
	CMP  $const_hkNewArrayMax, R4
	BHI  handoff
	MOVD $1, R5
	MOVD ZR, R6
	CBZ  R4, sized
	MOVD $const_hkElemFmtHoley, R6
	B    sized
items:
	CMP  $const_hkNewArrayMax, R4
	BHI  handoff
	MOVD ZR, R6
	CBZ  R4, sized
	MOVD $const_hkElemFmtDouble, R6
	MOVD R11, R7
	MOVD R4, R10
kinds:
	MOVD (R7), R12
	CMP  $const_hkKindSmi, R12
	BEQ  handoff
	CBZ  R12, number
	MOVD $const_hkElemFmtHoley, R6
number:
	ADD  $16, R7, R7
	SUBS $1, R10, R10
	BNE  kinds
sized:
	// R13: the object, R14 the elements cell, R10 its size.
	LSL  $4, R4, R10
	ADD  $const_hkElemCellBase, R10, R10
rebump:
	MOVD const_hkHeapNext(R1), R13
	ADD  $const_hkExoObjTotal, R13, R14
	ADD  R10, R14, R15
	MOVD const_hkHeapLimit(R1), R7
	CMP  R7, R15
	BHI  refill
	MOVD R15, const_hkHeapNext(R1)
	ADD  R13, R1, R7
	MOVD $const_hkExoObjHeader, R12
	MOVD R12, (R7)
	STP  (ZR, ZR), 8(R7)
	MOVD ZR, 24(R7)
	MOVD ZR, const_hkEntriesStart(R7)
	MOVW R8, const_hkObjProto(R7)
	MOVW R14, const_hkObjInt(R7)
	ADD  R14, R1, R7
	MOVD $const_hkTagElements, R12
	ORR  R6<<24, R12, R12
	ORR  R10<<32, R12, R12
	MOVD R12, (R7)
	ORR  R4<<32, R4, R12
	MOVD R12, 8(R7)
	MOVD ZR, 16(R7)
	ADD  $24, R7, R12
	MOVD R4, R15
	CBNZ R5, holes
	CMP  $const_hkElemFmtDouble, R6
	BEQ  doubles
pairs:
	CBZ  R15, done
	LDP.P 16(R11), (R7, R10)
	STP.P (R7, R10), 16(R12)
	SUB  $1, R15, R15
	B    pairs
doubles:
	// The pad word, the payloads, and the rest of the slot region zeroed.
	MOVD.P ZR, 8(R12)
payload:
	CBZ  R15, rest
	MOVD 8(R11), R7
	MOVD.P R7, 8(R12)
	ADD  $16, R11, R11
	SUB  $1, R15, R15
	B    payload
rest:
	SUB  $1, R4, R15
clear:
	CBZ  R15, done
	MOVD.P ZR, 8(R12)
	SUB  $1, R15, R15
	B    clear
holes:
	MOVD $const_hkKindMissing, R7
hfill:
	CBZ  R15, done
	STP.P (R7, ZR), 16(R12)
	SUB  $1, R15, R15
	B    hfill
done:
	OUTSLOT(R7)
	MOVD $const_hkKindObject, R10
	STP  (R10, R13), (R7)
	JMP  (R17)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handSuperCallSpread: OpSuperCallSpread (hand.go's HandSuperCallSpread), R11 the derived
// constructor's this slot's displacement, kept for handSuperCall. R4: slot b's address; R3 slot a+1,
// R8 its address; R5 the elements, R6 their count, R13 their format, R12 the count left.
TEXT ·handSuperCallSpread(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $16, R9, R3
	AND  $0xFFFF, R3, R3
	ADD  R3<<4, R0, R4
	MOVD (R4), R7
	CMP  $const_hkKindObject, R7
	BNE  handoff
	MOVWU 8(R4), R5
	ADD  R5, R1, R5
	MOVWU const_hkObjInt(R5), R5
	CBZ  R5, handoff
	ADD  R5, R1, R5
	MOVBU (R5), R7
	CMP  $const_hkTagElements, R7
	BNE  handoff
	MOVBU const_hkElemFmt(R5), R13
	MOVWU const_hkElemLength(R5), R6
	MOVWU const_hkElemCap(R5), R7
	CMP  R7, R6
	BHI  handoff
	LSR  $32, R9, R7
	AND  $0xFFFF, R7, R7
	CMP  R7, R6
	BHI  handoff
	AND  $0xFFFF, R9, R3
	ADD  $1, R3, R3
	ADD  R3<<4, R0, R8
	ADD  $const_hkElemCellBase, R5, R5
	MOVD R6, R12
	MOVD $const_hkKindNumber, R10
	CMP  $const_hkElemFmtHoley, R13
	BLS  copy
	CMP  $const_hkElemFmtDouble, R13
	BEQ  dcopy
	CMP  $const_hkElemFmtInt32, R13
	BNE  handoff
icopy:
	CBZ  R12, call
	MOVD 8(R5), R15
	SCVTFD R15, F0
	FMOVD F0, R15
	STP  (R10, R15), (R8)
	ADD  $8, R5, R5
	ADD  $16, R8, R8
	SUB  $1, R12, R12
	B    icopy
dcopy:
	CBZ  R12, call
	MOVD 8(R5), R15
	STP  (R10, R15), (R8)
	ADD  $8, R5, R5
	ADD  $16, R8, R8
	SUB  $1, R12, R12
	B    dcopy
copy:
	CBZ  R12, call
	LDP  (R5), (R10, R15)
	CMP  $const_hkKindMissing, R10
	BEQ  handoff
	CMP  $const_hkKindElemDesc, R10
	BEQ  handoff
	STP  (R10, R15), (R8)
	ADD  $16, R5, R5
	ADD  $16, R8, R8
	SUB  $1, R12, R12
	B    copy
call:
	AND  $0xFFFF, R9, R9
	ORR  R3<<16, R9, R9
	ORR  R6<<32, R9, R9
	B    ·handSuperCall(SB)
handoff:
	HANDOFF

// handSuperCall: super(R[b], ..., R[b+c-1]) into slot a (HandSuperCall), R11 the displacement of the
// derived constructor's this slot, which the function object and new.target follow: while this is
// unbound, the super-constructor (the function's [[Prototype]]) a JavaScript function whose entry
// says a construct makes its this (handConstruct's test) is called through handCallJS with an
// instance of new.target's own "prototype" (its direct block, an object) for this, left in slot a
// too, the arguments two slots past R3; a builtin whose kernel constructs (new Map(), new Set(), new
// WeakMap(), new WeakSet()) is entered as handConstruct enters it, over a copy of the operands past
// the out slot that names new.target as the constructor, whose prototype it takes. The site binds
// this. Any other super-constructor, a bound this and a full buffer or stack hand off.
TEXT ·handSuperCall(SB), NOSPLIT|NOFRAME, $0-0
	ADD  R11, R0, R12
	MOVD (R12), R7
	CMP  $const_hkKindMissing, R7
	BNE  handoff
	MOVD 16(R12), R7
	CMP  $const_hkKindFunction, R7
	BNE  handoff
	MOVD 32(R12), R7
	CMP  $const_hkKindFunction, R7
	BNE  handoff
	// R5: the super-constructor.
	MOVWU 24(R12), R4
	ADD  R4, R1, R4
	MOVWU const_hkObjProto(R4), R5
	CBZ  R5, handoff
	// R8: new.target's own "prototype", among its direct ones: one whose cell has room for fewer than
	// a function's (born with its length and name deferred) hands off.
	MOVWU 40(R12), R6
	MOVWU const_hkPrototypeKey(R1), R11
	ADD  R6, R1, R7
	MOVWU const_hkCellSize(R7), R14
	CMP  $const_hkFnObjTotal, R14
	BLO  handoff
	ADD  $const_hkEntriesStart, R7, R10
	MOVWU const_hkObjCount(R7), R13
	CMP  $const_hkFnDirect, R13
	BLS  protoscan
	MOVD $const_hkFnDirect, R13
protoscan:
	CBZ  R13, handoff
	MOVWU (R10), R14
	CMP  R11, R14
	BEQ  protofound
	ADD  $const_hkPropEntry, R10, R10
	SUB  $1, R13, R13
	B    protoscan
protofound:
	MOVWU 4(R10), R14
	TST  $(const_hkPropAccessor|const_hkPropHidden), R14
	BNE  handoff
	MOVD const_hkPropValue(R10), R14
	CMP  $const_hkKindObject, R14
	BNE  handoff
	MOVWU (const_hkPropValue+8)(R10), R8
	ADD  R5, R1, R4
	MOVWU const_hkObjInt(R4), R4
	CBZ  R4, handoff
	ADD  R4, R1, R4
	MOVBU (R4), R7
	CMP  $const_hkTagFuncCell, R7
	BNE  handoff
	MOVWU const_hkFuncKind(R4), R7
	CMP  $const_hkFuncKindHost, R7
	BEQ  host
	CMP  $const_hkFuncKindJS, R7
	BNE  handoff
	MOVWU const_hkFuncFlags(R4), R7
	TST  $const_hkLazyTail, R7
	BNE  handoff
	MOVWU const_hkFuncTarget(R4), R7
	MOVWU const_hkFnTab+4(R1), R10
	CMP  R10, R7
	BHS  handoff
	MOVWU const_hkFnTab(R1), R10
	ADD  R1, R10, R10
	ADD  R7<<const_hkFnTabShift, R10, R10
	MOVD (R10), R7
	CBZ  R7, handoff
	MOVWU const_hkFuncFlags(R4), R7
	TST  $const_hkDerivedEnter, R7
	BNE  sderived
	MOVWU const_hkFnTabFlags(R10), R7
	TST  $const_hkFnPlainCtor, R7
	BEQ  handoff
	// R13: the instance, as handNewObject births one.
	// A derived new.target's first super call is Go's (hand_amd64.s's).
	// R11: the instance's direct capacity, new.target's (derivedInstanceCap).
	ADD  R6, R1, R7
	MOVWU const_hkObjInt(R7), R7
	CBZ  R7, plain
	ADD  R7, R1, R7
	MOVBU (R7), R10
	CMP  $const_hkTagFuncCell, R10
	BNE  plain
	MOVWU const_hkFuncKind(R7), R10
	CMP  $const_hkFuncKindJS, R10
	BNE  plain
	MOVWU const_hkFuncFlags(R7), R10
	TST  $const_hkDerivedChecked, R10
	BEQ  plain
	LSR  $const_hkCtorCapShift, R10, R11
	CBZ  R11, handoff
	B    rebump
plain:
	MOVD $const_hkSuperCap, R11
rebump:
	MOVD $const_hkPropEntry, R12
	MUL  R12, R11, R12
	ADD  $const_hkEntriesStart, R12, R12
	MOVD const_hkHeapNext(R1), R13
	ADD  R12, R13, R14
	MOVD const_hkHeapLimit(R1), R15
	CMP  R15, R14
	BHI  refill
	MOVD R14, const_hkHeapNext(R1)
	ADD  R13, R1, R14
	LSL  $32, R12, R15
	ORR  $const_hkTagObject, R15, R15
	MOVD R15, (R14)
	STP  (ZR, ZR), 8(R14)
	MOVD ZR, 24(R14)
	ADD  $const_hkEntriesStart, R14, R10
	MOVD R11, R12
izero:
	MOVD ZR, (R10)
	ADD  $const_hkPropEntry, R10, R10
	SUB  $1, R12, R12
	CBNZ R12, izero
	MOVW R8, const_hkObjProto(R14)
	// new.target's root (hand_amd64.s's).
	ADD  R6, R1, R7
	MOVWU const_hkObjInt(R7), R7
	CBZ  R7, sshaped
	ADD  R7, R1, R7
	MOVBU (R7), R10
	CMP  $const_hkTagFuncCell, R10
	BNE  sshaped
	MOVWU const_hkFuncCtorShape(R7), R7
	CBZ  R7, sshaped
	ADD  R7, R1, R10
	MOVWU const_hkShapeProto(R10), R12
	CMP  R8, R12
	BNE  sshaped
	MOVWU const_hkShapeLayout(R10), R12
	ADD  $(const_hkSuperLayout-const_hkSuperCap), R11, R15
	CMP  R15, R12
	BNE  sshaped
	MOVW R7, const_hkObjShape(R14)
sshaped:
	AND  $0xFFFF, R9, R7
	ADD  R7<<4, R0, R7
	MOVD $const_hkKindObject, R15
	STP  (R15, R13), (R7)
	STP  (R15, R13), const_hkScratch0(R1)
	MOVD $const_hkKindFunction, R15
	STP  (R15, R5), const_hkScratch2(R1)
	LSR  $16, R9, R3
	AND  $0xFFFF, R3, R3
	ADD  R3<<4, R0, R3
	SUB  $32, R3, R3
	ORR  $(1<<48), R9, R9
	B    ·handCallJS(SB)
sderived:
	// A derived super-constructor of the running realm, entered with this unbound as handConstruct
	// enters one, new.target the frame's (F5 and F6, for handCallJS's frame).
	MOVBU const_hkFnTabFlags+1(R10), R7
	MOVBU const_hkRealm(R1), R11
	CMP  R11, R7
	BNE  handoff
	LDP  32(R12), (R14, R15)
	FMOVD R14, F5
	FMOVD R15, F6
	MOVD $const_hkKindFunction, R15
	STP  (R15, R5), const_hkScratch2(R1)
	MOVD $const_hkKindMissing, R15
	AND  $0xFFFF, R9, R7
	ADD  R7<<4, R0, R7
	STP  (R15, ZR), (R7)
	STP  (R15, ZR), const_hkScratch0(R1)
	LSR  $16, R9, R3
	AND  $0xFFFF, R3, R3
	ADD  R3<<4, R0, R3
	SUB  $32, R3, R3
	ORR  $(1<<48), R9, R9
	ORR  $(1<<50), R9, R9
	B    ·handCallJS(SB)
host:
	MOVWU const_hkFuncFlags(R4), R7
	LSR  $const_hkNativeShift, R7, R7
	SUB  $1, R7, R7
	CMP  $const_hkHandMapNew, R7
	BEQ  hrun
	CMP  $const_hkHandSetNew, R7
	BEQ  hrun
	CMP  $const_hkHandWeakMapNew, R7
	BEQ  hrun
	CMP  $const_hkHandWeakSetNew, R7
	BNE  handoff
hrun:
	// R3: the copy's this slot, past the out slot.
	MOVD const_hkStackSP(R1), R3
	ADD  $(const_hkFrameHeader+48), R3, R14
	MOVD const_hkStackLimit(R1), R15
	CMP  R15, R14
	BHI  handoff
	ADD  R1, R3, R3
	ADD  $const_hkFrameHeader, R3, R3
	LDP  32(R12), (R14, R15)
	STP  (R14, R15), 16(R3)
	LSR  $32, R9, R14
	ANDS $0xFFFF, R14, R14
	BEQ  hgo
	LSR  $16, R9, R15
	AND  $0xFFFF, R15, R15
	ADD  R15<<4, R0, R15
	LDP  (R15), (R14, R15)
	STP  (R14, R15), 32(R3)
hgo:
	ORR  $(1<<48), R9, R9
	MOVD const_hkJitCore(R1), R16
	MOVD (R16)(R7<<3), R16
	JMP  (R16)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handAppendSpread: OpAppendSpread, the elements of R[b] appended to the array R[a] a literal or a
// spread call is building, as opAppendSpread's dense copy, R15 the module's for-of table cell's ref.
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
	SLOTS
	ADD  R15, R1, R15
	MOVWU const_hkForOfArmed(R15), R13
	CBZ  R13, handoff
	// R3: the source's elements, R4 their count.
	MOVD (R11), R13
	CMP  $const_hkKindObject, R13
	BNE  handoff
	MOVWU 8(R11), R13
	ADD  R13, R1, R13
	MOVWU const_hkObjCount(R13), R14
	CBNZ R14, handoff
	MOVWU const_hkObjInt(R13), R3
	CBZ  R3, handoff
	ADD  R3, R1, R3
	MOVBU (R3), R14
	CMP  $const_hkTagElements, R14
	BNE  set
	MOVWU const_hkObjProto(R13), R14
	MOVWU const_hkForOfArrayProto(R15), R16
	CMP  R16, R14
	BNE  handoff
	MOVWU const_hkForOfIterProto(R15), R13
	ADD  R13, R1, R14
	MOVWU const_hkObjFlags(R14), R14
	TST  $const_hkForOfLatches, R14
	BNE  handoff
	MOVWU const_hkForOfIteratorP(R15), R16
	MOVWU const_hkForOfObjectP(R15), R15
chain:
	ADD  R13, R1, R14
	MOVWU const_hkObjProto(R14), R13
	CBZ  R13, source
	CMP  R16, R13
	BEQ  chain
	CMP  R15, R13
	BEQ  chain
	B    handoff
source:
	MOVWU const_hkElemLength(R3), R4
	MOVWU const_hkElemCap(R3), R14
	CMP  R14, R4
	BHI  handoff
	CBZ  R4, done
	MOVD $const_hkSpreadMax, R14
	CMP  R14, R4
	BHI  handoff
	// R5: the source's format; a holey one's slots are scanned.
	MOVBU const_hkElemFmt(R3), R5
	CMP  $const_hkElemFmtDouble, R5
	BEQ  target
	CMP  $const_hkElemHoley, R5
	BHI  handoff
	BNE  target
	ADD  $const_hkElemSlots, R3, R13
	MOVD R4, R14
scan:
	CBZ  R14, target
	MOVD (R13), R7
	CMP  $const_hkKindMissing, R7
	BEQ  handoff
	CMP  $const_hkKindElemDesc, R7
	BEQ  handoff
	ADD  $16, R13, R13
	SUB  $1, R14, R14
	B    scan
set:
	// A Set of the table's %Set.prototype% while its protocol's latch is clear: its live keys, the
	// table's size of them, as CreateSetIterator's values steps read them.
	CMP  $const_hkTagSetTable, R14
	BNE  handoff
	MOVWU const_hkObjProto(R13), R14
	MOVWU const_hkForOfSetProto(R15), R16
	CBZ  R16, handoff
	CMP  R16, R14
	BNE  handoff
	MOVWU const_hkForOfSetIterP(R15), R14
	ADD  R14, R1, R14
	MOVWU const_hkObjFlags(R14), R14
	TST  $const_hkForOfPatched, R14
	BNE  handoff
	MOVWU const_hkHTStride(R3), R14
	CMP  $const_hkHTSetStride, R14
	BNE  handoff
	MOVWU const_hkHTSize(R3), R4
	CBZ  R4, done
	MOVD $const_hkSpreadMax, R14
	CMP  R14, R4
	BHI  handoff
	MOVD $const_hkSpreadSetKeys, R5
target:
	// R6: the target, R7 its address, R8 its elements' ref, R9 their address, R14 the format they
	// take, R13 their length, R12 the new length, R16 the capacity.
	MOVD (R10), R13
	CMP  $const_hkKindObject, R13
	BNE  handoff
	MOVWU 8(R10), R6
	ADD  R6, R1, R7
	MOVWU const_hkObjFlags(R7), R13
	MOVD $const_hkDefineFlags, R14
	TST  R14, R13
	BNE  handoff
	MOVWU const_hkObjInt(R7), R8
	CBZ  R8, handoff
	ADD  R8, R1, R9
	MOVBU (R9), R13
	CMP  $const_hkTagElements, R13
	BNE  handoff
	MOVWU const_hkElemFlags(R9), R13
	MOVD $const_hkArrayLenRO, R14
	TST  R14, R13
	BNE  handoff
	MOVBU const_hkElemFmt(R9), R14
	CMP  $const_hkElemHoley, R14
	BHI  handoff
	CMP  $const_hkElemFmtDouble, R5
	BEQ  fmtok
	AND  $const_hkElemHoley, R5, R16
	ORR  R16, R14, R14
fmtok:
	MOVWU const_hkElemLength(R9), R13
	MOVWU const_hkElemCap(R9), R16
	CMP  R16, R13
	BHI  handoff
	ADD  R4, R13, R12
	MOVD $const_hkMaxDense, R15
	CMP  R15, R12
	BHI  handoff
	CMP  R16, R12
	BHI  grow
	// In place: a holey source's references only into a young or remembered cell.
	TBZ  $0, R5, inplace
	ADD  R8, R1, R15
	MOVBU const_hkGCFlags(R15), R15
	TBZ  $const_hkOldBit, R15, inplace
	MOVBU const_hkGCFlags(R9), R15
	TBZ  $const_hkRememberedBit, R15, handoff
inplace:
	MOVB R14, const_hkElemFmt(R9)
	MOVW R12, const_hkElemLength(R9)
	ADD  R13<<4, R9, R15
	ADD  $const_hkElemSlots, R15, R15
	MOVD ZR, R10
	B    copy
grow:
	// The array takes the new cell's ref: a young or remembered array.
	ADD  R6, R1, R15
	MOVBU const_hkGCFlags(R15), R15
	TBZ  $const_hkOldBit, R15, young
	MOVBU const_hkGCFlags(R7), R15
	TBZ  $const_hkRememberedBit, R15, handoff
young:
	// R16: the new capacity, R8 the new cell, R10 its address.
	LSL  $1, R16, R16
	CMP  R12, R16
	CSEL LO, R12, R16, R16
	MOVD $4, R15
	CMP  R15, R16
	CSEL LO, R15, R16, R16
	MOVD $const_hkMaxDense, R15
	CMP  R15, R16
	CSEL HI, R15, R16, R16
	LSL  $4, R16, R15
	ADD  $const_hkElemCellBase, R15, R15
rebump:
	MOVD const_hkHeapNext(R1), R8
	ADD  R15, R8, R11
	MOVD const_hkHeapLimit(R1), R10
	CMP  R10, R11
	BHI  refill
	MOVD R11, const_hkHeapNext(R1)
	MOVD $const_hkTagElements, R11
	ORR  R14<<24, R11, R11
	ORR  R15<<32, R11, R11
	ADD  R8, R1, R10
	MOVD R11, (R10)
	ORR  R16<<32, R12, R11
	MOVD R11, 8(R10)
	MOVWU const_hkElemFlags(R9), R11
	MOVD R11, 16(R10)
	ADD  $const_hkElemSlots, R9, R11
	ADD  $const_hkElemSlots, R10, R15
	MOVD R13, R16
old:
	CBZ  R16, linked
	LDP.P 16(R11), (R6, R9)
	STP.P (R6, R9), 16(R15)
	SUB  $1, R16, R16
	B    old
linked:
	MOVW R8, const_hkObjInt(R7)
copy:
	// R15: the first slot appended; R10 the regrown cell's address, or 0.
	CBNZ R13, copying
	MOVD ZR, const_hkIdxFreeProto(R1)
copying:
	MOVD R4, R16
	CMP  $const_hkElemFmtDouble, R5
	BEQ  doubles
	TBNZ $3, R5, keys
	ADD  $const_hkElemSlots, R3, R11
c16:
	CBZ  R16, copied
	LDP.P 16(R11), (R6, R9)
	STP.P (R6, R9), 16(R15)
	SUB  $1, R16, R16
	B    c16
doubles:
	ADD  $const_hkElemSlots8, R3, R11
cd:
	CBZ  R16, copied
	MOVD.P 8(R11), R9
	STP.P (ZR, R9), 16(R15)
	SUB  $1, R16, R16
	B    cd
keys:
	// R11: the data region's next entry, R14 the used entries left; tombstones skipped.
	MOVWU const_hkHTUsed(R3), R14
	MOVWU const_hkHTBucketCnt(R3), R11
	LSL  $2, R11, R11
	ADD  $(const_hkHTHeaderSize+7), R11, R11
	AND  $0xFFFFFFFFFFFFFFF8, R11, R11
	ADD  R3, R11, R11
	ADD  $const_hkBody, R11, R11
key:
	CBZ  R16, copied
	CBZ  R14, copied
	LDP.P 16(R11), (R6, R9)
	SUB  $1, R14, R14
	CMP  $const_hkKindMissing, R6
	BEQ  key
	STP.P (R6, R9), 16(R15)
	SUB  $1, R16, R16
	B    key
copied:
	CBZ  R10, done
	// The regrown cell's tail: holes.
	MOVWU const_hkElemCap(R10), R16
	SUB  R12, R16, R16
	MOVD $const_hkKindMissing, R11
holes:
	CBZ  R16, done
	STP.P (R11, ZR), 16(R15)
	SUB  $1, R16, R16
	B    holes
done:
	JMP  (R17)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handIterStep: OpIterStep, one step of an array pattern over the iterator R[b] whose cached next
// R[b+1] is %ArrayIteratorPrototype%.next (the table's): R[a] = the value and R[c] = Bool(done), as
// iterBindStep steps it, R15 the module's for-of table cell's ref. A done R[c] (true) answers undefined
// and leaves the iterator alone. A values-kind iterator over a genuine array reads a present element
// below its length and capacity, and at the length finishes the iterator, releasing the array. A
// receiver whose first three entries are not the brand's private slots, another next or kind, an R[c]
// neither a boolean nor undefined (not done), a hole, an element descriptor, a Smi, a typed array and an index at or past
// the capacity hand off.
TEXT ·handIterStep(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	LDP  (R12), (R13, R14)
	CMP  $const_hkKindUndef, R13
	BEQ  live
	CMP  $const_hkKindBool, R13
	BNE  handoff
	CBNZ R14, finished
live:
	ADD  R15, R1, R15
	MOVD 16(R11), R3
	CMP  $const_hkKindFunction, R3
	BNE  handoff
	MOVWU 24(R11), R3
	MOVWU const_hkForOfNextFn(R15), R6
	CMP  R6, R3
	BNE  handoff
	MOVD (R11), R4
	CMP  $const_hkKindObject, R4
	BNE  handoff
	MOVWU 8(R11), R4
	ADD  R4, R1, R4
	MOVWU const_hkObjCount(R4), R5
	CMP  $3, R5
	BLO  handoff
	// R11, R13 and R14: the array, cursor and kind boxes; a values kind only.
	ADD  $const_hkForOfArrayKeys, R15, R6
	ITERSLOT(0, 0, R11)
	ITERSLOT(24, 4, R13)
	ITERSLOT(48, 8, R14)
	LDP  const_hkBody(R14), (R7, R8)
	ORR  R7, R8, R7
	CBNZ R7, handoff
	MOVD const_hkBody(R13), R7
	CBNZ R7, handoff
	FMOVD (const_hkBody+8)(R13), F0
	FCVTZUD F0, R9
	MOVD const_hkBody(R11), R7
	CMP  $const_hkKindUndef, R7
	BEQ  finished
	CMP  $const_hkKindObject, R7
	BNE  handoff
	MOVWU (const_hkBody+8)(R11), R7
	ADD  R7, R1, R7
	MOVWU const_hkObjInt(R7), R8
	CBZ  R8, handoff
	ADD  R8, R1, R8
	MOVBU (R8), R7
	CMP  $const_hkTagElements, R7
	BNE  handoff
	MOVWU const_hkElemLength(R8), R7
	CMP  R7, R9
	BHS  arrdone
	MOVWU const_hkElemCap(R8), R7
	CMP  R7, R9
	BHS  handoff
	MOVBU const_hkElemFmt(R8), R7
	MOVD $const_hkElemStride8, R6
	TST  R6, R7
	BNE  arr8
	ADD  R9<<4, R8, R8
	LDP  const_hkElemSlots(R8), (R4, R8)
	CMP  $const_hkKindMissing, R4
	BEQ  handoff
	CMP  $const_hkKindElemDesc, R4
	BEQ  handoff
	CMP  $const_hkKindSmi, R4
	BEQ  handoff
	ADD  $1, R9, R9
	B    advance
arr8:
	ADD  R9<<3, R8, R8
	MOVD const_hkElemSlots8(R8), R8
	MOVD ZR, R4
	ADD  $1, R9, R9
	TBNZ $1, R7, advance
	SXTW R8, R8
	SCVTFD R8, F0
	FMOVD F0, R8
advance:
	UCVTFD R9, F0
	FMOVD F0, R6
	STP  (ZR, R6), const_hkBody(R13)
	STP  (R4, R8), (R10)
	MOVD $const_hkKindBool, R7
	STP  (R7, ZR), (R12)
	JMP  (R17)
arrdone:
	MOVD $const_hkKindUndef, R7
	STP  (R7, ZR), const_hkBody(R11)
finished:
	MOVD $const_hkKindUndef, R7
	STP  (R7, ZR), (R10)
	MOVD $const_hkKindBool, R7
	MOVD $1, R8
	STP  (R7, R8), (R12)
	JMP  (R17)
handoff:
	HANDOFF

// handIterClose: OpIterClose, IteratorClose of the iterator R[a] unless R[b] is true (done) and c's
// bit 0 does not force it (a boolean or undefined R[b]; another hands off), R15 the module's for-of table cell's ref: nothing to do for a done iterator,
// nor for an array iterator of the table's %ArrayIteratorPrototype% holding only the brand's three
// private slots while that prototype has no `return` latched (value.ObjIterReturnDefined) and its chain
// is the intrinsic one, where GetMethod(iterator, "return") is undefined. Anything else hands off.
TEXT ·handIterClose(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	TBNZ $32, R9, close
	LDP  (R11), (R13, R14)
	CMP  $const_hkKindUndef, R13
	BEQ  close
	CMP  $const_hkKindBool, R13
	BNE  handoff
	CBNZ R14, done
close:
	ADD  R15, R1, R15
	MOVD (R10), R4
	CMP  $const_hkKindObject, R4
	BNE  handoff
	MOVWU 8(R10), R4
	ADD  R4, R1, R4
	MOVWU const_hkObjCount(R4), R5
	CMP  $3, R5
	BNE  handoff
	MOVWU const_hkObjProto(R4), R13
	MOVWU const_hkForOfIterProto(R15), R14
	CBZ  R14, handoff
	CMP  R14, R13
	BNE  handoff
	ADD  $const_hkForOfArrayKeys, R15, R6
	ITERSLOT(0, 0, R11)
	ITERSLOT(24, 4, R11)
	ITERSLOT(48, 8, R11)
	ADD  R13, R1, R14
	MOVWU const_hkObjFlags(R14), R14
	TST  $const_hkIterReturnDef, R14
	BNE  handoff
	MOVWU const_hkForOfIteratorP(R15), R16
	MOVWU const_hkForOfObjectP(R15), R15
chain:
	ADD  R13, R1, R14
	MOVWU const_hkObjProto(R14), R13
	CBZ  R13, done
	CMP  R16, R13
	BEQ  chain
	CMP  R15, R13
	BEQ  chain
	B    handoff
done:
	JMP  (R17)
handoff:
	HANDOFF

// handMapFor: the Map for-of fast path's ops, R15 the module's for-of table cell's ref for selector 0.
// Selector 0 is OpForOfMapGuard, R[a] = Bool(for-of over R[b] is the pristine Map-entries protocol),
// as forOfMapFastEligible answers it: a Map of the table's %Map.prototype% with no own properties
// while %MapIteratorPrototype% has the protocol's latches clear and its chain is the recorded one, a
// yes marking the Map's table value.HTFastIterated; anything not a Map is no. An unarmed block and a
// Map with own properties, where the bytecode tier looks for an own @@iterator, hand off. Selector 1
// is OpMapIterNext, R[a] = 1 + the first live data index at or past R[c] in R[b]'s table, or 0
// (mapIterAdvance). Selector 2 is OpMapEntryKV, R[a] and R[a+1] = the key and value of R[b]'s entry
// R[c]-1, two undefineds when that is not a live entry (mapEntryKV). A cursor neither a Smi nor a
// Number, or a Number not an integer, hands off.
TEXT ·handMapFor(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	TBNZ $48, R9, cursor
	TBNZ $49, R9, cursor
	ADD  R15, R1, R15
	MOVWU const_hkForOfMapProto(R15), R16
	CBZ  R16, handoff
	MOVD ZR, R12
	MOVD (R11), R13
	CMP  $const_hkKindObject, R13
	BNE  answer
	MOVWU 8(R11), R13
	ADD  R13, R1, R13
	MOVWU const_hkObjInt(R13), R3
	CBZ  R3, answer
	ADD  R3, R1, R3
	MOVBU (R3), R14
	CMP  $const_hkTagMapTable, R14
	BNE  answer
	MOVWU const_hkObjCount(R13), R14
	CBNZ R14, handoff
	MOVWU const_hkObjProto(R13), R14
	CMP  R16, R14
	BNE  answer
	MOVWU const_hkForOfMapIterP(R15), R14
	ADD  R14, R1, R13
	MOVWU const_hkObjFlags(R13), R13
	TST  $const_hkForOfLatches, R13
	BNE  answer
	MOVWU const_hkForOfMapUp(R15), R16
	MOVWU const_hkForOfMapObjP(R15), R15
chain:
	ADD  R14, R1, R13
	MOVWU const_hkObjProto(R13), R14
	CBZ  R14, yes
	CMP  R16, R14
	BEQ  chain
	CMP  R15, R14
	BEQ  chain
	B    answer
yes:
	MOVHU 2(R3), R14
	ORR  $const_hkHTFastIterated, R14, R14
	MOVH R14, 2(R3)
	MOVD $1, R12
answer:
	MOVD $const_hkKindBool, R13
	STP  (R13, R12), (R10)
	JMP  (R17)
cursor:
	// R5: the cursor R[c] as an integer, -1 for a negative or NaN Number.
	LDP  (R12), (R13, R14)
	CBZ  R13, num
	CMP  $const_hkKindSmi, R13
	BNE  handoff
	SXTW R14, R5
	B    table
num:
	FMOVD R14, F0
	FMOVD ZR, F1
	MOVD $-1, R5
	FCMPD F1, F0
	BLT  table
	BVS  table
	FCVTZUD F0, R5
	UCVTFD R5, F1
	FCMPD F1, F0
	BNE  handoff
table:
	// R3: R[b]'s Map table, 0 for anything else; R4 its data region, R6 the stride, R7 the used count.
	MOVD ZR, R3
	MOVD (R11), R13
	CMP  $const_hkKindObject, R13
	BNE  pick
	MOVWU 8(R11), R13
	ADD  R13, R1, R13
	MOVWU const_hkObjInt(R13), R3
	CBZ  R3, pick
	ADD  R3, R1, R3
	MOVBU (R3), R14
	CMP  $const_hkTagMapTable, R14
	BEQ  geom
	MOVD ZR, R3
	B    pick
geom:
	MOVWU const_hkHTStride(R3), R6
	MOVWU const_hkHTUsed(R3), R7
	MOVWU const_hkHTBucketCnt(R3), R4
	LSL  $2, R4, R4
	ADD  $(const_hkHTHeaderSize+7), R4, R4
	AND  $0xFFFFFFFFFFFFFFF8, R4, R4
	ADD  R3, R4, R4
	ADD  $const_hkBody, R4, R4
pick:
	TBNZ $49, R9, kv
	// The next live index's successor, or 0.
	MOVD ZR, R12
	CBZ  R3, next
	TBNZ $63, R5, next
scan:
	CMP  R7, R5
	BHS  next
	MADD R6, R4, R5, R8
	MOVD (R8), R8
	ADD  $1, R5, R5
	CMP  $const_hkKindMissing, R8
	BEQ  scan
	MOVD R5, R12
next:
	UCVTFD R12, F0
	FMOVD F0, R12
	STP  (ZR, R12), (R10)
	JMP  (R17)
kv:
	// Entry R5-1 of a Map stride, live: its key and value; else two undefineds.
	MOVD $const_hkKindUndef, R13
	MOVD ZR, R14
	MOVD R13, R15
	MOVD ZR, R16
	CBZ  R3, pair
	CMP  $const_hkHTMapStride, R6
	BNE  pair
	TBNZ $63, R5, pair
	CBZ  R5, pair
	CMP  R7, R5
	BHI  pair
	SUB  $1, R5, R5
	MADD R6, R4, R5, R8
	LDP  (R8), (R6, R7)
	CMP  $const_hkKindMissing, R6
	BEQ  pair
	MOVD R6, R13
	MOVD R7, R14
	LDP  16(R8), (R15, R16)
pair:
	STP  (R13, R14), (R10)
	STP  (R15, R16), 16(R10)
	JMP  (R17)
handoff:
	HANDOFF

// handIterToArray: OpIterToArray, an array pattern's rest over the iterator R[b] whose cached next
// R[b+1] is %ArrayIteratorPrototype%.next (the table's): R[a] = a new array of the values left and
// R[c] = true, as iterToArray drains it, R15 the module's for-of table cell's ref. A done R[c] (true)
// answers an empty array and leaves the iterator alone, as does a finished iterator. A values-kind
// iterator over a genuine array gives its elements from the cursor to the length, at most
// hkSpreadMax, every one present (an unboxed double's as a Number), and is finished, releasing the
// array. The array is an object of the running realm's Array.prototype over an elements cell of
// exactly that many slots, holey when the source is, both bumped from the allocation buffer. A
// receiver whose first three entries are not the brand's private slots, another next or kind, an
// R[c] neither a boolean nor undefined, a hole, an element descriptor, a Smi, an int32 cell, a typed
// array, a length past the capacity and a full buffer hand off.
TEXT ·handIterToArray(SB), NOSPLIT|NOFRAME, $0-0
	SLOTS
	// R5: the values left, R13 the cursor box (0: nothing to finish), R14 the source's format.
	MOVD ZR, R5
	MOVD ZR, R13
	MOVD ZR, R14
	LDP  (R12), (R7, R8)
	CMP  $const_hkKindUndef, R7
	BEQ  live
	CMP  $const_hkKindBool, R7
	BNE  handoff
	CBNZ R8, alloc
live:
	ADD  R15, R1, R15
	MOVD 16(R11), R3
	CMP  $const_hkKindFunction, R3
	BNE  handoff
	MOVWU 24(R11), R3
	MOVWU const_hkForOfNextFn(R15), R6
	CMP  R6, R3
	BNE  handoff
	MOVD (R11), R4
	CMP  $const_hkKindObject, R4
	BNE  handoff
	MOVWU 8(R11), R4
	ADD  R4, R1, R4
	MOVWU const_hkObjCount(R4), R7
	CMP  $3, R7
	BLO  handoff
	// R16, R13 and R14: the array, cursor and kind boxes; a values kind only.
	ADD  $const_hkForOfArrayKeys, R15, R6
	ITERSLOT(0, 0, R16)
	ITERSLOT(24, 4, R13)
	ITERSLOT(48, 8, R14)
	LDP  const_hkBody(R14), (R7, R8)
	ORR  R7, R8, R7
	CBNZ R7, handoff
	MOVD ZR, R14
	MOVD const_hkBody(R13), R7
	CBNZ R7, handoff
	FMOVD (const_hkBody+8)(R13), F0
	FCVTZUD F0, R6
	MOVD const_hkBody(R16), R7
	CMP  $const_hkKindUndef, R7
	BNE  array
	MOVD ZR, R13
	B    alloc
array:
	// R3: the array's elements, R6 the cursor.
	CMP  $const_hkKindObject, R7
	BNE  handoff
	MOVWU (const_hkBody+8)(R16), R7
	ADD  R7, R1, R7
	MOVWU const_hkObjInt(R7), R3
	CBZ  R3, handoff
	ADD  R3, R1, R3
	MOVBU (R3), R7
	CMP  $const_hkTagElements, R7
	BNE  handoff
	MOVWU const_hkElemLength(R3), R7
	MOVWU const_hkElemCap(R3), R8
	CMP  R8, R7
	BHI  handoff
	CMP  R7, R6
	BHS  alloc
	SUB  R6, R7, R5
	MOVD $const_hkSpreadMax, R8
	CMP  R8, R5
	BHI  handoff
	MOVBU const_hkElemFmt(R3), R14
	CMP  $const_hkElemFmtDouble, R14
	BEQ  alloc
	CMP  $const_hkElemHoley, R14
	BHI  handoff
	BNE  alloc
	ADD  R6<<4, R3, R7
	ADD  $const_hkElemSlots, R7, R7
	MOVD R5, R8
scan:
	CBZ  R8, alloc
	MOVD (R7), R9
	CMP  $const_hkKindMissing, R9
	BEQ  handoff
	CMP  $const_hkKindElemDesc, R9
	BEQ  handoff
	CMP  $const_hkKindSmi, R9
	BEQ  handoff
	ADD  $16, R7, R7
	SUB  $1, R8, R8
	B    scan
alloc:
	// R8: the new array, R9 its elements cell, R7 the cell's size, R4 its address.
	LSL  $4, R5, R7
	ADD  $const_hkElemCellBase, R7, R7
rebump:
	MOVD const_hkHeapNext(R1), R8
	ADD  $const_hkExoObjTotal, R8, R9
	ADD  R7, R9, R4
	MOVD const_hkHeapLimit(R1), R11
	CMP  R11, R4
	BHI  refill
	MOVD R4, const_hkHeapNext(R1)
	ADD  R8, R1, R4
	MOVD $const_hkExoObjHeader, R11
	MOVD R11, (R4)
	STP  (ZR, ZR), 8(R4)
	MOVD ZR, 24(R4)
	MOVD ZR, const_hkEntriesStart(R4)
	MOVWU const_hkArrayProto(R1), R11
	MOVW R11, const_hkObjProto(R4)
	MOVW R9, const_hkObjInt(R4)
	ADD  R9, R1, R4
	AND  $const_hkElemHoley, R14, R11
	LSL  $24, R11, R11
	ORR  $const_hkTagElements, R11, R11
	ORR  R7<<32, R11, R11
	MOVD R11, (R4)
	ORR  R5<<32, R5, R11
	MOVD R11, 8(R4)
	MOVD ZR, 16(R4)
	CBZ  R5, finish
	// R7: the first value's slot; the iterator finished before the copy (nothing can hand off now).
	CMP  $const_hkElemFmtDouble, R14
	BEQ  from8
	ADD  R6<<4, R3, R7
	ADD  $const_hkElemSlots, R7, R7
	B    finish
from8:
	ADD  R6<<3, R3, R7
	ADD  $const_hkElemSlots8, R7, R7
finish:
	CBZ  R13, copy
	CBZ  R5, release
	ADD  R5, R6, R6
	UCVTFD R6, F0
	FMOVD F0, R6
	STP  (ZR, R6), const_hkBody(R13)
release:
	MOVD $const_hkKindUndef, R6
	STP  (R6, ZR), const_hkBody(R16)
copy:
	ADD  $const_hkElemSlots, R4, R4
	CMP  $const_hkElemFmtDouble, R14
	BEQ  c8
c16:
	CBZ  R5, done
	LDP.P 16(R7), (R6, R13)
	STP.P (R6, R13), 16(R4)
	SUB  $1, R5, R5
	B    c16
c8:
	CBZ  R5, done
	MOVD.P 8(R7), R6
	STP.P (ZR, R6), 16(R4)
	SUB  $1, R5, R5
	B    c8
done:
	MOVD $const_hkKindObject, R6
	STP  (R6, R8), (R10)
	MOVD $const_hkKindBool, R6
	MOVD $1, R7
	STP  (R6, R7), (R12)
	JMP  (R17)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

TEXT ·handSetForEach(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $(5|const_hkTagSetTable<<8), R16
	B    ·handTable(SB)

TEXT ·handMapForEach(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $(5|const_hkTagMapTable<<8), R16
	B    ·handTable(SB)

// handIsInteger: Number.isInteger(x), x undefined when not passed: for a Number whether it is finite
// with no fraction (x - trunc(x) is 0, NaN for an infinity), false for a Boolean, String, undefined,
// null, object or function. The answer goes to out slot 0. Any other kind hands the call off.
TEXT ·handIsInteger(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $const_hkKindUndef, R4
	MOVD ZR, R5
	LSR  $32, R9, R6
	ANDS $0xFFFF, R6, R6
	BEQ  kind
	LDP  32(R3), (R4, R5)
kind:
	MOVD ZR, R7
	CBZ  R4, number
	CMP  $const_hkKindFunction, R4
	BHI  handoff
	B    answer
number:
	FMOVD R5, F0
	FRINTZD F0, F1
	FSUBD F1, F0, F2
	FCMPD $(0.0), F2
	CSET EQ, R7
answer:
	MOVD const_hkStackSP(R1), R4
	ADD  R4, R1, R4
	ADD  $const_hkFrameHeader, R4, R4
	MOVD $const_hkKindBool, R6
	STP  (R6, R7), (R4)
	JMP  (R17)
handoff:
	HANDOFF

// handStrValueOf: String.prototype.toString and valueOf of a String this: the this itself, in out
// slot 0. A String object and any other this hand the call off.
TEXT ·handStrValueOf(SB), NOSPLIT|NOFRAME, $0-0
	LDP  (R3), (R4, R5)
	CMP  $const_hkKindString, R4
	BNE  handoff
	MOVD const_hkStackSP(R1), R6
	ADD  R6, R1, R6
	ADD  $const_hkFrameHeader, R6, R6
	STP  (R4, R5), (R6)
	JMP  (R17)
handoff:
	HANDOFF

TEXT ·handStrSlice(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $0, R16
	B    ·handStrRange(SB)

TEXT ·handStrSubstring(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $1, R16
	B    ·handStrRange(SB)

TEXT ·handStrTrim(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $2, R16
	B    ·handStrRange(SB)

TEXT ·handStrTrimStart(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $3, R16
	B    ·handStrRange(SB)

TEXT ·handStrTrimEnd(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $4, R16
	B    ·handStrRange(SB)

TEXT ·handStrToUpper(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $5, R16
	B    ·handStrRange(SB)

// handStrRange: String.prototype.slice (R16 0) or substring (1) of a string this, flat or a flattened
// rope, whose bytes are ASCII (an unknown string's classified once, in its Aux), between Number
// positions (a start not passed or undefined is 0, an end the length), truncated (NaN to 0): slice's
// counted from the end when negative, substring's clamped to the string and put in order; or trim (2),
// trimStart (3) or trimEnd (4), the range without the white space (ASCII's: 9 to 13 and 32) at its
// ends; or toUpperCase (5), whose copy has each letter a to z less 32. The whole string is this itself; any other range a new flat ASCII string of its bytes, bumped
// from the allocation buffer. A non-ASCII string, a rope, a position to coerce and a full buffer hand
// off.
TEXT ·handStrRange(SB), NOSPLIT|NOFRAME, $0-0
	MOVD (R3), R4
	CMP  $const_hkKindString, R4
	BNE  handoff
	MOVWU 8(R3), R4
	ADD  R4, R1, R4
	MOVBU (R4), R5
	CMP  $const_hkTagConsString, R5
	BNE  flat
	MOVWU const_hkConsRight(R4), R5
	CBNZ R5, handoff
	MOVWU const_hkConsLeft(R4), R5
	ADD  R5, R1, R4
flat:
	MOVHU const_hkStrAux(R4), R5
	AND  $const_hkAsciiMask, R5, R6
	CMP  $const_hkAsciiYes, R6
	BEQ  ascii
	CBNZ R6, handoff
	MOVWU const_hkBody(R4), R7
	CMP  $const_hkScanMax, R7
	BHI  handoff
	ADD  $const_hkStrBytes, R4, R8
scan:
	CMP  $8, R7
	BLO  scantail
	MOVD.P 8(R8), R10
	TST  $0x8080808080808080, R10
	BNE  nonascii
	SUB  $8, R7, R7
	B    scan
scantail:
	CBZ  R7, isascii
	MOVBU.P 1(R8), R10
	TBNZ $7, R10, nonascii
	SUB  $1, R7, R7
	B    scantail
nonascii:
	ORR  $const_hkAsciiNo, R5, R5
	MOVH R5, const_hkStrAux(R4)
	B    handoff
isascii:
	ORR  $const_hkAsciiYes, R5, R5
	MOVH R5, const_hkStrAux(R4)
ascii:
	// R7: the length (more than hkScanMax bytes is left to Go); R10 the start, R11 the end.
	MOVWU const_hkBody(R4), R7
	CMP  $const_hkScanMax, R7
	BHI  handoff
	MOVD ZR, R10
	MOVD R7, R11
	CMP  $5, R16
	BEQ  upper
	CMP  $2, R16
	BHS  trim
	LSR  $32, R9, R5
	AND  $0xFFFF, R5, R5
	CBZ  R5, order
	MOVD 32(R3), R6
	CMP  $const_hkKindUndef, R6
	BEQ  end
	CBNZ R6, handoff
	FMOVD 40(R3), F0
	FCVTZSD F0, R10
end:
	CMP  $1, R5
	BEQ  order
	MOVD 48(R3), R6
	CMP  $const_hkKindUndef, R6
	BEQ  order
	CBNZ R6, handoff
	FMOVD 56(R3), F0
	FCVTZSD F0, R11
order:
	CBNZ R16, substring
	// slice: a negative position counts from the end (at least 0), a positive one at most the length.
	TBZ  $63, R10, spos
	ADDS R7, R10, R10
	CSEL MI, ZR, R10, R10
	B    send
spos:
	CMP  R7, R10
	CSEL HI, R7, R10, R10
send:
	TBZ  $63, R11, epos
	ADDS R7, R11, R11
	CSEL MI, ZR, R11, R11
	B    sized
epos:
	CMP  R7, R11
	CSEL HI, R7, R11, R11
	B    sized
upper:
	// No lower-case letter: the whole string, this itself.
	ADD  $const_hkStrBytes, R4, R8
	MOVD R7, R15
uscan:
	CBZ  R15, sized
	MOVBU.P 1(R8), R6
	SUB  $97, R6, R6
	CMP  $26, R6
	BLO  ucopy
	SUB  $1, R15, R15
	B    uscan
ucopy:
	// R12: the bytes; R13 the cell's size; R14 the cell; R15 where its bytes go.
	MOVD R7, R12
	ADD  $(const_hkStrCellBase+7), R12, R13
	AND  $0xFFFFFFFFFFFFFFF8, R13, R13
rebump:
	MOVD const_hkHeapNext(R1), R14
	ADD  R13, R14, R15
	MOVD const_hkHeapLimit(R1), R6
	CMP  R6, R15
	BHI  refill
	MOVD R15, const_hkHeapNext(R1)
	ADD  R14, R1, R15
	MOVD $const_hkStrHeader, R6
	ORR  R13<<32, R6, R6
	MOVD R6, (R15)
	ORR  R12<<32, R12, R6
	MOVD R6, 8(R15)
	ADD  $const_hkStrCellBase, R15, R15
	ADD  $const_hkStrBytes, R4, R8
ucase:
	CBZ  R12, done
	MOVBU.P 1(R8), R6
	SUB  $97, R6, R10
	CMP  $26, R10
	BHS  ukeep
	SUB  $32, R6, R6
ukeep:
	MOVB.P R6, 1(R15)
	SUB  $1, R12, R12
	B    ucase
trim:
	ADD  $const_hkStrBytes, R4, R8
	CMP  $4, R16
	BEQ  tend
tstart:
	CMP  R11, R10
	BHS  tend
	MOVBU (R8)(R10), R6
	CMP  $32, R6
	BEQ  tsnext
	SUB  $9, R6, R6
	CMP  $5, R6
	BHS  tend
tsnext:
	ADD  $1, R10, R10
	B    tstart
tend:
	CMP  $3, R16
	BEQ  sized
tloop:
	CMP  R11, R10
	BHS  sized
	SUB  $1, R11, R6
	MOVBU (R8)(R6), R6
	CMP  $32, R6
	BEQ  tenext
	SUB  $9, R6, R6
	CMP  $5, R6
	BHS  sized
tenext:
	SUB  $1, R11, R11
	B    tloop
substring:
	CMP  $0, R10
	CSEL LT, ZR, R10, R10
	CMP  R7, R10
	CSEL GT, R7, R10, R10
	CMP  $0, R11
	CSEL LT, ZR, R11, R11
	CMP  R7, R11
	CSEL GT, R7, R11, R11
	CMP  R11, R10
	BLE  sized
	MOVD R10, R6
	MOVD R11, R10
	MOVD R6, R11
sized:
	CMP  R10, R11
	CSEL LT, R10, R11, R11
	// The whole string: this itself.
	CBNZ R10, cut
	CMP  R7, R11
	BNE  cut
	OUTSLOT(R6)
	LDP  (R3), (R12, R13)
	STP  (R12, R13), (R6)
	JMP  (R17)
cut:
	// R12: the bytes; R13 the cell's size; R14 the cell; R15 where its bytes go.
	SUB  R10, R11, R12
	ADD  $(const_hkStrCellBase+7), R12, R13
	AND  $0xFFFFFFFFFFFFFFF8, R13, R13
rebump2:
	MOVD const_hkHeapNext(R1), R14
	ADD  R13, R14, R15
	MOVD const_hkHeapLimit(R1), R6
	CMP  R6, R15
	BHI  refill2
	MOVD R15, const_hkHeapNext(R1)
	ADD  R14, R1, R15
	MOVD $const_hkStrHeader, R6
	ORR  R13<<32, R6, R6
	MOVD R6, (R15)
	ORR  R12<<32, R12, R6
	MOVD R6, 8(R15)
	ADD  $const_hkStrCellBase, R15, R15
	ADD  $const_hkStrBytes, R4, R8
	ADD  R10, R8, R8
copy8:
	CMP  $8, R12
	BLO  copy1
	MOVD.P 8(R8), R6
	MOVD.P R6, 8(R15)
	SUB  $8, R12, R12
	B    copy8
copy1:
	CBZ  R12, done
	MOVBU.P 1(R8), R6
	MOVB.P R6, 1(R15)
	SUB  $1, R12, R12
	B    copy1
done:
	OUTSLOT(R6)
	MOVD $const_hkKindString, R12
	STP  (R12, R14), (R6)
	JMP  (R17)
refill:
	REFILL(rebump)
	B    handoff
refill2:
	REFILL(rebump2)
handoff:
	HANDOFF

// handNumToString: Number.prototype.toString(radix) of a Number this that is an integer of magnitude
// below 2^53, radix a Number integer from 2 to 36: its digits (letters past 9 in lower case) after a
// '-' when negative (-0 is "0"), a new flat ASCII string bumped from the allocation buffer. A fraction,
// a non-finite number, a Number object, no radix or any other one and a full buffer hand off. R6: the
// radix, R7 the value, R8 its magnitude.
TEXT ·handNumToString(SB), NOSPLIT|NOFRAME, $0-0
	MOVD (R3), R4
	CBNZ R4, handoff
	LSR  $32, R9, R5
	ANDS $0xFFFF, R5, R5
	BEQ  handoff
	MOVD 32(R3), R4
	CBNZ R4, handoff
	FMOVD 40(R3), F0
	FCVTZSD F0, R6
	SCVTFD R6, F1
	FCMPD F0, F1
	BNE  handoff
	CMP  $2, R6
	BLT  handoff
	CMP  $36, R6
	BGT  handoff
	FMOVD 8(R3), F0
	FCVTZSD F0, R7
	SCVTFD R7, F1
	FCMPD F0, F1
	BNE  handoff
	CMP  $0, R7
	CNEG LT, R7, R8
	MOVD $(1<<53), R10
	CMP  R10, R8
	BHS  handoff
	// R10: the digits.
	MOVD $1, R10
	MOVD R8, R11
count:
	UDIV R6, R11, R11
	CBZ  R11, counted
	ADD  $1, R10, R10
	B    count
counted:
	// R12: the length, the digits and a sign; R13 the cell's size; R14 the cell; R15 past its bytes.
	MOVD R10, R12
	CMP  $0, R7
	CINC LT, R12, R12
	ADD  $(const_hkStrCellBase+7), R12, R13
	AND  $0xFFFFFFFFFFFFFFF8, R13, R13
rebump:
	MOVD const_hkHeapNext(R1), R14
	ADD  R13, R14, R15
	MOVD const_hkHeapLimit(R1), R4
	CMP  R4, R15
	BHI  refill
	MOVD R15, const_hkHeapNext(R1)
	ADD  R14, R1, R15
	MOVD $const_hkStrHeader, R4
	ORR  R13<<32, R4, R4
	MOVD R4, (R15)
	ORR  R12<<32, R12, R4
	MOVD R4, 8(R15)
	ADD  $const_hkStrCellBase, R15, R15
	ADD  R12, R15, R15
fill:
	UDIV R6, R8, R11
	MSUB R6, R8, R11, R4
	ADD  $48, R4, R4
	CMP  $57, R4
	BLS  digit
	ADD  $39, R4, R4
digit:
	MOVB.W R4, -1(R15)
	MOVD R11, R8
	CBNZ R8, fill
	CMP  $0, R7
	BGE  done
	MOVD $45, R4
	MOVB.W R4, -1(R15)
done:
	OUTSLOT(R4)
	MOVD $const_hkKindString, R5
	STP  (R5, R14), (R4)
	JMP  (R17)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handObjectKeys: Object.keys(o), handNewArray's selector 2 (OpEnumKeys) for the call's argument with
// no walk up the chain (bit 50): a plain object with only its direct block and no index key answers
// its own enumerable string keys in order, in an array of the running realm's Array.prototype, so the
// running realm must be the function's own (the realm number its flags hold, plus one, as
// sameRealmHostCell reads it): a call from another realm hands off. R11: the argument's slot, R10 out
// slot 0.
TEXT ·handObjectKeys(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $32, R9, R4
	ANDS $0xFFFF, R4, R4
	BEQ  handoff
	MOVWU 24(R3), R5
	ADD  R5, R1, R5
	MOVWU const_hkObjInt(R5), R5
	ADD  R5, R1, R5
	MOVWU const_hkFuncFlags(R5), R6
	LSR  $const_hkFuncRealmShift, R6, R6
	AND  $0xFF, R6, R6
	MOVBU const_hkRealm(R1), R7
	ADD  $1, R7, R7
	CMP  R7, R6
	BNE  handoff
	ADD  $32, R3, R11
	OUTSLOT(R10)
	MOVD $(3<<49), R9
	B    ·handNewArray(SB)
handoff:
	HANDOFF

// handParseInt: parseInt(string, radix) of a String, flat or a flattened rope, that starts with an
// optional sign and 1 to 15 decimal digits, radix not passed, undefined, +0 or 10: the digits up to the
// first byte that is not one, as a Number (-0 for "-0"). A leading "0x" or "0X" without a radix 10, white
// space or anything else first, more digits, any other radix and any other argument hand off. R6: 1
// while "0x" would read as hex; R10 1 for a '-'; R11 the value, R12 the digits.
TEXT ·handParseInt(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $32, R9, R5
	AND  $0xFFFF, R5, R5
	CBZ  R5, handoff
	MOVD $1, R6
	CMP  $1, R5
	BEQ  str
	MOVD 48(R3), R7
	CMP  $const_hkKindUndef, R7
	BEQ  str
	CBNZ R7, handoff
	MOVD 56(R3), R7
	CBZ  R7, str
	MOVD $0x4024000000000000, R8
	CMP  R8, R7
	BNE  handoff
	MOVD ZR, R6
str:
	MOVD 32(R3), R7
	CMP  $const_hkKindString, R7
	BNE  handoff
	MOVWU 40(R3), R4
	ADD  R4, R1, R4
	MOVBU (R4), R5
	CMP  $const_hkTagConsString, R5
	BNE  flat
	MOVWU const_hkConsRight(R4), R5
	CBNZ R5, handoff
	MOVWU const_hkConsLeft(R4), R5
	ADD  R5, R1, R4
flat:
	// R7: the bytes left, R8 the next one.
	MOVWU const_hkBody(R4), R7
	ADD  $const_hkStrBytes, R4, R8
	MOVD ZR, R10
	CBZ  R7, handoff
	MOVBU (R8), R5
	CMP  $45, R5
	BEQ  minus
	CMP  $43, R5
	BNE  prefix
	B    sign
minus:
	MOVD $1, R10
sign:
	ADD  $1, R8, R8
	SUB  $1, R7, R7
	CBZ  R7, handoff
prefix:
	CBZ  R6, digits
	MOVBU (R8), R5
	CMP  $48, R5
	BNE  digits
	CMP  $2, R7
	BLO  digits
	MOVBU 1(R8), R5
	ORR  $0x20, R5, R5
	CMP  $120, R5
	BEQ  handoff
digits:
	MOVD ZR, R11
	MOVD ZR, R12
	MOVD $10, R13
dloop:
	CBZ  R7, dend
	MOVBU (R8), R5
	SUB  $48, R5, R5
	CMP  $10, R5
	BHS  dend
	MADD R13, R5, R11, R11
	ADD  $1, R12, R12
	CMP  $15, R12
	BHI  handoff
	ADD  $1, R8, R8
	SUB  $1, R7, R7
	B    dloop
dend:
	CBZ  R12, handoff
	SCVTFD R11, F0
	CBZ  R10, answer
	FNEGD F0, F0
answer:
	OUTSLOT(R4)
	MOVD ZR, (R4)
	FMOVD F0, 8(R4)
	JMP  (R17)
handoff:
	HANDOFF

// handArrayJoin: Array.prototype.join(separator) of an array (its internal cell an elements cell of
// 16-byte slots, its length within the capacity) whose elements are all strings, undefined or null,
// the separator a string or not passed or undefined (","), every string flat or a flattened rope of
// ASCII bytes known as such: a single string element is the answer itself; otherwise the parts (an
// undefined or null element empty) between separators are copied into a new flat ASCII string bumped
// from the allocation buffer. No element is read through the prototype chain and no user code runs.
// A hole, an element descriptor, any other element or separator, a non-ASCII, unclassified or
// unflattened string, more than hkTemplateFlat elements, a result of hkTemplateFlat bytes or more and a
// full buffer hand off. R12: the
// separator's length, R13 its first byte, R5 its bytes; R4 the first slot, R7 the elements.
TEXT ·handArrayJoin(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $1, R12
	MOVD $44, R13
	LSR  $32, R9, R4
	AND  $0xFFFF, R4, R4
	CBZ  R4, this
	MOVD 32(R3), R4
	CMP  $const_hkKindUndef, R4
	BEQ  this
	CMP  $const_hkKindString, R4
	BNE  handoff
	MOVWU 40(R3), R4
	ADD  R4, R1, R4
	MOVBU (R4), R6
	CMP  $const_hkTagConsString, R6
	BNE  sflat
	MOVWU const_hkConsRight(R4), R6
	CBNZ R6, handoff
	MOVWU const_hkConsLeft(R4), R6
	ADD  R6, R1, R4
sflat:
	MOVHU const_hkStrAux(R4), R6
	AND  $const_hkAsciiMask, R6, R6
	CMP  $const_hkAsciiYes, R6
	BNE  handoff
	MOVWU const_hkBody(R4), R12
	ADD  $const_hkStrBytes, R4, R5
	MOVBU (R5), R13
this:
	MOVD (R3), R4
	CMP  $const_hkKindObject, R4
	BNE  handoff
	MOVWU 8(R3), R4
	ADD  R4, R1, R4
	MOVWU const_hkObjInt(R4), R4
	CBZ  R4, handoff
	ADD  R4, R1, R4
	MOVBU (R4), R6
	CMP  $const_hkTagElements, R6
	BNE  handoff
	MOVWU const_hkElemLength(R4), R7
	MOVWU const_hkElemCap(R4), R6
	CMP  R6, R7
	BHI  handoff
	CMP  $const_hkTemplateFlat, R7
	BHI  handoff
	MOVBU const_hkElemFmt(R4), R6
	MOVD $const_hkElemStride8, R8
	TST  R8, R6
	BNE  handoff
	ADD  $const_hkElemSlots, R4, R4
	// The parts' bytes in R10: R14 the slot, R15 the elements left.
	MOVD ZR, R10
	MOVD R4, R14
	MOVD R7, R15
measure:
	CBZ  R15, measured
	LDP.P 16(R14), (R6, R8)
	CMP  $const_hkKindString, R6
	BEQ  mstr
	CMP  $const_hkKindUndef, R6
	BEQ  mnext
	CMP  $const_hkKindNull, R6
	BEQ  mnext
	B    handoff
mstr:
	ADD  R8, R1, R8
	MOVBU (R8), R6
	CMP  $const_hkTagConsString, R6
	BNE  mflat
	MOVWU const_hkConsRight(R8), R6
	CBNZ R6, handoff
	MOVWU const_hkConsLeft(R8), R6
	ADD  R6, R1, R8
mflat:
	MOVHU const_hkStrAux(R8), R6
	AND  $const_hkAsciiMask, R6, R6
	CMP  $const_hkAsciiYes, R6
	BNE  handoff
	MOVWU const_hkBody(R8), R6
	ADD  R6, R10, R10
mnext:
	SUB  $1, R15, R15
	B    measure
measured:
	CMP  $1, R7
	BNE  total
	LDP  (R4), (R6, R8)
	CMP  $const_hkKindString, R6
	BNE  total
	OUTSLOT(R9)
	STP  (R6, R8), (R9)
	JMP  (R17)
total:
	CBZ  R7, sized
	SUB  $1, R7, R6
	MADD R12, R10, R6, R10
sized:
	CMP  $const_hkTemplateFlat, R10
	BHS  handoff
	// R6: the cell's size, R11 the cell, R14 where the bytes go.
	ADD  $(const_hkStrCellBase+7), R10, R6
	AND  $0xFFFFFFFFFFFFFFF8, R6, R6
rebump:
	MOVD const_hkHeapNext(R1), R11
	ADD  R6, R11, R14
	MOVD const_hkHeapLimit(R1), R8
	CMP  R8, R14
	BHI  refill
	MOVD R14, const_hkHeapNext(R1)
	ADD  R11, R1, R14
	MOVD $const_hkStrHeader, R8
	ORR  R6<<32, R8, R8
	MOVD R8, (R14)
	ORR  R10<<32, R10, R8
	MOVD R8, 8(R14)
	ADD  $const_hkStrCellBase, R14, R14
	MOVD R7, R15
	CBZ  R15, done
	B    part
sep:
	CBZ  R12, part
	CMP  $1, R12
	BNE  seplong
	MOVB.P R13, 1(R14)
	B    part
seplong:
	MOVD R5, R8
	MOVD R12, R16
sepcopy:
	MOVBU.P 1(R8), R6
	MOVB.P R6, 1(R14)
	SUB  $1, R16, R16
	CBNZ R16, sepcopy
part:
	LDP.P 16(R4), (R6, R8)
	CMP  $const_hkKindString, R6
	BNE  pnext
	ADD  R8, R1, R8
	MOVBU (R8), R6
	CMP  $const_hkTagConsString, R6
	BNE  pflat
	MOVWU const_hkConsLeft(R8), R6
	ADD  R6, R1, R8
pflat:
	MOVWU const_hkBody(R8), R16
	ADD  $const_hkStrBytes, R8, R8
pcopy8:
	CMP  $8, R16
	BLO  pcopy1
	MOVD.P 8(R8), R6
	MOVD.P R6, 8(R14)
	SUB  $8, R16, R16
	B    pcopy8
pcopy1:
	CBZ  R16, pnext
	MOVBU.P 1(R8), R6
	MOVB.P R6, 1(R14)
	SUB  $1, R16, R16
	B    pcopy1
pnext:
	SUB  $1, R15, R15
	CBNZ R15, sep
done:
	OUTSLOT(R9)
	MOVD $const_hkKindString, R6
	STP  (R6, R11), (R9)
	JMP  (R17)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handPromiseCatch: Promise.prototype.catch(onRejected) on a promise handPromiseThen takes, whose
// Invoke(promise, "then", undefined, onRejected) the protector makes %Promise.prototype.then%'s
// (the receiver has no own property, its prototype then's own): handPromiseThen with R9's bit 63
// telling it the argument is the onRejected handler.
TEXT ·handPromiseCatch(SB), NOSPLIT|NOFRAME, $0-0
	ORR  $0x8000000000000000, R9, R9
	B    ·handPromiseThen(SB)

// handPromiseResolve: Promise.resolve(x) with this the %Promise% of the function's data (%Promise%,
// %Promise.prototype%) while the running realm's promise protector holds for that prototype: a plain
// promise x of the realm (no own property, so its constructor is the data property %Promise%) is
// x; a primitive x (undefined when not passed) a new promise of %Promise.prototype% fulfilled with
// it, its object and cell bumped from the allocation buffer. An object no then is known of, a full
// buffer and anything else hand off.
TEXT ·handPromiseResolve(SB), NOSPLIT|NOFRAME, $0-0
	FASTDATA(R4, 2, R5)
	MOVD (R3), R5
	CMP  $const_hkKindFunction, R5
	BNE  handoff
	MOVWU 8(R3), R5
	MOVWU const_hkElemCellBase+8(R4), R6
	CMP  R6, R5
	BNE  handoff
	// R7: the realm's %Promise.prototype%.
	MOVWU const_hkPromiseProto(R1), R7
	CBZ  R7, handoff
	MOVWU const_hkElemCellBase+24(R4), R6
	CMP  R6, R7
	BNE  handoff
	// R10, R11: x.
	MOVD $const_hkKindUndef, R10
	MOVD ZR, R11
	LSR  $32, R9, R5
	ANDS $0xFFFF, R5, R5
	BEQ  prim
	LDP  32(R3), (R10, R11)
	CMP  $const_hkKindFunction, R10
	BEQ  handoff
	CMP  $const_hkKindObject, R10
	BNE  prim
	ADD  R11, R1, R5
	MOVWU const_hkObjProto(R5), R6
	CMP  R6, R7
	BNE  handoff
	MOVWU const_hkObjCount(R5), R6
	CBNZ R6, handoff
	MOVWU const_hkObjInt(R5), R6
	CBZ  R6, handoff
	ADD  R6, R1, R6
	MOVBU (R6), R6
	CMP  $const_hkTagPromise, R6
	BNE  handoff
	OUTSLOT(R6)
	STP  (R10, R11), (R6)
	JMP  (R17)
prim:
	// R13: the promise's object, R15 its cell.
rebump:
	MOVD const_hkHeapNext(R1), R13
	ADD  $const_hkExoObjTotal, R13, R15
	ADD  $const_hkPromTotal, R15, R6
	MOVD const_hkHeapLimit(R1), R5
	CMP  R5, R6
	BHI  refill
	MOVD R6, const_hkHeapNext(R1)
	ADD  R13, R1, R4
	MOVD $const_hkExoObjHeader, R6
	MOVD R6, (R4)
	STP  (ZR, ZR), 8(R4)
	MOVD ZR, 24(R4)
	MOVD ZR, const_hkEntriesStart(R4)
	MOVW R7, const_hkObjProto(R4)
	MOVW R15, const_hkObjInt(R4)
	// The cell: fulfilled with x, its list empty, its object R13.
	ADD  R15, R1, R4
	MOVD $const_hkPromHeader, R6
	MOVD R6, (R4)
	MOVD $const_hkPromFulfilled, R6
	LSL  $32, R13, R5
	STP  (R6, R5), 8(R4)
	STP  (R10, R11), 24(R4)
	OUTSLOT(R6)
	MOVD $const_hkKindObject, R5
	STP  (R5, R13), (R6)
	JMP  (R17)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handResolveFn: a call of a promise resolving function, a bound function over the promise and its
// [[AlreadyResolved]] box whose target value.FuncFlagPromiseResolve or FuncFlagPromiseReject marks
// (handCall's bound arm: R4 the bound cell, R13 its arguments' elements, R12 their count, R6 the
// target's function cell), as hostResolveCapability and hostRejectCapability answer it: the box
// checked and set, the promise settled with the argument (undefined when not passed) and its reactions
// joining the job queue, the answer undefined; a resolve with a plain promise queues its
// PromiseResolveThenableJob. A resolve with any other object (its then is read), a reject of
// a promise not yet handled (the host's rejection tracking), promise hooks (no protector) and a
// promise or queue tail an old cell outside the remembered set (mem.Barrier) hand off.
TEXT ·handResolveFn(SB), NOSPLIT|NOFRAME, $0-0
	MOVWU const_hkPromiseProto(R1), R7
	CBZ  R7, handoff
	// R15: the state the function settles with.
	MOVWU const_hkFuncFlags(R6), R7
	MOVD $const_hkPromFulfilled, R15
	TST  $const_hkFuncPromiseResolve, R7
	BNE  args
	MOVD $const_hkPromRejected, R15
args:
	CMP  $2, R12
	BNE  handoff
	MOVBU const_hkElemFmt(R13), R7
	TST  $const_hkElemStride8, R7
	BNE  handoff
	MOVD const_hkElemCellBase(R13), R7
	CMP  $const_hkKindObject, R7
	BNE  handoff
	// R8: the promise's cell, R5 its address, R10 its tag word.
	MOVWU const_hkElemCellBase+8(R13), R7
	ADD  R7, R1, R7
	MOVWU const_hkObjInt(R7), R8
	CBZ  R8, handoff
	ADD  R8, R1, R5
	MOVWU (R5), R10
	AND  $0xFF, R10, R7
	CMP  $const_hkTagPromise, R7
	BNE  handoff
	// R14: the box's address.
	MOVD const_hkElemCellBase+16(R13), R7
	CMP  $const_hkKindBox, R7
	BNE  handoff
	MOVWU const_hkElemCellBase+24(R13), R14
	ADD  R14, R1, R14
	MOVD const_hkBody(R14), R7
	CMP  $const_hkKindBool, R7
	BNE  handoff
	// R11, R12: the argument.
	MOVD $const_hkKindUndef, R11
	MOVD ZR, R12
	LSR  $32, R9, R7
	ANDS $0xFFFF, R7, R7
	BEQ  value
	LDP  32(R3), (R11, R12)
value:
	MOVD const_hkBody+8(R14), R7
	CBZ  R7, unresolved
	// Called after its promise was resolved: a promise reject callback hears of that in Go.
	MOVBU const_hkRejectCallback(R1), R7
	CBNZW R7, handoff
	B    answer
unresolved:
	MOVWU const_hkPromState(R5), R7
	CBNZW R7, flip
	CMP  $const_hkPromFulfilled, R15
	BNE  rejecting
	CMP  $const_hkKindObject, R11
	BEQ  adopt
	CMP  $const_hkKindFunction, R11
	BEQ  handoff
	B    barrier
adopt:
	// resolve(v), v a plain promise of the running realm other than the promise: Get(v, "then") is
	// the intrinsic then (the protector), which the target's data holds; resolvePromise's
	// PromiseResolveThenableJob, a reaction joining the job queue, the promise left pending.
	MOVWU const_hkElemCellBase+8(R13), R7
	CMPW R7, R12
	BEQ  handoff
	ADD  R12, R1, R7
	MOVWU const_hkPromiseProto(R1), R10
	MOVWU const_hkObjProto(R7), R4
	CMPW R10, R4
	BNE  handoff
	MOVWU const_hkObjCount(R7), R4
	CBNZW R4, handoff
	MOVWU const_hkObjInt(R7), R4
	CBZW R4, handoff
	ADD  R4, R1, R4
	MOVBU (R4), R4
	CMP  $const_hkTagPromise, R4
	BNE  handoff
	// R6: the target's data's elements, its then first.
	MOVWU const_hkFastData(R6), R6
	CBZW R6, handoff
	ADD  R6, R1, R6
	MOVWU const_hkObjInt(R6), R6
	CBZW R6, handoff
	ADD  R6, R1, R6
	MOVD const_hkElemCellBase(R6), R7
	CMP  $const_hkKindFunction, R7
	BNE  handoff
	// R13: the job queue's tail, young or remembered.
	MOVWU const_hkJobTail(R1), R13
	CBZW R13, rnew
	ADD  R13, R1, R7
	MOVBU const_hkGCFlags(R7), R7
	TBZ  $const_hkOldBit, R7, rnew
	TBZ  $const_hkRememberedBit, R7, handoff
rnew:
	// R4: the reaction, R10 its address: of no source, settling the promise, then and v its
	// handlers' words, the continuation data current.
rebump:
	MOVD const_hkHeapNext(R1), R4
	ADD  $const_hkReactTotal, R4, R7
	MOVD const_hkHeapLimit(R1), R10
	CMP  R10, R7
	BHI  refill
	MOVD R7, const_hkHeapNext(R1)
	ADD  R4, R1, R10
	MOVD $const_hkReactHeader, R7
	MOVD R7, (R10)
	MOVD $const_hkReactResolveThenable, R7
	LSL  $32, R8, R15
	STP  (R7, R15), 8(R10)
	MOVD ZR, 24(R10)
	LDP  const_hkElemCellBase(R6), (R7, R15)
	STP  (R7, R15), const_hkReactFulfill(R10)
	STP  (R11, R12), const_hkReactReject(R10)
	LDP  const_hkContinuation(R1), (R7, R15)
	STP  (R7, R15), const_hkReactCtx(R10)
	CBNZW R13, rlink
	MOVW R4, const_hkJobHead(R1)
	B    rtail
rlink:
	ADD  R13, R1, R7
	MOVW R4, const_hkReactNext(R7)
rtail:
	MOVW R4, const_hkJobTail(R1)
	B    flip
rejecting:
	MOVD $const_hkPromHandled, R7
	TST  R7, R10
	BEQ  handoff
barrier:
	// The promise young or remembered; R4 its reactions' head, R13 the job queue's tail, young or
	// remembered when they join it.
	ADD  R8, R1, R7
	MOVBU const_hkGCFlags(R7), R7
	TBZ  $const_hkOldBit, R7, pyoung
	MOVBU const_hkGCFlags(R5), R4
	TBZ  $const_hkRememberedBit, R4, handoff
pyoung:
	MOVWU const_hkPromHead(R5), R4
	MOVWU const_hkJobTail(R1), R13
	CBZ  R4, commit
	CBZ  R13, commit
	ADD  R13, R1, R6
	MOVBU const_hkGCFlags(R6), R6
	TBZ  $const_hkOldBit, R6, commit
	TBZ  $const_hkRememberedBit, R6, handoff
commit:
	MOVD $const_hkKindBool, R6
	MOVD $1, R7
	STP  (R6, R7), const_hkBody(R14)
	MOVW R15, const_hkPromState(R5)
	STP  (R11, R12), const_hkPromResult(R5)
	CBZ  R4, answer
	MOVWU const_hkPromTail(R5), R6
	MOVW ZR, const_hkPromHead(R5)
	MOVW ZR, const_hkPromTail(R5)
	CBNZ R13, link
	MOVW R4, const_hkJobHead(R1)
	B    tail
link:
	ADD  R13, R1, R7
	MOVW R4, const_hkReactNext(R7)
tail:
	MOVW R6, const_hkJobTail(R1)
	B    answer
flip:
	MOVD $const_hkKindBool, R6
	MOVD $1, R7
	STP  (R6, R7), const_hkBody(R14)
answer:
	OUTSLOT(R6)
	MOVD $const_hkKindUndef, R7
	STP  (R7, ZR), (R6)
	JMP  (R17)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handEncodeURIComponent: encodeURIComponent(s) of a String, flat or a flattened rope, whose bytes are
// all unreserved (A-Z a-z 0-9 - _ . ! ~ * ' ( ), a bit each in two 64-bit maps): nothing to escape, s
// itself. A byte to escape (or past ASCII) and a non-string hand off.
TEXT ·handEncodeURIComponent(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $32, R9, R4
	ANDS $0xFFFF, R4, R4
	BEQ  handoff
	MOVD 32(R3), R4
	CMP  $const_hkKindString, R4
	BNE  handoff
	MOVWU 40(R3), R4
	ADD  R4, R1, R4
	MOVBU (R4), R5
	CMP  $const_hkTagConsString, R5
	BNE  flat
	MOVWU const_hkConsRight(R4), R5
	CBNZ R5, handoff
	MOVWU const_hkConsLeft(R4), R5
	ADD  R5, R1, R4
flat:
	MOVWU const_hkBody(R4), R7
	CMP  $const_hkScanMax, R7
	BHI  handoff
	ADD  $const_hkStrBytes, R4, R8
	MOVD $0x03ff678200000000, R10
	MOVD $0x47fffffe87fffffe, R11
scan:
	CBZ  R7, same
	MOVBU.P 1(R8), R5
	CMP  $64, R5
	BHS  high
	LSR  R5, R10, R6
	TBZ  $0, R6, handoff
	SUB  $1, R7, R7
	B    scan
high:
	CMP  $128, R5
	BHS  handoff
	SUB  $64, R5, R5
	LSR  R5, R11, R6
	TBZ  $0, R6, handoff
	SUB  $1, R7, R7
	B    scan
same:
	OUTSLOT(R4)
	LDP  32(R3), (R5, R6)
	STP  (R5, R6), (R4)
	JMP  (R17)
handoff:
	HANDOFF

// handBoxLocals: R[a .. a+b-1] each a new box holding it, bumped from the allocation buffer after one
// check of its room for b boxes (none hands off); a slot that holds a box already keeps it.
TEXT ·handBoxLocals(SB), NOSPLIT|NOFRAME, $0-0
	SLOTA
	LSR  $16, R9, R11
	ANDS $0xFFFF, R11, R11
	BEQ  done
rebump:
	MOVD const_hkHeapNext(R1), R13
	MOVD $const_hkBoxTotal, R14
	MUL  R11, R14, R14
	ADD  R13, R14, R14
	MOVD const_hkHeapLimit(R1), R15
	CMP  R15, R14
	BHI  refill
	MOVD $const_hkBoxHeader, R3
	MOVD $const_hkKindBox, R4
loop:
	MOVD (R10), R15
	CMP  R4, R15
	BEQ  next
	ADD  R13, R1, R14
	MOVD R3, (R14)
	LDP  (R10), (R15, R12)
	STP  (R15, R12), const_hkBody(R14)
	STP  (R4, R13), (R10)
	ADD  $const_hkBoxTotal, R13, R13
next:
	ADD  $16, R10, R10
	SUBS $1, R11, R11
	BNE  loop
	MOVD R13, const_hkHeapNext(R1)
done:
	JMP  (R17)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handFieldBits: a step on its first argument's internal field data[1], a Number of flag bits
// (js.FastFieldBits): the bits data[2] cleared and undefined the answer, for an object whose first
// entry is its internal fields (the private entry data[0] holding their context) and a field with
// none of the bits data[3]. Anything else hands off with nothing written.
TEXT ·handFieldBits(SB), NOSPLIT|NOFRAME, $0-0
	FASTDATA(R4, 4, R5)
	LSR  $32, R9, R5
	ANDS $0xFFFF, R5, R5
	BEQ  handoff
	MOVD 32(R3), R5
	CMP  $const_hkKindObject, R5
	BNE  handoff
	MOVWU 40(R3), R5
	ADD  R5, R1, R5
	MOVWU const_hkObjCount(R5), R6
	CBZW R6, handoff
	MOVWU const_hkEntName(R5), R6
	MOVWU (const_hkElemCellBase+8)(R4), R7
	CMPW R7, R6
	BNE  handoff
	MOVWU const_hkEntFlags(R5), R6
	AND  $const_hkPropHidden, R6, R6
	CMP  $const_hkPropPrivate, R6
	BNE  handoff
	MOVD const_hkEntValue(R5), R6
	CMP  $const_hkKindContext, R6
	BNE  handoff
	MOVWU (const_hkEntValue+8)(R5), R6
	ADD  R6, R1, R6
	// R6: the field's slot, R8 its flags, R10 the bits.
	FMOVD (const_hkElemCellBase+24)(R4), F0
	FCVTZSD F0, R7
	MOVWU const_hkCtxLen(R6), R8
	CMP  R8, R7
	BHS  handoff
	ADD  $const_hkCtxSlots, R6, R6
	ADD  R7<<4, R6, R6
	MOVD (R6), R8
	CMP  $const_hkKindNumber, R8
	BNE  handoff
	FMOVD 8(R6), F0
	FCVTZSD F0, R8
	FMOVD (const_hkElemCellBase+56)(R4), F1
	FCVTZSD F1, R10
	TST  R10, R8
	BNE  handoff
	FMOVD (const_hkElemCellBase+40)(R4), F1
	FCVTZSD F1, R10
	BIC  R10, R8, R8
	SCVTFD R8, F0
	FMOVD F0, 8(R6)
	OUTSLOT(R5)
	MOVD $const_hkKindUndef, R6
	STP  (R6, ZR), (R5)
	JMP  (R17)
handoff:
	HANDOFF

// handStreamStarted: a readable stream controller's start step (js.FastStreamStarted), the controller
// its first argument: the started bit data[2] set in its flags (field data[1]) and undefined the
// answer when it is not to pull: a close requested (bit data[3]), its stream (field data[4]) not
// readable (its flags' bits data[5] not data[6]), or no reader (the stream's field data[7]) with
// requests (the reader's field data[8] positive) and a high-water mark (field data[9]) not positive.
// Objects whose first entry is not their internal fields (the private entry data[0]), a field of
// another kind and a pull hand off with nothing written.
TEXT ·handStreamStarted(SB), NOSPLIT|NOFRAME, $0-0
	FASTDATA(R4, 10, R5)
	LSR  $32, R9, R5
	ANDS $0xFFFF, R5, R5
	BEQ  handoff
	MOVD 32(R3), R5
	CMP  $const_hkKindObject, R5
	BNE  handoff
	// R13: the key, R6 the controller's fields, R14 its flags' slot, R15 the flags it is to have.
	MOVWU (const_hkElemCellBase+8)(R4), R13
	MOVWU 40(R3), R5
	SFIELDS(R5, R13, R6, R7)
	SDATA(24, R7)
	SFIELD(R6, R7, R14, R8)
	SKIND(R14, const_hkKindNumber, R8)
	FMOVD 8(R14), F0
	FCVTZSD F0, R15
	SDATA(40, R8)
	ORR  R8, R15, R15
	SDATA(56, R8)
	TST  R8, R15
	BNE  answer
	// R10: the stream's fields.
	SDATA(72, R7)
	SFIELD(R6, R7, R8, R10)
	SKIND(R8, const_hkKindObject, R10)
	MOVWU 8(R8), R5
	SFIELDS(R5, R13, R10, R7)
	SDATA(24, R7)
	SFIELD(R10, R7, R8, R11)
	SKIND(R8, const_hkKindNumber, R11)
	FMOVD 8(R8), F0
	FCVTZSD F0, R11
	SDATA(88, R7)
	AND  R7, R11, R11
	SDATA(104, R7)
	CMP  R7, R11
	BNE  answer
	SDATA(120, R7)
	SFIELD(R10, R7, R8, R11)
	MOVD (R8), R11
	CMP  $const_hkKindUndef, R11
	BEQ  hwm
	CMP  $const_hkKindObject, R11
	BNE  handoff
	MOVWU 8(R8), R5
	SFIELDS(R5, R13, R11, R7)
	SDATA(136, R7)
	SFIELD(R11, R7, R8, R12)
	SKIND(R8, const_hkKindNumber, R12)
	FMOVD 8(R8), F0
	FCMPD $(0.0), F0
	BGT  handoff
hwm:
	SDATA(152, R7)
	SFIELD(R6, R7, R8, R12)
	SKIND(R8, const_hkKindNumber, R12)
	FMOVD 8(R8), F0
	FCMPD $(0.0), F0
	BGT  handoff
answer:
	SCVTFD R15, F0
	FMOVD F0, 8(R14)
	OUTSLOT(R5)
	MOVD $const_hkKindUndef, R6
	STP  (R6, ZR), (R5)
	JMP  (R17)
handoff:
	HANDOFF

// handWritableStarted: a writable stream controller's start step (js.FastWritableStarted), the
// controller its first argument: the started bit data[2] set in its flags (field data[1]) and
// undefined the answer when it has no write to start: its stream (field data[3]) has a write in
// flight (the stream's field data[4] not undefined), or is not erroring (its flags' bits data[5]
// not data[6]) and its queue is empty (fields data[7] and data[8], its head and count, equal).
// Anything else hands off with nothing written, as handStreamStarted does.
TEXT ·handWritableStarted(SB), NOSPLIT|NOFRAME, $0-0
	FASTDATA(R4, 9, R5)
	LSR  $32, R9, R5
	ANDS $0xFFFF, R5, R5
	BEQ  handoff
	MOVD 32(R3), R5
	CMP  $const_hkKindObject, R5
	BNE  handoff
	// R13: the key, R6 the controller's fields, R14 its flags' slot, R15 the flags it is to have.
	MOVWU (const_hkElemCellBase+8)(R4), R13
	MOVWU 40(R3), R5
	SFIELDS(R5, R13, R6, R7)
	SDATA(24, R7)
	SFIELD(R6, R7, R14, R8)
	SKIND(R14, const_hkKindNumber, R8)
	FMOVD 8(R14), F0
	FCVTZSD F0, R15
	SDATA(40, R8)
	ORR  R8, R15, R15
	// R10: the stream's fields.
	SDATA(56, R7)
	SFIELD(R6, R7, R8, R10)
	SKIND(R8, const_hkKindObject, R10)
	MOVWU 8(R8), R5
	SFIELDS(R5, R13, R10, R7)
	SDATA(72, R7)
	SFIELD(R10, R7, R8, R11)
	MOVD (R8), R11
	CMP  $const_hkKindUndef, R11
	BNE  answer
	SDATA(24, R7)
	SFIELD(R10, R7, R8, R11)
	SKIND(R8, const_hkKindNumber, R11)
	FMOVD 8(R8), F0
	FCVTZSD F0, R11
	SDATA(88, R7)
	AND  R7, R11, R11
	SDATA(104, R7)
	CMP  R7, R11
	BEQ  handoff
	SDATA(120, R7)
	SFIELD(R6, R7, R8, R11)
	SKIND(R8, const_hkKindNumber, R11)
	SDATA(136, R7)
	SFIELD(R6, R7, R10, R11)
	SKIND(R10, const_hkKindNumber, R11)
	FMOVD 8(R8), F0
	FMOVD 8(R10), F1
	FCMPD F1, F0
	BNE  handoff
answer:
	SCVTFD R15, F0
	FMOVD F0, 8(R14)
	OUTSLOT(R5)
	MOVD $const_hkKindUndef, R6
	STP  (R6, ZR), (R5)
	JMP  (R17)
handoff:
	HANDOFF

// SPROMISE leaves in cell the address of the promise cell of the object whose ref is obj, handing off
// unless it is pending; t is scratch.
#define SPROMISE(obj, cell, t) \
	ADD  obj, R1, cell; \
	MOVWU const_hkObjInt(cell), cell; \
	CBZW cell, handoff; \
	ADD  cell, R1, cell; \
	MOVBU (cell), t; \
	CMP  $const_hkTagPromise, t; \
	BNE  handoff; \
	MOVWU const_hkPromState(cell), t; \
	CBNZW t, handoff

// SREMEMBERED hands off when the cell whose ref is ref is old and not in the remembered set
// (mem.Barrier); t is scratch.
#define SREMEMBERED(ref, t) \
	ADD  ref, R1, t; \
	MOVBU const_hkGCFlags(t), t; \
	TBZ  $const_hkOldBit, t, 2(PC); \
	TBZ  $const_hkRememberedBit, t, handoff

// handSinkWrote: a writable stream controller's steps when its sink's write fulfills
// (js.FastSinkWrote), the controller its first argument, for a write that leaves its queue empty:
// the write's promise (its stream's field data[2]) fulfilled with undefined, the field undefined, the
// queue (the array in field data[9], head data[10], count data[11], total data[12]) emptied, and the
// stream's backpressure bit (data[8] of its flags, field data[5]) set as the high-water mark (field
// data[14]) less the total says, the writer's ready promise (the writer in the stream's field data[15],
// the promise in its field data[16]) fulfilled when that ends backpressure; the answer undefined.
// It runs while the promise protector holds, for a stream (field data[1]) writable (its flags' bits
// data[6] are data[7]) with no close queued or in flight (fields data[3] and data[4] undefined), a
// queue with no sizes (field data[13] undefined) whose head is its last entry and whose array's
// length is its count, pending promises, and promises and job queue tails young or remembered (as
// handResolveFn). Anything else, a write that makes backpressure among it, hands off with nothing
// written.
TEXT ·handSinkWrote(SB), NOSPLIT|NOFRAME, $0-0
	MOVWU const_hkPromiseProto(R1), R5
	CBZ  R5, handoff
	FASTDATA(R4, 17, R5)
	LSR  $32, R9, R5
	ANDS $0xFFFF, R5, R5
	BEQ  handoff
	MOVD 32(R3), R5
	CMP  $const_hkKindObject, R5
	BNE  handoff
	// R13: the key, R6 the controller's fields, R10 its stream's.
	MOVWU (const_hkElemCellBase+8)(R4), R13
	MOVWU 40(R3), R5
	SFIELDS(R5, R13, R6, R7)
	SDATA(24, R7)
	SFIELD(R6, R7, R8, R10)
	SKIND(R8, const_hkKindObject, R10)
	MOVWU 8(R8), R5
	SFIELDS(R5, R13, R10, R7)
	// R14: the write's promise cell.
	SDATA(40, R7)
	SFIELD(R10, R7, R8, R11)
	SKIND(R8, const_hkKindObject, R11)
	MOVWU 8(R8), R5
	SPROMISE(R5, R14, R11)
	// No close queued or in flight; the stream writable, R15 its flags.
	SDATA(56, R7)
	SFIELD(R10, R7, R8, R11)
	SKIND(R8, const_hkKindUndef, R11)
	SDATA(72, R7)
	SFIELD(R10, R7, R8, R11)
	SKIND(R8, const_hkKindUndef, R11)
	SDATA(88, R7)
	SFIELD(R10, R7, R8, R11)
	SKIND(R8, const_hkKindNumber, R11)
	FMOVD 8(R8), F0
	FCVTZSD F0, R15
	SDATA(104, R7)
	AND  R7, R15, R11
	SDATA(120, R7)
	CMP  R7, R11
	BNE  handoff
	// The queue: no sizes, its head its last entry, R9 its array's elements cell, as long as its count.
	SDATA(216, R7)
	SFIELD(R6, R7, R8, R11)
	SKIND(R8, const_hkKindUndef, R11)
	SDATA(168, R7)
	SFIELD(R6, R7, R8, R11)
	SKIND(R8, const_hkKindNumber, R11)
	FMOVD 8(R8), F0
	FCVTZSD F0, R11
	SDATA(184, R7)
	SFIELD(R6, R7, R8, R12)
	SKIND(R8, const_hkKindNumber, R12)
	FMOVD 8(R8), F0
	FCVTZSD F0, R12
	ADD  $1, R11, R11
	CMP  R12, R11
	BNE  handoff
	SDATA(152, R7)
	SFIELD(R6, R7, R8, R11)
	SKIND(R8, const_hkKindObject, R11)
	MOVWU 8(R8), R9
	ADD  R9, R1, R9
	MOVWU const_hkObjInt(R9), R9
	CBZW R9, handoff
	ADD  R9, R1, R9
	MOVBU (R9), R11
	CMP  $const_hkTagElements, R11
	BNE  handoff
	MOVBU const_hkElemFmt(R9), R11
	TST  $const_hkElemStride8, R11
	BNE  handoff
	MOVWU const_hkElemLength(R9), R11
	CMP  R12, R11
	BNE  handoff
	// F1: the total less the write's size 1, not below 0; R12 whether the high-water mark less it is
	// not positive (backpressure), R11 whether the stream has backpressure now.
	SDATA(200, R7)
	SFIELD(R6, R7, R8, R11)
	SKIND(R8, const_hkKindNumber, R11)
	FMOVD 8(R8), F1
	FMOVD $(1.0), F0
	FSUBD F0, F1, F1
	FCMPD $(0.0), F1
	BGE  total
	FMOVD ZR, F1
total:
	SDATA(232, R7)
	SFIELD(R6, R7, R8, R11)
	SKIND(R8, const_hkKindNumber, R11)
	FMOVD 8(R8), F0
	FSUBD F1, F0, F0
	FCMPD $(0.0), F0
	CSET LS, R12
	SDATA(136, R7)
	TST  R7, R15
	CSET NE, R11
	// R3: the writer's ready promise cell to fulfill, 0 for none; R15 the flags the stream is to have.
	BIC  R7, R15, R15
	CBZ  R12, ready
	ORR  R7, R15, R15
ready:
	MOVD ZR, R3
	CMP  R11, R12
	BEQ  barrier
	SDATA(248, R7)
	SFIELD(R10, R7, R8, R11)
	MOVD (R8), R11
	CMP  $const_hkKindUndef, R11
	BEQ  barrier
	CMP  $const_hkKindObject, R11
	BNE  handoff
	CBNZ R12, handoff
	MOVWU 8(R8), R5
	SFIELDS(R5, R13, R11, R7)
	SDATA(264, R7)
	SFIELD(R11, R7, R8, R5)
	SKIND(R8, const_hkKindObject, R5)
	MOVWU 8(R8), R5
	SPROMISE(R5, R3, R11)
barrier:
	// The promises young or remembered, and the job queue's tail each one's
	// reactions join (the queue's, then the write's last reaction), R5.
	SUB  R1, R14, R11
	SREMEMBERED(R11, R12)
	CBZ  R3, wtail
	SUB  R1, R3, R11
	SREMEMBERED(R11, R12)
wtail:
	MOVWU const_hkJobTail(R1), R5
	MOVWU const_hkPromHead(R14), R11
	CBZ  R11, rtail
	CBZ  R5, wlast
	SREMEMBERED(R5, R12)
wlast:
	MOVWU const_hkPromTail(R14), R5
rtail:
	CBZ  R3, commit
	MOVWU const_hkPromHead(R3), R11
	CBZ  R11, commit
	CBZ  R5, commit
	SREMEMBERED(R5, R12)
commit:
	// The write no longer in flight, the queue empty (its slots holes, its length, head and count 0,
	// its total F1), the stream's flags.
	SDATA(40, R7)
	SFIELD(R10, R7, R8, R11)
	MOVD $const_hkKindUndef, R11
	STP  (R11, ZR), (R8)
	MOVWU const_hkElemLength(R9), R11
	ADD  $const_hkElemCellBase, R9, R8
	MOVD $const_hkKindMissing, R12
holes:
	CBZ  R11, emptied
	STP.P (R12, ZR), 16(R8)
	SUB  $1, R11, R11
	B    holes
emptied:
	MOVW ZR, const_hkElemLength(R9)
	SDATA(168, R7)
	SFIELD(R6, R7, R8, R11)
	STP  (ZR, ZR), (R8)
	SDATA(184, R7)
	SFIELD(R6, R7, R8, R11)
	STP  (ZR, ZR), (R8)
	SDATA(200, R7)
	SFIELD(R6, R7, R8, R11)
	FMOVD F1, 8(R8)
	SDATA(88, R7)
	SFIELD(R10, R7, R8, R11)
	SCVTFD R15, F0
	FMOVD F0, 8(R8)
	// The write's promise fulfilled, its reactions joining the job queue, then the ready promise's.
	MOVD $const_hkPromFulfilled, R11
	MOVW R11, const_hkPromState(R14)
	MOVD $const_hkKindUndef, R11
	STP  (R11, ZR), const_hkPromResult(R14)
	MOVWU const_hkPromHead(R14), R11
	CBZ  R11, wdone
	MOVWU const_hkPromTail(R14), R12
	MOVW ZR, const_hkPromHead(R14)
	MOVW ZR, const_hkPromTail(R14)
	MOVWU const_hkJobTail(R1), R13
	CBNZ R13, wlink
	MOVW R11, const_hkJobHead(R1)
	B    wjoined
wlink:
	ADD  R13, R1, R13
	MOVW R11, const_hkReactNext(R13)
wjoined:
	MOVW R12, const_hkJobTail(R1)
wdone:
	CBZ  R3, answer
	MOVD $const_hkPromFulfilled, R11
	MOVW R11, const_hkPromState(R3)
	MOVD $const_hkKindUndef, R11
	STP  (R11, ZR), const_hkPromResult(R3)
	MOVWU const_hkPromHead(R3), R11
	CBZ  R11, answer
	MOVWU const_hkPromTail(R3), R12
	MOVW ZR, const_hkPromHead(R3)
	MOVW ZR, const_hkPromTail(R3)
	MOVWU const_hkJobTail(R1), R13
	CBNZ R13, rlink
	MOVW R11, const_hkJobHead(R1)
	B    rjoined
rlink:
	ADD  R13, R1, R13
	MOVW R11, const_hkReactNext(R13)
rjoined:
	MOVW R12, const_hkJobTail(R1)
answer:
	OUTSLOT(R5)
	MOVD $const_hkKindUndef, R6
	STP  (R6, ZR), (R5)
	JMP  (R17)
handoff:
	HANDOFF

// PCTORCOPY copies the 16 bytes at o in the object at R5 to o in both resolving functions' objects of
// the block at R16 (handPromiseCtor).
#define PCTORCOPY(o) \
	LDP  o(R5), (R14, R15); \
	STP  (R14, R15), (const_hkPctorResolve+o)(R16); \
	STP  (R14, R15), (const_hkPctorReject+o)(R16)

// handPromiseCtor: new Promise(executor) of the running realm's %Promise% (its data's prototype is
// mem.HdrPromiseProto, which no promise hook and an intact protector leave set) with a function for
// executor, entered by handConstruct: hostPromiseCtor's promise, its [[AlreadyResolved]] box, the
// bound arguments (the promise, the box) both resolving functions share, and their objects (copies of
// the data's resolving function's) and bound cells, bumped as one block (hkPctor*) from the allocation
// buffer; the promise in slot b; the executor called as handCallJS calls with resolve and reject past
// the out slot and selector bit 51, under which it writes reject to slot b+1 once the frame is made
// and marks the record ExecutorReturnBit, so the executor returns to the construct's landing and Go's
// executor catch rejects the promise with what it throws. A call (no construct), a full buffer, a
// data not yet set and anything handCallJS does not enter hand off.
TEXT ·handPromiseCtor(SB), NOSPLIT|NOFRAME, $0-0
	TBZ  $48, R9, handoff
	LSR  $32, R9, R5
	ANDS $0xFFFF, R5, R5
	BEQ  handoff
	MOVD 32(R3), R5
	CMP  $const_hkKindFunction, R5
	BNE  handoff
	FASTDATA(R4, const_hkPctorData, R5)
	// R7: the realm's %Promise.prototype%, the data's.
	MOVWU const_hkPromiseProto(R1), R7
	CBZ  R7, handoff
	MOVWU const_hkElemCellBase+8(R4), R6
	CMP  R6, R7
	BNE  handoff
	// R8: the arguments' copy past the out slot, the stack's room checked.
	MOVD const_hkStackSP(R1), R8
	ADD  $(const_hkFrameHeader+16), R8, R8
	ADD  $32, R8, R14
	MOVD const_hkStackLimit(R1), R15
	CMP  R15, R14
	BHI  handoff
	// R13: the block, R16 its address.
rebump:
	MOVD const_hkHeapNext(R1), R13
	ADD  $const_hkPctorTotal, R13, R14
	MOVD const_hkHeapLimit(R1), R15
	CMP  R15, R14
	BHI  refill
	MOVD R14, const_hkHeapNext(R1)
	ADD  R13, R1, R16
	// The promise's object, of %Promise.prototype% over its cell, and the cell, pending.
	MOVD $const_hkExoObjHeader, R14
	MOVD R14, (R16)
	STP  (ZR, ZR), 8(R16)
	MOVD ZR, 24(R16)
	MOVD ZR, const_hkEntriesStart(R16)
	MOVW R7, const_hkObjProto(R16)
	ADD  $const_hkPctorProm, R13, R14
	MOVW R14, const_hkObjInt(R16)
	MOVD $const_hkPromHeader, R14
	MOVD R14, const_hkPctorProm(R16)
	LSL  $32, R13, R14
	STP  (ZR, R14), (const_hkPctorProm+8)(R16)
	STP  (ZR, ZR), (const_hkPctorProm+24)(R16)
	// The box, false; the arguments, the promise and the box.
	MOVD $const_hkBoxHeader, R14
	MOVD R14, const_hkPctorBox(R16)
	MOVD $const_hkKindBool, R14
	STP  (R14, ZR), (const_hkPctorBox+8)(R16)
	MOVD $const_hkPctorArgsHeader, R14
	MOVD R14, const_hkPctorArgs(R16)
	MOVD $(2|2<<32), R14
	STP  (R14, ZR), (const_hkPctorArgs+8)(R16)
	MOVD $const_hkKindObject, R14
	STP  (R14, R13), (const_hkPctorArgs+24)(R16)
	MOVD $const_hkKindBox, R14
	ADD  $const_hkPctorBox, R13, R15
	STP  (R14, R15), (const_hkPctorArgs+40)(R16)
	// The functions: a fresh header and the data's function's body each, over its bound cell.
	MOVWU const_hkElemCellBase+56(R4), R5
	ADD  R5, R1, R5
	MOVD $const_hkFnObjHeader, R14
	MOVD R14, const_hkPctorResolve(R16)
	MOVD R14, const_hkPctorReject(R16)
	PCTORCOPY(8)
	PCTORCOPY(24)
	PCTORCOPY(40)
	PCTORCOPY(56)
	PCTORCOPY(72)
	PCTORCOPY(88)
	ADD  $const_hkPctorResolveBound, R13, R14
	MOVW R14, (const_hkPctorResolve+const_hkObjInt)(R16)
	ADD  $const_hkPctorRejectBound, R13, R14
	MOVW R14, (const_hkPctorReject+const_hkObjInt)(R16)
	// The bound cells: the realm's resolve or reject target, the undefined this, the arguments.
	MOVD $const_hkPctorBoundHeader, R14
	MOVD R14, const_hkPctorResolveBound(R16)
	MOVD R14, const_hkPctorRejectBound(R16)
	MOVWU const_hkElemCellBase+72(R4), R5
	ADD  $const_hkPctorArgs, R13, R6
	MOVWU const_hkElemCellBase+24(R4), R14
	ORR  R5<<32, R14, R14
	STP  (R14, R6), (const_hkPctorResolveBound+8)(R16)
	MOVWU const_hkElemCellBase+40(R4), R14
	ORR  R5<<32, R14, R14
	STP  (R14, R6), (const_hkPctorRejectBound+8)(R16)
	// The promise in slot b; the executor called with this undefined and the two functions.
	MOVD $const_hkKindObject, R14
	STP  (R14, R13), (R3)
	LDP  32(R3), (R5, R6)
	STP  (R5, R6), const_hkScratch2(R1)
	MOVD $const_hkKindUndef, R5
	STP  (R5, ZR), const_hkScratch0(R1)
	ADD  R1, R8, R8
	MOVD $const_hkKindFunction, R14
	ADD  $const_hkPctorResolve, R13, R5
	STP  (R14, R5), (R8)
	ADD  $const_hkPctorReject, R13, R5
	STP  (R14, R5), 16(R8)
	SUB  $32, R8, R3
	MOVWU R9, R9
	MOVD $(2<<32|1<<51), R14
	ORR  R14, R9, R9
	B    ·handCallJS(SB)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// PFINCOPY copies the 16 bytes at o in the object at R5 to o in both thunks' objects of the block at
// R16 (handPromiseFinally).
#define PFINCOPY(o) \
	LDP  o(R5), (R14, R15); \
	STP  (R14, R15), (const_hkPfinThen+o)(R16); \
	STP  (R14, R15), (const_hkPfinCatch+o)(R16)

// handPromiseFinally: Promise.prototype.finally(onFinally) on an object of the running realm's
// %Promise.prototype% (its data's prototype, mem.HdrPromiseProto, which no promise hook and an
// intact protector leave set, so that SpeciesConstructor is %Promise% and Get(promise, "then") the
// intrinsic then), onFinally a function: hostPromiseFinally's thenFinally and catchFinally, their
// objects copies of the data's thunk's over their own bound cells (the realm's finally thunk target,
// the undefined this, the arguments onFinally, %Promise% and isCatch), bumped as one block (hkPfin*),
// then handPromiseThen's then of the two, its operands past the out slot. Anything else, and anything
// handPromiseThen does not answer, hands off.
TEXT ·handPromiseFinally(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $32, R9, R5
	ANDS $0xFFFF, R5, R5
	BEQ  handoff
	MOVD 32(R3), R5
	CMP  $const_hkKindFunction, R5
	BNE  handoff
	MOVD (R3), R5
	CMP  $const_hkKindObject, R5
	BNE  handoff
	FASTDATA(R4, const_hkPfinData, R5)
	// R7: the realm's %Promise.prototype%, the data's and the receiver's prototype.
	MOVWU const_hkPromiseProto(R1), R7
	CBZ  R7, handoff
	MOVWU const_hkElemCellBase+8(R4), R6
	CMP  R6, R7
	BNE  handoff
	MOVWU 8(R3), R5
	ADD  R5, R1, R5
	MOVWU const_hkObjProto(R5), R6
	CMP  R6, R7
	BNE  handoff
	// R8: the operands' copy past the out slot, the stack's room checked.
	MOVD const_hkStackSP(R1), R8
	ADD  $(const_hkFrameHeader+16), R8, R8
	ADD  $64, R8, R14
	MOVD const_hkStackLimit(R1), R15
	CMP  R15, R14
	BHI  handoff
	// R13: the block, R16 its address.
rebump:
	MOVD const_hkHeapNext(R1), R13
	ADD  $const_hkPfinTotal, R13, R14
	MOVD const_hkHeapLimit(R1), R15
	CMP  R15, R14
	BHI  refill
	MOVD R14, const_hkHeapNext(R1)
	ADD  R13, R1, R16
	// The thunks' objects: a fresh header and the data's thunk's body each, over its bound cell.
	MOVWU const_hkElemCellBase+56(R4), R5
	ADD  R5, R1, R5
	MOVD $const_hkFnObjHeader, R14
	MOVD R14, const_hkPfinThen(R16)
	MOVD R14, const_hkPfinCatch(R16)
	PFINCOPY(8)
	PFINCOPY(24)
	PFINCOPY(40)
	PFINCOPY(56)
	PFINCOPY(72)
	PFINCOPY(88)
	ADD  $const_hkPfinThenBound, R13, R14
	MOVW R14, (const_hkPfinThen+const_hkObjInt)(R16)
	ADD  $const_hkPfinCatchBound, R13, R14
	MOVW R14, (const_hkPfinCatch+const_hkObjInt)(R16)
	// The bound cells: the realm's finally thunk, the undefined this, the arguments.
	MOVD $const_hkPctorBoundHeader, R14
	MOVD R14, const_hkPfinThenBound(R16)
	MOVD R14, const_hkPfinCatchBound(R16)
	MOVWU const_hkElemCellBase+40(R4), R14
	MOVWU const_hkElemCellBase+72(R4), R5
	ORR  R5<<32, R14, R14
	ADD  $const_hkPfinThenArgs, R13, R6
	STP  (R14, R6), (const_hkPfinThenBound+8)(R16)
	ADD  $const_hkPfinCatchArgs, R13, R6
	STP  (R14, R6), (const_hkPfinCatchBound+8)(R16)
	// The arguments: onFinally, %Promise%, isCatch.
	MOVD $const_hkPfinArgsHeader, R14
	MOVD R14, const_hkPfinThenArgs(R16)
	MOVD R14, const_hkPfinCatchArgs(R16)
	MOVD $(3|3<<32), R14
	STP  (R14, ZR), (const_hkPfinThenArgs+8)(R16)
	STP  (R14, ZR), (const_hkPfinCatchArgs+8)(R16)
	LDP  32(R3), (R14, R15)
	STP  (R14, R15), (const_hkPfinThenArgs+24)(R16)
	STP  (R14, R15), (const_hkPfinCatchArgs+24)(R16)
	LDP  const_hkElemCellBase+16(R4), (R14, R15)
	STP  (R14, R15), (const_hkPfinThenArgs+40)(R16)
	STP  (R14, R15), (const_hkPfinCatchArgs+40)(R16)
	MOVD $const_hkKindBool, R14
	STP  (R14, ZR), (const_hkPfinThenArgs+56)(R16)
	MOVD $1, R15
	STP  (R14, R15), (const_hkPfinCatchArgs+56)(R16)
	// then(thenFinally, catchFinally) on the receiver.
	ADD  R1, R8, R8
	LDP  (R3), (R14, R15)
	STP  (R14, R15), (R8)
	MOVD $const_hkKindFunction, R14
	ADD  $const_hkPfinThen, R13, R15
	STP  (R14, R15), 32(R8)
	ADD  $const_hkPfinCatch, R13, R15
	STP  (R14, R15), 48(R8)
	MOVD R8, R3
	MOVWU R9, R9
	MOVD $(2<<32), R14
	ORR  R14, R9, R9
	B    ·handPromiseThen(SB)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// SLOTBOX leaves the address of the box the function the call at R3 calls closes over (its upvalue 0)
// in R5, its ref in R4.
#define SLOTBOX \
	MOVWU 24(R3), R5; \
	ADD  R5, R1, R5; \
	MOVWU const_hkObjInt(R5), R5; \
	ADD  R5, R1, R5; \
	MOVWU const_hkFuncUpvals(R5), R5; \
	ADD  R5, R1, R5; \
	MOVWU const_hkBody(R5), R4; \
	ADD  R4, R1, R5

// handSlotGet: the value of the box an accessor's getter closes over (VM.NewSlotAccessor); an empty
// box, a lazy value not loaded yet, hands off.
TEXT ·handSlotGet(SB), NOSPLIT|NOFRAME, $0-0
	SLOTBOX
	LDP  const_hkBody(R5), (R6, R7)
	CMP  $const_hkKindMissing, R6
	BEQ  handoff
	OUTSLOT(R4)
	STP  (R6, R7), (R4)
	JMP  (R17)
handoff:
	HANDOFF

// handSlotSet: the box an accessor's setter closes over (VM.NewSlotAccessor) = the first argument,
// undefined when none; the answer undefined. A ref into an old box outside the remembered set
// hands off (mem.Barrier).
TEXT ·handSlotSet(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $const_hkKindUndef, R6
	MOVD ZR, R7
	LSR  $32, R9, R8
	ANDS $0xFFFF, R8, R8
	BEQ  box
	LDP  32(R3), (R6, R7)
box:
	SLOTBOX
	CMP  $const_hkKindNull, R6
	BHI  young
	CMP  $const_hkKindString, R6
	BEQ  young
store:
	STP  (R6, R7), const_hkBody(R5)
	OUTSLOT(R4)
	MOVD $const_hkKindUndef, R6
	STP  (R6, ZR), (R4)
	JMP  (R17)
young:
	ADD  R4, R1, R8
	MOVBU const_hkGCFlags(R8), R8
	TBZ  $const_hkOldBit, R8, store
	MOVBU const_hkGCFlags(R5), R8
	TBNZ $const_hkRememberedBit, R8, store
handoff:
	HANDOFF

// handQueueCallback: a callback queue's enqueue (js.FastQueueCallback): its one argument, a function,
// appended to the queue (data slot 1, an array of 16-byte slots with room for three more) with
// undefined arguments and the continuation-preserved data (mem.HdrContinuation), as
// VM.QueueCallback does; the answer undefined. Another argument count, a non-function, a full queue,
// data the slots cannot hold as it is and an old queue outside the remembered set hand off.
TEXT ·handQueueCallback(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $32, R9, R5
	AND  $0xFFFF, R5, R5
	CMP  $1, R5
	BNE  handoff
	MOVD 32(R3), R5
	CMP  $const_hkKindFunction, R5
	BNE  handoff
	FASTDATA(R6, 2, R7)
	MOVD (const_hkElemSlots+16)(R6), R7
	CMP  $const_hkKindObject, R7
	BNE  handoff
	MOVWU (const_hkElemSlots+24)(R6), R8
	ADD  R8, R1, R8
	MOVWU const_hkObjInt(R8), R8
	CBZ  R8, handoff
	ADD  R8, R1, R11
	MOVBU (R11), R7
	CMP  $const_hkTagElements, R7
	BNE  handoff
	MOVBU const_hkElemFmt(R11), R7
	CMP  $const_hkElemHoley, R7
	BHI  handoff
	MOVWU const_hkElemLength(R11), R10
	MOVWU const_hkElemCap(R11), R12
	ADD  $3, R10, R13
	CMP  R12, R13
	BHI  handoff
	LDP  const_hkContinuation(R1), (R14, R15)
	CMP  $const_hkKindMissing, R14
	BEQ  handoff
	CMP  $const_hkKindElemDesc, R14
	BEQ  handoff
	CMP  $const_hkKindSmi, R14
	BEQ  handoff
	// The callback is a reference: a young or remembered cell only.
	ADD  R8, R1, R7
	MOVBU const_hkGCFlags(R7), R7
	TBZ  $const_hkOldBit, R7, store
	MOVBU const_hkGCFlags(R11), R7
	TBZ  $const_hkRememberedBit, R7, handoff
store:
	MOVD $const_hkElemHoley, R7
	MOVB R7, const_hkElemFmt(R11)
	ADD  R10<<4, R11, R7
	LDP  32(R3), (R5, R6)
	STP  (R5, R6), const_hkElemSlots(R7)
	MOVD $const_hkKindUndef, R5
	STP  (R5, ZR), (const_hkElemSlots+16)(R7)
	STP  (R14, R15), (const_hkElemSlots+32)(R7)
	MOVW R13, const_hkElemLength(R11)
	OUTSLOT(R4)
	STP  (R5, ZR), (R4)
	JMP  (R17)
handoff:
	HANDOFF

// handPipeRead: a pipe's read once its writer is ready (js.FastPipeRead), the pipe's state its first
// argument: ReadableStreamDefaultReaderRead with the state the read request, for a readable stream
// that is not a byte stream with an empty queue. Its stream (the reader's, data[4]; the reader the
// state's field data[3]) marked disturbed (bit data[8] of its flags, field data[1]), the state pushed
// on the reader's requests (the Array in field data[12], its count field data[13] one more), then
// the controller's (the stream's field data[9]) pull if needed: none when a close is requested (bit
// data[14]) or it has not started (data[15]), the pull-again bit (data[17]) when it is pulling
// (data[16]), else the pulling bit and the pull of a TransformStream's readable side (the algorithm
// field data[18] the number data[19], the TransformStream the field data[20]): its
// backpressure-change promise (field data[21]) fulfilled, a new one there, its flags' backpressure
// bit (data[22]) cleared and its set bit (data[23]) set, and the new promise reacted to with the
// functions data[24] and data[25] (a ReactBoundOne of the controller, the continuation data
// current), as runBoundReaction's handler does it in Go. The answer is undefined; a state shutting
// down (bit data[2]) answers at once. The new promise's object and cell and the reaction are bumped
// from the allocation buffer. A queue with chunks, a closed or errored stream, no requests array, a
// full one, another pull, an old promise or cell outside the remembered set (as handResolveFn),
// a full buffer and anything else hand off with nothing written.
TEXT ·handPipeRead(SB), NOSPLIT|NOFRAME, $0-0
	MOVWU const_hkPromiseProto(R1), R5
	CBZ  R5, handoff
	FASTDATA(R4, 26, R5)
	LSR  $32, R9, R5
	ANDS $0xFFFF, R5, R5
	BEQ  handoff
	MOVD 32(R3), R5
	CMP  $const_hkKindObject, R5
	BNE  handoff
	// R13: the key, R14 the state's ref, R6 its fields.
	MOVWU (const_hkElemCellBase+8)(R4), R13
	MOVWU 40(R3), R14
	SFIELDS(R14, R13, R6, R7)
	SDATA(24, R7)
	SFIELD(R6, R7, R8, R10)
	SKIND(R8, const_hkKindNumber, R10)
	FMOVD 8(R8), F0
	FCVTZSD F0, R10
	SDATA(40, R7)
	TST  R7, R10
	BNE  answer
	// R11: the reader's fields, R10 its stream's: readable, not bytes.
	SDATA(56, R7)
	SFIELD(R6, R7, R8, R10)
	SKIND(R8, const_hkKindObject, R10)
	MOVWU 8(R8), R5
	SFIELDS(R5, R13, R11, R7)
	SDATA(72, R7)
	SFIELD(R11, R7, R8, R10)
	SKIND(R8, const_hkKindObject, R10)
	MOVWU 8(R8), R5
	SFIELDS(R5, R13, R10, R7)
	SDATA(24, R7)
	SFIELD(R10, R7, R8, R12)
	SKIND(R8, const_hkKindNumber, R12)
	FMOVD 8(R8), F0
	FCVTZSD F0, R12
	SDATA(120, R7)
	TST  R7, R12
	BNE  handoff
	SDATA(88, R7)
	AND  R7, R12, R12
	SDATA(104, R7)
	CMP  R7, R12
	BNE  handoff
	// The stream's reader the state's.
	SDATA(56, R7)
	SFIELD(R10, R7, R8, R12)
	SKIND(R8, const_hkKindObject, R12)
	MOVWU 8(R8), R12
	SFIELD(R6, R7, R8, R5)
	MOVWU 8(R8), R5
	CMPW R5, R12
	BNE  handoff
	// R15: the controller's ref, R12 its fields; its queue empty.
	SDATA(152, R7)
	SFIELD(R10, R7, R8, R12)
	SKIND(R8, const_hkKindObject, R12)
	MOVWU 8(R8), R15
	SFIELDS(R15, R13, R12, R7)
	SDATA(168, R7)
	SFIELD(R12, R7, R8, R9)
	SKIND(R8, const_hkKindNumber, R9)
	SDATA(184, R7)
	SFIELD(R12, R7, R9, R5)
	SKIND(R9, const_hkKindNumber, R5)
	FMOVD 8(R8), F0
	FMOVD 8(R9), F1
	FCMPD F1, F0
	BNE  handoff
	// R9: the requests array's elements cell, room for one more, young or
	// remembered; the count a Number.
	SDATA(200, R7)
	SFIELD(R11, R7, R8, R9)
	SKIND(R8, const_hkKindObject, R9)
	MOVWU 8(R8), R9
	ADD  R9, R1, R9
	MOVWU const_hkObjInt(R9), R9
	CBZW R9, handoff
	SREMEMBERED(R9, R7)
	ADD  R9, R1, R9
	MOVBU (R9), R7
	CMP  $const_hkTagElements, R7
	BNE  handoff
	MOVBU const_hkElemFmt(R9), R7
	TST  $const_hkElemStride8, R7
	BNE  handoff
	MOVWU const_hkElemLength(R9), R7
	MOVWU const_hkElemCap(R9), R8
	CMP  R8, R7
	BHS  handoff
	SDATA(216, R7)
	SFIELD(R11, R7, R8, R5)
	SKIND(R8, const_hkKindNumber, R5)
	// R5: the controller's flags; which pull it makes (R6: 0 none, 1 again, 2 the transform's).
	SDATA(24, R7)
	SFIELD(R12, R7, R8, R5)
	SKIND(R8, const_hkKindNumber, R5)
	FMOVD 8(R8), F0
	FCVTZSD F0, R5
	MOVD ZR, R6
	SDATA(232, R7)
	TST  R7, R5
	BNE  commit
	SDATA(248, R7)
	TST  R7, R5
	BEQ  commit
	MOVD $1, R6
	SDATA(264, R7)
	TST  R7, R5
	BNE  commit
	MOVD $2, R6
	// The transform's pull: its fields R8 (from the controller's data[20]), the algorithm data[19].
	SDATA(296, R7)
	SFIELD(R12, R7, R8, R6)
	SKIND(R8, const_hkKindNumber, R6)
	FMOVD 8(R8), F0
	FMOVD (const_hkElemCellBase+312)(R4), F1
	FCMPD F1, F0
	BNE  handoff
	SDATA(328, R7)
	SFIELD(R12, R7, R8, R6)
	SKIND(R8, const_hkKindObject, R6)
	MOVWU 8(R8), R7
	SFIELDS(R7, R13, R8, R6)
	SUB  R1, R8, R7
	SREMEMBERED(R7, R6)
	SDATA(24, R7)
	SFIELD(R8, R7, R6, R13)
	MOVD (R6), R13
	CMP  $const_hkKindNumber, R13
	BNE  handoff
	// The backpressure-change promise: undefined or pending, young or remembered, as is the job queue's
	// tail its reactions join.
	SDATA(344, R7)
	SFIELD(R8, R7, R6, R13)
	MOVD (R6), R13
	CMP  $const_hkKindUndef, R13
	BEQ  room
	CMP  $const_hkKindObject, R13
	BNE  handoff
	MOVWU 8(R6), R7
	SPROMISE(R7, R13, R6)
	SUB  R1, R13, R7
	SREMEMBERED(R7, R6)
	MOVWU const_hkPromHead(R13), R7
	CBZ  R7, room
	MOVWU const_hkJobTail(R1), R7
	CBZ  R7, room
	SREMEMBERED(R7, R6)
room:
	MOVD const_hkHeapNext(R1), R7
	ADD  $(const_hkExoObjTotal+const_hkPromTotal+const_hkReactTotal), R7, R7
	MOVD const_hkHeapLimit(R1), R6
	CMP  R6, R7
	BHI  refill
	MOVD $2, R6
commit:
	// The stream disturbed; the state pushed on the requests, their count one more.
	MOVWU (const_hkElemCellBase+8)(R4), R13
	SDATA(24, R7)
	SFIELD(R10, R7, R8, R3)
	FMOVD 8(R8), F0
	FCVTZSD F0, R3
	SDATA(136, R7)
	ORR  R7, R3, R3
	SCVTFD R3, F0
	FMOVD F0, 8(R8)
	MOVWU const_hkElemLength(R9), R7
	ADD  $const_hkElemSlots, R9, R8
	ADD  R7<<4, R8, R8
	MOVD $const_hkKindObject, R3
	STP  (R3, R14), (R8)
	ADD  $1, R7, R7
	MOVW R7, const_hkElemLength(R9)
	SDATA(216, R7)
	SFIELD(R11, R7, R8, R3)
	FMOVD 8(R8), F0
	FMOVD $(1.0), F1
	FADDD F1, F0, F0
	FMOVD F0, 8(R8)
	// The controller's flags: pull again, pulling, or as they were.
	SDATA(24, R7)
	SFIELD(R12, R7, R10, R3)
	CBZ  R6, answer
	SDATA(280, R7)
	CMP  $1, R6
	BEQ  flags
	SDATA(264, R7)
flags:
	ORR  R7, R5, R5
	SCVTFD R5, F0
	FMOVD F0, 8(R10)
	CMP  $1, R6
	BEQ  answer
	// The transform: R11 its fields, R12 its backpressure-change slot, R3 the old promise's cell (0).
	SDATA(328, R7)
	SFIELD(R12, R7, R8, R3)
	MOVWU 8(R8), R7
	SFIELDS(R7, R13, R11, R3)
	SDATA(344, R7)
	SFIELD(R11, R7, R12, R3)
	MOVD ZR, R3
	MOVD (R12), R7
	CMP  $const_hkKindObject, R7
	BNE  alloc
	MOVWU 8(R12), R7
	ADD  R7, R1, R7
	MOVWU const_hkObjInt(R7), R3
	ADD  R3, R1, R3
	MOVD $const_hkPromFulfilled, R7
	MOVW R7, const_hkPromState(R3)
	MOVD $const_hkKindUndef, R7
	STP  (R7, ZR), const_hkPromResult(R3)
	MOVWU const_hkPromHead(R3), R7
	CBZ  R7, alloc
	MOVWU const_hkPromTail(R3), R8
	MOVW ZR, const_hkPromHead(R3)
	MOVW ZR, const_hkPromTail(R3)
	MOVWU const_hkJobTail(R1), R10
	CBNZ R10, olink
	MOVW R7, const_hkJobHead(R1)
	B    ojoined
olink:
	ADD  R10, R1, R10
	MOVW R7, const_hkReactNext(R10)
ojoined:
	MOVW R8, const_hkJobTail(R1)
alloc:
	// R7: the new promise's object, R8 its cell, R10 the reaction (refs), bumped from the buffer.
	MOVD const_hkHeapNext(R1), R7
	ADD  $const_hkExoObjTotal, R7, R8
	ADD  $const_hkPromTotal, R8, R10
	ADD  $const_hkReactTotal, R10, R3
	MOVD R3, const_hkHeapNext(R1)
	// The object: an exotic cell of one direct entry, of %Promise.prototype% over the cell.
	ADD  R7, R1, R3
	MOVD $const_hkExoObjHeader, R6
	MOVD R6, (R3)
	STP  (ZR, ZR), 8(R3)
	MOVD ZR, 24(R3)
	MOVD ZR, const_hkEntriesStart(R3)
	MOVWU const_hkPromiseProto(R1), R6
	MOVW R6, const_hkObjProto(R3)
	MOVW R8, const_hkObjInt(R3)
	// The cell: pending and handled, its list the reaction, its object R7.
	ADD  R8, R1, R3
	MOVD $(const_hkPromHeader|const_hkPromHandled), R6
	MOVD R6, (R3)
	LSL  $32, R10, R9
	ORR  R7<<32, R10, R6
	STP  (R9, R6), 8(R3)
	STP  (ZR, ZR), 24(R3)
	// The reaction: a ReactBoundOne of the controller on the cell, its handlers data[24] and data[25].
	ADD  R10, R1, R3
	MOVD $const_hkReactHeader, R6
	MOVD R6, (R3)
	MOVD $const_hkReactBoundOne, R6
	ORR  R8<<32, R6, R6
	STP  (R6, ZR), 8(R3)
	MOVW R15, 24(R3)
	MOVW ZR, 28(R3)
	LDP  (const_hkElemCellBase+384)(R4), (R5, R6)
	STP  (R5, R6), const_hkReactFulfill(R3)
	LDP  (const_hkElemCellBase+400)(R4), (R5, R6)
	STP  (R5, R6), const_hkReactReject(R3)
	LDP  const_hkContinuation(R1), (R5, R6)
	STP  (R5, R6), const_hkReactCtx(R3)
	// The transform's backpressure-change promise the new one; its flags.
	MOVD $const_hkKindObject, R6
	STP  (R6, R7), (R12)
	SDATA(24, R7)
	SFIELD(R11, R7, R8, R3)
	FMOVD 8(R8), F0
	FCVTZSD F0, R3
	SDATA(360, R7)
	BIC  R7, R3, R3
	SDATA(376, R7)
	ORR  R7, R3, R3
	SCVTFD R3, F0
	FMOVD F0, 8(R8)
answer:
	OUTSLOT(R5)
	MOVD $const_hkKindUndef, R6
	STP  (R6, ZR), (R5)
	JMP  (R17)
refill:
	REFILL(room)
handoff:
	HANDOFF

// handQueueJob: a callable job's enqueue (js.FastQueueJob, node's queueMicrotask): its one argument,
// a function, queued as runtime.VM.QueueJob queues it, a value.ReactCallback reaction under the
// continuation-preserved data current; the answer undefined. Another argument count, a non-function,
// a full young generation and an old job-queue tail outside the remembered set hand off.
TEXT ·handQueueJob(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $32, R9, R5
	AND  $0xFFFF, R5, R5
	CMP  $1, R5
	BNE  handoff
	MOVD 32(R3), R5
	CMP  $const_hkKindFunction, R5
	BNE  handoff
	// R13: the job queue's tail, young or remembered.
	MOVWU const_hkJobTail(R1), R13
	CBZW R13, alloc
	ADD  R13, R1, R7
	MOVBU const_hkGCFlags(R7), R7
	TBZ  $const_hkOldBit, R7, alloc
	TBZ  $const_hkRememberedBit, R7, handoff
alloc:
	// R8: the reaction, R10 its address.
rebump:
	MOVD const_hkHeapNext(R1), R8
	ADD  $const_hkReactTotal, R8, R7
	MOVD const_hkHeapLimit(R1), R10
	CMP  R10, R7
	BHI  refill
	MOVD R7, const_hkHeapNext(R1)
	ADD  R8, R1, R10
	MOVD $const_hkReactHeader, R7
	MOVD R7, (R10)
	MOVD $const_hkReactCallback, R7
	STP  (R7, ZR), 8(R10)
	MOVD ZR, 24(R10)
	LDP  32(R3), (R5, R6)
	STP  (R5, R6), const_hkReactFulfill(R10)
	MOVD $const_hkKindUndef, R5
	STP  (R5, ZR), const_hkReactReject(R10)
	LDP  const_hkContinuation(R1), (R6, R7)
	STP  (R6, R7), const_hkReactCtx(R10)
	CBNZW R13, link
	MOVW R8, const_hkJobHead(R1)
	B    tail
link:
	ADD  R13, R1, R7
	MOVW R8, const_hkReactNext(R7)
tail:
	MOVW R8, const_hkJobTail(R1)
	OUTSLOT(R4)
	STP  (R5, ZR), (R4)
	JMP  (R17)
refill:
	REFILL(rebump)
handoff:
	HANDOFF

// handSinkClosed: a writable stream's steps when its sink's close fulfills (js.FastSinkClosed,
// WritableStreamFinishInFlightClose), the stream its first argument, for a writable stream (its flags,
// field data[2], with the bits data[3] being data[4]): the close's promise (field data[1]) fulfilled
// with undefined and the field undefined, the flags' bits data[3] made data[5], and the closed promise
// (field data[7]) of its writer (field data[6]) fulfilled; the answer undefined. It runs while the
// promise protector holds, for pending promises, and promises and job queue tails young or remembered
// (as handResolveFn). Anything else, an erroring stream among it, hands off with nothing written.
TEXT ·handSinkClosed(SB), NOSPLIT|NOFRAME, $0-0
	MOVWU const_hkPromiseProto(R1), R5
	CBZ  R5, handoff
	FASTDATA(R4, 8, R5)
	LSR  $32, R9, R5
	ANDS $0xFFFF, R5, R5
	BEQ  handoff
	MOVD 32(R3), R5
	CMP  $const_hkKindObject, R5
	BNE  handoff
	// R13: the key, R10 the stream's fields.
	MOVWU (const_hkElemCellBase+8)(R4), R13
	MOVWU 40(R3), R5
	SFIELDS(R5, R13, R10, R7)
	// R14: the close's promise cell.
	SDATA(24, R7)
	SFIELD(R10, R7, R8, R11)
	SKIND(R8, const_hkKindObject, R11)
	MOVWU 8(R8), R5
	SPROMISE(R5, R14, R11)
	// The stream writable; R15 the flags it is to have, closed.
	SDATA(40, R7)
	SFIELD(R10, R7, R8, R11)
	SKIND(R8, const_hkKindNumber, R11)
	FMOVD 8(R8), F0
	FCVTZSD F0, R15
	SDATA(56, R7)
	AND  R7, R15, R11
	BIC  R7, R15, R15
	SDATA(72, R7)
	CMP  R7, R11
	BNE  handoff
	SDATA(88, R7)
	ORR  R7, R15, R15
	// R3: the writer's closed promise cell, 0 for none.
	MOVD ZR, R3
	SDATA(104, R7)
	SFIELD(R10, R7, R8, R11)
	MOVD (R8), R11
	CMP  $const_hkKindUndef, R11
	BEQ  barrier
	CMP  $const_hkKindObject, R11
	BNE  handoff
	MOVWU 8(R8), R5
	SFIELDS(R5, R13, R11, R7)
	SDATA(120, R7)
	SFIELD(R11, R7, R8, R5)
	SKIND(R8, const_hkKindObject, R5)
	MOVWU 8(R8), R5
	SPROMISE(R5, R3, R11)
barrier:
	// The promises young or remembered, and the job queue's tail each one's
	// reactions join (the queue's, then the close's last reaction), R5.
	SUB  R1, R14, R11
	SREMEMBERED(R11, R12)
	CBZ  R3, ctail
	SUB  R1, R3, R11
	SREMEMBERED(R11, R12)
ctail:
	MOVWU const_hkJobTail(R1), R5
	MOVWU const_hkPromHead(R14), R11
	CBZ  R11, wtail
	CBZ  R5, clast
	SREMEMBERED(R5, R12)
clast:
	MOVWU const_hkPromTail(R14), R5
wtail:
	CBZ  R3, commit
	MOVWU const_hkPromHead(R3), R11
	CBZ  R11, commit
	CBZ  R5, commit
	SREMEMBERED(R5, R12)
commit:
	// The close no longer in flight, the stream closed.
	SDATA(24, R7)
	SFIELD(R10, R7, R8, R11)
	MOVD $const_hkKindUndef, R11
	STP  (R11, ZR), (R8)
	SDATA(40, R7)
	SFIELD(R10, R7, R8, R11)
	SCVTFD R15, F0
	FMOVD F0, 8(R8)
	// The close's promise fulfilled, its reactions joining the job queue, then the closed promise's.
	MOVD $const_hkPromFulfilled, R11
	MOVW R11, const_hkPromState(R14)
	MOVD $const_hkKindUndef, R11
	STP  (R11, ZR), const_hkPromResult(R14)
	MOVWU const_hkPromHead(R14), R11
	CBZ  R11, cdone
	MOVWU const_hkPromTail(R14), R12
	MOVW ZR, const_hkPromHead(R14)
	MOVW ZR, const_hkPromTail(R14)
	MOVWU const_hkJobTail(R1), R13
	CBNZ R13, clink
	MOVW R11, const_hkJobHead(R1)
	B    cjoined
clink:
	ADD  R13, R1, R13
	MOVW R11, const_hkReactNext(R13)
cjoined:
	MOVW R12, const_hkJobTail(R1)
cdone:
	CBZ  R3, answer
	MOVD $const_hkPromFulfilled, R11
	MOVW R11, const_hkPromState(R3)
	MOVD $const_hkKindUndef, R11
	STP  (R11, ZR), const_hkPromResult(R3)
	MOVWU const_hkPromHead(R3), R11
	CBZ  R11, answer
	MOVWU const_hkPromTail(R3), R12
	MOVW ZR, const_hkPromHead(R3)
	MOVW ZR, const_hkPromTail(R3)
	MOVWU const_hkJobTail(R1), R13
	CBNZ R13, wlink
	MOVW R11, const_hkJobHead(R1)
	B    wjoined
wlink:
	ADD  R13, R1, R13
	MOVW R11, const_hkReactNext(R13)
wjoined:
	MOVW R12, const_hkJobTail(R1)
answer:
	OUTSLOT(R5)
	MOVD $const_hkKindUndef, R6
	STP  (R6, ZR), (R5)
	JMP  (R17)
handoff:
	HANDOFF

// handIsInstance: a fast path (js.FastInstanceOf) answering whether its first argument is an
// instance of the function in data slot 1: handInstanceofCore with slot a the out slot, b the
// argument and c the data slot. No argument hands off.
TEXT ·handIsInstance(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $32, R9, R5
	ANDS $0xFFFF, R5, R5
	BEQ  handoff
	FASTDATA(R6, 2, R7)
	MOVD const_hkStackSP(R1), R10
	ADD  R10, R1, R10
	ADD  $const_hkFrameHeader, R10, R10
	ADD  $32, R3, R11
	ADD  $(const_hkElemSlots+16), R6, R12
	B    ·handInstanceofCore(SB)
handoff:
	HANDOFF

// handMapSize: get Map.prototype.size of a Map (HandMapSize): its table's live count. Anything else
// hands off.
TEXT ·handMapSize(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $const_hkTagMapTable, R12
	B    ·handCollSize(SB)

// handSetSize: get Set.prototype.size of a Set (HandSetSize), as handMapSize.
TEXT ·handSetSize(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $const_hkTagSetTable, R12
	B    ·handCollSize(SB)

// handCollSize: the live count of the receiver's table cell, whose tag must be R12.
TEXT ·handCollSize(SB), NOSPLIT|NOFRAME, $0-0
	MOVD (R3), R5
	CMP  $const_hkKindObject, R5
	BNE  handoff
	MOVWU 8(R3), R5
	ADD  R5, R1, R5
	MOVWU const_hkObjInt(R5), R5
	CBZ  R5, handoff
	ADD  R5, R1, R5
	MOVBU (R5), R6
	CMP  R12, R6
	BNE  handoff
	MOVWU const_hkHTSize(R5), R5
	SCVTFD R5, F0
	OUTSLOT(R4)
	MOVD $const_hkKindNumber, R6
	MOVD R6, (R4)
	FMOVD F0, 8(R4)
	JMP  (R17)
handoff:
	HANDOFF

// handPyNewInstance: an instance of a Python class made from its construct plan (mem.PyCtor*), whose
// body R10 is, for the call template that calls its __init__ (py/runtime noteCtorPlan): a block of the
// plan's bytes off its free list or out of the allocation buffer, as the templates' allocations take
// one, its prefix word holding two references (the call's slot b and __init__'s self), the plan's
// mold copied into it, its class counted once more (the instance holds two references to it, slot b's
// passing to it), and its birth logged, and, when the plan names slot values, their tuple, the block's
// rest, named by the instance and its birth logged. R10 is then the instance. A full births log,
// allocation off and a full buffer hand off. It uses R8, R9, R11, R12, R14 and R16.
TEXT ·handPyNewInstance(SB), NOSPLIT|NOFRAME, $0-0
	MOVD const_hkBirthLog(R1), R8
	LSR  $32, R8, R9
	ADD  $1, R9, R9
	MOVWU R8, R11
	ADD  R11, R1, R11
	MOVWU const_hkBirthLogRoom(R11), R11
	CMP  R11, R9
	BHS  handoff
	MOVD const_hkPrefixLimit(R1), R11
	CBZ  R11, handoff
	ADD  R10, R1, R10
	MOVWU const_hkCtorFree(R10), R12
	CBZ  R12, buffer
	MOVWU R8, R14
	ADD  R14, R12, R12
	ADD  R12, R1, R12
	MOVWU (R12), R14
	CBZ  R14, buffer
	ADD  R14, R1, R16
	MOVWU const_hkFreeLink(R16), R16
	MOVW R16, (R12)
	MOVWU R8, R12
	ADD  R12, R1, R12
	MOVD const_hkFreePopped(R12), R16
	MOVWU const_hkCtorTotal(R10), R9
	ADD  R9, R16, R16
	MOVD R16, const_hkFreePopped(R12)
	B    got
buffer:
	MOVD const_hkHeapNext(R1), R14
	MOVWU const_hkCtorTotal(R10), R12
	ADD  R14, R12, R12
	MOVD const_hkPrefixLimit(R1), R11
	CMP  R11, R12
	BHI  refill
	MOVD R12, const_hkHeapNext(R1)
got:
	MOVD $const_hkPyPrefixTwo, R12
	ADD  R14, R1, R16
	MOVD R12, (R16)
	ADD  $const_hkCellPrefix, R14, R14
	ADD  $const_hkCellPrefix, R16, R16
	MOVWU const_hkCtorTotal(R10), R12
	SUB  $const_hkCellPrefix, R12, R12
	ADD  $const_hkCtorMold, R10, R11
copy:
	CMP  $16, R12
	BLO  tail
	LDP.P 16(R11), (R8, R9)
	STP.P (R8, R9), 16(R16)
	SUB  $16, R12, R12
	B    copy
tail:
	CBZ  R12, copied
	MOVD (R11), R8
	MOVD R8, (R16)
copied:
	MOVWU const_hkCtorClass(R10), R8
	ADD  R8, R1, R8
	SUB  $const_hkCellPrefix, R8, R8
	MOVD (R8), R9
	TBNZ $8, R9, classed
	MOVD $const_hkPyRCOne, R12
	ADD  R12, R9, R9
	MOVD R9, (R8)
classed:
	MOVD const_hkBirthLog(R1), R8
	LSR  $32, R8, R9
	MOVWU R8, R12
	ADD  R9<<2, R12, R12
	ADD  R12, R1, R12
	MOVW R14, (R12)
	MOVD $0x100000000, R9
	ADD  R9, R8, R8
	MOVWU const_hkCtorSlots(R10), R11
	CBZ  R11, logged
	LSR  $16, R11, R16
	ADD  R14, R16, R16
	AND  $0xFFFF, R11, R11
	ADD  R14, R11, R11
	ADD  R11, R1, R11
	MOVW R16, (R11)
	MOVW R16, 4(R12)
	ADD  R9, R8, R8
logged:
	MOVD R8, const_hkBirthLog(R1)
	MOVD R14, R10
	JMP  (R17)
refill:
	REFILL(buffer)
handoff:
	HANDOFF

// handPyPackArgs: hand_amd64.s's, R4 the callee's entry (its address), R10 the window offset of the
// call's first argument and R11 the argument count. It uses R8-R12, R14 and R16.
TEXT ·handPyPackArgs(SB), NOSPLIT|NOFRAME, $0-0
	MOVWU const_hkFnTabParams(R4), R9
	SUBSW R9, R11, R11
	BLS  handoff
	ADD  R9<<4, R10, R10
	ADD  R0, R10, R10
	MOVD const_hkBirthLog(R1), R8
	LSR  $32, R8, R9
	MOVWU R8, R12
	ADD  R12, R1, R12
	MOVWU const_hkBirthLogRoom(R12), R12
	CMP  R12, R9
	BHS  handoff
	MOVD const_hkPrefixLimit(R1), R12
	CBZ  R12, handoff
	// R9: the block's bytes, the class of its free list in R12.
	LSL  $4, R11, R9
	ADD  $const_hkPyElemsBase, R9, R9
	LSR  $3, R9, R12
	CMP  $const_hkFreeArenaMax, R12
	BHI  buffer
	MOVWU R8, R14
	ADD  R12<<2, R14, R14
	ADD  $const_hkFreeHeadsBase, R14, R14
	ADD  R14, R1, R14
	MOVWU (R14), R12
	CBZ  R12, buffer
	ADD  R12, R1, R16
	MOVWU const_hkFreeLink(R16), R16
	MOVW R16, (R14)
	MOVWU R8, R14
	ADD  R14, R1, R14
	MOVD const_hkFreePopped(R14), R16
	ADD  R9, R16, R16
	MOVD R16, const_hkFreePopped(R14)
	B    got
buffer:
	MOVD const_hkHeapNext(R1), R12
	ADD  R12, R9, R14
	MOVD const_hkPrefixLimit(R1), R16
	CMP  R16, R14
	BHI  refill
	MOVD R14, const_hkHeapNext(R1)
got:
	// R12: the block, then its cell; R16 the cell's address.
	ADD  R12, R1, R16
	MOVD $const_hkPyPrefixOne, R14
	MOVD R14, (R16)
	ADD  $const_hkCellPrefix, R12, R12
	ADD  $const_hkCellPrefix, R16, R16
	SUB  $const_hkCellPrefix, R9, R14
	LSL  $32, R14, R14
	MOVD $const_hkPyElemsHeader, R9
	ORR  R9, R14, R14
	MOVD R14, (R16)
	ORR  R11<<32, R11, R14
	MOVD R14, const_hkElemLength(R16)
	MOVD ZR, const_hkElemFlags(R16)
	LSR  $32, R8, R9
	MOVWU R8, R14
	ADD  R9<<2, R14, R14
	ADD  R14, R1, R14
	MOVW R12, (R14)
	MOVD $0x100000000, R9
	ADD  R9, R8, R8
	MOVD R8, const_hkBirthLog(R1)
	ADD  $const_hkElemSlots, R16, R14
	MOVD R10, R9
move:
	LDP  (R9), (R8, R16)
	STP.P (R8, R16), 16(R14)
	STP.P (ZR, ZR), 16(R9)
	SUBS $1, R11, R11
	BNE  move
	MOVD $const_hkPyKTuple, R8
	STP  (R8, R12), (R10)
	JMP  (R17)
refill:
	REFILL(buffer)
handoff:
	HANDOFF

// handPyStrLower and handPyStrUpper: str.lower() and str.upper() (handPyStrCase), R9 the first
// letter the case mapping changes.
TEXT ·handPyStrLower(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $65, R9
	B    ·handPyStrCase(SB)

TEXT ·handPyStrUpper(SB), NOSPLIT|NOFRAME, $0-0
	MOVD $97, R9
	B    ·handPyStrCase(SB)

// handPyStrCase: hand_amd64.s's. R4: the str's cell, R7 its length, R16 the new cell's offset and
// R15 its address.
TEXT ·handPyStrCase(SB), NOSPLIT|NOFRAME, $0-0
	MOVD (R3), R4
	CMP  $const_hkKindString, R4
	BNE  handoff
	MOVWU 8(R3), R4
	ADD  R4, R1, R4
	MOVBU (R4), R5
	CMP  $const_hkTagString, R5
	BNE  handoff
	MOVHU const_hkStrAux(R4), R5
	AND  $const_hkAsciiMask, R5, R6
	CMP  $const_hkAsciiNo, R6
	BEQ  handoff
	MOVWU const_hkBody(R4), R7
	ADD  $const_hkStrBytes, R4, R8
	MOVD ZR, R13
scan:
	CBZ  R7, scanned
	MOVBU.P 1(R8), R10
	TBNZ $7, R10, nonascii
	SUB  R9, R10, R10
	CMP  $26, R10
	CINC LO, R13, R13
	SUB  $1, R7, R7
	B    scan
nonascii:
	ORR  $const_hkAsciiNo, R5, R5
	MOVH R5, const_hkStrAux(R4)
	B    handoff
scanned:
	ORR  $const_hkAsciiYes, R5, R5
	MOVH R5, const_hkStrAux(R4)
	CBNZ R13, alloc
	OUTSLOT(R4)
	LDP  (R3), (R5, R6)
	STP  (R5, R6), (R4)
	JMP  (R17)
alloc:
	// R12: the block's bytes, R11 the ceiling, R13 the births log's body.
	MOVWU const_hkBody(R4), R7
	ADD  $(const_hkPyStrFixed+7), R7, R12
	AND  $0xFFFFFFFFFFFFFFF8, R12, R12
	MOVD const_hkPrefixLimit(R1), R11
	CBZ  R11, handoff
	MOVWU const_hkBirthLog(R1), R13
	CBZ  R13, handoff
	LSR  $3, R12, R14
	CMP  $const_hkFreeArenaMin, R14
	BLO  buffer
	CMP  $const_hkFreeArenaMax, R14
	BHI  buffer
	ADD  R14<<2, R13, R6
	ADD  $const_hkFreeHeadsBase, R6, R6
	ADD  R6, R1, R6
	MOVWU (R6), R16
	CBZ  R16, buffer
	ADD  R16, R1, R10
	MOVWU const_hkFreeLink(R10), R10
	MOVW R10, (R6)
	ADD  R13, R1, R6
	MOVD const_hkFreePopped(R6), R10
	ADD  R12, R10, R10
	MOVD R10, const_hkFreePopped(R6)
	B    got
buffer:
	MOVD const_hkHeapNext(R1), R16
	ADD  R16, R12, R10
	MOVD const_hkPrefixLimit(R1), R11
	CMP  R11, R10
	BHI  refill
	MOVD R10, const_hkHeapNext(R1)
got:
	ADD  R16, R1, R15
	MOVD $const_hkPyPrefixZero, R10
	MOVD R10, (R15)
	ADD  $const_hkCellPrefix, R16, R16
	ADD  $const_hkCellPrefix, R15, R15
	SUB  $const_hkCellPrefix, R12, R10
	MOVD $const_hkPyStrHeader, R6
	ORR  R10<<32, R6, R6
	MOVD R6, (R15)
	ORR  R7<<32, R7, R6
	MOVD R6, const_hkBody(R15)
	ADD  R10, R15, R6
	MOVD ZR, -8(R6)
	ADD  $const_hkStrBytes, R4, R8
	ADD  $const_hkStrBytes, R15, R14
flip:
	CBZ  R7, made
	MOVBU.P 1(R8), R6
	SUB  R9, R6, R10
	CMP  $26, R10
	BHS  keep
	EOR  $0x20, R6, R6
keep:
	MOVB.P R6, 1(R14)
	SUB  $1, R7, R7
	B    flip
made:
	OUTSLOT(R4)
	MOVD $const_hkKindString, R6
	MOVD R6, (R4)
	MOVD R16, 8(R4)
	JMP  (R17)
refill:
	REFILL(buffer)
handoff:
	HANDOFF

// handGetterKernelRet is where a getter's kernel that handGetterCall runs returns: its answer, in the
// out slot, to the read's landing (GetterLanding); its decline, 4 bytes on, made in place
// (handGoCall, the getter's operands in the scratch words).
TEXT ·handGetterKernelRet(SB), NOSPLIT|NOFRAME, $0-0
	B    answered
	MOVD const_hkScratch2(R1), R17
	MOVD const_hkGoCall(R1), R16
	JMP  (R16)
answered:
	MOVD const_hkScratch2(R1), R17
	ADD  $const_hkGetterLanding, R17, R17
	JMP  (R17)

// handNativeLand is where a builtin kernel handCall runs returns: its answer to the site's return
// (hkScratch2); its decline, 4 bytes on, made in place (handGoCall).
TEXT ·handNativeLand(SB), NOSPLIT|NOFRAME, $0-0
	B    answered
	MOVD const_hkScratch2(R1), R17
	B    ·handNativeDecline(SB)
answered:
	MOVD const_hkScratch2(R1), R17
	JMP  (R17)


// handNativeDecline is handNativeLand's decline: hand_amd64.s's.
TEXT ·handNativeDecline(SB), NOSPLIT|NOFRAME, $0-0
	MOVD const_hkCoreOut(R1), R4
	MOVWU R4, R5
	CMP  $const_hkOutCallJS, R5
	BNE  gocall
	MOVD ZR, const_hkCoreOut(R1)
	MOVWU const_hkKernelCont(R1), R5
	CBZW R5, gocall
	B    ·handKernelCall(SB)
gocall:
	MOVD const_hkGoCall(R1), R16
	JMP  (R16)

// handKernelLand is where a kernel handKernelResume runs again returns: its answer, the run pending
// no more, to the call site's resume (hkScratch2); its decline, 4 bytes on (handKernelDecline).
TEXT ·handKernelLand(SB), NOSPLIT|NOFRAME, $0-0
	B    answered
	MOVD const_hkScratch2(R1), R17
	B    ·handKernelDecline(SB)
answered:
	MOVW ZR, const_hkCorePending(R1)
	MOVD ZR, const_hkCoreOut(R1)
	MOVD const_hkScratch2(R1), R17
	JMP  (R17)

// handKernelDecline is handKernelLand's decline: hand_amd64.s's.
TEXT ·handKernelDecline(SB), NOSPLIT|NOFRAME, $0-0
	MOVD const_hkCoreOut(R1), R4
	MOVD ZR, const_hkCoreOut(R1)
	MOVWU R4, R5
	CMP  $const_hkOutCallJS, R5
	BNE  gocall
	B    ·handKernelCall(SB)
gocall:
	MOVD const_hkGoCall(R1), R16
	JMP  (R16)

// handKernelCall: hand_amd64.s's, R4 the outcome word, R17 the call site's resume and R3 the builtin
// call's operands; the callee in hkScratch2 and this in hkScratch0 for handCallJS.
TEXT ·handKernelCall(SB), NOSPLIT|NOFRAME, $0-0
	LSR  $32, R4, R4
	MOVD const_hkStackSP(R1), R5
	ADD  R5, R1, R12
	ADD  $const_hkFrameHeader, R12, R12
	MOVD const_hkCJFn(R12), R7
	CMP  $const_hkKindFunction, R7
	BNE  togo
	MOVWU const_hkCJFn+8(R12), R7
	ADD  R7, R1, R7
	MOVWU const_hkObjFlags(R7), R7
	LSRW $const_hkFuncIDShift, R7, R7
	CBZW R7, togo
	MOVWU const_hkKernelCont(R1), R6
	SUBW $1, R6, R6
	MOVWU const_hkFnTab(R1), R7
	ADD  R1, R7, R7
	ADD  R6<<const_hkFnTabShift, R7, R6
	MOVBU const_hkFnTabFlags+1(R6), R7
	MOVBU const_hkRealm(R1), R8
	CMP  R8, R7
	BNE  togo
	MOVWU const_hkFnTabFrame(R6), R7
	ADD  R5, R7, R7
	MOVD const_hkStackLimit(R1), R8
	CMP  R8, R7
	BHI  togo
	MOVD R7, const_hkStackSP(R1)
	ADD  R5, R1, R8
	MOVW R5, (R8)
	MOVWU const_hkFnTabFrame(R6), R10
	SUB  $const_hkFrameHeader, R10, R10
	LSR  $4, R10, R10
	MOVW R10, 4(R8)
	// The window past the arguments, to the frame's end, zeroed.
	ADD  R7, R1, R11
	ADD  $const_hkCJArgs, R12, R10
	ADD  R4<<4, R10, R10
zero:
	CMP  R11, R10
	BHS  zeroed
	STP  (ZR, ZR), (R10)
	ADD  $16, R10, R10
	B    zero
zeroed:
	MOVWU const_hkScratch0(R1), R10
	MOVWU const_hkCorePending(R1), R11
	AND  $0xFFFF, R11, R11
	ORR  R11<<32, R10, R10
	ORR  R4<<48, R10, R10
	STP  (ZR, R10), (R12)
	MOVW ZR, const_hkCorePending(R1)
	MOVD const_hkScratch1(R1), R10
	STP  (ZR, R10), const_hkCJOps(R12)
	MOVWU const_hkFnTabMeta(R6), R13
	ADD  R12, R13, R13
	MOVD const_hkCurrent(R1), R10
	LSR  $32, R10, R11
	MOVWU const_hkFnTab(R1), R14
	ADD  R1, R14, R14
	ADD  R11<<const_hkFnTabShift, R14, R14
	MOVD (R14), R14
	SUB  R14, R17, R11
	MOVD const_hkScratch1(R1), R14
	AND  $0xFFFF, R14, R14
	ORR  R14<<32, R11, R11
	STP  (R10, R11), (R13)
	LDP  (R3), (R10, R11)
	STP  (R10, R11), 16(R13)
	LDP  16(R3), (R10, R11)
	STP  (R10, R11), 32(R13)
	MOVWU const_hkKernelCont(R1), R10
	SUB  $1, R10, R10
	ORR  R10<<32, R5, R10
	MOVD R10, const_hkCurrent(R1)
	MOVD R12, R0
	MOVWU const_hkFnTabConsts(R6), R2
	ADD  R1, R2, R2
	LDP  const_hkCJFn(R0), (R10, R11)
	STP  (R10, R11), const_hkScratch2(R1)
	LDP  const_hkCJThis(R0), (R10, R11)
	STP  (R10, R11), const_hkScratch0(R1)
	ADD  $const_hkCJThis, R0, R3
	LSL  $32, R4, R9
	MOVD (R6), R17
	B    ·handCallJS(SB)
togo:
	MOVD const_hkGoCall(R1), R16
	JMP  (R16)

// KCPOP: hand_amd64.s's, the window R0, the constant pool R2, R9 the operands and the resume in R17.
#define KCPOP \
	MOVWU 8(R0), R4; \
	MOVD R4, const_hkScratch0(R1); \
	MOVD const_hkCJOps+8(R0), R9; \
	MOVD R9, const_hkScratch1(R1); \
	MOVWU const_hkKernelCont(R1), R6; \
	SUBW $1, R6, R6; \
	MOVWU const_hkFnTab(R1), R7; \
	ADD  R1, R7, R7; \
	ADD  R6<<const_hkFnTabShift, R7, R6; \
	MOVWU const_hkFnTabMeta(R6), R10; \
	ADD  R0, R10, R10; \
	SUB  R1, R0, R11; \
	SUB  $const_hkFrameHeader, R11, R11; \
	MOVD R11, const_hkStackSP(R1); \
	LDP  (R10), (R11, R12); \
	MOVD R11, const_hkCurrent(R1); \
	MOVWU R11, R13; \
	ADD  R13, R1, R0; \
	ADD  $const_hkFrameHeader, R0, R0; \
	LSR  $32, R11, R11; \
	MOVWU const_hkFnTab(R1), R13; \
	ADD  R1, R13, R13; \
	ADD  R11<<const_hkFnTabShift, R13, R13; \
	MOVWU const_hkFnTabConsts(R13), R2; \
	ADD  R1, R2, R2; \
	MOVWU R12, R12; \
	MOVD (R13), R14; \
	ADD  R14, R12, R17; \
	MOVD R17, const_hkScratch2(R1)

// handKernelResume: hand_amd64.s's.
TEXT ·handKernelResume(SB), NOSPLIT|NOFRAME, $0-0
	MOVD const_hkStackSP(R1), R4
	ADD  R4, R1, R4
	LDP  const_hkFrameHeader(R4), (R5, R6)
	STP  (R5, R6), const_hkCoreCallX(R1)
	MOVD const_hkCJState+8(R0), R5
	MOVD R5, const_hkCoreResume(R1)
	MOVD const_hkCJAux+8(R0), R5
	MOVD R5, const_hkCoreResumeAux(R1)
	LDP  const_hkCJFirst(R0), (R5, R6)
	STP  (R5, R6), const_hkCoreCallY(R1)
	MOVW $const_hkInResume, R5
	MOVD R5, const_hkCoreOut(R1)
	KCPOP
	MOVWU const_hkScratch0(R1), R4
	ADD  R4, R1, R4
	MOVWU const_hkFuncFlags(R4), R7
	LSRW $const_hkNativeShift, R7, R7
	MOVW R7, const_hkCorePending(R1)
	SUB  $1, R7, R7
	LSR  $16, R9, R3
	AND  $0xFFFF, R3, R3
	ADD  R3<<4, R0, R3
	MOVD $·handKernelLand(SB), R17
	MOVD const_hkJitCore(R1), R16
	MOVD (R16)(R7<<3), R16
	JMP  (R16)

// handKernelHandoff: hand_amd64.s's.
TEXT ·handKernelHandoff(SB), NOSPLIT|NOFRAME, $0-0
	MOVWU 12(R0), R4
	AND  $0xFFFF, R4, R4
	MOVW R4, const_hkCorePending(R1)
	KCPOP
	MOVD const_hkGoCall(R1), R16
	JMP  (R16)
// handSiteMiss: hand_amd64.s's, the miss path's address in R17.
TEXT ·handSiteMiss(SB), NOSPLIT|NOFRAME, $0-0
	JMP  (R17)

// labRefill: hand_amd64.s's, entered by a BL with the caller's R30 in HdrLabSave's first word; Z set:
// bump again. It keeps every register but the flags (and R30).
TEXT ·labRefill(SB), NOSPLIT|NOFRAME, $0-0
	// One register a store: a pair's reach stops short of the save words, and the assembler would
	// reach them through R27.
	MOVD R3, const_hkLabSave+8(R1)
	MOVD R4, const_hkLabSave+16(R1)
	MOVD R5, const_hkLabSave+24(R1)
	MOVD R6, const_hkLabSave+32(R1)
	MOVD R7, const_hkLabSave+40(R1)
	// R5: the next entry's address; R4: the ceiling word's; R3: the buffer's end.
	MOVWU const_hkLabBatch(R1), R5
	MOVWU const_hkLabBatch+4(R1), R6
	CMPW R6, R5
	BHS  none
	ADD  R1, R5, R5
	MOVHU const_hkLabFlags+2(R1), R4
	ADD  R1, R4, R4
	MOVD const_hkLabEnd(R1), R3
	MOVD (R4), R6
	CMP  R6, R3
	BNE  none
	// The remainder [R6, R3), if any, a free block of the buffer's flags.
	MOVD const_hkHeapNext(R1), R6
	SUB  R6, R3, R3
	MOVW R3, 8(R5)
	CBZ  R3, move
	LSL  $32, R3, R3
	MOVBU const_hkLabFlags(R1), R7
	ORR  R7<<8, R3, R3
	MOVD R3, (R1)(R6)
move:
	MOVWU (R5), R6
	MOVD R6, const_hkHeapNext(R1)
	MOVWU 4(R5), R3
	ADD  R6, R3, R3
	MOVD R3, (R4)
	MOVD R3, const_hkLabEnd(R1)
	MOVBU 12(R5), R7
	MOVB R7, const_hkLabFlags(R1)
	SUB  R1, R5, R5
	ADD  $const_hkLabEntrySize, R5, R5
	MOVW R5, const_hkLabBatch(R1)
	CMP  R1, R1
	B    out
none:
	CMP  $0, R1
out:
	MOVD const_hkLabSave+8(R1), R3
	MOVD const_hkLabSave+16(R1), R4
	MOVD const_hkLabSave+24(R1), R5
	MOVD const_hkLabSave+32(R1), R6
	MOVD const_hkLabSave+40(R1), R7
	RET

// handPyCountedSwap: HandPyCountedSwap, returning to R17. The old value is R7, R8, the new one R13,
// R15. Uses R10 and R12.
TEXT ·handPyCountedSwap(SB), NOSPLIT|NOFRAME, $0-0
	ADD  R7, R1, R10
	MOVBU const_hkHdrPyCounted(R10), R10
	TBZ  $0, R10, incref
	CBZ  R8, incref
	SUB  $const_hkCellPrefix, R8, R10
	MOVD (R1)(R10), R12
	TST  $const_hkPyRCImmortal, R12
	BNE  incref
	CMP  $(2*const_hkPyRCOne), R12
	BLO  fail
incref:
	ADD  R13, R1, R10
	MOVBU const_hkHdrPyCounted(R10), R10
	TBZ  $0, R10, decref
	CBZ  R15, decref
	SUB  $const_hkCellPrefix, R15, R10
	MOVD (R1)(R10), R12
	TST  $const_hkPyRCImmortalDead, R12
	BNE  special
	ADD  $const_hkPyRCOne, R12
	MOVD R12, (R1)(R10)
	B    decref
special:
	TST  $const_hkPyRCImmortal, R12
	BEQ  fail
decref:
	ADD  R7, R1, R10
	MOVBU const_hkHdrPyCounted(R10), R10
	TBZ  $0, R10, done
	CBZ  R8, done
	SUB  $const_hkCellPrefix, R8, R10
	MOVD (R1)(R10), R12
	TST  $const_hkPyRCImmortal, R12
	BNE  done
	SUB  $const_hkPyRCOne, R12
	MOVD R12, (R1)(R10)
done:
	CMP  R10, R10
	JMP  (R17)
fail:
	MOVD $1, R10
	CMP  $0, R10
	JMP  (R17)

// handPyIncRef: HandPyIncRef, returning to R17. Uses R10 and R12.
TEXT ·handPyIncRef(SB), NOSPLIT|NOFRAME, $0-0
	ADD  R13, R1, R10
	MOVBU const_hkHdrPyCounted(R10), R10
	TBZ  $0, R10, done
	CBZ  R15, done
	SUB  $const_hkCellPrefix, R15, R10
	MOVD (R1)(R10), R12
	TST  $const_hkPyRCImmortalDead, R12
	BNE  special
	ADD  $const_hkPyRCOne, R12
	MOVD R12, (R1)(R10)
done:
	CMP  R10, R10
	JMP  (R17)
special:
	TST  $const_hkPyRCImmortal, R12
	BNE  done
	MOVD $1, R10
	CMP  $0, R10
	JMP  (R17)

// handPyAlloc: HandPyAlloc, returning to R17. R11 serves as a scratch until the end.
TEXT ·handPyAlloc(SB), NOSPLIT|NOFRAME, $0-0
	MOVD const_hkBirthLog(R1), R9
	LSR  $32, R9, R11
	MOVWU R9, R16
	ADD  R1, R16, R16
	MOVWU const_hkBirthLogRoom(R16), R12
	CMPW R12, R11
	BHS  fail
	MOVD const_hkPrefixLimit(R1), R12
	CBZ  R12, fail
again:
	// R12: the bytes the buffer gives, for the blocks no free list has.
	MOVD ZR, R12
	LSR  $3, R13, R15
	CMP  $const_hkFreeArenaMin, R15
	BLO  bufA
	CMP  $const_hkFreeArenaMax, R15
	BHI  bufA
	ADD  R15<<2, R16, R15
	ADD  $const_hkFreeHeadsBase, R15, R15
	MOVWU (R15), R15
	CBNZ R15, needB
bufA:
	ADD  R13, R12, R12
needB:
	CBZ  R14, room
	LSR  $3, R14, R15
	CMP  $const_hkFreeArenaMin, R15
	BLO  bufB
	CMP  $const_hkFreeArenaMax, R15
	BHI  bufB
	ADD  R15<<2, R16, R15
	ADD  $const_hkFreeHeadsBase, R15, R15
	MOVWU (R15), R15
	CBNZ R15, room
bufB:
	ADD  R14, R12, R12
room:
	MOVD const_hkHeapNext(R1), R15
	ADD  R15, R12, R12
	MOVD const_hkPrefixLimit(R1), R15
	CMP  R15, R12
	BHI  refill
	LSR  $3, R13, R15
	CMP  $const_hkFreeArenaMin, R15
	BLO  bumpA
	CMP  $const_hkFreeArenaMax, R15
	BHI  bumpA
	ADD  R15<<2, R16, R15
	ADD  $const_hkFreeHeadsBase, R15, R15
	MOVWU (R15), R12
	CBZ  R12, bumpA
	ADD  R12, R1, R11
	MOVWU const_hkFreeLink(R11), R11
	MOVW R11, (R15)
	MOVD const_hkFreePopped(R16), R11
	ADD  R13, R11, R11
	MOVD R11, const_hkFreePopped(R16)
	MOVD R12, R13
	B    takeB
bumpA:
	MOVD const_hkHeapNext(R1), R12
	ADD  R12, R13, R11
	MOVD R11, const_hkHeapNext(R1)
	MOVD R12, R13
takeB:
	CBZ  R14, done
	LSR  $3, R14, R15
	CMP  $const_hkFreeArenaMin, R15
	BLO  bumpB
	CMP  $const_hkFreeArenaMax, R15
	BHI  bumpB
	ADD  R15<<2, R16, R15
	ADD  $const_hkFreeHeadsBase, R15, R15
	MOVWU (R15), R12
	CBZ  R12, bumpB
	ADD  R12, R1, R11
	MOVWU const_hkFreeLink(R11), R11
	MOVW R11, (R15)
	MOVD const_hkFreePopped(R16), R11
	ADD  R14, R11, R11
	MOVD R11, const_hkFreePopped(R16)
	MOVD R12, R14
	B    done
bumpB:
	MOVD const_hkHeapNext(R1), R12
	ADD  R12, R14, R11
	MOVD R11, const_hkHeapNext(R1)
	MOVD R12, R14
done:
	LSR  $32, R9, R11
	CMP  R11, R11
	JMP  (R17)
refill:
	MOVD R30, const_hkLabSave(R1)
	CALL ·labRefill(SB)
	MOVD const_hkLabSave(R1), R30
	BEQ  again
fail:
	MOVD $1, R12
	CMP  $0, R12
	JMP  (R17)

// handPyAliveRange: HandPyAliveRange, returning to R17.
TEXT ·handPyAliveRange(SB), NOSPLIT|NOFRAME, $0-0
	ADD  R0, R12, R12
loop:
	MOVD (R12), R7
	ADD  R7, R1, R8
	MOVBU const_hkHdrPyCounted(R8), R8
	TBZ  $0, R8, next
	MOVD 8(R12), R8
	CBZ  R8, next
	SUB  $const_hkCellPrefix, R8, R8
	MOVD (R1)(R8), R8
	AND  $const_hkPyRCImmortalDead, R8, R8
	CMP  $const_hkPyRCDead, R8
	BEQ  dead
next:
	ADD  $16, R12, R12
	SUBS $1, R10, R10
	BNE  loop
	JMP  (R17)
dead:
	MOVD $1, R12
	CMP  $0, R12
	JMP  (R17)

// handPyFillElems: HandPyFillElems, returning to R17.
TEXT ·handPyFillElems(SB), NOSPLIT|NOFRAME, $0-0
	ADD  R0, R12, R12
	ADD  $(const_hkCellPrefix+const_hkPyElemKind), R15, R15
loop:
	MOVD (R12), R7
	MOVD 8(R12), R8
	TBZ  $0, R11, count
	MOVD ZR, (R12)
	MOVD ZR, 8(R12)
	B    store
count:
	ADD  R7, R1, R9
	MOVBU const_hkHdrPyCounted(R9), R9
	TBZ  $0, R9, store
	CBZ  R8, store
	SUB  $const_hkCellPrefix, R8, R9
	MOVD (R1)(R9), R16
	TST  $const_hkPyRCImmortal, R16
	BNE  store
	ADD  $const_hkPyRCOne, R16
	MOVD R16, (R1)(R9)
store:
	MOVD R7, (R15)
	MOVD R8, 8(R15)
	ADD  $16, R15, R15
	ADD  $16, R12, R12
	LSR  $1, R11, R11
	SUBS $1, R10, R10
	BNE  loop
	JMP  (R17)

// handPyDeathAlive: HandPyDeathAlive, returning to R17.
TEXT ·handPyDeathAlive(SB), NOSPLIT|NOFRAME, $0-0
	ADD   R0, R12, R12
	MOVD  (R12), R7
	ADD   R7, R1, R8
	MOVBU const_hkHdrPyCounted(R8), R8
	TBZ   $0, R8, alive
	MOVD  8(R12), R8
	CBZ   R8, alive
	SUB   $const_hkCellPrefix, R8, R8
	MOVD  (R1)(R8), R8
	TST   $const_hkPyRCImmortal, R8
	BNE   alive
	CMP   R10, R8
	BLO   dying
alive:
	CMP  R12, R12
	JMP  (R17)
dying:
	MOVD $1, R12
	CMP  $0, R12
	JMP  (R17)

// handPyDeathRelease: HandPyDeathRelease, returning to R17.
TEXT ·handPyDeathRelease(SB), NOSPLIT|NOFRAME, $0-0
	ADD   R0, R12, R12
	MOVD  (R12), R7
	ADD   R7, R1, R8
	MOVBU const_hkHdrPyCounted(R8), R8
	TBZ   $0, R8, unbind
	MOVD  8(R12), R8
	CBZ   R8, unbind
	SUB   $const_hkCellPrefix, R8, R10
	MOVD  (R1)(R10), R7
	TST   $const_hkPyRCImmortal, R7
	BNE   unbind
	SUB   $const_hkPyRCOne, R7, R7
	MOVD  R7, (R1)(R10)
unbind:
	STP  (ZR, ZR), (R12)
	JMP  (R17)

// handGetIC: hand_amd64.s's. R12 the receiver's ref, R13 the key, R15 the site's entry, R17 where a
// miss returns; a hit leaves the value in R14 and R15 and returns ICReturn bytes past R17. It uses R3
// to R7 and R16.
TEXT ·handGetIC(SB), NOSPLIT|NOFRAME, $0-0
	ADD   R12, R1, R3
	MOVWU const_hkObjShape(R3), R6
	CBZ   R6, miss
	ADD   R15, R1, R4
	ICWAY(R4, R6, R5, R7, miss, gic1, gic2, gic3, gicway)
	TSTW  $const_hkICKindM, R5
	BNE   past
	ADD   R5, R3, R3
	LDP   (R3), (R14, R15)
	ADD   $const_hkICReturn, R17
	JMP   (R17)
past:
	MOVWU const_hkObjInt(R3), R6
	CBNZ  R6, miss
	LSRW  $const_hkICKindS, R5, R6
	ANDW  $const_hkICIndexM, R5, R5
	CMPW  $const_hkICProto, R6
	BEQ   holder
	// A deep or an absent way holds while the chain epoch is its guard.
	MOVWU const_hkSweepMirror(R1), R3
	ADD   R3, R1, R3
	MOVWU const_hkChainEpoch(R3), R3
	MOVWU const_hkICGuard(R4), R16
	CMPW  R3, R16
	BNE   miss
	CMPW  $const_hkICAbsent, R6
	BEQ   absent
	CMPW  $const_hkICDeep, R6
	BNE   miss
	CBZ   R7, miss
holder:
	// R7: the holder, R5 the entry's index in it, checked by name and flags.
	ADD   R7, R1, R3
	MOVWU const_hkObjFlags(R3), R6
	TSTW  $const_hkObjNamespace, R6
	BNE   miss
	MOVWU const_hkObjInt(R3), R6
	CBNZ  R6, miss
	MOVD  $const_hkPropEntry, R6
	MUL   R6, R5, R5
	MOVWU const_hkCellSize(R3), R6
	SUB   $const_hkEntriesStart, R6, R6
	CMP   R6, R5
	BHS   miss
	ADD   R5, R3, R3
	MOVWU const_hkEntName(R3), R6
	CMPW  R13, R6
	BNE   miss
	MOVWU const_hkEntFlags(R3), R6
	TSTW  $(const_hkPropAccessor|const_hkPropHidden), R6
	BNE   miss
	// A box or the hole is the kernel's.
	ADD   $const_hkEntValue, R3, R3
	LDP   (R3), (R14, R15)
	CMP   $const_hkKindBox, R14
	BEQ   miss
	CMP   $const_hkKindMissing, R14
	BEQ   miss
	ADD   $const_hkICReturn, R17
	JMP   (R17)
absent:
	MOVD  $const_hkKindUndef, R14
	MOVD  ZR, R15
	ADD   $const_hkICReturn, R17
miss:
	JMP   (R17)

// handSetIC: hand_amd64.s's. R12 the receiver's ref, R13 the value's slot offset, R15 the site's
// entry, R17 where a miss returns; a store returns ICReturn bytes past R17. It uses R3 to R7, R14
// and R16.
TEXT ·handSetIC(SB), NOSPLIT|NOFRAME, $0-0
	ADD   R12, R1, R3
	MOVWU const_hkObjShape(R3), R6
	CBZ   R6, miss
	ADD   R15, R1, R4
	ICWAY(R4, R6, R5, R7, miss, sic1, sic2, sic3, sicway)
	TSTW  $const_hkICKindM, R5
	BNE   miss
	ADD   R5, R3, R4
	MOVBU (const_hkEntFlags-const_hkEntValue)(R4), R6
	TSTW  $const_hkPropWritable, R6
	BEQ   miss
	ADD   R13, R0, R5
	LDP   (R5), (R14, R16)
	CMP   $const_hkKindNull, R14
	BHI   ref
	CMP   $const_hkKindString, R14
	BNE   store
ref:
	MOVBU const_hkGCFlags(R3), R6
	TSTW  $const_hkOld, R6
	BEQ   store
	TSTW  $const_hkRemembered, R6
	BEQ   miss
store:
	STP   (R14, R16), (R4)
	ADD   $const_hkICReturn, R17
miss:
	JMP   (R17)

// handTextEnd marks where the kernels' code ends (TextRange).
TEXT ·handTextEnd(SB), NOSPLIT|NOFRAME, $0-0
	RET

// handGoCall makes in place the call of a host function, entered from handCall, through HdrGoCall,
// with the function cell and the operands where a host call's exit leaves them (HdrScratch0 and
// HdrScratch1), or from handConstruct, handCallJS and handGetterCall with theirs (GoCallLayouts).
// It lies past the kernels' code (Text), which may run from a copy, so it runs from Go's own and
// its call into Go is one Go's unwinder walks. goCall makes it, told the arena and the exit's
// handoff: past an answer the code goes on at R17, moved on as the running function's code moved, the
// window and the constant pool moved with the arena; past a decline it takes the exit, the host call mark set where the exit makes the call or
// ends it. Its frame keeps R30, the return into the trampoline that entered the code, where a Go
// function keeps its own, so Go's unwinder walks from goCall through this frame to the
// trampoline's; the assembler tracks the frame's size only through an ADD or SUB of RSP. Its top
// word, 88(RSP), is left as it is: the trampoline's prologue saved the frame pointer there (R29
// names it). The template code keeps no value in a register across the call.
TEXT ·handGoCall(SB), NOSPLIT|NOFRAME, $0-0
	NO_LOCAL_POINTERS
	SUB  $96, RSP
	MOVD R30, (RSP)
	MOVD R1, 8(RSP)
	ADD  $4, R17, R3
	MOVD R3, 16(RSP)
	MOVD R0, 48(RSP)
	MOVD R1, 56(RSP)
	MOVD R2, 64(RSP)
	MOVD R17, 72(RSP)
	CALL ·goCall(SB)
	MOVD 24(RSP), R1
	MOVBU 32(RSP), R3
	MOVD 40(RSP), R5
	MOVD 56(RSP), R4
	MOVD 48(RSP), R0
	MOVD 64(RSP), R2
	MOVD 72(RSP), R17
	MOVD (RSP), R30
	ADD  $96, RSP
	ADD  R5, R17, R17
	SUB  R4, R1, R4
	ADD  R4, R0, R0
	ADD  R4, R2, R2
	CBZ  R3, out
	JMP  (R17)
declined:
	MOVBU const_hkScratch1+7(R1), R7
	TST  $const_hkGoCallLayouts, R7
	BNE  out
	MOVD $1, R7
	MOVB R7, const_hkHostCall(R1)
out:
	HANDOFF

// goCallKernel is handGoCall's address (HdrGoCall).
TEXT ·goCallKernel(SB), NOSPLIT, $0-8
	MOVD $·handGoCall(SB), R0
	MOVD R0, ret+0(FP)
	RET

// labRefillKernel is labRefill's address (HdrLabCall).
TEXT ·labRefillKernel(SB), NOSPLIT, $0-8
	MOVD $·labRefill(SB), R0
	MOVD R0, ret+0(FP)
	RET

// textRange is the kernels' code (Text): handEntries' address and the bytes to handTextEnd.
TEXT ·textRange(SB), NOSPLIT, $0-16
	MOVD $·handEntries(SB), R3
	MOVD R3, p+0(FP)
	MOVD $·handTextEnd(SB), R4
	SUB  R3, R4, R4
	MOVD R4, n+8(FP)
	RET

// kernelResumeKernel is handKernelResume's address.
TEXT ·kernelResumeKernel(SB), NOSPLIT, $0-8
	MOVD $·handKernelResume(SB), R0
	MOVD R0, ret+0(FP)
	RET

// kernelHandoffKernel is handKernelHandoff's address.
TEXT ·kernelHandoffKernel(SB), NOSPLIT, $0-8
	MOVD $·handKernelHandoff(SB), R0
	MOVD R0, ret+0(FP)
	RET
