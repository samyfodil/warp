//go:build (!amd64 && !arm64) || coreoracle

package runtime

import "github.com/samyfodil/warp/internal/coreout"

// The Go bodies of the math functions jitcore implements (docs/80), for the architectures it has no
// machine code for and for the tests that check its machine code against them (coreoracle).

func mathGo(id coreout.MathFn) mathBody {
	return func(r *Runtime, args []Value) (Value, error) { return mathBodies[id](r, args) }
}

var (
	mathSqrtGo        = mathGo(coreout.MathSqrt)
	mathExpGo         = mathGo(coreout.MathExp)
	mathExpm1Go       = mathGo(coreout.MathExpm1)
	mathLogGo         = mathGo(coreout.MathLog)
	mathLog2Go        = mathGo(coreout.MathLog2)
	mathLog10Go       = mathGo(coreout.MathLog10)
	mathLog1pGo       = mathGo(coreout.MathLog1p)
	mathSinGo         = mathGo(coreout.MathSin)
	mathCosGo         = mathGo(coreout.MathCos)
	mathTanGo         = mathGo(coreout.MathTan)
	mathAsinGo        = mathGo(coreout.MathAsin)
	mathAcosGo        = mathGo(coreout.MathAcos)
	mathAtanGo        = mathGo(coreout.MathAtan)
	mathSinhGo        = mathGo(coreout.MathSinh)
	mathCoshGo        = mathGo(coreout.MathCosh)
	mathTanhGo        = mathGo(coreout.MathTanh)
	mathAsinhGo       = mathGo(coreout.MathAsinh)
	mathAcoshGo       = mathGo(coreout.MathAcosh)
	mathAtanhGo       = mathGo(coreout.MathAtanh)
	mathCbrtGo        = mathGo(coreout.MathCbrt)
	mathFabsGo        = mathGo(coreout.MathFabs)
	mathDegreesGo     = mathGo(coreout.MathDegrees)
	mathRadiansGo     = mathGo(coreout.MathRadians)
	mathAtan2Go       = mathGo(coreout.MathAtan2)
	mathPowGo         = mathGo(coreout.MathPow)
	mathCopysignGo    = mathGo(coreout.MathCopysign)
	mathIsnanGo       = mathGo(coreout.MathIsnan)
	mathIsinfGo       = mathGo(coreout.MathIsinf)
	mathIsfiniteGo    = mathGo(coreout.MathIsfinite)
	mathFloorGo       = mathGo(coreout.MathFloor)
	mathCeilGo        = mathGo(coreout.MathCeil)
	mathTruncGo       = mathGo(coreout.MathTrunc)
	mathHypotGo       = mathGo(coreout.MathHypot)
	mathUlpGo         = mathGo(coreout.MathUlp)
	mathLdexpGo       = mathGo(coreout.MathLdexp)
	mathFmodGo        = mathGo(coreout.MathFmod)
	mathRemainderGo   = mathGo(coreout.MathRemainder)
	mathNextafterGo   = mathGo(coreout.MathNextafter)
	mathNextafterKwGo = mathGo(coreout.MathNextafterKw)
	mathModfGo        = mathGo(coreout.MathModf)
	mathFrexpGo       = mathGo(coreout.MathFrexp)
	mathIscloseGo     = mathGo(coreout.MathIsclose)
	mathIscloseKwGo   = mathGo(coreout.MathIscloseKw)
	mathExp2Go        = mathGo(coreout.MathExp2)
	mathErfGo         = mathGo(coreout.MathErf)
	mathErfcGo        = mathGo(coreout.MathErfc)
	mathGammaGo       = mathGo(coreout.MathGamma)
	mathLgammaGo      = mathGo(coreout.MathLgamma)
)
