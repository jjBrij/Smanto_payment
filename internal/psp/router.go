package psp

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/sony/gobreaker"
)

type Router struct {
	adapters map[string]PSP
	priority []string
	breakers map[string]*gobreaker.CircuitBreaker
	health   map[string]*atomic.Bool
}

func NewRouter(order []string, adapters ...PSP) *Router {
	r := &Router{
		adapters: map[string]PSP{},
		priority: order,
		breakers: map[string]*gobreaker.CircuitBreaker{},
		health:   map[string]*atomic.Bool{},
	}
	for _, a := range adapters {
		r.adapters[a.Name()] = a
		r.breakers[a.Name()] = gobreaker.NewCircuitBreaker(gobreaker.Settings{Name: a.Name()})
		b := &atomic.Bool{}
		b.Store(true)
		r.health[a.Name()] = b
	}
	return r
}

func (r *Router) Get(name string) (PSP, error) {
	p, ok := r.adapters[name]
	if !ok {
		return nil, errors.New("psp: not found: " + name)
	}
	return p, nil
}

func (r *Router) Route(ctx context.Context, method Method) (PSP, error) {
	for _, name := range r.priority {
		if !r.health[name].Load() {
			continue
		}
		if r.breakers[name].State() == gobreaker.StateOpen {
			continue
		}
		return r.adapters[name], nil
	}
	return nil, errors.New("psp: no healthy provider")
}

func (r *Router) CallCreate(ctx context.Context, p PSP, req CreatePaymentRequest) (CreatePaymentResponse, error) {
	cb := r.breakers[p.Name()]
	v, err := cb.Execute(func() (any, error) { return p.CreatePayment(ctx, req) })
	if err != nil {
		return CreatePaymentResponse{}, err
	}
	return v.(CreatePaymentResponse), nil
}

func (r *Router) SetHealth(name string, healthy bool) {
	if b, ok := r.health[name]; ok {
		b.Store(healthy)
	}
}
