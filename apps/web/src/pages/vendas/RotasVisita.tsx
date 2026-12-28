import { rotuloMotivo } from "../../lib/entregas-rotulos";
import { msgFixa } from "../../lib/erro";
import { Check, Gear, MapPin, MapPinLine, Plus, Path as RouteIcon } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { lazy, Suspense, useMemo, useState } from "react";
import { brl } from "../../lib/format";
import { useUrlLocal } from "../../lib/imagem";
import { api, useCan } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { Mapa, type PinoMapa } from "../../ui/Mapa";
import { Empty, Field, Input, Select, ListaTruncada, Spinner, Tabs, useToast } from "../../ui/ui";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroCarregar, ErroOpcoes, estadoDaLista } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { useFuncionariosOpcoes } from "../../lib/listas-apoio";
import { hoje as hojeISO, VendasTabs } from "./comum";
import { detalheDaVisita, diaCurtoRota as diaCurto, horaVisita as hora, quandoVisita as quando, totaisRotasDia, useListaRotasVisita, useRotaDetalheQuery, useRotasConfig as useConfig, useRotasDiaQuery, useRotasSemanaQuery, useVisitasContestadas, useVisitasContestadasQuery, type ConfigRotas as Config, type RotaVisitaDet as Rota } from "./rotas-visita-dados";
import "./rotas-visita.css";
import { distanciaCurta } from "../../lib/numeros";
import { SelectBusca } from "../../ui/SelectBusca";

const RotasVisitaCelular = lazy(() => import("./RotasVisitaCelular"));
const MontarRota = lazy(() => import("./RotasVisitaEdicao").then((m) => ({ default: m.MontarRota })));
const AncoraModal = lazy(() => import("./RotasVisitaEdicao").then((m) => ({ default: m.AncoraModal })));
const Ajustes = lazy(() => import("./RotasVisitaEdicao").then((m) => ({ default: m.Ajustes })));

// ---------- Hoje ----------

function Hoje() {
  const [data, setData] = useState(hojeISO());
  const [sel, setSel] = useState<string>("");
  const lista = useRotasDiaQuery(data);
  const cfg = useConfig();
  const itens = lista.data?.itens ?? [];
  const escolhida = itens.find((r) => r.id === sel) ?? itens[0];
  const det = useRotaDetalheQuery(escolhida?.id);
  const tot = totaisRotasDia(itens);
  return (
    <div className="rv-corpo" data-testid="rotas-hoje">
      <div className="toolbar">
        <Field label="Dia"><Input type="date" value={data} onChange={(e) => e.target.value && setData(e.target.value)} aria-label="Dia das rotas" data-testid="rotas-dia" /></Field>
      </div>
      <div className="stats rv-kpis">
        {[["Visitas realizadas", `${tot.v} de ${tot.p}`], ["Pedidos na rota", String(tot.n)], ["Vendido na rota", brl(tot.val)], ["Contestadas", String(tot.c)]].map(([l, v]) => (
          <div className="stat" key={l}><div className="l">{l}</div><div className="v num" data-testid={`rotas-kpi-${l.split(" ")[0]!.toLowerCase()}`}>{v}</div></div>
        ))}
      </div>
      {lista.data?.truncada && <ListaTruncada teto={lista.data.truncada} />}
      <AvisoAtualizar q={lista} />
      {/* UX-48: sem os ajustes (`cfg`) o detalhe do vendedor não aparece; a aba pai já os exige, e se a atualização falhar aqui a faixa avisa */}
      <ErroApoio consultas={[[cfg, OQUE.ajustesRotas]]} />
      <CorpoDaLista
        q={lista}
        oque="as rotas do dia"
        vazio={itens.length === 0 ? <Empty icon={<RouteIcon className="ic lg" />} title="Nenhuma rota neste dia" text="Monte a rota de um vendedor na aba «Rotas»." /> : null}
      >
        <div className="rv-duas">
          <div className="rv-vend" role="list">
            {itens.map((r) => (
              <button type="button" key={r.id} role="listitem" className={`rv-v ${r.id === escolhida?.id ? "on" : ""}`} onClick={() => setSel(r.id)} data-testid="rotas-vendedor">
                <span className="rv-ini">{r.vendedor.nome.split(" ").map((x) => x[0]).slice(0, 2).join("").toUpperCase()}</span>
                <span className="rv-v-tx"><b>{r.vendedor.nome}</b><small>{r.cumprimento.visitadas}/{r.cumprimento.paradas} visitas · {r.cumprimento.pedidos} {r.cumprimento.pedidos === 1 ? "pedido" : "pedidos"} · {brl(r.cumprimento.valor)}</small></span>
                <span className="rv-bar" aria-hidden="true"><i style={{ transform: `scaleX(${r.cumprimento.paradas ? r.cumprimento.visitadas / r.cumprimento.paradas : 0})` }} /></span>
                {r.cumprimento.contestadas > 0 && <span className="rv-pill w">{r.cumprimento.contestadas} {r.cumprimento.contestadas === 1 ? "contestada" : "contestadas"}</span>}
              </button>
            ))}
          </div>
          {estadoDaLista(det, false) === "erro" && <ErroCarregar q={det} oque="a rota" />}
          {det.data && cfg.data && <DetalheDia rota={det.data} cfg={cfg.data} />}
        </div>
      </CorpoDaLista>
    </div>
  );
}

