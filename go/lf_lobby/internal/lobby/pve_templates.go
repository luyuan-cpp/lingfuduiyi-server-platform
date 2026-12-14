package lobby

import (
	"crypto/rand"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/luyuan-cpp/lingfuduiyi-server-platform/go/lf_lobby/internal/fairplay"
)

const (
	MaxTemplatesPerPlayer     = 10
	MaxCustomPVERewardPerDay  = 3
	CustomPVEMaxJadePerMatch  = 20
	shareCodeAlphabet         = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // omits ambiguous 0/O/1/I
)

// CustomPVETemplate is a player-authored PVE encounter with strict server-side bounds
// and a 6-character share code for instant 1..5 player friend/streamer co-op launch.
type CustomPVETemplate struct {
	TemplateID            string    `json:"template_id"`
	ShareCode             string    `json:"share_code"`
	Name                  string    `json:"name"`
	CreatorPlayerID       string    `json:"creator_player_id"`
	CreatorNickname       string    `json:"creator_nickname"`
	BossID                string    `json:"boss_id"`
	BossHPPct             int       `json:"boss_hp_pct"`             // 60..200
	BossAtkPct            int       `json:"boss_atk_pct"`            // 70..160
	BossPersonality       string    `json:"boss_personality"`        // balanced, aggressive, defensive, control, feint
	FeintRatePct          int       `json:"feint_rate_pct"`          // 0..50
	EnableFreeLLMAdvisor  bool      `json:"enable_free_llm_advisor"`
	EnableSpringEasterEgg bool      `json:"enable_spring_easter_egg"`
	PlaysCount            int       `json:"plays_count"`
	UpdatedAt             time.Time `json:"updated_at"`
}

func sanitizePVETemplateInput(in CustomPVETemplate) CustomPVETemplate {
	out := in
	out.Name = truncateRunes(out.Name, 24)
	if out.Name == "" {
		out.Name = "道友自定试炼"
	}
	validBoss := false
	for _, b := range []string{"enemy-01", "enemy-02", "enemy-03", "enemy-04", "enemy-05", "enemy-06"} {
		if out.BossID == b {
			validBoss = true
			break
		}
	}
	if !validBoss {
		out.BossID = "enemy-01"
	}
	if out.BossHPPct == 0 {
		out.BossHPPct = 100
	}
	if out.BossHPPct < 60 {
		out.BossHPPct = 60
	}
	if out.BossHPPct > 200 {
		out.BossHPPct = 200
	}
	if out.BossAtkPct == 0 {
		out.BossAtkPct = 100
	}
	if out.BossAtkPct < 70 {
		out.BossAtkPct = 70
	}
	if out.BossAtkPct > 160 {
		out.BossAtkPct = 160
	}
	if out.FeintRatePct < 0 {
		out.FeintRatePct = 0
	}
	if out.FeintRatePct > 50 {
		out.FeintRatePct = 50
	}
	switch strings.ToLower(strings.TrimSpace(out.BossPersonality)) {
	case "balanced", "aggressive", "defensive", "control", "feint":
		out.BossPersonality = strings.ToLower(strings.TrimSpace(out.BossPersonality))
	default:
		out.BossPersonality = "balanced"
	}
	return out
}

func (s *Service) generateShareCodeLocked() string {
	var buf [6]byte
	for attempt := 0; attempt < 32; attempt++ {
		_, _ = rand.Read(buf[:])
		var sb strings.Builder
		for _, b := range buf {
			sb.WriteByte(shareCodeAlphabet[int(b)%len(shareCodeAlphabet)])
		}
		code := sb.String()
		if _, exists := s.pveTemplates[code]; !exists {
			return code
		}
	}
	return strings.ToUpper(randomHex(3))
}

