// O fecho da venda no Modo vendedor: a folha «Pedido assinado» (VU-04, prévia aprovada `vendas-campo-preview.html`) e o cartão
// «Pedido enviado» (VU-12). Os dois só mostram o que o aparelho já tem (o rascunho e a rota baixada); quem envia é a lista.
import { Check, CloudSlash, ClockCountdown, NavigationArrow, PaperPlaneTilt, Plus, ShareNetwork, WarningCircle } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { useEffect, useRef, type RefObject } from "react";
import type { Schemas } from "@nitrous/api-client";
import { brl, plural } from "../../lib/format";
import { escopoDe } from "../../lib/offline/armazem";
import { useEnvioSuspenso } from "../../lib/offline/envio";
import { useCan, useMe } from "../../lib/session";
import { Sheet } from "../../ui/ui";
import type { RascunhoCampo } from "./carrinho";
import { useMandarCopia } from "./copia-cliente";
import { totalDe } from "./guardados";
import { proximaParada } from "./hoje-regras";
import { linkNavegar, useRotaCampo } from "./rota-local";
import "./rota.css";
import "./fecho.css";

const NovoPedido = ({ testid }: { testid: string }) => (
  <Link to="/campo/pedido" className="btn" data-testid={testid}><Plus className="ic" />Novo pedido</Link>
);

/** Assinar guarda o pedido; falta enviar. Nada sai sem o toque: fechar a folha (ou o app) deixa o pedido assinado na lista. */
export function FolhaAssinado({ r, online, enviando, onEnviar, onFechar }: { r: RascunhoCampo | undefined; online: boolean; enviando: boolean; onEnviar: (r: RascunhoCampo) => Promise<unknown>; onFechar: () => void }) {
  if (!r) return <Sheet open={false} onClose={onFechar} title="Pedido assinado">{null}</Sheet>;
  const comLocal = r.assinatura?.lat != null;
  return (
    <Sheet
      open
      onClose={onFechar}
      title="Pedido assinado"
      footer={
        <div className="rt-fim-acoes">
          <button type="button" className="btn primary" disabled={enviando} onClick={() => void onEnviar(r)} data-testid="campo-assinado-enviar">
            {online ? <PaperPlaneTilt className="ic" /> : <ClockCountdown className="ic" />}
            {enviando ? "Enviando…" : online ? "Enviar agora" : "Colocar na fila"}
          </button>
          <div className="cp-fecho-2">
            <button type="button" className="btn" onClick={onFechar} data-testid="campo-assinado-guardar">Manter salvo</button>
            <NovoPedido testid="campo-assinado-novo" />
          </div>
        </div>
      }
    >
      <div className="rt-fim" data-testid="campo-assinado-folha">
        <span className="rt-fim-ok" aria-hidden="true"><Check className="ic" weight="bold" /></span>
        <b className="rt-fim-nome">{r.cliente?.nome}</b>
        <span className="cp-fecho-l">{r.linhas.length} {plural(r.linhas.length, "item", "itens")} · <b className="num">{brl(totalDe(r))}</b></span>
        <span className="cp-fecho-selos">
          <span className="cp-rasc-selo ok">Assinado</span>
          <span className={`cp-rasc-selo ${comLocal ? "ok" : ""}`}>{comLocal ? "Localização registrada" : "Sem localização"}</span>
        </span>
        <span className="cp-fecho-l">Envio ao sistema pendente.</span>
        {!online && <p className="cp-nota"><CloudSlash className="ic" /> Sem conexão: o pedido entra na fila e é enviado automaticamente após a reconexão.</p>}
      </div>
    </Sheet>
  );
}

export type Encerrada = NonNullable<Schemas["PedidoResumo"]["aprovacao_encerrada"]>;

/** sobras-60: a aprovação que acabou sem liberar o pedido como está. O cartão e «No sistema» dizem o mesmo, e nenhum oferece a cópia. */
export const APROVACAO_ENCERRADA: Record<Encerrada, { titulo: string; texto: string }> = {
  recusada: { titulo: "Aprovação recusada", texto: "O escritório não aprovou. Contate o escritório antes de enviar este pedido ao cliente." },
  vencida: { titulo: "Aprovação vencida", texto: "O prazo da aprovação expirou. Solicite nova aprovação ao escritório antes de enviar ao cliente." },
  cancelada: { titulo: "Aprovação cancelada", texto: "O pedido de aprovação foi cancelado. Confirme com o escritório antes de enviar ao cliente." },
};

