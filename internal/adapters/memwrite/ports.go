package memwrite

import "github.com/easterthebunny/pubcommittee/internal/data/write"

// NewPrivatePorts returns the private port group backed by fresh in-memory
// stores that share one account store, so a role grant checks the same
// accounts a sign-in creates. Every port that encrypts uses keys.
func NewPrivatePorts(keys write.Keys) write.PrivatePorts {
	accounts := NewAccounts()
	return write.PrivatePorts{
		Accounts:          accounts,
		Identities:        accounts,
		Sessions:          NewSessions(),
		SignIns:           NewSignIns(),
		Roles:             NewRoles(accounts),
		Signals:           NewSignals(),
		Reviewers:         NewReviewers(),
		MySignals:         NewMySignals(keys),
		RequestReasons:    NewRequestReasons(),
		PushSubscriptions: NewPushSubscriptions(keys),
		NotifyStates:      NewNotifyStates(),
		Keys:              keys,
	}
}
