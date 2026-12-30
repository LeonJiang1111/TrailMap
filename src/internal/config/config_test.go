package config

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var sessionKeyRe = regexp.MustCompile(`(?m)^(\[window\]|last_map[[:space:]]*=)`)

func hasSessionKeys(tomlText string) bool { return sessionKeyRe.MatchString(tomlText) }

func TestLoadCreatesDefault(t *testing.T) {
	dir := t.TempDir()
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	// 文件已生成
	if _, err := os.Stat(filepath.Join(dir, FileName)); err != nil {
		t.Fatalf("默认配置未生成: %v", err)
	}
	// 默认值
	if cfg.Export.DefaultZoom != 13 || cfg.Export.PadKm != 3 {
		t.Errorf("导出默认值错误: %+v", cfg.Export)
	}
	if !cfg.Online.OSM.Enabled || !cfg.Online.OSM.NeedsProxy {
		t.Errorf("OSM 默认应启用且需代理: %+v", cfg.Online.OSM)
	}
	if cfg.Online.EsriImagery.NeedsProxy {
		t.Errorf("Esri 默认不需代理")
	}
	if cfg.Cache.OnlineTilesMB != 64 || cfg.Window.Width != 1280 {
		t.Errorf("缓存/窗口默认值错误")
	}
}

func TestLoadFileOverrides(t *testing.T) {
	dir := t.TempDir()
	tomlText := `
default_map = "example-topo"
martin_dem_url = "http://192.168.1.10:3000/dem"

[proxy]
enabled = true
url = "socks5://127.0.0.1:1080"

[online.osm]
enabled = false
needs_proxy = true

[ui]
overlap_px = 7.5
point_labels = "hide"
`
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(tomlText), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DefaultMap != "example-topo" || cfg.MartinDemURL != "http://192.168.1.10:3000/dem" {
		t.Errorf("顶层覆盖失败: %+v", cfg)
	}
	if !cfg.Proxy.Enabled || cfg.Proxy.URL != "socks5://127.0.0.1:1080" {
		t.Errorf("代理覆盖失败: %+v", cfg.Proxy)
	}
	if cfg.Online.OSM.Enabled {
		t.Errorf("OSM enabled 覆盖失败")
	}
	if cfg.UI.OverlapPx != 7.5 || cfg.UI.PointLabels != "hide" {
		t.Errorf("UI 覆盖失败: %+v", cfg.UI)
	}
	// 未覆盖项保持默认
	if cfg.Export.DefaultZoom != 13 {
		t.Errorf("未覆盖项应保持默认 13, 得到 %d", cfg.Export.DefaultZoom)
	}
}

// 旧配置 force_labels 迁移：true → point_labels=force 且旧键清零；缺省 → auto
func TestPointLabelsLegacyMigration(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte("[ui]\nforce_labels = true\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.UI.PointLabels != "force" {
		t.Errorf("旧 force_labels=true 应迁移为 force, 得到 %q", cfg.UI.PointLabels)
	}
	if cfg.UI.ForceLabels {
		t.Error("迁移后 ForceLabels 应清零（保存时不再写出旧键）")
	}

	dir2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir2, FileName), []byte("[ui]\noverlap_offset = true\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg2, err := Load(dir2)
	if err != nil {
		t.Fatal(err)
	}
	if cfg2.UI.PointLabels != "auto" {
		t.Errorf("缺省 point_labels 应为 auto, 得到 %q", cfg2.UI.PointLabels)
	}

	// 非法取值收敛为 auto
	dir3 := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir3, FileName), []byte("[ui]\npoint_labels = \"bogus\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg3, err := Load(dir3)
	if err != nil {
		t.Fatal(err)
	}
	if cfg3.UI.PointLabels != "auto" {
		t.Errorf("非法 point_labels 应回退 auto, 得到 %q", cfg3.UI.PointLabels)
	}
}

// 图标大小/透明度钳制：缺省/非正回退默认值，超界钳到边界
func TestPointsIconConfNormalize(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte("[points]\nicon_size = 5.0\nicon_opacity = -1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Points.IconSize != 2.0 {
		t.Errorf("icon_size 超界应钳到 2.0, 得到 %v", cfg.Points.IconSize)
	}
	if cfg.Points.IconOpacity != 1.0 {
		t.Errorf("icon_opacity<=0 应回退 1.0, 得到 %v", cfg.Points.IconOpacity)
	}

	dir2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir2, FileName), []byte("[points]\nicon_style = true\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg2, err := Load(dir2)
	if err != nil {
		t.Fatal(err)
	}
	if cfg2.Points.IconSize != 1 || cfg2.Points.IconOpacity != 1 {
		t.Errorf("缺省应为 1/1, 得到 %v/%v", cfg2.Points.IconSize, cfg2.Points.IconOpacity)
	}
}

func TestEnvOverrides(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ROUTE_MAP_MARTIN_DEM", "http://env:3000/dem")
	t.Setenv("ROUTE_MAP_DATA", "/data")
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MartinDemURL != "http://env:3000/dem" || cfg.DataDir != "/data" {
		t.Errorf("环境变量未生效: %+v", cfg)
	}
}

func TestSaveRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	next := cfg.Clone()
	next.DefaultMap = "online:osm"
	cfg.Update(&next)
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	// 重新加载验证
	cfg2, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg2.DefaultMap != "online:osm" {
		t.Errorf("Save 回读不一致: %q", cfg2.DefaultMap)
	}
	// 会话态不再写入 TOML（v0.21.1 起由 session.json 保存）
	data, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if hasSessionKeys(string(data)) {
		t.Errorf("配置文件不应再包含会话字段:\n%s", data)
	}
}

