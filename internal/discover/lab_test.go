//go:build lab

// This test looks around the lab's own network (lab/), from a throwaway container on it:
//
//	scripts/lab.sh up
//	NET=dcimsum-lab-mgmt scripts/throwaway.sh go test -tags lab -count=1 -run Lab ./internal/discover/
//	scripts/lab.sh down
//
// The range it looks at runs from the first to the last of the lab's containers. A Docker
// network's first address is the machine Docker runs on, which is not to be looked at.
package discover

import (
	"context"
	"database/sql"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/kanggu12/dcimsum/internal/model"
)

// labAddress is where Docker put one of the lab's containers.
func labAddress(t *testing.T, name string) netip.Addr {
	t.Helper()
	got, err := net.DefaultResolver.LookupNetIP(context.Background(), "ip4", name)
	if err != nil || len(got) == 0 {
		t.Fatalf("%s is not up (scripts/lab.sh up): %v", name, err)
	}
	return got[0].Unmap()
}

func TestLabScan(t *testing.T) {
	l := newLab(t)
	l.m.redfishPort, l.m.ipmiPort = 443, 623
	// Docker's DNS knows the lab's names.
	l.m.lookup = func(ctx context.Context, name string) ([]netip.Addr, error) {
		return net.DefaultResolver.LookupNetIP(ctx, "ip", name)
	}
	jump, rf1, ipmi1 := labAddress(t, "jump"), labAddress(t, "bmc-rf1"), labAddress(t, "bmc-ipmi1")
	all := []netip.Addr{jump, rf1, ipmi1, labAddress(t, "bmc-rf2")}
	slices.SortFunc(all, netip.Addr.Compare)
	first, last := all[0], all[len(all)-1]
	if n := int(last.As4()[3]) - int(first.As4()[3]); n < 0 || n > 16 || first.As4()[3] < 2 {
		t.Skipf("the lab's containers are not next to each other: %s to %s", first, last)
	}
	start := func(in model.ScanInput) *Report {
		p, err := l.m.Plan(l.ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := l.m.Start(l.ctx, p, nil, "test", nil); err != nil {
			t.Fatal(err)
		}
		return l.wait()
	}

	// Nobody is signed in to: real answers of an SSH server, a Redfish service and an IPMI BMC.
	span := first.String() + "-" + last.String()
	r := start(model.ScanInput{Targets: span})
	if f := at(t, r, jump.String()); f.Side != "ssh" || !strings.HasPrefix(f.Banner, "SSH-2.0-") || f.Fingerprint == "" {
		t.Errorf("the jump host: %+v", f)
	}
	if f := at(t, r, rf1.String()); f.Side != "bmc" || f.Redfish == "" || f.Serial != "" {
		t.Errorf("the Redfish BMC: %+v", f)
	}
	if f := at(t, r, ipmi1.String()); f.Side != "bmc" || !f.IPMI || f.Redfish != "" {
		t.Errorf("the IPMI BMC: %+v", f)
	}

	// The same with a credential. The IPMI BMC has another password: refused, and the others go on.
	bmc := l.cred("board", "bmc", "labadmin", "Lab-Redfish-Pass1")
	r = start(model.ScanInput{Targets: span, BMC: true, BMCCredentialID: bmc})
	if f := at(t, r, rf1.String()); f.SignIn != model.SignInOK || f.Serial != "437XR1138R2" || f.Model == "" {
		t.Errorf("signed in to the Redfish BMC: %+v", f)
	}
	if f := at(t, r, ipmi1.String()); f.SignIn != model.SignInRefused {
		t.Errorf("a wrong password at the IPMI BMC: %+v", f)
	}
	r = start(model.ScanInput{Targets: "bmc-ipmi1", BMC: true, BMCCredentialID: l.cred("ipmi", "bmc", "labadmin", "Lab-Ipmi-Pass1")})
	if f := at(t, r, ipmi1.String()); f.SignIn != model.SignInOK || f.Serial != "LSX24000117" || f.Name != "bmc-ipmi1" {
		t.Errorf("signed in to the IPMI BMC: %+v", f)
	}

	// The BMC only the jump host reaches. Its address is the jump host's to know.
	c, err := ssh.Dial("tcp", jump.String()+":22", &ssh.ClientConfig{User: "jump", Auth: []ssh.AuthMethod{ssh.Password("Lab-Jump-Pass1")}, HostKeyCallback: ssh.InsecureIgnoreHostKey()})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	s, err := c.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	out, err := s.Output("getent hosts bmc-rf3")
	if err != nil || len(strings.Fields(string(out))) == 0 {
		t.Fatalf("the jump host does not know bmc-rf3: %q %v", out, err)
	}
	inner := strings.Fields(string(out))[0]
	var path int64
	cred := l.cred("jump", "ssh_password", "jump", "Lab-Jump-Pass1")
	l.write(func(tx *sql.Tx) (err error) {
		path, err = l.s.CreateAccessPath(l.ctx, tx, &model.AccessPathInput{Name: "lab", Hops: []model.Hop{{Host: jump.String(), Port: 22, CredentialID: *cred}}})
		return err
	})
	r = start(model.ScanInput{Targets: inner, BMC: true, BMCCredentialID: bmc, AccessPathID: &path})
	if f := at(t, r, inner); f.SignIn != model.SignInOK || f.Serial != "2M220100SL" {
		t.Errorf("the BMC behind the jump host: %+v", f)
	}
}
