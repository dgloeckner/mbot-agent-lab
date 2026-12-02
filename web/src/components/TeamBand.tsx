import { agent, busy, chooseModel, conn, copyTeamLink, lastLive, deployed, identifyRobot, prefs, readOnly, renameRobot, renameTeam, robots, session, startRun, stopAll, task, totals, updatePrefs } from '../state'
import { COLOR_HEX, colorName, formatPrices, formatUsage, skillName } from '../format'
import type { Robot } from '../types'
import { AutoIcon, LinkIcon, MoonIcon, PlayIcon, StopIcon, SunIcon } from './icons'
import { InlineEdit } from './InlineEdit'
import { useEffect, useRef, useState } from 'preact/hooks'
import { api } from '../api'
import type { Theme } from '../storage'
import { useDismiss } from './useDismiss'

const AGENT_LABEL = { waiting: 'wartet', thinking: 'denkt nach', acting: 'handelt' } as const

const NEXT_THEME: Record<Theme, Theme> = { system: 'light', light: 'dark', dark: 'system' }
const THEME_LABEL: Record<Theme, string> = { system: 'wie System', light: 'hell', dark: 'dunkel' }

/** Seconds since the last live event, ticking while the connection is lost. */
function useStaleSeconds(): number | null {
  const lost = conn.value === 'reconnecting'
  const [now, setNow] = useState(Date.now())
  useEffect(() => {
    if (!lost) return
    setNow(Date.now())
    const t = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(t)
  }, [lost])
  return lost ? Math.max(0, Math.round((now - lastLive.value) / 1000)) : null
}

function RobotCard({ r, stale }: { r: Robot; stale: number | null }) {
  const s = r.state
  const status =
    stale !== null ? `Stand vor ${stale} s` : !r.online ? 'offline' : !r.accepted ? 'falsche Version' : s.tilted ? 'umgekippt' : 'online'
  const near = r.online && s.distance_cm < 15
  const gauge = r.online ? Math.max(0, Math.min(1, s.distance_cm / 100)) : 0
  const hex = COLOR_HEX[r.color]
  return (
    <div
      class="robot"
      data-status={stale !== null ? 'stale' : r.online && r.accepted ? (s.tilted ? 'warn' : 'ok') : 'off'}
      title={stale !== null ? 'Keine Verbindung zum Server: Diese Werte sind alt.' : undefined}
    >
      <div class="robot-name">
        {hex && <span class="robot-color" style={{ background: hex }} title={`Farbe des Roboters: ${colorName(r.color)}`} />}
        <InlineEdit class="robot-alias" value={r.alias} label="Name des Roboters" maxLength={16} onSave={(v) => renameRobot(r.id, v)} />
        <span class="robot-id">{r.id}</span>
        <button class="robot-find" onClick={() => identifyRobot(r.id, r.alias)} disabled={!r.online} title="Lässt den Roboter blinken und piepen">
          Finden
        </button>
      </div>
      <dl class="robot-facts">
        <div title="Status">
          <dt>Status</dt>
          <dd><span class="dot" />{status}</dd>
        </div>
        <div class={near ? 'near' : undefined} title="Abstand">
          <dt>Abstand</dt>
          <dd>
            <span class="gauge" style={{ '--v': gauge }} aria-hidden="true" />
            {r.online ? `${s.distance_cm} cm` : '–'}
          </dd>
        </div>
        <div title="Boden">
          <dt>Boden</dt>
          <dd>
            <span class="swatch" style={{ background: COLOR_HEX[s.color] ?? 'transparent' }} aria-hidden="true" />
            {r.online ? colorName(s.color || 'none') : '–'}
          </dd>
        </div>
        <div title="Akku">
          <dt>Akku</dt>
          <dd>{r.online ? `${s.battery} %` : '–'}</dd>
        </div>
        <div title="Macht">
          <dt>Macht</dt>
          <dd class="mono">{r.online ? skillName(s.skill) : '–'}</dd>
        </div>
      </dl>
    </div>
  )
}

/**
 * The language model of the team's next run, attached to "Lauf starten";
 * a menu with the prices if the control room released several.
 */
