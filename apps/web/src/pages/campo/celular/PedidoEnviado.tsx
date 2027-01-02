// «Pedido enviado» (CEL-05): a confirmação em tela cheia, sem volta para a revisão, com som, vibração e o visto animado
// (parado com «menos movimento»). O número só existe quando o sistema já recebeu; sem sinal o pedido está na fila.
import { envioSuspenso } from "../../../lib/offline/envio";
import { ClockCountdown, X } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { useEffect, useRef } from "react";
import { brl } from "../../../lib/format";
import { useCan } from "../../../lib/session";
import { sinalDeEnvio } from "../../../lib/sinal-leitura";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { useMandarCopia } from "../copia-cliente";
import { ProximaParada } from "../Fecho";
import { pedirAba, pedirFecho } from "../guardados";
import { contagemDeItens } from "./proximo";
import "./pedido-celular.css";

export type Envio = {
  id: string;
  documento: "orcamento" | "venda";
  cliente: string;
  clienteId: string;
  total: number;
  itens: number;
  condicao: string;
  /** Ausentes quando o pedido ficou na fila. */
  pedidoId?: string;
  numero?: number;
  telefone?: string;
  aviso?: string;
  /** O sistema registrou o pedido e o escritório ainda precisa aprovar: sem cópia ao cliente. */
  aprovacao?: boolean;
};

export function PedidoEnviado({ e }: { e: Envio }) {
  const nav = useNavigate();
  const mandarCopia = useMandarCopia();
  const titulo = useRef<HTMLHeadingElement>(null);
  const tocou = useRef(false);
  const naFila = !e.pedidoId;
  const venda = e.documento === "venda";
  const can = useCan();
  const aprovacao = !!e.aprovacao;
  const enviado = aprovacao ? "Aguardando aprovação" : venda ? "Venda registrada" : "Pedido enviado";
  useEffect(() => {
    if (tocou.current) return;
    tocou.current = true;
    sinalDeEnvio();
    titulo.current?.focus({ preventScroll: true });
  }, []);
  const novo = () => void nav({ to: "/campo" });
  const verPedidos = () => {
    if (!naFila) pedirAba("sistema");
    pedirFecho({ cartao: { id: e.id, aba: naFila ? "rascunhos" : "sistema", focar: true } });
    void nav({ to: "/campo/rascunhos" });
  };
  return (
    <div data-testid="campo-enviado">
      <Tela nome="campo-enviado" topo={<Topo titulo={naFila ? "Pedido na fila" : `${venda ? "Venda" : "Pedido"} ${e.numero ?? ""}`.trim()} subtitulo={e.cliente} acoes={[{ rotulo: "Criar novo pedido", icone: X, aoTocar: novo }]} />}>
        <div className="cc-fim" role="status">
          {aprovacao ? (
            <span className="cc-espera" aria-hidden="true"><ClockCountdown weight="bold" /></span>
          ) : (
            <svg className="cc-sinal" viewBox="0 0 88 88" aria-hidden="true">
              <circle className="cc-anel" cx="44" cy="44" r="40" />
              <circle className="cc-disco" cx="44" cy="44" r="40" />
              <path className="cc-visto" d="M27 45l12 12 23-25" pathLength="1" />
            </svg>
          )}
          <h2 ref={titulo} tabIndex={-1}>{naFila ? "Pedido na fila de envio" : enviado}</h2>
          <p>{naFila ? `Será ${venda ? "registrado como venda" : "enviado"} quando ${envioSuspenso() ? "o acesso for restabelecido" : "a conexão voltar"}.` : aprovacao ? "Registrado no sistema; o escritório precisa aprovar antes da conversão em venda." : `O pedido entrou no sistema como ${venda ? "venda" : "orçamento"}.`}</p>
          {e.aviso && <p className="cc-fim-aviso">{e.aviso}</p>}
        </div>
        <dl className="cc-fim-resumo">
          <div><dt>Cliente</dt><dd>{e.cliente}</dd></div>
          <div><dt>Pagamento</dt><dd>{e.condicao}</dd></div>
          <div><dt>{contagemDeItens(e.itens)}</dt><dd className="num">{brl(e.total)}</dd></div>
        </dl>
        <div className="cc-fim-acoes">
          <ProximaParada clienteId={e.clienteId} classe="btn cel-bt alto" prefixo="campo-enviado" />
          {!naFila && !aprovacao && can(venda ? "vendas.vendas.ver" : "vendas.orcamentos.ver") && (
            <button type="button" className="btn cel-bt alto" onClick={() => mandarCopia(e.pedidoId!, e.telefone, e.documento)} data-testid="campo-enviado-copia">Enviar cópia ao cliente</button>
          )}
          <button type="button" className="btn cel-bt primary alto" onClick={novo} data-testid="campo-enviado-novo">Criar novo pedido</button>
          <button type="button" className="btn ghost" onClick={verPedidos} data-testid="campo-enviado-pedidos">Ver pedidos</button>
        </div>
      </Tela>
    </div>
  );
}
