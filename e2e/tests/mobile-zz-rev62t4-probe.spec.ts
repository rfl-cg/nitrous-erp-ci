import { expect, test, type Page, type Route } from "@playwright/test";
import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// Sondas da 3ª revisão do TROCA-LOJA-62 (não entram no PR).
const diz = (rotulo: string, v: unknown) => console.log(`  Error SONDA ${rotulo}: ${JSON.stringify(v)}`);
const espera = (ms: number) => new Promise((ok) => setTimeout(ok, ms));
const UUID = /[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/g;

async function pedirNoTopo(page: Page, nome: string) {
  await page.getByTestId("loja-atual").click();
  await page.locator(".pop.open button, .sheet-overlay button").filter({ hasText: nome }).click();
}
async function pedirNoCampo(page: Page, nome: string) {
  await page.getByTestId("campo-mais").click();
  await page.locator(".sheet-overlay .cp-mais-it").filter({ hasText: nome }).click({ timeout: 15_000 });
}

async function preparar(page: Page, request: Parameters<typeof empresaPorApi>[0], info: Parameters<typeof empresaPorApi>[2], prefixo: string) {
  const a = "Matriz Sonda";
  const b = "Zona Sonda";
  const api = await empresaPorApi(request, { prefixo, empresa: a, nome: "Admin Sonda" }, info);
  await api.post("/lojas", { nome: b });
  const lojas = (await api.get("/lojas")) as { id: string; nome: string }[];
  await entrar(page, api.email, { aguardarSaida: true });
  return { api, a, b, lojas };
}

const estado = async (page: Page) => [
  await page.locator("html").getAttribute("data-carregando"),
  ((await page.getByTestId("troca-espera").innerText().catch(() => "")) || "").replace(/\s+/g, " ").slice(0, 60),
];

/** Pendura um pedido de cada vez e diz quais seguram o conteúdo escondido. */
async function umPorUm(page: Page, rotulo: string, pedir: (nome: string) => Promise<void>, a: string, b: string) {
  const html = page.locator("html");
  const vistos = new Set<string>();
  const anota = (r: import("@playwright/test").Request) => {
    const u = new URL(r.url());
    if (r.method() === "GET" && u.pathname.startsWith("/v1/")) vistos.add(u.pathname.replace(UUID, "*"));
  };
  page.on("request", anota);
  await pedir(b);
  await espera(5000);
  page.off("request", anota);
  let atual = b;
  const seguram: string[] = [];
  const soltam: string[] = [];
  for (const caminho of vistos) {
    const casa = (u: URL) => u.pathname.replace(UUID, "*") === caminho;
    const presos: Route[] = [];
    await page.route(casa, (r) => void presos.push(r));
    atual = atual === b ? a : b;
    await pedir(atual);
    await espera(3500);
    const escondido = await html.getAttribute("data-carregando");
    (escondido ? seguram : soltam).push(`${caminho} (${presos.length})`);
    await page.unroute(casa);
    for (const r of presos) await r.abort().catch(() => undefined);
    await expect(html).not.toHaveAttribute("data-carregando", /./, { timeout: 14_000 }).catch(() => diz(`${rotulo} não soltou depois de abortar`, caminho));
  }
  diz(`${rotulo} SEGURAM`, seguram);
  diz(`${rotulo} não seguram`, soltam);
}

for (const tela of ["/", "/cadastros/clientes", "/financeiro/contas-a-pagar", "/vendas/pedidos"]) {
  test(`pedidos um a um em ${tela}`, async ({ page, request }, info) => {
    test.skip(!!info.project.use.hasTouch, "computador");
    test.setTimeout(TEMPO.fluxoMuitoLongo * 2);
    const { a, b } = await preparar(page, request, info, "sondaum");
    await page.goto(tela);
    await page.waitForLoadState("networkidle");
    await umPorUm(page, tela, (n) => pedirNoTopo(page, n), a, b);
  });
}

test("Modo vendedor: pedidos um a um e o estado de 10 s", async ({ page, request }, info) => {
  test.skip(!info.project.use.hasTouch, "toque");
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { a, b } = await preparar(page, request, info, "sondacampo");
  await page.goto("/campo");
  await page.waitForLoadState("networkidle");
  await umPorUm(page, "campo", (n) => pedirNoCampo(page, n), a, b);

  // os 10 s no campo: pendura tudo o que é do campo
  const presos: Route[] = [];
  const casa = (u: URL) => u.pathname.startsWith("/v1/campo/") || u.pathname.startsWith("/v1/produtos") || u.pathname.startsWith("/v1/catalogo");
  await page.route(casa, (r) => void presos.push(r));
  const antes = (await page.getByTestId("campo").innerText()).includes(b) ? a : b;
  await pedirNoCampo(page, antes);
  await espera(12_000);
  diz("campo 12 s [pendurados, data-carregando, aviso]", [presos.length, ...(await estado(page))]);
  diz("campo conteúdo visível", await page.locator("main.cp-col").innerText());
  await page.screenshot({ path: `test-results/sonda-campo-${info.project.name}.png` });
  if (await page.getByTestId("troca-espera").getByRole("button", { name: "Tentar de novo" }).isVisible()) {
    await page.unroute(casa);
    await page.getByTestId("troca-espera").getByRole("button", { name: "Tentar de novo" }).click();
    await espera(4000);
    diz("campo depois do Tentar de novo", await estado(page));
    // pendura de novo e troca de volta pelo «Mais», com o aviso na tela
    await page.route(casa, (r) => void presos.push(r));
    const outra = antes === a ? b : a;
    await pedirNoCampo(page, outra);
    await espera(12_000);
    await page.unroute(casa);
    await pedirNoCampo(page, antes);
    await espera(5000);
    diz("campo: trocar de volta com o aviso na tela", await estado(page));
  }
});

test("troca de empresa no estado de 10 s", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const { api } = await preparar(page, request, info, "sondagrupo");
  const alfa = "Matriz Sonda";
  const beta = `Beta Sonda ${Date.now().toString(36)}`; // data-real: só nome único
  await api.post("/grupo-economico/empresas", { empresa: beta });
  await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Só da Alfa" });
  await page.goto("/cadastros/clientes");
  await expect(page.locator("main")).toContainText("Cliente Só da Alfa");
  const trocarEmpresa = async (nome: string) => {
    await page.getByTestId("trocar-empresa").click();
    await page.getByTestId("empresa-do-grupo").filter({ hasText: nome }).click();
  };
  const presos: Route[] = [];
  const casa = (u: URL) => u.pathname.startsWith("/v1/painel/");
  await page.route(casa, (r) => void presos.push(r));
  await trocarEmpresa(beta);
  await espera(13_000);
  diz("empresa 13 s [pendurados, url, data-carregando, aviso]", [presos.length, new URL(page.url()).pathname, ...(await estado(page))]);
  diz("empresa conteúdo visível", await page.locator("main").innerText());
  diz("empresa topo", (await page.getByTestId("loja-atual").innerText()).replace(/\s+/g, " "));
  await page.screenshot({ path: `test-results/sonda-empresa-${info.project.name}.png` });
  // Tentar de novo com a rede ainda ruim, depois voltar para a primeira empresa com o aviso na tela
  const caixa = page.getByTestId("troca-espera");
  if (await caixa.getByRole("button", { name: "Tentar de novo" }).isVisible()) {
    await caixa.getByRole("button", { name: "Tentar de novo" }).click();
    await espera(2000);
    diz("empresa Tentar de novo ainda pendurado", await estado(page));
  }
  await trocarEmpresa(alfa);
  await espera(5000);
  diz("empresa: voltar à primeira com pedido pendurado", [...(await estado(page)), new URL(page.url()).pathname]);
  await page.unroute(casa);
  if (await caixa.getByRole("button", { name: "Tentar de novo" }).isVisible().catch(() => false)) await caixa.getByRole("button", { name: "Tentar de novo" }).click();
  else await espera(9000);
  await espera(5000);
  diz("empresa: depois de a rede voltar", [...(await estado(page)), (await page.getByTestId("loja-atual").innerText()).replace(/\s+/g, " "), toque]);
});

