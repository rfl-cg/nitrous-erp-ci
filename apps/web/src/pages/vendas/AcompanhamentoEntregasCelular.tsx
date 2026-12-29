// CEL-07: visão de celular de Vendas › Entregas › Acompanhamento (`/vendas/entregas/acompanhamento`), usando os moldes
// de `ui/celular/` e `acompanhamento-dados.ts`. Carrega em chunk separado: computador e tablet não baixam este arquivo.
import { ArrowLeft, CalendarBlank, CaretDown, CaretUp, ChatCircleText, MapTrifold, Truck, Warning } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { lazy, Suspense, useState } from "react";
import { hojeISO } from "../../lib/datas";
import { statusCarga, statusParada } from "../../lib/entregas-rotulos";
import { horaBR as hora, plural } from "../../lib/format";
import { useCan } from "../../lib/session";
import { ErroCarregar, erroDoDetalhe } from "../../ui/ErroCarregar";
import type { PinoMapa } from "../../ui/Mapa";
import { Button, Empty, Spinner } from "../../ui/ui";
import { EsqueletoLista } from "../../ui/celular/Estados";
import { Folha } from "../../ui/celular/Folha";
import { atrasoTexto, LEGENDA_ACOMP, TOM_ACOMP, useAcompanhamentoQuery, useAvisosEntregasQuery, useSalvarAvisosEntregas, type AcompanhamentoDados, type CargaAcomp } from "./acompanhamento-dados";
import "../../ui/celular/ficha.css";
import "./entregas.css";
import "./acompanhamento-entregas.css";
import "./entregas-gestor-celular.css";

const Mapa = lazy(() => import("../../ui/Mapa").then((m) => ({ default: m.Mapa })));

export default function AcompanhamentoEntregasCelular() {
  const can = useCan();
  const [dia, setDia] = useState(hojeISO());
  const [avisos, setAvisos] = useState(false);
  const [mapa, setMapa] = useState(true);
  const q = useAcompanhamentoQuery(dia);
  const d = q.data;
  const r = d?.resumo;

  return (
    <div className="cel cel-mg" data-testid="acomp-celular">
      <div className="cel-mg-topo">
        <div className="cel-mg-topo-linha">
          <Link to="/vendas/entregas" className="btn sm" data-testid="acomp-voltar">
            <ArrowLeft className="ic" aria-hidden="true" />Entregas
          </Link>
          {can("vendas.auxiliares.editar") && (
            <button type="button" className="btn sm" onClick={() => setAvisos(true)} data-testid="acomp-avisos">
              <ChatCircleText className="ic" aria-hidden="true" />Avisos ao cliente
            </button>
          )}
        </div>
        <div className="cel-mg-topo-linha">
          <h1>Acompanhamento das entregas</h1>
        </div>
        <label className="cel-mg-data">
          <CalendarBlank className="ic" aria-hidden="true" />
          <input type="date" value={dia} onChange={(e) => setDia(e.target.value)} aria-label="Dia" data-testid="acomp-dia" />
        </label>
      </div>

      <div className="cel-cartao cel-mg-stats" data-testid="acomp-resumo">
        {[
          ["Cargas em rota", `${r?.na_rua ?? 0} de ${r?.cargas ?? 0}`],
          ["Entregues", `${r?.entregues ?? 0} de ${r?.paradas ?? 0}`],
          ["Pendentes", String(r?.pendentes ?? 0)],
          ["Não entregues", String(r?.nao_entregues ?? 0)],
          ["Cargas atrasadas", String(r?.atrasadas ?? 0)],
        ].map(([l, v]) => (
          <div className="cel-mg-stat" key={l}>
            <span className="cel-mg-stat-l">{l}</span>
            <strong className="cel-mg-stat-v">{v}</strong>
          </div>
        ))}
      </div>

      {q.isLoading ? (
        <EsqueletoLista />
      ) : q.isError ? (
        <ErroCarregar q={q} oque="o acompanhamento" />
      ) : !d || d.cargas.length === 0 ? (
        <Empty icon={<Truck />} title="Nenhuma carga neste dia" text="As cargas do dia e o andamento de cada parada aparecem aqui." />
      ) : (
        <>
          <div className="cel-mg-barra">
            <button type="button" className="btn sm" aria-pressed={mapa} onClick={() => setMapa((v) => !v)} data-testid="acomp-mapa-alternar">
              <MapTrifold className="ic" aria-hidden="true" />{mapa ? "Esconder o mapa" : "Mostrar o mapa"}
            </button>
            <small className="acomp-atual" data-testid="acomp-atualizado">Atualizado às {hora(d.atualizado_em)} · atualizado automaticamente a cada 30 segundos</small>
          </div>
          {mapa && <MapaDoDiaCelular d={d} />}
          <div className="cel-mg" data-testid="acomp-cargas">
            {d.cargas.map((c) => <CartaoCargaCelular key={c.id} c={c} />)}
          </div>
        </>
      )}

      {avisos && <AvisosClienteFolha onFechar={() => setAvisos(false)} />}
    </div>
  );
}

