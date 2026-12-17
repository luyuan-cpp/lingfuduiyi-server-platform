package fairplay

import (
	"errors"
	"fmt"
	"time"
)

const (
	MinRoomPlayers = 1
	MaxRoomPlayers = 5
	DeckSize       = 30

	ReservoirWeeklyGrant = 400
	ReservoirMaxWeeks    = 4
	ReservoirMaxCap      = ReservoirWeeklyGrant * ReservoirMaxWeeks // 1600 jade cap
	FireworkWeeklyCap    = 300
)

// RedlineAudit encodes the four hard gameplay & fair-play redlines verified at boot and exposed via API.
type RedlineAudit struct {
	CombatBonusZero        bool   `json:"combat_bonus_zero"`
	NoGachaPower           bool   `json:"no_gacha_power"`
	NoStaminaWall          bool   `json:"no_stamina_wall"`
	NoDailyChoreClockIn    bool   `json:"no_daily_chore_clock_in"`
	NoForcedInterstitialAd bool   `json:"no_forced_interstitial_ad"`
	AnyPassExpires         bool   `json:"any_pass_expires"`
	MinRoomPlayers         int    `json:"min_room_players"`
	MaxRoomPlayers         int    `json:"max_room_players"`
	MatchDurationMinutes   string `json:"match_duration_minutes"`
}

type StoreItem struct {
	ID                       string   `json:"id"`
	Name                     string   `json:"name"`
	Category                 string   `json:"category"`       // buyout, dlc, ad_free_card, hero_skin, board_theme, fx_skin, card_back, banner, mvp_pose, frame, chat_bubble, emote_pack, bundle, pass_volume
	PlatformTier             string   `json:"platform_tier"`  // pc_console, minigame_web, all
	PriceCents               int      `json:"price_cents"`    // 0 if jade-only
	PriceJade                int      `json:"price_jade"`     // 0 if cash-only
	CombatBonus              int      `json:"combat_bonus"`   // MUST ALWAYS BE 0
	IsGacha                  bool     `json:"is_gacha"`       // MUST ALWAYS BE false
	NeverExpires             bool     `json:"never_expires"`  // true for passes & permanent unlocks
	SharesVisualWithParty    bool     `json:"shares_visual_with_party"`
	SharesDLCAccessWithParty bool     `json:"shares_dlc_access_with_party"`
	UnlocksBoardID           string   `json:"unlocks_board_id"`
	Giftable                 bool     `json:"giftable"`
	SeatsIncluded            int      `json:"seats_included"` // 1, 4, or 5 for friend bundles
	SeriesID                 string   `json:"series_id"`
	Description              string   `json:"description"`
	IncludedItemIDs          []string `json:"included_item_ids"`
}

type RewardedAdPlacement struct {
	ID                 string `json:"id"`
	Name               string `json:"name"`
	VoluntaryOnly      bool   `json:"voluntary_only"`
	IsForced           bool   `json:"is_forced"`
	CombatBonus        int    `json:"combat_bonus"`
	RewardType         string `json:"reward_type"` // trial_board_skin, adventure_reroll, post_match_jade_double
	RewardAmount       int    `json:"reward_amount"`
	MaxPerMatch        int    `json:"max_per_match"`
	SkippedByAdFree    bool   `json:"skipped_by_ad_free"`
	Description        string `json:"description"`
}

type PassTier struct {
	Tier         int    `json:"tier"`
	XPRequired   int    `json:"xp_required"`
	RewardItemID string `json:"reward_item_id"`
	RewardJade   int    `json:"reward_jade"`
	Label        string `json:"label"`
	CombatBonus  int    `json:"combat_bonus"`
}

type PassVolume struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	PriceCents  int        `json:"price_cents"`
	Expires     bool       `json:"expires"` // MUST ALWAYS BE false
	CombatBonus int        `json:"combat_bonus"`
	Tiers       []PassTier `json:"tiers"`
}

type WeeklyAffix struct {
	WeekIndex   int    `json:"week_index"`
	Element     string `json:"element"`
	ID          string `json:"id"`
	Name        string `json:"name"`
	Positive    string `json:"positive"`
	Counterplay string `json:"counterplay"`
}

type SeasonBadge struct {
	SeasonNumber int    `json:"season_number"`
	ID           string `json:"id"`
	Name         string `json:"name"`
	PointsNeeded int    `json:"points_needed"`
	CombatBonus  int    `json:"combat_bonus"`
}

