// CEL-07: visão de celular de «Minha rota» (`/campo/rota`), usando os moldes de `ui/celular/` e os mesmos hooks/filas offline.
// Inclui reordenação por arrasto (alça) + alternativa sem arrasto (botões «Subir» / «Descer» de 44 px) e link direto de mapa.
// Carrega em chunk separado: computador e tablet não baixam este arquivo.
import { ArrowDown, ArrowUp, ArrowsClockwise, Check, ClipboardText, MapTrifold, NavigationArrow, Path as Route, Phone, Plus, UserFocus, Warning, WifiSlash } from "@phosphor-icons/react";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy, Suspense, useState, type ReactNode } from "react";
import { fmtData, hojeISO } from "../../lib/datas";
import { brl, contagem, plural } from "../../lib/format";
import { useMedia } from "../../lib/midia";
import { escopoDe } from "../../lib/offline/armazem";
import { useRede } from "../../lib/offline/rede";
import { useCan, useMe } from "../../lib/session";
import { ErroCarregar } from "../../ui/ErroCarregar";
import { Mapa, type PinoMapa } from "../../ui/Mapa";
import { Button, Empty, useToast } from "../../ui/ui";
import { EsqueletoLista } from "../../ui/celular/Estados";
import { Secao } from "../../ui/celular/Secao";
import { AdicionarVisitaSheet } from "./AdicionarVisita";
import { alvoDaParada, useCheckinDaRota } from "./checkin-fluxo";
import { CheckoutSheet, type AlvoCheckout, type ResumoVisita } from "./Checkout";
import { EscolherCliente } from "./EscolherCliente";
import { ListaOrdenavel } from "./ListaOrdenavel";
import { dataCurtaRota, dataLongaRota, horaRota, ROTULO_FREQ, useOrdenarRoteiro, usePosicaoEu } from "./rota-hooks";
import { linkNavegar, rotuloMotivo, telefoneLink, useGerarRoteiro, useRotaCampo, type DiaVisto, type ParadaVista, type Posicao } from "./rota-local";
import { VisitaConcluidaSheet } from "./VisitaConcluida";
import "./crm-campo.css";
import "./rota.css";
import "./rota-celular.css";

const CarteiraCartao = lazy(() => import("./Carteira").then((m) => ({ default: m.CarteiraCartao })));

type CtxLinha = {
  alca: ReactNode;
  posicao: number;
  liRef: (el: HTMLLIElement | null) => void;
  arrastando: boolean;
  alvo: boolean;
  podeSubir: boolean;
  podeDescer: boolean;
  moverCima: () => void;
  moverBaixo: () => void;
};
type AcoesParada = { onCheckin: () => void; onVer: () => void; onCheckout: () => void; onExecucao: () => void };

