import { expect, type APIRequestContext, type Page, type TestInfo } from "@playwright/test";
import { hoje, somarDias } from "../datas";
import { empresaPorApi, type OpcoesEmpresaPorApi } from "./api-empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./financeiro-api";
import { abrirAcaoListaFin, abrirPixDaContaFin, confirmarEnvioCelular, ehCelularFin } from "./financeiro-celular";
import { caminhoDaFixture } from "./certificado";
import { API_BASE } from "./ambiente";

// O roteiro comum dos specs de conexão com o banco pela API (mobile-banco-*.spec.ts): empresa por token, conta bancária, forma «Boleto»,
// boleto emitido a partir de uma conta a receber e Pix dinâmico. O passo de conexão (campos do banco, certificado) fica em cada spec.
// O banco é o simulado em memória do servidor (NITROUS_BANCOS_API_SIMULADO=1): nenhuma chamada real.

/** Certificado de teste (fixtures/): só serve ao banco simulado. */
export const CERT_TESTE = caminhoDaFixture("inter-teste.crt");
export const CHAVE_TESTE = caminhoDaFixture("inter-teste.key");

type ApiEmpresa = Awaited<ReturnType<typeof empresaPorApi>>;

/** Empresa dos specs de banco: cadastro por token no `E2E_API_URL` absoluto, com o CNPJ de teste. */
export function empresaDeBanco(request: APIRequestContext, opcoes: Pick<OpcoesEmpresaPorApi, "prefixo" | "empresa" | "nome">, info: Pick<TestInfo, "project">) {
  return empresaPorApi(request, { ...opcoes, cnpj: "11222333000181", base: API_BASE }, info);
}

/** Dá nome, banco, agência e conta à conta bancária que a empresa já tem (Pix por e-mail) e devolve o id dela. Antes do login: o passo de conexão procura a conta pelo nome. */
export async function prepararContaBancaria(api: ApiEmpresa, dados: { nome: string; banco: string; agencia: string; conta: string }): Promise<string> {
  const contaId = await contaBancaria(api);
  await api.put(`/financeiro/contas-bancarias/${contaId}`, { ...dados, pix_tipo: "email", pix_chave: "pix@nitrous.test" });
  return contaId;
}

export type FormaBoleto = { id: string; tipo: string };
export type ContextoBoleto = { contaId: string; forma: FormaBoleto };

/**
 * A forma de pagamento «Boleto» passa a emitir pela API do banco: liga a forma à conta e salva a configuração até «Configuração completa».
 * `soApi`: o banco só tem o layout «API» (Inter), então o campo já vem nele; nos outros o layout «API» é escolhido (também têm o arquivo CNAB).
 */
export async function prepararBoletoPorApi(page: Page, api: ApiEmpresa, { contaId, nomeConta, banco, formaNome, soApi = false }: { contaId: string; nomeConta: string; banco: string; formaNome: string; soApi?: boolean }): Promise<ContextoBoleto> {
  const forma: FormaBoleto = { id: await formaDePagamento(api, "boleto"), tipo: "boleto" };
  await api.put(`/financeiro/formas-pagamento/${forma.id}`, { nome: formaNome, tipo: "boleto", conta_bancaria_id: contaId, emite_boleto: true });
  await page.goto("/financeiro/auxiliares");
  await page.getByRole("tab", { name: "Formas de pagamento" }).click();
  await page.getByTestId("linha-forma").filter({ hasText: formaNome }).getByRole("button", { name: /Editar/ }).click();
  const cfg = page.getByTestId("boleto-config");
  await cfg.getByTestId("boleto-banco").selectOption(banco);
  if (soApi) await expect(cfg.getByTestId("boleto-formato")).toHaveValue("api");
  else await cfg.getByTestId("boleto-formato").selectOption("api");
  await expect(cfg.getByTestId("boleto-carteira")).toHaveCount(0);
  await cfg.getByTestId("boleto-conta").selectOption({ label: nomeConta });
  await cfg.getByTestId("boleto-salvar-config").click();
  await expect(cfg.getByText("Configuração completa")).toBeVisible();
  await page.keyboard.press("Escape");
  return { contaId, forma };
}

