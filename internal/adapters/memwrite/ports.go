package memwrite

import "github.com/easterthebunny/pubcommittee/internal/data/write"

// NewPrivatePorts returns the private port group backed by fresh in-memory
// stores that share one account store, so a role grant checks the same
// accounts a sign-in creates. Every port that encrypts uses keys.
func NewPrivatePorts(keys write.Keys) write.PrivatePorts {
	accounts, signals, reasons, reviewers := NewAccounts(), NewSignals(), NewRequestReasons(), NewReviewers()
	lists, push := NewMySignals(keys), NewPushSubscriptions(keys)
	return write.PrivatePorts{
		Accounts:          accounts,
		Identities:        accounts,
		Sessions:          NewSessions(),
		SignIns:           NewSignIns(),
		Roles:             NewRoles(accounts),
		Signals:           signals,
		Reviewers:         reviewers,
		MySignals:         lists,
		RequestReasons:    reasons,
		PushSubscriptions: push,
		NotifyStates:      NewNotifyStates(),
		Rekeyer: &Rekeyer{
			accounts: accounts, signals: signals, reasons: reasons, reviewers: reviewers, lists: lists, push: push,
		},
		Keys: keys,
	}
}
