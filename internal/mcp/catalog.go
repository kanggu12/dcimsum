package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// catalog is every operation of the API, read from the description the API serves of itself. A
// server of another version than this program then shows its own operations.
type catalog struct {
	mu  sync.Mutex
	at  time.Time
	doc *apiDoc
}

// apiDoc is the description as it was read once. It is not changed after, so any number of calls
// can look in it at the same time.
type apiDoc struct {
	ops  []*operation
	byID map[string]*operation
	// schemas are the named schemas of the description.
	schemas map[string]json.RawMessage
}

// catalogAge is how long the description is kept. A server somewhere else can be updated while
// this program runs.
const catalogAge = 10 * time.Minute

// operation is one operation of the API.
type operation struct {
	ID          string           `json:"operationId"`
	Summary     string           `json:"summary"`
	Description string           `json:"description"`
	Tags        []string         `json:"tags"`
	Parameters  []parameter      `json:"parameters"`
	RequestBody *body            `json:"requestBody"`
	Responses   map[string]*body `json:"responses"`
	Method      string           `json:"-"`
	Path        string           `json:"-"`
	Role        string           `json:"-"`
}

// parameter is a parameter in the path, the query or a header.
type parameter struct {
	Name        string          `json:"name"`
	In          string          `json:"in"`
	Required    bool            `json:"required"`
	Description string          `json:"description"`
	Explode     *bool           `json:"explode"`
	Schema      json.RawMessage `json:"schema"`
}

// body is what a request or an answer carries, by its type.
type body struct {
	Required bool `json:"required"`
	Content  map[string]struct {
		Schema json.RawMessage `json:"schema"`
	} `json:"content"`
}

// leftOut are the operations api_call does not take, with what is said of each. Those of signing
// in, of the first run, of passwords and of tokens take or give a secret, which does not belong in
// a conversation.
var leftOut = map[string]string{
	"login":              "signing in takes a password",
	"logout":             "signing out ends the sign-in this connection uses",
	"getSetup":           "the first run is done in the web interface",
	"setupAdmin":         "the first run takes the first admin's password",
	"setupInstall":       "the first run is done in the web interface",
	"setupFinish":        "the first run is done in the web interface",
	"changePassword":     "it takes passwords",
	"setUserPassword":    "it takes a password",
	"beginSecondStep":    "its answer is the secret of the second step",
	"confirmSecondStep":  "it takes a code of the second step, and its answer is the recovery codes",
	"renewRecoveryCodes": "it takes a code of the second step, and its answer is the recovery codes",
	"endSecondStep":      "it takes a code of the second step",
	"createUser":         "it takes the new user's password",
	"createToken":        "its answer is a token",
	"createGatewayToken": "its answer is a token",
	"linkGateway":        "a gateway connects with it",
	"createCalendar":     "its answer is an address with a key in it",
	"readCalendar":       "its address has a key in it; list_maintenance has the same",
	"events":             "its answer is a stream that does not end",
	"openConsole":        "a console is for a person to type into",
	"streamConsole":      "a console is for a person to type into",
	"openKVM":            "a graphical console is for a person to look at",
	"streamKVM":          "a graphical console is for a person to look at",

	"startOpenID":            "signing in with a provider takes a browser",
	"finishOpenID":           "signing in with a provider takes a browser",
	"startSAML":              "signing in with a provider takes a browser",
	"takeSAML":               "signing in with a provider takes a browser",
	"finishSAML":             "signing in with a provider takes a browser",
	"createIdentityProvider": "who can sign in is set by a person in the web interface",
	"updateIdentityProvider": "who can sign in is set by a person in the web interface",
	"deleteIdentityProvider": "who can sign in is set by a person in the web interface",
	"testIdentityProvider":   "who can sign in is set by a person in the web interface",
	"tryIdentityProvider":    "signing in with a provider takes a browser",
	"getIdentityProviderTry": "only the admin who began it in a browser can look at it",
	"readSAMLMetadata":       "who can sign in is set by a person in the web interface",
	"addSAMLKey":             "who can sign in is set by a person in the web interface",
	"deleteSAMLKey":          "who can sign in is set by a person in the web interface",
}

