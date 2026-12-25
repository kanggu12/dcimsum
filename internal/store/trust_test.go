package store

import (
	"context"
	"database/sql"
	"slices"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// seenOn makes what is trusted on a way: an SSH host key and a certificate of an address.
func seenOn(t *testing.T, s *Store, via, host, bmc, name string) {
	t.Helper()
	write(t, s, func(tx *sql.Tx) error {
		if host != "" {
			if err := s.TrustHostKey(context.Background(), tx, via, host, 22, "ssh-ed25519", "SHA256:"+name, []byte("key of "+name)); err != nil {
				return err
			}
		}
		if bmc != "" {
			return s.TrustTLSPin(context.Background(), tx, via, bmc, 443, "pin of "+name, name)
		}
		return nil
	})
}

// trusted are the keys and certificates of a way, as address and name.
func trusted(t *testing.T, s *Store, via string) []string {
	t.Helper()
	ctx := context.Background()
	out := []string{}
	keys, err := s.ListHostKeys(ctx, s.Read())
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range keys {
		if k.Via == via {
			out = append(out, k.Address+" "+string(k.PublicKey))
		}
	}
	pins, err := s.ListTLSPins(ctx, s.Read())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pins {
		if p.Via == via {
			out = append(out, p.Address+" "+p.Fingerprint)
		}
	}
	slices.Sort(out)
	return out
}

func same(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if want == nil {
		want = []string{}
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s: %q, not %q", what, got, want)
	}
}

// A device that is given another way is held against the key and the certificate that it had on the way before; so is one
// whose path is given a gateway, with the jump hosts on it. One that was never read has none to be held against, and one
// that shares its private address with a device behind another gateway has nothing to do with that.
func TestTrustGoesAlong(t *testing.T) {
	s := open(t)
	ctx := AsSystem(context.Background(), "test")
	busan, byBusan, _ := behind(t, s, "Busan")
	seoul, bySeoul, _ := behind(t, s, "Seoul")
	chain := func(gateway int64, hops ...string) string { return model.Chain(gateway, hops) }
	var cred, jump int64
	add := func(name, host, bmc string, path *int64) (id int64) {
		t.Helper()
		in := device(name)
		in.AccessPathID, in.BMCAccessPathID = path, path
		if host != "" {
			in.HostIP = &host
		}
		if bmc != "" {
			in.BMCAddress = &bmc
		}
		write(t, s, func(tx *sql.Tx) (err error) { id, err = s.CreateDevice(ctx, tx, &in, false); return })
		return id
	}
	change := func(id int64, f func(in *model.DeviceInput)) {
		t.Helper()
		d, err := s.GetDevice(ctx, s.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		in := d.DeviceInput
		f(&in)
		write(t, s, func(tx *sql.Tx) error { return s.UpdateDevice(ctx, tx, id, d.Version, &in, false) })
	}
	write(t, s, func(tx *sql.Tx) (err error) {
		if cred, err = s.CreateCredential(ctx, tx, &model.CredentialInput{Name: "jump", Kind: "ssh_password", Username: "jump", Sudo: "none"}); err != nil {
			return err
		}
		jump, err = s.CreateAccessPath(ctx, tx, &model.AccessPathInput{Name: "jump", Hops: []model.Hop{{Host: "10.0.0.1", Port: 22, CredentialID: cred}}})
		return err
	})

	// Read straight until now, over SSH and by its BMC, and from now on by the gateway.
	one := add("one", "10.20.0.4", "https://10.20.1.4", nil)
	seenOn(t, s, "", "10.20.0.4", "10.20.1.4", "one")
	add("never", "10.20.0.5", "", nil)
	change(one, func(in *model.DeviceInput) { in.AccessPathID, in.BMCAccessPathID = &byBusan, &byBusan })
	same(t, "behind the gateway", trusted(t, s, chain(busan)), "10.20.0.4 key of one", "10.20.1.4 pin of one")
	// Its address is another there, and it is the same machine all the same.
	two := add("two", "192.0.2.7", "", nil)
	seenOn(t, s, "", "192.0.2.7", "", "two")
	host := "10.20.0.7"
	change(two, func(in *model.DeviceInput) { in.AccessPathID, in.HostIP, in.SSHPort = &byBusan, &host, 2222 })
	keys, err := s.HostKeysFor(ctx, s.Read(), chain(busan), "10.20.0.7", 2222)
	if err != nil || len(keys) != 1 || string(keys[0].PublicKey) != "key of two" {
		t.Errorf("%+v %v", keys, err)
	}
	if all, err := s.ListHostKeys(ctx, s.Read()); err != nil || !slices.ContainsFunc(all, func(k model.HostKey) bool { return k.Via == chain(busan) && k.Gateway == "Busan" }) {
		t.Errorf("the name of the gateway is not with its keys: %+v %v", all, err)
	}
	// Another address on the same way is as before: the first key there is trusted.
	was := trusted(t, s, chain(busan))
	host = "10.20.0.8"
	change(two, func(in *model.DeviceInput) { in.HostIP = &host })
	same(t, "after another address alone", trusted(t, s, chain(busan)), was...)

	// The machine of the same address in Seoul is another one, whose own key stays, and has no part in it.
	other := add("other", "10.20.0.4", "", &bySeoul)
	seenOn(t, s, chain(seoul), "10.20.0.4", "", "other")
	change(other, func(in *model.DeviceInput) { in.Description = "x" })
	same(t, "in Seoul", trusted(t, s, chain(seoul)), "10.20.0.4 key of other")
	same(t, "and in Busan still", trusted(t, s, chain(busan)), was...)

	// A path with a jump host is given a gateway in front of it: the jump host is held against its key too, and is asked for
	// its password there.
	far := add("far", "10.30.0.4", "10.30.1.4", &jump)
	seenOn(t, s, "", "10.0.0.1", "", "the jump host")
	seenOn(t, s, chain(0, "10.0.0.1:22"), "10.30.0.4", "10.30.1.4", "far")
	seenOn(t, s, chain(0, "10.0.0.1:22"), "10.30.0.99", "", "nobody's")
	p, err := s.GetAccessPath(ctx, s.Read(), jump)
	if err != nil {
		t.Fatal(err)
	}
	in := p.AccessPathInput
	in.GatewayID = &busan
	write(t, s, func(tx *sql.Tx) error { return s.UpdateAccessPath(ctx, tx, jump, p.Version, &in) })
	same(t, "behind both", trusted(t, s, chain(busan, "10.0.0.1:22")), "10.30.0.4 key of far", "10.30.1.4 pin of far")
	if got := trusted(t, s, chain(busan)); !slices.Contains(got, "10.0.0.1 key of the jump host") {
		t.Errorf("the jump host: %q", got)
	}
	// What is known on a way already stays, whatever comes from another.
	change(far, func(in *model.DeviceInput) { in.AccessPathID, in.BMCAccessPathID = nil, nil })
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE host_keys SET public_key = ? WHERE via = '' AND address = '10.30.0.4'", []byte("another"))
		return err
	})
	change(far, func(in *model.DeviceInput) { in.AccessPathID, in.BMCAccessPathID = &jump, &jump })
	if got := trusted(t, s, chain(busan, "10.0.0.1:22")); !slices.Contains(got, "10.30.0.4 key of far") {
		t.Errorf("a key that was trusted there was written over: %q", got)
	}
}

