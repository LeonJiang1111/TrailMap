package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const timeGanttTitle = "选手通过点位时间甘特图"

func timeGanttPaths(path string) (string, string) {
	ext := filepath.Ext(path)
	if strings.EqualFold(ext, ".html") || strings.EqualFold(ext, ".htm") {
		base := strings.TrimSuffix(path, ext)
		return base + ".html", base + ".png"
	}
	if ext == "" {
		return path + ".html", path + ".png"
	}
	base := strings.TrimSuffix(path, ext)
	return base + ".html", base + ".png"
}

// ExportTimeGantt 将当前用时分析生成的自包含 HTML 与同版式 PNG 截图保存到同一位置。
// name 含路径分隔符时直接写盘（自动化/测试用），否则弹出保存对话框。
func (a *App) ExportTimeGantt(name, html, pngDataURL string) (string, error) {
	if strings.TrimSpace(html) == "" {
		return "", fmt.Errorf("甘特图 HTML 为空")
	}
	img, err := decodeDataURL(pngDataURL)
	if err != nil {
		return "", fmt.Errorf("甘特图截图解析失败: %w", err)
	}
	if strings.TrimSpace(name) == "" {
		name = timeGanttTitle
	}
	path := name
	if !strings.ContainsAny(name, `/\`) {
		path, err = saveFile("生成甘特图", timeGanttTitle+".html",
			[]application.FileFilter{{DisplayName: "HTML 网页", Pattern: "*.html"}})
		if err != nil {
			return "", err
		}
		if path == "" {
			return "", nil
		}
	}
	htmlPath, pngPath := timeGanttPaths(path)
	if err := os.WriteFile(htmlPath, []byte(html), 0644); err != nil {
		return "", fmt.Errorf("甘特图 HTML 保存失败: %w", err)
	}
	if err := writePNG(pngPath, img); err != nil {
		return "", fmt.Errorf("甘特图截图保存失败: %w", err)
	}
	out, err := json.Marshal(map[string]string{"htmlPath": htmlPath, "pngPath": pngPath})
	if err != nil {
		return "", err
	}
	return string(out), nil
}
