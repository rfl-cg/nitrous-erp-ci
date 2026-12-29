import { Briefcase, Plus } from "@phosphor-icons/react";
import { useState } from "react";
import { brl } from "../../lib/format";
import { useCan } from "../../lib/session";
import { Empty, Sheet, Spinner } from "../../ui/ui";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { radiosTeclado } from "../../ui/useAbasTeclado";
import { useEtapasOport, useOportunidades, textoProxima, type Oport } from "./crm-oport";
import { OportunidadeFormSheet, useMoverOport } from "./OportSheets";
import "./crm-campo.css";
import "./crm-campo-f3.css";

/** O cartão da oportunidade (celular): título, cliente, valor, próxima ação e as ações de um toque. */
export function CartaoOport({ o, onAbrir, onMover, onGanha }: { o: Oport; onAbrir: () => void; onMover: () => void; onGanha: () => void }) {
  const aberta = o.etapa_tipo === "aberta";
  return (
    <div className="op-card" data-testid="op-cartao" data-etapa={o.etapa_tipo}>
      <div className="op-corpo" role="button" tabIndex={0} onClick={onAbrir} onKeyDown={(e) => (e.key === "Enter" || e.key === " ") && (e.preventDefault(), onAbrir())} aria-label={`Abrir ${o.titulo}`}>
        <b>{o.titulo}</b>
        <span className="cl">{[o.cliente, o.cidade].filter(Boolean).join(" · ")}</span>
        <span className="vv num">{brl(o.valor)}</span>
        {o.etapa_tipo === "perdida" && o.motivo_perda && <span className="op-pill d">{o.motivo_perda}</span>}
        {o.etapa_tipo === "ganha" && o.pedido_numero != null && <span className="cl">Pedido {o.pedido_numero}</span>}
        <span className={`ft ${o.proxima_vencida ? "venc" : ""}`}>{aberta ? textoProxima(o) : o.etapa_tipo === "ganha" ? "Ganha" : "Perdida"}</span>
      </div>
      {aberta && (
        <div className="op-acoes">
          <button type="button" className="btn" onClick={onMover} data-testid="op-mover">Mover para…</button>
          <button type="button" className="btn primary" onClick={onGanha} data-testid="op-ganha">Ganha</button>
        </div>
      )}
    </div>
  );
}

/** Modo vendedor › Oportunidades: as negociações do vendedor por etapa, com «Mover para…» e «Ganha» em um toque. */
export function CampoOportunidades() {
  const can = useCan();
  const etapas = useEtapasOport();
  const lista = useOportunidades();
  const [aba, setAba] = useState("");
  const [novo, setNovo] = useState(false);
  const [editar, setEditar] = useState<Oport | null>(null);
  const [mover, setMover] = useState<Oport | null>(null);
  const es = (etapas.data ?? []).filter((e) => e.ativa);
  const { mover: mudar, nodes } = useMoverOport(es);
  const ativa = es.find((e) => e.id === aba) ?? es[0];
  const itens = (lista.data?.items ?? []).filter((o) => o.etapa_id === ativa?.id);
  const ganha = es.find((e) => e.tipo === "ganha");
  if (!can("rotas.visitar")) return <div className="cp-pg"><Empty icon={<Briefcase className="ic lg" />} title="Sem acesso às oportunidades" text="Solicite ao administrador a liberação de «Fazer a própria rota de visitas» no seu grupo de acesso." /></div>;
  return (
    <div className="cp-pg" data-testid="campo-oportunidades">
      <div className="op-topo">
        <span className="crm-dica">{(lista.data?.items ?? []).filter((o) => o.etapa_tipo === "aberta").length} em aberto</span>
        <button type="button" className="btn primary" onClick={() => setNovo(true)} data-testid="op-nova"><Plus className="ic plus" />Nova oportunidade</button>
      </div>
      {estadoDaLista(etapas, false) === "erro" ? <ErroCarregar q={etapas} oque="as etapas do funil" /> : estadoDaLista(lista, false) === "erro" ? <ErroCarregar q={lista} oque="as oportunidades" /> : etapas.isLoading || lista.isLoading ? <div className="cp-centro"><Spinner /></div> : (
        <>
          <div className="op-abas" role="tablist" aria-label="Etapa">
            {es.map((e) => <button type="button" role="tab" key={e.id} aria-selected={e.id === ativa?.id} onClick={() => setAba(e.id)} data-testid="op-aba">{e.nome}<span className="count">{(lista.data?.items ?? []).filter((o) => o.etapa_id === e.id).length}</span></button>)}
          </div>
          {itens.length === 0 ? <Empty icon={<Briefcase className="ic lg" />} title={`Nenhuma oportunidade em ${ativa?.nome ?? "esta etapa"}`} text={ativa?.tipo === "aberta" ? "Abra uma oportunidade para acompanhar um negócio maior com o cliente." : "As oportunidades fechadas dos últimos 90 dias aparecem aqui."} /> : (
            <div className="op-lista">{itens.map((o) => <CartaoOport key={o.id} o={o} onAbrir={() => o.etapa_tipo === "aberta" && setEditar(o)} onMover={() => setMover(o)} onGanha={() => ganha && mudar(o, ganha.id)} />)}</div>
          )}
        </>
      )}
      <OportunidadeFormSheet aberto={novo || !!editar} onFechar={() => { setNovo(false); setEditar(null); }} editar={editar} />
      <Sheet open={!!mover} onClose={() => setMover(null)} title="Mover para…" footer={<button type="button" className="btn" onClick={() => setMover(null)}>Cancelar</button>}>
        <div className="op-mover" role="radiogroup" aria-label="Etapa de destino" {...radiosTeclado(true)}>
          {es.map((e) => <button type="button" role="radio" aria-checked={e.id === mover?.etapa_id} key={e.id} disabled={e.id === mover?.etapa_id} onClick={() => { const o = mover!; setMover(null); mudar(o, e.id); }} data-testid="op-mover-opcao">{e.nome}{e.tipo === "perdida" ? " (pede o motivo)" : ""}</button>)}
        </div>
      </Sheet>
      {nodes}
    </div>
  );
}
