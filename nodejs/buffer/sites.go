package buffer

// bsite is a call of node's buffer lib that may throw or run JavaScript, at its line and column in
// node 23.11.1 (frames.go).
type bsite uint16

// The scripts of the sites.
const (
	mBuffer = iota
	mInternal
	mErrors
)

var scripts = [...]string{
	mBuffer:   "node:buffer",
	mInternal: "node:internal/buffer",
	mErrors:   "node:internal/errors",
}

// siteData is where a call is: the function making it in script, a method (whose frame shows its
// receiver) installed as `as` when that is not its name, a constructor new called, a function of
// the encoding ops (whose receiver is the ops object), or the anonymous write wrapper of enc.
type siteData struct {
	script                          uint8
	name, as                        string
	line, column                    int
	method, construct, ops, wrapper bool
	enc                             encoding
}

// siteTable are the sites the declarations below register, each a bsite; bsite 0 is none.
var siteTable = []siteData{{}}

// fn is a call in a function called plainly, which has no receiver.
func fn(script uint8, name string, line, column int) bsite {
	return addSite(siteData{script: script, name: name, line: line, column: column})
}

// meth is a call in a method.
func meth(script uint8, name string, line, column int) bsite {
	return addSite(siteData{script: script, name: name, line: line, column: column, method: true})
}

// methAs is a call in a method installed under another name.
func methAs(script uint8, name, as string, line, column int) bsite {
	return addSite(siteData{script: script, name: name, as: as, line: line, column: column, method: true})
}

// ctor is a call in a constructor new called.
func ctor(script uint8, name string, line, column int) bsite {
	return addSite(siteData{script: script, name: name, line: line, column: column, construct: true})
}

func addSite(d siteData) bsite {
	siteTable = append(siteTable, d)
	return bsite(len(siteTable) - 1)
}

// FastBuffer's constructor, super(bufferOrLength, byteOffset, length).
var sFastBuffer = ctor(mInternal, "FastBuffer", 961, 5)

// The checks of lib/internal/buffer.js the reads and writes share.
var (
	sBoundsFloor    = fn(mInternal, "boundsError", 80, 7)  // MathFloor(value)
	sBoundsValidate = fn(mInternal, "boundsError", 81, 5)  // validateNumber(value, type)
	sBoundsInteger  = fn(mInternal, "boundsError", 82, 11) // not an integer
	sBoundsShort    = fn(mInternal, "boundsError", 86, 11) // ERR_BUFFER_OUT_OF_BOUNDS
	sBoundsRange    = fn(mInternal, "boundsError", 88, 9)  // out of range
	sCheckValidate  = fn(mInternal, "checkBounds", 55, 3)
	sCheckBounds    = fn(mInternal, "checkBounds", 57, 5)
	sCheckIntValue  = fn(mInternal, "checkInt", 61, 13) // value > max, which converts an object
	sCheckIntLow    = fn(mInternal, "checkInt", 61, 28) // value < min
	sCheckIntRange  = fn(mInternal, "checkInt", 74, 11)
	sCheckIntBounds = fn(mInternal, "checkInt", 76, 3)
)

// rwAt are the frames of a read's or write's offset checks, innermost first: of validateNumber's
// call, and of the call of boundsError, whose own frame boundsError adds.
type rwAt struct{ validate, bounds []bsite }

// readAt is a read's: its validateNumber at line validate, column 3, its boundsError at bounds,
// column 5; a method's when method, installed as `as`.
func readAt(name, as string, method bool, validate, bounds int) *rwAt {
	site := func(line, col int) bsite {
		switch {
		case as != "":
			return methAs(mInternal, name, as, line, col)
		case method:
			return meth(mInternal, name, line, col)
		}
		return fn(mInternal, name, line, col)
	}
	return &rwAt{validate: []bsite{site(validate, 3)}, bounds: []bsite{site(bounds, 5)}}
}

// via is at reached through the call outer.
func (at *rwAt) via(outer bsite) *rwAt {
	return &rwAt{validate: append(append([]bsite{}, at.validate...), outer), bounds: append(append([]bsite{}, at.bounds...), outer)}
}

