// Package pretend makes machines that are not there: an SSH server that says whatever machine it
// is told to be, a BMC that speaks enough Redfish to be recognized, and one that answers the one
// question of IPMI that needs no sign-in. Tests look for them on addresses of the loopback, so
// that nothing is asked of a real network. Nothing in the server uses it.
package pretend

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// Machine is who a pretended machine says it is.
type Machine struct {
	Hostname     string
	Manufacturer string
	Model        string
	Serial       string
	UUID         string
	MAC          string
	// User and Password are the only ones it takes.
	User     string
	Password string
	// Asks has the SSH server take the password as the answer to a question as well, as PAM
	// does.
	Asks bool
	// Banner is what the SSH server calls itself; SSH-2.0-OpenSSH_9.6 when empty.
	Banner string
	// Key is its host key; one is made when it is nil.
	Key ssh.Signer
}

// Listening is a pretended service.
type Listening struct {
	close func()
	mu    sync.Mutex
	tries []string
}

// Close stops it and drops the connections there are.
func (l *Listening) Close() { l.close() }

// Tries are the passwords it was offered, in order, right and wrong.
func (l *Listening) Tries() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.tries...)
}

// offered notes a password and tells whether the machine takes it.
func (l *Listening) offered(m Machine, user, password string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.tries = append(l.tries, password)
	return m.User != "" && user == m.User && password == m.Password
}

// conns keeps the open connections of a service, to close them with it.
type conns struct {
	mu   sync.Mutex
	open map[net.Conn]bool
	gone bool
}

func (c *conns) add(conn net.Conn) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.gone {
		conn.Close()
		return false
	}
	c.open[conn] = true
	return true
}

func (c *conns) drop(conn net.Conn) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.open, conn)
	conn.Close()
}

func (c *conns) closeAll() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gone = true
	for conn := range c.open {
		conn.Close()
	}
}

// NewKey makes a host key.
func NewKey() (ssh.Signer, error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	return ssh.NewSignerFromKey(k)
}

var errNo = errors.New("no")

// SSH serves m at address ("127.0.1.1:22").
func SSH(address string, m Machine) (*Listening, error) {
	if m.Key == nil {
		var err error
		if m.Key, err = NewKey(); err != nil {
			return nil, err
		}
	}
	ln, err := net.Listen("tcp", address)
	if err != nil {
		return nil, err
	}
	all := &conns{open: map[net.Conn]bool{}}
	l := &Listening{close: func() { ln.Close(); all.closeAll() }}
	cfg := &ssh.ServerConfig{
		ServerVersion: m.Banner,
		PasswordCallback: func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
			if l.offered(m, c.User(), string(pw)) {
				return nil, nil
			}
			return nil, errNo
		},
	}
	if cfg.ServerVersion == "" {
		cfg.ServerVersion = "SSH-2.0-OpenSSH_9.6"
	}
	if m.Asks {
		cfg.KeyboardInteractiveCallback = func(c ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			a, err := ask("", "", []string{"Password: "}, []bool{false})
			if err != nil || len(a) != 1 || !l.offered(m, c.User(), a[0]) {
				return nil, errNo
			}
			return nil, nil
		}
	}
	cfg.AddHostKey(m.Key)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			if !all.add(conn) {
				return
			}
			go func() {
				defer all.drop(conn)
				sc, chans, reqs, err := ssh.NewServerConn(conn, cfg)
				if err != nil {
					return
				}
				defer sc.Close()
				go ssh.DiscardRequests(reqs)
				for ch := range chans {
					go serveChannel(ch, m, all)
				}
			}()
		}
	}()
	return l, nil
}

