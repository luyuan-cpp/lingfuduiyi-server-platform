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

// TowerProgress tracks a player's weekly 10-floor 《五行幻境》 light-roguelike run.
// ActiveSigilIDs only apply inside the current tower run and reset on restart/week rollover (0 permanent P2W).
type TowerProgress struct {
	WeekBucket           int      `json:"week_bucket"`
	RunActive            bool     `json:"run_active"`
	RunID                int      `json:"run_id"`
	CurrentFloor         int      `json:"current_floor"`
	RunTotalTurns        int      `json:"run_total_turns"`
	ActiveSigilIDs       []string `json:"active_sigil_ids"`
	PendingOfferSigilIDs []string `json:"pending_offer_sigil_ids"`
	RunDeckCardIDs       []string `json:"run_deck_card_ids"`
	RefinedCardIDs       []string `json:"refined_card_ids"`
	PendingCardOffers    []string `json:"pending_card_offers"`
	DeckActionAvailable  bool     `json:"deck_action_available"`
	RemovedCount         int      `json:"removed_count"`
	WeeklyClearedMask    int      `json:"weekly_cleared_mask"`
	WeeklyBestFloor      int      `json:"weekly_best_floor"`
	WeeklyBestTurns      int      `json:"weekly_best_turns"`
}

type TowerLeaderboardEntry struct {
	Rank           int      `json:"rank"`
	PlayerID       string   `json:"player_id"`
	Nickname       string   `json:"nickname"`
	FormationID    string   `json:"formation_id"`
	TotalTurns     int      `json:"total_turns"`
	ActiveSigilIDs []string `json:"active_sigil_ids"`
	ClearedAt      string   `json:"cleared_at"`
}

type MailMessage struct {
	MailID      string `json:"mail_id"`
	Title       string `json:"title"`
	Body        string `json:"body"`
	Sender      string `json:"sender"`
	Kind        string `json:"kind"` // system, duel_invite
	RoomCode    string `json:"room_code"`
	RewardPacks int    `json:"reward_packs"`
	RewardDust  int    `json:"reward_dust"`
	RewardJade  int    `json:"reward_jade"`
	Claimed     bool   `json:"claimed"`
	CreatedAt   string `json:"created_at"`
}

type FriendRequest struct {
	RequestID    string `json:"request_id"`
	FromPlayerID string `json:"from_player_id"`
	FromNickname string `json:"from_nickname"`
	ToPlayerID   string `json:"to_player_id"`
	Status       string `json:"status"` // pending, accepted, declined
	CreatedAt    string `json:"created_at"`
}

type FriendEntry struct {
	PlayerID     string `json:"player_id"`
	Nickname     string `json:"nickname"`
	Rating       int    `json:"rating"`
	ActiveDeckID string `json:"active_deck_id"`
}

type ChatMessage struct {
	MessageID    string `json:"message_id"`
	FromPlayerID string `json:"from_player_id"`
	FromNickname string `json:"from_nickname"`
	ToPlayerID   string `json:"to_player_id"`
	Content      string `json:"content"`
	RoomCode     string `json:"room_code"`
	SentAt       string `json:"sent_at"`
}

type RevealedPackCard struct {
	CardID        string `json:"card_id"`
	Name          string `json:"name"`
	Faction       string `json:"faction"`
	Rarity        string `json:"rarity"`
	ArtPath       string `json:"art_path"`
	Lore          string `json:"lore"`
	IsSurplus     bool   `json:"is_surplus"`
	DustConverted int    `json:"dust_converted"`
}

type RankLeaderboardEntry struct {
	Rank          int    `json:"rank"`
	PlayerID      string `json:"player_id"`
	Nickname      string `json:"nickname"`
	Rating        int    `json:"rating"`
	MatchesWon    int    `json:"matches_won"`
	MatchesPlayed int    `json:"matches_played"`
}

