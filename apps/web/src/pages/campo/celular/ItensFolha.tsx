// «Itens do pedido» (CEL-05): o que o carrinho do topo abre, em qualquer etapa. Itens, avisos do pedido, caminhos para
// começar e o botão do próximo passo.
import { Plus, ShoppingCart, Sparkle, X } from "@phosphor-icons/react";
import { Link, useNavigate } from "@tanstack/react-router";
import { brl } from "../../../lib/format";
import { useCan } from "../../../lib/session";
import { Folha } from "../../../ui/celular/Folha";
import { Empty, useConfirm } from "../../../ui/ui";
import { useCarrinho } from "../carrinho";
import { AvisoRepeticao, ComecoPedido } from "../ComecoPedido";
import { Margem } from "../Margem";
import { Economia } from "../Promo";
import { LinhasDoPedido } from "./LinhasDoPedido";
import { contagemDeItens, proximoPasso } from "./proximo";
import "../pedido.css";
import "./pedido-celular.css";

export default function ItensFolha({ aberta, onFechar }: { aberta: boolean; onFechar: () => void }) {
  const c = useCarrinho();
  const can = useCan();
  const nav = useNavigate();
  const { confirm, node } = useConfirm();
  const r = c.rascunho;
  const temLinhas = c.linhas.length > 0;
  const proximo = proximoPasso(c);
  const descartar = async () => {
    if (!(await confirm("Descartar o pedido?", "O pedido em andamento será excluído deste aparelho.", "Descartar", true))) return;
    c.descartar();
    onFechar();
  };
  const seguir = () => {
    onFechar();
    void nav({ to: proximo.to });
  };
  return (
    <>
      <Folha
        aberta={aberta}
        titulo="Itens do pedido"
        onFechar={onFechar}
        rodape={
          temLinhas ? (
            <div className="cc-folha-pe">
              <p className="cel-rodape-resumo">
                <span>{contagemDeItens(c.itens)}</span>
                <strong data-testid="campo-total">{brl(c.totalFinal)}</strong>
              </p>
              <button type="button" className="btn cel-bt primary alto" onClick={seguir} data-testid="campo-passo-cta">{proximo.rotulo}</button>
            </div>
          ) : undefined
        }
      >
        <div className="cp-pedido cc-itens" data-testid="campo-itens">
          {c.parado && (
            <div className="cp-aviso" role="status" data-testid="campo-parado">
              <b>Pedido sem alterações</b>
              <span>O pedido está salvo, mas sem alterações há mais de 8 horas.</span>
              <div className="cp-aviso-ac">
                <button type="button" className="btn primary" onClick={c.retomar}>Continuar este pedido</button>
                <button type="button" className="btn" onClick={() => void descartar()}>Descartar</button>
              </div>
            </div>
          )}
          {c.cliente && <p className="cp-sub">Cliente: <b>{c.cliente.nome}</b></p>}
          {r?.repeticao && <AvisoRepeticao r={r.repeticao} onEntendi={() => c.definirRepeticao(undefined)} />}
          {c.cliente && temLinhas && (can("rotas.visitar") || can("rotas.ver")) && (
            <Link to="/campo/sugestao" onClick={onFechar} className="sg-ped-link" data-testid="campo-sugestao-link"><Sparkle className="ic" />Sugestão de pedido para {c.cliente.nome}</Link>
          )}
          {temLinhas ? (
            <>
              <LinhasDoPedido />
              <Economia valor={c.economia} />
              <Margem linhas={c.linhas} totalFinal={c.totalFinal} />
              <Link to="/campo" onClick={onFechar} className="cp-mais-prod" data-testid="campo-mais-produtos"><Plus className="ic" />Adicionar mais produtos</Link>
            </>
          ) : c.cliente ? (
            <ComecoPedido cliente={c.cliente} />
          ) : (
            <Empty icon={<ShoppingCart className="ic" />} title="Nenhum item no pedido" text="Toque em + no catálogo para começar." />
          )}
          {r && (
            <button type="button" className="btn ghost danger cp-descartar" onClick={() => void descartar()}>
              <X className="ic" />Descartar pedido
            </button>
          )}
        </div>
      </Folha>
      {node}
    </>
  );
}
