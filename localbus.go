package main

import (
	"context"
	"sync"

	"github.com/rustyeddy/otto/messenger"
)

// localBus stands in for a broker when gardener runs without one. Devices
// still publish through the registry, so the registry's state cache is
// kept up to date, and a published message is handed to subscriptions on
// exactly the same topic. Wildcard subscriptions are not matched.
type localBus struct {
	mu   sync.Mutex
	next int
	subs map[string][]localSub
}

type localSub struct {
	id      int
	handler func(messenger.Message)
}

func newLocalBus() *localBus {
	return &localBus{subs: map[string][]localSub{}}
}

func (b *localBus) Publish(_ context.Context, topic string, payload []byte, _ bool, _ byte) error {
	b.mu.Lock()
	subs := append([]localSub(nil), b.subs[topic]...)
	b.mu.Unlock()

	for _, s := range subs {
		s.handler(messenger.Message{Topic: topic, Payload: payload})
	}
	return nil
}

func (b *localBus) Subscribe(_ context.Context, topic string, _ byte, handler func(messenger.Message)) (func() error, error) {
	b.mu.Lock()
	b.next++
	id := b.next
	b.subs[topic] = append(b.subs[topic], localSub{id: id, handler: handler})
	b.mu.Unlock()

	return func() error {
		b.mu.Lock()
		defer b.mu.Unlock()
		subs := b.subs[topic]
		for i, s := range subs {
			if s.id == id {
				b.subs[topic] = append(subs[:i], subs[i+1:]...)
				break
			}
		}
		if len(b.subs[topic]) == 0 {
			delete(b.subs, topic)
		}
		return nil
	}, nil
}

// SetWill is accepted and ignored: there is no broker to notify.
func (b *localBus) SetWill(string, []byte, bool, byte) error { return nil }

var _ messenger.MQTT = (*localBus)(nil)
