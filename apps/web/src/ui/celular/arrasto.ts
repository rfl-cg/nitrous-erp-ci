// A conta do arrasto da Folha do celular: quanto a folha anda com o dedo, a velocidade na hora de soltar e se ela fecha.
// Puro, sem React nem DOM (`apps/web/tests/celular-arrasto.test.mjs`). Os números são os do protótipo aprovado
// (docs/modulos/celular-erp/fluxo-pedido): fecha com mais de 150 px ou mais de 0,5 px/ms; para cima, só 15% do movimento.

export const DISTANCIA_FECHAR = 150;
export const VELOCIDADE_FECHAR = 0.5;
/** Quanto a folha anda para cima (além do lugar dela) a cada pixel do dedo. */
export const RESISTENCIA = 0.15;
/** Só as posições dos últimos milissegundos contam para a velocidade: dedo parado antes de soltar não «arremessa». */
export const JANELA_MS = 100;

export type Amostra = { y: number; t: number };

/** O deslocamento da folha para um movimento de `dy` px do dedo (positivo = para baixo). */
export const deslocamento = (dy: number) => (dy >= 0 ? dy : dy * RESISTENCIA);

/** Velocidade em px/ms (positiva = para baixo) das amostras dentro da janela que termina em `agora`. */
export function velocidade(amostras: readonly Amostra[], agora: number): number {
  const recentes = amostras.filter((a) => agora - a.t <= JANELA_MS);
  if (recentes.length < 2) return 0;
  const primeira = recentes[0];
  const ultima = recentes[recentes.length - 1];
  return ultima.t === primeira.t ? 0 : (ultima.y - primeira.y) / (ultima.t - primeira.t);
}

/** Ao soltar: `dy` é a posição da folha (px abaixo do lugar dela), `v` a velocidade e `altura` a da folha. */
export function deveFechar(dy: number, v: number, altura: number): boolean {
  if (dy <= 0) return false;
  if (v < -0.1) return false; // o dedo voltava para cima: a pessoa desistiu de fechar
  if (v > VELOCIDADE_FECHAR) return true;
  // folha baixa: metade dela já é intenção clara, mesmo sem chegar aos 150 px
  return dy > Math.min(DISTANCIA_FECHAR, altura / 2);
}
