# Tool catalog

Agents get a few powerful tools with built-in stop conditions instead of a one-to-one mapping of
the vendor API. The model decides at the corners; the robot drives on its own in between.

Implementation: `server/internal/tools` (registry with name, German description for the model,
JSON schema and handler). The agent calls them directly; the optional MCP endpoint will expose the
same registry to external clients.

Goal-oriented tools keep real-time decisions on the robot: the agent states the goal ("turn until
the way is clear", "follow the line to blue"), the robot closes the loop with filtered sensors in
its 40 Hz main loop and reports a structured result. The ultrasonic sensor only looks forward, so
the goals are about driving, turning and scanning, not about following walls on the side.

## Names and parameters

Tool names and parameter names are German, ASCII only (no umlauts), so that every model provider
accepts them. Parameters are plain words: `cm` and `grad` are distances and angles, `hoechstens_cm`
is an upper limit, `stopp_wand_cm` the distance to a wall at which to stop, `stopp_farbe` the floor
color at which to stop. Optional parameters end with `?`.

Speed is a word, `tempo`: `langsam` (20 RPM, more exact), `normal` (40 RPM) or `schnell` (70 RPM,
arrives sooner). Without `tempo` a tool uses its own default. The robot protocol keeps its own
`speed` in RPM; the server translates.

The robot protocol keeps its English command and event names (`drive`, `drive_until`, `stop`,
`obstacle_near`, …), and result fields keep the names the robot reports (`driven_cm`, `reason`,
`floor`, `stop_color_reached`, …). See `protocol.md`.

## The tools

| Group | Tool | Parameters | Result | By hand | Normal ends |
| --- | --- | --- | --- | --- | --- |
| Move | `fahren` | `cm` (-300 to 300), `tempo?` | `driven_cm`, `reason` (`done`, `obstacle`, `blocked`, `tilted`), `floor`, `min_distance_cm` | yes | `done` |
| Move | `drehen` | `grad` (-720 to 720), positive is right | `turned_deg`, `reason` (`done`, `blocked`, `tilted`), `distance_cm`, `floor` | yes | `done` |
| Move | `kurve_fahren` | `radius_cm` (10 to 200, to the center), `grad` (-720 to 720, positive is right), `stopp_farbe?`, `tempo?` | `turned_deg`, `driven_cm`, `reason` (`done`, `color`, `obstacle`, `blocked`, `stopped`, `tilted`, `timeout`), `distance_cm`, `color`, `floor`, `min_distance_cm`, `stop_color_reached?` | yes | `done`, `color` |
| Move | `fahren_bis` | `hoechstens_cm` (1 to 300), `stopp_wand_cm?` (3 to 100), `stopp_farbe?`, `tempo?` | `driven_cm`, `reason` (`wall`, `color`, `obstacle`, `max_cm`, `blocked`), `distance_cm`, `color`, `floor`, `min_distance_cm`, `stop_color_reached?` | yes | `wall`, `color`, `obstacle`, `max_cm` |
| Move | `drehen_bis_frei` | `richtung` (`links`, `rechts`), `min_frei_cm?` (10 to 200, default 40), `min_grad?` (0 to 180, default 20), `max_grad?` (10 to 720, default 360) | `turned_deg`, `reason` (`clear`, `max_deg`), `distance_cm`, `floor` | yes | `clear`, `max_deg` |
| Move | `linie_folgen_bis` | `hoechstens_cm` (1 to 300), `stopp_farbe?`, `an_kreuzung_halten?` (default true), `tempo?` | `driven_cm`, `reason` (`color`, `crossing`, `line_lost`, `max_cm`, `obstacle`, `blocked`), `color`, `floor`, `stop_color_reached?` | yes | `color`, `crossing`, `max_cm` |
| Move | `rueckweg` | none | `segments`, `driven_cm`, `reason` (`done`, `empty`, `obstacle`, `blocked`, `stopped`, `timeout`), `distance_cm` | yes | `done`, `empty` |
| Move | `anhalten` | `robot?` (`alle` for all robots) | `ok` (with `robots` for `alle`) | no | `done` |
| Sense | `sensoren_lesen` | none | `distance_cm`, `floor` (pattern under the four probes), `color`, `line`, `yaw`, `battery`, `tilted`, `skill` | yes | `done` |
| Sense | `umschauen` | `von_grad?` (-180 to 180, default -90), `bis_grad?` (-180 to 180, default 90), `schritt_grad?` (10 to 45, default 15), `ausrichten?` (`freieste`, `start`) | `profile` `[[deg, cm], …]`, `best_deg`, `best_cm`, `turned_deg` | yes | `done` |
| Sense | `warten_auf` | `ereignis` (see below), `hoechstens_s` (1 to 60) | `event`, `robot`, `data` or `reason: "timeout"` | yes | the event arrived, `timeout` |
| Sense | `roboter_liste` | none | name, connection, battery, state per robot | no | `done` |
| Express | `licht` | `farbe` | `ok` | yes | `done` |
| Express | `text_anzeigen` | `text`, at most 60 characters | `ok` | yes | `done` |
| Express | `ton_abspielen` | `ton` (`hello`, `yeah`, `wow`, `laugh`, `sad`, `surprised`, `beeps`) | `ok` | yes | `done` |
| Express | `blinken` | none | `ok` | yes | `done` |
| Talk | `nachricht_an_agenten` | `an` (another team's agent name or `alle`), `text` up to 60 characters | `delivered` | no | `done` |
| Talk | `team_nachricht` | `text` up to 300 characters | `ok` | no | `done` |
| Remember | `merken` | `text` up to 200 characters | `note_id` | no | `done` |
| Remember | `vergessen` | `notiz_nr` (the number in square brackets) | `ok` | no | `done` |
| Finish | `beenden` | `bericht` up to 1000 characters | ends the run | no | `done` |

`warten_auf` events (`ereignis`): `obstacle_near` (an obstacle closer than 15 cm ahead),
`obstacle_clear` (the way ahead is free again beyond 20 cm), `color_changed` (new floor color, with
`color` and `previous`), `tilted` (tipped over or lifted), `button_a`, `button_b`, `clap`,
`battery_low`. Only events after the call count.

Colors (`farbe`, `stopp_farbe`) are the robot's color names: `white`, `black`, `red`, `yellow`,
`green`, `blue`, `purple`, `cyan`, `orange`, `off` for lights. For stopping, `stopp_farbe` also takes
`not_white` and `change` (see below).

## Rules

- **By hand and normal ends:** the registry flags which tools a person (the console) or a team
  tool may run without an agent ("by hand"), and which stop reasons count as a normal end. A
  result without a reason ends normally when it is ok; every other reason is unexpected (for
  example `fahren` with `obstacle`, `linie_folgen_bis` with `line_lost`, any motion with `blocked`,
  any tool with `offline`).
  `nachricht_an_agenten`, `beenden`, `merken` and `vergessen` need the agent runtime;
  `team_nachricht`, `roboter_liste` and `anhalten` are pointless by hand (the team sits there, the
  robots are on the page, stop is a button). **A new tool is agent-only until it is flagged.**
  Console, blocks and interpreter read both from the registry and keep no tool list of their own.
  `Registry.CallManual` refuses an agent-only tool with `ok: false` and a German message. The team
  page gets, per tool, whether it is by hand and its JSON schema (`GET api/session`, `tools[]`), the
  same schema the model sees. A team runs a by-hand tool with `POST /t/{token}/tools/{name}` while
  no run is active (`architecture.md`, "By hand").
- **Arguments are checked** against the tool's schema before a call: type, enum and range of
  every argument given; unknown keys are ignored, long texts are clamped. A mistake comes back as
  `ok: false` with a German message naming the argument.
- **Structured results with a reason:** every motion tool returns `reason`. The agent's ability
  to decide depends on it.
- **Floor trace:** every motion tool except `umschauen` and `rueckweg` returns `floor`,
  what the four floor probes saw on the way (format in `protocol.md`). Tools report colors as
  letters and never interpret them; what a stripe means lives in the team's prompt and notes. No
  tool, skill or protocol field is named after a grid, junction or coordinate (`field.md`).
- **Robot parameter only when needed:** if the team has exactly one robot, tools have no `robot`
  parameter. With several robots (the control room can give a team any number), `robot` is an
  enum of the team's robot names, and `anhalten` additionally accepts `"alle"`.
- **Names instead of device IDs:** the agent knows the names the team gave its robots (`Scout`,
  `Träger`; by default the sticker color, e.g. `rot`), never `mbot-2`. Devices can be swapped
  without changing prompts as long as the new robot gets the same name. `all` and `alle` are
  reserved and cannot be robot names.
- **Obstacles:** every forward motion stops by itself before an obstacle the ultrasonic sensor
  sees (reason `obstacle`) and comes to stand about 8 cm before it, at any speed: a faster robot
  brakes earlier. `fahren_bis` with `stopp_wand_cm` comes to stand at about that distance (reason
  `wall`); below 8 cm `obstacle` comes first. `distance_cm` in a result is measured after the
  robot has stopped. The sensor looks forward only: `fahren` backwards is blind, and the
  tool description tells the agent so. Details and limits in `protocol.md`, "Rules".
- **`distance_cm` 0** means too near to measure, or a sensor that sees nothing usable: the sensor
  is blind to what is nearer than about 5 cm, and the robot does not take a wall it drove up to
  for free space. Forward motions do not start then (reason `obstacle`); turning or backing up
  makes the robot believe the sensor again.
- **Blocked:** an obstacle the sensor does not see (too low, nearer than 5 cm, behind or beside
  the robot) the robot only feels: the motors need clearly more power than their speed asks for,
  or the nose lifts while it drives forward. The motion then ends within a second with
  `ok: false` and reason `blocked`, for every motion tool, also `drehen` and `fahren` backwards. The
  result says what told the robot in `blocked_by`: `motor_power` (it pushes against something
  that does not give way, the wheels slip) or `nose_up` (it climbs onto something). The
  description of `fahren` tells the agent what both mean, that `driven_cm` is too large then, and
  what to do (back off the way it came, turn away, take another way); it also explains `tilted`.
  The other motion tools refer to it. It is never a normal end: a team tool goes on only if an
  `if` block on the reason handles it. The team page words the cause with the reason ("steckt fest
  (Motoren brauchen zu viel Kraft)"). Details in `protocol.md`, "Rules".
- **`stopp_farbe` has three kinds of values**, explained to the model at the parameter itself:
  a color name; `not_white` (anything but white: the next colored or black stripe, also from a
  colored start field across white); `change` (the first change of the floor color from wherever
  the robot starts, the value for "drive until the color changes"). How the robot decides is in
  `protocol.md`, "Rules". The server also accepts `any` as the former name of `not_white`, from
  the model, by hand and in stored team tools, and sends `not_white` to the robot; the block
  editor shows such a block as "nicht weiß".
- **A missed stop color is said out loud:** when `stopp_farbe` was given and the motion ended
  for another reason (`max_cm`, `wall`, `obstacle`, `blocked`, …), the tool result carries
  `stop_color_reached: false`, added by the server. The descriptions tell the agent that the
  goal is not reached then, and the team page shows "Stoppfarbe nicht erreicht". A result with
  an `error` (robot offline, bad argument) does not carry it.
- **`rueckweg` turns around:** it drives the way back forward, also a stretch the team drove
  backwards, so the obstacle reflex stays on, and ends at the start facing the way it came. The
  way counts from the start of the run: the server clears the trip log of the team's robots when a
  run starts. After an abort the rest stays in the trip log and the next call continues (details
  in `protocol.md`, "Trip log"). Straight stretches come back exactly; a curve counts as its chord,
  and a followed line counts as one straight stretch.
- **`kurve_fahren` curves:** it drives forward on a circle of `radius_cm` (10 to 200 cm, to the
  center) until the heading has changed by `grad`, measured like `drehen`; 360 is a full circle.
  The sign follows `drehen`: positive curves right. The obstacle reflex looks along the tangent.
  `stopp_farbe` ends it early, like `fahren_bis`. `floor` counts cm along the way, so stripe widths
  read the same as when driving straight.
- **`nachricht_an_agenten` is a message:** it shows the text on the robot's display (like
  `text_anzeigen`) and puts the message into the recipient's inbox. It is not speech and has no
  emotion or gesture. `an` is an agent name or `"alle"`. It reaches only the running agents of other
  teams, never the own team (for that: `team_nachricht`). When nobody got it, the result is
  `ok: false` with an empty `delivered` and an error that says why and names `text_anzeigen` (the
  robot's display) and `team_nachricht` (the own team) as what to use instead; the description says
  the same, because a model easily takes it for speech.
- **`beenden` delivers the report** that the team later compares with the log.
- **Several robots at once:** the tool calls of one model answer that act on different robots
  run at the same time, so the agent moves several robots by calling a motion tool for each in
  one answer. Calls for the same robot keep their order, and so do calls that act on every robot
  (`anhalten` with `"alle"`). Calls without a robot (`warten_auf`, `nachricht_an_agenten`,
  `team_nachricht`, `roboter_liste`, `merken`, `vergessen`, `beenden`) wait for all earlier calls of
  the answer and hold up the later ones. Each call shows up in the team's log when it ends; the
  model gets all results together, in its call order, once the whole answer is done. The platform
  rules tell a team with several robots so. A stop by the team, the time limit or deleting the team
  cancels every running call and stops all robots of the team.
- **Later:** motion tools that return at once and report the end as an event, so the agent can
  react to one robot while another still moves.
- **Deliberately no tool for:** Wi-Fi, vendor cloud services, reboot, setting the name, raw motor
  power, melodies and gestures.

## Team tools as agent tools

A deploy freezes the prompt and every team tool of the (team, task) as one version
(`programs.md`, "Versions"). The agent gets each team tool of the newest version that is valid
and has a description as a tool of its own:

- **Name and description** are the team's. The server appends one fixed sentence: "Dies ist ein
  Werkzeug, das das Team selbst gebaut hat. Es läuft ohne Rückfragen durch und meldet am Ende,
  ob es fertig wurde oder wo es abbrach." No parameters, except `robot` (required enum) when the
  team has several robots.
- **Call:** the team tool runs inside the agent's tool call; the agent waits, messages collect in
  its inbox meanwhile. Its steps count against the run's time limit, not as model steps or model
  calls. A tool changed after the deploy applies from the next deploy.
- **Result for the agent:** `{ok, end, steps, runtime_s, at, last, robot}`, plus `value` from
  `gib zurück` and `error` (a German sentence) when it did not end `done`. `last` is the last
  built-in tool's result only; earlier steps, and their floor traces, stay out of the agent's
  context.
- **Protocol:** the team sees every step in the log (source agent, `data.program`); the steps are
  stored as tool calls of the run that name the team tool (`tool_calls.program`), before the
  call's own row.
- **Conversation mode** lists the team tools as text, like the other tools.
- **Deploy warning:** if the prompt names something in code style (`` `name` ``) that is neither a
  team tool of the version, nor a built-in tool, nor one of the team's robots, the deploy answers
  a warning and still deploys.

## Tool set of a task

A task says which tools the agent gets (`agent_tools`, set on the draft, fixed when published):

- `all` (default): every built-in tool and the team tools of the deployed version.
- `team_tools`: the team's deployed own tools plus `sensoren_lesen`, `nachricht_an_agenten`,
  `beenden`, `team_nachricht`, `merken` and `vergessen`. These six move no robot, so the comparison
  of how teams cut their tools still measures the team tools: everything that moves a robot is the
  team's.

A call of a tool that is not on the list answers like any unknown tool ("Das Werkzeug … gibt es
nicht. Verfügbar: …"), so the agent can correct itself; the server logs `tool not offered`.
Conversation mode lists the same tools. The console and "Ausführen" stay available outside runs;
in the challenge the lab lead counts them as interventions.

## Block texts

Every by-hand tool has one line in `server/internal/tools/blocks.go`: the German sentence of its
block in the team tool editor, with its fields in order, their defaults and units. Ranges and
options come from the tool's schema. A line break (`\n`, shown as ↵ below) starts a new row in the
block, so long blocks fit a laptop-sized canvas; step descriptions join the rows with a space. The
names in the block JSON are the tool's own argument names. A new by-hand tool needs one line there
and then appears in the editor (`programs.md`, "Blocks"); a test fails for a by-hand tool without
one.

| Tool | Group | Block text | Fields (default) |
| --- | --- | --- | --- |
| `fahren` | Fahren | fahre %1 cm | `cm` (20) |
| `drehen` | Fahren | drehe %1 Grad nach %2 | `grad` (90), rechts/links sets the sign |
| `kurve_fahren` | Fahren | fahre eine Kurve nach %1 ↵ mit Radius %2 cm, %3 Grad weit | rechts/links sets the sign of `grad`, `radius_cm` (30), `grad` (90) |
| `fahren_bis` | Fahren | fahre geradeaus, höchstens %1 cm, ↵ bis eine Wand näher als %2 cm ist ↵ oder der Boden %3 ist | `hoechstens_cm` (100), `stopp_wand_cm` (15), `stopp_farbe` (egal; besides the colors "nicht weiß" for `not_white` and "anders als am Start" for `change`) |
| `drehen_bis_frei` | Fahren | drehe nach %1, bis vorne %2 cm frei sind | `richtung` (rechts), `min_frei_cm` (40) |
| `linie_folgen_bis` | Fahren | folge der Linie bis %1, ↵ höchstens %2 cm | `stopp_farbe` (zur Kreuzung), `hoechstens_cm` (100) |
| `rueckweg` | Fahren | fahre den Weg zurück zum Anfang | — |
| `umschauen` | Sensoren | schau dich um von %1 bis %2 Grad ↵ und schau dann %3 | `von_grad` (-90), `bis_grad` (90), `ausrichten` (in die freieste Richtung) |
| `sensoren_lesen` | Sensoren | lies die Sensoren | — |
| `warten_auf` | Sensoren | warte auf %1, höchstens %2 Sekunden | `ereignis` (Knopf A), `hoechstens_s` (10) |
| `licht` | Licht und Anzeige | Licht %1 | `farbe` (grün) |
| `text_anzeigen` | Licht und Anzeige | zeige %1 | `text` (Hallo) |
| `ton_abspielen` | Licht und Anzeige | spiele den Ton %1 | `ton` (hello) |
| `blinken` | Licht und Anzeige | blinke und piepe | — |

## Mapping to the protocol

Motion and expression tools become a `cmd` with the robot's name (`drive`, `turn`, `drive_arc`,
`drive_until`, `turn_until_clear`, `scan`, `follow_line_until`, `retrace_path`, `stop`, `set_leds`,
`show_text`, `play_sound`, `identify`; see `protocol.md`). The server translates the arguments:
`grad` becomes `deg` for `drehen` and `kurve_fahren`, `tempo` becomes `speed` in RPM,
`richtung` becomes `direction` (`left`/`right`), `ausrichten` becomes `face` (`best`/`start`),
and the `hoechstens_cm`, `stopp_wand_cm` and `stopp_farbe` of `fahren_bis` become `max_cm`,
`stop_below_cm` and `stop_on_color`. The server answers `sensoren_lesen` and `roboter_liste` from
the last received `state` without asking the robot. `warten_auf`, `nachricht_an_agenten`,
`team_nachricht`, `merken`, `vergessen` and `beenden` run only in the server.
