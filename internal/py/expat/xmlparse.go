// Package expat is libexpat 2.6.0 (Modules/expat of CPython v3.12.3, Copyright (c) 1997-2000 Thai Open
// Source Software Center Ltd and the Expat maintainers, MIT licensed), ported to Go: the XML tokenizer
// (xmltok), the prolog and DTD state machine (xmlrole) and the parser (xmlparse), built as CPython builds
// it, with namespace processing, DTD support, general entities, XML_CONTEXT_BYTES 1024 and UTF-8
// XML_Char. pyexpat runs over it.
//
// A C pointer into a buffer is an index into that buffer here, -1 for NULL; a NUL-terminated XML_Char
// string is a Go string, and a nullable one a *string. The hash secret salt is kept and reported, but Go
// maps do the hashing; the accounting debug output, which libexpat enables from the environment, is not
// produced.
package expat

import (
	"math"
	"unsafe"
)

// Version is the libexpat version this port follows.
const (
	MajorVersion = 2
	MinorVersion = 6
	MicroVersion = 0
)

// ExpatVersion is XML_ExpatVersion.
func ExpatVersion() string { return "expat_2.6.0" }

// Error is enum XML_Error.
type Error int

const (
	ErrorNone Error = iota
	ErrorNoMemory
	ErrorSyntax
	ErrorNoElements
	ErrorInvalidToken
	ErrorUnclosedToken
	ErrorPartialChar
	ErrorTagMismatch
	ErrorDuplicateAttribute
	ErrorJunkAfterDocElement
	ErrorParamEntityRef
	ErrorUndefinedEntity
	ErrorRecursiveEntityRef
	ErrorAsyncEntity
	ErrorBadCharRef
	ErrorBinaryEntityRef
	ErrorAttributeExternalEntityRef
	ErrorMisplacedXMLPI
	ErrorUnknownEncoding
	ErrorIncorrectEncoding
	ErrorUnclosedCdataSection
	ErrorExternalEntityHandling
	ErrorNotStandalone
	ErrorUnexpectedState
	ErrorEntityDeclaredInPE
	ErrorFeatureRequiresXMLDTD
	ErrorCantChangeFeatureOnceParsing
	ErrorUnboundPrefix
	ErrorUndeclaringPrefix
	ErrorIncompletePE
	ErrorXMLDecl
	ErrorTextDecl
	ErrorPublicID
	ErrorSuspended
	ErrorNotSuspended
	ErrorAborted
	ErrorFinished
	ErrorSuspendPE
	ErrorReservedPrefixXML
	ErrorReservedPrefixXMLNS
	ErrorReservedNamespaceURI
	ErrorInvalidArgument
	ErrorNoBuffer
	ErrorAmplificationLimitBreach
)

var errorStrings = [...]string{
	ErrorNoMemory:                     "out of memory",
	ErrorSyntax:                       "syntax error",
	ErrorNoElements:                   "no element found",
	ErrorInvalidToken:                 "not well-formed (invalid token)",
	ErrorUnclosedToken:                "unclosed token",
	ErrorPartialChar:                  "partial character",
	ErrorTagMismatch:                  "mismatched tag",
	ErrorDuplicateAttribute:           "duplicate attribute",
	ErrorJunkAfterDocElement:          "junk after document element",
	ErrorParamEntityRef:               "illegal parameter entity reference",
	ErrorUndefinedEntity:              "undefined entity",
	ErrorRecursiveEntityRef:           "recursive entity reference",
	ErrorAsyncEntity:                  "asynchronous entity",
	ErrorBadCharRef:                   "reference to invalid character number",
	ErrorBinaryEntityRef:              "reference to binary entity",
	ErrorAttributeExternalEntityRef:   "reference to external entity in attribute",
	ErrorMisplacedXMLPI:               "XML or text declaration not at start of entity",
	ErrorUnknownEncoding:              "unknown encoding",
	ErrorIncorrectEncoding:            "encoding specified in XML declaration is incorrect",
	ErrorUnclosedCdataSection:         "unclosed CDATA section",
	ErrorExternalEntityHandling:       "error in processing external entity reference",
	ErrorNotStandalone:                "document is not standalone",
	ErrorUnexpectedState:              "unexpected parser state - please send a bug report",
	ErrorEntityDeclaredInPE:           "entity declared in parameter entity",
	ErrorFeatureRequiresXMLDTD:        "requested feature requires XML_DTD support in Expat",
	ErrorCantChangeFeatureOnceParsing: "cannot change setting once parsing has begun",
	ErrorUnboundPrefix:                "unbound prefix",
	ErrorUndeclaringPrefix:            "must not undeclare prefix",
	ErrorIncompletePE:                 "incomplete markup in parameter entity",
	ErrorXMLDecl:                      "XML declaration not well-formed",
	ErrorTextDecl:                     "text declaration not well-formed",
	ErrorPublicID:                     "illegal character(s) in public id",
	ErrorSuspended:                    "parser suspended",
	ErrorNotSuspended:                 "parser not suspended",
	ErrorAborted:                      "parsing aborted",
	ErrorFinished:                     "parsing finished",
	ErrorSuspendPE:                    "cannot suspend in external parameter entity",
	ErrorReservedPrefixXML:            "reserved prefix (xml) must not be undeclared or bound to another namespace name",
	ErrorReservedPrefixXMLNS:          "reserved prefix (xmlns) must not be declared or undeclared",
	ErrorReservedNamespaceURI:         "prefix must not be bound to one of the reserved namespace names",
	ErrorInvalidArgument:              "invalid argument",
	ErrorNoBuffer:                     "a successful prior call to function XML_GetBuffer is required",
	ErrorAmplificationLimitBreach:     "limit on input amplification factor (from DTD and entities) breached",
}

