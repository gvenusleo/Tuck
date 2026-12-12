package app

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"liuyu.xin/tuck/internal/config"
)

// session 的标题与目录由终端回调在主线程写入，标签按信号刷新。
type session struct {
	id    uint64
	term  *terminal.Terminal
	title *ui.Signal[string]
	dir   *ui.Signal[string]
}

func newSessionState(id uint64) *session {
	return &session{id: id, title: ui.NewSignal(""), dir: ui.NewSignal("")}
}

const (
	// terminalPaddingX 与终端插件的默认横向内边距一致；
	// terminalPaddingY 为负值，表示不留上下内边距。
	terminalPaddingX = 6
	terminalPaddingY = -1
)

// name 返回标签的显示名与悬停提示：目录末段（家目录为 ~）与完整路径，
// 没有目录时用终端标题，再回退到按位置编号的名称。在绑定中调用时跟随信号更新。
func (s *session) name(index int) (label, tooltip string) {
	if dir := s.dir.Get(); dir != "" {
		label = filepath.Base(dir)
		if home, err := os.UserHomeDir(); err == nil && filepath.Clean(dir) == filepath.Clean(home) {
			label = "~"
		}
		return label, dir
	}
	if title := s.title.Get(); title != "" {
		return title, title
	}
	label = fmt.Sprintf("终端 %d", index+1)
	return label, label
}

func (a *app) sessionIndex(id uint64) int {
	return slices.IndexFunc(a.sessions.Peek(), func(s *session) bool { return s.id == id })
}

func terminalFont(c config.Config) terminal.Font {
	family := c.Font
	if family != config.SystemFont {
		family += ", " + config.SystemFont
	}
	return terminal.Font{Family: family, Size: float32(c.FontSize)}
}

func (a *app) newSession() {
	if a.quitting {
		return
	}
	// 会话 ID 同时用作界面 Key，必须高于现有会话，避免重复。
	for _, s := range a.sessions.Peek() {
		a.nextSessionID = max(a.nextSessionID, s.id)
	}
	a.nextSessionID++
	s := newSessionState(a.nextSessionID)
	term, err := terminal.New(terminal.Options{
		// 纵向不留白，文字紧贴标签栏；横向与插件默认值一致，和标签文字左对齐。
		Padding:          terminal.Padding{X: terminalPaddingX, Y: terminalPaddingY},
		Font:             terminalFont(a.config.Peek()),
		Theme:            a.theme.Peek(),
		ShellIntegration: true,
		OnTitle: func(title string) {
			go mygo.RunOnMain(func() { a.sessionTitleChanged(s.id, title) })
		},
		OnDirChange: func(dir string) {
			go mygo.RunOnMain(func() { a.sessionDirChanged(s.id, dir) })
		},
		OnExit: func(code int) {
			// Close 会等待终端回调返回，因此回调不能等待主线程。
			go mygo.RunOnMain(func() { a.sessionExited(s.id, code) })
		},
	})
	if err != nil {
		sessionError(err)
		return
	}
	s.term = term
	a.sessions.Set(append(slices.Clone(a.sessions.Peek()), s))
	a.selectSession(s.id)
}

func (a *app) selectSession(id uint64) {
	if a.quitting || a.sessionIndex(id) < 0 {
		return
	}
	a.activeID.Set(id)
	a.focusID.Set(id)
}

func (a *app) stepSession(delta int) {
	sessions := a.sessions.Peek()
	if n := len(sessions); n > 0 {
		i := (a.sessionIndex(a.activeID.Peek()) + delta + n) % n
		a.selectSession(sessions[i].id)
	}
}

func (a *app) closeSession(id uint64) {
	i := a.sessionIndex(id)
	if i < 0 {
		return
	}
	s := a.sessions.Peek()[i]
	// 先移除身份，忽略 Close 引发或已经排队的退出回调。
	rest := slices.Delete(slices.Clone(a.sessions.Peek()), i, i+1)
	a.sessions.Set(rest)
	if len(rest) == 0 {
		a.activeID.Set(0)
		a.focusID.Set(0)
		a.hide()
	} else if a.activeID.Peek() == id {
		a.selectSession(rest[min(i, len(rest)-1)].id)
	}
	if s.term != nil {
		if err := s.term.Close(); err != nil {
			log.Printf("关闭终端失败：%v", err)
		}
	}
}

func (a *app) sessionTitleChanged(id uint64, title string) {
	if i := a.sessionIndex(id); !a.quitting && i >= 0 {
		a.sessions.Peek()[i].title.Set(strings.Join(strings.Fields(title), " "))
	}
}

func (a *app) sessionDirChanged(id uint64, dir string) {
	if i := a.sessionIndex(id); !a.quitting && i >= 0 {
		a.sessions.Peek()[i].dir.Set(dir)
	}
}

func (a *app) sessionExited(id uint64, code int) {
	i := a.sessionIndex(id)
	if a.quitting || i < 0 {
		return
	}
	var err error
	if code < 0 {
		err = errors.New(a.sessions.Peek()[i].term.Text())
	}
	a.closeSession(id)
	if err != nil {
		sessionError(err)
	}
}

func sessionError(err error) {
	showError("无法启动终端", err, "好")
}
