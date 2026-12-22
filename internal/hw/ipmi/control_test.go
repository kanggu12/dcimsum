package ipmi

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	simbmc "github.com/bougou/go-ipmi/pkg/bmc"
	"github.com/bougou/go-ipmi/pkg/hal/mock"
	"github.com/bougou/go-ipmi/pkg/handlers"
	"github.com/bougou/go-ipmi/pkg/server"
	"github.com/bougou/go-ipmi/pkg/transport/udp"
	"github.com/bougou/go-ipmi/pkg/types"
	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/udptest"
)

// sim is a BMC on this machine's loopback: the IPMI library's own server on a chassis that
// exists in memory.
type sim struct {
	t    *testing.T
	addr string
	mu   sync.Mutex
	// got are the commands it was given, by name, and say what it answers instead of doing
	// them.
	got map[string]int
	say map[string]types.CompletionCode
	// deaf has it do a command and lose the answer.
	deaf map[string]bool
	// answer is what it answers a command with in the place of its own.
	answer map[string][]byte
	// stop takes it away.
	stop func()
}

// newSim starts one whose account has a privilege.
func newSim(t *testing.T, priv uint8) *sim {
	t.Helper()
	return newSimOn(t, priv, mock.New())
}

// newSimOn is the same on a chassis of the test's, with options of the server.
func newSimOn(t *testing.T, priv uint8, chassis *mock.HAL, opts ...server.ServerOption) *sim {
	t.Helper()
	var guid [16]byte
	copy(guid[:], "dcimsum-test-bmc")
	b := simbmc.New(simbmc.DeviceInfo{DeviceID: 32, IPMIVersion: 0x20}, guid, chassis)
	u, err := b.Users.Add(2, "labadmin")
	if err != nil {
		t.Fatal(err)
	}
	u.SetPassword([]byte("Lab-Ipmi-Pass1"))
	u.Enabled = true
	access := u.ChannelAccess[1]
	access.Enabled = true
	switch priv {
	case 2:
		access.MaxPrivilege = simbmc.PrivilegeLevelUser
	case 3:
		access.MaxPrivilege = simbmc.PrivilegeLevelOperator
	default:
		access.MaxPrivilege = simbmc.PrivilegeLevelAdministrator
	}
	u.ChannelAccess[1] = access
	s := &sim{t: t, got: map[string]int{}, say: map[string]types.CompletionCode{}, deaf: map[string]bool{}, answer: map[string][]byte{}}
	reg := handlers.NewRegistry()
	reg.Use(func(next handlers.Handler) handlers.Handler {
		return handlers.HandlerFunc(func(ctx context.Context, h *handlers.HandlerContext, req []byte) ([]byte, types.CompletionCode, error) {
			name := h.Command.Name
			s.mu.Lock()
			s.got[name]++
			cc, refuse := s.say[name]
			deaf, answer := s.deaf[name], s.answer[name]
			s.mu.Unlock()
			if refuse {
				return nil, cc, nil
			}
			if answer != nil {
				return answer, types.CodeOK, nil
			}
			out, cc, err := next.Handle(ctx, h, req)
			if deaf {
				// Longer than a request waits for its answer.
				time.Sleep(exchangeTimeout + 500*time.Millisecond)
			}
			return out, cc, err
		})
	})
	handlers.RegisterAllHandlers(reg)
	pc := udptest.Listen(t)
	srv := server.NewServer(b, udp.Wrap(pc), append([]server.ServerOption{server.WithHandlerRegistry(reg)}, opts...)...)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = srv.Serve(ctx) }()
	s.stop = sync.OnceFunc(func() { cancel(); _ = srv.Close(); <-done })
	t.Cleanup(s.stop)
	s.addr = pc.LocalAddr().String()
	return s
}

func (s *sim) target() collect.BMCTarget {
	return collect.BMCTarget{Name: "sim", Address: s.addr, Protocol: "ipmi", Username: "labadmin", Password: "Lab-Ipmi-Pass1"}
}

func (s *sim) count(c types.Command) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.got[c.Name]
}

func (s *sim) set(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
}

// open signs in for an order.
func (s *sim) open(o collect.Order) *Session {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ses, err := New(nil).Open(ctx, s.target(), o)
	if err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(func() { ses.Close(context.Background()) })
	return ses
}