// ErrorString is XML_ErrorString: the message, ok false for XML_ERROR_NONE or an unknown code (NULL).
func ErrorString(code Error) (string, bool) {
	if code <= ErrorNone || int(code) >= len(errorStrings) {
		return "", false
	}
	return errorStrings[code], true
}

// ErrorCount is the number of enum XML_Error values.
const ErrorCount = int(ErrorAmplificationLimitBreach) + 1

// Status is enum XML_Status.
type Status int

const (
	StatusError Status = iota
	StatusOK
	StatusSuspended
)

// Parsing is enum XML_Parsing.
type Parsing int

const (
	Initialized Parsing = iota
	ParsingNow
	Finished
	Suspended
)

// ParsingStatus is XML_ParsingStatus.
type ParsingStatus struct {
	Parsing     Parsing
	FinalBuffer bool
}

// ParamEntityParsing is enum XML_ParamEntityParsing.
type ParamEntityParsing int

const (
	ParamEntityParsingNever ParamEntityParsing = iota
	ParamEntityParsingUnlessStandalone
	ParamEntityParsingAlways
)

// ContentType and ContentQuant are enum XML_Content_Type and enum XML_Content_Quant.
type ContentType int

const (
	CTypeEmpty ContentType = iota + 1
	CTypeAny
	CTypeMixed
	CTypeName
	CTypeChoice
	CTypeSeq
)

type ContentQuant int

const (
	CQuantNone ContentQuant = iota
	CQuantOpt
	CQuantRep
	CQuantPlus
)

// Content is XML_Content: an element declaration's content model. Name is nil except for a name.
type Content struct {
	Type     ContentType
	Quant    ContentQuant
	Name     *string
	Children []Content
}

// EncodingInfo is XML_Encoding, which an UnknownEncodingHandler fills: Map[b] is the code point of
// byte b, -1 for an invalid byte, or -n for the first byte of an n-byte sequence, which Convert turns
// into its code point; Release, when set, is called once the parser is done with the encoding.
type EncodingInfo struct {
	Map     [256]int
	Convert func(b []byte, p int) int
	Release func()
}

// Feature is XML_Feature.
type Feature struct {
	Feature int
	Name    string
	Value   int64
}

// The feature list (XML_GetFeatureList) of this build.
const (
	FeatureEnd = iota
	FeatureUnicode
	FeatureUnicodeWcharT
	FeatureDTD
	FeatureContextBytes
	FeatureMinSize
	FeatureSizeofXMLChar
	FeatureSizeofXMLLChar
	FeatureNS
	FeatureLargeSize
	FeatureAttrInfo
	FeatureBillionLaughsMaxAmplificationDefault
	FeatureBillionLaughsActivationThresholdDefault
	FeatureGE
)

// The billion laughs attack protection defaults (internal.h).
const (
	maximumAmplificationDefault = float32(100.0)
	activationThresholdDefault  = 8388608 // 8 MiB
)

const contextBytes = 1024

// GetFeatureList is XML_GetFeatureList, the terminating XML_FEATURE_END entry left off.
func GetFeatureList() []Feature {
	return []Feature{
		{FeatureSizeofXMLChar, "sizeof(XML_Char)", 1},
		{FeatureSizeofXMLLChar, "sizeof(XML_LChar)", 1},
		{FeatureDTD, "XML_DTD", 0},
		{FeatureContextBytes, "XML_CONTEXT_BYTES", contextBytes},
		{FeatureNS, "XML_NS", 0},
		{FeatureBillionLaughsMaxAmplificationDefault, "XML_BLAP_MAX_AMP", int64(maximumAmplificationDefault)},
		{FeatureBillionLaughsActivationThresholdDefault, "XML_BLAP_ACT_THRES", activationThresholdDefault},
		{FeatureGE, "XML_GE", 0},
	}
}

const (
	initTagBufSize  = 32
	initDataBufSize = 1024
	initAttsSize    = 16
	initBufferSize  = 1024
)

// account is enum XML_Account.
const (
	accountDirect = iota
	accountEntityExpansion
	accountNone
)

type binding struct {
	prefix            *prefix
	nextTagBinding    *binding
	prevPrefixBinding *binding
	attID             *attributeID
	uri               []byte // the URI followed by the namespace separator
}

type prefix struct {
	name    *string // nil for the default prefix
	binding *binding
}

type tagName struct {
	str       string
	localPart *string
	prefix    *string
	uriLen    int
}

type tag struct {
	parent   *tag
	rawName  []byte // the name in the document's encoding, a copy
	name     tagName
	bindings *binding
	nameHeld int // the longest name.str it has held, charged
}

type entity struct {
	name      string
	text      []byte // nil for an external entity
	processed int
	systemID  *string
	base      *string
	publicID  *string
	notation  *string
	open      bool
	isParam   bool
	// isInternal: declared in the internal subset outside a parameter entity.
	isInternal bool
}

type contentScaffold struct {
	typ        ContentType
	quant      ContentQuant
	name       string
	firstchild int
	lastchild  int
	childcnt   int
	nextsib    int
}

type attributeID struct {
	name           string
	prefix         *prefix
	maybeTokenized bool
	xmlns          bool
	// specified is the scratch flag libexpat keeps in the byte before the name: 1 while an attribute
	// of this name is being stored, 2 for a prefixed one awaiting expansion.
	specified byte
}

type defaultAttribute struct {
	id      *attributeID
	isCdata bool
	value   *string
}

