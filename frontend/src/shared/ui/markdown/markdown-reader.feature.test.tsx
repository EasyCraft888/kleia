import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within, type RenderResult } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { Markdown } from './Markdown'

// jsdom has no layout: Mermaid cannot measure text. The drawing is mocked;
// what it returns is still sanitised and shown as an image.
const drawing = vi.hoisted(() => ({ renderDiagram: vi.fn() }))
vi.mock('./diagram/render', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./diagram/render')>()),
  renderDiagram: drawing.renderDiagram,
}))

const feature = await loadFeature('./markdown-reader.feature')

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  let user: UserEvent
  let copied: string | undefined
  let view: RenderResult | undefined
  let answer = ''
  BeforeEachScenario(() => {
    user = userEvent.setup()
    view = undefined
    answer = ''
    copied = undefined
  })

  const show = (_ctx: unknown, markdown: string) => {
    view = render(<Markdown onOpenLink={() => undefined}>{markdown}</Markdown>)
  }
  const click = async (_ctx: unknown, name: string) => {
    // user-event resets its clipboard stub after every test, so after every
    // step: the spy is set where the copy happens.
    const writeText = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
    await user.click(await screen.findByRole('button', { name }))
    copied = writeText.mock.lastCall?.[0]
  }
  const seesText = async (_ctx: unknown, text: string) => {
    expect(await screen.findByText(text, { exact: false })).toBeVisible()
  }
  const listOf = (tag: 'ul' | 'ol') => (_ctx: unknown, items: string) => {
    const list = view?.container.querySelector(`.md ${tag}`)
    expect(list).not.toBeNull()
    expect(
      within(list as HTMLElement)
        .getAllByRole('listitem')
        .map((li) => li.textContent)
        .join(', '),
    ).toBe(items)
  }
  const holds = (_ctx: unknown, text: string) => {
    expect(copied).toBe(text)
  }
  const bold = async (_ctx: unknown, text: string) => {
    expect((await screen.findByText(text)).tagName).toBe('STRONG')
  }
  const stream = () => {
    const ui = (
      <Markdown onOpenLink={() => undefined} streaming>
        {answer}
      </Markdown>
    )
    if (view === undefined) {
      view = render(ui)
    } else {
      view.rerender(ui)
    }
  }

  Scenario('lists keep their markers', ({ Given, Then, And }) => {
    Given('the Markdown:', show)
    Then('I see a bulleted list of {string}', listOf('ul'))
    And('I see a numbered list of {string}', listOf('ol'))
  })

  Scenario('a code block shows its language and copies its code', ({ Given, When, Then, And }) => {
    Given('the Markdown:', show)
    Then('I see a code block in {string}', (_ctx, language: string) => {
      expect(view?.container.querySelector(`.md-code[data-language="${language}"]`)).not.toBeNull()
      expect(screen.getByText(language)).toBeVisible()
    })
    When('I click {string}', click)
    Then('the clipboard holds {string}', holds)
    And('the button reads {string}', async (_ctx, name: string) => {
      expect(await screen.findByRole('button', { name })).toBeVisible()
    })
  })

  Scenario('a code block is highlighted in the theme', ({ Given, Then }) => {
    Given('the Markdown:', show)
    Then('the code block is highlighted', async () => {
      await waitFor(() => {
        expect(view?.container.querySelector('pre[data-highlighted] span[style]')).not.toBeNull()
      })
    })
  })

  Scenario('a table copies as rows a spreadsheet pastes', ({ Given, When, Then }) => {
    Given('the Markdown:', show)
    When('I click {string}', click)
    Then('the clipboard holds the rows {string} and {string}', (_ctx, first: string, second: string) => {
      const tab = (s: string) => s.replaceAll('\\t', '\t')
      expect(copied).toBe(`${tab(first)}\n${tab(second)}`)
    })
  })

  Scenario('a GitHub alert is a callout', ({ Given, Then }) => {
    Given('the Markdown:', show)
    Then('I see the callout {string} reading {string}', (_ctx, title: string, text: string) => {
      const callout = screen.getByRole('note')
      expect(within(callout).getByText(title)).toBeVisible()
      expect(within(callout).getByText(text)).toBeVisible()
    })
  })

  Scenario('math is typeset, prices are not', ({ Given, Then, And }) => {
    Given('the Markdown:', show)
    Then('I see a typeset formula', async () => {
      await waitFor(() => {
        expect(view?.container.querySelector('.katex')).not.toBeNull()
      })
    })
    And('I see the text {string}', seesText)
  })

  Scenario('a diagram is drawn, and its source is one click away', ({ Given, And, Then, When }) => {
    Given('Mermaid draws diagrams', () => {
      drawing.renderDiagram.mockResolvedValue({ svg: '<svg viewBox="0 0 40 20"></svg>', width: 40 })
    })
    And('the Markdown:', show)
    Then('I see the diagram', async () => {
      expect(await screen.findByRole('img', { name: 'Diagram' })).toBeVisible()
    })
    When('I click {string}', click)
    Then('I see the diagram source {string}', seesText)
  })

  Scenario('a streamed answer never flashes half-written syntax', ({ Given, Then, When, And }) => {
    let firstParagraph: Element | null = null
    Given('an answer streams {string}', (_ctx, text: string) => {
      answer = `Intro paragraph.\n\n${text}`
      stream()
      firstParagraph = view?.container.querySelector('p') ?? null
    })
    Then('I see {string} in bold', bold)
    When('the answer goes on with {string}', (_ctx, text: string) => {
      answer += text
      stream()
    })
    Then('I now see {string} in bold', bold)
    And('the first paragraph was not rendered again', () => {
      expect(view?.container.querySelector('p')).toBe(firstParagraph)
    })
  })

  Scenario('raw HTML and remote images stay inert', ({ Given, Then, And }) => {
    Given('the Markdown:', show)
    Then('the page holds no script and no image', () => {
      expect(view?.container.querySelector('script, img')).toBeNull()
    })
    And('I see the text {string}', seesText)
  })
})
