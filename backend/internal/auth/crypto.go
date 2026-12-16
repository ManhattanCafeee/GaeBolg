package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
)

const (
	nonceLen = 12 // AES-GCM standard nonce length
)

// DeriveKey derives a 32-byte AES-256 key from the given secret via SHA-256.
func DeriveKey(secret string) []byte {
	h := sha256.Sum256([]byte(secret))
	return h[:]
}

// EncryptString encrypts a plaintext string with AES-256-GCM.
// Output format: base64( nonce(12) || ciphertext ).
func EncryptString(plaintext string, key []byte) (string, error) {
	return encryptBytes([]byte(plaintext), key)
}

// DecryptString decodes and decrypts a base64 AES-256-GCM string back to plaintext.
func DecryptString(encrypted string, key []byte) (string, error) {
	b, err := decryptBytes(encrypted, key)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func encryptBytes(plaintext, key []byte) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}

	nonce := make([]byte, nonceLen)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}

	ciphertext := gcm.Seal(nil, nonce, plaintext, nil)
	combined := append(nonce, ciphertext...)

	return base64.RawStdEncoding.EncodeToString(combined), nil
}

func decryptBytes(encrypted string, key []byte) ([]byte, error) {
	combined, err := base64.RawStdEncoding.DecodeString(encrypted)
	if err != nil {
		return nil, err
	}

	if len(combined) < nonceLen {
		return nil, io.ErrUnexpectedEOF
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonce, ciphertext := combined[:nonceLen], combined[nonceLen:]
	return gcm.Open(nil, nonce, ciphertext, nil)
}

// EncryptClaims serializes claims to JSON and encrypts with AES-256-GCM.
// Output format: base64( nonce(12) || ciphertext ).
func EncryptClaims(claims *CustomClaims, key []byte) (string, error) {
	plaintext, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	return encryptBytes(plaintext, key)
}

// DecryptClaims decodes and decrypts the base64 payload back into CustomClaims.
func DecryptClaims(encrypted string, key []byte) (*CustomClaims, error) {
	plaintext, err := decryptBytes(encrypted, key)
	if err != nil {
		return nil, err
	}

	var claims CustomClaims
	if err := json.Unmarshal(plaintext, &claims); err != nil {
		return nil, err
	}

	return &claims, nil
}
