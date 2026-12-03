package tools

import "encoding/json"

// Info describes a tool for people: the team page lists it and offers it as
// autocompletion in the prompt editor. Summaries are German (student-facing).
// The model-facing descriptions and JSON schemas live in registry.go.
type Info struct {
	Name    string `json:"name"`
	Group   string `json:"group"`
	Params  string `json:"params"`
	Summary string `json:"summary"`

	// Manual: a person can run it in the console; Schema are its arguments,
	// the same JSON schema the model sees. Set per team by CatalogFor.
	Manual bool            `json:"manual"`
	Schema json.RawMessage `json:"schema,omitempty"`
}

// Catalog mirrors docs/tools.md.
var Catalog = []Info{
	{Name: "fahren", Group: "Bewegen", Params: "cm, tempo?", Summary: "Fährt eine Strecke geradeaus, negativ heißt rückwärts."},
	{Name: "drehen", Group: "Bewegen", Params: "grad", Summary: "Dreht auf der Stelle, positiv ist rechts."},
	{Name: "kurve_fahren", Group: "Bewegen", Params: "radius_cm, grad, stopp_farbe?, tempo?", Summary: "Fährt eine Kurve oder einen Kreis, positiv ist rechts, auf Wunsch bis zu einer Farbe."},
	{Name: "fahren_bis", Group: "Bewegen", Params: "hoechstens_cm, stopp_wand_cm?, stopp_farbe?, tempo?", Summary: "Fährt, bis eine Wand nah ist, eine Farbe kommt oder die Strecke erreicht ist."},
	{Name: "drehen_bis_frei", Group: "Bewegen", Params: "richtung, min_frei_cm?, max_grad?", Summary: "Dreht sich, bis vorne genug Platz ist."},
	{Name: "linie_folgen_bis", Group: "Bewegen", Params: "hoechstens_cm, stopp_farbe?, an_kreuzung_halten?, tempo?", Summary: "Folgt einer Linie bis zu einer Farbe, einer Kreuzung oder ihrem Ende."},
	{Name: "rueckweg", Group: "Bewegen", Params: "", Summary: "Fährt den bisherigen Weg zurück zum Anfang."},
	{Name: "anhalten", Group: "Bewegen", Params: "", Summary: "Hält sofort an."},
	{Name: "sensoren_lesen", Group: "Wahrnehmen", Params: "", Summary: "Liest Abstand, Bodenfarbe, Linie, Richtung und Akku."},
	{Name: "umschauen", Group: "Wahrnehmen", Params: "von_grad?, bis_grad?, schritt_grad?, ausrichten?", Summary: "Dreht sich und misst rundum, dann schaut er in die freieste Richtung."},
	{Name: "warten_auf", Group: "Wahrnehmen", Params: "ereignis, hoechstens_s", Summary: "Wartet auf ein Ereignis, etwa einen Knopfdruck."},
	{Name: "roboter_liste", Group: "Wahrnehmen", Params: "", Summary: "Zeigt eure Roboter mit Status und Akku."},
	{Name: "licht", Group: "Ausdrücken", Params: "farbe", Summary: "Schaltet die Lichter in einer Farbe."},
	{Name: "text_anzeigen", Group: "Ausdrücken", Params: "text", Summary: "Zeigt bis zu 60 Zeichen auf dem Display."},
	{Name: "ton_abspielen", Group: "Ausdrücken", Params: "ton", Summary: "Spielt einen Ton."},
	{Name: "blinken", Group: "Ausdrücken", Params: "", Summary: "Blinkt und piept, damit ihr euren Roboter findet."},
	{Name: "nachricht_an_agenten", Group: "Reden", Params: "an, text", Summary: "Schickt dem Agenten eines anderen Teams oder allen anderen eine Nachricht."},
	{Name: "team_nachricht", Group: "Reden", Params: "text", Summary: "Schreibt euch eine Nachricht."},
	{Name: "merken", Group: "Merken", Params: "text", Summary: "Legt eine Notiz an, die auch im nächsten Lauf bleibt."},
	{Name: "vergessen", Group: "Merken", Params: "notiz_nr", Summary: "Löscht eine Notiz."},
	{Name: "beenden", Group: "Abschluss", Params: "bericht", Summary: "Beendet den Lauf mit einem Bericht."},
}
