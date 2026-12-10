package payment

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	ErrUnverifiedProductionReceipt = errors.New("production cash purchase requires verified channel payment receipt")
	ErrUnsupportedProvider         = errors.New("unsupported payment provider")
	ErrProviderNotConfigured       = errors.New("payment provider credentials not configured on server")
	ErrInvalidSignature            = errors.New("invalid channel payment receipt signature")
)

type Config struct {
	Env               string // "production" enforces strict receipt verification
	AllowSandbox      bool
	PartnerHMACSecret string
	WeChatPayAppKey   string
	DouyinPaySalt     string
	SteamWebAPIKey    string
	SteamAppID        string
	SteamEndpoint     string
	AppleBundleID     string
	AppleAPIToken     string
	AppleEndpoint     string
	GooglePackageName string
	GoogleOAuthToken  string
	GoogleEndpoint    string
	HTTPClient        *http.Client
}

type VerifyRequest struct {
	Provider         string
	ReceiptID        string
	ReceiptPayload   string // e.g. Google purchaseToken or Apple JWS
	ReceiptSignature string // hex HMAC-SHA256 / SHA-256 signature for WeChat/Douyin/Partner
	PlayerID         string
	ProductID        string
	AmountCents      int
}

type VerifyResult struct {
	Verified        bool   `json:"verified"`
	Provider        string `json:"provider"`
	ChannelOrderID  string `json:"channel_order_id"`
}

type Verifier struct {
	cfg    Config
	client *http.Client
}

func NewVerifier(cfg Config) *Verifier {
	if cfg.SteamEndpoint == "" {
		cfg.SteamEndpoint = "https://partner.steam-api.com"
	}
	if cfg.AppleEndpoint == "" {
		cfg.AppleEndpoint = "https://api.storekit.itunes.apple.com"
	}
	if cfg.GoogleEndpoint == "" {
		cfg.GoogleEndpoint = "https://androidpublisher.googleapis.com"
	}
	cli := cfg.HTTPClient
	if cli == nil {
		cli = &http.Client{Timeout: 8 * time.Second}
	}
	return &Verifier{cfg: cfg, client: cli}
}

func (v *Verifier) IsStrictProduction() bool {
	return strings.EqualFold(strings.TrimSpace(v.cfg.Env), "production") && !v.cfg.AllowSandbox
}

// SignWeChatReceipt produces the canonical HMAC-SHA256 signature for WeChat Midas Pay receipts.
func SignWeChatReceipt(appKey, receiptID, playerID, productID string, amountCents int) string {
	msg := fmt.Sprintf("wechat|%s|%s|%s|%d", receiptID, playerID, productID, amountCents)
	mac := hmac.New(sha256.New, []byte(appKey))
	_, _ = mac.Write([]byte(msg))
	return hex.EncodeToString(mac.Sum(nil))
}

// SignDouyinReceipt produces the canonical salted SHA-256 signature for Douyin BytePay receipts.
func SignDouyinReceipt(salt, receiptID, playerID, productID string, amountCents int) string {
	parts := []string{
		salt,
		receiptID,
		playerID,
		productID,
		strconv.Itoa(amountCents),
	}
	sort.Strings(parts)
	sum := sha256.Sum256([]byte(strings.Join(parts, "&")))
	return hex.EncodeToString(sum[:])
}

// SignPartnerReceipt produces the canonical HMAC-SHA256 signature for TapTap/WeGame/Harmony/Poki/Console partner webhooks.
func SignPartnerReceipt(secret, receiptID, playerID, productID string, amountCents int) string {
	msg := fmt.Sprintf("partner|%s|%s|%s|%d", receiptID, playerID, productID, amountCents)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(msg))
	return hex.EncodeToString(mac.Sum(nil))
}

