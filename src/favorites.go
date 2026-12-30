package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	goruntime "runtime"
	"sort"
	"strings"

	"trail_map/internal/track"
)

// ---------- 收藏线路 ----------

// DefaultFavoritesDir 默认收藏目录：用户文稿（Documents）目录/trailmap（跨 macOS/Windows）。
// 无 Documents 目录回退用户主目录/trailmap，再不行回退当前目录/trailmap。
func DefaultFavoritesDir() string {
	home, err := os.UserHomeDir()
	if err == nil && home != "" {
		docs := filepath.Join(home, "Documents")
		if st, err2 := os.Stat(docs); err2 == nil && st.IsDir() {
			return filepath.Join(docs, "trailmap")
		}
		return filepath.Join(home, "trailmap")
	}
	return filepath.Join(".", "trailmap")
}

// favoritesDir 当前生效的收藏目录（配置为空用默认），不存在时自动创建。
func (a *App) favoritesDir() (string, error) {
	dir := strings.TrimSpace(a.cfg.Clone().FavoritesDir)
	if dir == "" {
		dir = DefaultFavoritesDir()
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", fmt.Errorf("收藏目录创建失败: %w", err)
	}
	return dir, nil
}

// resolveFavRel 相对路径 → 收藏目录内绝对路径（严格防穿越：拒绝绝对路径/../与 symlink 越界）。
func resolveFavRel(root, rel string) (string, error) {
	if rel == "" {
		return root, nil
	}
	if filepath.IsAbs(rel) {
		return "", fmt.Errorf("非法相对路径（绝对路径）: %q", rel)
	}
	clean := filepath.Clean(rel)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("非法相对路径（越界）: %q", rel)
	}
	abs := filepath.Join(root, clean)
	rootReal, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err == nil {
		// 已存在的路径（含 symlink 末端）必须仍在收藏目录内
		if real != rootReal && !strings.HasPrefix(real, rootReal+string(filepath.Separator)) {
			return "", fmt.Errorf("非法路径（symlink 越界）: %q", rel)
		}
	} else {
		// 不存在（保存场景）：校验其父链已存在部分
		parent := filepath.Dir(abs)
		pr, perr := filepath.EvalSymlinks(parent)
		if perr == nil && pr != rootReal && !strings.HasPrefix(pr, rootReal+string(filepath.Separator)) {
			return "", fmt.Errorf("非法路径（symlink 越界）: %q", rel)
		}
	}
	return abs, nil
}

// FavNode 收藏树节点（目录递归，文件 .kml/.gpx）。
type FavNode struct {
	Name     string    `json:"name"`
	Rel      string    `json:"rel"` // 相对收藏根目录
	Dir      bool      `json:"dir"`
	Children []FavNode `json:"children,omitempty"`
}

// scanFavDir 递归扫描（目录优先、按名称排序；不跟随 symlink 目录防循环，symlink 文件跳过）。
func scanFavDir(root, rel string, out *strings.Builder) ([]FavNode, error) {
	abs := filepath.Join(root, rel)
	entries, err := os.ReadDir(abs)
	if err != nil {
		return nil, err
	}
	nodes := []FavNode{}
	for _, de := range entries {
		name := de.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if de.Type()&os.ModeSymlink != 0 {
			continue // symlink 一律不跟随（防循环/越界）
		}
		childRel := name
		if rel != "" {
			childRel = rel + string(filepath.Separator) + name
		}
		if de.IsDir() {
			children, cerr := scanFavDir(root, childRel, out)
			if cerr != nil {
				fmt.Fprintf(out, "%s: %v; ", childRel, cerr)
				continue
			}
			nodes = append(nodes, FavNode{Name: name, Rel: childRel, Dir: true, Children: children})
			continue
		}
		ext := strings.ToLower(filepath.Ext(name))
		if ext != ".kml" && ext != ".gpx" {
			continue
		}
		nodes = append(nodes, FavNode{Name: name, Rel: childRel})
	}
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].Dir != nodes[j].Dir {
			return nodes[i].Dir // 目录优先
		}
		return strings.ToLower(nodes[i].Name) < strings.ToLower(nodes[j].Name)
	})
	return nodes, nil
}

