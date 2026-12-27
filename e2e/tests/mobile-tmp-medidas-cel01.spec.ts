import { expect, test, type Page } from "@playwright/test";
import { cadastrarEmpresa, emailsUnicos, entrar, SENHA } from "./helpers/empresa";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { assentar, semEsqueleto } from "./helpers/esperas";

// Temporário (CEL-01): caixas da casca no computador e no tablet, e o primeiro carregamento no celular. Roda na base e no branch.
const SELETORES = ["header.top", "header.top .brand", "header.top .search", "header.top .lj-atual", "header.top .menu-btn", "header.top .top-right > *", "nav.dock", "nav.dock [data-mod]", "main.page", "main.page > *", ".page-head", "main h1", ".savebar", ".toolbar", "#gaveta", "#gaveta .gv-it", ".flyout", ".flyout a[role=menuitem]"];
const ROTAS = ["/", "/vendas", "/vendas/novo", "/cadastros/clientes", "/financeiro/contas-a-pagar", "/configuracoes/empresa", "/itens/produtos"];

async function caixas(page: Page, rotulo: string) {
  await semEsqueleto(page);
  await assentar(page);
  const linhas = await page.evaluate((sels) => sels.map((s) => `${s} = ${[...document.querySelectorAll(s)].map((e) => { const r = e.getBoundingClientRect(); return [r.x, r.y, r.width, r.height].map(Math.round).join(","); }).join(" ")}`), SELETORES);
  for (const l of linhas) console.log(`CAIXA|${rotulo}|${l}`);
}

test("medidas", async ({ browser }, info) => {
  test.setTimeout(TEMPO.outro(900_000));
  const gerar = emailsUnicos("medidas", info);
  const ctx = await contextoDoPerfil(browser, info);
  const page = await ctx.newPage();
  await cadastrarEmpresa(page, "Medidas da Casca", gerar("admin"), { nome: "Admin Medidas" });
  const email = gerar("admin");
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
  await page.request.post("/v1/lojas", { headers: h, data: { nome: "Filial Medidas" } });
  await entrar(page, email, { aguardarSaida: true });

  if (perfil(info).celular) {
    const cdp = await ctx.newCDPSession(page);
    await cdp.send("Network.enable");
    await cdp.send("Network.setCacheDisabled", { cacheDisabled: true });
    await cdp.send("Emulation.setCPUThrottlingRate", { rate: 4 }); // roteiro:desempenho:ok medição temporária, só a CPU
    // o instante em que cada peça aparece, anotado dentro da própria página (o poll do Playwright é grosso demais)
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
    for (const rota of ["/", "/vendas"]) {
      const lidas: { marcas: Record<string, number>; longas: number; pedacos: string; fcp: number }[] = [];
      for (let i = 0; i < 9; i++) {
        await page.goto(rota);
        await expect(page.locator("main h1").first()).toBeVisible();
        await page.waitForFunction(() => { const x = (window as unknown as { __marcas: Record<string, number> }).__marcas; return !!(x.h1 && x.alto && x.barra); });
        await assentar(page);
        lidas.push(await page.evaluate(() => {
          const w = window as unknown as { __marcas: Record<string, number>; __longas: number[] };
          const pedacos = (performance.getEntriesByType("resource") as PerformanceResourceTiming[])
            .filter((r) => /\/(index|Shell|CascaCelular|telas-app|PainelTela|Painel|Lista|comum)-[^/]*\.js$/.test(r.name))
            .map((r) => `${new URL(r.name).pathname.replace("/assets/", "").replace(/-[\w-]{8}\.js$/, "")}:${Math.round(r.startTime)}-${Math.round(r.responseEnd)}`)
            .join(" ");
          return { marcas: w.__marcas, longas: w.__longas.reduce((n, d) => n + d, 0), pedacos, fcp: Math.round(performance.getEntriesByName("first-contentful-paint")[0]?.startTime ?? 0) };
        }));
      }
      const mediana = (f: (l: (typeof lidas)[number]) => number) => lidas.map(f).sort((x, y) => x - y)[4];
      console.log(`TEMPO|${info.project.name}|${rota}|h1 ${mediana((l) => l.marcas.h1)}|alto ${mediana((l) => l.marcas.alto)}|barra ${mediana((l) => l.marcas.barra)}|tudo ${mediana((l) => Math.max(l.marcas.h1, l.marcas.alto, l.marcas.barra))}|fcp ${mediana((l) => l.fcp)}|tarefas longas ${mediana((l) => l.longas)}`);
      console.log(`PEDACOS|${info.project.name}|${rota}|${lidas[4].pedacos}`);
      const js = await page.evaluate(() => performance.getEntriesByType("resource").filter((r) => r.name.split("?")[0].endsWith(".js")).map((r) => [(r as PerformanceResourceTiming).encodedBodySize, new URL(r.name).pathname] as const));
      console.log(`JS|${info.project.name}|${rota}|${js.length} arquivos|${js.reduce((n, [t]) => n + t, 0)} bytes`);
    }
    return;
  }

  const janelas = !info.project.use.hasTouch ? [[1920, 1080], [1366, 768]] : [[page.viewportSize()!.width, page.viewportSize()!.height]];
  for (const [width, height] of janelas) {
    await page.setViewportSize({ width, height });
    for (const rota of ROTAS) {
      await page.goto(rota);
      await expect(page.locator("main h1").first()).toBeVisible();
      await caixas(page, `${width}|${rota}`);
    }
    await page.goto("/");
    await expect(page.locator("main h1").first()).toBeVisible();
    if (!info.project.use.hasTouch) await page.getByRole("button", { name: "Financeiro", exact: true }).hover();
    else {
      await page.getByTestId("menu-gaveta").click();
      await page.getByRole("button", { name: "Financeiro", exact: true }).click();
    }
    await caixas(page, `${width}|menu aberto`);
  }
  await ctx.close();
});
