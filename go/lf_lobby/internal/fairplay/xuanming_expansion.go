package fairplay

import "fmt"

const (
	MaxFreeLoadouts         = 7
	WeeklyVoluntaryAdLimit  = 14 // Weekly pool (replaces daily 2/day clock-in!)
	LightCardWeeklyTrials   = 3  // 3 weekly free cosmetic try-ons, zero daily login drip
	PartyRatingGapMax       = 500
	DefaultPlayerRating     = 1200
)

type DaoSealDef struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Element     string `json:"element"`
	FreeForever bool   `json:"free_forever"`
	CombatBonus int    `json:"combat_bonus"` // 0 paid bonus; equal free tactical option for all players
	Desc        string `json:"desc"`
}

type FormationDef struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Element     string `json:"element"`
	CountersID  string `json:"counters_id"`
	FreeForever bool   `json:"free_forever"`
	EffectDesc  string `json:"effect_desc"`
}

type RotationModeDef struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Kind           string `json:"kind"` // pve_fair, pvp_fair
	MinPlayers     int    `json:"min_players"`
	MaxPlayers     int    `json:"max_players"`
	UsesFreePreset bool   `json:"uses_free_preset"`
	Ranked         bool   `json:"ranked"`
	Summary        string `json:"summary"`
}

type SocialCelebrationDef struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	PriceJade       int    `json:"price_jade"`
	TeammateJade    int    `json:"teammate_jade"`
	CombatBonus     int    `json:"combat_bonus"` // MUST BE 0
	AnimationBanner string `json:"animation_banner"`
}

var FreeDaoSeals = []DaoSealDef{
	{ID: "seal_pierce", Name: "破阵锐印", Element: "金", FreeForever: true, CombatBonus: 0, Desc: "攻击带护盾或破绽目标时额外造成2点伤害。"},
	{ID: "seal_ward", Name: "固阵守印", Element: "土", FreeForever: true, CombatBonus: 0, Desc: "开局英雄额外获得4点厚土护甲，稳接首领重劈。"},
	{ID: "seal_flow", Name: "聚息援印", Element: "水", FreeForever: true, CombatBonus: 0, Desc: "首回合额外抽1张牌，第3回合额外+1点临时灵气。"},
	{ID: "seal_mirror", Name: "玄镜映印", Element: "火", FreeForever: true, CombatBonus: 0, Desc: "每局1次复制最近施放的非首领法术效果（0费额外触发）。"},
}

var FreeFormations = []FormationDef{
	{ID: "form_metal", Name: "天覆阵", Element: "金", CountersID: "form_earth", FreeForever: true, EffectDesc: "全队直伤+1（克地载阵）"},
	{ID: "form_earth", Name: "地载阵", Element: "土", CountersID: "form_wood", FreeForever: true, EffectDesc: "开局全队+2护甲（克风扬阵）"},
	{ID: "form_wood", Name: "风扬阵", Element: "木", CountersID: "form_water", FreeForever: true, EffectDesc: "每回合末全队灵侍回1血（克云垂阵）"},
	{ID: "form_water", Name: "云垂阵", Element: "水", CountersID: "form_fire", FreeForever: true, EffectDesc: "首回合全队额外抽1张牌（克虎翼阵）"},
	{ID: "form_fire", Name: "虎翼阵", Element: "火", CountersID: "form_metal", FreeForever: true, EffectDesc: "法术与战吼伤害+1（克天覆阵）"},
}

