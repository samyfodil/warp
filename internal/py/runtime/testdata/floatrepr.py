def mul(a, b):
    return a * b

def div(a, b):
    return a / b

print(mul(0.00001, 1), mul(1e16, 1), mul(1e100, 1), mul(0.0001, 1), mul(-0.0, 1), mul(1.5e300, 1))
print(mul(2.5, 1), mul(1e22, 1), mul(123456789012345678.0, 1), mul(7, 1.0))
print(div(1, 3), div(2, 3) * 1e-7, div(10, 4), div(-1, 3e20))
