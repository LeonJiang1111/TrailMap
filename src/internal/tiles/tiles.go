// Package tiles serves local mbtiles, glyph PBFs and generated MapLibre styles over HTTP.
package tiles

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"trail_map/internal/config"

	_ "modernc.org/sqlite"
)

// FlipY converts an XYZ tile row to TMS (mbtiles stores TMS).
func FlipY(z, y int) int {
	return (1 << z) - 1 - y
}

// ancestorDirs returns dir itself and its ancestors (up to 8 levels).
func ancestorDirs(dir string) []string {
	var out []string
	for i := 0; i < 8 && dir != "" && dir != "/" && dir != "."; i++ {
		out = append(out, dir)
		dir = filepath.Dir(dir)
	}
	return out
}

func candidateDirs() []string {
	var dirs []string
	if exe, err := os.Executable(); err == nil {
		dirs = append(dirs, ancestorDirs(filepath.Dir(exe))...)
	}
	if wd, err := os.Getwd(); err == nil {
		dirs = append(dirs, ancestorDirs(wd)...)
	}
	return dirs
}

// MapsDir locates the directory holding the *.mbtiles map data files.
// Order: ROUTE_MAP_DATA env, then exe/cwd ancestors containing any .mbtiles.
// Falls back to cwd when nothing matches.
func MapsDir() string {
	if d := os.Getenv("ROUTE_MAP_DATA"); d != "" {
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			return d
		}
	}
	for _, d := range candidateDirs() {
		if matches, _ := filepath.Glob(filepath.Join(d, "*.mbtiles")); len(matches) > 0 {
			return d
		}
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "."
}

// FontsDir locates the glyph directory (src/fonts in the repo layout).
// Order: ROUTE_MAP_FONTS env, then exe/cwd ancestors containing a fonts/ dir.
func FontsDir() string {
	if d := os.Getenv("ROUTE_MAP_FONTS"); d != "" {
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			return d
		}
	}
	for _, d := range candidateDirs() {
		if st, err := os.Stat(filepath.Join(d, "fonts")); err == nil && st.IsDir() {
			return filepath.Join(d, "fonts")
		}
	}
	return "fonts"
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// MapInfo describes one vector basemap discovered in the data directory.
type MapInfo struct {
	ID          string `json:"id"` // 文件名去扩展名
	Name        string `json:"name"`
	Description string `json:"description"`
	Attribution string `json:"attribution"`

	path       string
	hasContour bool
}

type mbtilesMeta struct {
	format      string
	typ         string
	encoding    string
	name        string
	descr       string
	attribution string
	vectorLays  []string
}

// readMeta opens an mbtiles read-only and extracts its metadata.
func readMeta(path string) (*mbtilesMeta, error) {
	db, err := openMBTiles(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	m := &mbtilesMeta{}
	rows, err := db.Query("SELECT name, value FROM metadata")
	if err != nil {
		return nil, err
	}
	var jsonRaw string
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			continue
		}
		switch k {
		case "format":
			m.format = v
		case "type":
			m.typ = v
		case "encoding":
			m.encoding = v
		case "name":
			m.name = v
		case "description":
			m.descr = v
		case "attribution":
			m.attribution = v
		case "json":
			jsonRaw = v
		}
	}
	rows.Close()
	if jsonRaw != "" {
		var j struct {
			VectorLayers []struct {
				ID string `json:"id"`
			} `json:"vector_layers"`
			Encoding string `json:"encoding"`
		}
		if json.Unmarshal([]byte(jsonRaw), &j) == nil {
			for _, vl := range j.VectorLayers {
				m.vectorLays = append(m.vectorLays, vl.ID)
			}
			if m.encoding == "" {
				m.encoding = j.Encoding
			}
		}
	}
	return m, nil
}

// ScanMaps lists vector basemaps (format=pbf with vector_layers) in dir.
// 每个候选必须通过可加载验证：能打开、metadata 可读、含 vector_layers、
// 且 tiles 表实际有数据。
func ScanMaps(dir string) ([]*MapInfo, error) {
	matches, err := filepath.Glob(filepath.Join(dir, "*.mbtiles"))
	if err != nil {
		return nil, err
	}
	var out []*MapInfo
	for _, p := range matches {
		if !validateVectorMBTiles(p) {
			continue
		}
		m, _ := readMeta(p)
		info := &MapInfo{
			ID:   strings.TrimSuffix(filepath.Base(p), ".mbtiles"),
			Name: m.name,
			path: p,
		}
		if info.Name == "" {
			info.Name = info.ID
		}
		info.Description = m.descr
		info.Attribution = strings.TrimSpace(m.attribution)
		for _, l := range m.vectorLays {
			if l == "contour" {
				info.hasContour = true
				break
			}
		}
		out = append(out, info)
	}
	return out, nil
}

// validateVectorMBTiles 验证候选 mbtiles 是可加载的矢量底图。
func validateVectorMBTiles(path string) bool {
	m, err := readMeta(path)
	if err != nil || m.format != "pbf" || len(m.vectorLays) == 0 {
		return false
	}
	db, err := openMBTiles(path)
	if err != nil {
		return false
	}
	defer db.Close()
	var one int
	if err := db.QueryRow("SELECT 1 FROM tiles LIMIT 1").Scan(&one); err != nil {
		return false
	}
	return true
}

