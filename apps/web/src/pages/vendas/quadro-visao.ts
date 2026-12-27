// YT-06: a visão (lista ou quadro) de cada tela de pedidos, lembrada por pessoa na conta (RV-09).
import { usePreferenciaUI } from "../../lib/preferencias-ui";
import type { Etapa } from "./comum";
import "./quadro-visao.css";

export type VisaoPedidos = "lista" | "quadro";
const PADRAO = { vendas: "lista", orcamentos: "lista" } as const;

export function useVisaoPedidos(etapa: Etapa) {
  const [pref, definir] = usePreferenciaUI("visao_pedidos", PADRAO);
  const chave = etapa === "venda" ? "vendas" : "orcamentos";
  // o aparelho pode guardar um valor velho ou estranho: fora da lista vale a lista
  const valida = (v: unknown): VisaoPedidos => (v === "quadro" ? "quadro" : "lista");
  const visao = valida(pref[chave]);
  const trocar = (v: VisaoPedidos) => definir({ vendas: valida(pref.vendas), orcamentos: valida(pref.orcamentos), [chave]: v });
  return [visao, trocar] as const;
}

// LX-07b: a visão (lista ou quadro) da tela Vendas › Entregas, também lembrada por pessoa na conta.
export function useVisaoEntregas() {
  const [pref, definir] = usePreferenciaUI("visao_entregas", { visao: "lista" } as const);
  const visao: VisaoPedidos = pref.visao === "quadro" ? "quadro" : "lista";
  return [visao, (v: VisaoPedidos) => definir({ visao: v })] as const;
}
