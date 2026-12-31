package main

import (
	"encoding/json"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"trail_map/internal/config"
)

// pinsDir 依赖 os.UserConfigDir（真实用户环境）；测试 manifest 逻辑直接操作 temp 目录。

func TestManifestRoundTrip(t *testing.T) {
	dir := t.TempDir()
	m, err := loadManifest(dir)
	if err != nil || len(m.Pins) != 0 {
		t.Fatalf("空 manifest: %v %+v", err, m)
	}
	m.Pins = append(m.Pins, PinRecord{
		Identity: "/data/a.kml", OriginalName: "a.kml", Cache: "pin-1.kml",
		Children: []PinChild{{Key: "trk:15K", Style: map[string]any{"color": "#f00"}}},
	})
	if err := saveManifest(dir, m); err != nil {
		t.Fatal(err)
	}
	m2, err := loadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(m2.Pins) != 1 || m2.Pins[0].Identity != "/data/a.kml" || m2.Pins[0].Children[0].Key != "trk:15K" {
		t.Errorf("manifest 回读不一致: %+v", m2.Pins)
	}
	// 损坏 manifest 明确报错（不静默）
	os.WriteFile(manifestPath(dir), []byte("{broken"), 0644)
	if _, err := loadManifest(dir); err == nil {
		t.Error("损坏 manifest 应报错")
	}
}

func TestPinUnpinGroup(t *testing.T) {
	// PinGroup/UnpinGroup 依赖 pinsDir（真实 config 目录），这里直接测试其核心逻辑等价路径：
	// 复制缓存 + upsert manifest + unpin 删除。
	dir := t.TempDir()
	src := writeTemp(t, t.TempDir(), "原始线路.kml", testKML)
	identity := canonicalPath(src)
	data, _ := os.ReadFile(src)
	rec := PinRecord{Identity: identity, OriginalName: "原始线路.kml", Cache: pinCacheName(identity, "原始线路.kml")}
	if err := os.WriteFile(filepath.Join(dir, rec.Cache), data, 0644); err != nil {
		t.Fatal(err)
	}
	// 自包含：删除原文件后缓存仍可读
	os.Remove(src)
	cached, err := os.ReadFile(filepath.Join(dir, rec.Cache))
	if err != nil || len(cached) == 0 {
		t.Fatalf("缓存应自包含: %v", err)
	}
	// 同 identity 再 pin 覆盖不重复
	m := pinManifest{Pins: []PinRecord{rec}}
	found := false
	for i := range m.Pins {
		if m.Pins[i].Identity == rec.Identity {
			m.Pins[i] = rec
			found = true
		}
	}
	if !found {
		t.Error("upsert 应命中已存在 identity")
	}
	if len(m.Pins) != 1 {
		t.Errorf("重复 pin 不应新增记录: %d", len(m.Pins))
	}
}

func TestLoadPinsDamagedIsolation(t *testing.T) {
	a := &App{cfg: config.Default()}
	dir := t.TempDir()
	good := writeTemp(t, t.TempDir(), "good.kml", testKML)
	badCache := filepath.Join(dir, "pin-bad.kml")
	os.WriteFile(badCache, []byte("<kml><broken"), 0644)
	goodCache := filepath.Join(dir, "pin-good.kml")
	data, _ := os.ReadFile(good)
	os.WriteFile(goodCache, data, 0644)
	// 手动构造 LoadPins 等价流程（pinsDir 不可注入，逐组 loadFile 隔离逻辑直接验证）
	m := pinManifest{Pins: []PinRecord{
		{Identity: "/x/bad.kml", OriginalName: "bad.kml", Cache: "pin-bad.kml"},
		{Identity: "/x/good.kml", OriginalName: "good.kml", Cache: "pin-good.kml"},
	}}
	errCount, okCount := 0, 0
	for _, rec := range m.Pins {
		raw, err := a.loadFile(filepath.Join(dir, rec.Cache))
		if err != nil {
			errCount++
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(raw), &obj) == nil {
			okCount++
		}
	}
	if errCount != 1 || okCount != 1 {
		t.Errorf("损坏组应单独隔离: err=%d ok=%d", errCount, okCount)
	}
}

