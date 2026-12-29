import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { emailUnico, cadastrarEmpresa, apiLogada } from "./helpers/empresa";
import { gtin, simularCamera } from "./helpers/leitor";
import { esperarPedidoVazio } from "./helpers/navegacao";
import { esperarQuantidadesGuardadas, noCelular, rodapeDoPedido, totalDoPedido } from "./helpers/pedido-passos";

/** O que o pedido tem: no tablet e no computador, a barra; no celular (CEL-05), o rodapé conta os itens e as unidades ficam no aparelho. */
async function conferirPedido(p: Page, barra: string, quantidades: number[]) {
  if (!noCelular(p)) return expect(p.getByTestId("campo-barra-itens")).toHaveText(barra);
  await expect(rodapeDoPedido(p)).toContainText(barra.split(" · ")[0]!);
  await esperarQuantidadesGuardadas(p, quantidades);
}

// VC-09: leitor de código pela câmera no /campo. A câmera e o `BarcodeDetector` são simulados (fila `window.__leituras`), então o
// teste exercita o que é nosso: o casamento com o catálogo do aparelho, a pergunta quando o código está em dois produtos, o modo
// «Ler vários» com Desfazer, a lanterna, a câmera negada e o funcionamento sem sinal. Roda no desktop e nos perfis de toque.

const run = Date.now().toString(36);
const LAYOUT = { navegacao: ".cp-lc-lan, .cp-lc .cp-chip, .cp-lc-ok, .cp-lc-opt, .cp-lc-link, .cp-lc .btn", minimo: 44 };

const semente = String(Math.floor(Math.random() * 9000) + 1000);
const EAN_SABAO = gtin(`78900${semente}001`);
const EAN_DUP = gtin(`78900${semente}002`); // unidade de um produto
const ITF_DUP = gtin(`1${EAN_DUP.slice(0, 12)}`); // caixa de OUTRO produto (o cadastro não aceita o mesmo código duas vezes, mas aceita núcleos iguais)
const ITF_DUP_LIDO = gtin(`2${EAN_DUP.slice(0, 12)}`); // outra caixa do mesmo núcleo: casa com os dois
const EAN_UNID = gtin(`78900${semente}003`);
const ITF_UNID = gtin(`1${EAN_UNID.slice(0, 12)}`); // caixa: indicador + 12 dígitos do núcleo + verificador
const EAN_DOIS = gtin(`78900${semente}004`);
const EAN_AUSENTE = gtin(`78900${semente}009`);
const EAN_PANO = gtin(`78900${semente}006`);
const EAN_CAIXA_PANO = gtin(`78900${semente}007`); // caixa com 12 do pano, com preço próprio
const EAN_TORTO = EAN_SABAO.slice(0, 12) + String((Number(EAN_SABAO[12]) + 3) % 10);

const ler = (page: Page, codigo: string) => page.evaluate((c) => (window as unknown as { __leituras: string[] }).__leituras.push(c), codigo);
const itensNoAparelho = (page: Page) =>
  page.evaluate(
    () =>
      new Promise<number>((ok) => {
        const o = indexedDB.open("nitrous-campo");
        o.onerror = () => ok(-1);
        o.onsuccess = () => {
          const db = o.result;
          if (!db.objectStoreNames.contains("catalogo")) return ok(-1);
          const c = db.transaction("catalogo").objectStore("catalogo").count();
          c.onsuccess = () => (db.close(), ok(c.result));
          c.onerror = () => ok(-1);
        };
      }),
  );

