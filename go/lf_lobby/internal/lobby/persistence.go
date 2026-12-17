package lobby

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

type persistedState struct {
	Schema           string                           `json:"schema"`
	SavedAt          time.Time                        `json:"saved_at"`
	Players          map[string]*PlayerAccount        `json:"players"`
	ProcessedReceipt map[string]string                `json:"processed_receipts"`
	ReceiptGrants    map[string]*ReceiptGrantRecord   `json:"receipt_grants,omitempty"`
	PVETemplates     map[string]*CustomPVETemplate    `json:"pve_templates,omitempty"`
	SettledRooms     map[string]*SettleResponse       `json:"settled_rooms"`
	Mails            map[string][]*MailMessage        `json:"mails"`
	Friends          map[string][]string              `json:"friends"`
	FriendRequests   map[string][]*FriendRequest      `json:"friend_requests"`
	ChatMessages     map[string][]*ChatMessage        `json:"chat_messages"`
	TowerLeaderboard map[int][]TowerLeaderboardEntry  `json:"tower_leaderboard"`
	GhostPool        map[int][]GhostSnapshot          `json:"ghost_pool,omitempty"`
	CustomPuzzles    map[string]*CustomPuzzle         `json:"custom_puzzles,omitempty"`
}

// SaveSnapshot atomically writes lobby state via temp file + fsync + rename.
func (s *Service) SaveSnapshot() error {
	if s.stateFile == "" {
		return nil
	}
	s.mu.RLock()
	snap := persistedState{
		Schema:           "lingfuduiyi.lobby.state.v2",
		SavedAt:          time.Now().UTC(),
		Players:          s.players,
		ProcessedReceipt: s.processedReceipts,
		ReceiptGrants:    s.receiptGrants,
		PVETemplates:     s.pveTemplates,
		SettledRooms:     s.settledRooms,
		Mails:            s.mails,
		Friends:          s.friends,
		FriendRequests:   s.friendRequests,
		ChatMessages:     s.chatMessages,
		TowerLeaderboard: s.towerLeaderboard,
		GhostPool:        s.ghostPool,
		CustomPuzzles:    s.customPuzzles,
	}
	raw, err := json.MarshalIndent(snap, "", "  ")
	s.mu.RUnlock()
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.stateFile)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp := s.stateFile + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, s.stateFile)
}

func (s *Service) loadSnapshot() error {
	if s.stateFile == "" {
		return nil
	}
	raw, err := os.ReadFile(s.stateFile)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var snap persistedState
	if err := json.Unmarshal(raw, &snap); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if snap.Players != nil {
		s.players = snap.Players
		for _, p := range s.players {
			p.ensureMaps()
			if p.Token != "" {
				s.tokenToPlayer[p.Token] = p.PlayerID
			}
		}
	}
	if snap.ProcessedReceipt != nil {
		s.processedReceipts = snap.ProcessedReceipt
	}
	if snap.ReceiptGrants != nil {
		s.receiptGrants = snap.ReceiptGrants
	}
	if snap.PVETemplates != nil {
		s.pveTemplates = snap.PVETemplates
	}
	if snap.SettledRooms != nil {
		s.settledRooms = snap.SettledRooms
	}
	if snap.Mails != nil {
		s.mails = snap.Mails
	}
	if snap.Friends != nil {
		s.friends = snap.Friends
	}
	if snap.FriendRequests != nil {
		s.friendRequests = snap.FriendRequests
	}
	if snap.ChatMessages != nil {
		s.chatMessages = snap.ChatMessages
	}
	if snap.TowerLeaderboard != nil {
		s.towerLeaderboard = snap.TowerLeaderboard
	}
	if snap.GhostPool != nil {
		s.ghostPool = snap.GhostPool
	}
	if snap.CustomPuzzles != nil {
		s.customPuzzles = snap.CustomPuzzles
	}
	return nil
}
