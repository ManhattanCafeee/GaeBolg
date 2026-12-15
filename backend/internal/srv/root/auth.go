package root

import (
	"errors"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/auth"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/client"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv/internal"
	"log"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/natholdallas/natools4go/fext"
	"github.com/natholdallas/natools4go/orms"
	"github.com/natholdallas/natools4go/strs"
	"gorm.io/gorm"
)

type Auth struct {
	ID           uint   `json:"id" validate:"required"`
	Token        string `json:"token" validate:"required"`
	RefreshToken string `json:"refresh_token,omitempty"`
	TokenType    string `json:"token_type,omitempty"`
	ExpiresIn    int    `json:"expires_in,omitempty"`
} // @name SignInResp

type StoreBriefOut struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
}
type AuthMeAdminOut struct {
	ID         uint             `json:"id" validate:"required"`
	Username   string           `json:"username" validate:"required"`
	Name       string           `json:"name" validate:"required"`
	Phone      string           `json:"phone" validate:"required"`
	Status     db.SysUserStatus `json:"status" validate:"required"`
	StoreID    uint             `json:"store_id"`
	StoreIDs   []uint           `json:"store_ids"`
	Stores     []StoreBriefOut  `json:"stores"`
	AvatarUrl  *string          `json:"avatar_url,omitempty"`
	WxNickname *string          `json:"wx_nickname,omitempty"`
	LastLogin  int64            `json:"last_login" validate:"required"`
	LastIP     string           `json:"last_ip" validate:"required"`
	Remark     string           `json:"remark" validate:"required"`
	Roles      []RoleOut        `json:"roles" validate:"required"`
}

type AuthIn struct {
	Username  string `json:"username" validate:"required,min=4,max=20"`
	Password  string `json:"password" validate:"required,min=4,max=500"`
	Encrypted bool   `json:"encrypted"`
} // @name SignInReq

type RefreshTokenReq struct {
	UserID       uint   `json:"user_id" validate:"required"`
	RefreshToken string `json:"refresh_token" validate:"required"`
}

type LogoutReq struct {
	RefreshToken string `json:"refresh_token"`
}

type StaffWxSignInReq struct {
	Code string `json:"code" validate:"required"`
} // @name StaffWxSignInReq

type DevSignInReq struct {
	Username string `json:"username" validate:"required"`
} // @name DevSignInReq

type SignInBindReq struct {
	Username  string `json:"username" validate:"required"`
	Password  string `json:"password" validate:"required"`
	Code      string `json:"code" validate:"required"`
	Encrypted bool   `json:"encrypted"`
} // @name SignInBindReq

var tokenManager *internal.TokenManager
var passwordCrypto *auth.PasswordCrypto

func InitTokenManager(tm *internal.TokenManager) {
	tokenManager = tm
}

func InitPasswordCrypto(pc *auth.PasswordCrypto) {
	passwordCrypto = pc
}

func firstOrZero(ids []uint) uint {
	if len(ids) > 0 {
		return ids[0]
	}
	return 0
}

func buildClaimsFromUser(user *db.SysUser) (*auth.CustomClaims, error) {
	roles, err := user.GetRoles(db.Tx)
	if err != nil {
		return nil, err
	}

	roleSlugs := make([]string, len(roles))
	isSuperAdmin := false
	for i, r := range roles {
		roleSlugs[i] = r.Slug
		if r.Slug == "super_admin" {
			isSuperAdmin = true
		}
	}

	claims := &auth.CustomClaims{
		UserType:    "sys_user",
		UserID:      strs.FormatUint(user.ID),
		Roles:       roleSlugs,
		SysUserType: string(user.UserType),
	}
	// super_admin is not restricted by store scope: even if user_stores still
	// holds stale bindings, they are not written into the JWT, so store-scope
	// filtering cannot pin a super admin to old stores.
	if !isSuperAdmin {
		if storeIDs, err := user.GetStoreIDs(db.Tx); err != nil {
			log.Printf("[buildClaimsFromUser] GetStoreIDs failed for user %d: %v", user.ID, err)
		} else if len(storeIDs) > 0 {
			claims.StoreIDs = storeIDs
		}
	}
	if user.SupplierID != nil {
		claims.SupplierID = *user.SupplierID
	}
	return claims, nil
}

