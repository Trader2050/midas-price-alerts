package scanner

import (
	"errors"
	"midas-price-alerts/internal/config"
	"sync"
	"time"
)

// Endpoint represents an RPC provider.
type Endpoint struct {
	Name       string
	URL        string
	Weight     int
	Cooldown   time.Duration
	FailCount  int
	LastHeight uint64
	LastError  string

	cooldownUntil time.Time
	lastAttempt   time.Time
}

// Pool cycles through configured endpoints while honoring cooldowns after errors.
type Pool struct {
	order []*Endpoint
	mu    sync.Mutex
	next  int
}

const defaultCooldown = 30 * time.Second

func newPool(endpoints []config.RPCEndpoint) (*Pool, error) {
	if len(endpoints) == 0 {
		return nil, errors.New("no endpoints configured")
	}

	var order []*Endpoint
	for _, ep := range endpoints {
		if ep.Enabled != nil && !*ep.Enabled {
			continue
		}
		weight := ep.Weight
		if weight <= 0 {
			weight = 1
		}
		cooldown := defaultCooldown
		order = append(order, &Endpoint{
			Name:     ep.Name,
			URL:      ep.URL,
			Weight:   weight,
			Cooldown: cooldown,
		})
	}
	if len(order) == 0 {
		return nil, errors.New("no enabled endpoints configured")
	}

	return &Pool{order: order}, nil
}

// Next returns the next available endpoint, skipping those cooling down.
func (p *Pool) Next() *Endpoint {
	return p.nextWithSkip(0)
}

func (p *Pool) Skip(head int) *Endpoint {
	return p.nextWithSkip(head)
}

func (p *Pool) nextWithSkip(skip int) *Endpoint {
	p.mu.Lock()
	defer p.mu.Unlock()

	n := len(p.order)
	if n == 0 {
		return nil
	}

	now := time.Now()
	start := p.next
	for i := 0; i < n; i++ {
		idx := (start + i) % n
		candidate := p.order[idx]
		if now.Before(candidate.cooldownUntil) {
			continue
		}
		if skip > 0 && i < skip {
			continue
		}
		candidate.lastAttempt = now
		p.next = (idx + 1) % n
		return candidate
	}

	return nil
}

// ReportFailure applies cooldown to an endpoint after an error.
func (p *Pool) ReportFailure(name string, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	now := time.Now()

	for _, ep := range p.order {
		if ep.Name == name {
			ep.FailCount++
			ep.LastError = errString(err)
			cooldown := ep.Cooldown
			if cooldown <= 0 {
				cooldown = defaultCooldown
			}
			ep.cooldownUntil = now.Add(cooldown)
			return
		}
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// ReportSuccess resets cooldown timers for a healthy endpoint.
func (p *Pool) ReportSuccess(name string, height uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()

	for _, ep := range p.order {
		if ep.Name == name {
			ep.cooldownUntil = time.Time{}
			ep.FailCount = 0
			ep.LastError = ""
			if height > 0 {
				ep.LastHeight = height
			}
			return
		}
	}
}

func (p *Pool) Snapshot() []EndpointSnapshot {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]EndpointSnapshot, len(p.order))
	for i, ep := range p.order {
		out[i] = EndpointSnapshot{
			Name:          ep.Name,
			URL:           ep.URL,
			FailCount:     ep.FailCount,
			LastHeight:    ep.LastHeight,
			LastError:     ep.LastError,
			CooldownUntil: ep.cooldownUntil,
			LastAttempt:   ep.lastAttempt,
			Weight:        ep.Weight,
		}
	}
	return out
}

type EndpointSnapshot struct {
	Name          string
	URL           string
	FailCount     int
	LastHeight    uint64
	LastError     string
	CooldownUntil time.Time
	LastAttempt   time.Time
	Weight        int
}
