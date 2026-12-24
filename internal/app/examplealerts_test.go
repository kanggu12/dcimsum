package app

import (
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Only a channel that the example made, and that still goes to a name kept for examples, is answered here.
func TestExampleChannelsLeadNowhere(t *testing.T) {
	for at, want := range map[string]bool{"https://hooks.slack.example.com/…": true, "https://jira.example.com": true, "https://x.example": true, "https://example.com": true,
		"https://hooks.slack.com/…abcd": false, "https://example.com.evil.net": false, "https://notexample.com": false, "": false} {
		if got := keptForExamples(&model.AlertChannel{AddressHint: at}); got != want {
			t.Errorf("%q: %v", at, got)
		}
	}
	if !keptForExamples(&model.AlertChannel{AlertChannelFields: model.AlertChannelFields{Kind: "email", MailHost: "mail.example.com"}}) || keptForExamples(&model.AlertChannel{AlertChannelFields: model.AlertChannelFields{Kind: "email", MailHost: "mail.corp.net"}}) {
		t.Error("a mail server")
	}
}
