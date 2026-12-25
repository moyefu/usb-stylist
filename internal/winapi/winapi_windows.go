//go:build windows

package winapi

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	shcneAssocChanged = 0x08000000
	shcneAttributes   = 0x00000800
	shcneUpdateDir    = 0x00001000
	shcneUpdateItem   = 0x00002000
	shcnfIdList       = 0x0000
	shcnfPathW        = 0x0005
	shcnfFlush        = 0x1000
	swShowNormal      = 1
)

var (
	shell32DLL              = windows.NewLazySystemDLL("shell32.dll")
	shlwapiDLL              = windows.NewLazySystemDLL("shlwapi.dll")
	procSHChangeNotify      = shell32DLL.NewProc("SHChangeNotify")
	procShellExecuteW       = shell32DLL.NewProc("ShellExecuteW")
	procPathMakeSystemDirW  = shlwapiDLL.NewProc("PathMakeSystemFolderW")
	procPathUnmakeSysDirW   = shlwapiDLL.NewProc("PathUnmakeSystemFolderW")
)

type DriveInfo struct {
	Letter           string `json:"letter"`
	Root             string `json:"root"`
	Label            string `json:"label"`
	FileSystem       string `json:"fileSystem"`
	DriveType        string `json:"driveType"`
	TotalBytes       uint64 `json:"totalBytes"`
	FreeBytes        uint64 `json:"freeBytes"`
	UsedBytes        uint64 `json:"usedBytes"`
	IsRemovable      bool   `json:"isRemovable"`
	IsCurrentExeDrive bool   `json:"isCurrentExeDrive"`
}

