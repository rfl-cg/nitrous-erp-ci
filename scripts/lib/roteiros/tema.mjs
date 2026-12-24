// Regra `tema` do corredor de roteiros (TEST-75): trocar o tema da página mora em e2e/tests/helpers/layout.ts (`aplicarTema(page, tema)`, mais `TEMAS` para o laço).
// Eram 106 pontos em 79 specs escrevendo o `page.evaluate((t) => document.documentElement.setAttribute("data-theme", t), tema)` (ou o `dataset.theme = t`) por conta própria,
// nas duas formas (o resultado no DOM é o mesmo), mais o `= "light"` solto para restaurar o tema no fim: se o app trocasse o atributo (ou o modo de aplicar o tema), eram 65 arquivos a editar.
// Reprova, fora do dono, escrever o tema do `<html>`: `…dataset.theme = x`, `…dataset["theme"] = x` ou `….setAttribute("data-theme", x)` (qualquer aspas; comentário não conta).
// Não reprova: LER o tema (`dataset.theme` sem `=`, `toHaveAttribute("data-theme", …)`) nem o `delete …dataset.theme`.
// Exceção: `// roteiro:tema:ok motivo` na linha ou na de cima, onde o spec não pode usar o atalho (o `addInitScript` que aplica o tema antes da página carregar; o restaurar que também apaga o atributo).
import { tira } from "../varredor.mjs";

export const nome = "tema";
export const liberacao = /\/\/\s*roteiro:tema:ok[ \t]+\S/;
export const donos = ["e2e/tests/helpers/layout.ts"];
export const orientacao = "Use `import { aplicarTema } from \"./helpers/layout\"` (`await aplicarTema(page, tema)`); escrever data-theme no <html> só mora lá.";

const ATRIBUIR = /\.dataset(?:\.theme|\[\s*["']theme["']\s*\])\s*=(?![=>])/;
const ATRIBUTO = /\.setAttribute\(\s*["']data-theme["']/;

/** Achados: a escrita do tema do `<html>` à mão (`dataset.theme =` ou `setAttribute("data-theme", …)`): [{ linha, trecho }] (uma vez por linha). */
export function analisar(fonte) {
  const orig = fonte.split("\n");
  const achados = [];
  tira(fonte).split("\n").forEach((l, i) => {
    if (ATRIBUIR.test(l) || ATRIBUTO.test(l)) achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
  });
  return achados;
}
