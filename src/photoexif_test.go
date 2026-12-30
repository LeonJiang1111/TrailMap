package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// 构造最小 EXIF JPEG：SOI + APP1(Exif) + TIFF(GPS IFD)
// latRats/lngRats 各 3 个 [num,den] 有理数（度/分/秒），ref 为方向字母。
func buildExifJPEG(latRef, lngRef byte, latRats, lngRats [3][2]uint32) []byte {
	tiff := &bytes.Buffer{}
	w16 := func(v uint16) { binary.Write(tiff, binary.LittleEndian, v) }
	w32 := func(v uint32) { binary.Write(tiff, binary.LittleEndian, v) }
	tiff.WriteString("II")
	w16(42)
	w32(8) // IFD0 偏移
	// IFD0：1 个条目（GPS IFD 指针）
	w16(1)
	w16(0x8825)
	w16(4) // LONG
	w32(1)
	w32(26) // GPS IFD 偏移 = 8+2+12+4
	w32(0)  // 无下一 IFD
	// GPS IFD：4 个条目
	w16(4)
	entry := func(tag, typ uint16, cnt, val uint32) {
		w16(tag)
		w16(typ)
		w32(cnt)
		w32(val)
	}
	entry(0x0001, 2, 2, uint32(latRef)) // GPSLatitudeRef（内联 ASCII）
	entry(0x0002, 5, 3, 80)             // GPSLatitude → 数据区
	entry(0x0003, 2, 2, uint32(lngRef)) // GPSLongitudeRef
	entry(0x0004, 5, 3, 104)            // GPSLongitude
	w32(0)
	// 数据区（偏移 80 起）：纬度 3 有理数 + 经度 3 有理数
	for _, r := range latRats {
		w32(r[0])
		w32(r[1])
	}
	for _, r := range lngRats {
		w32(r[0])
		w32(r[1])
	}
	t := tiff.Bytes()
	if len(t) > 80 {
		// 数据区必须从偏移 80 开始：26 + 2 + 4*12 + 4 = 80，此处恒等
	}
	out := &bytes.Buffer{}
	out.Write([]byte{0xFF, 0xD8, 0xFF, 0xE1})
	binary.Write(out, binary.BigEndian, uint16(2+6+len(t)))
	out.WriteString("Exif\x00\x00")
	out.Write(t)
	out.Write([]byte{0xFF, 0xD9})
	return out.Bytes()
}

func writeTempPhoto(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0644); err != nil {
		t.Fatal(err)
	}
	return p
}

// 22°20'11.4"N, 111°18'30.6"E → 约 (22.3365, 111.3085)
func TestPhotoGPSParseNE(t *testing.T) {
	jpg := buildExifJPEG('N', 'E',
		[3][2]uint32{{22, 1}, {20, 1}, {114, 10}},
		[3][2]uint32{{111, 1}, {18, 1}, {306, 10}})
	r := photoGPS(writeTempPhoto(t, "起点照片.jpg", jpg))
	if r.Error != "" {
		t.Fatalf("解析失败: %s", r.Error)
	}
	if r.Name != "起点照片" {
		t.Errorf("名称应为去扩展名文件名，得到 %q", r.Name)
	}
	if !almostEq(r.Lat, 22.3365, 1e-3) || !almostEq(r.Lng, 111.3085, 1e-3) {
		t.Errorf("坐标错误: %v, %v", r.Lat, r.Lng)
	}
}

// 南纬西经应为负值
func TestPhotoGPSParseSW(t *testing.T) {
	jpg := buildExifJPEG('S', 'W',
		[3][2]uint32{{33, 1}, {52, 1}, {0, 1}},
		[3][2]uint32{{70, 1}, {40, 1}, {0, 1}})
	r := photoGPS(writeTempPhoto(t, "p2.jpg", jpg))
	if r.Error != "" {
		t.Fatalf("解析失败: %s", r.Error)
	}
	if r.Lat >= 0 || r.Lng >= 0 {
		t.Errorf("S/W 应为负坐标: %v, %v", r.Lat, r.Lng)
	}
	if !almostEq(r.Lat, -(33.0 + 52.0/60.0), 1e-3) {
		t.Errorf("纬度换算错误: %v", r.Lat)
	}
}

// 无 EXIF：纯 JPEG 头
func TestPhotoGPSNoExif(t *testing.T) {
	r := photoGPS(writeTempPhoto(t, "plain.jpg", []byte{0xFF, 0xD8, 0xFF, 0xD9}))
	if r.Error == "" {
		t.Error("无 EXIF 应报错")
	}
}

// (0,0) 视为非法坐标
func TestPhotoGPSZeroCoord(t *testing.T) {
	jpg := buildExifJPEG('N', 'E', [3][2]uint32{{0, 1}, {0, 1}, {0, 1}}, [3][2]uint32{{0, 1}, {0, 1}, {0, 1}})
	r := photoGPS(writeTempPhoto(t, "zero.jpg", jpg))
	if r.Error == "" {
		t.Error("(0,0) 应判为非法坐标")
	}
}

// HEIC 明确不支持；未知扩展名明确不支持
func TestPhotoGPSUnsupported(t *testing.T) {
	r := photoGPS(writeTempPhoto(t, "a.heic", []byte("ftypheic")))
	if r.Error == "" || !contains(r.Error, "HEIC") {
		t.Errorf("HEIC 应明确报不支持: %q", r.Error)
	}
	r2 := photoGPS(writeTempPhoto(t, "a.png", []byte("PNG")))
	if r2.Error == "" || !contains(r2.Error, "不支持") {
		t.Errorf("PNG 应明确报不支持: %q", r2.Error)
	}
}

// 文件不存在
func TestPhotoGPSMissingFile(t *testing.T) {
	r := photoGPS(filepath.Join(t.TempDir(), "nope.jpg"))
	if r.Error == "" {
		t.Error("文件不存在应报错")
	}
}

func contains(s, sub string) bool {
	return bytes.Contains([]byte(s), []byte(sub))
}
