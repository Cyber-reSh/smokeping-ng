import { cleanup, fireEvent, render, screen } from '@testing-library/preact'
import { useState } from 'preact/hooks'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { Dialog } from './Dialog'

beforeEach(() => {
  // As in a browser: opening a modal dialog moves the focus into it.
  HTMLDialogElement.prototype.showModal = function () {
    this.setAttribute('open', '')
    this.querySelector<HTMLElement>('input')?.focus()
  }
})
afterEach(cleanup)

function Page() {
  const [open, setOpen] = useState(false)
  return (
    <>
      <button type="button" onClick={() => setOpen(true)}>Rename</button>
      {open && (
        <Dialog title="Rename the host" onClose={() => setOpen(false)}>
          <label>Name <input /></label>
        </Dialog>
      )}
    </>
  )
}
const opened = () => {
  render(<Page />)
  const opener = screen.getByRole('button', { name: 'Rename' })
  opener.focus()
  fireEvent.click(opener)
  return { opener, dialog: document.querySelector('dialog') as HTMLDialogElement, field: screen.getByLabelText('Name') as HTMLInputElement }
}
/** A click as the browser reports it: the pointer goes down and up on the same element. */
const clickOn = (el: Element) => { fireEvent.pointerDown(el); fireEvent.click(el) }

describe('Dialog', () => {
  it('gives the focus back to the control that opened it', () => {
    const { opener, field } = opened()
    expect(document.activeElement).toBe(field)
    fireEvent.click(screen.getByRole('button', { name: 'Close' }))
    expect(document.querySelector('dialog')).toBeNull()
    expect(document.activeElement).toBe(opener)
  })

  it('closes with a click beside it while nothing was typed', () => {
    const { dialog } = opened()
    clickOn(dialog)
    expect(document.querySelector('dialog')).toBeNull()
  })

  it('stays open with a click beside it once something was typed', () => {
    const { dialog, field } = opened()
    fireEvent.input(field, { target: { value: 'core-router' } })
    clickOn(dialog)
    expect(document.querySelector('dialog')).toBeTruthy()
    expect((screen.getByLabelText('Name') as HTMLInputElement).value).toBe('core-router')
    // The close button and Escape still close it.
    fireEvent.click(screen.getByRole('button', { name: 'Close' }))
    expect(document.querySelector('dialog')).toBeNull()
  })

  it('stays open when a drag that began inside ends beside it', () => {
    const { dialog, field } = opened()
    // Marking text with the mouse and letting go outside: the browser reports a click on the dialog itself.
    fireEvent.pointerDown(field)
    fireEvent.click(dialog)
    expect(document.querySelector('dialog')).toBeTruthy()
  })
})
