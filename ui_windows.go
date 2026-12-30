package main

import (
	"os"
	"runtime"
	"strings"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Create with a protected DACL before writing even one byte. Inherited
// access on the project directory must not become access to the new file.
func createPrivate(path string) (*os.File, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return nil, err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_WRITE|windows.WRITE_DAC|windows.READ_CONTROL, 0, &sa, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	var flags uint32
	err = windows.GetVolumeInformationByHandle(h, nil, 0, nil, nil, &flags, nil, 0)
	if err != nil || flags&windows.FILE_PERSISTENT_ACLS == 0 || !protect(h, sd, user.User.Sid) {
		windows.CloseHandle(h)
		os.Remove(path)
		return nil, unsafeFile
	}
	return os.NewFile(uintptr(h), path), nil
}

func protect(h windows.Handle, sd *windows.SECURITY_DESCRIPTOR, user *windows.SID) bool {
	acl, _, e := sd.DACL()
	if e != nil || acl == nil {
		return false
	}
	e = windows.SetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
	if e != nil {
		return false
	}
	actual, e := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	return e == nil && privateACL(actual, user)
}

func privateACL(sd *windows.SECURITY_DESCRIPTOR, user *windows.SID) bool {
	flags, _, err := sd.Control()
	if err != nil || flags&windows.SE_DACL_PROTECTED == 0 {
		return false
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil || acl.AceCount != 1 {
		return false
	}
	var ace *windows.ACCESS_ALLOWED_ACE
	return windows.GetAce(acl, 0, &ace) == nil && ace.Header.AceType == windows.ACCESS_ALLOWED_ACE_TYPE && user.Equals((*windows.SID)(unsafe.Pointer(&ace.SidStart)))
}

var user32 = windows.NewLazySystemDLL("user32.dll")
var dialogProc = windows.NewCallback(onDialog)

const inputID = 101
const wmCommand = 0x111
const wmInitDialog = 0x110

// DLGTEMPLATE with system font, centered modal window and a native ES_PASSWORD
// control. All coordinates are dialog units, scaled by Windows.
type template []uint16

func (t *template) text(s string) { *t = append(*t, utf16.Encode([]rune(s))...); *t = append(*t, 0) }
func (t *template) item(style uint32, x, y, w, h, id, class uint16, text string) {
	if len(*t)%2 != 0 {
		*t = append(*t, 0)
	}
	style |= 0x50000000 // WS_VISIBLE | WS_CHILD
	*t = append(*t, uint16(style), uint16(style>>16), 0, 0, x, y, w, h, id, 0xffff, class)
	t.text(text)
	*t = append(*t, 0)
}
func layout(l labels) template {
	t := template{0x08c0, 0x80c8, 0, 0, 6, 0, 0, 340, 177, 0, 0}
	t.text("Secret Drop")
	t = append(t, 10)
	t.text("Segoe UI")
	t.item(0x80, 12, 9, 316, 24, 100, 0x82, l.title)
	t.item(0x80, 12, 32, 316, 87, 102, 0x82, strings.ReplaceAll(l.body, "\n", "\r\n"))
	t.item(0x008100a0, 12, 120, 316, 18, inputID, 0x81, "")
	t.item(0x10001, 108, 147, 70, 19, 1, 0x80, l.save)
	t.item(0x10000, 183, 147, 70, 19, 3, 0x80, l.skip)
	t.item(0x10000, 258, 147, 70, 19, 2, 0x80, l.cancel)
	return t
}

// The stdio loop processes a single request at a time. Register the callback
// once, since Windows callbacks allocated by Go cannot be released.
var entered string

func onDialog(hwnd, msg, w, l uintptr) uintptr {
	switch msg {
	case wmInitDialog:
		user32.NewProc("SetWindowDisplayAffinity").Call(hwnd, 0x11)
		user32.NewProc("SetTimer").Call(hwnd, 1, 50000, 0)
		user32.NewProc("SetForegroundWindow").Call(hwnd)
		return 1
	case wmCommand:
		id := w & 0xffff
		if id == 1 {
			b := make([]uint16, 32769)
			n, _, _ := user32.NewProc("GetDlgItemTextW").Call(hwnd, inputID, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
			entered = windows.UTF16ToString(b[:n])
			clear(b)
		}
		if id >= 1 && id <= 3 {
			user32.NewProc("EndDialog").Call(hwnd, id)
			return 1
		}
	case 0x10, 0x113: // WM_CLOSE, WM_TIMER
		user32.NewProc("EndDialog").Call(hwnd, 2)
		return 1
	}
	return 0
}
func dialog(r request) (string, string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	t := layout(display(r))
	result, _, _ := user32.NewProc("DialogBoxIndirectParamW").Call(0, uintptr(unsafe.Pointer(&t[0])), 0, dialogProc, 0)
	runtime.KeepAlive(t)
	v := entered
	entered = ""
	switch result {
	case 1:
		return v, "save"
	case 2:
		return "", "cancel"
	case 3:
		return "", "skip"
	}
	return "", "error"
}
