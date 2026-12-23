package redfish

import (
	"context"
	"crypto/x509"
	"errors"
	"net/http"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw/bmc"
)

// Service is what a BMC says over Redfish to anyone who asks.
type Service struct {
	// Version is the Redfish version, empty for a service that does not say it before signing in.
	Version string
	// Vendor and Product are the service's own words, empty on much of the firmware there is.
	Vendor  string
	Product string
	// Cert is the certificate it showed, nil over plain HTTP.
	Cert *x509.Certificate
}

// seeing takes any certificate and keeps it: nothing secret is sent on the connections it checks.
type seeing struct{ cert *x509.Certificate }

func (s *seeing) Check(_ context.Context, _ string, _ int, cert *x509.Certificate) error {
	s.cert = cert
	return nil
}

// Look reads a BMC's service root without signing in. It gives nil when no Redfish service is at
// the address; a failure on the way there (a jump host that refuses) is an error.
func (r *Reader) Look(ctx context.Context, address string, dial collect.Dialer) (*Service, error) {
	seen := &seeing{}
	// The username is never sent, as nothing here signs in; a read without one is refused.
	c, err := newConn(collect.BMCTarget{Name: address, Address: address, TLS: "pin", Username: "nobody", Dial: dial, Pins: seen}, r.log, r.Wrap, nil)
	if err != nil {
		return nil, err
	}
	defer c.close()
	c.most = maxLook
	if c.raw != nil {
		c.raw.most = maxLook
	}
	if err := c.probe(ctx); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var hop *collect.HopError
		if errors.As(err, &hop) || collect.ClassOf(err) == collect.Busy {
			return nil, err
		}
		return nil, nil
	}
	if c.root.RedfishVersion == "" && c.root.ODataID == "" {
		// The root is guarded, as some firmware has it. So is every page of many a web server
		// that is no BMC; a Redfish service says the version of OData in every answer.
		status, head, _, err := c.do(ctx, http.MethodGet, "/redfish/v1/", nil, false)
		if err != nil || status/100 == 2 || head.Get("OData-Version") == "" {
			return nil, ctx.Err()
		}
	}
	s := &Service{Version: bmc.Clean(c.root.RedfishVersion), Vendor: bmc.Clean(c.root.Vendor), Product: bmc.Clean(c.root.Product), Cert: seen.cert}
	if s.Vendor == "" && len(c.root.Oem) == 1 {
		for name := range c.root.Oem {
			s.Vendor = bmc.Clean(name)
		}
	}
	return s, nil
}

// who reads which machine the BMC is in, and the BMC's own network port.
func (rd *reading) who() error {
	systems, err := safely(rd.api.Service.Systems)
	if err := rd.soft(err, "reading the systems", "bmc.system.serial"); err != nil {
		return err
	}
	rd.system = pickSystem(systems)
	if rd.system != nil {
		// What its operating system told the BMC it is called, where one did.
		if name := bmc.Clean(rd.system.HostName); name != "" {
			rd.res.Hostname = name
		}
	}
	if err := rd.systemFacts(); err != nil {
		return err
	}
	return rd.managerFacts()
}
