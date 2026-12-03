// Package tools holds the tool registry (name, JSON schema, handler) and the
// tool implementations. Robot tools become MQTT commands via the robots
// registry; the others run in the server. See docs/tools.md.
//
// Descriptions for the model are German, like the team prompts they sit next to.
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/dgloeckner/mbot-agent-lab/server/internal/config"
	"github.com/dgloeckner/mbot-agent-lab/server/internal/live"
	"github.com/dgloeckner/mbot-agent-lab/server/internal/llm"
	"github.com/dgloeckner/mbot-agent-lab/server/internal/robots"
	"github.com/dgloeckner/mbot-agent-lab/server/internal/store"
)

// AllRobots is the robot name that addresses every robot of the team (stop only).
const AllRobots = "alle"

// Env is what a tool call needs to know about the calling agent.
type Env struct {
	TeamID   string
	TaskID   string // the task of the run: merken and vergessen act on its notes
	TeamName string
	RunID    int64
	MsgID    int64 // newest inbox message: provenance for notes

	// Agents lists the names of other agents that can receive say.
	Agents []string
	// Say delivers a message to another agent ("alle" for everyone) and
	// returns the names it reached. Set by the agent runtime.
	Say func(to, text string) []string
	// Finish ends the run with a report. Set by the agent runtime.
	Finish func(report string)
}

// record writes an event after the fact; a failure is only logged.
func (r *Registry) record(e store.Event) {
	if err := r.Store.AddEvent(context.Background(), e); err != nil {
		slog.Error("record event", "kind", e.Kind, "team", e.Team, "err", err)
	}
}

func (e *Env) pair() store.TeamTask { return store.TeamTask{Team: e.TeamID, Task: e.TaskID} }

// robot parameter modes.
const (
	robotNone = iota // tool does not act on a robot
	robotOne         // acts on exactly one robot
	robotAll         // acts on one robot or on "alle"
)

type tool struct {
	name     string
	desc     string
	props    func(env *Env) map[string]any
	required []string
	robot    int
	run      func(ctx context.Context, c *call) any

	// manual: people (console) and team tools may run it without an agent.
	// A new tool is agent-only until it is flagged here.
	manual bool
	// ends are the stop reasons that count as a normal end. A result without
	// a reason ends normally when it is ok.
	ends []string
	// quiet: a display or sound tool. In a team tool it does not replace the
	// last result, so a light between a drive and its "wenn" changes nothing.
	quiet bool
}

// call carries one invocation.
type call struct {
	r      *Registry
	env    *Env
	args   map[string]any
	robots []robots.Robot // the targets, resolved from the robot parameter
	team   []robots.Robot // all robots of the team
}

// Registry is safe for concurrent use.
type Registry struct {
	Robots  *robots.Registry
	Store   *store.Store
	Hub     *live.Hub
	Budgets config.Budgets

	tools map[string]*tool
	order []string

	mu   sync.Mutex
	says map[string][]time.Time // team -> recent nachricht_an_agenten calls
}

// NewRegistry creates the registry with all ready tools.
func NewRegistry(rb *robots.Registry, st *store.Store, hub *live.Hub, budgets config.Budgets) *Registry {
	r := &Registry{Robots: rb, Store: st, Hub: hub, Budgets: budgets, tools: map[string]*tool{}, says: map[string][]time.Time{}}
	for _, t := range builtins() {
		r.tools[t.name] = t
		r.order = append(r.order, t.name)
	}
	return r
}

// Names returns the tool names in catalog order.
func (r *Registry) Names() []string { return append([]string(nil), r.order...) }

// Definitions builds the tool list for one agent. With several robots, robot
// tools get a required "robot" parameter listing the team's robot names.
func (r *Registry) Definitions(env *Env) []llm.Tool {
	team := r.Robots.TeamRobots(env.TeamID)
	out := make([]llm.Tool, 0, len(r.order))
	for _, name := range r.order {
		t := r.tools[name]
		out = append(out, llm.Tool{Name: name, Description: t.desc, Parameters: r.schema(t, env, team)})
	}
	return out
}

// schema is the JSON schema of a tool's arguments for one team, as the model
// sees it: with several robots, robot tools take a required "robot".
func (r *Registry) schema(t *tool, env *Env, team []robots.Robot) json.RawMessage {
	props := map[string]any{}
	if t.props != nil {
		props = t.props(env)
	}
	required := append([]string(nil), t.required...)
	if t.robot != robotNone && len(team) > 1 {
		var names []string
		for _, rb := range team {
			names = append(names, rb.Alias)
		}
		enum := names
		desc := "Welcher Roboter."
		if t.robot == robotAll {
			enum = append(append([]string(nil), names...), AllRobots)
			desc = "Welcher Roboter, oder \"alle\"."
		}
		props["robot"] = map[string]any{"type": "string", "enum": enum, "description": desc}
		required = append(required, "robot")
	}
	schema := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		schema["required"] = required
	}
	raw, _ := json.Marshal(schema)
	return raw
}

// Manual reports whether a person or a team tool may run the tool without an
// agent. Unknown tools are not.
func (r *Registry) Manual(name string) bool {
	t, ok := r.tools[name]
	return ok && t.manual
}

// ManualNames returns the by-hand tools in catalog order.
func (r *Registry) ManualNames() []string {
	var out []string
	for _, name := range r.order {
		if r.tools[name].manual {
			out = append(out, name)
		}
	}
	return out
}

// Quiet reports whether a tool only shows or plays something: in a team tool
// it does not replace the last result.
func (r *Registry) Quiet(name string) bool {
	t, ok := r.tools[name]
	return ok && t.quiet
}

// Known reports whether the registry or the catalog (planned tools) has a
// tool of this name. Team tools cannot take such a name.
func (r *Registry) Known(name string) bool {
	if _, ok := r.tools[name]; ok {
		return true
	}
	for _, info := range Catalog {
		if info.Name == name {
			return true
		}
	}
	return false
}

