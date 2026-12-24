package api

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/clusters"
	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// ClusterReader reads clusters; the engine of the clusters package is one.
type ClusterReader interface {
	// ReadNow reads a stored cluster at once and stores what it says, or why it could not be read.
	ReadNow(ctx context.Context, id int64) error
	// Try reads a cluster that is not stored, and stores nothing.
	Try(ctx context.Context, f *model.ClusterFields, secret string, kept *clusters.Kept, now time.Time) (*model.ClusterReading, error)
	// ThisHost is whether a cluster may be at this host's own addresses.
	ThisHost() bool
}

// noClusters is the answer of a server that reads none.
func noClusters() error {
	return problem(http.StatusConflict, "not_running", "This server does not read clusters.")
}

// registerClusters declares the clusters and what they say of their nodes.
func (s *Server) registerClusters(api huma.API) {
	const tag = "Clusters"
	huma.Register(api, op("listClusters", http.MethodGet, "/clusters", viewer, "List the clusters with how their last reading went", tag),
		func(ctx context.Context, _ *struct{}) (*List[model.Cluster], error) {
			v, err := s.store.ListClusters(ctx, s.store.Read())
			return listOf(s, ctx, v, err)
		})
	(&resource[model.ClusterInput, model.Cluster]{
		entity: "cluster", noun: "Cluster", path: "/clusters", tag: tag,
		get:     s.store.GetCluster,
		name:    func(v *model.Cluster) string { return v.Name },
		version: func(v *model.Cluster) int64 { return v.Version },
		read:    viewer,
	}).register(s, api)

	cc := op("createCluster", http.MethodPost, "/clusters", admin, "Add a cluster", tag)
	cc.DefaultStatus = http.StatusCreated
	cc.Description += " It is read within a few seconds and every minute from then on."
	huma.Register(api, cc, func(ctx context.Context, in *CreateInput[model.ClusterInput]) (*One[model.Cluster], error) {
		var out *model.Cluster
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			if err := s.checkCluster(&in.Body.ClusterFields); err != nil {
				return nil, err
			}
			id, err := s.store.CreateCluster(ctx, tx, &in.Body.ClusterFields)
			if err != nil {
				return nil, err
			}
			if err := s.sealCluster(ctx, tx, id, &in.Body, nil); err != nil {
				return nil, err
			}
			if out, err = s.store.GetCluster(ctx, store.Seen(tx), id); err != nil {
				return nil, err
			}
			return &edit{Action: "create", Entity: "cluster", ID: id, Summary: out.Name, After: out}, nil
		})
		if err != nil {
			return nil, err
		}
		return &One[model.Cluster]{ETag: etag(out.Version), Body: out}, nil
	})

	uc := op("updateCluster", http.MethodPut, "/clusters/{id}", admin, "Change a cluster; its secret changes only when it is sent", tag)
	uc.Description += " Turned off, it says nothing of its devices any more, and what it said is kept. The stored secret goes only to the address and user it was given for: with another of either it has to be sent again."
	huma.Register(api, uc, func(ctx context.Context, in *WriteInput[model.ClusterInput]) (*One[model.Cluster], error) {
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		var out *model.Cluster
		var devices []int64
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			if err := s.checkCluster(&in.Body.ClusterFields); err != nil {
				return nil, err
			}
			before, err := s.store.GetCluster(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			if devices, err = s.store.UpdateCluster(ctx, tx, in.ID, version, &in.Body.ClusterFields); err != nil {
				return nil, err
			}
			if err := s.sealCluster(ctx, tx, in.ID, &in.Body, before); err != nil {
				return nil, err
			}
			if out, err = s.store.GetCluster(ctx, store.Seen(tx), in.ID); err != nil {
				return nil, err
			}
			summary := out.Name
			if in.Body.Secret != nil {
				summary += " (secret replaced)"
			}
			return &edit{Action: "update", Entity: "cluster", ID: in.ID, Summary: summary, Before: before, After: out}, nil
		})
		if err != nil {
			return nil, err
		}
		s.events.ChangedAll("device", devices)
		return &One[model.Cluster]{ETag: etag(out.Version), Body: out}, nil
	})

	dc := op("deleteCluster", http.MethodDelete, "/clusters/{id}", admin, "Delete a cluster with what it said of its nodes; their devices stay", tag)
	dc.DefaultStatus = http.StatusNoContent
	huma.Register(api, dc, func(ctx context.Context, in *DeleteInput) (*Empty, error) {
		version, err := ifMatch(in.IfMatch)
		if err != nil {
			return nil, err
		}
		var devices []int64
		_, err = s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			before, err := s.store.GetCluster(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			if devices, err = s.store.DeleteCluster(ctx, tx, in.ID, version); err != nil {
				return nil, err
			}
			return &edit{Action: "delete", Entity: "cluster", ID: in.ID, Summary: before.Name, Before: before}, nil
		})
		if err == nil {
			s.events.ChangedAll("device", devices)
		}
		return nil, err
	})

	type ClusterTestInput struct {
		Body struct {
			model.ClusterInput
			ID int64 `json:"id,omitempty" minimum:"0" doc:"The cluster these are the settings of: its stored secret is used when none is sent, for the address and user it was given for."`
		}
	}
	tc := op("testCluster", http.MethodPost, "/clusters/test", admin, "Read a cluster with the settings sent, and store nothing", tag)
	tc.Description += " The answer is 200 whether it answers or not; ok says which."
	huma.Register(api, tc, func(ctx context.Context, in *ClusterTestInput) (*struct{ Body ClusterTest }, error) {
		if s.clusters == nil {
			return nil, noClusters()
		}
		out, err := s.tryCluster(ctx, &in.Body.ClusterInput, in.Body.ID)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return &struct{ Body ClusterTest }{Body: *out}, nil
	})

	rc := op("readCluster", http.MethodPost, "/clusters/{id}/read", operator, "Read a cluster now", tag)
	rc.Description += " Also one that is turned off. The answer is the cluster after it, and is 200 whether it answered or not; error says why it did not."
	huma.Register(api, rc, func(ctx context.Context, in *IDInput) (*One[model.Cluster], error) {
		if s.clusters == nil {
			return nil, noClusters()
		}
		if err := s.clusters.ReadNow(ctx, in.ID); err != nil {
			return nil, s.fail(ctx, err)
		}
		out, err := s.store.GetCluster(ctx, s.store.Read(), in.ID)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return &One[model.Cluster]{ETag: etag(out.Version), Body: out}, nil
	})

	type NodesInput struct {
		Cluster   int64  `query:"cluster" minimum:"0"`
		Device    int64  `query:"device" minimum:"0" doc:"Only the nodes that are this device."`
		State     string `query:"state" enum:",down,firing,drained,unknown,ready"`
		Unmatched bool   `query:"unmatched" doc:"Only nodes that no device was found for and that nobody said are none."`
		Q         string `query:"q" maxLength:"200" doc:"Words in the node's name, hostname, addresses, state or reason, or in its device's name."`
		Limit     int    `query:"limit" minimum:"1" maximum:"1000" default:"200"`
		Offset    int    `query:"offset" minimum:"0"`
	}
	huma.Register(api, op("listClusterNodes", http.MethodGet, "/cluster-nodes", viewer, "List the nodes of the clusters with the device each is, the worst first", tag),
		func(ctx context.Context, in *NodesInput) (*List[model.ClusterNode], error) {
			v, total, err := s.store.ListClusterNodes(ctx, s.store.Read(), store.NodeFilter{ClusterID: in.Cluster, DeviceID: in.Device, State: in.State,
				Unmatched: in.Unmatched, Q: in.Q, Limit: in.Limit, Offset: in.Offset})
			if err != nil {
				return nil, s.fail(ctx, err)
			}
			return &List[model.ClusterNode]{Body: Page[model.ClusterNode]{Items: v, Total: total}}, nil
		})

	type NodeMatchInput struct {
		ID   int64 `path:"id" minimum:"1"`
		Body struct {
			DeviceID *int64 `json:"device_id,omitempty" minimum:"1" doc:"The device that the node is."`
			None     bool   `json:"none,omitempty" doc:"The node is no device here, such as a virtual machine."`
		}
	}
	pn := op("matchClusterNode", http.MethodPut, "/cluster-nodes/{id}/device", operator, "Say which device a node is, or that it is none", tag)
	pn.Description += " It holds for the node's name in this cluster from then on. With neither, what was said is taken back and the device is found by name and address again."
	huma.Register(api, pn, func(ctx context.Context, in *NodeMatchInput) (*struct{ Body *model.ClusterNode }, error) {
		if in.Body.DeviceID != nil && in.Body.None {
			return nil, fieldProblem("none", "invalid", "A node is a device or none, not both.")
		}
		var out *model.ClusterNode
		var devices []int64
		_, err := s.change(ctx, func(tx *sql.Tx) (*edit, error) {
			before, err := s.store.GetClusterNode(ctx, store.Seen(tx), in.ID)
			if err != nil {
				return nil, err
			}
			if devices, err = s.store.PickNode(ctx, tx, in.ID, store.Pick{Device: in.Body.DeviceID, None: in.Body.None}); err != nil {
				return nil, err
			}
			if out, err = s.store.GetClusterNode(ctx, store.Seen(tx), in.ID); err != nil {
				return nil, err
			}
			// Which device it was and is, without the state that goes with it.
			said := func(n *model.ClusterNode) map[string]any {
				return map[string]any{"name": n.Name, "cluster_name": n.ClusterName, "device_id": n.DeviceID, "device_name": n.DeviceName, "matched": n.Matched}
			}
			return &edit{Action: "match", Entity: "cluster_node", ID: in.ID, Summary: strings.TrimSpace(out.ClusterName + " " + out.Name), Before: said(before), After: said(out)}, nil
		})
		if err != nil {
			return nil, err
		}
		s.events.ChangedAll("device", devices)
		return &struct{ Body *model.ClusterNode }{Body: out}, nil
	})
}

