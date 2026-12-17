package lobby

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/luyuan-cpp/lingfuduiyi-server-platform/go/lf_lobby/internal/fairplay"
)

const (
	DraftPicksTotal     = 15 // 15 rounds × 2 copies = 30-card drafted deck
	DraftTargetWins     = 7
	DraftMaxLosses      = 3
	GhostPoolCapPerTier = 40
	TowerMinDeckSize    = 10
	TowerStartDeckSize  = 16
	MaxCustomPuzzles    = 500
)

// DraftRun tracks a pause-anytime, zero-entry-fee Draft Arena or Async Ghost Mirror run.
type DraftRun struct {
	RunID         int      `json:"run_id"`
	Active        bool     `json:"active"`
	Mode          string   `json:"mode"` // "draft_ghost" or "async_ghost"
	HeroID        string   `json:"hero_id"`
	Faction       string   `json:"faction"`
	PicksNeeded   int      `json:"picks_needed"`
	PickedCardIDs []string `json:"picked_card_ids"`
	CurrentOffers []string `json:"current_offers"`
	Wins          int      `json:"wins"`
	Losses        int      `json:"losses"`
	MaxWins       int      `json:"max_wins"`
	MaxLosses     int      `json:"max_losses"`
	LastRoomID    string   `json:"last_room_id"`
	BestWins      int      `json:"best_wins"`
	RunsCompleted int      `json:"runs_completed"`
}

// GhostSnapshot stores a real player's build at a specific win tier for async mirror matching.
type GhostSnapshot struct {
	SnapshotID  string   `json:"snapshot_id"`
	PlayerID    string   `json:"player_id"`
	Nickname    string   `json:"nickname"`
	HeroID      string   `json:"hero_id"`
	Faction     string   `json:"faction"`
	SealID      string   `json:"seal_id"`
	FormationID string   `json:"formation_id"`
	DeckCardIDs []string `json:"deck_card_ids"`
	WinTier     int      `json:"win_tier"`
	RecordedAt  string   `json:"recorded_at"`
}

// CustomPuzzle stores a player-authored deterministic puzzle with a 6-char share code.
type CustomPuzzle struct {
	PuzzleID           string   `json:"puzzle_id"`
	ShareCode          string   `json:"share_code"`
	Title              string   `json:"title"`
	Hint               string   `json:"hint"`
	BoardID            string   `json:"board_id"`
	HeroID             string   `json:"hero_id"`
	PlayerHP           int      `json:"player_hp"`
	PlayerArmor        int      `json:"player_armor"`
	PlayerMana         int      `json:"player_mana"`
	HandCardIDs        []string `json:"hand_card_ids"`
	PlayerBoardCardIDs []string `json:"player_board_card_ids"`
	EnemyName          string   `json:"enemy_name"`
	EnemyHP            int      `json:"enemy_hp"`
	EnemyShield        int      `json:"enemy_shield"`
	EnemyBoardCardIDs  []string `json:"enemy_board_card_ids"`
	TurnLimit          int      `json:"turn_limit"`
	CreatorPlayerID    string   `json:"creator_player_id"`
	CreatorNickname    string   `json:"creator_nickname"`
	PlaysCount         int      `json:"plays_count"`
	ClearsCount        int      `json:"clears_count"`
	CreatedAt          string   `json:"created_at"`
	CombatBonus        int      `json:"combat_bonus"` // ALWAYS 0
}

type battleGhostOpponent struct {
	Nickname         string   `json:"nickname"`
	SourcePlayerName string   `json:"source_player_name"`
	HeroID           string   `json:"hero_id"`
	Faction          string   `json:"faction"`
	SealID           string   `json:"seal_id"`
	FormationID      string   `json:"formation_id"`
	DeckCardIDs      []string `json:"deck_card_ids"`
	WinTier          int      `json:"win_tier"`
}

