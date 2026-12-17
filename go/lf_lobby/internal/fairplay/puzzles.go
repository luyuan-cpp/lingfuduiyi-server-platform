package fairplay

import "fmt"

// PuzzleDef defines a deterministic, zero-stamina, unlimited-retry Daoist puzzle.
type PuzzleDef struct {
	PuzzleID           string   `json:"puzzle_id"`
	Title              string   `json:"title"`
	Difficulty         string   `json:"difficulty"` // 入门, 进阶, 宗师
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
	RewardDust         int      `json:"reward_dust"`
	RewardPacks        int      `json:"reward_packs"`
	CombatBonus        int      `json:"combat_bonus"` // MUST ALWAYS BE 0
}

var BuiltinPuzzles = []PuzzleDef{
	{
		PuzzleID:           "puzzle_01",
		Title:              "第一局·一剑破阵",
		Difficulty:         "入门",
		Hint:               "借气符补足 4 点灵气，配合两张 1 费剑诀、剑气斩与场上青竹剑客完成一回合 10 血斩杀。",
		BoardID:            "board-01",
		HeroID:             "hero-01",
		PlayerHP:           12,
		PlayerMana:         3,
		HandCardIDs:        []string{"system-compensation-01", "collectible-f01-spell-01", "collectible-f01-spell-02"},
		PlayerBoardCardIDs: []string{"collectible-f01-minion-02"},
		EnemyName:          "演武木人桩",
		EnemyHP:            10,
		EnemyShield:        0,
		EnemyBoardCardIDs:  []string{},
		TurnLimit:          1,
		RewardDust:         60,
		RewardPacks:        0,
		CombatBonus:        0,
	},
	{
		PuzzleID:           "puzzle_02",
		Title:              "第二局·碎盾镇妖",
		Difficulty:         "入门",
		Hint:               "敌方身负 10 点厚盾！务必先施放「缚灵符」直接击碎全盾，再接「回雪剑阵」直取元气。",
		BoardID:            "board-02",
		HeroID:             "hero-02",
		PlayerHP:           15,
		PlayerMana:         4,
		HandCardIDs:        []string{"collectible-f02-spell-03", "collectible-f01-spell-03"},
		PlayerBoardCardIDs: []string{},
		EnemyName:          "玄甲镇坛傀",
		EnemyHP:            8,
		EnemyShield:        10,
		EnemyBoardCardIDs:  []string{},
		TurnLimit:          1,
		RewardDust:         60,
		RewardPacks:        1,
		CombatBonus:        0,
	},
	{
		PuzzleID:           "puzzle_03",
		Title:              "第三局·玄镜连法",
		Difficulty:         "进阶",
		Hint:               "「借风换位」会完整复制上一张非借气法术！先打「回雪剑阵」再打「借风换位」可打出双倍斩杀。",
		BoardID:            "board-03",
		HeroID:             "hero-02",
		PlayerHP:           14,
		PlayerMana:         7,
		HandCardIDs:        []string{"collectible-f01-spell-03", "collectible-f02-spell-06"},
		PlayerBoardCardIDs: []string{},
		EnemyName:          "玄镜幻影",
		EnemyHP:            8,
		EnemyShield:        0,
		EnemyBoardCardIDs:  []string{},
		TurnLimit:          1,
		RewardDust:         70,
		RewardPacks:        0,
		CombatBonus:        0,
	},
	{
		PuzzleID:           "puzzle_04",
		Title:              "第四局·破甲斩龙",
		Difficulty:         "进阶",
		Hint:               "敌方嘲讽「松纹剑侍」仅有 3 血：先用 1 费「清风一剑」点杀嘲讽，再以场上灵侍与「回雪剑阵」斩杀。",
		BoardID:            "board-04",
		HeroID:             "hero-01",
		PlayerHP:           12,
		PlayerMana:         3,
		HandCardIDs:        []string{"collectible-f01-spell-01", "collectible-f01-spell-03"},
		PlayerBoardCardIDs: []string{"collectible-f01-minion-04"},
		EnemyName:          "松风守关人",
		EnemyHP:            7,
		EnemyShield:        0,
		EnemyBoardCardIDs:  []string{"collectible-f01-minion-03"},
		TurnLimit:          1,
		RewardDust:         70,
		RewardPacks:        1,
		CombatBonus:        0,
	},
	{
		PuzzleID:           "puzzle_05",
		Title:              "第五局·丹火焚天",
		Difficulty:         "宗师",
		Hint:               "双嘲讽拦路！先施放群攻「百草同心」同时清掉两只 2 血嘲讽并蹭血，随后灵侍突击接「引炉火」斩杀。",
		BoardID:            "board-05",
		HeroID:             "hero-03",
		PlayerHP:           16,
		PlayerMana:         7,
		HandCardIDs:        []string{"collectible-f03-spell-05", "collectible-f03-spell-04"},
		PlayerBoardCardIDs: []string{"collectible-f01-minion-04"},
		EnemyName:          "炼丹炉心妖",
		EnemyHP:            11,
		EnemyShield:        0,
		EnemyBoardCardIDs:  []string{"collectible-neutral-minion-02", "collectible-neutral-minion-03"},
		TurnLimit:          1,
		RewardDust:         80,
		RewardPacks:        0,
		CombatBonus:        0,
	},
	{
		PuzzleID:           "puzzle_06",
		Title:              "第六局·太虚终考",
		Difficulty:         "宗师",
		Hint:               "两回合连招：首回合用借气符拍出「三昧丹火」并全攻抢血，次回合以低费剑诀与剑气斩收官。",
		BoardID:            "board-06",
		HeroID:             "hero-01",
		PlayerHP:           18,
		PlayerMana:         6,
		HandCardIDs:        []string{"system-compensation-01", "collectible-f03-spell-07", "collectible-f01-spell-01", "collectible-f01-spell-02"},
		PlayerBoardCardIDs: []string{"collectible-f01-minion-02"},
		EnemyName:          "太虚考官",
		EnemyHP:            16,
		EnemyShield:        0,
		EnemyBoardCardIDs:  []string{},
		TurnLimit:          2,
		RewardDust:         100,
		RewardPacks:        1,
		CombatBonus:        0,
	},
}

