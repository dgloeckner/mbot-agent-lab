package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// The by-hand set is exactly this list (docs/tools.md, column "by hand").
var wantManual = []string{"fahren", "drehen", "kurve_fahren", "fahren_bis", "drehen_bis_frei", "umschauen", "linie_folgen_bis",
	"rueckweg", "sensoren_lesen", "warten_auf", "licht", "text_anzeigen", "ton_abspielen", "blinken"}

func TestManualSet(t *testing.T) {
	r, _, _ := setup(t, map[string]string{"mbot-1": "Scout"})
	if got := strings.Join(r.ManualNames(), ","); got != strings.Join(wantManual, ",") {
		t.Errorf("by-hand tools = %s\nwant %s", got, strings.Join(wantManual, ","))
	}
	for _, name := range r.Names() {
		if len(r.Ends(name)) == 0 {
			t.Errorf("%s has no normal end", name)
		}
	}
	if r.Manual("fly") || r.NormalEnd("fly", json.RawMessage(`{"ok":true}`)) {
		t.Error("an unknown tool is neither by hand nor ends normally")
	}
}

func TestCallManualRefusesAgentOnlyTools(t *testing.T) {
	r, _, _ := setup(t, map[string]string{"mbot-1": "Scout"})
	finished := false
	env := &Env{TeamID: "rot", TaskID: "a1", Finish: func(string) { finished = true }, Say: func(string, string) []string { return []string{"x"} }}
	args := map[string]string{"nachricht_an_agenten": `{"an":"alle","text":"Hallo"}`, "beenden": `{"bericht":"fertig"}`, "merken": `{"text":"x"}`,
		"vergessen": `{"notiz_nr":1}`, "team_nachricht": `{"text":"x"}`, "roboter_liste": `{}`, "anhalten": `{}`}
	for _, name := range r.Names() {
		if r.Manual(name) {
			continue
		}
		got := schemaOf(t, r.CallManual(context.Background(), env, name, args[name]))
		if got["ok"] != false || !strings.Contains(got["error"].(string), "nur euer Agent") {
			t.Errorf("CallManual(%s) = %v", name, got)
		}
	}
	if finished {
		t.Error("finish by hand ended a run")
	}
	got := schemaOf(t, r.CallManual(context.Background(), env, "fahren", `{"cm":20}`))
	if got["ok"] != true || got["reason"] != "done" {
		t.Errorf("CallManual(drive) = %v", got)
	}
}

func TestNormalEnd(t *testing.T) {
	r, _, _ := setup(t, nil)
	cases := []struct {
		tool, result string
		want         bool
	}{
		{"fahren", `{"ok":true,"reason":"done","driven_cm":20}`, true},
		{"fahren", `{"ok":true,"reason":"obstacle","driven_cm":8}`, false},
		{"fahren", `{"ok":false,"reason":"blocked","driven_cm":8}`, false},
		{"fahren_bis", `{"ok":false,"reason":"blocked"}`, false},
		{"drehen", `{"ok":true,"reason":"done"}`, true},
		{"drehen", `{"ok":false,"reason":"tilted"}`, false},
		{"kurve_fahren", `{"ok":true,"reason":"color"}`, true},
		{"kurve_fahren", `{"ok":true,"reason":"obstacle"}`, false},
		{"fahren_bis", `{"ok":true,"reason":"wall"}`, true},
		{"fahren_bis", `{"ok":true,"reason":"obstacle"}`, true},
		{"fahren_bis", `{"ok":false,"reason":"stopped"}`, false},
		{"drehen_bis_frei", `{"ok":true,"reason":"max_deg"}`, true},
		{"drehen_bis_frei", `{"ok":false,"reason":"timeout"}`, false},
		{"linie_folgen_bis", `{"ok":true,"reason":"crossing"}`, true},
		{"linie_folgen_bis", `{"ok":true,"reason":"line_lost"}`, false},
		{"rueckweg", `{"ok":true,"reason":"empty"}`, true},
		{"rueckweg", `{"ok":true,"reason":"obstacle"}`, false},
		{"umschauen", `{"ok":true,"reason":"done"}`, true},
		{"umschauen", `{"ok":false,"reason":"offline","error":"Scout ist nicht verbunden."}`, false},
		{"warten_auf", `{"ok":true,"event":"button_a","robot":"Scout"}`, true},
		{"warten_auf", `{"ok":false,"reason":"timeout"}`, true},
		{"warten_auf", `{"ok":false,"reason":"stopped"}`, false},
		{"sensoren_lesen", `{"ok":true,"distance_cm":40}`, true},
		{"sensoren_lesen", `{"ok":false,"error":"Eurem Team ist gerade kein Roboter zugeteilt."}`, false},
		{"licht", `{"ok":true,"reason":"done"}`, true},
		{"fahren", `kein json`, false},
	}
	for _, c := range cases {
		if got := r.NormalEnd(c.tool, json.RawMessage(c.result)); got != c.want {
			t.Errorf("NormalEnd(%s, %s) = %v, want %v", c.tool, c.result, got, c.want)
		}
	}
}

