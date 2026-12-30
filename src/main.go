package main

import (
	"embed"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"path/filepath"

	"trail_map/internal/config"
	"trail_map/internal/session"
	"trail_map/internal/tiles"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// Wails v3：把整个 frontend 目录嵌入二进制（含生成到 frontend/bindings 的绑定）。
//
//go:embed all:frontend
var embedded embed.FS

func main() {
	tiles.UserAgent = "TrailMap/" + Version + " (desktop map application)"

	// 数据目录自动探测（仅在未设置 data_dir 时作为底图扫描兜底）
	probeDir := tiles.MapsDir()

	// 配置文件固定在用户配置目录（~/Library/Application Support/trail_map 等），
	// 不随工作目录/可执行文件位置变化——从 Finder 启动 .app 时工作目录是 /，
	// 旧逻辑会把配置读写落在不可写目录，导致设置保存“成功”但下次启动丢失。
	cfgDir := config.DefaultDir()
	if cfgDir == "" {
		cfgDir = probeDir
	}
	// 旧目录（trail_map）→ 新目录（trailmap），与 pins/kmz-photos 统一
	legacyDirs := config.LegacyDirs()
	if old := config.LegacyDefaultDir(); old != "" && old != cfgDir {
		legacyDirs = append(legacyDirs, old)
	}
	if src, merr := config.MigrateIfNeeded(cfgDir, legacyDirs); merr != nil {
		log.Printf("迁移旧版配置失败: %v", merr)
	} else if src != "" {
		log.Printf("已迁移旧版配置: %s -> %s", src, cfgDir)
	}
	cfg, err := config.Load(cfgDir)
	if err != nil {
		log.Printf("配置文件加载失败(%v)，本次使用默认值（保存仍写入 %s）", err, cfgDir)
		cfg = config.Default()
		cfg.SetDir(cfgDir)
	}
	log.Printf("配置文件: %s", filepath.Join(cfg.Dir(), config.FileName))

	// 会话态（上次底图/视图/窗口尺寸）独立存放：session.json，不写配置文件。
	sess := session.Open()
	lastMap, lv := cfg.LegacySession()
	seeded, serr := session.SeedFromLegacy(sess, lastMap, session.View{
		Width: lv.Width, Height: lv.Height,
		CenterLng: lv.CenterLng, CenterLat: lv.CenterLat, Zoom: lv.Zoom,
	})
	if serr != nil {
		log.Printf("迁移会话态失败: %v", serr)
	} else if seeded {
		log.Printf("已把旧配置中的 last_map/[window] 迁移到 session.json")
		// 迁移后立即重写一次 TOML，清掉旧会话字段（此后 TOML 只含偏好）
		if serr := cfg.Save(); serr != nil {
			log.Printf("清理配置文件旧会话字段失败: %v", serr)
		}
	}
	log.Printf("会话缓存: %s", sess.Path())
	dataDir := probeDir
	if cfg.DataDir != "" {
		dataDir = cfg.DataDir
	}
	tileSrv, err := tiles.New(dataDir, cfg)
	if err != nil {
		log.Fatalf("初始化瓦片服务失败: %v", err)
	}
	if cfg.FontsDir != "" {
		// 配置优先于自动探测
		tileSrv.FontsDir = cfg.FontsDir
	}
	defer tileSrv.Close()
	log.Printf("数据目录: %s  字体目录: %s  底图数: %d  DEM: %v",
		tileSrv.MapsDir, tileSrv.FontsDir, len(tileSrv.Maps()), tileSrv.HasDEM())

	// 本地 HTTP 瓦片服务：MapLibre 的瓦片/字体请求走 127.0.0.1 随机端口的
	// HTTP（与前端 GetConfig 返回的 tileBase 对应），不依赖窗口 scheme。
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatalf("启动本地瓦片服务失败: %v", err)
	}
	defer ln.Close()
	tileBase := fmt.Sprintf("http://127.0.0.1:%d", ln.Addr().(*net.TCPAddr).Port)
	go func() {
		if err := http.Serve(ln, tileSrv.Handler()); err != nil {
			log.Printf("瓦片服务退出: %v", err)
		}
	}()
	log.Printf("瓦片服务: %s", tileBase)

	appData := NewApp(dataDir, tileSrv, tileBase, cfg)
	appData.setSession(sess)

	// 前端资源：embed 的 frontend 目录（去掉 embedding 前缀后作为根路径）
	frontend, err := fs.Sub(embedded, "frontend")
	if err != nil {
		log.Fatalf("加载前端资源失败: %v", err)
	}

	// 窗口尺寸记忆：会话态优先，旧配置兜底
	st := sess.Snapshot()
	w, h := st.View.Width, st.View.Height
	if w < 800 || h < 600 { // 首次运行没有会话文件
		w, h = cfg.Window.Width, cfg.Window.Height
	}
	if w < 800 || h < 600 {
		w, h = 1280, 800
	}

	app := application.New(application.Options{
		Name:        "TrailMap",
		Description: "越野跑线路地图 " + Version,
		Services: []application.Service{
			application.NewService(appData),
		},
		Assets: application.AssetOptions{
			Handler:        application.AssetFileServerFS(frontend),
			DisableLogging: true,
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "TrailMap " + Version,
		Width:            w,
		Height:           h,
		MinWidth:         800,
		MinHeight:        600,
		BackgroundColour: application.NewRGB(27, 38, 54),
		URL:              "/",
		// 侧栏拖拽加载轨迹：v3 需在窗口开启文件拖放，并配合前端
		// data-file-drop-target 标记（见 frontend/v3-bridge.js）。
		EnableFileDrop: true,
	})

	// 退出前记忆窗口尺寸
	win.OnWindowEvent(events.Common.WindowClosing, func(_ *application.WindowEvent) {
		ww, hh := win.Size()
		appData.SaveWindowState(ww, hh)
	})

	// 文件拖入 → 转发给前端（x/y 为窗口内坐标，前端据此命中侧栏/地图区域）
	win.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		files := e.Context().DroppedFiles()
		var x, y int
		if d := e.Context().DropTargetDetails(); d != nil {
			x, y = d.X, d.Y
		}
		app.Event.Emit("trail:file-drop", map[string]any{
			"x":     x,
			"y":     y,
			"files": files,
		})
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
