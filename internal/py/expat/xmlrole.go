package expat

// The prolog and DTD state machine: xmlrole.h and xmlrole.c. Each handler takes a token of the prolog
// and returns its role, moving the state to the next handler. It does not check that , and | are not
// mixed in a model group, nor the content of literals.

// Roles (enum in xmlrole.h).
const (
	roleError = iota - 1
	roleNone
	roleXMLDecl
	roleInstanceStart
	roleDoctypeNone
	roleDoctypeName
	roleDoctypeSystemId
	roleDoctypePublicId
	roleDoctypeInternalSubset
	roleDoctypeClose
	roleGeneralEntityName
	roleParamEntityName
	roleEntityNone
	roleEntityValue
	roleEntitySystemId
	roleEntityPublicId
	roleEntityComplete
	roleEntityNotationName
	roleNotationNone
	roleNotationName
	roleNotationSystemId
	roleNotationNoSystemId
	roleNotationPublicId
	roleAttributeName
	roleAttributeTypeCdata
	roleAttributeTypeId
	roleAttributeTypeIdref
	roleAttributeTypeIdrefs
	roleAttributeTypeEntity
	roleAttributeTypeEntities
	roleAttributeTypeNmtoken
	roleAttributeTypeNmtokens
	roleAttributeEnumValue
	roleAttributeNotationValue
	roleAttlistNone
	roleAttlistElementName
	roleImpliedAttributeValue
	roleRequiredAttributeValue
	roleDefaultAttributeValue
	roleFixedAttributeValue
	roleElementNone
	roleElementName
	roleContentAny
	roleContentEmpty
	roleContentPcdata
	roleGroupOpen
	roleGroupClose
	roleGroupCloseRep
	roleGroupCloseOpt
	roleGroupClosePlus
	roleGroupChoice
	roleGroupSequence
	roleContentElement
	roleContentElementRep
	roleContentElementOpt
	roleContentElementPlus
	rolePI
	roleComment
	roleTextDecl
	roleIgnoreSect
	roleInnerParamEntityRef
	roleParamEntityRef
)

type roleHandler func(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int

// roleState is PROLOG_STATE.
type roleState struct {
	handler        roleHandler
	level          uint
	roleNone       int
	includeLevel   uint
	documentEntity bool
	inEntityValue  bool
}

// tokenRole is XmlTokenRole.
func (s *roleState) tokenRole(tok int, b []byte, ptr, end int, enc *encoding) int {
	return s.handler(s, tok, b, ptr, end, enc)
}

// prologStateInit is XmlPrologStateInit.
func prologStateInit(s *roleState) {
	s.handler = prolog0
	s.documentEntity = true
	s.includeLevel = 0
	s.inEntityValue = false
}

// prologStateInitExternalEntity is XmlPrologStateInitExternalEntity.
func prologStateInitExternalEntity(s *roleState) {
	s.handler = externalSubset0
	s.documentEntity = false
	s.includeLevel = 0
}

func setTopLevel(s *roleState) {
	if s.documentEntity {
		s.handler = internalSubset
	} else {
		s.handler = externalSubset1
	}
}

var attributeTypes = []string{"CDATA", "ID", "IDREF", "IDREFS", "ENTITY", "ENTITIES", "NMTOKEN", "NMTOKENS"}

func prolog0(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		state.handler = prolog1
		return roleNone
	case tokXMLDecl:
		state.handler = prolog1
		return roleXMLDecl
	case tokPI:
		state.handler = prolog1
		return rolePI
	case tokComment:
		state.handler = prolog1
		return roleComment
	case tokBOM:
		return roleNone
	case tokDeclOpen:
		if !enc.nameMatchesASCII(b, ptr+2*enc.minBPC, end, "DOCTYPE") {
			break
		}
		state.handler = doctype0
		return roleDoctypeNone
	case tokInstanceStart:
		state.handler = prologError
		return roleInstanceStart
	}
	return common(state, tok)
}

func prolog1(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleNone
	case tokPI:
		return rolePI
	case tokComment:
		return roleComment
	case tokBOM:

		return roleNone
	case tokDeclOpen:
		if !enc.nameMatchesASCII(b, ptr+2*enc.minBPC, end, "DOCTYPE") {
			break
		}
		state.handler = doctype0
		return roleDoctypeNone
	case tokInstanceStart:
		state.handler = prologError
		return roleInstanceStart
	}
	return common(state, tok)
}

func prolog2(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleNone
	case tokPI:
		return rolePI
	case tokComment:
		return roleComment
	case tokInstanceStart:
		state.handler = prologError
		return roleInstanceStart
	}
	return common(state, tok)
}

func doctype0(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleDoctypeNone
	case tokName, tokPrefixedName:
		state.handler = doctype1
		return roleDoctypeName
	}
	return common(state, tok)
}

