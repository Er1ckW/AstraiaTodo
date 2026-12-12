package protocol

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	ProtocolVersion = 1
	SchemaVersion   = 1

	FieldDeleted = "_deleted"
	ExtPrefix    = "ext."

	EntityList                 = "list"
	EntityTask                 = "task"
	EntityTag                  = "tag"
	EntityTaskTag              = "task_tag"
	EntityTaskDependency       = "task_dependency"
	EntityAttachment           = "attachment"
	EntityEvent                = "event"
	EntityTimeBlock            = "time_block"
	EntityCalendarSubscription = "calendar_subscription"
	EntityWorkdayProfile       = "workday_profile"
)

var (
	ErrInvalidExtField = errors.New("invalid extension field name")
	ErrInvalidEnvelope = errors.New("invalid encrypted envelope")
)

var knownEntities = map[string]struct{}{
	EntityList:                 {},
	EntityTask:                 {},
	EntityTag:                  {},
	EntityTaskTag:              {},
	EntityTaskDependency:       {},
	EntityAttachment:           {},
	EntityEvent:                {},
	EntityTimeBlock:            {},
	EntityCalendarSubscription: {},
	EntityWorkdayProfile:       {},
}

// IsKnownEntityType reports whether entityType is one of the 8 protocol v1 entities.
func IsKnownEntityType(entityType string) bool {
	_, ok := knownEntities[entityType]
	return ok
}

// KnownEntityTypes returns a slice of the 8 core entity types in canonical order.
func KnownEntityTypes() []string {
	return []string{
		EntityList,
		EntityTask,
		EntityTag,
		EntityTaskTag,
		EntityTaskDependency,
		EntityAttachment,
		EntityEvent,
		EntityTimeBlock,
		EntityCalendarSubscription,
		EntityWorkdayProfile,
	}
}

// ValidateExtField checks that field matches "ext.<namespace>.<field_name>" with non-empty segments and no extra dots.
func ValidateExtField(field string) error {
	if !strings.HasPrefix(field, ExtPrefix) {
		return fmt.Errorf("%w: missing %q prefix", ErrInvalidExtField, ExtPrefix)
	}
	rest := strings.TrimPrefix(field, ExtPrefix)
	parts := strings.Split(rest, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return fmt.Errorf("%w: expected ext.<namespace>.<field_name>, got %q", ErrInvalidExtField, field)
	}
	return nil
}

// Change represents a single field-level LWW mutation.
type Change struct {
	EntityType string          `json:"entity_type"`
	EntityID   string          `json:"entity_id"`
	Field      string          `json:"field"`
	Value      json.RawMessage `json:"value"`
	HLC        string          `json:"hlc"`
}

// DeltaPayload is the plaintext JSON body encrypted inside an EncryptedEnvelope for delta batches.
type DeltaPayload struct {
	SchemaVersion int      `json:"schema_version"`
	Changes       []Change `json:"changes"`
}

// SnapshotPayload is the plaintext JSON body encrypted inside an EncryptedEnvelope for full snapshots.
type SnapshotPayload struct {
	SchemaVersion int      `json:"schema_version"`
	BaseSeq       int64    `json:"base_seq"`
	GeneratedAt   string   `json:"generated_at"`
	State         []Change `json:"state"`
}

// EncryptedEnvelope is the wire container exchanged between clients and the zero-knowledge dumb server.
type EncryptedEnvelope struct {
	BatchID         string `json:"batch_id"`
	ClientID        string `json:"client_id"`
	ProtocolVersion int    `json:"protocol_version"`
	KeyID           string `json:"key_id"`
	ClientSentAt    string `json:"client_sent_at"`
	Cipher          string `json:"cipher"`
	Nonce           string `json:"nonce"`
	Payload         string `json:"payload"`
}

// ServerDeltaRecord represents an envelope assigned a global sequence number by the server.
type ServerDeltaRecord struct {
	ServerSeq int64             `json:"server_seq"`
	Envelope  EncryptedEnvelope `json:"envelope"`
}

// PullDeltasResponse is returned by GET /v1/sync/deltas.
type PullDeltasResponse struct {
	Deltas  []ServerDeltaRecord `json:"deltas"`
	HasMore bool                `json:"has_more"`
}

// PushDeltaResponse is returned by POST /v1/sync/deltas.
type PushDeltaResponse struct {
	ServerSeq int64 `json:"server_seq"`
	Duplicate bool  `json:"duplicate"`
}

// SnapshotEnvelope wraps an EncryptedEnvelope with the server base_seq it covers.
type SnapshotEnvelope struct {
	BaseSeq  int64             `json:"base_seq"`
	Envelope EncryptedEnvelope `json:"envelope"`
}

// SyncInfo is returned by GET /v1/sync/info.
type SyncInfo struct {
	ServerTimeUTC        string `json:"server_time_utc"`
	LatestSeq            int64  `json:"latest_seq"`
	MinAvailableSeq      int64  `json:"min_available_seq"`
	MaxClockDriftSeconds int64  `json:"max_clock_drift_seconds"`
}

// SyncErrorResponse is the structured error body returned by the server.
type SyncErrorResponse struct {
	Error   string `json:"error"`
	Message string `json:"message"`
}

// ValidateEnvelope checks structural validity of an EncryptedEnvelope's outer metadata.
func ValidateEnvelope(env EncryptedEnvelope) error {
	if env.BatchID == "" || strings.Contains(env.BatchID, "|") {
		return fmt.Errorf("%w: invalid batch_id", ErrInvalidEnvelope)
	}
	if err := ValidateNodeID(env.ClientID); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidEnvelope, err)
	}
	if env.ProtocolVersion != ProtocolVersion {
		return fmt.Errorf("%w: unsupported protocol_version %d", ErrInvalidEnvelope, env.ProtocolVersion)
	}
	if env.KeyID == "" || strings.Contains(env.KeyID, "|") {
		return fmt.Errorf("%w: invalid key_id", ErrInvalidEnvelope)
	}
	if _, err := time.Parse(time.RFC3339Nano, env.ClientSentAt); err != nil {
		return fmt.Errorf("%w: invalid client_sent_at: %v", ErrInvalidEnvelope, err)
	}
	if env.Cipher != CipherXChaCha20Poly1305 {
		return fmt.Errorf("%w: unsupported cipher %q", ErrInvalidEnvelope, env.Cipher)
	}
	if env.Nonce == "" || env.Payload == "" {
		return fmt.Errorf("%w: missing nonce or payload", ErrInvalidEnvelope)
	}
	return nil
}
