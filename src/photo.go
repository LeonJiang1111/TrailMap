package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"os"
	"strings"

	xdraw "golang.org/x/image/draw"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// PickImageFile 原生单选图片对话框（jpg/jpeg/png/heic），取消返回空串。
func (a *App) PickImageFile() (string, error) {
	return openFile("选择照片", []application.FileFilter{
		{DisplayName: "图片 (*.jpg, *.jpeg, *.png, *.heic)", Pattern: "*.jpg;*.jpeg;*.png;*.heic"},
	})
}

// decodePhoto 读取并解码 jpg/png；heic 等不支持格式明确报错（不处理 EXIF orientation）。
func decodePhoto(path string) (image.Image, error) {
	if strings.HasSuffix(strings.ToLower(path), ".heic") {
		return nil, fmt.Errorf("HEIC 格式不支持预览")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("图片解码失败: %w", err)
	}
	return img, nil
}

// scaleMaxSide 等比缩放到最长边 maxSide（已小于则原样返回）。
func scaleMaxSide(img image.Image, maxSide int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxSide && h <= maxSide {
		return img
	}
	nw, nh := maxSide, maxSide
	if w >= h {
		nh = h * maxSide / w
	} else {
		nw = w * maxSide / h
	}
	if nw < 1 {
		nw = 1
	}
	if nh < 1 {
		nh = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, xdraw.Over, nil)
	return dst
}

func jpegDataURL(img image.Image, quality int) (string, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return "", err
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// PhotoThumb 生成最长边约 48px 的缩略图（JPEG data URL）；文件不可读/格式不支持时报错。
func (a *App) PhotoThumb(path string) (string, error) {
	img, err := decodePhoto(path)
	if err != nil {
		return "", err
	}
	return jpegDataURL(scaleMaxSide(img, 48), 80)
}

// PhotoView 缩放至最长边约 1600px（JPEG data URL），供查看浮层使用。
func (a *App) PhotoView(path string) (string, error) {
	img, err := decodePhoto(path)
	if err != nil {
		return "", err
	}
	return jpegDataURL(scaleMaxSide(img, 1600), 85)
}