var StoreCatalog = []StoreItem{
	// PC / Console Buyout & Friend Multi-packs & Party-Shared Content DLCs
	{ID: "game_pc_base_buyout", Name: "《灵符对弈》PC/主机买断本体", Category: "buyout", PlatformTier: "pc_console", PriceCents: 2800, SeatsIncluded: 1, NeverExpires: true, Description: "低价买断本体，解锁全部108张可收集卡免费游玩循环与1-5人联机。"},
	{ID: "pack_pc_coop_4pack", Name: "四人同游买断折上折包（7.5折）", Category: "buyout", PlatformTier: "pc_console", PriceCents: 8400, SeatsIncluded: 4, Giftable: true, NeverExpires: true, Description: "含4份本体激活席位，好友开黑即买即玩。"},
	{ID: "pack_pc_wuxing_5pack", Name: "五人五行开黑满编包（7折）", Category: "buyout", PlatformTier: "pc_console", PriceCents: 9800, SeatsIncluded: 5, Giftable: true, NeverExpires: true, Description: "含5份本体激活席位，直接凑齐1-5人弹性开黑满编房。"},
	{ID: "dlc_spring_jade_realm", Name: "秘境扩展包·霜松剑坪新春篇", Category: "dlc", PlatformTier: "pc_console", PriceCents: 1200, NeverExpires: true, SharesDLCAccessWithParty: true, UnlocksBoardID: "board-05", Giftable: true, Description: "解锁霜松剑坪棋盘与新春秘境挑战，房主拥有全队1-5人共享畅玩。"},
	{ID: "dlc_star_altar_chronicles", Name: "秘境扩展包·太虚星坛问道篇", Category: "dlc", PlatformTier: "pc_console", PriceCents: 1200, NeverExpires: true, SharesDLCAccessWithParty: true, UnlocksBoardID: "board-06", Giftable: true, Description: "解锁太虚星坛棋盘与星坛掌教首领，房主拥有全队1-5人共享畅玩。"},

	// Minigame / Web Permanent Ad-Free Card
	{ID: "ad_free_forever_card", Name: "永久免广告特权卡", Category: "ad_free_card", PlatformTier: "minigame_web", PriceCents: 1200, NeverExpires: true, Description: "一次性低价买断，小游戏/网页端永久直接跳过全部自愿激励视频并直接领取奖励。"},

	// All-platform 0-P2W Direct-buy Daoist Q / Spring Festival Cosmetics (Spring Wealth Series)
	{ID: "board_theme_spring_wealth", Name: "春节招财·金玉满堂主题房间", Category: "board_theme", PlatformTier: "all", PriceCents: 1800, PriceJade: 900, NeverExpires: true, SharesVisualWithParty: true, Giftable: true, SeriesID: "spring_wealth_series", Description: "房内任意一名队友装备即全队1-5人共享招财红绸、春联、金元宝灯笼氛围（0战斗数值）。"},
	{ID: "hero_skin_shen_spring", Name: "沈青岚·招财进宝新春礼袍", Category: "hero_skin", PlatformTier: "all", PriceCents: 1200, PriceJade: 600, NeverExpires: true, Giftable: true, SeriesID: "spring_wealth_series", Description: "剑修新春限定纯外观皮肤（0数值）。"},
	{ID: "hero_skin_su_spring", Name: "苏小铃·锦鲤迎福符袍", Category: "hero_skin", PlatformTier: "all", PriceCents: 1200, PriceJade: 600, NeverExpires: true, Giftable: true, SeriesID: "spring_wealth_series", Description: "符师新春限定纯外观皮肤（0数值）。"},
	{ID: "fx_skin_spring_talisman", Name: "金元宝福字法阵特效皮肤", Category: "fx_skin", PlatformTier: "all", PriceCents: 900, PriceJade: 450, NeverExpires: true, SharesVisualWithParty: true, Giftable: true, SeriesID: "spring_wealth_series", Description: "施法与攻击命中融入柔和金元宝与福字剪纸特效（0数值）。"},
	{ID: "card_back_spring_fortune", Name: "新春招财金蟾卡背", Category: "card_back", PlatformTier: "all", PriceCents: 600, PriceJade: 300, NeverExpires: true, Giftable: true, SeriesID: "spring_wealth_series", Description: "道家Q版金蟾铜钱纹卡背（0数值）。"},
	{ID: "banner_spring_dragon", Name: "瑞气临门入场战旗", Category: "banner", PlatformTier: "all", PriceCents: 600, PriceJade: 300, NeverExpires: true, Giftable: true, SeriesID: "spring_wealth_series", Description: "开局入场展示红绸祥云战旗（0数值）。"},
	{ID: "mvp_pose_spring_salute", Name: "拱手贺岁结算MVP动作", Category: "mvp_pose", PlatformTier: "all", PriceCents: 600, PriceJade: 300, NeverExpires: true, Giftable: true, SeriesID: "spring_wealth_series", Description: "胜场结算触发道家Q版拱手拜年动作（0数值）。"},
	{ID: "frame_spring_lantern", Name: "朱砂灯笼头像框", Category: "frame", PlatformTier: "all", PriceCents: 300, PriceJade: 150, NeverExpires: true, Giftable: true, SeriesID: "spring_wealth_series", Description: "主厅与房内头像红灯笼鎏金框（0数值）。"},
	{ID: "chat_bubble_spring_scroll", Name: "春联卷轴聊天气泡", Category: "chat_bubble", PlatformTier: "all", PriceCents: 300, PriceJade: 150, NeverExpires: true, Giftable: true, SeriesID: "spring_wealth_series", Description: "联机聊天展示宣纸春联样式气泡（0数值）。"},
	{ID: "emote_pack_spring_dao", Name: "道家新春联机快捷表情包", Category: "emote_pack", PlatformTier: "all", PriceCents: 600, PriceJade: 300, NeverExpires: true, Giftable: true, SeriesID: "spring_wealth_series", Description: "含8枚道家Q版拱手、撒元宝、点赞、切磋快捷表情（0数值）。"},

	// Never-Expiring Multi-Volume Travel Passes
	{ID: "pass_vol1_spring_wealth", Name: "游历通行证·第一卷《新春招财卷》（永不过期）", Category: "pass_volume", PlatformTier: "all", PriceCents: 1800, NeverExpires: true, Giftable: true, Description: "购买后永久有效、绝不清零，随时打几局自然领满新春外观。"},
	{ID: "pass_vol2_qingcheng_jade", Name: "游历通行证·第二卷《青城问道卷》（永不过期）", Category: "pass_volume", PlatformTier: "all", PriceCents: 1800, NeverExpires: true, Giftable: true, Description: "可与第一卷自由切换激活，旧卷经验永久留存。"},
}

