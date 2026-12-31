// Package config 管理 trail_map.toml 配置文件：默认值 → 配置文件 → 环境变量。
// 兼容旧名：route_map.toml 存在且新名不存在时读取旧名，保存时一律写新名。
package config

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/BurntSushi/toml"
)

// FileName 配置文件名（v1.0.40 起由 route_map.toml 更名为 trail_map.toml）。
const FileName = "trail_map.toml"

// LegacyFileName 旧版配置文件名：新名不存在时兼容读取，保存仍写新名。
const LegacyFileName = "route_map.toml"

type ProxyConf struct {
	Enabled bool   `toml:"enabled" json:"enabled"`
	URL     string `toml:"url" json:"url"`
}

type OnlineSourceConf struct {
	Enabled    bool `toml:"enabled" json:"enabled"`
	NeedsProxy bool `toml:"needs_proxy" json:"needsProxy"`
}

type OnlineConf struct {
	OSM         OnlineSourceConf `toml:"osm" json:"osm"`
	OpenTopoMap OnlineSourceConf `toml:"opentopomap" json:"openTopoMap"`
	EsriImagery OnlineSourceConf `toml:"esri_imagery" json:"esriImagery"`
	OpenFreeMap OnlineSourceConf `toml:"openfreemap" json:"openFreeMap"`
}

type ExportConf struct {
	DefaultZoom int     `toml:"default_zoom" json:"defaultZoom"`
	PadKm       float64 `toml:"pad_km" json:"padKm"`
}

type UIConf struct {
	// PointLabels 标记点位名称显示方式：auto 智能避让（默认）/ hide 不显示 / force 强制全显示
	PointLabels string `toml:"point_labels" json:"pointLabels"`
	// ForceLabels 旧配置键（v0.28.0 前），仅用于读取迁移；omitempty 保存时不再写出
	ForceLabels      bool    `toml:"force_labels,omitempty" json:"-"`
	ProfileOpacity   float64 `toml:"profile_opacity" json:"profileOpacity"`     // 爬升图背景透明度 0.1–1.0
	PanelOpacity     float64 `toml:"panel_opacity" json:"panelOpacity"`         // 详情面板背景透明度 0.1–1.0
	OverlapOffset    bool    `toml:"overlap_offset" json:"overlapOffset"`       // 线路重叠偏移开关
	OverlapDirection string  `toml:"overlap_direction" json:"overlapDirection"` // alternate/left/right
	OverlapPx        float64 `toml:"overlap_px" json:"overlapPx"`               // 相邻重叠线路屏幕间距 3–10
	// PhotoThumbs 照片缩略图开关（nil=默认开启；指针区分「旧配置无此键」与显式关闭）
	PhotoThumbs *bool `toml:"photo_thumbs,omitempty" json:"photoThumbs,omitempty"`
	// CheckUpdates 启动时检查 GitHub 新版本（nil=默认开启；指针区分「旧配置无此键」与显式关闭）
	CheckUpdates *bool `toml:"check_updates,omitempty" json:"checkUpdates,omitempty"`
}

// normalize 规范化派生/迁移字段：point_labels 收敛到 auto/hide/force；
// 旧配置 force_labels = true 迁移为 force（显式 hide/force 优先），迁移后清零（保存时不再写出旧键）。
func (c *Config) normalize() {
	switch c.UI.PointLabels {
	case "hide", "force":
		// 文件中显式选择了非默认值：新键优先，忽略旧键
	default: // "auto"（缺省/显式默认）与非法值
		if c.UI.ForceLabels {
			c.UI.PointLabels = "force"
		} else {
			c.UI.PointLabels = "auto"
		}
	}
	c.UI.ForceLabels = false
	// 图标大小/透明度钳制（缺省/非法回退默认值）
	if c.Points.IconSize <= 0 {
		c.Points.IconSize = 1
	}
	c.Points.IconSize = min(2.0, max(0.5, c.Points.IconSize))
	if c.Points.IconOpacity <= 0 {
		c.Points.IconOpacity = 1
	}
	c.Points.IconOpacity = min(1.0, max(0.1, c.Points.IconOpacity))
}

