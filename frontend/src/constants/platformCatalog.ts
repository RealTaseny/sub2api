import type { AccountPlatform } from '@/types'
import builtinCatalog from './platformCatalog.builtin.json'

interface PlatformSpec {
  id: AccountPlatform
  display_name: string
  gateway: AccountPlatform
  litellm_provider: string
}

export const BUILTIN_PLATFORM_CATALOG = builtinCatalog as { platforms: PlatformSpec[] }

export function listPlatforms(): PlatformSpec[] {
  return BUILTIN_PLATFORM_CATALOG.platforms
}

export function listPlatformIds(): AccountPlatform[] {
  return listPlatforms().map(spec => spec.id)
}

export function getPlatformSpec(platform: string | null | undefined) {
  return listPlatforms().find(spec => spec.id === platform)
}

export function supportsPricingModelSync(platform: string | null | undefined): boolean {
  return !!getPlatformSpec(platform)?.litellm_provider
}
