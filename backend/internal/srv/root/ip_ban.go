package root

import (
	"log"
	"strconv"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/internal"

	"github.com/gofiber/fiber/v3"
	"github.com/natholdallas/natools4go/fext"
	"github.com/natholdallas/natools4go/orms"
	"gorm.io/gorm"
)

type IpBanIn struct {
	IP        string     `json:"ip" validate:"required,ip"`
	Reason    string     `json:"reason" validate:"max=255"`
	ExpiresAt *time.Time `json:"expires_at"`
} // @name IpBanIn

type IpBanUnbanIn struct {
	IP string `json:"ip" validate:"required,ip"`
} // @name IpBanUnbanIn

type IpBanOut struct {
	ID            uint       `json:"id"`
	IP            string     `json:"ip"`
	Reason        string     `json:"reason"`
	ExpiresAt     *time.Time `json:"expires_at"`
	Status        string     `json:"status"`
	CreatedBy     uint       `json:"created_by"`
	CreatedByName string     `json:"created_by_name"`
	CreatedAt     time.Time  `json:"created_at"`
}

var ipBanService *internal.IpBanService

func InitIpBanService(s *internal.IpBanService) {
	ipBanService = s
}

func toIpBanOut(v db.IpBan, createdByName string) IpBanOut {
	return IpBanOut{
		ID:            v.ID,
		IP:            v.IP,
		Reason:        v.Reason,
		ExpiresAt:     v.ExpiresAt,
		Status:        v.Status,
		CreatedBy:     v.CreatedBy,
		CreatedByName: createdByName,
		CreatedAt:     v.CreatedAt,
	}
}

// ipBanOperatorNames batch-queries the usernames of ban operators (0 = system, not queried).
func ipBanOperatorNames(ids []uint) map[uint]string {
	names := make(map[uint]string, len(ids))
	if len(ids) == 0 {
		return names
	}
	var users []db.SysUser
	if err := db.Tx.Select("id", "username").Where("id IN ?", ids).Find(&users).Error; err != nil {
		log.Printf("[IpBan] query operator names failed: %v\n", err)
		return names
	}
	for _, u := range users {
		names[u.ID] = u.Username
	}
	return names
}

// @Summary		IP Ban List
// @Description	Paginated list of active IP bans
// @Tags			a-root-ipban
// @ID				IpBan__list
// @Produce		json
// @Param			page	query	int	false	"Page number"	default(1)
// @Param			size	query	int	false	"Page size"	default(20)
// @Security		Bearer
// @Success		200	{object}	orms.Page[IpBanOut]
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/ip-ban [get]
func ListIpBans(c fiber.Ctx) error {
	pgn, err := fext.QueryVarser[orms.Pagination](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "Invalid request data", System: err}
	}
	page, err := ipBanService.ListActive(pgn)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, System: err}
	}
	ids := make([]uint, 0, len(page.Content))
	for _, ban := range page.Content {
		if ban.CreatedBy > 0 {
			ids = append(ids, ban.CreatedBy)
		}
	}
	names := ipBanOperatorNames(ids)
	out := make([]IpBanOut, len(page.Content))
	for i, ban := range page.Content {
		out[i] = toIpBanOut(ban, names[ban.CreatedBy])
	}
	return c.JSON(orms.Page[IpBanOut]{
		Total:   page.Total,
		Page:    page.Page,
		Content: out,
	})
}

// @Summary		Ban IP
// @Description	Manually bans an IP (empty expires_at means permanent ban)
// @Tags			a-root-ipban
// @ID				IpBan__create
// @Accept			json
// @Produce		json
// @Param			data	body	IpBanIn	true	"Ban info"
// @Security		Bearer
// @Success		201	{object}	IpBanOut
// @Failure		400	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/ip-ban [post]
func BanIp(c fiber.Ctx) error {
	d, err := fext.BodyVarser[IpBanIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	if d.ExpiresAt != nil && d.ExpiresAt.Before(time.Now()) {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "Expiry time cannot be earlier than the current time"}
	}
	if d.IP == c.IP() {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "Cannot ban the current operator's IP"}
	}
	if _, err := ipBanService.FindActive(d.IP); err == nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.IpBanExists, Message: "This IP is already banned"}
	} else if err != gorm.ErrRecordNotFound {
		return &fext.Fail{Status: fiber.StatusInternalServerError, System: err}
	}

	claims := sjwt.Claims(c)
	operatorID, _ := strconv.Atoi(claims.UserID)

	if err := ipBanService.Block(c.Context(), d.IP, d.Reason, d.ExpiresAt, uint(operatorID)); err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.CreateFailed, Message: "Ban failed", System: err}
	}
	ban, err := ipBanService.FindActive(d.IP)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, System: err}
	}
	fext.Status(c, fiber.StatusCreated)
	return c.JSON(toIpBanOut(*ban, ipBanOperatorNames([]uint{ban.CreatedBy})[ban.CreatedBy]))
}

// @Summary		Unban IP
// @Description	Lifts the IP ban and clears its sign-in attempt counter
// @Tags			a-root-ipban
// @ID				IpBan__unban
// @Accept			json
// @Produce		json
// @Param			data	body	IpBanUnbanIn	true	"IP info"
// @Security		Bearer
// @Success		200	{object}	map[string]string
// @Failure		400	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/ip-ban/unban [post]
func UnbanIp(c fiber.Ctx) error {
	d, err := fext.BodyVarser[IpBanUnbanIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}

	claims := sjwt.Claims(c)
	operatorID, _ := strconv.Atoi(claims.UserID)

	if err := ipBanService.Unban(c.Context(), d.IP, uint(operatorID)); err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Unban failed", System: err}
	}
	return c.JSON(map[string]string{"message": "ok"})
}