// checkCluster checks an address that was typed in, before anything is sent to it.
func (s *Server) checkCluster(in *model.ClusterFields) error {
	if in.Kind == "slurm" || strings.TrimSpace(in.URL) == "" {
		// The store says what is missing.
		return nil
	}
	address, err := clusters.CheckURL(in.URL, s.cfg.AllowThisHost)
	if err != nil {
		return fieldProblem("url", "invalid", upperFirst(err.Error())+".")
	}
	in.URL = address
	if err := clusters.CheckCA(in.CA); err != nil {
		return fieldProblem("ca", "invalid", upperFirst(err.Error())+".")
	}
	return nil
}

// sameDoor is whether a cluster's secret opens it with other settings too: it goes only where it was
// meant for, as an admin who was never told it could otherwise have it sent to a server of their own.
// That includes the certificate authority: with one of their own, a server that only takes the
// address's name on the network would be trusted with it.
func sameDoor(a, b *model.ClusterFields) bool {
	return a.Kind == b.Kind && a.URL == b.URL && a.Username == b.Username && strings.TrimSpace(a.CA) == strings.TrimSpace(b.CA)
}

// sealCluster stores the secret sent for a cluster, which was stored with the rest of in already.
// before is the cluster as it was, nil for a new one.
func (s *Server) sealCluster(ctx context.Context, tx *sql.Tx, id int64, in *model.ClusterInput, before *model.Cluster) error {
	secret := ""
	if in.Secret != nil {
		secret = strings.TrimSpace(*in.Secret)
	} else if before != nil && before.HasSecret && in.Kind != "slurm" {
		if sameDoor(&before.ClusterFields, &in.ClusterFields) {
			return nil
		}
		return fieldProblem("secret", "required", "The token or password has to be given again for another address, user or certificate.")
	}
	if in.Kind == "slurm" {
		// It is reached with the device's own credential.
		return nil
	}
	if before != nil && in.Secret == nil && sameDoor(&before.ClusterFields, &in.ClusterFields) {
		// It had none, as after the secrets were forgotten: that is no reason to refuse another name.
		return nil
	}
	if in.Kind == "kubernetes" && secret == "" {
		return fieldProblem("secret", "required", "The token is missing.")
	}
	if in.Username != "" && secret == "" {
		return fieldProblem("secret", "required", "The password is missing.")
	}
	if secret == "" {
		return s.store.SetClusterSecret(ctx, tx, id, nil)
	}
	secret, err := s.keepRef(ctx, tx, "secret", secret)
	if err != nil {
		return err
	}
	sealed, err := s.vault.SealCluster(id, secret)
	if err != nil {
		return err
	}
	return s.store.SetClusterSecret(ctx, tx, id, sealed)
}

