package fs

// fsite is a call of node's fs lib that may throw or run JavaScript: Go makes it in the frame node's
// function has there (frames.go).
type fsite uint16

// The scripts of fsSites.
const (
	mFS = iota
	mUtils
	mValidators
	mPromises
	mContext
	mStreams
	mDir
	mRimraf
	mUtil
	mCp
	mCpSync
	mUtilPublic
	mAssert
	mGlob
	mWatchers
	mRecWatch
	mErrors
)

var fsScripts = [...]string{
	mFS:         "node:fs",
	mUtils:      "node:internal/fs/utils",
	mValidators: "node:internal/validators",
	mPromises:   "node:internal/fs/promises",
	mContext:    "node:internal/fs/read/context",
	mStreams:    "node:internal/fs/streams",
	mDir:        "node:internal/fs/dir",
	mRimraf:     "node:internal/fs/rimraf",
	mUtil:       "node:internal/util",
	mCp:         "node:internal/fs/cp/cp",
	mCpSync:     "node:internal/fs/cp/cp-sync",
	mUtilPublic: "node:util",
	mAssert:     "node:internal/assert",
	mGlob:       "node:internal/fs/glob",
	mWatchers:   "node:internal/fs/watchers",
	mRecWatch:   "node:internal/fs/recursive_watch",
	mErrors:     "node:internal/errors",
}

// fsSite is where a call is: the function making it in script, installed as method when that is
// not its name, a construct frame when construct, at its line and column in node 23.11.1.
type fsSite struct {
	script       uint8
	name, method string
	line, column int
	construct    bool
}

// fsSites are the sites the declarations below register, each an fsite; fsite 0 is none.
var fsSites = []fsSite{{}}

func site(script uint8, name string, line, column int) fsite {
	return addSite(fsSite{script: script, name: name, line: line, column: column})
}

func methodSite(script uint8, name, method string, line, column int) fsite {
	return addSite(fsSite{script: script, name: name, method: method, line: line, column: column})
}

func constructSite(script uint8, name string, line, column int) fsite {
	return addSite(fsSite{script: script, name: name, line: line, column: column, construct: true})
}

func addSite(s fsSite) fsite {
	fsSites = append(fsSites, s)
	return fsite(len(fsSites) - 1)
}

// exportFrames are the frames fs's functions run in, each from the first of its calls. A function
// moves its frame (api.at) only within its own.
var exportFrames = map[string]fsite{
	"access": sAccessPath, "accessSync": sAccessSyncPath,
	"appendFile": sAppendFileCallback, "appendFileSync": sAppendFileSyncOptions,
	"chmod": sChmodPath, "chmodSync": sChmodSyncPath,
	"chown": sChownCallback, "chownSync": sChownSyncPath,
	"close": sClose, "closeSync": sCloseSync,
	"copyFile": sCopyFileSrc, "copyFileSync": sCopyFileSyncSrc,
	"exists": sExistsCallback, "existsSync": sExistsSyncPath,
	"fchmod": sFchmodMode, "fchmodSync": sFchmodSyncMode,
	"fchown": sFchownUID, "fchownSync": sFchownSyncUID,
	"fdatasync": sFdatasyncCallback, "fdatasyncSync": sFdatasyncSync,
	"fstat": sFstatCallback, "fstatSync": sFstatSyncBigint,
	"fsync": sFsyncCallback, "fsyncSync": sFsyncSync,
	"ftruncate": sFtruncateLen, "ftruncateSync": sFtruncateSyncLen,
	"futimes": sFutimesAtime, "futimesSync": sFutimesSyncAtime,
	"lchmod": sLchmodCallback, "lchmodSync": sLchmodSyncOpen,
	"lchown": sLchownCallback, "lchownSync": sLchownSyncPath,
	"link": sLinkCallback, "linkSync": sLinkSyncTarget,
	"lstat": sLstatCallback, "lstatSync": sLstatSyncPath,
	"lutimes": sLutimesCallback, "lutimesSync": sLutimesSyncPath,
	"mkdir": sMkdirMode, "mkdirSync": sMkdirSyncMode,
	"mkdtemp": sMkdtempCallback, "mkdtempSync": sMkdtempSyncOptions,
	"open": sOpenPath, "openSync": sOpenSyncPath,
	"read": sReadFd, "readSync": sReadSyncFd,
	"readdir": sReaddirCallback, "readdirSync": sReaddirSyncOptions,
	"readFile": sReadFileCallback, "readFileSync": sReadFileSyncOptions,
	"readlink": sReadlinkCallback, "readlinkSync": sReadlinkSyncOptions,
	"readv": sReadvFd, "readvSync": sReadvSyncFd,
	"realpath": sRealpathCallback, "realpathSync": sRealpathSyncOptions,
	"rename": sRenameCallback, "renameSync": sRenameSyncPath,
	"rm": sRmPath, "rmSync": sRmSyncOptions,
	"rmdir": sRmdirCallback, "rmdirSync": sRmdirSyncPath,
	"stat": sStatCallback, "statSync": sStatSyncPath,
	"statfs": sStatfsCallback, "statfsSync": sStatfsSyncPath,
	"symlink": sSymlinkCallback, "symlinkSync": sSymlinkSyncType,
	"truncate": sTruncateLen, "truncateSync": sTruncateSyncOpen,
	"unlink": sUnlinkCallback, "unlinkSync": sUnlinkSyncPath,
	"utimes": sUtimesCallback, "utimesSync": sUtimesSyncPath,
	"write": sWriteFd, "writeSync": sWriteSyncFd,
	"writeFile": sWriteFileCallback, "writeFileSync": sWriteFileSyncOptions,
	"writev": sWritevFd, "writevSync": sWritevSyncFd,
	"createReadStream": sCreateReadStream, "createWriteStream": sCreateWriteStream,
	"cp": sCpCallback, "cpSync": sCpSyncOptions,
	"glob": sGlobMakeCallback, "globSync": sGlobSyncNew,
	"watch": sWatchOptions, "watchFile": sWatchFilePath, "unwatchFile": sUnwatchFilePath,
}

// fs.watch, fs.watchFile and fs.unwatchFile; fs.promises.watch (_watch, over watchers.js's watch);
// node:internal/fs/watchers' FSWatcher and StatWatcher, and recursive_watch's FSWatcher, which
// fs.watch makes for a recursive watch on Linux.
var (
	sWatchOptions        = site(mFS, "watch", 2531, 13)
	sWatchCopy           = site(mFS, "watch", 2534, 13)
	sWatchPath           = site(mFS, "watch", 2541, 16)
	sWatchNewRecursive   = site(mFS, "watch", 2547, 15)
	sWatchStartRecursive = site(mFS, "watch", 2548, 36)
	sWatchNew            = site(mFS, "watch", 2550, 15)
	sWatchStart          = site(mFS, "watch", 2551, 36)
	sWatchListener       = site(mFS, "watch", 2558, 13)
	sWatchAborted        = site(mFS, "watch", 2562, 15)
	sWatchAbortListen    = site(mFS, "watch", 2566, 22)
	sWatchOnce           = site(mFS, "watch", 2567, 15)

	sWatchFilePath     = site(mFS, "watchFile", 2594, 14)
	sWatchFileResolve  = site(mFS, "watchFile", 2595, 25)
	sWatchFileListener = site(mFS, "watchFile", 2612, 3)
	sWatchFileNew      = site(mFS, "watchFile", 2617, 12)
	sWatchFileStart    = site(mFS, "watchFile", 2618, 39)
	sWatchFileAddRef   = site(mFS, "watchFile", 2622, 47)
	sWatchFileAdd      = site(mFS, "watchFile", 2625, 8)

	sUnwatchFilePath     = site(mFS, "unwatchFile", 2636, 14)
	sUnwatchFileResolve  = site(mFS, "unwatchFile", 2637, 25)
	sUnwatchFileBefore   = site(mFS, "unwatchFile", 2643, 38)
	sUnwatchFileRemove   = site(mFS, "unwatchFile", 2644, 10)
	sUnwatchFileAfter    = site(mFS, "unwatchFile", 2645, 14)
	sUnwatchFileClean    = site(mFS, "unwatchFile", 2646, 49)
	sUnwatchFileRemoveAl = site(mFS, "unwatchFile", 2648, 10)
	sUnwatchFileCleanAll = site(mFS, "unwatchFile", 2649, 47)
	sUnwatchFileCount    = site(mFS, "unwatchFile", 2652, 12)
	sUnwatchFileStop     = site(mFS, "unwatchFile", 2653, 10)

	sStatOnchange       = site(mWatchers, "onchange", 92, 8)
	sStatStartPath      = site(mWatchers, "StatWatcher.<computed>", 118, 14)
	sStatStartInterval  = site(mWatchers, "StatWatcher.<computed>", 119, 3)
	sStatStartHandle    = site(mWatchers, "StatWatcher.<computed>", 120, 28)
	sFSOnchangeClose    = site(mWatchers, "FSWatcher._handle.onchange", 204, 22)
	sFSOnchangeError    = site(mWatchers, "FSWatcher._handle.onchange", 207, 21)
	sFSOnchangeEmitErr  = site(mWatchers, "FSWatcher._handle.onchange", 213, 12)
	sFSOnchangeEmit     = site(mWatchers, "FSWatcher._handle.onchange", 215, 12)
	sFSStartAssert      = site(mWatchers, "FSWatcher.<computed>", 235, 3)
	sFSStartPath        = site(mWatchers, "FSWatcher.<computed>", 240, 14)
	sFSStartHandle      = site(mWatchers, "FSWatcher.<computed>", 242, 28)
	sFSStartError       = site(mWatchers, "FSWatcher.<computed>", 247, 19)
	sFSCloseAssert      = site(mWatchers, "close", 271, 3)
	sFSCloseHandle      = site(mWatchers, "close", 275, 16)
	sFSCloseTick        = site(mWatchers, "close", 277, 11)
	sEmitCloseNT        = site(mWatchers, "emitCloseNT", 291, 8)
	sWatchGenPath       = site(mWatchers, "watch", 305, 33)
	sWatchGenOptions    = site(mWatchers, "watch", 306, 3)
	sWatchGenPersistent = site(mWatchers, "watch", 315, 3)
	sWatchGenRecursive  = site(mWatchers, "watch", 316, 3)
	sWatchGenSignal     = site(mWatchers, "watch", 317, 3)
	sWatchGenEncoding   = site(mWatchers, "watch", 321, 11)
	sWatchGenAborted    = site(mWatchers, "watch", 325, 11)
	sWatchGenCancelEnd  = site(mWatchers, "oncancel", 330, 12)
	sWatchGenCancel     = site(mWatchers, "oncancel", 331, 12)
	sWatchGenListen     = site(mWatchers, "watch", 337, 14)
	sWatchGenOnchange   = site(mWatchers, "handle.onchange", 341, 23)
	sWatchGenOnClose    = site(mWatchers, "handle.onchange", 347, 16)
	sWatchGenStart      = site(mWatchers, "watch", 355, 24)
	sWatchGenError      = site(mWatchers, "watch", 357, 21)
	sWatchGenClose      = site(mWatchers, "watch", 365, 14)
	sWatchGenAwait      = site(mWatchers, "watch", 370, 13)
	sWatchGenAbort      = site(mWatchers, "watch", 373, 11)
	sWatchGenFinally    = site(mWatchers, "watch", 375, 12)
	sWatchGenUnlisten   = site(mWatchers, "watch", 376, 13)

	sPWatchOptions        = methodSite(mPromises, "_watch", "watch", 1243, 3)
	sPWatchRecursive      = methodSite(mPromises, "_watch", "watch", 1246, 5)
	sPWatchNewRecursive   = methodSite(mPromises, "_watch", "watch", 1252, 23)
	sPWatchStartRecursive = methodSite(mPromises, "_watch", "watch", 1253, 29)
	sPWatchYieldRecursive = methodSite(mPromises, "_watch", "watch", 1254, 7)
	sPWatchYield          = methodSite(mPromises, "_watch", "watch", 1259, 3)

	sRWAssert     = constructSite(mRecWatch, "FSWatcher", 51, 5)
	sRWRecursive  = constructSite(mRecWatch, "FSWatcher", 57, 7)
	sRWPersistent = constructSite(mRecWatch, "FSWatcher", 61, 7)
	sRWSignal     = constructSite(mRecWatch, "FSWatcher", 65, 7)
	sRWEncoding   = constructSite(mRecWatch, "FSWatcher", 71, 13)

	sRWCloseWatcher   = site(mRecWatch, "close", 86, 33)
	sRWCloseEmit      = site(mRecWatch, "close", 92, 10)
	sRWUnwatchWatcher = site(mRecWatch, "#unwatchFiles", 101, 39)
	sRWFolderRead     = site(mRecWatch, "#watchFolder", 111, 21)
	sRWFolderEmit     = site(mRecWatch, "#watchFolder", 123, 16)
	sRWFolderLink     = site(mRecWatch, "#watchFolder", 125, 20)
	sRWFolderWatch    = site(mRecWatch, "#watchFolder", 130, 28)
	sRWFolderIsDir    = site(mRecWatch, "#watchFolder", 131, 22)
	sRWFolderIsLink   = site(mRecWatch, "#watchFolder", 131, 45)
	sRWFolderRecurse  = site(mRecWatch, "#watchFolder", 132, 32)
	sRWFolderError    = site(mRecWatch, "#watchFolder", 143, 12)
	sRWFileStat       = site(mRecWatch, "#watchFile", 159, 28)
	sRWFileWatch      = site(mRecWatch, "#watchFile", 163, 21)

	sRWChangeStat     = site(mRecWatch, "", 170, 24)
	sRWChangeBirth    = site(mRecWatch, "", 176, 89)
	sRWChangeClose    = site(mRecWatch, "", 180, 17)
	sRWChangeEmit     = site(mRecWatch, "", 181, 14)
	sRWChangeUnwatch  = site(mRecWatch, "", 182, 27)
	sRWChangeEmitFile = site(mRecWatch, "", 185, 14)
	sRWChangeEmitLink = site(mRecWatch, "", 189, 14)
	sRWChangeIsDir    = site(mRecWatch, "", 190, 31)
	sRWChangeFolder   = site(mRecWatch, "", 191, 26)
	sRWChangeEmitChg  = site(mRecWatch, "", 194, 14)

	sRWStartResolve = site(mRecWatch, "[kFSWatchStart]", 201, 16)
	sRWStartPath    = site(mRecWatch, "[kFSWatchStart]", 201, 28)
	sRWStartStat    = site(mRecWatch, "[kFSWatchStart]", 204, 37)
	sRWStartIsFile  = site(mRecWatch, "[kFSWatchStart]", 208, 33)
	sRWStartWatch   = site(mRecWatch, "[kFSWatchStart]", 210, 22)
	sRWStartIsDir   = site(mRecWatch, "[kFSWatchStart]", 211, 16)
	sRWStartFolder  = site(mRecWatch, "[kFSWatchStart]", 212, 26)
)

