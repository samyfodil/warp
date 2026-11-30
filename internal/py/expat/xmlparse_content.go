package expat

import (
	"math/rand/v2"
	"unsafe"
)

// The content half of xmlparse.c: the content processors, doContent and storeAtts, namespace bindings,
// CDATA and IGNORE sections, the XML declaration and the encoding it names, and the reporting helpers.

// stringPool is a STRING_POOL: the string being built; a finished one is a Go string of its own.
type stringPool struct {
	cur  []byte
	kept int // the length of the strings it finished, which a DTD's pools keep
}

func (s *stringPool) appendByte(c byte)     { s.cur = append(s.cur, c) }
func (s *stringPool) appendString(t string) { s.cur = append(s.cur, t...) }
func (s *stringPool) length() int           { return len(s.cur) }
func (s *stringPool) lastChar() byte        { return s.cur[len(s.cur)-1] }
func (s *stringPool) chop()                 { s.cur = s.cur[:len(s.cur)-1] }
func (s *stringPool) discard()              { s.cur = s.cur[:0] }
func (s *stringPool) clear()                { s.cur = s.cur[:0] }
func (s *stringPool) start() string         { return string(s.cur) }

func (s *stringPool) finish() string {
	t := string(s.cur)
	s.cur = s.cur[:0]
	s.kept += len(t)
	return t
}

// appendEnc is poolAppend: b[ptr:end] in enc, converted to UTF-8.
func (s *stringPool) appendEnc(enc *encoding, b []byte, ptr, end int) {
	s.cur = appendConverted(s.cur, enc, b, ptr, end)
}

// store is poolStoreString followed by poolFinish.
func (s *stringPool) store(enc *encoding, b []byte, ptr, end int) string {
	s.appendEnc(enc, b, ptr, end)
	return s.finish()
}

func appendConverted(dst []byte, enc *encoding, b []byte, ptr, end int) []byte {
	var tmp [256]byte
	for {
		from, n, res := enc.convert(b, ptr, end, tmp[:], 0)
		dst = append(dst, tmp[:n]...)
		ptr = from
		if res == convertCompleted || res == convertInputIncomplete {
			return dst
		}
	}
}

func generateHashSecretSalt() uint64 {
	for {
		if s := rand.Uint64(); s != 0 {
			return s
		}
	}
}

func strp(s string) *string { return &s }

// mustConvert is MUST_CONVERT: the encoding is not UTF-8, the internal one.
func mustConvert(enc *encoding) bool { return !enc.isUtf8 }

// eventPtrs are the event pointers for text in enc: the parser's for the document's encoding, the
// innermost open internal entity's for the internal encoding.
func (p *Parser) eventPtrs(enc *encoding) (*int, *int) {
	if enc == p.encoding {
		return &p.eventPtr, &p.eventEndPtr
	}
	return &p.openInternalEntities.internalEventPtr, &p.openInternalEntities.internalEventEndPtr
}

func contentProcessor(p *Parser, start, end int, endPtr *int) Error {
	return p.doContent(0, p.encoding, p.buffer, start, end, endPtr, !p.parsingStatus.FinalBuffer, accountDirect)
}

func externalEntityInitProcessor(p *Parser, start, end int, endPtr *int) Error {
	if result := p.initializeEncoding(); result != ErrorNone {
		return result
	}
	p.processor = externalEntityInitProcessor2
	return externalEntityInitProcessor2(p, start, end, endPtr)
}

func externalEntityInitProcessor2(p *Parser, start, end int, endPtr *int) Error {
	tok, next := p.encoding.tok(contentState, p.buffer, start, end)
	if tok == tokNone || tok == tokPartial || tok == tokPartialChar {
		next = start
	}
	switch tok {
	case tokBOM:
		if !p.accountingDiffTolerated(tok, start, next, accountDirect) {
			return ErrorAmplificationLimitBreach
		}
		// At the end of the buffer, externalEntityInitProcessor3 would pass control straight to
		// doContent without processing an XML text declaration.
		if next == end && !p.parsingStatus.FinalBuffer {
			*endPtr = next
			return ErrorNone
		}
		start = next
	case tokPartial:
		if !p.parsingStatus.FinalBuffer {
			*endPtr = start
			return ErrorNone
		}
		p.eventPtr = start
		return ErrorUnclosedToken
	case tokPartialChar:
		if !p.parsingStatus.FinalBuffer {
			*endPtr = start
			return ErrorNone
		}
		p.eventPtr = start
		return ErrorPartialChar
	}
	p.processor = externalEntityInitProcessor3
	return externalEntityInitProcessor3(p, start, end, endPtr)
}