// varRead is readUIntLE / readUIntBE / readIntLE / readIntBE: where it throws for a missing offset
// and for a bad byteLength, and the reads of 1 to 6 bytes it calls.
type varRead struct {
	noOffset, byteLength bsite
	sized                [7]*rwAt
}

// varReadOf is node's: its name, the lines of its offset check (column 11) and its boundsError
// (column 3), and for 6, 5, 3, 4, 2 and 1 bytes the line of its call (column 12 for a function,
// 17 for a method) and the read it calls.
func varReadOf(name string, noOffset, byteLength int, calls [6]int, reads [6]*rwAt) *varRead {
	v := &varRead{noOffset: meth(mInternal, name, noOffset, 11), byteLength: meth(mInternal, name, byteLength, 3)}
	for i, n := range [6]int{6, 5, 3, 4, 2, 1} {
		col := 12
		if n <= 2 || n == 4 {
			col = 17
		}
		v.sized[n] = reads[i].via(meth(mInternal, name, calls[i], col))
	}
	return v
}

// The reads.
var (
	rdUInt8      = readAt("readUInt8", "", true, 251, 254)
	rdUInt16LE   = readAt("readUInt16LE", "", true, 241, 245)
	rdUInt16BE   = readAt("readUInt16BE", "", true, 330, 334)
	rdUInt32LE   = readAt("readUInt32LE", "", true, 218, 222)
	rdUInt32BE   = readAt("readUInt32BE", "", true, 307, 311)
	rdInt8       = readAt("readInt8", "", true, 423, 426)
	rdInt16LE    = readAt("readInt16LE", "", true, 412, 416)
	rdInt16BE    = readAt("readInt16BE", "", true, 504, 508)
	rdInt32LE    = readAt("readInt32LE", "", true, 388, 392)
	rdInt32BE    = readAt("readInt32BE", "", true, 480, 484)
	rdBigUInt64L = readAt("readBigUInt64LE", "", true, 95, 99)
	rdBigUInt64B = readAt("readBigUInt64BE", "", true, 115, 119)
	rdBigInt64L  = readAt("readBigInt64LE", "", true, 135, 139)
	rdBigInt64B  = readAt("readBigInt64BE", "", true, 153, 157)
	rdFloatLE    = readAt("readFloatForwards", "readFloatLE", true, 530, 534)
	rdFloatBE    = readAt("readFloatBackwards", "readFloatBE", true, 516, 520)
	rdDoubleLE   = readAt("readDoubleForwards", "readDoubleLE", true, 562, 566)
	rdDoubleBE   = readAt("readDoubleBackwards", "readDoubleBE", true, 544, 548)

	rdUIntLE = varReadOf("readUIntLE", 172, 186, [6]int{174, 176, 178, 180, 182, 184}, [6]*rwAt{
		readAt("readUInt48LE", "", false, 190, 194), readAt("readUInt40LE", "", false, 204, 208),
		readAt("readUInt24LE", "", false, 231, 235), rdUInt32LE, rdUInt16LE, rdUInt8})
	rdUIntBE = varReadOf("readUIntBE", 261, 275, [6]int{263, 265, 267, 269, 271, 273}, [6]*rwAt{
		readAt("readUInt48BE", "", false, 279, 283), readAt("readUInt40BE", "", false, 293, 297),
		readAt("readUInt24BE", "", false, 320, 324), rdUInt32BE, rdUInt16BE, rdUInt8})
	rdIntLE = varReadOf("readIntLE", 341, 355, [6]int{343, 345, 347, 349, 351, 353}, [6]*rwAt{
		readAt("readInt48LE", "", false, 359, 363), readAt("readInt40LE", "", false, 374, 378),
		readAt("readInt24LE", "", false, 401, 405), rdInt32LE, rdInt16LE, rdInt8})
	rdIntBE = varReadOf("readIntBE", 433, 447, [6]int{435, 437, 439, 441, 443, 445}, [6]*rwAt{
		readAt("readInt48BE", "", false, 451, 455), readAt("readInt40BE", "", false, 466, 470),
		readAt("readInt24BE", "", false, 493, 497), rdInt32BE, rdInt16BE, rdInt8})
)

// intWrite are the frames of an integer write's steps, innermost first: +value, the range check's
// throw, and its offset checks.
type intWrite struct {
	value, outOfRange []bsite
	at                rwAt
}

