import { ref } from 'vue'
import type { AxiosProgressEvent } from 'axios'

type ProgressHandler = (event: AxiosProgressEvent) => void

/** Upload completion and server acceptance are distinct, especially for OAuth imports. */
export function useUploadProgress() {
  const percent = ref(0)
  async function transfer<T>(send: (update: ProgressHandler) => Promise<T>) {
    percent.value = 0
    let active = true
    try {
      const result = await send(({ progress }) => {
        if (active && progress !== undefined) {
          percent.value = Math.min(100, Math.floor(progress * 100))
        }
      })
      percent.value = 100
      return result
    } catch (error) {
      percent.value = 0
      throw error
    } finally {
      active = false
    }
  }

  return { percent, transfer }
}
