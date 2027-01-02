package write

import "github.com/easterthebunny/pubcommittee/internal/data"

// PrivatePorts are the ports behind the private SQL and key boundary. Only
// write-api and the jobs that need them hold them; never read-api.
type PrivatePorts struct {
	Accounts          Accounts
	Identities        Identities
	Sessions          Sessions
	SignIns           SignIns
	Roles             Roles
	Signals           Signals
	Reviewers         Reviewers
	MySignals         MySignals
	RequestReasons    RequestReasons
	PushSubscriptions PushSubscriptions
	NotifyStates      NotifyStates
	Rekeyer           Rekeyer
	Keys              Keys
}

// Ports is held by write-api: the public read group, the public write
// ports, and the private ports.
type Ports struct {
	data.PublicReadPorts
	PrivatePorts

	ReviewItems ReviewItems
	Flags       Flags
	Moderation  data.Moderation
}

// BatchPorts is held by the count batcher and job-notify: the private ports
// they need and the snapshot store.
type BatchPorts struct {
	PrivatePorts

	Snapshots     data.Snapshots
	SnapshotStore SnapshotStore
	Feed          data.FeedReader
}
