package main

import (
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"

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
	if !privateACL(sd, u.User.Sid) {
		acl, _, _ := sd.DACL()
		flags, _, _ := sd.Control()
		t.Fatalf("unexpected ACL after rename: flags=%x entries=%d", flags, acl.AceCount)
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
		if !<-verified || status != []string{"", "save", "cancel", "skip"}[id] || id == 1 && (len(v) != 1 || v[0] != sample) || id != 1 && len(v) != 0 {
			t.Fatal("secure control or action failed")
		}
	}
}

func TestNativeBatch(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("isolated runner only")
	}
	for _, size := range []int{3, 9} {
		for _, id := range []uintptr{1, 2} {
			r := local(t)
			r.Name = ""
			for i := range size {
				r.Names = append(r.Names, "KEY_"+string(rune('A'+i)))
			}
			checked := make(chan bool, 1)
			go func() {
				title, _ := windows.UTF16PtrFromString("Secret Drop")
				for range 200 {
					time.Sleep(25 * time.Millisecond)
					h, _, _ := user32.NewProc("FindWindowW").Call(0, uintptr(unsafe.Pointer(title)))
					if h == 0 {
						continue
					}
					var pid uint32
					user32.NewProc("GetWindowThreadProcessId").Call(h, uintptr(unsafe.Pointer(&pid)))
					visible, _, _ := user32.NewProc("IsWindowVisible").Call(h)
					if pid != windows.GetCurrentProcessId() || child(h, 2) == 0 || visible == 0 {
						continue
					}
					// Wait until WM_INITDIALOG has initialized validation and scrolling.
					user32.NewProc("SendMessageW").Call(h, 0, 0, 0)
					valid := child(h, 3) == 0
					if !valid {
						t.Error("unexpected skip button")
					}
					for i, name := range r.Names {
						enabled, _, _ := user32.NewProc("IsWindowEnabled").Call(child(h, 1))
						field := uintptr(firstMultiID + 2*i + 1)
						style, _, _ := user32.NewProc("GetWindowLongW").Call(child(h, field), ^uintptr(15))
						if enabled != 0 || style&0x20 == 0 {
							t.Errorf("size %d field %d: early save enabled=%d masked=%t", size, i, enabled, style&0x20 != 0)
							valid = false
						}
						value, _ := windows.UTF16PtrFromString(sample + name)
						user32.NewProc("SetDlgItemTextW").Call(h, field, uintptr(unsafe.Pointer(value)))
					}
					if size > visibleRows {
						user32.NewProc("SendMessageW").Call(h, 0x115, 7, 0)
						pos, _, _ := user32.NewProc("GetScrollPos").Call(h, 1)
						if int(pos) != size-visibleRows {
							t.Errorf("scroll pos %d expected %d", pos, size-visibleRows)
							valid = false
						}
						var panel, last [4]int32
						user32.NewProc("GetWindowRect").Call(h, uintptr(unsafe.Pointer(&panel)))
						user32.NewProc("GetWindowRect").Call(child(h, uintptr(firstMultiID+2*size-1)), uintptr(unsafe.Pointer(&last[0])))
						if last[1] < panel[1] || last[3] > panel[3] {
							t.Errorf("field outside panel: %v vs %v", last, panel)
							valid = false
						}
					}
					enabled, _, _ := user32.NewProc("IsWindowEnabled").Call(child(h, 1))
					user32.NewProc("PostMessageW").Call(h, wmCommand, id, 0)
					if enabled == 0 {
						t.Error("save not enabled after last input")
					}
					checked <- valid && enabled != 0
					return
				}
				checked <- false
			}()
			values, status := dialog(r)
			if !<-checked {
				t.Errorf("form %d, button %d failed", size, id)
			}
			if id == 2 {
				if status != "cancel" || len(values) != 0 {
					t.Fatal("cancel failed")
				}
			} else {
				if status != "save" || len(values) != size {
					t.Fatal("save failed")
				}
				for i, name := range r.Names {
					if values[i] != sample+name {
						t.Fatal("wrong field order")
					}
				}
			}
		}
	}
}
