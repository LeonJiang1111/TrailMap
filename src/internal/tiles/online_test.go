package tiles

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"trail_map/internal/config"
)

// mockUpstream 把源的 URL 模板指到本地测试服务器。
func mockUpstream(t *testing.T, status int, body []byte, ct string) (*httptest.Server, *int) {
	t.Helper()
	hits := new(int)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*hits++
		if r.Header.Get("User-Agent") == "" {
			t.Error("缺少 User-Agent")
		}
		if status != 200 {
			w.WriteHeader(status)
			return
		}
		w.Header().Set("Content-Type", ct)
		w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv, hits
}

func TestOnlineTileProxy(t *testing.T) {
	upstream, hits := mockUpstream(t, 200, []byte("PNGDATA"), "image/png")
	s, err := New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	// 把 osm 源临时指到 mock（测试内改包级变量后恢复）
	orig := onlineSources[0].URLTemplate
	onlineSources[0].URLTemplate = upstream.URL + "/{z}/{x}/{y}.png"
	t.Cleanup(func() { onlineSources[0].URLTemplate = orig })

	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/online/osm/3/4/2.png")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("期望 200 image/png, 得到 %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	buf := make([]byte, 7)
	resp.Body.Read(buf)
	if string(buf) != "PNGDATA" {
		t.Errorf("内容不符: %s", buf)
	}
	if *hits != 1 {
		t.Errorf("上游应被请求 1 次, 得到 %d", *hits)
	}

	// 缓存命中：再请求不再打上游
	resp2, _ := http.Get(srv.URL + "/online/osm/3/4/2.png")
	resp2.Body.Close()
	if resp2.StatusCode != 200 || *hits != 1 {
		t.Errorf("缓存未命中: status=%d hits=%d", resp2.StatusCode, *hits)
	}

	// 未知源 404
	r3, _ := http.Get(srv.URL + "/online/nope/1/1/1.png")
	r3.Body.Close()
	if r3.StatusCode != 404 {
		t.Errorf("未知源应 404, 得到 %d", r3.StatusCode)
	}
}

func TestOnlineTileUpstreamFail(t *testing.T) {
	upstream, _ := mockUpstream(t, 500, nil, "")
	s, _ := New(t.TempDir(), nil)
	defer s.Close()
	orig := onlineSources[1].URLTemplate
	onlineSources[1].URLTemplate = upstream.URL + "/{z}/{x}/{y}.png"
	t.Cleanup(func() { onlineSources[1].URLTemplate = orig })

	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/online/opentopomap/3/4/2.png")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Errorf("上游 500 应转 404, 得到 %d", resp.StatusCode)
	}
}

func TestOnlineDisabled404(t *testing.T) {
	cfg := config.Default()
	cfg.Online.EsriImagery.Enabled = false
	s, _ := New(t.TempDir(), cfg)
	defer s.Close()
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/online/esri/3/4/2.png")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Errorf("禁用的源应 404, 得到 %d", resp.StatusCode)
	}
}

func TestOnlineStyles(t *testing.T) {
	s, _ := New(t.TempDir(), nil)
	defer s.Close()
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	// 栅格 style
	resp, err := http.Get(srv.URL + "/styles/online:esri.json")
	if err != nil {
		t.Fatal(err)
	}
	var raster struct {
		Version float64 `json:"version"`
		Sources map[string]struct {
			Type        string   `json:"type"`
			Tiles       []string `json:"tiles"`
			Attribution string   `json:"attribution"`
		} `json:"sources"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raster); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	src := raster.Sources["online"]
	if src.Type != "raster" || !strings.HasPrefix(src.Tiles[0], "http://") ||
		!strings.Contains(src.Tiles[0], "/online/esri/") || src.Attribution == "" {
		t.Errorf("栅格 style 错误: %+v", src)
	}

	// openfreemap 矢量 style：复用图层集、绝对 URL、本地 glyphs、maxzoom 14、无 dem
	resp2, err := http.Get(srv.URL + "/styles/online:openfreemap.json")
	if err != nil {
		t.Fatal(err)
	}
	var vs struct {
		Sources map[string]struct {
			Type        string   `json:"type"`
			Tiles       []string `json:"tiles"`
			Maxzoom     int      `json:"maxzoom"`
			Attribution string   `json:"attribution"`
		} `json:"sources"`
		Glyphs string `json:"glyphs"`
		Layers []struct {
			ID string `json:"id"`
		} `json:"layers"`
	}
	if err := json.NewDecoder(resp2.Body).Decode(&vs); err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	osm := vs.Sources["osm"]
	if osm.Type != "vector" || !strings.Contains(osm.Tiles[0], "/online/openfreemap/") || osm.Maxzoom != 14 {
		t.Errorf("openfreemap source 错误: %+v", osm)
	}
	if !strings.Contains(osm.Attribution, "OpenStreetMap") || !strings.Contains(osm.Attribution, "OpenMapTiles") {
		t.Errorf("openfreemap 矢量署名不完整: %q", osm.Attribution)
	}
	if !strings.Contains(vs.Glyphs, "/fonts/") {
		t.Errorf("glyphs 应保持本地: %s", vs.Glyphs)
	}
	if _, hasDEM := vs.Sources["dem"]; hasDEM {
		t.Error("openfreemap style 不应含 dem source")
	}
	if len(vs.Layers) < 20 {
		t.Errorf("矢量图层集过少: %d", len(vs.Layers))
	}
}

func TestTileJSONResolution(t *testing.T) {
	tileHits := new(int)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/planet" {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"tiles":["` + "http://" + r.Host + `/planet/20260101/{z}/{x}/{y}.pbf"]}`))
			return
		}
		*tileHits++
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.Write([]byte("PBFDATA"))
	}))
	defer upstream.Close()

	s, _ := New(t.TempDir(), nil)
	defer s.Close()
	origT, origTJ := onlineSources[3].URLTemplate, onlineSources[3].TileJSON
	onlineSources[3].URLTemplate = ""
	onlineSources[3].TileJSON = upstream.URL + "/planet"
	t.Cleanup(func() { onlineSources[3].URLTemplate, onlineSources[3].TileJSON = origT, origTJ })

	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/online/openfreemap/9/418/222.pbf")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("TileJSON 源应 200, 得到 %d", resp.StatusCode)
	}
	buf := make([]byte, 7)
	resp.Body.Read(buf)
	if string(buf) != "PBFDATA" {
		t.Errorf("内容不符: %s", buf)
	}
	if *tileHits != 1 {
		t.Errorf("瓦片应请求 1 次, 得到 %d", *tileHits)
	}
}
