package main

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/rustyeddy/otto/messenger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type busRecorder struct {
	mu   sync.Mutex
	got  []messenger.Message
	seen chan struct{}
}

func (r *busRecorder) handler(m messenger.Message) {
	r.mu.Lock()
	r.got = append(r.got, m)
	r.mu.Unlock()
	select {
	case r.seen <- struct{}{}:
	default:
	}
}

func (r *busRecorder) wait(t *testing.T, n int) []messenger.Message {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		r.mu.Lock()
		if len(r.got) >= n {
			got := append([]messenger.Message(nil), r.got...)
			r.mu.Unlock()
			return got
		}
		r.mu.Unlock()
		select {
		case <-r.seen:
		case <-deadline:
			require.FailNow(t, "bus did not deliver", "want %d messages, got %d", n, len(r.got))
		}
	}
}

func TestLocalBusDeliversToExactTopic(t *testing.T) {
	bus := newLocalBus()
	ctx := context.Background()

	one, two := &busRecorder{seen: make(chan struct{}, 16)}, &busRecorder{seen: make(chan struct{}, 16)}
	_, err := bus.Subscribe(ctx, "a", 0, one.handler)
	require.NoError(t, err)
	_, err = bus.Subscribe(ctx, "a", 0, two.handler)
	require.NoError(t, err)
	_, err = bus.Subscribe(ctx, "b", 0, func(messenger.Message) {})
	require.NoError(t, err)

	require.NoError(t, bus.Publish(ctx, "a", []byte("x"), false, 0))

	got := one.wait(t, 1)
	assert.Equal(t, "a", got[0].Topic)
	assert.Equal(t, []byte("x"), got[0].Payload)
	two.wait(t, 1)
}

func TestLocalBusUnsubscribeRemovesOnlyThatSubscriber(t *testing.T) {
	bus := newLocalBus()
	ctx := context.Background()

	stays := &busRecorder{seen: make(chan struct{}, 16)}
	_, err := bus.Subscribe(ctx, "a", 0, stays.handler)
	require.NoError(t, err)
	unsub, err := bus.Subscribe(ctx, "a", 0, func(messenger.Message) {
		t.Error("unsubscribed handler must not be called")
	})
	require.NoError(t, err)

	require.NoError(t, unsub())
	require.NoError(t, bus.Publish(ctx, "a", []byte("y"), false, 0))

	got := stays.wait(t, 1)
	assert.Equal(t, []byte("y"), got[0].Payload)
}

func TestLocalBusDoesNotMatchWildcards(t *testing.T) {
	bus := newLocalBus()
	_, err := bus.Subscribe(context.Background(), "a/+", 0, func(messenger.Message) {
		t.Error("wildcards are not matched by the local bus")
	})
	require.NoError(t, err)

	require.NoError(t, bus.Publish(context.Background(), "a/b", nil, false, 0))

	bus.mu.Lock()
	defer bus.mu.Unlock()
	assert.Len(t, bus.subs, 1, "subscription is kept; it simply receives nothing")
}
