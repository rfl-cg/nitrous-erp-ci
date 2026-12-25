import { ArrowsClockwise, Check, ClipboardText, MapTrifold, NavigationArrow, Phone, Plus, Path as Route, UserFocus, Warning, WifiSlash } from "@phosphor-icons/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy, Suspense, useEffect, useRef, useState, type ReactNode } from "react";
import { msgErroSimples } from "../../lib/erro";
import { brl } from "../../lib/format";
import { escopoDe } from "../../lib/offline/armazem";
import { useRede } from "../../lib/offline/rede";
import { useMedia } from "../../lib/midia";
import { api, useCan, useMe } from "../../lib/session";
import { Mapa, type PinoMapa } from "../../ui/Mapa";
import { Empty, Spinner, useConfirm, useToast } from "../../ui/ui";
import { ErroCarregar } from "../../ui/ErroCarregar";
import { AdicionarVisitaSheet } from "./AdicionarVisita";
import { useCarrinho } from "./carrinho";
import { CheckinSheet, type AlvoCheckin } from "./Checkin";
import { CheckoutSheet, type AlvoCheckout } from "./Checkout";
import { Cliente360Sheet } from "./Cliente360";
import { ListaOrdenavel } from "./ListaOrdenavel";
import { OportunidadeFormSheet } from "./OportSheets";
import { EscolherCliente } from "./EscolherCliente";
import { linkNavegar, lerPosicao, rotuloMotivo, telefoneLink, useRotaCampo, type DiaVisto, type ParadaVista, type Posicao } from "./rota-local";
import "./crm-campo.css";
import "./rota.css";
import { capitalizar, fmtData, fmtDiaSemanaMes, fmtHora, hojeISO } from "../../lib/datas";

// a aba «Carteira» só baixa quando aberta: a rota fica no teto do chunk das telas de mapa
const CarteiraCartao = lazy(() => import("./Carteira").then((m) => ({ default: m.CarteiraCartao })));
const dataLonga = (iso: string) => capitalizar(fmtDiaSemanaMes(`${iso}T12:00:00`, "long"));
const dataCurta = (iso: string) => fmtDiaSemanaMes(`${iso}T12:00:00`, "short");
const horaDe = (iso: string) => fmtHora(iso);

const ROTULO_FREQ: Record<string, string> = { semanal: "Semanal", quinzenal: "Quinzenal", mensal: "Mensal" };
type CtxLinha = { alca: ReactNode; posicao: number; liRef: (el: HTMLLIElement | null) => void; arrastando: boolean; alvo: boolean };
type AcoesParada = { onCheckin: () => void; onVer: () => void; onCheckout: () => void; onExecucao: () => void };

