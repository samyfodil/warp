// Package compiler turns a warp AST into register bytecode (the program Artifact).
//
// Anything the compiler does not handle returns an error wrapping ErrUnsupported, so callers can
// tell "not implemented" from a real failure.
//
// Register model: named locals occupy the low registers of the frame window; temporaries are a
// LIFO stack above them. compileExpr allocates result registers with pushTemp and releases them
// with popTo; it always leaves exactly one live register (the result) on top, so a binary operator
// can compile its left and right into adjacent temporaries and fold the result into the left one.
// The high-water mark becomes the function's NumRegs.
package compiler

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/fdlibm"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

// ErrUnsupported wraps every "this syntax is not compiled yet" error. Match it with errors.Is.
var ErrUnsupported = errors.New("compiler: unsupported expression")

// ErrEarlySyntax wraps a genuine static-semantics Early Error that a conforming engine reports as a
// SyntaxError before evaluation (e.g. `super` / `new.target` in global code). It is distinct from
// ErrUnsupported (a not-yet-implemented feature): the test262 runner credits a negative:parse/early
// test that fails with this, since the rejection is correct, not a coverage gap. Match with errors.Is.
var ErrEarlySyntax = errors.New("compiler: early SyntaxError")

// maxOperand is the largest value an instruction operand (a uint16) can hold; register and
// constant counts must stay below it.
const maxOperand = 0xFFFF

// maxArrayWindow is the most elements an array literal builds from a window of a register each; a
// longer one appends them one at a time, so its function's frame does not grow with it.
const maxArrayWindow = 256

// Compile compiles a whole program into one Artifact with a single "<main>" function whose
// return value is the program's last expression (or undefined for an empty program).
func Compile(p *ast.Program) (*bytecode.Artifact, error) {
	c, err := compileWith(p, func() *compiler { return newCompiler() })
	if err != nil {
		return nil, err
	}
	return c.art, nil
}

func newCompiler() *compiler {
	return &compiler{art: &bytecode.Artifact{}, consts: map[value.Value]uint16{}, strs: map[string]uint32{}}
}

// compileWith runs the compiler mk makes over p, and if p has more constants than an operand
// reaches, a fresh one that loads into registers through WideConstants every constant no other
// instruction names, and names by operands only the static property names it uses most. If the
// other operand constants still overflow, the last one names no property name by an operand.
func compileWith(p *ast.Program, mk func() *compiler) (*compiler, error) {
	c := mk()
	c.sizeTables(p)
	err := c.run(p)
	for _, names := range [...]int{propNameOperands, 0} {
		if !errors.Is(err, errNarrowFull) {
			break
		}
		c = mk()
		c.wide, c.nameOperands = true, names
		c.sizeTables(p)
		err = c.run(p)
	}
	return c, err
}

// sizeTables sizes the string and constant tables for p's source, which holds one of each in about
// every hundred bytes, so that they are not grown and rehashed a step at a time.
func (c *compiler) sizeTables(p *ast.Program) {
	if p.Source == nil {
		return
	}
	n := len(p.Source.Text) / 128
	c.strs = make(map[string]uint32, n)
	c.consts = make(map[value.Value]uint16, n)
}

// CompileEvalCode compiles INDIRECT (global) eval code: like Compile, but its top-level let/const/class
// are eval-scoped (locals of the eval <main>, discarded per invocation) rather than global lexicals — the
// fresh lexical environment PerformEval gives every eval. Top-level var/function still go to the global
// var environment (EvalDeclarationInstantiation). Used for `eval(...)`; a Script ($262.evalScript) uses
// Compile (its lexicals are global).
func CompileEvalCode(p *ast.Program) (*bytecode.Artifact, error) {
	c, err := compileWith(p, func() *compiler {
		c := newCompiler()
		c.evalCode = true
		return c
	})
	if err != nil {
		return nil, err
	}
	return c.art, nil
}

// CompileEvalEnv compiles a direct-eval source as an env-resolved unit (direct-eval subsystem): its
// <main> resolves every free name through the caller's Environment Record chain (OpGetEnvName) and
// writes through it (OpSetEnvName), and its top-level var/function names — collected in GlobalVars /
// GlobalFuncs — are the EvalDeclarationInstantiation list the VM creates in the caller's var
// environment before running it. Unlike indirect eval (compiled with Compile, resolving against the
// global object), this sees and extends the caller's function-local bindings.
// The strict flag is the CALLER's strictness: a direct eval in strict code is strict even without its
// own "use strict" directive (which determines var-env isolation and strict semantics at runtime).
// superPropOK / superCallOK / newTargetOK are the calling function's static super / new.target context:
// a `super.x` / `super(...)` / `new.target` in the eval is an early SyntaxError unless its flag is set.
// argsForbidden marks a calling field initializer (no `arguments` binding): an `arguments` reference in
// the eval is then an early SyntaxError (the ContainsArguments rule inside an initializer).
// privateNames is the enclosing class private environment (from the caller's FuncProto): a synthetic
// private scope is pushed so the eval resolves `this.#x` to the same unforgeable mangled key.
func CompileEvalEnv(p *ast.Program, strict, superPropOK, superCallOK, newTargetOK, argsForbidden bool, privateNames []bytecode.PrivateName) (*bytecode.Artifact, error) {
	c, err := compileWith(p, func() *compiler {
		c := newCompiler()
		c.evalEnv, c.evalStrict, c.evalSuperPropOK, c.evalSuperCallOK, c.evalNewTargetOK = true, strict, superPropOK, superCallOK, newTargetOK
		c.evalArgsForbidden = argsForbidden
		c.privateBase(privateNames)
		return c
	})
	if err != nil {
		return nil, err
	}
	return c.art, nil
}

// privateBase gives c the private names of the class enclosing a direct eval.
func (c *compiler) privateBase(privateNames []bytecode.PrivateName) {
	if len(privateNames) > 0 {
		// The eval inherits the enclosing class's private names as a base scope (an eval-defined class
		// pushes its own scope above it). The mangled key interns into the eval's own const pool but
		// resolves to the same runtime heap string, so `this.#x` hits the element the class installed.
		scope := map[string]privBinding{}
		for _, pn := range privateNames {
			scope[pn.Source] = privBinding{key: c.propNameConst(pn.Mangled), method: pn.Method, mangled: pn.Mangled}
		}
		c.privScopes = append(c.privScopes, scope)
	}
}

// CompileModule compiles an ES module: like Compile, but `import`/`export` declarations are
// allowed, the module is strict, and "<main>" ends by building and RETURNING the module's
// namespace object (so a loader gets the namespace as the run's completion value — no separate
// export table). Static `import` declarations, `export … from`, and `export *` all compile (each
// `import`/re-export resolves its source via OpRequireModule); `import.meta` and full live-binding /
// circular-namespace semantics are deferred (imports read the source's namespace snapshot).
func CompileModule(p *ast.Program) (*bytecode.Artifact, error) {
	c, err := compileWith(p, func() *compiler {
		c := newCompiler()
		c.module = true
		return c
	})
	if err != nil {
		return nil, err
	}
	c.art.ModuleRecord = c.buildModuleRecord(p)
	return c.art, nil
}

// buildModuleRecord derives the static module metadata (RequestedModules + Import/Export entries) from
// the module's top-level import/export declarations, mirroring the spec's ParseModule derivation. It is
// a pure read of the AST (independent of bytecode emission), so the Link phase walks reliable data
// rather than reverse-engineering the namespace-trailer bytecode. Inert until the linker reads it.
func (c *compiler) buildModuleRecord(p *ast.Program) *bytecode.ModuleRecord {
	mr := &bytecode.ModuleRecord{}
	seen := map[string]bool{}
	request := func(spec string, attrs bytecode.ImportAttrs) {
		if !seen[spec] {
			seen[spec] = true
			mr.Requested = append(mr.Requested, spec)
		}
		if len(attrs) > 0 {
			if mr.RequestAttrs == nil {
				mr.RequestAttrs = map[string]bytecode.ImportAttrs{}
			}
			mr.RequestAttrs[spec] = attrs // see RequestAttrs's doc: last-write-wins on a repeated specifier
		}
	}
	// ParseModule step 10.a.ii needs importedBoundNames — the set of names bound by ANY import
	// declaration in the module, regardless of source position (`export {x}` may precede the
	// `import {x} from …` that binds it). So collect the import entries in a first pass and index
	// them by local name; the export pass below consults that index.
	imported := map[string]bytecode.ModuleImport{}
	for _, s := range p.Body {
		n, ok := s.(*ast.ImportDecl)
		if !ok {
			continue
		}
		if n.Phase == ast.PhaseSource && n.Default != "" {
			// `import source x from "m"` binds x to m's [[ModuleSource]] — an ImportEntry whose
			// [[ImportName]] is ~source~. It resolves no export name (so it stays out of mr.Imports,
			// below), but it IS an imported bound name, so a later `export {x}` reclassifies to an
			// indirect ExportEntry carrying ~source~ — which is what makes two modules that both do
			// `import source mod from "m"; export {mod}` resolve to the SAME ResolvedBinding instead of
			// two distinct local ones.
			imported[n.Default] = bytecode.ModuleImport{Source: n.Source, Import: bytecode.ImportNameSource, Local: n.Default}
			continue
		}
		if n.Phase != ast.PhaseEvaluation {
			continue
		}
		if n.Default != "" {
			imported[n.Default] = bytecode.ModuleImport{Source: n.Source, Import: "default", Local: n.Default}
		}
		if n.Namespace != "" {
			imported[n.Namespace] = bytecode.ModuleImport{Source: n.Source, Import: "*", Local: n.Namespace}
		}
		for _, sp := range n.Named {
			imported[sp.Local] = bytecode.ModuleImport{Source: n.Source, Import: sp.Imported, Local: sp.Local}
		}
	}
	for _, s := range p.Body {
		switch n := s.(type) {
		case *ast.ImportDecl:
			request(n.Source, importAttrs(n.Attributes))
			if n.Phase != ast.PhaseEvaluation {
				// `import source x from "m"` requests the module but imports no EXPORT from it: its
				// [[ImportName]] is ~source~, not a name ResolveExport can look up. Recording it as a
				// default/named import would make the link check hunt for an export that is not being
				// asked for. The module is still requested, so its resolution failure still wins.
				// `import defer * as ns from "m"` is [[ImportName]] ~namespace-object~ for the same reason:
				// a namespace import resolves no export name either, and its module must not be evaluated.
				continue
			}
			if n.Default != "" {
				mr.Imports = append(mr.Imports, bytecode.ModuleImport{Source: n.Source, Import: "default", Local: n.Default, Pos: int32(n.DefaultPos), End: int32(n.DefaultEnd)})
			}
			if n.Namespace != "" {
				mr.Imports = append(mr.Imports, bytecode.ModuleImport{Source: n.Source, Import: "*", Local: n.Namespace})
			}
			for _, sp := range n.Named {
				mr.Imports = append(mr.Imports, bytecode.ModuleImport{Source: n.Source, Import: sp.Imported, Local: sp.Local, Pos: int32(sp.Pos), End: int32(sp.End)})
			}
		case *ast.ExportDecl:
			if n.Source != "" {
				request(n.Source, nil) // a re-export's own WithClause isn't threaded past the parser yet
				switch {
				case n.Star && n.StarAs != "": // export * as ns from "m"
					mr.IndirectExports = append(mr.IndirectExports, bytecode.ModuleReexport{Exported: n.StarAs, Source: n.Source, Import: "*"})
				case n.Star: // export * from "m"
					mr.StarExports = append(mr.StarExports, n.Source)
				default: // export { a, b as c } from "m"
					for _, sp := range n.Named {
						mr.IndirectExports = append(mr.IndirectExports, bytecode.ModuleReexport{Exported: sp.Exported, Source: n.Source, Import: sp.Local, Pos: int32(sp.Pos), End: int32(sp.End)})
					}
				}
				continue
			}
			switch {
			case n.Decl != nil:
				names := c.declaredNames(n.Decl)
				if n.IsDefault { // export default function f(){} / class — surfaces only as "default"
					if len(names) > 0 {
						mr.LocalExports = append(mr.LocalExports, bytecode.ModuleExport{Exported: "default", Local: names[0]})
					}
				} else {
					for _, name := range names {
						mr.LocalExports = append(mr.LocalExports, bytecode.ModuleExport{Exported: name, Local: name})
					}
				}
			case n.Default != nil: // export default <expr> → synthetic local *default*
				mr.LocalExports = append(mr.LocalExports, bytecode.ModuleExport{Exported: "default", Local: "*default*"})
			default: // export { a, b as c }
				for _, sp := range n.Named {
					// ParseModule step 10.a.ii: when the exported LOCAL name is an IMPORTED binding,
					// the entry is NOT a local export — it is a re-export of the very binding the
					// import names, recorded as an indirect ExportEntry carrying the import's
					// [[ModuleRequest]]/[[ImportName]] (~all~, spelled "*" here, for a namespace
					// import). That identity is observable: two `export *` sources that both do
					// `import {x} from "m"; export {x}` resolve to the SAME ResolvedBinding, so the
					// name is unambiguous — recording them as distinct local bindings makes
					// ResolveExport report ~ambiguous~ instead.
					if ie, isImported := imported[sp.Local]; isImported {
						mr.IndirectExports = append(mr.IndirectExports, bytecode.ModuleReexport{Exported: sp.Exported, Source: ie.Source, Import: ie.Import})
						continue
					}
					mr.LocalExports = append(mr.LocalExports, bytecode.ModuleExport{Exported: sp.Exported, Local: sp.Local})
				}
			}
		}
	}
	return mr
}

// importAttrs converts an ImportDecl's parsed WithClause into a bytecode.ImportAttrs bag (nil for none).
// Every caller of buildModuleRecord runs it only after CompileModule's c.run(p) has already succeeded —
// which means every ImportDecl statement was compiled, and validateImportAttrs (called from its
// compileStmt case) already rejected anything unsupported — so this is a plain, unchecked conversion.
func importAttrs(attrs []ast.ImportAttribute) bytecode.ImportAttrs {
	if len(attrs) == 0 {
		return nil
	}
	out := make(bytecode.ImportAttrs, len(attrs))
	for _, a := range attrs {
		out[a.Key] = a.Value
	}
	return out
}

// validateImportAttrs rejects a "type" attribute value this engine defines no synthetic-module meaning
// for — a SyntaxError at compile time, never a silently-ignored attribute that would let unrecognized
// content quietly get parsed as JavaScript. "json" / "text" / "bytes" are exactly the module types this
// engine implements (the json-modules / import-text / import-bytes proposals); a host resolver still
// decides what a recognized type actually PRODUCES (e.g. internal/test262's installImportResolver).
//
// A key OTHER than "type" is deliberately NOT rejected: which attribute keys a host recognizes
// (HostGetSupportedImportAttributes) is host-defined, not a language-level early error — ECMA-262's own
// conformance suite requires an arbitrary IdentifierName/StringLiteral key to be accepted right through
// to module resolution (test262 language/module-code/import-attributes/import-attribute-many.js and
// import-attribute-key-identifiername.js: both use nonsense keys like "test262_1"/"if" and expect NO
// SyntaxError from the key itself — only from an unrelated, deliberately-broken sibling import, later, at
// resolution). Rejecting an unknown key here would fire a wrong-phase SyntaxError before that.
func (c *compiler) validateImportAttrs(attrs []ast.ImportAttribute) {
	for _, a := range attrs {
		if a.Key != "type" {
			continue
		}
		switch a.Value {
		case "json", "text", "bytes":
		default:
			c.earlyError("import attribute type %q is not supported", a.Value)
		}
	}
}

// exportEntry records one of a module's exports. A LOCAL export (source=="") exposes the local
// binding `local` under the name `exported` (renamed exports and `export default` both surface here);
// the namespace trailer reads `local` by identifier. A RE-EXPORT (source!="") pulls from another
// module: a named re-export reads the source module's export `local` and exposes it as `exported`;
// `star` is a plain `export * from source` (copy all of source's exports except default); `starNs` is
// `export * as exported from source` (the whole source namespace under `exported`).
type exportEntry struct {
	exported string
	local    string
	source   string
	star     bool
	starNs   bool
}

// compiler holds the artifact under construction and the constant/string-pool dedup maps.
// funcs accumulates each compiled function's code and metadata in declaration order (<main>
// is index 0); layout concatenates them into the artifact's shared Code and FuncProto table
// once every function is compiled, so a FuncProto index (an OpMakeFunc operand) is stable
// even though entry offsets are only known at the end.
type compiler struct {
	// litProto maps a compiled function literal to its FuncProto index, and closureInfos a FuncProto to
	// what the closure splice needs to know about it (closuresplice.go).
	litProto     map[*ast.FuncLit]int
	closureInfos map[int]*closureInfo
	// inlineSrcs, propFuncs and globalFuncs are the general inliner's tables (inline.go): every compiled
	// FuncProto's source, the FuncProtos stored under each static property name, and the script-level
	// function declarations by name.
	inlineSrcs  map[int]*inlineSource
	propFuncs   map[string][]int
	globalFuncs map[string]int32

	// captureIdx numbers the program's nested functions for the capture pre-pass (capture.go).
	captureIdx *captureIndex

	art    *bytecode.Artifact
	consts map[value.Value]uint16
	strs   map[string]uint32
	// wide is set for a program with more constants than an operand reaches: every constant only
	// loaded into a register goes to the artifact's WideConstants, those of wideConsts.
	wide       bool
	wideConsts map[value.Value]uint32
	// nameOperands is how many of a wide program's static property names get an operand
	// (internPropNames).
	nameOperands int
	funcs        []funcEntry
	// rowsFree are the position and hole tables of finished functions, emptied for the next ones to fill
	// (encodeRows).
	rowsFree [][]bytecode.PosEntry
	// classCounter assigns each class declaration a unique id, used to mangle its private names so
	// two classes' `#x` never collide. privScopes is the stack of enclosing classes' private scopes
	// (each maps a private name to its mangled name-constant index); a `#x` reference resolves
	// outward through it. Private names are lexically scoped to the class body.
	classCounter int
	privScopes   []map[string]privBinding
	// nextAsyncGen / nextSuspendable / nextGenerator flag the very next compileFunc's body
	// (compileGenerator/Async/AsyncGen set them; compileFunc stamps them onto the fresh funcCompiler and
	// clears them, so nested functions are unaffected). asyncGen gates `yield*`; generator gates the
	// for-of fast path.
	nextAsyncGen    bool
	nextSuspendable bool
	nextGenerator   bool
	nextIsArrow     bool // the next compileFunc's body is an arrow (lexical `this` — see thisBinding)
	nextNoPrototype bool // the next compileFunc is a concise method/getter/setter → no own `.prototype`
	// nextSuperPropOK / nextSuperCallOK set the next compileFunc's static `super` context: a method /
	// accessor / constructor sets nextSuperPropOK (super.x legal); a derived constructor also sets
	// nextSuperCallOK (super(...) legal). Consumed (and cleared) in compileFunc; arrows ignore them and
	// inherit from the enclosing function instead.
	nextSuperPropOK bool
	nextSuperCallOK bool
	// nextFieldInits marks the next compileFunc as a base class constructor whose class has instance
	// elements: its body runs them first (fieldInitsInBody). Consumed in compileFunc.
	nextFieldInits bool
	// nextArgsForbidden marks the next compileFunc as a class field initializer (or static block): an
	// `arguments` reference in a direct eval there is an early SyntaxError. Consumed in compileFunc;
	// arrows inherit it from the enclosing function (arguments is lexical), ordinary functions clear it.
	nextArgsForbidden bool
	nextSelfName      string // the next compileFunc is a named function expression that self-binds this name
	nextSource        string // the next compileFunc's [[SourceText]] (Function.prototype.toString)
	// nextCtor is the next compileFunc's ast.ClassExpr CtorPos and CtorEnd, when it is a derived class's
	// explicit constructor (funcCompiler.ctorPos).
	nextCtor [2]ast.Pos
	// nextEntry is the next compileFunc's V8 start_position, where a throw before any instruction
	// with a position of its own points.
	nextEntry ast.Pos
	// unitLink is the unit the code compiling now is in (bytecode.FuncProto.UnitUp), or the one around
	// unitSplice, a spliced body's when it is in one (unitUp).
	unitLink   int32
	unitSplice *splicedUnit
	// strict is the lexically-enclosing strict mode while compiling: set for the program / a function
	// body when it (or an outer scope) has a "use strict" directive, so a nested function inherits it.
	strict bool
	// module is set by CompileModule: it enables `export`/`import` declarations and makes <main>
	// return the namespace object built from exports (in declaration order, deduped by exported name).
	module         bool
	importsHoisted bool // module <main> imports compiled at the prologue (before fn hoisting); body skips ImportDecl
	exports        []exportEntry
	// hoistState records, per top-level function declaration, what hoistModuleFuncsEarly already did with
	// it — set only while compiling a module's prologue (see the doc above compileProgram's imports
	// block), nil otherwise (so hoistFuncDecls's ordinary compile-and-emit runs unmodified everywhere
	// else). Cleared after the main hoistFuncDecls pass completes.
	hoistState map[*ast.FuncDecl]hoistedFunc
	// curFC is the function currently being compiled, so a nested function's funcCompiler links to it as
	// parent (resolveVar walks the chain to capture free variables).
	curFC *funcCompiler
	// envRoles is the direct-eval Environment Record role per function node (EnvResolved/EnvExpose),
	// computed once up front (computeEnvRoles); absent = EnvNone. nextEnvRole threads the role of the
	// very next compileFunc onto its funcCompiler (set at each function compile site from envRoles), the
	// same one-shot pattern as nextIsArrow/nextSelfName.
	envRoles    map[any]uint8
	nextEnvRole uint8
	// evalEnv marks a direct-eval compilation (CompileEvalEnv): the <main> is EnvResolved, so its name
	// reads/writes route through the caller's Environment Record chain instead of the global object.
	// evalStrict is the caller's strictness (a direct eval in strict code is strict regardless of its own
	// directive) — it seeds c.strict so the eval body compiles strict.
	evalEnv    bool
	evalStrict bool
	// evalSuperPropOK / evalSuperCallOK / evalNewTargetOK are the calling function's static `super` /
	// `new.target` context: a direct eval's top-level (or nested-arrow) `super.x` / `super(...)` /
	// `new.target` is a SyntaxError unless the matching flag is set (see CompileEvalEnv / evalLexicalUse).
	// All false for the indirect/global eval path (no enclosing function context).
	evalSuperPropOK bool
	evalSuperCallOK bool
	evalNewTargetOK bool
	// evalArgsForbidden is set when the calling function is a class field initializer (no `arguments`
	// binding): an `arguments` reference in the eval's governed region is then an early SyntaxError.
	evalArgsForbidden bool
	// evalCode marks INDIRECT (global) eval-code compilation (CompileEvalCode): its top-level let/const/
	// class are eval-scoped — a fresh declarative env per invocation (PerformEval 17.a) — so they compile
	// as LOCALS of the eval <main> rather than global-lexical-record bindings. A Script ($262.evalScript)
	// and the main program keep their top-level lexicals on the global lexical record.
	evalCode bool
}

// hasUseStrict reports whether a function/program body opens with a "use strict" directive prologue —
// a run of string-literal expression statements, one of which is exactly "use strict".
func hasUseStrict(body []ast.Stmt) bool {
	for _, st := range body {
		es, ok := st.(*ast.ExprStmt)
		if !ok {
			return false
		}
		lit, ok := es.X.(*ast.StringLit)
		if !ok {
			return false
		}
		// A Use Strict Directive is the EXACT source text `use strict` (no escapes / line continuations),
		// so match the RAW characters, not the decoded value — `'use strict'` is not a directive.
		if lit.Raw == "use strict" {
			return true
		}
	}
	return false
}

// privBinding is a class private name's resolution: its mangled name-constant index, and whether it
// is a method (resolved by a prototype-chain walk) versus a field (an own per-instance slot).
type privBinding struct {
	key     uint16
	method  bool
	mangled string // the unforgeable mangled key string (so a direct eval can resolve the same #name)
}

// funcEntry is one compiled function awaiting final layout: its body bytes plus the metadata
// that becomes its FuncProto (entry offset is assigned in layout).
type funcEntry struct {
	name              string
	numParams         uint16
	argCount          uint16 // spec `.length`: leading params before the first default/rest
	numRegs           uint16
	code              []byte
	usesArguments     bool
	argumentsReg      uint16
	argsLenOnly       bool                       // every `arguments` reference is `arguments.length`: the slot holds the count
	fastForOf         []bytecode.FastForOfRegion // for-of fast-path throw-close regions (FuncProto.FastForOf)
	mappedArgs        bool                       // sloppy simple-param fn referencing `arguments` → mapped (arguments[i] aliases param i)
	simpleParams      bool                       // no default / rest / destructuring parameter — CreateUnmappedArgumentsObject when false
	mappedParamSlots  []uint16                   // register slot per formal position (ArgUnmapped = shadowed dup), for the mapped boxing
	usesSuper         bool                       // body references super → gets the funcObj + new.target frame slots
	usesNewTarget     bool                       // body references new.target → gets the new.target frame slot
	derivedCtor       bool                       // the constructor of an `extends` class → `this` is created by super() (set by compileClass)
	classCtor         bool                       // any class constructor (base or derived) → [[Call]] without `new` throws TypeError
	memberInit        uint8                      // a class's member initializer (→ FuncProto.MemberInit)
	derivedThisBoxReg uint16                     // 1 + the `this`-box register in a derived ctor that exposes `this` to arrows (→ FuncProto.DerivedThisBoxReg)
	fieldInit         uint32                     // 1 + the FuncProto index of a derived class's instance-field-init function (0 = none; set by compileClass)
	fieldInitsInBody  bool                       // a base class constructor whose body runs the field-init closure first (→ FuncProto.FieldInitsInBody)
	hasRest           bool                       // a rest parameter → caller fills restReg with the tail-args array
	restReg           uint16
	isGenerator       bool                   // a `function*` → calling it builds a generator object (set by the caller)
	isAsync           bool                   // an `async function` → calling it returns a Promise and drives the frame (set by the caller)
	noPrototype       bool                   // an arrow / concise method / getter / setter → no own `.prototype` (→ FuncProto.NoPrototype)
	strict            bool                   // compiled in strict mode (a "use strict" directive here or in an enclosing scope)
	upvals            []bytecode.UpvalSource // this function's captured free variables (→ FuncProto.Upvalues)
	selfName          string                 // a named function expression's own name, self-bound at entry (→ FuncProto.SelfName)
	unitUp            int32                  // the unit it compiled in (→ FuncProto.UnitUp)
	source            string                 // the function's exact source text (→ FuncProto.SourceText)
	startPos          ast.Pos                // V8's start_position (→ FuncProto.StartPos)
	envRole           uint8                  // direct-eval Environment Record participation (→ FuncProto.EnvRole)
	envShapeIdx       uint32                 // index into Artifact.EnvShapes for this function's top scope (env-mode only)
	superPropOK       bool                   // static super context: super.x legal in a direct eval here (→ FuncProto.SuperPropOK)
	superCallOK       bool                   // static super context: super(...) legal in a direct eval here (→ FuncProto.SuperCallOK)
	newTargetOK       bool                   // static context: new.target legal in a direct eval here (→ FuncProto.NewTargetOK)
	argsForbidden     bool                   // this is a field initializer: `arguments` in a direct eval here is a SyntaxError (→ FuncProto.ArgumentsForbidden)
	privateNames      []bytecode.PrivateName // enclosing class private env an eval-owner here sees (→ FuncProto.PrivateNames)
	positions         []byte                 // pc→source-position side table, encoded (→ FuncProto.Positions)
	holes             []byte                 // the names dead-zone checks report, encoded (→ FuncProto.HoleNames)
	evals             []byte                 // the positions of direct evals' source checks, encoded (→ FuncRare.EvalPositions)
	thisUpval         uint16                 // 1 + the upvalue an arrow's super references read `this` from (→ FuncRare.ThisUpval)
	capturedParams    []uint16               // formal positions a nested function or class names (→ FuncRare.CapturedParams)
	inlines           []bytecode.InlineRun   // calls inlined, for stack traces (→ FuncProto.Inlines)
	topLevelEval      bool                   // program <main> directly owns a top-level eval (→ FuncProto.TopLevelEval)
	bodyVarShapeIdx   uint32                 // split-param env-mode fn: the body var environment shape (→ FuncProto.BodyVarShapeIdx)
}

// bailout carries an ErrUnsupported error up through the recursive walk via panic/recover, so
// the deep emission code can refuse a node without threading an error return everywhere.
type bailout struct{ err error }

// errNarrowFull is the bailout of a program with more constants than an operand reaches.
var errNarrowFull = fmt.Errorf("%w: too many constants", ErrUnsupported)

// bail aborts compilation with an ErrUnsupported error describing the unhandled construct.
func (c *compiler) bail(format string, args ...any) {
	panic(bailout{err: fmt.Errorf("%w: %s", ErrUnsupported, fmt.Sprintf(format, args...))})
}

// earlyError aborts compilation with an ErrEarlySyntax error: a genuine spec Early Error (reported as
// a SyntaxError before evaluation), not a coverage gap. Use it only where the rejection is correct per
// the static semantics — the runner credits negative:parse tests that fail this way.
func (c *compiler) earlyError(format string, args ...any) {
	c.earlyErrorAt(0, 0, fmt.Sprintf(format, args...))
}

// earlyErrorAt is the early error msg, which V8 reports from pos to end.
func (c *compiler) earlyErrorAt(pos, end ast.Pos, msg string) {
	panic(bailout{err: &EarlyError{Msg: msg, Name: c.art.SourceName, Source: c.art.Source, Pos: pos, End: end}})
}

// run drives compileProgram, converting a bailout panic into a returned error.
func (c *compiler) run(p *ast.Program) (err error) {
	defer func() {
		if r := recover(); r != nil {
			if b, ok := r.(bailout); ok {
				err = b.err
				return
			}
			panic(r)
		}
	}()
	c.envRoles = computeEnvRoles(p, c.evalEnv) // direct-eval: which functions participate in the env-record chain
	c.captureIdx = newCaptureIndex(p)
	// Reserve the functions the index counted, so a large program's table is not grown by appends,
	// each a copy of all of it.
	c.funcs = make([]funcEntry, 0, 1+int(c.captureIdx.funcs)+int(c.captureIdx.funcs)/8)
	if p.Source != nil {
		c.art.SourceName, c.art.Source = p.Source.Name, p.Source.Text // what FuncProto.Positions index
		c.art.SourceURL, c.art.SourceMappingURL = p.Source.SourceURL, p.Source.SourceMappingURL
		s := p.Source.Parse
		c.art.Parse = bytecode.ParseSpec{Kind: uint8(s.Kind), StrictEval: s.StrictEval, Without: uint8(s.Without), Eager: s.Eager,
			Params: s.Params, Extensions: int32(s.Extensions)}
	}
	if c.wide {
		c.internTypeNames()
		c.internPropNames(p)
	}
	c.compileProgram(p)
	return nil
}

// constIndex interns v into the shared constant pool and returns its index, deduplicating.
func (c *compiler) constIndex(v value.Value) uint16 {
	if i, ok := c.consts[v]; ok {
		return i
	}
	if len(c.art.Constants) >= maxOperand {
		panic(bailout{err: errNarrowFull})
	}
	i := uint16(len(c.art.Constants))
	c.art.Constants = append(c.art.Constants, v)
	c.consts[v] = i
	return i
}

// internTypeNames interns every `typeof` result string into the constant/string pools
// (as StringConst markers), so a type-specialized lowering can resolve `typeof x` to a
// constant name by looking it up. Idempotent — the pools dedup.
func (c *compiler) internTypeNames() {
	for _, name := range value.TypeNames() {
		c.constIndex(value.StringConst(uint32(c.stringIndex(name))))
	}
}

// pushPrivScope assigns the class a unique id and builds its private-name scope: each declared
// private member (`#name`) maps to a mangled name constant (id-prefixed and NUL-delimited, so no
// source property name can equal it — the practical unforgeability of private keys). The scope is
// pushed for the duration of the class body so `#x` references inside members resolve, searching
// outward for a nested class. Two classes' `#x` get distinct ids and never collide.
//
// After the name, the mangled form carries what a TypeError about the member says: its kind (f for a
// field, m for an instance method or accessor, s for a static one) and the class's own name.
func (c *compiler) pushPrivScope(ce *ast.ClassExpr) {
	id := c.classCounter
	c.classCounter++
	scope := map[string]privBinding{}
	class := ce.Name
	if class == "" {
		class = "anonymous"
	}
	add := func(name string, method bool, kind byte) {
		if _, dup := scope[name]; !dup {
			mangled := fmt.Sprintf("\x00#%d\x00%s\x00%c\x00%s", id, name, kind, class)
			scope[name] = privBinding{key: c.propNameConst(mangled), method: method, mangled: mangled}
		}
	}
	for _, m := range ce.Methods {
		if m.Private {
			kind := byte('m')
			if m.Static {
				kind = 's'
			}
			add(m.Name, true, kind)
		}
	}
	for _, f := range ce.Fields {
		if f.Private {
			add(f.Name, false, 'f')
		}
	}
	c.privScopes = append(c.privScopes, scope)
}

func (c *compiler) popPrivScope() { c.privScopes = c.privScopes[:len(c.privScopes)-1] }

// visiblePrivateNames flattens the enclosing class private scopes (outer first, an inner class's #name
// overriding) into the list a direct eval carries so it can resolve `this.#x`. Sorted by source name
// for a stable artifact (and a stable direct-eval cache key). nil when not inside a class.
func (c *compiler) visiblePrivateNames() []bytecode.PrivateName {
	if len(c.privScopes) == 0 {
		return nil
	}
	seen := map[string]bytecode.PrivateName{}
	for _, scope := range c.privScopes { // outer → inner; an inner declaration overrides
		for name, b := range scope {
			seen[name] = bytecode.PrivateName{Source: name, Mangled: b.mangled, Method: b.method}
		}
	}
	out := make([]bytecode.PrivateName, 0, len(seen))
	for _, pn := range seen {
		out = append(out, pn)
	}
	slices.SortFunc(out, func(a, b bytecode.PrivateName) int { return strings.Compare(a.Source, b.Source) })
	return out
}

// privKey resolves a private name (given without the `#`) to its mangled name-constant index and
// whether it names a method, searching the enclosing class private scopes outward. Bails if not in
// scope (the parser already rejects an undeclared private reference, so this is a guard).
func (c *compiler) privKey(name string) (uint16, bool) {
	for i := len(c.privScopes) - 1; i >= 0; i-- {
		if b, ok := c.privScopes[i][name]; ok {
			return b.key, b.method
		}
	}
	c.bail("private name #%s not in scope", name)
	return 0, false
}

// privKeyLocal is the synthetic local that holds a private name's per-evaluation key — a boxed local
// of the class's enclosing function (minted by OpFreshPrivateKey at class definition), captured as an
// upvalue by the class's members and any nested function. The NUL-delimited form can't collide with
// source identifiers; nearest-binding resolution matches private-scope shadowing (an inner class
// declaring the same #x registers a nearer key local). compileClass removes the entry after the class.
func privKeyLocal(name string) string { return "\x00#k\x00" + name }

// fieldKeyLocal names the synthetic enclosing-scope local that holds the i-th class field's computed
// key, evaluated once at class definition and captured by the field-init / static-init closure (see
// PrecomputedKey). The \x00 prefix keeps it unforgeable — no source identifier can collide.
func fieldKeyLocal(i int) string { return fmt.Sprintf("\x00fk\x00%d", i) }

// fieldInitLocal is the synthetic boxed local holding a base class's field-init closure, which its
// constructor's body calls first (FieldInitsInBody).
const fieldInitLocal = "\x00fi"

// privMethodValLocal names the synthetic enclosing-scope local holding a class instance private
// method's shared value — half "m" for a data method, "g"/"s" for an accessor's getter/setter. The
// value is captured once at class definition and read by the field-init closure, which installs the
// per-instance private element during InitializeInstanceElements (PrivateMethodInstall).
func privMethodValLocal(name, half string) string { return "\x00mv\x00" + half + "\x00" + name }

// classPrivateNames returns the class's distinct private member names (a get/set pair shares one key),
// in declaration order — methods then fields, matching pushPrivScope.
func classPrivateNames(ce *ast.ClassExpr) []string {
	var names []string
	seen := map[string]bool{}
	add := func(n string) {
		if !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	for _, m := range ce.Methods {
		if m.Private {
			add(m.Name)
		}
	}
	for _, f := range ce.Fields {
		if f.Private {
			add(f.Name)
		}
	}
	return names
}

// loadPrivKey emits code putting the per-evaluation key for private name `name` into register dst, for
// the register-key private ops (OpGetPrivate / OpAddPrivate / …). It reads the class's per-evaluation
// key local (privKeyLocal) — a boxed local in the defining function, an upvalue in a member / nested
// function. Two evaluations of one class expression hold distinct fresh keys, so their private
// elements are distinct (the brand check then distinguishes them).
func (fc *funcCompiler) loadPrivKey(dst uint16, name string) {
	ref := fc.resolveVar(privKeyLocal(name))
	switch ref.kind {
	case varBoxed:
		fc.e.Emit(bytecode.OpGetBox, dst, ref.idx, 0)
	case varUpval:
		fc.e.Emit(bytecode.OpGetUpval, dst, ref.idx, 0)
	case varLocal: // not expected (key locals are always boxed for capture), but handle defensively
		fc.e.Emit(bytecode.OpMov, dst, ref.idx, 0)
	default:
		// Not a local/upvalue here. In a direct-eval unit the per-evaluation key was published into the
		// caller's Environment Record (OpEnvDefine at class definition); resolve it through the env chain.
		if fc.envRole == bytecode.EnvResolved {
			fc.e.Emit(bytecode.OpGetEnvName, dst, fc.c.propNameConst(privKeyLocal(name)), 0)
		} else {
			fc.c.bail("private name #%s key not in scope", name)
		}
	}
}

// loadCaptured reads synthetic local `name` (a boxed enclosing-scope local — e.g. an instance private
// method's captured value) into register dst. Inside the field-init closure it is an upvalue; in the
// defining function itself it is a boxed local.
func (fc *funcCompiler) loadCaptured(dst uint16, name string) {
	ref := fc.resolveVar(name)
	switch ref.kind {
	case varUpval:
		fc.e.Emit(bytecode.OpGetUpval, dst, ref.idx, 0)
	case varBoxed:
		fc.e.Emit(bytecode.OpGetBox, dst, ref.idx, 0)
	case varLocal:
		fc.e.Emit(bytecode.OpMov, dst, ref.idx, 0)
	default:
		fc.c.bail("captured local %q not in scope", name)
	}
}

// wideFrom is how many constants a program has before those only loaded into a register go to
// WideConstants, leaving the rest of the pool to those operands name.
const wideFrom = 0x8000

// loadConst loads constant v into register dst.
func (fc *funcCompiler) loadConst(dst uint16, v value.Value) {
	c := fc.c
	i, ok := c.consts[v]
	if !ok && !c.wide && len(c.art.Constants) < wideFrom {
		i, ok = c.constIndex(v), true
	}
	if ok {
		fc.e.Emit(bytecode.OpLoadConst, dst, i, 0)
		return
	}
	k, ok := c.wideConsts[v]
	if !ok {
		if c.wideConsts == nil {
			c.wideConsts = map[value.Value]uint32{}
		}
		k = uint32(len(c.art.WideConstants))
		c.art.WideConstants = append(c.art.WideConstants, v)
		c.wideConsts[v] = k
	}
	fc.e.Emit(bytecode.OpLoadWideConst, dst, uint16(k), uint16(k>>16))
}

// loadName loads property name name into register dst, as a string.
func (fc *funcCompiler) loadName(dst uint16, name string) {
	fc.loadConst(dst, value.StringConst(fc.c.stringIndex(name)))
}

// propNameConst interns a property name as a string constant (a StringConst in the
// constant pool, exactly like a string literal) and returns its constant-pool index. A
// property name rides the constant pool — not just the raw string pool — so the runtime
// resolves it to a live heap-string ref through the same load-time interning string
// literals use. That is what lets a native property access materialize the name's ref with
// OpStrConst for an OpStrEq content compare; the VM reads the same resolved ref.
func (c *compiler) propNameConst(name string) uint16 {
	return c.constIndex(value.StringConst(uint32(c.stringIndex(name))))
}

// stringIndex interns s into the shared string pool and returns its index, deduplicating.
// String literals can't be heap refs at compile time, so the bytes live in the pool and a
// value.StringConst placeholder (interned into Constants) carries this index until load.
func (c *compiler) stringIndex(s string) uint32 {
	if i, ok := c.strs[s]; ok {
		return i
	}
	if len(c.art.Strings) >= math.MaxUint32 {
		c.bail("too many strings")
	}
	i := uint32(len(c.art.Strings))
	c.art.Strings = append(c.art.Strings, s)
	c.strs[s] = i
	if typedArrayCtorNames[s] {
		c.art.MentionsTypedArrays = true
	}
	return i
}

// typeName is the Strings-pool index of type name s for an operand. A program whose type names
// came past the strings an operand reaches compiles again wide, with them first.
func (c *compiler) typeName(s string) uint16 {
	i := c.stringIndex(s)
	if i > maxOperand {
		panic(bailout{err: errNarrowFull})
	}
	return uint16(i)
}

// typedArrayCtorNames are the names whose mention sets Artifact.MentionsTypedArrays.
// A name heuristic -- a program handed typed arrays only by a host API never names one and
// loses the lowered typed-array read (speed, not correctness); per-site type feedback is the upgrade.
var typedArrayCtorNames = map[string]bool{
	"Int8Array": true, "Uint8Array": true, "Uint8ClampedArray": true, "Int16Array": true, "Uint16Array": true,
	"Int32Array": true, "Uint32Array": true, "Float16Array": true, "Float32Array": true, "Float64Array": true,
	"BigInt64Array": true, "BigUint64Array": true, "ArrayBuffer": true, "SharedArrayBuffer": true, "DataView": true,
}

// bigIntIndex interns a BigInt literal's decimal string into the BigInts pool, returning its index.
// A value.BigIntConst placeholder carries this index until the loader materializes a TagBigInt cell.
func (c *compiler) bigIntIndex(decimal string) uint32 {
	if len(c.art.BigInts) >= maxOperand {
		c.bail("too many BigInt literals")
	}
	i := uint32(len(c.art.BigInts))
	c.art.BigInts = append(c.art.BigInts, decimal)
	return i
}

// compileProgram emits the single "<main>" function. The program is a statement list run
// for its side effects; "<main>"'s return value is the program's completion value — the
// value of the last top-level expression statement (or undefined when there is none), which
// is the JS Script-completion semantics eval observes. var/if/throw/block statements run for
// effect and do not change the completion value.
func (c *compiler) compileProgram(p *ast.Program) {
	c.funcs = append(c.funcs, funcEntry{})                      // reserve <main> as function 0 (filled at the end)
	c.strict = c.module || c.evalStrict || hasUseStrict(p.Body) // modules always strict; eval inherits caller strictness; a script opts in
	// Early error for `super` / `new.target` in the program's own scope (or a nested arrow, which inherits
	// it): there is no such context at the top of a script / module / indirect eval (all flags false),
	// while a DIRECT eval carries its calling function's context (evalSuper* / evalNewTargetOK). A method's
	// eval may use super.x but not super(); a plain function's eval may use new.target but no super; a
	// global eval may use none. (super/new.target inside a nested method/class in the source is not in this
	// governed region — lexicalUse does not descend into one.)
	c.lexicalUseErrors(p.Body)
	fc := &funcCompiler{c: c, locals: map[string]uint16{}, captured: map[uint16]bool{}, tdzInit: map[uint16]bool{}, strict: c.strict, cptnReg: -1}
	if c.evalEnv {
		fc.envRole = bytecode.EnvResolved // a direct-eval unit resolves names through the caller's env chain
		// A direct eval's <main> INHERITS the calling function's static super / new.target / arguments
		// context — it is not a function of its own, it runs in the caller's. The early-error check above
		// already consults the c.eval* copies; recording them on the funcCompiler is what puts them on the
		// emitted FuncProto, which is where a NESTED direct eval (`eval("eval('super.m()')")`) reads its
		// own context from. Without them the inner eval compiled as if it had no super / new.target
		// binding at all and rejected legal source as a SyntaxError.
		fc.superPropOK, fc.superCallOK = c.evalSuperPropOK, c.evalSuperCallOK
		fc.newTargetOK, fc.argsForbidden = c.evalNewTargetOK, c.evalArgsForbidden
	} else if c.module {
		fc.envRole = bytecode.EnvExpose // a module publishes its top-level bindings to a Module Environment Record
		fc.moduleMain = true            // …and that record is what a top-level direct eval resolves through
	}
	// A non-module program that directly owns a top-level `eval(...)`: a STRICT such program emits
	// OpDirectEval for it (so the eval inherits the program's strictness via the GlobalEnv frame slots).
	// topLevelEval gives <main> a top-level lexEnv (rooted at the Global Env Record). Needed when the
	// program owns a top-level eval OR hosts a `with` whose body has a nested function (computeEnvRoles
	// signals the latter via roles[nil]=EnvExpose) — the with pushes an object Env Record onto this lexEnv
	// so a nested function created inside resolves bare names through the with object.
	fc.topLevelEval = !c.module && !c.evalEnv && (scopeHasDirectEval(p.Body, nil) || c.envRoles[nil] == bytecode.EnvExpose)
	// A MODULE <main> that directly owns a top-level eval needs the same BOXING that topLevelEval buys a
	// script's — OpPushBlockEnv aliases each block lexical's BOX into the Declarative Environment Record
	// the eval resolves through, and an unboxed register cannot be shared — but NOT FuncProto.TopLevelEval
	// itself, whose installGlobalEnv would overwrite the frame's Module Environment Record with the global
	// one. Confined to modules that really own an eval: an eval-free module keeps the capture-filtered
	// boxing, and its bytecode, exactly as before.
	moduleTopEval := fc.moduleMain && scopeHasDirectEval(p.Body, nil)
	c.curFC = fc // nested functions link to <main> as parent (script vars are globals, so they resolve to globals)
	// Top-level await: a module whose body awaits (an await expression, `for await`, or `await using`)
	// compiles its <main> as an async function — the body can suspend (OpYield) and module evaluation
	// returns a promise (vm.Run drives it; see runAsyncMain). The OpGenStart below marks the suspendable
	// body's entry after the declaration-instantiation prologue.
	tla := c.module && hasTopLevelAwait(p.Body)
	fc.suspendable = tla
	// A module that REQUESTS dependencies parks at OpGenStart too, even without a top-level await of its
	// own: its post-prologue dep-await loop (OpModuleDepPending + a conditional OpYield) may have to
	// suspend on a dependency still parked past ITS top-level await. fc.suspendable deliberately stays
	// = tla — the loop's OpYield is hand-emitted, top-level and outside any try, so none of the
	// suspendable-only codegen (the for-of slow desugar, async IteratorClose) is needed, and a request-only
	// module's BODY compiles byte-identically to before. The predicate must equal the VM's
	// suspendableModuleMain (import.go) — both reduce to "ModuleRecord.Requested is non-empty", which
	// buildModuleRecord derives from exactly these two declaration forms.
	hasRequests := false
	for _, st := range p.Body {
		switch n := st.(type) {
		case *ast.ImportDecl:
			hasRequests = true
		case *ast.ExportDecl:
			if n.Source != "" {
				hasRequests = true
			}
		}
	}
	suspendMain := c.module && (hasRequests || tla)

	// Hoist: every declared name gets a register slot in [0, tempBase) before any code is
	// emitted, so temporaries (and the completion value) live above them and a forward
	// reference to a yet-undeclared var resolves to its slot. Declarations are
	// function-scoped here — block scoping and TDZ are a later refinement.
	// script: top-level var/function decls are globals; a module — and a STRICT indirect eval (its own
	// variable environment) — isolate them as <main> locals so they do not leak to the global object.
	funcsGlobal := !c.module && !(c.evalCode && c.strict)
	c.collectDecls(p.Body, fc, funcsGlobal, false, false)
	c.planAnnexB(fc, p.Body, funcsGlobal) // Annex-B B.3.2 vars for sloppy block-level functions
	// A top-level arrow captures the program's `this` (globalThis for a script, undefined for a module)
	// lexically — like compileFunc, expose it via a synthetic boxed thisBinding local the arrow reads as
	// an upvalue. Reserved as a function-scope local (before reserveBlockLex) so it is boxed below.
	usesThisBinding := bodyContainsArrow(p.Body)
	var thisReg uint16
	if usesThisBinding {
		thisReg = fc.tempBase
		fc.locals[thisBinding] = thisReg
		fc.tempBase++
	}
	// A direct eval's <main> does the same for new.target: it is lexical, the eval shares the calling
	// function's binding (runDirectEval seeds the frame slot with it), and an arrow in the eval source
	// captures that — not its own activation's, which is undefined for a plain call. Only ever reserved
	// for an eval unit (fc.newTargetOK is the caller's context; a script/module top level has no
	// new.target at all), so an ordinary program compiles byte-identically.
	_, _, ntUsedInEval, _ := evalLexicalUse(p.Body)
	usesNewTargetBinding := fc.newTargetOK && ntUsedInEval && bodyContainsArrow(p.Body)
	var ntReg uint16
	if usesNewTargetBinding {
		ntReg = fc.tempBase
		fc.locals[newTargetBinding] = ntReg
		fc.tempBase++
	}
	// Reserve the completion-value register as a function-scope local (below the block-lexical / temp
	// region, so it survives the per-statement temp churn). Tracked for a script / eval `<main>` whose
	// completion is observable; a module returns its namespace, and the top-level `using` path runs its
	// body in a disposal scope without completion tracking (a deferred edge).
	if !c.module && !hasTopLevelUsing(p.Body) && topLevelNeedsCptn(p.Body) {
		fc.cptnReg = int(fc.tempBase)
		fc.tempBase++
	}

	// Box block lexicals when the program owns a top-level eval, so OpPushBlockEnv can alias each block
	// binding's box into the Environment Record the eval resolves through (an unboxed value can't be
	// shared) — capturedNames stays nil (box-all) then. Otherwise the capture pre-pass filters script
	// block lexicals like any function's (script vars live on the global object, not in the frame).
	progNested, progCapNames := c.nestedCaptureNames(nil, p.Body)
	// IIFE splice at script scope (splicelocal.go v2.2): mark directly-invoked `(function(){…})()` in the
	// program body so the outer frame is erased (the body inlines into <main>). Restricted to a PLAIN script
	// — a module or eval code isolates its top-level bindings as boxed <main> locals aliased into a namespace
	// / Environment Record (buildEnvAndPublish / evalLexShape), and a top-level-eval owner box-alls; splicing
	// an IIFE whose free vars resolve through those boxes is a soundness surface v2.2 does not take on.
	// markSpliceLocals itself marks only IIFEs at script scope (a NAMED `var c = fn` is a global there —
	// escape-unsound — so it stays gated inside markSpliceLocals); env-mode / with / eval bail there too. When
	// any IIFE is marked, rerun the capture pass with the marked subtrees hidden (the compounding unbox),
	// exactly as compileFunc does.
	if !c.module && !c.evalCode && !fc.topLevelEval {
		if marked := fc.markSpliceLocals(p.Body, nil, progCapNames); len(marked) > 0 {
			progNested, progCapNames = c.nestedCaptureNamesSkip(nil, p.Body, marked)
		}
	}
	if !fc.topLevelEval && !moduleTopEval {
		fc.capturedNames = progCapNames
	}
	fc.reserveBlockLex(progNested || fc.topLevelEval || moduleTopEval)
	fc.top = fc.tempBase
	fc.maxReg = fc.tempBase

	// Every hoisted (function-scope) local starts as undefined (a freshly pushed frame is zeroed,
	// which reads as Number(0), not undefined). Block-lexical slots in [blockLexBase, tempBase) are
	// initialized at block entry (compileBlock), not here. A lexical function-scope local — eval code's
	// eval-scoped top-level let/const — instead starts as the TDZ sentinel (read-before-init throws).
	lexSlot := make([]bool, fc.blockLexBase)
	for name, slot := range fc.locals {
		if slot < fc.blockLexBase && fc.lexical[name] {
			lexSlot[slot] = true
		}
	}
	for i := uint16(0); i < fc.blockLexBase; i++ {
		if (usesThisBinding && i == thisReg) || (usesNewTargetBinding && i == ntReg) {
			continue // filled from OpLoadThis / OpLoadNewTarget below
		}
		if lexSlot[i] {
			fc.e.Emit(bytecode.OpLoadTDZ, i, 0, 0)
		} else {
			fc.e.Emit(bytecode.OpLoadUndef, i, 0, 0)
		}
	}
	if usesThisBinding {
		fc.e.Emit(bytecode.OpLoadThis, thisReg, 0, 0) // the program's `this` for nested arrows to capture
		fc.captured[thisReg] = true
		fc.e.Emit(bytecode.OpBoxLocal, thisReg, 0, 0) // box it so the arrow's upvalue references the box
	}
	if usesNewTargetBinding {
		fc.e.Emit(bytecode.OpLoadNewTarget, ntReg, 0, 0) // the eval's (= the caller's) new.target, for its arrows
		fc.captured[ntReg] = true
		fc.e.Emit(bytecode.OpBoxLocal, ntReg, 0, 0)
	}
	// Indirect eval code keeps its top-level let/const/class, and in strict code its var and function
	// names too, as <main> locals rather than globals. One a nested function captures is boxed here, as
	// compileFunc's prologue boxes a function's captured locals; the box keeps the TDZ sentinel.
	if c.evalCode && progNested {
		for _, b := range fc.funcScopeBindings() {
			if !fc.captured[b.slot] && fc.nameBoxed(b.name) {
				fc.captured[b.slot] = true
				fc.e.Emit(bytecode.OpBoxLocal, b.slot, 0, 0)
			}
		}
	}

	// A direct eval's top-level let/const/class are eval-scoped lexicals (boxed function-scope locals here).
	// Box them and publish them into the eval's lexical Environment Record (a fresh declarative env the VM
	// allocates per invocation as the eval frame's lexEnv) so a NESTED function in the eval resolves them
	// through the env chain — a flat upvalue can't see a per-invocation eval scope. Their var/function
	// siblings stay in the variable environment (caller/global), so the declarative env is var-transparent.
	var evalLexShapeIdx uint32
	if c.evalEnv {
		bs := fc.funcScopeBindings()
		for _, b := range bs {
			if !fc.captured[b.slot] {
				fc.captured[b.slot] = true
				fc.e.Emit(bytecode.OpBoxLocal, b.slot, 0, 0)
			}
		}
		if len(bs) > 0 {
			evalLexShapeIdx = fc.buildEvalLexEnvAndPublish()
		}
	}
	// A module isolates its top-level bindings as <main> locals (collectDecls funcsGlobal=!c.module).
	// Box them so a nested module function captures the live box as an upvalue (a let/const/class read
	// before its initializer runs hits the TDZ sentinel → ReferenceError; a var reads undefined). The
	// box is also the carrier the live namespace + cross-module live imports alias: buildEnvAndPublish
	// builds a Module Environment Record over these boxes (OpEnvPublish at the prologue end), stored on
	// module.envRef, so the namespace builder and a circular re-entry read each binding's live box.
	if c.module {
		for _, b := range fc.funcScopeBindings() {
			if !fc.captured[b.slot] {
				fc.captured[b.slot] = true
				fc.e.Emit(bytecode.OpBoxLocal, b.slot, 0, 0)
			}
		}
		if len(fc.funcScopeBindings()) > 0 {
			evalLexShapeIdx = fc.buildEnvAndPublish(false)
		}
	}

	// Hoist the script-level vars as undefined globals (var hoisting), so a name is bound — and
	// readable from a nested function — before its declaration runs and even if it has no
	// initializer. Mode C=2 is CreateGlobalVarBinding: define the binding only if absent (so `var
	// Object` does NOT clobber the builtin) and as non-configurable. Done before the function-
	// declaration hoist, so a function declaration of the same name still wins (it overwrites via C=0).
	// SKIPPED for a direct eval (evalEnv): EvalDeclarationInstantiation already instantiates the eval's
	// var names into the caller's variable environment (create-if-absent), so re-initializing here would
	// reset an existing caller binding to undefined — `function(){ var x=1; eval("var x; x") }` must read 1.
	if len(fc.globalVars.list) > 0 && !c.evalEnv {
		u := fc.pushTemp()
		fc.e.Emit(bytecode.OpLoadUndef, u, 0, 0)
		for _, name := range fc.globalVars.list {
			fc.emitGlobalStore(name, u, 2)
		}
		fc.popTo(fc.tempBase)
	}

	// Bind script-level let/const as the TDZ sentinel (vs var's undefined): the name resolves but a
	// read before its declaration runs is a ReferenceError (OpGetGlobal throws on the sentinel).
	if len(fc.globalLexical.list) > 0 {
		u := fc.pushTemp()
		fc.e.Emit(bytecode.OpLoadTDZ, u, 0, 0)
		for _, name := range fc.globalLexical.list {
			fc.emitGlobalStore(name, u, 0) // → OpSetGlobalLex (these are all script-level lexicals)
		}
		fc.popTo(fc.tempBase)
	}

	// Link a module's imports BEFORE function-declaration hoisting (spec: a module is instantiated —
	// imports bound — before it evaluates). A hoisted function declaration captures its free variables at
	// entry, so an import it closes over must already be the live binding. After this the body walk skips
	// ImportDecl statements (importsHoisted).
	//
	// EXCEPT: this module's own top-level function declarations that do NOT close over one of its own
	// imports are published FIRST, before any dependency below gets a chance to run — a circular import
	// back into THIS module (an ancestor still mid-evaluation, e.g. language/module-code/verify-dfs.js,
	// where a dependency imports back a hoisted function and calls it during its own evaluation) must see
	// a real callable, not a not-yet-hoisted hole. hoistModuleFuncsEarly compiles every top-level function
	// declaration exactly once and emits the ones proven safe right away; anything that DOES close over an
	// import is left in c.hoistState (compiled, not yet emitted) for hoistFuncDecls below to emit in its
	// usual post-import position — its OpMakeFunc must not run before OpAliasImport rebinds the import to
	// the exporter's live box, or the capture goes stale.
	//
	// A re-export (`export … from "m"` / `export * from "m"` / `export * as ns from "m"`) requests "m"
	// too (InnerModuleEvaluation walks ALL of [[RequestedModules]], not just the ImportEntries), and must
	// evaluate in the SAME source-order pass as the import declarations — not deferred to
	// emitNamespaceReturn, which only runs at the very end of <main> (after the module's own body, so
	// language/module-code/eval-rqstd-order.js's assert of accumulated evaluation order saw every
	// re-exported dependency too late) and, for a bare `export {} from "m"` with no named specifiers, never
	// at all (it records no exportEntry, so nothing ever required "m"). A re-export binds no LOCAL name —
	// only OpRequireModule's evaluation side effect matters here; emitNamespaceReturn's own
	// OpRequireModule calls, once per explicit export entry, still run later to read the (by-then cached)
	// namespace, so nothing here needs to remember the result.
	if c.module {
		c.hoistModuleFuncsEarly(p.Body, fc, importLocalRegs(p.Body, fc))
		for _, st := range p.Body {
			switch n := st.(type) {
			case *ast.ImportDecl:
				fc.compileStmt(n)
			case *ast.ExportDecl:
				if n.Source != "" {
					fc.emitRequireModuleDiscard(n.Source)
				}
			}
		}
		c.importsHoisted = true
		// Every dependency above was REQUESTED (evaluation started) without waiting — an async one may
		// still be suspended past its first `await` (see PhaseEvaluationTrigger for why the walk itself
		// never blocks: a per-import wait would re-block a later sibling's turn). They must all settle
		// before this module's own function-hoisting/body runs — the spec's PendingAsyncDependencies
		// propagation (16.2.1.5.3.1 step 14): a module that merely depends on an async one, with no
		// `await` of its own, still doesn't execute its own code until that dependency resolves.
		//
		// That wait is a real SUSPENSION, not a blocking drain: OpGenStart parks the evaluation frame at
		// the end of the prologue (the entry segment runEntry drives), and the dep-await loop below —
		// resumed into by the module driver's first stepFrame — awaits each still-pending dependency's
		// evaluation promise in turn (OpModuleDepPending's doc has the shape and the ordering argument).
		// The loop's registers are compile-time temps allocated ONCE before the backward-jump target, so
		// every iteration reuses the same slots of the parked heap frame.
		if suspendMain {
			fc.e.Emit(bytecode.OpGenStart, 0, 0, 0)
			mark := fc.top
			r := fc.pushTemp()
			u := fc.pushTemp()
			t := fc.pushTemp()
			lCheck := fc.here()
			fc.e.Emit(bytecode.OpModuleDepPending, r, 0, 0)
			fc.e.Emit(bytecode.OpLoadUndef, u, 0, 0)
			fc.e.Emit(bytecode.OpStrictEq, t, r, u)
			jAwait := fc.e.Emit(bytecode.OpJumpIfFalse, 0, t, 0) // r is a pending dep promise
			jDone := fc.e.Emit(bytecode.OpJump, 0, 0, 0)         // r == undefined: nothing pending
			fc.e.PatchTarget(jAwait, fc.here())
			fc.e.Emit(bytecode.OpYield, r, r, 1) // await the dependency's evaluation promise
			fc.e.EmitJump(bytecode.OpJump, lCheck, 0, 0)
			fc.e.PatchTarget(jDone, fc.here())
			fc.popTo(mark)
		}
	}

	// Bind function declarations next, so they are callable throughout (including before
	// their textual position, and mutually). At script level they bind as globals, so a
	// function can call another without closures. For a module, hoistState (populated above) makes this
	// pass emit the deferred (import-capturing) functions using their already-compiled index rather than
	// recompiling, and skip the ones hoistModuleFuncsEarly already emitted. (For a suspendMain module
	// these hoists sit AFTER the dep-await loop — i.e. in the resumable body segment, not the eager
	// entry — which preserves their position relative to the imports' OpAliasImport rebinding and to
	// the settled-dependencies point, the two orderings that matter; see the OpAliasImport doc.)
	c.hoistFuncDecls(p.Body, fc, funcsGlobal, false, false) // strict indirect eval isolates its functions (see funcsGlobal above)
	c.hoistState = nil

	// Walk the top-level statements: each compiles for effect (the temp stack is restored to tempBase
	// after each, keeping the reserved completion register below it). The statement-completion value
	// lands in fc.cptnReg — compileStmt writes it for value-producing statements and resets it for loops
	// /switch (the spec V accumulator + UpdateEmpty). The using path tracks via its disposal scope only.
	result := -1 // the simple direct-result path: the last top-level expression statement's register
	fc.markArrayReserves(p.Body)
	if hasTopLevelUsing(p.Body) {
		fc.compileBody(p.Body)
	} else if fc.cptnReg < 0 {
		// No control flow at the top level: track the last top-level expression directly (leaner codegen).
		for _, st := range p.Body {
			if es, ok := st.(*ast.ExprStmt); ok {
				fc.popTo(fc.tempBase)
				fc.statementPos(es.Pos)
				result = int(fc.compileExpr(es.X))
				continue
			}
			fc.compileStmt(st)
		}
	} else {
		// Control flow present: the completion lands in fc.cptnReg (compileStmt writes/resets it).
		for _, st := range p.Body {
			fc.popTo(fc.tempBase)
			fc.compileStmt(st)
		}
		fc.popTo(fc.tempBase)
	}

	if c.module {
		// A module's <main> returns its namespace object (built from the recorded exports), not the
		// last-expression completion value a script returns.
		fc.emitNamespaceReturn()
	} else {
		var ret uint16
		switch {
		case fc.cptnReg >= 0:
			ret = uint16(fc.cptnReg)
		case result >= 0:
			ret = uint16(result)
		default:
			ret = fc.pushTemp()
			fc.e.Emit(bytecode.OpLoadUndef, ret, 0, 0)
		}
		fc.e.Emit(bytecode.OpReturn, ret, 0, 0)
	}

	// A non-module program with a top-level eval gets the Global Environment Record frame slots so that
	// eval can run as a real direct eval (FuncProto.TopLevelEval; computed into fc.topLevelEval above).
	fc.dropUnusedEnvSaves() // retract the speculative handler lexEnv saves if nothing ever moved the chain
	// A direct-eval <main> carries the CALLER's static context onto its FuncProto (see the fc.eval*
	// copies above) plus the class private environment it was compiled against, so a direct eval nested
	// inside this one resolves `super.x` / `new.target` / `this.#x` exactly as the original caller would.
	var mainPrivateNames []bytecode.PrivateName
	if c.evalEnv {
		mainPrivateNames = c.visiblePrivateNames()
	}
	fc.flushPending()
	bytecode.Optimize(fc.e.Code(), nil)
	c.funcs[0] = funcEntry{name: "<main>", numParams: 0, numRegs: fc.maxReg, code: fc.e.Code(), strict: c.strict, isAsync: tla, envRole: fc.envRole, envShapeIdx: evalLexShapeIdx, topLevelEval: fc.topLevelEval,
		superPropOK: fc.superPropOK, superCallOK: fc.superCallOK, newTargetOK: fc.newTargetOK, argsForbidden: fc.argsForbidden, privateNames: mainPrivateNames,
		positions: c.encodeRows(fc.positions), holes: c.encodeRows(fc.holes), evals: c.encodeRows(fc.evals), inlines: fc.inlineRuns}
	c.layout()
	if c.evalEnv {
		// A direct-eval unit's var/function names are instantiated in the CALLER's var env by the VM, not
		// pre-created as globals — so they go to the Eval* lists, leaving GlobalVars empty (no global
		// pre-creation). Top-level let/const leaking is a deferred edge.
		c.art.EvalVarNames = fc.globalVars.list
		c.art.EvalFuncNames = fc.globalFuncs.list
		c.art.EvalAnnexBNames = fc.annexBEvalNames.list
	} else {
		c.art.GlobalVars = fc.globalVars.list // the loader pre-creates these as undefined globals
		c.art.GlobalLexicals = fc.globalLexical.list
		c.art.GlobalFuncs = fc.globalFuncs.list
	}
}

// emitRequireModuleDiscard evaluates the module named by source (OpRequireModule, PhaseEvaluationTrigger)
// purely for its evaluation side effect — a re-export (`export … from "m"`) binds no local, so unlike an
// ImportDecl there is nothing to store the result into. Mirrors a side-effect-only `import "m"`
// statement. The Trigger phase (as opposed to plain PhaseEvaluation) tells opRequireModule the result is
// never read, so it may skip waiting for an async dependency to settle — see resolveModuleTrigger's doc.
func (fc *funcCompiler) emitRequireModuleDiscard(source string) {
	mark := fc.top
	r := fc.pushTemp()
	fc.loadName(r, source)
	fc.e.Emit(bytecode.OpRequireModule, r, r, bytecode.PhaseEvaluationTrigger)
	fc.popTo(mark)
}

// emitNamespaceReturn builds the module's namespace object and returns it from <main>. A LOCAL export
// reads its top-level binding by identifier (live after <main> returns, since it is a property of the
// module's scope object). A RE-EXPORT requires its source module (OpRequireModule, deduped one per
// source into a stable register) and reads from that namespace: a named re-export copies one property,
// `export *` copies all (minus default, minus names an explicit export already provides — so explicit
// exports are emitted first), `export * as ns` exposes the whole source namespace. OpFinishNamespace
// then sorts the keys and makes it a Module Namespace exotic. Explicit exported names are deduped
// (the parser rejects real duplicates; defensive here).
func (fc *funcCompiler) emitNamespaceReturn() {
	fc.popTo(fc.tempBase) // drop any leftover completion temporary
	ns := fc.pushTemp()
	fc.e.Emit(bytecode.OpNewObject, ns, 0, 0)

	// Require each distinct re-export source once into a stable register (load the specifier string,
	// then resolve it in place — OpRequireModule's dst and src registers may coincide).
	srcReg := map[string]uint16{}
	for _, ex := range fc.c.exports {
		if ex.source == "" {
			continue
		}
		if _, ok := srcReg[ex.source]; ok {
			continue
		}
		r := fc.pushTemp()
		fc.loadName(r, ex.source) // the specifier as a string value
		fc.e.Emit(bytecode.OpRequireModule, r, r, 0)
		srcReg[ex.source] = r
	}

	// Explicit exports first (local, named re-export, `export * as ns`), then plain `export *` — so a
	// star copy skips names an explicit export already defined.
	seen := map[string]bool{}
	emitExplicit := func(name string, emitValue func(dst uint16)) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		v := fc.pushTemp()
		emitValue(v)
		fc.e.Emit(bytecode.OpSetProp, ns, fc.c.propNameConst(name), v)
		fc.popTo(v)
	}
	for _, ex := range fc.c.exports {
		switch {
		case ex.star:
			// handled in the second pass
		case ex.starNs: // export * as ns from "mod" → the whole source namespace
			src := srcReg[ex.source]
			emitExplicit(ex.exported, func(dst uint16) { fc.e.Emit(bytecode.OpMov, dst, src, 0) })
		case ex.source != "": // export { local as exported } from "mod"
			// A RAW read of the source namespace, not its [[Get]]: an indirect ExportEntry is a
			// ResolvedBinding alias, so a source export still in its TDZ must be carried across as the
			// uninitialized sentinel rather than throwing here, at namespace-construction time.
			src := srcReg[ex.source]
			emitExplicit(ex.exported, func(dst uint16) { fc.e.Emit(bytecode.OpNsRawGet, dst, src, fc.c.propNameConst(ex.local)) })
		default: // local export
			local := ex.local
			emitExplicit(ex.exported, func(dst uint16) { fc.emitLoadVar(dst, local) })
		}
	}
	for _, ex := range fc.c.exports {
		if ex.star {
			fc.e.Emit(bytecode.OpReexportStar, ns, srcReg[ex.source], 0)
		}
	}

	fc.e.Emit(bytecode.OpFinishNamespace, ns, 0, 0)
	fc.e.Emit(bytecode.OpReturn, ns, 0, 0)
}

// importLocals returns the local names an import declaration binds: the default, the namespace, and
// each named import's local name (in that order). A side-effect-only `import "mod"` binds nothing.
func importLocals(n *ast.ImportDecl) []string {
	var names []string
	if n.Default != "" {
		names = append(names, n.Default)
	}
	if n.Namespace != "" {
		names = append(names, n.Namespace)
	}
	for _, sp := range n.Named {
		names = append(names, sp.Local)
	}
	return names
}

// recordExport appends an export mapping (exported name → local binding).
func (c *compiler) recordExport(exported, local string) {
	c.exports = append(c.exports, exportEntry{exported: exported, local: local})
}

// declaredNames returns the names a `export <decl>` declaration binds, for export recording: a
// var/let/const's IdentPat binding names, or a function/class's name. A destructuring export binding
// (`export const {a} = o`) is not supported yet and bails.
func (c *compiler) declaredNames(d ast.Stmt) []string {
	switch n := d.(type) {
	case *ast.VarDecl:
		var names []string
		for _, b := range n.Bindings {
			names = append(names, patLeafNames(b.Target)...) // IdentPat or a destructuring pattern's leaves
		}
		return names
	case *ast.FuncDecl:
		return []string{n.Name}
	case *ast.ClassDecl:
		return []string{n.Name}
	}
	c.bail("export of %T", d)
	return nil
}

// outsideCode is the size from which an artifact's code is kept outside the Go heap (mem.Outside): it
// lives as long as the artifact, and the Go collector paces itself by what its heap holds as if it
// were memory that turns to garbage. Below it, the page a mapping rounds up to costs more.
const outsideCode = 64 << 10

// layout concatenates every compiled function's body into the artifact's shared Code and
// builds the FuncProto table, assigning each function its entry offset and length. Called once
// after all functions are compiled; FuncProto indices (OpMakeFunc operands) match c.funcs.
func (c *compiler) layout() {
	funcs := make([]bytecode.FuncProto, len(c.funcs))
	n := 0
	for _, f := range c.funcs {
		n += len(f.code)
	}
	var code []byte
	if n >= outsideCode {
		code = mem.Outside(c.art, n)[:0]
	}
	if code == nil {
		code = make([]byte, 0, n)
	}
	for i, f := range c.funcs {
		entry := uint32(len(code))
		code = append(code, f.code...)
		funcs[i] = bytecode.FuncProto{
			Name:               f.name,
			NumParams:          f.numParams,
			ArgCount:           f.argCount,
			NumRegs:            f.numRegs,
			Entry:              entry,
			Length:             uint32(len(f.code)),
			UsesArguments:      f.usesArguments,
			ArgumentsReg:       f.argumentsReg,
			ArgsLengthOnly:     f.argsLenOnly,
			MappedArgs:         f.mappedArgs,
			SimpleParams:       f.simpleParams,
			UsesSuper:          f.usesSuper,
			UsesNewTarget:      f.usesNewTarget,
			DerivedCtor:        f.derivedCtor,
			IsClassCtor:        f.classCtor,
			MemberInit:         f.memberInit,
			DerivedThisBoxReg:  f.derivedThisBoxReg,
			FieldInit:          f.fieldInit,
			FieldInitsInBody:   f.fieldInitsInBody,
			HasRest:            f.hasRest,
			RestReg:            f.restReg,
			IsGenerator:        f.isGenerator,
			IsAsync:            f.isAsync,
			NoPrototype:        f.noPrototype,
			Strict:             f.strict,
			Upvalues:           f.upvals,
			SourceText:         f.source,
			StartPos:           uint32(f.startPos),
			UnitUp:             f.unitUp,
			EnvRole:            f.envRole,
			EnvShapeIdx:        f.envShapeIdx,
			SuperPropOK:        f.superPropOK,
			SuperCallOK:        f.superCallOK,
			NewTargetOK:        f.newTargetOK,
			ArgumentsForbidden: f.argsForbidden,
			Positions:          f.positions,
			TopLevelEval:       f.topLevelEval,
			BodyVarShapeIdx:    f.bodyVarShapeIdx,
		}
		if f.fastForOf != nil || f.mappedParamSlots != nil || f.selfName != "" || f.privateNames != nil || f.inlines != nil ||
			f.holes != nil || f.evals != nil || f.thisUpval != 0 || f.capturedParams != nil {
			funcs[i].Rare = &bytecode.FuncRare{FastForOf: f.fastForOf, MappedParamSlots: f.mappedParamSlots, SelfName: f.selfName,
				PrivateNames: f.privateNames, Inlines: f.inlines, HoleNames: f.holes, EvalPositions: f.evals, ThisUpval: f.thisUpval,
				CapturedParams: f.capturedParams}
		}
	}
	c.art.Code = code
	c.art.Funcs = funcs
}

// compileFunc compiles a function (its parameters and body) into a fresh FuncProto and returns
// its index. Parameters occupy the first registers (like locals) and are bound by the caller;
// the remaining locals are hoist-initialized to undefined. A function returns via `return`, or
// undefined when control falls off the end (the trailing OpReturn). Nested functions append
// further entries. Only plain (non-destructured, non-default, non-rest) parameters and ordinary
// (non-generator, non-async) functions are compiled here.
func (c *compiler) compileFunc(name string, params []ast.Param, rest string, body []ast.Stmt) int {
	idx := len(c.funcs)
	if idx > bytecode.MaxFunc {
		c.bail("too many functions")
	}
	c.funcs = append(c.funcs, funcEntry{}) // reserve this index before compiling nested funcs
	srcParams, srcRest := params, rest     // the inliner's copy of the source (inline.go)

	// A rest parameter is either a simple name (the `rest` argument: `...name`) or a pattern (the
	// last param with Rest set: `...[a]` / `...{x}`). It is NOT a fixed ABI slot — the caller fills
	// it with an array of the arguments past the fixed params (see makeRest in func.go).
	restName := rest
	var restPat ast.Pat
	if n := len(params); n > 0 && params[n-1].Rest {
		restPat = params[n-1].Pat
		params = params[:n-1]
	}

	// Spec `.length`: the count of leading parameters before the first one with a default (a rest
	// param is already excluded above). A destructured param with no default still counts.
	argCount := uint16(0)
	for _, p := range params {
		if p.Default != nil {
			break
		}
		argCount++
	}

	fc := &funcCompiler{c: c, locals: map[string]uint16{}, asyncGen: c.nextAsyncGen, suspendable: c.nextSuspendable, generator: c.nextGenerator,
		isArrow: c.nextIsArrow, parent: c.curFC, captured: map[uint16]bool{}, tdzInit: map[uint16]bool{}, envRole: c.nextEnvRole,
		superPropOK: c.nextSuperPropOK, superCallOK: c.nextSuperCallOK, argsForbidden: c.nextArgsForbidden, cptnReg: -1}
	fc.newTargetOK = !fc.isArrow      // new.target is legal in any non-arrow function body
	if fc.isArrow && c.curFC != nil { // super / new.target / arguments are lexical: an arrow inherits its enclosing function's context
		fc.superPropOK, fc.superCallOK, fc.newTargetOK = c.curFC.superPropOK, c.curFC.superCallOK, c.curFC.newTargetOK
		fc.argsForbidden = c.curFC.argsForbidden
	}
	fc.body = body
	selfName := c.nextSelfName
	source := c.nextSource
	noPrototype := c.nextIsArrow || c.nextNoPrototype                                                                                                                       // arrows + concise methods/accessors have no .prototype
	c.nextAsyncGen, c.nextSuspendable, c.nextIsArrow, c.nextSelfName, c.nextSource, c.nextNoPrototype, c.nextEnvRole = false, false, false, "", "", false, bytecode.EnvNone // consume — nested functions reset these
	c.nextSuperPropOK, c.nextSuperCallOK, c.nextArgsForbidden = false, false, false                                                                                         // consume — nested functions reset these
	c.nextGenerator = false
	fc.fieldInits, c.nextFieldInits = c.nextFieldInits, false
	fc.ctorPos, c.nextCtor = c.nextCtor, [2]ast.Pos{}
	start := c.nextEntry
	fc.markPos(0, start)
	c.nextEntry = 0
	unitUp := c.unitUp()
	// Strict mode is inherited from the enclosing scope and turned on by this body's own directive; it
	// stays in effect (c.strict) while the body — including nested functions — compiles, then restores.
	fc.strict = c.strict || hasUseStrict(body)
	savedStrict, savedFC, savedUnit, savedSplice := c.strict, c.curFC, c.unitLink, c.unitSplice
	c.strict, c.curFC, c.unitLink, c.unitSplice = fc.strict, fc, int32(idx)+1, nil
	defer func() { c.strict, c.curFC, c.unitLink, c.unitSplice = savedStrict, savedFC, savedUnit, savedSplice }()
	// Each fixed parameter takes exactly one ABI slot the caller fills (so NumParams == #fixed params).
	// A simple name binds that slot directly; a destructured parameter's slot is anonymous and is
	// destructured at entry; a default is applied at entry when the slot is undefined. The entry code
	// (defaults + destructuring) is recorded now and emitted after the slots and body locals exist.
	type paramEntry struct {
		slot uint16
		pos  int      // 0-based position in the parameter list (for parameter-scope TDZ)
		pat  ast.Pat  // non-nil for a destructured parameter
		def  ast.Expr // non-nil for a default
		name string   // simple-name param → Named Evaluation hint for its default (`(x = fn)`)
	}
	// Duplicate parameter names are an early error only where the grammar says UniqueFormalParameters
	// — arrows, methods and accessors (all of which are noPrototype here) — plus strict-mode code and
	// any non-simple parameter list. A plain FormalParameters list in sloppy code allows them and the
	// later binding wins: `function f(a, a){}`, `new Function('a','a','…')`, and — because 15.5.1 /
	// 15.6.1 / 15.8.1 apply the UniqueFormalParameters rules only "if the source text matched by
	// FormalParameters is strict mode code" — generator, async and async-generator DECLARATIONS and
	// EXPRESSIONS too. Suspendability is therefore NOT part of the test; a generator METHOD is still
	// rejected, via noPrototype. The parser already rejects the forbidden cases; mirror the rule so an
	// allowed duplicate isn't bailed here.
	simpleParams := restName == "" && restPat == nil
	for _, p := range params {
		if p.Pat != nil || p.Default != nil {
			simpleParams = false
			break
		}
	}
	dupParamsForbidden := fc.strict || noPrototype || !simpleParams
	paramSlot0 := fc.tempBase // register slot of formal position 0 (positions are consecutive: i → paramSlot0+i)
	// EVERY formal gets an entry, including a plain name with no default that emits no entry code at all:
	// the entry loop is also what walks the parameter dead zone (paramTDZ) forward, and a binding that is
	// initialized by the caller's argument alone still leaves the dead zone at its own position.
	paramEntries := make([]paramEntry, 0, len(params))
	for pos, p := range params {
		slot := fc.tempBase
		fc.tempBase++
		if p.Pat != nil {
			paramEntries = append(paramEntries, paramEntry{slot: slot, pos: pos, pat: p.Pat, def: p.Default})
			continue
		}
		if _, dup := fc.locals[p.Name]; dup && dupParamsForbidden {
			c.bail("duplicate parameter %q", p.Name)
		}
		fc.locals[p.Name] = slot
		paramEntries = append(paramEntries, paramEntry{slot: slot, pos: pos, def: p.Default, name: p.Name})
	}
	numParams := fc.tempBase // the fixed-parameter ABI count (rest excluded)

	// The rest parameter gets the slot right after the fixed params; the caller fills it with the
	// tail-args array at entry (so it is excluded from the undefined hoist below, like `arguments`).
	hasRest := restName != "" || restPat != nil
	// Direct-eval subsystem: a sloppy non-arrow function with a parameter EXPRESSION (a default, pattern,
	// or rest — ContainsExpression) gets a separate parameter environment, so a direct eval in a
	// parameter default sees the param + `arguments` bindings (its EvalDeclarationInstantiation conflict
	// walk then throws on `var arguments` etc.). paramNames are the BoundNames of the formals.
	hasParamExprs := hasRest
	var paramNames []string
	for _, p := range params {
		if p.Pat != nil {
			hasParamExprs = true
			paramNames = append(paramNames, patLeafNames(p.Pat)...)
		} else {
			if p.Default != nil {
				hasParamExprs = true
			}
			paramNames = append(paramNames, p.Name)
		}
	}
	if restName != "" {
		paramNames = append(paramNames, restName)
	}
	if restPat != nil {
		paramNames = append(paramNames, patLeafNames(restPat)...)
	}
	fc.paramNames = paramNames
	restReg := uint16(0)
	if hasRest {
		restReg = fc.tempBase
		fc.tempBase++
		if restName != "" {
			if _, dup := fc.locals[restName]; dup && dupParamsForbidden {
				c.bail("duplicate parameter %q", restName)
			}
			fc.locals[restName] = restReg
		}
	}

	// A destructured parameter's leaf names get slots after the parameter slots (before body locals).
	for _, pe := range paramEntries {
		if pe.pat != nil {
			c.collectPatNames(pe.pat, fc, false)
		}
	}
	if restPat != nil {
		c.collectPatNames(restPat, fc, false)
	}

	// `arguments`: if the body references it and no parameter already binds the name, reserve a
	// local slot for it right after the parameters. The caller fills this slot with the actual-
	// argument array at entry (see opCall / vm.Call), so it must NOT be hoist-initialized to
	// undefined below. An ARROW never has its own `arguments` — its references resolve lexically
	// (resolveVar walks to the enclosing non-arrow's boxed `arguments`, like `this`); and a non-arrow
	// materializes `arguments` when a nested arrow references it (bodyUsesArguments recurses arrows).
	//
	// The AST scan is an optimisation, not the spec rule: FunctionDeclarationInstantiation steps 17-22
	// bind `arguments` in EVERY non-arrow function whose formals don't bind the name and whose body
	// doesn't lexically declare it, mentioned or not. Eliding the binding is only unobservable while
	// every reference is one the scan can see — which stops being true the moment a DIRECT EVAL can run
	// where `arguments` means THIS function's object, since the eval's source is not part of this AST. So
	// such a function materializes the object even when nothing in the source names it:
	// `function f() { return eval("arguments.length") } f(1,2,3)` threw a ReferenceError, and the
	// `typeof` form silently answered "undefined". argsForbidden excludes a class field initializer /
	// static block, where there is no `arguments` binding at all and naming it is an early error.
	//
	// The predicate is argumentsReachableFromEval, NOT fc.envMode(): env mode is a much coarser set (every
	// descendant of an eval owner, every ancestor of one, every function under a `with`), and using it
	// made ordinary hot functions that merely sit under some enclosing dead `eval` allocate an
	// unobservable arguments object on every call. envMode() is
	// kept as the cheap guard in front of the walk: a function reachable-from-eval is env-mode by
	// construction (it owns the eval, or a nested arrow does and that makes it at least EnvExpose).
	usesArguments := false
	argumentsReg := uint16(0)
	if _, isParam := fc.locals["arguments"]; !fc.isArrow && !isParam &&
		(bodyUsesArguments(body, false) || paramsUseArguments(params, false) ||
			(fc.envMode() && !fc.argsForbidden && argumentsReachableFromEval(body, params))) {
		argumentsReg = fc.tempBase
		fc.locals["arguments"] = fc.tempBase
		fc.tempBase++
		usesArguments = true
	}
	// Every reference is `arguments.length`? Then the slot carries the COUNT, not an object.
	argsLenOnly := usesArguments && argumentsLengthOnly(body, params)
	fc.argsLenOnly = argsLenOnly

	// Mapped arguments (CreateMappedArgumentsObject): a sloppy, non-arrow, non-method function with a
	// SIMPLE parameter list that references `arguments` aliases arguments[i] to the i-th formal
	// parameter's binding. Record the per-position register slot (ArgUnmapped where a duplicate name is
	// shadowed by a later parameter — only the last occurrence is mapped); the caller boxes those slots
	// and shares each box with the matching index.
	//
	// Suspendables (generator / async / async generator) map too: vm.suspendFrame binds the parameters
	// and boxes them at CONSTRUCTION, before the window is ever parked, and the entry segment's own
	// OpBoxLocal is idempotent over those boxes.
	mappedArgs := usesArguments && simpleParams && !fc.strict && !fc.isArrow && !noPrototype && len(params) > 0
	var mappedParamSlots []uint16
	if mappedArgs {
		mappedParamSlots = make([]uint16, len(params))
		for i := range params {
			last := true
			for j := i + 1; j < len(params); j++ {
				if params[j].Name == params[i].Name { // a later duplicate wins the binding — earlier one is unmapped
					last = false
					break
				}
			}
			if last {
				mappedParamSlots[i] = paramSlot0 + uint16(i)
			} else {
				mappedParamSlots[i] = bytecode.ArgUnmapped
			}
		}
	}

	// A non-arrow function that contains an arrow exposes its `this` via a synthetic boxed local so the
	// arrow can capture it lexically (the arrow reads it as an upvalue). Reserve the slot here; it is
	// initialized from OpLoadThis at entry and boxed by box-all (an arrow is a nested function).
	// The PARAMETER initializers count as much as the body: an arrow in a default is created while the
	// parameter entry code runs and its `this` is this function's too (FDI binds `this` before it
	// touches the formals), so paramsContainArrow joins the test.
	containsArrow := bodyContainsArrow(body) || paramsContainArrow(params, restPat)
	thisReg := uint16(0)
	usesThisBinding := !fc.isArrow && containsArrow
	if usesThisBinding {
		thisReg = fc.tempBase
		fc.locals[thisBinding] = fc.tempBase
		fc.tempBase++
	}
	// A derived constructor that exposes `this` to arrows makes the box canonical: `this` is TDZ in the
	// box until super() binds it, and [[Construct]] reads the final `this` from the box (1+reg, 0=none).
	derivedThisBoxReg := uint16(0)
	if usesThisBinding && fc.superCallOK {
		derivedThisBoxReg = thisReg + 1
	}

	// Likewise expose new.target to nested arrows via a boxed binding when one references it (new.target
	// is lexical). The function's OWN new.target stays on the fast OpLoadNewTarget path. evalLexicalUse
	// detects new.target through arrows (and the program-scope arrow path handles a top-level arrow). A
	// nested arrow that calls super() also needs new.target (super() threads it down), even if unwritten.
	ntReg := uint16(0)
	_, bodyLexCall, bodyNT, _ := evalLexicalUse(body)
	_, paramLexCall, paramNT, _ := evalLexicalUseParams(params, restPat) // a default's arrow shares this function's new.target
	lexCall, ntUsed := bodyLexCall || paramLexCall, bodyNT || paramNT
	usesNewTargetBinding := !fc.isArrow && containsArrow && (ntUsed || (fc.superCallOK && lexCall))
	if usesNewTargetBinding {
		ntReg = fc.tempBase
		fc.locals[newTargetBinding] = fc.tempBase
		fc.tempBase++
		fc.usesNewTarget = true // reserve + fill the new.target frame slot OpLoadNewTarget reads at entry
	}

	// A derived constructor whose nested arrows call super() exposes its own funcObj to them (the
	// super-constructor and field-init are reached through it). Boxed and captured like thisBinding.
	ctorFuncReg := uint16(0)
	usesCtorFuncBinding := !fc.isArrow && fc.superCallOK && containsArrow && lexCall
	if usesCtorFuncBinding {
		ctorFuncReg = fc.tempBase
		fc.locals[ctorFuncBinding] = fc.tempBase
		fc.tempBase++
	}

	// Snapshot the parameter-scope locals (params + their destructured leaves + arguments/rest/this) before
	// the body's var/function declarations are collected: a split-param env-mode function publishes these
	// into the function env and the body's own vars into a separate bodyVarEnv (FDI), so they don't merge.
	paramScopeNames := make(map[string]bool, len(fc.locals))
	for name := range fc.locals {
		paramScopeNames[name] = true
	}

	// FDI: a body `let/const arguments` may legally shadow the implicit param-env arguments object ONLY
	// when the function has parameter expressions (then the arguments object and the body binding live in
	// distinct environments). collectDecls records the split instead of bailing. The env-mode
	// (direct-eval) path needs it too, because an env-mode function materializes the
	// arguments object whether or not the source names it, and
	//
	//	function f(p = eval("var arguments")) { let arguments }
	//
	// is legal code (30 test/language/eval-code/direct files) whose eval must reach the parameter scope's
	// `arguments` binding and throw a SyntaxError from EvalDeclarationInstantiation's conflict walk.
	// Without the shadow the body declaration collided with the newly materialized object and the whole
	// function bailed. buildSplitEnvAndPublish gives the two bindings separate env slots, exactly as it
	// does for a body var shadowing a parameter.
	fc.argumentsReg = argumentsReg // collectDecls's shadow check compares against the materialized slot
	fc.allowArgShadow = hasParamExprs && usesArguments && !fc.isArrow

	// FDI step 28: with parameter expressions the body's variable environment is created FRESH from the
	// parameter environment, so every body `var`/function declaration whose name is also a parameter
	// binding is a SEPARATE binding seeded with a copy of the parameter's value. Hand collectDecls the
	// parameter binding set so it allocates those second slots; only the names that could actually be
	// redeclared by the body, so a synthetic \x00 binding or the arguments object (which has its own
	// argShadow split, for the LEXICAL redeclaration the plain-`var` path here never reaches) is left out.
	if hasParamExprs {
		fc.shadowParams = make(map[string]bool, len(paramNames))
		for _, n := range paramNames {
			fc.shadowParams[n] = true
		}
	}
	// Make eligible top-level function DECLARATIONS visible to the direct-call closure splice by
	// rewriting them into the `var f = <FuncLit>` form it recognizes (funcdecl_splice.go). Any
	// declaration the pass then declines to mark is restored below, so this is either a real splice
	// or a no-op. It runs BEFORE collectDecls because both forms must bind the same function-scope
	// name -- they do, which is why the undo can happen after the decls are already collected.
	body, fdRewrites := c.rewriteFuncDeclsForSplice(body)
	c.collectDecls(body, fc, false, false, false) // nested: function declarations are locals of this function
	fc.shadowParams = nil                         // the body is collected; every later declareName is an ordinary one

	// A named function expression binds its own name to itself inside its body (`function f(){…f…}`),
	// unless a parameter or a body var/function of the same name shadows it. Reserve a local for it,
	// initialized from the running function value (OpLoadFuncObj) at entry; box-all shares it with
	// nested functions that capture it (recursion through a helper).
	selfReg := uint16(0)
	if _, shadowed := fc.locals[selfName]; selfName != "" && !shadowed {
		selfReg = fc.tempBase
		fc.locals[selfName] = fc.tempBase
		fc.tempBase++
	} else {
		selfName = "" // shadowed or none — no self-binding (and no funcObj for it)
	}
	fc.selfName = selfName // excluded from the env shape: it's an immutable binding eval must not write
	fc.selfReg = selfReg   // the self-binding's slot — emitStoreVar rejects a write to it

	// Whether any nested function might close over this function's locals (→ box them all). The marking
	// is applied AFTER the parameter entry code, so defaults/destructuring see params as plain slots. An
	// env-mode function (direct-eval subsystem) also boxes all locals, so its activation env can alias
	// those boxes (OpEnvPublish) — a leaf eval-owner with no nested function still needs this.
	// Annex-B B.3.2: allocate a function-scope var for each eligible sloppy block-level function (after
	// collectDecls + selfName, before reserveBlockLex sizes the block region above the function locals).
	c.planAnnexB(fc, body, false)
	// The capture pre-pass (capture.go): which names could a nested subtree resolve here? Under
	// env-mode the answer is unknowable statically (direct eval resolves by name at runtime), so
	// capturedNames stays nil = box-all; otherwise only collected names box.
	hasNested, capNames := c.nestedCaptureNames(params, body)
	allCaps := capNames // before any splice hides a spliced closure's reads
	var capturedParams []uint16
	if simpleParams && hasNested && allCaps != nil {
		for i, p := range params {
			if allCaps.has(p.Name) {
				capturedParams = append(capturedParams, uint16(i))
			}
		}
	}
	// Direct-call closure splice (splicelocal.go): mark each `const c = <FuncLit>` whose only references are
	// direct calls `c(...)`. Runs BEFORE the capture set is finalized so a marked FuncLit's subtree can be
	// hidden from the capture pre-pass — a local used only by the (now-inlined) closure then stays unboxed.
	// The full capNames gates the mark (rejecting a name that escapes into any OTHER nested closure).
	marked := fc.markSpliceLocals(body, paramNames, capNames)
	// Put back every rewritten function declaration the pass did not mark, so a declined candidate
	// is byte-for-byte the node it started as (f.name and the hoisted initialization both depend on
	// it). Only a MARKED one stays rewritten, and a marked one is spliced at its call sites -- no
	// function object is ever built, so the form it was written in is unobservable.
	if len(fdRewrites) > 0 {
		restoreUnsplicedFuncDecls(body, fdRewrites, marked)
	}
	if len(marked) > 0 {
		hasNested, capNames = c.nestedCaptureNamesSkip(params, body, marked)
		if !hasNested {
			// EVERY nested function in this body was a marked splice FuncLit: each is inlined at its call
			// sites and compileFuncLit panics if one is ever reached as a real closure, so no closure
			// survives to capture anything lexically. Retract the synthetic bindings reserved above for
			// exactly that purpose — bodyContainsArrow, which decides that reservation, runs before the
			// marks exist and cannot see them. This is a correctness retraction, not a tidy-up: a RESERVED
			// thisBinding is read as a BOX by every resolver that finds it (`GETBOX r, thisReg` for even
			// this function's OWN `this.x`, refreshThisBox, and [[Construct]] through
			// FuncProto.DerivedThisBoxReg), while boxLocals below is false here — so leaving it reserved
			// made `this` a box read of a raw receiver (silently the wrong object) and made a derived
			// constructor's super() panic in writeBox on a null box ref. Unreserved, the inlined body reads
			// `this` / new.target through the enclosing function's own OpLoadThis / OpLoadNewTarget, which
			// is precisely what an arrow's lexical binding denoted. The slots stay allocated (tempBase has
			// moved on) but are now nameless, so the prologue below hoist-inits them and nothing reads them.
			if usesThisBinding {
				delete(fc.locals, thisBinding)
				usesThisBinding, derivedThisBoxReg = false, 0
			}
			if usesNewTargetBinding {
				delete(fc.locals, newTargetBinding)
				usesNewTargetBinding = false
			}
			if usesCtorFuncBinding {
				delete(fc.locals, ctorFuncBinding)
				usesCtorFuncBinding = false
			}
		}
	}
	// A synthetic binding still reserved above (\x00this / \x00newtarget / \x00ctorfunc) is read AS A BOX by
	// every site that resolves it, so reserving one OBLIGES this prologue to box it — hence the explicit
	// terms here rather than leaning on hasNested, whose splice-aware answer is what diverged from
	// bodyContainsArrow's in the first place. Once the retraction above has run they are all false, so this
	// costs nothing; it is the standing guarantee that a reservation is never left unboxed.
	boxLocals := hasNested || fc.envMode() || usesThisBinding || usesNewTargetBinding || usesCtorFuncBinding
	if !fc.envMode() {
		fc.capturedNames = capNames
		fc.byValue = fc.valueCaptureNames(body, capNames, marked) // valuecapture.go
	}
	fc.reserveBlockLex(boxLocals) // size the block-lexical region above the function-scope locals
	fc.top = fc.tempBase
	fc.maxReg = fc.tempBase

	// Hoist-init only the non-parameter locals to undefined — the parameter slots already hold
	// the arguments the caller bound, and the arguments / rest / synthetic-this slots are filled below.
	// A let/const local instead starts as the TDZ sentinel (read-before-init is a ReferenceError);
	// boxing below preserves the sentinel, so a captured lexical is TDZ-guarded too.
	if fc.parent != nil {
		fc.upvalsSlot = fc.e.Emit(bytecode.OpNop, 0, 0, 0) == 0
	}
	lexSlot := make([]bool, fc.tempBase)
	for name, slot := range fc.locals {
		if fc.lexical[name] {
			lexSlot[slot] = true
		}
	}
	if fc.argShadow != nil {
		lexSlot[fc.argShadow.bodySlot] = true // the body `let arguments` shadow slot is TDZ until its declaration
	}
	var prewritten map[uint16]bool
	if !fc.envMode() && !fc.suspendable && !hasParamExprs {
		prewritten = fc.prewrittenVars(body, allCaps, numParams, lexSlot)
	}
	for i := numParams; i < fc.blockLexBase; i++ { // block-lexical slots are TDZ-inited at block entry, not here
		if (usesArguments && i == argumentsReg) || (hasRest && i == restReg) || (usesThisBinding && i == thisReg) || (usesNewTargetBinding && i == ntReg) || (usesCtorFuncBinding && i == ctorFuncReg) || (selfName != "" && i == selfReg) || prewritten[i] {
			continue
		}
		if lexSlot[i] {
			if fc.argShadow != nil && i == fc.argShadow.bodySlot {
				fc.e.Emit(bytecode.OpLoadTDZ, i, 0, 0)
			} else {
				fc.emitLoadTDZ(i)
			}
		} else {
			fc.e.Emit(bytecode.OpLoadUndef, i, 0, 0)
		}
	}
	if usesThisBinding {
		if fc.superCallOK { // a derived constructor: `this` is TDZ until super() binds it (BindThisValue)
			fc.e.Emit(bytecode.OpLoadTDZ, thisReg, 0, 0) // box starts uninitialized; super() writes it (refreshed below)
		} else {
			fc.e.Emit(bytecode.OpLoadThis, thisReg, 0, 0) // capture the caller-bound `this` for nested arrows
		}
	}
	if usesNewTargetBinding {
		fc.e.Emit(bytecode.OpLoadNewTarget, ntReg, 0, 0) // capture new.target for nested arrows
	}
	if usesCtorFuncBinding {
		fc.e.Emit(bytecode.OpLoadFuncObj, ctorFuncReg, 0, 0) // expose the constructor funcObj to nested arrows' super()
	}
	if selfName != "" {
		fc.e.Emit(bytecode.OpLoadFuncObj, selfReg, 0, 0) // bind the FE's own name to the function itself
	}
	// A closure created in a parameter default that captures the self-name needs that binding BOXED
	// before the parameter entry runs — the conservative box-all below happens after entry, too late
	// for such a closure (it would capture the still-plain slot by value). The self-name is immutable
	// and never written by parameter code, so early-boxing it is safe. Skipped in the box-all loop.
	// preBoxed is every slot boxed BEFORE parameter entry; the conservative box-all below skips them.
	preBoxed := map[uint16]bool{}
	if hasParamExprs && selfName != "" && boxLocals && fc.nameCaptured(selfName) {
		fc.captured[selfReg] = true
		fc.e.Emit(bytecode.OpBoxLocal, selfReg, 0, 0)
		preBoxed[selfReg] = true
	}
	// The PARAMETER bindings need exactly the same treatment, for exactly the same reason — the
	// self-name was simply the first instance of the class to be noticed. A closure created in a
	// parameter default captures the parameter bindings, and box-all has not run yet, so it captured
	// their plain registers: reading one handed the closure whatever the register happened to hold
	// (a boxed slot reads back as VM-header garbage rather than the value), and WRITING one emitted
	// OpSetBox against a null box ref, which PANICS the engine — on ordinary code:
	//
	//	function f(a, b = () => { a = 2 }) { b(); return a }   // f(1) → panic, node/bun → 2
	//
	// The set is paramScopeNames — every binding the parameter Environment Record holds, which is the
	// formals' BoundNames (simple names, destructured leaves, rest) AND the ones
	// FunctionDeclarationInstantiation puts there before it ever touches the formals: the `arguments`
	// object (steps 20-22, created and initialized BEFORE IteratorBindingInitialization in step 24) and
	// the synthetic \x00this / \x00newtarget / \x00ctorfunc bindings a nested arrow reads. Restricting it
	// to the formals left those unboxed and a default's arrow captured their raw registers:
	//
	//	function f(a, b = () => arguments[0]) { return b() }   // f(1) → undefined, node/bun → 1
	//	function f(a, b = () => this.v) { return b() }         // f.call({v:7},1) → undefined, node/bun → 7
	//
	// Boxing them here is safe because every writer of such a slot below honours fc.captured:
	// applyDefault goes through emitLoadSlot/emitStoreSlot, and a pattern's leaves through storeLeaf →
	// emitStoreVar. Gated on hasParamExprs because without a parameter expression there is no entry code
	// to create a closure in, so box-all is already early enough. Slot order, not map order, so the
	// emitted prologue is deterministic.
	if hasParamExprs && boxLocals {
		preBoxNames := make([]string, 0, len(paramScopeNames))
		for name := range paramScopeNames {
			preBoxNames = append(preBoxNames, name)
		}
		slices.SortFunc(preBoxNames, func(a, b string) int { return int(fc.locals[a]) - int(fc.locals[b]) })
		for _, name := range preBoxNames {
			slot, ok := fc.locals[name]
			if !ok || preBoxed[slot] || !fc.nameCaptured(name) {
				continue
			}
			fc.captured[slot] = true
			fc.e.Emit(bytecode.OpBoxLocal, slot, 0, 0)
			preBoxed[slot] = true
		}
	}
	// Direct-eval: a sloppy env-mode function with a parameter expression has a SEPARATE parameter
	// Environment Record (so a direct eval in a default resolves the param / `arguments` bindings and its
	// EvalDeclarationInstantiation conflict walk sees them). Enter it now that those bindings are boxed —
	// its slots alias those boxes — and leave it via OpExitParamScope once the entry code is emitted.
	split := fc.envMode() && !fc.strict && hasParamExprs
	if split {
		fc.enterParamEnv(paramNames)
	}
	// FunctionDeclarationInstantiation step 27: when the function has parameter expressions, the body
	// has a SEPARATE variable environment from the parameters, so a closure created in a parameter
	// default does not see the body's var/function declarations (only the parameters + outer scope).
	// We model this on the register/box path by hiding the body-only function-scope bindings from the
	// scope while the parameter entry code (defaults/destructuring) compiles, then restoring them for
	// the body — a body-only name then resolves to the outer scope inside a param-default closure. A
	// body var that SHADOWS a parameter is not hidden (the name IS in scope during parameter entry —
	// as the PARAMETER); declareBodyVarShadow gave it a second slot the switch below moves it to.
	// selfName stays visible (a default may use it).
	var hiddenBodyVars map[string]uint16
	if hasParamExprs {
		for name, slot := range fc.locals {
			if !paramScopeNames[name] && name != selfName {
				if hiddenBodyVars == nil {
					hiddenBodyVars = map[string]uint16{}
				}
				hiddenBodyVars[name] = slot
				delete(fc.locals, name)
			}
		}
	}
	// 10.2.11 step 21.b: with no duplicate parameter names every parameter binding is CREATED
	// UNINITIALIZED, and IteratorBindingInitialization initializes them one at a time in source order.
	// Seed the dead zone with all of the BoundNames; each is dropped below at the point its
	// initialization is emitted, so a reference compiled before that point throws a ReferenceError
	// (emitLoadVar / emitStoreVar). Only when the list HAS parameter expressions: without them there is
	// no entry code, so nothing can observe the dead zone in the first place.
	if hasParamExprs {
		fc.paramTDZ = make(map[string]bool, len(paramNames))
		for _, n := range paramNames {
			fc.paramTDZ[n] = true
		}
	}
	if fc.fieldInits {
		// [[Construct]] 10.2.2 step 6.b: InitializeInstanceElements(this, F) before the body's
		// FunctionDeclarationInstantiation evaluates a parameter default. The field-init closure is the
		// class's (fieldInitLocal); as in V8, the constructor calls it itself, so a construct of it is a
		// call with a fresh this.
		mark := fc.top
		rThis, rFn := fc.pushTemp(), fc.pushTemp()
		fc.e.Emit(bytecode.OpLoadThis, rThis, 0, 0)
		fc.loadCaptured(rFn, fieldInitLocal)
		fc.e.Emit(bytecode.OpCall, rThis, rThis, 0)
		fc.popTo(mark)
	}
	fc.inParamEntry = true
	// Parameter entry code, left-to-right: apply each default (slot undefined → default), then
	// destructure each pattern parameter from its slot into the (already-hoisted) leaf names.
	for _, pe := range paramEntries {
		fc.applyDefault(pe.slot, pe.def, pe.name)
		if pe.pat != nil {
			fc.bindPattern(pe.pat, pe.slot, true) // storeLeaf drops each leaf as it is initialized
		} else {
			delete(fc.paramTDZ, pe.name) // this formal is bound now; a later default may read it
		}
	}
	// A pattern rest parameter (`...[a, b]`) destructures the (caller-filled) rest array.
	if restPat != nil {
		fc.bindPattern(restPat, restReg, true)
	} else if restName != "" {
		delete(fc.paramTDZ, restName)
	}
	fc.inParamEntry, fc.paramTDZ = false, nil // parameters are all initialized — the body sees them live
	for name, slot := range hiddenBodyVars {  // body vars re-enter scope now that the parameter list is done
		fc.locals[name] = slot
	}
	// FDI step 28.d: the body's variable environment is created from the parameter one, so a body `var`
	// that shadows a parameter is a distinct binding holding a COPY of the parameter's value. Switch each
	// such name over now — every closure the parameter entry code created has already captured the
	// PARAMETER slot, which is the whole point: the body's later writes go to the copy, and
	// `function f(a, b = () => a) { var a = 99; return b() }` returns 1, not 99. A body function
	// declaration's name is seeded with undefined instead (the prologue hoist above already did that);
	// hoistFuncDecls, which runs after the boxing below, stores the closure into the body slot.
	// paramNames drives the iteration so the emitted copies are in a deterministic order.
	for _, name := range paramNames {
		sh, ok := fc.bodyVarShadow[name]
		if !ok {
			continue
		}
		if !sh.isFn {
			fc.emitLoadSlot(sh.bodySlot, sh.paramSlot) // box-aware: an entry-time closure may have boxed the param
		}
		fc.locals[name] = sh.bodySlot
	}
	if fc.argShadow != nil {
		// Parameter entry is done (defaults read the arguments OBJECT at paramSlot); the body now sees the
		// distinct `let/const arguments` binding. Switch "arguments" to the shadow slot and mark it lexical.
		fc.locals["arguments"] = fc.argShadow.bodySlot
		if fc.lexical == nil {
			fc.lexical = map[string]bool{}
		}
		fc.lexical["arguments"] = true
		if fc.argShadow.isConst {
			if fc.constNames == nil {
				fc.constNames = map[string]bool{}
			}
			fc.constNames["arguments"] = true
		}
	}
	// The parameter entry above ran with lexEnv = the param env enterParamEnv pushed; OpExitParamScope
	// now moves lexEnv back to the varEnv (the function env), so the body no longer sees it.
	if split {
		fc.e.Emit(bytecode.OpExitParamScope, 0, 0, 0)
	}
	// Conservative closure capture: box ALL locals now that every slot holds its bound value (params,
	// hoists, destructuring) — and only NOW mark them captured, so the parameter entry code above
	// accessed them as plain slots. A captured local's register then holds a KindBox the closures share;
	// the body's accesses route through emitLoadVar/emitStoreVar (→ OpGetBox/OpSetBox). This runs BEFORE
	// hoistFuncDecls so a hoisted function declaration capturing one of them reads the box. A leaf
	// function (no nested function) boxes nothing — unchanged.
	// A mapped-arguments function's formal slots are boxed so arguments[i] can SHARE the binding box.
	// Mark them captured (the body routes through OpGetBox/OpSetBox) and box them in the prologue. On
	// the register-call path makeArguments pre-boxes the slot (sharing it with the index) and the prologue
	// OpBoxLocal is a no-op (it is idempotent); on the construct / vm.Call / generator paths the prologue
	// boxes them here (those build an unmapped arguments object, so there is no alias to preserve).
	if mappedArgs {
		for _, slot := range mappedParamSlots {
			if slot != bytecode.ArgUnmapped {
				fc.captured[slot] = true
			}
		}
	}
	if boxLocals {
		for name, slot := range fc.locals {
			if fc.nameBoxed(name) {
				fc.captured[slot] = true
			}
		}
	}
	if boxLocals || mappedArgs {
		// Block lexicals are boxed at block entry; slots boxed before param entry already are. A run of
		// consecutive slots is one OpBoxLocals.
		for slot := uint16(0); slot < fc.blockLexBase; {
			n := uint16(0)
			for slot+n < fc.blockLexBase && fc.captured[slot+n] && !preBoxed[slot+n] {
				n++
			}
			switch n {
			case 0:
				slot++
				continue
			case 1:
				fc.e.Emit(bytecode.OpBoxLocal, slot, 0, 0)
			default:
				fc.e.Emit(bytecode.OpBoxLocals, slot, n, 0)
			}
			slot += n
		}
	}
	// Direct-eval: publish this env-mode function's (now-boxed) function-scope bindings into its
	// activation env, so an eval / env-resolved descendant resolves them by name. Before OpGenStart so
	// it's part of the eager parameter-instantiation prologue; before hoistFuncDecls is fine — the env
	// slot aliases the binding's box, whose value hoistFuncDecls fills in place.
	var envShapeIdx, bodyVarShapeIdx uint32
	if fc.envMode() {
		if split {
			// FDI bodyVarEnv: publish the PARAMETER bindings into the function env (OpEnvPublish reads the
			// EnvShapeIdx = the param-scope shape), then enter a fresh body var env holding the body's var/
			// function declarations (OpEnterBodyEnv) — so a body `var x` is distinct from a same-named binding
			// the param-default eval / a captured nested arrow sees in the function env.
			envShapeIdx, bodyVarShapeIdx = fc.buildSplitEnvAndPublish(paramScopeNames)
		} else {
			envShapeIdx = fc.buildEnvAndPublish(true)
		}
		// An eval-owner inside a class publishes the in-scope per-evaluation private keys into its env
		// (forcing their capture as upvalues), so a direct eval here resolves `this.#x` to the same key
		// via OpGetEnvName — the keys are otherwise only captured upvalues, invisible to the separately
		// compiled eval. The eval unit itself reads them straight from the chain (its loadPrivKey →
		// OpGetEnvName), so it does not republish.
		if fc.envRole == bytecode.EnvResolved && !c.evalEnv {
			for _, pn := range c.visiblePrivateNames() {
				kr := fc.pushTemp()
				fc.loadPrivKey(kr, pn.Source)
				fc.e.Emit(bytecode.OpEnvDefine, fc.c.propNameConst(privKeyLocal(pn.Source)), kr, 0)
				fc.popTo(kr)
			}
		}
	}
	c.hoistFuncDecls(body, fc, false, false, false) // after boxing, so a hoisted fn that captures sees the boxes
	// Length-only string-local pre-pass (lenlocal.go): now that fc.captured is final and fc.locals is
	// populated, mark each `var s = <string producer>` whose only reads are `s.length` so the body
	// compiles them as a length store + plain loads (the string is never materialized).
	fc.markLenOnlyLocals(body)
	// Scalar replacement of aggregates (sralocal.go): now that the capture set is final, mark each
	// `var/let/const p = <object/array literal>` whose only references are static field accesses so the
	// body compiles its fields into dedicated frame slots (undefined-initialized here in the prologue)
	// and its accesses into register moves — the object is never built.
	fc.markSRALocals(body, paramNames)
	// A splice that counted `sink = c;` as a dead use of c (spliceSinkSet) needs that store dropped:
	// c has no value to store. markSRALocals finds the same sinks; this makes it unconditional.
	for name := range fc.spliceSinks {
		if fc.sinkLocals == nil {
			fc.sinkLocals = map[string]bool{}
		}
		fc.sinkLocals[name] = true
	}
	if fc.suspendable {
		// Generator/async/async-generator: the entry code above (hoists, defaults, destructuring) is
		// parameter instantiation, which the spec runs eagerly at call time. OpGenStart marks its end —
		// the make* path runs the frame to here when the function is called (so a parameter error throws
		// or rejects at the call), then parks; the first resume continues into the body below.
		fc.e.Emit(bytecode.OpGenStart, 0, 0, 0)
	}
	fc.compileBody(body) // wraps the body in a using-disposal scope when it declares using resources
	if fc.ctorPos[0] != 0 {
		// Falling off a derived constructor's end returns `this`, which V8 checks at no position of its own.
		fc.popTo(fc.compileExpr(&ast.ThisExpr{}))
	}
	// Implicit `return undefined` for fall-off-the-end (and a body with no return at all).
	r := fc.pushTemp()
	fc.e.Emit(bytecode.OpLoadUndef, r, 0, 0)
	fc.e.Emit(bytecode.OpReturn, r, 0, 0)

	// An eval-owner function may reference new.target / super only inside the eval string (where the body
	// scan can't see it), so force the corresponding metadata slot to be filled when the context allows it —
	// the direct eval reads the caller's new.target / running-function (for super.x's [[HomeObject]]) from
	// there (e.g. `({ m(){ eval("super.x") } })` or `function f(){ eval("new.target") }`).
	usesNewTarget := fc.usesNewTarget || (fc.envRole == bytecode.EnvResolved && fc.newTargetOK)
	// A nested arrow that uses super (super is lexical) needs this function's funcObj for its [[HomeObject]]
	// (OpInheritHome copies it onto the arrow at closure creation), so reserve the funcObj slot even when
	// the body's own statements never mention super. evalLexicalUse descends into arrows (not other functions).
	lexSuperProp, lexSuperCall, _, _ := evalLexicalUse(body)
	// super in a PARAMETER default (`m(x = super.y)`) runs in the entry prologue, so it too needs the
	// funcObj metadata slot — scan the defaults like the body (the body scan alone misses them).
	var paramStmts []ast.Stmt
	for _, p := range params {
		if p.Default != nil {
			paramStmts = append(paramStmts, &ast.ExprStmt{X: p.Default})
		}
	}
	pProp, pCall, _, _ := evalLexicalUse(paramStmts)
	usesSuper := bodyUsesSuper(body) || lexSuperProp || lexSuperCall || bodyUsesSuper(paramStmts) || pProp || pCall ||
		(fc.envRole == bytecode.EnvResolved && fc.superPropOK)
	// An eval-owner lexically inside a class carries the visible private environment so its direct eval
	// can resolve `this.#x` to the same private element (the #names are not in the source body scan).
	var privateNames []bytecode.PrivateName
	if fc.envRole == bytecode.EnvResolved {
		privateNames = c.visiblePrivateNames()
	}
	fc.dropUnusedEnvSaves() // retract the speculative handler lexEnv saves if nothing ever moved the chain
	fc.retractTDZLoads()
	fc.keepUpvals()
	fc.flushPending()
	bytecode.Optimize(fc.e.Code(), nil)
	c.funcs[idx] = funcEntry{
		name: name, numParams: numParams, argCount: argCount, numRegs: fc.maxReg, code: fc.e.Code(),
		usesArguments: usesArguments, argumentsReg: argumentsReg, argsLenOnly: argsLenOnly,
		fastForOf:  fc.fastForOfRegions,
		mappedArgs: mappedArgs, mappedParamSlots: mappedParamSlots, simpleParams: simpleParams,
		usesSuper:         usesSuper,
		usesNewTarget:     usesNewTarget,
		derivedThisBoxReg: derivedThisBoxReg,
		hasRest:           hasRest, restReg: restReg,
		noPrototype: noPrototype,
		envRole:     fc.envRole, envShapeIdx: envShapeIdx, bodyVarShapeIdx: bodyVarShapeIdx,
		superPropOK: fc.superPropOK, superCallOK: fc.superCallOK, newTargetOK: fc.newTargetOK, argsForbidden: fc.argsForbidden,
		privateNames:   privateNames,
		strict:         fc.strict,
		upvals:         upvalSources(fc.upvals),
		selfName:       selfName,
		unitUp:         unitUp,
		source:         source,
		startPos:       start,
		positions:      c.encodeRows(fc.positions),
		holes:          c.encodeRows(fc.holes),
		evals:          c.encodeRows(fc.evals),
		thisUpval:      fc.thisUpval,
		capturedParams: capturedParams,
		inlines:        fc.inlineRuns,
	}
	c.recordClosureInfo(idx, fc)
	c.recordInlineSource(idx, fc, srcParams, srcRest, body, selfName)
	return idx
}

// upvalSources converts the compiler's upvalue entries to the FuncProto's capture descriptors.
func upvalSources(es []upvalEntry) []bytecode.UpvalSource {
	if len(es) == 0 {
		return nil
	}
	out := make([]bytecode.UpvalSource, len(es))
	for i, e := range es {
		out[i] = bytecode.UpvalSource{FromParentLocal: e.fromParentLocal, Index: e.index, ByValue: e.byValue}
	}
	return out
}

// compileGenerator compiles a `function*` body and marks its FuncProto IsGenerator (so calling it
// builds a generator object rather than running). `yield` compiles to OpYield. A `yield`/`await`
// parked inside a try keeps its handlers via the frame's own handler stack (stepFrame swaps it in),
// so try/catch is fine; try/finally still bails at the TryStmt (a separate, function-agnostic gap).
func (c *compiler) compileGenerator(name string, params []ast.Param, rest string, body []ast.Stmt) int {
	c.nextSuspendable = true
	c.nextGenerator = true
	idx := c.compileFunc(name, params, rest, body)
	c.funcs[idx].isGenerator = true
	return idx
}

// compileAsync compiles an `async function` body and marks its FuncProto IsAsync. `await` compiles
// to OpYield (the same park/resume as a generator's `yield`); calling the function returns a Promise
// the VM drives (see vm/promise.go). A try/catch around an await works — the rejection is injected at
// the await point (advanceAsync resume-with-throw) — so the catch runs.
func (c *compiler) compileAsync(name string, params []ast.Param, rest string, body []ast.Stmt) int {
	c.nextSuspendable = true
	idx := c.compileFunc(name, params, rest, body)
	c.funcs[idx].isAsync = true
	return idx
}

// compileAsyncGen compiles an `async function*` body and marks its FuncProto IsAsync AND IsGenerator.
// Its body has both `yield` (OpYield C=0) and `await` (OpYield C=1) on one parked frame; the VM's
// async-generator driver (vm/asyncgen.go) serves a queue of pending requests. The funcCompiler.asyncGen
// flag set here routes `yield*` through the async delegation lowering.
func (c *compiler) compileAsyncGen(name string, params []ast.Param, rest string, body []ast.Stmt) int {
	c.nextAsyncGen = true    // the next compileFunc's funcCompiler is this async generator's body
	c.nextSuspendable = true // ... and it can yield/await in a finally
	c.nextGenerator = true
	idx := c.compileFunc(name, params, rest, body)
	c.funcs[idx].isAsync = true
	c.funcs[idx].isGenerator = true
	return idx
}

// compileYieldStar lowers `yield* src` as the full spec delegation algorithm. Each loop step forwards
// the outer generator's last completion to the inner iterator: OpYieldStarResume calls inner.next /
// inner.throw / inner.return according to the mode register, then the inner result's value is delegated
// out via OpYieldStar — a DELEGATING yield whose resume writes both the resume value (→ sent) and the
// resume MODE (→ sent+1) so the next step forwards .next/.throw/.return correctly. When the inner
// iterator reports done, `yield* src` evaluates to its value (or, if the outer completion was a return,
// returns it from the outer generator). A missing inner throw method closes the iterator + throws (in
// OpYieldStarResume); a missing inner return method returns the forwarded value (status 1). In an async
// generator (fc.asyncGen) the inner result — a promise — is awaited before inspection.
// compileTemplateConcat compiles the desugared `+`-chain of an untagged template (chain == the X of a
// TemplateConcatOp sentinel; see parser.templateLiteral) into a single OpConcatTemplate. It ToString's
// each `${…}` substitution IN SOURCE ORDER (reusing the existing OpToString emission for the wrapper),
// leaving the N string results in consecutive registers R[base..base+N); the N+1 literal segments ride
// the constant pool as StringConst placeholders (site.SegConsts). Preserving substitution order matters:
// a side-effecting toString must run interleaved with evaluation, exactly as the pairwise `+` did.
func (fc *funcCompiler) compileTemplateConcat(chain ast.Expr) uint16 {
	segs, subExprs := flattenTemplateConcat(chain)
	segConsts := make([]uint16, len(segs))
	for i, s := range segs {
		segConsts[i] = fc.c.constIndex(value.StringConst(uint32(fc.c.stringIndex(wtf8.Encode(s)))))
	}
	siteIdx := len(fc.c.art.Concats)
	fc.c.art.Concats = append(fc.c.art.Concats, bytecode.ConcatSite{SegConsts: segConsts})
	if siteIdx > maxOperand {
		fc.c.bail("too many template literals")
	}
	base := fc.top
	for i, sub := range subExprs { // each is a UnaryExpr{TemplateToStringOp}: compiles to a string
		if len(segs[i]) > 0 {
			fc.stmtTaken() // V8 loads the segment before the substitution
		}
		fc.compileExpr(sub) // → R[base], R[base+1], … (each leaves one temp on top)
	}
	// A=dst=base (folds the result over the first substitution), B=siteIdx, C=base (subs start). The op
	// reads every substitution register before writing dst, so the dst==base aliasing is safe.
	fc.e.Emit(bytecode.OpConcatTemplate, base, uint16(siteIdx), base)
	fc.popTo(base + 1)
	return base
}

// compileTemplateLength emits `(`…${x}…`).length` WITHOUT building the concatenated string (see the
// MemberExpr intercept for the escape proof). It flattens the same `+`-chain compileTemplateConcat does,
// sums the literal segments' UTF-16 unit lengths into an accumulator, then — IN SOURCE ORDER — for each
// substitution evaluates the RAW value (`sub.X`, unwrapping the ToString wrapper so a number stays a
// number) and adds ToString(rawᵢ).length via OpToStringLength. Evaluating raw then OpToStringLength per
// sub, sequentially, reproduces the original template's observable order (eval sub0, ToString sub0, eval
// sub1, ToString sub1, …) — OpToStringLength runs ToString's side effects (an object's user toString) at
// exactly the point OpConcatTemplate's OpToString would have. Returns the accumulator with top==acc+1.
func (fc *funcCompiler) compileTemplateLength(chain ast.Expr) uint16 {
	segs, subExprs := flattenTemplateConcat(chain)
	segLen := 0
	for _, s := range segs {
		segLen += len(s) // s is []uint16 (UTF-16 code units) → len is its .length contribution
	}
	acc := fc.pushTemp()
	stmt := fc.stmtAt == fc.e.Len()+1
	fc.emitLoadNumber(acc, float64(segLen))
	if stmt {
		fc.stmtAt = fc.e.Len() + 1 // V8 has no sum to load: a statement position is still pending
	}
	for i, sub := range subExprs {
		if len(segs[i]) > 0 {
			fc.stmtTaken() // V8 loads the segment before the substitution
		}
		raw := sub.(*ast.UnaryExpr).X // unwrap the ToString wrapper → the RAW substitution value
		rraw := fc.compileExpr(raw)   // evaluate sub's side effects HERE, in source order
		rlen := fc.pushTemp()         // ToString(raw)'s side effects run at this OpToStringLength
		fc.e.Emit(bytecode.OpToStringLength, rlen, rraw, 0)
		fc.e.Emit(bytecode.OpAdd, acc, acc, rlen) // both operands are Numbers → numeric add, never concat
		fc.popTo(acc + 1)                         // drop rraw + rlen; acc is the only surviving temp
	}
	return acc
}

// compileAddStrLength emits `(a + b).length` WITHOUT building the concatenation (see the MemberExpr
// intercept for the escape proof). The two operands are evaluated in SOURCE ORDER (a's side effects
// before b's — the left temp before the right), then OpAddStrLength computes length-of(a + b): it runs
// the full JS `+` (an object operand's ToPrimitive/ToString fires observably), and a String result
// yields its UTF-16 unit count while a NUMBER result yields undefined (`.length` of a Number). The op
// reads both operand registers before writing dst, so folding the result onto the left temp (dst==rb)
// is safe; the result collapses to that single bottom temp (top==rb+1). Only the OUTER `+` folds — a
// nested `(a + b + c)`'s inner `a + b` compiles normally as a real concat (recursion is a later
// increment), so this handles exactly one `+`.
func (fc *funcCompiler) compileAddStrLength(bin *ast.BinaryExpr) uint16 {
	rb := fc.compileExpr(bin.Left)  // a: evaluate its side effects first, in source order (a fresh temp)
	rc := fc.compileExpr(bin.Right) // b: then its side effects (rc == rb+1)
	fc.e.Emit(bytecode.OpAddStrLength, rb, rb, rc)
	fc.popTo(rb + 1) // drop rc; the length folds onto rb, the only surviving temp
	return rb
}

// typeofStringLitPair matches `typeof X <cmp> "lit"` (or the mirror `"lit" <cmp> typeof X`) — exactly
// one side a non-computed `typeof` UnaryExpr and the OTHER a string literal — and returns the typeof's
// inner operand X and the literal. The caller has already checked cmp ∈ {===,!==,==,!=}. If both sides
// are typeof, or neither side is a StringLit, it does not match (a node is a UnaryExpr XOR a StringLit).
func typeofStringLitPair(n *ast.BinaryExpr) (operand ast.Expr, lit *ast.StringLit, ok bool) {
	if u, isU := n.Left.(*ast.UnaryExpr); isU && u.Op == "typeof" {
		if s, isS := n.Right.(*ast.StringLit); isS {
			return u.X, s, true
		}
	}
	if u, isU := n.Right.(*ast.UnaryExpr); isU && u.Op == "typeof" {
		if s, isS := n.Left.(*ast.StringLit); isS {
			return u.X, s, true
		}
	}
	return nil, nil, false
}

// compileTypeofIs emits `typeof X === "lit"` (negate=false) or `typeof X !== "lit"` (negate=true) as an
// integer KIND test (OpTypeofIs), evaluating X for its side effects but never materializing the
// type-name string. A bare-identifier operand routes through the typeof-safe read (an unresolvable name
// is "undefined", NOT a throw — the same non-throwing path the plain OpTypeof case uses); any other
// operand (o.p, a call, a parenthesized expr) compiles normally, keeping its real reference semantics
// (`typeof o.p` still throws when `o` is undefined). The result folds onto X's temp (top==r+1).
func (fc *funcCompiler) compileTypeofIs(operand ast.Expr, lit *ast.StringLit, negate bool) uint16 {
	var r, x uint16
	if id, isID := operand.(*ast.Ident); isID {
		fc.c.internTypeNames() // parity with the OpTypeof path; harmless (just interns the 8 names)
		var local bool
		x, local = fc.forwardableSlot(operand) // a plain local is read in place
		r = fc.pushTemp()
		if !local {
			x = r
			if len(fc.withScopes) > 0 {
				fc.withReadTypeof(r, id.Name) // a `with` body: the with-object(s) first
			} else {
				fc.emitLoadVarTypeof(r, id.Name) // unresolvable → undefined, no ReferenceError
			}
		}
	} else {
		r = fc.compileExpr(operand)
		x = r
	}
	si := fc.c.typeName(wtf8.Encode(lit.Value)) // the target type-name literal, as a Strings-pool index
	fc.e.Emit(bytecode.OpTypeofIs, r, x, si)    // reads x before writing r — dst==x is safe
	if negate {
		fc.e.Emit(bytecode.OpNot, r, r, 0) // !== / != : both operands are strings, so loose ≡ strict
	}
	fc.popTo(r + 1)
	return r
}

// nullishOperand classifies an equality operand as the JS `null` literal, the free-global `undefined`
// reference, or neither. `null` is the keyword literal (*ast.NullLit) → always the null value, so it is
// ALWAYS safe to fold. `undefined` is NOT a keyword: it is a read of the global `undefined` property,
// which in ES5+ is non-writable/non-configurable, so an UNSHADOWED free-global `undefined` is always the
// undefined value — but a lexically shadowed `undefined` (`var undefined = 5`, a param, a `let`) is that
// local, NOT the undefined value, so it must NOT be treated as nullish (the same varGlobal / non-eval
// test the `String(x).length` fold uses). Returns whether the operand is the null literal and/or the
// undefined value; both false ⟺ not a nullish literal.
func (fc *funcCompiler) nullishOperand(e ast.Expr) (isNull, isUndef bool) {
	if _, ok := e.(*ast.NullLit); ok {
		return true, false
	}
	if id, ok := e.(*ast.Ident); ok && id.Name == "undefined" &&
		fc.envRole != bytecode.EnvResolved && fc.resolveVar("undefined").kind == varGlobal {
		return false, true
	}
	return false, false
}

// nullishTestPair matches `X <cmp> null|undefined` (or the mirror) where EXACTLY ONE side is a nullish
// literal (the `null` keyword or a free-global `undefined`) and the other is a general expression, and
// returns that general operand plus the kind-bitmask to test (bit k ⟺ kind k satisfies the comparison).
// For a STRICT ===/!==: `null` → {KindNull}, `undefined` → {KindUndefined} (strict distinguishes them).
// For a LOOSE ==/!=: either literal → {KindNull, KindUndefined, KindBitUndetectable} (null == undefined,
// and each is == only to null/undefined and an undetectable object — never to 0, "", false, or another
// object). If BOTH sides are nullish (e.g.
// `null == undefined`), it does not match — that rare case falls through to normal compile.
func (fc *funcCompiler) nullishTestPair(n *ast.BinaryExpr, strict bool) (operand ast.Expr, mask uint16, ok bool) {
	ln, lu := fc.nullishOperand(n.Left)
	rn, ru := fc.nullishOperand(n.Right)
	lNullish, rNullish := ln || lu, rn || ru
	if lNullish == rNullish {
		return nil, 0, false // both nullish or neither: no fold
	}
	var operandIsNull bool // whether the NULLISH side is the null literal (vs the undefined value)
	if lNullish {
		operand, operandIsNull = n.Right, ln
	} else {
		operand, operandIsNull = n.Left, rn
	}
	switch {
	case !strict:
		mask = (uint16(1) << value.KindUndefined) | (uint16(1) << value.KindNull) | (uint16(1) << value.KindBitUndetectable)
	case operandIsNull:
		mask = uint16(1) << value.KindNull
	default:
		mask = uint16(1) << value.KindUndefined
	}
	return operand, mask, true
}

// compileNullishTest emits `X === null|undefined` (negate=false) or `X !== null|undefined` (negate=true)
// as a KIND-set test (OpNullishTest) — no null/undefined operand is materialized and no equality service
// runs. X is compiled normally (its side effects run in place, and a bare unbound-global operand still
// throws ReferenceError just as a real `x === null` would — this is NOT the typeof-safe read). The
// result folds onto X's temp (top==r+1). mask is the kind-bitmask from nullishTestPair.
func (fc *funcCompiler) compileNullishTest(operand ast.Expr, mask uint16, negate bool) uint16 {
	x, ok := fc.forwardableSlot(operand) // a plain local is read in place
	if !ok {
		x = fc.compileExpr(operand)
		fc.popTo(x)
	}
	r := fc.pushTemp()
	fc.e.Emit(bytecode.OpNullishTest, r, x, mask) // reads x before writing r — dst==x is safe
	if negate {
		fc.e.Emit(bytecode.OpNot, r, r, 0) // !== / != : negate the kind-set membership
	}
	fc.popTo(r + 1)
	return r
}

// compileStrCallLength emits `String(x).length` WITHOUT building the string on the intrinsic fast
// path (see the MemberExpr intercept for the escape proof + soundness conditions). arg is the single
// call argument (nil for `String()` → x = undefined). It is evaluated first (its side effects, in
// source order), then OpStrCallLen computes String_binding(x).length: it resolves the CURRENT global
// named "String" and, only if that is still %String% AND x is not a Symbol, folds to
// ToString(x).length (no call, no alloc); otherwise it runs the real call and reads `.length`. C is
// the "String" name const (a global-resolution index). The op reads x before writing dst, so folding
// the result onto x's temp (dst==xreg) is safe; top==xreg+1. pos is the call's.
func (fc *funcCompiler) compileStrCallLength(arg ast.Expr, pos ast.Pos) uint16 {
	var xreg uint16
	if arg == nil {
		xreg = fc.pushTemp()
		fc.e.Emit(bytecode.OpLoadUndef, xreg, 0, 0)
	} else {
		xreg = fc.compileExpr(arg)
	}
	fc.inlineRunAt(uint32(pos), bytecode.NoArrayMethod, false, bytecode.InlineString, func() {
		fc.e.Emit(bytecode.OpStrCallLen, xreg, xreg, fc.c.propNameConst("String"))
	})
	fc.popTo(xreg + 1)
	return xreg
}

// compileStrCall emits `String(x)` used AS A VALUE, folded to ToString(x) — skipping the constructor
// call frame — on the intrinsic fast path (see the CallExpr intercept for the soundness conditions).
// arg is the single call argument (nil for `String()` → x = undefined). It is evaluated first (its
// side effects, in source order), then OpStrCall computes String_binding(x): it resolves the CURRENT
// global named "String" and, only if that is still %String% AND x is not a Symbol, folds to ToString(x)
// (no call frame; the string is still built); otherwise it runs the real call. C is the "String" name
// const. The op reads x before writing dst, so folding the result onto x's temp (dst==xreg) is safe;
// top==xreg+1.
func (fc *funcCompiler) compileStrCall(arg ast.Expr) uint16 {
	var xreg uint16
	if arg == nil {
		xreg = fc.pushTemp()
		fc.e.Emit(bytecode.OpLoadUndef, xreg, 0, 0)
	} else {
		xreg = fc.compileExpr(arg)
	}
	fc.inlineRun(bytecode.NoArrayMethod, false, bytecode.InlineString, func() {
		fc.e.Emit(bytecode.OpStrCall, xreg, xreg, fc.c.propNameConst("String"))
	})
	fc.popTo(xreg + 1)
	return xreg
}

// compileNumCall emits `Number(x)` used AS A VALUE, folded to ToNumber(x) — skipping the constructor
// call frame — on the intrinsic fast path (see the CallExpr intercept for the soundness conditions).
// arg is the single call argument (NEVER nil: 0-arg `Number()` is +0, not ToNumber(undefined)=NaN, so
// the intercept never folds it). It is evaluated first (its side effects, in source order), then
// OpNumCall computes Number_binding(x): it resolves the CURRENT global named "Number" and, only if that
// is still %Number% AND x is not a BigInt, folds to ToNumber(x) (no call frame); otherwise it runs the
// real call. C is the "Number" name const. The op reads x before writing dst, so folding the result
// onto x's temp (dst==xreg) is safe; top==xreg+1. Mirrors compileStrCall.
func (fc *funcCompiler) compileNumCall(arg ast.Expr) uint16 {
	xreg := fc.compileExpr(arg)
	fc.inlineRun(bytecode.NoArrayMethod, false, bytecode.InlineNumber, func() {
		fc.e.Emit(bytecode.OpNumCall, xreg, xreg, fc.c.propNameConst("Number"))
	})
	fc.popTo(xreg + 1)
	return xreg
}

// mathUnaryOp maps a Math method name to its fold opcode, ok=false for a non-foldable name (max/min have
// their own 2-arg ops; every other method falls through to a normal call).
func mathUnaryOp(name string) (bytecode.Op, bool) {
	switch name {
	case "floor":
		return bytecode.OpMathFloor, true
	case "ceil":
		return bytecode.OpMathCeil, true
	case "trunc":
		return bytecode.OpMathTrunc, true
	case "abs":
		return bytecode.OpMathAbs, true
	case "sqrt":
		return bytecode.OpMathSqrt, true
	case "round":
		return bytecode.OpMathRound, true
	}
	return 0, false
}

// mathBinaryOp maps a 2-arg Math method name to its fold opcode, ok=false otherwise. Only max/min fold:
// they are the exact float max/min (spec ±0/NaN handling matched by the lowering + math.Max/math.Min).
func mathBinaryOp(name string) (bytecode.Op, bool) {
	switch name {
	case "max":
		return bytecode.OpMathMax, true
	case "min":
		return bytecode.OpMathMin, true
	}
	return 0, false
}

// compileNsMethod2 emits a two-argument namespace-method call `Namespace.method(a,b)` as a method-call
// FRAME [this=R[base], fn=R[base+1], a=R[base+2], b=R[base+3]] at base, then op(dst=base, base) — the
// 2-arg analog of compileNsMethod1. The receiver, the method GET (normal inline IC), and both arguments
// evaluate in source order. The op guards fn===the intrinsic AND both args Numbers → inline fold, else
// the real fn(a,b) call (this=Namespace). Used by the Math.max(a,b)/Math.min(a,b) folds. The op reads
// base..base+3 before writing base; the result folds onto base and top==base+1.
func (fc *funcCompiler) compileNsMethod2(m *ast.MemberExpr, arg0, arg1 ast.Expr, op bytecode.Op) uint16 {
	base := fc.top
	this := fc.compileExpr(m.Obj) // Namespace → base (this)
	if this != base {
		fc.c.bail("%s fold: receiver register mismatch", m.Key)
	}
	fn := fc.pushTemp() // base+1
	row, hasRow := methodGuardRowForOp(op)
	fc.emitMethodResolve(fn, this, m, row, hasRow) // fn = Namespace.method (probe, else inline IC)
	a := fc.compileExpr(arg0)                      // base+2
	if a != base+2 {
		fc.c.bail("%s fold: arg0 register mismatch", m.Key)
	}
	b := fc.compileExpr(arg1) // base+3
	if b != base+3 {
		fc.c.bail("%s fold: arg1 register mismatch", m.Key)
	}
	fc.e.Emit(op, base, base, 0)
	fc.popTo(base + 1)
	return base
}

// compileNsMethod1 emits a single-argument namespace-method call `Namespace.method(x)` as a method-call
// FRAME [this=Namespace, fn=Namespace.method, x] at base, then op(dst=base, base) — mirroring the ordinary
// non-computed member-call compilation so the receiver, the method GET (normal inline IC), and the argument
// all evaluate in source order. The op then guards fn===the intrinsic → inline fold, else the real fn(x)
// call (this=Namespace). Used by the Math.<m>(x), Array.isArray(x), and Number.isInteger(x) folds. The op
// reads base..base+2 before writing base; the result folds onto base and top==base+1.
func (fc *funcCompiler) compileNsMethod1(m *ast.MemberExpr, arg ast.Expr, op bytecode.Op) uint16 {
	base := fc.top
	this := fc.compileExpr(m.Obj) // Namespace → base (this)
	if this != base {
		fc.c.bail("%s fold: receiver register mismatch", m.Key)
	}
	fn := fc.pushTemp() // base+1
	row, hasRow := methodGuardRowForOp(op)
	fc.emitMethodResolve(fn, this, m, row, hasRow) // fn = Namespace.method (probe, else inline IC)
	x := fc.compileExpr(arg)                       // base+2
	if x != base+2 {
		fc.c.bail("%s fold: argument register mismatch", m.Key)
	}
	fc.e.Emit(op, base, base, 0)
	fc.popTo(base + 1)
	return base
}

// mapReduceStable reports whether an expression is safe to evaluate EARLY (before the map call runs) as
// the `a.map(f).reduce(h, init)` fold's h or init operand — i.e. it is BOTH effect-free to evaluate AND
// value-stable regardless of any side effect map's callback performs. A function/arrow literal qualifies:
// evaluating it runs no user code and yields a fresh closure whose captured bindings are by-reference, so
// it behaves identically whether created before or after map (a late-created closure would capture the
// same live bindings). A primitive literal is a compile-time constant. A bare identifier does NOT qualify:
// its value can change if a map callback reassigns the variable, which the early read would miss.
func mapReduceStable(e ast.Expr) bool {
	switch e.(type) {
	case *ast.FuncLit: // a function or arrow literal (IsArrow either way): fresh by-ref closure, no effects
		return true
	case *ast.NumberLit, *ast.StringLit, *ast.BoolLit, *ast.NullLit, *ast.BigIntLit: // primitive literals
		return true
	}
	return false
}

// mapReduceSplices reports whether the inlined map and reduce loops (arraymethod.go) would splice BOTH
// callbacks of `a.map(f).reduce(h, init)`: f a literal or declared function the loop splices, h a
// literal it splices. The chain then compiles as the two loops, with no call at all per element, in
// place of OpMapReduce, whose exit runs both callbacks from Go (vm.mapReduceFold: a fused two-pass
// loop, or for a sloppy callback the real chain) -- one Go-driven entry per callback per element.
// Either callback not spliceable keeps OpMapReduce, which then still avoids the intermediate array.
func (fc *funcCompiler) mapReduceSplices(f, h ast.Expr) bool {
	if !enableArrayMapInline || fc.loopSpliceable(h) == nil {
		return false
	}
	if fc.loopSpliceable(f) != nil {
		return true
	}
	si, _ := fc.namedSpliceable(f)
	return si != nil
}

// compileMapReduce emits the `a.map(f).reduce(h, init)` fold, n the reduce call and mapCall the map
// call, as OpMapReduce over the 5-register frame [a=R[base], fnMap=R[base+1] (a.map read the normal
// inline-IC way), f=R[base+2], h=R[base+3], init=R[base+4]] at base. The receiver, the map GET, f, h, and
// init all evaluate in source order; the dispatch has validated the arguments (non-spread, and h/init
// effect-free-stable). The result lands in base and top==base+1.
//
// The op sets a flag when its guards held and it folded. Otherwise the real chain after it runs: r =
// fnMap.call(a, f), then r.reduce(h, init), each call and the read at its own position, as the unfused
// code has them. The op's C holds the offsets of the chain's two calls, which a callback the fold calls
// reports its caller at (see OpMapReduce).
func (fc *funcCompiler) compileMapReduce(n, mapCall *ast.CallExpr) uint16 {
	red, mp := n.Callee.(*ast.MemberExpr), mapCall.Callee.(*ast.MemberExpr)
	base := fc.top
	a := fc.compileExpr(mp.Obj) // a → base
	if a != base {
		fc.c.bail("map.reduce fold: receiver register mismatch")
	}
	fn := fc.pushTemp() // base+1
	fc.e.Emit(bytecode.OpMov, fn, a, 0)
	fc.emitMethodGet(fn, fn, mp)                             // fnMap = a.map (inline IC)
	if fr := fc.compileExpr(mapCall.Args[0]); fr != base+2 { // f → base+2
		fc.c.bail("map.reduce fold: f register mismatch")
	}
	if hr := fc.compileExpr(n.Args[0]); hr != base+3 { // h → base+3
		fc.c.bail("map.reduce fold: h register mismatch")
	}
	if ir := fc.compileExpr(n.Args[1]); ir != base+4 { // init → base+4
		fc.c.bail("map.reduce fold: init register mismatch")
	}
	g := fc.pushTemp() // base+5
	op := fc.e.Emit(bytecode.OpMapReduce, g, base, 0)
	jFolded := fc.e.Emit(bytecode.OpJumpIfTrue, 0, g, 0)
	mapAt := fc.here()
	restore := fc.markPoint(mapCall.Pos)
	fc.e.Emit(bytecode.OpCall, base, base, 1) // r = a.map(f) → base
	restore()
	fc.e.Emit(bytecode.OpMov, base+2, base+3, 0)
	fc.e.Emit(bytecode.OpMov, base+3, base+4, 0)
	fc.emitMethodGet(fn, base, red)
	reduceAt := fc.here()
	fc.e.Emit(bytecode.OpCall, base, base, 2) // r.reduce(h, init) → base
	fc.e.PatchTarget(jFolded, fc.here())
	if reduceAt-op > 0xff {
		fc.c.bail("map.reduce fold: chain too long")
	}
	fc.e.Patch(op, bytecode.OpMapReduce, g, base, uint16(mapAt-op)|uint16(reduceAt-op)<<8)
	fc.popTo(base + 1)
	return base
}

// flattenTemplateConcat unwinds the strictly left-leaning `+`-chain the parser builds for a template
// (`((((seg0 + ToStr(sub0)) + seg1) + ToStr(sub1)) + …) + segN`) into its N+1 literal segments and N
// substitution nodes (each the UnaryExpr{TemplateToStringOp} wrapper, kept intact so compileExpr does
// the ToString). The chain shape is entirely parser-controlled, so a malformed shape is a compiler bug.
func flattenTemplateConcat(e ast.Expr) (segs [][]uint16, subs []ast.Expr) {
	var revSegs [][]uint16
	var revSubs []ast.Expr
	isSeg := []bool{} // records seg-vs-sub in reverse order
	for {
		if sl, ok := e.(*ast.StringLit); ok { // bottom of the chain: seg0
			revSegs = append(revSegs, sl.Value)
			isSeg = append(isSeg, true)
			break
		}
		be := e.(*ast.BinaryExpr) // parser guarantees a `+`
		switch r := be.Right.(type) {
		case *ast.StringLit:
			revSegs = append(revSegs, r.Value)
			isSeg = append(isSeg, true)
		default: // a UnaryExpr{TemplateToStringOp} substitution
			revSubs = append(revSubs, r)
			isSeg = append(isSeg, false)
		}
		e = be.Left
	}
	// Reverse into source order, de-interleaving segments from substitutions.
	si, ui := len(revSegs)-1, len(revSubs)-1
	for i := len(isSeg) - 1; i >= 0; i-- {
		if isSeg[i] {
			segs = append(segs, revSegs[si])
			si--
		} else {
			subs = append(subs, revSubs[ui])
			ui--
		}
	}
	return segs, subs
}

func (fc *funcCompiler) compileYieldStar(n *ast.YieldExpr) uint16 {
	getC := uint16(0)
	if fc.asyncGen {
		getC = 1 // async delegation: get the async iterator (Symbol.asyncIterator, else sync-wrapped)
	}

	rsrc := fc.compileExpr(n.Arg) // base — also the yield* expression's result register
	iter := fc.pushTemp()
	// V8 gives the iteration no position of its own: getting the iterator and calling its methods
	// fail at the operand's, so a call or a member access is where CallPrinter finds the yield*
	// (YieldExpr.ArgPos), and anything else is at the statement.
	fc.e.Emit(bytecode.OpGetIterator, iter, rsrc, getC)
	// GetIterator caches [[NextMethod]] (fetched ONCE here): every inner step reuses it (a `next` getter
	// must not re-run). throw/return are still fetched on demand. MUST be iter+1 (OpYieldStarResume reads it).
	nextM := fc.pushTemp()
	fc.e.Emit(bytecode.OpGetProp, nextM, iter, fc.c.propNameConst("next"))
	sent := fc.pushTemp()   // resume value forwarded to the inner step; undefined to start
	mode := fc.pushTemp()   // resume mode (0 next / 1 throw / 2 return); MUST be sent+1
	res := fc.pushTemp()    // the inner result (a promise in an async generator)
	status := fc.pushTemp() // OpYieldStarResume status; MUST be res+1
	fc.e.Emit(bytecode.OpLoadUndef, sent, 0, 0)
	fc.loadConst(mode, value.Number(0)) // resumeNext
	loopBase := fc.top

	var jExit int // forward jump to the done/break path; patched at end

	header := fc.here()
	fc.e.Emit(bytecode.OpYieldStarResume, res, iter, sent) // res = inner step; status (res+1) set

	// status == 1 → inner had no return method: return the forwarded value (await it first when async).
	jNormal := fc.e.Emit(bytecode.OpJumpIfFalse, 0, status, 0)
	if fc.asyncGen {
		fc.e.Emit(bytecode.OpYield, res, res, 1)
	}
	fc.e.Emit(bytecode.OpReturn, res, 0, 0)
	fc.e.PatchTarget(jNormal, fc.here())

	if fc.asyncGen { // res = await inner result (an async iterator's next/throw/return returns a promise)
		// V8 awaits at the yield*, and the result check after the await fails there.
		fc.markPos(fc.e.Len(), n.Pos)
		fc.e.Emit(bytecode.OpYield, res, res, 1)
		// One instruction covers all three resumption arms because one OpYield does: yieldStarResume
		// returns status 0 for next/throw/return alike, and each arm's spec text pairs the Await with the
		// identical "If innerResult is not an Object, throw a TypeError". The arm's own pre-await test
		// (generator.go) only saw the promise, so without this a settled primitive reaches GetProp("done")
		// below, reads undefined, and the delegation loop never terminates.
		fc.e.Emit(bytecode.OpIterResultCheck, res, 0, 0)
	}
	done := fc.pushTemp()
	fc.e.Emit(bytecode.OpGetProp, done, res, fc.c.propNameConst("done"))
	jNotDone := fc.e.Emit(bytecode.OpJumpIfFalse, 0, done, 0)
	// done: the inner iterator finished. value = res.value.
	dval := fc.pushTemp()
	fc.e.Emit(bytecode.OpGetProp, dval, res, fc.c.propNameConst("value"))
	// If the outer completion was a return (mode == 2), return value from the outer generator; else the
	// yield* expression evaluates to value.
	two := fc.pushTemp()
	isRet := fc.pushTemp()
	fc.loadConst(two, value.Number(2))
	fc.e.Emit(bytecode.OpStrictEq, isRet, mode, two)
	jNotRet := fc.e.Emit(bytecode.OpJumpIfFalse, 0, isRet, 0)
	fc.e.Emit(bytecode.OpReturn, dval, 0, 0)
	fc.e.PatchTarget(jNotRet, fc.here())
	fc.e.Emit(bytecode.OpMov, rsrc, dval, 0) // yield* value = the inner return value
	jExit = fc.e.Emit(bytecode.OpJump, 0, 0, 0)
	fc.popTo(loopBase)

	fc.e.PatchTarget(jNotDone, fc.here())
	// not done: a SYNC generator does GeneratorYield(innerResult) — yields the inner RESULT OBJECT
	// itself (the spec never reads innerResult.value; genResultObject passes it through un-rewrapped on
	// the .next()/.throw()/.return() side). An ASYNC generator does AsyncGeneratorYield(IteratorValue(
	// innerResult)) — yields innerResult.value, which the async driver wraps normally. Capture the resume
	// (value → sent, mode → sent+1).
	yval := res
	if fc.asyncGen {
		yval = fc.pushTemp()
		fc.e.Emit(bytecode.OpGetProp, yval, res, fc.c.propNameConst("value"))
	}
	fc.e.Emit(bytecode.OpYieldStar, sent, yval, 0)
	fc.popTo(loopBase)
	fc.e.EmitJump(bytecode.OpJump, header, 0, 0)

	fc.e.PatchTarget(jExit, fc.here())
	fc.popTo(rsrc + 1)
	return rsrc
}

// catchBindReg is the register a catch handler binds the thrown value into (OpPushHandler's B
// operand): for a simple `catch (e)` it is e's own local slot; for a destructured `catch ({a})` /
// `catch ([a])` or a binding-less `catch {}` it is a fresh temp (destructured into the pattern's
// leaves at the catch block by emitCatchDestructure, or ignored). The temp stays reserved across the
// try body, so the caller frames the whole try in a pushTemp/popTo pair.
func (fc *funcCompiler) catchBindReg(_ *ast.TryStmt) uint16 {
	// Always a fresh temp the runtime writes the thrown value into; the binding (a simple name, a
	// pattern, or none) is applied from it at the catch block (emitCatchDestructure) — through
	// emitStoreVar, so a captured (boxed) catch param is written into its box, not over the box ref.
	return fc.pushTemp()
}

// catchParamDecls returns the binding(s) a `catch (param)` clause introduces — a simple name, a
// destructuring pattern's leaves, or none for `catch {}`. The catch parameter is scoped to the catch
// clause (S12.14_A7), so compileTry binds these via openLexScope around the catch block (a fresh slot
// from the block-lexical reserve, save/restoring any outer binding of the same name). None are const.
func catchParamDecls(n *ast.TryStmt) []lexDecl {
	if n.CatchParam != "" {
		return []lexDecl{{name: n.CatchParam}}
	}
	var decls []lexDecl
	for _, name := range patLeafNames(n.CatchPat) { // nil pattern (`catch {}`) → no decls
		decls = append(decls, lexDecl{name: name})
	}
	return decls
}

// encodeParts WTF-8-encodes a tagged template's cooked or raw UTF-16 segments into the strings stored
// in a bytecode.TemplateSite (OpTemplateObject materializes them at runtime).
func encodeParts(parts [][]uint16) []string {
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = wtf8.Encode(p)
	}
	return out
}

// invalidCookedMask returns valid verbatim, or nil when every segment is valid (the common case —
// the runtime then skips per-element undefined checks).
func invalidCookedMask(valid []bool) []bool {
	for _, v := range valid {
		if !v {
			return valid
		}
	}
	return nil
}

// emitCatchDestructure destructures the caught value (in reg) into a `catch (pattern)` binding; a
// no-op for a simple or binding-less catch.
func (fc *funcCompiler) emitCatchDestructure(n *ast.TryStmt, reg uint16) {
	if n.CatchPat != nil {
		fc.bindPattern(n.CatchPat, reg, true)
	} else if n.CatchParam != "" {
		fc.emitStoreVar(n.CatchParam, reg) // simple catch(e): e = thrown (boxes if e is captured)
	}
}

// compileTryFinally lowers `try { B } [catch (e) { C }] finally { F }`. A FINALLY handler (OpPushHandler
// C=1) intercepts any throw or return unwinding out of B/C at runtime, recording the pending completion
// in two reserved consecutive registers — kindReg (0 normal / 1 throw / 2 return) and kindReg+1 (the
// thrown / returned value) — and resuming F; F's tail re-raises that completion (OpThrow / OpReturn,
// which re-intercept an enclosing finally, so nesting composes) unless normal or F itself exits abruptly.
// A break/continue that crosses the finally reaches this same body with a completion kind of its own and
// resumes its crossing at the tail (finRegion).
func (fc *funcCompiler) compileTryFinally(n *ast.TryStmt) {
	base := fc.top
	kindReg := fc.pushTemp() // completion kind
	valReg := fc.pushTemp()  // completion value — must be kindReg+1 (the runtime writes R[reg+1])
	// The value a `return` crossing this finally carries through its body (emitReturnCrossing). Set before
	// the push: it is live into the finally, so the native tier spills it there and needs its type.
	retReg := fc.pushTemp()
	fc.e.Emit(bytecode.OpLoadUndef, retReg, 0, 0)
	region := &finRegion{kindReg: kindReg, retReg: retReg, nextKind: 3}
	hDepth := len(fc.handlerStack) // the arms resume the crossing walk here (see emitFinArms below)

	// One save serves BOTH landing pads: the catch pad and Lfin sit at the same lexEnv depth (nothing is
	// pushed between this and either OpPushHandler), and Lfin is reached three ways — a throw through
	// catchThrow, a `return` through returnThroughFinally, and normal fall-through — all of which want
	// the chain exactly where the try statement had it.
	envReg := fc.saveLexEnv()
	pushFin := fc.e.Emit(bytecode.OpPushHandler, 0, kindReg, 1) // finally handler; A patched to Lfin
	fc.pushTryHandler(true, region)                             // active over B (and C); a crossing break/continue jumps into Lfin
	if n.HasCatch {
		// An inner catch over B; a throw in C escapes to the finally handler below it.
		catchReg := fc.catchBindReg(n)
		pushCatch := fc.e.Emit(bytecode.OpPushHandler, 0, catchReg, 0)
		fc.pushTryHandler(false, nil) // a crossed catch is just discarded
		fc.compileBlock(n.Body)       // the try block is a Block (own lexical scope; may open a using-scope)
		fc.popTryHandler()            // the catch is gone in C
		fc.e.Emit(bytecode.OpPopHandler, 0, 0, 0)
		jSkip := fc.e.Emit(bytecode.OpJump, 0, 0, 0)
		fc.e.PatchTarget(pushCatch, fc.here())
		fc.restoreLexEnv(envReg)                            // the throw came from an unknown depth inside B
		restoreCatch := fc.openLexScope(catchParamDecls(n)) // catch param scoped to the clause
		fc.emitCatchDestructure(n, catchReg)
		// The catch PARAMETER lives in this clause scope, not in the body's block, so the body's own
		// openBlockEnv never published it: `try { throw 8 } catch (e) { eval("e") }` threw
		// ReferenceError, and with an outer `var e` in scope the eval silently read THAT one instead.
		// Pushed after the destructure so it aliases the bound boxes. Emits nothing unless the body
		// directly contains an eval.
		closeCatchEnv := fc.openBlockEnv(n.CatchBody, catchParamDecls(n))
		fc.compileBlock(n.CatchBody) // the catch block is a Block nested in the catch-param scope
		closeCatchEnv()
		restoreCatch()
		fc.e.PatchTarget(jSkip, fc.here())
	} else {
		fc.compileBlock(n.Body)
	}
	fc.popTryHandler()                        // the finally is not under itself
	fc.e.Emit(bytecode.OpPopHandler, 0, 0, 0) // normal completion: pop the finally handler
	fc.loadConst(kindReg, value.Number(0))    // completion kind = normal
	fc.e.PatchTarget(pushFin, fc.here())      // Lfin — a throw/return unwind lands here, completion already set
	for _, j := range region.entries {
		fc.e.PatchTarget(j, fc.here()) // …and so does a break/continue that crossed this finally
	}
	fc.restoreLexEnv(envReg) // …from an unknown depth in B/C; the finally body runs at the try's own
	fc.emitFinallyCptn(func() { fc.compileBlock(n.Finally) })
	// Re-raise the pending completion at the finally's tail: throw (1) / return (2) / fall through (normal).
	tailTop := fc.top
	one := fc.pushTemp()
	t := fc.pushTemp()
	fc.loadConst(one, value.Number(1))
	fc.e.Emit(bytecode.OpStrictEq, t, kindReg, one)
	jNotThrow := fc.e.Emit(bytecode.OpJumpIfFalse, 0, t, 0)
	fc.e.Emit(bytecode.OpThrow, valReg, 1, 0) // a rethrow: the throw keeps its site
	fc.e.PatchTarget(jNotThrow, fc.here())
	fc.loadConst(one, value.Number(2))
	fc.e.Emit(bytecode.OpStrictEq, t, kindReg, one)
	jNotReturn := fc.e.Emit(bytecode.OpJumpIfFalse, 0, t, 0)
	fc.e.Emit(bytecode.OpReturn, valReg, 0, 0)
	fc.e.PatchTarget(jNotReturn, fc.here())
	fc.popTo(tailTop) // the re-raise's compare temps are done with; kindReg/valReg/envReg stay live
	// …and, past normal/throw/return, one arm per break/continue that crossed this finally: it resumes
	// the crossing the jump site suspended (the handlers still to leave, the env chain, the pad).
	// popTryHandler already ran, so fc.handlerStack is truncated to the handlers BELOW this finally —
	// exactly what emitCrossing needs to resume at — and fc.envBlockDepth is this try's own depth, which
	// is where Lfin's restoreLexEnv left the runtime chain.
	if len(fc.handlerStack) != hDepth {
		fc.c.bail("finally arms: handler stack moved") // unreachable: popTryHandler ran above
	}
	fc.emitFinArms(region)
	fc.popTo(base)
}

// hoistedFunc is hoistModuleFuncsEarly's record of what it already did with one of a module's top-level
// function declarations: idx is its already-compiled bytecode.Artifact function index (compileFunc et al
// run exactly once per declaration, never twice), and emitted marks whether the MakeFunc + store already
// ran too (true) or is still owed by hoistFuncDecls's ordinary post-import pass (false — the declaration
// closes over one of this module's own imports, so its OpMakeFunc must wait for OpAliasImport).
type hoistedFunc struct {
	idx     int
	emitted bool
}

// topLevelFuncDecl unwraps a direct top-level module-body statement to the FuncDecl it hoists — itself
// for a bare `function f(){}`, or the wrapped declaration for `export [default] function f(){}` — or nil
// for anything else. Restricted to statements that are ALREADY textually at the top level: an Annex-B
// block-nested function's value is not known until its block runs, so it is never early-publishable (see
// hoistModuleFuncsEarly) and stays on hoistFuncDecls's ordinary recursive path regardless of imports.
func topLevelFuncDecl(st ast.Stmt) *ast.FuncDecl {
	switch n := st.(type) {
	case *ast.FuncDecl:
		return n
	case *ast.ExportDecl:
		if fd, ok := n.Decl.(*ast.FuncDecl); ok {
			return fd
		}
	}
	return nil
}

// importLocalRegs collects the <main> register index of every name one of body's own top-level import
// declarations binds (importLocals) — the set hoistModuleFuncsEarly checks a hoisted function's upvalues
// against. fc.locals already has every import's slot by this point (collectDecls runs first).
func importLocalRegs(body []ast.Stmt, fc *funcCompiler) map[uint16]bool {
	regs := map[uint16]bool{}
	for _, st := range body {
		imp, ok := st.(*ast.ImportDecl)
		if !ok {
			continue
		}
		for _, name := range importLocals(imp) {
			if reg, ok := fc.locals[name]; ok {
				regs[reg] = true
			}
		}
	}
	return regs
}

// funcCapturesAny reports whether any of upvals is a direct capture (FromParentLocal) of one of the
// parent's local registers in regs.
func funcCapturesAny(upvals []bytecode.UpvalSource, regs map[uint16]bool) bool {
	for _, uv := range upvals {
		if uv.FromParentLocal && regs[uv.Index] {
			return true
		}
	}
	return false
}

// compileHoistedFuncBody compiles a hoisted function declaration's body — selecting the async/generator
// variant — and returns its bytecode.Artifact function index. Shared by hoistFuncDecls and
// hoistModuleFuncsEarly so a module's early (pre-import) and late (post-import) hoisting passes run the
// exact same compilation exactly once per declaration.
func (c *compiler) compileHoistedFuncBody(n *ast.FuncDecl) int {
	c.nextEnvRole = c.envRoles[n] // direct-eval Environment Record role (EnvNone if absent)
	c.nextSource = n.Source       // [[SourceText]] for Function.prototype.toString
	c.nextEntry = n.StartPos
	// An anonymous `export default function(){}` binds the synthetic local "*default*" but its .name
	// is "default" (NamedEvaluation): name the function "default", store to the "*default*" binding.
	fnName := n.Name
	if fnName == "*default*" {
		fnName = "default"
	}
	switch {
	case n.IsAsync && n.IsGenerator:
		return c.compileAsyncGen(fnName, n.Params, n.Rest, n.Body)
	case n.IsAsync:
		return c.compileAsync(fnName, n.Params, n.Rest, n.Body)
	case n.IsGenerator:
		return c.compileGenerator(fnName, n.Params, n.Rest, n.Body)
	default:
		return c.compileFunc(fnName, n.Params, n.Rest, n.Body)
	}
}

// emitHoistedFuncStore emits the OpMakeFunc + store for an already-compiled hoisted function declaration
// (compileHoistedFuncBody's idx) — the runtime half hoistFuncDecls and hoistModuleFuncsEarly share.
func (c *compiler) emitHoistedFuncStore(n *ast.FuncDecl, idx int, fc *funcCompiler, funcsGlobal bool) {
	mark := fc.top
	r := fc.pushTemp()
	fc.emitMakeFunc(r, idx)
	if funcsGlobal {
		fc.globalFuncs.add(n.Name)
		fc.emitGlobalStore(n.Name, r, 0) // a function declaration is var-like → global object
	} else if !fc.emitStoreVar(n.Name, r) { // local / captured-local box
		c.bail("function %q not hoisted", n.Name) // unreachable: collectDecls ran
	}
	fc.popTo(mark)
}

// hoistModuleFuncsEarly compiles every one of a module's DIRECT top-level function declarations exactly
// once and immediately EMITS (MakeFunc + store) the ones that do NOT close over one of this module's own
// import bindings — before any dependency gets a chance to run — so a circular import back into this
// module (an ancestor still mid-evaluation) observes a real callable instead of a not-yet-hoisted hole.
// See the doc above compileProgram's imports block for the motivating case and why a declaration that DOES
// close over an import is left (compiled, not yet emitted) in c.hoistState for hoistFuncDecls's ordinary
// post-import pass to publish — importRegs is exactly the set of registers such a closure would capture.
func (c *compiler) hoistModuleFuncsEarly(body []ast.Stmt, fc *funcCompiler, importRegs map[uint16]bool) {
	for _, st := range body {
		n := topLevelFuncDecl(st)
		if n == nil {
			continue
		}
		idx := c.compileHoistedFuncBody(n)
		if c.hoistState == nil {
			c.hoistState = map[*ast.FuncDecl]hoistedFunc{}
		}
		if funcCapturesAny(c.funcs[idx].upvals, importRegs) {
			c.hoistState[n] = hoistedFunc{idx: idx}
			continue
		}
		c.emitHoistedFuncStore(n, idx, fc, false) // module code: funcsGlobal is always false
		c.hoistState[n] = hoistedFunc{idx: idx, emitted: true}
	}
}

// hoistFuncDecls binds every function declaration in body before any statement runs, so the
// name is callable throughout its scope (function-declaration hoisting, including mutual
// recursion). It mirrors collectDecls's recursion into blocks and if-arms — both must visit the
// same declarations — and emits OpMakeFunc + a store into the name's (already reserved) slot.
func (c *compiler) hoistFuncDecls(body []ast.Stmt, fc *funcCompiler, funcsGlobal bool, nested, directBlock bool) {
	for _, st := range body {
		switch n := st.(type) {
		case *ast.FuncDecl:
			if nested && blockLocalFunc(c.strict, directBlock, n) {
				continue // block-LOCAL function: created at block entry by compileBlock, not hoisted here
			}
			// hoistModuleFuncsEarly already ran on this module's top-level declarations: a state entry
			// means it already compiled (and, for the "emitted" ones, already published) this exact
			// declaration — reuse its index instead of compiling a second, orphaned copy.
			if hs, ok := c.hoistState[n]; ok {
				if hs.emitted {
					continue
				}
				c.emitHoistedFuncStore(n, hs.idx, fc, funcsGlobal)
				continue
			}
			idx := c.compileHoistedFuncBody(n)
			c.emitHoistedFuncStore(n, idx, fc, funcsGlobal)
			if !nested && !funcsGlobal {
				fc.noteDeclFunc(n, idx)
			}
			if !nested && funcsGlobal {
				c.noteGlobalFunc(n.Name, idx)
			}
		// A function declaration NESTED in a block / if / loop / try / switch is hoisted to the enclosing
		// function scope only in SLOPPY mode (Annex B B.3.3 legacy semantics). In strict mode such a
		// declaration is block-scoped (or, in a non-block statement position, a SyntaxError), so it is NOT
		// hoisted out — `{ function f() {} }` does not make `f` visible after the block.
		// A strict block function is not yet bound block-LOCALLY either (so it isn't callable
		// inside the block) — no test exercises that; add a per-block function hoist when one does.
		case *ast.BlockStmt:
			if !c.strict {
				c.hoistFuncDecls(n.Body, fc, funcsGlobal, true, true)
			}
		case *ast.IfStmt:
			if !c.strict {
				c.hoistFuncDecls([]ast.Stmt{n.Then}, fc, funcsGlobal, true, false)
				if n.Else != nil {
					c.hoistFuncDecls([]ast.Stmt{n.Else}, fc, funcsGlobal, true, false)
				}
			}
		case *ast.TryStmt:
			if !c.strict {
				c.hoistFuncDecls(n.Body, fc, funcsGlobal, true, true)
				if n.HasCatch {
					c.hoistFuncDecls(n.CatchBody, fc, funcsGlobal, true, true)
				}
				c.hoistFuncDecls(n.Finally, fc, funcsGlobal, true, true)
			}
		case *ast.WhileStmt:
			if !c.strict {
				c.hoistFuncDecls([]ast.Stmt{n.Body}, fc, funcsGlobal, true, false)
			}
		case *ast.DoWhileStmt:
			if !c.strict {
				c.hoistFuncDecls([]ast.Stmt{n.Body}, fc, funcsGlobal, true, false)
			}
		case *ast.ForStmt:
			if !c.strict {
				c.hoistFuncDecls([]ast.Stmt{n.Body}, fc, funcsGlobal, true, false)
			}
		case *ast.ForOfStmt:
			if !c.strict {
				c.hoistFuncDecls([]ast.Stmt{n.Body}, fc, funcsGlobal, true, false)
			}
		case *ast.ForInStmt:
			if !c.strict {
				c.hoistFuncDecls([]ast.Stmt{n.Body}, fc, funcsGlobal, true, false)
			}
		case *ast.LabeledStmt:
			if !c.strict {
				c.hoistFuncDecls([]ast.Stmt{n.Body}, fc, funcsGlobal, true, false)
			}
		case *ast.WithStmt:
			if !c.strict {
				c.hoistFuncDecls([]ast.Stmt{n.Body}, fc, funcsGlobal, true, false)
			}
		case *ast.SwitchStmt:
			if !c.strict {
				for _, cs := range n.Cases {
					c.hoistFuncDecls(cs.Body, fc, funcsGlobal, true, true)
				}
			}
		case *ast.ExportDecl:
			// `export [default] function f(){}` hoists like a bare function declaration.
			if n.Decl != nil {
				c.hoistFuncDecls([]ast.Stmt{n.Decl}, fc, funcsGlobal, false, false)
			}
		}
	}
}

// declareName reserves a binding for name: a global var at script level, otherwise a fresh local
// register slot (deduped — a redeclared name reuses its slot). The hoist for one declared name,
// shared by simple and destructured bindings.
func (c *compiler) declareName(name string, fc *funcCompiler, funcsGlobal bool) {
	if funcsGlobal {
		fc.addGlobalVar(name)
		return
	}
	if _, dup := fc.locals[name]; dup {
		fc.declareBodyVarShadow(name, false) // FDI step 28: a body binding over a parameter is a distinct one
		return
	}
	if int(fc.tempBase) >= maxOperand {
		c.bail("too many locals")
	}
	fc.locals[name] = fc.tempBase
	fc.tempBase++
}

// collectPatNames hoists every name a binding pattern declares — the IdentPat leaves of an object/
// array pattern (recursing through nesting) plus a rest name. Member leaves never appear in a
// binding pattern (only in assignment patterns), so they are not reached here.
func (c *compiler) collectPatNames(pat ast.Pat, fc *funcCompiler, funcsGlobal bool) {
	switch p := pat.(type) {
	case *ast.IdentPat:
		c.declareName(p.Name, fc, funcsGlobal)
	case *ast.ObjectPat:
		for _, prop := range p.Props {
			c.collectPatNames(prop.Value, fc, funcsGlobal)
		}
		if p.Rest != "" {
			c.declareName(p.Rest, fc, funcsGlobal)
		}
	case *ast.ArrayPat:
		for _, el := range p.Elems {
			if el.Pat != nil {
				c.collectPatNames(el.Pat, fc, funcsGlobal)
			}
		}
		if p.Rest != "" {
			c.declareName(p.Rest, fc, funcsGlobal)
		}
		if p.RestPat != nil {
			c.collectPatNames(p.RestPat, fc, funcsGlobal)
		}
	}
}

// collectDecls assigns a register slot to every name declared by a var/let/const in body,
// recursing into the nested blocks and if-arms a statement can hold (var is function-scoped,
// so a declaration anywhere in the function reserves a slot up front). It sets fc.tempBase to
// the number of distinct names. A destructuring binding's leaf names are hoisted via
// collectPatNames. funcsGlobal is set at script (main) level, where function declarations are
// global bindings rather than local slots.
// directBlock is true when `body` is a real block / switch-case statement list (so a sloppy plain
// function declaration directly in it is block-lexical — Annex B B.3.2); false for the function top and
// for synthetic single-statement positions (if-arm, unbraced loop body), where such a declaration stays
// function-hoisted. Must stay in lock-step with hoistFuncDecls and blockLexDecls.
func (c *compiler) collectDecls(body []ast.Stmt, fc *funcCompiler, funcsGlobal bool, nested, directBlock bool) {
	for _, st := range body {
		switch n := st.(type) {
		case *ast.VarDecl:
			lexical := n.Kind != "var" // let / const get TDZ semantics
			isConst := n.Kind == "const"
			for _, b := range n.Bindings {
				if nested && lexical {
					// A let/const inside a nested block is block-scoped: reserve a slot count here
					// (compileBlock allocates and binds it), don't make it a function-scope local.
					fc.lexReserve += uint16(len(patLeafNames(b.Target)))
					continue
				}
				ip, ok := b.Target.(*ast.IdentPat)
				if !ok {
					// A script-level let/const destructuring pattern: its leaves are global LEXICALS (on
					// the lexical record), so markPatLexical declares them — do NOT collectPatNames, which
					// would also bind them as global vars on the global object. A var pattern collects
					// normally.
					// In eval code they are eval-scoped instead, locals like the identifier form's below.
					evalLexical := lexical && (c.evalCode || c.evalEnv)
					if lexical && funcsGlobal && !evalLexical {
						c.markPatLexical(b.Target, fc, funcsGlobal)
						if isConst {
							c.markPatConst(b.Target, fc, funcsGlobal)
						}
						continue
					}
					global := funcsGlobal && !evalLexical
					c.collectPatNames(b.Target, fc, global) // a destructuring binding's leaf names
					if lexical {
						c.markPatLexical(b.Target, fc, global)
					}
					if isConst {
						c.markPatConst(b.Target, fc, global)
					}
					continue
				}
				// A script-level var is a global binding (so nested functions see it, no closure);
				// redeclaration is allowed, hence dedup rather than bail. A nested-function var is
				// a local register. A script-level let/const is a global lexical (TDZ-bound at entry),
				// kept out of globalVars so it is not pre-bound to undefined. In eval code (INDIRECT
				// c.evalCode OR DIRECT c.evalEnv), though, top-level let/const are eval-scoped (a fresh
				// declarative env per invocation), so they fall through to the LOCAL path below (TDZ-init'd
				// there); only var stays a global binding.
				if funcsGlobal && !((c.evalCode || c.evalEnv) && lexical) {
					if lexical {
						fc.markLexical(ip.Name, true)
					} else {
						fc.addGlobalVar(ip.Name)
					}
					if isConst {
						fc.markConst(ip.Name, true)
					}
					continue
				}
				if lexical {
					fc.markLexical(ip.Name, false)
				}
				if isConst {
					fc.markConst(ip.Name, false)
				}
				if _, dup := fc.locals[ip.Name]; dup {
					// A plain `var` re-declaration is legal — it just reuses the existing slot. Only a
					// clash involving a lexical binding (let/const, in either position) is a SyntaxError.
					if lexical || fc.lexical[ip.Name] {
						// The one legal exception: a body `let/const arguments` under parameter expressions is a
						// DISTINCT binding from the implicit param-env arguments object (FDI). Record a shadow slot
						// instead of bailing — param defaults keep reading the object slot, the body switches to
						// this fresh slot after parameter entry. (`let <formalParam>` stays a SyntaxError — a real
						// formal name is redeclared there.)
						if ip.Name == "arguments" && lexical && fc.allowArgShadow && fc.argShadow == nil && fc.locals["arguments"] == fc.argumentsReg {
							fc.argShadow = &argShadowInfo{paramSlot: fc.argumentsReg, bodySlot: fc.tempBase, isConst: isConst}
							fc.tempBase++
							if fc.constNames != nil {
								fc.constNames["arguments"] = false // parameter entry sees the mutable object, not the body const
							}
							continue
						}
						c.bail("redeclaration of %q", ip.Name)
					}
					fc.declareBodyVarShadow(ip.Name, false) // FDI step 28: a body `var` over a parameter is a distinct binding
					continue
				}
				if int(fc.tempBase) >= maxOperand {
					c.bail("too many locals")
				}
				fc.locals[ip.Name] = fc.tempBase
				fc.tempBase++
			}
		case *ast.FuncDecl:
			// A nested function declaration binds in its enclosing function scope — reserve a
			// slot so hoistFuncDecls can store the value. A SCRIPT-level function is instead a
			// global binding (funcsGlobal), so it is callable across functions without closures;
			// skip the local slot here and let hoistFuncDecls bind it as a global.
			if nested && blockLocalFunc(c.strict, directBlock, n) {
				// A block-LOCAL function (strict, generator/async, or a sloppy plain in a direct block) is
				// block-scoped, not a function-scope local OR a global — even at program/module scope a block
				// is a lexical scope. Reserve a block-lexical slot (compileBlock binds it and creates the
				// closure at block entry, via blockLexDecls/emitBlockFuncs), like a let/class. Must come
				// BEFORE the funcsGlobal short-circuit so the reserve count matches blockLexDecls at global
				// scope. A sloppy plain one ALSO gets an Annex-B function-scope var (declareAnnexBVars).
				fc.lexReserve++
				continue
			}
			if funcsGlobal {
				continue
			}
			if _, dup := fc.locals[n.Name]; dup {
				// A function declaration sharing a name with a LEXICAL binding (let/const/class) in the same
				// scope is a SyntaxError. Sharing with a `var` or another function is legal: they share one
				// binding and hoistFuncDecls's store overwrites it — reuse the existing slot. Sharing with a
				// PARAMETER is legal too, but under parameter expressions it is a DISTINCT body binding whose
				// initial value is undefined, NOT a copy of the parameter (FDI step 28.d.ii, functionNames).
				if fc.lexical[n.Name] {
					c.bail("redeclaration of %q", n.Name)
				}
				fc.declareBodyVarShadow(n.Name, true)
				continue
			}
			if int(fc.tempBase) >= maxOperand {
				c.bail("too many locals")
			}
			fc.locals[n.Name] = fc.tempBase
			fc.tempBase++
		case *ast.UsingDecl:
			// A using/await-using binding is const-like and block-scoped, plus TWO hidden reserve slots per
			// binding hold its captured [[ResourceValue]] and its captured dispose method — so each binding
			// reserves THREE block-lexical slots (the name + the value + the method). allocUsingResources
			// hands the hidden pair out at scope entry and openLexScope the name. Counted in every scope
			// (block / function or program body / for-head), so it is never funcsGlobal/nested-gated.
			fc.lexReserve += uint16(3 * len(n.Bindings))
		case *ast.ClassDecl:
			// A class binding is let-like (TDZ-bound at its declaration point, not hoisted): DON'T add it
			// to hoistFuncDecls — the value is produced where the class textually appears (compileStmt's
			// ClassDecl case). In a nested block it is block-scoped, like a let. At script scope it is a
			// global LEXICAL (on the global lexical record, not the global object), so mark it lexical
			// rather than declaring a global var. (Mutable, so not markConst.)
			if nested {
				fc.lexReserve++
			} else if funcsGlobal && !c.evalCode && !c.evalEnv {
				fc.markLexical(n.Name, true)
			} else if c.evalCode || c.evalEnv || c.module {
				// An eval-code (indirect or direct) global-scope class — or a module top-level class — is a
				// LEXICAL local: mark it lexical so compileProgram TDZ-inits the slot, so `typeof C` before
				// `class C {}` throws a ReferenceError (the class is instantiated-but-not-initialized).
				// declareName allocates the slot.
				fc.markLexical(n.Name, false)
				c.declareName(n.Name, fc, false)
			} else {
				// A function's top-level class: a function-scope LEXICAL local, like a top-level let —
				// the prologue TDZ-inits its slot, so a read (or a construct) before the declaration
				// throws a ReferenceError instead of seeing undefined. compileStmt marks it out of the
				// dead zone once the class value is stored, so later reads carry no check.
				fc.markLexical(n.Name, false)
				c.declareName(n.Name, fc, false)
			}
		case *ast.ExportDecl:
			// `export <decl>` hoists the wrapped declaration's names exactly as if unexported;
			// `export default <expr>` binds the synthetic local "*default*".
			if n.Decl != nil {
				c.collectDecls([]ast.Stmt{n.Decl}, fc, funcsGlobal, nested, directBlock)
			}
			if n.Default != nil {
				// `export default <expr>` is a lexical binding initialized when the statement runs, so in a
				// module it is TDZ until then (a self-import of the default read before it throws).
				c.declareName("*default*", fc, funcsGlobal)
				if !funcsGlobal {
					fc.markLexical("*default*", false)
				}
			}
		case *ast.ImportDecl:
			// An import's local bindings (default / namespace / named) are module-scope, immutable and
			// const-like. They are initialized at the import statement's textual position (compileStmt
			// resolves the source and stores into them); marking them const lexicals gives the right
			// global-lexical define + assignment-is-a-TypeError semantics.
			for _, name := range importLocals(n) {
				fc.markLexical(name, funcsGlobal)
				fc.markConst(name, funcsGlobal)
				if !funcsGlobal { // a module binds imports as <main> locals (isolated), not global lexicals
					c.declareName(name, fc, false)
				}
			}
		case *ast.BlockStmt:
			c.collectDecls(n.Body, fc, funcsGlobal, true, true) // a brace block is a lexical scope
		case *ast.IfStmt:
			c.collectDecls([]ast.Stmt{n.Then}, fc, funcsGlobal, nested, false)
			if n.Else != nil {
				c.collectDecls([]ast.Stmt{n.Else}, fc, funcsGlobal, nested, false)
			}
		case *ast.TryStmt:
			// Each of the try / catch / finally bodies is a Block (its own lexical scope), so its let/const/
			// class is block-scoped (nested=true → counted into the block-lexical reserve; a `var` or
			// hoisted function declaration still stays function-flat). compileTry/compileTryFinally bind
			// them via compileBlock. This lets a `try { let x }` shadow an outer parameter `x`. The catch
			// PARAMETER is a separate outer scope (compileTry's openLexScope around the catch block).
			c.collectDecls(n.Body, fc, funcsGlobal, true, true)
			if n.HasCatch {
				if n.CatchParam != "" {
					fc.lexReserve++
				} else if n.CatchPat != nil {
					fc.lexReserve += uint16(len(patLeafNames(n.CatchPat))) // `catch ({a, b})` / `catch ([a])` leaves
				}
				c.collectDecls(n.CatchBody, fc, funcsGlobal, true, true)
			}
			c.collectDecls(n.Finally, fc, funcsGlobal, true, true)
		case *ast.ForInStmt:
			// A `for (var x in …)` (or let/const) binds x (or a destructuring pattern) like a
			// VarDecl; a bare `for (x in …)` (Kind "") targets an existing binding. Then walk the body.
			if n.Kind == "let" || n.Kind == "const" {
				// loop-scoped lexical head: reserve slots; ForInStmt's openLexScope binds them (loop-local,
				// fresh per iteration). Mirrors the C-style for-head.
				fc.lexReserve += uint16(len(forInOfHeadLexDecls(n.Name, n.Pat, n.Kind)))
			} else if n.Kind == "var" {
				if n.Pat != nil {
					c.collectPatNames(n.Pat, fc, funcsGlobal)
				} else if n.Name != "" {
					c.declareName(n.Name, fc, funcsGlobal)
				}
			}
			c.collectDecls([]ast.Stmt{n.Body}, fc, funcsGlobal, nested, false)
		case *ast.ForOfStmt:
			// `for (var x of …)` (or let/const) binds x (or a destructuring pattern); a bare
			// `for (x of …)` targets an existing binding. Mirrors ForInStmt. A `using`/`await using` head
			// is a lexicalBinding ForDeclaration exactly like let/const — loop-scoped, in its dead zone
			// while the iterable evaluates, and re-bound per iteration — and additionally reserves two
			// hidden slots for the iteration's captured [[ResourceValue]] and dispose method.
			if n.Kind == "using" || n.Kind == "await using" {
				fc.lexReserve += 2 // the per-iteration value + dispose-method slots
				fc.lexReserve += uint16(len(forInOfHeadLexDecls(n.Name, n.Pat, n.Kind)))
			} else if n.Kind == "let" || n.Kind == "const" {
				// loop-scoped lexical head: reserve slots; ForOfStmt's openLexScope binds them.
				fc.lexReserve += uint16(len(forInOfHeadLexDecls(n.Name, n.Pat, n.Kind)))
			} else if n.Kind == "var" {
				if n.Pat != nil {
					c.collectPatNames(n.Pat, fc, funcsGlobal)
				} else if n.Name != "" {
					c.declareName(n.Name, fc, funcsGlobal)
				}
			}
			c.collectDecls([]ast.Stmt{n.Body}, fc, funcsGlobal, nested, false)
		case *ast.ForStmt:
			if n.Init != nil {
				// A `let`/`const` head is loop-scoped (counted into the block-lexical reserve, bound by
				// ForStmt's openLexScope); a `var` head stays function-flat. nested=true routes both.
				c.collectDecls([]ast.Stmt{n.Init}, fc, funcsGlobal, true, false)
			}
			c.collectDecls([]ast.Stmt{n.Body}, fc, funcsGlobal, nested, false)
		case *ast.WhileStmt:
			c.collectDecls([]ast.Stmt{n.Body}, fc, funcsGlobal, nested, false)
		case *ast.DoWhileStmt:
			c.collectDecls([]ast.Stmt{n.Body}, fc, funcsGlobal, nested, false)
		case *ast.LabeledStmt:
			c.collectDecls([]ast.Stmt{n.Body}, fc, funcsGlobal, nested, false)
		case *ast.WithStmt:
			c.collectDecls([]ast.Stmt{n.Body}, fc, funcsGlobal, nested, false)
		case *ast.SwitchStmt:
			// The CaseBlock (all cases together) is ONE lexical scope per spec: its let/const/class are
			// block-scoped to the switch (counted here, bound by SwitchStmt's openLexScope), while
			// var/function declarations still hoist function-flat (var ignores `nested`).
			for _, cs := range n.Cases {
				c.collectDecls(cs.Body, fc, funcsGlobal, true, true)
			}
		}
	}
}

// compileStmt emits code for a statement run for its side effects, leaving the temporary
// stack as it found it (so a caller tracking a completion value across statements is
// undisturbed).
func (fc *funcCompiler) compileStmt(s ast.Stmt) {
	fc.statementPos(stmtPos(s))
	switch n := s.(type) {
	case *ast.WithStmt:
		// with (obj) body — obj lives in a stable register for the body's duration; bare identifiers
		// in the body resolve against it first (see withRead/withAssign). Symbol.unscopables and a
		// nested function closing over the with-scope are deferred.
		fc.resetCptn() // with completes with UpdateEmpty(body, undefined)
		mark := fc.top
		wobj := fc.compileExpr(n.Obj)
		fc.e.Emit(bytecode.OpToObject, wobj, wobj, 0) // with(expr) binds ToObject(expr): box primitives, throw on null/undefined
		// lexCursor is snapshotted here so withFloor can tell a binding declared INSIDE the body (which
		// shadows the with object) from one that was already in scope outside it.
		fc.withScopes = append(fc.withScopes, withScope{obj: wobj, lexMark: fc.lexCursor})
		// In an env-mode function whose with body contains a direct eval, also push a runtime Object
		// Environment Record so the eval resolves bare names against the with object (the compile-time
		// withScopes only covers this function's own code, not the eval's).
		withEnv := (fc.envMode() || fc.topLevelEval) && (scopeHasDirectEval([]ast.Stmt{n.Body}, nil) || hasNestedFunction([]ast.Stmt{n.Body}))
		if withEnv {
			fc.e.Emit(bytecode.OpPushWithEnv, wobj, 0, 0)
			fc.envBlockDepth++ // a top-level eval in the with body goes direct (resolves against the with object)
			fc.envPushed = true
		}
		fc.compileStmt(n.Body)
		if withEnv {
			fc.envBlockDepth--
			fc.e.Emit(bytecode.OpPopBlockEnv, 0, 0, 0)
		}
		fc.withScopes = fc.withScopes[:len(fc.withScopes)-1]
		fc.popTo(mark)

	case *ast.EmptyStmt:
		// nothing to emit

	case *ast.ExprStmt:
		if fc.cptnReg < 0 { // not the script/eval completion value ⇒ the result is dead
			fc.compileExprDiscard(n.X)
			break
		}
		mark := fc.top
		r := fc.compileExpr(n.X)
		fc.e.Emit(bytecode.OpMov, uint16(fc.cptnReg), r, 0) // the value is the completion
		fc.popTo(mark)

	case *ast.VarDecl:
		for _, b := range n.Bindings {
			if b.Init != nil {
				// V8 makes each declarator with an initializer a statement of its own, at the initializer
				// (Parser::InitializeVariables); the declaration has no position.
				fc.statementPos(b.InitPos)
			}
			ip, isIdent := b.Target.(*ast.IdentPat)
			if isIdent && b.Init != nil {
				fc.noteMapWrite(ip.Name, b.Init)
			}
			if !isIdent {
				// Destructuring binding: evaluate the initializer once, then bind each leaf of the
				// (pre-hoisted) pattern. `const {a} = o` requires an initializer (the parser enforces
				// it), so a nil Init here would be malformed.
				if b.Init == nil {
					fc.c.bail("destructuring binding without initializer")
				}
				// Scalar-replaced destructuring (sralocal.go): `const {x, y} = {x: A, y: B}` binds the
				// leaves directly from the literal's values — the object is never built.
				if fc.trySRADestructure(&b) {
					continue
				}
				mark := fc.top
				rv := fc.compileExpr(b.Init)
				if n.Kind == "var" {
					// `var {x} = e` binds with environment = undefined, so each leaf is a ResolveBinding +
					// PutValue in the running env (inside a `with`: the with-object first). let/const use
					// InitializeBinding against their own record.
					fc.bindPatternResolved(b.Target, rv, true)
				} else {
					fc.bindPattern(b.Target, rv, true)
					// Every leaf is initialized once bindPattern returns, so later reads skip the
					// OpCheckTDZ service exit — `const {p,q} = o` in a loop body is as common as the
					// ident form and paid the same hoisting-disqualifying cost. Marking AFTER the bind
					// keeps a self-reference in the pattern's own defaults (`const {a = a} = o`)
					// throwing: those reads are emitted inside bindPattern, before any mark exists.
					for _, nm := range patLeafNames(b.Target) {
						fc.markLexInitialized(nm)
					}
				}
				fc.popTo(mark)
				continue
			}
			if b.Init == nil {
				if n.Kind != "var" && (ip.Name != "arguments" || fc.argShadow != nil) {
					// A bare `let x;` leaves the TDZ: its binding became readable as undefined here
					// (the entry hoist left the slot/global as the TDZ sentinel). `const` always has
					// an initializer, so only `let` reaches this. `let arguments` is normally excluded (it
					// shares the arguments-object slot — see markLexical); but when a shadow split is active
					// (parameter expressions), it is a real distinct lexical that must leave its own TDZ.
					mark := fc.top
					u := fc.pushTemp()
					fc.e.Emit(bytecode.OpLoadUndef, u, 0, 0)
					if !fc.emitStoreVar(ip.Name, u) {
						fc.emitGlobalStore(ip.Name, u, 0) // var → object; a `let x;` with no init → lexical record (leaves TDZ)
					} else {
						fc.markLexInitialized(ip.Name) // out of the dead zone from here on
					}
					fc.popTo(mark)
				}
				continue // var: already undefined from the entry hoist (local slot or global bind)
			}
			if fc.spliceLocals[ip.Name] != nil && len(fc.withScopes) == 0 {
				// Direct-call closure splice (splicelocal.go): `c = <FuncLit>` emits NOTHING — no closure is
				// materialized; each `c(args)` inlines the body. The local slot stays undefined (never read,
				// since every reference is a spliced call).
				continue
			}
			mark := fc.top
			if fc.sraLocals[ip.Name] != nil && len(fc.withScopes) == 0 {
				// Scalar-replaced local (sralocal.go): compile each field's initializer into its frame
				// slot (source order, side effects preserved) and emit nothing for the object itself.
				fc.compileSRADecl(ip.Name, b.Init)
				fc.popTo(mark)
				continue
			}
			if n.Kind == "var" && len(fc.withScopes) > 0 {
				// Inside `with`, a `var x = init` initializer is an assignment evaluated in the running
				// lexical env, so it resolves the target through the with object(s) first (→ obj.x when
				// "x" in obj), else the hoisted binding. (let/const use InitializeBinding — no routing.)
				// It is an assignment in the full sense: `VariableDeclaration : BindingIdentifier
				// Initializer` resolves the binding at step 2, BEFORE evaluating the Initializer at
				// step 3 — so `with(o){ var x = delete o.x }` still writes o.x (recreating it) rather
				// than falling through to the hoisted global. That is withAssign's whole job; doing the
				// membership scan after the RHS would get it backwards.
				// A declaration's target is a BindingIdentifier, so it DOES supply a NamedEvaluation
				// hint; and a declarator's initializer is never a compound read.
				fc.withAssign(ip.Name, ip.Name, b.Init, nil)
				fc.popTo(mark)
				continue
			}
			var rv uint16
			if fc.lenOnlyLocals[ip.Name] && len(fc.withScopes) == 0 {
				// Length-only string local (lenlocal.go): s is a plain `var` whose only reads are
				// `s.length`, so store the LENGTH of the producer directly — the string is never built.
				// compileLengthOf runs the producer's sub-expression side effects in source order (same
				// as compileNamedExpr would) but yields a Number; each `s.length` read loads it back.
				rv = fc.compileLengthOf(b.Init)
			} else {
				rv = fc.compileNamedExpr(b.Init, ip.Name) // const f = function(){} → f.name === "f"
			}
			if !fc.emitStoreVarLast(ip.Name, rv) { // local / captured-local box / upvalue
				fc.emitGlobalStore(ip.Name, rv, fc.declStoreMode(ip.Name)) // script-level var → global object (PutValue); let/const → lexical record (define)
			} else {
				// InitializeBinding has run: later reads of this slot need no OpCheckTDZ. That check
				// is an SvcCheckTDZ SERVICE EXIT, and one inside a loop body disqualifies the loop
				// from hoisting outright — `for(...){const x=a[i];s+=x;}` would lose its packed
				// dense-read certificate.
				fc.markLexInitialized(ip.Name)
			}
			fc.popTo(mark)
		}

	case *ast.BlockStmt:
		fc.compileBlock(n.Body)

	case *ast.UsingDecl:
		fc.compileUsingDecl(n) // bind + capture each resource (disposal is woven by the enclosing scope)

	case *ast.IfStmt:
		// An if completes with UpdateEmpty(branch, undefined): not-taken or an empty branch yields
		// undefined (not the prior value), so reset V; the taken branch overwrites it if it has a value.
		fc.resetCptn()
		if t, ok := literalTruthiness(n.Cond); ok {
			live, dead := n.Then, n.Else
			if !t {
				live, dead = dead, live
			}
			if skippable(dead) {
				if live != nil {
					fc.compileStmt(live)
				}
				break
			}
		}
		mark := fc.top
		jElse := fc.emitBranchUnless(n.Cond, mark) // cond falsy → skip the then-arm (fused when relational)
		fc.compileStmt(n.Then)
		if n.Else != nil {
			jEnd := fc.e.Emit(bytecode.OpJump, 0, 0, 0) // then-arm done → skip the else-arm
			fc.patchTargets(jElse, fc.here())
			fc.compileStmt(n.Else)
			fc.e.PatchTarget(jEnd, fc.here())
		} else {
			fc.patchTargets(jElse, fc.here())
		}

	case *ast.ThrowStmt:
		mark := fc.top
		rv := fc.compileExpr(n.Value)
		restore := fc.markPoint(n.Pos) // the throw's site is the statement's
		fc.e.Emit(bytecode.OpThrow, rv, 0, 0)
		restore()
		fc.popTo(mark)

	case *ast.ReturnStmt:
		// Inside a spliced body (splicelocal.go v3), `return` must NOT return from the ENCLOSING function —
		// it redirects to the shared result slot + a jump to the spliced call's join point. A spliced FuncLit
		// is never async/generator (spliceableFuncLit gates that), so no OpYield/await handling applies here.
		if r := fc.spliceRet; r != nil && r.sra != nil && n.Value == r.sra.lit {
			// A factory's return (factorysra.go): the literal's values go to the declaration's field
			// slots and no object is built. It is the body's last statement, so the join is next.
			fc.compileSRAFields(r.sra.sr, n.Value)
			return
		}
		if fc.spliceRet != nil {
			mark := fc.top
			var rv uint16
			if n.Value != nil {
				rv = fc.compileExpr(n.Value)
			} else {
				rv = fc.pushTemp()
				fc.e.Emit(bytecode.OpLoadUndef, rv, 0, 0)
			}
			if rv != fc.spliceRet.slot {
				fc.e.Emit(bytecode.OpMov, fc.spliceRet.slot, rv, 0)
			}
			if r := fc.spliceRet; r.ctx != nil && len(fc.handlerStack) > r.ctx.handlerDepth {
				// Inside a try of the inlined body (inline.go): leave its handlers -- running a finally
				// on the way -- exactly as a break out of that try would, to the join point.
				fc.emitAbruptJump(r.ctx, false)
			} else {
				fc.spliceRet.jumps = append(fc.spliceRet.jumps, fc.e.Emit(bytecode.OpJump, 0, 0, 0))
			}
			fc.popTo(mark)
			return
		}
		// `return e` yields e; a bare `return` yields undefined. The dispatch loop pops the
		// call frame and delivers this value to the caller's result register.
		mark := fc.top
		var rv uint16
		if n.Value != nil {
			rv = fc.compileBinOperand(n.Value, nil) // a plain local is read in place: nothing runs before the RETURN or the finally's copy
			if fc.asyncGen {
				// 13.10.1 step 3: in an async generator, `return e` (an explicit return value) awaits e
				// before completing — one extra tick vs a bare `return;` (GetGeneratorKind is async only
				// for an async generator; a plain async function does NOT await its return value).
				dst := fc.pushTemp()
				fc.e.Emit(bytecode.OpYield, dst, rv, 1) // C=1 = await
				rv = dst
			}
		} else {
			rv = fc.pushTemp()
			fc.e.Emit(bytecode.OpLoadUndef, rv, 0, 0)
		}
		// Returning from inside a for-of fast loop leaves it mid-iteration. OpReturn unwinds the RUNTIME
		// handler stack (outer finally blocks, outer slow for-of closes), and the fast path has no runtime
		// handler, so close its elided iterator here -- after the return value is evaluated, as the spec
		// orders it, and before the outer handlers run.
		if ff := fc.fastForOf; ff != nil {
			h0 := fc.here()
			fc.e.Emit(bytecode.OpForOfFastClose, ff.src, ff.idx, 0)
			fc.emitReturn(rv)
			ff.holes = append(ff.holes, [2]uint32{uint32(h0), uint32(fc.here())}) // closed: see fastForOfCtx.holes
		} else {
			fc.emitReturnCrossing(rv, len(fc.handlerStack)-1)
		}
		fc.popTo(mark)

	case *ast.FuncDecl:
		// A function-hoisted declaration is already materialized at function entry; a block-local one was
		// created at block entry by emitBlockFuncs — neither emits anything here. EXCEPT a sloppy
		// block-level function with an Annex-B B.3.2 var: when its declaration is REACHED, copy the current
		// block-local closure into the function-scope var (so reads outside the block see the function,
		// while a read before the declaration runs still sees the var's prior value — Annex B semantics).
		if tgt, ok := fc.annexBTargets[n]; ok {
			mark := fc.top
			tmp := fc.pushTemp()
			fc.emitLoadSlot(tmp, fc.locals[n.Name]) // the innermost (block-local) binding of the name
			switch {
			case tgt.varEnv:
				// B.3.2.3 step 7.c writes `genv`, the running context's VariableEnvironment. The ordinary
				// EnvResolved store (emitGlobalStore → OpSetEnvName) resolves up the LEXICAL chain, whose
				// innermost record here is the block env binding this very function — it would write the
				// block binding back onto itself and leave the eval's var env untouched.
				fc.e.Emit(bytecode.OpSetEnvName, fc.c.propNameConst(n.Name), tmp, bytecode.SetEnvVarEnv)
			case tgt.global:
				fc.emitGlobalStore(n.Name, tmp, 1) // assignment-like: a non-writable global is a sloppy no-op
			default:
				fc.emitStoreSlot(tgt.slot, tmp)
			}
			fc.popTo(mark)
		}

	case *ast.ClassDecl:
		// Unlike a function, a class is NOT hoisted — it materializes at its textual declaration
		// point (collectDecls reserved the let-like binding; the entry hoist leaves it undefined
		// until here, an approximation of the TDZ). Bind the constructor value to the name like a
		// VarDecl store: a local slot, or a global at script scope.
		mark := fc.top
		// An anonymous `export default class {}` binds the synthetic local "*default*" but its .name is
		// "default" (NamedEvaluation), so hint "default" while still storing to the "*default*" binding.
		nameHint := n.Name
		if nameHint == "*default*" {
			nameHint = "default"
		}
		r := fc.compileClass(n.Class, nameHint)
		if !fc.emitStoreVar(n.Name, r) { // local / captured-local box
			fc.emitGlobalStore(n.Name, r, 0) // a class declaration is a script-level lexical → lexical record
		}
		fc.markLexInitialized(n.Name) // out of the dead zone from here on (a no-op unless a lexical local)
		fc.popTo(mark)

	case *ast.TryStmt:
		// A try completes with UpdateEmpty(_, undefined): an empty try/catch block yields undefined, not
		// the prior value. Body/catch overwrite V; a normally-completing finally's value is discarded.
		fc.resetCptn()
		if n.HasFinally {
			fc.compileTryFinally(n)
			break
		}
		// try { B } catch (e) { C }. PUSHHANDLER installs a handler over the try body pointing at the
		// catch block (binding the thrown value into the catch register); POPHANDLER removes it when
		// the body completes, then a jump skips the catch. The catch binding may be a simple name, a
		// destructuring pattern (`catch ({a})`), or absent (`catch {}`) — see catchBindReg.
		if !n.HasCatch {
			fc.c.bail("try without catch or finally") // unreachable: parser requires one
		}
		base := fc.top
		catchReg := fc.catchBindReg(n)
		// Park the lexEnv before the handler goes up: the throw that lands on the catch pad below can come
		// from ANY depth inside B (a nested block, a loop head, a with), and nothing in the handler record
		// remembers where the chain was. See saveLexEnv.
		envReg := fc.saveLexEnv()
		push := fc.e.Emit(bytecode.OpPushHandler, 0, catchReg, 0) // A patched to the catch block below
		fc.pushTryHandler(false, nil)
		fc.compileBlock(n.Body) // the try block is a Block (own lexical scope; may open a using-scope)
		fc.popTryHandler()      // the handler is gone in the catch body (catchThrow popped it on a throw)
		fc.e.Emit(bytecode.OpPopHandler, 0, 0, 0)
		jEnd := fc.e.Emit(bytecode.OpJump, 0, 0, 0)
		fc.e.PatchTarget(push, fc.here())                   // the catch block starts here
		fc.restoreLexEnv(envReg)                            // …at the depth the try was written at, whatever B was doing
		restoreCatch := fc.openLexScope(catchParamDecls(n)) // catch param scoped to the clause
		fc.emitCatchDestructure(n, catchReg)
		// The catch PARAMETER lives in this clause scope, not in the body's block, so the body's own
		// openBlockEnv never published it: `try { throw 8 } catch (e) { eval("e") }` threw
		// ReferenceError, and with an outer `var e` in scope the eval silently read THAT one instead.
		// Pushed after the destructure so it aliases the bound boxes. Emits nothing unless the body
		// directly contains an eval.
		closeCatchEnv := fc.openBlockEnv(n.CatchBody, catchParamDecls(n))
		fc.compileBlock(n.CatchBody) // the catch block is a Block nested in the catch-param scope
		closeCatchEnv()
		restoreCatch()
		fc.e.PatchTarget(jEnd, fc.here())
		fc.popTo(base)

	case *ast.ForInStmt:
		// for (x in obj) body — iterate obj's enumerable keys. OpENUMKEYS snapshots them into an
		// array; the loop then walks the array with an index counter, assigning each key to the
		// loop variable. The keys array, its length, and the index live in stable temporaries
		// below loopBase so they survive the body; the body's scratch sits above loopBase and is
		// released each iteration. break/continue resolve through the loop context.
		base := fc.top
		// A let/const head is loop-scoped and in scope (TDZ) while the iterable expression evaluates.
		closeHead := fc.openLexScope(forInOfHeadLexDecls(n.Name, n.Pat, n.Kind))
		perIter := fc.loopVarPerIterSlots(n.Name, n.Pat, n.Kind)
		// Publish the head's `let`/`const` to a direct eval in the body, per iteration — the same
		// treatment the C-style `for` gets. Without it `for (let k in o) eval("k")` threw ReferenceError,
		// and worse, an outer `var k` made the eval silently read THAT binding instead of the shadowing
		// head one. Emits nothing here; -1 unless the body directly contains an eval.
		envIdx := fc.loopHeadEnv(n.Body, forInOfHeadLexDecls(n.Name, n.Pat, n.Kind))
		fc.resetCptn()
		// …and to a closure / direct eval in the ITERABLE EXPRESSION, which ForIn/OfHeadEvaluation
		// evaluates inside its own record with those names still UNINITIALIZED (forHeadSourceEnv).
		srcEnvIdx := fc.forHeadSourceEnv(n.Source, forInOfHeadLexDecls(n.Name, n.Pat, n.Kind))
		if srcEnvIdx >= 0 {
			fc.emitPushBlockEnv(srcEnvIdx)
		}
		robj := fc.compileExpr(n.Source)
		if srcEnvIdx >= 0 {
			fc.envBlockDepth--
			fc.e.Emit(bytecode.OpPopBlockEnv, 0, 0, 0) // the head record is discarded once the source is evaluated
		}
		rkeys := fc.pushTemp()
		fc.e.Emit(bytecode.OpEnumKeys, rkeys, robj, 0)
		rlen := fc.pushTemp()
		fc.e.Emit(bytecode.OpGetProp, rlen, rkeys, fc.c.propNameConst("length"))
		ri := fc.pushTemp()
		fc.loadConst(ri, value.Number(0))
		loopBase := fc.top

		header := fc.here()
		rcond := fc.pushTemp()
		fc.e.Emit(bytecode.OpLt, rcond, ri, rlen) // i < len
		jExit := fc.e.Emit(bytecode.OpJumpIfFalse, 0, rcond, 0)
		fc.popTo(loopBase)

		// x = keys[i] — bind the loop target (a name, or a destructuring pattern over the key).
		rx := fc.pushTemp()
		fc.e.Emit(bytecode.OpGetIndex, rx, rkeys, ri)
		// Skip a key deleted since the OpEnumKeys snapshot (EnumerateObjectProperties does not visit a
		// property deleted before it is reached). A forward jump to the increment when the key is gone.
		rAlive := fc.pushTemp()
		fc.e.Emit(bytecode.OpForInAlive, rAlive, rx, robj)
		jDead := fc.e.Emit(bytecode.OpJumpIfFalse, 0, rAlive, 0)
		fc.popTo(rx + 1)                    // drop rAlive, keep rx for binding
		fc.emitFreshIterationBoxes(perIter) // fresh let/const binding per iteration
		if n.Pat != nil {
			fc.bindPatternForOfHead(n.Pat, rx, n.Kind)
		} else {
			fc.bindNameForOfHead(n.Name, rx, n.Kind)
		}
		fc.popTo(loopBase)

		if envIdx >= 0 {
			fc.emitPushBlockEnv(envIdx) // an eval compiled in the body goes direct (sees the head's lexicals)
		}
		restoreTDZ := fc.markLoopVarInitialized(n.Name, n.Pat, n.Kind) // body reads of the loop var skip the redundant per-iteration OpCheckTDZ
		lc := fc.pushLoop(true)
		fc.compileStmt(n.Body)
		fc.popLoop()
		restoreTDZ()
		if envIdx >= 0 {
			fc.envBlockDepth--
		}

		cont := fc.here() // continue lands at the env pop, then the increment
		if envIdx >= 0 {
			fc.e.Emit(bytecode.OpPopBlockEnv, 0, 0, 0) // this iteration's env dies before the next push
		}
		incr := fc.here()
		// A key deleted mid-enumeration jumps from BEFORE the push, so it must land past the pop —
		// patching it to `cont` would pop an env this iteration never pushed and unwind the chain by one
		// per dead key.
		fc.e.PatchTarget(jDead, incr)
		one := fc.pushTemp()
		fc.loadConst(one, value.Number(1))
		fc.e.Emit(bytecode.OpAdd, ri, ri, one) // i++
		fc.popTo(loopBase)
		fc.e.EmitJump(bytecode.OpJump, header, 0, 0) // back-edge to the condition

		// A break leaves mid-iteration, past the pop at `cont`, so it lands on its own pad that pops first.
		brk := -1
		if envIdx >= 0 && len(lc.breaks) > 0 {
			brk = fc.here()
			fc.e.Emit(bytecode.OpPopBlockEnv, 0, 0, 0)
		}
		end := fc.here()
		fc.e.PatchTarget(jExit, end) // the condition failed: this iteration's env was never pushed
		if brk < 0 {
			brk = end
		}
		for _, j := range lc.breaks {
			fc.e.PatchTarget(j, brk)
		}
		for _, j := range lc.continues {
			fc.e.PatchTarget(j, cont)
		}
		closeHead() // pop the for-head lexical scope
		fc.popTo(base)

	case *ast.ForOfStmt:
		// for (x of src) body — the iterator protocol: GetIterator(src) (an array iterator for an
		// array, the object itself for a generator / manual iterator), then drive .next() until done,
		// binding each value to the loop target. The iterator lives in a stable temporary below
		// loopBase; break/continue resolve through the loop context (continue = the next .next()).
		// `for await (x of src)` (n.Await, only inside an async fn/gen) gets the async iterator and
		// awaits each next() result — one extra OpYield(await) per step on the same heap frame.
		getC := uint16(2) // bit0 = async iterator; bit1 = cache the [[NextMethod]] into iter+1 (read once)
		if n.Await {
			getC |= 1
		}
		// A LabeledStmt hands its label set to the loop it wraps via pendingLabels, consumed by the first
		// pushLoop. The fast path below opens its OWN loop context first (consuming it), so save it and
		// restore before the slow desugar's pushLoop — a labeled break/continue must resolve in either
		// path (only one runs at runtime, but both are emitted). jFastToEnd is the fast path's jump PAST
		// the slow desugar to the shared close-scope epilogue; -1 = no fast path emitted.
		savedLabels := fc.pendingLabels
		jFastToEnd := -1
		jSkipSlowDiag := -1
		// A `using`/`await using` for-of head reserves two hidden slots (the iteration binding's captured
		// [[ResourceValue]] and dispose method); collectDecls counted both. Allocated once for the loop,
		// rewritten each step.
		usingForOfSlot := usingSlot{}
		if n.Kind == "using" || n.Kind == "await using" {
			usingForOfSlot.value = fc.allocHiddenLexSlot("for-of using head (value)")
			usingForOfSlot.method = fc.allocHiddenLexSlot("for-of using head (method)")
		}
		base := fc.top
		// A let/const head is loop-scoped and in scope (TDZ) while the iterable expression evaluates.
		closeHead := fc.openLexScope(forInOfHeadLexDecls(n.Name, n.Pat, n.Kind))
		perIter := fc.loopVarPerIterSlots(n.Name, n.Pat, n.Kind)
		// Publish the head's `let`/`const` to a direct eval in the body, per iteration — as the C-style
		// `for` and for-in do. Without it `for (let a of [1]) eval("a")` threw ReferenceError, and an
		// outer `var a` made the eval silently read THAT binding instead of the shadowing head one.
		// Emits nothing here; -1 unless the body directly contains an eval.
		envIdx := fc.loopHeadEnv(n.Body, forInOfHeadLexDecls(n.Name, n.Pat, n.Kind))
		fc.resetCptn()
		// …and to a closure / direct eval in the ITERABLE EXPRESSION, which ForIn/OfHeadEvaluation
		// evaluates inside its own record with those names still UNINITIALIZED (forHeadSourceEnv).
		srcEnvIdx := fc.forHeadSourceEnv(n.Source, forInOfHeadLexDecls(n.Name, n.Pat, n.Kind))
		if srcEnvIdx >= 0 {
			fc.emitPushBlockEnv(srcEnvIdx)
		}
		rsrc := fc.compileExpr(n.Source) // evaluate the source ONCE, shared by both the fast and slow paths
		if srcEnvIdx >= 0 {
			fc.envBlockDepth--
			fc.e.Emit(bytecode.OpPopBlockEnv, 0, 0, 0) // the head record is discarded once the source is evaluated
		}

		// === for-of→indexed fast path ===
		// For the eligible shape ONLY — a plain sync, non-await, non-using for-of (exactly the shape
		// closeSync serves) — emit an entry-guarded indexed loop `for (i=0; i<src.length; i++){ x=src[i]; body }`
		// in front of the existing GetIterator desugar (which stays as the slow/fallback path). When the
		// runtime guard (OpForOfFastGuard) confirms src is the pristine intrinsic Array-values protocol, the
		// indexed loop is observably identical to the protocol (spec caches @@iterator/next once at entry; the
		// Array iterator's return is undefined so IteratorClose is a no-op) — no iterator object, no handler,
		// no close. Any guard miss falls through to the slow desugar. for-await / using shapes and
		// generator bodies skip this entirely (fastEligible false). Register discipline: rsrc stays live below the whole block
		// (both paths read it); the fast loop's counter iReg stays live across the body.
		//
		// The fast path is ALSO suppressed when the body itself is handler-bearing (a nested for-of, a
		// try, or a using-scope). The fast path is handler-free (native depth 0), so its register writes
		// live in the linear prefix at depth 0; if they alias a nested handler's danger registers, that
		// nested OpPushHandler's whole-body spill scan can't tell the two paths are mutually exclusive and
		// bails the whole function ("handler spill of an untyped register"). Keeping such OUTER loops on
		// the pure iterator-protocol slow path sidesteps
		// the aliasing while the hot INNER leaf loops still take the fast path — the shape that matters.
		// envIdx >= 0 does NOT disqualify: the per-iteration head env is pushed, popped and
		// break-padded in BOTH copies of the loop. The env handling below mirrors the for-in loop's line for line
		// (push after the per-iteration bind, pop at the continue label, a break pad that pops first).
		fastEligible := !n.Await && !fc.generator && n.Kind != "using" && n.Kind != "await using" &&
			!stmtBodyHasHandler(n.Body)
		// The fast path and the slow desugar each compile n.Body, so a body that declares block lexicals
		// would consume its slots TWICE out of a reserve collectDecls counted ONCE — the cursor then runs
		// past tempBase and a lexical slot aliases a live temp (a boxed `let` initializer overwrote its own
		// box ref → OpSetBox wrote through a null ref → arena header corruption). Only ONE path ever runs,
		// so both compile the body into the SAME slots: snapshot the cursor here and rewind it below.
		fastLexMark := fc.lexCursor
		// A source predicted to be a Map gets the Map fast path INSTEAD of the array one (mapforof.go):
		// OpForOfMapGuard, then a loop over the table in place of the indexed loop, with the same
		// binding, body, close and throw-close region. Only the guard and the step differ.
		mapFast := fastEligible && fc.forOfSourceIsMapHint(n.Source)
		if fastEligible {
			jSkipFast := -1
			if zzForOfNoGuard && !mapFast {
				// DIAGNOSTIC, UNSOUND: no guard at all, so the indexed fast path runs unconditionally.
				// Prices what OpForOfFastGuard costs per loop ENTRY.
				_ = jSkipFast
			} else if mapFast {
				g := fc.pushTemp()
				fc.e.Emit(bytecode.OpForOfMapGuard, g, rsrc, 0)
				jSkipFast = fc.e.Emit(bytecode.OpJumpIfFalse, 0, g, 0) // not the pristine Map protocol → slow desugar
				fc.popTo(g)
			} else {
				g := fc.pushTemp()
				fc.e.Emit(bytecode.OpForOfFastGuard, g, rsrc, 1)       // C=1: a loop's ENTRY guard (see the op)
				jSkipFast = fc.e.Emit(bytecode.OpJumpIfFalse, 0, g, 0) // guard false → slow desugar below
				fc.popTo(g)                                            // free g; rsrc stays live (g was the top temp)
			}

			fastLoopBase := fc.top
			fc.pendingLabels = savedLabels
			lc := fc.pushLoop(true)
			iReg := fc.pushTemp()
			fc.e.Emit(bytecode.OpLoadSmallInt, iReg, 0, 0) // i = 0
			// `for (const [k, v] of m)`: the entry's destructuring binds k and v straight from the
			// MAPENTRYKV pair when the array iteration protocol is pristine, which OpForOfFastGuard proves
			// on an empty array made once here — a fresh [key, value] would get the same answer.
			var entryPat *ast.ArrayPat
			var dummy uint16
			if p, ok := n.Pat.(*ast.ArrayPat); ok && mapFast && enableMapEntryDestructure && len(p.Elems) >= 2 && fc.arrayPatFastOK(p, n.Kind != "") {
				entryPat = p
				dummy = fc.pushTemp()
				fc.e.Emit(bytecode.OpNewArray, dummy, dummy, 0)
			}
			keepTop := fc.top
			fastHeader := fc.here()
			var jFastExit int
			var rx uint16
			var sra *sraForOfEntry
			if mapFast {
				// iReg is the elided MapIterator's [[MapNextIndex]]: one next() is the table scan from
				// it (re-reading the table, `used` and every key live), 0 when done; x is the entry's
				// fresh [key, value] (CreateArrayFromList, an ordinary two-element array literal).
				fc.e.Emit(bytecode.OpMapIterNext, iReg, rsrc, iReg)
				jFastExit = fc.e.Emit(bytecode.OpJumpIfFalse, 0, iReg, 0)
				rx = fc.pushTemp()
				fc.pushTemp() // rx+1: the value half of OpMapEntryKV's pair
				fc.e.Emit(bytecode.OpMapEntryKV, rx, rsrc, iReg)
				if sra = fc.sraForOfEntries[n.Name]; sra != nil && sra.loop == n && n.Pat == nil {
					// scalar-replaced entry: the key and value go to the slots, no array is built
					fc.e.Emit(bytecode.OpMov, sra.layout.idxSlot[0], rx, 0)
					fc.e.Emit(bytecode.OpMov, sra.layout.idxSlot[1], rx+1, 0)
				} else if sra = nil; entryPat == nil {
					fc.e.Emit(bytecode.OpNewArray, rx, rx, 2)
				}
				if entryPat != nil {
					fc.popTo(rx + 2) // both halves stay live until the pattern binds them
				} else {
					fc.popTo(rx + 1)
				}
			} else {
				// The length and element reads are the elided ArrayIterator's next(), which a trace shows.
				restoreEach := fc.markPoint(n.EachPos)
				fc.inlineRunAt(uint32(n.EachPos), bytecode.NoArrayMethod, false, bytecode.InlineArrayIterNext, func() {
					lenReg := fc.pushTemp()
					fc.e.Emit(bytecode.OpGetProp, lenReg, rsrc, fc.c.propNameConst("length")) // LIVE re-read of length each iteration
					jFastExit = fc.e.Emit(bytecode.OpJumpIfNotLt, 0, iReg, lenReg)            // if !(i < len) exit
					rx = fc.pushTemp()
					fc.e.Emit(bytecode.OpGetIndex, rx, rsrc, iReg) // x source = src[i], full [[Get]] semantics (holes→proto)
				})
				restoreEach()
			}
			// The throw-close region starts HERE: the length and element reads above are the iterator's
			// next() work, and a throw from next() is not closed; the binding and body below are.
			fastRegionStart := fc.here()
			fc.emitFreshIterationBoxes(perIter) // fresh let/const binding per iteration
			if entryPat != nil {
				fc.bindMapEntryPattern(entryPat, rx, dummy, n.Kind)
			} else if n.Pat != nil {
				fc.bindPatternForOfHead(n.Pat, rx, n.Kind)
			} else if sra == nil {
				fc.bindNameForOfHead(n.Name, rx, n.Kind)
			}
			fc.popTo(keepTop) // free lenReg + rx (and any bind temps); iReg (the loop counter) stays live

			// The head env is per-ITERATION (emitFreshIterationBoxes just re-boxed the bindings and
			// OpPushBlockEnv aliases whichever box it finds), so it is pushed after the bind and popped
			// at the increment. lc.envDepth is re-recorded PAST the push — exactly as the switch's
			// CaseBlock does — so a break/continue targeting THIS loop emits no pop of its own at the
			// jump site; the continue label and the break pad below each own theirs.
			if envIdx >= 0 {
				fc.emitPushBlockEnv(envIdx)
				lc.envDepth = fc.envBlockDepth
			}
			restoreTDZ := fc.markLoopVarInitialized(n.Name, n.Pat, n.Kind)
			savedFast := fc.fastForOf
			ff := &fastForOfCtx{lcIdx: len(fc.loops) - 1, src: rsrc, idx: iReg, start: fastRegionStart}
			fc.fastForOf = ff
			if sra != nil {
				if fc.sraLocals == nil {
					fc.sraLocals = map[string]*sraObject{}
				}
				fc.sraLocals[n.Name] = sra.layout
			}
			fc.compileStmt(n.Body)
			if sra != nil {
				delete(fc.sraLocals, n.Name)
			}
			fc.fastForOf = savedFast
			restoreTDZ()
			fc.popLoop()
			if envIdx >= 0 {
				fc.envBlockDepth--
			}

			contLbl := fc.here() // continue lands at the env pop, then the increment
			fc.fastForOfRegions = append(fc.fastForOfRegions, bytecode.FastForOfRegion{
				Start: uint32(ff.start), End: uint32(contLbl), Src: rsrc, Idx: iReg, Holes: ff.holes,
			})
			if envIdx >= 0 {
				fc.e.Emit(bytecode.OpPopBlockEnv, 0, 0, 0) // this iteration's env dies before the next push
			}
			if !mapFast {
				fc.e.Emit(bytecode.OpInc, iReg, iReg, 0) // i++ (C=0 = ++); the Map step already advanced
			}
			fc.e.EmitJump(bytecode.OpJump, fastHeader, 0, 0)
			// A break leaves MID-iteration, past the pop at contLbl, so it gets its own pad that pops
			// first; the loop-exhausted edge (jFastExit) jumps from the header, before the push, and must
			// land past that pad.
			// A break leaves MID-iteration, so its pad closes the elided iterator (a no-op until a
			// `return` became reachable). The loop-exhausted edge jFastExit lands past the pad: normal
			// completion does not run IteratorClose.
			fastBrk := -1
			if len(lc.breaks) > 0 {
				fastBrk = fc.here()
				if envIdx >= 0 {
					fc.e.Emit(bytecode.OpPopBlockEnv, 0, 0, 0)
				}
				fc.e.Emit(bytecode.OpForOfFastClose, rsrc, iReg, 0)
			}
			fastEnd := fc.here()
			fc.e.PatchTarget(jFastExit, fastEnd)
			if fastBrk < 0 {
				fastBrk = fastEnd
			}
			for _, j := range lc.breaks {
				fc.e.PatchTarget(j, fastBrk)
			}
			for _, j := range lc.continues {
				fc.e.PatchTarget(j, contLbl)
			}
			jFastToEnd = fc.e.Emit(bytecode.OpJump, 0, 0, 0)
			fc.popTo(fastLoopBase)
			fc.lexCursor = fastLexMark // the slow desugar re-compiles the body into these same slots
			if jSkipFast < 0 {
				// no guard emitted, so there is no guard-failure edge to route
			} else if zzForOfDropSlow {
				// DIAGNOSTIC, UNSOUND: send the guard-failure edge PAST the slow desugar instead of
				// into it, so the whole iterator-protocol path becomes unreachable and dead-block
				// elimination drops it. Any input where OpForOfFastGuard fails then runs NOTHING.
				// It tests whether the slow desugar's mere PRESENCE costs the loop.
				jSkipSlowDiag = jSkipFast
			} else {
				fc.e.PatchTarget(jSkipFast, fc.here())
			}
		}
		fc.pendingLabels = savedLabels // the slow desugar's pushLoop adopts the (possibly labeled) loop context

		iter := fc.pushTemp()
		nextReg := fc.pushTemp() // the cached [[NextMethod]] (GetIterator reads iter.next exactly once)
		restore := fc.markPoint(n.SourcePos)
		fc.e.Emit(bytecode.OpGetIterator, iter, rsrc, getC)
		restore()

		// IteratorClose on abrupt exit (the ES ForIn/OfBodyEvaluation requirement): break / labeled
		// exit / return / throw out of the loop must call the iterator's return(). A finally-style
		// handler over the body lets the runtime close on a throw/return unwinding through it (correctly
		// ordered against any inner try/finally); break and outer-targeting jumps close at compile time.
		// A normal `continue` (back-edge) and natural exhaustion do NOT close. closeSync uses the sync
		// OpIterClose; closeAwait runs AsyncIteratorClose (GetMethod return, call, AWAIT) — the await
		// works mid-unwind (try/finally with await).
		//
		// A SUSPENDABLE frame closes too: the close rides the same finally-style handler for-AWAIT
		// uses, and for-await only compiles inside a suspendable frame. The handler and the close
		// pads' registers park and restore with the rest of the frame across a yield like any other
		// loop state.
		closeSync := !n.Await
		closeAwait := n.Await
		var kindReg uint16
		var prologReg uint16 = 0xFFFF // tracks "past the iteration prologue" (a throw from next()/done/value must NOT close)
		var pushH int
		closeEnvReg := noEnvSave // the lexEnv parked for Lclose (a throw/return unwinds there from the body's depth)
		if closeSync || closeAwait {
			kindReg = fc.pushTemp() // finally completion kind; the value rides kindReg+1 (runtime-written)
			fc.pushTemp()
			if closeSync || closeAwait { // for-await needs the same gate: see emitAsyncCloseLclose
				prologReg = fc.pushTemp()
				// Type prologReg at the push. It is a danger-set register (the close path reads it,
				// emitCloseAndReraise below), so the native tier spills it at OpPushHandler. The header
				// re-inits it each step, but that write is AFTER the push — so without this the push sees
				// whatever stale temp last used this register (an rtNumber array-literal element), the
				// type-merge degrades to rtUnknown, and lowering bails "handler spill of an untyped
				// register" (nested for-of never reaches native). This pre-push false is redundant at
				// runtime (the header store overwrites before any read); it exists only to make the
				// push-time type a spillable rtBoolean. One store, not a merge/regalloc change.
				fc.loadConst(prologReg, value.False)
			}
			closeEnvReg = fc.saveLexEnv()                            // Lclose runs at the loop's depth, not the body's
			pushH = fc.e.Emit(bytecode.OpPushHandler, 0, kindReg, 1) // A patched to Lclose below
			// A break/continue targeting an OUTER construct leaves through emitCrossing, not through the
			// pads below, so the close has to be on the lexical handler stack for it to be emitted at
			// all. for-await needs the entry as much as sync for-of does: without it a labeled exit ran
			// no AsyncIteratorClose AND left this OpPushHandler armed over dead registers.
			fc.pushIterCloseHandler(iter, closeAwait)
		}
		loopBase := fc.top

		header := fc.here()
		if prologReg != 0xFFFF {
			fc.loadConst(prologReg, value.False) // re-enter the prologue each step
		}
		result := fc.pushTemp()
		restoreEach := fc.markPoint(n.EachPos)
		fc.e.Emit(bytecode.OpIterNext, result, iter, nextReg) // call the cached next() (no argument)
		if !n.Await {
			// The step's Object test apart, so that machine code's step can be next()'s call itself.
			fc.e.Emit(bytecode.OpIterResultCheck, result, 0, 0)
		}
		restoreEach()
		if n.Await { // rec = await iter.next() — unwraps an async iterator's promise (no-op for a sync one)
			awaited := fc.pushTemp()
			restoreAwait := fc.markPoint(n.EachPos) // where V8 puts the frame parked on it, and fails the test
			fc.e.Emit(bytecode.OpYield, awaited, result, 1)
			// Step 7.c tests the SETTLED value, and only it: next() returning a non-object fails after
			// the await, with the frame resumed. Without the test, `next: async () => 5` read
			// done/value off the primitive 5 as undefined and re-entered next() forever.
			fc.e.Emit(bytecode.OpIterResultCheck, awaited, 0, 0)
			restoreAwait()
			result = awaited
		}
		rdone := fc.pushTemp()
		fc.e.Emit(bytecode.OpGetProp, rdone, result, fc.c.propNameConst("done"))
		jExit := fc.e.Emit(bytecode.OpJumpIfTrue, 0, rdone, 0) // done → exit

		// x = result.value — bind the loop target (a name, or a destructuring pattern over the value).
		// For `for await`, result.value is already final: an async iterator yields final values, and the
		// Async-from-Sync adapter (getAsyncIterator) unwraps a sync iterable's promise values in its next().
		rx := fc.pushTemp()
		fc.e.Emit(bytecode.OpGetProp, rx, result, fc.c.propNameConst("value"))
		// Block boundary after the value-bind (for-of→indexed enabling fix). A plain sync for-of's
		// loop body is forced to begin in its OWN bytecode block (a jump target = a leader) by an
		// unconditional jump-to-next emitted here, right after the GetProp("value") that produces the
		// value register `rx`. This gives the hoist pass's for-of→indexed clone flavor a real block
		// boundary to redirect its per-iteration indexed-read step into (cloneOf[bodyBlk]), severing
		// past OpIterNext + both done/value GetProps + their shape-guards — the whole win. Without it,
		// "after value-bind" is a MID-visa-block position (the top of GetProp("value")'s join block,
		// where prologReg/bind/body all follow with no terminator) that remapClone cannot target.
		// Costs one extra unconditional jump per iteration on the fallback/baseline (non-cloned) path;
		// the clone never executes it. Gated to plain sync for-of (the only shape the flavor clones):
		// for-await (OpYield) and using/await-using (extra disposal handler) are excluded up front,
		// and so is a suspendable frame — the flavor never clones one, so the jump would be pure cost.
		if closeSync && !fc.suspendable && n.Kind != "using" {
			jBody := fc.e.Emit(bytecode.OpJump, 0, 0, 0)
			fc.e.PatchTarget(jBody, fc.here())
		}
		if prologReg != 0xFFFF {
			fc.loadConst(prologReg, value.True) // entering binding+body: a throw now closes
		}
		fc.emitFreshIterationBoxes(perIter) // fresh let/const binding per iteration
		if n.Pat != nil {
			fc.bindPatternForOfHead(n.Pat, rx, n.Kind)
		} else {
			fc.bindNameForOfHead(n.Name, rx, n.Kind)
		}
		fc.popTo(loopBase)

		if envIdx >= 0 {
			fc.emitPushBlockEnv(envIdx) // an eval compiled in the body goes direct (sees the head's lexicals)
		}
		restoreTDZ := fc.markLoopVarInitialized(n.Name, n.Pat, n.Kind) // body reads of the loop var skip the redundant per-iteration OpCheckTDZ
		lc := fc.pushLoop(true)
		if n.Kind == "using" || n.Kind == "await using" {
			// `for (using x of y)` / `for (await using x of y)`: each iteration's binding is disposed at the
			// end of that iteration (and on break/continue/return/throw out of it). pushLoop ran first, so a
			// break/continue crosses this disposal handler; the iterator-close handler (if any) is below it,
			// so disposal runs before the iterator is closed.
			async := n.Kind == "await using"
			fc.emitUsingScope([]usingResource{{valueReg: usingForOfSlot.value, methodReg: usingForOfSlot.method, async: async}}, func() {
				mark := fc.top
				tmp := fc.pushTemp()
				fc.emitLoadVar(tmp, n.Name) // the bound iteration value
				// [[ResourceValue]] for THIS iteration, captured here. The name read above happens once,
				// at the head, where it can only mean the head binding; the disposal (which may be
				// emitted at a break deep inside a body that shadows n.Name) reads this slot instead.
				fc.e.Emit(bytecode.OpMov, usingForOfSlot.value, tmp, 0)
				fc.e.Emit(bytecode.OpDisposeMethod, usingForOfSlot.method, tmp, asyncDisposeFlag(async))
				fc.popTo(mark)
				fc.compileStmt(n.Body)
			})
		} else {
			fc.compileStmt(n.Body)
		}
		fc.popLoop()
		restoreTDZ()

		// contTarget is where `continue` lands. Normally that is the header directly; with a per-iteration
		// env it must first pop, or every `continue` would push a second env onto the chain and the loop
		// would grow one env per iteration (unbounded, unlike the one-shot staleness openBlockEnv already
		// documents). The normal back-edge below falls through the same pop.
		contTarget := header
		if envIdx >= 0 {
			contTarget = fc.here()
			fc.envBlockDepth--
			fc.e.Emit(bytecode.OpPopBlockEnv, 0, 0, 0)
		}
		fc.e.EmitJump(bytecode.OpJump, header, 0, 0) // back-edge: the next iteration re-runs .next()

		if closeSync {
			fc.popTryHandler()
			// Natural exhaustion (done): pop the handler but do NOT close — the iterator finished.
			fc.e.PatchTarget(jExit, fc.here())
			fc.e.Emit(bytecode.OpPopHandler, 0, 0, 0)
			jEnd := fc.e.Emit(bytecode.OpJump, 0, 0, 0)
			// break (this loop): pop the handler and close (mid-iteration, so force-close).
			breakClose := fc.here()
			for _, j := range lc.breaks {
				fc.e.PatchTarget(j, breakClose)
			}
			if envIdx >= 0 {
				fc.e.Emit(bytecode.OpPopBlockEnv, 0, 0, 0) // break leaves mid-iteration, before contTarget's pop
			}
			fc.e.Emit(bytecode.OpPopHandler, 0, 0, 0)
			fc.e.Emit(bytecode.OpIterClose, iter, 0, 1)
			jEnd2 := fc.e.Emit(bytecode.OpJump, 0, 0, 0)
			// Lclose: a throw/return unwound here (the runtime already popped the handler); force-close
			// (always mid-iteration), swallowing return()'s error on a throw completion, then re-raise.
			fc.e.PatchTarget(pushH, fc.here())
			fc.restoreLexEnv(closeEnvReg) // the unwind left the per-iteration env (and any body block) behind
			fc.emitCloseAndReraise(iter, 0, kindReg, true, prologReg)
			end := fc.here()
			if jSkipSlowDiag >= 0 {
				fc.e.PatchTarget(jSkipSlowDiag, end) // see zzForOfDropSlow
			}
			if jFastToEnd >= 0 { // the fast indexed loop (which skipped GetIterator/handler/close) lands here
				fc.e.PatchTarget(jFastToEnd, end)
			}
			fc.e.PatchTarget(jEnd, end)
			fc.e.PatchTarget(jEnd2, end)
			for _, j := range lc.continues {
				fc.e.PatchTarget(j, contTarget) // continue advances to the next .next(); handler stays installed
			}
			closeHead()
			fc.popTo(base)
			break
		}

		if closeAwait {
			fc.popTryHandler()
			// for-await close: break / return / throw run AsyncIteratorClose — GetMethod the async
			// iterator's return(), call it, and AWAIT the result. THIS loop's own break is compile-time
			// (the breakClose pad below); a break/continue targeting an outer construct is compile-time
			// too, but emitted at the jump by emitCrossing off the handler-stack entry pushed above;
			// return/throw unwind through the finally-style handler to Lclose (the await works
			// mid-unwind). A continue of THIS loop and natural exhaustion do NOT close. (Not yet: a
			// throw completion propagates a rejected close instead of swallowing it — needs
			// try-around-await; no test exercises it.)
			// Natural exhaustion (done): pop the handler, no close.
			fc.e.PatchTarget(jExit, fc.here())
			fc.e.Emit(bytecode.OpPopHandler, 0, 0, 0)
			jEnd := fc.e.Emit(bytecode.OpJump, 0, 0, 0)
			// break: pop the handler, async-close, exit.
			breakClose := fc.here()
			for _, j := range lc.breaks {
				fc.e.PatchTarget(j, breakClose)
			}
			if envIdx >= 0 {
				fc.e.Emit(bytecode.OpPopBlockEnv, 0, 0, 0) // break leaves mid-iteration, before contTarget's pop
			}
			fc.e.Emit(bytecode.OpPopHandler, 0, 0, 0)
			fc.emitAsyncIterCloseSeq(iter)
			jEnd2 := fc.e.Emit(bytecode.OpJump, 0, 0, 0)
			// Lclose: a throw/return unwound here (handler already popped); async-close (swallowing the
			// close's error on a throw completion so the original throw wins), then re-raise.
			fc.e.PatchTarget(pushH, fc.here())
			fc.restoreLexEnv(closeEnvReg) // the unwind left the per-iteration env (and any body block) behind
			fc.emitAsyncCloseLclose(iter, kindReg, prologReg)
			end := fc.here()
			fc.e.PatchTarget(jEnd, end)
			fc.e.PatchTarget(jEnd2, end)
			for _, j := range lc.continues {
				fc.e.PatchTarget(j, contTarget)
			}
			closeHead()
			fc.popTo(base)
			break
		}

		// A break leaves mid-iteration, past the pop at contTarget, so it gets its own pad that pops first.
		brk := -1
		if envIdx >= 0 && len(lc.breaks) > 0 {
			brk = fc.here()
			fc.e.Emit(bytecode.OpPopBlockEnv, 0, 0, 0)
		}
		end := fc.here()
		fc.e.PatchTarget(jExit, end) // done: this iteration's env was popped at contTarget, or never pushed
		if brk < 0 {
			brk = end
		}
		for _, j := range lc.breaks {
			fc.e.PatchTarget(j, brk)
		}
		for _, j := range lc.continues {
			fc.e.PatchTarget(j, contTarget) // continue advances to the next .next()
		}
		closeHead()
		fc.popTo(base)

	case *ast.ForStmt:
		// A `for (using x = e; …; …)` head: the resources are evaluated once and disposed when the loop's
		// lexical environment is torn down (loop exit, by any path). Wrap the whole loop in a disposal
		// scope; the head's UsingDecl (n.Init) is captured once inside it (see compileForStmtCore).
		if ud, ok := n.Init.(*ast.UsingDecl); ok {
			restore := fc.openLexScope(usingLexDecls([]ast.Stmt{ud})) // bind the loop-scoped using names
			resources := fc.allocUsingResources([]ast.Stmt{ud})       // assign method slots (compileStmt(n.Init) captures)
			fc.emitUsingScope(resources, func() { fc.compileForStmtCore(n) })
			restore()
			break
		}
		fc.compileForStmtCore(n)

	case *ast.BreakStmt:
		lc := fc.breakTarget(n.Label)
		if lc == nil {
			fc.c.undefinedTarget(n.Label, "Illegal break statement") // ContainsUndefinedBreakTarget: a spec Early Error
		}
		// Leave every try handler between here and the target, balance the env chain, and jump to the
		// break pad — all of it in emitAbruptJump, because a crossed finally does not finish the sequence
		// here: it suspends the walk, jumps into its one shared body, and resumes the rest at that body's
		// tail (finRegion).
		fc.emitAbruptJump(lc, false)

	case *ast.ContinueStmt:
		lc := fc.continueTarget(n.Label)
		if lc == nil {
			fc.c.undefinedTarget(n.Label, "Illegal continue statement: no surrounding iteration statement") // ContainsUndefinedContinueTarget
		}
		fc.emitAbruptJump(lc, true)

	case *ast.WhileStmt:
		// while (cond) body — test before each iteration; continue re-tests, break exits.
		fc.resetCptn() // V starts undefined (the loop's completion replaces the prior value)
		lc := fc.pushLoop(true)
		loopBase := fc.top
		header := fc.here()
		jExit := fc.emitBranchUnless(n.Cond, loopBase) // fused compare-and-branch for a relational test
		if t, ok := literalTruthiness(n.Cond); ok && !t && skippable(n.Body) {
			fc.popLoop()
			fc.patchTargets(jExit, fc.here())
			break
		}
		fc.compileStmt(n.Body)
		fc.popLoop()
		fc.e.EmitJump(bytecode.OpJump, header, 0, 0) // back-edge to the test
		end := fc.here()
		fc.patchTargets(jExit, end)
		for _, j := range lc.breaks {
			fc.e.PatchTarget(j, end)
		}
		for _, j := range lc.continues {
			fc.e.PatchTarget(j, header) // continue re-tests the condition
		}

	case *ast.DoWhileStmt:
		// do body while (cond) — the body runs once before the first test; continue tests, break exits.
		fc.resetCptn()
		lc := fc.pushLoop(true)
		loopBase := fc.top
		top := fc.here()
		fc.compileStmt(n.Body)
		cont := fc.here() // continue lands at the trailing test
		if t, ok := literalTruthiness(n.Cond); ok {
			if t {
				fc.e.EmitJump(bytecode.OpJump, top, 0, 0)
			}
		} else {
			rc := fc.compileExpr(n.Cond)
			fc.e.EmitJump(bytecode.OpJumpIfTrue, top, rc, 0) // loop back while truthy
		}
		fc.popTo(loopBase)
		fc.popLoop()
		end := fc.here()
		for _, j := range lc.breaks {
			fc.e.PatchTarget(j, end)
		}
		for _, j := range lc.continues {
			fc.e.PatchTarget(j, cont)
		}

	case *ast.SwitchStmt:
		// switch (disc) { cases } — evaluate disc once, then `disc === test` in source order jumping
		// to the first matching case body; bodies fall through (no implicit break); break exits.
		// default (wherever it appears) is the fallback when nothing matches.
		fc.resetCptn()           // switch completes with its V accumulator (undefined if no case runs a value)
		lc := fc.pushLoop(false) // break-only (continue does not target a switch)
		base := fc.top
		rdisc, ok := uint16(0), true // kept live below the bodies; a plain local is read in place when no case test can store to it
		for _, cs := range n.Cases {
			ok = ok && (cs.Test == nil || exprPureForLocals(cs.Test))
		}
		if ok {
			rdisc, ok = fc.forwardableSlot(n.Disc)
		}
		if !ok {
			rdisc = fc.compileExpr(n.Disc)
		}
		// The CaseBlock is one lexical scope: bind every case body's let/const/class (TDZ-initialized
		// now, before the case-test/body evaluation), so they don't leak past the switch. var/function
		// stay function-flat. Restored after the bodies so a later reference is unbound (ReferenceError).
		var caseLex []lexDecl
		for _, cs := range n.Cases {
			caseLex = append(caseLex, fc.blockLexDecls(cs.Body)...)
		}
		restoreCaseLex := fc.openLexScope(caseLex)
		// Publish the CaseBlock's lexicals on the runtime chain before anything that could resolve
		// through it is created — the case-test expressions, the block functions' closures, and every
		// nested function in a case body. The pop is placed by hand below (at `end`), because that is
		// where the switch's own breaks are patched to land: emitting it after `end` would let a
		// `break` walk out with the record still on the chain.
		var caseStmts []ast.Stmt
		for _, cs := range n.Cases {
			caseStmts = append(caseStmts, cs.Body...)
		}
		caseEnvIdx := fc.lexEnvShape(caseStmts, caseLex)
		popCaseEnv := func() {}
		if caseEnvIdx >= 0 {
			popCaseEnv = fc.pushLexEnv(caseEnvIdx)
			lc.envDepth = fc.envBlockDepth // the switch pushed its env AFTER pushLoop; `end` pops it
		}
		fc.emitBlockFuncs(caseLex) // block-local functions are created at CaseBlock entry, visible across all cases
		caseJumps := make([]int, len(n.Cases))
		defaultIdx := -1
		for i, cs := range n.Cases {
			if cs.Test == nil {
				defaultIdx, caseJumps[i] = i, -1
				continue
			}
			mark := fc.top
			rt := fc.compileExpr(cs.Test)
			caseJumps[i] = fc.e.Emit(bytecode.OpJumpIfStrictEq, 0, rdisc, rt)
			fc.popTo(mark)
		}
		jNoMatch := fc.e.Emit(bytecode.OpJump, 0, 0, 0) // nothing matched → default or end
		caseStarts := make([]int, len(n.Cases))
		for i, cs := range n.Cases {
			caseStarts[i] = fc.here()
			// A case body is reached by a JUMP, not by falling forward, so no initializer proved
			// earlier in the CaseBlock has necessarily run: `case 2:` can read a `const` declared
			// under `case 1:` and must still throw. Drop every mark at each case entry.
			clear(fc.tdzInit)
			fc.markArrayReserves(cs.Body)
			for _, st := range cs.Body {
				fc.compileStmt(st)
			}
		}
		end := fc.here() // both `break` and the no-match jump land HERE, on the pop, then fall through
		popCaseEnv()
		restoreCaseLex() // unbind the CaseBlock lexicals — a reference past the switch is now unbound
		for i := range n.Cases {
			if caseJumps[i] >= 0 {
				fc.e.PatchTarget(caseJumps[i], caseStarts[i])
			}
		}
		if defaultIdx >= 0 {
			fc.e.PatchTarget(jNoMatch, caseStarts[defaultIdx])
		} else {
			fc.e.PatchTarget(jNoMatch, end)
		}
		fc.popLoop()
		for _, j := range lc.breaks {
			fc.e.PatchTarget(j, end)
		}
		fc.popTo(base) // release the discriminant

	case *ast.LabeledStmt:
		// label: body. A BreakableStatement (loop or switch) manages its own break/continue context, so
		// we just hand it the label — via pendingLabels — to adopt. Any other labeled statement gets a
		// break-only target so `break label` can exit it.
		//
		// The BreakableStatement may sit under a CHAIN of further LabelledStatements, and 14.13.3
		// hands it the whole accumulated label set: `A: B: for(;;)` is one loop labeled «A, B». So the
		// chain forwards — each arm appends its own label and recurses — and the loop's pushLoop adopts
		// the lot. Without it `continue A` was rejected as ContainsUndefinedContinueTarget (the inner
		// arm's hand-built context is isLoop=false, and continueTarget refuses a non-loop label), and
		// `break A` out of a `A: B: for await (…)` left through the hand-built pad instead of the
		// loop's own, skipping its AsyncIteratorClose.
		if labelChainBreakable(n.Body) {
			fc.pendingLabels = append(fc.pendingLabels, n.Label)
			fc.compileStmt(n.Body) // a nested LabeledStmt re-enters here and appends its own label
			fc.pendingLabels = nil // defensive: the loop/switch consumed it
		} else {
			// handlerDepth is NOT optional here, and this is the one loopCtx built by hand rather than by
			// pushLoop. Left at 0 it says "every try handler in the frame lies between a `break L` and this
			// label", so emitCrossing leaves all of them at the jump — a finally body then runs at the break
			// AND again at the try's own exit (`try { L: { break L } } finally {}` gave "abffz" where Node 23
			// gives "abfz"), a crossed catch emits a spurious OpPopHandler that disarms a still-live handler,
			// and a crossed `using` disposes twice.
			ctx := &loopCtx{labels: []string{n.Label}, handlerDepth: len(fc.handlerStack), envDepth: fc.envBlockDepth}
			fc.loops = append(fc.loops, ctx)
			fc.compileStmt(n.Body)
			fc.popLoop()
			end := fc.here()
			for _, j := range ctx.breaks {
				fc.e.PatchTarget(j, end)
			}
		}

	case *ast.ImportDecl:
		if !fc.c.module {
			fc.c.bail("import outside module")
		}
		if fc.c.importsHoisted {
			return // already linked at the prologue (before function hoisting)
		}
		fc.c.validateImportAttrs(n.Attributes)
		// Resolve+evaluate the source module once (OpRequireModule, synchronous; same op the re-export
		// trailer uses), then bind the locals off its namespace. A side-effect-only `import "mod"` (no
		// bindings) still runs the op so the module evaluates. Live-binding / circular semantics are the
		// existing namespace-snapshot limitation (shared with dynamic import and `export … from`).
		mark := fc.top
		ns := fc.pushTemp()
		fc.loadName(ns, n.Source) // the specifier as a string value
		switch n.Phase {
		case ast.PhaseSource:
			// `import source x from "mod"`: LOAD the module (never link, never evaluate) and bind x to its
			// [[ModuleSource]] — InitializeEnvironment 7.d.v. A module record with no [[ModuleSource]] (a
			// Source Text Module Record, i.e. every module this engine compiles itself) makes the op throw
			// a SyntaxError instead, so nothing binds. The binding is the module source OBJECT, not an
			// export box, so there is no OpAliasImport: like a namespace import, it is a value that is
			// already final the moment the module is loaded.
			fc.e.Emit(bytecode.OpRequireModule, ns, ns, 1)
			if n.Default != "" {
				if !fc.emitStoreVar(n.Default, ns) {
					fc.emitGlobalStore(n.Default, ns, 0)
				}
			}
			fc.popTo(mark)
			return
		case ast.PhaseDefer:
			// `import defer * as ns from "mod"`: load and link the graph, bind the module's DEFERRED
			// namespace, evaluate nothing. The grammar admits only a NameSpaceImport here, so this is the
			// declaration's single binding — and it binds the namespace OBJECT, not an export box, so no
			// OpAliasImport (a deferred namespace has no exports to alias until it is first touched).
			fc.e.Emit(bytecode.OpRequireModule, ns, ns, 2)
			if !fc.emitStoreVar(n.Namespace, ns) {
				fc.emitGlobalStore(n.Namespace, ns, 0)
			}
			fc.popTo(mark)
			return
		}
		// PhaseEvaluationTrigger: this REQUIRES "mod" (starts its evaluation) without waiting for an async
		// dependency to settle — safe even when this declaration DOES bind a name, because every bind
		// below is a LIVE box alias (OpAliasImport) or the namespace object itself, never a value
		// snapshot; the OpModuleDepPending loop after this prologue is what actually waits, before this
		// module's own body can read any of those boxes. See its doc.
		fc.e.Emit(bytecode.OpRequireModule, ns, ns, bytecode.PhaseEvaluationTrigger)
		if n.Namespace != "" { // import * as ns from "mod"
			if !fc.emitStoreVar(n.Namespace, ns) { // a module's import binds a <main> local; else a global lexical
				fc.emitGlobalStore(n.Namespace, ns, 0)
			}
		}
		bindProp := func(local, imported string) {
			// A module's import binds a LIVE view: rebind the local's box to the namespace's box for the
			// imported name (OpAliasImport). Module isolation boxes every top-level binding, so the local is
			// a boxed register; a non-boxed target (non-module fallback) takes a snapshot.
			if ref := fc.resolveVar(local); ref.kind == varBoxed {
				fc.e.Emit(bytecode.OpAliasImport, ref.idx, ns, fc.c.propNameConst(imported))
				return
			}
			v := fc.pushTemp()
			fc.e.Emit(bytecode.OpGetProp, v, ns, fc.c.propNameConst(imported))
			if !fc.emitStoreVar(local, v) {
				fc.emitGlobalStore(local, v, 0)
			}
			fc.popTo(v)
		}
		if n.Default != "" { // import d from "mod" → ns.default
			bindProp(n.Default, "default")
		}
		for _, sp := range n.Named { // import { a, b as c } from "mod"
			bindProp(sp.Local, sp.Imported)
		}
		fc.popTo(mark)

	case *ast.ExportDecl:
		if !fc.c.module {
			fc.c.bail("export outside module")
		}
		// Re-export / star forms pull bindings from another module (resolved by OpRequireModule in the
		// namespace trailer). They declare no local bindings, so they only record export entries here.
		if n.Source != "" {
			switch {
			case n.Star && n.StarAs != "": // export * as ns from "mod"
				fc.c.exports = append(fc.c.exports, exportEntry{exported: n.StarAs, source: n.Source, starNs: true})
			case n.Star: // export * from "mod"
				fc.c.exports = append(fc.c.exports, exportEntry{source: n.Source, star: true})
			default: // export { a, b as c } from "mod"
				for _, sp := range n.Named {
					fc.c.exports = append(fc.c.exports, exportEntry{exported: sp.Exported, local: sp.Local, source: n.Source})
				}
			}
			return
		}
		if n.Star { // `export *` with no source is not valid
			fc.c.bail("export * without a source")
		}
		switch {
		case n.Decl != nil:
			// `export [default] <var|let|const|function|class>`: compile the declaration exactly as if
			// unexported (it binds top-level names on the module scope), then record the exports. A
			// default-exported declaration surfaces only under "default" (its own name is a local binding).
			fc.compileStmt(n.Decl)
			names := fc.c.declaredNames(n.Decl)
			if n.IsDefault {
				fc.c.recordExport("default", names[0])
			} else {
				for _, name := range names {
					fc.c.recordExport(name, name)
				}
			}
		case n.Default != nil:
			// `export default <expr>`: evaluate into the synthetic local "*default*" (reserved by
			// collectDecls), then export it as "default".
			mark := fc.top
			// NamedEvaluation: an ANONYMOUS default-exported class/function is named "default"
			// (`export default class {}` → C.name === "default"); a named one keeps its own name and a
			// non-function-like default expression is unaffected (compileNamedExpr only names anon funcs).
			rv := fc.compileNamedExpr(n.Default, "default")
			if !fc.emitStoreVar("*default*", rv) {
				fc.emitGlobalStore("*default*", rv, 0) // synthetic export name → global object (not a bare lexical)
			}
			fc.popTo(mark)
			fc.c.recordExport("default", "*default*")
		default:
			// `export { a, b as c };` (no source): the locals are declared elsewhere in the body.
			for _, sp := range n.Named {
				fc.c.recordExport(sp.Exported, sp.Local)
			}
		}

	default:
		fc.c.bail("statement %T", s)
	}
}

// funcCompiler compiles one function body: an instruction emitter, the named-local slot
// table, and the temporary-register allocation stack above the locals.
//
// Register window layout: slots [0, tempBase) are the function's named locals (one per
// hoisted var/let/const), addressed by name through locals; slots [tempBase, top) are the
// LIFO temporaries compileExpr allocates. top is the next free temporary and maxReg the
// high-water mark → NumRegs. A function with no declarations has tempBase==0, so its
// temporaries start at r0.
type funcCompiler struct {
	// body is the function's own statement list (the closure splice's bet scan reads it); closureBets
	// caches that scan, for every name; aliasBoxes marks the box registers a closure splice bound (their
	// OpGetBox/OpSetBox are unkeyed); closureSpliceDepth > 0 while a closure-spliced body compiles.
	body               []ast.Stmt
	closureBets        map[string][]ast.Expr
	aliasBoxes         map[uint16]bool
	closureSpliceDepth int
	// The general inliner's state (inline.go): inlineStack is the FuncProtos whose bodies are being
	// inlined right now (outermost first; its length is the depth), inlinedInstrs the callee bytecode
	// this function has taken in so far, spliceThis the register a spliced body's `this` reads (nil
	// outside one), and inlineBound the names a spliced body binds, each with the FuncProto it is
	// known to hold (-1 for none).
	inlineStack   []int
	inlinedInstrs int
	spliceThis    *uint16
	inlineBound   map[string]int32
	// inlineLex maps an inlined body's let/const names to the slots spliceBodyOpts gave them (nil
	// outside such a body); openLexScope binds those instead of reserve slots.
	inlineLex map[string]uint16
	// constIdent maps a name to the constant it currently denotes, for the constant-trip unroll
	// (unroll.go). A read of such a name compiles to the literal rather than a slot load — which is
	// the point of that transform. Non-nil only while a body is being
	// replicated, and only for a counter unrollScan proved is never written or captured.
	constIdent map[string]float64
	c          *compiler
	e          bytecode.Emitter
	strict     bool              // compiled in strict mode (directive here or inherited)
	locals     map[string]uint16 // name → register slot in [0, tempBase)
	tempBase   uint16            // first temporary register (== number of named locals)
	top        uint16
	maxReg     uint16
	label      int // 1 + the last instruction index here() handed out, the latest possible jump target
	// Block lexical scoping. A let/const/class inside a nested block is NOT a function-scope local;
	// it gets a slot in the reserved region [blockLexBase, blockLexBase+lexReserve) (lexReserve is
	// counted in collectDecls, the region sized into tempBase). compileBlock hands out slots from
	// lexCursor as it enters blocks (no per-sibling reuse — slots are unique, the window just grows)
	// and binds names by save/restore over locals/lexical/constNames, so resolveVar/isConstBinding
	// keep resolving the innermost binding with no change. boxLocals mirrors compileFunc's "this
	// function has a nested function → box captured locals" decision, so compileBlock boxes block
	// lexicals (fresh box per entry → per-iteration capture for body-block lets).
	blockLexBase uint16
	lexCursor    uint16
	lexReserve   uint16
	// lexLimit is blockLexBase+lexReserve — the exclusive end of the reserved region, frozen at
	// reserveBlockLex. openLexScope's overflow bail tests tempBase instead, which sraAllocSlot can RAISE
	// mid-compile; the hidden using slots (allocHiddenLexSlot) test this, so their bound is the region
	// collectDecls actually sized and an undersized reserve cannot hide behind a later SRA slot.
	lexLimit  uint16
	boxLocals bool
	// tdzInit is the set of lexical register slots proven definitely-initialized (out of the TDZ) at the
	// current emit point → their reads skip the redundant OpCheckTDZ. Keyed by SLOT (not name) so a nested
	// block that shadows the name with its own let/const — a fresh, higher lexCursor slot — keeps its guard.
	// Populated (and restored) around the for-in/for-of loop-var binding's body via markLoopVarInitialized,
	// which is re-initialized every iteration before the body runs.
	tdzInit map[uint16]bool
	// tdzLoads are the OpLoadTDZ a scope entry emitted for a plain lexical slot, and tdzRead the slots an
	// access found possibly still in the dead zone: retractTDZLoads drops the loads no such access needs.
	tdzLoads []tdzLoad
	tdzRead  map[uint16]bool
	// upvalsSlot: a closure's first instruction is reserved for keepUpvals.
	upvalsSlot bool
	// capturedNames is the over-approximated set of names any nested subtree could resolve to
	// one of this function's bindings (capture.go); consulted through nameCaptured wherever
	// boxLocals decides to box. nil = box-all (env-mode).
	capturedNames *captureSet
	// byValue is the subset of capturedNames whose closures capture the VALUE at closure birth instead
	// of sharing a box (valuecapture.go): such a binding stays an unboxed register here, and a nested
	// function's upvalue for it is a FromParentLocal ByValue source.
	byValue map[string]bool
	// lenOnlyLocals is the set of function-scope local names that are "length-only string locals":
	// a single simple `var s = <foldable string producer>` binding whose ONLY other references are
	// non-computed, non-optional `s.length` reads (lenlocal.go). The declaration stores the length
	// directly (compileLengthOf — the string is never materialized) and each `s.length` read compiles
	// to a plain load of s. nil / empty when nothing qualifies. Populated after the capture pre-pass
	// (needs !captured) in compileFunc; never populated at program scope (top-level vars are globals).
	lenOnlyLocals map[string]bool

	// fastForOf is set only while a for-of fast path's BODY compiles; see fastForOfCtx.
	fastForOf *fastForOfCtx
	// fastForOfRegions accumulates this function's throw-close regions (FuncProto.FastForOf).
	fastForOfRegions []bytecode.FastForOfRegion
	// mapHint names the identifiers whose latest compiled write was `new Map(...)` (mapforof.go).
	mapHint map[string]bool
	// positions is this function's pc→source-position side table (FuncProto.Positions; markPos).
	positions []bytecode.PosEntry
	// holes names the binding of each instruction that can find one in its dead zone, Pos holding the
	// name's constant (FuncRare.HoleNames; noteHole).
	holes []bytecode.PosEntry
	// evals gives each direct eval the position of its source's check (FuncRare.EvalPositions; noteEval).
	evals []bytecode.PosEntry
	// thisUpval is 1 + the upvalue an arrow's super references read `this` from (superThis).
	thisUpval uint16
	// ctorPos is, in a derived class's explicit constructor, the '(' of its parameters and the '}'
	// closing its body, where V8 puts its entry and the check that a `return` comes after super();
	// zero elsewhere (emitReturn).
	ctorPos [2]ast.Pos
	// pending is an expression position not yet given to an instruction (pendPos), and the first
	// instruction it may go to (pendAt); see expressionPos.
	pendPos ast.Pos
	pendAt  int
	// stmtAt is 1 + the instruction a statement's position was marked on, while that instruction is not
	// yet emitted; 0 otherwise. See expressionPos.
	stmtAt int
	// inlineRuns are the calls this function inlined (FuncProto.Inlines; inlinerun.go), and callPos the
	// source position of the call expression compiling.
	inlineRuns []bytecode.InlineRun
	callPos    uint32

	// argsLenOnly: every reference to `arguments` in this function is `arguments.length`
	// (argumentsLengthOnly), so ArgumentsReg holds the COUNT as a Number rather than an object and
	// `arguments.length` compiles to a plain load of it.
	argsLenOnly bool
	// sraLocals is the set of scalar-replaced local names (sralocal.go): a single `var/let/const p =
	// <object/array literal>` binding whose ONLY references are recognized static field accesses. Each
	// field of the literal is stored into a dedicated frame slot at the declaration (no OpNewObject /
	// OpDefineProp / OpNewArray) and each `p.key` read/write compiles to a plain register move — the
	// object is never materialized. nil / empty when nothing qualifies. Populated after the capture
	// pre-pass (needs the final capture set) in compileFunc; never populated at program scope.
	sraLocals map[string]*sraObject
	// sinkLocals are this function's write-only locals (sraSinkSet): a statement `name = v;` stores
	// nothing (compileSinkAssign), it only evaluates v.
	sinkLocals map[string]bool
	// sraArrays: the guarded `new Array(n)` scalar-replacement candidates, by declaration (sranewarray.go).
	sraArrays map[*ast.VarDecl]*sraArrayCand
	// arrayReserve maps an empty array literal a loop is about to push onto to the spare capacity it is
	// born with (arrayreserve.go; OpNewArrayRes). Keyed by node, so a list compiled twice reads it twice.
	arrayReserve map[*ast.ArrayLit]uint16
	// sraForOfEntries: Map for-of head bindings scalar-replaced on the fast path (sralocal.go).
	sraForOfEntries map[string]*sraForOfEntry
	// spliceLocals is the set of direct-call-spliced local names (splicelocal.go): a single `var/let/const
	// c = <FuncLit>` binding whose ONLY references are the declaration and direct calls `c(args)`. No
	// closure is materialized for c (no OpMakeClosure); each `c(args)` compiles the FuncLit body inline in
	// this function. spliceFuncs is the matching set of marked FuncLit pointers (hidden from the capture
	// pre-pass so a local used only by the spliced closure stays unboxed; compileFuncLit panics if it ever
	// reaches one — a marked FuncLit is always spliced, never compiled). Both nil at program scope.
	spliceLocals map[string]*spliceInfo
	spliceFuncs  map[*ast.FuncLit]bool
	// spliceSinks are the write-only locals a splice mark relied on (spliceSinkSet): a statement
	// `sink = c;` was counted as a dead use of the spliced c, so its store must be dropped — they are
	// merged into sinkLocals after the SRA pre-pass.
	spliceSinks map[string]bool
	// spliceBodyNames is the over-approximated set of names referenced INSIDE the marked splice FuncLit
	// bodies. Those bodies are inlined into this function, so their accesses to an enclosing local become
	// own-code accesses the later own-code pre-passes (SRA / lenlocal) never scanned — those passes exclude
	// any name in this set (it might be read as a value, or via a fresh key, inside a spliced body).
	spliceBodyNames map[string]bool
	// spliceRet, when non-nil, redirects every `return` reached by compileStmt to a Mov-into-slot + Jump-
	// to-join instead of OpReturn (v3): the current statement being compiled is inside a spliced body, whose
	// `return` must NOT return from the ENCLOSING function. compileSplicedCall sets/restores this around each
	// spliced call's body compile (save/restore makes nested splices — a spliced body calling another
	// splice-local — resolve returns against the correct (innermost) result slot).
	spliceRet *spliceReturn
	// spliceSRANext hands the next spliceBody a factory declaration's field slots (factorysra.go);
	// spliceBodyOpts moves it into the spliceRet it creates.
	spliceSRANext *spliceSRA
	// spliceIIFEs is the set of directly-invoked FuncLit callees to inline at their own call site
	// (splicelocal.go): `(function(){…})()` / `(()=>{…})()`. Keyed by the callee FuncLit pointer (an IIFE
	// callee is never name-bound, so unlike spliceLocals there is no name to key on — and, having never been
	// given a name, it cannot escape by construction: no counting invariant / dominance check is needed,
	// only spliceability + exact arity + non-optional/no-spread gate it). nil when none.
	spliceIIFEs map[*ast.FuncLit]*spliceInfo
	// globalVars are the script-level var names. At script (main) scope a `var` is a property of
	// the global object — not a main-frame local — so a nested function can read it without a
	// closure (real script semantics). Ordered + deduped; nil in nested functions, whose vars are
	// locals. compileProgram hoist-binds each to undefined, and a script-level VarDecl/read/write
	// resolves through OpGetGlobal/OpSetGlobal (resolve returns !ok for them).
	globalVars nameList
	// globalFuncs are the script-level function-declaration names (a subset of the var-scoped names,
	// kept separately so the loader's GlobalDeclarationInstantiation check can apply the function-
	// specific CanDeclareGlobalFunction rule). Ordered + deduped; nil in nested functions.
	globalFuncs nameList
	// annexBEvalNames are a DIRECT-EVAL unit's Annex-B B.3.2.3 block-function names — the var bindings
	// EvalDeclarationInstantiation creates in the CALLER's variable environment for a sloppy block-level
	// function. Kept out of globalVars because the two lists feed different spec steps: globalVars
	// (→ EvalVarNames) is the eval's VarDeclaredNames, which step 3.d's conflict walk turns into a
	// SyntaxError when an intervening scope already binds the name, while a block function is NOT a
	// VarDeclaredName and step 9's Annex-B insertion has no such early error — `function f(){ let z;
	// eval("{ function z(){} }") }` is legal. Ordered + deduped; nil outside a direct-eval unit.
	annexBEvalNames nameList
	// lexical is the set of let/const local names in this function. Their slots start as the TDZ
	// sentinel (OpLoadTDZ) at entry, a non-boxed local read is guarded by OpCheckTDZ, and a bare
	// `let x;` writes undefined to leave the dead zone. globalLexical is the script-level equivalent:
	// let/const at the top level, bound on the global object as the sentinel at entry (vs globalVars,
	// which bind undefined). A captured-then-boxed lexical, an upvalue, or a global read throws on the
	// sentinel in the VM directly, so only the non-boxed local read needs the compiler-emitted check.
	lexical       map[string]bool
	globalLexical nameList
	// constNames / globalConst are the subset of lexical bindings declared `const` (local and
	// script-level respectively). Assignment to a const binding is always a TypeError, so an
	// assignment that resolves to one of these names compiles to OpThrowTypeError (after the RHS is
	// evaluated, for spec-correct timing) instead of a store. isConstBinding resolves a name across
	// the scope chain like resolveVar.
	constNames  map[string]bool
	globalConst []string
	// FDI arguments-object shadow. allowArgShadow is set (before collectDecls) when a body `let/const
	// arguments` may legally split from the implicit param-env arguments object — i.e. the function has
	// parameter expressions, uses arguments, is a non-arrow, and is not on the env-mode (direct-eval)
	// path. argumentsReg is the materialized arguments-object slot (mirrored here for collectDecls to
	// compare against). argShadow is set by collectDecls when it records the split (paramSlot=the object,
	// bodySlot=a fresh `let arguments` slot); compileFunc switches the body over to bodySlot after
	// parameter entry, so the param defaults still read the object.
	allowArgShadow bool
	argumentsReg   uint16
	argShadow      *argShadowInfo
	// FDI step 28 body-var environment. When the function has parameter expressions the body gets a
	// variable environment DISTINCT from the parameter one, so a body `var` (or function declaration)
	// whose name is also a parameter BoundName is a SEPARATE binding, seeded with a COPY of the
	// parameter's value (step 28.d.ii — undefined instead when the name is a function declaration's,
	// which hoistFuncDecls then fills). shadowParams is that parameter binding set, non-nil only while
	// collectDecls runs over the body of an eligible function; bodyVarShadow is what collectDecls
	// recorded, keyed by name. fc.locals keeps pointing at the PARAMETER slot until the parameter entry
	// code has been emitted — that is what makes a closure built in a default capture the parameter —
	// and compileFunc then switches each name to its body slot.
	shadowParams  map[string]bool
	bodyVarShadow map[string]*bodyVarShadowInfo
	// loops is the stack of enclosing break/continue contexts (loops and switches), innermost last,
	// used to resolve break and continue to forward jumps patched once the exit/continue points are
	// known. A switch is a break-only context; a labeled non-loop statement is a break-only context
	// carrying its label.
	loops []*loopCtx
	// pendingLabels carries the LABEL SET a LabelledStatement (or a chain of them) hands to the
	// loop/switch it wraps, so that `continue label` / `break label` can target it. It is a SET, not a
	// single label: 14.13.3 LabelledEvaluation hands its LabelledItem the ACCUMULATED set, and a
	// LabelledItem that is itself a LabelledStatement passes it further down — so `A: B: for(;;)` gives
	// the loop the set «A, B» and `continue A` targets it. Consumed (cleared) when the context is pushed.
	pendingLabels []string
	// withScopes is the stack of enclosing `with (obj)` scopes, innermost last. While non-empty, a bare
	// identifier read/write resolves dynamically — check each with-object for the name, then fall back to
	// the normal local/global. Empty in nested functions (a closure over the with-scope is deferred), so
	// their identifiers resolve normally.
	withScopes []withScope
	// patResolveLeaves is set while compiling a destructuring pattern whose identifier leaves are bound by
	// ResolveBinding + PutValue against the RUNNING lexical environment — BindingInitialization with
	// `environment` = undefined (a `var` declaration, a `for (var … of …)` head) and
	// DestructuringAssignmentEvaluation. A let/const/catch/parameter pattern instead calls
	// InitializeBinding on a fixed record and never consults the chain. Inside a `with` the difference is
	// observable, so the flag rides the whole recursive walk (see withLeafRouted).
	patResolveLeaves bool
	// withRefRead is the `with` target Reference a compound assignment has already created, live only
	// while its right-hand side compiles: the ONE identifier read the desugaring synthesized reads
	// through it instead of resolving the name again. nil everywhere else.
	withRefRead *withCapturedRef
	// cptnReg is the register holding the running statement completion value for a script / eval `<main>`
	// (the value `eval(...)` returns). -1 = not tracked (function bodies — their value is via `return` —
	// and modules). A value-producing statement writes it; a loop/switch resets it to undefined at entry
	// (an iteration statement always completes normally with V, undefined if no productive iteration).
	cptnReg int
	// asyncGen marks this function as an `async function*` body, so `yield*` (async delegation) bails
	// rather than mis-using the sync iterator protocol. Set from compiler.nextAsyncGen at construction.
	asyncGen bool
	// suspendable marks a generator / async / async-generator body, where any statement could contain a
	// yield/await (set from compiler.nextSuspendable): it forbids duplicate parameters. handlerStack is the lexical stack of
	// active try handlers (catch and finally) at the current point; a break/continue crossing them leaves
	// each in turn (see emitCrossing) — loopCtx.handlerDepth records the stack height at the loop.
	// Crossing a finally is NOT restricted here: the body is not relocated to the jump site, so a
	// yield/await in it keeps its one compile-time home (finRegion).
	suspendable bool
	// generator marks a generator or async generator body (compiler.nextGenerator): return() resumes it
	// at a yield, a completion no for-of fast path's elided iterator could close, so it takes none. An
	// async body is only resumed with a value or a throw, which closes the elided iterators it leaves
	// (stepFrame).
	generator    bool
	handlerStack []handlerEntry
	// usingSlots maps a `using`/`await using` declaration to the hidden reserve slot PAIR (value, method)
	// assigned to each of its bindings by the enclosing using-scope (allocUsingResources), so
	// compileUsingDecl captures each resource's [[ResourceValue]] and dispose method into the right
	// slots. See using.go.
	usingSlots map[*ast.UsingDecl][]usingSlot
	// usesNewTarget is set when a NewTargetExpr compiles in this function, so its FuncProto reserves
	// the new.target metadata slot OpLoadNewTarget reads (precise — no separate scan needed).
	usesNewTarget bool
	// Closures. parent links to the enclosing function (nil at script scope), so resolveVar walks
	// outward. captured is the set of THIS function's local slots a nested function closes over — boxed
	// at entry (computed up front in compileFunc from nested functions' free variables). upvals is this
	// function's free variables in capture order (→ FuncProto.Upvalues), deduped by upvalIndex.
	parent     *funcCompiler
	captured   map[uint16]bool
	upvals     []upvalEntry
	upvalIndex map[string]uint16
	// declFuncs maps the name of each function declared at this function's top level (a local, not
	// a global) to its declaration, FuncProto index and hoisted slot -- nil for a name declared more
	// than once. The inlined array loops splice such a callback (arraymethod.go namedSpliceable).
	declFuncs map[string]*declFunc
	isArrow   bool // an arrow function: `this` (and a synthetic thisBinding local) is lexical, not own
	// paramNames is the BoundNames of this function's formals — simple names, destructured leaves and
	// the rest name — in source order. paramTDZ is the subset of those bindings that
	// FunctionDeclarationInstantiation has created but NOT yet initialized: 10.2.11 step 21.b creates
	// every parameter binding uninitialized (when the list has no duplicates) and
	// IteratorBindingInitialization then initializes them one at a time, left to right. That is the
	// parameter temporal dead zone: READING a name still in it is a ReferenceError (9.1.1.1.6
	// GetBindingValue step 2) and so is WRITING it (9.1.1.1.5 SetMutableBinding step 4). The parameter
	// entry code is emitted in exactly the order it runs, so dropping each name as its initialization is
	// emitted makes this compile-time set the runtime dead zone. A position-based frontier could not
	// express it: a destructured parameter's leaves all share one position yet leave the dead zone one
	// at a time, and a leaf's own default must see the earlier leaves live.
	// inParamEntry says the parameter entry code is what is currently compiling (the body sees every
	// parameter live). Only a DIRECT same-function reference is caught; one deferred into a nested
	// closure is not — the register holds the caller's argument, never a dead-zone sentinel.
	paramNames   []string
	paramTDZ     map[string]bool
	inParamEntry bool
	// selfName is a named function expression's own name (the immutable self-binding), or "". It is
	// excluded from the published env shape so a direct eval resolves it like indirect (an immutable
	// binding a sloppy eval assignment must not mutate); the spec-correct self-name env is deferred.
	// selfReg is the local slot it binds to — a write to that slot is immutable (sloppy ignore / strict
	// TypeError); a nested-block `let`/`const`/`class` of the same name shadows it into a different slot.
	selfName string
	selfReg  uint16
	// envRole is this function's direct-eval Environment Record participation (EnvNone/EnvResolved/
	// EnvExpose, from compiler.nextEnvRole). When non-EnvNone the function forces box-all, allocates an
	// activation env at entry, and publishes its function-scope bindings into it (OpEnvPublish) so a
	// direct eval / an env-resolved descendant can resolve those bindings by name.
	envRole uint8
	// superPropOK / superCallOK are this function's static `super` context (for a direct eval in its body):
	// super.x is legal when superPropOK (a method/accessor/constructor), super(...) when superCallOK (a
	// derived constructor). Set from compiler.nextSuper* at creation; an arrow inherits both from parent.
	superPropOK bool
	superCallOK bool
	// newTargetOK is this function's static new.target context: new.target is legal in ANY non-arrow
	// function body, so every ordinary/method/constructor/generator/async function sets it; an arrow
	// inherits from its enclosing function; the program top level (no enclosing function) does not.
	newTargetOK bool
	// argsForbidden marks a class field initializer (or static block): `arguments` is not bound, so a
	// direct eval whose governed region references it is an early SyntaxError. Arrows inherit it.
	argsForbidden bool
	// fieldInits: the body starts with the class's instance elements (compiler.nextFieldInits).
	fieldInits bool
	// topLevelEval marks the program <main> when it directly owns a top-level `eval(...)` (set in
	// compileProgram). Such a <main> emits OpDirectEval for an eval that is either strict (it inherits the
	// program's strictness — strict parse + isolated var env) or lexically inside a program-scope block/with
	// env (envBlockDepth > 0, so it resolves that scope's lexicals); a bare sloppy top-level eval otherwise
	// stays an ordinary call (indirect eval, observationally identical when no intervening lexicals exist).
	topLevelEval bool
	// moduleMain marks a MODULE's <main>. Its top-level bindings already live in a Module Environment
	// Record (envRole = EnvExpose, buildEnvAndPublish + installModuleFrameEnv put it in the frame's
	// lexEnv/varEnv slots), so a bare top-level `eval(...)` there emits OpDirectEval unconditionally:
	// unlike a script's top level, a module's is neither sloppy nor global-addressable, so demoting the
	// call to an indirect eval would hide every module-scope binding AND drop module strictness.
	moduleMain bool
	// envBlockDepth counts the program-scope block/with Environment Records currently open around the code
	// being compiled (openBlockEnv / the with case push one each). A top-level eval inside one (depth > 0)
	// goes direct so it sees the block/with lexicals; this keeps every OTHER sloppy top-level eval on the
	// unchanged indirect path, confining the gate flip to the case that observably needs it.
	envBlockDepth int
	// envPushed records whether this function ever emitted an instruction that MOVES the frame's lexEnv
	// (OpPushBlockEnv / OpPushWithEnv). Only such a function can leave a stale chain behind, so only such
	// a function needs the OpSaveLexEnv/OpRestoreLexEnv pair a handler push emits speculatively —
	// dropUnusedEnvSaves rewrites the pair to OpNop when this stayed false, so a
	// frame that never touches its lexEnv keeps its instruction stream unchanged.
	envPushed bool
	// envSaveSites are the instruction indices of every OpSaveLexEnv / OpRestoreLexEnv emitted so far,
	// for that retraction.
	envSaveSites []int
	// optChains is the stack of open optional chains (`a?.b.c`), innermost last; each entry collects the
	// short-circuit jumps its `?.` steps emit (a nullish base jumps to the chain's undefined result).
	// OptChainExpr opens one, compiles the chain, then patches the collected jumps to a single
	// undefined-set. A stack so a nested chain (a?.b[c?.d]) routes each `?.` to its own boundary.
	optChains [][]int
	// annexBTargets maps each sloppy-mode block-level FUNCTION declaration that gets an Annex-B B.3.2
	// function-scope var binding to that var's target (a function-scope slot, or a global). planAnnexB
	// fills it (eligibility = the name does not collide with a parameter or an enclosing lexical binding);
	// compileStmt(FuncDecl), when the declaration is reached, copies the current block-local closure into
	// the target. nil in strict code (Annex-B is sloppy-only).
	annexBTargets map[*ast.FuncDecl]annexBTarget
}

// annexBTarget is the Annex-B B.3.2 function-scope var binding a block-level function copies into when
// its declaration is reached: a function-scope register slot, a script-level global var, or — in a
// direct-eval unit — the binding EvalDeclarationInstantiation created in the CALLER's variable
// environment (B.3.2.3's `genv`, reached with OpSetEnvName's SetEnvVarEnv mode).
type annexBTarget struct {
	slot   uint16
	global bool
	varEnv bool
}

// topLevelNeedsCptn reports whether a script/eval body needs a dedicated completion register: true when
// some top-level statement's completion value isn't simply the last top-level expression. Pure
// expressions and declarations (empty completion) are handled by the direct last-ExprStmt path, so a
// body of only those keeps the simpler, register-leaner codegen; control flow / blocks / labels need
// the register (they write the completion from nested points, with the V-accumulator + UpdateEmpty).
func topLevelNeedsCptn(body []ast.Stmt) bool {
	for _, st := range body {
		switch st.(type) {
		case *ast.ExprStmt, *ast.VarDecl, *ast.FuncDecl, *ast.ClassDecl, *ast.ImportDecl, *ast.ExportDecl, *ast.EmptyStmt:
			// the completion is the expression value (tracked directly) or empty
		default:
			return true
		}
	}
	return false
}

// resetCptn resets the statement-completion register to undefined — an iteration statement / switch
// always completes normally with its V accumulator (undefined if no productive iteration), so it
// starts V fresh (the value before the loop is replaced, unlike a block, which leaves it untouched).
// A no-op when completion is not tracked (function bodies, modules).
func (fc *funcCompiler) resetCptn() {
	if fc.cptnReg >= 0 {
		fc.e.Emit(bytecode.OpLoadUndef, uint16(fc.cptnReg), 0, 0)
	}
}

// emitFinallyCptn runs emit — a finally block's body — under the completion rule of
// `try B [catch C] finally F`: "Let F be Completion(Evaluation of Finally). If F is a normal
// completion, set F to C." So F is evaluated with its OWN V, starting empty (⇒ undefined, since the
// try's result is UpdateEmpty(F, undefined)), and C — the try/catch completion standing in cptnReg —
// is only reinstated when F falls off its end. A break/continue out of the finally jumps past the
// restore, leaving F's own V as the statement's completion. Wraps the ONE place a finally body is
// emitted (compileTryFinally), which every completion — normal, throw, return and a crossing
// break/continue alike — now goes through.
// A transparent wrapper when completion is not tracked (function bodies, modules).
func (fc *funcCompiler) emitFinallyCptn(emit func()) {
	if fc.cptnReg < 0 {
		emit()
		return
	}
	mark := fc.top
	saveC := fc.pushTemp()
	fc.e.Emit(bytecode.OpMov, saveC, uint16(fc.cptnReg), 0) // C, the try/catch completion
	fc.resetCptn()                                          // F's V starts empty ⇒ undefined
	emit()
	fc.e.Emit(bytecode.OpMov, uint16(fc.cptnReg), saveC, 0) // F completed normally ⇒ F := C
	fc.popTo(mark)
}

// refreshThisBox copies the now-bound `this` (frame slot) into the thisBinding box after a direct
// super() in a derived constructor, so nested arrows (which read `this` as an upvalue over the box)
// see the value super() bound. A no-op outside a derived constructor that exposes `this` to arrows;
// inside an arrow (fc.isArrow) the box is an upvalue, not a local, so there is nothing to refresh.
func (fc *funcCompiler) refreshThisBox() {
	if fc.isArrow || !fc.superCallOK {
		return
	}
	slot, ok := fc.locals[thisBinding]
	if !ok {
		return
	}
	tmp := fc.pushTemp()
	fc.e.Emit(bytecode.OpLoadThis, tmp, 0, 0)
	fc.e.Emit(bytecode.OpSetBox, slot, tmp, 0)
	fc.popTo(tmp)
}

// compileArrowSuperCall lowers super(args) inside an arrow (super() is lexical): the enclosing derived
// constructor's funcObj, `this` box, and new.target are captured as upvalues and handed to OpSuperCallT,
// which constructs the super-constructor and binds the shared `this`. Layout: R[base]=ctor funcObj,
// R[base+1]=this box, R[base+2]=new.target, R[base+3]=args array; result (undefined) lands in R[base].
func (fc *funcCompiler) compileArrowSuperCall(n *ast.SuperCallExpr) uint16 {
	base := fc.pushTemp() // R[base] = the enclosing constructor funcObj
	fc.emitUpval(base, ctorFuncBinding)
	tb := fc.pushTemp() // R[base+1] = the shared `this` box (raw, for BindThisValue)
	if ref := fc.resolveVar(thisBinding); ref.kind == varUpval {
		fc.e.Emit(bytecode.OpLoadUpvalBox, tb, ref.idx, 0)
	}
	nt := fc.pushTemp() // R[base+2] = new.target
	fc.emitUpval(nt, newTargetBinding)
	argsArr := fc.pushTemp() // R[base+3] = the arguments array
	fc.e.Emit(bytecode.OpNewArray, argsArr, argsArr, 0)
	for _, arg := range n.Args {
		if sp, ok := arg.(*ast.SpreadExpr); ok {
			fc.e.Emit(bytecode.OpAppendSpread, argsArr, fc.compileExpr(sp.X), 0)
		} else {
			fc.e.Emit(bytecode.OpAppendElem, argsArr, fc.compileExpr(arg), 0)
		}
		fc.popTo(argsArr + 1)
	}
	fc.e.Emit(bytecode.OpSuperCallT, base, base, 0)
	fc.popTo(base + 1) // result (undefined) in base; the captured operands are reclaimed
	return base
}

// emitUpval loads the captured binding `name` (an upvalue in this arrow) into register dst.
func (fc *funcCompiler) emitUpval(dst uint16, name string) {
	if ref := fc.resolveVar(name); ref.kind == varUpval {
		fc.e.Emit(bytecode.OpGetUpval, dst, ref.idx, 0)
	}
}

// thisBinding is the synthetic, unforgeable local name a non-arrow function uses to expose its `this`
// to nested arrows (which capture it lexically). It is boxed like any captured local and the arrow
// reads it as an upvalue. Never a real identifier, so it cannot collide with user code.
const thisBinding = "\x00this"

// noteSuperThis records, in an arrow, the upvalue holding the `this` its super references use: the
// enclosing function's, as GetThisEnvironment finds it (FuncRare.ThisUpval).
func (fc *funcCompiler) noteSuperThis() {
	if fc.isArrow {
		if ref := fc.resolveVar(thisBinding); ref.kind == varUpval {
			fc.thisUpval = ref.idx + 1
		}
	}
}

// superThis is a super reference's GetThisBinding: `this` in a new temp, from the box an arrow
// captures, checked for a derived constructor's before super().
func (fc *funcCompiler) superThis() uint16 {
	fc.noteSuperThis()
	return fc.compileExpr(&ast.ThisExpr{})
}

// superThisFirst is GetThisBinding for a `super.k` reference, whose ops read `this` themselves: where
// `this` can be in its dead zone (a derived constructor, or an arrow in one) it is checked first, so
// the throw is at the statement and comes before the value of `super.k = v` runs. V8 loads `this`
// first everywhere, which takes a pending statement position.
func (fc *funcCompiler) superThisFirst() {
	if fc.superCallOK {
		fc.popTo(fc.superThis())
		return
	}
	fc.noteSuperThis()
	fc.stmtTaken()
}

// thisHole is noteHole for the read of thisBinding just emitted: in a derived constructor, or an arrow
// in one, it holds the hole until super() runs, and the read then throws V8's error for `this`.
func (fc *funcCompiler) thisHole() {
	if fc.superCallOK {
		fc.noteHole("this")
	}
}

// newTargetBinding is the synthetic, unforgeable local a non-arrow function uses to expose its
// new.target to nested arrows (new.target is lexical: an arrow's resolves to the nearest enclosing
// non-arrow function's). Boxed like thisBinding and read by the arrow as an upvalue.
const newTargetBinding = "\x00newtarget"

// ctorFuncBinding is the synthetic, unforgeable local a derived constructor uses to expose its own
// function object to nested arrows that call super() (super() is lexical): the arrow needs it to find
// the super-constructor (its [[Prototype]]) and to run the class's field initializers. Boxed and read
// by the arrow as an upvalue, like thisBinding.
const ctorFuncBinding = "\x00ctorfunc"

// upvalEntry is one captured free variable: where its box comes from in the enclosing (defining) frame.
type upvalEntry struct {
	name            string
	fromParentLocal bool // true: the parent's local slot Index (a boxed captured local); false: parent's upvalue Index
	index           uint16
	byValue         bool // fromParentLocal: the slot holds the value itself (a by-value capture), boxed at closure birth
}

// handlerEntry is an active try handler on the compile-time lexical stack: a finally carries the shared
// region its ONE emitted body lives in (a crossing break/continue jumps into it); a catch carries none
// (just discarded when crossed); a for-of iterator-close carries the iterator register (closed when a
// break/continue/return crosses it).
type handlerEntry struct {
	isFinally bool
	fin       *finRegion // the finally's one emitted body (isFinally only) — see finRegion
	iterClose bool       // a for-of's IteratorClose handler: pop + close iterReg when crossed
	iterReg   uint16     // the iterator register (iterClose only)
	// asyncClose distinguishes a for-AWAIT's close (iterClose only): the crossing runs
	// AsyncIteratorClose — GetMethod return(), call it, AWAIT the result — instead of the sync
	// OpIterClose. The await is emitted at the jump site, exactly as a crossed `await using` scope's
	// disposal is; both rely on OpYield recording its resume PC at runtime.
	asyncClose bool
	// A using-scope's disposal handler: when a break/continue crosses it, dispose its resources inline
	// (a fresh completion, so a dispose error there throws and abandons the jump). See emitCrossedHandlers.
	dispose   bool
	resources []usingResource
	kindReg   uint16
	// envDepth is fc.envBlockDepth where this handler was installed — the depth its body (a using-scope
	// disposal, generated code with no free names of its own) was WRITTEN at. emitCrossing inlines that
	// body at the JUMP site, which sits inside whatever blocks the jump is leaving, so it drops the chain
	// back to this depth first. A finally body needs no such correction: it is not relocated at all.
	envDepth int
}

// finRegion is one `finally` body's SINGLE emitted copy — compileTryFinally's Lfin, at the try
// statement's own lexical scope — plus the wiring a crossing break/continue uses to reach it.
//
// A finally body is not inlined at each crossing break/continue site: that site is lexically
// INSIDE the blocks the jump is leaving, so the copy would compile its free names against the dead
// block's bindings (`for(;;){ try { { let zq='DEAD'; break } } finally { out = zq } }` would read
// 'DEAD', lose a write, or hit a dead const/TDZ slot). Running the copy at the right runtime env
// DEPTH cannot fix that: an ordinary local/upvalue read is resolved by the compiler, at the jump site.
//
// So there is no copy. compileTryFinally already emits the body once at Lfin — the path a `throw` and a
// `return` take, which was always correct — and a crossing break/continue now goes through it too, as a
// subroutine: it records a distinguishing completion kind in kindReg and jumps in; the region's tail
// dispatches on that kind and finishes the crossing (the handlers still to leave, the env chain, the
// jump to the pad). Kinds 0/1/2 are the runtime's own normal/throw/return, so a crossing site takes the
// next kind from 3 up — one per site, which is also exactly how many copies the inlining made.
type finRegion struct {
	kindReg  uint16 // the try's completion-kind register (kindReg+1 = the completion value)
	retReg   uint16 // the value a crossing `return` carries through the body (emitReturnCrossing)
	nextKind int    // next unused completion kind; 0/1/2 are normal/throw/return
	entries  []int  // OpJump instruction indices at the crossing sites, patched to Lfin
	arms     []finArm
}

// finArm is one crossing site's dispatch arm, emitted at the tail of the shared body: when the
// completion kind is this arm's, rest() finishes that site's crossing sequence. rest is a closure
// because it runs at the TAIL, and the compile-time state there is precisely the state it needs — the
// handler stack is already truncated to the handlers below this finally, and fc.envBlockDepth is the try
// statement's own depth, which is where the restoreLexEnv at Lfin has just put the runtime chain.
type finArm struct {
	kind int
	rest func()
}

// withScope is one enclosing `with (obj)`: the register holding the (already ToObject'd) binding
// object, plus the block-lexical slot cursor as it stood when the body was entered.
type withScope struct {
	obj uint16
	// lexMark is fc.lexCursor at body entry. openLexScope hands out block-lexical slots from that
	// cursor and only ever advances it, so a binding whose slot is >= lexMark was declared INSIDE this
	// with's body — see withFloor.
	lexMark uint16
}

// withFloor is the index of the OUTERMOST enclosing `with` scope a bare reference to `name` still
// resolves against: scopes [withFloor(name), len(withScopes)) are consulted (innermost first) and
// everything outside that is cut off.
//
// The cut exists because the with object's Object Environment Record is the OUTER record of the body's
// declarative Environment Record, not the other way round. A let/const/class/catch-parameter/loop-head/
// block-function binding declared inside the body is therefore found FIRST, and the with object is
// never consulted for that name — `with ({y: 1}) { let y = 7; y }` is 7, and the object's `has` trap
// and @@unscopables getter do not run at all.
//
// Every such binding is handed a slot by openLexScope from the rising fc.lexCursor, so "slot >= the
// cursor we recorded when this with body was entered" is exactly "declared inside it". Function-scope
// locals and parameters live below fc.blockLexBase <= lexMark, so they never trip it — correctly: a
// `var` binds in the variable environment, which is OUTSIDE the with. Marks grow inwards, so once a
// scope is cut every scope outside it is cut too; hence a single floor index rather than a per-scope
// test.
//
// The one rewind of that cursor — a for-of compiling its body twice, fast path then slow desugar, into
// the SAME slots — is safe here: it rewinds to the cursor as it stood AT the for-of, so every mark
// already on the stack is below it and the second pass reproduces identical slot numbers.
func (fc *funcCompiler) withFloor(name string) int {
	slot, ok := fc.locals[name]
	if !ok {
		return 0
	}
	for i := len(fc.withScopes) - 1; i >= 0; i-- {
		if slot >= fc.withScopes[i].lexMark {
			return i + 1
		}
	}
	return 0
}

// withRead resolves a bare identifier READ inside a `with`: for each enclosing with-object (innermost
// first, down to withFloor) emit `if (name in obj) dst = obj.name`, else fall back to the normal
// local/global read.
func (fc *funcCompiler) withRead(dst uint16, name string) { fc.withReadOp(dst, name, false) }

// withReadTypeof is withRead for a `typeof name` operand: identical, except the fall-through read is the
// typeof-safe one (an unresolvable name is "undefined", not a ReferenceError). The with-object leg is
// unchanged — a name the with-object HAS is a resolvable reference, so GetBindingValue runs in full and
// `typeof` sees the property's value: `with ({y: "s"}) { typeof y }` is "string", and the getter runs.
func (fc *funcCompiler) withReadTypeof(dst uint16, name string) { fc.withReadOp(dst, name, true) }

func (fc *funcCompiler) withReadOp(dst uint16, name string, typeofSafe bool) {
	nameConst := fc.c.propNameConst(name)
	var done []int
	for i := len(fc.withScopes) - 1; i >= fc.withFloor(name); i-- {
		w := fc.withScopes[i].obj
		nameReg := fc.pushTemp()
		fc.e.Emit(bytecode.OpLoadConst, nameReg, nameConst, 0) // the name as a string value
		has := fc.pushTemp()
		fc.e.Emit(bytecode.OpWithHas, has, nameReg, w)
		jMiss := fc.e.Emit(bytecode.OpJumpIfFalse, 0, has, 0)
		// GetBindingValue, not a plain [[Get]]: it re-checks HasProperty first, because the
		// @@unscopables getter OpWithHas just ran can have deleted the property. Emitted BEFORE the
		// popTo so nameReg is still live (dst sits below it).
		fc.e.Emit(bytecode.OpWithGet, dst, nameReg, w)
		fc.popTo(dst + 1)
		done = append(done, fc.e.Emit(bytecode.OpJump, 0, 0, 0))
		fc.e.PatchTarget(jMiss, fc.here())
	}
	if typeofSafe {
		fc.emitLoadVarTypeof(dst, name) // unresolvable → undefined
	} else {
		fc.emitLoadVar(dst, name) // the normal binding (local / captured-local box / upvalue / global)
	}
	for _, j := range done {
		fc.e.PatchTarget(j, fc.here())
	}
}

// withReadForCall resolves a bare-identifier CALLEE inside a `with`, binding the call's `this`: when
// the name is an own/inherited property of an enclosing with-object, `this` is that object (so
// `with(o){ m() }` calls m with this = o) and the callee is obj.name; otherwise `this` is undefined and
// the callee is the normal binding. Writes this → thisReg, fn → thisReg+1.
func (fc *funcCompiler) withReadForCall(thisReg uint16, name string) {
	fnReg := thisReg + 1
	nameConst := fc.c.propNameConst(name)
	var done []int
	for i := len(fc.withScopes) - 1; i >= fc.withFloor(name); i-- {
		w := fc.withScopes[i].obj
		nameReg := fc.pushTemp()
		fc.e.Emit(bytecode.OpLoadConst, nameReg, nameConst, 0)
		has := fc.pushTemp()
		fc.e.Emit(bytecode.OpWithHas, has, nameReg, w)
		jMiss := fc.e.Emit(bytecode.OpJumpIfFalse, 0, has, 0)
		fc.e.Emit(bytecode.OpWithGet, fnReg, nameReg, w) // fn = GetBindingValue(w, name) — re-checks HasProperty
		fc.popTo(fnReg + 1)                              // drop the name/has temps; keep the this/fn region
		fc.e.Emit(bytecode.OpMov, thisReg, w, 0)         // this = the with object
		done = append(done, fc.e.Emit(bytecode.OpJump, 0, 0, 0))
		fc.e.PatchTarget(jMiss, fc.here())
	}
	fc.e.Emit(bytecode.OpLoadUndef, thisReg, 0, 0) // not in any with object: this = undefined
	fc.emitLoadVar(fnReg, name)                    // fn = the normal binding (local / upvalue / global)
	for _, j := range done {
		fc.e.PatchTarget(j, fc.here())
	}
}

// withAssign compiles `name = value` inside a `with`, resolving the assignment's target reference
// ONCE — before the RHS is evaluated. Per spec the LeftHandSide reference is created up front, so a
// side-effecting getter run while evaluating the RHS cannot change which binding the write targets.
// This matters for the desugared compound assignment `x op= y` (≡ `x = x op y`): in
// `with(o){ x -= 1 }` where o's `x` getter does `delete o.x`, the read still sees o.x and the write
// must still hit o.x (now recreating it), NOT fall through to the global. Scanning for membership on
// the WRITE would get this backwards; this captures it first. Returns the assigned value's reg.
//
// nameHint is the NamedEvaluation hint for the RHS — name, or "" when the target was parenthesized
// (IsIdentifierRef is false for a cover grammar); it never affects which binding is written.
//
// compoundRead, when non-nil, is the desugared compound assignment's synthesized left operand: that ONE
// read is GetValue through the reference captured here, not a fresh resolution — `with(o){ x += 1 }`
// runs HasBinding once, `with(o){ x = x + 1 }` twice.
func (fc *funcCompiler) withAssign(name, nameHint string, value ast.Expr, compoundRead *ast.Ident) uint16 {
	nameConst := fc.c.propNameConst(name)
	floor := fc.withFloor(name) // with-objects outside a binding declared in the body are not consulted
	base := fc.top
	// Phase 1 — capture `name in scope_i` for each with-object (innermost first), BEFORE the RHS.
	nameReg := fc.pushTemp()
	fc.e.Emit(bytecode.OpLoadConst, nameReg, nameConst, 0)
	flags := make([]uint16, len(fc.withScopes))
	for i := len(fc.withScopes) - 1; i >= floor; i-- {
		flags[i] = fc.pushTemp()
		fc.e.Emit(bytecode.OpWithHas, flags[i], nameReg, fc.withScopes[i].obj)
	}
	// Phase 2 — evaluate the RHS (may run getters that delete the binding).
	savedRef := fc.withRefRead
	if compoundRead != nil {
		fc.withRefRead = &withCapturedRef{node: compoundRead, nameReg: nameReg, flags: flags, floor: floor}
	}
	rv := fc.compileNamedExpr(value, nameHint)
	fc.withRefRead = savedRef
	// Phase 3 — write to the captured target: the innermost with-object that HAD the name, else the
	// normal binding. The write uses the same object even if the name was deleted meanwhile.
	var done []int
	for i := len(fc.withScopes) - 1; i >= floor; i-- {
		jMiss := fc.e.Emit(bytecode.OpJumpIfFalse, 0, flags[i], 0)
		fc.e.Emit(bytecode.OpWithSet, fc.withScopes[i].obj, nameReg, rv) // SetMutableBinding (step 2 re-check)
		done = append(done, fc.e.Emit(bytecode.OpJump, 0, 0, 0))
		fc.e.PatchTarget(jMiss, fc.here())
	}
	fc.emitWriteTDZCheck(name)
	if fc.isConstBinding(name) {
		fc.emitThrowConstAssign()
	} else if !fc.emitStoreVar(name, rv) {
		fc.emitGlobalStore(name, rv, 1)
	}
	for _, j := range done {
		fc.e.PatchTarget(j, fc.here())
	}
	fc.e.Emit(bytecode.OpMov, base, rv, 0) // compact the result so the expr leaves top == result+1
	fc.popTo(base + 1)
	return base
}

// withUpdate compiles `++name` / `name++` (and `--`) inside a `with`: capture which with-object holds
// the name, then read-modify-write THAT SAME object (recreating the property if a getter deleted it on
// read), else the normal binding. Resolve-once like withAssign — the read and write target one object.
// Prefix yields the new value, postfix the numeric old value.
func (fc *funcCompiler) withUpdate(name string, incC uint16, prefix bool) uint16 {
	nameConst := fc.c.propNameConst(name)
	floor := fc.withFloor(name) // with-objects outside a binding declared in the body are not consulted
	base := fc.top
	// Phase 1 — capture `name in scope_i` for each with-object (innermost first).
	nameReg := fc.pushTemp()
	fc.e.Emit(bytecode.OpLoadConst, nameReg, nameConst, 0)
	flags := make([]uint16, len(fc.withScopes))
	for i := len(fc.withScopes) - 1; i >= floor; i-- {
		flags[i] = fc.pushTemp()
		fc.e.Emit(bytecode.OpWithHas, flags[i], nameReg, fc.withScopes[i].obj)
	}
	// Phase 2 — read the old value from the captured target (a getter here may delete the property).
	rold := fc.pushTemp()
	var readDone []int
	for i := len(fc.withScopes) - 1; i >= floor; i-- {
		jMiss := fc.e.Emit(bytecode.OpJumpIfFalse, 0, flags[i], 0)
		// GetBindingValue, not a plain [[Get]] — its step 2 HasProperty is observable (the
		// @@unscopables getter OpWithHas just ran can have deleted the property, and in strict code
		// that turns the read into a ReferenceError instead of undefined). Same call as withRead's.
		fc.e.Emit(bytecode.OpWithGet, rold, nameReg, fc.withScopes[i].obj)
		readDone = append(readDone, fc.e.Emit(bytecode.OpJump, 0, 0, 0))
		fc.e.PatchTarget(jMiss, fc.here())
	}
	fc.emitLoadVar(rold, name) // not on any with-object: the normal binding / global
	for _, j := range readDone {
		fc.e.PatchTarget(j, fc.here())
	}
	fc.e.Emit(bytecode.OpToNumeric, rold, rold, 0) // numeric old value (postfix result; BigInt preserved)
	rnew := fc.pushTemp()
	fc.e.Emit(bytecode.OpInc, rnew, rold, incC) // new = old ± 1, typed
	// Phase 3 — write the new value back to the captured target (the same object as the read).
	var writeDone []int
	for i := len(fc.withScopes) - 1; i >= floor; i-- {
		jMiss := fc.e.Emit(bytecode.OpJumpIfFalse, 0, flags[i], 0)
		fc.e.Emit(bytecode.OpWithSet, fc.withScopes[i].obj, nameReg, rnew) // SetMutableBinding (step 2 re-check)
		writeDone = append(writeDone, fc.e.Emit(bytecode.OpJump, 0, 0, 0))
		fc.e.PatchTarget(jMiss, fc.here())
	}
	if fc.isConstBinding(name) {
		fc.emitThrowConstAssign()
	} else if !fc.emitStoreVar(name, rnew) {
		fc.emitGlobalStore(name, rnew, 1)
	}
	for _, j := range writeDone {
		fc.e.PatchTarget(j, fc.here())
	}
	result := rnew
	if !prefix {
		result = rold // postfix yields the old value
	}
	fc.e.Emit(bytecode.OpMov, base, result, 0) // collapse the result to the expression's register
	fc.popTo(base + 1)
	return base
}

// withCapturedRef is a `with` target Reference already created by withAssign: the name (as a string
// register) plus the per-with-scope HasBinding results captured before the right-hand side ran. node is
// the AST identifier whose read must go THROUGH this reference instead of resolving again.
// floor is the withFloor cut in force when the flags were captured; only flags[floor:] are live.
type withCapturedRef struct {
	node    *ast.Ident
	nameReg uint16
	flags   []uint16
	floor   int
}

// withRefGet is GetValue on a reference captured by withAssign: GetBindingValue on the with-object the
// reference resolved to (OpWithGet re-runs HasProperty per spec step 2), else the ordinary binding. No
// HasBinding runs here — the reference already exists.
func (fc *funcCompiler) withRefGet(dst uint16, r *withCapturedRef) {
	var done []int
	for i := len(fc.withScopes) - 1; i >= r.floor; i-- {
		jMiss := fc.e.Emit(bytecode.OpJumpIfFalse, 0, r.flags[i], 0)
		fc.e.Emit(bytecode.OpWithGet, dst, r.nameReg, fc.withScopes[i].obj)
		done = append(done, fc.e.Emit(bytecode.OpJump, 0, 0, 0))
		fc.e.PatchTarget(jMiss, fc.here())
	}
	fc.emitLoadVar(dst, r.node.Name)
	for _, j := range done {
		fc.e.PatchTarget(j, fc.here())
	}
}

// withLeafRouted reports whether a destructuring identifier leaf must resolve its target through the
// enclosing `with` object(s): only inside a `with`, and only for a pattern whose leaves go through
// ResolveBinding (see patResolveLeaves).
func (fc *funcCompiler) withLeafRouted() bool {
	return len(fc.withScopes) > 0 && fc.patResolveLeaves
}

// envLeafRef captures a destructuring leaf's target Reference BEFORE the source is read, for a name that
// resolves through the Environment Record chain -- the case where the `with` (or a direct eval) sits in
// an ENCLOSING function, so this function has no withScopes of its own and withLeafRouted says no.
//
// The spec resolves every leaf before the read that feeds it (KeyedBindingInitialization,
// IteratorBindingInitialization, AssignmentElement step 1), and that resolution is where an enclosing
// with-object is consulted: a Proxy's `has` trap runs there. A one-phase store through storeLeaf ->
// OpSetEnvName AFTER the step would skip the with-object entirely:
//
//	with (proxy) { (function(){ [x] = arr; })(); }   // node has:arr,has:x   warp has:arr
//
// while `x = 1` in the same position was right, because the plain assignment already captures with
// OpGetEnvRef (captureEnvRef) and stores with OpSetEnvRef. This is that same pair. envRoutedStore is
// false whenever the function has a withScope, so it never competes with withLeafRef; it is also false
// for a fixed local slot and for a const, which keep their existing paths.
func (fc *funcCompiler) envLeafRef(name string) (uint16, bool) {
	if !fc.envRoutedStore(name) {
		return 0, false
	}
	return fc.captureEnvRef(name), true
}

// withLeafRef captures a destructuring leaf's target Reference inside a `with`: `name in scope_i` for
// each enclosing with-object, innermost first. KeyedBindingInitialization / IteratorBindingInitialization
// / AssignmentElement all resolve the leaf's binding BEFORE reading the source value, so a getter on the
// source (or on @@unscopables) cannot change which binding the leaf writes. The returned reference (name
// register plus one flag register per consulted with-scope) stays live until withLeafStore consumes it.
func (fc *funcCompiler) withLeafRef(name string) *withCapturedRef {
	r := &withCapturedRef{nameReg: fc.pushTemp(), flags: make([]uint16, len(fc.withScopes)), floor: fc.withFloor(name)}
	fc.loadName(r.nameReg, name)
	for i := len(fc.withScopes) - 1; i >= r.floor; i-- {
		r.flags[i] = fc.pushTemp()
		fc.e.Emit(bytecode.OpWithHas, r.flags[i], r.nameReg, fc.withScopes[i].obj)
	}
	return r
}

// withLeafStore is PutValue through a reference captured by withLeafRef: write to the innermost
// with-object that HELD the name when the reference was created (SetMutableBinding, which re-checks
// HasProperty), else the ordinary binding.
func (fc *funcCompiler) withLeafStore(name string, r *withCapturedRef, src uint16, decl bool) {
	var done []int
	for i := len(fc.withScopes) - 1; i >= r.floor; i-- {
		jMiss := fc.e.Emit(bytecode.OpJumpIfFalse, 0, r.flags[i], 0)
		fc.e.Emit(bytecode.OpWithSet, fc.withScopes[i].obj, r.nameReg, src)
		done = append(done, fc.e.Emit(bytecode.OpJump, 0, 0, 0))
		fc.e.PatchTarget(jMiss, fc.here())
	}
	fc.storeLeaf(name, src, decl)
	for _, j := range done {
		fc.e.PatchTarget(j, fc.here())
	}
}

// withDelete resolves `delete name` inside a `with`: `if (name in obj) result = delete obj.name`
// for each enclosing with-object (innermost first), else true (an unresolvable/global bare delete
// is true in sloppy mode). Returns the register holding the boolean result.
func (fc *funcCompiler) withDelete(name string) uint16 {
	nameConst := fc.c.propNameConst(name)
	dst := fc.pushTemp()
	var done []int
	for i := len(fc.withScopes) - 1; i >= fc.withFloor(name); i-- {
		w := fc.withScopes[i].obj
		nameReg := fc.pushTemp()
		fc.e.Emit(bytecode.OpLoadConst, nameReg, nameConst, 0)
		has := fc.pushTemp()
		fc.e.Emit(bytecode.OpWithHas, has, nameReg, w)
		jMiss := fc.e.Emit(bytecode.OpJumpIfFalse, 0, has, 0)
		fc.popTo(dst + 1)
		fc.e.Emit(bytecode.OpDeleteProp, dst, w, nameConst) // dst = delete obj[name]
		done = append(done, fc.e.Emit(bytecode.OpJump, 0, 0, 0))
		fc.e.PatchTarget(jMiss, fc.here())
	}
	fc.popTo(dst + 1)
	fc.emitDeleteIdent(dst, name) // not on any with object: a declared binding (false) or a global delete
	for _, j := range done {
		fc.e.PatchTarget(j, fc.here())
	}
	return dst
}

// loopCtx collects the unpatched break/continue jumps emitted inside one loop/switch body; the
// owner patches its breaks to the exit and (for a loop) its continues to the per-iteration step.
// fastForOfCtx is the for-of->indexed fast path's view of its own loop while its body compiles: which
// loop context it is, and the two registers an IteratorClose for its ELIDED array iterator needs. The
// fast path skips IteratorClose because its entry guard proved no `return` reachable from an Array
// iterator; the body can define one afterwards, so every exit the compiler can see -- a break out of it,
// a labeled jump past it, a return -- emits OpForOfFastClose, a no-op until that latch is set.
//
// Fast loops never nest lexically: a for-of in a body makes that body handler-bearing, which disqualifies
// the fast path, so one field suffices. It is nil while the SLOW copy of the same body compiles.
type fastForOfCtx struct {
	lcIdx    int    // index of the fast loop's context in fc.loops
	src, idx uint16 // source and loop counter (a Map loop: [[MapNextIndex]]); both stay live across the whole fast body
	start    int    // first instruction of the throw-close region (the binding; see FastForOfRegion)
	// holes are the instruction ranges where a static OpForOfFastClose has ALREADY closed the iterator
	// (a return or an outward labeled jump, through to its final jump/return), so a throw escaping from
	// one of them -- an outer close's return() throwing -- must not close it a second time.
	holes [][2]uint32
}

type loopCtx struct {
	// labels is this construct's LABEL SET — every label of the LabelledStatement chain wrapping it
	// (nil if none). A chain contributes all of them: `A: B: for(;;)` is reached by `break A`, `break B`,
	// `continue A` and `continue B` alike, because 14.13.3 hands the accumulated set down.
	labels       []string
	isLoop       bool // true = a loop (continue targets it); false = a switch / labeled non-loop (break only)
	handlerDepth int  // len(fc.handlerStack) when pushed — a break/continue runs the handlers above it
	// envDepth is fc.envBlockDepth as this construct's OWN break/continue landing pads expect to find
	// it, so a jump to them pops exactly the block/with Environment Records opened since (emitCrossedEnvs).
	// A loop that pushes a per-iteration head env does it BEFORE pushLoop, so the pads' own pop is
	// already accounted for; a switch pushes its CaseBlock env after, and re-records the depth itself.
	envDepth int
	// unlabeledTarget is true for the constructs an UNLABELED `break` may bind to — an
	// IterationStatement or a SwitchStatement, i.e. everything pushLoop pushes. It is false for the
	// labeled non-loop context built by hand in the LabeledStmt arm, which `break` reaches only through
	// its label. isLoop cannot carry this: a switch and a labeled block are both isLoop=false.
	unlabeledTarget bool
	breaks          []int
	continues       []int
}

// pushLoop pushes a break/continue context, adopting the pending label set (and clearing it so a deeper
// loop does not also inherit it). isLoop marks a continue-able loop vs a break-only switch.
func (fc *funcCompiler) pushLoop(isLoop bool) *loopCtx {
	ctx := &loopCtx{labels: fc.pendingLabels, isLoop: isLoop, unlabeledTarget: true, handlerDepth: len(fc.handlerStack), envDepth: fc.envBlockDepth}
	fc.pendingLabels = nil
	fc.loops = append(fc.loops, ctx)
	return ctx
}

// hasLabel reports whether label is in this construct's label set.
func (lc *loopCtx) hasLabel(label string) bool { return slices.Contains(lc.labels, label) }

// labelChainBreakable reports whether a LabelledItem is a BreakableStatement — an IterationStatement or
// a SwitchStatement — looking THROUGH any further LabelledStatements, which is exactly the chain
// LabelledEvaluation walks while it accumulates the label set (14.13.3 step 1: "If Statement is either
// a LabelledStatement or a BreakableStatement, return LabelledEvaluation of Statement with argument
// labelSet"). Only then do the chain's labels travel together to that one construct. A chain that
// bottoms out at anything else — a block, an `if`, a `try` — gets one break-only context per label, as
// before: those labels are break targets and never continue targets.
func labelChainBreakable(s ast.Stmt) bool {
	for {
		switch b := s.(type) {
		case *ast.LabeledStmt:
			s = b.Body
		case *ast.ForStmt, *ast.ForInStmt, *ast.ForOfStmt, *ast.WhileStmt, *ast.DoWhileStmt, *ast.SwitchStmt:
			return true
		default:
			return false
		}
	}
}

// pushTryHandler / popTryHandler track the lexical stack of active try handlers (catch and finally),
// mirroring the runtime OpPushHandler/OpPopHandler lifetime, so a break/continue knows which finallys
// it crosses. fin is the finally's shared body region (nil for a catch).
func (fc *funcCompiler) pushTryHandler(isFinally bool, fin *finRegion) {
	fc.handlerStack = append(fc.handlerStack, handlerEntry{isFinally: isFinally, fin: fin, envDepth: fc.envBlockDepth})
}

func (fc *funcCompiler) popTryHandler() {
	fc.handlerStack = fc.handlerStack[:len(fc.handlerStack)-1]
}

// pushIterCloseHandler registers a for-of's IteratorClose on the lexical handler stack, so a
// break/continue/return crossing the loop pops its runtime handler and closes the iterator. async
// selects AsyncIteratorClose (a for-await), which awaits return()'s result.
func (fc *funcCompiler) pushIterCloseHandler(iter uint16, async bool) {
	fc.handlerStack = append(fc.handlerStack, handlerEntry{iterClose: true, iterReg: iter, asyncClose: async, envDepth: fc.envBlockDepth})
}

// emitCrossedEnvs balances the lexEnv chain for a break/continue: it pops the block/with Environment
// Records opened between the target's landing pad and here, one OpPopBlockEnv each. Without it the jump
// leaves them on the chain for the rest of the frame, and every later dynamic resolution (a direct eval,
// or a nested function's OpGetEnvName) sees a dead scope's bindings shadowing the live ones —
// `L: { let x = 7; break L } eval("x")` answering 7 instead of the outer x. Emitted by emitCrossing,
// interleaved with the handlers it leaves so a crossed using-scope's disposal runs at its own depth.
//
// Runs after the compile-time bindings are still in scope, so it is purely a count: depth is a
// funcCompiler field and no jump crosses a function boundary. A THROW leaves from a depth no count can
// know; that exit is covered by the register save/restore pair instead (saveLexEnv, blockscope.go).
func (fc *funcCompiler) emitCrossedEnvs(depth int) {
	for i := fc.envBlockDepth; i > depth; i-- {
		fc.e.Emit(bytecode.OpPopBlockEnv, 0, 0, 0)
	}
}

// emitAbruptJump emits a break/continue in full: leave every try handler between here and the target
// (lc.handlerDepth) — popping it, closing a crossed for-of's iterator, disposing a crossed using-scope,
// routing through a crossed finally's shared body — then balance the lexEnv chain and jump to the pad.
func (fc *funcCompiler) emitAbruptJump(lc *loopCtx, isContinue bool) {
	// A jump whose target lies OUTSIDE an enclosing for-of fast loop (`break outer`, `continue outer`, a
	// break to an enclosing labeled block) leaves it mid-iteration: close its elided iterator first --
	// it is the innermost thing being left -- then cross whatever runtime handlers remain. A target at
	// or above the fast loop's own index stays inside it (the loop's own pads, or a nested switch).
	if ff := fc.fastForOf; ff != nil {
		for i, l := range fc.loops {
			if l == lc {
				if i < ff.lcIdx {
					h0 := fc.here()
					fc.e.Emit(bytecode.OpForOfFastClose, ff.src, ff.idx, 0)
					fc.emitCrossing(lc, isContinue, len(fc.handlerStack)-1)
					ff.holes = append(ff.holes, [2]uint32{uint32(h0), uint32(fc.here())}) // closed: a throw here must not close again
					return
				}
				break
			}
		}
	}
	fc.emitCrossing(lc, isContinue, len(fc.handlerStack)-1)
}

// emitCrossing is emitAbruptJump's body, resumable at handler index `from`: a crossed finally suspends
// the walk there and re-enters it from the region's dispatch arm, which is where the rest of the crossing
// runs (see finRegion). Everything it emits is at the SAME point in the instruction stream on the first
// call and on the arm's call — the difference is only which handlers are left to leave.
func (fc *funcCompiler) emitCrossing(lc *loopCtx, isContinue bool, from int) {
	// A crossed for-of's iterator close and a crossed using-scope's disposal are still emitted HERE, at
	// the jump, and each is still preceded by the pops back to the depth its handler was installed at —
	// unchanged from before the finally body stopped being inlined, so the runtime sequence for those two
	// is byte-identical. fc.envBlockDepth stays lowered for the outer handlers still to cross (each at an
	// equal or lower depth) and for the closing emitCrossedEnvs, and is put back at the end — the code
	// that follows textually is reached by normal flow, at the depth this block really has.
	savedEnvDepth := fc.envBlockDepth
	for i := from; i >= lc.handlerDepth; i-- {
		h := fc.handlerStack[i]
		fc.e.Emit(bytecode.OpPopHandler, 0, 0, 0) // leaving this handler (catch discarded / finally/dispose about to run)
		if h.isFinally {
			// Route through the finally's ONE body instead of inlining a copy here: take a fresh
			// completion kind, park it in the try's kindReg and jump to Lfin. Lfin's OpRestoreLexEnv
			// puts the chain back at the try's own depth from the register parked at the handler push,
			// which is exactly what the pops below would have counted out — so none are emitted, and
			// the body needs no depth correction because it is not relocated. The rest of this walk
			// resumes in the arm, at the region's tail.
			r := h.fin
			kind := r.nextKind
			r.nextKind++
			fc.loadConst(r.kindReg, value.Number(float64(kind)))
			r.entries = append(r.entries, fc.e.Emit(bytecode.OpJump, 0, 0, 0))
			next := i - 1
			r.arms = append(r.arms, finArm{kind: kind, rest: func() { fc.emitCrossing(lc, isContinue, next) }})
			fc.envBlockDepth = savedEnvDepth
			return
		}
		fc.emitCrossedEnvs(h.envDepth)
		if h.envDepth < fc.envBlockDepth {
			fc.envBlockDepth = h.envDepth
		}
		switch {
		case h.iterClose && h.asyncClose:
			// Leaving a for-AWAIT mid-iteration: AsyncIteratorClose, whose await runs right here in the
			// jump. Per ForIn/OfBodyEvaluation 7.k, LoopContinues is false for ANY break and for a
			// continue whose target is not in this loop's label set, and the async branch closes before
			// the completion propagates — so `L: for(;;){ for await (v of it){ break L } }` must call
			// return() before it leaves. Without this entry the crossing emitted nothing at all: no
			// close, and not even the OpPopHandler that leaves the loop's own finally-style handler.
			fc.emitAsyncIterCloseSeq(h.iterReg)
		case h.iterClose:
			fc.e.Emit(bytecode.OpIterClose, h.iterReg, 0, 1) // leaving a for-of mid-iteration: close it
		case h.dispose:
			// Crossing a using-scope: dispose its resources with a fresh (normal) completion, then
			// re-raise — so a dispose error here throws (abandoning the break/continue), while a clean
			// disposal falls through to the jump. An `await using` resource disposes with an OpYield
			// (its implied Await) right here, in a suspendable frame, mid-jump: OpYield parks the whole
			// heap frame and records its resume PC at RUNTIME, so a suspension point needs no unique
			// compile-time home and this copy of the disposal sequence resumes into its own
			// continuation like any other.
			mark := fc.top
			k := fc.pushTemp()
			fc.pushTemp() // the completion value (k+1)
			fc.loadConst(k, value.Number(0))
			fc.emitDisposeSeq(h.resources, k)
			fc.emitReraise(k)
			fc.popTo(mark)
		}
	}
	fc.emitCrossedEnvs(lc.envDepth) // …and pop the block/with envs opened since the target
	if isContinue {
		lc.continues = append(lc.continues, fc.e.Emit(bytecode.OpJump, 0, 0, 0))
	} else {
		lc.breaks = append(lc.breaks, fc.e.Emit(bytecode.OpJump, 0, 0, 0))
	}
	fc.envBlockDepth = savedEnvDepth
}

// emitReturnCrossing is `return rv` from handler index `from` down: the static walk a crossing
// break/continue takes (emitCrossing), ending in OpReturn instead of a jump. A crossed finally is entered
// the way a crossing break enters it -- a fresh completion kind, the value parked in the region's retReg --
// and that kind's arm at the tail resumes the walk below it. Not the runtime's own return kind (2): the
// native tier treats kinds 1 and 2 as delivered by the runtime only. Done statically because OpReturn
// under a handler unwinds through the runtime (returnThroughFinally), which the native tier reaches only
// through the SvcTryReturn exit: a Go round trip on every return from inside a try, and the finally run
// on the bytecode tier.
func (fc *funcCompiler) emitReturnCrossing(rv uint16, from int) {
	savedEnvDepth := fc.envBlockDepth
	for i := from; i >= 0; i-- {
		h := fc.handlerStack[i]
		fc.e.Emit(bytecode.OpPopHandler, 0, 0, 0)
		if h.isFinally {
			r := h.fin
			if rv != r.retReg {
				fc.e.Emit(bytecode.OpMov, r.retReg, rv, 0)
			}
			kind := r.nextKind
			r.nextKind++
			fc.loadConst(r.kindReg, value.Number(float64(kind)))
			r.entries = append(r.entries, fc.e.Emit(bytecode.OpJump, 0, 0, 0))
			ret, next := r.retReg, i-1
			r.arms = append(r.arms, finArm{kind: kind, rest: func() { fc.emitReturnCrossing(ret, next) }})
			fc.envBlockDepth = savedEnvDepth
			return
		}
		fc.emitCrossedEnvs(h.envDepth)
		if h.envDepth < fc.envBlockDepth {
			fc.envBlockDepth = h.envDepth
		}
		switch {
		case h.iterClose && h.asyncClose:
			fc.emitAsyncIterCloseSeq(h.iterReg)
		case h.iterClose:
			fc.e.Emit(bytecode.OpIterClose, h.iterReg, 0, 1) // a return completion: return()'s throw replaces it
		case h.dispose:
			mark := fc.top
			k := fc.pushTemp()
			fc.pushTemp() // the completion value (k+1)
			fc.loadConst(k, value.Number(0))
			fc.emitDisposeSeq(h.resources, k)
			fc.emitReraise(k)
			fc.popTo(mark)
		}
	}
	fc.emitReturn(rv)
	fc.envBlockDepth = savedEnvDepth
}

// emitReturn returns rv from the function. A derived class's constructor first checks, as V8 does at
// the '}' closing its body, that a return of undefined, which returns `this`, comes after super().
func (fc *funcCompiler) emitReturn(rv uint16) {
	if end := fc.ctorPos[1]; end != 0 {
		mark := fc.top
		u := fc.pushTemp()
		fc.e.Emit(bytecode.OpLoadUndef, u, 0, 0)
		j := fc.e.Emit(bytecode.OpJumpIfStrictNeq, 0, rv, u)
		restore := fc.markPoint(end)
		fc.compileExpr(&ast.ThisExpr{})
		restore()
		fc.e.PatchTarget(j, fc.here())
		fc.popTo(mark)
	}
	fc.e.Emit(bytecode.OpReturn, rv, 0, 0)
}

// emitFinArms emits the shared finally body's dispatch tail: one guarded arm per crossing site, each
// finishing that site's crossing sequence and jumping to its own destination. Emitted after the
// throw/return re-raise, so a normal fall-through tests every arm's kind and falls out of all of them.
func (fc *funcCompiler) emitFinArms(r *finRegion) {
	arms := r.arms // rest() can register an arm on an OUTER region, never on this one
	for _, arm := range arms {
		mark := fc.top
		k := fc.pushTemp()
		t := fc.pushTemp()
		fc.loadConst(k, value.Number(float64(arm.kind)))
		fc.e.Emit(bytecode.OpStrictEq, t, r.kindReg, k)
		jSkip := fc.e.Emit(bytecode.OpJumpIfFalse, 0, t, 0)
		fc.popTo(mark) // the arm's own code starts from a clean top; the test is done with
		arm.rest()
		fc.e.PatchTarget(jSkip, fc.here())
	}
}

// emitReraise re-raises the pending completion recorded by a finally-style handler at its tail:
// kind 1 (R[kindReg]) → throw R[kindReg+1]; kind 2 → return R[kindReg+1]; otherwise fall through
// (normal). Shared by the for-of IteratorClose handler (compileTryFinally inlines its own copy).
func (fc *funcCompiler) emitReraise(kindReg uint16) {
	mark := fc.top
	one := fc.pushTemp()
	t := fc.pushTemp()
	fc.loadConst(one, value.Number(1))
	fc.e.Emit(bytecode.OpStrictEq, t, kindReg, one)
	jNotThrow := fc.e.Emit(bytecode.OpJumpIfFalse, 0, t, 0)
	fc.e.Emit(bytecode.OpThrow, kindReg+1, 1, 0) // a rethrow: the throw keeps its site
	fc.e.PatchTarget(jNotThrow, fc.here())
	fc.loadConst(one, value.Number(2))
	fc.e.Emit(bytecode.OpStrictEq, t, kindReg, one)
	jNotReturn := fc.e.Emit(bytecode.OpJumpIfFalse, 0, t, 0)
	fc.e.Emit(bytecode.OpReturn, kindReg+1, 0, 0)
	fc.e.PatchTarget(jNotReturn, fc.here())
	fc.popTo(mark)
}

// emitCloseAndReraise closes an iterator and then re-raises the pending completion (a finally-style
// handler's tail). On a THROW completion (kind 1) the close SWALLOWS return()'s own error/non-object
// result — the original throw wins, per IteratorClose; a RETURN completion propagates it. force ignores
// `done` (the for-of case is always mid-iteration); otherwise the close is conditional on `done`.
// prologReg (0xFFFF = none) gates the close on a boolean register: a for-of throws from next()/done/
// value (the iteration prologue) must NOT close the iterator — only an abrupt binding or body does.
func (fc *funcCompiler) emitCloseAndReraise(iter, done, kindReg uint16, force bool, prologReg uint16) {
	cThrow, cProp := uint16(2), uint16(0) // bit1 = swallow; both conditional on done
	if force {
		cThrow, cProp = 3, 1 // bit0 = force
	}
	var jSkipClose int = -1
	if prologReg != 0xFFFF {
		jSkipClose = fc.e.Emit(bytecode.OpJumpIfFalse, 0, prologReg, 0) // prologue throw → skip close
	}
	mark := fc.top
	one := fc.pushTemp()
	isThrow := fc.pushTemp()
	fc.loadConst(one, value.Number(1))
	fc.e.Emit(bytecode.OpStrictEq, isThrow, kindReg, one)
	jProp := fc.e.Emit(bytecode.OpJumpIfFalse, 0, isThrow, 0)
	fc.e.Emit(bytecode.OpIterClose, iter, done, cThrow) // throw completion: swallow
	jEnd := fc.e.Emit(bytecode.OpJump, 0, 0, 0)
	fc.e.PatchTarget(jProp, fc.here())
	fc.e.Emit(bytecode.OpIterClose, iter, done, cProp) // return/normal completion: propagate
	fc.e.PatchTarget(jEnd, fc.here())
	fc.popTo(mark)
	if jSkipClose >= 0 {
		fc.e.PatchTarget(jSkipClose, fc.here()) // prologue throw: jumped past the close, straight to re-raise
	}
	fc.emitReraise(kindReg)
}

// emitAsyncIterCloseSeq emits AsyncIteratorClose for a for-await loop: GetMethod the async iterator's
// return() and call it (OpAsyncCloseCall), then — unless the method was nullish — AWAIT the result
// (OpYield) and require that awaited value to be an Object (OpAsyncCloseCheck, step 6). Errors
// propagate (rejecting the async function); the awaited value is otherwise discarded.
//
// The step-6 test sits INSIDE the skip diamond on purpose. Step 3.b ("If return is undefined, return ?
// completion") leaves before the call, so a nullish return() reaches neither the Await nor the test —
// jSkip jumps past both. And the test is emitted here, once, rather than at the four call sites,
// because each site already places this whole sequence under the completion-appropriate handler: the
// three non-throw exits (unlabeled break, a crossing to an outer construct, and Lclose's return arm)
// let it propagate, while Lclose's throw arm runs it under a catch that discards — which is exactly
// step 4 ("If completion is a throw completion, return ? completion") preceding step 6, so a throw
// from the body still wins over this TypeError.
func (fc *funcCompiler) emitAsyncIterCloseSeq(iter uint16) {
	mark := fc.top
	promiseReg := fc.pushTemp()
	skipReg := fc.pushTemp()
	fc.e.Emit(bytecode.OpAsyncCloseCall, promiseReg, iter, skipReg)
	jSkip := fc.e.Emit(bytecode.OpJumpIfTrue, 0, skipReg, 0) // nullish return() → nothing to await
	awaited := fc.pushTemp()
	fc.e.Emit(bytecode.OpYield, awaited, promiseReg, 1)  // await return()'s result
	fc.e.Emit(bytecode.OpAsyncCloseCheck, awaited, 0, 0) // step 6: it must be an Object
	fc.e.PatchTarget(jSkip, fc.here())
	fc.popTo(mark)
}

// emitAsyncCloseLclose is the for-await finally handler's tail (a throw/return unwound here): run
// AsyncIteratorClose then re-raise the pending completion. On a THROW completion (kind 1) the close's
// errors are SWALLOWED (a catch handler discards them — the original throw wins, per AsyncIteratorClose
// step 4); a RETURN completion lets a close error propagate (replacing the return).
func (fc *funcCompiler) emitAsyncCloseLclose(iter, kindReg, prologReg uint16) {
	mark := fc.top
	// A rejection from the awaited next() (or from reading done/value) is NOT a body completion:
	// ForIn/OfBodyEvaluation propagates it with `?`, without AsyncIteratorClose. Closing anyway calls
	// the sync iterator's return() a SECOND time, on top of the one AsyncFromSyncIteratorContinuation
	// already performed on the rejection.
	jSkipClose := -1
	if prologReg != 0xFFFF {
		jSkipClose = fc.e.Emit(bytecode.OpJumpIfFalse, 0, prologReg, 0)
	}
	one := fc.pushTemp()
	isThrow := fc.pushTemp()
	fc.loadConst(one, value.Number(1))
	fc.e.Emit(bytecode.OpStrictEq, isThrow, kindReg, one)
	jThrow := fc.e.Emit(bytecode.OpJumpIfTrue, 0, isThrow, 0)
	fc.popTo(mark)
	// return completion: close, errors propagate (replace the return).
	fc.emitAsyncIterCloseSeq(iter)
	jDone := fc.e.Emit(bytecode.OpJump, 0, 0, 0)
	// throw completion: close under a catch handler that discards any error.
	fc.e.PatchTarget(jThrow, fc.here())
	errReg := fc.pushTemp()
	pushH := fc.e.Emit(bytecode.OpPushHandler, 0, errReg, 0) // catch → Lcatch (discard)
	fc.emitAsyncIterCloseSeq(iter)
	fc.e.Emit(bytecode.OpPopHandler, 0, 0, 0)
	fc.e.PatchTarget(pushH, fc.here()) // Lcatch: the close threw; errReg holds (and discards) it
	fc.popTo(mark)
	fc.e.PatchTarget(jDone, fc.here())
	if jSkipClose >= 0 {
		fc.e.PatchTarget(jSkipClose, fc.here())
	}
	fc.emitReraise(kindReg) // throw original (kind 1) / re-return (kind 2)
}

// isMemberExpr reports whether e is a (static or computed) member access — used to decide when a
// parenthesized optional-chain callee `(a?.b)(…)` still binds `this` to the member's base.
func isMemberExpr(e ast.Expr) bool {
	_, ok := e.(*ast.MemberExpr)
	return ok
}

// popLoop removes the innermost break/continue context.
func (fc *funcCompiler) popLoop() { fc.loops = fc.loops[:len(fc.loops)-1] }

// breakTarget resolves `break [label]`: the innermost context for an unlabeled break, else the
// nearest context with the matching label. Returns nil when there is no valid target.
// breakTarget resolves `break [label]`. An UNLABELED break binds to the innermost IterationStatement or
// SwitchStatement (BreakableStatement); a labeled BLOCK is reachable only through its label, so it must
// be skipped. Taking fc.loops[len-1] unconditionally made `for (x of it) { M: { …; break } }` break out
// of M and keep iterating — "1,2,3" where Node gives "1".
func (fc *funcCompiler) breakTarget(label string) *loopCtx {
	for i := len(fc.loops) - 1; i >= 0; i-- {
		if label == "" {
			if fc.loops[i].unlabeledTarget {
				return fc.loops[i]
			}
			continue
		}
		if fc.loops[i].hasLabel(label) {
			return fc.loops[i]
		}
	}
	return nil
}

// continueTarget resolves `continue [label]`: the innermost LOOP for an unlabeled continue (switches
// are skipped), else the context whose LABEL SET contains the label provided it is a loop. Returns nil
// when there is no valid target (including `continue` to a non-loop label) — the caller then raises
// the ContainsUndefinedContinueTarget early error.
//
// The label set is what makes `A: B: for(;;){ continue A }` legal: ContainsUndefinedContinueTarget for
// `BreakableStatement : IterationStatement` folds the whole accumulated labelSet into the iterationSet
// (14.13.1), so every label of the chain wrapping a loop is a valid continue target. A chain that
// bottoms out at anything else — a block (`A: B: { continue A }`) or a switch, which is breakable but
// not an IterationStatement — contributes nothing to the iteration set and still errors here.
func (fc *funcCompiler) continueTarget(label string) *loopCtx {
	for i := len(fc.loops) - 1; i >= 0; i-- {
		lc := fc.loops[i]
		if label == "" {
			if lc.isLoop {
				return lc
			}
			continue
		}
		if lc.hasLabel(label) {
			if lc.isLoop {
				return lc
			}
			return nil
		}
	}
	return nil
}

// addGlobalVar records a script-level var name (deduped, source order preserved).
func (fc *funcCompiler) addGlobalVar(name string) {
	fc.globalVars.add(name)
}

// markLexical records a let/const binding: a script-level one (funcsGlobal) is a global lexical
// (sentinel-bound at entry); otherwise it is a local lexical (its slot is TDZ-initialized).
func (fc *funcCompiler) markLexical(name string, funcsGlobal bool) {
	if name == "arguments" {
		// `let arguments` (sloppy-mode only) shares its slot with the implicit arguments object the
		// call entry fills; a TDZ sentinel there would shadow it. Skip TDZ for this name.
		return
	}
	if funcsGlobal {
		fc.globalLexical.add(name)
		return
	}
	if fc.lexical == nil {
		fc.lexical = map[string]bool{}
	}
	fc.lexical[name] = true
}

// markConst records a `const` binding (so an assignment to it is a TypeError): script-level on
// globalConst, otherwise local on constNames. Called alongside markLexical for const declarations.
func (fc *funcCompiler) markConst(name string, funcsGlobal bool) {
	if funcsGlobal {
		if !slices.Contains(fc.globalConst, name) {
			fc.globalConst = append(fc.globalConst, name)
		}
		return
	}
	if fc.constNames == nil {
		fc.constNames = map[string]bool{}
	}
	fc.constNames[name] = true
}

// isConstBinding reports whether name resolves to a `const` binding, walking the scope chain in
// resolveVar order: a local binding here decides it; otherwise look outward, ending at the
// script-level const set. A shadowing non-const local correctly masks an outer const.
func (fc *funcCompiler) isConstBinding(name string) bool {
	if _, ok := fc.locals[name]; ok {
		return fc.constNames[name]
	}
	if fc.parent != nil {
		return fc.parent.isConstBinding(name)
	}
	return slices.Contains(fc.globalConst, name)
}

// emitThrowConstAssign emits the TypeError an assignment to a const binding always raises. The
// caller has already evaluated the right-hand side (the throw replaces only the store), so the
// observable evaluation order matches the spec.
func (fc *funcCompiler) emitThrowConstAssign() {
	fc.e.Emit(bytecode.OpThrowTypeError, fc.c.propNameConst("Assignment to constant variable."), 0, 0)
}

// markPatConst marks every binding name a const pattern declares, mirroring markPatLexical.
func (c *compiler) markPatConst(pat ast.Pat, fc *funcCompiler, funcsGlobal bool) {
	switch p := pat.(type) {
	case *ast.IdentPat:
		fc.markConst(p.Name, funcsGlobal)
	case *ast.ObjectPat:
		for _, prop := range p.Props {
			c.markPatConst(prop.Value, fc, funcsGlobal)
		}
		if p.Rest != "" {
			fc.markConst(p.Rest, funcsGlobal)
		}
	case *ast.ArrayPat:
		for _, el := range p.Elems {
			if el.Pat != nil {
				c.markPatConst(el.Pat, fc, funcsGlobal)
			}
		}
		if p.Rest != "" {
			fc.markConst(p.Rest, funcsGlobal)
		}
		if p.RestPat != nil {
			c.markPatConst(p.RestPat, fc, funcsGlobal)
		}
	}
}

// markPatLexical marks every binding name a let/const pattern declares as lexical, mirroring
// collectPatNames's leaf walk.
func (c *compiler) markPatLexical(pat ast.Pat, fc *funcCompiler, funcsGlobal bool) {
	switch p := pat.(type) {
	case *ast.IdentPat:
		fc.markLexical(p.Name, funcsGlobal)
	case *ast.ObjectPat:
		for _, prop := range p.Props {
			c.markPatLexical(prop.Value, fc, funcsGlobal)
		}
		if p.Rest != "" {
			fc.markLexical(p.Rest, funcsGlobal)
		}
	case *ast.ArrayPat:
		for _, el := range p.Elems {
			if el.Pat != nil {
				c.markPatLexical(el.Pat, fc, funcsGlobal)
			}
		}
		if p.Rest != "" {
			fc.markLexical(p.Rest, funcsGlobal)
		}
		if p.RestPat != nil {
			c.markPatLexical(p.RestPat, fc, funcsGlobal)
		}
	}
}

// argShadowInfo records the split between the param-env `arguments` object (paramSlot) and a body
// `let/const arguments` binding (bodySlot) — see funcCompiler.argShadow.
type argShadowInfo struct {
	paramSlot uint16
	bodySlot  uint16
	isConst   bool
}

// bodyVarShadowInfo records one FDI step 28 body-var binding that shadows a parameter binding of the
// same name: paramSlot is the parameter's register (what a parameter-default closure captures),
// bodySlot the body binding's. isFn marks the name as a body FUNCTION declaration's, whose initial
// value is undefined rather than a copy of the parameter (step 28.d.ii's `functionNames` clause).
// See funcCompiler.bodyVarShadow.
type bodyVarShadowInfo struct {
	paramSlot uint16
	bodySlot  uint16
	isFn      bool
}

// declareBodyVarShadow implements FunctionDeclarationInstantiation step 28.d for one function-scope
// name declared by the BODY. When the function has parameter expressions the body has its own variable
// environment, so a `var` (or function declaration) whose name is also a parameter BoundName is a
// DISTINCT binding: the parameter keeps its value however the body reassigns its copy, which is exactly
// what a closure created in a parameter default observes. Allocates the body binding's slot on first
// sight and leaves fc.locals pointing at the parameter's (compileFunc switches it after parameter
// entry). isFn records that the name is a function declaration's, so its copy is suppressed. Reports
// whether the name is (now) shadowed — false means the caller's ordinary same-slot reuse is correct.
func (fc *funcCompiler) declareBodyVarShadow(name string, isFn bool) bool {
	if !fc.shadowParams[name] {
		return false
	}
	if sh, ok := fc.bodyVarShadow[name]; ok {
		sh.isFn = sh.isFn || isFn // `var a; function a(){}` — functionNames wins, the copy is suppressed
		return true
	}
	paramSlot, ok := fc.locals[name]
	if !ok { // unreachable: shadowParams is a snapshot of fc.locals taken before the body is collected
		return false
	}
	if int(fc.tempBase) >= maxOperand {
		fc.c.bail("too many locals")
	}
	if fc.bodyVarShadow == nil {
		fc.bodyVarShadow = map[string]*bodyVarShadowInfo{}
	}
	fc.bodyVarShadow[name] = &bodyVarShadowInfo{paramSlot: paramSlot, bodySlot: fc.tempBase, isFn: isFn}
	fc.tempBase++
	return true
}

// resolve returns the register slot bound to name, and whether name is a declared local.
func (fc *funcCompiler) resolve(name string) (uint16, bool) {
	r, ok := fc.locals[name]
	return r, ok
}

// pushTemp allocates the next temporary register.
// stmtBodyHasHandler reports whether a statement subtree contains a construct that emits an
// OpPushHandler — a for-of (its IteratorClose handler), a for-await/using for-of, a try (catch/finally),
// or a using declaration (its disposal scope). Used to SUPPRESS the for-of→indexed fast path when the
// loop body is itself handler-bearing (see the ForOfStmt case). Recurses through control-flow containers
// but NOT into nested functions (their handlers live in their own frame, cannot alias this loop's
// registers). Conservative: an undetected handler merely leaves that outer for-of on the slow path
// (still correct, still lowerable), never a miscompile.
func stmtBodyHasHandler(s ast.Stmt) bool {
	switch n := s.(type) {
	case nil:
		return false
	case *ast.ForOfStmt, *ast.TryStmt, *ast.UsingDecl:
		return true
	case *ast.BlockStmt:
		return stmtsHaveHandler(n.Body)
	case *ast.IfStmt:
		return stmtBodyHasHandler(n.Then) || stmtBodyHasHandler(n.Else)
	case *ast.WhileStmt:
		return stmtBodyHasHandler(n.Body)
	case *ast.DoWhileStmt:
		return stmtBodyHasHandler(n.Body)
	case *ast.ForStmt:
		return stmtBodyHasHandler(n.Init) || stmtBodyHasHandler(n.Body)
	case *ast.ForInStmt:
		return stmtBodyHasHandler(n.Body)
	case *ast.LabeledStmt:
		return stmtBodyHasHandler(n.Body)
	case *ast.WithStmt:
		return stmtBodyHasHandler(n.Body)
	case *ast.SwitchStmt:
		for _, c := range n.Cases {
			if stmtsHaveHandler(c.Body) {
				return true
			}
		}
		return false
	default:
		return false
	}
}

func stmtsHaveHandler(stmts []ast.Stmt) bool {
	for _, s := range stmts {
		if stmtBodyHasHandler(s) {
			return true
		}
	}
	return false
}

func (fc *funcCompiler) pushTemp() uint16 {
	if int(fc.top) >= maxOperand {
		fc.c.bail("register pressure")
	}
	r := fc.top
	fc.top++
	if fc.top > fc.maxReg {
		fc.maxReg = fc.top
	}
	return r
}

// popTo releases temporaries back down to mark (LIFO).
func (fc *funcCompiler) popTo(mark uint16) { fc.top = mark }

// here is the index (relative to the function entry) of the next instruction to be emitted — the
// backpatch target for a forward jump emitted earlier, in the unit a branch target is encoded in
// (bytecode.MaxTarget instructions, not bytes: a byte offset would cap a function with any branch
// in it at 8,191 instructions, and the spec bounds function size not at all).
func (fc *funcCompiler) here() int {
	n := fc.e.Len()
	if n > bytecode.MaxTarget {
		fc.c.bail("function too large for a jump target")
	}
	fc.label = n + 1
	return n
}

// retargetLast stores the value of the top temporary src into dst by rewriting the instruction just
// emitted to write dst instead, in place of a MOV dst, src after it, and reports whether it could.
// That instruction must be one whose only effect on registers is writing its result to A, after
// every read and every throw, and A must be src; and nothing may jump to the position the MOV would
// take, so every path to it runs that instruction. Then both forms read the same registers in the
// same order and write dst at the same point. The caller guarantees nothing reads src afterwards.
func (fc *funcCompiler) retargetLast(dst, src uint16) bool {
	n := fc.e.Len()
	if n == 0 || fc.label == n+1 || src+1 != fc.top || src < fc.tempBase {
		return false
	}
	op, a, _, _ := bytecode.DecodeAt(fc.e.Code(), (n-1)*bytecode.InstrSize)
	if a != src || !resultOnlyOp(op) {
		return false
	}
	fc.e.PatchA(n-1, dst)
	return true
}

// resultOnlyOp reports whether op's only register effect is its result in A (see retargetLast). A
// call's window above A is dead once it returns, and every tier writes the result to A (its call
// record's dst), so a call writes its local directly too.
func resultOnlyOp(op bytecode.Op) bool {
	switch op {
	case bytecode.OpCall,
		bytecode.OpLoadConst, bytecode.OpLoadWideConst, bytecode.OpLoadUndef, bytecode.OpLoadSmallInt, bytecode.OpMov,
		bytecode.OpGetProp, bytecode.OpGetIndex, bytecode.OpGetUpval, bytecode.OpGetBox,
		bytecode.OpGetGlobal, bytecode.OpGetGlobalLex,
		bytecode.OpAdd, bytecode.OpSub, bytecode.OpMul, bytecode.OpDiv, bytecode.OpMod, bytecode.OpPow,
		bytecode.OpBitAnd, bytecode.OpBitOr, bytecode.OpBitXor, bytecode.OpShl, bytecode.OpShr, bytecode.OpUShr,
		bytecode.OpNeg, bytecode.OpNot, bytecode.OpBitNot, bytecode.OpToNum, bytecode.OpToNumeric, bytecode.OpInc,
		bytecode.OpEq, bytecode.OpNeq, bytecode.OpStrictEq, bytecode.OpStrictNeq,
		bytecode.OpLt, bytecode.OpLte, bytecode.OpGt, bytecode.OpGte,
		bytecode.OpTypeofIs, bytecode.OpNullishTest, bytecode.OpNewObject:
		return true
	}
	return false
}

// optShortCircuit records, for the innermost open optional chain, a "if reg is nullish, jump to the
// chain's undefined result". It uses two existing ops (no new opcode): skip the jump when the base is
// NOT nullish, otherwise fall into an unconditional jump that OptChainExpr later patches to the
// undefined-set. The parser only marks a step Optional inside an OptChainExpr, so a chain is always open.
func (fc *funcCompiler) optShortCircuit(reg uint16) {
	if len(fc.optChains) == 0 {
		fc.c.bail("optional access outside an optional chain")
		return
	}
	jNot := fc.e.Emit(bytecode.OpJumpIfNotNullish, 0, reg, 0)
	jShort := fc.e.Emit(bytecode.OpJump, 0, 0, 0)
	fc.e.PatchTarget(jNot, fc.here())
	top := len(fc.optChains) - 1
	fc.optChains[top] = append(fc.optChains[top], jShort)
}

// undefinedExpr is a synthesized `void 0` — the AST spelling of an undefined literal, used by
// compiler-synthesized statements/expressions the same way a parsed program would spell it.
func undefinedExpr() ast.Expr { return &ast.UnaryExpr{Op: "void", X: &ast.NumberLit{Value: 0}} }

// strLit builds a synthesized string-literal AST node from a plain Go string.
func strLit(s string) *ast.StringLit { return &ast.StringLit{Value: utf16.Encode([]rune(s))} }

// decoratorContextExpr builds the `context` argument the decorators proposal's calling convention
// passes as a decorator's second argument: {kind, name, static, private}. This compiler implements
// decorator EVALUATION ORDER, APPLICATION ORDER (last-listed decorator runs first), and the
// (value, context) calling convention with return-value replacement/composition in full — but not
// `context.access` or `context.addInitializer`: a decorator that reaches for either sees it absent
// (a TypeError calling a non-function), not a silent no-op.
func decoratorContextExpr(kind, name string, hasName, static bool) ast.Expr {
	nameExpr := undefinedExpr()
	if hasName {
		nameExpr = strLit(name)
	}
	return &ast.ObjectLit{Props: []ast.Property{
		{Key: "kind", Value: strLit(kind)},
		{Key: "name", Value: nameExpr},
		{Key: "static", Value: &ast.BoolLit{Value: static}},
		{Key: "private", Value: &ast.BoolLit{Value: false}},
	}}
}

// evalDecoratorList compiles each decorator expression in LIST (source) order into consecutive
// registers starting at the current top (list[i] lands at base+i) and returns that base register.
// The registers stay live until the caller reclaims them — decoratorS-proposal evaluation order is
// list order; APPLICATION (calling) order is the caller's concern (last-listed first, per spec).
func (fc *funcCompiler) evalDecoratorList(list []ast.Expr) uint16 {
	base := fc.top
	for _, d := range list {
		fc.compileExpr(d)
	}
	return base
}

// callDecoratorFn calls decoratorReg(valueReg, {kind, name, static, private:false}) with this =
// undefined — the decorators proposal's (value, context) convention. Scratch is allocated at the
// current top; the result lands in a fresh temp the caller reads (fc.top-1) and reclaims.
func (fc *funcCompiler) callDecoratorFn(decoratorReg, valueReg uint16, kind, name string, hasName, static bool) uint16 {
	base := fc.top
	this := fc.pushTemp() // base
	fc.e.Emit(bytecode.OpLoadUndef, this, 0, 0)
	fn := fc.pushTemp() // base+1
	fc.e.Emit(bytecode.OpMov, fn, decoratorReg, 0)
	arg0 := fc.pushTemp() // base+2
	fc.e.Emit(bytecode.OpMov, arg0, valueReg, 0)
	fc.compileExpr(decoratorContextExpr(kind, name, hasName, static)) // base+3 (arg1)
	fc.e.Emit(bytecode.OpCall, base, base, 2)
	fc.popTo(base + 1) // result in base; this/fn/args reclaimed
	return base
}

// applyDecoratorReplace overwrites target with result UNLESS result is undefined: a decorator that
// returns undefined leaves the current value in place; returning anything else replaces it (a
// class/method/getter/setter decorator's return-value semantics). Mirrors applyDefault's shape with
// the branch inverted. Scratch is allocated at the current top and released.
func (fc *funcCompiler) applyDecoratorReplace(target, result uint16) {
	mark := fc.top
	u := fc.pushTemp()
	fc.e.Emit(bytecode.OpLoadUndef, u, 0, 0)
	eq := fc.pushTemp()
	fc.e.Emit(bytecode.OpStrictEq, eq, result, u) // result === undefined ?
	jSkip := fc.e.Emit(bytecode.OpJumpIfTrue, 0, eq, 0)
	fc.e.Emit(bytecode.OpMov, target, result, 0)
	fc.popTo(mark)
	fc.e.PatchTarget(jSkip, fc.here())
}

// appendComposerIfDefined appends result to the array in list UNLESS result is undefined — a field
// decorator that returns undefined contributes no initializer composer; returning a function queues
// it (classFieldInit reads the array back at each construction). Scratch is allocated at the current
// top and released.
func (fc *funcCompiler) appendComposerIfDefined(list, result uint16) {
	mark := fc.top
	u := fc.pushTemp()
	fc.e.Emit(bytecode.OpLoadUndef, u, 0, 0)
	eq := fc.pushTemp()
	fc.e.Emit(bytecode.OpStrictEq, eq, result, u)
	jSkip := fc.e.Emit(bytecode.OpJumpIfTrue, 0, eq, 0)
	fc.e.Emit(bytecode.OpAppendElem, list, result, 0)
	fc.popTo(mark)
	fc.e.PatchTarget(jSkip, fc.here())
}

// compileClass lowers a class to its desugared form and leaves the class value (the constructor
// function) in a single live temporary on top (so the ClassExpr expression case satisfies the
// "result on top" invariant; the ClassDecl statement case binds the name then pops). The desugaring
// (per the ClassExpr AST comment): the constructor becomes a JS function whose auto-created
// .prototype carries the instance methods and whose own properties carry the static methods. Class
// members are installed with the ordinary define op then made non-enumerable via OpClearEnum
// (object-literal members stay enumerable). Supports extends/super (both prototype links, super()
// via the construct protocol, super.x via [[HomeObject]]) and instance/static fields + static
// blocks; private/generator/async members and rest params bail cleanly so the whole class counts as
// not-yet-compiled rather than emitting a partial class.
//
// Class/method/field decorators (ce.Decorators / ClassMethod.Decorators / ClassField.Decorators) are
// applied per the decorators proposal's calling convention — see decoratorContextExpr's doc comment
// for exactly what is and isn't implemented.
func (fc *funcCompiler) compileClass(ce *ast.ClassExpr, nameHint string) uint16 {
	className := ce.Name
	if className == "" { // an anonymous class in a named binding context infers its .name (Named Evaluation)
		className = nameHint
	}
	// The class's OWN decorators (written before `class`) are evaluated in the ENCLOSING scope, before
	// anything about the class exists yet — the heritage expression, the class's own name binding, its
	// members. Evaluate them now, into consecutive registers BELOW everything else this function
	// allocates, so they stay live for the whole function; APPLIED at the very end, to the fully-built
	// (and static-initialized) class value, last-listed decorator first.
	var classDecBase uint16
	if len(ce.Decorators) > 0 {
		classDecBase = fc.evalDecoratorList(ce.Decorators)
	}
	// A ClassDeclaration / ClassExpression is STRICT MODE CODE: its constructor, methods, accessors, and
	// field initializers all compile strict regardless of the surrounding strictness. Member compileFunc
	// calls read c.strict, so force it here (restored after the class) — each member's own compileFunc
	// save/restore nests under it.
	savedStrict := fc.c.strict
	fc.c.strict = true
	defer func() { fc.c.strict = savedStrict }()
	for _, m := range ce.Methods {
		if m.IsGenerator && m.Kind != "" {
			fc.c.bail("generator accessor") // a get/set cannot be a generator
		}
	}

	// Private names (#x) are lexically scoped to the class body; push the scope so member bodies and
	// field initializers resolve them. (After the private-method bail, so only private fields remain.)
	fc.c.pushPrivScope(ce)
	defer fc.c.popPrivScope()

	// Per-evaluation private identity: mint a FRESH key per private name at class definition, held in a
	// boxed local the class's members capture as an upvalue (loadPrivKey reads it). Two evaluations of
	// this class expression get distinct keys → distinct private elements → the brand check tells them
	// apart. The key temps sit BELOW the class value; the result is collapsed onto the first and they're
	// cleaned up at the end. Allocated before the constructor compiles so its body resolves #x to them.
	privNames := classPrivateNames(ce)
	keyBase := fc.top

	// A named class expression binds its OWN name as an immutable lexical inside the class body
	// (methods, field initializers, static blocks, and the heritage expression) to the class itself —
	// invisible outside, and assignment throws. Like the per-evaluation private keys: a captured box the
	// member closures close over, initialized to the class value once it is built (after heritage runs, so
	// the binding is in TDZ during heritage evaluation — `class C extends C {}` is a ReferenceError). Only
	// an EXPLICIT name (ce.Name) gets it — not a .name inferred from a binding context. Save/restore the
	// enclosing binding of the same name so the inner binding is confined to the class body.
	// Emitted for every named class even when no member references the name (3 dead
	// instructions); a sound "class body references ce.Name" scan would trim it, but that needs a full
	// AST walker and class definition is not a hot path — skip it until it matters.
	bindClassName := ce.Name != ""
	var nameSlot, priorNameSlot uint16
	var hadPriorName, priorNameLex, priorNameConst bool
	popClassEnv := func() {} // the classEnv pop, when one was pushed (env mode only)
	if bindClassName {
		nameSlot = fc.pushTemp()
		fc.e.Emit(bytecode.OpLoadTDZ, nameSlot, 0, 0)
		fc.captured[nameSlot] = true
		fc.e.Emit(bytecode.OpBoxLocal, nameSlot, 0, 0)
		priorNameSlot, hadPriorName = fc.locals[ce.Name]
		priorNameLex, priorNameConst = fc.lexical[ce.Name], fc.constNames[ce.Name]
		fc.locals[ce.Name] = nameSlot
		if fc.lexical == nil {
			fc.lexical = map[string]bool{}
		}
		if fc.constNames == nil {
			fc.constNames = map[string]bool{}
		}
		fc.lexical[ce.Name], fc.constNames[ce.Name] = true, true
		// In env mode a member function resolves the class name through the RUNTIME chain (emitLoadVar
		// reroutes an upvalue to OpGetEnvName), so the captured box is not enough — publish the binding
		// as a Declarative Environment Record around the whole class definition, the classEnv the spec
		// gives it. Without it the member walks past to whatever the enclosing chain holds: a `with`
		// object, an outer binding of the same name, or the class declaration's own still-TDZ outer box
		// (a static block then threw "Cannot access 'K' before initialization"). The record aliases the
		// BOX, so the OpSetBox that initializes it after heritage is visible through the env. The push
		// must precede rCtor's OpMakeClosure — a closure captures the lexEnv live at its creation.
		if fc.envMode() || fc.topLevelEval {
			if idx := fc.envShapeForDecls([]lexDecl{{name: ce.Name, isConst: true}}); idx >= 0 {
				popClassEnv = fc.pushLexEnv(idx)
			}
		}
	}

	keySlots := make([]uint16, len(privNames))
	for i, name := range privNames {
		idx, _ := fc.c.privKey(name) // the mangled-name constant — the fresh key's content (cosmetic; identity is the ref)
		slot := fc.pushTemp()
		keySlots[i] = slot
		fc.e.Emit(bytecode.OpFreshPrivateKey, slot, idx, 0)
		fc.captured[slot] = true                   // capturable by members/nested functions
		fc.e.Emit(bytecode.OpBoxLocal, slot, 0, 0) // box it so the upvalue references the shared box
		fc.locals[privKeyLocal(name)] = slot
	}

	// Computed field keys are evaluated ONCE at class definition (in this enclosing scope), then stashed
	// in boxed locals the field-init / static-init closures capture as upvalues — so a `yield`/`await` in
	// the key runs in the surrounding generator/async function and a side-effecting key runs once, not per
	// construction. Allocate the boxes here (before those functions compile, so they capture them); the
	// keys are evaluated into them in source order with the methods' keys, before static-init runs. A
	// private field is never computed and a static block has no key, so `f.Computed` selects exactly the
	// public computed fields (instance and static).
	fieldKeySlot := map[int]uint16{}
	for i, f := range ce.Fields {
		if !f.Computed {
			continue
		}
		slot := fc.pushTemp()
		fieldKeySlot[i] = slot
		fc.e.Emit(bytecode.OpLoadUndef, slot, 0, 0)
		fc.captured[slot] = true
		fc.e.Emit(bytecode.OpBoxLocal, slot, 0, 0)
		fc.locals[fieldKeyLocal(i)] = slot
	}

	derived := ce.Super != nil
	instanceElems := false
	for _, f := range ce.Fields {
		instanceElems = instanceElems || !f.Static
	}
	for _, m := range ce.Methods {
		instanceElems = instanceElems || m.Private && !m.Static
	}
	fieldInitsInBody := !derived && instanceElems
	var fieldInitSlot uint16
	if fieldInitsInBody {
		fieldInitSlot = fc.pushTemp()
		fc.e.Emit(bytecode.OpLoadUndef, fieldInitSlot, 0, 0)
		fc.captured[fieldInitSlot] = true
		fc.e.Emit(bytecode.OpBoxLocal, fieldInitSlot, 0, 0)
		fc.locals[fieldInitLocal] = fieldInitSlot
	}
	// [[HomeObject]] (for super.x) is stamped on members only when the class actually uses super, so
	// a class with no super emits no HomeObject code.
	// bodyUsesSuper alone misses super used only inside a nested arrow (super is lexical → the arrow
	// inherits the member's [[HomeObject]]); usesSuperLexical also descends into arrows.
	classUsesSuper := derived || usesSuperLexical(ce.CtorBody)
	for _, m := range ce.Methods {
		if usesSuperLexical(m.Body) {
			classUsesSuper = true
		}
	}
	for i, f := range ce.Fields { // a field initializer's arrow may use super (e.g. `f = () => super.x`)
		if f.Block == nil && usesSuperLexical(classFieldInit(f, i, "")) {
			classUsesSuper = true
		} else if f.Block != nil && usesSuperLexical(f.Block) { // a `static { ... }` block
			classUsesSuper = true
		}
	}

	// Field decorators: CALL each decorated field's decorators now (with (undefined, context) — a
	// field has no value yet, unlike a method/class decorator), last-listed first, collecting every
	// non-undefined RETURN VALUE into a per-field boxed array — an "initializer composer" list
	// classFieldInit (below) reads back from the field-init/static-init closure and threads the
	// field's raw initial value through, at each construction (`composer.call(this, value)`,
	// left-to-right over the collected list — the decorators proposal's field-initializer chaining).
	// Like the computed-field-key note below, this runs after every METHOD decorator would
	// (methods and fields are separate AST lists, and this pass also precedes the methods loop) — an
	// ordering only observable for a side-effecting decorator EXPRESSION; no test exercises it.
	// boxed names the other synthetic boxed locals below, the decorated fields' composer lists and the
	// instance private methods' values, which the class drops with its key region like the keys.
	var boxed []string
	fieldComposerList := map[int]string{}
	for i, f := range ce.Fields {
		if len(f.Decorators) == 0 {
			continue
		}
		listReg := fc.pushTemp()
		fc.e.Emit(bytecode.OpNewArray, listReg, listReg, 0)
		fc.captured[listReg] = true
		fc.e.Emit(bytecode.OpBoxLocal, listReg, 0, 0)
		local := fmt.Sprintf("\x00fdec\x00%d", i)
		fc.locals[local] = listReg
		fieldComposerList[i] = local
		boxed = append(boxed, local)

		decBase := fc.evalDecoratorList(f.Decorators)
		n := len(f.Decorators)
		scratchBase := decBase + uint16(n)
		for j := n - 1; j >= 0; j-- {
			u := fc.pushTemp()
			fc.e.Emit(bytecode.OpLoadUndef, u, 0, 0) // arg0: a field decorator receives undefined
			result := fc.callDecoratorFn(decBase+uint16(j), u, "field", f.Name, true, f.Static)
			// listReg now holds a BOX (OpBoxLocal above), not the array itself — unwrap it before
			// mutating (mirrors emitLoadVar's OpGetBox for any other boxed-local read in this function).
			arr := fc.pushTemp()
			fc.e.Emit(bytecode.OpGetBox, arr, listReg, 0)
			fc.appendComposerIfDefined(arr, result)
			fc.popTo(scratchBase)
		}
		fc.popTo(listReg + 1) // release the decorator-function registers; listReg (boxed) stays
	}

	// Partition fields: instance-field initializers run per construction — prepended to a BASE
	// class's constructor body, or, for a DERIVED class, in a separate function super() runs after it
	// binds `this`; static fields and static blocks run once at class definition.
	//
	// A static `{ ... }` block is its OWN function: ClassStaticBlockDefinitionEvaluation builds its body
	// with OrdinaryFunctionCreate, so a `var` it declares is scoped to that block — it neither leaks to
	// a sibling static block nor shadows the enclosing var of the same name. So each block gets its own
	// static-init unit. Consecutive static FIELD initializers share one unit: they are expressions and
	// declare nothing, so their var scope is unobservable, and one closure per class stays the norm.
	var instanceInits []ast.Stmt
	type staticUnit struct {
		body    []ast.Stmt
		isBlock bool
	}
	var staticUnits []staticUnit
	// Where V8 starts the instance and the static member initializer, its one function for all the
	// static members: at the first member each runs.
	var instanceAt, staticAt ast.Pos
	for i, f := range ce.Fields {
		composer := fieldComposerList[i]
		if f.Static {
			staticAt = cmp.Or(staticAt, f.Pos)
		}
		switch {
		case !f.Static:
			instanceInits = append(instanceInits, classFieldInit(f, i, composer)...)
			instanceAt = cmp.Or(instanceAt, f.Pos)
		case f.Block != nil: // a `static { ... }` block — its own function (see above)
			staticUnits = append(staticUnits, staticUnit{body: f.Block, isBlock: true})
		default: // a static field: extend the current field run, or start one
			if n := len(staticUnits); n > 0 && !staticUnits[n-1].isBlock {
				staticUnits[n-1].body = append(staticUnits[n-1].body, classFieldInit(f, i, composer)...)
			} else {
				staticUnits = append(staticUnits, staticUnit{body: classFieldInit(f, i, composer)})
			}
		}
	}

	// The constructor. An explicit one compiles its params+body; a derived class with no explicit
	// constructor gets the default `constructor(...args) { super(...args); }` (args passed on as they
	// came, SuperCallExpr.Forward); a base class with none gets an empty function (compileFunc adds the trailing
	// return). OpMakeFunc auto-creates the .prototype (with a .constructor backlink).
	var ctorParams []ast.Param
	var ctorBody []ast.Stmt
	ctorRest := ce.CtorRest
	switch {
	case ce.HasCtor:
		ctorParams, ctorBody = ce.CtorParams, ce.CtorBody
	case derived:
		// V8's default constructor, its super call included, is at the class's position. Its rest
		// parameter has a name no field initializer can refer to.
		pos := fc.literalPos(ce)
		ctorRest = defaultCtorArgs
		ctorBody = []ast.Stmt{&ast.ExprStmt{Pos: pos, X: &ast.SuperCallExpr{
			Args: []ast.Expr{&ast.SpreadExpr{X: &ast.Ident{Name: defaultCtorArgs}}}, Pos: pos, Forward: true,
		}}}
	}
	// A constructor allows super.x (it has a [[HomeObject]]); a DERIVED constructor also allows super().
	fc.c.nextSuperPropOK, fc.c.nextSuperCallOK = true, derived
	fc.c.nextEnvRole = fc.c.envRoles[classMemberKey{ce, memberCtor, 0}] // direct-eval role (EnvNone if absent)
	// ClassDefinitionEvaluation sets the constructor's [[SourceText]] to the WHOLE class's source, not
	// the constructor's — and does so for the default constructor too, so `String(C)` round-trips the
	// class and the `/^class/` sniff every DI container uses answers true.
	fc.c.nextSource = ce.Source
	fc.c.nextFieldInits = fieldInitsInBody
	if derived && ce.HasCtor {
		fc.c.nextCtor = [2]ast.Pos{ce.CtorPos, ce.CtorEnd}
	}
	fc.c.nextEntry = ce.Pos
	if ce.HasCtor {
		fc.c.nextEntry = ce.CtorPos
	}
	cidx := fc.c.compileFunc(className, ctorParams, ctorRest, ctorBody)
	fc.c.funcs[cidx].derivedCtor = derived
	fc.c.funcs[cidx].classCtor = true
	fc.c.funcs[cidx].fieldInitsInBody = fieldInitsInBody

	// Instance private methods/accessors install PER-INSTANCE during InitializeInstanceElements (not on
	// the prototype): the shared method value (or an accessor's getter/setter) is captured into a boxed
	// local here, and a synthesized PrivateMethodInstall statement — prepended BEFORE the field
	// initializers (spec order: methods before fields, so a field initializer may call a private method)
	// — adds the per-instance element from the field-init closure. The methods loop below stores each
	// value into its box (OpSetBox) instead of installing it on the prototype.
	instPrivAccessor := map[string]bool{} // private name -> is an accessor (get/set), else a data method
	var instPrivOrder []string
	for _, m := range ce.Methods {
		if !m.Private || m.Static {
			continue
		}
		if _, seen := instPrivAccessor[m.Name]; !seen {
			instPrivOrder = append(instPrivOrder, m.Name)
		}
		instPrivAccessor[m.Name] = instPrivAccessor[m.Name] || m.Kind == "get" || m.Kind == "set"
	}
	if len(instPrivOrder) > 0 {
		declBox := func(name string) {
			slot := fc.pushTemp()
			fc.e.Emit(bytecode.OpLoadUndef, slot, 0, 0)
			fc.captured[slot] = true
			fc.e.Emit(bytecode.OpBoxLocal, slot, 0, 0)
			fc.locals[name] = slot
			boxed = append(boxed, name)
		}
		var installs []ast.Stmt
		for _, name := range instPrivOrder {
			if instPrivAccessor[name] {
				declBox(privMethodValLocal(name, "g"))
				declBox(privMethodValLocal(name, "s"))
			} else {
				declBox(privMethodValLocal(name, "m"))
			}
			installs = append(installs, &ast.ExprStmt{X: &ast.PrivateMethodInstall{Name: name, Accessor: instPrivAccessor[name]}})
		}
		instanceInits = append(installs, instanceInits...)
	}

	// Instance fields init in a SEPARATE function (both base and derived), invoked with this = the new
	// instance and new.target = undefined: a derived class runs it inside super(); a base class runs it
	// at the start of construction (vm.construct). A field initializer is its own scope — new.target is
	// undefined and `arguments` is not the constructor's — which the inlined-into-base-ctor model got
	// wrong. It has a [[HomeObject]] (the prototype) → super.x is legal, incl. in a direct eval.
	if len(instanceInits) > 0 {
		fc.c.nextSuperPropOK = true
		fc.c.nextArgsForbidden = true // a field initializer has no `arguments` binding (ContainsArguments early error)
		fc.c.nextEnvRole = fc.c.envRoles[classMemberKey{ce, memberFieldInit, 0}]
		fc.c.nextEntry = cmp.Or(instanceAt, ce.Pos)
		fidx := fc.c.compileFunc(ce.Name, nil, "", instanceInits)
		fc.c.funcs[fidx].memberInit = bytecode.MemberInitInstance
		fc.c.funcs[cidx].fieldInit = uint32(fidx) + 1
	}
	rCtor := fc.pushTemp()
	fc.emitMakeFunc(rCtor, cidx)

	// Read the constructor's .prototype into a register; instance methods install onto it, static
	// methods onto the constructor itself. Both stay live through every member install.
	rProto := fc.pushTemp()
	fc.e.Emit(bytecode.OpGetProp, rProto, rCtor, fc.c.propNameConst("prototype"))

	// extends: link both chains — instances inherit (C.prototype.[[Prototype]] = B.prototype) and
	// statics inherit (C.[[Prototype]] = B, the constructor object itself).
	if derived {
		mark := fc.top
		rB := fc.compileExpr(ce.Super)
		fc.e.Emit(bytecode.OpCheckSuperCtor, rB, 0, 0)  // null or a constructor — BEFORE reading B.prototype
		fc.e.Emit(bytecode.OpSetProto, rProto, rB, 0)   // C.prototype.[[Prototype]] = B.prototype
		fc.e.Emit(bytecode.OpSetProtoObj, rCtor, rB, 1) // C.[[Prototype]] = B (C=1: a null superclass → %FunctionPrototype%)
		fc.popTo(mark)
	}
	if classUsesSuper {
		fc.e.Emit(bytecode.OpSetHome, rCtor, rProto, 0) // constructor's [[HomeObject]] = C.prototype
	}
	if bindClassName {
		fc.e.Emit(bytecode.OpSetBox, nameSlot, rCtor, 0) // initialize the class-name binding (heritage ran in its TDZ)
	}

	// Instance field initializers run as a closure (not a by-index call): build it, stamp its
	// [[HomeObject]] = the prototype (super.x in a field init), and stash it on the constructor under
	// an unforgeable key. vm.construct (base) / vm.superCall (derived) read it and call it with the new
	// instance. As a closure it captures the per-evaluation private keys (and any enclosing bindings),
	// which a by-index call could not. The fieldInit funcEntry index doubles as the "has field init" flag.
	if fieldInitIdx := fc.c.funcs[cidx].fieldInit; fieldInitIdx != 0 {
		mark := fc.top
		rfi := fc.pushTemp()
		fc.emitMakeFunc(rfi, int(fieldInitIdx-1))
		fc.e.Emit(bytecode.OpSetHome, rfi, rProto, 0) // field-init [[HomeObject]] = the prototype
		if fieldInitsInBody {
			fc.e.Emit(bytecode.OpSetBox, fieldInitSlot, rfi, 0)
		} else {
			kr := fc.pushTemp()
			fc.loadName(kr, bytecode.PrivateFieldInitKey)
			fc.e.Emit(bytecode.OpAddPrivate, rCtor, kr, rfi)
		}
		fc.popTo(mark)
	}

	// The computed keys, methods' and fields' alike, in source order (ClassElementEvaluation), each
	// ToPropertyKey'd once. No key can reach the class under construction, so evaluating them all before
	// any method installs is not observable. A method's key waits in a register for its install, a
	// field's goes to its captured box, read by the field-init closure and by static-init below.
	type computedKey struct{ elem, method, field int }
	var keyOrder []computedKey
	for i, m := range ce.Methods {
		if m.Computed {
			keyOrder = append(keyOrder, computedKey{m.Elem, i, -1})
		}
	}
	for i, f := range ce.Fields {
		if f.Computed {
			keyOrder = append(keyOrder, computedKey{f.Elem, -1, i})
		}
	}
	slices.SortFunc(keyOrder, func(a, b computedKey) int { return a.elem - b.elem })
	keysBase := fc.top
	methodKey := map[int]uint16{}
	for _, k := range keyOrder {
		if k.method >= 0 {
			rk := fc.compileExpr(ce.Methods[k.method].KeyExpr)
			fc.e.Emit(bytecode.OpToPropertyKey, rk, rk, 0)
			methodKey[k.method] = rk
			continue
		}
		mark := fc.top
		rk := fc.compileExpr(ce.Fields[k.field].KeyExpr)
		fc.e.Emit(bytecode.OpToPropertyKey, rk, rk, 0)
		fc.e.Emit(bytecode.OpSetBox, fieldKeySlot[k.field], rk, 0)
		fc.popTo(mark)
	}

	for mi, m := range ce.Methods {
		target := rProto
		if m.Static {
			target = rCtor
		}
		// A private method's .name keeps the `#` ("#m", "get #m"); an accessor's is prefixed
		// ("get x" / "set x"); a computed accessor's name is stamped at runtime (deferred) so its
		// compile-time hint stays the bare key.
		mName := m.Name
		if m.Private {
			mName = "#" + mName
		}
		if !m.Computed && (m.Kind == "get" || m.Kind == "set") {
			mName = m.Kind + " " + mName
		}
		// A class method / getter / setter has no own .prototype (a generator method keeps it — newFunction
		// gates NoPrototype on !IsGenerator; an async method is already prototype-less via IsAsync).
		fc.c.nextNoPrototype = true
		fc.c.nextSuperPropOK = true                                            // a method/accessor allows super.x (it has a [[HomeObject]]); super() is not a method context
		fc.c.nextEnvRole = fc.c.envRoles[classMemberKey{ce, memberMethod, mi}] // direct-eval role (EnvNone if absent)
		fc.c.nextSource = m.Source                                             // [[SourceText]] for Function.prototype.toString
		fc.c.nextEntry = m.StartPos
		var midx int
		switch {
		case m.IsAsync && m.IsGenerator:
			midx = fc.c.compileAsyncGen(mName, m.Params, m.Rest, m.Body)
		case m.IsAsync:
			midx = fc.c.compileAsync(mName, m.Params, m.Rest, m.Body)
		case m.IsGenerator:
			midx = fc.c.compileGenerator(mName, m.Params, m.Rest, m.Body)
		default:
			midx = fc.c.compileFunc(mName, m.Params, m.Rest, m.Body)
			if m.Kind == "" && !m.Computed && !m.Private {
				fc.c.notePropProto(m.Name, midx)
			}
		}
		mark := fc.top
		rfn := fc.pushTemp()
		fc.emitMakeFunc(rfn, midx)
		if classUsesSuper {
			fc.e.Emit(bytecode.OpSetHome, rfn, target, 0) // method's [[HomeObject]] = its install target
		}
		if len(m.Decorators) > 0 {
			// A method decorator (public, non-computed, non-accessor — the parser translation layer
			// rejects anything else) is CALLED now, right after the method value is built and before it
			// installs anywhere: (currentValue, context), last-listed first, replacing rfn with each
			// non-undefined return value in turn — the final rfn is what actually installs below.
			decBase := fc.evalDecoratorList(m.Decorators)
			n := len(m.Decorators)
			scratchBase := decBase + uint16(n)
			for j := n - 1; j >= 0; j-- {
				result := fc.callDecoratorFn(decBase+uint16(j), rfn, "method", m.Name, true, m.Static)
				fc.applyDecoratorReplace(rfn, result)
				fc.popTo(scratchBase)
			}
			fc.popTo(rfn + 1) // release the decorator-function registers; rfn (the final value) stays
		}
		if m.Private {
			// STATIC private members install on the constructor (an own PropPrivate entry on C); `C.#m`
			// resolves by an OWN-entry lookup, so a subclass receiver D — which has no own brand — correctly
			// does not reach it. An INSTANCE private method/accessor is NOT installed on the prototype: its
			// shared value is stashed into the captured box declared above, and the field-init closure adds
			// the per-instance element during InitializeInstanceElements (after super returns).
			if m.Static {
				kr := fc.pushTemp()
				fc.loadPrivKey(kr, m.Name)
				switch m.Kind {
				case "get": // install the accessor under the per-evaluation key's ref (NOT interned) + mark private
					fc.e.Emit(bytecode.OpDefinePrivateGetter, target, kr, rfn)
				case "set":
					fc.e.Emit(bytecode.OpDefinePrivateSetter, target, kr, rfn)
				default:
					fc.e.Emit(bytecode.OpAddPrivate, target, kr, rfn)
				}
			} else {
				half := "m"
				switch m.Kind {
				case "get":
					half = "g"
				case "set":
					half = "s"
				}
				fc.e.Emit(bytecode.OpSetBox, fc.locals[privMethodValLocal(m.Name, half)], rfn, 0)
			}
			fc.popTo(mark)
			continue
		}
		if m.Computed {
			rkey := methodKey[mi]
			prefix := uint16(0)
			switch m.Kind {
			case "get":
				prefix = 1
			case "set":
				prefix = 2
			}
			fc.e.Emit(bytecode.OpSetFnName, rfn, rkey, prefix) // method/accessor .name = ("get "/"set " +) key
			switch m.Kind {
			case "get":
				fc.e.Emit(bytecode.OpDefineGetterIndex, target, rkey, rfn)
			case "set":
				fc.e.Emit(bytecode.OpDefineSetterIndex, target, rkey, rfn)
			default:
				// CreateDataPropertyOrThrow (a [[DefineOwnProperty]], not [[Set]]): spec MethodDefinition
				// evaluation; also makes a static computed `['prototype']` method throw TypeError (the
				// constructor's non-configurable "prototype" cannot be redefined).
				fc.e.Emit(bytecode.OpDefineIndex, target, rkey, rfn)
			}
			fc.e.Emit(bytecode.OpClearEnumIndex, target, rkey, 0)
		} else if fc.c.keyedName(m.Name) {
			rkey := fc.namedKey(m.Name)
			switch m.Kind {
			case "get":
				fc.e.Emit(bytecode.OpDefineGetterIndex, target, rkey, rfn)
			case "set":
				fc.e.Emit(bytecode.OpDefineSetterIndex, target, rkey, rfn)
			default:
				fc.e.Emit(bytecode.OpDefineIndex, target, rkey, rfn)
			}
			fc.e.Emit(bytecode.OpClearEnumIndex, target, rkey, 0)
		} else {
			k := fc.c.propNameConst(m.Name)
			switch m.Kind {
			case "get":
				fc.e.Emit(bytecode.OpDefineGetter, target, k, rfn)
				fc.e.Emit(bytecode.OpClearEnum, target, k, 0)
			case "set":
				fc.e.Emit(bytecode.OpDefineSetter, target, k, rfn)
				fc.e.Emit(bytecode.OpClearEnum, target, k, 0)
			default:
				// Define-own (not [[Set]]): a method overrides a non-writable own prop, e.g. a
				// `static name(){}` over the constructor's auto-created `.name`. Already non-enumerable.
				fc.e.Emit(bytecode.OpDefineMethod, target, k, rfn)
			}
		}
		fc.popTo(mark)
	}
	fc.popTo(keysBase)

	// Static fields + static blocks: run once, after the methods are installed, in synthesized functions
	// invoked with `this` = the class (so `this.x = ...` and a static block's `this` resolve to the
	// constructor without needing a closure). Source order is preserved, and each unit is called before
	// the next is created — a static block may reference what an earlier one assigned.
	for _, u := range staticUnits {
		fc.c.nextArgsForbidden = true                                             // a static field initializer / static block has no `arguments` binding
		fc.c.nextEnvRole = fc.c.envRoles[classMemberKey{ce, memberStaticInit, 0}] // direct-eval role (EnvNone if absent)
		fc.c.nextEntry = staticAt
		sidx := fc.c.compileFunc(ce.Name, nil, "", u.body)
		fc.c.funcs[sidx].memberInit = bytecode.MemberInitStatic
		mark := fc.top
		base := fc.pushTemp() // R[base] = this (the class)
		fc.e.Emit(bytecode.OpMov, base, rCtor, 0)
		fnSlot := fc.pushTemp() // R[base+1] = the static-init function
		fc.emitMakeFunc(fnSlot, sidx)
		if usesSuperLexical(u.body) {
			fc.e.Emit(bytecode.OpSetHome, fnSlot, rCtor, 0) // super.x in a static field/block resolves on C.[[Prototype]]
		}
		fc.e.Emit(bytecode.OpCall, base, base, 0) // call with no args; the result is discarded
		fc.popTo(mark)
	}

	if bindClassName {
		// Pop the classEnv now that every member closure has been created AND every static initializer
		// has run. The region between push and pop is straight-line expression code (heritage, computed
		// keys, member installs, static-init calls, decorators) — no break/continue can cross it, so the
		// only edge that skips this pop is an unwinding throw, openBlockEnv's pre-existing exposure.
		popClassEnv()
		// Restore the enclosing binding of the class name — the inner immutable binding was confined to
		// the class body (its box was captured into the member closures, so the slot is free to reclaim).
		if hadPriorName {
			fc.locals[ce.Name] = priorNameSlot
		} else {
			delete(fc.locals, ce.Name)
		}
		fc.lexical[ce.Name], fc.constNames[ce.Name] = priorNameLex, priorNameConst
		delete(fc.captured, nameSlot)
	}
	var result uint16
	if bindClassName || len(privNames) > 0 || len(fieldKeySlot) > 0 || fieldInitsInBody || len(boxed) > 0 {
		// Collapse the class value onto the first temp of the key region and drop the rest, reclaiming the
		// slots (the per-evaluation private keys, computed field keys, and the class-name binding were all
		// already captured into the member closures at their OpMakeClosure / read by the now-emitted key
		// evaluations, so the registers are free to reuse). Remove the key locals so later code in this
		// function doesn't resolve #names or a stale field-key local (and a reused slot isn't treated as a
		// boxed binding).
		fc.e.Emit(bytecode.OpMov, keyBase, rCtor, 0)
		fc.popTo(keyBase + 1)
		for i, name := range privNames {
			delete(fc.locals, privKeyLocal(name))
			delete(fc.captured, keySlots[i])
		}
		for i, slot := range fieldKeySlot {
			delete(fc.locals, fieldKeyLocal(i))
			delete(fc.captured, slot)
		}
		if fieldInitsInBody {
			delete(fc.locals, fieldInitLocal)
			delete(fc.captured, fieldInitSlot)
		}
		for _, name := range boxed {
			delete(fc.captured, fc.locals[name])
			delete(fc.locals, name)
		}
		result = keyBase
	} else {
		fc.popTo(rCtor + 1) // drop rProto (and any scratch); the class value is the single live temp
		result = rCtor
	}
	if len(ce.Decorators) == 0 {
		return result
	}
	// Class decorators apply to the FULLY BUILT (and static-initialized) class value, last-listed
	// first: (currentValue, {kind:"class", name, static:false, private:false}), each non-undefined
	// return value replacing what the NEXT (outer) decorator sees. The class's own inner self-
	// reference (nameSlot, already initialized above to the ORIGINAL rCtor) is untouched — only the
	// outer/exported value changes, exactly as classDecBase's registers (evaluated before the class
	// existed, back at the top of this function) are now finally consumed.
	for i := len(ce.Decorators) - 1; i >= 0; i-- {
		r := fc.callDecoratorFn(classDecBase+uint16(i), result, "class", className, className != "", false)
		fc.applyDecoratorReplace(result, r)
		fc.popTo(result + 1)
	}
	fc.e.Emit(bytecode.OpMov, classDecBase, result, 0)
	fc.popTo(classDecBase + 1)
	return classDecBase
}

// classFieldInit builds the statement(s) that install a class field — a computed key when
// f.Computed, and `void 0` when there is no initializer (so the own property still exists as
// undefined). Prepended to the constructor for an instance field; run in the static-init function
// for a static field. Instance fields and static fields are enumerable (unlike methods), which the
// ordinary SETPROP/SETINDEX assignment provides.
// idx is the field's index in ce.Fields, used to name the synthetic local holding a computed key that
// was evaluated at class definition (see fieldKeyLocal / compileClass): a computed field's key is
// loaded from that captured upvalue, NOT re-evaluated here, so the key runs once in the enclosing scope.
// composerLocal is the synthetic captured-local name of a decorated field's boxed initializer-composer
// array (compileClass's field-decorator pass), or "" for an undecorated field: when set, the field's
// raw initial value is threaded through every collected composer — `value = composer.call(this,
// value)`, in collection order — before being installed (a decorated field is always public and
// non-computed; the parser translation layer rejects any other combination).
func classFieldInit(f ast.ClassField, idx int, composerLocal string) []ast.Stmt {
	init := f.Init
	if init == nil {
		init = undefinedExpr()
	}
	if f.Private { // a private field installs a private element (OpAddPrivate), never a normal property
		return []ast.Stmt{&ast.ExprStmt{X: &ast.PrivateFieldInit{Name: f.Name, Value: init}}}
	}
	var keyExpr ast.Expr
	nameHint := ""
	if f.Computed {
		keyExpr = &ast.PrecomputedKey{Local: fieldKeyLocal(idx)} // load the class-def-time key, don't re-evaluate
	} else {
		nameHint = f.Name // `x = function(){}` → .name "x" (computed-key naming is deferred)
	}
	value := init
	if composerLocal != "" {
		fv := fmt.Sprintf("\x00fv\x00%d", idx)   // the running composed value
		cb := fmt.Sprintf("\x00fdcb\x00%d", idx) // the for-of loop variable (one composer function)
		return []ast.Stmt{
			&ast.VarDecl{Kind: "let", Bindings: []ast.Binding{{Target: &ast.IdentPat{Name: fv}, Init: init}}},
			&ast.ForOfStmt{
				Kind: "const", Name: cb, Source: &ast.Ident{Name: composerLocal},
				Body: &ast.ExprStmt{X: &ast.AssignExpr{Name: fv, Value: &ast.CallExpr{
					Callee: &ast.MemberExpr{Obj: &ast.Ident{Name: cb}, Key: "call"},
					Args:   []ast.Expr{&ast.ThisExpr{}, &ast.Ident{Name: fv}},
				}}},
			},
			&ast.ExprStmt{X: &ast.MemberAssignExpr{
				Obj: &ast.ThisExpr{}, Key: f.Name, KeyExpr: keyExpr, Computed: f.Computed,
				Value: &ast.Ident{Name: fv}, Define: true,
			}},
		}
	}
	return []ast.Stmt{&ast.ExprStmt{X: &ast.MemberAssignExpr{
		Obj:      &ast.ThisExpr{},
		Key:      f.Name,
		KeyExpr:  keyExpr,
		Computed: f.Computed,
		Value:    value,
		NameHint: nameHint,
		Define:   true, // DefineField: CreateDataPropertyOrThrow, not [[Set]]
	}}}
}

// bindPattern destructures the value held in register src into pat, binding (or assigning) each
// leaf. It leaves the temporary stack balanced (scratch is pushed above the caller's top and popped
// before returning) and never moves src, so the caller keeps src live. An IdentPat leaf stores to
// the name's location via storeLeaf (shared by declarations — whose names are pre-hoisted — and
// assignments); a MemberPat leaf (assignment only) stores to the member. Object patterns read by key
// after a RequireObjectCoercible check; ARRAY patterns drive the full iterator protocol (any
// iterable, with done-tracking and IteratorClose); a per-leaf Default applies when the read value is
// undefined; nested patterns recurse. Object/array REST is supported.
// patIdentName returns the binding name when pat is a simple identifier leaf (for Named Evaluation
// of a default initializer: `{x = fn}` / `[x = fn]` → fn.name === "x"); "" for any other pattern.
func patIdentName(pat ast.Pat) string {
	if ip, ok := pat.(*ast.IdentPat); ok {
		return ip.Name
	}
	return ""
}

// decl distinguishes a binding's own initialization (a declaration: `let [x] = …`, `for (const x …)`,
// a parameter) from an assignment to an existing binding (`[x] = …`). It only matters for a leaf that
// resolves to a script-level (global) lexical: a declaration defines it (OpSetGlobal C=0, leaving the
// dead zone), while an assignment goes through putGlobal (C=1), which is TDZ-checked.
// bindPatternResolved is bindPattern for a pattern whose identifier leaves go through
// ResolveBinding + PutValue rather than InitializeBinding — BindingInitialization with `environment` =
// undefined (`var {x} = …`, `for (var {x} of …)`) and DestructuringAssignmentEvaluation (`({x} = …)`).
// Only observable inside a `with`, where each leaf must consult the with-object(s) first.
// bindPatternForOfHead binds a for-in/for-of head PATTERN to the iteration value. A `var` head
// (lhsKind varBinding) and a bare pattern head (lhsKind assignment) both resolve each leaf through the
// running environment; a let/const/using head initializes its own fresh iterationEnv bindings.
func (fc *funcCompiler) bindPatternForOfHead(pat ast.Pat, src uint16, kind string) {
	if kind == "" || kind == "var" {
		fc.bindPatternResolved(pat, src, kind != "")
		return
	}
	fc.bindPattern(pat, src, true)
}

// bindNameForOfHead is bindPatternForOfHead for a simple-identifier head (`for (x of …)`,
// `for (var x of …)`, `for (let x of …)`). The lexical kinds initialize their own fresh iteration
// binding, but an assignment or `var` head is a ResolveBinding + PutValue against the RUNNING
// environment (ForIn/OfBodyEvaluation steps 6.e/6.g.iii) — so inside a `with` it must write to the
// with object, exactly as the pattern head already does. The reference is created AFTER the value, per
// those steps' order.
func (fc *funcCompiler) bindNameForOfHead(name string, src uint16, kind string) {
	if (kind == "" || kind == "var") && len(fc.withScopes) > 0 {
		fc.withLeafStore(name, fc.withLeafRef(name), src, kind != "")
		return
	}
	fc.storeLeaf(name, src, kind != "")
}

func (fc *funcCompiler) bindPatternResolved(pat ast.Pat, src uint16, decl bool) {
	saved := fc.patResolveLeaves
	fc.patResolveLeaves = true
	fc.bindPattern(pat, src, decl)
	fc.patResolveLeaves = saved
}

func (fc *funcCompiler) bindPattern(pat ast.Pat, src uint16, decl bool) {
	switch p := pat.(type) {
	case *ast.IdentPat:
		fc.storeLeaf(p.Name, src, decl)

	case *ast.MemberPat:
		// Assignment-destructuring leaf: target.member = src (the member is evaluated, not bound).
		mark := fc.top
		ref := fc.evalAssignTargetRef(p)
		fc.storeAssignTargetRef(ref, src)
		fc.popTo(mark)

	case *ast.SuperMemberPat:
		// Assignment-destructuring leaf `[super.p] = …`: the [[Set]] starts at the home object's
		// prototype with `this` as the receiver, so an inherited setter fires — the same reference
		// `super.p = v` builds.
		mark := fc.top
		ref := fc.evalMemberTargetRef(p)
		fc.storeAssignTargetRef(ref, src)
		fc.popTo(mark)

	case *ast.PrivateMemberPat:
		// Private-field assignment leaf: obj.#x = src (PrivateFieldSet). A private accessor writes
		// through its setter (OpSetPrivateMethod); a private data field stores to its own slot.
		mark := fc.top
		_, method := fc.c.privKey(p.Name)
		setOp := bytecode.OpSetPrivate
		if method {
			setOp = bytecode.OpSetPrivateMethod
		}
		robj := fc.compileExpr(p.Obj)
		kr := fc.pushTemp()
		fc.loadPrivKey(kr, p.Name)
		fc.e.Emit(setOp, robj, kr, src)
		fc.popTo(mark)

	case *ast.ObjectPat:
		patMark := fc.top
		restore := fc.markPoint(p.Pos)
		fc.e.Emit(bytecode.OpCheckCoercible, src, 0, 0) // RequireObjectCoercible: `{} = null` must throw
		restore()
		hasRest := p.Rest != "" || p.RestPat != nil
		var restReg, exclBase uint16
		if hasRest {
			// { a, ...r }: RestBindingInitialization runs CopyDataProperties(r, src, excludedNames) AFTER
			// the listed properties are bound, and CopyDataProperties tests the exclusion BEFORE it does
			// [[GetOwnProperty]]/[[Get]] on a key. Copying everything first and deleting the listed keys
			// after is observably different three ways: an excluded key's GETTER
			// ran a second time on ANY object, a Proxy source saw getOwnPropertyDescriptor for keys it
			// must not, and the rest copy happened before the bindings instead of after.
			// Each listed key is stashed in a contiguous register as it is evaluated (so a computed key is
			// evaluated ONCE, not re-evaluated for a delete), then handed to OpSpread as an array.
			exclBase = fc.top
			for range p.Props {
				fc.pushTemp()
			}
		}
		for propIdx, prop := range p.Props {
			mark := fc.top
			// KeyedDestructuringAssignmentEvaluation order: (1) evaluate the source PropertyName; (2) when
			// the target is a plain member reference, evaluate that Reference (base + computed key —
			// ToPropertyKey is deferred to the store) BEFORE (3) reading the source value (GetV). A nested
			// pattern / identifier target has no separate reference and is bound after the read.
			var srcKeyReg uint16
			computedKey := prop.Computed
			if computedKey {
				srcKeyReg = fc.compileExpr(prop.KeyExpr)
				fc.e.Emit(bytecode.OpToPropertyKey, srcKeyReg, srcKeyReg, 0) // 1. ToPropertyKey now (before the target ref), per PropertyName evaluation
			}
			if hasRest { // record this key as excluded from the rest copy, once, in source order
				if computedKey {
					fc.e.Emit(bytecode.OpMov, exclBase+uint16(propIdx), srcKeyReg, 0)
				} else {
					fc.loadName(exclBase+uint16(propIdx), prop.Key)
				}
			}
			isMember := isMemberTargetPat(prop.Value)
			privTarget, isPriv := prop.Value.(*ast.PrivateMemberPat)
			identTarget, isIdent := prop.Value.(*ast.IdentPat)
			var ref assignTargetRef
			var privObj uint16
			var wRef *withCapturedRef
			var envRef uint16
			var envRouted bool
			switch {
			case isMember:
				ref = fc.evalMemberTargetRef(prop.Value) // 2. target reference (base + key), before GetV
			case isPriv:
				privObj = fc.compileExpr(privTarget.Obj) // 2. private target's base, before GetV
			case isIdent && fc.withLeafRouted():
				// 2. SingleNameBinding step 2 / AssignmentElement step 1: ResolveBinding for the leaf name
				// runs before GetV, so the `with` membership test is captured here, not at the store.
				wRef = fc.withLeafRef(identTarget.Name)
			case isIdent:
				envRef, envRouted = fc.envLeafRef(identTarget.Name) // same step, `with` in an enclosing function
			}
			val := fc.pushTemp()
			restoreLoad := fc.markPoint(prop.Pos)
			if idx, ok := smallIndexKey(prop.Key); ok && !computedKey {
				// `{0: a, 1: b} = pair`: an index read, which an array answers from its elements.
				k := fc.pushTemp()
				fc.e.Emit(bytecode.OpLoadSmallInt, k, idx, 0)
				fc.e.Emit(bytecode.OpGetIndex, val, src, k)
				fc.popTo(k)
			} else if computedKey {
				fc.e.Emit(bytecode.OpGetIndex, val, src, srcKeyReg) // 3. GetV(source, name)
			} else {
				fc.getNamed(val, src, prop.Key)
			}
			restoreLoad()
			fc.applyDefault(val, prop.Default, patIdentName(prop.Value)) // 4. default when undefined
			switch {                                                     // 5. store / bind
			case isMember:
				fc.storeAssignTargetRef(ref, val) // PutValue: ToPropertyKey (computed) + set
			case isPriv:
				_, method := fc.c.privKey(privTarget.Name)
				setOp := bytecode.OpSetPrivate
				if method {
					setOp = bytecode.OpSetPrivateMethod
				}
				kr := fc.pushTemp()
				fc.loadPrivKey(kr, privTarget.Name)
				fc.e.Emit(setOp, privObj, kr, val)
			case wRef != nil:
				fc.withLeafStore(identTarget.Name, wRef, val, decl) // PutValue through the captured reference
			case envRouted:
				fc.storeEnvRef(envRef, identTarget.Name, val) // PutValue through the captured reference
			case isIdent:
				fc.storeLeafLast(identTarget.Name, val, decl, true) // val is dead after the store
			default:
				fc.bindPattern(prop.Value, val, decl)
			}
			fc.popTo(mark)
		}
		if hasRest {
			// CopyDataProperties(rest, src, excludedNames) — now, after the bindings, with the listed keys
			// excluded before any [[GetOwnProperty]] or [[Get]] touches them.
			var wRestRef *withCapturedRef
			var envRestRef uint16
			var envRestRouted bool
			if p.Rest != "" && fc.withLeafRouted() {
				wRestRef = fc.withLeafRef(p.Rest) // RestBindingInitialization step 1, before the copy
			} else if p.Rest != "" {
				envRestRef, envRestRouted = fc.envLeafRef(p.Rest)
			}
			excl := fc.pushTemp()
			fc.e.Emit(bytecode.OpNewArray, excl, exclBase, uint16(len(p.Props)))
			restReg = fc.pushTemp()
			fc.e.Emit(bytecode.OpNewObject, restReg, 0, 0)
			fc.e.Emit(bytecode.OpSpread, restReg, src, excl+1) // C != 0 ⇒ R[C-1] holds the excluded keys
			switch {
			case p.RestPat != nil: // `{...o.x}`: store the rest object to the member target
				fc.bindPattern(p.RestPat, restReg, decl)
			case wRestRef != nil:
				fc.withLeafStore(p.Rest, wRestRef, restReg, decl)
			case envRestRouted:
				fc.storeEnvRef(envRestRef, p.Rest, restReg)
			default:
				fc.storeLeaf(p.Rest, restReg, decl)
			}
		}
		fc.popTo(patMark)

	case *ast.ArrayPat:
		// The iterator protocol (any iterable, not array-only): GetIterator(src), then one OpIterStep
		// per element (which advances the iterator and tracks exhaustion in `done` — an exhausted
		// iterator yields undefined). Elisions step without binding. A rest drains the remainder; with
		// no rest, an unexhausted iterator is closed (non-abrupt IteratorClose). `iter` and `done` stay
		// live below the per-element temps for the whole pattern.
		jFastOver := -1
		if fc.arrayPatFastOK(p, decl) {
			jFastOver = fc.bindArrayPatFast(p, src, decl) // the guard's false edge falls into the desugar below
		}
		mark := fc.top
		iter := fc.pushTemp()
		// C=2: GetIterator caches [[NextMethod]] into iter+1 (7.4.2 step 5 reads iter.next ONCE, and
		// every step below calls THAT function). MUST be iter+1 — OpIterStep / OpIterToArray read it
		// from the iterator register's neighbour, exactly like OpIterNext's for-of pair.
		fc.pushTemp()
		site := p.Site
		if site == 0 {
			site = p.Pos
		}
		restore := fc.markPoint(site)
		fc.e.Emit(bytecode.OpGetIterator, iter, src, 2) // throws TypeError if src is not iterable (incl. null/undefined)
		restore()
		done := fc.pushTemp()
		fc.e.Emit(bytecode.OpLoadUndef, done, 0, 0) // done starts falsy (undefined); OpIterStep sets it to a bool

		// IteratorClose on an abrupt completion DURING element binding (a default expression or a
		// member/nested target that throws — or, in a generator/async frame, yields then is resumed
		// with return/throw): the spec closes the iterator (if not done) before propagating. A
		// finally-style handler over the binding loop runs that close. Skipped for plain `[a, b]`,
		// where no element binding can abort (a next() throw already sets done=true, so the trailing
		// close skips the dead iterator).
		// A `with`-routed leaf can also abort mid-binding: OpWithHas runs the object's `has` trap and its
		// @@unscopables getter, OpWithSet its `set` trap — any of which can throw with the iterator live.
		closeAbrupt := arrayPatMayAbort(p) || fc.withLeafRouted() || fc.arrayPatLeafMayThrow(p, decl)
		var kindReg uint16
		var pushH int
		if closeAbrupt {
			kindReg = fc.pushTemp()
			fc.pushTemp()                                            // completion value (kindReg+1), written by the runtime on interception
			pushH = fc.e.Emit(bytecode.OpPushHandler, 0, kindReg, 1) // A patched to Lclose
		}

		for _, el := range p.Elems {
			elMark := fc.top
			// A member-expression assignment target evaluates its reference (object + computed key)
			// BEFORE the iterator is stepped (spec AssignmentElement order: a side-effecting key like
			// `o[f()]` runs first, so `f()` throwing means next() was never called). Held across the step.
			if isMemberTargetPat(el.Pat) {
				ref := fc.evalMemberTargetRef(el.Pat)
				val := fc.pushTemp()
				fc.markPos(fc.e.Len(), el.Pos)
				fc.e.Emit(bytecode.OpIterStep, val, iter, done)
				fc.applyDefault(val, el.Default, "")
				fc.storeAssignTargetRef(ref, val)
				fc.popTo(elMark)
				continue
			}
			// An identifier target inside a `with` likewise resolves its binding BEFORE the step
			// (SingleNameBinding step 2 / AssignmentElement step 1).
			identTarget, isIdent := el.Pat.(*ast.IdentPat)
			var wRef *withCapturedRef
			var envRef uint16
			var envRouted bool
			if isIdent && fc.withLeafRouted() {
				wRef = fc.withLeafRef(identTarget.Name)
			} else if isIdent {
				envRef, envRouted = fc.envLeafRef(identTarget.Name) // before the step, as withLeafRef
			}
			val := fc.pushTemp()
			// V8 steps at the element and leaves the position there: what follows, the close too, fails
			// at the last element stepped.
			fc.markPos(fc.e.Len(), el.Pos)
			fc.e.Emit(bytecode.OpIterStep, val, iter, done) // val = next value (or undefined if done); updates done
			if el.Pat == nil {
				fc.popTo(elMark) // elision: the step advanced the iterator; nothing to bind
				continue
			}
			fc.applyDefault(val, el.Default, patIdentName(el.Pat))
			switch {
			case wRef != nil:
				fc.withLeafStore(identTarget.Name, wRef, val, decl)
			case envRouted:
				fc.storeEnvRef(envRef, identTarget.Name, val)
			default:
				fc.bindPattern(el.Pat, val, decl)
			}
			fc.popTo(elMark)
		}

		// The rest stays under the close handler: a member rest target (`...o[f()]`) likewise evaluates
		// its reference BEFORE draining, so a throw there closes the not-yet-exhausted iterator.
		if p.Rest != "" || p.RestPat != nil {
			restMark := fc.top
			if isMemberTargetPat(p.RestPat) {
				ref := fc.evalMemberTargetRef(p.RestPat)
				restReg := fc.pushTemp()
				fc.e.Emit(bytecode.OpIterToArray, restReg, iter, done)
				fc.storeAssignTargetRef(ref, restReg)
			} else {
				var wRestRef *withCapturedRef
				var envRestRef uint16
				var envRestRouted bool
				if p.Rest != "" && fc.withLeafRouted() {
					wRestRef = fc.withLeafRef(p.Rest) // BindingRestElement step 1, before the drain
				} else if p.Rest != "" {
					envRestRef, envRestRouted = fc.envLeafRef(p.Rest)
				}
				restReg := fc.pushTemp()
				fc.e.Emit(bytecode.OpIterToArray, restReg, iter, done) // r = a fresh array of the remaining values
				switch {
				case p.RestPat != nil:
					fc.bindPattern(p.RestPat, restReg, decl)
				case wRestRef != nil:
					fc.withLeafStore(p.Rest, wRestRef, restReg, decl)
				case envRestRouted:
					fc.storeEnvRef(envRestRef, p.Rest, restReg)
				default:
					fc.storeLeaf(p.Rest, restReg, decl)
				}
			}
			fc.popTo(restMark)
		}

		if closeAbrupt {
			fc.e.Emit(bytecode.OpPopHandler, 0, 0, 0) // binding completed normally — the close below is not abrupt
		}
		if p.Rest == "" && p.RestPat == nil {
			fc.e.Emit(bytecode.OpIterClose, iter, done, 0) // no rest: close the iterator if the pattern didn't exhaust it
		}
		if closeAbrupt {
			jEnd := fc.e.Emit(bytecode.OpJump, 0, 0, 0)
			fc.e.PatchTarget(pushH, fc.here()) // Lclose — a throw/return unwound through the binding loop
			fc.emitCloseAndReraise(iter, done, kindReg, false, 0xFFFF)
			fc.e.PatchTarget(jEnd, fc.here())
		}
		fc.popTo(mark)
		if jFastOver >= 0 {
			fc.e.PatchTarget(jFastOver, fc.here())
		}

	default:
		fc.c.bail("unsupported destructuring pattern")
	}
}

// smallIndexKey reports whether property name k is the canonical form of an array index that
// OpLoadSmallInt holds.
func smallIndexKey(k string) (uint16, bool) {
	n, err := strconv.Atoi(k)
	if err != nil || n < 0 || n > math.MaxInt16 || strconv.Itoa(n) != k {
		return 0, false
	}
	return uint16(n), true
}

// arrayPatFastOK reports whether an array pattern can bind through bindArrayPatFast: one or more plain,
// default-free identifier or elided elements, no rest, and no leaf whose store can throw or runs through
// an environment lookup -- so no user code can run between two steps except a hole's inherited getter,
// which is next()'s own [[Get]] and needs no close if it throws. Such a pattern holds no yield or await,
// so a generator or async body takes it too: nothing can suspend the frame with the elided iterator live.
func (fc *funcCompiler) arrayPatFastOK(p *ast.ArrayPat, decl bool) bool {
	if len(p.Elems) == 0 || p.Rest != "" || p.RestPat != nil || len(fc.withScopes) > 0 ||
		arrayPatMayAbort(p) || fc.arrayPatLeafMayThrow(p, decl) {
		return false
	}
	for _, el := range p.Elems {
		if name := patIdentName(el.Pat); el.Pat != nil && (name == "" || fc.envRoutedStore(name)) {
			return false
		}
	}
	return true
}

// bindArrayPatFast is the for-of fast path's move applied to a destructuring pattern. Under the same entry
// guard (OpForOfFastGuard: src is a genuine Array, its iteration protocol is pristine, no `return` is
// reachable from its iterator) each step is %ArrayIteratorPrototype%.next's own work, inline: a live
// length read, then src[k] with full [[Get]] (a hole reads through the prototype), with `done` sticky
// once the length is passed. No iterator is allocated and nothing is called. An unexhausted iterator
// still owes IteratorClose: OpForOfFastClose does it, a no-op unless a `return` became reachable since
// the guard (a hole's getter could define one). Returns the jump over the slow desugar that follows,
// which the guard's false edge enters.
func (fc *funcCompiler) bindArrayPatFast(p *ast.ArrayPat, src uint16, decl bool) int {
	mark := fc.top
	g := fc.pushTemp()
	fc.e.Emit(bytecode.OpForOfFastGuard, g, src, 0)
	jSlow := fc.e.Emit(bytecode.OpJumpIfFalse, 0, g, 0)
	fc.popTo(mark)
	done := fc.pushTemp()
	fc.e.Emit(bytecode.OpLoadSmallInt, done, 0, 0)
	k := fc.pushTemp()
	for i, el := range p.Elems {
		elMark := fc.top
		val := fc.pushTemp()
		fc.e.Emit(bytecode.OpLoadUndef, val, 0, 0)
		jDone := -1
		if i > 0 {
			jDone = fc.e.Emit(bytecode.OpJumpIfTrue, 0, done, 0) // exhausted: undefined, no length read
		}
		fc.e.Emit(bytecode.OpLoadSmallInt, k, uint16(i), 0)
		n := fc.pushTemp()
		var jExh int
		restoreEl := fc.markPoint(el.Pos)
		fc.inlineRunAt(uint32(el.Pos), bytecode.NoArrayMethod, false, bytecode.InlineArrayIterNext, func() {
			fc.e.Emit(bytecode.OpGetProp, n, src, fc.c.propNameConst("length"))
			jExh = fc.e.Emit(bytecode.OpJumpIfNotLt, 0, k, n)
			fc.e.Emit(bytecode.OpGetIndex, val, src, k)
		})
		restoreEl()
		jBind := fc.e.Emit(bytecode.OpJump, 0, 0, 0)
		fc.e.PatchTarget(jExh, fc.here())
		fc.e.Emit(bytecode.OpLoadSmallInt, done, 1, 0)
		fc.e.PatchTarget(jBind, fc.here())
		if jDone >= 0 {
			fc.e.PatchTarget(jDone, fc.here())
		}
		if el.Pat != nil {
			fc.bindPattern(el.Pat, val, decl)
		}
		fc.popTo(elMark)
	}
	jEnd := fc.e.Emit(bytecode.OpJumpIfTrue, 0, done, 0)
	fc.e.Emit(bytecode.OpLoadSmallInt, k, uint16(len(p.Elems)-1), 0) // the close resumes at k+1 = len(p.Elems)
	fc.e.Emit(bytecode.OpForOfFastClose, src, k, 0)
	fc.e.PatchTarget(jEnd, fc.here())
	fc.popTo(mark)
	jOver := fc.e.Emit(bytecode.OpJump, 0, 0, 0)
	fc.e.PatchTarget(jSlow, fc.here())
	return jOver
}

// arrayPatLeafMayThrow reports whether storing one of p's plain identifier leaves can throw, which
// arrayPatMayAbort's AST view cannot see -- and then the iterator is still open and owes an IteratorClose:
// a global leaf (a setter, a non-writable property, a strict-mode unresolvable name), or an assignment to a
// const or to a lexical binding that may still be in its dead zone. A local var/let being declared can't.
func (fc *funcCompiler) arrayPatLeafMayThrow(p *ast.ArrayPat, decl bool) bool {
	mayThrow := func(name string) bool {
		if name == "" {
			return false
		}
		// A declaration leaf is InitializeBinding: storeLeaf takes it out of paramTDZ before storing, so
		// only an ASSIGNMENT to a parameter still in its dead zone can throw here.
		if !decl && (fc.paramTDZ[name] || fc.isConstBinding(name) || fc.resolvesToImmutableSelf(name)) {
			return true
		}
		ref := fc.resolveVar(name)
		if fc.envRole == bytecode.EnvResolved && ref.kind != varLocal && ref.kind != varBoxed {
			return true // resolved through the environment chain at run time
		}
		switch ref.kind {
		case varLocal:
			return !decl && fc.lexical[name] && fc.inTDZ(ref.idx)
		case varBoxed, varUpval:
			return !decl && fc.bindingIsLexical(name)
		}
		return true // a global
	}
	for _, el := range p.Elems {
		if mayThrow(patIdentName(el.Pat)) {
			return true
		}
	}
	return mayThrow(p.Rest)
}

// arrayPatMayAbort reports whether binding an array pattern can complete abruptly (so the iterator
// needs an IteratorClose on a throw/return): a default expression (it runs arbitrary code), a non-plain
// element target (a member setter, or a nested pattern, which can throw or re-enter the iterator
// protocol), or a member rest target (`...o[f()]`, whose reference is evaluated before draining). Plain
// `[a, b]` / `[a, ...r]` cannot — their only abrupt is a next() throw, after which the iterator is done.
func arrayPatMayAbort(p *ast.ArrayPat) bool {
	if isMemberTargetPat(p.RestPat) {
		return true
	}
	for _, el := range p.Elems {
		if el.Default != nil {
			return true
		}
		if el.Pat != nil {
			if _, ok := el.Pat.(*ast.IdentPat); !ok {
				return true
			}
		}
	}
	return false
}

// assignTargetRef is a pre-evaluated member assignment target (`o.k` / `o[e]` / `super.k` /
// `super[e]`): the base register and the key (a computed key register, or a static name constant).
// Evaluating the reference up front — separate from the store — lets array destructuring follow spec
// order (evaluate the target before consuming the iterator). storeAssignTargetRef performs the [[Set]].
type assignTargetRef struct {
	obj      uint16
	computed bool
	keyReg   uint16
	keyConst uint16
	// super marks a SuperProperty target: obj holds the super base (the home object's prototype)
	// and keyReg the already-coerced key, so the store goes through OpSuperSetB with `this` as the
	// receiver. compileSuperRef always materializes the key in a register, computed or not.
	super bool
	pos   ast.Pos // a SuperProperty target's property, where its store reports
}

// isMemberTargetPat reports whether pat is a member-shaped ASSIGNMENT leaf — an ordinary member
// (`o.k`) or a SuperProperty (`super.k`). Both have their Reference evaluated before the source value
// is read and both store through storeAssignTargetRef instead of binding a name.
func isMemberTargetPat(pat ast.Pat) bool {
	switch pat.(type) {
	case *ast.MemberPat, *ast.SuperMemberPat:
		return true
	}
	return false
}

// evalMemberTargetRef pre-evaluates the Reference of a member-shaped assignment leaf (see
// isMemberTargetPat). It leaves the reference's registers live, so the caller must popTo its own mark
// only after the matching storeAssignTargetRef.
func (fc *funcCompiler) evalMemberTargetRef(pat ast.Pat) assignTargetRef {
	switch p := pat.(type) {
	case *ast.MemberPat:
		return fc.evalAssignTargetRef(p)
	case *ast.SuperMemberPat:
		// MakeSuperPropertyReference: the GetThisBinding / super-base capture and the key coercion
		// all happen here, exactly as for `super.k op= v` — so a throwing key or a null super base
		// aborts before the source value is read. V8 evaluates the target at its property, where a
		// `this` in its dead zone throws.
		restore := fc.markPoint(p.Pos)
		rkey, rbase := fc.compileSuperRef(p.Computed, p.Key, p.KeyExpr)
		restore()
		return assignTargetRef{obj: rbase, keyReg: rkey, super: true, pos: p.Pos}
	}
	fc.c.bail("member destructuring target %T", pat)
	return assignTargetRef{}
}

func (fc *funcCompiler) evalAssignTargetRef(mp *ast.MemberPat) assignTargetRef {
	m := mp.Member
	if m.Optional {
		fc.c.bail("optional member in destructuring target")
	}
	obj := fc.compileExpr(m.Obj)
	if m.Computed {
		return assignTargetRef{obj: obj, computed: true, keyReg: fc.compileExpr(m.KeyExpr)}
	}
	if fc.c.keyedName(m.Key) {
		return assignTargetRef{obj: obj, computed: true, keyReg: fc.namedKey(m.Key)}
	}
	return assignTargetRef{obj: obj, keyConst: fc.c.propNameConst(m.Key)}
}

func (fc *funcCompiler) storeAssignTargetRef(r assignTargetRef, val uint16) {
	switch {
	case r.super:
		restore := fc.markPoint(r.pos)
		fc.e.Emit(bytecode.OpSuperSetB, r.obj, r.keyReg, val)
		restore()
	case r.computed:
		fc.e.Emit(bytecode.OpSetIndex, r.obj, r.keyReg, val)
	default:
		fc.e.Emit(bytecode.OpSetProp, r.obj, r.keyConst, val)
	}
}

// storeLeaf binds the value in src to a leaf name: a declared local moves into its slot, otherwise
// it writes a global (a declared script var, or a sloppy implicit global in an assignment). Shared
// by declaration and assignment destructuring — declaration names are pre-hoisted, so resolve finds
// their slots just like an assignment finds an existing local.
func (fc *funcCompiler) storeLeaf(name string, src uint16, decl bool) {
	fc.storeLeafLast(name, src, decl, false)
}

// storeLeafLast is storeLeaf; last says nothing reads src after the store (emitStoreVarLast).
func (fc *funcCompiler) storeLeafLast(name string, src uint16, decl, last bool) {
	if !decl {
		fc.emitWriteTDZCheck(name)
	}
	if !decl && fc.isConstBinding(name) { // assignment to a const binding is a TypeError (src already evaluated)
		fc.emitThrowConstAssign()
		return
	}
	if decl {
		// A declaration leaf is InitializeBinding, not SetMutableBinding: it is what ENDS the binding's
		// dead zone, so it must not be caught by emitStoreVar's dead-zone check. Dropping the name first
		// both disarms that check and makes the leaf live for the rest of the pattern — `[a, b = a]`
		// binds `a` then reads it, while `{a = a}` still throws (the default is evaluated first).
		// A no-op outside parameter entry: paramTDZ is nil there.
		delete(fc.paramTDZ, name)
	}
	stored := false // local / captured-local box / upvalue
	if last {
		stored = fc.emitStoreVarLast(name, src)
	} else {
		stored = fc.emitStoreVar(name, src)
	}
	if stored {
		return
	}
	mode := uint16(1) // C=1: user/assignment write (strict-checked; TDZ-checked for a script-level lexical)
	if decl {
		mode = fc.declStoreMode(name) // a declaration's own initialization (no TDZ check — it leaves the dead zone)
	}
	fc.emitGlobalStore(name, src, mode)
}

// declStoreMode is the OpSetGlobal/OpSetGlobalLex C operand for a declaration's own initialization of
// the global binding name. A let/const/class initializer is InitializeBinding: C=0, which also ends
// the dead zone (emitGlobalStore promotes a const's to C=2, non-writable). A `var` initializer is
// PutValue against the binding the hoist already created — VariableDeclaration evaluation, a for-in/of
// `var` head (ForIn/OfBodyEvaluation) and a var pattern (BindingInitialization with an undefined
// environment) all assign — so C=1, which honours what the property is: `var NaN = 5` and
// `var undefined = 1` leave the non-writable value alone (a TypeError in strict code), a setter on
// the global object runs, and `var Array = 5` keeps Array's attributes. C=0 (define) is only right
// for a function declaration's binding (CreateGlobalFunctionBinding).
func (fc *funcCompiler) declStoreMode(name string) uint16 {
	if fc.isGlobalLexical(name) {
		return 0
	}
	return 1
}

// applyDefault implements a destructuring/parameter default: if R[target] is undefined, overwrite it
// with def. Emits `if (target !== undefined) skip; target = def`. A nil def is a no-op. Scratch is
// allocated at the current top and released, so target may be any slot (a freshly-pushed destructuring
// temp, or a low parameter slot) — the stack is restored to where it started.
func (fc *funcCompiler) applyDefault(target uint16, def ast.Expr, name string) {
	if def == nil {
		return
	}
	mark := fc.top
	// target is a plain register for a destructuring temp, but a parameter binding captured by a
	// closure in an earlier default is already BOXED here (compileFunc pre-boxes those), so both the
	// test and the store go through the box-aware slot helpers — a raw OpMov would write past the box
	// and leave the closure and the body looking at different values.
	cur := target
	if fc.captured[target] {
		cur = fc.pushTemp()
		fc.emitLoadSlot(cur, target)
	}
	u := fc.pushTemp()
	fc.e.Emit(bytecode.OpLoadUndef, u, 0, 0)
	eq := fc.pushTemp()
	fc.e.Emit(bytecode.OpStrictEq, eq, cur, u) // target === undefined ?
	jSkip := fc.e.Emit(bytecode.OpJumpIfFalse, 0, eq, 0)
	fc.popTo(mark) // not-undefined arm keeps target; reuse the scratch slots for the default
	rd := fc.compileNamedExpr(def, name)
	fc.emitStoreSlot(target, rd)
	fc.popTo(mark)
	fc.e.PatchTarget(jSkip, fc.here())
}

// compileLogical compiles a short-circuit operator (&& || ??). It evaluates the left
// operand into a register, then a conditional jump that — when taken — KEEPS the left
// value (short-circuit) and skips the right; otherwise the right operand is compiled
// into the SAME register. The result therefore lands in one register on both paths,
// which is what the lowering's per-register type merge relies on to form a clean
// diamond. jumpOp is the test that keeps the left: JUMPIFFALSE for &&, JUMPIFTRUE for
// ||, JUMPIFNOTNULLISH for ??.
func (fc *funcCompiler) compileLogical(jumpOp bytecode.Op, left, right ast.Expr) uint16 {
	ra := fc.compileExpr(left)
	j := fc.e.Emit(jumpOp, 0, ra, 0) // placeholder target; B = condition register
	fc.popTo(ra)                     // the right operand reuses ra → single result register
	rb := fc.compileExpr(right)
	if rb != ra {
		fc.c.bail("short-circuit operand register mismatch")
	}
	fc.e.PatchTarget(j, fc.here())
	return ra
}

// compileFuncLit materializes a function expression, compiling its body under `name` (the .name).
// For an anonymous function the caller passes the inferred binding name (Named Evaluation); for a
// named function expression `name` is its own name.
func (fc *funcCompiler) compileFuncLit(n *ast.FuncLit, name string) uint16 {
	if fc.spliceFuncs[n] {
		// The direct-call closure splice marked this FuncLit: it must be inlined at its call sites, never
		// compiled into a closure. Reaching here means the mark and the splice disagree — a compiler bug.
		panic("compiler: marked splice FuncLit reached compileFuncLit — it must be spliced, never compiled")
	}
	fc.c.nextIsArrow = n.IsArrow        // consumed by compileFunc → fc.isArrow (lexical `this`)
	fc.c.nextEnvRole = fc.c.envRoles[n] // direct-eval Environment Record role (EnvNone if absent)
	fc.c.nextSource = n.Source          // [[SourceText]] for Function.prototype.toString
	fc.c.nextEntry = n.StartPos         // V8's start_position
	if n.IsMethod {                     // object-method shorthand `{ m(){} }` has no own .prototype (caller sets it for accessors)
		fc.c.nextNoPrototype = true
		fc.c.nextSuperPropOK = true // a concise method has a [[HomeObject]] → super.x is legal (incl. in a direct eval)
	}
	if n.Name != "" && !n.IsArrow {
		fc.c.nextSelfName = n.Name // a named function expression binds its own name inside its body
	}
	var idx int
	switch {
	case n.IsAsync && n.IsGenerator:
		idx = fc.c.compileAsyncGen(name, n.Params, n.Rest, n.Body)
	case n.IsAsync:
		idx = fc.c.compileAsync(name, n.Params, n.Rest, n.Body)
	case n.IsGenerator:
		idx = fc.c.compileGenerator(name, n.Params, n.Rest, n.Body)
	default:
		idx = fc.c.compileFunc(name, n.Params, n.Rest, n.Body)
		if fc.c.litProto == nil {
			fc.c.litProto = map[*ast.FuncLit]int{}
		}
		fc.c.litProto[n] = idx
	}
	r := fc.pushTemp()
	fc.emitMakeFunc(r, idx)
	if n.IsArrow && usesSuperLexical(n.Body) {
		// super is lexical: stamp the arrow's [[HomeObject]] = the enclosing method's, so super.x in the
		// arrow (or a deeper arrow that copies from this one) resolves against the right home.
		fc.e.Emit(bytecode.OpInheritHome, r, 0, 0)
	}
	return r
}

// compileSuperRef emits the whole of a `super.k` / `super[e]` REFERENCE — the shape a compound
// assignment or an update expression needs, where one Reference Record serves both GetValue and
// PutValue. It leaves the coerced property key in rkey and the reference's [[Base]] in rbase ==
// rkey+1, with rkey the lowest temp so the caller can collapse its result onto it.
//
// The emission order is the SuperProperty evaluation's, exactly: GetThisBinding (step 2 — a derived
// constructor's `this` in its TDZ throws BEFORE the key expression runs), Evaluation of Expression
// (step 3), then MakeSuperPropertyReference's GetSuperBase, and only then the ToPropertyKey that
// GetValue/PutValue owe (step 3.c). That last ordering is the point: a key whose toString re-points
// the home object's prototype cannot change the base this reference already captured.
func (fc *funcCompiler) compileSuperRef(computed bool, key string, keyExpr ast.Expr) (rkey, rbase uint16) {
	if !computed {
		// A static name is already a property key, so there is no coercion to order against.
		fc.superThisFirst()
		rkey = fc.pushTemp()
		fc.loadName(rkey, key)
		rbase = fc.pushTemp()
		fc.e.Emit(bytecode.OpSuperBase, rbase, 0, 0)
		return rkey, rbase
	}
	fc.popTo(fc.superThis()) // GetThisBinding, before the key expression
	rkey = fc.compileExpr(keyExpr)
	rbase = fc.pushTemp()
	fc.e.Emit(bytecode.OpSuperBase, rbase, 0, 0)
	// GetValue step 3.a — ToObject(V.[[Base]]) — precedes the key coercion of step 3.c, so a null
	// super base (`extends null`, or a home object whose prototype was set to null) is a TypeError
	// thrown WITHOUT the key's toString ever running. Same two ops, same order, as
	// CompoundMemberAssign's OpCheckCoercible + OpToPropertyKey on an ordinary base.
	fc.emitCoercibleKey(rbase, rkey)
	fc.e.Emit(bytecode.OpToPropertyKey, rkey, rkey, 0)
	return rkey, rbase
}

// compileNamedExpr compiles e, applying Named Evaluation: if e is an ANONYMOUS function/arrow/class
// expression and name != "", the function's .name is the binding name. Otherwise it's a plain
// compileExpr (a named function/class keeps its own name; any other expression ignores the hint).
func (fc *funcCompiler) compileNamedExpr(e ast.Expr, name string) uint16 {
	if name != "" {
		switch n := e.(type) {
		case *ast.FuncLit:
			if n.Name == "" {
				return fc.compileFuncLit(n, name)
			}
		case *ast.ClassExpr:
			if n.Name == "" {
				return fc.compileClass(n, name)
			}
		}
	}
	return fc.compileExpr(e)
}

// isAnonFnDef reports whether e is an anonymous function definition (spec IsAnonymousFunctionDefinition):
// an unnamed function/arrow/method/generator/async expression or an unnamed class expression. Such a
// value receives a Named-Evaluation .name from its binding/property key; anything else (a named one, or
// any other expression like `(0, function(){})`) keeps its own name.
func isAnonFnDef(e ast.Expr) bool {
	switch n := e.(type) {
	case *ast.FuncLit:
		return n.Name == ""
	case *ast.ClassExpr:
		return n.Name == ""
	}
	return false
}

// exprLayoutCheck, when non-nil, is called after every compileExpr with the node, the temp cursor on
// entry, the register returned, and the cursor on exit. It is nil in production; the compiler's own
// TestCompileExprLayout installs it to assert compileExpr's register-layout contract over a corpus of
// shapes. That contract is not cosmetic: every consecutive-register WINDOW builder (call/new/super
// arguments, array-literal elements, OpConcatTemplate substitutions) compiles its children in a loop
// and then names the window by its BASE register, ignoring each child's returned register — so a
// child that lands anywhere but the cursor it started at silently shifts the whole window.
var exprLayoutCheck func(e ast.Expr, entryTop, result, exitTop uint16)

// compileExpr emits code for e and returns the register holding its value. It consumes exactly one
// temp slot: the result lands in the register that was the temp cursor on entry, and it leaves
// exactly one live temporary on top of the stack (the returned register), i.e. result == top-on-entry
// and top == result+1. Callers that compile a RUN of expressions into consecutive registers depend on
// both halves — see exprLayoutCheck.
func (fc *funcCompiler) compileExpr(e ast.Expr) uint16 {
	if c, ok := e.(*ast.CallExpr); ok && c.TargetError != "" {
		return fc.compileCallTarget(c)
	}
	pos, call := exprPos(e)
	if pos != 0 {
		return fc.compileExprAt(e, pos, call)
	}
	if exprLayoutCheck == nil {
		return fc.compileExprNode(e)
	}
	entry := fc.top
	r := fc.compileExprNode(e)
	exprLayoutCheck(e, entry, r, fc.top)
	return r
}

// compileExprAt is compileExpr for an expression that carries a source position, recording it in the
// function's position table (markPos) on the instruction that does the work, which is what a frame
// suspended IN this expression reports: the last call-shaped instruction for a call (its arguments,
// compiled in between, have their own marks), else the last instruction emitted. As in V8, an operand
// instruction with no position of its own reports the one before it. Emission itself is untouched.
// An inlined call's body keeps its own marks, which its frame in a stack trace reports (inlineRun): an
// end mark that would cover them is left out.
func (fc *funcCompiler) compileExprAt(e ast.Expr, pos ast.Pos, call bool) uint16 {
	start := fc.e.Len()
	entry := fc.top
	savedCall, runs := fc.callPos, len(fc.inlineRuns)
	if call {
		fc.callPos = uint32(pos)
	}
	r := fc.compileExprNode(e)
	fc.callPos = savedCall
	if exprLayoutCheck != nil {
		exprLayoutCheck(e, entry, r, fc.top)
	}
	end := fc.e.Len()
	if end == start {
		return r
	}
	at := end - 1
	if call {
		code := fc.e.Code()
		for ip := end - 1; ip >= start; ip-- {
			if isCallShaped(bytecode.Op(code[ip*bytecode.InstrSize])) {
				at = ip
				break
			}
		}
	}
	for _, run := range fc.inlineRuns[runs:] {
		if run.Spliced && at < int(run.End) {
			return r
		}
	}
	fc.markPos(at, pos)
	return r
}

// exprPos is the source position an expression records in the position table, and whether it is a
// call (see compileExprAt); 0 for the expressions that carry none.
func exprPos(e ast.Expr) (ast.Pos, bool) {
	switch n := e.(type) {
	case *ast.CallExpr:
		return n.Pos, true
	case *ast.NewExpr:
		return n.Pos, true
	case *ast.SuperCallExpr:
		return n.Pos, true
	case *ast.TaggedTemplateExpr:
		return n.Pos, true
	case *ast.MemberExpr:
		return n.Pos, false
	}
	return 0, false
}

// isCallShaped reports whether op transfers control to other code a frame can then be suspended in
// (a call, a construct, a super call, a direct eval, or a fold that may run a callback or make the
// call it stands for, compileNsMethod1's and compileNsMethod2's among them).
func isCallShaped(op bytecode.Op) bool {
	switch op {
	case bytecode.OpCall, bytecode.OpCallSpread, bytecode.OpConstruct, bytecode.OpConstructSpread,
		bytecode.OpSuperCall, bytecode.OpSuperCallSpread, bytecode.OpSuperCallT,
		bytecode.OpDirectEval, bytecode.OpDirectEvalSpread,
		bytecode.OpStrCall, bytecode.OpStrCallLen, bytecode.OpNumCall, bytecode.OpMapReduce, bytecode.OpBuiltinFold,
		bytecode.OpRegExpLitTest, bytecode.OpRegExpLitExec, bytecode.OpRegExpLitSplit,
		bytecode.OpArrayPush, bytecode.OpStrCharCodeAt,
		bytecode.OpMathFloor, bytecode.OpMathCeil, bytecode.OpMathTrunc, bytecode.OpMathAbs, bytecode.OpMathSqrt,
		bytecode.OpMathRound, bytecode.OpMathMax, bytecode.OpMathMin,
		bytecode.OpIsArray, bytecode.OpIsInteger, bytecode.OpIsFinite, bytecode.OpIsNaN:
		return true
	}
	return false
}

// stmtPos is the source position a statement records at its first instruction; 0 for the statements
// that carry none (their own sub-statements and expressions mark themselves).
func stmtPos(s ast.Stmt) ast.Pos {
	switch n := s.(type) {
	case *ast.ExprStmt:
		return n.Pos
	case *ast.ReturnStmt:
		return n.Pos
	case *ast.ThrowStmt:
		return n.Pos
	case *ast.IfStmt:
		return n.Pos
	case *ast.WhileStmt:
		return n.Pos
	case *ast.DoWhileStmt:
		return n.Pos
	case *ast.ForStmt:
		return n.Pos
	case *ast.ForOfStmt:
		return n.Pos
	case *ast.ForInStmt:
		return n.Pos
	case *ast.SwitchStmt:
		return n.Pos
	case *ast.BreakStmt:
		return n.Pos
	case *ast.ContinueStmt:
		return n.Pos
	}
	return 0
}

// statementPos is V8's SetStatementPosition: the next instruction emitted takes pos, whatever it is,
// and the expression positions set before it does are dropped (expressionPos).
func (fc *funcCompiler) statementPos(pos ast.Pos) {
	if pos > 0 {
		fc.markPos(fc.e.Len(), pos) // Len, not here(): here() bails on a size no jump needs yet
		fc.stmtAt = fc.e.Len() + 1
	}
}

// markPos records in the position table that the instructions from ip on were compiled from source
// position pos, until the next mark. Marks arrive in emission order except compileExprAt's end mark,
// which may land before marks its operands left past it; those described instructions that never got
// emitted, or ones after the mark's own, and are dropped so the table stays ascending. A later mark at
// the same ip wins (the innermost construct starting there), and a mark repeating the position before
// it adds nothing. The table is a side table: nothing here touches the emitted code.
func (fc *funcCompiler) markPos(ip int, pos ast.Pos) {
	if pos <= 0 {
		return
	}
	if fc.pendPos != 0 && fc.pendAt <= ip {
		fc.takePending(ip)
	}
	fc.putPos(ip, pos)
}

// rows is an empty table a finished function left (encodeRows), or nil.
func (c *compiler) rows() []bytecode.PosEntry {
	n := len(c.rowsFree)
	if n == 0 {
		return nil
	}
	t := c.rowsFree[n-1]
	c.rowsFree = c.rowsFree[:n-1]
	return t
}

// encodeRows encodes a finished function's position or hole table and keeps the table for the next
// function to fill.
func (c *compiler) encodeRows(t []bytecode.PosEntry) []byte {
	b := bytecode.EncodePositions(t)
	if cap(t) > 0 {
		c.rowsFree = append(c.rowsFree, t[:0])
	}
	return b
}

// underWith reports whether the code compiling now is in a `with` statement's body, in this function
// or one it is nested in.
func (fc *funcCompiler) underWith() bool {
	for f := fc; f != nil; f = f.parent {
		if len(f.withScopes) > 0 {
			return true
		}
	}
	return false
}

// noteEval records the position of the source check of the direct eval just emitted: V8's
// ResolvePossiblyDirectEval, a call before the eval's own (FuncRare.EvalPositions). Being a call, it
// takes a pending expression position, unless an instruction before it does; else it has the
// position of the instructions before it.
func (fc *funcCompiler) noteEval() {
	ip := fc.e.Len() - 1
	pos := uint32(fc.pendPos)
	if pos == 0 || fc.pendAt > ip {
		pos = 0
		for i := len(fc.positions) - 1; i >= 0; i-- {
			if int(fc.positions[i].IP) <= ip {
				pos = fc.positions[i].Pos
				break
			}
		}
	}
	if pos == 0 {
		return
	}
	if cap(fc.evals) == 0 {
		fc.evals = fc.c.rows()
	}
	fc.evals = append(fc.evals, bytecode.PosEntry{IP: uint32(ip), Pos: pos})
}

// putPos is markPos without the pending position.
func (fc *funcCompiler) putPos(ip int, pos ast.Pos) {
	t := fc.positions
	if cap(t) == 0 {
		t = fc.c.rows()
	}
	for len(t) > 0 && int(t[len(t)-1].IP) > ip {
		t = t[:len(t)-1]
	}
	switch n := len(t); {
	case n > 0 && int(t[n-1].IP) == ip:
		t[n-1].Pos = uint32(pos)
	case n > 0 && t[n-1].Pos == uint32(pos):
	default:
		t = append(t, bytecode.PosEntry{IP: uint32(ip), Pos: uint32(pos)})
	}
	fc.positions = t
}

// expressionPos is V8's SetExpressionPosition: pos goes to the next instruction that can have an effect
// (one not in effectFree), unless another position comes first. Loads and moves do not take it, so a
// conversion with no position of its own (a template's ToString, a compound assignment's operation)
// reports its operand's, and a pending position nothing takes is dropped. A statement's position, which
// the first instruction after it takes whatever it is, wins over the expression positions set before
// that: they are dropped.
func (fc *funcCompiler) expressionPos(pos ast.Pos) {
	if pos <= 0 || fc.stmtAt == fc.e.Len()+1 {
		return
	}
	if fc.pendPos != 0 {
		fc.takePending(fc.e.Len())
	}
	fc.pendPos, fc.pendAt = pos, fc.e.Len()
}

// readPos is expressionPos for a variable read. V8 emits a load for every read, which takes a pending
// statement position, so the positions after it count even where the read here emits nothing.
func (fc *funcCompiler) readPos(pos ast.Pos) {
	fc.expressionPos(pos)
	fc.stmtTaken()
}

// stmtTaken is where V8 emits an instruction (a load) that this compiler folds into another: it takes
// a pending statement position all the same.
func (fc *funcCompiler) stmtTaken() {
	fc.stmtAt = 0
}

// takePending gives the pending position to the first instruction in [pendAt, end) that can have an
// effect, if any, and clears it.
func (fc *funcCompiler) takePending(end int) {
	pos := fc.pendPos
	fc.pendPos = 0
	code := fc.e.Code()
	for ip := fc.pendAt; ip < end; ip++ {
		if !fc.effectFree(ip, bytecode.Op(code[ip*bytecode.InstrSize])) {
			fc.putPos(ip, pos)
			return
		}
	}
}

// literalPos is the position V8 gives a function or class literal (its FunctionLiteral or ClassLiteral
// position): where its source text starts, a method's at its name. 0 for anything else.
func (fc *funcCompiler) literalPos(e ast.Expr) ast.Pos {
	var src string
	switch n := e.(type) {
	case *ast.FuncLit:
		src = n.Source
	case *ast.ClassExpr:
		src = n.Source
	default:
		return 0
	}
	if off, ok := ast.TextOffset(fc.c.art.Source, src); ok {
		return ast.Pos(off + 1)
	}
	return 0
}

// propValuePos gives an object literal's property value its position, as V8 does: each value from the
// first computed key or spread on (dynamic), and before that each data value not in the literal's
// boilerplate (compileTimeValue). `__proto__: null` has none.
func (fc *funcCompiler) propValuePos(p ast.Property, dynamic bool) {
	if p.ProtoSetter {
		if _, ok := p.Value.(*ast.NullLit); ok {
			return
		}
	} else if !dynamic && (p.Kind != "" || compileTimeValue(p.Value)) {
		return
	}
	pos := fc.literalPos(p.Value)
	if pos == 0 {
		pos = p.ValuePos
	}
	fc.expressionPos(pos)
}

// compileTimeValue reports whether V8 builds e into an object literal's boilerplate instead of
// computing it (Expression::IsCompileTimeValue): a literal, or an array or object literal of them only.
func compileTimeValue(e ast.Expr) bool {
	switch n := e.(type) {
	case *ast.ArrayLit:
		for _, el := range n.Elems {
			if el != nil && !compileTimeValue(el) {
				return false
			}
		}
		return true
	case *ast.ObjectLit:
		for _, p := range n.Props {
			if _, null := p.Value.(*ast.NullLit); p.ProtoSetter && null {
				continue
			}
			if p.ProtoSetter || p.Computed || p.Spread || p.Kind != "" || !compileTimeValue(p.Value) {
				return false
			}
		}
		return true
	}
	return v8Literal(e)
}

// v8Literal reports whether V8's parser makes e a Literal: a number, string, boolean, null or BigInt,
// with the unary operators it folds (! of a literal; + - ~ of a number).
func v8Literal(e ast.Expr) bool {
	switch n := e.(type) {
	case *ast.NumberLit, *ast.StringLit, *ast.BoolLit, *ast.NullLit, *ast.BigIntLit:
		return true
	case *ast.UnaryExpr:
		switch n.Op {
		case "!":
			return v8Literal(n.X)
		case "+", "-", "~":
			return v8NumberLiteral(n.X)
		}
	}
	return false
}

// smiFirstOperand reports a commutative operation whose left operand is a Smi literal and right one is
// not, which V8 compiles as the right operand's evaluation and an operation taking the literal as an
// immediate (BinaryOperation::IsSmiLiteralOperation): the right operand runs first.
func smiFirstOperand(n *ast.BinaryExpr) bool {
	switch n.Op {
	case "*", "&", "|", "^":
		return v8SmiLiteral(n.Left) && !v8SmiLiteral(n.Right)
	}
	return false
}

// v8SmiLiteral reports whether V8's parser makes e a Smi literal: a number literal, with the unary
// operators it folds, whose value is a 32-bit integer and not -0.
func v8SmiLiteral(e ast.Expr) bool {
	if !v8NumberLiteral(e) {
		return false
	}
	v, ok := foldNumber(e, nil)
	return ok && v == math.Trunc(v) && v >= math.MinInt32 && v <= math.MaxInt32 && (v != 0 || !math.Signbit(v))
}

func v8NumberLiteral(e ast.Expr) bool {
	switch n := e.(type) {
	case *ast.NumberLit:
		return true
	case *ast.UnaryExpr:
		return (n.Op == "+" || n.Op == "-" || n.Op == "~") && v8NumberLiteral(n.X)
	}
	return false
}

// spreadArgPos is where a call's spread argument sp is iterated, as in V8: in the call, at callPos,
// when sp is the only spread and the last argument (CallWithSpread); else at sp's own position, as V8
// builds an array of the arguments.
func spreadArgPos(args []ast.Expr, sp *ast.SpreadExpr, callPos ast.Pos) ast.Pos {
	if trailingOnlySpread(args) {
		return callPos
	}
	return sp.Pos
}

// flushPending gives a pending position its instruction at the end of the function's code.
func (fc *funcCompiler) flushPending() {
	if fc.pendPos != 0 {
		fc.takePending(fc.e.Len())
	}
}

// effectFree reports the instructions V8's counterparts of which take no expression position
// (Bytecodes::IsWithoutExternalSideEffects): constant and register loads, moves and plain branches. A
// load that checks for the hole is V8's load followed by a ThrowReferenceErrorIfHole or
// ThrowSuperNotCalledIfHole, which does take one: a box or upvalue read noteHole named, and `this` in a
// derived constructor.
func (fc *funcCompiler) effectFree(ip int, op bytecode.Op) bool {
	switch op {
	case bytecode.OpGetBox, bytecode.OpGetUpval:
		return !fc.holeAt(ip)
	case bytecode.OpLoadThis:
		return !fc.superCallOK
	case bytecode.OpNop, bytecode.OpLoadConst, bytecode.OpLoadWideConst, bytecode.OpLoadUndef, bytecode.OpLoadHole,
		bytecode.OpLoadSmallInt, bytecode.OpLoadTDZ, bytecode.OpMov, bytecode.OpLoadNewTarget,
		bytecode.OpLoadFuncObj, bytecode.OpLoadUpvalBox, bytecode.OpLoadUpvals, bytecode.OpLoadClosureCtx,
		bytecode.OpCopyCtx, bytecode.OpCtxParent, bytecode.OpGetCtx, bytecode.OpBoxLocal, bytecode.OpBoxLocals,
		bytecode.OpNullishTest, bytecode.OpJump, bytecode.OpJumpIfTrue, bytecode.OpJumpIfFalse,
		bytecode.OpJumpIfNotNullish:
		return true
	}
	return false
}

// commaPos is V8's SetExpressionAsStatementPosition for operand i of a comma sequence, which every
// operand after the first gets: code in it with no position of its own, an import() among it,
// reports the operand's.
func (fc *funcCompiler) commaPos(n *ast.SeqExpr, i int) {
	if i > 0 && i < len(n.OperandPos) {
		fc.statementPos(n.OperandPos[i])
	}
}

// markPoint gives the next instruction emitted the source position pos, the place a TypeError it
// throws points to, and returns what puts the position before it back for the instructions after.
func (fc *funcCompiler) markPoint(pos ast.Pos) func() {
	if pos <= 0 {
		return func() {}
	}
	var prev ast.Pos
	if n := len(fc.positions); n > 0 {
		prev = ast.Pos(fc.positions[n-1].Pos)
	}
	fc.markPos(fc.e.Len(), pos)
	return func() { fc.markPos(fc.e.Len(), prev) }
}

// emitCoercibleKey is RequireObjectCoercible(base) for a member reference whose key is coerced once
// for both a read and a write (`o[k] += v`, `o[k]++`, `super[k] op= v`): a null or undefined base
// throws what reading base[key] throws, naming a primitive key, before the key's toString can run.
func (fc *funcCompiler) emitCoercibleKey(base, key uint16) {
	j := fc.e.Emit(bytecode.OpJumpIfNotNullish, 0, base, 0)
	t := fc.pushTemp()
	fc.e.Emit(bytecode.OpGetIndex, t, base, key)
	fc.popTo(t)
	fc.e.PatchTarget(j, fc.here())
}

// compileExprNode is compileExpr's body; compileExpr wraps it with the layout contract check.
func (fc *funcCompiler) compileExprNode(e ast.Expr) uint16 {
	switch n := e.(type) {
	case *ast.NumberLit:
		r := fc.pushTemp()
		fc.emitLoadNumber(r, n.Value)
		return r

	case *ast.StringLit:
		// The bytes live in the string pool; a StringConst placeholder in Constants
		// carries the pool index until the loader materializes a heap string. UTF-16
		// code units are stored as WTF-8 here (lone surrogates preserved); JS code-unit
		// semantics layer on later.
		r := fc.pushTemp()
		si := fc.c.stringIndex(wtf8.Encode(n.Value))
		fc.loadConst(r, value.StringConst(uint32(si)))
		return r

	case *ast.BigIntLit:
		// A BigInt literal (123n): its decimal string lives in the BigInts pool; a BigIntConst
		// placeholder in Constants carries the index until the loader materializes a TagBigInt cell.
		r := fc.pushTemp()
		idx := fc.c.bigIntIndex(n.Value)
		fc.loadConst(r, value.BigIntConst(idx))
		return r

	case *ast.RegExpLit:
		// A regex literal /pat/flags → OpNewRegExp with the pattern and flags as string constants. The
		// VM compiles/looks-up the matcher and builds a FRESH RegExp object each evaluation (lastIndex is
		// per-object mutable state), so this can't be a shared const like string/bigint literals.
		r := fc.pushTemp()
		pat := fc.c.constIndex(value.StringConst(uint32(fc.c.stringIndex(n.Pattern))))
		flags := fc.c.constIndex(value.StringConst(uint32(fc.c.stringIndex(n.Flags))))
		fc.e.Emit(bytecode.OpNewRegExp, r, pat, flags)
		return r

	case *ast.TaggedTemplateExpr:
		// tag`a${x}b` → tag(strings, x, …) where `strings` is the frozen template object (the cooked
		// parts array with a frozen `.raw` array of the raw parts). The frame is [this, tag, strings,
		// exprs…]. OpTemplateObject builds it from a per-site Templates entry and the realm caches it,
		// so every evaluation of this site hands the tag the SAME frozen object (GetTemplateObject).
		base := fc.top
		if m, ok := n.Tag.(*ast.MemberExpr); ok && !m.Computed && !m.Optional {
			this := fc.compileExpr(m.Obj) // tag's receiver → base (this)
			tag := fc.pushTemp()          // base+1
			fc.getNamed(tag, this, m.Key)
		} else {
			this := fc.pushTemp() // base — a bare tag is called with this = undefined
			fc.e.Emit(bytecode.OpLoadUndef, this, 0, 0)
			fc.compileExpr(n.Tag) // tag → base+1
		}
		siteIdx := len(fc.c.art.Templates)
		fc.c.art.Templates = append(fc.c.art.Templates, bytecode.TemplateSite{
			Cooked:      encodeParts(n.Cooked),
			Raw:         encodeParts(n.Raw),
			CookedValid: invalidCookedMask(n.CookedValid),
		})
		strings := fc.pushTemp() // base+2 — the call's first argument
		fc.e.Emit(bytecode.OpTemplateObject, strings, uint16(siteIdx), 0)
		for _, e := range n.Exprs {
			fc.compileExpr(e) // substitution values → base+3, base+4, …
		}
		fc.e.Emit(bytecode.OpCall, base, base, uint16(1+len(n.Exprs)))
		fc.popTo(base + 1) // result in base
		return base

	case *ast.BoolLit:
		r := fc.pushTemp()
		k := value.False
		if n.Value {
			k = value.True
		}
		fc.loadConst(r, k)
		return r

	case *ast.NullLit:
		r := fc.pushTemp()
		fc.loadConst(r, value.Null)
		return r

	case *ast.Ident:
		// A read of a declared local copies its slot into a fresh temporary, so the result
		// satisfies the top==result+1 invariant and the slot is never clobbered by a
		// following operator. A name with no local binding resolves as a global at runtime
		// (the VM throws a ReferenceError if it is unbound). A global is a property of the
		// global object, so its name rides the constant pool as a StringConst exactly like a
		// property name — the constant index is the operand, and the runtime resolves it to a
		// heap-string ref (which the native global scan loads via OpStrConst).
		fc.readPos(n.Pos)
		if v, isConst := fc.constIdent[n.Name]; isConst {
			// Inside a constant-trip unroll this name denotes a literal, so emit the literal — through
			// emitLoadNumber, i.e. BYTE-FOR-BYTE what `case *ast.NumberLit` above emits. That identity
			// is the whole point (see unroll.go): the substituted read must be indistinguishable from
			// a source-level `a[0]`. A hand-rolled OpLoadConst is NOT the same instruction and is
			// wrong — the value survives as an index but reads as 0 in arithmetic.
			r := fc.pushTemp()
			fc.emitLoadNumber(r, v)
			return r
		}
		r := fc.pushTemp()
		switch {
		case fc.withRefRead != nil && fc.withRefRead.node == n:
			// The left operand a compound assignment's desugaring synthesized: GetValue through the
			// reference withAssign already created, so the whole `x op= y` resolves the name ONCE.
			fc.withRefGet(r, fc.withRefRead)
		case len(fc.withScopes) > 0:
			fc.withRead(r, n.Name) // a `with` body: check the with-object(s) before the normal binding
		default:
			fc.emitLoadVar(r, n.Name) // local / captured-local box / upvalue / global
		}
		return r

	case *ast.AssignExpr:
		// x = value: evaluate the right-hand side into a temporary and yield that
		// temporary (an assignment evaluates to the assigned value). A declared local is
		// written through MOV; an undeclared name targets a global (sloppy mode creates
		// the binding) through SETGLOBAL, its name a constant-pool StringConst (operand A)
		// like every other global/property name.
		// NamedEvaluation runs only when IsIdentifierRef of the LeftHandSideExpression is true, which a
		// PARENTHESIZED target is not — `(x) = function(){}` is a cover grammar, so the function stays
		// anonymous. The empty hint is exactly compileNamedExpr's "no naming"; the target name itself
		// (resolution, the const check, the store) is unaffected.
		return fc.compileAssign(n, false)

	case *ast.DestructureAssign:
		// [a, b] = v / ({x} = v): assign each leaf to an existing binding (or member). The whole
		// expression yields the right-hand value. bindPattern only uses temps above rv and restores
		// the stack, so rv stays live as the result.
		rv := fc.compileExpr(n.Value)
		fc.bindPatternResolved(n.Target, rv, false) // assignment to existing bindings — TDZ-checked for a lexical
		return rv

	case *ast.ObjectLit:
		// {k: v, ...}: create an empty object, then set each data property. The object
		// stays in one register; each value compiles into a temporary above it that is
		// released after its SETPROP. NEWOBJECT's B is how many properties the literal defines (0
		// with a spread, whose count is unknown), which sizes the object's cell.
		r := fc.pushTemp()
		fc.e.Emit(bytecode.OpNewObject, r, litPropCount(n.Props), 0)
		dynamic := false
		for _, p := range n.Props {
			mark := fc.top
			dynamic = dynamic || p.Computed || p.Spread
			switch {
			case p.ProtoSetter:
				// `__proto__: value` (the colon DATA form): set the object's [[Prototype]] directly — an
				// Object value sets it, null sets it to null, any other value is ignored — WITHOUT creating
				// a property and WITHOUT going through %Object.prototype%'s __proto__ setter (which may be
				// poisoned/deleted). Not Named-Evaluated (it is not a property definition).
				fc.propValuePos(p, dynamic)
				rv := fc.compileExpr(p.Value)
				fc.e.Emit(bytecode.OpSetProtoObj, r, rv, 0)
			case p.Kind == "get" || p.Kind == "set":
				// { get k() {…} } / { set k(v) {…} }: compile the accessor function, then install
				// its getter/setter half (merging with the other half if the key repeats). A computed
				// key ({ get [e]() {…} }) is evaluated once into a register and installed by the
				// dynamic-key variant (the key is ToString'd at runtime).
				if p.Computed {
					rkey := fc.compileExpr(p.KeyExpr)
					fc.e.Emit(bytecode.OpToPropertyKey, rkey, rkey, 0) // ToPropertyKey ONCE (for the name + install)
					fc.c.nextNoPrototype = true                        // a getter/setter has no own .prototype
					fc.c.nextSuperPropOK = true                        // ... and a [[HomeObject]] → super.x is legal in it
					fc.propValuePos(p, dynamic)
					rf := fc.compileExpr(p.Value)
					fc.e.Emit(bytecode.OpSetHome, rf, r, 0)               // accessor's [[HomeObject]] = the object literal (super.x)
					op, prefix := bytecode.OpDefineGetterIndex, uint16(1) // "get "
					if p.Kind == "set" {
						op, prefix = bytecode.OpDefineSetterIndex, 2 // "set "
					}
					fc.e.Emit(bytecode.OpSetFnName, rf, rkey, prefix) // accessor .name = "get [key]" / "set [key]"
					fc.e.Emit(op, r, rkey, rf)
					break
				}
				// The accessor function's .name is prefixed: "get k" / "set k" (the parser names the
				// FuncLit after the key, so override it via compileFuncLit's explicit name).
				op := bytecode.OpDefineGetter
				if p.Kind == "set" {
					op = bytecode.OpDefineSetter
				}
				var rfReg uint16
				fc.propValuePos(p, dynamic)
				if fn, ok := p.Value.(*ast.FuncLit); ok {
					fc.c.nextNoPrototype = true // a getter/setter has no own .prototype
					fc.c.nextSuperPropOK = true // ... and a [[HomeObject]] → super.x is legal in it
					rfReg = fc.compileFuncLit(fn, p.Kind+" "+p.Key)
					fc.e.Emit(bytecode.OpSetHome, rfReg, r, 0) // accessor's [[HomeObject]] = the object literal (super.x)
				} else {
					rfReg = fc.compileExpr(p.Value)
				}
				if fc.c.keyedName(p.Key) {
					op = bytecode.OpDefineGetterIndex
					if p.Kind == "set" {
						op = bytecode.OpDefineSetterIndex
					}
					fc.e.Emit(op, r, fc.namedKey(p.Key), rfReg)
					break
				}
				fc.e.Emit(op, r, fc.c.propNameConst(p.Key), rfReg)
			case p.Spread:
				// { ...src }: copy src's own properties into r at runtime.
				fc.propValuePos(p, dynamic)
				rsrc := fc.compileExpr(p.Value)
				fc.e.Emit(bytecode.OpSpread, r, rsrc, 0)
			case p.Computed:
				// { [k]: v }: the key is computed. ToPropertyKey it ONCE up front — before the value, so a
				// key with a side-effecting toString runs in the right order — and reuse it for both the
				// Named-Evaluation .name (anonymous values) and the install.
				rkey := fc.compileExpr(p.KeyExpr)
				fc.e.Emit(bytecode.OpToPropertyKey, rkey, rkey, 0)
				fc.propValuePos(p, dynamic)
				rv := fc.compileExpr(p.Value)
				if fn, ok := p.Value.(*ast.FuncLit); ok && fn.IsMethod {
					fc.e.Emit(bytecode.OpSetHome, rv, r, 0) // a concise method's [[HomeObject]] = the object literal
				}
				if isAnonFnDef(p.Value) {
					fc.e.Emit(bytecode.OpSetFnName, rv, rkey, 0) // Named Evaluation: anonymous fn/class .name = the key
				}
				// CreateDataProperty (not [[Set]]): an own data property, so a computed "__proto__" is an
				// ordinary property and never triggers %Object.prototype%'s __proto__ setter.
				fc.e.Emit(bytecode.OpDefineIndex, r, rkey, rv)
			case p.Key == "__proto__":
				// A `{__proto__}` shorthand (the colon form is ProtoSetter): an ORDINARY own data property
				// via CreateDataProperty, so it does not set the prototype.
				rkey := fc.pushTemp()
				fc.loadName(rkey, p.Key)
				fc.propValuePos(p, dynamic)
				rv := fc.compileNamedExpr(p.Value, p.Key)
				fc.e.Emit(bytecode.OpDefineIndex, r, rkey, rv)
			default:
				// { k: v } / { m(){} } / shorthand { k }: an own ENUMERABLE data property via
				// CreateDataProperty (OpDefineProp, NOT [[Set]]/OpSetProp) — PropertyDefinitionEvaluation, so
				// an inherited read-only or accessor "k" on the prototype neither blocks the definition nor
				// fires a setter. Same operands as OpSetProp; on a fresh object the native path is identical.
				fc.propValuePos(p, dynamic)
				rv, ok := fc.forwardableSlot(p.Value) // a plain local value is read in place
				if !ok {
					rv = fc.compileNamedExpr(p.Value, p.Key) // { m: function(){} } → m.name === "m"
				}
				if fn, ok := p.Value.(*ast.FuncLit); ok && fn.IsMethod {
					fc.e.Emit(bytecode.OpSetHome, rv, r, 0) // a concise method's [[HomeObject]] = the object literal (super.x)
				}
				fc.notePropFunc(p.Key, p.Value)
				fc.defineNamed(r, p.Key, rv)
			}
			fc.popTo(mark)
		}
		return r

	case *ast.ArrayLit:
		// [a, b, c]: evaluate each element into a consecutive temporary, then collect them into
		// a fresh array with NEWARRAY (base..base+n). Holes (elisions) are later.
		hasSpread := false
		for _, el := range n.Elems {
			if _, ok := el.(*ast.SpreadExpr); ok {
				hasSpread = true
			}
		}
		if hasSpread || len(n.Elems) > maxArrayWindow {
			// [a, ...b, c]: build incrementally into a fresh empty array — append one value
			// (OpAppendElem) or splice an array's elements (OpAppendSpread), preserving order. A long
			// literal is built so too, rather than from a window of a register per element, which would
			// size its function's frame by it.
			arr := fc.pushTemp()
			fc.e.Emit(bytecode.OpNewArray, arr, arr, 0)
			for _, el := range n.Elems {
				switch e := el.(type) {
				case nil: // an elision — a true hole (read as undefined, skipped by HasProperty/enumeration)
					rh := fc.pushTemp()
					fc.e.Emit(bytecode.OpLoadHole, rh, 0, 0)
					fc.e.Emit(bytecode.OpAppendElem, arr, rh, 0)
				case *ast.SpreadExpr:
					rsrc := fc.compileExpr(e.X)
					restore := fc.markPoint(e.Pos)
					fc.e.Emit(bytecode.OpAppendSpread, arr, rsrc, 0)
					restore()
				default:
					rel := fc.compileExpr(el)
					fc.e.Emit(bytecode.OpAppendElem, arr, rel, 0)
				}
				fc.popTo(arr + 1) // release the element temp; the array stays in arr
			}
			return arr
		}
		base := fc.top
		fc.stmtTaken() // V8 creates the literal before its elements
		for _, el := range n.Elems {
			if el == nil { // an elision — a true hole (read as undefined, skipped by HasProperty/enumeration)
				rh := fc.pushTemp()
				fc.e.Emit(bytecode.OpLoadHole, rh, 0, 0)
				continue
			}
			fc.compileExpr(el)
		}
		if len(n.Elems) > maxOperand {
			fc.c.bail("too many array elements")
		}
		if len(n.Elems) == 0 {
			fc.pushTemp() // ensure a result register for an empty array
			if r := fc.arrayReserve[n]; r > 0 {
				fc.e.Emit(bytecode.OpNewArrayRes, base, r, 0)
				fc.popTo(base + 1)
				return base
			}
		}
		fc.e.Emit(bytecode.OpNewArray, base, base, uint16(len(n.Elems)))
		fc.popTo(base + 1) // result (the array) in base; element temps reclaimed
		return base

	case *ast.OptChainExpr:
		// The boundary of an optional chain. Open a chain, compile the inner expression (its `?.` steps
		// record short-circuit jumps via optShortCircuit), then route every short-circuit to one place:
		// the chain's result register set to undefined. The result reuses the chain's register, so the
		// undefined-set and the normal value land in the same slot (top-1, the expression invariant).
		fc.optChains = append(fc.optChains, nil)
		r := fc.compileExpr(n.Expr)
		exits := fc.optChains[len(fc.optChains)-1]
		fc.optChains = fc.optChains[:len(fc.optChains)-1]
		if len(exits) == 0 {
			return r // no Optional step inside (defensive — the parser puts at least one here)
		}
		jDone := fc.e.Emit(bytecode.OpJump, 0, 0, 0) // the non-nullish path skips the undefined-set
		for _, j := range exits {
			fc.e.PatchTarget(j, fc.here())
		}
		fc.e.Emit(bytecode.OpLoadUndef, r, 0, 0)
		fc.e.PatchTarget(jDone, fc.here())
		return r

	case *ast.MemberExpr:
		// Scalar-replaced local (sralocal.go): a `p.key` / `p[i]` / `p.length` read of a marked local
		// loads its field slot with a plain register move — the object was never built. Every access that
		// reaches here was validated by the pre-pass, so a resolved slot is guaranteed for a marked name.
		if id, ok := n.Obj.(*ast.Ident); ok {
			if sr := fc.sraLocals[id.Name]; sr != nil {
				slot, ok := sr.sraReadSlot(n, fc.constIdent)
				if !ok {
					fc.c.bail("SRA read of %q: unvalidated access", id.Name)
				}
				r := fc.pushTemp()
				fc.e.Emit(bytecode.OpMov, r, slot, 0)
				return r
			}
		}
		// `(`…${x}…`).length` fold: a template literal that is the direct, non-computed operand of
		// `.length` is an anonymous temporary — used exactly once, it can never escape (never bound,
		// stored, returned, or passed), and a primitive string's `.length` is a non-configurable own
		// exotic prop (no proto shadow) = always the UTF-16 unit count. So we compute the length WITHOUT
		// materializing the concatenation: Σ(segment lengths) + Σ ToString(subᵢ).length, evaluated in
		// source order to preserve observable side-effect interleaving. (n.Obj wraps the desugared
		// `+`-chain in the TemplateConcatOp sentinel; its X is the chain compileTemplateConcat flattens.)
		if !n.Computed && !n.Optional && n.Key == "length" {
			// Length-only string local (lenlocal.go): `s.length` where s is a marked local already holds
			// the length Number (stored at the `var s = P` declaration in place of the string) — read it
			// with a plain load instead of a member access. The pre-pass proved s's ONLY references are
			// exactly these `s.length` reads, so no value read ever observes the Number.
			if id, ok := n.Obj.(*ast.Ident); ok && fc.lenOnlyLocals[id.Name] {
				r := fc.pushTemp()
				fc.emitLoadVar(r, id.Name)
				return r
			}
			// `arguments.length` in a function that references `arguments` NO OTHER WAY
			// (argumentsLengthOnly): the slot holds the argument count as a Number, put there by the
			// bind paths in place of an arguments object, so read it directly. Same shape as the
			// length-only string local above, and the reason no value read can observe the Number is
			// the same: the pre-pass proved there is no other reference.
			if id, ok := n.Obj.(*ast.Ident); ok && id.Name == "arguments" && fc.argsLenOnly &&
				fc.locals["arguments"] == fc.argumentsReg {
				r := fc.pushTemp()
				fc.emitLoadVar(r, "arguments")
				return r
			}
			if u, ok := n.Obj.(*ast.UnaryExpr); ok && u.Op == ast.TemplateConcatOp {
				return fc.compileTemplateLength(u.X)
			}
			// `(a + b).length` fold: `(a+b)` as the direct, non-computed operand of `.length` is a
			// single-use anonymous temporary that can never escape, and a primitive string's `.length`
			// is a non-configurable own exotic prop — so we compute length-of(a+b) WITHOUT building the
			// concat (undefined when the `+` is numeric). Only the OUTER `+` folds; a nested `a+b+c`'s
			// inner `+` compiles as an ordinary concat.
			if bin, ok := n.Obj.(*ast.BinaryExpr); ok && bin.Op == "+" {
				return fc.compileAddStrLength(bin)
			}
			// `String(x).length` fold: `String(x)` as the direct, non-computed operand of `.length`,
			// when `String` is a plain FREE GLOBAL (not lexically shadowed by a local/upvalue, and not
			// an eval-resolved env name), is a single-use anonymous temporary. We compute its length
			// WITHOUT building the string — but the fold is only SOUND while the runtime `String` is
			// still the intrinsic %String% and x is not a Symbol, so OpStrCallLen guards both at run
			// time and falls back to the real `String(x).length` otherwise. A spread arg or >1 arg
			// (String ignores extra args, but a spread could be empty/multi) falls through to a normal
			// call. So does a ZERO-arg call: String ( value ) step 1 is "If value is not present, let s
			// be the empty String" — `String()` is "" (length 0), NOT ToString(undefined).
			if call, ok := n.Obj.(*ast.CallExpr); ok && !call.Optional && len(call.Args) == 1 {
				if id, ok := call.Callee.(*ast.Ident); ok && id.Name == "String" &&
					fc.envRole != bytecode.EnvResolved && fc.resolveVar("String").kind == varGlobal {
					if _, spread := call.Args[0].(*ast.SpreadExpr); !spread {
						return fc.compileStrCallLength(call.Args[0], call.Pos)
					}
				}
			}
		}
		// o.k (static) or o[k] (computed). The object compiles into a temporary that the result
		// reuses (dst == obj: the VM reads the base before writing the result). For o?.k, short-circuit
		// the enclosing chain when the object is null/undefined before the access. A plain local object
		// is read in place (forwardableSlot) when the key cannot store to it, and a plain local key, the
		// operand evaluated last, always is.
		if !n.Optional && (!n.Computed || exprPureForLocals(n.KeyExpr)) {
			if s, ok := fc.forwardableSlot(n.Obj); ok {
				r := fc.pushTemp()
				if n.Computed {
					fc.e.Emit(bytecode.OpGetIndex, r, s, fc.compileBinOperand(n.KeyExpr, nil))
					fc.popTo(r + 1)
					return r
				}
				fc.getNamed(r, s, n.Key)
				return r
			}
		}
		robj := fc.compileExpr(n.Obj)
		if n.Optional {
			fc.optShortCircuit(robj)
		}
		if n.Computed {
			rkey := fc.compileBinOperand(n.KeyExpr, nil)
			fc.e.Emit(bytecode.OpGetIndex, robj, robj, rkey)
			fc.popTo(robj + 1) // drop the key; the result stays in robj
			return robj
		}
		fc.getNamed(robj, robj, n.Key)
		return robj

	case *ast.MemberAssignExpr:
		// o.k = v (static) or o[k] = v (computed). The assignment evaluates to v. The result must
		// collapse to a SINGLE temp at the entry top (the bottom): a call argument is placed by leaving
		// exactly one temp per arg at consecutive slots, so leaving the object/key temps below the
		// value would make `f(o.k = v)` pass the object, not v. (Mirrors CompoundMemberAssign.)
		//
		// Scalar-replaced local (sralocal.go): a `p.key = v` / `p[i] = v` write of a marked local stores
		// into its field slot with a plain register move — the object was never built. The assignment
		// yields v, which stays as the single result temp (no object temp is pushed).
		return fc.compileMemberAssign(n, false)

	case *ast.CompoundMemberAssign:
		// o.k OP= v (static) or o[k] OP= v (computed) — a compound or logical assignment to a
		// member target. The object (and computed key) are evaluated EXACTLY ONCE: read the
		// current member value, combine it with v, write it back. The assignment yields the
		// stored value. The object/key temps below the result are collapsed so top == result+1.
		robj := fc.compileExpr(n.Obj)
		var rkey uint16
		if n.Computed {
			rkey = fc.compileExpr(n.KeyExpr) // eval the key expression (its GetValue) before coercing it
			// Per the reference semantics, the base's null/undefined check precedes ToPropertyKey: with
			// a null base the read throws TypeError WITHOUT running the key's toString. Check coercibility
			// first, then coerce the key ONCE so the get + set below reuse it (no double toString).
			fc.emitCoercibleKey(robj, rkey)
			fc.e.Emit(bytecode.OpToPropertyKey, rkey, rkey, 0)
		}
		rcur := fc.pushTemp()
		if n.Computed {
			fc.e.Emit(bytecode.OpGetIndex, rcur, robj, rkey)
		} else {
			fc.getNamed(rcur, robj, n.Key)
		}
		store := func(src uint16) {
			fc.expressionPos(n.Pos)
			if n.Computed {
				fc.e.Emit(bytecode.OpSetIndex, robj, rkey, src)
			} else {
				fc.setNamed(robj, n.Key, src)
			}
		}
		if n.Logical {
			// o.k ||= v / &&= / ??= : short-circuit on the current value — when the operator's
			// condition holds the result is the current value and NO store happens (per spec, no
			// [[Set]] on short-circuit). Otherwise evaluate v into rcur and store it. The jump
			// mapping matches the &&/||/?? binary forms (compileExpr's BinaryExpr case).
			var jumpOp bytecode.Op
			switch n.Op {
			case "&&":
				jumpOp = bytecode.OpJumpIfFalse
			case "||":
				jumpOp = bytecode.OpJumpIfTrue
			case "??":
				jumpOp = bytecode.OpJumpIfNotNullish
			default:
				fc.c.bail("logical compound assign %q", n.Op)
			}
			j := fc.e.Emit(jumpOp, 0, rcur, 0) // condition holds → skip; rcur keeps the current value
			fc.popTo(rcur)                     // the new value reuses rcur → a single result register
			if rv := fc.compileExpr(n.Value); rv != rcur {
				fc.c.bail("logical compound assign operand register mismatch")
			}
			store(rcur)
			fc.e.PatchTarget(j, fc.here())
		} else {
			op, ok := binOp(n.Op)
			if !ok {
				fc.c.bail("compound assign %q", n.Op)
			}
			rv := fc.compileExpr(n.Value)
			fc.e.Emit(op, rcur, rcur, rv) // rcur = current OP v
			fc.popTo(rcur + 1)            // drop v; the result stays in rcur
			store(rcur)
		}
		fc.e.Emit(bytecode.OpMov, robj, rcur, 0) // collapse: result → the object's register
		fc.popTo(robj + 1)
		return robj

	case *ast.CallExpr:
		// Direct-call closure splice (splicelocal.go): a call to a marked splice-local inlines the FuncLit
		// body here — no closure, no call frame. The mark pass guarantees the callee is a plain-identifier,
		// non-optional, non-spread call with matching arity, so this fires before any other call handling.
		if id, ok := n.Callee.(*ast.Ident); ok && !n.Optional {
			if si := fc.spliceLocals[id.Name]; si != nil && len(fc.withScopes) == 0 {
				return fc.compileSplicedCall(n, si)
			}
		}
		// IIFE splice (splicelocal.go): a directly-invoked FuncLit `(function(){…})()` inlines its body here —
		// no closure, no call frame. The mark pass guarantees non-optional, no-spread, exact-arity; a `with` in
		// scope disables it (free-var resolution could be intercepted).
		if fn, ok := n.Callee.(*ast.FuncLit); ok && !n.Optional && len(fc.withScopes) == 0 {
			if si := fc.spliceIIFEs[fn]; si != nil {
				return fc.compileSplicedCall(n, si)
			}
		}
		// Closure splice (closuresplice.go): `f(args)` of a local whose value is, at run time, a closure
		// of a known FuncProto -- that function's body behind an OpFuncIs guard, the call otherwise.
		if id, ok := n.Callee.(*ast.Ident); ok && !n.Optional && id.Name != "eval" && !hasSpreadArg(n.Args) {
			if p := fc.closureSpliceable(id.Name); p != nil {
				return fc.compileClosureSplicedCall(n, p)
			}
		}
		// f(args) and o.k(args). The call frame is [this, fn, args...] in consecutive
		// registers from base; the result folds back into base. A member callee binds the
		// receiver as `this` (evaluated once); a plain callee binds this = undefined. An optional
		// member callee (a?.b()) short-circuits on a nullish receiver; an optional call (a?.()) on a
		// nullish callee — both inside an enclosing optional chain.
		//
		// `String(x)` fold (used as a VALUE, not as the operand of `.length` — that case is handled at the
		// MemberExpr intercept, which compiles the MemberExpr first and never reaches here for the inner
		// call, so the two never collide): when `String` is a plain FREE GLOBAL (not lexically shadowed,
		// not eval-env-resolved) and the call is non-optional with ≤1 non-spread arg, fold to ToString(x)
		// via OpStrCall — skipping the constructor call frame. OpStrCall guards at run time that `String`
		// is still %String% and x is not a Symbol, falling back to the real call otherwise. A spread / >1
		// arg falls through to the normal call — and so does a ZERO-arg call: String ( value ) step 1 is
		// "If value is not present, let s be the empty String", so `String()` is "", NOT
		// ToString(undefined).
		if !n.Optional && len(n.Args) == 1 {
			if id, ok := n.Callee.(*ast.Ident); ok && id.Name == "String" &&
				fc.envRole != bytecode.EnvResolved && fc.resolveVar("String").kind == varGlobal {
				if _, spread := n.Args[0].(*ast.SpreadExpr); !spread {
					return fc.compileStrCall(n.Args[0])
				}
			}
		}
		// `Number(x)` fold: mirrors the `String(x)` fold, but ONLY the 1-arg case — `Number()` is +0 while
		// ToNumber(undefined) is NaN, so a 0-arg call never folds. When `Number` is a plain FREE GLOBAL
		// (unshadowed, not eval-env-resolved) and the call is non-optional with exactly one non-spread arg,
		// fold to ToNumber(x) via OpNumCall. OpNumCall guards at run time that `Number` is still %Number% and
		// x is not a BigInt, falling back to the real call otherwise.
		if !n.Optional && len(n.Args) == 1 {
			if id, ok := n.Callee.(*ast.Ident); ok && id.Name == "Number" &&
				fc.envRole != bytecode.EnvResolved && fc.resolveVar("Number").kind == varGlobal {
				if _, spread := n.Args[0].(*ast.SpreadExpr); !spread {
					return fc.compileNumCall(n.Args[0])
				}
			}
		}
		// `Math.<m>(x)` fold (m ∈ {floor,ceil,trunc,abs,sqrt} — the five unary methods that map EXACTLY to
		// one IEEE SSE op): when the callee is a non-computed, non-optional `Math.<m>` with `Math` a plain
		// FREE GLOBAL (unshadowed, not eval-env-resolved) and exactly one non-spread arg, emit OpMath<M>
		// over a method-call frame. It guards at run time that the resolved method is still the intrinsic
		// and x is a Number → inline SSE, else the real call. A shadowed Math, a spread/wrong-arity call,
		// a computed/optional member, or round/max/min (NOT foldable) all fall through to a normal call.
		if !n.Optional && len(n.Args) == 1 {
			if m, ok := n.Callee.(*ast.MemberExpr); ok && !m.Computed && !m.Optional {
				if id, ok := m.Obj.(*ast.Ident); ok && id.Name == "Math" &&
					fc.envRole != bytecode.EnvResolved && fc.resolveVar("Math").kind == varGlobal {
					if mop, ok := mathUnaryOp(m.Key); ok {
						if _, spread := n.Args[0].(*ast.SpreadExpr); !spread {
							return fc.compileNsMethod1(m, n.Args[0], mop)
						}
					}
				}
			}
		}
		// `Math.max(a,b)` / `Math.min(a,b)` folds (the 2-arg Math methods that map to a spec-exact float
		// max/min): the Math shape but with EXACTLY 2 non-spread args. When `Math` is a plain FREE GLOBAL
		// (unshadowed, not eval-env-resolved) and the member is non-computed/non-optional, emit
		// OpMathMax/OpMathMin over the frame [Math, Math.max/min, a, b]. The op guards at run time that the
		// resolved method is still the intrinsic AND both args are Numbers → inline SSE, else the real call.
		// A shadowed Math, a spread, or arity != 2 (1-arg / n-arg Math.max/min) falls through to a normal call.
		if !n.Optional && len(n.Args) == 2 {
			if m, ok := n.Callee.(*ast.MemberExpr); ok && !m.Computed && !m.Optional {
				if id, ok := m.Obj.(*ast.Ident); ok && id.Name == "Math" &&
					fc.envRole != bytecode.EnvResolved && fc.resolveVar("Math").kind == varGlobal {
					if bop, ok := mathBinaryOp(m.Key); ok {
						_, s0 := n.Args[0].(*ast.SpreadExpr)
						_, s1 := n.Args[1].(*ast.SpreadExpr)
						if !s0 && !s1 {
							return fc.compileNsMethod2(m, n.Args[0], n.Args[1], bop)
						}
					}
				}
			}
		}
		// `Array.isArray(x)` / `Number.isInteger(x)` folds: exactly the Math shape — a non-computed,
		// non-optional `Namespace.method` with the namespace a plain FREE GLOBAL (unshadowed, not
		// eval-env-resolved) and one non-spread arg → OpIsArray / OpIsInteger over a method-call frame.
		// The op guards at run time that the resolved method is still the intrinsic → inline predicate,
		// else the real call. A shadowed Array/Number, a spread/wrong-arity call, or a computed/optional
		// member all fall through to a normal call.
		if !n.Optional && len(n.Args) == 1 {
			if m, ok := n.Callee.(*ast.MemberExpr); ok && !m.Computed && !m.Optional {
				if id, ok := m.Obj.(*ast.Ident); ok && fc.envRole != bytecode.EnvResolved {
					var pop bytecode.Op
					switch {
					case id.Name == "Array" && m.Key == "isArray":
						pop = bytecode.OpIsArray
					case id.Name == "Number" && m.Key == "isInteger":
						pop = bytecode.OpIsInteger
					case id.Name == "Number" && m.Key == "isFinite":
						pop = bytecode.OpIsFinite
					case id.Name == "Number" && m.Key == "isNaN":
						pop = bytecode.OpIsNaN
					}
					if pop != 0 && fc.resolveVar(id.Name).kind == varGlobal {
						if _, spread := n.Args[0].(*ast.SpreadExpr); !spread {
							return fc.compileNsMethod1(m, n.Args[0], pop)
						}
					}
				}
			}
		}
		// `arr.push(x)` fold: a non-optional, non-computed member call named `push` with EXACTLY ONE
		// non-spread arg over an ARBITRARY receiver → OpArrayPush over the ordinary method-call frame
		// [this=recv, fn=recv.push (normal inline getprop IC), x]. Unlike the namespace folds there is NO
		// static free-global check — the receiver is any expression and the op's run-time guard chain
		// (fn===%Array.prototype.push%, dense array, growth-free slot, clean proto chain, …) carries ALL
		// soundness, deopting to the real fn(x) call on any miss. A 0-arg / multi-arg / spread / computed /
		// optional push (or `push` on a non-array) all fall through to the ordinary call.
		if !n.Optional && len(n.Args) == 1 {
			if m, ok := n.Callee.(*ast.MemberExpr); ok && !m.Computed && !m.Optional && m.Key == "push" {
				if _, spread := n.Args[0].(*ast.SpreadExpr); !spread {
					return fc.compileNsMethod1(m, n.Args[0], bytecode.OpArrayPush)
				}
			}
		}
		// `s.charCodeAt(i)` fold: same shape as the `arr.push(x)` fold — a non-optional, non-computed member
		// call named `charCodeAt` with EXACTLY ONE non-spread arg over an ARBITRARY receiver → OpStrCharCodeAt
		// over the method-call frame [this=recv, fn=recv.charCodeAt (normal inline getprop IC), i]. No static
		// type check on the receiver — the op's run-time guard chain (fn===%String.prototype.charCodeAt%,
		// KindString receiver, ASCII-cached flat cell, canonical in-range index) carries ALL soundness and
		// deopts to the real fn(i) call (full hostStringCharCodeAt) on any miss. A 0-arg / multi-arg / spread /
		// computed / optional charCodeAt (or `charCodeAt` on a non-string) all fall through to the ordinary call.
		if !n.Optional && len(n.Args) == 1 {
			if m, ok := n.Callee.(*ast.MemberExpr); ok && !m.Computed && !m.Optional && m.Key == "charCodeAt" {
				if _, spread := n.Args[0].(*ast.SpreadExpr); !spread {
					return fc.compileNsMethod1(m, n.Args[0], bytecode.OpStrCharCodeAt)
				}
			}
		}
		// `a.map(f).reduce(h, init)` fusion (OpMapReduce): fold the EXACT 2-call chain to a single
		// deforestating op over the frame [a, a.map (normal inline getprop IC), f, h, init]. Both calls
		// must be non-optional; both members non-computed/non-optional; f a single non-spread arg;
		// [h, init] two non-spread args. COMPILE-TIME RESTRICTION: the op evaluates a, f, h, init up
		// front, but the spec evaluates h/init AFTER the whole map call + Get(r,"reduce"). So only fold
		// when h AND init are syntactically effect-free-AND-value-stable (a function/arrow literal or a
		// primitive literal) — else the up-front eval would reorder observably. All soundness beyond that
		// lives in the op's run-time guard chain (map/reduce intrinsic identity, dense pristine array,
		// species pristine, foldable callbacks), which deopts to the real chain on any miss.
		if r, ok := fc.tryFusedMapReduce(n); ok {
			return r // one loop, no intermediate array, behind a runtime proof (mapreducefuse.go)
		}
		if red, ok := n.Callee.(*ast.MemberExpr); ok && !n.Optional && len(n.Args) == 2 &&
			!red.Computed && !red.Optional && red.Key == "reduce" {
			if mapCall, ok := red.Obj.(*ast.CallExpr); ok && !mapCall.Optional && len(mapCall.Args) == 1 {
				if mp, ok := mapCall.Callee.(*ast.MemberExpr); ok && !mp.Computed && !mp.Optional && mp.Key == "map" {
					_, fSpread := mapCall.Args[0].(*ast.SpreadExpr)
					_, hSpread := n.Args[0].(*ast.SpreadExpr)
					_, iSpread := n.Args[1].(*ast.SpreadExpr)
					if !fSpread && !hSpread && !iSpread &&
						mapReduceStable(n.Args[0]) && mapReduceStable(n.Args[1]) &&
						!fc.mapReduceSplices(mapCall.Args[0], n.Args[0]) {
						return fc.compileMapReduce(n, mapCall)
					}
				}
			}
		}
		// `f.apply(t, arr)`: a fixed-arity call of f when the method is the intrinsic apply and arr a short
		// plain Array (compileApplyCall), the ordinary call otherwise.
		if m, ok := applyCall(n); ok {
			return fc.compileApplyCall(m, n.Args)
		}
		// `recv.forEach(cb[, t])` / `recv.reduce(cb[, init])`: an indexed loop behind OpArrayMethodGuard
		// (arraymethod.go), the ordinary call when the guard fails.
		if m, id, ok := arrayMethodCall(n); ok {
			return fc.compileArrayMethodCall(n, m, id)
		}
		// The BUILTIN FOLD TABLE (internal/bytecode/builtinfold.go): ONE clause for EVERY row, in
		// place of the per-builtin clauses above — a non-optional, non-computed member call whose
		// NAME and ARGUMENT COUNT match a row becomes OpBuiltinFold over the ordinary method-call
		// frame with the row id in C. Like the push/charCodeAt folds it makes no static check on the
		// receiver: the op's run-time guard chain (the RESOLVED method's intrinsic identity first)
		// carries all soundness and defers to the real call on any miss. LAST of the fold clauses, so
		// a method name one of the hand-written folds above already owns can never be claimed twice.
		if m, id, ok := builtinFoldSite(n); ok {
			return fc.compileBuiltinFold(m, n.Args, id)
		}
		// `/re/.test(x)` / `/re/.exec(x)`: the literal is materialized, and the call made, only when
		// the method guard cannot prove the intrinsic (regexplit.go).
		if lit, m, exec, ok := regExpLitCall(n); ok {
			return fc.compileRegExpLitCall(n, lit, m, exec)
		}
		// `x.split(/re/)`: the literal is materialized, and the call made, only when the method guard
		// cannot prove x a String whose split is the intrinsic (regexplit.go).
		if lit, m, ok := regExpLitSplit(n); ok {
			return fc.compileRegExpLitSplit(n, lit, m)
		}
		// The general inliner (inline.go): a small callee known by a static bet, its body behind an
		// identity guard, the call otherwise.
		if p := fc.inlinePlanFor(n); p != nil {
			return fc.compileInlinedCall(n, p)
		}
		hasSpread := false
		for _, arg := range n.Args {
			if _, ok := arg.(*ast.SpreadExpr); ok {
				hasSpread = true
			}
		}
		base := fc.top
		if sm, ok := n.Callee.(*ast.SuperMemberExpr); ok {
			// super.m(args) / super[e](args): this = the current `this`, fn = the method looked up from
			// the super prototype (home.[[Prototype]]).
			fc.superThis()      // base
			fn := fc.pushTemp() // base+1
			if sm.Computed {
				rk := fc.compileExpr(sm.KeyExpr) // base+2
				fc.e.Emit(bytecode.OpSuperGet, fn, rk, 1)
				fc.popTo(fn + 1) // drop the key temp; fn in base+1, args go at base+2
			} else {
				fc.superGetNamed(fn, sm.Key)
			}
		} else if pm, ok := n.Callee.(*ast.PrivateMemberExpr); ok {
			// obj.#m(args): this = obj, fn = the private method (chain-walked from obj's prototype).
			_, method := fc.c.privKey(pm.Name)
			this := fc.compileExpr(pm.Obj) // receiver → base (this)
			if pm.Optional {               // o?.#m(): a nullish receiver short-circuits the chain BEFORE the
				fc.optShortCircuit(this) // brand check — and before the arguments are evaluated
			}
			fn := fc.pushTemp() // base+1
			kr := fc.pushTemp() // base+2 (key) — popped before the args compile there
			fc.loadPrivKey(kr, pm.Name)
			op := bytecode.OpGetPrivate // a callable private field is read from its own slot
			if method {
				op = bytecode.OpGetPrivateMethod
			}
			restore := fc.markPoint(pm.ReadPos())
			fc.e.Emit(op, fn, this, kr)
			restore()
			fc.popTo(fn + 1) // drop the key temp; args compile at base+2 next
		} else if m, ok := n.Callee.(*ast.MemberExpr); ok && !m.Computed {
			this := fc.compileExpr(m.Obj) // receiver → base (this)
			if m.Optional {               // a?.b(): a nullish receiver short-circuits the chain
				fc.optShortCircuit(this)
			}
			fn := fc.pushTemp() // base+1
			fc.emitMethodGet(fn, this, m)
		} else if m, ok := n.Callee.(*ast.MemberExpr); ok && m.Computed {
			// o[k](args): this = o (evaluated once), fn = o[k]. The receiver must be bound as `this`,
			// which the plain-callee path below would drop (a real bug for `obj[sym]()` dispatch).
			this := fc.compileExpr(m.Obj) // receiver → base (this)
			if m.Optional {               // a?.[k](): a nullish receiver short-circuits the chain
				fc.optShortCircuit(this)
			}
			fn := fc.pushTemp()                   // base+1
			rkey := fc.compileExpr(m.KeyExpr)     // base+2 (temp)
			fc.emitMethodIndex(fn, this, rkey, m) // fn = receiver[key]
			fc.popTo(fn + 1)                      // release the key temp; args start at base+2
		} else if oc, ok := n.Callee.(*ast.OptChainExpr); ok && isMemberExpr(oc.Expr) {
			// (a?.b)(args) / (a?.[k])(args): a parenthesized optional chain ending in a member access is
			// still a property reference, so the call binds `this` to that last member's base — exactly
			// as `a.b()` does. The parens end the chain (the call is OUTSIDE it), so evaluate the inner
			// chain as its OWN boundary (this → base, fn → base.key); any `?.` short-circuit in it sets
			// fn = undefined, leaving a non-callable callee (the outer call then throws, or an outer
			// `?.()` short-circuits on it).
			m := oc.Expr.(*ast.MemberExpr)
			fc.optChains = append(fc.optChains, nil)
			this := fc.compileExpr(m.Obj) // receiver → base (this)
			if m.Optional {
				fc.optShortCircuit(this)
			}
			fn := fc.pushTemp() // base+1
			if m.Computed {
				rkey := fc.compileExpr(m.KeyExpr)
				fc.emitMethodIndex(fn, this, rkey, m)
				fc.popTo(fn + 1)
			} else {
				fc.emitMethodGet(fn, this, m)
			}
			exits := fc.optChains[len(fc.optChains)-1]
			fc.optChains = fc.optChains[:len(fc.optChains)-1]
			if len(exits) > 0 {
				jDone := fc.e.Emit(bytecode.OpJump, 0, 0, 0) // non-nullish path skips the undefined-set
				for _, j := range exits {
					fc.e.PatchTarget(j, fc.here())
				}
				fc.e.Emit(bytecode.OpLoadUndef, fn, 0, 0)
				fc.e.PatchTarget(jDone, fc.here())
			}
		} else if id, ok := n.Callee.(*ast.Ident); ok && len(fc.withScopes) > 0 {
			// A bare-identifier callee inside a compile-time `with` body: bind `this` to the with object
			// the name resolves through (else undefined). this → base, fn → base+1.
			this := fc.pushTemp() // base
			fc.pushTemp()         // base+1 (fn)
			fc.withReadForCall(this, id.Name)
		} else if id, ok := n.Callee.(*ast.Ident); ok && fc.envRole == bytecode.EnvResolved && fc.isEnvNameCallee(id.Name) {
			// A free-name callee in an EnvResolved unit (e.g. a function inside a `with`): resolve through
			// the env chain and bind `this` to the with object (GetThisValue), else undefined. Its read has
			// a position, as any read's, but not inside a `with`, where V8 calls through a lookup that
			// has none (a WITH_CALL).
			this := fc.pushTemp() // base
			fc.pushTemp()         // base+1 (fn) — both written by the op
			if !fc.underWith() {
				fc.readPos(id.Pos)
			}
			fc.e.Emit(bytecode.OpGetEnvNameForCall, this, fc.c.propNameConst(id.Name), 0)
		} else {
			this := fc.pushTemp() // base
			fc.e.Emit(bytecode.OpLoadUndef, this, 0, 0)
			fc.compileExpr(n.Callee) // fn → base+1
		}
		if n.Optional { // a?.(): the callee value itself (base+1) short-circuits the chain when nullish
			fc.optShortCircuit(base + 1)
		}
		isEval := false
		if id, ok := n.Callee.(*ast.Ident); ok && id.Name == "eval" && fc.directEvalOK() && !n.Optional {
			isEval = true
		}
		if hasSpread && !isEval && trailingOnlySpread(n.Args) {
			return fc.compileTrailingSpreadCall(n, base)
		}
		if hasSpread {
			// f(a, ...b, c): the arg count is dynamic, so build the argument list as a fresh array
			// at base+2 (OpAppendElem / OpAppendSpread) and dispatch through OpCallSpread, which
			// invokes R[base+1] with this=R[base] and that array's elements as arguments.
			argsArr := fc.pushTemp() // base+2
			fc.e.Emit(bytecode.OpNewArray, argsArr, argsArr, 0)
			for _, arg := range n.Args {
				if sp, ok := arg.(*ast.SpreadExpr); ok {
					rsrc := fc.compileExpr(sp.X)
					restore := fc.markPoint(spreadArgPos(n.Args, sp, n.Pos))
					fc.e.Emit(bytecode.OpAppendSpread, argsArr, rsrc, 0)
					restore()
				} else {
					ra := fc.compileExpr(arg)
					fc.e.Emit(bytecode.OpAppendElem, argsArr, ra, 0)
				}
				fc.popTo(argsArr + 1) // release the arg temp; the args array stays at base+2
			}
			// A bare `eval(...spread)` in a direct-eval context is still a DIRECT eval (the spread doesn't
			// change it): OpDirectEvalSpread runs the source (the spread array's first element) in the
			// caller's env when the callee is %eval%, else an ordinary spread call.
			spreadOp := bytecode.OpCallSpread
			if id, ok := n.Callee.(*ast.Ident); ok && id.Name == "eval" && fc.directEvalOK() && !n.Optional {
				spreadOp = bytecode.OpDirectEvalSpread
			}
			if spreadOp == bytecode.OpDirectEvalSpread {
				fc.e.Emit(spreadOp, base, base, 0)
				fc.noteEval()
			} else {
				fc.emitCallSpread(base)
			}
			fc.popTo(base + 1) // result in base; this/fn/argsArray reclaimed
			return base
		}
		for _, arg := range n.Args {
			fc.compileExpr(arg) // args → base+2, base+3, ... (each leaves one temp on top)
		}
		if len(n.Args) > maxOperand {
			fc.c.bail("too many call arguments")
		}
		// A bare `eval(...)` in an EnvResolved function is a direct eval: OpDirectEval runs the source in
		// the caller's environment when the callee is the %eval% intrinsic (and an ordinary call
		// otherwise — a shadowed `eval`). The callee was loaded via OpGetEnvName, so it resolves to the
		// real eval unless shadowed. Same register layout as OpCall; the runtime checks the identity. An
		// OPTIONAL call `eval?.(...)` is NOT direct — it routes through the optional-chain evaluation,
		// which is indirect per spec — so it stays OpCall. directEvalOK decides the rest.
		op := bytecode.OpCall
		if id, ok := n.Callee.(*ast.Ident); ok && id.Name == "eval" && fc.directEvalOK() && !n.Optional {
			op = bytecode.OpDirectEval
		}
		fc.e.Emit(op, base, base, uint16(len(n.Args)))
		if op == bytecode.OpDirectEval {
			fc.noteEval()
		}
		fc.popTo(base + 1) // result in base; this/fn/args reclaimed
		return base

	case *ast.FuncLit:
		return fc.compileFuncLit(n, n.Name)

	case *ast.ClassExpr:
		// A class expression evaluates to its constructor function value. The outer binding (if
		// any) is handled by the surrounding assignment/declaration, exactly as for a FuncLit. A
		// named class expression's inner self-binding is deferred (no closures yet).
		return fc.compileClass(n, "")

	case *ast.SuperCallExpr:
		if fc.isArrow {
			return fc.compileArrowSuperCall(n)
		}
		// super(args) in a derived constructor: invoke the super-constructor on the current `this`.
		// A spread arg builds a dynamic argument array (OpSuperCallSpread); otherwise the args sit in
		// consecutive registers (OpSuperCall). The expression evaluates to the now-bound `this`.
		hasSpread := false
		for _, arg := range n.Args {
			if _, ok := arg.(*ast.SpreadExpr); ok {
				hasSpread = true
			}
		}
		if n.Forward {
			// The arguments array, slot dst past it for the kernel's copy (emitSuperCallSpread).
			r := fc.pushTemp()
			src := fc.compileExpr(n.Args[0].(*ast.SpreadExpr).X)
			dst := fc.pushTemp()
			fc.emitSuperCallSpread(dst, src)
			fc.refreshThisBox()
			fc.e.Emit(bytecode.OpMov, r, dst, 0)
			fc.popTo(r + 1)
			return r
		}
		if hasSpread {
			arr := fc.pushTemp()
			fc.e.Emit(bytecode.OpNewArray, arr, arr, 0)
			for _, arg := range n.Args {
				if sp, ok := arg.(*ast.SpreadExpr); ok {
					rsrc := fc.compileExpr(sp.X)
					restore := fc.markPoint(spreadArgPos(n.Args, sp, n.Pos))
					fc.e.Emit(bytecode.OpAppendSpread, arr, rsrc, 0)
					restore()
				} else {
					fc.e.Emit(bytecode.OpAppendElem, arr, fc.compileExpr(arg), 0)
				}
				fc.popTo(arr + 1)
			}
			dst := fc.pushTemp()
			fc.emitSuperCallSpread(dst, arr)
			fc.refreshThisBox()
			fc.e.Emit(bytecode.OpMov, arr, dst, 0)
			fc.popTo(arr + 1)
			return arr
		}
		// The result register sits below the arguments, so the call's kernel can keep the instance there
		// while the arguments are passed.
		dst := fc.pushTemp()
		base := fc.top
		for _, arg := range n.Args {
			fc.compileExpr(arg) // args → base, base+1, ...
		}
		if len(n.Args) > maxOperand {
			fc.c.bail("too many super arguments")
		}
		fc.e.Emit(bytecode.OpSuperCall, dst, base, uint16(len(n.Args)))
		fc.refreshThisBox()
		fc.popTo(dst + 1) // the bound `this` (super()'s value) in dst
		return dst

	case *ast.NewTargetExpr:
		// new.target: the constructor `new` invoked (undefined for a plain call). It is lexical, so in an
		// arrow it resolves to the enclosing non-arrow function's boxed newTargetBinding (an upvalue); a
		// non-arrow that exposed it to nested arrows reads that boxed copy; otherwise the frame slot
		// (OpLoadNewTarget), reserving it precisely here so a function using it without super still gets it.
		r := fc.pushTemp()
		if fc.isArrow {
			if ref := fc.resolveVar(newTargetBinding); ref.kind == varUpval {
				fc.e.Emit(bytecode.OpGetUpval, r, ref.idx, 0)
				return r
			}
		} else if slot, ok := fc.locals[newTargetBinding]; ok {
			fc.e.Emit(bytecode.OpGetBox, r, slot, 0) // box-all boxed the synthetic new.target local
			return r
		}
		fc.usesNewTarget = true
		fc.e.Emit(bytecode.OpLoadNewTarget, r, 0, 0)
		return r

	case *ast.SuperMemberExpr:
		// super.x / super[e] read: look up the key from the super prototype with this = current `this`.
		r := fc.pushTemp()
		if n.Computed {
			// MakeSuperPropertyReference does GetThisBinding() BEFORE evaluating the key — a derived
			// ctor's `this` in the TDZ throws ReferenceError before `super[expr]`'s key runs.
			fc.popTo(fc.superThis())
			rk := fc.compileExpr(n.KeyExpr)
			fc.expressionPos(n.Pos)
			fc.e.Emit(bytecode.OpSuperGet, r, rk, 1)
			fc.popTo(r + 1) // drop the key temp; result stays in r
			return r
		}
		fc.superThisFirst()
		fc.expressionPos(n.Pos)
		fc.superGetNamed(r, n.Key)
		return r

	case *ast.SuperMemberAssign:
		// super.x = v / super[e] = v: an inherited setter fires with the current `this`, else v is set
		// as an own property of `this`. The expression evaluates to v.
		if n.Computed {
			// GetThisBinding() precedes the key evaluation (TDZ check before `super[expr] = v` runs).
			fc.popTo(fc.superThis())
			rk := fc.compileExpr(n.KeyExpr) // base — the key register
			rv := fc.compileExpr(n.Value)   // base+1
			fc.expressionPos(n.Pos)
			fc.e.Emit(bytecode.OpSuperSet, rk, rv, 1)
			fc.e.Emit(bytecode.OpMov, rk, rv, 0) // collapse v into a single live temp (the expression's value)
			fc.popTo(rk + 1)
			return rk
		}
		fc.superThisFirst()
		rv := fc.compileExpr(n.Value)
		fc.expressionPos(n.Pos)
		fc.superSetNamed(n.Key, rv)
		return rv

	case *ast.SuperMemberCompound:
		// super.k OP= v / super[e] OP= v. The LeftHandSideExpression is evaluated ONCE, so the
		// GetValue and the PutValue below share one captured super base and one coerced key — a
		// user toString on the key runs once and cannot re-point the base out from under the write.
		rkey, rbase := fc.compileSuperRef(n.Computed, n.Key, n.KeyExpr)
		rcur := fc.pushTemp()
		fc.e.Emit(bytecode.OpSuperGetB, rcur, rbase, rkey)
		if n.Logical {
			// super.k ||= v / &&= / ??= : short-circuit on the current value — when the operator's
			// condition holds the result is that value and NO [[Set]] happens (same shape as
			// CompoundMemberAssign).
			var jumpOp bytecode.Op
			switch n.Op {
			case "&&":
				jumpOp = bytecode.OpJumpIfFalse
			case "||":
				jumpOp = bytecode.OpJumpIfTrue
			case "??":
				jumpOp = bytecode.OpJumpIfNotNullish
			default:
				fc.c.bail("logical super compound assign %q", n.Op)
			}
			j := fc.e.Emit(jumpOp, 0, rcur, 0) // condition holds → skip; rcur keeps the current value
			fc.popTo(rcur)                     // the new value reuses rcur → a single result register
			if rv := fc.compileExpr(n.Value); rv != rcur {
				fc.c.bail("logical super compound assign operand register mismatch")
			}
			fc.expressionPos(n.Pos)
			fc.e.Emit(bytecode.OpSuperSetB, rbase, rkey, rcur)
			fc.e.PatchTarget(j, fc.here())
		} else {
			op, ok := binOp(n.Op)
			if !ok {
				fc.c.bail("super compound assign %q", n.Op)
			}
			rv := fc.compileExpr(n.Value)
			fc.e.Emit(op, rcur, rcur, rv) // rcur = current OP v
			fc.popTo(rcur + 1)            // drop v; the result stays in rcur
			fc.expressionPos(n.Pos)
			fc.e.Emit(bytecode.OpSuperSetB, rbase, rkey, rcur)
		}
		fc.e.Emit(bytecode.OpMov, rkey, rcur, 0) // collapse: result → the reference's lowest temp
		fc.popTo(rkey + 1)
		return rkey

	case *ast.SuperMemberUpdate:
		// super.k++ / --super[e]. One Reference again: read through the captured base, ToNumeric the
		// old value, write back ± 1. Prefix yields the new value, postfix the numeric old.
		var incC uint16 // OpInc direction: 0 = ++, 1 = --
		if n.Op == "--" {
			incC = 1
		}
		rkey, rbase := fc.compileSuperRef(n.Computed, n.Key, n.KeyExpr)
		rold := fc.pushTemp()
		fc.e.Emit(bytecode.OpSuperGetB, rold, rbase, rkey)
		fc.e.Emit(bytecode.OpToNumeric, rold, rold, 0) // numeric old value (postfix result; BigInt preserved)
		rnew := fc.pushTemp()
		fc.e.Emit(bytecode.OpInc, rnew, rold, incC) // new = old ± 1, typed
		fc.expressionPos(n.Pos)
		fc.e.Emit(bytecode.OpSuperSetB, rbase, rkey, rnew)
		result := rnew
		if !n.Prefix {
			result = rold // postfix yields the old value
		}
		fc.e.Emit(bytecode.OpMov, rkey, result, 0) // collapse: result → the reference's lowest temp
		fc.popTo(rkey + 1)
		return rkey

	case *ast.PrivateFieldInit:
		// Compiler-synthesized: install `this.#Name = Value` at construction (creates the element).
		rthis := fc.pushTemp()
		fc.e.Emit(bytecode.OpLoadThis, rthis, 0, 0)
		rv := fc.compileNamedExpr(n.Value, "#"+n.Name) // `#f = ()=>1` → .name "#f"
		kr := fc.pushTemp()
		fc.loadPrivKey(kr, n.Name)
		fc.e.Emit(bytecode.OpAddPrivate, rthis, kr, rv)
		fc.popTo(rthis + 1) // keep `this` as the (discarded) result; the value + key temps are reclaimed
		return rthis

	case *ast.PrivateMethodInstall:
		// Compiler-synthesized (in the field-init closure): add an instance private method/accessor onto
		// `this` during InitializeInstanceElements, reading the shared value captured at class definition.
		rthis := fc.pushTemp()
		fc.e.Emit(bytecode.OpLoadThis, rthis, 0, 0)
		kr := fc.pushTemp()
		fc.loadPrivKey(kr, n.Name)
		if n.Accessor {
			rg := fc.pushTemp() // getter
			fc.loadCaptured(rg, privMethodValLocal(n.Name, "g"))
			rs := fc.pushTemp() // setter — MUST be rg+1 (OpInstallPrivAccessor reads R[C] and R[C+1])
			fc.loadCaptured(rs, privMethodValLocal(n.Name, "s"))
			fc.e.Emit(bytecode.OpInstallPrivAccessor, rthis, kr, rg)
		} else {
			rv := fc.pushTemp()
			fc.loadCaptured(rv, privMethodValLocal(n.Name, "m"))
			fc.e.Emit(bytecode.OpAddPrivate, rthis, kr, rv)
		}
		fc.popTo(rthis + 1)
		return rthis

	case *ast.PrivateMemberExpr:
		// obj.#x read. A private method lives on the prototype (chain-walked via OpGetPrivateMethod);
		// a private field is an own slot (OpGetPrivate). Either throws a TypeError when absent.
		_, method := fc.c.privKey(n.Name)
		robj := fc.compileExpr(n.Obj)
		if n.Optional { // o?.#x: a nullish base short-circuits the enclosing chain before the brand check
			fc.optShortCircuit(robj)
		}
		kr := fc.pushTemp()
		fc.loadPrivKey(kr, n.Name)
		op := bytecode.OpGetPrivate
		if method {
			op = bytecode.OpGetPrivateMethod
		}
		restore := fc.markPoint(n.ReadPos())
		fc.e.Emit(op, robj, robj, kr)
		restore()
		fc.popTo(robj + 1) // drop the key temp; robj holds the result
		return robj

	case *ast.PrivateInExpr:
		// #x in obj: whether obj carries the private element (no throw). A method is found by chain
		// walk (it lives on the prototype); a field is an own slot.
		_, method := fc.c.privKey(n.Name)
		robj := fc.compileExpr(n.Obj)
		kr := fc.pushTemp()
		fc.loadPrivKey(kr, n.Name)
		op := bytecode.OpHasPrivate
		if method {
			op = bytecode.OpHasPrivateMethod
		}
		fc.e.Emit(op, robj, robj, kr)
		fc.popTo(robj + 1) // drop the key temp; robj holds the result
		return robj

	case *ast.YieldExpr:
		if n.Delegate {
			return fc.compileYieldStar(n) // async delegation handled inside (fc.asyncGen)
		}
		// yield e (in a generator): suspend, handing e to the driver; the expression evaluates to the
		// value the next .next(v) supplies.
		dst := fc.pushTemp() // receives the resume value
		var src uint16
		if n.Arg != nil {
			src = fc.compileExpr(n.Arg) // the yielded value → dst+1
		} else {
			src = fc.pushTemp() // `yield` with no argument yields undefined
			fc.e.Emit(bytecode.OpLoadUndef, src, 0, 0)
		}
		if fc.asyncGen { // AsyncGeneratorYield: await the operand before yielding it (so the value is final)
			awaited := fc.pushTemp()
			fc.e.Emit(bytecode.OpYield, awaited, src, 1) // C=1: await
			src = awaited
		}
		fc.e.Emit(bytecode.OpYield, dst, src, 0)
		fc.popTo(dst + 1) // drop the yielded-value temp; dst holds the resume value
		return dst

	case *ast.AwaitExpr:
		// await e (in an async function): suspend exactly like `yield e` (OpYield parks the heap
		// frame). The driver (vm.advanceAsync) wraps e in a promise and resumes here with the
		// fulfillment value; a rejection with no surrounding try rejects the async result promise.
		dst := fc.pushTemp()         // receives the awaited (fulfillment) value
		src := fc.compileExpr(n.Arg) // the awaited operand → dst+1
		restore := fc.markPoint(n.Pos)
		fc.e.Emit(bytecode.OpYield, dst, src, 1) // C=1 marks this suspend as `await` (vs `yield`)
		restore()
		fc.popTo(dst + 1)
		return dst

	case *ast.PrivateMemberAssign:
		// obj.#x = v (and compound/logical forms). Obj is evaluated once. A plain assign yields v;
		// a compound/logical reads the current value (TypeError if absent), combines, writes back.
		_, method := fc.c.privKey(n.Name)
		getOp, setOp := bytecode.OpGetPrivate, bytecode.OpSetPrivate
		if method { // a private accessor: read/write through its getter/setter, not an own slot
			getOp, setOp = bytecode.OpGetPrivateMethod, bytecode.OpSetPrivateMethod
		}
		robj := fc.compileExpr(n.Obj)
		if n.Op == "" {
			rv := fc.compileExpr(n.Value) // robj+1
			kr := fc.pushTemp()           // robj+2
			fc.loadPrivKey(kr, n.Name)
			restore := fc.markPoint(n.Pos)
			fc.e.Emit(setOp, robj, kr, rv)
			restore()
			// Collapse onto the object's register, exactly as the compound form below does: the object is
			// dead after the store, and compileExpr must consume ONE temp slot — returning rv at robj+1
			// left a dead robj underneath, which shifted every consecutive-register window (`h(o.#x = 7, 5)`
			// read the object as the first argument).
			fc.e.Emit(bytecode.OpMov, robj, rv, 0)
			fc.popTo(robj + 1)
			return robj
		}
		// The key stays live below rcur for the whole read-combine-write (a logical form's popTo(rcur)
		// must not drop it); the trailing collapse to robj reclaims it.
		key := fc.pushTemp() // robj+1
		fc.loadPrivKey(key, n.Name)
		rcur := fc.pushTemp() // robj+2
		restore := fc.markPoint(n.Pos)
		fc.e.Emit(getOp, rcur, robj, key)
		restore()
		if n.Logical {
			var jumpOp bytecode.Op
			switch n.Op {
			case "&&":
				jumpOp = bytecode.OpJumpIfFalse
			case "||":
				jumpOp = bytecode.OpJumpIfTrue
			case "??":
				jumpOp = bytecode.OpJumpIfNotNullish
			default:
				fc.c.bail("logical private compound assign %q", n.Op)
			}
			j := fc.e.Emit(jumpOp, 0, rcur, 0) // condition holds → no store, current value is the result
			fc.popTo(rcur)
			if rv := fc.compileExpr(n.Value); rv != rcur {
				fc.c.bail("logical private compound assign operand register mismatch")
			}
			fc.expressionPos(n.NamePos)
			fc.e.Emit(setOp, robj, key, rcur)
			fc.e.PatchTarget(j, fc.here())
		} else {
			op, ok := binOp(n.Op)
			if !ok {
				fc.c.bail("private compound assign %q", n.Op)
			}
			rv := fc.compileExpr(n.Value)
			fc.e.Emit(op, rcur, rcur, rv)
			fc.popTo(rcur + 1)
			fc.expressionPos(n.NamePos)
			fc.e.Emit(setOp, robj, key, rcur)
		}
		fc.e.Emit(bytecode.OpMov, robj, rcur, 0) // collapse: result → the object's register
		fc.popTo(robj + 1)
		return robj

	case *ast.ThisExpr:
		// In an arrow, `this` is lexical: resolveVar walks the arrow chain to the enclosing non-arrow's
		// boxed `this` (an upvalue). In a non-arrow that exposes its `this` to nested arrows, read that
		// boxed copy. Otherwise the frame's own `this` (OpLoadThis) — the fast path.
		r := fc.pushTemp()
		if fc.spliceThis != nil { // an inlined body (inline.go): its receiver, already bound
			fc.e.Emit(bytecode.OpMov, r, *fc.spliceThis, 0)
			return r
		}
		if fc.isArrow {
			if ref := fc.resolveVar(thisBinding); ref.kind == varUpval {
				fc.e.Emit(bytecode.OpGetUpval, r, ref.idx, 0)
				fc.thisHole()
				return r
			}
		} else if slot, ok := fc.locals[thisBinding]; ok {
			fc.e.Emit(bytecode.OpGetBox, r, slot, 0) // box-all boxed the synthetic this local
			fc.thisHole()
			return r
		}
		fc.e.Emit(bytecode.OpLoadThis, r, 0, 0)
		return r

	case *ast.PrecomputedKey:
		// A class field's computed key, evaluated once at class definition (compileClass) into a boxed
		// local this field-init / static-init closure captures. Load it directly as an upvalue/box —
		// bypassing the EnvResolved name-reroute, since the synthetic \x00-prefixed binding can never be
		// shadowed by an eval-introduced var.
		ref := fc.resolveVar(n.Local)
		r := fc.pushTemp()
		switch ref.kind {
		case varUpval:
			fc.e.Emit(bytecode.OpGetUpval, r, ref.idx, 0)
		case varBoxed:
			fc.e.Emit(bytecode.OpGetBox, r, ref.idx, 0)
		case varLocal: // computed key in a non-closure field init (e.g. base ctor inlines it)
			fc.e.Emit(bytecode.OpMov, r, ref.idx, 0)
		default:
			fc.c.bail("precomputed class field key not in scope")
		}
		return r

	case *ast.NewExpr:
		// new F(args): the runtime construct protocol (OpConstruct) handles instance creation, the
		// prototype link, a derived class's super(), and the constructor-returns-an-object override.
		// The register layout mirrors OpCall — R[base+1] is the constructor, R[base+2..] the
		// arguments — and R[base] (the dst) receives the constructed value.
		hasSpread := false
		for _, arg := range n.Args {
			if _, ok := arg.(*ast.SpreadExpr); ok {
				hasSpread = true
			}
		}
		base := fc.pushTemp()
		fc.compileExpr(n.Callee) // fn → base+1
		if hasSpread {
			// new F(a, ...b): dynamic argc → build the argument list as a fresh array at base+2 and
			// dispatch through OpConstructSpread (mirrors the OpCallSpread path for f(...args)).
			argsArr := fc.pushTemp() // base+2
			fc.e.Emit(bytecode.OpNewArray, argsArr, argsArr, 0)
			for _, arg := range n.Args {
				if sp, ok := arg.(*ast.SpreadExpr); ok {
					rsrc := fc.compileExpr(sp.X)
					restore := fc.markPoint(spreadArgPos(n.Args, sp, n.Pos))
					fc.e.Emit(bytecode.OpAppendSpread, argsArr, rsrc, 0)
					restore()
				} else {
					fc.e.Emit(bytecode.OpAppendElem, argsArr, fc.compileExpr(arg), 0)
				}
				fc.popTo(argsArr + 1) // release the arg temp; the args array stays at base+2
			}
			fc.e.Emit(bytecode.OpConstructSpread, base, base, 0)
			fc.popTo(base + 1) // result in base; fn/argsArray reclaimed
			return base
		}
		for _, arg := range n.Args {
			fc.compileExpr(arg) // args → base+2, base+3, ...
		}
		if len(n.Args) > maxOperand {
			fc.c.bail("too many constructor arguments")
		}
		// The lowered ordinary construct (compile.lowerConstructOrdinary) reads the constructor's own
		// "prototype" entry by name; the name must be in the constant pool for it to find.
		fc.c.propNameConst("prototype")
		fc.e.Emit(bytecode.OpConstruct, base, base, uint16(len(n.Args)))
		fc.popTo(base + 1) // drop fn/args; keep the constructed instance in base
		return base

	case *ast.UpdateExpr:
		// x++ / ++x / x-- / --x. Read the current value, ToNumeric it (preserving BigInt; a string
		// increments numerically rather than concatenating), then add or subtract 1 of the operand's
		// own numeric type and write it back. Prefix yields the new value, postfix the numeric old.
		var incC uint16 // OpInc direction: 0 = ++, 1 = --
		if n.Op == "--" {
			incC = 1
		}
		if n.PrivTarget != nil {
			// this.#y++ / obj.#y-- : read-modify-write a private element, evaluating the object EXACTLY
			// ONCE. Mirrors the member arm below and PrivateMemberAssign's compound form; the brand check
			// lives in the get/set ops, which throw a TypeError when the element is absent. NOT
			// expressible as `this.#y += 1`: ++ is ToNumeric, so a string-valued field increments
			// numerically instead of concatenating.
			pm := n.PrivTarget
			if pm.Optional {
				fc.c.bail("optional private member update")
			}
			_, method := fc.c.privKey(pm.Name)
			getOp, setOp := bytecode.OpGetPrivate, bytecode.OpSetPrivate
			if method { // a private accessor: read/write through its getter/setter, not an own slot
				getOp, setOp = bytecode.OpGetPrivateMethod, bytecode.OpSetPrivateMethod
			}
			robj := fc.compileExpr(pm.Obj)
			key := fc.pushTemp() // robj+1 — stays live across the whole read-modify-write
			fc.loadPrivKey(key, pm.Name)
			rold := fc.pushTemp() // robj+2
			restore := fc.markPoint(pm.DotPos)
			fc.e.Emit(getOp, rold, robj, key)
			restore()
			fc.e.Emit(bytecode.OpToNumeric, rold, rold, 0) // numeric old value (postfix result; BigInt preserved)
			rnew := fc.pushTemp()                          // robj+3
			fc.e.Emit(bytecode.OpInc, rnew, rold, incC)    // new = old ± 1, typed
			fc.expressionPos(n.Pos)
			fc.e.Emit(setOp, robj, key, rnew)
			result := rnew
			if !n.Prefix {
				result = rold // postfix yields the old value
			}
			fc.e.Emit(bytecode.OpMov, robj, result, 0) // collapse: result → the object's register
			fc.popTo(robj + 1)
			return robj
		}
		if n.Target != nil {
			// obj.x++ / a[i]-- : read-modify-write a member target, evaluating the object (and a
			// computed key) EXACTLY ONCE — the same shape as CompoundMemberAssign. The result
			// register is collapsed down to the object's register so top == result+1.
			m := n.Target
			if m.Optional {
				fc.c.bail("optional member access")
			}
			robj := fc.compileExpr(m.Obj)
			var rkey uint16
			if m.Computed {
				rkey = fc.compileExpr(m.KeyExpr)
				// GetValue mutates the Reference's [[ReferencedName]] to the coerced key, so PutValue
				// reuses it: `base[prop]++` runs prop's toString ONCE, not once per access. ToObject(base)
				// precedes that coercion, so the null-base TypeError fires before any user toString.
				// (Same two ops, same order, as CompoundMemberAssign.)
				fc.emitCoercibleKey(robj, rkey)
				fc.e.Emit(bytecode.OpToPropertyKey, rkey, rkey, 0)
			}
			rold := fc.pushTemp()
			if m.Computed {
				fc.e.Emit(bytecode.OpGetIndex, rold, robj, rkey)
			} else {
				fc.getNamed(rold, robj, m.Key)
			}
			fc.e.Emit(bytecode.OpToNumeric, rold, rold, 0) // numeric old value (postfix result; BigInt preserved)
			rnew := fc.pushTemp()
			fc.e.Emit(bytecode.OpInc, rnew, rold, incC) // new = old ± 1, typed
			fc.expressionPos(n.Pos)
			if m.Computed {
				fc.e.Emit(bytecode.OpSetIndex, robj, rkey, rnew)
			} else {
				fc.setNamed(robj, m.Key, rnew)
			}
			result := rnew
			if !n.Prefix {
				result = rold // postfix yields the old value
			}
			fc.e.Emit(bytecode.OpMov, robj, result, 0) // collapse: result → the object's register
			fc.popTo(robj + 1)
			return robj
		}
		if len(fc.withScopes) > 0 {
			// Inside `with`, ++name / name-- read-modify-write the with-object that holds `name` (the
			// bare-ident fast path below would ignore the with-object and hit the outer binding).
			return fc.withUpdate(n.Name, incC, n.Prefix)
		}
		// ++name reads and writes ONE reference: ToNumeric on the old value can run a user valueOf that
		// direct-evals a nearer `var`, and the write still belongs to the binding resolved up front.
		// Captured before the read, like the assignment case. The reference temp sits BELOW the result,
		// so the result is collapsed onto it — a caller placing this as a call argument reads the bottom
		// temp, and it must be the value, not the reference.
		base := fc.top
		envRef, envRouted := uint16(0), fc.envRoutedStore(n.Name)
		if envRouted {
			envRef = fc.captureEnvRef(n.Name)
		}
		store := func(reg uint16) {
			if fc.isConstBinding(n.Name) { // `c++` on a const is a TypeError (read + ToNumber already done)
				fc.emitThrowConstAssign()
				return
			}
			if envRouted {
				fc.storeEnvRef(envRef, n.Name, reg)
				return
			}
			if !fc.emitStoreVar(n.Name, reg) { // local / captured-local box / upvalue
				fc.emitGlobalStore(n.Name, reg, 1) // C=1 user assignment (strict-checked; lexical → TDZ-checked)
			}
		}
		yield := func(result uint16) uint16 {
			if !envRouted {
				fc.popTo(result + 1)
				return result
			}
			fc.e.Emit(bytecode.OpMov, base, result, 0) // collapse past the reference temp
			fc.popTo(base + 1)
			return base
		}
		r := fc.pushTemp()
		fc.emitLoadVar(r, n.Name)
		if n.Prefix {
			fc.e.Emit(bytecode.OpInc, r, r, incC) // r = ToNumeric(old) ± 1, typed
			store(r)
			return yield(r) // prefix yields the new value
		}
		fc.e.Emit(bytecode.OpToNumeric, r, r, 0) // numeric old (postfix result; BigInt preserved)
		newReg := fc.pushTemp()
		fc.e.Emit(bytecode.OpInc, newReg, r, incC) // new = old ± 1, typed
		store(newReg)
		return yield(r) // postfix yields the old value (dropping new)

	case *ast.UnaryExpr:
		if v, ok := foldNumber(n, fc.constIdent); ok { // constant-fold -x / +x over numeric literals
			r := fc.pushTemp()
			fc.emitLoadNumber(r, v)
			return r
		}
		if n.Op == ast.TemplateToStringOp {
			// A template-literal substitution: ToString(X) with the string hint (OpToString).
			r := fc.compileExpr(n.X)
			fc.e.Emit(bytecode.OpToString, r, r, 0)
			return r
		}
		if n.Op == ast.TemplateConcatOp {
			return fc.compileTemplateConcat(n.X)
		}
		if n.Op == "delete" {
			// `delete` removes a property; its operand is a reference, not a value, so we must
			// NOT read-evaluate it. A member target deletes that property; any other operand is
			// not a deletable reference, so `delete <expr>` evaluates it for side effects (an
			// unresolvable/non-member delete yields true). The base object (and computed key) are
			// evaluated exactly once.
			switch x := n.X.(type) {
			case *ast.MemberExpr:
				if x.Optional {
					fc.c.bail("optional member access")
				}
				robj := fc.compileExpr(x.Obj)
				if x.Computed {
					rkey := fc.compileExpr(x.KeyExpr)
					fc.e.Emit(bytecode.OpDeleteIndex, robj, robj, rkey)
					fc.popTo(robj + 1) // drop the key; the boolean result stays in robj
				} else {
					fc.deleteNamed(robj, robj, x.Key)
				}
				return robj
			case *ast.SuperMemberExpr:
				// `delete super.x` / `delete super[e]` is always a ReferenceError (a SuperReference may
				// not be deleted). Evaluating the operand still means evaluating the SuperProperty: its
				// step 2 is GetThisBinding, so a derived constructor's `this` still in its TDZ throws
				// BEFORE the computed key expression runs at step 3 — `delete super[(super(), 0)]` must
				// never reach that inner super().
				tcheck := fc.superThis()
				fc.popTo(tcheck)
				if x.Computed {
					fc.compileExpr(x.KeyExpr)
					fc.popTo(tcheck) // evaluated for its effects only; the throw below consumes no value
				}
				r := fc.pushTemp()
				fc.e.Emit(bytecode.OpThrowReferenceError, fc.c.propNameConst("Cannot delete a super property reference."), 0, 0)
				return r
			case *ast.Ident:
				// `delete x`: inside a `with`, a name found on a with-object deletes that property (the
				// fall-through there reuses emitDeleteIdent). A declared local binding is not deletable
				// (false); a free / global name gets a runtime [[Delete]] (a configurable property → true,
				// a non-configurable one / declared global var/function → false, an absent name → true); an
				// EnvResolved (direct-eval) function resolves the binding through the env chain. Do not
				// evaluate the name — reading an unbound one would throw, but deleting it must not.
				if len(fc.withScopes) > 0 {
					return fc.withDelete(x.Name)
				}
				r := fc.pushTemp()
				fc.emitDeleteIdent(r, x.Name)
				return r
			default:
				// `delete <non-reference>` (e.g. `delete f()`, `delete (a, b)`): evaluate for its
				// side effects, then yield true.
				r := fc.compileExpr(n.X)
				fc.loadConst(r, value.True)
				return r
			}
		}
		if n.Op == "typeof" {
			// `typeof <identifier>` must not throw for an undeclared name (it is "undefined"). Read the
			// operand through the typeof-safe path; other operands (typeof o.p, typeof expr) fall through.
			if id, ok := n.X.(*ast.Ident); ok {
				fc.c.internTypeNames()
				r := fc.pushTemp()
				if len(fc.withScopes) > 0 {
					fc.withReadTypeof(r, id.Name) // a `with` body: the with-object(s) first
				} else {
					fc.emitLoadVarTypeof(r, id.Name)
				}
				fc.e.Emit(bytecode.OpTypeof, r, r, 0)
				return r
			}
		}
		if t, ok := literalTruthiness(n); ok && n.Op == "!" {
			// `!0` and `!1`, a minifier's false and true, are constants, not negations at run time.
			r := fc.pushTemp()
			fc.loadConst(r, value.Bool(t))
			return r
		}
		// V8 gives + - ~ their operator's position (VisitUnaryOperation); typeof, !, void and delete none.
		opPos := ast.Pos(0)
		if n.Op == "+" || n.Op == "-" || n.Op == "~" {
			opPos = n.Pos
		}
		if op, ok := unaryOp(n.Op); ok && op != bytecode.OpTypeof {
			if s, ok := fc.forwardableSlot(n.X); ok {
				r := fc.pushTemp()
				fc.expressionPos(opPos)
				fc.e.Emit(op, r, s, 0)
				return r
			}
		}
		r := fc.compileExpr(n.X)
		if n.Op == "void" {
			// Evaluate the operand for its side effects, then yield undefined.
			fc.e.Emit(bytecode.OpLoadUndef, r, 0, 0)
			return r
		}
		op, ok := unaryOp(n.Op)
		if !ok {
			fc.c.bail("unary %q", n.Op)
		}
		if op == bytecode.OpTypeof {
			// Intern the type-name strings so a later type-specialized lowering can
			// resolve `typeof x` to a constant name; the VM path uses its own cache.
			fc.c.internTypeNames()
		}
		fc.expressionPos(opPos)
		fc.e.Emit(op, r, r, 0)
		return r

	case *ast.BinaryExpr:
		// The short-circuit operators are control flow, not value ops — they evaluate
		// the right operand conditionally, so they compile to a branch rather than a
		// binOp.
		switch n.Op {
		case "&&":
			return fc.compileLogical(bytecode.OpJumpIfFalse, n.Left, n.Right)
		case "||":
			return fc.compileLogical(bytecode.OpJumpIfTrue, n.Left, n.Right)
		case "??":
			return fc.compileLogical(bytecode.OpJumpIfNotNullish, n.Left, n.Right)
		case "===", "!==", "==", "!=":
			// `typeof x === "lit"` (and !==, ==, !=): fold to an integer KIND test — no type-name
			// string is materialized and no string compare runs (see OpTypeofIs). typeof always yields
			// a string, so loose ==/!= against a string literal is identical to strict; all four
			// operators fold (===/== → OpTypeofIs, !==/!= → its OpNot negation).
			if operand, lit, ok := typeofStringLitPair(n); ok {
				return fc.compileTypeofIs(operand, lit, n.Op == "!==" || n.Op == "!=")
			}
			// `x === null` / `x === undefined` / loose `x == null` / `x == undefined` (and negations): fold
			// to a KIND-set test (OpNullishTest) — no null/undefined operand is materialized and no equality
			// service runs. `null` is the keyword literal (always the null value); `undefined` folds only as
			// a free-global (unshadowed) reference. Strict distinguishes null from undefined; loose matches
			// both. (This also enables native lowering — null/undefined loads themselves are not lowerable.)
			strict := n.Op == "===" || n.Op == "!=="
			if operand, mask, ok := fc.nullishTestPair(n, strict); ok {
				return fc.compileNullishTest(operand, mask, n.Op == "!==" || n.Op == "!=")
			}
		}
		if v, ok := foldNumber(n, fc.constIdent); ok { // constant-fold numeric literal arithmetic (e.g. 60*60*24)
			r := fc.pushTemp()
			fc.emitLoadNumber(r, v)
			return r
		}
		if t, ok := foldCompare(n, fc.constIdent); ok {
			r := fc.pushTemp()
			fc.loadConst(r, value.Bool(t))
			return r
		}
		if s, ok := foldStringConcat(n); ok { // constant-fold string-literal `+` chains ("a"+"b" → "ab")
			r := fc.pushTemp()
			si := fc.c.stringIndex(wtf8.Encode(s))
			fc.loadConst(r, value.StringConst(uint32(si)))
			return r
		}
		op, ok := binOp(n.Op)
		if !ok {
			fc.c.bail("binary %q", n.Op)
		}
		// Operands read plain local slots in place when safe (no Mov into a temp): the left may
		// forward only when the right's evaluation cannot store a local (exprPureForLocals); the
		// right always may (nothing runs between it and the op). The result lands in the lowest
		// temp an operand pushed — or a fresh one when both forwarded — preserving top==dst+1.
		mark := fc.top
		stmt := fc.stmtAt == fc.e.Len()+1 && smiFirstOperand(n)
		ra := fc.compileBinOperand(n.Left, n.Right)
		if stmt {
			fc.stmtAt = fc.e.Len() + 1 // V8 has no literal to load: a statement position is still pending
		}
		rb := fc.compileBinOperand(n.Right, nil)
		dst := mark
		if fc.top == mark {
			dst = fc.pushTemp()
		}
		fc.expressionPos(n.Pos)
		fc.e.Emit(op, dst, ra, rb)
		fc.popTo(dst + 1) // drop any second operand temp; the result stays in dst
		return dst

	case *ast.CondExpr:
		// c ? t : e — a diamond. The then- and else-arms both write the result into one
		// register (rc, reused via popTo), so the join sees a single result register. The test
		// branches as an if's does (emitBranchUnless: fused compares, a local read in place).
		rc := fc.top
		if t, ok := literalTruthiness(n.Cond); ok {
			live, dead := n.Then, n.Else
			if !t {
				live, dead = dead, live
			}
			if skippable(dead) {
				if r := fc.compileExpr(live); r != rc {
					fc.c.bail("ternary arm register mismatch")
				}
				return rc
			}
		}
		jElse := fc.emitBranchUnless(n.Cond, rc) // cond falsy → jump to the else arm
		if rt := fc.compileExpr(n.Then); rt != rc {
			fc.c.bail("ternary then-arm register mismatch")
		}
		jEnd := fc.e.Emit(bytecode.OpJump, 0, 0, 0) // then arm done → skip the else arm
		fc.patchTargets(jElse, fc.here())           // else arm starts here
		fc.popTo(rc)
		if re := fc.compileExpr(n.Else); re != rc {
			fc.c.bail("ternary else-arm register mismatch")
		}
		fc.e.PatchTarget(jEnd, fc.here())
		return rc

	case *ast.SeqExpr:
		// a, b, c — the comma operator: evaluate each operand left to right for its side
		// effects, discard all but the last, and yield the last. Each intermediate result is
		// released with popTo so only the final result is left live on top (top == result+1).
		last := len(n.Exprs) - 1
		for i, sub := range n.Exprs[:last] {
			fc.commaPos(n, i)
			fc.compileExprDiscard(sub)
		}
		fc.commaPos(n, last)
		return fc.compileExpr(n.Exprs[last])

	case *ast.ImportCall:
		// import(specifier [, options]): evaluate the specifier, then — per spec order — the optional
		// options argument (its side effects and GetValue are observable even though it only carries import
		// attributes). OpImport(dst=spec, spec, opts) yields the module-load promise in the spec register.
		spec := fc.compileExpr(n.Arg)
		opts := fc.pushTemp()
		if n.Options != nil {
			ropt := fc.compileExpr(n.Options) // evaluate options (side effects + GetValue), in spec order
			fc.e.Emit(bytecode.OpMov, opts, ropt, 0)
			fc.popTo(opts + 1)
		} else {
			fc.e.Emit(bytecode.OpLoadUndef, opts, 0, 0)
		}
		op := bytecode.OpImport
		switch n.Phase { // EvaluateImportCall's phase argument
		case ast.PhaseSource: // import.source(...)
			op = bytecode.OpImportSource
		case ast.PhaseDefer: // import.defer(...)
			op = bytecode.OpImportDefer
		}
		fc.e.Emit(op, spec, spec, opts)
		fc.popTo(spec + 1)
		return spec

	case *ast.ImportMeta:
		// import.meta — legal only in module code (the parser rejects it in scripts). Yields the running
		// module's import-meta object (OpImportMeta materializes it lazily, the same object each time).
		if !fc.c.module {
			fc.c.bail("import.meta is only valid in a module")
		}
		dst := fc.pushTemp()
		fc.e.Emit(bytecode.OpImportMeta, dst, 0, 0)
		return dst

	default:
		fc.c.bail("expression %T", e)
		return 0 // unreachable: bail panics
	}
}

// compileAssign compiles x = value (see compileExprNode). discard says nothing reads the result, so a
// plain local may take the value straight from the instruction that produced it (emitStoreVarLast).
func (fc *funcCompiler) compileAssign(n *ast.AssignExpr, discard bool) uint16 {
	nameHint := n.Name
	if n.LHSParen {
		nameHint = ""
	}
	fc.noteMapWrite(n.Name, n.Value)
	if len(fc.withScopes) > 0 {
		// Inside `with`, resolve the target reference once — before the RHS — so a side-effecting
		// getter in the RHS can't change which binding the write hits (see withAssign).
		return fc.withAssign(n.Name, nameHint, n.Value, n.CompoundRead)
	}
	if fc.envRoutedStore(n.Name) {
		// The target resolves through the env chain, so a direct eval in the RHS can introduce a
		// NEARER binding. PutValue writes through the reference created BEFORE the RHS, so capture
		// it first (captureEnvRef). The expression must still leave top == result+1, so the value
		// is collapsed down onto the reference's slot.
		base := fc.top
		ref := fc.captureEnvRef(n.Name)
		rv := fc.compileNamedExpr(n.Value, nameHint)
		fc.storeEnvRef(ref, n.Name, rv)
		fc.e.Emit(bytecode.OpMov, base, rv, 0)
		fc.popTo(base + 1)
		return base
	}
	rv := fc.compileNamedExpr(n.Value, nameHint) // x = function(){} → x.name === "x"
	fc.expressionPos(n.Pos)
	fc.emitWriteTDZCheck(n.Name)
	if fc.isConstBinding(n.Name) {
		fc.emitThrowConstAssign() // assignment to a const binding is a TypeError (rv already evaluated)
		return rv
	}
	var stored bool // local / captured-local box / upvalue
	if discard {
		stored = fc.emitStoreVarLast(n.Name, rv)
	} else {
		stored = fc.emitStoreVar(n.Name, rv)
	}
	if !stored {
		fc.emitGlobalStore(n.Name, rv, 1) // C=1: a user assignment (strict-checked; lexical → TDZ-checked)
	}
	return rv
}

// compileMemberAssign compiles o.k = v and o[k] = v (see compileExprNode). A plain local object is
// written through in place when the key and value cannot store to it, and a plain local key or value
// when nothing evaluated after it can (forwardableSlot); discard says nothing reads the result, which
// then needs no collapse.
func (fc *funcCompiler) compileMemberAssign(n *ast.MemberAssignExpr, discard bool) uint16 {
	if id, ok := n.Obj.(*ast.Ident); ok {
		if sr := fc.sraLocals[id.Name]; sr != nil {
			slot, ok := sr.sraWriteSlot(n, fc.constIdent)
			if !ok {
				fc.c.bail("SRA write of %q: unvalidated access", id.Name)
			}
			rv := fc.compileNamedExpr(n.Value, n.NameHint)
			fc.e.Emit(bytecode.OpMov, slot, rv, 0)
			return rv
		}
	}
	base := fc.top
	robj, ok := uint16(0), false
	if exprPureForLocals(n.Value) && (!n.Computed || exprPureForLocals(n.KeyExpr)) {
		robj, ok = fc.forwardableSlot(n.Obj)
	}
	if !ok {
		robj = fc.compileExpr(n.Obj)
	}
	op, rkey := bytecode.OpSetProp, uint16(0)
	switch {
	case n.Computed:
		op, rkey = bytecode.OpSetIndex, fc.compileBinOperand(n.KeyExpr, n.Value)
		if n.Define { // a public class field is a DefineField (CreateDataPropertyOrThrow); an ordinary assignment is [[Set]]
			op = bytecode.OpDefineIndex
		}
	case n.Define: // public class field with a static name: CreateDataPropertyOrThrow via a register key
		op, rkey = bytecode.OpDefineIndex, fc.pushTemp()
		fc.loadName(rkey, n.Key)
	case fc.c.keyedName(n.Key):
		op, rkey = bytecode.OpSetIndex, fc.namedKey(n.Key)
	}
	rv, ok := fc.forwardableSlot(n.Value)
	if !ok {
		rv = fc.compileNamedExpr(n.Value, n.NameHint) // NameHint set only for a class field (else "" = no naming)
	}
	if n.Computed && n.Define && isAnonFnDef(n.Value) {
		fc.e.Emit(bytecode.OpSetFnName, rv, rkey, 0) // a computed class field's Named Evaluation: .name = the key
	}
	if !n.Computed && !n.Define {
		fc.notePropFunc(n.Key, n.Value)
		if op == bytecode.OpSetProp {
			rkey = fc.c.propNameConst(n.Key)
		}
	}
	fc.expressionPos(n.Pos)
	fc.e.Emit(op, robj, rkey, rv)
	if discard {
		fc.popTo(base)
		return base
	}
	if fc.top == base {
		fc.pushTemp()
	}
	if rv != base {
		fc.e.Emit(bytecode.OpMov, base, rv, 0) // collapse: result → the entry top
	}
	fc.popTo(base + 1)
	return base
}

// forwardableSlot returns the plain register slot of a local-identifier operand, letting an
// operator read the slot directly instead of copying it into a temporary (the top==result+1
// convention exists so a LATER operator can't clobber an operand; an operator that consumes the
// slot within the same expression needs no copy). Only an UNBOXED same-function local qualifies:
// boxed/upvalue/global reads have op-specific load semantics, a `with` scope diverts reads, and a
// parameter default in its TDZ must throw through emitLoadVar. A lexical (let/const) local
// forwards too — its dead-zone check runs against the slot in place, exactly the check the copy
// path would emit. SOUNDNESS: a plain local slot is written only by this function's statically
// visible stores (assignment/update/destructuring of that name) or a direct eval — never by calls
// or getters (anything an eval or closure can reach is boxed, not a plain slot) — so the caller
// must ensure nothing that could store runs between this read and the consuming op: the operand
// evaluated LAST is always safe, an earlier one only when the rest is exprPureForLocals.
func (fc *funcCompiler) forwardableSlot(e ast.Expr) (uint16, bool) {
	id, ok := e.(*ast.Ident)
	if !ok || len(fc.withScopes) > 0 {
		return 0, false
	}
	// A name the constant-trip unroll has substituted is NOT its slot: the slot holds the head's
	// initial value and is never incremented, because the unroll emits no increment at all. Forwarding
	// it here bypasses compileExpr's Ident case and reads that stale slot (`s=s+i` sums to 0 while `a[i]` is
	// correct). Any OTHER identifier fast path added later must consult constIdent too.
	if _, isConst := fc.constIdent[id.Name]; isConst {
		return 0, false
	}
	if fc.paramTDZ[id.Name] {
		return 0, false
	}
	slot, ok := fc.locals[id.Name]
	if !ok || fc.captured[slot] {
		return 0, false
	}
	fc.readPos(id.Pos)
	if fc.lexical[id.Name] && fc.inTDZ(slot) { // proven-initialized slots (a for-in/for-of loop var in its body) skip the redundant dead-zone check
		fc.e.Emit(bytecode.OpCheckTDZ, slot, fc.c.propNameConst(id.Name), 0)
	}
	return slot, true
}

// exprPureForLocals reports whether evaluating e can NEVER write a plain local register slot — a
// conservative whitelist (anything unrecognized is assumed impure). Calls and getters are excluded
// even though they cannot write an unboxed local, because their ARGUMENT/key subtrees are already
// rejected by the recursion and keeping the list short keeps it obviously sound; the one real
// local-writer a subtree can hide is an assignment/update/destructure or a direct eval, none of
// which appear in these forms.
func exprPureForLocals(e ast.Expr) bool {
	switch n := e.(type) {
	case *ast.NumberLit, *ast.StringLit, *ast.BigIntLit, *ast.BoolLit, *ast.NullLit, *ast.Ident, *ast.ThisExpr:
		return true
	case *ast.MemberExpr:
		return !n.Optional && exprPureForLocals(n.Obj) && (!n.Computed || exprPureForLocals(n.KeyExpr))
	case *ast.UnaryExpr:
		return n.Op != "delete" && exprPureForLocals(n.X)
	case *ast.BinaryExpr:
		return exprPureForLocals(n.Left) && exprPureForLocals(n.Right)
	case *ast.CondExpr:
		return exprPureForLocals(n.Cond) && exprPureForLocals(n.Then) && exprPureForLocals(n.Else)
	}
	return false
}

// compileBinOperand compiles one operand of a value binop, forwarding a plain local slot when
// safe (see forwardableSlot). later reports whether anything evaluates AFTER this operand and
// before the op — the forwarding hazard window.
func (fc *funcCompiler) compileBinOperand(e ast.Expr, later ast.Expr) uint16 {
	if s, ok := fc.forwardableSlot(e); ok && (later == nil || exprPureForLocals(later)) {
		return s
	}
	return fc.compileExpr(e)
}

// cmpJumpOp maps a relational or strict-equality operator to its fused compare-and-branch opcode (jump
// when the comparison is FALSE — the if-skip / loop-exit direction).
func cmpJumpOp(op string) (bytecode.Op, bool) {
	switch op {
	case "<":
		return bytecode.OpJumpIfNotLt, true
	case "<=":
		return bytecode.OpJumpIfNotLte, true
	case ">":
		return bytecode.OpJumpIfNotGt, true
	case ">=":
		return bytecode.OpJumpIfNotGte, true
	case "===":
		return bytecode.OpJumpIfStrictNeq, true
	case "!==":
		return bytecode.OpJumpIfStrictEq, true
	}
	return 0, false
}

// emitBranchUnless compiles cond and emits the jumps to a target the caller patches (PatchTarget) that
// are taken when cond is falsy. A top-level relational or strict-equality condition (`i < n`, `x === y`
// — the dominant loop-test/if shapes) fuses into one compare-and-branch instruction instead of the
// comparison + OpJumpIfFalse (two instructions and a bool temp per evaluation); `!` flips the branch
// instead of computing a Boolean, and `&&` and `||` branch on each operand instead of testing the value
// they would produce (ToBoolean of an operand has no effects, so testing it once where the value would
// test it twice is the same). Operand evaluation order and coercion semantics are identical either way.
// The temp stack is popped back to popBase.
func (fc *funcCompiler) emitBranchUnless(cond ast.Expr, popBase uint16) []int {
	return fc.emitBranch(cond, popBase, false, nil)
}

// emitBranch is emitBranchUnless for the jumps taken when cond is truthy (onTrue) or falsy, appended to
// jumps.
func (fc *funcCompiler) emitBranch(cond ast.Expr, popBase uint16, onTrue bool, jumps []int) []int {
	if t, ok := literalTruthiness(cond); ok {
		if t == onTrue {
			jumps = append(jumps, fc.e.Emit(bytecode.OpJump, 0, 0, 0))
		}
		return jumps
	}
	switch n := cond.(type) {
	case *ast.UnaryExpr:
		if n.Op == "!" {
			return fc.emitBranch(n.X, popBase, !onTrue, jumps)
		}
	case *ast.BinaryExpr:
		if t, ok := literalTruthiness(n.Left); ok && (n.Op == "&&" || n.Op == "||") {
			// A literal left operand decides whether the right one is the whole condition or never runs.
			if t == (n.Op == "&&") {
				return fc.emitBranch(n.Right, popBase, onTrue, jumps)
			}
			return fc.emitBranch(n.Left, popBase, onTrue, jumps)
		}
		switch {
		case n.Op == "&&" && !onTrue, n.Op == "||" && onTrue:
			jumps = fc.emitBranch(n.Left, popBase, onTrue, jumps)
			return fc.emitBranch(n.Right, popBase, onTrue, jumps)
		case n.Op == "&&", n.Op == "||":
			// The left operand decides the other way: past the right one.
			past := fc.emitBranch(n.Left, popBase, !onTrue, nil)
			jumps = fc.emitBranch(n.Right, popBase, onTrue, jumps)
			for _, j := range past {
				fc.e.PatchTarget(j, fc.here())
			}
			return jumps
		}
		if n.Op == "===" || n.Op == "!==" || n.Op == "==" || n.Op == "!=" {
			// typeof x === "lit" and x === null / undefined branch on their kind test (compileExpr's folds).
			negate := n.Op == "!==" || n.Op == "!="
			r, folded := uint16(0), false
			if operand, lit, ok := typeofStringLitPair(n); ok {
				r, folded = fc.compileTypeofIs(operand, lit, false), true
			} else if operand, mask, ok := fc.nullishTestPair(n, n.Op == "===" || n.Op == "!=="); ok {
				r, folded = fc.compileNullishTest(operand, mask, false), true
			}
			if folded {
				op := bytecode.OpJumpIfFalse
				if onTrue != negate {
					op = bytecode.OpJumpIfTrue
				}
				jumps = append(jumps, fc.e.Emit(op, 0, r, 0))
				fc.popTo(popBase)
				return jumps
			}
		}
		op, fused := cmpJumpOp(n.Op)
		if onTrue {
			switch n.Op {
			case "===":
				op = bytecode.OpJumpIfStrictEq
			case "!==":
				op = bytecode.OpJumpIfStrictNeq
			default:
				fused = false
			}
		}
		if fused {
			ra := fc.compileBinOperand(n.Left, n.Right) // plain local slots read in place (no Mov)
			rb := fc.compileBinOperand(n.Right, nil)
			fc.expressionPos(n.Pos)
			jumps = append(jumps, fc.e.Emit(op, 0, ra, rb))
			fc.popTo(popBase)
			return jumps
		}
	}
	op := bytecode.OpJumpIfFalse
	if onTrue {
		op = bytecode.OpJumpIfTrue
	}
	rc := fc.compileBinOperand(cond, nil)
	jumps = append(jumps, fc.e.Emit(op, 0, rc, 0))
	fc.popTo(popBase)
	return jumps
}

// patchTargets points jumps to target.
func (fc *funcCompiler) patchTargets(jumps []int, target int) {
	for _, j := range jumps {
		fc.e.PatchTarget(j, target)
	}
}

// emitLoadNumber loads the number v into register r: an integral value in int16 range rides the
// instruction word (OpLoadSmallInt — no constant-pool slot or per-execution pool read); anything
// else takes a pool slot via OpLoadConst.
func (fc *funcCompiler) emitLoadNumber(r uint16, v float64) {
	if i := int16(v); float64(i) == v && !(v == 0 && math.Signbit(v)) { // integral, fits int16, not -0
		fc.e.Emit(bytecode.OpLoadSmallInt, r, uint16(i), 0)
		return
	}
	fc.loadConst(r, value.Number(v))
}

// foldNumber evaluates a numeric constant expression at compile time: number literals combined by
// + - * / and unary - / + fold to one OpLoadConst instead of a runtime op chain (which a loop body
// would recompute every iteration). % and ** call the VM's own value.Mod and value.Pow and the bitwise
// and shift operators its ToInt32 / ToUint32, so a folded result is bit-identical to the one the number
// fast path computes at run time. A VM may compute ** with V8's own pow (FeatureStdMathPow), so ** folds
// only where the two pows agree.
// foldStringConcat constant-folds a `+` chain of string literals into one UTF-16 unit slice
// (`"a" + "b" + "c"` → "abc"). Every leaf must be a string literal and every operator `+`; a
// non-literal or other operator bails, so `"a" + x` / `"a" + 1` fall through to the runtime `+`.
// Pure literals ⇒ no side effects ⇒ compile-time evaluation is order-independent and sound.
func foldStringConcat(e ast.Expr) ([]uint16, bool) {
	switch n := e.(type) {
	case *ast.StringLit:
		return n.Value, true
	case *ast.BinaryExpr:
		if n.Op != "+" {
			return nil, false
		}
		a, ok := foldStringConcat(n.Left)
		if !ok {
			return nil, false
		}
		b, ok := foldStringConcat(n.Right)
		if !ok {
			return nil, false
		}
		return append(append([]uint16{}, a...), b...), true
	}
	return nil, false
}

// consts is the constant-trip unroll's substitution (funcCompiler.constIdent, nil outside one): inside
// a copy the counter denotes a literal, and compileExpr emits exactly that literal for it, so it folds
// like one -- `a[i] = i + 1` becomes a store of a constant instead of an add per element.
func foldNumber(e ast.Expr, consts map[string]float64) (float64, bool) {
	switch n := e.(type) {
	case *ast.NumberLit:
		return n.Value, true
	case *ast.Ident:
		v, ok := consts[n.Name]
		return v, ok
	case *ast.UnaryExpr:
		v, ok := foldNumber(n.X, consts)
		if !ok {
			return 0, false
		}
		switch n.Op {
		case "-":
			return -v, true
		case "+":
			return v, true // ToNumber of a number is itself
		case "~":
			return float64(^value.ToInt32(v)), true
		}
	case *ast.BinaryExpr:
		a, ok := foldNumber(n.Left, consts)
		if !ok {
			return 0, false
		}
		b, ok := foldNumber(n.Right, consts)
		if !ok {
			return 0, false
		}
		switch n.Op {
		case "+":
			return a + b, true
		case "-":
			return a - b, true
		case "*":
			return a * b, true
		case "/":
			return a / b, true
		case "%":
			return value.Mod(a, b), true
		case "**":
			r := value.Pow(a, b)
			l := fdlibm.LegacyPow(a, b)
			return r, math.Float64bits(r) == math.Float64bits(l) || math.IsNaN(r) && math.IsNaN(l)
		case "&":
			return float64(value.ToInt32(a) & value.ToInt32(b)), true
		case "|":
			return float64(value.ToInt32(a) | value.ToInt32(b)), true
		case "^":
			return float64(value.ToInt32(a) ^ value.ToInt32(b)), true
		case "<<":
			return float64(value.ToInt32(a) << (value.ToUint32(b) & 31)), true
		case ">>":
			return float64(value.ToInt32(a) >> (value.ToUint32(b) & 31)), true
		case ">>>":
			return float64(value.ToUint32(a) >> (value.ToUint32(b) & 31)), true
		}
	}
	return 0, false
}

// foldCompare evaluates a relational or equality operator over two constant numbers (foldNumber's
// operands), with the IEEE comparisons the VM's number fast path uses: every one is false against NaN
// except != and !==.
func foldCompare(e ast.Expr, consts map[string]float64) (bool, bool) {
	n, ok := e.(*ast.BinaryExpr)
	if !ok {
		return false, false
	}
	switch n.Op {
	case "<", "<=", ">", ">=", "==", "!=", "===", "!==":
	default:
		return false, false
	}
	a, ok := foldNumber(n.Left, consts)
	if !ok {
		return false, false
	}
	b, ok := foldNumber(n.Right, consts)
	if !ok {
		return false, false
	}
	switch n.Op {
	case "<":
		return a < b, true
	case "<=":
		return a <= b, true
	case ">":
		return a > b, true
	case ">=":
		return a >= b, true
	case "==", "===":
		return a == b, true
	}
	return a != b, true
}

// literalTruthiness reports the ToBoolean of e when e is a literal, or a chain of `!` over one, whose
// value no binding can change: a number, string, Boolean or null literal (not `undefined`, a name).
func literalTruthiness(e ast.Expr) (bool, bool) {
	switch n := e.(type) {
	case *ast.NumberLit:
		return n.Value != 0 && !math.IsNaN(n.Value), true
	case *ast.StringLit:
		return len(n.Value) > 0, true
	case *ast.BoolLit:
		return n.Value, true
	case *ast.NullLit:
		return false, true
	case *ast.UnaryExpr:
		if n.Op == "!" {
			t, ok := literalTruthiness(n.X)
			return !t, ok
		}
		if v, ok := foldNumber(n, nil); ok {
			return v != 0 && !math.IsNaN(v), true
		}
	case *ast.BinaryExpr:
		if t, ok := foldCompare(n, nil); ok {
			return t, true
		}
		if v, ok := foldNumber(n, nil); ok {
			return v != 0 && !math.IsNaN(v), true
		}
	}
	return false, false
}

// unaryOp maps a prefix unary operator's text to its opcode (void is handled inline
// in compileExpr since it discards its operand's value).
func unaryOp(op string) (bytecode.Op, bool) {
	switch op {
	case "-":
		return bytecode.OpNeg, true
	case "!":
		return bytecode.OpNot, true
	case "~":
		return bytecode.OpBitNot, true
	case "+":
		return bytecode.OpToNum, true
	case "typeof":
		return bytecode.OpTypeof, true
	default:
		return 0, false
	}
}

// binOp maps a binary operator's text to its opcode: arithmetic, exponent, bitwise,
// and the comparisons. `+` is OpAdd (the VM picks concat vs numeric add at runtime).
func binOp(op string) (bytecode.Op, bool) {
	switch op {
	case "+":
		return bytecode.OpAdd, true
	case "-":
		return bytecode.OpSub, true
	case "*":
		return bytecode.OpMul, true
	case "/":
		return bytecode.OpDiv, true
	case "%":
		return bytecode.OpMod, true
	case "**":
		return bytecode.OpPow, true
	case "&":
		return bytecode.OpBitAnd, true
	case "|":
		return bytecode.OpBitOr, true
	case "^":
		return bytecode.OpBitXor, true
	case "<<":
		return bytecode.OpShl, true
	case ">>":
		return bytecode.OpShr, true
	case ">>>":
		return bytecode.OpUShr, true
	case "==":
		return bytecode.OpEq, true
	case "!=":
		return bytecode.OpNeq, true
	case "===":
		return bytecode.OpStrictEq, true
	case "!==":
		return bytecode.OpStrictNeq, true
	case "<":
		return bytecode.OpLt, true
	case "<=":
		return bytecode.OpLte, true
	case ">":
		return bytecode.OpGt, true
	case ">=":
		return bytecode.OpGte, true
	case "instanceof":
		return bytecode.OpInstanceof, true
	case "in":
		return bytecode.OpIn, true
	default:
		return 0, false
	}
}

// compileCallTarget compiles a call written as a target (Annex B, as V8 runs it): the call, then a
// ReferenceError with its TargetError message.
func (fc *funcCompiler) compileCallTarget(c *ast.CallExpr) uint16 {
	msg := c.TargetError
	c.TargetError = ""
	entry := fc.top
	fc.compileExpr(c)
	c.TargetError = msg
	fc.popTo(entry)
	r := fc.pushTemp()
	fc.e.Emit(bytecode.OpThrowReferenceError, fc.c.propNameConst(msg), 0, 0)
	return r
}

// litPropCount is how many properties an object literal defines: its keys but a __proto__ setter, 0
// when it spreads another object, and value.EmptyLitProps for {}.
func litPropCount(props []ast.Property) uint16 {
	if len(props) == 0 {
		return value.EmptyLitProps
	}
	n := 0
	for _, p := range props {
		if p.Spread {
			return 0
		}
		if !p.ProtoSetter {
			n++
		}
	}
	return uint16(min(n, 0xFFFF))
}

// lexicalUseErrors reports the first use in a program's own scope of a super, new.target or
// arguments its context does not allow, as V8 does: at that keyword.
func (c *compiler) lexicalUseErrors(body []ast.Stmt) {
	use := lexicalUse(body)
	var at, end ast.Pos
	msg := ""
	note := func(pos ast.Pos, n int, m string) {
		if msg == "" || pos != 0 && (at == 0 || pos < at) {
			at, end, msg = pos, pos+ast.Pos(n), m
		}
	}
	if use.prop && !c.evalSuperPropOK {
		note(use.propAt, len("super"), "'super' keyword unexpected here")
	}
	if use.call && !c.evalSuperCallOK {
		note(use.callAt, len("super"), "'super' keyword unexpected here")
	}
	if use.newTarget && !c.evalNewTargetOK {
		note(use.newTargetAt, len("target"), "new.target expression is not allowed here")
	}
	if use.args && c.evalArgsForbidden {
		note(use.argsAt, len("arguments"), "'arguments' is not allowed in class field initializer or static initialization block")
	}
	if msg != "" {
		if at == 0 {
			end = 0
		}
		c.earlyErrorAt(at, end, msg)
	}
}

// undefinedTarget is the early error of a break or continue with no target: V8's for a label no
// statement around it has, or msg.
func (c *compiler) undefinedTarget(label string, msg string) {
	if label != "" {
		c.earlyError("Undefined label '%s'", label)
	}
	c.earlyError("%s", msg)
}
