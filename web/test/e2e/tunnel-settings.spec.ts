import { createServer } from "node:http";
import type { AddressInfo } from "node:net";
import { revealSidebar } from "./fixtures";
import {
  mkdtemp,
  mkdir,
  readFile,
  rename,
  rm,
  stat,
  writeFile,
} from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test as base, expect } from "@playwright/test";
import { startE2EServer, type E2EServer } from "./server.mjs";

const token = "tunnel-e2e-root-token-abcdefghijklmnopqrstuvwxyz-123456789";
const secret = "cloudflare-fixture-credential-not-for-real-network";
const test = base.extend<{ tunnelServer: E2EServer }>({
  tunnelServer: async ({ request }, use) => {
    const root = await mkdtemp(join(tmpdir(), "webmux-fake-tunnel-"));
    const cloudflared = join(root, "cloudflared");
    await writeFile(
      cloudflared,
      `#!/bin/sh\necho 'INF | https://acceptance.trycloudflare.com |' >&2\necho 'INF Registered tunnel connection connIndex=0' >&2\nexec sleep 600\n`,
      { mode: 0o700 },
    );
    const server = await startE2EServer({
      token,
      tunnel: { cloudflared, enabled: true },
    });
    try {
      expect((await request.get(server.apiURL + "/api/health")).status()).toBe(
        200,
      );
      await use(server);
    } finally {
      await server.close();
      await rm(root, { recursive: true, force: true });
    }
  },
});

test.use({ extraHTTPHeaders: { Authorization: `Bearer ${token}` } });

test("configure, switch and stop tunnels without ending the PTY session", async ({
  page,
  request,
  tunnelServer: server,
}) => {
  const created = await request.post(server.apiURL + "/api/sessions", {
    data: {
      name: "Tunnel acceptance",
      cwd: server.workDir,
      cmd: ["/bin/sh", "-c", "printf TUNNEL_SESSION_ALIVE; sleep 600"],
    },
  });
  expect(created.status()).toBe(201);
  const session = (await created.json()).session;
  await page.goto(server.baseURL + `/settings#token=${token}`);
  await page.getByRole("link", { name: "管理公网访问", exact: true }).click();
  await expect(page.getByText("已就绪", { exact: true })).toBeVisible();
  await page.getByRole("tab", { name: "Named Tunnel", exact: true }).click();
  await page
    .getByLabel("公共主机名", { exact: true })
    .fill("terminal.example.com");
  await page.getByLabel("Cloudflare 隧道凭据", { exact: true }).fill(secret);
  await page.getByRole("button", { name: "保存并应用", exact: true }).click();
  await expect(
    page.getByLabel("Cloudflare 隧道凭据", { exact: true }),
  ).toHaveValue("");
  await expect(
    page.getByText("https://terminal.example.com", { exact: true }),
  ).toBeVisible();
  const read = await request.get(server.apiURL + "/api/tunnel");
  expect(await read.text()).not.toContain(secret);
  const stateFile = join(server.stateDir, "tunnel-settings.json");
  expect((await stat(stateFile)).mode & 0o777).toBe(0o600);
  expect(JSON.parse(await readFile(stateFile, "utf8")).token).toBe(secret);
  await page.getByLabel("公共主机名", { exact: true }).fill("new.example.com");
  await page.getByRole("button", { name: "保存并应用", exact: true }).click();
  await expect(
    page.getByText("https://new.example.com", { exact: true }),
  ).toBeVisible();
  expect(JSON.parse(await readFile(stateFile, "utf8")).token).toBe(secret);
  await page.getByRole("tab", { name: "Quick Tunnel", exact: true }).click();
  await page.getByRole("button", { name: "保存并应用", exact: true }).click();
  await expect(
    page.getByText("https://acceptance.trycloudflare.com", { exact: true }),
  ).toBeVisible();
  expect(JSON.parse(await readFile(stateFile, "utf8")).token ?? "").toBe("");
  await page.getByRole("button", { name: "关闭公网访问", exact: true }).click();
  await page
    .getByRole("alertdialog")
    .getByRole("button", { name: "取消", exact: true })
    .click();
  expect(
    (await (await request.get(server.apiURL + "/api/tunnel")).json()).enabled,
  ).toBe(true);
  await page.getByRole("button", { name: "关闭公网访问", exact: true }).click();
  await page
    .getByRole("alertdialog")
    .getByRole("button", { name: "确认", exact: true })
    .click();
  await expect(
    page.getByRole("button", { name: "启用公网访问", exact: true }),
  ).toBeEnabled();
  expect(
    (
      await (
        await request.get(server.apiURL + `/api/sessions/${session.id}`)
      ).json()
    ).status,
  ).not.toBe("exited");
  expect(
    await (
      await request.get(server.apiURL + `/api/sessions/${session.id}/buffer`)
    ).text(),
  ).toContain("TUNNEL_SESSION_ALIVE");
  expect(server.logs()).not.toContain(secret);
});

