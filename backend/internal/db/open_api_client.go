package db

import (
	"github.com/natholdallas/natools4go/orms"
	"gorm.io/gorm"
)

type OpenAPIClientStatus string

const (
	OpenAPIClientStatusActive   OpenAPIClientStatus = "active"
	OpenAPIClientStatusDisabled OpenAPIClientStatus = "disabled"

	OpenScopeRevenueRead = "revenue.read"
	OpenScopeSyncOrders  = "sync.orders"
	OpenScopeSyncRefunds = "sync.refunds"
)

// AllOpenScopes enumerates all supported M2M Open API scopes.
var AllOpenScopes = []string{
	OpenScopeRevenueRead,
	OpenScopeSyncOrders,
	OpenScopeSyncRefunds,
}

// IsValidOpenScope reports whether scope is a supported M2M Open API scope.
func IsValidOpenScope(scope string) bool {
	switch scope {
	case OpenScopeRevenueRead, OpenScopeSyncOrders, OpenScopeSyncRefunds:
		return true
	default:
		return false
	}
}

// OpenAPIClient stores M2M credentials and authorization scopes for downstream consumers.
type OpenAPIClient struct {
	orms.Model[uint]
	Name            string              `gorm:"column:name;size:100;not null;comment:Client display name" json:"name"`
	AppKey          string              `gorm:"column:app_key;size:64;not null;uniqueIndex:uk_open_api_app_key;comment:Unique M2M app key" json:"app_key"`
	AppSecretEnc    string              `gorm:"column:app_secret_enc;type:text;not null;comment:Encrypted HMAC signing secret" json:"-"`
	AllowedChannels JSONRaw             `gorm:"column:allowed_channels;type:json;comment:Allowed channel list JSON array" json:"allowed_channels" swaggertype:"array,string"`
	AllowedScopes   JSONRaw             `gorm:"column:allowed_scopes;type:json;comment:Allowed API scope list JSON array" json:"allowed_scopes" swaggertype:"array,string"`
	RateLimitRPM    int                 `gorm:"column:rate_limit_rpm;not null;default:120;comment:Rate limit requests per minute" json:"rate_limit_rpm"`
	IPWhitelist     JSONRaw             `gorm:"column:ip_whitelist;type:json;comment:Optional allowed IP CIDR JSON array" json:"ip_whitelist" swaggertype:"array,string"`
	Status          OpenAPIClientStatus `gorm:"column:status;size:20;not null;default:active;comment:Client status" json:"status"`
	Remark          string              `gorm:"column:remark;size:255;comment:Operator notes" json:"remark"`
}

func (OpenAPIClient) TableName() string {
	return "open_api_clients"
}

func GetOpenAPIClientByAppKey(tx *gorm.DB, appKey string) (OpenAPIClient, error) {
	var c OpenAPIClient
	err := tx.Where("app_key = ?", appKey).First(&c).Error
	return c, err
}

func GetOpenAPIClient(tx *gorm.DB, id uint) (OpenAPIClient, error) {
	var c OpenAPIClient
	err := tx.Where("id = ?", id).First(&c).Error
	return c, err
}

func ListOpenAPIClients(tx *gorm.DB) ([]OpenAPIClient, error) {
	var list []OpenAPIClient
	err := tx.Order("id desc").Find(&list).Error
	return list, err
}
