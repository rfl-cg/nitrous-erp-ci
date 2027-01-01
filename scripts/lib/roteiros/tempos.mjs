// Regra `tempos` do corredor de roteiros (TEST-88): o limite de tempo de cada teste (`test.setTimeout`) vem de `TEMPO` (e2e/tests/helpers/tempos.ts),
// que multiplica tudo por `E2E_TEMPO_FATOR` (padrão 1) para a máquina lenta. Eram 280 `test.setTimeout(<número>)` em 218 specs, quase sempre os mesmos 5 valores
// (180_000 ×72, 240_000 ×64, 120_000 ×63, 300_000 ×33, 150_000 ×23); subir o limite pedia centenas de edições e o número escondia o que o teste faz de pesado.
// Reprova, fora do dono (comentário não conta), `test.setTimeout(...)` (ou `testInfo.setTimeout`/`info.setTimeout`) com um número escrito no argumento:
// `test.setTimeout(180_000)`, `test.setTimeout(20 * 60_000)`, `test.setTimeout(Date.now() - inicio + 180_000)`.
// Passa o argumento que só usa `TEMPO` (`TEMPO.fluxoLongo`, `2 * TEMPO.fluxoLongo`, `Date.now() - inicio + TEMPO.fluxoLongo`, `TEMPO.outro(90_000)`);
// o número dentro de `TEMPO.outro(...)` é o valor raro, já multiplicado pelo fator. `test.slow()` e o `timeout` de `expect`/`toPass`/`waitFor` não entram.
// Exceção: `// roteiro:tempos:ok motivo` na linha ou na de cima, para o limite que não deve seguir o fator.
import { tira } from "../varredor.mjs";

export const nome = "tempos";
export const liberacao = /\/\/\s*roteiro:tempos:ok[ \t]+\S/;
export const donos = ["e2e/tests/helpers/tempos.ts"];
export const orientacao = "Use `test.setTimeout(TEMPO.fluxo | medio | fluxoLongo | fluxoMuitoLongo | varredura)` de ./helpers/tempos, ou `TEMPO.outro(ms)` para o valor raro; o fator E2E_TEMPO_FATOR mora lá.";

const CHAMADA = /\b(?:test|testInfo|info)\.setTimeout\(/g;
const DO_TEMPO = /(?:\b\d[\d_.]*\s*\*\s*)?\bTEMPO\.\w+(?:\([^()]*\))?(?:\s*\*\s*\d[\d_.]*\b)?/g; // `2 * TEMPO.x` e `TEMPO.x * 2` só mudam a escala
const NUMERO = /(?<![\w.])\d[\d_]*(?:\.\d+)?\b/;

/** Achados: o `setTimeout` do teste com um número escrito no argumento (uma vez por chamada): [{ linha, trecho }]. */
export function analisar(fonte) {
  const orig = fonte.split("\n");
  const limpo = tira(fonte);
  const achados = [];
  for (const m of limpo.matchAll(CHAMADA)) {
    let fundo = 1;
    let i = m.index + m[0].length;
    const ini = i;
    while (i < limpo.length && fundo > 0) {
      if (limpo[i] === "(") fundo++;
      else if (limpo[i] === ")") fundo--;
      i++;
    }
    const argumento = limpo.slice(ini, i - 1).replace(DO_TEMPO, " ");
    if (!NUMERO.test(argumento)) continue;
    const linha = limpo.slice(0, m.index).split("\n").length;
    achados.push({ linha, trecho: orig[linha - 1].trim().slice(0, 140) });
  }
  return achados;
}
