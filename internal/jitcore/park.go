package jitcore

// ParkExitFlag tags the exit code of a generator's or async function's park (OpYield's template):
// ParkExitFlag, or'ed with 1 for an await (codegen's ParkExit).
const ParkExitFlag = 0x40000000

// ParkOperands is how the linker hands a yield's template (OpYield) its resume point, the code offset
// of the instruction after it: in the c operand, whose await bit the offset's zero low bits leave free,
// and d. resume is a multiple of the instruction size.
func ParkOperands(resume uint32, c uint16) (uint16, uint16) {
	return c | uint16(resume), uint16(resume >> 16)
}

// ParkResume is the resume point ParkOperands packed into c and d.
func ParkResume(c, d uint16) uint32 { return uint32(d)<<16 | uint32(c&^1) }
