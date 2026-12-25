package builtin

import (
	"slices"
	"strconv"
)

func cpuid(eax, ecx uint32) (a, b, c, d uint32)
func xgetbv(xcr uint32) (lo, hi uint32)

// engineCPUFeatures is the line V8's help starts with on x64: CpuFeatures::PrintFeatures after
// CpuFeatures::ProbeImpl (src/codegen/x64/assembler-x64.cc) with probe's --enable-* and --mcpu,
// over what base::CPU (src/base/cpu.cc) reads of the processor.
func engineCPUFeatures(probe engineView) string {
	flag := func(name string) bool { b, _ := probe.value(name).(bool); return b }
	var sse3, ssse3, sse41, sse42, popcnt, osxsave, avx, avx2, avxVNNI, fma3, f16c, atom bool
	var bmi1, bmi2, lzcnt, sahf bool
	ids, _, _, _ := cpuid(0, 0)
	if ids > 0 {
		eax, _, c, _ := cpuid(1, 0)
		var b70, a71 uint32
		if ids >= 7 {
			var a70 uint32
			a70, b70, _, _ = cpuid(7, 0)
			if a70 >= 1 {
				a71, _, _, _ = cpuid(7, 1)
			}
		}
		model := (eax>>4)&0xf + (eax>>12)&0xf0
		family := (eax >> 8) & 0xf
		sse3, ssse3, sse41, sse42 = c&1 != 0, c&0x200 != 0, c&0x80000 != 0, c&0x100000 != 0
		popcnt, osxsave, avx = c&0x800000 != 0, c&0x8000000 != 0, c&0x10000000 != 0
		avx2, avxVNNI, fma3, f16c = b70&0x20 != 0, a71&0x10 != 0, c&0x1000 != 0, c&0x20000000 != 0
		atom = family == 6 && slices.Contains([]uint32{0x1c, 0x26, 0x36, 0x27, 0x35, 0x37, 0x4a, 0x4d, 0x4c, 0x6e}, model)
	}
	if ids >= 7 {
		_, b, _, _ := cpuid(7, 0)
		bmi1, bmi2 = b&0x8 != 0, b&0x100 != 0
	}
	if ext, _, _, _ := cpuid(0x80000000, 0); ext > 0x80000000 {
		_, _, c, _ := cpuid(0x80000001, 0)
		lzcnt, sahf = c&0x20 != 0, c&0x1 != 0
	}

	// OSHasAVXSupport; Go's darwin/amd64 floor (macOS 11, Darwin 20) is past its Darwin 13 check.
	hasAVX := false
	if avx && osxsave {
		lo, _ := xgetbv(0)
		hasAVX = lo&0x6 == 0x6
	}
	s := map[string]bool{"SSE4_2": sse42, "SSE4_1": sse41, "SSSE3": ssse3, "SSE3": sse3, "F16C": f16c,
		"AVX": hasAVX, "AVX2": hasAVX && avx2, "AVX_VNNI": hasAVX && avxVNNI, "FMA3": hasAVX && fma3,
		"SAHF": sahf && flag("enable-sahf"), "BMI1": bmi1 && flag("enable-bmi1"), "BMI2": bmi2 && flag("enable-bmi2"),
		"LZCNT": lzcnt && flag("enable-lzcnt"), "POPCNT": popcnt && flag("enable-popcnt")}
	switch mcpu, _ := probe.value("mcpu").(string); mcpu {
	case "auto":
		s["ATOM"] = atom
	case "atom":
		s["ATOM"] = true
	}
	s["SSE3"] = s["SSE3"] && flag("enable-sse3")
	s["SSSE3"] = s["SSSE3"] && flag("enable-ssse3") && s["SSE3"]
	s["SSE4_1"] = s["SSE4_1"] && flag("enable-sse4-1") && s["SSSE3"]
	s["SSE4_2"] = s["SSE4_2"] && flag("enable-sse4-2") && s["SSE4_1"]
	s["AVX"] = s["AVX"] && flag("enable-avx") && s["SSE4_2"]
	s["AVX2"] = s["AVX2"] && flag("enable-avx2") && s["AVX"]
	s["AVX_VNNI"] = s["AVX_VNNI"] && flag("enable-avx-vnni") && s["AVX"]
	s["FMA3"] = s["FMA3"] && flag("enable-fma3") && s["AVX"]
	s["F16C"] = s["F16C"] && flag("enable-f16c") && s["AVX"]

	line := ""
	for i, name := range []string{"SSE3", "SSSE3", "SSE4_1", "SSE4_2", "SAHF", "AVX", "AVX2", "AVX_VNNI", "FMA3",
		"F16C", "BMI1", "BMI2", "LZCNT", "POPCNT", "ATOM"} {
		if i > 0 {
			line += " "
		}
		n := 0
		if s[name] {
			n = 1
		}
		line += name + "=" + strconv.Itoa(n)
	}
	return line + "\n"
}
