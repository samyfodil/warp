import _io, types, io
for cls in [_io._IOBase, _io._TextIOBase, _io.FileIO, _io.BytesIO, _io.BufferedReader, _io.StringIO, _io.TextIOWrapper, _io.IncrementalNewlineDecoder]:
    print(cls.__name__, [(n, type(v).__name__) for n, v in cls.__dict__.items() if isinstance(v, (types.GetSetDescriptorType, types.MemberDescriptorType))])
s = io.StringIO()
for n in ('closed', 'newlines', 'line_buffering'):
    try: setattr(s, n, 1)
    except AttributeError as e: print(n, e)
print(repr(_io.StringIO.closed), _io.StringIO.closed.__name__, _io.StringIO.closed.__objclass__, _io.StringIO.closed.__qualname__)
w = io.TextIOWrapper(io.BytesIO(), encoding='utf-8')
for n in ('encoding', 'buffer', 'errors', 'name'):
    try: setattr(w, n, 1)
    except AttributeError as e: print(n, e)
try: _io.StringIO.closed.__get__(5)
except TypeError as e: print(e)
print(_io.StringIO.closed.__get__(None, _io.StringIO) is _io.StringIO.closed, _io.StringIO.closed.__get__(s))


# A numeric function, so the stress modes have native code to run.
def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
