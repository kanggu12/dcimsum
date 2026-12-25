package site

import (
	"bytes"
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/gateway"
	"github.com/kanggu12/dcimsum/internal/store"
)

// The log of what was read while the line was cut: files in the data folder, each with some readings one after the
// other, or memory where there is no folder to write to. A reading goes once the server says that it has it, after a
// day, or when there are too many, the oldest first. What it was read with is not in it: no secret is written down.

const (
	// logMost is how much the log may take, and fileMost how much one file of it.
	logMost  = 64 << 20
	fileMost = 4 << 20
)

// keptLog has the readings that are to be handed over.
type keptLog struct {
	dir  string
	log  *slog.Logger
	lock *os.File
	// most, each and age are logMost, fileMost and store.KeptFor; tests make them smaller. now and up are
	// the clock of the machine and the time since it was started.
	most, each int64
	age        time.Duration
	now        func() time.Time
	up         func() gateway.Uptime

	mu sync.Mutex
	// stream names the log. A reading is known by it and its number, so that one that is handed over twice is stored
	// once.
	stream string
	next   int64
	files  []*logFile
	// kept are the readings by their numbers.
	kept map[int64]entry
	// full is set once something was let go for want of room, and broken once the disk took nothing: each is said once.
	full, broken bool
}

// logFile is one file of the log, or a piece of memory.
type logFile struct {
	path string
	f    *os.File
	mem  []byte
	size int64
	// left are the readings in it that are still to be handed over.
	left int
}

// entry is a reading as it is known without being read, and where it is: its mark and what it says, as they are handed
// over.
type entry struct {
	gateway.KeptMark
	file *logFile
	off  int64
	size int
}

// age is how long ago it was made, also when the clock was put right since.
func (e *entry) age(now time.Time, up gateway.Uptime) time.Duration {
	if up.Boot != "" && e.Boot == up.Boot {
		return time.Duration(up.Up-e.Up) * time.Millisecond
	}
	return time.Duration(now.UnixMilli()-e.At) * time.Millisecond
}

// logName is what a file of the log is called: by its stream and the number it begins with.
var logName = regexp.MustCompile(`^kept-([0-9a-f]{16})-([0-9]{12})\.log$`)

// openLog opens the log in a folder, which is made when it is not there. Two gateways cannot have the same one.
func openLog(dir string, log *slog.Logger) (*keptLog, error) {
	l := &keptLog{dir: dir, log: log, most: logMost, each: fileMost, age: store.KeptFor, now: time.Now, up: uptime, next: 1, kept: map[int64]entry{}}
	if dir == "" {
		l.stream = newStream()
		return l, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("making the folder for what is read while the line is cut: %w", err)
	}
	lock, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("writing in the folder for what is read while the line is cut: %w", err)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		return nil, fmt.Errorf("another gateway keeps its readings in %s: give this one a folder of its own (--data)", dir)
	}
	l.lock = lock
	names, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		m := logName.FindStringSubmatch(n.Name())
		if m == nil || l.stream != "" && m[1] != l.stream {
			// Not one of these, or of a log that was mixed into this folder.
			continue
		}
		l.stream = m[1]
		// Every number before the first of a file was given to a reading, which may be gone with its file.
		if first, err := strconv.ParseInt(m[2], 10, 64); err == nil {
			l.next = max(l.next, first)
		}
		if err := l.load(filepath.Join(dir, n.Name())); err != nil {
			log.Warn("a file with readings cannot be read, and is left as it is", "file", n.Name(), "error", err)
		}
	}
	if l.stream == "" {
		l.stream = newStream()
	}
	return l, nil
}

