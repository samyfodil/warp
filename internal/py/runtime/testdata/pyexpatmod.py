import pyexpat, io, sys
from pyexpat import errors, model
out = []
def P(*a): print(*a)
P(pyexpat.EXPAT_VERSION, pyexpat.version_info, pyexpat.native_encoding, pyexpat.features)
P(sorted(k for k in dir(pyexpat) if not k.startswith('__')))
P(pyexpat.__doc__, errors.__doc__, model.__doc__, errors.__name__, model.__name__)
P(sorted(errors.codes.items())[:5], len(errors.codes), errors.messages[1], errors.XML_ERROR_SYNTAX)
P([k for k in vars(errors)][:8], [k for k in vars(model)])
def error_string(code):
    try:
        return pyexpat.ErrorString(code)
    except OverflowError:
        # ErrorString takes a C long, which is 32 bits on Windows.
        return 'OverflowError'
P(pyexpat.ErrorString(1), pyexpat.ErrorString(0), pyexpat.ErrorString(999), error_string(2**32+3))
P(pyexpat.XMLParserType, pyexpat.XMLParserType.__doc__, pyexpat.ExpatError, pyexpat.ExpatError.__module__, pyexpat.error is pyexpat.ExpatError)
P(repr(pyexpat.expat_CAPI).split(' at ')[0])
P(sorted(vars(pyexpat.XMLParserType)))
p = pyexpat.ParserCreate()
P(p.intern, p.buffer_text, p.buffer_size, p.buffer_used, p.ordered_attributes, p.specified_attributes, p.namespace_prefixes)
p.buffer_size = 100
P("after size", p.buffer_text, p.buffer_size)
for bad in ["x", 0, -1, 2**31, 2**70, True]:
    q = pyexpat.ParserCreate()
    try:
        q.buffer_size = bad; P("ok", bad, q.buffer_size, q.buffer_text)
    except Exception as e: P(type(e).__name__, e)
for attr in ["buffer_text", "StartElementHandler", "ordered_attributes", "intern", "ErrorCode"]:
    try:
        delattr(p, attr)
    except Exception as e: P(attr, type(e).__name__, e)
for attr in ["intern", "ErrorCode", "buffer_used"]:
    try:
        setattr(p, attr, 1)
    except Exception as e: P(attr, type(e).__name__, e)
try:
    p.foo = 1
except Exception as e: P(type(e).__name__, e)
for args, kw in [((), {}), ((1,), {}), (("utf-8", "ab"), {}), ((None, "é"), {}), ((), {"intern": []}), ((), {"intern": None}), ((), {"bogus": 1}), (("a\0b",), {}), ((1,2,3,4), {})]:
    try:
        q = pyexpat.ParserCreate(*args, **kw); P("ok", args, kw, q.intern)
    except Exception as e: P(type(e).__name__, e)
for m, a in [("Parse", ()), ("Parse", (1,)), ("Parse", ("x", 1, 2)), ("ParseFile", (1,)), ("SetBase", (1,)), ("SetBase", ("a\0",)), ("GetBase", (1,)),
             ("SetParamEntityParsing", ("x",)), ("UseForeignDTD", (1, 2)), ("ExternalEntityParserCreate", (1,)), ("ExternalEntityParserCreate", (None, None)),
             ("SetReparseDeferralEnabled", ()), ("GetReparseDeferralEnabled", (1,))]:
    try:
        getattr(pyexpat.ParserCreate(), m)(*a); P("ok", m, a)
    except Exception as e: P(m, type(e).__name__, e)
try:
    pyexpat.ParserCreate().Parse(b"", isfinal=True)
except Exception as e: P(type(e).__name__, e)
try:
    pyexpat.XMLParserType()
except Exception as e: P(type(e).__name__, e)
try:
    class S(pyexpat.XMLParserType): pass
except Exception as e: P(type(e).__name__, e)

def trace(p, names):
    log = []
    def mk(n):
        def h(*a):
            log.append((n,) + a)
            if n in ("NotStandaloneHandler", "ExternalEntityRefHandler"): return 1
        return h
    for n in names: setattr(p, n, mk(n))
    return log
