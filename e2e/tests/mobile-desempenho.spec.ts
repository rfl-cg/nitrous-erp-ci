// toque:ok mede só no perfil celular de propósito: orçamento de tempo de um aparelho de referência, que não vale para tablet nem para o desktop
import { expect, test } from "@playwright/test";
import { apiLogada, emailUnico, cadastrarEmpresa } from "./helpers/empresa";
import { hoje as hojeBR } from "./datas";
import { assentar } from "./helpers/esperas";
import { contextoDoPerfil } from "./helpers/perfil";
import { limitarDispositivo, liberarDispositivo, medirRolagem } from "./helpers/desempenho";
import { TEMPO } from "./helpers/tempos";

// M-16 (mobile.md §3.9): desempenho em celular fraco. Pesado e lento: só roda com E2E_PERF=1, no perfil `celular`.
//   E2E_PERF=1 npx playwright test tests/mobile-desempenho.spec.ts --project=celular
// CPU 4× mais lenta + rede "Slow 4G" (CDP), com ~2,5 mil itens e ~1 mil vendas criados pela API no preparo.
// E2E_PERF_ITENS / E2E_PERF_VENDAS reduzem o volume (padrão 2500 / 1000). Os números medidos saem em JSON no console.
const ITENS = Number(process.env.E2E_PERF_ITENS ?? 2500);
const VENDAS = Number(process.env.E2E_PERF_VENDAS ?? 1000);

// Orçamentos (mobile.md §3.9), com o ruído do Edge no Windows incluído; as metas-alvo (3 s / 1,5 s / 200 ms) estão no doc e em PENDENCIAS.md.
const META = {
  cargaInicialMs: 4500, // da navegação ao título principal visível, com o cache frio
  rotaMs: 2500, // troca de tela no app (chunk já buscado em ocioso) até a lista ou o conteúdo prontos, com ~1 mil vendas e ~2,5 mil itens
  tarefaLongaMs: 250, // maior tarefa longa durante a rolagem
  quadrosLentosPct: 15, // % de quadros acima de 50 ms na rolagem
  entradaMs: 250, // maior latência de evento (keydown/input) ao digitar no formulário de venda
};

