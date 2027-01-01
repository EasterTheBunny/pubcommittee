// Package fakenotify implements write.Notifier by recording each message in
// memory. Tests and the memory target use it; nothing is ever sent to a push
// service.
package fakenotify

import (
	"context"
	"fmt"
	"sync"

	"github.com/easterthebunny/pubcommittee/internal/data/write"
)

// Message is one recorded push.
type Message struct {
	SubscriptionID string
	Endpoint       string
	Payload        string
}

// Notifier records messages and can be told to report a subscription gone or
// to fail.
type Notifier struct {
	mu   sync.Mutex
	sent []Message
	gone map[string]bool
	fail map[string]error
}

var _ write.Notifier = (*Notifier)(nil)

// New returns an empty Notifier.
func New() *Notifier {
	return &Notifier{gone: map[string]bool{}, fail: map[string]error{}}
}

// MarkGone makes Send report the endpoint gone.
func (n *Notifier) MarkGone(endpoint string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.gone[endpoint] = true
}

// FailWith makes Send return err (a transient failure) for the endpoint.
func (n *Notifier) FailWith(endpoint string, err error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.fail[endpoint] = err
}

// Send records the message, or reports the endpoint gone or failing.
func (n *Notifier) Send(ctx context.Context, sub write.PushSubscription) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("fakenotify: send: %w", err)
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.gone[sub.Endpoint] {
		return write.ErrSubscriptionGone
	}
	if err := n.fail[sub.Endpoint]; err != nil {
		return err
	}
	n.sent = append(n.sent, Message{SubscriptionID: sub.ID, Endpoint: sub.Endpoint, Payload: write.PushPayload})
	return nil
}

// Sent returns the recorded messages in order.
func (n *Notifier) Sent() []Message {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]Message(nil), n.sent...)
}