// @Summary		Admin Sign In
// @Description	Admin sign-in, returns a JWT token
// @Tags			a-auth
// @ID				AdminAuth__signIn
// @Accept			json
// @Produce		json
// @Param			data	body		AuthIn	true	"Sign-in credentials"
// @Success		200		{object}	Auth
// @Failure		400		{object}	fext.Fail
// @Failure		500		{object}	fext.Fail
// @Router			/root/api/v1/auth/signin [post]
func SignIn(c fiber.Ctx) error {
	d, err := fext.BodyVarser[AuthIn](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "Incorrect username or password format"}
	}

	password := d.Password
	if d.Encrypted {
		if passwordCrypto == nil {
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "Password encryption service not configured"}
		}
		decrypted, err := passwordCrypto.DecryptPassword(d.Password)
		if err != nil {
			log.Printf("[SignIn] password decryption failed for user %s: %v", d.Username, err)
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "Password decryption failed"}
		}
		password = decrypted
	} else if len(password) > 20 {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "Password must not exceed 20 characters"}
	}

	user, err := db.AuthSysUser(db.Tx, d.Username, password)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusUnauthorized, Code: internal.SignInFailed, Message: "Incorrect username or password"}
	}

	if user.Status == db.SysUserStatusDisabled {
		return &fext.Fail{Status: fiber.StatusUnauthorized, Code: internal.SignInFailed, Message: "Account has been disabled"}
	}

	user.LastLogin = time.Now().Unix()
	user.LastIP = c.IP()
	if err := db.Tx.Model(&user).Updates(map[string]any{
		"last_login": user.LastLogin,
		"last_ip":    user.LastIP,
	}).Error; err != nil {
		log.Printf("[SignIn] failed to update last_login/last_ip for user %s: %v", user.Username, err)
	}

	claims, err := buildClaimsFromUser(&user)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Message: "Operation failed", System: err}
	}

	issuer := func() (string, error) {
		return sjwt.GenToken(claims)
	}

	pair, err := tokenManager.IssueTokens(
		c.Context(), user.ID, issuer,
		"web", c.Get("User-Agent", "unknown"), c.IP(),
	)
	if err != nil {
		log.Printf("[SignIn] token manager failed: %v", err)
		return &fext.Fail{Status: fiber.StatusInternalServerError, Message: "Operation failed", System: err}
	}

	return c.JSON(Auth{user.ID, pair.AccessToken, pair.RefreshToken, pair.TokenType, pair.ExpiresIn})
}

// @Summary		Get Current Admin Info
// @Description	Validates the JWT token and returns the current admin's info
// @Tags			a-auth
// @ID				Auth__me
// @Produce		json
// @Security		Bearer
// @Success		200	{object}	AuthMeAdminOut
// @Failure		401	{object}	fext.Fail
// @Failure		500	{object}	fext.Fail
// @Router			/root/api/v1/auth/me [get]
// signAvatar returns a signed avatar URL (unified OSS read-side output; nil/empty/legacy local paths pass through as-is)
func signAvatar(u *string) *string {
	if u == nil || *u == "" {
		return u
	}
	v := client.SignURL(*u)
	return &v
}