type battlePuzzleSpec struct {
	PuzzleID           string   `json:"puzzle_id"`
	ShareCode          string   `json:"share_code"`
	Title              string   `json:"title"`
	Hint               string   `json:"hint"`
	HeroID             string   `json:"hero_id"`
	PlayerHP           int      `json:"player_hp"`
	PlayerArmor        int      `json:"player_armor"`
	PlayerMana         int      `json:"player_mana"`
	HandCardIDs        []string `json:"hand_card_ids"`
	PlayerBoardCardIDs []string `json:"player_board_card_ids"`
	EnemyName          string   `json:"enemy_name"`
	EnemyHP            int      `json:"enemy_hp"`
	EnemyShield        int      `json:"enemy_shield"`
	EnemyBoardCardIDs  []string `json:"enemy_board_card_ids"`
	TurnLimit          int      `json:"turn_limit"`
}

// --- Mode 1 & 2: Draft Arena (3-Pick-1) + Async Ghost Mirror Run ---

func (s *Service) ensureDraftLocked(p *PlayerAccount) *DraftRun {
	if p.Draft == nil {
		p.Draft = &DraftRun{
			Mode:          "draft_ghost",
			HeroID:        "hero-01",
			Faction:       "f01",
			PickedCardIDs: []string{},
			CurrentOffers: []string{},
			MaxWins:       DraftTargetWins,
			MaxLosses:     DraftMaxLosses,
		}
	}
	if p.Draft.PickedCardIDs == nil {
		p.Draft.PickedCardIDs = []string{}
	}
	if p.Draft.CurrentOffers == nil {
		p.Draft.CurrentOffers = []string{}
	}
	if p.Draft.MaxWins <= 0 {
		p.Draft.MaxWins = DraftTargetWins
	}
	if p.Draft.MaxLosses <= 0 {
		p.Draft.MaxLosses = DraftMaxLosses
	}
	return p.Draft
}

func deterministicDraftOffers(playerID string, runID, pickIndex int, faction string) []string {
	pool := make([]fairplay.CardDef, 0, 64)
	for _, c := range fairplay.AllCards {
		if c.Collectible && (c.Faction == faction || c.Faction == "neutral") {
			pool = append(pool, c)
		}
	}
	if len(pool) == 0 {
		return []string{}
	}
	seedBytes := sha256.Sum256([]byte(fmt.Sprintf("draft|%s|%d|%d|%s", playerID, runID, pickIndex, faction)))
	seed := binary.BigEndian.Uint64(seedBytes[:8])
	offers := make([]string, 0, 3)
	for len(offers) < 3 && len(pool) > 0 {
		seed = seed*6364136223846793005 + 1442695040888963407
		idx := int((seed >> 16) % uint64(len(pool)))
		offers = append(offers, pool[idx].ID)
		pool = append(pool[:idx], pool[idx+1:]...)
	}
	return offers
}

func (s *Service) recordGhostSnapshotLocked(p *PlayerAccount, heroID, faction string, deckIDs []string, winTier int, now time.Time) {
	if len(deckIDs) < 10 {
		return
	}
	if winTier < 0 {
		winTier = 0
	}
	if winTier >= DraftTargetWins {
		winTier = DraftTargetWins - 1
	}
	snap := GhostSnapshot{
		SnapshotID:  "gh_" + randomHex(5),
		PlayerID:    p.PlayerID,
		Nickname:    p.Nickname,
		HeroID:      heroID,
		Faction:     faction,
		SealID:      p.ActiveSealID,
		FormationID: p.ActiveFormationID,
		DeckCardIDs: append([]string(nil), deckIDs...),
		WinTier:     winTier,
		RecordedAt:  now.UTC().Format(time.RFC3339),
	}
	list := s.ghostPool[winTier]
	list = append(list, snap)
	if len(list) > GhostPoolCapPerTier {
		list = list[len(list)-GhostPoolCapPerTier:]
	}
	s.ghostPool[winTier] = list
}