var FairRotationModes = []RotationModeDef{
	{
		ID: "stance_shift", Name: "灵侍·法术易势", Kind: "pvp_fair", MinPlayers: 1, MaxPlayers: 2,
		UsesFreePreset: true, Ranked: false,
		Summary: "全员免费借用6套公平预设牌组，每2回合在「灵侍猛攻势 / 符箓法术势」间切换（强势+20%伤害），零收藏门槛。",
	},
	{
		ID: "escort_rescue", Name: "护卫救援", Kind: "pve_fair", MinPlayers: 1, MaxPlayers: 5,
		UsesFreePreset: true, Ranked: false,
		Summary: "1-5人公平秘境共斗：击败首领同时必须保住被诅咒的回春护卫不被AOE误杀，精准点杀破局。",
	},
	{
		ID: "draft_ghost", Name: "云游试剑·现开异步镜像", Kind: "pvp_async", MinPlayers: 1, MaxPlayers: 1,
		UsesFreePreset: false, Ranked: false,
		Summary: "零收藏壁垒15轮三选一现开构筑，匹配同胜场真实玩家快照镜像；随时暂停、明天续打，7胜通关/3命制。",
	},
	{
		ID: "async_ghost", Name: "异步镜像天梯", Kind: "pvp_async", MinPlayers: 1, MaxPlayers: 1,
		UsesFreePreset: false, Ranked: false,
		Summary: "自带本命构筑随时挑战同胜场真人镜像快照，零等待、零烧绳、随时切后台不掉线。",
	},
	{
		ID: "landlord_1v2", Name: "1v2 掌教斗地主", Kind: "pvp_social", MinPlayers: 1, MaxPlayers: 3,
		UsesFreePreset: false, Ranked: false,
		Summary: "1名45血+1灵气掌教大仙对抗2名联手小道士（缺位自动补AI），国民级开黑轻竞技。",
	},
	{
		ID: "duo_2v2", Name: "2v2 双人组排对抗", Kind: "pvp_social", MinPlayers: 1, MaxPlayers: 4,
		UsesFreePreset: false, Ranked: false,
		Summary: "双人组队同阵营互奶免误伤，对抗敌方2人组合（1-3人开局自动补AI），好友开黑零门槛。",
	},
	{
		ID: "blitz_sync", Name: "3分钟同步极速·立誓倍筹", Kind: "pvp_blitz", MinPlayers: 1, MaxPlayers: 2,
		UsesFreePreset: false, Ranked: false,
		Summary: "20血6回合双方同步出牌无等待，快速灵气曲线（2→10），支持「立誓倍筹」心理翻倍博弈，3分钟必分胜负。",
	},
	{
		ID: "puzzle_lab", Name: "残局破阵解谜（+6位自出题）", Kind: "pve_puzzle", MinPlayers: 1, MaxPlayers: 1,
		UsesFreePreset: true, Ranked: false,
		Summary: "无时限、零体力、无限免费重开的道家残局解谜库，支持6位分享码玩家自制残局互相出题。",
	},
}

var SocialCelebrations = []SocialCelebrationDef{
	{ID: "celebrate_red_packet_rain", Name: "全桌招财红包雨", PriceJade: 60, TeammateJade: 20, CombatBonus: 0, AnimationBanner: "金元宝红包从天而降，全桌道友喜提招财灵玉！"},
	{ID: "celebrate_spring_tea", Name: "迎春仙茶贺岁席", PriceJade: 40, TeammateJade: 15, CombatBonus: 0, AnimationBanner: "仙茶清香满桌，全队共饮庆贺顺风局！"},
}