// fs.glob, fs.globSync and fs.promises.glob, and node:internal/fs/glob's Glob. A walk calls
// #addSubpattern from #addSubpatterns in globSync, from #iterateSubpatterns in glob.
var (
	sGlobMakeCallback = site(mFS, "glob", 3195, 14)
	sGlobIIFE         = site(mFS, "glob", 3206, 5)
	sGlobNew          = site(mFS, "", 3201, 40)
	sGlobFromAsync    = site(mFS, "", 3201, 25)
	sGlobAwait        = site(mFS, "", 3201, 19)
	sGlobCallback     = site(mFS, "", 3202, 7)
	sGlobCatch        = site(mFS, "", 3204, 7)
	sGlobSyncNew      = site(mFS, "globSync", 3212, 10)
	sGlobSyncCall     = site(mFS, "globSync", 3212, 37)
	sPGlobNew         = site(mPromises, "glob", 1266, 10)
	sPGlobYield       = site(mPromises, "glob", 1266, 3)

	sGlobOptions  = constructSite(mGlob, "Glob", 269, 5)
	sGlobExclude  = constructSite(mGlob, "Glob", 274, 7)
	sGlobAssert   = constructSite(mGlob, "Glob", 276, 9)
	sGlobPatterns = constructSite(mGlob, "Glob", 291, 7)
	sGlobPattern  = constructSite(mGlob, "Glob", 294, 7)
	sAssert       = site(mAssert, "assert", 11, 11)

	sGlobSyncWalk       = site(mGlob, "globSync", 312, 29)
	sGlobSyncResults    = site(mGlob, "globSync", 318, 12)
	sGlobSyncResultStat = site(mGlob, "", 320, 51)
	sGlobYield          = site(mGlob, "glob", 543, 9)

	// Cache's statSync and readdirSync, getDirentSync's lstatSync
	sGlobCacheStatSync    = site(mGlob, "statSync", 133, 17)
	sGetDirentSync        = site(mGlob, "getDirentSync", 67, 16)
	sGlobCacheReaddirSync = site(mGlob, "readdirSync", 156, 13)

	sAddSubpatternResolve      = site(mGlob, "#addSubpattern", 331, 22)
	sAddSubpatternIsDir        = site(mGlob, "#addSubpattern", 337, 21)
	sAddSubpatternStat         = site(mGlob, "#addSubpattern", 337, 40)
	sAddSubpatternExcludeTypes = site(mGlob, "#addSubpattern", 343, 34)
	sAddSubpatternExcludeStat  = site(mGlob, "#addSubpattern", 345, 28)
	sAddSubpatternExcludePath  = site(mGlob, "#addSubpattern", 349, 31)

	sAddSubpatternsResolve   = site(mGlob, "#addSubpatterns", 364, 22)
	sAddSubpatternsStat      = site(mGlob, "#addSubpatterns", 365, 30)
	sAddSubpatternsDrive     = site(mGlob, "#addSubpatterns", 376, 26)
	sAddSubpatternsRoot      = site(mGlob, "#addSubpatterns", 381, 26)
	sAddSubpatternsUp        = site(mGlob, "#addSubpatterns", 386, 26)
	sAddSubpatternsDot       = site(mGlob, "#addSubpatterns", 391, 26)
	sAddSubpatternsStatLast  = site(mGlob, "#addSubpatterns", 398, 32)
	sAddSubpatternsStatFirst = site(mGlob, "#addSubpatterns", 419, 32)
	sAddSubpatternsReaddir   = site(mGlob, "#addSubpatterns", 427, 30)
	sAddSubpatternsExclude   = site(mGlob, "#addSubpatterns", 448, 71)
	sAddSubpatternsChild     = site(mGlob, "#addSubpatterns", 532, 28)

	sIterateResolve     = site(mGlob, "#iterateSubpatterns", 555, 22)
	sIterateStat        = site(mGlob, "#iterateSubpatterns", 556, 18)
	sIterateDrive       = site(mGlob, "#iterateSubpatterns", 567, 26)
	sIterateRoot        = site(mGlob, "#iterateSubpatterns", 572, 26)
	sIterateUp          = site(mGlob, "#iterateSubpatterns", 577, 26)
	sIterateDot         = site(mGlob, "#iterateSubpatterns", 582, 26)
	sIterateStatLast    = site(mGlob, "#iterateSubpatterns", 589, 20)
	sIterateStatFirst   = site(mGlob, "#iterateSubpatterns", 619, 20)
	sIterateReaddir     = site(mGlob, "#iterateSubpatterns", 627, 18)
	sIterateLength      = site(mGlob, "#iterateSubpatterns", 630, 34)
	sIterateExclude     = site(mGlob, "#iterateSubpatterns", 648, 71)
	sIterateYieldStat   = site(mGlob, "#iterateSubpatterns", 707, 61)
	sIterateYieldParent = site(mGlob, "#iterateSubpatterns", 715, 61)
	sIterateChild       = site(mGlob, "#iterateSubpatterns", 756, 28)
)

// fs.cp, fs.cpSync and fs.promises.cp, with util.callbackify's frames around cp's cpFn.
var (
	sCpCallback = site(mFS, "cp", 3108, 14)
	sCpOptions  = site(mFS, "cp", 3109, 13)
	sCpSrc      = site(mFS, "cp", 3110, 9)
	sCpDest     = site(mFS, "cp", 3111, 10)
	sCpFn       = site(mFS, "cp", 3113, 3)

	sCpSyncOptions = site(mFS, "cpSync", 3125, 13)
	sCpSyncSrc     = site(mFS, "cpSync", 3126, 9)
	sCpSyncDest    = site(mFS, "cpSync", 3127, 10)
	sCpSyncFn      = site(mFS, "cpSync", 3129, 3)

	sPCpOptions = site(mPromises, "cp", 609, 13)
	sPCpSrc     = site(mPromises, "cp", 610, 9)
	sPCpDest    = site(mPromises, "cp", 611, 10)
	sPCpFn      = site(mPromises, "cp", 612, 30)

	sCallbackified         = site(mUtilPublic, "cpFnCallbackified", 242, 5)
	sCallbackifyOnRejected = site(mUtilPublic, "callbackifyOnRejected", 219, 10)

	sAssertFail = site(mAssert, "fail", 17, 9)
)

// The calls of node:internal/fs/cp/cp-sync, each function's own frame.
var (
	sCpsFilter        = site(mCpSync, "cpSyncFn", 49, 29)
	sCpsFilterPromise = site(mCpSync, "cpSyncFn", 51, 13)
	sCpsCheckPaths    = site(mCpSync, "cpSyncFn", 56, 13)
	sCpsGetStats      = site(mCpSync, "cpSyncFn", 58, 10)

	sCpsStatSrc     = site(mCpSync, "getStats", 64, 19)
	sCpsStatDest    = site(mCpSync, "getStats", 65, 20)
	sCpsOnDir       = site(mCpSync, "getStats", 68, 12)
	sCpsOnFile      = site(mCpSync, "getStats", 72, 12)
	sCpsOnLink      = site(mCpSync, "getStats", 74, 12)
	sCpsUnreachable = site(mCpSync, "getStats", 79, 10)

	sCpsOnFileCopy = site(mCpSync, "onFile", 83, 25)
	sCpsOnFileMay  = site(mCpSync, "onFile", 84, 10)

	sCpsMayUnlink = site(mCpSync, "mayCopyFile", 90, 5)
	sCpsMayCopy   = site(mCpSync, "mayCopyFile", 91, 12)
	sCpsMayExists = site(mCpSync, "mayCopyFile", 93, 11)

	sCpsCopyFile       = site(mCpSync, "copyFile", 104, 3)
	sCpsCopyTimestamps = site(mCpSync, "copyFile", 105, 32)
	sCpsCopyMode       = site(mCpSync, "copyFile", 106, 10)

	sCpsTimesWritable = site(mCpSync, "handleTimestamps", 113, 35)
	sCpsTimesSet      = site(mCpSync, "handleTimestamps", 114, 10)
	sCpsWritable      = site(mCpSync, "makeFileWritable", 122, 10)
	sCpsSetMode       = site(mCpSync, "setDestMode", 126, 10)
	sCpsSetTimesStat  = site(mCpSync, "setDestTimestamps", 133, 26)
	sCpsSetTimes      = site(mCpSync, "setDestTimestamps", 134, 10)

	sCpsOnDirMake = site(mCpSync, "onDir", 139, 25)
	sCpsOnDirCopy = site(mCpSync, "onDir", 140, 10)
	sCpsMkdir     = site(mCpSync, "mkDirAndCopy", 144, 3)
	sCpsMkdirCopy = site(mCpSync, "mkDirAndCopy", 145, 3)
	sCpsMkdirMode = site(mCpSync, "mkDirAndCopy", 146, 10)

	sCpsOpendir          = site(mCpSync, "copyDir", 151, 15)
	sCpsReadSync         = site(mCpSync, "copyDir", 156, 26)
	sCpsJoinSrc          = site(mCpSync, "copyDir", 158, 23)
	sCpsJoinDest         = site(mCpSync, "copyDir", 159, 24)
	sCpsDirFilter        = site(mCpSync, "copyDir", 163, 27)
	sCpsDirFilterPromise = site(mCpSync, "copyDir", 165, 17)
	sCpsDirGetStats      = site(mCpSync, "copyDir", 170, 9)
	sCpsCloseSync        = site(mCpSync, "copyDir", 174, 9)

	sCpsReadlinkSrc  = site(mCpSync, "onLink", 180, 21)
	sCpsIsAbsSrc     = site(mCpSync, "onLink", 181, 29)
	sCpsDirnameSrc   = site(mCpSync, "onLink", 182, 27)
	sCpsResolveSrc   = site(mCpSync, "onLink", 182, 19)
	sCpsSymlinkNew   = site(mCpSync, "onLink", 185, 12)
	sCpsReadlinkDest = site(mCpSync, "onLink", 189, 20)
	sCpsSymlinkOver  = site(mCpSync, "onLink", 195, 14)
	sCpsIsAbsDest    = site(mCpSync, "onLink", 199, 8)
	sCpsDirnameDest  = site(mCpSync, "onLink", 200, 28)
	sCpsResolveDest  = site(mCpSync, "onLink", 200, 20)
	sCpsSubdir       = site(mCpSync, "onLink", 202, 7)
	sCpsLinkSubdir   = site(mCpSync, "onLink", 203, 11)
	sCpsLinkStat     = site(mCpSync, "onLink", 215, 7)
	sCpsLinkDirSub   = site(mCpSync, "onLink", 215, 39)
	sCpsLinkOverDir  = site(mCpSync, "onLink", 216, 11)
	sCpsCopyLink     = site(mCpSync, "onLink", 224, 10)

	sCpsCopyLinkUnlink  = site(mCpSync, "copyLink", 228, 3)
	sCpsCopyLinkSymlink = site(mCpSync, "copyLink", 229, 10)
)

