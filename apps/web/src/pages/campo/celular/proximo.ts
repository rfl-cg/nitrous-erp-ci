// O botão do rodapé do catálogo e da folha do pedido no celular (CEL-05): o próximo passo que falta.
import type { useCarrinho } from "../carrinho";

export type Proximo = { rotulo: string; to: "/campo" | "/campo/pedido" | "/campo/revisar" };

export function proximoPasso(c: Pick<ReturnType<typeof useCarrinho>, "itens" | "cliente" | "pagamento">): Proximo {
  if (!c.itens) return { rotulo: "Adicionar produtos", to: "/campo" };
  if (!c.cliente) return { rotulo: "Selecionar cliente", to: "/campo/pedido" };
  if (!c.pagamento?.confirmado) return { rotulo: "Selecionar pagamento", to: "/campo/pedido" };
  return { rotulo: "Revisar pedido", to: "/campo/revisar" };
}

export const contagemDeItens = (n: number) => `${n} ${n === 1 ? "item" : "itens"}`;
