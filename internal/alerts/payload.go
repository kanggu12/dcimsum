package alerts

import (
	"strings"
)

// payload is the body for a channel's kind: what a webhook gets, and what a service's API is sent first.
func payload(d *Delivery) any {
	t := d.words()
	switch d.Channel.Kind {
	case "slack":
		return slack(&t)
	case "teams":
		return teams(&t)
	case "discord":
		return discord(d)
	case "googlechat":
		return googleChat(d)
	case "mattermost":
		return mattermost(d)
	case "telegram":
		return telegramMessage(d)
	case "ntfy":
		return ntfyMessage(d)
	case "pagerduty":
		return pagerdutyEvents(d)
	case "jira":
		j := jira{d: d}
		return map[string]any{"fields": j.fields(d.draft("dcimsum-0123456789abcdef"))}
	case "servicenow":
		n := serviceNow{d: d}
		return n.record(d.draft("dcimsum-0123456789abcdef"))
	}
	m := d.Message
	for _, list := range []*[]Fault{&m.Opened, &m.Ended, &m.Again, &m.Acked} {
		if *list == nil {
			*list = []Fault{}
		}
	}
	m.Refs = nil
	return struct {
		// Version counts up when a field changes its meaning or goes away, not when one is added.
		Version int    `json:"version"`
		ID      string `json:"id"`
		Message
		Title string `json:"title"`
		Text  string `json:"text"`
		// AckURL is where someone who is signed in says that they know of what is wrong.
		AckURL string `json:"ack_url"`
	}{1, d.Key, m, t.Title, t.plainText(), t.Ack}
}

// words is the message as its channel says it.
func (d *Delivery) words() MessageText {
	return d.Message.words(how{lang: d.Channel.Language, zone: d.Zone, key: d.Key, title: d.Channel.TitleTemplate, line: d.Channel.LineTemplate})
}

// slackTones are the colours of the strip beside an attachment: Slack's own names for three, which Mattermost and
// Rocket.Chat know as well.
var slackTones = map[string]string{"critical": "danger", "warning": "warning", "good": "good", "plain": "#8a8f98"}

const (
	// Slack folds the text of an attachment of five line breaks or more, or of 700 characters, and takes twenty
	// attachments at most.
	slackLines = 4
	slackMost  = 19
)

// slack is a message for a Slack incoming webhook, and for the servers that take the same shape
// (Mattermost, Rocket.Chat). The first line is the text, which is what a phone shows of it; the faults are
// attachments, as only those have a strip of colour. Blocks in them would look the same, and only Slack itself
// shows them.
func slack(t *MessageText) any {
	head := "*" + slackText(t.Site+": "+t.Title) + "*"
	if t.Link != "" {
		// With what is wrong behind the whole line.
		head = "*<" + t.Link + "|" + slackText(t.Site+": "+t.Title) + ">*"
	}
	if t.Body != "" {
		head += "\n" + slackText(t.Body)
	}
	type attachment struct {
		Color    string   `json:"color"`
		Fallback string   `json:"fallback"`
		Pretext  string   `json:"pretext,omitempty"`
		Text     string   `json:"text"`
		Markdown []string `json:"mrkdwn_in"`
	}
	var out []attachment
	for i, p := range t.Parts {
		// One is left for each part that follows; what is over that stands in the last one of this part, which
		// Slack folds.
		most := slackMost - (len(t.Parts) - 1 - i)
		var now *attachment
		tone, n := "", 0
		start := func(color string) {
			out = append(out, attachment{Color: slackTones[color], Markdown: []string{"text", "pretext"}})
			now, tone, n = &out[len(out)-1], color, 0
		}
		for j, l := range p.Lines {
			s := ""
			if l.Level != "" {
				s = "*" + slackText(l.Level) + "*  "
			}
			if s += slackText(l.What); l.Where != "" {
				s += "  _" + slackText(l.Where) + "_"
			}
			if l.URL != "" && l.Level != "" {
				// The word that says how serious it is leads to the fault.
				s = strings.Replace(s, "*"+slackText(l.Level)+"*", "*<"+l.URL+"|"+slackText(l.Level)+">*", 1)
			}
			if now == nil || len(out) < most && (tone != l.Tone || n >= slackLines || len(now.Text)+len(s) > 690) {
				start(l.Tone)
			}
			if j == 0 && p.Head != "" {
				now.Pretext = "*" + slackText(p.Head) + "*"
			}
			if now.Text != "" {
				now.Text += "\n"
			}
			now.Text += s
			now.Fallback = l.What
			n++
		}
		if p.Rest != "" && now != nil {
			now.Text += "\n" + slackText(p.Rest)
		}
	}
	var links []string
	for _, l := range [][2]string{{t.Ack, t.AckText}, {t.Link, t.LinkText}} {
		if l[0] != "" {
			links = append(links, "<"+l[0]+"|"+slackText(l[1])+">")
		}
	}
	if len(links) > 0 {
		out = append(out, attachment{Color: slackTones["plain"], Fallback: t.LinkText, Text: strings.Join(links, "    "), Markdown: []string{"text"}})
	}
	return map[string]any{"text": head, "attachments": out}
}

