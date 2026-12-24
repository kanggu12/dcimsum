package alerts

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The messengers besides Slack and Teams: Discord, Google Chat and Mattermost by a webhook, Telegram and ntfy by
// their own APIs. Each has a form of its own, limits of length, and words for what it does not take.

// units is how long a text is in UTF-16 units, which is how the longest of the ways to count a character counts it.
func units(s string) int { return len(utf16.Encode([]rune(s))) }

// cut is a text of at most n UTF-16 units, with an ellipsis where something is gone.
func cut(s string, n int) string {
	if units(s) <= n {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && units(string(r)) >= n {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

// complaint is what a service says of a message that it does not take, out of the JSON that each of them answers in a
// form of its own, and how long it asks to wait. An answer that is no JSON is what something on the way there said.
func complaint(said []byte) (text string, wait time.Duration) {
	var v struct {
		// Discord and PagerDuty say message, ntfy and Telegram a text of their own.
		Message     string          `json:"message"`
		Description string          `json:"description"`
		Errors      json.RawMessage `json:"errors"`
		// Google and ServiceNow have it one further down, and ntfy has a text here.
		Error json.RawMessage `json:"error"`
		// Jira's are a list and an object by field.
		Messages   []string `json:"errorMessages"`
		RetryAfter float64  `json:"retry_after"`
		Parameters struct {
			RetryAfter float64 `json:"retry_after"`
		} `json:"parameters"`
	}
	if json.Unmarshal(said, &v) != nil {
		if s := strings.TrimSpace(string(said)); !strings.HasPrefix(s, "<") {
			return s, 0
		}
		return "", 0
	}
	parts := append([]string{v.Message, v.Description}, v.Messages...)
	var deeper struct{ Message, Detail string }
	var one string
	if json.Unmarshal(v.Error, &one) == nil {
		parts = append(parts, one)
	} else if json.Unmarshal(v.Error, &deeper) == nil {
		parts = append(parts, deeper.Message, deeper.Detail)
	}
	var list []string
	var fields map[string]any
	if json.Unmarshal(v.Errors, &list) == nil {
		parts = append(parts, list...)
	} else if json.Unmarshal(v.Errors, &fields) == nil {
		names := make([]string, 0, len(fields))
		for k := range fields {
			names = append(names, k)
		}
		slices.Sort(names)
		for _, k := range names {
			if s, ok := fields[k].(string); ok {
				parts = append(parts, k+": "+s)
			}
		}
	}
	parts = slices.DeleteFunc(parts, func(s string) bool { return strings.TrimSpace(s) == "" })
	// A number of seconds that somebody else gave: an hour at most, as with the header.
	seconds := min(max(v.RetryAfter, v.Parameters.RetryAfter, 0), 3600)
	return strings.Join(slices.Compact(parts), ": "), time.Duration(seconds * float64(time.Second))
}

// judge says why a service that knows who asks did not take something.
func judge(d *Delivery, a *answer) {
	if a.out.Error != "status" {
		return
	}
	text, wait := complaint(a.said)
	a.out.Detail = hide(plain(strings.TrimSpace(text)), d.Secret)
	if a.out.Status == http.StatusTooManyRequests {
		a.out.After = max(a.out.After, wait)
	}
	switch a.out.Status {
	case http.StatusUnauthorized:
		a.out.Error = "auth"
	case http.StatusForbidden:
		a.out.Error = "permission"
	case http.StatusNotFound:
		a.out.Error = "recipient"
	}
}

// send posts a message as JSON.
func (s *Sender) send(ctx context.Context, d *Delivery, address string, header map[string]string, v any) answer {
	body, err := json.Marshal(v)
	if err != nil {
		return answer{out: outcome{Error: "protocol", Detail: err.Error()}}
	}
	a := s.ask(ctx, d.Secret, http.MethodPost, address, header, body, 64<<10)
	judge(d, &a)
	return a
}

// hook sends to the webhooks of a Discord, a Google Chat and a Mattermost.
func (s *Sender) hook(ctx context.Context, d *Delivery) outcome {
	u, err := url.Parse(d.Secret.Address)
	if err != nil || d.Secret.Address == "" {
		return outcome{Error: "address", Detail: "the channel has no address"}
	}
	q := u.Query()
	switch d.Channel.Kind {
	case "discord":
		// Without it Discord says that it took a message before it looked at it.
		q.Set("wait", "true")
	case "googlechat":
		// What is said later of an issue goes under the message that told of it, where the space has threads.
		q.Set("messageReplyOption", "REPLY_MESSAGE_FALLBACK_TO_NEW_THREAD")
	}
	u.RawQuery = q.Encode()
	a := s.send(ctx, d, u.String(), nil, payload(d))
	if a.out.Error == "permission" || a.out.Error == "auth" {
		// The key in the address is all there is to sign in with: a wrong one is a wrong address.
		a.out.Error = "recipient"
	}
	return a.out
}

// The colours of the strips, which are those of the pages as numbers.
var strips = map[string]int{"critical": 0xe5484d, "warning": 0xe5a50a, "good": 0x30a46c, "plain": 0x8a8f98}

// links are where a message leads, the one that says so first.
func (t *MessageText) links() [][2]string {
	var out [][2]string
	for _, l := range [][2]string{{t.Ack, t.AckText}, {t.Link, t.LinkText}} {
		if l[0] != "" {
			out = append(out, l)
		}
	}
	return out
}

// Discord takes ten embeds of 6000 characters in all, a title of 256 and a text of 4096.
const (
	discordEmbeds = 10
	discordAll    = 6000
	discordTitle  = 256
	discordText   = 4096
)

type discordEmbed struct {
	Title       string `json:"title,omitempty"`
	URL         string `json:"url,omitempty"`
	Description string `json:"description,omitempty"`
	Color       int    `json:"color"`
}

// discord is a message as embeds, as only those have a strip of colour: one for the issues that are equally
// serious and follow each other.
func discord(d *Delivery) any {
	list := fit(d.words(), func(t *MessageText) ([]discordEmbed, bool) {
		head := discordEmbed{Title: cut(markdown(t.Site+": "+t.Title), discordTitle), URL: t.Link, Color: strips[t.Tone], Description: markdown(t.Body)}
		out := []discordEmbed{head}
		add := func(text string) {
			now := &out[len(out)-1].Description
			if *now != "" {
				*now += "\n"
			}
			*now += text
		}
		tone := t.Tone
		for _, p := range t.Parts {
			if p.Head != "" {
				add("\n**" + markdown(p.Head) + "**")
			}
			for _, l := range p.Lines {
				if l.Tone != tone {
					out, tone = append(out, discordEmbed{Color: strips[l.Tone]}), l.Tone
				}
				add(markdownLine(&l))
			}
			if p.Rest != "" {
				add(markdown(p.Rest))
			}
		}
		var links []string
		for _, l := range t.links() {
			links = append(links, "["+markdown(l[1])+"]("+l[0]+")")
		}
		if links != nil {
			add("\n" + strings.Join(links, "  "))
		}
		all, fits := 0, len(out) <= discordEmbeds
		for i := range out {
			n := units(out[i].Description)
			all += n + units(out[i].Title)
			fits = fits && n <= discordText
		}
		return out, fits && all <= discordAll
	})
	return map[string]any{"embeds": list, "allowed_mentions": map[string]any{"parse": []string{}}}
}

// markdownLine is an issue as Discord and Mattermost take it: how serious it is, which leads to it, what, and under it
// where and since when.
func markdownLine(l *MessageLine) string {
	s := ""
	if l.Level != "" {
		s = "**" + markdown(l.Level) + "**  "
		if l.URL != "" {
			s = "[**" + markdown(l.Level) + "**](" + l.URL + ")  "
		}
	}
	s += markdown(l.What)
	if l.Where != "" {
		s += "\n" + markdown(l.Where)
	}
	return s
}

// markdown keeps a text from being read as markup, and from calling anybody: a name after @ is broken by a mark that
// does not show.
func markdown(s string) string {
	s = strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "~", `\~`, "`", "\\`", "|", `\|`, "[", `\[`, "]", `\]`, "<", `\<`, ">", `\>`, "@", "@\u200b").Replace(s)
	// These are markup only where a line begins.
	if strings.HasPrefix(s, "#") || strings.HasPrefix(s, "-") || strings.HasPrefix(s, "+") {
		s = `\` + s
	}
	return s
}

// mattermost is a message for the incoming webhook of a Mattermost. It has attachments as Slack does, and Markdown as
// it is in them: Slack's own marks for bold and for links are only half understood there.
func mattermost(d *Delivery) any {
	t := d.words()
	type attachment struct {
		Color     string `json:"color"`
		Fallback  string `json:"fallback"`
		Title     string `json:"title,omitempty"`
		TitleLink string `json:"title_link,omitempty"`
		Pretext   string `json:"pretext,omitempty"`
		Text      string `json:"text"`
	}
	colour := func(tone string) string { return fmt.Sprintf("#%06x", strips[tone]) }
	out := []attachment{{Color: colour(t.Tone), Fallback: markdown(t.Site + ": " + t.Title), Title: markdown(t.Site + ": " + t.Title), TitleLink: t.Link, Text: markdown(t.Body)}}
	tone := t.Tone
	for _, p := range t.Parts {
		pretext := ""
		if p.Head != "" {
			pretext = "**" + markdown(p.Head) + "**"
		}
		for _, l := range p.Lines {
			if l.Tone != tone || pretext != "" {
				out, tone = append(out, attachment{Color: colour(l.Tone), Fallback: markdown(l.What), Pretext: pretext}), l.Tone
				pretext = ""
			}
			now := &out[len(out)-1]
			if now.Text != "" {
				now.Text += "\n"
			}
			now.Text += markdownLine(&l)
		}
		if p.Rest != "" {
			out[len(out)-1].Text += "\n" + markdown(p.Rest)
		}
	}
	var links []string
	for _, l := range t.links() {
		links = append(links, "["+markdown(l[1])+"]("+l[0]+")")
	}
	if links != nil {
		out[len(out)-1].Text += "\n\n" + strings.Join(links, "  ")
	}
	return map[string]any{"attachments": out}
}

// Google Chat takes cards of 32 KB in all, and shows the first hundred widgets of one.
const (
	chatBytes   = 32 << 10
	chatWidgets = 100
)

// googleChat is a message as a card.
func googleChat(d *Delivery) any {
	type obj = map[string]any
	return fit(d.words(), func(t *MessageText) (obj, bool) {
		open := func(link string) obj { return obj{"openLink": obj{"url": link}} }
		widgets := 0
		var sections []obj
		if t.Body != "" {
			sections = append(sections, obj{"widgets": []obj{{"textParagraph": obj{"text": html.EscapeString(t.Body)}}}})
			widgets++
		}
		for _, p := range t.Parts {
			var list []obj
			for _, l := range p.Lines {
				w := obj{"text": html.EscapeString(l.What), "wrapText": true}
				if l.Level != "" {
					w["text"] = fmt.Sprintf(`<b><font color="#%06x">%s</font></b>  %s`, strips[l.Tone], html.EscapeString(l.Level), html.EscapeString(l.What))
				}
				if l.Where != "" {
					w["bottomLabel"] = html.EscapeString(l.Where)
				}
				if l.URL != "" {
					w["onClick"] = open(l.URL)
				}
				list = append(list, obj{"decoratedText": w})
			}
			if p.Rest != "" {
				list = append(list, obj{"textParagraph": obj{"text": html.EscapeString(p.Rest)}})
			}
			if len(list) == 0 {
				continue
			}
			section := obj{"widgets": list}
			if p.Head != "" {
				section["header"] = html.EscapeString(p.Head)
			}
			sections, widgets = append(sections, section), widgets+len(list)
		}
		var buttons []obj
		for _, l := range t.links() {
			buttons = append(buttons, obj{"text": l[1], "onClick": open(l[0])})
		}
		if buttons != nil {
			sections, widgets = append(sections, obj{"widgets": []obj{{"buttonList": obj{"buttons": buttons}}}}), widgets+1
		}
		out := obj{
			// What a phone shows of it, where a card cannot be drawn.
			"fallbackDescription": cut(t.Site+": "+t.Title, 1000),
			"cardsV2":             []obj{{"cardId": d.Key, "card": obj{"header": obj{"title": t.Title, "subtitle": t.Site}, "sections": sections}}},
			"thread":              obj{"threadKey": d.thread()},
		}
		b, err := json.Marshal(out)
		return out, err != nil || len(b) <= chatBytes && widgets <= chatWidgets
	})
}

// thread is the key of the message that this one follows, or its own.
func (d *Delivery) thread() string {
	if len(d.Message.Refs) > 0 {
		return d.Message.Refs[0]
	}
	return d.Key
}

// telegramServer is where Telegram's bots are.
const telegramServer = "https://api.telegram.org"

// telegramText is how long a message may be once its marks are read.
const telegramText = 4096

// Beside how serious an issue is, as Telegram has no colours: a circle in one.
var circles = map[string]string{"critical": "\U0001F534 ", "warning": "\U0001F7E1 ", "good": "\U0001F7E2 ", "plain": "\u26AA "}

// telegramMessage is a message for a chat.
func telegramMessage(d *Delivery) map[string]any {
	text := fit(d.words(), func(t *MessageText) (string, bool) {
		var b strings.Builder
		// n is how long it is without the marks.
		n := 0
		say := func(open, text, end string) {
			b.WriteString(open + telegramEscape(text) + end)
			n += units(text)
		}
		say("<b>", t.Site+": "+t.Title, "</b>")
		if t.Body != "" {
			say("\n", "\n"+t.Body, "")
		}
		for _, p := range t.Parts {
			if p.Head != "" {
				say("", "\n\n", "")
				say("<b>", p.Head, "</b>")
			} else {
				say("", "\n", "")
			}
			for _, l := range p.Lines {
				say("", "\n"+circles[l.Tone], "")
				if l.Level != "" {
					say("<b>", l.Level, "</b> ")
				}
				say("", " "+l.What, "")
				if l.Where != "" {
					say("\n<i>", l.Where, "</i>")
				}
			}
			if p.Rest != "" {
				say("\n", "\n"+p.Rest, "")
			}
		}
		for i, l := range t.links() {
			if i == 0 {
				say("\n\n", "", "")
			} else {
				say("   ", "", "")
			}
			say(`<a href="`+html.EscapeString(l[0])+`">`, l[1], "</a>")
		}
		return b.String(), n+20 <= telegramText
	})
	chat, topic, _ := strings.Cut(d.Channel.Target, "/")
	out := map[string]any{"chat_id": chat, "text": text, "parse_mode": "HTML", "link_preview_options": map[string]any{"is_disabled": true}}
	if n, err := strconv.ParseInt(topic, 10, 64); err == nil {
		out["message_thread_id"] = n
	}
	return out
}

// telegramEscape writes a text for the mode HTML, which knows three names of marks alone.
func telegramEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

// telegramAddress is a method of the bot whose token the channel has.
func telegramAddress(d *Delivery, method string) string {
	at := d.Channel.Server
	if at == "" {
		at = telegramServer
	}
	return at + "/bot" + d.Secret.Secret + "/" + method
}

// telegram sends to a chat.
func (s *Sender) telegram(ctx context.Context, d *Delivery) outcome {
	message := telegramMessage(d)
	a := s.send(ctx, d, telegramAddress(d, "sendMessage"), nil, message)
	var v struct {
		OK         bool `json:"ok"`
		Parameters struct {
			MovedTo int64 `json:"migrate_to_chat_id"`
		} `json:"parameters"`
	}
	known := json.Unmarshal(a.said, &v) == nil
	if a.out.Error == "status" && v.Parameters.MovedTo != 0 {
		// A group that became a supergroup has another id, and Telegram says which.
		message["chat_id"] = strconv.FormatInt(v.Parameters.MovedTo, 10)
		a = s.send(ctx, d, telegramAddress(d, "sendMessage"), nil, message)
		known = json.Unmarshal(a.said, &v) == nil
		if a.out.Error == "" {
			a.out.Detail = "the chat has the new id " + message["chat_id"].(string)
		}
	}
	switch {
	case a.out.Error == "" && (!known || !v.OK):
		return outcome{Error: "protocol", Status: a.out.Status, Again: true, Detail: "this is not an answer of Telegram"}
	case a.out.Status == http.StatusNotFound:
		// The token is in the address: a wrong one is an address that is not there.
		a.out.Error = "auth"
	case a.out.Status == http.StatusForbidden, a.out.Status == http.StatusBadRequest && strings.Contains(a.out.Detail, "chat not found"):
		// The bot was taken out of the chat, or was never in it.
		a.out.Error = "recipient"
	}
	return a.out
}

// telegramChats are the chats that wrote to a bot in the last day, which is the only way to learn the number of one.
func (s *Sender) telegramChats(ctx context.Context, d *Delivery) (*model.TicketChoices, outcome) {
	out := noChoices()
	a := s.ask(ctx, d.Secret, http.MethodGet, telegramAddress(d, "getMe"), nil, nil, 64<<10)
	judge(d, &a)
	if a.out.Status == http.StatusNotFound {
		a.out.Error = "auth"
	}
	var me struct {
		Result struct {
			UserName string `json:"username"`
		} `json:"result"`
	}
	if !parsed(&a, &me) {
		return nil, a.out
	}
	if me.Result.UserName != "" {
		out.Account = "@" + plain(me.Result.UserName)
	}
	// Read and not taken: whoever else asks for them finds them there.
	a = s.ask(ctx, d.Secret, http.MethodGet, telegramAddress(d, "getUpdates")+"?limit=100", nil, nil, ticketAnswer)
	judge(d, &a)
	type chat struct {
		ID    int64  `json:"id"`
		Title string `json:"title"`
		Name  string `json:"username"`
		First string `json:"first_name"`
	}
	type said struct {
		Chat   chat  `json:"chat"`
		Thread int64 `json:"message_thread_id"`
		Topic  bool  `json:"is_topic_message"`
	}
	var v struct {
		Result []struct {
			Message *said `json:"message"`
			Post    *said `json:"channel_post"`
			Member  *said `json:"my_chat_member"`
		} `json:"result"`
	}
	if !parsed(&a, &v) {
		// Another program of theirs takes them, and the number has to be typed.
		return out, outcome{Status: http.StatusOK}
	}
	for _, u := range v.Result {
		for _, m := range []*said{u.Message, u.Post, u.Member} {
			if m == nil || m.Chat.ID == 0 {
				continue
			}
			c := model.TicketChoice{Value: strconv.FormatInt(m.Chat.ID, 10), Label: plain(cmp.Or(m.Chat.Title, m.Chat.First, m.Chat.Name))}
			if m.Topic && m.Thread != 0 {
				c.Value += "/" + strconv.FormatInt(m.Thread, 10)
			}
			if !slices.Contains(out.Targets, c) && len(out.Targets) < mostChoices {
				out.Targets = append(out.Targets, c)
			}
		}
	}
	return out, outcome{Status: http.StatusOK}
}

// ntfyServer is the one that its makers run.
const ntfyServer = "https://ntfy.sh"

// An ntfy keeps a message of up to 4096 bytes as one, and makes a file of a longer one; a title is up to 1 KB.
const (
	ntfyText  = 4096
	ntfyTitle = 1000
)

// How loud a phone is, from 1 to 5, and the picture before the title, which ntfy has by these names.
var (
	ntfyLoud = map[string]int{"critical": 5, "warning": 4, "good": 3, "plain": 2}
	ntfyTags = map[string][]string{"critical": {"rotating_light"}, "warning": {"warning"}, "good": {"white_check_mark"}, "plain": {"information_source"}}
)

// ntfyMessage is a message for a topic.
func ntfyMessage(d *Delivery) map[string]any {
	t := d.words()
	title := t.Site + ": " + t.Title
	for len(title) > ntfyTitle {
		title = cut(title, units(title)-10)
	}
	out := map[string]any{"topic": d.Channel.Target, "title": title, "priority": ntfyLoud[t.Tone], "tags": ntfyTags[t.Tone]}
	out["message"] = fit(t, func(t *MessageText) (string, bool) {
		var b strings.Builder
		if t.Body != "" {
			b.WriteString(t.Body + "\n\n")
		}
		for i, p := range t.Parts {
			if i > 0 {
				b.WriteString("\n")
			}
			if p.Head != "" {
				b.WriteString(p.Head + "\n")
			}
			for _, l := range p.Lines {
				if l.Level != "" {
					b.WriteString(l.Level + ": ")
				}
				b.WriteString(l.What + "\n")
				if l.Where != "" {
					b.WriteString(l.Where + "\n")
				}
			}
			if p.Rest != "" {
				b.WriteString(p.Rest + "\n")
			}
		}
		s := strings.TrimSpace(b.String())
		return s, len(s) <= ntfyText
	})
	var actions []map[string]any
	for _, l := range t.links() {
		actions = append(actions, map[string]any{"action": "view", "label": l[1], "url": l[0]})
	}
	if actions != nil {
		out["actions"], out["click"] = actions, t.Link
	}
	return out
}

// ntfy sends to a topic.
func (s *Sender) ntfy(ctx context.Context, d *Delivery) outcome {
	at := d.Channel.Server
	if at == "" {
		at = ntfyServer
	}
	var header map[string]string
	if d.Secret.Secret != "" {
		header = map[string]string{"Authorization": "Bearer " + d.Secret.Secret}
	}
	a := s.send(ctx, d, at, header, ntfyMessage(d))
	return a.out
}

// basic is the header of a sign-in with a name and a password.
func basic(user, password string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+password))
}
