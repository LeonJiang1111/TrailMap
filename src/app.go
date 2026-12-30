package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"trail_map/internal/config"
	"trail_map/internal/elev"
	"trail_map/internal/session"
	"trail_map/internal/tiles"
	"trail_map/internal/track"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/xuri/excelize/v2"
)

// App exposes track-loading methods to the frontend.
type App struct {
	dataDir  string
	tileSrv  *tiles.Server
	tileBase string // 本地瓦片服务 base URL，如 http://127.0.0.1:54321
	cfg      *config.Config
	sess     *session.Store // 会话态（上次底图/视图/窗口尺寸），不写配置文件

	exportMu sync.Mutex
	exports  map[string]*exportSession

	elevMu sync.Mutex
	elev   *elev.Sampler
}

func NewApp(dataDir string, tileSrv *tiles.Server, tileBase string, cfg ...*config.Config) *App {
	c := config.Default()
	if len(cfg) > 0 && cfg[0] != nil {
		c = cfg[0]
	}
	track.AppVersion = Version // 导出文件来源标注
	return &App{dataDir: dataDir, tileSrv: tileSrv, tileBase: tileBase,
		exports: map[string]*exportSession{}, cfg: c, sess: session.NewMemory()}
}

// setSession 注入会话态存储（main 传入落盘实现；测试默认内存实现）。
// 不导出：避免被 Wails 绑定暴露给前端。
func (a *App) setSession(s *session.Store) {
	if s != nil {
		a.sess = s
	}
}

// SaveWindowState 退出时记忆窗口尺寸（v3 由窗口 WindowClosing 事件调用）。
func (a *App) SaveWindowState(w, h int) {
	if w < 800 || h < 600 { // 异常尺寸不覆盖上次有效的窗口大小
		w, h = 1280, 800
	}
	if err := a.sess.Update(func(st *session.State) {
		st.View.Width, st.View.Height = w, h
	}); err != nil {
		log.Printf("保存窗口状态失败: %v", err)
	}
}

func func2clone(cfg *config.Config, fn func(*config.Config)) *config.Config {
	c := cfg.Clone()
	fn(&c)
	return &c
}

// SaveView 前端防抖上报地图视图，写入会话态（不触发配置文件重写）。
func (a *App) SaveView(lng, lat, zoom float64) error {
	return a.sess.Update(func(st *session.State) {
		st.View.CenterLng, st.View.CenterLat, st.View.Zoom = lng, lat, zoom
	})
}

// SetLastMap 记录当前选中底图（切换时调用）：写入会话态；
// default_map 保留在内存里供设置弹窗显示当前选择，随下次 SaveConfig 落盘。
func (a *App) SetLastMap(id string) error {
	a.cfg.Update(func2clone(a.cfg, func(c *config.Config) {
		c.DefaultMap = id // 兼容旧字段语义
	}))
	return a.sess.Update(func(st *session.State) {
		st.LastMap = id
	})
}

// SaveConfig 保存设置弹窗的字段（JSON 同 config.Config 结构），写回 TOML 并热更新。
func (a *App) SaveConfig(fieldsJSON string) (string, error) {
	var next config.Config
	if err := json.Unmarshal([]byte(fieldsJSON), &next); err != nil {
		return "", fmt.Errorf("配置解析失败: %w", err)
	}
	// 会话态（last_map/window）由 session 管理，不随设置写入
	cur := a.cfg.Clone()
	next.Window = config.WindowConf{}
	next.LastMap = ""
	// 本地 mbtiles 地图目录：先校验目录可用，保存后热重扫（无需重启）
	mapDirChanged := next.DataDir != cur.DataDir
	if mapDirChanged && strings.TrimSpace(next.DataDir) != "" {
		st, err := os.Stat(next.DataDir)
		if err != nil || !st.IsDir() {
			return "", fmt.Errorf("地图目录不可用: %s", next.DataDir)
		}
	}
	a.cfg.Update(&next)
	if err := a.cfg.Save(); err != nil {
		return "", err
	}
	if a.tileSrv != nil {
		a.tileSrv.MartinDem = a.cfg.Clone().MartinDemURL
		a.tileSrv.RefreshOnlineConfig()
		if mapDirChanged {
			n, err := a.tileSrv.Reload(a.cfg.Clone().DataDir)
			if err != nil {
				return "", fmt.Errorf("重新扫描地图目录失败: %w", err)
			}
			a.dataDir = a.tileSrv.MapsDir
			a.elevMu.Lock()
			a.elev = nil // 目录切换后 DEM 来源已变，丢弃采样器缓存
			a.elevMu.Unlock()
			log.Printf("地图目录已切换为 %s（本地底图 %d 个）", a.tileSrv.MapsDir, n)
		}
	}
	return "ok", nil
}

