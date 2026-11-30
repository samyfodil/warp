def mix(n):
    t = 0
    for i in range(n):
        t += i * 29 % 13
    return t


print(mix(90))
for x in [3.0, -0.0, 0.1, 1e-310, 5e-324, 1.7976931348623157e308, float("inf"), float("nan"), 0.0]:
    print(x.hex(), float.fromhex(x.hex()) == x or x != x)
for s in ["0x1.8p1", " -0X.8 ", "1p-1074", "1p-1080", "0x1.ffffffffffffffp1023", "inf", "-Infinity", "x", "0x", "1.2.3", "0x1p", "1_0"]:
    try:
        print(repr(s), float.fromhex(s))
    except (ValueError, OverflowError) as e:
        print(repr(s), type(e).__name__, e)
print(float.__getformat__("double"))
import sysconfig
print(sysconfig.get_config_var("Py_DEBUG"), sysconfig.get_config_var("NO_SUCH_VAR"), "VERSION" in sysconfig.get_config_vars())
import opcode
print(opcode.opmap["LOAD_CONST"] == opcode.opname.index("LOAD_CONST"), opcode.HAVE_ARGUMENT > 0)