type elementType struct {
	name        string
	prefix      *prefix
	idAtt       *attributeID
	defaultAtts []defaultAttribute
}

// table is a HASH_TABLE: lookups by name, iteration in insertion order.
type table[T any] struct {
	m     map[string]*T
	order []*T
	bytes int // what the entries hold, for the memory charge
}

func (t *table[T]) get(name string) *T { return t.m[name] }

// lookup is libexpat's lookup with a createSize: the entry, made by mk when absent, and whether it
// was made.
func (t *table[T]) lookup(name string, mk func() *T) (*T, bool) {
	if v, ok := t.m[name]; ok {
		return v, false
	}
	if t.m == nil {
		t.m = map[string]*T{}
	}
	v := mk()
	t.m[name] = v
	t.order = append(t.order, v)
	t.bytes += len(name) + int(unsafe.Sizeof(*v)) + tableEntryOverhead
	return v, true
}

// tableEntryOverhead is what a map entry and its order slot take besides the name and the value.
const tableEntryOverhead = 64

func (t *table[T]) clear() { t.m, t.order, t.bytes = nil, nil, 0 }

type dtd struct {
	generalEntities table[entity]
	elementTypes    table[elementType]
	attributeIDs    table[attributeID]
	prefixes        table[prefix]
	pool            stringPool
	entityValuePool stringPool
	// keepProcessing is false once a parameter entity reference has been skipped.
	keepProcessing bool
	// hasParamEntityRefs is true once an internal or external PE reference has been encountered,
	// including the reference to an external subset.
	hasParamEntityRefs bool
	standalone         bool
	// paramEntityRead: an external PE has been read.
	paramEntityRead bool
	paramEntities   table[entity]
	defaultPrefix   prefix

	// the scaffolding for building a content model
	inEldecl         bool
	scaffold         []contentScaffold
	contentStringLen uint
	scaffCount       int
	scaffLevel       int
	scaffIndex       []int

	// held is what the declarations hold besides the tables and pools; charged what was granted.
	held    int
	charged int
}

func newDTD() *dtd {
	return &dtd{keepProcessing: true}
}

func (d *dtd) reset() {
	d.generalEntities.clear()
	d.paramEntityRead = false
	d.paramEntities.clear()
	d.elementTypes.clear()
	d.attributeIDs.clear()
	d.prefixes.clear()
	d.pool.clear()
	d.entityValuePool.clear()
	d.defaultPrefix = prefix{}
	d.inEldecl = false
	d.scaffIndex = nil
	d.scaffold = nil
	d.scaffLevel = 0
	d.scaffCount = 0
	d.contentStringLen = 0
	d.keepProcessing = true
	d.hasParamEntityRefs = false
	d.standalone = false
}

type openInternalEntity struct {
	internalEventPtr    int
	internalEventEndPtr int
	next                *openInternalEntity
	entity              *entity
	startTagLevel       int
	betweenDecl         bool // WFC: PE Between Declarations
}

type accounting struct {
	countBytesDirect           uint64
	countBytesIndirect         uint64
	maximumAmplificationFactor float32
	activationThresholdBytes   uint64
}

type entityStats struct {
	countEverOpened  uint
	currentDepth     uint
	maximumDepthSeen uint
}

type processor func(p *Parser, start, end int, endPtr *int) Error

// Parser is struct XML_ParserStruct. The handlers are its exported fields (XML_SetXxxHandler); a
// handler's user data is its closure.
type Parser struct {
	StartElementHandler          func(name string, atts []string)
	EndElementHandler            func(name string)
	CharacterDataHandler         func(s []byte)
	ProcessingInstructionHandler func(target, data string)
	CommentHandler               func(data string)
	StartCdataSectionHandler     func()
	EndCdataSectionHandler       func()
	defaultHandler               func(s []byte)
	StartDoctypeDeclHandler      func(doctypeName string, sysid, pubid *string, hasInternalSubset bool)
	EndDoctypeDeclHandler        func()
	UnparsedEntityDeclHandler    func(entityName string, base, systemID, publicID *string, notationName string)
	NotationDeclHandler          func(notationName string, base, systemID, publicID *string)
	StartNamespaceDeclHandler    func(prefix, uri *string)
	EndNamespaceDeclHandler      func(prefix *string)
	NotStandaloneHandler         func() bool
	// ExternalEntityRefHandler gets the context for ExternalEntityParserCreate (nil for a parameter
	// entity); false is XML_ERROR_EXTERNAL_ENTITY_HANDLING.
	ExternalEntityRefHandler func(context *string, base, systemID, publicID *string) bool
	SkippedEntityHandler     func(entityName string, isParameterEntity bool)
	UnknownEncodingHandler   func(name string, info *EncodingInfo) bool
	ElementDeclHandler       func(name string, model *Content)
	AttlistDeclHandler       func(elname, attname, attType string, dflt *string, isRequired bool)
	EntityDeclHandler        func(entityName string, isParameterEntity bool, value *string, base, systemID, publicID, notationName *string)
	XMLDeclHandler           func(version, encoding *string, standalone int)

	// The parse buffer: buffer[:bufferLim] allocated, buffer[bufferPtr:bufferEnd] to be parsed.
	buffer                  []byte
	bufferPtr               int
	bufferEnd               int
	parseEndByteIndex       int64
	parseEndPtr             int
	partialTokenBytesBefore int
	reparseDeferralEnabled  bool
	lastBufferRequestSize   int
	dataBuf                 []byte

	encoding                      *encoding
	initEncoding                  encoding
	internalEncoding              *encoding
	protocolEncodingName          *string
	ns                            bool
	nsTriplets                    bool
	unknownEncodingRelease        func()
	prologState                   roleState
	processor                     processor
	errorCode                     Error
	eventPtr                      int
	eventEndPtr                   int
	positionPtr                   int
	openInternalEntities          *openInternalEntity
	freeInternalEntities          *openInternalEntity
	defaultExpandInternalEntities bool
	tagLevel                      int
	declEntity                    *entity
	doctypeName                   *string
	doctypeSysid                  *string
	doctypePubid                  *string
	declAttributeType             *string
	declNotationName              *string
	declNotationPublicID          *string
	declElementType               *elementType
	declAttributeID               *attributeID
	declAttributeIsCdata          bool
	declAttributeIsID             bool
	dtd                           *dtd
	curBase                       *string
	tagStack                      *tag
	freeTagList                   *tag
	inheritedBindings             *binding
	freeBindingList               *binding
	nSpecifiedAtts                int
	idAttIndex                    int
	atts                          []attribute
	// appAtts is the attribute list the start element handler gets: name, value, name, value...
	appAtts            []string
	appAttsBuf         []string
	position           position
	tempPool           stringPool
	temp2Pool          stringPool
	groupConnector     []byte
	namespaceSeparator byte
	parentParser       *Parser
	parsingStatus      ParsingStatus
	isParamEntity      bool
	useForeignDTD      bool
	paramEntityParsing ParamEntityParsing
	hashSecretSalt     uint64
	accounting         accounting
	entityStats        entityStats
	// chargeFn is told of the memory the parser comes to hold (SetMemoryCharge); charged is what it
	// granted, of held and what footprint measures; noMemory records a refusal.
	chargeFn func(n int) bool
	charged  int
	held     int
	noMemory bool
}

