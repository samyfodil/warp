def mix(n):
    t = 0
    for i in range(n):
        t += i * 47 % 31
    return t


print(mix(90))
tests = ['ΣΑΣ ΟΔΟΣ', 'ß', 'ǅungla', 'ﬁ', 'İstanbul', 'Ⅻ', 'hello world', 'ŉ', 'ΰ', 'ᾳ', 'ﬀ', 'aͅ', 'ΆΣ.', 'Σ', 'aΣb', 'aΣ', 'a.Σ']
for s in tests:
    print(repr(s.lower()), repr(s.upper()), repr(s.title()), repr(s.casefold()), repr(s.swapcase()), repr(s.capitalize()))
for s in ['٣', '五', 'Ⅳ', '½', '²', 'a', 'A', 'ǅ', ' ', '\x1c', ' ', '​', 'ߛ', '_', '̀', '𝔘']:
    print(repr(s), s.isalpha(), s.isdecimal(), s.isdigit(), s.isnumeric(), s.isspace(), s.isprintable(), s.islower(), s.isupper(), s.istitle(), s.isalnum(), s.isidentifier())
print(int('٣٤'), int(' ١٢ '), float('１.５'), complex('٣+٤j'), int('  7　'))
for bad in ('五', '½', '٣x'):
    try:
        int(bad)
    except ValueError as e:
        print(e)
print(repr('​̀\U0001f600\x85 ﻿'), 'a　b c'.split(), '  x　'.strip())
print('ǅ'.isupper(), 'ǅ'.istitle(), 'Ab Cd'.istitle(), 'ab'.istitle())
print('İ'.lower(), len('İ'.lower()), 'ﬃ'.upper(), 'ß'.title())
print(sorted(set('ΣΣ'.lower())))
import unicodedata as u
print(u.unidata_version, u.ucd_3_2_0.unidata_version, type(u.ucd_3_2_0).__name__, type(u.ucd_3_2_0).__module__)
for ch in 'aA1½٣́ǅ€ȡ\U0001F600가一':
    print(repr(ch), u.category(ch), u.bidirectional(ch), u.combining(ch), u.east_asian_width(ch), u.mirrored(ch),
          repr(u.decomposition(ch)), u.decimal(ch, None), u.digit(ch, None), u.numeric(ch, None), u.name(ch, None),
          u.ucd_3_2_0.category(ch), u.ucd_3_2_0.name(ch, None), repr(u.ucd_3_2_0.decomposition(ch)))
print(u.lookup('BULLET'), u.lookup('bullet'), u.lookup(b'LATIN SMALL LETTER A'), repr(u.lookup('LATIN CAPITAL LETTER A WITH MACRON AND GRAVE')), u.lookup('LINE FEED') == '\n')
for args in (('XX',), ('LINE FEED',)):
    try:
        print(repr(u.ucd_3_2_0.lookup(*args)))
    except KeyError as e:
        print('KeyError', e)
for f, a in [(u.name, ('\U0010ffff',)), (u.lookup, ('XX',)), (u.decimal, ('a',)), (u.normalize, ('X', 'a')), (u.category, ('ab',)), (u.numeric, ('a',)), (u.category, (5,)), (u.normalize, (1, 'a'))]:
    try:
        f(*a)
    except Exception as e:
        print(type(e).__name__, e)
s = 'é ﬁ Å Ω ㎏ 가'
for form in ('NFC', 'NFD', 'NFKC', 'NFKD'):
    print(form, ascii(u.normalize(form, s)), u.is_normalized(form, s), ascii(u.ucd_3_2_0.normalize(form, s)))
t = 'abc'
print(u.normalize('NFC', t) is t)
try:
    u.UCD()
except TypeError as e:
    print(e)
print(sorted(x for x in dir(u) if not x.startswith('__')))
import codecs
s = 'a€́\U0001F600ß'
print(s.encode('ascii', 'namereplace'), s.encode('latin-1', 'namereplace'))
print(codecs.namereplace_errors(UnicodeEncodeError('ascii', s, 1, 3, 'x')))
try:
    b'\xff'.decode('ascii', 'namereplace')
except TypeError as e:
    print(e)
print(b'\\N{BULLET} \\N{LINE FEED}x'.decode('unicode_escape'))
for bad in (b'\\N', b'\\Nx', b'\\N{', b'\\N{}', b'\\N{NOPE}', b'\\N{BULLET'):
    try:
        bad.decode('unicode_escape')
    except UnicodeDecodeError as e:
        print(e.start, e.end, e.reason)
print(codecs.decode(b'\\N{BULLET}', 'unicode_escape'), b'\\N{bullet}'.decode('unicode-escape'))
d = codecs.getincrementaldecoder('unicode_escape')()
print(repr(d.decode(b'x\\N{BUL')), repr(d.decode(b'LET}y', final=True)))
print(codecs.lookup_error('namereplace'))
import stringprep
print('münchen.de'.encode('idna'), b'xn--mnchen-3ya.de'.decode('idna'), 'Bücher.example'.encode('idna'))
print(stringprep.in_table_a1('ȡ'), stringprep.in_table_b1('­'), stringprep.map_table_b2('ß'), stringprep.in_table_c12(' '))
import encodings.idna as I
print(I.nameprep('ΣΑΣ'), I.ToASCII('ﬁ.com'))
try:
    'aȡb'.encode('idna')
except UnicodeError as e:
    print(type(e).__name__, e)
srcs = ['ﬁ = 1\nprint(fi)', 'x·y = 2\nprint(x·y)', '€ = 1', 'a‍b = 1', 'Ⅰ = 3\nprint(I)',
        'print("\\N{BULLET}", "\\N{bullet}", "\\N{LATIN SMALL LETTER A}")', 'print("\\N{NOPE}")',
        'ｘ = 5\nprint(x)', 'print("\\N{HANGUL SYLLABLE GAG}", "\\N{CJK UNIFIED IDEOGRAPH-4E00}")']
for s in srcs:
    try:
        exec(compile(s, 's', 'exec'))
    except SyntaxError as e:
        print('SE', e.msg, e.lineno, e.offset)