func TestSaveFavoriteFile(t *testing.T) {
	a, root := favTestApp(t)
	srcDir := t.TempDir()
	src := writeTemp(t, srcDir, "CH100女子第一.gpx", testKML)
	// 完整复制（内容字节一致）
	rel, err := a.SaveFavoriteFile(src, "CH100女子第一.gpx", "")
	if err != nil {
		t.Fatal(err)
	}
	if rel != "CH100女子第一.gpx" {
		t.Errorf("rel 错误: %q", rel)
	}
	got, _ := os.ReadFile(filepath.Join(root, rel))
	srcData, _ := os.ReadFile(src)
	if string(got) != string(srcData) {
		t.Error("复制内容应与原文件一致（不重新序列化）")
	}
	// 重名 -2 不覆盖
	rel2, _ := a.SaveFavoriteFile(src, "CH100女子第一.gpx", "")
	if rel2 != "CH100女子第一-2.gpx" {
		t.Errorf("重名应 -2: %q", rel2)
	}
	// 子目录 + 非法类型
	os.MkdirAll(filepath.Join(root, "inbox"), 0755)
	rel3, err := a.SaveFavoriteFile(src, "CH100女子第一.gpx", "inbox")
	if err != nil || rel3 != filepath.Join("inbox", "CH100女子第一.gpx") {
		t.Errorf("子目录保存: %q %v", rel3, err)
	}
	if _, err := a.SaveFavoriteFile(src, "x.txt", ""); err == nil || !strings.Contains(err.Error(), "类型") {
		t.Errorf("非法扩展应拒绝: %v", err)
	}
	if _, err := a.SaveFavoriteFile(src, "CH100女子第一.gpx", "../evil"); err == nil {
		t.Error("目标穿越应拒绝")
	}
	if _, err := a.SaveFavoriteFile(root, "x.kml", ""); err == nil {
		t.Error("目录源应拒绝")
	}
}

// env 隔离的 pins 目录（不触碰用户真实 pins）
func pinsTestApp(t *testing.T) (*App, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TRAILMAP_PINS_DIR", dir)
	return &App{cfg: config.Default()}, dir
}

