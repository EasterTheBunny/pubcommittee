package memwrite_test

import (
	"strings"
	"testing"

	"github.com/easterthebunny/pubcommittee/internal/adapters/localkeys"
	"github.com/easterthebunny/pubcommittee/internal/adapters/memwrite"
	"github.com/easterthebunny/pubcommittee/internal/data/write"
	"github.com/easterthebunny/pubcommittee/internal/data/write/conformance"
)

// pushSecretLen is the length of the local secret used for push tests.
const pushSecretLen = 32

// newPushStores returns a fresh push store sealed with local keys and a
// fresh notify state store.
func newPushStores(t *testing.T) (write.PushSubscriptions, write.NotifyStates) {
	t.Helper()
	keys, err := localkeys.New(localkeys.Config{Secret: []byte(strings.Repeat("k", pushSecretLen))})
	if err != nil {
		t.Fatal(err)
	}
	return memwrite.NewPushSubscriptions(keys), memwrite.NewNotifyStates()
}

func TestPush(t *testing.T) {
	t.Parallel()
	conformance.Push(t, newPushStores)
}
