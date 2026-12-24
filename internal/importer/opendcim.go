package importer

// Reading an openDCIM: one read of its REST API (openDCIM 26.01 and 26.02, /api/v1), turned into a dcimsum
// file that is previewed and imported as any other. What the objects become is said in
// opendcim_convert.go.
//
// openDCIM's API has no pages: each list comes whole in one answer. Ports are read device by
// device, a few devices at a time, as the API has no list of every port.

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kanggu12/dcimsum/internal/bound"
	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/outbound"
)

// The ways openDCIM lets its API in.
const (
	// OpenDCIMKey sends a user's API key in the UserID and APIKey headers: openDCIM signs people in
	// itself (LDAP, Active Directory, SAML or OIDC) and its API takes their keys.
	OpenDCIMKey = "key"
	// OpenDCIMBasic sends a user name and password with HTTP basic sign-in: the web server in front
	// of openDCIM signs people in (openDCIM's default, AUTHENTICATION Apache).
	OpenDCIMBasic = "basic"
)

// OpenDCIMSource is where an openDCIM is and how to read it.
type OpenDCIMSource struct {
	// URL is the address openDCIM's pages open at, https://dcim.example.net or with the path it is
	// served under. /api and anything after it is dropped.
	URL string
	// Auth is OpenDCIMKey or OpenDCIMBasic.
	Auth string
	// User is the openDCIM user (key) or the web server's user (basic).
	User string
	// Secret is the user's API key (key) or password (basic).
	Secret string
	// InsecureTLS reads an openDCIM whose certificate cannot be verified, such as a self-signed one.
	InsecureTLS bool
	// CA is the authority that signed its certificate, or that certificate itself, in PEM. Empty
	// trusts those that the system does.
	CA string
	// ThisHost lets openDCIM be on the server itself.
	ThisHost bool
	// Weights is the unit openDCIM keeps weights in, lb or kg: a setting of openDCIM's ("Measurement
	// units") that its API does not show. Empty is lb, openDCIM's default.
	Weights string
	// Timeout bounds each request; zero is two minutes. The context bounds the whole read.
	Timeout time.Duration
	// Workers is how many devices' ports are read at once; zero is 4.
	Workers int
	// Attributes are the labels of the custom attributes to read, and Fields the custom fields there are here, which
	// they go into (opendcim_fields.go).
	Attributes []string
	Fields     []model.CustomField
}

// OpenDCIMRead is what one read of an openDCIM gave.
type OpenDCIMRead struct {
	// Document is what can be carried over, as a dcimsum file.
	Document *Document
	// Problems are the openDCIM objects that cannot be carried over; they are not in Document.
	Problems []Problem
	// Notes are the changes made on the way.
	Notes []Note
	// Counts are how many objects of each kind openDCIM has.
	Counts map[string]int
}

// OpenDCIMError is an openDCIM that cannot be read. Field is the input to fix: url, auth, user,
// secret or ca. Class is why, as collection names it, protocol when it is empty.
type OpenDCIMError struct {
	Field string
	Msg   string
	Class string
}

func (e *OpenDCIMError) Error() string { return e.Msg }

// OpenDCIMClassOf is why an openDCIM could not be read.
func OpenDCIMClassOf(err error) string {
	var oe *OpenDCIMError
	switch {
	case errors.As(err, &oe):
		return cmp.Or(oe.Class, collect.Protocol)
	case errors.Is(err, context.DeadlineExceeded):
		return collect.Timeout
	}
	return collect.Internal
}

// Limits of one read.
const (
	// opendcimTimeout is the default bound of one request: openDCIM builds a whole list in one
	// answer, and the list of ten thousand devices takes PHP some seconds.
	opendcimTimeout = 2 * time.Minute
	// maxOpenDCIMDevices bounds the devices whose ports are read, one request or two each.
	maxOpenDCIMDevices = 200000
	// opendcimWorkers is how many devices' ports are read at once by default: enough to be quick,
	// few enough for the PHP workers of a small openDCIM to answer its people too.
	opendcimWorkers = 4
)

// The bounds of one answer. They are variables so that a test can reach them with a small answer.
var (
	// maxOpenDCIMAnswer bounds one answer: the list of a hundred thousand devices with the fields
	// asked for is some 60 MB.
	maxOpenDCIMAnswer int64 = 96 << 20
	// maxOpenDCIMItems bounds the objects and the values in lists of one answer, counted before
	// anything is made of it.
	maxOpenDCIMItems = 4000000
)

