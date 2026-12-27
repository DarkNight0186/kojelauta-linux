package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	udpPort    = 47800           // where the mod sends to
	stale      = 3 * time.Second // without news for this long, the game is gone
	reportWait = 15 * time.Second
)

// car is what the driver sees. A nil field means that the game does not tell.
type car struct {
	Name  string   `json:"name"`
	Speed *float64 `json:"speed"`
	RPM   *float64 `json:"rpm"`
	Max   *float64 `json:"max"`
	Gear  *string  `json:"gear"`
	Fuel  *float64 `json:"fuel"` // 0 to 1
	Temp  *float64 `json:"temp"`
}

// figure is one named number, written as ["Alternator",81].
type figure struct {
	Label string
	Value float64
}

func (f figure) MarshalJSON() ([]byte, error) { return json.Marshal([]any{f.Label, f.Value}) }

type condition struct {
	Car    string      `json:"car"`
	Wear   []figure    `json:"wear"`   // in percent, worst first
	Others [][2]string `json:"others"` // fluids and filters, whose scale the game does not tell
}

type driver struct {
	Needs []figure    `json:"needs"` // in percent, high is bad
	Facts [][2]string `json:"facts"`
	Clock string      `json:"clock"`
	Belt  *bool       `json:"belt"`
}

// telemetry holds the latest values from the mod.
type telemetry struct {
	mu      sync.Mutex
	changed chan struct{} // closed when something new has come in
	last    time.Time
	game    string
	demo    bool
	car     *car
	driver  driver
	parts   condition
	version string
	mod     *net.UDPAddr   // where the mod can be asked for a report
	pieces  map[int]string // the report that is coming in
	total   int            // its number of pieces, or -1 while unknown
}

func newTelemetry() *telemetry { return &telemetry{changed: make(chan struct{}), total: -1} }

func (t *telemetry) announce() {
	close(t.changed)
	t.changed = make(chan struct{})
}

func (t *telemetry) next() <-chan struct{} {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.changed
}

// feed takes one packet of the mod. from is nil for the demo.
func (t *telemetry) feed(data []byte, from *net.UDPAddr) error {
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return err
	}
	key, _ := m["g"].(string)
	if _, ok := gameKinds[key]; !ok {
		return errors.New("not from the Kojelauta mod")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if key != t.game || t.demo != (from == nil) {
		t.game, t.demo, t.car, t.driver, t.parts = key, from == nil, nil, driver{}, condition{}
	}
	t.last, t.mod = time.Now(), from
	switch m["k"] {
	case "t":
		t.car = readCar(m)
		t.version, _ = m["ver"].(string)
	case "s":
		t.driver = readDriver(m)
	case "p":
		t.parts = readCondition(m)
	case "r":
		if i := number(m["i"]); i != nil && t.pieces != nil && len(t.pieces) < 5000 {
			t.pieces[int(*i)], _ = m["text"].(string)
		}
	case "re":
		if n := number(m["n"]); n != nil {
			t.total = int(*n)
		}
	}
	t.announce()
	return nil
}

func number(v any) *float64 {
	if f, ok := v.(float64); ok && !math.IsInf(f, 0) && !math.IsNaN(f) {
		return &f
	}
	return nil
}

func rounded(v *float64, step float64) *float64 {
	if v == nil {
		return nil
	}
	r := math.Round(*v/step) * step
	return &r
}

func readCar(m map[string]any) *car {
	raw, _ := m["car"].(string)
	if raw == "" {
		return nil
	}
	c := &car{Name: carName(raw), Speed: rounded(number(m["spd"]), 0.125), RPM: rounded(number(m["rpm"]), 1),
		Max: rounded(number(m["max"]), 1), Temp: rounded(number(m["temp"]), 0.125)}
	if gear := number(m["gear"]); gear != nil {
		neutral := 1.0
		if n := number(m["neu"]); n != nil {
			neutral = *n
		}
		text := "N"
		if step := int(*gear - neutral); step < 0 {
			text = "R"
		} else if step > 0 {
			text = fmt.Sprint(step)
		}
		c.Gear = &text
	}
	if level, size := number(m["fuel"]), number(m["cap"]); level != nil && size != nil && *size > 0 {
		full := min(max(*level / *size, 0), 1)
		c.Fuel = rounded(&full, 1.0/1024)
	}
	return c
}

var needNames = [][2]string{{"PlayerThirst", "Thirst"}, {"PlayerHunger", "Hunger"}, {"PlayerStress", "Stress"},
	{"PlayerUrine", "Bladder"}, {"PlayerFatigue", "Fatigue"}, {"PlayerDirtiness", "Dirtiness"}}

func readDriver(m map[string]any) (d driver) {
	for _, n := range needNames {
		if v := number(m[n[0]]); v != nil {
			d.Needs = append(d.Needs, figure{n[1], math.Round(*v)})
		}
	}
	if v := number(m["PlayerMoney"]); v != nil {
		d.Facts = append(d.Facts, [2]string{"Money", fmt.Sprintf("%.0f mk", *v)})
	}
	if v := number(m["AmbientTemperature"]); v != nil {
		d.Facts = append(d.Facts, [2]string{"Outside", fmt.Sprintf("%.0f °C", *v)})
	}
	if h, min := number(m["ClockHours"]), number(m["ClockMinutes"]); h != nil && min != nil && *h >= 0 && *min >= 0 {
		d.Clock = fmt.Sprintf("%d:%02d", int(*h), int(*min)%60)
	}
	if b := number(m["belt"]); b != nil {
		on := *b != 0
		d.Belt = &on
	}
	return
}

