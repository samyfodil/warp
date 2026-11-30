package expat

// The prolog half of xmlparse.c: the prolog and external entity processors, doProlog, the epilog,
// internal entities, attribute and entity values, attribute ids and prefixes, the context string of
// an external entity parser, the DTD copy, content model scaffolding, and the billion laughs
// accounting.

import "unsafe"

// scan is XmlTok as the parser sees it: next is s where the tokenizer leaves *nextTokPtr unset.
func scan(enc *encoding, state int, b []byte, s, end int) (int, int) {
	tok, next := enc.tok(state, b, s, end)
	switch {
	case tok == tokNone, tok == tokPartial, tok == tokPartialChar, tok == tokTrailingCR, tok == tokTrailingRsqb:
		next = s
	case tok < 0 && tok != -tokPrologS:
		next = s
	}
	return tok, next
}

func scanLiteral(enc *encoding, literalType int, b []byte, s, end int) (int, int) {
	tok, next := enc.literalTok(literalType, b, s, end)
	switch tok {
	case tokNone, tokPartial, tokPartialChar, tokTrailingCR:
		next = s
	}
	return tok, next
}

func prologInitProcessor(p *Parser, s, end int, nextPtr *int) Error {
	if result := p.initializeEncoding(); result != ErrorNone {
		return result
	}
	p.processor = prologProcessor
	return prologProcessor(p, s, end, nextPtr)
}

func externalParEntInitProcessor(p *Parser, s, end int, nextPtr *int) Error {
	if result := p.initializeEncoding(); result != ErrorNone {
		return result
	}
	// XML_Parse(Buffer) has been called, so the external parameter entity counts as read.
	p.dtd.paramEntityRead = true
	if p.prologState.inEntityValue {
		p.processor = entityValueInitProcessor
		return entityValueInitProcessor(p, s, end, nextPtr)
	}
	p.processor = externalParEntProcessor
	return externalParEntProcessor(p, s, end, nextPtr)
}

func entityValueInitProcessor(p *Parser, s, end int, nextPtr *int) Error {
	start := s
	p.eventPtr = start
	for {
		tok, next := scan(p.encoding, prologState, p.buffer, start, end)
		// Except for a BOM, these bytes are accounted later, in storeEntityValue and processXmlDecl.
		p.eventEndPtr = next
		if tok <= 0 {
			if !p.parsingStatus.FinalBuffer && tok != tokInvalid {
				*nextPtr = s
				return ErrorNone
			}
			switch tok {
			case tokInvalid:
				return ErrorInvalidToken
			case tokPartial:
				return ErrorUnclosedToken
			case tokPartialChar:
				return ErrorPartialChar
			}
			// the end of the entity value: store it now
			return p.storeEntityValue(p.encoding, p.buffer, s, end, accountDirect)
		} else if tok == tokXMLDecl {
			if result := p.processXmlDecl(false, start, next); result != ErrorNone {
				return result
			}
			// The parser cannot be suspended here: a parameter entity parsing handler that tried
			// would have failed. It can be aborted.
			if p.parsingStatus.Parsing == Finished {
				return ErrorAborted
			}
			*nextPtr = next
			// stop scanning for a text declaration: we found one
			p.processor = entityValueProcessor
			return entityValueProcessor(p, next, end, nextPtr)
		} else if tok == tokBOM {
			// The tokenizer has set the encoding from the BOM; consume it, or a second call would
			// see a second, invalid BOM.
			if !p.accountingDiffTolerated(tok, s, next, accountDirect) {
				return ErrorAmplificationLimitBreach
			}
			*nextPtr = next
			s = next
		} else if tok == tokInstanceStart {
			// what might be a normal tag, but not a declaration: not legal in a DTD
			*nextPtr = next
			return ErrorSyntax
		}
		start = next
		p.eventPtr = start
	}
}

func externalParEntProcessor(p *Parser, s, end int, nextPtr *int) Error {
	tok, next := scan(p.encoding, prologState, p.buffer, s, end)
	if tok <= 0 {
		if !p.parsingStatus.FinalBuffer && tok != tokInvalid {
			*nextPtr = s
			return ErrorNone
		}
		switch tok {
		case tokInvalid:
			return ErrorInvalidToken
		case tokPartial:
			return ErrorUnclosedToken
		case tokPartialChar:
			return ErrorPartialChar
		}
	} else if tok == tokBOM {
		// doProlog does not accept a BOM in an external subset: skip it, accounting for its bytes.
		if !p.accountingDiffTolerated(tok, s, next, accountDirect) {
			return ErrorAmplificationLimitBreach
		}
		s = next
		tok, next = scan(p.encoding, prologState, p.buffer, s, end)
	}
	p.processor = prologProcessor
	return p.doProlog(p.encoding, p.buffer, s, end, tok, next, nextPtr, !p.parsingStatus.FinalBuffer, true, accountDirect)
}

func entityValueProcessor(p *Parser, s, end int, nextPtr *int) Error {
	start := s
	enc := p.encoding
	for {
		tok, next := scan(enc, prologState, p.buffer, start, end)
		// These bytes are accounted later, in storeEntityValue.
		if tok <= 0 {
			if !p.parsingStatus.FinalBuffer && tok != tokInvalid {
				*nextPtr = s
				return ErrorNone
			}
			switch tok {
			case tokInvalid:
				return ErrorInvalidToken
			case tokPartial:
				return ErrorUnclosedToken
			case tokPartialChar:
				return ErrorPartialChar
			}
			return p.storeEntityValue(enc, p.buffer, s, end, accountDirect)
		}
		start = next
	}
}

func prologProcessor(p *Parser, s, end int, nextPtr *int) Error {
	tok, next := scan(p.encoding, prologState, p.buffer, s, end)
	return p.doProlog(p.encoding, p.buffer, s, end, tok, next, nextPtr, !p.parsingStatus.FinalBuffer, true, accountDirect)
}

const externalSubsetName = "#"

// isEnumType is whether an attribute type built so far is an enumeration or NOTATION: "(..." or
// "NO...".
func isEnumType(t string) bool {
	return len(t) > 0 && t[0] == '(' || len(t) > 1 && t[0] == 'N' && t[1] == 'O'
}

