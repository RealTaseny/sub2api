import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { beforeEach, describe, expect, it } from 'vitest'
import { DEFAULT_LOGO_URL, updateFavicon } from '@/utils/branding'

describe('updateFavicon', () => {
  beforeEach(() => {
    document.head.innerHTML = `<link rel="icon" type="image/svg+xml" href="${DEFAULT_LOGO_URL}">`
  })

  it('matches the icon used before the app mounts', () => {
    const indexPath = resolve(dirname(fileURLToPath(import.meta.url)), '../../../index.html')
    const index = readFileSync(indexPath, 'utf8')
    const page = new DOMParser().parseFromString(index, 'text/html')
    expect(page.querySelector('link[rel="icon"]')?.getAttribute('href')).toBe(DEFAULT_LOGO_URL)
  })

  it('replaces the default favicon with the configured logo', () => {
    updateFavicon('https://example.com/custom-logo.png')

    const link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')
    expect(link?.href).toBe('https://example.com/custom-logo.png')
    expect(link?.hasAttribute('type')).toBe(false)
  })

  it('restores the default SVG after the site logo is cleared', () => {
    updateFavicon('/custom.png')
    updateFavicon('')
    const link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')
    expect(link?.getAttribute('href')).toBe(DEFAULT_LOGO_URL)
    expect(link?.type).toBe('image/svg+xml')
    expect(document.querySelectorAll('link[rel="icon"]')).toHaveLength(1)
  })

  it('ignores unsafe logo URLs', () => {
    updateFavicon('javascript:alert(1)')

    const link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')
    expect(link?.getAttribute('href')).toBe(DEFAULT_LOGO_URL)
  })
})
