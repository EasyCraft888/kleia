import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { EmptyState } from './EmptyState'

describe('EmptyState', () => {
  it('points to the email settings, and opens them', async () => {
    const open = vi.fn()
    renderInLocale(<EmptyState onOpenSettings={open} />, 'en')
    expect(screen.getByText(/Settings › Modules › Emails/)).toBeVisible()
    await userEvent.click(screen.getByRole('button', { name: 'Open the email settings' }))
    expect(open).toHaveBeenCalledTimes(1)
  })

  it('offers no link when nothing can open the settings', () => {
    renderInLocale(<EmptyState onOpenSettings={undefined} />, 'fr')
    expect(screen.getByText(/Réglages › Modules › E-mails/)).toBeVisible()
    expect(screen.queryByRole('button')).toBeNull()
  })
})
