package lobby

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
)

func doJSON(t *testing.T, h http.Handler, method, path, token string, body any, extraHeaders map[string]string) map[string]any {
	t.Helper()
	rec := doReq(t, h, method, path, token, body, extraHeaders)
	if rec.Code >= 300 {
		t.Fatalf("%s %s failed (%d): %s", method, path, rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("unmarshal %s %s failed: %v (body=%s)", method, path, err, rec.Body.String())
	}
	return out
}

func TestDraftArenaGhostPoolAndPersistence(t *testing.T) {
	stateFile := filepath.Join(t.TempDir(), "lobby_extended.json")
	secret := "extended-test-secret-0123456789abcdef"
	svc, err := NewService(Config{
		Env:               "dev",
		SharedSecret:      secret,
		StateFile:         stateFile,
		BattlePublicWSURL: "ws://127.0.0.1:19400",
	})
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	h := svc.Handler()

	// Login Player 1 (async_ghost) and Player 2 (draft_ghost)
	p1Login := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]any{"account_id": "gh_p1", "nickname": "青城老道", "channel": "steam"}, nil)
	tok1 := p1Login["token"].(string)
	pid1 := p1Login["player_id"].(string)

	p2Login := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]any{"account_id": "gh_p2", "nickname": "试剑新秀", "channel": "wechat"}, nil)
	tok2 := p2Login["token"].(string)
	pid2 := p2Login["player_id"].(string)

	// Player 1 launches async_ghost to seed a real-player snapshot at win tier 0
	st1 := doJSON(t, h, http.MethodPost, "/api/v1/draft/start", tok1, map[string]any{"mode": "async_ghost", "faction": "f01"}, nil)
	if !st1["ok"].(bool) {
		t.Fatalf("async_ghost start failed: %+v", st1)
	}
	lb1 := doJSON(t, h, http.MethodPost, "/api/v1/draft/launch_battle", tok1, map[string]any{}, nil)
	if !lb1["ok"].(bool) {
		t.Fatalf("async_ghost launch failed: %+v", lb1)
	}

	// Player 2 runs 15 rounds of 3-pick-1 draft -> 30-card deck (zero entry fee!)
	st2 := doJSON(t, h, http.MethodPost, "/api/v1/draft/start", tok2, map[string]any{"mode": "draft_ghost", "faction": "f02"}, nil)
	dr2 := st2["draft"].(map[string]any)
	if int(dr2["picks_needed"].(float64)) != DraftPicksTotal {
		t.Fatalf("expected %d picks_needed, got %+v", DraftPicksTotal, dr2)
	}
	offers := dr2["current_offers"].([]any)
	for round := 0; round < DraftPicksTotal; round++ {
		pickResp := doJSON(t, h, http.MethodPost, "/api/v1/draft/pick", tok2, map[string]any{"card_id": offers[0].(string)}, nil)
		dr2 = pickResp["draft"].(map[string]any)
		offers = dr2["current_offers"].([]any)
	}
	if int(dr2["picks_needed"].(float64)) != 0 || len(dr2["picked_card_ids"].([]any)) != 30 {
		t.Fatalf("expected completed 30-card draft deck, got %+v", dr2)
	}

	// Player 2 launches draft_ghost battle -> must match Player 1's real ghost snapshot!
	lb2 := doJSON(t, h, http.MethodPost, "/api/v1/draft/launch_battle", tok2, map[string]any{}, nil)
	ghost := lb2["ghost_opponent"].(map[string]any)
	if ghost["source_player_name"].(string) != "青城老道" {
		t.Fatalf("expected Player 2 to match Player 1's real ghost snapshot, got %+v", ghost)
	}
	roomID := lb2["room"].(map[string]any)["room_id"].(string)
	runID := int(lb2["draft_run_id"].(float64))

	// Settle Player 2 as winner -> Wins increments to 1
	settleBody, _ := json.Marshal(map[string]any{
		"room_id":      roomID,
		"mode":         "draft_ghost",
		"player_count": 1,
		"turns":        6,
		"draft_run_id": runID,
		"players":      []map[string]any{{"player_id": pid2, "won": true, "damage_dealt": 30, "cards_played": 8}},
	})
	_ = doJSON(t, h, http.MethodPost, "/api/v1/match/settle", "", settleBody, map[string]string{
		"X-LF-Signature": signBytes(secret, settleBody),
	})

	// Restart service from persisted file -> pause-anytime run state & ghost pool survive!
	svc2, err := NewService(Config{Env: "dev", SharedSecret: secret, StateFile: stateFile})
	if err != nil {
		t.Fatalf("reload NewService failed: %v", err)
	}
	h2 := svc2.Handler()
	stateAfter := doJSON(t, h2, http.MethodGet, "/api/v1/draft/state", tok2, nil, nil)
	drAfter := stateAfter["draft"].(map[string]any)
	if int(drAfter["wins"].(float64)) != 1 || !drAfter["active"].(bool) {
		t.Fatalf("expected paused draft run with wins=1 after restart, got %+v", drAfter)
	}
	if int(stateAfter["ghost_pool_size"].(float64)) < 2 {
		t.Fatalf("expected persisted ghost_pool_size >= 2, got %+v", stateAfter)
	}
	_ = pid1
}