func (s *Service) pickGhostOpponentLocked(selfPlayerID string, winTier int, runID int) *battleGhostOpponent {
	// Prefer a real player's ghost at the exact same win tier (excluding self when others exist)
	candidates := s.ghostPool[winTier]
	if len(candidates) == 0 {
		// Check adjacent win tiers before seeded Daoist fallback
		for _, delta := range []int{-1, 1, -2, 2} {
			if list := s.ghostPool[winTier+delta]; len(list) > 0 {
				candidates = list
				break
			}
		}
	}
	others := make([]GhostSnapshot, 0, len(candidates))
	for _, g := range candidates {
		if g.PlayerID != selfPlayerID {
			others = append(others, g)
		}
	}
	chosenPool := others
	if len(chosenPool) == 0 {
		chosenPool = candidates
	}
	if len(chosenPool) > 0 {
		seedBytes := sha256.Sum256([]byte(fmt.Sprintf("ghostpick|%s|%d|%d", selfPlayerID, runID, winTier)))
		idx := int(binary.BigEndian.Uint64(seedBytes[:8]) % uint64(len(chosenPool)))
		g := chosenPool[idx]
		return &battleGhostOpponent{
			Nickname:         fmt.Sprintf("云游镜像·%s(%d胜)", g.Nickname, g.WinTier),
			SourcePlayerName: g.Nickname,
			HeroID:           g.HeroID,
			Faction:          g.Faction,
			SealID:           g.SealID,
			FormationID:      g.FormationID,
			DeckCardIDs:      append([]string(nil), g.DeckCardIDs...),
			WinTier:          g.WinTier,
		}
	}
	// Seeded Daoist fallback when ghost pool is cold
	factions := []string{"f01", "f02", "f03"}
	heroes := []string{"hero-01", "hero-02", "hero-03"}
	names := []string{"青城剑影", "云台符影", "竹海丹影"}
	idx := (winTier + runID) % 3
	return &battleGhostOpponent{
		Nickname:         fmt.Sprintf("云游镜像·%s(%d胜)", names[idx], winTier),
		SourcePlayerName: names[idx],
		HeroID:           heroes[idx],
		Faction:          factions[idx],
		SealID:           fairplay.FreeDaoSeals[idx%len(fairplay.FreeDaoSeals)].ID,
		FormationID:      fairplay.FreeFormations[idx%len(fairplay.FreeFormations)].ID,
		DeckCardIDs:      append([]string(nil), fairplay.StarterDecks[factions[idx]]...),
		WinTier:          winTier,
	}
}

func (s *Service) totalGhostPoolSizeLocked() int {
	total := 0
	for _, list := range s.ghostPool {
		total += len(list)
	}
	return total
}

func (s *Service) handleDraftState(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	p, ok := s.authPlayer(r)
	if !ok {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	dr := *s.ensureDraftLocked(p)
	poolSize := s.totalGhostPoolSizeLocked()
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"draft":           dr,
		"ghost_pool_size": poolSize,
		"entry_fee":       0,
		"combat_bonus":    0,
	})
}

func (s *Service) handleDraftStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		Mode    string `json:"mode"` // "draft_ghost" (default) or "async_ghost"
		Faction string `json:"faction"`
		HeroID  string `json:"hero_id"`
	}
	if err := decodeJSONBody(r, &req, 32<<10); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	mode := strings.TrimSpace(req.Mode)
	if mode != "async_ghost" {
		mode = "draft_ghost"
	}
	faction := strings.TrimSpace(req.Faction)
	heroID := strings.TrimSpace(req.HeroID)
	if faction != "f01" && faction != "f02" && faction != "f03" {
		faction = "f01"
	}
	if heroID == "" {
		switch faction {
		case "f02":
			heroID = "hero-02"
		case "f03":
			heroID = "hero-03"
		default:
			heroID = "hero-01"
		}
	}

	s.mu.Lock()
	p, ok := s.authPlayer(r)
	if !ok {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	dr := s.ensureDraftLocked(p)
	dr.RunID++
	dr.Active = true
	dr.Mode = mode
	dr.HeroID = heroID
	dr.Faction = faction
	dr.Wins = 0
	dr.Losses = 0
	dr.MaxWins = DraftTargetWins
	dr.MaxLosses = DraftMaxLosses
	dr.LastRoomID = ""
	if mode == "draft_ghost" {
		dr.PicksNeeded = DraftPicksTotal
		dr.PickedCardIDs = []string{}
		dr.CurrentOffers = deterministicDraftOffers(p.PlayerID, dr.RunID, 0, faction)
	} else {
		// async_ghost brings player's active deck immediately (zero draft steps required)
		dr.PicksNeeded = 0
		dr.CurrentOffers = []string{}
		deckIDs := fairplay.StarterDecks[faction]
		for _, dk := range p.Decks {
			if dk.DeckID == p.ActiveDeckID {
				deckIDs = dk.CardIDs
				dr.HeroID = dk.HeroID
				dr.Faction = dk.Faction
				break
			}
		}
		dr.PickedCardIDs = append([]string(nil), deckIDs...)
	}
	copyDr := *dr
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"draft":        copyDr,
		"entry_fee":    0,
		"combat_bonus": 0,
	})
}

