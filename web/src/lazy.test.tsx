import { cleanup, fireEvent, render, screen } from '@testing-library/preact'
import { afterEach, describe, expect, it } from 'vitest'
import { lazyPage } from './lazy'

afterEach(cleanup)

const Hello = ({ name }: { name: string }) => <p>Hello {name}</p>

describe('a page that is loaded when it is opened', () => {
  it('shows that it is loading, then the page', async () => {
    let arrive: (c: typeof Hello) => void = () => undefined
    const Page = lazyPage<{ name: string }>('Greetings', () => new Promise((r) => { arrive = r }))
    render(<Page name="Ada" />)
    expect(screen.getByRole('heading', { name: 'Greetings' })).toBeTruthy()
    expect(document.querySelector('[aria-busy=true]')).toBeTruthy()
    arrive(Hello)
    expect(await screen.findByText('Hello Ada')).toBeTruthy()
    expect(document.querySelector('[aria-busy=true]')).toBeNull()
  })

  it('shows the page at once when it was loaded before', async () => {
    const Page = lazyPage<{ name: string }>('Greetings', async () => Hello)
    const first = render(<Page name="Ada" />)
    await screen.findByText('Hello Ada')
    first.unmount()
    render(<Page name="Bob" />)
    expect(screen.getByText('Hello Bob')).toBeTruthy()
  })

  it('says what to do when the page cannot be loaded, and tries again', async () => {
    let fail = true
    const Page = lazyPage<{ name: string }>('Greetings', async () => { if (fail) throw new TypeError('Failed to fetch dynamically imported module'); return Hello })
    render(<Page name="Ada" />)
    const alert = await screen.findByRole('alert')
    expect(alert.textContent).toContain('The page "Greetings" could not be loaded.')
    expect(alert.textContent).toContain('Check the connection to the server')
    fail = false
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByText('Hello Ada')).toBeTruthy()
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('loads ahead of time when asked to', async () => {
    let loads = 0
    const Page = lazyPage<{ name: string }>('Greetings', async () => { loads++; return Hello })
    await Page.preload()
    await Page.preload()
    expect(loads).toBe(1)
    render(<Page name="Ada" />)
    expect(screen.getByText('Hello Ada')).toBeTruthy()
  })
})
