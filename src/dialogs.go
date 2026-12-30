package main

import (
	"github.com/wailsapp/wails/v3/pkg/application"
)

// 本文件把 Wails v2 runtime 的原生对话框调用统一收敛到 v3 的
// application.Dialog API；返回空字符串表示用户取消。

// currentWindow 返回当前活动窗口；无窗口（测试/启动早期）时返回 nil。
func currentWindow() application.Window {
	app := application.Get()
	if app == nil {
		return nil
	}
	return app.Window.Current()
}

// openFile 单选文件（filters 可为空）。
func openFile(title string, filters []application.FileFilter) (string, error) {
	d := application.Get().Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:                title,
		Filters:              filters,
		CanChooseFiles:       true,
		CanChooseDirectories: false,
	})
	if w := currentWindow(); w != nil {
		d.AttachToWindow(w)
	}
	return d.PromptForSingleSelection()
}

// openFiles 多选文件。
func openFiles(title string, filters []application.FileFilter) ([]string, error) {
	d := application.Get().Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:                   title,
		Filters:                 filters,
		CanChooseFiles:          true,
		CanChooseDirectories:    false,
		AllowsMultipleSelection: true,
	})
	if w := currentWindow(); w != nil {
		d.AttachToWindow(w)
	}
	return d.PromptForMultipleSelection()
}

// openDir 选择目录（取消返回 ""）。
func openDir(title string) (string, error) {
	d := application.Get().Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:                title,
		CanChooseFiles:       false,
		CanChooseDirectories: true,
		CanCreateDirectories: true,
	})
	if w := currentWindow(); w != nil {
		d.AttachToWindow(w)
	}
	return d.PromptForSingleSelection()
}

// saveFile 保存文件对话框（取消返回 ""）。
func saveFile(title, defaultName string, filters []application.FileFilter) (string, error) {
	d := application.Get().Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{
		Title:    title,
		Filename: defaultName,
		Filters:  filters,
	})
	if w := currentWindow(); w != nil {
		d.AttachToWindow(w)
	}
	return d.PromptForSingleSelection()
}