func (s *Service) handleDraftPick(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		CardID string `json:"card_id"`
	}
	if err := decodeJSONBody(r, &req, 32<<10); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	s.mu.Lock()
	p, ok := s.authPlayer(r)
	if !ok {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	dr := s.ensureDraftLocked(p)
	if !dr.Active || dr.Mode != "draft_ghost" || dr.PicksNeeded <= 0 {
		s.mu.Unlock()
		writeErr(w, http.StatusConflict, "no_pending_draft_pick", "no pending draft pick")
		return
	}
	valid := false
	for _, cid := range dr.CurrentOffers {
		if cid == req.CardID {
			valid = true
			break
		}
	}
	if !valid {
		s.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "card_not_offered", "card_id is not in current 3-pick-1 offer")
		return
	}
	// Each draft pick adds 2 copies -> 15 picks = tight 30-card drafted deck
	dr.PickedCardIDs = append(dr.PickedCardIDs, req.CardID, req.CardID)
	dr.PicksNeeded--
	if dr.PicksNeeded > 0 {
		pickIndex := DraftPicksTotal - dr.PicksNeeded
		dr.CurrentOffers = deterministicDraftOffers(p.PlayerID, dr.RunID, pickIndex, dr.Faction)
	} else {
		dr.CurrentOffers = []string{}
	}
	copyDr := *dr
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"draft":        copyDr,
		"combat_bonus": 0,
	})
}

func (s *Service) handleDraftLaunchBattle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		BoardID           string `json:"board_id"`
		SettleCallbackURL string `json:"settle_callback_url"`
	}
	if err := decodeJSONBody(r, &req, 32<<10); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	cbURL, cbErr := validateSettleCallbackURL(req.SettleCallbackURL, r)
	if cbErr != nil {
		writeErr(w, http.StatusBadRequest, "invalid_settle_callback_url", cbErr.Error())
		return
	}

	s.mu.Lock()
	p, ok := s.authPlayer(r)
	if !ok {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	dr := s.ensureDraftLocked(p)
	if !dr.Active {
		s.mu.Unlock()
		writeErr(w, http.StatusConflict, "no_active_draft_run", "start a draft_ghost or async_ghost run first")
		return
	}
	if dr.PicksNeeded > 0 {
		s.mu.Unlock()
		writeErr(w, http.StatusConflict, "draft_incomplete", fmt.Sprintf("complete %d more draft picks before launching battle", dr.PicksNeeded))
		return
	}
	now := s.nowFn()
	boardID := strings.TrimSpace(req.BoardID)
	if boardID == "" {
		boardID = fmt.Sprintf("board-%02d", (dr.Wins%6)+1)
	}
	// Record player's own build snapshot into the win-tier ghost pool for future players!
	s.recordGhostSnapshotLocked(p, dr.HeroID, dr.Faction, dr.PickedCardIDs, dr.Wins, now)
	ghost := s.pickGhostOpponentLocked(p.PlayerID, dr.Wins, dr.RunID)

	rm, err := s.createRoomLocked(p, dr.Mode, boardID, "", dr.HeroID, p.ActiveDeckID)
	if err != nil {
		s.mu.Unlock()
		writeErr(w, http.StatusInternalServerError, "draft_room_failed", err.Error())
		return
	}
	rm.DraftRunID = dr.RunID
	rm.OverrideDeckCardIDs = append([]string(nil), dr.PickedCardIDs...)
	rm.GhostOpponent = ghost
	dr.LastRoomID = rm.RoomID
	s.mu.Unlock()

	if err := s.startBattleRoom(rm, cbURL); err != nil {
		s.mu.Lock()
		s.deleteRoomLocked(rm)
		s.mu.Unlock()
		writeErr(w, http.StatusBadGateway, "battle_start_failed", err.Error())
		return
	}
	_ = s.SaveSnapshot()
	s.mu.RLock()
	defer s.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"room":           rm,
		"ghost_opponent": ghost,
		"draft_run_id":   rm.DraftRunID,
		"combat_bonus":   0,
	})
}

