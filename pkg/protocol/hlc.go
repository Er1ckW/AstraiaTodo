package protocol

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultMaxClockDrift is the maximum allowed future clock skew for incoming HLCs and sync envelopes.
	DefaultMaxClockDrift = 5 * time.Minute

	hlcTimeLayout = "2006-01-02T15:04:05.000Z"
)

var (
	ErrInvalidHLC      = errors.New("invalid HLC format")
	ErrClockDrift      = errors.New("HLC physical time exceeds max clock drift")
	ErrCounterOverflow = errors.New("HLC logical counter overflow")
)

// HLC represents a Hybrid Logical Clock timestamp serialized as:
// <YYYY-MM-DDTHH:mm:ss.SSSZ>-<4-HEX>-<client_id>
type HLC struct {
	Time    time.Time
	Counter uint16
	NodeID  string
}

// ValidateNodeID checks that nodeID is 8..16 lowercase ASCII alphanumeric characters.
func ValidateNodeID(nodeID string) error {
	if len(nodeID) < 8 || len(nodeID) > 16 {
		return fmt.Errorf("%w: node_id length must be 8..16", ErrInvalidHLC)
	}
	for i := 0; i < len(nodeID); i++ {
		c := nodeID[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')) {
			return fmt.Errorf("%w: node_id must match [a-z0-9]{8,16}", ErrInvalidHLC)
		}
	}
	return nil
}

// String formats the HLC into its fixed-length lexicographically sortable ASCII representation.
func (h HLC) String() string {
	t := h.Time.UTC().Truncate(time.Millisecond)
	return fmt.Sprintf("%s-%04X-%s", t.Format(hlcTimeLayout), h.Counter, h.NodeID)
}

// IsZero reports whether the HLC is uninitialized.
func (h HLC) IsZero() bool {
	return h.Time.IsZero() && h.Counter == 0 && h.NodeID == ""
}

// ParseHLC strictly parses an HLC string.
func ParseHLC(s string) (HLC, error) {
	// Minimum length: 24 (time) + 1 ('-') + 4 (hex) + 1 ('-') + 8 (nodeID) = 38
	if len(s) < 38 || len(s) > 46 {
		return HLC{}, fmt.Errorf("%w: invalid length", ErrInvalidHLC)
	}
	if s[24] != '-' || s[29] != '-' {
		return HLC{}, fmt.Errorf("%w: invalid delimiter positions", ErrInvalidHLC)
	}
	timePart := s[:24]
	if timePart[10] != 'T' || timePart[19] != '.' || timePart[23] != 'Z' {
		return HLC{}, fmt.Errorf("%w: invalid UTC timestamp layout", ErrInvalidHLC)
	}
	t, err := time.Parse(hlcTimeLayout, timePart)
	if err != nil {
		return HLC{}, fmt.Errorf("%w: %v", ErrInvalidHLC, err)
	}
	// Ensure exact canonical round-trip (rejects invalid padding or non-numeric chars)
	if t.UTC().Format(hlcTimeLayout) != timePart {
		return HLC{}, fmt.Errorf("%w: non-canonical timestamp", ErrInvalidHLC)
	}

	hexPart := s[25:29]
	var counter uint16
	for i := 0; i < 4; i++ {
		c := hexPart[i]
		var v uint16
		switch {
		case c >= '0' && c <= '9':
			v = uint16(c - '0')
		case c >= 'A' && c <= 'F':
			v = uint16(c-'A') + 10
		default:
			return HLC{}, fmt.Errorf("%w: counter must be 4 uppercase hex chars", ErrInvalidHLC)
		}
		counter = (counter << 4) | v
	}

	nodeID := s[30:]
	if err := ValidateNodeID(nodeID); err != nil {
		return HLC{}, err
	}

	return HLC{
		Time:    t.UTC(),
		Counter: counter,
		NodeID:  nodeID,
	}, nil
}

// CompareHLC compares two valid HLC strings using ASCII byte order.
// Returns -1 if a < b, 0 if a == b, +1 if a > b.
func CompareHLC(a, b string) int {
	return strings.Compare(a, b)
}

// Compare compares two HLC structs.
func (h HLC) Compare(other HLC) int {
	t1 := h.Time.UTC().Truncate(time.Millisecond)
	t2 := other.Time.UTC().Truncate(time.Millisecond)
	if t1.Before(t2) {
		return -1
	}
	if t1.After(t2) {
		return 1
	}
	if h.Counter < other.Counter {
		return -1
	}
	if h.Counter > other.Counter {
		return 1
	}
	return strings.Compare(h.NodeID, other.NodeID)
}

