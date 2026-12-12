package protocol

import (
	"errors"
	"testing"
	"time"
)

func TestParseAndFormatHLC(t *testing.T) {
	raw := "2026-12-11T16:20:00.123Z-000F-a9f3c210"
	h, err := ParseHLC(raw)
	if err != nil {
		t.Fatalf("ParseHLC failed: %v", err)
	}
	if h.Counter != 0x000F || h.NodeID != "a9f3c210" {
		t.Fatalf("unexpected parsed HLC: %+v", h)
	}
	if got := h.String(); got != raw {
		t.Fatalf("roundtrip mismatch: got %q, want %q", got, raw)
	}

	invalid := []string{
		"",
		"2026-12-11T16:20:00Z-0000-a9f3c210",          // missing ms
		"2026-12-11T16:20:00.123Z-000f-a9f3c210",      // lowercase hex
		"2026-12-11T16:20:00.123Z-0000-short",         // node id < 8
		"2026-12-11T16:20:00.123Z-0000-toolongnodeid1234", // node id > 16
		"2026-12-11T16:20:00.123Z-0000-A9F3C210",      // uppercase node id
		"2026-12-11T16:20:00.123Z-0000-a9f3_210",      // underscore
	}
	for _, s := range invalid {
		if _, err := ParseHLC(s); !errors.Is(err, ErrInvalidHLC) {
			t.Errorf("expected ErrInvalidHLC for %q, got %v", s, err)
		}
	}
}

func TestClockTickAndReceive(t *testing.T) {
	base := time.Date(2026, 12, 11, 16, 20, 0, 123000000, time.UTC)
	c, err := NewClock("a9f3c210", HLC{}, DefaultMaxClockDrift)
	if err != nil {
		t.Fatalf("NewClock: %v", err)
	}

	h1, err := c.Tick(base)
	if err != nil {
		t.Fatalf("Tick 1: %v", err)
	}
	// Same millisecond -> counter increments
	h2, err := c.Tick(base)
	if err != nil {
		t.Fatalf("Tick 2: %v", err)
	}
	if CompareHLC(h1.String(), h2.String()) >= 0 {
		t.Fatalf("expected h1 < h2, got %s vs %s", h1, h2)
	}
	if h2.Counter != 1 {
		t.Fatalf("expected counter 1, got %d", h2.Counter)
	}

	// Backward local clock -> stays at last physical time and increments counter
	h3, err := c.Tick(base.Add(-30 * time.Second))
	if err != nil {
		t.Fatalf("Tick backward: %v", err)
	}
	if !h3.Time.Equal(base) || h3.Counter != 2 {
		t.Fatalf("unexpected backward clock tick: %+v", h3)
	}

	// Remote ahead by 2m (within 5m drift) -> local advances to remote time + counter+1
	remoteAhead := HLC{Time: base.Add(2 * time.Minute), Counter: 5, NodeID: "b1234567"}
	h4, err := c.Receive(remoteAhead, base)
	if err != nil {
		t.Fatalf("Receive within drift: %v", err)
	}
	if !h4.Time.Equal(remoteAhead.Time) || h4.Counter != 6 || h4.NodeID != "a9f3c210" {
		t.Fatalf("unexpected Receive result: %+v", h4)
	}

	// Remote ahead by 5m01s -> rejected with ErrClockDrift
	tooFar := HLC{Time: base.Add(5*time.Minute + time.Second), Counter: 0, NodeID: "b1234567"}
	if _, err := c.Receive(tooFar, base); !errors.Is(err, ErrClockDrift) {
		t.Fatalf("expected ErrClockDrift, got %v", err)
	}
}

func TestHLCTieBreakLexicographical(t *testing.T) {
	a := "2026-12-11T16:20:00.123Z-0001-a0000001"
	b := "2026-12-11T16:20:00.123Z-0001-b0000001"
	if CompareHLC(a, b) >= 0 {
		t.Fatalf("expected %s < %s", a, b)
	}
	pa, _ := ParseHLC(a)
	pb, _ := ParseHLC(b)
	if pa.Compare(pb) >= 0 {
		t.Fatalf("expected struct compare %s < %s", a, b)
	}
}
