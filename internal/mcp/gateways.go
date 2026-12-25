package mcp

import (
	"context"
	"net/http"
	"strings"
)

// gatewayTools look after the gateways: programs in other networks through which the devices there are reached. The token
// one connects with is made by a person, on the page or with dcimsum gateways token.
func gatewayTools() []*tool {
	return []*tool{
		define("list_gateways", "List gateways",
			"Lists the gateways: programs that run in another site or a management network and connect to dcimsum, which then reaches the devices there through them. Says of each whether it is connected, since when, from where, which networks it goes to, how many devices and open connections go through it, and why the last connection ended. While one is away, the devices behind it are not read, and have no issue for that.",
			reads, viewer, listGateways),
		define("save_gateway", "Add or change a gateway",
			"Adds a gateway, or changes the one of that name: what is left out stays. With access_path it also adds an access path that begins at it, which devices are given to be reached by. A new gateway connects once a person has made its token, on its page or with dcimsum gateways token, and started dcimsum gateway with it.",
			repeats, admin, saveGateway),
		define("delete_gateway", "Delete a gateway",
			"Deletes a gateway that nothing is reached through, and ends its connection. An access path that begins at it and leads nowhere else goes with it.",
			destroys, admin, deleteGateway),
	}
}

// gatewayRow is a gateway as the API has it and as an answer shows it.
type gatewayRow struct {
	ID          int64    `json:"id"`
	Version     int64    `json:"version"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	KeepReading bool     `json:"keep_reading"`
	HasToken    bool     `json:"has_token"`
	Linked      bool     `json:"linked"`
	LinkedAt    *string  `json:"linked_at"`
	LostAt      *string  `json:"lost_at"`
	LostWhy     string   `json:"lost_why,omitempty"`
	Address     string   `json:"address"`
	Host        string   `json:"host"`
	Program     string   `json:"program"`
	Networks    []string `json:"networks"`
	Programs    []any    `json:"programs,omitempty"`
	Devices     int64    `json:"devices"`
	Connections int64    `json:"connections"`
	ReadsThere  bool     `json:"reads_there"`
	ReadsNot    string   `json:"reads_not,omitempty"`
	Waiting     int64    `json:"waiting"`
}

func (c *call) gateways(ctx context.Context) ([]gatewayRow, error) {
	var page paged[gatewayRow]
	err := c.get(ctx, "/gateways", nil, &page)
	return page.Items, err
}

// gateway finds one by its name or id.
func (c *call) gateway(ctx context.Context, at, name string) (*gatewayRow, error) {
	all, err := c.gateways(ctx)
	if err != nil {
		return nil, err
	}
	v, err := pick(at, "gateway", name, all, func(g *gatewayRow) int64 { return g.ID }, func(g *gatewayRow) bool { return same(g.Name, strings.TrimSpace(name)) }, func(g *gatewayRow) string { return g.Name })
	return v, err
}

type listGatewaysInput struct{}

func listGateways(ctx context.Context, c *call, _ *listGatewaysInput) (any, error) {
	all, err := c.gateways(ctx)
	if err != nil {
		return nil, err
	}
	return &list{total: int64(len(all)), rows: rows(all)}, nil
}

type saveGatewayInput struct {
	Gateway     string  `json:"gateway" minLength:"1" maxLength:"100" doc:"The gateway's name; one that is there already is changed."`
	Name        *string `json:"name,omitempty" minLength:"1" maxLength:"100" doc:"A new name for it."`
	Description *string `json:"description,omitempty"`
	KeepReading *bool   `json:"keep_reading,omitempty" doc:"Go on reading over SSH and Redfish too while the line to the gateway is cut, with the secrets of the devices behind it in its memory. SNMP and IPMI it goes on with in any case."`
	AccessPath  string  `json:"access_path,omitempty" maxLength:"100" doc:"Also add an access path of this name that begins at the gateway and goes through no other host."`
}

func saveGateway(ctx context.Context, c *call, in *saveGatewayInput) (any, error) {
	all, err := c.gateways(ctx)
	if err != nil {
		return nil, err
	}
	var is *gatewayRow
	for i := range all {
		if g := &all[i]; same(g.Name, strings.TrimSpace(in.Gateway)) || num(g.ID) == strings.TrimSpace(in.Gateway) {
			is = g
		}
	}
	body := map[string]any{"name": strings.TrimSpace(in.Gateway)}
	if is != nil {
		body = map[string]any{"name": is.Name, "description": is.Description, "keep_reading": is.KeepReading}
	}
	if in.Name != nil {
		body["name"] = strings.TrimSpace(*in.Name)
	}
	if in.Description != nil {
		body["description"] = *in.Description
	}
	if in.KeepReading != nil {
		body["keep_reading"] = *in.KeepReading
	}
	var out gatewayRow
	did := "changed"
	if is == nil {
		did = "added"
		err = c.post(ctx, "/gateways", body, &out)
	} else {
		err = c.send(ctx, http.MethodPut, byID("/gateways", is.ID), nil, is.Version, body, &out)
	}
	if err != nil {
		return nil, err
	}
	answer := map[string]any{did: out}
	if !out.HasToken {
		answer["note"] = "It has no token yet. A person makes one on the page of the gateways or with dcimsum gateways token " + out.Name + ", and starts dcimsum gateway in the other network with it."
	}
	if in.AccessPath != "" {
		var path struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		}
		if err := c.post(ctx, "/access-paths", map[string]any{"name": strings.TrimSpace(in.AccessPath), "gateway_id": out.ID, "hops": []any{}}, &path); err != nil {
			return nil, err
		}
		answer["access_path"] = path
	}
	return answer, nil
}

type deleteGatewayInput struct {
	Gateway string `json:"gateway" doc:"The gateway, by its name or id."`
}

func deleteGateway(ctx context.Context, c *call, in *deleteGatewayInput) (any, error) {
	g, err := c.gateway(ctx, "gateway", in.Gateway)
	if err != nil {
		return nil, err
	}
	if err := c.send(ctx, http.MethodDelete, byID("/gateways", g.ID), nil, g.Version, nil, nil); err != nil {
		return nil, err
	}
	return map[string]any{"deleted": g.Name}, nil
}
