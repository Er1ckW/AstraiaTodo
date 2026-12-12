package server

import (
	"context"
	"errors"

	"astraia-todo/pkg/protocol"
)

var (
	ErrCompacted     = errors.New("requested sequence has been compacted")
	ErrNotFound      = errors.New("resource not found")
	ErrStaleSnapshot = errors.New("snapshot base_seq is stale or ahead of latest_seq")
)

// Store abstracts server-side persistence for encrypted delta envelopes, snapshots,
// ciphertext blobs, and the dual-layer KeyBundle.
type Store interface {
	GetInfo(ctx context.Context) (latestSeq int64, minAvailableSeq int64, err error)
	AppendDelta(ctx context.Context, env protocol.EncryptedEnvelope) (serverSeq int64, duplicate bool, err error)
	ListDeltas(ctx context.Context, since int64, limit int) (records []protocol.ServerDeltaRecord, hasMore bool, err error)
	SaveSnapshot(ctx context.Context, snap protocol.SnapshotEnvelope) error
	GetLatestSnapshot(ctx context.Context) (protocol.SnapshotEnvelope, error)
	Compact(ctx context.Context, upToSeq int64) error
	PutBlob(ctx context.Context, sha256Hex string, data []byte) error
	GetBlob(ctx context.Context, sha256Hex string) ([]byte, error)
	SaveKeyBundle(ctx context.Context, bundle protocol.KeyBundle) error
	GetKeyBundle(ctx context.Context) (protocol.KeyBundle, error)
	Close() error
}
