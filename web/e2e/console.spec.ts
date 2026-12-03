// Stage 1 in the browser: a team runs built-in tools by hand in the
// "Werkzeuge" tab and sees them as "Ihr" in the protocol.

import { expect, test } from '@playwright/test'
import { join } from 'node:path'
import { Lab, SHOTS, type Team } from './lab'

let lab: Lab
let team: Team

test.beforeAll(async () => {
  lab = await Lab.start({ robots: 2 })
  team = await lab.team('Blaue Blitze', ['mbot-1'])
})

test.afterAll(async () => {
  await lab?.stop()
})

test('fahren by hand in the Werkzeuge tab, then the console is off during a run', async ({ page }) => {
  await page.goto(lab.page(team))
  await page.getByRole('tab', { name: 'Werkzeuge' }).click()
  const panel = page.locator('.tools-panel')
  await expect(panel.locator('.tool-tag', { hasText: 'nur Agent' }).first()).toBeVisible()
  await page.locator('.side-pane').screenshot({ path: join(SHOTS, 'console-list.png') })

  // Open fahren, enter 20, run it.
  await panel.getByRole('button', { name: /^fahren\b/ }).first().click()
  const form = panel.getByRole('form', { name: 'fahren ausführen' })
  await form.getByLabel('cm', { exact: true }).fill('20')
  await form.getByRole('button', { name: 'Ausführen' }).click()
  await expect(form.locator('.console-result p')).toHaveText(/Fertig, \d+ cm gefahren/)

  // A second drive across the line, for a floor band with a stripe.
  await form.getByLabel('cm', { exact: true }).fill('30')
  await form.getByRole('button', { name: 'Ausführen' }).click()
  await expect(form.getByRole('button', { name: 'Läuft …' })).toBeVisible()
  await expect(form.getByRole('button', { name: 'Ausführen' })).toBeEnabled()
  await expect(form.locator('.console-keys')).toContainText('driven_cm: ')
  await expect(form.locator('.floor-band svg')).toBeVisible()
  await form.locator('details summary').click()
  await page.locator('.side-pane').screenshot({ path: join(SHOTS, 'console-result.png') })

  // The protocol shows both calls as "Ihr".
  await page.getByRole('tab', { name: 'Protokoll' }).click()
  const ihr = page.locator('.log-line[data-group="team"][data-kind="tool"]')
  await expect(ihr).toHaveCount(2)
  await expect(ihr.first().locator('.log-who')).toHaveText('Ihr')
  await expect(ihr.first()).toContainText('fahren(cm: 20)')
  await expect(page.getByRole('button', { name: 'Selbst steuern' })).toBeVisible()
  await page.locator('.side-pane').screenshot({ path: join(SHOTS, 'console-protocol.png') })

  // During a run the console is off.
  await lab.teamCall(team, 'POST', '/prompt', { text: 'Warte auf dein Team.' })
  await lab.teamCall(team, 'POST', '/start')
  await page.getByRole('tab', { name: 'Werkzeuge' }).click()
  await panel.getByRole('button', { name: /^fahren\b/ }).first().click()
  await expect(page.locator('.console-hint')).toContainText('Erst anhalten')
  await expect(form.getByRole('button', { name: 'Ausführen' })).toBeDisabled()
  await page.locator('.side-pane').screenshot({ path: join(SHOTS, 'console-disabled.png') })
  await lab.teamCall(team, 'POST', '/stop')
  await expect(form.getByRole('button', { name: 'Ausführen' })).toBeEnabled()

  // With two robots a picker sits above the list.
  await lab.adminCall('POST', '/admin/api/assign', { robot: 'mbot-2', team: team.id })
  const picker = page.locator('.robot-picker')
  await expect(picker.getByRole('button')).toHaveCount(2)
  await picker.getByRole('button').nth(1).click()
  // The robot learns its new owner from the next heartbeat (once a second) and
  // ends a command it got before with "reassigned"; give it that heartbeat.
  await page.waitForTimeout(2500)
  await form.getByLabel('cm', { exact: true }).fill('10')
  await form.getByRole('button', { name: 'Ausführen' }).click()
  await expect(form.locator('.console-result p')).toHaveText(/Fertig/)
  await page.locator('.side-pane').screenshot({ path: join(SHOTS, 'console-robot-picker.png') })

  for (const line of lab.serverLines('tool by hand')) console.log('server: ' + line)
})

