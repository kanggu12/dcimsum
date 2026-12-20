package discover

import (
	"context"
	"encoding/binary"
	"net"
	"testing"

	"github.com/bougou/go-ipmi/pkg/bmc"
	"github.com/bougou/go-ipmi/pkg/clock"
	"github.com/bougou/go-ipmi/pkg/hal/mock"
	"github.com/bougou/go-ipmi/pkg/handlers"
	"github.com/bougou/go-ipmi/pkg/server"
	"github.com/bougou/go-ipmi/pkg/transport/udp"
	"github.com/bougou/go-ipmi/pkg/types"

	"github.com/kanggu12/dcimsum/internal/model"
)

// A BMC whose inventory has a board area without its end mark, which firmware may leave out and the
// machine itself can write. The scan goes on, and the BMC is in it.
func TestScanOfABrokenInventory(t *testing.T) {
	fru := make([]byte, 256)
	fru[0], fru[3] = 1, 1 // header: format 1, the board area at 8
	fru[7] = byte(256 - 2)
	// board area: format 1, 2*8 bytes, English, date, five fields up to the checksum, no end mark
	copy(fru[8:], []byte{1, 2, 0x19, 0, 0, 0, 0xC2, 'a', 'a', 0xC2, 'b', 'b', 0xC0, 0xC0, 0xC0, 0})
	reg := handlers.NewRegistry()
	handlers.RegisterAllHandlers(reg)
	reg.RegisterFunc(types.CommandGetFRUInventoryAreaInfo, func(context.Context, *handlers.HandlerContext, []byte) ([]byte, types.CompletionCode, error) {
		return []byte{byte(len(fru) & 255), byte(len(fru) >> 8), 0}, types.CodeOK, nil
	})
	reg.RegisterFunc(types.CommandReadFRUData, func(_ context.Context, _ *handlers.HandlerContext, b []byte) ([]byte, types.CompletionCode, error) {
		at, n := int(binary.LittleEndian.Uint16(b[1:])), int(b[3])
		end := min(at+n, len(fru))
		return append([]byte{byte(end - at)}, fru[at:end]...), types.CodeOK, nil
	})
	b := bmc.New(bmc.DeviceInfo{IPMIVersion: 0x20}, [16]byte{1}, mock.New(), bmc.WithClock(clock.Real))
	user, err := b.Users.Add(2, "admin")
	if err != nil {
		t.Fatal(err)
	}
	user.SetPassword([]byte("right"))
	user.Enabled = true
	user.ChannelAccess[1] = bmc.UserChannelAccess{MaxPrivilege: bmc.PrivilegeLevelAdministrator, Enabled: true}
	pc, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 1, 3), Port: ipmiPort})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	srv := server.NewServer(b, udp.Wrap(pc), server.WithHandlerRegistry(reg))
	go func() { _ = srv.Serve(context.Background()) }()

	l := newLab(t)
	r := l.scan(model.ScanInput{Targets: "127.0.1.3", BMC: true, BMCCredentialID: l.cred("board", "bmc", "admin", "right")})
	if r.Scan.State != "done" || len(r.Machines) != 1 || r.Machines[0].BMC == nil || r.Machines[0].BMC.SignIn != model.SignInOK {
		t.Errorf("%+v: %+v", r.Scan, r.Machines)
	}
}