// ClusterTest is how a try to read a cluster went.
type ClusterTest struct {
	OK       bool   `json:"ok"`
	Error    string `json:"error,omitempty" doc:"Why it could not be read, as the error of a cluster."`
	Detail   string `json:"detail,omitempty"`
	Software string `json:"software,omitempty"`
	Nodes    int    `json:"nodes" doc:"How many nodes it has."`
	LeftOut  int64  `json:"left_out" doc:"Alerts that fire and name no machine."`
	// Matched are those a device was found for.
	Matched   int      `json:"matched" doc:"How many of them a device was found for."`
	Unmatched []string `json:"unmatched" nullable:"false" doc:"The first ones that none was found for."`
}

// tryCluster reads a cluster with settings that are not stored.
func (s *Server) tryCluster(ctx context.Context, in *model.ClusterInput, id int64) (*ClusterTest, error) {
	if err := s.checkCluster(&in.ClusterFields); err != nil {
		return nil, err
	}
	// The checks of a stored one, in a write that is taken back.
	if err := s.store.CheckCluster(ctx, &in.ClusterFields); err != nil {
		return nil, err
	}
	secret := ""
	if in.Secret != nil {
		secret = strings.TrimSpace(*in.Secret)
	} else if id != 0 {
		before, err := s.store.GetCluster(ctx, s.store.Read(), id)
		if err != nil {
			return nil, err
		}
		if before.HasSecret && sameDoor(&before.ClusterFields, &in.ClusterFields) {
			sealed, err := s.store.ClusterSecret(ctx, s.store.Read(), id)
			if err != nil {
				return nil, err
			}
			if secret, err = s.vault.OpenCluster(id, sealed); err != nil {
				return nil, fieldProblem("secret", "required", "The stored secret cannot be opened and has to be given again.")
			}
		} else if before.HasSecret {
			return nil, fieldProblem("secret", "required", "The token or password has to be given again for another address, user or certificate.")
		}
	}
	out := &ClusterTest{Unmatched: []string{}}
	secret, err := s.keepRef(ctx, s.store.Read(), "secret", secret)
	if err != nil {
		return nil, err
	}
	var r *model.ClusterReading
	if secret, err = s.real(ctx, secret); err == nil {
		r, err = s.clusters.Try(ctx, &in.ClusterFields, secret, nil, time.Now())
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		out.Error, out.Detail = collect.ClassOf(err), truncate(err.Error(), 1000)
		return out, nil
	}
	out.OK, out.Software, out.Nodes, out.LeftOut = true, r.Software, len(r.Nodes), r.LeftOut
	missing, err := s.store.UnmatchedNodes(ctx, s.store.Read(), id, r.Nodes)
	if err != nil {
		return nil, err
	}
	out.Matched = len(r.Nodes) - len(missing)
	out.Unmatched = append(out.Unmatched, missing[:min(len(missing), 20)]...)
	return out, nil
}
