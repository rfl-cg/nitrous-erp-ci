import { expect, type APIRequestContext } from "@playwright/test";
import { hoje } from "../datas";
import { cadastrarConfirmado } from "./confirmacao-email";
import { apiLogada, SENHA } from "./empresa";
import { API_BASE as base } from "./ambiente";

export type OpcoesPedidoPublico = {
  /** Situação do orçamento que pede a assinatura do cliente no link (padrão: sem situação). */
  assinatura?: boolean;
  /** Acrescenta um item opcional, que o cliente marca no link (padrão: não). */
  opcional?: boolean;
  /** Valor do item principal (padrão: sem `valor_unit`, vale o preço do cadastro). */
  valorPrincipal?: string;
  /** Valor do item opcional, quando `opcional` (padrão: «40.00»). */
  valorOpcional?: string;
  /** Nomes do cliente e do produto principal (padrão: «Cliente Link Público» e «Produto Link Público»). */
  nomes?: { cliente?: string; produto?: string };
};

/**
 * Empresa nova (e-mail confirmado) com um cliente e um orçamento, pronto para o cliente abrir em `/p/<pedido.token>`.
 * Devolve a API logada da empresa (`api.post` serve para o portal do cliente, `/clientes/<id>/portal`), o cliente e o pedido.
 * `email` deve ser `@nitrous.test` e único por execução.
 */
export async function criarPedidoPublico(request: APIRequestContext, empresa: string, email: string, { assinatura = false, opcional = false, valorPrincipal, valorOpcional = "40.00", nomes = {} }: OpcoesPedidoPublico = {}) {
  // sem E2E_API_URL (CI), o caminho relativo passa pelo proxy da web, como nos outros testes
  const r = await cadastrarConfirmado(request, base + "/v1/auth/cadastro?modo=token", { data: { empresa, nome: "Admin Teste", email, senha: SENHA } });
  expect(r.ok(), await r.text()).toBeTruthy();
  const api = await apiLogada(request, email, { verificarGet: true });
  const cliente = await api.post("/clientes", { tipo_pessoa: "PF", nome: nomes.cliente ?? "Cliente Link Público" });
  const lojas = await api.get("/lojas");
  const produto = await api.post("/produtos", { nome: nomes.produto ?? "Produto Link Público", custo: "10", lojas: [{ loja_id: lojas[0].id }] });
  const itens: { item_id: string; quantidade: string; valor_unit?: string; opcional?: boolean }[] = [{ item_id: produto.id, quantidade: "1", ...(valorPrincipal ? { valor_unit: valorPrincipal } : {}) }];
  if (opcional) {
    const extra = await api.post("/produtos", { nome: "Garantia Estendida", custo: "5", lojas: [{ loja_id: lojas[0].id }] });
    itens.push({ item_id: extra.id, quantidade: "1", valor_unit: valorOpcional, opcional: true });
  }
  const situacao = assinatura ? await api.post("/situacoes-pedido/orcamento", { nome: "Aguardando aceite", cor: "azul", assinatura: true }) : undefined;
  const pedido = await api.post("/orcamentos", { cliente_id: cliente.id, situacao_id: situacao?.id, data: hoje(), itens });
  return { api, cliente, pedido };
}
