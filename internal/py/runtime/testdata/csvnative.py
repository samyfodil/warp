import _csv, csv, io
print([n for n in dir(_csv) if not n.startswith('__')])
print(_csv.Dialect, _csv.Reader, _csv.Writer, _csv.Error, _csv.Error.__module__, _csv.__version__, _csv.Error.__mro__)
def t(f):
    try: print(repr(f()))
    except Exception as e: print(type(e).__name__ + ':', e)
for kw in [dict(delimiter=''), dict(delimiter='ab'), dict(delimiter=1), dict(delimiter=None), dict(escapechar=1), dict(escapechar='ab'),
           dict(quotechar=1), dict(quotechar=None), dict(quotechar=None, quoting=0), dict(quoting=9), dict(quoting='1'), dict(quoting=1.0),
           dict(lineterminator=1), dict(lineterminator=None), dict(doublequote=0), dict(strict=[]), dict(bogus=1), dict(delimiter=',', quotechar=','),
           dict(escapechar=','), dict(delimiter=' '), dict(delimiter='\n'), dict(escapechar='"'), dict(quoting=True)]:
    print(kw, end=' -> '); t(lambda: (lambda d: (d.delimiter, d.escapechar, d.quotechar, d.quoting, d.lineterminator, d.doublequote, d.strict, d.skipinitialspace))(_csv.Dialect(**kw)))
t(lambda: _csv.Dialect('excel', ';').delimiter)
d = _csv.Dialect()
for n in ('delimiter', 'quoting', 'lineterminator', 'strict', 'doublequote', 'skipinitialspace', 'escapechar', 'quotechar'):
    t(lambda: setattr(d, n, 1))
t(lambda: _csv.Dialect(d) is d)
t(lambda: _csv.Dialect('excel').delimiter)
t(lambda: _csv.Dialect('nope'))
t(lambda: _csv.get_dialect([]))
t(lambda: _csv.get_dialect('nope'))
t(lambda: _csv.unregister_dialect('nope'))
t(lambda: _csv.register_dialect(1))
t(lambda: _csv.register_dialect())
t(lambda: _csv.field_size_limit(1.5))
t(lambda: _csv.field_size_limit(new_limit=10))
t(lambda: _csv.field_size_limit())
t(lambda: _csv.field_size_limit(131072))
t(lambda: list(_csv.reader(['a,\0b\n', '"x\0y"'])))
t(lambda: list(_csv.reader(['a,"b', 'c"'])))
t(lambda: list(_csv.reader(['a,"b'], strict=True)))
t(lambda: list(_csv.reader(['a,"b"c'], strict=True)))
t(lambda: list(_csv.reader(['a\rb'])))
t(lambda: list(_csv.reader([b'a'])))
t(lambda: list(_csv.reader(['1,"2",,3'], quoting=_csv.QUOTE_NONNUMERIC)))
t(lambda: list(_csv.reader(['1,"2",,3'], quoting=_csv.QUOTE_STRINGS)))
t(lambda: list(_csv.reader(['1,"2",,3'], quoting=_csv.QUOTE_NOTNULL)))
t(lambda: list(_csv.reader(['a,b'], quoting=_csv.QUOTE_NONNUMERIC)))
t(lambda: _csv.reader(5))
t(lambda: _csv.writer(5))
t(lambda: _csv.reader())
t(lambda: _csv.reader([], 'excel', 3))
t(lambda: type(_csv.reader([]))())
t(lambda: _csv.Reader())
try:
    class X(_csv.Reader): pass
except TypeError as e: print(e)
class D(_csv.Dialect): pass
print(D(delimiter=';').delimiter, type(D(delimiter=';')).__name__)
r = _csv.reader(['a', 'b']); next(r); print(r.line_num, r.dialect.delimiter)
t(lambda: setattr(r, 'line_num', 3))
for q in range(6):
    s = io.StringIO(); w = _csv.writer(s, quoting=q, escapechar='\\' if q == 3 else None)
    for row in [[1, 1.5, 'a', None, '', 'x,y', 'q"q', 'l\nm', 'r\rs', True], [''], [None]]:
        try: w.writerow(row)
        except Exception as e: s.write(type(e).__name__ + ': ' + str(e) + '\n')
    print(q, repr(s.getvalue()))
s = io.StringIO(); w = _csv.writer(s, lineterminator='\n')
t(lambda: w.writerow(5)); t(lambda: w.writerow(['a\rb'])); t(lambda: w.writerows([[1], [2]])); print(repr(s.getvalue()))
s = io.StringIO(); w = _csv.writer(s, doublequote=False)
t(lambda: w.writerow(['a"b']))
s = io.StringIO(); w = _csv.writer(s, doublequote=False, escapechar='\\'); w.writerow(['a"b', 'c\\d']); print(repr(s.getvalue()))
s = io.StringIO(); w = _csv.writer(s, quoting=_csv.QUOTE_NONE); t(lambda: w.writerow(['a,b']))
from decimal import Decimal; from fractions import Fraction
s = io.StringIO(); w = _csv.writer(s, quoting=_csv.QUOTE_NONNUMERIC); w.writerow([Decimal('1.5'), Fraction(1, 2), 2j, 'x']); print(repr(s.getvalue()))
print(list(_csv.reader(['  a,  "b"'], skipinitialspace=True)), list(_csv.reader(['a\\,b,c'], escapechar='\\')), list(_csv.reader(['"a\\"b"'], escapechar='\\')), list(_csv.reader(['a\\'], escapechar='\\')))
print(list(_csv.reader(['a,b\r\n', 'c\n', '\n', 'd'])), list(_csv.reader(['"a\nb"\n'])), list(_csv.reader(['"a', 'b"'])))
_csv.field_size_limit(3); t(lambda: list(_csv.reader(['abcd']))); _csv.field_size_limit(131072)
print(_csv.list_dialects(), sorted(_csv._dialects))
import pickle
t(lambda: pickle.dumps(_csv.Dialect()))
print(repr(_csv.Dialect.delimiter), repr(_csv.Dialect.strict), repr(_csv.Reader.line_num))
s = io.StringIO(); w = csv.DictWriter(s, ['a', 'b']); w.writeheader(); w.writerow({'a': 1, 'b': 'x,y'}); print(repr(s.getvalue()))
print(list(csv.DictReader(io.StringIO('a,b\r\n1,2\r\n'))), csv.Sniffer().sniff('a;b;c\n1;2;3\n').delimiter)
class R(_csv.Reader): pass
t(lambda: R())
t(lambda: R.__mro__)


# A numeric function, so the stress modes have native code to run.
def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