func FindBuiltinPuzzle(id string) (PuzzleDef, bool) {
	for _, p := range BuiltinPuzzles {
		if p.PuzzleID == id {
			return p, true
		}
	}
	return PuzzleDef{}, false
}

func ValidatePuzzles() error {
	if len(BuiltinPuzzles) < 6 {
		return fmt.Errorf("expected at least 6 builtin puzzles, got %d", len(BuiltinPuzzles))
	}
	for _, pz := range BuiltinPuzzles {
		if pz.CombatBonus != 0 {
			return fmt.Errorf("redline violation: puzzle %s has non-zero combat_bonus", pz.PuzzleID)
		}
		if pz.TurnLimit < 1 || pz.TurnLimit > 3 {
			return fmt.Errorf("puzzle %s turn_limit %d out of 1..3", pz.PuzzleID, pz.TurnLimit)
		}
		for _, cid := range pz.HandCardIDs {
			if _, ok := CardByID[cid]; !ok {
				return fmt.Errorf("puzzle %s unknown hand card %s", pz.PuzzleID, cid)
			}
		}
		for _, cid := range pz.PlayerBoardCardIDs {
			if _, ok := CardByID[cid]; !ok {
				return fmt.Errorf("puzzle %s unknown player board card %s", pz.PuzzleID, cid)
			}
		}
		for _, cid := range pz.EnemyBoardCardIDs {
			if _, ok := CardByID[cid]; !ok {
				return fmt.Errorf("puzzle %s unknown enemy board card %s", pz.PuzzleID, cid)
			}
		}
	}
	return nil
}
