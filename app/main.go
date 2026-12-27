// Kojelauta turns a phone into the dashboard for My Summer Car and My Winter Car on Linux.
//
// A small mod in the game sends its values to this program on the same PC. The program shows them in its own window and to
// every phone that scanned the QR code.
package main

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

var version = "dev"

const usage = `Kojelauta: your phone as the dashboard for My Summer Car and My Winter Car

Usage: kojelauta [command] [options]

  run              start the program and its window (default)
    --port N       port for the phone (default 8808)
    --headless     without a window
  remove           remove the Kojelauta mod from every game that is found; MSCLoader stays
  version          print the version
`

type app struct {
	port     int
	key      string
	headless bool
	data     *telemetry
	udp      *net.UDPConn
	demo     demo
	search   gameSearch
	watch    gameWatch
	phones   atomic.Int32
	opening  sync.Mutex

	mu     sync.Mutex
	window *nativeWindow
	busy   map[string]string // what is being done with a game folder
	qrLink string
	qr     []byte
}

func main() {
	command, args := "run", os.Args[1:]
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		command, args = args[0], args[1:]
	} else if len(args) == 1 && (args[0] == "--version" || args[0] == "--help" || args[0] == "-h") {
		command, args = strings.TrimLeft(args[0], "-"), nil
	}
	switch command {
	case "run":
		run(args)
	case "remove":
		for _, g := range findInstalls() {
			if err := removeMod(g.Root); err != nil {
				fmt.Fprintln(os.Stderr, err)
			}
		}
	case "version":
		fmt.Println(version)
	case "help", "h":
		fmt.Print(usage)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
}

func run(args []string) {
	flags := flag.NewFlagSet("run", flag.ExitOnError)
	flags.Usage = func() { fmt.Print(usage) }
	port := flags.Int("port", 8808, "")
	headless := flags.Bool("headless", false, "")
	flags.Parse(args)
	page := fmt.Sprintf("http://127.0.0.1:%d/setup", *port)
	fail := func(text string) {
		fmt.Fprintln(os.Stderr, text)
		if !*headless {
			showError(text)
		}
		os.Exit(1)
	}
	token := os.Getenv("XDG_ACTIVATION_TOKEN")
	if token == "" {
		token = os.Getenv("DESKTOP_STARTUP_ID")
	}

	// Take the ports before anything else, so that a second start only brings the first copy to the front.
	listener, udp, err := openPorts(*port)
	if err != nil {
		running := runningVersion(*port)
		if running == version {
			if *headless {
				fmt.Println("Kojelauta is already running.")
				return
			}
			if ask(*port, "show", map[string]string{"token": token}) == http.StatusOK {
				return
			}
		}
		if running == "" {
			fail(fmt.Sprintf("Another program uses a network port that Kojelauta needs (%v). Close it, or start Kojelauta in a terminal with a different port for the phone: kojelauta run --port %d", errors.Unwrap(err), *port+1))
		}
		// An older version, for example after an update, or a copy that cannot show itself any more: take its place.
		fmt.Printf("Replacing Kojelauta %s, which is still running.\n", running)
		ask(*port, "quit", nil)
		for i := 0; i < 50 && err != nil; i++ {
			time.Sleep(100 * time.Millisecond)
			listener, udp, err = openPorts(*port)
		}
		if err != nil {
			fail(fmt.Sprintf("Kojelauta is still running and does not close. (%v)", err))
		}
	}
	key, err := loadKey()
	if err != nil {
		fail(fmt.Sprintf("The settings folder cannot be used: %v", err))
	}
	a := &app{port: *port, key: key, headless: *headless, data: newTelemetry(), udp: udp, busy: map[string]string{}}
	logf("Kojelauta %s", version)
	failed := make(chan error, 1)
	go func() { failed <- a.serve(listener) }()
	go a.data.receive(udp, func() { a.demo.start(a.data, "") })
	go a.follow()
	if *headless {
		logf("setup: %s", page)
		logf("phone: %s", a.phoneLink())
	} else if err := a.open(token); err != nil {
		logf("no window of its own (%v); using the browser instead", err)
		openBrowser(page)
	}
	fmt.Fprintln(os.Stderr, <-failed)
	os.Exit(1)
}

func openPorts(port int) (net.Listener, *net.UDPConn, error) {
	listener, err := net.Listen("tcp4", fmt.Sprintf(":%d", port))
	if err != nil {
		return nil, nil, err
	}
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: udpPort})
	if err != nil {
		listener.Close()
		return nil, nil, err
	}
	return listener, udp, nil
}

