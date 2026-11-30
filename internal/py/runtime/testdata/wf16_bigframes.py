import sys

def fat(x, depth):
    v0 = x + 0
    v1 = x + 1
    v2 = x + 2
    v3 = x + 3
    v4 = x + 4
    v5 = x + 5
    v6 = x + 6
    v7 = x + 7
    v8 = x + 8
    v9 = x + 9
    v10 = x + 10
    v11 = x + 11
    v12 = x + 12
    v13 = x + 13
    v14 = x + 14
    v15 = x + 15
    v16 = x + 16
    v17 = x + 17
    v18 = x + 18
    v19 = x + 19
    v20 = x + 20
    v21 = x + 21
    v22 = x + 22
    v23 = x + 23
    v24 = x + 24
    v25 = x + 25
    v26 = x + 26
    v27 = x + 27
    v28 = x + 28
    v29 = x + 29
    v30 = x + 30
    v31 = x + 31
    v32 = x + 32
    v33 = x + 33
    v34 = x + 34
    v35 = x + 35
    v36 = x + 36
    v37 = x + 37
    v38 = x + 38
    v39 = x + 39
    v40 = x + 40
    v41 = x + 41
    v42 = x + 42
    v43 = x + 43
    v44 = x + 44
    v45 = x + 45
    v46 = x + 46
    v47 = x + 47
    v48 = x + 48
    v49 = x + 49
    v50 = x + 50
    v51 = x + 51
    v52 = x + 52
    v53 = x + 53
    v54 = x + 54
    v55 = x + 55
    v56 = x + 56
    v57 = x + 57
    v58 = x + 58
    v59 = x + 59
    v60 = x + 60
    v61 = x + 61
    v62 = x + 62
    v63 = x + 63
    v64 = x + 64
    v65 = x + 65
    v66 = x + 66
    v67 = x + 67
    v68 = x + 68
    v69 = x + 69
    v70 = x + 70
    v71 = x + 71
    v72 = x + 72
    v73 = x + 73
    v74 = x + 74
    v75 = x + 75
    v76 = x + 76
    v77 = x + 77
    v78 = x + 78
    v79 = x + 79
    v80 = x + 80
    v81 = x + 81
    v82 = x + 82
    v83 = x + 83
    v84 = x + 84
    v85 = x + 85
    v86 = x + 86
    v87 = x + 87
    v88 = x + 88
    v89 = x + 89
    v90 = x + 90
    v91 = x + 91
    v92 = x + 92
    v93 = x + 93
    v94 = x + 94
    v95 = x + 95
    v96 = x + 96
    v97 = x + 97
    v98 = x + 98
    v99 = x + 99
    v100 = x + 100
    v101 = x + 101
    v102 = x + 102
    v103 = x + 103
    v104 = x + 104
    v105 = x + 105
    v106 = x + 106
    v107 = x + 107
    v108 = x + 108
    v109 = x + 109
    v110 = x + 110
    v111 = x + 111
    v112 = x + 112
    v113 = x + 113
    v114 = x + 114
    v115 = x + 115
    v116 = x + 116
    v117 = x + 117
    v118 = x + 118
    v119 = x + 119
    if depth == 0:
        return v0 + v7 + v14 + v21 + v28 + v35 + v42 + v49 + v56 + v63 + v70 + v77 + v84 + v91 + v98 + v105 + v112 + v119
    return fat(x + 1, depth - 1) + v119

print(fat(1, 0), fat(1, 20), fat(2, 100))

sys.setrecursionlimit(5000)
print(fat(1, 3000))
try:
    fat(1, 6000)
except RecursionError:
    print("RecursionError")
print(fat(3, 50))
sys.setrecursionlimit(1000)

def many_args(a, b, c, d, e, f, g, h, i, j, k, l, m, n, o, p, depth):
    if depth == 0:
        return a + p
    return many_args(b, c, d, e, f, g, h, i, j, k, l, m, n, o, p, a, depth - 1)
print(many_args(*range(16), 160))

def callee_changes_caller_state(box):
    box.append("c")
    global helper
    def helper(): return "new"
    return helper()
def helper(): return "old"
def caller_g():
    out = [helper()]
    out.append(callee_changes_caller_state([]))
    out.append(helper())
    return out
print(caller_g())

def materialize_deep(n):
    if n == 0:
        f = sys._getframe()
        d = 0
        while f:
            d += 1
            f = f.f_back
        try:
            raise ValueError
        except ValueError:
            pass
        return d
    return materialize_deep(n - 1)
a = materialize_deep(10)
b = materialize_deep(500)
print(b - a)

def tb_deep(n):
    if n == 0:
        raise ValueError
    return tb_deep(n - 1)
try:
    tb_deep(300)
except ValueError as ex:
    t = ex.__traceback__
    c = 0
    while t:
        c += 1
        t = t.tb_next
    print(c)

def call_after_exception_deep():
    out = 0
    for i in range(50):
        try:
            tb_deep(20)
        except ValueError:
            out += materialize_deep(5) - materialize_deep(5)
        out += fat(1, 3) % 7
    return out
print(call_after_exception_deep())