// handlePVETemplates supports:
//   - GET  /api/v1/pve/templates[?code=XXXXXX] : list caller's templates + optional share code lookup
//   - POST /api/v1/pve/templates               : create/update a bounded custom PVE template & return 6-char share code
func (s *Service) handlePVETemplates(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		code := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("code")))
		s.mu.RLock()
		p, ok := s.authPlayer(r)
		var lookup *CustomPVETemplate
		if code != "" {
			if tpl, exists := s.pveTemplates[code]; exists {
				cp := *tpl
				lookup = &cp
			}
		}
		mine := make([]CustomPVETemplate, 0)
		if ok && p != nil {
			for _, tpl := range s.pveTemplates {
				if tpl.CreatorPlayerID == p.PlayerID {
					mine = append(mine, *tpl)
				}
			}
			sort.Slice(mine, func(i, j int) bool { return mine[i].UpdatedAt.After(mine[j].UpdatedAt) })
		}
		s.mu.RUnlock()
		if code != "" && lookup == nil {
			writeErr(w, http.StatusNotFound, "template_not_found", "pve share code not found")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":              true,
			"templates":       mine,
			"lookup_template": lookup,
			"combat_bonus":    0,
		})

	case http.MethodPost:
		var req struct {
			ShareCode             string `json:"share_code"`
			Name                  string `json:"name"`
			BossID                string `json:"boss_id"`
			BossHPPct             int    `json:"boss_hp_pct"`
			BossAtkPct            int    `json:"boss_atk_pct"`
			BossPersonality       string `json:"boss_personality"`
			FeintRatePct          int    `json:"feint_rate_pct"`
			EnableFreeLLMAdvisor  bool   `json:"enable_free_llm_advisor"`
			EnableSpringEasterEgg bool   `json:"enable_spring_easter_egg"`
		}
		if err := decodeJSONBody(r, &req, 64<<10); err != nil {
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
		now := s.nowFn()
		clean := sanitizePVETemplateInput(CustomPVETemplate{
			Name:                  req.Name,
			CreatorPlayerID:       p.PlayerID,
			CreatorNickname:       p.Nickname,
			BossID:                req.BossID,
			BossHPPct:             req.BossHPPct,
			BossAtkPct:            req.BossAtkPct,
			BossPersonality:       req.BossPersonality,
			FeintRatePct:          req.FeintRatePct,
			EnableFreeLLMAdvisor:  req.EnableFreeLLMAdvisor,
			EnableSpringEasterEgg: req.EnableSpringEasterEgg,
			UpdatedAt:             now,
		})

		existingCode := strings.ToUpper(strings.TrimSpace(req.ShareCode))
		if existingCode != "" {
			if old, exists := s.pveTemplates[existingCode]; exists && old.CreatorPlayerID == p.PlayerID {
				clean.TemplateID = old.TemplateID
				clean.ShareCode = old.ShareCode
				clean.PlaysCount = old.PlaysCount
				s.pveTemplates[old.ShareCode] = &clean
				s.mu.Unlock()
				_ = s.SaveSnapshot()
				writeJSON(w, http.StatusOK, map[string]any{"ok": true, "template": clean, "combat_bonus": 0})
				return
			}
		}

		ownedCount := 0
		for _, tpl := range s.pveTemplates {
			if tpl.CreatorPlayerID == p.PlayerID {
				ownedCount++
			}
		}
		if ownedCount >= MaxTemplatesPerPlayer {
			s.mu.Unlock()
			writeErr(w, http.StatusBadRequest, "template_limit_reached", "maximum 10 custom PVE templates per player")
			return
		}

		clean.TemplateID = "pve_" + randomHex(6)
		clean.ShareCode = s.generateShareCodeLocked()
		s.pveTemplates[clean.ShareCode] = &clean
		s.mu.Unlock()
		_ = s.SaveSnapshot()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"template":     clean,
			"share_code":   clean.ShareCode,
			"combat_bonus": 0,
		})

	default:
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "GET/POST required")
	}
}

func dayBucket(t time.Time) int {
	return fairplay.WeekBucket(t)*7 + int(t.UTC().Weekday())
}
