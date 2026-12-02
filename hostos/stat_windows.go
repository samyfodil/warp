package hostos

import (
	"io/fs"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows' stat, as CPython 3.12.3 makes it (posixmodule.c's win32_xstat_impl, fileutils.c's
// _Py_fstat_noraise): the file's handle information (or what its directory says of it, where it
// cannot be opened) as a POSIX stat with the file's attributes and reparse tag beside it.

const (
	fileAttributeReadonly     = 0x1
	fileAttributeDirectory    = 0x10
	fileAttributeNormal       = 0x80
	fileAttributeReparsePoint = 0x400
	ioReparseTagSymlink       = 0xA000000C

	sIFMT  = 0o170000
	sIFIFO = 0o010000
	sIFCHR = 0o020000
	sIFDIR = 0o040000
	sIFBLK = 0o060000
	sIFREG = 0o100000
	sIFLNK = 0o120000

	fileStatBasicByNameInfo = 3

	errorInvalidFunction  = syscall.Errno(1)
	errorFileNotFound     = syscall.Errno(2)
	errorPathNotFound     = syscall.Errno(3)
	errorAccessDenied     = syscall.Errno(5)
	errorInvalidHandle    = syscall.Errno(6)
	errorNotReady         = syscall.Errno(21)
	errorSharingViolation = syscall.Errno(32)
	errorNotSupported     = syscall.Errno(50)
	errorBadNetName       = syscall.Errno(67)
	errorInvalidParameter = syscall.Errno(87)
	errorCantAccessFile   = syscall.Errno(1920)
)

// The device types of winioctl.h FILE_STAT_BASIC_INFORMATION.DeviceType tells apart.
const (
	fileDeviceCDROM             = 0x02
	fileDeviceCDROMFileSystem   = 0x03
	fileDeviceController        = 0x04
	fileDeviceDatalink          = 0x05
	fileDeviceDFS               = 0x06
	fileDeviceDisk              = 0x07
	fileDeviceDiskFileSystem    = 0x08
	fileDeviceKeyboard          = 0x0b
	fileDeviceMouse             = 0x0f
	fileDeviceNamedPipe         = 0x11
	fileDeviceNetworkFileSystem = 0x14
	fileDeviceNull              = 0x15
	fileDeviceParallelPort      = 0x16
	fileDevicePrinter           = 0x18
	fileDeviceSerialPort        = 0x1b
	fileDeviceScreen            = 0x1c
	fileDeviceSound             = 0x1d
	fileDeviceVirtualDisk       = 0x24
	fileDeviceModem             = 0x2b
	fileDeviceConsole           = 0x50
)

type fileBasicInfo struct {
	CreationTime, LastAccessTime, LastWriteTime, ChangeTime int64
	FileAttributes                                          uint32
	_                                                       uint32
}

type fileIDInfo struct {
	VolumeSerialNumber uint64
	FileID             [16]byte
}

type fileAttributeTagInfo struct {
	FileAttributes, ReparseTag uint32
}

type fileStatBasicInformation struct {
	FileID                                                  int64
	CreationTime, LastAccessTime, LastWriteTime, ChangeTime int64
	AllocationSize, EndOfFile                               int64
	FileAttributes, ReparseTag, NumberOfLinks, DeviceType   uint32
	DeviceCharacteristics, Reserved                         uint32
	VolumeSerialNumber                                      int64
	FileID128                                               [16]byte
}

var (
	procGetFileInformationByName = windows.NewLazySystemDLL("api-ms-win-core-file-l2-1-4.dll").NewProc("GetFileInformationByName")
	procGetFileType              = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetFileType")
)

// winStat is _Py_stat_struct: a stat with Windows' additions, and the size and the modification
// time a FileInfo carries apart.
type winStat struct {
	sys   StatSys
	size  int64
	mtime time.Time
}

// statInfo is the FileInfo of a winStat.
type statInfo struct {
	name string
	st   winStat
}

func (s *statInfo) Name() string       { return s.name }
func (s *statInfo) Size() int64        { return s.st.size }
func (s *statInfo) ModTime() time.Time { return s.st.mtime }
func (s *statInfo) IsDir() bool        { return s.st.sys.Mode&sIFMT == sIFDIR }
func (s *statInfo) Sys() any           { return s.st.sys }

func (s *statInfo) Mode() fs.FileMode {
	m := fs.FileMode(s.st.sys.Mode & 0o777)
	switch s.st.sys.Mode & sIFMT {
	case sIFREG:
	case sIFDIR:
		m |= fs.ModeDir
	case sIFLNK:
		m |= fs.ModeSymlink
	case sIFCHR:
		m |= fs.ModeDevice | fs.ModeCharDevice
	case sIFBLK:
		m |= fs.ModeDevice
	case sIFIFO:
		m |= fs.ModeNamedPipe
	default:
		m |= fs.ModeIrregular
	}
	return m
}

func stat(name string) (fs.FileInfo, error)  { return xstat("stat", name, true) }
func lstat(name string) (fs.FileInfo, error) { return xstat("lstat", name, false) }

func xstat(op, name string, traverse bool) (fs.FileInfo, error) {
	path, err := syscall.UTF16FromString(name)
	if err != nil {
		return nil, &fs.PathError{Op: op, Path: name, Err: err}
	}
	var st winStat
	if err := xstatImpl(path, &st, traverse); err != nil {
		return nil, &fs.PathError{Op: op, Path: name, Err: err}
	}
	return &statInfo{name: filepath.Base(name), st: st}, nil
}

// xstatImpl is win32_xstat_impl: GetFileInformationByName where the system has it and the file is
// no reparse point to follow, else the handle's information.
func xstatImpl(path []uint16, st *winStat, traverse bool) error {
	var info fileStatBasicInformation
	if procGetFileInformationByName.Find() == nil {
		ok, _, e := procGetFileInformationByName.Call(uintptr(unsafe.Pointer(&path[0])), fileStatBasicByNameInfo,
			uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info))
		if ok != 0 {
			if info.FileAttributes&fileAttributeReparsePoint == 0 || !traverse && nameSurrogate(info.ReparseTag) {
				basicInfoToStat(&info, st)
				updateModeFromPath(path, info.FileAttributes, st)
				return nil
			}
		} else {
			switch e {
			case errorFileNotFound, errorPathNotFound, errorNotReady, errorBadNetName:
				return e
			}
		}
	}
	return xstatSlow(path, st, traverse)
}

