// CEL-07: visão de celular de Vendas › Rotas de visita (`/vendas/rotas-visita`), usando os moldes de `ui/celular/`
// e os hooks compartilhados em `rotas-visita-dados.ts`. Carrega em chunk separado: computador e tablet não baixam este arquivo.
import { ArrowDown, ArrowUp, CalendarBlank, Check, Gear, MapPin, MapPinLine, Path as RouteIcon, Plus, Sparkle, X } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import { rotuloMotivo } from "../../lib/entregas-rotulos";
import { brl, contagem, digits, plural } from "../../lib/format";
import { useImagemProtegida } from "../../lib/imagem";
import { useFuncionariosOpcoes } from "../../lib/listas-apoio";
import { OQUE } from "../../lib/nomes-apoio";
import { distanciaCurta } from "../../lib/numeros";
import { api, useCan } from "../../lib/session";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroCarregar, ErroOpcoes, estadoDaLista } from "../../ui/ErroCarregar";
import { Mapa, type PinoMapa } from "../../ui/Mapa";
import { ComMicrofone } from "../../ui/Microfone";
import { SelectBusca } from "../../ui/SelectBusca";
import { Button, Empty, Field, Input, ListaTruncada, Select, Spinner, Tabs } from "../../ui/ui";
import { EsqueletoLista } from "../../ui/celular/Estados";
import { Folha } from "../../ui/celular/Folha";
import { Secao } from "../../ui/celular/Secao";
import { hoje as hojeISO } from "./comum";
import { detalheDaVisita, diaCurtoRota, horaVisita, quandoVisita, totaisRotasDia, useAjustesRotas, useAncoraCliente, useClientesParaRotaQuery, useListaRotasVisita, useMontarRota, useRotaDetalheQuery, useRotasConfig, useRotasDiaQuery, useRotasSemanaQuery, useVisitasContestadas, useVisitasContestadasQuery, type ConfigRotas, type RotaVisitaDet, type VisitaReg } from "./rotas-visita-dados";
import "./rotas-visita.css";
import "./entregas-gestor-celular.css";

function FotoVisitaCelular({ id }: { id: string }) {
  const [abrir, setAbrir] = useState(false);
  const { url, erro } = useImagemProtegida(`/rotas-visita/visitas/${id}/foto`, { ativo: abrir });
  if (url) return <img className="rv-foto" src={url} alt="Fachada do cliente no check-in" />;
  if (abrir && erro) return <p className="muted">Não foi possível abrir a foto.</p>;
  if (abrir) return <Spinner />;
  return (
    <button type="button" className="btn sm" onClick={() => setAbrir(true)}>
      Ver a foto da fachada
    </button>
  );
}

