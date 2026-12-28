import { rotuloMotivo } from "../../lib/entregas-rotulos";
import { msgFixa } from "../../lib/erro";
import { ArrowDown, ArrowUp, Check, Gear, MapPin, MapPinLine, Plus, Path as RouteIcon, Sparkle, X } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { lazy, Suspense, useMemo, useState } from "react";
import { brl, digits, plural } from "../../lib/format";
import { useUrlLocal } from "../../lib/imagem";
import { api, useCan } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { Mapa, type PinoMapa } from "../../ui/Mapa";
import { Button, Empty, Field, Input, Modal, Select, ListaTruncada, Spinner, Tabs, useToast } from "../../ui/ui";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroCarregar, ErroOpcoes, estadoDaLista } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { useFuncionariosOpcoes } from "../../lib/listas-apoio";
import { hoje as hojeISO, VendasTabs } from "./comum";
import { detalheDaVisita, diaCurtoRota as diaCurto, horaVisita as hora, quandoVisita as quando, totaisRotasDia, useAjustesRotas, useAncoraCliente, useClientesParaRotaQuery, useListaRotasVisita, useMontarRota, useRotaDetalheQuery, useRotasConfig as useConfig, useRotasDiaQuery, useRotasSemanaQuery, useVisitasContestadas, useVisitasContestadasQuery, type ConfigRotas as Config, type RotaVisitaDet as Rota, type VisitaReg as Visita } from "./rotas-visita-dados";
import "./rotas-visita.css";
import { distanciaCurta } from "../../lib/numeros";
import { ComMicrofone } from "../../ui/Microfone";
import { SelectBusca } from "../../ui/SelectBusca";

const RotasVisitaCelular = lazy(() => import("./RotasVisitaCelular"));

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

// ---------- Ponto do cliente (âncora) ----------

function AncoraModal({ cliente, visita, cfg, onFechar }: { cliente: { id: string; nome: string; lat?: number | null; lng?: number | null; raio_m?: number | null } | null; visita?: Visita; cfg: Config; onFechar: () => void }) {
  const { ponto, setPonto, raio, setRaio, salvar } = useAncoraCliente(cliente, visita, onFechar);
  if (!cliente) return null;
  const pinos: PinoMapa[] = [];
  if (ponto) pinos.push({ id: "p", lat: ponto.lat, lng: ponto.lng, rotulo: "●", titulo: "Ponto do cliente", tom: "agora" });
  if (visita?.lat != null && visita.lng != null) pinos.push({ id: "v", lat: visita.lat, lng: visita.lng, rotulo: "V", titulo: "Local do check-in do vendedor", tom: "cont" });
  return (
    <Modal open onClose={onFechar} title={`Ponto de ${cliente.nome}`} wide footer={<><button type="button" className="btn" onClick={onFechar}>Cancelar</button><Button className="primary" carregando={salvar.isPending} disabled={!ponto || (!!raio && (Number(raio) < 20 || Number(raio) > 5000))} onClick={() => salvar.mutate()} data-testid="ancora-salvar">Salvar ponto</Button></>}>
      <div className="rv-anc" data-testid="ancora-modal">
        <p className="muted">Toque no mapa na entrada do cliente. O check-in é válido dentro do raio deste ponto.</p>
        <Mapa pinos={pinos} trajeto={false} altura={300} raio={ponto ? { ...ponto, m: Number(raio) || cfg.raio_padrao_m } : null} tilesUrl={cfg.tiles_url} pmtilesUrl={cfg.pmtiles_url} atribuicao={cfg.atribuicao} rotulo="Mapa para marcar o ponto do cliente" aoClicar={setPonto} />
        {visita && <p className="rv-aviso"><MapPin className="ic" /> «V» indica a posição do vendedor no check-in{visita.distancia_m != null ? ` (${distanciaCurta(visita.distancia_m)} do ponto atual)` : ""}.</p>}
        <div className="rv-anc-c">
          <Field label="Latitude"><Input value={ponto ? ponto.lat.toFixed(6) : ""} readOnly aria-label="Latitude" /></Field>
          <Field label="Longitude"><Input value={ponto ? ponto.lng.toFixed(6) : ""} readOnly aria-label="Longitude" /></Field>
          <Field label={`Raio próprio (m)`} hint={`Vazio = o padrão da empresa (${cfg.raio_padrao_m} m)`}><Input kind="inteiro" value={raio} onChange={(e) => setRaio(digits(e.target.value))} placeholder={String(cfg.raio_padrao_m)} aria-label="Raio próprio em metros" data-testid="ancora-raio" /></Field>
        </div>
      </div>
    </Modal>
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
      <AncoraModal cliente={ancora?.cliente ?? null} visita={ancora?.visita} cfg={cfg} onFechar={() => setAncora(null)} />
    </div>
  );
}

// ---------- Rotas: montar ----------