// The calls and awaits of node:internal/fs/cp/cp's functions: an await's site is its async
// function's frame in an async trace.
var (
	sCpFnCheckPaths       = site(mCp, "cpFn", 65, 23)
	sCpFnAwaitCheckPaths  = site(mCp, "cpFn", 65, 17)
	sCpFnParentPaths      = site(mCp, "cpFn", 68, 9)
	sCpFnAwaitParentPaths = site(mCp, "cpFn", 68, 3)
	sCpFnParentDir        = site(mCp, "cpFn", 69, 10)

	sCpCheckFilter      = site(mCp, "checkPaths", 73, 35)
	sCpCheckAwaitFilter = site(mCp, "checkPaths", 73, 24)
	sCpCheckStats       = site(mCp, "checkPaths", 76, 45)
	sCpCheckAwaitStats  = site(mCp, "checkPaths", 76, 39)
	sCpCheckSame        = site(mCp, "checkPaths", 79, 13)
	sCpCheckDirToFile   = site(mCp, "checkPaths", 88, 13)
	sCpCheckFileToDir   = site(mCp, "checkPaths", 98, 13)
	sCpCheckSubdirCall  = site(mCp, "checkPaths", 109, 32)
	sCpCheckSubdir      = site(mCp, "checkPaths", 110, 11)

	sCpStatFunc       = site(mCp, "statFunc", 128, 15)
	sCpLstatFunc      = site(mCp, "statFunc", 129, 15)
	sCpGetStatsAll    = site(mCp, "getStats", 130, 10)
	sCpGetStatsSrc    = site(mCp, "getStats", 131, 5)
	sCpGetStatsThen   = site(mCp, "getStats", 132, 5)
	sCpGetStatsDest   = site(mCp, "getStats", 132, 26)
	sCpParentDirname  = site(mCp, "checkParentDir", 140, 22)
	sCpParentExists   = site(mCp, "checkParentDir", 141, 27)
	sCpParentAwait    = site(mCp, "checkParentDir", 141, 21)
	sCpParentCopy     = site(mCp, "checkParentDir", 142, 25)
	sCpParentMkdir    = site(mCp, "checkParentDir", 143, 9)
	sCpParentAwaitDir = site(mCp, "checkParentDir", 143, 3)
	sCpParentMadeCopy = site(mCp, "checkParentDir", 144, 10)
	sCpExistsThen     = site(mCp, "pathExists", 148, 10)
	sCpExistsStat     = site(mCp, "pathExists", 149, 5)

	sCpPathsDirnameSrc  = site(mCp, "checkParentPaths", 159, 29)
	sCpPathsResolveSrc  = site(mCp, "checkParentPaths", 159, 21)
	sCpPathsDirnameDest = site(mCp, "checkParentPaths", 160, 30)
	sCpPathsResolveDest = site(mCp, "checkParentPaths", 160, 22)
	sCpPathsParse       = site(mCp, "checkParentPaths", 161, 50)
	sCpPathsStat        = site(mCp, "checkParentPaths", 166, 22)
	sCpPathsAwaitStat   = site(mCp, "checkParentPaths", 166, 16)
	sCpPathsSubdir      = site(mCp, "checkParentPaths", 172, 11)
	sCpPathsNext        = site(mCp, "checkParentPaths", 180, 10)

	sCpSubdirSrc  = site(mCp, "isSrcSubdir", 189, 18)
	sCpSubdirDest = site(mCp, "isSrcSubdir", 190, 19)
	sCpNormalize  = site(mCp, "normalizePathToArray", 184, 45)

	sCpForCopyStat      = site(mCp, "getStatsForCopy", 196, 25)
	sCpForCopyAwaitStat = site(mCp, "getStatsForCopy", 196, 19)
	sCpForCopyOnDir     = site(mCp, "getStatsForCopy", 198, 12)
	sCpForCopyIsDir     = site(mCp, "getStatsForCopy", 200, 11)
	sCpForCopyOnFile    = site(mCp, "getStatsForCopy", 210, 12)
	sCpForCopyOnLink    = site(mCp, "getStatsForCopy", 212, 12)
	sCpForCopySocket    = site(mCp, "getStatsForCopy", 214, 11)
	sCpForCopyFIFO      = site(mCp, "getStatsForCopy", 222, 11)
	sCpForCopyUnknown   = site(mCp, "getStatsForCopy", 230, 9)

	sCpOnFileCopy = site(mCp, "onFile", 240, 25)
	sCpOnFileMay  = site(mCp, "onFile", 241, 10)

	sCpMayUnlink      = site(mCp, "mayCopyFile", 246, 11)
	sCpMayAwaitUnlink = site(mCp, "mayCopyFile", 246, 5)
	sCpMayCopy        = site(mCp, "mayCopyFile", 247, 12)
	sCpMayExists      = site(mCp, "mayCopyFile", 249, 11)

	sCpCopyFile      = site(mCp, "_copyFile", 260, 9)
	sCpCopyAwaitFile = site(mCp, "_copyFile", 260, 3)
	sCpCopyTimes     = site(mCp, "_copyFile", 262, 12)
	sCpCopyMode      = site(mCp, "_copyFile", 264, 10)

	sCpTimesWritable      = site(mCp, "handleTimestampsAndMode", 272, 11)
	sCpTimesAwaitWritable = site(mCp, "handleTimestampsAndMode", 272, 5)
	sCpTimesSet           = site(mCp, "handleTimestampsAndMode", 274, 10)
	sCpWritable           = site(mCp, "makeFileWritable", 282, 10)
	sCpTimesModeSet       = site(mCp, "setDestTimestampsAndMode", 286, 9)
	sCpTimesModeAwaitSet  = site(mCp, "setDestTimestampsAndMode", 286, 3)
	sCpTimesModeMode      = site(mCp, "setDestTimestampsAndMode", 287, 10)
	sCpSetMode            = site(mCp, "setDestMode", 291, 10)
	sCpSetTimesStat       = site(mCp, "setDestTimestamps", 298, 32)
	sCpSetTimesAwaitStat  = site(mCp, "setDestTimestamps", 298, 26)
	sCpSetTimes           = site(mCp, "setDestTimestamps", 299, 10)

	sCpOnDirMake      = site(mCp, "onDir", 303, 25)
	sCpOnDirCopy      = site(mCp, "onDir", 304, 10)
	sCpMkdir          = site(mCp, "mkDirAndCopy", 308, 9)
	sCpMkdirAwait     = site(mCp, "mkDirAndCopy", 308, 3)
	sCpMkdirCopy      = site(mCp, "mkDirAndCopy", 309, 9)
	sCpMkdirAwaitCopy = site(mCp, "mkDirAndCopy", 309, 3)
	sCpMkdirMode      = site(mCp, "mkDirAndCopy", 310, 10)

	sCpDirOpen         = site(mCp, "copyDir", 314, 21)
	sCpDirAwaitOpen    = site(mCp, "copyDir", 314, 15)
	sCpDirNext         = site(mCp, "copyDir", 316, 27)
	sCpDirJoinSrc      = site(mCp, "copyDir", 317, 21)
	sCpDirJoinDest     = site(mCp, "copyDir", 318, 22)
	sCpDirCheck        = site(mCp, "copyDir", 319, 41)
	sCpDirAwaitCheck   = site(mCp, "copyDir", 319, 35)
	sCpDirForCopy      = site(mCp, "copyDir", 320, 25)
	sCpDirAwaitForCopy = site(mCp, "copyDir", 320, 19)

	sCpLinkReadSrc       = site(mCp, "onLink", 325, 27)
	sCpLinkAwaitReadSrc  = site(mCp, "onLink", 325, 21)
	sCpLinkIsAbsSrc      = site(mCp, "onLink", 326, 34)
	sCpLinkDirnameSrc    = site(mCp, "onLink", 327, 27)
	sCpLinkResolveSrc    = site(mCp, "onLink", 327, 19)
	sCpLinkSymlinkNew    = site(mCp, "onLink", 330, 12)
	sCpLinkReadDest      = site(mCp, "onLink", 334, 26)
	sCpLinkAwaitReadDest = site(mCp, "onLink", 334, 20)
	sCpLinkSymlinkOver   = site(mCp, "onLink", 340, 14)
	sCpLinkIsAbsDest     = site(mCp, "onLink", 344, 8)
	sCpLinkDirnameDest   = site(mCp, "onLink", 345, 28)
	sCpLinkResolveDest   = site(mCp, "onLink", 345, 20)
	sCpLinkSubdirCall    = site(mCp, "onLink", 347, 7)
	sCpLinkSubdir        = site(mCp, "onLink", 348, 11)
	sCpLinkStat          = site(mCp, "onLink", 360, 25)
	sCpLinkAwaitStat     = site(mCp, "onLink", 360, 19)
	sCpLinkDirSubCall    = site(mCp, "onLink", 361, 32)
	sCpLinkOverDir       = site(mCp, "onLink", 362, 11)
	sCpLinkCopy          = site(mCp, "onLink", 370, 10)

	sCpCopyLinkUnlink      = site(mCp, "copyLink", 374, 9)
	sCpCopyLinkAwaitUnlink = site(mCp, "copyLink", 374, 3)
	sCpCopyLinkSymlink     = site(mCp, "copyLink", 375, 10)
)

