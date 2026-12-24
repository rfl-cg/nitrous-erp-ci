// Regra `arquivos` do corredor de roteiros (TEST-71): ler arquivo do repositório num spec ou helper tem um lar só, e2e/tests/helpers/arquivos.ts
// (`caminhoDoRepo`, `lerDoRepo`, `lerBrutoDoRepo`; o download lido do disco é `lerDownload`). Eram três jeitos: `new URL("../../…", import.meta.url)` (certificado.ts e
// cartoes.ts) e `readFileSync("../apps/…")` relativo à pasta onde o Playwright roda (mobile-formularios), que quebra se o comando for dado de outra pasta.
// Reprova, fora do dono, `new URL(` na mesma linha de `import.meta.url`, `readFileSync("../` e o download lido à mão (`.path()` do Download, com o `!` que esconde o `null`;
// pega `readFile(await dl.path())` e também a forma em duas linhas, `const caminho = await dl.path()`). Qualquer aspas; comentário não conta.
// Exceção: `// roteiro:arquivos:ok motivo` na linha ou na de cima.
import { tira } from "../varredor.mjs";

export const nome = "arquivos";
export const liberacao = /\/\/\s*roteiro:arquivos:ok[ \t]+\S/;
export const donos = ["e2e/tests/helpers/arquivos.ts"];
export const orientacao = "Use caminhoDoRepo/lerDoRepo/lerBrutoDoRepo de ./helpers/arquivos (a raiz vem de import.meta.url, não do cwd) e lerDownload(download, codificacao?) para o arquivo baixado (nada de `download.path()` à mão).";

const URL_DO_ARQUIVO = /\bnew\s+URL\s*\(.*\bimport\.meta\.url\b/;
const LEITURA_RELATIVA = /\breadFileSync\s*\(\s*[`"']\.\.\//;
const DOWNLOAD_A_MAO = /\.path\s*\(\s*\)/;

/** Linhas de código (sem comentário) que montam o caminho de um arquivo do repositório ou leem o download à mão: [{ linha, trecho }]. */
export function analisar(fonte) {
  const orig = fonte.split("\n");
  const achados = [];
  tira(fonte).split("\n").forEach((l, i) => {
    if (URL_DO_ARQUIVO.test(l) || LEITURA_RELATIVA.test(l) || DOWNLOAD_A_MAO.test(l)) achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
  });
  return achados;
}