ALL = ["StartElementHandler","EndElementHandler","ProcessingInstructionHandler","CharacterDataHandler","UnparsedEntityDeclHandler","NotationDeclHandler",
 "StartNamespaceDeclHandler","EndNamespaceDeclHandler","CommentHandler","StartCdataSectionHandler","EndCdataSectionHandler","DefaultHandlerExpand",
 "NotStandaloneHandler","ExternalEntityRefHandler","StartDoctypeDeclHandler","EndDoctypeDeclHandler","EntityDeclHandler","XmlDeclHandler","ElementDeclHandler","AttlistDeclHandler","SkippedEntityHandler"]
doc = b'''<?xml version="1.0" encoding="utf-8" standalone="no"?>
<!DOCTYPE r SYSTEM "x.dtd" [
<!ELEMENT r (a|b)*>
<!ELEMENT a (#PCDATA|b)*>
<!ELEMENT b ((a,b?)+|EMPTY)>
<!ATTLIST r x CDATA "dflt" y (p|q) #REQUIRED z ID #IMPLIED>
<!ENTITY e "v&#233;">
<!ENTITY u SYSTEM "u" NDATA n>
<!NOTATION n PUBLIC "pub" "sys">
<!ENTITY % p "x">
]>
<r y="p" xmlns:q="urn:q" xmlns="urn:d"><q:a q:k="1" k="2">t&e;&amp;<!--c--><?pi d?><![CDATA[x<]]>&ext;</q:a>&#x10000;</r>'''
for sep in [None, " ", ""]:
    for nsp in [False, True]:
        for ordered in [False, True]:
            p = pyexpat.ParserCreate(namespace_separator=sep)
            p.namespace_prefixes = nsp; p.ordered_attributes = ordered
            log = trace(p, ALL)
            try:
                r = p.Parse(doc, True)
            except pyexpat.ExpatError as e:
                r = ("err", e.code, e.lineno, e.offset, str(e))
            P(sep, nsp, ordered, r, log)
            P(sorted(map(str, p.intern)) if p.intern is not None else None)
p = pyexpat.ParserCreate(); p.specified_attributes = True; log = trace(p, ["StartElementHandler"])
p.Parse(b'<!DOCTYPE r [<!ATTLIST r a CDATA "d">]><r b="1"/>', True); P(log)
p = pyexpat.ParserCreate(intern=None); log = trace(p, ["StartElementHandler", "StartNamespaceDeclHandler"]); p.Parse(b'<r a="1"/>', True); P(log, p.intern)
d = {}; p = pyexpat.ParserCreate(namespace_separator="!", intern=d); log = trace(p, ["StartNamespaceDeclHandler", "StartElementHandler"])
p.Parse(b'<r xmlns="urn:x"><s xmlns=""/></r>', True); P(log, list(d.items()))
# errors and positions
for bad in [b"<a>", b"<a></b>", b"<a b='1' b='2'/>", b"\n\n  <a>&x;</a>", b"<a/><b/>", b"<?xml version='1.0' encoding='bogus'?><a/>", b"<?xml version='1.0' encoding='latin-1'?><a>\xe9</a>", b"<?xml version='1.0' encoding='iso-8859-15'?><a>\xa4</a>", b"<?xml version='1.0' encoding='cp1252'?><a>\x80</a>", b"<?xml version='1.0' encoding='utf-16'?><a/>", b"\xef\xbb\xbf<a/>"]:
    p = pyexpat.ParserCreate(); log = trace(p, ["CharacterDataHandler", "StartElementHandler"])
    try:
        P(p.Parse(bad, True), log)
    except Exception as e:
        P(type(e).__name__, e, getattr(e, "code", None), getattr(e, "lineno", None), getattr(e, "offset", None), p.ErrorCode, p.ErrorLineNumber, p.ErrorColumnNumber, p.ErrorByteIndex, log)
