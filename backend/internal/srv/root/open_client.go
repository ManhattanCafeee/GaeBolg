package root

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/auth"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/internal"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/open"

	"github.com/gofiber/fiber/v3"
	"github.com/natholdallas/natools4go/fext"
	"github.com/natholdallas/natools4go/orms"
	"gorm.io/gorm"
)

type OpenAPIClientIn struct {
	Name            string   `json:"name"             validate:"required,min=1,max=100"`
	AllowedChannels []string `json:"allowed_channels" validate:"omitempty,dive,min=1,max=32"`
	AllowedScopes   []string `json:"allowed_scopes"   validate:"required,min=1,dive,min=1,max=64"`
	RateLimitRPM    int      `json:"rate_limit_rpm"   validate:"gte=0,lte=100000"`
	IPWhitelist     []string `json:"ip_whitelist"     validate:"omitempty,dive,min=1,max=64"`
	Status          string   `json:"status"           validate:"omitempty,oneof=active disabled"`
	Remark          string   `json:"remark"           validate:"max=255"`
}

type OpenAPIClientOut struct {
	ID              uint                   `json:"id"`
	Name            string                 `json:"name"`
	AppKey          string                 `json:"app_key"`
	AllowedChannels []string               `json:"allowed_channels"`
	AllowedScopes   []string               `json:"allowed_scopes"`
	RateLimitRPM    int                    `json:"rate_limit_rpm"`
	IPWhitelist     []string               `json:"ip_whitelist"`
	Status          db.OpenAPIClientStatus `json:"status"`
	Remark          string                 `json:"remark"`
	CreatedAt       time.Time              `json:"created_at"`
	UpdatedAt       time.Time              `json:"updated_at"`
}

// OpenAPIClientSecretOut returns the plaintext app_secret ONCE on client creation or secret rotation.
type OpenAPIClientSecretOut struct {
	OpenAPIClientOut
	AppSecret string `json:"app_secret"`
}

func toOpenAPIClientOut(c db.OpenAPIClient) OpenAPIClientOut {
	return OpenAPIClientOut{
		ID:              c.ID,
		Name:            c.Name,
		AppKey:          c.AppKey,
		AllowedChannels: decodeStringArray(c.AllowedChannels),
		AllowedScopes:   decodeStringArray(c.AllowedScopes),
		RateLimitRPM:    c.RateLimitRPM,
		IPWhitelist:     decodeStringArray(c.IPWhitelist),
		Status:          c.Status,
		Remark:          c.Remark,
		CreatedAt:       c.CreatedAt,
		UpdatedAt:       c.UpdatedAt,
	}
}

