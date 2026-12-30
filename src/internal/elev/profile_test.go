package elev

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"
)

// 已知长度折线：东西向 1km（经度差按纬度换算）
func TestResample(t *testing.T) {
	// 纬度 24°：1km ≈ 0.00984° 经度（111.32*cos24 = 101.7 km/°）
	lat := 24.0
	kmPerDegLng := 111.32 * math.Cos(lat*math.Pi/180)
	dLng := 1.0 / kmPerDegLng // 1km
	coords := [][]float64{{112.0, lat}, {112.0 + dLng, lat}}
	out, outEles, outDists := Resample(coords, 25)
	// 1000m / 25m ≈ 40 段（浮点误差下 40 或 41 点均可）
	if len(out) != 40 && len(out) != 41 {
		t.Fatalf("期望 40~41 点, 得到 %d", len(out))
	}
	// 点间距误差 <1%（最后一段为终点补齐，允许更短）
	for i := 1; i < len(out)-1; i++ {
		d := haversineM(out[i-1], out[i])
		if math.Abs(d-25) > 0.25 {
			t.Errorf("点 %d 间距 %.3f m 超差", i, d)
		}
	}
	_ = outEles
	// 距离基准 = 原始折线累计距离（末点 ≈1000m）
	lastD := outDists[len(outDists)-1]
	if math.Abs(lastD-1000) > 10 {
		t.Errorf("末点原始距离应≈1000m, 得到 %.1f", lastD)
	}
}

// Resample 原始高程插值：带高程的折线，重采样点高程应为段内插值
func TestResampleEle(t *testing.T) {
	lat := 24.0
	coords := [][]float64{{112.0, lat, 100}, {112.01, lat, 300}}
	out, eles, _ := Resample(coords, 25)
	if len(out) != len(eles) {
		t.Fatalf("点与高程数量不符: %d vs %d", len(out), len(eles))
	}
	for i, e := range eles {
		if math.IsNaN(e) || e < 100 || e > 300 {
			t.Errorf("点 %d 高程 %v 超界", i, e)
		}
	}
	// 单调递增
	for i := 1; i < len(eles); i++ {
		if eles[i] < eles[i-1] {
			t.Errorf("插值应单调: %v < %v", eles[i], eles[i-1])
		}
	}
}

func TestClimbStateMachine(t *testing.T) {
	cfg := AnalysisCfg{MinClimbM: 3, MinDescentM: 3, HysteresisM: 5}

	// [0,10,8,20]：8 的回落 2m 在滞回内不反转 → 总爬升 20
	cumA, cumD := climbStateMachine([]float64{0, 10, 8, 20}, cfg)
	if cumA[3] != 20 || cumD[3] != 0 {
		t.Errorf("[0,10,8,20] 期望爬升 20 下降 0, 得到 %v/%v", cumA[3], cumD[3])
	}

	// 2m 噪声过滤: [0,2,0,2,0] → 全 0
	cumA, cumD = climbStateMachine([]float64{0, 2, 0, 2, 0}, cfg)
	if cumA[4] != 0 || cumD[4] != 0 {
		t.Errorf("噪声应过滤, 得到 %v/%v", cumA[4], cumD[4])
	}

	// 假反转（滞回内）: [0,10,7,12] → 爬升 12
	cumA, _ = climbStateMachine([]float64{0, 10, 7, 12}, cfg)
	if cumA[3] != 12 {
		t.Errorf("滞回内假反转不应计入, 得到 %v", cumA[3])
	}

	// 真反转: [0,10,4,10] → 回落 6>5 确认下降段（10-0=10 计入爬升），
	// 谷底 4 后回升 6>5 确认爬升段（4→10 段下降 6 ≥3 计入下降；末段 4→10=6 计入爬升）
	cumA, cumD = climbStateMachine([]float64{0, 10, 4, 10}, cfg)
	if cumA[3] != 16 || cumD[3] != 6 {
		t.Errorf("[0,10,4,10] 期望爬升 16 下降 6, 得到 %v/%v", cumA[3], cumD[3])
	}
}

