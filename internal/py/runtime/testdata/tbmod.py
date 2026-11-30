def mix18(n):
    t = 0
    for i in range(n):
        t += i * 61 % 47
    return t


print(mix18(89))

import sys, traceback, linecache, types, re


def clean(s):
    return re.sub(r'File "[^"]*tbmod.py"', 'File "tbmod.py"', s)


def inner(x):
    raise ValueError(f'bad {x}')


def middle(x):
    inner(x)


def outer():
    middle(3)


try:
    outer()
except ValueError as e:
    print(clean(''.join(traceback.format_exception(e))), end='')
    print(clean(traceback.format_exc()), end='')
    print([(f.name, f.lineno, f.line) for f in traceback.extract_tb(e.__traceback__)])
    print(traceback.format_exception_only(e), [ln for f, ln in traceback.walk_tb(e.__traceback__)])
    print(type(e.__traceback__) is types.TracebackType, type(e.__traceback__.tb_frame) is types.FrameType)
    print(isinstance(outer.__code__, types.CodeType), e.__traceback__.tb_frame.f_code.co_filename.endswith('tbmod.py'))
    fname = e.__traceback__.tb_frame.f_code.co_filename

try:
    try:
        raise KeyError('missing')
    except KeyError:
        raise RuntimeError('during')
except RuntimeError as e:
    print(clean(''.join(traceback.format_exception(e))), end='')

try:
    try:
        int('x')
    except ValueError as exc:
        raise TypeError('converted') from exc
except TypeError as e:
    print(clean(''.join(traceback.format_exception(e))), end='')
    print(clean(''.join(traceback.format_exception(e, chain=False))), end='')

try:
    raise KeyError('quiet') from None
except KeyError as e:
    print(clean(''.join(traceback.format_exception(e))), end='')


def rec(n):
    rec(n + 1) if n < 10 else raise_it()


def raise_it():
    raise OverflowError('deep')


try:
    rec(0)
except OverflowError as e:
    print(len(traceback.extract_tb(e.__traceback__)))

err = ValueError('with note')
err.add_note('a note')
print(''.join(traceback.format_exception_only(err)), end='')
te = traceback.TracebackException.from_exception(err)
print(str(te), te.exc_type.__name__, list(te.format()))


class MyError(Exception):
    pass


try:
    raise MyError('custom')
except MyError as e:
    print(traceback.format_exception_only(e))


def handler():
    return sys.exc_info()[1], sys.exception()


try:
    raise IndexError('i')
except IndexError:
    a, b = handler()
    print(repr(a), a is b)
print(sys.exc_info(), handler())
print(linecache.getline(fname, 18), end='')

try:
    raise ValueError('reraise')
except ValueError as e:
    try:
        raise
    except ValueError as again:
        print(again is e, [ln for f, ln in traceback.walk_tb(again.__traceback__)])


def gen():
    yield 1
    raise StopIteration


try:
    raise ZeroDivisionError('z')
except ZeroDivisionError as e:
    tb1 = e.__traceback__
    e2 = e.with_traceback(None)
    print(e2 is e, e.__traceback__)
stack = traceback.extract_stack()
print(stack[-1].name, stack[-1].lineno, stack[-1].line)
s = traceback.StackSummary.from_list([('f.py', 3, 'fn', 'x = 1')])
print(s.format(), traceback.format_list([('g.py', 1, 'h', None)]))
