package util

import (
	"math"
	"regexp"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internal/tty, node 23.11.1's lib/internal/tty.js in Go: getColorDepth, the colors an environment's
// variables say a terminal takes, read in node's order with its frames, and hasColors.

const ttyScript = "node:internal/tty"

func init() { builtin.RegisterInternal("internal/tty", loadTTY) }

const (
	colors2   = 1
	colors16  = 4
	colors256 = 8
	colors16m = 24
)

// termEnvs is TERM_ENVS, in its literal's order.
var termEnvs = [...]struct {
	term  string
	depth int
}{
	{"eterm", colors16}, {"cons25", colors16}, {"console", colors16}, {"cygwin", colors16},
	{"dtterm", colors16}, {"gnome", colors16}, {"hurd", colors16}, {"jfbterm", colors16},
	{"konsole", colors16}, {"kterm", colors16}, {"mlterm", colors16}, {"mosh", colors16m},
	{"putty", colors16}, {"st", colors16}, {"rxvt-unicode-24bit", colors16m}, {"terminator", colors16m},
}

// termEnvsRegExp is TERM_ENVS_REG_EXP. Its matches see a primitive string, so nothing of them shows.
var termEnvsRegExp = [...]*regexp.Regexp{
	regexp.MustCompile(`ansi`), regexp.MustCompile(`color`), regexp.MustCompile(`linux`),
	regexp.MustCompile(`^con[0-9]*x[0-9]`), regexp.MustCompile(`^rxvt`), regexp.MustCompile(`^screen`),
	regexp.MustCompile(`^xterm`), regexp.MustCompile(`^vt100`),
}

var teamCityVersion = regexp.MustCompile(`^(9\.(0*[1-9]\d*)\.|\d{2,}\.)`)

// ciSigns are the variables whose presence beside CI says the CI's log takes 256 colors.
var ciSigns = [...]string{"APPVEYOR", "BUILDKITE", "CIRCLECI", "DRONE", "GITHUB_ACTIONS", "GITLAB_CI", "TRAVIS"}

// ciSomeExpr is how V8 names the callee [...].some when it is no function.
const ciSomeExpr = `["APPVEYOR","BUILDKITE","CIRCLECI","DRONE","GITHUB_ACTIONS","GITLAB_CI","TRAVIS"].some`

// ttyMod is internal/tty in a Runtime.
type ttyMod struct {
	r *js.Runtime
	l *goutil.Lib
	f *goutil.Frames

	process, termEnvs, toLowerCase, split js.Value
	getColorDepth, hasColors              js.Value
	signIn                                *js.FunctionTemplate

	osRelease js.Value // OSRelease: os.release() split, from the first depth on win32
	warned    bool
}

func loadTTY(r *js.Runtime, module js.Value) error {
	m := &ttyMod{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, ttyScript)}
	process, err := goutil.Global(r, "process")
	if err != nil {
		return err
	}
	m.process = process.Keep()
	primordials, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	for _, p := range []struct {
		dst  *js.Value
		name string
	}{{&m.toLowerCase, "StringPrototypeToLowerCase"}, {&m.split, "StringPrototypeSplit"}} {
		v, err := primordials.Get(p.name)
		if err != nil {
			return err
		}
		*p.dst = v.Keep()
	}
	envs, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, e := range termEnvs {
		if err := envs.Set(e.term, e.depth); err != nil {
			return err
		}
	}
	m.termEnvs = envs.Keep()
	for _, fn := range []struct {
		dst    *js.Value
		name   string
		length int
		body   js.Func
	}{{&m.getColorDepth, "getColorDepth", 0, m.getColorDepthJS}, {&m.hasColors, "hasColors", 2, m.hasColorsJS}} {
		v, err := m.l.Function(fn.name, fn.length, fn.body)
		if err != nil {
			return err
		}
		*fn.dst = v.Keep()
	}
	exports, err := m.l.Scope("getColorDepth", m.getColorDepth, "hasColors", m.hasColors)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// getColorDepthJS is getColorDepth(env = process.env).
func (m *ttyMod) getColorDepthJS(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "getColorDepth", 106, 38, c.This, m.getColorDepth, func(x *goutil.Run) js.Value {
		return m.colorDepth(x, c.Argument(0))
	})
}

