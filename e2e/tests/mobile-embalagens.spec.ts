import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { verificaLayout, semRolagemLateral, aplicarTema } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { ateRevisar, continuar, escolherCliente, irAoPasso } from "./helpers/pedido-passos";
import { escolherOpcaoToque } from "./helpers/campos";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { abrirSecao } from "./helpers/pedido-celular";
import { abrirParteDoItem } from "./helpers/cadastro";

// OE-10: embalagens, vários códigos de barras e unidades de compra e venda. Roda no computador e nos perfis de toque.
// Cadastro da embalagem na ficha do produto, código repetido recusado, venda pelo código da caixa (a linha entra na embalagem e
// converte para a unidade base) e compra em caixas com a conta à vista.

// EAN-13 válidos (o dígito verificador é conferido no cadastro)
const EAN_UN = "7891000100103";
const ean13 = (b12: string) => b12 + ((10 - (b12.split("").reduce((s, d, i) => s + Number(d) * (i % 2 ? 3 : 1), 0) % 10)) % 10);

test("embalagens: cadastro, código repetido, venda pelo código da caixa e compra em caixas", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { toque: touch, celular } = perfil(info);
  const codigoCaixa = ean13("178910001010");
  const { email, get, post, put, resposta } = await empresaPorApi(request, { prefixo: "emb", empresa: "Embalagens E2E", nome: "Dono Embalagens", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const tabela = (await get("/tabelas-preco"))[0].id as string; // produto: o preço vem da tabela (valor_venda só vale para serviço)
  const un = unidades.find((u: { sigla: string }) => u.sigla === "UN") ?? unidades[0];
  const produto = await post("/produtos", { nome: "Refrigerante Cola 2 L", unidade_id: un.id, custo: "10,00", despesas_acessorias: "0", codigo_barras: EAN_UN, precos: [{ tabela_id: tabela, valor: "3,49" }], lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "100" }] });
  const outro = await post("/produtos", { nome: "Suco de Laranja 1 L", unidade_id: un.id, custo: "5,00", despesas_acessorias: "0", codigo_barras: ean13("789100020020"), lojas: [{ loja_id: lojas[0].id, atual: "10" }] });
  await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Embalagem", email: "cliente.emb@nitrous.test" });
  const forn = await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Atacado Brasil Alimentos", razao_social: "Atacado Brasil Ltda", documento: "04221987000125", email: "atacado@nitrous.test" });
  // uma embalagem do outro produto com o código que vamos tentar repetir
  await post(`/produtos/${outro.id}/embalagens`, { nome: "Caixa suco", sigla: "CXS", fator: "6", codigo_barras: ean13("178910002020") });

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // ---- cadastro: seção Embalagens na ficha do produto ----
  await page.goto(`/itens/produtos/${produto.id}/editar`);
  await expect(page.locator("#s-emb")).toBeAttached();
  await abrirParteDoItem(page, "Estoque"); // CEL-09B: no celular o cadastro é em partes
  await page.locator("#s-emb").scrollIntoViewIfNeeded();
  await expect(page.getByText("Só a unidade")).toBeVisible();
  const descricao = page.getByPlaceholder("Aparece na loja virtual e nos orçamentos");
  await abrirParteDoItem(page, "Detalhes");
  await descricao.fill("Descrição alterada durante a edição");
  await abrirParteDoItem(page, "Estoque");
  await page.getByTestId("emb-adicionar").click();
  const dlg = page.getByRole("dialog", { name: "Nova embalagem" });
  await expect(dlg).toBeVisible();
  // código repetido (o de uma embalagem de outro produto): o erro nomeia o dono
  await dlg.getByLabel("Nome da embalagem").fill("Caixa com 12");
  await dlg.getByLabel("Sigla da embalagem").fill("cx12");
  await dlg.getByLabel("Quantidade por embalagem").fill("12");
  await dlg.getByLabel("Código de barras da embalagem").fill(ean13("178910002020"));
  await page.getByTestId("emb-salvar").click();
  await expect(dlg.getByText(/já pertence a Suco de Laranja 1 L/)).toBeVisible();
  await verificaLayout(page, { minimo: touch ? 44 : 0 });
  // código livre, com preço próprio e padrão de compra
  await dlg.getByLabel("Código de barras da embalagem").fill(codigoCaixa);
  await dlg.getByLabel("Preço de venda da embalagem").fill("39,90");
  await dlg.getByLabel("Padrão de compra").check();
  await page.getByTestId("emb-salvar").click();
  await expect(dlg).toBeHidden();
  const linhas = page.getByTestId("emb-linha");
  await expect(linhas).toHaveCount(1);
  await expect(linhas.first()).toContainText("Caixa com 12");
  await expect(linhas.first()).toContainText("CX12");
  await expect(linhas.first()).toContainText(codigoCaixa);
  await expect(linhas.first()).toContainText("Padrão de compra");
  // a «unidade de compra» do cadastro passou a ser a embalagem (o fator 12 vem do servidor)
  expect((await get(`/produtos/${produto.id}`)).fator_compra).toBe("12");
  if (touch) expect(await page.evaluate(() => innerWidth)).toBe(info.project.use.viewport!.width);
  await verificaLayout(page, { minimo: touch ? 44 : 0 });
  await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
  for (const theme of ["light", "dark"]) {
    await aplicarTema(page, theme);
    await page.locator("#s-emb").screenshot({ path: info.outputPath(`embalagens-${theme}.png`) });
  }
  await expect(descricao).toHaveValue("Descrição alterada durante a edição");
  const gravacao = page.waitForResponse((r) => r.request().method() === "PUT" && new URL(r.url()).pathname === `/v1/produtos/${produto.id}`);
  await page.getByTestId("salvar").click();
  expect((await gravacao).status()).toBe(200);
  await expect(page).toHaveURL(`/itens/produtos/${produto.id}`);
  expect((await get(`/produtos/${produto.id}`)).descricao).toBe("Descrição alterada durante a edição");
  expect((await get(`/produtos/${produto.id}`)).fator_compra).toBe("12");
  // o fardo de venda (com preço próprio) entra pela API; a ficha mostra as duas
  await post(`/produtos/${produto.id}/embalagens`, { nome: "Fardo 6 × 2 L", sigla: "FD06", fator: "6", codigo_barras: "FARDO-06", preco_venda: "20,50", uso: "venda", padrao_venda: false });
  await page.goto(`/itens/produtos/${produto.id}`);
  if (!celular) await page.getByRole("tab", { name: /^Estoque/ }).click();
  await expect(page.getByTestId("embalagens-da-ficha")).toBeVisible();
  await expect(page.getByTestId("embalagens-da-ficha")).toContainText("FD06");

  // ---- venda: ler o código da caixa traz o produto já na embalagem ----
  await page.goto("/orcamentos/novo?completo=1");
  await escolherCliente(page, "Cliente Embalagem");
  await continuar(page); // pedido em passos: os itens ficam no passo 2
  const nomeBusca = "Buscar produto por nome, código ou leitor";
  // a caixa é só de compra e venda? o uso é «ambos» por padrão: o código da caixa traz o produto e a embalagem
  await escolherOpcaoToque(page, touch, nomeBusca, codigoCaixa, /Refrigerante Cola 2 L/);
  const unidade = page.getByTestId("unidade-da-linha");
  await expect(unidade).toBeVisible();
  await expect(unidade).toHaveValue(/.+/); // a embalagem já vem escolhida
  await expect(page.getByLabel("Valor de Refrigerante Cola 2 L")).toHaveValue("39,90");
  await page.getByLabel("Quantidade de Refrigerante Cola 2 L").fill("2");
  await expect(page.getByTestId("conta-embalagem")).toContainText("2 CX12 com 12 cada: 24 UN");
  // trocar para o fardo muda o preço para o da embalagem; voltar à unidade traz o preço da unidade
  await unidade.selectOption({ label: "Fardo 6 × 2 L (FD06 · 6 UN)" });
  await expect(page.getByLabel("Valor de Refrigerante Cola 2 L")).toHaveValue("20,50");
  await expect(page.getByTestId("conta-embalagem")).toContainText("2 FD06 com 6 cada: 12 UN");
  await verificaLayout(page, { minimo: touch ? 44 : 0 });
  await continuar(page); // passo 3: pagamento
  await page.getByRole("radio", { name: /À vista/ }).click();
  await ateRevisar(page);
  await page.getByTestId("salvar-pedido").click();
  await expect(page).toHaveURL(/\/orcamentos\/[0-9a-f-]+$/);
  await expect(page.getByTestId("valor-pedido")).toContainText("41,00");
  await abrirSecao(page, info, "Itens");
  await expect(page.getByTestId("embalagem-da-linha").first()).toContainText("2 FD06");
  const orc = await get(`/orcamentos/${page.url().split("/").pop()}`);
  expect(orc.itens[0].quantidade).toBe("12"); // o pedido guarda a unidade base
  expect(orc.itens[0].embalagem_fator).toBe("6");
  expect(orc.itens[0].embalagem_quantidade).toBe("2");
  // reabrir para editar mantém a embalagem e a conta
  await page.goto(`/orcamentos/${orc.id}/editar`);
  await irAoPasso(page, 2); // o pedido salvo abre no passo 4; os itens ficam no passo 2
  await expect(page.getByTestId("conta-embalagem")).toContainText("2 FD06 com 6 cada: 12 UN");
  await expect(page.getByLabel("Valor de Refrigerante Cola 2 L")).toHaveValue("20,50");

  // ---- compra em caixas, estoque em unidades ----
  const compra = await post("/compras-produtos", { fornecedor_id: forn.id, data_emissao: hoje(), itens: [{ item_id: produto.id, quantidade: "5", custo_unit: "39,90", embalagem_id: linhasEmb(await get(`/produtos/${produto.id}/embalagens`), "CX12") }] });
  await page.goto(`/estoque/compras-produtos/${compra.id}/editar`);
  await expect(page.getByTestId("conta-embalagem")).toContainText("5 CX12 com 12 cada: 60 UN entram no estoque");
  await expect(page.getByTestId("conta-embalagem")).toContainText("custo unitário R$ 3,325");
  await verificaLayout(page, { minimo: touch ? 44 : 0 });
  const saldo = (await get(`/produtos/${produto.id}`)).lojas[0].atual as string;
  expect(Number(saldo)).toBe(160); // 100 + 60 (a venda é orçamento: não baixa)

  // ---- compra aberta numa embalagem que já foi excluída: a linha fica na caixa com que entrou e salva assim (fator-61) ----
  const detergente = await post("/produtos", { nome: "Detergente Neutro", unidade_id: un.id, custo: "2,00", despesas_acessorias: "0", precos: [{ tabela_id: tabela, valor: "3,00" }], lojas: [{ loja_id: lojas[0].id, atual: "0" }] });
  const caixaDet = await post(`/produtos/${detergente.id}/embalagens`, { nome: "Caixa com 6", sigla: "CXD", fator: "6", codigo_barras: ean13("178910003010"), uso: "compra" });
  const compraDet = await post("/compras-produtos", { fornecedor_id: forn.id, data_emissao: hoje(), itens: [{ item_id: detergente.id, quantidade: "2", custo_unit: "30,00", embalagem_id: linhasEmb(caixaDet, "CXD") }] });
  const apagou = await resposta("DELETE", `/produtos/${detergente.id}/embalagens/${linhasEmb(caixaDet, "CXD")}`);
  expect(apagou.ok(), await apagou.text()).toBeTruthy();
  await page.goto(`/estoque/compras-produtos/${compraDet.id}/editar`);
  await expect(page.getByLabel("Quantidade de Detergente Neutro")).toHaveValue("2");
  await expect(page.getByRole("checkbox", { name: "Por embalagem (com 6)" })).toBeChecked();
  await page.getByTestId("salvar-compra").click();
  await expect(page).not.toHaveURL(/\/editar$/);
  const salva = await get(`/compras-produtos/${compraDet.id}`);
  expect([salva.itens[0].quantidade, salva.itens[0].fator, salva.itens[0].unidade]).toEqual(["2", "6", "CXD"]);
  expect(Number(salva.itens[0].custo_unit)).toBeCloseTo(30, 2);

  // ---- produto sem unidade comprado em caixa e depois sem fator no cadastro: a linha também fica na caixa ----
  const pano = { nome: "Pano Multiuso", custo: "2,00", despesas_acessorias: "0", lojas: [{ loja_id: lojas[0].id, atual: "0" }] };
  const panoId = (await post("/produtos", { ...pano, fator_compra: "12" })).id as string;
  const compraPano = await post("/compras-produtos", { fornecedor_id: forn.id, data_emissao: "2026-11-10", itens: [{ item_id: panoId, quantidade: "2", custo_unit: "30,00", em_embalagem: true }] });
  const saldoPano = async () => Number((await get(`/produtos/${panoId}`)).lojas[0].atual);
  expect(await saldoPano()).toBe(24);
  // sem «atual» na edição: o saldo não é mexido pelo cadastro
  await put(`/produtos/${panoId}`, { ...pano, lojas: [{ loja_id: lojas[0].id }] });
  expect(await saldoPano()).toBe(24);
  await page.goto(`/estoque/compras-produtos/${compraPano.id}/editar`);
  await expect(page.getByLabel("Quantidade de Pano Multiuso")).toHaveValue("2");
  await expect(page.getByLabel("Valor de custo de Pano Multiuso")).toHaveValue("30,00");
  await expect(page.getByRole("checkbox", { name: "Por embalagem (com 12)" })).toBeChecked();
  await page.getByTestId("salvar-compra").click();
  await expect(page).not.toHaveURL(/\/editar$/);
  const salvaPano = await get(`/compras-produtos/${compraPano.id}`);
  expect([salvaPano.itens[0].quantidade, salvaPano.itens[0].unidade, salvaPano.itens[0].fator]).toEqual(["2", "", "12"]);
  expect([Number(salvaPano.itens[0].custo_unit), Number(salvaPano.total)]).toEqual([30, 60]);
  expect(await saldoPano()).toBe(24);

  // ---- o código da caixa só de compra não vira caixa numa venda: acha o produto, na unidade ----
  await post(`/produtos/${detergente.id}/embalagens`, { nome: "Caixa de compra 6", sigla: "CXC", fator: "6", codigo_barras: ean13("178910003027"), uso: "compra" });
  await page.goto("/orcamentos/novo?completo=1");
  await escolherCliente(page, "Cliente Embalagem");
  await continuar(page);
  await escolherOpcaoToque(page, touch, nomeBusca, ean13("178910003027"), /Detergente Neutro/);
  await expect(page.getByLabel("Quantidade de Detergente Neutro")).toBeVisible();
  await expect(page.getByTestId("conta-embalagem")).toHaveCount(0); // sem caixa na linha
  await expect(page.getByTestId("unidade-da-linha")).toHaveCount(0); // e sem escolha de embalagem: a caixa de compra não serve à venda

  // ---- etiquetas: escolher o código da caixa ----
  await page.goto(`/itens/etiquetas`);
  await page.getByLabel("Buscar produtos").fill("Refrigerante");
  const sel = page.getByTestId("etiqueta-embalagem").locator("visible=true").first();
  await expect(sel).toBeVisible();
  await sel.selectOption({ label: "Caixa com 12 (CX12 · 12 un.)" });
  await expect(page.locator("body")).toContainText(codigoCaixa);
});

function linhasEmb(ficha: { embalagens: { id: string; sigla: string }[] }, sigla: string) {
  return ficha.embalagens.find((e) => e.sigla === sigla)!.id;
}
