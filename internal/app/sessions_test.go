package app

import (
	"io"
	"net"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"liuyu.xin/tuck/internal/config"
)

func TestTerminalFontFallback(t *testing.T) {
	c := config.Default()
	if terminalFont(c).Antialiased {
		t.Fatal("default terminal font disabled font smoothing")
	}
	c.FontSmoothing = false
	if !terminalFont(c).Antialiased {
		t.Fatal("disabling font smoothing did not set Antialiased")
	}
	if runtime.GOOS != "darwin" {
		t.Skip("checks Core Text font resolution")
	}
	c = config.Default()
	c.Font = "Tuck Test Missing Font 982b6f"
	font := terminalFont(c)
	fallback := ui.Shape("Wi", ui.Font{Family: font.Family, Size: font.Size})
	system := ui.Shape("Wi", ui.Font{Family: "monospace", Size: float32(c.FontSize)})
	if len(fallback) != 2 || len(system) != 2 || fallback[0].Advance <= 0 ||
		fallback[0].Advance != system[0].Advance || fallback[1].Advance != system[1].Advance ||
		fallback[0].Advance != fallback[1].Advance {
		t.Fatalf("missing font glyphs = %v; want system monospace advances from %v", fallback, system)
	}
}

// appWithSessions 返回持有指定会话的应用，会话没有终端。
func appWithSessions(ids ...uint64) *app {
	a := newApp()
	sessions := make([]*session, len(ids))
	for i, id := range ids {
		a.nextSessionID = max(a.nextSessionID, id)
		sessions[i] = newSessionState(id)
	}
	a.sessions.Set(sessions)
	return a
}

func TestSessionLifecycle(t *testing.T) {
	a := appWithSessions(1, 2, 3, 4)
	a.activeID.Set(2)
	a.closeSession(1)
	if a.activeID.Peek() != 2 {
		t.Fatal("closing a background session changed the active session")
	}
	a.closeSession(2)
	if a.activeID.Peek() != 3 {
		t.Fatal("closing the active session did not select its right neighbor")
	}
	a.selectSession(4)
	a.closeSession(4)
	if a.activeID.Peek() != 3 {
		t.Fatal("closing the last tab did not select its left neighbor")
	}
	a.sessionExited(2, -1)
	a.refreshSession(2)
	sessions := a.sessions.Peek()
	if len(sessions) != 1 || sessions[0].id != 3 || sessions[0].caption.Peek().at(0).label != "终端 1" {
		t.Fatal("stale callbacks changed a surviving session")
	}
	a.sessionExited(3, 0)
	if len(a.sessions.Peek()) != 0 || a.activeID.Peek() != 0 || a.focusID.Peek() != 0 {
		t.Fatal("last session exit left an active session")
	}
}

func testTerminal(t *testing.T, a *app, id uint64) (*terminal.Terminal, net.Conn) {
	t.Helper()
	conn, peer := net.Pipe()
	opts := a.terminalOptions(id)
	opts.Conn = conn
	opts.OnExit = nil
	term, err := terminal.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { term.Close(); peer.Close() })
	return term, peer
}

// 在模拟桌面跑完 Feed 排队的主线程通知，再交给 Tester 布局。
func feedTerminal(term *terminal.Terminal, output string) {
	term.Feed([]byte(output))
	mygo.RunOnMain(func() {})
}

func TestTabsReveal(t *testing.T) {
	for _, position := range []string{config.TabsTop, config.TabsBottom} {
		t.Run(position, func(t *testing.T) {
			a := appWithSessions(1, 2, 3, 4, 5)
			c := config.Default()
			c.TabPosition = position
			a.config.Set(c)
			for _, s := range a.sessions.Peek() {
				s.term, _ = testTerminal(t, a, s.id)
			}
			a.selectSession(5)
			const width = 240
			tt := ui.NewTester(a.view, width, 420)
			defer tt.Close()
			visible := func() bool {
				tt.Frame()
				r, ok := tt.Find("终端 5")
				return ok && r.W > 0 && r.X >= 0 && r.X+r.W <= width
			}
			if !visible() {
				t.Fatal("initial active tab is offscreen")
			}
			feedTerminal(a.sessions.Peek()[3].term, "\x1b]2;"+strings.Repeat("W", 35)+"\x07")
			if !visible() {
				t.Error("background rename pushed the active tab offscreen")
			}
			tt.Key(ui.Cmd, ui.Key1)
			tt.Key(ui.Cmd, ui.Key9)
			if !visible() {
				t.Fatal("selecting the last tab did not reveal it")
			}
			bar, _ := tt.Find("终端标签页")
			tt.Scroll(bar.Center(), -500, 0)
			if visible() {
				t.Fatal("scroll did not move the last tab offscreen")
			}
			tt.Key(ui.Cmd, ui.Key9)
			if !visible() {
				t.Error("reselecting the last tab did not reveal it")
			}
			checkSignals(t, tt)
		})
	}
}