// writeU8 is writeU_Int8's, which checks the offset's type before the range.
func writeU8() *intWrite {
	return &intWrite{
		value:      []bsite{fn(mInternal, "writeU_Int8", 736, 11)},
		outOfRange: []bsite{fn(mInternal, "writeU_Int8", 740, 11)},
		at:         rwAt{validate: []bsite{fn(mInternal, "writeU_Int8", 738, 3)}, bounds: []bsite{fn(mInternal, "writeU_Int8", 743, 5)}},
	}
}

// writeUN is a writeU_Int<N><LE|BE>'s at line value (+value, column 11), checkInt called on the next.
func writeUN(name string, value int) *intWrite {
	call := fn(mInternal, name, value+1, 3)
	return &intWrite{
		value:      []bsite{fn(mInternal, name, value, 11)},
		outOfRange: []bsite{sCheckIntRange, call},
		at:         rwAt{validate: []bsite{sCheckValidate, sCheckIntBounds, call}, bounds: []bsite{sCheckBounds, sCheckIntBounds, call}},
	}
}

// via is w called from outer.
func (w *intWrite) via(outer bsite) *intWrite {
	add := func(c []bsite) []bsite { return append(append([]bsite{}, c...), outer) }
	return &intWrite{value: add(w.value), outOfRange: add(w.outOfRange), at: rwAt{validate: add(w.at.validate), bounds: add(w.at.bounds)}}
}

// The writers the integer writes call.
var (
	wU8, wU16LE, wU16BE             = writeU8(), writeUN("writeU_Int16LE", 723), writeUN("writeU_Int16BE", 833)
	wU24LE, wU24BE                  = writeUN("writeU_Int24LE", 711), writeUN("writeU_Int24BE", 821)
	wU32LE, wU32BE                  = writeUN("writeU_Int32LE", 693), writeUN("writeU_Int32BE", 803)
	wU40LE, wU40BE                  = writeUN("writeU_Int40LE", 677), writeUN("writeU_Int40BE", 788)
	wU48LE, wU48BE                  = writeUN("writeU_Int48LE", 660), writeUN("writeU_Int48BE", 771)
	wLE                             = [7]*intWrite{1: wU8, 2: wU16LE, 3: wU24LE, 4: wU32LE, 5: wU40LE, 6: wU48LE}
	wBE                             = [7]*intWrite{1: wU8, 2: wU16BE, 3: wU24BE, 4: wU32BE, 5: wU40BE, 6: wU48BE}
	writeSizes                      = [6]int{6, 5, 3, 4, 2, 1}
	wrUInt8, wrUInt16LE, wrUInt16BE = wU8.via(meth(mInternal, "writeUInt8", 750, 10)), wU16LE.via(meth(mInternal, "writeUInt16LE", 732, 10)), wU16BE.via(meth(mInternal, "writeUInt16BE", 842, 10))
	wrUInt32LE, wrUInt32BE          = wU32LE.via(meth(mInternal, "writeUInt32LE", 707, 10)), wU32BE.via(meth(mInternal, "writeUInt32BE", 817, 10))
	wrInt8, wrInt16LE, wrInt16BE    = wU8.via(meth(mInternal, "writeInt8", 871, 10)), wU16LE.via(meth(mInternal, "writeInt16LE", 867, 10)), wU16BE.via(meth(mInternal, "writeInt16BE", 896, 10))
	wrInt32LE, wrInt32BE            = wU32LE.via(meth(mInternal, "writeInt32LE", 863, 10)), wU32BE.via(meth(mInternal, "writeInt32BE", 892, 10))
	wrUIntLE                        = varWriteOf("writeUIntLE", 656, [6]int{644, 646, 648, 650, 652, 654}, wLE)
	wrUIntBE                        = varWriteOf("writeUIntBE", 767, [6]int{755, 757, 759, 761, 763, 765}, wBE)
	wrIntLE                         = varWriteOf("writeIntLE", 859, [6]int{847, 849, 851, 853, 855, 857}, wLE)
	wrIntBE                         = varWriteOf("writeIntBE", 888, [6]int{876, 878, 880, 882, 884, 886}, wBE)
)