func (s *Service) seedWelcomeMailsLocked(p *PlayerAccount, now time.Time) {
	if len(s.mails[p.PlayerID]) > 0 {
		return
	}
	ts := now.UTC().Format(time.RFC3339)
	s.mails[p.PlayerID] = []*MailMessage{
		{
			MailID:      "mail_welcome_" + randomHex(4),
			Title:       "新春问道见面礼（0数值纯赠送）",
			Body:        "欢迎来到《灵符对弈》！奉上 2 包免费游玩卡包、100 尘灰与 100 外观灵玉，不肝不氪随时开弈。",
			Sender:      "青城道院执事",
			Kind:        "system",
			RewardPacks: 2,
			RewardDust:  100,
			RewardJade:  100,
			CreatedAt:   ts,
		},
		{
			MailID:      "mail_fairplay_" + randomHex(4),
			Title:       "良心红线宣言与新手卡包",
			Body:        "全服承诺：0 付费战斗数值、0 概率抽卡、0 体力限制、通行证永不过期。再赠 1 包免费卡包助你体验开包乐趣！",
			Sender:      "灵符对弈项目组",
			Kind:        "system",
			RewardPacks: 1,
			RewardDust:  50,
			RewardJade:  0,
			CreatedAt:   ts,
		},
	}
}

func (s *Service) unclaimedMailCountLocked(playerID string) int {
	cnt := 0
	for _, m := range s.mails[playerID] {
		if !m.Claimed && (m.RewardPacks > 0 || m.RewardDust > 0 || m.RewardJade > 0) {
			cnt++
		}
	}
	return cnt
}

func (s *Service) syncTowerLocked(p *PlayerAccount, now time.Time) *TowerProgress {
	wk := fairplay.WeekBucket(now)
	if p.Tower == nil || p.Tower.WeekBucket != wk {
		p.Tower = &TowerProgress{
			WeekBucket:           wk,
			RunActive:            false,
			RunID:                0,
			CurrentFloor:         1,
			RunTotalTurns:        0,
			ActiveSigilIDs:       []string{},
			PendingOfferSigilIDs: []string{},
			RunDeckCardIDs:       []string{},
			RefinedCardIDs:       []string{},
			PendingCardOffers:    []string{},
			WeeklyClearedMask:    0,
			WeeklyBestFloor:      0,
			WeeklyBestTurns:      0,
		}
	}
	if p.Tower.ActiveSigilIDs == nil {
		p.Tower.ActiveSigilIDs = []string{}
	}
	if p.Tower.PendingOfferSigilIDs == nil {
		p.Tower.PendingOfferSigilIDs = []string{}
	}
	if p.Tower.RunDeckCardIDs == nil {
		p.Tower.RunDeckCardIDs = []string{}
	}
	if p.Tower.RefinedCardIDs == nil {
		p.Tower.RefinedCardIDs = []string{}
	}
	if p.Tower.PendingCardOffers == nil {
		p.Tower.PendingCardOffers = []string{}
	}
	return p.Tower
}