// 渐变瓦片：bilinear 与 nearest 在像素内部点应给出不同结果。
func TestInterpNearestVsBilinear(t *testing.T) {
	// 左半 0m，右半 100m 的瓦片
	img := image.NewRGBA(image.Rect(0, 0, 256, 256))
	loR, loG, loB := encodeH(0)
	hiR, hiG, hiB := encodeH(100)
	lo := color.RGBA{loR, loG, loB, 255}
	hi := color.RGBA{hiR, hiG, hiB, 255}
	for y := 0; y < 256; y++ {
		for x := 0; x < 256; x++ {
			if x < 128 {
				img.Set(x, y, lo)
			} else {
				img.Set(x, y, hi)
			}
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	tile := buf.Bytes()
	s := NewSampler(func(z, x, y int) ([]byte, error) { return tile, nil })

	// 找一个落在 x=128 边界附近的坐标（像素 x=127.5 处：bilinear 应≈50，nearest 应=0 或 100）
	// z13 瓦片经向宽度 = 360/8192°；像素宽 = 瓦片宽/256
	// 目标瓦片: 经度 112.089 → 直接在该瓦片内选像素边界点
	n := float64(uint64(1) << 13)
	px := (112.089 + 180) / 360 * n * 256
	// 把采样点挪到像素边界 x+0.5 处
	tileX := int(px / 256)
	fx := px/256 - float64(tileX)
	targetPxX := (float64(tileX) + 127.5/256) * 256
	lon := targetPxX/(n*256)*360 - 180 + (0.5/256/256)*(360/n/256)*0 + (fx - fx)
	lon = (float64(tileX)*256+127.5)/(n*256)*360 - 180
	lat := 24.573

	bi, ok1, _ := s.Sample(lon, lat)
	ne, ok2, _ := s.sampleInterp(lon, lat, "nearest")
	if !ok1 || !ok2 {
		t.Fatal("采样失败")
	}
	if math.Abs(bi-50) > 1 {
		t.Errorf("边界中点 bilinear 应≈50, 得到 %.3f", bi)
	}
	if math.Abs(ne) > 1e-6 && math.Abs(ne-100) > 1e-6 {
		t.Errorf("nearest 应为 0 或 100, 得到 %.6f", ne)
	}
	if math.Abs(bi-ne) < 1 {
		t.Errorf("边界处两种方式应不同: bilinear=%.3f nearest=%.3f", bi, ne)
	}
}

// encodeH 把高程编码为 terrain-rgb 颜色。
func encodeH(h float64) (r, g, b uint8) {
	v := int((h + 10000) * 10)
	return uint8(v >> 16), uint8(v >> 8 & 0xff), uint8(v & 0xff)
}

func TestBuildProfileFallback(t *testing.T) {
	// 无 DEM（采样全失败）回退原始高程
	coords := [][]float64{{112.0, 24.0, 100}, {112.005, 24.0, 200}}
	s := NewSampler(func(z, x, y int) ([]byte, error) { return nil, nil })
	p := BuildProfile(coords, s, DefaultAnalysisCfg(), true)
	if p.AllInvalid {
		t.Fatal("应回退原始高程，不应 AllInvalid")
	}
	if p.Eles[0] != 100 {
		t.Errorf("首点应为原始 100, 得到 %v", p.Eles[0])
	}
	if p.CumAscent[len(p.CumAscent)-1] <= 0 {
		t.Errorf("应有爬升, 得到 %v", p.CumAscent)
	}

	// 原始也无高程 → AllInvalid
	coords2 := [][]float64{{112.0, 24.0}, {112.005, 24.0}}
	p2 := BuildProfile(coords2, s, DefaultAnalysisCfg(), true)
	if !p2.AllInvalid {
		t.Error("无任何高程应 AllInvalid")
	}
}

// 原始高程模式：nil sampler（不访问 DEM），海拔=原轨迹插值
func TestBuildProfileOriginalMode(t *testing.T) {
	lat := 24.0
	coords := [][]float64{{112.0, lat, 0}, {112.01, lat, 100}}
	p := BuildProfile(coords, nil, DefaultAnalysisCfg(), false)
	if p.AllInvalid {
		t.Fatal("有原始高程不应 AllInvalid")
	}
	if p.Eles[0] != 0 || p.Eles[len(p.Eles)-1] != 100 {
		t.Errorf("端点高程错误: %v/%v", p.Eles[0], p.Eles[len(p.Eles)-1])
	}
	last := p.CumAscent[len(p.CumAscent)-1]
	if last != 100 {
		t.Errorf("原始模式爬升应为 100, 得到 %v", last)
	}

	// 无第三元素 → AllInvalid（严格不回退 DEM）
	coords2 := [][]float64{{112.0, lat}, {112.01, lat}}
	p2 := BuildProfile(coords2, nil, DefaultAnalysisCfg(), false)
	if !p2.AllInvalid {
		t.Error("无原始高程应 AllInvalid")
	}
}

// 恒值坏高程按原样使用（15K 的 28799 场景）
func TestBuildProfileOriginalConst(t *testing.T) {
	lat := 24.0
	coords := [][]float64{{112.0, lat, 28799}, {112.01, lat, 28799}}
	p := BuildProfile(coords, nil, DefaultAnalysisCfg(), false)
	if p.AllInvalid {
		t.Fatal("恒值也是数据")
	}
	if p.CumAscent[len(p.CumAscent)-1] != 0 || p.CumDescent[len(p.CumDescent)-1] != 0 {
		t.Errorf("恒值高程爬升/下降应为 0, 得到 %v/%v",
			p.CumAscent[len(p.CumAscent)-1], p.CumDescent[len(p.CumDescent)-1])
	}
}

// 分段差值映射语义：cumAscent/cumDescent 单调不减，且任意两点间差值非负，
// 末值等于状态机总量（对应前端「分段=累计差」的映射逻辑）。
func TestCumMonotonicAndSegmentMapping(t *testing.T) {
	lat := 24.0
	coords := [][]float64{
		{112.0, lat, 0}, {112.002, lat, 50}, {112.004, lat, 30}, {112.006, lat, 80}, {112.008, lat, 60},
	}
	p := BuildProfile(coords, nil, DefaultAnalysisCfg(), false)
	n := len(p.Distances)
	if n < 2 {
		t.Fatal("剖面点过少")
	}
	for i := 1; i < n; i++ {
		if p.CumAscent[i] < p.CumAscent[i-1] || p.CumDescent[i] < p.CumDescent[i-1] {
			t.Fatalf("点 %d 累计值非单调: %v/%v", i, p.CumAscent, p.CumDescent)
		}
	}
	// 任选两点：差值 = 状态机在该区间的确认量（非负）
	for _, pair := range [][2]int{{0, n - 1}, {1, n - 2}} {
		d := p.CumAscent[pair[1]] - p.CumAscent[pair[0]]
		if d < 0 {
			t.Errorf("区间 %v 爬升差值为负: %v", pair, d)
		}
	}
	// 末值 = 滤波后总量（0→50→30→80→60 两个确认爬升段 ≈100，
	// 重采样网格未必恰好落在峰/谷点，允许插值损耗）
	end := p.CumAscent[n-1]
	if end < 90 || end > 100 {
		t.Errorf("末值爬升应约 90~100, 得到 %.0f", end)
	}
}

// 2×2 组合：useDEM × filtered 的数值正确性。
// 轨迹高程 [0,2,0,2,10]（含 2m 噪声），DEM 瓦片恒 500m。
func TestBuildProfileExCombos(t *testing.T) {
	lat := 24.0
	eles := []float64{0, 2, 0, 2, 10}
	coords := make([][]float64, len(eles))
	for i, e := range eles {
		coords[i] = []float64{112.0 + float64(i)*0.001, lat, e}
	}
	s := NewSampler(func(z, x, y int) ([]byte, error) {
		return encodeHConst(500), nil
	})
	cfg := DefaultAnalysisCfg()

	end := func(p *Profile) (float64, float64) {
		return p.CumAscent[len(p.CumAscent)-1], p.CumDescent[len(p.CumDescent)-1]
	}

	// 原始+滤波：2m 噪声被过滤 → asc=10 desc=0
	a, d := end(BuildProfileEx(coords, nil, cfg, false, true))
	if a != 10 || d != 0 {
		t.Errorf("原始+滤波应为 10/0, 得到 %.0f/%.0f", a, d)
	}
	// 原始+简单累加：+2,-2,+2,+8 → asc=12 desc=2
	a, d = end(BuildProfileEx(coords, nil, cfg, false, false))
	if a != 12 || d != 2 {
		t.Errorf("原始+简单应为 12/2, 得到 %.0f/%.0f", a, d)
	}
	// DEM+滤波：恒 500 → 0/0（容差抗浮点噪声）
	a, d = end(BuildProfileEx(coords, s, cfg, true, true))
	if math.Abs(a) > 1e-6 || math.Abs(d) > 1e-6 {
		t.Errorf("DEM+滤波应为 0/0, 得到 %.6f/%.6f", a, d)
	}
	// DEM+简单累加：恒 500 → 0/0
	a, d = end(BuildProfileEx(coords, s, cfg, true, false))
	if math.Abs(a) > 1e-6 || math.Abs(d) > 1e-6 {
		t.Errorf("DEM+简单应为 0/0, 得到 %.6f/%.6f", a, d)
	}
	// DEM 模式的剖面点应为 500
	p := BuildProfileEx(coords, s, cfg, true, true)
	if math.Abs(p.Eles[0]-500) > 1e-6 {
		t.Errorf("DEM 模式海拔应为 500, 得到 %.6f", p.Eles[0])
	}
}

// encodeHConst 返回恒定高程瓦片字节。
func encodeHConst(h float64) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 256, 256))
	r, g, b := encodeH(h)
	for i := range img.Pix {
		img.Pix[i] = []byte{r, g, b, 255}[i%4]
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return buf.Bytes()
}