// ---- a copy that already runs ----

var localClient = &http.Client{Timeout: 25 * time.Second, Transport: &http.Transport{}} // without a proxy

func runningVersion(port int) string {
	answer, err := localClient.Get(fmt.Sprintf("http://127.0.0.1:%d/api/status", port))
	if err != nil {
		return ""
	}
	defer answer.Body.Close()
	var status struct{ App, Version string }
	if json.NewDecoder(io.LimitReader(answer.Body, 1<<20)).Decode(&status) != nil || status.App != "kojelauta" {
		return ""
	}
	return status.Version
}

func ask(port int, command string, body any) int {
	if body == nil {
		body = struct{}{}
	}
	data, _ := json.Marshal(body)
	r, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/api/%s", port, command), bytes.NewReader(data))
	r.Header.Set("X-Kojelauta", "1")
	answer, err := localClient.Do(r)
	if err != nil {
		return 0
	}
	answer.Body.Close()
	return answer.StatusCode
}

// loadKey reads the key that is part of the phone's link, or makes one.
func loadKey() (string, error) {
	path := filepath.Join(configDir(), "key")
	b, _ := os.ReadFile(path)
	if key := strings.TrimSpace(string(b)); regexp.MustCompile(`^[\w-]{12,}$`).MatchString(key) {
		return key, nil
	}
	random := make([]byte, 12)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	key := base64.RawURLEncoding.EncodeToString(random)
	return key, writeFile(path, []byte(key), 0600)
}

// ---- the window ----

// open shows the window. The program ends with it, unless it was started without one.
func (a *app) open(token string) error {
	a.opening.Lock()
	defer a.opening.Unlock()
	if w := a.current(); w != nil {
		w.send("show", token)
		return nil
	}
	w, err := a.openWindow(token, func(err error) {
		if err != nil {
			logf("the window ended by itself (%v); start Kojelauta again to get it back", err)
		} else if !a.headless {
			a.exit()
		}
	})
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.window = w
	return nil
}

func (a *app) current() *nativeWindow {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.window != nil {
		select {
		case <-a.window.ended:
			a.window = nil
		default:
		}
	}
	return a.window
}

func (a *app) show(token string) error { return a.open(token) }

func (a *app) exit() { os.Exit(0) }

func openBrowser(url string) {
	c := exec.Command("xdg-open", url)
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // closing the terminal must not close the browser
	if err := c.Start(); err != nil {
		logf("open this page in a browser: %s", url)
		return
	}
	go c.Wait()
}

// ---- what the buttons do ----

func (a *app) act(command, argument string, note func(place, text string)) {
	switch command {
	case "setup":
		a.work(argument, "Installing…", note, func() (string, error) { return "Done. Restart the game if it is running.", setUp(argument) })
	case "remove":
		a.work(argument, "Removing…", note, func() (string, error) { return "The mod is removed. MSCLoader stays.", removeMod(argument) })
	case "search":
		a.search.start(func(found int) {
			if found == 0 {
				note("games", "Search finished. Nothing found. Is the game installed and its drive connected?")
			} else {
				note("games", "Search finished.")
			}
		})
	case "addgame":
		text, err := a.addGame(argument)
		if err != nil {
			text = err.Error()
		}
		note("games", text)
	case "demo":
		a.demo.start(a.data, argument)
	case "report":
		note("report", "Asking the game…")
		go func() {
			path, err := a.saveReport()
			if err != nil {
				note("report", err.Error())
				return
			}
			note("report", "Saved: "+path)
		}()
	}
}

// setUp installs MSCLoader if it is missing, and then the mod.
func setUp(root string) error {
	if err := installLoader(root); err != nil {
		return err
	}
	return addMod(root)
}

// work runs a longer task for one game and shows what is going on.
func (a *app) work(root, doing string, note func(place, text string), task func() (string, error)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.busy[root] != "" {
		return
	}
	a.busy[root] = doing
	go func() {
		text, err := task()
		if err != nil {
			text = err.Error()
			logf("%s", text)
		}
		a.mu.Lock()
		delete(a.busy, root)
		a.mu.Unlock()
		note("games", text)
	}()
}

func (a *app) addGame(path string) (string, error) {
	roots := gamesIn(path)
	if len(roots) == 0 {
		return "", errors.New("There is no My Summer Car or My Winter Car in this folder. Choose the folder that contains mysummercar.exe or mywintercar.exe.")
	}
	for _, root := range roots {
		if err := saveGame(root); err != nil {
			return "", fmt.Errorf("The folder could not be remembered: %w", err)
		}
	}
	return "Game added.", nil
}

