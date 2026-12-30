package health

import (
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Issues of how long a device is looked after: its warranty is about to end, or its maker no longer
// supports its model. They come from the record and the day, and not from anything read of the
// device, so a device nobody collects from has them too.

const (
	// WarrantyEnding: the warranty ends within the days of the settings. Value is the days left,
	// 0 on its last day, and Detail that day.
	WarrantyEnding = "life.warranty_ending"
	// EndOfSupport: the maker no longer supports the model. Subject is the model, and Detail the
	// day support ended.
	EndOfSupport = "life.end_of_support"
	// ReturnDue: an old part whose new one came first is to be sent back to its maker within ReturnDays, or
	// should have been by now. Subject is the return, Value the days left, negative once the day has passed,
	// and Detail that day.
	ReturnDue = model.RMAReturn
	// Firmware: a part has another version of its firmware than the one that is wanted for its model. Subject is BIOS, BMC
	// or the model of the part, and nothing for the device itself; Detail the versions it has and the wanted one.
	Firmware = "life.firmware"
)

// ReturnDays is how long before its day an old part that is to be sent back is an issue. They are given some ten days:
// it is said early enough to pack it, and not while nobody has it out yet.
const ReturnDays = 3

// Return is an old part that is still to be sent back.
type Return struct{ Name, Due string }

// Off is a kind of part of a device whose firmware is another version than the wanted one.
type Off struct {
	Subject string
	// Have are the versions there are, and Want the wanted one. Newer says that a newer one would do as well.
	Have  []string
	Want  string
	Newer bool
}

// Life is what is on record of how long a device is looked after. The days are written as
// 2027-03-31; an empty one is not on record.
type Life struct {
	// Today is the installation's day, in the time zone of its settings.
	Today string
	// WarrantyEnds is the last day of the device's warranty.
	WarrantyEnds string
	// Model is the device's maker and model, and SupportEnds the last day the maker supports it.
	Model, SupportEnds string
	// Returns are the old parts of the device that are to be sent back by a day.
	Returns []Return
}

// life finds the issues of the record of the device's warranty and model.
func (c *checker) life() {
	l := c.in.Life
	// These are of a device in any state: the part is on a table by now.
	for _, r := range l.Returns {
		if days, ok := model.DaysBetween(l.Today, r.Due); ok && days <= ReturnDays {
			left, level := float64(days), Warning
			if days < 0 {
				// From here on the vendor may ask for the price of the new one.
				level = Critical
			}
			c.add(Issue{Code: ReturnDue, Subject: r.Name, Level: level, Value: &left, Detail: r.Due})
		}
	}
	// A planned device is not there yet, and one being taken out is on its way out: neither is
	// news for how long it is looked after.
	if l.Today == "" || c.in.Status == "planned" || c.in.Status == "decommissioning" {
		return
	}
	// From the day the notice begins to the last day of the warranty. Once it has ended, the
	// device's page and the list of devices say so: an issue for every device past its warranty
	// would stay open for years.
	if days, ok := model.DaysBetween(l.Today, l.WarrantyEnds); ok && days >= 0 && float64(days) <= c.in.Limits.WarrantyDays {
		left := float64(days)
		c.add(Issue{Code: WarrantyEnding, Level: Warning, Value: &left, Detail: l.WarrantyEnds})
	}
	// Both are days written the same way, which compare as text in the order they come.
	if l.SupportEnds != "" && l.SupportEnds < l.Today {
		c.add(Issue{Code: EndOfSupport, Subject: l.Model, Level: Warning, Detail: l.SupportEnds})
	}
}

// firmware finds the versions that are not the wanted ones.
func (c *checker) firmware() {
	// Whoever sets a device up or takes it out knows what is on it.
	if c.in.Status == "planned" || c.in.Status == "decommissioning" {
		return
	}
	for _, o := range c.in.Firmware {
		want := o.Want
		if o.Newer {
			want += orLater
		}
		c.add(Issue{Code: Firmware, Subject: o.Subject, Level: Warning, Detail: strings.Join(o.Have, ", ") + wanted + want})
	}
}

// The words between the versions of an issue. Whoever writes it in another language cuts it there (CutFirmware).
const (
	wanted  = ", wanted "
	orLater = " or later"
)

// CutFirmware gives the versions of an issue's detail: those there are, the wanted one, and whether a newer one would do.
func CutFirmware(detail string) (have, want string, newer bool) {
	at := strings.LastIndex(detail, wanted)
	if at < 0 {
		return detail, "", false
	}
	want, newer = strings.CutSuffix(detail[at+len(wanted):], orLater)
	return detail[:at], want, newer
}
