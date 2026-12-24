package importer

// Reading a NetBox: one read of its REST API (NetBox 4.x), turned into a dcimsum file. What NetBox
// records is taken in once, or again and again as follow.go says; collection then shows where the
// record and the devices disagree.
//
// How NetBox's objects become dcimsum's:
//
//   - A site is a site, with its description.
//   - A location is a room of its site, named after the location. When two locations of a site
//     have the same name (under other parents), the room is named by its path, "Floor 1 / Hall".
//     A site's racks with no location go to the room of the site's location when the site has
//     exactly one, and else to a room called "Main room", which is made for them.
//   - A rack is a rack, with its units, status, description and tags. NetBox does not say where a
//     rack stands or how big it is on the floor, so the file leaves both out: the import puts a
//     new rack in rows of ten behind the room's racks, in the order people number them, at the
//     common size, and leaves a rack there already where it is. Rooms come without a size, so a
//     new one grows to hold its racks and one there already keeps its own. Rack status: reserved
//     is planned, available is active, deprecated is decommissioning. Its maximum weight comes over
//     in kilograms, less the weight of the rack itself, which NetBox counts in it: dcimsum's limit
//     is for the devices alone.
//   - A device role is a role, its colour written #rrggbb.
//   - A tenant is a team, with its description, and a rack or a device of a tenant is of that team. The group
//     of a tenant, and the tenants of sites, networks and cables, have no match here.
//   - A device is a device: name, role, status, rack and unit, face, the manufacturer and model of
//     its device type, serial, asset tag, description and tags. The primary IPv4 address (else
//     the primary IPv6 one), without its prefix length, is the host address; the out-of-band
//     address is the BMC's. Status inventory is staged; the others have the same names. The kind
//     is guessed from the role's slug, then the device type's: switch and router are switch, pdu
//     is pdu, ups is ups, cooling, crac, crah, cdu and inrow are cooling, sensor and netbotz are sensor, patch is
//     patch_panel, storage, nas and san are storage, anything else is server.
//     The guess is a new device's kind; a device there already keeps its own. The height, the
//     full depth and the weight come from the device type.
//   - A device whose front ports are each joined to a rear port of its own one to one (one
//     position each, as a patch panel is) has that many pairs of ports: its front ports are F1 to
//     FN in the order of their names, the rear port each is joined to has the same number, R1 to
//     RN, and the cables on them come over with those names. Its kind is guessed patch_panel. A
//     device whose front ports share a rear port of many positions (a splice), or whose ports pair
//     otherwise, keeps NetBox's port names and has no pairs. A panel taken in before without its
//     pairs, by 0.2.1, gets them on an update or a run, and its cables move from NetBox's names to
//     the ports of the pairs.
//   - A device type's end of life (NetBox 4.7 and later) is the end of support of its model, kept
//     once for all the devices of it. NetBox has no day of purchase or of the end of a warranty.
//   - A chassis and the devices in its device bays: dcimsum has no chassis, and the nodes are
//     devices of their own that share its units side by side, in the order of the bays. The
//     chassis stays in the rack with no units of its own, and a note says so.
//   - Units: NetBox counts a rack's units from its starting unit and in halves; dcimsum counts
//     whole units from 1, from the bottom. A device takes every whole unit its NetBox space
//     touches: 2.5 to 3.0 is unit 2, one unit high. In a rack NetBox numbers from the top, a
//     device's units are counted again from the bottom, at the same height in the rack. Each such
//     change is a note.
//   - A cable is a cable only when each end is one interface, front port or rear port of a device,
//     or one end is and the other is not on record.
//     Type: cat* and mrj21-trunk are copper, mmf* and smf* fiber, dac-active and dac-passive dac,
//     aoc aoc, power power, the rest (coaxial, rg-*, lmr-*, usb) other; no type is copper. NetBox
//     4.7 has no InfiniBand cable type, so InfiniBand cables come as dac, aoc or fiber. Its colour,
//     length (in metres) and label are kept.
//   - A prefix is a prefix, with its VLAN's number and name, and its site when its scope is a site (or a
//     location of one). A network that NetBox has more than once (in VRFs) is taken once: from
//     the global table when it is there, else the first.
//   - An IP address that is reserved, or on no interface, is a reservation, named by its DNS
//     name or else its description, and of the device whose interface it is on. Addresses on
//     interfaces are what collection finds by itself.
//   - A custom field that racks or devices have is a custom field here, with its values (netbox_fields.go).
//   - Fields NetBox leaves empty are left out of the file, so that an update does not clear what
//     dcimsum has for them.
//
// What cannot be carried over is a Problem keyed by the NetBox object, as "device (id 74)", and
// is left out of the file with everything that points at it: a device with no name or with the
// name of another, a cable with an end that is not a device port or with more than one end on a
// side. A change made on the way is a Note.

import (
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/kanggu12/dcimsum/internal/bound"
	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/outbound"
)

// NetBoxSource is where a NetBox is and how to read it.
type NetBoxSource struct {
	// URL is the NetBox's address as people open it, https://netbox.example.net. A path NetBox is
	// served under is kept; /api and anything after it is dropped.
	URL string
	// Token is a NetBox API token. A v2 token (nbt_...) is sent as Bearer, an older one as Token.
	Token string
	// InsecureTLS reads a NetBox whose certificate cannot be verified, such as a self-signed one.
	InsecureTLS bool
	// CA is the authority that signed its certificate, or that certificate itself, in PEM. Empty
	// trusts those that the system does.
	CA string
	// ThisHost lets the NetBox be on the server itself.
	ThisHost bool
	// Timeout bounds each request; zero is a minute. The context bounds the whole read.
	Timeout time.Duration
	// PageSize is how many objects one request asks for; zero is 1000, NetBox's own most.
	PageSize int
}

// Note is something carried over with a change, said so that the change is not a surprise.
type Note struct {
	Key string `json:"key" doc:"The NetBox object, as rack Bench rack (id 43)."`
	// Code and Values say what the message does, for a page that has words of its own for it in each
	// language: the sentences are what whoever moves over has to know before the import.
	Code    string `json:"code,omitempty" doc:"What was done, in one word, such as units_from_top; the message says it in English."`
	Values  Values `json:"values,omitempty" doc:"The numbers and names in the message, by what each is."`
	Message string `json:"message"`
}

// Values are the numbers and names of a note, by what each is.
type Values map[string]any

// NetBoxRead is what one read of a NetBox gave.
type NetBoxRead struct {
	// Version is the version NetBox reported.
	Version string
	// Document is what can be carried over, as a dcimsum file.
	Document *Document
	// Problems are the NetBox objects that cannot be carried over; they are not in Document.
	Problems []Problem
	// Notes are the changes made on the way.
	Notes []Note
	// Counts are how many objects of each kind NetBox has.
	Counts map[string]int
	// Has are the refs of everything that could be carried over or was left out with a problem.
	Has map[string]bool
}

// NetBoxError is a NetBox that cannot be read. Field is the input to fix: url, token or ca. Class is
// why, as collection names it, protocol when it is empty.
type NetBoxError struct {
	Field string
	Msg   string
	Class string
}

// ClassOf is why a NetBox could not be read.
func ClassOf(err error) string {
	var ne *NetBoxError
	switch {
	case errors.As(err, &ne):
		return cmp.Or(ne.Class, collect.Protocol)
	case errors.Is(err, context.DeadlineExceeded):
		return collect.Timeout
	}
	return collect.Internal
}

func (e *NetBoxError) Error() string { return e.Msg }

// Limits of one read.
const (
	// netboxTimeout is the default bound of one request: a page of a thousand devices takes
	// NetBox a few seconds, a minute leaves room for a slow one.
	netboxTimeout = time.Minute
	// netboxPageSize is NetBox's default MAX_PAGE_SIZE; a NetBox set lower sends fewer and its
	// "next" link goes on from there.
	netboxPageSize = 1000
	// maxNetBoxAnswer bounds one page: a thousand cables with both ends nested are about 2 MB,
	// so a page past this is not a page of NetBox's.
	maxNetBoxAnswer = 64 << 20
	// maxNetBoxObjects bounds one list, so that a NetBox whose links go round in a circle cannot
	// fill the memory.
	maxNetBoxObjects = 1000000
	// maxNetBoxItems bounds the objects and the values in lists of one page, counted before
	// anything is made of it: a thousand cables have some 10,000.
	maxNetBoxItems = 200000
)

// ReadNetBox reads a NetBox and turns what it has into a dcimsum file.
func ReadNetBox(ctx context.Context, src NetBoxSource) (*NetBoxRead, error) {
	c, err := newNetBoxClient(src)
	if err != nil {
		return nil, err
	}
	data, err := c.fetch(ctx)
	if err != nil {
		return nil, err
	}
	return data.convert(), nil
}

// netboxClient talks to one NetBox.
type netboxClient struct {
	// origin is the scheme and host every request goes to, as text for messages and as base
	// for the requests, and prefix the path NetBox is served under ("" or "/netbox").
	origin string
	base   url.URL
	prefix string
	token  string
	auth   string
	page   int
	http   *http.Client
}

