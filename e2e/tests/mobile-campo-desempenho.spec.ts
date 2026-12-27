// toque:ok mede só no perfil celular de propósito: orçamento de tempo de um aparelho de referência, que não vale para tablet nem para o desktop
import { expect, test, type BrowserContext, type CDPSession, type Page } from "@playwright/test";
import { emailUnico, cadastrarEmpresa, apiLogada, entrar } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";
import { limitarDispositivo, medirRolagem } from "./helpers/desempenho";
import { TEMPO } from "./helpers/tempos";
import { abrirPedidoDoCampo } from "./helpers/navegacao";

// VC-12 (vendas-campo.md §11): desempenho do Modo vendedor em celular fraco. Pesado e lento: só roda com E2E_PERF=1, no perfil `celular`,
// e precisa do BUILD de produção servido (vite preview) em E2E_PWA_URL, como o spec de offline (o service worker só existe nele).
//   E2E_PERF=1 E2E_PWA_URL=http://127.0.0.1:5298 npx playwright test tests/mobile-campo-desempenho.spec.ts --project=celular
// CPU 4× mais lenta + rede «Fast 3G» (CDP), com 3 mil itens em 12 grupos criados pela API no preparo (E2E_PERF_ITENS muda o volume).
// E2E_PERF_EMAIL reaproveita a empresa de uma rodada anterior (o e-mail sai no console), sem refazer o preparo.
// E2E_PERF_SO_PREPARO=1 só cria a empresa e os itens (para medir depois, mais de uma vez, com E2E_PERF_EMAIL).
// Os números medidos saem em JSON no console (VC12-PERF), para colar em vendas-campo.md §11.
const PWA = process.env.E2E_PWA_URL;
const ITENS = Number(process.env.E2E_PERF_ITENS ?? 3000);
const GRUPOS = 12;
// PNG de 1×1 pixel: basta para a miniatura ser gerada pelo servidor
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64");

// Orçamentos de regressão: o medido hoje com folga para o ruído do Edge no Windows (vendas-campo.md §11 traz antes e depois); a meta-alvo está em cada linha.
const META = {
  frioMs: 11_000, // cache e IndexedDB vazios: da navegação à primeira linha de produto (meta-alvo 6 s; o `vite preview` fala HTTP/1.1, com HTTP/2 em produção a fila de chunks some)
  mornoMs: 7000, // com o service worker e o catálogo no aparelho (meta-alvo 2 s)
  tarefaLongaMs: 400, // maior tarefa longa durante a rolagem (meta-alvo 250)
  quadrosLentosPct: 40, // % de quadros acima de 50 ms na rolagem (meta-alvo 15)
  buscaMs: 3000, // da última tecla ao resultado na tela (meta-alvo 400 ms)
  adicionarMs: 200, // do toque no «+» ao passo do carrinho na tela (meta-alvo 100 ms)
  passoMs: 3000, // transição entre os passos do pedido (meta-alvo 1 s)
  offlineMs: 6500, // recarregar sem sinal até a primeira linha (meta-alvo 3 s)
};

/** Diagnóstico (E2E_PERF_DIAG): o que a página carregou até agora, em ordem, e as tarefas longas. */
const recursos = (page: Page) =>
  page.evaluate(() => [
    ...performance.getEntriesByType("resource").map((e) => `${Math.round(e.startTime)}+${Math.round(e.duration)} ${(e as PerformanceResourceTiming).transferSize}B ${e.name.replace(/^https?:..[^/]+/, "").slice(0, 80)}`),
    ...performance.getEntriesByType("longtask").map((e) => `${Math.round(e.startTime)}+${Math.round(e.duration)} LONGTASK`),
  ].sort((a, b) => parseInt(a) - parseInt(b)).filter((l) => !l.includes("/campo/foto/")));

/** Diagnóstico (E2E_PERF_DIAG): perfil de CPU de um trecho; devolve as funções com mais tempo próprio. */
async function perfilCpu(cdp: CDPSession, trecho: () => Promise<void>) {
  await cdp.send("Profiler.enable");
  await cdp.send("Profiler.start");
  await trecho();
  const { profile } = (await cdp.send("Profiler.stop")) as unknown as { profile: { nodes: Array<{ id: number; callFrame: { functionName: string; url: string; lineNumber: number } }>; samples: number[]; timeDeltas: number[] } };
  const porId = new Map(profile.nodes.map((n) => [n.id, n]));
  const soma = new Map<string, number>();
  profile.samples.forEach((id, i) => {
    const f = porId.get(id)!.callFrame;
    const k = `${f.functionName || "(anon)"} ${f.url.replace(/^https?:..[^/]+/, "")}:${f.lineNumber}`;
    soma.set(k, (soma.get(k) ?? 0) + (profile.timeDeltas[i] ?? 0) / 1000);
  });
  return [...soma.entries()].sort((a, b) => b[1] - a[1]).slice(0, 14).map(([k, ms]) => `${Math.round(ms)}ms ${k}`);
}

