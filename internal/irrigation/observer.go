package irrigation

import (
	"context"
	"sync"
)

// Observer is told about the controller's decisions. Implementations
// must not block: they are called from the controller's loop.
type Observer interface {
	// OnSample is called after every evaluation, with the latest status.
	OnSample(ctx context.Context, st Status)
	// OnPumpChange is called right after the controller switches the pump.
	OnPumpChange(ctx context.Context, st Status)
}

// observers is the controller's fan-out list.
type observers struct {
	mu   sync.RWMutex
	list []Observer
}

func (o *observers) add(obs Observer) {
	if obs == nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.list = append(o.list, obs)
}

func (o *observers) sample(ctx context.Context, st Status) {
	o.mu.RLock()
	defer o.mu.RUnlock()
	for _, obs := range o.list {
		obs.OnSample(ctx, st)
	}
}

func (o *observers) pumpChange(ctx context.Context, st Status) {
	o.mu.RLock()
	defer o.mu.RUnlock()
	for _, obs := range o.list {
		obs.OnPumpChange(ctx, st)
	}
}
