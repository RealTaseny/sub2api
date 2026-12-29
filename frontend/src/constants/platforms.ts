import { listPlatforms } from './platformCatalog'

export type PlatformOption<T extends string = string> = {
  value: T
  label: string
}

export const CONCRETE_PLATFORM_OPTIONS = listPlatforms().map(spec => ({ value: spec.id, label: spec.display_name }))
export const GROUP_PLATFORM_OPTIONS = CONCRETE_PLATFORM_OPTIONS
