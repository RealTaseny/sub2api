<template>
  <div class="flex min-h-screen flex-col bg-gray-50 dark:bg-dark-950">
    <PublicHeader setup />
    <main class="flex flex-1 items-center justify-center px-4 py-6 sm:px-8 sm:py-10">
      <div class="card grid w-full max-w-[1064px] overflow-hidden lg:min-h-[616px] lg:grid-cols-[340px_minmax(0,1fr)]">
        <aside class="flex min-w-0 flex-col border-b border-gray-200 bg-gray-50 p-5 sm:p-9 lg:border-b-0 lg:border-r dark:border-dark-700 dark:bg-dark-900">
          <h1 class="text-xl font-semibold tracking-tight sm:text-[26px] sm:leading-9">{{ t('setup.title') }}</h1>
          <p class="mt-2 text-sm leading-[22px] text-gray-600 dark:text-dark-300">{{ t('setup.description') }}</p>
          <ol class="mt-6 flex items-center justify-between gap-1.5 lg:mt-9 lg:grid lg:grid-cols-1">
            <li
              v-for="(step, index) in steps"
              :key="step.id"
              class="flex min-h-10 min-w-0 items-center gap-3 rounded-[9px] px-2 text-[15px] font-medium lg:min-h-[46px] lg:w-full lg:px-3"
              :aria-current="currentStep === index ? 'step' : undefined"
              :class="currentStep === index ? 'bg-primary-600 text-white dark:bg-white dark:text-gray-900' : 'text-gray-700 dark:text-dark-200'"
            >
              <span
                class="flex h-6 w-6 shrink-0 items-center justify-center rounded-full text-[13px]"
                :class="[
                  currentStep === index && 'bg-white text-gray-900 dark:bg-gray-900 dark:text-white',
                  currentStep > index && 'text-primary-600 dark:text-primary-300',
                  currentStep < index && 'bg-gray-200 dark:bg-dark-700'
                ]"
              >
                <Icon v-if="currentStep > index" name="check" size="sm" :stroke-width="2" />
                <span v-else>{{ index + 1 }}</span>
              </span>
              <span class="sr-only lg:not-sr-only">{{ step.title }}</span>
            </li>
          </ol>
          <img :src="lagoon" alt="" class="mx-auto mt-auto hidden aspect-[260/188] w-full max-w-[260px] rounded-[20px] object-cover shadow-card lg:block" />
        </aside>

        <section class="wizard-body flex min-w-0 flex-col p-5 sm:p-9 lg:p-11" aria-labelledby="step-title">
          <header aria-live="polite" class="mb-7">
            <h2 id="step-title" class="text-xl font-semibold tracking-[-.02em] sm:text-[26px] sm:leading-9">{{ steps[currentStep].title }}</h2>
            <p class="mt-2 text-[15px] leading-6 text-gray-500 dark:text-dark-300">{{ steps[currentStep].hint }}</p>
          </header>

          <fieldset v-if="currentStep === 0" :disabled="testingDb" class="grid min-w-0 gap-5 sm:grid-cols-2">
            <label>
              <span class="input-label">{{ t('setup.database.host') }}</span>
              <input v-model="formData.database.host" type="text" class="input" placeholder="localhost" />
            </label>
            <label>
              <span class="input-label">{{ t('setup.database.port') }}</span>
              <input v-model.number="formData.database.port" type="number" class="input" placeholder="5432" />
            </label>
            <label>
              <span class="input-label">{{ t('setup.database.username') }}</span>
              <input v-model="formData.database.user" type="text" class="input" placeholder="postgres" />
            </label>
            <label>
              <span class="input-label">{{ t('setup.database.password') }}</span>
              <input v-model="formData.database.password" type="password" class="input" :placeholder="t('setup.database.passwordPlaceholder')" />
            </label>
            <label>
              <span class="input-label">{{ t('setup.database.databaseName') }}</span>
              <input v-model="formData.database.dbname" type="text" class="input" placeholder="sub2api" />
            </label>
            <div>
              <label for="database-ssl" class="input-label">{{ t('setup.database.sslMode') }}</label>
              <Select
                id="database-ssl"
                v-model="formData.database.sslmode"
                :disabled="testingDb"
                :aria-label="t('setup.database.sslMode')"
                :options="[
                  { value: 'disable', label: t('setup.database.ssl.disable') },
                  { value: 'require', label: t('setup.database.ssl.require') },
                  { value: 'verify-ca', label: t('setup.database.ssl.verifyCa') },
                  { value: 'verify-full', label: t('setup.database.ssl.verifyFull') }
                ]"
              />
            </div>
            <button type="button" class="btn btn-secondary min-h-10 sm:col-span-2" @click="testDatabaseConnection">
              <LoadingSpinner v-if="testingDb" size="sm" />
              <Icon v-else-if="dbConnected" name="check" size="md" class="text-green-600" />
              {{ t(testingDb ? 'setup.status.testing' : dbConnected ? 'setup.status.success' : 'setup.status.testConnection') }}
            </button>
          </fieldset>

          <fieldset v-else-if="currentStep === 1" :disabled="testingRedis" class="grid min-w-0 gap-5 sm:grid-cols-2">
            <label>
              <span class="input-label">{{ t('setup.redis.host') }}</span>
              <input v-model="formData.redis.host" type="text" class="input" placeholder="localhost" />
            </label>
            <label>
              <span class="input-label">{{ t('setup.redis.port') }}</span>
              <input v-model.number="formData.redis.port" type="number" class="input" placeholder="6379" />
            </label>
            <label>
              <span class="input-label">{{ t('setup.redis.username') }}</span>
              <input v-model="formData.redis.username" type="text" class="input" :placeholder="t('setup.redis.usernamePlaceholder')" />
            </label>
            <label>
              <span class="input-label">{{ t('setup.redis.password') }}</span>
              <input v-model="formData.redis.password" type="password" class="input" :placeholder="t('setup.redis.passwordPlaceholder')" />
            </label>
            <label>
              <span class="input-label">{{ t('setup.redis.database') }}</span>
              <input v-model.number="formData.redis.db" type="number" class="input" placeholder="0" />
            </label>
            <div class="flex items-center justify-between gap-3">
              <div>
                <p id="tls-label" class="text-sm font-medium">{{ t('setup.redis.enableTls') }}</p>
                <p class="mt-1 text-xs text-gray-500 dark:text-dark-300">{{ t('setup.redis.enableTlsHint') }}</p>
              </div>
              <Toggle v-model="formData.redis.enable_tls" aria-labelledby="tls-label" />
            </div>
            <button type="button" class="btn btn-secondary min-h-10 sm:col-span-2" @click="testRedisConnection">
              <LoadingSpinner v-if="testingRedis" size="sm" />
              <Icon v-else-if="redisConnected" name="check" size="md" class="text-green-600" />
              {{ t(testingRedis ? 'setup.status.testing' : redisConnected ? 'setup.status.success' : 'setup.status.testConnection') }}
            </button>
          </fieldset>

          <div v-else-if="currentStep === 2" class="grid gap-5">
            <label>
              <span class="input-label">{{ t('setup.admin.email') }}</span>
              <input v-model="formData.admin.email" type="email" class="input" autocomplete="email" placeholder="admin@example.com" />
            </label>
            <label>
              <span class="input-label">{{ t('setup.admin.password') }}</span>
              <input v-model="formData.admin.password" type="password" class="input" autocomplete="new-password" :placeholder="t('setup.admin.passwordPlaceholder')" />
            </label>
            <label>
              <span class="input-label">{{ t('setup.admin.confirmPassword') }}</span>
              <input v-model="confirmPassword" type="password" class="input" autocomplete="new-password" :placeholder="t('setup.admin.confirmPasswordPlaceholder')" />
              <span v-if="confirmPassword && formData.admin.password !== confirmPassword" class="input-error-text block">{{ t('setup.admin.passwordMismatch') }}</span>
            </label>
          </div>

          <dl v-else class="divide-y divide-gray-200 rounded-xl bg-gray-50 px-5 [overflow-wrap:anywhere] dark:divide-dark-700 dark:bg-dark-900">
            <div class="py-5">
              <dt class="mb-2 text-sm text-gray-500 dark:text-dark-300">{{ t('setup.ready.database') }}</dt>
              <dd class="font-mono text-sm">{{ formData.database.user }}@{{ formData.database.host }}:{{ formData.database.port }}/{{ formData.database.dbname }}</dd>
            </div>
            <div class="py-5">
              <dt class="mb-2 text-sm text-gray-500 dark:text-dark-300">{{ t('setup.ready.redis') }}</dt>
              <dd class="font-mono text-sm">{{ formData.redis.host }}:{{ formData.redis.port }}</dd>
            </div>
            <div class="py-5">
              <dt class="mb-2 text-sm text-gray-500 dark:text-dark-300">{{ t('setup.ready.adminEmail') }}</dt>
              <dd>{{ formData.admin.email }}</dd>
            </div>
          </dl>

          <div v-if="errorMessage" role="alert" class="mt-6 flex items-start gap-3 rounded-xl bg-red-50 p-4 text-sm text-red-700 dark:bg-red-900/20 dark:text-red-300">
            <Icon name="exclamationCircle" class="shrink-0" />
            <p class="[overflow-wrap:anywhere]">{{ errorMessage }}</p>
          </div>
          <div v-if="installSuccess" role="status" class="mt-6 flex items-start gap-3 rounded-xl bg-gray-50 p-4 text-sm dark:bg-dark-900">
            <LoadingSpinner v-if="!serviceReady && !errorMessage" size="sm" />
            <Icon v-else name="checkCircle" class="shrink-0 text-green-600" />
            <div>
              <p class="font-medium">{{ t('setup.status.completed') }}</p>
              <p v-if="!errorMessage" class="mt-1">{{ t(serviceReady ? 'setup.status.redirecting' : 'setup.status.restarting') }}</p>
            </div>
          </div>

          <div v-else class="mt-auto pt-8">
            <div class="flex flex-wrap items-center justify-between gap-3 border-t border-gray-200 pt-[22px] dark:border-dark-700">
              <button v-if="currentStep > 0" type="button" class="btn btn-secondary" :disabled="installing || testingRedis" @click="currentStep--">
                <Icon name="chevronLeft" size="sm" />{{ t('common.back') }}
              </button>
              <button v-if="currentStep < 3" type="button" class="btn btn-primary ml-auto" :disabled="!canProceed" @click="nextStep">
                {{ t('common.next') }}<Icon name="chevronRight" size="sm" />
              </button>
              <button v-else type="button" class="btn btn-primary ml-auto" :disabled="installing" @click="performInstall">
                <LoadingSpinner v-if="installing" size="sm" color="white" />
                {{ t(installing ? 'setup.status.installing' : 'setup.status.completeInstallation') }}
              </button>
            </div>
          </div>
        </section>
      </div>
    </main>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { testDatabase, testRedis, install, type InstallRequest } from '@/api/setup'
