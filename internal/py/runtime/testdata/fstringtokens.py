# f-strings are split by CPython's tokenizer (PEP 701): comments and newlines inside replacement
# fields, nested quotes, '=' debug text from set_fstring_expr, and the f-string grammar's errors
# (invalid_replacement_field, invalid_conversion_character, the lambda rule).
cases = [
"f'''A complex trick: {\n2  # two\n}'''",
"f'''\n{\n40 # fourty\n+  # plus\n2  # two\n}'''",
"f'''\n# this is not a comment\n{ # the following operation it's\n3 # this is a number\n* 2}'''",
"f'''\n{# f'a {comment}'\n86 # constant\n# nothing more\n}'''",
"f'''\n{\n# only a comment\n}'''\n",
"f'{1#}'",
"f'{)#}'",
]
for c in cases:
    try:
        print(repr(eval(compile(c, 'c', 'eval'))))
    except SyntaxError as e:
        print('SyntaxError', e.msg)
more = ["f'{}'", "f'{ }'", "f'{!r}'", "f'{:x}'", "f'{=}'", "f'{x!}'", "f'{x!z}'", "f'{x!rr}'", "f'{x! r}'",
        "f'{x!r x}'", "f'{x=x}'", "f'{x:{y}z'", "f'{lambda x:1}'", "f'{a:=1}'", "f'{(a:=1)}'",
        "f'{x=!r:>5}'", "f'{x = }'", "f'{x # c\n=}'", "f'{1:{2:{3}}}'", "f'{\"a\"!r}'", "f'{x!r:{y}}'",
        "f'a{{b}}c'", "rf'\\n{1}\\t'", "f'\\N{BULLET} {1}'", "f'{x:\\x3e5}'", "f'{*a,}'",
        "f'{x!a}'", "f'''{\n1\n+\n2\n}'''", "f'{f\"{1}\"}'", "f'{f'{1}'}'", "f'{x:}'", "f'{x!s:}'", "f'{'", "f'}'", "f'{x'",
        "f'{x:{'"]
x, y, a, w = 'X', 7, [1, 2], 4
for c in more:
    try:
        print(repr(c), '->', repr(eval(compile(c, 'c', 'eval'))))
    except SyntaxError as e:
        print(repr(c), '-> SyntaxError', e.msg, e.offset)
    except Exception as e:
        print(repr(c), '->', type(e).__name__, e)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
