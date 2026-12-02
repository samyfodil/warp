# Prints, as JSON, the characters RtlUpcaseUnicodeChar maps to another one: [[char, upper], ...] over
# the BMP. Run by a Python on Windows.
import ctypes
import json

up = ctypes.windll.ntdll.RtlUpcaseUnicodeChar
up.restype = ctypes.c_wchar
up.argtypes = [ctypes.c_wchar]
print(json.dumps([[c, ord(up(chr(c)))] for c in range(0x10000) if not 0xD800 <= c <= 0xDFFF and ord(up(chr(c))) != c]))