// ParserCreate is XML_ParserCreate: nil when encodingName is not one libexpat knows and no unknown
// encoding handler could supply it later is not checked here, as in C, only an allocation failure.
func ParserCreate(encodingName *string) *Parser {
	return parserCreate(encodingName, nil, nil)
}

// ParserCreateNS is XML_ParserCreateNS: namespace processing, sep separating an expanded name's parts.
func ParserCreateNS(encodingName *string, sep byte) *Parser {
	return parserCreate(encodingName, &sep, nil)
}

func parserCreate(encodingName *string, nameSep *byte, d *dtd) *Parser {
	p := &Parser{atts: make([]attribute, initAttsSize), dataBuf: make([]byte, initDataBufSize)}
	if d != nil {
		p.dtd = d
	} else {
		p.dtd = newDTD()
	}
	p.namespaceSeparator = '!'
	p.parserInit(encodingName)
	if nameSep != nil {
		p.ns = true
		p.internalEncoding = internalUtf8EncodingNS
		p.namespaceSeparator = *nameSep
	} else {
		p.internalEncoding = internalUtf8Encoding
	}
	return p
}

func (p *Parser) parserInit(encodingName *string) {
	p.processor = prologInitProcessor
	prologStateInit(&p.prologState)
	if encodingName != nil {
		s := *encodingName
		p.protocolEncodingName = &s
	}
	p.curBase = nil
	initEncoding(false, &p.initEncoding, &p.encoding, nil)
	p.StartElementHandler = nil
	p.EndElementHandler = nil
	p.CharacterDataHandler = nil
	p.ProcessingInstructionHandler = nil
	p.CommentHandler = nil
	p.StartCdataSectionHandler = nil
	p.EndCdataSectionHandler = nil
	p.defaultHandler = nil
	p.StartDoctypeDeclHandler = nil
	p.EndDoctypeDeclHandler = nil
	p.UnparsedEntityDeclHandler = nil
	p.NotationDeclHandler = nil
	p.StartNamespaceDeclHandler = nil
	p.EndNamespaceDeclHandler = nil
	p.NotStandaloneHandler = nil
	p.ExternalEntityRefHandler = nil
	p.SkippedEntityHandler = nil
	p.ElementDeclHandler = nil
	p.AttlistDeclHandler = nil
	p.EntityDeclHandler = nil
	p.XMLDeclHandler = nil
	p.bufferPtr = 0
	p.bufferEnd = 0
	p.parseEndByteIndex = 0
	p.parseEndPtr = -1
	p.partialTokenBytesBefore = 0
	p.reparseDeferralEnabled = true
	p.lastBufferRequestSize = 0
	p.declElementType = nil
	p.declAttributeID = nil
	p.declEntity = nil
	p.doctypeName = nil
	p.doctypeSysid = nil
	p.doctypePubid = nil
	p.declAttributeType = nil
	p.declNotationName = nil
	p.declNotationPublicID = nil
	p.declAttributeIsCdata = false
	p.declAttributeIsID = false
	p.position = position{}
	p.errorCode = ErrorNone
	p.eventPtr = -1
	p.eventEndPtr = -1
	p.positionPtr = -1
	p.openInternalEntities = nil
	p.defaultExpandInternalEntities = true
	p.tagLevel = 0
	p.tagStack = nil
	p.inheritedBindings = nil
	p.nSpecifiedAtts = 0
	p.unknownEncodingRelease = nil
	p.parentParser = nil
	p.parsingStatus.Parsing = Initialized
	p.isParamEntity = false
	p.useForeignDTD = false
	p.paramEntityParsing = ParamEntityParsingNever
	p.hashSecretSalt = 0
	p.accounting = accounting{maximumAmplificationFactor: maximumAmplificationDefault, activationThresholdBytes: activationThresholdDefault}
	p.entityStats = entityStats{}
}