func TestTowerTrueDeckbuilderCampActions(t *testing.T) {
	secret := "tower-dbg-secret-0123456789abcdef"
	svc, err := NewService(Config{Env: "dev", SharedSecret: secret})
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	h := svc.Handler()

	login := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]any{"account_id": "tw_dbg_1", "nickname": "肉鸽道人"}, nil)
	tok := login["token"].(string)
	pid := login["player_id"].(string)

	st := doJSON(t, h, http.MethodPost, "/api/v1/tower/start", tok, map[string]any{}, nil)
	tw := st["tower"].(map[string]any)
	runDeck := tw["run_deck_card_ids"].([]any)
	if len(runDeck) != TowerStartDeckSize {
		t.Fatalf("expected %d-card lean tower starter deck, got %d", TowerStartDeckSize, len(runDeck))
	}

	// Launch floor 1 and settle victory -> unlocks both sigil offer and deckbuilder camp action!
	lf := doJSON(t, h, http.MethodPost, "/api/v1/tower/launch_floor", tok, map[string]any{}, nil)
	rm := lf["room"].(map[string]any)
	settleBody, _ := json.Marshal(map[string]any{
		"room_id":           rm["room_id"].(string),
		"mode":              "wuxing_tower",
		"player_count":      1,
		"turns":             5,
		"tower_floor":       1,
		"tower_run_id":      int(rm["tower_run_id"].(float64)),
		"tower_week_bucket": int(rm["tower_week_bucket"].(float64)),
		"players":           []map[string]any{{"player_id": pid, "won": true}},
	})
	_ = doJSON(t, h, http.MethodPost, "/api/v1/match/settle", "", settleBody, map[string]string{
		"X-LF-Signature": signBytes(secret, settleBody),
	})

	state := doJSON(t, h, http.MethodGet, "/api/v1/tower/state", tok, nil, nil)
	tw = state["tower"].(map[string]any)
	if !tw["deck_action_available"].(bool) || len(tw["pending_card_offers"].([]any)) != 3 {
		t.Fatalf("expected deckbuilder camp action + 3 card offers after floor clear, got %+v", tw)
	}

	// Refine a card in run deck!
	targetCard := runDeck[0].(string)
	refResp := doJSON(t, h, http.MethodPost, "/api/v1/tower/deck_action", tok, map[string]any{
		"action":  "refine_card",
		"card_id": targetCard,
	}, nil)
	tw = refResp["tower"].(map[string]any)
	refined := tw["refined_card_ids"].([]any)
	if len(refined) != 1 || refined[0].(string) != targetCard || tw["deck_action_available"].(bool) {
		t.Fatalf("unexpected refined tower state: %+v", tw)
	}
}

