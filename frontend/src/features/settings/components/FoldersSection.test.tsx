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

// A default presentation template a removed folder left outside the allowed
// folders (F7-10) is kept, shown with the reason it is not used.
it('shows a presentation template left outside the allowed folders with the reason', () => {
  const template = '/Users/ada/Old/brand.potx'
  render(
    <FoldersSection
      folders={[]}
      onSave={() => Promise.resolve(true)}
      presentationTemplate={{
        template,
        error: { code: 'settings.template_outside_folders', params: { path: template } },
        onSave: () => Promise.resolve(true),
        pickTemplate: () => Promise.resolve(''),
      }}
    />,
  )
  const row = screen.getByRole('region', { name: 'Presentation template' })
  expect(row).toHaveTextContent(template)
  expect(row).toHaveTextContent(`The template ${template} is outside your allowed folders.`)
})

it('shows no presentation template as python-pptx’s default', () => {
  render(
    <FoldersSection
      folders={[]}
      onSave={() => Promise.resolve(true)}
      presentationTemplate={{
        template: '',
        onSave: () => Promise.resolve(true),
        pickTemplate: () => Promise.resolve(''),
      }}
    />,
  )
  const row = screen.getByRole('region', { name: 'Presentation template' })
  expect(row).toHaveTextContent('python-pptx')
  expect(screen.queryByRole('button', { name: 'Clear' })).not.toBeInTheDocument()
})