import { buildGatewayUrl } from '@/api/client'
import lagoon from '@/assets/entry/lagoon.webp'
import PublicHeader from '@/components/public/PublicHeader.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Select from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'

const { t } = useI18n()

const steps = computed(() => [
  { id: 'database', title: t('setup.database.title'), hint: t('setup.database.description') },
  { id: 'redis', title: t('setup.redis.title'), hint: t('setup.redis.description') },
  { id: 'admin', title: t('setup.admin.title'), hint: t('setup.admin.description') },
  { id: 'complete', title: t('setup.ready.title'), hint: t('setup.ready.description') }
])

const currentStep = ref(0)
const errorMessage = ref('')
const installSuccess = ref(false)

// Connection test states
const testingDb = ref(false)
const testingRedis = ref(false)
const dbConnected = ref(false)
const redisConnected = ref(false)
const installing = ref(false)
const confirmPassword = ref('')
const serviceReady = ref(false)

// Default server port
const getCurrentPort = (): number => {
  const port = window.location.port
  if (port) {
    return parseInt(port, 10)
  }

  return window.location.protocol === 'https:' ? 443 : 80
}

const formData = reactive<InstallRequest>({
  database: {
    host: 'localhost',
    port: 5432,
    user: 'postgres',
    password: '',
    dbname: 'sub2api',
    sslmode: 'disable'
  },
  redis: {
    host: 'localhost',
    port: 6379,
    username: '',
    password: '',
    db: 0,
    enable_tls: false
  },
  admin: {
    email: '',
    password: ''
  },
  server: {
    host: '0.0.0.0',
    port: getCurrentPort(), // Use current port from browser
    mode: 'release'
  }
})

