package main

import (
	"archive/zip"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"trail_map/internal/track"
)

// kmzPhotosDir KMZ 导入照片的释放目录（应用配置目录下 kmz-photos/；
// TRAILMAP_KMZ_PHOTOS_DIR 环境变量隔离测试）。本次不做自动清理。
func kmzPhotosDir() (string, error) {
	if d := os.Getenv("TRAILMAP_KMZ_PHOTOS_DIR"); d != "" {
		return d, os.MkdirAll(d, 0o755)
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	d := filepath.Join(base, "trailmap", "kmz-photos")
	return d, os.MkdirAll(d, 0o755)
}

// materializeKMZPhotos 把 KMZ 内引用的照片释放到缓存目录，并把 feature 的
// properties.photo 从 zip 内路径改写为释放后的绝对路径；找不到对应文件的引用保留原值。
func materializeKMZPhotos(fc *track.FeatureCollection, photos map[string][]byte) {
	if len(photos) == 0 {
		return
	}
	dir, err := kmzPhotosDir()
	if err != nil {
		return
	}
	// zip 内路径统一为正斜杠查找
	for i := range fc.Features {
		p, _ := fc.Features[i].Properties["photo"].(string)
		if p == "" || strings.Contains(p, "://") || filepath.IsAbs(p) {
			continue
		}
		key := strings.ReplaceAll(p, "\\", "/")
		content, ok := photos[key]
		if !ok {
			// 容忍 doc.kml 位于子目录时的相对引用（按 basename 兜底）
			base := filepath.Base(key)
			for name, b := range photos {
				if filepath.Base(name) == base {
					content, ok = b, true
					break
				}
			}
		}
		if !ok {
			continue
		}
		sum := sha1.Sum(content)
		ext := strings.ToLower(filepath.Ext(key))
		dst := filepath.Join(dir, hex.EncodeToString(sum[:8])+ext)
		if _, err := os.Stat(dst); os.IsNotExist(err) {
			if os.WriteFile(dst, content, 0o644) != nil {
				continue
			}
		}
		abs, err := filepath.Abs(dst)
		if err != nil {
			continue
		}
		fc.Features[i].Properties["photo"] = abs
	}
}

// resolveRelativePhotos 普通 .kml 的相对路径照片引用：相对 kml 所在目录解析为绝对路径
// （文件不存在则保留原值，前端按失效降级）。
func resolveRelativePhotos(fc *track.FeatureCollection, kmlDir string) {
	for i := range fc.Features {
		p, _ := fc.Features[i].Properties["photo"].(string)
		if p == "" || strings.Contains(p, "://") || filepath.IsAbs(p) {
			continue
		}
		abs := filepath.Join(kmlDir, p)
		if _, err := os.Stat(abs); err == nil {
			if resolved, err := filepath.Abs(abs); err == nil {
				fc.Features[i].Properties["photo"] = resolved
			}
		}
	}
}

// remotePhotoClient 照片下载 http.Client：复用代理配置（http:// 与 socks5://），15s 超时。
func (a *App) remotePhotoClient() *http.Client {
	tr := &http.Transport{}
	if a.cfg != nil && a.cfg.Proxy.Enabled && a.cfg.Proxy.URL != "" {
		if pu, err := url.Parse(a.cfg.Proxy.URL); err == nil {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	return &http.Client{Transport: tr, Timeout: 15 * time.Second}
}

// downloadRemotePhotos 把 properties.photo 为 http(s) 远程 URL 的点位照片下载到
// kmz-photos 缓存目录（同 URL 命中直接用），原始 URL 保存在 photoUrl，photo 改写为本地绝对路径；
// 下载失败/离线则移除该点 photo（静默降级），photoUrl 仍供 KML 导出保留原始引用。返回失败张数（前端汇总提示）。
// 并发 4 路，单张 15s 超时，不卡死导入流程。
func (a *App) downloadRemotePhotos(fc *track.FeatureCollection) int {
	type job struct {
		idx int
		url string
	}
	var jobs []job
	for i := range fc.Features {
		p, _ := fc.Features[i].Properties["photo"].(string)
		if strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") {
			fc.Features[i].Properties["photoUrl"] = p
			jobs = append(jobs, job{i, p})
		}
	}
	if len(jobs) == 0 {
		return 0
	}
	dir, err := kmzPhotosDir()
	if err != nil {
		return len(jobs)
	}
	client := a.remotePhotoClient()
	var mu sync.Mutex
	fails := 0
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Add(1)
		go func(j job) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			// 缓存命中：同 URL 已下载
			sum := sha1.Sum([]byte(j.url))
			ext := strings.ToLower(filepath.Ext(strings.SplitN(j.url, "?", 2)[0]))
			if ext == "" || len(ext) > 5 {
				ext = ".jpg"
			}
			dst := filepath.Join(dir, hex.EncodeToString(sum[:8])+ext)
			if _, err := os.Stat(dst); err == nil {
				if abs, err := filepath.Abs(dst); err == nil {
					mu.Lock()
					fc.Features[j.idx].Properties["photo"] = abs
					mu.Unlock()
				}
				return
			}
			resp, err := client.Get(j.url)
			if err != nil {
				mu.Lock()
				delete(fc.Features[j.idx].Properties, "photo")
				fails++
				mu.Unlock()
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				mu.Lock()
				delete(fc.Features[j.idx].Properties, "photo")
				fails++
				mu.Unlock()
				return
			}
			data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
			if err != nil || len(data) == 0 {
				mu.Lock()
				delete(fc.Features[j.idx].Properties, "photo")
				fails++
				mu.Unlock()
				return
			}
			tmp := dst + ".tmp"
			if err := os.WriteFile(tmp, data, 0o644); err != nil {
				mu.Lock()
				delete(fc.Features[j.idx].Properties, "photo")
				fails++
				mu.Unlock()
				return
			}
			os.Rename(tmp, dst)
			if abs, err := filepath.Abs(dst); err == nil {
				mu.Lock()
				fc.Features[j.idx].Properties["photo"] = abs
				mu.Unlock()
			}
		}(j)
	}
	wg.Wait()
	return fails
}