// The streams of node:internal/fs/streams. A prototype method has the name V8 infers from its
// assignment, "ReadStream._read"; a callback arrow none, its frame showing its position alone.
var (
	sCreateReadStream    = site(mFS, "createReadStream", 3161, 10)
	sCreateWriteStream   = site(mFS, "createWriteStream", 3184, 10)
	sFhCreateReadStream  = site(mPromises, "createReadStream", 358, 12)
	sFhCreateWriteStream = site(mPromises, "createWriteStream", 376, 12)

	sReadStreamCall       = site(mStreams, "ReadStream", 164, 12)
	sReadStreamCopy       = constructSite(mStreams, "ReadStream", 167, 13)
	sReadStreamOptions    = constructSite(mStreams, "ReadStream", 167, 24)
	sReadStreamOpen       = constructSite(mStreams, "ReadStream", 178, 5)
	sReadStreamURL        = constructSite(mStreams, "ReadStream", 181, 17)
	sReadStreamPath       = constructSite(mStreams, "ReadStream", 185, 5)
	sReadStreamFd         = constructSite(mStreams, "ReadStream", 187, 15)
	sReadStreamImport     = constructSite(mStreams, "ReadStream", 187, 30)
	sReadStreamRead       = constructSite(mStreams, "ReadStream", 193, 3)
	sReadStreamClose      = constructSite(mStreams, "ReadStream", 196, 5)
	sReadStreamStart      = constructSite(mStreams, "ReadStream", 206, 5)
	sReadStreamEnd        = constructSite(mStreams, "ReadStream", 215, 5)
	sReadStreamStartEnd   = constructSite(mStreams, "ReadStream", 218, 13)
	sReadStreamReadable   = constructSite(mStreams, "ReadStream", 226, 3)
	sWriteStreamCall      = site(mStreams, "WriteStream", 323, 12)
	sWriteStreamCopy      = constructSite(mStreams, "WriteStream", 325, 13)
	sWriteStreamOptions   = constructSite(mStreams, "WriteStream", 325, 24)
	sWriteStreamOpen      = constructSite(mStreams, "WriteStream", 333, 5)
	sWriteStreamURL       = constructSite(mStreams, "WriteStream", 336, 17)
	sWriteStreamPath      = constructSite(mStreams, "WriteStream", 340, 5)
	sWriteStreamFd        = constructSite(mStreams, "WriteStream", 342, 15)
	sWriteStreamImport    = constructSite(mStreams, "WriteStream", 342, 30)
	sWriteStreamNoWrite   = constructSite(mStreams, "WriteStream", 349, 11)
	sWriteStreamWrite     = constructSite(mStreams, "WriteStream", 354, 5)
	sWriteStreamWritev    = constructSite(mStreams, "WriteStream", 358, 5)
	sWriteStreamClose     = constructSite(mStreams, "WriteStream", 362, 5)
	sWriteStreamFlush     = constructSite(mStreams, "WriteStream", 369, 5)
	sWriteStreamFsync     = constructSite(mStreams, "WriteStream", 370, 5)
	sWriteStreamStart     = constructSite(mStreams, "WriteStream", 387, 5)
	sWriteStreamWritable  = constructSite(mStreams, "WriteStream", 392, 3)
	sWriteStreamEncoding  = constructSite(mStreams, "WriteStream", 395, 10)
	sImportFdHandleFs     = site(mStreams, "importFd", 149, 13)
	sImportFdOps          = site(mStreams, "importFd", 152, 19)
	sImportFdRef          = site(mStreams, "importFd", 153, 20)
	sImportFdOn           = site(mStreams, "importFd", 154, 16)
	sImportFdType         = site(mStreams, "importFd", 158, 9)
	sConstructDone        = site(mStreams, "_construct", 51, 5)
	sConstructPatched     = site(mStreams, "_construct", 70, 12)
	sConstructOpen        = site(mStreams, "_construct", 72, 17)
	sOpenedFailed         = site(mStreams, "", 74, 9)
	sOpenedDone           = site(mStreams, "", 77, 9)
	sOpenedOpen           = site(mStreams, "", 78, 16)
	sOpenedReady          = site(mStreams, "", 79, 16)
	sPatchedEmitDone      = site(mStreams, "stream.emit", 61, 9)
	sPatchedEmitOpen      = site(mStreams, "stream.emit", 62, 9)
	sPatchedEmitFailed    = site(mStreams, "stream.emit", 65, 9)
	sPatchedEmit          = site(mStreams, "stream.emit", 67, 9)
	sFhOpsOpen            = site(mStreams, "open", 89, 13)
	sFhOpsUnref           = site(mStreams, "close", 92, 13)
	sFhOpsClose           = site(mStreams, "close", 93, 35)
	sFhOpsClosed          = site(mStreams, "", 94, 34)
	sFhOpsSync            = site(mStreams, "fsync", 97, 35)
	sFhOpsSynced          = site(mStreams, "", 97, 49)
	sFhOpsRead            = site(mStreams, "read", 100, 35)
	sFhOpsReadOk          = site(mStreams, "", 101, 35)
	sFhOpsReadErr         = site(mStreams, "", 102, 37)
	sFhOpsWrite           = site(mStreams, "write", 105, 35)
	sFhOpsWriteOk         = site(mStreams, "", 106, 35)
	sFhOpsWriteErr        = site(mStreams, "", 107, 37)
	sFhOpsWritev          = site(mStreams, "writev", 110, 35)
	sFhOpsWritevOk        = site(mStreams, "", 111, 35)
	sFhOpsWritevErr       = site(mStreams, "", 112, 37)
	sCloseNoFd            = site(mStreams, "close", 119, 5)
	sCloseFsync           = site(mStreams, "close", 121, 17)
	sCloseClose           = site(mStreams, "close", 125, 5)
	sFlushedClose         = site(mStreams, "", 122, 7)
	sCloseFdClose         = site(mStreams, "_close", 130, 15)
	sClosedCallback       = site(mStreams, "", 131, 5)
	sReadEnded            = site(mStreams, "ReadStream._read", 254, 10)
	sReadAlloc            = site(mStreams, "ReadStream._read", 258, 22)
	sReadRead             = site(mStreams, "ReadStream._read", 262, 6)
	sReadIoDone           = site(mStreams, "", 267, 14)
	sReadFailed           = site(mStreams, "", 272, 9)
	sReadShrink           = site(mStreams, "", 284, 30)
	sReadCopy             = site(mStreams, "", 285, 15)
	sReadPush             = site(mStreams, "", 289, 14)
	sReadPushEnd          = site(mStreams, "", 291, 14)
	sReadDestroyOnce      = site(mStreams, "ReadStream._destroy", 304, 10)
	sReadDestroyed        = site(mStreams, "", 304, 32)
	sReadDestroyClose     = site(mStreams, "ReadStream._destroy", 306, 5)
	sReadCloseFinished    = site(mStreams, "ReadStream.close", 311, 33)
	sReadCloseDestroy     = site(mStreams, "ReadStream.close", 312, 8)
	sWriteAllWriteOp      = site(mStreams, "writeAll", 418, 13)
	sWriteAllDestroyed    = site(mStreams, "", 426, 23)
	sWriteAllFailed       = site(mStreams, "", 426, 14)
	sWriteAllSystemError  = site(mStreams, "", 437, 10)
	sWriteAllGaveUp       = site(mStreams, "", 437, 7)
	sWriteAllRest         = site(mStreams, "", 439, 34)
	sWriteAllAgain        = site(mStreams, "", 439, 16)
	sWriteAllDone         = site(mStreams, "", 441, 7)
	sWritevAllWriteOp     = site(mStreams, "writevAll", 447, 13)
	sWritevAllDestroyed   = site(mStreams, "", 455, 23)
	sWritevAllFailed      = site(mStreams, "", 455, 14)
	sWritevAllSystemError = site(mStreams, "", 466, 10)
	sWritevAllGaveUp      = site(mStreams, "", 466, 7)
	sWritevAllConcat      = site(mStreams, "", 468, 36)
	sWritevAllRest        = site(mStreams, "", 468, 52)
	sWritevAllAgain       = site(mStreams, "", 468, 17)
	sWritevAllDone        = site(mStreams, "", 470, 7)
	sWriteWriteAll        = site(mStreams, "WriteStream._write", 477, 12)
	sWroteDestroyed       = site(mStreams, "", 481, 7)
	sWroteIoDone          = site(mStreams, "", 482, 19)
	sWrote                = site(mStreams, "", 485, 5)
	sWritevWriteAll       = site(mStreams, "WriteStream._writev", 505, 13)
	sWrotevDestroyed      = site(mStreams, "", 509, 7)
	sWrotevIoDone         = site(mStreams, "", 510, 19)
	sWrotev               = site(mStreams, "", 513, 5)
	sWriteDestroyOnce     = site(mStreams, "WriteStream._destroy", 528, 10)
	sWriteDestroyed       = site(mStreams, "", 528, 32)
	sWriteDestroyClose    = site(mStreams, "WriteStream._destroy", 530, 5)
	sWriteCloseTick       = site(mStreams, "WriteStream.close", 537, 15)
	sWriteCloseOn         = site(mStreams, "WriteStream.close", 540, 10)
	sWriteCloseFinish     = site(mStreams, "WriteStream.close", 546, 10)
	sWriteCloseEnd        = site(mStreams, "WriteStream.close", 551, 8)
)

// internal/fs/utils and internal/validators.
var (
	sStringToFlagsInt32 = site(mUtils, "stringToFlags", 608, 5)
	sStringToFlags      = site(mUtils, "stringToFlags", 645, 9)
	sGetOptions         = site(mUtils, "getOptions", 341, 11)
	sGetOptionsEncoding = site(mUtils, "getOptions", 345, 5)
	sGetOptionsSignal   = site(mUtils, "getOptions", 348, 5)
	sAssertEncoding     = site(mUtils, "assertEncoding", 157, 11)
	sToUnixTimestamp    = site(mUtils, "toUnixTimestamp", 677, 9)
	sIsInt32            = site(mValidators, "isInt32", 45, 27)
	sParseFileMode      = site(mValidators, "parseFileMode", 79, 3)
)

// fs.js's helpers.
var (
	sMakeCallback         = site(mFS, "makeCallback", 187, 3)
	sMakeStatsCallback    = site(mFS, "makeStatsCallback", 196, 3)
	sTryStatSync          = site(mFS, "tryStatSync", 393, 25)
	sTryStatSyncClose     = site(mFS, "tryStatSync", 395, 8)
	sTryCreateBuffer      = site(mFS, "tryCreateBuffer", 405, 13)
	sTryCreateBufferClose = site(mFS, "tryCreateBuffer", 410, 32)
	sTryReadSync          = site(mFS, "tryReadSync", 419, 20)
	sTryReadSyncClose     = site(mFS, "tryReadSync", 422, 32)
)

