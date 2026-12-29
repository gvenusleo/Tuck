package app

import (
	"math"
	"os"
	"runtime"
	"slices"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/apptest"
	"github.com/egoist/mygo/ui"
	"liuyu.xin/tuck/internal/config"
)

// 让生产代码中的主线程回调和登录项操作在模拟桌面上执行。
func TestMain(m *testing.M) {
	os.Exit(apptest.Run(m))
}

// editField 选中设置项的文字并输入新值，选择框随后选中第一个匹配项。
func editField(t *testing.T, tt *ui.Tester, label, value string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(value)
	if label == "终端主题" || label == "终端字体" {
		tt.Key(0, ui.KeyDown)
		tt.Key(0, ui.KeyEnter)
	}
}

func TestPreferences(t *testing.T) {
	p := newPreferences()
	p.themes.Set([]string{config.Default().Theme, "Catppuccin Latte"})
	fonts, installed := fontChoices([]ui.FontFamily{{Name: "Menlo", Monospaced: true}})
	p.fonts.Set(fonts)
	p.installedFonts.Set(installed)
	changes, loginChanges := 0, 0
	p.save = func() { changes++ }
	p.setOpenAtLogin = func() { loginChanges++ }
	tt := ui.NewTester(p.view, settingsWidth, settingsHeight)
	defer tt.Close()
	for _, field := range []struct {
		label, value string
		noIME        bool
	}{
		{"终端主题", "Catppuccin Latte", false},
		{"终端字体", "Menlo", false},
		{"终端字号", "16", true},
		{"面板宽度（DIP）", "10000", true},
		{"面板高度（DIP）", "8000", true},
	} {
		before := changes
		editField(t, tt, field.label, field.value)
		if active, off := tt.TextInputActive(); !active || off != field.noIME {
			t.Fatalf("%s TextInputActive() = (%v, %v); want (true, %v)", field.label, active, off, field.noIME)
		}
		if changes == before {
			t.Fatalf("editing %s did not request a save", field.label)
		}
	}
	wantSmoothing := true
	if runtime.GOOS == "darwin" {
		before := changes
		if err := tt.Click("字体平滑"); err != nil {
			t.Fatal(err)
		}
		if changes == before {
			t.Fatal("toggling font smoothing did not request a save")
		}
		wantSmoothing = false
	}
	before := changes
	if err := tt.Click("下方"); err != nil {
		t.Fatal(err)
	}
	want := config.Config{Theme: "Catppuccin Latte", Font: "Menlo", FontSize: 16, FontSmoothing: wantSmoothing, Width: 10000, Height: 8000, TabPosition: config.TabsBottom}
	if p.draft() != want || changes == before {
		t.Fatalf("preferences = %+v, changes = %d; want %+v and a save request", p.draft(), changes, want)
	}
	if err := tt.Click("通用"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("开机自启动") || tt.HasText("终端主题") {
		t.Fatalf("unexpected general tab: %v", tt.Texts())
	}
	if err := tt.Click("开机自启动"); err != nil {
		t.Fatal(err)
	}
	if !p.openAtLogin.Peek() || loginChanges != 1 {
		t.Fatalf("login switch = %v, callback count = %d", p.openAtLogin.Peek(), loginChanges)
	}
	if err := tt.Click("外观"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("终端主题") || p.draft() != want {
		t.Fatalf("tab switch lost preferences: %+v", p.draft())
	}
	checkSignals(t, tt)
}

func preferencesApp(t *testing.T, c config.Config) *app {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path, err := config.Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := config.Save(path, c); err != nil {
		t.Fatal(err)
	}
	a := newApp()
	if err := a.loadConfig(); err != nil {
		t.Fatal(err)
	}
	return a
}

// 触发后台写入的控件与写入完成回调共用模拟桌面的主线程。
func clickAndSave(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	var err error
	mygo.RunOnMain(func() { err = tt.Click(label) })
	if err != nil {
		t.Fatal(err)
	}
}

func checkSaved(t *testing.T, a *app, want config.Config) {
	t.Helper()
	// 最多有一次正在写入和一份排队快照。完成回调也要在主线程跑完。
	var saving bool
	for range 2 {
		mygo.RunOnMain(a.configWrites.Wait)
		mygo.RunOnMain(func() { saving = a.prefs.saving })
		if !saving {
			break
		}
	}
	if saving {
		t.Fatal("settings write did not finish")
	}
	got, err := config.Load(a.configPath)
	if err != nil || got != want {
		t.Fatalf("saved preferences = %+v, %v; want %+v", got, err, want)
	}
}

func TestPreferencesNumberSaveDeferred(t *testing.T) {
	for _, mode := range []string{"editing", "refocus"} {
		t.Run(mode, func(t *testing.T) {
			c := config.Default()
			a := preferencesApp(t, c)
			tt := ui.NewTester(a.settingsView, settingsWidth, settingsHeight)
			defer tt.Close()
			const width = "面板宽度（DIP）"
			if err := tt.Click(width); err != nil {
				t.Fatal(err)
			}
			if mode == "refocus" {
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Type("750")
				tt.SetWindowActive(false)
				mygo.RunOnMain(a.flushPreferences)
				c.Width = 750
				checkSaved(t, a, c)
				tt.SetWindowActive(true)
			}
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Type("8")
			if !tt.Focused(width) || a.prefs.draft().Width != 8 {
				t.Fatal("width did not receive the edit")
			}
			checkSaved(t, a, c)
			tt.Type("00")
			clickAndSave(t, tt, "终端主题")
			c.Width = 800
			checkSaved(t, a, c)
			checkSignals(t, tt)
		})
	}
}

func TestPreferencesPreserveFontSize(t *testing.T) {
	c := config.Default()
	c.FontSize = 12.5
	a := preferencesApp(t, c)
	tt := ui.NewTester(a.settingsView, settingsWidth, settingsHeight)
	defer tt.Close()
	clickAndSave(t, tt, "下方")
	c.TabPosition = config.TabsBottom
	checkSaved(t, a, c)
	if err := tt.Click("终端字号"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyUp)
	checkSaved(t, a, c)
	clickAndSave(t, tt, "通用")
	c.FontSize = 13.5
	checkSaved(t, a, c)
	checkSignals(t, tt)
}

func TestPreferencesSaveDuringLoginChange(t *testing.T) {
	c := config.Default()
	a := preferencesApp(t, c)
	// 同一主线程回调内修改外观，确保登录项操作尚未返回。
	mygo.RunOnMain(func() {
		a.prefs.openAtLogin.Set(true)
		a.setOpenAtLogin()
		a.prefs.tabPosition.Set(1)
		a.savePreferences()
	})
	c.TabPosition = config.TabsBottom
	checkSaved(t, a, c)
	if a.prefs.loginBusy.Peek() || !mygo.App.OpenAtLogin() {
		t.Fatal("login change did not complete")
	}
}

func TestPreferencesQueuedSave(t *testing.T) {
	for _, mode := range []string{"editing", "quit"} {
		t.Run(mode, func(t *testing.T) {
			c := config.Default()
			a := preferencesApp(t, c)
			mygo.RunOnMain(func() {
				a.prefs.width.Set(800)
				a.savePreferences()
				a.prefs.width.Set(900)
				a.savePreferences()
				a.prefs.editingNumber = true
				a.prefs.width.Set(1)
				a.savePreferences()
				if mode == "quit" {
					a.finishPendingWrites()
					a.quitting = true
				}
			})
			c.Width = 900
			if mode == "quit" {
				c.Width = 1
			}
			checkSaved(t, a, c)
		})
	}
}

func TestPreferencesMissingFont(t *testing.T) {
	c := config.Default()
	c.Font = "JetBrainsMono Nerd Font"
	p := newPreferences()
	p.resetDraft(c)
	saved := c
	p.save = func() { saved = p.draft() }
	tt := ui.NewTester(p.view, settingsWidth, settingsHeight)
	defer tt.Close()
	const warning = "找不到所选字体，当前使用系统等宽字体。"
	if tt.HasText(warning) {
		t.Fatal("showed a missing font warning before loading fonts")
	}
	fonts, installed := fontChoices([]ui.FontFamily{
		{Name: "Monaco", Monospaced: true},
		{Name: "Helvetica"},
		{Name: "Menlo", Monospaced: true},
	})
	p.fonts.Set(fonts)
	p.installedFonts.Set(installed)
	tt.Frame()
	if want := []string{systemFontLabel, "Menlo", "Monaco"}; !slices.Equal(p.fonts.Peek(), want) {
		t.Fatalf("font choices = %v; want %v", p.fonts.Peek(), want)
	}
	if !tt.HasText(warning) || p.draft().Font != c.Font || p.fontChoice.Peek() != c.Font || saved != c {
		t.Fatal("missing font did not show a warning and preserve the configured value")
	}
	editField(t, tt, "终端字体", systemFontLabel)
	if saved.Font != "monospace" || p.fontChoice.Peek() != systemFontLabel || tt.HasText(warning) {
		t.Fatalf("system font selection saved %q, displays %q; texts: %v", saved.Font, p.fontChoice.Peek(), tt.Texts())
	}
	checkSignals(t, tt)
}

func TestPreferencesSaveFailure(t *testing.T) {
	for _, field := range []struct{ label, value, original string }{
		{"终端主题", "Catppuccin Latte", config.Default().Theme},
		{"终端字体", "Menlo", systemFontLabel},
		{"面板宽度（DIP）", "1000", "720"},
	} {
		t.Run(field.label, func(t *testing.T) {
			a := newApp()
			a.prefs.themes.Set([]string{config.Default().Theme, "Catppuccin Latte"})
			a.prefs.fonts.Set([]string{systemFontLabel, "Menlo"})
			a.prefs.save = func() { a.prefs.saving = true }
			tt := ui.NewTester(a.prefs.view, settingsWidth, settingsHeight)
			defer tt.Close()
			editField(t, tt, field.label, field.value)
			if !a.prefs.saving || a.prefs.draft() == a.config.Peek() {
				t.Fatal("edit did not start saving")
			}
			a.finishPreferencesSave(a.prefs.draft(), nil, os.ErrPermission)
			tt.Frame()
			errorText := a.prefs.errorText.Peek()
			if a.prefs.saving || a.prefs.draft() != a.config.Peek() || errorText == "" || !tt.HasText(errorText) {
				t.Fatalf("failed save did not restore preferences: %+v, error %q", a.prefs.draft(), errorText)
			}
			if !tt.Focused(field.label) {
				if err := tt.Click(field.label); err != nil {
					t.Fatal(err)
				}
			}
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Key(ui.Cmd, ui.KeyC)
			if got := tt.Clipboard(); got != field.original {
				t.Fatalf("displayed value = %q; want %q after rollback", got, field.original)
			}
			checkSignals(t, tt)
		})
	}
	t.Run("标签栏位置", func(t *testing.T) {
		a := newApp()
		a.prefs.save = func() { a.prefs.saving = true }
		tt := ui.NewTester(a.prefs.view, settingsWidth, settingsHeight)
		defer tt.Close()
		if err := tt.Click("下方"); err != nil {
			t.Fatal(err)
		}
		a.finishPreferencesSave(a.prefs.draft(), nil, os.ErrPermission)
		tt.Frame()
		if a.prefs.draft().TabPosition != config.TabsTop || a.prefs.errorText.Peek() == "" {
			t.Fatal("failed save did not restore tab position")
		}
		if err := tt.Click("上方"); err != nil {
			t.Fatal(err)
		}
		if a.prefs.saving {
			t.Fatal("restored segmented control still showed the unsaved choice")
		}
		checkSignals(t, tt)
	})
	if runtime.GOOS == "darwin" {
		t.Run("字体平滑", func(t *testing.T) {
			a := newApp()
			a.prefs.save = func() { a.prefs.saving = true }
			tt := ui.NewTester(a.prefs.view, settingsWidth, settingsHeight)
			defer tt.Close()
			if err := tt.Click("字体平滑"); err != nil {
				t.Fatal(err)
			}
			a.finishPreferencesSave(a.prefs.draft(), nil, os.ErrPermission)
			tt.Frame()
			if !a.prefs.draft().FontSmoothing || a.prefs.errorText.Peek() == "" {
				t.Fatal("failed save did not restore font smoothing")
			}
			checkSignals(t, tt)
		})
	}
}

func TestPanelSize(t *testing.T) {
	for _, tc := range []struct {
		name          string
		width, height float64
		wantW, wantH  int
	}{
		{"default", 720, 420, 720, 420},
		{"wide", 10000, 420, 1408, 420},
		{"tall", 720, 8000, 720, 843},
		{"both", math.MaxFloat64, math.MaxFloat64, 1408, 843},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := config.Default()
			c.Width, c.Height = tc.width, tc.height
			w, h := panelSize(c, mygo.Rectangle{X: -1440, Y: 25, Width: 1440, Height: 875})
			if w != tc.wantW || h != tc.wantH {
				t.Fatalf("panel size = %d × %d; want %d × %d", w, h, tc.wantW, tc.wantH)
			}
		})
	}
}

func TestLoadConfigFallback(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path, err := config.Path()
	if err != nil {
		t.Fatal(err)
	}
	c := config.Default()
	c.Theme, c.Font, c.FontSize = "Tuck missing theme", "Menlo", 16
	if err := config.Save(path, c); err != nil {
		t.Fatal(err)
	}
	a := newApp()
	if err := a.loadConfig(); err != nil {
		t.Fatal(err)
	}
	got := a.config.Peek()
	if got.Theme != config.Default().Theme || got.Font != "Menlo" || a.theme.Peek() == nil || a.prefs.errorText.Peek() == "" {
		t.Fatalf("invalid theme fallback: %+v, error %q", got, a.prefs.errorText.Peek())
	}
	saved, err := config.Load(path)
	if err != nil || saved.Theme != "Tuck missing theme" {
		t.Fatalf("startup overwrote user's configuration: %+v, %v", saved, err)
	}
}