func newNetBoxClient(src NetBoxSource) (*netboxClient, error) {
	u, prefix, err := netboxAddress(src.URL, src.ThisHost)
	if err != nil {
		return nil, err
	}
	token := strings.TrimSpace(src.Token)
	if token == "" {
		return nil, &NetBoxError{Field: "token", Class: collect.NotConfigured, Msg: "no NetBox API token given; make one in NetBox under the user menu, API Tokens"}
	}
	// NetBox 4.5 brought v2 tokens, nbt_<key>.<secret>, which go as Bearer; the older 40-character
	// tokens go as Token.
	auth := "Token " + token
	if strings.HasPrefix(token, "nbt_") {
		auth = "Bearer " + token
	}
	ca := outbound.PEM(src.CA)
	conf, err := outbound.Trust(ca, u.Hostname())
	if err != nil {
		return nil, &NetBoxError{Field: "ca", Class: collect.NotConfigured, Msg: err.Error()}
	}
	if ca != "" {
		// What is trusted may be the server's own certificate, made by itself.
		conf = outbound.Pinned(conf, ca, u.Hostname())
	}
	tr := outbound.Transport(conf, src.ThisHost)
	// One read is many requests to the same place.
	tr.DisableKeepAlives, tr.IdleConnTimeout = false, 30*time.Second
	if src.InsecureTLS {
		// Only when the caller asked: a NetBox with a self-signed certificate is common inside a
		// server room, and the token then goes to whoever answers at that address.
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}
	timeout := src.Timeout
	if timeout <= 0 {
		timeout = netboxTimeout
	}
	page := src.PageSize
	if page <= 0 {
		page = netboxPageSize
	}
	origin := u.Scheme + "://" + u.Host
	return &netboxClient{origin: origin, base: url.URL{Scheme: u.Scheme, Host: u.Host}, prefix: prefix, token: token, auth: auth, page: page,
		http: &http.Client{Transport: tr, Timeout: timeout, CheckRedirect: sameOrigin}}, nil
}

// netboxAddress reads the address of a NetBox: its scheme and host, and the path it is served under.
func netboxAddress(address string, thisHost bool) (*url.URL, string, error) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, "", &NetBoxError{Field: "url", Class: collect.NotConfigured, Msg: fmt.Sprintf("%q is not a NetBox address like https://netbox.example.net", address)}
	}
	// What people paste is often a page they had open: keep the path NetBox is served under and
	// drop /api and what follows it.
	prefix := strings.TrimRight(u.Path, "/")
	if i := strings.Index(prefix+"/", "/api/"); i >= 0 {
		prefix = prefix[:i]
	}
	if err := outbound.CheckHost(u.Hostname(), thisHost); err != nil {
		msg := err.Error()
		if outbound.CheckHost(u.Hostname(), true) == nil {
			msg += " unless it is started with --allow-this-host"
		}
		return nil, "", &NetBoxError{Field: "url", Class: collect.NotConfigured, Msg: msg}
	}
	return u, prefix, nil
}

// CheckNetBoxURL is the address of a NetBox as it is kept, or why it cannot be one. A user name and a
// password in it are refused: they would be shown with it.
func CheckNetBoxURL(address string, thisHost bool) (string, error) {
	u, prefix, err := netboxAddress(address, thisHost)
	if err != nil {
		return "", err
	}
	if u.User != nil {
		return "", &NetBoxError{Field: "url", Class: collect.NotConfigured, Msg: "the address has a user name in it, and NetBox is read with a token"}
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host) + prefix, nil
}

// sameOrigin follows a redirect only to the scheme, host and port the request went to. The token
// goes with every request: Go keeps it on a redirect to the same host on another port or
// scheme, or to a host under it, so NetBox's address, or what answers at it, could send the
// token anywhere there.
func sameOrigin(req *http.Request, via []*http.Request) error {
	// Go's own limit, kept.
	if len(via) >= 10 {
		return errors.New("it redirected 10 times")
	}
	// via[0] is the request this read made; a redirect from a redirect is held to it too.
	if from, to := via[0].URL, req.URL; !strings.EqualFold(from.Scheme, to.Scheme) || !strings.EqualFold(hostPort(from), hostPort(to)) {
		return fmt.Errorf("it redirects to %s://%s, another address than the one given, and the token is not sent there", to.Scheme, to.Host)
	}
	return nil
}

// hostPort is a URL's host with its port, the scheme's when it has none.
func hostPort(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[strings.ToLower(u.Scheme)]
	}
	return net.JoinHostPort(u.Hostname(), port)
}

// where is the NetBox's address for messages, without anything a person did not type.
func (c *netboxClient) where() string { return c.origin + c.prefix }

// get reads one answer of the API, at a path and query under the origin, into out.
func (c *netboxClient) get(ctx context.Context, uri string, out any) error {
	// The address is put together field by field, the scheme and host always the origin's:
	// glued on as text, a uri of "@host/..." made the origin the user name of another host.
	ref, err := url.Parse(uri)
	if err != nil {
		return &NetBoxError{Field: "url", Msg: fmt.Sprintf("%s is not an address a request can go to: %s", c.where(), c.told(err.Error()))}
	}
	u := c.base
	u.Path, u.RawPath, u.RawQuery = ref.Path, ref.RawPath, ref.RawQuery
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return &NetBoxError{Field: "url", Msg: fmt.Sprintf("%s is not an address a request can go to: %s", c.where(), c.told(err.Error()))}
	}
	req.Header.Set("Authorization", c.auth)
	req.Header.Set("Accept", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		// The read was stopped from outside (the caller went away, or its time ran out): that
		// is not the address's fault.
		if ctx.Err() != nil {
			return ctx.Err()
		}
		class, why := collect.OfWeb(err)
		return &NetBoxError{Field: "url", Class: class, Msg: fmt.Sprintf("NetBox at %s cannot be read: %s", c.where(), c.told(why))}
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxNetBoxAnswer+1))
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &NetBoxError{Field: "url", Msg: fmt.Sprintf("the answer of NetBox at %s was cut off: %s", c.where(), c.told(err.Error()))}
	}
	if len(body) > maxNetBoxAnswer {
		return &NetBoxError{Field: "url", Msg: fmt.Sprintf("NetBox at %s sent more than %d MB for one page", c.where(), maxNetBoxAnswer>>20)}
	}
	// The path may be one that NetBox's link to the next page has.
	path := c.told(strings.SplitN(uri, "?", 2)[0])
	switch {
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		// NetBox says why in "detail": a token that is wrong, expired, or not allowed from here.
		return &NetBoxError{Field: "token", Class: collect.AuthFailed, Msg: fmt.Sprintf("NetBox at %s refused the token (%s)%s; give a token of a user who can read DCIM and IPAM",
			c.where(), c.told(res.Status), c.detail(body))}
	case res.StatusCode == http.StatusNotFound:
		return &NetBoxError{Field: "url", Msg: fmt.Sprintf("%s has no %s; give the address NetBox's pages open at", c.where(), path)}
	case res.StatusCode >= 300:
		return &NetBoxError{Field: "url", Msg: fmt.Sprintf("NetBox at %s answered %s to %s%s", c.where(), c.told(res.Status), path, c.detail(body))}
	}
	if bound.Items(body, maxNetBoxItems+1) > maxNetBoxItems {
		return &NetBoxError{Field: "url", Msg: fmt.Sprintf("NetBox at %s sent more than %d objects for one page", c.where(), maxNetBoxItems)}
	}
	if err := json.Unmarshal(body, out); err != nil {
		// A login page or a proxy's error page instead of JSON: the address is not the API's.
		return &NetBoxError{Field: "url", Msg: fmt.Sprintf("%s does not answer as NetBox's API does (%s is not NetBox's JSON); give the address NetBox's pages open at",
			c.where(), path)}
	}
	return nil
}

// told is a text that came from outside, for a message: without the token, which an error can repeat,
// and no longer than a reason is. The message is kept, and everyone who is signed in can read it.
func (c *netboxClient) told(s string) string {
	_, half, _ := strings.Cut(c.token, ".")
	return bound.Text(s, 500, c.token, half)
}

// detail is NetBox's own reason in an error answer, as ": reason", or nothing.
func (c *netboxClient) detail(body []byte) string {
	var p struct {
		Detail string `json:"detail"`
	}
	if json.Unmarshal(body, &p) != nil || p.Detail == "" {
		return ""
	}
	return ": " + c.told(strings.TrimSuffix(p.Detail, "."))
}

// list reads every page of a list. Only the path and query of NetBox's "next" link are followed,
// on the address given: behind a proxy NetBox writes its links with the address it sees (http
// for https, an inner host name), and the token must go nowhere else.
func list[T any](ctx context.Context, c *netboxClient, path, fields string) ([]T, error) {
	q := url.Values{"fields": {fields}, "limit": {strconv.Itoa(c.page)}}
	uri := c.prefix + "/api/" + path + "/?" + q.Encode()
	all := []T{}
	// A link seen before would read the same pages again, without end.
	seen := map[string]bool{}
	for uri != "" {
		if seen[uri] {
			return nil, &NetBoxError{Field: "url", Msg: fmt.Sprintf("NetBox at %s links %s back to a page already read", c.where(), path)}
		}
		seen[uri] = true
		var page struct {
			Next    *string `json:"next"`
			Results []T     `json:"results"`
		}
		if err := c.get(ctx, uri, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Results...)
		if len(all) > maxNetBoxObjects {
			return nil, &NetBoxError{Field: "url", Msg: fmt.Sprintf("NetBox at %s has more than %d %s", c.where(), maxNetBoxObjects, path)}
		}
		uri = ""
		// An empty page ends the list even with a link: there is nothing more to wait for.
		if page.Next == nil || *page.Next == "" || len(page.Results) == 0 {
			break
		}
		next, err := url.Parse(*page.Next)
		// The link must have a path from the root: an opaque link ("x:@host/...") has none, and
		// its request URI is whatever follows the colon.
		if err != nil || next.Opaque != "" || !strings.HasPrefix(next.Path, "/") {
			return nil, &NetBoxError{Field: "url", Msg: fmt.Sprintf("NetBox at %s gave a next page link that is not an address: %q", c.where(), c.told(*page.Next))}
		}
		uri = next.RequestURI()
	}
	return all, nil
}