// varWrite is writeUIntLE / writeUIntBE / writeIntLE / writeIntBE: its boundsError for a bad
// byteLength and the writers of 1 to 6 bytes it calls.
type varWrite struct {
	byteLength bsite
	sized      [7]*intWrite
}

// varWriteOf is node's: its name, the line of its boundsError (column 3), and for 6, 5, 3, 4, 2 and
// 1 bytes the line of its call (column 12) of the writer in ws.
func varWriteOf(name string, byteLength int, calls [6]int, ws [7]*intWrite) *varWrite {
	v := &varWrite{byteLength: meth(mInternal, name, byteLength, 3)}
	for i, n := range writeSizes {
		v.sized[n] = ws[n].via(meth(mInternal, name, calls[i], 12))
	}
	return v
}

// floatWrite are a float write's frames, innermost first: of +val, and of its offset checks.
type floatWrite struct {
	value []bsite
	at    rwAt
}

// floatWriteOf is a write<Float|Double><Forwards|Backwards> installed as `as`, its +val at line
// value, column 9, its checkBounds call on the next.
func floatWriteOf(name, as string, value int) *floatWrite {
	call := methAs(mInternal, name, as, value+1, 3)
	return &floatWrite{
		value: []bsite{methAs(mInternal, name, as, value, 9)},
		at:    rwAt{validate: []bsite{sCheckValidate, call}, bounds: []bsite{sCheckBounds, call}},
	}
}

var (
	wrFloatLE  = floatWriteOf("writeFloatForwards", "writeFloatLE", 933)
	wrFloatBE  = floatWriteOf("writeFloatBackwards", "writeFloatBE", 945)
	wrDoubleLE = floatWriteOf("writeDoubleForwards", "writeDoubleLE", 901)
	wrDoubleBE = floatWriteOf("writeDoubleBackwards", "writeDoubleBE", 917)
)

// bigWrite are a BigInt write's frames, innermost first: checkInt's comparison of the value, its
// range check's throw, its offset checks, and the value's conversions for its low and high words
// (value & 0xffffffffn, value >> 32n), which throw for a value that is no BigInt.
type bigWrite struct {
	above, below, outOfRange, low, high []bsite
	at                                  rwAt
}

// bigWriteOf is writeBigU_Int64<LE|BE>, its checkInt call at line check, column 3, its low word's
// conversion two lines below and its high word's ten, called by the method name at line call,
// column 10.
func bigWriteOf(writer string, check int, name string, call int) *bigWrite {
	outer := meth(mInternal, name, call, 10)
	c := fn(mInternal, writer, check, 3)
	return &bigWrite{
		above:      []bsite{sCheckIntValue, c, outer},
		below:      []bsite{sCheckIntLow, c, outer},
		outOfRange: []bsite{sCheckIntRange, c, outer},
		low:        []bsite{fn(mInternal, writer, check+2, 25), outer},
		high:       []bsite{fn(mInternal, writer, check+10, 25), outer},
		at:         rwAt{validate: []bsite{sCheckValidate, sCheckIntBounds, c, outer}, bounds: []bsite{sCheckBounds, sCheckIntBounds, c, outer}},
	}
}

var (
	wrBigUInt64LE = bigWriteOf("writeBigU_Int64LE", 581, "writeBigUInt64LE", 603)
	wrBigUInt64BE = bigWriteOf("writeBigU_Int64BE", 607, "writeBigUInt64BE", 629)
	wrBigInt64LE  = bigWriteOf("writeBigU_Int64LE", 581, "writeBigInt64LE", 633)
	wrBigInt64BE  = bigWriteOf("writeBigU_Int64BE", 607, "writeBigInt64BE", 638)
)