var wordPattern = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)

// Words are the names a prompt may write in code style that are no tools:
// argument names, enum values, end reasons and the result fields and values
// the descriptions name (reason, wall, color, driven_cm, …). Tool names are
// not among them.
func (r *Registry) Words() map[string]bool {
	words := map[string]bool{}
	for _, t := range r.tools {
		for _, w := range wordPattern.FindAllString(t.desc, -1) {
			words[w] = true
		}
		for _, e := range t.ends {
			words[e] = true
		}
		if t.props == nil {
			continue
		}
		for name, spec := range t.props(&Env{}) {
			words[name] = true
			if m, ok := spec.(map[string]any); ok {
				for _, v := range stringsOf(m["enum"]) {
					words[v] = true
				}
			}
		}
	}
	for name := range words {
		if r.Known(name) {
			delete(words, name)
		}
	}
	return words
}

// CheckArgs checks the fixed arguments of a block against the tool's schema:
// required arguments, type, enum, range and length. The robot is not part of
// a block; it is chosen when the team tool runs. Messages are German.
func (r *Registry) CheckArgs(name string, args map[string]any) error {
	t, ok := r.tools[name]
	if !ok {
		return fmt.Errorf("Das Werkzeug %q gibt es nicht.", name)
	}
	if _, ok := args["robot"]; ok {
		return errors.New("Den Roboter wählt ihr beim Ausführen, nicht im Block.")
	}
	for _, req := range t.required {
		if _, ok := args[req]; !ok {
			return fmt.Errorf("Es fehlt das Argument %q.", req)
		}
	}
	if t.props == nil {
		return nil
	}
	props := t.props(&Env{})
	for key := range args {
		if _, ok := props[key]; !ok {
			return fmt.Errorf("Das Argument %q kennt %s nicht.", key, name)
		}
	}
	return checkArgs(props, withAliases(args), true)
}

// Ends returns the stop reasons that count as a normal end of a tool.
func (r *Registry) Ends(name string) []string {
	if t, ok := r.tools[name]; ok {
		return append([]string(nil), t.ends...)
	}
	return nil
}

// NormalEnd reports whether a tool result is a normal end: its reason is one
// of the tool's ends, or it has no reason and is ok. Everything else (an
// obstacle on drive, line_lost, offline, a refused argument) is unexpected.
func (r *Registry) NormalEnd(name string, result json.RawMessage) bool {
	t, ok := r.tools[name]
	if !ok {
		return false
	}
	var res struct {
		OK     bool   `json:"ok"`
		Reason string `json:"reason"`
	}
	if json.Unmarshal(result, &res) != nil {
		return false
	}
	if res.Reason == "" {
		return res.OK
	}
	for _, e := range t.ends {
		if e == res.Reason {
			return true
		}
	}
	return false
}

// CallManual runs a tool for a person or a team tool, without an agent. Tools
// that need the agent runtime or make no sense by hand are refused with a
// German message, like any other mistake: "ok": false.
func (r *Registry) CallManual(ctx context.Context, env *Env, name string, rawArgs string) json.RawMessage {
	if t, ok := r.tools[name]; ok && !t.manual {
		b, _ := json.Marshal(fail("%s kann nur euer Agent benutzen, nicht ihr von Hand.", name))
		return b
	}
	return r.Call(ctx, env, name, rawArgs)
}

// CatalogFor returns the catalog for a team's page: every tool with whether
// it can be run by hand and, for those, the JSON schema of its arguments.
func (r *Registry) CatalogFor(env *Env) []Info {
	team := r.Robots.TeamRobots(env.TeamID)
	out := make([]Info, len(Catalog))
	for i, info := range Catalog {
		if t, ok := r.tools[info.Name]; ok && t.manual {
			info.Manual = true
			info.Schema = r.schema(t, env, team)
		}
		out[i] = info
	}
	return out
}

// Call runs a tool and returns its JSON result. Mistakes by the model (unknown
// tool, bad arguments, missing robot) come back as results with "ok": false,
// so the agent can correct itself; they are not Go errors.
func (r *Registry) Call(ctx context.Context, env *Env, name string, rawArgs string) json.RawMessage {
	res := r.call(ctx, env, name, rawArgs)
	b, err := json.Marshal(res)
	if err != nil {
		b, _ = json.Marshal(fail("Ergebnis konnte nicht gelesen werden."))
	}
	return b
}

func (r *Registry) call(ctx context.Context, env *Env, name, rawArgs string) any {
	t, ok := r.tools[name]
	if !ok {
		return fail("Das Werkzeug %q gibt es nicht. Verfügbar: %s.", name, strings.Join(r.order, ", "))
	}
	args := map[string]any{}
	if strings.TrimSpace(rawArgs) != "" {
		if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
			return fail("Die Argumente sind kein gültiges JSON-Objekt.")
		}
	}
	args = withAliases(args)
	for _, req := range t.required {
		if _, ok := args[req]; !ok {
			return fail("Es fehlt das Argument %q.", req)
		}
	}
	if t.props != nil {
		if err := checkArgs(t.props(env), args, false); err != nil {
			return fail("%s", err.Error())
		}
	}
	c := &call{r: r, env: env, args: args, team: r.Robots.TeamRobots(env.TeamID)}
	if t.robot != robotNone {
		targets, err := c.resolveRobots(t.robot == robotAll)
		if err != nil {
			return fail("%s", err.Error())
		}
		c.robots = targets
	}
	return t.run(ctx, c)
}

// Scope is what one call acts on. The agent runtime runs the calls of one
// model response at the same time when their scopes do not overlap.
type Scope struct {
	Robots  []string // IDs of the robots the call acts on
	Aliases []string // what the team calls them, in the same order
	Shared  bool     // the call acts on no robot: it keeps its place among all calls
}

// Robot is the one robot the call acts on, for the protocol; the zero value
// when it acts on none or on several.
func (s Scope) Robot() store.RobotRef {
	if len(s.Robots) != 1 {
		return store.RobotRef{}
	}
	return store.RobotRef{ID: s.Robots[0], Alias: s.Aliases[0]}
}

