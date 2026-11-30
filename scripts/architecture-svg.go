//go:build ignore

// architecture-svg writes docs/assets/architecture-light.svg and
// architecture-dark.svg, the README's animated diagram of how warp runs a
// program. The README picks one by the reader's GitHub theme. Run it from the
// repository root:
//
//	go run scripts/architecture-svg.go
package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

const (
	width, height = 800, 752
	dur           = "9.0"
	begin         = "0.4"
)

var palettes = map[string]string{
	"light": "--card: #ffffff; --stroke: #d8dee4; --text: #1f2328; --muted: #59636e; --pill: #f6f8fa; --pillstroke: #d1d9e0; " +
		"--line: #8c959f; --mod1: #eef6ff; --mod2: #f3f0ff; --modstroke: #9ec5fe; --green: #1a7f37; --amber: #bf8700; " +
		"--blue: #0969da; --violet: #8250df; --red: #cf222e; --dot: #0969da;",
	"dark": "--card: #151b23; --stroke: #3d444d; --text: #f0f6fc; --muted: #9198a1; --pill: #0d1117; --pillstroke: #3d444d; " +
		"--line: #656c76; --mod1: #0f2138; --mod2: #1d1736; --modstroke: #1f6feb; --green: #3fb950; --amber: #d29922; " +
		"--blue: #4493f8; --violet: #ab7df8; --red: #f85149; --dot: #79c0ff;",
}

const style = `text { font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", "Noto Sans", Helvetica, Arial, sans-serif; fill: var(--text); }
.mono { font-family: ui-monospace, SFMono-Regular, "SF Mono", Menlo, Consolas, "Liberation Mono", monospace; }
.tag { font-size: 10.5px; font-weight: 600; letter-spacing: 1.2px; }
.title { font-size: 17px; font-weight: 600; }
.sub { font-size: 13px; fill: var(--muted); }
.small { font-size: 11.5px; fill: var(--muted); }
.chip { font-size: 11px; fill: var(--text); }
.procname { font-size: 14px; font-weight: 600; fill: var(--blue); }
.card { fill: var(--card); stroke: var(--stroke); stroke-width: 1; }
.pill { fill: var(--pill); stroke: var(--pillstroke); stroke-width: 1; }
.labelpill { fill: var(--card); stroke: var(--stroke); stroke-width: 1; }
.module { fill: url(#module); stroke: var(--modstroke); stroke-width: 1.2; }
.wire { stroke: var(--line); stroke-width: 1.5; fill: none; }
.head { stroke: var(--line); stroke-width: 1.8; fill: none; stroke-linecap: round; stroke-linejoin: round; }
.miss { stroke: var(--red); stroke-width: 1.5; fill: none; stroke-dasharray: 4 4; opacity: 0.55; }
.misshead { stroke: var(--red); stroke-width: 1.8; fill: none; stroke-linecap: round; stroke-linejoin: round; opacity: 0.7; }
.badge { stroke-width: 1; fill-opacity: 0.12; }
.badgetext { font-size: 11px; font-weight: 600; }
.badgetext.green { fill: var(--green); } .badgetext.amber { fill: var(--amber); } .badgetext.blue { fill: var(--blue); }
.badgetext.violet { fill: var(--violet); } .badgetext.red { fill: var(--red); }
.tag.green { fill: var(--green); } .tag.amber { fill: var(--amber); } .tag.blue { fill: var(--blue); } .tag.violet { fill: var(--violet); } .tag.red { fill: var(--red); }
.glow { fill-opacity: 0.22; stroke-width: 1.5; }
.glowcard { fill-opacity: 0.09; stroke-width: 1.8; }
.dot { fill: var(--dot); }
.reddot { fill: var(--red); }
.mod1 { stop-color: var(--mod1); } .mod2 { stop-color: var(--mod2); }
</style>`

const desc = "A JavaScript or Python 3.12 program is parsed and compiled once into one register bytecode, shared by both languages; bytecode read from bytes is verified first. " +
	"Each instruction is linked from a per-architecture template into amd64 or arm64 machine code, which calls shared hand-written kernels and native builtins; " +
	"hot functions can move on to an optimizing second tier. The rare case a template does not handle is handed to the bytecode interpreter, " +
	"the oracle every tier agrees with, and execution comes back. Every value of both languages lives in one capped arena with a precise, non-moving collector. " +
	"A program that passes its memory cap, its deadline or an interrupt from Go stops with an error it cannot catch, and the runtime stays usable."

type svg struct{ lines []string }

func (s *svg) o(format string, a ...any) { s.lines = append(s.lines, fmt.Sprintf(format, a...)) }

// num prints a coordinate in its shortest form.
func num(x float64) string { return strconv.FormatFloat(x, 'f', -1, 64) }