func (s *Service) applyDraftSettlementLocked(p *PlayerAccount, runID int, won bool) {
	dr := s.ensureDraftLocked(p)
	if !dr.Active || (runID > 0 && dr.RunID != runID) {
		return
	}
	if won {
		dr.Wins++
		if dr.Wins > dr.BestWins {
			dr.BestWins = dr.Wins
		}
		if dr.Wins >= dr.MaxWins {
			dr.Active = false
			dr.RunsCompleted++
			p.FreePacks++
			p.Dust += 120
			p.Jade += 100
		}
	} else {
		dr.Losses++
		if dr.Losses >= dr.MaxLosses {
			dr.Active = false
			dr.RunsCompleted++
			p.Dust += 20 + dr.Wins*15
		}
	}
}

// --- Mode 3: True Deckbuilder Roguelike Camp Actions for 《五行幻境》 ---

func buildTowerStarterDeck(p *PlayerAccount) []string {
	var src []string
	for _, dk := range p.Decks {
		if dk.DeckID == p.ActiveDeckID && len(dk.CardIDs) >= TowerStartDeckSize {
			src = dk.CardIDs
			break
		}
	}
	if len(src) < TowerStartDeckSize {
		src = fairplay.StarterDecks["f01"]
	}
	// Take a lean 16-card core so every add/remove/refine noticeably transforms draw reliability
	out := make([]string, 0, TowerStartDeckSize)
	for i := 0; i < TowerStartDeckSize && i < len(src); i++ {
		out = append(out, src[i])
	}
	return out
}

func deterministicTowerCardOffers(playerID string, weekBucket, runID, floor int, faction string) []string {
	pool := make([]fairplay.CardDef, 0, 64)
	for _, c := range fairplay.AllCards {
		if c.Collectible && (c.Faction == faction || c.Faction == "neutral") {
			pool = append(pool, c)
		}
	}
	seedBytes := sha256.Sum256([]byte(fmt.Sprintf("towercard|%s|%d|%d|%d", playerID, weekBucket, runID, floor)))
	seed := binary.BigEndian.Uint64(seedBytes[:8])
	offers := make([]string, 0, 3)
	for len(offers) < 3 && len(pool) > 0 {
		seed = seed*6364136223846793005 + 1442695040888963407
		idx := int((seed >> 16) % uint64(len(pool)))
		offers = append(offers, pool[idx].ID)
		pool = append(pool[:idx], pool[idx+1:]...)
	}
	return offers
}

func (s *Service) handleTowerDeckAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		Action string `json:"action"` // "add_card", "remove_card", "refine_card", "skip"
		CardID string `json:"card_id"`
	}
	if err := decodeJSONBody(r, &req, 32<<10); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	s.mu.Lock()
	p, ok := s.authPlayer(r)
	if !ok {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	tw := s.syncTowerLocked(p, s.nowFn())
	if !tw.RunActive || !tw.DeckActionAvailable {
		s.mu.Unlock()
		writeErr(w, http.StatusConflict, "no_deck_action_available", "no pending tower deckbuilder camp action")
		return
	}
	if len(tw.RunDeckCardIDs) == 0 {
		tw.RunDeckCardIDs = buildTowerStarterDeck(p)
	}

	switch strings.TrimSpace(req.Action) {
	case "add_card":
		offered := false
		for _, cid := range tw.PendingCardOffers {
			if cid == req.CardID {
				offered = true
				break
			}
		}
		if !offered {
			s.mu.Unlock()
			writeErr(w, http.StatusBadRequest, "card_not_offered", "card_id is not in current 3-card camp offer")
			return
		}
		tw.RunDeckCardIDs = append(tw.RunDeckCardIDs, req.CardID)
	case "remove_card":
		if len(tw.RunDeckCardIDs) <= TowerMinDeckSize {
			s.mu.Unlock()
			writeErr(w, http.StatusConflict, "min_deck_size", fmt.Sprintf("cannot thin tower deck below %d cards", TowerMinDeckSize))
			return
		}
		removed := false
		for i, cid := range tw.RunDeckCardIDs {
			if cid == req.CardID {
				tw.RunDeckCardIDs = append(tw.RunDeckCardIDs[:i], tw.RunDeckCardIDs[i+1:]...)
				tw.RemovedCount++
				removed = true
				break
			}
		}
		if !removed {
			s.mu.Unlock()
			writeErr(w, http.StatusBadRequest, "card_not_in_run_deck", "card_id not found in current tower run deck")
			return
		}
	case "refine_card":
		inDeck := false
		for _, cid := range tw.RunDeckCardIDs {
			if cid == req.CardID {
				inDeck = true
				break
			}
		}
		if !inDeck {
			s.mu.Unlock()
			writeErr(w, http.StatusBadRequest, "card_not_in_run_deck", "card_id not found in current tower run deck")
			return
		}
		already := false
		for _, rid := range tw.RefinedCardIDs {
			if rid == req.CardID {
				already = true
				break
			}
		}
		if !already {
			tw.RefinedCardIDs = append(tw.RefinedCardIDs, req.CardID)
		}
	case "skip":
		// intentionally no-op
	default:
		s.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "invalid_action", "action must be add_card, remove_card, refine_card, or skip")
		return
	}

	tw.DeckActionAvailable = false
	tw.PendingCardOffers = []string{}
	copyTw := *tw
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"tower":        copyTw,
		"combat_bonus": 0,
	})
}

