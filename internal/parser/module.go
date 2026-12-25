package parser

import (
	"fmt"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/parser/file"
	"github.com/samyfodil/warp/internal/parser/token"
	"github.com/samyfodil/warp/internal/parser/unistring"
)

// parseImportDeclaration parses an `import ... from "specifier"` declaration (or a bare
// side-effect `import "specifier"`). Dynamic `import(...)` and `import.meta` are expressions
// handled by parseImportExpression; the caller has already ensured this is the statement form.
func (self *_parser) parseImportDeclaration() ast.Stmt {
	importIdx := self.expect(token.IMPORT)
	decl := &ast.ImportDecl{Pos: ast.Pos(importIdx)}

	if self.token == token.STRING {
		decl.Source = self.parsedLiteral.String() // a module specifier is opaque — not a ModuleExportName
		self.next()
		decl.Attributes = self.parseWithClause()
		self.semicolon()
		return decl
	}

	// `import source ImportedBinding FromClause ;` — the source-phase import declaration. `source`
	// is a contextual keyword, so it is ALSO a legal ImportedBinding.
	if self.isContextual("source") && self.without&ast.SyntaxSourcePhaseImports == 0 {
		st := self.mark(nil)
		self.next()
		self.tokenToBindingId()
		if self.token == token.IDENTIFIER && !(self.isContextual("from") && self.peek() == token.STRING) {
			decl.Phase = ast.PhaseSource
			decl.DefaultPos = ast.Pos(self.idx)
			decl.Default = self.parseImportedBinding()
			decl.DefaultEnd = ast.Pos(self.prevEnd)
			decl.Source = self.parseFromClause()
			decl.Attributes = self.parseWithClause()
			self.semicolon()
			return decl
		}
		self.restore(st)
	}

	// `import defer NameSpaceImport FromClause ;` — the defer-phase import declaration.
	if self.isContextual("defer") && self.without&ast.SyntaxImportDefer == 0 && self.peek() == token.MULTIPLY {
		self.next()
		decl.Phase = ast.PhaseDefer
		self.parseNameSpaceImport(decl)
		decl.Source = self.parseFromClause()
		decl.Attributes = self.parseWithClause()
		self.semicolon()
		return decl
	}

	switch self.token {
	case token.MULTIPLY:
		self.parseNameSpaceImport(decl)
	case token.LEFT_BRACE:
		self.parseNamedImports(decl)
	default:
		decl.DefaultPos = ast.Pos(self.idx)
		decl.Default = self.parseImportedBinding()
		decl.DefaultEnd = ast.Pos(self.prevEnd)
		if self.token == token.COMMA {
			self.next()
			switch self.token {
			case token.MULTIPLY:
				self.parseNameSpaceImport(decl)
			case token.LEFT_BRACE:
				self.parseNamedImports(decl)
			default:
				self.errorUnexpectedToken(self.token)
			}
		}
	}

	decl.Source = self.parseFromClause()
	decl.Attributes = self.parseWithClause()
	self.semicolon()
	return decl
}

func (self *_parser) parseNameSpaceImport(decl *ast.ImportDecl) {
	self.expect(token.MULTIPLY)
	self.expectContextual("as")
	decl.NamespacePos = ast.Pos(self.idx)
	decl.Namespace = self.parseImportedBinding()
}

func (self *_parser) parseNamedImports(decl *ast.ImportDecl) {
	self.expect(token.LEFT_BRACE)
	for self.token != token.RIGHT_BRACE && self.token != token.EOF {
		pos := ast.Pos(self.idx)
		tkn, lit := self.token, self.literal
		imported := self.parseModuleExportName()
		end := ast.Pos(self.prevEnd)
		local, localPos := imported, pos
		if self.isContextual("as") {
			self.next()
			localPos = ast.Pos(self.idx)
			local = self.parseImportedBinding()
		} else if tkn != token.IDENTIFIER || strictReserved[lit] || lit == "await" {
			self.errorAtPrevToken("Unexpected reserved word")
		}
		decl.Named = append(decl.Named, ast.ImportSpec{Imported: imported, Local: local, Pos: pos, End: end, LocalPos: localPos})
		if self.token != token.COMMA {
			break
		}
		self.next()
	}
	self.expect(token.RIGHT_BRACE)
}

