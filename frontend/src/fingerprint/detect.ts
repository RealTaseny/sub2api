import { apiClient } from "@/api/client";
import { loadReferences } from "./referenceCache";
import type { Detection } from "./scorer";
import type { Challenge, Output } from "./dubias/types";

export interface FingerprintDetection extends Detection {
  mappedModel: string;
}

export interface Observation {
  mapped_model: string;
  text: string;
  ttft_ms: number;
  output_tokens: number;
  duration_ms: number;
  tps: number;
}

export async function detect(
  id: number,
  model: string,
  challenges: Challenge[],
  signal: AbortSignal,
  onRound: (round: number, data: Observation) => void,
  references?: Awaited<ReturnType<typeof loadReferences>>,
): Promise<FingerprintDetection> {
  // A missing or corrupt reference bank should not consume upstream quota.
  const assets = references ?? await loadReferences(signal);
  signal.throwIfAborted();
  const observations = await Promise.all(
    challenges.map(async ({ prompt }, i) => {
      const { data } = await apiClient.post<Observation>(
        `/admin/accounts/${id}/test`,
        { model_id: model, prompt },
        { signal, timeout: 180000 },
      );
      signal.throwIfAborted();
      onRound(i, data);
      return data;
    }),
  );
  signal.throwIfAborted();
  const mappedModel = observations[0]?.mapped_model;
  if (!mappedModel || observations.some((o) => o.mapped_model !== mappedModel))
    throw new Error("MAPPING_CHANGED");
  const outputs: Output[] = observations.map(({ text }, i) => ({
    text,
    expected_count: challenges[i].expected_count,
  }));
  const worker = new Worker(
    new URL("./fingerprint.worker.ts", import.meta.url),
    { type: "module" },
  );
  let onAbort: () => void;
  try {
    return await new Promise<FingerprintDetection>((resolve, reject) => {
      onAbort = () => reject(signal.reason);
      signal.addEventListener("abort", onAbort, { once: true });
      worker.onerror = (event) => reject(new Error(event.message));
      worker.onmessage = ({ data }) =>
        data.error
          ? reject(new Error(data.error))
          : resolve({ ...data.detection, mappedModel });
      // A batch shares one verified bank. Transferring it would detach the
      // buffers after the first account, so let the worker clone it instead.
      worker.postMessage({ ...assets, outputs }, references ? [] : [assets.bank, assets.detector]);
    });
  } finally {
    signal.removeEventListener("abort", onAbort!);
    worker.terminate();
  }
}
