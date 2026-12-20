package drift

import "testing"

// TestIBPortKey: the port of an InfiniBand switch is a number on the fabric, and people write it in
// several ways.
func TestIBPortKey(t *testing.T) {
	for _, same := range [][]string{
		{"5", "05", "Port 5", "port5", "IB1/5", "ib1/5", "1/5", "IB5", "IB1/3/1"},
		{"6", "IB1/3/2", "1/3/2"},
		{"L04/7", "l04/7", "L04/U1/7"},
	} {
		for _, s := range same {
			if got, want := IBPortKey(s), IBPortKey(same[0]); got != want {
				t.Errorf("%s is %s, want %s as %s", s, got, want, same[0])
			}
		}
	}
	for _, apart := range [][2]string{{"5", "6"}, {"IB1/5", "IB2/5"}, {"L04/7", "L05/7"}, {"L04/7", "7"}, {"mlx5_0/1", "1"}, {"Ethernet5", "5"}} {
		if IBPortKey(apart[0]) == IBPortKey(apart[1]) {
			t.Errorf("%s and %s are one", apart[0], apart[1])
		}
	}
	// An adapter by itself is its first port, and an Ethernet port is none of this.
	if !SamePort("mlx5_0", "mlx5_0/1") || SamePort("mlx5_0", "mlx5_0/2") || SamePort("mlx5_0", "mlx5_1") || SamePort("1/5", "5") {
		t.Error("the port of an adapter")
	}
}

// TestInfiniBandPeer: only a neighbor seen over InfiniBand may have its port written another way.
func TestInfiniBandPeer(t *testing.T) {
	c := Cable{LocalPort: "mlx5_0", PeerNames: []string{"ib-sw1"}, PeerPort: "IB1/5"}
	n := Neighbor{LocalPort: "mlx5_0/1", SystemName: "ib-sw1", PortID: "5"}
	if PeerMatches(c, n) {
		t.Error("an Ethernet port 5 is IB1/5")
	}
	if n.InfiniBand = true; !PeerMatches(c, n) {
		t.Error("port 5 of the fabric is not IB1/5")
	}
	if n.PortID = "15"; PeerMatches(c, n) {
		t.Error("port 15 is IB1/5")
	}
	// The other end of a cable between two machines, by the adapter's name for the port.
	c = Cable{LocalPort: "ib0", PeerNames: []string{"gpu02"}, PeerPort: "ib0", PeerAlias: "mlx5_0/1"}
	if !PeerMatches(c, Neighbor{SystemName: "gpu02", PortID: "mlx5_0/1", InfiniBand: true}) {
		t.Error("the adapter's name is not its interface")
	}
}
