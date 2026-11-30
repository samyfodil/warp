# A generator's frame object does not keep the generator alive (CPython's frame names its generator
# without a reference): an unstarted coroutine whose frame outlives it is finalized, and warns, when
# its last reference goes; a generator's frame keeps what it showed after the generator is gone.
import gc
import warnings


async def f():
    pass


def g():
    yield 1


with warnings.catch_warnings(record=True) as w:
    warnings.simplefilter("always")
    frame = f().cr_frame
    print("warned at once:", [str(x.message) for x in w])
del frame

it = g()
next(it)
fr = it.gi_frame
del it
print("frame outlives its generator:", fr.f_code.co_name, fr.f_lineno)
fr.clear()
gc.collect()
print("done")