// --- Mode 6: Zero-Stamina Puzzle Lab + 6-Char Share Code Custom Puzzles ---

func (s *Service) handlePuzzles(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		code := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("code")))
		s.mu.RLock()
		p, _ := s.authPlayer(r)
		if code != "" {
			cp, ok := s.customPuzzles[code]
			s.mu.RUnlock()
			if !ok {
				writeErr(w, http.StatusNotFound, "puzzle_not_found", "custom puzzle share code not found")
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "puzzle": cp, "combat_bonus": 0})
			return
		}
		type builtinView struct {
			fairplay.PuzzleDef
			Cleared bool `json:"cleared"`
		}
		builtins := make([]builtinView, 0, len(fairplay.BuiltinPuzzles))
		for _, pz := range fairplay.BuiltinPuzzles {
			cleared := p != nil && p.ClearedPuzzles[pz.PuzzleID]
			builtins = append(builtins, builtinView{PuzzleDef: pz, Cleared: cleared})
		}
		customs := make([]CustomPuzzle, 0, len(s.customPuzzles))
		for _, cp := range s.customPuzzles {
			customs = append(customs, *cp)
		}
		s.mu.RUnlock()
		sort.Slice(customs, func(i, j int) bool {
			if customs[i].CreatedAt != customs[j].CreatedAt {
				return customs[i].CreatedAt > customs[j].CreatedAt
			}
			return customs[i].ShareCode < customs[j].ShareCode
		})
		if len(customs) > 30 {
			customs = customs[:30]
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":               true,
			"builtin_puzzles":  builtins,
			"custom_puzzles":   customs,
			"unlimited_retry":  true,
			"no_stamina_wall":  true,
			"combat_bonus":     0,
		})
	case http.MethodPost:
		var req struct {
			Title              string   `json:"title"`
			Hint               string   `json:"hint"`
			BoardID            string   `json:"board_id"`
			HeroID             string   `json:"hero_id"`
			PlayerHP           int      `json:"player_hp"`
			PlayerArmor        int      `json:"player_armor"`
			PlayerMana         int      `json:"player_mana"`
			HandCardIDs        []string `json:"hand_card_ids"`
			PlayerBoardCardIDs []string `json:"player_board_card_ids"`
			EnemyName          string   `json:"enemy_name"`
			EnemyHP            int      `json:"enemy_hp"`
			EnemyShield        int      `json:"enemy_shield"`
			EnemyBoardCardIDs  []string `json:"enemy_board_card_ids"`
			TurnLimit          int      `json:"turn_limit"`
		}
		if err := decodeJSONBody(r, &req, 32<<10); err != nil {
			writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
			return
		}
		title := truncateRunes(req.Title, 24)
		if title == "" {
			writeErr(w, http.StatusBadRequest, "title_required", "puzzle title is required")
			return
		}
		if len(req.HandCardIDs) < 1 || len(req.HandCardIDs) > 8 {
			writeErr(w, http.StatusBadRequest, "invalid_hand", "hand_card_ids must contain 1..8 valid cards")
			return
		}
		if len(req.PlayerBoardCardIDs) > 5 || len(req.EnemyBoardCardIDs) > 5 {
			writeErr(w, http.StatusBadRequest, "invalid_board", "board cards capped at 5 per side")
			return
		}
		for _, cid := range req.HandCardIDs {
			if _, ok := fairplay.CardByID[cid]; !ok {
				writeErr(w, http.StatusBadRequest, "unknown_card", "unknown hand card: "+cid)
				return
			}
		}
		for _, cid := range req.PlayerBoardCardIDs {
			if _, ok := fairplay.CardByID[cid]; !ok {
				writeErr(w, http.StatusBadRequest, "unknown_card", "unknown player board card: "+cid)
				return
			}
		}
		for _, cid := range req.EnemyBoardCardIDs {
			if _, ok := fairplay.CardByID[cid]; !ok {
				writeErr(w, http.StatusBadRequest, "unknown_card", "unknown enemy board card: "+cid)
				return
			}
		}
		hp := clampInt(req.PlayerHP, 1, 40)
		armor := clampInt(req.PlayerArmor, 0, 20)
		mana := clampInt(req.PlayerMana, 1, 10)
		enemyHP := clampInt(req.EnemyHP, 1, 60)
		enemyShield := clampInt(req.EnemyShield, 0, 20)
		turnLimit := clampInt(req.TurnLimit, 1, 3)
		heroID := strings.TrimSpace(req.HeroID)
		if heroID != "hero-01" && heroID != "hero-02" && heroID != "hero-03" {
			heroID = "hero-01"
		}
		boardID := strings.TrimSpace(req.BoardID)
		if boardID == "" {
			boardID = "board-01"
		}
		enemyName := truncateRunes(req.EnemyName, 16)
		if enemyName == "" {
			enemyName = "道友残局傀儡"
		}

		s.mu.Lock()
		p, ok := s.authPlayer(r)
		if !ok {
			s.mu.Unlock()
			writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
			return
		}
		if len(s.customPuzzles) >= MaxCustomPuzzles {
			s.mu.Unlock()
			writeErr(w, http.StatusTooManyRequests, "puzzle_cap_reached", "custom puzzle library full")
			return
		}
		code := s.generateShareCodeLocked()
		for s.customPuzzles[code] != nil {
			code = s.generateShareCodeLocked()
		}
		cp := &CustomPuzzle{
			PuzzleID:           "cpz_" + strings.ToLower(code),
			ShareCode:          code,
			Title:              title,
			Hint:               truncateRunes(req.Hint, 80),
			BoardID:            boardID,
			HeroID:             heroID,
			PlayerHP:           hp,
			PlayerArmor:        armor,
			PlayerMana:         mana,
			HandCardIDs:        append([]string(nil), req.HandCardIDs...),
			PlayerBoardCardIDs: append([]string(nil), req.PlayerBoardCardIDs...),
			EnemyName:          enemyName,
			EnemyHP:            enemyHP,
			EnemyShield:        enemyShield,
			EnemyBoardCardIDs:  append([]string(nil), req.EnemyBoardCardIDs...),
			TurnLimit:          turnLimit,
			CreatorPlayerID:    p.PlayerID,
			CreatorNickname:    p.Nickname,
			CreatedAt:          s.nowFn().UTC().Format(time.RFC3339),
			CombatBonus:        0,
		}
		s.customPuzzles[code] = cp
		s.mu.Unlock()
		_ = s.SaveSnapshot()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"puzzle":       cp,
			"share_code":   code,
			"combat_bonus": 0,
		})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "GET or POST required")
	}
}

