package client

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"

	"github.com/gofiber/fiber/v3/log"
	"github.com/natholdallas/natools4go/jsons"
	"github.com/shopspring/decimal"
	"github.com/wechatpay-apiv3/wechatpay-go/core"
	"github.com/wechatpay-apiv3/wechatpay-go/core/auth/verifiers"
	"github.com/wechatpay-apiv3/wechatpay-go/core/notify"
	"github.com/wechatpay-apiv3/wechatpay-go/core/option"
	"github.com/wechatpay-apiv3/wechatpay-go/services/payments"
	"github.com/wechatpay-apiv3/wechatpay-go/services/payments/jsapi"
	"github.com/wechatpay-apiv3/wechatpay-go/utils"
)

var (
	wechatInstance *core.Client
	wechatHandler  *notify.Handler

	// wechatInitMu guards the WeChat Pay client initialization; a failure is retried on the next call
	wechatInitMu sync.Mutex
	wechatInited bool

	// httpClient is a globally reused HTTP client with connection pooling
	httpClient = &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        100,
			MaxIdleConnsPerHost: 10,
		},
	}
)

// ErrWechatInit reports WeChat Pay initialization failure: missing config, key/certificate load failure, etc.
// Callers can use errors.Is to distinguish "service not ready" from business errors (e.g. callback signature verification failure).
var ErrWechatInit = errors.New("wechat pay init failed")

// InitWechat initializes the WeChat Pay client and the callback signature-verification Handler.
// On failure it returns an error (errors.Is(err, ErrWechatInit)) without terminating the process; later calls retry.
// Until initialization succeeds, WeChat-Pay-dependent endpoints return an explicit error.
// Note: after a successful init the config is not hot-reloaded from conf.toml; changing WeChat Pay config requires a process restart.
func InitWechat() error {
	wechatInitMu.Lock()
	defer wechatInitMu.Unlock()
	if wechatInited {
		return nil
	}
	mchPrivateKey, err := utils.LoadPrivateKeyWithPath(conf.App.WxAPIClientKeyPem)
	if err != nil {
		return fmt.Errorf("%w: load merchant private key %s: %w", ErrWechatInit, conf.App.WxAPIClientKeyPem, err)
	}
	wechatpayPublicKey, err := utils.LoadPublicKeyWithPath(conf.App.WxPubKeyPem)
	if err != nil {
		return fmt.Errorf("%w: load wechat pay public key %s: %w", ErrWechatInit, conf.App.WxPubKeyPem, err)
	}
	opt := option.WithWechatPayPublicKeyAuthCipher(
		conf.App.WxMch, conf.App.WxCert, mchPrivateKey, conf.App.WxPubKey, wechatpayPublicKey)
	c, err := core.NewClient(context.Background(), opt)
	if err != nil {
		return fmt.Errorf("%w: new wechat pay client: %w", ErrWechatInit, err)
	}
	wechatInstance = c
	wechatHandler, err = notify.NewRSANotifyHandler(
		conf.App.WxV3Sercret,
		verifiers.NewSHA256WithRSAPubkeyVerifier(conf.App.WxPubKey, *wechatpayPublicKey),
	)
	if err != nil {
		return fmt.Errorf("%w: new notify handler (check wechat.pay.apiv3secret is a 32-byte key): %w", ErrWechatInit, err)
	}
	if wechatHandler == nil {
		return fmt.Errorf("%w: new notify handler returned nil", ErrWechatInit)
	}
	wechatInited = true
	return nil
}

type WxLoginRes struct {
	OpenID     string `json:"openid"`
	SessionKey string `json:"session_key"`
	ErrCode    int    `json:"errcode"`
	ErrMsg     string `json:"errmsg"`
}

func WxLogin(code string) (v WxLoginRes, err error) {
	d, _ := client.R().
		SetQueryParams(map[string]string{
			"appid":      conf.App.WxAppID,
			"secret":     conf.App.WxSecret,
			"js_code":    code,
			"grant_type": "authorization_code",
		}).
		Get(conf.App.WxSite + "/sns/jscode2session")
	v = jsons.IUnmarshal[WxLoginRes](d.Bytes())
	if v.ErrCode != 0 {
		return v, errors.New(v.ErrMsg)
	}
	return v, nil
}