func (p *Parser) doProlog(enc *encoding, b []byte, s, end, tok, next int, nextPtr *int, haveMore, allowClosingDoctype bool, account int) Error {
	d := p.dtd
	eventPP, eventEndPP := p.eventPtrs(enc)
	var quant ContentQuant
	for {
		handleDefault := true
		*eventPP = s
		*eventEndPP = next
		if tok <= 0 {
			if haveMore && tok != tokInvalid {
				*nextPtr = s
				return ErrorNone
			}
			switch tok {
			case tokInvalid:
				*eventPP = next
				return ErrorInvalidToken
			case tokPartial:
				return ErrorUnclosedToken
			case tokPartialChar:
				return ErrorPartialChar
			case -tokPrologS:
				tok = -tok
			case tokNone:
				// for an internal PE not referenced between declarations
				if enc != p.encoding && !p.openInternalEntities.betweenDecl {
					*nextPtr = s
					return ErrorNone
				}
				// WFC: PE Between Declarations: a PE must contain complete markup, internal ones too
				// when referenced between declarations.
				if p.isParamEntity || enc != p.encoding {
					if p.prologState.tokenRole(tokNone, b, end, end, enc) == roleError {
						return ErrorIncompletePE
					}
					*nextPtr = s
					return ErrorNone
				}
				return ErrorNoElements
			default:
				tok = -tok
				next = end
			}
		}
		role := p.prologState.tokenRole(tok, b, s, next, enc)
		switch role {
		case roleInstanceStart, roleXMLDecl, roleTextDecl:
			// accounted in contentProcessor and processXmlDecl
		default:
			if !p.accountingDiffTolerated(tok, s, next, account) {
				return ErrorAmplificationLimitBreach
			}
		}
		switch role {
		case roleXMLDecl:
			if result := p.processXmlDecl(false, s, next); result != ErrorNone {
				return result
			}
			enc = p.encoding
			handleDefault = false
		case roleDoctypeName:
			if p.StartDoctypeDeclHandler != nil {
				p.doctypeName = strp(p.tempPool.store(enc, b, s, next))
				p.doctypePubid = nil
				handleDefault = false
			}
			p.doctypeSysid = nil // always initialized to NULL
		case roleDoctypeInternalSubset:
			if p.StartDoctypeDeclHandler != nil {
				p.StartDoctypeDeclHandler(*p.doctypeName, p.doctypeSysid, p.doctypePubid, true)
				p.doctypeName = nil
				p.tempPool.clear()
				handleDefault = false
			}
		case roleTextDecl:
			if result := p.processXmlDecl(true, s, next); result != ErrorNone {
				return result
			}
			enc = p.encoding
			handleDefault = false
		case roleDoctypePublicId, roleEntityPublicId:
			alreadyChecked := false
			if role == roleDoctypePublicId {
				p.useForeignDTD = false
				p.declEntity, _ = d.paramEntities.lookup(externalSubsetName, func() *entity { return &entity{name: externalSubsetName} })
				d.hasParamEntityRefs = true
				if p.StartDoctypeDeclHandler != nil {
					ok, bad := enc.isPublicId(b, s, next)
					if !ok {
						*eventPP = bad
						return ErrorPublicID
					}
					p.tempPool.appendEnc(enc, b, s+enc.minBPC, next-enc.minBPC)
					p.doctypePubid = strp(string(normalizePublicId(p.tempPool.cur)))
					p.tempPool.discard()
					handleDefault = false
					alreadyChecked = true
				}
			}
			if !alreadyChecked {
				ok, bad := enc.isPublicId(b, s, next)
				if !ok {
					*eventPP = bad
					return ErrorPublicID
				}
			}
			if d.keepProcessing && p.declEntity != nil {
				d.pool.appendEnc(enc, b, s+enc.minBPC, next-enc.minBPC)
				p.declEntity.publicID = strp(string(normalizePublicId(d.pool.cur)))
				d.pool.discard()
				// Don't suppress the default handler when coming from roleDoctypePublicId.
				if p.EntityDeclHandler != nil && role == roleEntityPublicId {
					handleDefault = false
				}
			}
		case roleDoctypeClose:
			if !allowClosingDoctype {
				// a doctype must not close inside an expanded parameter entity
				return ErrorInvalidToken
			}
			if p.doctypeName != nil {
				p.StartDoctypeDeclHandler(*p.doctypeName, p.doctypeSysid, p.doctypePubid, false)
				p.tempPool.clear()
				handleDefault = false
			}
			// doctypeSysid is set after roleDoctypeSystemId even without a StartDoctypeDeclHandler,
			// marking an external subset.
			if p.doctypeSysid != nil || p.useForeignDTD {
				hadParamEntityRefs := d.hasParamEntityRefs
				d.hasParamEntityRefs = true
				if p.paramEntityParsing != ParamEntityParsingNever && p.ExternalEntityRefHandler != nil {
					e, _ := d.paramEntities.lookup(externalSubsetName, func() *entity { return &entity{name: externalSubsetName} })
					if p.useForeignDTD {
						e.base = p.curBase
					}
					d.paramEntityRead = false
					if !p.ExternalEntityRefHandler(nil, e.base, e.systemID, e.publicID) {
						return ErrorExternalEntityHandling
					}
					if d.paramEntityRead {
						if !d.standalone && p.NotStandaloneHandler != nil && !p.NotStandaloneHandler() {
							return ErrorNotStandalone
						}
					} else if p.doctypeSysid == nil {
						// Not reading the foreign DTD means there is no external subset.
						d.hasParamEntityRefs = hadParamEntityRefs
					}
				}
				p.useForeignDTD = false
			}
			if p.EndDoctypeDeclHandler != nil {
				p.EndDoctypeDeclHandler()
				handleDefault = false
			}
		case roleInstanceStart:
			// Without a DOCTYPE declaration this is the last chance to read the foreign DTD.
			if p.useForeignDTD {
				hadParamEntityRefs := d.hasParamEntityRefs
				d.hasParamEntityRefs = true
				if p.paramEntityParsing != ParamEntityParsingNever && p.ExternalEntityRefHandler != nil {
					e, _ := d.paramEntities.lookup(externalSubsetName, func() *entity { return &entity{name: externalSubsetName} })
					e.base = p.curBase
					d.paramEntityRead = false
					if !p.ExternalEntityRefHandler(nil, e.base, e.systemID, e.publicID) {
						return ErrorExternalEntityHandling
					}
					if d.paramEntityRead {
						if !d.standalone && p.NotStandaloneHandler != nil && !p.NotStandaloneHandler() {
							return ErrorNotStandalone
						}
					} else {
						d.hasParamEntityRefs = hadParamEntityRefs
					}
				}
			}
			p.processor = contentProcessor
			return contentProcessor(p, s, end, nextPtr)
		case roleAttlistElementName:
			p.declElementType = p.getElementType(enc, b, s, next)
			if d.keepProcessing && p.AttlistDeclHandler != nil {
				handleDefault = false
			}
		case roleAttributeName:
			p.declAttributeID = p.getAttributeID(enc, b, s, next)
			p.declAttributeIsCdata = false
			p.declAttributeType = nil
			p.declAttributeIsID = false
			if d.keepProcessing && p.AttlistDeclHandler != nil {
				handleDefault = false
			}
		case roleAttributeTypeCdata, roleAttributeTypeId, roleAttributeTypeIdref, roleAttributeTypeIdrefs,
			roleAttributeTypeEntity, roleAttributeTypeEntities, roleAttributeTypeNmtoken, roleAttributeTypeNmtokens:
			switch role {
			case roleAttributeTypeCdata:
				p.declAttributeIsCdata = true
			case roleAttributeTypeId:
				p.declAttributeIsID = true
			}
			p.declAttributeType = strp(attributeTypes[role-roleAttributeTypeCdata])
			if d.keepProcessing && p.AttlistDeclHandler != nil {
				handleDefault = false
			}
		case roleAttributeEnumValue, roleAttributeNotationValue:
			if d.keepProcessing && p.AttlistDeclHandler != nil {
				var pfx string
				switch {
				case p.declAttributeType != nil:
					pfx = "|"
				case role == roleAttributeNotationValue:
					pfx = "NOTATION("
				default:
					pfx = "("
				}
				p.tempPool.appendString(pfx)
				p.tempPool.appendEnc(enc, b, s, next)
				p.declAttributeType = strp(p.tempPool.start())
				handleDefault = false
			}
		case roleImpliedAttributeValue, roleRequiredAttributeValue:
			if d.keepProcessing {
				p.defineAttribute(p.declElementType, p.declAttributeID, p.declAttributeIsCdata, p.declAttributeIsID, nil)
				if p.AttlistDeclHandler != nil && p.declAttributeType != nil {
					if isEnumType(*p.declAttributeType) {
						p.tempPool.appendByte(')')
						p.declAttributeType = strp(p.tempPool.finish())
					}
					*eventEndPP = s
					p.AttlistDeclHandler(p.declElementType.name, p.declAttributeID.name, *p.declAttributeType, nil, role == roleRequiredAttributeValue)
					handleDefault = false
				}
			}
			p.tempPool.clear()
		case roleDefaultAttributeValue, roleFixedAttributeValue:
			if d.keepProcessing {
				if result := p.storeAttributeValue(enc, b, p.declAttributeIsCdata, s+enc.minBPC, next-enc.minBPC, &d.pool, accountNone); result != ErrorNone {
					return result
				}
				attVal := d.pool.finish()
				// ID attributes aren't allowed to have a default
				p.defineAttribute(p.declElementType, p.declAttributeID, p.declAttributeIsCdata, false, &attVal)
				if p.AttlistDeclHandler != nil && p.declAttributeType != nil {
					if isEnumType(*p.declAttributeType) {
						p.tempPool.appendByte(')')
						p.declAttributeType = strp(p.tempPool.finish())
					}
					*eventEndPP = s
					p.AttlistDeclHandler(p.declElementType.name, p.declAttributeID.name, *p.declAttributeType, &attVal, role == roleFixedAttributeValue)
					p.tempPool.clear()
					handleDefault = false
				}
			}
		case roleEntityValue:
			if d.keepProcessing {
				// This stores the replacement text in declEntity.text.
				result := p.storeEntityValue(enc, b, s+enc.minBPC, next-enc.minBPC, accountNone)
				if p.declEntity != nil {
					p.declEntity.text = append([]byte{}, d.entityValuePool.cur...)
					d.held += len(p.declEntity.text)
					d.entityValuePool.discard()
					if p.EntityDeclHandler != nil {
						*eventEndPP = s
						v := string(p.declEntity.text)
						p.EntityDeclHandler(p.declEntity.name, p.declEntity.isParam, &v, p.curBase, nil, nil, nil)
						handleDefault = false
					}
				} else {
					d.entityValuePool.discard()
				}
				if result != ErrorNone {
					return result
				}
			}
		case roleDoctypeSystemId, roleEntitySystemId:
			if role == roleDoctypeSystemId {
				p.useForeignDTD = false
				d.hasParamEntityRefs = true
				if p.StartDoctypeDeclHandler != nil {
					p.doctypeSysid = strp(p.tempPool.store(enc, b, s+enc.minBPC, next-enc.minBPC))
					handleDefault = false
				} else {
					// externalSubsetName makes doctypeSysid non-NULL without a StartDoctypeDeclHandler
					p.doctypeSysid = strp(externalSubsetName)
				}
				if !d.standalone && p.paramEntityParsing == ParamEntityParsingNever && p.NotStandaloneHandler != nil && !p.NotStandaloneHandler() {
					return ErrorNotStandalone
				}
				if p.declEntity == nil {
					p.declEntity, _ = d.paramEntities.lookup(externalSubsetName, func() *entity { return &entity{name: externalSubsetName} })
					p.declEntity.publicID = nil
				}
			}
			if d.keepProcessing && p.declEntity != nil {
				p.declEntity.systemID = strp(d.pool.store(enc, b, s+enc.minBPC, next-enc.minBPC))
				p.declEntity.base = p.curBase
				// Don't suppress the default handler when coming from roleDoctypeSystemId.
				if p.EntityDeclHandler != nil && role == roleEntitySystemId {
					handleDefault = false
				}
			}
		case roleEntityComplete:
			if d.keepProcessing && p.declEntity != nil && p.EntityDeclHandler != nil {
				*eventEndPP = s
				e := p.declEntity
				p.EntityDeclHandler(e.name, e.isParam, nil, e.base, e.systemID, e.publicID, nil)
				handleDefault = false
			}
		case roleEntityNotationName:
			if d.keepProcessing && p.declEntity != nil {
				e := p.declEntity
				e.notation = strp(d.pool.store(enc, b, s, next))
				if p.UnparsedEntityDeclHandler != nil {
					*eventEndPP = s
					p.UnparsedEntityDeclHandler(e.name, e.base, e.systemID, e.publicID, *e.notation)
					handleDefault = false
				} else if p.EntityDeclHandler != nil {
					*eventEndPP = s
					p.EntityDeclHandler(e.name, false, nil, e.base, e.systemID, e.publicID, e.notation)
					handleDefault = false
				}
			}
		case roleGeneralEntityName, roleParamEntityName:
			if role == roleGeneralEntityName && enc.predefinedEntityName(b, s, next) != 0 {
				p.declEntity = nil
				break
			}
			if d.keepProcessing {
				name := d.pool.store(enc, b, s, next)
				tbl := &d.generalEntities
				if role == roleParamEntityName {
					tbl = &d.paramEntities
				}
				e, created := tbl.lookup(name, func() *entity { return &entity{name: name} })
				if !created {
					p.declEntity = nil
				} else {
					p.declEntity = e
					e.publicID = nil
					e.isParam = role == roleParamEntityName
					// With a parent parser or inside an internal parameter entity, the declaration
					// is not "internal".
					e.isInternal = !(p.parentParser != nil || p.openInternalEntities != nil)
					if p.EntityDeclHandler != nil {
						handleDefault = false
					}
				}
			} else {
				p.declEntity = nil
			}
		case roleNotationName:
			p.declNotationPublicID = nil
			p.declNotationName = nil
			if p.NotationDeclHandler != nil {
				p.declNotationName = strp(p.tempPool.store(enc, b, s, next))
				handleDefault = false
			}
		case roleNotationPublicId:
			ok, bad := enc.isPublicId(b, s, next)
			if !ok {
				*eventPP = bad
				return ErrorPublicID
			}
			if p.declNotationName != nil { // NotationDeclHandler is set
				p.tempPool.appendEnc(enc, b, s+enc.minBPC, next-enc.minBPC)
				p.declNotationPublicID = strp(string(normalizePublicId(p.tempPool.cur)))
				p.tempPool.discard()
				handleDefault = false
			}
		case roleNotationSystemId:
			if p.declNotationName != nil && p.NotationDeclHandler != nil {
				systemID := p.tempPool.store(enc, b, s+enc.minBPC, next-enc.minBPC)
				*eventEndPP = s
				p.NotationDeclHandler(*p.declNotationName, p.curBase, &systemID, p.declNotationPublicID)
				handleDefault = false
			}
			p.tempPool.clear()
		case roleNotationNoSystemId:
			if p.declNotationPublicID != nil && p.NotationDeclHandler != nil {
				*eventEndPP = s
				p.NotationDeclHandler(*p.declNotationName, p.curBase, nil, p.declNotationPublicID)
				handleDefault = false
			}
			p.tempPool.clear()
		case roleError:
			switch tok {
			case tokParamEntityRef:
				// PE references in the internal subset are not allowed within declarations.
				return ErrorParamEntityRef
			case tokXMLDecl:
				return ErrorMisplacedXMLPI
			}
			return ErrorSyntax
		case roleIgnoreSect:
			if p.defaultHandler != nil {
				p.reportDefault(enc, b, s, next)
			}
			handleDefault = false
			result, closed := p.doIgnoreSection(enc, b, &next, end, nextPtr, haveMore)
			if result != ErrorNone {
				return result
			} else if !closed {
				p.processor = ignoreSectionProcessor
				return result
			}
		case roleGroupOpen:
			for int(p.prologState.level) >= len(p.groupConnector) {
				p.groupConnector = append(p.groupConnector, make([]byte, max(32, len(p.groupConnector)))...)
			}
			p.groupConnector[p.prologState.level] = 0
			if d.inEldecl {
				myindex := p.nextScaffoldPart()
				for d.scaffLevel >= len(d.scaffIndex) {
					d.scaffIndex = append(d.scaffIndex, 0)
				}
				d.scaffIndex[d.scaffLevel] = myindex
				d.scaffLevel++
				d.scaffold[myindex].typ = CTypeSeq
				if p.ElementDeclHandler != nil {
					handleDefault = false
				}
			}
		case roleGroupSequence:
			if p.groupConnector[p.prologState.level] == '|' {
				return ErrorSyntax
			}
			p.groupConnector[p.prologState.level] = ','
			if d.inEldecl && p.ElementDeclHandler != nil {
				handleDefault = false
			}
		case roleGroupChoice:
			if p.groupConnector[p.prologState.level] == ',' {
				return ErrorSyntax
			}
			if d.inEldecl && p.groupConnector[p.prologState.level] == 0 && d.scaffold[d.scaffIndex[d.scaffLevel-1]].typ != CTypeMixed {
				d.scaffold[d.scaffIndex[d.scaffLevel-1]].typ = CTypeChoice
				if p.ElementDeclHandler != nil {
					handleDefault = false
				}
			}
			p.groupConnector[p.prologState.level] = '|'
		case roleParamEntityRef, roleInnerParamEntityRef:
			d.hasParamEntityRefs = true
			if p.paramEntityParsing == ParamEntityParsingNever {
				d.keepProcessing = d.standalone
			} else {
				name := d.pool.store(enc, b, s+enc.minBPC, next-enc.minBPC)
				e := d.paramEntities.get(name)
				// First determine whether a check for an existing declaration is needed; if so check
				// that the entity exists and is internal, else call the skipped entity handler.
				var check bool
				if d.standalone {
					check = p.openInternalEntities == nil
				} else {
					check = !d.hasParamEntityRefs
				}
				if p.prologState.documentEntity && check {
					if e == nil {
						return ErrorUndefinedEntity
					} else if !e.isInternal {
						return ErrorEntityDeclaredInPE
					}
				} else if e == nil {
					d.keepProcessing = d.standalone
					// skipped entities cannot be reported in declarations
					if role == roleParamEntityRef && p.SkippedEntityHandler != nil {
						p.SkippedEntityHandler(name, true)
						handleDefault = false
					}
					break
				}
				if e.open {
					return ErrorRecursiveEntityRef
				}
				if e.text != nil {
					if result := p.processInternalEntity(e, role == roleParamEntityRef); result != ErrorNone {
						return result
					}
					handleDefault = false
					break
				}
				if p.ExternalEntityRefHandler != nil {
					d.paramEntityRead = false
					e.open = true
					p.entityTrackingOnOpen()
					if !p.ExternalEntityRefHandler(nil, e.base, e.systemID, e.publicID) {
						p.entityTrackingOnClose()
						e.open = false
						return ErrorExternalEntityHandling
					}
					p.entityTrackingOnClose()
					e.open = false
					handleDefault = false
					if !d.paramEntityRead {
						d.keepProcessing = d.standalone
						break
					}
				} else {
					d.keepProcessing = d.standalone
					break
				}
			}
			if !d.standalone && p.NotStandaloneHandler != nil && !p.NotStandaloneHandler() {
				return ErrorNotStandalone
			}
		case roleElementName:
			if p.ElementDeclHandler != nil {
				p.declElementType = p.getElementType(enc, b, s, next)
				d.scaffLevel = 0
				d.scaffCount = 0
				d.inEldecl = true
				handleDefault = false
			}
		case roleContentAny, roleContentEmpty:
			if d.inEldecl {
				if p.ElementDeclHandler != nil {
					content := &Content{Quant: CQuantNone, Type: CTypeEmpty}
					if role == roleContentAny {
						content.Type = CTypeAny
					}
					*eventEndPP = s
					p.ElementDeclHandler(p.declElementType.name, content)
					handleDefault = false
				}
				d.inEldecl = false
			}
		case roleContentPcdata:
			if d.inEldecl {
				d.scaffold[d.scaffIndex[d.scaffLevel-1]].typ = CTypeMixed
				if p.ElementDeclHandler != nil {
					handleDefault = false
				}
			}
		case roleContentElement, roleContentElementOpt, roleContentElementRep, roleContentElementPlus:
			quant = [...]ContentQuant{CQuantNone, CQuantRep, CQuantOpt, CQuantPlus}[role-roleContentElement]
			if d.inEldecl {
				nxt := next
				if quant != CQuantNone {
					nxt = next - enc.minBPC
				}
				myindex := p.nextScaffoldPart()
				d.scaffold[myindex].typ = CTypeName
				d.scaffold[myindex].quant = quant
				el := p.getElementType(enc, b, s, nxt)
				d.scaffold[myindex].name = el.name
				d.contentStringLen += uint(len(el.name) + 1)
				if p.ElementDeclHandler != nil {
					handleDefault = false
				}
			}
		case roleGroupClose, roleGroupCloseRep, roleGroupCloseOpt, roleGroupClosePlus:
			quant = [...]ContentQuant{CQuantNone, CQuantRep, CQuantOpt, CQuantPlus}[role-roleGroupClose]
			if d.inEldecl {
				if p.ElementDeclHandler != nil {
					handleDefault = false
				}
				d.scaffLevel--
				d.scaffold[d.scaffIndex[d.scaffLevel]].quant = quant
				if d.scaffLevel == 0 {
					if !handleDefault {
						model := p.buildModel()
						*eventEndPP = s
						p.ElementDeclHandler(p.declElementType.name, model)
					}
					d.inEldecl = false
					d.contentStringLen = 0
				}
			}
		case rolePI:
			p.reportProcessingInstruction(enc, b, s, next)
			handleDefault = false
		case roleComment:
			p.reportComment(enc, b, s, next)
			handleDefault = false
		case roleNone:
			if tok == tokBOM {
				handleDefault = false
			}
		case roleDoctypeNone:
			if p.StartDoctypeDeclHandler != nil {
				handleDefault = false
			}
		case roleEntityNone:
			if d.keepProcessing && p.EntityDeclHandler != nil {
				handleDefault = false
			}
		case roleNotationNone:
			if p.NotationDeclHandler != nil {
				handleDefault = false
			}
		case roleAttlistNone:
			if d.keepProcessing && p.AttlistDeclHandler != nil {
				handleDefault = false
			}
		case roleElementNone:
			if p.ElementDeclHandler != nil {
				handleDefault = false
			}
		}
		if handleDefault && p.defaultHandler != nil {
			p.reportDefault(enc, b, s, next)
		}
		p.account()
		switch p.parsingStatus.Parsing {
		case Suspended:
			*nextPtr = next
			return ErrorNone
		case Finished:
			return ErrorAborted
		}
		s = next
		tok, next = scan(enc, prologState, b, s, end)
	}
}

