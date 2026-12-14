package lobby

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// AuthConfig configures real channel login verification when LF_AUTH_MODE / DAO_AUTH_MODE = "prod".
type AuthConfig struct {
	Mode               string // "sandbox" (default for dev/E2E) or "prod"
	WeChatAppID        string
	WeChatAppSecret    string
	WeChatAuthEndpoint string // default https://api.weixin.qq.com/sns/jscode2session
	DouyinAppID        string
	DouyinAppSecret    string
	DouyinAuthEndpoint string // default https://developer.toutiao.com/api/apps/v2/jscode2session
	SteamWebAPIKey     string
	SteamAppID         string
	SteamAuthEndpoint  string // default https://partner.steam-api.com/ISteamUserAuth/AuthenticateUserTicket/v1/
}

// ReceiptGrantRecord tracks exact recipient & granted items per paid receipt so refund_revoke
// can perform surgical revocation without touching unrelated items.
type ReceiptGrantRecord struct {
	ReceiptID   string    `json:"receipt_id"`
	Provider    string    `json:"provider"`
	BuyerID     string    `json:"buyer_id"`
	RecipientID string    `json:"recipient_id"`
	Items       []string  `json:"items"`
	Revoked     bool      `json:"revoked"`
	RevokedAt   time.Time `json:"revoked_at,omitempty"`
}

type rateBucket struct {
	tokens   float64
	lastTick time.Time
}

func isDomesticMinigameChannel(ch string) bool {
	switch strings.ToLower(strings.TrimSpace(ch)) {
	case "wechat_minigame", "wechat", "douyin_minigame", "douyin",
		"kuaishou_minigame", "kuaishou", "qq_minigame", "bilibili_minigame", "alipay_minigame":
		return true
	}
	return false
}

func (s *Service) isNoISBNHiddenForChannel(channel string) bool {
	return s.cfg.ChinaNoISBNHideIAP && isDomesticMinigameChannel(channel)
}

func requestIP(r *http.Request) string {
	if xf := strings.TrimSpace(r.Header.Get("X-Real-IP")); xf != "" {
		return xf
	}
	if host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr)); err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func (s *Service) allowRateKey(key string) bool {
	if key == "" {
		return true
	}
	rps := s.cfg.RateLimitRPS
	if rps <= 0 {
		rps = 60
	}
	burst := s.cfg.RateLimitBurst
	if burst <= 0 {
		burst = 120
	}
	now := s.nowFn()
	s.rateMu.Lock()
	defer s.rateMu.Unlock()
	b := s.rateBuckets[key]
	if b == nil {
		b = &rateBucket{tokens: burst, lastTick: now}
		s.rateBuckets[key] = b
	}
	elapsed := now.Sub(b.lastTick).Seconds()
	if elapsed > 0 {
		b.tokens += elapsed * rps
		if b.tokens > burst {
			b.tokens = burst
		}
		b.lastTick = now
	}
	if b.tokens < 1.0 {
		return false
	}
	b.tokens -= 1.0
	return true
}

