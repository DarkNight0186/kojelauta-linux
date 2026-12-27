package main

import (
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

//go:embed mod/Kojelauta.dll
var modFile []byte

const modName = "Kojelauta.dll"

type gameKind struct {
	name, appID, program, documents string
}

var (
	gameKinds = map[string]gameKind{
		"msc": {"My Summer Car", "516750", "mysummercar", "MySummerCar"},
		"mwc": {"My Winter Car", "4164420", "mywintercar", "My Winter Car"},
	}
	gameOrder = []string{"msc", "mwc"}
)

// install is one copy of a game on this PC.
type install struct {
	Root    string `json:"id"` // its folder, which also names it in commands
	Key     string `json:"key"`
	Name    string `json:"name"`
	Loader  bool   `json:"loader"`          // MSCLoader is ready to start with the game
	Other   string `json:"other,omitempty"` // another mod loader that is in the way
	Mods    string `json:"mods"`            // the mods folder, or "" when the game has not made it yet
	Mod     string `json:"mod"`             // missing, installed or outdated
	Working string `json:"working,omitempty"`
}

func (i install) ready() bool { return i.Loader && i.Mod == "installed" }

func (i install) managed() string {
	return filepath.Join(i.Root, gameKinds[i.Key].program+"_Data", "Managed")
}

// gameAt tells which game lies in a folder, or "". Steam leaves mods behind when it removes a game, so the program itself
// has to be there.
func gameAt(dir string) string {
	for _, key := range gameOrder {
		p := gameKinds[key].program
		if isDir(dir, p+"_Data") && (isFile(dir, p+".exe") || isFile(dir, p+".x86_64")) {
			return key
		}
	}
	return ""
}

// gamesIn accepts a game folder, anything inside it, or the folder that holds the games.
func gamesIn(path string) (out []string) {
	path = strings.TrimPrefix(strings.Trim(strings.TrimSpace(path), `"'`), "file://")
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		path = filepath.Join(homeDir(), rest)
	}
	if !filepath.IsAbs(path) {
		return nil
	}
	path = filepath.Clean(path)
	for dir := path; ; dir = filepath.Dir(dir) {
		if gameAt(dir) != "" {
			return []string{dir}
		}
		if dir == "/" {
			break
		}
	}
	for _, key := range gameOrder {
		for _, sub := range []string{"", "common", "steamapps/common"} {
			if dir := filepath.Join(path, sub, gameKinds[key].name); gameAt(dir) == key {
				out = append(out, dir)
				break
			}
		}
	}
	return
}

// ---- Steam ----

// steamRoots lists every Steam data folder: a PC can have the normal and the Flatpak version side by side.
func steamRoots() (out []string) {
	const flatpak = ".var/app/com.valvesoftware.Steam/"
	seen := map[string]bool{}
	for _, p := range []string{".steam/root", ".steam/steam", ".local/share/Steam", ".steam/debian-installation", flatpak + ".local/share/Steam",
		flatpak + "data/Steam", flatpak + ".steam/root", flatpak + ".steam/steam", "snap/steam/common/.local/share/Steam"} {
		r, err := filepath.EvalSymlinks(filepath.Join(homeDir(), p))
		if err == nil && !seen[r] && isDir(r, "steamapps") {
			seen[r] = true
			out = append(out, r)
		}
	}
	return
}

var libraryPath = regexp.MustCompile(`"path"\s+"([^"]+)"`)

