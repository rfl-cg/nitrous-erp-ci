// O documento que o pedido do app de campo vira (CEL-05): orçamento ou venda. Quem decide é a permissão; com as duas, a pessoa
// escolhe na revisão. Funções puras.
import type { Schemas } from "@nitrous/api-client";

export type Documento = "orcamento" | "venda";

export const PERM_ORCAR = "vendas.orcamentos.criar";
export const PERM_VENDER_DIRETO = "vendas.vendas.criar";

/** `guardado`: o que o rascunho traz. O pedido assinado é orçamento: a assinatura do cliente é a dele. */
export function documentoDoPedido(guardado: "venda" | undefined, pode: { orcar: boolean; vender: boolean }, assinado = false): Documento {
  if (!pode.vender) return "orcamento";
  if (!pode.orcar) return "venda";
  return assinado ? "orcamento" : (guardado ?? "orcamento");
}

export const nomeDoDocumento = (d: Documento) => (d === "venda" ? "venda" : "orçamento");

/** O número que a pessoa conhece do documento que o sistema devolveu. */
export const numeroDoDocumento = (p: Pick<Schemas["Pedido"], "etapa" | "numero_orcamento" | "numero_venda">) =>
  (p.etapa === "venda" ? p.numero_venda : p.numero_orcamento) ?? undefined;