func decodeStringArray(raw db.JSONRaw) []string {
	if len(raw) == 0 {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

func encodeStringArray(items []string) db.JSONRaw {
	if items == nil {
		items = []string{}
	}
	b, _ := json.Marshal(items)
	return db.JSONRaw(b)
}

func cleanDistinctStrings(items []string) []string {
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, s := range items {
		v := strings.TrimSpace(s)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

func validateOpenAPIClientIn(d *OpenAPIClientIn) ([]string, []string, []string, int, db.OpenAPIClientStatus, error) {
	if strings.TrimSpace(d.Name) == "" {
		return nil, nil, nil, 0, "", fmt.Errorf("name must not be blank")
	}
	channels := cleanDistinctStrings(d.AllowedChannels)
	if len(channels) == 0 {
		channels = []string{db.ChannelXHS}
	}
	scopes := cleanDistinctStrings(d.AllowedScopes)
	if len(scopes) == 0 {
		return nil, nil, nil, 0, "", fmt.Errorf("allowed_scopes must contain at least one scope")
	}
	for _, sc := range scopes {
		if !db.IsValidOpenScope(sc) {
			return nil, nil, nil, 0, "", fmt.Errorf("unsupported scope %q (supported: %s)", sc, strings.Join(db.AllOpenScopes, ", "))
		}
	}
	ips := cleanDistinctStrings(d.IPWhitelist)
	for _, entry := range ips {
		if err := open.ValidateIPWhitelistEntry(entry); err != nil {
			return nil, nil, nil, 0, "", err
		}
	}
	rpm := d.RateLimitRPM
	if rpm <= 0 {
		rpm = conf.App.OpenAPIDefaultRateLimitRPM
		if rpm <= 0 {
			rpm = 120
		}
	}
	status := db.OpenAPIClientStatus(strings.TrimSpace(d.Status))
	if status == "" {
		status = db.OpenAPIClientStatusActive
	}
	if status != db.OpenAPIClientStatusActive && status != db.OpenAPIClientStatusDisabled {
		return nil, nil, nil, 0, "", fmt.Errorf("invalid status %q: want active | disabled", d.Status)
	}
	return channels, scopes, ips, rpm, status, nil
}

func generateRandomCred(prefix string, numBytes int) (string, error) {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(b), nil
}

// @Summary		List Open API Clients
// @Description	Lists all M2M Open API clients (app_secret is never returned after creation/rotation).
// @Tags			a-root-open-client
// @ID				OpenClient__list
// @Produce		json
// @Security		Bearer
// @Success		200	{array}		OpenAPIClientOut
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/open-clients [get]
func ListOpenClients(c fiber.Ctx) error {
	list, err := db.ListOpenAPIClients(db.Tx)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Failed to list Open API clients", System: err}
	}
	out := make([]OpenAPIClientOut, len(list))
	for i, item := range list {
		out[i] = toOpenAPIClientOut(item)
	}
	return c.JSON(out)
}

// @Summary		Get Open API Client
// @Description	Gets metadata for a single M2M Open API client by ID (secret is never returned).
// @Tags			a-root-open-client
// @ID				OpenClient__get
// @Produce		json
// @Param			id	path	int	true	"Client ID"
// @Security		Bearer
// @Success		200	{object}	OpenAPIClientOut
// @Failure		400	{object}	fext.Fail
// @Failure		404	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/open-clients/{id} [get]
func GetOpenClient(c fiber.Ctx) error {
	id, err := parsePositiveUintParam(c, "id")
	if err != nil {
		return err
	}
	rec, err := db.GetOpenAPIClient(db.Tx, id)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return &fext.Fail{Status: fiber.StatusNotFound, Code: internal.RecordNotFound, Message: "Record not found"}
		}
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Operation failed", System: err}
	}
	return c.JSON(toOpenAPIClientOut(rec))
}

// @Summary		Create Open API Client
// @Description	Creates a new M2M Open API client, encrypts its HMAC signing secret at rest, and returns the plaintext app_secret ONCE.
// @Tags			a-root-open-client
// @ID				OpenClient__create
// @Accept			json
// @Produce		json
// @Param			data	body	OpenAPIClientIn	true	"Client configuration"
// @Security		Bearer
// @Success		201	{object}	OpenAPIClientSecretOut
// @Failure		400	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Failure		503	{object}	fext.Fail
// @Router			/root/api/v1/open-clients [post]
func CreateOpenClient(c fiber.Ctx) error {
	d, err := fext.BodyVarser[OpenAPIClientIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	channels, scopes, ips, rpm, status, err := validateOpenAPIClientIn(&d)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}

	encSeed, err := conf.App.EffectiveOpenAPISecretEncKey()
	if err != nil {
		return &fext.Fail{Status: fiber.StatusServiceUnavailable, Code: internal.OpenAPIAuthUnavailable, Message: err.Error()}
	}

	appKey, err := generateRandomCred("ak_", 12)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.CreateFailed, Message: "Failed to generate app key", System: err}
	}
	appSecret, err := generateRandomCred("sk_", 24)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.CreateFailed, Message: "Failed to generate app secret", System: err}
	}
	secretEnc, err := auth.EncryptString(appSecret, auth.DeriveKey(encSeed))
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.CreateFailed, Message: "Failed to encrypt app secret", System: err}
	}

	rec := db.OpenAPIClient{
		Name:            strings.TrimSpace(d.Name),
		AppKey:          appKey,
		AppSecretEnc:    secretEnc,
		AllowedChannels: encodeStringArray(channels),
		AllowedScopes:   encodeStringArray(scopes),
		RateLimitRPM:    rpm,
		IPWhitelist:     encodeStringArray(ips),
		Status:          status,
		Remark:          strings.TrimSpace(d.Remark),
	}
	if err := orms.Create(db.Tx, &rec); err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.CreateFailed, Message: "Create failed", System: err}
	}
	fext.Status(c, fiber.StatusCreated)
	return c.JSON(OpenAPIClientSecretOut{
		OpenAPIClientOut: toOpenAPIClientOut(rec),
		AppSecret:        appSecret,
	})
}

