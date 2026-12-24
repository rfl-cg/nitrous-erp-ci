// VU-15: «Faltam R$ X» para a meta de vendas, na tela de metas e em «Hoje». A leitura fica guardada no aparelho (`comCache`), para abrir sem sinal.
import { CaretRight } from "@phosphor-icons/react";
import type { Schemas } from "@nitrous/api-client";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { fmtData, hojeISO } from "../../lib/datas";
import { brl } from "../../lib/format";
import type { Escopo } from "../../lib/offline/armazem";
import { comCache } from "../../lib/offline/leituras";
import { api } from "../../lib/session";
import { faltaDaMeta, type FaltaDaMeta } from "./meta-regras";
import "./crm-campo-f2.css";
import "./meta-falta.css";

/** O ranking do mês corrente; a chave começa igual à de `useMetasRanking`, então o que invalida um invalida o outro. */
export const useMetasCampo = (e: Escopo | undefined, ligado = true) =>
  useQuery({
    queryKey: ["crm", "metas", "campo", e ? `${e.user_id}:${e.loja_id}` : ""],
    enabled: !!e && ligado,
    staleTime: 30_000,
    retry: false,
    queryFn: () => comCache<Schemas["MetasRanking"]>(e!, "metas-campo", () => api.call(api.client.GET("/crm-campo/metas", { params: { query: {} } }))),
  });

/** «Faltam R$ 7.804,56» ou «Meta de vendas batida». */
export const textoFalta = (f: FaltaDaMeta) => (f.falta > 0 ? `Faltam ${brl(f.falta)}` : "Meta de vendas batida");

export function FaltaNasMetas({ r }: { r: Schemas["MetasRanking"] }) {
  const f = faltaDaMeta(r, hojeISO());
  if (!f) return null;
  const ate = fmtData(`${f.ate}T12:00:00`).slice(0, 5);
  return (
    <div className="mf-bloco" data-testid="metas-falta">
      {f.falta > 0 ? (
        <>
          <span>Faltam para a meta de vendas</span>
          <b className="mt-total">{brl(f.falta)}</b>
          <span data-testid="metas-por-dia">{f.porDia != null ? <>Dá <b className="num">{brl(f.porDia)}</b> por dia útil até {ate}</> : `Não há mais dia útil neste mês (até ${ate}).`}</span>
        </>
      ) : (
        <>
          <span>Meta de vendas batida</span>
          <b className="mt-total">{brl(f.realizado)}</b>
          <span>A meta era {brl(f.meta)}.</span>
        </>
      )}
    </div>
  );
}

/** A mesma linha em «Hoje», com o traço do ritmo; leva a «Metas e ranking». */
export function FaltaNoHoje({ r }: { r: Schemas["MetasRanking"] | undefined }) {
  const f = faltaDaMeta(r, hojeISO());
  if (!f) return null;
  const pct = Math.max(0, Math.min(100, f.pct));
  return (
    <Link to="/campo/metas" className="cp-card mf-hoje" data-testid="hoje-meta">
      <span className="mf-l">
        <b>{textoFalta(f)}{f.falta > 0 ? " para a meta" : ""}</b>
        <span className="num">{f.pct}%<CaretRight className="ic" aria-hidden="true" /></span>
      </span>
      <span className={`mt-track ${f.abaixo ? "w" : "ok"}`} role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={f.pct} aria-label={`Meta de vendas: ${f.pct}%`}>
        <i style={{ transform: `scaleX(${pct / 100})` }} /><span className="ritmo" style={{ left: `${f.esperadoPct}%` }} />
      </span>
    </Link>
  );
}
