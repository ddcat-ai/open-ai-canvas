package backup

import "golang.org/x/sys/windows"

func availableBytes(directory string) (uint64, error) {
	path, err := windows.UTF16PtrFromString(directory)
	if err != nil {
		return 0, err
	}
	var available uint64
	err = windows.GetDiskFreeSpaceEx(path, &available, nil, nil)
	return available, err
}

// syncDirectory 在 Unix 上 fsync 目录，确认 os.Link 发布的目录项已落盘（disk_unix.go）。
//
// Windows 没有等价的目录 fsync：FlushFileBuffers 对目录句柄返回
// ERROR_INVALID_FUNCTION，NTFS 的目录元数据由文件系统日志（$LogFile）保证。
// 因此这里恒返回 nil，表示“本平台没有额外的目录同步工作”，而不是“同步失败”。
func syncDirectory(string) error { return nil }
