//go:build windows

package identity

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

func platformKeystoreName() string { return "windows-dpapi" }

func saveSecret(_, fallbackPath string, data []byte) (string, error) {
	var inBlob, outBlob windows.DataBlob
	if len(data) > 0 {
		inBlob.Size = uint32(len(data))
		inBlob.Data = &data[0]
	}
	if err := windows.CryptProtectData(&inBlob, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &outBlob); err != nil {
		return "", err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.Data)))
	protected := unsafe.Slice(outBlob.Data, outBlob.Size)
	cp := make([]byte, len(protected))
	copy(cp, protected)
	if err := writeFallbackSecret(fallbackPath, cp); err != nil {
		return "", err
	}
	return "windows-dpapi", nil
}

func loadSecret(_, fallbackPath string) ([]byte, string, error) {
	protected, err := readFallbackSecret(fallbackPath)
	if err != nil {
		return nil, "windows-dpapi", err
	}
	var inBlob, outBlob windows.DataBlob
	if len(protected) > 0 {
		inBlob.Size = uint32(len(protected))
		inBlob.Data = &protected[0]
	}
	if err := windows.CryptUnprotectData(&inBlob, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &outBlob); err != nil {
		return nil, "windows-dpapi", err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.Data)))
	plain := unsafe.Slice(outBlob.Data, outBlob.Size)
	cp := make([]byte, len(plain))
	copy(cp, plain)
	return cp, "windows-dpapi", nil
}

func deleteSecret(_, fallbackPath string) error {
	return os.Remove(fallbackPath)
}