function ModelMenu() {
  const { selected, options } = session.value!.models
  const a = agent.value
  const [open, setOpen] = useState(false)
  const ref = useRef<HTMLDivElement>(null)
  useDismiss(open, ref, () => setOpen(false))
  const current = options.find((o) => o.provider === selected)
  const name = current?.model ?? selected
  if (options.length < 2) {
    return (
      <span class="btn btn-on-band model-current model-fixed" title={current ? `Sprachmodell: ${formatPrices(current.price_in, current.price_out)}` : 'Sprachmodell'}>
        mit <b>{name}</b>
      </span>
    )
  }
  // A run keeps its model: a new choice waits for the next run.
  const still = a.running && a.provider && a.provider !== selected ? a.model : ''
  return (
    <div class="model-menu" ref={ref}>
      <button
        class="btn btn-on-band model-current"
        aria-haspopup="menu"
        aria-expanded={open}
        aria-label={`Modell für den nächsten Lauf: ${name}`}
        title="Modell für den nächsten Lauf wählen"
        onClick={() => setOpen(!open)}
      >
        mit <b>{name}</b>
        <span class="caret" aria-hidden="true">▾</span>
      </button>
      {open && (
        <div class="task-menu" role="menu">
          <p class="task-menu-head">Modell für den nächsten Lauf</p>
          {options.map((o) => (
            <button
              key={o.provider}
              role="menuitemradio"
              aria-checked={o.provider === selected}
              class="task-menu-item"
              onClick={() => (setOpen(false), void chooseModel(o.provider))}
            >
              <span>{o.model}</span>
              <span class="model-price">{formatPrices(o.price_in, o.price_out, false)}</span>
            </button>
          ))}
          <p class="menu-note">Preis für eine Million Token: Eingabe / Ausgabe.{still && ` Der laufende Lauf nutzt noch ${still}.`}</p>
        </div>
      )}
    </div>
  )
}

/** The link button: how another PC of the team joins, with a short code or the link. */
function TeamLinkMenu() {
  const [open, setOpen] = useState(false)
  const [code, setCode] = useState<{ code: string; expires_at: string } | null>(null)
  const [error, setError] = useState(false)
  const ref = useRef<HTMLDivElement>(null)
  useDismiss(open, ref, () => setOpen(false))
  useEffect(() => {
    if (!open) return
    setError(false)
    api.joinCode().then(setCode, () => setError(true))
  }, [open])
  const until = code ? new Date(code.expires_at).toLocaleTimeString('de-DE', { hour: '2-digit', minute: '2-digit' }) : ''
  return (
    <div class="link-menu" ref={ref}>
      <button
        class="btn btn-ghost-on-band icon-only"
        onClick={() => setOpen(!open)}
        aria-expanded={open}
        aria-haspopup="dialog"
        title="Weiteren Rechner dazuholen"
        aria-label="Weiteren Rechner dazuholen"
      >
        <LinkIcon />
      </button>
      {open && (
        <div class="link-popover" role="dialog" aria-label="Weiteren Rechner dazuholen">
          <p>
            Auf dem anderen Rechner <strong>{location.host}/join</strong> öffnen und unter „Zu einem Team dazukommen“ diesen Code eingeben:
          </p>
          {code ? (
            <>
              <code class="link-code">{code.code}</code>
              <p class="faint">Gilt bis {until} Uhr. Behaltet ihn für euch.</p>
            </>
          ) : (
            <p class="faint">{error ? 'Der Code kam nicht an. Versucht es noch einmal.' : 'Hole den Code …'}</p>
          )}
          <button class="btn btn-small btn-quiet" onClick={() => (setOpen(false), void copyTeamLink())}>
            Oder den Team-Link kopieren
          </button>
        </div>
      )}
    </div>
  )
}

