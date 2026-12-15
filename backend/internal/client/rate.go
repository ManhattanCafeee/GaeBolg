package client

import (
	"errors"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"
	"github.com/shopspring/decimal"
)

type Rate struct {
	Result string                     `json:"result"`
	Code   string                     `json:"base_code"`
	Rates  map[string]decimal.Decimal `json:"conversion_rates"`
}

func ExchangeRate(currency string) (*Rate, error) {
	data := Rate{Rates: make(map[string]decimal.Decimal)}
	_, err := client.R().
		SetResult(&data).
		Get(conf.App.RateSite + "/" + currency)
	if data.Result != "success" {
		return nil, errors.New("get exchange rate error")
	}
	return &data, err
}