// initEncodingName is initEncoding with the parser's namespace setting.
func (p *Parser) initEncodingName(name *string) bool {
	return initEncoding(p.ns, &p.initEncoding, &p.encoding, name)
}

// Reset is XML_ParserReset: false for an external entity parser.
func (p *Parser) Reset(encodingName *string) bool {
	if p.parentParser != nil {
		return false
	}
	for t := p.tagStack; t != nil; {
		next := t.parent
		t.parent = p.freeTagList
		p.moveToFreeBindingList(t.bindings)
		t.bindings = nil
		p.freeTagList = t
		t = next
	}
	for e := p.openInternalEntities; e != nil; {
		next := e.next
		e.next = p.freeInternalEntities
		p.freeInternalEntities = e
		e = next
	}
	p.moveToFreeBindingList(p.inheritedBindings)
	if p.unknownEncodingRelease != nil {
		p.unknownEncodingRelease()
	}
	p.tempPool.clear()
	p.temp2Pool.clear()
	p.protocolEncodingName = nil
	p.parserInit(encodingName)
	p.dtd.reset()
	return true
}

func (p *Parser) moveToFreeBindingList(bindings *binding) {
	for bindings != nil {
		b := bindings
		bindings = bindings.nextTagBinding
		b.nextTagBinding = p.freeBindingList
		p.freeBindingList = b
	}
}

// Free is XML_ParserFree: it releases an unknown encoding the parser still holds.
func (p *Parser) Free() {
	if p.unknownEncodingRelease != nil {
		p.unknownEncodingRelease()
		p.unknownEncodingRelease = nil
	}
}

// SetEncoding is XML_SetEncoding.
func (p *Parser) SetEncoding(encodingName *string) Status {
	if p.parsingStatus.Parsing == ParsingNow || p.parsingStatus.Parsing == Suspended {
		return StatusError
	}
	if encodingName == nil {
		p.protocolEncodingName = nil
	} else {
		s := *encodingName
		p.protocolEncodingName = &s
	}
	return StatusOK
}

// ExternalEntityParserCreate is XML_ExternalEntityParserCreate: a parser for the external entity the
// ExternalEntityRefHandler was called for, context nil for a parameter entity (the external subset).
func (p *Parser) ExternalEntityParserCreate(context *string, encodingName *string) *Parser {
	var newDTD *dtd
	if context == nil {
		newDTD = p.dtd
	}
	var np *Parser
	if p.ns {
		sep := p.namespaceSeparator
		np = parserCreate(encodingName, &sep, newDTD)
	} else {
		np = parserCreate(encodingName, nil, newDTD)
	}
	np.StartElementHandler = p.StartElementHandler
	np.EndElementHandler = p.EndElementHandler
	np.CharacterDataHandler = p.CharacterDataHandler
	np.ProcessingInstructionHandler = p.ProcessingInstructionHandler
	np.CommentHandler = p.CommentHandler
	np.StartCdataSectionHandler = p.StartCdataSectionHandler
	np.EndCdataSectionHandler = p.EndCdataSectionHandler
	np.defaultHandler = p.defaultHandler
	np.UnparsedEntityDeclHandler = p.UnparsedEntityDeclHandler
	np.NotationDeclHandler = p.NotationDeclHandler
	np.StartNamespaceDeclHandler = p.StartNamespaceDeclHandler
	np.EndNamespaceDeclHandler = p.EndNamespaceDeclHandler
	np.NotStandaloneHandler = p.NotStandaloneHandler
	np.ExternalEntityRefHandler = p.ExternalEntityRefHandler
	np.SkippedEntityHandler = p.SkippedEntityHandler
	np.UnknownEncodingHandler = p.UnknownEncodingHandler
	np.ElementDeclHandler = p.ElementDeclHandler
	np.AttlistDeclHandler = p.AttlistDeclHandler
	np.EntityDeclHandler = p.EntityDeclHandler
	np.XMLDeclHandler = p.XMLDeclHandler
	np.declElementType = p.declElementType
	np.defaultExpandInternalEntities = p.defaultExpandInternalEntities
	np.nsTriplets = p.nsTriplets
	np.hashSecretSalt = p.hashSecretSalt
	np.reparseDeferralEnabled = p.reparseDeferralEnabled
	np.parentParser = p
	np.paramEntityParsing = p.paramEntityParsing
	np.prologState.inEntityValue = p.prologState.inEntityValue
	np.chargeFn = p.chargeFn
	if context != nil {
		np.dtdCopy(np.dtd, p.dtd)
		if !np.setContext(context) {
			return nil
		}
		// What the copy holds is charged now: past the budget, the parser is not made.
		if np.account(); np.noMemory {
			np.Free()
			return nil
		}
		np.processor = externalEntityInitProcessor
	} else {
		// The DTD is shared between the document's root parser and external PE parsers, so setContext
		// must not be called: it would overwrite the prefixes' bindings with ones that die with this
		// parser.
		np.isParamEntity = true
		prologStateInitExternalEntity(&np.prologState)
		np.processor = externalParEntInitProcessor
	}
	return np
}

// SetDefaultHandler is XML_SetDefaultHandler: internal entity references are passed to it, not
// expanded. SetDefaultHandlerExpand is XML_SetDefaultHandlerExpand, which keeps them expanded.
func (p *Parser) SetDefaultHandler(h func(s []byte)) {
	p.defaultHandler = h
	p.defaultExpandInternalEntities = false
}

func (p *Parser) SetDefaultHandlerExpand(h func(s []byte)) {
	p.defaultHandler = h
	p.defaultExpandInternalEntities = true
}

