package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	goruntime "runtime"
	"strings"
	"testing"

	"trail_map/internal/config"
)

func TestVersionNewer(t *testing.T) {
	for _, tc := range []struct {
		candidate, current string
		want               bool
	}{
		{"0.39.1", "0.39.0", true},
		{"0.40.0", "0.39.9", true},
		{"1.0.0", "0.99.99", true},
		{"v0.39.0", "0.39.0", false},
		{"0.39.0", "0.39.1", false},
		{"0.39", "0.39.0", false},
		{"garbage", "0.39.0", false},
	} {
		if got := versionNewer(tc.candidate, tc.current); got != tc.want {
			t.Errorf("versionNewer(%q, %q) = %v, want %v", tc.candidate, tc.current, got, tc.want)
		}
	}
}

func TestCheckForUpdate(t *testing.T) {
	oldURL := updateLatestURL
	defer func() { updateLatestURL = oldURL }()
	tag := "99.0.0"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"tag_name":%q,"name":"TrailMap %s","body":"更新说明","html_url":"https://github.com/LeonJiang1111/TrailMap/releases/tag/%s","published_at":"2026-12-31T00:00:00Z","assets":[{"name":"TrailMap_99.0.0_macOS_Apple_Silicon.dmg","browser_download_url":"https://example.test/mac"},{"name":"TrailMap_99.0.0_Windows_x64.zip","browser_download_url":"https://example.test/win"},{"name":"SHA256SUMS.txt","browser_download_url":"https://example.test/sums"}]}`, tag, tag, tag)
	}))
	defer srv.Close()
	updateLatestURL = srv.URL
	a := &App{cfg: config.Default()}
	raw, err := a.CheckForUpdate()
	if err != nil {
		t.Fatal(err)
	}
	var info UpdateInfo
	if err := json.Unmarshal([]byte(raw), &info); err != nil {
		t.Fatal(err)
	}
	if !info.Available || info.LatestVersion != tag || info.CurrentVersion != Version || info.Body != "更新说明" {
		t.Errorf("更新信息错误: %+v", info)
	}
	if info.Asset.URL == "" || info.Checksum.URL == "" || info.Platform != goruntime.GOOS {
		t.Errorf("平台附件或校验文件缺失: %+v", info)
	}

	tag = Version
	raw, err = a.CheckForUpdate()
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(raw), &info); err != nil {
		t.Fatal(err)
	}
	if info.Available {
		t.Error("同版本不应提示升级")
	}
}

func TestDownloadUpdateFromURLs(t *testing.T) {
	payload := []byte(" TrailMap test package\n")
	sum := sha256.Sum256(payload)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/pkg":
			_, _ = w.Write(payload)
		case "/sums":
			fmt.Fprintf(w, "%s  pkg.zip\n", hex.EncodeToString(sum[:]))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	path, err := downloadUpdateFromURLs(srv.Client(), srv.URL+"/pkg", "pkg.zip", srv.URL+"/sums", dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) {
		t.Errorf("下载内容不一致: %q", got)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}

	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sums" {
			fmt.Fprint(w, strings.Repeat("0", 64)+"  pkg.zip\n")
			return
		}
		_, _ = w.Write(payload)
	}))
	defer badSrv.Close()
	if _, err := downloadUpdateFromURLs(badSrv.Client(), badSrv.URL+"/pkg", "pkg.zip", badSrv.URL+"/sums", t.TempDir()); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Errorf("校验失败应返回 SHA-256 错误，得到 %v", err)
	}
}

func TestValidateUpdateAssetURL(t *testing.T) {
	valid := "https://github.com/LeonJiang1111/TrailMap/releases/download/0.39.1/TrailMap_0.39.1_Windows_x64.zip"
	if err := validateUpdateAssetURL(valid); err != nil {
		t.Errorf("官方附件地址不应被拒绝: %v", err)
	}
	for _, raw := range []string{
		"http://github.com/LeonJiang1111/TrailMap/releases/download/0.39.1/a.zip",
		"https://example.com/LeonJiang1111/TrailMap/releases/download/0.39.1/a.zip",
		"https://github.com/other/repo/releases/download/0.39.1/a.zip",
	} {
		if err := validateUpdateAssetURL(raw); err == nil {
			t.Errorf("非官方附件地址应被拒绝: %s", raw)
		}
	}
}

func TestUpdateFrontendWiring(t *testing.T) {
	html, err := os.ReadFile("frontend/index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, frag := range []string{`id="update-available"`, `id="update-modal"`, `id="update-download"`, `id="update-open-folder"`, `id="set-check-updates"`} {
		if !strings.Contains(string(html), frag) {
			t.Errorf("更新界面缺少元素: %s", frag)
		}
	}
	if strings.Contains(string(html), `id="update-available" class="btn" title="发现新版本"`) {
		t.Error("更新按钮不应再默认隐藏")
	}
	js, err := os.ReadFile("frontend/app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, frag := range []string{"checkForUpdates", "可升级 ${updateState.latestVersion}", "DownloadUpdate", "SHA-256", "OpenUpdateDownloadDir", "trailmap:lastUpdateCheck", "setUpdateButtonState", "onUpdateButtonClick", "update-ready"} {
		if !strings.Contains(string(js), frag) {
			t.Errorf("更新前端缺少接线: %s", frag)
		}
	}
}