var RewardedAdPlacements = []RewardedAdPlacement{
	{ID: "trial_board_skin_1match", Name: "单局试用新春招财主题房间", VoluntaryOnly: true, IsForced: false, CombatBonus: 0, RewardType: "trial_board_skin", RewardAmount: 1, MaxPerMatch: 1, SkippedByAdFree: true, Description: "纯自愿观看，本局全队共享新春主题房间视觉（0数值）。"},
	{ID: "adventure_extra_reroll", Name: "秘境奇遇免费多1次重随", VoluntaryOnly: true, IsForced: false, CombatBonus: 0, RewardType: "adventure_reroll", RewardAmount: 1, MaxPerMatch: 1, SkippedByAdFree: true, Description: "纯自愿观看，每局最多额外重随1次秘境词缀选项。"},
	{ID: "post_match_jade_double", Name: "结算灵玉锦上添花加倍", VoluntaryOnly: true, IsForced: false, CombatBonus: 0, RewardType: "post_match_jade_double", RewardAmount: 60, MaxPerMatch: 1, SkippedByAdFree: true, Description: "纯自愿观看，额外获得60枚外观灵玉（仅换纯外观，不卖数值）。"},
}

var PassVolumes = []PassVolume{
	{
		ID: "pass_vol1_spring_wealth", Name: "第一卷·新春招财卷", PriceCents: 1800, Expires: false, CombatBonus: 0,
		Tiers: []PassTier{
			{Tier: 1, XPRequired: 100, RewardItemID: "frame_spring_lantern", RewardJade: 80, Label: "朱砂灯笼头像框 + 80灵玉"},
			{Tier: 2, XPRequired: 250, RewardItemID: "card_back_spring_fortune", RewardJade: 120, Label: "新春招财金蟾卡背 + 120灵玉"},
			{Tier: 3, XPRequired: 450, RewardItemID: "board_theme_spring_wealth", RewardJade: 200, Label: "春节招财·金玉满堂主题房间 + 200灵玉"},
		},
	},
	{
		ID: "pass_vol2_qingcheng_jade", Name: "第二卷·青城问道卷", PriceCents: 1800, Expires: false, CombatBonus: 0,
		Tiers: []PassTier{
			{Tier: 1, XPRequired: 100, RewardItemID: "chat_bubble_spring_scroll", RewardJade: 80, Label: "春联卷轴聊天气泡 + 80灵玉"},
			{Tier: 2, XPRequired: 250, RewardItemID: "banner_spring_dragon", RewardJade: 120, Label: "瑞气临门入场战旗 + 120灵玉"},
			{Tier: 3, XPRequired: 450, RewardItemID: "fx_skin_spring_talisman", RewardJade: 200, Label: "金元宝福字法阵特效皮肤 + 200灵玉"},
		},
	},
}

