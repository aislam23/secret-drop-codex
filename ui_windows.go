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
const firstMultiID = 200
const visibleRows = 4
const rowHeight = 42
const firstRow = 87

// DLGTEMPLATE with system font, centered modal window and native ES_PASSWORD
// controls. All coordinates are dialog units, scaled by Windows.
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
func layout(l labels, fields []string) template {
	t := template{0x08c0, 0x80c8, 0, 0, 6, 0, 0, 340, 177, 0, 0}
	t.text("Secret Drop")
	t = append(t, 10)
	t.text("Segoe UI")
	body := strings.ReplaceAll(l.body, "\n", "\r\n")
	if len(fields) == 1 {
		t.item(0x80, 12, 9, 316, 24, 100, 0x82, l.title)
		t.item(0x80, 12, 32, 316, 87, 102, 0x82, body)
		t.item(0x008100a0, 12, 120, 316, 18, inputID, 0x81, "")
		t.item(0x10001, 108, 147, 70, 19, 1, 0x80, l.save)
		t.item(0x10000, 183, 147, 70, 19, 3, 0x80, l.skip)
		t.item(0x10000, 258, 147, 70, 19, 2, 0x80, l.cancel)
		return t
	}
	n := len(fields)
	footer := uint16(firstRow + min(n, visibleRows)*rowHeight + 3)
	t[4], t[8] = uint16(n*2+3), footer+29
	if n > visibleRows {
		t[1] |= 0x0020
	} // WS_VSCROLL
	t.item(0x80, 12, 9, 316, 76, 100, 0x82, body)
	for i, name := range fields {
		y := uint16(firstRow + i*rowHeight)
		if i >= visibleRows {
			y = 0xfc00
		} // off screen but reachable with Tab
		id := uint16(firstMultiID + 2*i)
		t.item(0x80, 12, y, 316, 20, id, 0x82, name)
		t.item(0x008100a0, 12, y+20, 316, 18, id+1, 0x81, "")
	}
	t.item(0x10001, 145, footer, 105, 19, 1, 0x80, l.save)
	t.item(0x10000, 258, footer, 70, 19, 2, 0x80, l.cancel)
	return t
}

type windowState struct {
	count, top int
	timeout    uintptr
	values     []string
}

// The stdio loop opens only one dialog at a time. Register one permanent
// callback and drop references to all entered text when the modal loop ends.
var current *windowState

func (s *windowState) field(i int) uintptr {
	if s.count == 1 {
		return inputID
	}
	return uintptr(firstMultiID + 2*i + 1)
}
func child(hwnd, id uintptr) uintptr {
	h, _, _ := user32.NewProc("GetDlgItem").Call(hwnd, id)
	return h
}
func (s *windowState) ready(hwnd uintptr) bool {
	if s.count == 1 {
		return true
	}
	for i := range s.count {
		length, _, _ := user32.NewProc("GetWindowTextLengthW").Call(child(hwnd, s.field(i)))
		if length == 0 {
			return false
		}
	}
	return true
}
func (s *windowState) scroll(hwnd uintptr, top int) {
	if s.count <= visibleRows {
		return
	}
	top = max(0, min(top, s.count-visibleRows))
	if top == s.top {
		return
	}
	s.top = top
	for i := range s.count {
		y := firstRow + (i-top)*rowHeight
		if i < top || i >= top+visibleRows {
			y = -1024
		}
		// MapDialogRect converts dialog units to the current font's pixels.
		rect := [4]int32{12, int32(y), 12, int32(y + 20)}
		user32.NewProc("MapDialogRect").Call(hwnd, uintptr(unsafe.Pointer(&rect[0])))
		for j := range 2 {
			h := child(hwnd, s.field(i)-1+uintptr(j))
			user32.NewProc("SetWindowPos").Call(h, 0, uintptr(rect[0]), uintptr(rect[1+j*2]), 0, 0, 0x15)
		}
	}
	user32.NewProc("SetScrollPos").Call(hwnd, 1, uintptr(top), 1)
	// Never leave the caret in a field that's no longer visible.
	focus, _, _ := user32.NewProc("GetFocus").Call()
	for i := range s.count {
		if focus == child(hwnd, s.field(i)) && (i < top || i >= top+visibleRows) {
			user32.NewProc("SetFocus").Call(child(hwnd, s.field(max(top, min(i, top+visibleRows-1)))))
			break
		}
	}
}
func onDialog(hwnd, msg, w, l uintptr) uintptr {
	s := current
	switch msg {
	case wmInitDialog:
		user32.NewProc("SetWindowDisplayAffinity").Call(hwnd, 0x11)
		user32.NewProc("SetTimer").Call(hwnd, 1, s.timeout, 0)
		if s.count > 1 {
			user32.NewProc("EnableWindow").Call(child(hwnd, 1), 0)
		}
		if s.count > visibleRows {
			user32.NewProc("SetScrollRange").Call(hwnd, 1, 0, uintptr(s.count-visibleRows), 1)
		}
		user32.NewProc("SetForegroundWindow").Call(hwnd)
		return 1
	case 0x115: // WM_VSCROLL
		top := s.top
		switch w & 0xffff {
		case 0:
			top--
		case 1:
			top++
		case 2:
			top -= visibleRows
		case 3:
			top += visibleRows
		case 4, 5:
			top = int((w >> 16) & 0xffff)
		case 6:
			top = 0
		case 7:
			top = s.count
		}
		s.scroll(hwnd, top)
		return 1
	case 0x20a: // WM_MOUSEWHEEL
		if int16(w>>16) > 0 {
			s.scroll(hwnd, s.top-1)
		} else {
			s.scroll(hwnd, s.top+1)
		}
		return 1
	case wmCommand:
		id := w & 0xffff
		if id >= firstMultiID && s.count > 1 {
			switch w >> 16 {
			case 0x100: // EN_SETFOCUS, including keyboard navigation
				index := int(id-firstMultiID) / 2
				if index < s.top {
					s.scroll(hwnd, index)
				} else if index >= s.top+visibleRows {
					s.scroll(hwnd, index-visibleRows+1)
				}
			case 0x300: // EN_CHANGE
				var enabled uintptr
				if s.ready(hwnd) {
					enabled = 1
				}
				user32.NewProc("EnableWindow").Call(child(hwnd, 1), enabled)
			}
			return 0
		}
		if id == 1 {
			if !s.ready(hwnd) {
				return 1
			}
			b := make([]uint16, 32769)
			for i := range s.count {
				n, _, _ := user32.NewProc("GetDlgItemTextW").Call(hwnd, s.field(i), uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
				s.values = append(s.values, windows.UTF16ToString(b[:n]))
				clear(b)
			}
		}
		if id == 1 || id == 2 || (id == 3 && s.count == 1) {
			user32.NewProc("EndDialog").Call(hwnd, id)
			return 1
		}
	case 0x10, 0x113:
		user32.NewProc("EndDialog").Call(hwnd, 2)
		return 1
	}
	return 0
}
func dialog(r request) ([]string, string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	fields := r.fields()
	t := layout(display(r), fields)
	current = &windowState{count: len(fields), timeout: uintptr(r.inputTimeout().Milliseconds())}
	defer func() { current = nil }()
	result, _, _ := user32.NewProc("DialogBoxIndirectParamW").Call(0, uintptr(unsafe.Pointer(&t[0])), 0, dialogProc, 0)
	runtime.KeepAlive(t)
	switch result {
	case 1:
		return current.values, "save"
	case 2:
		return nil, "cancel"
	case 3:
		return nil, "skip"
	}
	return nil, "error"
}