/** One line of token use: the current run while it runs, else the team's total; all numbers in the tooltip. */
function Usage() {
  const a = agent.value
  const t = totals.value
  const run = a.calls > 0 ? `${a.running ? 'dieser Lauf' : 'letzter Lauf'}: ${formatUsage(a.tokens_in + a.tokens_out, a.cost_micro_eur)}` : ''
  const total = t.runs > 1 || t.conversation.count > 0 ? `gesamt: ${formatUsage(t.tokens_in + t.tokens_out, t.cost_micro_eur)}` : ''
  const talk =
    t.conversation.count > 0
      ? `davon Gespräche: ${formatUsage(t.conversation.tokens_in + t.conversation.tokens_out, t.conversation.cost_micro_eur)}`
      : ''
  const shown = a.running ? run : total || run
  if (!shown) return null
  const details = [run && a.model ? `${run} (Modell ${a.model}, ${a.calls} Aufrufe)` : run, total, talk].filter(Boolean).join('\n')
  return (
    <span class="run-usage" title={details}>
      {shown}
    </span>
  )
}

export function TeamBand() {
  const s = session.value!
  const theme = prefs.value.theme
  const ThemeIcon = theme === 'light' ? SunIcon : theme === 'dark' ? MoonIcon : AutoIcon
  const a = agent.value
  const stale = useStaleSeconds()
  const startHint = !s.agent_available
    ? 'Es ist kein Sprachmodell eingerichtet.'
    : !task.value
      ? 'Nehmt zuerst eine Aufgabe an.'
      : readOnly.value
        ? 'Die Aufgabe ist geschlossen.'
        : !deployed.value
      ? 'Deployt zuerst einen Prompt.'
      : 'Startet einen neuen Lauf mit eurem aktuellen Prompt.'
  return (
    <header class="band" data-agent={a.running || a.state !== 'waiting' ? a.state : 'off'} data-robots={robots.value.length > 1 ? 'many' : 'one'}>
      <div class="band-bar">
        <h1>
          <InlineEdit value={s.team.name} label="Teamname" maxLength={30} onSave={renameTeam} />
        </h1>
        <p class="agent-state">
          <span class="agent-dot" aria-hidden="true" />
          <span class="agent-label" aria-live="polite">
            {a.running ? `Agent ${AGENT_LABEL[a.state]}` : a.state !== 'waiting' ? 'Agent antwortet im Gespräch' : 'Kein Lauf'}
          </span>
          {/* Without a connection the numbers are old: the line says that instead. */}
          {conn.value === 'live' ? (
            <Usage />
          ) : (
            <span class="conn" role="status" data-lost={conn.value === 'reconnecting' || undefined}>
              {conn.value === 'connecting' ? 'Verbinde …' : 'Verbindung unterbrochen, verbinde neu …'}
            </span>
          )}
        </p>
        <div class="band-actions">
          <TeamLinkMenu />
          <button
            class="btn btn-ghost-on-band icon-only"
            title={`Darstellung: ${THEME_LABEL[theme]}`}
            aria-label={`Darstellung: ${THEME_LABEL[theme]}. Klicken zum Wechseln.`}
            onClick={() => updatePrefs({ theme: NEXT_THEME[theme] })}
          >
            <ThemeIcon />
          </button>
          <div class="start-group">
            <button
              class="btn btn-on-band"
              onClick={startRun}
              disabled={a.running || !s.agent_available || !task.value || readOnly.value || !deployed.value}
              title={a.running ? 'Ein Lauf läuft schon. Mit Stopp beendet ihr ihn.' : startHint}
            >
              <PlayIcon /> Lauf starten
            </button>
            <ModelMenu />
          </div>
          <button
            class="btn btn-stop"
            onClick={stopAll}
            disabled={busy.value === 'stop'}
            title={a.running ? 'Hält eure Roboter an und beendet den Lauf.' : 'Hält eure Roboter an.'}
          >
            <StopIcon /> Stopp
          </button>
        </div>
      </div>

      <div class="band-robots">
        {robots.value.length === 0 ? (
          <p class="robots-empty">Noch kein Roboter. Der Leitstand teilt euch gleich einen oder mehrere zu.</p>
        ) : (
          robots.value.map((r) => <RobotCard key={r.id} r={r} stale={stale} />)
        )}
      </div>
    </header>
  )
}
