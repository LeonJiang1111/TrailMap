package main

import (
	"encoding/json"
	"fmt"
	"math"

	"trail_map/internal/config"

	"github.com/xuri/excelize/v2"
)

// ---------- 用时分析（V1 时间计算模型） ----------
// 五步计算链（每行 = 一个 CP 分段）：
//  1. 基础等效距离 E = D + climbFactor×H⁺/100 + c_d×H⁻/100
//  2. 技术加权 E′ = E + Dₜ×(K−1)（仅标记的技术路段）
//  3. 疲劳系数 F = 1 + a×x²，x =（前序累计 E′ + 当前段 E′×0.5）/ 全程 E′ 合计
//  4. 精英组：精英用时 = elitePace × E′×Fₑ（始终按配置配速，不受计划输入影响）
//  5. 最长组：最长用时 = 总关门分钟 × W꜀ᵢ/ΣW꜀（W꜀ = E′×F꜀）
//  6. 计划组（填了计划总用时才计算）：计划用时 = 计划总分钟 × Wmᵢ/ΣWm（Wm = E′×F_m，F_m 用大众疲劳参数）
// 内部保留小数分钟累加，仅展示取整。

// TimeSegInput 一个 CP 分段的输入（点位行或「终点」行）。
type TimeSegInput struct {
	Name      string  `json:"name"`
	SegKm     float64 `json:"segKm"`
	SegAsc    float64 `json:"segAsc"`
	SegDesc   float64 `json:"segDesc"`
	TechKm    float64 `json:"techKm"`    // 技术路段距离，0 ≤ Dₜ ≤ SegKm
	TechLevel int     `json:"techLevel"` // 1–4
}

// TimeInputs 全局输入：开始时间（分钟）/ 计划用时（可空）/ 总关门分钟。
type TimeInputs struct {
	StartMin  int            `json:"startMin"` // 比赛开始时间（0–1439）
	PlanMin   *float64       `json:"planMin"`  // 计划用时（分钟，大众组总目标），nil/≤0=不计算计划组
	CutoffMin float64        `json:"cutoffMin"`
	Rows      []TimeSegInput `json:"rows"`
}

// TimeResultRow 计算后的一行（含展示用时钟字符串）。
type TimeResultRow struct {
	Name        string   `json:"name"`
	SegKm       float64  `json:"segKm"`
	Equiv       float64  `json:"equiv"` // 基础等效距离 E（未含技术加权）
	SegAsc      float64  `json:"segAsc"`
	SegDesc     float64  `json:"segDesc"`
	TechKm      float64  `json:"techKm"`
	TechLevel   int      `json:"techLevel"`
	EliteMin    float64  `json:"eliteMin"`    // 精英分段用时（小数分钟）
	CutoffMin   float64  `json:"cutoffMin"`   // 最长分段用时（小数分钟）
	EliteClock  string   `json:"eliteClock"`  // 精英通过 "HH:MM" / "次日 HH:MM"
	CutoffClock string   `json:"cutoffClock"` // 最晚通过，同上
	PlanMin     *float64 `json:"planMin"`     // 计划分段用时；未填计划用时为 null
	PlanClock   string   `json:"planClock"`   // 计划通过；未填计划用时为空串
}

// timeSegCalc 内部中间量（单测用）。
type timeSegCalc struct {
	e, ep, x    float64
	fe, fc, fm  float64
	we, wc, wm  float64
	eliteMin    float64
	cutMin      float64
	planMin     float64 // 仅计划组启用时有意义
	hasPlan     bool
	cumEliteMin float64
	cumCutMin   float64
	cumPlanMin  float64
}

func techK(cfg config.TimeConf, level int) (float64, error) {
	switch level {
	case 1:
		return cfg.T1, nil
	case 2:
		return cfg.T2, nil
	case 3:
		return cfg.T3, nil
	case 4:
		return cfg.T4, nil
	}
	return 0, fmt.Errorf("技术等级须为 1–4，得到 %d", level)
}