// ReadOpenDCIM reads an openDCIM and turns what it has into a dcimsum file.
func ReadOpenDCIM(ctx context.Context, src OpenDCIMSource) (*OpenDCIMRead, error) {
	c, err := newOpenDCIMClient(src)
	if err != nil {
		return nil, err
	}
	data, err := c.fetch(ctx)
	if err != nil {
		return nil, err
	}
	return data.convert(), nil
}

// TryOpenDCIM signs in to an openDCIM and reads its list of data centers, which every user who can
// read anything can read: whether the address, the sign-in and the key or password are right, in one
// request. It answers how many data centers there are.
func TryOpenDCIM(ctx context.Context, src OpenDCIMSource) (int, error) {
	c, err := newOpenDCIMClient(src)
	if err != nil {
		return 0, err
	}
	// The client's own timeout bounds the one request.
	dcs, err := odList[odDataCenter](ctx, c, "datacenter", url.Values{"attributes": {dcAttributes}}, "datacenter")
	return len(dcs), err
}

// opendcimClient talks to one openDCIM.
type opendcimClient struct {
	// origin is the scheme and host every request goes to, base the same as a URL, and prefix the
	// path openDCIM is served under ("" or "/dcim").
	origin  string
	base    url.URL
	prefix  string
	auth    string
	user    string
	secret  string
	weights string
	workers int
	// attributes are the labels of the custom attributes to ask for, and custom the fields they go into.
	attributes []string
	custom     []model.CustomField
	http       *http.Client
}

func newOpenDCIMClient(src OpenDCIMSource) (*opendcimClient, error) {
	u, prefix, err := opendcimAddress(src.URL, src.ThisHost)
	if err != nil {
		return nil, err
	}
	if src.Auth != OpenDCIMKey && src.Auth != OpenDCIMBasic {
		return nil, &OpenDCIMError{Field: "auth", Class: collect.NotConfigured, Msg: fmt.Sprintf("%q is no way to sign in to openDCIM; it is key (a user's API key) or basic (the web server's user name and password)", src.Auth)}
	}
	user, secret := strings.TrimSpace(src.User), strings.TrimSpace(src.Secret)
	if user == "" {
		return nil, &OpenDCIMError{Field: "user", Class: collect.NotConfigured, Msg: "no openDCIM user given"}
	}
	if secret == "" {
		what := "API key; make one in openDCIM on the user's page, with Generate new key"
		if src.Auth == OpenDCIMBasic {
			what = "password"
		}
		return nil, &OpenDCIMError{Field: "secret", Class: collect.NotConfigured, Msg: "no " + what + " given"}
	}
	weights := cmp.Or(src.Weights, "lb")
	if weights != "lb" && weights != "kg" {
		return nil, &OpenDCIMError{Field: "weights", Class: collect.NotConfigured, Msg: fmt.Sprintf("%q is no unit of weight openDCIM keeps; it is lb or kg", src.Weights)}
	}
	ca := outbound.PEM(src.CA)
	conf, err := outbound.Trust(ca, u.Hostname())
	if err != nil {
		return nil, &OpenDCIMError{Field: "ca", Class: collect.NotConfigured, Msg: err.Error()}
	}
	if ca != "" {
		// What is trusted may be the server's own certificate, made by itself.
		conf = outbound.Pinned(conf, ca, u.Hostname())
	}
	tr := outbound.Transport(conf, src.ThisHost)
	// One read is many requests to the same place.
	tr.DisableKeepAlives, tr.IdleConnTimeout = false, 30*time.Second
	if src.InsecureTLS {
		// Only when the caller asked: an openDCIM with a self-signed certificate is common inside a
		// server room, and the key then goes to whoever answers at that address.
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}
	timeout := src.Timeout
	if timeout <= 0 {
		timeout = opendcimTimeout
	}
	workers := src.Workers
	if workers <= 0 {
		workers = opendcimWorkers
	}
	return &opendcimClient{origin: u.Scheme + "://" + u.Host, base: url.URL{Scheme: u.Scheme, Host: u.Host}, prefix: prefix,
		auth: src.Auth, user: user, secret: secret, weights: weights, workers: workers, attributes: src.attributes(), custom: src.Fields,
		// A redirect is followed only to the same scheme, host and port, as for NetBox: the key or
		// password goes with every request.
		http: &http.Client{Transport: tr, Timeout: timeout, CheckRedirect: sameOrigin}}, nil
}