// The fields asked for, by list. They are the names NetBox 4.7 uses in its answers; asking for
// them alone keeps the pages small and spares NetBox rendering what is not used (a device's
// config context is the slowest part of its answer). A NetBox that does not know a name leaves
// it out instead of failing.
const (
	siteFields       = "id,name,description"
	locationFields   = "id,name,site,parent,description"
	rackFields       = "id,name,site,location,status,u_height,starting_unit,desc_units,weight,max_weight,weight_unit,description,tags,tenant,custom_fields"
	tenantFields     = "id,name,slug,description"
	roleFields       = "id,name,slug,color,description"
	deviceTypeFields = "id,slug,model,manufacturer,part_number,u_height,is_full_depth,subdevice_role,airflow,weight,weight_unit,end_of_life"
	deviceFields     = "id,name,device_type,role,status,site,rack,position,face,primary_ip4,primary_ip6,oob_ip,serial,asset_tag,parent_device,device_bay_count,description,tags,tenant,custom_fields"
	cableFields      = "id,type,status,a_terminations,b_terminations,label,color,length,length_unit,description"
	prefixFields     = "id,prefix,vrf,scope_type,scope,vlan,description"
	addressFields    = "id,address,vrf,status,assigned_object_type,assigned_object,dns_name,description"
	// A front port says which rear port it is joined to: NetBox 4.5 and later in rear_ports, by
	// position, an older one in rear_port and rear_port_position. Both are asked for.
	frontPortFields = "id,device,name,positions,rear_ports,rear_port,rear_port_position"
	rearPortFields  = "id,device,positions"
)

// The objects as NetBox writes them, only the fields that are used.

// nbRef is an object nested in another: its id, name and slug.
type nbRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// nbChoice is a value of a fixed list, written {"value": "active", "label": "Active"}.
type nbChoice struct {
	Value string `json:"value"`
}

type nbTag struct {
	Name string `json:"name"`
}

type nbSite struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

type nbLocation struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Site        nbRef  `json:"site"`
	Parent      *nbRef `json:"parent"`
	Description string `json:"description"`
}

type nbRack struct {
	ID           int64    `json:"id"`
	Name         string   `json:"name"`
	Site         nbRef    `json:"site"`
	Location     *nbRef   `json:"location"`
	Status       nbChoice `json:"status"`
	UHeight      int64    `json:"u_height"`
	StartingUnit int64    `json:"starting_unit"`
	// DescUnits is a rack numbered from the top: its unit 1 (or starting_unit) is the highest.
	DescUnits bool `json:"desc_units"`
	// Weight is the rack's own and MaxWeight what it carries with its own weight in it, both in
	// WeightUnit.
	Weight      *float64  `json:"weight"`
	MaxWeight   *float64  `json:"max_weight"`
	WeightUnit  *nbChoice `json:"weight_unit"`
	Description string    `json:"description"`
	Tags        []nbTag   `json:"tags"`
	Tenant      *nbTenant `json:"tenant"`
	// Custom are the values of its custom fields, by their names (netbox_fields.go).
	Custom map[string]json.RawMessage `json:"custom_fields"`
}

type nbTenant struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

type nbRole struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Color       string `json:"color"`
	Description string `json:"description"`
}

type nbDeviceType struct {
	ID           int64   `json:"id"`
	Slug         string  `json:"slug"`
	Model        string  `json:"model"`
	Manufacturer nbRef   `json:"manufacturer"`
	UHeight      float64 `json:"u_height"`
	IsFullDepth  bool    `json:"is_full_depth"`
	PartNumber   string  `json:"part_number"`
	// SubdeviceRole is child for what stands in a chassis, which has no height of its own.
	SubdeviceRole *nbChoice `json:"subdevice_role"`
	Airflow       *nbChoice `json:"airflow"`
	// Weight is of one device of the type, in WeightUnit: kg, g, lb or oz.
	Weight     *float64  `json:"weight"`
	WeightUnit *nbChoice `json:"weight_unit"`
	// EndOfLife is the day the type is no longer supported, written 2027-03-31. NetBox has it from
	// 4.7 on; an older one leaves out a field it does not have, and it is nil.
	EndOfLife *string `json:"end_of_life"`
}

// nbIP is an address nested in a device: "192.0.2.10/24".
type nbIP struct {
	ID      int64  `json:"id"`
	Address string `json:"address"`
}

type nbDevice struct {
	ID int64 `json:"id"`
	// Name is null for a device nobody named.
	Name       *string      `json:"name"`
	DeviceType nbDeviceType `json:"device_type"`
	Role       *nbRef       `json:"role"`
	Status     nbChoice     `json:"status"`
	Site       nbRef        `json:"site"`
	Rack       *nbRef       `json:"rack"`
	Position   *float64     `json:"position"`
	Face       *nbChoice    `json:"face"`
	PrimaryIP4 *nbIP        `json:"primary_ip4"`
	PrimaryIP6 *nbIP        `json:"primary_ip6"`
	OOBIP      *nbIP        `json:"oob_ip"`
	Serial     string       `json:"serial"`
	AssetTag   *string      `json:"asset_tag"`
	// Parent is the chassis the device sits in, and the bay of it; null for a device that is
	// mounted in the rack by itself.
	Parent *struct {
		ID        int64 `json:"id"`
		DeviceBay nbRef `json:"device_bay"`
	} `json:"parent_device"`
	// Bays is how many device bays a chassis has.
	Bays int64 `json:"device_bay_count"`
	// Description, Tags, Tenant and Custom as on the other objects.
	Description string                     `json:"description"`
	Tags        []nbTag                    `json:"tags"`
	Custom      map[string]json.RawMessage `json:"custom_fields"`
	Tenant      *nbTenant                  `json:"tenant"`
}

// nbTermination is one end of a cable: what it is plugged into.
type nbTermination struct {
	ObjectType string `json:"object_type"`
	ObjectID   int64  `json:"object_id"`
	Object     struct {
		Name    string `json:"name"`
		Display string `json:"display"`
		Device  *nbRef `json:"device"`
	} `json:"object"`
}

type nbCable struct {
	ID int64 `json:"id"`
	// Type is null when nobody chose one, which leaves it empty here.
	Type        string          `json:"type"`
	Status      nbChoice        `json:"status"`
	A           []nbTermination `json:"a_terminations"`
	B           []nbTermination `json:"b_terminations"`
	Label       string          `json:"label"`
	Color       string          `json:"color"`
	Length      *float64        `json:"length"`
	LengthUnit  *nbChoice       `json:"length_unit"`
	Description string          `json:"description"`
}

// nbFrontPort is a front port of a device, and the rear port positions it is joined to.
type nbFrontPort struct {
	ID     int64  `json:"id"`
	Device *nbRef `json:"device"`
	Name   string `json:"name"`
	// Positions is how many rear port positions it is joined to; before NetBox 4.5 it is left out,
	// and was always one.
	Positions *int64 `json:"positions"`
	// RearPorts are the rear ports it is joined to, one for each of its positions (NetBox 4.5 and
	// later).
	RearPorts []struct {
		Position         int64 `json:"position"`
		RearPort         int64 `json:"rear_port"`
		RearPortPosition int64 `json:"rear_port_position"`
	} `json:"rear_ports"`
	// RearPort and RearPortPosition are the one rear port it is joined to before NetBox 4.5.
	RearPort         *nbRef `json:"rear_port"`
	RearPortPosition *int64 `json:"rear_port_position"`
}

// nbRearPort is a rear port of a device, with how many front port positions it can carry.
type nbRearPort struct {
	ID        int64  `json:"id"`
	Device    *nbRef `json:"device"`
	Positions int64  `json:"positions"`
}

type nbPrefix struct {
	ID        int64   `json:"id"`
	Prefix    string  `json:"prefix"`
	VRF       *nbRef  `json:"vrf"`
	ScopeType *string `json:"scope_type"`
	Scope     *nbRef  `json:"scope"`
	VLAN      *struct {
		VID  int64  `json:"vid"`
		Name string `json:"name"`
	} `json:"vlan"`
	Description string `json:"description"`
}

type nbAddress struct {
	ID                 int64    `json:"id"`
	Address            string   `json:"address"`
	VRF                *nbRef   `json:"vrf"`
	Status             nbChoice `json:"status"`
	AssignedObjectType *string  `json:"assigned_object_type"`
	AssignedObject     *struct {
		Device *nbRef `json:"device"`
	} `json:"assigned_object"`
	DNSName     string `json:"dns_name"`
	Description string `json:"description"`
}

// netboxData is everything read from one NetBox.
type netboxData struct {
	version   string
	sites     []nbSite
	locations []nbLocation
	racks     []nbRack
	roles     []nbRole
	tenants   []nbTenant
	types     []nbDeviceType
	devices   []nbDevice
	fronts    []nbFrontPort
	rears     []nbRearPort
	cables    []nbCable
	prefixes  []nbPrefix
	addresses []nbAddress
	// tenantsRefused is a token that may not read the tenants: those of racks and devices are known by them alone.
	tenantsRefused bool
	// portsRefused is a token that may not read the front and rear ports.
	portsRefused bool
	// What the custom fields are, and fieldsRefused a token that may not read that.
	fields        []nbCustomField
	choices       []nbChoiceSet
	fieldsRefused bool
}

