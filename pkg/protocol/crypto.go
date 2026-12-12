package protocol

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/hkdf"
)

const (
	CipherXChaCha20Poly1305 = "xchacha20-poly1305"
	DEKSize                 = chacha20poly1305.KeySize   // 32 bytes
	XChaChaNonceSize        = chacha20poly1305.NonceSizeX // 24 bytes
	MaxDecompressedBytes    = 64 * 1024 * 1024           // 64 MiB safety cap
)

var (
	ErrCryptoFailed      = errors.New("cryptographic operation failed")
	ErrKeyMismatch       = errors.New("invalid password or recovery key")
	ErrDecompressTooBig  = errors.New("decompressed payload exceeds safety limit")
	ErrBlobHashMismatch  = errors.New("blob content hash mismatch")
)

// Argon2Params configures the Argon2id password KDF.
type Argon2Params struct {
	Time      uint32 `json:"time"`
	MemoryKiB uint32 `json:"memory_kib"`
	Threads   uint8  `json:"threads"`
}

// DefaultArgon2Params returns strong interactive Argon2id parameters.
func DefaultArgon2Params() Argon2Params {
	return Argon2Params{
		Time:      3,
		MemoryKiB: 64 * 1024,
		Threads:   4,
	}
}

// KeyBundle stores the dual-layer wrapped DEK for zero-knowledge multi-device unlock.
type KeyBundle struct {
	Version              int          `json:"version"`
	KeyID                string       `json:"key_id"`
	Cipher               string       `json:"cipher"`
	Argon2               Argon2Params `json:"argon2"`
	PasswordSalt         string       `json:"password_salt"`
	PasswordNonce        string       `json:"password_nonce"`
	WrappedDEKPassword   string       `json:"wrapped_dek_password"`
	RecoverySalt         string       `json:"recovery_salt"`
	RecoveryNonce        string       `json:"recovery_nonce"`
	WrappedDEKRecovery   string       `json:"wrapped_dek_recovery"`
	CreatedAt            string       `json:"created_at"`
}

// EnvelopeAAD builds the canonical AEAD additional authenticated data string.
func EnvelopeAAD(protocolVersion int, batchID, clientID, keyID string) ([]byte, error) {
	if batchID == "" || clientID == "" || keyID == "" {
		return nil, fmt.Errorf("%w: empty AAD component", ErrInvalidEnvelope)
	}
	if strings.Contains(batchID, "|") || strings.Contains(clientID, "|") || strings.Contains(keyID, "|") {
		return nil, fmt.Errorf("%w: AAD component must not contain '|'", ErrInvalidEnvelope)
	}
	return []byte(fmt.Sprintf("astraia-envelope-v1|%d|%s|%s|%s", protocolVersion, batchID, clientID, keyID)), nil
}

// SealPayload compresses plaintextJSON with Gzip and encrypts it into an EncryptedEnvelope.
func SealPayload(dek []byte, batchID, clientID, keyID string, sentAt time.Time, plaintextJSON []byte) (EncryptedEnvelope, error) {
	nonce := make([]byte, XChaChaNonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return EncryptedEnvelope{}, fmt.Errorf("%w: %v", ErrCryptoFailed, err)
	}
	return SealPayloadWithNonce(dek, batchID, clientID, keyID, sentAt, nonce, plaintextJSON)
}

// SealPayloadWithNonce encrypts plaintextJSON using a caller-supplied 24-byte nonce (used for deterministic test vectors).
func SealPayloadWithNonce(dek []byte, batchID, clientID, keyID string, sentAt time.Time, nonce, plaintextJSON []byte) (EncryptedEnvelope, error) {
	if len(dek) != DEKSize {
		return EncryptedEnvelope{}, fmt.Errorf("%w: invalid DEK length %d", ErrCryptoFailed, len(dek))
	}
	if len(nonce) != XChaChaNonceSize {
		return EncryptedEnvelope{}, fmt.Errorf("%w: invalid nonce length %d", ErrCryptoFailed, len(nonce))
	}
	if err := ValidateNodeID(clientID); err != nil {
		return EncryptedEnvelope{}, fmt.Errorf("%w: %v", ErrInvalidEnvelope, err)
	}
	aad, err := EnvelopeAAD(ProtocolVersion, batchID, clientID, keyID)
	if err != nil {
		return EncryptedEnvelope{}, err
	}

	var gzBuf bytes.Buffer
	gz := gzip.NewWriter(&gzBuf)
	if _, err := gz.Write(plaintextJSON); err != nil {
		return EncryptedEnvelope{}, err
	}
	if err := gz.Close(); err != nil {
		return EncryptedEnvelope{}, err
	}

	aead, err := chacha20poly1305.NewX(dek)
	if err != nil {
		return EncryptedEnvelope{}, fmt.Errorf("%w: %v", ErrCryptoFailed, err)
	}
	ciphertext := aead.Seal(nil, nonce, gzBuf.Bytes(), aad)

	return EncryptedEnvelope{
		BatchID:         batchID,
		ClientID:        clientID,
		ProtocolVersion: ProtocolVersion,
		KeyID:           keyID,
		ClientSentAt:    sentAt.UTC().Format(time.RFC3339Nano),
		Cipher:          CipherXChaCha20Poly1305,
		Nonce:           base64.StdEncoding.EncodeToString(nonce),
		Payload:         base64.StdEncoding.EncodeToString(ciphertext),
	}, nil
}

