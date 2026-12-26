// VU-15: quanto falta para a meta de vendas e quanto dá por dia útil. Contas puras (sem React nem `session`, para o teste no Node).
// Os dias úteis (sem fim de semana nem feriado da UF da loja) vêm do servidor em `dias_uteis`; sem sinal o aparelho só descarta os que já passaram.
import type { Schemas } from "@nitrous/api-client";
import { paraCentavos } from "@nitrous/numeros";

export type FaltaDaMeta = {
  /** Em reais; 0 = meta batida. Nunca negativo. */
  falta: number;
  realizado: number;
  meta: number;
  /** Quanto por dia útil até o fim do mês; `null` com a meta batida ou sem dia útil pela frente. */
  porDia: number | null;
  /** Último dia do mês, AAAA-MM-DD. */
  ate: string;
  pct: number;
  esperadoPct: number;
  abaixo: boolean;
};

/** `null`: sem meta de vendas própria no mês corrente (a tela fica como era). */
export function faltaDaMeta(r: Schemas["MetasRanking"] | undefined, hoje: string): FaltaDaMeta | null {
  if (!r || r.mes !== hoje.slice(0, 7)) return null; // guardado de um mês que já passou não vale
  const m = r.ranking?.find((l) => l.voce)?.detalhe?.metas?.find((x) => x.tipo === "valor");
  const meta = Number(m?.meta);
  if (!m || !Number.isFinite(meta) || meta <= 0) return null;
  const centavos = Math.max(0, paraCentavos(meta) - paraCentavos(Number(m.realizado)));
  const dias = (r.dias_uteis ?? []).filter((d) => d >= hoje).length;
  return {
    falta: centavos / 100,
    realizado: Number(m.realizado),
    meta,
    porDia: centavos > 0 && dias > 0 ? Math.round(centavos / dias) / 100 : null,
    ate: `${r.mes}-${String(r.dias_mes).padStart(2, "0")}`,
    pct: m.pct,
    esperadoPct: r.esperado_pct,
    abaixo: m.situacao === "abaixo",
  };
}