// opendcimAddress reads the address of an openDCIM: its scheme and host, and the path it is
// served under.
func opendcimAddress(address string, thisHost bool) (*url.URL, string, error) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, "", &OpenDCIMError{Field: "url", Class: collect.NotConfigured, Msg: fmt.Sprintf("%q is not an openDCIM address like https://dcim.example.net", address)}
	}
	// What people paste is often a page they had open: keep the path openDCIM is served under and
	// drop /api and what follows it, and a page's file name (index.php, cabnavigator.php).
	prefix := strings.TrimRight(u.Path, "/")
	if i := strings.Index(prefix+"/", "/api/"); i >= 0 {
		prefix = prefix[:i]
	}
	if i := strings.LastIndex(prefix, "/"); i >= 0 && strings.HasSuffix(prefix, ".php") {
		prefix = prefix[:i]
	}
	if err := outbound.CheckHost(u.Hostname(), thisHost); err != nil {
		msg := err.Error()
		if outbound.CheckHost(u.Hostname(), true) == nil {
			msg += " unless it is started with --allow-this-host"
		}
		return nil, "", &OpenDCIMError{Field: "url", Class: collect.NotConfigured, Msg: msg}
	}
	return u, prefix, nil
}

// CheckOpenDCIMURL is the address of an openDCIM as it is kept, or why it cannot be one. A user
// name and a password in it are refused: they would be shown with it.
func CheckOpenDCIMURL(address string, thisHost bool) (string, error) {
	u, prefix, err := opendcimAddress(address, thisHost)
	if err != nil {
		return "", err
	}
	if u.User != nil {
		return "", &OpenDCIMError{Field: "url", Class: collect.NotConfigured, Msg: "the address has a user name in it; give the user apart"}
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host) + prefix, nil
}

// where is openDCIM's address for messages, without anything a person did not type.
func (c *opendcimClient) where() string { return c.origin + c.prefix }

// told is a text that came from outside, for a message: without the secret, which an error can
// repeat, and no longer than a reason is.
func (c *opendcimClient) told(s string) string { return bound.Text(s, 500, c.secret) }

// The words openDCIM answers with when it does not let a request in. Its API writes "Access
// Denied" as text, with status 200, for a user and key it does not know. Signing in left to the web
// server that let the request in without a user, it writes a page saying it needs one.
var (
	accessDenied = []byte("Access Denied")
	noSignIn     = []byte("You must have some form of Authentication enabled")
)

// get reads one answer of the API, at a path under /api/v1 with a query, and puts the value of
// its field name into out.
func (c *opendcimClient) get(ctx context.Context, path string, query url.Values, name string, out any) error {
	u := c.base
	// The path is put together field by field, the scheme and host always the origin's.
	u.Path = c.prefix + "/api/v1/" + path
	u.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return &OpenDCIMError{Field: "url", Msg: fmt.Sprintf("%s is not an address a request can go to: %s", c.where(), c.told(err.Error()))}
	}
	if c.auth == OpenDCIMKey {
		// openDCIM reads these two headers in its API's sign-in (api/v1/index.php).
		req.Header.Set("UserID", c.user)
		req.Header.Set("APIKey", c.secret)
	} else {
		req.SetBasicAuth(c.user, c.secret)
	}
	req.Header.Set("Accept", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		// The read was stopped from outside (the caller went away, or its time ran out): that is
		// not the address's fault.
		if ctx.Err() != nil {
			return ctx.Err()
		}
		class, why := collect.OfWeb(err)
		return &OpenDCIMError{Field: "url", Class: class, Msg: fmt.Sprintf("openDCIM at %s cannot be read: %s", c.where(), c.told(why))}
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxOpenDCIMAnswer+1))
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &OpenDCIMError{Field: "url", Msg: fmt.Sprintf("the answer of openDCIM at %s to /%s was cut off: %s", c.where(), path, c.told(err.Error()))}
	}
	if int64(len(body)) > maxOpenDCIMAnswer {
		return &OpenDCIMError{Field: "url", Msg: fmt.Sprintf("openDCIM at %s sent more than %d MB for /%s", c.where(), maxOpenDCIMAnswer>>20, path)}
	}
	if err := c.refused(res, body); err != nil {
		return err
	}
	switch {
	case res.StatusCode == http.StatusNotFound:
		return &OpenDCIMError{Field: "url", Msg: fmt.Sprintf("%s has no /api/v1/%s; give the address openDCIM's pages open at", c.where(), path)}
	case res.StatusCode >= 300:
		return &OpenDCIMError{Field: "url", Msg: fmt.Sprintf("openDCIM at %s answered %s to /%s%s", c.where(), c.told(res.Status), path, c.message(body))}
	}
	if bound.Items(body, maxOpenDCIMItems+1) > maxOpenDCIMItems {
		return &OpenDCIMError{Field: "url", Msg: fmt.Sprintf("openDCIM at %s sent more than %d values for /%s", c.where(), maxOpenDCIMItems, path)}
	}
	// Every answer of the API is an object with error, errorcode and the field of what was asked.
	var answer map[string]json.RawMessage
	if err := json.Unmarshal(body, &answer); err != nil || answer["errorcode"] == nil {
		// A sign-in page or a proxy's error page instead of JSON: the address is not the API's.
		return &OpenDCIMError{Field: "url", Msg: fmt.Sprintf("%s does not answer as openDCIM's API does (/api/v1/%s is not openDCIM's JSON); give the address openDCIM's pages open at", c.where(), path)}
	}
	var failed bool
	if json.Unmarshal(answer["error"], &failed) == nil && failed {
		return &OpenDCIMError{Field: "url", Msg: fmt.Sprintf("openDCIM at %s refused /%s%s", c.where(), path, c.message(body))}
	}
	value, ok := answer[name]
	if !ok {
		return &OpenDCIMError{Field: "url", Msg: fmt.Sprintf("openDCIM at %s answered /%s without %s", c.where(), path, name)}
	}
	if err := json.Unmarshal(value, out); err != nil {
		return &OpenDCIMError{Field: "url", Msg: fmt.Sprintf("openDCIM at %s answered /%s with %s of another form than openDCIM 26.01's: %s", c.where(), path, name, c.told(err.Error()))}
	}
	return nil
}