// secretsApart is why these are left out.
const secretsApart = "api_call leaves out signing in and out, the first run, passwords, making tokens and setting up identity providers, as secrets do not belong in a conversation, the stream of events, and opening a console and looking at one"

// needsRole finds the role in an operation's description, where the API writes it.
var needsRole = regexp.MustCompile(`Needs the (viewer|operator|admin) role`)

// load gives the description, and reads it when there is none or it is old.
func (k *catalog) load(ctx context.Context, c *call) (*apiDoc, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.doc != nil && time.Since(k.at) < catalogAge {
		return k.doc, nil
	}
	var doc struct {
		Paths      map[string]map[string]*operation `json:"paths"`
		Components struct {
			Schemas map[string]json.RawMessage `json:"schemas"`
		} `json:"components"`
	}
	if err := c.get(ctx, "/openapi.json", nil, &doc); err != nil {
		// One that was read is better than none while the server is away.
		if k.doc != nil {
			return k.doc, nil
		}
		return nil, fmt.Errorf("reading the description of the API: %w", err)
	}
	ops, ids := []*operation{}, map[string]*operation{}
	for path, methods := range doc.Paths {
		for method, o := range methods {
			o.Method, o.Path, o.Role = strings.ToUpper(method), path, "none"
			if m := needsRole.FindStringSubmatch(o.Description); m != nil {
				o.Role = m[1]
			}
			ops, ids[strings.ToLower(o.ID)] = append(ops, o), o
		}
	}
	slices.SortFunc(ops, func(a, b *operation) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Method, b.Method))
	})
	k.doc, k.at = &apiDoc{ops, ids, doc.Components.Schemas}, time.Now()
	return k.doc, nil
}

// find is the operation of an id. The error names the ones it may have meant.
func (k *apiDoc) find(id string) (*operation, error) {
	if o := k.byID[strings.ToLower(strings.TrimSpace(id))]; o != nil {
		return o, nil
	}
	text := "There is no operation " + strconv.Quote(id) + "."
	if like := k.search(strings.Join(splitWords(id), " "), ""); len(like) > 0 {
		text += " Close to it: " + few(like, func(o *operation) string { return o.ID }) + "."
	}
	return nil, wrong("operation", text)
}

// splitWords takes a name apart at its capital letters and at what is no letter: listDeviceRuns
// is list, device and runs. Letters are made small.
func splitWords(s string) []string {
	var out []string
	var w strings.Builder
	end := func() {
		if w.Len() > 0 {
			out = append(out, w.String())
			w.Reset()
		}
	}
	for _, r := range s {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			end()
			continue
		case unicode.IsUpper(r):
			end()
		}
		w.WriteRune(unicode.ToLower(r))
	}
	end()
	return out
}

// search finds operations by words, the best first: those with all the words, or with as many of
// them as any has.
func (k *apiDoc) search(text, method string) []*operation {
	var words []string
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		// One of a thing and many of it are the same word here.
		if len(w) > 3 {
			w = strings.TrimSuffix(w, "s")
		}
		words = append(words, w)
	}
	type hit struct {
		op           *operation
		found, score int
	}
	var hits []hit
	most := 0
	for _, o := range k.ops {
		if method != "" && !strings.EqualFold(method, o.Method) {
			continue
		}
		h := hit{op: o}
		name := strings.ToLower(o.ID + " " + strings.Join(splitWords(o.ID), " ") + " " + o.Summary)
		place := strings.ToLower(o.Path + " " + strings.Join(o.Tags, " ") + " " + o.Method)
		rest := strings.ToLower(o.Description)
		for _, w := range words {
			switch {
			case strings.Contains(name, w):
				h.score += 4
			case strings.Contains(place, w):
				h.score += 2
			case strings.Contains(rest, w):
				h.score++
			default:
				continue
			}
			h.found++
		}
		if h.found > 0 || len(words) == 0 {
			most = max(most, h.found)
			hits = append(hits, h)
		}
	}
	hits = slices.DeleteFunc(hits, func(h hit) bool { return h.found < most })
	slices.SortStableFunc(hits, func(a, b hit) int { return cmp.Compare(b.score, a.score) })
	out := make([]*operation, len(hits))
	for i, h := range hits {
		out[i] = h.op
	}
	return out
}

