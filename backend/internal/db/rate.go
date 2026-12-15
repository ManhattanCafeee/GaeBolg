package db

import (
	"github.com/natholdallas/natools4go/orms"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// Rate represents an exchange rate.
type Rate struct {
	orms.IDModel[uint]
	BaseCode string          `gorm:"column:base_code;size:50;comment:Base currency code" json:"base_code"`
	Code     string          `gorm:"column:code;size:50;comment:Target currency code" json:"code"`
	Rate     decimal.Decimal `gorm:"column:rate;type:decimal(12,6);comment:Exchange rate" json:"rate" swaggertype:"string"`
}

func ListRateByBaseCode(tx *gorm.DB, baseCode string) []Rate {
	rates := []Rate{}
	tx.Model(&Rate{}).Where("base_code = ?", baseCode).Find(&rates)
	return rates
}