test('"In den Prompt einfügen" after a reload keeps the first line and says where', async ({ page }) => {
  await lab.teamCall(team, 'POST', '/prompt', { text: 'Du steuerst einen kleinen Roboter.\nFahre los.' })
  await page.goto(lab.page(team))
  await page.reload() // the editor's cursor is at 0, the team has not placed it
  const prompt = page.locator('.editor .cm-content')
  await expect(prompt).toContainText('Du steuerst')
  await page.getByRole('tab', { name: 'Werkzeuge' }).click()
  const panel = page.locator('.tools-panel')

  // An agent-only row opens like the others; the insert is a button inside.
  await panel.getByRole('button', { name: /^nachricht_an_agenten\b/ }).click()
  await panel.getByRole('button', { name: 'In den Prompt einfügen' }).click()
  await expect(page.locator('.toast')).toContainText('`nachricht_an_agenten` in den Prompt eingefügt am Ende')
  const lines = page.locator('.editor .cm-line')
  await expect(lines.first()).toHaveText('Du steuerst einen kleinen Roboter.')
  await expect(lines.last()).toHaveText('`nachricht_an_agenten`')
  await expect(page.locator('.cm-flash')).toBeVisible()

  // Now the cursor is placed (after `nachricht_an_agenten`): the next one goes there, with a space.
  await panel.getByRole('button', { name: /^nachricht_an_agenten\b/ }).click() // close
  await panel.getByRole('button', { name: /^fahren\b/ }).first().click()
  await page.getByRole('form', { name: 'fahren ausführen' }).getByRole('button', { name: 'In den Prompt einfügen' }).click()
  await expect(lines.last()).toHaveText('`nachricht_an_agenten` `fahren`')
  await expect(lines.first()).toHaveText('Du steuerst einen kleinen Roboter.')

  // From the tool editor: the prompt comes into view, the toast says where the editor went.
  await page.getByRole('tab', { name: 'Werkzeug bauen' }).click()
  await page.getByRole('form', { name: 'fahren ausführen' }).getByRole('button', { name: 'In den Prompt einfügen' }).click()
  await expect(page.getByRole('tab', { name: 'Prompt', exact: true })).toHaveAttribute('aria-selected', 'true')
  await expect(page.locator('.toast')).toContainText('Werkzeug bauen')

  // Deploy from the tool editor ships the changed prompt and says so.
  await page.getByRole('tab', { name: 'Werkzeug bauen' }).click()
  const deployBtn = page.locator('.tool-head').getByRole('button', { name: /^Deployen/ })
  await expect(deployBtn).toContainText('+ Prompt')
  await deployBtn.click()
  await expect(page.locator('.toast')).toContainText('mit geändertem Prompt')
})

test('the console on a laptop: fields in signature order, a missing value caught, the answer in view', async ({ page }) => {
  await lab.teamCall(team, 'POST', '/stop')
  await page.setViewportSize({ width: 1366, height: 768 })
  await page.goto(lab.page(team))
  await page.getByRole('tab', { name: 'Werkzeuge' }).click()
  const panel = page.locator('.tools-panel')

  // umschauen: the fields stand in the order of its signature, optional ones say so.
  await panel.getByRole('button', { name: /^umschauen\b/ }).click()
  const scan = page.getByRole('form', { name: 'umschauen ausführen' })
  await expect(scan.locator('.console-field input, .console-field select')).toHaveCount(4)
  const names = await scan.locator('.console-field input, .console-field select').evaluateAll((els) => els.map((e) => e.getAttribute('name')))
  expect(names).toEqual(['von_grad', 'bis_grad', 'schritt_grad', 'ausrichten'])
  await expect(scan.locator('.console-optional').first()).toHaveText('optional')
  await panel.getByRole('button', { name: /^umschauen\b/ }).click()

  // fahren without cm: the page says it, nothing reaches the server or the log.
  const before = lab.serverLines('tool by hand').length
  await panel.getByRole('button', { name: /^fahren\b/ }).first().click()
  const form = page.getByRole('form', { name: 'fahren ausführen' })
  await form.getByRole('button', { name: 'Ausführen' }).click()
  await expect(form.locator('.console-missing')).toHaveText('Es fehlt das Argument "cm".')
  expect(lab.serverLines('tool by hand').length).toBe(before)

  // With a value it runs; the answer is scrolled into view.
  await form.getByLabel('cm', { exact: true }).fill('10')
  await expect(form.locator('.console-missing')).toHaveCount(0)
  await form.getByRole('button', { name: 'Ausführen' }).click()
  await expect(form.locator('.console-result p')).toHaveText(/Fertig/, { timeout: 15_000 })
  await expect(form.locator('.console-result')).toBeInViewport({ ratio: 0.5 })
  await page.locator('.side-pane').screenshot({ path: join(SHOTS, 'console-laptop.png') })
})