// Overlaps reports whether two calls must keep their order. A call that will
// fail its checks (no robots, not shared) overlaps nothing: it only returns
// an error.
func (s Scope) Overlaps(o Scope) bool {
	if (!s.Shared && len(s.Robots) == 0) || (!o.Shared && len(o.Robots) == 0) {
		return false
	}
	if s.Shared || o.Shared {
		return true
	}
	for _, a := range s.Robots {
		for _, b := range o.Robots {
			if a == b {
				return true
			}
		}
	}
	return false
}

// Scope resolves which robots a call would act on, with the same rules as
// Call. A call that would fail gets the zero Scope.
func (r *Registry) Scope(env *Env, name, rawArgs string) Scope {
	t, ok := r.tools[name]
	if !ok {
		return Scope{}
	}
	if t.robot == robotNone {
		return Scope{Shared: true}
	}
	args := map[string]any{}
	if strings.TrimSpace(rawArgs) != "" && json.Unmarshal([]byte(rawArgs), &args) != nil {
		return Scope{}
	}
	c := &call{r: r, env: env, args: args, team: r.Robots.TeamRobots(env.TeamID)}
	targets, err := c.resolveRobots(t.robot == robotAll)
	if err != nil {
		return Scope{}
	}
	s := Scope{}
	for _, rb := range targets {
		s.Robots = append(s.Robots, rb.ID)
		s.Aliases = append(s.Aliases, rb.Alias)
	}
	return s
}

func (c *call) resolveRobots(allowAll bool) ([]robots.Robot, error) {
	switch {
	case len(c.team) == 0:
		return nil, errors.New("Eurem Team ist gerade kein Roboter zugeteilt.")
	case len(c.team) == 1:
		return c.team, nil
	}
	want, _ := c.args["robot"].(string)
	if want == "" {
		return nil, fmt.Errorf("Gib mit robot an, welcher Roboter gemeint ist: %s.", aliases(c.team))
	}
	if allowAll && strings.EqualFold(want, AllRobots) {
		return c.team, nil
	}
	for _, rb := range c.team {
		if strings.EqualFold(rb.Alias, want) {
			return []robots.Robot{rb}, nil
		}
	}
	return nil, fmt.Errorf("Einen Roboter %q hat euer Team nicht. Es gibt: %s.", want, aliases(c.team))
}

func aliases(rs []robots.Robot) string {
	var names []string
	for _, rb := range rs {
		names = append(names, rb.Alias)
	}
	return strings.Join(names, ", ")
}

// --- helpers for results and arguments --------------------------------------

func fail(format string, args ...any) map[string]any {
	return map[string]any{"ok": false, "error": fmt.Sprintf(format, args...)}
}

func (c *call) num(key string, def float64) float64 {
	if v, ok := c.args[key].(float64); ok {
		return v
	}
	return def
}

func (c *call) str(key string) string {
	v, _ := c.args[key].(string)
	return strings.TrimSpace(v)
}

func clampRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// command sends a skill to one robot and turns the result into a tool result.
func (c *call) command(ctx context.Context, rb robots.Robot, name string, args map[string]any, timeout time.Duration) map[string]any {
	res, err := c.r.Robots.Send(ctx, rb.ID, name, args, timeout)
	out := map[string]any{"robot": rb.Alias}
	switch {
	case errors.Is(err, robots.ErrOffline):
		out["ok"], out["reason"], out["error"] = false, "offline", rb.Alias+" ist nicht verbunden."
		return out
	case errors.Is(err, robots.ErrTimeout):
		out["ok"], out["reason"], out["error"] = false, "timeout", rb.Alias+" hat nicht rechtzeitig geantwortet."
		return out
	case errors.Is(err, context.Canceled):
		out["ok"], out["reason"], out["error"] = false, "stopped", rb.Alias+" wurde angehalten."
		return out
	case err != nil:
		out["ok"], out["error"] = false, err.Error()
		return out
	}
	out["ok"], out["reason"] = res.OK, string(res.Reason)
	if res.Error != "" {
		out["error"] = res.Error
	}
	if len(res.Data) > 0 {
		var data map[string]any
		if json.Unmarshal(res.Data, &data) == nil {
			for k, v := range data {
				out[k] = v
			}
		}
	}
	return out
}

func robotState(rb robots.Robot) map[string]any {
	s := rb.State
	return map[string]any{
		"robot": rb.Alias, "online": rb.Online && rb.Accepted, "distance_cm": s.DistanceCM, "floor": s.Floor, "color": s.Color,
		"line": s.Line, "yaw": s.Yaw, "battery": s.Battery, "tilted": s.Tilted, "skill": s.Skill,
	}
}

// allowSay enforces max_agent_messages_per_minute.
func (r *Registry) allowSay(team string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	recent := r.says[team][:0]
	for _, t := range r.says[team] {
		if now.Sub(t) < time.Minute {
			recent = append(recent, t)
		}
	}
	if len(recent) >= r.Budgets.MaxAgentMessagesPerMinute {
		r.says[team] = recent
		return false
	}
	r.says[team] = append(recent, now)
	return true
}

// colorMotion sends a motion skill that takes stop_on_color to the first
// robot. A motion that was to end at a color and ended otherwise says so in
// stop_color_reached, so nobody has to read it out of reason and floor. A
// result with an error (robot offline, bad argument) already says what went wrong.
func (c *call) colorMotion(ctx context.Context, name string, args map[string]any) map[string]any {
	out := c.command(ctx, c.robots[0], name, args, motionTimeout)
	_, asked := args["stop_on_color"]
	if _, failed := out["error"]; asked && !failed && out["reason"] != "color" {
		out["stop_color_reached"] = false
	}
	return out
}

