package platform

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows synthesizes POSIX permission bits. Check the actual owner and
// grants including inherited entries instead of trusting a successful chmod.
func Owned(path string, info os.FileInfo) bool {
	user, e := windows.GetCurrentProcessToken().GetTokenUser()
	if e != nil {
		return false
	}
	var sd *windows.SECURITY_DESCRIPTOR
	if info != nil && info.Mode()&os.ModeSocket != 0 {
		// AF_UNIX endpoints are reparse points. Inspect the entry itself
		// without following it or attempting to read it as a normal file.
		name, err := windows.UTF16PtrFromString(path)
		if err != nil {
			return false
		}
		h, err := windows.CreateFile(name, windows.READ_CONTROL, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
		if err != nil {
			return false
		}
		defer windows.CloseHandle(h)
		sd, e = windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	} else {
		sd, e = windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	}
	if e != nil {
		return false
	}
	sid, _, e := sd.Owner()
	return e == nil && sid != nil && sid.Equals(user.User.Sid)
}
func Private(path string, info os.FileInfo) bool {
	if !Owned(path, info) || info.Mode()&os.ModeSymlink != 0 {
		return false
	}
	user, e := windows.GetCurrentProcessToken().GetTokenUser()
	if e != nil {
		return false
	}
	sd, e := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if e != nil {
		return false
	}
	acl, _, e := sd.DACL()
	if e != nil || acl == nil {
		return false
	}
	for i := uint32(0); i < uint32(acl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if windows.GetAce(acl, i, &ace) != nil {
			return false
		}
		if ace.Header.AceType == windows.ACCESS_DENIED_ACE_TYPE {
			continue
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			return false
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if !sid.Equals(user.User.Sid) && !sid.IsWellKnown(windows.WinLocalSystemSid) && !sid.IsWellKnown(windows.WinBuiltinAdministratorsSid) &&
			!(sid.IsWellKnown(windows.WinCreatorOwnerSid) && ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0) {
			return false
		}
	}
	return true
}
func FileID(f *os.File, _ os.FileInfo) string {
	var data windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &data) != nil {
		return ""
	}
	return fmt.Sprintf("%x-%x-%x", data.VolumeSerialNumber, data.FileIndexHigh, data.FileIndexLow)
}

// MakePrivateDir creates the final directory with an inheritable, user-only
// ACL. Never replace permissions on an existing directory.
func MakePrivateDir(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	sid := user.User.Sid.String()
	sd, err := windows.SecurityDescriptorFromString("O:" + sid + "D:P(A;OICI;FA;;;" + sid + ")")
	if err != nil {
		return err
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attr := windows.SecurityAttributes{SecurityDescriptor: sd}
	attr.Length = uint32(unsafe.Sizeof(attr))
	if err := windows.CreateDirectory(p, &attr); err != nil && err != windows.ERROR_ALREADY_EXISTS {
		return err
	}
	st, err := os.Lstat(path)
	if err != nil || !st.IsDir() || !Private(path, st) {
		return os.ErrPermission
	}
	return nil
}

func HideConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
}
