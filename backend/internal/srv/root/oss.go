package root

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/client"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/internal"

	"github.com/gofiber/fiber/v3"
	"github.com/natholdallas/natools4go/fext"
)

// TicketIn requests an upload ticket (filename, type, and module directory)
type TicketIn struct {
	Filename string `json:"filename" validate:"required,max=255"`
	Type     string `json:"type"     validate:"required,oneof=img vid"`
	Module   string `json:"module"   validate:"required,oneof=spu allocation avatar media"`
} // @name TicketIn

// TicketOut is a presigned PUT ticket (the client PUTs directly to Url; Content-Type must
// match content_type, then call Oss__confirm to register after success)
type TicketOut struct {
	Url         string `json:"url"          validate:"required"`
	Key         string `json:"key"          validate:"required"`
	ContentType string `json:"content_type" validate:"required"`
	Expire      int    `json:"expire"       validate:"required"`
} // @name TicketOut

// ConfirmIn registers a media record after a successful direct upload
type ConfirmIn struct {
	Key          string `json:"key"           validate:"required,max=500"`
	OriginalName string `json:"original_name" validate:"required,max=255"`
} // @name ConfirmIn

// ConfirmOut mirrors the legacy upload API's Media DTO (filename+preview) so the frontend
// is unaffected; Key is used uniformly by the storage layer (key-first)
type ConfirmOut struct {
	Filename string `json:"filename" validate:"required"`
	Preview  string `json:"preview"  validate:"required"`
	Key      string `json:"key"      validate:"required"`
} // @name ConfirmOut

func claimsUID(c fiber.Ctx) (uint, bool) {
	claims := sjwt.Claims(c)
	if claims == nil {
		return 0, false
	}
	uid, err := strconv.ParseUint(claims.UserID, 10, 64)
	if err != nil {
		return 0, false
	}
	return uint(uid), true
}

// @Summary		Request Upload Ticket
// @Description	Gets an OSS presigned direct-upload ticket (server-signed PUT URL); the client PUTs directly, then calls Oss__confirm to register
// @Tags			a-root-oss
// @ID				Oss__ticket
// @Accept			json
// @Produce		json
// @Param			data	body	TicketIn	true	"Filename and type"
// @Security		Bearer
// @Success		200	{object}	TicketOut
// @Failure		400	{object}	fext.Fail
// @Router			/root/api/v1/oss/ticket [post]
func TicketOss(c fiber.Ctx) error {
	d, err := fext.BodyVarser[TicketIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	uid, ok := claimsUID(c)
	if !ok {
		return &fext.Fail{Status: fiber.StatusUnauthorized, Code: internal.Unauthorized, Message: "Invalid credentials"}
	}
	if !conf.App.OSSEnabled {
		return &fext.Fail{Code: internal.NotImplement, Message: "OSS is not enabled"}
	}
	tk, err := client.Ticket(uid, d.Filename, d.Type, d.Module)
	if err != nil {
		if errors.Is(err, client.ErrBadSuffix) {
			code := internal.InvalidImgSuffixes
			if d.Type == "vid" {
				code = internal.InvalidVidSuffixes
			}
			return &fext.Fail{Code: code}
		}
		if errors.Is(err, client.ErrBadModule) {
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "Invalid module"}
		}
		return &fext.Fail{Code: internal.OSSFailed, Message: "Failed to get upload ticket", System: err}
	}
	return c.JSON(tk)
}

// @Summary		Confirm Upload
// @Description	Registers a media record after a successful client direct upload to OSS; the server validates key ownership and object existence (HeadObject for authoritative size/type)
// @Tags			a-root-oss
// @ID				Oss__confirm
// @Accept			json
// @Produce		json
// @Param			data	body	ConfirmIn	true	"Object key and original filename"
// @Security		Bearer
// @Success		200	{object}	ConfirmOut
// @Failure		400	{object}	fext.Fail
// @Router			/root/api/v1/oss/confirm [post]
func ConfirmMedia(c fiber.Ctx) error {
	d, err := fext.BodyVarser[ConfirmIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	uid, ok := claimsUID(c)
	if !ok {
		return &fext.Fail{Status: fiber.StatusUnauthorized, Code: internal.Unauthorized, Message: "Invalid credentials"}
	}
	if !conf.App.OSSEnabled {
		return &fext.Fail{Code: internal.NotImplement, Message: "OSS is not enabled"}
	}

	// key layout: <prefix>/<module>/<yyyyMM>/<uid>/<filename>; only objects under the caller's own directory may be registered
	parts := strings.Split(d.Key, "/")
	if len(parts) != 5 || parts[0] != conf.App.OSSPrefix || !slices.Contains(client.ModuleWhitelist, parts[1]) ||
		parts[3] != strconv.FormatUint(uint64(uid), 10) || parts[4] == "" || strings.Contains(d.Key, "..") {
		return &fext.Fail{Code: internal.ViolationOperation, Message: "Invalid file key"}
	}

	// Idempotent: object_key is the idempotency key; retried/concurrent confirms return the existing record (skipping Head and size validation)
	var exist db.Media
	if err := db.Tx.Where("object_key = ?", d.Key).First(&exist).Error; err == nil {
		return c.JSON(ConfirmOut{Filename: exist.Filename, Preview: client.SignURL(exist.Key), Key: exist.Key})
	}

	size, contentType, err := client.OSSHead(d.Key)
	if err != nil {
		return &fext.Fail{Code: internal.OSSFailed, Message: "Failed to verify file", System: err}
	}
	if size > int64(conf.App.OSSMaxSize) {
		// Presigned PUT has no size limit, so the authoritative size is enforced before registering
		return &fext.Fail{Code: internal.MediaTooLarge, Message: "File size exceeds the limit"}
	}
	m := db.Media{
		Filename:     parts[4],
		Key:          d.Key,
		OriginalName: d.OriginalName,
		FileSize:     size,
		MimeType:     contentType,
	}
	if err := db.Tx.Create(&m).Error; err != nil {
		// Concurrent duplicate confirms hit the filename unique index → re-query and return the existing record
		var again db.Media
		if err2 := db.Tx.Where("object_key = ?", d.Key).First(&again).Error; err2 == nil {
			return c.JSON(ConfirmOut{Filename: again.Filename, Preview: client.SignURL(again.Key), Key: again.Key})
		}
		return &fext.Fail{Code: internal.CreateFailed, Message: "Failed to create media record", System: err}
	}
	return c.JSON(ConfirmOut{Filename: m.Filename, Preview: client.SignURL(m.Key), Key: m.Key})
}