// UseForeignDTD is XML_UseForeignDTD.
func (p *Parser) UseForeignDTD(useDTD bool) Error {
	if p.parsingStatus.Parsing == ParsingNow || p.parsingStatus.Parsing == Suspended {
		return ErrorCantChangeFeatureOnceParsing
	}
	p.useForeignDTD = useDTD
	return ErrorNone
}

// SetReturnNSTriplet is XML_SetReturnNSTriplet.
func (p *Parser) SetReturnNSTriplet(doNST bool) {
	if p.parsingStatus.Parsing == ParsingNow || p.parsingStatus.Parsing == Suspended {
		return
	}
	p.nsTriplets = doNST
}

// SetBase and GetBase are XML_SetBase and XML_GetBase.
func (p *Parser) SetBase(base *string) Status {
	if base != nil {
		s := *base
		p.curBase = &s
	} else {
		p.curBase = nil
	}
	return StatusOK
}

func (p *Parser) GetBase() *string { return p.curBase }

// GetSpecifiedAttributeCount and GetIdAttributeIndex are XML_GetSpecifiedAttributeCount and
// XML_GetIdAttributeIndex.
func (p *Parser) GetSpecifiedAttributeCount() int { return p.nSpecifiedAtts }
func (p *Parser) GetIdAttributeIndex() int        { return p.idAttIndex }

// SetParamEntityParsing is XML_SetParamEntityParsing.
func (p *Parser) SetParamEntityParsing(pe ParamEntityParsing) bool {
	if p.parsingStatus.Parsing == ParsingNow || p.parsingStatus.Parsing == Suspended {
		return false
	}
	p.paramEntityParsing = pe
	return true
}

// SetHashSalt is XML_SetHashSalt.
func (p *Parser) SetHashSalt(salt uint64) bool {
	if p.parentParser != nil {
		return p.parentParser.SetHashSalt(salt)
	}
	if p.parsingStatus.Parsing == ParsingNow || p.parsingStatus.Parsing == Suspended {
		return false
	}
	p.hashSecretSalt = salt
	return true
}

// SetBillionLaughsAttackProtectionMaximumAmplification and ...ActivationThreshold are their
// XML_SetBillionLaughsAttackProtection* namesakes.
func (p *Parser) SetBillionLaughsAttackProtectionMaximumAmplification(f float32) bool {
	if p.parentParser != nil || math.IsNaN(float64(f)) || f < 1.0 {
		return false
	}
	p.accounting.maximumAmplificationFactor = f
	return true
}

func (p *Parser) SetBillionLaughsAttackProtectionActivationThreshold(n uint64) bool {
	if p.parentParser != nil {
		return false
	}
	p.accounting.activationThresholdBytes = n
	return true
}

// SetReparseDeferralEnabled is XML_SetReparseDeferralEnabled.
func (p *Parser) SetReparseDeferralEnabled(enabled bool) bool {
	p.reparseDeferralEnabled = enabled
	return true
}

// ReparseDeferralEnabled reports the setting (pyexpat's GetReparseDeferralEnabled).
func (p *Parser) ReparseDeferralEnabled() bool { return p.reparseDeferralEnabled }

// callProcessor runs the processor, unless reparse deferral says a partial token should wait for
// significantly more data.
func (p *Parser) callProcessor(start, end int, endPtr *int) Error {
	haveNow := end - start
	if start < 0 || end < 0 {
		haveNow = 0
	}
	if p.reparseDeferralEnabled && !p.parsingStatus.FinalBuffer {
		// Don't try to parse a partial token again until the amount of available data has increased
		// significantly, but do try anyway if we're close to causing a reallocation.
		hadBefore := p.partialTokenBytesBefore
		availableBuffer := 0
		if p.buffer != nil {
			availableBuffer = p.bufferPtr
		}
		availableBuffer -= min(availableBuffer, contextBytes)
		if p.buffer != nil {
			availableBuffer += len(p.buffer) - p.bufferEnd
		}
		enough := haveNow >= 2*hadBefore || p.lastBufferRequestSize > availableBuffer
		if !enough {
			*endPtr = start
			return ErrorNone
		}
	}
	ret := p.processor(p, start, end, endPtr)
	if ret == ErrorNone {
		if *endPtr == start {
			p.partialTokenBytesBefore = haveNow
		} else {
			p.partialTokenBytesBefore = 0
		}
	}
	return ret
}

// startParsing is only valid for the root parser.
func (p *Parser) startParsing() bool {
	if p.hashSecretSalt == 0 {
		p.hashSecretSalt = generateHashSecretSalt()
	}
	if p.ns {
		// The implicit context is only set for the root parser: an external entity parser inherits it.
		s := implicitContext
		return p.setContext(&s)
	}
	return true
}

const implicitContext = "xml=http://www.w3.org/XML/1998/namespace"

// Parse is XML_Parse.
func (p *Parser) Parse(s []byte, isFinal bool) Status {
	switch p.parsingStatus.Parsing {
	case Suspended:
		p.errorCode = ErrorSuspended
		return StatusError
	case Finished:
		p.errorCode = ErrorFinished
		return StatusError
	case Initialized:
		if p.parentParser == nil && !p.startParsing() {
			p.errorCode = ErrorNoMemory
			return StatusError
		}
		fallthrough
	default:
		p.parsingStatus.Parsing = ParsingNow
	}
	buf := p.GetBuffer(len(s))
	if buf == nil {
		return StatusError
	}
	copy(buf, s)
	return p.ParseBuffer(len(s), isFinal)
}

