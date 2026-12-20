package parser

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/parser/token"
)

// ParseWrapped parses src as the body of a function of params, as V8's ScriptCompiler::
// CompileFunction does: the program's completion value is that function. Positions are src's own,
// and the function's source text is V8's "function (params) {\nsrc\n}". With extensions above zero
// the program's value is instead a sloppy function of that many objects which returns the function
// inside one with scope per object, the later ones innermost; its parameters have names no source
// can spell.
func ParseWrapped(filename, src string, params []string, extensions int, opts ...Option) (prog *ast.Program, err error) {
	defer func() {
		if r := recover(); r != nil {
			prog, err = nil, fmt.Errorf("parser: recovered panic: %v", r)
		}
	}()
	fparams := make([]ast.Param, len(params))
	for i, name := range params {
		if !isParamName(name) {
			return nil, fmt.Errorf("SyntaxError: Unexpected token in parameter name '%s'", name)
		}
		fparams[i] = ast.Param{Name: name}
	}
	p := newParser(filename, src)
	apply(p, opts)
	p.openScope()
	defer p.closeScope()
	p.openScope()
	p.scope.inFunction = true
	p.fniStart(false)
	defer p.fniEnd()
	p.fniBlock()
	p.next()
	var body []ast.Stmt
	for p.token != token.EOF {
		p.scope.allowLet = true
		body = append(body, p.parseStatement())
	}
	p.closeScope()
	if err := p.errors.Err(); err != nil {
		return nil, p.located(err)
	}
	fn := &ast.FuncLit{Params: fparams, Body: body,
		Source: "function (" + strings.Join(params, ", ") + ") {\n" + src + "\n}"}
	var top ast.Expr = fn
	if extensions > 0 {
		var inner ast.Stmt = &ast.ReturnStmt{Value: fn}
		outer := make([]ast.Param, extensions)
		for i := extensions - 1; i >= 0; i-- {
			outer[i] = ast.Param{Name: ExtensionParam(i)}
			inner = &ast.WithStmt{Obj: &ast.Ident{Name: ExtensionParam(i)}, Body: inner}
		}
		top = &ast.FuncLit{Params: outer, Body: []ast.Stmt{inner}, Source: fn.Source}
	}
	program := &ast.Program{Body: []ast.Stmt{&ast.ExprStmt{X: top}}}
	if err := checkEarlyErrors(program.Body, p.sawSuper, p.sawPrivate); err != nil {
		return nil, p.located(err)
	}
	program.Source = &ast.SourceInfo{Name: p.file.Name(), Text: src, Parse: ast.ParseSpec{Kind: ast.SourceWrapped,
		Without: p.without, Eager: p.eagerAll, Params: params, Extensions: extensions},
		SourceURL: p.sourceURL.value, SourceMappingURL: p.sourceMappingURL.value}
	return program, nil
}

// ExtensionParam is the name ParseWrapped gives the parameter holding context extension i.
func ExtensionParam(i int) string { return "%ext" + strconv.Itoa(i) }

// isParamName reports whether name is one identifier a sloppy function may bind.
func isParamName(name string) bool {
	p := newParser("", name)
	p.openScope()
	defer p.closeScope()
	p.next()
	if !p.isBindingId(p.token) {
		return false
	}
	p.next()
	return p.token == token.EOF && p.errors.Err() == nil
}