func state(t *testing.T, s *Session) *collect.BMCState {
	t.Helper()
	st, err := s.State(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// The whole way: off, on, what to start from, and the light, each read back from the BMC.
func TestOrders(t *testing.T) {
	b := newSim(t, 4)
	s := b.open(collect.Order{Action: collect.OrderForceOff})
	ctx := context.Background()
	send := func(o collect.Order) {
		t.Helper()
		if err := s.Send(ctx, o); err != nil {
			t.Fatalf("%+v: %v", o, err)
		}
	}
	send(collect.Order{Action: collect.OrderForceOff})
	// This BMC refuses to read the boot flags before they were ever set: nothing is said of them
	// then, and the rest is read all the same.
	if st := state(t, s); st.Power != collect.PowerOff || st.BootDevice != "" {
		t.Fatalf("after turning off: %+v", st)
	}
	send(collect.Order{Action: collect.OrderOn})
	if st := state(t, s); st.Power != collect.PowerOn {
		t.Fatalf("after turning on: %+v", st)
	}
	for _, dev := range collect.BootDevices {
		for _, always := range []bool{false, true} {
			send(collect.Order{Action: collect.OrderBoot, Device: dev, Always: always})
			// No override is neither for once nor for always.
			if st := state(t, s); st.BootDevice != dev || st.BootAlways != (always && dev != collect.BootNone) {
				t.Errorf("boot %s always %v: the BMC says %s always %v", dev, always, st.BootDevice, st.BootAlways)
			}
		}
	}
	send(collect.Order{Action: collect.OrderIdentifyOn})
	send(collect.Order{Action: collect.OrderIdentifyOff})
	send(collect.Order{Action: collect.OrderShutdown})
	send(collect.Order{Action: collect.OrderForceRestart})
	if err := s.Send(ctx, collect.Order{Action: collect.OrderRestart}); collect.ClassOf(err) != collect.Unsupported {
		t.Errorf("a restart that asks the operating system: %v", err)
	}
}

// An order whose answer is lost is not given twice, as a second reset is another reset; one that
// does nothing the second time is. Either way the caller hears that it may have been carried out.
func TestLostAnswer(t *testing.T) {
	for _, c := range []struct {
		order string
		times int
	}{{collect.OrderForceRestart, 1}, {collect.OrderShutdown, 1}, {collect.OrderForceOff, retries + 1}} {
		t.Run(c.order, func(t *testing.T) {
			t.Parallel()
			b := newSim(t, 4)
			s := b.open(collect.Order{Action: c.order})
			b.set(func() { b.deaf[types.CommandChassisControl.Name] = true })
			err := s.Send(context.Background(), collect.Order{Action: c.order})
			if !errors.Is(err, collect.ErrUnanswered) || collect.ClassOf(err) != collect.Timeout {
				t.Errorf("got %v", err)
			}
			if n := b.count(types.CommandChassisControl); n != c.times {
				t.Errorf("sent %d times, want %d", n, c.times)
			}
		})
	}
}

// What a BMC says no with becomes a class the pages have words for.
func TestRefusals(t *testing.T) {
	for cc, class := range map[types.CompletionCode]string{
		types.CodeInvalidCommand:        collect.Unsupported,
		types.CodeInsufficientPrivilege: collect.Permission,
		types.CodeNotSupported:          collect.Refused, // not in the state it is in
	} {
		b := newSim(t, 4)
		s := b.open(collect.Order{Action: collect.OrderOn})
		b.set(func() { b.say[types.CommandChassisControl.Name] = cc })
		err := s.Send(context.Background(), collect.Order{Action: collect.OrderOn})
		if collect.ClassOf(err) != class || errors.Is(err, collect.ErrUnanswered) {
			t.Errorf("%#x: %v, want class %s", uint8(cc), err, class)
		}
		if n := b.count(types.CommandChassisControl); n != 1 {
			t.Errorf("%#x: an order that was refused was sent %d times", uint8(cc), n)
		}
	}
}

// An account that may only look signs in to read, and is told what it lacks when it wants more:
// its password was right, so this must not count as a refused sign-in.
func TestPrivileges(t *testing.T) {
	ctx := context.Background()
	b := newSim(t, 2)
	b.open(collect.Order{})
	if _, err := New(nil).Open(ctx, b.target(), collect.Order{Action: collect.OrderOn}); collect.ClassOf(err) != collect.Permission {
		t.Errorf("a user turning on: %v", err)
	}
	b = newSim(t, 3)
	b.open(collect.Order{Action: collect.OrderOn})
	if _, err := New(nil).Open(ctx, b.target(), collect.Order{Action: collect.OrderBMCRestart}); collect.ClassOf(err) != collect.Permission {
		t.Errorf("an operator restarting the BMC: %v", err)
	}
	tg := b.target()
	tg.Password = "wrong"
	if _, err := New(nil).Open(ctx, tg, collect.Order{Action: collect.OrderOn}); collect.ClassOf(err) != collect.AuthFailed {
		t.Errorf("a wrong password: %v", err)
	}
}

// Whether a BMC answers is asked without an account.
func TestAnswers(t *testing.T) {
	b := newSim(t, 4)
	tg := b.target()
	tg.Password = "wrong"
	if !New(nil).Answers(context.Background(), tg) {
		t.Error("a BMC that answers was not heard")
	}
	// A port nobody listens on says so at once.
	pc := udptest.Listen(t)
	tg.Address = pc.LocalAddr().String()
	pc.Close()
	if New(nil).Answers(context.Background(), tg) {
		t.Error("a closed port answered")
	}
}