function Parada({ p, n, atual, ehHoje, ctx, acoes }: { p: ParadaVista; n: number; atual: boolean; ehHoje: boolean; ctx: CtxLinha; acoes: AcoesParada }) {
  const andamento = !!p.visita_id && !!p.em_andamento;
  const feita = !!p.visita_id && !andamento;
  const cont = p.visita_status === "contestada";
  const detalhe = andamento
    ? `Visita em andamento${p.checkin_em ? ` desde ${horaDe(p.checkin_em)}` : ""}${p.naFila ? " · check-in na fila" : ""}`
    : feita
      ? `${p.resultado === "pedido" ? "Pedido" : "Sem pedido"}${p.duracao_min != null ? ` · ${p.duracao_min} min` : ""}${p.naFila || p.checkoutNaFila ? " · na fila para enviar" : ""}${cont ? " · contestada" : ""}`
      : p.ultima_compra
        ? `Última compra em ${fmtData(`${p.ultima_compra}T12:00:00`)}`
        : "Ainda sem compra";
  return (
    <li
      ref={ctx.liRef}
      className={`rt-stop com-alca ${feita ? "feito" : ""} ${atual ? "agora" : ""} ${p.atrasada && !feita ? "atrasada" : ""} ${ctx.arrastando ? "arrastando" : ""} ${ctx.alvo ? "alvo" : ""}`}
      data-testid="campo-parada"
      data-feita={feita ? "1" : "0"}
      data-atual={atual ? "1" : "0"}
      data-atrasada={p.atrasada && !feita ? "1" : "0"}
    >
      <span className="rt-alca">{ctx.alca}</span>
      <span className="rt-nn" aria-hidden="true">{feita ? (cont ? <Warning className="ic" /> : <Check className="ic" weight="bold" />) : n}</span>
      <span className="rt-tx">
        <b>{p.nome}</b>
        <small>{[p.endereco, p.bairro].filter(Boolean).join(" · ") || "Sem endereço"}</small>
        <small className={cont ? "rt-aviso" : ""}>{detalhe}</small>
        <span className="crm-pills">
          {p.atrasada && !feita && <span className="crm-pill d" data-testid="campo-parada-atrasada">Atrasada {p.atraso_dias} {p.atraso_dias === 1 ? "dia" : "dias"}</span>}
          {andamento && <span className="crm-pill w">Em andamento</span>}
          {p.curta && <span className="crm-pill w" data-testid="campo-parada-curta">Visita curta</span>}
          {p.alertas_crm > 0 && !feita && <span className="crm-pill w" data-testid="campo-parada-alertas-crm">{p.alertas_crm} {p.alertas_crm === 1 ? "alerta do CRM" : "alertas do CRM"}</span>}
          {p.frequencia && <span className="crm-pill">{ROTULO_FREQ[p.frequencia]}</span>}
        </span>
      </span>
      <span className="rt-hora">{feita ? <span className={`rt-pill ${cont ? "w" : "ok"}`}>{cont ? "Contestada" : "Visitado"}</span> : null}</span>
      <div className="rt-acts">
        {!feita && !andamento && ehHoje && <button type="button" className={`btn ${atual ? "primary" : ""}`} onClick={acoes.onCheckin} data-testid="campo-parada-checkin"><MapTrifold className="ic" />Fazer check-in</button>}
        {andamento && <button type="button" className="btn" onClick={acoes.onExecucao} data-testid="campo-parada-execucao"><ClipboardText className="ic" />Execução no ponto de venda</button>}
        {andamento && <button type="button" className="btn primary" onClick={acoes.onCheckout} data-testid="campo-parada-checkout"><Check className="ic" />Fazer check-out</button>}
        {!feita && (
          <button type="button" className="btn" onClick={acoes.onVer} data-testid="campo-parada-360" aria-label={`Ver ${p.nome} antes da visita`}><UserFocus className="ic" />Ver cliente</button>
        )}
        {!feita && !andamento && p.lat != null && p.lng != null && (
          <a className="btn" href={linkNavegar({ lat: p.lat, lng: p.lng, nome: p.nome })} aria-label={`Navegar até ${p.nome}`}><NavigationArrow className="ic" />Navegar</a>
        )}
        {!feita && !andamento && p.telefone && <a className="btn" href={telefoneLink(p.telefone)} aria-label={`Ligar para ${p.nome}`}><Phone className="ic" />Ligar</a>}
      </div>
    </li>
  );
}

type PropsDia = {
  dia: DiaVisto;
  ehHoje: boolean;
  tiles: string;
  pmtiles?: string;
  atribuicao: string;
  eu: Posicao | null;
  onEu: () => void;
  acoes: (p: ParadaVista) => AcoesParada;
  onFora: () => void;
  onAdicionar: () => void;
  onOrdenar: (rotaId: string, clienteIds: string[]) => void;
  podeOrdenar: boolean;
};

