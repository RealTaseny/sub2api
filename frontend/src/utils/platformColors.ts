export function platformBadgeClass(p: string): string {
  return p === 'openai' ? 'bg-green-500/10 text-green-700 border-green-500/30 dark:text-green-400' : 'bg-slate-500/10 text-slate-600 border-slate-500/30 dark:text-slate-400'
}

export function platformBadgeLightClass(p: string): string {
  return p === 'openai' ? 'bg-green-500/10 text-green-700 dark:bg-green-500/10 dark:text-green-300' : 'bg-slate-500/10 text-slate-600 border-slate-500/30 dark:text-slate-400'
}

export function platformBorderClass(p: string): string {
  return p === 'openai' ? 'border-green-500/20 dark:border-green-500/20' : 'border-gray-200 dark:border-dark-700'
}

export function platformBorderStrongClass(p: string): string {
  return p === 'openai' ? 'border-green-500/35 dark:border-green-500/30' : 'border-gray-300 dark:border-dark-600'
}

export function platformAccentColor(p: string): string {
  return p === 'openai' ? '#22c55e' : '#14b8a6'
}

export function platformAccentBarClass(p: string): string {
  return p === 'openai' ? 'bg-gradient-to-r from-emerald-400 to-emerald-500' : 'bg-gradient-to-r from-primary-400 to-primary-500'
}

export function platformTextClass(p: string): string {
  return p === 'openai' ? 'text-emerald-700 dark:text-emerald-400' : 'text-primary-700 dark:text-primary-400'
}

export function platformIconClass(p: string): string {
  return p === 'openai' ? 'text-emerald-500 dark:text-emerald-400' : 'text-primary-500 dark:text-primary-400'
}

export function platformButtonClass(p: string): string {
  return p === 'openai' ? 'bg-green-600 text-white hover:bg-green-700 active:bg-green-800 dark:bg-green-600/80 dark:hover:bg-green-600' : 'bg-primary-500 text-white hover:bg-primary-600 dark:bg-primary-600 dark:hover:bg-primary-500'
}

export function platformDiscountClass(p: string): string {
  return p === 'openai' ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300' : 'bg-red-100 text-red-700 dark:bg-red-900/40 dark:text-red-300'
}

export function platformGradientClass(p: string): string {
  return p === 'openai' ? 'from-emerald-500 to-emerald-600' : 'from-primary-500 to-primary-600'
}

export function platformGradientTextClass(p: string): string {
  return p === 'openai' ? 'text-emerald-100' : 'text-primary-100'
}

export function platformGradientSubtextClass(p: string): string {
  return p === 'openai' ? 'text-emerald-200' : 'text-primary-200'
}

export function platformLabel(platform: string): string {
  return platform === 'openai' ? 'OpenAI' : platform
}