func readCondition(m map[string]any) condition {
	raw, _ := m["car"].(string)
	c := condition{Car: carName(raw)}
	list, _ := m["parts"].([]any)
	for _, p := range list {
		f, ok := p.([]any)
		if !ok || len(f) != 3 {
			continue
		}
		label, _ := f[0].(string)
		kind, _ := f[1].(string)
		v := number(f[2])
		if v == nil || label == "" {
			continue
		}
		switch {
		case kind == "WearBulb":
			c.Wear = append(c.Wear, figure{words(label) + " bulb", math.Round(*v)})
		case strings.HasPrefix(kind, "Wear"):
			c.Wear = append(c.Wear, figure{words(label), math.Round(*v)})
		default:
			c.Others = append(c.Others, [2]string{words(label), fluid(kind) + " " + strings.TrimSuffix(fmt.Sprintf("%.1f", *v), ".0")})
		}
	}
	// New parts have 100 and wear down, so the worst come first.
	sort.SliceStable(c.Wear, func(i, j int) bool { return c.Wear[i].Value < c.Wear[j].Value })
	return c
}

var (
	inBrackets = regexp.MustCompile(`\(.*?(\)|$)`)
	newWord    = regexp.MustCompile(`([a-z])([A-Z0-9])`)
	carNames   = [][2]string{{"SATSUMA", "Satsuma"}, {"HAYOSIKO", "Hayosiko"}, {"GIFU", "Gifu"}, {"FERNDALE", "Ferndale"}, {"KEKMET", "Kekmet"},
		{"JONNEZ", "Jonnez"}, {"RCO_RUSCKO", "Ruscko"}, {"CORRIS", "Corris Rivett"}, {"MACHTWAGEN", "Machtwagen"}, {"BACHGLOTZ", "Bachglotz"},
		{"SORBET", "Sorbet"}}
)

// words turns a name from the game, such as BrakeMasterCylinder, into something to read.
func words(name string) string {
	name = newWord.ReplaceAllString(inBrackets.ReplaceAllString(name, ""), "$1 $2")
	return strings.Join(strings.Fields(strings.ReplaceAll(name, "_", " ")), " ")
}

func carName(raw string) string {
	name := strings.TrimSpace(inBrackets.ReplaceAllString(raw, ""))
	for _, c := range carNames {
		if strings.HasPrefix(strings.ToUpper(name), c[0]) {
			return c[1]
		}
	}
	list := strings.Fields(strings.ToLower(strings.ReplaceAll(name, "_", " ")))
	for i, w := range list {
		r := []rune(w)
		list[i] = strings.ToUpper(string(r[0])) + string(r[1:])
	}
	return strings.Join(list, " ")
}

func fluid(kind string) string {
	switch kind {
	case "BrakeFluidF":
		return "front fluid"
	case "BrakeFluidR":
		return "rear fluid"
	}
	return strings.ToLower(words(kind))
}

// snapshot is one moment of everything.
type snapshot struct {
	Version string    `json:"v"`
	Live    bool      `json:"live"`
	Demo    bool      `json:"demo"`
	Game    string    `json:"game"`
	Car     *car      `json:"car"`
	Driver  driver    `json:"driver"`
	Parts   condition `json:"parts"`
	mod     string
}

func (t *telemetry) snapshot() snapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := snapshot{Version: version, Live: time.Since(t.last) < stale, Demo: t.demo, Game: t.game, Car: t.car, Driver: t.driver, Parts: t.parts, mod: t.version}
	if !s.Live {
		s.Car = nil
	}
	return s
}

func (t *telemetry) isDemo() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.demo
}

// clear forgets the demo, so that its values do not stay on the screen.
func (t *telemetry) clear() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.last, t.demo, t.car, t.driver, t.parts = time.Time{}, false, nil, driver{}, condition{}
	t.announce()
}

// report asks the mod for every number that the game keeps for the car, and waits for all pieces.
func (t *telemetry) report(conn *net.UDPConn) (string, error) {
	t.mu.Lock()
	mod, key := t.mod, t.game
	if mod == nil || time.Since(t.last) >= stale {
		t.mu.Unlock()
		return "", errors.New("Start the game and load your save first.")
	}
	t.pieces, t.total = map[int]string{}, -1
	t.mu.Unlock()
	if _, err := conn.WriteToUDP([]byte("report"), mod); err != nil {
		return "", err
	}
	deadline := time.After(reportWait)
	for late := false; ; {
		t.mu.Lock()
		changed, done := t.changed, t.total >= 0
		if done || late {
			order := make([]int, 0, len(t.pieces))
			for i := range t.pieces {
				order = append(order, i)
			}
			sort.Ints(order)
			var text strings.Builder
			for _, i := range order {
				text.WriteString(t.pieces[i])
			}
			complete := done && len(t.pieces) >= t.total
			t.pieces = nil
			t.mu.Unlock()
			if text.Len() == 0 {
				return "", errors.New("The game did not answer. Unpause it and try again.")
			}
			note := ""
			if !complete {
				note = "# INCOMPLETE: some pieces were lost\n"
			}
			return fmt.Sprintf("# Kojelauta %s car report, %s\n%s%s", version, gameKinds[key].name, note, text.String()), nil
		}
		t.mu.Unlock()
		select {
		case <-changed:
		case <-deadline:
			late = true
		}
	}
}

// receive reads the packets of the mod for as long as the program runs. real is called before the first packet of a game
// that starts while the demo runs.
func (t *telemetry) receive(conn *net.UDPConn, real func()) {
	buffer := make([]byte, 64<<10)
	for {
		n, from, err := conn.ReadFromUDP(buffer)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue // the mod closed its end, for example
		}
		if t.isDemo() {
			real()
		}
		if err := t.feed(buffer[:n], from); err != nil {
			logOnce("packet", "skipped a packet: %v", err)
		}
	}
}