func TestSessionDirectoryCleared(t *testing.T) {
	a := appWithSessions(1, 2)
	a.selectSession(1)
	term, _ := testTerminal(t, a, 1)
	a.sessions.Peek()[0].term = term
	a.sessions.Peek()[1].term, _ = testTerminal(t, a, 2)
	tt := ui.NewTester(a.view, 720, 420)
	defer tt.Close()
	const dir = "\x1b]7;file:///tmp/project\x07"
	for _, step := range []struct{ input, want string }{
		{"\x1b]2;editor\x07" + dir, "project"},
		{"\x1b]7;\x07", "editor"},
		{dir, "project"},
		{"\x1bc\x1b]2;notes\x07", "notes"},
	} {
		feedTerminal(term, step.input)
		tt.Advance(time.Second)
		if !tt.HasText(step.want) {
			t.Errorf("dir=%q title=%q, want %q in %v", term.Dir(), term.Title(), step.want, tt.Texts())
		}
	}
	checkSignals(t, tt)
}

func TestTabBarLifetime(t *testing.T) {
	a := appWithSessions(1, 2, 3)
	for _, s := range a.sessions.Peek() {
		s.term, _ = testTerminal(t, a, s.id)
	}
	a.selectSession(3)
	tt := ui.NewTester(a.view, 720, 420)
	defer tt.Close()
	tt.SetSystemMenus(true)
	if err := tt.RightClick("终端 1"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("关闭标签页"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.sessionIndex(1) >= 0 || a.activeID.Peek() != 3 || !tt.HasText("终端 2") || !tt.Focused("当前终端") {
		t.Fatalf("closing a background tab changed selection or numbering: %v", tt.Texts())
	}
	s := a.sessions.Peek()[1]
	feedTerminal(s.term, "\x1b]7;file:///tmp/project\x07")
	a.closeSession(2)
	tt.Frame()
	feedTerminal(s.term, "\x1b]7;\x07")
	tt.Advance(2 * time.Second)
	if s.caption.Peek().label != "project" {
		t.Fatal("removed tab bar kept polling the terminal")
	}
	next := newSessionState(4)
	next.term, _ = testTerminal(t, a, next.id)
	a.sessions.Set([]*session{s, next})
	tt.Frame()
	if !tt.HasText("终端 1") || tt.HasText("project") || !tt.Focused("当前终端") {
		t.Fatalf("remounted tab bar did not refresh: %v", tt.Texts())
	}
	checkSignals(t, tt)
}

func TestTabsView(t *testing.T) {
	for _, position := range []string{config.TabsTop, config.TabsBottom} {
		t.Run(position, func(t *testing.T) {
			a := newApp()
			c := config.Default()
			c.TabPosition = position
			a.config.Set(c)
			var peers []net.Conn
			var sessions []*session
			for id := uint64(1); id <= 2; id++ {
				term, peer := testTerminal(t, a, id)
				s := newSessionState(id)
				s.term = term
				sessions = append(sessions, s)
				peers = append(peers, peer)
			}
			a.sessions.Set(sessions)
			a.selectSession(1)
			tt := ui.NewTester(a.view, 720, 420)
			defer tt.Close()
			tab, _ := tt.Find("终端 1")
			term, _ := tt.Find("当前终端")
			if (tab.Y < term.Y) != (position == config.TabsTop) {
				t.Fatalf("wrong tab position: tab %+v, terminal %+v", tab, term)
			}
			if err := tt.Click("终端 2"); err != nil {
				t.Fatal(err)
			}
			if a.activeID.Peek() != 2 || !tt.Focused("当前终端") {
				t.Fatal("click did not select and focus the terminal")
			}
			tt.Type("echo")
			peers[1].SetReadDeadline(time.Now().Add(time.Second))
			buf := make([]byte, 4)
			if _, err := io.ReadFull(peers[1], buf); err != nil || string(buf) != "echo" {
				t.Fatalf("input did not reach the selected session: %q, %v", buf, err)
			}
			// shell 上报的目录与标题在下一帧更新标签名。
			feedTerminal(sessions[0].term, "\x1b]2;  vim   notes  \x07")
			tt.Frame()
			if !tt.HasText("vim notes") {
				t.Fatalf("title change did not rename the tab: %v", tt.Texts())
			}
			feedTerminal(sessions[0].term, "\x1b]7;file:///tmp/project\x07")
			tt.Frame()
			if !tt.HasText("project") || tt.HasText("vim notes") {
				t.Fatalf("directory change did not rename the tab: %v", tt.Texts())
			}
			tt.Key(ui.Cmd, ui.KeyW)
			if len(a.sessions.Peek()) != 1 || a.activeID.Peek() != 1 || !tt.Focused("当前终端") {
				t.Fatal("closing the active tab lost the surviving session or its focus")
			}
			if _, visible := tt.Find("终端标签页"); visible {
				t.Fatal("single session still showed the tab bar")
			}
			content, found := tt.Find("当前终端")
			if !found || content.Y != 0 || content.H != 420 {
				t.Fatalf("single session did not fill the panel: %+v", content)
			}
			tt.Key(ui.Cmd, ui.KeyW)
			if len(a.sessions.Peek()) != 0 || a.activeID.Peek() != 0 {
				t.Fatal("close shortcut did not remove the last session")
			}
			checkSignals(t, tt)
		})
	}
}

func TestSessionStartDir(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	a := appWithSessions(1, 2)
	for _, s := range a.sessions.Peek() {
		s.term, _ = testTerminal(t, a, s.id)
	}
	s := a.sessions.Peek()[1]
	s.startDir = home
	s.refreshName()
	a.selectSession(2)
	tt := ui.NewTester(a.view, 720, 420)
	defer tt.Close()
	// 标签栏挂载时和每秒核对时，shell 均尚未上报目录。
	tt.Advance(time.Second)
	if !tt.HasText("~") || tt.HasText("终端 2") {
		t.Fatalf("new tab showed the default name before its shell reported: %v", tt.Texts())
	}
	feedTerminal(s.term, "\x1b]7;file:///tmp/project\x07")
	tt.Frame()
	if !tt.HasText("project") {
		t.Fatalf("reported directory did not rename the tab: %v", tt.Texts())
	}
	feedTerminal(s.term, "\x1b]7;\x07")
	tt.Advance(time.Second)
	if !tt.HasText("终端 2") {
		t.Fatalf("start directory outlived the shell's report: %v", tt.Texts())
	}
	checkSignals(t, tt)
}

func TestCloseRunningSession(t *testing.T) {
	a := appWithSessions(1, 2, 3)
	for _, s := range a.sessions.Peek() {
		s.term, _ = testTerminal(t, a, s.id)
	}
	const prompt, command, done = "\x1b]133;A\x07\x1b]133;B\x07", "\x1b]133;C\x07", "\x1b]133;D;0\x07"
	sessions := a.sessions.Peek()
	feedTerminal(sessions[0].term, prompt+command)
	feedTerminal(sessions[1].term, prompt+command+done+prompt)
	a.selectSession(1)
	tt := ui.NewTester(a.view, 720, 420)
	defer tt.Close()
	const title = "要关闭这个标签页吗？"
	tt.Key(ui.Cmd, ui.KeyW)
	if len(a.sessions.Peek()) != 3 || !tt.HasText(title) || !tt.HasText("“终端 1”中仍有命令在运行") {
		t.Fatalf("closing a running session did not ask first: %v", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	if len(a.sessions.Peek()) != 3 || tt.HasText(title) || !tt.Focused("当前终端") {
		t.Fatal("cancel closed the session or lost the terminal focus")
	}
	tt.Key(ui.Cmd, ui.KeyW)
	if err := tt.Click("关闭"); err != nil {
		t.Fatal(err)
	}
	if a.sessionIndex(1) >= 0 || a.activeID.Peek() != 2 || tt.HasText(title) || !tt.Focused("当前终端") {
		t.Fatal("confirming did not close the running session")
	}
	// 命令结束后回到提示符，关闭不再确认。
	tt.Key(ui.Cmd, ui.KeyW)
	if a.sessionIndex(2) >= 0 || tt.HasText(title) {
		t.Fatal("closing an idle session asked for confirmation")
	}
	// 待确认的会话自行退出时收起确认框。
	feedTerminal(a.sessions.Peek()[0].term, prompt+command)
	tt.Key(ui.Cmd, ui.KeyW)
	a.sessionExited(3, 0)
	tt.Frame()
	if a.closeAsking.Peek() || tt.HasText(title) {
		t.Fatal("confirmation outlived its session")
	}
	checkSignals(t, tt)
}

func TestTerminalSessionMenu(t *testing.T) {
	a := appWithSessions(1, 2)
	for _, s := range a.sessions.Peek() {
		s.term, _ = testTerminal(t, a, s.id)
	}
	a.selectSession(1)
	tt := ui.NewTester(a.view, 720, 420)
	defer tt.Close()
	tt.SetSystemMenus(true)
	if err := tt.RightClick("当前终端"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("下一个标签页"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.activeID.Peek() != 2 || !tt.Focused("当前终端") {
		t.Fatal("terminal context menu did not switch sessions")
	}
	checkSignals(t, tt)
}

func TestTerminalCopyVisibleOnly(t *testing.T) {
	a := appWithSessions(1)
	term, _ := testTerminal(t, a, 1)
	a.sessions.Peek()[0].term = term
	a.selectSession(1)
	tt := ui.NewTester(a.view, 720, 420)
	defer tt.Close()
	feedTerminal(term, "\x1b[8m**\x1b[28mhello\x1b[8m**\x1b[0m")
	tt.Frame()
	tt.Command("selectAll")
	tt.Command("copy")
	if got := strings.TrimSpace(tt.Clipboard()); got != "hello" {
		t.Fatalf("copied text = %q; want %q without concealed SGR 8 characters", got, "hello")
	}
	checkSignals(t, tt)
}

func TestTrayMenu(t *testing.T) {
	a := appWithSessions(1)
	a.selectSession(1)
	closed := a.trayMenu(false)
	if closed.ItemByID("toggle").Label != "打开 Tuck" || closed.ItemByID("session-1") != nil {
		t.Fatalf("single-session closed tray menu unexpected: %v", closed.Items())
	}
	if open := a.trayMenu(true); open.ItemByID("toggle").Label != "收起 Tuck" {
		t.Fatalf("open tray menu toggle label = %q; want 收起 Tuck", open.ItemByID("toggle").Label)
	}

	a = appWithSessions(1, 2)
	for _, s := range a.sessions.Peek() {
		s.term, _ = testTerminal(t, a, s.id)
	}
	a.selectSession(1)
	feedTerminal(a.sessions.Peek()[0].term, "\x1b]7;file:///tmp/my%0Aproject\x07")
	feedTerminal(a.sessions.Peek()[1].term, "\x1b]2;"+strings.Repeat("x", maxMenuNameRunes+10)+"\x07")
	menu := a.trayMenu(false)
	first := menu.ItemByID("session-1")
	second := menu.ItemByID("session-2")
	if first == nil || second == nil {
		t.Fatalf("multi-session tray menu missing session items: %v", menu.Items())
	}
	if first.Label != "1  my project" || !first.Checked || first.Type != mygo.MenuItemRadio {
		t.Fatalf("first tray session item = %+v", first)
	}
	wantSecond := "2  " + strings.Repeat("x", maxMenuNameRunes-1) + "…"
	if second.Label != wantSecond || second.Checked || second.Type != mygo.MenuItemRadio {
		t.Fatalf("second tray session item = %+v; want label %q", second, wantSecond)
	}
	// 切换会话时应清除待确认关闭状态。
	a.closeAsking.Set(true)
	second.Click(second, nil)
	if a.activeID.Peek() != 2 || a.focusID.Peek() != 2 || a.closeAsking.Peek() {
		t.Fatalf("clicking tray session item selected active=%d focus=%d asking=%v; want 2, 2, false",
			a.activeID.Peek(), a.focusID.Peek(), a.closeAsking.Peek())
	}
	// 菜单弹出期间会话退出后，点击过期的菜单项不应切走或重建会话。
	a.closeSession(1)
	a.closeSession(2)
	first.Click(first, nil)
	if len(a.sessions.Peek()) != 0 || a.activeID.Peek() != 0 {
		t.Fatalf("clicking stale tray session item changed sessions=%d active=%d",
			len(a.sessions.Peek()), a.activeID.Peek())
	}
	// 仅含空白字符的目录名应回退到默认名称。
	ws := newSessionState(3)
	ws.term, _ = testTerminal(t, a, 3)
	feedTerminal(ws.term, "\x1b]7;file:///tmp/%20%20\x07")
	if got := ws.menuLabel(0); got != "1  终端 1" {
		t.Fatalf("whitespace directory menuLabel = %q; want %q", got, "1  终端 1")
	}
}

// checkSignals 确认视图没有只读一次的信号、不再运行的副作用或在绑定中写入的信号。
func checkSignals(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
	if e := tt.StaticEffects(); len(e) > 0 {
		t.Errorf("effects that read no signal: %v", e)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("signal writes outside handlers: %v", w)
	}
}
