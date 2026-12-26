package service

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/config"
)

// Program is a dcimsum that runs on this machine, or in this container.
type Program struct {
	PID int
	// Kind is "serve" or "gateway", and Args what came after it.
	Kind string
	Args []string
	// Env is its environment, which has settings as well.
	Env []string
	// Dir is the folder it was started in, and Root whether root did.
	Dir  string
	Root bool
}

// Programs are the servers and gateways that run here. The settings of one are those it was started
// with, which nobody has to repeat: a flag of a container is known to no other program in it.
func (s *System) Programs() ([]Program, error) {
	files, err := filepath.Glob(s.path("/proc/[0-9]*/cmdline"))
	if err != nil {
		return nil, err
	}
	var out []Program
	// What this user may not look into, which matters where there is nothing else.
	var closed error
	mine, _ := os.Readlink(s.path("/proc/self/ns/pid"))
	for _, file := range files {
		// One that ended meanwhile is none.
		args, err := nulls(file)
		if err != nil || len(args) < 2 || args[1] != "serve" && args[1] != "gateway" {
			continue
		}
		// The commands that put a gateway in place are not one.
		if args[1] == "gateway" && len(args) > 2 && !strings.HasPrefix(args[2], "-") {
			continue
		}
		dir := filepath.Dir(file)
		if filepath.Base(args[0]) != "dcimsum" && !s.same(dir) {
			continue
		}
		// Seen from the machine around it, one in a container has another address and other folders.
		if its, err := os.Readlink(filepath.Join(dir, "ns/pid")); err == nil && its != mine {
			continue
		}
		pid, _ := strconv.Atoi(filepath.Base(dir))
		env, err := nulls(filepath.Join(dir, "environ"))
		if errors.Is(err, fs.ErrPermission) {
			closed = fmt.Errorf("the settings of process %d are for its own user and root to read: run this as one of them", pid)
			continue
		} else if err != nil {
			continue
		}
		p := Program{PID: pid, Kind: args[1], Args: args[2:], Env: env}
		p.Dir, _ = os.Readlink(filepath.Join(dir, "cwd"))
		if info, err := os.Stat(dir); err == nil {
			p.Root = ownedBy(info, 0)
		}
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, closed
	}
	return out, nil
}

// same is whether a process runs the file that this one does, whatever that is called.
func (s *System) same(dir string) bool {
	its, err := os.Stat(filepath.Join(dir, "exe"))
	if err != nil {
		return false
	}
	mine, err := os.Stat(s.path("/proc/self/exe"))
	return err == nil && os.SameFile(its, mine)
}

// nulls reads a list as the kernel gives it, with a zero byte after each.
func nulls(file string) ([]string, error) {
	b, err := os.ReadFile(file)
	return strings.Split(strings.TrimRight(string(b), "\x00"), "\x00"), err
}

// Reads asks the server with these settings what it is, which it reads from its database, and gives
// back where it was asked. Whether everything is well with the data is another question: a volume that
// is nearly full is no reason to start the server again.
func Reads(c *config.Config, within time.Duration) (string, error) {
	at := url(c)
	if at == "" {
		return "", fmt.Errorf("--listen %s is no address", c.Listen)
	}
	res, err := here(within).Get(at + "/api/v1/info")
	if err != nil {
		return at, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return at, fmt.Errorf("%s answers %s", at, res.Status)
	}
	return at, nil
}
