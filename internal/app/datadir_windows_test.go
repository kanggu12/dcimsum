package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// A new data folder is for this account, SYSTEM and the administrators only, and does not take
// what its parent lets others do; a file made in it later gets the same. A folder that is there
// is left as it is.
func TestDataFolderIsPrivate(t *testing.T) {
	// Wine takes the permissions and keeps none: it answers with ones made up from the Unix
	// mode of the file. Only a real Windows can show what the folder gets.
	if windows.NewLazySystemDLL("ntdll.dll").NewProc("wine_get_version").Find() == nil {
		t.Skip("Wine does not keep the permissions of files")
	}
	parent := t.TempDir()
	dir := filepath.Join(parent, "data")
	if err := makeDataFolder(dir); err != nil {
		t.Fatal(err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	me := user.User.Sid.String()
	check := func(path string) {
		t.Helper()
		sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		control, _, err := sd.Control()
		if err != nil {
			t.Fatal(err)
		}
		dacl, _, err := sd.DACL()
		if err != nil {
			t.Fatal(err)
		}
		if dacl == nil {
			t.Fatalf("%s has no DACL, which lets everyone in", path)
		}
		// Each entry's SID is one of the three, and there are no others.
		sddl := sd.String()
		allowed := map[string]bool{me: true, "SY": true, "BA": true}
		for _, ace := range strings.Split(sddl, "(")[1:] {
			fields := strings.Split(strings.TrimSuffix(ace, ")"), ";")
			if len(fields) < 6 || !allowed[fields[5]] {
				t.Errorf("%s lets in %q: %s", path, ace, sddl)
			}
		}
		if path == dir && control&windows.SE_DACL_PROTECTED == 0 {
			t.Errorf("%s takes permissions from its parent: %s", path, sddl)
		}
	}
	check(dir)
	key := filepath.Join(dir, "secret.key")
	if err := os.WriteFile(key, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	check(key)

	// A folder that is there keeps what it has.
	before, err := windows.GetNamedSecurityInfo(parent, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	if err := makeDataFolder(parent); err != nil {
		t.Fatal(err)
	}
	after, err := windows.GetNamedSecurityInfo(parent, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	if before.String() != after.String() {
		t.Errorf("a folder that was there changed: %s, was %s", after, before)
	}
}