func fatigueFactor(a, x float64) float64 { return 1 + a*x*x }

// clockText 开始时间 + 累计小数分钟 → 钟表字符串（跨午夜标「次日」，仅展示取整）。
func clockText(startMin int, cumMin float64) string {
	total := startMin + int(math.Round(cumMin))
	day := total / 1440
	rem := total % 1440
	if rem < 0 {
		rem += 1440
		day--
	}
	t := fmt.Sprintf("%02d:%02d", rem/60, rem%60)
	switch {
	case day <= 0:
		return t
	case day == 1:
		return "次日 " + t
	default:
		return fmt.Sprintf("第%d天 %s", day+1, t)
	}
}

// calcTimeSegs 核心计算（纯函数，返回全部中间量）。
func calcTimeSegs(cfg config.TimeConf, in TimeInputs) ([]timeSegCalc, error) {
	if len(in.Rows) == 0 {
		return nil, fmt.Errorf("没有可计算的分段数据")
	}
	if in.CutoffMin <= 0 {
		return nil, fmt.Errorf("比赛总关门时长必须为正数")
	}
	type prep struct {
		e, ep float64
	}
	ps := make([]prep, len(in.Rows))
	var totalEp float64
	for i, r := range in.Rows {
		if r.TechKm < 0 || r.TechKm > r.SegKm+1e-9 {
			return nil, fmt.Errorf("第 %d 行「%s」技术路段距离须为 0–%.1f 公里", i+1, r.Name, r.SegKm)
		}
		k, err := techK(cfg, r.TechLevel)
		if err != nil {
			return nil, err
		}
		e := r.SegKm + cfg.ClimbFactor*r.SegAsc/100 + cfg.DescentFactor*r.SegDesc/100
		ep := e + r.TechKm*(k-1)
		ps[i] = prep{e, ep}
		totalEp += ep
	}
	if totalEp <= 0 {
		return nil, fmt.Errorf("全程等效距离为 0，无法计算")
	}
	out := make([]timeSegCalc, len(in.Rows))
	var cumEp, sumWe, sumWc, sumWm float64
	for i := range in.Rows {
		x := (cumEp + ps[i].ep*0.5) / totalEp
		fe := fatigueFactor(cfg.EliteFatigue, x)
		fc := fatigueFactor(cfg.CutoffFatigue, x)
		fm := fatigueFactor(cfg.MassFatigue, x)
		out[i].e, out[i].ep, out[i].x = ps[i].e, ps[i].ep, x
		out[i].fe, out[i].fc, out[i].fm = fe, fc, fm
		out[i].we = ps[i].ep * fe
		out[i].wc = ps[i].ep * fc
		out[i].wm = ps[i].ep * fm
		sumWe += out[i].we
		sumWc += out[i].wc
		sumWm += out[i].wm
		cumEp += ps[i].ep
	}
	// 精英组：始终按配置精英配速（不再被计划输入反算）
	pe := cfg.ElitePace
	hasPlan := in.PlanMin != nil && *in.PlanMin > 0
	var cumE, cumC, cumP float64
	for i := range out {
		out[i].eliteMin = pe * out[i].we
		out[i].cutMin = in.CutoffMin * out[i].wc / sumWc
		if hasPlan {
			out[i].hasPlan = true
			out[i].planMin = *in.PlanMin * out[i].wm / sumWm
			cumP += out[i].planMin
			out[i].cumPlanMin = cumP
		}
		cumE += out[i].eliteMin
		cumC += out[i].cutMin
		out[i].cumEliteMin = cumE
		out[i].cumCutMin = cumC
	}
	return out, nil
}