test("Tentar de novo: resposta velha que chega depois não vale; foco e teclado", async ({ page, request }, info) => {
  test.skip(!!info.project.use.hasTouch, "computador");
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { api, b } = await preparar(page, request, info, "sondavelha");
  await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Verdadeiro" });
  await page.goto("/cadastros/clientes");
  await expect(page.locator("main")).toContainText("Cliente Verdadeiro");
  let preso: Route | undefined;
  const casa = /\/v1\/clientes\?/;
  await page.route(casa, async (r) => {
    if (!preso) preso = r;
    else await r.continue();
  });
  await pedirNoTopo(page, b);
  await espera(11_000);
  diz("11 s [aviso]", await estado(page));
  const foco = () => page.evaluate(() => { const e = document.activeElement as HTMLElement | null; return `${e?.tagName} ${e?.className} ${e?.dataset.testid ?? ""} ${e?.textContent?.slice(0, 30) ?? ""}`; });
  diz("foco quando o aviso muda", await foco());
  await page.keyboard.press("Tab");
  diz("foco depois do Tab", await foco());
  await page.keyboard.press("Enter");
  await espera(3000);
  diz("depois do Enter no Tentar de novo [data-carregando, tem Verdadeiro, foco]", [(await estado(page))[0], (await page.locator("main").innerText()).includes("Cliente Verdadeiro"), await foco()]);
  try {
    const real = await preso!.fetch();
    const corpo = (await real.text()).replace(/Cliente Verdadeiro/g, "Cliente VELHO");
    await preso!.fulfill({ response: real, body: corpo });
    diz("resposta velha entregue", corpo.includes("VELHO"));
  } catch (e) {
    diz("resposta velha não pôde ser entregue (pedido abortado)", String(e).slice(0, 160));
  }
  await espera(2000);
  diz("tela tem VELHO?", (await page.locator("main").innerText()).includes("Cliente VELHO"));
});

