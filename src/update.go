package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const defaultUpdateLatestURL = "https://api.github.com/repos/LeonJiang1111/TrailMap/releases/latest"

var updateLatestURL = defaultUpdateLatestURL

type UpdateAsset struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type UpdateInfo struct {
	Available      bool        `json:"available"`
	CurrentVersion string      `json:"currentVersion"`
	LatestVersion  string      `json:"latestVersion"`
	Name           string      `json:"name"`
	Body           string      `json:"body"`
	HTMLURL        string      `json:"htmlURL"`
	PublishedAt    string      `json:"publishedAt"`
	Platform       string      `json:"platform"`
	Asset          UpdateAsset `json:"asset"`
	Checksum       UpdateAsset `json:"checksum"`
}

func (a *App) updateHTTPClient(timeout time.Duration) *http.Client {
	tr := &http.Transport{}
	if a.cfg != nil && a.cfg.Proxy.Enabled && a.cfg.Proxy.URL != "" {
		if pu, err := url.Parse(a.cfg.Proxy.URL); err == nil {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	return &http.Client{Transport: tr, Timeout: timeout}
}

func versionParts(v string) ([3]int, bool) {
	var out [3]int
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		if p == "" {
			return out, false
		}
		var n int
		if _, err := fmt.Sscanf(p, "%d", &n); err != nil || n < 0 || fmt.Sprint(n) != p {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

func versionNewer(candidate, current string) bool {
	a, okA := versionParts(candidate)
	b, okB := versionParts(current)
	if !okA || !okB {
		return false
	}
	for i := 0; i < 3; i++ {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

func (a *App) CheckForUpdate() (string, error) {
	req, err := http.NewRequest(http.MethodGet, updateLatestURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "TrailMap/"+Version+" (update check)")
	resp, err := a.updateHTTPClient(8 * time.Second).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GitHub 更新检查返回 HTTP %d", resp.StatusCode)
	}
	var remote struct {
		TagName     string `json:"tag_name"`
		Name        string `json:"name"`
		Body        string `json:"body"`
		HTMLURL     string `json:"html_url"`
		PublishedAt string `json:"published_at"`
		Assets      []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&remote); err != nil {
		return "", fmt.Errorf("更新信息解析失败: %w", err)
	}
	info := UpdateInfo{CurrentVersion: Version, LatestVersion: strings.TrimSpace(remote.TagName), Name: remote.Name,
		Body: remote.Body, HTMLURL: remote.HTMLURL, PublishedAt: remote.PublishedAt, Platform: goruntime.GOOS}
	info.Available = versionNewer(remote.TagName, Version)
	if info.Available {
		var suffix string
		switch goruntime.GOOS {
		case "darwin":
			suffix = "_macOS_Apple_Silicon.dmg"
		case "windows":
			suffix = "_Windows_x64.zip"
		default:
			return "", fmt.Errorf("当前平台 %s 暂不支持自动下载更新包", goruntime.GOOS)
		}
		for _, asset := range remote.Assets {
			if strings.HasSuffix(asset.Name, suffix) {
				info.Asset = UpdateAsset{Name: asset.Name, URL: asset.BrowserDownloadURL}
			}
			if asset.Name == "SHA256SUMS.txt" {
				info.Checksum = UpdateAsset{Name: asset.Name, URL: asset.BrowserDownloadURL}
			}
		}
		if info.Asset.URL == "" || info.Checksum.URL == "" {
			return "", fmt.Errorf("新版本缺少当前平台更新包或 SHA256SUMS.txt")
		}
	}
	out, err := json.Marshal(info)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func validateUpdateAssetURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("更新包地址无效: %w", err)
	}
	if u.Scheme != "https" || u.Host != "github.com" ||
		!strings.HasPrefix(u.Path, "/LeonJiang1111/TrailMap/releases/download/") {
		return fmt.Errorf("更新包地址不属于 TrailMap 官方 Release")
	}
	return nil
}

func (a *App) DownloadUpdate(assetURL, fileName, checksumURL string) (string, error) {
	if err := validateUpdateAssetURL(assetURL); err != nil {
		return "", err
	}
	if err := validateUpdateAssetURL(checksumURL); err != nil {
		return "", err
	}
	if fileName == "" || filepath.Base(fileName) != fileName {
		return "", fmt.Errorf("更新包文件名非法")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, "Downloads")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	path, err := downloadUpdateFromURLs(a.updateHTTPClient(120*time.Second), assetURL, fileName, checksumURL, dir)
	if err != nil {
		return "", err
	}
	out, err := json.Marshal(map[string]string{"path": path})
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func downloadUpdateFromURLs(client *http.Client, assetURL, fileName, checksumURL, downloadDir string) (string, error) {
	checksumResp, err := client.Get(checksumURL)
	if err != nil {
		return "", fmt.Errorf("下载校验文件失败: %w", err)
	}
	checksumData, err := io.ReadAll(io.LimitReader(checksumResp.Body, 64<<10))
	checksumResp.Body.Close()
	if err != nil {
		return "", fmt.Errorf("读取校验文件失败: %w", err)
	}
	if checksumResp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("校验文件返回 HTTP %d", checksumResp.StatusCode)
	}
	var expected string
	for _, line := range strings.Split(string(checksumData), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] != "" && strings.TrimPrefix(fields[len(fields)-1], "*") == fileName {
			expected = strings.ToLower(fields[0])
			break
		}
	}
	if len(expected) != 64 {
		return "", fmt.Errorf("校验文件中找不到 %s 的 SHA-256", fileName)
	}
	resp, err := client.Get(assetURL)
	if err != nil {
		return "", fmt.Errorf("下载更新包失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("更新包返回 HTTP %d", resp.StatusCode)
	}
	tmp, err := os.CreateTemp(downloadDir, ".trailmap-update-*")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	keep := false
	defer func() {
		tmp.Close()
		if !keep {
			os.Remove(tmpName)
		}
	}()
	hash := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmp, hash), resp.Body); err != nil {
		return "", fmt.Errorf("更新包写入失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if got := hex.EncodeToString(hash.Sum(nil)); got != expected {
		return "", fmt.Errorf("更新包 SHA-256 校验失败（实际 %s）", got)
	}
	finalPath := filepath.Join(downloadDir, fileName)
	ext := filepath.Ext(fileName)
	stem := strings.TrimSuffix(fileName, ext)
	for i := 2; ; i++ {
		if _, err := os.Stat(finalPath); os.IsNotExist(err) {
			break
		}
		finalPath = filepath.Join(downloadDir, fmt.Sprintf("%s-%d%s", stem, i, ext))
	}
	if err := os.Rename(tmpName, finalPath); err != nil {
		return "", err
	}
	keep = true
	return finalPath, nil
}

func (a *App) OpenUpdateReleasePage(rawURL string) error {
	if !strings.HasPrefix(rawURL, "https://github.com/LeonJiang1111/TrailMap/releases") {
		return fmt.Errorf("发布页面地址无效")
	}
	return application.Get().Browser.OpenURL(rawURL)
}

func (a *App) OpenUpdateDownloadDir(path string) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("下载目录无效")
	}
	dir := filepath.Dir(path)
	var cmd string
	switch goruntime.GOOS {
	case "darwin":
		cmd = "open"
	case "windows":
		cmd = "explorer.exe"
	default:
		cmd = "xdg-open"
	}
	return exec.Command(cmd, dir).Start()
}
