// O corpo da leitura de contagem sem sinal (LX-08) e as contas puras em cima dos itens da fila. Sem React, sem IndexedDB e sem `session`, para carregar no
// Node (teste de unidade, TEST-94). Saíram de `contagem-fila.ts` sem mudar nada; `contagem-fila.ts` as reexporta, então nenhum import de fora mudou.
import type { ItemFila } from "../../lib/offline/fila";

/** O corpo da leitura que o servidor recebe, mais o que a tela do aparelho mostra enquanto ela espera (campos com `_` não sobem). */
export type CorpoLeitura = {
  contagem_id: string;
  item_id: string;
  quantidade: string;
  modo: "somar" | "substituir";
  chave: string;
  lida_em: string;
  _nome: string;
  _qtd_tela: string;
};

export const ehContagem = (i: ItemFila) => i.tipo === "contagem";
export const doContagem = (itens: ItemFila[], contagemId: string) => itens.filter((i) => ehContagem(i) && (i.corpo as CorpoLeitura).contagem_id === contagemId);

/** O corpo que vai para a API: sem os campos só de tela e com a hora do envio no relógio do aparelho. */
export function corpoDeEnvio(c: CorpoLeitura, enviadoEm: Date = new Date()) {
  return { item_id: c.item_id, quantidade: c.quantidade, modo: c.modo, chave: c.chave, lida_em: c.lida_em, enviado_em: enviadoEm.toISOString() };
}