// @Summary		Update Open API Client
// @Description	Updates scopes, allowed channels, rate limit, IP whitelist, status, and remark without rotating credentials.
// @Tags			a-root-open-client
// @ID				OpenClient__update
// @Accept			json
// @Produce		json
// @Param			id		path	int				true	"Client ID"
// @Param			data	body	OpenAPIClientIn	true	"Updated client configuration"
// @Security		Bearer
// @Success		200	{object}	OpenAPIClientOut
// @Failure		400	{object}	fext.Fail
// @Failure		404	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/open-clients/{id} [put]
func UpdateOpenClient(c fiber.Ctx) error {
	id, err := parsePositiveUintParam(c, "id")
	if err != nil {
		return err
	}
	existing, err := db.GetOpenAPIClient(db.Tx, id)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return &fext.Fail{Status: fiber.StatusNotFound, Code: internal.RecordNotFound, Message: "Record not found"}
		}
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Operation failed", System: err}
	}
	d, err := fext.BodyVarser[OpenAPIClientIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}
	channels, scopes, ips, rpm, status, err := validateOpenAPIClientIn(&d)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: err.Error()}
	}

	if err := db.Tx.Model(&existing).Updates(map[string]any{
		"name":             strings.TrimSpace(d.Name),
		"allowed_channels": encodeStringArray(channels),
		"allowed_scopes":   encodeStringArray(scopes),
		"rate_limit_rpm":   rpm,
		"ip_whitelist":     encodeStringArray(ips),
		"status":           status,
		"remark":           strings.TrimSpace(d.Remark),
	}).Error; err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.UpdateFailed, Message: "Update failed", System: err}
	}
	updated, err := db.GetOpenAPIClient(db.Tx, existing.ID)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Operation failed", System: err}
	}
	return c.JSON(toOpenAPIClientOut(updated))
}

// @Summary		Rotate Open API Client Secret
// @Description	Generates a new HMAC signing secret for the client, encrypts it at rest, and returns the new plaintext app_secret ONCE.
// @Tags			a-root-open-client
// @ID				OpenClient__rotateSecret
// @Produce		json
// @Param			id	path	int	true	"Client ID"
// @Security		Bearer
// @Success		200	{object}	OpenAPIClientSecretOut
// @Failure		400	{object}	fext.Fail
// @Failure		404	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Failure		503	{object}	fext.Fail
// @Router			/root/api/v1/open-clients/{id}/rotate-secret [post]
func RotateOpenClientSecret(c fiber.Ctx) error {
	id, err := parsePositiveUintParam(c, "id")
	if err != nil {
		return err
	}
	existing, err := db.GetOpenAPIClient(db.Tx, id)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return &fext.Fail{Status: fiber.StatusNotFound, Code: internal.RecordNotFound, Message: "Record not found"}
		}
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Operation failed", System: err}
	}

	encSeed, err := conf.App.EffectiveOpenAPISecretEncKey()
	if err != nil {
		return &fext.Fail{Status: fiber.StatusServiceUnavailable, Code: internal.OpenAPIAuthUnavailable, Message: err.Error()}
	}
	newSecret, err := generateRandomCred("sk_", 24)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.UpdateFailed, Message: "Failed to generate app secret", System: err}
	}
	secretEnc, err := auth.EncryptString(newSecret, auth.DeriveKey(encSeed))
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.UpdateFailed, Message: "Failed to encrypt app secret", System: err}
	}

	if err := db.Tx.Model(&existing).Update("app_secret_enc", secretEnc).Error; err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.UpdateFailed, Message: "Failed to rotate secret", System: err}
	}
	updated, err := db.GetOpenAPIClient(db.Tx, existing.ID)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Operation failed", System: err}
	}
	return c.JSON(OpenAPIClientSecretOut{
		OpenAPIClientOut: toOpenAPIClientOut(updated),
		AppSecret:        newSecret,
	})
}

// @Summary		Delete Open API Client
// @Description	Permanently deletes an M2M Open API client by ID.
// @Tags			a-root-open-client
// @ID				OpenClient__remove
// @Produce		json
// @Param			id	path	int	true	"Client ID"
// @Security		Bearer
// @Success		200	{object}	map[string]string
// @Failure		400	{object}	fext.Fail
// @Failure		404	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/open-clients/{id} [delete]
func DeleteOpenClient(c fiber.Ctx) error {
	id, err := parsePositiveUintParam(c, "id")
	if err != nil {
		return err
	}
	existing, err := db.GetOpenAPIClient(db.Tx, id)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return &fext.Fail{Status: fiber.StatusNotFound, Code: internal.RecordNotFound, Message: "Record not found"}
		}
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.OperationFailed, Message: "Operation failed", System: err}
	}
	if err := db.Tx.Where("id = ?", existing.ID).Delete(&db.OpenAPIClient{}).Error; err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Code: internal.RemoveFailed, Message: "Delete failed", System: err}
	}
	return c.JSON(map[string]string{"message": "ok"})
}