// PointsConf 点位类型（GPX <type>）偏好：只保留勾选的类型在编辑下拉与地图图标中使用。
type PointsConf struct {
	EnabledTypes []string `toml:"enabled_types" json:"enabledTypes"`
	// IconStyle 地图上是否用类型图标（SDF 图标，颜色随点位颜色 labelColor）显示点位；
	// 默认 false = 沿用彩色圆点，老用户升级后外观不变。
	IconStyle bool `toml:"icon_style" json:"iconStyle"`
	// IconSize 点位图标大小倍率（0.5–2.0，1.0=原始大小）；IconOpacity 图标透明度（0.1–1.0）
	IconSize    float64 `toml:"icon_size" json:"iconSize"`
	IconOpacity float64 `toml:"icon_opacity" json:"iconOpacity"`
}

// DefaultPointTypes 默认勾选的点位类型（v0.25.0）。
var DefaultPointTypes = []string{
	"start", "finish", "checkpoint", "aid", "guide",
	"marshal", "hazard", "alert", "rescue", "toilet",
}

type AnalysisConf struct {
	ResampleM   float64 `toml:"resample_m" json:"resampleM"`
	Interp      string  `toml:"interp" json:"interp"`
	MinClimbM   float64 `toml:"min_climb_m" json:"minClimbM"`
	MinDescentM float64 `toml:"min_descent_m" json:"minDescentM"`
	HysteresisM float64 `toml:"hysteresis_m" json:"hysteresisM"`
	ApplyScope  string  `toml:"apply_scope" json:"applyScope"` // never/dem/original/always
}

type CacheConf struct {
	OnlineTilesMB int `toml:"online_tiles_mb" json:"onlineTilesMB"`
}

// TimeConf 用时分析（V1 模型）参数。
type TimeConf struct {
	ClimbFactor   float64 `toml:"climb_factor" json:"climbFactor"`     // 爬升折算：每 100m 爬升 = climbFactor km-effort
	DescentFactor float64 `toml:"descent_factor" json:"descentFactor"` // 下降折算系数 c_d
	T1            float64 `toml:"t1" json:"t1"`                        // 技术等级系数 K
	T2            float64 `toml:"t2" json:"t2"`
	T3            float64 `toml:"t3" json:"t3"`
	T4            float64 `toml:"t4" json:"t4"`
	EliteFatigue  float64 `toml:"elite_fatigue" json:"eliteFatigue"`   // 精英疲劳参数 a_e
	CutoffFatigue float64 `toml:"cutoff_fatigue" json:"cutoffFatigue"` // 关门疲劳参数 a_c
	MassFatigue   float64 `toml:"mass_fatigue" json:"massFatigue"`     // 大众疲劳参数 a_m（计划组权重）
	ElitePace     float64 `toml:"elite_pace" json:"elitePace"`         // 精英基准等效配速（分钟/km-effort，精英组始终按此计算）
}

type WindowConf struct {
	Width     int     `toml:"width" json:"width"`
	Height    int     `toml:"height" json:"height"`
	CenterLat float64 `toml:"center_lat" json:"centerLat"`
	CenterLng float64 `toml:"center_lng" json:"centerLng"`
	Zoom      float64 `toml:"zoom" json:"zoom"`
}

type Config struct {
	Proxy        ProxyConf  `toml:"proxy" json:"proxy"`
	Online       OnlineConf `toml:"online" json:"online"`
	MartinDemURL string     `toml:"martin_dem_url" json:"martinDemURL"`
	DataDir      string     `toml:"data_dir" json:"dataDir"`
	FontsDir     string     `toml:"fonts_dir" json:"fontsDir"`
	DefaultMap   string     `toml:"default_map" json:"defaultMap"`
	// LastMap / Window 为旧版会话字段：仅用于读取旧 TOML 并迁移到 session.json，
	// Save 不再写回（v0.21.1 起会话态由 internal/session 管理）。
	LastMap      string       `toml:"last_map" json:"lastMap"`
	FavoritesDir string       `toml:"favorites_dir" json:"favoritesDir"` // 收藏线路目录，空=默认 文稿/trailmap
	Export       ExportConf   `toml:"export" json:"export"`
	Points       PointsConf   `toml:"points" json:"points"`
	UI           UIConf       `toml:"ui" json:"ui"`
	Cache        CacheConf    `toml:"cache" json:"cache"`
	Analysis     AnalysisConf `toml:"analysis" json:"analysis"`
	Time         TimeConf     `toml:"time" json:"time"`
	Window       WindowConf   `toml:"window" json:"window"` // 旧版会话字段（不落盘）

	mu      *sync.Mutex
	dir     string
	Created bool `toml:"-" json:"-"` // 本次启动是否新建了配置文件（首次启动）
}