func deterministicTowerOffers(playerID string, weekBucket, runID, floor int, owned []string) []string {
	ownedSet := map[string]bool{}
	for _, id := range owned {
		ownedSet[id] = true
	}
	pool := make([]fairplay.TowerSigilDef, 0, len(fairplay.TowerSigils))
	for _, s := range fairplay.TowerSigils {
		if !ownedSet[s.ID] {
			pool = append(pool, s)
		}
	}
	if len(pool) == 0 {
		pool = append(pool, fairplay.TowerSigils...)
	}
	seedBytes := sha256.Sum256([]byte(fmt.Sprintf("tower|%s|%d|%d|%d", playerID, weekBucket, runID, floor)))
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

func (s *Service) applyTowerFloorClearLocked(p *PlayerAccount, wk, runID, floor, turns int, now time.Time) bool {
	tw := s.syncTowerLocked(p, now)
	if !tw.RunActive || tw.WeekBucket != wk || tw.RunID != runID || tw.CurrentFloor != floor || len(tw.PendingOfferSigilIDs) > 0 {
		return false
	}
	if turns <= 0 {
		turns = 1
	}
	bit := 1 << (floor - 1)
	firstWeeklyClear := (tw.WeeklyClearedMask & bit) == 0
	tw.WeeklyClearedMask |= bit
	tw.RunTotalTurns += turns
	if floor > tw.WeeklyBestFloor {
		tw.WeeklyBestFloor = floor
	}
	if firstWeeklyClear {
		p.Dust += 40
	}
	if floor < fairplay.TowerMaxFloors {
		tw.PendingOfferSigilIDs = deterministicTowerOffers(p.PlayerID, wk, runID, floor, tw.ActiveSigilIDs)
		faction := "f01"
		for _, dk := range p.Decks {
			if dk.DeckID == p.ActiveDeckID {
				faction = dk.Faction
				break
			}
		}
		tw.PendingCardOffers = deterministicTowerCardOffers(p.PlayerID, wk, runID, floor, faction)
		tw.DeckActionAvailable = true
	} else {
		// Completed all 10 floors!
		tw.RunActive = false
		if firstWeeklyClear {
			p.FreePacks++
		}
		if tw.WeeklyBestTurns == 0 || tw.RunTotalTurns < tw.WeeklyBestTurns {
			tw.WeeklyBestTurns = tw.RunTotalTurns
		}
		s.recordTowerLeaderboardLocked(wk, p, tw, now)
	}
	return true
}

func (s *Service) recordTowerLeaderboardLocked(wk int, p *PlayerAccount, tw *TowerProgress, now time.Time) {
	board := s.towerLeaderboard[wk]
	entry := TowerLeaderboardEntry{
		PlayerID:       p.PlayerID,
		Nickname:       p.Nickname,
		FormationID:    p.ActiveFormationID,
		TotalTurns:     tw.RunTotalTurns,
		ActiveSigilIDs: append([]string(nil), tw.ActiveSigilIDs...),
		ClearedAt:      now.UTC().Format(time.RFC3339),
	}
	updated := false
	for i := range board {
		if board[i].PlayerID == p.PlayerID {
			if entry.TotalTurns < board[i].TotalTurns {
				board[i] = entry
			}
			updated = true
			break
		}
	}
	if !updated {
		board = append(board, entry)
	}
	sort.Slice(board, func(i, j int) bool {
		if board[i].TotalTurns != board[j].TotalTurns {
			return board[i].TotalTurns < board[j].TotalTurns
		}
		if board[i].ClearedAt != board[j].ClearedAt {
			return board[i].ClearedAt < board[j].ClearedAt
		}
		return board[i].PlayerID < board[j].PlayerID
	})
	if len(board) > 20 {
		board = board[:20]
	}
	for i := range board {
		board[i].Rank = i + 1
	}
	s.towerLeaderboard[wk] = board
}

func towerBoardAndBossForFloor(floor int) (string, string) {
	idx := ((floor - 1) % 6) + 1
	return fmt.Sprintf("board-%02d", idx), fmt.Sprintf("enemy-%02d", idx)
}

func (s *Service) handleTowerState(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	p, ok := s.authPlayer(r)
	if !ok {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	now := s.nowFn()
	tw := *s.syncTowerLocked(p, now)
	lb := append([]TowerLeaderboardEntry(nil), s.towerLeaderboard[tw.WeekBucket]...)
	if lb == nil {
		lb = []TowerLeaderboardEntry{}
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"tower":        tw,
		"max_floors":   fairplay.TowerMaxFloors,
		"sigils":       fairplay.TowerSigils,
		"leaderboard":  lb,
		"combat_bonus": 0,
	})
}

func (s *Service) handleTowerStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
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
	tw.RunActive = true
	tw.RunID++
	tw.CurrentFloor = 1
	tw.RunTotalTurns = 0
	tw.ActiveSigilIDs = []string{}
	tw.PendingOfferSigilIDs = []string{}
	tw.RunDeckCardIDs = buildTowerStarterDeck(p)
	tw.RefinedCardIDs = []string{}
	tw.PendingCardOffers = []string{}
	tw.DeckActionAvailable = false
	tw.RemovedCount = 0
	copyTw := *tw
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "tower": copyTw, "combat_bonus": 0})
}