/** Lança uma conta a receber da forma «Boleto» (a conta bancária e o plano de contas «2.1.1» vêm do contexto). */
async function lancarContaAReceber(api: ApiEmpresa, { contaId, forma }: ContextoBoleto, planoId: string, clienteId: string, descricao: string, dia: string, valor: string) {
  return api.post("/financeiro/contas-a-receber", { descricao, competencia: dia, vencimento: dia, valor, pessoa_id: clienteId, plano_conta_id: planoId, forma_pagamento_id: forma.id, conta_bancaria_id: contaId });
}

/**
 * Emite o boleto a partir de uma conta a receber (cliente de teste, vence em 20 dias) e confere a linha: enviado, sem remessa nem protesto,
 * «Consultar no banco». `prefixo` vai no e-mail do cliente. Devolve o contexto com o cliente e o plano, para o Pix dinâmico.
 * No celular os mesmos passos usam as folhas: «Mais ações» → «Gerar boletos», período pelo subtítulo e ações no detalhe do boleto.
 */
export async function emitirBoletoNaContaAReceber(page: Page, api: ApiEmpresa, ctx: ContextoBoleto, prefixo: string, info: TestInfo) {
  const planoId = await planoDeContas(api, "receita");
  const cliente = await api.post("/clientes", { tipo_pessoa: "PJ", nome: "Mercado Serra", razao_social: "Comercial Serra Ltda", documento: "11444777000161", email: `serra.${prefixo}@nitrous.test`,
    enderecos: [{ cep: "44001-000", logradouro: "Rua das Flores", numero: "120", bairro: "Centro", cidade: "Feira de Santana", uf: "BA" }] });
  const conta = await lancarContaAReceber(api, ctx, planoId, cliente.id, "Venda a prazo", somarDias(hoje(), 20), "500,00");
  expect(conta.id).toBeTruthy();
  await page.goto("/financeiro/boletos");
  await abrirAcaoListaFin(page, info, "gerar-boletos", "Gerar boletos");
  await expect(page.getByTestId("linha-elegivel")).toHaveCount(1);
  await page.getByRole("checkbox", { name: "Selecionar todos" }).check();
  await page.getByTestId("confirmar-gerar-boletos").click();
  await expect(page.getByText("1 boleto gerado")).toBeVisible();
  const celular = ehCelularFin(info);
  if (celular) await page.locator(".cel-topo-sub").click();
  else await page.getByTestId("periodo").click();
  await page.getByRole("button", { name: "Todo o período" }).click();
  if (celular) await page.getByRole("button", { name: "Aplicar período" }).click();
  const linha = page.getByTestId("linha-boleto");
  await expect(linha).toHaveCount(1);
  await expect(linha).toContainText("R$ 500,00");
  await expect(linha).toContainText(/Enviado|enviado/);
  await expect(linha).not.toContainText("Não enviado");
  // não há remessa para boleto da API: «Incluir em remessa» e «Protestar» não aparecem
  if (celular) await linha.click();
  else await linha.getByRole("button", { name: /Mais ações/ }).click();
  await expect(page.getByRole("button", { name: "Consultar no banco" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Incluir em remessa" })).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Protestar" })).toHaveCount(0);
  await page.getByRole("button", { name: "Consultar no banco" }).click();
  await expect(page.getByText("Situação atualizada com o banco")).toBeVisible();
  return { ...ctx, planoId, clienteId: cliente.id as string };
}

/** Pix dinâmico pelo banco, no recebimento (a conta vence hoje: aparece na lista do mês). */
export async function gerarPixDinamico(page: Page, api: ApiEmpresa, ctx: Awaited<ReturnType<typeof emitirBoletoNaContaAReceber>>, info?: TestInfo) {
  await lancarContaAReceber(api, ctx, ctx.planoId, ctx.clienteId, "Venda do dia", hoje(), "80,00");
  if (info) {
    await abrirPixDaContaFin(page, info, "Venda do dia");
  } else {
    await page.goto("/financeiro/contas-a-receber");
    await page.getByTestId("linha-lancamento").first().getByRole("button", { name: /^Mais ações/ }).click();
    await page.getByTestId("gerar-pix").click();
  }
  await page.getByTestId("pix-dinamico-gerar").click();
  if (info) await confirmarEnvioCelular(page, info, "Gerar Pix");
  await expect(page.getByTestId("pix-dinamico-copia")).toHaveValue(/PIXSIMULADO/);
  await page.getByTestId("pix-dinamico-consultar").click();
  await expect(page.getByText("O banco ainda não confirmou o pagamento")).toBeVisible();
}
