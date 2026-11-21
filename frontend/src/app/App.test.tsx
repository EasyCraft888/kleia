import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { App } from './App'

describe('App', () => {
  it("affiche l'aide dans la zone principale au démarrage", () => {
    render(<App />)

    const main = screen.getByRole('main')
    expect(main).toBeInTheDocument()
    expect(screen.getByRole('navigation', { name: "Sommaire de l'aide" })).toBeInTheDocument()
    expect(screen.getByRole('heading', { level: 1, name: 'Bienvenue dans Kleia' })).toBeVisible()
  })
})
