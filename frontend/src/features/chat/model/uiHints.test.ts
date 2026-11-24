import { describe, expect, it } from 'vitest'
import { toUiSchema } from './uiHints'

describe('toUiSchema', () => {
  it('is empty without hints', () => {
    expect(toUiSchema(undefined)).toEqual({})
    expect(toUiSchema(null)).toEqual({})
    expect(toUiSchema([])).toEqual({})
  })

  it('maps widgets and placeholders', () => {
    expect(
      toUiSchema({
        fields: {
          notes: { widget: 'textarea', placeholder: 'More?' },
          room: { widget: 'radio' },
          size: { widget: 'select' },
          days: { widget: 'checkboxes' },
          odd: { widget: 'slider' },
          bad: 'x',
        },
      }),
    ).toEqual({
      notes: { 'ui:widget': 'TextareaWidget', 'ui:placeholder': 'More?' },
      room: { 'ui:widget': 'RadioWidget' },
      size: { 'ui:widget': 'SelectWidget' },
      days: { 'ui:widget': 'CheckboxesWidget' },
      odd: {},
    })
  })

  it('keeps the unlisted fields after the ordered ones', () => {
    expect(toUiSchema({ order: ['b', 3, 'a'] })).toEqual({ 'ui:order': ['b', 'a', '*'] })
  })

  it('recurses into sections', () => {
    expect(toUiSchema({ fields: { trip: { order: ['why'], fields: { why: { widget: 'textarea' } } } } })).toEqual({
      trip: { 'ui:order': ['why', '*'], why: { 'ui:widget': 'TextareaWidget' } },
    })
  })

  it('recurses into the items of a repeated group', () => {
    expect(toUiSchema({ fields: { guests: { items: { fields: { notes: { widget: 'textarea' } } } } } })).toEqual({
      guests: { items: { notes: { 'ui:widget': 'TextareaWidget' } } },
    })
  })
})