func externalEntityInitProcessor3(p *Parser, start, end int, endPtr *int) Error {
	p.eventPtr = start
	tok, next := p.encoding.tok(contentState, p.buffer, start, end)
	if tok == tokNone || tok == tokPartial || tok == tokPartialChar {
		next = start
	}
	// These bytes are accounted later, in processXmlDecl and externalEntityContentProcessor.
	p.eventEndPtr = next
	switch tok {
	case tokXMLDecl:
		if result := p.processXmlDecl(true, start, next); result != ErrorNone {
			return result
		}
		switch p.parsingStatus.Parsing {
		case Suspended:
			*endPtr = next
			return ErrorNone
		case Finished:
			return ErrorAborted
		}
		start = next
	case tokPartial:
		if !p.parsingStatus.FinalBuffer {
			*endPtr = start
			return ErrorNone
		}
		return ErrorUnclosedToken
	case tokPartialChar:
		if !p.parsingStatus.FinalBuffer {
			*endPtr = start
			return ErrorNone
		}
		return ErrorPartialChar
	}
	p.processor = externalEntityContentProcessor
	p.tagLevel = 1
	return externalEntityContentProcessor(p, start, end, endPtr)
}

func externalEntityContentProcessor(p *Parser, start, end int, endPtr *int) Error {
	return p.doContent(1, p.encoding, p.buffer, start, end, endPtr, !p.parsingStatus.FinalBuffer, accountEntityExpansion)
}

// charData reports a newline or a character reference's UTF-8 as character data.
func (p *Parser) charData(s []byte) {
	p.CharacterDataHandler(s)
}