// WxDecryptedUserInfo is the user info decrypted from WeChat encryptedData
type WxDecryptedUserInfo struct {
	NickName  string `json:"nickName"`
	AvatarUrl string `json:"avatarUrl"`
	OpenID    string `json:"openId"`
	Watermark struct {
		AppID     string `json:"appid"`
		Timestamp int64  `json:"timestamp"`
	} `json:"watermark"`
}

// WxDecryptUserInfo decrypts WeChat encryptedData (AES-128-CBC, PKCS7 padding)
func WxDecryptUserInfo(sessionKey, encryptedData, iv string) (*WxDecryptedUserInfo, error) {
	aesKey, err := base64.StdEncoding.DecodeString(sessionKey)
	if err != nil {
		return nil, fmt.Errorf("decode session_key: %w", err)
	}
	ciphertext, err := base64.StdEncoding.DecodeString(encryptedData)
	if err != nil {
		return nil, fmt.Errorf("decode encryptedData: %w", err)
	}
	ivBytes, err := base64.StdEncoding.DecodeString(iv)
	if err != nil {
		return nil, fmt.Errorf("decode iv: %w", err)
	}

	block, err := aes.NewCipher(aesKey)
	if err != nil {
		return nil, fmt.Errorf("new cipher: %w", err)
	}
	if len(ciphertext) < aes.BlockSize {
		return nil, fmt.Errorf("ciphertext too short")
	}

	mode := cipher.NewCBCDecrypter(block, ivBytes)
	mode.CryptBlocks(ciphertext, ciphertext)

	padLen := int(ciphertext[len(ciphertext)-1])
	if padLen > aes.BlockSize || padLen > len(ciphertext) {
		return nil, fmt.Errorf("invalid padding")
	}
	data := ciphertext[:len(ciphertext)-padLen]

	var info WxDecryptedUserInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, fmt.Errorf("unmarshal user info: %w", err)
	}
	return &info, nil
}

type WxUser struct {
	Subscribe     int    `json:"subscribe"`
	Openid        string `json:"openid"`
	Nickname      string `json:"nickname"`
	Sex           int    `json:"sex"`
	Language      string `json:"language"`
	City          string `json:"city"`
	Province      string `json:"province"`
	Country       string `json:"country"`
	Headimgurl    string `json:"headimgurl"`
	SubscribeTime int    `json:"subscribe_time"`
	Unionid       string `json:"unionid"`
	ErrCode       int    `json:"errcode"`
	ErrMsg        string `json:"errmsg"`
}

func WxGetUserInfo(token, openid string) (v WxUser, err error) {
	// https://api.weixin.qq.com/cgi-bin/user/info?access_token=ACCESS_TOKEN&openid=OPENID&lang=zh_CN
	d, _ := client.R().
		SetQueryParams(map[string]string{
			"access_token": token,
			"openid":       openid,
			"lang":         "zh_CN",
		}).
		Get(conf.App.WxSite + "/cgi-bin/user/info")
	v = jsons.IUnmarshal[WxUser](d.Bytes())
	if v.ErrCode != 0 {
		return v, errors.New(v.ErrMsg)
	}
	return v, nil
}

var WxClientCredential = "client_credential"

type WxToken struct {
	AccessToken string `json:"access_token"`
	ExpiresIn   int    `json:"expires_in"`
	ErrCode     int    `json:"errcode"`
	ErrMsg      string `json:"errmsg"`
}

func WxGetAccessToken(gtype string) (v WxToken, err error) {
	// https://api.weixin.qq.com/cgi-bin/token?grant_type=client_credential&appid=APPID&secret=APPSECRET
	d, _ := client.R().
		SetQueryParams(map[string]string{
			"grant_type": gtype,
			"appid":      conf.App.WxAppID,
			"secret":     conf.App.WxSecret,
		}).
		Get(conf.App.WxSite + "/cgi-bin/token")
	v = jsons.IUnmarshal[WxToken](d.Bytes())
	if v.ErrCode != 0 {
		return v, errors.New(v.ErrMsg)
	}
	return v, nil
}