function DetalheDia({ rota, cfg }: { rota: Rota; cfg: Config }) {
  const pinos: PinoMapa[] = rota.paradas.filter((p) => p.lat != null && p.lng != null).map((p) => ({ id: p.id, lat: p.lat!, lng: p.lng!, rotulo: String(p.ordem), titulo: p.nome, tom: p.visita_id ? (p.visita_status === "contestada" ? "cont" : "feito") : undefined }));
  return (
    <div className="card rv-det" data-testid="rotas-detalhe">
      <h3>{rota.vendedor.nome} <small>{rota.nome || diaCurto(rota.data)}</small></h3>
      {pinos.length > 0 ? <Mapa pinos={pinos} altura={220} tilesUrl={cfg.tiles_url} pmtilesUrl={cfg.pmtiles_url} atribuicao={cfg.atribuicao} rotulo={`Mapa da rota de ${rota.vendedor.nome}`} /> : <p className="muted">Nenhum cliente desta rota tem ponto no mapa ainda.</p>}
      <ol className="rv-tl">
        {rota.visitas.map((v) => (
          <li key={v.id}><time>{hora(v.checkin_em)}</time><span className={`rv-d ${v.status === "contestada" ? "w" : ""}`} /><span><b>{v.cliente_nome}</b><small>{detalheDaVisita(v)}</small></span></li>
        ))}
        {rota.paradas.filter((p) => !p.visita_id).map((p) => (
          <li key={p.id}><time>—</time><span className="rv-d n" /><span><b>{p.nome}</b><small>Ainda não visitado</small></span></li>
        ))}
      </ol>
    </div>
  );
}

// ---------- Contestadas ----------

function FotoVisita({ id }: { id: string }) {
  const [blob, setBlob] = useState<Blob | null>(null);
  const url = useUrlLocal(blob);
  const toast = useToast();
  if (url) return <img className="rv-foto" src={url} alt="Fachada do cliente no check-in" />;
  return <button type="button" className="btn sm" onClick={() => void api.download(`/rotas-visita/visitas/${id}/foto`).then(({ blob: b }) => setBlob(b)).catch((e) => toast(msgFixa(e, "Não foi possível abrir a foto."), "erro"))}>Ver a foto da fachada</button>;
}