// parseExportDeclaration parses every form of `export ...`.
func (self *_parser) parseExportDeclaration() ast.Stmt {
	self.expect(token.EXPORT)
	decl := &ast.ExportDecl{Pos: ast.Pos(self.idx)}

	switch self.token {
	case token.MULTIPLY:
		self.next()
		decl.Star = true
		if self.isContextual("as") {
			self.next()
			decl.Pos = ast.Pos(self.idx)
			decl.StarAs = self.parseModuleExportName()
			decl.End = ast.Pos(self.prevEnd)
		}
		decl.Source = self.parseFromClause()
		self.parseWithClause() // not threaded past the parser layer yet — see ImportDecl.Attributes doc
		self.semicolon()

	case token.LEFT_BRACE:
		var stringLocal file.Idx
		decl.Named, stringLocal = self.parseExportSpecifiers()
		if self.isContextual("from") {
			decl.Source = self.parseFromClause()
			self.parseWithClause()
		} else if stringLocal != 0 {
			self.errorToken(stringLocal, "String literal module export names must be followed by a 'from' clause")
		}
		self.semicolon()

	case token.DEFAULT:
		self.next()
		decl.IsDefault = true
		switch {
		case self.token == token.FUNCTION:
			// declaration=false: `export default function () {}` — anonymous is allowed here, unlike
			// `export function f(){}` (name required) — but the result is still a Decl.
			decl.Decl = funcLitToDecl(self.parseFunction(false, false, self.idx).(*ast.FuncLit))
		case self.token == token.ASYNC && self.peek() == token.FUNCTION:
			idx := self.idx
			self.next()
			decl.Decl = funcLitToDecl(self.parseFunction(false, true, idx).(*ast.FuncLit))
		case self.token == token.CLASS:
			decl.Decl = classExprToDecl(self.parseClass(false, nil).(*ast.ClassExpr))
		default:
			decl.Default = self.parseAssignmentExpression()
			decl.End = ast.Pos(self.prevEnd)
			self.semicolon()
		}
		if decl.Decl != nil {
			switch dd := decl.Decl.(type) {
			case *ast.FuncDecl:
				if dd.Name == "" {
					dd.Name = "*default*"
				}
			case *ast.ClassDecl:
				if dd.Name == "" {
					dd.Name = "*default*"
				}
			}
		}

	case token.VAR:
		decl.Decl = self.parseVariableStatement()
	case token.CONST:
		decl.Decl = self.parseLexicalDeclaration(self.token)
	case token.LET:
		decl.Decl = self.parseLexicalDeclaration(self.token)
	case token.FUNCTION:
		decl.Decl = self.parseFunction(true, false, self.idx).(*ast.FuncDecl)
	case token.ASYNC:
		if f := self.parseMaybeAsyncFunction(true); f != nil {
			decl.Decl = f.(*ast.FuncDecl)
		} else {
			self.errorUnexpectedToken(self.token)
		}
	case token.CLASS:
		decl.Decl = self.parseClass(true, nil).(*ast.ClassDecl)
	default:
		self.errorUnexpectedToken(self.token)
	}

	if decl.End == 0 {
		decl.End = ast.Pos(self.prevEnd)
	}
	return decl
}

// parseExportSpecifiers parses `{ a, b as c, "d" as e }`, and returns where the first local name
// written as a string is (0 for none), which only a re-export may have.
func (self *_parser) parseExportSpecifiers() ([]ast.ExportSpec, file.Idx) {
	self.expect(token.LEFT_BRACE)
	var specs []ast.ExportSpec
	var stringLocal file.Idx
	for self.token != token.RIGHT_BRACE && self.token != token.EOF {
		pos := ast.Pos(self.idx)
		if self.token == token.STRING && stringLocal == 0 {
			stringLocal = self.idx
		}
		local := self.parseModuleExportName()
		exported := local
		if self.isContextual("as") {
			self.next()
			exported = self.parseModuleExportName()
		}
		specs = append(specs, ast.ExportSpec{Local: local, Exported: exported, Pos: pos, End: ast.Pos(self.prevEnd)})
		if self.token != token.COMMA {
			break
		}
		self.next()
	}
	self.expect(token.RIGHT_BRACE)
	return specs, stringLocal
}

// parseImportExpression parses the expression forms of `import`: `import(specifier)` (dynamic
// import), `import.source(specifier)` / `import.defer(specifier)`, and `import.meta`.
func (self *_parser) parseImportExpression() ast.Expr {
	idx := self.expect(token.IMPORT)
	switch self.token {
	case token.PERIOD:
		self.next()
		if self.literal == "source" && self.without&ast.SyntaxSourcePhaseImports == 0 {
			self.next()
			return self.parseImportCallArguments(ast.PhaseSource)
		}
		if self.literal == "defer" && self.without&ast.SyntaxImportDefer == 0 {
			self.next()
			return self.parseImportCallArguments(ast.PhaseDefer)
		}
		if self.literal == "meta" {
			if !self.isModule {
				self.error(idx, "import.meta is only valid in a module")
				return &ast.InvalidExpr{}
			}
			self.next() // consume "meta"
			return &ast.ImportMeta{}
		}
		self.errorUnexpectedToken(self.token)
		return &ast.InvalidExpr{}
	case token.LEFT_PARENTHESIS:
		return self.parseImportCallArguments(ast.PhaseEvaluation)
	}
	self.errorUnexpectedToken(self.token)
	return &ast.InvalidExpr{}
}

