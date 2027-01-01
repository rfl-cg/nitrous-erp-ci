// Os itens do pedido no celular (CEL-05): a mesma linha de produto do pedido de sempre, com «Desfazer» ao remover.
import { brl } from "../../../lib/format";
import { virgula } from "../../../lib/numeros";
import { useToast } from "../../../ui/ui";
import { useCarrinho } from "../carrinho";
import { LinhaPedido } from "../Pedido";
import { useRegrasCampo } from "../regras";

export function LinhasDoPedido() {
  const c = useCarrinho();
  const regras = useRegrasCampo();
  const toast = useToast();
  const teto = regras.descontoMax;
  const remover = (item: string, variacao: string) => {
    const desfazer = c.remover(item, variacao);
    toast("Item removido", "ok", { rotulo: "Desfazer", aoTocar: desfazer });
  };
  return (
    <>
      <ul className="cp-linhas lp-lista" aria-label="Linhas do pedido">
        {c.linhas.map((l) => (
          <LinhaPedido
            key={l.item_id + l.variacao}
            l={l}
            teto={teto}
            onQtd={(q) => (q <= 0 ? remover(l.item_id, l.variacao) : c.mudarQtd(l.item_id, l.variacao, q))}
            onDesc={(v) => c.mudarLinha(l.item_id, l.variacao, { desconto: v, desconto_tipo: "percentual" })}
            onRemover={() => remover(l.item_id, l.variacao)}
          />
        ))}
      </ul>
      {teto !== null && (
        <p className="cp-nota">
          Teto de desconto do seu perfil: {virgula(String(teto))}%.{" "}
          {regras.saldoFlex !== null ? `Acima disso, o desconto é debitado do seu saldo flex (${brl(regras.saldoFlex)} na última sincronização; o sistema confere no envio); sem saldo, apenas com o código do gerente.` : "Acima disso, apenas com o código do gerente."}
        </p>
      )}
    </>
  );
}
