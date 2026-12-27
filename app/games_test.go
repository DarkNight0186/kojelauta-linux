package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// windowsProgram is the smallest file with the header of a Windows program.
func windowsProgram(machine uint16) []byte {
	b := make([]byte, 512)
	copy(b, "MZ")
	binary.LittleEndian.PutUint32(b[0x3c:], 0x80)
	copy(b[0x80:], "PE\x00\x00")
	binary.LittleEndian.PutUint16(b[0x84:], machine)
	return b
}

func put(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
}

// pc makes a throwaway home with both games in Steam and returns the folder that holds them.
func pc(t *testing.T, machine uint16) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	knownGames.forget()
	common := filepath.Join(home, ".local/share/Steam/steamapps/common")
	for _, g := range gameKinds {
		put(t, filepath.Join(common, g.name, g.program+".exe"), windowsProgram(machine))
		put(t, filepath.Join(common, g.name, g.program+"_Data/Managed/PlayMaker.dll"), []byte("part of the game"))
		if err := os.MkdirAll(filepath.Join(home, ".local/share/Steam/steamapps/compatdata", g.appID, "pfx/drive_c/users/steamuser/Documents"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	return common
}

func files(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(path)
			name, _ := filepath.Rel(dir, path)
			out[name] = string(b)
		}
		return nil
	})
	return out
}

func archive(t *testing.T, content map[string]string) string {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	names := make([]string, 0, len(content))
	for n := range content {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		w, err := z.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(content[n]))
	}
	z.Close()
	return b.String()
}

const shippedConfig = "[General]\r\nenabled=true\r\ntarget_assembly=mysummercar_Data\\Managed\\MSCLoader.Preloader.dll\r\n\r\n[MSCLoader]\r\nmods=GF\r\nskipIntro=false\r\nskipConfigScreen=false\r\n"

// servePackage builds a small copy of the real package and serves it instead of GitHub.
func servePackage(t *testing.T) {
	t.Helper()
	main := func(game string) string {
		return archive(t, map[string]string{"Managed.zip": archive(t, map[string]string{"MSCLoader.dll": "loader for " + game}),
			"Mods.zip": archive(t, map[string]string{"Assets/": "", "Assets/MSCLoader_Console/console.unity3d": "console for " + game})})
	}
	data := archive(t, map[string]string{"MSCLInstaller.exe": "not needed", "main_msc.pack": main("msc"), "main_mwc.pack": main("mwc"),
		"main_ref.pack": archive(t, map[string]string{"MSCLoader.Preloader.dll": "preloader", "NAudio.dll": "sound"}),
		"core64.pack":   archive(t, map[string]string{"winhttp.dll": "64 bit", "doorstop_config.ini": shippedConfig}),
		"core32.pack":   archive(t, map[string]string{"winhttp.dll": "32 bit", "doorstop_config.ini": shippedConfig})})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(data)) }))
	url, sum, check := loaderURL, loaderSum, sha256.Sum256([]byte(data))
	loaderURL, loaderSum = server.URL, hex.EncodeToString(check[:])
	t.Cleanup(func() { server.Close(); loaderURL, loaderSum = url, sum })
}

func only(t *testing.T, key string) install {
	t.Helper()
	for _, g := range findInstalls() {
		if g.Key == key {
			return g
		}
	}
	t.Fatalf("%s is not found", key)
	return install{}
}

func TestSetUp(t *testing.T) {
	common := pc(t, 0x8664)
	servePackage(t)
	for key, g := range gameKinds {
		dir := filepath.Join(common, g.name)
		before := files(t, dir)
		if i := only(t, key); i.Loader || i.Mod != "missing" || i.ready() {
			t.Fatalf("%s: %+v before the setup", key, i)
		}
		if err := setUp(dir); err != nil {
			t.Fatal(err)
		}
		want := map[string]string{"winhttp.dll": "64 bit", "doorstop_config.ini": strings.Replace(shippedConfig, "mysummercar", g.program, 1),
			g.program + "_Data/Managed/MSCLoader.dll": "loader for " + key, g.program + "_Data/Managed/MSCLoader.Preloader.dll": "preloader",
			g.program + "_Data/Managed/NAudio.dll": "sound", "Mods/Assets/MSCLoader_Console/console.unity3d": "console for " + key,
			"Mods/Kojelauta.dll": string(modFile)}
		for name, data := range before {
			want[name] = data
		}
		after := files(t, dir)
		for name := range want {
			if after[name] != want[name] {
				t.Errorf("%s: %s is wrong: %.80q", key, name, after[name])
			}
		}
		if len(after) != len(want) {
			t.Errorf("%s: %d files, expected %d", key, len(after), len(want))
		}
		if i := only(t, key); !i.ready() {
			t.Errorf("%s: %+v after the setup", key, i)
		}
		if err := removeMod(dir); err != nil || only(t, key).Mod != "missing" || !only(t, key).Loader {
			t.Errorf("%s: the mod is not removed alone (%v)", key, err)
		}
	}
}

func TestWrongConfigIsRepaired(t *testing.T) {
	common := pc(t, 0x8664)
	servePackage(t)
	dir := filepath.Join(common, "My Winter Car")
	if err := setUp(dir); err != nil {
		t.Fatal(err)
	}
	// This is what unpacking by hand leaves: the config still names Summer Car.
	put(t, filepath.Join(dir, "doorstop_config.ini"), []byte(shippedConfig))
	if only(t, "mwc").Loader {
		t.Error("a config for the other game counts as ready")
	}
	if err := setUp(dir); err != nil || !only(t, "mwc").ready() {
		t.Errorf("not repaired: %v", err)
	}
}

