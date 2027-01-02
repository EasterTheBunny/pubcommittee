package postgres

import "github.com/easterthebunny/pubcommittee/internal/data/write"

// NewPrivatePorts returns the private port group on db. Every port that
// encrypts uses keys. Snapshots are separate (NewSnapshots), held by the
// batcher only.
func NewPrivatePorts(db *DB, keys write.Keys) write.PrivatePorts {
	accounts := NewAccounts(db)
	return write.PrivatePorts{
		Accounts:          accounts,
		Identities:        accounts,
		Sessions:          NewSessions(db),
		SignIns:           NewSignIns(db),
		Roles:             NewRoles(db),
		Signals:           NewSignals(db),
		Reviewers:         NewReviewers(db),
		MySignals:         NewMySignals(db, keys),
		RequestReasons:    NewRequestReasons(db),
		PushSubscriptions: NewPushSubscriptions(db, keys),
		NotifyStates:      NewNotifyStates(db),
		Rekeyer:           NewRekeyer(db, keys),
		Keys:              keys,
	}
}
