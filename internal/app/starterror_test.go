package app

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A server that cannot start says what to do about it: the words of the system alone ("address
// already in use", "permission denied") left a first run at a loss.
func TestPortInUseSaysWhatToDo(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, err = net.Listen("tcp", ln.Addr().String())
	if err == nil {
		t.Fatal("two listeners on one port")
	}
	if got := listenError(ln.Addr().String(), err).Error(); !strings.Contains(got, "--listen") || !strings.Contains(got, ln.Addr().String()) {
		t.Errorf("%q", got)
	}
}

func TestDataFolderOfSomeoneElse(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	// root, and Windows, write there all the same.
	if f, err := os.Create(filepath.Join(dir, "x")); err == nil {
		f.Close()
		t.Skip("this user may write everywhere")
	}
	_, err := openLock(dir)
	if err == nil || !strings.Contains(err.Error(), dir) || !strings.Contains(err.Error(), "--data") {
		t.Errorf("%v", err)
	}
}
