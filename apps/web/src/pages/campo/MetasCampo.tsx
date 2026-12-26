import type { Schemas } from "@nitrous/api-client";
import { Info, Trophy } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { capitalizar, nomeDoMes } from "../../lib/datas";
import { brl, contagem } from "../../lib/format";
import { api } from "../../lib/session";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { Empty, Spinner } from "../../ui/ui";
import { escopoDe } from "../../lib/offline/armazem";
import { useMe } from "../../lib/session";
import { FaltaNasMetas, useMetasCampo } from "./meta-falta";
import "./crm-campo.css";
import "./crm-campo-f2.css";

export type MetaProgresso = Schemas["MetaProgresso"];
export type LinhaRanking = Schemas["LinhaRanking"];
export type MetasRanking = Schemas["MetasRanking"];

export const useMetasRanking = (mes?: string) =>
  useQuery({ queryKey: ["crm", "metas", mes ?? "atual"], staleTime: 30_000, retry: false, queryFn: () => api.call(api.client.GET("/crm-campo/metas", { params: { query: { mes } } })) });

const tom = (s: MetaProgresso["situacao"]) => (s === "abaixo" ? "w" : "ok");

/** O texto «41 clientes / 43 (80%)» de cada meta: valor em reais; as outras em unidades. */
function textoMeta(m: MetaProgresso): { real: string; meta: string | null } {
  if (m.tipo === "valor") return { real: brl(m.realizado), meta: m.meta ? brl(m.meta) : null };
  const [um, varios] = m.tipo === "mix" ? ["linha", "linhas"] as const : ["cliente", "clientes"] as const;
  const sufixo = m.tipo === "positivacao" && m.base ? ` (${Math.round((Number(m.meta) * 100) / m.base)}% da carteira)` : "";
  return { real: contagem(Number(m.realizado), um, varios), meta: m.meta ? `${m.meta}${sufixo}` : null };
}

/** Uma meta com o traço do ritmo esperado do mês (só `transform`: a barra cresce com scaleX). */
export function ProgressoLinha({ m, esperadoPct }: { m: MetaProgresso; esperadoPct: number }) {
  const { real, meta } = textoMeta(m);
  const pct = Math.max(0, Math.min(100, m.pct));
  return (
    <div className="mt-prog" data-testid={`meta-${m.tipo}`}>
      <div className="l"><span>{m.rotulo}</span><b className="num">{real}{meta && <> <span>/ {meta}</span></>}</b></div>
      {meta ? (
        <div className={`mt-track ${tom(m.situacao)}`} role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={m.pct} aria-label={`${m.rotulo}: ${m.pct}% da meta`}>
          <i style={{ transform: `scaleX(${pct / 100})` }} /><span className="ritmo" style={{ left: `${esperadoPct}%` }} />
        </div>
      ) : <span className="mt-hint">Sem meta definida para o mês.</span>}
    </div>
  );
}

export const rotuloSituacao = (s: MetaProgresso["situacao"]) => (s === "atingida" ? "Atingida" : s === "no_ritmo" ? "No ritmo" : s === "abaixo" ? "Abaixo do ritmo" : "Sem meta");

/** O vendedor vê os próprios números e a comissão prevista; dos colegas, só a posição e o percentual. */
export function CampoMetas() {
  const { data: me } = useMe();
  const q = useMetasCampo(me ? escopoDe(me) : undefined); // VU-15: guardado no aparelho, abre sem sinal
  if (!me || q.isLoading) return <div className="cp-pg"><div className="cp-centro"><Spinner /></div></div>;
  if (estadoDaLista(q, false) === "erro") return <div className="cp-pg"><ErroCarregar q={q} oque="as metas" /></div>;
  const r = q.data;
  if (!r) return <div className="cp-pg"><Empty icon={<Trophy className="ic lg" />} title="Metas indisponíveis" text="Abra com sinal para ver as suas metas e o ranking da equipe." /></div>;
  const eu = r.ranking.find((l) => l.voce);
  const d = eu?.detalhe ?? null;
  const pior = d?.metas.filter((m) => m.situacao !== "sem_meta").some((m) => m.situacao === "abaixo");
  const comMeta = d?.metas.some((m) => m.situacao !== "sem_meta");
  const ultimoDia = r.dias_mes;
  return (
    <div className="cp-pg" data-testid="campo-metas">
      <div className="mt-mes"><b>{capitalizar(nomeDoMes(Number(r.mes.slice(5, 7)) - 1)!)} · dia {r.dias_passados} de {r.dias_mes}</b></div>
      {d ? (
        <>
          <div className="mt-card" data-testid="metas-minhas">
            <div className="cp-lab" style={{ margin: 0 }}>
              <span>Suas metas do mês</span>
              {comMeta && <span className={`crm-pill ${pior ? "w" : "ok"}`}>{pior ? "Abaixo do ritmo" : "No ritmo"}</span>}
            </div>
            <FaltaNasMetas r={r} />
            {d.metas.map((m) => <ProgressoLinha key={m.tipo} m={m} esperadoPct={r.esperado_pct} />)}
            <span className="mt-hint">Traço preto = ritmo esperado para o dia {r.dias_passados} ({r.esperado_pct}% do mês).</span>
          </div>
          {d.comissao_prevista != null && (
            <div className="mt-card acc" data-testid="metas-comissao">
              <div className="cp-lab" style={{ margin: 0 }}><span>Comissão prevista</span></div>
              <div className="mt-total">{brl(d.comissao_prevista)}</div>
              <span className="mt-hint">
                Comissão do mês até hoje{Number(d.bonus_conquistado) > 0 ? ` e ${brl(d.bonus_conquistado)} de bônus já conquistado` : ""}.
                {d.comissao_se_bater != null && <> Se bater as metas até o dia {ultimoDia}: <b>{brl(d.comissao_se_bater)}</b>.</>} É uma projeção, não o fechamento.
              </span>
            </div>
          )}
        </>
      ) : (
        <Empty icon={<Trophy className="ic lg" />} title="Você ainda não aparece no ranking" text="Quando houver uma meta ou uma venda sua no mês, ela aparece aqui." />
      )}
      <div className="mt-lab">Ranking da equipe · vendas sobre a meta</div>
      <div className="mt-card mt-rank" data-testid="metas-ranking">
        {r.ranking.length === 0 ? <span className="crm-vazio">Ninguém tem meta ou venda neste mês.</span> : r.ranking.map((l) => <LinhaDoRanking key={l.vendedor_id} l={l} />)}
      </div>
      <div className="mt-regras"><Info className="ic" /><span>Você vê só a posição e o percentual dos colegas, nunca a comissão nem os valores deles. A meta e a regra da comissão são definidas pelo supervisor.</span></div>
    </div>
  );
}

export function LinhaDoRanking({ l }: { l: LinhaRanking }) {
  return (
    <div className={`mt-li ${l.voce ? "voce" : ""}`} data-testid="metas-linha" data-voce={l.voce ? "1" : "0"}>
      <span className={`rank-n ${l.posicao === 1 ? "p1" : ""}`}>{l.posicao}</span>
      <div><b>{l.voce ? `Você · ${l.nome}` : l.nome}</b>{l.detalhe && <small className="num">{brl(l.detalhe.valor)}</small>}</div>
      <b className="mt-pct">{l.pct_vendas != null ? `${l.pct_vendas}%` : "—"}</b>
    </div>
  );
}