// refused is the error of an answer that says the request was not let in, nil for any other.
func (c *opendcimClient) refused(res *http.Response, body []byte) error {
	text := bytes.TrimSpace(body)
	switch {
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		// The web server's sign-in (401), or openDCIM's own answer to a user without the right.
		if c.auth == OpenDCIMKey {
			return &OpenDCIMError{Field: "auth", Class: collect.AuthFailed, Msg: fmt.Sprintf("openDCIM at %s answered %s: the web server in front of it asks for a user name and password; sign in with them instead of an API key",
				c.where(), c.told(res.Status))}
		}
		return &OpenDCIMError{Field: "secret", Class: collect.AuthFailed, Msg: fmt.Sprintf("openDCIM at %s refused the user name and password (%s)%s; give a user who can read the whole inventory",
			c.where(), c.told(res.Status), c.message(body))}
	case bytes.Equal(text, accessDenied):
		if c.auth == OpenDCIMBasic {
			return &OpenDCIMError{Field: "auth", Class: collect.AuthFailed, Msg: fmt.Sprintf("openDCIM at %s answered Access Denied: it signs people in itself, and its API takes a user's API key; sign in with the key", c.where())}
		}
		return &OpenDCIMError{Field: "secret", Class: collect.AuthFailed, Msg: fmt.Sprintf("openDCIM at %s refused the user and API key (Access Denied); give the user's current key, from the user's page in openDCIM", c.where())}
	case bytes.Contains(text, noSignIn):
		if c.auth == OpenDCIMKey {
			return &OpenDCIMError{Field: "auth", Class: collect.AuthFailed, Msg: fmt.Sprintf("openDCIM at %s leaves signing in to the web server, and its API takes no API key; sign in with the web server's user name and password", c.where())}
		}
		return &OpenDCIMError{Field: "url", Class: collect.NotConfigured, Msg: fmt.Sprintf("openDCIM at %s leaves signing in to the web server, and the web server let the request in without a user; set it to ask for one", c.where())}
	}
	return nil
}

// message is openDCIM's own reason in an answer, as ": reason", or nothing.
func (c *opendcimClient) message(body []byte) string {
	var p struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &p) != nil || p.Message == "" {
		return ""
	}
	return ": " + c.told(strings.TrimSuffix(p.Message, "."))
}

