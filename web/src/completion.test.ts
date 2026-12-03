import { describe, expect, it } from 'vitest'
import { matchTools } from './completion'
import type { ToolInfo } from './types'

const tool = (name: string): ToolInfo => ({ name, group: 'Bewegen', params: '', summary: '', manual: false })
const tools = ['fahren', 'fahren_bis', 'drehen', 'anhalten', 'umschauen', 'licht', 'text_anzeigen', 'nachricht_an_agenten', 'beenden'].map(tool)
const names = (before: string, explicit = false) => matchTools(before, tools, explicit)?.tools.map((t) => t.name) ?? null

describe('matchTools', () => {
  it('matches tool names by prefix only', () => {
    expect(names('Schicke see')).toBeNull() // was a fuzzy match for licht
    expect(names('Nutze fah')).toEqual(['fahren', 'fahren_bis'])
    expect(names('dann lic')).toEqual(['licht'])
    expect(names('fahren_b')).toEqual(['fahren_bis'])
  })

  it('needs three letters of a whole lowercase word', () => {
    expect(names('fa')).toBeNull()
    expect(names('Anhalten')).toBeNull() // "nhalten" inside a capitalised word does not count
    expect(names('Fahrt')).toBeNull()
    expect(names('größe')).toBeNull()
  })

  it('stays quiet once a single tool name is complete', () => {
    expect(names('dann anhalten')).toBeNull()
    expect(names('fahren')).toEqual(['fahren', 'fahren_bis'])
  })

  it('lists everything on explicit request', () => {
    expect(names('', true)).toHaveLength(tools.length)
    expect(names('Ruf ', true)).toHaveLength(tools.length)
    expect(names('fah', true)).toEqual(['fahren', 'fahren_bis'])
  })
})