// A path that many devices are reached on is given another way in a few statements, however many they are: nobody else
// writes meanwhile. What is trusted there already stays, for the port that it is of.
func TestPathOfManyDevices(t *testing.T) {
	s := open(t)
	ctx := AsSystem(context.Background(), "test")
	const many = 1200
	var g, path, cred int64
	host := func(i int) string { return "10.20." + itoa(i/250) + "." + itoa(i%250+1) }
	bmc := func(i int) string { return "10.21." + itoa(i/250) + "." + itoa(i%250+1) }
	const was = "10.0.0.1:22"
	began := time.Now()
	write(t, s, func(tx *sql.Tx) (err error) {
		if g, err = s.CreateGateway(ctx, tx, &model.GatewayInput{Name: "Busan"}); err != nil {
			return err
		}
		if cred, err = s.CreateCredential(ctx, tx, &model.CredentialInput{Name: "jump", Kind: "ssh_password", Username: "ops", Sudo: "none"}); err != nil {
			return err
		}
		if path, err = s.CreateAccessPath(ctx, tx, &model.AccessPathInput{Name: "way", Hops: []model.Hop{{Host: "10.0.0.1", Port: 22, CredentialID: cred}}}); err != nil {
			return err
		}
		is := model.Chain(g, []string{was})
		for i := range many {
			// The address of a BMC may be a URL.
			at := bmc(i)
			if i%2 == 1 {
				at = "https://" + at + ":8443"
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO devices (name, kind, status, host_ip, ssh_port, access_path_id, bmc_address, bmc_access_path_id, bmc_protocol, version, created_at, updated_at) VALUES (?, 'server', 'active', ?, 22, ?, ?, ?, 'redfish', 1, 1, 1)",
				"n"+itoa(i), host(i), path, at, path); err != nil {
				return err
			}
			if err := s.TrustHostKey(ctx, tx, was, host(i), 22, "ssh-ed25519", "SHA256:x", []byte("key")); err != nil {
				return err
			}
			if err := s.TrustTLSPin(ctx, tx, was, bmc(i), 443, "aa", "bmc"); err != nil {
				return err
			}
		}
		// Two kinds of key at one address go along together; an address where another is trusted there keeps that one, but
		// for the ports that it says nothing of.
		if err := s.TrustHostKey(ctx, tx, was, host(0), 22, "ssh-rsa", "SHA256:y", []byte("key")); err != nil {
			return err
		}
		if err := s.TrustHostKey(ctx, tx, was, host(1), 2222, "ssh-ed25519", "SHA256:z", []byte("key")); err != nil {
			return err
		}
		if err := s.TrustTLSPin(ctx, tx, is, bmc(1), 443, "bb", "bmc"); err != nil {
			return err
		}
		return s.TrustHostKey(ctx, tx, is, host(1), 22, "ssh-rsa", "SHA256:there", []byte("key"))
	})
	made, began := time.Since(began), time.Now()
	write(t, s, func(tx *sql.Tx) error {
		return s.UpdateAccessPath(ctx, tx, path, 1, &model.AccessPathInput{Name: "way", GatewayID: &g, Hops: []model.Hop{{Host: "10.0.0.1", Port: 22, CredentialID: cred}}})
	})
	// One statement for each address took longer than to make all of this, and one for some hundred of them takes a
	// twentieth of that, on whatever machine this is.
	if took := time.Since(began); took > made/2 {
		t.Errorf("to make them took %s, and to give them another way %s", made, took)
	}
	is := model.Chain(g, []string{was})
	for _, c := range []struct {
		query string
		want  int
	}{
		// 1,199 as they were, both kinds of the first one, and the other port of the second one beside its own.
		{"SELECT count(*) FROM host_keys WHERE via = ?", many - 1 + 1 + 2},
		{"SELECT count(*) FROM host_keys WHERE via = ? AND fingerprint = 'SHA256:there' AND state = 'trusted'", 1},
		{"SELECT count(*) FROM host_keys WHERE via = ? AND port = 22 AND address = '" + host(1) + "'", 1},
		{"SELECT count(*) FROM host_keys WHERE via = ? AND public_key IS NOT NULL AND first_seen_at > 0", many - 1 + 1 + 2},
		{"SELECT count(*) FROM tls_pins WHERE via = ?", many},
		{"SELECT count(*) FROM tls_pins WHERE via = ? AND fingerprint = 'bb'", 1},
	} {
		var n int
		if err := s.Read().QueryRowContext(ctx, c.query, is).Scan(&n); err != nil || n != c.want {
			t.Errorf("%s: %d and not %d (%v)", c.query, n, c.want, err)
		}
	}
}
