// Package session 保存「会话态」数据：上次底图、窗口尺寸、地图中心与缩放。
//
// 与 config（用户偏好）分离：会话态高频写入（每次平移/缩放、切底图、关窗），
// 且允许丢失/重建；配置文件则需稳定、可备份、可手改。两者不能混在一个文件里。
//
// 存储位置与 pins 会话缓存同目录：<UserConfigDir>/trailmap/session.json，
// 可用 TRAILMAP_SESSION_FILE 覆盖（测试隔离）。
package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// EnvFile 指定会话文件完整路径（测试/多实例隔离）。
const EnvFile = "TRAILMAP_SESSION_FILE"

const fileName = "session.json"

// View 地图视图与窗口尺寸（会话态，丢了最多是"回到默认视图"）。
type View struct {
	Width     int     `json:"width,omitempty"`
	Height    int     `json:"height,omitempty"`
	CenterLng float64 `json:"centerLng,omitempty"`
	CenterLat float64 `json:"centerLat,omitempty"`
	Zoom      float64 `json:"zoom,omitempty"`
}

// State 会话态快照。
type State struct {
	LastMap string `json:"lastMap,omitempty"`
	View    View   `json:"view"`
	// FavExpanded 收藏线路目录树里处于展开状态的目录相对路径（v0.23.9）。
	// 只记「展开」的：未记录过的目录（含新出现的目录）默认折叠。
	FavExpanded []string `json:"favExpanded,omitempty"`
}

// Dir 返回会话目录（与 pins 相同基目录）。
func Dir() (string, error) {
	if p := os.Getenv(EnvFile); p != "" {
		return filepath.Dir(p), nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "trailmap"), nil
}

// Path 返回会话文件路径。
func Path() (string, error) {
	if p := os.Getenv(EnvFile); p != "" {
		return p, nil
	}
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, fileName), nil
}

// Store 会话态存储（并发安全）。
type Store struct {
	mu   sync.Mutex
	path string // 空=仅内存（测试/无 home 环境），不落盘
	st   State
}

// Open 打开默认位置的会话文件；文件缺失或损坏时用空状态，不影响启动。
func Open() *Store {
	p, err := Path()
	if err != nil {
		return &Store{}
	}
	s := &Store{path: p}
	if data, err := os.ReadFile(p); err == nil {
		if json.Valid(data) {
			_ = json.Unmarshal(data, &s.st)
		} else if bak, err := os.ReadFile(p + ".bak"); err == nil && json.Valid(bak) {
			// 主文件损坏 → 回退备份（与 pins manifest 同样的容错策略）
			_ = json.Unmarshal(bak, &s.st)
		}
	}
	return s
}

// OpenAt 指定文件路径打开（测试用）；path 为空时退化为内存存储。
func OpenAt(path string) *Store {
	s := &Store{path: path}
	if path == "" {
		return s
	}
	if data, err := os.ReadFile(path); err == nil && json.Valid(data) {
		_ = json.Unmarshal(data, &s.st)
	}
	return s
}

// NewMemory 仅内存存储（不落盘，测试默认）。
func NewMemory() *Store { return &Store{} }

// Path 返回当前会话文件路径（内存存储为空）。
func (s *Store) Path() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.path
}

// Snapshot 返回会话态副本。
func (s *Store) Snapshot() State {
	if s == nil {
		return State{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st
}

// Update 修改会话态并原子落盘。
// 写入策略：序列化 → 现有有效文件备份为 .bak → 临时文件 → rename 替换。
func (s *Store) Update(fn func(*State)) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.st)
	return s.writeLocked()
}

func (s *Store) writeLocked() error {
	if s.path == "" {
		return nil
	}
	data, err := json.MarshalIndent(&s.st, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// 主文件有效则先备份，防止写坏后发现没有可回退版本
	if cur, err := os.ReadFile(s.path); err == nil && json.Valid(cur) {
		_ = os.WriteFile(s.path+".bak", cur, 0o644)
	}
	tmp, err := os.CreateTemp(dir, ".session-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, s.path)
}

// SeedFromLegacy 旧版 TOML 里的会话字段（last_map / [window]）迁移：
// 仅在会话文件尚无有效数据时写入，返回是否发生了迁移。
func SeedFromLegacy(s *Store, lastMap string, view View) (bool, error) {
	if s == nil {
		return false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.LastMap != "" || s.st.View != (View{}) {
		return false, nil // 已有会话态，不覆盖
	}
	if lastMap == "" && view == (View{}) {
		return false, nil
	}
	s.st.LastMap = lastMap
	s.st.View = view
	return true, s.writeLocked()
}

// Reset 清空会话态（例如用户要求重置视图；不影响配置文件）。
func (s *Store) Reset() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.st = State{}
	if s.path == "" {
		return nil
	}
	if err := os.Remove(s.path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("删除会话文件失败: %w", err)
	}
	return nil
}