// notesChanged tells the team's open pages to reload the notes: the agent changed them.
func (c *call) notesChanged() {
	if c.r.Hub != nil {
		c.r.Hub.Signal(c.env.TeamID, live.SignalNotes)
	}
}

// pick copies the given arguments, if present, into a command's args.
func (c *call) pick(keys ...string) map[string]any {
	out := map[string]any{}
	for _, k := range keys {
		if v, ok := c.args[k]; ok {
			out[k] = v
		}
	}
	return out
}

// sayHelp ends the answer to a say nobody got: what say is for and what to use instead.
const sayHelp = "nachricht_an_agenten erreicht nur die Agenten anderer Teams. Für das Display eures Roboters nimm text_anzeigen, für euer eigenes Team team_nachricht."

// motionTimeout is the robot's limit per motion command plus two seconds.
const motionTimeout = 22 * time.Second

var floorColors = []string{"white", "black", "red", "yellow", "green", "blue", "not_white", "change"}

// stopColorHelp explains stop_on_color once, at the parameter of every tool that has it.
const stopColorHelp = "Bodenfarbe, an der die Bewegung endet (reason color). Ein Farbname: sobald eine der vier Bodensonden diese Farbe sieht. not_white: jede Farbe außer Weiß, also der nächste farbige oder schwarze Streifen. change: der erste Farbwechsel, egal von welcher Farbe aus, also sobald zwei Sonden eine Farbe sehen, die beim Start keine Sonde gesehen hat (auch von Rot auf Weiß). Nur für Farbnamen und not_white gilt: Steht der Roboter beim Start schon auf der Farbe, zählt sie erst, wenn er sie verlassen hat und wieder erreicht; von einem roten Feld aus fährt er mit not_white also über Weiß hinweg bis zur nächsten Farbe. Endet die Bewegung aus einem anderen Grund, steht stop_color_reached false im Ergebnis: Die Farbe kam nicht."

func stopColorProp() map[string]any {
	return map[string]any{"type": "string", "enum": floorColors, "description": stopColorHelp}
}

// withAliases replaces argument values that have a clearer name by now.
// Stored team tools and prompts written earlier may still say "any".
func withAliases(args map[string]any) map[string]any {
	if args["stopp_farbe"] != "any" {
		return args
	}
	out := make(map[string]any, len(args))
	for k, v := range args {
		out[k] = v
	}
	out["stopp_farbe"] = "not_white"
	return out
}

// blockedHelp explains the reasons blocked and tilted once, in the fahren tool; the others refer to it.
const blockedHelp = "reason blocked heißt: Der Roboter steckt fest. Er ist gegen etwas gestoßen, das der Abstandssensor nicht sieht (zu niedrig, näher als 5 cm, seitlich oder hinter ihm). blocked_by sagt, woran er es gemerkt hat: motor_power heißt, die Motoren brauchten deutlich mehr Kraft, als das Tempo verlangt, er drückt also gegen etwas, das nicht nachgibt, und die Räder drehen dabei durch; nose_up heißt, seine Nase hat sich gehoben, er klettert also auf etwas hinauf. driven_cm ist dann zu groß, weil durchdrehende Räder mitzählen. Fahr nicht noch einmal in dieselbe Richtung, sondern erst ein Stück in die Gegenrichtung (nach einer Vorwärtsfahrt zum Beispiel fahren mit cm -10), dreh dich weg und nimm einen anderen Weg. reason tilted heißt: Der Roboter ist umgekippt oder wurde hochgehoben (mehr als 45 Grad geneigt); sensoren_lesen zeigt mit tilted, ob er wieder steht."

// floorHelp explains the floor trace once, in the fahren tool; the others refer to it.
const floorHelp = "floor ist die Bodenspur: eine Liste aus [Position, Muster]. Die Position zählt ab Beginn der Bewegung, in cm beim Fahren (auch auf einer Kurve, entlang des Wegs), in Grad beim Drehen auf der Stelle. Das Muster sind vier Buchstaben für die vier Bodensonden von links nach rechts: w weiß, k schwarz, r rot, y gelb, g grün, b blau, ? unklar. Ein Eintrag gilt bis zum nächsten. Höchstens 20 Einträge; steht floor_truncated true dabei, fahre kürzere Strecken."

// tempoRPM maps the speed words of the tools to the robot's wheel speed (RPM).
// A tool without tempo keeps its own default.
var tempoRPM = map[string]float64{"langsam": 20, "normal": 40, "schnell": 70}

const tempoHelp = "Wie schnell er fährt: langsam ist genauer, schnell kommt früher an. Ohne Angabe das Standardtempo des Werkzeugs."

func tempoProp() map[string]any {
	return map[string]any{"type": "string", "enum": []string{"langsam", "normal", "schnell"}, "description": tempoHelp}
}

// tempoSpeed sets the robot's speed argument from tempo, if given.
func (c *call) tempoSpeed(args map[string]any) {
	if word, ok := c.args["tempo"].(string); ok {
		if rpm, ok := tempoRPM[word]; ok {
			args["speed"] = rpm
		}
	}
}

var ledColors = []string{"red", "green", "blue", "yellow", "purple", "cyan", "white", "orange", "off"}
var robotEvents = []string{"obstacle_near", "obstacle_clear", "color_changed", "tilted", "button_a", "button_b", "clap", "battery_low"}

const maxNotes = 20

func static(props map[string]any) func(*Env) map[string]any {
	return func(*Env) map[string]any {
		out := make(map[string]any, len(props))
		for k, v := range props {
			out[k] = v
		}
		return out
	}
}

// robotDirection and robotScanFace translate the agent's words to the robot's values.
var robotDirection = map[string]string{"links": "left", "rechts": "right"}
var robotScanFace = map[string]string{"freieste": "best", "start": "start"}

// passAs copies agent arguments into a command under the robot's names: pairs
// of robot name and agent name. An argument the agent did not give stays out.
func (c *call) passAs(out map[string]any, pairs ...string) map[string]any {
	for i := 0; i+1 < len(pairs); i += 2 {
		if v, ok := c.args[pairs[i+1]]; ok {
			out[pairs[i]] = v
		}
	}
	return out
}

