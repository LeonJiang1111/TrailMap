package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ---------- 会话缓存（原图钉 pins 泛化，v1.11.0）：应用私有缓存，全量恢复 ----------
// 语义：线路列表中显示的每个 group 都复制原始文件到缓存并登记 manifest，
// 下次启动全量恢复（样式/显隐/折叠）；📌图钉只作为「清除线路」的保护标记
// （pinned=true 的组在清除时保留）。

// canonicalPath 规范化路径（绝对化 + Clean + symlink 解析），用于来源身份与去重比较。
func canonicalPath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = p
	}
	abs = filepath.Clean(abs)
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	return abs
}

// pinsDir 图钉缓存目录：os.UserConfigDir()/trailmap/pins（自动创建）。
// 可用环境变量 TRAILMAP_PINS_DIR 覆盖（测试隔离，不触碰用户真实 pins）。
// 不可写返回明确错误（前端警告，不崩溃）。
func pinsDir() (string, error) {
	if d := os.Getenv("TRAILMAP_PINS_DIR"); d != "" {
		if err := os.MkdirAll(d, 0755); err != nil {
			return "", fmt.Errorf("图钉缓存目录不可写: %w", err)
		}
		return d, nil
	}
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		base, err = os.UserHomeDir()
		if err != nil || base == "" {
			base = "."
		}
		base = filepath.Join(base, ".config")
	}
	dir := filepath.Join(base, "trailmap", "pins")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", fmt.Errorf("图钉缓存目录不可写: %w", err)
	}
	// 可写性探测
	probe := filepath.Join(dir, ".probe")
	if err := os.WriteFile(probe, []byte{}, 0644); err != nil {
		return "", fmt.Errorf("图钉缓存目录不可写: %w", err)
	}
	os.Remove(probe)
	return dir, nil
}

// PinChild 每个子线的持久化显示配置。
type PinChild struct {
	Key     string         `json:"key"`
	Name    string         `json:"name,omitempty"` // 用户重命名后的显示名（空=用文件原名）
	Style   map[string]any `json:"style,omitempty"`
	Visible *bool          `json:"visible,omitempty"`
}

// PinRecord manifest 中的一条会话缓存记录。
type PinRecord struct {
	Identity     string     `json:"identity"`     // 原始来源绝对路径（canonical）
	OriginalName string     `json:"originalName"` // 原始文件名（收藏/显示用）
	Cache        string     `json:"cache"`        // pinsDir 内缓存文件名（自包含，原文件删除也可恢复）
	Children     []PinChild `json:"children,omitempty"`
	Pinned       bool       `json:"pinned"`              // 图钉：仅作「清除线路」保护标记
	Collapsed    bool       `json:"collapsed,omitempty"` // 组展开折叠状态
	// Points 点位覆盖层（v1.14.2）：编辑点位保存后的共享点位 GeoJSON features
	// （含 name/coords/hidden/photo/tracks 全部 properties；RawMessage 原样保存，
	// tracks:[] 与缺失可区分）。缺省=从未编辑过点位，恢复行为不变。
	Points json.RawMessage `json:"points,omitempty"`
}

type pinManifest struct {
	Version int         `json:"version,omitempty"` // 2 = v1.11.0 会话缓存（显式 pinned 标志）
	Pins    []PinRecord `json:"pins"`
}

func manifestPath(dir string) string { return filepath.Join(dir, "manifest.json") }

// loadManifest 读取 manifest，容错处理损坏文件：
//  1. 完整解析失败但存在「首个完整 JSON 值 + 尾部垃圾」（如末尾多一个 }）：
//     备份原始字节为 manifest.json.corrupt（已有备份则加时间戳），原子保存修复后继续；
//  2. 截断等无法解析首对象：回退 manifest.json.bak（若有）并原子回写主文件；
//  3. 都不可恢复才报错（不静默清空用户缓存）。
//
// 旧版（v1.10 及以前）图钉 manifest 平滑迁移：version 缺省=0，全部记录视为已图钉
// （pinned=true，保持旧语义「钉住才恢复+不被清除」），升级标记 version=2 并回写。
func loadManifest(dir string) (pinManifest, error) {
	var m pinManifest
	data, err := os.ReadFile(manifestPath(dir))
	if os.IsNotExist(err) {
		m.Version = 2 // 新 manifest 直接为会话缓存格式
		return m, nil
	}
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(data, &m); err == nil {
		return migrateManifest(dir, m)
	}
	// 尾部垃圾：json.Decoder 只读首个完整值
	if mm, ok := decodeFirstManifestValue(data); ok {
		bak := filepath.Join(dir, "manifest.json.corrupt")
		if _, err := os.Stat(bak); err == nil {
			bak = filepath.Join(dir, fmt.Sprintf("manifest.json.corrupt.%d", time.Now().Unix()))
		}
		os.WriteFile(bak, data, 0644)
		m = mm
		if err := saveManifest(dir, m); err != nil {
			return m, fmt.Errorf("会话 manifest 修复保存失败: %w", err)
		}
		return migrateManifest(dir, m)
	}
	// 截断等：回退 manifest.json.bak
	if bak, err := os.ReadFile(filepath.Join(dir, "manifest.json.bak")); err == nil {
		if err := json.Unmarshal(bak, &m); err == nil {
			saveManifest(dir, m) // 原子回写修复主文件
			return migrateManifest(dir, m)
		}
	}
	return m, fmt.Errorf("会话 manifest 损坏且无法恢复（原文件已保留: %s）", manifestPath(dir))
}