// fs.js's callback functions.
var (
	sCloseCallback = site(mFS, "close", 507, 16)
	sClose         = site(mFS, "close", 511, 11)

	sAccessPath     = site(mFS, "access", 229, 10)
	sAccessCallback = site(mFS, "access", 230, 14)
	sAccess         = site(mFS, "access", 234, 11)

	sExistsCallback = site(mFS, "exists", 255, 3)
	sExistsAccess   = site(mFS, "exists", 262, 8)
	sExistsFalse    = site(mFS, "exists", 264, 12)

	sCheckAborted         = site(mFS, "checkAborted", 343, 15)
	sCheckAbortedCallback = site(mFS, "checkAborted", 344, 5)
	sCheckAbortedError    = site(mFS, "checkAborted", 344, 14)

	sReadFileCallback = site(mFS, "readFile", 366, 3)
	sReadFileOptions  = site(mFS, "readFile", 367, 13)
	sReadFileIsFd     = site(mFS, "readFile", 370, 22)
	sReadFileAborted  = site(mFS, "readFile", 382, 7)
	sReadFileFlags    = site(mFS, "readFile", 385, 23)
	sReadFilePath     = site(mFS, "readFile", 389, 16)

	sReadFd        = site(mFS, "read", 607, 8)
	sReadOptions   = site(mFS, "read", 614, 7)
	sReadParams    = site(mFS, "read", 632, 7)
	sReadBuffer    = site(mFS, "read", 641, 3)
	sReadCallback  = site(mFS, "read", 642, 3)
	sReadOffset    = site(mFS, "read", 647, 5)
	sReadLengthInt = site(mFS, "read", 650, 3)
	sReadTick      = site(mFS, "read", 653, 20)
	sReadEmpty     = site(mFS, "read", 659, 11)
	sReadLength    = site(mFS, "read", 663, 3)
	sReadPosition  = site(mFS, "read", 668, 5)
	sRead          = site(mFS, "read", 679, 11)

	sRmPath    = site(mFS, "rm", 1223, 10)
	sRmOptions = site(mFS, "rm", 1225, 3)

	sFstatCallback = site(mFS, "fstat", 1606, 14)
	sFstatBigint   = site(mFS, "fstat", 1608, 41)
	sFstat         = site(mFS, "fstat", 1610, 11)

	sLstatCallback = site(mFS, "lstat", 1629, 14)
	sLstatPath     = site(mFS, "lstat", 1630, 10)
	sLstatBigint   = site(mFS, "lstat", 1637, 41)
	sLstat         = site(mFS, "lstat", 1639, 11)

	sStatCallback = site(mFS, "stat", 1657, 14)
	sStatBigint   = site(mFS, "stat", 1659, 41)
	sStat         = site(mFS, "stat", 1661, 11)
	sStatPath     = site(mFS, "stat", 1661, 16)

	sStatfsCallback = site(mFS, "statfs", 1669, 3)
	sStatfsPath     = site(mFS, "statfs", 1670, 10)
	sStatfsBigint   = site(mFS, "statfs", 1671, 41)
	sStatfs         = site(mFS, "statfs", 1679, 11)

	sWriteAllAborted       = site(mFS, "writeAll", 2288, 15)
	sWriteAllAbortError    = site(mFS, "writeAll", 2289, 24)
	sWriteAllAbortCallback = site(mFS, "writeAll", 2291, 7)
	sWriteAllWrite         = site(mFS, "writeAll", 2300, 6)

	sWriteFileCallback = site(mFS, "writeFile", 2357, 3)
	sWriteFileOptions  = site(mFS, "writeFile", 2358, 13)
	sWriteFileFlush    = site(mFS, "writeFile", 2367, 3)
	sWriteFileData     = site(mFS, "writeFile", 2370, 5)
	sWriteFileIsFd     = site(mFS, "writeFile", 2374, 7)
	sWriteFileWriteAll = site(mFS, "writeFile", 2377, 5)
	sWriteFileAborted  = site(mFS, "writeFile", 2381, 7)
	sWriteFileOpen     = site(mFS, "writeFile", 2384, 6)

	sAppendFileCallback = site(mFS, "appendFile", 2475, 3)
	sAppendFileWrite    = site(mFS, "appendFile", 2485, 6)

	sOpendirCallback    = site(mDir, "opendir", 286, 3)
	sOpendirPath        = site(mDir, "opendir", 288, 10)
	sOpendirOptions     = site(mDir, "opendir", 289, 13)
	sOpendir            = site(mDir, "opendir", 304, 14)
	sOpendirSyncPath    = site(mDir, "opendirSync", 312, 10)
	sOpendirSyncOptions = site(mDir, "opendirSync", 313, 13)
	sOpendirSync        = site(mDir, "opendirSync", 315, 29)

	sReadvFd       = site(mFS, "readv", 763, 8)
	sReadvBuffers  = site(mFS, "readv", 764, 3)
	sReadvCallback = site(mFS, "readv", 766, 3)

	sWritevFd       = site(mFS, "writev", 947, 8)
	sWritevBuffers  = site(mFS, "writev", 948, 3)
	sWritevCallback = site(mFS, "writev", 950, 3)

	sTruncateWarn     = site(mFS, "truncate", 1037, 5)
	sTruncateFd       = site(mFS, "truncate", 1038, 15)
	sTruncateLen      = site(mFS, "truncate", 1047, 3)
	sTruncateCallback = site(mFS, "truncate", 1049, 3)
	sTruncateOpen     = site(mFS, "truncate", 1050, 6)

	sFtruncateLen      = site(mFS, "ftruncate", 1098, 3)
	sFtruncateCallback = site(mFS, "ftruncate", 1100, 14)
	sFtruncate         = site(mFS, "ftruncate", 1104, 11)

	sFdatasyncCallback = site(mFS, "fdatasync", 1261, 20)
	sFdatasync         = site(mFS, "fdatasync", 1262, 11)
	sFsyncCallback     = site(mFS, "fsync", 1285, 20)
	sFsync             = site(mFS, "fsync", 1286, 11)

	sWriteFd             = site(mFS, "write", 819, 8)
	sWriteCallback       = site(mFS, "write", 824, 5)
	sWriteOffset         = site(mFS, "write", 837, 7)
	sWriteLength         = site(mFS, "write", 843, 5)
	sWriteData           = site(mFS, "write", 851, 3)
	sWriteEncoding       = site(mFS, "write", 864, 3)
	sWriteStringCallback = site(mFS, "write", 866, 3)

	sOpenPath     = site(mFS, "open", 535, 10)
	sOpenMode     = site(mFS, "open", 544, 12)
	sOpenFlags    = site(mFS, "open", 546, 23)
	sOpenCallback = site(mFS, "open", 547, 14)

	sReadlinkCallback = site(mFS, "readlink", 1766, 14)
	sReadlinkOptions  = site(mFS, "readlink", 1767, 13)
	sReadlink         = site(mFS, "readlink", 1770, 11)
	sReadlinkPath     = site(mFS, "readlink", 1770, 20)

	sRealpathCallback = site(mFS, "realpath", 2871, 5)
	sRealpathOptions  = site(mFS, "realpath", 2873, 13)
	sRealpathURL      = site(mFS, "realpath", 2874, 7)
	sRealpathString   = site(mFS, "realpath", 2877, 5)
	sRealpathPath     = site(mFS, "realpath", 2879, 3)

	// realpath.native is an arrow function assigned to the property: no name of its own.
	sRealpathNativeCallback  = methodSite(mFS, "", "native", 3010, 14)
	sRealpathNativeCbOptions = methodSite(mFS, "", "native", 3011, 13)
	sRealpathNativeCbPath    = methodSite(mFS, "", "native", 3012, 10)
	sRealpathNativeCb        = methodSite(mFS, "", "native", 3015, 11)

	sMkdtempCallback = site(mFS, "mkdtemp", 3029, 14)
	sMkdtempOptions  = site(mFS, "mkdtemp", 3030, 13)
	sMkdtempPrefix   = site(mFS, "mkdtemp", 3032, 12)
	sMkdtempWarn     = site(mFS, "mkdtemp", 3033, 3)
	sMkdtemp         = site(mFS, "mkdtemp", 3037, 11)

	sRmdirCallback  = site(mFS, "rmdir", 1148, 14)
	sRmdirPath      = site(mFS, "rmdir", 1149, 10)
	sRmdirWarn      = site(mFS, "rmdir", 1152, 5)
	sRmdirRmOptions = site(mFS, "rmdir", 1153, 5)
	sRmdirOptions   = site(mFS, "rmdir", 1172, 5)

	sMkdirMode      = site(mFS, "mkdir", 1315, 12)
	sMkdirRecursive = site(mFS, "mkdir", 1319, 7)
	sMkdirModeOpt   = site(mFS, "mkdir", 1322, 14)
	sMkdirCallback  = site(mFS, "mkdir", 1325, 14)
	sMkdirPath      = site(mFS, "mkdir", 1330, 5)

	sReaddirCallback  = site(mFS, "readdir", 1525, 14)
	sReaddirOptions   = site(mFS, "readdir", 1526, 13)
	sReaddirPath      = site(mFS, "readdir", 1527, 10)
	sReaddirRecursive = site(mFS, "readdir", 1529, 5)

	sRenameCallback = site(mFS, "rename", 1003, 14)
	sRename         = site(mFS, "rename", 1006, 11)
	sRenamePath     = site(mFS, "rename", 1007, 5)
	sRenameDest     = site(mFS, "rename", 1008, 5)

	sLinkCallback = site(mFS, "link", 1907, 14)
	sLinkTarget   = site(mFS, "link", 1909, 18)
	sLinkPath     = site(mFS, "link", 1910, 13)
	sLink         = site(mFS, "link", 1915, 11)

	sUnlinkCallback = site(mFS, "unlink", 1942, 14)
	sUnlink         = site(mFS, "unlink", 1945, 11)
	sUnlinkPath     = site(mFS, "unlink", 1945, 18)

	sSymlinkCallback = site(mFS, "symlink", 1795, 16)
	sSymlinkType     = site(mFS, "symlink", 1798, 5)
	sSymlinkTarget   = site(mFS, "symlink", 1815, 12)
	sSymlinkPath     = site(mFS, "symlink", 1816, 10)

	sFchmodMode     = site(mFS, "fchmod", 1965, 10)
	sFchmodCallback = site(mFS, "fchmod", 1966, 14)
	sFchmod         = site(mFS, "fchmod", 1975, 11)

	sLchmodCallback = site(mFS, "lchmod", 2002, 3)
	sLchmodMode     = site(mFS, "lchmod", 2003, 10)
	sLchmodOpen     = site(mFS, "lchmod", 2004, 6)

	sChmodPath     = site(mFS, "chmod", 2045, 10)
	sChmodMode     = site(mFS, "chmod", 2046, 10)
	sChmodCallback = site(mFS, "chmod", 2047, 14)
	sChmod         = site(mFS, "chmod", 2051, 11)

	sLchownCallback = site(mFS, "lchown", 2076, 14)
	sLchownPath     = site(mFS, "lchown", 2077, 10)
	sLchownUID      = site(mFS, "lchown", 2078, 3)
	sLchownGID      = site(mFS, "lchown", 2079, 3)
	sLchown         = site(mFS, "lchown", 2082, 11)

	sFchownUID      = site(mFS, "fchown", 2108, 3)
	sFchownGID      = site(mFS, "fchown", 2109, 3)
	sFchownCallback = site(mFS, "fchown", 2110, 14)
	sFchown         = site(mFS, "fchown", 2118, 11)

	sChownCallback = site(mFS, "chown", 2148, 14)
	sChownPath     = site(mFS, "chown", 2149, 10)
	sChownUID      = site(mFS, "chown", 2150, 3)
	sChownGID      = site(mFS, "chown", 2151, 3)
	sChown         = site(mFS, "chown", 2155, 11)

	sUtimesCallback = site(mFS, "utimes", 2183, 14)
	sUtimesPath     = site(mFS, "utimes", 2184, 10)
	sUtimes         = site(mFS, "utimes", 2188, 11)
	sUtimesAtime    = site(mFS, "utimes", 2190, 5)
	sUtimesMtime    = site(mFS, "utimes", 2191, 5)

	sFutimesAtime    = site(mFS, "futimes", 2222, 11)
	sFutimesMtime    = site(mFS, "futimes", 2223, 11)
	sFutimesCallback = site(mFS, "futimes", 2224, 14)
	sFutimes         = site(mFS, "futimes", 2228, 11)

	sLutimesCallback = site(mFS, "lutimes", 2258, 14)
	sLutimesPath     = site(mFS, "lutimes", 2259, 10)
	sLutimes         = site(mFS, "lutimes", 2263, 11)
	sLutimesAtime    = site(mFS, "lutimes", 2265, 5)
	sLutimesMtime    = site(mFS, "lutimes", 2266, 5)

	sAppendFileOptions = site(mFS, "appendFile", 2476, 13)
	sAppendFileIsFd    = site(mFS, "appendFile", 2482, 24)

	sCopyFileSrc      = site(mFS, "copyFile", 3069, 9)
	sCopyFileDest     = site(mFS, "copyFile", 3070, 10)
	sCopyFileCallback = site(mFS, "copyFile", 3071, 14)
	sCopyFile         = site(mFS, "copyFile", 3075, 11)
)