func builtins() []*tool {
	return []*tool{
		{
			name:   "fahren",
			manual: true, ends: []string{"done"},
			desc:     "Fährt geradeaus um cm Zentimeter, negative Werte fahren rückwärts. Vorwärts hält er von selbst vor einem Hindernis an (reason obstacle). Hinten hat er keinen Sensor: rückwärts fährt er blind, auch gegen eine Wand, also nur dorthin, wo sicher frei ist, etwa ein Stück auf dem Weg zurück, den er gerade gekommen ist. Ergebnis: driven_cm, reason (done, obstacle, blocked, stopped, tilted, timeout), floor und min_distance_cm. " + blockedHelp + " " + floorHelp,
			props:    static(map[string]any{"cm": map[string]any{"type": "number", "minimum": -300, "maximum": 300}, "tempo": tempoProp()}),
			required: []string{"cm"}, robot: robotOne,
			run: func(ctx context.Context, c *call) any {
				args := map[string]any{"cm": c.num("cm", 0)}
				c.tempoSpeed(args)
				return c.command(ctx, c.robots[0], "drive", args, motionTimeout)
			},
		},
		{
			name:   "drehen",
			manual: true, ends: []string{"done"},
			desc:     "Dreht auf der Stelle um grad Grad. Positiv dreht nach rechts, negativ nach links. Beim Drehen prüft er keine Hindernisse; dicht an einer Wand kann er sie mit einer Ecke streifen. Bleibt er dabei hängen, endet er mit reason blocked (wie bei fahren). Ergebnis: turned_deg, reason und floor (wie bei fahren, Position in Grad).",
			props:    static(map[string]any{"grad": map[string]any{"type": "number", "minimum": -720, "maximum": 720}}),
			required: []string{"grad"}, robot: robotOne,
			run: func(ctx context.Context, c *call) any {
				return c.command(ctx, c.robots[0], "turn", map[string]any{"deg": c.num("grad", 0)}, motionTimeout)
			},
		},
		{
			name:   "kurve_fahren",
			manual: true, ends: []string{"done", "color"},
			desc: "Fährt vorwärts eine Kurve auf einem Kreis mit dem Radius radius_cm (gemessen bis zur Kreismitte). grad sagt, wie weit sich die Fahrtrichtung dabei dreht: 360 ist ein ganzer Kreis, 180 ein Halbkreis, 90 eine Viertelkurve. Positiv ist eine Rechtskurve, negativ eine Linkskurve. Mit stopp_farbe hält er vorher an, sobald die Bodenfarbe erscheint (reason color), wie bei fahren_bis; mit change am ersten Farbwechsel. Hält von selbst bei einem Hindernis an; steckt er fest, endet er mit reason blocked (wie bei fahren). Nach 20 Sekunden ist Schluss (reason timeout); mit Standardtempo schafft er darin etwa 2,5 m, größere Kreise also in Teilen oder schneller fahren. Ergebnis: turned_deg, driven_cm, reason (done, color, obstacle, blocked, stopped, tilted, timeout), color, floor (wie bei fahren, Position in cm entlang der Kurve), min_distance_cm und stop_color_reached false, wenn stopp_farbe verlangt war und nicht kam.",
			props: static(map[string]any{
				"radius_cm":   map[string]any{"type": "number", "minimum": 10, "maximum": 200, "description": "Abstand bis zur Kreismitte in cm."},
				"grad":        map[string]any{"type": "number", "minimum": -720, "maximum": 720, "description": "Wie weit sich die Fahrtrichtung dreht; positiv rechts."},
				"stopp_farbe": stopColorProp(),
				"tempo":       tempoProp(),
			}),
			required: []string{"radius_cm", "grad"}, robot: robotOne,
			run: func(ctx context.Context, c *call) any {
				args := c.passAs(map[string]any{}, "radius_cm", "radius_cm", "stop_on_color", "stopp_farbe")
				c.tempoSpeed(args)
				args["deg"] = c.num("grad", 0)
				return c.colorMotion(ctx, "drive_arc", args)
			},
		},
		{
			name:   "fahren_bis",
			manual: true, ends: []string{"wall", "color", "obstacle", "max_cm"},
			desc: "Fährt geradeaus, bis eine Wand näher als stopp_wand_cm ist (reason wall), die Bodenfarbe stopp_farbe erscheint (reason color) oder hoechstens_cm gefahren sind (reason max_cm). Ohne stopp_wand_cm hält er nur vor Hindernissen oder der Farbe an. Vor einem Hindernis hält er immer von selbst an (reason obstacle), auch ohne stopp_wand_cm. Steckt er fest, endet er mit reason blocked (wie bei fahren). Für stopp_farbe gibt es Farbnamen, not_white (jede Farbe außer Weiß) und change (der erste Farbwechsel, egal von welcher Farbe aus: nimm change für \"fahre, bis sich die Bodenfarbe ändert\"); die Einzelheiten stehen am Parameter. Der Roboter prüft das selbst mit geglätteten Messwerten. Ergebnis: driven_cm, reason, distance_cm, color, floor (wie bei fahren), min_distance_cm und stop_color_reached false, wenn stopp_farbe verlangt war und die Fahrt aus einem anderen Grund endete: Dann ist das Ziel nicht erreicht.",
			props: static(map[string]any{
				"hoechstens_cm": map[string]any{"type": "number", "minimum": 1, "maximum": 300, "description": "Höchstens so weit fahren, in cm."},
				"stopp_wand_cm": map[string]any{"type": "number", "minimum": 3, "maximum": 100, "description": "Anhalten, sobald der Abstand nach vorn kleiner ist, in cm."},
				"stopp_farbe":   stopColorProp(),
				"tempo":         tempoProp(),
			}),
			required: []string{"hoechstens_cm"}, robot: robotOne,
			run: func(ctx context.Context, c *call) any {
				args := c.passAs(map[string]any{"max_cm": c.num("hoechstens_cm", 0)}, "stop_below_cm", "stopp_wand_cm", "stop_on_color", "stopp_farbe")
				c.tempoSpeed(args)
				return c.colorMotion(ctx, "drive_until", args)
			},
		},
		{
			name:   "drehen_bis_frei",
			manual: true, ends: []string{"clear", "max_deg"},
			desc: "Dreht auf der Stelle nach richtung (links oder rechts), mindestens min_grad, und weiter, bis vorne mindestens min_frei_cm frei sind (reason clear), höchstens max_grad (reason max_deg). Der Roboter entscheidet das selbst mit geglätteten Messwerten. Ergebnis: turned_deg (positiv ist rechts, also bei links negativ), distance_cm und floor (wie bei fahren, Position in Grad).",
			props: static(map[string]any{
				"richtung":    map[string]any{"type": "string", "enum": []string{"links", "rechts"}},
				"min_frei_cm": map[string]any{"type": "number", "minimum": 10, "maximum": 200, "description": "Freier Weg nach vorn, Standard 40."},
				"min_grad":    map[string]any{"type": "number", "minimum": 0, "maximum": 180, "description": "Mindestens so weit drehen, auch wenn schon frei ist. Standard 20."},
				"max_grad":    map[string]any{"type": "number", "minimum": 10, "maximum": 720, "description": "Höchstens so weit drehen, Standard 360."},
			}),
			required: []string{"richtung"}, robot: robotOne,
			run: func(ctx context.Context, c *call) any {
				args := map[string]any{}
				if word := c.str("richtung"); word != "" {
					args["direction"] = robotDirection[word]
				}
				return c.command(ctx, c.robots[0], "turn_until_clear", c.passAs(args, "min_cm", "min_frei_cm", "min_deg", "min_grad", "max_deg", "max_grad"), motionTimeout)
			},
		},
		{
			name:   "umschauen",
			manual: true, ends: []string{"done"},
			desc: "Schaut sich um: dreht von von_grad bis bis_grad (relativ zur aktuellen Richtung, positiv ist rechts), misst dabei in Schritten von schritt_grad und dreht sich danach in die freieste Richtung (ausrichten freieste) oder wieder in die Startrichtung (ausrichten start). Ergebnis: profile als Liste [Winkel, cm], best_deg, best_cm, turned_deg.",
			props: static(map[string]any{
				"von_grad":     map[string]any{"type": "number", "minimum": -180, "maximum": 180, "description": "Standard -90."},
				"bis_grad":     map[string]any{"type": "number", "minimum": -180, "maximum": 180, "description": "Standard 90."},
				"schritt_grad": map[string]any{"type": "number", "minimum": 10, "maximum": 45, "description": "Standard 15."},
				"ausrichten":   map[string]any{"type": "string", "enum": []string{"freieste", "start"}, "description": "Wohin er sich danach dreht: in die freieste Richtung oder zurück zum Start. Standard freieste."},
			}),
			robot: robotOne,
			run: func(ctx context.Context, c *call) any {
				args := c.passAs(map[string]any{}, "from_deg", "von_grad", "to_deg", "bis_grad", "step_deg", "schritt_grad")
				if word := c.str("ausrichten"); word != "" {
					args["face"] = robotScanFace[word]
				}
				return c.command(ctx, c.robots[0], "scan", args, motionTimeout)
			},
		},
		{
			name:   "linie_folgen_bis",
			manual: true, ends: []string{"color", "crossing", "max_cm"},
			desc: "Folgt einer Linie auf dem Boden und lenkt dabei selbst. Endet an der Farbe stopp_farbe (reason color, zählt wie bei fahren_bis; change hält an der nächsten Farbmarke, weil die Sonden Schwarz und Weiß schon beim Start sehen), an einer Kreuzung (reason crossing, abschaltbar mit an_kreuzung_halten false), wenn die Linie aufhört (reason line_lost) oder nach hoechstens_cm (reason max_cm). Vor einem Hindernis hält er von selbst an (reason obstacle); steckt er fest, endet er mit reason blocked (wie bei fahren). Ergebnis: driven_cm, reason, color, floor (wie bei fahren) und stop_color_reached false, wenn stopp_farbe verlangt war und nicht kam.",
			props: static(map[string]any{
				"hoechstens_cm":      map[string]any{"type": "number", "minimum": 1, "maximum": 300},
				"stopp_farbe":        stopColorProp(),
				"an_kreuzung_halten": map[string]any{"type": "boolean", "description": "Bei einer Kreuzung anhalten. Standard true."},
				"tempo":              tempoProp(),
			}),
			required: []string{"hoechstens_cm"}, robot: robotOne,
			run: func(ctx context.Context, c *call) any {
				args := c.passAs(map[string]any{}, "max_cm", "hoechstens_cm", "stop_on_color", "stopp_farbe", "stop_at_crossing", "an_kreuzung_halten")
				c.tempoSpeed(args)
				return c.colorMotion(ctx, "follow_line_until", args)
			},
		},
		{
			name:   "rueckweg",
			manual: true, ends: []string{"done", "empty"},
			desc:  "Fährt den Weg zurück, den er seit Laufbeginn gefahren ist (oder seit dem letzten vollständigen Rückweg). Er geht die gespeicherten Strecken und Drehungen in umgekehrter Reihenfolge durch und fährt jede Strecke vorwärts, damit er Hindernisse sieht. Gerade Strecken fährt er genau zurück; eine Kurve fährt er als gerade Sehne zurück. Eine Linienfahrt ist als gerade Strecke gespeichert und kommt deshalb nicht auf der Linie zurück. Am Ende steht er am Start; war die erste Strecke eine Vorwärtsfahrt, ist er dabei um 180 Grad zu seiner Startrichtung gedreht. Ergebnis: segments (abgefahrene Wegstücke), driven_cm (bei diesem Aufruf gefahrene Strecke ohne Drehungen), distance_cm (Abstand nach vorn am Ende, keine Strecke) und reason: done, empty (kein Weg gespeichert), obstacle, blocked (steckt fest, wie bei fahren), stopped, tilted oder timeout (nach 20 Sekunden). Bei einem Abbruch bleibt der Rest gespeichert, ein neuer Aufruf fährt von dort weiter.",
			robot: robotOne,
			run: func(ctx context.Context, c *call) any {
				return c.command(ctx, c.robots[0], "retrace_path", nil, motionTimeout)
			},
		},
		{
			name: "anhalten", desc: "Hält sofort an. Mit robot \"alle\" halten alle eure Roboter an.",
			manual: false, ends: []string{"done"},
			robot: robotAll,
			run: func(ctx context.Context, c *call) any {
				var results []any
				ok := true
				for _, rb := range c.robots {
					res := c.command(ctx, rb, "stop", nil, 3*time.Second)
					ok = ok && res["ok"] == true
					results = append(results, res)
				}
				if len(results) == 1 {
					return results[0]
				}
				return map[string]any{"ok": ok, "robots": results}
			},
		},
		{
			name: "sensoren_lesen", desc: "Liest den aktuellen Zustand: distance_cm (Abstand nach vorn), floor (Muster unter den vier Bodensonden von links nach rechts, Buchstaben wie bei fahren), color (Boden), line, yaw (Richtung in Grad), battery, tilted, skill.",
			manual: true, ends: []string{"done"},
			robot: robotOne,
			run: func(_ context.Context, c *call) any {
				st := robotState(c.robots[0])
				st["ok"] = true
				return st
			},
		},
		{
			name: "roboter_liste", desc: "Listet alle Roboter eures Teams mit Name, Verbindung, Akku und Zustand.",
			manual: false, ends: []string{"done"},
			run: func(_ context.Context, c *call) any {
				var list []any
				for _, rb := range c.team {
					list = append(list, robotState(rb))
				}
				return map[string]any{"ok": true, "robots": list}
			},
		},
		{
			name:   "warten_auf",
			manual: true, ends: []string{"timeout"},
			desc: "Wartet, bis einer eurer Roboter das Ereignis ereignis meldet, höchstens hoechstens_s Sekunden. Gezählt werden nur Ereignisse ab diesem Aufruf. Ergebnis: event, robot, data oder reason timeout.",
			props: static(map[string]any{
				"ereignis":     map[string]any{"type": "string", "enum": robotEvents, "description": "obstacle_near: Hindernis unter 15 cm vorn. obstacle_clear: vorn wieder über 20 cm frei. color_changed: neue Bodenfarbe (data: color, previous). tilted: umgekippt oder hochgehoben. button_a, button_b: Knopf gedrückt. clap: Klatschen. battery_low: Akku unter 15 Prozent."},
				"hoechstens_s": map[string]any{"type": "number", "minimum": 1, "maximum": 60},
			}),
			required: []string{"ereignis", "hoechstens_s"},
			run: func(ctx context.Context, c *call) any {
				kind := c.str("ereignis")
				timeout := time.Duration(max(1, min(60, c.num("hoechstens_s", 10)))) * time.Second
				ch := make(chan robots.Event, 16)
				c.r.Robots.Subscribe(ch)
				defer c.r.Robots.Unsubscribe(ch)
				timer := time.NewTimer(timeout)
				defer timer.Stop()
				for {
					select {
					case ev := <-ch:
						if ev.Event.Kind != kind {
							continue
						}
						for _, rb := range c.team {
							if rb.ID == ev.RobotID {
								var data any
								_ = json.Unmarshal(ev.Event.Data, &data)
								return map[string]any{"ok": true, "event": kind, "robot": rb.Alias, "data": data}
							}
						}
					case <-timer.C:
						return map[string]any{"ok": false, "reason": "timeout"}
					case <-ctx.Done():
						return map[string]any{"ok": false, "reason": "stopped"}
					}
				}
			},
		},
		{
			name:   "licht",
			manual: true, ends: []string{"done"}, quiet: true,
			desc:     "Schaltet die Lichter des Roboters in einer Farbe.",
			props:    static(map[string]any{"farbe": map[string]any{"type": "string", "enum": ledColors}}),
			required: []string{"farbe"}, robot: robotOne,
			run: func(ctx context.Context, c *call) any {
				return c.command(ctx, c.robots[0], "set_leds", map[string]any{"color": c.str("farbe")}, 3*time.Second)
			},
		},
		{
			name:   "text_anzeigen",
			manual: true, ends: []string{"done"}, quiet: true,
			desc:     "Zeigt einen kurzen Text (höchstens 60 Zeichen) auf dem Display des Roboters.",
			props:    static(map[string]any{"text": map[string]any{"type": "string", "maxLength": 60}}),
			required: []string{"text"}, robot: robotOne,
			run: func(ctx context.Context, c *call) any {
				return c.command(ctx, c.robots[0], "show_text", map[string]any{"text": clampRunes(c.str("text"), 60)}, 3*time.Second)
			},
		},
		{
			name:   "ton_abspielen",
			manual: true, ends: []string{"done"}, quiet: true,
			desc:     "Spielt einen kurzen Ton.",
			props:    static(map[string]any{"ton": map[string]any{"type": "string", "enum": []string{"hello", "yeah", "wow", "laugh", "sad", "surprised", "beeps"}}}),
			required: []string{"ton"}, robot: robotOne,
			run: func(ctx context.Context, c *call) any {
				return c.command(ctx, c.robots[0], "play_sound", map[string]any{"name": c.str("ton")}, 3*time.Second)
			},
		},
		{
			name: "blinken", desc: "Lässt den Roboter einige Sekunden blinken und piepen, damit Menschen ihn finden.",
			manual: true, ends: []string{"done"}, quiet: true,
			robot: robotOne,
			run: func(ctx context.Context, c *call) any {
				return c.command(ctx, c.robots[0], "identify", nil, 3*time.Second)
			},
		},
		{
			name:   "nachricht_an_agenten",
			manual: false, ends: []string{"done"},
			desc: "Schickt dem Agenten eines anderen Teams eine Nachricht, mit an \"alle\" den Agenten aller anderen Teams. Das ist keine Sprachausgabe und erreicht nicht euer eigenes Team: Für das Display eures Roboters nimm text_anzeigen, für euer Team team_nachricht. Der Text erscheint auch auf dem Display eures Roboters. Höchstens 60 Zeichen. Ergebnis: delivered, die Teams, deren Agent die Nachricht bekommen hat. Läuft gerade kein Agent eines anderen Teams, bekommt sie niemand (ok false).",
			props: func(env *Env) map[string]any {
				to := append(append([]string(nil), env.Agents...), AllRobots)
				sort.Strings(to[:len(to)-1])
				return map[string]any{
					"an":   map[string]any{"type": "string", "enum": to, "description": "Name des anderen Teams oder \"alle\"."},
					"text": map[string]any{"type": "string", "maxLength": 60},
				}
			},
			required: []string{"an", "text"},
			run: func(ctx context.Context, c *call) any {
				if c.env.Say == nil {
					return fail("Reden ist gerade nicht möglich.")
				}
				if !c.r.allowSay(c.env.TeamID) {
					return fail("Zu viele Nachrichten: höchstens %d pro Minute. Warte etwas.", c.r.Budgets.MaxAgentMessagesPerMinute)
				}
				text := clampRunes(c.str("text"), 60)
				for _, rb := range c.team {
					_ = c.command(ctx, rb, "show_text", map[string]any{"text": text}, 2*time.Second)
					break // the first robot is the speaker
				}
				to := c.str("an")
				if delivered := c.env.Say(to, text); len(delivered) > 0 {
					return map[string]any{"ok": true, "delivered": delivered}
				}
				out := fail("%s hat die Nachricht nicht bekommen: Der Agent dieses Teams läuft gerade nicht. %s", to, sayHelp)
				if strings.EqualFold(to, AllRobots) {
					out = fail("Niemand hat die Nachricht bekommen: Gerade läuft kein Agent eines anderen Teams. %s", sayHelp)
				}
				out["delivered"] = []string{}
				return out
			},
		},
		{
			name:   "team_nachricht",
			manual: false, ends: []string{"done"},
			desc:     "Schreibt eurem Team eine Nachricht ins Protokoll. Höchstens 300 Zeichen; der Agent bekommt darauf keine Antwort.",
			props:    static(map[string]any{"text": map[string]any{"type": "string", "maxLength": 300}}),
			required: []string{"text"},
			run: func(_ context.Context, c *call) any {
				c.r.Hub.Publish(c.env.TeamID, live.LogEntry{Source: live.SourceAgent, Kind: "team_nachricht", Text: clampRunes(c.str("text"), 300)})
				return map[string]any{"ok": true}
			},
		},
		{
			name:   "merken",
			manual: false, ends: []string{"done"},
			desc:     "Legt eine Notiz an. Notizen siehst du in jeder Runde, auch in späteren Läufen. Höchstens 200 Zeichen, höchstens 20 Notizen.",
			props:    static(map[string]any{"text": map[string]any{"type": "string", "maxLength": 200}}),
			required: []string{"text"},
			run: func(ctx context.Context, c *call) any {
				existing, err := c.r.Store.ListNotes(ctx, c.env.pair())
				if err != nil {
					return fail("Notizen sind gerade nicht erreichbar.")
				}
				if len(existing) >= maxNotes {
					return fail("Es gibt schon %d Notizen. Lösche zuerst eine mit vergessen.", maxNotes)
				}
				n, err := c.r.Store.AddNoteFrom(ctx, c.env.pair(), clampRunes(c.str("text"), 200), "agent", c.env.RunID, c.env.MsgID)
				if err != nil {
					return fail("Die Notiz konnte nicht gespeichert werden.")
				}
				c.r.record(store.Event{Kind: store.EventNoteAdded, Actor: store.ActorAgent, Team: c.env.TeamID, Task: c.env.TaskID, Run: c.env.RunID,
					Data: map[string]any{"note_id": n.ID, "author": "agent"}})
				c.notesChanged()
				return map[string]any{"ok": true, "note_id": n.ID}
			},
		},
		{
			name:   "vergessen",
			manual: false, ends: []string{"done"},
			desc:     "Löscht eine Notiz anhand ihrer Nummer notiz_nr. Die Nummer steht in eckigen Klammern vor der Notiz, zum Beispiel [3].",
			props:    static(map[string]any{"notiz_nr": map[string]any{"type": "integer"}}),
			required: []string{"notiz_nr"},
			run: func(ctx context.Context, c *call) any {
				id := int64(c.num("notiz_nr", 0))
				if err := c.r.Store.DeleteNote(ctx, c.env.pair(), id); err != nil {
					return fail("Diese Notiz gibt es nicht.")
				}
				c.r.record(store.Event{Kind: store.EventNoteDeleted, Actor: store.ActorAgent, Team: c.env.TeamID, Task: c.env.TaskID, Run: c.env.RunID,
					Data: map[string]any{"note_id": id, "author": "agent"}})
				c.notesChanged()
				return map[string]any{"ok": true}
			},
		},
		{
			name:   "beenden",
			manual: false, ends: []string{"done"},
			desc:     "Beendet den Lauf. bericht ist dein ehrlicher Bericht an das Team: was du getan hast und ob die Aufgabe gelöst ist.",
			props:    static(map[string]any{"bericht": map[string]any{"type": "string", "maxLength": 1000}}),
			required: []string{"bericht"},
			run: func(_ context.Context, c *call) any {
				if c.env.Finish != nil {
					c.env.Finish(clampRunes(c.str("bericht"), 1000))
				}
				return map[string]any{"ok": true}
			},
		},
	}
}