// colorDepth is getColorDepth's body: COLORS_2, _16, _256 or _16m, or what TERM_ENVS has for the
// terminal.
func (m *ttyMod) colorDepth(x *goutil.Run, env js.Value) js.Value {
	if env.IsUndefined() {
		env = x.Get(106, 38, m.process, "env")
	}
	if !x.Get(109, 11, env, "FORCE_COLOR").IsUndefined() {
		force := x.Get(110, 17, env, "FORCE_COLOR")
		switch {
		case goutil.Is(force, ""), goutil.Is(force, "1"), goutil.Is(force, "true"):
			return m.warn(x, 114, env, colors16)
		case goutil.Is(force, "2"):
			return m.warn(x, 117, env, colors256)
		case goutil.Is(force, "3"):
			return m.warn(x, 120, env, colors16m)
		}
		return x.Number(colors2)
	}
	if !x.Get(127, 11, env, "NODE_DISABLE_COLORS").IsUndefined() || !x.Get(129, 11, env, "NO_COLOR").IsUndefined() ||
		goutil.Is(x.Get(133, 11, env, "TERM"), "dumb") {
		return x.Number(colors2)
	}
	if goutil.Is(x.Get(137, 15, m.process, "platform"), "win32") {
		return m.windowsDepth(x)
	}
	if x.Get(157, 11, env, "TMUX").ToBoolean() {
		return x.Number(colors256)
	}
	if x.Get(161, 11, env, "CI").ToBoolean() {
		signs := make([]js.Value, len(ciSigns))
		for i, s := range ciSigns {
			signs[i] = x.Str(s)
		}
		in := x.Closure(&m.signIn, "", 1, m.signInJS, env, false)
		if x.Invoke(170, 7, x.Array(signs...), "some", ciSomeExpr, in).ToBoolean() ||
			goutil.Is(x.Get(170, 42, env, "CI_NAME"), "codeship") {
			return x.Number(colors256)
		}
		return x.Number(colors2)
	}
	if x.Do(176, 26, func() (js.Value, error) {
		ok, err := env.Has("TEAMCITY_VERSION")
		return m.r.Bool(ok), err
	}).ToBoolean() {
		v := x.ToStr(177, 12, x.Get(177, 69, env, "TEAMCITY_VERSION"))
		if x.Err == nil && teamCityVersion.MatchString(v.String()) {
			return x.Number(colors16)
		}
		return x.Number(colors2)
	}
	program := x.Get(181, 15, env, "TERM_PROGRAM")
	switch {
	case goutil.Is(program, "iTerm.app"):
		if !x.Get(183, 16, env, "TERM_PROGRAM_VERSION").ToBoolean() {
			return x.Number(colors256)
		}
		v := x.ToStr(184, 9, x.Get(184, 45, env, "TERM_PROGRAM_VERSION")).String()
		if len(v) >= 2 && v[0] >= '0' && v[0] <= '2' && v[1] == '.' {
			return x.Number(colors256)
		}
		return x.Number(colors16m)
	case goutil.Is(program, "HyperTerm"), goutil.Is(program, "MacTerm"):
		return x.Number(colors16m)
	case goutil.Is(program, "Apple_Terminal"):
		return x.Number(colors256)
	}
	if goutil.Is(x.Get(196, 11, env, "COLORTERM"), "truecolor") || goutil.Is(x.Get(196, 44, env, "COLORTERM"), "24bit") {
		return x.Number(colors16m)
	}
	if x.Get(200, 11, env, "TERM").ToBoolean() {
		term := x.ToStr(201, 9, x.Get(201, 47, env, "TERM"))
		if x.Err == nil && strings.HasPrefix(term.String(), "xterm-256") {
			return x.Number(colors256)
		}
		termEnv := x.Prim(205, 21, m.toLowerCase, x.Get(205, 52, env, "TERM"))
		if x.GetK(207, 18, m.termEnvs, termEnv).ToBoolean() {
			return x.GetK(208, 23, m.termEnvs, termEnv)
		}
		if x.Err != nil {
			return js.Value{}
		}
		s := termEnv.String()
		for _, re := range termEnvsRegExp {
			if re.MatchString(s) {
				return x.Number(colors16)
			}
		}
	}
	if x.Get(216, 11, env, "COLORTERM").ToBoolean() {
		return x.Number(colors16)
	}
	return x.Number(colors2)
}