func epilogProcessor(p *Parser, s, end int, nextPtr *int) Error {
	p.processor = epilogProcessor
	p.eventPtr = s
	for {
		tok, next := scan(p.encoding, prologState, p.buffer, s, end)
		if !p.accountingDiffTolerated(tok, s, next, accountDirect) {
			return ErrorAmplificationLimitBreach
		}
		p.eventEndPtr = next
		switch tok {
		case -tokPrologS:
			// a partial line break: it might be the last token
			if p.defaultHandler != nil {
				p.reportDefault(p.encoding, p.buffer, s, next)
				if p.parsingStatus.Parsing == Finished {
					return ErrorAborted
				}
			}
			*nextPtr = next
			return ErrorNone
		case tokNone:
			*nextPtr = s
			return ErrorNone
		case tokPrologS:
			if p.defaultHandler != nil {
				p.reportDefault(p.encoding, p.buffer, s, next)
			}
		case tokPI:
			p.reportProcessingInstruction(p.encoding, p.buffer, s, next)
		case tokComment:
			p.reportComment(p.encoding, p.buffer, s, next)
		case tokInvalid:
			p.eventPtr = next
			return ErrorInvalidToken
		case tokPartial:
			if !p.parsingStatus.FinalBuffer {
				*nextPtr = s
				return ErrorNone
			}
			return ErrorUnclosedToken
		case tokPartialChar:
			if !p.parsingStatus.FinalBuffer {
				*nextPtr = s
				return ErrorNone
			}
			return ErrorPartialChar
		default:
			return ErrorJunkAfterDocElement
		}
		s = next
		p.eventPtr = s
		p.account()
		switch p.parsingStatus.Parsing {
		case Suspended:
			*nextPtr = next
			return ErrorNone
		case Finished:
			return ErrorAborted
		}
	}
}