// ScanDEM returns the first terrain-rgb mbtiles (format=png and
// encoding=mapbox or type=overlay) in dir, or "" when none.
func ScanDEM(dir string) string {
	matches, err := filepath.Glob(filepath.Join(dir, "*.mbtiles"))
	if err != nil {
		return ""
	}
	for _, p := range matches {
		m, err := readMeta(p)
		if err != nil || m.format != "png" {
			continue
		}
		if m.encoding == "mapbox" || m.typ == "overlay" {
			return p
		}
	}
	return ""
}

// Server serves tiles, fonts and styles discovered in a data directory.
type Server struct {
	MapsDir    string
	FontsDir   string
	MartinDem  string // base URL of Martin DEM endpoint
	Cfg        *config.Config
	mu         sync.RWMutex // 保护 maps/dem/MapsDir（设置中切换地图目录时热重扫）
	maps       map[string]*mapHandle
	dem        *sql.DB
	httpClient *http.Client
	cache      *tileCache
	tjMu       sync.Mutex
	tjCache    map[string]string
}

type mapHandle struct {
	info *MapInfo
	db   *sql.DB
}

// New scans dir for basemaps/DEM and opens them read-only.
func New(dir string, cfg *config.Config) (*Server, error) {
	if cfg == nil {
		cfg = config.Default()
	}
	martin := strings.TrimSpace(cfg.MartinDemURL)
	s := &Server{
		MapsDir:   dir,
		FontsDir:  FontsDir(),
		MartinDem: martin,
		Cfg:       cfg,
		maps:      map[string]*mapHandle{},
		cache:     newTileCache(cfg.Cache.OnlineTilesMB),
		httpClient: &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{
			DialContext: (&net.Dialer{Timeout: 2 * time.Second}).DialContext,
		}},
	}
	infos, err := ScanMaps(dir)
	if err != nil {
		return nil, err
	}
	for _, info := range infos {
		db, err := openMBTiles(info.path)
		if err != nil {
			continue
		}
		s.maps[info.ID] = &mapHandle{info: info, db: db}
	}
	if demPath := ScanDEM(dir); demPath != "" {
		if db, err := openMBTiles(demPath); err == nil {
			s.dem = db
		}
	}
	return s, nil
}

// Reload 重新扫描 dir 下的 *.mbtiles 并整体替换现有索引与 DEM，用于设置中
// 修改「本地 mbtiles 地图目录」后热生效（无需重启）。dir 为空时回退自动探测。
// 返回重新加载的矢量底图数量。
func (s *Server) Reload(dir string) (int, error) {
	if strings.TrimSpace(dir) == "" {
		dir = MapsDir()
	}
	st, err := os.Stat(dir)
	if err != nil {
		return 0, fmt.Errorf("地图目录不可用: %w", err)
	}
	if !st.IsDir() {
		return 0, fmt.Errorf("地图目录不是文件夹: %s", dir)
	}
	infos, err := ScanMaps(dir)
	if err != nil {
		return 0, err
	}
	handles := make(map[string]*mapHandle, len(infos))
	for _, info := range infos {
		db, err := openMBTiles(info.path)
		if err != nil {
			continue
		}
		handles[info.ID] = &mapHandle{info: info, db: db}
	}
	var dem *sql.DB
	if demPath := ScanDEM(dir); demPath != "" {
		if db, err := openMBTiles(demPath); err == nil {
			dem = db
		}
	}
	s.mu.Lock()
	oldMaps, oldDEM := s.maps, s.dem
	s.maps, s.dem, s.MapsDir = handles, dem, dir
	s.mu.Unlock()
	for _, h := range oldMaps {
		h.db.Close()
	}
	if oldDEM != nil {
		oldDEM.Close()
	}
	return len(handles), nil
}

func openMBTiles(path string) (*sql.DB, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	dsn := fmt.Sprintf("file:%s?mode=ro&_query_only=true", filepath.ToSlash(path))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// Close releases all database handles.
func (s *Server) Close() {
	s.mu.Lock()
	maps, dem := s.maps, s.dem
	s.maps, s.dem = map[string]*mapHandle{}, nil
	s.mu.Unlock()
	for _, h := range maps {
		h.db.Close()
	}
	if dem != nil {
		dem.Close()
	}
}

// HasDEM reports whether a local DEM mbtiles was opened.
func (s *Server) HasDEM() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.dem != nil
}

