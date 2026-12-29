<template>
  <BaseDialog
    :show="show"
    :title="t('fingerprint.title')"
    width="fingerprint"
    @close="close"
  >
    <div class="space-y-4 text-[13px] text-gray-700 dark:text-dark-200">
      <p
        class="flex flex-wrap gap-x-4 break-all text-gray-500 dark:text-dark-300"
      >
        <span>{{ account?.name }}</span><span>{{
          account?.credentials?.email
        }}</span>
      </p>
      <div class="flex flex-wrap items-end gap-3.5">
        <div class="min-w-0 flex-1 basis-[220px] sm:max-w-[434px]">
          <label for="fp-model" class="input-label">{{
            t("fingerprint.model")
          }}</label>
          <Select
            id="fp-model"
            v-model="model"
            :options="models"
            :loading="loading"
            :aria-label="t('fingerprint.model')"
            :placeholder="
              loading ? t('fingerprint.loading') : t('fingerprint.model')
            "
          />
        </div>
        <button
          type="button"
          class="btn btn-primary min-h-[38px] w-full sm:w-auto"
          :disabled="!model || loading"
          @click="start"
        >
          <Icon
            :name="started ? 'refresh' : 'chartBar'"
            size="sm"
          />
          {{ started ? t("fingerprint.retry") : t("fingerprint.start") }}
        </button>
      </div>

      <p
        v-if="error"
        role="alert"
        class="rounded-xl bg-red-50 p-3 text-red-700 dark:bg-red-950 dark:text-red-300"
      >
        {{ error }}
      </p>
      <p
        v-else-if="!started"
        class="rounded-xl bg-primary-50 p-4 leading-6 text-primary-800 dark:bg-primary-900/30 dark:text-primary-200"
      >
        {{ t("fingerprint.intro") }}
      </p>

      <section
        v-if="summary && summary.result !== 'invalid'"
        class="card flex flex-wrap items-center gap-3 p-4 sm:p-[18px]"
      >
        <div>
          <div class="font-medium text-gray-500 dark:text-dark-400">
            {{ t("fingerprint.match") }}
          </div>
          <div class="mt-1 flex flex-wrap items-center gap-2.5">
            <NumberFlow
              :value="summary.score"
              suffix="%"
              :format="{ maximumFractionDigits: 1 }"
              class="text-[34px] font-semibold leading-[1.35] tracking-tight text-gray-900 dark:text-white"
            />
            <span
              class="badge gap-1 whitespace-nowrap"
              :class="summary.result === 'match' ? 'badge-success' : 'badge-warning'"
            >
              <Icon
                :name="
                  summary.result === 'match' ? 'checkCircle' : 'infoCircle'
                "
                size="sm"
              />
              {{ t("fingerprint.result." + summary.result) }}
            </span>
          </div>
        </div>
        <dl class="grid min-w-0 flex-1 basis-[245px] grid-cols-3 gap-2 sm:ml-5">
          <div v-for="item in metrics" :key="item.label">
            <dt class="text-xs text-gray-500 dark:text-dark-400">
              {{ item.label }}
            </dt>
            <dd
              class="mt-2 text-[15px] font-medium tabular-nums text-gray-900 dark:text-white"
            >
              {{ item.value }}
            </dd>
          </div>
        </dl>
      </section>
      <p
        v-else-if="result"
        class="rounded-xl bg-amber-50 p-4 dark:bg-amber-950"
        role="status"
      >
        {{
          t(
            result.decision === "invalid"
              ? "fingerprint.invalid"
              : result.decision === "insufficient"
                ? "fingerprint.short"
                : "fingerprint.unlisted",
          )
        }}
      </p>
      <section
        v-if="result?.ranking.length"
        class="card p-4"
      >
        <div class="mb-2 flex flex-wrap items-center justify-between gap-2">
          <h4 class="text-sm font-semibold text-gray-900 dark:text-white">
            {{ t("fingerprint.topFive") }}
          </h4>
          <span
            class="text-xs"
            :class="
              result.rerankReady
                ? 'text-gray-500 dark:text-dark-400'
                : 'text-amber-700 dark:text-amber-400'
            "
          >
            {{
              t(
                result.rerankReady
                  ? "fingerprint.reranked"
                  : "fingerprint.basic",
              )
            }}
          </span>
        </div>
        <ol class="space-y-1.5">
          <li
            v-for="(row, i) in result.ranking.slice(0, 5)"
            :key="row.model"
            class="grid min-h-[30px] grid-cols-[1fr_0.65fr_54px] items-center gap-3 sm:grid-cols-[182px_1fr_66px]"
          >
            <div class="flex min-w-0 items-center gap-2">
              <span class="w-4 text-gray-500">{{ i + 1 }}</span>
              <span
                class="min-w-0 truncate"
                :class="{ 'font-medium text-primary-700 dark:text-primary-300': i === 0 }"
                :title="row.model"
                >{{ row.model }}</span
              >
            </div>
            <div
              class="h-[7px] overflow-hidden rounded-full bg-gray-50 dark:bg-dark-700"
              aria-hidden="true"
            >
              <div
                class="h-full rounded-full"
                :class="i ? 'bg-gray-200 dark:bg-dark-500' : 'bg-primary-600 dark:bg-primary-400'"
                :style="{ width: row.score + '%' }"
              ></div>
            </div>
            <span
              class="text-right text-[13px] font-medium tabular-nums text-gray-900 dark:text-white sm:text-left"
              >{{ row.score }}%</span
            >
          </li>
        </ol>
      </section>
      <section v-if="started" aria-live="polite">
        <h4 class="mb-3 text-sm font-medium text-gray-900 dark:text-white">
          {{ t("fingerprint.rounds") }}
        </h4>
        <div class="grid gap-3 sm:grid-cols-3">
          <div
            v-for="(round, i) in rounds"
            :key="round.id"
            class="grid grid-cols-[auto_minmax(0,1fr)] items-center gap-x-1.5 gap-y-2 rounded-[10px] bg-gray-50 p-3.5 dark:bg-dark-900/60"
          >
            <Icon
              v-if="round.count != null"
              :name="
                round.count >= minimumCount(round.expected_count)
                  ? 'checkCircle'
                  : 'exclamationCircle'
              "
              size="sm"
              :class="
                round.count >= minimumCount(round.expected_count)
                  ? 'text-primary-600 dark:text-primary-300'
                  : 'text-amber-700 dark:text-amber-300'
              "
            />
            <Icon
              v-else
              :name="busy ? 'refresh' : 'xCircle'"
              size="sm"
              :class="{ 'motion-safe:animate-spin': busy }"
            />
            <p class="font-medium text-gray-900 dark:text-white">
              {{ t("fingerprint.round", { n: i + 1 }) }}
            </p>
            <p class="col-span-2 text-[13px] text-gray-500 dark:text-dark-300">
              {{
                round.count == null
                  ? busy
                    ? t("fingerprint.pending")
                    : "—"
                  : t("fingerprint.count", {
                      actual: round.count,
                      expected: round.expected_count,
                    })
              }}
            </p>
          </div>
        </div>
        <p v-if="busy && rounds.every((r) => r.count != null)" class="mt-3">
          {{ t("fingerprint.ranking") }}
        </p>
      </section>
      <div class="space-y-1 text-[13px] leading-5 text-gray-500 dark:text-dark-300">
        <p>{{ t("fingerprint.disclaimer") }}</p>
        <p v-if="showSharedNotice">{{ t("fingerprint.shared") }}</p>
      </div>
    </div>
    <template #footer>
      <button
        v-if="busy"
        type="button"
        class="btn btn-secondary"
        @click="reset"
      >
        {{ t("fingerprint.cancel") }}
      </button>
      <button
        type="button"
        class="btn btn-secondary min-w-[98px]"
        @click="close"
      >
        {{ t("fingerprint.close") }}
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import NumberFlow from "@number-flow/vue";
import { apiClient } from "@/api/client";
import type { Account, OpenAIModel } from "@/types";
import BaseDialog from "@/components/common/BaseDialog.vue";
import Select from "@/components/common/Select.vue";
import { Icon } from "@/components/icons";
import {
  detect,
  type FingerprintDetection,
  type Observation,
} from "@/fingerprint/detect";
import { generateChallenges } from "@/fingerprint/prompts";
import { minimumCount, summarize, targetRank } from "@/fingerprint/scorer";
import { parseNumbers } from "@/fingerprint/dubias/fingerprint-core.js";