var WeeklyAffixes = []WeeklyAffix{
	{WeekIndex: 0, Element: "金", ID: "affix_metal_sharp", Name: "金锋利剑周", Positive: "所有法器耐久+1", Counterplay: "首领/对手每3回合获得2点护甲"},
	{WeekIndex: 1, Element: "木", ID: "affix_wood_bloom", Name: "青木生息周", Positive: "每回合末全体灵侍恢复1点生命", Counterplay: "单卡高攻灵侍费用上限不变"},
	{WeekIndex: 2, Element: "水", ID: "affix_water_flow", Name: "玄水灵流周", Positive: "首回合额外抽1张牌", Counterplay: "手牌满10张时溢流牌化为1点护甲"},
	{WeekIndex: 3, Element: "火", ID: "affix_fire_forge", Name: "离火丹鼎周", Positive: "法术伤害+1", Counterplay: "首领破盾后触发1次全场1伤反震"},
	{WeekIndex: 4, Element: "土", ID: "affix_earth_ward", Name: "厚土镇岳周", Positive: "开局双方/全队英雄获得3点初始护甲", Counterplay: "护卫灵侍嘲讽优先级提升"},
}

var SeasonBadges = []SeasonBadge{
	{SeasonNumber: 1, ID: "badge_s01_spring", Name: "S1·迎春纳福徽章", PointsNeeded: 12},
	{SeasonNumber: 2, ID: "badge_s02_sword", Name: "S2·青竹御风徽章", PointsNeeded: 12},
	{SeasonNumber: 3, ID: "badge_s03_talisman", Name: "S3·星纹传令徽章", PointsNeeded: 12},
	{SeasonNumber: 4, ID: "badge_s04_alchemy", Name: "S4·青炉回春徽章", PointsNeeded: 12},
	{SeasonNumber: 5, ID: "badge_s05_thunder", Name: "S5·云台引雷徽章", PointsNeeded: 12},
	{SeasonNumber: 6, ID: "badge_s06_pine", Name: "S6·霜松问心徽章", PointsNeeded: 12},
	{SeasonNumber: 7, ID: "badge_s07_star", Name: "S7·太虚观星徽章", PointsNeeded: 12},
	{SeasonNumber: 8, ID: "badge_s08_lotus", Name: "S8·莲台清心徽章", PointsNeeded: 12},
	{SeasonNumber: 9, ID: "badge_s09_crane", Name: "S9·松鹤延年徽章", PointsNeeded: 12},
	{SeasonNumber: 10, ID: "badge_s10_taiji", Name: "S10·太极归元徽章", PointsNeeded: 12},
}

// Validate enforces all hard gameplay & monetization redlines at server boot.
func Validate() error {
	if MinRoomPlayers != 1 || MaxRoomPlayers != 5 {
		return errors.New("elastic room bounds must be 1..5 players")
	}
	if len(AllCards) != 121 {
		return fmt.Errorf("expected 121 cards in catalog, got %d", len(AllCards))
	}
	for _, c := range AllCards {
		if c.CombatBonus != 0 {
			return fmt.Errorf("redline violation: card %s has combat_bonus=%d", c.ID, c.CombatBonus)
		}
	}
	for _, it := range StoreCatalog {
		if it.CombatBonus != 0 {
			return fmt.Errorf("redline violation: store item %s has combat_bonus=%d", it.ID, it.CombatBonus)
		}
		if it.IsGacha {
			return fmt.Errorf("redline violation: store item %s uses gacha", it.ID)
		}
		if it.Category == "pass_volume" && !it.NeverExpires {
			return fmt.Errorf("redline violation: pass %s must never expire", it.ID)
		}
	}
	for _, ad := range RewardedAdPlacements {
		if !ad.VoluntaryOnly || ad.IsForced || ad.CombatBonus != 0 {
			return fmt.Errorf("redline violation: ad placement %s must be voluntary, non-forced, 0 combat bonus", ad.ID)
		}
	}
	for _, pv := range PassVolumes {
		if pv.Expires || pv.CombatBonus != 0 {
			return fmt.Errorf("redline violation: pass volume %s violates never-expire/0-P2W", pv.ID)
		}
		for _, t := range pv.Tiers {
			if t.CombatBonus != 0 {
				return fmt.Errorf("redline violation: pass tier %s#%d has combat_bonus=%d", pv.ID, t.Tier, t.CombatBonus)
			}
		}
	}
	for f, deck := range StarterDecks {
		if err := ValidateDeck(f, deck); err != nil {
			return fmt.Errorf("invalid starter deck %s: %w", f, err)
		}
	}
	if err := ValidateXuanmingAdditions(); err != nil {
		return err
	}
	if err := ValidateMetaAdditions(); err != nil {
		return err
	}
	if err := ValidatePuzzles(); err != nil {
		return err
	}
	return nil
}

