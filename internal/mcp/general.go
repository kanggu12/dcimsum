package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strconv"
	"strings"
)

// The three general tools reach every operation of the API, for what the other tools do not cover.

type searchInput struct {
	Query  string `json:"query" maxLength:"200" doc:"Words of what to do or look up, as: patch cable color, or import csv. Empty lists everything."`
	Method string `json:"method,omitempty" enum:"GET,POST,PUT,DELETE" doc:"Only operations of this method; GET is those that read."`
	Offset int    `json:"offset,omitempty" minimum:"0"`
}

type describeInput struct {
	Operation string `json:"operation" doc:"The operation's id from api_search, as listRoomObjects."`
}

type callInput struct {
	Operation string         `json:"operation" doc:"The operation's id from api_search, as updateRoomObject."`
	Path      map[string]any `json:"path,omitempty" doc:"The values in the path, by name: {\"id\": 7}."`
	Query     map[string]any `json:"query,omitempty" doc:"The query parameters, by name."`
	Body      any            `json:"body,omitempty" doc:"The request's body, as api_describe shows it."`
	Version   int64          `json:"version,omitempty" minimum:"1" doc:"The version a change is made from. Left out, the present one is read and sent."`
}

// generalTools are the three.
func generalTools() []*tool {
	whole := define("api_call", "Call any operation of the API",
		"Calls one operation of dcimsum's HTTP API by its id from api_search, with its path values, query and body as api_describe shows them. Ids in it are numbers, as the other tools give them.",
		destroys|outside, viewer, apiCall)
	// To a caller who may only read, the tool is one that reads.
	reading := define("api_call", "Call any reading operation of the API",
		"Calls one GET operation of dcimsum's HTTP API by its id from api_search, with its path values and query as api_describe shows them. Ids in it are numbers, as the other tools give them.",
		reads, viewer, apiCall)
	whole.reads, whole.listedReading = true, reading.listed
	return []*tool{
		define("api_search", "Search the API",
			"Finds operations of dcimsum's HTTP API by words, for what the other tools do not cover: everything dcimsum can do is among them. Gives each operation's id, method, path, role and what it does.",
			reads, viewer, apiSearch),
		define("api_describe", "Describe an operation of the API",
			"Shows one operation of dcimsum's HTTP API: its parameters, the schema of its body and of its answer.",
			reads, viewer, func(ctx context.Context, c *call, in *describeInput) (any, error) {
				doc, err := c.catalog.load(ctx, c)
				if err != nil {
					return nil, err
				}
				o, err := doc.find(in.Operation)
				if err != nil {
					return nil, err
				}
				return doc.described(o), nil
			}),
		whole,
	}
}

// apiSearch finds operations.
func apiSearch(ctx context.Context, c *call, in *searchInput) (any, error) {
	doc, err := c.catalog.load(ctx, c)
	if err != nil {
		return nil, err
	}
	found := doc.search(in.Query, in.Method)
	type row struct {
		Operation string `json:"operation"`
		Method    string `json:"method"`
		Path      string `json:"path"`
		Role      string `json:"role"`
		Summary   string `json:"summary"`
		LeftOut   string `json:"left_out,omitempty"`
	}
	const size = 25
	l := &list{total: int64(len(found)), offset: in.Offset, narrow: "query and method"}
	for _, o := range found[min(in.Offset, len(found)):min(in.Offset+size, len(found))] {
		l.rows = append(l.rows, row{o.ID, o.Method, o.Path, o.Role, o.Summary, leftOut[o.ID]})
	}
	return l, nil
}