// fetch reads the status page, to know it is a NetBox of a version this reads, then every list.
func (c *netboxClient) fetch(ctx context.Context) (*netboxData, error) {
	var status struct {
		Version string `json:"netbox-version"`
	}
	if err := c.get(ctx, c.prefix+"/api/status/", &status); err != nil {
		return nil, err
	}
	if status.Version == "" {
		return nil, &NetBoxError{Field: "url", Msg: fmt.Sprintf("%s does not answer as NetBox does: its status has no netbox-version", c.where())}
	}
	status.Version = c.told(status.Version)
	// NetBox 3 names fields otherwise (device_role, a prefix's site), and a later major version
	// may too: reading on would carry over half of everything without a word.
	if major, _, _ := strings.Cut(status.Version, "."); major != "4" {
		return nil, &NetBoxError{Field: "url", Msg: fmt.Sprintf("this is NetBox %s; dcimsum reads NetBox 4", status.Version)}
	}
	d := &netboxData{version: status.Version}
	var err error
	if d.sites, err = list[nbSite](ctx, c, "dcim/sites", siteFields); err != nil {
		return nil, err
	}
	if d.locations, err = list[nbLocation](ctx, c, "dcim/locations", locationFields); err != nil {
		return nil, err
	}
	if d.racks, err = list[nbRack](ctx, c, "dcim/racks", rackFields); err != nil {
		return nil, err
	}
	if d.roles, err = list[nbRole](ctx, c, "dcim/device-roles", roleFields); err != nil {
		return nil, err
	}
	// They came to be read after the rest, as the ports did: a token that may not read them reads the rest.
	d.tenants, err = list[nbTenant](ctx, c, "tenancy/tenants", tenantFields)
	if nbe := (*NetBoxError)(nil); errors.As(err, &nbe) && nbe.Field == "token" {
		d.tenants, d.tenantsRefused, err = nil, true, nil
	}
	if err != nil {
		return nil, err
	}
	if d.types, err = list[nbDeviceType](ctx, c, "dcim/device-types", deviceTypeFields); err != nil {
		return nil, err
	}
	if d.devices, err = list[nbDevice](ctx, c, "dcim/devices", deviceFields); err != nil {
		return nil, err
	}
	// The ports of panels came to be read after the rest: a token that reads everything else and
	// not them reads as it did, and its panels come without pairs.
	if d.fronts, err = list[nbFrontPort](ctx, c, "dcim/front-ports", frontPortFields); err == nil {
		d.rears, err = list[nbRearPort](ctx, c, "dcim/rear-ports", rearPortFields)
	}
	if nbe := (*NetBoxError)(nil); errors.As(err, &nbe) && nbe.Field == "token" {
		d.fronts, d.rears, d.portsRefused, err = nil, nil, true, nil
	}
	if err != nil {
		return nil, err
	}
	// So did what the custom fields are.
	if d.fields, err = list[nbCustomField](ctx, c, "extras/custom-fields", customFieldFields); err == nil {
		d.choices, err = list[nbChoiceSet](ctx, c, "extras/custom-field-choice-sets", choiceSetFields)
	}
	if nbe := (*NetBoxError)(nil); errors.As(err, &nbe) && nbe.Field == "token" {
		d.fields, d.choices, d.fieldsRefused, err = nil, nil, true, nil
	}
	if err != nil {
		return nil, err
	}
	if d.cables, err = list[nbCable](ctx, c, "dcim/cables", cableFields); err != nil {
		return nil, err
	}
	if d.prefixes, err = list[nbPrefix](ctx, c, "ipam/prefixes", prefixFields); err != nil {
		return nil, err
	}
	if d.addresses, err = list[nbAddress](ctx, c, "ipam/ip-addresses", addressFields); err != nil {
		return nil, err
	}
	return d, nil
}

// mainRoom holds a site's racks that have no location, when the site has not exactly one. Its ref is
// the site's with mainRef after it.
const (
	mainRoom = "Main room"
	mainRef  = "/main"
)

// ref is what an object of a NetBox is known by from one read to the next.
func ref(kind string, id int64) string { return kind + "/" + strconv.FormatInt(id, 10) }

// Words NetBox uses that dcimsum names otherwise.
var (
	netboxDeviceStatus = map[string]string{"offline": "offline", "active": "active", "planned": "planned", "staged": "staged",
		"failed": "failed", "inventory": "staged", "decommissioning": "decommissioning"}
	netboxRackStatus = map[string]string{"reserved": "planned", "available": "active", "planned": "planned", "active": "active",
		"deprecated": "decommissioning"}
	netboxCableStatus = map[string]string{"connected": "connected", "planned": "planned", "decommissioning": "decommissioning"}
	// metresPer is NetBox's length units in metres.
	metresPer = map[string]float64{"km": 1000, "m": 1, "cm": 0.01, "mi": 1609.344, "ft": 0.3048, "in": 0.0254}
	// cableEnds are the ends a dcimsum cable can have: ports of a device.
	cableEnds = map[string]bool{"dcim.interface": true, "dcim.frontport": true, "dcim.rearport": true}
	// endWords names the other ends in messages.
	endWords = map[string]string{"circuits.circuittermination": "circuit termination", "dcim.powerfeed": "power feed",
		"dcim.powerport": "power port", "dcim.poweroutlet": "power outlet", "dcim.consoleport": "console port",
		"dcim.consoleserverport": "console server port"}
	hexColor = regexp.MustCompile(`^[0-9a-fA-F]{6}$`)
)

// cableKind is the dcimsum kind of a NetBox cable type.
func cableKind(t string) string {
	switch {
	case t == "":
		// No type chosen: dcimsum's default, copper, is what most such cables are.
		return ""
	case strings.HasPrefix(t, "cat"), t == "mrj21-trunk":
		return "copper"
	case strings.HasPrefix(t, "mmf"), strings.HasPrefix(t, "smf"):
		return "fiber"
	case strings.HasPrefix(t, "dac-"):
		return "dac"
	case t == "aoc":
		return "aoc"
	case t == "power":
		return "power"
	}
	// Coaxial, rg-*, lmr-*, usb, and any type a later NetBox adds.
	return "other"
}

// guessKind guesses what a device is from the words of slugs, the first that tells winning.
func guessKind(slugs ...string) string {
	for _, s := range slugs {
		for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			switch w {
			case "switch", "switches", "router", "routers":
				return "switch"
			case "pdu", "pdus":
				return "pdu"
			case "patch", "patchpanel":
				return "patch_panel"
			case "ups", "upses":
				return "ups"
			case "cooling", "crac", "crah", "cdu", "inrow":
				return "cooling"
			case "sensor", "sensors", "netbotz":
				return "sensor"
			case "storage", "nas", "san":
				return "storage"
			}
		}
	}
	return "server"
}

// wholeUnits turns a NetBox place in a rack into dcimsum's: the lowest whole unit counted from 1,
// and the whole units the device touches. A device of no height takes none.
func wholeUnits(position, height float64, start int64) (int64, int64) {
	p := position - float64(start-1)
	lo := math.Floor(p)
	n := int64(0)
	if height > 0 {
		n = int64(math.Ceil(p+height) - lo)
	}
	// NetBox keeps positions at or above the starting unit; a lower one would be unit 0 here.
	return max(int64(lo), 1), n
}

// units turns a NetBox place in the rack into dcimsum's, as wholeUnits does. In a rack numbered
// from the top, the position is the device's highest unit, and the unit numbered start is the
// rack's highest: counted from the bottom, its lowest unit is height - (position - start) - h + 1.
func (r rackPlace) units(position, height float64) (int64, int64) {
	if !r.down {
		return wholeUnits(position, height, r.start)
	}
	// A device of no height (NetBox gives such a device no unit) is counted as one unit high,
	// so that it stays inside the rack.
	h := height
	if h <= 0 {
		h = 1
	}
	return wholeUnits(float64(r.height)-(position-float64(r.start))-h+1, height, 1)
}

// address is an IP address without its prefix length.
func address(ip *nbIP) string {
	if ip == nil {
		return ""
	}
	a, _, _ := strings.Cut(ip.Address, "/")
	return a
}

// tagNames are the names of tags; nil for none, so that the file leaves them out.
func tagNames(tags []nbTag) []string {
	var out []string
	for _, t := range tags {
		out = append(out, t.Name)
	}
	return out
}

