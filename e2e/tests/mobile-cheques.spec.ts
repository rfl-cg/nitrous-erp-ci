import { expect, test } from "@playwright/test";
import { verificaLayout, semRolagemLateral, aplicarTema } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { cadastrarEmpresa, emailUnico, apiLogada } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { hoje as hojeBR, somarDias } from "./datas";
import { TEMPO } from "./helpers/tempos";

// CHQ-01: cheques recebidos (pré-datados). Os dados de preparo vêm da API; a tela é usada para depositar (com a confirmação do «bom para»),
// compensar, devolver e conferir a carteira por data. A baixa da parcela é conferida pela API (o caminho de sempre do Financeiro).
// Roda no computador e em todos os perfis de toque; o perfil vem da janela e do toque (isMobile), não do nome do projeto.

const run = Date.now().toString(36);

test("cheques: carteira por data, depositar antes do bom para, compensar, devolver e repassar", async ({ page }, info) => {
  test.setTimeout(TEMPO.varredura);
  const { toque, celular } = perfil(info);
  const minimo = toque ? 44 : 0;
  const email = emailUnico("cheques", info);
  await cadastrarEmpresa(page, `Cheques E2E ${info.project.name} ${run}`, email, { nome: "Admin Cheques" });
  const { cabecalho: headers, get, post } = await apiLogada(page.request, email, { verificarGet: true });

  // ---- Preparo pela API: cliente, fornecedor, duas parcelas a receber e uma conta a pagar ----
  const hoje = hojeBR();
  const bomPara = somarDias(hoje, 20);
  const cliente = await post("/clientes", { tipo_pessoa: "PF", nome: `Cliente Cheque ${run}` });
  const fornecedor = await post("/fornecedores", { tipo_pessoa: "PF", nome: `Fornecedor Cheque ${run}` });
  const receita = await planoDeContas({ get }, "receita");
  const base = { competencia: hoje.slice(0, 7) + "-01", forma_pagamento_id: await formaDePagamento({ get }, "boleto"), conta_bancaria_id: await contaBancaria({ get }), vencimento: somarDias(hoje, 30) };
  const receberA = await post("/financeiro/contas-a-receber", { ...base, descricao: "Venda cheque A", valor: "1.000,00", pessoa_id: cliente.id, plano_conta_id: receita });
  const receberB = await post("/financeiro/contas-a-receber", { ...base, descricao: "Venda cheque B", valor: "500,00", pessoa_id: cliente.id, plano_conta_id: receita });
  const pagar = await post("/financeiro/contas-a-pagar", { ...base, descricao: "Compra cheque", valor: "600,00", pessoa_id: fornecedor.id, plano_conta_id: await planoDeContas({ get }, "tributos") });
  const dadosCheque = (numero: string, lancamento: string, valor: string) => ({ cliente_id: cliente.id, lancamento_id: lancamento, numero, banco: "341", agencia: "0712", conta: "45678-9", emitente: `Emitente ${run}`, valor, bom_para: bomPara });
  const chequeA = await post("/financeiro/cheques", dadosCheque(`A${run}`, receberA.id, "400,00"));
  const chequeB = await post("/financeiro/cheques", dadosCheque(`B${run}`, receberB.id, "500,00"));
  const chequeC = await post("/financeiro/cheques", dadosCheque(`C${run}`, receberA.id, "250,00"));
  expect(chequeA.status).toBe("em_carteira");
  // o mesmo cheque duas vezes é recusado
  const repetido = await page.request.post("/v1/financeiro/cheques", { headers, data: dadosCheque(`A${run}`, receberA.id, "100,00") });
  expect(repetido.status()).toBe(422);

  // ---- A tela abre, a carteira por data junta os três cheques no mesmo «bom para» ----
  await page.goto("/financeiro/cheques");
  await expect(page.getByRole("heading", { level: 1, name: "Cheques recebidos" })).toBeVisible();
  await expect(page.getByText(`nº A${run}`).first()).toBeVisible();
  if (toque) await verificaLayout(page, { minimo });
  await semRolagemLateral(page);
  await page.getByTestId("visao-carteira").click();
  await expect(page.getByTestId("cheques-carteira")).toBeVisible();
  await expect(page.getByTestId("linha-carteira")).toHaveCount(1);
  await expect(page.getByTestId("linha-carteira")).toContainText("3");
  await page.getByTestId("visao-lista").click();

  // ---- O formulário de novo cheque pede o que falta, sem gravar ----
  await page.getByTestId("novo-cheque").click();
  await page.getByTestId("cheque-salvar").click();
  await expect(page.getByText("Selecione o cliente.")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("cheque-salvar")).toBeHidden();

  // procura o cheque pelo número: só ele fica na lista, no computador e nos cartões do celular
  const procurar = async (numero: string) => {
    await page.getByTestId("busca-cheque").fill(numero);
    await expect(page.getByText(`nº ${numero}`).first()).toBeVisible();
    await expect(page.getByTestId(celular ? "linha-cheque" : "acoes-cheque")).toHaveCount(1);
  };
  const abrirAcao = async (numero: string, acao: string) => {
    await procurar(numero);
    await page.getByTestId(celular ? "linha-cheque" : "acoes-cheque").click();
    await page.getByTestId(acao).click();
  };

  // ---- Depositar antes do bom para pede confirmação ----
  await abrirAcao(`A${run}`, "cheque-depositar");
  await page.getByTestId("cheque-conta").selectOption({ index: 1 });
  await page.getByTestId("cheque-depositar-ok").click();
  const depMesmoAssim = page.getByRole("button", { name: "Depositar mesmo assim" });
  await expect(depMesmoAssim).not.toHaveAttribute("aria-disabled", "true");
  await depMesmoAssim.click();
  await expect(page.getByText("Depositado").first()).toBeVisible();
  expect((await get(`/financeiro/contas-a-receber/${receberA.id}`)).valor_pago).toBe("0.00"); // depositar não baixa a parcela

  // ---- Compensar baixa a parcela uma vez ----
  await abrirAcao(`A${run}`, "cheque-compensar");
  const btCompensar = page.getByRole("dialog").last().getByRole("button", { name: "Compensar", exact: true });
  await expect(btCompensar).not.toHaveAttribute("aria-disabled", "true");
  await btCompensar.click();
  await expect(page.getByText("Compensado").first()).toBeVisible();
  let lancA = await get(`/financeiro/contas-a-receber/${receberA.id}`);
  expect(lancA.valor_pago).toBe("400.00");
  expect(lancA.baixas.filter((b: { estornada_em?: string }) => !b.estornada_em)).toHaveLength(1);

  // ---- Devolver reabre a parcela, mantém a baixa antiga na trilha e avisa o cliente ----
  await abrirAcao(`A${run}`, "cheque-devolver");
  await page.getByTestId("cheque-motivo").fill("11 sem fundos");
  await page.getByTestId("cheque-devolver-ok").click();
  await expect(page.getByText("Devolvido").first()).toBeVisible();
  lancA = await get(`/financeiro/contas-a-receber/${receberA.id}`);
  expect(lancA.valor_pago).toBe("0.00");
  expect(lancA.baixas).toHaveLength(1);
  expect(lancA.baixas[0].estornada_em).toBeTruthy();
  const aviso = (await get(`/clientes/${cliente.id}`)).aviso_venda as string;
  expect(aviso).toContain(`Cheque nº A${run} devolvido`);

  // ---- Repassar: a tela abre o formulário (o fornecedor vem primeiro); o repasse em si vai pela API ----
  await page.getByTestId("busca-cheque").fill("");
  await abrirAcao(`C${run}`, "cheque-repassar");
  await expect(page.getByTestId("cheque-conta-pagar")).toBeDisabled();
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("cheque-repassar-ok")).toBeHidden();
  const acima = await page.request.post(`/v1/financeiro/cheques/${chequeB.id}/repassar`, { headers, data: { lancamento_id: pagar.id } });
  expect(acima.ok()).toBeTruthy(); // 500 cabe nos 600 da conta
  expect((await get(`/financeiro/contas-a-pagar/${pagar.id}`)).saldo).toBe("100.00");
  const maior = await page.request.post(`/v1/financeiro/cheques/${chequeC.id}/repassar`, { headers, data: { lancamento_id: pagar.id } });
  expect(maior.status()).toBe(422); // 250 passa do saldo de 100

  // ---- Estado final e layout ----
  await page.getByTestId("busca-cheque").fill("");
  await page.getByTestId("resumo-devolvido").click();
  await expect(page.getByText(`nº A${run}`).first()).toBeVisible();
  if (celular) await expect(page.getByTestId("linha-cheque").first()).toBeVisible();
  if (toque) await verificaLayout(page, { minimo });
  for (const theme of ["light", "dark"]) {
    await aplicarTema(page, theme);
    await page.screenshot({ path: info.outputPath(`cheques-${theme}.png`), fullPage: true });
  }
});
