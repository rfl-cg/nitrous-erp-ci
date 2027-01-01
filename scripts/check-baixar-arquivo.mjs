#!/usr/bin/env node
// Guarda do DUP-202 (seguimento do DUP-192): baixar um arquivo da API (`api.download` / `apiEmpresa.download`) e salvá-lo é coisa do
// gancho `useBaixarArquivo` (apps/web/src/ui/useBaixarArquivo.ts): ele ignora o segundo clique, avisa «Preparando o arquivo…» e mostra o erro.
// Regra: `api.download(` e `apiEmpresa.download(` (mesmo com a quebra de linha entre o nome e o `.download`) só em `ui/useBaixarArquivo.ts`
// e em `apps/web/src/lib/` (leituras de imagem). Em qualquer outro arquivo reprova, a menos que haja `// baixar:ok <motivo>` na linha ou na
// de cima, ou que o arquivo esteja no teto de scripts/check-baixar-arquivo.teto.json (arquivo -> { max, motivo }): os formatos que o gancho
// não cobre (abrir em aba, compartilhar, exibir). O teto só desce.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const PASTA = "apps/web/src";
const PADRAO = /(?<![\w.$])(?:apiEmpresa|api)\s*\??\.\s*download\s*\(/g;
const LIBERADO = /baixar:ok\s+\S/;
const LIBERADO_ACIMA = /^\s*\/\/.*baixar:ok\s+\S/;
const norm = (caminho) => caminho.replaceAll("\\", "/");
const livre = (caminho) => /(^|\/)apps\/web\/src\/ui\/useBaixarArquivo\.ts$/.test(norm(caminho)) || /(^|\/)apps\/web\/src\/lib\//.test(norm(caminho));

/** Apaga o miolo de textos entre aspas, no mesmo tamanho: `"api.download("` não é uma chamada. Crases ficam: têm código dentro de `${}`. */
const semTextos = (src) => src
  .replace(/"(?:[^"\\\n]|\\.)*"/g, (m) => `"${" ".repeat(m.length - 2)}"`)
  .replace(/'(?:[^'\\\n]|\\.)*'/g, (m) => `'${" ".repeat(m.length - 2)}'`);

/** Chamadas a `api.download(`/`apiEmpresa.download(` sem `// baixar:ok <motivo>` (na linha ou na de cima): [{ linha, trecho }]. */
export function analisar(fonte, caminho = "apps/web/src/pages/x.tsx") {
  if (livre(caminho)) return [];
  const codigo = semTextos(tira(fonte));
  const orig = fonte.split("\n");
  const achados = [];
  for (const m of codigo.matchAll(PADRAO)) {
    const i = codigo.slice(0, m.index).split("\n").length - 1;
    if (LIBERADO.test(orig[i]) || (i > 0 && LIBERADO_ACIMA.test(orig[i - 1]))) continue;
    achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
  }
  return achados;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const teto = lerTeto(join(raiz, "scripts", "check-baixar-arquivo.teto.json"));
  const uso = {};
  for (const arq of arquivosDe(join(raiz, PASTA), { excluir: /\.d\.ts$/ })) {
    const rel = norm(relative(raiz, arq));
    const a = analisar(readFileSync(arq, "utf8"), rel);
    if (a.length) uso[rel] = a.map((x) => `${rel}:${x.linha} ${x.trecho}`);
  }
  const resultado = compararComTeto(uso, teto, {
    novo: (arq, l) => `${arq}: ${l.length} download(s) à mão. Use useBaixarArquivo (apps/web/src/ui/useBaixarArquivo.ts) ou comente "// baixar:ok <motivo>".\n  ${l.join("\n  ")}`,
    acima: (arq, l, max) => `${arq}: ${l.length} download(s) à mão, o teto é ${max}. Use useBaixarArquivo.\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: usa ${l.length}, o teto é ${max}; baixe o teto em scripts/check-baixar-arquivo.teto.json.`,
    sumiu: (arq) => `${arq}: sem downloads à mão; tire do teto em scripts/check-baixar-arquivo.teto.json.`,
  });
  if (imprimir(resultado)) process.exit(1);
  console.log("check-baixar-arquivo: ok (todo download da API passa pelo useBaixarArquivo, fora o teto)");
}