// num writes a number of units without a trailing .0.
func num(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// naturalLess orders names as people number them: Rack 2 before Rack 10.
func naturalLess(a, b string) bool { return model.NaturalLess(a, b) }

// rackPlace is where a carried rack is, by name, and how NetBox numbers its units.
type rackPlace struct {
	site, room, name string
	start            int64
	// height and down are the rack's units and whether NetBox numbers them from the top.
	height int64
	down   bool
	// tenant is whose the rack is, 0 for nobody.
	tenant int64
}

// converter turns what was read into a document, noting what it cannot carry over.
type converter struct {
	in  *netboxData
	out *NetBoxRead
	doc *Document
	// By NetBox id: site names, locations' rooms and sites, carried racks, role names, device types.
	siteName map[int64]string
	locRoom  map[int64]string
	locSite  map[int64]int64
	rackAt   map[int64]rackPlace
	roleName map[int64]string
	// tenantName are the names of the tenants.
	tenantName map[int64]string
	types      map[int64]nbDeviceType
	rackGone   map[int64]string
	devName    map[int64]string
	devGone    map[int64]string
	siteRooms  map[int64][]int64
	// pairs is how many pairs of ports each device whose ports pair one to one has, and portName
	// the name of each of their ports, by its object type and id: "dcim.frontport/1489" is F1.
	pairs    map[int64]int64
	portName map[string]string
	// custom is how the values of each custom field that comes over are read, by NetBox's name of it.
	custom map[string]nbField
}

// problem notes a NetBox object that cannot be carried over.
func (c *converter) problem(key, field, code, message string) {
	// The entity is netbox, so that a list mixed with the import's own problems shows which side
	// of the move each is on.
	c.out.Problems = append(c.out.Problems, Problem{Entity: "netbox", Key: key, Field: field, Code: code, Message: message})
}

// note notes a change made on the way.
func (c *converter) note(key, code string, values Values, message string) {
	c.out.Notes = append(c.out.Notes, Note{Key: key, Code: code, Values: values, Message: message})
}

// convert turns what was read into a dcimsum file, with what cannot be carried over.
func (d *netboxData) convert() *NetBoxRead {
	c := &converter{in: d, doc: &Document{Format: Format, Version: Version},
		siteName: map[int64]string{}, locRoom: map[int64]string{}, locSite: map[int64]int64{}, rackAt: map[int64]rackPlace{},
		roleName: map[int64]string{}, tenantName: map[int64]string{}, types: map[int64]nbDeviceType{}, rackGone: map[int64]string{},
		devName: map[int64]string{}, devGone: map[int64]string{}, siteRooms: map[int64][]int64{}, pairs: map[int64]int64{}, portName: map[string]string{}}
	c.out = &NetBoxRead{Version: d.version, Document: c.doc, Problems: []Problem{}, Notes: []Note{}, Has: map[string]bool{}, Counts: map[string]int{
		"sites": len(d.sites), "locations": len(d.locations), "racks": len(d.racks), "device_roles": len(d.roles), "tenants": len(d.tenants),
		"device_types": len(d.types), "devices": len(d.devices), "cables": len(d.cables), "prefixes": len(d.prefixes),
		"ip_addresses": len(d.addresses)}}
	// Each step needs what the steps before it carried over: racks their rooms, devices their
	// racks and roles, cables and reservations their devices.
	c.fields()
	c.sites()
	c.rooms()
	c.tenants()
	c.racks()
	c.roles()
	c.models()
	if d.portsRefused {
		c.note("front and rear ports", "ports_refused", nil, "the token may not read them, so patch panels come without pairs of ports and their cables in the ports as NetBox names them")
	}
	c.panels()
	c.devices()
	c.cables()
	c.prefixes()
	c.reservations()
	for _, v := range d.sites {
		c.has("site", v.ID)
	}
	for _, v := range d.locations {
		c.has("location", v.ID)
	}
	for _, v := range d.racks {
		c.has("rack", v.ID)
	}
	for _, v := range d.roles {
		c.has("role", v.ID)
	}
	for _, v := range d.tenants {
		c.has("tenant", v.ID)
	}
	if d.tenantsRefused {
		c.out.Has["tenant/"] = true
	}
	for _, v := range d.devices {
		c.has("device", v.ID)
	}
	for _, v := range d.cables {
		c.has("cable", v.ID)
	}
	for _, v := range d.prefixes {
		c.has("prefix", v.ID)
	}
	for _, v := range d.fields {
		c.has("custom-field", v.ID)
	}
	return c.out
}

func (c *converter) has(kind string, id int64) { c.out.Has[ref(kind, id)] = true }

// sites carries every site over as it is: NetBox's site names are unique.
func (c *converter) sites() {
	for _, s := range c.in.sites {
		c.siteName[s.ID] = s.Name
		c.doc.Sites = append(c.doc.Sites, Site{Ref: ref("site", s.ID), Name: s.Name, Description: s.Description})
	}
}

// rooms names a room for every location. A location's name is unique only under its parent, so
// a name another location of the site also has is made unique with its parents' names.
func (c *converter) rooms() {
	byID := map[int64]nbLocation{}
	count := map[string]int{}
	for _, l := range c.in.locations {
		byID[l.ID] = l
		count[fmt.Sprint(l.Site.ID, "/", strings.ToLower(l.Name))]++
	}
	for _, l := range c.in.locations {
		name := l.Name
		if count[fmt.Sprint(l.Site.ID, "/", strings.ToLower(l.Name))] > 1 {
			// Up the parents to the top; a parent missing from the list ends the path there.
			for p, depth := l.Parent, 0; p != nil && depth < 100; depth++ {
				name = p.Name + " / " + name
				up, ok := byID[p.ID]
				if !ok {
					break
				}
				p = up.Parent
			}
		}
		c.locRoom[l.ID], c.locSite[l.ID] = name, l.Site.ID
		c.siteRooms[l.Site.ID] = append(c.siteRooms[l.Site.ID], l.ID)
	}
}

// roomOfRack is the room a rack goes in: its location's, else the site's only location's, else
// the site's main room. made says the main room is new.
func (c *converter) roomOfRack(k nbRack) (room string, made bool) {
	if k.Location != nil {
		if r, ok := c.locRoom[k.Location.ID]; ok {
			return r, false
		}
	}
	if locs := c.siteRooms[k.Site.ID]; len(locs) == 1 {
		return c.locRoom[locs[0]], false
	}
	return mainRoom, true
}

// racks lays the racks of each room out on its floor, and writes the rooms big enough for them.
func (c *converter) racks() {
	type roomKey struct {
		site int64
		name string
	}
	// The rooms in a stable order: the locations', then the main rooms in the order of their
	// sites, so that two reads of the same NetBox write the same file.
	var order []roomKey
	racksOf := map[roomKey][]nbRack{}
	nameOf := map[roomKey]string{}
	refOf := map[roomKey]string{}
	descOf := map[roomKey]string{}
	// Every location is a room, also one with no racks: devices may be put there later.
	for _, l := range c.in.locations {
		// Rooms are told apart without case, as dcimsum compares their names.
		k := roomKey{l.Site.ID, strings.ToLower(c.locRoom[l.ID])}
		if _, ok := nameOf[k]; !ok {
			order = append(order, k)
			nameOf[k], descOf[k], refOf[k] = c.locRoom[l.ID], l.Description, ref("location", l.ID)
		}
	}
	// unplaced counts, by site, the racks that went to a main room, for the note.
	unplaced := map[int64]int{}
	for _, k := range c.in.racks {
		name, made := c.roomOfRack(k)
		rk := roomKey{k.Site.ID, strings.ToLower(name)}
		if _, ok := nameOf[rk]; !ok {
			// A main room, the first time one of its site's racks goes there.
			order = append(order, rk)
			nameOf[rk], refOf[rk] = name, ref("site", k.Site.ID)+mainRef
			c.out.Has[refOf[rk]] = true
		}
		racksOf[rk] = append(racksOf[rk], k)
		if made {
			unplaced[k.Site.ID]++
		}
	}
	for site, n := range unplaced {
		what := fmt.Sprintf("%d racks have no location, and the site has not exactly one location; they are", n)
		if n == 1 {
			what = "1 rack has no location, and the site has not exactly one location; it is"
		}
		c.note(fmt.Sprintf("site %s (id %d)", c.siteName[site], site), "no_location", Values{"n": n, "room": mainRoom}, fmt.Sprintf("%s in a room called %s", what, mainRoom))
	}
	// Notes in the order of the sites, not of a map.
	sort.SliceStable(c.out.Notes, func(i, j int) bool { return c.out.Notes[i].Key < c.out.Notes[j].Key })
	for _, rk := range order {
		racks := racksOf[rk]
		// The import places new racks in the order of the file: in the order people number them,
		// Rack 2 stands next to Rack 1, not next to Rack 19.
		sort.SliceStable(racks, func(i, j int) bool { return naturalLess(racks[i].Name, racks[j].Name) })
		// No size: a new room starts at the import's common size and grows to hold its racks, and
		// a room there already keeps its own.
		room := Room{Ref: refOf[rk], Site: c.siteName[rk.site], Name: nameOf[rk], Description: descOf[rk]}
		// seen is the racks of the room so far, by name without case.
		seen := map[string]int64{}
		for _, k := range racks {
			key := fmt.Sprintf("rack %s (id %d)", k.Name, k.ID)
			// Rack names are unique in a room; racks of no location that join a location's room
			// can meet one of the same name there.
			if other, ok := seen[strings.ToLower(k.Name)]; ok {
				c.problem(key, "name", "taken", fmt.Sprintf("rack id %d has the same name and goes in the same room, %s; rename one of them in NetBox, or give each a location", other, room.Name))
				c.rackGone[k.ID] = "its name is taken in its room"
				continue
			}
			seen[strings.ToLower(k.Name)] = k.ID
			// A status a later NetBox adds is left to dcimsum's default, and said.
			status, ok := netboxRackStatus[k.Status.Value]
			if !ok && k.Status.Value != "" {
				c.note(key, "rack_status", Values{"status": k.Status.Value}, fmt.Sprintf("NetBox's status %q has no match; the rack is active", k.Status.Value))
			}
			// No place and no size: NetBox knows neither, so a new rack goes in a row behind the
			// room's racks at dcimsum's common size, and a rack there already stays where it is.
			c.doc.Racks = append(c.doc.Racks, Rack{Ref: ref("rack", k.ID), Site: room.Site, Room: room.Name, Name: k.Name, HeightU: k.UHeight, Status: status,
				MaxWeightKG: c.carries(key, k), Description: k.Description, Tags: tagNames(k.Tags), Team: c.teamOf(k.Tenant), Fields: c.values(key, k.Custom)})
			// A NetBox before starting_unit existed sends none: its racks start at 1.
			start := max(k.StartingUnit, 1)
			switch {
			case k.DescUnits:
				// dcimsum numbers a rack's units from the bottom, from 1.
				c.note(key, "units_from_top", nil, fmt.Sprintf("NetBox numbers its units from %d at the top and dcimsum from 1 at the bottom: every device is at the same height in the rack, under another unit number", start))
			case start != 1:
				c.note(key, "units_from", Values{"start": start, "lower": start - 1}, fmt.Sprintf("NetBox numbers its units from %d and dcimsum from 1: unit %d is unit 1, and every device is %d lower in the numbering", start, start, start-1))
			}
			c.rackAt[k.ID] = rackPlace{site: room.Site, room: room.Name, name: k.Name, start: start, height: k.UHeight, down: k.DescUnits, tenant: tenantID(k.Tenant)}
		}
		c.doc.Rooms = append(c.doc.Rooms, room)
	}
}

// weightIn is a weight of NetBox's in kilograms, nil where it has none: a weight of no unit, or of
// 0, is none.
func weightIn(w *float64, unit *nbChoice) *float64 {
	if w == nil || unit == nil || *w <= 0 {
		return nil
	}
	per, ok := grams[unit.Value]
	if !ok {
		return nil
	}
	kg := model.Kilos(*w * per / 1000)
	if kg <= 0 {
		return nil
	}
	return &kg
}

// carries is what the devices of a rack may weigh together, nil where NetBox does not say. NetBox's
// limit has the rack itself in it, so its own weight is taken off, and that is said.
func (c *converter) carries(key string, k nbRack) *float64 {
	most, own := weightIn(k.MaxWeight, k.WeightUnit), weightIn(k.Weight, k.WeightUnit)
	if most == nil || own == nil {
		return most
	}
	left := model.Kilos(*most - *own)
	if left <= 0 {
		c.note(key, "weight_none", Values{"most": num(*most), "own": num(*own)}, fmt.Sprintf("NetBox's maximum weight of %s kg is no more than the rack itself weighs, %s kg; the rack has no limit here", num(*most), num(*own)))
		return nil
	}
	c.note(key, "weight_own", Values{"most": num(*most), "own": num(*own), "left": num(left)}, fmt.Sprintf("NetBox's maximum weight of %s kg includes the rack itself, %s kg; the limit here is for its devices, %s kg", num(*most), num(*own), num(left)))
	return &left
}

// tenants carries the tenants over as teams. Racks and devices have theirs in them, name and all, also for a token that
// may not read the list.
func (c *converter) tenants() {
	if c.in.tenantsRefused {
		c.in.tenants = nil
		for _, k := range c.in.racks {
			if k.Tenant != nil {
				c.in.tenants = append(c.in.tenants, *k.Tenant)
			}
		}
		for _, v := range c.in.devices {
			if v.Tenant != nil {
				c.in.tenants = append(c.in.tenants, *v.Tenant)
			}
		}
		slices.SortFunc(c.in.tenants, func(a, b nbTenant) int { return cmp.Compare(a.ID, b.ID) })
		c.in.tenants = slices.CompactFunc(c.in.tenants, func(a, b nbTenant) bool { return a.ID == b.ID })
	}
	for _, t := range c.in.tenants {
		c.tenantName[t.ID] = t.Name
		c.doc.Teams = append(c.doc.Teams, Team{Ref: ref("tenant", t.ID), Name: t.Name, Description: t.Description})
	}
}

// teamOf is the team of a tenant, nil where there is none, so that one given here stays.
func (c *converter) teamOf(t *nbTenant) *string {
	if t == nil || c.tenantName[t.ID] == "" {
		return nil
	}
	name := c.tenantName[t.ID]
	return &name
}

// tenantID is the id of a tenant, 0 for none.
func tenantID(t *nbTenant) int64 {
	if t == nil {
		return 0
	}
	return t.ID
}

// roles carries the device roles over, and keeps the device types for the devices' heights.
func (c *converter) roles() {
	for _, r := range c.in.roles {
		c.roleName[r.ID] = r.Name
		// NetBox writes a colour as six hex digits; dcimsum as #rrggbb. Anything else is no colour.
		color := ""
		if hexColor.MatchString(r.Color) {
			color = "#" + strings.ToLower(r.Color)
		}
		c.doc.Roles = append(c.doc.Roles, Role{Ref: ref("role", r.ID), Name: r.Name, Color: color, Description: r.Description})
	}
	for _, t := range c.in.types {
		c.types[t.ID] = t
	}
}

// models carries each device type over as a model: its height, its weight and the day it is no longer
// supported. Every type goes into the file, also one of which there is nothing to say, so that a day taken
// away in NetBox is taken away here too; such a model that is not kept here is passed over. Of a type that no
// device is of only the day is said: many a NetBox has the types of whole makers in it.
func (c *converter) models() {
	used := map[int64]bool{}
	for _, d := range c.in.devices {
		used[d.DeviceType.ID] = true
	}
	for _, t := range c.in.types {
		m := Model{Ref: ref("devicetype", t.ID), Manufacturer: t.Manufacturer.Name, Model: t.Model}
		if t.EndOfLife != nil {
			m.EndOfSupport = *t.EndOfLife
		}
		if used[t.ID] {
			deep := t.IsFullDepth
			m.PartNumber, m.FullDepth, m.WeightKG = t.PartNumber, &deep, weightIn(t.Weight, t.WeightUnit)
			if t.SubdeviceRole == nil || t.SubdeviceRole.Value != "child" {
				// Whole units, as its devices get.
				high := int64(math.Ceil(t.UHeight))
				m.HeightU = &high
			}
			if t.Airflow != nil && slices.Contains(airflows, t.Airflow.Value) {
				m.Airflow = t.Airflow.Value
			}
		}
		c.doc.Models = append(c.doc.Models, m)
		c.has("devicetype", t.ID)
	}
}

// airflows are the ways the air goes through a device that a model here can have, which are NetBox's.
var airflows = []string{"front-to-rear", "rear-to-front", "left-to-right", "right-to-left", "side-to-rear", "rear-to-side", "bottom-to-top", "top-to-bottom", "passive", "mixed"}

// deviceKey names a NetBox device in a problem or a note.
func deviceKey(v nbDevice) string {
	if v.Name == nil || *v.Name == "" {
		return fmt.Sprintf("device (id %d)", v.ID)
	}
	return fmt.Sprintf("device %s (id %d)", *v.Name, v.ID)
}

// deviceWhere says what and where an unnamed device is, so that it can be found in NetBox.
func deviceWhere(v nbDevice) string {
	s := v.DeviceType.Model
	if v.Rack != nil {
		s += " in rack " + v.Rack.Name
		if v.Position != nil {
			s += ", unit " + num(*v.Position)
		}
	}
	return s + " at " + v.Site.Name
}

// nodePlace is a chassis and the bay of it a device sits in.
type nodePlace struct {
	chassis   nbDevice
	bays, bay int64
}

// maxBays is the most bays the units of a rack are split into, as the API takes them.
const maxBays = 24

// chassis works out where the devices in the device bays of a chassis are, by their ids, and how
// many of them each mounted chassis has. NetBox gives a bay its name and says neither which one is
// on the left nor how they are stacked: they are put side by side, by the number at the end of
// their names when each has its own, in the order of the names otherwise.
func (c *converter) chassis() (map[int64]nodePlace, map[int64]int) {
	parents := map[int64]nbDevice{}
	children := map[int64][]nbDevice{}
	for _, v := range c.in.devices {
		parents[v.ID] = v
		if v.Parent != nil {
			children[v.Parent.ID] = append(children[v.Parent.ID], v)
		}
	}
	nodes, count := map[int64]nodePlace{}, map[int64]int{}
	for id, kids := range children {
		p, ok := parents[id]
		// A chassis that is in no unit of a rack gives its nodes no place either.
		if !ok || p.Rack == nil || p.Position == nil {
			continue
		}
		sort.Slice(kids, func(i, j int) bool { return naturalLess(kids[i].Parent.DeviceBay.Name, kids[j].Parent.DeviceBay.Name) })
		bays := max(p.Bays, int64(len(kids)))
		// The numbers of the bays, when each ends in one of its own that the chassis has.
		numbers, taken := make([]int64, len(kids)), map[int64]bool{}
		for i, k := range kids {
			n := lastNumber(k.Parent.DeviceBay.Name)
			if n < 1 || n > bays || taken[n] {
				numbers = nil
				break
			}
			numbers[i], taken[n] = n, true
		}
		if bays > maxBays {
			c.note(deviceKey(p), "too_many_slots", Values{"slots": bays, "most": maxBays}, fmt.Sprintf("it has %d device bays and dcimsum puts at most %d side by side; its devices come over without a unit", bays, maxBays))
			continue
		}
		count[id] = len(kids)
		for i, k := range kids {
			bay := int64(i + 1)
			if numbers != nil {
				bay = numbers[i]
			}
			nodes[k.ID] = nodePlace{chassis: p, bays: bays, bay: bay}
		}
	}
	return nodes, count
}

// lastNumber is the number a name ends in, 0 when it ends in none.
func lastNumber(s string) int64 {
	i := len(s)
	for i > 0 && s[i-1] >= '0' && s[i-1] <= '9' {
		i--
	}
	n, _ := strconv.ParseInt(s[i:], 10, 64)
	return n
}

// devices carries over every device that has a name of its own.
func (c *converter) devices() {
	// Names are unique in dcimsum, whatever the case; in NetBox only within a site and tenant.
	// The device of a name with the lowest id is carried over, so that two reads agree.
	first := map[string]int64{}
	byID := append([]nbDevice(nil), c.in.devices...)
	sort.Slice(byID, func(i, j int) bool { return byID[i].ID < byID[j].ID })
	for _, v := range byID {
		if v.Name == nil || *v.Name == "" {
			continue
		}
		if _, ok := first[strings.ToLower(*v.Name)]; !ok {
			first[strings.ToLower(*v.Name)] = v.ID
		}
	}
	nodes, chassisNodes := c.chassis()
	for _, v := range c.in.devices {
		key := deviceKey(v)
		if v.Name == nil || *v.Name == "" {
			c.problem(key, "name", "invalid", fmt.Sprintf("it has no name, and dcimsum knows devices by name; name it in NetBox (it is a %s)", deviceWhere(v)))
			c.devGone[v.ID] = "it has no name"
			continue
		}
		name := *v.Name
		if other := first[strings.ToLower(name)]; other != v.ID {
			c.problem(key, "name", "taken", fmt.Sprintf("device id %d has the same name, and device names are unique in dcimsum; rename one of them in NetBox", other))
			c.devGone[v.ID] = "its name is taken"
			continue
		}
		out := Device{Ref: ref("device", v.ID), Name: name, Has: map[string]bool{"name": true, "kind": true, "height_u": true, "full_depth": true}}
		roleSlug := ""
		if v.Role != nil {
			out.Role, roleSlug = v.Role.Name, v.Role.Slug
			out.Has["role"] = true
		}
		if team := c.teamOf(v.Tenant); team != nil {
			out.Team, out.Has["team"] = *team, true
		}
		// NetBox has no kind: it is guessed, for a device that is new here.
		out.Kind, out.KindGuessed = guessKind(roleSlug, v.DeviceType.Slug), true
		// Ports that pass straight through, front to rear, are what a patch panel has, whatever its
		// role is called.
		if n, ok := c.pairs[v.ID]; ok {
			out.Kind, out.PanelPorts, out.Has["panel_ports"] = "patch_panel", &n, true
		}
		if s, ok := netboxDeviceStatus[v.Status.Value]; ok {
			out.Status = s
			out.Has["status"] = true
		} else if v.Status.Value != "" {
			c.note(key, "device_status", Values{"status": v.Status.Value}, fmt.Sprintf("NetBox's status %q has no match; the device is active", v.Status.Value))
		}
		// The device type has the height and depth; one missing from the list is a 1U full-depth
		// device, dcimsum's default.
		t, ok := c.types[v.DeviceType.ID]
		if !ok {
			t = nbDeviceType{UHeight: 1, IsFullDepth: true}
		}
		height := int64(math.Ceil(t.UHeight))
		out.HeightU, out.FullDepth = &height, &t.IsFullDepth
		if kg := weightIn(t.Weight, t.WeightUnit); kg != nil {
			out.WeightKG, out.Has["weight_kg"] = kg, true
		}
		if v.Rack != nil {
			at, ok := c.rackAt[v.Rack.ID]
			if !ok {
				why := c.rackGone[v.Rack.ID]
				if why == "" {
					why = "NetBox did not list it"
				}
				c.problem(key, "rack", "not_found", fmt.Sprintf("its rack %s (id %d) is not carried over: %s", v.Rack.Name, v.Rack.ID, why))
				c.devGone[v.ID] = "its rack is not carried over"
				continue
			}
			out.Site, out.Room, out.Rack = at.site, at.room, at.name
			if out.Has["team"] && at.tenant == tenantID(v.Tenant) {
				// It is of the team of its rack then, and goes with the rack to another.
				out.Team = ""
			}
			out.Has["site"], out.Has["room"], out.Has["rack"], out.Has["position_u"] = true, true, true, true
			// In a rack with no unit (a child in a bay, or one not placed yet) the position is left
			// empty, which an update also writes.
			if v.Position != nil {
				pos, n := at.units(*v.Position, t.UHeight)
				out.PositionU, out.HeightU = &pos, &n
				// Halves do not fit whole units; a rack numbered from another unit is noted once, on
				// the rack.
				if *v.Position != math.Trunc(*v.Position) || t.UHeight != math.Trunc(t.UHeight) {
					c.note(key, "half_units", Values{"unit": num(*v.Position), "height": num(t.UHeight), "units": n, "from": pos}, fmt.Sprintf("NetBox has it at unit %s, %s units high; dcimsum counts whole units, and it takes %d from unit %d",
						num(*v.Position), num(t.UHeight), n, pos))
				}
			}
		}
		if v.Face != nil && (v.Face.Value == "front" || v.Face.Value == "rear") {
			out.Face = v.Face.Value
			out.Has["face"] = true
		}
		if n, ok := nodes[v.ID]; ok && out.PositionU == nil {
			// A node of a chassis takes the chassis's units, in its own part of their width. NetBox
			// says only which bay it is in, so it is put in the rack as its chassis is.
			if at, ok := c.rackAt[n.chassis.Rack.ID]; ok {
				t, ok := c.types[n.chassis.DeviceType.ID]
				if !ok {
					t = nbDeviceType{UHeight: 1, IsFullDepth: true}
				}
				pos, high := at.units(*n.chassis.Position, t.UHeight)
				out.Site, out.Room, out.Rack = at.site, at.room, at.name
				out.PositionU, out.HeightU, out.FullDepth, out.Bays, out.Bay = &pos, &high, &t.IsFullDepth, n.bays, n.bay
				for _, f := range []string{"site", "room", "rack", "position_u", "bays", "bay"} {
					out.Has[f] = true
				}
				if f := n.chassis.Face; f != nil && (f.Value == "front" || f.Value == "rear") {
					out.Face = f.Value
					out.Has["face"] = true
				}
			}
		}
		if n := chassisNodes[v.ID]; n > 0 {
			// The units are its nodes' now: kept on the chassis as well, every node would overlap it.
			// Without units it is at none of them either, as the store keeps it.
			zero := int64(0)
			out.HeightU, out.PositionU = &zero, nil
			c.note(key, "chassis", Values{"n": n}, fmt.Sprintf("it is a chassis with %d of its devices in bays: they take its units side by side, in the order of the bays, and the chassis is in the rack without units of its own", n))
		}
		// The addresses: the primary IPv4 one reaches the system, else the IPv6 one.
		host := address(v.PrimaryIP4)
		if host == "" {
			host = address(v.PrimaryIP6)
		}
		set := func(field string, dst *string, value string) {
			if value != "" {
				*dst = value
				out.Has[field] = true
			}
		}
		set("host_ip", &out.HostIP, host)
		set("bmc_address", &out.BMCAddress, address(v.OOBIP))
		set("manufacturer", &out.Manufacturer, v.DeviceType.Manufacturer.Name)
		set("model", &out.Model, v.DeviceType.Model)
		set("serial", &out.Serial, v.Serial)
		if v.AssetTag != nil {
			set("asset_tag", &out.AssetTag, *v.AssetTag)
		}
		set("description", &out.Description, v.Description)
		if out.Tags = tagNames(v.Tags); out.Tags != nil {
			out.Has["tags"] = true
		}
		out.Fields = c.values(key, v.Custom)
		c.devName[v.ID] = name
		c.doc.Devices = append(c.doc.Devices, out)
	}
}

// cableKey names a NetBox cable: by its label when it has one, as NetBox shows it.
func cableKey(k nbCable) string {
	if k.Label != "" {
		return fmt.Sprintf("cable %s (id %d)", k.Label, k.ID)
	}
	return fmt.Sprintf("cable (id %d)", k.ID)
}

// cableEnd is the device port a cable's end is plugged into, or the code and the reason why
// there is none.
func (c *converter) cableEnd(side string, t nbTermination) (End, string, string) {
	if !cableEnds[t.ObjectType] {
		what, ok := endWords[t.ObjectType]
		if !ok {
			what = t.ObjectType
		}
		return End{}, "invalid", fmt.Sprintf("side %s is %s %s, and dcimsum keeps cables between interfaces, front ports and rear ports of devices", side, what, t.Object.Display)
	}
	if t.Object.Device == nil {
		return End{}, "invalid", fmt.Sprintf("side %s is %s of no device", side, t.Object.Display)
	}
	name, ok := c.devName[t.Object.Device.ID]
	if !ok {
		why := c.devGone[t.Object.Device.ID]
		if why == "" {
			why = "NetBox did not list it"
		}
		return End{}, "not_found", fmt.Sprintf("side %s is on device id %d, which is not carried over: %s", side, t.Object.Device.ID, why)
	}
	port := t.Object.Name
	// A port of a panel whose ports pair one to one has the name of its pair.
	if paired, ok := c.portName[t.ObjectType+"/"+strconv.FormatInt(t.ObjectID, 10)]; ok {
		port = paired
	}
	return End{Device: name, Port: port}, "", ""
}

// maxPanelPairs is the most pairs of ports a patch panel has in dcimsum; a device with more keeps
// NetBox's port names.
const maxPanelPairs = 512

// panels finds the devices whose front ports are each joined to a rear port of their own, one
// position to one position, with no rear port left over or shared, and names their ports by pair.
func (c *converter) panels() {
	type ports struct {
		fronts []nbFrontPort
		rears  map[int64]nbRearPort
	}
	of := map[int64]*ports{}
	at := func(dev *nbRef) *ports {
		if of[dev.ID] == nil {
			of[dev.ID] = &ports{rears: map[int64]nbRearPort{}}
		}
		return of[dev.ID]
	}
	for _, f := range c.in.fronts {
		if f.Device != nil {
			at(f.Device).fronts = append(at(f.Device).fronts, f)
		}
	}
	for _, r := range c.in.rears {
		if r.Device != nil {
			at(r.Device).rears[r.ID] = r
		}
	}
	for dev, p := range of {
		n := len(p.fronts)
		if n == 0 || n != len(p.rears) || n > maxPanelPairs {
			continue
		}
		// The rear port each front port is joined to, when that is one position to one position.
		rearOf := func(f nbFrontPort) (int64, bool) {
			if f.Positions != nil && *f.Positions != 1 {
				return 0, false
			}
			if len(f.RearPorts) > 0 {
				m := f.RearPorts[0]
				return m.RearPort, len(f.RearPorts) == 1 && m.Position == 1 && m.RearPortPosition == 1
			}
			if f.RearPort != nil {
				return f.RearPort.ID, f.RearPortPosition == nil || *f.RearPortPosition == 1
			}
			return 0, false
		}
		taken := map[int64]bool{}
		one := true
		for _, f := range p.fronts {
			r, ok := rearOf(f)
			rear, mine := p.rears[r]
			if !ok || !mine || rear.Positions != 1 || taken[r] {
				one = false
				break
			}
			taken[r] = true
		}
		if !one {
			continue
		}
		// Numbered in the order people number them: Port 2 before Port 10. Two of one name (NetBox
		// keeps names unique on a device, but a module's ports can repeat one) by their ids.
		sort.Slice(p.fronts, func(i, j int) bool {
			a, b := p.fronts[i], p.fronts[j]
			if a.Name != b.Name {
				return naturalLess(a.Name, b.Name)
			}
			return a.ID < b.ID
		})
		for i, f := range p.fronts {
			r, _ := rearOf(f)
			c.portName["dcim.frontport/"+strconv.FormatInt(f.ID, 10)] = "F" + strconv.Itoa(i+1)
			c.portName["dcim.rearport/"+strconv.FormatInt(r, 10)] = "R" + strconv.Itoa(i+1)
		}
		c.pairs[dev] = int64(n)
	}
}

// cables carries over the cables between two device ports.
func (c *converter) cables() {
	for _, k := range c.in.cables {
		key := cableKey(k)
		// A cable with one end on record keeps that one, as side A.
		if len(k.A) == 0 {
			k.A, k.B = k.B, nil
		}
		// A breakout or a bundle has more than one end on a side; dcimsum has a cable per pair of
		// ports.
		if len(k.A) != 1 || len(k.B) > 1 {
			c.problem(key, "terminations", "invalid", fmt.Sprintf("it has %d ends on side A and %d on side B, and a dcimsum cable joins one port to one port", len(k.A), len(k.B)))
			continue
		}
		// One problem a cable: side A's when both sides have one.
		a, code, why := c.cableEnd("A", k.A[0])
		if code != "" {
			c.problem(key, "a_terminations", code, why)
			continue
		}
		out := Cable{Ref: ref("cable", k.ID), Kind: cableKind(k.Type), Status: netboxCableStatus[k.Status.Value], Label: k.Label, Description: k.Description, A: a}
		// A port of a panel comes over by its pair; NetBox's own name finds the cable where an
		// import that did not read pairs put it.
		if a.Port != k.A[0].Object.Name {
			out.AWas = k.A[0].Object.Name
		}
		if len(k.B) == 1 {
			b, code, why := c.cableEnd("B", k.B[0])
			if code != "" {
				c.problem(key, "b_terminations", code, why)
				continue
			}
			out.B = &b
			if b.Port != k.B[0].Object.Name {
				out.BWas = k.B[0].Object.Name
			}
		}
		if hexColor.MatchString(k.Color) {
			out.Color = "#" + strings.ToLower(k.Color)
		}
		// A length in metres, to the millimetre; a length of no unit, or of 0, is no length.
		if k.Length != nil && k.LengthUnit != nil && *k.Length > 0 {
			if per, ok := metresPer[k.LengthUnit.Value]; ok {
				m := math.Round(*k.Length*per*1000) / 1000
				if m > 0 {
					out.LengthM = &m
				}
			}
		}
		c.doc.Cables = append(c.doc.Cables, out)
	}
}

// inVRF says which VRF an object is in, for its key; nothing for the global table.
func inVRF(v *nbRef) string {
	if v == nil {
		return ""
	}
	return " in VRF " + v.Name
}

// globalFirst orders objects so that, of those with the same value, the one in the global table
// comes first, then the one of the lowest id.
func globalFirst(aVRF, bVRF *nbRef, aID, bID int64) bool {
	if (aVRF == nil) != (bVRF == nil) {
		return aVRF == nil
	}
	return aID < bID
}

// prefixes carries the networks over, each once.
func (c *converter) prefixes() {
	// kept is, for each network, the prefix that is carried over.
	ordered := append([]nbPrefix(nil), c.in.prefixes...)
	sort.SliceStable(ordered, func(i, j int) bool { return globalFirst(ordered[i].VRF, ordered[j].VRF, ordered[i].ID, ordered[j].ID) })
	kept := map[string]nbPrefix{}
	for _, p := range ordered {
		if _, ok := kept[p.Prefix]; !ok {
			kept[p.Prefix] = p
		}
	}
	for _, p := range c.in.prefixes {
		key := fmt.Sprintf("prefix %s%s (id %d)", p.Prefix, inVRF(p.VRF), p.ID)
		if k := kept[p.Prefix]; k.ID != p.ID {
			c.problem(key, "prefix", "taken", fmt.Sprintf("NetBox has the same network as prefix id %d%s, and dcimsum has one address plan; only that one is carried over", k.ID, inVRF(k.VRF)))
			continue
		}
		out := Prefix{Ref: ref("prefix", p.ID), CIDR: p.Prefix, Description: p.Description}
		if p.VLAN != nil {
			vid := p.VLAN.VID
			out.VLAN, out.VLANName = &vid, p.VLAN.Name
		}
		// The site of a site's network, or of a location's.
		if p.ScopeType != nil && p.Scope != nil {
			switch *p.ScopeType {
			case "dcim.site":
				out.Site = c.siteName[p.Scope.ID]
			case "dcim.location":
				if s, ok := c.locSite[p.Scope.ID]; ok {
					out.Site = c.siteName[s]
				}
			}
		}
		c.doc.Prefixes = append(c.doc.Prefixes, out)
	}
}

// reservations carries over the addresses set aside, each once.
func (c *converter) reservations() {
	var wanted []nbAddress
	for _, a := range c.in.addresses {
		// Reserved, or on no interface: set aside by hand. An address on an interface is in use,
		// and collection finds it there.
		if a.Status.Value == "reserved" || a.AssignedObjectType == nil || *a.AssignedObjectType == "" {
			wanted = append(wanted, a)
		}
	}
	// kept is, for each address, the one that is carried over.
	ordered := append([]nbAddress(nil), wanted...)
	sort.SliceStable(ordered, func(i, j int) bool { return globalFirst(ordered[i].VRF, ordered[j].VRF, ordered[i].ID, ordered[j].ID) })
	kept := map[string]nbAddress{}
	for _, a := range ordered {
		ip, _, _ := strings.Cut(a.Address, "/")
		if _, ok := kept[ip]; !ok {
			kept[ip] = a
		}
	}
	for _, a := range wanted {
		// One that is on an interface since is no reservation any more.
		c.has("address", a.ID)
		ip, _, _ := strings.Cut(a.Address, "/")
		key := fmt.Sprintf("IP address %s%s (id %d)", a.Address, inVRF(a.VRF), a.ID)
		if k := kept[ip]; k.ID != a.ID {
			c.problem(key, "address", "taken", fmt.Sprintf("NetBox has the same address as IP address id %d%s, and dcimsum has one address plan; only that one is carried over", k.ID, inVRF(k.VRF)))
			continue
		}
		out := Reservation{Ref: ref("address", a.ID), Address: ip, Name: a.DNSName}
		// The DNS name names it; without one the description does, and is then not said twice.
		if out.Name == "" {
			out.Name = a.Description
		} else {
			out.Description = a.Description
		}
		if a.AssignedObject != nil && a.AssignedObject.Device != nil {
			if name, ok := c.devName[a.AssignedObject.Device.ID]; ok {
				out.Device = name
			} else {
				c.note(key, "address_device", Values{"id": a.AssignedObject.Device.ID}, fmt.Sprintf("its device (id %d) is not carried over, so the address is reserved for no device", a.AssignedObject.Device.ID))
			}
		}
		c.doc.Reservations = append(c.doc.Reservations, out)
	}
}
