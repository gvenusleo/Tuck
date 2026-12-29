package app

import (
	"math"
	"runtime"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"liuyu.xin/tuck/internal/config"
)

// pickerWidth 容纳主题与字体名称，超长时由输入框自行截断。
const pickerWidth = 220

var (
	settingsPage = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24), s.Gap(24))
	settingsTabs = s.Of(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center))
	mutedText    = s.TextColor(s.Palette.TextMuted)
)

func (a *app) settingsView() {
	ui.Shortcut(ui.Cmd, ui.KeyW, func() {
		if a.settingsWindow != nil {
			a.settingsWindow.Close()
		}
	})
	a.prefs.view()
}

func (p *preferences) view() {
	ui.Column().Style(settingsPage).Children(func() {
		ui.Row().Style(settingsTabs).Children(func() {
			ui.Segmented(p.tab, "外观", "通用").Label("设置分类")
		})
		// 切换分类或保存失败时重建表单，清除输入框中未保存的文字。
		ui.DynamicOn(func() [2]int { return [2]int{p.tab.Get(), p.formRevision.Get()} }, func(key [2]int) {
			ui.Form(func() {
				if key[0] == 0 {
					p.appearanceFields()
				} else {
					ui.Field("开机自启动", func() {
						ui.Switch(p.openAtLogin, "").Disabled(p.loginBusy).OnChange(p.setOpenAtLogin)
					})
				}
			}).Style(s.AlignSelf(s.Center)).Disabled(p.loading)
		})
		ui.Spacer()
		ui.Dynamic(p.status)
	})
}

func (p *preferences) appearanceFields() {
	ui.Field("终端主题", func() {
		ui.Combobox(p.theme, p.themes).Style(s.Width(pickerWidth)).OnChange(p.save)
	})
	ui.Field("终端字体", func() {
		ui.Combobox(p.fontChoice, p.fonts).Style(s.Width(pickerWidth)).OnChange(p.save)
	})
	var numbers []ui.Element
	ui.Field("终端字号", func() {
		// 保留配置与输入的小数位，增减仍为 1 DIP；禁用输入法组字以便直接输入数字与小数点。
		input := ui.NumberInput(p.fontSize, config.MinFontSize, config.MaxFontSize, 1,
			ui.NumberInputOptions{KeepPrecision: true})
		input.Input().InputMethod(false)
		numbers = append(numbers, input.OnChange(p.save))
	})
	if runtime.GOOS == "darwin" {
		ui.Field("字体平滑", func() {
			ui.Switch(p.fontSmoothing, "").OnChange(p.save)
		})
	}
	ui.Field("标签栏位置", func() {
		ui.Segmented(p.tabPosition, "上方", "下方").Style(s.AlignSelf(s.Start)).OnChange(p.save)
	})
	dimension := func(label string, value *ui.Signal[float64]) {
		ui.Field(label, func() {
			input := ui.NumberInput(value, 1, math.MaxFloat64, 10)
			input.Input().InputMethod(false)
			numbers = append(numbers, input.OnChange(p.save))
		})
	}
	dimension("面板宽度（DIP）", p.width)
	dimension("面板高度（DIP）", p.height)
	// 数值编辑期间只更新草稿，焦点离开数值输入区域后再保存。
	ui.Watch(func() bool {
		editing := false
		for _, input := range numbers {
			editing = input.FocusWithin() || editing
		}
		return editing
	}, func(editing, _ bool) {
		p.editingNumber = editing
		if !editing && p.pendingSave {
			p.save()
		}
	})
	ui.OnCleanup(func() { p.editingNumber = false })
}

func (p *preferences) status() {
	switch {
	case p.errorText.Get() != "":
		ui.Text(p.errorText.Get()).Style(s.TextColor(s.Palette.Danger))
	case p.loading.Get():
		ui.Text("正在加载设置…").Style(mutedText)
	case p.tab.Get() == 0 && p.missingFont():
		ui.Text("找不到所选字体，当前使用系统等宽字体。").Style(mutedText)
	}
}
