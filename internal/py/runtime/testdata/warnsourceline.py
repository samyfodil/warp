# _warnings.warn_explicit reads the warned line from module_globals' loader with str's own
# splitlines, whatever the source's class defines (test_warnings' test_issue31285); a source that is
# not a str is a TypeError, a line past its end an IndexError.
import _warnings
import io
import sys
import warnings


def loader(source):
    class Loader:
        def get_source(self, fullname):
            return source

    return Loader()


def bad(ret):
    class BadSource(str):
        def splitlines(self):
            return ret

    return BadSource("spam\neggs")


def warn(source, lineno=1):
    err, sys.stderr = sys.stderr, io.StringIO()
    try:
        _warnings.warn_explicit("foo", UserWarning, "bar", lineno,
                                module_globals={"__loader__": loader(source), "__name__": "foobar"})
        return sys.stderr.getvalue()
    except Exception as e:
        return f"{type(e).__name__}: {e}"
    finally:
        sys.stderr = err


with warnings.catch_warnings():
    warnings.filterwarnings("always", category=UserWarning)
    for source in (bad(42), bad([42]), bad(["wrong"]), "spam\neggs"):
        print(repr(warn(source)))
    print(repr(warn(bad(["wrong"]), 2)))
    print(repr(warn(bad(["wrong"]), 3)))
    print(repr(warn(42)))
    print(repr(warn(None)))
    show = warnings._showwarnmsg
    del warnings._showwarnmsg
    try:
        for source in (bad([42]), bad(["wrong"])):
            print(repr(warn(source)))
    finally:
        warnings._showwarnmsg = show
