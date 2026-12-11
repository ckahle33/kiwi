package term

import (
	"image/color"
	"os"
	"strings"
	"testing"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPlainTextRendered(t *testing.T) {
	tm := New(5, 20)
	tm.Write([]byte("hello\r\nworld"))
	l := tm.PlainLines()
	if !strings.HasPrefix(l[0], "hello") || !strings.HasPrefix(l[1], "world") {
		t.Fatalf("lines = %q", l)
	}
	if len(l) != 5 {
		t.Fatalf("want 5 lines, got %d", len(l))
	}
}

func TestCursorMoveAndClear(t *testing.T) {
	tm := New(5, 20)
	tm.Write([]byte("abc\x1b[2J\x1b[1;1Hx"))
	l := tm.PlainLines()
	if !strings.HasPrefix(l[0], "x") || strings.Contains(l[0], "abc") {
		t.Fatalf("line0 = %q", l[0])
	}
	if r, c := tm.Cursor(); r != 0 || c != 1 {
		t.Fatalf("cursor = %d,%d", r, c)
	}
}

func TestResizeKeepsContent(t *testing.T) {
	tm := New(5, 20)
	tm.Write([]byte("keepme"))
	tm.Resize(10, 40)
	l := tm.PlainLines()
	if len(l) != 10 || !strings.HasPrefix(l[0], "keepme") {
		t.Fatalf("lines = %q", l)
	}
}

func TestAltScreenEnterExit(t *testing.T) {
	tm := New(5, 20)
	tm.Write([]byte("main\x1b[?1049hALT"))
	if !strings.Contains(strings.Join(tm.PlainLines(), "\n"), "ALT") {
		t.Fatal("alt content missing")
	}
	tm.Write([]byte("\x1b[?1049l"))
	all := strings.Join(tm.PlainLines(), "\n")
	if !strings.Contains(all, "main") || strings.Contains(all, "ALT") {
		t.Fatalf("after exit: %q", all)
	}
}

func TestStyledLinesCarryEscapes(t *testing.T) {
	tm := New(3, 20)
	tm.Write([]byte("\x1b[31mred\x1b[0m"))
	if !strings.Contains(tm.Lines()[0], "\x1b[") {
		t.Fatalf("no styling in %q", tm.Lines()[0])
	}
}

func TestClaudeFixtureRendersTrustPrompt(t *testing.T) {
	tm := New(30, 100)
	tm.Write(fixture(t, "claude.bin")) // emulator queries must not deadlock the write
	if all := strings.Join(tm.PlainLines(), "\n"); !strings.Contains(all, "Yes, I trust this folder") {
		t.Fatalf("screen:\n%s", all)
	}
}

func TestGeminiFixtureRendersTrustDialog(t *testing.T) {
	tm := New(30, 100)
	tm.Write(fixture(t, "gemini.bin"))
	if all := strings.Join(tm.PlainLines(), "\n"); !strings.Contains(all, "Do you trust the files in this folder?") {
		t.Fatalf("screen:\n%s", all)
	}
}

func TestCursorCellIsReversedAndScreenUnchanged(t *testing.T) {
	tm := New(3, 20)
	tm.Write([]byte("abc"))
	before := tm.Lines()[0]
	withCursor := tm.LinesWithCursor()[0]
	if !strings.Contains(withCursor, "\x1b[7m") {
		t.Fatalf("no reverse-video cursor in %q", withCursor)
	}
	if got := tm.Lines()[0]; got != before {
		t.Fatalf("drawing the cursor changed the screen: %q vs %q", got, before)
	}
	if strings.Contains(before, "\x1b[7m") {
		t.Fatalf("plain Lines() contains a cursor: %q", before)
	}
}

func TestHiddenCursorIsNotDrawn(t *testing.T) {
	tm := New(3, 20)
	tm.Write([]byte("abc\x1b[?25l"))
	if strings.Contains(tm.LinesWithCursor()[0], "\x1b[7m") {
		t.Fatal("cursor drawn although the program hid it")
	}
}

func TestDefaultColorsAreReportedToPrograms(t *testing.T) {
	tm := New(3, 20)
	tm.SetColors(color.RGBA{0xc0, 0xca, 0xf5, 0xff}, color.RGBA{0x1a, 0x1b, 0x26, 0xff})
	r, g, b, _ := tm.Background().RGBA()
	if r>>8 != 0x1a || g>>8 != 0x1b || b>>8 != 0x26 {
		t.Fatalf("background = %x %x %x", r>>8, g>>8, b>>8)
	}
}