/** Tempo, no relógio da página, entre `acao` e o instante em que `pronto` vira verdadeiro (medido por quadro, sem o ruído do Playwright). */
const medir = (page: Page, acao: string, pronto: string) =>
  page.evaluate(
    ([a, p]) =>
      new Promise<number>((res) => {
        const t0 = performance.now();
        new Function(a)();
        const ok = new Function(`return (${p})`) as () => boolean;
        const tick = () => (ok() ? res(performance.now() - t0) : requestAnimationFrame(tick));
        requestAnimationFrame(tick);
        setTimeout(() => res(-1), 20_000);
      }),
    [acao, pronto] as const,
  );

test("Modo vendedor com 3 mil itens em celular fraco (CPU 4× + Fast 3G) respeita as metas", async ({ browser }, info) => {
  test.skip(!process.env.E2E_PERF, "pesado: rode com E2E_PERF=1");
  test.skip(!PWA, "defina E2E_PWA_URL (build de produção servido por vite preview)");
  test.skip(info.project.name !== "celular", "mede só no perfil celular");
  test.setTimeout(TEMPO.outro(1_800_000));
  const resultado: Record<string, unknown> = { itens: ITENS };
  const prep = await contextoDoPerfil(browser, info, { baseURL: PWA });
  const pagePrep = await prep.newPage();
  let email = process.env.E2E_PERF_EMAIL ?? "";
  let estado: Awaited<ReturnType<BrowserContext["storageState"]>>;
  const cliente = "Cliente Perf Campo";
  try {
    // --- preparo (sem estrangulamento) ---
    if (!email) {
      email = emailUnico("perfcampo", info);
      await cadastrarEmpresa(pagePrep, "Desempenho VC12", email, { nome: "Admin VC12" });
      const { cabecalho: h, post } = await apiLogada(pagePrep.request, email);
      const lojaId = (await (await pagePrep.request.get("/v1/lojas", { headers: h })).json())[0].id;
      await post("/clientes", { tipo_pessoa: "PF", nome: cliente });
      const grupos: string[] = [];
      for (let g = 0; g < GRUPOS; g++) grupos.push((await post("/grupos-produtos", { nome: `Grupo perf ${String(g).padStart(2, "0")}` })).id);
      const comFoto: string[] = [];
      const lote = async (n: number, fn: (i: number) => Promise<unknown>) => {
        for (let i = 0; i < n; i += 10) await Promise.all(Array.from({ length: Math.min(10, n - i) }, (_, k) => fn(i + k)));
      };
      await lote(ITENS, async (i) => {
        const p = await post("/produtos", { nome: `Produto perf ${String(i).padStart(5, "0")} marca ${i % 7}`, custo: "10,00", grupo_id: grupos[i % GRUPOS], lojas: [{ loja_id: lojaId, atual: i % 5 === 0 ? "0" : "50" }] });
        if (i % 6 === 0 && comFoto.length < 400) comFoto.push(p.id);
      });
      await lote(comFoto.length, async (i) => {
        const f = await pagePrep.request.post(`/v1/produtos/${comFoto[i]}/fotos`, { headers: h, multipart: { arquivo: { name: "p.png", mimeType: "image/png", buffer: PNG } } });
        expect(f.ok(), await f.text()).toBeTruthy();
      });
    } else {
      await entrar(pagePrep, email, { aguardarSaida: true });
    }
    resultado.email = email;
    estado = await prep.storageState();
  } finally {
    await prep.close();
  }

  if (process.env.E2E_PERF_SO_PREPARO) {
    console.log("VC12-PERF-PREPARO " + email);
    return;
  }

  // --- 1. primeira abertura: aparelho novo (sem cache, sem service worker, sem IndexedDB), sessão já aberta ---
  const ctx = await contextoDoPerfil(browser, info, { baseURL: PWA, storageState: estado });
  const page = await ctx.newPage();
  try {
    const cdp = await limitarDispositivo(page);
    await cdp.send("Network.clearBrowserCache");
    const linhas = page.getByTestId("campo-produto");
    let t = Date.now();
    await page.goto("/campo", { waitUntil: "commit" });
    await expect(linhas.first()).toBeVisible({ timeout: 60_000 });
    resultado.frioMs = Date.now() - t;
    if (process.env.E2E_PERF_DIAG) console.log("VC12-DIAG frio", await recursos(page));
    resultado.frioFoto = await page.evaluate(() => performance.getEntriesByType("resource").filter((r) => r.name.includes("/campo/foto/")).length);
    // o catálogo sobe para o aparelho (IndexedDB) e o service worker assume
    t = Date.now();
    await expect(page.getByTestId("campo-atualizar")).toHaveAttribute("data-rede", "online", { timeout: 120_000 });
    await page.evaluate(() => navigator.serviceWorker.ready.then(() => true));
    await expect
      .poll(() => page.evaluate(() => new Promise<number>((ok) => { const o = indexedDB.open("nitrous-campo"); o.onerror = () => ok(-1); o.onsuccess = () => { const db = o.result; if (!db.objectStoreNames.contains("catalogo")) return ok(-1); const c = db.transaction("catalogo").objectStore("catalogo").count(); c.onsuccess = () => (db.close(), ok(c.result)); c.onerror = () => ok(-1); }; })), { timeout: 180_000, intervals: [1000] })
      .toBeGreaterThanOrEqual(ITENS);
    resultado.sincronizarMs = Date.now() - t;

    // --- 2. abertura com o aparelho já preparado (service worker + catálogo local) ---
    t = Date.now();
    const abrirMorno = async () => {
      await page.reload({ waitUntil: "commit" });
      await expect(linhas.first()).toBeVisible({ timeout: 60_000 });
    };
    if (process.env.E2E_PERF_DIAG) console.log("VC12-DIAG cpu-morno", await perfilCpu(cdp, abrirMorno));
    else await abrirMorno();
    resultado.mornoMs = Date.now() - t;
    if (process.env.E2E_PERF_DIAG) console.log("VC12-DIAG morno", await recursos(page));

    // --- 3. rolagem do catálogo: grupo aberto, «Mostrar mais» até a janela cheia ---
    for (let k = 0; k < 4; k++) {
      const mais = page.locator(".cp-mais-itens").first();
      if (!(await mais.isVisible().catch(() => false))) break;
      await mais.click();
      await page.waitForTimeout(400);
    }
    resultado.rolagem = await medirRolagem(page, { seletorLinhas: "[data-testid=campo-produto]" });
    await page.evaluate(() => scrollTo(0, 0));

    // --- 4. busca: digita e mede da última tecla ao resultado ---
    const caixa = page.getByRole("searchbox", { name: "Buscar produto" });
    await caixa.click();
    await page.evaluate(() => {
      const w = window as unknown as { __ev: number[] };
      w.__ev = [];
      new PerformanceObserver((l) => l.getEntries().forEach((e) => w.__ev.push(e.duration))).observe({ type: "event", durationThreshold: 16, buffered: false } as PerformanceObserverInit);
    });
    await page.evaluate(() => {
      const w = window as unknown as { __diag: string[] };
      w.__diag = [];
      const t0 = performance.now();
      new PerformanceObserver((l) => l.getEntries().forEach((e) => w.__diag.push(`${Math.round(e.startTime - t0)}+${Math.round(e.duration)} ${e.entryType} ${e.name.slice(-70)}`))).observe({ entryTypes: ["resource", "longtask"] });
    });
    await page.keyboard.type("produto perf 012", { delay: 40 });
    t = Date.now();
    await expect(page.getByTestId("campo-resumo")).toContainText(/\d+ resultados?/);
    await expect(linhas.first()).toBeVisible();
    resultado.buscaMs = Date.now() - t;
    if (process.env.E2E_PERF_DIAG) console.log("VC12-DIAG busca", (await page.evaluate(() => (window as unknown as { __diag: string[] }).__diag)));
    resultado.buscaEntradaMaxMs = Math.max(0, ...(await page.evaluate(() => (window as unknown as { __ev: number[] }).__ev)));
    const buscaAlvo = "Produto perf 00007";
    await caixa.fill("");
    await caixa.fill(buscaAlvo);
    await expect(linhas.filter({ hasText: buscaAlvo }).first()).toBeVisible();

    // --- 5. adicionar ao pedido: do toque no «+» ao stepper na linha ---
    const add = linhas.filter({ hasText: buscaAlvo }).first().getByRole("button", { name: /^Adicionar / });
    await expect(add).toBeEnabled();
    const nomeAdd = (await add.getAttribute("aria-label"))!.replace("Adicionar ", "");
    resultado.adicionarMs = await medir(
      page,
      `[...document.querySelectorAll('button')].find(b => b.getAttribute('aria-label') === ${JSON.stringify(`Adicionar ${nomeAdd}`)}).click()`,
      `!!document.querySelector('[aria-label=${JSON.stringify(`Mais ${nomeAdd}`)}]')`,
    );
    // um segundo item: de uma busca ampla, para medir também com uma lista longa na tela
    await caixa.fill("");
    await caixa.fill("marca 3");
    await expect(page.getByTestId("campo-resumo")).toContainText(/\d+ resultados?/);
    const add2 = linhas.first().getByRole("button", { name: /^Adicionar / });
    await expect(add2).toBeEnabled();
    const nome2 = (await add2.getAttribute("aria-label"))!.replace("Adicionar ", "");
    resultado.adicionarListaLongaMs = await medir(
      page,
      `[...document.querySelectorAll('button')].find(b => b.getAttribute('aria-label') === ${JSON.stringify(`Adicionar ${nome2}`)}).click()`,
      `!!document.querySelector('[aria-label=${JSON.stringify(`Mais ${nome2}`)}]')`,
    );

    // --- 6. passos do pedido: pedido → cliente → pagamento → revisar ---
    const passos: Record<string, number> = {};
    const cta = page.getByTestId("campo-passo-cta");
    t = Date.now();
    await abrirPedidoDoCampo(page);
    await expect(page.getByTestId("campo-linha").first()).toBeVisible();
    passos.catalogoParaPedido = Date.now() - t;
    t = Date.now();
    await cta.click();
    const folhaCliente = page.getByRole("dialog", { name: "Para quem é o pedido?" });
    await expect(folhaCliente.getByRole("option").first()).toBeVisible();
    passos.abrirCliente = Date.now() - t;
    await folhaCliente.getByRole("option", { name: new RegExp(cliente) }).click();
    t = Date.now();
    await page.getByTestId("campo-cliente-usar").click();
    await expect(folhaCliente).toHaveCount(0);
    await expect(page.getByTestId("campo-cliente-card")).toContainText(cliente);
    passos.usarCliente = Date.now() - t;
    t = Date.now();
    await page.getByTestId("campo-pagamento-card").click();
    const f = page.getByRole("dialog");
    await expect(f.getByTestId("campo-pag-confirmar")).toBeVisible();
    passos.abrirPagamento = Date.now() - t;
    t = Date.now();
    await f.getByTestId("campo-pag-confirmar").click();
    await expect(page.getByTestId("campo-passo-pagamento")).toHaveClass(/feito/);
    passos.confirmarPagamento = Date.now() - t;
    t = Date.now();
    await cta.click();
    await expect(page.getByRole("heading", { level: 1 })).toHaveText("Revisar pedido");
    await expect(page.getByTestId("campo-frase")).toBeVisible();
    passos.paraRevisar = Date.now() - t;
    resultado.passosMs = passos;

    // --- 7. recarregar sem sinal: casca do service worker + catálogo do IndexedDB ---
    await page.goto("/campo", { waitUntil: "commit" });
    await expect(linhas.first()).toBeVisible({ timeout: 60_000 });
    // sem sinal pelo CDP: o `setOffline` do contexto é desfeito pela emulação de rede da página
    await cdp.send("Network.emulateNetworkConditions", { offline: true, latency: 0, downloadThroughput: 0, uploadThroughput: 0 });
    t = Date.now();
    await page.reload({ waitUntil: "commit" });
    await expect(linhas.first()).toBeVisible({ timeout: 60_000 });
    resultado.offlineMs = Date.now() - t;
    if (process.env.E2E_PERF_DIAG) console.log("VC12-DIAG offline", await recursos(page));
    await cdp.send("Network.emulateNetworkConditions", { offline: false, latency: 0, downloadThroughput: -1, uploadThroughput: -1 });

    expect.soft(resultado.frioMs as number, "primeira abertura (frio)").toBeLessThan(META.frioMs);
    expect.soft(resultado.mornoMs as number, "abertura com o aparelho preparado").toBeLessThan(META.mornoMs);
    const r = resultado.rolagem as { maxTarefaLonga: number; lentosPct: number };
    expect.soft(r.maxTarefaLonga, "tarefa longa na rolagem do catálogo").toBeLessThan(META.tarefaLongaMs);
    expect.soft(r.lentosPct, "quadros lentos (%) na rolagem do catálogo").toBeLessThan(META.quadrosLentosPct);
    expect.soft(resultado.buscaMs as number, "da última tecla ao resultado").toBeLessThan(META.buscaMs);
    expect.soft(resultado.adicionarMs as number, "adicionar ao pedido").toBeLessThan(META.adicionarMs);
    expect.soft(resultado.adicionarListaLongaMs as number, "adicionar ao pedido com lista longa").toBeLessThan(META.adicionarMs);
    for (const [k, v] of Object.entries(passos)) expect.soft(v, `passo do pedido ${k}`).toBeLessThan(META.passoMs);
    expect.soft(resultado.offlineMs as number, "recarregar sem sinal").toBeLessThan(META.offlineMs);
  } finally {
    console.log("VC12-PERF " + JSON.stringify(resultado));
    await ctx.close();
  }
});