// migrateManifest 旧版图钉 manifest（version 缺省）→ 会话缓存：全部记录置 pinned=true。
func migrateManifest(dir string, m pinManifest) (pinManifest, error) {
	if m.Version >= 2 || len(m.Pins) == 0 {
		m.Version = 2
		return m, nil
	}
	for i := range m.Pins {
		m.Pins[i].Pinned = true // 旧语义：manifest 里的都是已图钉
	}
	m.Version = 2
	if err := saveManifest(dir, m); err != nil {
		return m, fmt.Errorf("旧图钉 manifest 迁移回写失败: %w", err)
	}
	return m, nil
}

func decodeFirstManifestValue(data []byte) (pinManifest, bool) {
	var m pinManifest
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&m); err != nil {
		return m, false
	}
	return m, true
}

// saveManifest 原子写入：同目录临时文件 → 关闭 → rename 替换（Windows 覆盖兼容）；
// 写新文件前若现有主文件是有效 JSON 则先备份为 manifest.json.bak（防损坏主文件覆盖有效 bak）。
func saveManifest(dir string, m pinManifest) error {
	if data, err := os.ReadFile(manifestPath(dir)); err == nil {
		var probe pinManifest
		if json.Unmarshal(data, &probe) == nil {
			os.WriteFile(filepath.Join(dir, "manifest.json.bak"), data, 0644)
		}
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".manifest-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() { os.Remove(tmpName) }
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpName, manifestPath(dir)); err != nil {
		// Windows 不允许 rename 覆盖已存在目标
		os.Remove(manifestPath(dir))
		if err2 := os.Rename(tmpName, manifestPath(dir)); err2 != nil {
			cleanup()
			return err2
		}
	}
	return nil
}

// pinCacheName 按身份生成稳定唯一缓存文件名（同身份重复缓存覆盖刷新，不冲突）。
// 支持 .kml/.gpx/.kmz 原扩展名（v1.11.0 修复 kmz 无法缓存恢复）。
func pinCacheName(identity, originalName string) string {
	h := fnv.New32a()
	h.Write([]byte(identity))
	ext := strings.ToLower(filepath.Ext(originalName))
	if ext != ".gpx" && ext != ".kmz" {
		ext = ".kml"
	}
	return fmt.Sprintf("pin-%08x%s", h.Sum32(), ext)
}

// sessionMu 串行化 manifest 读-改-写（全量会话缓存后多个绑定调用并发常见，
// 不加锁会丢失更新——如缓存写入与显隐同步并发时后者被覆盖）。
var sessionMu sync.Mutex

// SessionCacheGroup 绑定：group 加入线路列表时复制原始文件到会话缓存并登记
// manifest（upsert 按 identity）。childrenJSON = [{key, style, visible}] 子线显示配置快照。
func (a *App) SessionCacheGroup(srcAbs string, originalName string, identity string, childrenJSON string, pinned bool, collapsed bool) (string, error) {
	data, err := os.ReadFile(srcAbs)
	if err != nil {
		return "", fmt.Errorf("读取原始文件失败: %w", err)
	}
	sessionMu.Lock()
	defer sessionMu.Unlock()
	dir, err := pinsDir()
	if err != nil {
		return "", err
	}
	m, err := loadManifest(dir)
	if err != nil {
		return "", err
	}
	var children []PinChild
	if err := json.Unmarshal([]byte(childrenJSON), &children); err != nil {
		return "", fmt.Errorf("子线配置解析失败: %w", err)
	}
	rec := PinRecord{
		Identity:     canonicalPath(identity),
		OriginalName: originalName,
		// 缓存名按 canonical 身份生成，保证「同一文件」哈希稳定
		// （/var 与 /private/var 等 symlink 变体不会生成两份缓存）
		Cache:     pinCacheName(canonicalPath(identity), originalName),
		Children:  children,
		Pinned:    pinned,
		Collapsed: collapsed,
	}
	if err := os.WriteFile(filepath.Join(dir, rec.Cache), data, 0644); err != nil {
		return "", fmt.Errorf("写入会话缓存失败: %w", err)
	}
	found := false
	for i := range m.Pins {
		if m.Pins[i].Identity == rec.Identity {
			m.Pins[i] = rec
			found = true
			break
		}
	}
	if !found {
		m.Pins = append(m.Pins, rec)
	}
	if err := saveManifest(dir, m); err != nil {
		return "", fmt.Errorf("会话缓存配置保存失败: %w", err)
	}
	return "ok", nil
}

