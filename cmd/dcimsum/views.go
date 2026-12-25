package main

// The saved views of the lists: the filters of a page under a name, used here as they are there.

import (
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

const viewsUsage = `Usage:
  dcimsum views list [--page devices|racks|issues|audit] [--json]
                                        your saved views and those shared with everybody
  dcimsum views save NAME ADDRESS [--shared]
                                        save the filters of a page under a name; ADDRESS is copied
                                        from the browser, or is written as "devices?kind=server"
  dcimsum views set NAME [--page P] [--name NEW] [--address ADDRESS] [--shared=true|false]
                                        rename a view, give it other filters, or share it
  dcimsum views delete NAME [--page P]  delete a view

The lists take one by its name, as in dcimsum devices --view "GPU servers". One that somebody else
shares is named OWNER/NAME when its name alone means more than one.
`

// savedView is a view as the command line uses it.
type savedView struct {
	ID      int64  `json:"id"`
	Version int64  `json:"version"`
	Page    string `json:"page"`
	Name    string `json:"name"`
	Query   string `json:"query"`
	Shared  bool   `json:"shared"`
	UserID  int64  `json:"user_id"`
	Owner   string `json:"owner"`
}

// viewNamed finds a view by its name, in any case. The server puts one's own first: those come
// before one of the same name that somebody shares.
func (c *apiClient) viewNamed(page, name string) (savedView, error) {
	list, _, err := listOf[savedView](c, "/views?page="+url.QueryEscape(page))
	if err != nil {
		return savedView{}, err
	}
	var me struct {
		User struct {
			ID int64 `json:"id"`
		} `json:"user"`
	}
	if _, err := c.do(http.MethodGet, "/auth/me", nil, &me); err != nil {
		return savedView{}, err
	}
	name = strings.TrimSpace(name)
	var own, others []savedView
	for _, v := range list {
		switch {
		case strings.EqualFold(v.Name, name) && v.UserID == me.User.ID:
			own = append(own, v)
		case strings.EqualFold(v.Name, name), strings.EqualFold(v.Owner+"/"+v.Name, name):
			others = append(others, v)
		}
	}
	found := own
	if len(found) == 0 {
		found = others
	}
	switch len(found) {
	case 0:
		return savedView{}, fmt.Errorf("there is no saved view %q (dcimsum views list shows them)", name)
	case 1:
		return found[0], nil
	}
	var all []string
	for _, v := range found {
		all = append(all, v.Owner+"/"+v.Name+" of "+v.Page)
	}
	return savedView{}, fmt.Errorf("%q is %s: say which with OWNER/NAME or --page", name, strings.Join(all, " and "))
}

// viewFilters is what a view asks the API for: the words of a page's address in those of the API's
// list. What the API leaves to the page, as the order of the racks, stays in the view.
func viewFilters(v savedView, now time.Time) (url.Values, error) {
	kept, err := url.ParseQuery(v.Query)
	if err != nil {
		return nil, fmt.Errorf("the view %q cannot be read: %w", v.Name, err)
	}
	q := url.Values{}
	for k := range kept {
		x := kept.Get(k)
		switch {
		case v.Page == "devices" && slices.Contains([]string{"drift", "failing", "never", "unconfirmed", "unplaced", "mounted", "collect_off", "warranty_ended", "support_ended"}, k):
			q.Set(k, strconv.FormatBool(x == "1"))
		case v.Page == "devices" && slices.Contains([]string{"q", "status", "kind", "room", "power", "health", "issue", "cluster", "node", "gateway", "access_path", "sort", "warranty_within", "warranty_month"}, k),
			v.Page == "issues" && slices.Contains([]string{"q", "state", "level", "code", "room", "acked"}, k),
			v.Page == "audit" && slices.Contains([]string{"q", "entity", "action"}, k),
			v.Page == "racks" && k == "q":
			q.Set(k, x)
		// The pages write what is of no team as -1.
		case (v.Page == "devices" || v.Page == "racks" || v.Page == "issues") && k == "team":
			if x == "-1" && v.Page != "issues" {
				q.Set("no_team", "true")
			} else {
				q.Set("team", x)
			}
		// By custom fields, which may be several.
		case (v.Page == "devices" || v.Page == "racks") && k == "field":
			q[k] = kept[k]
		case v.Page == "audit" && k == "user":
			q.Set("user_id", x)
		case v.Page == "audit" && k == "period":
			t, err := sinceTime(x, now)
			if err != nil {
				return nil, fmt.Errorf("the view %q has a time that cannot be read: %s", v.Name, x)
			}
			q.Set("since", t.UTC().Format(time.RFC3339))
		case v.Page == "racks" && k == "room":
			q.Set("room_id", x)
		}
	}
	return q, nil
}

// viewFlag adds --view to a list's flags. What it gives back puts the flags over the view's filters:
// a view with --status planned is the view, of the planned ones.
func viewFlag(fs *flag.FlagSet, page string) func(c *apiClient, flags url.Values) (url.Values, *savedView, error) {
	name := fs.String("view", "", "the filters of this saved view; the other flags come on top of them")
	return func(c *apiClient, flags url.Values) (url.Values, *savedView, error) {
		if *name == "" {
			return flags, nil, nil
		}
		v, err := c.viewNamed(page, *name)
		if err != nil {
			return nil, nil, err
		}
		q, err := viewFilters(v, time.Now())
		if err != nil {
			return nil, nil, err
		}
		for k, x := range flags {
			q[k] = x
		}
		return q, &v, nil
	}
}

// rackView cuts a list of racks down to what a view shows and puts it in the view's order, which
// the page does itself. raw is the same list as the server sent it, and stays beside it. fields are the custom fields,
// for the order of the choices of one.
func rackView(v *savedView, list []rackRow, raw []json.RawMessage, fields ...customField) ([]rackRow, []json.RawMessage) {
	if v == nil {
		return list, raw
	}
	kept, err := url.ParseQuery(v.Query)
	if err != nil {
		return list, raw
	}
	type pair struct {
		r   rackRow
		raw json.RawMessage
	}
	var pairs []pair
	for i, r := range list {
		ok := true
		switch s := r.Stats; kept.Get("show") {
		case "issues":
			ok = s != nil && s.Critical+s.Warning > 0 || r.OwnHealth != ""
		case "over":
			ok = s != nil && s.PowerW != nil && r.Budget != nil && *s.PowerW > float64(*r.Budget)
		case "heavy":
			ok = r.WeightKG != nil && r.MaxWeightKG != nil && *r.MaxWeightKG > 0 && *r.WeightKG > *r.MaxWeightKG
		case "free":
			// What is reserved is not free, though nothing is in it yet.
			ok = r.UsedU+r.ReservedU < r.HeightU
		}
		if ok {
			pairs = append(pairs, pair{r, raw[i]})
		}
	}
	// What a rack is ordered by; one that does not say comes last either way.
	key, down := strings.CutPrefix(kept.Get("sort"), "-")
	if !down {
		key = kept.Get("sort")
	}
	number := func(r rackRow) *float64 {
		n := 0.0
		switch key {
		case "units":
			n = float64(r.UsedU) / float64(max(1, r.HeightU))
		case "devices":
			n = float64(r.Devices)
		case "power":
			if r.Stats == nil || r.Stats.PowerW == nil && r.Devices > 0 {
				return nil
			}
			if r.Stats.PowerW != nil {
				n = *r.Stats.PowerW
			}
		case "weight":
			// As with power: what an empty rack holds weighs nothing, and otherwise it has to be entered.
			if r.WeightKG == nil && r.Devices > 0 {
				return nil
			}
			if r.WeightKG != nil {
				n = *r.WeightKG
			}
		case "inlet":
			if r.Stats == nil {
				return nil
			}
			return r.Stats.InletC
		case "drift":
			if r.Stats != nil {
				n = float64(r.Stats.Drift)
			}
		case "issues":
			// One critical device comes before any number of those with a warning, and what is open
			// on the rack itself counts as one device more of its level, as on the page.
			if r.Stats != nil {
				n = float64(r.Stats.Critical)*1e6 + float64(r.Stats.Warning)
			}
			switch r.OwnHealth {
			case "critical":
				n += 1e6
			case "warning":
				n++
			}
		case "checked":
			// Never checked is the oldest of all; a rack the checks do not name says nothing.
			if r.Checked == nil {
				return nil
			}
			n = float64(*r.Checked)
		}
		return &n
	}
	order := func(a, b pair) int {
		x, y := number(a.r), number(b.r)
		c := 0
		switch {
		case key == "name" || key == "":
			c = inOrder(a.r.Name, b.r.Name)
		case key == "room":
			c = inOrder(a.r.RoomName, b.r.RoomName)
		case key == "team" && a.r.Team != nil && b.r.Team != nil:
			c = inOrder(a.r.Team.Name, b.r.Team.Name)
		case key == "team":
			// One of no team is last either way.
			switch {
			case a.r.Team != nil:
				return -1
			case b.r.Team != nil:
				return 1
			}
			return 0
		case x == nil || y == nil:
			// Not turned round with the rest.
			switch {
			case x == nil && y == nil:
				return 0
			case x == nil:
				return 1
			}
			return -1
		default:
			c = cmp.Compare(*x, *y)
		}
		if down {
			return -c
		}
		return c
	}
	// By a custom field, and one that has none last either way.
	if own, ok := strings.CutPrefix(key, "field."); ok {
		of := model.CustomFieldInput{Key: own}
		if i := slices.IndexFunc(fields, func(f customField) bool { return f.Key == own }); i >= 0 {
			of = fields[i].CustomFieldInput
		}
		order = func(a, b pair) int {
			x, y := a.r.Fields[own], b.r.Fields[own]
			switch {
			case x == nil && y == nil:
				return 0
			case x == nil:
				return 1
			case y == nil:
				return -1
			case down:
				return byField(of, y, x)
			}
			return byField(of, x, y)
		}
	}
	slices.SortStableFunc(pairs, order)
	outList, outRaw := []rackRow{}, []json.RawMessage{}
	for _, p := range pairs {
		outList, outRaw = append(outList, p.r), append(outRaw, p.raw)
	}
	return outList, outRaw
}

// byField compares two values of a custom field as the lists are sorted by it: a choice by its place among the others.
func byField(f model.CustomFieldInput, a, b any) int {
	if f.Kind == model.FieldChoice {
		return cmp.Compare(slices.Index(f.Choices, model.FieldString(a)), slices.Index(f.Choices, model.FieldString(b)))
	}
	x, one := a.(float64)
	y, other := b.(float64)
	if one && other {
		return cmp.Compare(x, y)
	}
	// Yes and no as well: false stands before true.
	return cmp.Compare(strings.ToLower(model.FieldString(a)), strings.ToLower(model.FieldString(b)))
}

// inOrder compares two names as the pages order them: A2 before A10, capitals or not.
func inOrder(a, b string) int {
	switch {
	case model.NaturalLess(a, b):
		return -1
	case model.NaturalLess(b, a):
		return 1
	}
	return 0
}

// viewAddress reads the page and its filters from an address copied from the browser, or from what
// stands at its end: "devices?kind=server".
func viewAddress(s string) (page, query string, err error) {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil {
		return "", "", fmt.Errorf("%q is no address of a page", s)
	}
	page = strings.Trim(u.Path, "/")
	page = page[strings.LastIndexByte(page, '/')+1:]
	if !slices.Contains(model.ViewPages, page) {
		return "", "", fmt.Errorf("views are of the pages %s, not %q", strings.Join(model.ViewPages, ", "), page)
	}
	if u.RawQuery == "" {
		return "", "", errors.New("the address has no filters after a ?")
	}
	return page, u.RawQuery, nil
}

// viewsCmd lists, saves, changes and deletes saved views.
func viewsCmd(args []string, stdout, stderr io.Writer) error {
	what, rest, err := subcommand("views", viewsUsage, args, stdout)
	if err != nil {
		return err
	}
	l := newLook("views "+what, stdout, stderr)
	switch what {
	case "list":
		page := l.String("page", "", "only the views of this list: "+strings.Join(model.ViewPages, ", "))
		if err := parseOnlyFlags(l.FlagSet, rest); err != nil {
			return err
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		list, raw, err := listOf[savedView](c, "/views?page="+url.QueryEscape(*page))
		if err != nil {
			return err
		}
		if *l.asJSON {
			return printItems(stdout, raw)
		}
		var rows [][]string
		for _, v := range list {
			shared := ""
			if v.Shared {
				shared = "everybody"
			}
			rows = append(rows, []string{v.Page, v.Name, v.Owner, shared, v.Query})
		}
		if err := l.table([]string{"PAGE", "NAME", "OWNER", "SHARED WITH", "FILTERS"}, rows); err != nil {
			return err
		}
		l.counted(len(list), "view", "views")
		return nil
	case "save":
		shared := l.Bool("shared", false, "show it to everybody")
		words, err := parseFlags(l.FlagSet, rest)
		if err != nil {
			return err
		}
		if len(words) != 2 {
			return errors.New(`views save takes a name and an address, as in: dcimsum views save "GPU servers" "devices?kind=server&q=gpu"`)
		}
		page, query, err := viewAddress(words[1])
		if err != nil {
			return err
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		return l.changed(c, http.MethodPost, "/views", 0, savedView{Page: page, Name: words[0], Query: query, Shared: *shared}, "Saved")
	case "set", "delete":
		page := l.String("page", "", "the list it is of, when views of two lists have this name")
		var name, address *string
		var shared *bool
		if what == "set" {
			name = l.String("name", "", "its new name")
			address = l.String("address", "", "the address of the page with its new filters")
			shared = l.Bool("shared", false, "whether everybody has it")
		}
		words, err := parseFlags(l.FlagSet, rest)
		if err != nil {
			return err
		}
		if len(words) != 1 {
			return fmt.Errorf("views %s takes the name of one view", what)
		}
		given := map[string]bool{}
		l.Visit(func(f *flag.Flag) { given[f.Name] = true })
		if what == "set" && !given["name"] && !given["address"] && !given["shared"] {
			return errors.New("views set takes what to change: --name, --address or --shared")
		}
		c, err := loadClient()
		if err != nil {
			return err
		}
		v, err := c.viewNamed(*page, words[0])
		if err != nil {
			return err
		}
		path := "/views/" + strconv.FormatInt(v.ID, 10)
		if what == "delete" {
			if _, err := c.ask(http.MethodDelete, path, v.Version, nil, nil); err != nil {
				return err
			}
			fmt.Fprintf(stdout, "Deleted %s of %s\n", visible(v.Name), v.Page)
			return nil
		}
		next := v
		if given["name"] {
			next.Name = *name
		}
		if given["shared"] {
			next.Shared = *shared
		}
		if given["address"] {
			if next.Page, next.Query, err = viewAddress(*address); err != nil {
				return err
			}
			if next.Page != v.Page {
				return fmt.Errorf("%q is a view of %s, and that is an address of %s", v.Name, v.Page, next.Page)
			}
		}
		return l.changed(c, http.MethodPut, path, v.Version, next, "Changed")
	}
	return fmt.Errorf("views has no %q\n\n%s", what, strings.TrimRight(viewsUsage, "\n"))
}

// changed sends a view and says what is stored then.
func (l *look) changed(c *apiClient, method, path string, version int64, v savedView, word string) error {
	var got json.RawMessage
	if _, err := c.ask(method, path, version, map[string]any{"page": v.Page, "name": v.Name, "query": v.Query, "shared": v.Shared}, &got); err != nil {
		return err
	}
	if *l.asJSON {
		return l.json(got)
	}
	if err := json.Unmarshal(got, &v); err != nil {
		return err
	}
	// The name in quotes: of several words it ran into the line ("Saved Down nodes of devices").
	fmt.Fprintf(l.stdout, "%s %q of %s: %s\n", word, visible(v.Name), v.Page, visible(v.Query))
	return nil
}