p = pyexpat.ParserCreate("iso-8859-1"); log = trace(p, ["CharacterDataHandler"]); P(p.Parse(b"<a>\xe9</a>", True), log)
p = pyexpat.ParserCreate(); log = trace(p, ["CharacterDataHandler"]); P(p.Parse("<a>é\U00010000</a>", True), log)
try:
    pyexpat.ParserCreate().Parse("<a>\ud800</a>", True)
except Exception as e: P(type(e).__name__)
# buffering
p = pyexpat.ParserCreate(); p.buffer_text = True; log = trace(p, ["CharacterDataHandler", "StartElementHandler", "EndElementHandler"])
p.Parse(b"<a>abc", False); P(p.buffer_used, log); p.Parse(b"def<b/>ghi&amp;jkl</a>", True); P(p.buffer_used, log)
p = pyexpat.ParserCreate(); p.buffer_text = True; p.buffer_size = 4; log = trace(p, ["CharacterDataHandler"]); p.Parse(b"<a>abcdefghij<![CDATA[xy]]>z</a>", True); P(log)
# positions in callbacks
p = pyexpat.ParserCreate(); pos = []
def se(name, attrs): pos.append((name, p.CurrentLineNumber, p.CurrentColumnNumber, p.CurrentByteIndex, p.GetInputContext()))
p.StartElementHandler = se; p.EndElementHandler = lambda n: pos.append(("/"+n, p.CurrentLineNumber, p.CurrentColumnNumber, p.CurrentByteIndex, p.GetInputContext()))
p.Parse(b"<a>\n <b x='1'/>\n</a>", True); P(pos, p.GetInputContext(), p.CurrentLineNumber, p.CurrentByteIndex)
# ParseFile
class R:
    def __init__(s, data, ret=None): s.f = io.BytesIO(data); s.ret = ret
    def read(s, n):
        if s.ret is not None: return s.ret
        return s.f.read(n)
p = pyexpat.ParserCreate(); log = trace(p, ["StartElementHandler"]); P(p.ParseFile(R(b"<a>" + b"x"*5000 + b"<b/></a>")), log)
for ret in ["str", b"x"*3000, 5]:
    try: P(pyexpat.ParserCreate().ParseFile(R(b"", ret)))
    except Exception as e: P(type(e).__name__, e)
try: pyexpat.ParserCreate().ParseFile(object())
except Exception as e: P(type(e).__name__, e)
p = pyexpat.ParserCreate(); P(p.ParseFile(io.BytesIO(b"<a/>"))); 
try: p.Parse(b"<b/>", True)
except Exception as e: P(type(e).__name__, e)
# external entities
p = pyexpat.ParserCreate(); p.SetParamEntityParsing(pyexpat.XML_PARAM_ENTITY_PARSING_ALWAYS); p.SetBase("base/")
ev = []
def eer(context, base, sysid, pubid):
    ev.append(("eer", context, base, sysid, pubid))
    sub = p.ExternalEntityParserCreate(context)
    sub.StartElementHandler = lambda n, a: ev.append(("sub", n, a))
    if context is None:
        r = sub.Parse(b'<!ENTITY ext "EXT">', True)
    else:
        r = sub.Parse(b'<i>inner</i>', True)
    ev.append(("subres", r, sub.GetBase()))
    return 1
