#!/usr/bin/env node
// Guarda do DUP-34/DUP-34b: URL local de Blob (`URL.createObjectURL`) vaza se não for revogada (JSX, useMemo, variável ou useState vazam igual).
// Regra única: `createObjectURL(` só em arquivo `.ts` diretamente em `apps/web/src/lib/` (subpastas não) (helpers como `useUrlLocal` e o download por âncora, que revogam).
// Em qualquer outro arquivo exige o comentário `// blob-url:ok <motivo>` numa linha só de comentário logo acima (ou na mesma linha). Use `useUrlLocal` / `useImagemProtegida` (apps/web/src/lib/imagem.ts).
// Sobra o teto de scripts/check-blob-url.teto.json (arquivo -> { max, motivo }) para casos que o comentário não resolva. O teto só desce.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const PASTAS = ["apps/web/src", "apps/console/src"];
const PADRAO = /\bcreateObjectURL\s*\(/;
const LIBERADO = /blob-url:ok\s+\S/;
const LIBERADO_ACIMA = /^\s*\/\/.*blob-url:ok\s+\S/;
const ehLib = (caminho) => /(^|\/)apps\/web\/src\/lib\/[^/]+\.ts$/.test(caminho.replaceAll("\\", "/"));

/** Linhas com `createObjectURL(` sem `// blob-url:ok <motivo>` (na linha ou na de cima): [{ linha, trecho }]. `.ts` em `apps/web/src/lib/` é liberado. */
export function analisar(fonte, caminho = "apps/web/src/x.tsx") {
  if (ehLib(caminho)) return [];
  const linhas = tira(fonte).split("\n");
  const orig = fonte.split("\n");
  const achados = [];
  linhas.forEach((l, i) => {
    if (!PADRAO.test(l)) return;
    if (LIBERADO.test(orig[i]) || (i > 0 && LIBERADO_ACIMA.test(orig[i - 1]))) return;
    achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
  });
  return achados;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const teto = lerTeto(join(raiz, "scripts", "check-blob-url.teto.json"));
  const uso = {};
  for (const pasta of PASTAS) {
    let lista;
    try { lista = [...arquivosDe(join(raiz, pasta), { excluir: /\.d\.ts$/ })]; } catch { continue; }
    for (const arq of lista) {
      const rel = relative(raiz, arq);
      const a = analisar(readFileSync(arq, "utf8"), rel);
      if (a.length) uso[rel] = a.map((x) => `${rel}:${x.linha} ${x.trecho}`);
    }
  }
  const resultado = compararComTeto(uso, teto, {
    novo: (arq, l) => `${arq}: ${l.length} URL(s) de Blob sem revogar. Use useUrlLocal (apps/web/src/lib/imagem.ts) ou comente "// blob-url:ok <motivo>".\n  ${l.join("\n  ")}`,
    acima: (arq, l, max) => `${arq}: ${l.length} uso(s), o teto é ${max}. Use useUrlLocal.\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: usa ${l.length}, o teto é ${max}; baixe o teto em scripts/check-blob-url.teto.json.`,
    sumiu: (arq) => `${arq}: sem usos; tire do teto em scripts/check-blob-url.teto.json.`,
  });
  if (imprimir(resultado)) process.exit(1);
  console.log("check-blob-url: ok (toda URL de Blob é do lib/ ou tem // blob-url:ok)");
}
