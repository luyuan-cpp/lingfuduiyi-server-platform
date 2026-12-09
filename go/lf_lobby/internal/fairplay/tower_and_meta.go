package fairplay

import "fmt"

const (
	TowerMaxFloors       = 10
	TowerMaxActiveSigils = 9
	TutorialStageCount   = 6
)

// TowerSigilDef represents one of the 15 run-only Five-Element sigils (5 elements × 3 tiers).
// Strictly cleared when exiting the tower; zero permanent P2W spillover.
type TowerSigilDef struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Element     string `json:"element"` // 金 木 水 火 土
	Tier        int    `json:"tier"`    // 1=凡品, 2=灵品, 3=仙品
	TierName    string `json:"tier_name"`
	RunOnly     bool   `json:"run_only"`
	CombatBonus int    `json:"combat_bonus"` // MUST ALWAYS BE 0 (never sold, run-only)
	EffectDesc  string `json:"effect_desc"`
}

type TutorialStageDef struct {
	Stage        int    `json:"stage"`
	Title        string `json:"title"`
	BoardID      string `json:"board_id"`
	BossID       string `json:"boss_id"`
	Objective    string `json:"objective"`
	RewardPacks  int    `json:"reward_packs"`
	RewardDust   int    `json:"reward_dust"`
	CombatBonus  int    `json:"combat_bonus"`
}

var TowerSigils = []TowerSigilDef{
	{ID: "sigil_metal_1", Name: "金锋符", Element: "金", Tier: 1, TierName: "凡品", RunOnly: true, CombatBonus: 0, EffectDesc: "幻境局内全直伤 +1"},
	{ID: "sigil_metal_2", Name: "破甲金印", Element: "金", Tier: 2, TierName: "灵品", RunOnly: true, CombatBonus: 0, EffectDesc: "幻境局内破盾/打破绽额外 +2 伤"},
	{ID: "sigil_metal_3", Name: "庚金剑气", Element: "金", Tier: 3, TierName: "仙品", RunOnly: true, CombatBonus: 0, EffectDesc: "幻境局内全直伤 +2 且首回合获 2 点法器攻"},

	{ID: "sigil_wood_1", Name: "青木润灵", Element: "木", Tier: 1, TierName: "凡品", RunOnly: true, CombatBonus: 0, EffectDesc: "幻境局内每回合末英雄回 2 血"},
	{ID: "sigil_wood_2", Name: "灵侍共鸣", Element: "木", Tier: 2, TierName: "灵品", RunOnly: true, CombatBonus: 0, EffectDesc: "幻境局内己方灵侍攻击额外 +1 伤"},
	{ID: "sigil_wood_3", Name: "建木生息", Element: "木", Tier: 3, TierName: "仙品", RunOnly: true, CombatBonus: 0, EffectDesc: "幻境局内每回合末全队回 3 血且灵侍 +1 血"},

	{ID: "sigil_water_1", Name: "沧澜回气", Element: "水", Tier: 1, TierName: "凡品", RunOnly: true, CombatBonus: 0, EffectDesc: "幻境局内首回合额外 +1 点灵气"},
	{ID: "sigil_water_2", Name: "玄冰护心", Element: "水", Tier: 2, TierName: "灵品", RunOnly: true, CombatBonus: 0, EffectDesc: "幻境局内首回合额外抽 1 张牌并 +2 护甲"},
	{ID: "sigil_water_3", Name: "弱水涤尘", Element: "水", Tier: 3, TierName: "仙品", RunOnly: true, CombatBonus: 0, EffectDesc: "幻境局内开局额外抽 2 张牌并 +1 灵气"},

	{ID: "sigil_fire_1", Name: "离火焚势", Element: "火", Tier: 1, TierName: "凡品", RunOnly: true, CombatBonus: 0, EffectDesc: "幻境局内法术伤害 +1"},
	{ID: "sigil_fire_2", Name: "炎阳暴烈", Element: "火", Tier: 2, TierName: "灵品", RunOnly: true, CombatBonus: 0, EffectDesc: "幻境局内法术与英雄技能伤害 +2"},
	{ID: "sigil_fire_3", Name: "祝融烈焰", Element: "火", Tier: 3, TierName: "仙品", RunOnly: true, CombatBonus: 0, EffectDesc: "幻境局内所有法术伤害 +3"},

	{ID: "sigil_earth_1", Name: "厚土筑垒", Element: "土", Tier: 1, TierName: "凡品", RunOnly: true, CombatBonus: 0, EffectDesc: "幻境局内开局获得 4 点护甲"},
	{ID: "sigil_earth_2", Name: "坤元反震", Element: "土", Tier: 2, TierName: "灵品", RunOnly: true, CombatBonus: 0, EffectDesc: "幻境局内开局 +6 护甲且化劲守势额外 +2 护甲"},
	{ID: "sigil_earth_3", Name: "昆仑镇岳", Element: "土", Tier: 3, TierName: "仙品", RunOnly: true, CombatBonus: 0, EffectDesc: "幻境局内开局获得 10 点厚土护甲"},
}