func (s *Service) handleTowerLaunchFloor(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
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
	tw := s.syncTowerLocked(p, s.nowFn())
	if !tw.RunActive {
		tw.RunActive = true
		tw.RunID++
		tw.CurrentFloor = 1
		tw.RunTotalTurns = 0
		tw.ActiveSigilIDs = []string{}
		tw.PendingOfferSigilIDs = []string{}
		tw.RunDeckCardIDs = buildTowerStarterDeck(p)
		tw.RefinedCardIDs = []string{}
		tw.PendingCardOffers = []string{}
		tw.DeckActionAvailable = false
		tw.RemovedCount = 0
	}
	if len(tw.RunDeckCardIDs) == 0 {
		tw.RunDeckCardIDs = buildTowerStarterDeck(p)
	}
	if len(tw.PendingOfferSigilIDs) > 0 {
		s.mu.Unlock()
		writeErr(w, http.StatusConflict, "pending_sigil_choice", "pick one of the 3 offered sigils before entering the next floor")
		return
	}
	// Server-authoritative floor, run_id, week_bucket, run-only sigils & deckbuilder deck (never trusted from client!)
	boardID, bossID := towerBoardAndBossForFloor(tw.CurrentFloor)
	rm, err := s.createRoomLocked(p, "wuxing_tower", boardID, bossID, "", p.ActiveDeckID)
	if err != nil {
		s.mu.Unlock()
		writeErr(w, http.StatusInternalServerError, "tower_room_failed", err.Error())
		return
	}
	rm.TowerFloor = tw.CurrentFloor
	rm.TowerRunID = tw.RunID
	rm.TowerWeekBucket = tw.WeekBucket
	rm.TowerSigilIDs = append([]string(nil), tw.ActiveSigilIDs...)
	rm.OverrideDeckCardIDs = append([]string(nil), tw.RunDeckCardIDs...)
	rm.RefinedCardIDs = append([]string(nil), tw.RefinedCardIDs...)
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
		"tower_floor":  rm.TowerFloor,
		"tower_run_id": rm.TowerRunID,
		"combat_bonus": 0,
	})
}

func (s *Service) handleTowerPickSigil(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		SigilID string `json:"sigil_id"`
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
	if !tw.RunActive || len(tw.PendingOfferSigilIDs) == 0 {
		s.mu.Unlock()
		writeErr(w, http.StatusConflict, "no_pending_sigil", "no pending tower sigil offers")
		return
	}
	valid := false
	for _, cand := range tw.PendingOfferSigilIDs {
		if cand == req.SigilID {
			valid = true
			break
		}
	}
	if !valid {
		s.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "sigil_not_offered", "sigil_id is not in current 3-choice offer")
		return
	}
	if len(tw.ActiveSigilIDs) < fairplay.TowerMaxActiveSigils {
		tw.ActiveSigilIDs = append(tw.ActiveSigilIDs, req.SigilID)
	}
	tw.PendingOfferSigilIDs = []string{}
	if tw.CurrentFloor < fairplay.TowerMaxFloors {
		tw.CurrentFloor++
	}
	copyTw := *tw
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "tower": copyTw, "combat_bonus": 0})
}

func (s *Service) handleTowerLeaderboard(w http.ResponseWriter, _ *http.Request) {
	s.mu.RLock()
	wk := fairplay.WeekBucket(s.nowFn())
	lb := append([]TowerLeaderboardEntry(nil), s.towerLeaderboard[wk]...)
	if lb == nil {
		lb = []TowerLeaderboardEntry{}
	}
	s.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "week_bucket": wk, "entries": lb})
}

// --- Friends, Private Chat & Friendly Duel Invite ---

func pairKey(a, b string) string {
	if a < b {
		return a + "|" + b
	}
	return b + "|" + a
}

