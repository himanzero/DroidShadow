package crypto

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

func testKDFParams() KDFParams {
	return KDFParams{
		Algorithm: "argon2id",
		Salt:      []byte("0123456789abcdef"),
		Time:      1,
		MemoryKiB: 8 * 1024,
		Threads:   1,
		KeyLen:    MasterKeySize,
	}
}

func TestWrapUnwrapMasterKey(t *testing.T) {
	masterKey, err := GenerateMasterKey()
	if err != nil {
		t.Fatalf("GenerateMasterKey failed: %v", err)
	}

	wk, err := WrapMasterKey(masterKey, "correct-horse-battery-staple", "repo-123", testKDFParams())
	if err != nil {
		t.Fatalf("WrapMasterKey failed: %v", err)
	}

	rawJSON, err := json.Marshal(wk)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}

	var decoded WrappedKey
	if err := json.Unmarshal(rawJSON, &decoded); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}

	unwrapped, err := UnwrapMasterKey(&decoded, "correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("UnwrapMasterKey failed: %v", err)
	}
	if !bytes.Equal(unwrapped, masterKey) {
		t.Fatalf("unwrapped key does not match master key")
	}

	// Wrong password must fail.
	if _, err := UnwrapMasterKey(&decoded, "wrong-password"); !errors.Is(err, ErrDecryptFailed) {
		t.Fatalf("expected ErrDecryptFailed on wrong password, got: %v", err)
	}

	// Tampered RepoID / AAD must fail.
	tamperedAAD := decoded
	tamperedAAD.RepoID = "repo-999"
	if _, err := UnwrapMasterKey(&tamperedAAD, "correct-horse-battery-staple"); !errors.Is(err, ErrDecryptFailed) {
		t.Fatalf("expected ErrDecryptFailed on modified repo_id, got: %v", err)
	}

	// Tampered ciphertext bit-flip must fail.
	tamperedCT := decoded
	tamperedCT.Ciphertext = append([]byte(nil), decoded.Ciphertext...)
	tamperedCT.Ciphertext[0] ^= 0x01
	if _, err := UnwrapMasterKey(&tamperedCT, "correct-horse-battery-staple"); !errors.Is(err, ErrDecryptFailed) {
		t.Fatalf("expected ErrDecryptFailed on bit flip, got: %v", err)
	}
}

func TestSealAndOpen(t *testing.T) {
	key, err := GenerateMasterKey()
	if err != nil {
		t.Fatalf("GenerateMasterKey failed: %v", err)
	}

	plaintext := []byte("hello droidshadow encrypted chunk")
	aad := []byte("chunk:abc123")

	sealed, err := Seal(key, plaintext, aad)
	if err != nil {
		t.Fatalf("Seal failed: %v", err)
	}

	got, err := Open(key, sealed, aad)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	if !bytes.Equal(got, plaintext) {
		t.Fatalf("plaintext mismatch: got %q", got)
	}

	if _, err := Open(key, sealed, []byte("chunk:other")); !errors.Is(err, ErrDecryptFailed) {
		t.Fatalf("expected ErrDecryptFailed with mismatched AAD, got: %v", err)
	}

	corrupted := append([]byte(nil), sealed...)
	corrupted[len(corrupted)-1] ^= 0x80
	if _, err := Open(key, corrupted, aad); !errors.Is(err, ErrDecryptFailed) {
		t.Fatalf("expected ErrDecryptFailed on corrupted tag, got: %v", err)
	}

	if _, err := Open(key, []byte("short"), aad); !errors.Is(err, ErrDecryptFailed) {
		t.Fatalf("expected ErrDecryptFailed on short payload, got: %v", err)
	}
}