// OpenPayload validates AAD, decrypts, and gunzips an EncryptedEnvelope back to plaintext JSON.
func OpenPayload(dek []byte, env EncryptedEnvelope) ([]byte, error) {
	if len(dek) != DEKSize {
		return nil, fmt.Errorf("%w: invalid DEK length %d", ErrCryptoFailed, len(dek))
	}
	if err := ValidateEnvelope(env); err != nil {
		return nil, err
	}
	aad, err := EnvelopeAAD(env.ProtocolVersion, env.BatchID, env.ClientID, env.KeyID)
	if err != nil {
		return nil, err
	}
	nonce, err := base64.StdEncoding.DecodeString(env.Nonce)
	if err != nil || len(nonce) != XChaChaNonceSize {
		return nil, fmt.Errorf("%w: invalid nonce", ErrCryptoFailed)
	}
	ciphertext, err := base64.StdEncoding.DecodeString(env.Payload)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid payload encoding", ErrCryptoFailed)
	}

	aead, err := chacha20poly1305.NewX(dek)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCryptoFailed, err)
	}
	compressed, err := aead.Open(nil, nonce, ciphertext, aad)
	if err != nil {
		return nil, fmt.Errorf("%w: authentication failed: %v", ErrCryptoFailed, err)
	}

	zr, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, fmt.Errorf("%w: gzip open: %v", ErrCryptoFailed, err)
	}
	defer zr.Close()

	limited := io.LimitReader(zr, MaxDecompressedBytes+1)
	plain, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("%w: gzip read: %v", ErrCryptoFailed, err)
	}
	if int64(len(plain)) > MaxDecompressedBytes {
		return nil, ErrDecompressTooBig
	}
	return plain, nil
}

func formatRecoveryKey(raw []byte) string {
	enc := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw)
	var groups []string
	for i := 0; i < len(enc); i += 4 {
		end := i + 4
		if end > len(enc) {
			end = len(enc)
		}
		groups = append(groups, enc[i:end])
	}
	return strings.Join(groups, "-")
}

func parseRecoveryKey(key string) ([]byte, error) {
	cleaned := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(key), "-", ""))
	cleaned = strings.ReplaceAll(cleaned, " ", "")
	raw, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(cleaned)
	if err != nil || len(raw) != DEKSize {
		return nil, fmt.Errorf("%w: invalid recovery key", ErrKeyMismatch)
	}
	return raw, nil
}

func deriveRecoveryWrapKey(recoveryBytes, salt []byte, keyID string) ([]byte, error) {
	r := hkdf.New(sha256.New, recoveryBytes, salt, []byte("astraia-recovery-wrap-v1|"+keyID))
	out := make([]byte, DEKSize)
	if _, err := io.ReadFull(r, out); err != nil {
		return nil, err
	}
	return out, nil
}

func wrapDEKWithPassword(dek []byte, masterPassword, keyID string, params Argon2Params) (saltB64, nonceB64, wrappedB64 string, err error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", "", "", err
	}
	nonce := make([]byte, XChaChaNonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return "", "", "", err
	}
	kek := argon2.IDKey([]byte(masterPassword), salt, params.Time, params.MemoryKiB, params.Threads, DEKSize)
	aead, err := chacha20poly1305.NewX(kek)
	if err != nil {
		return "", "", "", err
	}
	aad := []byte("astraia-kek-wrap-v1|" + keyID)
	wrapped := aead.Seal(nil, nonce, dek, aad)
	return base64.StdEncoding.EncodeToString(salt),
		base64.StdEncoding.EncodeToString(nonce),
		base64.StdEncoding.EncodeToString(wrapped),
		nil
}

