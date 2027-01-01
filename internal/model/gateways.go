package model

import (
	"database/sql/driver"
	"strconv"
	"strings"
)

// GatewayInput is a gateway as an admin enters it: a program that runs in another network and connects outwards to
// dcimsum, which then reaches the devices there from where it stands.
type GatewayInput struct {
	Name        string `db:"name" json:"name" minLength:"1" maxLength:"100"`
	Description string `db:"description" json:"description,omitempty" maxLength:"10000"`
	KeepReading bool   `db:"keep_reading" json:"keep_reading" required:"false" doc:"Go on reading over SSH and Redfish too while the line to the gateway is cut. The gateway then holds the secrets of the devices behind it in its memory. SNMP and IPMI it goes on with in any case."`
}

// Why the last connection of a gateway ended.
const (
	// GatewayClosed: the program was stopped, and said so.
	GatewayClosed = "closed"
	// GatewaySilent: it did not answer any more.
	GatewaySilent = "silent"
	// GatewayBroken: the connection broke.
	GatewayBroken = "broken"
	// GatewayServer: dcimsum itself was stopped, or another one of its servers leads now.
	GatewayServer = "server"
	// GatewayToken: its token was replaced.
	GatewayToken = "token"
)

// Why the readings of a gateway are not made there, but over connections that go through it.
const (
	// GatewayNotLinked: it is not connected.
	GatewayNotLinked = "not_linked"
	// GatewayOtherVersion: it is of another version than the server, and might read a device in another way.
	GatewayOtherVersion = "other_version"
)

// Gateway is a gateway with how it is.
type Gateway struct {
	Meta
	GatewayInput
	HasToken bool    `db:"-" json:"has_token" doc:"A token was made for it, without which nothing can connect as this gateway."`
	TokenAt  *Millis `db:"token_at" json:"token_at" doc:"When its token was made."`

	Linked   bool    `db:"-" json:"linked" doc:"It is connected now."`
	LinkedAt *Millis `db:"linked_at" json:"linked_at" doc:"Since when it is connected; null while it is not."`
	SeenAt   *Millis `db:"seen_at" json:"seen_at" doc:"When it was last heard of; null when it never was."`
	LostAt   *Millis `db:"lost_at" json:"lost_at" doc:"When its last connection ended."`
	LostWhy  string  `db:"lost_why" json:"lost_why" enum:",closed,silent,broken,server,token" doc:"How that ended. closed: the program was stopped. silent: it did not answer any more. broken: the connection broke. server: dcimsum was stopped, or another of its servers leads since then. token: its token was replaced."`

	Address  string `db:"address" json:"address" doc:"Where it connected from last."`
	Host     string `db:"host" json:"host" doc:"What the machine it runs on calls itself."`
	Program  string `db:"program" json:"program" doc:"The version of dcimsum that it is."`
	Networks Tags   `db:"networks" json:"networks" nullable:"false" doc:"The networks it goes to, as it says: those it was started with, or the private ones."`
	Links    int64  `db:"links" json:"links" doc:"How many programs are connected with its token. New connections go through the one that was there first."`

	Programs  GatewayPrograms  `db:"programs" json:"programs" nullable:"false" doc:"Each of the programs that are connected with its token, the one that new connections go through first."`
	Addresses GatewayAddresses `db:"addresses" json:"addresses" nullable:"false" doc:"Where it has connected from since its token was made, the last one first, 20 at most."`
	NewFromAt *Millis          `db:"new_from_at" json:"new_from_at" doc:"When it connected from an address that it had not had before; null when it never did. For a day that is an issue."`

	Connections int64 `db:"connections" json:"connections" doc:"How many connections to devices go through it, some seconds ago at most."`
	Devices     int64 `db:"-" json:"devices" doc:"How many devices are reached through it, their systems or their BMCs."`
	Paths       int64 `db:"-" json:"paths" doc:"How many access paths begin at it."`

	ReadsThere bool   `db:"-" json:"reads_there" doc:"The readings over SNMP and IPMI are made at the gateway, which takes one round trip of the line to it in place of hundreds."`
	ReadsNot   string `db:"reads_not" json:"reads_not" enum:",not_linked,other_version" doc:"Why they are not. other_version: it is of another version than this server, and they are made over connections that go through it."`

	Waiting     int64   `db:"waiting" json:"waiting" doc:"How many readings that it made while it was cut off it still has to hand over. Known once it is connected again."`
	WaitingFrom *Millis `db:"waiting_from" json:"waiting_from" doc:"When the first of those was made."`
	HandedOver  int64   `db:"handed_over" json:"handed_over" doc:"How many it has handed over since it was cut off last."`
	HandedAt    *Millis `db:"handed_at" json:"handed_at" doc:"When it handed over the last one."`
}

// GatewayProgram is a program that is connected with the token of a gateway.
type GatewayProgram struct {
	Address  string `json:"address"`
	Host     string `json:"host"`
	Program  string `json:"program" doc:"The version of dcimsum that it is."`
	Networks Tags   `json:"networks" nullable:"false"`
	LinkedAt Millis `json:"linked_at"`
}

// GatewayAddress is one that a gateway connected from.
type GatewayAddress struct {
	Address string `json:"address"`
	FirstAt Millis `json:"first_at"`
	LastAt  Millis `json:"last_at"`
}

// GatewayPrograms and GatewayAddresses are lists of them, in a column each.
type (
	GatewayPrograms  []GatewayProgram
	GatewayAddresses []GatewayAddress
)

func (l GatewayPrograms) Value() (driver.Value, error) {
	return toJSON(append(GatewayPrograms{}, l...))
}
func (l *GatewayPrograms) Scan(src any) error { return fromJSON(src, l) }
func (l GatewayAddresses) Value() (driver.Value, error) {
	return toJSON(append(GatewayAddresses{}, l...))
}
func (l *GatewayAddresses) Scan(src any) error { return fromJSON(src, l) }

// GatewayRef is a gateway that a device is reached through.
type GatewayRef struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Linked bool   `json:"linked"`
	// LostAt says since when it is not.
	LostAt *Millis `json:"lost_at"`
	// Host and BMC say what of the device goes through it.
	Host bool `json:"host" doc:"Its own address is reached through it, over SSH and SNMP."`
	BMC  bool `json:"bmc" doc:"Its BMC is."`
}

// ChainGateway is the id of the gateway that a chain begins at, 0 for none.
func ChainGateway(chain string) int64 {
	first, _, _ := strings.Cut(chain, ">")
	id, ok := strings.CutPrefix(first, "gateway#")
	if !ok {
		return 0
	}
	n, _ := strconv.ParseInt(id, 10, 64)
	return n
}

// Chain names what is on a way as gateway#3>host:port>host:port, empty for nothing: what is trusted there is kept under it.
// The gateway, 0 for none, is there by its id, as it may be called something else tomorrow and be the same, and in a form
// that no host has.
func Chain(gateway int64, hosts []string) string {
	if gateway != 0 {
		hosts = append([]string{"gateway#" + strconv.FormatInt(gateway, 10)}, hosts...)
	}
	return strings.Join(hosts, ">")
}