func Me(c fiber.Ctx) error {
	claims := sjwt.Claims(c)
	if claims == nil {
		return &fext.Fail{Status: fiber.StatusUnauthorized, Code: internal.Unauthorized}
	}

	user := orms.IFirst[db.SysUser](db.Tx, claims.UserID)
	if user.ID == 0 {
		return &fext.Fail{Status: fiber.StatusNotFound, Code: internal.RecordNotFound}
	}

	roles, err := user.GetRoles(db.Tx)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Message: "Operation failed", System: err}
	}
	roleOuts := mapRoles(roles)
	storeIDs, _ := user.GetStoreIDs(db.Tx)
	var stores []StoreBriefOut
	isSA := false
	for _, r := range roles {
		if r.Slug == "super_admin" {
			isSA = true
			break
		}
	}
	if isSA {
		// super_admin is not restricted by store scope: ignore stale user_stores
		// bindings and expose all stores in the selector (consistent with the
		// JWT carrying no store IDs for super admin)
		db.Tx.Model(&db.Store{}).Select("id, name").Find(&stores)
		for _, s := range stores {
			storeIDs = append(storeIDs, s.ID)
		}
	} else if len(storeIDs) > 0 {
		db.Tx.Model(&db.Store{}).Where("id IN ?", storeIDs).Select("id, name").Find(&stores)
	}
	return c.JSON(AuthMeAdminOut{
		ID:         user.ID,
		Username:   user.Username,
		Name:       user.Name,
		Phone:      user.Phone,
		Status:     user.Status,
		StoreID:    firstOrZero(storeIDs),
		StoreIDs:   storeIDs,
		Stores:     stores,
		AvatarUrl:  signAvatar(user.AvatarUrl),
		WxNickname: user.WxNickname,
		LastLogin:  user.LastLogin,
		LastIP:     user.LastIP,
		Remark:     user.Remark,
		Roles:      roleOuts,
	})
}

// @Summary		Refresh Access Token
// @Description	Exchanges the refresh token for a new access token (token rotation)
// @Tags			a-auth
// @ID				AdminAuth__refresh
// @Accept			json
// @Produce		json
// @Param			data	body		RefreshTokenReq	true	"Refresh token request"
// @Success		200		{object}	Auth
// @Failure		400		{object}	fext.Fail
// @Failure		401		{object}	fext.Fail
// @Router			/root/api/v1/auth/refresh [post]
func RefreshToken(c fiber.Ctx) error {
	d, err := fext.BodyVarser[RefreshTokenReq](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "Invalid request format"}
	}

	user := orms.IFirst[db.SysUser](db.Tx, d.UserID)
	if user.ID == 0 {
		return &fext.Fail{Status: fiber.StatusUnauthorized, Code: internal.TokenRefreshFailed, Message: "User not found"}
	}
	if user.Status == db.SysUserStatusDisabled {
		return &fext.Fail{Status: fiber.StatusUnauthorized, Code: internal.TokenRefreshFailed, Message: "Account has been disabled"}
	}

	claims, err := buildClaimsFromUser(&user)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Message: "Operation failed", System: err}
	}

	issuer := func() (string, error) {
		return sjwt.GenToken(claims)
	}

	pair, err := tokenManager.RefreshAccessToken(
		c.Context(), d.UserID, d.RefreshToken, issuer,
		c.IP(), c.Get("User-Agent", "unknown"),
	)
	if err != nil {
		log.Printf("[RefreshToken] refresh failed for user %d: %v", d.UserID, err)
		errCode := internal.TokenRefreshFailed
		if err.Error() == "refresh request in progress, please retry" {
			errCode = internal.TokenRefreshLocked
		}
		return &fext.Fail{Status: fiber.StatusUnauthorized, Code: errCode, Message: "Operation failed", System: err}
	}

	return c.JSON(Auth{d.UserID, pair.AccessToken, pair.RefreshToken, pair.TokenType, pair.ExpiresIn})
}

// @Summary		Admin Sign Out
// @Description	Admin sign-out, revokes the refresh token
// @Tags			a-auth
// @ID				AdminAuth__logout
// @Accept			json
// @Produce		json
// @Security		Bearer
// @Param			data	body		LogoutReq	false	"Refresh token (optional)"
// @Success		200		{object}	map[string]string
// @Router			/root/api/v1/auth/logout [post]
func Logout(c fiber.Ctx) error {
	if len(c.Body()) > 0 {
		d, err := fext.BodyVarser[LogoutReq](c)
		if err != nil {
			log.Printf("[Logout] failed to parse request body: %v", err)
		} else if d.RefreshToken != "" {
			claims := sjwt.Claims(c)
			if claims != nil {
				userID, err := strconv.ParseUint(claims.UserID, 10, 64)
				if err == nil {
					if e := tokenManager.RevokeRefreshToken(c.Context(), uint(userID), d.RefreshToken); e != nil {
						log.Printf("[Logout] revoke RT failed for user %s: %v", claims.UserID, e)
					}
				}
			}
		}
	}
	return c.JSON(map[string]string{"message": "logout success"})
}

