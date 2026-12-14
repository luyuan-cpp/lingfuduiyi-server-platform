package lobby

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/luyuan-cpp/lingfuduiyi-server-platform/go/lf_lobby/internal/payment"
)

func TestPVETemplatesShareCodePersistenceAndAntiFarm(t *testing.T) {
	stateFile := filepath.Join(t.TempDir(), "lobby_pve.json")
	secret := "test-prod-secret-0123456789abcdef0123"
	svc, err := NewService(Config{
		Env:          "dev",
		SharedSecret: secret,
		StateFile:    stateFile,
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	h := svc.Handler()

	// Login host & friend
	tokA, _ := mustLogin(t, h, "pve_host", "steam")
	tokB, _ := mustLogin(t, h, "pve_friend", "wechat_minigame")

	// Save custom PVE template with out-of-range values to verify strict clamping
	createBody := `{"name":"主播极限虚晃局","boss_id":"enemy-05","boss_hp_pct":500,"boss_atk_pct":20,"boss_personality":"feint","feint_rate_pct":90,"enable_free_llm_advisor":true,"enable_spring_easter_egg":true}`
	rr := doHardeningJSONReq(t, h, http.MethodPost, "/api/v1/pve/templates", tokA, createBody, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("save template status=%d body=%s", rr.Code, rr.Body.String())
	}
	var saveResp struct {
		OK        bool              `json:"ok"`
		ShareCode string            `json:"share_code"`
		Template  CustomPVETemplate `json:"template"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &saveResp)
	if len(saveResp.ShareCode) != 6 {
		t.Fatalf("expected 6-char share code, got %q", saveResp.ShareCode)
	}
	if saveResp.Template.BossHPPct != 200 || saveResp.Template.BossAtkPct != 70 || saveResp.Template.FeintRatePct != 50 {
		t.Fatalf("bounds not clamped: %+v", saveResp.Template)
	}

	// Reload service from disk to verify persistence of templates
	svc2, err := NewService(Config{Env: "dev", SharedSecret: secret, StateFile: stateFile})
	if err != nil {
		t.Fatalf("reload NewService: %v", err)
	}
	h2 := svc2.Handler()

	// Friend looks up template by 6-char share code
	rrGet := doHardeningJSONReq(t, h2, http.MethodGet, "/api/v1/pve/templates?code="+saveResp.ShareCode, tokB, "", nil)
	if rrGet.Code != http.StatusOK {
		t.Fatalf("lookup template status=%d body=%s", rrGet.Code, rrGet.Body.String())
	}
	var getResp struct {
		OK             bool               `json:"ok"`
		LookupTemplate *CustomPVETemplate `json:"lookup_template"`
	}
	_ = json.Unmarshal(rrGet.Body.Bytes(), &getResp)
	if getResp.LookupTemplate == nil || getResp.LookupTemplate.ShareCode != saveResp.ShareCode {
		t.Fatalf("lookup mismatch: %+v", getResp)
	}

	// Create room using 6-char share code & verify anti-farm reward cap on settlement
	rrRoom := doHardeningJSONReq(t, h2, http.MethodPost, "/api/v1/rooms/create", tokB, `{"pve_template_code":"`+saveResp.ShareCode+`"}`, nil)
	if rrRoom.Code != http.StatusOK {
		t.Fatalf("create room by code status=%d body=%s", rrRoom.Code, rrRoom.Body.String())
	}
	var roomResp struct {
		OK   bool      `json:"ok"`
		Room LobbyRoom `json:"room"`
	}
	_ = json.Unmarshal(rrRoom.Body.Bytes(), &roomResp)
	if roomResp.Room.CustomPVE == nil || roomResp.Room.CustomPVE.ShareCode != saveResp.ShareCode {
		t.Fatalf("expected room CustomPVE attached, got %+v", roomResp.Room.CustomPVE)
	}

	settleRaw := []byte(`{"room_id":"` + roomResp.Room.RoomID + `","mode":"coop_raid","player_count":1,"turns":4,"players":[{"player_id":"wechat_minigame:pve_friend","won":true,"damage_dealt":40,"cards_played":6}]}`)
	reqSettle := httptest.NewRequest(http.MethodPost, "/api/v1/match/settle", bytes.NewReader(settleRaw))
	reqSettle.Header.Set("Content-Type", "application/json")
	reqSettle.Header.Set("X-LF-Signature", signBytes(secret, settleRaw))
	rrSettle := httptest.NewRecorder()
	h2.ServeHTTP(rrSettle, reqSettle)
	if rrSettle.Code != http.StatusOK {
		t.Fatalf("settle status=%d body=%s", rrSettle.Code, rrSettle.Body.String())
	}
	var sr SettleResponse
	_ = json.Unmarshal(rrSettle.Body.Bytes(), &sr)
	if len(sr.Results) != 1 || sr.Results[0].JadeGranted > CustomPVEMaxJadePerMatch {
		t.Fatalf("expected custom PVE anti-farm cap <= %d jade, got %+v", CustomPVEMaxJadePerMatch, sr.Results)
	}
}

func TestChannelAuthProdNoISBNGateRefundRevokeAndRateLimit(t *testing.T) {
	wxMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		code := r.URL.Query().Get("js_code")
		if code == "valid_wx_code" {
			_ = json.NewEncoder(w).Encode(map[string]any{"openid": "wx_openid_999", "errcode": 0})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"errcode": 40029, "errmsg": "invalid code"})
	}))
	defer wxMock.Close()

	secret := "test-prod-secret-0123456789abcdef0123"
	partnerSecret := "partner-hmac-secret-test-2026"
	svc, err := NewService(Config{
		Env:                "production",
		SharedSecret:       secret,
		ChinaNoISBNHideIAP: true,
		AuthConfig: AuthConfig{
			Mode:               "prod",
			WeChatAppID:        "wx_app_1",
			WeChatAppSecret:    "wx_sec_1",
			WeChatAuthEndpoint: wxMock.URL,
		},
		PaymentConfig: payment.Config{
			Env:               "production",
			PartnerHMACSecret: partnerSecret,
		},
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	h := svc.Handler()

	// 1. Prod WeChat auth rejects bad code and accepts valid code
	rrBad := doHardeningJSONReq(t, h, http.MethodPost, "/api/v1/auth/login", "", `{"channel":"wechat_minigame","channel_code":"bad_code"}`, nil)
	if rrBad.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on bad wechat code, got %d", rrBad.Code)
	}
	rrGood := doHardeningJSONReq(t, h, http.MethodPost, "/api/v1/auth/login", "", `{"channel":"wechat_minigame","channel_code":"valid_wx_code","nickname":"小游戏道友"}`, nil)
	if rrGood.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid wechat code, got %d %s", rrGood.Code, rrGood.Body.String())
	}
	var wxProf struct {
		PlayerID string `json:"player_id"`
		Token    string `json:"token"`
	}
	_ = json.Unmarshal(rrGood.Body.Bytes(), &wxProf)
	if wxProf.PlayerID != "wechat_minigame:wx_openid_999" {
		t.Fatalf("unexpected wechat player_id: %q", wxProf.PlayerID)
	}

	// 2. China no-ISBN gate physically hides cash SKUs & ads on domestic minigame and blocks cash purchase
	rrCat := doHardeningJSONReq(t, h, http.MethodGet, "/api/v1/store/catalog", wxProf.Token, "", nil)
	var catResp struct {
		IAPHiddenNoISBN    bool `json:"iap_hidden_no_isbn"`
		RewardedAdsEnabled bool `json:"rewarded_ads_enabled"`
		Items              []struct {
			PriceCents int `json:"price_cents"`
		} `json:"items"`
	}
	_ = json.Unmarshal(rrCat.Body.Bytes(), &catResp)
	if !catResp.IAPHiddenNoISBN || catResp.RewardedAdsEnabled {
		t.Fatalf("expected no-ISBN gate active on wechat_minigame: %+v", catResp)
	}
	for _, it := range catResp.Items {
		if it.PriceCents > 0 {
			t.Fatalf("cash SKU leaked under no-ISBN gate: %+v", it)
		}
	}
	rrBuyBlock := doHardeningJSONReq(t, h, http.MethodPost, "/api/v1/store/purchase", wxProf.Token, `{"item_id":"ad_free_forever_card","currency":"cash","receipt_id":"rc_block"}`, nil)
	if rrBuyBlock.Code != http.StatusForbidden {
		t.Fatalf("expected 403 iap_disabled_no_isbn, got %d %s", rrBuyBlock.Code, rrBuyBlock.Body.String())
	}

	// 3. Steam buyer gifts cosmetic to friend -> HMAC refund_revoke cleanly revokes & unequips item
	tokBuyer, buyerID := mustLogin(t, h, "steam_buyer", "taptap")
	tokRecv, recvID := mustLogin(t, h, "steam_recv", "taptap")
	receiptID := "rc_gift_refund_01"
	sig := payment.SignPartnerReceipt(partnerSecret, receiptID, buyerID, "hero_skin_shen_spring", 1200)
	buyBody := `{"item_id":"hero_skin_shen_spring","currency":"cash","receipt_id":"` + receiptID + `","payment_provider":"taptap","receipt_signature":"` + sig + `","gift_to_player_id":"` + recvID + `"}`
	rrBuy := doHardeningJSONReq(t, h, http.MethodPost, "/api/v1/store/purchase", tokBuyer, buyBody, nil)
	if rrBuy.Code != http.StatusOK {
		t.Fatalf("gift purchase failed: %d %s", rrBuy.Code, rrBuy.Body.String())
	}
	// Recipient equips gifted skin
	rrEq := doHardeningJSONReq(t, h, http.MethodPost, "/api/v1/cosmetics/equip", tokRecv, `{"slot":"hero_skin","item_id":"hero_skin_shen_spring"}`, nil)
	if rrEq.Code != http.StatusOK {
		t.Fatalf("equip failed: %d %s", rrEq.Code, rrEq.Body.String())
	}
	// Signed refund webhook revokes the gifted skin cleanly
	revRaw := []byte(`{"provider":"taptap","receipt_id":"` + receiptID + `","reason":"chargeback"}`)
	reqRev := httptest.NewRequest(http.MethodPost, "/api/v1/store/refund_revoke", bytes.NewReader(revRaw))
	reqRev.Header.Set("Content-Type", "application/json")
	reqRev.Header.Set("X-LF-Signature", signBytes(secret, revRaw))
	rrRev := httptest.NewRecorder()
	h.ServeHTTP(rrRev, reqRev)
	if rrRev.Code != http.StatusOK {
		t.Fatalf("refund_revoke failed: %d %s", rrRev.Code, rrRev.Body.String())
	}
	svc.mu.RLock()
	recvAcc := svc.players[recvID]
	ownedAfter := recvAcc.OwnedItems["hero_skin_shen_spring"]
	revokedMark := recvAcc.RevokedItems["hero_skin_shen_spring"]
	equippedAfter := recvAcc.Equipped.HeroSkin
	svc.mu.RUnlock()
	if ownedAfter || !revokedMark || equippedAfter != "" {
		t.Fatalf("expected item revoked & unequipped: owned=%v revoked=%v eq=%q", ownedAfter, revokedMark, equippedAfter)
	}

	// 4. Rate limiter test on tight bucket
	rlSvc, _ := NewService(Config{Env: "dev", SharedSecret: secret, RateLimitRPS: 0.1, RateLimitBurst: 2})
	rlH := rlSvc.Handler()
	for i := 0; i < 3; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/catalog/cards", nil)
		req.RemoteAddr = "198.51.100.7:12345"
		rr := httptest.NewRecorder()
		rlH.ServeHTTP(rr, req)
		if i == 2 && rr.Code != http.StatusTooManyRequests {
			t.Fatalf("expected 429 rate_limited on 3rd burst request, got %d", rr.Code)
		}
	}
}

func mustLogin(t *testing.T, h http.Handler, accountID, channel string) (string, string) {
	t.Helper()
	rr := doHardeningJSONReq(t, h, http.MethodPost, "/api/v1/auth/login", "", `{"account_id":"`+accountID+`","channel":"`+channel+`"}`, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("login %s failed: %d %s", accountID, rr.Code, rr.Body.String())
	}
	var resp struct {
		PlayerID string `json:"player_id"`
		Token    string `json:"token"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &resp)
	return resp.Token, resp.PlayerID
}

func doHardeningJSONReq(t *testing.T, h http.Handler, method, path, token, body string, hdrs map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range hdrs {
		req.Header.Set(k, v)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}