func TestCatalogFor(t *testing.T) {
	r, _, _ := setup(t, map[string]string{"mbot-1": "Scout", "mbot-2": "Träger"})
	byName := map[string]Info{}
	for _, info := range r.CatalogFor(&Env{TeamID: "rot"}) {
		byName[info.Name] = info
	}
	if len(byName) != len(Catalog) {
		t.Fatalf("catalog has %d entries, want %d", len(byName), len(Catalog))
	}
	for _, name := range wantManual {
		info := byName[name]
		if !info.Manual || len(info.Schema) == 0 {
			t.Errorf("%s: manual=%v schema=%s", name, info.Manual, info.Schema)
		}
	}
	for _, name := range []string{"nachricht_an_agenten", "beenden", "anhalten", "merken"} {
		if info := byName[name]; info.Manual || info.Schema != nil {
			t.Errorf("%s must not be by hand: %+v", name, info)
		}
	}
	// The schema is the one the model sees, with the robot enum.
	drive := schemaOf(t, byName["fahren"].Schema)
	if enum := drive["properties"].(map[string]any)["robot"].(map[string]any)["enum"].([]any); len(enum) != 2 {
		t.Errorf("robot enum = %v", enum)
	}
	if def := find(r, &Env{TeamID: "rot"}, "fahren"); jsonNum(def) != jsonNum(drive) {
		t.Errorf("schema differs from the model's:\n%v\n%v", def, drive)
	}
}

func TestCallChecksArgumentsAgainstTheSchema(t *testing.T) {
	r, _, _ := setup(t, map[string]string{"mbot-1": "Scout"})
	env := &Env{TeamID: "rot"}
	for _, c := range []struct{ tool, args, want string }{
		{"fahren", `{"cm":"weit"}`, `"cm" muss eine Zahl sein`},
		{"fahren", `{"cm":400}`, `zwischen -300 und 300`},
		{"fahren_bis", `{"hoechstens_cm":50,"stopp_farbe":"lila"}`, `eines davon sein: white`},
		{"linie_folgen_bis", `{"hoechstens_cm":50,"an_kreuzung_halten":"ja"}`, `true oder false`},
		{"vergessen", `{"notiz_nr":1.5}`, `ganze Zahl`},
	} {
		got := schemaOf(t, r.Call(context.Background(), env, c.tool, c.args))
		if got["ok"] != false || !strings.Contains(got["error"].(string), c.want) {
			t.Errorf("%s %s = %v, want %q", c.tool, c.args, got, c.want)
		}
	}
	// Long texts are clamped for the agent, not refused; unknown keys are ignored.
	if got := schemaOf(t, r.Call(context.Background(), env, "text_anzeigen", `{"text":"`+strings.Repeat("x", 70)+`","farbe":"rot"}`)); got["ok"] != true {
		t.Errorf("text_anzeigen with a long text = %v", got)
	}
}