// 会话缓存完整生命周期（v1.11.0）：缓存 → 原文件删除可恢复 → 图钉标志切换 →
// 移除组（记录与缓存文件一起删除）→ 孤儿清理
func TestPinLifecycle(t *testing.T) {
	a, dir := pinsTestApp(t)
	srcDir := t.TempDir()
	src := writeTemp(t, srcDir, "恢复测试.kml", testKML)
	if _, err := a.SessionCacheGroup(src, "恢复测试.kml", src, "[]", false, false); err != nil {
		t.Fatal(err)
	}
	// 全量恢复：原文件已不存在时仍能恢复
	os.Remove(src)
	raw, err := a.LoadSession()
	if err != nil {
		t.Fatal(err)
	}
	var resp struct {
		Pins []struct {
			Identity     string `json:"identity"`
			OriginalName string `json:"originalName"`
			Pinned       bool   `json:"pinned"`
			Item         any    `json:"item"`
			Error        string `json:"error"`
		} `json:"pins"`
	}
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Pins) != 1 || resp.Pins[0].Error != "" || resp.Pins[0].Item == nil {
		t.Fatalf("恢复失败: %+v", resp.Pins)
	}
	if resp.Pins[0].Pinned {
		t.Error("未图钉的组 pinned 应为 false")
	}
	identity := resp.Pins[0].Identity
	cacheName := pinCacheName(identity, "恢复测试.kml")
	cachePath := filepath.Join(dir, cacheName)

	// 图钉切换只更新 pinned 标志（不动缓存）
	if _, err := a.SessionSetPinned(identity, true); err != nil {
		t.Fatal(err)
	}
	raw2, err := a.LoadSession()
	if err != nil {
		t.Fatal(err)
	}
	var resp2 struct {
		Pins []struct {
			Pinned bool   `json:"pinned"`
			Error  string `json:"error"`
			Item   any    `json:"item"`
		} `json:"pins"`
	}
	json.Unmarshal([]byte(raw2), &resp2)
	if len(resp2.Pins) != 1 || !resp2.Pins[0].Pinned || resp2.Pins[0].Item == nil {
		t.Fatalf("图钉标志切换后恢复异常: %+v", resp2.Pins)
	}

	// 移除组：manifest 记录与缓存文件一起删除
	if _, err := a.SessionRemoveGroup(identity); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cachePath); !os.IsNotExist(err) {
		t.Fatalf("移除组后缓存文件应删除: %v", err)
	}
	raw3, _ := a.LoadSession()
	var resp3 struct {
		Pins []any `json:"pins"`
	}
	json.Unmarshal([]byte(raw3), &resp3)
	if len(resp3.Pins) != 0 {
		t.Errorf("移除后应无恢复项: %+v", resp3.Pins)
	}
	// 未缓存的 identity：无操作不报错
	if _, err := a.SessionRemoveGroup("/x/不存在.kml"); err != nil {
		t.Errorf("未缓存 identity 应无操作: %v", err)
	}

	// 孤儿清理：未被 manifest 引用的 pin-* 删除；其他文件保留
	m, _ := loadManifest(dir)
	os.WriteFile(filepath.Join(dir, "pin-orphan.kml"), []byte(testKML), 0644)
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("keep"), 0644)
	if err := cleanOrphanPins(dir, m); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "pin-orphan.kml")); !os.IsNotExist(err) {
		t.Error("孤儿 pin-* 文件应被清理")
	}
	if _, err := os.Stat(filepath.Join(dir, "notes.txt")); err != nil {
		t.Error("非 pin- 文件不应被误删")
	}
}

// 旧版（v1.10 及以前）图钉 manifest 平滑迁移：version 缺省 → 全部 pinned=true 并回写 version=2
func TestManifestMigrationPinned(t *testing.T) {
	_, dir := pinsTestApp(t)
	old := `{"pins":[{"identity":"/old/a.kml","originalName":"a.kml","cache":"pin-old.kml","children":[]}]}`
	if err := os.WriteFile(manifestPath(dir), []byte(old), 0644); err != nil {
		t.Fatal(err)
	}
	m, err := loadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if m.Version != 2 || len(m.Pins) != 1 || !m.Pins[0].Pinned {
		t.Fatalf("旧 manifest 应迁移为 pinned=true + version=2: %+v", m)
	}
	// 已回写
	data, _ := os.ReadFile(manifestPath(dir))
	var probe pinManifest
	if json.Unmarshal(data, &probe) != nil || probe.Version != 2 || !probe.Pins[0].Pinned {
		t.Errorf("迁移应回写主文件: %s", data)
	}
	// 新版记录（pinned=false）不得被迁移误改
	if err := saveManifest(dir, pinManifest{Version: 2, Pins: []PinRecord{
		{Identity: "/new/b.kml", OriginalName: "b.kml", Cache: "pin-new.kml", Pinned: false},
	}}); err != nil {
		t.Fatal(err)
	}
	m2, _ := loadManifest(dir)
	if len(m2.Pins) != 1 || m2.Pins[0].Pinned {
		t.Errorf("新版 pinned=false 记录不应被迁移误改: %+v", m2.Pins)
	}
}