func TestOldChoicesStay(t *testing.T) {
	common := pc(t, 0x14c)
	servePackage(t)
	dir := filepath.Join(common, "My Summer Car")
	put(t, filepath.Join(dir, "doorstop_config.ini"), []byte("[MSCLoader]\nmods = MD\nskipIntro = true\n"))
	if err := setUp(dir); err != nil {
		t.Fatal(err)
	}
	documents := filepath.Join(common, "../compatdata/516750/pfx/drive_c/users/steamuser/Documents/MySummerCar/Mods")
	if !isFile(documents, modName) || !isFile(documents, "Assets/MSCLoader_Console/console.unity3d") || isDir(dir, "Mods") {
		t.Error("the mods folder in the documents was not kept")
	}
	if setting(dir, "skipIntro") != "true" || setting(dir, "mods") != "MD" {
		t.Error("the settings were not kept")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "winhttp.dll")); string(b) != "32 bit" {
		t.Error("the 32-bit game did not get the 32-bit starter")
	}
}

func TestNothingIsTouched(t *testing.T) {
	servePackage(t)
	for name, change := range map[string]func(dir string){
		"BepInEx":     func(dir string) { put(t, filepath.Join(dir, "BepInEx/core/x.dll"), nil) },
		"MelonLoader": func(dir string) { put(t, filepath.Join(dir, "version.dll"), nil) },
		"MWCLoader":   func(dir string) { put(t, filepath.Join(dir, "mywintercar_Data/Managed/MWCLoader.dll"), nil) },
		"damaged":     func(string) { loaderSum = strings.Repeat("0", 64) },
		"downloaded":  func(string) { loaderURL = "http://127.0.0.1:1/" },
	} {
		dir := filepath.Join(pc(t, 0x8664), "My Winter Car")
		change(dir)
		before := files(t, dir)
		err := setUp(dir)
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: the message is %v", name, err)
		}
		if after := files(t, dir); len(after) != len(before) {
			t.Errorf("%s: files were changed", name)
		}
	}
}

func TestSpitefulArchive(t *testing.T) {
	for _, name := range []string{"../out.dll", "/etc/out", `..\out.dll`, `C:\out.dll`} {
		z, err := openZip([]byte(archive(t, map[string]string{name: "x"})))
		if err != nil {
			continue
		}
		if err := unpack(z, t.TempDir()); err != errOddLoader {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestFolders(t *testing.T) {
	common := pc(t, 0x8664)
	summer, winter := filepath.Join(common, "My Summer Car"), filepath.Join(common, "My Winter Car")
	for path, want := range map[string][]string{summer: {summer}, summer + "/mysummercar.exe": {summer}, summer + "/mysummercar_Data/Managed": {summer},
		common: {summer, winter}, filepath.Join(common, "../.."): {summer, winter}, "~/.local/share/Steam": {summer, winter}, ` "` + winter + `" `: {winter},
		"/usr": nil, "relative": nil, "": nil} {
		if got := gamesIn(path); !slices.Equal(got, want) {
			t.Errorf("%q: %q", path, got)
		}
	}
	// Steam leaves mods behind when it removes a game.
	if err := os.Remove(filepath.Join(summer, "mysummercar.exe")); err != nil {
		t.Fatal(err)
	}
	if list := findInstalls(); len(list) != 1 || list[0].Key != "mwc" {
		t.Errorf("a removed game is still listed: %+v", list)
	}
}

func TestLibrariesAndSearch(t *testing.T) {
	common := pc(t, 0x8664)
	other := filepath.Join(t.TempDir(), "Games")
	moved := filepath.Join(other, "steamapps/common/My Winter Car")
	if err := os.MkdirAll(filepath.Dir(moved), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(common, "My Winter Car"), moved); err != nil {
		t.Fatal(err)
	}
	if len(findInstalls()) != 1 {
		t.Fatal("found without a library")
	}
	var found []string
	searchGames(context.Background(), []string{filepath.Dir(other), other}, func(root string) { found = append(found, root) })
	if !slices.Equal(found, []string{moved}) {
		t.Errorf("the search found %q", found)
	}
	if err := saveGame(moved); err != nil || len(findInstalls()) != 2 {
		t.Errorf("a remembered game is not listed (%v)", err)
	}
	put(t, filepath.Join(common, "../libraryfolders.vdf"), []byte("\"libraryfolders\"\n{\n\t\"1\"\n\t{\n\t\t\"path\"\t\t\""+other+"\"\n\t}\n}\n"))
	if len(findInstalls()) != 2 {
		t.Error("the same game is listed twice")
	}
}

// TestRealPackage downloads MSCLoader from GitHub. It only runs when asked: KOJELAUTA_ONLINE=1 go test -run RealPackage .
func TestRealPackage(t *testing.T) {
	if os.Getenv("KOJELAUTA_ONLINE") == "" {
		t.Skip("needs the internet")
	}
	common := pc(t, 0x8664)
	for key, g := range gameKinds {
		dir := filepath.Join(common, g.name)
		if err := setUp(dir); err != nil {
			t.Fatal(err)
		}
		after := files(t, dir)
		t.Logf("%s: %d files, %s", key, len(after), setting(dir, "target_assembly"))
		if len(after) != 21 || len(after[g.program+"_Data/Managed/MSCLoader.dll"]) < 300000 || len(after["winhttp.dll"]) != 26112 ||
			setting(dir, "target_assembly") != g.program+`_Data\Managed\MSCLoader.Preloader.dll` || !only(t, key).ready() {
			t.Errorf("%s is not ready", key)
		}
	}
}
