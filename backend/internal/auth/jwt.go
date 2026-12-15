package auth

import (
	"errors"
	"time"

	jwtware "github.com/gofiber/contrib/v3/jwt"
	"github.com/gofiber/fiber/v3"
	"github.com/golang-jwt/jwt/v5"
	"github.com/natholdallas/natools4go/fext"
)

const ctxKeyClaims = "auth_claims"

// SecureJwt wraps a signing secret and its derived AES key.
type SecureJwt struct {
	SecretKey     string
	encKey        []byte
	DefaultExpiry time.Duration
}

// NewSecureJwt creates a SecureJwt with default 720h expiry (backward compat).
func NewSecureJwt(secretKey string) *SecureJwt {
	return &SecureJwt{
		SecretKey:     secretKey,
		encKey:        DeriveKey(secretKey),
		DefaultExpiry: 720 * time.Hour,
	}
}

// NewSecureJwtWithExpiry creates a SecureJwt with a configurable default expiry.
// If expiry <= 0, falls back to 1 hour.
func NewSecureJwtWithExpiry(secretKey string, expiry time.Duration) *SecureJwt {
	if expiry <= 0 {
		expiry = time.Hour
	}
	return &SecureJwt{
		SecretKey:     secretKey,
		encKey:        DeriveKey(secretKey),
		DefaultExpiry: expiry,
	}
}

// GenToken creates a signed JWS token with an encrypted CustomClaims payload.
// Uses endtime if provided, otherwise falls back to DefaultExpiry.
func (sj *SecureJwt) GenToken(claims *CustomClaims, endtime ...time.Duration) (string, error) {
	encrypted, err := EncryptClaims(claims, sj.encKey)
	if err != nil {
		return "", err
	}

	expiry := sj.DefaultExpiry
	if len(endtime) > 0 && endtime[0] > 0 {
		expiry = endtime[0]
	}

	sc := SecureClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        claims.UserID,
			ExpiresAt: &jwt.NumericDate{Time: time.Now().Add(expiry)},
		},
		EncryptedData: encrypted,
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, &sc)
	signed, err := token.SignedString([]byte(sj.SecretKey))
	if err != nil {
		return "", err
	}

	return signed, nil
}

// Middleware returns a Fiber handler that:
//  1. Verifies the JWS using the built-in jwtware.
//  2. Decrypts EncryptedData into CustomClaims.
//  3. Stores CustomClaims in c.Locals.
func (sj *SecureJwt) Middleware() fiber.Handler {
	return jwtware.New(jwtware.Config{
		SigningKey:   jwtware.SigningKey{Key: []byte(sj.SecretKey)},
		ErrorHandler: fext.JwtErrorHandler,
		Claims:       &SecureClaims{},
		SuccessHandler: func(c fiber.Ctx) error {
			token := jwtware.FromContext(c)
			if token == nil {
				return &fext.Fail{Status: fiber.StatusUnauthorized, Code: "err.unauthorized"}
			}

			sc, ok := token.Claims.(*SecureClaims)
			if !ok || sc.EncryptedData == "" {
				return &fext.Fail{Status: fiber.StatusUnauthorized, Code: "err.unauthorized"}
			}

			claims, err := DecryptClaims(sc.EncryptedData, sj.encKey)
			if err != nil {
				return &fext.Fail{Status: fiber.StatusUnauthorized, Code: "err.token.expired"}
			}

			c.Locals(ctxKeyClaims, claims)
			return c.Next()
		},
	})
}

// Claims extracts the decrypted CustomClaims from the Fiber context.
// Returns nil if not present.
func (sj *SecureJwt) Claims(c fiber.Ctx) *CustomClaims {
	v, ok := c.Locals(ctxKeyClaims).(*CustomClaims)
	if !ok {
		return nil
	}
	return v
}

var _ error = &fext.Fail{}

// IsAuth checks whether the given error is an authentication error.
// This is a helper for handlers that need to distinguish auth vs other errors.
func IsAuth(err error) bool {
	var fe *fext.Fail
	if errors.As(err, &fe) {
		return fe.Status == fiber.StatusUnauthorized
	}
	return false
}
