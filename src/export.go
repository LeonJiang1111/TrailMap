package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	exportMaxSide   = 32767
	exportMaxPixels = 200_000_000
)

type exportSession struct {
	img *image.RGBA
}

// BeginExport 分配离屏拼图画布，返回会话 id。
func (a *App) BeginExport(width, height int) (string, error) {
	if width <= 0 || height <= 0 || width > exportMaxSide || height > exportMaxSide {
		return "", fmt.Errorf("导出尺寸非法: %dx%d（边长须为 1~%d）", width, height, exportMaxSide)
	}
	if int64(width)*int64(height) > exportMaxPixels {
		return "", fmt.Errorf("导出尺寸超限: %dx%d 共 %d 像素（上限 %d）", width, height, int64(width)*int64(height), exportMaxPixels)
	}
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	id := hex.EncodeToString(b[:])
	a.exportMu.Lock()
	a.exports[id] = &exportSession{img: image.NewRGBA(image.Rect(0, 0, width, height))}
	a.exportMu.Unlock()
	return id, nil
}

// ExportChunk 解码一块 base64 PNG 并绘制到画布的 (x,y)（前端已裁好重叠边，
// x/y 可能为负，超出画布部分自动裁剪）。
func (a *App) ExportChunk(sessionID string, x, y int, dataURL string) error {
	s, err := a.getSession(sessionID)
	if err != nil {
		return err
	}
	src, err := decodeDataURL(dataURL)
	if err != nil {
		return err
	}
	dst := image.Rect(x, y, x+src.Bounds().Dx(), y+src.Bounds().Dy()).Intersect(s.img.Bounds())
	if dst.Empty() {
		return nil // 完全落在画布外
	}
	sp := src.Bounds().Min.Add(dst.Min.Sub(image.Point{X: x, Y: y}))
	draw.Draw(s.img, dst, src, sp, draw.Src)
	return nil
}

// FinishExport 保存拼接结果并释放会话。fileName 不含路径分隔符时弹出
// SaveFileDialog（以其为默认文件名）；为绝对路径时直接写盘（自动化/测试用）。
// 用户取消对话框返回空字符串。
func (a *App) FinishExport(sessionID, fileName string) (string, error) {
	s, err := a.takeSession(sessionID)
	if err != nil {
		return "", err
	}
	path := fileName
	if !strings.ContainsRune(fileName, '/') && !strings.ContainsRune(fileName, '\\') {
		if fileName == "" {
			fileName = "轨迹图.png"
		}
		path, err = saveFile("导出轨迹图", fileName,
			[]application.FileFilter{{DisplayName: "PNG 图片", Pattern: "*.png"}})
		if err != nil {
			return "", err
		}
		if path == "" {
			return "", nil // 用户取消
		}
	}
	if !strings.HasSuffix(strings.ToLower(path), ".png") {
		path += ".png"
	}
	if err := writePNG(path, s.img); err != nil {
		return "", err
	}
	return path, nil
}

// ExportLegend 把前端渲染好的图例 PNG（透明底）贴到导出图右上角。
// 图例横向尺寸由前端按导出图宽度缩放，这里只负责定位与合成。
func (a *App) ExportLegend(sessionID, dataURL string) error {
	img, err := decodeDataURL(dataURL)
	if err != nil {
		return err
	}
	s, err := a.getSession(sessionID)
	if err != nil {
		return err
	}
	b := s.img.Bounds()
	side := b.Dx()
	if b.Dy() < side {
		side = b.Dy()
	}
	margin := side / 50
	if margin < 12 {
		margin = 12
	} else if margin > 48 {
		margin = 48
	}
	x := b.Max.X - img.Bounds().Dx() - margin
	y := b.Min.Y + margin
	dst := image.Rect(x, y, x+img.Bounds().Dx(), y+img.Bounds().Dy()).Intersect(b)
	if dst.Empty() {
		return nil // 图例比画布还大（极端尺寸），静默跳过
	}
	sp := img.Bounds().Min.Add(dst.Min.Sub(image.Point{X: x, Y: y}))
	draw.Draw(s.img, dst, img, sp, draw.Over)
	return nil
}

// ExportAttribution 把数据来源署名贴到导出图左下角。
func (a *App) ExportAttribution(sessionID, dataURL string) error {
	img, err := decodeDataURL(dataURL)
	if err != nil {
		return err
	}
	s, err := a.getSession(sessionID)
	if err != nil {
		return err
	}
	b := s.img.Bounds()
	side := b.Dx()
	if b.Dy() < side {
		side = b.Dy()
	}
	margin := side / 50
	if margin < 12 {
		margin = 12
	} else if margin > 48 {
		margin = 48
	}
	x := b.Min.X + margin
	y := b.Max.Y - img.Bounds().Dy() - margin
	dst := image.Rect(x, y, x+img.Bounds().Dx(), y+img.Bounds().Dy()).Intersect(b)
	if dst.Empty() {
		return nil
	}
	sp := img.Bounds().Min.Add(dst.Min.Sub(image.Point{X: x, Y: y}))
	draw.Draw(s.img, dst, img, sp, draw.Over)
	return nil
}

// decodeDataURL 解析 data:image/png;base64,... 为图像。
func decodeDataURL(dataURL string) (image.Image, error) {
	const prefix = "data:image/png;base64,"
	if !strings.HasPrefix(dataURL, prefix) {
		return nil, fmt.Errorf("非法的 dataURL")
	}
	raw, err := base64.StdEncoding.DecodeString(dataURL[len(prefix):])
	if err != nil {
		return nil, fmt.Errorf("base64 解码失败: %w", err)
	}
	img, err := png.Decode(strings.NewReader(string(raw)))
	if err != nil {
		return nil, fmt.Errorf("PNG 解码失败: %w", err)
	}
	return img, nil
}

// CancelExport 释放会话。
func (a *App) CancelExport(sessionID string) error {
	a.exportMu.Lock()
	delete(a.exports, sessionID)
	a.exportMu.Unlock()
	return nil
}

func (a *App) getSession(id string) (*exportSession, error) {
	a.exportMu.Lock()
	defer a.exportMu.Unlock()
	s, ok := a.exports[id]
	if !ok {
		return nil, fmt.Errorf("导出会话不存在: %s", id)
	}
	return s, nil
}

func (a *App) takeSession(id string) (*exportSession, error) {
	a.exportMu.Lock()
	defer a.exportMu.Unlock()
	s, ok := a.exports[id]
	if !ok {
		return nil, fmt.Errorf("导出会话不存在: %s", id)
	}
	delete(a.exports, id)
	return s, nil
}

func writePNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	return enc.Encode(f, img)
}
