package middleware

import (
	"testing"
	"time"
)

func TestBreakerRequiresConsecutiveFailures(t *testing.T) {
	b := NewBreaker(2, time.Minute)
	for _, failed := range []bool{true, false, true, true} {
		finish := b.Admit()
		if finish == nil {
			t.Fatal("circuit opened too early")
		}
		finish(failed)
	}
	if b.Admit() != nil {
		t.Fatal("expected two consecutive failures to open the circuit")
	}
}

func TestBreakerRecovery(t *testing.T) {
	// A zero cooldown lets us test a probe immediately, without sleeping.
	b := NewBreaker(1, 0)
	finish := b.Admit()
	finish(true)
	probe := b.Admit()
	if probe == nil {
		t.Fatal("expected a recovery probe")
	}
	if b.Admit() != nil {
		t.Fatal("another request got through during the probe")
	}
	probe(false)
	if b.Admit() == nil || b.Admit() == nil {
		t.Fatal("successful probe should restore normal traffic")
	}
}