// @Summary		Sign Out All Devices
// @Description	Signs out the current user's sessions on all devices
// @Tags			a-auth
// @ID				AdminAuth__logoutAll
// @Security		Bearer
// @Success		200	{object}	map[string]string
// @Router			/root/api/v1/auth/logout-all [post]
func LogoutAll(c fiber.Ctx) error {
	claims := sjwt.Claims(c)
	if claims == nil {
		return &fext.Fail{Status: fiber.StatusUnauthorized, Code: internal.Unauthorized}
	}

	userID, err := strconv.ParseUint(claims.UserID, 10, 64)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "Invalid user ID"}
	}

	if err := tokenManager.RevokeAllUserTokens(c.Context(), uint(userID), "user logout all"); err != nil {
		log.Printf("[LogoutAll] failed for user %s: %v", claims.UserID, err)
		return &fext.Fail{Status: fiber.StatusInternalServerError, Message: "Operation failed", System: err}
	}

	return c.JSON(map[string]string{"message": "logged out from all devices successfully"})
}

type UpdateProfileReq struct {
	AvatarUrl *string `json:"avatar_url" validate:"omitempty,url,max=2048"`
	Nickname  *string `json:"nickname" validate:"omitempty,max=100"`
} // @name UpdateProfileReq

// @Summary		Update Profile
// @Description	Updates the current user's avatar URL and/or nickname; empty fields are not overwritten
// @Tags			a-auth
// @ID				Auth__updateProfile
// @Accept			json
// @Produce		json
// @Param			data	body		UpdateProfileReq	true	"Profile update request"
// @Security		Bearer
// @Success		200		{object}	AuthMeAdminOut
// @Failure		400		{object}	fext.Fail
// @Failure		401		{object}	fext.Fail
// @Failure		500		{object}	fext.Fail
// @Router			/root/api/v1/auth/profile [put]
func UpdateProfile(c fiber.Ctx) error {
	claims := sjwt.Claims(c)
	if claims == nil {
		return &fext.Fail{Status: fiber.StatusUnauthorized, Code: internal.Unauthorized}
	}

	d, err := fext.BodyVarser[UpdateProfileReq](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "Invalid request format"}
	}

	user := orms.IFirst[db.SysUser](db.Tx, claims.UserID)
	if user.ID == 0 {
		return &fext.Fail{Status: fiber.StatusNotFound, Code: internal.RecordNotFound}
	}

	updates := map[string]any{}
	if d.AvatarUrl != nil {
		updates["avatar_url"] = internal.NormalizeImageURL(*d.AvatarUrl)
	}
	if d.Nickname != nil {
		updates["wx_nickname"] = *d.Nickname
	}

	if len(updates) == 0 {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "No fields to update"}
	}

	if err := db.Tx.Model(&user).Updates(updates).Error; err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Message: "Update failed", System: err}
	}

	// Reload to get fresh data
	user = orms.IFirst[db.SysUser](db.Tx, claims.UserID)
	if user.ID == 0 {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Message: "Operation failed", System: errors.New("reload user after profile update failed")}
	}

	return c.JSON(AuthMeAdminOut{

		ID:         user.ID,
		Username:   user.Username,
		Name:       user.Name,
		Phone:      user.Phone,
		Status:     user.Status,
		StoreID:    user.StoreID,
		StoreIDs:   []uint{user.StoreID},
		AvatarUrl:  signAvatar(user.AvatarUrl),
		WxNickname: user.WxNickname,
		LastLogin:  user.LastLogin,
		LastIP:     user.LastIP,
		Remark:     user.Remark,
		Roles:      []RoleOut{},
	})
}

// @Summary		Get Password Encryption Public Key
// @Description	Gets the RSA public key used by clients to encrypt the sign-in password
// @Tags			a-auth
// @ID				Auth__passwordPubKey
// @Produce		json
// @Success		200	{object}	map[string]string
// @Router			/root/api/v1/auth/password-pubkey [get]
func PasswordPubKey(c fiber.Ctx) error {
	if passwordCrypto == nil {
		return &fext.Fail{Status: fiber.StatusServiceUnavailable, Code: internal.OperationFailed, Message: "Password encryption service not configured"}
	}
	return c.JSON(map[string]string{"key": passwordCrypto.PublicKeyPEM()})
}

