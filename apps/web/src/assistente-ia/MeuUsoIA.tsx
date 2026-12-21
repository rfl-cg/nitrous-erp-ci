import { useQuery } from "@tanstack/react-query";
import { api } from "../lib/session";
import { usdDeMicro } from "../lib/numeros";
import { ErroCarregar } from "../ui/ErroCarregar";
import { Spinner } from "../ui/ui";

// «Meu uso de IA» (PERM-39/40): gasto da pessoa no dia e no mês, de onde vem cada teto, conversas, propostas e a retenção efetiva do histórico.
// Usado na aba IA de Configurações e em Minha conta › IA (GET /v1/eu/ia/uso).
export type MeuUso = {
  dia_microusd: number; mes_microusd: number; teto_dia?: number; teto_mes?: number; origem_teto_dia?: string; origem_teto_mes?: string;
  retencao_dias: number; conversas: number; propostas: { confirmadas: number; canceladas: number; recusadas: number };
};

export function useMeuUsoIA(ativo = true) {
  return useQuery({
    queryKey: ["meu-uso-ia"], enabled: ativo,
    queryFn: async (): Promise<MeuUso> => {
      const r = await api.fetch(new Request("/v1/eu/ia/uso"));
      if (!r.ok) throw new Error("Não foi possível carregar o seu uso de IA.");
      return r.json();
    },
  });
}

/** A frase da retenção: «Suas conversas ficam guardadas por 30 dias». */
export function fraseRetencao(dias: number) {
  return `Suas conversas ficam guardadas por ${dias} ${dias === 1 ? "dia" : "dias"}.`;
}

export default function MeuUsoIA() {
  const q = useMeuUsoIA();
  const linha = (rotulo: string, gasto: number, teto?: number, origem?: string) =>
    <p>{rotulo} — {usdDeMicro(gasto)}{teto != null ? ` de ${usdDeMicro(teto)}` : ""}{teto != null && origem ? <span className="muted"> (limite: {origem})</span> : null}</p>;
  return <div className="cmp-bloco" data-testid="meu-uso-ia"><h3>Meu uso de IA</h3>
    {q.isPending ? <Spinner /> : !q.data ? <ErroCarregar q={q} oque="o seu uso de IA" /> : <>
      {linha("Hoje", q.data.dia_microusd, q.data.teto_dia, q.data.origem_teto_dia)}
      {linha("No mês", q.data.mes_microusd, q.data.teto_mes, q.data.origem_teto_mes)}
      <p>Conversas no mês — {q.data.conversas}</p>
      <p>Propostas — {q.data.propostas.confirmadas} confirmadas · {q.data.propostas.canceladas} canceladas · {q.data.propostas.recusadas} recusadas</p>
      <p data-testid="retencao-ia">{fraseRetencao(q.data.retencao_dias)}</p></>}
  </div>;
}
