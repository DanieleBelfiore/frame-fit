package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/disintegration/imaging"
)

func TestValidateJob(t *testing.T) {
	src := t.TempDir()
	file := filepath.Join(src, "a.jpg")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name, in, out string
		w, h          int
		wantOut       string
		wantErr       string
	}{
		{name: "default output inside source", in: src, w: 1280, h: 800, wantOut: filepath.Join(src, "Output")},
		{name: "explicit output", in: src, out: "/tmp/x", w: 1280, h: 800, wantOut: "/tmp/x"},
		{name: "empty source", in: "", w: 1280, h: 800, wantErr: "valid source folder"},
		{name: "missing source", in: filepath.Join(src, "nope"), w: 1280, h: 800, wantErr: "valid source folder"},
		{name: "source is a file", in: file, w: 1280, h: 800, wantErr: "valid source folder"},
		{name: "same folder", in: src, out: src, w: 1280, h: 800, wantErr: "must be different"},
		{name: "zero width", in: src, w: 0, h: 800, wantErr: "Invalid width"},
		{name: "zero height", in: src, w: 1280, h: 0, wantErr: "Invalid height"},
		{name: "too big", in: src, w: maxDimension + 1, h: 800, wantErr: "exceed maximum"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, out, err := validateJob(c.in, c.out, c.w, c.h)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("want error containing %q, got %v", c.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if out != c.wantOut {
				t.Fatalf("out = %q, want %q", out, c.wantOut)
			}
		})
	}
}

func TestParseArgs(t *testing.T) {
	o, err := parseArgs([]string{"/photos"})
	if err != nil {
		t.Fatal(err)
	}
	if o.in != "/photos" || o.out != "" || o.width != 1280 || o.height != 800 {
		t.Fatalf("defaults wrong: %+v", o)
	}

	o, err = parseArgs([]string{"-width", "1920", "-height", "1080", "-out", "/dst", "/photos"})
	if err != nil {
		t.Fatal(err)
	}
	if o.in != "/photos" || o.out != "/dst" || o.width != 1920 || o.height != 1080 {
		t.Fatalf("flags wrong: %+v", o)
	}

	if _, err := parseArgs([]string{}); err == nil {
		t.Fatal("no source: want error")
	}
	if _, err := parseArgs([]string{"/a", "/b"}); err == nil {
		t.Fatal("two sources: want error")
	}
}

func writeTestImage(t *testing.T, path string, w, h int) {
	t.Helper()
	img := imaging.New(w, h, color.NRGBA{R: 200, G: 100, B: 50, A: 255})
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := imaging.Save(img, path); err != nil {
		t.Fatal(err)
	}
}

func TestRunCLI(t *testing.T) {
	classifier, err := initClassifier()
	if err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	writeTestImage(t, filepath.Join(src, "landscape.jpg"), 400, 300)
	writeTestImage(t, filepath.Join(src, "trip", "portrait.png"), 300, 400)
	if err := os.WriteFile(filepath.Join(src, "notes.md"), []byte("skip me"), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout bytes.Buffer
	code := runCLI(classifier, []string{"-width", "160", "-height", "100", src}, &stdout)
	if code != 0 {
		t.Fatalf("exit code %d, output:\n%s", code, stdout.String())
	}
	if !strings.Contains(stdout.String(), "2 processed, 0 errors") {
		t.Fatalf("unexpected output:\n%s", stdout.String())
	}
	for _, rel := range []string{"landscape.jpg", filepath.Join("trip", "portrait.png")} {
		f, err := os.Open(filepath.Join(src, "Output", rel))
		if err != nil {
			t.Fatal(err)
		}
		cfg, _, err := image.DecodeConfig(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Width != 160 || cfg.Height != 100 {
			t.Fatalf("%s is %dx%d, want 160x100", rel, cfg.Width, cfg.Height)
		}
	}

	// A rerun must not reprocess the Output folder it wrote inside the source.
	stdout.Reset()
	if code := runCLI(classifier, []string{"-width", "160", "-height", "100", src}, &stdout); code != 0 || !strings.Contains(stdout.String(), "2 processed") {
		t.Fatalf("rerun: code %d, output:\n%s", code, stdout.String())
	}

	stdout.Reset()
	if code := runCLI(classifier, []string{filepath.Join(src, "missing")}, &stdout); code == 0 {
		t.Fatal("missing source: want non-zero exit code")
	}
}

// queueApp hands every fyne.Do call to the test, which runs them as the main thread would.
type queueApp struct {
	fyne.App
	queue chan func()
}

type queueDriver struct {
	fyne.Driver
	queue chan func()
}

func (a queueApp) Driver() fyne.Driver                 { return queueDriver{a.App.Driver(), a.queue} }
func (d queueDriver) DoFromGoroutine(f func(), _ bool) { d.queue <- f }

// Fyne widgets may change only on the main thread: a GUI run must touch them
// only through fyne.Do, never straight from its goroutines.
func TestGUIRunUpdatesWidgetsThroughFyneDo(t *testing.T) {
	app := queueApp{test.NewTempApp(t), make(chan func(), 100)}
	fyne.SetCurrentApp(app)

	classifier, err := initClassifier()
	if err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	writeTestImage(t, filepath.Join(src, "a.jpg"), 400, 300)
	writeTestImage(t, filepath.Join(src, "b.png"), 300, 400)
	if err := os.WriteFile(filepath.Join(src, "broken.jpg"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	entry := func(text string) *widget.Entry {
		e := widget.NewEntry()
		e.SetText(text)
		return e
	}
	ui := &uiState{
		startButton: widget.NewButton("", nil),
		stopButton:  widget.NewButton("", nil),
		statusLabel: widget.NewLabel(""),
		progressBar: widget.NewProgressBar(),
		errorLabel:  widget.NewLabel(""),
	}
	var cancel context.CancelFunc
	onStartPressed(ui, classifier, entry(src), entry(""), entry("160"), entry("100"), &cancel)

	last := ui.statusLabel.Text
	for ui.startButton.Disabled() {
		select {
		case update := <-app.queue:
			if ui.statusLabel.Text != last {
				t.Fatalf("status changed outside fyne.Do: %q", ui.statusLabel.Text)
			}
			update()
			last = ui.statusLabel.Text
		case <-time.After(20 * time.Second):
			t.Fatalf("no more fyne.Do calls and the run is not finished, status %q", ui.statusLabel.Text)
		}
	}
	if want := "Done! 2 processed, 1 errors."; ui.statusLabel.Text != want {
		t.Errorf("status = %q, want %q", ui.statusLabel.Text, want)
	}
	if !ui.errorLabel.Visible() || ui.progressBar.Visible() || !ui.stopButton.Disabled() {
		t.Error("end state wrong: want the error shown, the bar hidden and Stop disabled")
	}
}
