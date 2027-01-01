package example

import (
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
)

// Analysis is a root cause analysis of the example, with what is written into it once it is there.
type Analysis struct {
	model.RCAInput
	// Lines are what somebody wrote into its timeline.
	Lines []Line
	// First is the device whose issue it began with, which is marked in the timeline.
	First string
	// Return is the vendor's number of the case that its first action is about, if it is about one.
	Return string
	// Settled is when it was said to be done; 0 while it is not.
	Settled model.Millis
}

// Line is something that was written into the timeline of one, by how long after it began.
type Line struct {
	After time.Duration
	Text  string
}

// did is an action by the days after it began: when it is to be done by and when it was done, never for neither.
type did struct {
	kind, text, owner string
	due, done         int
}

const never = -1

// Analyses are the root cause analyses of the example: of the day that a switch failed, of a machine that hung, of the
// night on batteries, and one of what is wrong now, which somebody has just begun to write. issues are all there are of its
// machines. Each has the times of its issues, so that it fits what the other pages have of them.
func Analyses(issues []model.Issue, zone *time.Location) []Analysis {
	var out []Analysis
	add := func(a Analysis, of []model.Issue, actions ...did) {
		if len(of) == 0 {
			// Another example, without these machines.
			return
		}
		began := of[0].OpenedAt
		for _, i := range of {
			began = min(began, i.OpenedAt)
			a.Issues = append(a.Issues, model.RCAIssue{IssueID: i.ID})
		}
		day := func(n int) *string {
			if n == never {
				return nil
			}
			d := began.Time().In(zone).AddDate(0, 0, n).Format(time.DateOnly)
			return &d
		}
		for _, d := range actions {
			a.Actions = append(a.Actions, model.RCAAction{Kind: d.kind, Text: d.text, Owner: d.owner, DueOn: day(d.due), DoneOn: day(d.done)})
		}
		if a.State == model.RCADone {
			a.Settled = began + model.Millis(6*24*time.Hour/time.Millisecond)
		}
		out = append(out, a)
	}
	// those are the issues that are as told.
	those := func(is func(i *model.Issue) bool) (list []model.Issue) {
		for k := range issues {
			if is(&issues[k]) {
				list = append(list, issues[k])
			}
		}
		return list
	}
	const operations, network = "Operations team", "Network team"

	var cut model.Millis
	for _, i := range those(func(i *model.Issue) bool {
		return i.DeviceName == badSwitch && i.Code == health.NoSNMP && i.ClosedAt != nil
	}) {
		cut = i.OpenedAt
	}
	add(Analysis{First: badSwitch,
		Lines: []Line{
			{12 * time.Minute, "At the rack. The switch has no light on, its power supplies are fine."},
			{95 * time.Minute, "Found the spare switch. It was in the store room of the other building."},
			{152 * time.Minute, "The configuration is loaded, and the first servers answer."},
		},
		RCAInput: model.RCAInput{Title: "Rack " + badRack + " was cut off when its switch failed", State: model.RCADone, Severity: "critical",
			Summary: "The only switch of the rack turned itself off, and all of its servers were out of reach for a little under three hours. A spare switch took its place.",
			Impact:  "- The jobs on the nodes of the rack ended, and the scheduler started them again once the nodes were back.\n- Nothing outside the rack was touched.",
			Lessons: "**What went well:** the configuration was in the backup and took minutes to load.\n\n**What did not:** finding the spare took more than an hour. It was on no list.\n\n" +
				"| Part | Took |\n| --- | ---: |\n| To the rack | 12 min |\n| Finding the spare | 83 min |\n| Mounting and loading | 57 min |",
			Causes: []model.RCACause{
				{Role: "trigger", Kind: "hardware", Text: "The last fan of the switch stopped, and it turned itself off at its temperature limit."},
				{Role: "root", Kind: "design", Text: "Everything in the rack hangs on one switch.", Whys: model.Lines{
					"All servers of the rack were out of reach at once.", "Their only way out is the one switch.", "The rack was built for a test, and a second one was never added."}},
				{Role: "factor", Kind: "config", Text: "Its first fan had stopped days before. The alert went to a channel that nobody reads."},
			}}},
		those(func(i *model.Issue) bool {
			return cut != 0 && i.OpenedAt >= cut && i.OpenedAt < cut+model.Millis(5*time.Minute/time.Millisecond) && i.ClosedAt != nil && (i.DeviceName == badSwitch || i.RackName == badRack && i.Code == health.NoSSH)
		}),
		did{"fix", "Put the spare switch in, with the configuration of the old one.", network, never, 0},
		did{"detect", "Send the alerts of switches to the channel of the network team.", operations, 7, 4},
		did{"prevent", "Write down the spare switch where the other spares are, and buy a second one.", operations, 45, never},
		did{"prevent", "Give the rack a second switch, with each server on both.", network, badDay + 24, never})

	// The longest time that the machine that had most of them was away.
	var longest []model.Issue
	for _, i := range those(func(i *model.Issue) bool { return i.DeviceName == lemon && i.Code == health.NoSSH && i.ClosedAt != nil }) {
		if len(longest) == 0 || *i.ClosedAt-i.OpenedAt > *longest[0].ClosedAt-longest[0].OpenedAt {
			longest = []model.Issue{i}
		}
	}
	add(Analysis{First: lemon,
		RCAInput: model.RCAInput{Title: lemon + " hung, and came back with a restart", State: model.RCADone, Severity: "minor",
			Summary: "The server stopped answering and did nothing more. A restart through its BMC brought it back.",
			Impact:  "One job was lost, and ran again on another node.",
			Causes: []model.RCACause{{Role: "root", Kind: "hardware", Text: "The network card on its board resets itself, and the driver does not get it back.", Whys: model.Lines{
				"The server did not answer.", "Its network card was gone from the bus.", "The card resets itself now and then, in this server more than in all others."}}}}},
		longest,
		did{"fix", "Restart it through its BMC.", operations, never, 0},
		did{"prevent", "Have its board replaced.", operations, 30, 12})

	add(Analysis{First: outageUPS,
		RCAInput: model.RCAInput{Title: outageUPS + " ran on battery for 25 minutes", State: model.RCAReview, Severity: "minor",
			Summary: "The mains of one of the two feeds failed. " + outageUPS + " carried its half of the hall until they were back.",
			Impact:  "None: every server has a second feed.",
			Causes:  []model.RCACause{{Role: "root", Kind: "external", Text: "The utility lost a cable in the street."}}}},
		those(func(i *model.Issue) bool {
			return i.DeviceName == outageUPS && i.Code == health.PowerOnBattery && i.ClosedAt != nil
		}),
		did{"prevent", "Test its batteries under load: they have been used for the first time.", operations, 14, never},
		did{"detect", "Ask the utility for a message before it switches something.", operations, 30, never})

	add(Analysis{First: lostGPU, Return: "SR-2092870",
		RCAInput: model.RCAInput{Title: lostGPU + " lost one of its GPUs", State: model.RCADraft, Severity: "major",
			Summary: "A GPU fell off the bus while a job ran, and was not back after a cold start."}},
		those(func(i *model.Issue) bool {
			return i.DeviceName == lostGPU && i.ClosedAt == nil && (i.Code == health.GPULost || i.Code == health.BMCLog && strings.Contains(i.Subject+i.Detail, "bus"))
		}),
		did{"fix", "Have the GPU replaced.", operations, 2, never})
	return out
}