// Default 内置默认值。
func Default() *Config {
	trueV := true
	return &Config{
		mu:    &sync.Mutex{},
		Proxy: ProxyConf{Enabled: false, URL: "http://127.0.0.1:7890"},
		Online: OnlineConf{
			OSM:         OnlineSourceConf{Enabled: true, NeedsProxy: true},
			OpenTopoMap: OnlineSourceConf{Enabled: true, NeedsProxy: true},
			EsriImagery: OnlineSourceConf{Enabled: true, NeedsProxy: false},
			OpenFreeMap: OnlineSourceConf{Enabled: true, NeedsProxy: false},
		},
		MartinDemURL: "",
		Export:       ExportConf{DefaultZoom: 13, PadKm: 3},
		Points:       PointsConf{EnabledTypes: append([]string{}, DefaultPointTypes...), IconStyle: false, IconSize: 1, IconOpacity: 1},
		UI:           UIConf{PointLabels: "auto", ProfileOpacity: 0.75, PanelOpacity: 0.7, OverlapOffset: false, OverlapDirection: "alternate", OverlapPx: 4, PhotoThumbs: &trueV, CheckUpdates: &trueV},
		Cache:        CacheConf{OnlineTilesMB: 64},
		Analysis:     AnalysisConf{ResampleM: 25, Interp: "bilinear", MinClimbM: 3, MinDescentM: 3, HysteresisM: 5, ApplyScope: "dem"},
		Time:         TimeConf{ClimbFactor: 1, DescentFactor: 0.30, T1: 1.00, T2: 1.10, T3: 1.30, T4: 1.50, EliteFatigue: 0.20, CutoffFatigue: 0.50, MassFatigue: 0.40, ElitePace: 4.0},
		Window:       WindowConf{Width: 1280, Height: 800, CenterLng: 114.074476, CenterLat: 22.791416, Zoom: 9},
	}
}

