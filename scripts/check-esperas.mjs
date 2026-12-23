#!/usr/bin/env node
// Guarda QUAL-03 e TEST-35: espera fixa (`page.waitForTimeout`) é lenta na máquina boa e frágil na carregada. Esperar a rede «ociosa»
// (`waitForLoadState("networkidle")`) também: ele passa antes da hora ou estoura numa tela que busca de novo, e o Playwright o desaconselha.
// `waitForLoadState("load"|"domcontentloaded")` seguido de `.catch(` esconde o estouro. Esses dois têm teto zero e não entram no teto.
// Use `expect(...).toBeVisible()/toHaveCount()`, `expect.poll`, `waitForResponse`, `recarregarAte` ou `assentar`
// (e2e/tests/helpers/esperas.ts). Só passa o que está no teto de scripts/check-esperas.teto.json: arquivo -> {max, motivo}.
// Falha se um arquivo passa do teto ou se aparece espera num arquivo fora da lista. O teto só desce:
// quando um arquivo ficar abaixo do teto, o guarda avisa para baixar o número. `networkidle` e `.catch` mudo não têm teto: sempre reprovam.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

/**
 * Esperas que o guarda acusa na fonte: [{ linha, tipo, trecho }]. `tipo`:
 * - `"fixa"`: `.waitForTimeout(` em código (a chamada pode quebrar a linha entre o ponto e o parêntese; a linha contada é a do
 *   `waitForTimeout`). Entra no teto.
 * - `"networkidle"`: `.waitForLoadState("networkidle")` (com ou sem opções). Teto zero.
 * - `"catch-mudo"`: `.waitForLoadState()`, `("load")` ou `("domcontentloaded")` seguido de `.catch(`: engole o estouro. Teto zero.
 * Comentário e texto entre aspas não contam.
 */
export function analisar(fonte) {
  const orig = fonte.split("\n");
  const sem = tira(fonte);
  // Texto entre aspas fica como está em `tira`; some com o conteúdo para `"waitForTimeout("` não contar.
  const codigo = sem.replace(/(["'`])(?:\\.|(?!\1)[^\\\n])*\1/g, (m) => m[0] + " ".repeat(m.length - 2) + m[m.length - 1]);
  const achados = [];
  const vistas = new Set();
  const acha = (indice, tipo) => {
    const linha = codigo.slice(0, indice).split("\n").length;
    if (vistas.has(`${tipo}:${linha}`)) return;
    vistas.add(`${tipo}:${linha}`);
    achados.push({ linha, tipo, trecho: orig[linha - 1].trim().slice(0, 140) });
  };
  for (const m of codigo.matchAll(/\.\s*waitForTimeout\s*\(/g)) acha(m.index, "fixa");
  // O argumento está em branco em `codigo`; o valor de verdade vem de `sem` (mesmas posições).
  for (const m of codigo.matchAll(/\.\s*waitForLoadState\s*\(\s*/g)) {
    const ini = m.index + m[0].length;
    const q = sem[ini];
    let valor = "load"; // sem argumento, o Playwright espera «load»
    let fim = ini;
    if (q === '"' || q === "'" || q === "`") {
      fim = sem.indexOf(q, ini + 1) + 1;
      valor = sem.slice(ini + 1, fim - 1);
    } else if (sem[ini] !== ")") continue; // argumento que não é texto literal (variável): fora do alcance
    if (valor === "networkidle") acha(m.index, "networkidle");
    else if (/^\s*(?:,[^)]*)?\)\s*\.\s*catch\s*\(/.test(codigo.slice(fim))) acha(m.index, "catch-mudo");
  }
  return achados.sort((a, b) => a.linha - b.linha);
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const pastaE2E = join(raiz, "e2e", "tests");
  const teto = lerTeto(join(raiz, "scripts", "check-esperas.teto.json"));

  const uso = {};
  const proibidas = []; // networkidle e .catch mudo: teto zero, sem lista
  for (const arq of arquivosDe(pastaE2E, { extensoes: /\.(ts|tsx|mjs|js)$/ })) {
    const achados = analisar(readFileSync(arq, "utf8"));
    const fixas = achados.filter((a) => a.tipo === "fixa");
    if (fixas.length) uso[relative(raiz, arq)] = fixas.map((a) => `${a.linha}: ${a.trecho}`);
    for (const a of achados) {
      if (a.tipo === "networkidle") proibidas.push(`${relative(raiz, arq)}:${a.linha}: \`networkidle\` espera a rede ociosa, não o que a tela mostra. Espere por um elemento (expect/poll/waitForResponse) ou use assentar/semEsqueleto/painelPronto (helpers/esperas.ts). ${a.trecho}`);
      else if (a.tipo === "catch-mudo") proibidas.push(`${relative(raiz, arq)}:${a.linha}: \`.catch\` depois de waitForLoadState engole o estouro. Espere pelo que a tela mostra, sem \`.catch\`. ${a.trecho}`);
    }
  }

  const resultado = compararComTeto(uso, teto, {
    novo: (arq, l) => `${arq}: ${l.length} espera(s) fixa(s) nova(s). Espere pela condição (expect/poll/waitForResponse ou helpers/esperas.ts); só entra no teto com motivo.`,
    acima: (arq, l, max) => `${arq}: ${l.length} espera(s) fixa(s), o teto é ${max}. Espere pela condição em vez de somar uma espera fixa.`,
    abaixo: (arq, l, max) => `${arq}: usa ${l.length}, o teto é ${max}; baixe o teto em scripts/check-esperas.teto.json.`,
    sumiu: (arq) => `${arq}: sem espera fixa; tire do teto em scripts/check-esperas.teto.json.`,
  });
  resultado.erros.push(...proibidas);
  if (imprimir(resultado)) process.exit(1);
  console.log(`check-esperas: ok (${Object.values(uso).reduce((a, b) => a + b.length, 0)} espera(s) fixa(s), todas justificadas no teto)`);
}