func (s *Service) withRateLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" && r.Method != http.MethodOptions {
			ip := requestIP(r)
			if !s.allowRateKey("ip:" + ip) {
				log.Printf("AUDIT lobby_rate_limited ip=%s path=%s", ip, r.URL.Path)
				writeErr(w, http.StatusTooManyRequests, "rate_limited", "too many requests")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// verifyChannelAuth resolves the authoritative channel account ID when AuthConfig.Mode == "prod".
func (s *Service) verifyChannelAuth(ctx context.Context, channel, fallbackAccountID, channelCode string) (string, error) {
	if !strings.EqualFold(strings.TrimSpace(s.cfg.AuthConfig.Mode), "prod") {
		return fallbackAccountID, nil
	}
	ch := strings.ToLower(strings.TrimSpace(channel))
	code := strings.TrimSpace(channelCode)
	switch ch {
	case "wechat_minigame", "wechat":
		if code == "" {
			return "", errors.New("wechat prod auth requires channel_code")
		}
		if s.cfg.AuthConfig.WeChatAppID == "" || s.cfg.AuthConfig.WeChatAppSecret == "" {
			return "", errors.New("wechat auth credentials not configured")
		}
		ep := s.cfg.AuthConfig.WeChatAuthEndpoint
		if ep == "" {
			ep = "https://api.weixin.qq.com/sns/jscode2session"
		}
		q := url.Values{
			"appid":      {s.cfg.AuthConfig.WeChatAppID},
			"secret":     {s.cfg.AuthConfig.WeChatAppSecret},
			"js_code":    {code},
			"grant_type": {"authorization_code"},
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ep+"?"+q.Encode(), nil)
		if err != nil {
			return "", err
		}
		resp, err := s.httpClient.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		var out struct {
			OpenID  string `json:"openid"`
			ErrCode int    `json:"errcode"`
			ErrMsg  string `json:"errmsg"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<10)).Decode(&out); err != nil {
			return "", err
		}
		if out.ErrCode != 0 || strings.TrimSpace(out.OpenID) == "" {
			return "", fmt.Errorf("wechat auth failed (%d): %s", out.ErrCode, out.ErrMsg)
		}
		return out.OpenID, nil

	case "douyin_minigame", "douyin":
		if code == "" {
			return "", errors.New("douyin prod auth requires channel_code")
		}
		if s.cfg.AuthConfig.DouyinAppID == "" || s.cfg.AuthConfig.DouyinAppSecret == "" {
			return "", errors.New("douyin auth credentials not configured")
		}
		ep := s.cfg.AuthConfig.DouyinAuthEndpoint
		if ep == "" {
			ep = "https://developer.toutiao.com/api/apps/v2/jscode2session"
		}
		payload, _ := json.Marshal(map[string]string{
			"appid":  s.cfg.AuthConfig.DouyinAppID,
			"secret": s.cfg.AuthConfig.DouyinAppSecret,
			"code":   code,
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep, strings.NewReader(string(payload)))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := s.httpClient.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		var out struct {
			ErrNo int `json:"err_no"`
			Data  struct {
				OpenID string `json:"openid"`
			} `json:"data"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<10)).Decode(&out); err != nil {
			return "", err
		}
		if out.ErrNo != 0 || strings.TrimSpace(out.Data.OpenID) == "" {
			return "", fmt.Errorf("douyin auth failed (%d)", out.ErrNo)
		}
		return out.Data.OpenID, nil

	case "steam":
		if code == "" {
			return "", errors.New("steam prod auth requires channel_code ticket")
		}
		if s.cfg.AuthConfig.SteamWebAPIKey == "" || s.cfg.AuthConfig.SteamAppID == "" {
			return "", errors.New("steam auth credentials not configured")
		}
		ep := s.cfg.AuthConfig.SteamAuthEndpoint
		if ep == "" {
			ep = "https://partner.steam-api.com/ISteamUserAuth/AuthenticateUserTicket/v1/"
		}
		q := url.Values{
			"key":    {s.cfg.AuthConfig.SteamWebAPIKey},
			"appid":  {s.cfg.AuthConfig.SteamAppID},
			"ticket": {code},
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ep+"?"+q.Encode(), nil)
		if err != nil {
			return "", err
		}
		resp, err := s.httpClient.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		var out struct {
			Response struct {
				Params struct {
					Result  string `json:"result"`
					SteamID string `json:"steamid"`
				} `json:"params"`
			} `json:"response"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<10)).Decode(&out); err != nil {
			return "", err
		}
		if !strings.EqualFold(out.Response.Params.Result, "OK") || strings.TrimSpace(out.Response.Params.SteamID) == "" {
			return "", errors.New("steam auth ticket rejected")
		}
		return out.Response.Params.SteamID, nil

	default:
		if fallbackAccountID == "" {
			return "", errors.New("account_id required in prod auth mode")
		}
		return fallbackAccountID, nil
	}
}

// handleStoreRefundRevoke is an HMAC-signed webhook endpoint that cleanly revokes
// refunded cash/gift cosmetic purchases without affecting any other player items.
func (s *Service) handleStoreRefundRevoke(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "read_failed", err.Error())
		return
	}
	if !verifySignature(s.cfg.SharedSecret, raw, r.Header.Get("X-LF-Signature")) {
		log.Printf("AUDIT refund_revoke_bad_sig ip=%s", requestIP(r))
		writeErr(w, http.StatusUnauthorized, "invalid_signature", "missing or invalid X-LF-Signature")
		return
	}
	var req struct {
		Provider  string `json:"provider"`
		ReceiptID string `json:"receipt_id"`
		Reason    string `json:"reason"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	receiptID := strings.TrimSpace(req.ReceiptID)
	if receiptID == "" {
		writeErr(w, http.StatusBadRequest, "missing_receipt_id", "receipt_id required")
		return
	}
	prov := strings.ToLower(strings.TrimSpace(req.Provider))

	s.mu.Lock()
	var rec *ReceiptGrantRecord
	if prov != "" {
		rec = s.receiptGrants[prov+"|"+receiptID]
	}
	if rec == nil {
		for _, cand := range s.receiptGrants {
			if cand.ReceiptID == receiptID {
				rec = cand
				break
			}
		}
	}
	if rec == nil {
		s.mu.Unlock()
		writeErr(w, http.StatusNotFound, "receipt_not_found", "receipt record not found")
		return
	}
	if rec.Revoked {
		items := append([]string(nil), rec.Items...)
		recipientID := rec.RecipientID
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "idempotent": true, "receipt_id": receiptID, "recipient_id": recipientID, "revoked_items": items,
		})
		return
	}

	now := s.nowFn()
	rec.Revoked = true
	rec.RevokedAt = now
	if target := s.players[rec.RecipientID]; target != nil {
		target.ensureMaps()
		for _, itemID := range rec.Items {
			delete(target.OwnedItems, itemID)
			target.RevokedItems[itemID] = true
			if itemID == "ad_free_forever_card" {
				target.AdFreeForever = false
			}
			clearEquippedIfMatches(&target.Equipped, itemID)
		}
	}
	items := append([]string(nil), rec.Items...)
	recipientID := rec.RecipientID
	buyerID := rec.BuyerID
	s.mu.Unlock()

	log.Printf("AUDIT refund_revoked receipt=%s provider=%s buyer=%s recipient=%s items=%v reason=%q",
		receiptID, rec.Provider, buyerID, recipientID, items, req.Reason)
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"idempotent":    false,
		"receipt_id":    receiptID,
		"buyer_id":      buyerID,
		"recipient_id":  recipientID,
		"revoked_items": items,
	})
}

func clearEquippedIfMatches(eq *EquippedCosmetics, itemID string) {
	if eq.BoardTheme == itemID {
		eq.BoardTheme = ""
	}
	if eq.HeroSkin == itemID {
		eq.HeroSkin = ""
	}
	if eq.FXSkin == itemID {
		eq.FXSkin = ""
	}
	if eq.CardBack == itemID {
		eq.CardBack = ""
	}
	if eq.CardFrame == itemID {
		eq.CardFrame = ""
	}
	if eq.Finisher == itemID {
		eq.Finisher = ""
	}
	if eq.TablePet == itemID {
		eq.TablePet = ""
	}
	if eq.ShareFrame == itemID {
		eq.ShareFrame = ""
	}
	if eq.Banner == itemID {
		eq.Banner = ""
	}
	if eq.MVPPose == itemID {
		eq.MVPPose = ""
	}
	if eq.Frame == itemID {
		eq.Frame = ""
	}
	if eq.ChatBubble == itemID {
		eq.ChatBubble = ""
	}
	if eq.EmotePack == itemID {
		eq.EmotePack = ""
	}
}
