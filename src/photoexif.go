package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/rwcarlsen/goexif/exif"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// PhotoGPSResult 一张照片的 EXIF GPS 解析结果（Error 非空表示不可用）。
type PhotoGPSResult struct {
	Name  string  `json:"name"` // 文件名（去扩展名），作为点位名称
	Lng   float64 `json:"lng"`
	Lat   float64 `json:"lat"`
	Path  string  `json:"path"` // 原始照片绝对路径（「同时插入照片」挂接用，方案 A 路径引用）
	Error string  `json:"error,omitempty"`
}

// photoGPS 解析单张照片的 EXIF GPS 经纬度（本地读取，不上传）。
// JPEG/TIFF 走 EXIF；HEIC 等明确报不支持；无 GPS/非法坐标逐项说明。
func photoGPS(path string) PhotoGPSResult {
	base := filepath.Base(path)
	ext := strings.ToLower(filepath.Ext(base))
	r := PhotoGPSResult{Name: strings.TrimSuffix(base, ext), Path: path}
	switch ext {
	case ".jpg", ".jpeg", ".tif", ".tiff":
	case ".heic", ".heif":
		r.Error = "HEIC/HEIF 格式不支持（无法读取 EXIF GPS）"
		return r
	default:
		r.Error = fmt.Sprintf("不支持的文件格式 %s（仅支持 JPEG/TIFF）", ext)
		return r
	}
	f, err := os.Open(path)
	if err != nil {
		r.Error = "读取失败: " + err.Error()
		return r
	}
	defer f.Close()
	x, err := exif.Decode(f)
	if err != nil {
		r.Error = "无 EXIF 信息或文件损坏"
		return r
	}
	lat, lng, err := x.LatLong()
	if err != nil {
		r.Error = "无 GPS 经纬度信息"
		return r
	}
	if lat < -90 || lat > 90 || lng < -180 || lng > 180 || (lat == 0 && lng == 0) {
		r.Error = fmt.Sprintf("GPS 坐标非法（%.5f, %.5f）", lat, lng)
		return r
	}
	r.Lat, r.Lng = lat, lng
	return r
}

// ParsePhotosGPS 绑定：按绝对路径列表逐张解析（供测试与无对话框场景）。
// pathsJSON = ["path1", ...]，返回 []PhotoGPSResult JSON。
func (a *App) ParsePhotosGPS(pathsJSON string) (string, error) {
	var paths []string
	if err := json.Unmarshal([]byte(pathsJSON), &paths); err != nil {
		return "", fmt.Errorf("照片路径解析失败: %w", err)
	}
	out := make([]PhotoGPSResult, 0, len(paths))
	for _, p := range paths {
		out = append(out, photoGPS(p))
	}
	b, err := json.Marshal(out)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// PickPhotos 绑定：原生多选照片对话框 + 逐张解析 EXIF GPS。
// 取消返回空数组（无错误提示）。
func (a *App) PickPhotos() (string, error) {
	paths, err := openFiles("选择照片（读取 EXIF GPS 导入点位）", []application.FileFilter{
		{DisplayName: "照片 (*.jpg;*.jpeg;*.tif;*.tiff;*.heic)", Pattern: "*.jpg;*.jpeg;*.tif;*.tiff;*.heic"},
	})
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "[]", nil
	}
	return a.ParsePhotosGPS(mustJSON(paths))
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(b)
}
