package tiles

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"trail_map/internal/config"
)

// UserAgent 在线瓦片请求的 User-Agent（main 启动时带上版本号）。
var UserAgent = "TrailMap"

// 上游并发闸：OSM 等公共源按政策限制并行请求数，避免突发触发软封禁
var upstreamSem = make(chan struct{}, 4)

// OnlineSource 在线瓦片源定义。
type OnlineSource struct {
	ID          string // online:osm 等
	Name        string
	URLTemplate string // {z}/{x}/{y} 占位
	TileJSON    string // 非空时先解析 TileJSON 取真实 tiles 模板（OpenFreeMap 按日期分目录）
	MaxZoom     int
	ContentType string
	Vector      bool // true=矢量 pbf（OpenFreeMap）
	Attribution string
}

var onlineSources = []OnlineSource{
	{
		ID: "online:osm", Name: "OpenStreetMap 标准图",
		URLTemplate: "https://tile.openstreetmap.org/{z}/{x}/{y}.png",
		MaxZoom:     19, ContentType: "image/png",
		Attribution: `<a href="https://www.openstreetmap.org/copyright">© OpenStreetMap contributors</a>`,
	},
	{
		ID: "online:opentopomap", Name: "OpenTopoMap 地形图",
		URLTemplate: "https://a.tile.opentopomap.org/{z}/{x}/{y}.png",
		MaxZoom:     17, ContentType: "image/png",
		Attribution: "© OpenStreetMap contributors, SRTM | style: OpenTopoMap (CC-BY-SA)",
	},
	{
		ID: "online:esri", Name: "Esri 世界影像",
		// 注意 arcgisonline 的 z/y/x 顺序
		URLTemplate: "https://server.arcgisonline.com/ArcGIS/rest/services/World_Imagery/MapServer/tile/{z}/{y}/{x}",
		MaxZoom:     19, ContentType: "image/jpeg",
		Attribution: "Esri, Maxar, Earthstar Geographics",
	},
	{
		ID: "online:openfreemap", Name: "OpenFreeMap 矢量",
		TileJSON: "https://tiles.openfreemap.org/planet",
		MaxZoom:  14, ContentType: "application/x-protobuf", Vector: true,
		Attribution: `<a href="https://openfreemap.org/">OpenFreeMap</a> <a href="https://openmaptiles.org/">© OpenMapTiles</a> <a href="https://www.openstreetmap.org/copyright">© OpenStreetMap contributors</a>`,
	},
}

// OnlineSourceByID 查找源定义。
func OnlineSourceByID(id string) *OnlineSource {
	for i := range onlineSources {
		if onlineSources[i].ID == id {
			return &onlineSources[i]
		}
	}
	return nil
}

// OnlineSources 返回全部源定义。
func OnlineSources() []OnlineSource { return onlineSources }

func fillURL(tmpl string, z, x, y int) string {
	r := strings.NewReplacer("{z}", strconv.Itoa(z), "{x}", strconv.Itoa(x), "{y}", strconv.Itoa(y))
	return r.Replace(tmpl)
}

// ---- 在线瓦片 LRU 缓存（按字节数） ----

type tileCache struct {
	mu    sync.Mutex
	items map[string]*cacheEntry
	order []string
	bytes int
	capB  int
}

type cacheEntry struct {
	data        []byte
	contentType string
}

func newTileCache(capMB int) *tileCache {
	return &tileCache{items: map[string]*cacheEntry{}, capB: capMB << 20}
}

func (c *tileCache) get(key string) (*cacheEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.items[key]
	if !ok {
		return nil, false
	}
	for i, k := range c.order {
		if k == key {
			c.order = append(c.order[:i], c.order[i+1:]...)
			break
		}
	}
	c.order = append(c.order, key)
	return e, true
}

func (c *tileCache) put(key string, e *cacheEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if old, ok := c.items[key]; ok {
		c.bytes -= len(old.data)
	} else {
		c.bytes += 0
	}
	c.items[key] = e
	c.bytes += len(e.data)
	c.order = append(c.order, key)
	for c.bytes > c.capB && len(c.order) > 0 {
		oldest := c.order[0]
		c.order = c.order[1:]
		if oe, ok := c.items[oldest]; ok {
			c.bytes -= len(oe.data)
			delete(c.items, oldest)
		}
	}
}

func (c *tileCache) setCapMB(mb int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.capB = mb << 20
}

// ---- 在线中转 ----

