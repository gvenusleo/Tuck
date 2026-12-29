package app

import (
	"log"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"liuyu.xin/tuck/internal/config"
)

const (
	settingsWidth   = 520
	settingsHeight  = 440
	systemFontLabel = "系统等宽字体"
)

// preferences 的信号是设置窗口展示的草稿与状态，只在主线程写入。
type preferences struct {
	tab            *ui.Signal[int]
	theme          *ui.Signal[string]
	fontChoice     *ui.Signal[string]
	fontSize       *ui.Signal[float64]
	fontSmoothing  *ui.Signal[bool]
	tabPosition    *ui.Signal[int]
	width          *ui.Signal[float64]
	height         *ui.Signal[float64]
	formRevision   *ui.Signal[int]
	themes         *ui.Signal[[]string]
	fonts          *ui.Signal[[]string]
	installedFonts *ui.Signal[map[string]bool]
	openAtLogin    *ui.Signal[bool]
	loading        *ui.Signal[bool]
	errorText      *ui.Signal[string]
	loginBusy      *ui.Signal[bool]
	editingNumber  bool
	pendingSave    bool
	saving         bool
	queued         *config.Config
	save           func()
	setOpenAtLogin func()
}

func newPreferences() preferences {
	p := preferences{
		tab:            ui.NewSignal(0),
		theme:          ui.NewSignal(""),
		fontChoice:     ui.NewSignal(""),
		fontSize:       ui.NewSignal(0.0),
		fontSmoothing:  ui.NewSignal(true),
		tabPosition:    ui.NewSignal(0),
		width:          ui.NewSignal(0.0),
		height:         ui.NewSignal(0.0),
		formRevision:   ui.NewSignal(0),
		themes:         ui.NewSignalFunc[[]string](nil, nil),
		fonts:          ui.NewSignalFunc[[]string](nil, nil),
		installedFonts: ui.NewSignalFunc[map[string]bool](nil, nil),
		openAtLogin:    ui.NewSignal(false),
		loginBusy:      ui.NewSignal(false),
		loading:        ui.NewSignal(false),
		errorText:      ui.NewSignal(""),
	}
	p.resetDraft(config.Default())
	return p
}

func (a *app) loadConfig() error {
	var err error
	a.configPath, err = config.Path()
	if err != nil {
		return err
	}
	c, err := config.Load(a.configPath)
	if err != nil {
		a.prefs.errorText.Set("无法读取配置，已使用默认设置。")
		log.Printf("读取设置失败：%v", err)
	}
	theme, err := terminal.GhosttyTheme(c.Theme)
	if err != nil {
		a.prefs.errorText.Set("无法加载终端主题，已使用默认主题。")
		log.Printf("加载终端主题失败：%v", err)
		c.Theme = config.Default().Theme
		theme, err = terminal.GhosttyTheme(c.Theme)
		if err != nil {
			return err
		}
	}
	a.config.Set(c)
	a.theme.Set(theme)
	a.prefs.resetDraft(c)
	a.prefs.save = a.savePreferences
	a.prefs.setOpenAtLogin = a.setOpenAtLogin
	return nil
}

func (a *app) showSettings() {
	if a.quitting {
		return
	}
	a.hide()
	if a.settingsWindow != nil {
		a.settingsWindow.Show()
		a.settingsWindow.Focus()
		return
	}
	a.prefs.openAtLogin.Set(mygo.App.OpenAtLogin())
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:             "Tuck 设置",
		Width:             settingsWidth,
		Height:            settingsHeight,
		UseContentSize:    true,
		DisableResize:     true,
		DisableMinimize:   true,
		DisableMaximize:   true,
		DisableFullScreen: true,
		Content:           ui.View(a.settingsView),
	})
	a.settingsWindow = w
	w.OnBlur(a.flushPreferences)
	w.OnClose(func(*mygo.CloseEvent) { a.flushPreferences() })
	w.OnClosed(func() {
		if a.settingsWindow == w {
			a.settingsWindow = nil
		}
	})
	if a.prefs.fonts.Peek() == nil && !a.prefs.loading.Peek() {
		a.prefs.loading.Set(true)
		go func() {
			themes := terminal.GhosttyThemes()
			fonts, installed := fontChoices(ui.FontFamilies())
			mygo.App.WhenReady(func() {
				if a.quitting {
					return
				}
				a.prefs.themes.Set(themes)
				a.prefs.fonts.Set(fonts)
				a.prefs.installedFonts.Set(installed)
				a.prefs.loading.Set(false)
			})
		}()
	}
}

func fontChoices(families []ui.FontFamily) ([]string, map[string]bool) {
	options := []string{systemFontLabel}
	installed := make(map[string]bool, len(families))
	for _, f := range families {
		installed[strings.ToLower(f.Name)] = true
		if f.Monospaced {
			options = append(options, f.Name)
		}
	}
	slices.Sort(options[1:])
	return options, installed
}

func (p *preferences) resetDraft(c config.Config) {
	p.theme.Set(c.Theme)
	p.fontSize.Set(c.FontSize)
	p.fontSmoothing.Set(c.FontSmoothing)
	p.width.Set(c.Width)
	p.height.Set(c.Height)
	p.tabPosition.Set(tabPositionIndex(c.TabPosition))
	choice := c.Font
	if c.Font == config.SystemFont {
		choice = systemFontLabel
	}
	p.fontChoice.Set(choice)
}