// ParseBuffer is XML_ParseBuffer: len bytes have been written into the slice GetBuffer returned.
func (p *Parser) ParseBuffer(n int, isFinal bool) Status {
	result := StatusOK
	switch p.parsingStatus.Parsing {
	case Suspended:
		p.errorCode = ErrorSuspended
		return StatusError
	case Finished:
		p.errorCode = ErrorFinished
		return StatusError
	case Initialized:
		// Has someone called GetBuffer successfully before?
		if p.buffer == nil {
			p.errorCode = ErrorNoBuffer
			return StatusError
		}
		if p.parentParser == nil && !p.startParsing() {
			p.errorCode = ErrorNoMemory
			return StatusError
		}
		fallthrough
	default:
		p.parsingStatus.Parsing = ParsingNow
	}
	start := p.bufferPtr
	p.positionPtr = start
	p.bufferEnd += n
	p.parseEndPtr = p.bufferEnd
	p.parseEndByteIndex += int64(n)
	p.parsingStatus.FinalBuffer = isFinal
	p.errorCode = p.callProcessor(start, p.parseEndPtr, &p.bufferPtr)
	p.settleCharge()
	if p.errorCode != ErrorNone {
		p.eventEndPtr = p.eventPtr
		p.processor = errorProcessor
		return StatusError
	}
	switch p.parsingStatus.Parsing {
	case Suspended:
		result = StatusSuspended
	case Initialized, ParsingNow:
		if isFinal {
			p.parsingStatus.Parsing = Finished
			return result
		}
	}
	p.encoding.updatePosition(p.buffer, p.positionPtr, p.bufferPtr, &p.position)
	p.positionPtr = p.bufferPtr
	return result
}

// GetBuffer is XML_GetBuffer: room for n bytes at the end of the parse buffer, keeping up to
// XML_CONTEXT_BYTES already parsed; nil on an error, which ErrorCode reports.
func (p *Parser) GetBuffer(n int) []byte {
	if n < 0 {
		p.errorCode = ErrorNoMemory
		return nil
	}
	switch p.parsingStatus.Parsing {
	case Suspended:
		p.errorCode = ErrorSuspended
		return nil
	case Finished:
		p.errorCode = ErrorFinished
		return nil
	}
	// Whether or not the request succeeds, n seems to be the app's preferred buffer fill size.
	p.lastBufferRequestSize = n
	if n > len(p.buffer)-p.bufferEnd || p.buffer == nil {
		neededSize := int(int32(uint32(n) + uint32(p.bufferEnd-p.bufferPtr)))
		if neededSize < 0 {
			p.errorCode = ErrorNoMemory
			return nil
		}
		keep := min(p.bufferPtr, contextBytes)
		if keep > math.MaxInt32-neededSize {
			p.errorCode = ErrorNoMemory
			return nil
		}
		neededSize += keep
		if p.buffer != nil && neededSize <= len(p.buffer) {
			if keep < p.bufferPtr {
				offset := p.bufferPtr - keep
				copy(p.buffer, p.buffer[offset:p.bufferEnd])
				p.bufferEnd -= offset
				p.bufferPtr -= offset
			}
		} else {
			bufferSize := len(p.buffer)
			if bufferSize == 0 {
				bufferSize = initBufferSize
			}
			for {
				bufferSize = int(int32(2 * uint32(bufferSize)))
				if !(bufferSize < neededSize && bufferSize > 0) {
					break
				}
			}
			if bufferSize <= 0 || p.chargeFn != nil && !p.chargeFn(bufferSize-cap(p.buffer)) {
				p.errorCode = ErrorNoMemory
				return nil
			}
			if p.chargeFn != nil {
				p.charged += bufferSize - cap(p.buffer)
			}
			newBuf := make([]byte, bufferSize)
			if p.buffer != nil {
				copy(newBuf, p.buffer[p.bufferPtr-keep:p.bufferEnd])
				p.bufferEnd = p.bufferEnd - p.bufferPtr + keep
				p.bufferPtr = keep
			} else {
				p.bufferEnd = 0
				p.bufferPtr = 0
			}
			p.buffer = newBuf
		}
		p.eventPtr, p.eventEndPtr = -1, -1
		p.positionPtr = -1
	}
	return p.buffer[p.bufferEnd:]
}

// SetMemoryCharge sets what a parser reports the memory it comes to hold to, as XML_ParserCreate_MM's
// memory suite allocates it: charge(n) is told of n more bytes and refuses, false, what exceeds the
// budget. A refusal fails XML_GetBuffer as a failed allocation does; elsewhere it stops the parse at
// its next token and reports XML_ERROR_NO_MEMORY. An external entity parser reports to its parent's.
func (p *Parser) SetMemoryCharge(charge func(n int) bool) { p.chargeFn = charge }

// footprint is what the parser holds of its own: buffers, pools, attribute arrays, and the tags,
// bindings and open entities it made.
func (p *Parser) footprint() int {
	return cap(p.buffer) + cap(p.dataBuf) + cap(p.tempPool.cur) + cap(p.temp2Pool.cur) + cap(p.groupConnector) +
		cap(p.atts)*int(unsafe.Sizeof(attribute{})) + (cap(p.appAtts)+cap(p.appAttsBuf))*int(unsafe.Sizeof("")) + p.held
}

