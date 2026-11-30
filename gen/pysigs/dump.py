# Prints, as JSON lines, how each function of the C modules named on the command line before "--"
# parses its arguments: {"mod", "name", "style", "posonly", "keywords", "minpos", "maxpos", "minkw"};
# and for each builtin function of the modules named after it, its documentation:
# {"doc": true, "mod", "name", "text", "sig"} (null where CPython has none). The
# parameters come from the function's __text_signature__; the style is the parser the error of a
# call with too many arguments names: "noargs" (METH_NOARGS), "o" (METH_O), "positional"
# (_PyArg_CheckPositional), "legacy" (PyArg_ParseTuple) or "kw" (_PyArg_UnpackKeywords). A
# function taking *args, or one with no signature that is neither METH_NOARGS nor METH_O, is left
# out: calling it would run it. The methods of builtins' types follow, named type.method, with
# "kwbare" where a keyword's refusal names the method unqualified, "anykw" where it takes any, and
# style "varargs" for one taking *args that refuses keywords.
import importlib
import json
import re
import sys


def params(sig):
    """The parameters of a text signature as (name, kind, required), kind being "posonly", "pos",
    "kwonly" or "var". It is parsed here, since inspect refuses a default it cannot represent."""
    parts, depth, cur = [], 0, ''
    for c in sig.strip()[1:-1]:
        if c == ',' and depth == 0:
            parts.append(cur.strip())
            cur = ''
            continue
        depth += c in '([{'
        depth -= c in ')]}'
        cur += c
    if cur.strip():
        parts.append(cur.strip())
    out, kind = [], 'pos'
    for part in parts:
        if part.startswith('$'):
            continue
        if part == '/':
            out = [(n, 'posonly', req) for n, _, req in out]
        elif part == '*':
            kind = 'kwonly'
        elif part.startswith('*'):
            out.append((part.lstrip('*'), 'var', False))
            kind = 'kwonly'
        else:
            name, eq, _ = part.partition('=')
            out.append((name.strip(), kind, not eq))
    return out


# Instances of builtins' types their constructor cannot make without arguments.
SAMPLES = {
    'type': lambda: type, 'range': lambda: range(0), 'slice': lambda: slice(0), 'memoryview': lambda: memoryview(b''),
    'classmethod': lambda: classmethod(len), 'staticmethod': lambda: staticmethod(len), 'enumerate': lambda: enumerate(()),
    'map': lambda: map(len, ()), 'filter': lambda: filter(None, ()), 'reversed': lambda: reversed(()),
}


def sig_of(f, what, method=False):
    """How builtin f parses its arguments, or None when it cannot be told without running it. A
    method, bound to a scratch instance, may also be called without arguments to find its minimum."""
    if getattr(f, '__text_signature__', None) is None:
        # METH_NOARGS and METH_O fix the count without a signature; the dispatcher refuses 50
        # arguments before the function runs. What takes them is *args (math.hypot): left out.
        try:
            f(*range(1000, 1050))
            return None
        except TypeError as e:
            msg = str(e)
        except Exception:
            return None
        for style, n in (('noargs', 0), ('o', 1)):
            if msg.endswith(('takes no arguments (50 given)', 'takes exactly one argument (50 given)')[n]):
                return {"style": style, "posonly": n, "keywords": [], "minpos": n, "maxpos": n, "minkw": 0}
        # _PyArg_CheckPositional and PyArg_ParseTuple name the maximum in their own words.
        for style, many, few in (
                ('positional', r'\S+ expected (at most )?(\d+) arguments?, got 50', r'\S+ expected at least (\d+) arguments?, got 0'),
                ('legacy', r'\w+\(\) takes (at most |exactly )(\d+) arguments? \(50 given\)', r'\w+\(\) takes at least (\d+) arguments? \(0 given\)')):
            m = re.fullmatch(many, msg)
            if not method or not m:
                continue
            lo = hi = int(m.group(2))
            if m.group(1) == 'at most ':
                try:
                    f()
                    lo = 0
                except TypeError as e:
                    m = re.fullmatch(few, str(e))
                    lo = int(m.group(1)) if m else 0
                except Exception:
                    lo = 0
            return {"style": style, "posonly": hi, "keywords": [], "minpos": lo, "maxpos": hi, "minkw": 0}
        return None
    ps = params(f.__text_signature__)
    if any(k == 'var' for _, k, _ in ps):
        return None
    pos = [p for p in ps if p[1] in ('posonly', 'pos')]
    kwonly = [p for p in ps if p[1] == 'kwonly']
    try:
        f(*range(1000, 1000 + len(ps) + 1))
        raise SystemExit(f'{what} accepted too many arguments')
    except TypeError as e:
        msg = str(e)
    if 'takes no arguments' in msg:
        style = 'noargs'
    elif 'takes exactly one argument' in msg:
        style = 'o'
    elif re.match(r'\S+ expected ', msg):
        style = 'positional'
    elif any(k != 'posonly' for _, k, _ in ps):
        style = 'kw'
    else:
        style = 'legacy'
    return {
        "style": style,
        "posonly": sum(k == 'posonly' for _, k, _ in ps),
        "keywords": [n for n, k, _ in ps if k != 'posonly'],
        "minpos": sum(req for _, _, req in pos), "maxpos": len(pos),
        "minkw": sum(req for _, _, req in kwonly),
    }