const props = defineProps<{ show: boolean; account: Account | null }>();
const emit = defineEmits<{ close: []; saved: [] }>();
const { t } = useI18n();
const model = ref("");
const models = ref<{ value: string; label: string }[]>([]);
const loading = ref(false);
const busy = ref(false);
const error = ref("");
const result = ref<FingerprintDetection>();
const rounds = ref<
  {
    id: string;
    expected_count: number;
    count?: number;
    ttft?: number;
    tps?: number;
  }[]
>([]);
const started = computed(() => rounds.value.length > 0);
const mapped = computed(() => result.value?.mappedModel ?? "");
const showSharedNotice = computed(() =>
  [model.value, mapped.value, ...(result.value?.ranking.slice(0, 5).map((r) => r.model) ?? [])]
    .some((id) => id.toLowerCase() === "gpt-6-astra" || id.toLowerCase() === "gpt-6.1-sol"),
);
const summary = computed(() =>
  result.value ? summarize(result.value, model.value, mapped.value) : null,
);
const metrics = computed(() => {
  const ranking = result.value?.ranking || [];
  const average = (key: "tps" | "ttft", unit: string) => {
    const values = rounds.value
      .map((row) => row[key])
      .filter((v): v is number => v != null && v > 0);
    return values.length
      ? Math.round(values.reduce((a, b) => a + b, 0) / values.length) +
          " " +
          unit
      : "—";
  };
  return [
    {
      label: t("fingerprint.rank"),
      value: targetRank(ranking, mapped.value) + " / " + ranking.length,
    },
    { label: t("fingerprint.ttft"), value: average("ttft", "ms") },
    { label: t("fingerprint.speed"), value: average("tps", "t/s") },
  ];
});
let active: AbortController | undefined;
let listing: AbortController | undefined;
let previousCounts: number[] = [];
function reset() {
  active?.abort();
  active = undefined;
  result.value = undefined;
  rounds.value = [];
  error.value = "";
  busy.value = false;
}
function close() {
  listing?.abort();
  reset();
  emit("close");
}
onBeforeUnmount(() => {
  listing?.abort();
  reset();
});
watch(model, reset, { flush: "sync" });
watch(
  [() => props.show, () => props.account?.id],
  async ([show, id], _, onCleanup) => {
    // A list refresh can replace the Account object while results are on screen.
    reset();
    models.value = [];
    model.value = "";
    if (!show || !id) return;
    const controller = new AbortController();
    listing = controller;
    onCleanup(() => controller.abort());
    loading.value = true;
    try {
      const { data } = await apiClient.get<OpenAIModel[]>(
        `/admin/accounts/${id}/models`,
        {
          signal: controller.signal,
        },
      );
      if (controller.signal.aborted) return;
      models.value = data.map(({ id }) => ({ label: id, value: id }));
      const last = props.account?.extra?.fingerprint_last_check?.model;
      if (last && data.some((row) => row.id === last)) model.value = last;
      else if (data.length === 1) model.value = data[0].id;
      if (!data.length) error.value = t("fingerprint.noModels");
    } catch {
      if (!controller.signal.aborted)
        error.value = t("fingerprint.modelFailed");
    } finally {
      if (!controller.signal.aborted) loading.value = false;
    }
  },
  { immediate: true },
);

