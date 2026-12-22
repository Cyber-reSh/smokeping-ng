import { act, cleanup, fireEvent, render } from '@testing-library/preact'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { Tree } from './components/Tree'

const targets = [
  { id: 1, parentId: 0, kind: 'folder', name: 'Uplinks', address: '' },
  { id: 2, parentId: 1, kind: 'host', name: 'Fiber', address: '192.0.2.1' },
  { id: 3, parentId: 1, kind: 'host', name: 'LTE', address: '192.0.2.2' },
  { id: 4, parentId: 0, kind: 'host', name: 'Printer', address: '192.0.2.3' },
] as never

const rows = () => [...document.querySelectorAll<HTMLElement>('[data-tree-row]')]
const stops = () => rows().filter((r) => r.tabIndex === 0).map((r) => r.textContent)

beforeEach(() => localStorage.clear())
afterEach(cleanup)

describe('the tree and the keyboard', () => {
  it('is one stop for the Tab key: the first row while nothing is chosen', () => {
    render(<Tree targets={targets} checks={[]} selected={0} />)
    expect(rows()).toHaveLength(4)
    expect(stops()).toEqual(['Uplinks'])
  })

  it('makes the open host the stop for the Tab key', () => {
    render(<Tree targets={targets} checks={[]} selected={3} />)
    expect(stops()).toEqual(['LTE'])
  })

  it('moves the stop with the arrow keys', () => {
    render(<Tree targets={targets} checks={[]} selected={3} />)
    const lte = rows().find((r) => r.textContent === 'LTE')!
    lte.focus()
    fireEvent.keyDown(lte, { key: 'ArrowDown' })
    expect(document.activeElement?.textContent).toBe('Printer')
    expect(stops()).toEqual(['Printer'])
  })

  it('keeps a stop when the row that had it is folded away', () => {
    render(<Tree targets={targets} checks={[]} selected={0} />)
    const fiber = rows().find((r) => r.textContent === 'Fiber')!
    act(() => fiber.focus())
    expect(stops()).toEqual(['Fiber'])
    // Left on a host goes to its folder, left on the open folder folds it.
    fireEvent.keyDown(fiber, { key: 'ArrowLeft' })
    fireEvent.keyDown(document.activeElement!, { key: 'ArrowLeft' })
    expect(rows().map((r) => r.textContent)).toEqual(['Uplinks', 'Printer'])
    expect(stops()).toEqual(['Uplinks'])
  })

  it('shows which row has the keyboard focus', () => {
    render(<Tree targets={targets} checks={[]} selected={0} />)
    for (const r of rows()) {
      expect(r.className).toContain('focus-visible:outline-2')
      expect(r.className.split(' ')).not.toContain('outline-none')
    }
  })
})
