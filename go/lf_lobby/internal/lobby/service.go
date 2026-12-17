package lobby

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/luyuan-cpp/lingfuduiyi-server-platform/go/lf_lobby/internal/fairplay"
	"github.com/luyuan-cpp/lingfuduiyi-server-platform/go/lf_lobby/internal/payment"
)

type Config struct {
	Env                string
	BattleInternalURL  string
	BattlePublicWSURL  string
	SharedSecret       string
	StateFile          string
	PaymentConfig      payment.Config
	AuthConfig         AuthConfig
	ChinaNoISBNHideIAP bool
	RateLimitRPS       float64
	RateLimitBurst     float64
	NowFunc            func() time.Time
}

type OwnedCard struct {
	CardID string `json:"card_id"`
	Count  int    `json:"count"`
}

type PlayerDeck struct {
	DeckID  string   `json:"deck_id"`
	Name    string   `json:"name"`
	Faction string   `json:"faction"`
	HeroID  string   `json:"hero_id"`
	CardIDs []string `json:"card_ids"`
}

type PassProgress struct {
	VolumeID     string `json:"volume_id"`
	Owned        bool   `json:"owned"`
	XP           int    `json:"xp"`
	ClaimedTiers []int  `json:"claimed_tiers"`
	Expires      bool   `json:"expires"` // ALWAYS false
}

type LoadoutPreset struct {
	Slot        int    `json:"slot"` // 1..7 free 3-in-1 presets
	Name        string `json:"name"`
	DeckID      string `json:"deck_id"`
	SealID      string `json:"seal_id"`
	FormationID string `json:"formation_id"`
}

type EquippedCosmetics struct {
	BoardTheme  string `json:"board_theme"`
	HeroSkin    string `json:"hero_skin"`
	FXSkin      string `json:"fx_skin"`
	CardBack    string `json:"card_back"`
	CardFrame   string `json:"card_frame"`
	Finisher    string `json:"finisher"`
	TablePet    string `json:"table_pet"`
	ShareFrame  string `json:"share_frame"`
	Banner      string `json:"banner"`
	MVPPose     string `json:"mvp_pose"`
	Frame       string `json:"frame"`
	ChatBubble  string `json:"chat_bubble"`
	EmotePack   string `json:"emote_pack"`
	CombatBonus int    `json:"combat_bonus"` // ALWAYS 0
}

type PlayerAccount struct {
	PlayerID            string                  `json:"player_id"`
	Nickname            string                  `json:"nickname"`
	Channel             string                  `json:"channel"`
	PlatformTier        string                  `json:"platform_tier"`
	Token               string                  `json:"token"`
	Jade                int                     `json:"jade"`
	Dust                int                     `json:"dust"`
	Rating              int                     `json:"rating"`
	AdFreeForever       bool                    `json:"ad_free_forever"`
	AdWeekBucket        int                     `json:"ad_week_bucket"`
	AdWeekUsed          int                     `json:"ad_week_used"`
	LightCardExpiresAt  time.Time               `json:"light_card_expires_at"`
	LightTrialWeek      int                     `json:"light_trial_week"`
	LightTrialUsed      int                     `json:"light_trial_used"`
	TrialBoardThemeOnce string                  `json:"trial_board_theme_once"`
	TrialFinisherOnce   string                  `json:"trial_finisher_once"`
	OwnedItems          map[string]bool         `json:"owned_items"`
	RevokedItems        map[string]bool         `json:"revoked_items,omitempty"`
	CustomPVEDayBucket  int                     `json:"custom_pve_day_bucket,omitempty"`
	CustomPVERewardRuns int                     `json:"custom_pve_reward_runs,omitempty"`
	CardCollection      map[string]int          `json:"card_collection"`
	Decks               []PlayerDeck            `json:"decks"`
	ActiveDeckID        string                  `json:"active_deck_id"`
	ActiveSealID        string                  `json:"active_seal_id"`
	ActiveFormationID   string                  `json:"active_formation_id"`
	Loadouts            []LoadoutPreset         `json:"loadouts"`
	ActiveLoadoutSlot   int                     `json:"active_loadout_slot"`
	Equipped            EquippedCosmetics       `json:"equipped"`
	ActivePassVolumeID  string                  `json:"active_pass_volume_id"`
	PassProgressMap     map[string]*PassProgress `json:"pass_progress"`
	CloudSaveVersion    int                     `json:"cloud_save_version"`
	CloudSaveData       string                  `json:"cloud_save_data"`
	ReservoirLastWeek   int                     `json:"reservoir_last_week"`
	ReservoirBalance    int                     `json:"reservoir_balance"`
	FireworkWeek        int                     `json:"firework_week"`
	FireworkJadeEarned  int                     `json:"firework_jade_earned"`
	SeasonPoints        int                     `json:"season_points"`
	UnlockedBadges      map[string]bool         `json:"unlocked_badges"`
	OverflowRecallPts   int                     `json:"overflow_recall_pts"`
	MatchesPlayed       int                     `json:"matches_played"`
	MatchesWon          int                     `json:"matches_won"`
	FreePacks           int                     `json:"free_packs"`
	PacksOpened         int                     `json:"packs_opened"`
	TutorialClearedMask int                     `json:"tutorial_cleared_mask"`
	Tower               *TowerProgress          `json:"tower,omitempty"`
	Draft               *DraftRun               `json:"draft,omitempty"`
	ClearedPuzzles      map[string]bool         `json:"cleared_puzzles,omitempty"`
}

func (p *PlayerAccount) ensureMaps() {
	if p.OwnedItems == nil {
		p.OwnedItems = map[string]bool{}
	}
	if p.RevokedItems == nil {
		p.RevokedItems = map[string]bool{}
	}
	if p.CardCollection == nil {
		p.CardCollection = map[string]int{}
	}
	if p.PassProgressMap == nil {
		p.PassProgressMap = map[string]*PassProgress{}
	}
	if p.UnlockedBadges == nil {
		p.UnlockedBadges = map[string]bool{}
	}
	if p.ClearedPuzzles == nil {
		p.ClearedPuzzles = map[string]bool{}
	}
	if p.Rating <= 0 {
		p.Rating = fairplay.DefaultPlayerRating
	}
	if p.ActiveSealID == "" {
		p.ActiveSealID = fairplay.FreeDaoSeals[0].ID
	}
	if p.ActiveFormationID == "" {
		p.ActiveFormationID = fairplay.FreeFormations[0].ID
	}
	if len(p.Loadouts) == 0 {
		p.Loadouts = defaultLoadouts()
		p.ActiveLoadoutSlot = 1
	}
	p.Equipped.CombatBonus = 0
}

type RoomMember struct {
	PlayerID    string `json:"player_id"`
	Nickname    string `json:"nickname"`
	HeroID      string `json:"hero_id"`
	DeckID      string `json:"deck_id"`
	Ready       bool   `json:"ready"`
	IsHost      bool   `json:"is_host"`
	Channel     string `json:"channel"`
	BattleToken string `json:"battle_token,omitempty"`
}

type PartyVisualResonance struct {
	Active              bool   `json:"active"`
	SharedBoardTheme    string `json:"shared_board_theme"`
	SharedFXSkin        string `json:"shared_fx_skin"`
	SharedByPlayerID    string `json:"shared_by_player_id"`
	SharedByNickname    string `json:"shared_by_nickname"`
	CombatBonus         int    `json:"combat_bonus"` // ALWAYS 0
}

type LobbyRoom struct {
	RoomID          string               `json:"room_id"`
	RoomCode        string               `json:"room_code"`
	Mode            string               `json:"mode"` // coop_raid, duel_pvp, arena_table, tutorial, stance_shift, escort_rescue
	BoardID         string               `json:"board_id"`
	BossID          string               `json:"boss_id"`
	MinPlayers      int                  `json:"min_players"`
	MaxPlayers      int                  `json:"max_players"`
	HostPlayerID    string               `json:"host_player_id"`
	Status          string               `json:"status"` // waiting, in_battle, settled
	EnablePrep      bool                 `json:"enable_prep"`
	BanSlots        int                  `json:"ban_slots"` // 0..3
	HostFormationID string               `json:"host_formation_id"`
	TowerFloor          int                  `json:"tower_floor"`
	TowerRunID          int                  `json:"tower_run_id"`
	TowerWeekBucket     int                  `json:"tower_week_bucket"`
	TowerSigilIDs       []string             `json:"tower_sigil_ids"`
	RefinedCardIDs      []string             `json:"refined_card_ids,omitempty"`
	OverrideDeckCardIDs []string             `json:"override_deck_card_ids,omitempty"`
	DraftRunID          int                  `json:"draft_run_id,omitempty"`
	GhostOpponent       *battleGhostOpponent `json:"ghost_opponent,omitempty"`
	Puzzle              *battlePuzzleSpec    `json:"puzzle,omitempty"`
	WeeklyAffix         fairplay.WeeklyAffix `json:"weekly_affix"`
	CustomPVE       *CustomPVETemplate   `json:"custom_pve,omitempty"`
	Members         []RoomMember         `json:"members"`
	PartyResonance  PartyVisualResonance `json:"party_resonance"`
	SharedDLCBoards []string             `json:"shared_dlc_boards"`
	BattleWSURL     string               `json:"battle_ws_url"`
	CreatedAt       time.Time            `json:"created_at"`
}

type MatchTicket struct {
	TicketID      string   `json:"ticket_id"`
	Mode          string   `json:"mode"`
	TargetPlayers int      `json:"target_players"`
	PlayerIDs     []string `json:"player_ids"` // Atomic indivisible pre-made squad (1..4)
	BoardID       string   `json:"board_id"`
	BossID        string   `json:"boss_id"`
	Status        string   `json:"status"` // queued, matched, cancelled
	RoomCode      string   `json:"room_code"`
	RoomID        string   `json:"room_id"`
	EnqueuedAt    time.Time `json:"enqueued_at"`
}

type SettlePlayerResult struct {
	PlayerID       string `json:"player_id"`
	Won            bool   `json:"won"`
	DamageDealt    int    `json:"damage_dealt"`
	CardsPlayed    int    `json:"cards_played"`
	FireworksUsed  int    `json:"fireworks_used"`
	JadeGranted    int    `json:"jade_granted"`
	PassXPGranted  int    `json:"pass_xp_granted"`
	SeasonPtsAdded int    `json:"season_pts_added"`
}

type SettleResponse struct {
	OK           bool                 `json:"ok"`
	RoomID       string               `json:"room_id"`
	Idempotent   bool                 `json:"idempotent"`
	Mode         string               `json:"mode"`
	PlayerCount  int                  `json:"player_count"`
	Results      []SettlePlayerResult `json:"results"`
	CombatBonus  int                  `json:"combat_bonus"`
}

type Service struct {
	mu                sync.RWMutex
	cfg               Config
	stateFile         string
	httpClient        *http.Client
	paymentVerifier   *payment.Verifier
	nowFn             func() time.Time
	players           map[string]*PlayerAccount
	tokenToPlayer     map[string]string
	roomsByCode       map[string]*LobbyRoom
	roomsByID         map[string]*LobbyRoom
	matchQueue        []*MatchTicket
	matchTicketsByID  map[string]*MatchTicket
	processedReceipts map[string]string
	receiptGrants     map[string]*ReceiptGrantRecord
	pveTemplates      map[string]*CustomPVETemplate
	settledRooms      map[string]*SettleResponse
	mails             map[string][]*MailMessage
	friends           map[string][]string
	friendRequests    map[string][]*FriendRequest
	chatMessages      map[string][]*ChatMessage
	towerLeaderboard  map[int][]TowerLeaderboardEntry
	ghostPool         map[int][]GhostSnapshot
	customPuzzles     map[string]*CustomPuzzle
	rateMu            sync.Mutex
	rateBuckets       map[string]*rateBucket
}

