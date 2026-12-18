package app

import (
	"fmt"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	tabListStyle = s.Of(s.Direction(s.Horizontal), s.Overflow(s.ScrollX),
		s.Width(s.Fill), s.Height(22), s.NoShrink(true))
	tabStyle = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Height(22),
		s.MinWidth(80), s.MaxWidth(180), s.Padding(0, 6))
	tabTextStyle = s.Of(s.SingleLine(true), s.FontSize(11), s.TextAlign(s.Center),
		s.Grow(1), s.MinWidth(0))
)

// 插件清空目录以及清空后重报同一目录时不会触发 OnDirChange。
// 仅在标签栏挂载期间核对插件状态，收起面板或只剩一个会话即停止。
func (a *app) followDirectories() {
	c := ui.Current()
	ui.WatchFunc(a.sessions.Get, func(sessions, _ []*session) {
		var cancel func()
		var refresh func()
		refresh = func() {
			for _, sess := range sessions {
				sess.refreshName()
			}
			cancel = c.After(time.Second, refresh)
		}
		refresh()
		ui.OnCleanup(func() { cancel() })
	}, nil)
}

func (a *app) tabBar() {
	c := ui.Current()
	// 背景、文字和选中态从终端主题取色，避免与终端产生色块分割。
	colors := func() (background, foreground s.Color) {
		if theme := a.theme.Get(); theme != nil {
			return theme.Background, theme.Foreground
		}
		t := c.Theme()
		return t.Background, t.Text
	}
	a.followDirectories()
	selected := ui.NewSignal(-1)
	tabs := ui.TabsBase(selected)
	items := make(map[uint64]ui.Element)
	tabs.List.KeepFocus().Label("终端标签页").Scrollbars(false).
		Style(tabListStyle, s.Background(func() s.Color {
			background, _ := colors()
			return background
		})).
		ContextMenu(func(m *ui.Menu) { a.sessionMenu(m, a.activeID.Peek()) }).
		OnChange(func() {
			sessions := a.sessions.Peek()
			if i := selected.Peek(); i >= 0 && i < len(sessions) {
				// 标签栏通过键盘获得焦点时保留原生导航，不把焦点移回终端。
				keepTabFocus := tabs.List.FocusWithin()
				a.selectSession(sessions[i].id)
				if keepTabFocus {
					a.focusID.Set(0)
				}
			}
		}).
		Children(func() {
			ui.For(a.sessions, func(sess *session) uint64 { return sess.id }, func(sess *session) {
				items[sess.id] = a.tab(tabs, sess, colors)
				ui.OnCleanup(func() { delete(items, sess.id) })
			})
		})
	// 标题更新可能早于布局。跟随实际尺寸变化，手动滚动时保留滚动位置。
	ui.WatchFunc(func() uint64 {
		for _, sess := range a.sessions.Get() {
			items[sess.id].Size().Get()
			sess.caption.Get()
		}
		return a.activeID.Get()
	}, func(id, _ uint64) {
		selected.Set(a.sessionIndex(id))
		items[id].ScrollIntoView(ui.ScrollIntoViewOptions{})
	}, nil)
}

func (a *app) tab(tabs *ui.TabsParts, sess *session, colors func() (s.Color, s.Color)) ui.Element {
	name := ui.NewMemo(func() tabName {
		n := sess.caption.Get()
		if n.label == "" {
			return n.at(slices.Index(a.sessions.Get(), sess))
		}
		return n
	})
	label := func() string { return name.Get().label }
	tooltip := func() string { return name.Get().tooltip }
	tab := tabs.Tab().Label(label).Tooltip(tooltip).Style(tabStyle, s.Dynamic(func() s.Attr {
		background, foreground := colors()
		return s.Of(
			s.TextColor(background.Mix(foreground, 0.82)),
			s.Hover(s.Background(background.Mix(foreground, 0.04))),
			s.Checked(s.Background(background.Mix(foreground, 0.08)), s.TextColor(foreground)),
		)
	})).ContextMenu(func(m *ui.Menu) { a.sessionMenu(m, sess.id) })
	tab.Children(func() { ui.Text(label).Style(tabTextStyle) })
	return tab
}

func (a *app) sessionMenu(m *ui.Menu, target uint64) {
	sessions := a.sessions.Peek()
	m.Item("新建标签页").Shortcut(ui.Cmd, ui.KeyT).OnClick(a.newSession)
	m.Item("关闭标签页").Shortcut(ui.Cmd, ui.KeyW).Disabled(a.sessionIndex(target) < 0).
		OnClick(func() { a.requestCloseSession(target) })
	m.Item("上一个标签页").Shortcut(ui.Cmd|ui.Shift, ui.KeyBracketLeft).Disabled(len(sessions) < 2).
		OnClick(func() { a.stepSession(-1) })
	m.Item("下一个标签页").Shortcut(ui.Cmd|ui.Shift, ui.KeyBracketRight).Disabled(len(sessions) < 2).
		OnClick(func() { a.stepSession(1) })
	m.Separator()
	for i, sess := range sessions {
		name := sess.caption.Peek().at(i).label
		item := m.Item(fmt.Sprintf("%d  %s", i+1, name)).Checked(sess.id == a.activeID.Peek())
		if i < 8 {
			item.Shortcut(ui.Cmd, ui.Key1+ui.Key(i))
		} else if i == len(sessions)-1 {
			item.Shortcut(ui.Cmd, ui.Key9)
		}
		item.OnClick(func() { a.selectSession(sess.id) })
	}
}