func (p *Parser) processInternalEntity(e *entity, betweenDecl bool) Error {
	var oe *openInternalEntity
	if p.freeInternalEntities != nil {
		oe = p.freeInternalEntities
		p.freeInternalEntities = oe.next
	} else {
		oe = &openInternalEntity{}
		p.held += int(unsafe.Sizeof(*oe))
	}
	e.open = true
	p.entityTrackingOnOpen()
	e.processed = 0
	oe.next = p.openInternalEntities
	p.openInternalEntities = oe
	oe.entity = e
	oe.startTagLevel = p.tagLevel
	oe.betweenDecl = betweenDecl
	oe.internalEventPtr = -1
	oe.internalEventEndPtr = -1
	text := e.text
	textEnd := len(text)
	next := 0
	var result Error
	if e.isParam {
		tok, tnext := scan(p.internalEncoding, prologState, text, 0, textEnd)
		next = tnext
		result = p.doProlog(p.internalEncoding, text, 0, textEnd, tok, tnext, &next, false, false, accountEntityExpansion)
	} else {
		result = p.doContent(p.tagLevel, p.internalEncoding, text, 0, textEnd, &next, false, accountEntityExpansion)
	}
	if result == ErrorNone {
		if textEnd != next && p.parsingStatus.Parsing == Suspended {
			e.processed = next
			p.processor = internalEntityProcessor
		} else if p.openInternalEntities.entity == e {
			p.entityTrackingOnClose()
			e.open = false
			p.openInternalEntities = oe.next
			// put oe back in the list of free instances
			oe.next = p.freeInternalEntities
			p.freeInternalEntities = oe
		}
	}
	return result
}