func WxPay(openid string, amount int64, tradeNo string) (*jsapi.PrepayWithRequestPaymentResponse, error) {
	if err := InitWechat(); err != nil {
		return nil, err
	}
	if conf.App.Debug {
		amount = 1
	}
	svc := jsapi.JsapiApiService{Client: wechatInstance}
	req := jsapi.PrepayRequest{
		Appid:       core.String(conf.App.WxAppID),
		Mchid:       core.String(conf.App.WxMch),
		Description: core.String("none"),
		OutTradeNo:  core.String(tradeNo),
		NotifyUrl:   core.String(conf.App.WxWebhook),
		Amount:      &jsapi.Amount{Total: core.Int64(amount)},
		Payer:       &jsapi.Payer{Openid: core.String(openid)},
	}
	resp, _, err := svc.PrepayWithRequestPayment(context.Background(), req)
	log.Debug(jsons.IString(resp, true))
	log.Debug(jsons.IString(req, true))
	return resp, err
}

func WxVerify(request *http.Request) (*payments.Transaction, error) {
	if err := InitWechat(); err != nil {
		return nil, err
	}
	v := new(payments.Transaction)
	_, err := wechatHandler.ParseNotifyRequest(context.Background(), request, &v)
	return v, err
}

// WxAmount always receives USD and converts it to CNY
func WxAmount(amount decimal.Decimal, rate decimal.Decimal) int64 {
	return amount.
		Mul(rate).
		Mul(decimal.NewFromInt(100)).
		Ceil().
		IntPart()
}

// WxQueryOrder queries the order status
// Called when the payment API times out to confirm the order's real status
// Returns order details including trade_state: SUCCESS (paid) / PAYERROR (payment failed) / USERPAYING (paying), etc.
func WxQueryOrder(ctx context.Context, tradeNo string) (*payments.Transaction, error) {
	if err := InitWechat(); err != nil {
		return nil, err
	}

	svc := jsapi.JsapiApiService{Client: wechatInstance}
	req := jsapi.QueryOrderByOutTradeNoRequest{
		OutTradeNo: core.String(tradeNo),
		Mchid:      core.String(conf.App.WxMch),
	}

	resp, result, err := svc.QueryOrderByOutTradeNo(ctx, req)
	if err != nil {
		log.Warnf("[WeChat] query order error: %v", err)
		return nil, err
	}

	if result != nil && result.Response != nil {
		log.Debugf("[WeChat] query order response status: %d", result.Response.StatusCode)
	}

	log.Debugf("[WeChat] query order result: trade_state=%s, out_trade_no=%s",
		resp.TradeState, resp.OutTradeNo)

	return resp, nil
}

// WxRevokePayment revokes an order payment (uses raw HTTP because the official SDK v3 does not support this API)
// Only called in the extreme case where both payment and order query time out
// After a successful revoke, advise the user to re-initiate payment with a new order number
func WxRevokePayment(ctx context.Context, tradeNo string) (bool, error) {

	// build the revoke request - use the payment API base URL to support the sandbox environment
	apiURL := fmt.Sprintf("%s/v3/directpay/transactions/out-trade-no/%s/reverse", conf.App.WxPayAPIURL, tradeNo)

	reqBody := map[string]string{
		"mchid": conf.App.WxMch,
	}
	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		log.Warnf("[WeChat] marshal revoke request failed: %v", err)
		return false, err
	}

	req, err := http.NewRequestWithContext(ctx, "POST", apiURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")

	// reuse the connection via the global httpClient
	resp, err := httpClient.Do(req)
	if err != nil {
		log.Warnf("[WeChat] revoke payment http error: %v", err)
		return false, err
	}
	defer resp.Body.Close()

	// a successful revoke returns 204 No Content
	if resp.StatusCode == http.StatusNoContent {
		log.Infof("[WeChat] revoke payment success: out_trade_no=%s", tradeNo)
		return true, nil
	}

	// parse the error response
	result := make(map[string]any)
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		log.Warnf("[WeChat] parse revoke response failed: %v, status: %d", err, resp.StatusCode)
		return false, fmt.Errorf("revoke payment failed: invalid response")
	}

	// inspect the result
	errCode, _ := result["err_code"].(string)
	log.Warnf("[WeChat] revoke payment failed: status=%d, err_code=%s", resp.StatusCode, errCode)
	return false, fmt.Errorf("revoke payment failed: %s", errCode)
}

// GetWxPayAPIURL returns the full WeChat Pay API URL, automatically handling the sandbox environment
// Only for payment-related API calls
// Usage example:
//
//	url := GetWxPayAPIURL("/v3/directpay/transactions/out-trade-no/{tradeNo}/reverse")
func GetWxPayAPIURL(path string) string {
	return conf.App.WxPayAPIURL + path
}
