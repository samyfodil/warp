package fs

import "os"

const uvFSOFilemap = 0x20000000

// openFlags are the open flags node defines on Windows after O_CREAT, O_EXCL and UV_FS_O_FILEMAP.
var openFlags = []fsConstant{{"O_TRUNC", os.O_TRUNC}, {"O_APPEND", os.O_APPEND}, {"O_SYNC", os.O_SYNC}}