/** O dia do vendedor: progresso, mapa na ordem da rota, as paradas (arraste pela alça; no teclado, as setas) e «Adicionar visita». */
function DiaLista({ dia, ehHoje, tiles, pmtiles, atribuicao, eu, onEu, acoes, onFora, onAdicionar, onOrdenar, podeOrdenar }: PropsDia) {
  const toque = useMedia("(pointer: coarse)"); // no toque não há teclado: a dica fala só da alça
  const prospects = dia.prospeccoes ?? [];
  const feita = (p: ParadaVista) => !!p.visita_id && !p.em_andamento;
  const feitas = dia.paradas.filter(feita).length + prospects.filter((p) => p.visitada).length;
  const total = dia.paradas.length + prospects.length;
  const atual = dia.paradas.find((p) => !feita(p));
  const atrasadas = dia.paradas.filter((p) => p.atrasada && !feita(p)).length;
  const pedidos = dia.paradas.reduce((s, p) => s + p.pedidos, 0);
  const valor = dia.paradas.reduce((s, p) => s + Number(p.valor || 0), 0);
  const pinos: PinoMapa[] = dia.paradas.filter((p) => p.lat != null && p.lng != null).map((p) => ({
    id: p.id, lat: p.lat!, lng: p.lng!, rotulo: String(p.ordem), titulo: p.nome,
    tom: feita(p) ? (p.visita_status === "contestada" ? "cont" : "feito") : p === atual ? "agora" : undefined,
  }));
  return (
    <>
      {total > 0 && feitas === total && (
        <div className="rt-alert ok" role="status" data-testid="campo-rota-concluida"><Check className="ic" /><div><b>Rota concluída.</b> {total} {total === 1 ? "visita" : "visitas"}{pedidos > 0 ? `, ${pedidos} ${pedidos === 1 ? "pedido" : "pedidos"} (${brl(valor)})` : ""}. Bom trabalho!</div></div>
      )}
      {atrasadas > 0 && (
        <div className="crm-aviso warn" role="status" data-testid="campo-atrasadas"><Warning className="ic" /><span><b>{atrasadas} {atrasadas === 1 ? "visita atrasada" : "visitas atrasadas"}</b> de dias anteriores {atrasadas === 1 ? "entrou" : "entraram"} neste dia. {atrasadas === 1 ? "Fica" : "Ficam"} em vermelho até serem feitas.</span></div>
      )}
      <div className="cp-card rt-prog" data-testid="campo-rota-progresso">
        <div className="rt-prog-l"><b>{dataLonga(dia.data)}{dia.nome ? ` · ${dia.nome}` : ""}</b><span className="num">{feitas} de {total}</span></div>
        <div className="rt-track" role="progressbar" aria-valuemin={0} aria-valuemax={total} aria-valuenow={feitas} aria-label="Visitas feitas"><i style={{ transform: `scaleX(${total ? feitas / total : 0})` }} /></div>
        <div className="rt-prog-l"><span>{pedidos} {pedidos === 1 ? "pedido" : "pedidos"}{valor > 0 ? ` · ${brl(valor)}` : ""}</span><span>{atual ? `Próxima: ${atual.nome}` : feitas === total && total ? "Tudo visitado" : ""}</span></div>
      </div>
      {pinos.length > 0 && <Mapa pinos={pinos} eu={eu} altura={210} tilesUrl={tiles} pmtilesUrl={pmtiles} atribuicao={atribuicao} rotulo={`Mapa da rota de ${ehHoje ? "hoje" : dataCurta(dia.data)}`} aoCentralizarEu={onEu} />}
      <div className="cp-lab rt-lab"><span>Paradas</span>{podeOrdenar && dia.paradas.length > 1 && <span className="crm-dica">{toque ? "arraste pela alça" : "arraste pela alça ou use as setas do teclado"}</span>}</div>
      <ListaOrdenavel
        itens={dia.paradas}
        id={(p) => p.cliente_id}
        nome={(p) => p.nome}
        travado={(p) => !!p.visita_id}
        classeLista="rt-stops"
        testid="campo-paradas"
        desabilitado={!podeOrdenar || !dia.rota_id}
        onMudou={(ids) => dia.rota_id && onOrdenar(dia.rota_id, ids)}
        linha={(p, ctx) => <Parada key={p.id} p={p} n={ctx.posicao} atual={p === atual} ehHoje={ehHoje} ctx={ctx} acoes={acoes(p)} />}
      />
      {prospects.length > 0 && <>
        <div className="cp-lab rt-lab"><span>Prospecções</span></div>
        <ul className="rt-stops">{prospects.map((p) => <li className="rt-stop" key={p.id}>
          <span className="rt-tx"><b>{p.nome}</b><small>{p.visitada ? "Visitada" : "Nunca visitada"}</small></span>
          <Link className="btn" to="/campo/prospeccao/$id" params={{ id: p.id }}>Abrir prospecção</Link>
        </li>)}</ul>
      </>}
      {dia.avulsas.length > 0 && (
        <>
          <div className="cp-lab rt-lab"><span>Fora da rota</span></div>
          <ul className="rt-stops">
            {dia.avulsas.map((v) => (
              <li className="rt-stop feito" key={v.id}>
                <span className="rt-nn" aria-hidden="true"><Check className="ic" weight="bold" /></span>
                <span className="rt-tx"><b>{v.cliente_nome}</b><small>{horaDe(v.checkin_em)} · {v.resultado === "pedido" ? "Pedido" : v.resultado === "em_andamento" ? "Visita em andamento" : "Sem pedido"} · na fila para enviar{v.motivo ? ` · ${rotuloMotivo[v.motivo] ?? v.motivo}` : ""}</small></span>
                <span className="rt-hora"><span className={`rt-pill ${v.status === "contestada" ? "w" : "ok"}`}>{v.status === "contestada" ? "Contestada" : "Visitado"}</span></span>
              </li>
            ))}
          </ul>
        </>
      )}
      <button type="button" className="btn rt-big" onClick={onAdicionar} data-testid="campo-adicionar-visita"><Plus className="ic plus" />Adicionar visita</button>
      {ehHoje && <button type="button" className="btn rt-big" onClick={onFora} data-testid="campo-visita-avulsa"><Plus className="ic plus" />Visita fora da rota</button>}
    </>
  );
}

