/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{vue,js,ts,jsx,tsx}'],
  darkMode: 'class',
  theme: {
    extend: {
      colors: {
        primary: {
          50: '#e8f1ff',
          100: '#d8e9ff',
          200: '#b4d5ff',
          300: '#89bbff',
          400: '#609fff',
          500: '#3484f8',
          600: '#146eea',
          700: '#155fca',
          800: '#164da3',
          900: '#153e80',
          950: '#112a50'
        },
        gray: {
          50: '#f4f5f7',
          100: '#eff1f5',
          200: '#e5e8ee',
          300: '#d4d8e1',
          400: '#6a717e',
          500: '#636b78',
          600: '#434c5d',
          700: '#373c46',
          800: '#282c34',
          900: '#15161a',
          950: '#0b0d12'
        },
        // 辅助色 - 深蓝灰
        accent: {
          50: '#f8fafc',
          100: '#f1f5f9',
          200: '#e2e8f0',
          300: '#cbd5e1',
          400: '#94a3b8',
          500: '#64748b',
          600: '#475569',
          700: '#334155',
          800: '#1e293b',
          900: '#0f172a',
          950: '#020617'
        },
        dark: {
          50: '#fafafb',
          100: '#ecedef',
          200: '#d3d5da',
          300: '#bec1c9',
          400: '#a1a5ae',
          500: '#9599a2',
          600: '#41434b',
          700: '#303238',
          800: '#1c1d21',
          900: '#16171a',
          950: '#101114'
        }
      },
      // Resolve muted text against the current surface, leaving borders and fills unchanged.
      textColor: {
        gray: {
          400: 'rgb(var(--text-muted, 106 113 126) / <alpha-value>)',
          500: 'rgb(var(--text-secondary, 99 107 120) / <alpha-value>)'
        }
      },
      fontFamily: {
        sans: [
          'Geist Variable',
          'Noto Sans SC',
          'Noto Sans CJK SC',
          'PingFang SC',
          'Microsoft YaHei',
          'system-ui',
          'sans-serif'
        ],
        mono: ['IBM Plex Mono', 'ui-monospace', 'Menlo', 'Consolas', 'monospace']
      },
      boxShadow: {
        glass: '0 6px 24px rgba(0, 0, 0, 0.06)',
        'glass-sm': '0 3px 12px rgba(0, 0, 0, 0.04)',
        glow: '0 0 12px rgba(23, 24, 27, 0.10)',
        'glow-lg': '0 0 24px rgba(23, 24, 27, 0.12)',
        card: '0 1px 2px rgba(20,36,66,.04), 0 6px 16px rgba(20,36,66,.055)',
        control: '0 1px 2px rgba(20,36,66,.065), 0 3px 7px rgba(20,36,66,.05)',
        action: '0 1px 2px rgba(18,70,170,.12), 0 4px 10px rgba(33,120,247,.22)',
        'card-hover': '0 4px 16px rgba(23, 24, 27, 0.07)',
        'inner-glow': 'inset 0 1px 0 rgba(255, 255, 255, 0.1)'
      },
      animation: {
        'fade-in': 'fadeIn 0.3s ease-out',
        'slide-up': 'slideUp 0.3s ease-out',
        'slide-down': 'slideDown 0.3s ease-out',
        'slide-in-right': 'slideInRight 0.3s ease-out',
        'scale-in': 'scaleIn 0.2s ease-out',
        'pulse-slow': 'pulse 3s cubic-bezier(0.4, 0, 0.6, 1) infinite',
        shimmer: 'shimmer 2s linear infinite',
        glow: 'glow 2s ease-in-out infinite alternate'
      },
      keyframes: {
        fadeIn: {
          '0%': { opacity: '0' },
          '100%': { opacity: '1' }
        },
        slideUp: {
          '0%': { opacity: '0', transform: 'translateY(10px)' },
          '100%': { opacity: '1', transform: 'translateY(0)' }
        },
        slideDown: {
          '0%': { opacity: '0', transform: 'translateY(-10px)' },
          '100%': { opacity: '1', transform: 'translateY(0)' }
        },
        slideInRight: {
          '0%': { opacity: '0', transform: 'translateX(20px)' },
          '100%': { opacity: '1', transform: 'translateX(0)' }
        },
        scaleIn: {
          '0%': { opacity: '0', transform: 'scale(0.95)' },
          '100%': { opacity: '1', transform: 'scale(1)' }
        },
        shimmer: {
          '0%': { backgroundPosition: '-200% 0' },
          '100%': { backgroundPosition: '200% 0' }
        },
        glow: {
          '0%': { boxShadow: '0 0 20px rgba(23, 24, 27, 0.25)' },
          '100%': { boxShadow: '0 0 30px rgba(23, 24, 27, 0.4)' }
        }
      },
      backdropBlur: {
        xs: '2px'
      },
      borderRadius: {
        '4xl': '2rem'
      }
    }
  },
  plugins: []
}
