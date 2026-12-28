// Componentes de edição/modal da visão padrão de Vendas › Rotas de visita (`/vendas/rotas-visita`).
// Carregados sob demanda por `RotasVisita.tsx` para manter o chunk de entrada da rota dentro do teto de 9 KB gzip.
import { ArrowDown, ArrowUp, MapPin, MapPinLine, Sparkle, X } from "@phosphor-icons/react";
import { digits, plural } from "../../lib/format";
import { useFuncionariosOpcoes } from "../../lib/listas-apoio";
import { OQUE } from "../../lib/nomes-apoio";
import { distanciaCurta } from "../../lib/numeros";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { Mapa, type PinoMapa } from "../../ui/Mapa";
import { ComMicrofone } from "../../ui/Microfone";
import { SelectBusca } from "../../ui/SelectBusca";
import { Button, Field, Input, Modal, Select } from "../../ui/ui";
import { useAjustesRotas, useAncoraCliente, useClientesParaRotaQuery, useMontarRota, type ConfigRotas as Config, type RotaVisitaDet as Rota, type VisitaReg as Visita } from "./rotas-visita-dados";

export function AncoraModal({ cliente, visita, cfg, onFechar }: { cliente: { id: string; nome: string; lat?: number | null; lng?: number | null; raio_m?: number | null } | null; visita?: Visita; cfg: Config; onFechar: () => void }) {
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

export function MontarRota({ rota, cfg, onFechar }: { rota: Rota | null; cfg: Config; onFechar: () => void }) {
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

export function Ajustes({ cfg, onFechar }: { cfg: Config; onFechar: () => void }) {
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
