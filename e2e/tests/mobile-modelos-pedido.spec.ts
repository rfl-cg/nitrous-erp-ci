import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { continuar, escolherCliente } from "./helpers/pedido-passos";
import { escolherOpcaoToque } from "./helpers/campos";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// MOD-01: modelos de orçamento e de venda. Cadastro do modelo em Vendas > Opções auxiliares, e «Começar de um modelo» no
// formulário do orçamento (linhas com o preço de agora e observações). Roda no computador e nos perfis de toque.

test("modelos de pedido: cadastro e começar um orçamento já preenchido", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { email, get, post } = await empresaPorApi(request, { prefixo: "modelos", empresa: "Modelos E2E", nome: "Dono Modelos", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const tabela = (await get("/tabelas-preco"))[0].id as string; // produto: o preço vem da tabela (valor_venda só vale para serviço)
  const produto = (nome: string, valor: string) =>
    post("/produtos", { nome, unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", precos: [{ tabela_id: tabela, valor }], lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "50" }] });
  await produto("Café do modelo", "20,00");
  await produto("Açúcar do modelo", "8,00");
  await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente do modelo", email: "cliente.modelo@nitrous.test" });
  // um segundo modelo, criado pela API
  const cha = await produto("Chá do modelo", "5,00");
  await post("/modelos-pedido", {
    etapa: "orcamento",
    nome: "Kit da API",
    observacoes: "Entrega às terças",
    itens: [{ item_id: cha.id, quantidade: "1" }],
  });


  await entrar(page, email, { exato: true, titulo: "Dono" });

  // ---- cadastro do modelo pela tela ----
  await page.goto("/vendas/auxiliares?aba=modelos");
  await expect(page.getByTestId("linha-modelo")).toHaveCount(1);
  await page.getByTestId("novo-modelo").click();
  await page.getByLabel("Nome do modelo").fill("Kit semanal");
  await escolherOpcaoToque(page, perfil(info).toque, "Buscar produto ou serviço para o modelo", "Café", /Café do modelo/);
  await escolherOpcaoToque(page, perfil(info).toque, "Buscar produto ou serviço para o modelo", "Açúcar", /Açúcar do modelo/);
  await expect(page.getByTestId("modelo-item")).toHaveCount(2);
  await page.getByLabel("Quantidade de Café do modelo").fill("3");
  await page.getByLabel("Observações do modelo", { exact: true }).fill("Combinar a entrega por telefone");
  await verificaLayout(page, { minimo: perfil(info).toque ? 44 : 0, formularios: true }); // 44 px só no toque
  await page.getByTestId("salvar-modelo").click();
  await expect(page.getByTestId("linha-modelo")).toHaveCount(2);
  await expect(page.getByText("Kit semanal")).toBeVisible();

  // ---- começar um orçamento de um modelo (o preço é o da tabela de agora: o modelo não guarda preço) ----
  await page.goto("/orcamentos/novo?completo=1");
  await escolherCliente(page, "Cliente do modelo");
  await continuar(page); // os itens ficam no passo 2
  const faixa = page.getByTestId("comecar-de-modelo");
  await expect(faixa).toBeVisible();
  await faixa.getByRole("combobox", { name: "Iniciar a partir de um modelo" }).selectOption({ label: "Kit semanal (2 itens)" });
  await expect(page.getByLabel("Quantidade de Café do modelo")).toHaveValue("3");
  await expect(page.getByLabel("Valor de Café do modelo")).toHaveValue("20,00");
  await expect(page.getByLabel("Quantidade de Açúcar do modelo")).toHaveValue("1");
  await expect(page.getByLabel("Valor de Açúcar do modelo")).toHaveValue("8,00");
  await verificaLayout(page, { minimo: perfil(info).toque ? 44 : 0 });

  // o segundo modelo entra na mesma lista e soma na linha
  await faixa.getByRole("combobox", { name: "Iniciar a partir de um modelo" }).selectOption({ label: "Kit da API (1 item)" });
  await expect(page.getByLabel("Quantidade de Chá do modelo")).toHaveValue("1");
});
