import { afterEach, expect, test, vi } from "vite-plus/test";
import { page, userEvent } from "vite-plus/test/browser";
import { cleanup, render } from "vitest-browser-svelte/pure";
import TerminalNotices from "../../src/components/terminal/TerminalNotices.svelte";
import type { ListeningPort } from "../../src/contracts/schemas";
import { createTerminalDrafts } from "../../src/domains/terminal/terminal-draft.svelte";
import { body, forward, seedForwards, stubFetch } from "./forward-fixture";
import { forwards } from "../../src/domains/workspace/forwards.svelte";
import { seedSettings } from "./settings-fixture";
import { stopSettings } from "../../src/domains/settings/settings.svelte";
import * as forwardFeature from "../../src/features/terminal-forward";
import * as filesFeature from "../../src/features/terminal-files";

afterEach(async () => {
  try {
    await cleanup();
    await userEvent.cleanup();
  } finally {
    stopSettings();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  }
});

const terminal = {
  control: undefined,
  controlling: false,
  connection: "connected" as const,
  exitCode: null,
  error: "",
  claim: vi.fn(),
};

function notices(fields: Record<string, unknown> = {}) {
  return render(TerminalNotices, {
    terminal,
    features: { forward: forwardFeature, files: filesFeature },
    uploads: { progress: null, cancel: vi.fn() },
    draft: createTerminalDrafts().get("notice-test"),
    draftSaved: "",
    error: "",
    notice: "",
    showScratch: vi.fn(),
    dismissScratch: vi.fn(),
    remove: vi.fn(),
    leave: vi.fn(),
    ...fields,
  });
}

const ports = (...list: number[]): ListeningPort[] =>
  list.map((port) => ({ port, process: "node" }));
const prompt = (port: number) =>
  page.getByText(`检测到端口 ${port}（node）正在监听`);

test("dismissed terminal alerts stay hidden without suppressing later alerts", async () => {
  const view = await notices({
    terminal: { ...terminal, error: "History was discarded" },
  });
  const alert = page.getByRole("alert");
  const close = page.getByRole("button", { name: "关闭提示" });
  await expect.element(alert).toBeVisible();
  await close.click();
  await expect.element(alert).not.toBeInTheDocument();

  await view.rerender({ terminal: { ...terminal, error: "Connection lost" } });
  await expect.element(alert).toBeVisible();
  await userEvent.keyboard("{Tab}");
  await expect.element(close).toHaveFocus();
  await userEvent.keyboard("{Enter}");
  await expect.element(alert).not.toBeInTheDocument();

  await view.rerender({ terminal: { ...terminal, error: "" } });
  await view.rerender({
    terminal: { ...terminal, error: "History was discarded" },
  });
  await expect.element(alert).toBeVisible();
});

test("ports forwarded elsewhere are not prompted; the rest are, ascending", async () => {
  await notices({ session: "webwebwe", listening: ports(5173) });
  // Until the forward list is known, nothing is prompted.
  await expect.element(prompt(5173)).not.toBeInTheDocument();
  seedForwards([forward(5173)]);
  const view = await notices({
    session: "apiserve",
    listening: ports(9229, 3000),
  });
  await expect.element(prompt(3000)).toBeVisible();
  await expect.element(prompt(9229)).toBeVisible();
  await expect.element(prompt(5173)).not.toBeInTheDocument();
  const strips = page.getByText(/^检测到端口/).elements();
  expect(strips.map((strip) => strip.textContent)).toEqual([
    "检测到端口 3000（node）正在监听",
    "检测到端口 9229（node）正在监听",
  ]);
  // Forwarded from another device: the prompt goes away.
  seedForwards([forward(5173), forward(3000)]);
  await expect.element(prompt(3000)).not.toBeInTheDocument();
  await view.rerender({ listening: ports(9229) });
  await expect.element(prompt(9229)).toBeVisible();
});

test("an ignored port prompts again after it stops and restarts listening", async () => {
  seedForwards([]);
  // A session of its own: the ignore set outlives the rendered component.
  const view = await notices({ session: "ignoring", listening: ports(5173) });
  await expect.element(prompt(5173)).toBeVisible();
  await page.getByRole("button", { name: "忽略" }).click();
  await expect.element(prompt(5173)).not.toBeInTheDocument();
  // Still listening: still ignored.
  await view.rerender({ listening: ports(5173) });
  await expect.element(prompt(5173)).not.toBeInTheDocument();
  // Leaving the page and coming back: the remount starts before the session
  // info arrives, and that unknown state must not forget the ignored port.
  await cleanup();
  const remounted = await notices({ session: "ignoring" });
  await remounted.rerender({ listening: ports(5173) });
  await expect.element(prompt(5173)).not.toBeInTheDocument();

  await remounted.rerender({ listening: [] });
  await remounted.rerender({ listening: ports(5173) });
  await expect.element(prompt(5173)).toBeVisible();
});

