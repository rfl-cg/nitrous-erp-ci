import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { usaFakesDosCanais } from "./helpers/fake-exclusivo";
import { verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { fotografar } from "./helpers/capturas";
import { entrar } from "./helpers/empresa";
import { API_BASE as api } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// CV-10: etiquetas de envio em lote e lista de separação dos pedidos dos canais, contra o Mercado Livre FALSO (api/cmd/mlfake, subido pela
// scripts/ci-local.sh; nunca o real). Computador e perfis de toque.
// E2E_CV_FOTOS=<pasta> grava capturas de cada tela (conferência visual, não faz parte da CI).

const ml = process.env.E2E_ML_URL ?? "";
const tema = process.env.E2E_CV_TEMA ?? "";

test.skip(!ml, "sem E2E_ML_URL (Mercado Livre falso): suba a pilha pela scripts/ci-local.sh");
usaFakesDosCanais(); // um spec de canais por vez: os falsos têm estado único

test("etiquetas em lote: lista de separação, geração com falha parcial e marcar como impressas", async ({ page, context, request, hasTouch }, info) => {
  test.setTimeout(TEMPO.varredura);
  const { celular } = perfil(info);
  const run = `${Date.now().toString(36)}${info.project.name.replace(/[^a-z0-9]/g, "")}`;
  const vendedor = `8${String(Date.now()).slice(-8)}`;
  const skuA = `ET-A-${run}`.toUpperCase();
  const skuB = `ET-B-${run}`.toUpperCase();
  const base = `23${String(Date.now()).slice(-7)}`;
  const e1 = `${base}1`, e2 = `${base}2`, e3 = `${base}3`;

  // ---- preparo por API ----
  const empresaApi = await empresaPorApi(request, { prefixo: "etiquetas", empresa: "Etiquetas E2E", nome: "Dono Etiquetas", base: api }, info);
  const lojas = await empresaApi.get("/lojas");
  const tabelas = await empresaApi.get("/tabelas-preco");
  const unidades = await empresaApi.get("/unidades");
  const produto = (nome: string, codigo: string) =>
    empresaApi.post("/produtos", { nome, codigo, ncm: "10063021", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id, custo: "10,00", precos: [{ tabela_id: tabelas[0].id, valor: "60,00" }], lojas: [{ loja_id: lojas[0].id, atual: "30" }] });
  await produto("Camiseta Etiquetas", skuA);
  await produto("Caneca Etiquetas", skuB);
  await request.post(`${ml}/__fake/reset`);
  await request.post(`${ml}/__fake/vendedor`, { data: { id: vendedor, tipo: "PJ" } });
  const anuncio = (id: string, titulo: string, sku: string) => ({ ExtID: id, Titulo: titulo, Permalink: `https://produto.mercadolivre.com.br/${id}`, SKU: sku, Estado: "ativo", Preco: "60.00", Qtd: 5 });
  await request.post(`${ml}/__fake/anuncios`, { data: [anuncio(`MLB${vendedor}1`, "Camiseta Etiquetas M", skuA), anuncio(`MLB${vendedor}2`, "Caneca Etiquetas", skuB)] });
  const pedido = (ext: string, comprador: string, itens: { anuncio: string; sku: string; qtd: number }[]) => ({
    ExtID: ext, Status: "pago", CriadoEm: new Date().toISOString(), PagoEm: new Date().toISOString(), Total: String(itens.reduce((s, i) => s + i.qtd * 60, 0)) + ".00", Comprador: comprador, Frete: "0", Comissao: "7.20",
    Itens: itens.map((i) => ({ AnuncioExtID: i.anuncio, SKU: i.sku, Qtd: i.qtd, Preco: "60.00", Titulo: "Item " + i.sku })),
    Cliente: { Nome: "Maria Souza", Documento: "52998224725", Tipo: "PF", Telefone: "11999990000", Endereco: { CEP: "01310100", Logradouro: "Avenida Paulista", Numero: "1000", Bairro: "Bela Vista", Cidade: "São Paulo", UF: "SP" } },
  });
  await request.post(`${ml}/__fake/pedidos`, {
    data: [
      pedido(e1, "COMPRADOR.UM", [{ anuncio: `MLB${vendedor}1`, sku: skuA, qtd: 2 }]),
      pedido(e2, "COMPRADOR.DOIS", [{ anuncio: `MLB${vendedor}1`, sku: skuA, qtd: 1 }, { anuncio: `MLB${vendedor}2`, sku: skuB, qtd: 1 }]),
      pedido(e3, "COMPRADOR.TRES", [{ anuncio: `MLB${vendedor}2`, sku: skuB, qtd: 3 }]),
    ],
  });
  await request.post(`${ml}/__fake/envio`, { data: { envio: `S${e3}`, status: "ready_to_ship", substatus: "invoice_pending" } });

  if (tema) await page.addInitScript((t) => localStorage.setItem("nitrous:prefs", JSON.stringify({ theme: t })), tema);
  await entrar(page, empresaApi.email, { exato: true, titulo: "Dono" });

  // ---- conectar a conta (OAuth falso) e importar os pedidos ----
  await page.goto("/canais");
  await page.getByTestId("conectar-conta").click();
  await page.getByRole("dialog", { name: "Conectar uma conta de canal" }).getByTestId("conectar-continuar").click();
  await expect(page.getByTestId("conta-canal")).toHaveCount(1, { timeout: 30_000 });
  const conta = (await empresaApi.get("/canais/contas"))[0].id as string;
  await expect.poll(async () => (await empresaApi.get("/canais/anuncios?per_page=50")).total, { timeout: 60_000, intervals: [1500] }).toBe(2);
  // o vínculo pelo SKU vem logo depois da importação dos anúncios: sem ele o pedido importado ficaria com item sem vínculo
  await expect.poll(async () => (await empresaApi.get("/canais/anuncios?filtro=vinculados&per_page=50")).total, { timeout: 60_000, intervals: [1500] }).toBe(2);
  await empresaApi.post("/canais/pedidos/importar", { conta_id: conta });
  await expect.poll(async () => (await empresaApi.get("/canais/pedidos/etiquetas")).total, { timeout: 90_000, intervals: [1500] }).toBe(3);
  // o pedido aparece na lista antes de os itens serem ligados aos produtos: espera a importação terminar (7 unidades, nenhuma sem vínculo)
  await expect.poll(async () => {
    const ids = (await empresaApi.get("/canais/pedidos/etiquetas")).items.map((p: { id: string }) => p.id);
    const l = await empresaApi.post("/canais/pedidos/separacao", { pedido_ids: ids });
    return `${l.sem_vinculo}/${l.total_unidades}`;
  }, { timeout: 60_000, intervals: [1500] }).toBe("0/7");

  // ---- pedidos no celular: «Quantidade» soma as unidades e os demais produtos são indicados ----
  if (celular) {
    await page.goto("/canais/pedidos");
    const doPedido = (ext: string) => page.getByTestId("pedido-canal-linha").filter({ hasText: ext });
    await expect(doPedido(e3)).toContainText(/Quantidade\s*3/); // um produto, três unidades
    await expect(doPedido(e2)).toContainText(/Quantidade\s*2/); // dois produtos, uma unidade de cada
    await expect(doPedido(e2)).toContainText("+ 1 produto");
    await expect(doPedido(e3)).not.toContainText("+ ");
  }

  // ---- tela de etiquetas ----
  await page.goto("/canais/etiquetas");
  await expect(page.getByRole("heading", { level: 1, name: "Etiquetas e separação" })).toBeVisible();
  const linha = (ext: string) => page.locator('[data-testid="etiqueta-linha"], .lista-cartao').filter({ hasText: ext });
  await expect(linha(e1)).toHaveCount(1);
  await expect(linha(e2)).toContainText("A imprimir");
  await expect(linha(e3)).toHaveCount(1);
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await fotografar(page, "01-lista", info, "etq");

  // busca e período
  await page.getByTestId("etiquetas-busca").fill(e2);
  await expect(linha(e1)).toHaveCount(0);
  await expect(linha(e2)).toHaveCount(1);
  await page.getByTestId("etiquetas-busca").fill("");
  await page.getByTestId("etiquetas-de").fill("2000-01-01");
  await page.getByTestId("etiquetas-ate").fill("2000-01-02");
  await expect(page.getByText("Nenhum pedido com esse filtro")).toBeVisible();
  await page.getByTestId("etiquetas-de").fill("");
  await page.getByTestId("etiquetas-ate").fill("");
  await expect(linha(e1)).toHaveCount(1);

  // seleção dos três
  for (const ext of [e1, e2, e3]) await page.getByRole("checkbox", { name: `Selecionar o pedido ${ext}` }).check();

  // lista de separação: a camiseta soma 3 unidades (2 pedidos), a caneca 4 (2 pedidos)
  await page.getByTestId("etiquetas-separacao").first().click();
  const sep = page.getByTestId("separacao-lista");
  await expect(sep).toContainText("7 unidades");
  await expect(sep.locator(`[data-codigo="${skuA}"]`)).toContainText("3");
  await expect(sep.locator(`[data-codigo="${skuB}"]`)).toContainText("4");
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await fotografar(page, "02-separacao", info, "etq");
  const pdf = await request.post(api + "/v1/canais/pedidos/separacao/pdf", { headers: empresaApi.cabecalho, data: { pedido_ids: (await empresaApi.get("/canais/pedidos/etiquetas")).items.map((p: { id: string }) => p.id) } });
  expect(pdf.ok()).toBeTruthy();
  expect((await pdf.body()).subarray(0, 4).toString()).toBe("%PDF");
  await page.getByTestId("separacao-fechar").click();
  await expect(page.getByTestId("separacao-lista")).toHaveCount(0);

  // gerar: 2 etiquetas saem, a do pedido sem NF-e fica de fora com o motivo
  await page.getByTestId("etiquetas-gerar").first().click();
  const res = page.getByTestId("etiquetas-resultado");
  await expect(res.getByTestId("etiquetas-lote")).toHaveCount(1);
  await expect(res.getByTestId("etiquetas-lote")).toHaveAttribute("data-qtd", "2");
  const falhas = res.getByTestId("etiquetas-falhas");
  await expect(falhas).toContainText(e3);
  await expect(falhas).toContainText("NF-e");
  if (hasTouch) await verificaLayout(page, { formularios: true });
  await fotografar(page, "03-resultado", info, "etq");
  const lote = await res.getByTestId("etiquetas-lote").getAttribute("data-lote");
  const arq = await request.get(`${api}/v1/canais/pedidos/etiquetas/${lote}/arquivo`, { headers: empresaApi.cabecalho });
  expect(arq.ok()).toBeTruthy();
  const corpo = (await arq.body()).toString("latin1");
  expect(corpo.startsWith("%PDF")).toBeTruthy();
  expect(corpo).toContain(`S${e1}`);
  expect(corpo).not.toContain(`S${e3}`);
  // FIX-02: no computador, «Abrir para imprimir» abre uma aba e NÃO baixa o arquivo (window.open com noopener devolve null).
  // No toque o caminho é o seletor do aparelho (salvarArquivo), que este teste não exercita.
  if (!hasTouch) {
    // O Chromium sem interface não tem visualizador de PDF e baixa o blob da aba nova (evento «download» na página).
    // O que FIX-02 proíbe é o caminho do app (salvarArquivo → <a download>): conte só esse clique.
    await page.evaluate(() => {
      const w = window as unknown as { __baixados: number };
      w.__baixados = 0;
      const clicar = HTMLAnchorElement.prototype.click;
      HTMLAnchorElement.prototype.click = function (this: HTMLAnchorElement) {
        if (this.hasAttribute("download")) w.__baixados++;
        return clicar.call(this);
      };
    });
    // O visualizador nativo de PDF pode manter a aba em about:blank no Playwright.
    // Observe o argumento e a janela reais, sem substituir o comportamento de abrir.
    const abertura = await page.evaluateHandle(() => {
      const abrir = window.open;
      const registro = { url: "", aba: null as Window | null };
      window.open = (...args) => {
        window.open = abrir;
        registro.url = String(args[0]);
        registro.aba = abrir.apply(window, args);
        return registro.aba;
      };
      return registro;
    });
    const [aba] = await Promise.all([context.waitForEvent("page"), res.getByTestId("etiquetas-imprimir").click()]);
    expect(await abertura.evaluate((r) => r.url)).toMatch(/^blob:/);
    expect(await abertura.evaluate((r) => r.aba?.opener === null)).toBe(true);
    await abertura.dispose();
    await aba.close();
    await page.waitForTimeout(500);
    expect(await page.evaluate(() => (window as unknown as { __baixados: number }).__baixados)).toBe(0);
  }
  await res.getByTestId("etiquetas-marcar").click();
  await expect(page.getByText("Etiquetas marcadas como impressas.").first()).toBeVisible();
  await page.getByTestId("etiquetas-fechar").click();

  // a lista reflete: 2 impressas, o outro com erro e o motivo
  await page.getByTestId("etiquetas-filtro-impressas").click();
  await expect(linha(e1)).toContainText("Impressa");
  await expect(linha(e2)).toHaveCount(1);
  await expect(linha(e3)).toHaveCount(0);
  await page.getByTestId("etiquetas-filtro-com_erro").click();
  await expect(linha(e3)).toContainText("NF-e");
  await fotografar(page, "04-com-erro", info, "etq");

  // o Mercado Livre libera (NF-e enviada): tentar de novo gera a etiqueta que faltava, em ZPL
  await request.post(`${ml}/__fake/envio`, { data: { envio: `S${e3}`, status: "ready_to_ship", substatus: "ready_to_print" } });
  await page.getByRole("checkbox", { name: `Selecionar o pedido ${e3}` }).check();
  await page.getByTestId("etiquetas-formato").first().selectOption("zpl");
  await page.getByTestId("etiquetas-gerar").first().click();
  const res2 = page.getByTestId("etiquetas-resultado");
  await expect(res2.getByTestId("etiquetas-lote")).toContainText("ZPL");
  await expect(res2.getByTestId("etiquetas-falhas")).toHaveCount(0);
  await page.getByTestId("etiquetas-fechar").click();
  await page.getByTestId("etiquetas-filtro-geradas").click();
  await expect(linha(e3)).toContainText("Gerada");
});