// PickMapDir 绑定：选择本地 mbtiles 地图目录（.mbtiles 文件所在文件夹）；取消返回 ""。
func (a *App) PickMapDir() (string, error) {
	return openDir("选择本地 mbtiles 地图目录")
}

func (a *App) elevSampler() *elev.Sampler {
	a.elevMu.Lock()
	defer a.elevMu.Unlock()
	if a.elev == nil {
		a.elev = elev.NewSampler(a.tileSrv.DemTile)
	}
	return a.elev
}

var trackDialogFilters = []application.FileFilter{
	{DisplayName: "轨迹文件 (*.kml, *.gpx, *.kmz)", Pattern: "*.kml;*.gpx;*.kmz"},
	{DisplayName: "KML (*.kml)", Pattern: "*.kml"},
	{DisplayName: "GPX (*.gpx)", Pattern: "*.gpx"},
	{DisplayName: "KMZ (*.kmz)", Pattern: "*.kmz"},
}

// OpenTrackFile shows a file dialog, parses the chosen KML/GPX and returns
// {"name": ..., "geojson": ...} as a JSON string. Empty string when cancelled.
func (a *App) OpenTrackFile() (string, error) {
	path, err := openFile("打开轨迹文件", trackDialogFilters)
	if err != nil || path == "" {
		return "", err
	}
	return a.loadFile(path)
}

// OpenTrackFiles 多选对话框，返回 JSON 数组 [{"name":..., "geojson":...}]。
// 解析失败的文件以 {"name":..., "error":...} 形式保留在结果中。
func (a *App) OpenTrackFiles() (string, error) {
	paths, err := openFiles("打开轨迹文件（可多选）", trackDialogFilters)
	if err != nil || len(paths) == 0 {
		return "[]", err
	}
	out, err := json.Marshal(a.loadTrackItems(paths))
	if err != nil {
		return "[]", err
	}
	return string(out), nil
}

// LoadTracksFromDir 绑定已移除（v1.12.0）：启动不再自动扫描数据目录加载轨迹，
// 由会话缓存全量恢复（LoadSession）取代。

// LoadTrackPaths 按路径列表批量加载（侧栏拖拽）。仅接受普通文件的 .kml/.gpx/.kmz
// （扩展名大小写兼容）；目录/不支持类型以 {"name","error"} 项返回，不递归；
// 混合拖放时有效文件照常加载。
func (a *App) LoadTrackPaths(pathsJSON string) (string, error) {
	var paths []string
	if err := json.Unmarshal([]byte(pathsJSON), &paths); err != nil {
		return "", fmt.Errorf("路径列表解析失败: %w", err)
	}
	items := make([]map[string]any, 0, len(paths))
	for _, p := range paths {
		items = append(items, a.loadTrackPathItem(p))
	}
	out, err := json.Marshal(items)
	if err != nil {
		return "[]", err
	}
	return string(out), nil
}

// loadTrackPathItem 单路径加载（含目录/扩展名校验），供 LoadTrackPaths 与单测。
func (a *App) loadTrackPathItem(p string) map[string]any {
	name := filepath.Base(p)
	info, err := os.Stat(p)
	if err != nil {
		return map[string]any{"name": name, "error": "读取失败: " + err.Error()}
	}
	if info.IsDir() {
		return map[string]any{"name": name, "error": "不支持目录（请拖入 .kml/.gpx/.kmz 文件，不递归）"}
	}
	ext := strings.ToLower(filepath.Ext(p))
	if ext != ".kml" && ext != ".gpx" && ext != ".kmz" {
		return map[string]any{"name": name, "error": fmt.Sprintf("不支持的文件类型 %q（仅 .kml/.gpx/.kmz）", filepath.Ext(p))}
	}
	return a.loadTrackItem(p)
}