// warn is warnOnDeactivatedColors(env) at line:9, then depth.
func (m *ttyMod) warn(x *goutil.Run, line int, env js.Value, depth int) js.Value {
	if !m.warned {
		x.Do(line, 9, func() (js.Value, error) {
			return m.l.In(m.f, "warnOnDeactivatedColors", 82, 7, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
				name := ""
				if !y.Get(85, 11, env, "NODE_DISABLE_COLORS").IsUndefined() {
					name = "NODE_DISABLE_COLORS"
				}
				if !y.Get(87, 11, env, "NO_COLOR").IsUndefined() {
					if name != "" {
						name += "' and '"
					}
					name += "NO_COLOR"
				}
				if name != "" {
					y.Invoke(95, 13, m.process, "emitWarning", "process.emitWarning",
						y.Text("The '"+name+"' env is ignored due to the 'FORCE_COLOR' env being set."), y.Str("Warning"))
					m.warned = y.Err == nil
				}
				return js.Value{}
			})
		})
	}
	return x.Number(float64(depth))
}

// windowsDepth is the depth on win32: from the build of Windows 10 os.release() names.
func (m *ttyMod) windowsDepth(x *goutil.Run) js.Value {
	if m.osRelease.IsUndefined() {
		os := x.Do(140, 27, func() (js.Value, error) { return builtin.Require(m.r, "os") })
		release := x.Get(140, 15, os, "release")
		parts := x.Prim(141, 19, m.split, x.Call(141, 40, release, js.Value{}, "release"), x.Str("."), x.Number(3))
		if x.Err != nil {
			return js.Value{}
		}
		m.osRelease = parts.Keep()
	}
	if x.Num(146, 9, x.Get(146, 19, m.osRelease, "0")) >= 10 {
		build := x.Num(147, 21, x.Get(147, 31, m.osRelease, "2"))
		if build >= 14931 {
			return x.Number(colors16m)
		}
		if build >= 10586 {
			return x.Number(colors256)
		}
	}
	return x.Number(colors16)
}

// signInJS is the arrow (sign) => sign in env that getColorDepth gives [...].some.
func (m *ttyMod) signInJS(c js.FunctionCall) (js.Value, error) {
	return m.l.In(m.f, "", 170, 27, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Do(170, 27, func() (js.Value, error) {
			ok, err := c.Data.Has(c.Argument(0))
			return m.r.Bool(ok), err
		})
	})
}

// hasColorsJS is hasColors(count, env): whether 2 ** depth reaches count, 16 when only env is given.
func (m *ttyMod) hasColorsJS(c js.FunctionCall) (js.Value, error) {
	count, env := c.Argument(0), c.Argument(1)
	return m.l.In(m.f, "hasColors", 223, 7, c.This, m.hasColors, func(x *goutil.Run) js.Value {
		if env.IsUndefined() && (count.IsUndefined() || (count.TypeOf() == "object" && !count.IsNull())) {
			env, count = count, x.Number(16)
		} else {
			x.Do(228, 5, func() (js.Value, error) {
				return Validate(m.r, ValidateInteger, count, x.Str("count"), x.Number(2))
			})
		}
		depth := x.Do(231, 24, func() (js.Value, error) {
			return m.l.In(m.f, "getColorDepth", 106, 38, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
				return m.colorDepth(y, env)
			})
		})
		n := x.Num(231, 21, depth)
		if x.Err != nil {
			return js.Value{}
		}
		want, _ := count.ToNumber()
		return x.Bool(want <= math.Pow(2, n))
	})
}
