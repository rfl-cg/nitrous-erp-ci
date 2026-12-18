import type { Schemas } from "@nitrous/api-client";
import { ArrowLeft, CaretDown, CaretUp, ChatCircleText, MapTrifold, Truck, Warning } from "@phosphor-icons/react";
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { lazy, Suspense, useState } from "react";
import { api, useCan } from "../../lib/session";
import type { PinoMapa } from "../../ui/Mapa";
import { Empty, Modal, Spinner, useToast } from "../../ui/ui";
import { ErroCarregar, erroDoDetalhe } from "../../ui/ErroCarregar";
import "./entregas.css";
import "./acompanhamento-entregas.css";
import { hojeISO } from "../../lib/datas";
import { horaBR as hora } from "../../lib/format";

const Mapa = lazy(() => import("../../ui/Mapa").then((m) => ({ default: m.Mapa })));

type Acomp = Schemas["Acompanhamento"];
type Carga = Schemas["CargaAcompanhamento"];

const STATUS_CARGA: Record<string, [string, string]> = { separando: ["Separando", "s-wait"], pronta: ["Pronta", "s-info"], em_rota: ["Em rota", "s-info"], concluida: ["Concluída", "s-ok"], cancelada: ["Cancelada", "s-cancel"] };
const PARADA: Record<string, [string, string]> = { pendente: ["A entregar", "s-draft"], chegou: ["No local", "s-info"], entregue: ["Entregue", "s-ok"], nao_entregue: ["Não entregue", "s-wait"], adiada: ["Adiada", "s-wait"] };
const TOM: Record<string, PinoMapa["tom"]> = { entregue: "feito", nao_entregue: "cont", chegou: "agora" };
const LEGENDA: [string, string][] = [["Entregue", "feito"], ["No local", "agora"], ["Não entregue", "cont"], ["A entregar", "pend"]];

function atrasoTexto(min: number | null | undefined): string {
  if (min == null) return "";
  if (Math.abs(min) < 5) return "no horário";
  return min > 0 ? `${min} min de atraso` : `${-min} min adiantada`;
}

/** Vendas › Entregas › Acompanhamento (ENT-05): o dia das cargas para o gestor, sempre atualizado enquanto a aba está visível. */
export function AcompanhamentoEntregas() {
  const can = useCan();
  const [dia, setDia] = useState(hojeISO());
  const [avisos, setAvisos] = useState(false);
  const [mapa, setMapa] = useState(true);
  const q = useQuery({
    queryKey: ["/entregas/acompanhamento", dia],
    queryFn: () => api.call(api.client.GET("/entregas/acompanhamento", { params: { query: { dia } } })),
    placeholderData: keepPreviousData,
    refetchInterval: 30_000, // só com a aba visível: o React Query pausa a consulta em segundo plano
    refetchOnWindowFocus: true,
  });
  const d = q.data;
  const r = d?.resumo;
  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Vendas</div>
          <h1>Acompanhamento das entregas</h1>
        </div>
        <div className="actions">
          <Link to="/vendas/entregas" className="btn" data-testid="acomp-voltar"><ArrowLeft className="ic" />Entregas</Link>
          <input type="date" className="acomp-dia" value={dia} onChange={(e) => setDia(e.target.value)} aria-label="Dia" data-testid="acomp-dia" />
          {can("vendas.auxiliares.editar") && <button className="btn" onClick={() => setAvisos(true)} data-testid="acomp-avisos"><ChatCircleText className="ic" />Avisos ao cliente</button>}
        </div>
      </div>
      <div className="stats reveal" data-testid="acomp-resumo">
        {[
          ["Cargas na rua", `${r?.na_rua ?? 0} de ${r?.cargas ?? 0}`],
          ["Entregues", `${r?.entregues ?? 0} de ${r?.paradas ?? 0}`],
          ["Pendentes", String(r?.pendentes ?? 0)],
          ["Não entregues", String(r?.nao_entregues ?? 0)],
          ["Cargas atrasadas", String(r?.atrasadas ?? 0)],
        ].map(([l, v]) => (
          <div className="stat" key={l}><div className="l">{l}</div><div className="v num">{v}</div></div>
        ))}
      </div>
      {q.isLoading ? <Spinner /> : q.isError ? <Empty title="Não foi possível carregar o acompanhamento" text="Tente de novo em instantes." /> : !d || d.cargas.length === 0 ? (
        <Empty icon={<Truck />} title="Nenhuma carga neste dia" text="As cargas do dia e o andamento de cada parada aparecem aqui." />
      ) : (
        <>
          <div className="acomp-barra">
            <button className="btn sm" aria-pressed={mapa} onClick={() => setMapa((v) => !v)} data-testid="acomp-mapa-alternar"><MapTrifold className="ic" />{mapa ? "Esconder o mapa" : "Mostrar o mapa"}</button>
            <small className="acomp-atual" data-testid="acomp-atualizado">Atualizado às {hora(d.atualizado_em)} · renova sozinho a cada 30 segundos</small>
          </div>
          {mapa && <MapaDoDia d={d} />}
          <div className="acomp-cargas" data-testid="acomp-cargas">
            {d.cargas.map((c) => <CartaoCarga key={c.id} c={c} />)}
          </div>
        </>
      )}
      {avisos && <AvisosCliente onFechar={() => setAvisos(false)} />}
    </>
  );
}