// SessionSetPinned 绑定：图钉切换只更新 pinned 标志（不再决定缓存/恢复，
// 仅作为「清除线路」的保护标记）。
func (a *App) SessionSetPinned(identity string, pinned bool) (string, error) {
	sessionMu.Lock()
	defer sessionMu.Unlock()
	dir, err := pinsDir()
	if err != nil {
		return "", err
	}
	m, err := loadManifest(dir)
	if err != nil {
		return "", err
	}
	identity = canonicalPath(identity)
	for i := range m.Pins {
		if m.Pins[i].Identity == identity {
			m.Pins[i].Pinned = pinned
			if err := saveManifest(dir, m); err != nil {
				return "", fmt.Errorf("会话缓存配置保存失败: %w", err)
			}
			return "ok", nil
		}
	}
	return "", fmt.Errorf("未找到对应缓存组")
}

// SessionRemoveGroup 绑定：group 从线路列表移除（或「清除线路」清除未图钉组）时
// 删除 manifest 记录与对应缓存文件。
func (a *App) SessionRemoveGroup(identity string) (string, error) {
	sessionMu.Lock()
	defer sessionMu.Unlock()
	dir, err := pinsDir()
	if err != nil {
		return "", err
	}
	m, err := loadManifest(dir)
	if err != nil {
		return "", err
	}
	identity = canonicalPath(identity)
	var removed *PinRecord
	kept := m.Pins[:0]
	for i := range m.Pins {
		if m.Pins[i].Identity == identity {
			rec := m.Pins[i]
			removed = &rec
			continue
		}
		kept = append(kept, m.Pins[i])
	}
	if removed == nil {
		return "ok", nil // 未缓存（无来源文件的注入组等）：无操作
	}
	m.Pins = kept
	if err := saveManifest(dir, m); err != nil {
		return "", fmt.Errorf("会话缓存配置保存失败: %w", err)
	}
	os.Remove(filepath.Join(dir, removed.Cache))
	return "ok", nil
}

