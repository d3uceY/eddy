//go:build windows

package secrets

import (
	"errors"
	"runtime"
	"syscall"
	"unsafe"
)

type dataBlob struct {
	size uint32
	data *byte
}

var (
	crypt32       = syscall.NewLazyDLL("crypt32.dll")
	kernel32      = syscall.NewLazyDLL("kernel32.dll")
	procProtect   = crypt32.NewProc("CryptProtectData")
	procUnprotect = crypt32.NewProc("CryptUnprotectData")
	procLocalFree = kernel32.NewProc("LocalFree")
	entropy       = []byte("Eddy desktop API key v1")
)

const cryptProtectUIForbidden = 0x1

func crypt(data []byte, doProtect bool) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("empty secret")
	}
	in := dataBlob{size: uint32(len(data)), data: &data[0]}
	ent := dataBlob{size: uint32(len(entropy)), data: &entropy[0]}
	var out dataBlob
	var r1 uintptr
	var err error
	if doProtect {
		r1, _, err = procProtect.Call(uintptr(unsafe.Pointer(&in)), 0, uintptr(unsafe.Pointer(&ent)), 0, 0, cryptProtectUIForbidden, uintptr(unsafe.Pointer(&out)))
	} else {
		r1, _, err = procUnprotect.Call(uintptr(unsafe.Pointer(&in)), 0, uintptr(unsafe.Pointer(&ent)), 0, 0, cryptProtectUIForbidden, uintptr(unsafe.Pointer(&out)))
	}
	runtime.KeepAlive(data)
	runtime.KeepAlive(entropy)
	if r1 == 0 {
		if e, ok := err.(syscall.Errno); ok && e != 0 {
			return nil, e
		}
		return nil, errors.New("Windows DPAPI call failed")
	}
	if out.data == nil || out.size == 0 {
		return nil, errors.New("Windows DPAPI returned no data")
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.data)))
	// The buffer belongs to the Windows allocator; copy it before LocalFree.
	return append([]byte(nil), unsafe.Slice(out.data, out.size)...), nil
}
func protect(data []byte) ([]byte, error)   { return crypt(data, true) }
func unprotect(data []byte) ([]byte, error) { return crypt(data, false) }
