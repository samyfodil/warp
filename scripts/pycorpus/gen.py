# gen.py <Lib/test dir> <out dir>: writes one runner per test module of CPython's Lib/test (a
# test_*.py file or a test_* package). A runner loads the module's tests, runs them, and prints one
# line per test, "<verdict> <test id>", sorted by id; the verdicts are pass, fail, error, skip, xfail
# and xpass, and a failing subtest is a row of its own.
import os
import sys

RUNNER = '''import unittest
import test.%s as mod


class Result(unittest.TestResult):
    def __init__(self):
        super().__init__()
        self.rows = []

    def addSuccess(self, t):
        self.rows.append(("pass", t.id()))

    def addFailure(self, t, e):
        self.rows.append(("fail", t.id()))

    def addError(self, t, e):
        self.rows.append(("error", t.id()))

    def addSkip(self, t, reason):
        self.rows.append(("skip", t.id()))

    def addExpectedFailure(self, t, e):
        self.rows.append(("xfail", t.id()))

    def addUnexpectedSuccess(self, t):
        self.rows.append(("xpass", t.id()))

    def addSubTest(self, test, subtest, err):
        if err is not None:
            self.rows.append(("fail" if issubclass(err[0], test.failureException) else "error", subtest.id()))


suite = unittest.defaultTestLoader.loadTestsFromModule(mod)
res = Result()
suite.run(res)
# A test's own output may end mid-line.
print()
for status, tid in sorted(set(res.rows), key=lambda r: r[1]):
    print(status, tid)
'''

src, out = sys.argv[1:3]
os.makedirs(out, exist_ok=True)
for name in sorted(os.listdir(src)):
    path = os.path.join(src, name)
    if name.startswith("test_") and name.endswith(".py"):
        mod = name[:-3]
    elif name.startswith("test_") and os.path.isfile(os.path.join(path, "__init__.py")):
        mod = name
    else:
        continue
    with open(os.path.join(out, mod + ".py"), "w") as f:
        f.write(RUNNER % mod)
