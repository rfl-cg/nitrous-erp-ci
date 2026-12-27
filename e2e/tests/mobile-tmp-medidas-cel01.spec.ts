import { execSync, spawn } from "node:child_process";
import { symlinkSync, writeFileSync, existsSync } from "node:fs";
import { resolve } from "node:path";
import { expect, test, type Page } from "@playwright/test";
import { cadastrarEmpresa, emailsUnicos, entrar, SENHA } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { assentar } from "./helpers/esperas";

// Temporário (CEL-01): primeiro carregamento no celular, base e branch na mesma máquina, alternados. Não vai para o branch.
const PORTA = 5199;
type Lida = { h1: number; alto: number; barra: number; tudo: number; fcp: number; longas: number; arquivos: number; bytes: number };

async function preparar(page: Page) {
  await page.addInitScript(() => {
    const marcas: Record<string, number> = {};
    const longas: number[] = [];
    Object.assign(window, { __marcas: marcas, __longas: longas });
    const alvos: Record<string, string> = { h1: "main h1", alto: "[data-testid=loja-atual]", barra: "[data-testid=menu-gaveta], .cs-base .cel-barra" };
    new MutationObserver(() => {
      for (const [k, sel] of Object.entries(alvos)) if (!(k in marcas) && document.querySelector(sel)) marcas[k] = Math.round(performance.now());
    }).observe(document, { childList: true, subtree: true });
    new PerformanceObserver((l) => l.getEntries().forEach((e) => longas.push(Math.round(e.duration)))).observe({ type: "longtask", buffered: true }); // roteiro:desempenho:ok medição temporária
  });
}

async function medir(page: Page, rota: string): Promise<Lida> {
  await page.goto(rota);
  await expect(page.locator("main h1").first()).toBeVisible();
  await page.waitForFunction(() => { const x = (window as unknown as { __marcas: Record<string, number> }).__marcas; return !!(x.h1 && x.alto && x.barra); });
  await assentar(page);
  return page.evaluate(() => {
    const w = window as unknown as { __marcas: Record<string, number>; __longas: number[] };
    const js = (performance.getEntriesByType("resource") as PerformanceResourceTiming[]).filter((r) => r.name.split("?")[0].endsWith(".js"));
    const { h1, alto, barra } = w.__marcas;
    return { h1, alto, barra, tudo: Math.max(h1, alto, barra), fcp: Math.round(performance.getEntriesByName("first-contentful-paint")[0]?.startTime ?? 0), longas: w.__longas.reduce((n, d) => n + d, 0), arquivos: js.length, bytes: js.reduce((n, r) => n + r.encodedBodySize, 0) };
  });
}

test("medidas", async ({ browser }, info) => {
  test.setTimeout(TEMPO.outro(900_000));
  const base = resolve(info.config.rootDir, "../../patches/zz-base");
  if (!existsSync(`${base}/node_modules`)) symlinkSync("../../apps/web/node_modules", `${base}/node_modules`);
  writeFileSync(`${base}/package.json`, '{"type":"module","private":true}');
  execSync("node node_modules/vite/bin/vite.js build", { cwd: base, stdio: "pipe" });
  const servidor = spawn("node", ["node_modules/vite/bin/vite.js", "preview", "--host", "127.0.0.1", "--port", String(PORTA), "--strictPort"], { cwd: base, env: { ...process.env, NITROUS_API_URL: process.env.E2E_API_URL }, stdio: "ignore" }); // roteiro:ambiente:ok medição temporária: sobe a base ao lado do branch
  try {
    await expect.poll(() => fetch(`http://127.0.0.1:${PORTA}/`).then((r) => r.status, () => 0)).toBe(200);
    const gerar = emailsUnicos("medidas", info);
    const email = gerar("admin");
    const paginas: { nome: string; page: Page }[] = [];
    for (const [nome, baseURL] of [["base", `http://127.0.0.1:${PORTA}`], ["branch", undefined]] as const) {
      const ctx = await contextoDoPerfil(browser, info, { baseURL });
      const page = await ctx.newPage();
      if (!paginas.length) {
        await cadastrarEmpresa(page, "Medidas da Casca", email, { nome: "Admin Medidas" });
        const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
        await page.request.post("/v1/lojas", { headers: { Authorization: `Bearer ${(await login.json()).access_token}` }, data: { nome: "Filial Medidas" } });
      }
      await entrar(page, email, { aguardarSaida: true });
      const cdp = await ctx.newCDPSession(page);
      await cdp.send("Network.enable");
      await cdp.send("Network.setCacheDisabled", { cacheDisabled: true });
      await cdp.send("Emulation.setCPUThrottlingRate", { rate: 4 }); // roteiro:desempenho:ok medição temporária, só a CPU
      await preparar(page);
      paginas.push({ nome, page });
    }
    for (const rota of ["/", "/vendas"]) {
      const lidas: Record<string, Lida[]> = { base: [], branch: [] };
      for (const { page } of paginas) await medir(page, rota);
      for (let i = 0; i < 15; i++) for (const { nome, page } of i % 2 ? [...paginas].reverse() : paginas) lidas[nome].push(await medir(page, rota));
      for (const nome of ["base", "branch"]) {
        const m = (k: keyof Lida) => lidas[nome].map((l) => l[k]).sort((x, y) => x - y)[7];
        console.log(`TEMPO|${nome}|${rota}|h1 ${m("h1")}|alto ${m("alto")}|barra ${m("barra")}|tudo ${m("tudo")}|fcp ${m("fcp")}|tarefas longas ${m("longas")}|${m("arquivos")} arquivos|${m("bytes")} bytes`);
      }
    }
  } finally {
    servidor.kill();
  }
});
