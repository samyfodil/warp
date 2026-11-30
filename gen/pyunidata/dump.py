# Prints, for every code point, what CPython's unicodedata and str report about it, tab-separated:
# cp cat bidi ccc eaw mirrored decomposition decimal digit numeric flags lower upper title fold
# simplelower name. Case mappings are space-separated hex, empty when the character maps to itself.
import sys, unicodedata as u, _sre

FLAGS = ['isalpha', 'isdecimal', 'isdigit', 'isnumeric', 'isspace', 'isprintable', 'islower', 'isupper',
         'istitle']

def hx(s, ch):
    return '' if s == ch else ' '.join('%X' % ord(c) for c in s)

out = sys.stdout
db = u if len(sys.argv) < 2 else u.ucd_3_2_0
for cp in range(0x110000):
    ch = chr(cp)
    f = 0
    for i, m in enumerate(FLAGS):
        if getattr(ch, m)():
            f |= 1 << i
    if ch.isidentifier():
        f |= 1 << 9
    if ('a' + ch).isidentifier():
        f |= 1 << 10
    if len(('a' + ch + 'b').splitlines()) == 2:
        f |= 1 << 11
    num = db.numeric(ch, None)
    out.write('%X\t%s\t%s\t%d\t%s\t%d\t%s\t%d\t%d\t%s\t%d\t%s\t%s\t%s\t%s\t%X\t%s\n' % (
        cp, db.category(ch), db.bidirectional(ch), db.combining(ch), db.east_asian_width(ch), db.mirrored(ch),
        db.decomposition(ch), db.decimal(ch, -1), db.digit(ch, -1), '' if num is None else repr(num), f,
        hx(ch.lower(), ch), hx(ch.upper(), ch), hx(ch.title(), ch), hx(ch.casefold(), ch),
        _sre.unicode_tolower(cp), db.name(ch, '')))
