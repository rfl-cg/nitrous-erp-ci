import { esperarFechamentoDasFolhas } from "./helpers/esperas";
import { verificaNaTela, semRolagemLateral, emTodasAsLarguras } from "./helpers/layout";
import { empresaPorApi } from "./helpers/api-empresa";
import { contaBancaria, planoDeContas } from "./helpers/financeiro-api";
import { expect, test } from "@playwright/test";
import { hoje, somarDias } from "./datas";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { abrirSecaoFin, clicarBaixarFin } from "./helpers/financeiro-celular";

// OE-17: multa e juros de atraso por loja (Configurações › Cobrança), sugeridos na baixa; aba «Cobrança» da conta a receber
// (histórico, contato manual, link do WhatsApp, saída do cliente da cobrança automática).
// Roda no computador e nos perfis de toque (o nome mobile-*.spec.ts liga os três).

test("cobrança: política por loja, sugestão na baixa e aba de cobrança da conta", async ({ page, request, hasTouch }, info) => {
  const { email, get, post } = await empresaPorApi(request, { prefixo: "cobranca", empresa: "Cobranca E2E", nome: "Operador Cobranca", base }, info);

  // um cliente com telefone e uma conta a receber vencida há 10 dias (R$ 1.000,00)
  const formas = await get("/financeiro/formas-pagamento");
  const cliente = await post("/clientes", {
    tipo_pessoa: "PJ", nome: "Mercado da Ana", razao_social: "Mercado da Ana LTDA", documento: "04.221.987/0001-25", ie: "203887769", tipo_contribuinte: 1,
    email: "ana.cobranca@nitrous.test", telefone: "(75) 3221-6181",
    enderecos: [{ cep: "44001-000", logradouro: "Rua das Flores", numero: "120", bairro: "Centro", cidade: "Feira de Santana", uf: "BA" }],
  });
  const conta = await post("/financeiro/contas-a-receber", {
    descricao: "Venda a prazo", competencia: somarDias(hoje(), -10), vencimento: somarDias(hoje(), -10), valor: "1.000,00", pessoa_id: cliente.id,
    plano_conta_id: await planoDeContas({ get }, "receita"), forma_pagamento_id: formas[0].id, conta_bancaria_id: await contaBancaria({ get }),
  });

  await entrar(page, email, { exato: true, titulo: "Operador" });

  // sem a política ligada, a baixa não sugere nada
  await page.goto(`/financeiro/contas-a-receber/${conta.id}`);
  await clicarBaixarFin(page);
  await expect(page.getByTestId("confirmar-baixa")).toBeVisible();
  await expect(page.getByTestId("baixa-encargos")).toHaveCount(0);
  await page.keyboard.press("Escape");

  // Configurações › Cobrança: liga a multa e os juros da loja
  await esperarFechamentoDasFolhas(page);
  await page.goto("/configuracoes/cobranca");
  await expect(page.getByRole("heading", { level: 1, name: "Cobrança" })).toBeVisible();
  await expect(page.getByTestId("cobranca-passo")).toHaveCount(4); // a régua sugerida vem preenchida
  await page.getByRole("switch", { name: /Ativar multa e juros da loja/ }).click();
  await page.getByLabel(/^Multa % da loja/).fill("2");
  await page.getByLabel(/^Juros % ao mês da loja/).fill("1");
  // UX-21: a carência é campo de inteiro: apagar deixa vazio, acima do teto volta a 60 ao sair, e o salvo é o digitado
  const carencia = page.getByLabel(/^Carência da loja/);
  await expect(carencia).toHaveValue("0");
  await carencia.click();
  await carencia.press("End");
  await carencia.press("Backspace");
  await expect(carencia).toHaveValue("");
  await carencia.pressSequentially("75");
  await expect(carencia).toHaveValue("75");
  await carencia.press("Tab");
  await expect(carencia).toHaveValue("60");
  await carencia.click();
  await carencia.press("ControlOrMeta+a");
  await carencia.pressSequentially("3"); // 3 dias de carência não mudam a conta de 10 dias de atraso abaixo
  await expect(carencia).toHaveValue("3");
  const tamanho = page.viewportSize()!;
  await emTodasAsLarguras(page, async () => {
    await verificaNaTela(page.getByTestId("salvar-cobranca"), "Salvar cobrança");
    await verificaNaTela(page.getByLabel(/^Multa % da loja/), "Multa por loja");
    await semRolagemLateral(page);
  }, { larguras: hasTouch ? [tamanho.width] : [1366, 1920], altura: tamanho.height });
  await page.setViewportSize(tamanho);
  const versaoRegua = (await get("/financeiro/cobranca/config")).atualizado_em;
  await page.getByTestId("salvar-cobranca").click();
  await expect(page.getByText("Cobrança salva.")).toBeVisible();
  expect((await get("/financeiro/cobranca/config")).atualizado_em).toBe(versaoRegua);
  expect((await get("/financeiro/cobranca/config")).lojas[0].carencia_dias).toBe(3);
  await semRolagemLateral(page);
  await page.reload();
  await expect(page.getByRole("switch", { name: /Ativar multa e juros da loja/ })).toHaveAttribute("aria-checked", "true");
  await expect(page.getByLabel(/^Multa % da loja/)).toHaveValue("2.00");
  await expect(page.getByLabel(/^Carência da loja/)).toHaveValue("3");
  await expect(page.getByTestId("cobranca-passo")).toHaveCount(4);
  // multa fora do limite: a API recusa e a tela mostra
  await page.getByLabel(/^Multa % da loja/).fill("50");
  await page.getByTestId("salvar-cobranca").click();
  await expect(page.getByRole("alert")).toBeVisible();

  // aba Cobrança da conta: encargos de hoje, mensagem, link do WhatsApp, contato manual e saída do cliente
  await page.goto(`/financeiro/contas-a-receber/${conta.id}`);
  await abrirSecaoFin(page, info, "Cobrança");
  await expect(page.getByTestId("cobranca-encargos")).toContainText("10 dias de atraso");
  await expect(page.getByTestId("cobranca-encargos")).toContainText("20,00");
  await expect(page.getByTestId("cobranca-encargos")).toContainText("3,33");
  await expect(page.getByLabel("Mensagem sugerida")).toHaveValue(/Mercado da Ana/);
  await expect(page.getByTestId("cobranca-whatsapp")).toHaveAttribute("href", /^https:\/\/wa\.me\/557532216181\?text=/);
  await expect(page.getByText("Nenhum lembrete ou contato ainda.")).toBeVisible();
  await page.getByLabel("Observação do contato").fill("Ligou, paga na sexta");
  await page.getByTestId("cobranca-registrar").click();
  await expect(page.getByTestId("cobranca-historico")).toContainText("Ligou, paga na sexta");
  await page.getByTestId("cobranca-alternar").click();
  await expect(page.getByTestId("cobranca-saiu")).toBeVisible();
  await page.getByTestId("cobranca-alternar").click();
  await expect(page.getByTestId("cobranca-saiu")).toHaveCount(0);
  await expect(page.getByText("voltará a receber a cobrança automática")).toHaveCount(0); // espera o aviso sair da frente dos botões

  // a baixa agora sugere multa e juros (editáveis); o que a pessoa confirmar fica na baixa
  await clicarBaixarFin(page);
  await expect(page.getByTestId("baixa-encargos")).toContainText("10 dias");
  await expect(page.getByLabel("Multa", { exact: true })).toHaveValue("20,00");
  await expect(page.getByLabel("Juros", { exact: true })).toHaveValue("3,33");
  await page.getByLabel("Multa", { exact: true }).fill("15,00"); // negociou a multa
  await page.getByTestId("confirmar-baixa").click();
  await expect(page.getByText(/quitado/)).toBeVisible();
  await abrirSecaoFin(page, info, /Baixas/);
  await expect(page.getByTestId("baixas")).toContainText("18,33");
  // (a tela do lançamento já passa de 390 px no celular, sem relação com a cobrança: registrado em PENDENCIAS.md)
});