// fs.js's sync functions, each at the calls it makes in its order.
var (
	sAccessSync     = site(mFS, "accessSync", 245, 11)
	sAccessSyncPath = site(mFS, "accessSync", 245, 18)

	sExistsSyncPath = site(mFS, "existsSync", 288, 12)
	sExistsSync     = site(mFS, "existsSync", 293, 18)

	sReadFileSyncOptions    = site(mFS, "readFileSync", 437, 13)
	sReadFileSyncIsInt32    = site(mFS, "readFileSync", 440, 10)
	sReadFileSyncPath       = site(mFS, "readFileSync", 441, 14)
	sReadFileSyncUtf8       = site(mFS, "readFileSync", 443, 20)
	sReadFileSyncFlags      = site(mFS, "readFileSync", 443, 39)
	sReadFileSyncIsFd       = site(mFS, "readFileSync", 446, 20)
	sReadFileSyncOpen       = site(mFS, "readFileSync", 447, 35)
	sReadFileSyncStat       = site(mFS, "readFileSync", 449, 17)
	sReadFileSyncBuffer     = site(mFS, "readFileSync", 458, 14)
	sReadFileSyncReadSized  = site(mFS, "readFileSync", 465, 19)
	sReadFileSyncReadChunks = site(mFS, "readFileSync", 473, 19)
	sReadFileSyncClose      = site(mFS, "readFileSync", 482, 8)

	sCloseSync = site(mFS, "closeSync", 520, 11)

	sOpenSync      = site(mFS, "openSync", 563, 18)
	sOpenSyncPath  = site(mFS, "openSync", 564, 5)
	sOpenSyncFlags = site(mFS, "openSync", 565, 5)
	sOpenSyncMode  = site(mFS, "openSync", 566, 5)

	sReadSyncFd        = site(mFS, "readSync", 700, 8)
	sReadSyncBuffer    = site(mFS, "readSync", 702, 3)
	sReadSyncOptions   = site(mFS, "readSync", 707, 7)
	sReadSyncOffset    = site(mFS, "readSync", 720, 5)
	sReadSyncLengthInt = site(mFS, "readSync", 723, 3)
	sReadSyncEmpty     = site(mFS, "readSync", 730, 11)
	sReadSyncLength    = site(mFS, "readSync", 734, 3)
	sReadSyncPosition  = site(mFS, "readSync", 739, 5)
	sReadSync          = site(mFS, "readSync", 742, 18)

	sReadvSyncFd      = site(mFS, "readvSync", 790, 8)
	sReadvSyncBuffers = site(mFS, "readvSync", 791, 3)
	sReadvSync        = site(mFS, "readvSync", 796, 18)

	sWriteSyncFd       = site(mFS, "writeSync", 891, 8)
	sWriteSyncOffset   = site(mFS, "writeSync", 909, 7)
	sWriteSyncLength   = site(mFS, "writeSync", 913, 5)
	sWriteSyncBuffer   = site(mFS, "writeSync", 914, 22)
	sWriteSyncData     = site(mFS, "writeSync", 917, 5)
	sWriteSyncEncoding = site(mFS, "writeSync", 918, 5)
	sWriteSyncString   = site(mFS, "writeSync", 922, 22)
	sWriteSync         = site(mFS, "writeSync", 925, 3)

	sWritevSyncFd      = site(mFS, "writevSync", 981, 8)
	sWritevSyncBuffers = site(mFS, "writevSync", 982, 3)
	sWritevSync        = site(mFS, "writevSync", 991, 18)

	sRenameSync     = site(mFS, "renameSync", 1022, 11)
	sRenameSyncPath = site(mFS, "renameSync", 1023, 5)
	sRenameSyncDest = site(mFS, "renameSync", 1024, 5)

	sTruncateSyncWarn     = site(mFS, "truncateSync", 1071, 5)
	sTruncateSyncFd       = site(mFS, "truncateSync", 1072, 15)
	sTruncateSyncOpen     = site(mFS, "truncateSync", 1078, 17)
	sTruncateSyncTruncate = site(mFS, "truncateSync", 1080, 8)
	sTruncateSyncClose    = site(mFS, "truncateSync", 1082, 8)

	sFtruncateSyncLen = site(mFS, "ftruncateSync", 1114, 3)
	sFtruncateSync    = site(mFS, "ftruncateSync", 1115, 11)

	sRmdirSyncPath      = site(mFS, "rmdirSync", 1190, 10)
	sRmdirSyncWarn      = site(mFS, "rmdirSync", 1193, 5)
	sRmdirSyncRmOptions = site(mFS, "rmdirSync", 1194, 15)
	sRmdirSyncRm        = site(mFS, "rmdirSync", 1196, 22)
	sRmdirSyncOptions   = site(mFS, "rmdirSync", 1199, 5)
	sRmdirSync          = site(mFS, "rmdirSync", 1202, 11)

	sRmSyncOptions = site(mFS, "rmSync", 1247, 16)
	sRmSync        = site(mFS, "rmSync", 1248, 18)
	sRmSyncPath    = site(mFS, "rmSync", 1248, 25)

	// validateRmOptionsSync, hideStackFrames's wrappedFn of a function whose lstat a failure's
	// stack leaves out.
	sRmOptionsSyncHidden = site(mErrors, "wrappedFn", 537, 14)
	sRmOptionsSyncLstat  = site(mUtils, "", 858, 8)

	sFdatasyncSync = site(mFS, "fdatasyncSync", 1273, 11)
	sFsyncSync     = site(mFS, "fsyncSync", 1296, 11)

	sMkdirSyncMode      = site(mFS, "mkdirSync", 1350, 12)
	sMkdirSyncRecursive = site(mFS, "mkdirSync", 1354, 7)
	sMkdirSyncModeOpt   = site(mFS, "mkdirSync", 1357, 14)
	sMkdirSync          = site(mFS, "mkdirSync", 1361, 26)
	sMkdirSyncPath      = site(mFS, "mkdirSync", 1362, 5)

	sReaddirSyncOptions   = site(mFS, "readdirSync", 1571, 13)
	sReaddirSyncPath      = site(mFS, "readdirSync", 1572, 10)
	sReaddirSyncRecursive = site(mFS, "readdirSync", 1574, 5)
	sReaddirSyncTree      = site(mFS, "readdirSync", 1578, 12)
	sReaddirSync          = site(mFS, "readdirSync", 1581, 26)
	// readdirSyncRecursive reading each directory with its inner function read.
	sReaddirSyncTreeRead    = site(mFS, "readdirSyncRecursive", 1504, 5)
	sReaddirSyncTreeReaddir = site(mFS, "read", 1486, 35)

	sFstatSync        = site(mFS, "fstatSync", 1690, 25)
	sFstatSyncBigint  = site(mFS, "fstatSync", 1690, 43)
	sLstatSyncPath    = site(mFS, "lstatSync", 1708, 10)
	sLstatSync        = site(mFS, "lstatSync", 1713, 25)
	sLstatSyncBigint  = site(mFS, "lstatSync", 1715, 13)
	sStatSync         = site(mFS, "statSync", 1737, 25)
	sStatSyncPath     = site(mFS, "statSync", 1738, 5)
	sStatSyncBigint   = site(mFS, "statSync", 1739, 13)
	sStatfsSync       = site(mFS, "statfsSync", 1750, 25)
	sStatfsSyncPath   = site(mFS, "statfsSync", 1750, 32)
	sStatfsSyncBigint = site(mFS, "statfsSync", 1750, 64)

	sReadlinkSyncOptions = site(mFS, "readlinkSync", 1781, 13)
	sReadlinkSync        = site(mFS, "readlinkSync", 1782, 18)
	sReadlinkSyncPath    = site(mFS, "readlinkSync", 1782, 27)

	sSymlinkSyncType   = site(mFS, "symlinkSync", 1868, 3)
	sSymlinkSyncStat   = site(mFS, "symlinkSync", 1871, 9)
	sSymlinkSyncTarget = site(mFS, "symlinkSync", 1888, 12)
	sSymlinkSyncPath   = site(mFS, "symlinkSync", 1889, 10)
	sSymlinkSync       = site(mFS, "symlinkSync", 1891, 11)

	sLinkSyncTarget = site(mFS, "linkSync", 1926, 18)
	sLinkSyncPath   = site(mFS, "linkSync", 1927, 13)
	sLinkSync       = site(mFS, "linkSync", 1929, 11)

	sUnlinkSync     = site(mFS, "unlinkSync", 1954, 11)
	sUnlinkSyncPath = site(mFS, "unlinkSync", 1954, 18)

	sFchmodSync     = site(mFS, "fchmodSync", 1988, 11)
	sFchmodSyncMode = site(mFS, "fchmodSync", 1990, 5)

	sLchmodSyncOpen  = site(mFS, "lchmodSync", 2026, 17)
	sLchmodSyncChmod = site(mFS, "lchmodSync", 2031, 8)
	sLchmodSyncClose = site(mFS, "lchmodSync", 2033, 8)

	sChmodSyncPath = site(mFS, "chmodSync", 2061, 10)
	sChmodSyncMode = site(mFS, "chmodSync", 2062, 10)
	sChmodSync     = site(mFS, "chmodSync", 2064, 11)

	sLchownSyncPath = site(mFS, "lchownSync", 2093, 10)
	sLchownSyncUID  = site(mFS, "lchownSync", 2094, 3)
	sLchownSyncGID  = site(mFS, "lchownSync", 2095, 3)
	sLchownSync     = site(mFS, "lchownSync", 2096, 11)

	sFchownSyncUID = site(mFS, "fchownSync", 2129, 3)
	sFchownSyncGID = site(mFS, "fchownSync", 2130, 3)
	sFchownSync    = site(mFS, "fchownSync", 2135, 11)

	sChownSyncPath = site(mFS, "chownSync", 2167, 10)
	sChownSyncUID  = site(mFS, "chownSync", 2168, 3)
	sChownSyncGID  = site(mFS, "chownSync", 2169, 3)
	sChownSync     = site(mFS, "chownSync", 2170, 11)

	sUtimesSync      = site(mFS, "utimesSync", 2205, 11)
	sUtimesSyncPath  = site(mFS, "utimesSync", 2206, 5)
	sUtimesSyncAtime = site(mFS, "utimesSync", 2207, 5)
	sUtimesSyncMtime = site(mFS, "utimesSync", 2208, 5)

	sFutimesSync      = site(mFS, "futimesSync", 2241, 11)
	sFutimesSyncAtime = site(mFS, "futimesSync", 2243, 5)
	sFutimesSyncMtime = site(mFS, "futimesSync", 2244, 5)

	sLutimesSync      = site(mFS, "lutimesSync", 2280, 11)
	sLutimesSyncPath  = site(mFS, "lutimesSync", 2281, 5)
	sLutimesSyncAtime = site(mFS, "lutimesSync", 2282, 5)
	sLutimesSyncMtime = site(mFS, "lutimesSync", 2283, 5)

	sWriteFileSyncOptions = site(mFS, "writeFileSync", 2408, 13)
	sWriteFileSyncFlush   = site(mFS, "writeFileSync", 2417, 3)
	sWriteFileSyncIsInt32 = site(mFS, "writeFileSync", 2423, 10)
	sWriteFileSyncPath    = site(mFS, "writeFileSync", 2424, 14)
	sWriteFileSyncUtf8    = site(mFS, "writeFileSync", 2427, 20)
	sWriteFileSyncFlags   = site(mFS, "writeFileSync", 2430, 7)
	sWriteFileSyncMode    = site(mFS, "writeFileSync", 2431, 7)
	sWriteFileSyncData    = site(mFS, "writeFileSync", 2436, 5)
	sWriteFileSyncIsFd    = site(mFS, "writeFileSync", 2440, 20)
	sWriteFileSyncOpen    = site(mFS, "writeFileSync", 2441, 35)
	sWriteFileSyncWrite   = site(mFS, "writeFileSync", 2447, 26)
	sWriteFileSyncFsync   = site(mFS, "writeFileSync", 2453, 10)
	sWriteFileSyncClose   = site(mFS, "writeFileSync", 2456, 23)

	sAppendFileSyncOptions = site(mFS, "appendFileSync", 2500, 13)
	sAppendFileSyncIsFd    = site(mFS, "appendFileSync", 2506, 24)
	sAppendFileSyncWrite   = site(mFS, "appendFileSync", 2509, 6)

	sRealpathSyncOptions  = site(mFS, "realpathSync", 2713, 13)
	sRealpathSyncURL      = site(mFS, "realpathSync", 2714, 7)
	sRealpathSyncString   = site(mFS, "realpathSync", 2716, 5)
	sRealpathSyncPath     = site(mFS, "realpathSync", 2718, 3)
	sRealpathSyncRoot     = site(mFS, "realpathSync", 2746, 25)
	sRealpathSyncLinkRoot = site(mFS, "realpathSync", 2830, 27)
	sRealpathSyncLstat    = site(mFS, "realpathSync", 2788, 29)
	sRealpathSyncStat     = site(mFS, "realpathSync", 2812, 17)
	sRealpathSyncLink     = site(mFS, "realpathSync", 2813, 30)

	// realpathSync.native is an arrow function assigned to the property: no name of its own.
	sRealpathNativeOptions = methodSite(mFS, "", "native", 2849, 13)
	sRealpathNative        = methodSite(mFS, "", "native", 2850, 18)
	sRealpathNativePath    = methodSite(mFS, "", "native", 2851, 5)

	sMkdtempSyncOptions = site(mFS, "mkdtempSync", 3047, 13)
	sMkdtempSyncPrefix  = site(mFS, "mkdtempSync", 3049, 12)
	sMkdtempSyncWarn    = site(mFS, "mkdtempSync", 3050, 3)
	sMkdtempSync        = site(mFS, "mkdtempSync", 3051, 18)

	sCopyFileSync     = site(mFS, "copyFileSync", 3087, 11)
	sCopyFileSyncSrc  = site(mFS, "copyFileSync", 3088, 5)
	sCopyFileSyncDest = site(mFS, "copyFileSync", 3089, 5)
)

// promisesFrames are the frames fs.promises' async functions run in up to their first await.
var promisesFrames = map[string]fsite{
	"access": sPAccessPath, "copyFile": sPCopyFileSrc, "open": sPOpenPath, "rename": sPRenameOld,
	"rm": sPRmPath, "rmdir": sPRmdirPath, "mkdir": sPMkdirPath, "readdir": sPReaddirOptions,
	"readlink": sPReadlinkOptions, "symlink": sPSymlinkType, "lstat": sPLstatPath, "stat": sPStatPath,
	"statfs": sPStatfsBigint, "link": sPLinkExisting, "unlink": sPUnlinkPath, "chmod": sPChmodPath,
	"lchmod": sPLchmodMissing, "lchown": sPLchownPath, "chown": sPChownPath, "utimes": sPUtimesPath,
	"lutimes": sPLutimesPath, "realpath": sPRealpathOptions, "mkdtemp": sPMkdtempOptions,
	"truncate": sPTruncateOpen, "writeFile": sPWriteFileOptions, "appendFile": sPAppendFileOptions,
	"readFile": sPReadFileOptions, "cp": sPCpOptions,
}