function AncoraFolha({ cliente, visita, cfg, onFechar }: { cliente: { id: string; nome: string; lat?: number | null; lng?: number | null; raio_m?: number | null } | null; visita?: VisitaReg; cfg: ConfigRotas; onFechar: () => void }) {
  const a = useAncoraCliente(cliente, visita, onFechar);
  if (!cliente) return null;
  const pinos: PinoMapa[] = [];
  if (a.ponto) pinos.push({ id: "p", lat: a.ponto.lat, lng: a.ponto.lng, rotulo: "●", titulo: "Ponto do cliente", tom: "agora" });
  if (visita?.lat != null && visita.lng != null) pinos.push({ id: "v", lat: visita.lat, lng: visita.lng, rotulo: "V", titulo: "Local do check-in do vendedor", tom: "cont" });
  return (
    <Folha
      aberta
      onFechar={onFechar}
      titulo={`Ponto de ${cliente.nome}`}
      rodape={
        <div className="cel-mg-rodape">
          <Button type="button" className="cel-bt" onClick={onFechar}>Cancelar</Button>
          <Button className="cel-bt primary" carregando={a.salvar.isPending} disabled={!a.ponto || (!!a.raio && (Number(a.raio) < 20 || Number(a.raio) > 5000))} onClick={() => a.salvar.mutate()} data-testid="ancora-salvar">Salvar ponto</Button>
        </div>
      }
    >
      <div className="cel-mg-filtros" data-testid="ancora-modal">
        <p className="muted">Toque no mapa na entrada do cliente. O check-in é válido dentro do raio deste ponto.</p>
        <Mapa pinos={pinos} trajeto={false} altura={240} raio={a.ponto ? { ...a.ponto, m: Number(a.raio) || cfg.raio_padrao_m } : null} tilesUrl={cfg.tiles_url} pmtilesUrl={cfg.pmtiles_url} atribuicao={cfg.atribuicao} rotulo="Mapa para marcar o ponto do cliente" aoClicar={a.setPonto} />
        {visita && <p className="rv-aviso"><MapPin className="ic" aria-hidden="true" /> «V» indica a posição do vendedor no check-in{visita.distancia_m != null ? ` (${distanciaCurta(visita.distancia_m)} do ponto atual)` : ""}.</p>}
        <Field label="Latitude"><Input value={a.ponto ? a.ponto.lat.toFixed(6) : ""} readOnly aria-label="Latitude" /></Field>
        <Field label="Longitude"><Input value={a.ponto ? a.ponto.lng.toFixed(6) : ""} readOnly aria-label="Longitude" /></Field>
        <Field label="Raio próprio (m)" hint={`Vazio = o padrão da empresa (${cfg.raio_padrao_m} m)`}><Input kind="inteiro" value={a.raio} onChange={(e) => a.setRaio(digits(e.target.value))} placeholder={String(cfg.raio_padrao_m)} aria-label="Raio próprio em metros" data-testid="ancora-raio" /></Field>
      </div>
    </Folha>
  );
}

function HojeCelular() {
  const [data, setData] = useState(hojeISO());
  const [sel, setSel] = useState<string>("");
  const lista = useRotasDiaQuery(data);
  const cfg = useRotasConfig();
  const itens = lista.data?.itens ?? [];
  const escolhida = itens.find((r) => r.id === sel) ?? itens[0];
  const det = useRotaDetalheQuery(escolhida?.id);
  const tot = totaisRotasDia(itens);
  return (
    <div className="cel-mg" data-testid="rotas-hoje">
      <label className="cel-mg-data">
        <CalendarBlank className="ic" aria-hidden="true" />
        <input type="date" value={data} onChange={(e) => e.target.value && setData(e.target.value)} aria-label="Dia das rotas" data-testid="rotas-dia" />
      </label>

      <div className="cel-cartao cel-mg-stats">
        {[
          ["Visitas realizadas", `${tot.v} de ${tot.p}`],
          ["Pedidos na rota", String(tot.n)],
          ["Vendido na rota", brl(tot.val)],
          ["Contestadas", String(tot.c)],
        ].map(([l, v]) => (
          <div className="cel-mg-stat" key={l}>
            <span className="cel-mg-stat-l">{l}</span>
            <strong className="cel-mg-stat-v" data-testid={`rotas-kpi-${l.split(" ")[0]!.toLowerCase()}`}>{v}</strong>
          </div>
        ))}
      </div>

      {lista.data?.truncada && <ListaTruncada teto={lista.data.truncada} />}
      <AvisoAtualizar q={lista} />
      <ErroApoio consultas={[[cfg, OQUE.ajustesRotas]]} />

      <CorpoDaLista
        q={lista}
        oque="as rotas do dia"
        carregando={<EsqueletoLista />}
        vazio={itens.length === 0 ? <Empty icon={<RouteIcon className="ic lg" />} title="Nenhuma rota neste dia" text="Monte a rota de um vendedor na aba «Rotas»." /> : null}
      >
        <div className="cel-mg">
          <Secao titulo="Vendedores" resumo={contagem(itens.length, "vendedor", "vendedores")}>
            <div className="cel-cartao" role="list">
              {itens.map((r) => (
                <button type="button" key={r.id} role="listitem" className={`cel-mg-vendedor ${r.id === escolhida?.id ? "on" : ""}`} onClick={() => setSel(r.id)} data-testid="rotas-vendedor">
                  <span className="rv-ini">{r.vendedor.nome.split(" ").map((x) => x[0]).slice(0, 2).join("").toUpperCase()}</span>
                  <span className="cel-mg-vendedor-tx">
                    <b>{r.vendedor.nome}</b>
                    <small>{r.cumprimento.visitadas}/{r.cumprimento.paradas} visitas · {contagem(r.cumprimento.pedidos, "pedido", "pedidos")} · {brl(r.cumprimento.valor)}</small>
                  </span>
                  {r.cumprimento.contestadas > 0 && <span className="rv-pill w">{contagem(r.cumprimento.contestadas, "contestada", "contestadas")}</span>}
                </button>
              ))}
            </div>
          </Secao>

          {estadoDaLista(det, false) === "erro" && <ErroCarregar q={det} oque="a rota" />}
          {det.data && cfg.data && <DetalheDiaCelular rota={det.data} cfg={cfg.data} />}
        </div>
      </CorpoDaLista>
    </div>
  );
}