// FavoritesTree 绑定：返回 {"dir": 绝对路径, "tree": [...], "error": 可选读取问题}。
func (a *App) FavoritesTree() (string, error) {
	root, err := a.favoritesDir()
	if err != nil {
		return "", err
	}
	var errs strings.Builder
	tree, err := scanFavDir(root, "", &errs)
	resp := map[string]any{"dir": root, "tree": tree}
	if err != nil {
		resp["error"] = err.Error()
	} else if errs.Len() > 0 {
		resp["error"] = errs.String()
	}
	out, err := json.Marshal(resp)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// LoadFavorite 绑定：按相对路径解析收藏文件（复用 loadFile 口径），只解析不自动上图。
func (a *App) LoadFavorite(rel string) (string, error) {
	root, err := a.favoritesDir()
	if err != nil {
		return "", err
	}
	abs, err := resolveFavRel(root, rel)
	if err != nil {
		return "", err
	}
	ext := strings.ToLower(filepath.Ext(abs))
	if ext != ".kml" && ext != ".gpx" {
		return "", fmt.Errorf("不支持的文件类型 %q（仅 .kml/.gpx）", filepath.Ext(abs))
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("读取失败: %w", err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("不支持目录")
	}
	return a.loadFile(abs)
}

// favFileName 清理条目标识为合法文件名（去掉任意位置的 .kml/.gpx 扩展名/路径非法字符），
// 空则回退「未命名线路」。
var favExtRe = regexp.MustCompile(`(?i)\.(kml|gpx)`)

func favFileName(entryName string) string {
	base := strings.TrimSpace(entryName)
	base = favExtRe.ReplaceAllString(base, "") // 拆分条目名形如 "文件.gpx:15K"
	// 路径非法字符（Windows/macOS 通用）：/ \ : * ? " < > |
	repl := strings.NewReplacer("/", "-", "\\", "-", ":", "-", "*", "", "?", "", "\"", "", "<", "", ">", "", "|", "-")
	base = repl.Replace(base)
	base = strings.Trim(base, " .")
	if base == "" {
		base = "未命名线路"
	}
	return base
}

// uniqueFavPath 目录内重名自动追加 -2/-3…，不静默覆盖。
func uniqueFavPath(dirAbs, base string) string {
	cand := filepath.Join(dirAbs, base+".kml")
	for i := 2; ; i++ {
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand
		}
		cand = filepath.Join(dirAbs, fmt.Sprintf("%s-%d.kml", base, i))
	}
}

// SaveFavorite 绑定：把条目 GeoJSON 序列化为 KML 保存到收藏目录的相对子目录（不弹保存框）。
// relDir 空=根目录；返回保存的相对路径。
func (a *App) SaveFavorite(geojson string, entryName string, relDir string) (string, error) {
	root, err := a.favoritesDir()
	if err != nil {
		return "", err
	}
	dirAbs, err := resolveFavRel(root, relDir)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dirAbs, 0755); err != nil {
		return "", fmt.Errorf("收藏子目录创建失败: %w", err)
	}
	var fc track.FeatureCollection
	if err := json.Unmarshal([]byte(geojson), &fc); err != nil {
		return "", fmt.Errorf("GeoJSON 解析失败: %w", err)
	}
	data, err := track.Write(&fc, "kml")
	if err != nil {
		return "", err
	}
	abs := uniqueFavPath(dirAbs, favFileName(entryName))
	if err := os.WriteFile(abs, data, 0644); err != nil {
		return "", fmt.Errorf("写入失败: %w", err)
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil {
		return "", err
	}
	return rel, nil
}

// PickFavoritesDir 绑定：原生目录选择对话框；取消返回 ""。
func (a *App) PickFavoritesDir() (string, error) {
	return openDir("选择收藏线路目录")
}

// OpenFavoritesDir 绑定：在系统文件管理器中打开收藏目录（macOS 访达 / Windows 资源管理器）。
func (a *App) OpenFavoritesDir() error {
	root, err := a.favoritesDir()
	if err != nil {
		return err
	}
	var cmd *exec.Cmd
	switch goruntime.GOOS {
	case "darwin":
		cmd = exec.Command("open", root)
	case "windows":
		cmd = exec.Command("explorer.exe", root)
	default:
		cmd = exec.Command("xdg-open", root)
	}
	return cmd.Start()
}

// ---------- 收藏目录管理（新建/移动/复制/删除） ----------

// validateFavDirName 校验新建目录名：非空白、不含 /\、不含 ..、无路径非法字符、根内不重名。
func validateFavDirName(root, parentRel, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("目录名不能为空")
	}
	if strings.Contains(name, "..") {
		return "", fmt.Errorf("目录名不能包含 ..")
	}
	if strings.ContainsAny(name, `/\`) {
		return "", fmt.Errorf("目录名不能包含 / 或 \\")
	}
	if strings.ContainsAny(name, `*?"<>|`) || strings.ContainsAny(name, "\r\n\t") {
		return "", fmt.Errorf("目录名含非法字符（* ? \" < > | 或控制字符）")
	}
	if strings.Trim(name, " .") == "" {
		return "", fmt.Errorf("目录名不能只有点和空格")
	}
	abs, err := resolveFavRel(root, filepath.Join(parentRel, name))
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(abs); err == nil {
		return "", fmt.Errorf("已存在同名目录或文件: %s", name)
	} else if !os.IsNotExist(err) {
		return "", err
	}
	return abs, nil
}

