import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { parseSkillLoad, skillResultViews } from './index'

describe('the result view of skills.load', () => {
  it('names the skill used, and marks an imported one', () => {
    const view = skillResultViews()['skills.load']
    renderInLocale(<>{view?.({ name: 'weekly-review', origin: 'imported' })}</>, 'en')
    expect(screen.getByText(/Used the skill weekly-review/)).toBeVisible()
    expect(screen.getByText('(imported: external content)')).toBeVisible()
  })
  it('names a resource read', () => {
    const view = skillResultViews()['skills.load']
    renderInLocale(<>{view?.({ name: 'a', resource: 'r.md', origin: 'created' })}</>, 'en')
    expect(screen.getByText('Read r.md of the skill a')).toBeVisible()
  })
  it('refuses other data', () => {
    expect(parseSkillLoad(null)).toBeNull()
    expect(parseSkillLoad({ name: 'a', origin: 'x' })).toBeNull()
    expect(skillResultViews()['skills.load']?.({})).toBeNull()
  })
})
