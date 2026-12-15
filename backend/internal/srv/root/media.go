package root

import (
	"slices"
	"strconv"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/client"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/internal"

	"github.com/gofiber/fiber/v3"
	"github.com/natholdallas/natools4go/fext"
	"github.com/natholdallas/natools4go/orms"
	"gorm.io/gorm"
)

// @Summary		Media List
// @Description	Paginated query of media files
// @Tags			a-root-media
// @ID				Media__list
// @Produce		json
// @Param			page		query	int		false	"Page number"		default(1)
// @Param			size		query	int		false	"Page size"	default(20)
// @Param			keyword		query	string	false	"Search keyword"
// @Param			module		query	string	false	"Module filter (spu/allocation/avatar/media, empty = all)"
// @Security		Bearer
// @Success		200	{object}	orms.Page[db.Media]
// @Router			/root/api/v1/media [get]
func ListMedia(c fiber.Ctx) error {
	page, _ := strconv.Atoi(c.Query("page", "1"))
	size, _ := strconv.Atoi(c.Query("size", "20"))
	keyword := c.Query("keyword")
	module := c.Query("module")
	if module != "" && !slices.Contains(client.ModuleWhitelist, module) {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "Invalid module"}
	}
	result, err := db.ListMedia(db.Tx, orms.Pagination{Page: page, Size: size}, keyword, module)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Message: "Operation failed", System: err}
	}
	for i := range result.Content {
		if result.Content[i].Key != "" {
			result.Content[i].Preview = client.SignURL(result.Content[i].Key)
			result.Content[i].Module = client.ModuleFromKey(result.Content[i].Key)
		} else {
			result.Content[i].Preview = "/media/" + result.Content[i].Filename // legacy local file
		}
	}
	return c.JSON(result)
}

// @Summary		Delete Media
// @Description	Deletes a media file (also deletes the physical file)
// @Tags			a-root-media
// @ID				Media__remove
// @Produce		json
// @Param			id	path	int	true	"Media ID"
// @Security		Bearer
// @Success		200	{object}	map[string]string
// @Router			/root/api/v1/media/{id} [delete]
func DeleteMedia(c fiber.Ctx) error {
	var m db.Media
	if err := db.Tx.First(&m, c.Params("id")).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return &fext.Fail{Status: fiber.StatusNotFound, Code: internal.RecordNotFound, Message: "Record not found"}
		}
		return &fext.Fail{Status: fiber.StatusInternalServerError, Message: "Operation failed", System: err}
	}
	if m.Key != "" {
		if err := client.OSSDelete(m.Key); err != nil {
			return &fext.Fail{Code: internal.OSSFailed, Message: "Failed to delete OSS file", System: err}
		}
	}
	if err := db.Tx.Delete(&m).Error; err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.RemoveFailed, Message: "Delete failed", System: err}
	}
	return c.JSON(map[string]string{"message": "ok"})
}
