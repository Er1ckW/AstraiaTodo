package protocol

import (
	"errors"
	"testing"
)

func TestFractionalIndexAppendPrependMidpoint(t *testing.T) {
	if InitialKey() != "a0" {
		t.Fatalf("expected InitialKey a0, got %q", InitialKey())
	}

	// 1,000 appends
	cur := ""
	var appended []string
	for i := 0; i < 1000; i++ {
		next, err := KeyBetween(cur, "")
		if err != nil {
			t.Fatalf("append %d failed: %v", i, err)
		}
		if cur != "" && !(cur < next) {
			t.Fatalf("append %d order broken: %q >= %q", i, cur, next)
		}
		appended = append(appended, next)
		cur = next
	}

	// 1,000 prepends
	cur = appended[0]
	for i := 0; i < 1000; i++ {
		prev, err := KeyBetween("", cur)
		if err != nil {
			t.Fatalf("prepend %d failed: %v", i, err)
		}
		if !(prev < cur) {
			t.Fatalf("prepend %d order broken: %q >= %q", i, prev, cur)
		}
		cur = prev
	}

	// 500 repeated midpoint splits on the left boundary
	left, right := "a0", "a1"
	for i := 0; i < 500; i++ {
		mid, err := KeyBetween(left, right)
		if err != nil {
			t.Fatalf("midpoint %d failed: %v", i, err)
		}
		if !(left < mid && mid < right) {
			t.Fatalf("midpoint %d order broken: %q < %q < %q", i, left, mid, right)
		}
		right = mid
	}

	// 500 repeated midpoint splits on the right boundary
	left, right = "a0", "a1"
	for i := 0; i < 500; i++ {
		mid, err := KeyBetween(left, right)
		if err != nil {
			t.Fatalf("right midpoint %d failed: %v", i, err)
		}
		if !(left < mid && mid < right) {
			t.Fatalf("right midpoint %d order broken: %q < %q < %q", i, left, mid, right)
		}
		left = mid
	}
}

func TestKeysBetweenBatchAndErrors(t *testing.T) {
	keys, err := KeysBetween("a0", "a1", 25)
	if err != nil {
		t.Fatalf("KeysBetween failed: %v", err)
	}
	if len(keys) != 25 {
		t.Fatalf("expected 25 keys, got %d", len(keys))
	}
	prev := "a0"
	for i, k := range keys {
		if !(prev < k) {
			t.Fatalf("batch key %d out of order: %q >= %q", i, prev, k)
		}
		prev = k
	}
	if !(prev < "a1") {
		t.Fatalf("last batch key %q >= a1", prev)
	}

	if _, err := KeyBetween("a2", "a1"); !errors.Is(err, ErrInvalidKeyOrder) {
		t.Fatalf("expected ErrInvalidKeyOrder, got %v", err)
	}
	if _, err := KeyBetween("a00", "a1"); !errors.Is(err, ErrInvalidOrderKey) {
		t.Fatalf("expected ErrInvalidOrderKey for trailing zero, got %v", err)
	}
}