func (s *Service) areFriendsLocked(a, b string) bool {
	for _, fid := range s.friends[a] {
		if fid == b {
			return true
		}
	}
	return false
}

func (s *Service) addMutualFriendLocked(a, b string) {
	if !s.areFriendsLocked(a, b) {
		s.friends[a] = append(s.friends[a], b)
	}
	if !s.areFriendsLocked(b, a) {
		s.friends[b] = append(s.friends[b], a)
	}
}

func (s *Service) handleFriendRequest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		TargetPlayerID string `json:"target_player_id"`
	}
	if err := decodeJSONBody(r, &req, 32<<10); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	targetID := strings.TrimSpace(req.TargetPlayerID)
	s.mu.Lock()
	me, ok := s.authPlayer(r)
	if !ok {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	if targetID == "" || targetID == me.PlayerID || s.players[targetID] == nil {
		s.mu.Unlock()
		writeErr(w, http.StatusNotFound, "target_not_found", "target player does not exist")
		return
	}
	if s.areFriendsLocked(me.PlayerID, targetID) {
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "already_friends": true})
		return
	}
	for _, existing := range s.friendRequests[targetID] {
		if existing.FromPlayerID == me.PlayerID && existing.Status == "pending" {
			cp := *existing
			s.mu.Unlock()
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "request": cp})
			return
		}
	}
	fr := &FriendRequest{
		RequestID:    "fr_" + randomHex(5),
		FromPlayerID: me.PlayerID,
		FromNickname: me.Nickname,
		ToPlayerID:   targetID,
		Status:       "pending",
		CreatedAt:    s.nowFn().UTC().Format(time.RFC3339),
	}
	s.friendRequests[targetID] = append(s.friendRequests[targetID], fr)
	cp := *fr
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "request": cp})
}

func (s *Service) handleFriendRespond(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		RequestID string `json:"request_id"`
		Accept    bool   `json:"accept"`
	}
	if err := decodeJSONBody(r, &req, 32<<10); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	s.mu.Lock()
	me, ok := s.authPlayer(r)
	if !ok {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	var target *FriendRequest
	for _, fr := range s.friendRequests[me.PlayerID] {
		if fr.RequestID == strings.TrimSpace(req.RequestID) {
			target = fr
			break
		}
	}
	if target == nil {
		s.mu.Unlock()
		writeErr(w, http.StatusNotFound, "request_not_found", "friend request not found")
		return
	}
	if target.Status == "pending" {
		if req.Accept {
			target.Status = "accepted"
			s.addMutualFriendLocked(me.PlayerID, target.FromPlayerID)
		} else {
			target.Status = "declined"
		}
	}
	cp := *target
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "request": cp})
}

func (s *Service) handleFriendsList(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	me, ok := s.authPlayer(r)
	if !ok {
		s.mu.RUnlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	friends := make([]FriendEntry, 0, len(s.friends[me.PlayerID]))
	for _, fid := range s.friends[me.PlayerID] {
		if fp := s.players[fid]; fp != nil {
			friends = append(friends, FriendEntry{
				PlayerID:     fp.PlayerID,
				Nickname:     fp.Nickname,
				Rating:       fp.Rating,
				ActiveDeckID: fp.ActiveDeckID,
			})
		}
	}
	pending := make([]FriendRequest, 0)
	for _, fr := range s.friendRequests[me.PlayerID] {
		if fr.Status == "pending" {
			pending = append(pending, *fr)
		}
	}
	s.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                true,
		"friends":           friends,
		"incoming_requests": pending,
	})
}

