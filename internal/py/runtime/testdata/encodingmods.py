# Every codec comes from CPython's own encodings/ modules, which the package's __import__ compiles at the
# first lookup: the single-byte charmap codecs, idna, punycode and the bytes codecs.
import codecs
for e in ['cp1252','koi8_r','mac_roman','iso8859_15','cp437','tis_620','hp_roman8','utf_16','idna','punycode','base64','rot13','mbcs','latin-1','utf8','ascii','cp1125','kz1048','ptcp154','mac_farsi','cp720','cp864','palmos','koi8_t']:
    try:
        ci = codecs.lookup(e); print(e, ci.name, repr('é€'.encode(e, 'replace') if e not in ('base64','rot13') else codecs.encode(b'xyz' if e != 'rot13' else 'xyz', e)))
        print('  ', repr(bytes(range(0x80, 0x90)).decode(e, 'replace')) if e not in ('base64','rot13','idna','punycode') else '')
    except Exception as ex: print(e, type(ex).__name__, ex)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