// Maps returns the discovered vector basemaps, sorted by ID.
func (s *Server) Maps() []*MapInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*MapInfo, 0, len(s.maps))
	for _, h := range s.maps {
		out = append(out, h.info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *Server) queryTile(db *sql.DB, z, x, y int) ([]byte, error) {
	var data []byte
	err := db.QueryRow(
		"SELECT tile_data FROM tiles WHERE zoom_level=? AND tile_column=? AND tile_row=?",
		z, x, FlipY(z, y)).Scan(&data)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return data, err
}

// Handler returns the HTTP handler for /tiles, /dem, /fonts and /styles routes.
// 加 CORS 头：生产版 webview 为 wails:// scheme，瓦片服务走 127.0.0.1
// HTTP 时属跨源请求。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /tiles/{name}/{z}/{x}/{y}", s.handleVectorTile)
	mux.HandleFunc("GET /dem/{z}/{x}/{y}", s.handleDemTile)
	mux.HandleFunc("GET /fonts/{rest...}", s.handleFont)
	mux.HandleFunc("GET /styles/{name}", s.handleStyle)
	mux.HandleFunc("GET /online/{source}/{z}/{x}/{y}", s.handleOnlineTile)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		mux.ServeHTTP(w, r)
	})
}

func parseZXY(r *http.Request) (z, x, y int, ok bool) {
	yStr := strings.TrimSuffix(r.PathValue("y"), ".pbf")
	yStr = strings.TrimSuffix(yStr, ".png")
	_, err1 := fmt.Sscanf(r.PathValue("z"), "%d", &z)
	_, err2 := fmt.Sscanf(r.PathValue("x"), "%d", &x)
	_, err3 := fmt.Sscanf(yStr, "%d", &y)
	ok = err1 == nil && err2 == nil && err3 == nil && z >= 0 && z <= 24
	return
}

func (s *Server) handleVectorTile(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	h, ok := s.maps[r.PathValue("name")]
	s.mu.RUnlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	z, x, y, ok := parseZXY(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	data, err := s.queryTile(h.db, z, x, y)
	if err != nil || data == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/x-protobuf")
	w.Header().Set("Content-Encoding", "gzip")
	w.Header().Set("Cache-Control", "max-age=86400")
	w.Write(data)
}

// DemTile 取 DEM 瓦片（本地优先，缺失时仅在已配置地址后回退 Martin）；无瓦片返回 nil, nil。
func (s *Server) DemTile(z, x, y int) ([]byte, error) {
	s.mu.RLock()
	dem := s.dem
	s.mu.RUnlock()
	if dem != nil {
		if data, err := s.queryTile(dem, z, x, y); err == nil && data != nil {
			return data, nil
		}
	}
	base := strings.TrimRight(strings.TrimSpace(s.MartinDem), "/")
	if base == "" {
		return nil, nil
	}
	req, err := http.NewRequest("GET", fmt.Sprintf("%s/%d/%d/%d", base, z, x, y), nil)
	if err != nil {
		return nil, nil
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength == 0 {
		return nil, nil
	}
	return io.ReadAll(resp.Body)
}

func (s *Server) handleDemTile(w http.ResponseWriter, r *http.Request) {
	z, x, y, ok := parseZXY(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	s.mu.RLock()
	dem := s.dem
	s.mu.RUnlock()
	if dem != nil {
		if data, err := s.queryTile(dem, z, x, y); err == nil && data != nil {
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Cache-Control", "max-age=86400")
			w.Write(data)
			return
		}
	}
	data, err := s.DemTile(z, x, y)
	if err != nil || data == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "max-age=3600")
	w.Write(data)
}

func (s *Server) handleFont(w http.ResponseWriter, r *http.Request) {
	rest, err := url.PathUnescape(r.PathValue("rest"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	// Path traversal guard: only allow "<fontstack>/<range>.pbf" shapes.
	parts := strings.Split(rest, "/")
	if len(parts) != 2 || parts[0] == "" || parts[0] == "." || parts[0] == ".." ||
		strings.Contains(parts[0], `\`) || strings.Contains(parts[1], `\`) ||
		strings.Contains(parts[1], "..") || !strings.HasSuffix(parts[1], ".pbf") {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(s.FontsDir, parts[0], parts[1])
	root, err := filepath.Abs(s.FontsDir)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	abs, err := filepath.Abs(path)
	if err != nil || !strings.HasPrefix(abs, root+string(filepath.Separator)) {
		http.NotFound(w, r)
		return
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/x-protobuf")
	w.Header().Set("Cache-Control", "max-age=86400")
	w.Write(data)
}

func (s *Server) handleStyle(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !strings.HasSuffix(name, ".json") {
		http.NotFound(w, r)
		return
	}
	id := strings.TrimSuffix(name, ".json")
	// 在线源样式
	if strings.HasPrefix(id, "online:") {
		src := OnlineSourceByID(id)
		if src == nil || !srcEnabled(s.Cfg, src) {
			http.NotFound(w, r)
			return
		}
		baseURL := "http://" + r.Host
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(OnlineStyle(src, baseURL))
		return
	}
	s.mu.RLock()
	h, ok := s.maps[id]
	s.mu.RUnlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	// 以请求来源推导 base URL：经 tileBase(127.0.0.1:port) 访问时 style 内的
	// tiles/glyphs URL 即为绝对 http 地址，MapLibre 可直接加载。
	baseURL := "http://" + r.Host
	style := StyleForMap(h.info, s.HasDEM(), baseURL)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(style)
}