function MontarRota({ rota, cfg, onFechar }: { rota: Rota | null; cfg: Config; onFechar: () => void }) {
  const { vend, setVend, dia, setDia, nome, setNome, repetir, setRepetir, semanas, setSemanasTexto, q, setQ, bairro, setBairro, semCompra, setSemCompra, risco, setRisco, escolhidos, setEscolhidos, km, localizando, ancora, setAncora, marcados, alternar, mover, semPonto, atualizarPontos, localizar, sugerir, salvar, pronto } = useMontarRota(rota, onFechar);
  const vends = useFuncionariosOpcoes();
  const clientes = useClientesParaRotaQuery(vend, q, bairro, semCompra, risco);
  const bairros = clientes.data?.bairros ?? [];
  const pinos: PinoMapa[] = escolhidos.filter((c) => c.lat != null && c.lng != null).map((c) => ({ id: c.id, lat: c.lat!, lng: c.lng!, rotulo: String(escolhidos.indexOf(c) + 1), titulo: c.nome }));
  return (
    <div className="rv-montar" data-testid="rotas-montar">
      <ErroOpcoes q={vends} oque={OQUE.vendedores} />
      <div className="toolbar">
        <Field label="Vendedor"><SelectBusca value={vend} onChange={(e) => { setVend(e.target.value); setEscolhidos([]); }} placeholder="Selecione o vendedor" options={vends.data ?? []} disabled={!!rota} aria-label="Vendedor da rota" data-testid="rota-vendedor" /></Field>
        <Field label="Dia"><Input type="date" value={dia} onChange={(e) => setDia(e.target.value)} disabled={!!rota} aria-label="Dia da rota" data-testid="rota-dia" /></Field>
        <Field label="Nome (opcional)"><Input value={nome} onChange={(e) => setNome(e.target.value)} maxLength={80} placeholder="Ex.: Centro e Sul" aria-label="Nome da rota" /></Field>
        {!rota && (
          <label className="rv-rep"><input type="checkbox" checked={repetir} onChange={(e) => setRepetir(e.target.checked)} data-testid="rota-repetir" /> Repetir toda semana{repetir && <><Input kind="inteiro" value={String(semanas)} onChange={(e) => setSemanasTexto(e.target.value)} aria-label="Semanas a repetir" style={{ width: 56 }} /> semanas</>}</label>
        )}
      </div>
      <div className="rv-duas rv-montar-g">
        <div className="card rv-cart">
          <h3>Carteira do vendedor <small>{escolhidos.length} {escolhidos.length === 1 ? "escolhido" : "escolhidos"}</small></h3>
          {!vend ? <p className="muted">Selecione o vendedor para ver os clientes da carteira.</p> : (
            <>
              <div className="rv-filtros">
                <ComMicrofone aoTexto={setQ}>
                  <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Buscar cliente" aria-label="Buscar cliente da carteira" data-testid="rota-busca" />
                </ComMicrofone>
                <Select value={bairro} onChange={(e) => setBairro(e.target.value)} placeholder="Todos os bairros" options={bairros.map((b) => ({ value: b, label: b }))} aria-label="Bairro" />
                <button type="button" className={`chip ${semCompra ? "on" : ""}`} aria-pressed={semCompra} onClick={() => setSemCompra(!semCompra)}>Sem compra há 30 dias</button>
                <button type="button" className={`chip ${risco ? "on" : ""}`} aria-pressed={risco} onClick={() => setRisco(!risco)}>Em risco</button>
              </div>
              <CorpoDaLista
                q={clientes}
                oque="os clientes"
                vazio={(clientes.data?.items.length ?? 0) === 0 ? <p className="muted">Nenhum cliente com estes filtros.</p> : null}
              >
                <div className="rv-sel" data-testid="rota-clientes">
                  {(clientes.data?.items ?? []).map((c) => (
                    <label key={c.id}>
                      <input type="checkbox" checked={marcados.has(c.id)} onChange={() => alternar(c)} aria-label={`Incluir ${c.nome}`} />
                      <b>{c.nome}</b>
                      <small>{[c.bairro, c.dias_sem_compra != null ? `última compra há ${c.dias_sem_compra} ${plural(c.dias_sem_compra, "dia", "dias")}` : "nunca comprou", c.em_risco ? "em risco" : "", c.ancora_origem ? "" : "sem ponto no mapa"].filter(Boolean).join(" · ")}</small>
                    </label>
                  ))}
                </div>
              </CorpoDaLista>
            </>
          )}
        </div>
        <div className="card rv-ord">
          <h3>Ordem da visita <small>{km ? `${km.km.toFixed(0)} km · ${Math.floor((km.min + escolhidos.reduce((s, c) => s + c.minutos, 0)) / 60)}h${String((km.min + escolhidos.reduce((s, c) => s + c.minutos, 0)) % 60).padStart(2, "0")} com as visitas${km.provedor === "proximidade" ? " (estimativa)" : ""}` : `${escolhidos.length} paradas`}</small></h3>
          <div className="rv-ord-b">
            <Button carregando={sugerir.isPending || localizando} disabled={escolhidos.length < 2} onClick={() => sugerir.mutate()} data-testid="rota-sugerir"><Sparkle className="ic" />Sugerir a melhor ordem</Button>
            {semPonto.length > 0 && <Button carregando={localizando} onClick={() => void localizar()} data-testid="rota-localizar"><MapPin className="ic" />Localizar no mapa ({semPonto.length})</Button>}
          </div>
          {pinos.length > 0 && <Mapa pinos={pinos} altura={180} tilesUrl={cfg.tiles_url} pmtilesUrl={cfg.pmtiles_url} atribuicao={cfg.atribuicao} rotulo="Mapa da ordem da visita" />}
          <ol className="rv-ordem" data-testid="rota-ordem">
            {escolhidos.map((c, i) => (
              <li key={c.id}>
                <span className="rv-nn">{i + 1}</span>
                <span className="rv-ord-tx"><b>{c.nome}</b><small>{c.bairro || "Sem bairro"} · {c.minutos} min{c.lat == null ? " · sem ponto" : ""}</small></span>
                <span className="rv-ord-a">
                  {c.lat == null && <button type="button" className="icon-btn" aria-label={`Marcar o ponto de ${c.nome} no mapa`} onClick={() => setAncora(c)}><MapPinLine className="ic" /></button>}
                  <button type="button" className="icon-btn" aria-label={`Subir ${c.nome}`} disabled={i === 0} onClick={() => mover(i, -1)}><ArrowUp className="ic" /></button>
                  <button type="button" className="icon-btn" aria-label={`Descer ${c.nome}`} disabled={i === escolhidos.length - 1} onClick={() => mover(i, 1)}><ArrowDown className="ic" /></button>
                  <button type="button" className="icon-btn" aria-label={`Remover ${c.nome} da rota`} onClick={() => setEscolhidos((l) => l.filter((x) => x.id !== c.id))}><X className="ic" /></button>
                </span>
              </li>
            ))}
          </ol>
          <div className="rv-ord-b">
            <button type="button" className="btn" onClick={onFechar}>Cancelar</button>
            <Button className="primary" carregando={salvar.isPending} disabled={!pronto} onClick={() => salvar.mutate()} data-testid="rota-salvar">Salvar rota</Button>
          </div>
        </div>
      </div>
      <AncoraModal cliente={ancora} cfg={cfg} onFechar={() => { setAncora(null); void atualizarPontos(); }} />
    </div>
  );
}

