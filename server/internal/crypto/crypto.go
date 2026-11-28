// Package crypto provides Argon2id key wrapping and AES-256-GCM authenticated encryption.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"io"

	"golang.org/x/crypto/argon2"
)

const (
	// MasterKeySize is the 256-bit symmetric key size used for AES-256-GCM.
	MasterKeySize = 32
	// NonceSize is the standard 96-bit GCM nonce size.
	NonceSize = 12
	// TagSize is the 128-bit GCM authentication tag size.
	TagSize = 16

	kdfAlgorithmArgon2id = "argon2id"
	cipherAES256GCM      = "aes-256-gcm"
)

var (
	// ErrInvalidKey is returned when key material has an unexpected size or unsupported parameters.
	ErrInvalidKey = errors.New("crypto: invalid key or parameters")
	// ErrDecryptFailed is returned when authentication or decryption fails.
	ErrDecryptFailed = errors.New("crypto: decryption failed")
)

// KDFParams stores Argon2id key derivation parameters.
type KDFParams struct {
	Algorithm string `json:"algorithm"`
	Salt      []byte `json:"salt"`
	Time      uint32 `json:"time"`
	MemoryKiB uint32 `json:"memory_kib"`
	Threads   uint8  `json:"threads"`
	KeyLen    uint32 `json:"key_len"`
}

// WrappedKey stores the password-encrypted repository master key.
type WrappedKey struct {
	Version    int       `json:"version"`
	RepoID     string    `json:"repo_id"`
	KDF        KDFParams `json:"kdf"`
	Cipher     string    `json:"cipher"`
	Nonce      []byte    `json:"nonce"`
	Ciphertext []byte    `json:"ciphertext"`
}

// DefaultKDFParams returns secure Argon2id defaults with a fresh 16-byte random salt.
func DefaultKDFParams() (KDFParams, error) {
	salt := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return KDFParams{}, fmt.Errorf("crypto: generate salt: %w", err)
	}
	return KDFParams{
		Algorithm: kdfAlgorithmArgon2id,
		Salt:      salt,
		Time:      3,
		MemoryKiB: 64 * 1024,
		Threads:   4,
		KeyLen:    MasterKeySize,
	}, nil
}

// GenerateMasterKey generates a random 32-byte repository master key.
func GenerateMasterKey() ([]byte, error) {
	key := make([]byte, MasterKeySize)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, fmt.Errorf("crypto: generate master key: %w", err)
	}
	return key, nil
}

// WrapMasterKey encrypts masterKey using a key derived from password and params.
func WrapMasterKey(masterKey []byte, password, repoID string, params KDFParams) (*WrappedKey, error) {
	if len(masterKey) != MasterKeySize {
		return nil, ErrInvalidKey
	}
	if repoID == "" {
		return nil, fmt.Errorf("%w: empty repo_id", ErrInvalidKey)
	}
	if err := validateKDFParams(params); err != nil {
		return nil, err
	}

	kek := argon2.IDKey([]byte(password), params.Salt, params.Time, params.MemoryKiB, params.Threads, params.KeyLen)
	sealed, err := Seal(kek, masterKey, keyWrapAAD(repoID))
	if err != nil {
		return nil, err
	}

	return &WrappedKey{
		Version:    1,
		RepoID:     repoID,
		KDF:        params,
		Cipher:     cipherAES256GCM,
		Nonce:      sealed[:NonceSize],
		Ciphertext: sealed[NonceSize:],
	}, nil
}

// UnwrapMasterKey derives the KEK from password and decrypts the repository master key.
func UnwrapMasterKey(wk *WrappedKey, password string) ([]byte, error) {
	if wk == nil {
		return nil, ErrInvalidKey
	}
	if wk.Version != 1 || wk.Cipher != cipherAES256GCM || wk.RepoID == "" {
		return nil, ErrInvalidKey
	}
	if len(wk.Nonce) != NonceSize || len(wk.Ciphertext) < TagSize {
		return nil, ErrInvalidKey
	}
	if err := validateKDFParams(wk.KDF); err != nil {
		return nil, err
	}

	kek := argon2.IDKey([]byte(password), wk.KDF.Salt, wk.KDF.Time, wk.KDF.MemoryKiB, wk.KDF.Threads, wk.KDF.KeyLen)
	sealed := make([]byte, len(wk.Nonce)+len(wk.Ciphertext))
	copy(sealed, wk.Nonce)
	copy(sealed[len(wk.Nonce):], wk.Ciphertext)

	masterKey, err := Open(kek, sealed, keyWrapAAD(wk.RepoID))
	if err != nil {
		// Backward-compatible fallback for vaults created before the DriodShadow -> DroidShadow rename.
		masterKey, err = Open(kek, sealed, legacyKeyWrapAAD(wk.RepoID))
		if err != nil {
			return nil, err
		}
	}
	if len(masterKey) != MasterKeySize {
		return nil, ErrInvalidKey
	}
	return masterKey, nil
}

// Seal encrypts plaintext with AES-256-GCM and binds aad, returning nonce || ciphertext || tag.
func Seal(key, plaintext, aad []byte) ([]byte, error) {
	if len(key) != MasterKeySize {
		return nil, ErrInvalidKey
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("crypto: new cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("crypto: new gcm: %w", err)
	}

	nonce := make([]byte, NonceSize, NonceSize+len(plaintext)+TagSize)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("crypto: generate nonce: %w", err)
	}
	return gcm.Seal(nonce, nonce, plaintext, aad), nil
}

// Open authenticates and decrypts nonce || ciphertext || tag produced by Seal.
func Open(key, sealed, aad []byte) ([]byte, error) {
	if len(key) != MasterKeySize {
		return nil, ErrInvalidKey
	}
	if len(sealed) < NonceSize+TagSize {
		return nil, ErrDecryptFailed
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("crypto: new cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("crypto: new gcm: %w", err)
	}

	plaintext, err := gcm.Open(nil, sealed[:NonceSize], sealed[NonceSize:], aad)
	if err != nil {
		return nil, ErrDecryptFailed
	}
	return plaintext, nil
}

func validateKDFParams(p KDFParams) error {
	if p.Algorithm != kdfAlgorithmArgon2id {
		return fmt.Errorf("%w: unsupported algorithm %q", ErrInvalidKey, p.Algorithm)
	}
	if len(p.Salt) < 8 || p.Time < 1 || p.MemoryKiB < 1024 || p.Threads < 1 || p.KeyLen != MasterKeySize {
		return fmt.Errorf("%w: invalid argon2id parameters", ErrInvalidKey)
	}
	return nil
}

func keyWrapAAD(repoID string) []byte {
	return []byte("droidshadow-key-v1:" + repoID)
}

func legacyKeyWrapAAD(repoID string) []byte {
	return []byte("driodshadow-key-v1:" + repoID)
}