// ComputeTimeAnalysis 绑定：rowsJSON=TimeInputs（含分段与技术标记），用当前配置参数。
// 返回 []TimeResultRow JSON。
func (a *App) ComputeTimeAnalysis(inputsJSON string) (string, error) {
	var in TimeInputs
	if err := json.Unmarshal([]byte(inputsJSON), &in); err != nil {
		return "", fmt.Errorf("用时分析输入解析失败: %w", err)
	}
	cfg := a.cfg.Clone().Time
	calcs, err := calcTimeSegs(cfg, in)
	if err != nil {
		return "", err
	}
	rows := make([]TimeResultRow, len(in.Rows))
	for i, c := range calcs {
		row := TimeResultRow{
			Name:        in.Rows[i].Name,
			SegKm:       in.Rows[i].SegKm,
			Equiv:       math.Round(c.e*100) / 100,
			SegAsc:      in.Rows[i].SegAsc,
			SegDesc:     in.Rows[i].SegDesc,
			TechKm:      in.Rows[i].TechKm,
			TechLevel:   in.Rows[i].TechLevel,
			EliteMin:    c.eliteMin,
			CutoffMin:   c.cutMin,
			EliteClock:  clockText(in.StartMin, c.cumEliteMin),
			CutoffClock: clockText(in.StartMin, c.cumCutMin),
		}
		if c.hasPlan {
			pm := c.planMin
			row.PlanMin = &pm
			row.PlanClock = clockText(in.StartMin, c.cumPlanMin)
		}
		rows[i] = row
	}
	out, err := json.Marshal(rows)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

var timeHeader = []string{"点位", "分段距离(公里)", "等效距离(公里)", "分段爬升(米)", "分段下降(米)", "技术路段(公里)", "技术难度", "精英用时", "最长用时", "计划用时", "精英通过", "最晚通过", "计划通过"}

// BuildTimeSheet 生成用时分析 sheet：表头（13 列）+ 展示行（字符串）+ 合并说明行。
func BuildTimeSheet(f *excelize.File, rows [][]string) error {
	sheet := f.GetSheetName(0)
	for i, h := range timeHeader {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		if err := f.SetCellStr(sheet, cell, h); err != nil {
			return err
		}
	}
	for r, row := range rows {
		for c, v := range row {
			cell, _ := excelize.CoordinatesToCellName(c+1, r+2)
			if err := f.SetCellStr(sheet, cell, v); err != nil {
				return err
			}
		}
	}
	disclaimerRow := len(rows) + 3
	lastCol, _ := excelize.ColumnNumberToName(len(timeHeader))
	wrapStyle, err := f.NewStyle(&excelize.Style{
		Alignment: &excelize.Alignment{WrapText: true, Vertical: "top"},
	})
	if err != nil {
		return err
	}
	if err := f.SetCellStr(sheet, fmt.Sprintf("A%d", disclaimerRow), analysisDisclaimer()); err != nil {
		return err
	}
	if err := f.MergeCell(sheet, fmt.Sprintf("A%d", disclaimerRow), fmt.Sprintf("%s%d", lastCol, disclaimerRow)); err != nil {
		return err
	}
	if err := f.SetCellStyle(sheet, fmt.Sprintf("A%d", disclaimerRow), fmt.Sprintf("%s%d", lastCol, disclaimerRow), wrapStyle); err != nil {
		return err
	}
	return f.SetRowHeight(sheet, disclaimerRow, 72)
}

// ExportTimeAnalysis 绑定：rowsJSON = [][]string（与弹窗表格一致的 13 列展示文本）。
func (a *App) ExportTimeAnalysis(name string, rowsJSON string) (string, error) {
	var rows [][]string
	if err := json.Unmarshal([]byte(rowsJSON), &rows); err != nil {
		return "", fmt.Errorf("用时分析数据解析失败: %w", err)
	}
	f := excelize.NewFile()
	defer f.Close()
	if err := BuildTimeSheet(f, rows); err != nil {
		return "", err
	}
	path, err := saveExcelDialog(name, "导出用时分析", "-用时分析.xlsx", f)
	if err != nil {
		return "", err
	}
	return path, nil
}