func newStream() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// load reads which readings are in a file. One that was cut off half way, as by a power cut, ends before that.
func (l *keptLog) load(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	file := &logFile{path: path, f: f}
	r := io.NewSectionReader(f, 0, st.Size())
	for file.size < st.Size() {
		head, err := gateway.ReadFrame(r)
		if err != nil {
			break
		}
		var e entry
		if json.Unmarshal(head, &e.KeptMark) != nil {
			break
		}
		body, err := gateway.ReadFrame(r)
		if err != nil {
			break
		}
		e.file, e.off, e.size = file, file.size, 4+len(head)+4+len(body)
		file.size += int64(e.size)
		file.left++
		l.kept[e.N] = e
		l.next = max(l.next, e.N+1)
	}
	if file.size < st.Size() {
		if err := f.Truncate(file.size); err != nil {
			f.Close()
			return err
		}
	}
	l.files = append(l.files, file)
	return nil
}

// close closes the files. What is in them is there the next time.
func (l *keptLog) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, f := range l.files {
		if f.f != nil {
			f.f.Close()
		}
	}
	l.files = nil
	if l.lock != nil {
		l.lock.Close()
	}
}

// add keeps a reading, and gives it its number.
func (l *keptLog) add(k collect.Kept) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	k.N = l.next
	var body bytes.Buffer
	if err := gateway.PackKept(&body, &k); err != nil {
		return err
	}
	e := entry{KeptMark: gateway.KeptMark{N: k.N, Side: k.Side, At: k.From, Uptime: l.up()}}
	e.Up -= l.now().UnixMilli() - k.From
	head, err := json.Marshal(e.KeptMark)
	if err != nil {
		return err
	}
	var b bytes.Buffer
	if err := errors.Join(gateway.WriteFrame(&b, head), gateway.WriteFrame(&b, body.Bytes())); err != nil {
		return err
	}
	file := l.put(b.Bytes())
	l.next++
	e.file, e.off, e.size = file, file.size, b.Len()
	file.size += int64(b.Len())
	file.left++
	l.kept[e.N] = e
	l.trim()
	return nil
}

// put writes a reading. When the disk does not take it the oldest go, as they do for want of room, and with nothing left
// to let go of it is in memory. Called with mu held.
func (l *keptLog) put(b []byte) *logFile {
	for {
		file, err := l.room(int64(len(b)))
		switch {
		case err != nil:
		case file.f == nil:
			file.mem = append(file.mem, b...)
			return file
		default:
			if _, err = file.f.WriteAt(b, file.size); err == nil {
				return file
			}
			_ = file.f.Truncate(file.size)
		}
		if !l.broken {
			l.broken = true
			l.log.Error("the disk does not take what is read while the line is cut; the oldest readings go, and the last ones are kept in memory", "error", err)
		}
		if len(l.files) > 1 {
			l.discard(l.files[0])
			continue
		}
		file = &logFile{mem: bytes.Clone(b)}
		l.files = append(l.files, file)
		return file
	}
}

// discard lets go of a file with all that is in it. Called with mu held.
func (l *keptLog) discard(f *logFile) {
	for n, e := range l.kept {
		if e.file == f {
			delete(l.kept, n)
		}
	}
	l.files = slices.DeleteFunc(l.files, func(o *logFile) bool { return o == f })
	l.remove(f)
}

// remove deletes a file of the log, whose readings are gone. Called with mu held.
func (l *keptLog) remove(f *logFile) {
	if f.f == nil {
		return
	}
	f.f.Close()
	if err := os.Remove(f.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		l.log.Warn("a file with readings that are not wanted any more cannot be deleted", "file", f.path, "error", err)
	}
}

// room is the file that the next reading goes into. Called with mu held.
func (l *keptLog) room(size int64) (*logFile, error) {
	if n := len(l.files); n > 0 && l.files[n-1].size+size <= l.each {
		return l.files[n-1], nil
	}
	file := &logFile{}
	if l.dir != "" {
		file.path = filepath.Join(l.dir, fmt.Sprintf("kept-%s-%012d.log", l.stream, l.next))
		var err error
		if file.f, err = os.OpenFile(file.path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600); err != nil {
			return nil, err
		}
	}
	l.files = append(l.files, file)
	return file, nil
}

