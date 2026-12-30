package main

import (
	"math"
	"testing"

	"trail_map/internal/config"
)

func testTimeCfg() config.TimeConf {
	return config.TimeConf{
		ClimbFactor: 1, DescentFactor: 0.30,
		T1: 1.00, T2: 1.10, T3: 1.30, T4: 1.50,
		EliteFatigue: 0.20, CutoffFatigue: 0.50, MassFatigue: 0.40, ElitePace: 4.0,
	}
}

func almostEq(a, b, eps float64) bool { return math.Abs(a-b) <= eps }

// 手册 CP2 基准：D=9.8、H⁺=384、H⁻=723、Dₜ=4、T2(K=1.10) → E=15.809、E′=16.209
func TestTimeCP2Benchmark(t *testing.T) {
	in := TimeInputs{
		StartMin: 7 * 60, CutoffMin: 480,
		Rows: []TimeSegInput{
			{Name: "CP2", SegKm: 9.8, SegAsc: 384, SegDesc: 723, TechKm: 4, TechLevel: 2},
		},
	}
	calcs, err := calcTimeSegs(testTimeCfg(), in)
	if err != nil {
		t.Fatal(err)
	}
	if !almostEq(calcs[0].e, 15.809, 1e-9) {
		t.Errorf("E 应为 15.809，得到 %v", calcs[0].e)
	}
	if !almostEq(calcs[0].ep, 16.209, 1e-9) {
		t.Errorf("E′ 应为 16.209，得到 %v", calcs[0].ep)
	}
	// 单行时 x = 0.5
	if !almostEq(calcs[0].x, 0.5, 1e-12) {
		t.Errorf("单行 x 应为 0.5，得到 %v", calcs[0].x)
	}
}

// 疲劳系数：x=0.527 时 Fₑ≈1.056、F꜀≈1.139
func TestFatigueFactor(t *testing.T) {
	if v := fatigueFactor(0.20, 0.527); !almostEq(v, 1.056, 5e-4) {
		t.Errorf("Fₑ(0.527) 应≈1.056，得到 %v", v)
	}
	if v := fatigueFactor(0.50, 0.527); !almostEq(v, 1.139, 5e-4) {
		t.Errorf("F꜀(0.527) 应≈1.139，得到 %v", v)
	}
}

// 疲劳进度 x 依赖全程汇总：两段等长时第二段 x=0.75
func TestFatigueProgressCumulative(t *testing.T) {
	in := TimeInputs{
		StartMin: 0, CutoffMin: 100,
		Rows: []TimeSegInput{
			{Name: "A", SegKm: 10, TechLevel: 1},
			{Name: "B", SegKm: 10, TechLevel: 1},
		},
	}
	calcs, err := calcTimeSegs(testTimeCfg(), in)
	if err != nil {
		t.Fatal(err)
	}
	if !almostEq(calcs[0].x, 0.25, 1e-12) || !almostEq(calcs[1].x, 0.75, 1e-12) {
		t.Errorf("x 应为 0.25/0.75，得到 %v/%v", calcs[0].x, calcs[1].x)
	}
}

// 大众疲劳参数默认值（TOML 缺失时继承）
func TestMassFatigueDefault(t *testing.T) {
	if v := config.Default().Time.MassFatigue; !almostEq(v, 0.40, 1e-12) {
		t.Errorf("MassFatigue 默认应为 0.40，得到 %v", v)
	}
}