// loadTrackItem 单文件加载（与打开对话框/目录扫描共用同一口径）。
func (a *App) loadTrackItem(p string) map[string]any {
	raw, err := a.loadFile(p)
	if err != nil {
		return map[string]any{"name": filepath.Base(p), "error": err.Error()}
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(raw), &obj); err != nil {
		return map[string]any{"name": filepath.Base(p), "error": err.Error()}
	}
	return obj
}

// loadTrackItems 批量加载（OpenTrackFiles 用）。
func (a *App) loadTrackItems(paths []string) []map[string]any {
	items := make([]map[string]any, 0, len(paths))
	for _, p := range paths {
		items = append(items, a.loadTrackItem(p))
	}
	return items
}

func (a *App) loadFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var fc *track.FeatureCollection
	photoFails := 0
	if strings.HasSuffix(strings.ToLower(path), ".kmz") {
		// KMZ：解压 → KML 解析 → 引用的照片释放到缓存目录并改写为绝对路径
		var photos map[string][]byte
		fc, photos, err = track.ParseKMZ(data)
		if err != nil {
			return "", err
		}
		materializeKMZPhotos(fc, photos)
	} else {
		fc, err = track.Parse(data, filepath.Base(path))
		if err != nil {
			return "", err
		}
		// 普通 .kml 的相对路径照片引用：相对 kml 所在目录解析
		resolveRelativePhotos(fc, filepath.Dir(path))
		// 两步路等远程 URL 照片：下载到缓存目录（失败静默降级，返回失败数）
		photoFails = a.downloadRemotePhotos(fc)
	}
	geo, err := fc.ToJSON()
	if err != nil {
		return "", err
	}
	out, err := json.Marshal(map[string]any{
		"name":               filepath.Base(path),
		"geojson":            json.RawMessage(geo),
		"sourcePath":         canonicalPath(path), // 原始来源绝对路径（分组/收藏/图钉/去重身份用）
		"photoDownloadFails": photoFails,
	})
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// ListMaps 返回本地矢量底图 + 启用的在线源（JSON 数组字符串）。
func (a *App) ListMaps() (string, error) {
	type item struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Description string `json:"description"`
		Group       string `json:"group"` // local / online
	}
	maps := []item{}
	if a.tileSrv != nil {
		for _, m := range a.tileSrv.Maps() {
			maps = append(maps, item{ID: m.ID, Name: m.Name, Description: m.Description, Group: "local"})
		}
		c := a.cfg.Clone()
		for _, src := range tiles.OnlineSources() {
			enabled := map[string]bool{
				"online:osm":         c.Online.OSM.Enabled,
				"online:opentopomap": c.Online.OpenTopoMap.Enabled,
				"online:esri":        c.Online.EsriImagery.Enabled,
				"online:openfreemap": c.Online.OpenFreeMap.Enabled,
			}[src.ID]
			if enabled {
				maps = append(maps, item{ID: src.ID, Name: src.Name,
					Description: src.Attribution, Group: "online"})
			}
		}
	}
	out, err := json.Marshal(maps)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// exportGeoJSON 把 GeoJSON 序列化为 KML/GPX 并保存。
// name 含路径分隔符时直接写盘（自动化用），否则弹 SaveFileDialog（标题 title）。
func (a *App) exportGeoJSON(name, geojson, format, title string) (string, error) {
	var fc track.FeatureCollection
	if err := json.Unmarshal([]byte(geojson), &fc); err != nil {
		return "", fmt.Errorf("GeoJSON 解析失败: %w", err)
	}
	data, err := track.Write(&fc, format)
	if err != nil {
		return "", err
	}
	ext := "." + strings.ToLower(format)
	base := name
	if strings.HasSuffix(strings.ToLower(base), ".kml") || strings.HasSuffix(strings.ToLower(base), ".gpx") {
		base = base[:len(base)-4]
	}
	// 默认文件名剔除路径分隔与冒号（子线名含「文件名:轨迹名」冒号，Windows 非法）
	base = strings.NewReplacer(":", "_", "/", "_", "\\", "_").Replace(base)
	defName := base + ext
	if strings.ContainsRune(name, '/') { // 自动化：name 即完整输出路径
		if err := os.WriteFile(name, data, 0644); err != nil {
			return "", err
		}
		return name, nil
	}
	path, err := saveFile(title, defName,
		[]application.FileFilter{{DisplayName: strings.ToUpper(format) + " (*" + ext + ")", Pattern: "*" + ext}})
	if err != nil || path == "" {
		return "", err
	}
	if !strings.HasSuffix(strings.ToLower(path), ext) {
		path += ext
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		return "", err
	}
	return path, nil
}

