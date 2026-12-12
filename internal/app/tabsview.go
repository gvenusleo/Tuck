package app

import (
	"fmt"
	"slices"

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

// tabReveal 是选中标签需要露出的时机：选中、标题变化或标签增减。
type tabReveal struct {
	selected bool
	label    string
	count    int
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
	selected := ui.NewSignal(-1)
	ui.Watch(func() int {
		active := a.activeID.Get()
		return slices.IndexFunc(a.sessions.Get(), func(sess *session) bool { return sess.id == active })
	}, func(i, _ int) { selected.Set(i) })
	tabs := ui.TabsBase(selected)
	tabs.List.Ref(&a.tabList).KeepFocus().Label("终端标签页").Scrollbars(false).
		Style(tabListStyle, s.Background(func() s.Color {
			background, _ := colors()
			return background
		})).
		ContextMenu(func(m *ui.Menu) { a.sessionMenu(m, a.activeID.Peek()) }).
		OnChange(func() {
			sessions := a.sessions.Peek()
			if i := selected.Peek(); i >= 0 && i < len(sessions) {
				// 标签栏通过键盘获得焦点时保留原生导航，不把焦点移回终端。
				keepTabFocus := a.tabList.FocusWithin()
				a.selectSession(sessions[i].id)
				if keepTabFocus {
					a.focusID.Set(0)
				}
			}
		}).
		Children(func() {
			ui.For(a.sessions, func(sess *session) uint64 { return sess.id }, func(sess *session) {
				a.tab(tabs, sess, colors)
			})
		})
}

func (a *app) tab(tabs *ui.TabsParts, sess *session, colors func() (s.Color, s.Color)) {
	name := func() (string, string) { return sess.name(slices.Index(a.sessions.Get(), sess)) }
	label := func() string { l, _ := name(); return l }
	tooltip := func() string { _, t := name(); return t }
	tab := tabs.Tab().Label(label).Tooltip(tooltip).Style(tabStyle, s.Dynamic(func() s.Attr {
		background, foreground := colors()
		return s.Of(
			s.TextColor(background.Mix(foreground, 0.82)),
			s.Hover(s.Background(background.Mix(foreground, 0.04))),
			s.Checked(s.Background(background.Mix(foreground, 0.08)), s.TextColor(foreground)),
		)
	})).ContextMenu(func(m *ui.Menu) { a.sessionMenu(m, sess.id) })
	tab.Children(func() { ui.Text(label).Style(tabTextStyle) })
	ui.Watch(func() tabReveal {
		return tabReveal{a.activeID.Get() == sess.id, label(), len(a.sessions.Get())}
	}, func(r, _ tabReveal) {
		if r.selected {
			tab.ScrollIntoView(ui.ScrollIntoViewOptions{})
		}
	})
}

func (a *app) sessionMenu(m *ui.Menu, target uint64) {
	sessions := a.sessions.Peek()
	m.Item("新建标签页").Shortcut(ui.Cmd, ui.KeyT).OnClick(a.newSession)
	m.Item("关闭标签页").Shortcut(ui.Cmd, ui.KeyW).Disabled(a.sessionIndex(target) < 0).
		OnClick(func() { a.closeSession(target) })
	m.Item("上一个标签页").Shortcut(ui.Cmd|ui.Shift, ui.KeyBracketLeft).Disabled(len(sessions) < 2).
		OnClick(func() { a.stepSession(-1) })
	m.Item("下一个标签页").Shortcut(ui.Cmd|ui.Shift, ui.KeyBracketRight).Disabled(len(sessions) < 2).
		OnClick(func() { a.stepSession(1) })
	m.Separator()
	for i, sess := range sessions {
		name, _ := sess.name(i)
		item := m.Item(fmt.Sprintf("%d  %s", i+1, name)).Checked(sess.id == a.activeID.Peek())
		if i < 8 {
			item.Shortcut(ui.Cmd, ui.Key1+ui.Key(i))
		} else if i == len(sessions)-1 {
			item.Shortcut(ui.Cmd, ui.Key9)
		}
		item.OnClick(func() { a.selectSession(sess.id) })
	}
}