// 计划组分配：计划总分钟 × Wmᵢ/ΣWm，合计回到总分钟，通过时间由开始时间累计
func TestPlanAllocation(t *testing.T) {
	plan := 300.0
	in := TimeInputs{
		StartMin: 7 * 60, CutoffMin: 480, PlanMin: &plan,
		Rows: []TimeSegInput{
			{Name: "A", SegKm: 10, SegAsc: 300, TechLevel: 1},
			{Name: "B", SegKm: 5, SegDesc: 400, TechKm: 2, TechLevel: 2},
			{Name: "C", SegKm: 15, TechKm: 3, TechLevel: 3},
		},
	}
	calcs, err := calcTimeSegs(testTimeCfg(), in)
	if err != nil {
		t.Fatal(err)
	}
	var sumWm, sumPlan float64
	for _, c := range calcs {
		if !c.hasPlan {
			t.Fatal("填了计划用时应启用计划组")
		}
		sumWm += c.wm
		sumPlan += c.planMin
	}
	for i, c := range calcs {
		want := 300 * c.wm / sumWm
		if !almostEq(c.planMin, want, 1e-9) {
			t.Errorf("行 %d 计划分配比例错误：%v != %v", i, c.planMin, want)
		}
	}
	if !almostEq(sumPlan, 300, 1e-9) {
		t.Errorf("计划分段总和应为 300，得到 %v", sumPlan)
	}
	if !almostEq(calcs[2].cumPlanMin, 300, 1e-9) {
		t.Errorf("末行累计计划应为 300，得到 %v", calcs[2].cumPlanMin)
	}
	// 计划通过时间 = 开始时间 + 累计计划（07:00 + 300min = 12:00）
	if got := clockText(in.StartMin, calcs[2].cumPlanMin); got != "12:00" {
		t.Errorf("末行计划通过时间应为 12:00，得到 %q", got)
	}
}

// 计划为空：计划组不启用，精英/最长组照常计算不报错
func TestPlanEmpty(t *testing.T) {
	in := TimeInputs{
		StartMin: 0, CutoffMin: 480,
		Rows: []TimeSegInput{
			{Name: "A", SegKm: 10, SegAsc: 300, TechLevel: 1},
			{Name: "B", SegKm: 5, SegDesc: 400, TechLevel: 1},
		},
	}
	calcs, err := calcTimeSegs(testTimeCfg(), in)
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range calcs {
		if c.hasPlan {
			t.Errorf("行 %d 未填计划用时不应启用计划组", i)
		}
		if c.eliteMin <= 0 || c.cutMin <= 0 {
			t.Errorf("行 %d 精英/最长组应正常计算：%v/%v", i, c.eliteMin, c.cutMin)
		}
	}
	// PlanMin=0 同样视为不启用
	zero := 0.0
	in.PlanMin = &zero
	calcs2, err := calcTimeSegs(testTimeCfg(), in)
	if err != nil {
		t.Fatal(err)
	}
	if calcs2[0].hasPlan {
		t.Error("计划用时 0 应视为未填写")
	}
}

// 精英组不受计划输入影响：填/不填计划用时，精英结果完全一致
func TestEliteUnaffectedByPlan(t *testing.T) {
	plan := 200.0
	rows := []TimeSegInput{
		{Name: "A", SegKm: 9.8, SegAsc: 384, SegDesc: 723, TechKm: 4, TechLevel: 2},
		{Name: "B", SegKm: 12.3, SegAsc: 500, SegDesc: 200, TechLevel: 1},
	}
	withPlan := TimeInputs{StartMin: 420, CutoffMin: 600, PlanMin: &plan, Rows: rows}
	without := TimeInputs{StartMin: 420, CutoffMin: 600, Rows: rows}
	c1, err := calcTimeSegs(testTimeCfg(), withPlan)
	if err != nil {
		t.Fatal(err)
	}
	c2, err := calcTimeSegs(testTimeCfg(), without)
	if err != nil {
		t.Fatal(err)
	}
	for i := range c1 {
		if !almostEq(c1[i].eliteMin, c2[i].eliteMin, 1e-12) ||
			!almostEq(c1[i].cumEliteMin, c2[i].cumEliteMin, 1e-12) {
			t.Errorf("行 %d 精英结果受计划输入影响：%v vs %v", i, c1[i].eliteMin, c2[i].eliteMin)
		}
		// 精英组始终按配置配速
		if !almostEq(c1[i].eliteMin, 4.0*c1[i].we, 1e-9) {
			t.Errorf("行 %d 精英用时应 = elitePace×Wₑ：%v != 4.0×%v", i, c1[i].eliteMin, c1[i].we)
		}
	}
}

