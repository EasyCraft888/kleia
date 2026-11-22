import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { App } from './App'

describe('App', () => {
  it("shows the help in the main area at startup", () => {
    render(<App />)

    const main = screen.getByRole('main')
    expect(main).toBeInTheDocument()
    expect(screen.getByRole('navigation', { name: 'Help contents' })).toBeInTheDocument()
    expect(screen.getByRole('heading', { level: 1, name: 'Welcome to Kleia' })).toBeVisible()
  })
})