// ExportKMZ 把 GeoJSON 序列化为 KMZ（doc.kml + files/ 照片）并保存。
// name 含路径分隔符时直接写盘（自动化用），否则弹 SaveFileDialog。
// 返回 JSON：{"path":..., "skipped":[{"photo":...,"error":...}]}。
func (a *App) ExportKMZ(name, geojson string) (string, error) {
	var fc track.FeatureCollection
	if err := json.Unmarshal([]byte(geojson), &fc); err != nil {
		return "", fmt.Errorf("GeoJSON 解析失败: %w", err)
	}
	// 收集带 photo 的点位照片：读文件、去重 zip 内文件名（重名加序号）
	type skippedPhoto struct {
		Photo string `json:"photo"`
		Error string `json:"error"`
	}
	hrefs := map[string]string{}     // 绝对路径 → zip 内引用路径
	contents := map[string][]byte{}  // zip 内引用路径 → 文件内容
	usedNames := map[string]string{} // zip 内文件名 → 首个来源绝对路径
	var skipped []skippedPhoto
	for _, f := range fc.Features {
		g := f.Geometry
		if g["type"] != "Point" {
			continue
		}
		p, _ := f.Properties["photo"].(string)
		if p == "" || strings.Contains(p, "://") {
			continue
		}
		if _, ok := hrefs[p]; ok {
			continue // 同一路径已处理
		}
		data, err := os.ReadFile(p)
		if err != nil {
			skipped = append(skipped, skippedPhoto{Photo: p, Error: err.Error()})
			continue
		}
		base := filepath.Base(p)
		zipName := base
		if owner, taken := usedNames[zipName]; taken && owner != p {
			ext := filepath.Ext(base)
			stem := strings.TrimSuffix(base, ext)
			for i := 2; ; i++ {
				zipName = fmt.Sprintf("%s_%d%s", stem, i, ext)
				if _, conflict := usedNames[zipName]; !conflict {
					break
				}
			}
		}
		usedNames[zipName] = p
		href := "files/" + zipName
		hrefs[p] = href
		contents[href] = data
	}

	doc := track.WriteKMZDoc(&fc, hrefs)
	tmp, err := os.CreateTemp("", "trailmap-kmz-*.zip")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	zw := zip.NewWriter(tmp)
	w, err := zw.Create("doc.kml")
	if err != nil {
		tmp.Close()
		return "", err
	}
	if _, err := w.Write(doc); err != nil {
		tmp.Close()
		return "", err
	}
	names := make([]string, 0, len(contents))
	for href := range contents {
		names = append(names, href)
	}
	// 稳定顺序写入，便于测试与对比
	for i := 0; i < len(names); i++ {
		for j := i + 1; j < len(names); j++ {
			if names[j] < names[i] {
				names[i], names[j] = names[j], names[i]
			}
		}
	}
	for _, href := range names {
		w, err := zw.Create(href)
		if err != nil {
			tmp.Close()
			return "", err
		}
		if _, err := w.Write(contents[href]); err != nil {
			tmp.Close()
			return "", err
		}
	}
	if err := zw.Close(); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}

	if strings.ContainsRune(name, '/') { // 自动化：name 即完整输出路径
		if err := os.Rename(tmpPath, name); err != nil {
			data, err2 := os.ReadFile(tmpPath)
			if err2 != nil {
				return "", err
			}
			if err2 := os.WriteFile(name, data, 0o644); err2 != nil {
				return "", err2
			}
		}
		out, _ := json.Marshal(map[string]any{"path": name, "skipped": skipped})
		return string(out), nil
	}
	base := name
	if strings.HasSuffix(strings.ToLower(base), ".kml") || strings.HasSuffix(strings.ToLower(base), ".gpx") {
		base = base[:len(base)-4]
	}
	base = strings.NewReplacer(":", "_", "/", "_", "\\", "_").Replace(base)
	path, err := saveFile("导出点位照片（KMZ）", base+".kmz",
		[]application.FileFilter{{DisplayName: "KMZ (*.kmz)", Pattern: "*.kmz"}})
	if err != nil || path == "" {
		return "", err
	}
	if !strings.HasSuffix(strings.ToLower(path), ".kmz") {
		path += ".kmz"
	}
	if err := os.Rename(tmpPath, path); err != nil {
		data, err2 := os.ReadFile(tmpPath)
		if err2 != nil {
			return "", err
		}
		if err2 := os.WriteFile(path, data, 0o644); err2 != nil {
			return "", err2
		}
	}
	out, _ := json.Marshal(map[string]any{"path": path, "skipped": skipped})
	return string(out), nil
}
