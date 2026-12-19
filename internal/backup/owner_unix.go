//go:build unix

package backup

import (
	"os"
	"syscall"
)

// LikeOwner gives a file this program made to the owner of the data folder, when the program runs
// as root and the server as another user, so that the server can read and write it. When it
// cannot, the file stays as it is: as any other user, the file is already the right one's.
func LikeOwner(path, data string) {
	if os.Geteuid() != 0 {
		return
	}
	info, err := os.Stat(data)
	if err != nil {
		return
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		os.Lchown(path, int(st.Uid), int(st.Gid))
	}
}