test.describe.serial("Modo vendedor: leitor de código (VC-09)", () => {
  let ctx: BrowserContext;
  let page: Page;
  let toque = false;
  const sabao = `Sabão Leitor ${run}`;
  const dupUm = `Detergente Um ${run}`;
  const dupDois = `Detergente Dois ${run}`;
  const unidade = `Esponja Unidade ${run}`;
  const doisCodigos = `Palha de Aço ${run}`;
  const pano = `Pano de Chão ${run}`;

  const abrirLeitor = async () => {
    await page.getByTestId("campo-leitor").click();
    await expect(page.getByTestId("leitor")).toBeVisible();
  };
  const definirContinuo = async (ligado: boolean) => {
    const b = page.getByTestId("leitor-continuo");
    if ((await b.getAttribute("aria-pressed")) !== String(ligado)) await b.click();
    await expect(b).toHaveAttribute("aria-pressed", String(ligado));
  };

  test.beforeAll(async ({ browser }, testInfo) => {
    const u = testInfo.project.use;
    toque = !!u.hasTouch;
    const sufixo = testInfo.project.name;
    ctx = await contextoDoPerfil(browser, testInfo);
    await ctx.addInitScript(simularCamera);
    page = await ctx.newPage();
    const email = emailUnico("leitor", testInfo);
    await cadastrarEmpresa(page, `Leitor ${run} ${sufixo}`, email, { nome: "Admin Leitor" });
    const sessao = await apiLogada(page.request, email);
    const h = sessao.cabecalho;
    const lojaId = (await (await page.request.get("/v1/lojas", { headers: h })).json())[0].id;
    const post = (nome: string, codigo_barras: string) => sessao.post("/produtos", { nome, codigo_barras, custo: "10,00", lojas: [{ loja_id: lojaId, atual: "8" }] });
    await post(sabao, EAN_SABAO);
    await post(dupUm, EAN_DUP);
    await post(dupDois, ITF_DUP);
    await post(unidade, EAN_UNID);
    await post(doisCodigos, EAN_DOIS);
    // OE-10: o pano tem uma caixa com 12 a R$ 20,50 (a unidade, na tabela, sai por outro preço)
    await post(pano, EAN_PANO);
    const lista = await (await page.request.get(`/v1/produtos?q=${encodeURIComponent(pano)}`, { headers: h })).json();
    const caixa = await page.request.post(`/v1/produtos/${lista.items[0].id}/embalagens`, { headers: h, data: { nome: "Caixa com 12", sigla: "CX12", fator: "12", codigo_barras: EAN_CAIXA_PANO, preco_venda: "20,50", uso: "venda" } });
    expect(caixa.ok(), await caixa.text()).toBeTruthy();
  });
  test.afterAll(async () => {
    await ctx.close();
  });

  test("lê o código, soma ao pedido e o toast desfaz", async () => {
    await page.goto("/campo");
    await expect(page.getByTestId("campo-catalogo")).toBeVisible();
    await expect.poll(() => itensNoAparelho(page), { timeout: 20_000 }).toBeGreaterThanOrEqual(5);
    await abrirLeitor();
    await expect(page.getByTestId("leitor")).toHaveAttribute("data-fase", "lendo");
    await expect(page.getByTestId("leitor-video")).toBeVisible();
    await definirContinuo(false);
    if (toque) await verificaLayout(page, LAYOUT);
    await ler(page, EAN_SABAO);
    await expect(page.getByText(`Adicionado: ${sabao}`)).toBeVisible();
    await expect(page.getByTestId("leitor")).toHaveCount(0); // modo simples: fecha ao ler
    await conferirPedido(page, "1 item · 1 un", [1]);
    await page.getByRole("button", { name: "Desfazer" }).click();
    await esperarPedidoVazio(page);
  });

  test("caixa com preço próprio (OE-10): entra com 12 unidades e o total é o preço da caixa", async () => {
    await page.goto("/campo");
    await expect.poll(() => itensNoAparelho(page), { timeout: 20_000 }).toBeGreaterThanOrEqual(6);
    await abrirLeitor();
    await definirContinuo(false);
    await ler(page, EAN_CAIXA_PANO);
    await expect(page.getByText(new RegExp(`Adicionado: ${pano} · CX12 com 12`))).toBeVisible();
    await conferirPedido(page, "1 item · 12 un", [12]);
    await expect(totalDoPedido(page)).toContainText("20,50"); // o mesmo total da venda no computador (1 caixa a R$ 20,50)
    await page.getByRole("button", { name: "Desfazer" }).click();
  });

  test("caixa (ITF-14) acha a unidade pelo núcleo do código", async () => {
    await page.goto("/campo");
    await abrirLeitor();
    await definirContinuo(false);
    await ler(page, ITF_UNID);
    await expect(page.getByText(new RegExp(`(Adicionado|Quantidade aumentada em 1): ${unidade}`))).toBeVisible();
    await page.getByRole("button", { name: "Desfazer" }).click();
  });

  test("código em dois produtos: pergunta qual, e a escolha entra no pedido", async () => {
    await page.goto("/campo");
    await abrirLeitor();
    await definirContinuo(false);
    await ler(page, ITF_DUP_LIDO);
    const pergunta = page.getByTestId("leitor-pergunta");
    await expect(pergunta).toBeVisible();
    await expect(pergunta).toContainText("Seleção do produto");
    await expect(pergunta.getByTestId("leitor-opcao")).toHaveCount(2);
    if (toque) await verificaLayout(page, LAYOUT);
    await pergunta.getByTestId("leitor-opcao").filter({ hasText: dupDois }).click();
    await expect(page.getByText(new RegExp(`(Adicionado|Quantidade aumentada em 1): ${dupDois}`))).toBeVisible();
    await page.getByRole("button", { name: "Desfazer" }).click();
  });

  test("«Ler vários»: soma cada leitura, repetida só depois de um tempo, e Desfazer tira a última", async () => {
    await page.goto("/campo");
    await abrirLeitor();
    await definirContinuo(true);
    await ler(page, EAN_SABAO);
    await expect(page.getByTestId("leitor-lido")).toHaveCount(1);
    await expect(page.getByTestId("leitor")).toBeVisible(); // continua aberto
    await ler(page, EAN_DOIS);
    await expect(page.getByTestId("leitor-lido")).toHaveCount(2);
    await conferirPedido(page, "2 itens · 2 un", [1, 1]);
    // a mesma etiqueta lida em sequência não soma duas vezes
    await ler(page, EAN_DOIS);
    await ler(page, EAN_DOIS);
    await page.waitForTimeout(600);
    await expect(page.getByTestId("leitor-lido")).toHaveCount(2);
    if (toque) await verificaLayout(page, LAYOUT);
    // Desfazer só na última leitura
    await expect(page.getByTestId("leitor-desfazer")).toHaveCount(1);
    await page.getByTestId("leitor-desfazer").click();
    await expect(page.getByTestId("leitor-lido")).toHaveCount(1);
    await conferirPedido(page, "1 item · 1 un", [1]);
    await page.getByTestId("leitor-desfazer").click();
    await esperarPedidoVazio(page);
    await definirContinuo(false);
  });

  test("código que não existe: aviso e a busca do catálogo já preenchida", async () => {
    await page.goto("/campo");
    await abrirLeitor();
    await definirContinuo(false);
    await ler(page, EAN_AUSENTE);
    await expect(page.getByText(`Código ${EAN_AUSENTE} não encontrado no catálogo`)).toBeVisible();
    await expect(page.getByTestId("leitor")).toHaveCount(0);
    await expect(page.getByRole("searchbox", { name: "Buscar produto" })).toHaveValue(EAN_AUSENTE);
    await expect(page.getByText("Nenhum produto encontrado")).toBeVisible();
  });

  test("dígito verificador errado é leitura incerta: não soma e não procura", async () => {
    await page.goto("/campo");
    await abrirLeitor();
    await definirContinuo(false);
    await ler(page, EAN_TORTO);
    await expect(page.getByRole("status").filter({ hasText: "Leitura incerta" })).toBeVisible();
    await esperarPedidoVazio(page);
    await expect(page.getByTestId("leitor")).toBeVisible();
  });

  test("digitar o código (ou leitor Bluetooth, que é teclado) e Enter", async () => {
    await page.goto("/campo");
    await abrirLeitor();
    await definirContinuo(false);
    await page.getByTestId("leitor-manual").fill(EAN_SABAO);
    await page.getByTestId("leitor-manual").press("Enter");
    await expect(page.getByText(`Adicionado: ${sabao}`)).toBeVisible();
    await page.getByRole("button", { name: "Desfazer" }).click();
  });

  test("lanterna liga e desliga quando o aparelho tem", async () => {
    await page.goto("/campo");
    await abrirLeitor();
    const lanterna = page.getByTestId("leitor-lanterna");
    await expect(lanterna).toBeVisible();
    await lanterna.click();
    await expect(lanterna).toHaveAttribute("aria-pressed", "true");
    expect(await page.evaluate(() => (window as unknown as { __tocha: boolean }).__tocha)).toBe(true);
    await lanterna.click();
    await expect(lanterna).toHaveAttribute("aria-pressed", "false");
  });

  test("câmera negada: explica como liberar e o campo de digitar continua valendo", async () => {
    await page.goto("/campo");
    await page.evaluate(() => ((window as unknown as { __camera: string }).__camera = "negada"));
    await abrirLeitor();
    const msg = page.getByTestId("leitor-sem-camera");
    await expect(msg).toContainText("A câmera está bloqueada");
    await expect(msg).toContainText("Permissões");
    await expect(msg.getByRole("button", { name: "Tentar novamente" })).toBeVisible();
    if (toque) await verificaLayout(page, LAYOUT);
    await page.getByTestId("leitor-manual").fill(EAN_SABAO);
    await page.getByTestId("leitor-manual").press("Enter");
    await expect(page.getByText(`Adicionado: ${sabao}`)).toBeVisible();
    await page.getByRole("button", { name: "Desfazer" }).click();
    // liberou a câmera: «Tentar novamente» volta a ler
    await abrirLeitor();
    await expect(page.getByTestId("leitor")).toHaveAttribute("data-fase", "negada");
    await page.evaluate(() => ((window as unknown as { __camera: string }).__camera = "ok"));
    await page.getByRole("button", { name: "Tentar novamente" }).click();
    await expect(page.getByTestId("leitor")).toHaveAttribute("data-fase", "lendo");
  });

  test("sem sinal: o leitor casa com o catálogo guardado no aparelho", async () => {
    await page.goto("/campo");
    await expect.poll(() => itensNoAparelho(page), { timeout: 20_000 }).toBeGreaterThanOrEqual(5);
    // só a API cai (o servidor de desenvolvimento da web segue de pé): é o que o leitor precisa para provar que não depende dela
    await ctx.route("**/v1/**", (r) => r.abort("internetdisconnected"));
    try {
      await abrirLeitor();
      await definirContinuo(false);
      await ler(page, ITF_UNID);
      await expect(page.getByText(new RegExp(`(Adicionado|Quantidade aumentada em 1): ${unidade}`))).toBeVisible();
      await page.getByRole("button", { name: "Desfazer" }).click();
    } finally {
      await ctx.unroute("**/v1/**");
    }
  });
});
