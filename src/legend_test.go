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
	js, err := os.ReadFile("frontend/app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, frag := range []string{
		"let showMapLegend = true",
		"if (!showMapLegend || !items.length)",
		"document.getElementById('show-legend').addEventListener('change'",
		"showMapLegend = ev.target.checked",
		"panels.style.top = ''",
	} {
		if !strings.Contains(string(js), frag) {
			t.Errorf("显示图例开关联动缺少片段: %q", frag)
		}
	}
}