func NewService(cfg Config) (*Service, error) {
	if err := fairplay.Validate(); err != nil {
		return nil, err
	}
	nowFn := cfg.NowFunc
	if nowFn == nil {
		nowFn = time.Now
	}
	payCfg := cfg.PaymentConfig
	if payCfg.Env == "" {
		payCfg.Env = cfg.Env
	}
	s := &Service{
		cfg:               cfg,
		stateFile:         cfg.StateFile,
		httpClient:        &http.Client{Timeout: 8 * time.Second},
		paymentVerifier:   payment.NewVerifier(payCfg),
		nowFn:             nowFn,
		players:           map[string]*PlayerAccount{},
		tokenToPlayer:     map[string]string{},
		roomsByCode:       map[string]*LobbyRoom{},
		roomsByID:         map[string]*LobbyRoom{},
		matchTicketsByID:  map[string]*MatchTicket{},
		processedReceipts: map[string]string{},
		receiptGrants:     map[string]*ReceiptGrantRecord{},
		pveTemplates:      map[string]*CustomPVETemplate{},
		settledRooms:      map[string]*SettleResponse{},
		mails:             map[string][]*MailMessage{},
		friends:           map[string][]string{},
		friendRequests:    map[string][]*FriendRequest{},
		chatMessages:      map[string][]*ChatMessage{},
		towerLeaderboard:  map[int][]TowerLeaderboardEntry{},
		ghostPool:         map[int][]GhostSnapshot{},
		customPuzzles:     map[string]*CustomPuzzle{},
		rateBuckets:       map[string]*rateBucket{},
	}
	if err := s.loadSnapshot(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.handleHealth)
	mux.HandleFunc("/api/v1/fairplay/audit", s.handleFairPlayAudit)
	mux.HandleFunc("/api/v1/catalog/cards", s.handleCardCatalog)
	mux.HandleFunc("/api/v1/auth/login", s.handleLogin)
	mux.HandleFunc("/api/v1/profile", s.handleProfile)
	mux.HandleFunc("/api/v1/cloudsave", s.handleCloudSave)
	mux.HandleFunc("/api/v1/decks/save", s.handleSaveDeck)
	mux.HandleFunc("/api/v1/cards/craft", s.handleCraftCard)
	mux.HandleFunc("/api/v1/cards/disenchant", s.handleDisenchantCard)
	mux.HandleFunc("/api/v1/store/catalog", s.handleStoreCatalog)
	mux.HandleFunc("/api/v1/store/purchase", s.handleStorePurchase)
	mux.HandleFunc("/api/v1/store/refund_revoke", s.handleStoreRefundRevoke)
	mux.HandleFunc("/api/v1/pve/templates", s.handlePVETemplates)
	mux.HandleFunc("/api/v1/cosmetics/equip", s.handleEquipCosmetic)
	mux.HandleFunc("/api/v1/ads/reward", s.handleAdReward)
	mux.HandleFunc("/api/v1/pass/volumes", s.handlePassVolumes)
	mux.HandleFunc("/api/v1/pass/activate", s.handlePassActivate)
	mux.HandleFunc("/api/v1/pass/claim", s.handlePassClaim)
	mux.HandleFunc("/api/v1/reservoir/claim", s.handleReservoirClaim)
	mux.HandleFunc("/api/v1/season/recall", s.handleSeasonRecall)
	mux.HandleFunc("/api/v1/rooms/create", s.handleRoomCreate)
	mux.HandleFunc("/api/v1/rooms/join", s.handleRoomJoin)
	mux.HandleFunc("/api/v1/rooms/leave", s.handleRoomLeave)
	mux.HandleFunc("/api/v1/rooms/start", s.handleRoomStart)
	mux.HandleFunc("/api/v1/rooms/reconnect", s.handleRoomReconnect)
	mux.HandleFunc("/api/v1/match/enqueue", s.handleMatchEnqueue)
	mux.HandleFunc("/api/v1/match/status", s.handleMatchStatus)
	mux.HandleFunc("/api/v1/match/cancel", s.handleMatchCancel)
	mux.HandleFunc("/api/v1/match/settle", s.handleMatchSettle)
	mux.HandleFunc("/api/v1/xuanming/catalog", s.handleXuanmingCatalog)
	mux.HandleFunc("/api/v1/loadouts", s.handleLoadouts)
	mux.HandleFunc("/api/v1/loadouts/save", s.handleSaveLoadout)
	mux.HandleFunc("/api/v1/trials/start", s.handleStartTrial)
	mux.HandleFunc("/api/v1/social/celebrate", s.handleSocialCelebrate)
	mux.HandleFunc("/api/v1/tower/state", s.handleTowerState)
	mux.HandleFunc("/api/v1/tower/start", s.handleTowerStart)
	mux.HandleFunc("/api/v1/tower/launch_floor", s.handleTowerLaunchFloor)
	mux.HandleFunc("/api/v1/tower/pick_sigil", s.handleTowerPickSigil)
	mux.HandleFunc("/api/v1/tower/deck_action", s.handleTowerDeckAction)
	mux.HandleFunc("/api/v1/tower/leaderboard", s.handleTowerLeaderboard)
	mux.HandleFunc("/api/v1/draft/state", s.handleDraftState)
	mux.HandleFunc("/api/v1/draft/start", s.handleDraftStart)
	mux.HandleFunc("/api/v1/draft/pick", s.handleDraftPick)
	mux.HandleFunc("/api/v1/draft/launch_battle", s.handleDraftLaunchBattle)
	mux.HandleFunc("/api/v1/puzzles", s.handlePuzzles)
	mux.HandleFunc("/api/v1/puzzles/launch", s.handlePuzzleLaunch)
	mux.HandleFunc("/api/v1/friends/request", s.handleFriendRequest)
	mux.HandleFunc("/api/v1/friends/respond", s.handleFriendRespond)
	mux.HandleFunc("/api/v1/friends/list", s.handleFriendsList)
	mux.HandleFunc("/api/v1/friends/invite_duel", s.handleFriendInviteDuel)
	mux.HandleFunc("/api/v1/chat/send", s.handleChatSend)
	mux.HandleFunc("/api/v1/chat/history", s.handleChatHistory)
	mux.HandleFunc("/api/v1/mail/list", s.handleMailList)
	mux.HandleFunc("/api/v1/mail/claim", s.handleMailClaim)
	mux.HandleFunc("/api/v1/packs/open", s.handlePackOpen)
	mux.HandleFunc("/api/v1/tutorial/progress", s.handleTutorialProgress)
	mux.HandleFunc("/api/v1/tutorial/complete", s.handleTutorialComplete)
	mux.HandleFunc("/api/v1/rank/leaderboard", s.handleRankLeaderboard)
	return withCORS(s.withRateLimit(mux))
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-LF-Signature, X-Platform-Channel")
		w.Header().Set("Access-Control-Max-Age", "86400")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func decodeJSONBody(r *http.Request, dst any, maxBytes int64) error {
	if maxBytes <= 0 {
		maxBytes = 256 << 10
	}
	return json.NewDecoder(io.LimitReader(r.Body, maxBytes)).Decode(dst)
}

func truncateRunes(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > max {
		return string(r[:max])
	}
	return string(r)
}

func validateSettleCallbackURL(raw string, r *http.Request) (string, error) {
	cb := strings.TrimSpace(raw)
	if cb == "" {
		return "http://" + r.Host + "/api/v1/match/settle", nil
	}
	u, err := url.Parse(cb)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", errors.New("settle_callback_url must be a clean http(s) URL")
	}
	if u.Path != "" && u.Path != "/api/v1/match/settle" && !strings.HasSuffix(u.Path, "/api/v1/match/settle") {
		return "", errors.New("settle_callback_url path must end with /api/v1/match/settle")
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return u.String(), nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return u.String(), nil
	}
	reqHost := r.Host
	if h, _, err := net.SplitHostPort(r.Host); err == nil && h != "" {
		reqHost = h
	}
	if reqHost != "" && strings.EqualFold(host, reqHost) {
		return u.String(), nil
	}
	return "", errors.New("settle_callback_url host not allowed")
}

func (s *Service) deleteRoomLocked(rm *LobbyRoom) {
	if rm == nil {
		return
	}
	delete(s.roomsByCode, rm.RoomCode)
	delete(s.roomsByID, rm.RoomID)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"ok": false, "error": code, "message": msg})
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func randomRoomCode() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	n := (int(b[0])<<16 | int(b[1])<<8 | int(b[2])) % 900000
	return fmt.Sprintf("%06d", 100000+n)
}

func signBytes(secret string, data []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(data)
	return hex.EncodeToString(mac.Sum(nil))
}

func verifySignature(secret string, data []byte, sig string) bool {
	if sig == "" {
		return false
	}
	expected := signBytes(secret, data)
	return hmac.Equal([]byte(strings.ToLower(strings.TrimSpace(sig))), []byte(expected))
}

func classifyPlatformTier(channel string) string {
	c := strings.ToLower(strings.TrimSpace(channel))
	switch c {
	case "steam", "steam_deck", "wegame", "epic", "taptap_pc", "itch", "desktop", "switch", "ps5", "xbox":
		return "pc_console"
	case "wechat_minigame", "douyin_minigame", "kuaishou_minigame", "qq_minigame",
		"bilibili_minigame", "alipay_minigame", "quickgame", "discord",
		"youtube_playables", "poki", "crazygames", "telegram", "webgl":
		return "minigame_web"
	default:
		return "mobile"
	}
}

func (s *Service) authPlayer(r *http.Request) (*PlayerAccount, bool) {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	tok := strings.TrimPrefix(auth, "Bearer ")
	tok = strings.TrimSpace(tok)
	if tok == "" {
		tok = strings.TrimSpace(r.URL.Query().Get("token"))
	}
	pid, ok := s.tokenToPlayer[tok]
	if !ok {
		return nil, false
	}
	p, ok := s.players[pid]
	return p, ok
}

func (s *Service) syncReservoirLocked(p *PlayerAccount, now time.Time) {
	wk := fairplay.WeekBucket(now)
	if p.ReservoirLastWeek == 0 {
		p.ReservoirLastWeek = wk
		p.ReservoirBalance = fairplay.ReservoirWeeklyGrant
		return
	}
	// Anti-clock-rollback guard: only advance if week strictly increased.
	if wk > p.ReservoirLastWeek {
		delta := wk - p.ReservoirLastWeek
		if delta > fairplay.ReservoirMaxWeeks {
			delta = fairplay.ReservoirMaxWeeks
		}
		p.ReservoirBalance += delta * fairplay.ReservoirWeeklyGrant
		if p.ReservoirBalance > fairplay.ReservoirMaxCap {
			p.ReservoirBalance = fairplay.ReservoirMaxCap
		}
		p.ReservoirLastWeek = wk
	}
}