// Clock generates monotonically increasing HLC values for a single client node.
type Clock struct {
	mu       sync.Mutex
	nodeID   string
	last     HLC
	maxDrift time.Duration
}

// NewClock constructs an HLC Clock. If maxDrift <= 0, DefaultMaxClockDrift is used.
func NewClock(nodeID string, initialLast HLC, maxDrift time.Duration) (*Clock, error) {
	if err := ValidateNodeID(nodeID); err != nil {
		return nil, err
	}
	if maxDrift <= 0 {
		maxDrift = DefaultMaxClockDrift
	}
	if !initialLast.IsZero() {
		initialLast.Time = initialLast.Time.UTC().Truncate(time.Millisecond)
	}
	return &Clock{
		nodeID:   nodeID,
		last:     initialLast,
		maxDrift: maxDrift,
	}, nil
}

// NodeID returns the local node identifier.
func (c *Clock) NodeID() string {
	return c.nodeID
}

// MaxDrift returns the configured maximum clock drift allowance.
func (c *Clock) MaxDrift() time.Duration {
	return c.maxDrift
}

// Last returns the most recent HLC seen or emitted by this clock.
func (c *Clock) Last() HLC {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.last
}

// ValidateDrift checks whether remote HLC physical time is within maxDrift ahead of now.
func (c *Clock) ValidateDrift(remote HLC, now time.Time) error {
	nowMs := now.UTC().Truncate(time.Millisecond)
	remoteMs := remote.Time.UTC().Truncate(time.Millisecond)
	if remoteMs.Sub(nowMs) > c.maxDrift {
		return fmt.Errorf("%w: remote %s is %s ahead of local %s (max %s)",
			ErrClockDrift, remoteMs.Format(hlcTimeLayout), remoteMs.Sub(nowMs), nowMs.Format(hlcTimeLayout), c.maxDrift)
	}
	return nil
}

// Tick generates a new strictly monotonic HLC for a local event at wall time now.
func (c *Clock) Tick(now time.Time) (HLC, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	nowMs := now.UTC().Truncate(time.Millisecond)
	lastMs := c.last.Time.UTC().Truncate(time.Millisecond)

	var next HLC
	if !c.last.IsZero() && !nowMs.After(lastMs) {
		if c.last.Counter == 0xFFFF {
			return HLC{}, ErrCounterOverflow
		}
		next = HLC{
			Time:    lastMs,
			Counter: c.last.Counter + 1,
			NodeID:  c.nodeID,
		}
	} else {
		next = HLC{
			Time:    nowMs,
			Counter: 0,
			NodeID:  c.nodeID,
		}
	}

	c.last = next
	return next, nil
}

// Receive merges a remote HLC into the local clock and returns the updated clock state.
func (c *Clock) Receive(remote HLC, now time.Time) (HLC, error) {
	if err := ValidateNodeID(remote.NodeID); err != nil {
		return HLC{}, err
	}
	if err := c.ValidateDrift(remote, now); err != nil {
		return HLC{}, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	nowMs := now.UTC().Truncate(time.Millisecond)
	lastMs := c.last.Time.UTC().Truncate(time.Millisecond)
	remoteMs := remote.Time.UTC().Truncate(time.Millisecond)

	maxMs := nowMs
	if !c.last.IsZero() && lastMs.After(maxMs) {
		maxMs = lastMs
	}
	if remoteMs.After(maxMs) {
		maxMs = remoteMs
	}

	var counter uint16
	switch {
	case !c.last.IsZero() && maxMs.Equal(lastMs) && maxMs.Equal(remoteMs):
		maxC := c.last.Counter
		if remote.Counter > maxC {
			maxC = remote.Counter
		}
		if maxC == 0xFFFF {
			return HLC{}, ErrCounterOverflow
		}
		counter = maxC + 1
	case !c.last.IsZero() && maxMs.Equal(lastMs):
		if c.last.Counter == 0xFFFF {
			return HLC{}, ErrCounterOverflow
		}
		counter = c.last.Counter + 1
	case maxMs.Equal(remoteMs):
		if remote.Counter == 0xFFFF {
			return HLC{}, ErrCounterOverflow
		}
		counter = remote.Counter + 1
	default:
		counter = 0
	}

	next := HLC{
		Time:    maxMs,
		Counter: counter,
		NodeID:  c.nodeID,
	}
	c.last = next
	return next, nil
}
