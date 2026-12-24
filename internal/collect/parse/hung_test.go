package parse

import (
	"encoding/json"
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect/probe"
)

// TestHungMounts reads what a probe prints on a machine whose NFS server is gone, as an Ubuntu 24.04 printed it.
func TestHungMounts(t *testing.T) {
	const raw = `@@dcimsum probe 0 n@@
version=1
scope=status
uid=999
root=none
timeout=timeout -k 2 10
time=1798074867
@@dcimsum files 0 n@@
/proc/uptime:100.0 100.0
@@dcimsum df 124 n@@
@@dcimsum df-local 0 n@@
Filesystem     Type     1024-blocks    Used Available Capacity Mounted on
tmpfs          tmpfs         304100    1004    303096       1% /run
/dev/nvme0n1p1 ext4        19221248 1675172  17529692       9% /
@@dcimsum mounts-hung 0 n@@
nfs4 10.77.9.12:/srv/x /mnt/dead
nfs4 10.77.9.12:/srv/y /mnt/with\040a\040blank
@@dcimsum end 0 n@@
`
	res := ParseStatus(probe.Split([]byte(raw), "n"), []byte(raw))
	if why, ok := res.Missing["storage.filesystems"]; ok {
		t.Errorf("a read that found out what hangs has no file systems: %s", why)
	}
	got, _ := json.Marshal([]any{res.Facts["storage.hung_mounts"], res.Facts["storage.filesystems"]})
	want := `[["/mnt/dead","/mnt/with a blank"],[` +
		`{"available_bytes":17950404608,"fstype":"ext4","mount":"/","size_bytes":19682557952,"source":"/dev/nvme0n1p1","used_bytes":1715376128},` +
		`{"available_bytes":null,"fstype":"nfs4","mount":"/mnt/dead","size_bytes":null,"source":"10.77.9.12:/srv/x","used_bytes":null},` +
		`{"available_bytes":null,"fstype":"nfs4","mount":"/mnt/with a blank","size_bytes":null,"source":"10.77.9.12:/srv/y","used_bytes":null}]]`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	// All of them answer: said as none, so that an issue ends.
	const well = `@@dcimsum probe 0 n@@
version=1
@@dcimsum df 0 n@@
Filesystem     Type     1024-blocks    Used Available Capacity Mounted on
/dev/nvme0n1p1 ext4        19221248 1675172  17529692       9% /
@@dcimsum end 0 n@@
`
	res = ParseStatus(probe.Split([]byte(well), "n"), []byte(well))
	if l, ok := res.Facts["storage.hung_mounts"].([]any); !ok || len(l) != 0 {
		t.Errorf("with all well: %v", res.Facts["storage.hung_mounts"])
	}
}
