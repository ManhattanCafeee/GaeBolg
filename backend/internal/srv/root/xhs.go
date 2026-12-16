package root

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/client/xhs"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/internal"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/task"

	"github.com/gofiber/fiber/v3"
	"github.com/natholdallas/natools4go/fext"
)

type XHSAuthURLOut struct {
	AuthURL     string `json:"auth_url"`
	State       string `json:"state"`
	AppID       string `json:"app_id"`
	RedirectURI string `json:"redirect_uri"`
}

type XHSOAuthExchangeIn struct {
	Code string `json:"code" validate:"required,min=1,max=512"`
}

type XHSShopOut struct {
	ID                    uint                `json:"id"`
	Channel               string              `json:"channel"`
	SellerID              string              `json:"seller_id"`
	SellerName            string              `json:"seller_name"`
	AppID                 string              `json:"app_id"`
	AccessTokenExpiresAt  time.Time           `json:"access_token_expires_at"`
	RefreshTokenExpiresAt time.Time           `json:"refresh_token_expires_at"`
	Status                db.ChannelAppStatus `json:"status"`
	LastRefreshAt         *time.Time          `json:"last_refresh_at,omitempty"`
	LastError             string              `json:"last_error,omitempty"`
	CreatedAt             time.Time           `json:"created_at"`
	UpdatedAt             time.Time           `json:"updated_at"`
}

func toXHSShopOut(a db.ChannelApp) XHSShopOut {
	return XHSShopOut{
		ID:                    a.ID,
		Channel:               a.Channel,
		SellerID:              a.SellerID,
		SellerName:            a.SellerName,
		AppID:                 a.AppID,
		AccessTokenExpiresAt:  a.AccessTokenExpiresAt,
		RefreshTokenExpiresAt: a.RefreshTokenExpiresAt,
		Status:                a.Status,
		LastRefreshAt:         a.LastRefreshAt,
		LastError:             a.LastError,
		CreatedAt:             a.CreatedAt,
		UpdatedAt:             a.UpdatedAt,
	}
}

func toXHSShopOutFromToken(rec *xhs.TokenRecord) XHSShopOut {
	if rec == nil {
		return XHSShopOut{}
	}
	return XHSShopOut{
		Channel:               db.ChannelXHS,
		SellerID:              rec.SellerID,
		SellerName:            rec.SellerName,
		AppID:                 rec.AppID,
		AccessTokenExpiresAt:  rec.AccessTokenExpiresAt,
		RefreshTokenExpiresAt: rec.RefreshTokenExpiresAt,
		Status:                db.ChannelAppStatus(rec.Status),
		LastRefreshAt:         rec.LastRefreshAt,
	}
}

func randomHexToken(numBytes int) string {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return hex.EncodeToString([]byte(time.Now().Format(time.RFC3339Nano)))
	}
	return hex.EncodeToString(b)
}

// @Summary		Build Xiaohongshu OAuth2 Authorization URL
// @Description	Generates the merchant OAuth2 authorization URL for Xiaohongshu self-developed apps.
// @Tags			a-root-xhs
// @ID				XHS__authUrl
// @Produce		json
// @Param			state	query	string	false	"Optional CSRF state parameter (auto-generated if omitted)"
// @Security		Bearer
// @Success		200	{object}	XHSAuthURLOut
// @Failure		400	{object}	fext.Fail
// @Failure		503	{object}	fext.Fail
// @Router			/root/api/v1/xhs/auth-url [get]
func GetXHSAuthURL(c fiber.Ctx) error {
	if !conf.App.XHSEnabled {
		return &fext.Fail{
			Status:  fiber.StatusServiceUnavailable,
			Code:    internal.XHSDisabled,
			Message: "Xiaohongshu integration is disabled (set xhs.enabled=true in conf.toml)",
		}
	}
	state := strings.TrimSpace(c.Query("state"))
	if state == "" {
		state = randomHexToken(16)
	}
	authURL, err := xhs.BuildAuthURL(conf.App.XHSGateway, conf.App.XHSAppID, conf.App.XHSRedirectURI, state)
	if err != nil {
		return &fext.Fail{
			Status:  fiber.StatusBadRequest,
			Code:    internal.InvalidData,
			Message: err.Error(),
		}
	}
	return c.JSON(XHSAuthURLOut{
		AuthURL:     authURL,
		State:       state,
		AppID:       conf.App.XHSAppID,
		RedirectURI: conf.App.XHSRedirectURI,
	})
}