// serveChannel is a session, or a connection onward: every pretended machine is a jump host too.
func serveChannel(nc ssh.NewChannel, m Machine, all *conns) {
	if nc.ChannelType() == "direct-tcpip" {
		var to struct {
			Host string
			Port uint32
			From string
			By   uint32
		}
		if ssh.Unmarshal(nc.ExtraData(), &to) != nil {
			_ = nc.Reject(ssh.ConnectionFailed, "bad request")
			return
		}
		conn, err := net.DialTimeout("tcp", net.JoinHostPort(to.Host, strconv.Itoa(int(to.Port))), 2*time.Second)
		if err != nil {
			_ = nc.Reject(ssh.ConnectionFailed, "Connection refused")
			return
		}
		if !all.add(conn) {
			return
		}
		defer all.drop(conn)
		ch, reqs, err := nc.Accept()
		if err != nil {
			return
		}
		defer ch.Close()
		go ssh.DiscardRequests(reqs)
		done := make(chan struct{}, 2)
		go func() { _, _ = io.Copy(ch, conn); _ = ch.CloseWrite(); done <- struct{}{} }()
		go func() { _, _ = io.Copy(conn, ch); done <- struct{}{} }()
		<-done
		return
	}
	ch, reqs, err := nc.Accept()
	if err != nil {
		return
	}
	defer ch.Close()
	for req := range reqs {
		ok := req.Type == "exec"
		_ = req.Reply(ok, nil)
		if !ok {
			continue
		}
		script, _ := io.ReadAll(ch)
		_, _ = io.WriteString(ch, m.answer(string(script)))
		_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
		return
	}
}

// nonceLine is where a probe script says the word its sections are marked with.
var nonceLine = regexp.MustCompile(`(?m)^DCIMSUM_NONCE=(\w+)$`)

// answer is what the machine prints for a probe script: the sections that say who it is.
func (m Machine) answer(script string) string {
	n := nonceLine.FindStringSubmatch(script)
	if n == nil {
		return ""
	}
	var b strings.Builder
	sec := func(name, code, out string) {
		fmt.Fprintf(&b, "@@dcimsum %s %s %s@@\n%s", name, code, n[1], out)
	}
	sec("probe", "0", fmt.Sprintf("version=1\nuid=0\nuser=%s\nroot=root\ntimeout=timeout 10\ntime=%d\n", m.User, time.Now().Unix()))
	sec("hostname", "0", m.Hostname+"\n")
	sec("os-release", "0", "PRETTY_NAME=\"Example Linux 9\"\nID=example\nVERSION_ID=\"9\"\n")
	dmi := ""
	for _, kv := range [][2]string{{"product_name", m.Model}, {"product_serial", m.Serial}, {"product_uuid", m.UUID}, {"sys_vendor", m.Manufacturer}} {
		if kv[1] != "" {
			dmi += kv[0] + ":" + kv[1] + "\n"
		}
	}
	sec("dmi-id", "0", dmi)
	if m.MAC != "" {
		sec("ip-addr", "0", fmt.Sprintf(`[{"ifindex":2,"ifname":"eno1","flags":["UP"],"mtu":1500,"operstate":"UP","link_type":"ether","address":"%s","addr_info":[]}]`+"\n", m.MAC))
	}
	sec("end", "0", "")
	return b.String()
}