// ExportTrack 把条目 GeoJSON 序列化为 KML/GPX 并保存。
// name 含路径分隔符时直接写盘（自动化用），否则弹 SaveFileDialog。
func (a *App) ExportTrack(name string, geojson string, format string) (string, error) {
	return a.exportGeoJSON(name, geojson, format, "导出轨迹")
}

// ExportPoints 把点位 GeoJSON（仅 Point/MultiPoint）序列化为 KML/GPX 并保存。
// name 含路径分隔符时直接写盘（自动化用），否则弹 SaveFileDialog。
func (a *App) ExportPoints(name string, geojson string, format string) (string, error) {
	return a.exportGeoJSON(name, geojson, format, "导出点位")
}

// ExportAnalysis 把轨迹分析表写为 xlsx 并保存。
// name 含路径分隔符时直接写盘（自动化用），否则弹 SaveFileDialog。
// saveExcelDialog 共用的 Excel 落盘：name 含 "/" 时直接写盘（测试用），否则弹保存对话框。
func saveExcelDialog(name, title, suffix string, f *excelize.File) (string, error) {
	if strings.ContainsRune(name, '/') {
		if err := f.SaveAs(name); err != nil {
			return "", err
		}
		return name, nil
	}
	path, err := saveFile(title, name+suffix,
		[]application.FileFilter{{DisplayName: "Excel (*.xlsx)", Pattern: "*.xlsx"}})
	if err != nil || path == "" {
		return "", err
	}
	if !strings.HasSuffix(strings.ToLower(path), ".xlsx") {
		path += ".xlsx"
	}
	if err := f.SaveAs(path); err != nil {
		return "", err
	}
	return path, nil
}

func (a *App) ExportAnalysis(name string, rowsJSON string) (string, error) {
	var rows []AnalysisRow
	if err := json.Unmarshal([]byte(rowsJSON), &rows); err != nil {
		return "", fmt.Errorf("分析数据解析失败: %w", err)
	}
	f := excelize.NewFile()
	defer f.Close()
	if err := BuildAnalysisSheet(f, rows); err != nil {
		return "", err
	}
	return saveExcelDialog(name, "导出轨迹分析", "-轨迹分析.xlsx", f)
}

// AnalysisDisclaimer 返回分析表数据来源说明文本（前端「复制数据」追加用，
// 与 Excel 说明行同文案，统一由 Go 端生成避免两处漂移）。
func (a *App) AnalysisDisclaimer() string {
	return analysisDisclaimer()
}

