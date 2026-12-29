package app

import (
	"cmp"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"liuyu.xin/tuck/internal/config"
)

// tabName 同时更新标签和悬停提示，避免混用两次回调的结果。
type tabName struct {
	label, tooltip string
}

type session struct {
	id      uint64
	term    *terminal.Terminal
	caption *ui.Signal[tabName]
	// startDir 是会上报目录的 shell 的启动目录，终端首次上报目录或标题后清空。
	startDir string
}

func newSessionState(id uint64) *session {
	return &session{id: id, caption: ui.NewSignal(tabName{})}
}

const (
	// terminalPaddingX 与终端插件的默认横向内边距一致；
	// terminalPaddingY 为负值，表示不留上下内边距。
	terminalPaddingX = 6
	terminalPaddingY = -1
	// maxMenuNameRunes 限制原生菜单中单个会话标题的字符数，避免过长标题撑宽整个菜单。
	maxMenuNameRunes = 48
)

func (s *session) currentName() tabName {
	if s.term == nil {
		return s.caption.Peek()
	}
	dir := s.term.Dir()
	title := strings.Join(strings.Fields(s.term.Title()), " ")
	// shell 到首个提示符才上报目录，此前沿用启动目录，避免新标签先显示默认名称。
	if dir != "" || title != "" {
		s.startDir = ""
	}
	if dir = cmp.Or(dir, s.startDir); dir != "" {
		label := strings.Join(strings.Fields(filepath.Base(dir)), " ")
		if home, err := os.UserHomeDir(); err == nil && filepath.Clean(dir) == filepath.Clean(home) {
			label = "~"
		}
		return tabName{label, dir}
	}
	return tabName{title, title}
}

// refreshName 在主线程读取插件的最新状态，迟到的通知不会覆盖新目录。
func (s *session) refreshName() {
	if s.term == nil {
		return
	}
	s.caption.Set(s.currentName())
}

func (s *session) menuLabel(index int) string {
	name := s.currentName().at(index).label
	if runes := []rune(name); len(runes) > maxMenuNameRunes {
		name = string(runes[:maxMenuNameRunes-1]) + "…"
	}
	return fmt.Sprintf("%d  %s", index+1, name)
}

// shellReportsDir 报告默认 shell 是否为插件 ShellIntegration 会上报目录的本地 zsh。
// 规则与插件一致：使用 $SHELL，未设置时 macOS 为 /bin/zsh。
func shellReportsDir() bool {
	shell := os.Getenv("SHELL")
	if shell == "" && runtime.GOOS == "darwin" {
		shell = "/bin/zsh"
	}
	return runtime.GOOS != "windows" && filepath.Base(shell) == "zsh"
}

func (n tabName) at(index int) tabName {
	if n.label != "" {
		return n
	}
	label := fmt.Sprintf("终端 %d", index+1)
	return tabName{label, label}
}

func (a *app) sessionIndex(id uint64) int {
	return slices.IndexFunc(a.sessions.Peek(), func(s *session) bool { return s.id == id })
}

func terminalFont(c config.Config) terminal.Font {
	family := c.Font
	if family != config.SystemFont {
		family += ", " + config.SystemFont
	}
	return terminal.Font{
		Family:      family,
		Size:        float32(c.FontSize),
		Antialiased: !c.FontSmoothing,
	}
}

func terminalFontChanged(previous, next config.Config) bool {
	return next.Font != previous.Font ||
		next.FontSize != previous.FontSize ||
		next.FontSmoothing != previous.FontSmoothing
}

func (a *app) terminalOptions(id uint64) terminal.Options {
	// Close 会等待插件回调。WhenReady 在应用就绪后异步投递到主线程。
	refresh := func(string) {
		mygo.App.WhenReady(func() { a.refreshSession(id) })
	}
	return terminal.Options{
		// 纵向不留白，文字紧贴标签栏；横向与插件默认值一致，和标签文字左对齐。
		Padding:          terminal.Padding{X: terminalPaddingX, Y: terminalPaddingY},
		Font:             terminalFont(a.config.Peek()),
		Theme:            a.theme.Peek(),
		ShellIntegration: true,
		// 复制选区时跳过 SGR 8 隐藏文本，确保复制内容与屏幕所见一致。
		CopyVisibleOnly: true,
		OnTitle:         refresh,
		OnDirChange:     refresh,
		// 插件自带的编辑项之后附加会话命令，与标签栏右键菜单一致。
		ContextMenu: func(m *ui.Menu) {
			m.Separator()
			a.sessionMenu(m, id)
		},
		OnExit: func(code int) {
			mygo.App.WhenReady(func() { a.sessionExited(id, code) })
		},
	}
}

func (a *app) newSession() {
	if a.quitting {
		return
	}
	a.nextSessionID++
	s := newSessionState(a.nextSessionID)
	term, err := terminal.New(a.terminalOptions(s.id))
	if err != nil {
		sessionError(err)
		return
	}
	s.term = term
	// 插件在未指定目录时从用户主目录启动 shell。
	if home, err := os.UserHomeDir(); err == nil && shellReportsDir() {
		s.startDir = home
		s.refreshName()
	}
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

func (a *app) openSession(id uint64) {
	if a.quitting || a.sessionIndex(id) < 0 {
		return
	}
	a.closeAsking.Set(false)
	a.selectSession(id)
	a.show()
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
	if a.closeTarget.Peek() == id {
		a.closeAsking.Set(false)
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

// requestCloseSession 处理用户发起的关闭。shell 通过 OSC 133 报告有命令在运行时先请求确认；
// 未报告状态的 shell 直接关闭。
func (a *app) requestCloseSession(id uint64) {
	i := a.sessionIndex(id)
	if i < 0 {
		return
	}
	if term := a.sessions.Peek()[i].term; term != nil &&
		term.ShellStatus().Phase == terminal.ShellRunning {
		a.closeTarget.Set(id)
		a.closeAsking.Set(true)
		return
	}
	a.closeSession(id)
}

func (a *app) refreshSession(id uint64) {
	if i := a.sessionIndex(id); !a.quitting && i >= 0 {
		a.sessions.Peek()[i].refreshName()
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