function MapaDoDia({ d }: { d: Acomp }) {
  const pinos: PinoMapa[] = [];
  for (const c of d.cargas) {
    if (c.origem_lat != null && c.origem_lng != null) pinos.push({ id: `loja-${c.id}`, lat: c.origem_lat, lng: c.origem_lng, rotulo: "L", tom: "novo", titulo: `Loja: saída da carga nº ${c.numero}` });
    for (const p of c.paradas) {
      if (p.lat == null || p.lng == null) continue;
      pinos.push({ id: p.id, lat: p.lat, lng: p.lng, rotulo: String(p.ordem + 1), tom: TOM[p.status], titulo: `Carga nº ${c.numero}, parada ${p.ordem + 1}: ${p.cliente_nome} (${PARADA[p.status]?.[0] ?? p.status})` });
    }
  }
  if (pinos.length === 0) return <p className="acomp-sem-mapa" data-testid="acomp-sem-mapa">Nenhuma parada tem ponto no mapa ainda. Otimize a rota da carga para localizar os endereços.</p>;
  return (
    <div className="acomp-mapa" data-testid="acomp-mapa" data-pinos={pinos.length}>
      <Suspense fallback={<Spinner />}>
        <Mapa pinos={pinos} trajeto={false} altura={320} tilesUrl={d.tiles_url} pmtilesUrl={d.pmtiles_url} atribuicao={d.atribuicao} rotulo="Mapa das entregas do dia" />
      </Suspense>
      <ul className="acomp-legenda" aria-label="Legenda do mapa">
        {LEGENDA.map(([t, k]) => <li key={k}><span className={`acomp-bola ${k}`} aria-hidden />{t}</li>)}
      </ul>
    </div>
  );
}