func (s *Service) newPlayerLocked(playerID, nickname, channel string, now time.Time) *PlayerAccount {
	coll := make(map[string]int, len(fairplay.AllCards))
	for _, c := range fairplay.AllCards {
		if c.Collectible {
			coll[c.ID] = c.MaxCopies // Give full starter access for frictionless zero-grind deck building
		}
	}
	decks := []PlayerDeck{
		{DeckID: "starter-f01", Name: "青竹剑意（默认）", Faction: "f01", HeroID: "hero-01", CardIDs: append([]string(nil), fairplay.StarterDecks["f01"]...)},
		{DeckID: "starter-f02", Name: "星纹传令（默认）", Faction: "f02", HeroID: "hero-02", CardIDs: append([]string(nil), fairplay.StarterDecks["f02"]...)},
		{DeckID: "starter-f03", Name: "青炉回春（默认）", Faction: "f03", HeroID: "hero-03", CardIDs: append([]string(nil), fairplay.StarterDecks["f03"]...)},
	}
	passMap := map[string]*PassProgress{}
	for _, pv := range fairplay.PassVolumes {
		passMap[pv.ID] = &PassProgress{VolumeID: pv.ID, Owned: false, XP: 0, ClaimedTiers: []int{}, Expires: false}
	}
	p := &PlayerAccount{
		PlayerID:           playerID,
		Nickname:           nickname,
		Channel:            channel,
		PlatformTier:       classifyPlatformTier(channel),
		Token:              "lf_" + randomHex(16),
		Jade:               300,
		Dust:               400,
		Rating:             fairplay.DefaultPlayerRating,
		OwnedItems:         map[string]bool{},
		CardCollection:     coll,
		Decks:              decks,
		ActiveDeckID:       "starter-f01",
		ActiveSealID:       fairplay.FreeDaoSeals[0].ID,
		ActiveFormationID:  fairplay.FreeFormations[0].ID,
		Loadouts:           defaultLoadouts(),
		ActiveLoadoutSlot:  1,
		Equipped:           EquippedCosmetics{CombatBonus: 0},
		ActivePassVolumeID: fairplay.PassVolumes[0].ID,
		PassProgressMap:    passMap,
		CloudSaveVersion:   1,
		CloudSaveData:      "{}",
		ReservoirLastWeek:  fairplay.WeekBucket(now),
		ReservoirBalance:   fairplay.ReservoirWeeklyGrant,
		FireworkWeek:       fairplay.WeekBucket(now),
		UnlockedBadges:     map[string]bool{},
	}
	s.players[p.PlayerID] = p
	s.tokenToPlayer[p.Token] = p.PlayerID
	s.syncTowerLocked(p, now)
	s.seedWelcomeMailsLocked(p, now)
	return p
}

func (s *Service) buildProfileViewLocked(p *PlayerAccount, now time.Time) map[string]any {
	s.syncReservoirLocked(p, now)
	owned := make([]string, 0, len(p.OwnedItems))
	for k, v := range p.OwnedItems {
		if v {
			owned = append(owned, k)
		}
	}
	sort.Strings(owned)

	cards := make([]OwnedCard, 0, len(p.CardCollection))
	for k, cnt := range p.CardCollection {
		if cnt > 0 {
			cards = append(cards, OwnedCard{CardID: k, Count: cnt})
		}
	}
	sort.Slice(cards, func(i, j int) bool { return cards[i].CardID < cards[j].CardID })

	passes := make([]PassProgress, 0, len(fairplay.PassVolumes))
	for _, pv := range fairplay.PassVolumes {
		pr := p.PassProgressMap[pv.ID]
		if pr == nil {
			pr = &PassProgress{VolumeID: pv.ID, ClaimedTiers: []int{}, Expires: false}
		}
		passes = append(passes, *pr)
	}

	badges := make([]string, 0, len(p.UnlockedBadges))
	for b, ok := range p.UnlockedBadges {
		if ok {
			badges = append(badges, b)
		}
	}
	sort.Strings(badges)

	return map[string]any{
		"ok":                    true,
		"player_id":             p.PlayerID,
		"nickname":              p.Nickname,
		"channel":               p.Channel,
		"platform_tier":         p.PlatformTier,
		"token":                 p.Token,
		"jade":                  p.Jade,
		"dust":                  p.Dust,
		"rating":                p.Rating,
		"ad_free_forever":       p.AdFreeForever,
		"ad_week_remaining":     s.weeklyAdRemainingLocked(p, now),
		"light_card_active":     p.LightCardExpiresAt.After(now),
		"light_trial_remaining": s.lightTrialRemainingLocked(p, now),
		"trial_board_theme":     p.TrialBoardThemeOnce,
		"trial_finisher":        p.TrialFinisherOnce,
		"owned_items":           owned,
		"equipped":              p.Equipped,
		"active_deck_id":        p.ActiveDeckID,
		"active_seal_id":        p.ActiveSealID,
		"active_formation_id":   p.ActiveFormationID,
		"active_loadout_slot":   p.ActiveLoadoutSlot,
		"loadouts":              p.Loadouts,
		"decks":                 p.Decks,
		"owned_cards":           cards,
		"active_pass_volume_id": p.ActivePassVolumeID,
		"pass_volumes":          passes,
		"cloud_save_version":    p.CloudSaveVersion,
		"reservoir_balance":     p.ReservoirBalance,
		"reservoir_cap":         fairplay.ReservoirMaxCap,
		"season_points":         p.SeasonPoints,
		"overflow_recall_pts":   p.OverflowRecallPts,
		"unlocked_badges":       badges,
		"weekly_affix":          fairplay.CurrentWeeklyAffix(now),
		"current_season":        fairplay.CurrentSeasonBadge(now),
		"matches_played":        p.MatchesPlayed,
		"matches_won":           p.MatchesWon,
		"free_packs":            p.FreePacks,
		"tutorial_cleared_mask": p.TutorialClearedMask,
		"unclaimed_mail_count":  s.unclaimedMailCountLocked(p.PlayerID),
		"tower":                 *s.syncTowerLocked(p, now),
		"combat_bonus":          0,
	}
}

func (s *Service) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"service": "lingfuduiyi-lf-lobby",
		"redline": fairplay.CurrentRedlineAudit(),
	})
}

func (s *Service) handleFairPlayAudit(w http.ResponseWriter, _ *http.Request) {
	now := s.nowFn()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                true,
		"redlines":          fairplay.CurrentRedlineAudit(),
		"heroes":            fairplay.AllHeroes,
		"bosses":            fairplay.AllBosses,
		"boards":            fairplay.AllBoards,
		"weekly_affix":      fairplay.CurrentWeeklyAffix(now),
		"current_season":    fairplay.CurrentSeasonBadge(now),
		"season_badges":     fairplay.SeasonBadges,
		"supported_modes":   []string{"coop_raid", "duel_pvp", "arena_table", "tutorial", "stance_shift", "escort_rescue", "wuxing_tower"},
		"dao_seals":         fairplay.FreeDaoSeals,
		"formations":        fairplay.FreeFormations,
		"rotation_modes":    fairplay.FairRotationModes,
		"tower_sigils":      fairplay.TowerSigils,
		"tutorial_stages":   fairplay.TutorialStages,
		"min_room_players":  fairplay.MinRoomPlayers,
		"max_room_players":  fairplay.MaxRoomPlayers,
	})
}

func (s *Service) handleCardCatalog(w http.ResponseWriter, _ *http.Request) {
	type starterDeckEntry struct {
		Faction string   `json:"faction"`
		CardIDs []string `json:"card_ids"`
	}
	starters := []starterDeckEntry{
		{Faction: "f01", CardIDs: fairplay.StarterDecks["f01"]},
		{Faction: "f02", CardIDs: fairplay.StarterDecks["f02"]},
		{Faction: "f03", CardIDs: fairplay.StarterDecks["f03"]},
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"total_cards":   len(fairplay.AllCards),
		"cards":         fairplay.AllCards,
		"heroes":        fairplay.AllHeroes,
		"bosses":        fairplay.AllBosses,
		"boards":        fairplay.AllBoards,
		"starter_decks": starters,
	})
}

func (s *Service) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		AccountID   string `json:"account_id"`
		Nickname    string `json:"nickname"`
		Channel     string `json:"channel"`
		ChannelCode string `json:"channel_code"`
	}
	if err := decodeJSONBody(r, &req, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	channel := truncateRunes(req.Channel, 32)
	if channel == "" {
		channel = "guest"
	}
	accountID := truncateRunes(req.AccountID, 64)
	verifiedAccount, authErr := s.verifyChannelAuth(r.Context(), channel, accountID, req.ChannelCode)
	if authErr != nil {
		writeErr(w, http.StatusUnauthorized, "channel_auth_failed", authErr.Error())
		return
	}
	accountID = truncateRunes(verifiedAccount, 64)
	if accountID == "" {
		accountID = "dao_" + randomHex(4)
	}
	playerID := channel + ":" + accountID
	nickname := truncateRunes(req.Nickname, 32)
	if nickname == "" {
		nickname = "道友·" + accountID
	}

	s.mu.Lock()
	now := s.nowFn()
	p, exists := s.players[playerID]
	if !exists {
		p = s.newPlayerLocked(playerID, nickname, channel, now)
	} else {
		p.ensureMaps()
		if req.Nickname != "" {
			p.Nickname = nickname
		}
		if p.Token == "" {
			p.Token = "lf_" + randomHex(16)
		}
		s.tokenToPlayer[p.Token] = p.PlayerID
	}
	resp := s.buildProfileViewLocked(p, now)
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, resp)
}

func (s *Service) handleProfile(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	p, ok := s.authPlayer(r)
	if !ok {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	resp := s.buildProfileViewLocked(p, s.nowFn())
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, resp)
}

func (s *Service) handleCloudSave(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	p, ok := s.authPlayer(r)
	if !ok {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	if r.Method == http.MethodGet {
		resp := map[string]any{"ok": true, "version": p.CloudSaveVersion, "data": p.CloudSaveData}
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, resp)
		return
	}
	if r.Method != http.MethodPost {
		s.mu.Unlock()
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "GET/POST only")
		return
	}
	var req struct {
		ExpectedVersion int    `json:"expected_version"`
		Data            string `json:"data"`
	}
	if err := decodeJSONBody(r, &req, 128<<10); err != nil {
		s.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	if len(req.Data) > 128<<10 {
		s.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "payload_too_large", "cloudsave payload exceeds 128 KiB")
		return
	}
	if req.ExpectedVersion != p.CloudSaveVersion {
		cur := p.CloudSaveVersion
		s.mu.Unlock()
		writeJSON(w, http.StatusConflict, map[string]any{
			"ok": false, "error": "version_conflict", "current_version": cur,
		})
		return
	}
	p.CloudSaveVersion++
	p.CloudSaveData = req.Data
	ver := p.CloudSaveVersion
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": ver})
}

