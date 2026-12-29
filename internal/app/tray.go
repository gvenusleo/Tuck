package app

import (
	_ "embed"
	"fmt"
	"log"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"liuyu.xin/tuck/internal/config"
)

const toggleShortcut = "Alt+Space"

//go:embed resources/tray.png
var trayIcon []byte

func (a *app) ready() {
	// 面板收起后禁用 App Nap，仍允许系统正常休眠。
	release := mygo.Power.KeepRunning("保持 Tuck 后台终端运行")
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { release() })
	if runtime.GOOS == "darwin" {
		// 原生菜单先于视图处理 ⌘W；按收到命令的窗口区分标签与设置。
		mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
			{Role: mygo.RoleAppMenu},
			{Label: "文件", Submenu: []*mygo.MenuItem{{
				Label: "关闭", Accelerator: "CmdOrCtrl+W",
				Click: func(_ *mygo.MenuItem, w *mygo.Window) { a.closeFromMenu(w) },
			}}},
			{Role: mygo.RoleEditMenu},
			{Role: mygo.RoleViewMenu},
			{Role: mygo.RoleWindowMenu},
		}))
	}
	var err error
	a.tray, err = mygo.NewTray(mygo.TrayOptions{
		Icon:           trayIcon,
		IconIsTemplate: true,
		ToolTip:        "Tuck",
	})
	if err != nil {
		a.fail("无法创建托盘图标", err)
		return
	}
	// 菜单栏项只有图标，读屏需要单独的名称。
	a.tray.SetAccessibilityLabel("Tuck")
	if err := mygo.GlobalShortcut.Register(toggleShortcut, a.toggle); err != nil {
		log.Printf("注册 Option+空格快捷键失败：%v", err)
	}
	if runtime.GOOS == "linux" {
		a.tray.SetMenu(a.trayMenu(false))
		a.tray.OnMenuWillOpen(func() { a.tray.SetMenu(a.trayMenu(a.panel != nil)) })
		return
	}
	a.tray.OnClick(a.toggle)
	a.tray.OnRightClick(func() {
		a.hide()
		// macOS 设置常驻菜单会接管左键点击，因此只在右键弹出期间设置。
		a.tray.SetMenu(a.trayMenu(false))
		defer a.tray.SetMenu(nil)
		a.tray.PopUpMenu()
	})
}

func (a *app) trayMenu(panelOpen bool) *mygo.Menu {
	toggle := &mygo.MenuItem{
		ID:    "toggle",
		Label: "打开 Tuck",
		Click: func(*mygo.MenuItem, *mygo.Window) { a.show() },
	}
	if panelOpen {
		toggle.Label = "收起 Tuck"
		toggle.Click = func(*mygo.MenuItem, *mygo.Window) { a.hide() }
	}
	items := []*mygo.MenuItem{toggle}
	if sessions := a.sessions.Peek(); len(sessions) > 1 {
		items = append(items, mygo.Separator())
		activeID := a.activeID.Peek()
		for i, sess := range sessions {
			id := sess.id
			label := sess.menuLabel(i)
			if runtime.GOOS == "windows" {
				// Win32 原生菜单将 & 视为助记符前缀，展示会话名时需转义。
				label = strings.ReplaceAll(label, "&", "&&")
			}
			items = append(items, &mygo.MenuItem{
				ID:      fmt.Sprintf("session-%d", id),
				Label:   label,
				Type:    mygo.MenuItemRadio,
				Checked: id == activeID,
				Click:   func(*mygo.MenuItem, *mygo.Window) { a.openSession(id) },
			})
		}
		items = append(items, mygo.Separator())
	}
	items = append(items,
		// 快捷键与面板内的 ⌘, 一致；右键菜单只在弹出期间设置，不占用全局按键。
		&mygo.MenuItem{
			ID:          "settings",
			Label:       "设置…",
			Accelerator: "CmdOrCtrl+,",
			Click:       func(*mygo.MenuItem, *mygo.Window) { a.showSettings() },
		},
		mygo.Separator(),
		&mygo.MenuItem{
			ID:    "quit",
			Label: "退出 Tuck",
			Role:  mygo.RoleQuit,
		},
	)
	return mygo.NewMenu(items)
}

func (a *app) closeFromMenu(w *mygo.Window) {
	// NSPopover 不登记为 MyGo 的 FocusedWindow，原生菜单可能传入 nil。
	if w == nil {
		w = a.panel
	}
	if w != nil && w == a.panel {
		a.requestCloseSession(a.activeID.Peek())
	} else if w != nil {
		w.Close()
	}
}

func (a *app) toggle() {
	if a.panel != nil {
		a.hide()
		return
	}
	a.show()
}

func (a *app) show() {
	if a.quitting || a.tray == nil || a.panel != nil {
		return
	}
	if len(a.sessions.Peek()) == 0 {
		a.newSession()
		if len(a.sessions.Peek()) == 0 {
			return
		}
	}
	a.focusID.Set(a.activeID.Peek())
	anchor := a.tray.Bounds()
	display := mygo.Screen.DisplayNearestPoint(mygo.Point{
		X: anchor.X + anchor.Width/2,
		Y: anchor.Y + anchor.Height/2,
	})
	if anchor.Width == 0 || anchor.Height == 0 {
		display = mygo.Screen.PrimaryDisplay()
	}
	width, height := panelSize(a.config.Peek(), display.WorkArea)
	panel := mygo.NewFlyout(mygo.FlyoutOptions{
		Tray:      a.tray,
		Placement: mygo.PlacementBottom,
		Gap:       4,
		Width:     width,
		Height:    height,
		Focusable: true,
		Shadow:    true,
		Popover:   true,
		Content:   ui.View(a.view),
	})
	a.panel = panel
	panel.OnClosed(func() {
		// 收起面板即放弃未完成的关闭确认，下次展开不再弹出。
		a.closeAsking.Set(false)
		if a.panel == panel {
			a.panel = nil
		}
	})
}

func panelSize(c config.Config, area mygo.Rectangle) (int, int) {
	// 为系统浮窗的箭头和边框在可用区域四周各预留 16 DIP。
	const inset = 16
	width := min(c.Width, float64(max(1, area.Width-2*inset)))
	height := min(c.Height, float64(max(1, area.Height-2*inset)))
	return int(width), int(height)
}

func (a *app) hide() {
	if a.panel != nil {
		a.panel.Close()
	}
}