func steamLibraries() (out []string) {
	add := func(l string) {
		if !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	for _, root := range steamRoots() {
		add(root)
		for _, file := range []string{"steamapps/libraryfolders.vdf", "config/libraryfolders.vdf"} {
			vdf, _ := os.ReadFile(filepath.Join(root, file))
			for _, m := range libraryPath.FindAllStringSubmatch(string(vdf), -1) {
				add(filepath.Clean(strings.ReplaceAll(m[1], `\\`, `\`)))
			}
		}
	}
	// A game found by the search lies in a library too: its Proton folder is next to it.
	for _, g := range savedGames() {
		if common := filepath.Dir(g); filepath.Base(common) == "common" && filepath.Base(filepath.Dir(common)) == "steamapps" {
			add(filepath.Dir(filepath.Dir(common)))
		}
	}
	return
}

// ---- mod loader ----

// setting reads one value of doorstop_config.ini, where MSCLoader keeps its settings.
func setting(root, name string) string {
	ini, _ := os.ReadFile(filepath.Join(root, "doorstop_config.ini"))
	m := regexp.MustCompile(`(?im)^[ \t]*` + name + `[ \t]*=[ \t]*(.*?)[ \t]*\r?$`).FindSubmatch(ini)
	if m == nil {
		return ""
	}
	return string(m[1])
}

// modsFolder is where MSCLoader looks for mods. It can be in the game folder or in the documents of the Proton prefix.
func modsFolder(root, key string, libraries []string) string {
	mode := strings.ToUpper(setting(root, "mods"))
	if mode != "MD" && mode != "AD" {
		return filepath.Join(root, "Mods")
	}
	g := gameKinds[key]
	for _, l := range append([]string{filepath.Dir(filepath.Dir(filepath.Dir(root)))}, libraries...) {
		user := filepath.Join(l, "steamapps/compatdata", g.appID, "pfx/drive_c/users/steamuser")
		if !isDir(user) {
			continue
		}
		if mode == "AD" {
			return filepath.Join(user, "AppData/LocalLow/Amistech", g.name, "Mods")
		}
		for _, documents := range []string{"Documents", "My Documents"} {
			if isDir(user, documents) {
				return filepath.Join(user, documents, g.documents, "Mods")
			}
		}
	}
	return ""
}

func loaderReady(i install) bool {
	p := gameKinds[i.Key].program
	if !isFile(i.managed(), "MSCLoader.dll") {
		return false
	}
	if isFile(i.Root, p+".x86_64") {
		return true // the experimental native version starts the loader in its own way
	}
	// The config has to name this game's own folder, or the loader never starts and says nothing about it.
	return isFile(i.Root, "winhttp.dll") && isFile(i.managed(), "MSCLoader.Preloader.dll") &&
		strings.HasPrefix(strings.ToLower(setting(i.Root, "target_assembly")), p+"_data")
}

// otherLoader names a mod loader next to which MSCLoader does not work. Its own installer refuses these too.
func otherLoader(i install) string {
	has := func(dir string, names ...string) bool {
		entries, _ := os.ReadDir(dir)
		return slices.ContainsFunc(entries, func(e os.DirEntry) bool { return slices.Contains(names, strings.ToLower(e.Name())) })
	}
	switch {
	case has(i.Root, "melonloader", "version.dll"):
		return "MelonLoader"
	case has(i.Root, "bepinex", "plugins"):
		return "BepInEx"
	case has(i.Root, "mwcloader") || has(i.managed(), "mwcloader.dll", "mwcmodloader.dll"):
		return "MWCLoader"
	case has(i.managed(), "lightspeedmodloader.dll"):
		return "Lightspeed Mod Loader"
	}
	return ""
}

func inspect(root string, libraries []string) (install, bool) {
	key := gameAt(root)
	if key == "" {
		return install{}, false
	}
	i := install{Root: root, Key: key, Name: gameKinds[key].name, Mod: "missing"}
	if i.Loader = loaderReady(i); !i.Loader {
		i.Other = otherLoader(i)
	}
	if i.Mods = modsFolder(root, key, libraries); i.Mods != "" {
		if have, err := os.ReadFile(filepath.Join(i.Mods, modName)); err == nil {
			i.Mod = "outdated"
			if sha256.Sum256(have) == sha256.Sum256(modFile) {
				i.Mod = "installed"
			}
		}
	}
	return i, true
}

func findInstalls() (out []install) {
	libraries := steamLibraries()
	var roots []string
	for _, l := range libraries {
		for _, key := range gameOrder {
			roots = append(roots, filepath.Join(l, "steamapps/common", gameKinds[key].name))
		}
	}
	seen := map[string]bool{}
	for _, root := range append(roots, savedGames()...) {
		real, err := filepath.EvalSymlinks(root)
		if err != nil || seen[real] {
			continue
		}
		seen[real] = true
		if i, ok := inspect(root, libraries); ok {
			out = append(out, i)
		}
	}
	slices.SortStableFunc(out, func(a, b install) int { return slices.Index(gameOrder, a.Key) - slices.Index(gameOrder, b.Key) })
	return
}

// knownGames remembers the result for a moment: the window asks all the time.
var knownGames gameList

type gameList struct {
	mu      sync.Mutex
	at      time.Time
	list    []install
	looking bool
	changes int // counts the changes that a search under way may have missed
}

// get looks again after a few seconds. A drive that does not answer must not hold up the window, so it only waits a moment.
func (g *gameList) get() []install {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.looking || time.Since(g.at) < 4*time.Second {
		return g.list
	}
	g.looking = true
	before, done := g.changes, make(chan struct{})
	go func() {
		defer close(done)
		list := findInstalls()
		g.mu.Lock()
		defer g.mu.Unlock()
		g.list, g.looking = list, false
		if g.changes == before {
			g.at = time.Now()
		}
	}()
	g.mu.Unlock()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		logOnce("drive", "looking for games takes long; a drive may be asleep or not answer")
	}
	g.mu.Lock()
	return g.list
}

func (g *gameList) forget() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.at = time.Time{}
	g.changes++
}

// ---- the mod ----

var (
	installing sync.Mutex
	errNoGame  = errors.New("The game is no longer in this folder.")
)

func addMod(root string) error {
	installing.Lock()
	defer installing.Unlock()
	defer knownGames.forget()
	i, ok := inspect(root, steamLibraries())
	switch {
	case !ok:
		return errNoGame
	case !i.Loader:
		return errors.New("MSCLoader is not installed in this game yet.")
	case i.Mods == "":
		return errors.New("The mods folder does not exist yet. Start the game once, then try again.")
	}
	if err := writeFile(filepath.Join(i.Mods, modName), modFile, 0644); err != nil {
		return fmt.Errorf("The mod could not be added: %w", err)
	}
	logf("added the mod to %s", i.Mods)
	return nil
}

func removeMod(root string) error {
	installing.Lock()
	defer installing.Unlock()
	defer knownGames.forget()
	i, ok := inspect(root, steamLibraries())
	if !ok {
		return errNoGame
	}
	if i.Mods == "" || i.Mod == "missing" {
		return nil
	}
	if err := os.Remove(filepath.Join(i.Mods, modName)); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("The mod could not be removed: %w", err)
	}
	logf("removed the mod from %s", i.Mods)
	return nil
}