func TestSocialPvPModesAndPuzzleLabShareCodes(t *testing.T) {
	secret := "puzzle-social-secret-0123456789abcdef"
	svc, err := NewService(Config{Env: "dev", SharedSecret: secret})
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	h := svc.Handler()

	login := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]any{"account_id": "soc_p1", "nickname": "出题宗师"}, nil)
	tok := login["token"].(string)
	pid := login["player_id"].(string)

	// Verify landlord_1v2 (max 3), duo_2v2 (max 4), blitz_sync (max 2) room creation & start
	for mode, wantMax := range map[string]int{"landlord_1v2": 3, "duo_2v2": 4, "blitz_sync": 2} {
		cr := doJSON(t, h, http.MethodPost, "/api/v1/rooms/create", tok, map[string]any{"mode": mode, "board_id": "board-01"}, nil)
		rm := cr["room"].(map[string]any)
		if int(rm["max_players"].(float64)) != wantMax {
			t.Fatalf("mode %s expected max_players=%d, got %+v", mode, wantMax, rm["max_players"])
		}
		st := doJSON(t, h, http.MethodPost, "/api/v1/rooms/start", tok, map[string]any{"room_code": rm["room_code"].(string)}, nil)
		if !st["ok"].(bool) {
			t.Fatalf("mode %s start failed: %+v", mode, st)
		}
	}

	// Verify 6 built-in puzzles list & launch
	pList := doJSON(t, h, http.MethodGet, "/api/v1/puzzles", tok, nil, nil)
	builtins := pList["builtin_puzzles"].([]any)
	if len(builtins) < 6 {
		t.Fatalf("expected >= 6 builtin puzzles, got %d", len(builtins))
	}
	lp := doJSON(t, h, http.MethodPost, "/api/v1/puzzles/launch", tok, map[string]any{"puzzle_id": "puzzle_01"}, nil)
	rmID := lp["room"].(map[string]any)["room_id"].(string)
	settleBody, _ := json.Marshal(map[string]any{
		"room_id":      rmID,
		"mode":         "puzzle_lab",
		"player_count": 1,
		"turns":        1,
		"puzzle_id":    "puzzle_01",
		"players":      []map[string]any{{"player_id": pid, "won": true}},
	})
	_ = doJSON(t, h, http.MethodPost, "/api/v1/match/settle", "", settleBody, map[string]string{
		"X-LF-Signature": signBytes(secret, settleBody),
	})

	// Create custom puzzle -> 6-char share code -> lookup -> launch!
	created := doJSON(t, h, http.MethodPost, "/api/v1/puzzles", tok, map[string]any{
		"title":         "青城自制一回合斩杀",
		"hint":          "两张剑诀直斩",
		"hero_id":       "hero-01",
		"player_hp":     10,
		"player_mana":   3,
		"hand_card_ids": []string{"collectible-f01-spell-01", "collectible-f01-spell-02"},
		"enemy_name":    "自制木人",
		"enemy_hp":      6,
		"turn_limit":    1,
	}, nil)
	shareCode := created["share_code"].(string)
	if len(shareCode) != 6 {
		t.Fatalf("expected 6-char puzzle share_code, got %q", shareCode)
	}
	lookup := doJSON(t, h, http.MethodGet, "/api/v1/puzzles?code="+shareCode, tok, nil, nil)
	if lookup["puzzle"].(map[string]any)["title"].(string) != "青城自制一回合斩杀" {
		t.Fatalf("unexpected puzzle lookup: %+v", lookup)
	}
	launchCustom := doJSON(t, h, http.MethodPost, "/api/v1/puzzles/launch", tok, map[string]any{"share_code": shareCode}, nil)
	if !launchCustom["ok"].(bool) {
		t.Fatalf("custom puzzle launch failed: %+v", launchCustom)
	}
}