var TutorialStages = []TutorialStageDef{
	{Stage: 1, Title: "第一课·起手换牌与灵气出牌", BoardID: "board-01", BossID: "enemy-01", Objective: "了解青城山门牌桌、换牌与灵气曲线，打出第一张灵侍与法术。", RewardPacks: 1, RewardDust: 50, CombatBonus: 0},
	{Stage: 2, Title: "第二课·首领预告与化劲破绽", BoardID: "board-02", BossID: "enemy-02", Objective: "识破首领提前一整轮重劈点名，施展化劲守势触发 +25% 破绽易伤。", RewardPacks: 1, RewardDust: 50, CombatBonus: 0},
	{Stage: 3, Title: "第三课·免费道印与五行阵法", BoardID: "board-03", BossID: "enemy-03", Objective: "战前自由切换 4 枚道印与 5 套五行阵法，触发第 3 回合五行相生合击。", RewardPacks: 1, RewardDust: 50, CombatBonus: 0},
	{Stage: 4, Title: "第四课·破盾压疗与玄镜映法", BoardID: "board-04", BossID: "enemy-04", Objective: "使用「碎盾镇妖」压制首领回春，并体验「借风换位」连续映法连招。", RewardPacks: 1, RewardDust: 50, CombatBonus: 0},
	{Stage: 5, Title: "第五课·公平轮换《护卫救援》", BoardID: "board-05", BossID: "enemy-05", Objective: "在霜松剑坪保住被诅咒的回春护卫不被群攻误杀，精准点杀破局。", RewardPacks: 1, RewardDust: 50, CombatBonus: 0},
	{Stage: 6, Title: "第六课·1-5人弹性开黑与幻境爬塔", BoardID: "board-06", BossID: "enemy-06", Objective: "体验太虚星坛多人共斗与十层五行幻境轻肉鸽，开启无痛自由对弈。", RewardPacks: 1, RewardDust: 100, CombatBonus: 0},
}

func FindTowerSigil(id string) (TowerSigilDef, bool) {
	for _, s := range TowerSigils {
		if s.ID == id {
			return s, true
		}
	}
	return TowerSigilDef{}, false
}

func FindTutorialStage(stage int) (TutorialStageDef, bool) {
	for _, t := range TutorialStages {
		if t.Stage == stage {
			return t, true
		}
	}
	return TutorialStageDef{}, false
}

func ValidateMetaAdditions() error {
	if len(TowerSigils) != 15 {
		return fmt.Errorf("expected 15 tower sigils, got %d", len(TowerSigils))
	}
	for _, s := range TowerSigils {
		if !s.RunOnly || s.CombatBonus != 0 {
			return fmt.Errorf("redline violation: tower sigil %s must be run-only with 0 combat_bonus", s.ID)
		}
	}
	if len(TutorialStages) != TutorialStageCount {
		return fmt.Errorf("expected %d tutorial stages, got %d", TutorialStageCount, len(TutorialStages))
	}
	for _, t := range TutorialStages {
		if t.CombatBonus != 0 {
			return fmt.Errorf("redline violation: tutorial stage %d must have 0 combat_bonus", t.Stage)
		}
	}
	// Hard redline: Card packs are strictly free play-earned, NEVER sold in StoreCatalog!
	for _, it := range StoreCatalog {
		if it.Category == "card_pack" || it.Category == "gacha" {
			return fmt.Errorf("redline violation: store item %s sells card packs/gacha", it.ID)
		}
	}
	return nil
}