function CartaoCarga({ c }: { c: Carga }) {
  const [aberta, setAberta] = useState(c.status === "em_rota");
  const [st, cls] = STATUS_CARGA[c.status] ?? [c.status, "s-draft"];
  const p = c.progresso;
  const atrasada = c.atraso_min != null && c.atraso_min >= 15 && c.status === "em_rota";
  return (
    <section className="acomp-carga" data-testid="acomp-carga" data-status={c.status} aria-label={`Carga nº ${c.numero}`}>
      <header className="acomp-cab">
        <div className="acomp-tit">
          <b>Carga nº {c.numero}</b>
          <span className={`status ${cls}`}>{st}</span>
          {atrasada && <span className="status s-wait" data-testid="acomp-atrasada"><Warning className="ic" weight="fill" aria-hidden /> Atrasada</span>}
        </div>
        <button className="btn sm" aria-expanded={aberta} onClick={() => setAberta((v) => !v)} data-testid="acomp-expandir">{aberta ? <CaretUp className="ic" /> : <CaretDown className="ic" />}{aberta ? "Recolher" : "Paradas"}</button>
      </header>
      <p className="acomp-meta">{c.entregador_nome} · {c.loja_nome}</p>
      <div className="acomp-prog" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={p.percentual} aria-label={`Andamento da carga nº ${c.numero}`}>
        <span style={{ width: `${p.percentual}%` }} />
      </div>
      <p className="acomp-cont num" data-testid="acomp-contagem">
        <b>{p.entregues}</b> entregues · <b>{p.pendentes}</b> pendentes{p.nao_entregues ? <> · <b>{p.nao_entregues}</b> não entregues</> : null} · {p.percentual}%
      </p>
      <dl className="acomp-dados">
        <div><dt>Saída</dt><dd>{hora(c.saiu_em)}</dd></div>
        <div><dt>Última movimentação</dt><dd data-testid="acomp-ultimo">{hora(c.ultimo_evento_em)}</dd></div>
        <div><dt>Previsão do fim</dt><dd>{c.previsao_fim_em ? `~${hora(c.previsao_fim_em)}` : "—"}</dd></div>
        <div><dt>Contra a rota</dt><dd data-testid="acomp-atraso">{atrasoTexto(c.atraso_min) || "—"}</dd></div>
      </dl>
      {aberta && (
        <ol className="acomp-paradas">
          {c.paradas.map((x) => {
            const [pt, pc] = PARADA[x.status] ?? [x.status, "s-draft"];
            return (
              <li key={x.id} data-testid="acomp-parada" data-status={x.status}>
                <div className="acomp-p-t">
                  <span><b>{x.ordem + 1}.</b> {x.cliente_nome || `Venda ${x.numero_venda}`}</span>
                  <span className={`status ${pc}`}>{pt}</span>
                </div>
                {x.endereco && <small>{x.endereco}</small>}
                {x.eta_atual_em && <small className="ent-eta">chega ~{hora(x.eta_atual_em)}{x.prevista_em && hora(x.prevista_em) !== hora(x.eta_atual_em) ? ` (previsto ${hora(x.prevista_em)})` : ""}</small>}
                {x.motivo && x.status === "nao_entregue" && <small>Motivo: {x.motivo}</small>}
                {x.eventos.length > 0 && (
                  <ul className="acomp-tempo" aria-label="Linha do tempo">
                    {x.eventos.map((e, i) => <li key={i} className={e.real ? "real" : "previsto"} data-testid="acomp-evento"><time>{hora(e.em)}</time> {e.rotulo}</li>)}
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

// ---------- Avisos ao cliente ----------

function AvisosCliente({ onFechar }: { onFechar: () => void }) {
  const toast = useToast();
  const qc = useQueryClient();
  const q = useQuery({ queryKey: ["/entregas/acompanhamento/avisos"], queryFn: () => api.call(api.client.GET("/entregas/acompanhamento/avisos")) });
  const [f, setF] = useState<{ saida_ativo: boolean; saida_texto: string; entregue_ativo: boolean; entregue_texto: string } | null>(null);
  const v = f ?? (q.data ? { saida_ativo: q.data.saida_ativo, saida_texto: q.data.saida_texto, entregue_ativo: q.data.entregue_ativo, entregue_texto: q.data.entregue_texto } : null);
  const salvar = useMutation({
    mutationFn: () => api.call(api.client.PUT("/entregas/acompanhamento/avisos", { body: v! })),
    onSuccess: () => { toast("Avisos salvos"); void qc.invalidateQueries({ queryKey: ["/entregas/acompanhamento/avisos"] }); onFechar(); },
    onError: (e) => toast((e as Error).message || "Não foi possível salvar.", "erro"),
  });
  return (
    <Modal open onClose={onFechar} title="Avisos ao cliente" footer={<><button className="btn" onClick={onFechar}>Cancelar</button><button className="btn primary" disabled={!v || salvar.isPending} onClick={() => salvar.mutate()} data-testid="acomp-avisos-salvar">Salvar</button></>}>
      {erroDoDetalhe(q) ? <ErroCarregar q={q} oque="os avisos ao cliente" /> : !q.data || !v ? <Spinner /> : (
        <div className="ent-nova" data-testid="acomp-avisos-form">
          <p className="ent-sub">Mensagem de WhatsApp para o cliente, pela fila de mensagens da empresa. Só vai para quem deu consentimento; quem não deu aparece como «bloqueada» em Configurações › Canais de mensagem. Cada cliente recebe cada aviso uma vez só.</p>
          <label className="acomp-check"><input type="checkbox" checked={v.saida_ativo} onChange={(e) => setF({ ...v, saida_ativo: e.target.checked })} data-testid="acomp-aviso-saida" />Avisar quando a carga sair para entrega</label>
          <label className="ent-campo">Texto do aviso de saída
            <textarea rows={4} maxLength={1000} value={v.saida_texto} placeholder={q.data.padrao_saida} onChange={(e) => setF({ ...v, saida_texto: e.target.value })} data-testid="acomp-texto-saida" />
          </label>
          <label className="acomp-check"><input type="checkbox" checked={v.entregue_ativo} onChange={(e) => setF({ ...v, entregue_ativo: e.target.checked })} data-testid="acomp-aviso-entregue" />Avisar quando a entrega for feita</label>
          <label className="ent-campo">Texto do aviso de entrega
            <textarea rows={3} maxLength={1000} value={v.entregue_texto} placeholder={q.data.padrao_entregue} onChange={(e) => setF({ ...v, entregue_texto: e.target.value })} data-testid="acomp-texto-entregue" />
          </label>
          <small className="ent-sub">Deixe o texto vazio para usar o padrão. Tags: {q.data.variaveis}</small>
        </div>
      )}
    </Modal>
  );
}