// SampleElevations 批量采样 DEM 高程。输入 [[lon,lat],...]，
// 返回 {"elev": [number|null,...], "missed": N}。
func (a *App) SampleElevations(coordsJSON string) (string, error) {
	var coords [][2]float64
	if err := json.Unmarshal([]byte(coordsJSON), &coords); err != nil {
		return "", fmt.Errorf("坐标解析失败: %w", err)
	}
	if a.tileSrv == nil {
		return "", fmt.Errorf("瓦片服务不可用")
	}
	sampler := a.elevSampler()
	elevs := make([]*float64, len(coords))
	missed := 0
	for i, c := range coords {
		h, ok, err := sampler.Sample(c[0], c[1])
		if err != nil || !ok {
			missed++
			continue
		}
		elevs[i] = &h
	}
	out, err := json.Marshal(map[string]any{"elev": elevs, "missed": missed})
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// ElevProfile 对轨迹线做重采样 + DEM 高程 + 滞回滤波分析。
// 输入 {"lines": [[[lon,lat(,ele)],...], ...]}（多段），返回合并的剖面。
func (a *App) ElevProfile(linesJSON string) (string, error) {
	var req struct {
		Lines    [][][]float64 `json:"lines"`
		UseDem   bool          `json:"useDem"`   // true=DEM 采样替换，false=轨迹原始高程
		Filtered bool          `json:"filtered"` // true=重采样+滞回滤波，false=原始点简单累加
	}
	if err := json.Unmarshal([]byte(linesJSON), &req); err != nil {
		return "", fmt.Errorf("轨迹解析失败: %w", err)
	}
	ac := a.cfg.Clone().Analysis
	cfg := elev.AnalysisCfg{
		ResampleM: ac.ResampleM, Interp: ac.Interp,
		MinClimbM: ac.MinClimbM, MinDescentM: ac.MinDescentM, HysteresisM: ac.HysteresisM,
	}
	// 多段合并：距离累计衔接
	merged := &elev.Profile{}
	var allInvalid = true
	for _, line := range req.Lines {
		if len(line) < 2 {
			continue
		}
		p := elev.BuildProfileEx(line, a.elevSampler(), cfg, req.UseDem, req.Filtered)
		if !p.AllInvalid {
			allInvalid = false
		}
		offset := 0.0
		if n := len(merged.Distances); n > 0 {
			offset = merged.Distances[n-1]
			// 跳过各段重复的首点距离 0
			if len(p.Distances) > 0 {
				p.Distances = p.Distances[1:]
				p.Eles = p.Eles[1:]
				p.CumAscent = p.CumAscent[1:]
				p.CumDescent = p.CumDescent[1:]
			}
		}
		baseA, baseD := float64(0), float64(0)
		if n := len(merged.CumAscent); n > 0 {
			baseA, baseD = merged.CumAscent[n-1], merged.CumDescent[n-1]
		}
		for i := range p.Distances {
			merged.Distances = append(merged.Distances, p.Distances[i]+offset)
			merged.Eles = append(merged.Eles, p.Eles[i])
			merged.CumAscent = append(merged.CumAscent, p.CumAscent[i]+baseA)
			merged.CumDescent = append(merged.CumDescent, p.CumDescent[i]+baseD)
		}
	}
	merged.AllInvalid = allInvalid
	out, err := json.Marshal(merged)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// SaveFavExpanded 保存收藏目录树的展开状态（前端每次展开/折叠即上报，退出后仍保留）。
// relJSON 是目录相对路径数组的 JSON 串；空数组表示全部折叠。
func (a *App) SaveFavExpanded(relJSON string) error {
	var rels []string
	if err := json.Unmarshal([]byte(relJSON), &rels); err != nil {
		return fmt.Errorf("收藏展开状态解析失败: %w", err)
	}
	// 去重并丢弃空串，避免脏数据堆积
	seen := make(map[string]bool, len(rels))
	out := make([]string, 0, len(rels))
	for _, r := range rels {
		if r == "" || seen[r] {
			continue
		}
		seen[r] = true
		out = append(out, r)
	}
	return a.sess.Update(func(st *session.State) {
		st.FavExpanded = out
	})
}

// GetConfig returns diagnostic info for the status bar.
func (a *App) GetConfig() (string, error) {
	c := a.cfg.Clone()
	martin := strings.TrimSpace(os.Getenv("ROUTE_MAP_MARTIN_DEM"))
	if martin == "" {
		martin = strings.TrimSpace(c.MartinDemURL)
	}
	st := a.sess.Snapshot()
	// 保持前端既有字段：window/lastMap 从会话态注入
	c.LastMap = st.LastMap
	c.Window = config.WindowConf{
		Width: st.View.Width, Height: st.View.Height,
		CenterLng: st.View.CenterLng, CenterLat: st.View.CenterLat, Zoom: st.View.Zoom,
	}
	out, err := json.Marshal(map[string]any{
		"martinDem": martin,
		"hasDEM":    a.tileSrv != nil && a.tileSrv.HasDEM(),
		"dataDir":   a.dataDir,
		"version":   Version,
		"tileBase":  a.tileBase,
		"defaults": map[string]any{
			"map":         c.DefaultMap,
			"exportZoom":  c.Export.DefaultZoom,
			"exportPadKm": c.Export.PadKm,
			"pointLabels": c.UI.PointLabels,
			"view": map[string]any{
				"lng": c.Window.CenterLng, "lat": c.Window.CenterLat, "zoom": c.Window.Zoom,
			},
			// 收藏目录树展开状态（会话态），前端启动时据此还原；未记录的目录默认折叠
			"favExpanded": append([]string{}, st.FavExpanded...),
		},
		"config":      c,
		"configPath":  filepath.Join(c.Dir(), config.FileName),
		"sessionPath": a.sess.Path(),
		"firstRun":    a.cfg.Created,
		"lastMap":     c.LastMap,
	})
	if err != nil {
		return "", fmt.Errorf("marshal config: %w", err)
	}
	return string(out), nil
}
