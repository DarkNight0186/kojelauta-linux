package main

import (
	"bufio"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// The native window is a small GTK program (window/window.c) inside this one. It gets the state as lines on stdin and
// answers with the user's clicks. Keeping it apart means that the program also runs on systems without GTK.

//go:embed window/window
var windowProgram []byte

type nativeWindow struct {
	a       *app
	mu      sync.Mutex // guards the writer
	out     io.Writer
	wake    chan struct{}
	ended   chan struct{}
	ready   atomic.Bool
	logNext int
	was     string // the last live line
}

var lineEscapes = strings.NewReplacer(`\`, `\\`, "\t", `\t`, "\n", `\n`, "\r", `\r`)

func encodeLine(fields ...any) string {
	parts := make([]string, len(fields))
	for i, f := range fields {
		if b, ok := f.(bool); ok {
			f = map[bool]int{true: 1}[b]
		}
		text := strings.Map(func(r rune) rune {
			if r < 32 && r != '\t' && r != '\n' && r != '\r' || r == 127 {
				return -1
			}
			return r
		}, strings.ToValidUTF8(fmt.Sprint(f), "\uFFFD"))
		parts[i] = lineEscapes.Replace(text)
	}
	return strings.Join(parts, "\t") + "\n"
}

// decodeField undoes g_strescape, which writes everything outside printable ASCII as octal.
func decodeField(s string) string {
	var out []byte
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			out = append(out, s[i])
			continue
		}
		i++
		if n, err := strconv.ParseUint(s[i:min(i+3, len(s))], 8, 8); err == nil && i+3 <= len(s) {
			out = append(out, byte(n))
			i += 2
			continue
		}
		if at := strings.IndexByte("bfnrtv", s[i]); at >= 0 {
			out = append(out, "\b\f\n\r\t\v"[at])
		} else {
			out = append(out, s[i])
		}
	}
	return string(out)
}

func (w *nativeWindow) send(fields ...any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	io.WriteString(w.out, encodeLine(fields...))
}

func (w *nativeWindow) refresh() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// state is everything except the needles, sent once a second and after a click.
func (w *nativeWindow) state() string {
	var b strings.Builder
	add := func(fields ...any) { b.WriteString(encodeLine(fields...)) }
	a, s := w.a, w.a.data.snapshot()
	add("info", version, a.phones.Load(), a.port)
	on, title, detail := a.headline(s)
	add("now", on, title, detail, a.demo.running(), s.Live && !s.Demo || !s.Live && a.watch.get() != nil)
	if png := a.qrCode(); png != nil {
		add("qr", base64.StdEncoding.EncodeToString(png), a.phoneLink())
	}
	for _, g := range a.gameRows() {
		add("game", g.on, g.title, g.detail, g.button, g.command, g.root, g.main)
	}
	search := a.search.state()
	add("search", search.Running, search.Done, search.Found)
	add("car", s.Parts.Car)
	for _, p := range s.Parts.Wear {
		add("wear", p.Label, p.Value, fmt.Sprintf("%.0f%%", p.Value), p.Value < 25)
	}
	for _, p := range s.Parts.Others {
		add("other", p[0], p[1])
	}
	for _, n := range s.Driver.Needs {
		add("need", n.Label, n.Value, fmt.Sprintf("%.0f%%", n.Value), n.Value >= 80)
	}
	for _, f := range s.Driver.Facts {
		add("fact", f[0], f[1])
	}
	lines, next := logSince(w.logNext)
	w.logNext = next
	for _, l := range lines {
		add("log", l)
	}
	return b.String() + "end\n"
}

// live is what moves: the needles, the gear and the clock.
func (a *app) live(s snapshot) string {
	number := func(v *float64) string {
		if v == nil {
			return ""
		}
		return strconv.FormatFloat(*v, 'g', 7, 64)
	}
	game := s.Game
	if game == "" { // the gauges already look like those of the game that is set up
		game = "msc"
		for _, g := range knownGames.get() {
			if g.ready() {
				game = g.Key
				break
			}
		}
	}
	if s.Car == nil {
		return encodeLine("live", game, "", "", "", "", "", "", "", false, s.Driver.Clock)
	}
	gear := ""
	if s.Car.Gear != nil {
		gear = *s.Car.Gear
	}
	return encodeLine("live", game, s.Car.Name, number(s.Car.Speed), number(s.Car.RPM), number(s.Car.Max), gear, number(s.Car.Fuel),
		number(s.Car.Temp), s.Driver.Belt != nil && !*s.Driver.Belt, s.Driver.Clock)
}

// feed keeps the window up to date until it closes.
func (w *nativeWindow) feed() {
	second := time.NewTicker(time.Second)
	defer second.Stop()
	write := func(text string) {
		w.mu.Lock()
		defer w.mu.Unlock()
		io.WriteString(w.out, text)
	}
	for {
		next := w.a.data.next()
		if line := w.a.live(w.a.data.snapshot()); line != w.was {
			w.was = line
			write(line)
		}
		select {
		case <-w.ended:
			return
		case <-second.C:
			write(w.state())
		case <-w.wake:
			write(w.state())
		case <-next:
			select {
			case <-w.ended:
				return
			case <-time.After(40 * time.Millisecond): // the window draws the steps in between
			}
		}
	}
}

func (w *nativeWindow) command(line string) {
	command, argument, _ := strings.Cut(line, "\t")
	argument = decodeField(argument)
	switch command {
	case "ready":
		w.ready.Store(true)
	case "theme":
		if err := writeFile(themeFile(), []byte(argument+"\n"), 0600); err != nil {
			logf("cannot remember the appearance: %v", err)
		}
		return
	default:
		w.a.act(command, argument, func(place, text string) {
			w.send("note", place, text)
			w.refresh()
		})
	}
	w.refresh()
}

func themeFile() string { return filepath.Join(configDir(), "appearance.txt") }

// savedTheme is "system", "light" or "dark"; the window ignores anything else.
func savedTheme() string {
	b, _ := os.ReadFile(themeFile())
	return strings.TrimSpace(string(b))
}

// memoryFile holds a program without writing it to disk.
func memoryFile(name string, content []byte) (*os.File, error) {
	n, err := syscall.BytePtrFromString(name)
	if err != nil {
		return nil, err
	}
	const sysMemfdCreate, closeOnExec = 319, 1 // x86-64
	fd, _, e := syscall.Syscall(sysMemfdCreate, uintptr(unsafe.Pointer(n)), closeOnExec, 0)
	if e != 0 {
		return nil, e
	}
	f := os.NewFile(fd, name)
	if _, err := f.Write(content); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func windowCommand(token string, args ...string) (*exec.Cmd, func(), error) {
	program, err := memoryFile("kojelauta-window", windowProgram)
	if err != nil {
		return nil, nil, err
	}
	cmd := exec.Command("/proc/self/fd/3")
	cmd.Args = append([]string{"kojelauta-window", savedTheme()}, args...)
	cmd.ExtraFiles = []*os.File{program}
	cmd.Env = os.Environ()
	if token != "" {
		cmd.Env = append(cmd.Env, "XDG_ACTIVATION_TOKEN="+token, "DESKTOP_STARTUP_ID="+token)
	}
	return cmd, func() { program.Close() }, nil
}

// openWindow starts the window and waits until it asks for its content. closed is called when it ends: with nil after the user
// closed it.
func (a *app) openWindow(token string, closed func(error)) (*nativeWindow, error) {
	page := "setup"
	for _, g := range knownGames.get() {
		if g.ready() {
			page = "dash"
		}
	}
	cmd, release, err := windowCommand(token, page)
	if err != nil {
		return nil, err
	}
	defer release()
	var problems tail
	cmd.Stderr = &problems
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	w := &nativeWindow{a: a, out: in, wake: make(chan struct{}, 1), ended: make(chan struct{})}
	opened := make(chan error, 1)
	go func() {
		for lines := bufio.NewScanner(out); lines.Scan(); {
			w.command(lines.Text())
			if w.ready.Load() {
				select {
				case opened <- nil:
				default:
				}
			}
		}
		err := cmd.Wait()
		close(w.ended)
		if !w.ready.Load() {
			opened <- errors.New(strings.TrimSpace(fmt.Sprintf("%v %s", err, lastLine(string(problems)))))
			return
		}
		if err != nil {
			err = fmt.Errorf("%v %s", err, lastLine(string(problems)))
		}
		closed(err)
	}()
	select {
	case err := <-opened:
		if err != nil {
			return nil, err
		}
	case <-time.After(20 * time.Second):
		cmd.Process.Kill()
		return nil, errors.New("it did not open in time")
	}
	go w.feed()
	return w, nil
}

// showError opens a small window with one message, for a start from the menu, where nobody sees the terminal.
func showError(text string) {
	if cmd, release, err := windowCommand("", "error", text); err == nil {
		defer release()
		cmd.Run()
	}
}

// tail keeps the end of what is written to it: GTK can repeat a warning for days.
type tail []byte

func (t *tail) Write(b []byte) (int, error) {
	*t = append(*t, b...)
	if extra := len(*t) - 4096; extra > 0 {
		*t = append(tail{}, (*t)[extra:]...)
	}
	return len(b), nil
}

func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return lines[len(lines)-1]
}
