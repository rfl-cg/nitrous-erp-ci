// PERM-19: ação perigosa pede confirmação. O cliente da API (`onConfirmacao`) cai aqui quando o servidor responde 403
// «confirmacao-necessaria»; a fila guarda os pedidos e o Shell mostra UMA janela por vez (shell/ConfirmacaoReforcada.tsx, a mesma
// janela da reconfirmação de identidade). Resolve com a prova (`nsp_…`) que repete a requisição, ou null se a pessoa desistir.
import type { Problem } from "@nitrous/api-client";
import { criarArmazem } from "./store-externo";

export type PedidoConfirmacao = { problema: Problem; resolver: (prova: string | null) => void };

/** A fila de pedidos; o primeiro é o que está na tela. */
export const filaConfirmacao = criarArmazem<PedidoConfirmacao[]>([]);

export function pedirConfirmacao(problema: Problem): Promise<string | null> {
  // sem desafio_id não há o que provar: deixa o erro original seguir
  if (!problema.desafio_id) return Promise.resolve(null);
  return new Promise((resolver) => {
    filaConfirmacao.definir((f) => [...f, { problema, resolver }]);
  });
}

/** Fecha o primeiro pedido da fila (com a prova, ou null se a pessoa desistiu). */
export function concluirConfirmacao(prova: string | null) {
  const [primeiro, ...resto] = filaConfirmacao.obter();
  if (!primeiro) return;
  filaConfirmacao.definir(resto);
  primeiro.resolver(prova);
}