function DetalheDiaCelular({ rota, cfg }: { rota: RotaVisitaDet; cfg: ConfigRotas }) {
  const pinos: PinoMapa[] = rota.paradas.filter((p) => p.lat != null && p.lng != null).map((p) => ({
    id: p.id,
    lat: p.lat!,
    lng: p.lng!,
    rotulo: String(p.ordem),
    titulo: p.nome,
    tom: p.visita_id ? (p.visita_status === "contestada" ? "cont" : "feito") : undefined,
  }));
  return (
    <section className="cel-cartao cel-mg-bloco" data-testid="rotas-detalhe">
      <div className="cel-mg-bloco-cab">
        <h3>{rota.vendedor.nome}</h3>
        <small className="ent-sub">{rota.nome || diaCurtoRota(rota.data)}</small>
      </div>
      {pinos.length > 0 ? (
        <Mapa pinos={pinos} altura={210} tilesUrl={cfg.tiles_url} pmtilesUrl={cfg.pmtiles_url} atribuicao={cfg.atribuicao} rotulo={`Mapa da rota de ${rota.vendedor.nome}`} />
      ) : (
        <p className="muted">Nenhum cliente desta rota tem ponto no mapa ainda.</p>
      )}
      <ol className="rv-tl">
        {rota.visitas.map((v) => (
          <li key={v.id}><time>{horaVisita(v.checkin_em)}</time><span className={`rv-d ${v.status === "contestada" ? "w" : ""}`} /><span><b>{v.cliente_nome}</b><small>{detalheDaVisita(v)}</small></span></li>
        ))}
        {rota.paradas.filter((p) => !p.visita_id).map((p) => (
          <li key={p.id}><time>—</time><span className="rv-d n" /><span><b>{p.nome}</b><small>Ainda não visitado</small></span></li>
        ))}
      </ol>
    </section>
  );
}

