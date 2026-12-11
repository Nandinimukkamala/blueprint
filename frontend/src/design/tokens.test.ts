import { readFileSync, readdirSync, statSync } from 'node:fs'
import { join } from 'node:path'

const srcDir = join(__dirname, '..')
const walk = (d: string): string[] => readdirSync(d).flatMap((n) => (statSync(join(d, n)).isDirectory() ? walk(join(d, n)) : [join(d, n)]))
const tokensPath = join(__dirname, 'tokens.css')
const files = Object.fromEntries(walk(srcDir).filter((f) => /\.(ts|tsx|css)$/.test(f) && !/\.test\./.test(f) && f !== tokensPath).map((f) => [f, readFileSync(f, 'utf8')]))
const tokens = readFileSync(tokensPath, 'utf8')

const lum = (hex: string) => {
  const c = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255).map((v) => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4))
  return 0.2126 * c[0]! + 0.7152 * c[1]! + 0.0722 * c[2]!
}
const ratio = (a: string, b: string) => { const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p); return (x! + 0.05) / (y! + 0.05) }
const tok = (n: string) => new RegExp(`--${n}:\\s*(#[0-9A-Fa-f]{6})`).exec(tokens)![1]!

describe('design tokens', () => {
  it('has no hex colours outside tokens.css', () => {
    const bad = Object.entries(files).filter(([, s]) => /#[0-9a-fA-F]{3,8}\b(?![\w-])/.test(s.replace(/&#\d+;/g, ''))).map(([f]) => f)
    expect(bad).toEqual([])
  })
  it.each([['ink', 'canvas'], ['slate', 'canvas'], ['slate', 'surface'], ['accent', 'surface'], ['assumed', 'surface'], ['danger', 'surface'],
    ['accent', 'accent-tint'], ['assumed', 'assumed-tint'], ['danger', 'danger-tint'], ['on-ink', 'ink'], ['on-ink', 'accent']])('%s on %s meets AA (4.5:1)', (fg, bg) => {
    expect(ratio(tok(fg), tok(bg))).toBeGreaterThanOrEqual(4.5)
  })
})

describe('dark theme tokens', () => {
  const dark = /\[data-theme='dark'\]\s*\{([^}]*)\}/.exec(tokens)![1]!
  const d = (n: string) => new RegExp(`--${n}:\\s*(#[0-9A-Fa-f]{6})`).exec(dark)![1]!
  it.each([['ink', 'canvas'], ['slate', 'canvas'], ['slate', 'surface'], ['accent', 'surface'], ['assumed', 'surface'], ['danger', 'surface'],
    ['accent', 'accent-tint'], ['assumed', 'assumed-tint'], ['danger', 'danger-tint'], ['on-ink', 'ink'], ['on-ink', 'accent'], ['ink', 'highlight']])('%s on %s meets AA in dark', (fg, bg) => {
    expect(ratio(d(fg), d(bg))).toBeGreaterThanOrEqual(4.5)
  })
})