// slackText escapes the three characters Slack's markup is made with, after which nothing in a
// device's name can be a link or call a whole channel. Between two stars or underscores of the
// message's own, one in the text would end them early.
func slackText(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "*", "∗").Replace(s)
}

// teamsTones are the styles of a container and of a text of a card, since its version 1.2.
var teamsTones = map[string]string{"critical": "attention", "warning": "warning", "good": "good", "plain": "emphasis"}

// teams is a message for a Teams webhook: a workflow with the trigger "When a Teams webhook
// request is received", which takes an Adaptive Card in an envelope of this shape. The older
// connectors of Microsoft 365 took a card of their own and no longer exist.
func teams(t *MessageText) any {
	type block map[string]any
	say := func(text string, more block) block {
		b := block{"type": "TextBlock", "text": teamsText(text), "wrap": true}
		for k, v := range more {
			b[k] = v
		}
		return b
	}
	// The title stands in the colour of the worst of it, from edge to edge.
	title := []block{say(t.Site+": "+t.Title, block{"weight": "Bolder", "size": "Medium"})}
	if t.Body != "" {
		title = append(title, say(t.Body, block{"spacing": "Small"}))
	}
	body := []block{{"type": "Container", "style": teamsTones[t.Tone], "bleed": true, "items": title}}
	for _, p := range t.Parts {
		if p.Head != "" {
			body = append(body, say(p.Head, block{"weight": "Bolder", "separator": true}))
		}
		for _, l := range p.Lines {
			what := teamsText(l.What)
			if l.Level != "" {
				what = "**" + teamsText(l.Level) + "**  " + what
			}
			line := block{"type": "Container", "style": teamsTones[l.Tone], "spacing": "Small", "items": []block{{"type": "TextBlock", "text": what, "wrap": true}}}
			if l.Where != "" {
				line["items"] = append(line["items"].([]block), say(l.Where, block{"isSubtle": true, "spacing": "None", "size": "Small"}))
			}
			if l.URL != "" {
				line["selectAction"] = block{"type": "Action.OpenUrl", "url": l.URL}
			}
			body = append(body, line)
		}
		if p.Rest != "" {
			body = append(body, say(p.Rest, nil))
		}
	}
	card := block{
		"$schema": "http://adaptivecards.io/schemas/adaptive-card.json",
		"type":    "AdaptiveCard", "version": "1.2", "body": body,
		"msteams": block{"width": "Full"},
	}
	var actions []block
	for _, l := range [][2]string{{t.Ack, t.AckText}, {t.Link, t.LinkText}} {
		if l[0] != "" {
			actions = append(actions, block{"type": "Action.OpenUrl", "title": l[1], "url": l[0]})
		}
	}
	if actions != nil {
		card["actions"] = actions
	}
	return block{"type": "message", "attachments": []block{{
		"contentType": "application/vnd.microsoft.card.adaptive", "contentUrl": nil, "content": card,
	}}}
}

// teamsText keeps a text from being read as the Markdown a card takes: bold, lists and links.
func teamsText(s string) string {
	s = strings.NewReplacer(`\`, `\\`, "*", `\*`, "[", `\[`, "]", `\]`).Replace(s)
	// Underscores count only at the edge of a word, and names of devices have them inside.
	return strings.ReplaceAll(strings.ReplaceAll(s, " _", ` \_`), "_ ", `\_ `)
}
