// Package session 管理打样任务与多轮复样上下文的持久化（JSON 文件，本地离线）。
package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"dyeassist/internal/color"
	"dyeassist/internal/recipe"
)

// Trial 是一次实物复样后的测色结果（分光仪光谱或数字孪生模拟）。
type Trial struct {
	RecordedAt   string              `json:"recorded_at"`
	RoundIndex   int                 `json:"round_index"`
	Reflectance  []float64           `json:"reflectance"`
	Lights       []color.LightResult `json:"lights"` // 实测 vs 客户样
	SpectralRMSE float64             `json:"spectral_rmse"`
	Simulated    bool                `json:"simulated,omitempty"` // true=用系统预测光谱代替实测（演示/联调）
	Note         string              `json:"note,omitempty"`
	Changes      []recipe.Change     `json:"changes,omitempty"` // 本轮实物上相对上一版实际改了什么
}

// Round 是一轮"模型提议 -> 内核折算 -> 闸口核对 -> （可选）复样实测"。
type Round struct {
	Index        int                   `json:"index"`
	CreatedAt    string                `json:"created_at"`
	Trigger      string                `json:"trigger"` // initial / revision
	OperatorNote string                `json:"operator_note,omitempty"`
	Prompt       string                `json:"prompt,omitempty"` // 发给模型的完整提示（审计）
	Proposal     *recipe.Proposal      `json:"proposal"`
	Planned      *recipe.PlannedRecipe `json:"planned"`
	Report       *recipe.Report        `json:"report"`
	Trial        *Trial                `json:"trial,omitempty"`
}

// Session 是一个客户色样打样任务。
type Session struct {
	ID                string            `json:"id"`
	CreatedAt         string            `json:"created_at"`
	UpdatedAt         string            `json:"updated_at"`
	Customer          string            `json:"customer"`
	ColorName         string            `json:"color_name"`
	TargetID          string            `json:"target_id,omitempty"`
	TargetReflectance []float64         `json:"target_reflectance"`
	SubstrateID       string            `json:"substrate_id"`
	Conditions        recipe.Conditions `json:"conditions"`
	BatchSelection    map[string]string `json:"batch_selection"`
	Gate              color.GateConfig  `json:"gate"`
	Rounds            []Round           `json:"rounds"`
	// Status: open（进行中）/ passed（闸口通过）/ escalated（多轮未过，需人工/扩染料）
	Status string `json:"status"`
}

// Store 是线程安全的会话存储。path 为空时仅内存（测试/演示）。
type Store struct {
	mu       sync.Mutex
	path     string
	sessions map[string]*Session
}

// NewStore 打开（或新建）JSON 存储。
func NewStore(path string) (*Store, error) {
	s := &Store{path: path, sessions: map[string]*Session{}}
	if path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				return s, nil
			}
			return nil, err
		}
		var list []*Session
		if err := json.Unmarshal(b, &list); err != nil {
			return nil, err
		}
		for _, sess := range list {
			s.sessions[sess.ID] = sess
		}
	}
	return s, nil
}

// Put 保存一个会话并落盘。
func (s *Store) Put(sess *Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess.UpdatedAt = NowStamp()
	s.sessions[sess.ID] = sess
	return s.flushLocked()
}

// Get 取会话。
func (s *Store) Get(id string) (*Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	return sess, ok
}

// List 按创建时间倒序返回全部会话。
func (s *Store) List() []*Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Session, 0, len(s.sessions))
	for _, sess := range s.sessions {
		out = append(out, sess)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out
}

func (s *Store) flushLocked() error {
	if s.path == "" {
		return nil
	}
	list := make([]*Session, 0, len(s.sessions))
	for _, sess := range s.sessions {
		list = append(list, sess)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt < list[j].CreatedAt })
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	if dir := filepath.Dir(s.path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// NowStamp 返回本地时间戳字符串（集中一处便于测试替换）。
func NowStamp() string { return time.Now().Format("2006-01-02 15:04:05") }

// NewID 生成会话 ID（时间+随机后缀由调用方保证唯一性场景；这里用纳秒）。
func NewID() string {
	return "S" + time.Now().Format("20060102-150405") + "-" + randSuffix()
}
