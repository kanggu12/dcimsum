package store

import (
	"context"
	"math"
	"slices"

	"github.com/kanggu12/dcimsum/internal/model"
)

// RuleTry is a rule as it is being written: not stored yet, or stored and being changed.
type RuleTry struct {
	// ID is the stored rule it stands in for, 0 for a new one.
	ID int64 `json:"id,omitempty" minimum:"0" doc:"The stored rule these values are a change of; 0 or left out for a new rule."`
	// The rest is the rule's own, without its credential, which may not be chosen yet.
	Purpose  string `json:"purpose" enum:"ssh,bmc,snmp,snmp_write"`
	Match    string `json:"match" enum:"all,role,tag,room,name_glob,cidr"`
	Value    string `json:"value,omitempty" maxLength:"255"`
	Priority int64  `json:"priority,omitempty"`
}

// RulePreview is what a rule would do: the devices it matches, and which of them would get its
// credential, as a choice of the device's own and a rule of a higher priority come before it.
type RulePreview struct {
	Matched int64 `json:"matched" doc:"Devices the rule matches."`
	Used    int64 `json:"used" doc:"Those of them that would get its credential."`
	Own     int64 `json:"own" doc:"Those that have a credential chosen for themselves, which comes before every rule."`
	// NoAddress is counted among Used: the credential is theirs and there is nowhere to send it.
	NoAddress int64         `json:"no_address" doc:"Those that would get it and have no address to sign in at, or have SNMP turned off when it is for that."`
	Beaten    []RuleAhead   `json:"beaten" nullable:"false" doc:"The rules that come before this one on some of its devices."`
	Devices   []RuledDevice `json:"devices" nullable:"false" doc:"The first devices it matches, by name."`
}

// RuleAhead is a rule that wins over another on some devices.
type RuleAhead struct {
	Rule    model.CredentialRule `json:"rule"`
	Devices int64                `json:"devices" doc:"On how many devices."`
}

// RuledDevice is a device a rule matches and the credential it would have.
type RuledDevice struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address" doc:"Where the purpose signs in; empty when the device has no such address."`
	// Via is who gives the device its credential: this rule, the device itself, or another rule.
	Via            string `json:"via" enum:"this,device,rule"`
	CredentialName string `json:"credential_name" doc:"The credential it has instead; empty when this rule gives it."`
}

// PreviewRule works out what a rule would do with the devices there are, without storing it.
// limit is how many devices it names, and own names only those that have a credential of their own.
func (s *Store) PreviewRule(ctx context.Context, q querier, in RuleTry, limit int, own bool) (*RulePreview, error) {
	rule := model.CredentialRuleInput{Purpose: in.Purpose, Match: in.Match, Value: in.Value, Priority: in.Priority}
	if err := checkRule(ctx, q, &rule); err != nil {
		return nil, err
	}
	stored, err := s.ListCredentialRules(ctx, q)
	if err != nil {
		return nil, err
	}
	// The rules tried before this one: a higher priority, or an equal one and older. A new rule
	// is the youngest.
	age := in.ID
	if age == 0 {
		age = math.MaxInt64
	}
	var ahead []model.CredentialRule
	for _, r := range stored {
		if r.Purpose == in.Purpose && r.ID != in.ID && (r.Priority > in.Priority || r.Priority == in.Priority && r.ID < age) {
			ahead = append(ahead, r)
		}
	}
	chosen := map[int64]string{}
	rows, err := q.QueryContext(ctx, "SELECT c.device_id, k.name FROM device_credentials c JOIN credentials k ON k.id = c.credential_id WHERE c.purpose = ?", in.Purpose)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return nil, err
		}
		chosen[id] = name
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}

	out := &RulePreview{Beaten: []RuleAhead{}, Devices: []RuledDevice{}}
	beat := map[int64]int64{}
	// Only what a rule looks at is read: whole devices took a second for 20,000 of them, at every
	// letter typed into the form.
	rows, err = q.QueryContext(ctx, `SELECT d.id, d.name, d.role_id, d.rack_id, r.room_id, d.tags, d.host_ip, d.bmc_address, d.snmp_address, d.snmp_enabled
		FROM devices d LEFT JOIN racks r ON r.id = d.rack_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var d model.Device
		if err := rows.Scan(&d.ID, &d.Name, &d.RoleID, &d.RackID, &d.RoomID, &d.Tags, &d.HostIP, &d.BMCAddress, &d.SNMPAddress, &d.SNMPEnabled); err != nil {
			return nil, err
		}
		if !RuleMatches(rule, &d) {
			continue
		}
		out.Matched++
		at := RuledDevice{ID: d.ID, Name: d.Name, Via: "this", Address: purposeAddress(in.Purpose, &d)}
		// A device with SNMP turned off is never asked, whatever its addresses.
		if in.Purpose == "snmp" && !d.SNMPEnabled {
			at.Address = ""
		}
		if name, ok := chosen[d.ID]; ok {
			at.Via, at.CredentialName = "device", name
			out.Own++
		} else if i := slices.IndexFunc(ahead, func(r model.CredentialRule) bool { return RuleMatches(r.CredentialRuleInput, &d) }); i >= 0 {
			at.Via, at.CredentialName = "rule", ahead[i].CredentialName
			beat[ahead[i].ID]++
		} else {
			out.Used++
			if at.Address == "" {
				out.NoAddress++
			}
		}
		if !own || at.Via == "device" {
			out.Devices = append(out.Devices, at)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, r := range ahead {
		if n := beat[r.ID]; n > 0 {
			out.Beaten = append(out.Beaten, RuleAhead{Rule: r, Devices: n})
		}
	}
	slices.SortFunc(out.Devices, func(a, b RuledDevice) int { return naturalCompare(a.Name, b.Name) })
	out.Devices = out.Devices[:min(limit, len(out.Devices))]
	return out, nil
}
