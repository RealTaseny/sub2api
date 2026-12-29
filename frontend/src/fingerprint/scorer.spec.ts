import { afterEach, describe, expect, it, vi } from "vitest";
import { generateChallenges } from "./prompts";
import {
  minimumCount,
  percentages,
  prepareDetector,
  scoreOutputs,
  summarize,
  targetRank,
  type Detection,
} from "./scorer";
import { calibrateRanking, rankingTemperature } from "./dubias/shared-detector";
import * as wasm from "./dubias/rerank";
import type { Bank } from "./dubias/types";

const bank = {
  built_at: "test",
  models: ["a", "b", "c"].map((id) => ({ id, response_count: 5 })),
} as Bank;

function fixture() {
  const binding = {
    model_ids: ["a", "b", "c"],
    base_sha256: "base",
    reference_sha256: "refs",
  };
  const header = new TextEncoder().encode(
    JSON.stringify({
      schema: "shared-detector-v2",
      bank_built_at: "test",
      model_ids: binding.model_ids,
      response_counts: [5, 5, 5],
      rerank_version: 2,
      rerank: {},
      base_sha256: "base",
      source_reference_sha256: "refs",
      calibration: {
        schema: "shared-confidence-v2",
        method: "ranking-temperature",
        tau: 0.5,
        transition_tau: 1,
        binding,
      },
    }),
  );
  const bytes = new Uint8Array(Math.ceil((header.length + 4) / 4) * 4 + 4);
  new DataView(bytes.buffer).setUint32(0, header.length, true);
  bytes.set(header, 4);
  return bytes;
}

afterEach(() => {
  vi.restoreAllMocks();
});

describe("Dubias fingerprint", () => {
  it("draws distinct independent counts, includes both endpoints and renews every challenge", () => {
    const previous = generateChallenges();
    const counts = previous.map((c) => c.expected_count);
    const next = generateChallenges(counts);
    expect(
      new Set([...previous, ...next].map((c) => c.expected_count)).size,
    ).toBe(6);
    expect(new Set([...previous, ...next].map((c) => c.id)).size).toBe(6);
    for (const c of [...previous, ...next]) {
      expect(c.prompt).toContain(String(c.expected_count));
      expect(c.expected_count).toBeGreaterThanOrEqual(292);
      expect(c.expected_count).toBeLessThanOrEqual(332);
    }
    const excluded = Array.from({ length: 38 }, (_, i) => 294 + i);
    expect(
      generateChallenges(excluded)
        .map((c) => c.expected_count)
        .sort(),
    ).toEqual([292, 293, 332]);
    expect(() => generateChallenges([...excluded, 293])).toThrow(RangeError);
  });
  it("uses the exact 55% diagnostic bar and drops incomplete rankings", () => {
    expect([1, 292, 301, 332].map(minimumCount)).toEqual([80, 161, 166, 183]);
    const detector = prepareDetector(bank, fixture());
    const outputs = [292, 301, 332].map((expected_count) => ({
      expected_count,
      text: "7 ".repeat(minimumCount(expected_count) - 1),
    }));
    const result = scoreOutputs(outputs, bank, detector);
    expect(result).toMatchObject({
      decision: "insufficient",
      counts: [160, 165, 182],
      ranking: [],
    });
    expect(summarize(result, "a", "a")).toBeNull();
  });
  it("checks bank identities and uses a working WASM v2 kernel with a bound calibration", () => {
    const detector = prepareDetector(bank, fixture());
    expect(wasm.kernel().adjust_v2).toBeTypeOf("function");
    expect(rankingTemperature(detector)).toBe(1);
    expect(() =>
      prepareDetector({ ...bank, built_at: "other" }, fixture()),
    ).toThrow("Incompatible");
    const ranking = calibrateRanking([1.6, 1.5, 0.8], detector);
    expect(ranking).not.toBeNull();
    expect(percentages(ranking!).reduce((a, b) => a + b, 0)).toBeCloseTo(
      100,
      8,
    );
    expect(percentages([1 / 3, 1 / 3, 1 / 3])).toEqual([33.4, 33.3, 33.3]);
    expect(() => percentages([Number.NaN])).toThrow();
    expect(
      calibrateRanking([1, 2, 3], { ...detector, base_sha256: "other" }),
    ).toBeNull();
  });
  it("selects the base calibration when a custom CSP blocks compilation", () => {
    vi.spyOn(wasm, "kernel").mockImplementation(() => {
      throw new WebAssembly.CompileError("CSP");
    });
    const detector = prepareDetector(bank, fixture());
    expect(detector.rerank).toBeUndefined();
    expect(rankingTemperature(detector)).toBe(0.5);
    expect(scoreOutputs([], bank, detector).rerankReady).toBe(false);
    vi.mocked(wasm.kernel).mockImplementation(() => {
      throw new RangeError("Corrupt WASM");
    });
    expect(() => prepareDetector(bank, fixture())).toThrow("Corrupt WASM");
  });
  it("does not turn a missing model or a regular sequence into a low match score", () => {
    const ranked: Detection = {
      rerankReady: true,
      counts: [300, 299, 298],
      decision: "ranked",
      ranking: [
        { model: "gpt-6-astra", score: 81.6 },
        { model: "b", score: 9 },
        { model: "c", score: 6.4 },
        { model: "d", score: 3 },
      ],
    };
    expect(targetRank(ranked.ranking, "gpt-6.1-sol")).toBe(1);
    expect(summarize(ranked, "alias", "gpt-6-astra")).toMatchObject({
      model: "alias",
      result: "match",
      score: 81.6,
    });
    expect(summarize(ranked, "c", "c")?.result).toBe("close");
    expect(summarize(ranked, "d", "d")?.result).toBe("drift");
    expect(summarize(ranked, "unknown", "unknown")).toBeNull();
    expect(
      summarize({ ...ranked, decision: "invalid", ranking: [] }, "a", "a")
        ?.result,
    ).toBe("invalid");
  });
});
