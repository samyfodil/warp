package runtime

import (
	"fmt"
	"math"
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/expat"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// The pyexpat module is Modules/pyexpat.c of CPython v3.12.3 over internal/py/expat, its libexpat
// 2.6.0 ported. A parser's Go side (the expat parser, the flags and the character data buffer) is
// r.xmlParsers[id], id held in its record; the handlers and the intern dict are fields of the record,
// which the collector traces, and the Go side goes when the collector frees the instance
// (xmlParserPass). An exception a handler raises waits in xmlParser.err, which stands for
// PyErr_Occurred, until the running Parse raises it.
//
// The memory the expat parser holds is reserved in the arena (xpBudget), so the memory cap covers it:
// what does not fit fails the parse with XML_ERROR_NO_MEMORY, as a failed allocation does in C.

const (
	xpStartElement = iota
	xpEndElement
	xpProcessingInstruction
	xpCharacterData
	xpUnparsedEntityDecl
	xpNotationDecl
	xpStartNamespaceDecl
	xpEndNamespaceDecl
	xpComment
	xpStartCdataSection
	xpEndCdataSection
	xpDefault
	xpDefaultHandlerExpand
	xpNotStandalone
	xpExternalEntityRef
	xpStartDoctypeDecl
	xpEndDoctypeDecl
	xpEntityDecl
	xpXMLDecl
	xpElementDecl
	xpAttlistDecl
	xpSkippedEntity
	xpHandlers
)

// xpHandlerInfo is handler_info: each handler's attribute, and the name and pyexpat.c line of the
// frame call_with_frame adds to a traceback through it.
var xpHandlerInfo = [xpHandlers]struct {
	attr, frame string
	line        int
}{
	{"StartElementHandler", "StartElement", 423}, {"EndElementHandler", "EndElement", 475},
	{"ProcessingInstructionHandler", "ProcessingInstruction", 479}, {"CharacterDataHandler", "CharacterData", 288},
	{"UnparsedEntityDeclHandler", "UnparsedEntityDecl", 485}, {"NotationDeclHandler", "NotationDecl", 619},
	{"StartNamespaceDeclHandler", "StartNamespaceDecl", 629}, {"EndNamespaceDeclHandler", "EndNamespaceDecl", 636},
	{"CommentHandler", "Comment", 641}, {"StartCdataSectionHandler", "StartCdataSection", 645},
	{"EndCdataSectionHandler", "EndCdataSection", 649}, {"DefaultHandler", "Default", 653},
	{"DefaultHandlerExpand", "DefaultHandlerExpand", 657}, {"NotStandaloneHandler", "NotStandalone", 662},
	{"ExternalEntityRefHandler", "ExternalEntityRef", 666}, {"StartDoctypeDeclHandler", "StartDoctypeDecl", 681},
	{"EndDoctypeDeclHandler", "EndDoctypeDecl", 689}, {"EntityDeclHandler", "EntityDecl", 497},
	{"XmlDeclHandler", "XmlDecl", 514}, {"ElementDeclHandler", "ElementDecl", 583},
	{"AttlistDeclHandler", "AttlistDecl", 598}, {"SkippedEntityHandler", "SkippedEntity", 611},
}

// xpFile is pyexpat.c's __FILE__, as a CPython built in its source tree names it.
const xpFile = "./Modules/pyexpat.c"

// The fields of a parser's record: its id, the intern dict (None for none), the list of arena cells
// its budget reserved and the handlers (None for NULL).
const (
	xpfID = iota
	xpfIntern
	xpfBallast
	xpfHandler0
)

const (
	xpCharacterDataBufferSize = 8192
	xpMaxChunkSize            = 1 << 20
	xpBufSize                 = 2048
	// xpReserveChunk is the least arena a budget reserves at a time.
	xpReserveChunk = 64 << 10
)

// xpBudget is what the expat parsers of one document hold, a parser and the external entity parsers
// made from it, and the arena it reserved for that: empty cells, their bodies never written, in the
// list their records share, so the reservation lasts while any of them lives.
type xpBudget struct {
	held, reserved int
	list           Value
}

// xpErrorNames are the names pyexpat.errors gives the expat error codes from 1.
var xpErrorNames = [...]string{"XML_ERROR_NO_MEMORY", "XML_ERROR_SYNTAX", "XML_ERROR_NO_ELEMENTS", "XML_ERROR_INVALID_TOKEN",
	"XML_ERROR_UNCLOSED_TOKEN", "XML_ERROR_PARTIAL_CHAR", "XML_ERROR_TAG_MISMATCH", "XML_ERROR_DUPLICATE_ATTRIBUTE",
	"XML_ERROR_JUNK_AFTER_DOC_ELEMENT", "XML_ERROR_PARAM_ENTITY_REF", "XML_ERROR_UNDEFINED_ENTITY",
	"XML_ERROR_RECURSIVE_ENTITY_REF", "XML_ERROR_ASYNC_ENTITY", "XML_ERROR_BAD_CHAR_REF", "XML_ERROR_BINARY_ENTITY_REF",
	"XML_ERROR_ATTRIBUTE_EXTERNAL_ENTITY_REF", "XML_ERROR_MISPLACED_XML_PI", "XML_ERROR_UNKNOWN_ENCODING",
	"XML_ERROR_INCORRECT_ENCODING", "XML_ERROR_UNCLOSED_CDATA_SECTION", "XML_ERROR_EXTERNAL_ENTITY_HANDLING",
	"XML_ERROR_NOT_STANDALONE", "XML_ERROR_UNEXPECTED_STATE", "XML_ERROR_ENTITY_DECLARED_IN_PE",
	"XML_ERROR_FEATURE_REQUIRES_XML_DTD", "XML_ERROR_CANT_CHANGE_FEATURE_ONCE_PARSING", "XML_ERROR_UNBOUND_PREFIX",
	"XML_ERROR_UNDECLARING_PREFIX", "XML_ERROR_INCOMPLETE_PE", "XML_ERROR_XML_DECL", "XML_ERROR_TEXT_DECL",
	"XML_ERROR_PUBLICID", "XML_ERROR_SUSPENDED", "XML_ERROR_NOT_SUSPENDED", "XML_ERROR_ABORTED", "XML_ERROR_FINISHED",
	"XML_ERROR_SUSPEND_PE", "XML_ERROR_RESERVED_PREFIX_XML", "XML_ERROR_RESERVED_PREFIX_XMLNS",
	"XML_ERROR_RESERVED_NAMESPACE_URI", "XML_ERROR_INVALID_ARGUMENT", "XML_ERROR_NO_BUFFER",
	"XML_ERROR_AMPLIFICATION_LIMIT_BREACH"}

// xmlParser is the Go side of an xmlparseobject.
type xmlParser struct {
	r          *Runtime
	self       Value
	st         mem.Ref
	p          *expat.Parser
	ordered    bool
	specified  bool
	inCallback bool
	nsPrefixes bool
	// buf is the character data buffer, nil when buffer_text is off; its length is buffer_used.
	buf     []byte
	bufSize int
	err     error
	budget  *xpBudget
}

// xmlParserPass runs before the sweep: a parser whose instance is left unmarked loses its Go side
// (xmlparse_dealloc).
func (r *Runtime) xmlParserPass() {
	for id, x := range r.xmlParsers {
		if ref := mem.Ref(x.self.Payload); !r.marked(ref) {
			x.p.Free()
			delete(r.xmlParsers, id)
		}
	}
}

// cstr is a NUL-terminated XML_Char string as C reads it: up to its first NUL.
func cstr(s string) string {
	if i := strings.IndexByte(s, 0); i >= 0 {
		return s[:i]
	}
	return s
}

// newXMLParser makes a parser object over p, its handlers unset (newxmlparseobject), charging
// budget, a new one when nil.
func (r *Runtime) newXMLParser(p *expat.Parser, intern Value, budget *xpBudget) (*xmlParser, error) {
	if budget == nil {
		l, err := r.newList(nil)
		if err != nil {
			p.Free()
			return nil, err
		}
		budget = &xpBudget{list: l}
	}
	r.xmlParserID++
	id := r.xmlParserID
	fields := make([]Value, xpfHandler0+xpHandlers)
	fields[xpfID], fields[xpfIntern], fields[xpfBallast] = rawInt(int64(id)), intern, budget.list
	for i := range xpHandlers {
		fields[xpfHandler0+i] = None
	}
	self, err := r.ioNew(r.hostClasses["pyexpat.xmlparser"], ioXMLParser, fields...)
	if err != nil {
		p.Free()
		return nil, err
	}
	st, _, _ := r.ioKind(self)
	x := &xmlParser{r: r, self: self, st: st, p: p, bufSize: xpCharacterDataBufferSize, budget: budget}
	p.UnknownEncodingHandler = x.unknownEncoding
	p.SetMemoryCharge(x.charge)
	if r.xmlParsers == nil {
		r.xmlParsers = map[int]*xmlParser{}
	}
	r.xmlParsers[id] = x
	return x, nil
}

// charge is the expat parser's memory suite: n more bytes held, granted when the budget's
// reservation covers them or the arena has room to extend it.
func (x *xmlParser) charge(n int) bool {
	b := x.budget
	if b.held+n <= b.reserved {
		b.held += n
		return true
	}
	size := max(xpReserveChunk, b.held+n-b.reserved)
	if size > math.MaxUint32-64 {
		return false
	}
	ref, err := x.r.m.AllocStringN(value.TagString, 0, uint32(size))
	if err != nil {
		return false
	}
	if err := x.r.listAppend(mem.Ref(b.list.Payload), Value{Kind: model.KBytes, Payload: uint64(ref)}); err != nil {
		return false
	}
	b.reserved += size
	b.held += n
	return true
}

// xmlParserOf is self's parser, or the TypeError a method descriptor raises for another type.
func (r *Runtime) xmlParserOf(self Value, method string) (*xmlParser, error) {
	if st, k, ok := r.ioKind(self); ok && k == ioXMLParser {
		if x, ok := r.xmlParsers[int(r.ioInt(st, xpfID))]; ok {
			return x, nil
		}
	}
	return nil, raise("TypeError", "descriptor '%s' for 'pyexpat.xmlparser' objects doesn't apply to a '%s' object", method, r.typeName(self))
}

func (x *xmlParser) handler(i int) Value { return x.r.ioField(x.st, xpfHandler0+i) }

func (x *xmlParser) have(i int) bool { return x.handler(i).Kind != model.KNone }

// takeErr is the exception a handler left, which the Python call running now raises.
func (x *xmlParser) takeErr() error {
	err := x.err
	x.err = nil
	return err
}

// install sets expat's handler i to the trampoline that calls the Python one, or clears it.
func (x *xmlParser) install(i int, on bool) {
	p := x.p
	switch i {
	case xpStartElement:
		p.StartElementHandler = nil
		if on {
			p.StartElementHandler = x.startElement
		}
	case xpEndElement:
		p.EndElementHandler = nil
		if on {
			p.EndElementHandler = x.endElement
		}
	case xpProcessingInstruction:
		p.ProcessingInstructionHandler = nil
		if on {
			p.ProcessingInstructionHandler = x.processingInstruction
		}
	case xpCharacterData:
		p.CharacterDataHandler = nil
		if on {
			p.CharacterDataHandler = x.characterData
		}
	case xpUnparsedEntityDecl:
		p.UnparsedEntityDeclHandler = nil
		if on {
			p.UnparsedEntityDeclHandler = x.unparsedEntityDecl
		}
	case xpNotationDecl:
		p.NotationDeclHandler = nil
		if on {
			p.NotationDeclHandler = x.notationDecl
		}
	case xpStartNamespaceDecl:
		p.StartNamespaceDeclHandler = nil
		if on {
			p.StartNamespaceDeclHandler = x.startNamespaceDecl
		}
	case xpEndNamespaceDecl:
		p.EndNamespaceDeclHandler = nil
		if on {
			p.EndNamespaceDeclHandler = x.endNamespaceDecl
		}
	case xpComment:
		p.CommentHandler = nil
		if on {
			p.CommentHandler = x.comment
		}
	case xpStartCdataSection:
		p.StartCdataSectionHandler = nil
		if on {
			p.StartCdataSectionHandler = func() { x.noArgs(xpStartCdataSection) }
		}
	case xpEndCdataSection:
		p.EndCdataSectionHandler = nil
		if on {
			p.EndCdataSectionHandler = func() { x.noArgs(xpEndCdataSection) }
		}
	case xpDefault:
		if on {
			p.SetDefaultHandler(func(s []byte) { x.dataLen(xpDefault, s) })
		} else {
			p.SetDefaultHandler(nil)
		}
	case xpDefaultHandlerExpand:
		if on {
			p.SetDefaultHandlerExpand(func(s []byte) { x.dataLen(xpDefaultHandlerExpand, s) })
		} else {
			p.SetDefaultHandlerExpand(nil)
		}
	case xpNotStandalone:
		p.NotStandaloneHandler = nil
		if on {
			p.NotStandaloneHandler = x.notStandalone
		}
	case xpExternalEntityRef:
		p.ExternalEntityRefHandler = nil
		if on {
			p.ExternalEntityRefHandler = x.externalEntityRef
		}
	case xpStartDoctypeDecl:
		p.StartDoctypeDeclHandler = nil
		if on {
			p.StartDoctypeDeclHandler = x.startDoctypeDecl
		}
	case xpEndDoctypeDecl:
		p.EndDoctypeDeclHandler = nil
		if on {
			p.EndDoctypeDeclHandler = func() { x.noArgs(xpEndDoctypeDecl) }
		}
	case xpEntityDecl:
		p.EntityDeclHandler = nil
		if on {
			p.EntityDeclHandler = x.entityDecl
		}
	case xpXMLDecl:
		p.XMLDeclHandler = nil
		if on {
			p.XMLDeclHandler = x.xmlDecl
		}
	case xpElementDecl:
		p.ElementDeclHandler = nil
		if on {
			p.ElementDeclHandler = x.elementDecl
		}
	case xpAttlistDecl:
		p.AttlistDeclHandler = nil
		if on {
			p.AttlistDeclHandler = x.attlistDecl
		}
	case xpSkippedEntity:
		p.SkippedEntityHandler = nil
		if on {
			p.SkippedEntityHandler = x.skippedEntity
		}
	}
}

// flagError is flag_error: every handler cleared, and external entity references refused.
func (x *xmlParser) flagError() {
	for i := range xpHandlers {
		x.r.ioSetField(x.st, xpfHandler0+i, None)
		x.install(i, false)
	}
	x.p.ExternalEntityRefHandler = func(context, base, systemID, publicID *string) bool { return false }
}

// event calls handler i with the arguments build makes, the values made along the way let go
// afterwards; conv takes the result first. False is a failure, which leaves the exception, stops
// the parser when the handler raised it (call_with_frame) and clears the handlers.
func (x *xmlParser) event(i int, build func() ([]Value, error), conv func(Value) error) bool {
	r := x.r
	mark := len(r.roots)
	args, err := build()
	called := err == nil
	if called {
		h := x.handler(i)
		r.hold(h)
		x.inCallback = true
		var rv Value
		rv, err = r.call(h, args)
		x.inCallback = false
		if err == nil && conv != nil {
			if cerr := conv(rv); cerr != nil && x.err == nil {
				x.err = cerr
			}
		}
	}
	r.dropRoots(mark)
	if called && err != nil {
		err = r.tracebackAdd(err, xpHandlerInfo[i].frame, xpFile, xpHandlerInfo[i].line)
		x.p.StopParser(false)
	}
	if err != nil {
		if x.err == nil {
			x.err = err
		}
		x.flagError()
		return false
	}
	return true
}

// str is conv_string_to_unicode of a non-NULL string.
func (x *xmlParser) str(s string) (Value, error) {
	return x.r.decodeFrom(cstr(s), "utf-8", "strict")
}

// optStr is conv_string_to_unicode: None for NULL.
func (x *xmlParser) optStr(s *string) (Value, error) {
	if s == nil {
		return None, nil
	}
	return x.str(*s)
}

// strLen is conv_string_len_to_unicode of a string with its length.
func (x *xmlParser) strLen(s []byte) (Value, error) {
	return x.r.decodeFrom(string(s), "utf-8", "strict")
}

// intern is string_intern: the string the intern dict already holds for it, else it, entered there.
// NULL is None, which goes in the dict as well.
func (x *xmlParser) intern(s *string) (Value, error) {
	v, err := x.optStr(s)
	if err != nil {
		return Value{}, err
	}
	d := x.r.ioField(x.st, xpfIntern)
	if d.Kind == model.KNone {
		return v, nil
	}
	ref := mem.Ref(x.r.unwrap(d).Payload)
	if old, ok, err := x.r.dictGet(ref, v); err != nil || ok {
		return old, err
	}
	return v, x.r.dictSet(ref, v, v)
}

func (x *xmlParser) internStr(s string) (Value, error) { return x.intern(&s) }

// characterData is my_CharacterDataHandler: the data buffered when buffer_text is on.
func (x *xmlParser) characterData(data []byte) {
	if x.err != nil {
		return
	}
	if x.buf == nil {
		x.callCharacterHandler(data)
		return
	}
	if len(x.buf)+len(data) > x.bufSize {
		if x.flush() < 0 {
			return
		}
		// The handler may have changed; the rest is dropped when there is none now.
		if !x.have(xpCharacterData) {
			return
		}
	}
	switch {
	case len(data) > x.bufSize || x.buf == nil:
		x.callCharacterHandler(data)
		x.buf = x.buf[:0]
	default:
		x.buf = append(x.buf, data...)
	}
}

// callCharacterHandler is call_character_handler: 0, or -1 on an exception.
func (x *xmlParser) callCharacterHandler(data []byte) int {
	if !x.have(xpCharacterData) {
		return -1
	}
	if !x.event(xpCharacterData, func() ([]Value, error) {
		s, err := x.strLen(data)
		return []Value{s}, err
	}, nil) {
		x.p.CharacterDataHandler = func([]byte) {}
		return -1
	}
	return 0
}

// flush is flush_character_buffer.
func (x *xmlParser) flush() int {
	if len(x.buf) == 0 {
		return 0
	}
	rc := x.callCharacterHandler(x.buf)
	x.buf = x.buf[:0]
	return rc
}

// begin is what each handler checks before it calls the Python one: that it is set, no exception
// waits, and the buffered character data went first.
func (x *xmlParser) begin(i int) bool {
	return x.have(i) && x.err == nil && x.flush() >= 0
}

func (x *xmlParser) startElement(name string, atts []string) {
	if !x.begin(xpStartElement) {
		return
	}
	n := len(atts)
	if x.specified {
		n = x.p.GetSpecifiedAttributeCount()
	}
	x.event(xpStartElement, func() ([]Value, error) {
		r := x.r
		vals := make([]Value, 0, n)
		var d Value
		if !x.ordered {
			var err error
			if d, err = r.newDict(); err != nil {
				return nil, err
			}
		}
		for i := 0; i < n; i += 2 {
			k, err := x.internStr(atts[i])
			if err != nil {
				return nil, err
			}
			v, err := x.str(atts[i+1])
			if err != nil {
				return nil, err
			}
			if x.ordered {
				vals = append(vals, k, v)
			} else if err := r.dictSet(mem.Ref(d.Payload), k, v); err != nil {
				return nil, err
			}
		}
		if x.ordered {
			var err error
			if d, err = r.newList(vals); err != nil {
				return nil, err
			}
		}
		nm, err := x.internStr(name)
		return []Value{nm, d}, err
	}, nil)
}

func (x *xmlParser) endElement(name string) {
	if x.begin(xpEndElement) {
		x.event(xpEndElement, func() ([]Value, error) {
			v, err := x.internStr(name)
			return []Value{v}, err
		}, nil)
	}
}

// values builds a handler's arguments (Py_BuildValue). C leaves the order of a call's arguments
// open; GCC, which builds CPython on Linux, evaluates them last first, and the order the intern dict
// takes its strings in shows it.
func values(fs ...func() (Value, error)) ([]Value, error) {
	out := make([]Value, len(fs))
	for i := len(fs) - 1; i >= 0; i-- {
		v, err := fs[i]()
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

func (x *xmlParser) internOf(s *string) func() (Value, error) {
	return func() (Value, error) { return x.intern(s) }
}

func (x *xmlParser) strOf(s *string) func() (Value, error) {
	return func() (Value, error) { return x.optStr(s) }
}

func intOf(n int) func() (Value, error) { return func() (Value, error) { return Int(int64(n)), nil } }

func (x *xmlParser) processingInstruction(target, data string) {
	if x.begin(xpProcessingInstruction) {
		x.event(xpProcessingInstruction, func() ([]Value, error) {
			return values(x.internOf(&target), x.strOf(&data))
		}, nil)
	}
}

func (x *xmlParser) unparsedEntityDecl(entityName string, base, systemID, publicID *string, notationName string) {
	if x.begin(xpUnparsedEntityDecl) {
		x.event(xpUnparsedEntityDecl, func() ([]Value, error) {
			return values(x.internOf(&entityName), x.internOf(base), x.internOf(systemID), x.internOf(publicID), x.internOf(&notationName))
		}, nil)
	}
}

func (x *xmlParser) entityDecl(entityName string, isParameterEntity bool, val *string, base, systemID, publicID, notationName *string) {
	if x.begin(xpEntityDecl) {
		x.event(xpEntityDecl, func() ([]Value, error) {
			return values(x.internOf(&entityName), intOf(b2i(isParameterEntity)), func() (Value, error) {
				if val == nil {
					return None, nil
				}
				return x.strLen([]byte(*val))
			}, x.internOf(base), x.internOf(systemID), x.internOf(publicID), x.internOf(notationName))
		}, nil)
	}
}

func (x *xmlParser) xmlDecl(version, encoding *string, standalone int) {
	if x.begin(xpXMLDecl) {
		x.event(xpXMLDecl, func() ([]Value, error) {
			return values(x.strOf(version), x.strOf(encoding), intOf(standalone))
		}, nil)
	}
}

// contentModel is conv_content_model: (type, quant, name, children).
func (x *xmlParser) contentModel(m *expat.Content) (Value, error) {
	children := make([]Value, len(m.Children))
	for i := range m.Children {
		c, err := x.contentModel(&m.Children[i])
		if err != nil {
			return Value{}, err
		}
		children[i] = c
	}
	t, err := x.r.newTuple(children)
	if err != nil {
		return Value{}, err
	}
	name, err := x.optStr(m.Name)
	if err != nil {
		return Value{}, err
	}
	return x.r.newTuple([]Value{Int(int64(m.Type)), Int(int64(m.Quant)), name, t})
}

func (x *xmlParser) elementDecl(name string, m *expat.Content) {
	if x.begin(xpElementDecl) {
		x.event(xpElementDecl, func() ([]Value, error) {
			mv, err := x.contentModel(m)
			if err != nil {
				return nil, err
			}
			nm, err := x.internStr(name)
			return []Value{nm, mv}, err
		}, nil)
	}
}

func (x *xmlParser) attlistDecl(elname, attname, attType string, dflt *string, isRequired bool) {
	if x.begin(xpAttlistDecl) {
		x.event(xpAttlistDecl, func() ([]Value, error) {
			return values(x.internOf(&elname), x.internOf(&attname), x.strOf(&attType), x.strOf(dflt), intOf(b2i(isRequired)))
		}, nil)
	}
}

func (x *xmlParser) skippedEntity(entityName string, isParameterEntity bool) {
	if x.begin(xpSkippedEntity) {
		x.event(xpSkippedEntity, func() ([]Value, error) {
			return values(x.internOf(&entityName), intOf(b2i(isParameterEntity)))
		}, nil)
	}
}

func (x *xmlParser) notationDecl(notationName string, base, systemID, publicID *string) {
	if x.begin(xpNotationDecl) {
		x.event(xpNotationDecl, func() ([]Value, error) {
			return values(x.internOf(&notationName), x.internOf(base), x.internOf(systemID), x.internOf(publicID))
		}, nil)
	}
}

func (x *xmlParser) startNamespaceDecl(prefix, uri *string) {
	if x.begin(xpStartNamespaceDecl) {
		x.event(xpStartNamespaceDecl, func() ([]Value, error) {
			return values(x.internOf(prefix), x.internOf(uri))
		}, nil)
	}
}

func (x *xmlParser) endNamespaceDecl(prefix *string) {
	if x.begin(xpEndNamespaceDecl) {
		x.event(xpEndNamespaceDecl, func() ([]Value, error) { return values(x.internOf(prefix)) }, nil)
	}
}

func (x *xmlParser) comment(data string) {
	if x.begin(xpComment) {
		x.event(xpComment, func() ([]Value, error) { return values(x.strOf(&data)) }, nil)
	}
}

func (x *xmlParser) noArgs(i int) {
	if x.begin(i) {
		x.event(i, func() ([]Value, error) { return nil, nil }, nil)
	}
}

func (x *xmlParser) dataLen(i int, s []byte) {
	if x.begin(i) {
		x.event(i, func() ([]Value, error) {
			v, err := x.strLen(s)
			return []Value{v}, err
		}, nil)
	}
}

// intResult is INT_HANDLER's result: PyLong_AsLong of what the handler returned, -1 when that
// fails, the exception then waiting.
func (x *xmlParser) intResult(rc *int64) func(Value) error {
	return func(v Value) error {
		n, err := x.r.clinicLong(v)
		if err != nil {
			*rc = -1
			return err
		}
		*rc = n
		return nil
	}
}

func (x *xmlParser) notStandalone() bool {
	var rc int64
	if x.begin(xpNotStandalone) {
		x.event(xpNotStandalone, func() ([]Value, error) { return nil, nil }, x.intResult(&rc))
	}
	return rc != 0
}

func (x *xmlParser) externalEntityRef(context, base, systemID, publicID *string) bool {
	var rc int64
	if x.begin(xpExternalEntityRef) {
		x.event(xpExternalEntityRef, func() ([]Value, error) {
			return values(x.strOf(context), x.internOf(base), x.internOf(systemID), x.internOf(publicID))
		}, x.intResult(&rc))
	}
	return rc != 0
}

func (x *xmlParser) startDoctypeDecl(doctypeName string, sysid, pubid *string, hasInternalSubset bool) {
	if x.begin(xpStartDoctypeDecl) {
		x.event(xpStartDoctypeDecl, func() ([]Value, error) {
			return values(x.internOf(&doctypeName), x.internOf(sysid), x.internOf(pubid), intOf(b2i(hasInternalSubset)))
		}, nil)
	}
}

// xpTemplate is template_buffer: the bytes 0 to 255.
var xpTemplate = func() string {
	var b [256]byte
	for i := range b {
		b[i] = byte(i)
	}
	return string(b[:])
}()

// unknownEncoding is PyUnknownEncodingHandler: an encoding Python's codecs decode one byte to one
// character, the undecodable bytes invalid.
func (x *xmlParser) unknownEncoding(name string, info *expat.EncodingInfo) bool {
	if x.err != nil {
		return false
	}
	r := x.r
	mark := len(r.roots)
	defer func() { r.dropRoots(mark) }()
	u, err := r.decodeFrom(xpTemplate, cstr(name), "replace")
	if err != nil {
		x.err = err
		return false
	}
	cs := runes(r.m.ReadString(mem.Ref(u.Payload)))
	if len(cs) != 256 {
		x.err = raise("ValueError", "multi-byte encodings are not supported")
		return false
	}
	for i, c := range cs {
		info.Map[i] = int(c)
		if c == 0xfffd {
			info.Map[i] = -1
		}
	}
	return true
}

// raiseError is set_error: ExpatError for code, with its code, line and column.
func (x *xmlParser) raiseError(code expat.Error) error {
	r := x.r
	line, col := int32(x.p.CurrentLineNumber()), int32(x.p.CurrentColumnNumber())
	text, ok := expat.ErrorString(code)
	if !ok {
		text = "(null)"
	}
	msg, err := r.newStr(fmt.Sprintf("%s: line %d, column %d", text, line, col))
	if err != nil {
		return err
	}
	exc, err := r.call(r.hostClasses["pyexpat.ExpatError"], []Value{msg})
	if err != nil {
		return err
	}
	for _, a := range []moduleConst{{"code", Int(int64(code))}, {"offset", Int(int64(col))}, {"lineno", Int(int64(line))}} {
		if err := r.setAttr(exc, a.name, a.v); err != nil {
			return err
		}
	}
	return r.excError(exc)
}

// result is get_parse_result.
func (x *xmlParser) result(rv expat.Status) (Value, error) {
	if x.err != nil {
		return Value{}, x.takeErr()
	}
	if rv == expat.StatusError {
		return Value{}, x.raiseError(x.p.ErrorCode())
	}
	if x.flush() < 0 {
		return Value{}, x.takeErr()
	}
	return Int(int64(rv)), nil
}

// bufferExport holds an export of v's buffer while Go reads it, as a Py_buffer does, so a bytearray
// is not resized meanwhile; the func given back releases it.
func (r *Runtime) bufferExport(v Value) func() {
	u := r.mvStore(v)
	if u.Kind == model.KByteArray {
		r.addExports(u, 1)
	}
	if v.Kind == model.KMemView {
		r.mvAddExports(v, 1)
	}
	return func() {
		if u.Kind == model.KByteArray {
			r.addExports(u, -1)
		}
		if v.Kind == model.KMemView {
			r.mvAddExports(v, -1)
		}
	}
}

// xpCStr is the "str" converter, optionally accepting None (nil): its UTF-8, without NUL.
func (r *Runtime) xpCStr(fname, arg string, v Value, orNone bool) (*string, error) {
	if orNone && v.Kind == model.KNone {
		return nil, nil
	}
	u := r.unwrap(v)
	if u.Kind != value.KindString {
		want := "str"
		if orNone {
			want = "str or None"
		}
		got := r.typeName(v)
		if v.Kind == model.KNone {
			got = "None"
		}
		return nil, raise("TypeError", "%s() %s must be %s, not %s", fname, arg, want, got)
	}
	s, err := r.utf8Arg(u)
	if err != nil {
		return nil, err
	}
	if strings.IndexByte(s, 0) >= 0 {
		return nil, raise("ValueError", "embedded null character")
	}
	return &s, nil
}

const xmlParserCls = "pyexpat.xmlparser"

// xpMethod registers a METH_METHOD|METH_FASTCALL|METH_KEYWORDS method of xmlparser.
func xpMethod(name string, posonly, minpos, maxpos int, fn func(r *Runtime, x *xmlParser, a []Value) (Value, error)) {
	p := &clinicParser{name, posonly, nil}
	ioKw(xmlParserCls, name, func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(args) == 0 {
			return Value{}, raise("TypeError", "descriptor '%s' of 'pyexpat.xmlparser' object needs an argument", name)
		}
		x, err := r.xmlParserOf(args[0], name)
		if err != nil {
			return Value{}, err
		}
		a, err := p.unpack(args[1:], kwn, kwv, minpos, maxpos)
		if err != nil {
			return Value{}, err
		}
		return fn(r, x, a)
	})
}

// xpMethO registers a METH_O method, xpNoArgs a METH_NOARGS one.
func xpMethO(name string, fn func(r *Runtime, x *xmlParser, v Value) (Value, error)) {
	ioKw(xmlParserCls, name, func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(args) == 0 {
			return Value{}, raise("TypeError", "descriptor '%s' of 'pyexpat.xmlparser' object needs an argument", name)
		}
		x, err := r.xmlParserOf(args[0], name)
		if err != nil {
			return Value{}, err
		}
		if len(kwn) > 0 {
			return Value{}, raise("TypeError", "xmlparser.%s() takes no keyword arguments", name)
		}
		if len(args) != 2 {
			return Value{}, raise("TypeError", "xmlparser.%s() takes exactly one argument (%d given)", name, len(args)-1)
		}
		return fn(r, x, args[1])
	})
}

func xpNoArgs(name string, fn func(r *Runtime, x *xmlParser) (Value, error)) {
	ioKw(xmlParserCls, name, func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(args) == 0 {
			return Value{}, raise("TypeError", "descriptor '%s' of 'pyexpat.xmlparser' object needs an argument", name)
		}
		x, err := r.xmlParserOf(args[0], name)
		if err != nil {
			return Value{}, err
		}
		if len(kwn) > 0 {
			return Value{}, raise("TypeError", "xmlparser.%s() takes no keyword arguments", name)
		}
		if len(args) != 1 {
			return Value{}, raise("TypeError", "xmlparser.%s() takes no arguments (%d given)", name, len(args)-1)
		}
		return fn(r, x)
	})
}