argv = sys.argv[1:]
cut = argv.index("--") if "--" in argv else len(argv)
for modname in argv[cut + 1:]:
    try:
        mod = importlib.import_module(modname)
    except ImportError:
        continue
    for name in sorted(dir(mod)):
        f = getattr(mod, name)
        if type(f).__name__ != 'builtin_function_or_method' or getattr(f, '__module__', None) not in (modname, None):
            continue
        print(json.dumps({"doc": True, "mod": modname, "name": name, "text": f.__doc__, "sig": f.__text_signature__}))
for modname in argv[:cut]:
    try:
        mod = importlib.import_module(modname)
    except ImportError:
        continue
    for name in sorted(dir(mod)):
        f = getattr(mod, name)
        if modname == 'builtins' and isinstance(f, type) and not issubclass(f, BaseException):
            # A builtin type's constructor checking its count with _PyArg_CheckPositional; called without
            # arguments it only makes an empty object.
            try:
                f(*range(1000, 1050))
                continue
            except Exception as e:
                m = re.fullmatch(r'(\w+) expected (at most )?(\d+) arguments?, got 50', str(e))
            if not m or m.group(1) != name:
                continue
            lo = hi = int(m.group(3))
            if m.group(2):
                try:
                    f()
                    lo = 0
                except TypeError as e:
                    m = re.fullmatch(r'\w+ expected at least (\d+) arguments?, got 0', str(e))
                    lo = int(m.group(1)) if m else 0
            # dict(**kwargs) takes any keywords; the others refuse them.
            try:
                f(*range(1000, 1000 + lo), zz_probe=1)
                anykw = True
            except TypeError as e:
                anykw = 'takes no keyword arguments' not in str(e)
            print(json.dumps({"mod": modname, "name": name, "style": "positional", "posonly": hi, "keywords": [],
                              "minpos": lo, "maxpos": hi, "minkw": 0, "anykw": anykw}))
            continue
        if type(f).__name__ != 'builtin_function_or_method':
            continue
        sig = sig_of(f, f'{modname}.{name}')
        if sig:
            print(json.dumps({"mod": modname, "name": name, **sig}))
    if modname != 'builtins':
        continue
    # The methods of builtins' types, by type.method: a method descriptor probed bound to an
    # instance, a class method bound to its type.
    for tname in sorted(dir(mod)):
        t = getattr(mod, tname)
        if not isinstance(t, type):
            continue
        try:
            inst = SAMPLES[tname]() if tname in SAMPLES else t()
        except Exception:
            continue
        for name, d in sorted(vars(t).items()):
            kind = type(d).__name__
            if kind not in ('method_descriptor', 'classmethod_descriptor'):
                continue
            f = d.__get__(inst, t) if kind == 'method_descriptor' else d.__get__(None, t)
            sig = sig_of(f, f'{tname}.{name}', True)
            # A method refusing keywords names itself bare (METH_VARARGS) or qualified; one taking
            # *args is still checked for that.
            try:
                f(zz_probe=1)
                refused, anykw = None, True
            except TypeError as e:
                m = re.fullmatch(r'(\S+)\(\) takes no keyword arguments', str(e))
                refused, anykw = m and m.group(1), False
            except Exception:
                refused, anykw = None, True
            if not sig and refused:
                sig = {"style": "varargs", "posonly": 0, "keywords": [], "minpos": 0, "maxpos": 0, "minkw": 0}
            if not sig:
                continue
            if refused and '.' not in refused:
                sig["kwbare"] = True
            if anykw and sig["style"] != 'kw':
                sig["anykw"] = True
            print(json.dumps({"mod": modname, "name": f'{tname}.{name}', **sig}))
