package coreout

import "math"

// A MathFn is a function of Python's math module that a kernel and its Go body share, the aux word
// of CallMath.
type MathFn uint64

const (
	MathSqrt MathFn = iota
	MathExp
	MathExpm1
	MathLog
	MathLog2
	MathLog10
	MathLog1p
	MathSin
	MathCos
	MathTan
	MathAsin
	MathAcos
	MathAtan
	MathSinh
	MathCosh
	MathTanh
	MathAsinh
	MathAcosh
	MathAtanh
	MathCbrt
	MathFabs
	MathDegrees
	MathRadians
	MathAtan2
	MathPow
	MathCopysign
	MathIsnan
	MathIsinf
	MathIsfinite
	MathFloor
	MathCeil
	MathTrunc
	MathHypot
	MathUlp
	MathLdexp
	MathGcd
	MathLcm
	MathIsqrt
	MathFactorial
	MathComb
	MathPerm
	MathProd
	MathDist
	MathSumprod
	MathFmod
	MathRemainder
	MathNextafter
	MathNextafterKw
	MathModf
	MathFrexp
	MathIsclose
	MathIscloseKw
	MathExp2
	MathErf
	MathErfc
	MathGamma
	MathLgamma
	MathFsum
	NumMath
)

// RadToDeg and DegToRad are the factors of math.degrees and math.radians, computed in double
// precision as CPython's C does.
var (
	mathPi   = math.Pi
	RadToDeg = 180.0 / mathPi
	DegToRad = mathPi / 180.0
)
