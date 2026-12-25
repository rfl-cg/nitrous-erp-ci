import type { ReactNode } from "react";
import { dataBR } from "../../lib/format";
import "./privacidade.css";

/** Um pedido de titular de dados (LGPD) numa `ul.priv-lista`: o que é, quando foi pedido, o prazo e o que já foi feito. Vale para a ficha do cadastro e para os canais de venda. */
export function ItemPedidoTitular({ titulo, pedidoEm, prazoEm, andamento, testid, children }: { titulo: ReactNode; pedidoEm: string; prazoEm: string; andamento: ReactNode; testid?: string; children?: ReactNode }) {
  return (
    <li data-testid={testid}>
      <b>{titulo}</b>
      <small>
        Pedido em {pedidoEm} · prazo {dataBR(prazoEm)} · {andamento}
      </small>
      {children}
    </li>
  );
}
