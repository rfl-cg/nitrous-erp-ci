import { intervaloDoMes } from "./datas.ts";

/**
 * Datas dos atalhos «Mês passado» (−1) e «Este mês» (0) dos filtros de comissões (DUP-261). Com `max` («AAAA-MM-DD»),
 * o fim não passa dele: o fechamento só vai até hoje. `hoje` (padrão: hoje em Brasília) existe para o teste.
 */
export function mesComTeto(deslocar: number, max?: string, hoje?: string) {
  const { de, ate } = intervaloDoMes(deslocar, hoje);
  return { de, ate: max && ate > max ? max : ate };
}