function ContestadasCelular({ cfg }: { cfg: ConfigRotas }) {
  const c = useVisitasContestadas();
  const vends = useFuncionariosOpcoes();
  const lista = useVisitasContestadasQuery(c.vend, c.situacao, c.de);
  const itens = lista.data ?? [];
  return (
    <div className="cel-mg" data-testid="rotas-contestadas">
      <div className="cel-cartao cel-mg-bloco cel-mg-filtros">
        <Field label="Vendedor"><SelectBusca value={c.vend} onChange={(e) => c.setVend(e.target.value)} placeholder="Todos" options={vends.data ?? []} aria-label="Vendedor" /></Field>
        <Field label="Situação"><Select value={c.situacao} onChange={(e) => c.setSituacao(e.target.value as "pendentes" | "decididas")} options={[{ value: "pendentes", label: "Aguardando decisão" }, { value: "decididas", label: "Já decididas" }]} aria-label="Situação" /></Field>
        <Field label="Desde"><Input type="date" value={c.de} onChange={(e) => e.target.value && c.setDe(e.target.value)} aria-label="Contestadas desde" /></Field>
      </div>
      <ErroOpcoes q={vends} oque={OQUE.vendedores} />
      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque="as visitas contestadas"
        carregando={<EsqueletoLista />}
        vazio={itens.length === 0 ? <Empty icon={<Check className="ic lg" />} title={c.situacao === "pendentes" ? "Nenhuma visita contestada aguardando decisão" : "Nenhuma visita decidida neste período"} text="Visitas fora do raio, com GPS impreciso ou sem GPS aparecem aqui." /> : null}
      >
        <div className="cel-mg">
          {itens.map((v) => (
            <article className="cel-cartao cel-mg-bloco" key={v.id} data-testid="visita-contestada">
              <div className="cel-mg-bloco-cab">
                <div className="cel-mg-vendedor-tx">
                  <b>{v.cliente_nome}</b>
                  <small>{v.vendedor.nome} · {quandoVisita(v.checkin_em)}</small>
                </div>
                <span className={`rv-pill ${v.revisao === "aceita" ? "ok" : "w"}`}>{v.revisao === "aceita" ? "Aceita" : v.revisao === "mantida" ? "Mantida" : "Contestada"}</span>
              </div>
              <p className="rv-c-d">
                <MapPin className="ic" aria-hidden="true" /> {rotuloMotivo[v.motivo] ?? v.motivo}
                {v.distancia_m != null ? ` · ${distanciaCurta(v.distancia_m)} do cliente` : ""}
                {v.precisao_m != null ? ` · GPS ${Math.round(v.precisao_m)} m` : ""}
                {v.ponto_apagado ? " · posição excluída (mais de 12 meses)" : ""}
              </p>
              {v.justificativa && <p className="rv-quote">«{v.justificativa}»</p>}
              {v.tem_foto && <FotoVisitaCelular id={v.id} />}
              {c.can("rotas.editar") && (
                <div className="cel-mg-parada-ac">
                  {!v.revisao && (
                    <Button type="button" className="cel-bt primary" disabled={c.julgar.isPending} onClick={() => c.julgar.mutate({ id: v.id, decisao: "aceitar" })} data-testid="visita-aceitar">
                      <Check className="ic" aria-hidden="true" />Aceitar a visita
                    </Button>
                  )}
                  {!v.revisao && (
                    <Button type="button" className="cel-bt" disabled={c.julgar.isPending} onClick={() => c.julgar.mutate({ id: v.id, decisao: "manter" })} data-testid="visita-manter">
                      Manter contestada
                    </Button>
                  )}
                  <button type="button" className="btn sm ghost" onClick={() => c.setAncora({ cliente: { id: v.cliente_id, nome: v.cliente_nome }, visita: v })} data-testid="visita-corrigir">
                    <MapPinLine className="ic" aria-hidden="true" />Corrigir o ponto do cliente
                  </button>
                </div>
              )}
            </article>
          ))}
        </div>
      </CorpoDaLista>
      <AncoraFolha cliente={c.ancora?.cliente ?? null} visita={c.ancora?.visita} cfg={cfg} onFechar={() => c.setAncora(null)} />
    </div>
  );
}

