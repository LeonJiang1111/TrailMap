package elev

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

func TestDecodeRGB(t *testing.T) {
	// h=0 → (h+10000)/0.1 = 100000 → R=1,G=134,B=160
	if h := DecodeRGB(1, 134, 160); h != 0 {
		t.Errorf("DecodeRGB(1,134,160) = %v, 期望 0", h)
	}
	// h=8848（珠峰量级）: v=188480 → R=2,G=224,B=64
	if h := DecodeRGB(2, 224, 64); h != 8848 {
		t.Errorf("DecodeRGB(2,224,64) = %v, 期望 8848", h)
	}
	// 海平面以下: h=-100 → v=99000 → R=1,G=130,B=184
	if h := DecodeRGB(1, 130, 184); h != -100 {
		t.Errorf("DecodeRGB(1,130,184) = %v, 期望 -100", h)
	}
}

// makeDemTile 构造一张 256x256 全为等值高程的 PNG。
func makeDemTile(t *testing.T, r, g, b uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 256, 256))
	for i := range img.Pix {
		img.Pix[i] = []byte{r, g, b, 255}[i%4]
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSamplerFetchAndCache(t *testing.T) {
	fetches := 0
	tile := makeDemTile(t, 1, 134, 160) // 高程 0
	s := NewSampler(func(z, x, y int) ([]byte, error) {
		fetches++
		return tile, nil
	})
	// 广东境内点（示例 KML 起点附近）
	for i := 0; i < 100; i++ {
		h, ok, err := s.Sample(112.089+float64(i)*1e-6, 24.573)
		if err != nil || !ok {
			t.Fatalf("采样失败: %v %v", ok, err)
		}
		if h < -1 || h > 1 {
			t.Errorf("等值瓦片采样应≈0, 得到 %v", h)
		}
	}
	if fetches > 2 {
		t.Errorf("LRU 缓存未生效: 100 次近点采样触发了 %d 次取瓦片", fetches)
	}
}

func TestSamplerMissing(t *testing.T) {
	s := NewSampler(func(z, x, y int) ([]byte, error) { return nil, nil })
	if _, ok, err := s.Sample(120.0, 30.0); err != nil || ok {
		t.Errorf("瓦片缺失应 ok=false, 得到 ok=%v err=%v", ok, err)
	}
}
