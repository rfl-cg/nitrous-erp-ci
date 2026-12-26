import { expect, test, type Locator, type Page, type TestInfo } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { entrar } from "./helpers/empresa";
import { assentar } from "./helpers/esperas";
import { aplicarTema, emTodasAsLarguras, semRolagemLateral } from "./helpers/layout";
import { montarPedido } from "./helpers/pedido-passos";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// Linha de produto (26/12/2026, docs/DESIGN-UI.md §2): foto sempre; «Quantidade», «Preço» e «Total» cada um com o título; nunca «×»; número
// nunca cortado. Venda, revisão do vendedor, compra e transferência, nos perfis de toque e no computador, claro e escuro.

// PNG de 1×1 pixel: basta para o servidor gerar a miniatura
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64");
const COM_FOTO = "Cadeira de escritório ergonômica com apoio lombar ajustável";
const SEM_FOTO = "Caneta azul";

/** A gaveta é <aside> no computador e folha (dialog) no toque. */
const gaveta = (page: Page, nome: string) => page.getByRole("dialog", { name: nome }).or(page.getByRole("complementary", { name: nome }));

/** Cada número aparece inteiro: nada cortado dentro da própria caixa nem fora da janela. */
async function numerosInteiros(page: Page, linha: Locator) {
  const largura = page.viewportSize()!.width;
  for (const dd of await linha.getByRole("definition").all()) {
    await dd.scrollIntoViewIfNeeded();
    const m = await dd.evaluate((e) => ({ sobra: e.scrollWidth - e.clientWidth, esq: e.getBoundingClientRect().left, dir: e.getBoundingClientRect().right }));
    expect(m.sobra, `número cortado: ${await dd.innerText()}`).toBeLessThanOrEqual(1);
    expect(m.esq).toBeGreaterThanOrEqual(0);
    expect(m.dir).toBeLessThanOrEqual(largura + 1);
  }
}

/** Captura nos dois temas (vai para o relatório do Playwright); no computador, também em 1920 e 1366 px. */
async function capturar(page: Page, info: TestInfo, nome: string, toque: boolean) {
  await emTodasAsLarguras(
    page,
    async ({ width, tema }) => {
      await assentar(page);
      await info.attach(`${nome}-${width}-${tema}`, { body: await page.screenshot(), contentType: "image/png" });
    },
    toque ? { larguras: [page.viewportSize()!.width], redimensionar: false } : { larguras: [1920, 1366] },
  );
  await aplicarTema(page, "light");
}

async function conferirLinhas(page: Page, lista: Locator, titulos: string[]) {
  const cadeira = lista.locator(".lp").filter({ hasText: COM_FOTO });
  const caneta = lista.locator(".lp").filter({ hasText: SEM_FOTO });
  for (const linha of [cadeira, caneta]) {
    await expect(linha.getByRole("term")).toHaveText(titulos);
    await numerosInteiros(page, linha);
  }
  await expect(cadeira.getByTestId("campo-foto").locator("img")).toBeVisible();
  // sem foto, a caixa continua lá, com o ícone
  await expect(caneta.getByTestId("campo-foto").locator("svg")).toBeVisible();
  await expect(cadeira).toContainText(/R\$\s12\.345,67/);
  await expect(lista).not.toContainText("×");
}

