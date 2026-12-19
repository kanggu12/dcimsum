package alerts

import (
	"strings"
)

// payload is the body for a channel's kind of webhook.
func payload(d *Delivery) any {
	t := d.Message.words(d.Channel.Language, d.Zone)
	switch d.Channel.Kind {
	case "slack":
		return slack(&t)
	case "teams":
		return teams(&t)
	}
	if d.Message.Opened == nil {
		d.Message.Opened = []Fault{}
	}
	if d.Message.Ended == nil {
		d.Message.Ended = []Fault{}
	}
	return struct {
		// Version counts up when a field changes its meaning or goes away, not when one is added.
		Version int    `json:"version"`
		ID      string `json:"id"`
		Message
		Title string `json:"title"`
		Text  string `json:"text"`
	}{1, d.Key, d.Message, t.Title, t.plainText()}
}

// slack is a message for a Slack incoming webhook, and for the servers that take the same shape
// (Mattermost, Rocket.Chat). It is one text in Slack's markup: blocks would look the same and
// only Slack itself shows them.
func slack(t *text) any {
	var b strings.Builder
	b.WriteString("*" + slackText(t.Site+": "+t.Title) + "*\n")
	if t.Body != "" {
		b.WriteString(slackText(t.Body) + "\n")
	}
	for _, p := range t.Parts {
		if p.Head != "" {
			b.WriteString("\n*" + slackText(p.Head) + "*\n")
		}
		for _, l := range p.Lines {
			b.WriteString("*" + slackText(l.Level) + "*  " + slackText(l.What) + "\n")
			if l.Where != "" {
				b.WriteString("_" + slackText(l.Where) + "_\n")
			}
		}
		if p.Rest != "" {
			b.WriteString(slackText(p.Rest) + "\n")
		}
	}
	if t.Link != "" {
		b.WriteString("<" + t.Link + "|" + slackText(t.LinkText) + ">\n")
	}
	return map[string]any{"text": strings.TrimRight(b.String(), "\n")}
}

// slackText escapes the three characters Slack's markup is made with, after which nothing in a
// device's name can be a link or call a whole channel. Between two stars or underscores of the
// message's own, one in the text would end them early.
func slackText(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "*", "∗").Replace(s)
}

// teams is a message for a Teams webhook: a workflow with the trigger "When a Teams webhook
// request is received", which takes an Adaptive Card in an envelope of this shape. The older
// connectors of Microsoft 365 took a card of their own and no longer exist.
func teams(t *text) any {
	type block map[string]any
	say := func(text string, more block) block {
		b := block{"type": "TextBlock", "text": teamsText(text), "wrap": true}
		for k, v := range more {
			b[k] = v
		}
		return b
	}
	body := []block{say(t.Site+": "+t.Title, block{"weight": "Bolder", "size": "Medium"})}
	if t.Body != "" {
		body = append(body, say(t.Body, nil))
	}
	for _, p := range t.Parts {
		if p.Head != "" {
			body = append(body, say(p.Head, block{"weight": "Bolder", "separator": true}))
		}
		for _, l := range p.Lines {
			body = append(body, say(l.Level+"  "+l.What, nil))
			if l.Where != "" {
				body = append(body, say(l.Where, block{"isSubtle": true, "spacing": "None", "size": "Small"}))
			}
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
	if t.Link != "" {
		card["actions"] = []block{{"type": "Action.OpenUrl", "title": t.LinkText, "url": t.Link}}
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