func (s *Service) handleSaveDeck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		DeckID  string   `json:"deck_id"`
		Name    string   `json:"name"`
		Faction string   `json:"faction"`
		HeroID  string   `json:"hero_id"`
		CardIDs []string `json:"card_ids"`
		SetActive bool   `json:"set_active"`
	}
	if err := decodeJSONBody(r, &req, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	req.Name = truncateRunes(req.Name, 40)
	if err := fairplay.ValidateDeck(req.Faction, req.CardIDs); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_deck", err.Error())
		return
	}
	s.mu.Lock()
	p, ok := s.authPlayer(r)
	if !ok {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	deckID := truncateRunes(req.DeckID, 48)
	if deckID == "" {
		deckID = "deck_" + randomHex(4)
	}
	heroID := req.HeroID
	if heroID == "" {
		switch req.Faction {
		case "f02":
			heroID = "hero-02"
		case "f03":
			heroID = "hero-03"
		default:
			heroID = "hero-01"
		}
	}
	d := PlayerDeck{DeckID: deckID, Name: req.Name, Faction: req.Faction, HeroID: heroID, CardIDs: req.CardIDs}
	replaced := false
	for i := range p.Decks {
		if p.Decks[i].DeckID == deckID {
			p.Decks[i] = d
			replaced = true
			break
		}
	}
	if !replaced {
		if len(p.Decks) >= 20 {
			s.mu.Unlock()
			writeErr(w, http.StatusBadRequest, "deck_limit_reached", "max 20 saved decks allowed")
			return
		}
		p.Decks = append(p.Decks, d)
	}
	if req.SetActive {
		p.ActiveDeckID = deckID
	}
	activeDeckID := p.ActiveDeckID
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deck": d, "active_deck_id": activeDeckID})
}

func (s *Service) handleCraftCard(w http.ResponseWriter, r *http.Request) {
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
	card, ok := fairplay.CardByID[req.CardID]
	if !ok || !card.Collectible {
		writeErr(w, http.StatusBadRequest, "non_craftable", "card is not craftable")
		return
	}
	dustCost := 40
	if card.Rarity == "rare" {
		dustCost = 100
	} else if card.Rarity == "legendary" {
		dustCost = 400
	}
	s.mu.Lock()
	p, ok := s.authPlayer(r)
	if !ok {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	if p.Dust < dustCost {
		s.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "insufficient_dust", "not enough dust")
		return
	}
	p.Dust -= dustCost
	p.CardCollection[card.ID]++
	cnt, dust := p.CardCollection[card.ID], p.Dust
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "card_id": card.ID, "count": cnt, "dust": dust})
}

func (s *Service) handleDisenchantCard(w http.ResponseWriter, r *http.Request) {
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
	card, ok := fairplay.CardByID[req.CardID]
	if !ok || !card.Collectible {
		writeErr(w, http.StatusBadRequest, "invalid_card", "card cannot be disenchanted")
		return
	}
	dustRefund := 20
	if card.Rarity == "rare" {
		dustRefund = 50
	} else if card.Rarity == "legendary" {
		dustRefund = 200
	}
	s.mu.Lock()
	p, ok := s.authPlayer(r)
	if !ok {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	if p.CardCollection[card.ID] <= 0 {
		s.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "not_owned", "card not owned")
		return
	}
	p.CardCollection[card.ID]--
	p.Dust += dustRefund
	cnt, dust := p.CardCollection[card.ID], p.Dust
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "card_id": card.ID, "count": cnt, "dust": dust})
}

type seriesQuote struct {
	SeriesID            string   `json:"series_id"`
	Name                string   `json:"name"`
	DiscountPct         int      `json:"discount_pct"`
	MissingItemIDs      []string `json:"missing_item_ids"`
	OriginalPriceCents  int      `json:"original_price_cents"`
	DiscountedCents     int      `json:"discounted_cents"`
	CombatBonus         int      `json:"combat_bonus"`
}

func computeSeriesQuoteLocked(p *PlayerAccount, seriesID string) seriesQuote {
	missing := []string{}
	orig := 0
	for _, it := range fairplay.StoreCatalog {
		if it.SeriesID == seriesID {
			if p == nil || !p.OwnedItems[it.ID] {
				missing = append(missing, it.ID)
				orig += it.PriceCents
			}
		}
	}
	discounted := (orig * 85) / 100 // Steam-style 8.5-off completion discount
	return seriesQuote{
		SeriesID:           seriesID,
		Name:               "新春招财全系列补齐包（8.5折）",
		DiscountPct:        15,
		MissingItemIDs:     missing,
		OriginalPriceCents: orig,
		DiscountedCents:    discounted,
		CombatBonus:        0,
	}
}

func (s *Service) handleStoreCatalog(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	p, _ := s.authPlayer(r)
	quote := computeSeriesQuoteLocked(p, "spring_wealth_series")
	reqChannel := strings.TrimSpace(r.Header.Get("X-Platform-Channel"))
	if reqChannel == "" && p != nil {
		reqChannel = p.Channel
	}
	s.mu.RUnlock()

	hideNoISBN := s.isNoISBNHiddenForChannel(reqChannel)
	items := fairplay.StoreCatalog
	ads := fairplay.RewardedAdPlacements
	bundles := []seriesQuote{quote}
	if hideNoISBN {
		filtered := make([]fairplay.StoreItem, 0, len(items))
		for _, it := range items {
			if it.PriceCents == 0 && it.PriceJade > 0 {
				filtered = append(filtered, it)
			}
		}
		items = filtered
		ads = []fairplay.RewardedAdPlacement{}
		bundles = []seriesQuote{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                    true,
		"items":                 items,
		"rewarded_ads":          ads,
		"series_bundles":        bundles,
		"iap_hidden_no_isbn":    hideNoISBN,
		"rewarded_ads_enabled":  !hideNoISBN,
		"combat_bonus_all_zero": true,
		"gacha_enabled":         false,
	})
}

func (s *Service) handleStorePurchase(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		ItemID           string `json:"item_id"`
		SeriesID         string `json:"series_id"`
		QuotedPriceCents int    `json:"quoted_price_cents"`
		Currency         string `json:"currency"` // cash, jade
		ReceiptID        string `json:"receipt_id"`
		PaymentProvider  string `json:"payment_provider"`
		ReceiptPayload   string `json:"receipt_payload"`
		ReceiptSignature string `json:"receipt_signature"`
		GiftToPlayerID   string `json:"gift_to_player_id"`
	}
	if err := decodeJSONBody(r, &req, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}

	// Phase 1: Validate request & compute authoritative amount without mutating state.
	s.mu.Lock()
	buyer, ok := s.authPlayer(r)
	if !ok {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	if s.isNoISBNHiddenForChannel(buyer.Channel) && (!strings.EqualFold(req.Currency, "jade") || strings.TrimSpace(req.GiftToPlayerID) != "") {
		s.mu.Unlock()
		writeErr(w, http.StatusForbidden, "iap_disabled_no_isbn", "cash purchase and gifting are physically disabled on domestic no-ISBN minigame channels")
		return
	}
	providerKey := strings.ToLower(strings.TrimSpace(req.PaymentProvider))
	if req.ReceiptID != "" {
		scopedKey := providerKey + "|" + req.ReceiptID
		if prev, dup := s.processedReceipts[scopedKey]; dup {
			s.mu.Unlock()
			writeJSON(w, http.StatusOK, map[string]any{
				"ok": true, "idempotent": true, "receipt_id": req.ReceiptID, "granted": prev, "combat_bonus": 0,
			})
			return
		}
		if prev, dup := s.processedReceipts[req.ReceiptID]; dup {
			s.mu.Unlock()
			writeJSON(w, http.StatusOK, map[string]any{
				"ok": true, "idempotent": true, "receipt_id": req.ReceiptID, "granted": prev, "combat_bonus": 0,
			})
			return
		}
	}

	recipient := buyer
	if strings.TrimSpace(req.GiftToPlayerID) != "" {
		target, exists := s.players[strings.TrimSpace(req.GiftToPlayerID)]
		if !exists {
			s.mu.Unlock()
			writeErr(w, http.StatusNotFound, "recipient_not_found", "gift target player not found")
			return
		}
		recipient = target
	}

	buyerID := buyer.PlayerID
	productID := req.ItemID
	cashAmountCents := 0
	if req.SeriesID != "" {
		productID = req.SeriesID
		quote := computeSeriesQuoteLocked(recipient, req.SeriesID)
		if len(quote.MissingItemIDs) == 0 {
			s.mu.Unlock()
			writeErr(w, http.StatusBadRequest, "series_already_owned", "all items in series already owned")
			return
		}
		if req.QuotedPriceCents > 0 && req.QuotedPriceCents != quote.DiscountedCents {
			s.mu.Unlock()
			writeJSON(w, http.StatusConflict, map[string]any{
				"ok": false, "error": "quote_mismatch", "expected_cents": quote.DiscountedCents,
			})
			return
		}
		cashAmountCents = quote.DiscountedCents
	} else {
		item, found := fairplay.FindStoreItem(req.ItemID)
		if !found {
			s.mu.Unlock()
			writeErr(w, http.StatusNotFound, "item_not_found", "unknown store item")
			return
		}
		if item.CombatBonus != 0 || item.IsGacha {
			s.mu.Unlock()
			writeErr(w, http.StatusForbidden, "fairplay_blocked", "P2W or gacha item prohibited")
			return
		}
		if recipient != buyer && !item.Giftable {
			s.mu.Unlock()
			writeErr(w, http.StatusBadRequest, "not_giftable", "item is not giftable")
			return
		}
		if !strings.EqualFold(req.Currency, "jade") {
			if item.PriceCents <= 0 {
				s.mu.Unlock()
				writeErr(w, http.StatusBadRequest, "invalid_price", "item requires jade purchase or valid cash price")
				return
			}
			cashAmountCents = item.PriceCents
		}
	}
	s.mu.Unlock()

	// Phase 2: Server-side channel receipt verification (lock released for outbound API verification).
	verifiedProvider := "jade"
	if cashAmountCents > 0 {
		vres, verr := s.paymentVerifier.Verify(r.Context(), payment.VerifyRequest{
			Provider:         req.PaymentProvider,
			ReceiptID:        req.ReceiptID,
			ReceiptPayload:   req.ReceiptPayload,
			ReceiptSignature: req.ReceiptSignature,
			PlayerID:         buyerID,
			ProductID:        productID,
			AmountCents:      cashAmountCents,
		})
		if verr != nil {
			writeErr(w, http.StatusForbidden, "payment_verification_failed", verr.Error())
			return
		}
		verifiedProvider = vres.Provider
	}

	// Phase 3: Re-lock, re-verify idempotency, and commit item grants atomically.
	s.mu.Lock()
	buyer = s.players[buyerID]
	if buyer == nil {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	if req.ReceiptID != "" {
		scopedKey := verifiedProvider + "|" + req.ReceiptID
		if prev, dup := s.processedReceipts[scopedKey]; dup {
			s.mu.Unlock()
			writeJSON(w, http.StatusOK, map[string]any{
				"ok": true, "idempotent": true, "receipt_id": req.ReceiptID, "granted": prev, "verified_provider": verifiedProvider, "combat_bonus": 0,
			})
			return
		}
		if prev, dup := s.processedReceipts[req.ReceiptID]; dup {
			s.mu.Unlock()
			writeJSON(w, http.StatusOK, map[string]any{
				"ok": true, "idempotent": true, "receipt_id": req.ReceiptID, "granted": prev, "verified_provider": verifiedProvider, "combat_bonus": 0,
			})
			return
		}
	}
	recipient = buyer
	if strings.TrimSpace(req.GiftToPlayerID) != "" {
		recipient = s.players[strings.TrimSpace(req.GiftToPlayerID)]
		if recipient == nil {
			s.mu.Unlock()
			writeErr(w, http.StatusNotFound, "recipient_not_found", "gift target player not found")
			return
		}
	}

	granted := []string{}
	paidCents := 0
	paidJade := 0

	if req.SeriesID != "" {
		quote := computeSeriesQuoteLocked(recipient, req.SeriesID)
		if len(quote.MissingItemIDs) == 0 {
			s.mu.Unlock()
			writeErr(w, http.StatusBadRequest, "series_already_owned", "all items in series already owned")
			return
		}
		if req.QuotedPriceCents > 0 && req.QuotedPriceCents != quote.DiscountedCents {
			s.mu.Unlock()
			writeJSON(w, http.StatusConflict, map[string]any{
				"ok": false, "error": "quote_mismatch", "expected_cents": quote.DiscountedCents,
			})
			return
		}
		for _, id := range quote.MissingItemIDs {
			recipient.OwnedItems[id] = true
			granted = append(granted, id)
		}
		paidCents = quote.DiscountedCents
	} else {
		item, _ := fairplay.FindStoreItem(req.ItemID)
		if strings.EqualFold(req.Currency, "jade") {
			if item.PriceJade <= 0 {
				s.mu.Unlock()
				writeErr(w, http.StatusBadRequest, "cash_only_item", "item cannot be bought with jade")
				return
			}
			if buyer.Jade < item.PriceJade {
				s.mu.Unlock()
				writeErr(w, http.StatusBadRequest, "insufficient_jade", "not enough jade")
				return
			}
			buyer.Jade -= item.PriceJade
			paidJade = item.PriceJade
		} else {
			paidCents = item.PriceCents
		}

		recipient.OwnedItems[item.ID] = true
		granted = append(granted, item.ID)
		if item.ID == "ad_free_forever_card" {
			recipient.AdFreeForever = true
		}
		if item.Category == "light_card" {
			now := s.nowFn()
			base := now
			if recipient.LightCardExpiresAt.After(base) {
				base = recipient.LightCardExpiresAt
			}
			days := 30
			upfrontJade := 180
			if item.ID == "light_card_90d" {
				days = 90
				upfrontJade = 540
				recipient.OwnedItems["frame_spring_lantern"] = true
			}
			recipient.LightCardExpiresAt = base.Add(time.Duration(days) * 24 * time.Hour)
			recipient.Jade += upfrontJade // Upfront non-daily gift; zero login clock-in!
		}
		if item.Category == "pass_volume" {
			pr := recipient.PassProgressMap[item.ID]
			if pr == nil {
				pr = &PassProgress{VolumeID: item.ID, ClaimedTiers: []int{}, Expires: false}
				recipient.PassProgressMap[item.ID] = pr
			}
			pr.Owned = true
			pr.Expires = false
		}
	}

	if req.ReceiptID != "" {
		scopedKey := verifiedProvider + "|" + req.ReceiptID
		s.processedReceipts[scopedKey] = strings.Join(granted, ",")
		s.receiptGrants[scopedKey] = &ReceiptGrantRecord{
			ReceiptID:   req.ReceiptID,
			Provider:    verifiedProvider,
			BuyerID:     buyer.PlayerID,
			RecipientID: recipient.PlayerID,
			Items:       append([]string(nil), granted...),
		}
	}
	jadeLeft := buyer.Jade
	recipientID := recipient.PlayerID
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                true,
		"idempotent":        false,
		"receipt_id":        req.ReceiptID,
		"verified_provider": verifiedProvider,
		"recipient_id":      recipientID,
		"granted":           granted,
		"paid_cents":        paidCents,
		"paid_jade":         paidJade,
		"buyer_jade":        jadeLeft,
		"combat_bonus":      0,
	})
}

