// «Vender» a partir do cadastro do cliente (CEL-04): o cliente vai para o pedido do aparelho (também sem sinal) e o catálogo abre.
// É um componente porque o pedido do aparelho só é lido para quem pode vender; sem permissão, o botão não existe.
import type { ReactNode } from "react";
import { session, useCan } from "../../lib/session";
import { PERM_CAMPO } from "../../shell/modo-campo";
import { useLevarAoPedido } from "./repetir";

export type Vender = { vender: (cliente: { id: string; nome: string }) => void; ocupado: boolean } | null;

type Props = { children: (v: Vender) => ReactNode };

export function ComVender({ children }: Props) {
  const can = useCan();
  return can(PERM_CAMPO) && !session.suporte ? <NoAparelho>{children}</NoAparelho> : <>{children(null)}</>;
}

function NoAparelho({ children }: Props) {
  const { vender, ocupado } = useLevarAoPedido();
  return <>{children({ vender: (c) => void vender(c), ocupado })}</>;
}
