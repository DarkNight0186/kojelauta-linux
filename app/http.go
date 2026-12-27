package main

import (
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"reflect"
	"strings"
	"time"
)

//go:embed web
var webFiles embed.FS

var fileTypes = map[string]string{"html": "text/html; charset=utf-8", "css": "text/css; charset=utf-8", "js": "text/javascript; charset=utf-8", "svg": "image/svg+xml"}

func fromThisPC(r *http.Request) bool {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// onThisPC is true for a browser on this PC that used a local name. A browser tricked by DNS rebinding sends its own.
func onThisPC(r *http.Request) bool {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return fromThisPC(r) && (host == "127.0.0.1" || host == "localhost")
}

func (a *app) mayWatch(r *http.Request) bool {
	if onThisPC(r) {
		return true
	}
	key := r.URL.Query().Get("k")
	if c, err := r.Cookie("kojelauta"); key == "" && err == nil {
		key = c.Value
	}
	return subtle.ConstantTimeCompare([]byte(key), []byte(a.key)) == 1
}

func (a *app) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		http.Error(w, "Not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.Method == http.MethodPost {
		a.post(w, r)
		return
	}
	switch path := r.URL.Path; path {
	case "/style.css", "/dash.js", "/setup.js", "/icon.svg":
		sendFile(w, path[1:])
	case "/setup":
		if !onThisPC(r) {
			http.Error(w, "The setup only opens on the PC itself.", http.StatusForbidden)
			return
		}
		sendFile(w, "setup.html")
	case "/api/status", "/api/qr.png":
		if !onThisPC(r) {
			http.Error(w, "Only on this PC", http.StatusForbidden)
		} else if path == "/api/status" {
			sendJSON(w, http.StatusOK, a.status())
		} else {
			h.Set("Content-Type", "image/png")
			w.Write(a.qrCode())
		}
	case "/", "/live":
		if !a.mayWatch(r) {
			http.Error(w, "Scan the QR code on your PC again to open the dashboard.", http.StatusForbidden)
			return
		}
		if path == "/live" {
			a.stream(w, r)
			return
		}
		if r.URL.Query().Has("k") {
			http.SetCookie(w, &http.Cookie{Name: "kojelauta", Value: a.key, Path: "/", MaxAge: 365 * 24 * 3600, HttpOnly: true, SameSite: http.SameSiteStrictMode})
		}
		sendFile(w, "dash.html")
	default:
		http.Error(w, "Not found", http.StatusNotFound)
	}
}

func sendFile(w http.ResponseWriter, name string) {
	data, err := fs.ReadFile(webFiles, "web/"+name)
	if err != nil {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", fileTypes[name[strings.LastIndexByte(name, '.')+1:]])
	w.Write(data)
}

func sendJSON(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(value)
}

// post does what the browser page asks for when there is no native window. Another website cannot send the extra header.
func (a *app) post(w http.ResponseWriter, r *http.Request) {
	if !onThisPC(r) || r.Header.Get("X-Kojelauta") != "1" {
		http.Error(w, "Only on this PC", http.StatusForbidden)
		return
	}
	var body struct{ Game, Path, Token string }
	if err := json.NewDecoder(io.LimitReader(r.Body, 10000)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		sendJSON(w, http.StatusBadRequest, map[string]string{"error": "Bad request"})
		return
	}
	var err error
	switch r.URL.Path {
	case "/api/setup":
		err = setUp(body.Game)
	case "/api/remove":
		err = removeMod(body.Game)
	case "/api/search":
		a.search.start(func(int) {})
	case "/api/addgame":
		_, err = a.addGame(body.Path)
	case "/api/demo":
		a.demo.start(a.data, body.Game)
	case "/api/report":
		var text string
		if text, err = a.data.report(a.udp); err == nil {
			sendJSON(w, http.StatusOK, map[string]string{"text": text})
			return
		}
	case "/api/show":
		if err := a.show(body.Token); err != nil {
			sendJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
	case "/api/quit":
		sendJSON(w, http.StatusOK, map[string]bool{"ok": true})
		logf("stopped")
		time.AfterFunc(200*time.Millisecond, a.exit)
		return
	default:
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	if err != nil {
		sendJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	sendJSON(w, http.StatusOK, a.status())
}

func (a *app) status() map[string]any {
	s := a.data.snapshot()
	name := ""
	if s.Car != nil {
		name = s.Car.Name
	}
	on, title, detail := a.headline(s)
	return map[string]any{"app": "kojelauta", "version": version, "url": a.phoneLink(), "port": a.port, "games": a.gameRows(), "search": a.search.state(),
		"on": on, "title": title, "detail": detail, "live": s.Live, "game": s.Game, "car": name, "demo": a.demo.running(), "phones": a.phones.Load()}
}

// stream sends the values as they change, for as long as the page is open.
func (a *app) stream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	control := http.NewResponseController(w)
	if !fromThisPC(r) {
		if a.phones.Add(1) == 1 {
			logf("a phone is connected")
		}
		defer a.phones.Add(-1)
	}
	send := func(value any) bool {
		data, _ := json.Marshal(value)
		control.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
			return false
		}
		return control.Flush() == nil
	}
	var last snapshot
	for first := true; ; first = false {
		next := a.data.next()
		s := a.data.snapshot()
		// The parts and the driver change rarely, so they are only sent when they do.
		message := map[string]any{"v": s.Version, "live": s.Live, "demo": s.Demo, "game": s.Game, "car": s.Car}
		if first || !reflect.DeepEqual(s.Driver, last.Driver) {
			message["driver"] = s.Driver
		}
		if first || !reflect.DeepEqual(s.Parts, last.Parts) {
			message["parts"] = s.Parts
		}
		last = s
		if !send(message) {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(45 * time.Millisecond): // about twenty times a second is enough
		}
		select {
		case <-r.Context().Done():
			return
		case <-next:
		case <-time.After(time.Second):
		}
	}
}

func (a *app) serve(l net.Listener) error {
	server := &http.Server{Handler: a, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 64 << 10}
	return server.Serve(l)
}