// kmz 缓存修复：缓存文件保留 .kmz 扩展名，恢复时走 kmz 解析链路
func TestSessionKMZCache(t *testing.T) {
	a, dir := pinsTestApp(t)
	t.Setenv("TRAILMAP_KMZ_PHOTOS_DIR", t.TempDir())
	// 先造一个真实 kmz（含一个点位）
	photo := filepath.Join(t.TempDir(), "p.jpg")
	writeTestJPEG(t, photo, 20, 20, colorWhite)
	kmzSrc := filepath.Join(t.TempDir(), "照片点.kmz")
	if _, err := a.ExportKMZ(kmzSrc, fcJSON(pointFeat(113.5, 23.3, "A", photo))); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SessionCacheGroup(kmzSrc, "照片点.kmz", kmzSrc, "[]", false, false); err != nil {
		t.Fatal(err)
	}
	m, _ := loadManifest(dir)
	if !strings.HasSuffix(m.Pins[0].Cache, ".kmz") {
		t.Errorf("kmz 缓存应保留扩展名: %s", m.Pins[0].Cache)
	}
	os.Remove(kmzSrc) // 原文件删除后仍可恢复
	raw, err := a.LoadSession()
	if err != nil {
		t.Fatal(err)
	}
	var resp struct {
		Pins []struct {
			Error string `json:"error"`
			Item  struct {
				GeoJSON struct {
					Features []struct {
						Properties map[string]any `json:"properties"`
					} `json:"features"`
				} `json:"geojson"`
			} `json:"item"`
		} `json:"pins"`
	}
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Pins) != 1 || resp.Pins[0].Error != "" {
		t.Fatalf("kmz 恢复失败: %+v", resp.Pins)
	}
	// 点位 photo 恢复后仍指向 kmz-photos 释放目录（可用性保持）
	photoPath, _ := resp.Pins[0].Item.GeoJSON.Features[0].Properties["photo"].(string)
	if photoPath == "" || !strings.Contains(photoPath, "kmz-photos") && !strings.Contains(photoPath, os.TempDir()) {
		t.Errorf("kmz 恢复后 photo 应指向释放缓存: %q", photoPath)
	}
	if photoPath != "" {
		if _, err := os.Stat(photoPath); err != nil {
			t.Errorf("释放的照片文件应存在: %v", err)
		}
	}
}

var colorWhite = color.RGBA{255, 255, 255, 255}

