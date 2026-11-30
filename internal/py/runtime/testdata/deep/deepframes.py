import sys
import threading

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
        return v0 + v119
    return fat(x + 1, depth - 1) + v119 - v118

sys.setrecursionlimit(20000)
print(fat(1, 19000))

def bounce(n):
    total = 0
    for i in range(40):
        total += fat(i, n + i % 7)
    return total
print(bounce(3990))

def raise_deep(x, depth):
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
        raise ValueError(v119)
    return raise_deep(x + 1, depth - 1)
for d in (5000, 12000, 6000):
    try:
        raise_deep(0, d)
    except ValueError as e:
        tb, n = e.__traceback__, 0
        while tb:
            n += 1
            tb = tb.tb_next
        print("ValueError", e.args[0], n)

def frames_deep(x, depth):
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
        f, n = sys._getframe(), 0
        while f:
            n += 1
            f = f.f_back
        return n
    return frames_deep(x + 1, depth - 1)
print(frames_deep(0, 15000))

def gen_deep(x, depth):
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
        yield from range(v0, v0 + 3)
        return
    yield from gen_deep(x + 1, depth - 1)
print(list(gen_deep(0, 100)))

def gen_inside(depth):
    if depth == 0:
        g = (i * i for i in range(5))
        return sum(g)
    return gen_inside(depth - 1)
print(gen_inside(15000))

out = []
def worker():
    out.append(fat(2, 9000))
t = threading.Thread(target=worker)
t.start()
t.join()
print(out)

try:
    fat(1, 30000)
except RecursionError:
    print("RecursionError")
print(fat(1, 18000) == fat(1, 18000))
