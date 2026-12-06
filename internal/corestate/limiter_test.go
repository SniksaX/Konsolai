package corestate

import (
	"context"
	"errors"
	"testing"
)

func TestLimiterShrinkRegrowAndMax(t *testing.T) {
	l := NewLimiter(4)
	l.Shrink()
	if got := l.Limit(); got != 2 {
		t.Fatalf("after one shrink: %d", got)
	}
	l.Shrink()
	l.Shrink()
	if got := l.Limit(); got != 1 {
		t.Fatalf("limit went below 1: %d", got)
	}
	for i := 0; i < 3*LimiterRegrowAfter; i++ {
		l.Success()
	}
	if got := l.Limit(); got != 4 {
		t.Fatalf("regrow: %d", got)
	}
	for i := 0; i < 2*LimiterRegrowAfter; i++ {
		l.Success()
	}
	if got := l.Limit(); got != 4 {
		t.Fatalf("grew above the maximum: %d", got)
	}
	l.SetMax(2)
	if l.Limit() != 2 || l.Max() != 2 {
		t.Fatalf("SetMax: limit %d max %d", l.Limit(), l.Max())
	}
}

func TestLimiterAcquireHonorsContext(t *testing.T) {
	l := NewLimiter(1)
	if err := l.Acquire(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := l.Acquire(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if l.InUse() != 1 {
		t.Fatalf("a cancelled acquire took a slot: %d", l.InUse())
	}
	l.Release()
	if l.InUse() != 0 {
		t.Fatalf("in use %d", l.InUse())
	}
}

func TestPolicyLimiterIsSharedPerKey(t *testing.T) {
	p := NewLLMPolicy()
	a := p.Limiter("http://h/v1", 3)
	if p.Limiter("http://h/v1", 3) != a {
		t.Fatal("same key, two limiters")
	}
	if p.Limiter("http://other/v1", 3) == a {
		t.Fatal("two keys share a limiter")
	}
	if p.Limiter("http://h/v1", 5); a.Max() != 5 {
		t.Fatalf("new max not applied: %d", a.Max())
	}
	n := 0
	mk := func() any { n++; return n }
	if p.Shared("k", mk) != p.Shared("k", mk) || n != 1 {
		t.Fatal("shared value created twice")
	}
}
