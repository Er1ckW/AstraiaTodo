package protocol

import (
	"bytes"
	"errors"
	"testing"
	"time"
)

func TestIDsAndUUIDv5Determinism(t *testing.T) {
	id1 := NewEntityID()
	id2 := NewEntityID()
	if id1 == id2 || len(id1) != 36 {
		t.Fatalf("unexpected entity IDs: %q, %q", id1, id2)
	}

	seriesID := "019b0e50-1000-7000-8000-000000000010"
	occ1, err := RecurringTaskInstanceID(seriesID, "2026-12-14")
	if err != nil {
		t.Fatalf("RecurringTaskInstanceID: %v", err)
	}
	occ2, err := RecurringTaskInstanceID(seriesID, "2026-12-14")
	if err != nil {
		t.Fatalf("RecurringTaskInstanceID 2: %v", err)
	}
	if occ1 != occ2 {
		t.Fatalf("UUIDv5 not deterministic: %s != %s", occ1, occ2)
	}
	// Fixed expected RFC 4122 UUIDv5 value so cross-language implementations match
	const expected = "cf9bdef8-f3fa-595d-99ed-4ad01daa3f85"
	if occ1 != expected {
		t.Fatalf("UUIDv5 mismatch: got %s, want %s", occ1, expected)
	}
	occDiff, _ := RecurringTaskInstanceID(seriesID, "2026-12-21")
	if occDiff == occ1 {
		t.Fatalf("expected distinct UUIDv5 for different occurrence keys")
	}

	tt := TaskTagID("t1", "tag1")
	pTask, pTag, err := ParseTaskTagID(tt)
	if err != nil || pTask != "t1" || pTag != "tag1" {
		t.Fatalf("ParseTaskTagID mismatch: %q %q %v", pTask, pTag, err)
	}
}

func TestEnvelopeSealOpenAndAADTamper(t *testing.T) {
	dek := bytes.Repeat([]byte{0x42}, DEKSize)
	plain := []byte(`{"schema_version":1,"changes":[]}`)
	sentAt := time.Date(2026, 12, 11, 16, 21, 12, 0, time.UTC)

	env, err := SealPayload(dek, "019b0e4d-1122-7000-9abc-def012345678", "a9f3c210", "k_2026_01", sentAt, plain)
	if err != nil {
		t.Fatalf("SealPayload: %v", err)
	}
	got, err := OpenPayload(dek, env)
	if err != nil {
		t.Fatalf("OpenPayload: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("plaintext mismatch: got %s, want %s", got, plain)
	}

	// Tamper batch_id -> AAD check must fail
	tampered := env
	tampered.BatchID = "019b0e4d-1122-7000-9abc-def012345679"
	if _, err := OpenPayload(dek, tampered); !errors.Is(err, ErrCryptoFailed) {
		t.Fatalf("expected ErrCryptoFailed on tampered batch_id, got %v", err)
	}

	// Tamper client_id -> AAD check must fail
	tampered = env
	tampered.ClientID = "b9f3c210"
	if _, err := OpenPayload(dek, tampered); !errors.Is(err, ErrCryptoFailed) {
		t.Fatalf("expected ErrCryptoFailed on tampered client_id, got %v", err)
	}

	// Tamper key_id -> AAD check must fail
	tampered = env
	tampered.KeyID = "k_2026_02"
	if _, err := OpenPayload(dek, tampered); !errors.Is(err, ErrCryptoFailed) {
		t.Fatalf("expected ErrCryptoFailed on tampered key_id, got %v", err)
	}
}

func TestKeyBundleAndBlobCrypto(t *testing.T) {
	// Fast Argon2id params for unit test speed
	fast := &Argon2Params{Time: 1, MemoryKiB: 8 * 1024, Threads: 1}
	dek, recoveryKey, bundle, err := CreateVault("correct-horse-battery", "k_2026_01", fast)
	if err != nil {
		t.Fatalf("CreateVault: %v", err)
	}

	unlockedPW, err := UnlockWithPassword(bundle, "correct-horse-battery")
	if err != nil {
		t.Fatalf("UnlockWithPassword: %v", err)
	}
	if !bytes.Equal(dek, unlockedPW) {
		t.Fatal("DEK mismatch on password unlock")
	}

	if _, err := UnlockWithPassword(bundle, "wrong-password"); !errors.Is(err, ErrKeyMismatch) {
		t.Fatalf("expected ErrKeyMismatch, got %v", err)
	}

	unlockedRec, err := UnlockWithRecoveryKey(bundle, recoveryKey)
	if err != nil {
		t.Fatalf("UnlockWithRecoveryKey: %v", err)
	}
	if !bytes.Equal(dek, unlockedRec) {
		t.Fatal("DEK mismatch on recovery unlock")
	}

	// Rewrap password without changing DEK or recovery key
	bundle2, err := RewrapPassword(bundle, dek, "new-master-password", fast)
	if err != nil {
		t.Fatalf("RewrapPassword: %v", err)
	}
	unlockedNew, err := UnlockWithPassword(bundle2, "new-master-password")
	if err != nil || !bytes.Equal(dek, unlockedNew) {
		t.Fatalf("UnlockWithPassword after rewrap failed: %v", err)
	}
	unlockedRec2, err := UnlockWithRecoveryKey(bundle2, recoveryKey)
	if err != nil || !bytes.Equal(dek, unlockedRec2) {
		t.Fatalf("Recovery key still works after password rewrap: %v", err)
	}

	// Blob encryption & tamper check
	blobPlain := []byte("hello attachment bytes")
	cipherBytes, plainSHA, cipherSHA, err := EncryptBlob(dek, blobPlain)
	if err != nil {
		t.Fatalf("EncryptBlob: %v", err)
	}
	if len(plainSHA) != 64 || len(cipherSHA) != 64 || plainSHA == cipherSHA {
		t.Fatalf("unexpected blob hashes: plain=%s cipher=%s", plainSHA, cipherSHA)
	}
	gotBlob, err := DecryptBlob(dek, cipherBytes, plainSHA)
	if err != nil || !bytes.Equal(gotBlob, blobPlain) {
		t.Fatalf("DecryptBlob failed: %v", err)
	}

	// Tamper ciphertext
	cipherBytes[len(cipherBytes)-1] ^= 0xFF
	if _, err := DecryptBlob(dek, cipherBytes, plainSHA); !errors.Is(err, ErrCryptoFailed) {
		t.Fatalf("expected ErrCryptoFailed on tampered blob, got %v", err)
	}
}