// named is a schema by its name, as the API writes it.
func (k *apiDoc) named(name string) json.RawMessage { return k.schemas[name] }

// schema writes a schema with the named ones it refers to in their place, down to depth of them
// inside each other; below that only the name is there.
func (k *apiDoc) schema(raw json.RawMessage, depth int) any {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	return k.resolve(v, depth)
}

func (k *apiDoc) resolve(v any, depth int) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	if ref, ok := m["$ref"].(string); ok {
		name := ref[strings.LastIndexByte(ref, '/')+1:]
		if depth == 0 {
			return map[string]any{"type": "object", "title": name}
		}
		out, _ := k.schema(k.schemas[name], depth-1).(map[string]any)
		if text, ok := m["description"]; ok && out != nil {
			out["description"] = text
		}
		return out
	}
	out := map[string]any{}
	for key, x := range m {
		switch key {
		// What only a generator of code needs, and what comes with every object here.
		case "format", "examples", "readOnly", "$schema":
		case "additionalProperties":
			if _, named := x.(map[string]any); named {
				out[key] = k.resolve(x, depth)
			}
		case "properties":
			props := map[string]any{}
			for name, p := range x.(map[string]any) {
				props[name] = k.resolve(p, depth)
			}
			out[key] = props
		case "items":
			out[key] = k.resolve(x, depth)
		default:
			out[key] = x
		}
	}
	return out
}

// schemaRoom is how much of a description the schema of the answer may take, in bytes.
const schemaRoom = 16_000

// described is one operation as api_describe shows it.
func (k *apiDoc) described(o *operation) any {
	type shownParameter struct {
		Name        string `json:"name"`
		In          string `json:"in"`
		Required    bool   `json:"required,omitempty"`
		Description string `json:"description,omitempty"`
		Schema      any    `json:"schema,omitempty"`
	}
	out := struct {
		Operation   string           `json:"operation"`
		Method      string           `json:"method"`
		Path        string           `json:"path"`
		Role        string           `json:"role"`
		Summary     string           `json:"summary"`
		Description string           `json:"description,omitempty"`
		LeftOut     string           `json:"left_out,omitempty"`
		Parameters  []shownParameter `json:"parameters,omitempty"`
		Version     string           `json:"version,omitempty"`
		Body        any              `json:"body,omitempty"`
		Answer      any              `json:"answer,omitempty"`
	}{Operation: o.ID, Method: o.Method, Path: o.Path, Role: o.Role, Summary: o.Summary, LeftOut: leftOut[o.ID]}
	// The role is said once.
	out.Description = strings.TrimSpace(strings.TrimPrefix(o.Description, "Needs the "+o.Role+" role."))
	for _, p := range o.Parameters {
		if p.In == "header" {
			if p.Name == ifMatch {
				out.Version = "A change is made from a version of the thing. api_call reads the present one and sends it, unless it is given one."
			}
			continue
		}
		s, _ := k.schema(p.Schema, 2).(map[string]any)
		// The API writes the same text twice, at the parameter and in its schema.
		delete(s, "description")
		out.Parameters = append(out.Parameters, shownParameter{Name: p.Name, In: p.In, Required: p.Required, Description: p.Description, Schema: s})
	}
	if o.RequestBody != nil {
		out.Body = k.schema(o.RequestBody.Content["application/json"].Schema, 8)
	}
	for _, status := range slices.Sorted(maps.Keys(o.Responses)) {
		r := o.Responses[status]
		if status == "default" {
			continue
		}
		answer := map[string]any{"status": status}
		for _, kind := range slices.Sorted(maps.Keys(r.Content)) {
			if kind != "application/json" {
				answer["type"] = kind
				continue
			}
			// As deep as there is room for: a device inside a job inside a page is rarely needed
			// whole, and the names left tell what is there.
			for depth := 6; depth >= 0; depth-- {
				answer["schema"] = k.schema(r.Content[kind].Schema, depth)
				if b, err := marshal(answer["schema"]); err == nil && len(b) <= schemaRoom {
					break
				}
			}
		}
		out.Answer = answer
		break
	}
	return out
}

