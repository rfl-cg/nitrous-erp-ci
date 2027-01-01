import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { clienteApi, SENHA, entrar } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { medirLayout, type OpcoesLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// OE-21: custo médio por loja e histórico de reavaliação. Roda no computador e nos perfis de toque (nada amarrado ao nome do
// perfil: o que muda vem de `isMobile` e da largura). Cobre a tela «Custo por loja», a aba da ficha do produto e a reavaliação.

test("custo por loja: lado a lado, histórico na ficha e reavaliação com motivo", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const a = await empresaPorApi(request, { prefixo: "custo", empresa: "Custo Loja E2E", nome: "Dono Custo", base }, info);
  const email = a.email;
  const toque = perfil(info).toque;
  const layout = async (o: OpcoesLayout = {}) => {
    const problemas = await medirLayout(page, o);
    expect(toque ? problemas : problemas.filter((x) => x.startsWith("rolagem"))).toEqual([]);
  };

  // preparo pela API: regra «médio», duas lojas, um produto comprado em cada uma por preços diferentes
  const cfg = await a.get("/estoque/configuracoes");
  await a.put("/estoque/configuracoes", { ...cfg, custo_compra: "medio" });
  const lojaA = (await a.get("/lojas"))[0].id as string;
  const lojaB = (await a.post("/lojas", { nome: "Loja Norte" })).id as string;
  const rb = await request.post(base + "/v1/auth/login", { data: { email, senha: SENHA, loja_id: lojaB } });
  expect(rb.ok(), await rb.text()).toBeTruthy();
  const b = clienteApi(request, { Authorization: `Bearer ${((await rb.json()) as { access_token: string }).access_token}` }, { base });
  const unidades = await a.get("/unidades");
  const produto = async (nome: string, codigo: string) =>
    a.post("/produtos", { nome, codigo, unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", valor_venda: "20,00", lojas: [{ loja_id: lojaA, atual: "0" }] });
  const detergente = await produto("Detergente Neutro 500 ml", "DET-001");
  await produto("Creme Hidratante 200 ml", "CRE-007");
  const forn = await a.post("/fornecedores", {
    tipo_pessoa: "PJ", nome: "Distribuidora Custo", razao_social: "Distribuidora Custo LTDA", documento: "04221987000125", ie: "203887769", tipo_contribuinte: 1,
    email: "dist@nitrous.test", telefone: "(75) 3221-6181",
    enderecos: [{ cep: "44001-000", logradouro: "Rua das Flores", numero: "120", bairro: "Centro", cidade: "Feira de Santana", uf: "BA" }],
  });
  const comprar = (cli: Pick<typeof a, "post">, item: string, qtd: string, custo: string) =>
    cli.post("/compras-produtos", { fornecedor_id: forn.id, data_emissao: hoje(), itens: [{ item_id: item, quantidade: qtd, custo_unit: custo }] });
  await comprar(a, detergente.id, "12", "2,10"); // Loja principal: R$ 2,10
  await comprar(b, detergente.id, "10", "2,34"); // Loja Norte: R$ 2,34

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // 1. a tela: cada loja com o custo dela, a diferença e o valor do estoque por loja
  await page.goto("/estoque/custos");
  await expect(page.getByRole("heading", { level: 1, name: "Custo por loja" })).toBeVisible();
  const resumo = page.getByTestId("resumo-custos");
  await expect(resumo).toContainText("Produtos com custo diferente");
  await expect(resumo).toContainText("de 1 conferidos");
  await expect(resumo).toContainText("R$ 25,20"); // 12 × 2,10
  await expect(resumo).toContainText("R$ 23,40"); // 10 × 2,34
  await expect(page.getByText("Detergente Neutro 500 ml").first()).toBeVisible();
  await expect(page.getByText("R$ 2,10").first()).toBeVisible();
  await expect(page.getByText("R$ 2,34").first()).toBeVisible();
  await expect(page.getByText("+11,4 %").first()).toBeVisible();
  await expect(page.getByText("Creme Hidratante 200 ml")).toHaveCount(0); // sem saldo nem custo em nenhuma loja: não entra
  await layout();
  // «Só com diferença» liga e desliga sem esconder o produto que tem diferença
  await page.getByTestId("so-diferenca").click();
  await expect(page.getByText("Detergente Neutro 500 ml").first()).toBeVisible();
  await expect(page.getByTestId("so-diferenca")).toHaveAttribute("aria-pressed", "true");
  await page.getByTestId("so-diferenca").click();

  // 2. «Histórico» abre a ficha na aba «Custo por loja»: custo atual de cada loja, curva e histórico
  if (perfil(info).celular) {
    await page.getByTestId("custo-produto").filter({ hasText: "Detergente Neutro 500 ml" }).click();
  } else {
    await page.getByRole("link", { name: /Histórico de custo de Detergente/ }).first().click();
  }
  const painel = page.getByTestId("custo-painel");
  await expect(painel).toBeVisible();
  await expect(painel.getByTestId(`custo-loja-${lojaA}`)).toContainText("R$ 2,10");
  await expect(painel.getByTestId(`custo-loja-${lojaB}`)).toContainText("R$ 2,34");
  await expect(painel.getByRole("img", { name: /Custo médio da .* nos últimos 90 dias/ })).toBeVisible();
  await expect(painel.getByTestId("custo-mudanca")).toHaveCount(1);
  await expect(painel.getByText("Compra", { exact: true }).first()).toBeVisible();
  await layout();
  await painel.getByTestId(`custo-loja-${lojaB}`).click();
  await expect(painel.getByText(/Custo médio da Loja Norte/)).toBeVisible();

  // 3. reavaliação: motivo e custo são obrigatórios, a mensagem aparece no campo
  await painel.getByTestId("reavaliar-custo").click();
  const dialogo = page.getByRole("dialog", { name: "Reavaliar custo" });
  await expect(dialogo.getByLabel("Custo atual")).toHaveValue(/2,34/);
  await dialogo.getByTestId("confirmar-reavaliacao").click();
  await expect(dialogo.getByText("Informe o novo custo (zero ou mais).")).toBeVisible();
  await expect(dialogo.getByText("Informe o motivo da reavaliação.")).toBeVisible();
  await dialogo.getByLabel("Novo custo").fill("2,81");
  await expect(dialogo.getByText(/O valor do estoque é alterado em/)).toContainText("R$ 4,70"); // 10 × (2,81 − 2,34)
  await dialogo.getByLabel("Motivo da reavaliação").fill("Correção da nota de compra 905 (frete rateado)");
  await layout({ formularios: true });
  await dialogo.getByTestId("confirmar-reavaliacao").click();
  await expect(page.getByText("Custo reavaliado.")).toBeVisible();
  await expect(painel.getByTestId(`custo-loja-${lojaB}`)).toContainText("R$ 2,81");
  await expect(painel.getByTestId("custo-mudanca")).toHaveCount(2);
  await expect(painel.getByText("Reavaliação manual").first()).toBeVisible();
  await expect(painel.getByText(/Correção da nota de compra 905/).first()).toBeVisible();
  // a loja principal não mudou e o custo da empresa também não é tocado
  await expect(painel.getByTestId(`custo-loja-${lojaA}`)).toContainText("R$ 2,10");
  await layout();

  // 4. de volta à lista: o custo novo, a nova diferença e a contagem de reavaliações
  await page.goto("/estoque/custos");
  await expect(page.getByText("R$ 2,81").first()).toBeVisible();
  await expect(page.getByText("+33,8 %").first()).toBeVisible(); // (2,81 − 2,10) ÷ 2,10
  await expect(page.getByTestId("resumo-custos")).toContainText("Reavaliações (30 dias)");
  await expect(page.getByTestId("resumo-custos")).toContainText("R$ 28,10"); // 10 × 2,81
});