func DetectExecutableRoot() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	abs, err := filepath.Abs(exe)
	if err != nil {
		abs = exe
	}
	vol := filepath.VolumeName(abs)
	if len(vol) >= 2 && vol[1] == ':' {
		return strings.ToUpper(vol[:1]) + `:\`
	}
	return abs
}

func NormalizeDriveRoot(root string) string {
	r := strings.TrimSpace(root)
	if r == "" {
		return DetectExecutableRoot()
	}
	r = strings.ReplaceAll(r, "/", `\`)
	if len(r) == 1 && ((r[0] >= 'a' && r[0] <= 'z') || (r[0] >= 'A' && r[0] <= 'Z')) {
		return strings.ToUpper(r) + `:\`
	}
	if len(r) == 2 && r[1] == ':' {
		return strings.ToUpper(r[:1]) + `:\`
	}
	if len(r) >= 3 && r[1] == ':' && r[2] == '\\' {
		vol := strings.ToUpper(r[:1]) + `:\`
		if len(r) == 3 {
			return vol
		}
		return filepath.Clean(r)
	}
	abs, err := filepath.Abs(r)
	if err == nil {
		return abs
	}
	return r
}

func ListDrives(currentExeRoot string) ([]DriveInfo, error) {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil, err
	}
	exeRoot := strings.ToUpper(NormalizeDriveRoot(currentExeRoot))
	var out []DriveInfo
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		letter := string(rune('A' + i))
		root := letter + `:\`
		rootPtr, err := windows.UTF16PtrFromString(root)
		if err != nil {
			continue
		}
		dt := windows.GetDriveType(rootPtr)
		if dt != windows.DRIVE_REMOVABLE && dt != windows.DRIVE_FIXED {
			continue
		}
		typeName := "fixed"
		isRemovable := false
		if dt == windows.DRIVE_REMOVABLE {
			typeName = "removable"
			isRemovable = true
		}

		volName := make([]uint16, windows.MAX_PATH+1)
		fsName := make([]uint16, windows.MAX_PATH+1)
		var serial, maxComp, flags uint32
		err = windows.GetVolumeInformation(rootPtr, &volName[0], uint32(len(volName)), &serial, &maxComp, &flags, &fsName[0], uint32(len(fsName)))
		if err != nil {
			// Skip unready/unmounted removable drives
			continue
		}

		var freeAvail, totalBytes, totalFree uint64
		_ = windows.GetDiskFreeSpaceEx(rootPtr, &freeAvail, &totalBytes, &totalFree)

		var used uint64
		if totalBytes >= totalFree {
			used = totalBytes - totalFree
		}

		out = append(out, DriveInfo{
			Letter:            letter,
			Root:              root,
			Label:             windows.UTF16ToString(volName),
			FileSystem:        windows.UTF16ToString(fsName),
			DriveType:         typeName,
			TotalBytes:        totalBytes,
			FreeBytes:         totalFree,
			UsedBytes:         used,
			IsRemovable:       isRemovable,
			IsCurrentExeDrive: strings.EqualFold(root, exeRoot),
		})
	}
	return out, nil
}

func GetFileAttributes(path string) (uint32, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	return windows.GetFileAttributes(p)
}

func HasSystemAttr(path string) bool {
	attr, err := GetFileAttributes(path)
	if err != nil {
		return false
	}
	return attr&windows.FILE_ATTRIBUTE_SYSTEM != 0
}

func HasHiddenAttr(path string) bool {
	attr, err := GetFileAttributes(path)
	if err != nil {
		return false
	}
	return attr&windows.FILE_ATTRIBUTE_HIDDEN != 0
}

func FormatAttributes(attr uint32) string {
	var parts []string
	if attr&windows.FILE_ATTRIBUTE_SYSTEM != 0 {
		parts = append(parts, "S")
	}
	if attr&windows.FILE_ATTRIBUTE_HIDDEN != 0 {
		parts = append(parts, "H")
	}
	if attr&windows.FILE_ATTRIBUTE_READONLY != 0 {
		parts = append(parts, "R")
	}
	if attr&windows.FILE_ATTRIBUTE_ARCHIVE != 0 {
		parts = append(parts, "A")
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, "")
}

// PrepareForWrite clears READONLY/HIDDEN/SYSTEM attributes on an existing file so writes do not fail with ACCESS_DENIED.
func PrepareForWrite(path string) error {
	attr, err := GetFileAttributes(path)
	if err != nil {
		// File likely doesn't exist yet
		return nil
	}
	const clearMask = windows.FILE_ATTRIBUTE_READONLY | windows.FILE_ATTRIBUTE_HIDDEN | windows.FILE_ATTRIBUTE_SYSTEM
	next := attr &^ clearMask
	if next == 0 {
		next = windows.FILE_ATTRIBUTE_NORMAL
	}
	if next == attr {
		return nil
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.SetFileAttributes(p, next)
}

// ApplyConfigAttributes sets +H +S (+A) when deepHide is true, or +H (+A) otherwise.
func ApplyConfigAttributes(path string, deepHide bool) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attr := uint32(windows.FILE_ATTRIBUTE_HIDDEN | windows.FILE_ATTRIBUTE_ARCHIVE)
	if deepHide {
		attr |= windows.FILE_ATTRIBUTE_SYSTEM
	}
	return windows.SetFileAttributes(p, attr)
}

// SetFolderSystemAttr enables or disables FILE_ATTRIBUTE_SYSTEM on a directory.
func SetFolderSystemAttr(dirPath string, enable bool) error {
	p, err := windows.UTF16PtrFromString(dirPath)
	if err != nil {
		return err
	}
	// Call Shell helper first (may modify READONLY/SYSTEM depending on OS),
	// then explicitly enforce FILE_ATTRIBUTE_SYSTEM so it is guaranteed set/cleared.
	if enable {
		_, _, _ = procPathMakeSystemDirW.Call(uintptr(unsafe.Pointer(p)))
	} else {
		_, _, _ = procPathUnmakeSysDirW.Call(uintptr(unsafe.Pointer(p)))
	}
	attr, err := GetFileAttributes(dirPath)
	if err != nil {
		return err
	}
	var next uint32
	if enable {
		next = attr | windows.FILE_ATTRIBUTE_SYSTEM
	} else {
		next = attr &^ windows.FILE_ATTRIBUTE_SYSTEM
	}
	return windows.SetFileAttributes(p, next)
}

func NotifyFolderChanged(dirPath string) {
	if dirPath == "" {
		return
	}
	if p, err := windows.UTF16PtrFromString(dirPath); err == nil {
		ptr := uintptr(unsafe.Pointer(p))
		_, _, _ = procSHChangeNotify.Call(shcneAttributes, shcnfPathW|shcnfFlush, ptr, 0)
		_, _, _ = procSHChangeNotify.Call(shcneUpdateItem, shcnfPathW|shcnfFlush, ptr, 0)
		_, _, _ = procSHChangeNotify.Call(shcneUpdateDir, shcnfPathW|shcnfFlush, ptr, 0)
	}
	parent := filepath.Dir(filepath.Clean(dirPath))
	if parent != "" && parent != dirPath {
		if pp, err := windows.UTF16PtrFromString(parent); err == nil {
			_, _, _ = procSHChangeNotify.Call(shcneUpdateDir, shcnfPathW|shcnfFlush, uintptr(unsafe.Pointer(pp)), 0)
		}
	}
}

func NotifyDriveChanged(rootPath string) {
	norm := NormalizeDriveRoot(rootPath)
	if p, err := windows.UTF16PtrFromString(norm); err == nil {
		ptr := uintptr(unsafe.Pointer(p))
		_, _, _ = procSHChangeNotify.Call(shcneUpdateItem, shcnfPathW|shcnfFlush, ptr, 0)
		_, _, _ = procSHChangeNotify.Call(shcneUpdateDir, shcnfPathW|shcnfFlush, ptr, 0)
	}
	_, _, _ = procSHChangeNotify.Call(shcneAssocChanged, shcnfIdList|shcnfFlush, 0, 0)
}

func RestartExplorer() error {
	killCmd := exec.Command("taskkill.exe", "/F", "/IM", "explorer.exe")
	killCmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = killCmd.Run()

	time.Sleep(350 * time.Millisecond)

	startCmd := exec.Command("explorer.exe")
	if err := startCmd.Start(); err != nil {
		return fmt.Errorf("failed to restart explorer.exe: %w", err)
	}
	return nil
}

func OpenWithDefaultBrowser(url string) error {
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	u, err := windows.UTF16PtrFromString(url)
	if err != nil {
		return err
	}
	r, _, callErr := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verb)),
		uintptr(unsafe.Pointer(u)),
		0,
		0,
		swShowNormal,
	)
	if r <= 32 {
		return fmt.Errorf("ShellExecuteW failed (code %d): %v", r, callErr)
	}
	return nil
}