test("desempenho no celular fraco (CPU 4× + Slow 4G) respeita as metas", async ({ browser }, info) => {
  test.skip(!process.env.E2E_PERF, "pesado: rode com E2E_PERF=1");
  test.skip(info.project.name !== "celular", "mede só no perfil celular");
  test.setTimeout(TEMPO.outro(900_000));
  const ctx = await contextoDoPerfil(browser, info);
  const page = await ctx.newPage();
  const resultado: Record<string, unknown> = {};
  try {
    // --- preparo (sem estrangulamento) ---
    const email = emailUnico("perf", info);
    await cadastrarEmpresa(page, "Desempenho M16", email, { nome: "Admin M16" });
    const { get, post } = await apiLogada(page.request, email);
    const lojas = await get("/lojas");
    const cliente = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Perf" });
    const sits = await get("/situacoes-pedido");
    const aberta = sits.find((x: { etapa: string; nome: string }) => x.etapa === "venda" && x.nome === "Em aberto");
    const hoje = hojeBR();
    const lote = async (n: number, fn: (i: number) => Promise<unknown>) => {
      for (let i = 0; i < n; i += 10) await Promise.all(Array.from({ length: Math.min(10, n - i) }, (_, k) => fn(i + k)));
    };
    const ids: string[] = [];
    await lote(ITENS, async (i) => { const p = await post("/produtos", { nome: `Produto perf ${String(i).padStart(5, "0")}`, custo: "10,00", lojas: [{ loja_id: lojas[0].id, atual: "50" }] }); if (i < 20) ids.push(p.id); });
    await lote(VENDAS, (i) => post("/vendas", { cliente_id: cliente.id, data: hoje, situacao_id: aberta.id, itens: [{ item_id: ids[i % ids.length], quantidade: "1", valor_unit: "20,00" }], parcelas: [{ vencimento: hoje, valor: "20" }] }));

    // --- carga inicial: cache frio, sessão já aberta ---
    const cdp = await limitarDispositivo(page);
    await cdp.send("Network.clearBrowserCache");
    const t0 = Date.now();
    await page.goto("/", { waitUntil: "commit" });
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin", { timeout: 30_000 });
    resultado.cargaInicialMs = Date.now() - t0;
    resultado.lcpMs = await page.evaluate(() => new Promise<number>((res) => { new PerformanceObserver((l) => res(l.getEntries().at(-1)!.startTime)).observe({ type: "largest-contentful-paint", buffered: true }); setTimeout(() => res(-1), 2000); }));

    // quem abre o app lê a tela inicial por alguns segundos; é quando o app busca, ocioso, os chunks das telas mais usadas
    await page.waitForTimeout(8000);

    // --- troca de rota dentro do app (JS do shell já em cache) ---
    const rotas: Array<[string, string, RegExp]> = [
      ["/vendas", "vendas", /Vendas/],
      ["/itens/produtos", "itens", /Produtos/],
      ["/financeiro/contas-a-receber", "contas-a-receber", /Contas a receber/],
      ["/relatorios/vendas", "relatorio-vendas", /Vendas|Relatórios/],
      ["/", "inicio", /Admin/],
    ];
    const tempos: Record<string, number> = {};
    const rolagens: Record<string, unknown> = {};
    for (const [url, nome, titulo] of rotas) {
      const t = Date.now();
      await page.evaluate((u) => { history.pushState({}, "", u); dispatchEvent(new PopStateEvent("popstate")); }, url);
      await expect(page.getByRole("heading", { level: 1 })).toContainText(titulo, { timeout: 30_000 });
      await page.waitForFunction(() => !document.querySelector(".skeleton, [aria-busy=true], .spinner"), undefined, { timeout: 60_000 });
      await assentar(page); // o tempo medido não inclui mais a janela de rede ociosa do antigo networkidle
      tempos[nome] = Date.now() - t;
      if (process.env.E2E_PERF_FOTO) await page.screenshot({ path: `test-results/perf-${nome}.png` });
      if (nome !== "inicio") rolagens[nome] = { ...(await medirRolagem(page)), linhas: await page.locator("tbody tr, .lista-cartao").count() };
    }
    resultado.rotasMs = tempos;
    resultado.rolagem = rolagens;

    // --- latência de entrada no formulário de orçamento (passo 1) ---
    await page.evaluate(() => { history.pushState({}, "", "/orcamentos/novo?completo=1"); dispatchEvent(new PopStateEvent("popstate")); });
    const obs = page.getByRole("textbox").first();
    await expect(obs).toBeVisible({ timeout: 30_000 });
    await page.evaluate(() => {
      const w = window as unknown as { __ev: number[] };
      w.__ev = [];
      new PerformanceObserver((l) => l.getEntries().forEach((e) => w.__ev.push(e.duration))).observe({ type: "event", durationThreshold: 16, buffered: false } as PerformanceObserverInit);
    });
    const campo = page.getByRole("textbox", { name: "Introdução da proposta", exact: true }); // pedido em passos: «Observação» ficou no passo 4; a introdução abre no passo 1
    await campo.scrollIntoViewIfNeeded();
    await campo.click();
    await page.keyboard.type("Observação de teste de desempenho", { delay: 30 });
    await page.waitForTimeout(300);
    const eventos = await page.evaluate(() => (window as unknown as { __ev: number[] }).__ev);
    resultado.entradaMaxMs = Math.max(0, ...eventos);
    await liberarDispositivo(cdp);

    console.log("M16-PERF " + JSON.stringify(resultado));
    expect.soft(resultado.cargaInicialMs as number, "carga inicial").toBeLessThan(META.cargaInicialMs);
    for (const [k, v] of Object.entries(tempos)) expect.soft(v, `troca de rota ${k}`).toBeLessThan(META.rotaMs);
    for (const [k, v] of Object.entries(rolagens) as Array<[string, { maxTarefaLonga: number; lentosPct: number; linhas: number }]>) {
      if (k === "vendas" || k === "itens") expect.soft(v.linhas, `a lista de ${k} apareceu`).toBeGreaterThan(0);
      expect.soft(v.maxTarefaLonga, `tarefa longa na rolagem de ${k}`).toBeLessThan(META.tarefaLongaMs);
      expect.soft(v.lentosPct, `quadros lentos (%) em ${k}`).toBeLessThan(META.quadrosLentosPct);
    }
    expect.soft(resultado.entradaMaxMs as number, "latência de entrada").toBeLessThan(META.entradaMs);
  } finally {
    await ctx.close();
  }
});
