package lobby

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/luyuan-cpp/lingfuduiyi-server-platform/go/lf_lobby/internal/fairplay"
)

func defaultLoadouts() []LoadoutPreset {
	out := make([]LoadoutPreset, fairplay.MaxFreeLoadouts)
	factions := []string{"starter-f01", "starter-f02", "starter-f03"}
	for i := 0; i < fairplay.MaxFreeLoadouts; i++ {
		out[i] = LoadoutPreset{
			Slot:        i + 1,
			Name:        "流派预设 " + string(rune('1'+i)),
			DeckID:      factions[i%len(factions)],
			SealID:      fairplay.FreeDaoSeals[i%len(fairplay.FreeDaoSeals)].ID,
			FormationID: fairplay.FreeFormations[i%len(fairplay.FreeFormations)].ID,
		}
	}
	return out
}

func (s *Service) weeklyAdRemainingLocked(p *PlayerAccount, now time.Time) int {
	wk := fairplay.WeekBucket(now)
	if p.AdWeekBucket != wk {
		p.AdWeekBucket = wk
		p.AdWeekUsed = 0
	}
	rem := fairplay.WeeklyVoluntaryAdLimit - p.AdWeekUsed
	if rem < 0 {
		return 0
	}
	return rem
}

func (s *Service) lightTrialRemainingLocked(p *PlayerAccount, now time.Time) int {
	if !p.LightCardExpiresAt.After(now) {
		return 0
	}
	wk := fairplay.WeekBucket(now)
	if p.LightTrialWeek != wk {
		p.LightTrialWeek = wk
		p.LightTrialUsed = 0
	}
	rem := fairplay.LightCardWeeklyTrials - p.LightTrialUsed
	if rem < 0 {
		return 0
	}
	return rem
}

func (s *Service) resolveAutoRolloverPassVolumeLocked(p *PlayerAccount) string {
	volID := p.ActivePassVolumeID
	if volID == "" {
		volID = fairplay.PassVolumes[0].ID
	}
	// If active volume already reached its final tier XP, auto-rollover to next unfinished volume!
	if pv, ok := fairplay.FindPassVolume(volID); ok && len(pv.Tiers) > 0 {
		maxXP := pv.Tiers[len(pv.Tiers)-1].XPRequired
		if pp := p.PassProgressMap[volID]; pp != nil && pp.XP >= maxXP {
			for _, cand := range fairplay.PassVolumes {
				cp := p.PassProgressMap[cand.ID]
				cMax := cand.Tiers[len(cand.Tiers)-1].XPRequired
				if cp == nil || cp.XP < cMax {
					p.ActivePassVolumeID = cand.ID
					return cand.ID
				}
			}
		}
	}
	return volID
}

func (s *Service) handleXuanmingCatalog(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                   true,
		"dao_seals":            fairplay.FreeDaoSeals,
		"formations":           fairplay.FreeFormations,
		"rotation_modes":       fairplay.FairRotationModes,
		"social_celebrations":  fairplay.SocialCelebrations,
		"max_free_loadouts":    fairplay.MaxFreeLoadouts,
		"weekly_ad_limit":      fairplay.WeeklyVoluntaryAdLimit,
		"light_weekly_trials":  fairplay.LightCardWeeklyTrials,
		"combat_bonus_all_zero": true,
	})
}

func (s *Service) handleLoadouts(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.authPlayer(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                  true,
		"active_loadout_slot": p.ActiveLoadoutSlot,
		"active_deck_id":      p.ActiveDeckID,
		"active_seal_id":      p.ActiveSealID,
		"active_formation_id": p.ActiveFormationID,
		"loadouts":            p.Loadouts,
	})
}