// footprint is what the DTD holds: its tables, the strings its pools made, the content model being
// built and what the declarations hold.
func (d *dtd) footprint() int {
	return d.generalEntities.bytes + d.elementTypes.bytes + d.attributeIDs.bytes + d.prefixes.bytes + d.paramEntities.bytes +
		d.pool.kept + cap(d.pool.cur) + d.entityValuePool.kept + cap(d.entityValuePool.cur) +
		cap(d.scaffold)*int(unsafe.Sizeof(contentScaffold{})) + cap(d.scaffIndex)*int(unsafe.Sizeof(0)) + d.held
}

// account charges what the parser and its DTD have come to hold since they were last charged. A
// refusal finishes the parse, which the next token's check of the parsing status then stops.
func (p *Parser) account() {
	if p.chargeFn == nil || p.noMemory {
		return
	}
	d := p.dtd
	pn, dn := p.footprint(), d.footprint()
	if delta := pn - p.charged + dn - d.charged; delta > 0 && !p.chargeFn(delta) {
		p.noMemory = true
		if p.parsingStatus.Parsing == ParsingNow || p.parsingStatus.Parsing == Suspended {
			p.parsingStatus.Parsing = Finished
		}
		return
	}
	p.charged, d.charged = pn, dn
}

// settleCharge charges what a processor run left, and turns a parse a refusal stopped into
// XML_ERROR_NO_MEMORY, the parser left as a failed allocation leaves it: parsing, its processor about
// to become errorProcessor.
func (p *Parser) settleCharge() {
	p.account()
	if p.noMemory {
		p.errorCode = ErrorNoMemory
		p.parsingStatus.Parsing = ParsingNow
	}
}

// StopParser is XML_StopParser.
func (p *Parser) StopParser(resumable bool) Status {
	switch p.parsingStatus.Parsing {
	case Suspended:
		if resumable {
			p.errorCode = ErrorSuspended
			return StatusError
		}
		p.parsingStatus.Parsing = Finished
	case Finished:
		p.errorCode = ErrorFinished
		return StatusError
	default:
		if resumable {
			if p.isParamEntity {
				p.errorCode = ErrorSuspendPE
				return StatusError
			}
			p.parsingStatus.Parsing = Suspended
		} else {
			p.parsingStatus.Parsing = Finished
		}
	}
	return StatusOK
}

// ResumeParser is XML_ResumeParser.
func (p *Parser) ResumeParser() Status {
	result := StatusOK
	if p.parsingStatus.Parsing != Suspended {
		p.errorCode = ErrorNotSuspended
		return StatusError
	}
	p.parsingStatus.Parsing = ParsingNow
	p.errorCode = p.callProcessor(p.bufferPtr, p.parseEndPtr, &p.bufferPtr)
	p.settleCharge()
	if p.errorCode != ErrorNone {
		p.eventEndPtr = p.eventPtr
		p.processor = errorProcessor
		return StatusError
	}
	switch p.parsingStatus.Parsing {
	case Suspended:
		result = StatusSuspended
	case Initialized, ParsingNow:
		if p.parsingStatus.FinalBuffer {
			p.parsingStatus.Parsing = Finished
			return result
		}
	}
	p.encoding.updatePosition(p.buffer, p.positionPtr, p.bufferPtr, &p.position)
	p.positionPtr = p.bufferPtr
	return result
}

// GetParsingStatus and ErrorCode are XML_GetParsingStatus and XML_GetErrorCode.
func (p *Parser) GetParsingStatus() ParsingStatus { return p.parsingStatus }
func (p *Parser) ErrorCode() Error                { return p.errorCode }

// CurrentByteIndex is XML_GetCurrentByteIndex, -1 when there is no current event.
func (p *Parser) CurrentByteIndex() int64 {
	if p.eventPtr >= 0 {
		return p.parseEndByteIndex - int64(p.parseEndPtr-p.eventPtr)
	}
	return -1
}

// CurrentByteCount is XML_GetCurrentByteCount.
func (p *Parser) CurrentByteCount() int {
	if p.eventEndPtr >= 0 && p.eventPtr >= 0 {
		return p.eventEndPtr - p.eventPtr
	}
	return 0
}

// InputContext is XML_GetInputContext: the buffer, the event's offset in it and its size; nil when
// there is no current event.
func (p *Parser) InputContext() (buf []byte, offset, size int) {
	if p.eventPtr >= 0 && p.buffer != nil {
		return p.buffer, p.eventPtr, p.bufferEnd
	}
	return nil, 0, 0
}

// CurrentLineNumber and CurrentColumnNumber are XML_GetCurrentLineNumber and
// XML_GetCurrentColumnNumber.
func (p *Parser) CurrentLineNumber() uint64 {
	if p.eventPtr >= 0 && p.eventPtr >= p.positionPtr {
		p.encoding.updatePosition(p.buffer, p.positionPtr, p.eventPtr, &p.position)
		p.positionPtr = p.eventPtr
	}
	return p.position.lineNumber + 1
}

func (p *Parser) CurrentColumnNumber() uint64 {
	if p.eventPtr >= 0 && p.eventPtr >= p.positionPtr {
		p.encoding.updatePosition(p.buffer, p.positionPtr, p.eventPtr, &p.position)
		p.positionPtr = p.eventPtr
	}
	return p.position.columnNumber
}

// DefaultCurrent is XML_DefaultCurrent.
func (p *Parser) DefaultCurrent() {
	if p.defaultHandler != nil {
		if e := p.openInternalEntities; e != nil {
			p.reportDefault(p.internalEncoding, e.entity.text, e.internalEventPtr, e.internalEventEndPtr)
		} else {
			p.reportDefault(p.encoding, p.buffer, p.eventPtr, p.eventEndPtr)
		}
	}
}

func errorProcessor(p *Parser, _, _ int, _ *int) Error { return p.errorCode }
