// The team band on a lab laptop (1366 × 768): a bar in the team color and the
// robots on a strip below it. One height whatever the agent does, buttons that
// keep their place, nothing cut off, and room for three robots in one row.

import { expect, test, type Page } from '@playwright/test'
import { join } from 'node:path'
import { Lab, SHOTS, type Team } from './lab'

let lab: Lab
let team: Team

test.beforeAll(async () => {
  lab = await Lab.start({ robots: 3 })
  team = await lab.team('Blitzschnell', ['mbot-1'])
})

test.afterAll(async () => {
  await lab?.stop()
})

const bandHeight = async (page: Page) => Math.round((await page.locator('.band').boundingBox())!.height)
const left = async (page: Page, sel: string) => Math.round((await page.locator(sel).first().boundingBox())!.x)
/** Texts in the band that are shortened with an ellipsis. */
const cutOff = (page: Page) =>
  page.locator('.band-bar *').evaluateAll((els) => els.filter((e) => e.scrollWidth > e.clientWidth + 1 && getComputedStyle(e).overflow !== 'visible').map((e) => e.textContent))

test('the band keeps its height through a run and a conversation, and fits three robots', async ({ page }) => {
  test.setTimeout(120_000)
  await page.setViewportSize({ width: 1366, height: 768 })
  await page.goto(lab.page(team))
  await expect(page.locator('.robot')).toHaveCount(1)
  const start = page.locator('.band-actions').getByRole('button', { name: 'Lauf starten' })
  const before = { band: await bandHeight(page), card: await left(page, '.robot'), start: await left(page, '.band-actions .btn-on-band') }
  expect(before.band).toBeLessThanOrEqual(110)
  // The task picker sits in the head of the left pane, not in the band.
  await expect(page.locator('.prompt-pane .task-current')).toContainText('Werkzeuge ausprobieren')
  await expect(page.locator('.band .task-current')).toHaveCount(0)

  await lab.teamCall(team, 'POST', '/prompt', { text: 'Fahre mit `fahren` 20 cm und dann `beenden`.' })
  await new Promise((r) => setTimeout(r, 2500)) // the robot learns its owner from the next heartbeat
  await lab.teamCall(team, 'POST', '/start')
  await expect(page.locator('.agent-label')).toHaveText(/^Agent /)
  await expect(page.locator('.run-usage')).toContainText('dieser Lauf')
  expect(await cutOff(page)).toEqual([])
  // During a run "Lauf starten" stays where it was, disabled.
  await expect(start).toBeDisabled()
  expect(await bandHeight(page)).toBe(before.band)
  expect(await left(page, '.robot')).toBe(before.card)
  expect(await left(page, '.band-actions .btn-on-band')).toBe(before.start)

  await lab.teamCall(team, 'POST', '/stop') // the scripted model may explore for a while
  await expect(page.locator('.agent-label')).toHaveText('Kein Lauf', { timeout: 20_000 })
  await lab.teamCall(team, 'POST', '/message', { text: 'Was kannst du?' })
  await expect(page.locator('.run-usage')).toContainText('gesamt', { timeout: 20_000 })
  await expect(page.locator('.run-usage')).toHaveAttribute('title', /davon Gespräche/, { timeout: 20_000 })
  expect(await cutOff(page)).toEqual([])
  expect(await bandHeight(page)).toBe(before.band)
  expect(await left(page, '.robot')).toBe(before.card)

  await lab.adminCall('POST', '/admin/api/assign', { robot: 'mbot-2', team: team.id })
  await lab.adminCall('POST', '/admin/api/assign', { robot: 'mbot-3', team: team.id })
  await expect(page.locator('.robot')).toHaveCount(3)
  const tops = await page.locator('.robot').evaluateAll((els) => els.map((e) => Math.round(e.getBoundingClientRect().top)))
  expect(new Set(tops).size).toBe(1) // one row
  expect(await bandHeight(page)).toBeLessThanOrEqual(135)
  // More robots move neither the robots' row nor the buttons.
  expect(await left(page, '.robot')).toBe(before.card)
  expect(await left(page, '.band-actions .btn-on-band')).toBe(before.start)
  await page.locator('.band').screenshot({ path: join(SHOTS, 'band-three-robots.png') })
})

test('the model of the next run is chosen at "Lauf starten"', async ({ page }) => {
  await page.setViewportSize({ width: 1366, height: 768 })
  await page.goto(lab.page(team))
  const model = page.locator('.start-group .model-current')
  // One model: it is named, there is nothing to choose.
  await expect(model).toHaveText('mit testmodell')
  await expect(page.locator('.model-menu')).toHaveCount(0)
  const start = await left(page, '.band-actions .btn-on-band')

  await lab.adminCall('PUT', '/admin/api/models', { allowed: ['ollama'] })
  try {
    await expect(page.locator('.model-menu')).toBeVisible()
    expect(await left(page, '.band-actions .btn-on-band')).toBeLessThanOrEqual(start)
    await model.click()
    const menu = page.getByRole('menu')
    await expect(menu.getByRole('menuitemradio', { name: /testmodell/ })).toHaveAttribute('aria-checked', 'true')
    await expect(menu).toContainText('Preis für eine Million Token')
    await page.locator('.band').screenshot({ path: join(SHOTS, 'band-model-menu.png') })
    await menu.getByRole('menuitemradio', { name: /qwen3/ }).click()
    await expect(menu).toHaveCount(0)
    await expect(page.locator('.toast')).toContainText('qwen3 gilt ab dem nächsten Lauf')
    await expect(model).toContainText('mit qwen3')

    // Escape closes the menu without a choice.
    await model.click()
    await expect(menu).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(menu).toHaveCount(0)
    await expect(model).toContainText('mit qwen3')
  } finally {
    await lab.teamCall(team, 'PUT', '/model', { provider: 'test' })
    await lab.adminCall('PUT', '/admin/api/models', { allowed: [] })
  }
  await expect(model).toHaveText('mit testmodell')
})
