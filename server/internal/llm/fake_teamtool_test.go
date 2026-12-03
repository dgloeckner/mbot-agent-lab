package llm_test

import (
	"context"
	"testing"

	"github.com/dgloeckner/mbot-agent-lab/server/internal/agent"
	"github.com/dgloeckner/mbot-agent-lab/server/internal/llm"
)

// The scripted model recognizes team tools by the sentence the agent runtime
// appends, calls the first one at the start of a run and finishes after it.
func TestFakeUsesATeamTool(t *testing.T) {
	tools := []llm.Tool{
		{Name: "sensoren_lesen", Parameters: []byte(`{}`)},
		{Name: "fahren_bis", Parameters: []byte(`{}`)},
		{Name: "beenden", Parameters: []byte(`{}`)},
		{Name: "labyrinth", Description: "Fährt durchs Labyrinth. " + agent.TeamToolNote, Parameters: []byte(`{}`)},
	}
	f := llm.Fake{Delay: 1}
	start := []llm.Message{{Role: llm.RoleSystem, Content: "x"}, {Role: llm.RoleUser, Content: `{"von":"System","art":"start"}`}}
	resp, err := f.Chat(context.Background(), llm.Request{Messages: start, Tools: tools})
	if err != nil || len(resp.Message.ToolCalls) != 1 || resp.Message.ToolCalls[0].Function.Name != "labyrinth" {
		t.Fatalf("first answer = %+v, %v", resp.Message, err)
	}
	after := append(start, resp.Message, llm.Message{Role: llm.RoleTool, Name: "labyrinth", ToolCallID: resp.Message.ToolCalls[0].ID,
		Content: `{"ok":true,"end":"done","steps":5,"value":"blue"}`})
	resp, _ = f.Chat(context.Background(), llm.Request{Messages: after, Tools: tools})
	if len(resp.Message.ToolCalls) != 1 || resp.Message.ToolCalls[0].Function.Name != "beenden" {
		t.Errorf("second answer = %+v", resp.Message)
	}
}

// With only the team's tools offered, it tries fahren_bis once anyway, then
// takes the team tool.
func TestFakeTriesAnUnofferedToolOnce(t *testing.T) {
	tools := []llm.Tool{
		{Name: "sensoren_lesen", Parameters: []byte(`{}`)},
		{Name: "beenden", Parameters: []byte(`{}`)},
		{Name: "labyrinth", Description: "Fährt durchs Labyrinth. " + agent.TeamToolNote, Parameters: []byte(`{}`)},
	}
	f := llm.Fake{Delay: 1}
	msgs := []llm.Message{{Role: llm.RoleSystem, Content: "x"}, {Role: llm.RoleUser, Content: `{"von":"System","art":"start"}`}}
	resp, _ := f.Chat(context.Background(), llm.Request{Messages: msgs, Tools: tools})
	if len(resp.Message.ToolCalls) != 1 || resp.Message.ToolCalls[0].Function.Name != "fahren_bis" {
		t.Fatalf("first answer = %+v", resp.Message)
	}
	msgs = append(msgs, resp.Message, llm.Message{Role: llm.RoleTool, Name: "fahren_bis", ToolCallID: resp.Message.ToolCalls[0].ID,
		Content: `{"ok":false,"error":"Das Werkzeug \"fahren_bis\" gibt es nicht."}`})
	resp, _ = f.Chat(context.Background(), llm.Request{Messages: msgs, Tools: tools})
	if len(resp.Message.ToolCalls) != 1 || resp.Message.ToolCalls[0].Function.Name != "labyrinth" {
		t.Errorf("second answer = %+v", resp.Message)
	}
}

// With the small cut the scripted model follows the right-hand wall. When the
// history is cut off at a robot event in the middle of the walk, it must not
// start over with a turn to the right: after a turn that found a wall, a
// second one would face it backwards. It looks first and goes on from there.
func TestFakeKeepsItsPlaceWhenTheHistoryIsCutAtARobotEvent(t *testing.T) {
	tools := []llm.Tool{
		{Name: "sensoren_lesen", Parameters: []byte(`{}`)},
		{Name: "beenden", Parameters: []byte(`{}`)},
	}
	for _, name := range []string{"ein_feld", "rechts", "links"} {
		tools = append(tools, llm.Tool{Name: name, Description: "x " + agent.TeamToolNote, Parameters: []byte(`{}`)})
	}
	f := llm.Fake{Delay: 1}
	call := func(msgs []llm.Message) string {
		t.Helper()
		resp, err := f.Chat(context.Background(), llm.Request{Messages: msgs, Tools: tools})
		if err != nil || len(resp.Message.ToolCalls) != 1 {
			t.Fatalf("answer = %+v, %v", resp.Message, err)
		}
		return resp.Message.ToolCalls[0].Function.Name
	}
	sys := llm.Message{Role: llm.RoleSystem, Content: "x"}

	// The start of a run: look to the right.
	if got := call([]llm.Message{sys, {Role: llm.RoleUser, Content: `{"von":"System","art":"start"}`}}); got != "rechts" {
		t.Errorf("start = %s, want rechts", got)
	}
	// Cut off at an event: look ahead, then decide as after any turn.
	cut := []llm.Message{sys, {Role: llm.RoleUser, Content: "(Ältere Nachrichten dieses Laufs sind ausgelassen.)\n\nPosteingang (älteste zuerst):\n" +
		`{"von":"Roboter rot","vor_s":0,"art":"obstacle_near","daten":{"distance_cm":14}}`}}
	if got := call(cut); got != "sensoren_lesen" {
		t.Fatalf("after the cut = %s, want sensoren_lesen", got)
	}
	wall := append(cut, llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "a", Type: "function", Function: llm.FunctionCall{Name: "sensoren_lesen", Arguments: "{}"}}}},
		llm.Message{Role: llm.RoleTool, Name: "sensoren_lesen", ToolCallID: "a", Content: `{"distance_cm":15}`})
	if got := call(wall); got != "links" {
		t.Errorf("wall ahead = %s, want links", got)
	}
	// A message from the team is a new instruction, as before.
	team := []llm.Message{sys, {Role: llm.RoleUser, Content: `{"von":"Team","text":"weiter"}` + "\n" + `{"von":"Roboter rot","art":"obstacle_near"}`}}
	if got := call(team); got != "rechts" {
		t.Errorf("team message = %s, want rechts", got)
	}
}
