package tiles

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestFlipY(t *testing.T) {
	cases := []struct{ z, y, want int }{
		{0, 0, 0},
		{1, 0, 1},
		{1, 1, 0},
		{9, 226, 285},
		{8, 113, 142},
		{18, 262143, 0},
	}
	for _, c := range cases {
		if got := FlipY(c.z, c.y); got != c.want {
			t.Errorf("FlipY(%d,%d) = %d, want %d", c.z, c.y, got, c.want)
		}
	}
}

// dataRoot 是项目根（含 *.mbtiles 的目录）。
func dataRoot() string {
	return filepath.Join("..", "..", "..")
}

func newTestServer(t *testing.T) *Server {
	t.Helper()
	dir := dataRoot()
	if matches, _ := filepath.Glob(filepath.Join(dir, "*.mbtiles")); len(matches) == 0 {
		t.Skip("数据文件不可用")
	}
	s, err := New(dir, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(s.Close)
	return s
}

// firstTile 在 mbtiles 中找一条真实存在的瓦片，返回 XYZ 坐标。
func firstTile(t *testing.T, db *sql.DB, zoom int) (z, x, y int) {
	t.Helper()
	var row int
	err := db.QueryRow(
		"SELECT zoom_level, tile_column, tile_row FROM tiles WHERE zoom_level=? LIMIT 1",
		zoom).Scan(&z, &x, &row)
	if err != nil {
		t.Skipf("zoom %d 无瓦片: %v", zoom, err)
	}
	return z, x, FlipY(z, row)
}

// firstMap 返回发现的第一个矢量底图。
func firstMap(t *testing.T, s *Server) *MapInfo {
	t.Helper()
	maps := s.Maps()
	if len(maps) == 0 {
		t.Skip("未发现矢量底图")
	}
	return maps[0]
}

func TestScanMaps(t *testing.T) {
	maps, err := ScanMaps(dataRoot())
	if err != nil {
		t.Fatal(err)
	}
	if len(maps) == 0 {
		t.Skip("数据目录无 mbtiles")
	}
	for _, m := range maps {
		if m.ID == "" || m.Name == "" {
			t.Errorf("MapInfo 字段为空: %+v", m)
		}
	}
}

func TestScanMapsEmptyDir(t *testing.T) {
	maps, err := ScanMaps(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(maps) != 0 {
		t.Errorf("空目录应返回空列表, 得到 %v", maps)
	}
}

// makeMBTiles 在 dir 下构造一个最小 mbtiles，hasTile 控制 tiles 表是否有数据。
func makeMBTiles(t *testing.T, dir, name, format string, hasTile bool) string {
	t.Helper()
	p := filepath.Join(dir, name+".mbtiles")
	db, err := sql.Open("sqlite", "file:"+p)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	stmts := []string{
		"CREATE TABLE metadata (name TEXT, value TEXT)",
		"CREATE TABLE tiles (zoom_level INTEGER, tile_column INTEGER, tile_row INTEGER, tile_data BLOB)",
		`INSERT INTO metadata VALUES ('format', '` + format + `')`,
		`INSERT INTO metadata VALUES ('name', '` + name + ` test')`,
		`INSERT INTO metadata VALUES ('json', '{"vector_layers":[{"id":"water","fields":{}}]}')`,
	}
	if hasTile {
		stmts = append(stmts, "INSERT INTO tiles VALUES (0,0,0,x'1f8b')")
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func TestLocalMapAttribution(t *testing.T) {
	dir := t.TempDir()
	path := makeMBTiles(t, dir, "attributed", "pbf", true)
	styleAttribution := func(info *MapInfo) string {
		t.Helper()
		var style struct {
			Sources map[string]struct {
				Attribution string `json:"attribution"`
			} `json:"sources"`
		}
		if err := json.Unmarshal(StyleForMap(info, false, "http://example.test"), &style); err != nil {
			t.Fatal(err)
		}
		return style.Sources[srcName].Attribution
	}
	maps, err := ScanMaps(dir)
	if err != nil || len(maps) != 1 {
		t.Fatalf("ScanMaps: %v, %v", maps, err)
	}
	fallback := styleAttribution(maps[0])
	if !strings.Contains(fallback, "OpenStreetMap") || !strings.Contains(fallback, "OpenMapTiles") {
		t.Errorf("缺省矢量地图署名不完整: %q", fallback)
	}

	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO metadata VALUES ('attribution', '<a href="https://example.test">Map data © Example</a>')`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	maps, err = ScanMaps(dir)
	if err != nil || len(maps) != 1 {
		t.Fatalf("ScanMaps with attribution: %v, %v", maps, err)
	}
	if maps[0].Attribution == "" {
		t.Fatal("MapInfo 未读取 metadata.attribution")
	}
	got := styleAttribution(maps[0])
	if !strings.Contains(got, "Map data © Example") || !strings.Contains(got, "OpenMapTiles") {
		t.Errorf("metadata 署名未正确合并: %q", got)
	}
}

// TestServerReload 验证设置中切换「本地 mbtiles 地图目录」后的热重扫：
// 底图索引与 MapsDir 一起切换，非法目录返回错误且不影响现有索引。
func TestServerReload(t *testing.T) {
	d1, d2 := t.TempDir(), t.TempDir()
	makeMBTiles(t, d1, "alpha", "pbf", true)
	makeMBTiles(t, d2, "beta", "pbf", true)

	s, err := New(d1, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	maps := s.Maps()
	if len(maps) != 1 || maps[0].ID != "alpha" {
		t.Fatalf("初始目录应只有 alpha, 得到 %v", maps)
	}

	n, err := s.Reload(d2)
	if err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if n != 1 {
		t.Errorf("Reload 应返回 1 个底图, 得到 %d", n)
	}
	maps = s.Maps()
	if len(maps) != 1 || maps[0].ID != "beta" {
		t.Fatalf("切换目录后应只有 beta, 得到 %v", maps)
	}
	if s.MapsDir != d2 {
		t.Errorf("MapsDir 应切换为 %s, 得到 %s", d2, s.MapsDir)
	}
	// 瓦片代理路由使用新目录的句柄
	rr := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/tiles/beta/0/0/0.pbf", nil)
	s.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Errorf("新目录瓦片应可访问, 得到 %d", rr.Code)
	}

	if _, err := s.Reload(filepath.Join(d1, "nope")); err == nil {
		t.Error("不存在的目录应报错")
	}
	if len(s.Maps()) != 1 || s.Maps()[0].ID != "beta" {
		t.Error("Reload 失败不应破坏现有索引")
	}
}

// TestScanMapsValidation 验证扫描的有效性校验：
// tiles 表为空的矢量 mbtiles 不应进入列表。
func TestScanMapsValidation(t *testing.T) {
	dir := t.TempDir()
	makeMBTiles(t, dir, "good", "pbf", true)
	makeMBTiles(t, dir, "empty", "pbf", false) // 无瓦片数据 → 排除
	makeMBTiles(t, dir, "raster", "png", true) // 非矢量 → 排除
	maps, err := ScanMaps(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(maps) != 1 || maps[0].ID != "good" {
		t.Fatalf("期望仅 [good], 得到 %+v", maps)
	}
}

func TestScanDEM(t *testing.T) {
	if p := ScanDEM(dataRoot()); p == "" {
		t.Skip("未找到 DEM mbtiles")
	}
	if p := ScanDEM(t.TempDir()); p != "" {
		t.Errorf("空目录不应找到 DEM, 得到 %s", p)
	}
}

func gzipClient() *http.Client {
	// 关闭自动解压以校验 Content-Encoding 与原始 gzip 字节
	return &http.Client{Transport: &http.Transport{DisableCompression: true}}
}

func TestVectorTileHandler(t *testing.T) {
	s := newTestServer(t)
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	client := gzipClient()
	m := firstMap(t, s)

	z, x, y := firstTile(t, s.maps[m.ID].db, 9)
	resp, err := client.Get(srv.URL + "/tiles/" + m.ID + "/" + itoa(z) + "/" + itoa(x) + "/" + itoa(y) + ".pbf")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("真实瓦片应返回 200, 得到 %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/x-protobuf" {
		t.Errorf("Content-Type: %s", ct)
	}
	if ce := resp.Header.Get("Content-Encoding"); ce != "gzip" {
		t.Errorf("Content-Encoding: %s", ce)
	}
	buf := make([]byte, 2)
	if n, _ := resp.Body.Read(buf); n != 2 || buf[0] != 0x1f || buf[1] != 0x8b {
		t.Errorf("tile_data 应为 gzip 魔数 1F8B, 得到 %x", buf)
	}

	// 不存在的瓦片 → 404
	resp2, err := http.Get(srv.URL + "/tiles/" + m.ID + "/9/0/0.pbf")
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != 404 {
		t.Errorf("不存在的瓦片应返回 404, 得到 %d", resp2.StatusCode)
	}

	// 不存在的 mbtiles 名 → 404
	resp3, err := http.Get(srv.URL + "/tiles/nope/9/0/0.pbf")
	if err != nil {
		t.Fatal(err)
	}
	resp3.Body.Close()
	if resp3.StatusCode != 404 {
		t.Errorf("未知瓦片集应返回 404, 得到 %d", resp3.StatusCode)
	}
}

func TestDemHandler(t *testing.T) {
	s := newTestServer(t)
	if s.dem == nil {
		t.Skip("本地 DEM 不可用")
	}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	z, x, y := firstTile(t, s.dem, 8)
	resp, err := http.Get(srv.URL + "/dem/" + itoa(z) + "/" + itoa(x) + "/" + itoa(y) + ".png")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("DEM 瓦片应返回 200 image/png, 得到 %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	buf := make([]byte, 4)
	resp.Body.Read(buf)
	if buf[0] != 0x89 || buf[1] != 'P' || buf[2] != 'N' || buf[3] != 'G' {
		t.Errorf("应为 PNG 魔数, 得到 %x", buf)
	}
}

func TestDemMartinFallback204(t *testing.T) {
	s := newTestServer(t)
	// 模拟 Martin: 全部返回 204
	martin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer martin.Close()
	s.MartinDem = martin.URL
	s.dem = nil // 强制走代理

	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/dem/8/205/113.png")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Errorf("Martin 204 必须转换为 404, 得到 %d", resp.StatusCode)
	}
}

func TestDemMartinUnreachable(t *testing.T) {
	s := newTestServer(t)
	s.MartinDem = "http://127.0.0.1:1/nope" // 不可达
	s.dem = nil
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/dem/8/205/113.png")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Errorf("Martin 不可达应返回 404, 得到 %d", resp.StatusCode)
	}
}

func TestFontHandler(t *testing.T) {
	s := newTestServer(t)
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/fonts/Noto%20Sans%20Regular/0-255.pbf")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("字体应返回 200, 得到 %d (FontsDir=%s)", resp.StatusCode, s.FontsDir)
	}

	// 路径穿越必须拒绝
	for _, bad := range []string{
		"/fonts/..%2F..%2Fapp.go/x.pbf",
		"/fonts/..%2Fsecret/0-255.pbf",
		"/fonts/Noto%20Sans%20Regular/..%2F..%2Fapp.go",
	} {
		r, err := http.Get(srv.URL + bad)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		if r.StatusCode != 404 {
			t.Errorf("路径穿越 %s 应返回 404, 得到 %d", bad, r.StatusCode)
		}
	}
}

// TestStyleByID 验证 style 按发现的地图 id 动态生成。
func TestStyleByID(t *testing.T) {
	s := newTestServer(t)
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	for _, m := range s.Maps() {
		resp, err := http.Get(srv.URL + "/styles/" + m.ID + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var style struct {
			Version float64          `json:"version"`
			Sources map[string]any   `json:"sources"`
			Layers  []map[string]any `json:"layers"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&style); err != nil {
			resp.Body.Close()
			t.Fatalf("%s style 不是合法 JSON: %v", m.ID, err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Errorf("/styles/%s.json 应返回 200, 得到 %d", m.ID, resp.StatusCode)
		}
		if style.Version != 8 {
			t.Errorf("%s style version != 8", m.ID)
		}
		// 地形特性：含 contour → 有 contour 层；DEM 可用 → 有 hillshade/dem source
		hasContourLayer := false
		for _, l := range style.Layers {
			if l["source-layer"] == "contour" {
				hasContourLayer = true
			}
		}
		if hasContourLayer != m.hasContour {
			t.Errorf("%s contour 层存在性=%v, 期望 %v", m.ID, hasContourLayer, m.hasContour)
		}
		_, hasDEMSource := style.Sources["dem"]
		wantDEM := m.hasContour && s.HasDEM()
		if hasDEMSource != wantDEM {
			t.Errorf("%s dem source 存在性=%v, 期望 %v（仅 topo 图加 hillshade）", m.ID, hasDEMSource, wantDEM)
		}
		// tiles/glyphs 必须是绝对 URL（MapLibre v5 不接受相对 URL）
		if osm, ok := style.Sources["osm"].(map[string]any); ok {
			if urls, ok := osm["tiles"].([]any); ok && len(urls) > 0 {
				if u, _ := urls[0].(string); !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
					t.Errorf("%s tiles URL 应为绝对地址, 得到 %s", m.ID, u)
				}
			}
		}
	}

	// 未发现的 id → 404
	resp, err := http.Get(srv.URL + "/styles/nonexistent.json")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Errorf("未知 style id 应返回 404, 得到 %d", resp.StatusCode)
	}
}

// TestStyleCoversAllVectorLayers 断言每个地图的 style 覆盖其 mbtiles
// metadata 中声明的全部 vector_layers。
func TestStyleCoversAllVectorLayers(t *testing.T) {
	s := newTestServer(t)
	type meta struct {
		VectorLayers []struct {
			ID string `json:"id"`
		} `json:"vector_layers"`
	}
	for _, m := range s.Maps() {
		h := s.maps[m.ID]
		var raw string
		if err := h.db.QueryRow("SELECT value FROM metadata WHERE name='json'").Scan(&raw); err != nil {
			t.Skipf("%s 无 metadata json: %v", m.ID, err)
		}
		var mm meta
		if err := json.Unmarshal([]byte(raw), &mm); err != nil {
			t.Fatalf("%s metadata json 解析失败: %v", m.ID, err)
		}

		var style struct {
			Layers []struct {
				SourceLayer string `json:"source-layer"`
			} `json:"layers"`
		}
		if err := json.Unmarshal(StyleForMap(m, s.HasDEM(), "http://example.test"), &style); err != nil {
			t.Fatalf("%s style 解析失败: %v", m.ID, err)
		}
		covered := map[string]bool{}
		for _, l := range style.Layers {
			if l.SourceLayer != "" {
				covered[l.SourceLayer] = true
			}
		}
		for _, vl := range mm.VectorLayers {
			if !covered[vl.ID] {
				t.Errorf("%s style 缺少 vector_layer %q 的样式层", m.ID, vl.ID)
			}
		}
	}
}

func itoa(v int) string { return strconv.Itoa(v) }

func TestDemRemoteDisabledWithoutURL(t *testing.T) {
	s := &Server{}
	data, err := s.DemTile(0, 0, 0)
	if err != nil || data != nil {
		t.Errorf("未配置远程 DEM 时应直接返回无瓦片: data=%v err=%v", data, err)
	}
}