async function start() {
  const id = props.account?.id;
  const target = model.value;
  if (!id || !target) return;
  reset();
  if (typeof globalThis.crypto?.getRandomValues !== "function") {
    error.value = t("fingerprint.randomUnavailable");
    return;
  }
  const controller = new AbortController();
  const signal = controller.signal;
  active = controller;
  busy.value = true;
  try {
    const challenges = generateChallenges(previousCounts);
    previousCounts = challenges.map((c) => c.expected_count);
    rounds.value = challenges.map(({ id, expected_count }) => ({
      id,
      expected_count,
    }));
    const detection = await detect(
      id,
      target,
      challenges,
      signal,
      (i: number, data: Observation) => {
        if (signal.aborted) return;
        Object.assign(rounds.value[i], {
          count: parseNumbers(data.text).length,
          ttft: data.ttft_ms,
          tps: data.tps,
        });
      },
    );
    if (signal.aborted) return;
    result.value = detection;
    const report = summary.value;
    if (report) {
      await apiClient.put(`/admin/accounts/${id}/fingerprint-result`, report, {
        signal,
      });
      if (!signal.aborted) emit("saved");
    }
  } catch (cause) {
    if (signal.aborted) return;
    const msg = (cause as { message?: string })?.message;
    if (msg === "INVALID_REFERENCE_CHECKSUM") {
      error.value = t("fingerprint.checksumFailed");
      controller.abort();
      return;
    }
    error.value = result.value
      ? t("fingerprint.saveFailed")
      : msg === "MAPPING_CHANGED"
        ? t("fingerprint.changed")
        : msg || t("fingerprint.failed");
    controller.abort();
  } finally {
    if (active === controller) busy.value = false;
  }
}
</script>
