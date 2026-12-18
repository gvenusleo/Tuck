package app

import (
	"log"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"liuyu.xin/tuck/internal/config"
)

// app 的信号由面板视图读取，只在主线程写入。
type app struct {
	tray           *mygo.Tray
	panel          *mygo.Window
	settingsWindow *mygo.Window
	sessions       *ui.Signal[[]*session]
	activeID       *ui.Signal[uint64]
	nextSessionID  uint64
	// focusID 是期望获得焦点的会话，0 表示焦点不在终端。
	focusID      *ui.Signal[uint64]
	theme        *ui.Signal[*terminal.Theme]
	config       *ui.Signal[config.Config]
	configPath   string
	configWrites sync.WaitGroup
	prefs        preferences
	quitting     bool
	// closeAsking 显示关闭确认框，closeTarget 是待确认关闭的会话。
	closeAsking *ui.Signal[bool]
	closeTarget *ui.Signal[uint64]
}

func newApp() *app {
	return &app{
		// 会话列表每次替换为新切片，不比较内容。
		sessions: ui.NewSignalFunc[[]*session](nil, nil),
		// 重选当前标签也要露出它。DynamicOn 仍只在 ID 变化时重建终端视图。
		activeID: ui.NewSignalFunc[uint64](0, nil),
		focusID:  ui.NewSignal[uint64](0),
		theme:    ui.NewSignal[*terminal.Theme](nil),
		config:   ui.NewSignal(config.Default()),
		prefs:    newPreferences(),
		// 关闭确认不跨越面板的收起与展开。
		closeAsking: ui.NewSignal(false),
		closeTarget: ui.NewSignal[uint64](0),
	}
}

func (a *app) run() error {
	mygo.App.SetName("Tuck")
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	if !mygo.App.RequestSingleInstanceLock() {
		return nil
	}
	if err := a.loadConfig(); err != nil {
		return err
	}
	mygo.App.OnSecondInstance(func([]string, string) { mygo.App.WhenReady(a.show) })
	mygo.App.OnActivate(func(visible bool) {
		if !visible {
			mygo.App.WhenReady(a.show)
		}
	})
	mygo.App.OnDidBecomeActive(func() {
		if a.settingsWindow != nil && !a.prefs.loginBusy.Peek() {
			a.prefs.openAtLogin.Set(mygo.App.OpenAtLogin())
		}
	})
	// 浮窗关闭后，会话和托盘仍需继续运行。
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		a.finishPendingWrites()
		a.quitting = true
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { a.close() })
	mygo.App.WhenReady(a.ready)
	return mygo.App.Run()
}

func (a *app) close() {
	a.quitting = true
	mygo.GlobalShortcut.Unregister(toggleShortcut)
	a.hide()
	for len(a.sessions.Peek()) > 0 {
		a.closeSession(a.sessions.Peek()[0].id)
	}
	if a.tray != nil {
		a.tray.Destroy()
		a.tray = nil
	}
}

func (a *app) fail(message string, err error) {
	// 错误对话框运行嵌套事件循环，期间不再接受打开请求。
	a.quitting = true
	showError(message, err, "退出")
	mygo.App.Quit()
}

// showError 记录错误原因并显示系统对话框。
func showError(message string, err error, buttons ...string) {
	log.Printf("%s：%v", message, err)
	if _, dialogErr := mygo.Dialog.Message(mygo.MessageOptions{
		Type:    mygo.MessageError,
		Title:   "Tuck",
		Message: message,
		Detail:  err.Error(),
		Buttons: buttons,
	}); dialogErr != nil {
		log.Printf("显示错误对话框失败：%v", dialogErr)
	}
}

// Run 启动 Tuck 并运行原生事件循环。
func Run() error {
	return newApp().run()
}
