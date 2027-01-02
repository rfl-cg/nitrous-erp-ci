import { expect, test, type Page } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { escolherOpcaoToque } from "./helpers/campos";
import { entrar } from "./helpers/empresa";
import { verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { ateRevisar, irAoPasso } from "./helpers/pedido-passos";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// fator-61: a compra gravada mostra e guarda o fator com que entrou, mesmo que o cadastro da caixa tenha mudado. Só a escolha feita
// de novo na tela leva o fator de hoje.

const salvar = async (page: Page) => {
  await page.getByTestId("salvar-compra").click();
  await expect(page).not.toHaveURL(/\/editar$/);
};

test("compra salva de novo mantém o fator da caixa; a escolha feita de novo leva o de hoje", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { toque: touch, celular } = perfil(info);
  const { email, get, post, put } = await empresaPorApi(request, { prefixo: "fator", empresa: "Fator E2E", nome: "Dono Fator", base }, info);
  const loja = (await get("/lojas"))[0].id as string;
  const unidades = await get("/unidades");
  const un = unidades.find((u: { sigla: string }) => u.sigla === "UN") ?? unidades[0];
  const forn = await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Atacado Brasil Alimentos", razao_social: "Atacado Brasil Ltda", documento: "04221987000125", email: "atacado.fator@nitrous.test" });
  const produto = (nome: string, extra: Record<string, unknown> = {}) => ({ nome, unidade_id: un.id, custo: "2,00", despesas_acessorias: "0", lojas: [{ loja_id: loja }], ...extra });
  const comprar = async (itemId: string, linha: Record<string, unknown>) =>
    (await post("/compras-produtos", { fornecedor_id: forn.id, data_emissao: "2026-11-10", itens: [{ item_id: itemId, quantidade: "2", custo_unit: "30,00", ...linha }] })).id as string;
  const gravada = async (compra: string, item: string) => {
    const c = await get(`/compras-produtos/${compra}`);
    return [c.itens[0].fator, c.total, Number((await get(`/produtos/${item}`)).lojas[0].atual)];
  };

  // caixa do cadastro (fator de compra) e embalagem cadastrada, as duas de 12, corrigidas depois para 6
  const pano = (await post("/produtos", produto("Pano Multiuso", { fator_compra: "12" }))).id as string;
  const compraPano = await comprar(pano, { em_embalagem: true });
  const esponja = (await post("/produtos", produto("Esponja Dupla"))).id as string;
  const caixa = (await post(`/produtos/${esponja}/embalagens`, { nome: "Caixa fechada", sigla: "CXF", fator: "12", uso: "compra" })).embalagens[0].id as string;
  const compraEsponja = await comprar(esponja, { embalagem_id: caixa });
  await put(`/produtos/${pano}`, produto("Pano Multiuso", { fator_compra: "6" }));
  await put(`/produtos/${esponja}/embalagens/${caixa}`, { nome: "Caixa fechada", sigla: "CXF", fator: "6", uso: "compra" });

  // venda já lançada (itens travados), na caixa de 12, corrigida depois para 6
  const vela = (await post("/produtos", produto("Vela Perfumada", { precos: [{ tabela_id: (await get("/tabelas-preco"))[0].id, valor: "3,00" }], lojas: [{ loja_id: loja, atual: "100" }] }))).id as string;
  const caixaVenda = (await post(`/produtos/${vela}/embalagens`, { nome: "Caixa de venda", sigla: "CXV", fator: "12", uso: "venda", preco_venda: "30,00" })).embalagens[0].id as string;
  const cliente = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Fator", email: "cliente.fator@nitrous.test" });
  const venda = (await post("/vendas", { cliente_id: cliente.id, data: "2026-11-10", itens: [{ item_id: vela, quantidade: "2", embalagem_id: caixaVenda }] })).id as string;
  await put(`/produtos/${vela}/embalagens/${caixaVenda}`, { nome: "Caixa de venda", sigla: "CXV", fator: "6", uso: "venda", preco_venda: "30,00" });

  await entrar(page, email, { aguardarSaida: true });

  // ---- venda travada: a tela mostra a caixa de 12 e salvar não muda a quantidade ----
  await page.goto(`/vendas/${venda}/editar`);
  await irAoPasso(page, 2);
  await expect(page.getByTestId("conta-embalagem")).toContainText("2 CXV com 12 cada: 24 UN");
  await expect(page.getByTestId("unidade-da-linha").locator("option:checked")).toContainText("12 UN");
  await ateRevisar(page);
  await page.getByTestId("salvar-pedido").click();
  await expect(page).not.toHaveURL(/\/editar$/);
  const salvaVenda = await get(`/vendas/${venda}`);
  expect([salvaVenda.itens[0].quantidade, salvaVenda.itens[0].embalagem_fator]).toEqual(["24", "12"]);
  expect(Number((await get(`/produtos/${vela}`)).lojas[0].atual)).toBe(76);

  // ---- sem mexer na linha: a tela mostra 12 e grava 12 ----
  await page.goto(`/estoque/compras-produtos/${compraPano}/editar`);
  await expect(page.getByRole("checkbox", { name: "Por embalagem (com 12)" })).toBeChecked();
  if (celular) await page.getByRole("tab", { name: "Revisão" }).click();
  await page.getByLabel("Observações", { exact: true }).fill("Conferida na doca");
  await verificaLayout(page, { minimo: touch ? 44 : 0 });
  // FATOR-61C: a tela devolve a identidade da linha que leu; o servidor só a mantém quando ela volta no envio
  const linhaId = (await get(`/compras-produtos/${compraPano}`)).itens[0].linha_id as string;
  await salvar(page);
  expect(await gravada(compraPano, pano)).toEqual(["12", "60.00", 24]);
  expect((await get(`/compras-produtos/${compraPano}`)).itens[0].linha_id).toBe(linhaId);

  await page.goto(`/estoque/compras-produtos/${compraEsponja}/editar`);
  await expect(page.getByTestId("conta-embalagem")).toContainText("2 CXF com 12 cada: 24 UN entram no estoque");
  await expect(page.getByTestId("unidade-da-linha").locator("option:checked")).toContainText("12 UN");
  if (celular) await page.getByRole("tab", { name: "Revisão" }).click();
  await page.getByLabel("Observações", { exact: true }).fill("Conferida na doca");
  await salvar(page);
  expect(await gravada(compraEsponja, esponja)).toEqual(["12", "60.00", 24]);

  // ---- escolher de novo: a tela passa a mostrar 6 e grava 6 ----
  await page.goto(`/estoque/compras-produtos/${compraPano}/editar`);
  await page.getByRole("checkbox", { name: "Por embalagem (com 12)" }).uncheck();
  await page.getByRole("checkbox", { name: "Por embalagem (com 6)" }).check();
  await salvar(page);
  expect(await gravada(compraPano, pano)).toEqual(["6", "60.00", 12]);

  await page.goto(`/estoque/compras-produtos/${compraEsponja}/editar`);
  await page.getByTestId("unidade-da-linha").selectOption("");
  await page.getByTestId("unidade-da-linha").selectOption(caixa);
  await expect(page.getByTestId("conta-embalagem")).toContainText("2 CXF com 6 cada: 12 UN entram no estoque");
  await salvar(page);
  // trocar a unidade converte o custo (30,00 ÷ 12 × 6): a tela mostra o total novo e é ele que grava
  expect(await gravada(compraEsponja, esponja)).toEqual(["6", "30.00", 12]);
});

