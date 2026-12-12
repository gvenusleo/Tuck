package app

import (
	"math"
	"os"
	"slices"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"liuyu.xin/tuck/internal/config"
)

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
	for _, field := range []struct{ label, value string }{
		{"终端主题", "Catppuccin Latte"},
		{"终端字体", "Menlo"},
		{"终端字号", "16"},
		{"面板宽度（DIP）", "10000"},
		{"面板高度（DIP）", "8000"},
	} {
		before := changes
		editField(t, tt, field.label, field.value)
		if changes == before {
			t.Fatalf("editing %s did not request a save", field.label)
		}
	}
	before := changes
	if err := tt.Click("下方"); err != nil {
		t.Fatal(err)
	}
	want := config.Config{Theme: "Catppuccin Latte", Font: "Menlo", FontSize: 16, Width: 10000, Height: 8000, TabPosition: config.TabsBottom}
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

func TestPreferencesNumberSaveDeferred(t *testing.T) {
	p := newPreferences()
	saves := 0
	// 与 savePreferences 一致：数值编辑期间只登记保存。
	p.save = func() {
		if p.editingNumber {
			p.pendingSave = true
			return
		}
		saves++
	}
	tt := ui.NewTester(p.view, settingsWidth, settingsHeight)
	editField(t, tt, "终端字号", "16")
	if saves != 0 || !p.pendingSave || p.fontSize.Peek() != 16 {
		t.Fatalf("number edit saved %d times, pending %v, size %v", saves, p.pendingSave, p.fontSize.Peek())
	}
	if err := tt.Click("终端主题"); err != nil {
		t.Fatal(err)
	}
	if saves != 1 || p.pendingSave {
		t.Fatalf("leaving the number input saved %d times, pending %v", saves, p.pendingSave)
	}
	checkSignals(t, tt)
}

func TestPreferencesMissingFont(t *testing.T) {
	c := config.Default()
	c.Font = "JetBrainsMono Nerd Font"
	p := newPreferences()
	p.resetDraft(c)
	saved := c
	p.save = func() { saved = p.draft() }
	tt := ui.NewTester(p.view, settingsWidth, settingsHeight)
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
			a.prefs.save = func() { a.prefs.busy = true }
			tt := ui.NewTester(a.prefs.view, settingsWidth, settingsHeight)
			editField(t, tt, field.label, field.value)
			if !a.prefs.busy || a.prefs.draft() == a.config.Peek() {
				t.Fatal("edit did not start saving")
			}
			a.finishPreferencesSave(a.prefs.draft(), nil, os.ErrPermission)
			tt.Frame()
			errorText := a.prefs.errorText.Peek()
			if a.prefs.busy || a.prefs.draft() != a.config.Peek() || errorText == "" || !tt.HasText(errorText) {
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
		a.prefs.save = func() { a.prefs.busy = true }
		tt := ui.NewTester(a.prefs.view, settingsWidth, settingsHeight)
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
		if a.prefs.busy {
			t.Fatal("restored segmented control still showed the unsaved choice")
		}
		checkSignals(t, tt)
	})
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
