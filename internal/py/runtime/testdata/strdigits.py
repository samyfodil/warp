import sys


def attempt(label, f):
    try:
        r = f()
    except ValueError as e:
        print(label, "ValueError:", e)
    else:
        print(label, "ok", r if len(str(r)) < 60 else len(str(r)))


print(sys.get_int_max_str_digits(), sys.int_info.str_digits_check_threshold)
attempt("at_limit", lambda: int("7" * 4300) % 1000)
attempt("past_limit", lambda: int("7" * 4301))
attempt("underscores_do_not_count", lambda: int("1_" * 4299 + "1") % 1000)
attempt("underscores_past_limit", lambda: int("1_" * 4300 + "1"))
attempt("sign_and_space", lambda: int("  -" + "9" * 4300 + "\n") % 1000)
attempt("invalid_beats_limit", lambda: int("1" * 5000 + "x"))
attempt("double_underscore_beats_limit", lambda: int("1" * 5000 + "__1"))
attempt("trailing_underscore", lambda: int("1" * 5000 + "_"))
attempt("base36_past_limit", lambda: int("z" * 4301, 36))
attempt("base36_invalid_beats_limit", lambda: int("z" * 5000 + "!", 36))
attempt("base16_unlimited", lambda: int("f" * 5000, 16) % 1000)
attempt("base0_hex_unlimited", lambda: int("0x" + "f" * 5000, 0) % 1000)
attempt("base0_decimal_past_limit", lambda: int("9" * 4301, 0))
attempt("bytes_past_limit", lambda: int(b"9" * 4301))
attempt("str_at_limit", lambda: len(str(10 ** 4299)))
attempt("str_past_limit", lambda: str(10 ** 4300))
attempt("str_negative_at_limit", lambda: len(str(-(10 ** 4299))))
attempt("str_huge", lambda: str(1 << 1_000_000))
attempt("repr_huge", lambda: repr(1 << 1_000_000))
attempt("format_huge", lambda: format(1 << 1_000_000, "d"))
attempt("hex_huge_unlimited", lambda: len(hex(1 << 1_000_000)))
sys.set_int_max_str_digits(0)
attempt("unlimited", lambda: len(str(10 ** 5000)))
sys.set_int_max_str_digits(5000)
attempt("raised_limit", lambda: len(str(10 ** 4999)))
attempt("raised_limit_past", lambda: int("1" * 5001))
