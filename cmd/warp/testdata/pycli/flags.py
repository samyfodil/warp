import sys
f = sys.flags
print(sys.argv[1:], f.optimize, f.dont_write_bytecode, f.no_site, f.isolated, f.ignore_environment, f.safe_path, f.no_user_site, f.verbose, f.quiet)
print(sorted(sys._xoptions.items()), sys.warnoptions)
def g():
    "doc"
print(__debug__, g.__doc__)
try:
    assert False, "asserted"
except AssertionError as e:
    print(e)