func doctype1(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleDoctypeNone
	case tokOpenBracket:
		state.handler = internalSubset
		return roleDoctypeInternalSubset
	case tokDeclClose:
		state.handler = prolog2
		return roleDoctypeClose
	case tokName:
		if enc.nameMatchesASCII(b, ptr, end, "SYSTEM") {
			state.handler = doctype3
			return roleDoctypeNone
		}
		if enc.nameMatchesASCII(b, ptr, end, "PUBLIC") {
			state.handler = doctype2
			return roleDoctypeNone
		}
		break
	}
	return common(state, tok)
}

func doctype2(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleDoctypeNone
	case tokLiteral:
		state.handler = doctype3
		return roleDoctypePublicId
	}
	return common(state, tok)
}

func doctype3(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleDoctypeNone
	case tokLiteral:
		state.handler = doctype4
		return roleDoctypeSystemId
	}
	return common(state, tok)
}

func doctype4(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleDoctypeNone
	case tokOpenBracket:
		state.handler = internalSubset
		return roleDoctypeInternalSubset
	case tokDeclClose:
		state.handler = prolog2
		return roleDoctypeClose
	}
	return common(state, tok)
}

func doctype5(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleDoctypeNone
	case tokDeclClose:
		state.handler = prolog2
		return roleDoctypeClose
	}
	return common(state, tok)
}

func internalSubset(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleNone
	case tokDeclOpen:
		if enc.nameMatchesASCII(b, ptr+2*enc.minBPC, end, "ENTITY") {
			state.handler = entity0
			return roleEntityNone
		}
		if enc.nameMatchesASCII(b, ptr+2*enc.minBPC, end, "ATTLIST") {
			state.handler = attlist0
			return roleAttlistNone
		}
		if enc.nameMatchesASCII(b, ptr+2*enc.minBPC, end, "ELEMENT") {
			state.handler = element0
			return roleElementNone
		}
		if enc.nameMatchesASCII(b, ptr+2*enc.minBPC, end, "NOTATION") {
			state.handler = notation0
			return roleNotationNone
		}
		break
	case tokPI:
		return rolePI
	case tokComment:
		return roleComment
	case tokParamEntityRef:
		return roleParamEntityRef
	case tokCloseBracket:
		state.handler = doctype5
		return roleDoctypeNone
	case tokNone:
		return roleNone
	}
	return common(state, tok)
}

func externalSubset0(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	state.handler = externalSubset1
	if tok == tokXMLDecl {
		return roleTextDecl
	}
	return externalSubset1(state, tok, b, ptr, end, enc)
}

func externalSubset1(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokCondSectOpen:
		state.handler = condSect0
		return roleNone
	case tokCondSectClose:
		if state.includeLevel == 0 {
			break
		}
		state.includeLevel -= 1
		return roleNone
	case tokPrologS:
		return roleNone
	case tokCloseBracket:
		break
	case tokNone:
		if state.includeLevel != 0 {
			break
		}
		return roleNone
	default:
		return internalSubset(state, tok, b, ptr, end, enc)
	}
	return common(state, tok)
}

func entity0(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleEntityNone
	case tokPercent:
		state.handler = entity1
		return roleEntityNone
	case tokName:
		state.handler = entity2
		return roleGeneralEntityName
	}
	return common(state, tok)
}

func entity1(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleEntityNone
	case tokName:
		state.handler = entity7
		return roleParamEntityName
	}
	return common(state, tok)
}

func entity2(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleEntityNone
	case tokName:
		if enc.nameMatchesASCII(b, ptr, end, "SYSTEM") {
			state.handler = entity4
			return roleEntityNone
		}
		if enc.nameMatchesASCII(b, ptr, end, "PUBLIC") {
			state.handler = entity3
			return roleEntityNone
		}
		break
	case tokLiteral:
		state.handler = declClose
		state.roleNone = roleEntityNone
		return roleEntityValue
	}
	return common(state, tok)
}

func entity3(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleEntityNone
	case tokLiteral:
		state.handler = entity4
		return roleEntityPublicId
	}
	return common(state, tok)
}

func entity4(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleEntityNone
	case tokLiteral:
		state.handler = entity5
		return roleEntitySystemId
	}
	return common(state, tok)
}

func entity5(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleEntityNone
	case tokDeclClose:
		setTopLevel(state)
		return roleEntityComplete
	case tokName:
		if enc.nameMatchesASCII(b, ptr, end, "NDATA") {
			state.handler = entity6
			return roleEntityNone
		}
		break
	}
	return common(state, tok)
}

func entity6(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleEntityNone
	case tokName:
		state.handler = declClose
		state.roleNone = roleEntityNone
		return roleEntityNotationName
	}
	return common(state, tok)
}

