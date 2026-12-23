import { expect, type APIRequestContext, type Page } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./empresa";
import { hoje } from "../datas";

/**
 * Dá um caixa (conta bancária) aos entregadores em Entregas › Configurar. Sem caixa a API recusa montar carga com recebimento,
 * e a venda com parcela em dinheiro ou Pix já vem com «Receber» marcado (na carga do gestor e na sugestão das cargas do dia).
 */
export async function caixaParaEntregadores(request: APIRequestContext, headers: Record<string, string>, entregadores: string[]) {
  const sufixo = Date.now().toString(36);
  const conta = await request.post("/v1/financeiro/contas-bancarias", { headers, data: { nome: `Caixa das entregas ${sufixo}`, saldo_inicial: "0" } });
  expect(conta.ok(), await conta.text()).toBeTruthy();
  const entregue = await request.post("/v1/situacoes-pedido/venda", { headers, data: { nome: `Entregue ${sufixo}`, cor: "azul", lanca_estoque: true, lanca_financeiro: true } });
  expect(entregue.ok(), await entregue.text()).toBeTruthy();
  const contaId = (await conta.json()).id as string;
  const cfg = await request.put("/v1/entregas/config", {
    headers,
    data: { situacao_entregue_id: (await entregue.json()).id, entregadores: entregadores.map((f) => ({ funcionario_id: f, conta_id: contaId })) },
  });
  expect(cfg.ok(), await cfg.text()).toBeTruthy();
}

// Preparo das entregas reaproveitado pelos specs de carga (ROB-48: mobile-entregas-carga-idempotente e mobile-campo-entregas).

/** Conta nova com 2 vendas faturadas de hoje na Barra e um entregador com caixa; devolve a API logada, o id do entregador e os ids das vendas. */
export async function prepararCargaIdempotente(page: Page, rotulo: string) {
  const email = emailUnico(`ent.idem.${rotulo}.${page.viewportSize()?.width ?? 0}`);
  await cadastrarEmpresa(page, "Carga Idempotente E2E", email);
  const { get, post, cabecalho } = await apiLogada(page.request, email);
  const lojaId = (await get("/lojas"))[0].id as string;
  const tabela = ((await get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const item = (await post("/produtos", { nome: "Arroz Idempotente", custo: "3,00", precos: [{ tabela_id: tabela, valor: "10.00" }], lojas: [{ loja_id: lojaId, atual: "500" }] })).id as string;
  const formas = (await get("/formas-pagamento")) as { id: string }[];
  const dia = hoje();
  const vendas: string[] = [];
  for (const [nome, rua] of [["Cliente Idem Um", "Rua Alfa"], ["Cliente Idem Dois", "Rua Beta"]] as const) {
    const cli = (await post("/clientes", { tipo_pessoa: "PF", nome, enderecos: [{ principal: true, logradouro: rua, numero: "10", bairro: "Barra", cidade: "Salvador", uf: "BA" }] })).id as string;
    vendas.push((await post("/vendas", { cliente_id: cli, data: dia, itens: [{ item_id: item, quantidade: "1" }], prazo_entrega: dia, parcelas: [{ vencimento: dia, valor: "10,00", forma_id: formas[0]!.id }] })).id as string);
  }
  const entregador = (await post("/funcionarios", { nome: "Diego Idem", lojas: [lojaId], acesso: { permitir: false } })).id as string;
  await caixaParaEntregadores(page.request, cabecalho, [entregador]); // as vendas em dinheiro vêm com «Receber» marcado
  return { get, post, entregador, vendas };
}