func (s *Service) handleSaveLoadout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		Slot        int    `json:"slot"` // 1..7
		Name        string `json:"name"`
		DeckID      string `json:"deck_id"`
		SealID      string `json:"seal_id"`
		FormationID string `json:"formation_id"`
		Activate    bool   `json:"activate"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	if req.Slot < 1 || req.Slot > fairplay.MaxFreeLoadouts {
		writeErr(w, http.StatusBadRequest, "invalid_slot", "loadout slot must be 1..7")
		return
	}
	if _, ok := fairplay.FindDaoSeal(req.SealID); !ok {
		writeErr(w, http.StatusBadRequest, "invalid_seal", "unknown free dao seal")
		return
	}
	if _, ok := fairplay.FindFormation(req.FormationID); !ok {
		writeErr(w, http.StatusBadRequest, "invalid_formation", "unknown free formation")
		return
	}

	s.mu.Lock()
	p, ok := s.authPlayer(r)
	if !ok {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	p.ensureMaps()
	deckValid := false
	for _, dk := range p.Decks {
		if dk.DeckID == req.DeckID {
			deckValid = true
			break
		}
	}
	if !deckValid {
		s.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "deck_not_found", "unknown deck_id")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = p.Loadouts[req.Slot-1].Name
	}
	p.Loadouts[req.Slot-1] = LoadoutPreset{
		Slot:        req.Slot,
		Name:        name,
		DeckID:      req.DeckID,
		SealID:      req.SealID,
		FormationID: req.FormationID,
	}
	if req.Activate {
		p.ActiveLoadoutSlot = req.Slot
		p.ActiveDeckID = req.DeckID
		p.ActiveSealID = req.SealID
		p.ActiveFormationID = req.FormationID
	}
	saved := p.Loadouts[req.Slot-1]
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "loadout": saved, "active_loadout_slot": p.ActiveLoadoutSlot})
}

// handleStartTrial enables Light Card weekly free 1-match cosmetic try-on (0 P2W, high conversion seeding).
func (s *Service) handleStartTrial(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		ItemID string `json:"item_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	item, ok := fairplay.FindStoreItem(req.ItemID)
	if !ok || item.CombatBonus != 0 || (item.Category != "board_theme" && item.Category != "finisher") {
		writeErr(w, http.StatusBadRequest, "invalid_trial_item", "trial supports board_theme or finisher cosmetics")
		return
	}
	s.mu.Lock()
	p, authed := s.authPlayer(r)
	if !authed {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	now := s.nowFn()
	rem := s.lightTrialRemainingLocked(p, now)
	if rem <= 0 {
		s.mu.Unlock()
		writeErr(w, http.StatusForbidden, "no_trial_quota", "requires active Light Card with remaining weekly trial quota (3/week)")
		return
	}
	p.LightTrialUsed++
	if item.Category == "board_theme" {
		p.TrialBoardThemeOnce = item.ID
		p.Equipped.BoardTheme = item.ID
	} else {
		p.TrialFinisherOnce = item.ID
		p.Equipped.Finisher = item.ID
	}
	left := fairplay.LightCardWeeklyTrials - p.LightTrialUsed
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "trial_item_id": item.ID, "weekly_trials_remaining": left, "combat_bonus": 0,
	})
}

// handleSocialCelebrate triggers table-wide Red-Packet Rain / Spring Tea celebration granting squadmates capped bound jade (0 P2W).
func (s *Service) handleSocialCelebrate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		RoomCode      string `json:"room_code"`
		CelebrationID string `json:"celebration_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	cel, ok := fairplay.FindCelebration(req.CelebrationID)
	if !ok || cel.CombatBonus != 0 {
		writeErr(w, http.StatusNotFound, "celebration_not_found", "unknown social celebration")
		return
	}
	s.mu.Lock()
	sender, authed := s.authPlayer(r)
	if !authed {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	rm := s.roomsByCode[strings.TrimSpace(req.RoomCode)]
	if rm == nil {
		s.mu.Unlock()
		writeErr(w, http.StatusNotFound, "room_not_found", "room not found")
		return
	}
	if sender.Jade < cel.PriceJade {
		s.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "insufficient_jade", "not enough jade")
		return
	}
	sender.Jade -= cel.PriceJade
	wk := fairplay.WeekBucket(s.nowFn())
	type giftRec struct {
		PlayerID    string `json:"player_id"`
		JadeGranted int    `json:"jade_granted"`
	}
	gifts := []giftRec{}
	for _, m := range rm.Members {
		pl := s.players[m.PlayerID]
		if pl == nil {
			continue
		}
		if pl.FireworkWeek != wk {
			pl.FireworkWeek = wk
			pl.FireworkJadeEarned = 0
		}
		grant := cel.TeammateJade
		if pl.FireworkJadeEarned+grant > fairplay.FireworkWeeklyCap {
			grant = fairplay.FireworkWeeklyCap - pl.FireworkJadeEarned
			if grant < 0 {
				grant = 0
			}
		}
		pl.FireworkJadeEarned += grant
		pl.Jade += grant
		gifts = append(gifts, giftRec{PlayerID: pl.PlayerID, JadeGranted: grant})
	}
	senderJade := sender.Jade
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":               true,
		"celebration_id":   cel.ID,
		"banner":           cel.AnimationBanner,
		"sender_jade_left": senderJade,
		"recipients":       gifts,
		"combat_bonus":     0,
	})
}