func internalEntityProcessor(p *Parser, s, end int, nextPtr *int) Error {
	oe := p.openInternalEntities
	if oe == nil {
		return ErrorUnexpectedState
	}
	e := oe.entity
	text := e.text
	textStart, textEnd := e.processed, len(text)
	next := textStart
	var result Error
	if e.isParam {
		tok, tnext := scan(p.internalEncoding, prologState, text, textStart, textEnd)
		next = tnext
		result = p.doProlog(p.internalEncoding, text, textStart, textEnd, tok, tnext, &next, false, true, accountEntityExpansion)
	} else {
		result = p.doContent(oe.startTagLevel, p.internalEncoding, text, textStart, textEnd, &next, false, accountEntityExpansion)
	}
	if result != ErrorNone {
		return result
	}
	if textEnd != next && p.parsingStatus.Parsing == Suspended {
		e.processed = next
		return result
	}
	p.entityTrackingOnClose()
	e.open = false
	p.openInternalEntities = oe.next
	oe.next = p.freeInternalEntities
	p.freeInternalEntities = oe
	// With more open entities, stop here and let the coming ResumeParser go on with entity content,
	// or it would be ignored altogether.
	if p.openInternalEntities != nil && p.parsingStatus.Parsing == Suspended {
		return ErrorNone
	}
	if e.isParam {
		p.processor = prologProcessor
		tok, tnext := scan(p.encoding, prologState, p.buffer, s, end)
		return p.doProlog(p.encoding, p.buffer, s, end, tok, tnext, nextPtr, !p.parsingStatus.FinalBuffer, true, accountDirect)
	}
	p.processor = contentProcessor
	// see externalEntityContentProcessor vs contentProcessor
	startTagLevel := 0
	if p.parentParser != nil {
		startTagLevel = 1
	}
	return p.doContent(startTagLevel, p.encoding, p.buffer, s, end, nextPtr, !p.parsingStatus.FinalBuffer, accountDirect)
}