func entity7(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleEntityNone
	case tokName:
		if enc.nameMatchesASCII(b, ptr, end, "SYSTEM") {
			state.handler = entity9
			return roleEntityNone
		}
		if enc.nameMatchesASCII(b, ptr, end, "PUBLIC") {
			state.handler = entity8
			return roleEntityNone
		}
		break
	case tokLiteral:
		state.handler = declClose
		state.roleNone = roleEntityNone
		return roleEntityValue
	}
	return common(state, tok)
}

func entity8(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleEntityNone
	case tokLiteral:
		state.handler = entity9
		return roleEntityPublicId
	}
	return common(state, tok)
}

func entity9(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleEntityNone
	case tokLiteral:
		state.handler = entity10
		return roleEntitySystemId
	}
	return common(state, tok)
}

func entity10(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleEntityNone
	case tokDeclClose:
		setTopLevel(state)
		return roleEntityComplete
	}
	return common(state, tok)
}

func notation0(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleNotationNone
	case tokName:
		state.handler = notation1
		return roleNotationName
	}
	return common(state, tok)
}

func notation1(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleNotationNone
	case tokName:
		if enc.nameMatchesASCII(b, ptr, end, "SYSTEM") {
			state.handler = notation3
			return roleNotationNone
		}
		if enc.nameMatchesASCII(b, ptr, end, "PUBLIC") {
			state.handler = notation2
			return roleNotationNone
		}
		break
	}
	return common(state, tok)
}

func notation2(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleNotationNone
	case tokLiteral:
		state.handler = notation4
		return roleNotationPublicId
	}
	return common(state, tok)
}

func notation3(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleNotationNone
	case tokLiteral:
		state.handler = declClose
		state.roleNone = roleNotationNone
		return roleNotationSystemId
	}
	return common(state, tok)
}

func notation4(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleNotationNone
	case tokLiteral:
		state.handler = declClose
		state.roleNone = roleNotationNone
		return roleNotationSystemId
	case tokDeclClose:
		setTopLevel(state)
		return roleNotationNoSystemId
	}
	return common(state, tok)
}

func attlist0(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleAttlistNone
	case tokName, tokPrefixedName:
		state.handler = attlist1
		return roleAttlistElementName
	}
	return common(state, tok)
}

func attlist1(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleAttlistNone
	case tokDeclClose:
		setTopLevel(state)
		return roleAttlistNone
	case tokName, tokPrefixedName:
		state.handler = attlist2
		return roleAttributeName
	}
	return common(state, tok)
}

func attlist2(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleAttlistNone
	case tokName:
		for i, typ := range attributeTypes {
			if enc.nameMatchesASCII(b, ptr, end, typ) {
				state.handler = attlist8
				return roleAttributeTypeCdata + i
			}
		}
		if enc.nameMatchesASCII(b, ptr, end, "NOTATION") {
			state.handler = attlist5
			return roleAttlistNone
		}
		break
	case tokOpenParen:
		state.handler = attlist3
		return roleAttlistNone
	}
	return common(state, tok)
}

func attlist3(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleAttlistNone
	case tokNmtoken, tokName, tokPrefixedName:
		state.handler = attlist4
		return roleAttributeEnumValue
	}
	return common(state, tok)
}

func attlist4(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleAttlistNone
	case tokCloseParen:
		state.handler = attlist8
		return roleAttlistNone
	case tokOr:
		state.handler = attlist3
		return roleAttlistNone
	}
	return common(state, tok)
}

func attlist5(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleAttlistNone
	case tokOpenParen:
		state.handler = attlist6
		return roleAttlistNone
	}
	return common(state, tok)
}

func attlist6(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleAttlistNone
	case tokName:
		state.handler = attlist7
		return roleAttributeNotationValue
	}
	return common(state, tok)
}

func attlist7(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleAttlistNone
	case tokCloseParen:
		state.handler = attlist8
		return roleAttlistNone
	case tokOr:
		state.handler = attlist6
		return roleAttlistNone
	}
	return common(state, tok)
}

func attlist8(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleAttlistNone
	case tokPoundName:
		if enc.nameMatchesASCII(b, ptr+enc.minBPC, end, "IMPLIED") {
			state.handler = attlist1
			return roleImpliedAttributeValue
		}
		if enc.nameMatchesASCII(b, ptr+enc.minBPC, end, "REQUIRED") {
			state.handler = attlist1
			return roleRequiredAttributeValue
		}
		if enc.nameMatchesASCII(b, ptr+enc.minBPC, end, "FIXED") {
			state.handler = attlist9
			return roleAttlistNone
		}
		break
	case tokLiteral:
		state.handler = attlist1
		return roleDefaultAttributeValue
	}
	return common(state, tok)
}

func attlist9(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleAttlistNone
	case tokLiteral:
		state.handler = attlist1
		return roleFixedAttributeValue
	}
	return common(state, tok)
}

