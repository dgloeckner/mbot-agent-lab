package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dgloeckner/mbot-agent-lab/server/internal/config"
	"github.com/dgloeckner/mbot-agent-lab/server/internal/live"
	"github.com/dgloeckner/mbot-agent-lab/server/internal/protocol"
	"github.com/dgloeckner/mbot-agent-lab/server/internal/robots"
	"github.com/dgloeckner/mbot-agent-lab/server/internal/store"
)

// robotBus answers every command like a robot would and records them.
type robotBus struct {
	mu      sync.Mutex
	handler func(string, []byte)
	cmds    []string
	args    map[string]map[string]any // last args per command name
	reason  protocol.Reason           // if set, every command ends with it
}

func (b *robotBus) Handle(_ string, _ int, fn func(string, []byte)) error {
	b.mu.Lock()
	b.handler = fn
	b.mu.Unlock()
	return nil
}

func (b *robotBus) Publish(topic string, payload []byte, _ bool, _ byte) error {
	id, suffix, _ := protocol.ParseTopic(topic)
	if suffix != protocol.TopicCmd {
		return nil
	}
	var cmd protocol.Cmd
	_ = json.Unmarshal(payload, &cmd)
	b.mu.Lock()
	b.cmds = append(b.cmds, id+":"+cmd.Name)
	if b.args == nil {
		b.args = map[string]map[string]any{}
	}
	b.args[cmd.Name] = cmd.Args
	h, reason := b.handler, b.reason
	b.mu.Unlock()
	res := protocol.Result{ID: cmd.ID, OK: true, Reason: protocol.ReasonDone}
	if cmd.Name == "drive_until" {
		res.Reason = protocol.ReasonWall
		res.Data = json.RawMessage(`{"driven_cm":42,"distance_cm":11,"color":"white"}`)
	}
	if reason != "" {
		res.Reason = reason
	}
	raw, _ := json.Marshal(res)
	go h(protocol.Topic(id, protocol.TopicResult), raw)
	return nil
}

func (b *robotBus) deliver(topic, payload string) {
	b.mu.Lock()
	h := b.handler
	b.mu.Unlock()
	h(topic, []byte(payload))
}

