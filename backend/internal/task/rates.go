package task

import (
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/client"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"

	"github.com/gofiber/fiber/v3/log"
)

func Rate() {
	db.Tx.Exec("TRUNCATE TABLE rates")
	for _, baseCode := range conf.App.RateCurrencies {
		log.Infof("caching rates %s ...", baseCode)
		rates, err := client.ExchangeRate(baseCode)
		if err != nil {
			log.Info("caching rates failed: ", err)
			return
		}
		v := []db.Rate{}
		for code, rate := range rates.Rates {
			v = append(v, db.Rate{BaseCode: rates.Code, Code: code, Rate: rate})
		}
		db.Tx.Create(v)
	}
}