func (a *app) saveReport() (string, error) {
	text, err := a.data.report(a.udp)
	if err != nil {
		return "", err
	}
	base := filepath.Join(downloads(), "kojelauta-car-report")
	for n := 1; ; n++ {
		path := base + ".txt"
		if n > 1 {
			path = fmt.Sprintf("%s-%d.txt", base, n)
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if os.IsExist(err) && n < 1000 {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.WriteString(text)
		if e := f.Close(); err == nil {
			err = e
		}
		return path, err
	}
}

// ---- what is shown ----

func gameName(key string) string { return gameKinds[key].name }

// headline says in one line what is going on, and in a second what to do about it.
func (a *app) headline(s snapshot) (on bool, title, detail string) {
	switch {
	case s.Live && s.Demo:
		return true, "Demo: " + gameName(s.Game), "These values are made up. The real game takes over by itself."
	case s.Live && s.Car != nil:
		return true, gameName(s.Game), "In the " + s.Car.Name
	case s.Live:
		return true, gameName(s.Game), "Not in a car. The gauges wake up in the driver's seat."
	}
	var ready []string
	for _, g := range knownGames.get() {
		if g.ready() && (len(ready) == 0 || ready[len(ready)-1] != g.Name) {
			ready = append(ready, g.Name)
		}
	}
	if p := a.watch.get(); p != nil {
		title = gameName(p.key) + " is running"
		switch {
		case !strings.Contains(strings.Join(ready, ","), gameName(p.key)):
			return false, title, "The mod is not set up for it yet. Do that on the Setup page, then restart the game."
		case !p.overrides:
			return false, title, "Its Steam launch option is missing, so no mods load. Copy it from the Setup page, then restart the game."
		}
		return false, title, "No data yet. Load your save. If nothing changes, look for MSCLoader in the game's main menu."
	}
	if len(ready) == 0 {
		return false, "No game is set up yet", "Do that on the Setup page. Until then, try the demo."
	}
	return false, "No game running", "Start " + strings.Join(ready, " or ") + " and load your save."
}

// gameRow is one game as the window and the browser page show it, with the button that fits.
type gameRow struct {
	on, main              bool
	title, detail         string
	button, command, root string
}

func (r gameRow) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]any{"on": r.on, "main": r.main, "title": r.title, "detail": r.detail, "button": r.button, "command": r.command, "root": r.root})
}

func (a *app) gameRows() (rows []gameRow) {
	games, searching := knownGames.get(), a.search.state().Running
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, key := range gameOrder {
		found := false
		for _, g := range games {
			if g.Key != key {
				continue
			}
			found = true
			r := gameRow{title: g.Name, root: g.Root}
			switch {
			case a.busy[g.Root] != "":
				r.detail = a.busy[g.Root]
			case !g.Loader && g.Other != "":
				r.detail = g.Other + " is installed in this game. MSCLoader cannot run next to it, so remove that first."
			case !g.Loader:
				r.detail = "Installs MSCLoader " + loaderVersion + " from its official GitHub page, then the Kojelauta mod."
				r.button, r.command, r.main = "Set up", "setup", true
			case g.Mods == "":
				r.detail = "Start the game once, so that its mods folder appears."
			case g.Mod == "missing":
				r.detail = "MSCLoader is ready. Only the Kojelauta mod is missing."
				r.button, r.command, r.main = "Add mod", "setup", true
			case g.Mod == "outdated":
				r.detail = "Another version of the Kojelauta mod is installed."
				r.button, r.command, r.main = "Update mod", "setup", true
			default:
				r.on, r.detail = true, "Ready. MSCLoader and the Kojelauta mod are installed."
				r.button, r.command = "Remove mod", "remove"
			}
			r.detail += "\n" + g.Root
			rows = append(rows, r)
		}
		if !found {
			r := gameRow{title: gameName(key), detail: "Not found. Search this PC, or choose its folder."}
			if searching {
				r.detail = "Searching… This can take a minute or two."
			}
			rows = append(rows, r)
		}
	}
	return
}

// follow writes to the log when a game comes and goes.
func (a *app) follow() {
	was := ""
	for range time.Tick(time.Second) {
		s := a.data.snapshot()
		now := ""
		if s.Live && !s.Demo {
			now = gameName(s.Game)
		}
		if now != was {
			if was != "" {
				logf("%s stopped sending data", was)
			}
			if now != "" {
				logf("%s is connected (mod %s)", now, s.mod)
			}
			was = now
		}
	}
}
