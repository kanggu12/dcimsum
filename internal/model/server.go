package model

import "time"

// Server is one of the servers of dcimsum that work on one database.
type Server struct {
	ID      string `json:"id" doc:"Made anew each time the server starts"`
	Name    string `json:"name" doc:"The name of its machine or pod"`
	Address string `json:"address" doc:"Where the other servers reach it"`
	// Certificate is the fingerprint of the certificate it shows there, empty for plain HTTP.
	Certificate string `json:"-"`
	// Collects is whether it collects while it leads: one that does not leads only among such.
	Collects  bool   `json:"-"`
	Version   string `json:"version"`
	StartedAt Millis `json:"started_at"`
	SeenAt    Millis `json:"seen_at" doc:"When it last said that it is there, by the clock of the database"`
	// Gone is how long ago that was.
	Gone        time.Duration `json:"-"`
	Alive       bool          `json:"alive" doc:"Whether that was not long ago"`
	Leads       bool          `json:"leads" doc:"Whether it is the one that collects, sends alerts and cleans up"`
	Unreachable bool          `json:"unreachable" doc:"Whether it is at work and the one that gave this answer cannot connect to it. When it leads, what only the leader does then fails there."`
	Self        bool          `json:"self" doc:"Whether it is the one that gave this answer"`
}