// apiCall calls an operation.
func apiCall(ctx context.Context, c *call, in *callInput) (any, error) {
	doc, err := c.catalog.load(ctx, c)
	if err != nil {
		return nil, err
	}
	o, err := doc.find(in.Operation)
	if err != nil {
		return nil, err
	}
	if why, out := leftOut[o.ID]; out {
		return nil, wrong("operation", o.ID+" is not called from here: "+why+". "+strings.ToUpper(secretsApart[:1])+secretsApart[1:]+".")
	}
	if c.readOnly && o.Method != http.MethodGet {
		return nil, wrong("operation", "This connection only reads, so api_call takes GET operations alone; "+o.ID+" is a "+o.Method+".")
	}
	path, err := o.fill(in.Path)
	if err != nil {
		return nil, err
	}
	q, err := o.ask(in.Query)
	if err != nil {
		return nil, err
	}
	r := &Request{Method: o.Method, Path: path, Query: q, Version: in.Version}
	if in.Body != nil {
		if o.RequestBody == nil {
			return nil, wrong("body", o.ID+" takes no body.")
		}
		// A model writes a body as text now and then, with the JSON inside.
		if t, ok := in.Body.(string); ok && json.Valid([]byte(t)) {
			r.Body = []byte(t)
		} else if r.Body, err = json.Marshal(in.Body); err != nil {
			return nil, err
		}
	}
	if o.versioned() && r.Version == 0 {
		if r.Version, err = c.current(ctx, o, path); err != nil {
			return nil, err
		}
	}
	resp, err := c.request(ctx, r)
	if errors.Is(err, errTooLarge) {
		return file(o, r, "", -1), nil
	}
	if err != nil {
		return nil, err
	}
	return shown(o, r, resp), nil
}

// shown is the API's answer as a tool gives it.
func shown(o *operation, r *Request, resp *Response) any {
	if len(resp.Body) == 0 {
		return map[string]any{"done": true, "status": resp.Status}
	}
	kind, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	switch {
	case kind == "application/json":
		if l := asList(o, r, resp.Body); l != nil {
			return l
		}
		return json.RawMessage(resp.Body)
	case strings.HasPrefix(kind, "text/") || kind == "application/yaml" || kind == "image/svg+xml":
		return map[string]any{"content_type": kind, "text": cut(string(resp.Body), "the query")}
	}
	return file(o, r, kind, len(resp.Body))
}

// file is what is said of an answer that is a file: where a program fetches it.
func file(o *operation, r *Request, kind string, size int) any {
	out := map[string]any{"file": o.Method + " /api/v1" + r.target(), "note": "The answer is a file, which is not shown here. The same request, with a token, fetches it."}
	if kind != "" {
		out["content_type"] = kind
	}
	if size >= 0 {
		out["bytes"] = size
	}
	return out
}

// asList reads an answer that is a page of items, so that it can be cut between two of them and
// say how to go on. It is nil for any other answer.
func asList(o *operation, r *Request, raw []byte) *list {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	l := &list{total: -1}
	found := false
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil
		}
		var v json.RawMessage
		if dec.Decode(&v) != nil {
			return nil
		}
		switch key {
		case "items":
			var items []json.RawMessage
			if json.Unmarshal(v, &items) != nil {
				return nil
			}
			found, l.rows = true, rows(items)
		case "total":
			if json.Unmarshal(v, &l.total) != nil {
				return nil
			}
		default:
			l.head = append(l.head, key, v)
		}
	}
	if !found {
		return nil
	}
	var names []string
	full := 0
	for _, p := range o.Parameters {
		if p.In != "query" {
			continue
		}
		names = append(names, p.Name)
		if p.Name == "before" {
			l.before = func(i int) int64 {
				var row struct {
					ID int64 `json:"id"`
				}
				json.Unmarshal(l.rows[i].(json.RawMessage), &row)
				return row.ID
			}
			l.more = l.total > int64(len(l.rows))
		}
		if p.Name == "limit" {
			// Some of these lists count only what they give, so a full page is taken for one
			// with another after it.
			var s struct {
				Default int `json:"default"`
			}
			json.Unmarshal(p.Schema, &s)
			full = s.Default
			if n, err := strconv.Atoi(r.Query.Get("limit")); err == nil {
				full = n
			}
		}
	}
	if l.before != nil && full > 0 && len(l.rows) >= full {
		l.more = true
	}
	l.offset, _ = strconv.Atoi(r.Query.Get("offset"))
	l.narrow = and(names)
	return l
}
