def mix20(n):
    t = 0
    for i in range(n):
        t += i * 71 % 59
    return t


print(mix20(101))

import unittest, io, re, difflib, argparse, sys


class Calc(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.base = 10

    def setUp(self):
        self.v = self.base + 1

    def tearDown(self):
        self.v = None

    def test_equal(self):
        self.assertEqual(self.v, 11)
        self.assertNotEqual(self.v, 12)
        self.assertAlmostEqual(0.1 + 0.2, 0.3)
        self.assertIsNone(None)
        self.assertIsInstance(self.v, int)
        self.assertCountEqual([1, 2, 2], [2, 1, 2])
        self.assertDictEqual({'a': 1}, {'a': 1})
        self.assertRegex('hello world', r'w\w+')
        self.assertGreater(3, 2)

    def test_dict_fail(self):
        self.assertEqual({'a': 1, 'b': 2}, {'a': 1, 'b': 3})

    def test_str_fail(self):
        self.assertEqual('line one\nline two\n', 'line one\nline 2\n')

    def test_raises(self):
        with self.assertRaises(KeyError) as cm:
            {}['x']
        self.assertEqual(cm.exception.args, ('x',))
        self.assertRaises(ValueError, int, 'z')
        with self.assertRaisesRegex(TypeError, 'unsupported'):
            1 + 'a'
        with self.assertWarns(UserWarning):
            import warnings
            warnings.warn('w')

    @unittest.skipIf(True, 'skipping')
    def test_skipped(self):
        self.fail('no')

    @unittest.expectedFailure
    def test_expected(self):
        self.assertTrue(False)

    def test_sub(self):
        for i in range(4):
            with self.subTest(i=i):
                self.assertNotEqual(i % 3, 2)

    def test_error(self):
        raise RuntimeError('boom')


def run(case):
    stream = io.StringIO()
    suite = unittest.TestLoader().loadTestsFromTestCase(case)
    result = unittest.TextTestRunner(stream=stream, verbosity=2).run(suite)
    out = stream.getvalue()
    out = re.sub(r'Ran (\d+) tests? in [\d.]+s', r'Ran \1 tests', out)
    out = re.sub(r'File "[^"]*unittestmod.py"', 'File "unittestmod.py"', out)
    out = re.sub(r'\n +[~^]+\n', '\n', out)
    print(out)
    print(result.testsRun, len(result.failures), len(result.errors), len(result.skipped),
          len(result.expectedFailures), result.wasSuccessful())


run(Calc)

a = 'one\ntwo\nthree\nfour\n'.splitlines(True)
b = 'one\n2\nthree\nfour\nfive\n'.splitlines(True)
print(''.join(difflib.unified_diff(a, b, 'a.txt', 'b.txt')), end='')
print(''.join(difflib.ndiff(['abcde\n'], ['abXde\n'])), end='')
sm = difflib.SequenceMatcher(None, 'abxcd', 'abcd')
print(round(sm.ratio(), 4), sm.get_matching_blocks(), sm.get_opcodes())
print(difflib.get_close_matches('appel', ['ape', 'apple', 'peach', 'puppy']))
print(''.join(difflib.context_diff(a, b, 'a', 'b')), end='')

p = argparse.ArgumentParser(prog='tool', description='A test tool.')
p.add_argument('files', nargs='+', help='input files')
p.add_argument('-n', '--count', type=int, default=3, help='how many')
p.add_argument('-v', '--verbose', action='store_true')
p.add_argument('--mode', choices=['fast', 'slow'], default='fast')
ns = p.parse_args(['a.txt', 'b.txt', '-n', '5', '-v', '--mode', 'slow'])
print(ns)
q = argparse.ArgumentParser(prog='git')
sub = q.add_subparsers(dest='cmd')
r = sub.add_parser('run', help='run it')
r.add_argument('--jobs', type=int)
print(q.parse_args(['run', '--jobs', '4']), q.format_help())
print(p.format_help())
print(p.format_usage(), end='')
err = io.StringIO()
saved = sys.stderr
sys.stderr = err
try:
    p.parse_args(['--count', 'abc', 'f'])
except SystemExit as e:
    print('exit', e.code)
sys.stderr = saved
print(err.getvalue(), end='')
