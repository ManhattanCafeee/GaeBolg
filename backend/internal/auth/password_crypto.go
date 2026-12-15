package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"log"

	"github.com/redis/go-redis/v9"
)

const redisKeyPasswordRSA = "crypto:password_rsa_private_key"

type PasswordCrypto struct {
	privateKey *rsa.PrivateKey
}

func NewPasswordCrypto(redisClient *redis.Client, privKeyPEM string) (*PasswordCrypto, error) {
	var key *rsa.PrivateKey
	var err error

	if privKeyPEM != "" {
		if key, err = parsePrivateKeyPEM(privKeyPEM); err != nil {
			return nil, err
		}
	} else if redisClient != nil {
		key, err = loadOrGenerateKeyFromRedis(redisClient)
		if err != nil {
			return nil, err
		}
	} else {
		key, err = rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			return nil, fmt.Errorf("failed to generate RSA key pair: %w", err)
		}
		log.Printf("[PasswordCrypto] auto-generated RSA key (no config + no Redis, not suitable for multi-instance)")
	}

	return &PasswordCrypto{privateKey: key}, nil
}

func parsePrivateKeyPEM(privKeyPEM string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(privKeyPEM))
	if block == nil {
		return nil, fmt.Errorf("failed to decode private key PEM")
	}
	keyInterface, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err == nil {
		key, ok := keyInterface.(*rsa.PrivateKey)
		if !ok {
			return nil, fmt.Errorf("private key is not RSA")
		}
		return key, nil
	}
	key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("failed to parse private key as PKCS8 or PKCS1: %w", err)
	}
	return key, nil
}

func marshalPrivateKeyPEM(key *rsa.PrivateKey) (string, error) {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", fmt.Errorf("failed to marshal private key: %w", err)
	}
	return string(pem.EncodeToMemory(&pem.Block{
		Type:  "PRIVATE KEY",
		Bytes: der,
	})), nil
}

func loadOrGenerateKeyFromRedis(redisClient *redis.Client) (*rsa.PrivateKey, error) {
	ctx := context.Background()

	existing, err := redisClient.Get(ctx, redisKeyPasswordRSA).Result()
	if err == nil && existing != "" {
		key, err := parsePrivateKeyPEM(existing)
		if err != nil {
			return nil, fmt.Errorf("failed to parse RSA key from Redis: %w", err)
		}
		log.Printf("[PasswordCrypto] loaded RSA key from Redis")
		return key, nil
	}

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, fmt.Errorf("failed to generate RSA key pair: %w", err)
	}

	pemStr, err := marshalPrivateKeyPEM(key)
	if err != nil {
		return nil, err
	}

	ok, err := redisClient.SetNX(ctx, redisKeyPasswordRSA, pemStr, 0).Result()
	if err != nil {
		return nil, fmt.Errorf("failed to store RSA key to Redis: %w", err)
	}
	if !ok {
		existing, err := redisClient.Get(ctx, redisKeyPasswordRSA).Result()
		if err != nil || existing == "" {
			return nil, fmt.Errorf("RSA key race: another instance set it but could not read it back")
		}
		key, err = parsePrivateKeyPEM(existing)
		if err != nil {
			return nil, fmt.Errorf("failed to parse RSA key from Redis after race: %w", err)
		}
		log.Printf("[PasswordCrypto] loaded RSA key from Redis (post-race)")
		return key, nil
	}

	log.Printf("[PasswordCrypto] generated new RSA key and stored in Redis")
	return key, nil
}

func (pc *PasswordCrypto) PublicKeyPEM() string {
	der, err := x509.MarshalPKIXPublicKey(&pc.privateKey.PublicKey)
	if err != nil {
		return ""
	}
	return string(pem.EncodeToMemory(&pem.Block{
		Type:  "PUBLIC KEY",
		Bytes: der,
	}))
}

func (pc *PasswordCrypto) DecryptPassword(encryptedBase64 string) (string, error) {
	ciphertext, err := base64.StdEncoding.DecodeString(encryptedBase64)
	if err != nil {
		return "", fmt.Errorf("invalid base64 encoding: %w", err)
	}

	plaintext, err := rsa.DecryptOAEP(sha256.New(), rand.Reader, pc.privateKey, ciphertext, nil)
	if err != nil {
		return "", fmt.Errorf("decryption failed: %w", err)
	}

	return string(plaintext), nil
}