func (s *Service) handleChatSend(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		ToPlayerID string `json:"to_player_id"`
		Content    string `json:"content"`
	}
	if err := decodeJSONBody(r, &req, 32<<10); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	content := strings.TrimSpace(req.Content)
	if content == "" {
		writeErr(w, http.StatusBadRequest, "empty_message", "content required")
		return
	}
	if runes := []rune(content); len(runes) > 200 {
		content = string(runes[:200])
	}
	toID := strings.TrimSpace(req.ToPlayerID)
	s.mu.Lock()
	me, ok := s.authPlayer(r)
	if !ok {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	if !s.areFriendsLocked(me.PlayerID, toID) {
		s.mu.Unlock()
		writeErr(w, http.StatusForbidden, "not_friends", "private chat requires mutual friendship")
		return
	}
	msg := &ChatMessage{
		MessageID:    "msg_" + randomHex(5),
		FromPlayerID: me.PlayerID,
		FromNickname: me.Nickname,
		ToPlayerID:   toID,
		Content:      content,
		SentAt:       s.nowFn().UTC().Format(time.RFC3339),
	}
	pk := pairKey(me.PlayerID, toID)
	list := append(s.chatMessages[pk], msg)
	if len(list) > 50 {
		list = list[len(list)-50:]
	}
	s.chatMessages[pk] = list
	cp := *msg
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": cp})
}

func (s *Service) handleChatHistory(w http.ResponseWriter, r *http.Request) {
	peerID := strings.TrimSpace(r.URL.Query().Get("peer_id"))
	s.mu.RLock()
	me, ok := s.authPlayer(r)
	if !ok {
		s.mu.RUnlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	if !s.areFriendsLocked(me.PlayerID, peerID) {
		s.mu.RUnlock()
		writeErr(w, http.StatusForbidden, "not_friends", "chat history requires mutual friendship")
		return
	}
	pk := pairKey(me.PlayerID, peerID)
	msgs := make([]ChatMessage, 0, len(s.chatMessages[pk]))
	for _, m := range s.chatMessages[pk] {
		msgs = append(msgs, *m)
	}
	s.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "peer_id": peerID, "messages": msgs})
}

func (s *Service) handleFriendInviteDuel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		ToPlayerID string `json:"to_player_id"`
		Mode       string `json:"mode"`
		BoardID    string `json:"board_id"`
	}
	if err := decodeJSONBody(r, &req, 32<<10); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	mode := strings.TrimSpace(req.Mode)
	if mode != "duel_pvp" && mode != "stance_shift" && mode != "coop_raid" && mode != "escort_rescue" {
		mode = "duel_pvp"
	}
	toID := strings.TrimSpace(req.ToPlayerID)
	s.mu.Lock()
	me, ok := s.authPlayer(r)
	if !ok {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	if !s.areFriendsLocked(me.PlayerID, toID) {
		s.mu.Unlock()
		writeErr(w, http.StatusForbidden, "not_friends", "duel invite requires mutual friendship")
		return
	}
	rm, err := s.createRoomLocked(me, mode, req.BoardID, "", "", me.ActiveDeckID)
	if err != nil {
		s.mu.Unlock()
		writeErr(w, http.StatusForbidden, "room_create_denied", err.Error())
		return
	}
	ts := s.nowFn().UTC().Format(time.RFC3339)
	inviteMail := &MailMessage{
		MailID:    "mail_duel_" + randomHex(4),
		Title:     fmt.Sprintf("好友切磋邀请：%s 邀你开弈", me.Nickname),
		Body:      fmt.Sprintf("房号 [%s]（模式：%s），可直接凭房号加入同桌切磋！", rm.RoomCode, rm.Mode),
		Sender:    me.Nickname,
		Kind:      "duel_invite",
		RoomCode:  rm.RoomCode,
		CreatedAt: ts,
	}
	mailList := append(s.mails[toID], inviteMail)
	if len(mailList) > 100 {
		mailList = mailList[len(mailList)-100:]
	}
	s.mails[toID] = mailList
	pk := pairKey(me.PlayerID, toID)
	chatList := append(s.chatMessages[pk], &ChatMessage{
		MessageID:    "msg_inv_" + randomHex(4),
		FromPlayerID: me.PlayerID,
		FromNickname: me.Nickname,
		ToPlayerID:   toID,
		Content:      fmt.Sprintf("[切磋邀战] 模式:%s 房号:%s，速来一局！", rm.Mode, rm.RoomCode),
		RoomCode:     rm.RoomCode,
		SentAt:       ts,
	})
	if len(chatList) > 50 {
		chatList = chatList[len(chatList)-50:]
	}
	s.chatMessages[pk] = chatList
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "room": rm, "invite_mail_id": inviteMail.MailID})
}

