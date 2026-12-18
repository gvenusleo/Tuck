package app

import (
	"fmt"
	"slices"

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
	ui.Shortcut(ui.Cmd, ui.KeyW, func() { a.requestCloseSession(a.activeID.Peek()) })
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
	a.closeAlert()
}

// closeAlert 在关闭仍有命令运行的标签前请求确认，默认按钮为“取消”。
func (a *app) closeAlert() {
	message := func() string {
		sessions := a.sessions.Get()
		target := a.closeTarget.Get()
		i := slices.IndexFunc(sessions, func(s *session) bool { return s.id == target })
		if i < 0 {
			return ""
		}
		name := sessions[i].caption.Get().at(i).label
		return fmt.Sprintf("“%s”中仍有命令在运行，关闭后该命令将被终止。", name)
	}
	ui.AlertDialog(a.closeAsking, "要关闭这个标签页吗？", message,
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: "关闭", Destructive: true, OnClick: func() {
			a.closeSession(a.closeTarget.Peek())
		}},
	)
}

// tabsShown 报告多会话时标签栏是否位于指定一侧。
func (a *app) tabsShown(bottom bool) bool {
	return len(a.sessions.Get()) > 1 && (a.config.Get().TabPosition == config.TabsBottom) == bottom
}