// Revisão do fator-61: o cadastro muda em outra aba com o formulário aberto. A recusa aparece na linha e dá para terminar sem recarregar.
test("fator trocado com o formulário aberto: o erro aparece na linha e a compra é salva sem recarregar", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { toque: touch, celular } = perfil(info);
  const { email, get, post, put } = await empresaPorApi(request, { prefixo: "fatoraba", empresa: "Fator Aba E2E", nome: "Dono Aba", base }, info);
  const loja = (await get("/lojas"))[0].id as string;
  const unidades = await get("/unidades");
  const un = unidades.find((u: { sigla: string }) => u.sigla === "UN") ?? unidades[0];
  const forn = await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Atacado Brasil Alimentos", razao_social: "Atacado Brasil Ltda", documento: "04221987000125", email: "atacado.aba@nitrous.test" });
  const produto = (nome: string, extra: Record<string, unknown> = {}) => ({ nome, unidade_id: un.id, custo: "2,00", despesas_acessorias: "0", lojas: [{ loja_id: loja }], ...extra });
  const comprar = async (itemId: string) => (await post("/compras-produtos", { fornecedor_id: forn.id, data_emissao: "2026-11-10", itens: [{ item_id: itemId, quantidade: "2", custo_unit: "30,00" }] })).id as string;
  const estoque = async (item: string) => Number((await get(`/produtos/${item}`)).lojas[0].atual);

  const pano = (await post("/produtos", produto("Pano Multiuso"))).id as string;
  const compraPano = await comprar(pano);
  const balde = (await post("/produtos", produto("Balde Reforçado", { fator_compra: "12" }))).id as string;
  const esponja = (await post("/produtos", produto("Esponja Dupla"))).id as string;
  const caixaEsponja = { nome: "Caixa fechada", sigla: "CXF", fator: "12", uso: "compra" };
  const caixa = (await post(`/produtos/${esponja}/embalagens`, caixaEsponja)).embalagens[0].id as string;
  const compraEsponja = await comprar(esponja);

  await entrar(page, email, { aguardarSaida: true });

  // caixa do cadastro: a caixinha, numa linha acrescentada agora
  await page.goto(`/estoque/compras-produtos/${compraPano}/editar`);
  await escolherOpcaoToque(page, touch, "Buscar produto por nome, código ou leitor", "Balde", /Balde Reforçado/);
  await page.getByLabel("Quantidade de Balde Reforçado").fill("1");
  await page.getByRole("checkbox", { name: "Por embalagem (com 12)" }).check();
  await put(`/produtos/${balde}`, produto("Balde Reforçado", { fator_compra: "6" }));
  await page.getByTestId("salvar-compra").click();
  await expect(page.locator(".emb-conta.neg")).toContainText("O fator desta embalagem foi alterado no cadastro");
  await page.getByRole("checkbox", { name: /Por embalagem/ }).uncheck();
  await page.getByRole("checkbox", { name: "Por embalagem (com 6)" }).check();
  await salvar(page);
  expect(await estoque(balde)).toBe(6);

  // embalagem cadastrada: a escolha da unidade
  await page.goto(`/estoque/compras-produtos/${compraEsponja}/editar`);
  const unidade = page.getByTestId("unidade-da-linha");
  await unidade.selectOption(caixa);
  await put(`/produtos/${esponja}/embalagens/${caixa}`, { ...caixaEsponja, fator: "6" });
  await page.getByTestId("salvar-compra").click();
  await expect(page.locator(".emb-conta.neg")).toContainText("O fator desta embalagem foi alterado no cadastro");
  await unidade.selectOption("");
  await expect(unidade.locator(`option[value="${caixa}"]`)).toContainText("6 UN");
  await unidade.selectOption(caixa);
  await expect(page.getByTestId("conta-embalagem")).toContainText("2 CXF com 6 cada: 12 UN entram no estoque");
  await salvar(page);
  expect(await estoque(esponja)).toBe(12);
});
