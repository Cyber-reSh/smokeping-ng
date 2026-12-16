import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/preact'
import { useState } from 'preact/hooks'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { TOAST_SECONDS } from '../defaults'
import { Segmented, Switch, Tabs } from './Controls'
import { ConfirmHost, Toaster, confirmAction, toast } from './Feedback'
import { Menu } from './Menu'

beforeEach(() => {
  HTMLDialogElement.prototype.showModal = function () { this.setAttribute('open', '') }
  HTMLDialogElement.prototype.close = function () { this.removeAttribute('open'); this.dispatchEvent(new Event('close')) }
})
afterEach(() => { cleanup(); vi.useRealTimers() })

describe('Switch', () => {
  it('flips aria-checked when clicked', () => {
    function Box() { const [on, setOn] = useState(false); return <Switch checked={on} onChange={setOn} label="Log scale" /> }
    render(<Box />)
    const sw = screen.getByRole('switch', { name: 'Log scale' })
    expect(sw.getAttribute('aria-checked')).toBe('false')
    fireEvent.click(sw)
    expect(sw.getAttribute('aria-checked')).toBe('true')
  })
})

describe('Segmented', () => {
  it('marks exactly the chosen option as pressed', () => {
    const pick = vi.fn()
    render(<Segmented label="Time range" options={[{ id: '3h', label: '3 hours' }, { id: '30h', label: '30 hours' }]} value="3h" onChange={pick} />)
    const group = screen.getByRole('group', { name: 'Time range' })
    expect(group.querySelectorAll('[aria-pressed="true"]').length).toBe(1)
    fireEvent.click(screen.getByRole('button', { name: '30 hours' }))
    expect(pick).toHaveBeenCalledWith('30h')
  })
})

describe('Tabs', () => {
  it('moves to the next tab with the right arrow key', () => {
    function Box() {
      const [tab, setTab] = useState('graph')
      return <Tabs label="Host" tabs={[{ id: 'graph', label: 'Graph' }, { id: 'checks', label: 'Checks', count: 2 }]} value={tab} onChange={setTab}><p>{tab}</p></Tabs>
    }
    render(<Box />)
    const first = screen.getByRole('tab', { name: 'Graph' })
    expect(first.getAttribute('aria-selected')).toBe('true')
    fireEvent.keyDown(first, { key: 'ArrowRight' })
    expect(screen.getByRole('tab', { name: /Checks/ }).getAttribute('aria-selected')).toBe('true')
    expect(screen.getByRole('tabpanel').textContent).toBe('checks')
  })
})

describe('Menu', () => {
  it('opens, moves with the arrow keys, closes with Escape and returns focus', async () => {
    const rename = vi.fn()
    render(<Menu label="Host actions" items={[{ label: 'Rename', onSelect: rename }, 'separator', { label: 'Delete', onSelect: () => undefined, danger: true }]} />)
    const trigger = screen.getByRole('button', { name: 'Host actions' })
    expect(trigger.getAttribute('aria-haspopup')).toBe('menu')
    fireEvent.click(trigger)
    const items = screen.getAllByRole('menuitem')
    await waitFor(() => expect(document.activeElement).toBe(items[0]))
    fireEvent.keyDown(items[0]!, { key: 'ArrowDown' })
    expect(document.activeElement).toBe(items[1])
    fireEvent.keyDown(items[1]!, { key: 'Escape' })
    expect(screen.queryByRole('menu')).toBeNull()
    expect(document.activeElement).toBe(trigger)
    fireEvent.click(trigger)
    fireEvent.click(screen.getByRole('menuitem', { name: 'Rename' }))
    expect(rename).toHaveBeenCalled()
    expect(screen.queryByRole('menu')).toBeNull()
  })
})

describe('confirmAction', () => {
  it('resolves false when cancelled', async () => {
    render(<ConfirmHost />)
    const answer = confirmAction({ title: 'Delete the host "web"?', body: 'Its measurements go too.', action: 'Delete host', danger: true })
    fireEvent.click(await screen.findByRole('button', { name: 'Cancel' }))
    await expect(answer).resolves.toBe(false)
  })

  it('needs the typed name before it resolves true', async () => {
    render(<ConfirmHost />)
    const answer = confirmAction({ title: 'Delete the folder "Shops"?', body: 'All 4 hosts in it go too.', action: 'Delete folder', danger: true, typeToConfirm: 'Shops' })
    const go = await screen.findByRole('button', { name: 'Delete folder' })
    expect((go as HTMLButtonElement).disabled).toBe(true)
    fireEvent.input(screen.getByRole('textbox'), { target: { value: 'Shops' } })
    expect((go as HTMLButtonElement).disabled).toBe(false)
    fireEvent.click(go)
    await expect(answer).resolves.toBe(true)
  })
})

describe('toast', () => {
  it('closes a success after TOAST_SECONDS and keeps an error', async () => {
    vi.useFakeTimers()
    render(<Toaster />)
    toast('The link is copied.', { kind: 'ok' })
    toast('The host could not be saved.', { kind: 'error', detail: 'Check the address and try again.' })
    await vi.advanceTimersByTimeAsync(10)
    expect(screen.getByText('The link is copied.')).toBeTruthy()
    await vi.advanceTimersByTimeAsync(TOAST_SECONDS * 1000 + 50)
    expect(screen.queryByText('The link is copied.')).toBeNull()
    expect(screen.getByText('The host could not be saved.')).toBeTruthy()
    expect(screen.getByText('Check the address and try again.')).toBeTruthy()
  })
})
