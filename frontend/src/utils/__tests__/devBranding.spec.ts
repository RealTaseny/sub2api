import { expect, it } from 'vitest'
import { injectPublicConfig } from '../devBranding'

it('preserves settings as data when injecting the development HTML', () => {
  const config = { site_name: 'A $& </script> B', site_logo: '/brand/$&.svg' }
  const html = injectPublicConfig('<head><title>Demo</title><link rel="icon" /></head>', config)
  expect(html).toContain('A $&amp; &lt;/script&gt; B')
  expect(html).toContain('href="/brand/$&amp;.svg"')
  expect(html.match(/<\/script>/g)).toHaveLength(1)
  const json = html.split('window.__APP_CONFIG__=')[1].split(';</script>')[0]
  expect(JSON.parse(json)).toEqual(config)
})