function Contestadas({ cfg }: { cfg: Config }) {
  const { can, vend, setVend, situacao, setSituacao, de, setDe, ancora, setAncora, julgar } = useVisitasContestadas();
  const vends = useFuncionariosOpcoes();
  const lista = useVisitasContestadasQuery(vend, situacao, de);
  const itens = lista.data ?? [];
  return (
    <div className="rv-corpo" data-testid="rotas-contestadas">
      <div className="toolbar">
        <Field label="Vendedor"><SelectBusca value={vend} onChange={(e) => setVend(e.target.value)} placeholder="Todos" options={vends.data ?? []} aria-label="Vendedor" /></Field>
        <Field label="Situação"><Select value={situacao} onChange={(e) => setSituacao(e.target.value as "pendentes" | "decididas")} options={[{ value: "pendentes", label: "Aguardando decisão" }, { value: "decididas", label: "Já decididas" }]} aria-label="Situação" /></Field>
        <Field label="Desde"><Input type="date" value={de} onChange={(e) => e.target.value && setDe(e.target.value)} aria-label="Contestadas desde" /></Field>
      </div>
      <ErroOpcoes q={vends} oque={OQUE.vendedores} />
      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque="as visitas contestadas"
        vazio={itens.length === 0 ? <Empty icon={<Check className="ic lg" />} title={situacao === "pendentes" ? "Nenhuma visita contestada aguardando decisão" : "Nenhuma visita decidida neste período"} text="Visitas fora do raio, com GPS impreciso ou sem GPS aparecem aqui." /> : null}
      >
        <div className="rv-cont">
          {itens.map((v) => (
            <article className="card rv-c" key={v.id} data-testid="visita-contestada">
              <div className="rv-c-h"><span><b>{v.cliente_nome}</b><small>{v.vendedor.nome} · {quando(v.checkin_em)}</small></span><span className={`rv-pill ${v.revisao === "aceita" ? "ok" : "w"}`}>{v.revisao === "aceita" ? "Aceita" : v.revisao === "mantida" ? "Mantida" : "Contestada"}</span></div>
              <p className="rv-c-d"><MapPin className="ic" /> {rotuloMotivo[v.motivo] ?? v.motivo}{v.distancia_m != null ? ` · ${distanciaCurta(v.distancia_m)} do cliente` : ""}{v.precisao_m != null ? ` · GPS ${Math.round(v.precisao_m)} m` : ""}{v.ponto_apagado ? " · posição excluída (mais de 12 meses)" : ""}</p>
              {v.justificativa && <p className="rv-quote">«{v.justificativa}»</p>}
              {v.tem_foto && <FotoVisita id={v.id} />}
              {can("rotas.editar") && (
                <div className="rv-c-a">
                  {!v.revisao && <button type="button" className="btn sm primary" disabled={julgar.isPending} onClick={() => julgar.mutate({ id: v.id, decisao: "aceitar" })} data-testid="visita-aceitar"><Check className="ic" />Aceitar a visita</button>}
                  {!v.revisao && <button type="button" className="btn sm" disabled={julgar.isPending} onClick={() => julgar.mutate({ id: v.id, decisao: "manter" })} data-testid="visita-manter">Manter contestada</button>}
                  <button type="button" className="btn sm ghost" onClick={() => setAncora({ cliente: { id: v.cliente_id, nome: v.cliente_nome }, visita: v })} data-testid="visita-corrigir"><MapPinLine className="ic" />Corrigir o ponto do cliente</button>
                </div>
              )}
            </article>
          ))}
        </div>
      </CorpoDaLista>
      {ancora && (
        <Suspense fallback={<Spinner />}>
          <AncoraModal cliente={ancora.cliente} visita={ancora.visita} cfg={cfg} onFechar={() => setAncora(null)} />
        </Suspense>
      )}
    </div>
  );
}

// ---------- Rotas ----------

