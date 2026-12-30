package main

import (
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"
)

func TestACL(t *testing.T) {
	r := local(t)
	if !save(r, sample) {
		t.Fatal("write")
	}
	sd, err := windows.GetNamedSecurityInfo(filepath.Join(r.Directory, r.File), windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sd.String(), "D:P") || strings.Count(sd.String(), "(A;") != 1 || !strings.Contains(sd.String(), u.User.Sid.String()) {
		t.Fatal("expected protected user DACL")
	}
}
func TestNativeDialog(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("isolated runner only")
	}
	for _, id := range []uintptr{1, 2, 3} {
		r := local(t)
		verified := make(chan bool, 1)
		go func() {
			title, _ := windows.UTF16PtrFromString("Secret Drop")
			value, _ := windows.UTF16PtrFromString(sample)
			for range 200 {
				time.Sleep(25 * time.Millisecond)
				h, _, _ := user32.NewProc("FindWindowW").Call(0, uintptr(unsafe.Pointer(title)))
				if h == 0 {
					continue
				}
				var pid uint32
				user32.NewProc("GetWindowThreadProcessId").Call(h, uintptr(unsafe.Pointer(&pid)))
				if pid != windows.GetCurrentProcessId() {
					continue
				}
				field, _, _ := user32.NewProc("GetDlgItem").Call(h, inputID)
				if field == 0 {
					continue
				}
				style, _, _ := user32.NewProc("GetWindowLongW").Call(field, ^uintptr(15))
				user32.NewProc("SetDlgItemTextW").Call(h, inputID, uintptr(unsafe.Pointer(value)))
				user32.NewProc("PostMessageW").Call(h, wmCommand, id, 0)
				verified <- style&0x20 != 0
				return
			}
			verified <- false
		}()
		v, status := dialog(r)
		if !<-verified || status != []string{"", "save", "cancel", "skip"}[id] || id == 1 && v != sample || id != 1 && v != "" {
			t.Fatal("secure control or action failed")
		}
	}
}
