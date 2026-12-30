import { defineConfig, loadEnv, Plugin } from 'vite'
import vue from '@vitejs/plugin-vue'
import checker from 'vite-plugin-checker'
import { resolve } from 'path'

import { injectPublicConfig } from './src/utils/devBranding'

/**
 * Vite 插件：开发模式下注入公开配置到 index.html
 * 与生产模式的后端注入行为保持一致，消除闪烁
 */
function injectPublicSettings(backendUrl: string): Plugin {
  return {
    name: 'inject-public-settings',
    apply: 'serve',
    transformIndexHtml: {
      order: 'pre',
      async handler(html) {
        try {
          const response = await fetch(`${backendUrl}/api/v1/settings/public`, {
            signal: AbortSignal.timeout(2000)
          })
          if (response.ok) {
            const data = await response.json()
            if (data.code === 0 && data.data) {
              return injectPublicConfig(html, data.data)
            }
          }
        } catch (e) {
          console.warn('[vite] 无法获取公开配置，将回退到 API 调用:', (e as Error).message)
        }
        return html
      }
    }
  }
}

export default defineConfig(({ mode }) => {
  // 加载环境变量
  const env = loadEnv(mode, process.cwd(), '')
  const backendUrl = env.VITE_DEV_PROXY_TARGET || 'http://localhost:8080'
  const devPort = Number(env.VITE_DEV_PORT || 3000)

  return {
    plugins: [
      vue(),
      checker({
        vueTsc: true
      }),
      injectPublicSettings(backendUrl)
    ],
    resolve: {
      alias: {
        '@': resolve(__dirname, 'src'),
        // 使用 vue-i18n 运行时版本，避免 CSP unsafe-eval 问题；
        // v10 起 JIT 编译恒开启，消息编译为 AST 对象而非 JS 代码，无需 unsafe-eval
        'vue-i18n': 'vue-i18n/dist/vue-i18n.runtime.esm-bundler.js'
      }
    },
    build: {
      outDir: '../backend/internal/web/dist',
      emptyOutDir: true,
      rollupOptions: {
        output: {
          manualChunks(id: string) {
            // Match package roots so scoped Vue components do not become part of Vue itself.
            if (/\/node_modules\/(?:vue|vue-router|pinia|@vue)\//.test(id)) return 'vendor-vue'
            if (id.includes('/@vueuse/')) return 'vendor-ui'
            if (id.includes('/xlsx/')) return 'vendor-xlsx'
            if (id.includes('/chart.js/') || id.includes('/vue-chartjs/')) return 'vendor-chart'
            if (id.includes('/vue-i18n/') || id.includes('/@intlify/')) return 'vendor-i18n'
            if (id.includes('/@stripe/stripe-js/')) return 'vendor-stripe'
            // Leave other packages to Rollup. Combining low-level dependencies and
            // UI components in one chunk creates a cycle during Vue initialization.
          }
        }
      }
    },
    server: {
      host: '0.0.0.0',
      port: devPort,
      proxy: {
        '/api': {
          target: backendUrl,
          ws: true,
          changeOrigin: true,
          configure(proxy) {
            // Preserve the address used by the admin browser for the WS
            // origin check, even if the dev target uses a different hostname.
            proxy.on('proxyReqWs', (upstream, request) => {
              if (request.headers.host) upstream.setHeader('Host', request.headers.host)
              upstream.removeHeader('X-Forwarded-Host')
            })
          }
        },
        '/v1': {
          target: backendUrl,
          changeOrigin: true
        },
        '/setup': {
          target: backendUrl,
          changeOrigin: true
        }
      }
    }
  }
})