function ParadaCelular({ p, n, atual, ehHoje, mostrarMover, ctx, acoes }: { p: ParadaVista; n: number; atual: boolean; ehHoje: boolean; mostrarMover: boolean; ctx: CtxLinha; acoes: AcoesParada }) {
  const andamento = !!p.visita_id && !!p.em_andamento;
  const feita = !!p.visita_id && !andamento;
  const cont = p.visita_status === "contestada";
  const detalhe = andamento
    ? `Visita em andamento${p.checkin_em ? ` desde ${horaRota(p.checkin_em)}` : ""}${p.naFila ? " · check-in na fila" : ""}`
    : feita
      ? `${p.resultado === "pedido" ? "Pedido" : "Sem pedido"}${p.duracao_min != null ? ` · ${p.duracao_min} min` : ""}${p.naFila || p.checkoutNaFila ? " · na fila para enviar" : ""}${cont ? " · contestada" : ""}`
      : p.ultima_compra
        ? `Última compra em ${fmtData(`${p.ultima_compra}T12:00:00`)}`
        : "Ainda sem compra";

  return (
    <li
      ref={ctx.liRef}
      className={`cel-rot-stop ${feita ? "feito" : ""} ${atual ? "agora" : ""} ${p.atrasada && !feita ? "atrasada" : ""} ${ctx.arrastando ? "arrastando" : ""} ${ctx.alvo ? "alvo" : ""}`}
      data-testid="campo-parada"
      data-feita={feita ? "1" : "0"}
      data-atual={atual ? "1" : "0"}
      data-atrasada={p.atrasada && !feita ? "1" : "0"}
    >
      <div className="cel-rot-stop-cab">
        <div className="cel-rot-ordem-ctrl">
          {ctx.alca}
          <span className="rt-nn" aria-hidden="true">{feita ? (cont ? <Warning className="ic" /> : <Check className="ic" weight="bold" />) : n}</span>
        </div>
        <div className="cel-rot-stop-tx">
          <b>{p.nome}</b>
          <small>{[p.endereco, p.bairro].filter(Boolean).join(" · ") || "Sem endereço"}</small>
          <small className={cont ? "rt-aviso" : ""}>{detalhe}</small>
          <span className="crm-pills">
            {feita && <span className={`rt-pill ${cont ? "w" : "ok"}`}>{cont ? "Contestada" : "Visitado"}</span>}
            {p.atrasada && !feita && <span className="crm-pill d" data-testid="campo-parada-atrasada">Atrasada {contagem(p.atraso_dias, "dia", "dias")}</span>}
            {andamento && <span className="crm-pill w">Em andamento</span>}
            {p.curta && <span className="crm-pill w" data-testid="campo-parada-curta">Visita curta</span>}
            {p.alertas_crm > 0 && !feita && <span className="crm-pill w" data-testid="campo-parada-alertas-crm">{contagem(p.alertas_crm, "alerta do CRM", "alertas do CRM")}</span>}
            {p.frequencia && <span className="crm-pill">{ROTULO_FREQ[p.frequencia]}</span>}
          </span>
        </div>
      </div>
      <div className="cel-rot-stop-acts rt-acts">
        {!feita && !andamento && ehHoje && (
          <button type="button" className={`btn ${atual ? "primary" : ""}`} onClick={acoes.onCheckin} data-testid="campo-parada-checkin">
            <MapTrifold className="ic" aria-hidden="true" />Fazer check-in
          </button>
        )}
        {andamento && (
          <button type="button" className="btn primary" onClick={acoes.onCheckout} data-testid="campo-parada-checkout">
            <Check className="ic" aria-hidden="true" />Fazer check-out
          </button>
        )}
        {andamento && (
          <button type="button" className="btn" onClick={acoes.onExecucao} data-testid="campo-parada-execucao">
            <ClipboardText className="ic" aria-hidden="true" />Execução no ponto de venda
          </button>
        )}
        {!feita && (
          <button type="button" className="btn" onClick={acoes.onVer} data-testid="campo-parada-360" aria-label={`Ver ${p.nome} antes da visita`}>
            <UserFocus className="ic" aria-hidden="true" />Ver cliente
          </button>
        )}
        {!feita && !andamento && p.lat != null && p.lng != null && (
          <a className="btn" href={linkNavegar({ lat: p.lat, lng: p.lng, nome: p.nome })} aria-label={`Navegar até ${p.nome}`}>
            <NavigationArrow className="ic" aria-hidden="true" />Navegar
          </a>
        )}
        {!feita && !andamento && p.telefone && (
          <a className="btn" href={telefoneLink(p.telefone)} aria-label={`Ligar para ${p.nome}`}>
            <Phone className="ic" aria-hidden="true" />Ligar
          </a>
        )}
        {mostrarMover && !feita && !andamento && (
          <div className="cel-rot-mover-par" role="group" aria-label={`Reordenar ${p.nome}`}>
            <button type="button" className="cel-rot-mover" aria-label={`Subir ${p.nome}`} disabled={!ctx.podeSubir} onClick={ctx.moverCima} data-testid="campo-parada-subir">
              <ArrowUp className="ic" aria-hidden="true" />
            </button>
            <button type="button" className="cel-rot-mover" aria-label={`Descer ${p.nome}`} disabled={!ctx.podeDescer} onClick={ctx.moverBaixo} data-testid="campo-parada-descer">
              <ArrowDown className="ic" aria-hidden="true" />
            </button>
          </div>
        )}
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

function DiaListaCelular({ dia, ehHoje, tiles, pmtiles, atribuicao, eu, onEu, acoes, onFora, onAdicionar, onOrdenar, podeOrdenar }: PropsDia) {
  const toque = useMedia("(pointer: coarse)");
  const [mostrarMapa, setMostrarMapa] = useState(true);
  const prospects = dia.prospeccoes ?? [];
  const feita = (p: ParadaVista) => !!p.visita_id && !p.em_andamento;
  const feitas = dia.paradas.filter(feita).length + prospects.filter((p) => p.visitada).length;
  const total = dia.paradas.length + prospects.length;
  const atual = dia.paradas.find((p) => !feita(p));
  const atrasadas = dia.paradas.filter((p) => p.atrasada && !feita(p)).length;
  const pedidos = dia.paradas.reduce((s, p) => s + p.pedidos, 0);
  const valor = dia.paradas.reduce((s, p) => s + Number(p.valor || 0), 0);
  const pinos: PinoMapa[] = dia.paradas.filter((p) => p.lat != null && p.lng != null).map((p) => ({
    id: p.id,
    lat: p.lat!,
    lng: p.lng!,
    rotulo: String(p.ordem),
    titulo: p.nome,
    tom: feita(p) ? (p.visita_status === "contestada" ? "cont" : "feito") : p === atual ? "agora" : undefined,
  }));
  const moverVisivel = podeOrdenar && !!dia.rota_id && dia.paradas.length > 1;

  return (
    <>
      {total > 0 && feitas === total && (
        <div className="rt-alert ok" role="status" data-testid="campo-rota-concluida">
          <Check className="ic" aria-hidden="true" />
          <div><b>Rota concluída.</b> {contagem(total, "visita", "visitas")}{pedidos > 0 ? `, ${contagem(pedidos, "pedido", "pedidos")} (${brl(valor)})` : ""}.</div>
        </div>
      )}
      {atrasadas > 0 && (
        <div className="crm-aviso warn" role="status" data-testid="campo-atrasadas">
          <Warning className="ic" aria-hidden="true" />
          <span><b>{contagem(atrasadas, "visita atrasada", "visitas atrasadas")}</b> de dias anteriores {plural(atrasadas, "entrou", "entraram")} neste dia. {plural(atrasadas, "Permanece", "Permanecem")} em vermelho até a conclusão.</span>
        </div>
      )}
      <div className="cel-cartao cel-rot-prog" data-testid="campo-rota-progresso">
        <div className="cel-rot-prog-l">
          <b>{dataLongaRota(dia.data)}{dia.nome ? ` · ${dia.nome}` : ""}</b>
          <span className="num">{feitas} de {total}</span>
        </div>
        <div className="rt-track" role="progressbar" aria-valuemin={0} aria-valuemax={total} aria-valuenow={feitas} aria-label="Visitas realizadas">
          <i style={{ transform: `scaleX(${total ? feitas / total : 0})` }} />
        </div>
        <div className="cel-rot-prog-l">
          <span>{contagem(pedidos, "pedido", "pedidos")}{valor > 0 ? ` · ${brl(valor)}` : ""}</span>
          <span>{atual ? `Próxima: ${atual.nome}` : feitas === total && total ? "Todas as visitas concluídas" : ""}</span>
        </div>
      </div>

      {pinos.length > 0 && (
        <Secao titulo="Mapa da rota" acao={{ rotulo: mostrarMapa ? "Ocultar" : "Mostrar", aoTocar: () => setMostrarMapa((v) => !v) }}>
          {mostrarMapa && (
            <Mapa
              pinos={pinos}
              eu={eu}
              altura={210}
              tilesUrl={tiles}
              pmtilesUrl={pmtiles}
              atribuicao={atribuicao}
              rotulo={`Mapa da rota de ${ehHoje ? "hoje" : dataCurtaRota(dia.data)}`}
              aoCentralizarEu={onEu}
            />
          )}
        </Secao>
      )}

      <div className="cp-lab rt-lab">
        <span>Paradas</span>
        {moverVisivel && (
          <span className="crm-dica">{toque ? "arraste pela alça ou toque para subir e descer" : "arraste pela alça ou use subir, descer ou teclado"}</span>
        )}
      </div>
      <ListaOrdenavel
        itens={dia.paradas}
        id={(p) => p.cliente_id}
        nome={(p) => p.nome}
        travado={(p) => !!p.visita_id}
        classeLista="cel-rot-lista"
        testid="campo-paradas"
        desabilitado={!podeOrdenar || !dia.rota_id}
        onMudou={(ids) => dia.rota_id && onOrdenar(dia.rota_id, ids)}
        linha={(p, ctx) => <ParadaCelular key={p.id} p={p} n={ctx.posicao} atual={p === atual} ehHoje={ehHoje} mostrarMover={moverVisivel} ctx={ctx} acoes={acoes(p)} />}
      />

      {prospects.length > 0 && (
        <Secao titulo="Prospecções">
          <ul className="cel-cartao">
            {prospects.map((p) => (
              <li className="cel-linha" key={p.id}>
                <Link className="cel-linha-alvo" to="/campo/prospeccao/$id" params={{ id: p.id }}>
                  <span className="cel-linha-texto">
                    <span className="cel-linha-titulo">{p.nome}</span>
                    <span className="cel-linha-sec">{p.visitada ? "Visitada" : "Nunca visitada"}</span>
                  </span>
                </Link>
              </li>
            ))}
          </ul>
        </Secao>
      )}

      {dia.avulsas.length > 0 && (
        <Secao titulo="Fora da rota">
          <ul className="cel-cartao">
            {dia.avulsas.map((v) => (
              <li className="cel-linha" key={v.id}>
                <div className="cel-linha-alvo">
                  <span className="rt-nn" aria-hidden="true"><Check className="ic" weight="bold" /></span>
                  <span className="cel-linha-texto">
                    <span className="cel-linha-titulo">{v.cliente_nome}</span>
                    <span className="cel-linha-sec">
                      {horaRota(v.checkin_em)} · {v.resultado === "pedido" ? "Pedido" : v.resultado === "em_andamento" ? "Visita em andamento" : "Sem pedido"} · na fila para enviar{v.motivo ? ` · ${rotuloMotivo[v.motivo] ?? v.motivo}` : ""}
                    </span>
                  </span>
                  <span className="cel-linha-fim">
                    <span className="cel-situacao" data-tom={v.status === "contestada" ? "aviso" : "sucesso"}>
                      {v.status === "contestada" ? "Contestada" : "Visitado"}
                    </span>
                  </span>
                </div>
              </li>
            ))}
          </ul>
        </Secao>
      )}

      <Button type="button" className="cel-bt largo" onClick={onAdicionar} data-testid="campo-adicionar-visita">
        <Plus className="ic plus" aria-hidden="true" />Adicionar visita
      </Button>
      {ehHoje && (
        <Button type="button" className="cel-bt largo" onClick={onFora} data-testid="campo-visita-avulsa">
          <Plus className="ic plus" aria-hidden="true" />Visita fora da rota
        </Button>
      )}
    </>
  );
}

function SemanaCelular({ dias, onHoje, aberto, onAbrir, onAdicionar, renderDia }: { dias: DiaVisto[]; onHoje: () => void; aberto: string | null; onAbrir: (d: string | null) => void; onAdicionar: (d: string) => void; renderDia: (d: DiaVisto) => ReactNode }) {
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
            <h3>
              <span>{dataCurtaRota(d.data)}{eHoje ? " · hoje" : ""}</span>
              <span>
                {d.paradas.length
                  ? `${contagem(d.paradas.length, "visita", "visitas")}${feitas > 0 ? ` · ${contagem(feitas, "concluída", "concluídas")}` : ""}`
                  : prospects.length
                    ? `${prospects.length} em prospecção`
                    : "sem rota"}
              </span>
            </h3>
            {prospects.map((p) => <Link className="btn cel-bt" key={p.id} to="/campo/prospeccao/$id" params={{ id: p.id }}>{p.nome}</Link>)}
            {d.paradas.length > 0 && (
              <button type="button" className="cel-cartao rt-dia-c" onClick={eHoje ? onHoje : () => onAbrir(aberto === d.data ? null : d.data)} aria-expanded={eHoje ? undefined : aberto === d.data} data-testid="campo-rota-dia-abrir">
                <span className="rt-dia-ic"><Route className="ic" aria-hidden="true" /></span>
                <span>
                  <b>{d.nome || bairros || "Rota do dia"}{atrasadas > 0 ? ` · ${contagem(atrasadas, "atrasada", "atrasadas")}` : ""}</b>
                  <small>{d.paradas.slice(0, 3).map((p) => p.nome).join(", ")}{d.paradas.length > 3 ? ` e mais ${d.paradas.length - 3}` : ""}</small>
                </span>
              </button>
            )}
            {!passado && !eHoje && aberto === d.data && renderDia(d)}
            {!passado && d.paradas.length === 0 && (
              <Button type="button" className="cel-bt largo" onClick={() => onAdicionar(d.data)} data-testid="campo-semana-adicionar">Adicionar visita</Button>
            )}
          </section>
        );
      })}
    </div>
  );
}