// textWidth estimates a label's width at the given font size.
func textWidth(s string, mono bool, size float64) float64 {
	k := 0.57
	if mono {
		k = 0.61
	}
	return float64(len([]rune(s))) * size * k
}

func esc(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

func (s *svg) text(x, y float64, t, class, anchor string) {
	s.o(`<text x="%.1f" y="%.1f" class="%s" text-anchor="%s">%s</text>`, x, y, class, anchor, esc(t))
}

func (s *svg) card(x, y, w, h int, class string, rx int) {
	s.o(`<rect x="%d" y="%d" width="%d" height="%d" rx="%d" class="%s"/>`, x, y, w, h, rx, class)
}

func (s *svg) badge(right float64, y int, label, color string) {
	w := textWidth(label, false, 11) + 20
	x := right - w
	s.o(`<rect x="%.1f" y="%d" width="%.1f" height="22" rx="11" class="badge" style="fill:var(--%s);stroke:var(--%s)"/>`, x, y, w, color, color)
	s.text(x+w/2, float64(y+15), label, "badgetext "+color, "middle")
}

func (s *svg) chip(x float64, y int, label string, mono bool) float64 {
	w := textWidth(label, mono, 11) + 18
	s.o(`<rect x="%.1f" y="%d" width="%.1f" height="24" rx="6" class="pill"/>`, x, y, w)
	class := "chip"
	if mono {
		class = "chip mono"
	}
	s.text(x+w/2, float64(y+16), label, class, "middle")
	return w
}

// opacity shows an element over [a, b] of the loop, fading in and out.
func opacity(a, b float64) string {
	const fade = 0.012
	ts := []float64{0, max(a-fade, 0), a, b, min(b+fade, 1), 1}
	vs := []string{"0", "0", "1", "1", "0", "0"}
	var keys []string
	for _, t := range ts {
		keys = append(keys, fmt.Sprintf("%.3f", t))
	}
	return fmt.Sprintf(`<animate attributeName="opacity" values="%s" keyTimes="%s" dur="%ss" begin="%ss" repeatCount="indefinite"/>`,
		strings.Join(vs, ";"), strings.Join(keys, ";"), dur, begin)
}

// dot moves a dot along path over [a, b] of the loop.
func (s *svg) dot(path string, a, b float64, class string) {
	s.o(`<circle r="4.5" class="%s" opacity="0">`, class)
	s.o(`  <animateMotion path="%s" keyPoints="0;0;1;1" keyTimes="0;%.3f;%.3f;1" calcMode="linear" dur="%ss" begin="%ss" repeatCount="indefinite"/>`, path, a, b, dur, begin)
	s.o("  %s", opacity(a, b+0.005))
	s.o("</circle>")
}

// glow lights a chip (rx 6) or a whole card over [a, b] of the loop.
func (s *svg) glow(x float64, y int, w float64, h int, a, b float64, color string, rx int) {
	class := "glow"
	if rx > 6 {
		class = "glowcard"
	}
	s.o(`<rect x="%.1f" y="%d" width="%.1f" height="%d" rx="%d" class="%s" style="fill:var(--%s);stroke:var(--%s)" opacity="0">`, x, y, w, h, rx, class, color, color)
	s.o("  %s", opacity(a, b))
	s.o("</rect>")
}

func (s *svg) path(d, class string) { s.o(`<path d="%s" class="%s"/>`, d, class) }

// head draws an arrowhead at (x, y) pointing in dir.
func (s *svg) head(x, y float64, dir, class string) {
	const k = 5
	var d string
	switch dir {
	case "down":
		d = fmt.Sprintf("M%s,%s L%s,%s L%s,%s", num(x-k), num(y-k), num(x), num(y), num(x+k), num(y-k))
	case "up":
		d = fmt.Sprintf("M%s,%s L%s,%s L%s,%s", num(x-k), num(y+k), num(x), num(y), num(x+k), num(y+k))
	case "right":
		d = fmt.Sprintf("M%s,%s L%s,%s L%s,%s", num(x-k), num(y-k), num(x), num(y), num(x-k), num(y+k))
	default:
		d = fmt.Sprintf("M%s,%s L%s,%s L%s,%s", num(x+k), num(y-k), num(x), num(y), num(x+k), num(y+k))
	}
	s.path(d, class)
}

func (s *svg) labelPill(cx float64, cy int, t string) {
	w := textWidth(t, false, 11) + 22
	s.o(`<rect x="%.1f" y="%d" width="%.1f" height="22" rx="11" class="labelpill"/>`, cx-w/2, cy-11, w)
	s.text(cx, float64(cy+4), t, "small", "middle")
}

type at struct {
	x float64
	y int
	w float64
}

// chips lays out rows of chips from (x, y), 30 apart, and records where each one is.
func (s *svg) chips(x, y int, rows [][]string, mono func(string) bool, where map[string]at) {
	for i, row := range rows {
		cx := float64(x)
		for _, t := range row {
			w := s.chip(cx, y+30*i, t, mono(t))
			where[t] = at{cx, y + 30*i, w}
			cx += w + 6
		}
	}
}

func draw(theme string) string {
	s := &svg{}
	s.o(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" role="img" aria-labelledby="title desc">`, width, height, width, height)
	s.o(`<title id="title">How warp runs a program</title>`)
	s.o(`<desc id="desc">%s</desc>`, desc)
	s.o("<style>\nsvg { %s }\n%s", palettes[theme], style)
	s.o(`<defs><linearGradient id="module" x1="0" y1="0" x2="1" y2="1"><stop offset="0" class="mod1"/><stop offset="1" class="mod2"/></linearGradient></defs>`)
	never := func(string) bool { return false }
	always := func(string) bool { return true }

	// The program.
	s.card(110, 14, 580, 76, "card", 12)
	s.text(400, 37, "PROGRAM", "tag green", "middle")
	s.text(400, 59, "JavaScript and Python 3.12", "title", "middle")
	s.text(400, 78, "scripts · ES modules · Node.js apps · CPython's command line", "sub", "middle")

	// The engine.
	s.card(20, 140, 760, 440, "module", 16)
	s.text(760, 168, "warp: one engine in pure Go", "procname mono", "end")
	s.text(760, 186, "no cgo, embeds in any Go program", "small", "end")

	const (
		bx, by, bw, bh = 40, 196, 320, 148  // bytecode
		ix, iy, iw, ih = 40, 366, 320, 128  // interpreter
		mx, my, mw, mh = 440, 196, 320, 298 // machine code
		ax, ay, aw, ah = 40, 516, 720, 48   // arena
	)

	s.path(fmt.Sprintf("M200,90 L200,%d", by), "wire")
	s.head(200, by, "down", "head")
	s.labelPill(200, 117, "parsed and compiled once")

	s.card(bx, by, bw, bh, "card", 12)
	s.text(bx+18, by+25, "BYTECODE", "tag violet", "start")
	s.badge(bx+bw-14, by+11, "verified", "violet")
	s.text(bx+18, by+50, "One register bytecode", "title", "start")
	s.text(bx+18, by+71, "Both languages compile to one format;", "small", "start")
	s.text(bx+18, by+87, "bytecode read from bytes is verified.", "small", "start")
	ops := map[string]at{}
	s.chips(bx+16, by+104, [][]string{{"GETPROP", "ADD", "LT", "CALL", "PYGETATTR"}}, always, ops)

	s.card(ix, iy, iw, ih, "card", 12)
	s.text(ix+18, iy+25, "INTERPRETER", "tag amber", "start")
	s.text(ix+18, iy+50, "The oracle for every tier", "title", "start")
	interp := map[string]at{}
	s.chips(ix+16, iy+62, [][]string{{"every platform", "WithInterpreterOnly"}, {"template handoffs", "-tier bytecode"}},
		func(t string) bool { return t == "WithInterpreterOnly" || t == "-tier bytecode" }, interp)

	s.card(mx, my, mw, mh, "card", 12)
	s.text(mx+18, my+25, "MACHINE CODE", "tag blue", "start")
	s.badge(mx+mw-14, my+11, "amd64 · arm64", "blue")
	s.text(mx+18, my+50, "Linked, not compiled", "title", "start")
	s.text(mx+18, my+71, "Each instruction links from its template,", "small", "start")
	s.text(mx+18, my+87, "so code starts with no compile pause.", "small", "start")
	code := map[string]at{}
	s.chips(mx+16, my+104, [][]string{
		{"per-op templates", "jitcore kernels"},
		{"native builtins", "inline caches"},
		{"AOT at load", "JIT on hot code", "OSR"},
		{"second tier", "SSA", "deopt guards"},
		{"Python with exact refcounts"},
	}, never, code)

	s.card(ax, ay, aw, ah, "card", 12)
	s.text(ax+18, float64(ay+29), "ARENA", "tag green", "start")
	arena := map[string]at{}
	s.chips(ax+86, ay+12, [][]string{{"{kind, payload}", "shapes", "strings", "precise, non-moving GC", "one cap per runtime"}},
		func(t string) bool { return t == "{kind, payload}" }, arena)

	// Bytecode to machine code, and the handoff between machine code and the interpreter.
	const ly = by + 54
	s.path(fmt.Sprintf("M%d,%d L%d,%d", bx+bw, ly, mx, ly), "wire")
	s.head(mx, ly, "right", "head")
	s.text(400, ly-8, "linked", "small", "middle")
	const hy, hy2 = iy + 40, iy + 84
	s.path(fmt.Sprintf("M%d,%d L%d,%d", mx, hy, ix+iw, hy), "wire")
	s.head(ix+iw, hy, "left", "head")
	s.path(fmt.Sprintf("M%d,%d L%d,%d", ix+iw, hy2, mx, hy2), "wire")
	s.head(mx, hy2, "right", "head")
	s.text(400, hy-8, "handoff", "small", "middle")
	s.text(400, hy2+18, "back", "small", "middle")
	s.path(fmt.Sprintf("M200,%d L200,%d", by+bh, iy), "wire")
	s.head(200, iy, "down", "head")

	// Both tiers work on the arena.
	s.path(fmt.Sprintf("M200,%d L200,%d", iy+ih, ay), "wire")
	s.head(200, ay, "down", "head")
	s.path(fmt.Sprintf("M600,%d L600,%d", my+mh, ay), "wire")
	s.head(600, ay, "down", "head")

	// The bounds.
	const kx, ky, kw, kh = 110, 606, 580, 82
	s.card(kx, ky, kw, kh, "card", 12)
	s.text(400, ky+24, "BOUNDS", "tag red", "middle")
	s.text(400, ky+47, "memory cap · deadline · interrupt from Go", "title", "middle")
	s.text(400, ky+67, "the run stops with an error it cannot catch; the runtime stays usable", "sub", "middle")
	stop := fmt.Sprintf("M%d,%d L30,%d L30,%d L%d,%d", ax, ay+24, ay+24, ky+41, kx, ky+41)
	s.path(stop, "miss")
	s.head(kx, ky+41, "right", "misshead")
	s.text(400, height-34, "Machine code on Linux, macOS and Windows, on amd64 and arm64; the bytecode VM everywhere else.", "small", "middle")
	s.text(400, height-17, "A program reaches files, sockets and processes only through the host its embedder grants.", "small", "middle")

	// The animation: a program compiles to bytecode, which links to machine
	// code; a rare case is handed to the interpreter and comes back; values
	// live in the arena. Then a run passes its bounds and stops.
	s.dot(fmt.Sprintf("M200,90 L200,%d", by), 0.00, 0.05, "dot")
	t := 0.06
	for _, n := range []string{"GETPROP", "ADD", "LT", "CALL", "PYGETATTR"} {
		c := ops[n]
		s.glow(c.x, c.y, c.w, 24, t, t+0.03, "violet", 6)
		t += 0.035
	}
	s.dot(fmt.Sprintf("M%d,%d L%d,%d", bx+bw, ly, mx, ly), 0.24, 0.29, "dot")
	s.glow(mx, my, mw, mh, 0.29, 0.33, "blue", 12)
	for i, n := range []string{"per-op templates", "jitcore kernels", "inline caches"} {
		c := code[n]
		a := 0.33 + 0.025*float64(i)
		s.glow(c.x, c.y, c.w, 24, a, a+0.06, "blue", 6)
	}
	s.dot(fmt.Sprintf("M%d,%d L%d,%d", mx, hy, ix+iw, hy), 0.44, 0.49, "dot")
	s.glow(ix, iy, iw, ih, 0.49, 0.54, "amber", 12)
	c := interp["template handoffs"]
	s.glow(c.x, c.y, c.w, 24, 0.49, 0.54, "amber", 6)
	s.dot(fmt.Sprintf("M%d,%d L%d,%d", ix+iw, hy2, mx, hy2), 0.54, 0.59, "dot")
	s.dot(fmt.Sprintf("M600,%d L600,%d", my+mh, ay), 0.60, 0.64, "dot")
	for i, n := range []string{"{kind, payload}", "shapes", "precise, non-moving GC"} {
		c := arena[n]
		a := 0.64 + 0.015*float64(i)
		s.glow(c.x, c.y, c.w, 24, a, a+0.06, "green", 6)
	}

	c = arena["one cap per runtime"]
	s.glow(c.x, c.y, c.w, 24, 0.72, 0.78, "red", 6)
	s.dot(stop, 0.74, 0.86, "reddot")
	s.glow(kx, ky, kw, kh, 0.86, 0.97, "red", 12)
	s.glow(ax, ay, aw, ah, 0.88, 0.97, "red", 12)

	s.o("</svg>")
	return strings.Join(s.lines, "\n") + "\n"
}

func main() {
	if err := os.MkdirAll("docs/assets", 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, theme := range []string{"light", "dark"} {
		name := "docs/assets/architecture-" + theme + ".svg"
		if err := os.WriteFile(name, []byte(draw(theme)), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}
