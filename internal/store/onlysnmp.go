package store

import (
	"context"
	"database/sql"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// ownAgent are the kinds of device that say over SNMP all there is to know of them. Most of them have no shell that
// anything could be read over, or none that is open.
var ownAgent = map[string]bool{"switch": true, "pdu": true, "ups": true, "cooling": true, "sensor": true}

// hasSNMP is whether SNMP is turned on for a device that has an address for it.
func hasSNMP(d *model.Device) bool {
	return d.SNMPEnabled && (d.SNMPAddress != nil && *d.SNMPAddress != "" || d.HostIP != nil && *d.HostIP != "")
}

// OnlySNMP tells whether a device with a host address is read over SNMP alone. The address is where SNMP goes, and SSH is
// none of the device's ways: a failed run every few minutes would say that something is wrong with a switch that is read
// as it should be. That is so without a credential for SSH, and for a PDU and the like also with one that a rule gives to
// many devices. It is read over SSH as well when somebody gave it one of its own, or it answered over SSH before.
func OnlySNMP(ctx context.Context, q querier, d *model.Device) (bool, error) {
	if !hasSNMP(d) {
		return false, nil
	}
	// It reads by q alone, not by the store it is called on.
	creds, err := (*Store)(nil).ResolveCredentials(ctx, q, d.ID)
	if err != nil {
		return false, err
	}
	c, ok := creds["ssh"]
	if !ok {
		return true, nil
	}
	if c.Via == "device" || !ownAgent[d.Kind] {
		return false, nil
	}
	rules, err := (*Store)(nil).ListCredentialRules(ctx, q)
	if err != nil {
		return false, err
	}
	if ruleNames(rules, d) {
		return false, nil
	}
	var read bool
	err = q.QueryRowContext(ctx, "SELECT ssh_seen_at IS NOT NULL FROM device_now WHERE device_id = ?", d.ID).Scan(&read)
	if err != nil && err != sql.ErrNoRows {
		return false, err
	}
	return !read, nil
}

// onlySNMP is OnlySNMP for a device by its id.
func onlySNMP(ctx context.Context, tx *sql.Tx, id int64) (bool, error) {
	d, err := (*Store)(nil).GetDevice(ctx, tx, id)
	if err != nil {
		return false, err
	}
	return OnlySNMP(ctx, tx, d)
}

// ruleNames is whether the rule that gives a device its credential for SSH names it and no other, which is how the pages give
// one device a credential. The rules come in their order.
func ruleNames(rules []model.CredentialRule, d *model.Device) bool {
	for _, r := range rules {
		if r.Purpose != "ssh" || !RuleMatches(r.CredentialRuleInput, d) {
			continue
		}
		if r.Match != "name_glob" {
			return false
		}
		// As it was quoted: a backslash takes the meaning from what comes after it.
		plain := strings.NewReplacer(`\\`, "", `\*`, "", `\?`, "", `\[`, "").Replace(r.Value)
		return !strings.ContainsAny(plain, "*?[")
	}
	return false
}

// dropOldSSH takes the failed run over SSH out of what is known of the devices that are not read over it any more: one
// from before their kind was read over SNMP alone stood on their pages for good. in and ids name the devices, as in fill.
func dropOldSSH(ctx context.Context, q querier, devs []model.Device, in string, ids []any) error {
	var some []*model.Device
	for i := range devs {
		if d := &devs[i]; d.Observed.LastSSH == "failed" && d.Observed.SSHSeenAt == nil && ownAgent[d.Kind] && hasSNMP(d) {
			some = append(some, d)
		}
	}
	if len(some) == 0 {
		return nil
	}
	own, err := countBy(ctx, q, "SELECT device_id, count(*) FROM device_credentials WHERE purpose = 'ssh' AND device_id IN "+in+" GROUP BY device_id", ids...)
	if err != nil {
		return err
	}
	rules, err := (*Store)(nil).ListCredentialRules(ctx, q)
	if err != nil {
		return err
	}
	for _, d := range some {
		if own[d.ID] > 0 || ruleNames(rules, d) {
			continue
		}
		o := &d.Observed
		o.LastSSH, o.LastSSHAt, o.LastSSHError = "", nil, ""
		o.LastSSHFull, o.LastSSHFullAt, o.LastSSHFullError = "", nil, ""
	}
	return nil
}