// trim lets go of what is too old, and of the oldest where there is too much. Called with mu held.
func (l *keptLog) trim() {
	now, up := l.now(), l.up()
	for n, e := range l.kept {
		if e.age(now, up) > l.age {
			l.drop(n)
		}
	}
	total := int64(0)
	for _, f := range l.files {
		total += f.size
	}
	for total > l.most && len(l.files) > 1 {
		old := l.files[0]
		total -= old.size
		if !l.full {
			l.full = true
			l.log.Warn("there is no more room for what is read while the line is cut; the oldest readings go", "most_mb", l.most>>20)
		}
		l.discard(old)
	}
	l.sweep()
}

// drop lets go of one reading. Called with mu held.
func (l *keptLog) drop(n int64) {
	if e, ok := l.kept[n]; ok {
		delete(l.kept, n)
		e.file.left--
	}
}

// sweep takes away the files with nothing left in them. Called with mu held.
func (l *keptLog) sweep() {
	if n := len(l.files); n > 0 && len(l.kept) > 0 && l.files[n-1].left == 0 && l.files[n-1].size > 0 {
		// The newest goes and older ones stay: an empty one takes its place, whose name has the number to go on with.
		// Given to another reading after a start, a number that the server has seen would have that one passed over.
		if _, err := l.room(l.each + 1); err != nil {
			l.log.Warn("a file for the readings cannot be made", "error", err)
			return
		}
	}
	l.files = slices.DeleteFunc(l.files, func(f *logFile) bool {
		if f.left > 0 || f.size == 0 && len(l.kept) > 0 {
			return false
		}
		l.remove(f)
		return true
	})
}

// done lets go of readings that the server has.
func (l *keptLog) done(numbers []int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, n := range numbers {
		l.drop(n)
	}
	l.sweep()
	if len(l.kept) == 0 {
		l.full, l.broken = false, false
	}
}

// state is how many there are, and when the first was made.
func (l *keptLog) state() gateway.State {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.trim()
	s := gateway.State{Waiting: int64(len(l.kept))}
	now, up := l.now(), l.up()
	for _, e := range l.kept {
		if at := now.Add(-e.age(now, up)).UnixMilli(); s.WaitingFrom == 0 || at < s.WaitingFrom {
			s.WaitingFrom = at
		}
	}
	return s
}

// list are the readings there are, those of a side together and the oldest first, with how many each side has.
func (l *keptLog) list() (list []entry, sides []gateway.KeptCount) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.trim()
	for _, e := range l.kept {
		list = append(list, e)
	}
	slices.SortFunc(list, func(a, b entry) int {
		return cmp.Or(cmp.Compare(a.Device, b.Device), cmp.Compare(a.Source, b.Source), cmp.Compare(a.N, b.N))
	})
	for _, e := range list {
		if n := len(sides); n == 0 || sides[n-1].Side != e.Side {
			sides = append(sides, gateway.KeptCount{Side: e.Side})
		}
		sides[len(sides)-1].Count++
	}
	return list, sides
}

// errLetGo is for a reading that is not kept any more: it got too old since the list was made, or the server has it.
var errLetGo = errors.New("the reading is not kept any more")

// without is a reading as it is handed over when it cannot be: its number, and nothing in it. The server counts on as
// many as the list has, and goes on with the next one.
func without(e entry) []byte {
	head, _ := json.Marshal(e.KeptMark)
	var b bytes.Buffer
	_ = gateway.WriteFrame(&b, head)
	_ = gateway.WriteFrame(&b, nil)
	return b.Bytes()
}

// frame is a reading as it is handed over: the frames of its mark and of what it says.
func (l *keptLog) frame(e entry) ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.kept[e.N]; !ok {
		return nil, errLetGo
	}
	b := make([]byte, e.size)
	if e.file.f == nil {
		copy(b, e.file.mem[e.off:])
		return b, nil
	}
	_, err := e.file.f.ReadAt(b, e.off)
	return b, err
}