// @Summary		Staff WeChat Mini Program Sign In
// @Description	WeChat mini program sign-in, exchanges the code from wx.login for a JWT token
// @Tags			a-auth
// @ID				Auth__signInWechat
// @Accept			json
// @Produce		json
// @Param			data	body		StaffWxSignInReq	true	"WeChat sign-in code"
// @Success		200		{object}	Auth
// @Failure		400		{object}	fext.Fail
// @Failure		500		{object}	fext.Fail
// @Router			/root/api/v1/auth/signin-wechat [post]
func StaffWxSignIn(c fiber.Ctx) error {
	d, err := fext.BodyVarser[StaffWxSignInReq](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "Invalid request format"}
	}

	wxResp, err := client.WxLogin(d.Code)
	if err != nil {
		log.Printf("[StaffWxSignIn] WxLogin failed: %v", err)
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.SignInFailed, Message: "WeChat sign-in failed, please try again later"}
	}

	var user db.SysUser
	if err := db.Tx.Where("wx_openid = ?", wxResp.OpenID).First(&user).Error; err != nil {
		return &fext.Fail{Status: fiber.StatusUnauthorized, Code: internal.SignInFailed, Message: "WeChat account not bound, please contact the administrator to bind"}
	}

	if user.Status == db.SysUserStatusDisabled {
		return &fext.Fail{Status: fiber.StatusUnauthorized, Code: internal.SignInFailed, Message: "Account has been disabled"}
	}

	user.LastLogin = time.Now().Unix()
	user.LastIP = c.IP()
	if err := db.Tx.Model(&user).Updates(map[string]any{
		"last_login": user.LastLogin,
		"last_ip":    user.LastIP,
	}).Error; err != nil {
		log.Printf("[StaffWxSignIn] failed to update last_login/last_ip for user %s: %v", user.Username, err)
	}

	claims, err := buildClaimsFromUser(&user)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Message: "Operation failed", System: err}
	}

	issuer := func() (string, error) {
		return sjwt.GenToken(claims)
	}

	pair, err := tokenManager.IssueTokens(
		c.Context(), user.ID, issuer,
		"wx", c.Get("User-Agent", "unknown"), c.IP(),
	)
	if err != nil {
		log.Printf("[StaffWxSignIn] token manager failed: %v", err)
		return &fext.Fail{Status: fiber.StatusInternalServerError, Message: "Operation failed", System: err}
	}

	return c.JSON(Auth{user.ID, pair.AccessToken, pair.RefreshToken, pair.TokenType, pair.ExpiresIn})
}