// The calls and awaits of fs.promises' async functions: an await's site is its frame's in an async
// trace.
var (
	sPAccess     = site(mPromises, "access", 601, 10)
	sPAccessMode = site(mPromises, "access", 602, 13)
	sPAccessPath = site(mPromises, "access", 602, 20)

	sPCopyFile     = site(mPromises, "copyFile", 616, 10)
	sPCopyFileMode = site(mPromises, "copyFile", 617, 13)
	sPCopyFileSrc  = site(mPromises, "copyFile", 618, 7)
	sPCopyFileDest = site(mPromises, "copyFile", 619, 7)

	sPOpenPath  = site(mPromises, "open", 631, 10)
	sPOpenFlags = site(mPromises, "open", 632, 23)
	sPOpenMode  = site(mPromises, "open", 633, 10)
	sPOpen      = site(mPromises, "open", 634, 25)

	sPRenameOld = site(mPromises, "rename", 777, 13)
	sPRenameNew = site(mPromises, "rename", 778, 13)
	sPRename    = site(mPromises, "rename", 779, 10)

	sPRmPath    = site(mPromises, "rm", 802, 10)
	sPRmOptions = site(mPromises, "rm", 803, 19)

	sPRmdirPath    = site(mPromises, "rmdir", 808, 10)
	sPRmdirOptions = site(mPromises, "rmdir", 809, 13)
	sPRmdirWarn    = site(mPromises, "rmdir", 812, 5)
	sPRmdirStat    = site(mPromises, "rmdir", 813, 19)
	sPRmdir        = site(mPromises, "rmdir", 819, 10)

	sPMkdirRecursiveOpt = site(mPromises, "mkdir", 847, 5)
	sPMkdirModeOpt      = site(mPromises, "mkdir", 848, 5)
	sPMkdirPath         = site(mPromises, "mkdir", 850, 10)
	sPMkdirRecursive    = site(mPromises, "mkdir", 851, 3)
	sPMkdir             = site(mPromises, "mkdir", 853, 10)
	sPMkdirMode         = site(mPromises, "mkdir", 856, 7)

	sPReaddirTree         = site(mPromises, "readdirRecursive", 870, 7)
	sPReaddirTreeSubTypes = site(mPromises, "readdirRecursive", 894, 13)
	sPReaddirTreeSub      = site(mPromises, "readdirRecursive", 921, 13)
	sPReaddirOptions      = site(mPromises, "readdir", 941, 13)
	sPReaddirCopy         = site(mPromises, "readdir", 944, 13)
	sPReaddirPath         = site(mPromises, "readdir", 946, 10)
	sPReaddir             = site(mPromises, "readdir", 950, 18)

	sPReadlinkOptions = site(mPromises, "readlink", 966, 13)
	sPReadlinkPath    = site(mPromises, "readlink", 967, 10)
	sPReadlink        = site(mPromises, "readlink", 968, 10)

	sPSymlinkType   = site(mPromises, "symlink", 976, 3)
	sPSymlinkTarget = site(mPromises, "symlink", 999, 12)
	sPSymlinkPath   = site(mPromises, "symlink", 1000, 10)
	sPSymlink       = site(mPromises, "symlink", 1001, 10)

	sPLstat        = site(mPromises, "lstat", 1023, 18)
	sPLstatPath    = site(mPromises, "lstat", 1024, 19)
	sPLstatBigint  = site(mPromises, "lstat", 1024, 51)
	sPStat         = site(mPromises, "stat", 1032, 18)
	sPStatPath     = site(mPromises, "stat", 1033, 18)
	sPStatBigint   = site(mPromises, "stat", 1033, 50)
	sPStatfs       = site(mPromises, "statfs", 1041, 18)
	sPStatfsBigint = site(mPromises, "statfs", 1042, 34)

	sPLinkExisting = site(mPromises, "link", 1050, 18)
	sPLinkNew      = site(mPromises, "link", 1051, 13)
	sPLink         = site(mPromises, "link", 1052, 10)
	sPUnlink       = site(mPromises, "unlink", 1060, 10)
	sPUnlinkPath   = site(mPromises, "unlink", 1061, 20)

	sPChmodPath     = site(mPromises, "chmod", 1077, 10)
	sPChmodMode     = site(mPromises, "chmod", 1078, 10)
	sPChmod         = site(mPromises, "chmod", 1079, 10)
	sPLchmodMissing = site(mPromises, "lchmod", 1088, 11)

	sPLchownPath = site(mPromises, "lchown", 1095, 10)
	sPLchownUid  = site(mPromises, "lchown", 1096, 3)
	sPLchownGid  = site(mPromises, "lchown", 1097, 3)
	sPLchown     = site(mPromises, "lchown", 1098, 10)
	sPChownPath  = site(mPromises, "chown", 1116, 10)
	sPChownUid   = site(mPromises, "chown", 1117, 3)
	sPChownGid   = site(mPromises, "chown", 1118, 3)
	sPChown      = site(mPromises, "chown", 1119, 10)

	sPUtimesPath   = site(mPromises, "utimes", 1127, 10)
	sPUtimes       = site(mPromises, "utimes", 1128, 10)
	sPUtimesAtime  = site(mPromises, "utimes", 1131, 7)
	sPUtimesMtime  = site(mPromises, "utimes", 1132, 7)
	sPLutimes      = site(mPromises, "lutimes", 1151, 10)
	sPLutimesPath  = site(mPromises, "lutimes", 1153, 7)
	sPLutimesAtime = site(mPromises, "lutimes", 1154, 7)
	sPLutimesMtime = site(mPromises, "lutimes", 1155, 7)

	sPLchmodOpen = site(mPromises, "lchmod", 1090, 20)
	sPLchmod     = site(mPromises, "lchmod", 1090, 14)
	sPLchmodBody = site(mPromises, "lchmod", 1091, 24)

	sPTruncateOpen = site(mPromises, "truncate", 787, 20)
	sPTruncate     = site(mPromises, "truncate", 787, 14)
	sPTruncateBody = site(mPromises, "truncate", 788, 24)

	sPWriteFileOptions  = site(mPromises, "writeFile", 1186, 13)
	sPWriteFileFlush    = site(mPromises, "writeFile", 1195, 3)
	sPWriteFileIterable = site(mPromises, "writeFile", 1197, 36)
	sPWriteFileData     = site(mPromises, "writeFile", 1198, 5)
	sPWriteFileFrom     = site(mPromises, "writeFile", 1199, 19)
	sPWriteFileSignal   = site(mPromises, "writeFile", 1202, 3)
	sPWriteFileHandle   = site(mPromises, "writeFile", 1204, 12)
	sPWriteFileAborted  = site(mPromises, "writeFile", 1206, 3)
	sPWriteFileOpen     = site(mPromises, "writeFile", 1208, 20)
	sPWriteFile         = site(mPromises, "writeFile", 1208, 14)
	sPWriteFileBody     = site(mPromises, "writeFile", 1209, 17)
	sPAppendFileOptions = site(mPromises, "appendFile", 1223, 13)
	sPAppendFileCopy    = site(mPromises, "appendFile", 1224, 13)
	sPAppendFileWrite   = site(mPromises, "appendFile", 1226, 10)
	sPReadFileOptions   = site(mPromises, "readFile", 1230, 13)
	sPReadFileHandle    = site(mPromises, "readFile", 1234, 12)
	sPReadFileAborted   = site(mPromises, "readFile", 1236, 3)
	sPReadFileOpen      = site(mPromises, "readFile", 1238, 20)
	sPReadFile          = site(mPromises, "readFile", 1238, 14)
	sPReadFileBody      = site(mPromises, "readFile", 1239, 24)

	sPCheckAborted = site(mPromises, "checkAborted", 469, 11)

	sPWFHAborted      = site(mPromises, "writeFileHandle", 473, 3)
	sPWFHIterable     = site(mPromises, "writeFileHandle", 474, 7)
	sPWFHNext         = site(mPromises, "writeFileHandle", 475, 29)
	sPWFHChunkAborted = site(mPromises, "writeFileHandle", 476, 7)
	sPWFHFrom         = site(mPromises, "writeFileHandle", 478, 47)
	sPWFHChunkWrote   = site(mPromises, "writeFileHandle", 482, 34)
	sPWFHChunkWrite   = site(mPromises, "writeFileHandle", 482, 40)
	sPWFHWroteAborted = site(mPromises, "writeFileHandle", 485, 9)
	sPWFHViewAborted  = site(mPromises, "writeFileHandle", 494, 5)
	sPWFHViewWrote    = site(mPromises, "writeFileHandle", 496, 7)
	sPWFHViewWrite    = site(mPromises, "writeFileHandle", 496, 13)

	sPRFHSignal      = site(mPromises, "readFileHandle", 508, 27)
	sPRFHEncoding    = site(mPromises, "readFileHandle", 509, 29)
	sPRFHDecoder     = site(mPromises, "readFileHandle", 510, 31)
	sPRFHAborted     = site(mPromises, "readFileHandle", 512, 3)
	sPRFHStat        = site(mPromises, "readFileHandle", 514, 22)
	sPRFHStatAborted = site(mPromises, "readFileHandle", 520, 3)
	sPRFHTooLarge    = site(mPromises, "readFileHandle", 533, 11)
	sPRFHAlloc       = site(mPromises, "readFileHandle", 537, 23)
	sPRFHNextAborted = site(mPromises, "readFileHandle", 544, 5)
	sPRFHRead        = site(mPromises, "readFileHandle", 550, 24)
	sPRFHLast        = site(mPromises, "readFileHandle", 565, 25)
	sPRFHConcat      = site(mPromises, "readFileHandle", 571, 25)
	sPRFHToString    = site(mPromises, "readFileHandle", 577, 23)
	sPRFHEnd         = site(mPromises, "readFileHandle", 579, 25)
	sPRFHPart        = site(mPromises, "readFileHandle", 583, 14)
	sPRFHDecode      = site(mPromises, "readFileHandle", 586, 25)
	sPRFHChunkAlloc  = site(mPromises, "readFileHandle", 593, 23)

	sPFsCallRefs   = site(mPromises, "fsCall", 448, 16)
	sPFsCallAssert = site(mPromises, "fsCall", 448, 3)
	sPFsCallClosed = site(mPromises, "fsCall", 453, 17)
	sPFsCallRef    = site(mPromises, "fsCall", 460, 5)
	sPFsCallBody   = site(mPromises, "fsCall", 461, 18)
	sPFsCall       = site(mPromises, "fsCall", 461, 12)
	sPFsCallUnref  = site(mPromises, "fsCall", 463, 5)

	// FileHandle's methods, each the fsCall of node's function of a handle
	sFhAppendFile = site(mPromises, "appendFile", 181, 12)
	sFhChmod      = site(mPromises, "chmod", 185, 12)
	sFhChown      = site(mPromises, "chown", 189, 12)
	sFhDatasync   = site(mPromises, "datasync", 193, 12)
	sFhSync       = site(mPromises, "sync", 197, 12)
	sFhRead       = site(mPromises, "read", 201, 12)
	sFhReadv      = site(mPromises, "readv", 205, 12)
	sFhReadFile   = site(mPromises, "readFile", 209, 12)
	sFhStat       = site(mPromises, "stat", 220, 12)
	sFhTruncate   = site(mPromises, "truncate", 224, 12)
	sFhUtimes     = site(mPromises, "utimes", 228, 12)
	sFhWrite      = site(mPromises, "write", 232, 12)
	sFhWritev     = site(mPromises, "writev", 236, 12)
	sFhWriteFile  = site(mPromises, "writeFile", 240, 12)

	sPReadOptions  = site(mPromises, "read", 646, 7)
	sPReadParams   = site(mPromises, "read", 649, 7)
	sPReadBuffer   = site(mPromises, "read", 655, 5)
	sPReadOffsets  = site(mPromises, "read", 661, 7)
	sPReadOffset   = site(mPromises, "read", 670, 5)
	sPReadEmpty    = site(mPromises, "read", 679, 11)
	sPReadLength   = site(mPromises, "read", 683, 3)
	sPReadPosition = site(mPromises, "read", 688, 5)
	sPRead         = site(mPromises, "read", 691, 22)
	sPReadvBuffers = site(mPromises, "readv", 701, 3)
	sPReadv        = site(mPromises, "readv", 706, 22)

	sPWriteEmpty    = site(mPromises, "write", 715, 15)
	sPWriteParams   = site(mPromises, "write", 722, 7)
	sPWriteOffset   = site(mPromises, "write", 731, 7)
	sPWriteLength   = site(mPromises, "write", 737, 5)
	sPWriteView     = site(mPromises, "write", 739, 8)
	sPWriteString   = site(mPromises, "write", 748, 3)
	sPWriteEncoding = site(mPromises, "write", 749, 3)
	sPWriteStr      = site(mPromises, "write", 750, 25)
	sPWritevBuffers = site(mPromises, "writev", 759, 3)
	sPWritev        = site(mPromises, "writev", 768, 25)
	sPFtruncateLen  = site(mPromises, "ftruncate", 792, 3)
	sPFtruncate     = site(mPromises, "ftruncate", 794, 10)
	sPFdatasync     = site(mPromises, "fdatasync", 827, 10)
	sPFsync         = site(mPromises, "fsync", 835, 10)
	sPFstat         = site(mPromises, "fstat", 1014, 18)
	sPFstatBigint   = site(mPromises, "fstat", 1015, 38)
	sPFchmodMode    = site(mPromises, "fchmod", 1068, 10)
	sPFchmod        = site(mPromises, "fchmod", 1069, 10)
	sPFchownUid     = site(mPromises, "fchown", 1106, 3)
	sPFchownGid     = site(mPromises, "fchown", 1107, 3)
	sPFchown        = site(mPromises, "fchown", 1108, 10)
	sPFutimesAtime  = site(mPromises, "futimes", 1141, 11)
	sPFutimesMtime  = site(mPromises, "futimes", 1142, 11)
	sPFutimes       = site(mPromises, "futimes", 1143, 10)

	sPRealpathOptions = site(mPromises, "realpath", 1164, 13)
	sPRealpath        = site(mPromises, "realpath", 1165, 10)
	sPRealpathPath    = site(mPromises, "realpath", 1166, 22)
	sPMkdtempOptions  = site(mPromises, "mkdtemp", 1173, 13)
	sPMkdtempPath     = site(mPromises, "mkdtemp", 1175, 12)
	sPMkdtempWarn     = site(mPromises, "mkdtemp", 1176, 3)
	sPMkdtemp         = site(mPromises, "mkdtemp", 1178, 10)
)