// xpAttr registers a getset of xmlparser; a deletion reaches set as the zero Value.
func xpAttr(name string, get func(x *xmlParser) (Value, error), set func(x *xmlParser, v Value) error) {
	g := func(r *Runtime, self Value) (Value, error) {
		x, err := r.xmlParserOf(self, name)
		if err != nil {
			return Value{}, err
		}
		return get(x)
	}
	if set == nil {
		ioProp(xmlParserCls, name, g)
		return
	}
	ioPropSet(xmlParserCls, name, g, func(r *Runtime, self, v Value) error {
		x, err := r.xmlParserOf(self, name)
		if err != nil {
			return err
		}
		if v.Kind == 0 {
			return raise("RuntimeError", "Cannot delete attribute")
		}
		return set(x, v)
	})
	attrs := ioPropIDs[xmlParserCls]
	nullableSetters[attrs[len(attrs)-1].set] = true
}

// xpFlag is a getset over a bool of the parser, set to the truth of what is assigned.
func xpFlag(name string, field func(x *xmlParser) *bool, after func(x *xmlParser)) {
	xpAttr(name, func(x *xmlParser) (Value, error) { return Bool(*field(x)), nil }, func(x *xmlParser, v Value) error {
		b, err := x.r.truth(v)
		if err != nil {
			return err
		}
		*field(x) = b
		if after != nil {
			after(x)
		}
		return nil
	})
}