function MontarRotaCelular({ rota, cfg, onFechar }: { rota: RotaVisitaDet | null; cfg: ConfigRotas; onFechar: () => void }) {
  const m = useMontarRota(rota, onFechar);
  const vends = useFuncionariosOpcoes();
  const clientes = useClientesParaRotaQuery(m.vend, m.q, m.bairro, m.semCompra, m.risco);
  const bairros = clientes.data?.bairros ?? [];
  const pinos: PinoMapa[] = m.escolhidos.filter((c) => c.lat != null && c.lng != null).map((c) => ({ id: c.id, lat: c.lat!, lng: c.lng!, rotulo: String(m.escolhidos.indexOf(c) + 1), titulo: c.nome }));
  return (
    <div className="cel-mg" data-testid="rotas-montar">
      <ErroOpcoes q={vends} oque={OQUE.vendedores} />
      <section className="cel-cartao cel-mg-bloco cel-mg-filtros">
        <Field label="Vendedor"><SelectBusca value={m.vend} onChange={(e) => { m.setVend(e.target.value); m.setEscolhidos([]); }} placeholder="Selecione o vendedor" options={vends.data ?? []} disabled={!!rota} aria-label="Vendedor da rota" data-testid="rota-vendedor" /></Field>
        <Field label="Dia"><Input type="date" value={m.dia} onChange={(e) => m.setDia(e.target.value)} disabled={!!rota} aria-label="Dia da rota" data-testid="rota-dia" /></Field>
        <Field label="Nome (opcional)"><Input value={m.nome} onChange={(e) => m.setNome(e.target.value)} maxLength={80} placeholder="Ex.: Centro e Sul" aria-label="Nome da rota" /></Field>
        {!rota && (
          <label className="rv-rep">
            <input type="checkbox" checked={m.repetir} onChange={(e) => m.setRepetir(e.target.checked)} data-testid="rota-repetir" />
            Repetir toda semana
            {m.repetir && <><Input kind="inteiro" value={String(m.semanas)} onChange={(e) => m.setSemanasTexto(e.target.value)} aria-label="Semanas a repetir" style={{ width: 64 }} /> semanas</>}
          </label>
        )}
      </section>

      <section className="cel-cartao cel-mg-bloco cel-mg-filtros">
        <div className="cel-mg-bloco-cab">
          <h3>Carteira do vendedor</h3>
          <small className="ent-sub">{contagem(m.escolhidos.length, "selecionado", "selecionados")}</small>
        </div>
        {!m.vend ? (
          <p className="muted">Selecione o vendedor para ver os clientes da carteira.</p>
        ) : (
          <>
            <ComMicrofone aoTexto={m.setQ}>
              <Input value={m.q} onChange={(e) => m.setQ(e.target.value)} placeholder="Buscar cliente" aria-label="Buscar cliente da carteira" data-testid="rota-busca" />
            </ComMicrofone>
            <Select value={m.bairro} onChange={(e) => m.setBairro(e.target.value)} placeholder="Todos os bairros" options={bairros.map((b) => ({ value: b, label: b }))} aria-label="Bairro" />
            <div className="cel-mg-parada-ac">
              <button type="button" className={`chip ${m.semCompra ? "on" : ""}`} aria-pressed={m.semCompra} onClick={() => m.setSemCompra(!m.semCompra)}>Sem compra há 30 dias</button>
              <button type="button" className={`chip ${m.risco ? "on" : ""}`} aria-pressed={m.risco} onClick={() => m.setRisco(!m.risco)}>Em risco</button>
            </div>
            <CorpoDaLista
              q={clientes}
              oque="os clientes"
              vazio={(clientes.data?.items.length ?? 0) === 0 ? <p className="muted">Nenhum cliente com estes filtros.</p> : null}
            >
              <div className="rv-sel" data-testid="rota-clientes">
                {(clientes.data?.items ?? []).map((c) => (
                  <label key={c.id}>
                    <input type="checkbox" checked={m.marcados.has(c.id)} onChange={() => m.alternar(c)} aria-label={`Incluir ${c.nome}`} />
                    <b>{c.nome}</b>
                    <small>{[c.bairro, c.dias_sem_compra != null ? `última compra há ${c.dias_sem_compra} ${plural(c.dias_sem_compra, "dia", "dias")}` : "nunca comprou", c.em_risco ? "em risco" : "", c.ancora_origem ? "" : "sem ponto no mapa"].filter(Boolean).join(" · ")}</small>
                  </label>
                ))}
              </div>
            </CorpoDaLista>
          </>
        )}
      </section>

      <section className="cel-cartao cel-mg-bloco">
        <div className="cel-mg-bloco-cab">
          <h3>Ordem da visita</h3>
          <small className="ent-sub">
            {m.km
              ? `${m.km.km.toFixed(0)} km · ${Math.floor((m.km.min + m.escolhidos.reduce((s, c) => s + c.minutos, 0)) / 60)}h${String((m.km.min + m.escolhidos.reduce((s, c) => s + c.minutos, 0)) % 60).padStart(2, "0")}`
              : contagem(m.escolhidos.length, "parada", "paradas")}
          </small>
        </div>
        <div className="cel-mg-acoes">
          <Button className="cel-bt" carregando={m.sugerir.isPending || m.localizando} disabled={m.escolhidos.length < 2} onClick={() => m.sugerir.mutate()} data-testid="rota-sugerir">
            <Sparkle className="ic" aria-hidden="true" />Sugerir a melhor ordem
          </Button>
          {m.semPonto.length > 0 && (
            <Button className="cel-bt" carregando={m.localizando} onClick={() => void m.localizar()} data-testid="rota-localizar">
              <MapPin className="ic" aria-hidden="true" />Localizar no mapa ({m.semPonto.length})
            </Button>
          )}
        </div>
        {pinos.length > 0 && <Mapa pinos={pinos} altura={180} tilesUrl={cfg.tiles_url} pmtilesUrl={cfg.pmtiles_url} atribuicao={cfg.atribuicao} rotulo="Mapa da ordem da visita" />}
        <ol className="rv-ordem" data-testid="rota-ordem">
          {m.escolhidos.map((c, i) => (
            <li key={c.id}>
              <span className="rv-nn">{i + 1}</span>
              <span className="rv-ord-tx"><b>{c.nome}</b><small>{c.bairro || "Sem bairro"} · {c.minutos} min{c.lat == null ? " · sem ponto" : ""}</small></span>
              <span className="rv-ord-a">
                {c.lat == null && <button type="button" className="icon-btn" aria-label={`Marcar o ponto de ${c.nome} no mapa`} onClick={() => m.setAncora(c)}><MapPinLine className="ic" aria-hidden="true" /></button>}
                <button type="button" className="icon-btn" aria-label={`Subir ${c.nome}`} disabled={i === 0} onClick={() => m.mover(i, -1)}><ArrowUp className="ic" aria-hidden="true" /></button>
                <button type="button" className="icon-btn" aria-label={`Descer ${c.nome}`} disabled={i === m.escolhidos.length - 1} onClick={() => m.mover(i, 1)}><ArrowDown className="ic" aria-hidden="true" /></button>
                <button type="button" className="icon-btn" aria-label={`Remover ${c.nome} da rota`} onClick={() => m.setEscolhidos((l) => l.filter((x) => x.id !== c.id))}><X className="ic" aria-hidden="true" /></button>
              </span>
            </li>
          ))}
        </ol>
        <div className="cel-mg-rodape">
          <Button type="button" className="cel-bt" onClick={onFechar}>Cancelar</Button>
          <Button className="cel-bt primary" carregando={m.salvar.isPending} disabled={!m.pronto} onClick={() => m.salvar.mutate()} data-testid="rota-salvar">Salvar rota</Button>
        </div>
      </section>

      <AncoraFolha cliente={m.ancora} cfg={cfg} onFechar={() => { m.setAncora(null); void m.atualizarPontos(); }} />
    </div>
  );
}

