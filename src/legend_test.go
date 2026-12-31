package main

import (
	"os"
	"strings"
	"testing"
)

func TestMapLegendToggleWiring(t *testing.T) {
	html, err := os.ReadFile("frontend/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(html), `id="show-legend" checked`) {
		t.Error("顶栏缺少默认勾选的显示图例复选框")
	}
	if strings.Contains(string(html), "仅影响屏幕显示，不影响导出图片") {
		t.Error("显示图例开关提示不应再声明导出图片不受影响")
	}
	js, err := os.ReadFile("frontend/app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, frag := range []string{
		"let showMapLegend = true",
		"if (!showMapLegend || !items.length)",
		"document.getElementById('show-legend').addEventListener('change'",
		"showMapLegend = ev.target.checked",
		"if (!showMapLegend || !items.length) return null;",
		"const target = Math.min(760, Math.max(240, plan.w * 0.2))",
		"const scale = Math.max(0.45, Math.min(3.2, target / (legendW * dpr)))",
		"panels.style.top = ''",
	} {
		if !strings.Contains(string(js), frag) {
			t.Errorf("显示图例开关联动缺少片段: %q", frag)
		}
	}
}
