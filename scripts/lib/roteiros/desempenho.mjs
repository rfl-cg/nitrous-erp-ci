// Regra `desempenho` do corredor de roteiros (TEST-81): o estrangulamento de CPU e a medição da rolagem em celular fraco moram em e2e/tests/helpers/desempenho.ts
// (`limitarDispositivo`, `liberarDispositivo`, `medirRolagem`). Eram 2 specs (mobile-desempenho e mobile-campo-desempenho) com as mesmas linhas de CDP (CPU 4×, rede de 1,6 Mbps / 150 ms)
// e a mesma rolagem com o observador de `longtask`, escritas em duas formatações; os dois só rodam com E2E_PERF=1, então uma divergência ficaria sem teste na CI.
// Reprova, fora do dono, `Emulation.setCPUThrottlingRate` e o observador de tarefas longas (`type: "longtask"`; comentário não conta).
// Não reprova: `getEntriesByType("longtask")` nem `entryTypes: [..., "longtask"]` (diagnóstico de outra medida) nem os limites (`META`), que ficam em cada spec.
// Exceção: `// roteiro:desempenho:ok motivo` na linha ou na de cima, onde o spec mede **outra coisa** com o mesmo instrumento.
import { tira } from "../varredor.mjs";

export const nome = "desempenho";
export const liberacao = /\/\/\s*roteiro:desempenho:ok[ \t]+\S/;
export const donos = ["e2e/tests/helpers/desempenho.ts"];
export const orientacao = "Use `import { limitarDispositivo, liberarDispositivo, medirRolagem } from \"./helpers/desempenho\"`; a limitação de CPU e a medição de tarefas longas na rolagem só moram lá.";

const ESTRANGULAR = /Emulation\s*\.\s*setCPUThrottlingRate/;
const TAREFA_LONGA = /\btype\s*:\s*["'`]longtask["'`]/;

/** Achados: o estrangulamento de CPU ou o observador de `longtask` à mão (uma vez por linha): [{ linha, trecho }]. */
export function analisar(fonte) {
  const orig = fonte.split("\n");
  const achados = [];
  tira(fonte).split("\n").forEach((l, i) => {
    if (ESTRANGULAR.test(l) || TAREFA_LONGA.test(l)) achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
  });
  return achados;
}