test("conexão cai logo depois de o servidor trocar", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { api, a, b, lojas } = await preparar(page, request, info, "sondaoff");
  const lojaA = lojas.find((l) => l.nome !== b)!;
  const cliente = await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Só da Matriz" });
  const servico = await api.post("/servicos", { nome: "Serviço da sonda", custo: "1", valor_venda: "100", lojas: [{ loja_id: lojaA.id }] });
  await api.post("/orcamentos", { cliente_id: cliente.id, data: hoje(), itens: [{ item_id: servico.id, quantidade: "1" }] }); // data-real: a lista de orçamentos abre no mês atual
  await page.goto("/orcamentos");
  const daMatriz = page.locator("main").getByText("Cliente Só da Matriz").filter({ visible: true });
  await expect(daMatriz.first()).toBeVisible();
  await page.waitForLoadState("networkidle");
  await page.route("**/v1/auth/refresh", async (r) => {
    const resposta = await r.fetch();
    await page.context().setOffline(true);
    await r.fulfill({ response: resposta });
  });
  await pedirNoTopo(page, b);
  await espera(4000);
  const topo = async () => (await page.getByTestId("loja-atual").locator(".n").innerText()).trim();
  diz(`sem rede, matriz=${a} [topo, data-carregando, aviso, linhas da matriz visíveis]`, [await topo(), ...(await estado(page)), await daMatriz.count()]);
  diz("sem rede: o que a tela diz", (await page.locator("body").innerText()).replace(/\s+/g, " ").match(/[^.]*(conex|Sem sinal|offline|carregar)[^.]*/i)?.[0] ?? null);
  await page.screenshot({ path: `test-results/sonda-offline-${info.project.name}.png` });
  await page.unroute("**/v1/auth/refresh");
  await page.context().setOffline(false);
  await espera(6000);
  diz("rede de volta [topo, data-carregando, aviso, linhas da matriz]", [await topo(), ...(await estado(page)), await daMatriz.count()]);
});

test("nome de 120 letras na cortina", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { b } = await preparar(page, request, info, "sondanome");
  await pedirNoTopo(page, b);
  await expect(page.getByTestId("cortina-troca")).toHaveCount(0, { timeout: 8000 });
  const nomes = [
    "Distribuidora Zona Sul Atacado e Varejo de Materiais de Construção Filial Avenida Brasil número 1500 bloco B fundos loja",
    "Comercial de Ferragens e Ferramentas Santa Bárbara do Oeste Ltda — Unidade Distrito Industrial II Galpão 14 Setor Norte A",
    "DISTRIBUIDORA MUNDIAL DE MATERIAIS HIDRÁULICOS E ELÉTRICOS WWWW MMMM FILIAL NOVA ODESSA DISTRITO INDUSTRIAL MANOEL JARDIM",
    "Benachrichtigungseinstellungen-Benachrichtigungseinstellungen",
  ].map((n) => n.slice(0, 120));
  const janelas = info.project.use.hasTouch ? [[390, 844], [360, 740], [844, 390], [740, 360]] : [[1920, 1080], [1366, 768]];
  for (const [w, h] of janelas) {
    await page.setViewportSize({ width: w, height: h });
    for (const [i, n] of nomes.entries()) {
      const r = await page.evaluate((n) => {
        document.querySelector("#sonda")?.remove();
        const d = document.createElement("div");
        d.id = "sonda";
        d.className = "cortina";
        d.innerHTML = '<div class="cortina-pano" style="animation:none"><p style="animation:none">Agora você está na loja</p><span class="cortina-mascara"><b style="animation:none"></b></span></div>';
        const forte = d.querySelector("b")!;
        forte.textContent = n;
        if (n.length > 24) forte.classList.add(n.length > 60 ? "muito-longo" : "longo"); // como a cortina.ts
        document.body.append(d);
        const c = forte.getBoundingClientRect();
        const p = d.querySelector("p")!.getBoundingClientRect();
        return { cortado: forte.scrollHeight > forte.clientHeight + 2, sobraX: Math.max(0, forte.scrollWidth - forte.clientWidth), foraY: Math.max(0, Math.round(c.bottom - innerHeight), Math.round(-p.top)) };
      }, n);
      diz(`nome ${w}x${h} #${i} (${n.length})`, r);
    }
  }
});
