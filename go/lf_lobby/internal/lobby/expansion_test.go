package lobby

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/luyuan-cpp/lingfuduiyi-server-platform/go/lf_lobby/internal/fairplay"
)

func TestXuanmingLoadoutsLightCardTrialsCelebrationAndGuardrails(t *testing.T) {
	svc, err := NewService(Config{SharedSecret: "test-secret-0123456789abcdefgh"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	h := svc.Handler()

	p1, t1 := loginTestPlayer(t, h, "x1", "剑修队长", "steam")
	p2, t2 := loginTestPlayer(t, h, "x2", "符师队友", "wechat_minigame")
	p3, _ := loginTestPlayer(t, h, "x3", "丹修队友3", "harmony")
	p4, _ := loginTestPlayer(t, h, "x4", "队友4", "ios")

	// 1. 7 free 3-in-1 loadouts (Deck + Dao Seal + Formation)
	rr := doReq(t, h, http.MethodPost, "/api/v1/loadouts/save", t1, map[string]any{
		"slot": 7, "name": "破阵双绝", "deck_id": "starter-f01", "seal_id": "seal_mirror", "formation_id": "form_fire", "activate": true,
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("save loadout slot 7 failed: %s", rr.Body.String())
	}

	// 2. Light Card 90d (0 daily clock-in -> instant jade + 3 weekly cosmetic trials)
	rrTrialDenied := doReq(t, h, http.MethodPost, "/api/v1/trials/start", t1, map[string]any{"item_id": "finisher_gold_toad"}, nil)
	if rrTrialDenied.Code != http.StatusForbidden {
		t.Fatalf("expected 403 trial before Light Card, got %d", rrTrialDenied.Code)
	}
	rrBuyLight := doReq(t, h, http.MethodPost, "/api/v1/store/purchase", t1, map[string]any{
		"item_id": "light_card_90d", "currency": "cash", "receipt_id": "rcpt_light_90",
	}, nil)
	if rrBuyLight.Code != http.StatusOK {
		t.Fatalf("buy light_card_90d failed: %s", rrBuyLight.Body.String())
	}
	rrTrialOK := doReq(t, h, http.MethodPost, "/api/v1/trials/start", t1, map[string]any{"item_id": "finisher_gold_toad"}, nil)
	if rrTrialOK.Code != http.StatusOK {
		t.Fatalf("expected trial to succeed with Light Card: %s", rrTrialOK.Body.String())
	}

	// 3. Equip card_frame + table_pet & trigger table-wide Red-Packet Rain in a room
	doReq(t, h, http.MethodPost, "/api/v1/store/purchase", t1, map[string]any{
		"item_id": "card_frame_spring_foil", "currency": "cash", "receipt_id": "rcpt_cf",
	}, nil)
	doReq(t, h, http.MethodPost, "/api/v1/store/purchase", t1, map[string]any{
		"item_id": "table_pet_gold_toad", "currency": "cash", "receipt_id": "rcpt_pet",
	}, nil)
	if eq := doReq(t, h, http.MethodPost, "/api/v1/cosmetics/equip", t1, map[string]any{"slot": "card_frame", "item_id": "card_frame_spring_foil"}, nil); eq.Code != http.StatusOK {
		t.Fatalf("equip card_frame failed: %s", eq.Body.String())
	}
	if eq := doReq(t, h, http.MethodPost, "/api/v1/cosmetics/equip", t1, map[string]any{"slot": "table_pet", "item_id": "table_pet_gold_toad"}, nil); eq.Code != http.StatusOK {
		t.Fatalf("equip table_pet failed: %s", eq.Body.String())
	}

	rmC := doReq(t, h, http.MethodPost, "/api/v1/rooms/create", t1, map[string]any{"mode": "escort_rescue", "board_id": "board-02"}, nil)
	var rmResp struct{ Room LobbyRoom `json:"room"` }
	_ = json.Unmarshal(rmC.Body.Bytes(), &rmResp)
	doReq(t, h, http.MethodPost, "/api/v1/rooms/join", t2, map[string]any{"room_code": rmResp.Room.RoomCode}, nil)

	cel := doReq(t, h, http.MethodPost, "/api/v1/social/celebrate", t1, map[string]any{
		"room_code": rmResp.Room.RoomCode, "celebration_id": "celebrate_red_packet_rain",
	}, nil)
	if cel.Code != http.StatusOK {
		t.Fatalf("social celebrate failed: %s", cel.Body.String())
	}

	// 4. Xuanming matchmaking guardrail: reject 4-player stack in 5-player competitive table
	r4in5 := doReq(t, h, http.MethodPost, "/api/v1/match/enqueue", t1, map[string]any{
		"mode": "arena_table", "target_players": 5, "squad_player_ids": []string{p1, p2, p3, p4},
	}, nil)
	if r4in5.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 rejecting 4-stack in 5p pvp pool, got %d: %s", r4in5.Code, r4in5.Body.String())
	}

	// 5. Verify 4-volume bookshelf pass Claim-All (tier=0) after earning XP
	svc.mu.Lock()
	svc.players[p1].PassProgressMap[fairplay.PassVolumes[0].ID].XP = 500
	svc.mu.Unlock()
	claimAll := doReq(t, h, http.MethodPost, "/api/v1/pass/claim", t1, map[string]any{
		"volume_id": fairplay.PassVolumes[0].ID, "tier": 0,
	}, nil)
	var cOut struct {
		ClaimedTiers []int `json:"claimed_tiers"`
	}
	_ = json.Unmarshal(claimAll.Body.Bytes(), &cOut)
	if claimAll.Code != http.StatusOK || len(cOut.ClaimedTiers) != 3 {
		t.Fatalf("expected 1-click claim all 3 tiers, got %d: %s", claimAll.Code, claimAll.Body.String())
	}
}