// 旧版 TOML 的会话字段仍可读出，且 Save 后从文件消失（迁移到 session.json）
func TestLegacySessionFields(t *testing.T) {
	dir := t.TempDir()
	legacy := "last_map = \"example-topo\"\n[window]\nwidth = 1440\nheight = 900\ncenter_lng = 113.5\ncenter_lat = 23.2\nzoom = 12\n"
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	lastMap, view := cfg.LegacySession()
	if lastMap != "example-topo" || view.Width != 1440 || view.Zoom != 12 {
		t.Fatalf("旧会话字段读取错误: %q %+v", lastMap, view)
	}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, FileName))
	if hasSessionKeys(string(data)) {
		t.Errorf("旧会话字段应被移除:\n%s", data)
	}
	// 原子写会留下 .bak
	if _, err := os.Stat(filepath.Join(dir, FileName+".bak")); err != nil {
		t.Errorf("应保留 .bak 备份: %v", err)
	}
}

// 首次启动 Created=true，再次加载 false
func TestCreatedFlag(t *testing.T) {
	dir := t.TempDir()
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Created {
		t.Error("首次创建配置应 Created=true")
	}
	cfg2, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg2.Created {
		t.Error("已有配置文件应 Created=false")
	}
}

// 兼容旧配置文件名：新名缺失时读取 route_map.toml；保存一律写 trail_map.toml
func TestLegacyFileNameCompat(t *testing.T) {
	dir := t.TempDir()
	legacy := `
default_map = "online:esri_imagery"

[time]
mass_fatigue = 0.66
`
	if err := os.WriteFile(filepath.Join(dir, LegacyFileName), []byte(legacy), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DefaultMap != "online:esri_imagery" {
		t.Errorf("旧名配置未读取: %q", cfg.DefaultMap)
	}
	if !almostEqF(cfg.Time.MassFatigue, 0.66) {
		t.Errorf("旧名配置 [time] 节未读取: %v", cfg.Time.MassFatigue)
	}
	if cfg.Created {
		t.Error("读取旧名配置不应标记 Created（非首次）")
	}
	// 保存写新名（迁移旧值），旧名保留
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, FileName)); err != nil {
		t.Fatalf("保存未生成新名配置: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, LegacyFileName)); err != nil {
		t.Errorf("旧名配置不应被删除: %v", err)
	}
	// 新旧同时存在时优先新名：改写旧名为不同值，应仍读到新名的 0.66
	if err := os.WriteFile(filepath.Join(dir, LegacyFileName), []byte("[time]\nmass_fatigue = 0.99\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg2, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !almostEqF(cfg2.Time.MassFatigue, 0.66) {
		t.Errorf("新旧并存时应读新名（迁移值 0.66）: %v", cfg2.Time.MassFatigue)
	}
}

func almostEqF(a, b float64) bool { return a > b-1e-9 && a < b+1e-9 }

// 配置目录必须固定、与工作目录无关；Save 在 dir 为空时也绝不能静默丢弃设置。
func TestDefaultDirFromEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(EnvConfigDir, dir)
	if got := DefaultDir(); got != dir {
		t.Errorf("DefaultDir() 应返回 %s, 得到 %s", dir, got)
	}
}

func TestSaveWithoutDirFallsBackToDefaultDir(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(EnvConfigDir, dir)
	cfg := Default() // dir 为空，模拟启动时读取失败退化为默认值
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save 不应静默失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, FileName)); err != nil {
		t.Fatalf("应写入 DefaultDir: %v", err)
	}
	if cfg.Dir() != dir {
		t.Errorf("Save 后 Dir() 应更新为 %s, 得到 %q", dir, cfg.Dir())
	}
}

// data_dir（设置中选择的 mbtiles 目录）必须能持久化并在下次 Load 时读回。
func TestDataDirPersists(t *testing.T) {
	dir := t.TempDir()
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	maps := filepath.Join(dir, "maps")
	if err := os.MkdirAll(maps, 0o755); err != nil {
		t.Fatal(err)
	}
	next := cfg.Clone()
	next.DataDir = maps
	cfg.Update(&next)
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	back, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if back.DataDir != maps {
		t.Fatalf("data_dir 未持久化: %q", back.DataDir)
	}
}

// 旧版把配置写在数据目录，升级后应迁移到固定配置目录一次。
func TestMigrateIfNeeded(t *testing.T) {
	legacy := t.TempDir()
	if err := os.WriteFile(filepath.Join(legacy, LegacyFileName),
		[]byte("data_dir = \"/tmp/maps\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	os.RemoveAll(dst) // 目标目录尚不存在：Save/Load 时创建
	os.MkdirAll(dst, 0o755)
	src, err := MigrateIfNeeded(dst, []string{legacy})
	if err != nil {
		t.Fatal(err)
	}
	if src != filepath.Join(legacy, LegacyFileName) {
		t.Errorf("迁移来源错误: %q", src)
	}
	data, err := os.ReadFile(filepath.Join(dst, FileName))
	if err != nil {
		t.Fatalf("迁移后应存在新名配置: %v", err)
	}
	if !strings.Contains(string(data), "data_dir") {
		t.Errorf("迁移内容不对: %s", data)
	}
	// 目标已有配置时不覆盖
	if src, err := MigrateIfNeeded(dst, []string{legacy}); err != nil || src != "" {
		t.Errorf("已有配置时不应再迁移: src=%q err=%v", src, err)
	}
}

func TestDefaultRemoteDEMDisabled(t *testing.T) {
	if got := Default().MartinDemURL; got != "" {
		t.Errorf("默认远程 DEM 地址应为空，得到 %q", got)
	}
}