func lazyInit78() {
	xpMethod("Parse", 2, 1, 2, func(r *Runtime, x *xmlParser, a []Value) (Value, error) {
		isFinal := false
		if a[1].Kind != 0 {
			var err error
			if isFinal, err = r.truth(a[1]); err != nil {
				return Value{}, err
			}
		}
		var s []byte
		if u := r.unwrap(a[0]); u.Kind == value.KindString {
			t, err := r.utf8Arg(u)
			if err != nil {
				return Value{}, err
			}
			s = []byte(t)
			utf8 := "utf-8"
			x.p.SetEncoding(&utf8)
		} else {
			b, err := r.zlibBuffer(a[0])
			if err != nil {
				return Value{}, err
			}
			defer r.bufferExport(a[0])()
			s = b
		}
		for len(s) > xpMaxChunkSize {
			if rc := x.p.Parse(s[:xpMaxChunkSize], false); rc == expat.StatusError {
				return x.result(rc)
			}
			s = s[xpMaxChunkSize:]
		}
		return x.result(x.p.Parse(s, isFinal))
	})
	xpMethod("ParseFile", 1, 1, 1, func(r *Runtime, x *xmlParser, a []Value) (Value, error) {
		read, err := r.getAttr(a[0], "read")
		if err != nil {
			if r.errIs(err, "AttributeError") {
				return Value{}, raise("TypeError", "argument must have 'read' attribute")
			}
			return Value{}, err
		}
		r.hold(read)
		rv := expat.StatusOK
		for {
			buf := x.p.GetBuffer(xpBufSize)
			if buf == nil {
				return x.result(expat.StatusError)
			}
			n, err := r.xpReadInto(buf, read)
			if err != nil {
				return Value{}, err
			}
			rv = x.p.ParseBuffer(n, n == 0)
			if x.err != nil {
				return Value{}, x.takeErr()
			}
			if rv == expat.StatusError || n == 0 {
				break
			}
		}
		return x.result(rv)
	})
	xpMethO("SetBase", func(r *Runtime, x *xmlParser, v Value) (Value, error) {
		base, err := r.xpCStr("SetBase", "argument", v, false)
		if err != nil {
			return Value{}, err
		}
		if x.p.SetBase(base) == expat.StatusError {
			return Value{}, raise("MemoryError", "")
		}
		return None, nil
	})
	xpNoArgs("GetBase", func(r *Runtime, x *xmlParser) (Value, error) { return x.optStr(x.p.GetBase()) })
	xpNoArgs("GetInputContext", func(r *Runtime, x *xmlParser) (Value, error) {
		if !x.inCallback {
			return None, nil
		}
		buf, off, size := x.p.InputContext()
		if buf == nil {
			return None, nil
		}
		return r.newBytes(string(buf[off:size]))
	})
	xpMethod("ExternalEntityParserCreate", 2, 1, 2, func(r *Runtime, x *xmlParser, a []Value) (Value, error) {
		context, err := r.xpCStr("ExternalEntityParserCreate", "argument 1", a[0], true)
		if err != nil {
			return Value{}, err
		}
		var encoding *string
		if a[1].Kind != 0 {
			if encoding, err = r.xpCStr("ExternalEntityParserCreate", "argument 2", a[1], false); err != nil {
				return Value{}, err
			}
		}
		p := x.p.ExternalEntityParserCreate(context, encoding)
		if p == nil {
			return Value{}, raise("MemoryError", "")
		}
		n, err := r.newXMLParser(p, r.ioField(x.st, xpfIntern), x.budget)
		if err != nil {
			return Value{}, err
		}
		n.bufSize, n.ordered, n.specified, n.nsPrefixes = x.bufSize, x.ordered, x.specified, x.nsPrefixes
		if x.buf != nil {
			n.buf = make([]byte, 0, n.bufSize)
		}
		for i := range xpHandlers {
			if h := x.handler(i); h.Kind != model.KNone {
				r.ioSetField(n.st, xpfHandler0+i, h)
				n.install(i, true)
			}
		}
		return n.self, nil
	})
	xpMethO("SetParamEntityParsing", func(r *Runtime, x *xmlParser, v Value) (Value, error) {
		flag, err := r.clinicInt(v)
		if err != nil {
			return Value{}, err
		}
		return Int(int64(b2i(x.p.SetParamEntityParsing(expat.ParamEntityParsing(flag))))), nil
	})
	xpMethod("UseForeignDTD", 1, 0, 1, func(r *Runtime, x *xmlParser, a []Value) (Value, error) {
		flag := true
		if a[0].Kind != 0 {
			var err error
			if flag, err = r.truth(a[0]); err != nil {
				return Value{}, err
			}
		}
		if rc := x.p.UseForeignDTD(flag); rc != expat.ErrorNone {
			return Value{}, x.raiseError(rc)
		}
		return None, nil
	})
	xpMethO("SetReparseDeferralEnabled", func(r *Runtime, x *xmlParser, v Value) (Value, error) {
		b, err := r.truth(v)
		if err != nil {
			return Value{}, err
		}
		x.p.SetReparseDeferralEnabled(b)
		return None, nil
	})
	xpNoArgs("GetReparseDeferralEnabled", func(r *Runtime, x *xmlParser) (Value, error) {
		return Bool(x.p.ReparseDeferralEnabled()), nil
	})

	ioMember(xmlParserCls, "intern", func(r *Runtime, self Value) (Value, error) {
		x, err := r.xmlParserOf(self, "intern")
		if err != nil {
			return Value{}, err
		}
		return r.ioField(x.st, xpfIntern), nil
	})
	for _, g := range []struct {
		name string
		get  func(p *expat.Parser) int64
	}{
		{"ErrorCode", func(p *expat.Parser) int64 { return int64(p.ErrorCode()) }},
		{"ErrorLineNumber", func(p *expat.Parser) int64 { return int64(p.CurrentLineNumber()) }},
		{"ErrorColumnNumber", func(p *expat.Parser) int64 { return int64(p.CurrentColumnNumber()) }},
		{"ErrorByteIndex", func(p *expat.Parser) int64 { return p.CurrentByteIndex() }},
		{"CurrentLineNumber", func(p *expat.Parser) int64 { return int64(p.CurrentLineNumber()) }},
		{"CurrentColumnNumber", func(p *expat.Parser) int64 { return int64(p.CurrentColumnNumber()) }},
		{"CurrentByteIndex", func(p *expat.Parser) int64 { return p.CurrentByteIndex() }},
	} {
		xpAttr(g.name, func(x *xmlParser) (Value, error) { return Int(g.get(x.p)), nil }, nil)
	}
	xpAttr("buffer_size", func(x *xmlParser) (Value, error) { return Int(int64(x.bufSize)), nil }, func(x *xmlParser, v Value) error {
		r := x.r
		if !isIntLike(r.unwrap(v)) {
			return raise("TypeError", "buffer_size must be an integer")
		}
		n, err := r.clinicLong(v)
		if err != nil {
			return err
		}
		if n <= 0 {
			return raise("ValueError", "buffer_size must be greater than zero")
		}
		if n == int64(x.bufSize) {
			return nil
		}
		if n > math.MaxInt32 {
			return raise("ValueError", "buffer_size must not be greater than %d", math.MaxInt32)
		}
		if len(x.buf) != 0 && x.flush() < 0 {
			return x.takeErr()
		}
		x.buf, x.bufSize = make([]byte, 0, n), int(n)
		return nil
	})
	xpAttr("buffer_text", func(x *xmlParser) (Value, error) { return Bool(x.buf != nil), nil }, func(x *xmlParser, v Value) error {
		b, err := x.r.truth(v)
		if err != nil {
			return err
		}
		switch {
		case b && x.buf == nil:
			x.buf = make([]byte, 0, x.bufSize)
		case !b && x.buf != nil:
			if x.flush() < 0 {
				return x.takeErr()
			}
			x.buf = nil
		}
		return nil
	})
	xpAttr("buffer_used", func(x *xmlParser) (Value, error) { return Int(int64(len(x.buf))), nil }, nil)
	xpFlag("namespace_prefixes", func(x *xmlParser) *bool { return &x.nsPrefixes }, func(x *xmlParser) { x.p.SetReturnNSTriplet(x.nsPrefixes) })
	xpFlag("ordered_attributes", func(x *xmlParser) *bool { return &x.ordered }, nil)
	xpFlag("specified_attributes", func(x *xmlParser) *bool { return &x.specified }, nil)
	for i := range xpHandlers {
		xpAttr(xpHandlerInfo[i].attr, func(x *xmlParser) (Value, error) { return x.handler(i), nil }, func(x *xmlParser, v Value) error {
			// The buffered data goes to the character data handler it was buffered for.
			if i == xpCharacterData && x.flush() < 0 {
				return x.takeErr()
			}
			if v.Kind == model.KNone {
				x.r.ioSetField(x.st, xpfHandler0+i, None)
				// A character data handler running now is replaced by one that calls nothing.
				if i == xpCharacterData && x.inCallback {
					x.p.CharacterDataHandler = func([]byte) {}
				} else {
					x.install(i, false)
				}
				return nil
			}
			x.r.ioSetField(x.st, xpfHandler0+i, v)
			x.install(i, true)
			return nil
		})
	}

	modKw("pyexpat", "ParserCreate", []string{"encoding", "namespace_separator", "intern"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		a := make([]Value, 3)
		copy(a, args)
		for i, k := range []string{"encoding", "namespace_separator", "intern"} {
			if v, ok := kw[k]; ok {
				a[i] = v
			}
		}
		var encoding, sep *string
		var err error
		if a[0].Kind != 0 {
			if encoding, err = r.xpCStr("ParserCreate", "argument 'encoding'", a[0], true); err != nil {
				return Value{}, err
			}
		}
		if a[1].Kind != 0 {
			if sep, err = r.xpCStr("ParserCreate", "argument 'namespace_separator'", a[1], true); err != nil {
				return Value{}, err
			}
		}
		if sep != nil && len(*sep) > 1 {
			return Value{}, raise("ValueError", "namespace_separator must be at most one character, omitted, or None")
		}
		intern := a[2]
		switch {
		case intern.Kind == model.KNone:
		case intern.Kind == 0:
			if intern, err = r.newDict(); err != nil {
				return Value{}, err
			}
		case r.unwrap(intern).Kind != model.KDict:
			return Value{}, raise("TypeError", "intern must be a dictionary")
		}
		var p *expat.Parser
		if sep != nil {
			var c byte
			if len(*sep) == 1 {
				c = (*sep)[0]
			}
			p = expat.ParserCreateNS(encoding, c)
		} else {
			p = expat.ParserCreate(encoding)
		}
		if p == nil {
			return Value{}, raise("RuntimeError", "XML_ParserCreate failed")
		}
		p.SetHashSalt(r.expatSalt)
		x, err := r.newXMLParser(p, intern, nil)
		if err != nil {
			return Value{}, err
		}
		return x.self, nil
	})
	modFn("pyexpat", "ErrorString", func(r *Runtime, args []Value) (Value, error) {
		code, err := r.clinicLong(args[0])
		if err != nil {
			return Value{}, err
		}
		s, ok := expat.ErrorString(expat.Error(int32(code)))
		if !ok {
			return None, nil
		}
		return r.newStr(s)
	})

	spec("pyexpat").consts = func(r *Runtime) ([]moduleConst, error) {
		doc, err := r.newStr("Python wrapper for Expat parser.")
		if err != nil {
			return nil, err
		}
		cdoc, err := r.newStr("XML parser")
		if err != nil {
			return nil, err
		}
		cls, err := r.goClass("pyexpat", "xmlparser", typeValue(tyObject), ioMembers[xmlParserCls], moduleConst{"__doc__", cdoc})
		if err != nil {
			return nil, err
		}
		r.hold(cls)
		if err := r.addNativeAttrs(cls, ioPropIDs[xmlParserCls]); err != nil {
			return nil, err
		}
		r.markFinal(cls, xmlParserCls)
		r.markNoNew(cls)
		if err := r.markNoDict(cls); err != nil {
			return nil, err
		}
		bases, err := r.newTuple([]Value{typeValue(typeIDs["Exception"])})
		if err != nil {
			return nil, err
		}
		errCls, err := r.goClassBases("xml.parsers.expat", "ExpatError", bases, nil)
		if err != nil {
			return nil, err
		}
		r.hold(errCls)
		if r.hostClasses == nil {
			r.hostClasses = map[string]Value{}
		}
		r.forever(cls)
		r.hostClasses[xmlParserCls] = cls
		r.forever(errCls)
		r.hostClasses["pyexpat.ExpatError"] = errCls
		version, err := r.newStr(expat.ExpatVersion())
		if err != nil {
			return nil, err
		}
		vinfo, err := r.newTuple([]Value{Int(expat.MajorVersion), Int(expat.MinorVersion), Int(expat.MicroVersion)})
		if err != nil {
			return nil, err
		}
		native, err := r.newStr("UTF-8")
		if err != nil {
			return nil, err
		}
		errors, err := r.xpErrorsModule()
		if err != nil {
			return nil, err
		}
		modelMod, err := r.xpSubmodule("pyexpat.model", "Constants used to interpret content model information.", []moduleConst{
			{"XML_CTYPE_EMPTY", Int(int64(expat.CTypeEmpty))}, {"XML_CTYPE_ANY", Int(int64(expat.CTypeAny))},
			{"XML_CTYPE_MIXED", Int(int64(expat.CTypeMixed))}, {"XML_CTYPE_NAME", Int(int64(expat.CTypeName))},
			{"XML_CTYPE_CHOICE", Int(int64(expat.CTypeChoice))}, {"XML_CTYPE_SEQ", Int(int64(expat.CTypeSeq))},
			{"XML_CQUANT_NONE", Int(int64(expat.CQuantNone))}, {"XML_CQUANT_OPT", Int(int64(expat.CQuantOpt))},
			{"XML_CQUANT_REP", Int(int64(expat.CQuantRep))}, {"XML_CQUANT_PLUS", Int(int64(expat.CQuantPlus))},
		})
		if err != nil {
			return nil, err
		}
		var feats []Value
		for _, f := range expat.GetFeatureList() {
			name, err := r.newStr(f.Name)
			if err != nil {
				return nil, err
			}
			t, err := r.newTuple([]Value{name, Int(int64(int32(f.Value)))})
			if err != nil {
				return nil, err
			}
			feats = append(feats, r.held(t))
		}
		features, err := r.newList(feats)
		if err != nil {
			return nil, err
		}
		capi, err := r.newCapsule("pyexpat.expat_CAPI")
		if err != nil {
			return nil, err
		}
		return []moduleConst{{"__doc__", doc}, {"error", errCls}, {"ExpatError", errCls}, {"XMLParserType", cls},
			{"EXPAT_VERSION", version}, {"version_info", vinfo}, {"native_encoding", native}, {"errors", errors},
			{"model", modelMod}, {"features", features},
			{"XML_PARAM_ENTITY_PARSING_NEVER", Int(int64(expat.ParamEntityParsingNever))},
			{"XML_PARAM_ENTITY_PARSING_UNLESS_STANDALONE", Int(int64(expat.ParamEntityParsingUnlessStandalone))},
			{"XML_PARAM_ENTITY_PARSING_ALWAYS", Int(int64(expat.ParamEntityParsingAlways))},
			{"expat_CAPI", capi}}, nil
	}
}