// CreateVault generates a random 256-bit DEK and a dual-layer KeyBundle protected by
// both masterPassword (Argon2id) and a freshly generated Base32 recovery key.
func CreateVault(masterPassword, keyID string, params *Argon2Params) (dek []byte, recoveryKey string, bundle KeyBundle, err error) {
	if masterPassword == "" {
		return nil, "", KeyBundle{}, fmt.Errorf("%w: master password cannot be empty", ErrCryptoFailed)
	}
	if keyID == "" {
		keyID = "k_1"
	}
	p := DefaultArgon2Params()
	if params != nil {
		p = *params
	}

	dek = make([]byte, DEKSize)
	if _, err := rand.Read(dek); err != nil {
		return nil, "", KeyBundle{}, err
	}
	recoveryBytes := make([]byte, DEKSize)
	if _, err := rand.Read(recoveryBytes); err != nil {
		return nil, "", KeyBundle{}, err
	}
	recoveryKey = formatRecoveryKey(recoveryBytes)

	pwSalt, pwNonce, pwWrapped, err := wrapDEKWithPassword(dek, masterPassword, keyID, p)
	if err != nil {
		return nil, "", KeyBundle{}, err
	}

	recSalt := make([]byte, 16)
	if _, err := rand.Read(recSalt); err != nil {
		return nil, "", KeyBundle{}, err
	}
	recNonce := make([]byte, XChaChaNonceSize)
	if _, err := rand.Read(recNonce); err != nil {
		return nil, "", KeyBundle{}, err
	}
	recWrapKey, err := deriveRecoveryWrapKey(recoveryBytes, recSalt, keyID)
	if err != nil {
		return nil, "", KeyBundle{}, err
	}
	recAEAD, err := chacha20poly1305.NewX(recWrapKey)
	if err != nil {
		return nil, "", KeyBundle{}, err
	}
	recWrapped := recAEAD.Seal(nil, recNonce, dek, []byte("astraia-recovery-aad-v1|"+keyID))

	bundle = KeyBundle{
		Version:            1,
		KeyID:              keyID,
		Cipher:             CipherXChaCha20Poly1305,
		Argon2:             p,
		PasswordSalt:       pwSalt,
		PasswordNonce:      pwNonce,
		WrappedDEKPassword: pwWrapped,
		RecoverySalt:       base64.StdEncoding.EncodeToString(recSalt),
		RecoveryNonce:      base64.StdEncoding.EncodeToString(recNonce),
		WrappedDEKRecovery: base64.StdEncoding.EncodeToString(recWrapped),
		CreatedAt:          time.Now().UTC().Format(time.RFC3339),
	}
	return dek, recoveryKey, bundle, nil
}

// UnlockWithPassword unwraps the 256-bit DEK from bundle using the master password.
func UnlockWithPassword(bundle KeyBundle, masterPassword string) ([]byte, error) {
	salt, err := base64.StdEncoding.DecodeString(bundle.PasswordSalt)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid password salt", ErrCryptoFailed)
	}
	nonce, err := base64.StdEncoding.DecodeString(bundle.PasswordNonce)
	if err != nil || len(nonce) != XChaChaNonceSize {
		return nil, fmt.Errorf("%w: invalid password nonce", ErrCryptoFailed)
	}
	wrapped, err := base64.StdEncoding.DecodeString(bundle.WrappedDEKPassword)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid wrapped key", ErrCryptoFailed)
	}
	kek := argon2.IDKey([]byte(masterPassword), salt, bundle.Argon2.Time, bundle.Argon2.MemoryKiB, bundle.Argon2.Threads, DEKSize)
	aead, err := chacha20poly1305.NewX(kek)
	if err != nil {
		return nil, err
	}
	dek, err := aead.Open(nil, nonce, wrapped, []byte("astraia-kek-wrap-v1|"+bundle.KeyID))
	if err != nil {
		return nil, ErrKeyMismatch
	}
	return dek, nil
}

// UnlockWithRecoveryKey unwraps the 256-bit DEK from bundle using the Base32 recovery key.
func UnlockWithRecoveryKey(bundle KeyBundle, recoveryKey string) ([]byte, error) {
	recoveryBytes, err := parseRecoveryKey(recoveryKey)
	if err != nil {
		return nil, err
	}
	salt, err := base64.StdEncoding.DecodeString(bundle.RecoverySalt)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid recovery salt", ErrCryptoFailed)
	}
	nonce, err := base64.StdEncoding.DecodeString(bundle.RecoveryNonce)
	if err != nil || len(nonce) != XChaChaNonceSize {
		return nil, fmt.Errorf("%w: invalid recovery nonce", ErrCryptoFailed)
	}
	wrapped, err := base64.StdEncoding.DecodeString(bundle.WrappedDEKRecovery)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid wrapped recovery key", ErrCryptoFailed)
	}
	wrapKey, err := deriveRecoveryWrapKey(recoveryBytes, salt, bundle.KeyID)
	if err != nil {
		return nil, err
	}
	aead, err := chacha20poly1305.NewX(wrapKey)
	if err != nil {
		return nil, err
	}
	dek, err := aead.Open(nil, nonce, wrapped, []byte("astraia-recovery-aad-v1|"+bundle.KeyID))
	if err != nil {
		return nil, ErrKeyMismatch
	}
	return dek, nil
}