func element0(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleElementNone
	case tokName, tokPrefixedName:
		state.handler = element1
		return roleElementName
	}
	return common(state, tok)
}

func element1(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleElementNone
	case tokName:
		if enc.nameMatchesASCII(b, ptr, end, "EMPTY") {
			state.handler = declClose
			state.roleNone = roleElementNone
			return roleContentEmpty
		}
		if enc.nameMatchesASCII(b, ptr, end, "ANY") {
			state.handler = declClose
			state.roleNone = roleElementNone
			return roleContentAny
		}
		break
	case tokOpenParen:
		state.handler = element2
		state.level = 1
		return roleGroupOpen
	}
	return common(state, tok)
}

func element2(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleElementNone
	case tokPoundName:
		if enc.nameMatchesASCII(b, ptr+enc.minBPC, end, "PCDATA") {
			state.handler = element3
			return roleContentPcdata
		}
		break
	case tokOpenParen:
		state.level = 2
		state.handler = element6
		return roleGroupOpen
	case tokName, tokPrefixedName:
		state.handler = element7
		return roleContentElement
	case tokNameQuestion:
		state.handler = element7
		return roleContentElementOpt
	case tokNameAsterisk:
		state.handler = element7
		return roleContentElementRep
	case tokNamePlus:
		state.handler = element7
		return roleContentElementPlus
	}
	return common(state, tok)
}

func element3(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleElementNone
	case tokCloseParen:
		state.handler = declClose
		state.roleNone = roleElementNone
		return roleGroupClose
	case tokCloseParenAsterisk:
		state.handler = declClose
		state.roleNone = roleElementNone
		return roleGroupCloseRep
	case tokOr:
		state.handler = element4
		return roleElementNone
	}
	return common(state, tok)
}

func element4(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleElementNone
	case tokName, tokPrefixedName:
		state.handler = element5
		return roleContentElement
	}
	return common(state, tok)
}

func element5(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleElementNone
	case tokCloseParenAsterisk:
		state.handler = declClose
		state.roleNone = roleElementNone
		return roleGroupCloseRep
	case tokOr:
		state.handler = element4
		return roleElementNone
	}
	return common(state, tok)
}

func element6(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleElementNone
	case tokOpenParen:
		state.level += 1
		return roleGroupOpen
	case tokName, tokPrefixedName:
		state.handler = element7
		return roleContentElement
	case tokNameQuestion:
		state.handler = element7
		return roleContentElementOpt
	case tokNameAsterisk:
		state.handler = element7
		return roleContentElementRep
	case tokNamePlus:
		state.handler = element7
		return roleContentElementPlus
	}
	return common(state, tok)
}

func element7(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleElementNone
	case tokCloseParen:
		state.level -= 1
		if state.level == 0 {
			state.handler = declClose
			state.roleNone = roleElementNone
		}
		return roleGroupClose
	case tokCloseParenAsterisk:
		state.level -= 1
		if state.level == 0 {
			state.handler = declClose
			state.roleNone = roleElementNone
		}
		return roleGroupCloseRep
	case tokCloseParenQuestion:
		state.level -= 1
		if state.level == 0 {
			state.handler = declClose
			state.roleNone = roleElementNone
		}
		return roleGroupCloseOpt
	case tokCloseParenPlus:
		state.level -= 1
		if state.level == 0 {
			state.handler = declClose
			state.roleNone = roleElementNone
		}
		return roleGroupClosePlus
	case tokComma:
		state.handler = element6
		return roleGroupSequence
	case tokOr:
		state.handler = element6
		return roleGroupChoice
	}
	return common(state, tok)
}

func condSect0(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleNone
	case tokName:
		if enc.nameMatchesASCII(b, ptr, end, "INCLUDE") {
			state.handler = condSect1
			return roleNone
		}
		if enc.nameMatchesASCII(b, ptr, end, "IGNORE") {
			state.handler = condSect2
			return roleNone
		}
		break
	}
	return common(state, tok)
}

func condSect1(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleNone
	case tokOpenBracket:
		state.handler = externalSubset1
		state.includeLevel += 1
		return roleNone
	}
	return common(state, tok)
}

func condSect2(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return roleNone
	case tokOpenBracket:
		state.handler = externalSubset1
		return roleIgnoreSect
	}
	return common(state, tok)
}

func declClose(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	switch tok {
	case tokPrologS:
		return state.roleNone
	case tokDeclClose:
		setTopLevel(state)
		return state.roleNone
	}
	return common(state, tok)
}

func prologError(state *roleState, tok int, b []byte, ptr, end int, enc *encoding) int {
	return roleNone
}

func common(state *roleState, tok int) int {
	if !state.documentEntity && tok == tokParamEntityRef {
		return roleInnerParamEntityRef
	}
	state.handler = prologError
	return roleError
}
