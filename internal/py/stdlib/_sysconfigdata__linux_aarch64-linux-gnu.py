"""warp's build-time configuration variables, what CPython's generated _sysconfigdata module holds
(docs/56 §7.54). warp has no C build, so only the variables that describe the interpreter itself are
set; any other reads as None, sysconfig.get_config_var's answer for a name it does not know."""

build_time_vars = {
    "ABIFLAGS": "",
    "HAVE_FORK": 0,
    "MULTIARCH": "aarch64-linux-gnu",
    "Py_DEBUG": 0,
    "Py_ENABLE_SHARED": 0,
    "Py_GIL_DISABLED": 0,
    "Py_TRACE_REFS": 0,
    "SOABI": "",
    "TZPATH": "/usr/share/zoneinfo:/usr/lib/zoneinfo:/usr/share/lib/zoneinfo:/etc/zoneinfo",
    "VERSION": "3.12",
    "WITH_DOC_STRINGS": 1,
    "WITH_PYMALLOC": 0,
}