test("blocked clipboard exposes the address without moving public-access controls", async ({
  page,
  tunnelServer: server,
}) => {
  await page.addInitScript(() => {
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: {
        writeText: async () => {
          throw new Error("Clipboard denied");
        },
      },
    });
    document.execCommand = () => false;
  });
  await page.goto(server.baseURL + `/settings/tunnel#token=${token}`);
  const copy = page.getByRole("button", { name: "复制访问链接" });
  const disable = page.getByRole("button", { name: "关闭公网访问" });
  await expect(copy).toBeVisible();
  await copy.scrollIntoViewIfNeeded();
  const before = await disable.boundingBox();

  await copy.click();
  const fallback = page.getByRole("textbox", {
    name: "复制失败，请手动复制链接",
  });
  const address = "https://acceptance.trycloudflare.com";
  await expect(fallback).toBeFocused();
  await expect(fallback).toHaveValue(address);
  await expect(fallback).toHaveJSProperty("selectionEnd", address.length);
  expect(await disable.boundingBox()).toEqual(before);

  await page.evaluate(() => {
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: { writeText: async () => {} },
    });
  });
  await copy.click();
  await expect(page.getByRole("button", { name: "已复制" })).toBeVisible();
  await expect(fallback).toBeHidden();
  expect(await disable.boundingBox()).toEqual(before);
});

test("saved shutdown survives restart and corrupt storage cannot restore TOML exposure", async ({
  request,
  tunnelServer: server,
}) => {
  expect(
    (
      await request.put(server.apiURL + "/api/tunnel/enabled", {
        data: { enabled: false },
      })
    ).status(),
  ).toBe(202);
  await server.restart();
  expect(
    await (await request.get(server.apiURL + "/api/tunnel")).json(),
  ).toMatchObject({ enabled: false, state: "off", source: "web" });
  expect(
    (
      await request.put(server.apiURL + "/api/tunnel/enabled", {
        data: { enabled: true },
      })
    ).status(),
  ).toBe(202);
  await server.restart();
  await expect
    .poll(
      async () =>
        (await (await request.get(server.apiURL + "/api/tunnel")).json()).state,
    )
    .toBe("ready");
  await request.put(server.apiURL + "/api/tunnel/enabled", {
    data: { enabled: false },
  });
  await writeFile(
    join(server.stateDir, "tunnel-settings.json"),
    "{invalid JSON",
  );
  await server.restart();
  const current = await (
    await request.get(server.apiURL + "/api/tunnel")
  ).json();
  expect(current).toMatchObject({ enabled: false, storageAvailable: false });
  expect(current.state).not.toBe("ready");
  expect((await request.get(server.apiURL + "/api/health")).status()).toBe(200);
  expect(
    await readFile(join(server.stateDir, "tunnel-settings.json"), "utf8"),
  ).toBe("{invalid JSON");
});

