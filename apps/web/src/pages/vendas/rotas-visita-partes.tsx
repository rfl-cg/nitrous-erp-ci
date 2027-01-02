// CEL-07b: marcação comum às duas visões de Vendas › Rotas de visita (`RotasVisitaEdicao.tsx` no computador e no tablet,
// `RotasVisitaCelular.tsx` no celular). Cada visão mantém o próprio invólucro (modal ou folha, cartões e botões do rodapé).
import { ArrowDown, ArrowUp, MapPin, MapPinLine, Sparkle, X } from "@phosphor-icons/react";
import { digits, plural } from "../../lib/format";
import { distanciaCurta } from "../../lib/numeros";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { Mapa, type PinoMapa } from "../../ui/Mapa";
import { ComMicrofone } from "../../ui/Microfone";
import { SelectBusca } from "../../ui/SelectBusca";
import { Button, Field, Input, Select } from "../../ui/ui";
import type { useAjustesRotas, useAncoraCliente, useClientesParaRotaQuery, useMontarRota, ConfigRotas, RotaVisitaDet, VisitaReg } from "./rotas-visita-dados";

type Ancora = ReturnType<typeof useAncoraCliente>;
type Montagem = ReturnType<typeof useMontarRota>;
type Clientes = ReturnType<typeof useClientesParaRotaQuery>;

export const ancoraInvalida = (a: Ancora) => !a.ponto || (!!a.raio && (Number(a.raio) < 20 || Number(a.raio) > 5000));

export function MapaDaAncora({ a, cfg, visita, altura }: { a: Ancora; cfg: ConfigRotas; visita?: VisitaReg; altura: number }) {
  const pinos: PinoMapa[] = [];
  if (a.ponto) pinos.push({ id: "p", lat: a.ponto.lat, lng: a.ponto.lng, rotulo: "●", titulo: "Ponto do cliente", tom: "agora" });
  if (visita?.lat != null && visita.lng != null) pinos.push({ id: "v", lat: visita.lat, lng: visita.lng, rotulo: "V", titulo: "Local do check-in do vendedor", tom: "cont" });
  return (
    <>
      <p className="muted">Toque no mapa na entrada do cliente. O check-in é válido dentro do raio deste ponto.</p>
      <Mapa pinos={pinos} trajeto={false} altura={altura} raio={a.ponto ? { ...a.ponto, m: Number(a.raio) || cfg.raio_padrao_m } : null} tilesUrl={cfg.tiles_url} pmtilesUrl={cfg.pmtiles_url} atribuicao={cfg.atribuicao} rotulo="Mapa para marcar o ponto do cliente" aoClicar={a.setPonto} />
      {visita && <p className="rv-aviso"><MapPin className="ic" aria-hidden="true" /> «V» indica a posição do vendedor no check-in{visita.distancia_m != null ? ` (${distanciaCurta(visita.distancia_m)} do ponto atual)` : ""}.</p>}
    </>
  );
}

export function CamposDaAncora({ a, cfg }: { a: Ancora; cfg: ConfigRotas }) {
  return (
    <>
      <Field label="Latitude"><Input value={a.ponto ? a.ponto.lat.toFixed(6) : ""} readOnly aria-label="Latitude" /></Field>
      <Field label="Longitude"><Input value={a.ponto ? a.ponto.lng.toFixed(6) : ""} readOnly aria-label="Longitude" /></Field>
      <Field label="Raio próprio (m)" hint={`Vazio = o padrão da empresa (${cfg.raio_padrao_m} m)`}><Input kind="inteiro" value={a.raio} onChange={(e) => a.setRaio(digits(e.target.value))} placeholder={String(cfg.raio_padrao_m)} aria-label="Raio próprio em metros" data-testid="ancora-raio" /></Field>
    </>
  );
}

export function CamposDaRota({ m, vendedores, rota, larguraSemanas }: { m: Montagem; vendedores: { value: string; label: string }[]; rota: RotaVisitaDet | null; larguraSemanas: number }) {
  return (
    <>
      <Field label="Vendedor"><SelectBusca value={m.vend} onChange={(e) => { m.setVend(e.target.value); m.setEscolhidos([]); }} placeholder="Selecione o vendedor" options={vendedores} disabled={!!rota} aria-label="Vendedor da rota" data-testid="rota-vendedor" /></Field>
      <Field label="Dia"><Input type="date" value={m.dia} onChange={(e) => m.setDia(e.target.value)} disabled={!!rota} aria-label="Dia da rota" data-testid="rota-dia" /></Field>
      <Field label="Nome (opcional)"><Input value={m.nome} onChange={(e) => m.setNome(e.target.value)} maxLength={80} placeholder="Ex.: Centro e Sul" aria-label="Nome da rota" /></Field>
      {!rota && (
        <label className="rv-rep"><input type="checkbox" checked={m.repetir} onChange={(e) => m.setRepetir(e.target.checked)} data-testid="rota-repetir" /> Repetir toda semana{m.repetir && <><Input kind="inteiro" value={String(m.semanas)} onChange={(e) => m.setSemanasTexto(e.target.value)} aria-label="Semanas a repetir" style={{ width: larguraSemanas }} /> semanas</>}</label>
      )}
    </>
  );
}