test("linha de produto: foto, títulos e números inteiros em venda, revisão, compra e transferência", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.outro(300_000));
  const { toque } = perfil(info);
  const api = await empresaPorApi(request, { prefixo: "linha", empresa: "Linha de Produto E2E", nome: "Dono Linha", base }, info);
  const { email, get, post, cabecalho } = api;
  const loja = (await get("/lojas"))[0].id;
  const tabela = (await get("/tabelas-preco")).find((t: { padrao: boolean }) => t.padrao).id;
  const unidade = (await get("/unidades")).find((u: { sigla: string }) => u.sigla === "UN").id;
  const produto = (nome: string, valor: string) =>
    post("/produtos", { nome, unidade_id: unidade, custo: "5,00", precos: [{ tabela_id: tabela, valor }], lojas: [{ loja_id: loja, atual: "500" }] });
  const cadeira = await produto(COM_FOTO, "12345.67");
  const caneta = await produto(SEM_FOTO, "27.90");
  const foto = await request.post(`${base}/v1/produtos/${cadeira.id}/fotos`, { headers: cabecalho, multipart: { arquivo: { name: "cadeira.png", mimeType: "image/png", buffer: PNG } } });
  expect(foto.ok(), await foto.text()).toBeTruthy();
  const cliente = `Mercado da Praça ${info.project.name}`;
  const clienteId = (await post("/clientes", { tipo_pessoa: "PF", nome: cliente, documento: "52998224725" })).id;
  const venda = await post("/vendas", { cliente_id: clienteId, data: "2026-12-20", itens: [{ item_id: cadeira.id, quantidade: "1" }, { item_id: caneta.id, quantidade: "30" }] });
  const fornecedor = (await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Móveis Sul", razao_social: "Móveis Sul Ltda", documento: "11444777000161" })).id;
  const situacao = (await get("/situacoes-compra"))[0].id;
  const compra = await post("/compras-produtos", {
    fornecedor_id: fornecedor,
    data_emissao: "2026-12-20",
    situacao_id: situacao,
    itens: [{ item_id: cadeira.id, quantidade: "1", custo_unit: "12345,67" }, { item_id: caneta.id, quantidade: "30", custo_unit: "1,50" }],
  });
  const filial = (await post("/lojas", { nome: "Filial Centro" })).id;
  const transferencia = await post("/transferencias", { loja_origem_id: loja, loja_destino_id: filial, itens: [{ item_id: cadeira.id, quantidade: "1" }, { item_id: caneta.id, quantidade: "30" }] });

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // ---- venda ----
  await page.goto(`/vendas/${venda.id}`);
  await page.getByRole("tab", { name: "Itens" }).click();
  const itens = page.locator("ul.lp-lista").first();
  await conferirLinhas(page, itens, ["Quantidade", "Preço", "Total"]);
  await expect(itens.locator(".lp").filter({ hasText: SEM_FOTO })).toContainText(/Quantidade\s*30\s*Preço\s*R\$\s27,90\s*Total\s*R\$\s837,00/);
  await semRolagemLateral(page, { mensagem: "rolagem lateral na venda" });
  await capturar(page, info, "venda", toque);
  await aplicarTema(page, "dark");
  await conferirLinhas(page, itens, ["Quantidade", "Preço", "Total"]);
  await aplicarTema(page, "light");

  // ---- compra (gaveta) ----
  await page.goto(`/estoque/compras-produtos?compra=${compra.id}`);
  const gavetaCompra = gaveta(page, "Compra");
  await conferirLinhas(page, gavetaCompra, ["Quantidade", "Preço", "Total"]);
  await capturar(page, info, "compra", toque);

  // ---- transferência (gaveta) ----
  await page.goto("/estoque/transferencias");
  await page.getByRole("button", { name: String(transferencia.numero), exact: true }).click();
  const gavetaTransferencia = gaveta(page, "Transferência");
  const cadeiraTransf = gavetaTransferencia.locator(".lp").filter({ hasText: COM_FOTO });
  await expect(cadeiraTransf.getByRole("term").first()).toHaveText("Quantidade");
  await expect(cadeiraTransf.getByTestId("campo-foto").locator("img")).toBeVisible();
  await numerosInteiros(page, cadeiraTransf);
  await expect(gavetaTransferencia).not.toContainText("×");
  await capturar(page, info, "transferencia", toque);

  // ---- revisão do vendedor ----
  await montarPedido(page, cliente, COM_FOTO);
  const revisao = page.locator("ul.lp-lista").first();
  const linhaRevisao = revisao.locator(".lp").filter({ hasText: COM_FOTO });
  await expect(linhaRevisao.getByRole("term")).toHaveText(["Quantidade", "Preço", "Total"]);
  await expect(linhaRevisao.getByTestId("campo-foto").locator("img")).toBeVisible();
  await expect(linhaRevisao).toContainText(/R\$\s12\.345,67/);
  await numerosInteiros(page, linhaRevisao);
  await expect(revisao).not.toContainText("×");
  await semRolagemLateral(page, { mensagem: "rolagem lateral na revisão do pedido" });
  await capturar(page, info, "revisao-vendedor", toque);
  expect(0, "temporário: força o envio do relatório com as capturas").toBe(1);
});
