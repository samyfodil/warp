package runtime

// selectConsts: Windows' select module has no poll and so none of its constants, nor PIPE_BUF.
var selectConsts = map[string]int64{}

// selectWritableHup: Winsock's select reports writability itself.
const selectWritableHup = 0