function ListaRotas({ cfg }: { cfg: Config }) {
  const { can, de, montando, setMontando, abrir, cancelar, confirmNode: node } = useListaRotasVisita();
  const lista = useRotasSemanaQuery(de);
  const itens = lista.data ?? [];
  if (montando) return <MontarRota key={montando.rota?.id ?? "nova"} rota={montando.rota} cfg={cfg} onFechar={() => setMontando(null)} />;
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

// ---------- Ajustes ----------

function Ajustes({ cfg, onFechar }: { cfg: Config; onFechar: () => void }) {
  const { raio, setRaio, prec, setPrec, lista, setLista, curta, setCurta, salvar } = useAjustesRotas(cfg, onFechar);
  return (
    <Modal open onClose={onFechar} title="Ajustes das rotas de visita" footer={<><button type="button" className="btn" onClick={onFechar}>Cancelar</button><Button className="primary" carregando={salvar.isPending} onClick={() => salvar.mutate()} data-testid="ajustes-salvar">Salvar</Button></>}>
      <div className="rv-ajustes">
        <Field label="Raio do check-in (m)" hint="Dentro do raio, a visita é aceita sem contestação. Cada cliente pode ter raio próprio, no ponto dele no mapa."><Input kind="inteiro" value={raio} onChange={(e) => setRaio(digits(e.target.value))} data-testid="ajustes-raio" /></Field>
        <Field label="Precisão máxima do GPS (m)" hint="Com precisão inferior a este valor, a visita é contestada."><Input kind="inteiro" value={prec} onChange={(e) => setPrec(digits(e.target.value))} data-testid="ajustes-precisao" /></Field>
        <Field label="Visita curta (minutos)" hint="Visita com intervalo entre check-in e check-out inferior a este é marcada como «curta» para o supervisor. Apenas avisa, sem bloquear."><Input kind="inteiro" value={curta} onChange={(e) => setCurta(digits(e.target.value))} data-testid="ajustes-curta" /></Field>
        <Field label="Itens de conferência da visita" hint="Um item por linha (até 8)."><textarea className="in" rows={4} value={lista} onChange={(e) => setLista(e.target.value)} data-testid="ajustes-checklist" /></Field>
        <p className="muted">Privacidade: apenas o ponto do check-in do vendedor é armazenado, por 12 meses. O trajeto nunca é registrado.</p>
      </div>
    </Modal>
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
      {ajustes && cfg.data && <Ajustes cfg={cfg.data} onFechar={() => setAjustes(false)} />}
    </>
  );
}