// xpReadInto is readinst: what read(len(buf)) returns, copied into buf.
func (r *Runtime) xpReadInto(buf []byte, read Value) (int, error) {
	v, err := r.call(read, []Value{Int(int64(len(buf)))})
	if err != nil {
		return 0, err
	}
	u := r.unwrap(v)
	if u.Kind != model.KBytes && u.Kind != model.KByteArray {
		return 0, raise("TypeError", "read() did not return a bytes object (type=%s)", r.typeName(v))
	}
	b := r.bytesOf(u)
	if len(b) > len(buf) {
		return 0, raise("ValueError", "read() returned too much data: %d bytes requested, %d returned", len(buf), len(b))
	}
	return copy(buf, b), nil
}

// xpSubmodule is add_submodule: a module called full, entered in sys.modules, holding consts and
// then doc.
func (r *Runtime) xpSubmodule(full, doc string, consts []moduleConst) (Value, error) {
	name, err := r.newStr(full)
	if err != nil {
		return Value{}, err
	}
	m, err := r.newModule(name, None)
	if err != nil {
		return Value{}, err
	}
	d, err := r.newStr(doc)
	if err != nil {
		return Value{}, err
	}
	for _, c := range append(consts, moduleConst{"__doc__", d}) {
		if err := r.dictSetStr(r.moduleDict(m), c.name, c.v); err != nil {
			return Value{}, err
		}
	}
	return m, r.recordModule(full, m)
}

