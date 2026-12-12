package protocol

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

var (
	ErrInvalidID = errors.New("invalid entity identifier")
)

// NewEntityID generates a time-ordered UUIDv7 string for standard entities.
func NewEntityID() string {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.NewString()
	}
	return id.String()
}

// NewBatchID generates a time-ordered UUIDv7 string for a delta batch.
func NewBatchID() string {
	return NewEntityID()
}

// NewClientID generates a random 8-character lowercase hex node identifier.
func NewClientID() string {
	var buf [4]byte
	if _, err := rand.Read(buf[:]); err != nil {
		u := uuid.New()
		return hex.EncodeToString(u[:4])
	}
	return hex.EncodeToString(buf[:])
}

// TaskTagID constructs the deterministic composite ID for a task_tag association.
func TaskTagID(taskID, tagID string) string {
	return taskID + ":" + tagID
}

// ParseTaskTagID splits a "{task_id}:{tag_id}" composite identifier.
func ParseTaskTagID(id string) (taskID, tagID string, err error) {
	parts := strings.Split(id, ":")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("%w: invalid task_tag id %q", ErrInvalidID, id)
	}
	return parts[0], parts[1], nil
}

// TaskDependencyID constructs the deterministic composite ID "{task_id}:{depends_on_id}"
// representing that taskID requires dependsOnID to complete first.
func TaskDependencyID(taskID, dependsOnID string) string {
	return taskID + ":" + dependsOnID
}

// ParseTaskDependencyID splits a "{task_id}:{depends_on_id}" composite identifier.
func ParseTaskDependencyID(id string) (taskID, dependsOnID string, err error) {
	parts := strings.Split(id, ":")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("%w: invalid task_dependency id %q", ErrInvalidID, id)
	}
	return parts[0], parts[1], nil
}

// RecurringTaskInstanceID deterministically derives an RFC 4122 UUIDv5 from seriesID and occurrenceKey.
// For SCHEDULE mode, occurrenceKey is "YYYY-MM-DD"; for COMPLETION mode, "seq_1", "seq_2", etc.
func RecurringTaskInstanceID(seriesID, occurrenceKey string) (string, error) {
	ns, err := uuid.Parse(seriesID)
	if err != nil {
		return "", fmt.Errorf("%w: invalid series_id %q: %v", ErrInvalidID, seriesID, err)
	}
	if occurrenceKey == "" {
		return "", fmt.Errorf("%w: empty occurrence_key", ErrInvalidID)
	}
	return uuid.NewSHA1(ns, []byte(occurrenceKey)).String(), nil
}