func (s *Service) handlePuzzleLaunch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		PuzzleID          string `json:"puzzle_id"`
		ShareCode         string `json:"share_code"`
		SettleCallbackURL string `json:"settle_callback_url"`
	}
	if err := decodeJSONBody(r, &req, 32<<10); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	cbURL, cbErr := validateSettleCallbackURL(req.SettleCallbackURL, r)
	if cbErr != nil {
		writeErr(w, http.StatusBadRequest, "invalid_settle_callback_url", cbErr.Error())
		return
	}

	s.mu.Lock()
	p, ok := s.authPlayer(r)
	if !ok {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	var spec *battlePuzzleSpec
	boardID := "board-01"
	heroID := "hero-01"
	if code := strings.ToUpper(strings.TrimSpace(req.ShareCode)); code != "" {
		cp, exists := s.customPuzzles[code]
		if !exists {
			s.mu.Unlock()
			writeErr(w, http.StatusNotFound, "puzzle_not_found", "custom puzzle share code not found")
			return
		}
		cp.PlaysCount++
		boardID = cp.BoardID
		heroID = cp.HeroID
		spec = &battlePuzzleSpec{
			PuzzleID:           cp.PuzzleID,
			ShareCode:          cp.ShareCode,
			Title:              cp.Title,
			Hint:               cp.Hint,
			HeroID:             cp.HeroID,
			PlayerHP:           cp.PlayerHP,
			PlayerArmor:        cp.PlayerArmor,
			PlayerMana:         cp.PlayerMana,
			HandCardIDs:        append([]string(nil), cp.HandCardIDs...),
			PlayerBoardCardIDs: append([]string(nil), cp.PlayerBoardCardIDs...),
			EnemyName:          cp.EnemyName,
			EnemyHP:            cp.EnemyHP,
			EnemyShield:        cp.EnemyShield,
			EnemyBoardCardIDs:  append([]string(nil), cp.EnemyBoardCardIDs...),
			TurnLimit:          cp.TurnLimit,
		}
	} else {
		pid := strings.TrimSpace(req.PuzzleID)
		if pid == "" {
			pid = fairplay.BuiltinPuzzles[0].PuzzleID
		}
		pz, exists := fairplay.FindBuiltinPuzzle(pid)
		if !exists {
			s.mu.Unlock()
			writeErr(w, http.StatusNotFound, "puzzle_not_found", "builtin puzzle_id not found")
			return
		}
		boardID = pz.BoardID
		heroID = pz.HeroID
		spec = &battlePuzzleSpec{
			PuzzleID:           pz.PuzzleID,
			Title:              pz.Title,
			Hint:               pz.Hint,
			HeroID:             pz.HeroID,
			PlayerHP:           pz.PlayerHP,
			PlayerArmor:        pz.PlayerArmor,
			PlayerMana:         pz.PlayerMana,
			HandCardIDs:        append([]string(nil), pz.HandCardIDs...),
			PlayerBoardCardIDs: append([]string(nil), pz.PlayerBoardCardIDs...),
			EnemyName:          pz.EnemyName,
			EnemyHP:            pz.EnemyHP,
			EnemyShield:        pz.EnemyShield,
			EnemyBoardCardIDs:  append([]string(nil), pz.EnemyBoardCardIDs...),
			TurnLimit:          pz.TurnLimit,
		}
	}

	rm, err := s.createRoomLocked(p, "puzzle_lab", boardID, "", heroID, p.ActiveDeckID)
	if err != nil {
		s.mu.Unlock()
		writeErr(w, http.StatusInternalServerError, "puzzle_room_failed", err.Error())
		return
	}
	rm.Puzzle = spec
	s.mu.Unlock()

	if err := s.startBattleRoom(rm, cbURL); err != nil {
		s.mu.Lock()
		s.deleteRoomLocked(rm)
		s.mu.Unlock()
		writeErr(w, http.StatusBadGateway, "battle_start_failed", err.Error())
		return
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"room":         rm,
		"puzzle":       spec,
		"combat_bonus": 0,
	})
}

func (s *Service) applyPuzzleClearLocked(p *PlayerAccount, puzzleID string) {
	if puzzleID == "" {
		return
	}
	if p.ClearedPuzzles == nil {
		p.ClearedPuzzles = map[string]bool{}
	}
	if pz, ok := fairplay.FindBuiltinPuzzle(puzzleID); ok {
		if !p.ClearedPuzzles[puzzleID] {
			p.ClearedPuzzles[puzzleID] = true
			p.Dust += pz.RewardDust
			p.FreePacks += pz.RewardPacks
		}
		return
	}
	// Track community custom puzzle clears
	for _, cp := range s.customPuzzles {
		if cp.PuzzleID == puzzleID {
			cp.ClearsCount++
			break
		}
	}
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
