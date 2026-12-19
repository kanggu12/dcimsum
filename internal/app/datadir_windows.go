package app

import (
	"errors"
	"io/fs"
	"os"

	"golang.org/x/sys/windows"
)

// MakeDataFolder is makeDataFolder for a command that works in a folder no server has used yet.
func MakeDataFolder(dir string) error { return makeDataFolder(dir) }

// makeDataFolder makes the data folder when it is not there, for this account only. Windows has
// no mode 0700: a new folder takes the permissions of the one it is in, and a folder made on
// another drive (D:\dcimsum) usually lets every user of the machine read it, the secret key
// included. The new folder gets permissions of its own instead: full control for the account
// the server runs as, SYSTEM and the administrators, and nobody else, also for what is made in
// it later. A folder that is there keeps the permissions it has, as a person may have set them
// on purpose.
func makeDataFolder(dir string) error {
	if _, err := os.Stat(dir); err == nil {
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return protectFolder(dir)
}

// protectFolder gives a folder the permissions makeDataFolder describes, in place of the ones it
// took from its parent.
func protectFolder(dir string) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	// P: not inherited from the parent. OICI: files and folders made in it get the same.
	// FA: full access. SY is SYSTEM, BA the administrators.
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;" + user.User.Sid.String() + ")(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
}