function MapaDoDiaCelular({ d }: { d: AcompanhamentoDados }) {
  const pinos: PinoMapa[] = [];
  for (const c of d.cargas) {
    if (c.origem_lat != null && c.origem_lng != null) pinos.push({ id: `loja-${c.id}`, lat: c.origem_lat, lng: c.origem_lng, rotulo: "L", tom: "novo", titulo: `Loja: saída da carga nº ${c.numero}` });
    for (const p of c.paradas) {
      if (p.lat == null || p.lng == null) continue;
      pinos.push({ id: p.id, lat: p.lat, lng: p.lng, rotulo: String(p.ordem + 1), tom: TOM_ACOMP[p.status], titulo: `Carga nº ${c.numero}, parada ${p.ordem + 1}: ${p.cliente_nome} (${statusParada(p.status)[0]})` });
    }
  }
  if (pinos.length === 0) return <p className="acomp-sem-mapa" data-testid="acomp-sem-mapa">Nenhuma parada tem ponto no mapa ainda. Otimize a rota da carga para localizar os endereços.</p>;
  return (
    <div className="acomp-mapa" data-testid="acomp-mapa" data-pinos={pinos.length}>
      <Suspense fallback={<Spinner />}>
        <Mapa pinos={pinos} trajeto={false} altura={260} tilesUrl={d.tiles_url} pmtilesUrl={d.pmtiles_url} atribuicao={d.atribuicao} rotulo="Mapa das entregas do dia" />
      </Suspense>
      <ul className="acomp-legenda" aria-label="Legenda do mapa">
        {LEGENDA_ACOMP.map(([t, k]) => <li key={k}><span className={`acomp-bola ${k}`} aria-hidden="true" />{t}</li>)}
      </ul>
    </div>
  );
}

function CartaoCargaCelular({ c }: { c: CargaAcomp }) {
  const [aberta, setAberta] = useState(c.status === "em_rota");
  const [st, cls] = statusCarga(c.status);
  const p = c.progresso;
  const atrasada = c.atraso_min != null && c.atraso_min >= 15 && c.status === "em_rota";
  return (
    <section className="cel-cartao cel-mg-bloco" data-testid="acomp-carga" data-status={c.status} aria-label={`Carga nº ${c.numero}`}>
      <header className="cel-mg-bloco-cab">
        <div className="acomp-tit">
          <b>Carga nº {c.numero}</b>
          <span className={`status ${cls}`}>{st}</span>
          {atrasada && <span className="status s-wait" data-testid="acomp-atrasada"><Warning className="ic" weight="fill" aria-hidden="true" /> Atrasada</span>}
        </div>
        <button type="button" className="btn sm" aria-expanded={aberta} onClick={() => setAberta((v) => !v)} data-testid="acomp-expandir">
          {aberta ? <CaretUp className="ic" aria-hidden="true" /> : <CaretDown className="ic" aria-hidden="true" />}
          {aberta ? "Recolher" : "Paradas"}
        </button>
      </header>
      <p className="acomp-meta">{c.entregador_nome} · {c.loja_nome}</p>
      <div className="acomp-prog" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={p.percentual} aria-label={`Andamento da carga nº ${c.numero}`}>
        <span style={{ width: `${p.percentual}%` }} />
      </div>
      <p className="acomp-cont num" data-testid="acomp-contagem">
        <b>{p.entregues}</b> {plural(p.entregues, "entregue", "entregues")} · <b>{p.pendentes}</b> {plural(p.pendentes, "pendente", "pendentes")}{p.nao_entregues ? <> · <b>{p.nao_entregues}</b> {plural(p.nao_entregues, "não entregue", "não entregues")}</> : null} · {p.percentual}%
      </p>
      <dl className="cel-dados">
        <div><dt>Saída</dt><dd>{hora(c.saiu_em)}</dd></div>
        <div><dt>Última movimentação</dt><dd data-testid="acomp-ultimo">{hora(c.ultimo_evento_em)}</dd></div>
        <div><dt>Previsão do fim</dt><dd>{c.previsao_fim_em ? `~${hora(c.previsao_fim_em)}` : "—"}</dd></div>
        <div><dt>Contra a rota</dt><dd data-testid="acomp-atraso">{atrasoTexto(c.atraso_min) || "—"}</dd></div>
      </dl>
      {aberta && (
        <ol className="acomp-paradas">
          {c.paradas.map((x) => {
            const [pt, pc] = statusParada(x.status);
            return (
              <li key={x.id} data-testid="acomp-parada" data-status={x.status}>
                <div className="acomp-p-t">
                  <span><b>{x.ordem + 1}.</b> {x.cliente_nome || `Venda ${x.numero_venda}`}</span>
                  <span className={`status ${pc}`}>{pt}</span>
                </div>
                {x.endereco && <small>{x.endereco}</small>}
                {x.eta_atual_em && (
                  <small className="ent-eta">
                    chegada ~{hora(x.eta_atual_em)}{x.prevista_em && hora(x.prevista_em) !== hora(x.eta_atual_em) ? ` (previsto ${hora(x.prevista_em)})` : ""}
                  </small>
                )}
                {x.motivo && x.status === "nao_entregue" && <small>Motivo: {x.motivo}</small>}
                {x.eventos.length > 0 && (
                  <ul className="acomp-tempo" aria-label="Linha do tempo">
                    {x.eventos.map((e, i) => (
                      <li key={i} className={e.real ? "real" : "previsto"} data-testid="acomp-evento">
                        <time>{hora(e.em)}</time> {e.rotulo}
                      </li>
                    ))}
                  </ul>
                )}
              </li>
            );
          })}
        </ol>
      )}
    </section>
  );
}

