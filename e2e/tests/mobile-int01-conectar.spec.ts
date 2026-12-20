import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { semRolagemLateral } from "./helpers/layout";
import { contaBancaria, planoDeContas } from "./helpers/financeiro-api";
import { hoje as hojeBR } from "./datas";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// INT-01: tela que depende de uma integração (link do Mercado Pago na conta a receber) leva à Central com «Conectar»,
// e volta à tela de origem depois de conectar. Roda no computador e nos perfis de toque (mobile-*.spec.ts liga os cinco).

test("Conectar: da conta a receber à Central e de volta", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const api = await empresaPorApi(request, { prefixo: "int01", empresa: "Conectar E2E", nome: "Operador Conectar", cnpj: "11222333000181", base }, info);
  const cliente = await api.post("/clientes", { tipo_pessoa: "PJ", nome: "Cliente Conectar", razao_social: "Cliente Conectar Ltda", documento: "11444777000161", email: "conectar@nitrous.test",
    enderecos: [{ cep: "44001-000", logradouro: "Rua das Flores", numero: "120", bairro: "Centro", cidade: "Feira de Santana", uf: "BA" }] });
  const formas = (await api.get("/financeiro/formas-pagamento")) as { id: string }[];
  // data-real: a lista de contas a receber abre no mês corrente e a conta precisa cair nela; nada aqui confere data
  const hoje = hojeBR();
  await api.post("/financeiro/contas-a-receber", { descricao: "Venda sem conexão", competencia: hoje, vencimento: hoje, valor: "100,00", pessoa_id: cliente.id,
    plano_conta_id: await planoDeContas(api, "receita"), forma_pagamento_id: formas[0].id, conta_bancaria_id: await contaBancaria(api) });

  await entrar(page, api.email, { exato: true, titulo: "Operador" });

  await page.goto("/financeiro/contas-a-receber");
  await page.getByTestId("linha-lancamento").filter({ hasText: "Venda sem conexão" }).getByRole("button", { name: /^Mais ações/ }).click();
  await page.getByTestId("gerar-pix").click();
  const aviso = page.getByTestId("mp-link-conectar");
  await expect(aviso).toContainText("O Mercado Pago não está conectado.");
  await aviso.getByTestId("mp-link-conectar-btn").click();

  // na Central, já no Mercado Pago, com o destino de volta no endereço
  await expect(page).toHaveURL(/\/configuracoes\/integracoes\?.*app=mp/);
  expect(new URL(page.url()).searchParams.get("voltar")).toContain("/financeiro/contas-a-receber");
  const gaveta = page.getByRole("dialog", { name: /Integração Mercado Pago/ }).or(page.getByRole("complementary", { name: /Integração Mercado Pago/ }));
  await gaveta.getByRole("tab", { name: "Conexão" }).click();
  await gaveta.getByTestId("int-conectar").click();

  // depois de conectar (o Mercado Pago do servidor de teste autoriza), volta à tela de origem
  await expect(page).toHaveURL(/\/financeiro\/contas-a-receber/);
  await semRolagemLateral(page);
});