// Connection status belongs to the exact values the operator tested.
watch(formData.database, () => { dbConnected.value = false })
watch(formData.redis, () => { redisConnected.value = false })
watch(currentStep, () => { errorMessage.value = '' })

const canProceed = computed(() => {
  switch (currentStep.value) {
    case 0:
      return dbConnected.value
    case 1:
      return redisConnected.value
    case 2:
      return (
        formData.admin.email &&
        formData.admin.password.length >= 8 &&
        formData.admin.password === confirmPassword.value
      )
    default:
      return true
  }
})

async function testDatabaseConnection() {
  testingDb.value = true
  errorMessage.value = ''
  dbConnected.value = false

  try {
    await testDatabase(formData.database)
    dbConnected.value = true
  } catch (error: unknown) {
    const err = error as { response?: { data?: { detail?: string; message?: string } }; message?: string }
    errorMessage.value =
      err.response?.data?.detail || err.response?.data?.message || err.message || t('entry.connectionFailed')
  } finally {
    testingDb.value = false
  }
}

async function testRedisConnection() {
  testingRedis.value = true
  errorMessage.value = ''
  redisConnected.value = false

  try {
    await testRedis(formData.redis)
    redisConnected.value = true
  } catch (error: unknown) {
    const err = error as { response?: { data?: { detail?: string; message?: string } }; message?: string }
    errorMessage.value =
      err.response?.data?.detail || err.response?.data?.message || err.message || t('entry.connectionFailed')
  } finally {
    testingRedis.value = false
  }
}