export function BuscaDaCarteira({ m, bairros }: { m: Montagem; bairros: string[] }) {
  return (
    <>
      <ComMicrofone aoTexto={m.setQ}>
        <Input value={m.q} onChange={(e) => m.setQ(e.target.value)} placeholder="Buscar cliente" aria-label="Buscar cliente da carteira" data-testid="rota-busca" />
      </ComMicrofone>
      <Select value={m.bairro} onChange={(e) => m.setBairro(e.target.value)} placeholder="Todos os bairros" options={bairros.map((b) => ({ value: b, label: b }))} aria-label="Bairro" />
    </>
  );
}

export function FiltrosDaCarteira({ m }: { m: Montagem }) {
  return (
    <>
      <button type="button" className={`chip ${m.semCompra ? "on" : ""}`} aria-pressed={m.semCompra} onClick={() => m.setSemCompra(!m.semCompra)}>Sem compra há 30 dias</button>
      <button type="button" className={`chip ${m.risco ? "on" : ""}`} aria-pressed={m.risco} onClick={() => m.setRisco(!m.risco)}>Em risco</button>
    </>
  );
}

export function ClientesDaCarteira({ m, consulta }: { m: Montagem; consulta: Clientes }) {
  return (
    <CorpoDaLista
      q={consulta}
      oque="os clientes"
      vazio={(consulta.data?.items.length ?? 0) === 0 ? <p className="muted">Nenhum cliente com estes filtros.</p> : null}
    >
      <div className="rv-sel" data-testid="rota-clientes">
        {(consulta.data?.items ?? []).map((c) => (
          <label key={c.id}>
            <input type="checkbox" checked={m.marcados.has(c.id)} onChange={() => m.alternar(c)} aria-label={`Incluir ${c.nome}`} />
            <b>{c.nome}</b>
            <small>{[c.bairro, c.dias_sem_compra != null ? `última compra há ${c.dias_sem_compra} ${plural(c.dias_sem_compra, "dia", "dias")}` : "nunca comprou", c.em_risco ? "em risco" : "", c.ancora_origem ? "" : "sem ponto no mapa"].filter(Boolean).join(" · ")}</small>
          </label>
        ))}
      </div>
    </CorpoDaLista>
  );
}

export function AcoesDaOrdem({ m, classe }: { m: Montagem; classe?: string }) {
  return (
    <>
      <Button className={classe} carregando={m.sugerir.isPending || m.localizando} disabled={m.escolhidos.length < 2} onClick={() => m.sugerir.mutate()} data-testid="rota-sugerir"><Sparkle className="ic" aria-hidden="true" />Sugerir a melhor ordem</Button>
      {m.semPonto.length > 0 && <Button className={classe} carregando={m.localizando} onClick={() => void m.localizar()} data-testid="rota-localizar"><MapPin className="ic" aria-hidden="true" />Localizar no mapa ({m.semPonto.length})</Button>}
    </>
  );
}

export function OrdemDaVisita({ m, cfg }: { m: Montagem; cfg: ConfigRotas }) {
  const pinos: PinoMapa[] = m.escolhidos.filter((c) => c.lat != null && c.lng != null).map((c) => ({ id: c.id, lat: c.lat!, lng: c.lng!, rotulo: String(m.escolhidos.indexOf(c) + 1), titulo: c.nome }));
  return (
    <>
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
    </>
  );
}

export function CamposDosAjustes({ a }: { a: ReturnType<typeof useAjustesRotas> }) {
  return (
    <>
      <Field label="Raio do check-in (m)" hint="Dentro do raio, a visita é aceita sem contestação. Cada cliente pode ter raio próprio, no ponto dele no mapa."><Input kind="inteiro" value={a.raio} onChange={(e) => a.setRaio(digits(e.target.value))} data-testid="ajustes-raio" /></Field>
      <Field label="Precisão máxima do GPS (m)" hint="Com precisão inferior a este valor, a visita é contestada."><Input kind="inteiro" value={a.prec} onChange={(e) => a.setPrec(digits(e.target.value))} data-testid="ajustes-precisao" /></Field>
      <Field label="Visita curta (minutos)" hint="Visita com intervalo entre check-in e check-out inferior a este é marcada como «curta» para o supervisor. Apenas avisa, sem bloquear."><Input kind="inteiro" value={a.curta} onChange={(e) => a.setCurta(digits(e.target.value))} data-testid="ajustes-curta" /></Field>
      <Field label="Itens de conferência da visita" hint="Um item por linha (até 8)."><textarea className="in" rows={4} value={a.lista} onChange={(e) => a.setLista(e.target.value)} data-testid="ajustes-checklist" /></Field>
      <p className="muted">Privacidade: apenas o ponto do check-in do vendedor é armazenado, por 12 meses. O trajeto nunca é registrado.</p>
    </>
  );
}
