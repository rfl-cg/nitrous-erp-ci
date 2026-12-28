import { TEMPO_FATOR } from "./ambiente";

// TEST-88: os limites de tempo dos testes (`test.setTimeout`) num lugar só. Antes eram 280 literais copiados em 218 arquivos, sempre os mesmos
// 5 valores (mais alguns raros); subir o limite para uma máquina lenta pedia centenas de edições, e o número escondia o que o teste faz de pesado.
// Com `E2E_TEMPO_FATOR` (lida em ./ambiente, padrão 1) todos os limites são multiplicados de uma vez; com 1 cada valor é o mesmo de antes.
// A regra `tempos` do corredor (scripts/lib/roteiros/tempos.mjs) reprova `test.setTimeout(<número>)` fora deste arquivo.
// Uso: `test.setTimeout(TEMPO.fluxoLongo);` ou, para um valor raro que não é de nenhum grau, `test.setTimeout(TEMPO.outro(90_000));`.

/** O limite em milissegundos, já multiplicado por `E2E_TEMPO_FATOR`. */
function escalar(ms: number): number {
  return Math.round(ms * TEMPO_FATOR);
}

export const TEMPO = {
  /** 120 s: o fluxo de um formulário ou de uma tela com poucas chamadas. */
  fluxo: escalar(120_000),
  /** 150 s: o fluxo com várias etapas ou com espera de e-mail. */
  medio: escalar(150_000),
  /** 180 s: o fluxo longo (várias telas, ou várias larguras e temas). */
  fluxoLongo: escalar(180_000),
  /** 240 s: o fluxo muito longo (várias telas e várias larguras e temas, com a máquina carregada). */
  fluxoMuitoLongo: escalar(240_000),
  /** 300 s: a varredura pesada (canais de venda, listas de 200 linhas, erro de consulta em muitas listas). */
  varredura: escalar(300_000),
  /** O valor raro, que não é de nenhum grau acima (também multiplicado pelo fator): `TEMPO.outro(90_000)`. */
  outro: escalar,
} as const;
