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

// EncryptClaims serializes claims to JSON and encrypts with AES-256-GCM.
// Output format: base64( nonce(12) || ciphertext ).
func EncryptClaims(claims *CustomClaims, key []byte) (string, error) {
	plaintext, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}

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

// DecryptClaims decodes and decrypts the base64 payload back into CustomClaims.
func DecryptClaims(encrypted string, key []byte) (*CustomClaims, error) {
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
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, err
	}

	var claims CustomClaims
	if err := json.Unmarshal(plaintext, &claims); err != nil {
		return nil, err
	}

	return &claims, nil
}