function ListaRotas({ cfg }: { cfg: Config }) {
  const { can, de, montando, setMontando, abrir, cancelar, confirmNode: node } = useListaRotasVisita();
  const lista = useRotasSemanaQuery(de);
  const itens = lista.data ?? [];
  if (montando) {
    return (
      <Suspense fallback={<Spinner />}>
        <MontarRota key={montando.rota?.id ?? "nova"} rota={montando.rota} cfg={cfg} onFechar={() => setMontando(null)} />
      </Suspense>
    );
  }
  return (
    <div className="rv-corpo" data-testid="rotas-lista">
      {can("rotas.editar") && <div className="toolbar"><button type="button" className="btn primary" onClick={() => void abrir(null)} data-testid="rota-nova"><Plus className="ic plus" />Montar rota</button></div>}
      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque="as rotas"
        vazio={itens.length === 0 ? <Empty icon={<RouteIcon className="ic lg" />} title="Nenhuma rota nos próximos 14 dias" text="Monte a rota de um vendedor, recebida no Modo vendedor, com mapa e check-in por GPS." /> : null}
      >
        <div className="rv-rotas">
          {itens.map((r) => (
            <div className="card rv-r" key={r.id} data-testid="rota-linha">
              <span className="rv-r-d">{diaCurto(r.data)}</span>
              <span className="rv-r-tx"><b>{r.vendedor.nome}{r.nome ? ` · ${r.nome}` : ""}</b><small>{r.cumprimento.paradas} {r.cumprimento.paradas === 1 ? "cliente" : "clientes"}{r.repete ? " · repete toda semana" : ""}</small></span>
              {can("rotas.editar") && (
                <span className="rv-r-a">
                  <button type="button" className="btn sm" onClick={() => void abrir(r)} data-testid="rota-editar">Editar</button>
                  <button type="button" className="btn sm ghost" onClick={() => void cancelar(r)} data-testid="rota-cancelar">Cancelar</button>
                </span>
              )}
            </div>
          ))}
        </div>
      </CorpoDaLista>
      {node}
    </div>
  );
}

/** Vendas › Rotas de visita (LX-05): o gestor acompanha o dia, monta as rotas e decide as visitas contestadas. */
export function RotasVisita() {
  const celular = useModoUI() === "celular";
  if (celular) {
    return (
      <Suspense fallback={<Spinner />}>
        <RotasVisitaCelular />
      </Suspense>
    );
  }
  return <RotasVisitaPadrao />;
}

function RotasVisitaPadrao() {
  const can = useCan();
  const [aba, setAba] = useState<"hoje" | "rotas" | "contestadas">("hoje");
  const [ajustes, setAjustes] = useState(false);
  const cfg = useConfig();
  // erro-silencioso: só o contador da aba «Contestadas»; a aba abre e tem o erro próprio
  const pend = useQuery({ queryKey: ["rotas-visita", "pendentes"], queryFn: () => api.call(api.client.GET("/rotas-visita/visitas", { params: { query: { situacao: "pendentes" } } })), refetchInterval: 120_000 });
  const itens = useMemo(() => [{ value: "hoje" as const, label: "Hoje" }, { value: "rotas" as const, label: "Rotas" }, { value: "contestadas" as const, label: "Contestadas", count: pend.data?.length }], [pend.data?.length]);
  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Vendas</div>
          <h1>Rotas de visita</h1>
        </div>
        <div className="actions">
          {can("rotas.editar") && <button type="button" className="btn" onClick={() => setAjustes(true)} data-testid="rotas-ajustes"><Gear className="ic" />Ajustes</button>}
        </div>
      </div>
      <VendasTabs />
      <Tabs className="reveal" items={itens} value={aba} onChange={setAba} />
      {!cfg.data ? (estadoDaLista(cfg, false) === "erro" ? <ErroCarregar q={cfg} oque="os ajustes das rotas" /> : <Spinner />) : aba === "hoje" ? <Hoje /> : aba === "rotas" ? <ListaRotas cfg={cfg.data} /> : <Contestadas cfg={cfg.data} />}
      {ajustes && cfg.data && (
        <Suspense fallback={<Spinner />}>
          <Ajustes cfg={cfg.data} onFechar={() => setAjustes(false)} />
        </Suspense>
      )}
    </>
  );
}
