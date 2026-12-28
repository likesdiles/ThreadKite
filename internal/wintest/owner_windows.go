// Package wintest contains fixtures for Windows-only test binaries.
package wintest

import (
	"fmt"
	"os"
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// GitHub's elevated runner defaults the owner of newly created files to
// BUILTIN\Administrators. Use the test user's SID as the default owner for
// temporary files, as in a normal desktop session. Do not change privileges,
// system policy or ACLs. Production ownership checks remain unchanged.
func Run(m *testing.M) int {
	if os.Getenv("THREADLINE_WINDOWS_PROXY") != "1" || !windows.GetCurrentProcessToken().IsElevated() {
		return m.Run()
	}
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY|windows.TOKEN_ADJUST_DEFAULT, &token); err != nil {
		panic(err)
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		panic(err)
	}
	// TOKEN_OWNER starts with a pointer and requires native alignment.
	// Keep the SID and the pointer to it together across stack growth.
	var old struct {
		Owner *windows.SID
		Data  [256]byte
	}
	var size uint32
	buf := (*byte)(unsafe.Pointer(&old))
	if err = windows.GetTokenInformation(token, windows.TokenOwner, buf, uint32(unsafe.Sizeof(old)), &size); err != nil {
		panic(err)
	}
	if old.Owner.Equals(user.User.Sid) {
		return m.Run()
	}
	if !old.Owner.IsWellKnown(windows.WinBuiltinAdministratorsSid) {
		panic("unexpected runner owner")
	}
	owner := user.User.Sid
	if err = windows.SetTokenInformation(token, windows.TokenOwner, (*byte)(unsafe.Pointer(&owner)), uint32(unsafe.Sizeof(owner))); err != nil {
		panic(err)
	}
	runtime.KeepAlive(user)
	defer func() {
		if err := windows.SetTokenInformation(token, windows.TokenOwner, buf, size); err != nil {
			panic(err)
		}
	}()
	fmt.Println("Windows test process uses the current user as temporary file owner")
	return m.Run()
}