func setup(t *testing.T, aliases map[string]string) (*Registry, *robotBus, *store.Store) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	bus := &robotBus{}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	reg := robots.New(bus, []robots.Spec{{ID: "mbot-1"}, {ID: "mbot-2"}, {ID: "mbot-3"}}, log)
	go reg.Run(ctx)
	for {
		bus.mu.Lock()
		ready := bus.handler != nil
		bus.mu.Unlock()
		if ready {
			break
		}
		time.Sleep(time.Millisecond)
	}
	for _, id := range []string{"mbot-1", "mbot-2", "mbot-3"} {
		bus.deliver("lab/"+id+"/status", "online")
		bus.deliver("lab/"+id+"/hello", `{"v":1}`)
	}
	for id, alias := range aliases {
		_ = reg.Assign(id, robots.Owner{TeamID: "rot", TeamName: "Rot", Alias: alias})
	}
	_ = reg.Assign("mbot-3", robots.Owner{TeamID: "blau", TeamName: "Blau", Alias: "fremd"})
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "lab.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	rot := store.TeamTask{Team: "rot", Task: "a1"}
	if _, err := st.CreateTeam(ctx, store.Team{ID: "rot", Name: "Rot", Token: "a", Color: "red"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateTask(ctx, store.Task{ID: "a1", Title: "Test", State: store.TaskOpen}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AssignTask(ctx, rot); err != nil {
		t.Fatal(err)
	}
	return NewRegistry(reg, st, live.NewHub(), config.Budgets{MaxAgentMessagesPerMinute: 2}), bus, st
}

func schemaOf(t *testing.T, defs []byte) map[string]any {
	var m map[string]any
	if err := json.Unmarshal(defs, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func find(r *Registry, env *Env, name string) map[string]any {
	for _, d := range r.Definitions(env) {
		if d.Name == name {
			var m map[string]any
			_ = json.Unmarshal(d.Parameters, &m)
			return m
		}
	}
	return nil
}

func TestRobotParameterOnlyWithSeveralRobots(t *testing.T) {
	r, _, _ := setup(t, map[string]string{"mbot-1": "Scout"})
	env := &Env{TeamID: "rot"}
	drive := find(r, env, "fahren")
	if _, ok := drive["properties"].(map[string]any)["robot"]; ok {
		t.Errorf("single robot must not need a robot parameter: %v", drive)
	}
	// The registry offers exactly the tools the catalog (team page) lists.
	offered := map[string]bool{}
	for _, d := range r.Definitions(env) {
		offered[d.Name] = true
	}
	for _, info := range Catalog {
		if !offered[info.Name] {
			t.Errorf("%s is in the catalog but not offered", info.Name)
		}
		delete(offered, info.Name)
	}
	for name := range offered {
		t.Errorf("%s is offered but missing from the catalog", name)
	}

	r2, _, _ := setup(t, map[string]string{"mbot-1": "Scout", "mbot-2": "Träger"})
	drive = find(r2, env, "fahren")
	robot := drive["properties"].(map[string]any)["robot"].(map[string]any)
	if got := robot["enum"].([]any); len(got) != 2 || got[0] != "Scout" || got[1] != "Träger" {
		t.Errorf("robot enum = %v", got)
	}
	if req := drive["required"].([]any); req[len(req)-1] != "robot" {
		t.Errorf("robot not required: %v", req)
	}
	stop := find(r2, env, "anhalten")
	if enum := stop["properties"].(map[string]any)["robot"].(map[string]any)["enum"].([]any); enum[2] != "alle" {
		t.Errorf("stop enum = %v", enum)
	}
}

func TestCallRobotTools(t *testing.T) {
	r, bus, _ := setup(t, map[string]string{"mbot-1": "Scout", "mbot-2": "Träger"})
	env := &Env{TeamID: "rot"}
	ctx := context.Background()
	time.Sleep(20 * time.Millisecond) // let the stops from assigning the robots pass
	bus.mu.Lock()
	bus.cmds = nil // assigning robots stops them; only count the tool calls below
	bus.mu.Unlock()

	got := schemaOf(t, r.Call(ctx, env, "fahren_bis", `{"hoechstens_cm":100,"robot":"träger"}`))
	if got["ok"] != true || got["reason"] != "wall" || got["driven_cm"] != 42.0 || got["robot"] != "Träger" {
		t.Errorf("fahren_bis = %v", got)
	}
	got = schemaOf(t, r.Call(ctx, env, "drehen", `{"grad":90}`))
	if got["ok"] != false || !strings.Contains(got["error"].(string), "Scout, Träger") {
		t.Errorf("missing robot = %v", got)
	}
	got = schemaOf(t, r.Call(ctx, env, "drehen", `{"grad":90,"robot":"fremd"}`))
	if got["ok"] != false {
		t.Errorf("another team's robot must not be reachable: %v", got)
	}
	got = schemaOf(t, r.Call(ctx, env, "fahren", `{"robot":"Scout"}`))
	if got["ok"] != false || !strings.Contains(got["error"].(string), `"cm"`) {
		t.Errorf("missing argument = %v", got)
	}
	got = schemaOf(t, r.Call(ctx, env, "fly", `{}`))
	if got["ok"] != false {
		t.Errorf("unknown tool = %v", got)
	}
	got = schemaOf(t, r.Call(ctx, env, "anhalten", `{"robot":"alle"}`))
	if got["ok"] != true || len(got["robots"].([]any)) != 2 {
		t.Errorf("stop alle = %v", got)
	}
	bus.mu.Lock()
	defer bus.mu.Unlock()
	for _, c := range bus.cmds {
		if strings.HasPrefix(c, "mbot-3") {
			t.Errorf("command reached another team's robot: %v", bus.cmds)
		}
	}
	if bus.cmds[0] != "mbot-2:drive_until" {
		t.Errorf("first command = %v", bus.cmds)
	}
}

// The team page loads the notes once; it reloads them when the agent changes them.
func TestAgentNotesTellTheTeamPagesToReload(t *testing.T) {
	r, _, _ := setup(t, map[string]string{"mbot-1": "Scout"})
	env := &Env{TeamID: "rot", TaskID: "a1"}
	ctx := context.Background()
	_, ch, stop := r.Hub.Subscribe("rot", 0)
	defer stop()
	reloads := func() int {
		n := 0
		for {
			select {
			case e := <-ch:
				if e.Signal == live.SignalNotes {
					n++
				}
			case <-time.After(50 * time.Millisecond):
				return n
			}
		}
	}
	got := schemaOf(t, r.Call(ctx, env, "merken", `{"text":"Wand links"}`))
	if got["ok"] != true || reloads() != 1 {
		t.Errorf("remember = %v, want one notes signal", got)
	}
	if got = schemaOf(t, r.Call(ctx, env, "vergessen", `{"notiz_nr":999}`)); got["ok"] != false || reloads() != 0 {
		t.Errorf("forget of an unknown note = %v, want no notes signal", got)
	}
	got = schemaOf(t, r.Call(ctx, env, "merken", `{"text":"Tür rechts"}`))
	id := fmt.Sprintf("%.0f", got["note_id"])
	_ = reloads()
	if got = schemaOf(t, r.Call(ctx, env, "vergessen", `{"notiz_nr":`+id+`}`)); got["ok"] != true || reloads() != 1 {
		t.Errorf("forget = %v, want one notes signal", got)
	}
}

func TestSayThatReachesNobodyExplainsItself(t *testing.T) {
	r, _, _ := setup(t, map[string]string{"mbot-1": "Scout"})
	ctx := context.Background()
	// No agent of another team is running: the runtime reaches nobody.
	env := &Env{TeamID: "rot", Agents: []string{"Blau"}, Say: func(string, string) []string { return nil }}
	for to, want := range map[string]string{"alle": "kein Agent eines anderen Teams", "Blau": "Blau hat die Nachricht nicht bekommen"} {
		got := schemaOf(t, r.Call(ctx, env, "nachricht_an_agenten", `{"an":"`+to+`","text":"Hallo"}`))
		msg, _ := got["error"].(string)
		if got["ok"] != false || !strings.Contains(msg, want) || !strings.Contains(msg, "text_anzeigen") || !strings.Contains(msg, "team_nachricht") {
			t.Errorf("say to %s = %v, want an error that says why and what to use instead", to, got)
		}
		if list, ok := got["delivered"].([]any); !ok || len(list) != 0 {
			t.Errorf("say to %s: delivered = %#v, want an empty list", to, got["delivered"])
		}
	}
	env.Say = func(string, string) []string { return []string{"Blau"} }
	r2, _, _ := setup(t, map[string]string{"mbot-1": "Scout"})
	got := schemaOf(t, r2.Call(ctx, env, "nachricht_an_agenten", `{"an":"alle","text":"Hallo"}`))
	if _, failed := got["error"]; failed || got["ok"] != true || fmt.Sprint(got["delivered"]) != "[Blau]" {
		t.Errorf("delivered say = %v", got)
	}
	if d := r.Definitions(env); !strings.Contains(fmt.Sprint(d), "keine Sprachausgabe") {
		t.Error("the description of nachricht_an_agenten must tell it apart from text_anzeigen and team_nachricht")
	}
}

func TestStopOnColor(t *testing.T) {
	r, bus, _ := setup(t, map[string]string{"mbot-1": "Scout"})
	env := &Env{TeamID: "rot"}
	ctx := context.Background()
	sent := func(robotCmd string) any {
		bus.mu.Lock()
		defer bus.mu.Unlock()
		return bus.args[robotCmd]["stop_on_color"]
	}

	// The model is offered not_white and change, and no longer the name "any".
	for _, tool := range []string{"fahren_bis", "kurve_fahren", "linie_folgen_bis"} {
		prop := find(r, env, tool)["properties"].(map[string]any)["stopp_farbe"].(map[string]any)
		enum := fmt.Sprint(prop["enum"])
		if !strings.Contains(enum, "not_white") || !strings.Contains(enum, "change") || strings.Contains(enum, "any") {
			t.Errorf("%s: stopp_farbe enum = %s", tool, enum)
		}
		if d, _ := prop["description"].(string); !strings.Contains(d, "beim Start") || !strings.Contains(d, "stop_color_reached") {
			t.Errorf("%s: the parameter must explain the start rule and the miss itself: %q", tool, d)
		}
	}

	// "any" still works: the robot gets the name it knows.
	got := schemaOf(t, r.Call(ctx, env, "fahren_bis", `{"hoechstens_cm":50,"stopp_farbe":"any"}`))
	if got["ok"] != true || sent("drive_until") != "not_white" {
		t.Errorf("any: result %v, robot got stop_on_color %v, want not_white", got, sent("drive_until"))
	}
	for _, v := range []string{"any", "not_white", "change"} {
		if err := r.CheckArgs("fahren_bis", map[string]any{"hoechstens_cm": 50.0, "stopp_farbe": v}); err != nil {
			t.Errorf("a block with stop_on_color %s: %v", v, err)
		}
	}
	block := map[string]any{"hoechstens_cm": 50.0, "stopp_farbe": "any"}
	if _ = r.CheckArgs("fahren_bis", block); block["stopp_farbe"] != "any" {
		t.Errorf("checking a block must not change it: %v", block)
	}

	// The fake robot ends drive_until at a wall: a stop color that was asked for did not come.
	if got["reason"] != "wall" || got["stop_color_reached"] != false {
		t.Errorf("missed stop color = %v, want stop_color_reached false", got)
	}
	got = schemaOf(t, r.Call(ctx, env, "fahren_bis", `{"hoechstens_cm":50}`))
	if _, ok := got["stop_color_reached"]; ok {
		t.Errorf("no stop color asked for, but the result says %v", got)
	}
	for _, c := range []struct{ tool, args string }{
		{"fahren_bis", `{"hoechstens_cm":50,"stopp_farbe":"change"}`},
		{"kurve_fahren", `{"radius_cm":30,"grad":90,"stopp_farbe":"red"}`},
		{"linie_folgen_bis", `{"hoechstens_cm":50,"stopp_farbe":"not_white"}`},
	} {
		bus.mu.Lock()
		bus.reason = protocol.ReasonColor
		bus.mu.Unlock()
		got = schemaOf(t, r.Call(ctx, env, c.tool, c.args))
		if _, ok := got["stop_color_reached"]; ok || got["reason"] != "color" {
			t.Errorf("%s reached its color, result = %v", c.tool, got)
		}
		bus.mu.Lock()
		bus.reason = protocol.ReasonBlocked
		bus.mu.Unlock()
		got = schemaOf(t, r.Call(ctx, env, c.tool, c.args))
		if got["stop_color_reached"] != false {
			t.Errorf("%s got blocked, result = %v, want stop_color_reached false", c.tool, got)
		}
	}
}

func TestDriveArc(t *testing.T) {
	r, bus, _ := setup(t, map[string]string{"mbot-1": "Scout"})
	env := &Env{TeamID: "rot"}
	ctx := context.Background()
	schema := find(r, env, "kurve_fahren")
	if req := schema["required"].([]any); len(req) != 2 || req[0] != "radius_cm" || req[1] != "grad" {
		t.Errorf("required = %v", req)
	}
	got := schemaOf(t, r.Call(ctx, env, "kurve_fahren", `{"radius_cm":20,"grad":-360}`))
	if got["ok"] != true || got["reason"] != "done" {
		t.Errorf("kurve_fahren = %v", got)
	}
	bus.mu.Lock()
	args := bus.args["drive_arc"]
	bus.mu.Unlock()
	if len(args) != 2 || args["radius_cm"] != 20.0 || args["deg"] != -360.0 {
		t.Errorf("robot args = %v, want radius_cm and deg (signed, like turn)", args)
	}
	r.Call(ctx, env, "kurve_fahren", `{"radius_cm":30,"grad":360,"stopp_farbe":"red"}`)
	bus.mu.Lock()
	args = bus.args["drive_arc"]
	bus.mu.Unlock()
	if args["stop_on_color"] != "red" || args["deg"] != 360.0 {
		t.Errorf("robot args = %v, want stop_on_color passed on", args)
	}
	got = schemaOf(t, r.Call(ctx, env, "kurve_fahren", `{"grad":90}`))
	if got["ok"] != false || !strings.Contains(got["error"].(string), `"radius_cm"`) {
		t.Errorf("missing radius = %v", got)
	}
}

func TestNoRobot(t *testing.T) {
	r, _, _ := setup(t, nil)
	got := schemaOf(t, r.Call(context.Background(), &Env{TeamID: "rot"}, "sensoren_lesen", `{}`))
	if got["ok"] != false || !strings.Contains(got["error"].(string), "kein Roboter") {
		t.Errorf("sensoren_lesen without robot = %v", got)
	}
}

func TestServerTools(t *testing.T) {
	r, bus, st := setup(t, map[string]string{"mbot-1": "Scout"})
	ctx := context.Background()
	var finished string
	var said []string
	env := &Env{TeamID: "rot", TaskID: "a1", RunID: 0, Agents: []string{"Blau"},
		Finish: func(report string) { finished = report },
		Say:    func(to, text string) []string { said = append(said, to+":"+text); return []string{to} },
	}

	got := schemaOf(t, r.Call(ctx, env, "merken", `{"text":"Wand links"}`))
	if got["ok"] != true {
		t.Fatalf("merken = %v", got)
	}
	notes, _ := st.ListNotes(ctx, store.TeamTask{Team: "rot", Task: "a1"})
	if len(notes) != 1 || notes[0].Author != "agent" {
		t.Errorf("notes = %+v", notes)
	}
	got = schemaOf(t, r.Call(ctx, env, "vergessen", `{"notiz_nr":`+jsonNum(got["note_id"])+`}`))
	if got["ok"] != true {
		t.Errorf("vergessen = %v", got)
	}
	for _, kind := range []string{store.EventNoteAdded, store.EventNoteDeleted} {
		evs, _ := st.Events(ctx, kind)
		if len(evs) != 1 || evs[0].Actor != store.ActorAgent || evs[0].Team != "rot" || evs[0].Task != "a1" {
			t.Errorf("%s events = %+v", kind, evs)
		}
	}

	sayDef := find(r, env, "nachricht_an_agenten")
	to := sayDef["properties"].(map[string]any)["an"].(map[string]any)["enum"].([]any)
	if len(to) != 2 || to[0] != "Blau" || to[1] != "alle" {
		t.Errorf("say enum = %v", to)
	}
	for i := 0; i < 3; i++ {
		got = schemaOf(t, r.Call(ctx, env, "nachricht_an_agenten", `{"an":"Blau","text":"Hallo"}`))
	}
	if got["ok"] != false || len(said) != 2 {
		t.Errorf("say budget not enforced: %v, said %v", got, said)
	}

	_ = schemaOf(t, r.Call(ctx, env, "beenden", `{"bericht":"Fertig"}`))
	if finished != "Fertig" {
		t.Errorf("finish report = %q", finished)
	}

	done := make(chan map[string]any)
	go func() {
		done <- schemaOf(t, r.Call(ctx, env, "warten_auf", `{"ereignis":"button_a","hoechstens_s":5}`))
	}()
	time.Sleep(30 * time.Millisecond)
	bus.deliver("lab/mbot-3/event", `{"kind":"button_a","seq":1,"t_ms":1}`) // other team: ignored
	bus.deliver("lab/mbot-1/event", `{"kind":"clap","seq":2,"t_ms":2}`)     // other kind: ignored
	bus.deliver("lab/mbot-1/event", `{"kind":"button_a","seq":3,"t_ms":3}`)
	select {
	case got = <-done:
		if got["ok"] != true || got["robot"] != "Scout" {
			t.Errorf("warten_auf = %v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("warten_auf did not return")
	}
}

func jsonNum(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestGoalToolsPassArguments(t *testing.T) {
	r, bus, _ := setup(t, map[string]string{"mbot-1": "Scout"})
	env := &Env{TeamID: "rot"}
	time.Sleep(20 * time.Millisecond)
	bus.mu.Lock()
	bus.cmds = nil
	bus.mu.Unlock()
	for _, call := range [][2]string{
		{"drehen_bis_frei", `{"richtung":"links","min_frei_cm":50}`},
		{"umschauen", `{"von_grad":-45,"bis_grad":45}`},
		{"linie_folgen_bis", `{"hoechstens_cm":120,"stopp_farbe":"blue"}`},
		{"rueckweg", `{}`},
	} {
		got := schemaOf(t, r.Call(context.Background(), env, call[0], call[1]))
		if got["ok"] != true {
			t.Errorf("%s = %v", call[0], got)
		}
	}
	bus.mu.Lock()
	defer bus.mu.Unlock()
	want := []string{"mbot-1:turn_until_clear", "mbot-1:scan", "mbot-1:follow_line_until", "mbot-1:retrace_path"}
	if strings.Join(bus.cmds, ",") != strings.Join(want, ",") {
		t.Errorf("commands = %v", bus.cmds)
	}
	if got := schemaOf(t, r.Call(context.Background(), env, "drehen_bis_frei", `{}`)); got["ok"] != false {
		t.Errorf("missing direction must fail: %v", got)
	}
}

func TestScope(t *testing.T) {
	r, _, _ := setup(t, map[string]string{"mbot-1": "Scout", "mbot-2": "Träger"})
	env := &Env{TeamID: "rot"}
	scout := r.Scope(env, "fahren", `{"cm":10,"robot":"scout"}`)
	traeger := r.Scope(env, "drehen", `{"grad":90,"robot":"Träger"}`)
	all := r.Scope(env, "anhalten", `{"robot":"alle"}`)
	shared := r.Scope(env, "warten_auf", `{"ereignis":"clap","hoechstens_s":5}`)
	if len(scout.Robots) != 1 || scout.Robots[0] != "mbot-1" || len(all.Robots) != 2 || !shared.Shared {
		t.Fatalf("scopes: %+v %+v %+v", scout, all, shared)
	}
	for _, bad := range []Scope{
		r.Scope(env, "fahren", `{"cm":10,"robot":"fremd"}`), // another team's robot
		r.Scope(env, "fahren", `{"cm":10}`),                 // no robot named
		r.Scope(env, "fly", `{}`),
		r.Scope(env, "fahren", `kein json`),
	} {
		if bad.Shared || len(bad.Robots) > 0 || bad.Overlaps(shared) || bad.Overlaps(scout) {
			t.Errorf("a failing call must overlap nothing: %+v", bad)
		}
	}
	cases := []struct {
		a, b Scope
		want bool
	}{
		{scout, traeger, false},
		{scout, scout, true},
		{scout, all, true},
		{traeger, all, true},
		{scout, shared, true},
		{shared, shared, true},
	}
	for _, c := range cases {
		if c.a.Overlaps(c.b) != c.want || c.b.Overlaps(c.a) != c.want {
			t.Errorf("%+v overlaps %+v: want %v", c.a, c.b, c.want)
		}
	}
}

// tempo words reach the robot as its speed; the robot protocol keeps "speed".
func TestTempoWordsBecomeTheRobotSpeed(t *testing.T) {
	r, bus, _ := setup(t, map[string]string{"mbot-1": "Scout"})
	env := &Env{TeamID: "rot"}
	ctx := context.Background()
	time.Sleep(20 * time.Millisecond) // let the stops from assigning the robot pass

	r.Call(ctx, env, "fahren", `{"cm":10,"tempo":"schnell"}`)
	bus.mu.Lock()
	if got := bus.args["drive"]["speed"]; got != 70.0 {
		t.Errorf("schnell: speed = %v, want 70", got)
	}
	bus.mu.Unlock()

	r.Call(ctx, env, "fahren", `{"cm":10,"tempo":"langsam"}`)
	bus.mu.Lock()
	if got := bus.args["drive"]["speed"]; got != 20.0 {
		t.Errorf("langsam: speed = %v, want 20", got)
	}
	bus.mu.Unlock()

	r.Call(ctx, env, "fahren", `{"cm":10}`)
	bus.mu.Lock()
	if _, ok := bus.args["drive"]["speed"]; ok {
		t.Errorf("without tempo the robot keeps its default: %v", bus.args["drive"])
	}
	bus.mu.Unlock()

	got := schemaOf(t, r.Call(ctx, env, "fahren", `{"cm":10,"tempo":"turbo"}`))
	if got["ok"] != false {
		t.Errorf("unknown tempo word must be refused: %v", got)
	}
	for _, name := range []string{"fahren", "kurve_fahren", "fahren_bis", "linie_folgen_bis"} {
		props := find(r, env, name)["properties"].(map[string]any)
		if _, ok := props["speed"]; ok {
			t.Errorf("%s still takes speed", name)
		}
		if _, ok := props["tempo"]; !ok {
			t.Errorf("%s has no tempo", name)
		}
	}
}
