package track

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"strings"
)

// ParseKMZ 解压 KMZ：解析 doc.kml（或首个 .kml），并返回 zip 内图片文件内容
// （zip 内路径 → 字节，如 "files/a.jpg"）。KML 中 IconStyle 的 href 已由 parseKML
// 写入 feature properties.photo（值为 zip 内路径或相对/绝对路径，调用方负责释放
// 或解析并改写为可用的绝对路径）。
func ParseKMZ(data []byte) (*FeatureCollection, map[string][]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil, fmt.Errorf("KMZ 解压失败: %w", err)
	}
	var kmlData []byte
	photos := map[string][]byte{}
	for _, f := range zr.File {
		name := strings.ReplaceAll(f.Name, "\\", "/")
		lower := strings.ToLower(name)
		if kmlData == nil && strings.HasSuffix(lower, ".kml") {
			rc, err := f.Open()
			if err != nil {
				continue
			}
			b, err := io.ReadAll(rc)
			rc.Close()
			if err == nil {
				kmlData = b
			}
			continue
		}
		for _, ext := range []string{".jpg", ".jpeg", ".png", ".heic"} {
			if strings.HasSuffix(lower, ext) {
				rc, err := f.Open()
				if err != nil {
					break
				}
				b, err := io.ReadAll(rc)
				rc.Close()
				if err == nil {
					photos[name] = b
				}
				break
			}
		}
	}
	if kmlData == nil {
		return nil, nil, fmt.Errorf("KMZ 中未找到 KML 文档")
	}
	fc, err := Parse(kmlData, "doc.kml")
	if err != nil {
		return nil, nil, err
	}
	return fc, photos, nil
}
