package app

import (
	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"liuyu.xin/tuck/internal/config"
)

var (
	panelStyle = s.Of(s.Width(s.Fill), s.Height(s.Fill))
	// 终端占满标签栏以外的空间。
	terminalStyle = s.Of(s.Width(s.Fill), s.Height(0), s.Grow(1))
)

func (a *app) view() {
	ui.Shortcut(ui.Cmd, ui.KeyT, a.newSession)
	ui.Shortcut(ui.Cmd, ui.KeyW, func() { a.closeSession(a.activeID.Peek()) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyBracketLeft, func() { a.stepSession(-1) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyBracketRight, func() { a.stepSession(1) })
	ui.Shortcut(ui.Cmd, ui.KeyComma, a.showSettings)
	for i := range 9 {
		ui.Shortcut(ui.Cmd, ui.Key1+ui.Key(i), func() {
			sessions := a.sessions.Peek()
			index := i
			if i == 8 {
				index = len(sessions) - 1
			}
			if index >= 0 && index < len(sessions) {
				a.selectSession(sessions[index].id)
			}
		})
	}
	ui.Column().Style(panelStyle).Children(func() {
		ui.Show(func() bool { return a.tabsShown(false) }, a.tabBar)
		// 视图身份绑定会话 ID，切换标签时重建视图，不复用其他会话的输入状态。
		ui.DynamicOn(a.activeID.Get, func(id uint64) {
			if i := a.sessionIndex(id); i >= 0 {
				terminal.View(a.sessions.Peek()[i].term).Style(terminalStyle).
					Label("当前终端").FocusBind(a.focusID, id)
			}
		})
		ui.Show(func() bool { return a.tabsShown(true) }, a.tabBar)
	})
}

// tabsShown 报告多会话时标签栏是否位于指定一侧。
func (a *app) tabsShown(bottom bool) bool {
	return len(a.sessions.Get()) > 1 && (a.config.Get().TabPosition == config.TabsBottom) == bottom
}
