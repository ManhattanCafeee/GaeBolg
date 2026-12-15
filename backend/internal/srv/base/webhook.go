package base

import (
	"errors"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/client"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/internal"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/log"
	"github.com/natholdallas/natools4go/spew"
)

// WechatWebhook handles the WeChat callback
func WechatWebhook(c fiber.Ctx) error {
	stdReq, err := internal.FasthttpToHTTP(c.RequestCtx())
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).SendString(err.Error())
	}
	// verify signature
	d, err := client.WxVerify(stdReq)
	if err != nil {
		// WeChat Pay not initialized (config/key error) is a server fault: return 500;
		// only signature verification failure returns 400 (WeChat retries both kinds of failure)
		if errors.Is(err, client.ErrWechatInit) {
			log.Error("wechat pay not initialized: ", err)
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"message": "Failed", "code": "200"})
		}
		log.Warn("wechat verify signature failed: ", err)
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"message": "Failed", "code": "200"})
	}
	spew.Dump(d)

	return c.Status(fiber.StatusOK).JSON(fiber.Map{"message": "Success", "code": "200"})
}
