import { describe, expect, it } from 'vitest'

const views = import.meta.glob<string>('./**/*.vue', { query: '?raw', import: 'default', eager: true })

describe('date inputs', () => {
  it('limit the year, because browsers otherwise accept six digits', () => {
    const inputs = Object.entries(views).flatMap(([file, source]) =>
      [...source.matchAll(/<input\b(?:"[^"]*"|[^">])*>/g)]
        .filter(([tag]) => tag.includes('type="date"'))
        .map(([tag]) => ({ file, tag })))
    expect(inputs.length).toBeGreaterThan(100)
    expect(inputs.filter(({ tag }) => !/\smax=/.test(tag) || !/\smin=/.test(tag)).map(({ file }) => file)).toEqual([])
  })
})
