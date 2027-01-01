import { expect, test } from "@playwright/test";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { ateRevisar, continuar, escolherCliente } from "./helpers/pedido-passos";
import { escolherOpcaoToque } from "./helpers/campos";
import { cadastrarEmpresa, emailUnico, apiLogada } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// OE-11: condições de pagamento (Configurações › Condições de pagamento), escolha na venda (padrão do cliente), parcelas geradas
// pela condição e desconto por antecipação sugerido na baixa. Roda no computador e nos perfis de toque (mobile-*.spec.ts).


test("condições de pagamento: cadastro com simulação, venda pela condição e desconto na baixa", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const touch = perfil(info).toque;
  const minimo = touch ? 44 : 0;
  const email = emailUnico("cond", info);
  await cadastrarEmpresa(page, "Condicoes E2E", email, { nome: "Admin Condicoes" });
  const { cabecalho: headers, get } = await apiLogada(page.request, email);

  // ---- Configurações › Condições de pagamento: estado vazio e criação com simulação ----
  await page.goto("/configuracoes/condicoes-pagamento");
  await expect(page.getByRole("heading", { level: 1, name: "Condições de pagamento" })).toBeVisible();
  await expect(page.getByText(/Por enquanto, apenas "parcelas iguais"/)).toBeVisible();
  await verificaLayout(page, { minimo });
  await page.getByRole("link", { name: "Criar condição" }).click();
  await expect(page.getByTestId("condicao-editar")).toBeVisible();
  await page.getByTestId("condicao-nome").fill("30/60/90 com 5 %");
  await page.getByRole("button", { name: "Adicionar parcela" }).click();
  await page.getByRole("button", { name: "Adicionar parcela" }).click();
  await expect(page.getByTestId("condicao-parcela")).toHaveCount(3);
  await page.getByLabel("Dias da parcela 1", { exact: true }).fill("30");
  await page.getByTestId("partes-iguais").click();
  await expect(page.getByLabel("Percentual da parcela 3", { exact: true })).toHaveValue("33,34");
  await expect(page.getByTestId("condicao-soma")).toContainText("100,00 %");
  await expect(page.getByTestId("simulacao-parcela")).toHaveCount(3);
  await expect(page.getByTestId("simulacao-total")).toContainText("1.000,00");
  // soma que não fecha: a tela diz quanto falta e o servidor também recusa
  await page.getByLabel("Percentual da parcela 3", { exact: true }).fill("28,34");
  await expect(page.getByTestId("condicao-soma")).toContainText("Faltam 5 % para totalizar 100 %");
  await page.getByTestId("salvar-condicao").click();
  await expect(page.getByTestId("condicao-editar").getByText(/Faltam 5.00 %/)).toBeVisible();
  await page.getByLabel("Percentual da parcela 3", { exact: true }).fill("33,34");
  // desconto por antecipação de 5 % até o vencimento
  await page.getByRole("switch", { name: "Conceder desconto por antecipação" }).click();
  await page.getByTestId("desconto-pct").fill("5");
  await expect(page.getByText("Desconto por antecipação").first()).toBeVisible();
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });
  await page.getByTestId("salvar-condicao").click();
  await expect(page.getByText(/Condição "30\/60\/90 com 5 %" salva\./)).toBeVisible();
  await expect(page.getByTestId("condicao-linha")).toHaveCount(1);
  await expect(page.getByTestId("condicao-linha")).toContainText("33,33 % + 33,33 % + 33,34 %");
  await expect(page.getByTestId("condicao-linha")).toContainText("Desconto 5 %");
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });
  const condicoes = await get("/financeiro/condicoes-pagamento");
  expect(condicoes).toHaveLength(1);
  const condId = condicoes[0].id as string;

  // ---- Cliente com a condição como padrão, produto e venda pela condição ----
  const lojas = await get("/lojas");
  const cliente = await page.request.post("/v1/clientes", { headers, data: { tipo_pessoa: "PF", nome: "Cliente Condicao", condicao_pagamento_id: condId } });
  expect(cliente.ok(), await cliente.text()).toBeTruthy();
  const produto = await page.request.post("/v1/produtos", { headers, data: { nome: "Produto Condicao", custo: "10,00", lojas: [{ loja_id: lojas[0].id, atual: "8" }] } });
  expect(produto.ok()).toBeTruthy();

  await page.goto("/vendas/novo?completo=1");
  await escolherCliente(page, "Cliente Condicao");
  await continuar(page); // pedido em passos: itens no passo 2, pagamento no passo 3
  const nomeBusca = "Buscar produto por nome, código ou leitor";
  await escolherOpcaoToque(page, touch, nomeBusca, "Produto Condicao", /Produto Condicao/);
  await page.getByRole("textbox", { name: "Valor de Produto Condicao", exact: true }).fill("100,00");
  await continuar(page);
  // a condição padrão do cliente vem escolhida (mas só vale depois de confirmar)
  await expect(page.getByTestId("condicao-pagamento")).toHaveValue(condId);
  // as 3 parcelas vêm da condição, com o resto de centavos na última e o desconto por antecipação
  await expect(page.getByLabel("Valor da parcela 3", { exact: true })).toHaveValue("33,34");
  await expect(page.getByLabel("Valor da parcela 1", { exact: true })).toHaveValue("33,33");
  // no toque as parcelas viram cartões (sem cabeçalho de coluna): o rótulo vem do data-label da célula
  if (touch) await expect(page.locator('td[data-label="Desconto por antecipação"]').first()).toBeVisible();
  else await expect(page.getByRole("columnheader", { name: "Desconto por antecipação" })).toBeVisible();
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });
  await ateRevisar(page);
  await page.getByTestId("salvar-pedido").click();
  await expect(page).toHaveURL(/\/vendas\/[0-9a-f-]+$/);
  const vendaId = page.url().split("/").pop()!;
  const venda = await get(`/vendas/${vendaId}`);
  expect(venda.condicao_pagamento_id).toBe(condId);
  expect(venda.parcelas).toHaveLength(3);
  expect(venda.parcelas[2].valor).toBe("33.34");
  expect(venda.parcelas[1].desconto_pct).toBe("5.00");

  // a venda lança as contas a receber (situação que lança financeiro); a parcela 2 vence daqui a 60 dias
  const sits = await get("/situacoes-pedido");
  const concretizada = sits.find((s: { etapa: string; nome: string }) => s.etapa === "venda" && s.nome === "Concretizada");
  const mv = await page.request.put(`/v1/vendas/${vendaId}/situacao`, { headers, data: { situacao_id: concretizada.id } });
  expect(mv.ok(), await mv.text()).toBeTruthy();
  const contas = (await get(`/financeiro/contas-a-receber?origem=venda&origem_id=${vendaId}&per_page=10`)).items as { id: string; parcela: number }[];
  expect(contas).toHaveLength(3);
  const p2 = contas.find((c) => c.parcela === 2)!;

  // ---- baixa: o desconto por antecipação vem sugerido (5 % de 33,33) e a pessoa pode editar ----
  await page.goto(`/financeiro/contas-a-receber/${p2.id}`);
  await page.getByTestId("baixar").click();
  await expect(page.getByTestId("baixa-desconto-antecipacao")).toContainText("Pagamento antecipado");
  await expect(page.getByTestId("baixa-desconto")).toHaveValue("1,67");
  await verificaLayout(page, { minimo });
  await page.getByTestId("confirmar-baixa").click();
  await expect(page.getByText(/Lançamento nº \d+ quitado/)).toBeVisible();
  const baixas = (await get(`/financeiro/contas-a-receber/${p2.id}`)).baixas as { desconto: string }[];
  expect(baixas[0].desconto).toBe("1.67");
});