function ListaRotasCelular({ cfg }: { cfg: ConfigRotas }) {
  const l = useListaRotasVisita();
  const lista = useRotasSemanaQuery(l.de);
  const itens = lista.data ?? [];
  if (l.montando) return <MontarRotaCelular key={l.montando.rota?.id ?? "nova"} rota={l.montando.rota} cfg={cfg} onFechar={() => l.setMontando(null)} />;
  return (
    <div className="cel-mg" data-testid="rotas-lista">
      {l.can("rotas.editar") && (
        <Button type="button" className="cel-bt primary largo" onClick={() => void l.abrir(null)} data-testid="rota-nova">
          <Plus className="ic plus" aria-hidden="true" />Montar rota
        </Button>
      )}
      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque="as rotas"
        carregando={<EsqueletoLista />}
        vazio={itens.length === 0 ? <Empty icon={<RouteIcon className="ic lg" />} title="Nenhuma rota nos próximos 14 dias" text="Monte a rota de um vendedor, recebida no Modo vendedor, com mapa e check-in por GPS." /> : null}
      >
        <ul className="cel-cartao">
          {itens.map((r) => (
            <li className="cel-mg-parada" key={r.id} data-testid="rota-linha">
              <div className="cel-mg-parada-t">
                <b>{r.vendedor.nome}{r.nome ? ` · ${r.nome}` : ""}</b>
                <small>{diaCurtoRota(r.data)}</small>
              </div>
              <small>{contagem(r.cumprimento.paradas, "cliente", "clientes")}{r.repete ? " · repete toda semana" : ""}</small>
              {l.can("rotas.editar") && (
                <div className="cel-mg-parada-ac">
                  <button type="button" className="btn sm" onClick={() => void l.abrir(r)} data-testid="rota-editar">Editar</button>
                  <button type="button" className="btn sm ghost" onClick={() => void l.cancelar(r)} data-testid="rota-cancelar">Cancelar</button>
                </div>
              )}
            </li>
          ))}
        </ul>
      </CorpoDaLista>
      {l.confirmNode}
    </div>
  );
}

