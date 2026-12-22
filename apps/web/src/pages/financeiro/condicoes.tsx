// OE-11: peças compartilhadas das condições de pagamento (venda, compra, cadastros e Financeiro).
import type { Schemas } from "@nitrous/api-client";
import { useQuery } from "@tanstack/react-query";
import { api } from "../../lib/session";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { SO_AVISA, type OpcoesAviso } from "../../lib/query-client";
import { dataBRd } from "../estoque/comum";
import { numeroAte, numeroEntre } from "../../lib/numeros";

export type CondicaoPag = Schemas["CondicaoPagamento"];

/** Condições ativas para escolher. Quem não pode vê-las recebe lista vazia (o campo some). */
export function useCondicoes(ativas = true, opcoes?: OpcoesAviso) {
  return useQuery({
    queryKey: ["condicoes-pagamento", ativas],
    queryFn: () => api.call(api.client.GET("/financeiro/condicoes-pagamento", { params: { query: { ativas } } })),
    retry: false,
    staleTime: 30_000,
    ...opcoes,
  });
}

/**
 * Quando a lista falha sem dado em cache e não por falta de permissão (`opcoesFalharam`, TD-ERRO-LISTAS-d), o campo aparece com
 * `ErroCondicoes` em vez de sumir, como se não houvesse condição cadastrada. Sem permissão (403) o campo continua sumindo, como antes.
 * A caixa de escolha só existe com a lista (`condicoes.data`): vazia, ela diria «Sem condição»/«Nenhuma» mesmo com condição já gravada.
 */
export const ErroCondicoes = () => <ErroOpcoes q={useCondicoes(true, SO_AVISA)} oque="as condições de pagamento" />;

export const simularCondicao = (condicao_id: string, valor: string, emissao: string) =>
  api.call(api.client.POST("/financeiro/condicoes-pagamento/simulacao", { body: { condicao_id, valor, emissao } }));

export const descontoTexto = (pct?: string | null, ate?: string | null) => (pct && ate ? `até ${dataBRd(ate)} · ${numeroAte(Number(pct), 2)} %` : "—");

/** "30 e 60 dias", "entrada, 30 e 60 dias", "fim do mês + 28", "todo dia 10 (mês seguinte)". */
export function prazosTexto(c: Pick<CondicaoPag, "parcelas">): string {
  const ps = c.parcelas;
  if (ps.length === 0) return "—";
  if (ps.length === 1) {
    const p = ps[0];
    if (p.base === "fim_mes") return p.dias ? `fim do mês + ${p.dias}` : "fim do mês";
    if (p.base === "dia_fixo") return `todo dia ${p.dias}${p.meses === 1 ? " do mês seguinte" : ` (${p.meses} meses depois)`}`;
    return p.dias === 0 ? "à vista · 0 dias" : `1 parcela · ${p.dias} dias`;
  }
  const partes = ps.map((p) => {
    if (p.base === "fim_mes") return `fim do mês${p.dias ? ` + ${p.dias}` : ""}`;
    if (p.base === "dia_fixo") return `dia ${p.dias} (+${p.meses} m)`;
    return p.dias === 0 ? "entrada" : String(p.dias);
  });
  const todasDias = ps.every((p) => p.base === "emissao");
  return `${ps.length} parcelas · ${partes.join(", ")}${todasDias ? " dias" : ""}`;
}

export const percentuaisTexto = (c: Pick<CondicaoPag, "parcelas">) => c.parcelas.map((p) => `${numeroEntre(Number(p.percentual), 2, 3)} %`).join(" + ");