test("a failed forward keeps the prompt and shows the server's reason", async () => {
  seedForwards([]);
  stubFetch(() =>
    Response.json({ error: "port already forwarded: 5173" }, { status: 409 }),
  );
  await notices({ session: "webwebwe", listening: ports(5173) });
  await page.getByRole("button", { name: "转发", exact: true }).click();
  await page.getByRole("button", { name: "添加转发" }).click();
  await expect
    .element(page.getByRole("alert"))
    .toHaveTextContent("转发失败：port already forwarded: 5173");
  await expect.element(prompt(5173)).toBeVisible();
});

test("forwarding announces the path until dismissed", async () => {
  seedForwards([]);
  const fetch = stubFetch(() =>
    Response.json(forward(5173, { session: "webwebwe", process: "node" }), {
      status: 201,
    }),
  );
  const write = vi
    .spyOn(navigator.clipboard, "writeText")
    .mockResolvedValue(undefined);
  await notices({ session: "webwebwe", listening: ports(5173) });
  await page.getByRole("button", { name: "转发", exact: true }).click();
  await page.getByRole("button", { name: "添加转发" }).click();
  const done = page.getByText("端口 5173 已转发到 /forward/5173/");
  await expect.element(done).toBeVisible();
  expect(body(fetch.mock.calls[0]![1])).toEqual({
    port: 5173,
    mode: "webmux",
    session: "webwebwe",
    process: "node",
  });
  await expect.element(prompt(5173)).not.toBeInTheDocument();
  await expect
    .element(page.getByRole("link", { name: "打开" }))
    .toHaveAttribute("href", "/forward/5173/");
  await page.getByRole("button", { name: "复制链接" }).click();
  expect(write).toHaveBeenCalledWith(`${location.origin}/forward/5173/`);
  await page.getByRole("button", { name: "知道了" }).click();
  await expect.element(done).not.toBeInTheDocument();
});

// A stand-in for the blank tab: the prompt touches only opener, location
// and close, so the rest of Window is irrelevant.
function blankTab() {
  const tab = { opener: window, location: { href: "" }, close: vi.fn() };
  const stand = tab as unknown as Window;
  return { tab, open: vi.spyOn(window, "open").mockReturnValue(stand) };
}

test("forward and open points a tab opened inside the click at the forward", async () => {
  seedForwards([]);
  const { tab, open } = blankTab();
  stubFetch(() => {
    // The tab already exists while the request is in flight.
    expect(open).toHaveBeenCalledWith("", "_blank");
    return Response.json(forward(5173), { status: 201 });
  });
  await notices({ session: "webwebwe", listening: ports(5173) });
  await page.getByRole("button", { name: "转发并打开" }).click();
  await page.getByRole("button", { name: "添加转发" }).click();
  await vi.waitFor(() =>
    expect(tab.location.href).toBe(`${location.origin}/forward/5173/`),
  );
  expect(tab.opener).toBeNull();
  expect(tab.close).not.toHaveBeenCalled();
});

test("a failed forward and open closes the blank tab", async () => {
  seedForwards([]);
  stubFetch(() => Response.json({ error: "boom" }, { status: 500 }));
  const { tab } = blankTab();
  await notices({ session: "webwebwe", listening: ports(5173) });
  await page.getByRole("button", { name: "转发并打开" }).click();
  await page.getByRole("button", { name: "添加转发" }).click();
  await vi.waitFor(() => expect(tab.close).toHaveBeenCalledOnce());
  expect(tab.location.href).toBe("");
  await expect
    .element(page.getByRole("alert"))
    .toHaveTextContent("转发失败：boom");
});

test("more than two ports collapse into one strip that opens the dialog", async () => {
  seedForwards([]);
  const showForwards = vi.fn();
  await notices({
    session: "webwebwe",
    listening: ports(9229, 3000, 6006, 5173),
    showForwards,
  });
  await expect.element(prompt(3000)).toBeVisible();
  await expect.element(prompt(5173)).toBeVisible();
  await expect.element(prompt(6006)).not.toBeInTheDocument();
  await expect.element(page.getByText("另有 2 个端口")).toBeVisible();
  await page.getByRole("button", { name: "查看全部" }).click();
  expect(showForwards).toHaveBeenCalledOnce();
});