// RewrapPassword re-encrypts the existing DEK with a new master password without changing the DEK or recovery wrap.
func RewrapPassword(bundle KeyBundle, dek []byte, newPassword string, params *Argon2Params) (KeyBundle, error) {
	if len(dek) != DEKSize {
		return KeyBundle{}, fmt.Errorf("%w: invalid DEK length", ErrCryptoFailed)
	}
	if newPassword == "" {
		return KeyBundle{}, fmt.Errorf("%w: password cannot be empty", ErrCryptoFailed)
	}
	p := bundle.Argon2
	if params != nil {
		p = *params
	}
	if p.Time == 0 {
		p = DefaultArgon2Params()
	}
	pwSalt, pwNonce, pwWrapped, err := wrapDEKWithPassword(dek, newPassword, bundle.KeyID, p)
	if err != nil {
		return KeyBundle{}, err
	}
	updated := bundle
	updated.Argon2 = p
	updated.PasswordSalt = pwSalt
	updated.PasswordNonce = pwNonce
	updated.WrappedDEKPassword = pwWrapped
	return updated, nil
}

func deriveBlobKey(dek []byte) ([]byte, error) {
	if len(dek) != DEKSize {
		return nil, fmt.Errorf("%w: invalid DEK length", ErrCryptoFailed)
	}
	r := hkdf.New(sha256.New, dek, nil, []byte("astraia-blob-key-v1"))
	out := make([]byte, DEKSize)
	if _, err := io.ReadFull(r, out); err != nil {
		return nil, err
	}
	return out, nil
}

// EncryptBlob encrypts an attachment binary under an HKDF-derived blob key.
// Wire format: nonce(24 bytes) || XChaCha20-Poly1305(plaintext, AAD="astraia-blob-v1").
func EncryptBlob(dek, plaintext []byte) (cipherBytes []byte, plainSHA256, cipherSHA256 string, err error) {
	blobKey, err := deriveBlobKey(dek)
	if err != nil {
		return nil, "", "", err
	}
	nonce := make([]byte, XChaChaNonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return nil, "", "", err
	}
	aead, err := chacha20poly1305.NewX(blobKey)
	if err != nil {
		return nil, "", "", err
	}
	pSum := sha256.Sum256(plaintext)
	plainSHA256 = hex.EncodeToString(pSum[:])

	out := make([]byte, XChaChaNonceSize, XChaChaNonceSize+len(plaintext)+aead.Overhead())
	copy(out, nonce)
	out = aead.Seal(out, nonce, plaintext, []byte("astraia-blob-v1"))

	cSum := sha256.Sum256(out)
	cipherSHA256 = hex.EncodeToString(cSum[:])
	return out, plainSHA256, cipherSHA256, nil
}

// DecryptBlob decrypts an attachment blob and optionally verifies expectedPlainSHA256.
func DecryptBlob(dek, cipherBytes []byte, expectedPlainSHA256 string) ([]byte, error) {
	if len(cipherBytes) < XChaChaNonceSize {
		return nil, fmt.Errorf("%w: ciphertext too short", ErrCryptoFailed)
	}
	blobKey, err := deriveBlobKey(dek)
	if err != nil {
		return nil, err
	}
	aead, err := chacha20poly1305.NewX(blobKey)
	if err != nil {
		return nil, err
	}
	nonce := cipherBytes[:XChaChaNonceSize]
	plain, err := aead.Open(nil, nonce, cipherBytes[XChaChaNonceSize:], []byte("astraia-blob-v1"))
	if err != nil {
		return nil, fmt.Errorf("%w: blob decryption failed: %v", ErrCryptoFailed, err)
	}
	if expectedPlainSHA256 != "" {
		sum := sha256.Sum256(plain)
		got := hex.EncodeToString(sum[:])
		if subtle.ConstantTimeCompare([]byte(got), []byte(strings.ToLower(expectedPlainSHA256))) != 1 {
			return nil, fmt.Errorf("%w: expected %s, got %s", ErrBlobHashMismatch, expectedPlainSHA256, got)
		}
	}
	return plain, nil
}