// The sites of lib/buffer.js.
var (
	sValidateOffset = fn(mBuffer, "validateOffset", 124, 3)
	sGetEncodingOps = fn(mBuffer, "getEncodingOps", 722, 3)
	sToInteger      = fn(mBuffer, "toInteger", 199, 7)

	sFromThrow         = meth(mBuffer, "from", 325, 9)
	sFromString        = meth(mBuffer, "from", 300, 12)
	sFromArrayBuffer   = meth(mBuffer, "from", 304, 14)
	sFromValueOfGet    = meth(mBuffer, "from", 306, 27)
	sFromValueOf       = meth(mBuffer, "from", 306, 44)
	sFromAgain         = meth(mBuffer, "from", 310, 14)
	sFromObject        = meth(mBuffer, "from", 313, 15)
	sFromToPrimGet     = meth(mBuffer, "from", 317, 21)
	sFromToPrim        = meth(mBuffer, "from", 318, 49)
	sFromPrimString    = meth(mBuffer, "from", 320, 16)
	sStringEncoding    = fn(mBuffer, "fromString", 487, 13)
	sABOffset          = fn(mBuffer, "fromArrayBuffer", 498, 18)
	sABOffsetBounds    = fn(mBuffer, "fromArrayBuffer", 506, 11)
	sABLength          = fn(mBuffer, "fromArrayBuffer", 510, 14)
	sABLengthBounds    = fn(mBuffer, "fromArrayBuffer", 513, 15)
	sArrayLikeSet      = fn(mBuffer, "fromArrayLike", 529, 5)
	sArrayLikeNew      = fn(mBuffer, "fromArrayLike", 534, 10)
	sNewFastBuffer     = ctor(mInternal, "FastBuffer", 961, 5)
	sObjectLength      = fn(mBuffer, "fromObject", 538, 11)
	sObjectBuffer      = fn(mBuffer, "fromObject", 538, 56)
	sObjectArrayLike   = fn(mBuffer, "fromObject", 542, 12)
	sObjectType        = fn(mBuffer, "fromObject", 545, 11)
	sObjectData        = fn(mBuffer, "fromObject", 545, 49)
	sObjectDataArray   = fn(mBuffer, "fromObject", 546, 12)
	sCopyBytesView     = meth(mBuffer, "copyBytesFrom", 342, 11)
	sCopyBytesOffset   = meth(mBuffer, "copyBytesFrom", 352, 7)
	sCopyBytesLength   = meth(mBuffer, "copyBytesFrom", 359, 7)
	sOfItem            = meth(mBuffer, "of", 383, 15)
	sAllocSize         = meth(mBuffer, "alloc", 395, 3)
	sAllocFill         = meth(mBuffer, "alloc", 398, 12)
	sAllocUnsafeSize   = meth(mBuffer, "allocUnsafe", 408, 3)
	sAllocSlowSize     = meth(mBuffer, "allocUnsafeSlow", 418, 3)
	sSlowBufferSize    = meth(mBuffer, "SlowBuffer", 425, 3)
	sCompareBuf1       = meth(mBuffer, "compare", 558, 11)
	sCompareBuf2       = meth(mBuffer, "compare", 562, 11)
	sConcatList        = meth(mBuffer, "concat", 579, 3)
	sConcatItem        = meth(mBuffer, "concat", 587, 15)
	sConcatItemLength  = meth(mBuffer, "concat", 587, 19)
	sConcatItemAgain   = meth(mBuffer, "concat", 588, 23)
	sConcatLengthAgain = meth(mBuffer, "concat", 588, 27)
	sConcatLength      = meth(mBuffer, "concat", 592, 5)
	sConcatAlloc       = meth(mBuffer, "concat", 595, 25)
	sConcatBuf         = meth(mBuffer, "concat", 598, 21)
	sConcatNotBuffer   = meth(mBuffer, "concat", 602, 13)
	sConcatNotBufItem  = meth(mBuffer, "concat", 603, 53)
	sConcatBufLength   = meth(mBuffer, "concat", 605, 49)
	sByteLengthString  = meth(mBuffer, "byteLength", 777, 11)
	sByteLengthEnc     = meth(mBuffer, "byteLength", 794, 15)

	sCopy                 = meth(mBuffer, "copy", 828, 12)
	sCopySource           = fn(mBuffer, "copyImpl", 210, 11)
	sCopyTarget           = fn(mBuffer, "copyImpl", 212, 11)
	sCopyTargetStart      = fn(mBuffer, "copyImpl", 217, 64)
	sCopyTargetStartRange = fn(mBuffer, "copyImpl", 219, 13)
	sCopySourceStart      = fn(mBuffer, "copyImpl", 225, 64)
	sCopySourceStartRange = fn(mBuffer, "copyImpl", 227, 13)
	sCopySourceEnd        = fn(mBuffer, "copyImpl", 233, 58)
	sCopySourceEndRange   = fn(mBuffer, "copyImpl", 235, 13)
	sToStringAll          = meth(mBuffer, "toString", 837, 17)
	sToStringStart        = meth(mBuffer, "toString", 842, 13)
	sToStringStartLen     = meth(mBuffer, "toString", 844, 18)
	sToStringStartTrunc   = meth(mBuffer, "toString", 847, 13)
	sToStringEnd          = meth(mBuffer, "toString", 849, 32)
	sToStringEndTrunc     = meth(mBuffer, "toString", 852, 11)
	sToStringUTF8         = meth(mBuffer, "toString", 858, 17)
	sToStringEncoding     = meth(mBuffer, "toString", 860, 15)
	sToStringUnknown      = meth(mBuffer, "toString", 862, 11)
	sToStringOps          = meth(mBuffer, "toString", 864, 14)
	sEqualsOther          = meth(mBuffer, "equals", 869, 11)
	sCompareTarget        = meth(mBuffer, "compare", 931, 11)
	sCompareTargetStart   = meth(mBuffer, "compare", 939, 5)
	sCompareTargetEnd     = meth(mBuffer, "compare", 944, 5)
	sCompareSourceStart   = meth(mBuffer, "compare", 949, 5)
	sCompareSourceEnd     = meth(mBuffer, "compare", 954, 5)
	sCompareOffset        = meth(mBuffer, "compare", 961, 10)
	sIndexOfBuffer        = fn(mBuffer, "bidirectionalIndexOf", 975, 3)
	sIndexOfAbove         = fn(mBuffer, "bidirectionalIndexOf", 980, 25)
	sIndexOfBelow         = fn(mBuffer, "bidirectionalIndexOf", 982, 25)
	sIndexOfNumber        = fn(mBuffer, "bidirectionalIndexOf", 986, 16)
	sIndexOfEncoding      = fn(mBuffer, "bidirectionalIndexOf", 1000, 11)
	sIndexOfUnknown       = fn(mBuffer, "bidirectionalIndexOf", 1004, 13)
	sIndexOfValue         = fn(mBuffer, "bidirectionalIndexOf", 1014, 9)
	sIndexOf              = meth(mBuffer, "indexOf", 1020, 10)
	sLastIndexOf          = meth(mBuffer, "lastIndexOf", 1024, 10)
	sIncludes             = meth(mBuffer, "includes", 1028, 15)
	sFill                 = meth(mBuffer, "fill", 1036, 10)
	sFillEncodingType     = fn(mBuffer, "_fill", 1052, 7)
	sFillUnknown          = fn(mBuffer, "_fill", 1053, 13)
	sFillOffset           = fn(mBuffer, "_fill", 1078, 5)
	sFillEnd              = fn(mBuffer, "_fill", 1083, 7)
	sFillNumberBounds     = fn(mBuffer, "_fill", 1095, 13)
	sFillBinding          = fn(mBuffer, "_fill", 1099, 17)
	sFillInvalid          = fn(mBuffer, "_fill", 1102, 15)
	sFillBounds           = fn(mBuffer, "_fill", 1103, 13)
	sWriteDefault         = meth(mBuffer, "write", 1113, 17)
	sWriteOffset          = meth(mBuffer, "write", 1123, 5)
	sWriteLength          = meth(mBuffer, "write", 1133, 7)
	sWriteUTF8            = meth(mBuffer, "write", 1140, 17)
	sWriteASCII           = meth(mBuffer, "write", 1142, 17)
	sWriteEncoding        = meth(mBuffer, "write", 1144, 15)
	sWriteUnknown         = meth(mBuffer, "write", 1146, 11)
	sWriteOps             = meth(mBuffer, "write", 1147, 14)
	sToJSON               = meth(mBuffer, "toJSON", 1151, 12)
	sAdjustOffset         = fn(mBuffer, "adjustOffset", 1163, 12)
	sSubarrayStart        = meth(mBuffer, "subarray", 1179, 11)
	sSubarrayEnd          = meth(mBuffer, "subarray", 1180, 29)
	sSlice                = meth(mBuffer, "slice", 1186, 15)
	sSwap16               = meth(mBuffer, "swap16", 1201, 11)
	sSwap32               = meth(mBuffer, "swap32", 1216, 11)
	sSwap64               = meth(mBuffer, "swap64", 1233, 11)

	sTranscodeSource  = meth(mBuffer, "transcode", 1259, 13)
	sTranscodeError   = meth(mBuffer, "transcode", 1271, 17)
	sGenericNodeError = fn(mErrors, "genericNodeError", 983, 15)
	sWrappedFn        = fn(mErrors, "wrappedFn", 537, 14)
	sBtoaArgs         = meth(mBuffer, "btoa", 1284, 11)
	sBtoaInput        = meth(mBuffer, "btoa", 1286, 27)
	sBtoaInvalid      = meth(mBuffer, "btoa", 1288, 11)
	sAtobArgs         = meth(mBuffer, "atob", 1295, 11)
	sAtobInput        = meth(mBuffer, "atob", 1298, 27)
	sAtobInvalid      = meth(mBuffer, "atob", 1302, 13)
	sAtobRemainder    = meth(mBuffer, "atob", 1304, 13)
	sIsUtf8Binding    = meth(mBuffer, "isUtf8", 1317, 12)
	sIsUtf8Input      = meth(mBuffer, "isUtf8", 1320, 9)
	sIsAsciiBinding   = meth(mBuffer, "isAscii", 1325, 12)
	sIsAsciiInput     = meth(mBuffer, "isAscii", 1328, 9)
)