test("a later lower port keeps displayed forwarding actions in their slots", async () => {
  seedForwards([]);
  const showForwards = vi.fn();
  const view = await notices({
    session: "late-port",
    listening: ports(5173, 9229),
    showForwards,
  });
  const first = page.getByRole("button", { name: "转发并打开" }).first();
  await expect.element(first).toBeVisible();
  const button = first.element() as HTMLButtonElement;
  button.focus();
  const bounds = button.getBoundingClientRect();

  await view.rerender({ listening: ports(3000, 5173, 9229) });
  await expect.element(page.getByText("另有 1 个端口")).toBeVisible();
  await expect.element(prompt(3000)).not.toBeInTheDocument();
  expect(first.element()).toBe(button);
  expect(button.getBoundingClientRect()).toEqual(bounds);
  await expect.element(first).toHaveFocus();
  await page.getByRole("button", { name: "查看全部" }).click();
  expect(showForwards).toHaveBeenCalledOnce();
});

test("ports from 30000 up are ignored by default and prompted when the setting is turned off", async () => {
  await seedSettings();
  seedForwards([]);
  await notices({
    session: "webwebwe",
    listening: ports(5173, 29999, 30000, 45000),
  });
  await expect.element(prompt(5173)).toBeVisible();
  await expect.element(prompt(29999)).toBeVisible();
  await expect.element(prompt(30000)).not.toBeInTheDocument();
  await expect.element(page.getByText(/^另有/)).not.toBeInTheDocument();

  await seedSettings({ ignoreHighPorts: false });
  await expect.element(page.getByText("另有 2 个端口")).toBeVisible();
});

test("disabled forwarding contributes no prompt or request for listening ports", async () => {
  seedForwards([]);
  const fetch = stubFetch(() => Response.json({}));
  await notices({ features: {}, session: "core-only", listening: ports(5173) });
  await expect.element(prompt(5173)).not.toBeInTheDocument();
  expect(fetch).not.toHaveBeenCalled();
});

test("suppresses the upload strip while the terminal viewport renders its floating progress card", async () => {
  const cancel = vi.fn();
  const uploads = {
    progress: {
      name: "demo.png",
      index: 1,
      total: 1,
      percent: 65,
      waiting: false,
    },
    cancel,
  };
  const view = await notices({ uploads, hideUploadProgress: true });
  const bar = page.getByRole("progressbar", { name: "文件上传进度" });
  await expect.element(bar).not.toBeInTheDocument();

  await view.rerender({ uploads, hideUploadProgress: false });
  await expect.element(bar).toBeVisible();
  await page.getByRole("button", { name: "取消", exact: true }).click();
  expect(cancel).toHaveBeenCalledOnce();
});

test("a public popup opens after registration, and cancelling makes no request", async () => {
  seedForwards([]);
  const { tab, open } = blankTab();
  const starting = forward(5173, {
    mode: "cloudflare",
    path: "",
    previewState: "starting",
  });
  const fetch = stubFetch(() => Response.json(starting, { status: 201 }));
  await notices({
    session: "webwebwe",
    listening: ports(5173),
    showForwards: vi.fn(),
  });
  const choose = page.getByRole("button", { name: "转发并打开" });
  await choose.click();
  await page.getByRole("radio", { name: /Cloudflare 临时公网链接/ }).click();
  await page.getByRole("button", { name: "取消", exact: true }).click();
  expect(fetch).not.toHaveBeenCalled();
  expect(open).not.toHaveBeenCalled();
  await choose.click();
  await expect
    .element(page.getByRole("radio", { name: /WebMux 转发/ }))
    .toHaveAttribute("aria-checked", "true");
  await page.getByRole("radio", { name: /Cloudflare 临时公网链接/ }).click();
  await page.getByRole("button", { name: "添加转发" }).click();
  await vi.waitFor(() => expect(fetch).toHaveBeenCalledOnce());
  expect(body(fetch.mock.calls[0]![1])).toMatchObject({
    mode: "cloudflare",
    port: 5173,
  });
  expect(tab.location.href).toBe("");
  const url = "https://test-app.trycloudflare.com";
  seedForwards([{ ...starting, previewState: "running", previewUrl: url }]);
  await vi.waitFor(() => expect(tab.location.href).toBe(url));
});

test("leaving during preview creation closes the pending tab", async () => {
  seedForwards([]);
  const { tab } = blankTab();
  const response = Promise.withResolvers<Response>();
  const fetch = stubFetch(() => response.promise);
  const showForwards = vi.fn();
  await notices({ session: "webwebwe", listening: ports(5173), showForwards });
  await page.getByRole("button", { name: "转发并打开" }).click();
  await page.getByRole("radio", { name: /Cloudflare 临时公网链接/ }).click();
  await page.getByRole("button", { name: "添加转发" }).click();
  await vi.waitFor(() => expect(fetch).toHaveBeenCalledOnce());
  await cleanup();
  expect(tab.close).toHaveBeenCalledOnce();
  response.resolve(Response.json(forward(5173, { mode: "cloudflare" })));
  await vi.waitFor(() => expect(forwards.list).toHaveLength(1));
  expect(showForwards).not.toHaveBeenCalled();
});
