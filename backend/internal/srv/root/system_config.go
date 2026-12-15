package root

import (
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/internal"

	"github.com/gofiber/fiber/v3"
	"github.com/natholdallas/natools4go/fext"
)

type SystemConfigIn struct {
	Key   string `json:"key"   validate:"required,max=100"`
	Value string `json:"value" validate:"required,max=500"`
	Note  string `json:"note"  validate:"max=255"`
}

type SystemConfigOut struct {
	Key   string `json:"config_key" validate:"required"`
	Value string `json:"config_value" validate:"required"`
	Note  string `json:"note" validate:"required"`
}

func toSystemConfigOut(cfg db.SystemConfig) SystemConfigOut {
	return SystemConfigOut{Key: cfg.Key, Value: cfg.Value, Note: cfg.Note}
}

// @Summary		System Config List
// @Tags a-root-system-config
// @ID SystemConfig__list
// @Produce		json
// @Security		Bearer
// @Success		200	{array}	db.SystemConfig
// @Router /root/api/v1/system-config [get]
func ListSystemConfigs(c fiber.Ctx) error {
	cfgs, err := db.ListSystemConfigs(db.Tx)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Message: "Operation failed", System: err}
	}
	out := make([]SystemConfigOut, len(cfgs))
	for i, c := range cfgs {
		out[i] = toSystemConfigOut(c)
	}
	return c.JSON(out)
}

// @Summary		Set System Config
// @Tags a-root-system-config
// @ID SystemConfig__set
// @Accept			json
// @Produce		json
// @Param			data	body	SystemConfigIn	true	"Config info"
// @Security		Bearer
// @Success		200	{object}	map[string]string
// @Router /root/api/v1/system-config [put]
func SetSystemConfig(c fiber.Ctx) error {
	d, err := fext.BodyVarser[SystemConfigIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	if err := db.SetSystemConfig(db.Tx, d.Key, d.Value, d.Note); err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Operation failed", System: err}
	}
	return c.JSON(map[string]string{"message": "ok"})
}