func (v *Verifier) Verify(ctx context.Context, req VerifyRequest) (VerifyResult, error) {
	prov := strings.ToLower(strings.TrimSpace(req.Provider))
	if prov == "" || prov == "sandbox" {
		if v.IsStrictProduction() {
			return VerifyResult{}, ErrUnverifiedProductionReceipt
		}
		return VerifyResult{Verified: true, Provider: "sandbox", ChannelOrderID: req.ReceiptID}, nil
	}
	if strings.TrimSpace(req.ReceiptID) == "" {
		return VerifyResult{}, errors.New("receipt_id is required for channel verification")
	}

	switch prov {
	case "wechat_minigame", "wechat":
		if v.cfg.WeChatPayAppKey == "" {
			return VerifyResult{}, ErrProviderNotConfigured
		}
		exp := SignWeChatReceipt(v.cfg.WeChatPayAppKey, req.ReceiptID, req.PlayerID, req.ProductID, req.AmountCents)
		if !hmac.Equal([]byte(strings.ToLower(strings.TrimSpace(req.ReceiptSignature))), []byte(exp)) {
			return VerifyResult{}, ErrInvalidSignature
		}
		return VerifyResult{Verified: true, Provider: "wechat_minigame", ChannelOrderID: req.ReceiptID}, nil

	case "douyin_minigame", "douyin":
		if v.cfg.DouyinPaySalt == "" {
			return VerifyResult{}, ErrProviderNotConfigured
		}
		exp := SignDouyinReceipt(v.cfg.DouyinPaySalt, req.ReceiptID, req.PlayerID, req.ProductID, req.AmountCents)
		if !hmac.Equal([]byte(strings.ToLower(strings.TrimSpace(req.ReceiptSignature))), []byte(exp)) {
			return VerifyResult{}, ErrInvalidSignature
		}
		return VerifyResult{Verified: true, Provider: "douyin_minigame", ChannelOrderID: req.ReceiptID}, nil

	case "partner_hmac", "taptap", "wegame", "harmony", "switch":
		if v.cfg.PartnerHMACSecret == "" {
			return VerifyResult{}, ErrProviderNotConfigured
		}
		exp := SignPartnerReceipt(v.cfg.PartnerHMACSecret, req.ReceiptID, req.PlayerID, req.ProductID, req.AmountCents)
		if !hmac.Equal([]byte(strings.ToLower(strings.TrimSpace(req.ReceiptSignature))), []byte(exp)) {
			return VerifyResult{}, ErrInvalidSignature
		}
		return VerifyResult{Verified: true, Provider: prov, ChannelOrderID: req.ReceiptID}, nil

	case "steam":
		return v.verifySteam(ctx, req)

	case "apple", "ios":
		return v.verifyApple(ctx, req)

	case "google", "google_play":
		return v.verifyGoogle(ctx, req)

	default:
		return VerifyResult{}, fmt.Errorf("%w: %s", ErrUnsupportedProvider, prov)
	}
}