// --- System Mail ---

func (s *Service) handleMailList(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	me, ok := s.authPlayer(r)
	if !ok {
		s.mu.RUnlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	list := make([]MailMessage, 0, len(s.mails[me.PlayerID]))
	for _, m := range s.mails[me.PlayerID] {
		list = append(list, *m)
	}
	unclaimed := s.unclaimedMailCountLocked(me.PlayerID)
	s.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "mails": list, "unclaimed_count": unclaimed})
}

func (s *Service) handleMailClaim(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		MailID string `json:"mail_id"` // specific mail_id or "all"
	}
	if err := decodeJSONBody(r, &req, 32<<10); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	target := strings.TrimSpace(req.MailID)
	if target == "" {
		target = "all"
	}
	s.mu.Lock()
	me, ok := s.authPlayer(r)
	if !ok {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	claimedCount, packsAdd, dustAdd, jadeAdd := 0, 0, 0, 0
	for _, m := range s.mails[me.PlayerID] {
		if m.Claimed {
			continue
		}
		if target != "all" && m.MailID != target {
			continue
		}
		m.Claimed = true
		claimedCount++
		packsAdd += m.RewardPacks
		dustAdd += m.RewardDust
		jadeAdd += m.RewardJade
	}
	me.FreePacks += packsAdd
	me.Dust += dustAdd
	me.Jade += jadeAdd
	freePacks, dust, jade := me.FreePacks, me.Dust, me.Jade
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"claimed_count": claimedCount,
		"packs_added":   packsAdd,
		"dust_added":    dustAdd,
		"jade_added":    jadeAdd,
		"free_packs":    freePacks,
		"dust":          dust,
		"jade":          jade,
		"combat_bonus":  0,
	})
}

// --- Free Play-Earned Card Pack Opening (NEVER sold for cash/jade, paid_gacha=false) ---

func (s *Service) handlePackOpen(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		PackStyle string `json:"pack_style"` // pack-01..pack-04
	}
	_ = decodeJSONBody(r, &req, 16<<10)
	style := strings.TrimSpace(req.PackStyle)
	if style == "" {
		style = "pack-01"
	}
	s.mu.Lock()
	me, ok := s.authPlayer(r)
	if !ok {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	if me.FreePacks <= 0 {
		s.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "no_free_packs", "no free play-earned packs available (earn via matches, mail, or tutorial — never sold)")
		return
	}
	me.FreePacks--
	me.PacksOpened++

	var commons, rares []fairplay.CardDef
	for _, c := range fairplay.AllCards {
		if !c.Collectible {
			continue
		}
		if c.Rarity == "rare" || c.Rarity == "legendary" {
			rares = append(rares, c)
		} else {
			commons = append(commons, c)
		}
	}
	seedHash := sha256.Sum256([]byte(fmt.Sprintf("pack|%s|%d|%s", me.PlayerID, me.PacksOpened, style)))
	seed := binary.BigEndian.Uint64(seedHash[:8])
	nextIdx := func(n int) int {
		seed = seed*6364136223846793005 + 1442695040888963407
		return int((seed >> 16) % uint64(n))
	}

	revealed := make([]RevealedPackCard, 0, 5)
	surplusDust := 0
	for slot := 0; slot < 5; slot++ {
		var card fairplay.CardDef
		if slot == 4 && len(rares) > 0 {
			card = rares[nextIdx(len(rares))]
		} else {
			card = commons[nextIdx(len(commons))]
		}
		curCnt := me.CardCollection[card.ID]
		isSurplus := curCnt >= card.MaxCopies
		dustVal := 0
		if isSurplus {
			switch card.Rarity {
			case "legendary":
				dustVal = 100
			case "rare":
				dustVal = 25
			default:
				dustVal = 10
			}
			me.Dust += dustVal
			surplusDust += dustVal
		} else {
			me.CardCollection[card.ID] = curCnt + 1
		}
		revealed = append(revealed, RevealedPackCard{
			CardID:        card.ID,
			Name:          card.Name,
			Faction:       card.Faction,
			Rarity:        card.Rarity,
			ArtPath:       card.ArtPath,
			Lore:          card.Lore,
			IsSurplus:     isSurplus,
			DustConverted: dustVal,
		})
	}
	freeLeft, totalDust := me.FreePacks, me.Dust
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"pack_style":      style,
		"paid_gacha":      false,
		"combat_bonus":    0,
		"revealed_cards":  revealed,
		"surplus_dust":    surplusDust,
		"free_packs_left": freeLeft,
		"dust":            totalDust,
	})
}