const defaultTOML = `# TrailMap 配置文件（自动生成）
# 优先级：环境变量 > 本文件 > 内置默认值
# 环境变量：ROUTE_MAP_DATA / ROUTE_MAP_FONTS / ROUTE_MAP_MARTIN_DEM（保持兼容）

martin_dem_url = ""                  # 可选：自建 Martin Terrain RGB 回退地址，空=禁用远程 DEM
default_map = ""                     # 默认底图 id（如 example-topo / online:osm），空=列表第一个
favorites_dir = ""               # 收藏线路目录，空=默认 用户文稿目录/trailmap（自动创建）
data_dir = ""                    # 本地 mbtiles 地图目录（设置中可选择），空=自动探测
fonts_dir = ""                   # glyph 字体目录，空=自动探测

[proxy]
enabled = false                  # 在线地图代理开关（OSM/OpenTopoMap 需要）
url = "http://127.0.0.1:7890"    # 支持 http:// 和 socks5://

[online.osm]           # OpenStreetMap 标准图（官方 tile.openstreetmap.org；遵守瓦片服务政策）
enabled = true
needs_proxy = true
[online.opentopomap]   # OpenTopoMap 地形图（需代理）
enabled = true
needs_proxy = true
[online.esri_imagery]  # Esri 世界影像（直连可用）
enabled = true
needs_proxy = false
[online.openfreemap]   # OpenFreeMap 矢量（直连可用，OpenMapTiles schema）
enabled = true
needs_proxy = false

[export]
default_zoom = 13      # 导出图片默认层级
pad_km = 3             # 导出默认边框（公里）

[points]
# 点位类型（GPX <type>）：只列出勾选的类型供编辑下拉与地图图标使用。
# 可选值：start finish checkpoint timing aid water medical rescue guide marshal
#         hazard alert cutoff exit parking transport camp dropbag viewpoint
#         summit crossing toilet rest photo hotel
enabled_types = ["start", "finish", "checkpoint", "aid", "guide", "marshal", "hazard", "alert", "rescue", "toilet"]
# 地图上是否用类型图标显示点位（false = 彩色圆点；图标颜色沿用点位颜色）
icon_style = false
icon_size = 1.0            # 点位图标大小倍率（0.5–2.0，1.0=原始大小）
icon_opacity = 1.0         # 点位图标透明度（0.1–1.0，1.0=不透明）

[ui]
point_labels = "auto"  # 标记点位名称：auto 智能避让 / hide 不显示 / force 强制全显示（下次启动默认值）
profile_opacity = 0.75 # 爬升图背景透明度（0.1–1.0，1.0=不透明）
panel_opacity = 0.7    # 详情面板背景透明度（0.1–1.0）
overlap_offset = false     # 线路重叠偏移开关（顶栏可切换并持久化）
overlap_direction = "alternate"  # 偏移方向：alternate 左右交替 / left 全部向左 / right 全部向右
overlap_px = 4         # 相邻重叠线路屏幕间距（3–10 px）
photo_thumbs = true    # 照片缩略图：点位带照片时在地图上显示缩略图（false=统一 📷 图标）
check_updates = true   # 启动时检查 GitHub 新版本（每天最多一次，失败不提示）

[cache]
online_tiles_mb = 64   # 在线瓦片内存缓存上限（MB）

[analysis]
resample_m = 25        # 轨迹重采样距离（米，WGS84 水平距离等间距）
interp = "bilinear"    # DEM 插值方式：bilinear / nearest
min_climb_m = 3        # 最小有效爬升阈值（米）
min_descent_m = 3      # 最小有效下降阈值（米）
hysteresis_m = 5       # 滞回缓冲阈值（米）：方向反转需超过该幅度才确认
apply_scope = "dem"    # 参数生效场景：never 不生效 / dem 仅本地高程 / original 仅原始轨迹 / always 一直有效

[time]                 # 用时分析（V1 模型）参数
climb_factor = 1       # 爬升折算：每 100m 爬升折算为 1 km-effort
descent_factor = 0.30  # 下降折算系数 c_d（每 100m 下降折算 0.30 km-effort）
t1 = 1.00              # 技术等级系数 K：T1 容易通过
t2 = 1.10              # T2 普通山径
t3 = 1.30              # T3 连续石阶/较陡山径
t4 = 1.50              # T4 高技术要求
elite_fatigue = 0.20   # 精英疲劳参数 a_e
cutoff_fatigue = 0.50  # 关门疲劳参数 a_c
mass_fatigue = 0.40    # 大众疲劳参数 a_m（计划组权重 Wm=E′×(1+a_m×x²)）
elite_pace = 4.0       # 精英基准等效配速（分钟/km-effort，精英组始终按此计算）

# 注：v0.21.1 起"上次底图 / 窗口尺寸 / 地图中心与缩放"不再写入本文件，
# 改由同目录的 session.json 保存（会话态，可丢可重建）。旧文件中的
# last_map 与 [window] 会在首次启动时自动迁移进 session.json。
`

// 配置目录环境变量：显式指定配置文件目录（测试/多实例隔离用）。
const EnvConfigDir = "TRAIL_MAP_CONFIG_DIR"

const appDirName = "trailmap"

// legacyAppDirName v0.20.x 及以前的配置目录（与 pins 的 trailmap 目录只差下划线），
// 仅用于把旧配置迁移到统一目录。
const legacyAppDirName = "trail_map"