// xpErrorsModule is add_errors_module: each error's message under its name, and the codes and
// messages dicts mapping the two ways.
func (r *Runtime) xpErrorsModule() (Value, error) {
	codes, err := r.newDict()
	if err != nil {
		return Value{}, err
	}
	messages, err := r.newDict()
	if err != nil {
		return Value{}, err
	}
	var consts []moduleConst
	for i, name := range xpErrorNames {
		code := expat.Error(i + 1)
		text, _ := expat.ErrorString(code)
		s, err := r.newStr(text)
		if err != nil {
			return Value{}, err
		}
		consts = append(consts, moduleConst{name, s})
		if err := r.dictSet(mem.Ref(codes.Payload), s, Int(int64(code))); err != nil {
			return Value{}, err
		}
		if err := r.dictSet(mem.Ref(messages.Payload), Int(int64(code)), s); err != nil {
			return Value{}, err
		}
	}
	m, err := r.xpSubmodule("pyexpat.errors", "Constants used to describe error conditions.", consts)
	if err != nil {
		return Value{}, err
	}
	for _, c := range []moduleConst{{"codes", codes}, {"messages", messages}} {
		if err := r.dictSetStr(r.moduleDict(m), c.name, c.v); err != nil {
			return Value{}, err
		}
	}
	return m, nil
}

func init() { lazyInits = append(lazyInits, lazyInit78) }
