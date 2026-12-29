import { sanitizeUrl } from '@/utils/url'

// Keep the initial HTML icon and the app on the same revision, even in a warm browser.
export const DEFAULT_LOGO_URL = '/logo.svg?v=2'

export function updateFavicon(logoUrl: string): void {
  const src = sanitizeUrl(logoUrl || '', {
    allowRelative: true,
    allowDataUrl: true,
  }) || DEFAULT_LOGO_URL

  let link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')
  if (!link) {
    link = document.createElement('link')
    link.rel = 'icon'
    document.head.appendChild(link)
  }

  if (/\.svg(?:[?#]|$)/i.test(src) || /^data:image\/svg\+xml[;,]/i.test(src)) {
    link.type = 'image/svg+xml'
  } else {
    link.removeAttribute('type')
  }
  if (link.getAttribute('href') !== src) link.href = src
}