func (s *Service) handleEquipCosmetic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		Slot   string `json:"slot"` // board_theme, hero_skin, fx_skin, card_back, banner, mvp_pose, frame, chat_bubble, emote_pack
		ItemID string `json:"item_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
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
	if req.ItemID != "" {
		item, found := fairplay.FindStoreItem(req.ItemID)
		if !found || item.CombatBonus != 0 {
			s.mu.Unlock()
			writeErr(w, http.StatusBadRequest, "invalid_cosmetic", "invalid item")
			return
		}
		if !p.OwnedItems[req.ItemID] && p.TrialBoardThemeOnce != req.ItemID && p.TrialFinisherOnce != req.ItemID {
			s.mu.Unlock()
			writeErr(w, http.StatusForbidden, "not_owned", "cosmetic not owned")
			return
		}
	}
	switch req.Slot {
	case "board_theme":
		p.Equipped.BoardTheme = req.ItemID
	case "hero_skin":
		p.Equipped.HeroSkin = req.ItemID
	case "fx_skin":
		p.Equipped.FXSkin = req.ItemID
	case "card_back":
		p.Equipped.CardBack = req.ItemID
	case "card_frame":
		p.Equipped.CardFrame = req.ItemID
	case "finisher":
		p.Equipped.Finisher = req.ItemID
	case "table_pet":
		p.Equipped.TablePet = req.ItemID
	case "share_frame":
		p.Equipped.ShareFrame = req.ItemID
	case "banner":
		p.Equipped.Banner = req.ItemID
	case "mvp_pose":
		p.Equipped.MVPPose = req.ItemID
	case "frame":
		p.Equipped.Frame = req.ItemID
	case "chat_bubble":
		p.Equipped.ChatBubble = req.ItemID
	case "emote_pack":
		p.Equipped.EmotePack = req.ItemID
	default:
		s.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "invalid_slot", "unsupported cosmetic slot")
		return
	}
	p.Equipped.CombatBonus = 0
	eq := p.Equipped
	// Refresh any waiting room resonance containing this player
	for _, rm := range s.roomsByID {
		for _, m := range rm.Members {
			if m.PlayerID == p.PlayerID {
				s.recomputeRoomResonanceLocked(rm)
				break
			}
		}
	}
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "equipped": eq, "combat_bonus": 0})
}

func (s *Service) handleAdReward(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		PlacementID string `json:"placement_id"`
		UserOptIn   bool   `json:"user_opt_in"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	if !req.UserOptIn {
		writeErr(w, http.StatusBadRequest, "opt_in_required", "rewarded ads must be explicitly initiated by player")
		return
	}
	pl, ok := fairplay.FindAdPlacement(req.PlacementID)
	if !ok || !pl.VoluntaryOnly || pl.IsForced || pl.CombatBonus != 0 {
		writeErr(w, http.StatusBadRequest, "invalid_placement", "unknown or non-compliant ad placement")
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
	rem := s.weeklyAdRemainingLocked(p, now)
	if rem <= 0 {
		s.mu.Unlock()
		writeErr(w, http.StatusTooManyRequests, "weekly_ad_pool_exhausted", "weekly voluntary ad pool (14/week) exhausted; resets Monday 05:00 UTC+8")
		return
	}
	p.AdWeekUsed++
	skipped := p.AdFreeForever && pl.SkippedByAdFree
	switch pl.RewardType {
	case "trial_board_skin":
		p.TrialBoardThemeOnce = "board_theme_spring_wealth"
		p.Equipped.BoardTheme = "board_theme_spring_wealth"
	case "trial_finisher":
		p.TrialFinisherOnce = "finisher_gold_toad"
		p.Equipped.Finisher = "finisher_gold_toad"
	case "post_match_jade_double":
		p.Jade += pl.RewardAmount
	}
	jade := p.Jade
	left := fairplay.WeeklyVoluntaryAdLimit - p.AdWeekUsed
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                 true,
		"placement_id":       pl.ID,
		"ad_skipped_by_card": skipped,
		"reward_type":        pl.RewardType,
		"reward_amount":      pl.RewardAmount,
		"weekly_remaining":   left,
		"jade":               jade,
		"combat_bonus":       0,
	})
}

func (s *Service) handlePassVolumes(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	p, ok := s.authPlayer(r)
	if !ok {
		s.mu.RUnlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	states := make([]PassProgress, 0, len(fairplay.PassVolumes))
	for _, pv := range fairplay.PassVolumes {
		pr := p.PassProgressMap[pv.ID]
		if pr == nil {
			pr = &PassProgress{VolumeID: pv.ID, ClaimedTiers: []int{}, Expires: false}
		}
		states = append(states, *pr)
	}
	active := p.ActivePassVolumeID
	s.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                    true,
		"active_pass_volume_id": active,
		"any_volume_expires":    false,
		"volumes":               fairplay.PassVolumes,
		"progress":              states,
	})
}

func (s *Service) handlePassActivate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		VolumeID string `json:"volume_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	if _, ok := fairplay.FindPassVolume(req.VolumeID); !ok {
		writeErr(w, http.StatusNotFound, "volume_not_found", "unknown pass volume")
		return
	}
	s.mu.Lock()
	p, ok := s.authPlayer(r)
	if !ok {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	p.ActivePassVolumeID = req.VolumeID
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "active_pass_volume_id": req.VolumeID, "prior_xp_preserved": true, "expires": false,
	})
}

func (s *Service) handlePassClaim(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		VolumeID string `json:"volume_id"`
		Tier     int    `json:"tier"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	pv, ok := fairplay.FindPassVolume(req.VolumeID)
	if !ok {
		writeErr(w, http.StatusNotFound, "volume_not_found", "unknown pass volume")
		return
	}
	s.mu.Lock()
	p, authed := s.authPlayer(r)
	if !authed {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	pr := p.PassProgressMap[pv.ID]
	if pr == nil {
		s.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "insufficient_xp", "not enough pass xp")
		return
	}
	claimedSet := map[int]bool{}
	for _, ct := range pr.ClaimedTiers {
		claimedSet[ct] = true
	}
	claimedNow := []int{}
	grantedItems := []string{}
	jadeAdded := 0
	for _, t := range pv.Tiers {
		if req.Tier != 0 && t.Tier != req.Tier {
			continue
		}
		if pr.XP < t.XPRequired {
			if req.Tier != 0 {
				s.mu.Unlock()
				writeErr(w, http.StatusBadRequest, "insufficient_xp", "not enough pass xp")
				return
			}
			continue
		}
		if claimedSet[t.Tier] {
			if req.Tier != 0 {
				s.mu.Unlock()
				writeErr(w, http.StatusConflict, "already_claimed", "tier already claimed")
				return
			}
			continue
		}
		pr.ClaimedTiers = append(pr.ClaimedTiers, t.Tier)
		claimedSet[t.Tier] = true
		claimedNow = append(claimedNow, t.Tier)
		p.Jade += t.RewardJade
		jadeAdded += t.RewardJade
		if t.RewardItemID != "" {
			p.OwnedItems[t.RewardItemID] = true
			grantedItems = append(grantedItems, t.RewardItemID)
		}
	}
	if len(claimedNow) == 0 {
		s.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "nothing_claimable", "no eligible unclaimed tiers")
		return
	}
	jade := p.Jade
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "volume_id": pv.ID, "claimed_tiers": claimedNow,
		"granted_items": grantedItems, "reward_jade": jadeAdded, "jade": jade, "combat_bonus": 0,
	})
}

func (s *Service) handleReservoirClaim(w http.ResponseWriter, r *http.Request) {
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
	s.syncReservoirLocked(p, s.nowFn())
	claimed := p.ReservoirBalance
	p.Jade += claimed
	p.ReservoirBalance = 0
	jade := p.Jade
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "claimed_jade": claimed, "jade": jade, "remaining_reservoir": 0, "cap": fairplay.ReservoirMaxCap,
	})
}

