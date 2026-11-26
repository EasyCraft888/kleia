import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { CommandView } from './CommandView'

const push = {
  command: 'git push origin main',
  folder: '/home/u/site',
  repository: '/home/u/site',
  effect: 'destructive',
  remote: 'origin',
  url: 'https://example.test/acme/site.git',
}

describe('CommandView', () => {
  it('shows the repository a git call runs on and the address a push goes to', () => {
    renderInLocale(<CommandView details={push} />, 'en')
    expect(screen.getByText('Repository')).toBeVisible()
    expect(screen.getByText('Address')).toBeVisible()
    expect(screen.getByText('https://example.test/acme/site.git')).toBeVisible()
    expect(screen.getAllByText('/home/u/site')).toHaveLength(2)
  })

  it('names them in French', () => {
    renderInLocale(<CommandView details={push} />, 'fr')
    expect(screen.getByText('Dépôt')).toBeVisible()
    expect(screen.getByText('Adresse')).toBeVisible()
  })

  it('shows no row for a detail that is absent', () => {
    renderInLocale(<CommandView details={{ command: 'gh pr list', folder: '/w' }} />, 'en')
    expect(screen.queryByText('Repository')).toBeNull()
    expect(screen.queryByText('Address')).toBeNull()
  })
})