// CreateFavDir 绑定：在收藏根内 parentRel（空=根）下新建单层目录。返回新目录相对路径。
func (a *App) CreateFavDir(parentRel string, name string) (string, error) {
	root, err := a.favoritesDir()
	if err != nil {
		return "", err
	}
	abs, err := validateFavDirName(root, parentRel, name)
	if err != nil {
		return "", err
	}
	if err := os.Mkdir(abs, 0755); err != nil {
		return "", fmt.Errorf("创建目录失败: %w", err)
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil {
		return "", err
	}
	return rel, nil
}

// MoveFavEntry 绑定：移动收藏文件到目标目录（同目录无操作；目标同名拒绝不覆盖）。返回新相对路径。
func (a *App) MoveFavEntry(rel string, destDirRel string) (string, error) {
	root, err := a.favoritesDir()
	if err != nil {
		return "", err
	}
	src, err := resolveFavRel(root, rel)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(src)
	if err != nil {
		return "", fmt.Errorf("读取失败: %w", err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("只支持移动文件，不支持移动目录")
	}
	destDir, err := resolveFavRel(root, destDirRel)
	if err != nil {
		return "", err
	}
	if di, err := os.Stat(destDir); err != nil || !di.IsDir() {
		return "", fmt.Errorf("目标目录不存在")
	}
	srcDir := filepath.Dir(src)
	if srcDir == destDir {
		return "", fmt.Errorf("已在目标目录中，无需移动")
	}
	dest := filepath.Join(destDir, filepath.Base(src))
	if _, err := os.Stat(dest); err == nil {
		return "", fmt.Errorf("目标目录已存在同名文件「%s」，已取消（不覆盖）", filepath.Base(src))
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if err := os.Rename(src, dest); err != nil {
		return "", fmt.Errorf("移动失败: %w", err)
	}
	rel2, err := filepath.Rel(root, dest)
	if err != nil {
		return "", err
	}
	return rel2, nil
}

// CopyIntoFavorites 绑定：把外部绝对路径文件复制进收藏目标目录（支持多文件、部分失败逐项保留）。
// 仅普通 .kml/.gpx 文件（拒绝目录/symlink/不支持类型，不递归）；保留文件名扩展，重名自动 -2/-3 不覆盖；
// 只复制不删除源文件、不解析不载入。
// 返回 {"ok":N, "items":[{"name","rel"|"error"}]}。
func (a *App) CopyIntoFavorites(srcAbsJSON string, destDirRel string) (string, error) {
	var paths []string
	if err := json.Unmarshal([]byte(srcAbsJSON), &paths); err != nil {
		return "", fmt.Errorf("路径列表解析失败: %w", err)
	}
	root, err := a.favoritesDir()
	if err != nil {
		return "", err
	}
	destDir, err := resolveFavRel(root, destDirRel)
	if err != nil {
		return "", err
	}
	if di, err := os.Stat(destDir); err != nil || !di.IsDir() {
		return "", fmt.Errorf("目标目录不存在")
	}
	type item struct {
		Name  string `json:"name"`
		Rel   string `json:"rel,omitempty"`
		Error string `json:"error,omitempty"`
	}
	items := []item{}
	okCount := 0
	for _, src := range paths {
		name := filepath.Base(src)
		origExt := filepath.Ext(src)
		ext := strings.ToLower(origExt)
		it := item{Name: name}
		switch {
		case ext != ".kml" && ext != ".gpx":
			it.Error = fmt.Sprintf("不支持的文件类型 %q（仅 .kml/.gpx）", origExt)
		default:
			fi, err := os.Lstat(src)
			switch {
			case err != nil:
				it.Error = "读取失败: " + err.Error()
			case fi.Mode()&os.ModeSymlink != 0:
				it.Error = "不支持 symlink 源文件"
			case fi.IsDir():
				it.Error = "不支持目录（请拖入 .kml/.gpx 文件，不递归）"
			default:
				// 保留原文件名与扩展名（含大小写），重名自动 -2/-3
				dest := uniqueFavPathExt(destDir, strings.TrimSuffix(name, origExt), origExt)
				err := copyFile(src, dest)
				if err != nil {
					it.Error = "复制失败: " + err.Error()
				} else {
					rel, rerr := filepath.Rel(root, dest)
					if rerr != nil {
						it.Error = rerr.Error()
					} else {
						it.Rel = rel
						okCount++
					}
				}
			}
		}
		items = append(items, it)
	}
	out, err := json.Marshal(map[string]any{"ok": okCount, "items": items})
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// uniqueFavPathExt 同 uniqueFavPath，但保留任意扩展名。
func uniqueFavPathExt(dirAbs, base, ext string) string {
	cand := filepath.Join(dirAbs, base+ext)
	for i := 2; ; i++ {
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand
		}
		cand = filepath.Join(dirAbs, fmt.Sprintf("%s-%d%s", base, i, ext))
	}
}

// SaveFavoriteFile 绑定：文件级收藏——复制完整原始 KML/GPX 文件（保持格式、
// 全部线段与点位，不做 entry 序列化）到收藏目标目录。原始文件名清理后保留扩展名，
// 重名自动 -2/-3 不覆盖；源须为可读普通文件；目标严格限收藏根内。返回保存的相对路径。
func (a *App) SaveFavoriteFile(srcAbs string, originalName string, relDir string) (string, error) {
	root, err := a.favoritesDir()
	if err != nil {
		return "", err
	}
	dirAbs, err := resolveFavRel(root, relDir)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dirAbs, 0755); err != nil {
		return "", fmt.Errorf("收藏子目录创建失败: %w", err)
	}
	fi, err := os.Lstat(srcAbs)
	if err != nil {
		return "", fmt.Errorf("读取原始文件失败: %w", err)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("不支持 symlink 源文件")
	}
	if fi.IsDir() {
		return "", fmt.Errorf("不支持目录")
	}
	origExt := filepath.Ext(originalName)
	ext := strings.ToLower(origExt)
	if ext != ".kml" && ext != ".gpx" {
		return "", fmt.Errorf("不支持的文件类型 %q（仅 .kml/.gpx）", origExt)
	}
	base := favFileName(strings.TrimSuffix(originalName, origExt))
	dest := uniqueFavPathExt(dirAbs, base, ext)
	if err := copyFile(srcAbs, dest); err != nil {
		return "", fmt.Errorf("写入失败: %w", err)
	}
	rel, err := filepath.Rel(root, dest)
	if err != nil {
		return "", err
	}
	return rel, nil
}

func copyFile(src, dest string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dest, data, info.Mode().Perm())
}

// DeleteFavFile 绑定：删除收藏文件（仅文件；目录拒绝）。返回 "ok"。
func (a *App) DeleteFavFile(rel string) (string, error) {
	root, err := a.favoritesDir()
	if err != nil {
		return "", err
	}
	abs, err := resolveFavRel(root, rel)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("读取失败: %w", err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("目标是目录，文件删除拒绝")
	}
	if err := os.Remove(abs); err != nil {
		return "", fmt.Errorf("删除失败: %w", err)
	}
	return "ok", nil
}

// DeleteFavDir 绑定：删除收藏目录（仅真正空目录；根目录拒删；不递归）。返回 "ok"。
func (a *App) DeleteFavDir(rel string) (string, error) {
	if rel == "" || rel == "." {
		return "", fmt.Errorf("不能删除收藏根目录")
	}
	root, err := a.favoritesDir()
	if err != nil {
		return "", err
	}
	abs, err := resolveFavRel(root, rel)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("读取失败: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("目标是文件，目录删除拒绝")
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		return "", fmt.Errorf("读取目录失败: %w", err)
	}
	if len(entries) > 0 {
		return "", fmt.Errorf("目录非空（含 %d 项），仅空目录可删除（不递归）", len(entries))
	}
	if err := os.Remove(abs); err != nil {
		return "", fmt.Errorf("删除失败: %w", err)
	}
	return "ok", nil
}