/** A próxima parada da rota de hoje depois deste cliente, ou o aviso de que não há mais. */
export function ProximaParada({ clienteId, classe, prefixo }: { clienteId: string | undefined; classe: string; prefixo: "campo-card" | "campo-enviado" }) {
  const { data: me } = useMe();
  const can = useCan();
  const rota = useRotaCampo(me && can("rotas.visitar") ? escopoDe(me) : undefined);
  const paradas = rota.hoje?.paradas ?? [];
  const proxima = proximaParada(paradas, clienteId);
  if (!proxima) return paradas.length > 0 ? <p className="cp-nota" data-testid={`${prefixo}-fim-rota`}>Não há mais paradas na rota de hoje.</p> : null;
  const ir = proxima.lat != null && proxima.lng != null ? linkNavegar({ lat: proxima.lat, lng: proxima.lng, nome: proxima.nome }) : null;
  // ícone e texto no mesmo fluxo: com nome comprido a segunda linha não solta o ícone na ponta do botão
  const rotulo = <span className="cp-fecho-prox"><NavigationArrow className="ic" />Próxima parada: {proxima.nome}</span>;
  return ir ? (
    <a className={classe} href={ir} data-testid={`${prefixo}-proxima`}>{rotulo}</a>
  ) : (
    <Link to="/campo/rota" className={classe} data-testid={`${prefixo}-proxima`}>{rotulo}</Link>
  );
}

/**
 * O que vem depois do envio: a próxima parada (a mesma conta de «Visita concluída»), a cópia para o cliente (só no toque) e um novo
 * pedido. Pedido ainda na fila diz que aguarda o envio; recusado ou de volta a rascunho não tem cartão (a lista mostra o que fazer).
 */
export function CartaoEnvio({ r, aguarda, encerrada, focar }: { r: RascunhoCampo | undefined; aguarda?: boolean; encerrada?: Encerrada; focar?: RefObject<string> }) {
  const estado = r?.estado;
  if (!r || (estado !== "enviado" && estado !== "na_fila" && estado !== "enviando")) return null;
  const enviado = estado === "enviado";
  const fim = enviado && encerrada ? APROVACAO_ENCERRADA[encerrada] : undefined;
  return <Cartao r={r} enviado={enviado} aprovacao={enviado && !fim && (aguarda ?? !!r.aguarda_aprovacao)} fim={fim} focar={focar} />;
}

function Cartao({ r, enviado, aprovacao, fim, focar }: { r: RascunhoCampo; enviado: boolean; aprovacao: boolean; fim?: { titulo: string; texto: string }; focar?: RefObject<string> }) {
  const can = useCan();
  const mandarCopia = useMandarCopia();
  const titulo = useRef<HTMLHeadingElement>(null);
  // o foco vai ao cartão uma vez, quando o botão tocado sumiu: o leitor de tela lê o que houve. Trocar de aba não o puxa de volta.
  useEffect(() => {
    if (!focar || focar.current === r.id) return;
    focar.current = r.id;
    titulo.current?.focus();
  }, [focar, r.id]);
  const pronto = enviado && !aprovacao && !fim;
  const suspenso = useEnvioSuspenso();
  return (
    <section className={`cp-fecho ${pronto ? "" : "espera"}`} aria-labelledby="cp-fecho-t" data-testid="campo-card-envio" data-estado={r.estado}>
      <div className="rt-fim">
        <span className="rt-fim-ok" aria-hidden="true">{pronto ? <Check className="ic" weight="bold" /> : fim ? <WarningCircle className="ic" weight="bold" /> : <ClockCountdown className="ic" weight="bold" />}</span>
        <h2 id="cp-fecho-t" className="rt-fim-nome" tabIndex={-1} ref={titulo}>{fim ? fim.titulo : pronto ? "Pedido enviado" : aprovacao ? "Aguardando aprovação" : "Aguardando envio"}</h2>
        <span className="cp-fecho-l">{r.cliente?.nome}</span>
        <span className="cp-fecho-l">{enviado && r.numero ? `${r.documento === "venda" ? "Venda" : "Orçamento"} nº ${r.numero} · ` : ""}<b className="num">{brl(enviado ? (r.total_enviado ?? totalDe(r)) : totalDe(r))}</b></span>
        {aprovacao && <span className="cp-fecho-l">Registrado no sistema; o escritório precisa aprovar antes da conversão em venda.</span>}
        {fim && <span className="cp-fecho-l">{fim.texto}</span>}
        {!enviado && <span className="cp-fecho-l">Na fila deste aparelho; será enviado automaticamente {suspenso ? "quando o acesso for restabelecido" : "após a reconexão"}.</span>}
      </div>
      <div className="rt-fim-acoes">
        <ProximaParada clienteId={r.cliente?.id} classe="btn primary" prefixo="campo-card" />
        <div className="cp-fecho-2">
          {pronto && r.pedido_id && can(r.documento === "venda" ? "vendas.vendas.ver" : "vendas.orcamentos.ver") && (
            <button type="button" className="btn" onClick={() => mandarCopia(r.pedido_id!, r.cliente?.telefone, r.documento)} data-testid="campo-card-copia"><ShareNetwork className="ic" />Enviar cópia</button>
          )}
          <NovoPedido testid="campo-card-novo" />
        </div>
      </div>
    </section>
  );
}