func (s *Service) handleSeasonRecall(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		BadgeID string `json:"badge_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	found := false
	for _, b := range fairplay.SeasonBadges {
		if b.ID == req.BadgeID {
			found = true
			break
		}
	}
	if !found {
		writeErr(w, http.StatusNotFound, "badge_not_found", "unknown season badge")
		return
	}
	s.mu.Lock()
	p, ok := s.authPlayer(r)
	if !ok {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	if p.UnlockedBadges[req.BadgeID] {
		s.mu.Unlock()
		writeErr(w, http.StatusConflict, "already_unlocked", "badge already unlocked")
		return
	}
	if p.OverflowRecallPts < 12 {
		s.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "insufficient_recall_pts", "need 12 overflow recall points")
		return
	}
	p.OverflowRecallPts -= 12
	p.UnlockedBadges[req.BadgeID] = true
	rem := p.OverflowRecallPts
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "badge_id": req.BadgeID, "overflow_recall_pts": rem, "combat_bonus": 0})
}

func (s *Service) recomputeRoomResonanceLocked(rm *LobbyRoom) {
	res := PartyVisualResonance{CombatBonus: 0}
	dlcSet := map[string]bool{}
	for _, m := range rm.Members {
		p := s.players[m.PlayerID]
		if p == nil {
			continue
		}
		if res.SharedBoardTheme == "" && p.Equipped.BoardTheme != "" {
			if it, ok := fairplay.FindStoreItem(p.Equipped.BoardTheme); ok && it.SharesVisualWithParty {
				res.Active = true
				res.SharedBoardTheme = it.ID
				res.SharedByPlayerID = p.PlayerID
				res.SharedByNickname = p.Nickname
			}
		}
		if res.SharedFXSkin == "" && p.Equipped.FXSkin != "" {
			if it, ok := fairplay.FindStoreItem(p.Equipped.FXSkin); ok && it.SharesVisualWithParty {
				res.Active = true
				res.SharedFXSkin = it.ID
				if res.SharedByPlayerID == "" {
					res.SharedByPlayerID = p.PlayerID
					res.SharedByNickname = p.Nickname
				}
			}
		}
		for _, it := range fairplay.StoreCatalog {
			if it.SharesDLCAccessWithParty && p.OwnedItems[it.ID] && it.UnlocksBoardID != "" {
				dlcSet[it.UnlocksBoardID] = true
			}
		}
	}
	rm.PartyResonance = res
	rm.SharedDLCBoards = make([]string, 0, len(dlcSet))
	for b := range dlcSet {
		rm.SharedDLCBoards = append(rm.SharedDLCBoards, b)
	}
	sort.Strings(rm.SharedDLCBoards)
}

func (s *Service) createRoomLocked(host *PlayerAccount, mode, boardID, bossID, heroID, deckID string) (*LobbyRoom, error) {
	if mode == "" {
		mode = "coop_raid"
	}
	switch mode {
	case "coop_raid", "duel_pvp", "arena_table", "tutorial", "stance_shift", "escort_rescue", "wuxing_tower",
		"draft_ghost", "async_ghost", "landlord_1v2", "duo_2v2", "blitz_sync", "puzzle_lab":
	default:
		return nil, fmt.Errorf("unsupported mode: %s", mode)
	}
	if boardID == "" {
		boardID = "board-01"
	}
	// Check DLC board entitlement (host ownership unlocks for entire 1-5 squad; tower, tutorial, draft & puzzle stay 100% free!)
	if mode != "wuxing_tower" && mode != "tutorial" && mode != "draft_ghost" && mode != "async_ghost" && mode != "puzzle_lab" {
		for _, bd := range fairplay.AllBoards {
			if bd.ID == boardID && bd.DLCID != "" && !host.OwnedItems[bd.DLCID] {
				return nil, fmt.Errorf("board %s requires host DLC %s", boardID, bd.DLCID)
			}
		}
	}
	if bossID == "" {
		bossID = "enemy-01"
		for _, bs := range fairplay.AllBosses {
			if bs.BoardID == boardID {
				bossID = bs.ID
				break
			}
		}
	}
	if deckID == "" {
		deckID = host.ActiveDeckID
	}
	if heroID == "" {
		heroID = "hero-01"
		for _, dk := range host.Decks {
			if dk.DeckID == deckID {
				heroID = dk.HeroID
				break
			}
		}
	}

	maxP := fairplay.MaxRoomPlayers // 5 elastic max!
	switch mode {
	case "duel_pvp", "stance_shift", "blitz_sync":
		maxP = 2
	case "landlord_1v2":
		maxP = 3
	case "duo_2v2":
		maxP = 4
	case "tutorial", "draft_ghost", "async_ghost", "puzzle_lab":
		maxP = 1
	}

	code := randomRoomCode()
	for s.roomsByCode[code] != nil {
		code = randomRoomCode()
	}
	rm := &LobbyRoom{
		RoomID:          "rm_" + randomHex(6),
		RoomCode:        code,
		Mode:            mode,
		BoardID:         boardID,
		BossID:          bossID,
		MinPlayers:      fairplay.MinRoomPlayers, // 1 player can always launch!
		MaxPlayers:      maxP,
		HostPlayerID:    host.PlayerID,
		HostFormationID: host.ActiveFormationID,
		Status:          "waiting",
		WeeklyAffix:     fairplay.CurrentWeeklyAffix(s.nowFn()),
		Members: []RoomMember{{
			PlayerID: host.PlayerID,
			Nickname: host.Nickname,
			HeroID:   heroID,
			DeckID:   deckID,
			Ready:    true,
			IsHost:   true,
			Channel:  host.Channel,
		}},
		CreatedAt: s.nowFn().UTC(),
	}
	s.recomputeRoomResonanceLocked(rm)
	s.roomsByCode[rm.RoomCode] = rm
	s.roomsByID[rm.RoomID] = rm
	return rm, nil
}

func (s *Service) handleRoomCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		Mode            string `json:"mode"`
		BoardID         string `json:"board_id"`
		BossID          string `json:"boss_id"`
		HeroID          string `json:"hero_id"`
		DeckID          string `json:"deck_id"`
		EnablePrep      bool   `json:"enable_prep"`
		BanSlots        int    `json:"ban_slots"`
		PVETemplateCode string `json:"pve_template_code"`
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
	var customTpl *CustomPVETemplate
	if code := strings.ToUpper(strings.TrimSpace(req.PVETemplateCode)); code != "" {
		tpl, exists := s.pveTemplates[code]
		if !exists {
			s.mu.Unlock()
			writeErr(w, http.StatusNotFound, "template_not_found", "custom pve share code not found")
			return
		}
		tpl.PlaysCount++
		cp := *tpl
		customTpl = &cp
		if req.Mode == "" {
			req.Mode = "coop_raid"
		}
		if req.BossID == "" {
			req.BossID = cp.BossID
		}
	}
	rm, err := s.createRoomLocked(p, req.Mode, req.BoardID, req.BossID, req.HeroID, req.DeckID)
	if err == nil {
		rm.EnablePrep = req.EnablePrep
		rm.CustomPVE = customTpl
		if req.BanSlots > 0 && req.BanSlots <= 3 {
			rm.BanSlots = req.BanSlots
			rm.EnablePrep = true
		}
	}
	s.mu.Unlock()
	if err != nil {
		writeErr(w, http.StatusForbidden, "room_create_denied", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "room": rm})
}

func (s *Service) handleRoomJoin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		RoomCode string `json:"room_code"`
		HeroID   string `json:"hero_id"`
		DeckID   string `json:"deck_id"`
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
	rm := s.roomsByCode[strings.TrimSpace(req.RoomCode)]
	if rm == nil {
		s.mu.Unlock()
		writeErr(w, http.StatusNotFound, "room_not_found", "room code not found")
		return
	}
	if rm.Status != "waiting" {
		s.mu.Unlock()
		writeErr(w, http.StatusConflict, "room_already_started", "battle already started")
		return
	}
	already := false
	for _, m := range rm.Members {
		if m.PlayerID == p.PlayerID {
			already = true
			break
		}
	}
	if !already {
		if len(rm.Members) >= rm.MaxPlayers {
			s.mu.Unlock()
			writeErr(w, http.StatusConflict, "room_full", fmt.Sprintf("room max capacity is %d", rm.MaxPlayers))
			return
		}
		deckID := req.DeckID
		if deckID == "" {
			deckID = p.ActiveDeckID
		}
		heroID := req.HeroID
		if heroID == "" {
			heroID = "hero-01"
			for _, dk := range p.Decks {
				if dk.DeckID == deckID {
					heroID = dk.HeroID
					break
				}
			}
		}
		rm.Members = append(rm.Members, RoomMember{
			PlayerID: p.PlayerID,
			Nickname: p.Nickname,
			HeroID:   heroID,
			DeckID:   deckID,
			Ready:    true,
			Channel:  p.Channel,
		})
	}
	s.recomputeRoomResonanceLocked(rm)
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "room": rm})
}

func (s *Service) handleRoomLeave(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		RoomCode string `json:"room_code"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	s.mu.Lock()
	p, ok := s.authPlayer(r)
	if !ok {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	rm := s.roomsByCode[strings.TrimSpace(req.RoomCode)]
	if rm != nil {
		filtered := make([]RoomMember, 0, len(rm.Members))
		for _, m := range rm.Members {
			if m.PlayerID != p.PlayerID {
				filtered = append(filtered, m)
			}
		}
		rm.Members = filtered
		if len(rm.Members) == 0 {
			delete(s.roomsByCode, rm.RoomCode)
			delete(s.roomsByID, rm.RoomID)
		} else {
			if rm.HostPlayerID == p.PlayerID {
				rm.HostPlayerID = rm.Members[0].PlayerID
				rm.Members[0].IsHost = true
			}
			s.recomputeRoomResonanceLocked(rm)
		}
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

type battleCreatePlayer struct {
	PlayerID    string   `json:"player_id"`
	Nickname    string   `json:"nickname"`
	HeroID      string   `json:"hero_id"`
	Faction     string   `json:"faction"`
	Team        string   `json:"team,omitempty"`
	Role        string   `json:"role,omitempty"`
	SealID      string   `json:"seal_id"`
	FormationID string   `json:"formation_id"`
	CardFrameID string   `json:"card_frame_id"`
	FinisherID  string   `json:"finisher_id"`
	TablePetID  string   `json:"table_pet_id"`
	DeckCardIDs []string `json:"deck_card_ids"`
	BattleToken string   `json:"battle_token"`
}

type battleCreateReq struct {
	RoomID            string               `json:"room_id"`
	RoomCode          string               `json:"room_code"`
	Mode              string               `json:"mode"`
	BoardID           string               `json:"board_id"`
	BossID            string               `json:"boss_id"`
	HostFormationID   string               `json:"host_formation_id"`
	EnablePrep        bool                 `json:"enable_prep"`
	BanSlots          int                  `json:"ban_slots"`
	TowerFloor        int                  `json:"tower_floor"`
	TowerRunID        int                  `json:"tower_run_id"`
	TowerWeekBucket   int                  `json:"tower_week_bucket"`
	TowerSigilIDs     []string             `json:"tower_sigil_ids"`
	RefinedCardIDs    []string             `json:"refined_card_ids,omitempty"`
	DraftRunID        int                  `json:"draft_run_id,omitempty"`
	GhostOpponent     *battleGhostOpponent `json:"ghost_opponent,omitempty"`
	Puzzle            *battlePuzzleSpec    `json:"puzzle,omitempty"`
	WeeklyAffixID     string               `json:"weekly_affix_id"`
	WeeklyAffixName   string               `json:"weekly_affix_name"`
	SharedBoardTheme  string               `json:"shared_board_theme"`
	SharedFXSkin      string               `json:"shared_fx_skin"`
	FillAIOpponent    bool                 `json:"fill_ai_opponent"`
	SettleCallbackURL string               `json:"settle_callback_url"`
	CombatBonus       int                  `json:"combat_bonus"`
	CustomPVE         *CustomPVETemplate   `json:"custom_pve,omitempty"`
	Players           []battleCreatePlayer `json:"players"`
}

func (s *Service) startBattleRoom(rm *LobbyRoom, callbackBaseURL string) error {
	s.mu.Lock()
	if len(rm.Members) < fairplay.MinRoomPlayers || len(rm.Members) > fairplay.MaxRoomPlayers {
		s.mu.Unlock()
		return fmt.Errorf("room player count %d outside elastic 1..5 bounds", len(rm.Members))
	}
	s.recomputeRoomResonanceLocked(rm)
	playersPayload := make([]battleCreatePlayer, 0, len(rm.Members))
	for i := range rm.Members {
		m := &rm.Members[i]
		m.BattleToken = "bt_" + randomHex(12)
		p := s.players[m.PlayerID]
		faction := "f01"
		deckIDs := fairplay.StarterDecks["f01"]
		sealID := fairplay.FreeDaoSeals[0].ID
		formID := fairplay.FreeFormations[0].ID
		cardFrame, finisher, tablePet := "", "", ""
		if p != nil {
			sealID = p.ActiveSealID
			formID = p.ActiveFormationID
			cardFrame = p.Equipped.CardFrame
			finisher = p.Equipped.Finisher
			tablePet = p.Equipped.TablePet
			for _, dk := range p.Decks {
				if dk.DeckID == m.DeckID {
					faction = dk.Faction
					deckIDs = dk.CardIDs
					break
				}
			}
			// Clear one-match trial cosmetics once consumed into battle
			if p.TrialBoardThemeOnce != "" {
				if p.Equipped.BoardTheme == p.TrialBoardThemeOnce && !p.OwnedItems[p.TrialBoardThemeOnce] {
					p.Equipped.BoardTheme = ""
				}
				p.TrialBoardThemeOnce = ""
			}
			if p.TrialFinisherOnce != "" {
				if p.Equipped.Finisher == p.TrialFinisherOnce && !p.OwnedItems[p.TrialFinisherOnce] {
					p.Equipped.Finisher = ""
				}
				p.TrialFinisherOnce = ""
			}
		}
		// Fair rotation modes always use balanced free starter decks (zero collection barrier!)
		if rm.Mode == "stance_shift" || rm.Mode == "escort_rescue" {
			deckIDs = fairplay.StarterDecks[faction]
		}
		if len(rm.OverrideDeckCardIDs) > 0 && i == 0 {
			deckIDs = rm.OverrideDeckCardIDs
		}
		team, role := "", ""
		if rm.Mode == "landlord_1v2" {
			if i == 0 {
				team = "A"
				role = "landlord"
			} else {
				team = "B"
				role = "challenger"
			}
		} else if rm.Mode == "duo_2v2" {
			if i < 2 {
				team = "A"
			} else {
				team = "B"
			}
		}
		playersPayload = append(playersPayload, battleCreatePlayer{
			PlayerID:    m.PlayerID,
			Nickname:    m.Nickname,
			HeroID:      m.HeroID,
			Faction:     faction,
			Team:        team,
			Role:        role,
			SealID:      sealID,
			FormationID: formID,
			CardFrameID: cardFrame,
			FinisherID:  finisher,
			TablePetID:  tablePet,
			DeckCardIDs: deckIDs,
			BattleToken: m.BattleToken,
		})
	}
	fillAI := rm.Mode == "tutorial" ||
		((rm.Mode == "duel_pvp" || rm.Mode == "stance_shift" || rm.Mode == "blitz_sync") && len(rm.Members) == 1) ||
		(rm.Mode == "landlord_1v2" && len(rm.Members) < 3) ||
		(rm.Mode == "duo_2v2" && len(rm.Members) < 4)
	bReq := battleCreateReq{
		RoomID:            rm.RoomID,
		RoomCode:          rm.RoomCode,
		Mode:              rm.Mode,
		BoardID:           rm.BoardID,
		BossID:            rm.BossID,
		HostFormationID:   rm.HostFormationID,
		EnablePrep:        rm.EnablePrep,
		BanSlots:          rm.BanSlots,
		TowerFloor:        rm.TowerFloor,
		TowerRunID:        rm.TowerRunID,
		TowerWeekBucket:   rm.TowerWeekBucket,
		TowerSigilIDs:     rm.TowerSigilIDs,
		RefinedCardIDs:    rm.RefinedCardIDs,
		DraftRunID:        rm.DraftRunID,
		GhostOpponent:     rm.GhostOpponent,
		Puzzle:            rm.Puzzle,
		WeeklyAffixID:     rm.WeeklyAffix.ID,
		WeeklyAffixName:   rm.WeeklyAffix.Name,
		SharedBoardTheme:  rm.PartyResonance.SharedBoardTheme,
		SharedFXSkin:      rm.PartyResonance.SharedFXSkin,
		FillAIOpponent:    fillAI,
		SettleCallbackURL: callbackBaseURL,
		CombatBonus:       0,
		CustomPVE:         rm.CustomPVE,
		Players:           playersPayload,
	}
	s.mu.Unlock()

	if strings.TrimSpace(s.cfg.BattleInternalURL) != "" {
		raw, _ := json.Marshal(bReq)
		req, err := http.NewRequest(http.MethodPost, strings.TrimRight(s.cfg.BattleInternalURL, "/")+"/internal/rooms", bytes.NewReader(raw))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-LF-Signature", signBytes(s.cfg.SharedSecret, raw))
		resp, err := s.httpClient.Do(req)
		if err != nil {
			return fmt.Errorf("battle server unreachable: %w", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 300 {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
			return fmt.Errorf("battle server rejected room (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
		}
	}

	s.mu.Lock()
	rm.Status = "in_battle"
	rm.BattleWSURL = strings.TrimRight(s.cfg.BattlePublicWSURL, "/") + "/ws/battle"
	s.mu.Unlock()
	return nil
}

func (s *Service) handleRoomStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		RoomCode          string `json:"room_code"`
		SettleCallbackURL string `json:"settle_callback_url"`
	}
	if err := decodeJSONBody(r, &req, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	cbURL, cbErr := validateSettleCallbackURL(req.SettleCallbackURL, r)
	if cbErr != nil {
		writeErr(w, http.StatusBadRequest, "invalid_settle_callback_url", cbErr.Error())
		return
	}
	s.mu.RLock()
	p, ok := s.authPlayer(r)
	if !ok {
		s.mu.RUnlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	rm := s.roomsByCode[strings.TrimSpace(req.RoomCode)]
	if rm == nil {
		s.mu.RUnlock()
		writeErr(w, http.StatusNotFound, "room_not_found", "room not found")
		return
	}
	if rm.HostPlayerID != p.PlayerID {
		s.mu.RUnlock()
		writeErr(w, http.StatusForbidden, "host_only", "only room host can start battle")
		return
	}
	s.mu.RUnlock()

	if err := s.startBattleRoom(rm, cbURL); err != nil {
		writeErr(w, http.StatusBadGateway, "battle_start_failed", err.Error())
		return
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "room": rm})
}

func (s *Service) handleRoomReconnect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		RoomID string `json:"room_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.authPlayer(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	rm := s.roomsByID[strings.TrimSpace(req.RoomID)]
	if rm == nil || rm.Status != "in_battle" {
		writeErr(w, http.StatusNotFound, "no_active_battle", "active battle room not found")
		return
	}
	for _, m := range rm.Members {
		if m.PlayerID == p.PlayerID {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok": true, "room_id": rm.RoomID, "battle_ws_url": rm.BattleWSURL,
				"player_id": p.PlayerID, "battle_token": m.BattleToken,
			})
			return
		}
	}
	writeErr(w, http.StatusForbidden, "not_in_room", "player is not a member of this room")
}

// Elastic 1..5 matchmaking supporting indivisible pre-made squads (2..4 players) + solo backfill!
func (s *Service) handleMatchEnqueue(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		Mode            string   `json:"mode"`
		TargetPlayers   int      `json:"target_players"` // 1..5 elastic!
		SquadPlayerIDs  []string `json:"squad_player_ids"`
		BoardID         string   `json:"board_id"`
		BossID          string   `json:"boss_id"`
		AutoStart       bool     `json:"auto_start"`
		SettleCallback  string   `json:"settle_callback_url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	s.mu.Lock()
	leader, ok := s.authPlayer(r)
	if !ok {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	mode := req.Mode
	if mode == "" {
		mode = "coop_raid"
	}
	target := req.TargetPlayers
	if target < fairplay.MinRoomPlayers || target > fairplay.MaxRoomPlayers {
		target = fairplay.MaxRoomPlayers
	}
	if mode == "duel_pvp" && target > 2 {
		target = 2
	}
	members := []string{leader.PlayerID}
	seen := map[string]bool{leader.PlayerID: true}
	for _, pid := range req.SquadPlayerIDs {
		pid = strings.TrimSpace(pid)
		if pid == "" || seen[pid] {
			continue
		}
		if s.players[pid] == nil {
			s.mu.Unlock()
			writeErr(w, http.StatusNotFound, "squad_member_missing", "unknown player in squad: "+pid)
			return
		}
		seen[pid] = true
		members = append(members, pid)
	}
	if len(members) > target {
		s.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "squad_exceeds_target", "squad size exceeds target_players")
		return
	}
	// Xuanming PvP matchmaking guardrails: reject 4-stacks in 5-player PvP pools & enforce 500-Elo spread cap
	if mode == "arena_table" && target == 5 && len(members) == 4 {
		s.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "pvp_4stack_disallowed_in_5p", "5-player competitive table does not accept 4-player pre-made stacks (play 4p or add a 5th)")
		return
	}
	if (mode == "duel_pvp" || mode == "arena_table") && len(members) >= 2 {
		minR, maxR := s.players[members[0]].Rating, s.players[members[0]].Rating
		for _, pid := range members[1:] {
			r := s.players[pid].Rating
			if r < minR { minR = r }
			if r > maxR { maxR = r }
		}
		if maxR-minR > fairplay.PartyRatingGapMax {
			s.mu.Unlock()
			writeErr(w, http.StatusBadRequest, "party_rating_gap_too_large", "squad rating spread exceeds 500 Elo cap")
			return
		}
	}
	cb := ""
	if req.AutoStart {
		validated, cbErr := validateSettleCallbackURL(req.SettleCallback, r)
		if cbErr != nil {
			s.mu.Unlock()
			writeErr(w, http.StatusBadRequest, "invalid_settle_callback_url", cbErr.Error())
			return
		}
		cb = validated
	}
	ticket := &MatchTicket{
		TicketID:      "mt_" + randomHex(6),
		Mode:          mode,
		TargetPlayers: target,
		PlayerIDs:     members,
		BoardID:       req.BoardID,
		BossID:        req.BossID,
		Status:        "queued",
		EnqueuedAt:    s.nowFn().UTC(),
	}
	s.matchTicketsByID[ticket.TicketID] = ticket
	s.matchQueue = append(s.matchQueue, ticket)

	matchedRoom := s.tryMatchElasticLocked(mode, target)
	s.mu.Unlock()

	if matchedRoom != nil && req.AutoStart {
		if err := s.startBattleRoom(matchedRoom, cb); err != nil {
			s.mu.Lock()
			s.deleteRoomLocked(matchedRoom)
			s.mu.Unlock()
			writeErr(w, http.StatusBadGateway, "battle_start_failed", err.Error())
			return
		}
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ticket": ticket, "room": matchedRoom})
}

// tryMatchElasticLocked packs indivisible pre-made squads + solos to hit exact target (1..5).
func (s *Service) tryMatchElasticLocked(mode string, target int) *LobbyRoom {
	candidates := make([]*MatchTicket, 0)
	for _, t := range s.matchQueue {
		if t.Status == "queued" && t.Mode == mode && t.TargetPlayers == target {
			candidates = append(candidates, t)
		}
	}
	// Exact subset sum for small target <= 5 (keeps every pre-made squad 100% atomic!)
	chosen := findExactPack(candidates, target)
	if len(chosen) == 0 {
		return nil
	}
	firstPlayer := s.players[chosen[0].PlayerIDs[0]]
	boardID := chosen[0].BoardID
	bossID := chosen[0].BossID
	rm, err := s.createRoomLocked(firstPlayer, mode, boardID, bossID, "", "")
	if err != nil {
		return nil
	}
	for _, tk := range chosen {
		for _, pid := range tk.PlayerIDs {
			if pid == firstPlayer.PlayerID {
				continue
			}
			pl := s.players[pid]
			if pl == nil {
				continue
			}
			heroID := "hero-01"
			for _, dk := range pl.Decks {
				if dk.DeckID == pl.ActiveDeckID {
					heroID = dk.HeroID
					break
				}
			}
			rm.Members = append(rm.Members, RoomMember{
				PlayerID: pl.PlayerID,
				Nickname: pl.Nickname,
				HeroID:   heroID,
				DeckID:   pl.ActiveDeckID,
				Ready:    true,
				Channel:  pl.Channel,
			})
		}
		tk.Status = "matched"
		tk.RoomCode = rm.RoomCode
		tk.RoomID = rm.RoomID
	}
	s.recomputeRoomResonanceLocked(rm)
	keptQueue := s.matchQueue[:0]
	for _, qt := range s.matchQueue {
		if qt.Status == "queued" {
			keptQueue = append(keptQueue, qt)
		}
	}
	s.matchQueue = keptQueue
	return rm
}

func findExactPack(tickets []*MatchTicket, target int) []*MatchTicket {
	var res []*MatchTicket
	var dfs func(idx, sum int, cur []*MatchTicket) bool
	dfs = func(idx, sum int, cur []*MatchTicket) bool {
		if sum == target {
			res = append([]*MatchTicket(nil), cur...)
			return true
		}
		if sum > target || idx >= len(tickets) {
			return false
		}
		if dfs(idx+1, sum+len(tickets[idx].PlayerIDs), append(cur, tickets[idx])) {
			return true
		}
		return dfs(idx+1, sum, cur)
	}
	dfs(0, 0, nil)
	return res
}

func (s *Service) handleMatchStatus(w http.ResponseWriter, r *http.Request) {
	tid := strings.TrimSpace(r.URL.Query().Get("ticket_id"))
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.authPlayer(r); !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	tk := s.matchTicketsByID[tid]
	if tk == nil {
		writeErr(w, http.StatusNotFound, "ticket_not_found", "unknown match ticket")
		return
	}
	var rm *LobbyRoom
	if tk.RoomID != "" {
		rm = s.roomsByID[tk.RoomID]
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ticket": tk, "room": rm})
}

func (s *Service) handleMatchCancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	var req struct {
		TicketID string `json:"ticket_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	s.mu.Lock()
	p, ok := s.authPlayer(r)
	if !ok {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	tk := s.matchTicketsByID[strings.TrimSpace(req.TicketID)]
	if tk == nil {
		s.mu.Unlock()
		writeErr(w, http.StatusNotFound, "ticket_not_found", "unknown match ticket")
		return
	}
	// Any squad member cancelling withdraws the entire indivisible squad ticket.
	inSquad := false
	for _, pid := range tk.PlayerIDs {
		if pid == p.PlayerID {
			inSquad = true
			break
		}
	}
	if !inSquad {
		s.mu.Unlock()
		writeErr(w, http.StatusForbidden, "not_in_squad", "player is not in this ticket")
		return
	}
	if tk.Status == "queued" {
		tk.Status = "cancelled"
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ticket": tk})
}

func (s *Service) handleMatchSettle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "read_failed", err.Error())
		return
	}
	if !verifySignature(s.cfg.SharedSecret, raw, r.Header.Get("X-LF-Signature")) {
		writeErr(w, http.StatusUnauthorized, "invalid_signature", "missing or invalid X-LF-Signature")
		return
	}
	var req struct {
		RoomID          string `json:"room_id"`
		Mode            string `json:"mode"`
		PlayerCount     int    `json:"player_count"`
		Turns           int    `json:"turns"`
		TowerFloor      int    `json:"tower_floor"`
		TowerRunID      int    `json:"tower_run_id"`
		TowerWeekBucket int    `json:"tower_week_bucket"`
		DraftRunID      int    `json:"draft_run_id"`
		VowMultiplier   int    `json:"vow_multiplier"`
		PuzzleID        string `json:"puzzle_id"`
		Players         []struct {
			PlayerID      string `json:"player_id"`
			Won           bool   `json:"won"`
			DamageDealt   int    `json:"damage_dealt"`
			CardsPlayed   int    `json:"cards_played"`
			FireworksUsed int    `json:"fireworks_used"`
		} `json:"players"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	if strings.TrimSpace(req.RoomID) == "" {
		writeErr(w, http.StatusBadRequest, "missing_room_id", "room_id required")
		return
	}

	s.mu.Lock()
	if prev, dup := s.settledRooms[req.RoomID]; dup {
		copyResp := *prev
		copyResp.Idempotent = true
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, copyResp)
		return
	}

	now := s.nowFn()
	wk := fairplay.WeekBucket(now)
	today := dayBucket(now)
	curSeason := fairplay.CurrentSeasonBadge(now)
	isCustomPVERoom := false
	if rm := s.roomsByID[req.RoomID]; rm != nil && rm.CustomPVE != nil {
		isCustomPVERoom = true
	}
	results := make([]SettlePlayerResult, 0, len(req.Players))

	for _, pr := range req.Players {
		p := s.players[pr.PlayerID]
		if p == nil {
			continue
		}
		p.MatchesPlayed++
		if pr.Won {
			p.MatchesWon++
			if p.MatchesWon%2 == 0 {
				p.FreePacks++
			}
		}
		// Ranked Elo updates ONLY on duel_pvp and arena_table (unranked rotation/tower/coop stay stress-free)
		if req.Mode == "duel_pvp" || req.Mode == "arena_table" {
			if pr.Won {
				p.Rating += 24
			} else {
				p.Rating -= 16
				if p.Rating < 800 {
					p.Rating = 800
				}
			}
		}
		// Weekly 10-floor 《五行幻境》 Tower authoritative progression (verified against week/run/floor triple!)
		if req.Mode == "wuxing_tower" && pr.Won && req.TowerFloor >= 1 && req.TowerFloor <= fairplay.TowerMaxFloors {
			s.applyTowerFloorClearLocked(p, req.TowerWeekBucket, req.TowerRunID, req.TowerFloor, req.Turns, now)
		}
		// Draft Arena & Async Ghost Mirror progression (7 wins / 3 lives)
		if req.Mode == "draft_ghost" || req.Mode == "async_ghost" {
			s.applyDraftSettlementLocked(p, req.DraftRunID, pr.Won)
		}
		// Zero-stamina Puzzle Lab first-clear reward & community clear tracking
		if req.Mode == "puzzle_lab" && pr.Won && req.PuzzleID != "" {
			s.applyPuzzleClearLocked(p, req.PuzzleID)
		}
		jadeGain := 35
		passXP := 80
		seasonPts := 2
		if pr.Won {
			jadeGain = 60
			passXP = 130
			seasonPts = 4
		}
		// Blitz Sync "立誓倍筹" fun progression bonus (capped 2x XP/season pts, zero P2W)
		if req.Mode == "blitz_sync" && req.VowMultiplier >= 2 {
			mult := 2
			if req.VowMultiplier >= 4 {
				mult = 3
			}
			if pr.Won {
				passXP = (passXP * mult) / 2
				seasonPts += mult
			}
		}
		// Anti-farm cap for custom PVE templates so low-HP workshop bosses cannot exploit jade farming.
		if isCustomPVERoom {
			if p.CustomPVEDayBucket != today {
				p.CustomPVEDayBucket = today
				p.CustomPVERewardRuns = 0
			}
			if p.CustomPVERewardRuns >= MaxCustomPVERewardPerDay {
				jadeGain = 0
				passXP = 0
				seasonPts = 0
			} else {
				p.CustomPVERewardRuns++
				if jadeGain > CustomPVEMaxJadePerMatch {
					jadeGain = CustomPVEMaxJadePerMatch
				}
				if passXP > 40 {
					passXP = 40
				}
				if seasonPts > 1 {
					seasonPts = 1
				}
			}
		}
		// Firework celebration soft weekly cap (prevents AFK farming while rewarding social play)
		if p.FireworkWeek != wk {
			p.FireworkWeek = wk
			p.FireworkJadeEarned = 0
		}
		fwBonus := pr.FireworksUsed * 15
		if p.FireworkJadeEarned+fwBonus > fairplay.FireworkWeeklyCap {
			fwBonus = fairplay.FireworkWeeklyCap - p.FireworkJadeEarned
			if fwBonus < 0 {
				fwBonus = 0
			}
		}
		p.FireworkJadeEarned += fwBonus
		jadeGain += fwBonus
		p.Jade += jadeGain
		p.Dust += 25

		// Add XP to active never-expiring travel pass volume; auto-rollover if maxed!
		volID := s.resolveAutoRolloverPassVolumeLocked(p)
		pp := p.PassProgressMap[volID]
		if pp == nil {
			pp = &PassProgress{VolumeID: volID, ClaimedTiers: []int{}, Expires: false}
			p.PassProgressMap[volID] = pp
		}
		pp.XP += passXP

		// Season badge progress + overflow free recall points (zero FOMO!)
		p.SeasonPoints += seasonPts
		if p.SeasonPoints >= curSeason.PointsNeeded {
			if !p.UnlockedBadges[curSeason.ID] {
				p.UnlockedBadges[curSeason.ID] = true
			} else {
				p.OverflowRecallPts += seasonPts
			}
		}

		results = append(results, SettlePlayerResult{
			PlayerID:       p.PlayerID,
			Won:            pr.Won,
			DamageDealt:    pr.DamageDealt,
			CardsPlayed:    pr.CardsPlayed,
			FireworksUsed:  pr.FireworksUsed,
			JadeGranted:    jadeGain,
			PassXPGranted:  passXP,
			SeasonPtsAdded: seasonPts,
		})
	}
	if rm := s.roomsByID[req.RoomID]; rm != nil {
		rm.Status = "settled"
		delete(s.roomsByCode, rm.RoomCode)
	}
	resp := &SettleResponse{
		OK:          true,
		RoomID:      req.RoomID,
		Idempotent:  false,
		Mode:        req.Mode,
		PlayerCount: req.PlayerCount,
		Results:     results,
		CombatBonus: 0,
	}
	s.settledRooms[req.RoomID] = resp
	s.mu.Unlock()
	_ = s.SaveSnapshot()
	writeJSON(w, http.StatusOK, resp)
}

// Ensure unused error import doesn't occur if refactored.
var _ = errors.New
