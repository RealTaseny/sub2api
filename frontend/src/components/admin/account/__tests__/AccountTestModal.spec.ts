import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Account } from "@/types";
import type {
  FingerprintDetection as Detection,
  Observation,
} from "@/fingerprint/detect";
import type { Challenge } from "@/fingerprint/dubias/types";
import AccountTestModal from "../AccountTestModal.vue";

const { get, put, detect } = vi.hoisted(() => ({
  get: vi.fn(),
  put: vi.fn(),
  detect: vi.fn(),
}));
vi.mock("@/api/client", () => ({ apiClient: { get, put } }));
vi.mock("@/fingerprint/detect", () => ({ detect }));
vi.mock("@number-flow/vue", () => ({
  default: { props: ["value"], template: "<span>{{value}}%</span>" },
}));
vi.mock("vue-i18n", () => ({
  useI18n: () => ({
    t: (key: string, params?: { actual?: number }) =>
      params?.actual ? key + "-" + params.actual : key,
  }),
}));

const account = {
  id: 45,
  name: "probe",
  status: "active",
  schedulable: true,
  credentials: { siwc_state: "ready", model_mapping: { alias: "gpt-6-astra" } },
} as unknown as Account;
const observation: Observation = {
  mapped_model: "gpt-6-astra",
  text: "5 ".repeat(300),
  ttft_ms: 76,
  output_tokens: 700,
  duration_ms: 2000,
  tps: 31,
};
const success: Detection = {
  mappedModel: "gpt-6-astra",
  counts: [300, 300, 300],
  rerankReady: true,
  decision: "ranked",
  ranking: [
    { model: "gpt-6-astra", score: 83.2 },
    { model: "other", score: 16.8 },
  ],
};
type Round = (i: number, data: Observation) => void;
function render() {
  return mount(AccountTestModal, {
    props: { show: true, account },
    global: {
      stubs: {
        BaseDialog: { template: '<div><slot/><slot name="footer"/></div>' },
        Select: true,
        Icon: true,
      },
    },
  });
}

beforeEach(() => {
  vi.resetAllMocks();
  get.mockResolvedValue({ data: [{ id: "alias" }] });
  put.mockResolvedValue({});
});

afterEach(() => vi.unstubAllGlobals());

describe("Account fingerprint dialog", () => {
  it.each([
    ["INVALID_REFERENCE_CHECKSUM", "fingerprint.checksumFailed"],
    ["OpenAI returned HTTP 429", "OpenAI returned HTTP 429"],
  ])("shows the actual error on HTTP: %s", async (message, expected) => {
    vi.stubGlobal("crypto", { getRandomValues: crypto.getRandomValues.bind(crypto) });
    detect.mockRejectedValue(new Error(message));
    const wrapper = render();
    await flushPromises();
    await wrapper.get("button.btn-primary").trigger("click");
    await flushPromises();
    expect(wrapper.get("[role=alert]").text()).toBe(expected);
    expect(put).not.toHaveBeenCalled();
    wrapper.unmount();
  });
  it("aborts stale probes and resets all three counters when retrying", async () => {
    const requests: {
      round: Round;
      signal: AbortSignal;
      resolve: (result: Detection) => void;
      prompts: Challenge[];
    }[] = [];
    detect.mockImplementation(
      (
        _id: number,
        _model: string,
        prompts: Challenge[],
        signal: AbortSignal,
        round: Round,
      ) =>
        new Promise<Detection>((resolve) =>
          requests.push({ signal, round, resolve, prompts }),
        ),
    );
    const wrapper = render();
    await flushPromises();
    expect(get).toHaveBeenCalledWith(
      "/admin/accounts/45/models",
      expect.anything(),
    );
    const button = wrapper.get("button.btn-primary");
    await button.trigger("click");
    requests[0].round(0, observation);
    await flushPromises();
    expect(wrapper.text()).toContain("fingerprint.count-300");
    await button.trigger("click");
    expect(requests[0].signal.aborted).toBe(true);
    expect(requests[1].prompts).toHaveLength(3);
    expect(
      new Set(requests.flatMap((r) => r.prompts.map((p) => p.expected_count)))
        .size,
    ).toBe(6);
    requests[0].round(2, observation);
    requests[0].resolve(success);
    await flushPromises();
    expect(wrapper.text()).not.toContain("fingerprint.count-300");
    expect(wrapper.findAll("li")).toHaveLength(0);
    expect(put).not.toHaveBeenCalled();
    for (let i = 0; i < 3; i++) requests[1].round(i, observation);
    requests[1].resolve(success);
    await flushPromises();
    expect(wrapper.text()).toContain("76 ms");
    expect(wrapper.text()).toContain("31 t/s");
    expect(wrapper.text()).toContain("83.2%");
    expect(wrapper.text()).toContain("fingerprint.reranked");
    expect(put).toHaveBeenCalledTimes(1);
    expect(put).toHaveBeenCalledWith(
      "/admin/accounts/45/fingerprint-result",
      {
        model: "alias",
        result: "match",
        score: 83.2,
        top_model: "gpt-6-astra",
      },
      expect.anything(),
    );
    expect(wrapper.emitted("saved")).toHaveLength(1);
    await wrapper.setProps({ account: { ...account } });
    expect(wrapper.text()).toContain("83.2%");
    await button.trigger("click");
    expect(wrapper.text()).not.toContain("83.2%");
    expect(wrapper.text()).not.toContain("31 t/s");
    await wrapper.setProps({ show: false });
    expect(requests[2].signal.aborted).toBe(true);
    wrapper.unmount();
  });
  it.each([401, 429])(
    "has no state mutation after a rejected upstream probe (%i)",
    async (status) => {
      detect.mockRejectedValue(new Error("OpenAI returned HTTP " + status));
      const wrapper = render();
      await flushPromises();
      await wrapper.get("button.btn-primary").trigger("click");
      await flushPromises();
      expect(wrapper.get("[role=alert]").text()).toContain(String(status));
      expect(put).not.toHaveBeenCalled();
      expect(wrapper.emitted("saved")).toBeUndefined();
      expect(account).toMatchObject({ status: "active", schedulable: true });
      wrapper.unmount();
    },
  );
  it("reports a disabled WASM reranker and never stores an unranked target", async () => {
    detect.mockResolvedValue({
      ...success,
      rerankReady: false,
      ranking: [{ model: "other", score: 100 }],
    });
    const wrapper = render();
    await flushPromises();
    await wrapper.get("button.btn-primary").trigger("click");
    await flushPromises();
    expect(wrapper.text()).toContain("fingerprint.unlisted");
    expect(wrapper.text()).toContain("fingerprint.basic");
    expect(put).not.toHaveBeenCalled();
    wrapper.unmount();
  });
});