p.ExternalEntityRefHandler = eer; p.StartElementHandler = lambda n, a: ev.append(("se", n, a)); p.CharacterDataHandler = lambda d: ev.append(("cd", d))
P(p.Parse(b'<!DOCTYPE r SYSTEM "r.dtd" [<!ENTITY x SYSTEM "x.xml">]><r>&x;&ext;</r>', True), ev, p.GetBase())
p = pyexpat.ParserCreate(); p.ExternalEntityRefHandler = lambda *a: 0
try: p.Parse(b'<!DOCTYPE r [<!ENTITY x SYSTEM "x.xml">]><r>&x;</r>', True)
except Exception as e: P(type(e).__name__, e)
p = pyexpat.ParserCreate(); p.ExternalEntityRefHandler = lambda *a: "x"
try: p.Parse(b'<!DOCTYPE r [<!ENTITY x SYSTEM "x.xml">]><r>&x;</r>', True)
except Exception as e: P(type(e).__name__, e)
p = pyexpat.ParserCreate(); p.NotStandaloneHandler = lambda: 0
try: p.Parse(b'<?xml version="1.0" standalone="no"?><!DOCTYPE r SYSTEM "x"><r/>', True)
except Exception as e: P(type(e).__name__, e)
# foreign dtd
p = pyexpat.ParserCreate(); ev = []; p.SetParamEntityParsing(1); p.UseForeignDTD()
p.ExternalEntityRefHandler = lambda *a: ev.append(a) or 1
P(p.Parse(b"<r/>", True), ev)
p = pyexpat.ParserCreate(); p.Parse(b"<r>", False)
try: p.UseForeignDTD(True)
except Exception as e: P(type(e).__name__, e, e.code)
P(p.SetParamEntityParsing(2), pyexpat.ParserCreate().SetParamEntityParsing(99))
# reparse deferral
p = pyexpat.ParserCreate(); P(p.GetReparseDeferralEnabled()); p.SetReparseDeferralEnabled(0); P(p.GetReparseDeferralEnabled())
# handler exception and state after
p = pyexpat.ParserCreate()
def boom(n, a): raise ZeroDivisionError
p.StartElementHandler = boom; p.CharacterDataHandler = print
try: p.Parse(b"<a>x</a>", True)
except ZeroDivisionError as e:
    import traceback
    P([(f.name, f.lineno, f.filename.replace("\\", "/").split("/")[-1]) for f in traceback.extract_tb(e.__traceback__)])
P(p.StartElementHandler, p.CharacterDataHandler, p.ErrorCode)
try: p.Parse(b"<b/>", True)
except Exception as e: P(type(e).__name__, e)
# handler replaced during callback
p = pyexpat.ParserCreate(); ev = []
def cd(d):
    ev.append(d); p.CharacterDataHandler = None
p.CharacterDataHandler = cd; p.Parse(b"<a>x<b/>y</a>", True); P(ev)
# unknown encoding via codecs
for enc in ["cp437", "koi8-r", "mac-roman", "utf-7"]:
    p = pyexpat.ParserCreate(); ev = trace(p, ["CharacterDataHandler"])
    try: P(enc, p.Parse(b"<?xml version='1.0' encoding='" + enc.encode() + b"'?><a>\x80\x9f\xe9</a>", True), ev)
    except Exception as e: P(enc, type(e).__name__, e)
# Default handlers
p = pyexpat.ParserCreate(); ev = []; p.DefaultHandler = ev.append; p.Parse(b'<!DOCTYPE r [<!ENTITY e "v">]><r a="1">&e;<!--c--></r>', True); P(ev)
p = pyexpat.ParserCreate(); ev = []; p.DefaultHandlerExpand = ev.append; p.Parse(b'<!DOCTYPE r [<!ENTITY e "v">]><r a="1">&e;<!--c--></r>', True); P(ev)
# interning identity
p = pyexpat.ParserCreate(); names = []; p.StartElementHandler = lambda n, a: names.append(n); p.EndElementHandler = names.append
p.Parse(b"<e><e/></e>", True); P(all(x is names[0] for x in names), p.intern)
# big doc > chunk size
p = pyexpat.ParserCreate(); cnt = [0]; p.StartElementHandler = lambda n, a: cnt.__setitem__(0, cnt[0]+1)
P(p.Parse(b"<r>" + b"<x/>" * 300000 + b"</r>", True), cnt, p.CurrentByteIndex)
# bytearray / memoryview
P(pyexpat.ParserCreate().Parse(bytearray(b"<a/>"), True), pyexpat.ParserCreate().Parse(memoryview(b"<a/>"), True))
ba = bytearray(b"<a>x</a>"); p = pyexpat.ParserCreate()
def grow(d):
    try: ba.extend(b"zz"); P("grew")
    except BufferError as e: P("BufferError", e)
p.CharacterDataHandler = grow; p.Parse(ba, True)