function Semana({ dias, onHoje, aberto, onAbrir, onAdicionar, renderDia }: { dias: DiaVisto[]; onHoje: () => void; aberto: string | null; onAbrir: (d: string | null) => void; onAdicionar: (d: string) => void; renderDia: (d: DiaVisto) => ReactNode }) {
  return (
    <div className="rt-semana" data-testid="campo-rota-semana">
      {dias.map((d) => {
        const bairros = [...new Set(d.paradas.map((p) => p.bairro).filter(Boolean))].slice(0, 3).join(", ");
        const eHoje = d.data === hojeISO();
        const prospects = d.prospeccoes ?? [];
        const feitas = d.paradas.filter((p) => p.visita_id && !p.em_andamento).length;
        const atrasadas = d.paradas.filter((p) => p.atrasada && !p.visita_id).length;
        const passado = d.data < hojeISO();
        return (
          <section key={d.data} className="rt-dia" data-testid="campo-rota-dia" data-dia={d.data}>
            <h3><span>{dataCurta(d.data)}{eHoje ? " · hoje" : ""}</span><span>{d.paradas.length ? `${d.paradas.length} ${d.paradas.length === 1 ? "visita" : "visitas"}${feitas > 0 ? ` · ${feitas} ${feitas === 1 ? "feita" : "feitas"}` : ""}` : prospects.length ? `${prospects.length} em prospecção` : "sem rota"}</span></h3>
            {prospects.map((p) => <Link className="btn" key={p.id} to="/campo/prospeccao/$id" params={{ id: p.id }}>{p.nome}</Link>)}
            {d.paradas.length > 0 && (
              <button type="button" className="cp-card rt-dia-c" onClick={eHoje ? onHoje : () => onAbrir(aberto === d.data ? null : d.data)} aria-expanded={eHoje ? undefined : aberto === d.data} data-testid="campo-rota-dia-abrir">
                <span className="rt-dia-ic"><Route className="ic" /></span>
                <span><b>{d.nome || bairros || "Rota do dia"}{atrasadas > 0 ? ` · ${atrasadas} ${atrasadas === 1 ? "atrasada" : "atrasadas"}` : ""}</b><small>{d.paradas.slice(0, 3).map((p) => p.nome).join(", ")}{d.paradas.length > 3 ? ` e mais ${d.paradas.length - 3}` : ""}</small></span>
              </button>
            )}
            {!passado && !eHoje && aberto === d.data && renderDia(d)}
            {!passado && d.paradas.length === 0 && <button type="button" className="btn" onClick={() => onAdicionar(d.data)} data-testid="campo-semana-adicionar">Adicionar visita</button>}
          </section>
        );
      })}
    </div>
  );
}

