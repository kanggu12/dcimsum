package parse

import (
	"crypto/x509"
	"crypto/x509/pkix"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/kanggu12/dcimsum/internal/masking"
	"github.com/kanggu12/dcimsum/internal/masking/maskingtest"
)

// private are the facts of a Linux that are of a machine and not of its kind.
var private = []string{
	"os.hostname", "os.fqdn", "system.serial", "system.uuid", "baseboard.serial", "chassis.serial", "chassis.asset_tag", "system.bmc_ip", "system.bmc_mac", "time.reference", "ib.sm_guid",
	"serial", "uuid", "wwn", "mac", "permanent_mac", "addresses", "address", "endpoint", "gateway", "destination", "route", "chassis_id", "system_name", "mgmt_address", "node_guid", "port_guid",
	"user", "from", "port_id", "ib.neighbors.description",
}

// A masked answer is read as the answer itself was, but for what is private in it.
func TestMaskedAnswersReadTheSame(t *testing.T) {
	check := func(name string, raw []byte, more ...string) {
		t.Run(name, func(t *testing.T) {
			before := Parse(raw)
			masked, said := maskingtest.Mask(masking.Probe, before.Raw, before.Facts)
			after := Parse([]byte(masked))
			for _, d := range maskingtest.Differences(before.Facts, after.Facts, append(more, private...)...) {
				t.Error(d)
			}
			// What the file says was read is what is read of the file.
			for _, d := range maskingtest.Differences(said, after.Facts) {
				t.Errorf("facts and answer: %s", d)
			}
			for _, l := range maskingtest.Left(before.Facts, masked, private...) {
				t.Errorf("still there: %s", l)
			}
			if len(before.Missing) != len(after.Missing) || before.Partial != after.Partial {
				t.Errorf("missing %v became %v", before.Missing, after.Missing)
			}
			if t.Failed() && os.Getenv("SHOW") != "" {
				t.Log(masked)
			}
		})
	}
	for _, f := range probeRuns(t) {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		check(filepath.Base(f), raw, "cron.entries.source", "cron.entries.entry")
	}
	for _, d := range []string{"ddr4-3.4", "ddr5-3.7"} {
		check("sections "+d, build("root", true,
			fileSec(t, "dmidecode", "sections/dmidecode-"+d+".txt"), fileSec(t, "chrony", "sections/chrony-tracking-synced.txt"), fileSec(t, "ib-neighbors", "sections/ib-neighbors.txt"),
			fileSec(t, "ip-addr-text", "sections/ip-addr-text-rocky9.txt"), fileSec(t, "ipmi-lan", "sections/ipmi-lan.txt"), fileSec(t, "ipmi-sel", "sections/ipmi-sel-1.8.19.txt"),
			fileSec(t, "lldp-json", "sections/lldp-json-two.json"), fileSec(t, "lsblk", "sections/lsblk-tree-2.41.json"), fileSec(t, "lscpu-text", "sections/lscpu-text-rocky9.txt"), fileSec(t, "lspci-mm", "sections/lspci-mm-rocky9.txt"),
			fileSec(t, "ports-netstat", "sections/netstat-rocky9.txt"), fileSec(t, "nvidia", "sections/nvidia-smi-1gpu.txt"), fileSec(t, "services", "sections/services-systemd249.txt"), fileSec(t, "sessions", "sections/sessions-systemd249.txt"),
			fileSec(t, "timedatectl", "sections/timedatectl-show-systemd249.txt")))
	}
	check("lsblk pairs", build("root", true, fileSec(t, "lsblk-pairs", "sections/lsblk-pairs-tree-2.37.txt"), fileSec(t, "ports-old", "sections/ss-old-rocky9.txt"), fileSec(t, "who", "sections/who-coreutils9.1.txt")))
	// What people write themselves, on a machine that is one of many.
	check("a machine that works", build("root", true,
		sec{"hostname", "0", "falcon07"}, sec{"fqdn", "0", "falcon07.hpc.acmelabs.co.kr"},
		sec{"services", "0", "chronyd.service loaded active running NTP client/server\nacme-billing.service loaded active running Billing for Contoso\ngetty@tty1.service loaded active running Getty on tty1\n"},
		sec{"kernel-errors", "0", "2026-01-02T03:04:05+00:00 falcon07 kernel: EDAC MC0: 1 CE memory read error on CPU_SrcID#0_Ha#0_Chan#1_DIMM#0\n2026-01-02T04:04:05+00:00 falcon07 kernel: I/O error, dev sda, sector 12345 op 0x0:(READ)\n"},
		sec{"containers", "0", "==> docker <==\nzephyr\tregistry.acmelabs.co.kr:5000/zephyr/web:1.4\tUp 3 days\t0.0.0.0:80->80/tcp\nweb\tnginx:1.27\tExited (1) 2 hours ago\t\n==> podman <==\n"},
		sec{"config", "0", "==> /etc/hosts <==\n127.0.0.1 localhost\n10.1.2.3 falcon-master falcon01 # old\n\n==> /etc/fstab <==\nnas3:/export/falcon /mnt/falcon nfs4 rw,hard 0 0\n"},
		sec{"routes", "0", "default via 10.1.0.1 dev eno1 proto static metric 100\n10.1.0.0/16 dev ens5f0 proto kernel scope link src 10.1.2.3\n10.244.0.0/24 dev cali12ab34 scope link\nblackhole 172.31.9.0/24\n"},
		sec{"cron", "0", "==> /etc/crontab <==\nSHELL=/bin/sh\n17 * * * * root cd / && run-parts /etc/cron.hourly\n0 3 * * 1-5 mkessler /opt/zephyr/backup.sh nas3\n"},
		sec{"certs", "0", certSection(t)},
	), "services.running.name", "services.running.description", "containers.running.name", "containers.running.image", "config.files.content", "cron.entries.command", "cron.entries.entry", "tls.certificates.subject", "tls.certificates.issuer", "tls.certificates.names", "kernel.errors.entry", "storage.volumes.mount")
	names, _ := filepath.Glob(filepath.Join("testdata", "raid", "*"))
	for _, f := range names {
		out, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, section := range []string{"storcli", "storcli-arrays", "storcli-disks", "storcli-rebuild", "ssacli"} {
			check(filepath.Base(f)+" as "+section, build("root", true, sec{section, "0", string(out)}))
		}
	}
}

// certSection is the certificates of two ports, of a machine that tells its name in them.
func certSection(t *testing.T) string {
	return "==> *:443 <==\n" + made(t, x509.Certificate{Subject: pkix.Name{CommonName: "falcon07.hpc.acmelabs.co.kr"}, DNSNames: []string{"falcon07.hpc.acmelabs.co.kr", "falcon-api"}, IPAddresses: []net.IP{net.IPv4(10, 1, 2, 3)}}) +
		"==> 127.0.0.1:10250 <==\n" + made(t, x509.Certificate{Subject: pkix.Name{Organization: []string{"Acme Labs"}}})
}
