// VU-15: «Faltam R$ X» para a meta de vendas, na tela de metas e em «Hoje». A leitura fica guardada no aparelho (`comCache`), para abrir sem sinal.
import { CaretRight } from "@phosphor-icons/react";
import type { Schemas } from "@nitrous/api-client";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { fmtData, fmtDataHoraCurta, hojeISO } from "../../lib/datas";
import { brl } from "../../lib/format";
import type { Escopo } from "../../lib/offline/armazem";
import { comCache } from "../../lib/offline/leituras";
import { api } from "../../lib/session";
import { faltaDaMeta, type FaltaDaMeta } from "./meta-regras";
import "./crm-campo-f2.css";
import "./meta-falta.css";

/** `guardada_em`: sem sinal, de quando são os valores guardados no aparelho. */
type MetasDoCampo = Schemas["MetasRanking"] & { guardada_em?: string };

const DeQuando = ({ em }: { em?: string }) => (em ? <small className="mf-guardada" data-testid="meta-guardada">Salvo em {fmtDataHoraCurta(em)}</small> : null);

/** O ranking do mês corrente; a chave começa igual à de `useMetasRanking`, então o que invalida um invalida o outro. */
export const useMetasCampo = (e: Escopo | undefined, ligado = true) =>
  useQuery({
    queryKey: ["crm", "metas", "campo", e ? `${e.user_id}:${e.loja_id}` : ""],
    enabled: !!e && ligado,
    staleTime: 30_000,
    retry: false,
    queryFn: () => comCache<MetasDoCampo>(e!, "metas-campo", () => api.call(api.client.GET("/crm-campo/metas", { params: { query: {} } })), "meta", (r, guardada_em) => ({ ...r, guardada_em })),
  });

/** «Faltam R$ 7.804,56» ou «Meta de vendas batida». */
export const textoFalta = (f: FaltaDaMeta) => (f.falta > 0 ? `Faltam ${brl(f.falta)}` : "Meta de vendas atingida");

export function FaltaNasMetas({ r }: { r: MetasDoCampo }) {
  const f = faltaDaMeta(r, hojeISO());
  if (!f) return null;
  const ate = fmtData(`${f.ate}T12:00:00`).slice(0, 5);
  return (
    <div className="mf-bloco" data-testid="metas-falta">
      {f.falta > 0 ? (
        <>
          <span>Faltam para a meta de vendas</span>
          <b className="mt-total">{brl(f.falta)}</b>
          <span data-testid="metas-por-dia">{f.porDia != null ? <>Equivale a <b className="num">{brl(f.porDia)}</b> por dia útil até {ate}</> : `Não há mais dia útil neste mês (até ${ate}).`}</span>
        </>
      ) : (
        <>
          <span>Meta de vendas atingida</span>
          <b className="mt-total">{brl(f.realizado)}</b>
          <span>A meta era {brl(f.meta)}.</span>
        </>
      )}
      <DeQuando em={r.guardada_em} />
    </div>
  );
}

/** A mesma linha em «Hoje», com o traço do ritmo; leva a «Metas e ranking». */
export function FaltaNoHoje({ r }: { r: MetasDoCampo | undefined }) {
  const f = faltaDaMeta(r, hojeISO());
  if (!r || !f) return null;
  const pct = Math.max(0, Math.min(100, f.pct));
  return (
    <Link to="/campo/metas" className="cp-card mf-hoje" data-testid="hoje-meta">
      <span className="mf-l">
        <b>{textoFalta(f)}{f.falta > 0 ? " para a meta" : ""}</b>
        <span className="num">{f.pct}%<CaretRight className="ic" aria-hidden="true" /></span>
      </span>
      <span className={`mt-track ${f.abaixo ? "w" : "ok"}`} role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={pct} aria-label={`Meta de vendas: ${f.pct}%`}>
        <i style={{ transform: `scaleX(${pct / 100})` }} /><span className="ritmo" style={{ left: `${f.esperadoPct}%` }} />
      </span>
      <DeQuando em={r.guardada_em} />
    </Link>
  );
}