function AjustesFolha({ cfg, onFechar }: { cfg: ConfigRotas; onFechar: () => void }) {
  const a = useAjustesRotas(cfg, onFechar);
  return (
    <Folha
      aberta
      onFechar={onFechar}
      titulo="Ajustes das rotas de visita"
      rodape={
        <div className="cel-mg-rodape">
          <Button type="button" className="cel-bt" onClick={onFechar}>Cancelar</Button>
          <Button className="cel-bt primary" carregando={a.salvar.isPending} onClick={() => a.salvar.mutate()} data-testid="ajustes-salvar">Salvar</Button>
        </div>
      }
    >
      <div className="cel-mg-filtros">
        <Field label="Raio do check-in (m)" hint="Dentro do raio, a visita é aceita sem contestação. Cada cliente pode ter raio próprio, no ponto dele no mapa."><Input kind="inteiro" value={a.raio} onChange={(e) => a.setRaio(digits(e.target.value))} data-testid="ajustes-raio" /></Field>
        <Field label="Precisão máxima do GPS (m)" hint="Com precisão inferior a este valor, a visita é contestada."><Input kind="inteiro" value={a.prec} onChange={(e) => a.setPrec(digits(e.target.value))} data-testid="ajustes-precisao" /></Field>
        <Field label="Visita curta (minutos)" hint="Visita com intervalo entre check-in e check-out inferior a este é marcada como «curta» para o supervisor. Apenas avisa, sem bloquear."><Input kind="inteiro" value={a.curta} onChange={(e) => a.setCurta(digits(e.target.value))} data-testid="ajustes-curta" /></Field>
        <Field label="Itens de conferência da visita" hint="Um item por linha (até 8)."><textarea className="in" rows={4} value={a.lista} onChange={(e) => a.setLista(e.target.value)} data-testid="ajustes-checklist" /></Field>
        <p className="muted">Privacidade: apenas o ponto do check-in do vendedor é armazenado, por 12 meses. O trajeto nunca é registrado.</p>
      </div>
    </Folha>
  );
}

export default function RotasVisitaCelular() {
  const can = useCan();
  const [aba, setAba] = useState<"hoje" | "rotas" | "contestadas">("hoje");
  const [ajustes, setAjustes] = useState(false);
  const cfg = useRotasConfig();
  // erro-silencioso: contador da aba Contestadas
  const pend = useQuery({ queryKey: ["rotas-visita", "pendentes"], queryFn: () => api.call(api.client.GET("/rotas-visita/visitas", { params: { query: { situacao: "pendentes" } } })), refetchInterval: 120_000 });
  const itens = useMemo(() => [{ value: "hoje" as const, label: "Hoje" }, { value: "rotas" as const, label: "Rotas" }, { value: "contestadas" as const, label: "Contestadas", count: pend.data?.length }], [pend.data?.length]);

  return (
    <div className="cel cel-mg" data-testid="rotas-visita-celular">
      <div className="cel-mg-topo-linha">
        <h1>Rotas de visita</h1>
        {can("rotas.editar") && (
          <button type="button" className="btn sm" onClick={() => setAjustes(true)} data-testid="rotas-ajustes">
            <Gear className="ic" aria-hidden="true" />Ajustes
          </button>
        )}
      </div>
      <div className="cel-mg-abas">
        <Tabs items={itens} value={aba} onChange={setAba} />
      </div>
      {!cfg.data ? (
        estadoDaLista(cfg, false) === "erro" ? <ErroCarregar q={cfg} oque="os ajustes das rotas" /> : <EsqueletoLista />
      ) : aba === "hoje" ? (
        <HojeCelular />
      ) : aba === "rotas" ? (
        <ListaRotasCelular cfg={cfg.data} />
      ) : (
        <ContestadasCelular cfg={cfg.data} />
      )}
      {ajustes && cfg.data && <AjustesFolha cfg={cfg.data} onFechar={() => setAjustes(false)} />}
    </div>
  );
}