// listOf reads a list of the API. openDCIM writes some lists as JSON arrays and others as objects
// keyed by id (zones, rows, colours, connectors), and a device's ports keyed by port number, or as
// [] when there are none; all come back as a slice, in the order of their keys for an object.
func listOf[T any](raw json.RawMessage) ([]T, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, nil
	}
	if raw[0] == '[' {
		var out []T
		err := json.Unmarshal(raw, &out)
		return out, err
	}
	var byKey map[string]T
	if err := json.Unmarshal(raw, &byKey); err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(byKey))
	for k := range byKey {
		keys = append(keys, k)
	}
	// The keys are numbers; a key that is not one goes after them, in the order of its text.
	sort.Slice(keys, func(i, j int) bool {
		a, aerr := strconv.ParseInt(keys[i], 10, 64)
		b, berr := strconv.ParseInt(keys[j], 10, 64)
		if aerr == nil && berr == nil {
			return a < b
		}
		if (aerr == nil) != (berr == nil) {
			return aerr == nil
		}
		return keys[i] < keys[j]
	})
	out := make([]T, 0, len(keys))
	for _, k := range keys {
		out = append(out, byKey[k])
	}
	return out, nil
}

// odList reads a list of the API, by path, query and the answer's field.
func odList[T any](ctx context.Context, c *opendcimClient, path string, query url.Values, name string) ([]T, error) {
	var raw json.RawMessage
	if err := c.get(ctx, path, query, name, &raw); err != nil {
		return nil, err
	}
	out, err := listOf[T](raw)
	if err != nil {
		return nil, &OpenDCIMError{Field: "url", Msg: fmt.Sprintf("openDCIM at %s answered /%s with %s of another form than openDCIM 26.01's: %s", c.where(), path, name, c.told(err.Error()))}
	}
	return out, nil
}

// The fields asked for, by list: those the import reads. Asking for them by name keeps a device's
// SNMP community and passwords, which the device list has otherwise, out of the answer. A panel's
// Map fields are where it is on the drawing of a data center, which says the room it hangs in.
const (
	dcAttributes       = "DataCenterID,Name,DeliveryAddress"
	cabinetAttributes  = "CabinetID,DataCenterID,Location,ZoneID,CabRowID,CabinetHeight,Model,MaxKW,MaxWeight,MapX1,MapY1,MapX2,MapY2,FrontEdge,Notes,U1Position"
	templateAttributes = "TemplateID,ManufacturerID,Model,Height,Weight,DeviceType,ChassisSlots,RearChassisSlots"
	deviceAttributes   = "DeviceID,Label,SerialNo,AssetTag,PrimaryIP,Cabinet,Position,Height,Ports,PowerSupplyCount,TemplateID,DeviceType,ChassisSlots,RearChassisSlots,ParentDevice," +
		"Notes,Status,HalfDepth,BackSide,Weight,MfgDate,InstallDate,WarrantyCo,WarrantyExpire,PanelID,PanelPole,BreakerSize,InputAmperage,PanelID2,PanelPole2"
	panelAttributes = "PanelID,PanelLabel,NumberOfPoles,MainBreakerSize,PanelVoltage,NumberScheme,ParentPanelID,ParentBreakerName,MapDataCenterID,MapX1,MapX2,MapY1,MapY2"
)

// opendcimData is everything one read got.
type opendcimData struct {
	weights     string
	dcs         []odDataCenter
	zones       []odZone
	rows        []odRow
	cabinets    []odCabinet
	makers      []odManufacturer
	templates   []odTemplate
	devices     []odDevice
	panels      []odPanel
	colors      []odColor
	connectors  []odConnector
	ports       map[int64][]odPort
	powerPorts  map[int64][]odPowerPort
	powerRead   map[int64]bool
	portCount   int
	outletCount int
	// attributes are the labels of the custom attributes that were asked for, values those of each device, and custom
	// the fields there are here.
	attributes []string
	values     map[int64]map[string]string
	custom     []model.CustomField
}