// cleanOrphanPins 清理未被 manifest 引用的 pin-* 缓存文件。
// 只动 pin- 前缀文件（我们自己的命名），manifest.json 与其他文件不受影响。
func cleanOrphanPins(dir string, m pinManifest) error {
	keep := map[string]bool{}
	for _, p := range m.Pins {
		keep[p.Cache] = true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, de := range entries {
		name := de.Name()
		if de.IsDir() || !strings.HasPrefix(name, "pin-") || keep[name] {
			continue
		}
		os.Remove(filepath.Join(dir, name))
	}
	return nil
}

// SessionUpdateGroup 绑定：子线 style/visible 或组折叠状态变化时同步缓存配置
// （不动 pinned 标志）。
func (a *App) SessionUpdateGroup(identity string, childrenJSON string, collapsed bool) (string, error) {
	sessionMu.Lock()
	defer sessionMu.Unlock()
	dir, err := pinsDir()
	if err != nil {
		return "", err
	}
	m, err := loadManifest(dir)
	if err != nil {
		return "", err
	}
	var children []PinChild
	if err := json.Unmarshal([]byte(childrenJSON), &children); err != nil {
		return "", fmt.Errorf("子线配置解析失败: %w", err)
	}
	identity = canonicalPath(identity)
	for i := range m.Pins {
		if m.Pins[i].Identity == identity {
			m.Pins[i].Children = children
			m.Pins[i].Collapsed = collapsed
			if err := saveManifest(dir, m); err != nil {
				return "", fmt.Errorf("会话缓存配置保存失败: %w", err)
			}
			return "ok", nil
		}
	}
	return "", fmt.Errorf("未找到对应缓存组")
}

// SessionReorderGroups 按前端 groups 顺序重排 manifest，未列出的记录保留在末尾。
func (a *App) SessionReorderGroups(identitiesJSON string) (string, error) {
	var identities []string
	if err := json.Unmarshal([]byte(identitiesJSON), &identities); err != nil {
		return "", fmt.Errorf("文件顺序解析失败: %w", err)
	}
	sessionMu.Lock()
	defer sessionMu.Unlock()
	dir, err := pinsDir()
	if err != nil {
		return "", err
	}
	m, err := loadManifest(dir)
	if err != nil {
		return "", err
	}
	byID := make(map[string]PinRecord, len(m.Pins))
	for _, rec := range m.Pins {
		byID[rec.Identity] = rec
	}
	used := make(map[string]bool, len(identities))
	ordered := make([]PinRecord, 0, len(m.Pins))
	for _, identity := range identities {
		identity = canonicalPath(identity)
		if used[identity] {
			continue
		}
		if rec, ok := byID[identity]; ok {
			ordered = append(ordered, rec)
			used[identity] = true
		}
	}
	for _, rec := range m.Pins {
		if !used[rec.Identity] {
			ordered = append(ordered, rec)
		}
	}
	m.Pins = ordered
	if err := saveManifest(dir, m); err != nil {
		return "", fmt.Errorf("文件顺序保存失败: %w", err)
	}
	return "ok", nil
}

// SessionUpdatePoints 绑定：编辑点位保存后持久化该组的点位覆盖层
// （pointsJSON = GeoJSON features 数组；不动缓存的原始文件与 children/pinned）。
func (a *App) SessionUpdatePoints(identity string, pointsJSON string) (string, error) {
	var raw json.RawMessage
	if err := json.Unmarshal([]byte(pointsJSON), &raw); err != nil {
		return "", fmt.Errorf("点位覆盖层解析失败: %w", err)
	}
	sessionMu.Lock()
	defer sessionMu.Unlock()
	dir, err := pinsDir()
	if err != nil {
		return "", err
	}
	m, err := loadManifest(dir)
	if err != nil {
		return "", err
	}
	identity = canonicalPath(identity)
	for i := range m.Pins {
		if m.Pins[i].Identity == identity {
			m.Pins[i].Points = raw
			if err := saveManifest(dir, m); err != nil {
				return "", fmt.Errorf("会话缓存配置保存失败: %w", err)
			}
			return "ok", nil
		}
	}
	return "", fmt.Errorf("未找到对应缓存组")
}

// LoadSession 绑定：读取 manifest，逐组解析缓存文件全量恢复（自包含，原文件删除
// 也可恢复；kmz 缓存含包内照片——打开时已释放到 kmz-photos 目录，恢复后 photo 路径
// 仍指向该目录，不做清理）。单组损坏仅以 error 项返回该组，不影响其他组。
// 返回 {"dir":..., "pins":[{"identity","originalName","children","pinned","collapsed", "item"|"error"}]}。
func (a *App) LoadSession() (string, error) {
	sessionMu.Lock()
	defer sessionMu.Unlock()
	dir, err := pinsDir()
	if err != nil {
		return "", err
	}
	m, err := loadManifest(dir)
	if err != nil {
		return "", err
	}
	// 孤儿清理：删除未被 manifest 引用的 pin-* 文件（如旧版取消图钉遗留的缓存）
	if err := cleanOrphanPins(dir, m); err != nil {
		return "", fmt.Errorf("会话缓存孤儿清理失败: %w", err)
	}
	type pinOut struct {
		Identity     string          `json:"identity"`
		OriginalName string          `json:"originalName"`
		Children     []PinChild      `json:"children,omitempty"`
		Pinned       bool            `json:"pinned"`
		Collapsed    bool            `json:"collapsed"`
		Points       json.RawMessage `json:"points,omitempty"` // 点位覆盖层（编辑结果）
		Item         any             `json:"item,omitempty"`
		Error        string          `json:"error,omitempty"`
	}
	pins := []pinOut{}
	for _, rec := range m.Pins {
		out := pinOut{Identity: rec.Identity, OriginalName: rec.OriginalName,
			Children: rec.Children, Pinned: rec.Pinned, Collapsed: rec.Collapsed,
			Points: rec.Points}
		raw, err := a.loadFile(filepath.Join(dir, rec.Cache))
		if err != nil {
			out.Error = err.Error()
		} else {
			var obj map[string]any
			if err := json.Unmarshal([]byte(raw), &obj); err != nil {
				out.Error = err.Error()
			} else {
				// 显示名用原始文件名，缓存路径单独标注（收藏/显示口径）
				obj["name"] = rec.OriginalName
				obj["pinCache"] = filepath.Join(dir, rec.Cache)
				out.Item = obj
			}
		}
		pins = append(pins, out)
	}
	b, err := json.Marshal(map[string]any{"dir": dir, "pins": pins})
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// LoadStartupTracks 绑定已移除（v1.12.0）：启动不再扫描数据目录预载轨迹，
// 轨迹来源只保留会话缓存全量恢复（LoadSession）。