// storeAttributeValue leaves the normalized value in pool.
func (p *Parser) storeAttributeValue(enc *encoding, b []byte, isCdata bool, ptr, end int, pool *stringPool, account int) Error {
	if result := p.appendAttributeValue(enc, b, isCdata, ptr, end, pool, account); result != ErrorNone {
		return result
	}
	if !isCdata && pool.length() > 0 && pool.lastChar() == 0x20 {
		pool.chop()
	}
	return ErrorNone
}

func (p *Parser) appendAttributeValue(enc *encoding, b []byte, isCdata bool, ptr, end int, pool *stringPool, account int) Error {
	d := p.dtd
	for {
		tok, next := scanLiteral(enc, attributeValueLiteral, b, ptr, end)
		if !p.accountingDiffTolerated(tok, ptr, next, account) {
			return ErrorAmplificationLimitBreach
		}
		switch tok {
		case tokNone:
			return ErrorNone
		case tokInvalid:
			if enc == p.encoding {
				p.eventPtr = next
			}
			return ErrorInvalidToken
		case tokPartial:
			if enc == p.encoding {
				p.eventPtr = ptr
			}
			return ErrorInvalidToken
		case tokCharRef:
			n := enc.charRefNumber(b, ptr)
			if n < 0 {
				if enc == p.encoding {
					p.eventPtr = ptr
				}
				return ErrorBadCharRef
			}
			if !isCdata && n == 0x20 && (pool.length() == 0 || pool.lastChar() == 0x20) {
				break
			}
			var buf [utf8EncodeMax]byte
			pool.cur = append(pool.cur, buf[:utf8Encode(n, buf[:])]...)
		case tokDataChars:
			pool.appendEnc(enc, b, ptr, next)
		case tokTrailingCR, tokAttributeValueS, tokDataNewline:
			if tok == tokTrailingCR {
				next = ptr + enc.minBPC
			}
			if !isCdata && (pool.length() == 0 || pool.lastChar() == 0x20) {
				break
			}
			pool.appendByte(0x20)
		case tokEntityRef:
			if ch := enc.predefinedEntityName(b, ptr+enc.minBPC, next-enc.minBPC); ch != 0 {
				// 4-6 characters of input replaced by 1: recorded unprotected.
				p.accountingDiffTolerated(tok, 0, 1, accountEntityExpansion)
				pool.appendByte(byte(ch))
				break
			}
			name := p.temp2Pool.store(enc, b, ptr+enc.minBPC, next-enc.minBPC)
			e := d.generalEntities.get(name)
			// First determine whether a check for an existing declaration is needed; if so, check that
			// the entity exists and is internal.
			var checkEntityDecl bool
			if pool == &d.pool { // called from the prolog
				if d.standalone {
					checkEntityDecl = p.prologState.documentEntity && p.openInternalEntities == nil
				} else {
					checkEntityDecl = p.prologState.documentEntity && !d.hasParamEntityRefs
				}
			} else { // called from content
				checkEntityDecl = !d.hasParamEntityRefs || d.standalone
			}
			if checkEntityDecl {
				if e == nil {
					return ErrorUndefinedEntity
				} else if !e.isInternal {
					return ErrorEntityDeclaredInPE
				}
			} else if e == nil {
				// A skipped entity cannot be reported here, nor the default handler called: it would be
				// out of sync with the start element handler.
				break
			}
			if e.open {
				if enc == p.encoding {
					p.eventPtr = ptr
				}
				return ErrorRecursiveEntityRef
			}
			if e.notation != nil {
				if enc == p.encoding {
					p.eventPtr = ptr
				}
				return ErrorBinaryEntityRef
			}
			if e.text == nil {
				if enc == p.encoding {
					p.eventPtr = ptr
				}
				return ErrorAttributeExternalEntityRef
			}
			e.open = true
			p.entityTrackingOnOpen()
			result := p.appendAttributeValue(p.internalEncoding, e.text, isCdata, 0, len(e.text), pool, accountEntityExpansion)
			p.entityTrackingOnClose()
			e.open = false
			if result != ErrorNone {
				return result
			}
		default:
			if enc == p.encoding {
				p.eventPtr = ptr
			}
			return ErrorUnexpectedState
		}
		ptr = next
	}
}

// storeEntityValue leaves the entity's replacement text in the DTD's entity value pool.
func (p *Parser) storeEntityValue(enc *encoding, b []byte, entityTextPtr, entityTextEnd int, account int) Error {
	d := p.dtd
	pool := &d.entityValuePool
	oldInEntityValue := p.prologState.inEntityValue
	p.prologState.inEntityValue = true
	defer func() { p.prologState.inEntityValue = oldInEntityValue }()
	for {
		tok, next := scanLiteral(enc, entityValueLiteral, b, entityTextPtr, entityTextEnd)
		if !p.accountingDiffTolerated(tok, entityTextPtr, next, account) {
			return ErrorAmplificationLimitBreach
		}
		switch tok {
		case tokParamEntityRef:
			if p.isParamEntity || enc != p.encoding {
				name := p.tempPool.store(enc, b, entityTextPtr+enc.minBPC, next-enc.minBPC)
				e := d.paramEntities.get(name)
				if e == nil {
					// not a well-formedness error: XML 1.0, WFC Entity Declared
					d.keepProcessing = d.standalone
					return ErrorNone
				}
				if e.open {
					if enc == p.encoding {
						p.eventPtr = entityTextPtr
					}
					return ErrorRecursiveEntityRef
				}
				if e.systemID != nil {
					if p.ExternalEntityRefHandler != nil {
						d.paramEntityRead = false
						e.open = true
						p.entityTrackingOnOpen()
						if !p.ExternalEntityRefHandler(nil, e.base, e.systemID, e.publicID) {
							p.entityTrackingOnClose()
							e.open = false
							return ErrorExternalEntityHandling
						}
						p.entityTrackingOnClose()
						e.open = false
						if !d.paramEntityRead {
							d.keepProcessing = d.standalone
						}
					} else {
						d.keepProcessing = d.standalone
					}
				} else {
					e.open = true
					p.entityTrackingOnOpen()
					result := p.storeEntityValue(p.internalEncoding, e.text, 0, len(e.text), accountEntityExpansion)
					p.entityTrackingOnClose()
					e.open = false
					if result != ErrorNone {
						return result
					}
				}
				break
			}
			// In the internal subset, PE references are not legal within markup declarations, entity
			// values among them.
			p.eventPtr = entityTextPtr
			return ErrorParamEntityRef
		case tokNone:
			return ErrorNone
		case tokEntityRef, tokDataChars:
			pool.appendEnc(enc, b, entityTextPtr, next)
		case tokTrailingCR, tokDataNewline:
			if tok == tokTrailingCR {
				next = entityTextPtr + enc.minBPC
			}
			pool.appendByte(0xA)
		case tokCharRef:
			n := enc.charRefNumber(b, entityTextPtr)
			if n < 0 {
				if enc == p.encoding {
					p.eventPtr = entityTextPtr
				}
				return ErrorBadCharRef
			}
			var buf [utf8EncodeMax]byte
			pool.cur = append(pool.cur, buf[:utf8Encode(n, buf[:])]...)
		case tokPartial:
			if enc == p.encoding {
				p.eventPtr = entityTextPtr
			}
			return ErrorInvalidToken
		case tokInvalid:
			if enc == p.encoding {
				p.eventPtr = next
			}
			return ErrorInvalidToken
		default:
			if enc == p.encoding {
				p.eventPtr = entityTextPtr
			}
			return ErrorUnexpectedState
		}
		entityTextPtr = next
	}
}