// draft 返回表单当前的配置草稿。
func (p *preferences) draft() config.Config {
	font := p.fontChoice.Peek()
	if font == systemFontLabel {
		font = config.SystemFont
	}
	return config.Config{
		Theme:         p.theme.Peek(),
		Font:          font,
		FontSize:      p.fontSize.Peek(),
		FontSmoothing: p.fontSmoothing.Peek(),
		Width:         p.width.Peek(),
		Height:        p.height.Peek(),
		TabPosition:   tabPositionFor(p.tabPosition.Peek()),
	}
}

// missingFont 报告所选字体是否缺失，在绑定中调用时跟随字体列表与选择更新。
func (p *preferences) missingFont() bool {
	installed := p.installedFonts.Get()
	if installed == nil {
		return false
	}
	choice := p.fontChoice.Get()
	if choice == systemFontLabel {
		return false
	}
	// MyGo 接受用逗号分隔的字体族列表，也支持系统字体别名。
	for name := range strings.SplitSeq(choice, ",") {
		name = strings.ToLower(strings.Trim(strings.TrimSpace(name), `"'`))
		switch name {
		case config.SystemFont, "ui-monospace", "system-ui", "ui-sans-serif", "-apple-system", "blinkmacsystemfont", "sans-serif", "serif", "ui-serif":
			return false
		}
		if installed[name] {
			return false
		}
	}
	return true
}

// tabPositionIndex 与 tabPositionFor 在配置与分段控件之间转换：配置保存
// 可读的 top/bottom，控件使用 0/1 下标。
func tabPositionIndex(position string) int {
	if position == config.TabsBottom {
		return 1
	}
	return 0
}

func tabPositionFor(index int) string {
	if index == 1 {
		return config.TabsBottom
	}
	return config.TabsTop
}

func (a *app) savePreferences() {
	a.prefs.pendingSave = true
	if !a.prefs.editingNumber {
		a.flushPreferences()
	}
}

// 窗口失焦只提交当前草稿，输入框仍可能持有焦点。
func (a *app) flushPreferences() {
	if a.quitting || !a.prefs.pendingSave {
		return
	}
	a.prefs.pendingSave = false
	next := a.prefs.draft()
	if a.prefs.saving {
		// 只排队已提交的快照，继续编辑时的中间值留在草稿中。
		a.prefs.queued = &next
		return
	}
	a.writePreferences(next)
}

func (a *app) writePreferences(next config.Config) {
	path := a.configPath
	a.prefs.saving = true
	a.prefs.errorText.Set("")
	a.configWrites.Go(func() {
		theme, err := terminal.GhosttyTheme(next.Theme)
		if err == nil {
			err = config.Save(path, next)
		}
		if err != nil {
			log.Printf("保存设置失败：%v", err)
		}
		mygo.App.WhenReady(func() { a.finishPreferencesSave(next, theme, err) })
	})
}

// 退出时主线程不再处理完成回调，最后一份快照需在前一次写入结束后提交。
func (a *app) finishPendingWrites() {
	a.flushPreferences()
	a.configWrites.Wait()
	if next := a.prefs.queued; next != nil {
		a.prefs.queued = nil
		a.writePreferences(*next)
		a.configWrites.Wait()
	}
}

func (a *app) finishPreferencesSave(next config.Config, theme *terminal.Theme, err error) {
	a.prefs.saving = false
	if a.quitting {
		return
	}
	if err != nil {
		a.prefs.queued = nil
		a.prefs.resetDraft(a.config.Peek())
		a.prefs.pendingSave = false
		// 重建表单，清除原生输入框持有的未保存文字。
		a.prefs.formRevision.Update(func(n int) int { return n + 1 })
		a.prefs.errorText.Set("设置未保存，请检查主题或配置文件权限。")
	} else {
		previous := a.config.Peek()
		a.config.Set(next)
		a.theme.Set(theme)
		for _, s := range a.sessions.Peek() {
			if terminalFontChanged(previous, next) {
				s.term.SetFont(terminalFont(next))
			}
			if next.Theme != previous.Theme {
				s.term.SetTheme(theme, nil)
			}
		}
	}
	if queued := a.prefs.queued; queued != nil {
		a.prefs.queued = nil
		a.writePreferences(*queued)
	}
}

func (a *app) setOpenAtLogin() {
	if a.quitting || a.prefs.loginBusy.Peek() {
		return
	}
	enabled := a.prefs.openAtLogin.Peek()
	a.prefs.loginBusy.Set(true)
	a.prefs.errorText.Set("")
	// MyGo 的登录项 API 在主线程执行，独立于配置文件写入。
	mygo.App.WhenReady(func() {
		if a.quitting {
			return
		}
		err := mygo.App.SetOpenAtLogin(enabled)
		a.prefs.openAtLogin.Set(mygo.App.OpenAtLogin())
		a.prefs.loginBusy.Set(false)
		if err != nil {
			a.prefs.errorText.Set("无法更改开机启动，请在系统设置中检查登录项。")
			log.Printf("更改开机启动失败：%v", err)
		}
	})
}
