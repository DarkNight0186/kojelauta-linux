package main

import (
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"
)

var fromGame = &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 5000}

func feed(t *testing.T, d *telemetry, from *net.UDPAddr, packets ...string) {
	t.Helper()
	for _, p := range packets {
		if err := d.feed([]byte(p), from); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
	}
}

func text(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestCar(t *testing.T) {
	d := newTelemetry()
	feed(t, d, fromGame, `{"k":"t","g":"msc","ver":"1.0.0","car":"SATSUMA(557kg, 248)","spd":72.04,"rpm":3210.4,"max":8000,"gear":3,"neu":1,"fuel":18,"cap":36,"temp":83}`)
	if got := text(d.snapshot().Car); got != `{"name":"Satsuma","speed":72,"rpm":3210,"max":8000,"gear":"2","fuel":0.5,"temp":83}` {
		t.Error(got)
	}
	feed(t, d, fromGame, `{"k":"t","g":"mwc","car":"BACHGLOTZ(1905kg)","gear":0,"neu":1,"fuel":80,"cap":60}`)
	if got := text(d.snapshot().Car); got != `{"name":"Bachglotz","speed":null,"rpm":null,"max":null,"gear":"R","fuel":1,"temp":null}` {
		t.Error(got)
	}
	feed(t, d, fromGame, `{"k":"t","g":"mwc","car":"some_NEW car(1)","gear":1,"neu":1}`)
	if c := d.snapshot().Car; c.Name != "Some New Car" || *c.Gear != "N" || c.Fuel != nil {
		t.Error(text(c))
	}
	feed(t, d, fromGame, `{"k":"t","g":"mwc"}`)
	if s := d.snapshot(); s.Car != nil || !s.Live {
		t.Error("still in the car")
	}
	d.last = time.Now().Add(-stale)
	if d.snapshot().Live {
		t.Error("live without news")
	}
}

func TestLists(t *testing.T) {
	d := newTelemetry()
	feed(t, d, fromGame, `{"k":"s","g":"msc","PlayerThirst":41.4,"PlayerDirtiness":100,"PlayerMoney":3000.5,"ClockHours":13,"ClockMinutes":7.9,"belt":0}`,
		`{"k":"p","g":"msc","car":"SATSUMA(557kg, 248)","parts":[["Alternator","WearAlternator",77.4],["Piston1","WearPiston1",12],["Head Light Assembly(VINXX)","WearBulb",50],["Oilpan","OilLevel",2.68],["BrakeMasterCylinder","BrakeFluidF",1],["bad"],["x","Wear","text"],[1,2,3]]}`)
	s := d.snapshot()
	if got := text(s.Driver); got != `{"needs":[["Thirst",41],["Dirtiness",100]],"facts":[["Money","3000 mk"]],"clock":"13:07","belt":false}` && !strings.Contains(got, `"3001 mk"`) {
		t.Error(got)
	}
	if got := text(s.Parts); got != `{"car":"Satsuma","wear":[["Piston 1",12],["Head Light Assembly bulb",50],["Alternator",77]],"others":[["Oilpan","oil level 2.7"],["Brake Master Cylinder","front fluid 1"]]}` {
		t.Error(got)
	}
	// Another game starts: nothing of the first one may stay.
	feed(t, d, fromGame, `{"k":"t","g":"mwc"}`)
	if s := d.snapshot(); len(s.Driver.Needs) != 0 || len(s.Parts.Wear) != 0 {
		t.Error("values of the other game are left")
	}
}

func TestBadPackets(t *testing.T) {
	d := newTelemetry()
	for _, p := range []string{"", "x", "[]", "{}", `{"g":"ets2","k":"t"}`, `{"g":5}`, `null`} {
		if d.feed([]byte(p), fromGame) == nil {
			t.Errorf("%q was taken", p)
		}
	}
	feed(t, d, fromGame, `{"g":"msc"}`, `{"g":"msc","k":"p","parts":{}}`, `{"g":"msc","k":"t","car":5}`, `{"g":"msc","k":"r","i":"x"}`, `{"g":"msc","k":"r","i":1,"text":"not asked for"}`)
	if d.pieces != nil {
		t.Error("a report that nobody asked for was kept")
	}
}

func TestReport(t *testing.T) {
	game, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer game.Close()
	program, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer program.Close()
	d := newTelemetry()
	if _, err := d.report(program); err == nil || !strings.Contains(err.Error(), "Start the game") {
		t.Error(err)
	}
	feed(t, d, game.LocalAddr().(*net.UDPAddr), `{"k":"t","g":"mwc"}`)
	go func() {
		b := make([]byte, 100)
		if n, _, _ := game.ReadFromUDP(b); string(b[:n]) == "report" {
			for _, p := range []string{`{"k":"r","g":"mwc","i":1,"text":"B;2\n"}`, `{"k":"r","g":"mwc","i":0,"text":"A;1\n"}`, `{"k":"re","g":"mwc","n":2}`} {
				d.feed([]byte(p), game.LocalAddr().(*net.UDPAddr))
			}
		}
	}()
	got, err := d.report(program)
	if err != nil || !strings.HasSuffix(got, "My Winter Car\nA;1\nB;2\n") {
		t.Errorf("%q %v", got, err)
	}
}

func TestDemoEndsWithTheRealGame(t *testing.T) {
	a := &app{data: newTelemetry(), busy: map[string]string{}}
	a.demo.start(a.data, "mwc")
	time.Sleep(200 * time.Millisecond)
	if s := a.data.snapshot(); !s.Demo || s.Car == nil || s.Car.Name != "Corris Rivett" || len(s.Parts.Wear) != 10 {
		t.Fatalf("the demo does not run: %s", text(s))
	}
	mod, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer mod.Close()
	go a.data.receive(mod, func() { a.demo.start(a.data, "") })
	game, err := net.DialUDP("udp4", nil, mod.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer game.Close()
	game.Write([]byte(`{"k":"t","g":"msc","car":"GIFU(750/450psi)"}`))
	time.Sleep(200 * time.Millisecond)
	if s := a.data.snapshot(); s.Demo || a.demo.running() != "" || s.Car == nil || s.Car.Name != "Gifu" {
		t.Errorf("the demo goes on: %s", text(s))
	}
}

func TestWindowLines(t *testing.T) {
	if got := encodeLine("a\tb\\c\nd", 1.5, true, false, "ü\x01"); got != "a\\tb\\\\c\\nd\t1.5\t1\t0\tü\n" {
		t.Errorf("%q", got)
	}
	if got := decodeField(`/home/J\303\274rgen/a\tb\\c\"`); got != "/home/Jürgen/a\tb\\c\"" {
		t.Errorf("%q", got)
	}
}