func (v *Verifier) verifySteam(ctx context.Context, req VerifyRequest) (VerifyResult, error) {
	if v.cfg.SteamWebAPIKey == "" || v.cfg.SteamAppID == "" {
		return VerifyResult{}, ErrProviderNotConfigured
	}
	u := fmt.Sprintf("%s/ISteamMicroTxn/QueryTxn/v2/?key=%s&appid=%s&orderid=%s",
		strings.TrimRight(v.cfg.SteamEndpoint, "/"),
		url.QueryEscape(v.cfg.SteamWebAPIKey),
		url.QueryEscape(v.cfg.SteamAppID),
		url.QueryEscape(req.ReceiptID),
	)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return VerifyResult{}, err
	}
	resp, err := v.client.Do(httpReq)
	if err != nil {
		return VerifyResult{}, fmt.Errorf("steam microtxn api unreachable: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<18))
	if resp.StatusCode != http.StatusOK {
		return VerifyResult{}, fmt.Errorf("steam microtxn returned %d", resp.StatusCode)
	}
	var parsed struct {
		Response struct {
			Result string `json:"result"`
			Params struct {
				OrderID string `json:"orderid"`
				Status  string `json:"status"`
			} `json:"params"`
		} `json:"response"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return VerifyResult{}, fmt.Errorf("invalid steam response: %w", err)
	}
	if parsed.Response.Result != "OK" || parsed.Response.Params.Status != "Succeeded" {
		return VerifyResult{}, fmt.Errorf("steam transaction not succeeded: result=%s status=%s", parsed.Response.Result, parsed.Response.Params.Status)
	}
	return VerifyResult{Verified: true, Provider: "steam", ChannelOrderID: parsed.Response.Params.OrderID}, nil
}

func (v *Verifier) verifyApple(ctx context.Context, req VerifyRequest) (VerifyResult, error) {
	if v.cfg.AppleBundleID == "" || v.cfg.AppleAPIToken == "" {
		return VerifyResult{}, ErrProviderNotConfigured
	}
	u := fmt.Sprintf("%s/inApps/v1/transactions/%s",
		strings.TrimRight(v.cfg.AppleEndpoint, "/"),
		url.PathEscape(req.ReceiptID),
	)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return VerifyResult{}, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+v.cfg.AppleAPIToken)
	resp, err := v.client.Do(httpReq)
	if err != nil {
		return VerifyResult{}, fmt.Errorf("apple storekit api unreachable: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<18))
	if resp.StatusCode != http.StatusOK {
		return VerifyResult{}, fmt.Errorf("apple storekit returned %d", resp.StatusCode)
	}
	var parsed struct {
		SignedTransactionInfo string `json:"signedTransactionInfo"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || parsed.SignedTransactionInfo == "" {
		return VerifyResult{}, errors.New("apple response missing signedTransactionInfo")
	}
	parts := strings.Split(parsed.SignedTransactionInfo, ".")
	if len(parts) != 3 {
		return VerifyResult{}, errors.New("invalid apple JWS transaction format")
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return VerifyResult{}, fmt.Errorf("invalid apple JWS payload: %w", err)
	}
	var claims struct {
		BundleID      string `json:"bundleId"`
		ProductID     string `json:"productId"`
		TransactionID string `json:"transactionId"`
	}
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return VerifyResult{}, err
	}
	if claims.BundleID != v.cfg.AppleBundleID || (req.ProductID != "" && claims.ProductID != req.ProductID) {
		return VerifyResult{}, fmt.Errorf("apple transaction mismatch: bundle=%s product=%s", claims.BundleID, claims.ProductID)
	}
	return VerifyResult{Verified: true, Provider: "apple", ChannelOrderID: claims.TransactionID}, nil
}

func (v *Verifier) verifyGoogle(ctx context.Context, req VerifyRequest) (VerifyResult, error) {
	if v.cfg.GooglePackageName == "" || v.cfg.GoogleOAuthToken == "" {
		return VerifyResult{}, ErrProviderNotConfigured
	}
	token := strings.TrimSpace(req.ReceiptPayload)
	if token == "" {
		return VerifyResult{}, errors.New("google play receipt_payload (purchaseToken) is required")
	}
	u := fmt.Sprintf("%s/androidpublisher/v3/applications/%s/purchases/products/%s/tokens/%s",
		strings.TrimRight(v.cfg.GoogleEndpoint, "/"),
		url.PathEscape(v.cfg.GooglePackageName),
		url.PathEscape(req.ProductID),
		url.PathEscape(token),
	)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return VerifyResult{}, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+v.cfg.GoogleOAuthToken)
	resp, err := v.client.Do(httpReq)
	if err != nil {
		return VerifyResult{}, fmt.Errorf("google play api unreachable: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<18))
	if resp.StatusCode != http.StatusOK {
		return VerifyResult{}, fmt.Errorf("google play api returned %d", resp.StatusCode)
	}
	var parsed struct {
		PurchaseState int    `json:"purchaseState"` // 0 = Purchased
		OrderID       string `json:"orderId"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return VerifyResult{}, err
	}
	if parsed.PurchaseState != 0 || parsed.OrderID == "" {
		return VerifyResult{}, fmt.Errorf("google purchase not completed: state=%d", parsed.PurchaseState)
	}
	return VerifyResult{Verified: true, Provider: "google", ChannelOrderID: parsed.OrderID}, nil
}