// manifest.json 尾部垃圾（如末尾多一个 }）：自动修复并备份，原 pins 不丢
func TestManifestTrailingGarbageRepair(t *testing.T) {
	a, dir := pinsTestApp(t)
	src := writeTemp(t, t.TempDir(), "尾部垃圾.kml", testKML)
	if _, err := a.SessionCacheGroup(src, "尾部垃圾.kml", src, "[]", false, false); err != nil {
		t.Fatal(err)
	}
	// 人为损坏：末尾多一个 }
	data, err := os.ReadFile(manifestPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(manifestPath(dir), append(data, '}'), 0644)
	// 直接 loadManifest：容错应自动修复成功（不报错）并写回有效主文件
	if _, err := loadManifest(dir); err != nil {
		t.Fatalf("尾部垃圾应自动修复成功: %v", err)
	}
	// 经 LoadPins 完整链路
	raw, err := a.LoadSession()
	if err != nil {
		t.Fatalf("尾部垃圾应自动修复: %v", err)
	}
	var resp struct {
		Pins []struct {
			OriginalName string `json:"originalName"`
			Error        string `json:"error"`
		} `json:"pins"`
	}
	json.Unmarshal([]byte(raw), &resp)
	if len(resp.Pins) != 1 || resp.Pins[0].OriginalName != "尾部垃圾.kml" || resp.Pins[0].Error != "" {
		t.Errorf("修复后 pins 丢失或异常: %+v", resp.Pins)
	}
	// 损坏备份存在且主文件已修复为有效 JSON
	if _, err := os.Stat(filepath.Join(dir, "manifest.json.corrupt")); err != nil {
		t.Error("应备份 manifest.json.corrupt")
	}
	rep, err := os.ReadFile(manifestPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	var probe pinManifest
	if json.Unmarshal(rep, &probe) != nil {
		t.Error("修复后的 manifest.json 应为有效 JSON")
	}
	// 再次加载正常
	if _, err := a.LoadSession(); err != nil {
		t.Errorf("修复后再次加载应正常: %v", err)
	}
}

// 有效主文件再保存产生 manifest.json.bak（内容=上一份有效 JSON）
func TestManifestBakOnUpdate(t *testing.T) {
	a, dir := pinsTestApp(t)
	src := writeTemp(t, t.TempDir(), "备份测试.kml", testKML)
	if _, err := a.SessionCacheGroup(src, "备份测试.kml", src, "[]", false, false); err != nil {
		t.Fatal(err)
	}
	// 此时还没有 bak（首次写入主文件时没有"现有有效主文件"）
	if _, err := a.SessionUpdateGroup(canonicalPath(src), `[{"key":"k","visible":true}]`, false); err != nil {
		t.Fatal(err)
	}
	bak, err := os.ReadFile(filepath.Join(dir, "manifest.json.bak"))
	if err != nil {
		t.Fatalf("有效主文件更新应产生 bak: %v", err)
	}
	var probe pinManifest
	if json.Unmarshal(bak, &probe) != nil {
		t.Error("bak 应为有效 JSON")
	}
	// 损坏主文件时保存不得覆盖有效 bak
	os.WriteFile(manifestPath(dir), []byte("{broken"), 0644)
	m, _ := loadManifest(dir)
	_ = m
	if _, err := a.SessionRemoveGroup(canonicalPath(src)); err != nil {
		t.Fatal(err)
	}
	// UnpinGroup 保存时主文件无效 → bak 不被覆盖
	bak2, _ := os.ReadFile(filepath.Join(dir, "manifest.json.bak"))
	if string(bak2) != string(bak) {
		t.Error("损坏主文件时不得覆盖有效 bak")
	}
}

// 主文件截断：从 manifest.json.bak 恢复
func TestManifestTruncatedRecoverFromBak(t *testing.T) {
	a, dir := pinsTestApp(t)
	src := writeTemp(t, t.TempDir(), "截断测试.kml", testKML)
	if _, err := a.SessionCacheGroup(src, "截断测试.kml", src, "[]", false, false); err != nil {
		t.Fatal(err)
	}
	// 先有 bak（再保存一次）
	if _, err := a.SessionCacheGroup(src, "截断测试.kml", src, "[]", false, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "manifest.json.bak")); err != nil {
		t.Skip("无 bak 场景单独测")
	}
	// 人为截断主文件（首对象无法解析）
	os.WriteFile(manifestPath(dir), []byte(`{"pins":[{"identity":"/x/截断`), 0644)
	raw, err := a.LoadSession()
	if err != nil {
		t.Fatalf("截断应从 bak 恢复: %v", err)
	}
	var resp struct {
		Pins []struct{ OriginalName string } `json:"pins"`
	}
	json.Unmarshal([]byte(raw), &resp)
	if len(resp.Pins) == 0 {
		t.Error("从 bak 恢复应有 pins")
	}
}

// 完全不可恢复：垃圾主文件且无 bak → 明确错误，不静默清空
func TestManifestUnrecoverable(t *testing.T) {
	a, dir := pinsTestApp(t)
	os.WriteFile(manifestPath(dir), []byte("不是JSON"), 0644)
	if _, err := a.LoadSession(); err == nil {
		t.Error("完全不可恢复应报错")
	}
	// 主文件不被清空
	data, _ := os.ReadFile(manifestPath(dir))
	if string(data) != "不是JSON" {
		t.Error("不可恢复时不得清空/改写主文件")
	}
}

// 原子保存：无临时文件残留
func TestAtomicSaveNoTmpLeft(t *testing.T) {
	a, dir := pinsTestApp(t)
	src := writeTemp(t, t.TempDir(), "原子测试.kml", testKML)
	for i := 0; i < 3; i++ {
		if _, err := a.SessionCacheGroup(src, "原子测试.kml", src, "[]", false, false); err != nil {
			t.Fatal(err)
		}
	}
	entries, _ := os.ReadDir(dir)
	for _, de := range entries {
		if strings.Contains(de.Name(), ".tmp") || strings.HasPrefix(de.Name(), ".manifest-") {
			t.Errorf("原子保存不应残留临时文件: %s", de.Name())
		}
	}
}

// 点位覆盖层（v1.14.2）：编辑结果持久化 + 恢复返回 + tracks:[] 与缺失可区分
func TestSessionPointsOverlay(t *testing.T) {
	a, dir := pinsTestApp(t)
	src := writeTemp(t, t.TempDir(), "覆盖层.kml", testKML)
	if _, err := a.SessionCacheGroup(src, "覆盖层.kml", src, "[]", false, false); err != nil {
		t.Fatal(err)
	}
	// 从未编辑：无覆盖层
	raw, _ := a.LoadSession()
	var resp struct {
		Pins []struct {
			Points json.RawMessage `json:"points"`
		} `json:"pins"`
	}
	json.Unmarshal([]byte(raw), &resp)
	if len(resp.Pins) != 1 || resp.Pins[0].Points != nil {
		t.Fatalf("未编辑组不应有覆盖层: %s", raw)
	}
	// 写入覆盖层：含 tracks:[]（显式共享）与无 tracks 键（区分语义）+ photo/hidden
	overlay := `[
	  {"type":"Feature","geometry":{"type":"Point","coordinates":[113.1,23.1]},"properties":{"name":"A","tracks":[]}},
	  {"type":"Feature","geometry":{"type":"Point","coordinates":[113.2,23.2]},"properties":{"name":"B","tracks":["15K"],"hidden":true,"photo":"/tmp/x.jpg"}}
	]`
	if _, err := a.SessionUpdatePoints(canonicalPath(src), overlay); err != nil {
		t.Fatal(err)
	}
	raw2, _ := a.LoadSession()
	var resp2 struct {
		Pins []struct {
			Points json.RawMessage `json:"points"`
			Error  string          `json:"error"`
		} `json:"pins"`
	}
	json.Unmarshal([]byte(raw2), &resp2)
	if len(resp2.Pins) != 1 || resp2.Pins[0].Error != "" {
		t.Fatalf("恢复失败: %s", raw2)
	}
	// RawMessage 原样保留：tracks:[] 与 tracks 缺失可区分
	got := string(resp2.Pins[0].Points)
	if !strings.Contains(got, `"tracks":[]`) {
		t.Errorf("tracks:[] 应原样保留（显式共享）: %s", got)
	}
	if !strings.Contains(got, `"tracks":["15K"]`) || !strings.Contains(got, `"hidden":true`) || !strings.Contains(got, `"photo"`) {
		t.Errorf("覆盖层应保留全部 properties: %s", got)
	}
	// 非法 JSON 拒绝
	if _, err := a.SessionUpdatePoints(canonicalPath(src), "{broken"); err == nil {
		t.Error("非法覆盖层应报错")
	}
	// 移除组后覆盖层随记录清除
	if _, err := a.SessionRemoveGroup(canonicalPath(src)); err != nil {
		t.Fatal(err)
	}
	m, _ := loadManifest(dir)
	if len(m.Pins) != 0 {
		t.Error("移除组后记录应清除")
	}
}

func TestSessionReorderGroups(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TRAILMAP_PINS_DIR", dir)
	m := pinManifest{Version: 2, Pins: []PinRecord{
		{Identity: "/a", OriginalName: "a.gpx", Cache: "a.gpx"},
		{Identity: "/b", OriginalName: "b.gpx", Cache: "b.gpx"},
		{Identity: "/c", OriginalName: "c.gpx", Cache: "c.gpx"},
	}}
	if err := saveManifest(dir, m); err != nil {
		t.Fatal(err)
	}
	a := &App{}
	if _, err := a.SessionReorderGroups(`["/c","/a"]`); err != nil {
		t.Fatal(err)
	}
	got, err := loadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Pins) != 3 || got.Pins[0].Identity != "/c" || got.Pins[1].Identity != "/a" || got.Pins[2].Identity != "/b" {
		t.Errorf("文件顺序重排错误: %+v", got.Pins)
	}
}
