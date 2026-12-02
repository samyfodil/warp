import _locale, locale
print(sorted(n for n in dir(_locale) if not n.startswith('__')))
print(locale.Error, locale.Error.__mro__, _locale.Error is locale.Error)
def t(f):
    try: print(repr(f()))
    except Exception as e: print(type(e).__name__ + ':', e)
t(lambda: _locale.setlocale(_locale.LC_ALL, 'C'))
print(_locale.localeconv())
for n in sorted(n for n in dir(_locale) if n.isupper() and not n.startswith('LC_') and n != 'CHAR_MAX'):
    print(n, repr(_locale.nl_langinfo(getattr(_locale, n))))
for name in ['C.utf8', 'C.UTF8', 'POSIX', 'C.UTF-8', 'c', 'xx_YY.UTF-8']:
    t(lambda: (_locale.setlocale(_locale.LC_ALL, name), _locale.setlocale(_locale.LC_ALL), _locale.nl_langinfo(_locale.CODESET), _locale.getencoding()))
_locale.setlocale(_locale.LC_ALL, 'C')
t(lambda: _locale.setlocale(_locale.LC_NUMERIC, 'C.UTF-8')); t(lambda: _locale.setlocale(_locale.LC_ALL)); t(lambda: _locale.setlocale(_locale.LC_NUMERIC))
t(lambda: _locale.setlocale(99)); t(lambda: _locale.setlocale(99, 'C')); t(lambda: _locale.setlocale(_locale.LC_ALL, 1)); t(lambda: _locale.setlocale('x'))
t(lambda: _locale.strcoll('a', 'b')); t(lambda: _locale.strcoll('b', 'a')); t(lambda: _locale.strcoll('é', 'z')); t(lambda: _locale.strxfrm('abc')); t(lambda: _locale.strcoll('a', 1))
t(lambda: _locale.gettext('x')); t(lambda: _locale.dgettext(None, 'y')); t(lambda: _locale.dcgettext('d', 'z', _locale.LC_MESSAGES)); t(lambda: _locale.gettext(1))
t(lambda: _locale.textdomain(None)); t(lambda: _locale.bindtextdomain('d', None)); t(lambda: _locale.nl_langinfo(9999))
_locale.setlocale(_locale.LC_ALL, 'C.UTF-8')
print(locale.getlocale(), locale.format_string('%d', 1234567, grouping=True), locale.str(1.5), locale.atof('1.5'), locale.atoi('42'), locale.normalize('en_US'), locale.normalize('C.UTF-8'))
print(locale.localeconv()['decimal_point'], locale.delocalize('1.5'), locale.localize('2.5'), locale.format_string('%.2f %s', (1.234, 'x')))
t(lambda: locale.currency(1.5))
t(lambda: locale.setlocale(locale.LC_ALL, ('xx_YY', 'UTF-8')))
print(locale.setlocale(locale.LC_ALL, 'C'), locale.getlocale(locale.LC_NUMERIC), locale.getencoding())


# A numeric function, so the stress modes have native code to run.
def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