// opsSites are the calls of the encoding ops' write and slice, the arrows of lib/buffer.js's
// encodingOps that call the buffer's method; utf16le's ops are ucs2's at their own lines.
type opsSites struct{ write, slice bsite }

func opsAt(write, writeCol, slice int) opsSites {
	return opsSites{
		write: addSite(siteData{script: mBuffer, name: "write", line: write, column: writeCol, ops: true}),
		slice: addSite(siteData{script: mBuffer, name: "slice", line: slice, column: 37, ops: true}),
	}
}

var (
	encodingOps = [encHex + 1]opsSites{
		encUTF8:      opsAt(635, 46, 636),
		encUCS2:      opsAt(644, 46, 645),
		encLatin1:    opsAt(662, 46, 663),
		encASCII:     opsAt(671, 46, 672),
		encBase64:    opsAt(684, 46, 685),
		encBase64URL: opsAt(698, 11, 699),
		encHex:       opsAt(711, 46, 712),
	}
	utf16leOps = opsAt(653, 46, 654)
)

// opsOf is the encoding ops getEncodingOps gives for name, of encoding e.
func opsOf(name string, e encoding) opsSites {
	if e == encUCS2 && len(name) >= 7 {
		return utf16leOps
	}
	return encodingOps[e]
}

// wrapperSites are the calls of the JS wrappers lib/internal/buffer.js puts around the ascii,
// latin1 and utf8 writes: the conversions of the offset and the length in the order its default
// and checks make them, their bounds errors, and the binding's call.
type wrapperSites struct {
	defLength, offsetLow, offsetHigh, offsetBounds, lengthLow, lengthSub, lengthHigh, lengthBounds, static bsite
}

// wrapperAt is the wrapper of e whose function starts at line, its default length's subtraction at
// column defCol.
func wrapperAt(e encoding, line, defCol int) *wrapperSites {
	at := func(dl, col int) bsite {
		return addSite(siteData{script: mInternal, line: line + dl, column: col, wrapper: true, enc: e})
	}
	return &wrapperSites{
		defLength: at(0, defCol), offsetLow: at(1, 16), offsetHigh: at(1, 30), offsetBounds: at(2, 13),
		lengthLow: at(4, 16), lengthSub: at(4, 48), lengthHigh: at(4, 30), lengthBounds: at(5, 13), static: at(7, 12),
	}
}

var wrappers = [encHex + 1]*wrapperSites{
	encASCII:  wrapperAt(encASCII, 1039, 76),
	encLatin1: wrapperAt(encLatin1, 1050, 77),
	encUTF8:   wrapperAt(encUTF8, 1061, 75),
}