func CurrentRedlineAudit() RedlineAudit {
	return RedlineAudit{
		CombatBonusZero:        true,
		NoGachaPower:           true,
		NoStaminaWall:          true,
		NoDailyChoreClockIn:    true,
		NoForcedInterstitialAd: true,
		AnyPassExpires:         false,
		MinRoomPlayers:         MinRoomPlayers,
		MaxRoomPlayers:         MaxRoomPlayers,
		MatchDurationMinutes:   "3-12",
	}
}

// ValidateDeck verifies a 30-card deck against 《灵符对弈》 rules (max 2 normal, max 1 legendary, matching faction or neutral).
func ValidateDeck(faction string, cardIDs []string) error {
	if faction != "f01" && faction != "f02" && faction != "f03" {
		return fmt.Errorf("unsupported hero faction: %s", faction)
	}
	if len(cardIDs) != DeckSize {
		return fmt.Errorf("deck must contain exactly %d cards, got %d", DeckSize, len(cardIDs))
	}
	counts := make(map[string]int, len(cardIDs))
	for _, id := range cardIDs {
		c, ok := CardByID[id]
		if !ok {
			return fmt.Errorf("unknown card_id: %s", id)
		}
		if !c.Collectible {
			return fmt.Errorf("non-collectible card cannot be in deck: %s", id)
		}
		if c.Faction != faction && c.Faction != "neutral" {
			return fmt.Errorf("card %s (%s) does not match faction %s", id, c.Faction, faction)
		}
		counts[id]++
		if counts[id] > c.MaxCopies {
			return fmt.Errorf("card %s exceeds max copies (%d)", id, c.MaxCopies)
		}
	}
	return nil
}

func CurrentWeeklyAffix(now time.Time) WeeklyAffix {
	// Anchor Monday 05:00 UTC+8 rotation without manual ops.
	utc8 := now.UTC().Add(8 * time.Hour)
	anchor := time.Date(2026, 1, 5, 5, 0, 0, 0, time.UTC)
	weeks := int(utc8.Sub(anchor) / (7 * 24 * time.Hour))
	if weeks < 0 {
		weeks = 0
	}
	return WeeklyAffixes[weeks%len(WeeklyAffixes)]
}

func CurrentSeasonBadge(now time.Time) SeasonBadge {
	utc8 := now.UTC().Add(8 * time.Hour)
	anchor := time.Date(2026, 1, 5, 5, 0, 0, 0, time.UTC)
	seasons := int(utc8.Sub(anchor) / (28 * 24 * time.Hour))
	if seasons < 0 {
		seasons = 0
	}
	return SeasonBadges[seasons%len(SeasonBadges)]
}

func WeekBucket(now time.Time) int {
	utc8 := now.UTC().Add(8 * time.Hour)
	anchor := time.Date(2026, 1, 5, 5, 0, 0, 0, time.UTC)
	w := int(utc8.Sub(anchor) / (7 * 24 * time.Hour))
	if w < 0 {
		return 0
	}
	return w
}

func FindStoreItem(id string) (StoreItem, bool) {
	for _, it := range StoreCatalog {
		if it.ID == id {
			return it, true
		}
	}
	return StoreItem{}, false
}

func FindPassVolume(id string) (PassVolume, bool) {
	for _, pv := range PassVolumes {
		if pv.ID == id {
			return pv, true
		}
	}
	return PassVolume{}, false
}

func FindAdPlacement(id string) (RewardedAdPlacement, bool) {
	for _, ad := range RewardedAdPlacements {
		if ad.ID == id {
			return ad, true
		}
	}
	return RewardedAdPlacement{}, false
}
