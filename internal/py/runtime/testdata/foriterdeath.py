log = []


def gen_try():
    try:
        yield 1
        yield 2
    finally:
        log.append("closed")


def always_break():
    for v in gen_try():
        log.append("body")
        break
    log.append("after")


def always_return():
    for v in gen_try():
        log.append("body")
        return "ret"
    log.append("unreached")


def break_late():
    for v in gen_try():
        log.append("body")
        if v == 2:
            break
    log.append("after")


def exhaust():
    for v in gen_try():
        log.append("body")
    log.append("after")


def with_else():
    for v in gen_try():
        log.append("body")
        break
    else:
        log.append("else")
    log.append("after")


def nested():
    for a in gen_try():
        for b in gen_try():
            log.append("inner")
            break
        log.append("outer")
        break
    log.append("after")


def raises():
    try:
        for v in gen_try():
            log.append("body")
            raise ValueError
    except ValueError:
        log.append("caught")


for fn in (always_break, always_return, break_late, exhaust, with_else, nested, raises):
    log.clear()
    r = fn()
    print(fn.__name__, r, log)
