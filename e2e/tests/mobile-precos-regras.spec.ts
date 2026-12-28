import { expect, test } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { ateRevisar, continuar, escolherCliente } from "./helpers/pedido-passos";
import { escolherOpcaoToque } from "./helpers/campos";
import { perfil } from "./helpers/perfil";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// OE-24: regras de preço por tabela (quantidade mínima) e o pedido que aplica o preço e mostra a origem.
// Roda em todos os perfis: no toque as buscas abrem em folha (isMobile) e os alvos têm 44 px.

test("regra «a partir de 12» na tabela e no pedido", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const touch = perfil(info).toque;
  const email = emailUnico("regras", info);
  await cadastrarEmpresa(page, "Mercado Regras", email, { nome: "Admin Regras" });
  const { get, post } = await apiLogada(page.request, email);
  const loja = (await get("/lojas"))[0].id;
  await post("/clientes", { tipo_pessoa: "PJ", nome: "Mercado Serra", razao_social: "Comercial Serra Ltda", email: `cliente.${info.project.name}.${Date.now()}@nitrous.test` });
  // com unidade: a origem do preço mostra a quantidade com a sigla («a partir de 12 un»)
  const un = ((await get("/unidades")) as { id: string; sigla: string }[]).find((u) => u.sigla === "UN")!.id;
  await post("/produtos", { nome: "Arroz 5 kg", unidade_id: un, custo: "10,00", lojas: [{ loja_id: loja, atual: "100" }] });
  await post("/tabelas-preco", { nome: "Atacado", lucro_pct: "10", forma_utilizacao: "regras", lojas: [loja] });

  // a regra, pela tela da tabela
  await page.goto("/itens/auxiliares");
  await page.getByRole("button", { name: "Regras de preço de Atacado" }).click();
  await page.getByRole("button", { name: "Nova regra" }).click();
  await page.getByLabel("A partir de (quantidade)").fill("12");
  await page.getByLabel("Valor unitário (R$)").fill("11,50");
  await verificaLayout(page, { minimo: touch ? 44 : 0 });
  await page.getByRole("button", { name: "Salvar regra" }).click();
  await expect(page.getByText("Regra salva").first()).toBeVisible();
  await expect(page.getByRole("dialog").getByText("Todos os itens").first()).toBeVisible();

  // o pedido: a quantidade troca o preço e mostra de onde veio
  await page.goto("/orcamentos/novo?completo=1");
  await escolherCliente(page, "Serra", /Mercado Serra/);
  await continuar(page);
  const nomeBusca = "Buscar produto por nome, código ou leitor";
  await escolherOpcaoToque(page, touch, nomeBusca, "Arroz", /Arroz 5 kg/);
  const valor = page.getByRole("textbox", { name: "Valor de Arroz 5 kg", exact: true });
  await expect(valor).toHaveValue(/13/);
  await expect(page.getByTestId("preco-origem")).toHaveCount(0);
  await page.getByLabel("Quantidade de Arroz 5 kg").fill("12");
  await expect(valor).toHaveValue(/11[,.]50/);
  await expect(page.getByTestId("preco-origem")).toContainText("Tabela Atacado · a partir de 12 un");
  await verificaLayout(page, { minimo: touch ? 44 : 0 });
  // preço digitado é manual: a quantidade não mexe mais nele
  await valor.fill("12,00");
  await page.getByLabel("Quantidade de Arroz 5 kg").fill("20");
  await expect(valor).toHaveValue(/12/);
  await page.getByLabel("Quantidade de Arroz 5 kg").fill("12");
  await valor.fill("11,50");
  await ateRevisar(page);
  await page.getByTestId("salvar-pedido").click();
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Orçamento nº 1");
});