func init() {
	// Extend StoreCatalog with low-art-cost high-visibility 0-P2W cosmetics, zero-chore Light Cards, and Bookshelf Vol 3-4.
	StoreCatalog = append(StoreCatalog,
		StoreItem{ID: "card_frame_spring_foil", Name: "鎏金剪纸动效卡框（全121卡通用）", Category: "card_frame", PlatformTier: "all", PriceCents: 1200, PriceJade: 600, NeverExpires: true, Giftable: true, SeriesID: "spring_wealth_series", Description: "一键为本命卡组全121张卡套上春节鎏金剪纸动效边框（0战斗数值）。"},
		StoreItem{ID: "finisher_gold_toad", Name: "斩杀终结演出·金蟾镇印", Category: "finisher", PlatformTier: "all", PriceCents: 1500, PriceJade: 750, NeverExpires: true, SharesVisualWithParty: true, Giftable: true, SeriesID: "spring_wealth_series", Description: "击败首领或对手最后一击触发全桌共享金蟾招财镇印特写（0数值）。"},
		StoreItem{ID: "finisher_ten_thousand_swords", Name: "斩杀终结演出·万剑归宗", Category: "finisher", PlatformTier: "all", PriceCents: 1500, PriceJade: 750, NeverExpires: true, SharesVisualWithParty: true, Giftable: true, Description: "剑修斩杀终结演出，全桌道友共享青竹剑阵收官动画（0数值）。"},
		StoreItem{ID: "table_pet_gold_toad", Name: "牌桌镇纸桌宠·三足金蟾", Category: "table_pet", PlatformTier: "all", PriceCents: 900, PriceJade: 450, NeverExpires: true, Giftable: true, SeriesID: "spring_wealth_series", Description: "棋盘角可爱招财桌宠，点击吐铜钱、出好牌喝彩（0数值）。"},
		StoreItem{ID: "table_pet_treasure_bowl", Name: "牌桌镇纸桌宠·聚宝盆", Category: "table_pet", PlatformTier: "all", PriceCents: 900, PriceJade: 450, NeverExpires: true, Giftable: true, Description: "棋盘角聚宝盆摆件，连胜发元宝光晕（0数值）。"},
		StoreItem{ID: "share_card_spring_frame", Name: "战报与卡组分享·新春鎏金底纹", Category: "share_frame", PlatformTier: "all", PriceCents: 300, PriceJade: 150, NeverExpires: true, Giftable: true, Description: "晒出5人通关战报与卡组码时自带道家新春排面底纹（0数值）。"},
		StoreItem{ID: "light_card_30d", Name: "道院轻享月卡（30天·0打卡0数值）", Category: "light_card", PlatformTier: "all", PriceCents: 1800, NeverExpires: false, Description: "绝不拆每日打卡：开通即赠1张外观灵玉礼券+每周3次任意高端牌桌/斩杀随心试用+战报收藏扩容。"},
		StoreItem{ID: "light_card_90d", Name: "道院季享卡（90天·折上折0打卡）", Category: "light_card", PlatformTier: "all", PriceCents: 4800, NeverExpires: false, Description: "90天轻享特权+一次性直赠3张外观灵玉礼券+限定季享名片框（0战力加成）。"},
		StoreItem{ID: "pass_vol3_duanyang_herb", Name: "游历手记·第三卷《端阳百草卷》（永不过期）", Category: "pass_volume", PlatformTier: "all", PriceCents: 1800, NeverExpires: true, Giftable: true, Description: "书架永久收录，先玩满点再补票，绝不清零。"},
		StoreItem{ID: "pass_vol4_midautumn_star", Name: "游历手记·第四卷《中秋星坛卷》（永不过期）", Category: "pass_volume", PlatformTier: "all", PriceCents: 1800, NeverExpires: true, Giftable: true, Description: "书架永久收录，满卷后自动顺延积点，零逼肝焦虑。"},
	)

	// Expand Never-Expiring Travel Pass Bookshelf to 4 Volumes
	PassVolumes = append(PassVolumes,
		PassVolume{
			ID: "pass_vol3_duanyang_herb", Name: "第三卷·端阳百草卷", PriceCents: 1800, Expires: false, CombatBonus: 0,
			Tiers: []PassTier{
				{Tier: 1, XPRequired: 100, RewardItemID: "share_card_spring_frame", RewardJade: 80, Label: "新春分享底纹 + 80灵玉"},
				{Tier: 2, XPRequired: 250, RewardItemID: "table_pet_treasure_bowl", RewardJade: 120, Label: "聚宝盆桌宠 + 120灵玉"},
				{Tier: 3, XPRequired: 450, RewardItemID: "card_frame_spring_foil", RewardJade: 200, Label: "鎏金剪纸动效卡框 + 200灵玉"},
			},
		},
		PassVolume{
			ID: "pass_vol4_midautumn_star", Name: "第四卷·中秋星坛卷", PriceCents: 1800, Expires: false, CombatBonus: 0,
			Tiers: []PassTier{
				{Tier: 1, XPRequired: 100, RewardItemID: "table_pet_gold_toad", RewardJade: 80, Label: "三足金蟾桌宠 + 80灵玉"},
				{Tier: 2, XPRequired: 250, RewardItemID: "finisher_ten_thousand_swords", RewardJade: 120, Label: "万剑归宗斩杀演出 + 120灵玉"},
				{Tier: 3, XPRequired: 450, RewardItemID: "finisher_gold_toad", RewardJade: 200, Label: "金蟾镇印斩杀演出 + 200灵玉"},
			},
		},
	)

	// Add cosmetic trial placement to voluntary rewarded ads (weekly pooled 14/week, zero daily clock-in)
	RewardedAdPlacements = append(RewardedAdPlacements,
		RewardedAdPlacement{
			ID: "trial_finisher_1match", Name: "单局免费试用斩杀终结演出", VoluntaryOnly: true, IsForced: false,
			CombatBonus: 0, RewardType: "trial_finisher", RewardAmount: 1, MaxPerMatch: 1, SkippedByAdFree: true,
			Description: "纯自愿观看，本局全桌体验金蟾镇印斩杀演出（0数值，每周共享14次池无日清）。",
		},
	)
}

func FindDaoSeal(id string) (DaoSealDef, bool) {
	for _, s := range FreeDaoSeals {
		if s.ID == id {
			return s, true
		}
	}
	return DaoSealDef{}, false
}

func FindFormation(id string) (FormationDef, bool) {
	for _, f := range FreeFormations {
		if f.ID == id {
			return f, true
		}
	}
	return FormationDef{}, false
}

func FindCelebration(id string) (SocialCelebrationDef, bool) {
	for _, c := range SocialCelebrations {
		if c.ID == id {
			return c, true
		}
	}
	return SocialCelebrationDef{}, false
}

// ValidateXuanmingAdditions enforces zero-P2W & free-access invariants on all borrowed mechanics.
func ValidateXuanmingAdditions() error {
	for _, s := range FreeDaoSeals {
		if !s.FreeForever || s.CombatBonus != 0 {
			return fmt.Errorf("dao seal %s must be free and 0 paid bonus", s.ID)
		}
	}
	for _, f := range FreeFormations {
		if !f.FreeForever {
			return fmt.Errorf("formation %s must be free forever", f.ID)
		}
	}
	for _, c := range SocialCelebrations {
		if c.CombatBonus != 0 {
			return fmt.Errorf("social celebration %s must have 0 combat_bonus", c.ID)
		}
	}
	return nil
}
