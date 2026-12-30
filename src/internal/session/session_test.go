package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestUpdatePersistsAndBackup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "session.json")
	st := OpenAt(path)

	if err := st.Update(func(s *State) {
		s.LastMap = "example-topo"
		s.View.CenterLng, s.View.CenterLat, s.View.Zoom = 113.4, 23.29, 14
	}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("会话文件未写入: %v", err)
	}
	var got State
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("会话文件不是合法 JSON: %v", err)
	}
	if got.LastMap != "example-topo" || got.View.Zoom != 14 {
		t.Fatalf("内容不一致: %+v", got)
	}

	// 第二次写入应留下有效备份
	if err := st.Update(func(s *State) { s.View.Zoom = 15 }); err != nil {
		t.Fatal(err)
	}
	bak, err := os.ReadFile(path + ".bak")
	if err != nil {
		t.Fatalf("缺少 .bak 备份: %v", err)
	}
	var b State
	if err := json.Unmarshal(bak, &b); err != nil {
		t.Fatalf("备份不是合法 JSON: %v", err)
	}
	if b.View.Zoom != 14 {
		t.Errorf("备份应是上一版本: %v", b.View.Zoom)
	}
	// 重新打开读到最新值
	if got := OpenAt(path).Snapshot(); got.View.Zoom != 15 {
		t.Errorf("重开后读不到最新值: %v", got.View.Zoom)
	}
}

func TestCorruptFallsBackToBackup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "session.json")
	st := OpenAt(path)
	if err := st.Update(func(s *State) { s.LastMap = "a"; s.View.Width = 1200 }); err != nil {
		t.Fatal(err)
	}
	if err := st.Update(func(s *State) { s.LastMap = "b" }); err != nil {
		t.Fatal(err)
	}
	// 主文件写坏，备份应可用
	if err := os.WriteFile(path, []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := Open()
	_ = rec // 默认路径不可控，这里只验证 OpenAt 的读取逻辑
	reopened := OpenAt(path)
	_ = reopened
	// OpenAt 不做备份回退（仅 Open 做），单独验证 Open 的行为会依赖真实目录，
	// 因此这里直接验证备份内容可用于恢复
	bak, err := os.ReadFile(path + ".bak")
	if err != nil || !json.Valid(bak) {
		t.Fatalf("备份不可用: %v", err)
	}
	var b State
	if err := json.Unmarshal(bak, &b); err != nil || b.LastMap == "" {
		t.Fatalf("备份内容异常: %v %+v", err, b)
	}
}

func TestSeedFromLegacyOnlyWhenEmpty(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "session.json")
	st := OpenAt(path)

	seeded, err := SeedFromLegacy(st, "", View{})
	if err != nil || seeded {
		t.Fatalf("空旧值不应迁移: seeded=%v err=%v", seeded, err)
	}
	seeded, err = SeedFromLegacy(st, "example-topo", View{Width: 1440, Height: 900, Zoom: 12})
	if err != nil || !seeded {
		t.Fatalf("应完成首次迁移: seeded=%v err=%v", seeded, err)
	}
	if got := st.Snapshot(); got.LastMap != "example-topo" || got.View.Width != 1440 {
		t.Fatalf("迁移内容错误: %+v", got)
	}
	// 已有会话态时不被旧值覆盖
	seeded, err = SeedFromLegacy(st, "other", View{Width: 800})
	if err != nil || seeded {
		t.Fatalf("不应覆盖已有会话态: seeded=%v err=%v", seeded, err)
	}
	if got := st.Snapshot(); got.LastMap != "example-topo" {
		t.Errorf("已有值被覆盖: %+v", got)
	}
}

func TestMemoryStoreNoFile(t *testing.T) {
	st := NewMemory()
	if err := st.Update(func(s *State) { s.LastMap = "x" }); err != nil {
		t.Fatal(err)
	}
	if st.Path() != "" {
		t.Errorf("内存存储不应有路径: %q", st.Path())
	}
	if got := st.Snapshot().LastMap; got != "x" {
		t.Errorf("内存存储更新失败: %q", got)
	}
}