// DefaultDir 返回固定的用户配置目录：与工作目录、可执行文件位置无关。
// macOS: ~/Library/Application Support/trailmap
// Windows: %APPDATA%\trailmap
// Linux: ~/.config/trailmap
// 可用 TRAIL_MAP_CONFIG_DIR 覆盖。
func DefaultDir() string {
	if d := os.Getenv(EnvConfigDir); d != "" {
		return d
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	switch runtime.GOOS {
	case "windows":
		if appdata := os.Getenv("APPDATA"); appdata != "" {
			return filepath.Join(appdata, appDirName)
		}
		return filepath.Join(home, "AppData", "Roaming", appDirName)
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", appDirName)
	default:
		return filepath.Join(home, ".config", appDirName)
	}
}

// LegacyDefaultDir 返回 v0.20.x 的旧配置目录（trail_map），用于一次性迁移。
func LegacyDefaultDir() string {
	if d := os.Getenv(EnvConfigDir); d != "" {
		return d // 显式指定目录时不做旧目录迁移
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	switch runtime.GOOS {
	case "windows":
		if appdata := os.Getenv("APPDATA"); appdata != "" {
			return filepath.Join(appdata, legacyAppDirName)
		}
		return filepath.Join(home, "AppData", "Roaming", legacyAppDirName)
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", legacyAppDirName)
	default:
		return filepath.Join(home, ".config", legacyAppDirName)
	}
}

// ancestorDirs 返回 dir 自身及其祖先（最多 8 层）。
func ancestorDirs(dir string) []string {
	var out []string
	for i := 0; i < 8 && dir != "" && dir != "/" && dir != "."; i++ {
		out = append(out, dir)
		dir = filepath.Dir(dir)
	}
	return out
}

// LegacyDirs 返回旧版可能存放配置文件的位置（可执行文件所在目录与工作目录
// 及其祖先）。旧版把配置写在「含 *.mbtiles 的目录」，Finder 启动 .app 时
// 落点还会变成 / 之类不可写位置——这里仅用于迁移到 DefaultDir。
func LegacyDirs() []string {
	seen := map[string]bool{}
	var out []string
	add := func(d string) {
		if d == "" || d == "/" || d == "." || seen[d] {
			return
		}
		seen[d] = true
		out = append(out, d)
	}
	if exe, err := os.Executable(); err == nil {
		for _, d := range ancestorDirs(filepath.Dir(exe)) {
			add(d)
		}
	}
	if wd, err := os.Getwd(); err == nil {
		for _, d := range ancestorDirs(wd) {
			add(d)
		}
	}
	return out
}

// MigrateIfNeeded 在 dstDir 尚无配置文件时，从 legacy 目录里找到的第一份
// trail_map.toml / route_map.toml 复制过去，返回来源路径（无需迁移返回 ""）。
func MigrateIfNeeded(dstDir string, legacy []string) (string, error) {
	if dstDir == "" {
		return "", nil
	}
	for _, name := range []string{FileName, LegacyFileName} {
		if _, err := os.Stat(filepath.Join(dstDir, name)); err == nil {
			return "", nil // 已有配置，不动
		}
	}
	for _, dir := range legacy {
		if dir == dstDir {
			continue
		}
		for _, name := range []string{FileName, LegacyFileName} {
			src := filepath.Join(dir, name)
			st, err := os.Stat(src)
			if err != nil || st.IsDir() || st.Size() == 0 {
				continue
			}
			if err := os.MkdirAll(dstDir, 0o755); err != nil {
				return "", err
			}
			in, err := os.Open(src)
			if err != nil {
				continue
			}
			data, err := io.ReadAll(in)
			in.Close()
			if err != nil || len(data) == 0 {
				continue
			}
			if werr := os.WriteFile(filepath.Join(dstDir, FileName), data, 0o644); werr != nil {
				return "", werr
			}
			return src, nil
		}
	}
	return "", nil
}

// Load 从 dir 加载配置；文件不存在则写入默认配置。环境变量最后覆盖。
// 新名 trail_map.toml 优先；不存在但旧名 route_map.toml 存在时读取旧名（保存时写新名）。
func Load(dir string) (*Config, error) {
	cfg := Default()
	cfg.dir = dir
	path := filepath.Join(dir, FileName)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		legacy := filepath.Join(dir, LegacyFileName)
		data, err = os.ReadFile(legacy)
	}
	if os.IsNotExist(err) {
		// 首次启动生成默认配置（目录不存在时先创建）
		if merr := os.MkdirAll(filepath.Dir(path), 0o755); merr != nil {
			return nil, merr
		}
		if werr := os.WriteFile(path, []byte(defaultTOML), 0644); werr != nil {
			return nil, werr
		}
		data = []byte(defaultTOML)
		cfg.Created = true
	} else if err != nil {
		return nil, err
	}
	if err := toml.Unmarshal(data, cfg); err != nil {
		return nil, err
	}
	cfg.normalize()
	cfg.applyEnv()
	return cfg, nil
}

func (c *Config) applyEnv() {
	if v := os.Getenv("ROUTE_MAP_DATA"); v != "" {
		c.DataDir = v
	}
	if v := os.Getenv("ROUTE_MAP_FONTS"); v != "" {
		c.FontsDir = v
	}
	if v := os.Getenv("ROUTE_MAP_MARTIN_DEM"); v != "" {
		c.MartinDemURL = v
	}
}

// LegacySession 返回旧版 TOML 中的会话字段（last_map / [window]），供迁移到
// session.json；迁移完可忽略这些字段（Save 不会再写它们）。
func (c *Config) LegacySession() (lastMap string, view WindowConf) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.LastMap, c.Window
}

