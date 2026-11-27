import { expect, it } from 'vitest'
import { mailtoHref, telHref } from './card'

it('links an address to mailto:, its @ readable', () => {
  expect(mailtoHref(' ada@example.test ')).toBe('mailto:ada@example.test')
})

it('never lets an address add headers to the message', () => {
  const href = mailtoHref('ada@example.test?bcc=eve@evil.test&subject=x#y')
  expect(href).toBe('mailto:ada@example.test%3Fbcc%3Deve@evil.test%26subject%3Dx%23y')
  expect(new URL(href).search).toBe('')
  expect(new URL(href).hash).toBe('')
})

it('keeps the digits of a phone number and its leading +', () => {
  expect(telHref('+44 20 7946 0000')).toBe('tel:+442079460000')
})