func (p *Parser) defineAttribute(t *elementType, attID *attributeID, isCdata, isID bool, value *string) {
	if value != nil || isID {
		// The handling of default attributes gets messed up by a default that duplicates a
		// non-default.
		for i := range t.defaultAtts {
			if attID == t.defaultAtts[i].id {
				return
			}
		}
		if isID && t.idAtt == nil && !attID.xmlns {
			t.idAtt = attID
		}
	}
	c := cap(t.defaultAtts)
	t.defaultAtts = append(t.defaultAtts, defaultAttribute{id: attID, value: value, isCdata: isCdata})
	p.dtd.held += (cap(t.defaultAtts) - c) * int(unsafe.Sizeof(defaultAttribute{}))
	if !isCdata {
		attID.maybeTokenized = true
	}
}

func (p *Parser) setElementTypePrefix(et *elementType) {
	d := p.dtd
	for i := 0; i < len(et.name); i++ {
		if et.name[i] == ':' {
			name := et.name[:i]
			et.prefix, _ = d.prefixes.lookup(name, func() *prefix { return &prefix{name: strp(name)} })
			return
		}
	}
}

func (p *Parser) getAttributeID(enc *encoding, b []byte, start, end int) *attributeID {
	d := p.dtd
	name := d.pool.store(enc, b, start, end)
	id, created := d.attributeIDs.lookup(name, func() *attributeID { return &attributeID{name: name} })
	if !created || !p.ns {
		return id
	}
	if len(name) >= 5 && name[:5] == "xmlns" && (len(name) == 5 || name[5] == ':') {
		if len(name) == 5 {
			id.prefix = &d.defaultPrefix
		} else {
			pn := name[6:]
			id.prefix, _ = d.prefixes.lookup(pn, func() *prefix { return &prefix{name: strp(pn)} })
		}
		id.xmlns = true
		return id
	}
	for i := 0; i < len(name); i++ {
		// attributes without a prefix are *not* in the default namespace
		if name[i] == ':' {
			pn := name[:i]
			id.prefix, _ = d.prefixes.lookup(pn, func() *prefix { return &prefix{name: strp(pn)} })
			break
		}
	}
	return id
}

const contextSep = 0x0C // ASCII_FF

// getContext is the context string an external entity parser is made with: the bindings in scope,
// then the open entities.
func (p *Parser) getContext() string {
	d := p.dtd
	pool := &p.tempPool
	needSep := false
	if bd := d.defaultPrefix.binding; bd != nil {
		pool.appendByte('=')
		n := len(bd.uri)
		if p.namespaceSeparator != 0 {
			n--
		}
		pool.cur = append(pool.cur, bd.uri[:n]...)
		needSep = true
	}
	for _, pfx := range d.prefixes.order {
		if pfx.binding == nil {
			continue
		}
		if needSep {
			pool.appendByte(contextSep)
		}
		pool.appendString(*pfx.name)
		pool.appendByte('=')
		n := len(pfx.binding.uri)
		if p.namespaceSeparator != 0 {
			n--
		}
		pool.cur = append(pool.cur, pfx.binding.uri[:n]...)
		needSep = true
	}
	for _, e := range d.generalEntities.order {
		if !e.open {
			continue
		}
		if needSep {
			pool.appendByte(contextSep)
		}
		pool.appendString(e.name)
		needSep = true
	}
	return pool.start()
}

func (p *Parser) setContext(context *string) bool {
	if context == nil {
		return false
	}
	d := p.dtd
	ctx := *context
	i := 0
	for i < len(ctx) {
		j := i
		for j < len(ctx) && ctx[j] != contextSep && ctx[j] != '=' {
			j++
		}
		if j == len(ctx) || ctx[j] == contextSep {
			if e := d.generalEntities.get(ctx[i:j]); e != nil {
				e.open = true
			}
			i = j + 1
			continue
		}
		// ctx[j] == '='
		var pfx *prefix
		if j == i {
			pfx = &d.defaultPrefix
		} else {
			pn := ctx[i:j]
			pfx, _ = d.prefixes.lookup(pn, func() *prefix { return &prefix{name: strp(pn)} })
		}
		k := j + 1
		for k < len(ctx) && ctx[k] != contextSep {
			k++
		}
		if p.addBinding(pfx, nil, ctx[j+1:k], &p.inheritedBindings) != ErrorNone {
			return false
		}
		i = k + 1
	}
	return true
}

// normalizePublicId collapses white space runs to one space and trims both ends.
func normalizePublicId(s []byte) []byte {
	out := s[:0]
	for _, c := range s {
		switch c {
		case 0x20, 0xD, 0xA:
			if len(out) > 0 && out[len(out)-1] != 0x20 {
				out = append(out, 0x20)
			}
		default:
			out = append(out, c)
		}
	}
	if len(out) > 0 && out[len(out)-1] == 0x20 {
		out = out[:len(out)-1]
	}
	return out
}