func nameSurrogate(tag uint32) bool { return tag&0x20000000 != 0 }

// xstatSlow is win32_xstat_slow_impl.
func xstatSlow(path []uint16, st *winStat, traverse bool) error {
	var fileInfo windows.ByHandleFileInformation
	var basic fileBasicInfo
	var pBasic *fileBasicInfo
	var id fileIDInfo
	var pID *fileIDInfo
	var tag fileAttributeTagInfo
	unhandledTag := false
	flags := uint32(windows.FILE_FLAG_BACKUP_SEMANTICS)
	if !traverse {
		flags |= windows.FILE_FLAG_OPEN_REPARSE_POINT
	}
	p := &path[0]
	h, err := windows.CreateFile(p, windows.FILE_READ_ATTRIBUTES, 0, nil, windows.OPEN_EXISTING, flags, 0)
	if err != nil {
		e := lastError(err)
		switch e {
		case errorAccessDenied, errorSharingViolation:
			ok, derr := attributesFromDir(path, &fileInfo, &tag.ReparseTag)
			if !ok {
				switch derr {
				case errorFileNotFound, errorPathNotFound, errorNotReady, errorBadNetName:
					return derr
				}
				return e
			}
			if fileInfo.FileAttributes&fileAttributeReparsePoint != 0 && (traverse || !nameSurrogate(tag.ReparseTag)) {
				return e
			}
		case errorInvalidParameter:
			h, err = windows.CreateFile(p, windows.FILE_READ_ATTRIBUTES|windows.GENERIC_READ,
				windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, flags, 0)
			if err != nil {
				return e
			}
		case errorCantAccessFile:
			if traverse {
				traverse, unhandledTag = false, true
				h, err = windows.CreateFile(p, windows.FILE_READ_ATTRIBUTES, 0, nil, windows.OPEN_EXISTING,
					flags|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
			}
			if err != nil {
				return e
			}
		default:
			return e
		}
	}
	if err == nil {
		got, err := handleStat(h, path, traverse, unhandledTag, st, &fileInfo, &basic, &id, &tag)
		if cerr := windows.CloseHandle(h); err == nil && got != gotLink && cerr != nil {
			err = cerr
		}
		switch {
		case err != nil:
			return err
		case got == gotLink:
			return xstatSlow(path, st, true)
		case got == gotDevice:
			return nil
		}
		pBasic = &basic
		if got == gotFileAndID {
			pID = &id
		}
	}
	attributeDataToStat(&fileInfo, tag.ReparseTag, pBasic, pID, st)
	updateModeFromPath(path, fileInfo.FileAttributes, st)
	return nil
}

// What handleStat got from an open file.
const (
	// gotDevice: the file is a device, whose stat is made.
	gotDevice = iota
	// gotLink: the file is a reparse point that is no link, which is to be followed.
	gotLink
	// gotFile: the file's information and basic information; gotFileAndID, its id information too.
	gotFile
	gotFileAndID
)

// handleStat is win32_xstat_slow_impl's work on an open file.
func handleStat(h windows.Handle, path []uint16, traverse, unhandledTag bool, st *winStat, fileInfo *windows.ByHandleFileInformation,
	basic *fileBasicInfo, id *fileIDInfo, tag *fileAttributeTagInfo) (int, error) {
	fileType, typeErr := getFileType(h)
	if fileType != windows.FILE_TYPE_DISK {
		if fileType == windows.FILE_TYPE_UNKNOWN && typeErr != 0 {
			return gotDevice, typeErr
		}
		*st = winStat{}
		attrs, aerr := windows.GetFileAttributes(&path[0])
		switch {
		case aerr == nil && attrs&fileAttributeDirectory != 0:
			st.sys.Mode = sIFDIR
		case fileType == windows.FILE_TYPE_CHAR:
			st.sys.Mode = sIFCHR
		case fileType == windows.FILE_TYPE_PIPE:
			st.sys.Mode = sIFIFO
		}
		return gotDevice, nil
	}
	if !traverse {
		if err := windows.GetFileInformationByHandleEx(h, windows.FileAttributeTagInfo, (*byte)(unsafe.Pointer(tag)), uint32(unsafe.Sizeof(*tag))); err != nil {
			switch lastError(err) {
			case errorInvalidParameter, errorInvalidFunction, errorNotSupported:
				*tag = fileAttributeTagInfo{FileAttributes: fileAttributeNormal}
			default:
				return gotDevice, lastError(err)
			}
		} else if tag.FileAttributes&fileAttributeReparsePoint != 0 {
			if nameSurrogate(tag.ReparseTag) {
				if unhandledTag {
					return gotDevice, errorCantAccessFile
				}
			} else if !unhandledTag {
				return gotLink, nil
			}
		}
	}
	err := windows.GetFileInformationByHandle(h, fileInfo)
	if err == nil {
		err = windows.GetFileInformationByHandleEx(h, windows.FileBasicInfo, (*byte)(unsafe.Pointer(basic)), uint32(unsafe.Sizeof(*basic)))
	}
	if err != nil {
		switch lastError(err) {
		case errorInvalidParameter, errorInvalidFunction, errorNotSupported:
			// A volume or a physical disk: a block device.
			*st = winStat{}
			st.sys.Mode = sIFBLK
			return gotDevice, nil
		}
		return gotDevice, lastError(err)
	}
	if windows.GetFileInformationByHandleEx(h, windows.FileIdInfo, (*byte)(unsafe.Pointer(id)), uint32(unsafe.Sizeof(*id))) != nil {
		return gotFile, nil
	}
	return gotFileAndID, nil
}

// getFileType is GetFileType with the error it leaves, 0 for a file of no known type.
func getFileType(h windows.Handle) (uint32, syscall.Errno) {
	t, _, e := procGetFileType.Call(uintptr(h))
	return uint32(t), lastError(e)
}

func lastError(err error) syscall.Errno {
	e, _ := err.(syscall.Errno)
	return e
}

// attributesFromDir is attributes_from_dir: what the file's directory says of it (FindFirstFileW),
// trailing separators aside.
func attributesFromDir(path []uint16, info *windows.ByHandleFileInformation, tag *uint32) (bool, syscall.Errno) {
	name := path[:len(path)-1]
	if n := len(name); n > 0 && (name[n-1] == '\\' || name[n-1] == '/') {
		for n--; n > 0 && (name[n] == '\\' || name[n] == '/'); n-- {
		}
		if n == 0 || n == 1 && name[1] == ':' {
			return false, 0
		}
		name = name[:n+1]
	}
	name = append(append([]uint16(nil), name...), 0)
	var data windows.Win32finddata
	h, err := windows.FindFirstFile(&name[0], &data)
	if err != nil {
		return false, lastError(err)
	}
	windows.FindClose(h)
	*info = windows.ByHandleFileInformation{FileAttributes: data.FileAttributes, CreationTime: data.CreationTime,
		LastAccessTime: data.LastAccessTime, LastWriteTime: data.LastWriteTime, FileSizeHigh: data.FileSizeHigh,
		FileSizeLow: data.FileSizeLow}
	*tag = 0
	if data.FileAttributes&fileAttributeReparsePoint != 0 {
		*tag = data.Reserved0
	}
	return true, 0
}

// attributesToMode is attributes_to_mode.
func attributesToMode(attr uint32) uint32 {
	m := uint32(sIFREG)
	if attr&fileAttributeDirectory != 0 {
		m = sIFDIR | 0o111
	}
	if attr&fileAttributeReadonly != 0 {
		return m | 0o444
	}
	return m | 0o666
}

// fileTime is a FILETIME or a LARGE_INTEGER time, 100-nanosecond intervals since 1601, as Unix
// seconds and nanoseconds the way C's division truncates them.
func fileTime(t int64) time.Time {
	const secsBetweenEpochs = 11644473600
	return time.Unix(t/10000000-secsBetweenEpochs, t%10000000*100)
}

func filetime(ft windows.Filetime) time.Time {
	return fileTime(int64(ft.HighDateTime)<<32 | int64(ft.LowDateTime))
}

// attributeDataToStat is _Py_attribute_data_to_stat.
func attributeDataToStat(info *windows.ByHandleFileInformation, tag uint32, basic *fileBasicInfo, id *fileIDInfo, st *winStat) {
	*st = winStat{}
	s := &st.sys
	s.Mode = attributesToMode(info.FileAttributes)
	st.size = int64(info.FileSizeHigh)<<32 + int64(info.FileSizeLow)
	s.Dev = uint64(info.VolumeSerialNumber)
	if id != nil {
		s.Dev = id.VolumeSerialNumber
	}
	if basic != nil {
		s.Birthtime, s.Ctime = fileTime(basic.CreationTime), fileTime(basic.ChangeTime)
		st.mtime, s.Atime = fileTime(basic.LastWriteTime), fileTime(basic.LastAccessTime)
	} else {
		s.Birthtime, st.mtime, s.Atime = filetime(info.CreationTime), filetime(info.LastWriteTime), filetime(info.LastAccessTime)
		s.Ctime = time.Unix(0, 0)
	}
	s.HasBirthtime = true
	s.Nlink = uint64(info.NumberOfLinks)
	if id != nil {
		s.Ino, s.InoHigh = le64(id.FileID[:8]), le64(id.FileID[8:])
	}
	if s.Ino == 0 && s.InoHigh == 0 {
		s.Ino = uint64(info.FileIndexHigh)<<32 + uint64(info.FileIndexLow)
	}
	s.ReparseTag = tag
	if info.FileAttributes&fileAttributeReparsePoint != 0 && tag == ioReparseTagSymlink {
		s.Mode = s.Mode&^sIFMT | sIFLNK
	}
	s.FileAttributes = info.FileAttributes
}

// basicInfoToStat is _Py_stat_basic_info_to_stat.
func basicInfoToStat(info *fileStatBasicInformation, st *winStat) {
	*st = winStat{}
	s := &st.sys
	s.Mode = attributesToMode(info.FileAttributes)
	st.size = info.EndOfFile
	s.Birthtime, s.Ctime = fileTime(info.CreationTime), fileTime(info.ChangeTime)
	st.mtime, s.Atime = fileTime(info.LastWriteTime), fileTime(info.LastAccessTime)
	s.HasBirthtime = true
	s.Nlink = uint64(info.NumberOfLinks)
	s.Dev = uint64(info.VolumeSerialNumber)
	s.Ino, s.InoHigh = le64(info.FileID128[:8]), le64(info.FileID128[8:])
	s.ReparseTag = info.ReparseTag
	if info.FileAttributes&fileAttributeReparsePoint != 0 && info.ReparseTag == ioReparseTagSymlink {
		s.Mode = s.Mode&^sIFMT | sIFLNK
	}
	s.FileAttributes = info.FileAttributes
	switch info.DeviceType {
	case fileDeviceDisk, fileDeviceVirtualDisk, fileDeviceDFS, fileDeviceCDROM, fileDeviceController, fileDeviceDatalink:
	case fileDeviceDiskFileSystem, fileDeviceCDROMFileSystem, fileDeviceNetworkFileSystem:
		s.Mode = s.Mode&^sIFMT | sIFBLK
	case fileDeviceConsole, fileDeviceNull, fileDeviceKeyboard, fileDeviceModem, fileDeviceMouse, fileDeviceParallelPort,
		fileDevicePrinter, fileDeviceScreen, fileDeviceSerialPort, fileDeviceSound:
		s.Mode = s.Mode&^sIFMT | sIFCHR
	case fileDeviceNamedPipe:
		s.Mode = s.Mode&^sIFMT | sIFIFO
	default:
		if info.FileAttributes&fileAttributeDirectory != 0 {
			s.Mode = s.Mode&^sIFMT | sIFDIR
		}
	}
}

func le64(b []byte) uint64 {
	var v uint64
	for i := 7; i >= 0; i-- {
		v = v<<8 | uint64(b[i])
	}
	return v
}

// updateModeFromPath is update_st_mode_from_path: a file whose extension CreateProcessW runs is
// executable.
func updateModeFromPath(path []uint16, attr uint32, st *winStat) {
	if attr&fileAttributeDirectory != 0 {
		return
	}
	name := syscall.UTF16ToString(path)
	i := strings.LastIndexByte(name, '.')
	if i < 0 {
		return
	}
	switch strings.ToLower(name[i:]) {
	case ".exe", ".bat", ".cmd", ".com":
		st.sys.Mode |= 0o111
	}
}

// StatHandle is _Py_fstat_noraise: the stat of the file open as handle h.
func (realProc) StatHandle(h uintptr) (fs.FileInfo, error) {
	handle := windows.Handle(h)
	if handle == windows.InvalidHandle {
		return nil, errorInvalidHandle
	}
	var st winStat
	t, terr := getFileType(handle)
	if t == windows.FILE_TYPE_UNKNOWN && terr != 0 {
		return nil, terr
	}
	if t != windows.FILE_TYPE_DISK {
		switch t {
		case windows.FILE_TYPE_CHAR:
			st.sys.Mode = sIFCHR
		case windows.FILE_TYPE_PIPE:
			st.sys.Mode = sIFIFO
		}
		return &statInfo{st: st}, nil
	}
	var info windows.ByHandleFileInformation
	var basic fileBasicInfo
	var id fileIDInfo
	err := windows.GetFileInformationByHandle(handle, &info)
	if err == nil {
		err = windows.GetFileInformationByHandleEx(handle, windows.FileBasicInfo, (*byte)(unsafe.Pointer(&basic)), uint32(unsafe.Sizeof(basic)))
	}
	if err != nil {
		return nil, lastError(err)
	}
	pID := &id
	if windows.GetFileInformationByHandleEx(handle, windows.FileIdInfo, (*byte)(unsafe.Pointer(&id)), uint32(unsafe.Sizeof(id))) != nil {
		pID = nil
	}
	attributeDataToStat(&info, 0, &basic, pID, &st)
	return &statInfo{st: st}, nil
}
