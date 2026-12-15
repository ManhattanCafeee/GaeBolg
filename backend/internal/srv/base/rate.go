package base

import (
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"

	"github.com/gofiber/fiber/v3"
)

func FindRate(c fiber.Ctx) error {
	v := map[string]any{}
	rates := db.ListRateByBaseCode(db.Tx, c.Params("code"))
	for _, i := range rates {
		v[i.Code] = i.Rate
	}
	return c.JSON(v)
}