function AvisosClienteFolha({ onFechar }: { onFechar: () => void }) {
  const q = useAvisosEntregasQuery();
  const [f, setF] = useState<{ saida_ativo: boolean; saida_texto: string; entregue_ativo: boolean; entregue_texto: string } | null>(null);
  const v = f ?? (q.data ? { saida_ativo: q.data.saida_ativo, saida_texto: q.data.saida_texto, entregue_ativo: q.data.entregue_ativo, entregue_texto: q.data.entregue_texto } : null);
  const salvar = useSalvarAvisosEntregas(onFechar);
  return (
    <Folha
      aberta
      onFechar={onFechar}
      titulo="Avisos ao cliente"
      rodape={
        <div className="cel-mg-rodape">
          <Button type="button" className="cel-bt" onClick={onFechar}>Cancelar</Button>
          <Button type="button" className="cel-bt primary" carregando={salvar.isPending} disabled={!v || salvar.isPending} onClick={() => v && salvar.mutate(v)} data-testid="acomp-avisos-salvar">Salvar</Button>
        </div>
      }
    >
      {erroDoDetalhe(q) ? (
        <ErroCarregar q={q} oque="os avisos ao cliente" />
      ) : !q.data || !v ? (
        <Spinner />
      ) : (
        <div className="cel-mg-filtros" data-testid="acomp-avisos-form">
          <p className="ent-sub">Mensagem de WhatsApp para o cliente, pela fila de mensagens da empresa. Enviada apenas a quem deu consentimento; os demais aparecem como «bloqueada» em Configurações › Canais de mensagem. Cada cliente recebe cada aviso uma única vez.</p>
          <label className="acomp-check">
            <input type="checkbox" checked={v.saida_ativo} onChange={(e) => setF({ ...v, saida_ativo: e.target.checked })} data-testid="acomp-aviso-saida" />
            Avisar quando a carga sair para entrega
          </label>
          <label className="f">
            <span>Texto do aviso de saída</span>
            <textarea rows={4} maxLength={1000} value={v.saida_texto} placeholder={q.data.padrao_saida} onChange={(e) => setF({ ...v, saida_texto: e.target.value })} data-testid="acomp-texto-saida" />
          </label>
          <label className="acomp-check">
            <input type="checkbox" checked={v.entregue_ativo} onChange={(e) => setF({ ...v, entregue_ativo: e.target.checked })} data-testid="acomp-aviso-entregue" />
            Avisar quando a entrega for feita
          </label>
          <label className="f">
            <span>Texto do aviso de entrega</span>
            <textarea rows={3} maxLength={1000} value={v.entregue_texto} placeholder={q.data.padrao_entregue} onChange={(e) => setF({ ...v, entregue_texto: e.target.value })} data-testid="acomp-texto-entregue" />
          </label>
          <small className="ent-sub">Deixe o texto vazio para usar o padrão. Tags: {q.data.variaveis}</small>
        </div>
      )}
    </Folha>
  );
}