func (self *_parser) parseImportCallArguments(phase ast.ImportPhase) ast.Expr {
	if self.token != token.LEFT_PARENTHESIS {
		self.errorUnexpectedToken(self.token)
		return &ast.InvalidExpr{}
	}
	self.next()
	arg := self.parseAssignmentExpression()
	var options ast.Expr
	if self.token == token.COMMA && self.without&ast.SyntaxImportAttributes == 0 {
		self.next()
		if self.token != token.RIGHT_PARENTHESIS {
			options = self.parseAssignmentExpression()
			if self.token == token.COMMA {
				self.next()
			}
		}
	}
	self.expect(token.RIGHT_PARENTHESIS)
	return &ast.ImportCall{Arg: arg, Options: options, Phase: phase}
}

// parseWithClause parses an optional import-attributes WithClause — `with { key: "value", ... }`.
func (self *_parser) parseWithClause() []ast.ImportAttribute {
	if self.token != token.WITH || self.without&ast.SyntaxImportAttributes != 0 {
		return nil
	}
	self.next()
	self.expect(token.LEFT_BRACE)
	seen := map[unistring.String]bool{}
	var attrs []ast.ImportAttribute
	for self.token != token.RIGHT_BRACE && self.token != token.EOF {
		if self.token != token.STRING && !token.IsId(self.token) {
			self.errorUnexpectedToken(self.token)
			break
		}
		key := self.parsedLiteral
		if seen[key] {
			self.error(self.idx, "WithClause may not have duplicate keys")
		}
		seen[key] = true
		self.next()
		self.expect(token.COLON)
		if self.token != token.STRING {
			self.errorUnexpectedToken(self.token)
		}
		attrs = append(attrs, ast.ImportAttribute{Key: key.String(), Value: self.parsedLiteral.String()})
		self.next()
		if self.token != token.COMMA {
			break
		}
		self.next()
	}
	self.expect(token.RIGHT_BRACE)
	return attrs
}

// parseModuleExportName parses a ModuleExportName: an IdentifierName or a StringLiteral, applying
// the well-formed-Unicode early error a StringLiteral form carries.
func (self *_parser) parseModuleExportName() string {
	if self.token == token.STRING {
		name, idx := self.parsedLiteral, self.idx
		self.next()
		return self.moduleExportNameChecked(name, idx)
	}
	name := self.parsedLiteral
	if !token.IsId(self.token) {
		self.errorUnexpectedToken(self.token)
	}
	self.next()
	return name.String()
}

// moduleExportNameChecked reports the 16.2.3.1/16.2.2.1 early error ("It is a Syntax Error if
// IsStringWellFormedUnicode(StringValue) is false") at the string, at idx, and returns the plain
// string either way.
func (self *_parser) moduleExportNameChecked(s unistring.String, idx file.Idx) string {
	if !wellFormed(s) {
		self.errorToken(idx, "Invalid module export name: contains unpaired surrogate")
	}
	return s.String()
}
func (self *_parser) parseImportedBinding() string {
	self.tokenToBindingId()
	name := self.parsedLiteral.String()
	self.expect(token.IDENTIFIER)
	return name
}

func (self *_parser) parseFromClause() string {
	self.expectContextual("from")
	if self.token == token.STRING {
		s := self.parsedLiteral.String()
		self.next()
		return s
	}
	self.errorUnexpectedToken(self.token)
	return ""
}

// isContextual reports whether the token is the contextual keyword word, written out: a keyword
// spelled with escapes (`\u0066rom`) is only an identifier.
func (self *_parser) isContextual(word string) bool {
	return self.token == token.IDENTIFIER && self.literal == word && self.parsedLiteral == unistring.String(word)
}

// expectContextual is V8's ExpectContextualKeyword: the keyword word, else the token is an unexpected
// one, and word written with escapes is reported over its token.
func (self *_parser) expectContextual(word string) {
	switch {
	case self.isContextual(word):
		self.next()
	case self.token == token.IDENTIFIER && self.parsedLiteral == unistring.String(word):
		self.errorSpan(self.idx, self.idx+file.Idx(len(self.literal)), fmt.Sprintf("'%s' must not contain escaped characters", word))
		self.next()
	default:
		self.errorUnexpectedToken(self.token)
	}
}
