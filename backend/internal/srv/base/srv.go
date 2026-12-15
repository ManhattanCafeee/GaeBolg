// Package base to setup base route
package base

import (
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/internal"

	"github.com/gofiber/fiber/v3"
)

func Setup(api fiber.Router) {
	api.Use(internal.FastLogger("BASE"))
	api.Group("/rate").
		Get("/:code", FindRate)
	api.Group("/webhook").
		All("/wechat", WechatWebhook)
}