/** Minha rota (Modo vendedor, LX-05 e CRM de campo): o roteiro na ordem do mapa, com visitas atrasadas, Cliente 360, check-in, check-out e a carteira. */
export function CampoRota() {
  const { data: me } = useMe();
  const can = useCan();
  const nav = useNavigate();
  const toast = useToast();
  const rede = useRede();
  const qc = useQueryClient();
  const carrinho = useCarrinho();
  const { confirm, node } = useConfirm();
  const e = me ? escopoDe(me) : undefined;
  const { rota, dias, hoje, isLoading, falha, error, refetch, isFetching } = useRotaCampo(e);
  const [aba, setAba] = useState<"hoje" | "semana" | "carteira">("hoje");
  const [alvo, setAlvo] = useState<AlvoCheckin | null>(null);
  const [saida, setSaida] = useState<AlvoCheckout | null>(null);
  const [ver, setVer] = useState<{ cliente_id: string; nome: string; parada: ParadaVista | null } | null>(null);
  const [novaOp, setNovaOp] = useState<{ id: string; nome: string } | null>(null);
  const [adicionar, setAdicionar] = useState<string | null>(null);
  const [aberto, setAberto] = useState<string | null>(null);
  const [escolhendo, setEscolhendo] = useState(false);
  const [eu, setEu] = useState<Posicao | null>(null);

  // com sinal, gera as visitas da semana pela frequência dos clientes e traz as atrasadas para hoje (idempotente)
  const gerou = useRef(false);
  useEffect(() => {
    // Durante a primeira leitura, refetch reaproveita a requisição anterior à geração e perde as visitas roladas.
    if (isLoading) return;
    if (gerou.current || !e || !rede.online || !can("rotas.visitar")) return;
    gerou.current = true;
    void api.call(api.client.POST("/crm-campo/roteiro/gerar", { body: {} })).then((d) => {
      if (d.incluidas > 0 || d.roladas > 0) void refetch();
    }).catch(() => undefined); // melhor-esforço: sem a geração, a rota baixada continua valendo
  }, [e, rede.online, can, refetch, isLoading]);

  const ordenar = useMutation({
    mutationFn: (v: { rota: string; ids: string[] }) => api.call(api.client.PUT("/crm-campo/roteiro/{rota_id}/ordem", { params: { path: { rota_id: v.rota } }, body: { cliente_ids: v.ids } })),
    onSuccess: () => { void qc.invalidateQueries({ queryKey: ["campo", "rota"] }); },
    onError: (x) => { toast(msgErroSimples(x, "Não foi possível mudar a ordem."), "erro"); void qc.invalidateQueries({ queryKey: ["campo", "rota"] }); },
  });

  if (me && !can("rotas.visitar")) {
    return <div className="cp-pg"><Empty icon={<Route className="ic lg" />} title="Sem acesso às rotas de visita" text="Peça ao administrador para liberar «Fazer a própria rota de visitas» no seu grupo de acesso." /></div>;
  }

  const pedidoPara = async (a: { cliente_id: string; nome: string }, destino: "/campo/pedido" | "/campo/sugestao" = "/campo/pedido") => {
    const c = carrinho.cliente;
    if (carrinho.itens > 0 && c && c.id !== a.cliente_id && !(await confirm("Trocar o cliente do pedido em andamento?", `Há um pedido de ${c.nome} aberto, com ${carrinho.itens} ${carrinho.itens === 1 ? "item" : "itens"}. Ele passa a ser de ${a.nome}.`, "Trocar o cliente"))) {
      void nav({ to: "/campo/pedido" });
      return;
    }
    carrinho.definirCliente({ id: a.cliente_id, nome: a.nome });
    void nav({ to: destino });
  };
  const centralizar = async () => {
    const p = await lerPosicao(10_000);
    if (typeof p === "object") setEu(p);
    else toast("Não foi possível ler o GPS agora.", "erro");
  };
  const deParada = (p: ParadaVista, d: DiaVisto): AlvoCheckin => ({ cliente_id: p.cliente_id, nome: p.nome, rota_id: d.rota_id, parada: p });
  const acoesDe = (d: DiaVisto) => (p: ParadaVista): AcoesParada => ({
    onCheckin: () => setAlvo(deParada(p, d)),
    onVer: () => setVer({ cliente_id: p.cliente_id, nome: p.nome, parada: p }),
    onExecucao: () => void nav({ to: "/campo/execucao/$clienteId", params: { clienteId: p.cliente_id }, search: { visita: p.visita_id ?? undefined, nome: p.nome } as never }),
    onCheckout: () => p.visita_id && setSaida({ visita_id: p.visita_id, cliente_id: p.cliente_id, nome: p.nome, checkin_em: p.checkin_em, frequencia: p.frequencia }),
  });
  const renderDia = (d: DiaVisto) => (
    <DiaLista dia={d} ehHoje={d.data === hojeISO()} tiles={rota!.config.tiles_url} pmtiles={rota!.config.pmtiles_url} atribuicao={rota!.config.atribuicao} eu={eu} onEu={() => void centralizar()} acoes={acoesDe(d)}
      onFora={() => setEscolhendo(true)} onAdicionar={() => setAdicionar(d.data)} onOrdenar={(r, ids) => ordenar.mutate({ rota: r, ids })} podeOrdenar={rede.online} />
  );

  return (
    <div className="cp-pg rt-pg" data-testid="campo-rota">
      <div className="rt-topo">
        <div className="seg rt-seg" role="group" aria-label="Período">
          <button type="button" aria-pressed={aba === "hoje"} onClick={() => setAba("hoje")} data-testid="campo-rota-aba-hoje">Hoje</button>
          <button type="button" aria-pressed={aba === "semana"} onClick={() => setAba("semana")} data-testid="campo-rota-aba-semana">Semana</button>
          <button type="button" aria-pressed={aba === "carteira"} onClick={() => setAba("carteira")} data-testid="campo-rota-aba-carteira">Carteira</button>
        </div>
        <button type="button" className={`cp-ib rt-atualizar ${isFetching ? "gira" : ""}`} aria-label="Atualizar a rota" onClick={() => void refetch()} data-testid="campo-rota-atualizar">
          {rede.online ? <ArrowsClockwise className="ic" /> : <WifiSlash className="ic" />}
        </button>
      </div>
      {rota && !rede.online && (
        <p className="cp-nota rt-off" data-testid="campo-rota-offline"><WifiSlash className="ic" /> Sem sinal. Rota baixada às {horaDe(rota.baixado_em)}. A lista e o check-in funcionam; o que você fizer sobe sozinho quando o sinal voltar.</p>
      )}
      {isLoading && <div className="cp-centro"><Spinner /></div>}
      {falha === "erro" && <ErroCarregar q={{ error, refetch }} oque="a rota" />}
      {falha === "sem-sinal" && (
        <Empty icon={<WifiSlash className="ic lg" />} title="Rota ainda não baixada" text="Abra a rota uma vez com sinal: ela fica guardada neste aparelho para o resto do dia." action={<button type="button" className="btn" onClick={() => void refetch()}>Tentar de novo</button>} />
      )}
      {rota && aba === "semana" && <Semana dias={dias} onHoje={() => setAba("hoje")} aberto={aberto} onAbrir={setAberto} onAdicionar={setAdicionar} renderDia={renderDia} />}
      {rota && aba === "carteira" && <Suspense fallback={<div className="cp-centro"><Spinner /></div>}><CarteiraCartao onAbrir={(id, nome) => setVer({ cliente_id: id, nome, parada: null })} /></Suspense>}
      {rota && aba === "hoje" && (!hoje || !hoje.rota_id) && (
        <>
          <Empty icon={<Route className="ic lg" />} title="Nenhuma rota para hoje" text="Ainda não há visitas marcadas para hoje. Você pode incluir um cliente da carteira ou visitar um cliente e fazer o check-in avulso." />
          <button type="button" className="btn rt-big" onClick={() => setAdicionar(hojeISO())} data-testid="campo-adicionar-visita"><Plus className="ic plus" />Adicionar visita</button>
          <button type="button" className="btn rt-big" onClick={() => setEscolhendo(true)} data-testid="campo-visita-avulsa"><Plus className="ic plus" />Visita fora da rota</button>
          {hoje && hoje.avulsas.length > 0 && <p className="cp-nota">{hoje.avulsas.length} {hoje.avulsas.length === 1 ? "visita registrada" : "visitas registradas"} hoje, na fila para enviar.</p>}
        </>
      )}
      {rota && aba === "hoje" && hoje && hoje.rota_id && renderDia(hoje)}
      <CheckinSheet alvo={alvo} config={rota?.config} escopo={e} onFechar={() => setAlvo(null)} onPedido={(a) => void pedidoPara(a)} />
      <CheckoutSheet alvo={saida} escopo={e} onFechar={() => setSaida(null)} onPedido={(a) => { setSaida(null); void pedidoPara(a); }} />
      <Cliente360Sheet
        clienteId={ver?.cliente_id ?? null}
        nome={ver?.nome}
        baixados={rota?.clientes_360}
        onFechar={() => setVer(null)}
        onExecucao={ver ? () => { const a = ver; setVer(null); void nav({ to: "/campo/execucao/$clienteId", params: { clienteId: a.cliente_id }, search: { visita: a.parada?.visita_id ?? undefined, nome: a.nome } as never }); } : undefined}
        onOportunidade={ver ? () => { setNovaOp({ id: ver.cliente_id, nome: ver.nome }); setVer(null); } : undefined}
        onSugestao={ver ? () => { const a = ver; setVer(null); void pedidoPara({ cliente_id: a.cliente_id, nome: a.nome }, "/campo/sugestao"); } : undefined}
        onCheckin={ver?.parada && !ver.parada.visita_id && hojeISO() === dias.find((d) => d.paradas.some((p) => p.id === ver.parada!.id))?.data ? () => {
          const d = dias.find((x) => x.paradas.some((p) => p.id === ver.parada!.id))!;
          setAlvo(deParada(ver.parada!, d));
          setVer(null);
        } : undefined}
      />
      <OportunidadeFormSheet aberto={!!novaOp} cliente={novaOp} onFechar={() => setNovaOp(null)} />
      <AdicionarVisitaSheet data={adicionar} onFechar={() => setAdicionar(null)} onAvulsa={() => { setAdicionar(null); setEscolhendo(true); }} />
      <EscolherCliente
        aberto={escolhendo}
        onFechar={() => setEscolhendo(false)}
        onEscolher={(c) => {
          setEscolhendo(false);
          if (c.provisorio) return toast("Este cliente ainda não subiu para o sistema. Espere o cadastro subir para visitá-lo.", "erro");
          setAlvo({ cliente_id: c.id, nome: c.nome, rota_id: null, parada: null });
        }}
      />
      {node}
    </div>
  );
}