export default function RotaCelular() {
  const { data: me } = useMe();
  const can = useCan();
  const nav = useNavigate();
  const toast = useToast();
  const rede = useRede();
  const e = me ? escopoDe(me) : undefined;
  const { rota, dias, hoje, isLoading, falha, error, refetch, isFetching } = useRotaCampo(e);
  const [aba, setAba] = useState<"hoje" | "semana" | "carteira">("hoje");
  const { abrirCheckin: setAlvo, abrirFicha: setVer, pedidoPara, folhas } = useCheckinDaRota(e, rota, dias);
  const [concluida, setConcluida] = useState<ResumoVisita | null>(null);
  const [saida, setSaida] = useState<AlvoCheckout | null>(null);
  const [adicionar, setAdicionar] = useState<string | null>(null);
  const [aberto, setAberto] = useState<string | null>(null);
  const [escolhendo, setEscolhendo] = useState(false);
  const { eu, centralizar } = usePosicaoEu();
  const ordenar = useOrdenarRoteiro();

  useGerarRoteiro(e, { isLoading, refetch });

  if (me && !can("rotas.visitar")) {
    return (
      <div className="cel cel-rot">
        <Empty icon={<Route className="ic lg" />} title="Sem acesso às rotas de visita" text="Solicite ao administrador a liberação de «Fazer a própria rota de visitas» no seu grupo de acesso." />
      </div>
    );
  }

  const acoesDe = (d: DiaVisto) => (p: ParadaVista): AcoesParada => ({
    onCheckin: () => setAlvo(alvoDaParada(p, d)),
    onVer: () => setVer({ cliente_id: p.cliente_id, nome: p.nome, parada: p }),
    onExecucao: () => void nav({ to: "/campo/execucao/$clienteId", params: { clienteId: p.cliente_id }, search: { visita: p.visita_id ?? undefined, nome: p.nome } as never }),
    onCheckout: () => p.visita_id && setSaida({ visita_id: p.visita_id, cliente_id: p.cliente_id, nome: p.nome, checkin_em: p.checkin_em, frequencia: p.frequencia }),
  });

  const renderDia = (d: DiaVisto) => (
    <DiaListaCelular
      dia={d}
      ehHoje={d.data === hojeISO()}
      tiles={rota!.config.tiles_url}
      pmtiles={rota!.config.pmtiles_url}
      atribuicao={rota!.config.atribuicao}
      eu={eu}
      onEu={() => void centralizar()}
      acoes={acoesDe(d)}
      onFora={() => setEscolhendo(true)}
      onAdicionar={() => setAdicionar(d.data)}
      onOrdenar={(r, ids) => ordenar.mutate({ rota: r, ids })}
      podeOrdenar={rede.online}
    />
  );

  return (
    <div className="cel cel-rot" data-testid="campo-rota">
      <div className="cel-rot-topo">
        <div className="seg rt-seg" role="group" aria-label="Período">
          <button type="button" aria-pressed={aba === "hoje"} onClick={() => setAba("hoje")} data-testid="campo-rota-aba-hoje">Hoje</button>
          <button type="button" aria-pressed={aba === "semana"} onClick={() => setAba("semana")} data-testid="campo-rota-aba-semana">Semana</button>
          <button type="button" aria-pressed={aba === "carteira"} onClick={() => setAba("carteira")} data-testid="campo-rota-aba-carteira">Carteira</button>
        </div>
        <button type="button" className={`cel-topo-bt rt-atualizar ${isFetching ? "gira" : ""}`} aria-label="Atualizar a rota" onClick={() => void refetch()} data-testid="campo-rota-atualizar">
          {rede.online ? <ArrowsClockwise className="ic" aria-hidden="true" /> : <WifiSlash className="ic" aria-hidden="true" />}
        </button>
      </div>
      {rota && !rede.online && (
        <p className="cp-nota rt-off" data-testid="campo-rota-offline">
          <WifiSlash className="ic" aria-hidden="true" /> Sem conexão. Rota baixada às {horaRota(rota.baixado_em)}. A lista e o check-in permanecem disponíveis; os registros são enviados após a reconexão.
        </p>
      )}
      {isLoading && <EsqueletoLista />}
      {falha === "erro" && <ErroCarregar q={{ error, refetch }} oque="a rota" />}
      {falha === "sem-sinal" && (
        <Empty icon={<WifiSlash className="ic lg" />} title="Rota ainda não baixada" text="Abra a rota uma vez com conexão: ela fica salva neste aparelho durante o dia." action={<Button type="button" className="cel-bt" onClick={() => void refetch()}>Tentar novamente</Button>} />
      )}
      {rota && aba === "semana" && <SemanaCelular dias={dias} onHoje={() => setAba("hoje")} aberto={aberto} onAbrir={setAberto} onAdicionar={setAdicionar} renderDia={renderDia} />}
      {rota && aba === "carteira" && <Suspense fallback={<EsqueletoLista />}><CarteiraCartao onAbrir={(id, nome) => setVer({ cliente_id: id, nome, parada: null })} /></Suspense>}
      {rota && aba === "hoje" && (!hoje || !hoje.rota_id) && (
        <>
          <Empty icon={<Route className="ic lg" />} title="Nenhuma rota para hoje" text="Ainda não há visitas marcadas para hoje. Você pode incluir um cliente da carteira ou visitar um cliente e fazer o check-in avulso." />
          <Button type="button" className="cel-bt largo" onClick={() => setAdicionar(hojeISO())} data-testid="campo-adicionar-visita"><Plus className="ic plus" aria-hidden="true" />Adicionar visita</Button>
          <Button type="button" className="cel-bt largo" onClick={() => setEscolhendo(true)} data-testid="campo-visita-avulsa"><Plus className="ic plus" aria-hidden="true" />Visita fora da rota</Button>
          {hoje && hoje.avulsas.length > 0 && <p className="cp-nota">{contagem(hoje.avulsas.length, "visita registrada", "visitas registradas")} hoje, na fila para enviar.</p>}
        </>
      )}
      {rota && aba === "hoje" && hoje && hoje.rota_id && renderDia(hoje)}
      {folhas}
      <CheckoutSheet alvo={saida} escopo={e} onFechar={() => setSaida(null)} onPedido={(a) => { setSaida(null); void pedidoPara(a); }} onConcluida={setConcluida} />
      <VisitaConcluidaSheet resumo={concluida} dia={hoje} onFechar={() => setConcluida(null)} />
      <AdicionarVisitaSheet data={adicionar} onFechar={() => setAdicionar(null)} onAvulsa={() => { setAdicionar(null); setEscolhendo(true); }} />
      <EscolherCliente
        aberto={escolhendo}
        onFechar={() => setEscolhendo(false)}
        onEscolher={(c) => {
          setEscolhendo(false);
          if (c.provisorio) return toast("Este cliente ainda não foi enviado ao sistema. Aguarde o envio do cadastro para visitá-lo.", "erro");
          setAlvo({ cliente_id: c.id, nome: c.nome, rota_id: null, parada: null });
        }}
      />
    </div>
  );
}
