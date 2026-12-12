package app

import (
	"io"
	"net"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"liuyu.xin/tuck/internal/config"
)

func TestTerminalFontFallback(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("checks Core Text font resolution")
	}
	c := config.Default()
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
	a.sessionTitleChanged(2, "stale title")
	a.sessionDirChanged(2, "/tmp")
	sessions := a.sessions.Peek()
	label, _ := sessions[0].name(0)
	if len(sessions) != 1 || sessions[0].id != 3 || label != "终端 1" {
		t.Fatal("stale callbacks changed a surviving session")
	}
	a.sessionExited(3, 0)
	if len(a.sessions.Peek()) != 0 || a.activeID.Peek() != 0 || a.focusID.Peek() != 0 {
		t.Fatal("last session exit left an active session")
	}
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
				conn, peer := net.Pipe()
				term, err := terminal.New(terminal.Options{Conn: conn})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { term.Close(); peer.Close() })
				s := newSessionState(id)
				s.term = term
				sessions = append(sessions, s)
				peers = append(peers, peer)
			}
			a.sessions.Set(sessions)
			a.selectSession(1)
			tt := ui.NewTester(a.view, 720, 420)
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
			a.sessionTitleChanged(1, "  vim   notes  ")
			tt.Frame()
			if !tt.HasText("vim notes") {
				t.Fatalf("title change did not rename the tab: %v", tt.Texts())
			}
			a.sessionDirChanged(1, "/tmp/project")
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
