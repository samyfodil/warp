def tally(n):
    t = 0
    for i in range(n):
        t += i % 9
    return t


print(tally(90))
import helper
from helper import bump, Greeter
import helper as h2
print(helper.bump(), bump(5), helper.counter, h2 is helper, helper.__name__, helper.__doc__)
print(Greeter().greet("you"), helper.uses_global())
helper.VALUE = 1
print(helper.uses_global(), sorted(k for k in vars(helper) if not k.startswith("__")))
from helper import *
print(VALUE, "counter" in dir(), "_private" in dir())
from contextlib import contextmanager, suppress, nullcontext


@contextmanager
def tag(name):
    print("open", name)
    try:
        yield name.upper()
    finally:
        print("close", name)


with tag("a") as t:
    print("inside", t)
with suppress(KeyError):
    {}["x"]
print("suppressed")
try:
    with tag("b"):
        raise ValueError("boom")
except ValueError as e:
    print("propagated", e)
with nullcontext(5) as n:
    print(n)
import contextlib
print(contextlib.suppress.__name__)