test("disk write failure still closes public access from the webpage", async ({
  page,
  request,
  tunnelServer: server,
}) => {
  await request.put(server.apiURL + "/api/tunnel/enabled", {
    data: { enabled: true },
  });
  await expect
    .poll(
      async () =>
        (await (await request.get(server.apiURL + "/api/tunnel")).json()).state,
    )
    .toBe("ready");
  const stateFile = join(server.stateDir, "tunnel-settings.json");
  await rename(stateFile, stateFile + ".saved");
  await mkdir(stateFile);
  await page.goto(server.baseURL + `/settings/tunnel#token=${token}`);
  await page.getByRole("button", { name: "关闭公网访问", exact: true }).click();
  const response = page.waitForResponse(
    (r) =>
      r.url().endsWith("/api/tunnel/enabled") && r.request().method() === "PUT",
  );
  await page
    .getByRole("alertdialog")
    .getByRole("button", { name: "确认", exact: true })
    .click();
  const stopped = await response;
  expect(stopped.status()).toBe(503);
  expect(await stopped.json()).toMatchObject({ notPersisted: true });
  await expect(
    page.getByRole("button", { name: "启用公网访问", exact: true }),
  ).toBeVisible();
  expect(
    await (await request.get(server.apiURL + "/api/tunnel")).json(),
  ).toMatchObject({ enabled: false, state: "off" });
  expect(
    (
      await request.get(server.apiURL + "/api/health", {
        headers: { Host: "acceptance.trycloudflare.com" },
      })
    ).status(),
  ).toBe(403);
});

test("a forwarded port has an independent public preview", async ({
  page,
  request,
  tunnelServer: server,
}) => {
  const app = createServer((_req, res) => res.end("preview fixture"));
  await new Promise<void>((resolve) => app.listen(0, "127.0.0.1", resolve));
  try {
    const port = (app.address() as AddressInfo).port;
    const path = server.apiURL + `/api/forwards/${port}/preview`;
    expect(
      (await request.post(path, { headers: { Authorization: "" } })).status(),
    ).toBe(401);
    expect(
      (
        await request.delete(path, {
          headers: { Origin: "https://foreign.example" },
        })
      ).status(),
    ).toBe(403);
    expect(
      (
        await request.post(path, { data: { url: "https://foreign.example" } })
      ).status(),
    ).toBe(400);
    await page.goto(server.baseURL + `/#token=${token}`);
    await revealSidebar(page);
    await page.getByRole("button", { name: "端口转发", exact: true }).click();
    await page
      .getByRole("textbox", { name: "端口", exact: true })
      .fill(String(port));
    await page.getByRole("radio", { name: /Cloudflare 临时公网链接/ }).click();
    expect(
      await (await request.get(server.apiURL + "/api/forwards")).json(),
    ).toEqual([]);
    await page.getByRole("button", { name: "添加转发" }).click();
    const open = page.getByRole("link", { name: "打开公网预览" });
    await expect(open).toHaveAttribute(
      "href",
      "https://acceptance.trycloudflare.com",
    );
    const mainTunnel = server.apiURL + "/api/tunnel";
    await expect
      .poll(async () => (await (await request.get(mainTunnel)).json()).state)
      .toBe("ready");
    expect(
      (
        await request.put(mainTunnel + "/settings", {
          data: {
            mode: "named",
            hostname: "terminal.example.com",
            token: secret,
          },
        })
      ).ok(),
    ).toBe(true);
    await expect
      .poll(
        async () => (await (await request.get(mainTunnel)).json()).publicUrl,
      )
      .toBe("https://terminal.example.com");
    expect((await (await request.get(path)).json()).previewState).toBe(
      "running",
    );
    await page.getByRole("button", { name: "停止公网预览" }).click();
    await expect(open).toHaveCount(0);
    await expect(
      page.getByRole("button", { name: "重试公网预览" }),
    ).toBeVisible();
    expect((await (await request.get(mainTunnel)).json()).publicUrl).toBe(
      "https://terminal.example.com",
    );

    expect((await request.get(server.apiURL + "/api/forwards")).status()).toBe(
      200,
    );
  } finally {
    app.close();
  }
});
