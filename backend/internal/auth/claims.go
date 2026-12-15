package auth

import "github.com/golang-jwt/jwt/v5"

// SecureClaims is the outer JWS payload — only carries encrypted data.
type SecureClaims struct {
	jwt.RegisteredClaims
	EncryptedData string `json:"ed"`
}

// CustomClaims is the decrypted inner payload.
type CustomClaims struct {
	UserType    string   `json:"ut"`
	UserID      string   `json:"uid"`
	Roles       []string `json:"rl"`
	StoreIDs    []uint   `json:"si,omitempty"`
	SupplierID  uint     `json:"sp,omitempty"`
	SysUserType string   `json:"ust,omitempty"`
}
