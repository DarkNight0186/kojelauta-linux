package main

import (
	"encoding/json"
	"math"
	"sync"
	"time"
)

// demo drives a pretend car. Its packets take the same way as those of the game.
type demo struct {
	mu   sync.Mutex
	game string
	stop chan struct{}
}

func (d *demo) running() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.game
}

func (d *demo) start(t *telemetry, game string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stop != nil {
		close(d.stop)
		d.stop, d.game = nil, ""
		t.clear()
	}
	if _, ok := gameKinds[game]; !ok {
		return
	}
	stop := make(chan struct{})
	d.game, d.stop = game, stop
	go func() {
		began, tick := time.Now(), time.NewTicker(50*time.Millisecond)
		defer tick.Stop()
		for n := 0; ; n++ {
			select {
			case <-stop:
				return
			case <-tick.C:
			}
			for _, packet := range demoPackets(game, time.Since(began).Seconds(), n) {
				data, _ := json.Marshal(packet)
				select {
				case <-stop:
					return
				default:
					t.feed(data, nil)
				}
			}
		}
	}()
}

func demoPackets(game string, t float64, n int) []map[string]any {
	speed := 62 + 48*math.Sin(t/7) + 6*math.Sin(t/1.9)
	gear := 1
	for _, shift := range []float64{25, 48, 78} {
		if speed > shift {
			gear++
		}
	}
	rpm := 900 + speed/[]float64{27, 50, 78, 118}[gear-1]*5400
	name := "SATSUMA(557kg, 248)"
	if game == "mwc" {
		name = "CORRIS"
	}
	packets := []map[string]any{{"k": "t", "g": game, "car": name, "spd": speed, "rpm": rpm, "max": 7500, "gear": gear + 1, "neu": 1,
		"fuel": max(23.4-t/200, 3), "cap": 36, "temp": min(88, 40+t)}}
	if n%20 == 0 {
		packets = append(packets, map[string]any{"k": "s", "g": game, "PlayerThirst": 34, "PlayerHunger": 58, "PlayerStress": 21, "PlayerUrine": 71,
			"PlayerFatigue": 46, "PlayerDirtiness": 88, "PlayerMoney": 2417, "belt": 0, "ClockHours": 14, "ClockMinutes": 5 + t/10})
	}
	if n%40 == 0 {
		parts := [][]any{{"Alternator", "Wear", 81}, {"Crankshaft", "Wear", 93}, {"Fuelpump", "Wear", 47}, {"Gearbox", "Wear", 88},
			{"Headgasket", "Wear", 14}, {"Piston1", "Wear", 76}, {"Piston2", "Wear", 74}, {"Rockershaft", "Wear", 28}, {"Starter", "Wear", 62},
			{"Waterpump", "Wear", 55}, {"Oilpan", "OilLevel", 2.7}, {"Oilfilter", "Dirt", 38}, {"BrakeMasterCylinder", "BrakeFluidF", 0.8}}
		packets = append(packets, map[string]any{"k": "p", "g": game, "car": name, "parts": parts})
	}
	return packets
}
