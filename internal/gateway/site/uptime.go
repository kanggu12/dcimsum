package site

import (
	"os"
	"strings"
	"sync"

	"golang.org/x/sys/unix"

	"github.com/kanggu12/dcimsum/internal/gateway"
)

// bootID is the id that Linux gives each of its starts, empty where it cannot be read.
var bootID = sync.OnceValue(func() string {
	b, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
})

// uptime is how long this machine has run, with the time that it slept.
func uptime() gateway.Uptime {
	var ts unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_BOOTTIME, &ts); err != nil {
		return gateway.Uptime{}
	}
	return gateway.Uptime{Boot: bootID(), Up: ts.Nano() / 1e6}
}