// @Summary		Sign In with Credentials and Bind WeChat
// @Description	Verifies username and password, exchanges the WeChat code for an openid, binds it to the account, and issues a JWT
// @Tags			a-auth
// @ID				Auth__signInBind
// @Accept			json
// @Produce		json
// @Param			data	body		SignInBindReq	true	"Username, password, WeChat code"
// @Success		200		{object}	Auth
// @Failure		400		{object}	fext.Fail
// @Failure		401		{object}	fext.Fail
// @Failure		500		{object}	fext.Fail
// @Router			/root/api/v1/auth/signin-bind [post]
func SignInBind(c fiber.Ctx) error {
	d, err := fext.BodyVarser[SignInBindReq](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "Invalid request format"}
	}

	password := d.Password
	if d.Encrypted {
		if passwordCrypto == nil {
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "Password encryption service not configured"}
		}
		decrypted, err := passwordCrypto.DecryptPassword(d.Password)
		if err != nil {
			log.Printf("[SignInBind] password decryption failed for user %s: %v", d.Username, err)
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "Password decryption failed"}
		}
		password = decrypted
	} else if len(password) > 20 {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "Password must not exceed 20 characters"}
	}

	user, err := db.AuthSysUser(db.Tx, d.Username, password)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusUnauthorized, Code: internal.SignInFailed, Message: "Incorrect username or password"}
	}

	if user.Status == db.SysUserStatusDisabled {
		return &fext.Fail{Status: fiber.StatusUnauthorized, Code: internal.SignInFailed, Message: "Account has been disabled"}
	}

	if user.WxOpenid != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.SignInFailed, Message: "This account is already bound to WeChat, please sign in with WeChat directly"}
	}

	wxResp, err := client.WxLogin(d.Code)
	if err != nil {
		log.Printf("[SignInBind] WxLogin failed for user %s: %v", d.Username, err)
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.SignInFailed, Message: "WeChat sign-in failed, please try again later"}
	}

	user.LastLogin = time.Now().Unix()
	user.LastIP = c.IP()
	err = db.Tx.Transaction(func(tx *gorm.DB) error {
		var existing db.SysUser
		if err := tx.Where("wx_openid = ? AND id != ?", wxResp.OpenID, user.ID).First(&existing).Error; err == nil {
			return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.SignInFailed, Message: "This WeChat account is already bound to another account"}
		}
		return tx.Model(&user).Updates(map[string]any{
			"wx_openid":  wxResp.OpenID,
			"last_login": user.LastLogin,
			"last_ip":    user.LastIP,
		}).Error
	})
	if err != nil {
		var fe *fext.Fail
		if errors.As(err, &fe) {
			return fe
		}
		log.Printf("[SignInBind] failed to bind wx_openid for user %s: %v", d.Username, err)
		return &fext.Fail{Status: fiber.StatusInternalServerError, Message: "Bind failed", System: err}
	}

	claims, err := buildClaimsFromUser(&user)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Message: "Operation failed", System: err}
	}

	issuer := func() (string, error) {
		return sjwt.GenToken(claims)
	}

	pair, err := tokenManager.IssueTokens(
		c.Context(), user.ID, issuer,
		"wx", c.Get("User-Agent", "unknown"), c.IP(),
	)
	if err != nil {
		log.Printf("[SignInBind] token manager failed: %v", err)
		return &fext.Fail{Status: fiber.StatusInternalServerError, Message: "Operation failed", System: err}
	}

	return c.JSON(Auth{user.ID, pair.AccessToken, pair.RefreshToken, pair.TokenType, pair.ExpiresIn})
}

// @Summary		Dev Environment Sign In
// @Description	Passwordless sign-in in dev environments, issues a JWT directly by username (only enabled in sandbox mode)
// @Tags			a-auth
// @ID				Auth__devSignIn
// @Accept			json
// @Produce		json
// @Param			data	body		DevSignInReq	true	"Username"
// @Success		200		{object}	Auth
// @Failure		400		{object}	fext.Fail
// @Router			/root/api/v1/auth/dev-signin [post]
func DevSignIn(c fiber.Ctx) error {
	d, err := fext.BodyVarser[DevSignInReq](c)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusBadRequest, Code: internal.InvalidData, Message: "Invalid request format"}
	}

	var user db.SysUser
	if err := db.Tx.Where("username = ?", d.Username).First(&user).Error; err != nil {
		return &fext.Fail{Status: fiber.StatusUnauthorized, Code: internal.SignInFailed, Message: "User not found"}
	}

	if user.Status == db.SysUserStatusDisabled {
		return &fext.Fail{Status: fiber.StatusUnauthorized, Code: internal.SignInFailed, Message: "Account has been disabled"}
	}

	user.LastLogin = time.Now().Unix()
	user.LastIP = c.IP()
	db.Tx.Model(&user).Updates(map[string]any{"last_login": user.LastLogin, "last_ip": user.LastIP})

	claims, err := buildClaimsFromUser(&user)
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Message: "Operation failed", System: err}
	}

	issuer := func() (string, error) {
		return sjwt.GenToken(claims)
	}
	pair, err := tokenManager.IssueTokens(c.Context(), user.ID, issuer, "dev", c.Get("User-Agent", "unknown"), c.IP())
	if err != nil {
		return &fext.Fail{Status: fiber.StatusInternalServerError, Message: "Operation failed", System: err}
	}

	return c.JSON(Auth{user.ID, pair.AccessToken, pair.RefreshToken, pair.TokenType, pair.ExpiresIn})
}