// @Summary		Exchange Xiaohongshu OAuth2 Code
// @Description	Exchanges a merchant OAuth2 callback code for access/refresh tokens and persists them encrypted in channel_apps.
// @Tags			a-root-xhs
// @ID				XHS__oauthExchange
// @Accept			json
// @Produce		json
// @Param			data	body	XHSOAuthExchangeIn	true	"OAuth callback code"
// @Security		Bearer
// @Success		200	{object}	XHSShopOut
// @Failure		400	{object}	fext.Fail
// @Failure		502	{object}	fext.Fail
// @Failure		503	{object}	fext.Fail
// @Router			/root/api/v1/xhs/oauth/exchange [post]
func ExchangeXHSOAuth(c fiber.Ctx) error {
	if !conf.App.XHSEnabled {
		return &fext.Fail{
			Status:  fiber.StatusServiceUnavailable,
			Code:    internal.XHSDisabled,
			Message: "Xiaohongshu integration is disabled",
		}
	}
	d, err := fext.BodyVarser[XHSOAuthExchangeIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	code := strings.TrimSpace(d.Code)
	if code == "" {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "code must not be blank"}
	}
	rec, err := task.XHSExchangeAuthCode(code)
	if err != nil {
		return &fext.Fail{
			Status:  fiber.StatusBadGateway,
			Code:    internal.XHSOAuthFailed,
			Message: "Failed to exchange Xiaohongshu OAuth code",
			System:  err,
		}
	}
	if app, gerr := db.GetChannelAppBySeller(db.Tx, db.ChannelXHS, rec.SellerID); gerr == nil {
		return c.JSON(toXHSShopOut(app))
	}
	return c.JSON(toXHSShopOutFromToken(rec))
}

// @Summary		Force Refresh Xiaohongshu Shop Token
// @Description	Manually refreshes the OAuth2 token for the specified sellerId under a distributed lock.
// @Tags			a-root-xhs
// @ID				XHS__oauthRefresh
// @Produce		json
// @Param			sellerId	path	string	true	"Xiaohongshu Seller ID"
// @Security		Bearer
// @Success		200	{object}	XHSShopOut
// @Failure		400	{object}	fext.Fail
// @Failure		404	{object}	fext.Fail
// @Failure		409	{object}	fext.Fail
// @Failure		502	{object}	fext.Fail
// @Failure		503	{object}	fext.Fail
// @Router			/root/api/v1/xhs/oauth/refresh/{sellerId} [post]
func RefreshXHSOAuth(c fiber.Ctx) error {
	if !conf.App.XHSEnabled {
		return &fext.Fail{
			Status:  fiber.StatusServiceUnavailable,
			Code:    internal.XHSDisabled,
			Message: "Xiaohongshu integration is disabled",
		}
	}
	sellerID := strings.TrimSpace(c.Params("sellerId"))
	if sellerID == "" {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "sellerId is required"}
	}
	rec, err := task.XHSForceRefreshToken(sellerID)
	if err != nil {
		switch {
		case errors.Is(err, xhs.ErrTokenNotFound):
			return &fext.Fail{Status: fiber.StatusNotFound, Code: internal.RecordNotFound, Message: "Xiaohongshu shop not found"}
		case errors.Is(err, xhs.ErrRefreshTokenExpired):
			return &fext.Fail{Status: fiber.StatusConflict, Code: internal.XHSTokenExpired, Message: "Refresh token expired; re-authorization required", System: err}
		case errors.Is(err, xhs.ErrTokenRefreshContend):
			return &fext.Fail{Status: fiber.StatusConflict, Code: internal.XHSSyncLocked, Message: "Token refresh is already in progress", System: err}
		default:
			return &fext.Fail{Status: fiber.StatusBadGateway, Code: internal.XHSOAuthFailed, Message: "Failed to refresh Xiaohongshu token", System: err}
		}
	}
	if app, gerr := db.GetChannelAppBySeller(db.Tx, db.ChannelXHS, rec.SellerID); gerr == nil {
		return c.JSON(toXHSShopOut(app))
	}
	return c.JSON(toXHSShopOutFromToken(rec))
}

// @Summary		List Authorized Xiaohongshu Shops
// @Description	Lists channel OAuth2 shop credentials and expiry/status metadata (tokens are never returned).
// @Tags			a-root-xhs
// @ID				XHS__listShops
// @Produce		json
// @Param			channel	query	string	false	"Channel filter (defaults to xhs; pass 'all' for all channels)"	default(xhs)
// @Security		Bearer
// @Success		200	{array}		XHSShopOut
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/xhs/shops [get]
func ListXHSShops(c fiber.Ctx) error {
	ch := strings.TrimSpace(c.Query("channel", db.ChannelXHS))
	if strings.EqualFold(ch, "all") {
		ch = ""
	}
	apps, err := db.ListChannelApps(db.Tx, ch)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Failed to list channel apps", System: err}
	}
	out := make([]XHSShopOut, len(apps))
	for i, a := range apps {
		out[i] = toXHSShopOut(a)
	}
	return c.JSON(out)
}