// ifMatch is the header a change says its version in.
const ifMatch = "If-Match"

// versioned tells whether an operation is made from a version.
func (o *operation) versioned() bool {
	return slices.ContainsFunc(o.Parameters, func(p parameter) bool { return p.Name == ifMatch })
}

// fill puts the values in the path.
func (o *operation) fill(values map[string]any) (string, error) {
	path := o.Path
	known := map[string]bool{}
	for _, p := range o.Parameters {
		if p.In != "path" {
			continue
		}
		known[p.Name] = true
		v := plainText(values[p.Name])
		if v == "" {
			return "", wrong("path."+p.Name, o.ID+" is "+o.Method+" "+o.Path+": give path."+p.Name+".")
		}
		path = strings.ReplaceAll(path, "{"+p.Name+"}", url.PathEscape(v))
	}
	for name := range values {
		if !known[name] {
			return "", wrong("path."+name, o.ID+" is "+o.Method+" "+o.Path+", which has no "+name+" in it.")
		}
	}
	return path, nil
}

// ask makes the query of the values given. One the operation does not have is said, as the API
// passes over it and would answer something else than was asked.
func (o *operation) ask(values map[string]any) (url.Values, error) {
	q := url.Values{}
	var names []string
	known := map[string]parameter{}
	for _, p := range o.Parameters {
		if p.In == "query" {
			names, known[p.Name] = append(names, p.Name), p
		}
	}
	for name, v := range values {
		p, ok := known[name]
		if !ok {
			text := o.ID + " has no query parameter " + strconv.Quote(name) + "."
			if len(names) > 0 {
				text += " It has " + and(names) + "."
			}
			return nil, wrong("query."+name, text)
		}
		if v == nil {
			continue
		}
		many, ok := v.([]any)
		if !ok {
			q.Set(name, plainText(v))
			continue
		}
		var texts []string
		for _, x := range many {
			texts = append(texts, plainText(x))
		}
		// A list is one value with commas, unless the description says one value each.
		if p.Explode != nil && !*p.Explode {
			q.Set(name, strings.Join(texts, ","))
		} else {
			q[name] = texts
		}
	}
	return q, nil
}

// plainText writes a value of a path or a query.
func plainText(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	}
	b, _ := marshal(v)
	return string(b)
}

// current reads the version a change is made from: the one the thing at the path has now.
func (c *call) current(ctx context.Context, o *operation, path string) (int64, error) {
	// Two things have no reading of their own at the path they are changed at.
	switch o.ID {
	case "updatePrefs":
		path = "/auth/me"
	case "putRoomPicture", "deleteRoomPicture":
		var r struct {
			Picture *struct {
				Version int64 `json:"version"`
			} `json:"picture"`
		}
		if err := c.get(ctx, strings.TrimSuffix(path, "/picture"), nil, &r); err != nil || r.Picture == nil {
			// A room without one is given its first from no version.
			return 0, err
		}
		return r.Picture.Version, nil
	}
	resp, err := c.request(ctx, &Request{Method: http.MethodGet, Path: path})
	if err != nil {
		return 0, err
	}
	if n, err := strconv.ParseInt(strings.Trim(strings.TrimPrefix(resp.Header.Get("ETag"), "W/"), `"`), 10, 64); err == nil {
		return n, nil
	}
	var v struct {
		Version int64 `json:"version"`
	}
	json.Unmarshal(resp.Body, &v)
	return v.Version, nil
}
