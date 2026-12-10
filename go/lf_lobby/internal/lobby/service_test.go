package lobby

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/luyuan-cpp/lingfuduiyi-server-platform/go/lf_lobby/internal/fairplay"
)

func doReq(t *testing.T, h http.Handler, method, path, token string, body any, extraHeaders map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		switch v := body.(type) {
		case []byte:
			buf.Write(v)
		default:
			if err := json.NewEncoder(&buf).Encode(v); err != nil {
				t.Fatalf("encode body: %v", err)
			}
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func loginTestPlayer(t *testing.T, h http.Handler, account, nick, ch string) (string, string) {
	t.Helper()
	rr := doReq(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]any{
		"account_id": account, "nickname": nick, "channel": ch,
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("login %s failed (%d): %s", account, rr.Code, rr.Body.String())
	}
	var out struct {
		PlayerID string `json:"player_id"`
		Token    string `json:"token"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	return out.PlayerID, out.Token
}

func TestFairPlayRedlinesAndDeckValidation(t *testing.T) {
	if err := fairplay.Validate(); err != nil {
		t.Fatalf("fairplay.Validate failed: %v", err)
	}
	// Reject non-collectible card in deck
	bad := append([]string(nil), fairplay.StarterDecks["f01"]...)
	bad[0] = "system-compensation-01"
	if err := fairplay.ValidateDeck("f01", bad); err == nil {
		t.Fatalf("expected non-collectible card to fail deck validation")
	}
	// Reject wrong deck size
	if err := fairplay.ValidateDeck("f01", bad[:29]); err == nil {
		t.Fatalf("expected 29-card deck to fail validation")
	}
}

func TestCORSFairPlayMonetizationAndPersistence(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "state.json")
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	secret := "prod-test-secret-0123456789abcdef"

	svc, err := NewService(Config{
		BattlePublicWSURL: "wss://battle.example.com",
		SharedSecret:      secret,
		StateFile:         statePath,
		NowFunc:           func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	h := svc.Handler()

	// 1. CORS preflight
	opt := doReq(t, h, http.MethodOptions, "/api/v1/store/catalog", "", nil, nil)
	if opt.Code != http.StatusNoContent || opt.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("CORS preflight failed: code=%d origin=%q", opt.Code, opt.Header().Get("Access-Control-Allow-Origin"))
	}

	// 2. Login & versioned cloudsave conflict check
	pid1, tok1 := loginTestPlayer(t, h, "u1", "沈青岚粉丝", "wechat_minigame")
	pid2, tok2 := loginTestPlayer(t, h, "u2", "苏小铃道友", "steam")
	rr := doReq(t, h, http.MethodPost, "/api/v1/cloudsave", tok1, map[string]any{
		"expected_version": 1, "data": `{"deck":"custom"}`,
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("cloudsave v1->v2 failed: %s", rr.Body.String())
	}
	rrConflict := doReq(t, h, http.MethodPost, "/api/v1/cloudsave", tok1, map[string]any{
		"expected_version": 1, "data": `{"stale":true}`,
	}, nil)
	if rrConflict.Code != http.StatusConflict {
		t.Fatalf("expected 409 conflict on stale cloudsave, got %d", rrConflict.Code)
	}

	// 3. Buy permanent ad-free card (idempotent receipt) & verify voluntary ad auto-skip
	buyAdFree := doReq(t, h, http.MethodPost, "/api/v1/store/purchase", tok1, map[string]any{
		"item_id": "ad_free_forever_card", "currency": "cash", "receipt_id": "rcpt_001",
	}, nil)
	if buyAdFree.Code != http.StatusOK {
		t.Fatalf("buy ad_free failed: %s", buyAdFree.Body.String())
	}
	buyDup := doReq(t, h, http.MethodPost, "/api/v1/store/purchase", tok1, map[string]any{
		"item_id": "ad_free_forever_card", "currency": "cash", "receipt_id": "rcpt_001",
	}, nil)
	var dupOut struct{ Idempotent bool `json:"idempotent"` }
	_ = json.Unmarshal(buyDup.Body.Bytes(), &dupOut)
	if !dupOut.Idempotent {
		t.Fatalf("expected idempotent duplicate receipt response")
	}
	adClaim := doReq(t, h, http.MethodPost, "/api/v1/ads/reward", tok1, map[string]any{
		"placement_id": "post_match_jade_double", "user_opt_in": true,
	}, nil)
	var adOut struct {
		AdSkippedByCard bool `json:"ad_skipped_by_card"`
		CombatBonus     int  `json:"combat_bonus"`
	}
	_ = json.Unmarshal(adClaim.Body.Bytes(), &adOut)
	if !adOut.AdSkippedByCard || adOut.CombatBonus != 0 {
		t.Fatalf("expected ad-free skip & 0 combat bonus, got %+v", adOut)
	}

	// 4. Friend gift Spring Fortune board theme & equip -> shared party resonance in 1-5 room!
	gift := doReq(t, h, http.MethodPost, "/api/v1/store/purchase", tok2, map[string]any{
		"item_id": "board_theme_spring_wealth", "currency": "cash", "receipt_id": "rcpt_gift_1", "gift_to_player_id": pid1,
	}, nil)
	if gift.Code != http.StatusOK {
		t.Fatalf("gift failed: %s", gift.Body.String())
	}
	eq := doReq(t, h, http.MethodPost, "/api/v1/cosmetics/equip", tok1, map[string]any{
		"slot": "board_theme", "item_id": "board_theme_spring_wealth",
	}, nil)
	if eq.Code != http.StatusOK {
		t.Fatalf("equip failed: %s", eq.Body.String())
	}
	// Host creates 1-5 room; p2 joins and shares Spring Fortune visual ambiance (combat_bonus=0)
	rmCreate := doReq(t, h, http.MethodPost, "/api/v1/rooms/create", tok1, map[string]any{
		"mode": "coop_raid", "board_id": "board-01",
	}, nil)
	var rmResp struct {
		Room LobbyRoom `json:"room"`
	}
	_ = json.Unmarshal(rmCreate.Body.Bytes(), &rmResp)
	if rmResp.Room.MinPlayers != 1 || rmResp.Room.MaxPlayers != 5 {
		t.Fatalf("expected 1..5 elastic room, got %d..%d", rmResp.Room.MinPlayers, rmResp.Room.MaxPlayers)
	}
	rmJoin := doReq(t, h, http.MethodPost, "/api/v1/rooms/join", tok2, map[string]any{
		"room_code": rmResp.Room.RoomCode,
	}, nil)
	_ = json.Unmarshal(rmJoin.Body.Bytes(), &rmResp)
	if !rmResp.Room.PartyResonance.Active || rmResp.Room.PartyResonance.SharedBoardTheme != "board_theme_spring_wealth" || rmResp.Room.PartyResonance.CombatBonus != 0 {
		t.Fatalf("expected party spring resonance active with 0 combat bonus, got %+v", rmResp.Room.PartyResonance)
	}

	// 5. Unsigned settle MUST be 401; signed settle succeeds & duplicate settle is idempotent
	settleBody, _ := json.Marshal(map[string]any{
		"room_id": rmResp.Room.RoomID, "mode": "coop_raid", "player_count": 2,
		"players": []map[string]any{
			{"player_id": pid1, "won": true, "damage_dealt": 24, "cards_played": 7, "fireworks_used": 2},
			{"player_id": pid2, "won": true, "damage_dealt": 20, "cards_played": 6, "fireworks_used": 1},
		},
	})
	badSig := doReq(t, h, http.MethodPost, "/api/v1/match/settle", "", settleBody, nil)
	if badSig.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unsigned settle, got %d", badSig.Code)
	}
	sig := signBytes(secret, settleBody)
	okSettle := doReq(t, h, http.MethodPost, "/api/v1/match/settle", "", settleBody, map[string]string{"X-LF-Signature": sig})
	if okSettle.Code != http.StatusOK {
		t.Fatalf("signed settle failed: %s", okSettle.Body.String())
	}
	dupSettle := doReq(t, h, http.MethodPost, "/api/v1/match/settle", "", settleBody, map[string]string{"X-LF-Signature": sig})
	var sr SettleResponse
	_ = json.Unmarshal(dupSettle.Body.Bytes(), &sr)
	if !sr.Idempotent {
		t.Fatalf("expected idempotent settle on replay")
	}

	// 6. Restart persistence check: reload from stateFile and verify player data survived
	svc2, err := NewService(Config{SharedSecret: secret, StateFile: statePath, NowFunc: func() time.Time { return now }})
	if err != nil {
		t.Fatalf("reload service: %v", err)
	}
	prof := doReq(t, svc2.Handler(), http.MethodGet, "/api/v1/profile", tok1, nil, nil)
	if prof.Code != http.StatusOK {
		t.Fatalf("profile after restart failed: %s", prof.Body.String())
	}
	var pOut struct {
		AdFreeForever    bool `json:"ad_free_forever"`
		CloudSaveVersion int  `json:"cloud_save_version"`
		MatchesWon       int  `json:"matches_won"`
	}
	_ = json.Unmarshal(prof.Body.Bytes(), &pOut)
	if !pOut.AdFreeForever || pOut.CloudSaveVersion != 2 || pOut.MatchesWon != 1 {
		t.Fatalf("persistence mismatch after restart: %+v", pOut)
	}
}

func TestElastic1To5AtomicSquadMatchmaking(t *testing.T) {
	svc, err := NewService(Config{SharedSecret: "test-secret-0123456789abcdefgh"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	h := svc.Handler()
	p1, t1 := loginTestPlayer(t, h, "s1", "队长", "steam")
	p2, _ := loginTestPlayer(t, h, "s2", "队友2", "steam")
	_, t3 := loginTestPlayer(t, h, "s3", "散人3", "wechat_minigame")
	_, t4 := loginTestPlayer(t, h, "s4", "散人4", "android")
	_, t5 := loginTestPlayer(t, h, "s5", "散人5", "ios")

	// 2-player pre-made atomic squad enqueues for 5-player co-op raid
	r1 := doReq(t, h, http.MethodPost, "/api/v1/match/enqueue", t1, map[string]any{
		"mode": "coop_raid", "target_players": 5, "squad_player_ids": []string{p1, p2},
	}, nil)
	if r1.Code != http.StatusOK {
		t.Fatalf("squad enqueue failed: %s", r1.Body.String())
	}
	// 3 solo players backfill cleanly to 5 without splitting the 2-player squad
	for _, tok := range []string{t3, t4} {
		doReq(t, h, http.MethodPost, "/api/v1/match/enqueue", tok, map[string]any{
			"mode": "coop_raid", "target_players": 5,
		}, nil)
	}
	r5 := doReq(t, h, http.MethodPost, "/api/v1/match/enqueue", t5, map[string]any{
		"mode": "coop_raid", "target_players": 5,
	}, nil)
	var out struct {
		Room *LobbyRoom `json:"room"`
	}
	_ = json.Unmarshal(r5.Body.Bytes(), &out)
	if out.Room == nil || len(out.Room.Members) != 5 {
		t.Fatalf("expected 5-player matched elastic room, got %s", r5.Body.String())
	}
}

func TestSecurityGuardsSSRFDeckBoundsReceiptScopeAndFriendsHistory(t *testing.T) {
	svc, err := NewService(Config{SharedSecret: "test-secret-0123456789abcdefgh"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	h := svc.Handler()
	p1, t1 := loginTestPlayer(t, h, "sec1", "安全测试1", "steam")
	p2, _ := loginTestPlayer(t, h, "sec2", "安全测试2", "steam")

	// 1. SSRF guard: non-loopback or non-settle settle_callback_url must fail with 400
	rc := doReq(t, h, http.MethodPost, "/api/v1/rooms/create", t1, map[string]any{"mode": "coop_raid"}, nil)
	var cr struct {
		Room LobbyRoom `json:"room"`
	}
	_ = json.Unmarshal(rc.Body.Bytes(), &cr)
	badSSRF := doReq(t, h, http.MethodPost, "/api/v1/rooms/start", t1, map[string]any{
		"room_code": cr.Room.RoomCode, "settle_callback_url": "http://169.254.169.254/latest/meta-data",
	}, nil)
	if badSSRF.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 rejecting SSRF settle_callback_url, got %d (%s)", badSSRF.Code, badSSRF.Body.String())
	}
	badTowerSSRF := doReq(t, h, http.MethodPost, "/api/v1/tower/launch_floor", t1, map[string]any{
		"settle_callback_url": "https://attacker.example.com/api/v1/match/settle",
	}, nil)
	if badTowerSSRF.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 rejecting external tower settle_callback_url, got %d", badTowerSSRF.Code)
	}

	// 2. Non-friend chat history must be rejected (403)
	histDenied := doReq(t, h, http.MethodGet, "/api/v1/chat/history?peer_id="+p2, t1, nil, nil)
	if histDenied.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-friend chat history between %s and %s, got %d", p1, p2, histDenied.Code)
	}

	// 3. Saved deck count limit (max 20)
	baseDeck := fairplay.StarterDecks["f01"]
	for i := 0; i < 20; i++ {
		res := doReq(t, h, http.MethodPost, "/api/v1/decks/save", t1, map[string]any{
			"deck_id": fmt.Sprintf("custom_%02d", i), "name": "Deck", "faction": "f01", "card_ids": baseDeck, "set_active": i%2 == 0,
		}, nil)
		if res.Code == http.StatusBadRequest && strings.Contains(res.Body.String(), "deck_limit_reached") {
			return
		}
	}
	t.Fatalf("expected deck_limit_reached once exceeding 20 decks")
}
