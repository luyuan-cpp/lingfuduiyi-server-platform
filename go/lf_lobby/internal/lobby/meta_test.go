package lobby

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func doJSONReq(t *testing.T, h http.Handler, method, path, token string, body any, extraHeaders map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Reader
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
		buf = *bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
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

func TestWuxingTowerFull10FloorsAndPersistence(t *testing.T) {
	dir := t.TempDir()
	stateFile := filepath.Join(dir, "lobby_state.json")
	fixedNow := time.Date(2026, 2, 18, 12, 0, 0, 0, time.UTC)
	svc, err := NewService(Config{SharedSecret: "test-secret-meta", StateFile: stateFile, NowFunc: func() time.Time { return fixedNow }})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	h := svc.Handler()

	// Login
	rr := doJSONReq(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]any{"account_id": "tower1", "nickname": "爬塔剑仙", "channel": "steam"}, nil)
	if rr.Code != 200 {
		t.Fatalf("login failed: %d %s", rr.Code, rr.Body.String())
	}
	var prof struct {
		PlayerID string `json:"player_id"`
		Token    string `json:"token"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &prof)

	// Start run
	rr = doJSONReq(t, h, http.MethodPost, "/api/v1/tower/start", prof.Token, map[string]any{}, nil)
	if rr.Code != 200 {
		t.Fatalf("tower start failed: %d %s", rr.Code, rr.Body.String())
	}

	// Climb all 10 floors via authoritative launch + signed settle + 3-choice sigil pick
	for floor := 1; floor <= 10; floor++ {
		rr = doJSONReq(t, h, http.MethodPost, "/api/v1/tower/launch_floor", prof.Token, map[string]any{}, nil)
		if rr.Code != 200 {
			t.Fatalf("floor %d launch failed: %d %s", floor, rr.Code, rr.Body.String())
		}
		var launched struct {
			Room struct {
				RoomID          string `json:"room_id"`
				TowerFloor      int    `json:"tower_floor"`
				TowerRunID      int    `json:"tower_run_id"`
				TowerWeekBucket int    `json:"tower_week_bucket"`
			} `json:"room"`
		}
		_ = json.Unmarshal(rr.Body.Bytes(), &launched)
		if launched.Room.TowerFloor != floor {
			t.Fatalf("expected floor %d, got %d", floor, launched.Room.TowerFloor)
		}

		// Settle win from battle server
		settleBody := map[string]any{
			"room_id":           launched.Room.RoomID,
			"mode":              "wuxing_tower",
			"player_count":      1,
			"turns":             3,
			"tower_floor":       launched.Room.TowerFloor,
			"tower_run_id":      launched.Room.TowerRunID,
			"tower_week_bucket": launched.Room.TowerWeekBucket,
			"players": []map[string]any{
				{"player_id": prof.PlayerID, "won": true, "damage_dealt": 30, "cards_played": 5},
			},
		}
		raw, _ := json.Marshal(settleBody)
		sig := signBytes("test-secret-meta", raw)
		rr = doJSONReq(t, h, http.MethodPost, "/api/v1/match/settle", "", settleBody, map[string]string{"X-LF-Signature": sig})
		if rr.Code != 200 {
			t.Fatalf("floor %d settle failed: %d %s", floor, rr.Code, rr.Body.String())
		}

		if floor < 10 {
			// Launching next floor before picking sigil MUST be blocked (409)
			blocked := doJSONReq(t, h, http.MethodPost, "/api/v1/tower/launch_floor", prof.Token, map[string]any{}, nil)
			if blocked.Code != http.StatusConflict {
				t.Fatalf("floor %d expected 409 before picking sigil, got %d", floor, blocked.Code)
			}
			// Fetch pending 3 offers and pick the first
			st := doJSONReq(t, h, http.MethodGet, "/api/v1/tower/state", prof.Token, nil, nil)
			var stResp struct {
				Tower TowerProgress `json:"tower"`
			}
			_ = json.Unmarshal(st.Body.Bytes(), &stResp)
			if len(stResp.Tower.PendingOfferSigilIDs) != 3 {
				t.Fatalf("floor %d expected 3 sigil offers, got %v", floor, stResp.Tower.PendingOfferSigilIDs)
			}
			pick := doJSONReq(t, h, http.MethodPost, "/api/v1/tower/pick_sigil", prof.Token, map[string]any{"sigil_id": stResp.Tower.PendingOfferSigilIDs[0]}, nil)
			if pick.Code != 200 {
				t.Fatalf("floor %d pick sigil failed: %d %s", floor, pick.Code, pick.Body.String())
			}
		}
	}

	// Verify 10-floor bitmask == 1023 & leaderboard has our 30-turn clear
	lb := doJSONReq(t, h, http.MethodGet, "/api/v1/tower/leaderboard", prof.Token, nil, nil)
	var lbResp struct {
		Entries []TowerLeaderboardEntry `json:"entries"`
	}
	_ = json.Unmarshal(lb.Body.Bytes(), &lbResp)
	if len(lbResp.Entries) != 1 || lbResp.Entries[0].TotalTurns != 30 {
		t.Fatalf("expected 1 leaderboard entry with 30 turns, got %+v", lbResp.Entries)
	}

	// Restarting a fresh run clears all 9 run-only sigils (0 permanent spillover!)
	rst := doJSONReq(t, h, http.MethodPost, "/api/v1/tower/start", prof.Token, map[string]any{}, nil)
	var rstResp struct {
		Tower TowerProgress `json:"tower"`
	}
	_ = json.Unmarshal(rst.Body.Bytes(), &rstResp)
	if len(rstResp.Tower.ActiveSigilIDs) != 0 || rstResp.Tower.WeeklyClearedMask != 1023 {
		t.Fatalf("restart must clear active sigils while preserving weekly mask 1023, got %+v", rstResp.Tower)
	}

	// Reload from disk and verify leaderboard survived!
	svc2, err := NewService(Config{SharedSecret: "test-secret-meta", StateFile: stateFile, NowFunc: func() time.Time { return fixedNow }})
	if err != nil {
		t.Fatalf("reload NewService: %v", err)
	}
	lb2 := doJSONReq(t, svc2.Handler(), http.MethodGet, "/api/v1/tower/leaderboard", prof.Token, nil, nil)
	var lbResp2 struct {
		Entries []TowerLeaderboardEntry `json:"entries"`
	}
	_ = json.Unmarshal(lb2.Body.Bytes(), &lbResp2)
	if len(lbResp2.Entries) != 1 || lbResp2.Entries[0].PlayerID != prof.PlayerID {
		t.Fatalf("tower leaderboard failed to survive persistence reload: %+v", lbResp2.Entries)
	}
}

func TestSocialMailFreePacksTutorialAndRank(t *testing.T) {
	dir := t.TempDir()
	stateFile := filepath.Join(dir, "meta_state.json")
	svc, err := NewService(Config{SharedSecret: "test-secret-social", StateFile: stateFile})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	h := svc.Handler()

	// Login player A & B
	var pA, pB struct {
		PlayerID           string `json:"player_id"`
		Token              string `json:"token"`
		UnclaimedMailCount int    `json:"unclaimed_mail_count"`
	}
	rrA := doJSONReq(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]any{"account_id": "alice", "nickname": "青岚剑仙", "channel": "steam"}, nil)
	_ = json.Unmarshal(rrA.Body.Bytes(), &pA)
	rrB := doJSONReq(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]any{"account_id": "bob", "nickname": "小铃符师", "channel": "wechat_minigame"}, nil)
	_ = json.Unmarshal(rrB.Body.Bytes(), &pB)
	if pA.UnclaimedMailCount < 2 {
		t.Fatalf("expected seeded welcome mails, got %d", pA.UnclaimedMailCount)
	}

	// Claim welcome mail (idempotent!)
	cl1 := doJSONReq(t, h, http.MethodPost, "/api/v1/mail/claim", pA.Token, map[string]any{"mail_id": "all"}, nil)
	var clResp struct {
		PacksAdded int `json:"packs_added"`
		FreePacks  int `json:"free_packs"`
	}
	_ = json.Unmarshal(cl1.Body.Bytes(), &clResp)
	if clResp.PacksAdded != 3 || clResp.FreePacks != 3 {
		t.Fatalf("expected 3 welcome free packs, got %+v", clResp)
	}
	cl2 := doJSONReq(t, h, http.MethodPost, "/api/v1/mail/claim", pA.Token, map[string]any{"mail_id": "all"}, nil)
	var clResp2 struct{ ClaimedCount int `json:"claimed_count"` }
	_ = json.Unmarshal(cl2.Body.Bytes(), &clResp2)
	if clResp2.ClaimedCount != 0 {
		t.Fatalf("mail claim must be idempotent, got %d", clResp2.ClaimedCount)
	}

	// Open 1 free pack (never paid gacha, auto-disenchants surplus copies!)
	pk := doJSONReq(t, h, http.MethodPost, "/api/v1/packs/open", pA.Token, map[string]any{"pack_style": "pack-01"}, nil)
	if pk.Code != 200 {
		t.Fatalf("pack open failed: %d %s", pk.Code, pk.Body.String())
	}
	var pkResp struct {
		PaidGacha     bool               `json:"paid_gacha"`
		CombatBonus   int                `json:"combat_bonus"`
		RevealedCards []RevealedPackCard `json:"revealed_cards"`
		SurplusDust   int                `json:"surplus_dust"`
		FreePacksLeft int                `json:"free_packs_left"`
	}
	_ = json.Unmarshal(pk.Body.Bytes(), &pkResp)
	if pkResp.PaidGacha || pkResp.CombatBonus != 0 || len(pkResp.RevealedCards) != 5 || pkResp.FreePacksLeft != 2 || pkResp.SurplusDust <= 0 {
		t.Fatalf("unexpected pack open response: %+v", pkResp)
	}

	// Tutorial stages 1..6 (idempotent)
	for st := 1; st <= 6; st++ {
		tr := doJSONReq(t, h, http.MethodPost, "/api/v1/tutorial/complete", pA.Token, map[string]any{"stage": st}, nil)
		if tr.Code != 200 {
			t.Fatalf("tutorial stage %d failed: %d", st, tr.Code)
		}
	}
	trDup := doJSONReq(t, h, http.MethodPost, "/api/v1/tutorial/complete", pA.Token, map[string]any{"stage": 1}, nil)
	var dupResp struct {
		AlreadyCompleted bool `json:"already_completed"`
		ClearedMask      int  `json:"cleared_mask"`
	}
	_ = json.Unmarshal(trDup.Body.Bytes(), &dupResp)
	if !dupResp.AlreadyCompleted || dupResp.ClearedMask != 63 {
		t.Fatalf("expected idempotent stage 1 & mask 63, got %+v", dupResp)
	}

	// Chat before friendship must be forbidden (403)
	chatBlocked := doJSONReq(t, h, http.MethodPost, "/api/v1/chat/send", pA.Token, map[string]any{"to_player_id": pB.PlayerID, "content": "hi"}, nil)
	if chatBlocked.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-friend chat, got %d", chatBlocked.Code)
	}

	// Friend request -> accept -> chat -> friendly duel invite
	fr := doJSONReq(t, h, http.MethodPost, "/api/v1/friends/request", pA.Token, map[string]any{"target_player_id": pB.PlayerID}, nil)
	var frResp struct {
		Request FriendRequest `json:"request"`
	}
	_ = json.Unmarshal(fr.Body.Bytes(), &frResp)
	acc := doJSONReq(t, h, http.MethodPost, "/api/v1/friends/respond", pB.Token, map[string]any{"request_id": frResp.Request.RequestID, "accept": true}, nil)
	if acc.Code != 200 {
		t.Fatalf("friend accept failed: %d", acc.Code)
	}
	cs := doJSONReq(t, h, http.MethodPost, "/api/v1/chat/send", pA.Token, map[string]any{"to_player_id": pB.PlayerID, "content": "道友切磋一局？"}, nil)
	if cs.Code != 200 {
		t.Fatalf("friend chat failed: %d %s", cs.Code, cs.Body.String())
	}
	inv := doJSONReq(t, h, http.MethodPost, "/api/v1/friends/invite_duel", pA.Token, map[string]any{"to_player_id": pB.PlayerID, "mode": "duel_pvp"}, nil)
	if inv.Code != 200 {
		t.Fatalf("duel invite failed: %d %s", inv.Code, inv.Body.String())
	}
	hist := doJSONReq(t, h, http.MethodGet, fmt.Sprintf("/api/v1/chat/history?peer_id=%s", pA.PlayerID), pB.Token, nil, nil)
	var histResp struct {
		Messages []ChatMessage `json:"messages"`
	}
	_ = json.Unmarshal(hist.Body.Bytes(), &histResp)
	if len(histResp.Messages) != 2 {
		t.Fatalf("expected 2 messages (chat + duel invite), got %d", len(histResp.Messages))
	}

	// Ranked duel_pvp settle updates Elo (+24 / -16), unranked stance_shift does NOT
	pvpSettle := map[string]any{
		"room_id": "rm_ranked_1", "mode": "duel_pvp", "player_count": 2,
		"players": []map[string]any{
			{"player_id": pA.PlayerID, "won": true, "damage_dealt": 30},
			{"player_id": pB.PlayerID, "won": false, "damage_dealt": 12},
		},
	}
	rawPvp, _ := json.Marshal(pvpSettle)
	rrS := doJSONReq(t, h, http.MethodPost, "/api/v1/match/settle", "", pvpSettle, map[string]string{"X-LF-Signature": signBytes("test-secret-social", rawPvp)})
	if rrS.Code != 200 {
		t.Fatalf("ranked settle failed: %d", rrS.Code)
	}
	unrankedSettle := map[string]any{
		"room_id": "rm_unranked_1", "mode": "stance_shift", "player_count": 2,
		"players": []map[string]any{
			{"player_id": pA.PlayerID, "won": false},
			{"player_id": pB.PlayerID, "won": true},
		},
	}
	rawUnr, _ := json.Marshal(unrankedSettle)
	_ = doJSONReq(t, h, http.MethodPost, "/api/v1/match/settle", "", unrankedSettle, map[string]string{"X-LF-Signature": signBytes("test-secret-social", rawUnr)})

	rk := doJSONReq(t, h, http.MethodGet, "/api/v1/rank/leaderboard", pA.Token, nil, nil)
	var rkResp struct {
		Entries []RankLeaderboardEntry `json:"entries"`
	}
	_ = json.Unmarshal(rk.Body.Bytes(), &rkResp)
	if len(rkResp.Entries) != 2 || rkResp.Entries[0].PlayerID != pA.PlayerID || rkResp.Entries[0].Rating != 1224 || rkResp.Entries[1].Rating != 1184 {
		t.Fatalf("expected Alice 1224 & Bob 1184 (unranked unaffected), got %+v", rkResp.Entries)
	}
}