// 关门分配：按 W꜀ 比例分配，总和 = 总关门分钟
func TestCutoffAllocation(t *testing.T) {
	in := TimeInputs{
		StartMin: 0, CutoffMin: 1680,
		Rows: []TimeSegInput{
			{Name: "A", SegKm: 10, SegAsc: 300, TechLevel: 1},
			{Name: "B", SegKm: 5, SegDesc: 400, TechLevel: 1},
			{Name: "C", SegKm: 15, TechKm: 3, TechLevel: 3},
		},
	}
	calcs, err := calcTimeSegs(testTimeCfg(), in)
	if err != nil {
		t.Fatal(err)
	}
	var sumWc, sumCut float64
	for _, c := range calcs {
		sumWc += c.wc
		sumCut += c.cutMin
	}
	for i, c := range calcs {
		want := 1680 * c.wc / sumWc
		if !almostEq(c.cutMin, want, 1e-9) {
			t.Errorf("行 %d 关门分配比例错误：%v != %v", i, c.cutMin, want)
		}
	}
	if !almostEq(sumCut, 1680, 1e-9) {
		t.Errorf("关门分段总和应为 1680，得到 %v", sumCut)
	}
	if !almostEq(calcs[len(calcs)-1].cumCutMin, 1680, 1e-9) {
		t.Errorf("末行累计关门应为 1680，得到 %v", calcs[len(calcs)-1].cumCutMin)
	}
}

// 跨午夜「次日」格式化
func TestClockText(t *testing.T) {
	if got := clockText(7*60, 90); got != "08:30" {
		t.Errorf("应 08:30，得到 %q", got)
	}
	if got := clockText(7*60, 60*18); got != "次日 01:00" {
		t.Errorf("跨午夜应为「次日 01:00」，得到 %q", got)
	}
	// 取整仅作用展示：0.5 分钟 rounds to 1
	if got := clockText(0, 0.5); got != "00:01" {
		t.Errorf("应为 00:01，得到 %q", got)
	}
}

// 取整不累加误差：三段各 0.4 分钟，逐段取整会得 0，累计取整应为 1 分钟
func TestRoundingAccumulatesFractional(t *testing.T) {
	in := TimeInputs{
		StartMin: 7 * 60, CutoffMin: 1.2,
		Rows: []TimeSegInput{
			{Name: "A", SegKm: 1, TechLevel: 1},
			{Name: "B", SegKm: 1, TechLevel: 1},
			{Name: "C", SegKm: 1, TechLevel: 1},
		},
	}
	calcs, err := calcTimeSegs(testTimeCfg(), in)
	if err != nil {
		t.Fatal(err)
	}
	// 疲劳差异使三段不严格均等，但累计应精确回到 1.2
	if !almostEq(calcs[2].cumCutMin, 1.2, 1e-9) {
		t.Fatalf("累计关门应为 1.2，得到 %v", calcs[2].cumCutMin)
	}
	if got := clockText(in.StartMin, calcs[2].cumCutMin); got != "07:01" {
		t.Errorf("末行关门时间应为 07:01（累计取整），得到 %q", got)
	}
	// 若逐段取整再累加：round(0.4)×3=0 → 07:00，与 07:01 区分出实现正确性
	var roundedSum int
	for _, c := range calcs {
		roundedSum += int(math.Round(c.cutMin))
	}
	if roundedSum == int(math.Round(calcs[2].cumCutMin)) {
		t.Skip("本例分段取整与累计取整恰好一致，无法区分")
	}
}