function nextStep() {
  if (canProceed.value) {
    errorMessage.value = ''
    currentStep.value++
  }
}

async function performInstall() {
  installing.value = true
  errorMessage.value = ''

  try {
    await install(formData)
    installSuccess.value = true
    // Start polling for service restart
    waitForServiceRestart()
  } catch (error: unknown) {
    const err = error as { response?: { data?: { detail?: string; message?: string } }; message?: string }
    errorMessage.value =
      err.response?.data?.detail || err.response?.data?.message || err.message || t('entry.installFailed')
  } finally {
    installing.value = false
  }
}

// Wait for service to restart and become available
async function waitForServiceRestart() {
  const maxAttempts = 60 // Increase to 60 attempts, ~60 seconds max
  const interval = 1000 // 1 second between attempts

  // Wait a moment for the service to start restarting
  await new Promise((resolve) => setTimeout(resolve, 3000))

  for (let attempt = 0; attempt < maxAttempts; attempt++) {
    try {
      // Use setup status endpoint as it tells us the real mode
      // Service might return 404 or connection refused while restarting
      const response = await fetch(buildGatewayUrl('/setup/status'), {
        method: 'GET',
        cache: 'no-store'
      })

      if (response.ok) {
        const data = await response.json()
        // If needs_setup is false, service has restarted in normal mode
        if (data.data && !data.data.needs_setup) {
          serviceReady.value = true
          // Redirect to login page after a short delay
          setTimeout(() => {
            window.location.href = '/login'
          }, 1500)
          return
        }
      }
    } catch {
      // Service not ready or network error during restart, continue polling
    }

    await new Promise((resolve) => setTimeout(resolve, interval))
  }

  // If we reach here, service didn't restart in time
  // Show a message to refresh manually
  errorMessage.value = t('setup.status.timeout')
}
</script>

<style scoped>
.wizard-body .input-label { @apply mb-2 text-sm; }
.wizard-body label { min-width: 0; }
</style>
