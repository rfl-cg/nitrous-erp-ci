import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { competenciaAtual, diaDoMes } from "./datas";
import { perfil } from "./helpers/perfil";
import { semRolagemLateral } from "./helpers/layout";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { entrar } from "./helpers/empresa";
import { configFiscal, configNfse, INFO_NFE_SIMPLES } from "./helpers/nfse";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { ehCelularFin, itemAcaoFin } from "./helpers/financeiro-celular";

// FIN-05: «Emitir nota de serviço» no ⋮ das contas a receber. Recebimento avulso abre o rascunho da NFS-e com o cliente, o valor
// e a descrição dele; voltar ao menu mostra «Ver nota» (a mesma nota, sem duplicar). Roda no computador e em todos os perfis de toque.

test("Contas a receber: emitir nota de serviço abre o rascunho e depois mostra Ver nota", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const p = perfil(info);
  const api = await empresaPorApi(request, { prefixo: "recnfse", empresa: "Receber NFSe E2E", nome: "Operador Nota", base }, info);
  const { email } = api;
  await api.chamar("PUT", "/fiscal/config", configFiscal("Serviços Receber Ltda", "Serviços Receber"));
  await api.chamar("PUT", "/fiscal/nfse/config", configNfse({ infoComplementar: INFO_NFE_SIMPLES }));
  const cli = await api.chamar("POST", "/clientes", { tipo_pessoa: "PJ", nome: "Mercado Serra", razao_social: "Comercial Serra Ltda", documento: "11444777000161", ie: "111222333", tipo_contribuinte: 1 });
  const forma = await formaDePagamento(api, "boleto");
  const plano = await planoDeContas(api, "receita");
  const conta = await contaBancaria(api);
  const dia = diaDoMes(15);
  // competência no dia 1: a NFS-e recusa competência depois da emissão (hoje), e o dia 15 fica no futuro na 2ª quinzena
  await api.chamar("POST", "/financeiro/contas-a-receber", {
    descricao: "Consultoria de implantação", competencia: competenciaAtual(), vencimento: dia, valor: "800,00", pessoa_id: cli.id, plano_conta_id: plano, forma_pagamento_id: forma, conta_bancaria_id: conta,
  });

  await entrar(page, email, { exato: true, titulo: "Operador" });

  const abrirMenu = async () => {
    await page.goto("/financeiro/contas-a-receber");
    if (ehCelularFin(info)) {
      await page.getByTestId("linha-lancamento").first().click();
      await page.getByRole("button", { name: "Mais ações", exact: true }).click();
      return;
    }
    await page.getByRole("button", { name: /Mais ações do lançamento/ }).first().click();
  };
  await abrirMenu();
  const item = itemAcaoFin(page, info, "emitir-nota-servico", "Emitir nota de serviço");
  await expect(item).toHaveText(/Emitir nota de serviço/);
  const alvo = await item.boundingBox();
  if (p.toque) expect(alvo && alvo.height >= 40).toBeTruthy(); // alvo de toque na gaveta
  await item.click();
  await expect(page).toHaveURL(/\/fiscal\/nfse\/[0-9a-f-]{36}\/editar$/);
  const notaUrl = page.url().replace(/\/editar$/, "");
  // CEL-15B: no celular a descrição fica na parte «Serviço»
  if (p.celular) await page.getByRole("tab", { name: "Serviço" }).click();
  await expect(page.locator("body")).toContainText("Consultoria de implantação");
  await semRolagemLateral(page, { referencia: "janela" });

  // segunda vez: «Ver nota» leva à mesma nota, sem criar outra
  await abrirMenu();
  const verNota = itemAcaoFin(page, info, "emitir-nota-servico", "Ver nota");
  await expect(verNota).toHaveText(/Ver nota/);
  await verNota.click();
  await expect(page).toHaveURL(notaUrl);
  const notas = await api.get("/fiscal/nfse");
  expect(notas.total).toBe(1);
});