// 全零「起点」展示行剔除不影响计算：含/不含零行的后续行结果完全一致
// （起点行 E′=0，不改变工作量合计与后续行的疲劳进度 x）
func TestZeroStartRowIrrelevant(t *testing.T) {
	base := []TimeSegInput{
		{Name: "CP1", SegKm: 10, SegAsc: 300, TechLevel: 1},
		{Name: "CP2", SegKm: 5, SegDesc: 400, TechKm: 2, TechLevel: 2},
		{Name: "终点", SegKm: 8, SegAsc: 100, SegDesc: 100, TechLevel: 1},
	}
	withZero := TimeInputs{StartMin: 420, CutoffMin: 480,
		Rows: append([]TimeSegInput{{Name: "起点", TechLevel: 1}}, base...)}
	without := TimeInputs{StartMin: 420, CutoffMin: 480, Rows: base}
	c1, err := calcTimeSegs(testTimeCfg(), withZero)
	if err != nil {
		t.Fatal(err)
	}
	c2, err := calcTimeSegs(testTimeCfg(), without)
	if err != nil {
		t.Fatal(err)
	}
	if len(c1) != len(c2)+1 {
		t.Fatalf("行数不符：%d vs %d", len(c1), len(c2))
	}
	for i := range c2 {
		a, b := c1[i+1], c2[i]
		for _, pair := range [][2]float64{
			{a.e, b.e}, {a.ep, b.ep}, {a.x, b.x}, {a.fe, b.fe}, {a.fc, b.fc},
			{a.eliteMin, b.eliteMin}, {a.cutMin, b.cutMin},
			{a.cumEliteMin, b.cumEliteMin}, {a.cumCutMin, b.cumCutMin},
		} {
			if !almostEq(pair[0], pair[1], 1e-12) {
				t.Errorf("行 %d 含/不含零起点行结果不一致：%v vs %v", i, pair[0], pair[1])
			}
		}
	}
}

// 输入校验：技术路段超分段距离 / 非法等级 / 关门时长非正
func TestTimeValidation(t *testing.T) {
	base := TimeInputs{StartMin: 0, CutoffMin: 100, Rows: []TimeSegInput{{Name: "A", SegKm: 5, TechKm: 6, TechLevel: 1}}}
	if _, err := calcTimeSegs(testTimeCfg(), base); err == nil {
		t.Error("技术路段 > 分段距离应报错")
	}
	base.Rows[0].TechKm = 2
	base.Rows[0].TechLevel = 5
	if _, err := calcTimeSegs(testTimeCfg(), base); err == nil {
		t.Error("技术等级 5 应报错")
	}
	base.Rows[0].TechLevel = 1
	base.CutoffMin = 0
	if _, err := calcTimeSegs(testTimeCfg(), base); err == nil {
		t.Error("关门时长 0 应报错")
	}
}

// T3=1.30 / T4=1.50 以用户指定值为准（与手册默认不同）
func TestUserSpecifiedTechFactors(t *testing.T) {
	in := TimeInputs{
		StartMin: 0, CutoffMin: 100,
		Rows: []TimeSegInput{
			{Name: "T3", SegKm: 10, TechKm: 2, TechLevel: 3},
			{Name: "T4", SegKm: 10, TechKm: 2, TechLevel: 4},
		},
	}
	calcs, err := calcTimeSegs(testTimeCfg(), in)
	if err != nil {
		t.Fatal(err)
	}
	// E=10，E′ = 10 + 2×(1.30−1) = 10.6；E′ = 10 + 2×(1.50−1) = 11.0
	if !almostEq(calcs[0].ep, 10.6, 1e-9) {
		t.Errorf("T3 E′ 应为 10.6，得到 %v", calcs[0].ep)
	}
	if !almostEq(calcs[1].ep, 11.0, 1e-9) {
		t.Errorf("T4 E′ 应为 11.0，得到 %v", calcs[1].ep)
	}
}