// --- 6-Stage Tutorial Progression ---

func (s *Service) handleTutorialProgress(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	me, ok := s.authPlayer(r)
	if !ok {
		s.mu.RUnlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	mask := me.TutorialClearedMask
	s.mu.RUnlock()

	type stageView struct {
		fairplay.TutorialStageDef
		Completed bool `json:"completed"`
	}
	views := make([]stageView, 0, len(fairplay.TutorialStages))
	completedStages := make([]int, 0, len(fairplay.TutorialStages))
	for _, st := range fairplay.TutorialStages {
		done := (mask & (1 << (st.Stage - 1))) != 0
		if done {
			completedStages = append(completedStages, st.Stage)
		}
		views = append(views, stageView{TutorialStageDef: st, Completed: done})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":               true,
		"cleared_mask":     mask,
		"completed_stages": completedStages,
		"stages":           views,
	})
}

func (s *Service) handleTutorialComplete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		Stage int `json:"stage"`
	}
	if err := decodeJSONBody(r, &req, 32<<10); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	def, ok := fairplay.FindTutorialStage(req.Stage)
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid_stage", "tutorial stage must be 1..6")
		return
	}
	s.mu.Lock()
	me, authed := s.authPlayer(r)
	if !authed {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	bit := 1 << (def.Stage - 1)
	already := (me.TutorialClearedMask & bit) != 0
	packsAdded, dustAdded := 0, 0
	if !already {
		me.TutorialClearedMask |= bit
		me.FreePacks += def.RewardPacks
		me.Dust += def.RewardDust
		packsAdded = def.RewardPacks
		dustAdded = def.RewardDust
	}
	mask, freePacks, dust := me.TutorialClearedMask, me.FreePacks, me.Dust
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                true,
		"stage":             def.Stage,
		"already_completed": already,
		"packs_added":       packsAdded,
		"dust_added":        dustAdded,
		"cleared_mask":      mask,
		"free_packs":        freePacks,
		"dust":              dust,
		"combat_bonus":      0,
	})
}

// --- Ranked Elo Leaderboard (only duel_pvp & arena_table modify Elo; zero P2W) ---

func (s *Service) handleRankLeaderboard(w http.ResponseWriter, _ *http.Request) {
	s.mu.RLock()
	entries := make([]RankLeaderboardEntry, 0, len(s.players))
	for _, p := range s.players {
		entries = append(entries, RankLeaderboardEntry{
			PlayerID:      p.PlayerID,
			Nickname:      p.Nickname,
			Rating:        p.Rating,
			MatchesWon:    p.MatchesWon,
			MatchesPlayed: p.MatchesPlayed,
		})
	}
	s.mu.RUnlock()

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Rating != entries[j].Rating {
			return entries[i].Rating > entries[j].Rating
		}
		if entries[i].MatchesWon != entries[j].MatchesWon {
			return entries[i].MatchesWon > entries[j].MatchesWon
		}
		return entries[i].PlayerID < entries[j].PlayerID
	})
	if len(entries) > 20 {
		entries = entries[:20]
	}
	for i := range entries {
		entries[i].Rank = i + 1
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"entries":      entries,
		"combat_bonus": 0,
	})
}
