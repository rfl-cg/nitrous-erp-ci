import { expect, test } from "@playwright/test";
import { abrirDados, irAoPasso } from "./helpers/pedido-passos";
import { semRolagemLateral } from "./helpers/layout";
import { hoje as hojeBR } from "./datas";
import { apiLogada, emailUnico, cadastrarEmpresa } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// UX-29: os seletores de vendedor e de entregador oferecem só os funcionários ativos, mais o já escolhido (`ativosOuAtual`).
// - Vendas › Entregas › Nova carga: o entregador inativado pela API não aparece (o servidor o recusaria com 422).
// - A venda antiga com vendedor inativo abre com o nome dele no seletor e salva sem trocar.
// Roda no desktop e nos perfis de toque.

test("vendedor e entregador inativos: fora da escolha nova, mantidos na venda antiga", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const email = emailUnico("func.inativos", info);
  await cadastrarEmpresa(page, "Funcionarios Inativos E2E", email, { nome: "Admin Inativos" });
  const api = await apiLogada(page.request, email);

  // ---- preparo: três funcionários, uma venda com a vendedora Carla; depois Bruno e Carla são inativados ----
  const lojaId = (await api.get("/lojas"))[0].id as string;
  const tabela = ((await api.get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const item = (await api.post("/produtos", { nome: "Arroz Inativos", custo: "3,00", precos: [{ tabela_id: tabela, valor: "10.00" }], lojas: [{ loja_id: lojaId, atual: "50" }] })).id as string;
  const formas = (await api.get("/formas-pagamento")) as { id: string }[];
  const funcionario = async (nome: string) => (await api.post("/funcionarios", { nome, lojas: [lojaId], acesso: { permitir: false } })).id as string;
  await funcionario("Ana Ativa");
  const bruno = await funcionario("Bruno Inativo");
  const carla = await funcionario("Carla Vendedora Antiga");
  const cli = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Inativos", enderecos: [{ principal: true, logradouro: "Rua Alfa", numero: "10", bairro: "Barra", cidade: "Salvador", uf: "BA" }] })).id as string;
  const hoje = hojeBR();
  const venda = (await api.post("/vendas", { cliente_id: cli, data: hoje, vendedor_id: carla, prazo_entrega: hoje, itens: [{ item_id: item, quantidade: "1" }], parcelas: [{ vencimento: hoje, valor: "10,00", forma_id: formas[0]!.id }] })).id as string;
  for (const [id, nome] of [[bruno, "Bruno Inativo"], [carla, "Carla Vendedora Antiga"]] as const) {
    await api.put(`/funcionarios/${id}`, { nome, lojas: [lojaId], acesso: { permitir: false }, ativo: false });
  }

  // ---- Nova carga: o entregador inativo não aparece, o ativo sim ----
  await page.goto("/vendas/entregas");
  await page.getByTestId("entregas-nova-carga").click();
  const entregador = page.getByTestId("entregas-entregador");
  await expect(entregador.locator("option", { hasText: "Ana Ativa" })).toHaveCount(1);
  await expect(entregador.locator("option", { hasText: "Bruno Inativo" })).toHaveCount(0);
  await expect(entregador.locator("option", { hasText: "Carla Vendedora Antiga" })).toHaveCount(0);
  await semRolagemLateral(page);
  await page.keyboard.press("Escape");

  // ---- a venda antiga: a vendedora inativa continua no seletor, escolhida, e a venda salva ----
  await page.goto(`/vendas/${venda}/editar`);
  await irAoPasso(page, 1);
  await abrirDados(page);
  const vendedor = page.getByLabel("Vendedor", { exact: true });
  await expect(vendedor).toHaveValue(carla);
  await expect(vendedor.locator("option:checked")).toHaveText("Carla Vendedora Antiga");
  await expect(vendedor.locator("option", { hasText: "Bruno Inativo" })).toHaveCount(0);
  await expect(vendedor.locator("option", { hasText: "Ana Ativa" })).toHaveCount(1);
  await semRolagemLateral(page);
  await page.getByTestId("salvar-pedido").click();
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Venda nº");
  expect((await api.get(`/vendas/${venda}`)).vendedor_id).toBe(carla);
});