// diskConfig 是真正写入 TOML 的字段集合：只含用户偏好/路径/参数，
// 不含会话态（last_map / window）。
type diskConfig struct {
	Proxy        ProxyConf    `toml:"proxy"`
	Online       OnlineConf   `toml:"online"`
	MartinDemURL string       `toml:"martin_dem_url"`
	DataDir      string       `toml:"data_dir"`
	FontsDir     string       `toml:"fonts_dir"`
	DefaultMap   string       `toml:"default_map"`
	FavoritesDir string       `toml:"favorites_dir"`
	Export       ExportConf   `toml:"export"`
	Points       PointsConf   `toml:"points"`
	UI           UIConf       `toml:"ui"`
	Cache        CacheConf    `toml:"cache"`
	Analysis     AnalysisConf `toml:"analysis"`
	Time         TimeConf     `toml:"time"`
}

// Save 写回配置文件（不带注释，只写偏好字段）。
// 配置目录为空时（例如启动时读取失败退化为默认值）回退到 DefaultDir，
// 绝不静默丢弃设置。
func (c *Config) Save() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	dir := c.dir
	if dir == "" {
		dir = DefaultDir()
		if dir == "" {
			return fmt.Errorf("无法确定配置目录，设置未保存")
		}
		c.dir = dir
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := toml.Marshal(diskConfig{
		Proxy:        c.Proxy,
		Online:       c.Online,
		MartinDemURL: c.MartinDemURL,
		DataDir:      c.DataDir,
		FontsDir:     c.FontsDir,
		DefaultMap:   c.DefaultMap,
		FavoritesDir: c.FavoritesDir,
		Export:       c.Export,
		Points:       c.Points,
		UI:           c.UI,
		Cache:        c.Cache,
		Analysis:     c.Analysis,
		Time:         c.Time,
	})
	if err != nil {
		return err
	}
	path := filepath.Join(dir, FileName)
	// 原子写：临时文件 + rename；旧文件有效时先备份为 .bak
	if cur, rerr := os.ReadFile(path); rerr == nil && len(cur) > 0 {
		_ = os.WriteFile(path+".bak", cur, 0o644)
	}
	tmp, err := os.CreateTemp(dir, ".trail_map-*.tmp")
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
	return os.Rename(tmpName, path)
}

// Dir 返回配置文件所在目录（空=未设置）。
func (c *Config) Dir() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.dir
}

// SetDir 设置配置文件目录（启动读取失败退化为默认值时使用，保证可保存）。
func (c *Config) SetDir(dir string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dir = dir
}

// Clone 返回当前配置快照（共享锁，仅用于读取字段）。
func (c *Config) Clone() Config {
	c.mu.Lock()
	defer c.mu.Unlock()
	cp := *c
	cp.mu = c.mu
	cp.dir = c.dir
	return cp
}

// Update 替换配置内容（保留 dir 与锁），由 SaveConfig 绑定调用。
func (c *Config) Update(next *Config) {
	c.mu.Lock()
	defer c.mu.Unlock()
	mu, dir := c.mu, c.dir
	*c = *next
	c.mu, c.dir = mu, dir
	c.normalize()
	c.applyEnv()
}