// Redfish serves m's BMC at address over TLS.
func Redfish(address string, m Machine) (*Listening, error) {
	cert, err := selfSigned(m.Hostname + "-bmc")
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", address)
	if err != nil {
		return nil, err
	}
	l := &Listening{}
	answer := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("OData-Version", "4.0")
		w.WriteHeader(status)
		if v != nil {
			_ = json.NewEncoder(w).Encode(v)
		}
	}
	ref := func(id string) map[string]string { return map[string]string{"@odata.id": id} }
	list := func(id string, of ...string) map[string]any {
		members := []map[string]string{}
		for _, x := range of {
			members = append(members, ref(x))
		}
		return map[string]any{"@odata.id": id, "Members": members, "Members@odata.count": len(members)}
	}
	const token = "pretend-token"
	signed := map[string]any{
		"/redfish/v1/Systems": list("/redfish/v1/Systems", "/redfish/v1/Systems/1"),
		"/redfish/v1/Systems/1": map[string]any{"@odata.id": "/redfish/v1/Systems/1", "Id": "1", "SystemType": "Physical",
			"Manufacturer": m.Manufacturer, "Model": m.Model, "SerialNumber": m.Serial, "UUID": m.UUID, "HostName": m.Hostname, "PowerState": "On",
			"Status":           map[string]string{"State": "Enabled", "Health": "OK"},
			"ProcessorSummary": map[string]any{"Count": 2, "Model": "Example CPU"}, "Links": map[string]any{"ManagedBy": []any{ref("/redfish/v1/Managers/1")}}},
		"/redfish/v1/Managers": list("/redfish/v1/Managers", "/redfish/v1/Managers/1"),
		"/redfish/v1/Managers/1": map[string]any{"@odata.id": "/redfish/v1/Managers/1", "Id": "1", "ManagerType": "BMC", "FirmwareVersion": "1.0",
			"EthernetInterfaces": ref("/redfish/v1/Managers/1/EthernetInterfaces")},
		"/redfish/v1/Managers/1/EthernetInterfaces":   list("/redfish/v1/Managers/1/EthernetInterfaces", "/redfish/v1/Managers/1/EthernetInterfaces/1"),
		"/redfish/v1/Managers/1/EthernetInterfaces/1": map[string]any{"@odata.id": "/redfish/v1/Managers/1/EthernetInterfaces/1", "Id": "1", "MACAddress": m.MAC},
		"/redfish/v1/Chassis":                         list("/redfish/v1/Chassis"),
	}
	srv := &http.Server{
		ReadHeaderTimeout: 10 * time.Second,
		// A client that looks and goes is no news.
		ErrorLog:  log.New(io.Discard, "", 0),
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12},
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path := strings.TrimSuffix(r.URL.Path, "/")
			switch {
			case path == "/redfish/v1":
				answer(w, 200, map[string]any{"@odata.id": "/redfish/v1/", "Id": "RootService", "Name": "Root Service", "RedfishVersion": "1.15.0", "Vendor": m.Manufacturer,
					"Systems": ref("/redfish/v1/Systems"), "Managers": ref("/redfish/v1/Managers"), "Chassis": ref("/redfish/v1/Chassis"),
					"SessionService": ref("/redfish/v1/SessionService"), "Links": map[string]any{"Sessions": ref("/redfish/v1/SessionService/Sessions")}})
			case path == "/redfish/v1/SessionService/Sessions" && r.Method == http.MethodPost:
				var in struct{ UserName, Password string }
				_ = json.NewDecoder(r.Body).Decode(&in)
				if !l.offered(m, in.UserName, in.Password) {
					answer(w, 401, map[string]any{"error": map[string]string{"code": "Base.1.0.InsufficientPrivilege"}})
					return
				}
				w.Header().Set("X-Auth-Token", token)
				w.Header().Set("Location", "/redfish/v1/SessionService/Sessions/1")
				answer(w, 201, ref("/redfish/v1/SessionService/Sessions/1"))
			case r.Header.Get("X-Auth-Token") != token:
				answer(w, 401, map[string]any{"error": map[string]string{"code": "Base.1.0.NoValidSession"}})
			case r.Method == http.MethodDelete:
				answer(w, 204, nil)
			case signed[path] != nil:
				answer(w, 200, signed[path])
			default:
				answer(w, 404, map[string]any{"error": map[string]string{"code": "Base.1.0.ResourceMissingAtURI"}})
			}
		}),
	}
	l.close = func() { srv.Close() }
	go func() { _ = srv.ServeTLS(ln, "", "") }()
	return l, nil
}

// selfSigned makes a certificate as a BMC makes its own.
func selfSigned(name string) (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, big.NewInt(1<<62))
	if err != nil {
		return tls.Certificate{}, err
	}
	t := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: name}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(10, 0, 0)}
	der, err := x509.CreateCertificate(rand.Reader, t, t, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}

// IPMI answers at address which ways of signing in a BMC has, and nothing after that.
func IPMI(address string) (*Listening, error) {
	c, err := net.ListenPacket("udp", address)
	if err != nil {
		return nil, err
	}
	go func() {
		buf := make([]byte, 256)
		for {
			_, from, err := c.ReadFrom(buf)
			if err != nil {
				return
			}
			// RMCP with the IPMI class, then Get Channel Authentication Capabilities' answer:
			// channel 1, IPMI 2.0.
			_, _ = c.WriteTo([]byte{
				0x06, 0x00, 0xff, 0x07, 0x00, 0, 0, 0, 0, 0, 0, 0, 0, 0x10,
				0x81, 0x1c, 0x63, 0x20, 0x00, 0x38, 0x00, 0x01, 0x80, 0x04, 0x02, 0, 0, 0, 0, 0x21,
			}, from)
		}
	}()
	return &Listening{close: func() { c.Close() }}, nil
}
