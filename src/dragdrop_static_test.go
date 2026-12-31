package main

import (
	"os"
	"strings"
	"testing"
)

// 防回归：Wails 拖放识别基于 computed style 的 CSS 自定义属性
// --wails-drop-target: drop 与 wails-drop-target-active（无前导 --），
// 不是 HTML class（v1.0.42 曾误用 class 导致拖拽完全无效）。
func TestDragDropStatics(t *testing.T) {
	css, err := os.ReadFile("frontend/style.css")
	if err != nil {
		t.Fatal(err)
	}
	html, err := os.ReadFile("frontend/index.html")
	if err != nil {
		t.Fatal(err)
	}
	cs := string(css)
	hs := string(html)

	// 线路列表 tab 及子元素必须有 drop 属性（Wails 只检查事件 target 的 computed style，不向父级兜底）；
	// 收藏树 tab 不接收拖放（所有 drop 属性声明必须属于 #tab-tracks 规则）
	if !strings.Contains(cs, "--wails-drop-target: drop") {
		t.Error("style.css 缺少 --wails-drop-target: drop 自定义属性")
	}
	if !strings.Contains(cs, "#tab-tracks *") {
		t.Error("style.css 应为线路列表 tab 全部子元素设置 drop 属性（#tab-tracks *）")
	}
	for _, line := range strings.Split(cs, "\n") {
		if strings.Contains(line, "--wails-drop-target:") &&
			!strings.Contains(line, "#tab-tracks") && !strings.Contains(line, "#tab-favs") {
			t.Errorf("--wails-drop-target 只能作用于线路列表/收藏树拖放目标，越界行: %q", line)
		}
	}
	// 收藏树外部复制目标限定：目录行与根空白区（v1.2.0）
	if !strings.Contains(cs, "#tab-favs .fav-dir-row") || !strings.Contains(cs, "#tab-favs #fav-tree") {
		t.Error("style.css 缺少收藏树外部复制目标（目录行/根空白区）的 drop 属性")
	}
	// active class 无前导 --
	if !strings.Contains(cs, ".wails-drop-target-active") {
		t.Error("style.css 缺少 .wails-drop-target-active 选择器")
	}
	if strings.Contains(cs, ".--wails-drop-target-active") {
		t.Error("active class 误用了前导 --（应为 wails-drop-target-active）")
	}
	// HTML 不得把识别属性当 class 用
	if strings.Contains(hs, `class="--wails-drop-target"`) {
		t.Error("index.html 误将 --wails-drop-target 用作 HTML class")
	}
	if strings.Contains(hs, "--wails-drop-target-active") {
		t.Error("index.html 误用了前导 -- 的 active class")
	}
	// 地图与顶栏不得带 drop 属性（只读片段，不允许出现针对它们的选择器）
	for _, sel := range []string{"#map {", "#topbar {", "header {"} {
		if i := strings.Index(cs, sel); i >= 0 {
			end := strings.Index(cs[i:], "}")
			if end > 0 && strings.Contains(cs[i:i+end], "--wails-drop-target") {
				t.Errorf("%s 不得设置 --wails-drop-target", sel)
			}
		}
	}
	// v3：窗口选项必须开启 EnableFileDrop，且主程序订阅 WindowFilesDropped 并转发给前端
	mg, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	m := string(mg)
	if !strings.Contains(m, "EnableFileDrop: true") {
		t.Error("main.go 窗口选项缺少 EnableFileDrop: true")
	}
	if !strings.Contains(m, "WindowFilesDropped") || !strings.Contains(m, "DroppedFiles()") {
		t.Error("main.go 应订阅 WindowFilesDropped 并取 DroppedFiles 转发前端")
	}
	// v3 用 data-file-drop-target 标记拖放目标（替代 v2 的 DragAndDrop/DisableWebViewDrop）
	br, err := os.ReadFile("frontend/v3-bridge.js")
	if err != nil {
		t.Fatal(err)
	}
	b := string(br)
	if !strings.Contains(b, "data-file-drop-target") {
		t.Error("v3-bridge.js 应给拖放目标标记 data-file-drop-target")
	}
	if !strings.Contains(b, "trail:file-drop") || !strings.Contains(b, "OnFileDrop") {
		t.Error("v3-bridge.js 应把 trail:file-drop 事件适配为 window.runtime.OnFileDrop")
	}
	// v3 的 Events.On 回调收到的是 WailsEvent 对象，数据在 event.data；
	// 直接读 payload.files 会永远为空，拖放静默失效（0.23.8 回归修复）
	if !strings.Contains(b, "event.data") || strings.Contains(b, "(payload) => {\n  const files = (payload && payload.files)") {
		t.Error("v3-bridge.js 必须从 event.data 取 files（v3 事件回调不等于数据本身）")
	}
	if !strings.Contains(b, "window.go.main.App") {
		t.Error("v3-bridge.js 应注入 window.go.main.App 兼容层")
	}
	// 拖放链路保留：OnFileDrop(..., true) 与 LoadTrackPaths 绑定
	appjs, err := os.ReadFile("frontend/app.js")
	if err != nil {
		t.Fatal(err)
	}
	a := string(appjs)
	if !strings.Contains(a, "OnFileDrop(") || !strings.Contains(a, "LoadTrackPaths") {
		t.Error("app.js 拖放链路不完整（OnFileDrop / LoadTrackPaths）")
	}
	// drop 后必须显式清除 Wails 拖放高亮（v1.0.43 实测成功加载后高亮残留）：
	// 回调开始清一次 + finally 再清，且只清 wails-drop-target-active（不动轨迹条目 selected）
	if !strings.Contains(a, "clearDropTargetActive") {
		t.Error("app.js 缺少 clearDropTargetActive 清理")
	}
	if !strings.Contains(a, ".finally(clearDropTargetActive)") {
		t.Error("app.js 拖放回调缺少 finally 清理（异步失败时会残留高亮）")
	}
	if strings.Contains(a, "classList.remove('selected')") || strings.Contains(a, `classList.remove("selected")`) {
		t.Error("clearDropTargetActive 不得影响轨迹条目 selected 选中样式")
	}
	// v1.1.1 回归：display:flex 覆盖 hidden UA 样式导致两 tab 同时显示
	if !strings.Contains(cs, "#tab-tracks[hidden]") || !strings.Contains(cs, "#tab-favs[hidden]") {
		t.Error("style.css 缺少 #tab-tracks/#tab-favs 的 [hidden] display:none 规则")
	}
	// 来源标记随分组创建写入（v1.1.1 起收藏来源须即时反映在 ☆ 状态上）
	if !strings.Contains(a, "sourceFavorite: opts.sourceFavorite || null") {
		t.Error("app.js 分组创建缺少 sourceFavorite 来源标记")
	}
	// ⭐ emoji 收藏图标（v1.3.1），子线显示名去文件名前缀（entry.name 保留完整标识）
	for _, frag := range []string{"fav.type = 'button'", "preventDefault()", "stopPropagation()", "fav.textContent = '⭐'", "aria-label"} {
		if !strings.Contains(a, frag) {
			t.Errorf("app.js 收藏按钮缺少片段: %q", frag)
		}
	}
	if strings.Contains(a, "fav.textContent = favPath ? '★' : '☆'") {
		t.Error("不应再使用文本 ☆/★ 收藏图标")
	}
	if !strings.Contains(a, "childDisplayName") || !strings.Contains(a, "g.name + ':'") {
		t.Error("子线列表显示名应去除原始文件名前缀（childDisplayName）")
	}
	// v1.2.0 收藏目录管理链路：新建/移动/复制/删除/确认弹窗/唯一 OnFileDrop 路由
	for _, frag := range []string{
		"CreateFavDir", "MoveFavEntry", "CopyIntoFavorites", "DeleteFavFile", "DeleteFavDir",
		"handleFileDrop", "data-fav-dir", "fav-newdir-modal", "fav-confirm-modal",
		"moveFavoriteFile", "deleteFavoriteFile", "deleteFavoriteDir",
	} {
		if !strings.Contains(a, frag) && !strings.Contains(hs, frag) {
			t.Errorf("收藏目录管理链路缺少片段: %q", frag)
		}
	}
	// v1.2.3 回归：内部移动为 Pointer Events（HTML5/native DnD 在 WKWebView/WebView2 不可靠）；
	// 禁止回退 row.draggable / 内部 HTML5 drop / 时间窗守卫
	for _, bad := range []string{
		"row.draggable = true", "FAV_DRAG_MIME", "favInternalDragActive",
		"markFavInternalDrag", "isFavDragEvent", "favDragRel", "initFavRootDrop",
		"addEventListener('dragstart'", "addEventListener('dragend'",
	} {
		if strings.Contains(a, bad) {
			t.Errorf("app.js 不得回退 HTML5 内部拖放: %q", bad)
		}
	}
	for _, frag := range []string{
		"favPointerDown", "pointermove", "pointerup", "pointercancel", "lostpointercapture",
		"setPointerCapture", "elementFromPoint", "moveFavoriteFile",
	} {
		if !strings.Contains(a, frag) {
			t.Errorf("app.js 缺少 Pointer Events 内部移动片段: %q", frag)
		}
	}
	// handleFileDrop 只处理外部文件（保留绝对路径过滤），不再有内部守卫
	if strings.Contains(a, "isFavInternalDrag") {
		t.Error("Pointer Events 不触发 Wails 文件 drop，不应保留内部守卫")
	}
	if !strings.Contains(a, "p.startsWith('/')") {
		t.Error("handleFileDrop 应保留绝对路径过滤")
	}
	// v1.3.0 文件分组/文件级收藏/会话缓存链路
	for _, frag := range []string{
		"addFileGroup", "groupEntries", "pinChildrenConfig", "togglePinGroup", "syncSessionGroup",
		"SaveFavoriteFile", "LoadSession",
		"group-row", "group-children", "renderTrackRow",
	} {
		if !strings.Contains(a, frag) && !strings.Contains(hs, frag) {
			t.Errorf("v1.3.0 分组链路缺少片段: %q", frag)
		}
	}
	// v1.12.0：启动不再扫描数据目录预载轨迹（只走 LoadSession 会话恢复）
	if strings.Contains(a, "LoadStartupTracks") || strings.Contains(a, "LoadTracksFromDir") {
		t.Error("前端启动不应再调用目录轨迹扫描（LoadStartupTracks/LoadTracksFromDir）")
	}
	ag0, err := os.ReadFile("app.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(ag0), "func (a *App) LoadTracksFromDir(") {
		t.Error("app.go 应删除 LoadTracksFromDir（启动目录扫描已移除）")
	}
	pinsSrc, err := os.ReadFile("pins.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(pinsSrc), "func (a *App) LoadStartupTracks(") {
		t.Error("pins.go 应删除 LoadStartupTracks（启动目录扫描已移除）")
	}
	// ☆ 只出现在主文件行（文件级），子线行不再渲染收藏按钮
	ri := strings.Index(a, "function renderTrackRow")
	if ri < 0 {
		t.Fatal("缺少 renderTrackRow")
	}
	rowEnd := strings.Index(a[ri:], "\n}\n")
	if rowEnd > 0 && strings.Contains(a[ri:ri+rowEnd], "track-fav") {
		t.Error("子线行不应再有收藏按钮（☆ 只在主文件行）")
	}
	// v1.3.2：单线子项显示真实线段名（fc 第一个 LineString/MultiLineString 的 properties.name，空则「线段1」）
	if !strings.Contains(a, "t === 'LineString' || t === 'MultiLineString'") ||
		!strings.Contains(a, "|| '线段1'") {
		t.Error("单线子项显示名应取真实线段名并回退「线段1」")
	}
	// v1.11.0：图钉 pins 泛化为会话缓存（全量恢复；图钉仅清除保护；kmz 可缓存）
	mg2, err := os.ReadFile("pins.go")
	if err != nil {
		t.Fatal(err)
	}
	p := string(mg2)
	for _, frag := range []string{
		"func (a *App) SessionCacheGroup(", "func (a *App) SessionSetPinned(",
		"func (a *App) SessionRemoveGroup(", "func (a *App) SessionUpdateGroup(",
		"func (a *App) LoadSession(", "func migrateManifest(", `json:"pinned"`,
	} {
		if !strings.Contains(p, frag) {
			t.Errorf("pins.go 会话缓存缺少片段: %q", frag)
		}
	}
	// SessionRemoveGroup 删除缓存文件；SessionSetPinned 只改标志
	sri := strings.Index(p, "func (a *App) SessionRemoveGroup")
	if sri < 0 || !strings.Contains(p[sri:sri+1200], "os.Remove") {
		t.Error("SessionRemoveGroup 应删除缓存文件")
	}
	spi := strings.Index(p, "func (a *App) SessionSetPinned")
	spiEnd := strings.Index(p[spi:], "\n}\n")
	if spi < 0 || spiEnd < 0 || strings.Contains(p[spi:spi+spiEnd], "os.Remove") {
		t.Error("SessionSetPinned 不应删除任何文件（只更新 pinned 标志）")
	}
	// kmz 缓存扩展名支持
	if !strings.Contains(p, `ext != ".gpx" && ext != ".kmz"`) {
		t.Error("pinCacheName 应保留 .kmz 扩展名（修复 kmz 无法缓存恢复）")
	}
	// 旧图钉 manifest 迁移为 pinned=true
	if !strings.Contains(p, "m.Pins[i].Pinned = true") {
		t.Error("migrateManifest 应把旧记录置 pinned=true")
	}
	if !strings.Contains(p, "cleanOrphanPins") || !strings.Contains(p, `strings.HasPrefix(name, "pin-")`) {
		t.Error("pins.go 缺少孤儿清理（仅 pin- 前缀，避免误删）")
	}
	if !strings.Contains(p, "TRAILMAP_PINS_DIR") {
		t.Error("pins.go 应支持 TRAILMAP_PINS_DIR 测试隔离")
	}
	// 前端：全量缓存/清除线路/折叠持久化
	for _, frag := range []string{
		"cacheSessionGroup", "removeSessionGroup", "clearUnpinnedGroups",
		"SessionCacheGroup", "SessionSetPinned", "SessionRemoveGroup", "SessionUpdateGroup",
		"g.pinned = !!p.pinned", "g.collapsed = !!p.collapsed",
	} {
		if !strings.Contains(a, frag) {
			t.Errorf("v1.11.0 前端会话缓存缺少片段: %q", frag)
		}
	}
	// 需求一：按钮文案/位置
	if !strings.Contains(hs, ">打开文件</button>") || !strings.Contains(hs, ">清除线路</button>") {
		t.Error("顶栏按钮应为「打开文件」「清除线路」")
	}
	oi := strings.Index(hs, "btn-open")
	ci := strings.Index(hs, "btn-clear")
	if oi < 0 || ci < 0 || ci > oi+200 {
		t.Error("「清除线路」应紧邻「打开文件」之后")
	}
	if strings.Contains(hs, "清除数据") || strings.Contains(hs, "打开 KML/GPX") {
		t.Error("旧按钮文案（清除数据/打开 KML/GPX）不应残留")
	}
	// v1.13.0：顶栏顺序 打开文件→清除线路→设置→导出图片→导出线路
	var order []int
	for _, id := range []string{"btn-open", "btn-clear", "btn-settings", "btn-export\"", "btn-export-tracks"} {
		i := strings.Index(hs, `id="`+strings.TrimSuffix(id, `"`)+`"`)
		if i < 0 {
			t.Fatalf("顶栏缺少按钮: %s", id)
		}
		order = append(order, i)
	}
	for i := 1; i < len(order); i++ {
		if order[i] < order[i-1] {
			t.Error("顶栏按钮顺序应为 打开文件→清除线路→设置→导出图片→导出线路")
		}
	}
	// v1.13.0：导出线路全局对话框（独立 modal，不复用 fmt-modal）
	for _, frag := range []string{
		"export-tracks-modal", "export-tracks-list", "exp-group-title", // 对话框结构（按组分组）
		"exp-rename", "exportTracksGo", "buildExportTracksFC", // 重命名输入 + 合并导出
		"exp-kmz", "GPX 将移除照片信息只保留坐标", // KMZ 条件显示 + KML/GPX 照片确认
		"没有可导出的线路",             // 空列表提示
		"export-tracks-resize", // 拖拽调整大小
	} {
		if !strings.Contains(a, frag) && !strings.Contains(hs, frag) {
			t.Errorf("v1.13.0 导出线路缺少片段: %q", frag)
		}
	}
	// v1.4.0：轨迹分析/编辑点位弹窗可拖拽调整宽高（与用时分析共用 makeModalResizable）
	for _, frag := range []string{"makeModalResizable", "analysis-resize", "edit-resize", "clampModalSize"} {
		if !strings.Contains(a, frag) && !strings.Contains(hs, frag) {
			t.Errorf("v1.4.0 弹窗 resize 缺少片段: %q", frag)
		}
	}
	if strings.Contains(a, "initTimeModalResize") {
		t.Error("应通用化为 makeModalResizable，不应保留 time 专用初始化")
	}
	// v1.5.0：线路重叠偏移 + 选中高亮链路
	for _, frag := range []string{
		"overlap-offset", "assignOffsets", "detectOverlapPairs", "recomputeOffsets",
		"displayOffset", "selLineFC", "refreshSelLayers", "sel-line-",
		"offsetsFor", "overlapParamsChanged",
	} {
		if !strings.Contains(a, frag) && !strings.Contains(hs, frag) {
			t.Errorf("v1.5.0 重叠偏移链路缺少片段: %q", frag)
		}
	}
	// v1.5.1：line-translate 不支持 data-driven，改渲染几何屏幕水平预平移；
	// 轨迹渲染层禁止 line-offset 残留；marker 同向量（纯水平）平移
	if strings.Contains(a, "'line-offset'") {
		t.Error("轨迹渲染层不应再有 line-offset（改用几何预平移）")
	}
	for _, frag := range []string{"translateCoordsScreen", "translatedGeom", "m.unproject([p.x + off, p.y])"} {
		if !strings.Contains(a, frag) {
			t.Errorf("v1.5.1 预平移链路缺少片段: %q", frag)
		}
	}
	// 配置键存在且默认正确
	cg, err := os.ReadFile("internal/config/config.go")
	if err != nil {
		t.Fatal(err)
	}
	cgs := string(cg)
	for _, frag := range []string{
		`toml:"overlap_offset"`, `toml:"overlap_direction"`, `toml:"overlap_px"`,
		`OverlapDirection: "alternate"`, `OverlapPx: 4`,
	} {
		if !strings.Contains(cgs, frag) {
			t.Errorf("config.go 缺少重叠偏移配置: %q", frag)
		}
	}
	// v1.6.0：单轨迹拆分（线段子项不渲染点位 + 另建标记点位子项）与样式分离
	for _, frag := range []string{
		"lineChildren.push(mkChild(name, fc, lk, false, false))", // 单轨迹线段子项 renderPoints=false
		"single ? lineChildren[0].color : null",                  // 单轨迹标记点位默认与线段同色
		"STYLE_ROW_VISIBILITY",                                   // 样式弹窗字段分离
		"e.isMarker ? e.style.labelColor : e.style.color",        // marker 色块底色=点位颜色
		"lineSummary(e)",                                         // 线段摘要 →距离 ↗爬升 ↘下降
		"`点位 ${ps.total} · 显示 ${ps.shown}`",                      // 标记点位摘要 总数·显示数
		"['!=', ['get', 'hidden'], true]",                        // 逐点 hidden 过滤
		"schedulePointVisRefresh",                                // ~100ms 合并刷新
		"buildMarkerPanelBody",                                   // 标记点位专用详情面板
		"'导出点位'", "ExportPoints",                                 // 导出点位链路
		"edit-map-pick", "setMapPickMode", "map-pick-bar", // 地图选点添加
		// 注：v1.14.x 的 oldHidden 键值保留逻辑已被 v1.15.0「显示」列取代（直接以勾选写回）
	} {
		if !strings.Contains(a, frag) && !strings.Contains(hs, frag) && !strings.Contains(cs, frag) {
			t.Errorf("v1.6.0 单轨迹拆分/标记点位链路缺少片段: %q", frag)
		}
	}
	if strings.Contains(a, "oldHidden") {
		t.Error("oldHidden 保留逻辑应已移除（v1.15.0 起「显示」列勾选为准）")
	}
	// v1.16.0：两步路照片（description img src / 远程下载）+ 缩略图开关
	for _, frag := range []string{
		"photoThumbsEnabled", "set-photo-thumbs", // 缩略图开关（设置项 + 前端状态）
		"photoDownloadFails", // 远程照片下载失败汇总提示
	} {
		if !strings.Contains(a, frag) && !strings.Contains(hs, frag) {
			t.Errorf("v1.16.0 缺少片段: %q", frag)
		}
	}
	// 关闭缩略图时统一走 📷 分支
	if !strings.Contains(a, "if (!photoThumbsEnabled) return HEIC_ICON_ID;") {
		t.Error("缩略图关闭时应统一显示 📷 图标")
	}
	tk3, err := os.ReadFile("internal/track/track.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(tk3), "extractImgSrc") {
		t.Error("track.go 缺少 description img src 提取（两步路照片）")
	}
	km3, err := os.ReadFile("kmz.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, frag := range []string{"downloadRemotePhotos", "remotePhotoClient", "sha1.Sum([]byte(j.url))"} {
		if !strings.Contains(string(km3), frag) {
			t.Errorf("kmz.go 远程照片下载缺少片段: %q", frag)
		}
	}
	cg3, err := os.ReadFile("internal/config/config.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cg3), `toml:"photo_thumbs,omitempty"`) || !strings.Contains(string(cg3), "photo_thumbs = true") {
		t.Error("config 缺少 photo_thumbs 字段与默认开启注释")
	}
	// v1.19.0：详情导出对话框点位范围单选
	for _, frag := range []string{
		"fmt-scope", "仅导出归属本线段的点位", // radio DOM
		"scopeOwn", "pointVisibleForLineEntry(f, openEntry)", // 过滤逻辑
		"scopeEl.hidden = !(isLineEntry && markerChecked)", // 未勾选标记点位时隐藏
	} {
		if !strings.Contains(a, frag) && !strings.Contains(hs, frag) {
			t.Errorf("v1.19.0 点位范围单选缺少片段: %q", frag)
		}
	}
	// v1.18.0：线段编辑弹窗只显示归属本线段点位 + 槽位合并保存
	for _, frag := range []string{
		"edit-attr-hint", "仅显示归属本线段的", // 行过滤 + 提示文案
		"editRowToFeature", "queue[qi++]", // 槽位合并
		"hasTrack && !pointVisibleForLineEntry(f, e)", // 打开时过滤
	} {
		if !strings.Contains(a, frag) && !strings.Contains(hs, frag) {
			t.Errorf("v1.18.0 线段编辑过滤/槽位合并缺少片段: %q", frag)
		}
	}
	// v1.17.0：编辑弹窗行拖拽排序（Pointer Events）+ 线段详情默认自定义顺序
	for _, frag := range []string{
		"edit-grip", "editRowPointerDown", "editRowDrag", // 把手列 + Pointer Events
		"drag-over-top", "drag-over-bottom", // 插入位置指示线
		"rows.splice(to, 0, moved)",         // 落定重排
		"点击列名恢复默认顺序后可拖动",                    // 排序激活禁拖提示
		"pointSort = { key: null, dir: 1 }", // 详情面板默认 fc 自定义顺序
		"sortable && e.pointSort.key",       // 点列头才排序
	} {
		if !strings.Contains(a, frag) && !strings.Contains(cs, frag) {
			t.Errorf("v1.17.0 拖拽排序缺少片段: %q", frag)
		}
	}
	// 不得回退 HTML5 DnD
	if strings.Contains(a, "edit-tbody") && (strings.Contains(a, `draggable="true"`)) {
		t.Error("编辑弹窗行拖拽不得使用 HTML5 draggable")
	}
	// v1.15.1：新增点位归属（线段弹窗自动归属本线段 / 标记弹窗 50m 推导）
	for _, frag := range []string{
		"isNew: true", "r.isNew", "新增行归属",
		"projectPointToTrack(le, [lng, lat], lines).offM <= 50",
	} {
		if !strings.Contains(a, frag) {
			t.Errorf("v1.15.1 新增点位归属缺少片段: %q", frag)
		}
	}
	// v1.15.0：编辑弹窗「显示」列 + 推导规则修正（仅单线段推导）+ 详情只显归属点
	for _, frag := range []string{
		"thShow", "cbShow", "row.hidden", // 显示列（仅标记点位弹窗）
		"lineFeats.length === 1", // 仅单线段文件推导归属
		"共享/缺失不归属任何线段",           // 详情/分析口径：共享不进线段
	} {
		if !strings.Contains(a, frag) {
			t.Errorf("v1.15.0 缺少片段: %q", frag)
		}
	}
	// 线段子项弹窗不再出现「点位相关设置置灰」旧逻辑
	if strings.Contains(a, "轨迹条目不渲染点位，该项不生效") {
		t.Error("样式弹窗应隐藏点位字段而不是置灰提示")
	}
	// 标记点位面板不含轨迹分析/用时分析/导出轨迹
	mi := strings.Index(a, "function buildMarkerPanelBody")
	me := strings.Index(a, "function renderInfoPanels")
	if mi < 0 || me < 0 || mi > me {
		t.Fatal("buildMarkerPanelBody 结构异常")
	}
	mseg := a[mi:me]
	for _, bad := range []string{"轨迹分析", "用时分析", "导出轨迹", "btn-needs-track"} {
		if strings.Contains(mseg, bad) {
			t.Errorf("标记点位面板不应包含: %q", bad)
		}
	}
	// Go 端 ExportPoints 绑定存在
	ag, err := os.ReadFile("app.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(ag), "func (a *App) ExportPoints(") {
		t.Error("app.go 缺少 ExportPoints 绑定")
	}
	// v1.7.0：摘要压缩单行 + 详情面板折叠/展开
	for _, frag := range []string{
		"`${parseFloat(m.km.toFixed(1))}km ↗${fmtM(m.ascent)}↘${fmtM(m.descent)}`", // 摘要无箭头无 m 单位
		"panelCollapsed", "setPanelCollapsed", // 折叠状态会话内保持 + 只切 class 不重建
		"info-collapse", "info-expand", "info-strip", "strip-name",
		"collapsed > * { display: none", "writing-mode: vertical-rl",
	} {
		if !strings.Contains(a, frag) && !strings.Contains(hs, frag) && !strings.Contains(cs, frag) {
			t.Errorf("v1.7.0 摘要压缩/面板折叠缺少片段: %q", frag)
		}
	}
	if strings.Contains(a, "→${m.km.toFixed(1)}km") {
		t.Error("线段摘要不应再有 → 前缀")
	}
	if !strings.Contains(cs, ".track-stats { color: #667; margin-top: 2px; white-space: nowrap") {
		t.Error("track-stats 应 nowrap+ellipsis 适配单行摘要")
	}
	// v1.8.0：同组点位共享 / 标记点位照片导入 / 面板排序 / 编辑表格精简列 / 导出组勾选
	for _, frag := range []string{
		"const targets = g ? groupEntries(g) : [e]", // 编辑保存同步同组兄弟子项
		"任意坐标直接导入",                                  // 标记点位照片导入分支
		"e.markerSort",                              // 标记点位面板表头排序
		"<th>名称</th><th>类型</th><th>距起点 km</th><th>经度</th><th>纬度</th><th>海拔</th>", // 线段编辑表格固定列（v0.25.0 起含类型列；marker 精简列由 renderEditThead 构建）
		"海拔透明保留",                        // ele 透明保留
		"fmt-children", "buildExportFC", // 导出对话框同组勾选 + 合并
		"ce.isMarker ? !isLine : isLine", // 线段子项丢弃点位副本
	} {
		if !strings.Contains(a, frag) && !strings.Contains(hs, frag) && !strings.Contains(cs, frag) {
			t.Errorf("v1.8.0 点位共享/导出勾选链路缺少片段: %q", frag)
		}
	}
	if strings.Contains(a, "'edit-photo').disabled = !hasTrack") {
		t.Error("标记点位照片导入不应再禁用（v1.8.0 起启用）")
	}
	// v1.9.0：点位照片（挂接/缩略图/查看浮层/KMZ 导出导入）
	for _, frag := range []string{
		"edit-photo-btn", "edit-photo-clear", "PickImageFile", // 编辑弹窗挂接/替换/去除
		"photoIcons", "syncPhotoIcons", "photoIconFor", "tracks-photo", // 缩略图图层与注册清理
		"HEIC_ICON_ID", "photo-heic", // HEIC 通用 📷 图标
		"photo-view-modal", "photo-view-rotate", "applyPhotoViewRotate", // 查看浮层与旋转
		"fmt-kmz", "ExportKMZ", "GPX 将移除照片信息只保留坐标", // KMZ 选项条件显示 + KML/GPX 确认
		".kml,.gpx,.kmz", // 打开/拖放接受 KMZ
	} {
		if !strings.Contains(a, frag) && !strings.Contains(hs, frag) && !strings.Contains(cs, frag) {
			t.Errorf("v1.9.0 点位照片链路缺少片段: %q", frag)
		}
	}
	// Go 端 KMZ/照片绑定存在
	ag2, err := os.ReadFile("app.go")
	if err != nil {
		t.Fatal(err)
	}
	_ = ag2
	for file, frags := range map[string][]string{
		"photo.go": {"func (a *App) PickImageFile(", "func (a *App) PhotoThumb(", "func (a *App) PhotoView(", "HEIC 格式不支持预览"},
		"kmz.go":   {"func (a *App) ExportKMZ(", "materializeKMZPhotos", "kmz-photos", "TRAILMAP_KMZ_PHOTOS_DIR"},
	} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, frag := range frags {
			if !strings.Contains(string(b), frag) {
				t.Errorf("%s 缺少片段: %q", file, frag)
			}
		}
	}
	tk, err := os.ReadFile("internal/track/kmz.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(tk), "func ParseKMZ(") {
		t.Error("track 包缺少 ParseKMZ")
	}
	wr, err := os.ReadFile("internal/track/writer.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(wr), "func WriteKMZDoc(") || !strings.Contains(string(wr), "<IconStyle>") {
		t.Error("writer 缺少 WriteKMZDoc/IconStyle 引用")
	}
	// v1.14.0：点位归属轨迹（tracks）
	for _, frag := range []string{
		"pointVisibleForLineEntry", "entryTrackName", // 详情/分析归属过滤
		"attr-cell", "'attr:' + tn", // 编辑弹窗归属列（每轨迹独立一列可排序）
		"editState.editSort", "renderEditThead", // 编辑表格排序
		"renameMap", "exportedNames", // 导出重命名联动 tracks
		"props.tracks = r.tracks",         // 保存写入归属
		"SessionUpdatePoints", "p.points", // v1.14.2 点位覆盖层持久化/恢复
		"归属自动推导", "f.properties.tracks !== undefined", // 50m 自动推导（缺失才推导）
		"function deriveSingleLinePointAttribution(", // 无名单线回退文件名（v0.36.3）
		"|| String(fallbackName || '').trim()",
		"deriveSingleLinePointAttribution(fc, lineFeats[0], name)",
		"deriveSingleLinePointAttribution(e.fc, cachedLines[0], e.name)", // 旧会话覆盖层同样补全缺失归属
		"return String(e.name || '').trim()",                             // 读取归属使用同一回退名
	} {
		if !strings.Contains(a, frag) && !strings.Contains(hs, frag) && !strings.Contains(cs, frag) {
			t.Errorf("v1.14.0 点位归属链路缺少片段: %q", frag)
		}
	}
	tk2, err := os.ReadFile("internal/track/track.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, frag := range []string{"applyTrackAttribution", "folderStack", "inDataTrack", "curPt.typ = txt"} {
		if !strings.Contains(string(tk2), frag) {
			t.Errorf("track.go 归属解析缺少片段: %q", frag)
		}
	}
	if !strings.Contains(string(wr), "featureTracks") || !strings.Contains(string(wr), "<Folder>") ||
		!strings.Contains(string(wr), `Data name=\"track\"`) && !strings.Contains(string(wr), `Data name="track"`) {
		t.Error("writer.go 归属写出缺少片段")
	}
	// v1.10.0：照片导入「同时插入照片」勾选项（仅标记点位编辑弹窗）
	for _, frag := range []string{
		"edit-photo-bind-wrap", "edit-photo-bind", // 勾选项 DOM
		"'edit-photo-bind-wrap').hidden = hasTrack", // 线段编辑弹窗隐藏
		"'edit-photo-bind').checked = false",        // 默认不勾选
		"bindPhoto ? (it.path || '') : ''",          // 勾选时绑定照片路径
	} {
		if !strings.Contains(a, frag) && !strings.Contains(hs, frag) {
			t.Errorf("v1.10.0 同时插入照片链路缺少片段: %q", frag)
		}
	}
	pe, err := os.ReadFile("photoexif.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(pe), "Path  string  `json:\"path\"`") {
		t.Error("PhotoGPSResult 缺少原始路径字段 path（同时插入照片要用绝对路径）")
	}
}