// The frames a callback runs under once its operation is done (frames.go cbFrames). The arrow
// functions node's binding calls as an FSReqCallback's oncomplete have no name of their own; the
// arrows they call, none at all.
var (
	sOncomplete          = methodSite(mFS, "", "oncomplete", 189, 23)
	sMadeCallback        = site(mFS, "", 189, 23)
	sStatsOncompleteErr  = methodSite(mFS, "", "oncomplete", 199, 21)
	sStatsOncomplete     = methodSite(mFS, "", "oncomplete", 200, 5)
	sStatfsOncompleteErr = methodSite(mFS, "", "oncomplete", 1674, 14)
	sStatfsOncomplete    = methodSite(mFS, "", "oncomplete", 1677, 5)

	sReadWrapper   = methodSite(mFS, "wrapper", "oncomplete", 673, 5)
	sReadvWrapper  = methodSite(mFS, "wrapper", "oncomplete", 760, 5)
	sWriteWrapper  = methodSite(mFS, "wrapper", "oncomplete", 816, 5)
	sWritevWrapper = methodSite(mFS, "wrapper", "oncomplete", 944, 5)
	sReadTickCall  = site(mFS, "tick", 654, 7)

	sSuppressedCallback = site(mFS, "suppressedCallback", 258, 5)

	sReadFileUserFd             = site(mFS, "tick", 377, 7)
	sReadFileAfterOpenFstat     = site(mFS, "readFileAfterOpen", 309, 11)
	sReadFileAfterOpen          = methodSite(mFS, "readFileAfterOpen", "oncomplete", 300, 13)
	sReadFileTooLarge           = methodSite(mFS, "readFileAfterStat", "oncomplete", 324, 11)
	sReadFileAfterStat          = methodSite(mFS, "readFileAfterStat", "oncomplete", 339, 11)
	sReadFileContextAbort       = site(mContext, "read", 92, 9)
	sReadFileAfterCloseErr      = methodSite(mContext, "readFileAfterClose", "oncomplete", 52, 12)
	sReadFileAfterCloseEncode   = methodSite(mContext, "readFileAfterClose", "oncomplete", 63, 23)
	sReadFileAfterCloseCaught   = methodSite(mContext, "readFileAfterClose", "oncomplete", 65, 12)
	sReadFileAfterClose         = methodSite(mContext, "readFileAfterClose", "oncomplete", 68, 3)
	sReadFileAfterCloseFdConcat = site(mContext, "readFileAfterClose", 56, 23)
	sReadFileAfterCloseFdEncode = site(mContext, "readFileAfterClose", 63, 23)
	sReadFileAfterCloseFdCaught = site(mContext, "readFileAfterClose", 65, 12)
	sReadFileAfterCloseFd       = site(mContext, "readFileAfterClose", 68, 3)
	sReadFileTick               = site(mContext, "tick", 115, 9)

	sTruncateOpened = site(mFS, "", 1051, 20)
	sTruncateClosed = site(mFS, "", 1055, 9)

	sRmOptionsFailed     = site(mUtils, "", 830, 14)
	sRmOptionsIsDir      = site(mUtils, "", 846, 14)
	sRmChecked           = site(mFS, "", 1227, 14)
	sRmdirChecked        = site(mFS, "", 1165, 18)
	sRimrafCB            = site(mRimraf, "CB", 51, 5)
	sRimrafGone          = site(mRimraf, "", 62, 16)
	sRimrafUnlinkGone    = site(mRimraf, "", 74, 18)
	sRimrafUnlinked      = site(mRimraf, "", 82, 14)
	sRimrafWinChmod      = site(mRimraf, "", 91, 14)
	sRimrafWinStat       = site(mRimraf, "", 95, 16)
	sRimrafNotDir        = site(mRimraf, "", 112, 16)
	sRimrafRemovedDir    = site(mRimraf, "", 115, 5)
	sRimrafScandirFailed = site(mRimraf, "", 125, 14)
	sRimrafChildFailed   = site(mRimraf, "", 145, 18)

	sReaddirTreeErr  = methodSite(mFS, "", "oncomplete", 1399, 9)
	sReaddirTree     = methodSite(mFS, "", "oncomplete", 1417, 9)
	sReaddirTypesErr = methodSite(mFS, "", "oncomplete", 1546, 9)
	sReaddirTypes    = methodSite(mFS, "", "oncomplete", 1549, 7)
	sGetDirents      = site(mUtils, "getDirents", 291, 7)
	sOnce            = site(mUtil, "", 545, 20)

	sWriteAllWriteFailed = site(mFS, "", 2303, 9)
	sWriteAllWriteClosed = site(mFS, "", 2306, 11)
	sWriteAllWritten     = site(mFS, "", 2312, 11)
	sWriteAllSyncFailed  = site(mFS, "", 2320, 15)
	sWriteAllSyncClosed  = site(mFS, "", 2323, 17)
	sWriteAllSynced      = site(mFS, "", 2327, 13)
	sWriteAllAbortClosed = site(mFS, "", 2294, 9)
	sWriteFileOpenFailed = site(mFS, "", 2386, 7)
	sWriteFileOpened     = site(mFS, "", 2390, 7)

	sRealpathLoop            = site(mFS, "LOOP", 2913, 14)
	sRealpathLoopFifo        = site(mFS, "LOOP", 2934, 16)
	sRealpathRootFailed      = site(mFS, "", 2900, 23)
	sRealpathRootChecked     = site(mFS, "", 2902, 7)
	sRealpathGotStat         = site(mFS, "gotStat", 2943, 21)
	sRealpathStatFailed      = site(mFS, "", 2964, 23)
	sRealpathReadlinked      = site(mFS, "", 2968, 9)
	sRealpathGotTarget       = site(mFS, "gotTarget", 2974, 21)
	sRealpathLinkRootFailed  = site(mFS, "", 2988, 25)
	sRealpathLinkRootChecked = site(mFS, "", 2990, 9)

	sOpendirCallbackErr = methodSite(mDir, "opendirCallback", "oncomplete", 295, 7)
	sOpendirCallbackOk  = methodSite(mDir, "opendirCallback", "oncomplete", 297, 7)
	sOpendirCallbackDir = methodSite(mDir, "opendirCallback", "oncomplete", 297, 22)
	sOpendirSyncDir     = site(mDir, "opendirSync", 317, 10)
)

// The Dir class of node:internal/fs/dir. A private method has no type in its frame ("#readImpl");
// req.oncomplete is the arrow #readImpl sets as its request's oncomplete.
var (
	sDirMissingHandle       = constructSite(mDir, "Dir", 48, 31)
	sDirOptions             = constructSite(mDir, "Dir", 53, 10)
	sDirBufferSize          = constructSite(mDir, "Dir", 58, 5)
	sDirRead                = site(mDir, "read", 71, 26)
	sDirReadImplClosed      = site(mDir, "#readImpl", 76, 13)
	sDirReadImplPromise     = site(mDir, "#readImpl", 80, 35)
	sDirReadImplCallback    = site(mDir, "#readImpl", 83, 5)
	sDirReadImplRecurse     = site(mDir, "#readImpl", 97, 16)
	sDirReadImplBuffered    = site(mDir, "#readImpl", 103, 11)
	sDirReadImplFailed      = site(mDir, "#readImpl", 106, 16)
	sDirReadImplRead        = site(mDir, "#readImpl", 135, 18)
	sDirQueuedRead          = site(mDir, "", 87, 23)
	sDirDrainOp             = site(mDir, "", 115, 33)
	sDirReadDone            = site(mDir, "req.oncomplete", 119, 16)
	sDirReadResult          = site(mDir, "req.oncomplete", 123, 14)
	sDirReadRecurse         = site(mDir, "req.oncomplete", 126, 16)
	sDirReadEntry           = site(mDir, "req.oncomplete", 128, 9)
	sDirReadFailed          = site(mDir, "req.oncomplete", 130, 9)
	sDirRecurseOpen         = site(mDir, "readSyncRecursive", 157, 31)
	sDirRecurseRead         = site(mDir, "readSyncRecursive", 173, 29)
	sDirRecurseResult       = site(mDir, "readSyncRecursive", 177, 12)
	sDirRecurseClose        = site(mDir, "readSyncRecursive", 180, 12)
	sDirReadSyncClosed      = site(mDir, "readSync", 185, 13)
	sDirReadSyncConcurrent  = site(mDir, "readSync", 189, 13)
	sDirReadSyncRecurse     = site(mDir, "readSync", 195, 14)
	sDirReadSyncRead        = site(mDir, "readSync", 200, 33)
	sDirReadSyncResult      = site(mDir, "readSync", 209, 10)
	sDirReadSyncRecurseNew  = site(mDir, "readSync", 213, 12)
	sDirCloseClosedPromise  = site(mDir, "close", 222, 30)
	sDirClosePromisified    = site(mDir, "close", 224, 36)
	sDirCloseCallback       = site(mDir, "close", 228, 5)
	sDirCloseClosed         = site(mDir, "close", 231, 34)
	sDirCloseHandle         = site(mDir, "close", 245, 18)
	sDirQueuedClose         = site(mDir, "", 237, 14)
	sDirCloseSyncClosed     = site(mDir, "closeSync", 250, 13)
	sDirCloseSyncConcurrent = site(mDir, "closeSync", 254, 13)
	sDirCloseSyncHandle     = site(mDir, "closeSync", 258, 18)

	// promisify's function and the executor of its promise, which calls the original
	sPromisifyFn   = site(mUtil, "fn", 442, 12)
	sPromisifyCall = site(mUtil, "", 456, 21)
)
