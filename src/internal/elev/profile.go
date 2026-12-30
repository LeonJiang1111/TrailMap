package elev

import "math"

// AnalysisCfg 分析参数（对应 trail_map.toml 的 [analysis] 节）。
type AnalysisCfg struct {
	ResampleM   float64 // 重采样距离（米）
	Interp      string  // bilinear / nearest
	MinClimbM   float64 // 最小有效爬升阈值（米）
	MinDescentM float64 // 最小有效下降阈值（米）
	HysteresisM float64 // 滞回缓冲（米）
}

func DefaultAnalysisCfg() AnalysisCfg {
	return AnalysisCfg{ResampleM: 25, Interp: "bilinear", MinClimbM: 3, MinDescentM: 3, HysteresisM: 5}
}

// haversineM 两点水平距离（米）。
func haversineM(a, b []float64) float64 {
	const R = 6371008.8
	rad := math.Pi / 180
	dLat := (b[1] - a[1]) * rad
	dLon := (b[0] - a[0]) * rad
	s := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(a[1]*rad)*math.Cos(b[1]*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * R * math.Asin(math.Sqrt(s))
}

// Resample 按水平距离等间距重采样折线（含起点，沿轨迹线性插值位置）。
// 返回：重采样点、各点沿原轨迹插值的原始高程（任一端点无高程时为 NaN）、
// 各点在**原始折线**上的累计距离（米）——注意与重采样折线长度不同：
// 山区密集弯道下重采样折线会系统性偏短（切角），剖面距离基准必须用原始线，
// 否则与点位投影的沿线距离错位。
func Resample(coords [][]float64, stepM float64) ([][]float64, []float64, []float64) {
	if len(coords) < 2 || stepM <= 0 {
		eles := make([]float64, len(coords))
		dists := make([]float64, len(coords))
		for i, c := range coords {
			eles[i] = coordEle(c)
			if i > 0 {
				dists[i] = dists[i-1] + haversineM(coords[i-1], c)
			}
		}
		return coords, eles, dists
	}
	out := [][]float64{coords[0]}
	eles := []float64{coordEle(coords[0])}
	dists := []float64{0}
	acc := 0.0      // 自上一个采样点以来的累计距离
	origDist := 0.0 // 原始折线累计距离
	prev := coords[0]
	prevIdx := 0
	for i := 1; i < len(coords); i++ {
		seg := haversineM(prev, coords[i])
		for acc+seg >= stepM {
			// 在 prev→coords[i] 段内取距上一采样点 stepM 的位置
			need := stepM - acc
			t := need / seg
			p := []float64{
				prev[0] + (coords[i][0]-prev[0])*t,
				prev[1] + (coords[i][1]-prev[1])*t,
			}
			out = append(out, p)
			// 原始高程按段内插值（prev 属于 prevIdx 段）
			eles = append(eles, interpEle(coords[prevIdx], coords[i], p))
			dists = append(dists, origDist+need) // 原始线上的位置
			prev = p                             // 从插值点继续
			origDist += need                     // prev 在原始线上的累计距离
			seg = haversineM(prev, coords[i])
			acc = 0
		}
		acc += seg
		origDist += seg
		prev = coords[i]
		prevIdx = i
	}
	// 终点：未落在采样网格上时补上，保证剖面到达轨迹末端
	last := coords[len(coords)-1]
	if haversineM(out[len(out)-1], last) > 1e-9 {
		out = append(out, last)
		eles = append(eles, coordEle(last))
		dists = append(dists, origDist)
	}
	return out, eles, dists
}

func coordEle(c []float64) float64 {
	if len(c) >= 3 {
		return c[2]
	}
	return math.NaN()
}

// interpEle 点 p 在 a→b 段上的插值高程；任一端点无高程返回 NaN。
func interpEle(a, b, p []float64) float64 {
	if len(a) < 3 || len(b) < 3 {
		return math.NaN()
	}
	seg := haversineM(a, b)
	if seg == 0 {
		return a[2]
	}
	t := haversineM(a, p) / seg
	if t > 1 {
		t = 1
	}
	return a[2] + (b[2]-a[2])*t
}

// Profile 重采样剖面分析结果。
type Profile struct {
	Distances  []float64 `json:"distances"` // 沿线 km
	Eles       []float64 `json:"eles"`      // 海拔（米）
	CumAscent  []float64 `json:"cumAscent"`
	CumDescent []float64 `json:"cumDescent"`
	AllInvalid bool      `json:"allInvalid"` // 所有点无任何可用高程
}

// Sample 按插值方式取单点高程。
func (s *Sampler) sampleInterp(lon, lat float64, interp string) (float64, bool, error) {
	if interp == "nearest" {
		return s.sampleNearest(lon, lat)
	}
	return s.Sample(lon, lat)
}

// sampleNearest 最近邻采样（取所在像素中心值）。
func (s *Sampler) sampleNearest(lon, lat float64) (float64, bool, error) {
	n := float64(uint64(1) << zoom)
	px := (lon + 180) / 360 * n * tileSize
	sin := math.Sin(lat * math.Pi / 180)
	py := (0.5 - math.Log((1+sin)/(1-sin))/(4*math.Pi)) * n * tileSize
	tx, ty := int(px/tileSize), int(py/tileSize)
	img, err := s.tile(tx, ty)
	if err != nil || img == nil {
		return 0, false, err
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	fx := px/tileSize - float64(tx)
	fy := py/tileSize - float64(ty)
	x0 := min(max(int(math.Round(fx*float64(w)-0.5)), 0), w-1)
	y0 := min(max(int(math.Round(fy*float64(h)-0.5)), 0), h-1)
	r, g, b, _ := img.At(x0, y0).RGBA()
	return DecodeRGB(uint8(r>>8), uint8(g>>8), uint8(b>>8)), true, nil
}

// BuildProfile 完整管线：重采样 → 高程（useDEM=true 时 DEM 采样、失败回退原始；
// false 时用轨迹原始高程沿段插值，不访问 DEM）→ 前后线性填充 → 滞回滤波累计。
// coords 元素为 [lon, lat] 或 [lon, lat, ele]。
func BuildProfile(coords [][]float64, sampler *Sampler, cfg AnalysisCfg, useDEM bool) *Profile {
	return BuildProfileEx(coords, sampler, cfg, useDEM, true)
}

// BuildProfileEx 同 BuildProfile，filtered=false 时跳过滤波：
// 不重采样，直接在原始坐标点上取高程（useDEM 时 DEM 采样），相邻差值简单累加。
func BuildProfileEx(coords [][]float64, sampler *Sampler, cfg AnalysisCfg, useDEM bool, filtered bool) *Profile {
	if !filtered {
		return naiveProfile(coords, sampler, cfg, useDEM)
	}
	rs, origEles, origDists := Resample(coords, cfg.ResampleM)
	n := len(rs)
	p := &Profile{}

	// 距离（km）：用原始折线累计距离，与点位投影的 alongKm 同基准
	p.Distances = make([]float64, n)
	for i := range rs {
		p.Distances[i] = origDists[i] / 1000
	}

	// 高程
	eles := make([]float64, n)
	valid := make([]bool, n)
	for i, c := range rs {
		if useDEM && sampler != nil {
			if h, ok, err := sampler.sampleInterp(c[0], c[1], cfg.Interp); err == nil && ok {
				eles[i], valid[i] = h, true
				continue
			}
		}
		// 原始高程（沿段插值；useDEM 时作为回退）
		if !math.IsNaN(origEles[i]) {
			eles[i], valid[i] = origEles[i], true
		}
	}

	// 无效点用前后有效值线性插值填充
	fillInvalid(eles, valid)
	allInvalid := true
	for _, v := range valid {
		if v {
			allInvalid = false
			break
		}
	}
	p.AllInvalid = allInvalid
	p.Eles = eles

	// 滞回状态机累计爬升/下降
	p.CumAscent, p.CumDescent = climbStateMachine(eles, cfg)
	return p
}

// fillInvalid 无效点用前后有效值线性插值；全无效则置 0。
func fillInvalid(eles []float64, valid []bool) {
	n := len(eles)
	// 前向找第一个有效
	first := -1
	for i := 0; i < n; i++ {
		if valid[i] {
			first = i
			break
		}
	}
	if first < 0 {
		return // 全无效保持 0
	}
	for i := 0; i < first; i++ {
		eles[i] = eles[first]
	}
	last := first
	for i := first + 1; i < n; i++ {
		if valid[i] {
			if i-last > 1 {
				step := (eles[i] - eles[last]) / float64(i-last)
				for j := last + 1; j < i; j++ {
					eles[j] = eles[last] + step*float64(j-last)
				}
			}
			last = i
		}
	}
	for i := last + 1; i < n; i++ {
		eles[i] = eles[last]
	}
}

// climbStateMachine 滞回 + 最小阈值的状态机滤波，返回逐点累计确认爬升/下降。
// 语义：上行中创新高更新峰值；从峰值回落超过 hysteresis 才确认反转；
// 确认时该段幅度 ≥ minClimb 才计入累计爬升（下降对称）；末尾未反转段同样判定。
func climbStateMachine(eles []float64, cfg AnalysisCfg) ([]float64, []float64) {
	n := len(eles)
	cumA := make([]float64, n)
	cumD := make([]float64, n)
	if n == 0 {
		return cumA, cumD
	}
	climbing := true
	base := eles[0]    // 当前段起点
	extreme := eles[0] // 上行时为峰值，下行时为谷值
	var asc, desc float64
	for i := 1; i < n; i++ {
		e := eles[i]
		if climbing {
			if e > extreme {
				extreme = e
			} else if extreme-e > cfg.HysteresisM {
				// 确认反转为下降
				if extreme-base >= cfg.MinClimbM {
					asc += extreme - base
				}
				climbing = false
				base = extreme
				extreme = e
			}
		} else {
			if e < extreme {
				extreme = e
			} else if e-extreme > cfg.HysteresisM {
				if base-extreme >= cfg.MinDescentM {
					desc += base - extreme
				}
				climbing = true
				base = extreme
				extreme = e
			}
		}
		cumA[i], cumD[i] = asc, desc
	}
	// 末尾未确认段
	if climbing && extreme-base >= cfg.MinClimbM {
		asc += extreme - base
	} else if !climbing && base-extreme >= cfg.MinDescentM {
		desc += base - extreme
	}
	cumA[n-1], cumD[n-1] = asc, desc
	return cumA, cumD
}

// naiveProfile 不重采样不滤波：原始坐标点 + 相邻差值简单累加。
func naiveProfile(coords [][]float64, sampler *Sampler, cfg AnalysisCfg, useDEM bool) *Profile {
	n := len(coords)
	p := &Profile{
		Distances:  make([]float64, n),
		Eles:       make([]float64, n),
		CumAscent:  make([]float64, n),
		CumDescent: make([]float64, n),
	}
	valid := make([]bool, n)
	for i, c := range coords {
		if i > 0 {
			p.Distances[i] = p.Distances[i-1] + haversineM(coords[i-1], c)/1000
		}
		if useDEM && sampler != nil {
			if h, ok, err := sampler.sampleInterp(c[0], c[1], cfg.Interp); err == nil && ok {
				p.Eles[i], valid[i] = h, true
				continue
			}
		}
		if e := coordEle(c); !math.IsNaN(e) {
			p.Eles[i], valid[i] = e, true
		}
	}
	fillInvalid(p.Eles, valid)
	p.AllInvalid = true
	for _, v := range valid {
		if v {
			p.AllInvalid = false
			break
		}
	}
	for i := 1; i < n; i++ {
		d := p.Eles[i] - p.Eles[i-1]
		if d > 0 {
			p.CumAscent[i] = p.CumAscent[i-1] + d
			p.CumDescent[i] = p.CumDescent[i-1]
		} else {
			p.CumAscent[i] = p.CumAscent[i-1]
			p.CumDescent[i] = p.CumDescent[i-1] - d
		}
	}
	return p
}