// fetch reads every list, then the ports of the devices that have any.
func (c *opendcimClient) fetch(ctx context.Context) (*opendcimData, error) {
	d := &opendcimData{weights: c.weights, ports: map[int64][]odPort{}, powerPorts: map[int64][]odPowerPort{}, powerRead: map[int64]bool{}}
	attrs := func(a string) url.Values { return url.Values{"attributes": {a}} }
	var err error
	// The data centers first: every user who is signed in may list them, so a refusal here is
	// the sign-in's, and a wrong address shows before anything else is asked.
	if d.dcs, err = odList[odDataCenter](ctx, c, "datacenter", attrs(dcAttributes), "datacenter"); err != nil {
		return nil, err
	}
	// Zones, rows and manufacturers take no attributes: their routes read every query field as a
	// field to search by.
	if d.zones, err = odList[odZone](ctx, c, "zone", nil, "zone"); err != nil {
		return nil, err
	}
	if d.rows, err = odList[odRow](ctx, c, "cabrow", nil, "cabrow"); err != nil {
		return nil, err
	}
	if d.cabinets, err = odList[odCabinet](ctx, c, "cabinet", attrs(cabinetAttributes), "cabinet"); err != nil {
		return nil, err
	}
	if d.makers, err = odList[odManufacturer](ctx, c, "manufacturer", nil, "manufacturer"); err != nil {
		return nil, err
	}
	if d.templates, err = odList[odTemplate](ctx, c, "devicetemplate", attrs(templateAttributes), "devicetemplate"); err != nil {
		return nil, err
	}
	d.attributes, d.custom = c.attributes, c.custom
	var devices json.RawMessage
	if err = c.get(ctx, "device", attrs(strings.Join(append([]string{deviceAttributes}, c.attributes...), ",")), "device", &devices); err != nil {
		return nil, err
	}
	if d.devices, err = listOf[odDevice](devices); err == nil && len(c.attributes) > 0 {
		d.values, err = odCustom(devices, c.attributes)
	}
	if err != nil {
		return nil, &OpenDCIMError{Field: "url", Msg: fmt.Sprintf("openDCIM at %s answered /device with device of another form than openDCIM 26.01's: %s", c.where(), c.told(err.Error()))}
	}
	if len(d.devices) > maxOpenDCIMDevices {
		return nil, &OpenDCIMError{Field: "url", Msg: fmt.Sprintf("openDCIM at %s has more than %d devices", c.where(), maxOpenDCIMDevices)}
	}
	if d.panels, err = odList[odPanel](ctx, c, "powerpanel", attrs(panelAttributes), "powerpanel"); err != nil {
		return nil, err
	}
	if d.colors, err = odList[odColor](ctx, c, "colorcode", nil, "colorcode"); err != nil {
		return nil, err
	}
	if d.connectors, err = odList[odConnector](ctx, c, "mediaconnectors", nil, "mediaconnectors"); err != nil {
		return nil, err
	}
	if err := c.readPorts(ctx, d); err != nil {
		return nil, err
	}
	return d, nil
}

// portJob is one device's ports to read: its network ports, or its power ports.
type portJob struct {
	device int64
	power  bool
}

// readPorts reads the ports of every device that has some, a few devices at a time. The first
// error stops the rest.
func (c *opendcimClient) readPorts(parent context.Context, d *opendcimData) error {
	var jobs []portJob
	for _, v := range d.devices {
		id := v.DeviceID.int()
		// A patch panel's rear ports are not in its count of ports; a PDU's outlets are its power
		// ports, as many as its power supplies.
		if v.Ports.int() > 0 || v.DeviceType.s() == "Patch Panel" {
			jobs = append(jobs, portJob{device: id})
		}
		if v.PowerSupplyCount.int() > 0 || v.DeviceType.s() == "CDU" {
			jobs = append(jobs, portJob{device: id, power: true})
		}
	}
	// The first error stops the others' requests, through this context.
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	var (
		mu    sync.Mutex
		first error
		wg    sync.WaitGroup
	)
	next := make(chan portJob)
	for range c.workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range next {
				id := strconv.FormatInt(j.device, 10)
				var err error
				if j.power {
					var pp []odPowerPort
					if pp, err = odList[odPowerPort](ctx, c, "powerport/"+id, nil, "powerport"); err == nil {
						mu.Lock()
						d.powerPorts[j.device], d.powerRead[j.device] = pp, true
						d.outletCount += len(pp)
						mu.Unlock()
					}
				} else {
					var ports []odPort
					if ports, err = odList[odPort](ctx, c, "deviceport/"+id, nil, "deviceport"); err == nil {
						mu.Lock()
						d.ports[j.device] = ports
						d.portCount += len(ports)
						mu.Unlock()
					}
				}
				if err != nil {
					mu.Lock()
					// The first error is the one that is said; those after it are often only the
					// read being stopped.
					if first == nil {
						first = err
						cancel()
					}
					mu.Unlock()
				}
			}
		}()
	}
	for _, j := range jobs {
		// A stopped read hands out no more.
		if ctx.Err() != nil {
			break
		}
		next <- j
	}
	close(next)
	wg.Wait()
	// A read stopped by the caller is the caller's error, whatever the requests then said.
	if err := parent.Err(); err != nil {
		return err
	}
	return first
}