// dtdCopy deep copies oldDTD into newDTD, which is fresh, for an external entity parser.
func (p *Parser) dtdCopy(newDTD, oldDTD *dtd) {
	for _, oldP := range oldDTD.prefixes.order {
		name := *oldP.name
		newDTD.prefixes.lookup(name, func() *prefix { return &prefix{name: strp(name)} })
	}
	for _, oldA := range oldDTD.attributeIDs.order {
		name := oldA.name
		newA, _ := newDTD.attributeIDs.lookup(name, func() *attributeID { return &attributeID{name: name} })
		newA.maybeTokenized = oldA.maybeTokenized
		if oldA.prefix != nil {
			newA.xmlns = oldA.xmlns
			if oldA.prefix == &oldDTD.defaultPrefix {
				newA.prefix = &newDTD.defaultPrefix
			} else {
				newA.prefix = newDTD.prefixes.get(*oldA.prefix.name)
			}
		}
	}
	for _, oldE := range oldDTD.elementTypes.order {
		name := oldE.name
		newE, _ := newDTD.elementTypes.lookup(name, func() *elementType { return &elementType{name: name} })
		if oldE.idAtt != nil {
			newE.idAtt = newDTD.attributeIDs.get(oldE.idAtt.name)
		}
		if oldE.prefix != nil {
			newE.prefix = newDTD.prefixes.get(*oldE.prefix.name)
		}
		newE.defaultAtts = make([]defaultAttribute, len(oldE.defaultAtts))
		newDTD.held += len(oldE.defaultAtts) * int(unsafe.Sizeof(defaultAttribute{}))
		for i, da := range oldE.defaultAtts {
			newE.defaultAtts[i] = defaultAttribute{id: newDTD.attributeIDs.get(da.id.name), isCdata: da.isCdata, value: da.value}
		}
	}
	newDTD.held += copyEntityTable(&newDTD.generalEntities, &oldDTD.generalEntities)
	newDTD.held += copyEntityTable(&newDTD.paramEntities, &oldDTD.paramEntities)
	newDTD.paramEntityRead = oldDTD.paramEntityRead
	newDTD.keepProcessing = oldDTD.keepProcessing
	newDTD.hasParamEntityRefs = oldDTD.hasParamEntityRefs
	newDTD.standalone = oldDTD.standalone
	// The scaffolding is shared, not deep copied.
	newDTD.inEldecl = oldDTD.inEldecl
	newDTD.scaffold = oldDTD.scaffold
	newDTD.contentStringLen = oldDTD.contentStringLen
	newDTD.scaffLevel = oldDTD.scaffLevel
	newDTD.scaffIndex = oldDTD.scaffIndex
}

// copyEntityTable copies oldTable's entities into newTable, returning what their text holds.
func copyEntityTable(newTable, oldTable *table[entity]) (held int) {
	for _, oldE := range oldTable.order {
		name := oldE.name
		newE, _ := newTable.lookup(name, func() *entity { return &entity{name: name} })
		if oldE.systemID != nil {
			newE.systemID = oldE.systemID
			newE.base = oldE.base
			newE.publicID = oldE.publicID
		} else {
			newE.text = append([]byte{}, oldE.text...)
		}
		held += len(newE.text)
		newE.notation = oldE.notation
		newE.isParam = oldE.isParam
		newE.isInternal = oldE.isInternal
	}
	return held
}

func (p *Parser) nextScaffoldPart() int {
	d := p.dtd
	if d.scaffIndex == nil {
		d.scaffIndex = make([]int, max(len(p.groupConnector), 1))
	}
	if d.scaffCount >= len(d.scaffold) {
		d.scaffold = append(d.scaffold, make([]contentScaffold, max(32, len(d.scaffold)))...)
	}
	next := d.scaffCount
	d.scaffCount++
	me := &d.scaffold[next]
	if d.scaffLevel > 0 {
		parent := &d.scaffold[d.scaffIndex[d.scaffLevel-1]]
		if parent.lastchild != 0 {
			d.scaffold[parent.lastchild].nextsib = next
		}
		if parent.childcnt == 0 {
			parent.firstchild = next
		}
		parent.lastchild = next
		parent.childcnt++
	}
	me.firstchild, me.lastchild, me.childcnt, me.nextsib = 0, 0, 0, 0
	return next
}

// buildModel turns the scaffold into the content model tree, iteratively (a recursive build could
// be driven to stack exhaustion by a few megabytes of input).
func (p *Parser) buildModel() *Content {
	d := p.dtd
	nodes := make([]Content, d.scaffCount)
	src := make([]int, d.scaffCount)
	jobs := 1 // src[0] = 0, the root
	for dest := 0; dest < d.scaffCount; dest++ {
		sc := &d.scaffold[src[dest]]
		nodes[dest].Type = sc.typ
		nodes[dest].Quant = sc.quant
		if sc.typ == CTypeName {
			nodes[dest].Name = strp(sc.name)
			continue
		}
		first := jobs
		for i, cn := 0, sc.firstchild; i < sc.childcnt; i, cn = i+1, d.scaffold[cn].nextsib {
			src[jobs] = cn
			jobs++
		}
		nodes[dest].Children = nodes[first:jobs:jobs]
	}
	return &nodes[0]
}

func (p *Parser) getElementType(enc *encoding, b []byte, ptr, end int) *elementType {
	d := p.dtd
	name := d.pool.store(enc, b, ptr, end)
	et, created := d.elementTypes.lookup(name, func() *elementType { return &elementType{name: name} })
	if created {
		p.setElementTypePrefix(et)
	}
	return et
}

func (p *Parser) rootParser() *Parser {
	r := p
	for r.parentParser != nil {
		r = r.parentParser
	}
	return r
}

func (r *Parser) currentAmplification() float32 {
	out := r.accounting.countBytesDirect + r.accounting.countBytesIndirect
	if r.accounting.countBytesDirect == 0 {
		return 1.0
	}
	return float32(out) / float32(r.accounting.countBytesDirect)
}

// accountingDiffTolerated counts the bytes of a token toward the root parser's amplification and
// reports whether the factor is still tolerated.
func (p *Parser) accountingDiffTolerated(tok, before, after, account int) bool {
	switch tok {
	case tokInvalid, tokPartial, tokPartialChar, tokNone:
		return true
	}
	if account == accountNone {
		return true // these bytes have been accounted for already
	}
	root := p.rootParser()
	isDirect := account == accountDirect && p == root
	bytesMore := uint64(after - before)
	target := &root.accounting.countBytesIndirect
	if isDirect {
		target = &root.accounting.countBytesDirect
	}
	if *target > ^uint64(0)-bytesMore {
		return false
	}
	*target += bytesMore
	out := root.accounting.countBytesDirect + root.accounting.countBytesIndirect
	return out < root.accounting.activationThresholdBytes || root.currentAmplification() <= root.accounting.maximumAmplificationFactor
}

func (p *Parser) entityTrackingOnOpen() {
	s := &p.rootParser().entityStats
	s.countEverOpened++
	s.currentDepth++
	if s.currentDepth > s.maximumDepthSeen {
		s.maximumDepthSeen++
	}
}

func (p *Parser) entityTrackingOnClose() {
	p.rootParser().entityStats.currentDepth--
}