// onlineClient 返回按配置使用代理的 http.Client（每次调用按当前配置构造，
// 轻量且天然热更新）。
func (s *Server) onlineClient(needsProxy bool) *http.Client {
	cfg := s.Cfg.Clone()
	tr := &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		TLSHandshakeTimeout: 5 * time.Second,
	}
	if needsProxy && cfg.Proxy.Enabled && cfg.Proxy.URL != "" {
		if pu, err := url.Parse(cfg.Proxy.URL); err == nil {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	return &http.Client{Transport: tr, Timeout: 15 * time.Second}
}

// FetchOnlineTile 取一张在线瓦片（带缓存）；失败返回 nil, nil。
// probe=true 时跳过缓存且不写入缓存（可用性探测用）。
func (s *Server) FetchOnlineTile(src *OnlineSource, z, x, y int, probe ...bool) ([]byte, string, error) {
	skipCache := len(probe) > 0 && probe[0]
	key := fmt.Sprintf("%s/%d/%d/%d", src.ID, z, x, y)
	if e, ok := s.cache.get(key); ok && !skipCache {
		return e.data, e.contentType, nil
	}
	needsProxy := srcNeedsProxy(s.Cfg, src)
	tmpl, err := s.resolveTemplate(src)
	if err != nil {
		return nil, "", nil
	}
	req, err := http.NewRequest("GET", fillURL(tmpl, z, x, y), nil)
	if err != nil {
		return nil, "", err
	}
	// OSM 使用政策：规范 UA 标识应用即可；不要带 localhost 之类的
	// Referer（实测会触发 OSM 软封禁返回 "Access blocked" 占位图）
	req.Header.Set("User-Agent", UserAgent)
	// 代理出口不稳定时重试最多 2 次
	var data []byte
	for attempt := 0; attempt < 2; attempt++ {
		upstreamSem <- struct{}{}
		resp, err := s.onlineClient(needsProxy).Do(req)
		<-upstreamSem
		if err != nil {
			continue
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			continue
		}
		data, err = io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if err == nil && len(data) > 0 {
			break
		}
	}
	if len(data) == 0 {
		return nil, "", nil
	}
	ct := src.ContentType
	if !skipCache {
		s.cache.put(key, &cacheEntry{data: data, contentType: ct})
	}
	return data, ct, nil
}

// resolveTemplate 返回源的 URL 模板；TileJSON 源先解析并缓存真实模板。
func (s *Server) resolveTemplate(src *OnlineSource) (string, error) {
	if src.TileJSON == "" {
		return src.URLTemplate, nil
	}
	s.tjMu.Lock()
	defer s.tjMu.Unlock()
	if t, ok := s.tjCache[src.ID]; ok {
		return t, nil
	}
	req, err := http.NewRequest("GET", src.TileJSON, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := s.onlineClient(srcNeedsProxy(s.Cfg, src)).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("tilejson HTTP %d", resp.StatusCode)
	}
	var tj struct {
		Tiles []string `json:"tiles"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tj); err != nil || len(tj.Tiles) == 0 {
		return "", fmt.Errorf("tilejson 无 tiles")
	}
	if s.tjCache == nil {
		s.tjCache = map[string]string{}
	}
	s.tjCache[src.ID] = tj.Tiles[0]
	return tj.Tiles[0], nil
}

// srcNeedsProxy 读取该源的 needs_proxy 配置。
func srcNeedsProxy(cfg *config.Config, src *OnlineSource) bool {
	c := cfg.Clone()
	switch src.ID {
	case "online:osm":
		return c.Online.OSM.NeedsProxy
	case "online:opentopomap":
		return c.Online.OpenTopoMap.NeedsProxy
	case "online:esri":
		return c.Online.EsriImagery.NeedsProxy
	case "online:openfreemap":
		return c.Online.OpenFreeMap.NeedsProxy
	}
	return false
}

// srcEnabled 该源是否在配置中启用。
func srcEnabled(cfg *config.Config, src *OnlineSource) bool {
	c := cfg.Clone()
	switch src.ID {
	case "online:osm":
		return c.Online.OSM.Enabled
	case "online:opentopomap":
		return c.Online.OpenTopoMap.Enabled
	case "online:esri":
		return c.Online.EsriImagery.Enabled
	case "online:openfreemap":
		return c.Online.OpenFreeMap.Enabled
	}
	return false
}

func (s *Server) handleOnlineTile(w http.ResponseWriter, r *http.Request) {
	src := OnlineSourceByID("online:" + r.PathValue("source"))
	if src == nil || !srcEnabled(s.Cfg, src) {
		http.NotFound(w, r)
		return
	}
	z, x, y, ok := parseZXY(r)
	if !ok || z > src.MaxZoom {
		http.NotFound(w, r)
		return
	}
	data, ct, err := s.FetchOnlineTile(src, z, x, y)
	if err != nil || data == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "max-age=86400")
	w.Write(data)
}

// RefreshOnlineConfig 配置保存后热更新（缓存容量等）。
func (s *Server) RefreshOnlineConfig() {
	s.cache.setCapMB(s.Cfg.Clone().Cache.OnlineTilesMB)
}
