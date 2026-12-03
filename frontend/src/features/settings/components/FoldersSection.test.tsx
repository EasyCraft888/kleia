import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import { FoldersSection } from './FoldersSection'

// The artifacts folder of the settings (ADR 0088): shown with the allowed
// folders, changed with the native folder picker; a cancelled picker saves
// nothing.

it('changes the artifacts folder with the folder picker', async () => {
  const user = userEvent.setup()
  const save = vi.fn<(folder: string) => Promise<boolean>>(() => Promise.resolve(true))
  const picks = ['', '/Users/ada/Work']
  render(
    <FoldersSection
      folders={[]}
      onSave={() => Promise.resolve(true)}
      artifactsFolder="/Users/ada/Documents/Kleia"
      onSaveArtifactsFolder={save}
      pickFolder={() => Promise.resolve(picks.shift() ?? '')}
    />,
  )
  expect(screen.getByRole('region', { name: 'Artifacts folder' })).toHaveTextContent('/Users/ada/Documents/Kleia')
  await user.click(screen.getByRole('button', { name: 'Change…' }))
  expect(save).not.toHaveBeenCalled()
  await user.click(screen.getByRole('button', { name: 'Change…' }))
  await waitFor(() => {
    expect(save).toHaveBeenCalledWith('/Users/ada/Work')
  })
})
