// Package internal
package internal

// common
const (
	Unknown            = "err.unknown"
	RecordNotFound     = "err.record.not.found"
	RecordConflict     = "err.record.conflict"
	CreateFailed       = "err.data.create"
	UpdateFailed       = "err.data.update"
	RemoveFailed       = "err.data.remove"
	SignInFailed       = "err.sign.in.failed"
	SignUpFailed       = "err.sign.up.failed"
	OperationFailed    = "err.operation.failed"
	InvalidImgSuffixes = "err.invalid.suffixes.img"
	InvalidVidSuffixes = "err.invalid.suffixes.vid"
	InvalidData        = "err.invalid.data"
	NotImplement       = "err.not.implement"
	Unauthorized       = "err.unauthorized"
	Forbidden          = "err.forbidden"
	OSSFailed          = "err.oss.failed"
	MediaTooLarge      = "err.media.too.large"
)

// store
const (
	StoreCodeExists = "err.store.code.exists"
)

// custom
const (
	SysUserExists      = "err.sys_user.not.exists"
	AddressLimit       = "err.address.limit"
	ViolationOperation = "err.violation.operation"
	WithdrawalFailed   = "err.withdrawal"
	CodeUncorrect      = "err.verfication.code"
	TokenExpired       = "err.token.expired"        // Access Token has expired, call /refresh
	TokenRefreshFailed = "err.token.refresh.failed" // Refresh Token is invalid or has expired, sign in again
	TokenRefreshLocked = "err.token.refresh.locked" // Too many refresh requests, please try again later
	LoginIPBlocked     = "err.login.ip.blocked"     // IP is banned
	LoginThrottled     = "err.login.throttled"      // Too many sign-in attempts
	IpBanExists        = "err.ipban.exists"         // This IP is already banned
)

// xhs & open_api
const (
	XHSDisabled     = "err.xhs.disabled"
	XHSOAuthFailed  = "err.xhs.oauth.failed"
	XHSTokenExpired = "err.xhs.token.expired"
	XHSSyncLocked   = "err.xhs.sync.locked"
	XHSSyncFailed   = "err.xhs.sync.failed"

	PrivateSiteDisabled   = "err.private_site.disabled"
	PrivateSiteSyncFailed = "err.private_site.sync.failed"

	OpenAPIDisabled         = "err.open.disabled"
	OpenAPIAuthMissing      = "err.open.auth.missing"
	OpenAPITimestampInvalid = "err.open.timestamp.invalid"
	OpenAPIClientInvalid    = "err.open.client.invalid"
	OpenAPIClientDisabled   = "err.open.client.disabled"
	OpenAPIIPForbidden      = "err.open.ip.forbidden"
	OpenAPISignatureInvalid = "err.open.signature.invalid"
	OpenAPINonceReplayed    = "err.open.nonce.replayed"
	OpenAPIAuthUnavailable  = "err.open.auth.unavailable"
	OpenAPIRateLimited      = "err.open.rate.limited"
	OpenAPIScopeForbidden   = "err.open.scope.forbidden"
	OpenAPIChannelForbidden = "err.open.channel.forbidden"
	OpenAPICursorInvalid    = "err.open.cursor.invalid"

	DashboardDisabled     = "err.dashboard.disabled"
	DashboardUnauthorized = "err.dashboard.unauthorized"
)