// doContent tokenizes content in b[s:end], in enc, which is the document's or the internal encoding.
func (p *Parser) doContent(startTagLevel int, enc *encoding, b []byte, s, end int, nextPtr *int, haveMore bool, account int) Error {
	d := p.dtd
	eventPP, eventEndPP := p.eventPtrs(enc)
	*eventPP = s
	for {
		tok, next := enc.tok(contentState, b, s, end)
		if tok == tokNone || tok == tokPartial || tok == tokPartialChar || tok == tokTrailingCR || tok == tokTrailingRsqb {
			next = s
		}
		accountAfter := next
		if tok == tokTrailingRsqb || tok == tokTrailingCR {
			if haveMore {
				accountAfter = s
			} else {
				accountAfter = end
			}
		}
		if !p.accountingDiffTolerated(tok, s, accountAfter, account) {
			return ErrorAmplificationLimitBreach
		}
		*eventEndPP = next
		switch tok {
		case tokTrailingCR:
			if haveMore {
				*nextPtr = s
				return ErrorNone
			}
			*eventEndPP = end
			if p.CharacterDataHandler != nil {
				p.charData([]byte{0xA})
			} else if p.defaultHandler != nil {
				p.reportDefault(enc, b, s, end)
			}
			if startTagLevel == 0 {
				return ErrorNoElements
			}
			if p.tagLevel != startTagLevel {
				return ErrorAsyncEntity
			}
			*nextPtr = end
			return ErrorNone
		case tokNone:
			if haveMore {
				*nextPtr = s
				return ErrorNone
			}
			if startTagLevel > 0 {
				if p.tagLevel != startTagLevel {
					return ErrorAsyncEntity
				}
				*nextPtr = s
				return ErrorNone
			}
			return ErrorNoElements
		case tokInvalid:
			*eventPP = next
			return ErrorInvalidToken
		case tokPartial:
			if haveMore {
				*nextPtr = s
				return ErrorNone
			}
			return ErrorUnclosedToken
		case tokPartialChar:
			if haveMore {
				*nextPtr = s
				return ErrorNone
			}
			return ErrorPartialChar
		case tokEntityRef:
			if ch := enc.predefinedEntityName(b, s+enc.minBPC, next-enc.minBPC); ch != 0 {
				// Replacing 4-6 characters of input by 1 is no amplification: recorded unprotected.
				p.accountingDiffTolerated(tok, 0, 1, accountEntityExpansion)
				if p.CharacterDataHandler != nil {
					p.charData([]byte{byte(ch)})
				} else if p.defaultHandler != nil {
					p.reportDefault(enc, b, s, next)
				}
				break
			}
			name := d.pool.store(enc, b, s+enc.minBPC, next-enc.minBPC)
			e := d.generalEntities.get(name)
			// First, determine whether a check for an existing declaration is needed; if so, check
			// that the entity exists and is internal, else call the skipped entity or default handler.
			if !d.hasParamEntityRefs || d.standalone {
				if e == nil {
					return ErrorUndefinedEntity
				} else if !e.isInternal {
					return ErrorEntityDeclaredInPE
				}
			} else if e == nil {
				if p.SkippedEntityHandler != nil {
					p.SkippedEntityHandler(name, false)
				} else if p.defaultHandler != nil {
					p.reportDefault(enc, b, s, next)
				}
				break
			}
			if e.open {
				return ErrorRecursiveEntityRef
			}
			if e.notation != nil {
				return ErrorBinaryEntityRef
			}
			if e.text != nil {
				if !p.defaultExpandInternalEntities {
					if p.SkippedEntityHandler != nil {
						p.SkippedEntityHandler(e.name, false)
					} else if p.defaultHandler != nil {
						p.reportDefault(enc, b, s, next)
					}
					break
				}
				if result := p.processInternalEntity(e, false); result != ErrorNone {
					return result
				}
			} else if p.ExternalEntityRefHandler != nil {
				e.open = true
				context := p.getContext()
				e.open = false
				if !p.ExternalEntityRefHandler(&context, e.base, e.systemID, e.publicID) {
					return ErrorExternalEntityHandling
				}
				p.tempPool.discard()
			} else if p.defaultHandler != nil {
				p.reportDefault(enc, b, s, next)
			}
		case tokStartTagNoAtts, tokStartTagWithAtts:
			var t *tag
			if p.freeTagList != nil {
				t = p.freeTagList
				p.freeTagList = p.freeTagList.parent
			} else {
				t = &tag{}
				p.held += int(unsafe.Sizeof(*t))
			}
			t.bindings = nil
			t.parent = p.tagStack
			p.tagStack = t
			t.name.localPart = nil
			t.name.prefix = nil
			rawName := s + enc.minBPC
			rawLen := enc.nameLength(b, rawName)
			c := cap(t.rawName)
			t.rawName = append(t.rawName[:0], b[rawName:rawName+rawLen]...)
			p.held += cap(t.rawName) - c
			p.tagLevel++
			t.name.str = string(appendConverted(nil, enc, b, rawName, rawName+rawLen))
			if n := len(t.name.str); n > t.nameHeld {
				p.held += n - t.nameHeld
				t.nameHeld = n
			}
			if result := p.storeAtts(enc, b, s, &t.name, &t.bindings, account); result != ErrorNone {
				return result
			}
			if p.StartElementHandler != nil {
				p.StartElementHandler(t.name.str, p.appAtts)
			} else if p.defaultHandler != nil {
				p.reportDefault(enc, b, s, next)
			}
			p.tempPool.clear()
		case tokEmptyElementNoAtts, tokEmptyElementWithAtts:
			rawName := s + enc.minBPC
			var bindings *binding
			noElmHandlers := true
			var name tagName
			name.str = p.tempPool.store(enc, b, rawName, rawName+enc.nameLength(b, rawName))
			// The token spans the whole start tag: accounted already.
			if result := p.storeAtts(enc, b, s, &name, &bindings, accountNone); result != ErrorNone {
				p.freeBindings(bindings)
				return result
			}
			if p.StartElementHandler != nil {
				p.StartElementHandler(name.str, p.appAtts)
				noElmHandlers = false
			}
			if p.EndElementHandler != nil {
				if p.StartElementHandler != nil {
					*eventPP = *eventEndPP
				}
				p.EndElementHandler(name.str)
				noElmHandlers = false
			}
			if noElmHandlers && p.defaultHandler != nil {
				p.reportDefault(enc, b, s, next)
			}
			p.tempPool.clear()
			p.freeBindings(bindings)
			if p.tagLevel == 0 && p.parsingStatus.Parsing != Finished {
				if p.parsingStatus.Parsing == Suspended {
					p.processor = epilogProcessor
				} else {
					return epilogProcessor(p, next, end, nextPtr)
				}
			}
		case tokEndTag:
			if p.tagLevel == startTagLevel {
				return ErrorAsyncEntity
			}
			t := p.tagStack
			rawName := s + enc.minBPC*2
			n := enc.nameLength(b, rawName)
			if n != len(t.rawName) || string(t.rawName) != string(b[rawName:rawName+n]) {
				*eventPP = rawName
				return ErrorTagMismatch
			}
			p.tagStack = t.parent
			t.parent = p.freeTagList
			p.freeTagList = t
			p.tagLevel--
			if p.EndElementHandler != nil {
				p.EndElementHandler(t.name.str)
			} else if p.defaultHandler != nil {
				p.reportDefault(enc, b, s, next)
			}
			for t.bindings != nil {
				bd := t.bindings
				if p.EndNamespaceDeclHandler != nil {
					p.EndNamespaceDeclHandler(bd.prefix.name)
				}
				t.bindings = t.bindings.nextTagBinding
				bd.nextTagBinding = p.freeBindingList
				p.freeBindingList = bd
				bd.prefix.binding = bd.prevPrefixBinding
			}
			if p.tagLevel == 0 && p.parsingStatus.Parsing != Finished {
				if p.parsingStatus.Parsing == Suspended {
					p.processor = epilogProcessor
				} else {
					return epilogProcessor(p, next, end, nextPtr)
				}
			}
		case tokCharRef:
			n := enc.charRefNumber(b, s)
			if n < 0 {
				return ErrorBadCharRef
			}
			if p.CharacterDataHandler != nil {
				var buf [utf8EncodeMax]byte
				p.charData(buf[:utf8Encode(n, buf[:])])
			} else if p.defaultHandler != nil {
				p.reportDefault(enc, b, s, next)
			}
		case tokXMLDecl:
			return ErrorMisplacedXMLPI
		case tokDataNewline:
			if p.CharacterDataHandler != nil {
				p.charData([]byte{0xA})
			} else if p.defaultHandler != nil {
				p.reportDefault(enc, b, s, next)
			}
		case tokCdataSectOpen:
			if p.StartCdataSectionHandler != nil {
				p.StartCdataSectionHandler()
			} else if p.defaultHandler != nil {
				p.reportDefault(enc, b, s, next)
			}
			result, closed := p.doCdataSection(enc, b, &next, end, nextPtr, haveMore, account)
			if result != ErrorNone {
				return result
			} else if !closed {
				p.processor = cdataSectionProcessor
				return result
			}
		case tokTrailingRsqb:
			if haveMore {
				*nextPtr = s
				return ErrorNone
			}
			if p.CharacterDataHandler != nil {
				if mustConvert(enc) {
					_, n, _ := enc.convert(b, s, end, p.dataBuf, 0)
					p.CharacterDataHandler(p.dataBuf[:n])
				} else {
					p.CharacterDataHandler(b[s:end])
				}
			} else if p.defaultHandler != nil {
				p.reportDefault(enc, b, s, end)
			}
			if startTagLevel == 0 {
				*eventPP = end
				return ErrorNoElements
			}
			if p.tagLevel != startTagLevel {
				*eventPP = end
				return ErrorAsyncEntity
			}
			*nextPtr = end
			return ErrorNone
		case tokDataChars:
			if h := p.CharacterDataHandler; h != nil {
				if mustConvert(enc) {
					for {
						from, n, res := enc.convert(b, s, next, p.dataBuf, 0)
						s = from
						*eventEndPP = s
						h(p.dataBuf[:n])
						if res == convertCompleted || res == convertInputIncomplete {
							break
						}
						*eventPP = s
					}
				} else {
					h(b[s:next])
				}
			} else if p.defaultHandler != nil {
				p.reportDefault(enc, b, s, next)
			}
		case tokPI:
			p.reportProcessingInstruction(enc, b, s, next)
		case tokComment:
			p.reportComment(enc, b, s, next)
		default:
			if p.defaultHandler != nil {
				p.reportDefault(enc, b, s, next)
			}
		}
		s = next
		*eventPP = s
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

// freeBindings moves bindings to the free list, reporting each one's end: the start handler has been
// called for it in addBinding.
func (p *Parser) freeBindings(bindings *binding) {
	for bindings != nil {
		b := bindings
		if p.EndNamespaceDeclHandler != nil {
			p.EndNamespaceDeclHandler(b.prefix.name)
		}
		bindings = bindings.nextTagBinding
		b.nextTagBinding = p.freeBindingList
		p.freeBindingList = b
		b.prefix.binding = b.prevPrefixBinding
	}
}

// storeAtts normalizes and checks the attributes of the start tag at attStr, makes their namespace
// aware names, adds the defaults, processes the namespace declarations and expands the element's name;
// p.appAtts is the attribute list for the application.
func (p *Parser) storeAtts(enc *encoding, b []byte, attStr int, tagNamePtr *tagName, bindingsPtr **binding, account int) Error {
	d := p.dtd
	et := d.elementTypes.get(tagNamePtr.str)
	if et == nil {
		name := tagNamePtr.str
		et, _ = d.elementTypes.lookup(name, func() *elementType { return &elementType{name: name} })
		if p.ns {
			p.setElementTypePrefix(et)
		}
	}
	nDefaultAtts := len(et.defaultAtts)
	n := enc.getAtts(b, attStr, p.atts)
	if n+nDefaultAtts > len(p.atts) {
		oldAttsSize := len(p.atts)
		grown := make([]attribute, n+nDefaultAtts+initAttsSize)
		copy(grown, p.atts)
		p.atts = grown
		if n > oldAttsSize {
			enc.getAtts(b, attStr, p.atts)
		}
	}
	appAtts := p.appAttsBuf[:0]
	var appIDs []*attributeID
	nPrefixes := 0
	for i := 0; i < n; i++ {
		currAtt := &p.atts[i]
		attID := p.getAttributeID(enc, b, currAtt.name, currAtt.name+enc.nameLength(b, currAtt.name))
		// Detect duplicate attributes by their QNames. This does not work when namespace processing
		// is on and different prefixes for the same namespace are used; that case is checked below.
		if attID.specified != 0 {
			if enc == p.encoding {
				p.eventPtr = p.atts[i].name
			}
			return ErrorDuplicateAttribute
		}
		attID.specified = 1
		appAtts = append(appAtts, attID.name)
		appIDs = append(appIDs, attID)
		var value string
		if !p.atts[i].normalized {
			isCdata := true
			// figure out whether declared as other than CDATA
			if attID.maybeTokenized {
				for j := 0; j < nDefaultAtts; j++ {
					if attID == et.defaultAtts[j].id {
						isCdata = et.defaultAtts[j].isCdata
						break
					}
				}
			}
			if result := p.storeAttributeValue(enc, b, isCdata, p.atts[i].valuePtr, p.atts[i].valueEnd, &p.tempPool, account); result != ErrorNone {
				return result
			}
			value = p.tempPool.finish()
		} else {
			value = p.tempPool.store(enc, b, p.atts[i].valuePtr, p.atts[i].valueEnd)
		}
		appAtts = append(appAtts, value)
		appIDs = append(appIDs, nil)
		// handle prefixed attribute names
		if attID.prefix != nil {
			if attID.xmlns {
				// namespace declarations are dealt with here
				if result := p.addBinding(attID.prefix, attID, value, bindingsPtr); result != ErrorNone {
					return result
				}
				appAtts = appAtts[:len(appAtts)-2]
				appIDs = appIDs[:len(appIDs)-2]
			} else {
				// other prefixed names are dealt with later
				nPrefixes++
				attID.specified = 2
			}
		}
	}
	// set up for GetSpecifiedAttributeCount and GetIdAttributeIndex
	p.nSpecifiedAtts = len(appAtts)
	p.idAttIndex = -1
	if et.idAtt != nil && et.idAtt.specified != 0 {
		for i := 0; i < len(appAtts); i += 2 {
			if appIDs[i] == et.idAtt {
				p.idAttIndex = i
				break
			}
		}
	}
	// attribute defaulting
	for i := 0; i < nDefaultAtts; i++ {
		da := &et.defaultAtts[i]
		if da.id.specified == 0 && da.value != nil {
			if da.id.prefix != nil {
				if da.id.xmlns {
					if result := p.addBinding(da.id.prefix, da.id, *da.value, bindingsPtr); result != ErrorNone {
						return result
					}
				} else {
					da.id.specified = 2
					nPrefixes++
					appAtts = append(appAtts, da.id.name, *da.value)
					appIDs = append(appIDs, da.id, nil)
				}
			} else {
				da.id.specified = 1
				appAtts = append(appAtts, da.id.name, *da.value)
				appIDs = append(appIDs, da.id, nil)
			}
		}
	}
	// Expand prefixed attribute names, check for duplicates, and clear the flags that say whether an
	// attribute was specified.
	i := 0
	if nPrefixes > 0 {
		seen := make(map[string]bool, nPrefixes)
		for ; i < len(appAtts); i += 2 {
			id := appIDs[i]
			if id.specified == 2 {
				id.specified = 0
				bd := id.prefix.binding
				if bd == nil {
					return ErrorUnboundPrefix
				}
				p.tempPool.cur = append(p.tempPool.cur, bd.uri...)
				s := appAtts[i]
				for j := 0; j < len(s); j++ {
					if s[j] == ':' {
						s = s[j+1:]
						break
					}
				}
				p.tempPool.appendString(s)
				uriName := string(p.tempPool.cur)
				if seen[uriName] {
					return ErrorDuplicateAttribute
				}
				seen[uriName] = true
				if p.nsTriplets {
					// append the namespace separator and the prefix
					p.tempPool.appendByte(p.namespaceSeparator)
					p.tempPool.appendString(*bd.prefix.name)
				}
				appAtts[i] = p.tempPool.finish()
				nPrefixes--
				if nPrefixes == 0 {
					i += 2
					break
				}
			} else {
				id.specified = 0
			}
		}
	}
	// clear the flags for the remaining attributes
	for ; i < len(appAtts); i += 2 {
		appIDs[i].specified = 0
	}
	for bd := *bindingsPtr; bd != nil; bd = bd.nextTagBinding {
		bd.attID.specified = 0
	}
	p.appAttsBuf = appAtts
	p.appAtts = appAtts
	if !p.ns {
		return ErrorNone
	}
	// expand the element type name
	var bd *binding
	var localPart string
	switch {
	case et.prefix != nil:
		bd = et.prefix.binding
		if bd == nil {
			return ErrorUnboundPrefix
		}
		localPart = tagNamePtr.str
		for j := 0; j < len(localPart); j++ {
			if localPart[j] == ':' {
				localPart = localPart[j+1:]
				break
			}
		}
	case d.defaultPrefix.binding != nil:
		bd = d.defaultPrefix.binding
		localPart = tagNamePtr.str
	default:
		return ErrorNone
	}
	tagNamePtr.localPart = &localPart
	tagNamePtr.uriLen = len(bd.uri)
	tagNamePtr.prefix = bd.prefix.name
	name := append(append([]byte(nil), bd.uri...), localPart...)
	// there is always a namespace separator between localPart and the prefix
	if p.nsTriplets && bd.prefix.name != nil {
		name = append(append(name, p.namespaceSeparator), *bd.prefix.name...)
	}
	tagNamePtr.str = string(name)
	return ErrorNone
}

// isRFC3986URIChar is is_rfc3986_uri_char: a character the RFC 3986 grammar allows in a URI.
func isRFC3986URIChar(c byte) bool {
	switch {
	case 'A' <= c && c <= 'Z', 'a' <= c && c <= 'z', '0' <= c && c <= '9':
		return true
	}
	for i := 0; i < len(rfc3986Punct); i++ {
		if rfc3986Punct[i] == c {
			return true
		}
	}
	return false
}

const rfc3986Punct = "%-._~:/?#[]@!$&'()*+,;="

const (
	xmlNamespace   = "http://www.w3.org/XML/1998/namespace"
	xmlnsNamespace = "http://www.w3.org/2000/xmlns/"
)

// addBinding binds prefix to uri, pushing the binding onto *bindingsPtr; it overwrites
// prefix.binding without checking, so the caller keeps track of the old value. attID nil means no
// namespace scope starts.
func (p *Parser) addBinding(pfx *prefix, attID *attributeID, uri string, bindingsPtr **binding) Error {
	mustBeXML, isXML, isXMLNS := false, true, true
	// an empty URI is only valid for the default namespace per XML NS 1.0 (not 1.1)
	if uri == "" && pfx.name != nil {
		return ErrorUndeclaringPrefix
	}
	if pfx.name != nil {
		name := *pfx.name
		if len(name) >= 3 && name[:3] == "xml" {
			// not allowed to bind xmlns
			if name == "xmlns" {
				return ErrorReservedPrefixXMLNS
			}
			if name == "xml" {
				mustBeXML = true
			}
		}
	}
	n := len(uri)
	for i := 0; i < n; i++ {
		if isXML && (i > len(xmlNamespace) || i >= len(xmlNamespace) || uri[i] != xmlNamespace[i]) {
			isXML = false
		}
		if !mustBeXML && isXMLNS && (i >= len(xmlnsNamespace) || uri[i] != xmlnsNamespace[i]) {
			isXMLNS = false
		}
		// The application on top of expat must not be confused by additional namespace separators
		// in a declaration, unless the chosen separator is a URI character (':' is in wide use).
		if p.ns && uri[i] == p.namespaceSeparator && !isRFC3986URIChar(uri[i]) {
			return ErrorSyntax
		}
	}
	isXML = isXML && n == len(xmlNamespace)
	isXMLNS = isXMLNS && n == len(xmlnsNamespace)
	if mustBeXML != isXML {
		if mustBeXML {
			return ErrorReservedPrefixXML
		}
		return ErrorReservedNamespaceURI
	}
	if isXMLNS {
		return ErrorReservedNamespaceURI
	}
	var b *binding
	if p.freeBindingList != nil {
		b = p.freeBindingList
		p.freeBindingList = b.nextTagBinding
	} else {
		b = &binding{}
		p.held += int(unsafe.Sizeof(*b))
	}
	c := cap(b.uri)
	b.uri = append(b.uri[:0], uri...)
	if p.namespaceSeparator != 0 {
		b.uri = append(b.uri, p.namespaceSeparator)
	}
	p.held += cap(b.uri) - c
	b.prefix = pfx
	b.attID = attID
	b.prevPrefixBinding = pfx.binding
	// a nil binding when the default namespace is undeclared
	if uri == "" && pfx == &p.dtd.defaultPrefix {
		pfx.binding = nil
	} else {
		pfx.binding = b
	}
	b.nextTagBinding = *bindingsPtr
	*bindingsPtr = b
	if attID != nil && p.StartNamespaceDeclHandler != nil {
		if pfx.binding != nil {
			p.StartNamespaceDeclHandler(pfx.name, &uri)
		} else {
			p.StartNamespaceDeclHandler(pfx.name, nil)
		}
	}
	return ErrorNone
}

// cdataSectionProcessor saves a stack frame per CDATA section when a whole document is parsed in one
// call.
func cdataSectionProcessor(p *Parser, start, end int, endPtr *int) Error {
	result, closed := p.doCdataSection(p.encoding, p.buffer, &start, end, endPtr, !p.parsingStatus.FinalBuffer, accountDirect)
	if result != ErrorNone {
		return result
	}
	if closed {
		if p.parentParser != nil { // an external entity
			p.processor = externalEntityContentProcessor
			return externalEntityContentProcessor(p, start, end, endPtr)
		}
		p.processor = contentProcessor
		return contentProcessor(p, start, end, endPtr)
	}
	return result
}

// doCdataSection tokenizes the CDATA section at *startPtr; closed reports whether it ended, *startPtr
// then being where.
func (p *Parser) doCdataSection(enc *encoding, b []byte, startPtr *int, end int, nextPtr *int, haveMore bool, account int) (Error, bool) {
	s := *startPtr
	eventPP, eventEndPP := p.eventPtrs(enc)
	*eventPP = s
	for {
		tok, next := enc.tok(cdataSectionState, b, s, end)
		if tok == tokNone || tok == tokPartial || tok == tokPartialChar {
			next = s
		}
		if !p.accountingDiffTolerated(tok, s, next, account) {
			return ErrorAmplificationLimitBreach, false
		}
		*eventEndPP = next
		switch tok {
		case tokCdataSectClose:
			if p.EndCdataSectionHandler != nil {
				p.EndCdataSectionHandler()
			} else if p.defaultHandler != nil {
				p.reportDefault(enc, b, s, next)
			}
			*startPtr = next
			*nextPtr = next
			if p.parsingStatus.Parsing == Finished {
				return ErrorAborted, true
			}
			return ErrorNone, true
		case tokDataNewline:
			if p.CharacterDataHandler != nil {
				p.charData([]byte{0xA})
			} else if p.defaultHandler != nil {
				p.reportDefault(enc, b, s, next)
			}
		case tokDataChars:
			if h := p.CharacterDataHandler; h != nil {
				if mustConvert(enc) {
					for {
						from, n, res := enc.convert(b, s, next, p.dataBuf, 0)
						s = from
						*eventEndPP = next
						h(p.dataBuf[:n])
						if res == convertCompleted || res == convertInputIncomplete {
							break
						}
						*eventPP = s
					}
				} else {
					h(b[s:next])
				}
			} else if p.defaultHandler != nil {
				p.reportDefault(enc, b, s, next)
			}
		case tokInvalid:
			*eventPP = next
			return ErrorInvalidToken, false
		case tokPartialChar:
			if haveMore {
				*nextPtr = s
				return ErrorNone, false
			}
			return ErrorPartialChar, false
		case tokPartial, tokNone:
			if haveMore {
				*nextPtr = s
				return ErrorNone, false
			}
			return ErrorUnclosedCdataSection, false
		default:
			*eventPP = next
			return ErrorUnexpectedState, false
		}
		s = next
		*eventPP = s
		p.account()
		switch p.parsingStatus.Parsing {
		case Suspended:
			*nextPtr = next
			return ErrorNone, false
		case Finished:
			return ErrorAborted, false
		}
	}
}

// ignoreSectionProcessor saves a stack frame per IGNORE section when a whole document is parsed in
// one call.
func ignoreSectionProcessor(p *Parser, start, end int, endPtr *int) Error {
	result, closed := p.doIgnoreSection(p.encoding, p.buffer, &start, end, endPtr, !p.parsingStatus.FinalBuffer)
	if result != ErrorNone {
		return result
	}
	if closed {
		p.processor = prologProcessor
		return prologProcessor(p, start, end, endPtr)
	}
	return result
}

func (p *Parser) doIgnoreSection(enc *encoding, b []byte, startPtr *int, end int, nextPtr *int, haveMore bool) (Error, bool) {
	s := *startPtr
	eventPP, eventEndPP := p.eventPtrs(enc)
	*eventPP = s
	tok, next := enc.tok(ignoreSectionState, b, s, end)
	if tok == tokNone || tok == tokPartial || tok == tokPartialChar {
		next = s
	}
	if !p.accountingDiffTolerated(tok, s, next, accountDirect) {
		return ErrorAmplificationLimitBreach, false
	}
	*eventEndPP = next
	switch tok {
	case tokIgnoreSect:
		if p.defaultHandler != nil {
			p.reportDefault(enc, b, s, next)
		}
		*startPtr = next
		*nextPtr = next
		if p.parsingStatus.Parsing == Finished {
			return ErrorAborted, true
		}
		return ErrorNone, true
	case tokInvalid:
		*eventPP = next
		return ErrorInvalidToken, false
	case tokPartialChar:
		if haveMore {
			*nextPtr = s
			return ErrorNone, false
		}
		return ErrorPartialChar, false
	case tokPartial, tokNone:
		if haveMore {
			*nextPtr = s
			return ErrorNone, false
		}
		return ErrorSyntax, false // XML_ERROR_UNCLOSED_IGNORE_SECTION
	}
	*eventPP = next
	return ErrorUnexpectedState, false
}

func (p *Parser) initializeEncoding() Error {
	if p.initEncodingName(p.protocolEncodingName) {
		return ErrorNone
	}
	return p.handleUnknownEncoding(p.protocolEncodingName)
}

func (p *Parser) processXmlDecl(isGeneralTextEntity bool, s, next int) Error {
	if !p.accountingDiffTolerated(tokXMLDecl, s, next, accountDirect) {
		return ErrorAmplificationLimitBreach
	}
	decl := xmlDecl{version: -1, versionEnd: -1, encodingName: -1, standalone: -1}
	ok, bad := parseXmlDecl(p.ns, isGeneralTextEntity, p.encoding, p.buffer, s, next, &decl)
	if !ok {
		p.eventPtr = bad
		if isGeneralTextEntity {
			return ErrorTextDecl
		}
		return ErrorXMLDecl
	}
	if !isGeneralTextEntity && decl.standalone == 1 {
		p.dtd.standalone = true
		if p.paramEntityParsing == ParamEntityParsingUnlessStandalone {
			p.paramEntityParsing = ParamEntityParsingNever
		}
	}
	var storedEncName, storedVersion *string
	enc := p.encoding
	if p.XMLDeclHandler != nil {
		if decl.encodingName >= 0 {
			storedEncName = strp(p.temp2Pool.store(enc, p.buffer, decl.encodingName, decl.encodingName+enc.nameLength(p.buffer, decl.encodingName)))
		}
		if decl.version >= 0 {
			storedVersion = strp(p.temp2Pool.store(enc, p.buffer, decl.version, decl.versionEnd-enc.minBPC))
		}
		p.XMLDeclHandler(storedVersion, storedEncName, decl.standalone)
	} else if p.defaultHandler != nil {
		p.reportDefault(enc, p.buffer, s, next)
	}
	if p.protocolEncodingName == nil {
		if decl.encoding != nil {
			// The declared encoding must not conflict with the one deduced: the same number of bytes in
			// the smallest character, and for UTF-16 the same byte order.
			if decl.encoding.minBPC != p.encoding.minBPC || (decl.encoding.minBPC == 2 && decl.encoding != p.encoding) {
				p.eventPtr = decl.encodingName
				return ErrorIncorrectEncoding
			}
			p.encoding = decl.encoding
		} else if decl.encodingName >= 0 {
			if storedEncName == nil {
				storedEncName = strp(p.temp2Pool.store(enc, p.buffer, decl.encodingName, decl.encodingName+enc.nameLength(p.buffer, decl.encodingName)))
			}
			result := p.handleUnknownEncoding(storedEncName)
			p.temp2Pool.clear()
			if result == ErrorUnknownEncoding {
				p.eventPtr = decl.encodingName
			}
			return result
		}
	}
	p.temp2Pool.clear()
	return ErrorNone
}

func (p *Parser) handleUnknownEncoding(encodingName *string) Error {
	if p.UnknownEncodingHandler != nil {
		var info EncodingInfo
		for i := range info.Map {
			info.Map[i] = -1
		}
		name := ""
		if encodingName != nil {
			name = *encodingName
		}
		if p.UnknownEncodingHandler(name, &info) {
			if enc := initUnknownEncoding(p.ns, &info.Map, info.Convert); enc != nil {
				p.unknownEncodingRelease = info.Release
				p.encoding = enc
				return ErrorNone
			}
		}
		if info.Release != nil {
			info.Release()
		}
	}
	return ErrorUnknownEncoding
}

// normalizeLines turns each CR and CR LF into LF.
func normalizeLines(s []byte) []byte {
	i := 0
	for ; i < len(s); i++ {
		if s[i] == 0xD {
			break
		}
	}
	if i == len(s) {
		return s
	}
	out := s[:i]
	for i < len(s) {
		if s[i] == 0xD {
			out = append(out, 0xA)
			i++
			if i < len(s) && s[i] == 0xA {
				i++
			}
		} else {
			out = append(out, s[i])
			i++
		}
	}
	return out
}

func (p *Parser) reportProcessingInstruction(enc *encoding, b []byte, start, end int) {
	if p.ProcessingInstructionHandler == nil {
		if p.defaultHandler != nil {
			p.reportDefault(enc, b, start, end)
		}
		return
	}
	start += enc.minBPC * 2
	tem := start + enc.nameLength(b, start)
	target := p.tempPool.store(enc, b, start, tem)
	p.tempPool.appendEnc(enc, b, enc.skipS(b, tem), end-enc.minBPC*2)
	data := string(normalizeLines(p.tempPool.cur))
	p.ProcessingInstructionHandler(target, data)
	p.tempPool.clear()
}

func (p *Parser) reportComment(enc *encoding, b []byte, start, end int) {
	if p.CommentHandler == nil {
		if p.defaultHandler != nil {
			p.reportDefault(enc, b, start, end)
		}
		return
	}
	p.tempPool.appendEnc(enc, b, start+enc.minBPC*4, end-enc.minBPC*3)
	data := string(normalizeLines(p.tempPool.cur))
	p.CommentHandler(data)
	p.tempPool.clear()
}

func (p *Parser) reportDefault(enc *encoding, b []byte, s, end int) {
	if mustConvert(enc) {
		eventPP, eventEndPP := p.eventPtrs(enc)
		for {
			from, n, res := enc.convert(b, s, end, p.dataBuf, 0)
			s = from
			*eventEndPP = s
			p.defaultHandler(p.dataBuf[:n])
			*eventPP = s
			if res == convertCompleted || res == convertInputIncomplete {
				return
			}
		}
	}
	p.defaultHandler(b[s:end])
}
