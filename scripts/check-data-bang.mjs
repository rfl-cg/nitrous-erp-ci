#!/usr/bin/env node
// Guarda do UX-53: `q.data!` (a asserção `!` no `.data` de uma consulta) em apps/web/src estoura a tela com «Cannot read properties of
// undefined» quando a consulta ainda carrega ou deu erro. O JSX e o `children` de `ui/CorpoDaLista.tsx` são avaliados a cada render, mesmo
// carregando, então o que lê a consulta precisa aguentar a falta do dado. Escreva uma de três leituras seguras:
//   - `const dados = q.data; if (!dados) return …` no começo do corpo (a constante mantém o estreitamento dentro dos callbacks);
//   - `q.data?.x ?? []` / `(q.data ?? []).map(…)`;
//   - `const cfg = config.data; if (!cfg) return;` antes de um `setState(x => …)` (o TypeScript perde o estreitamento ali).
// - Comentário não conta (o `tira` do varredor); `.test.` fica de fora; `a.data !== b` não é asserção.
// - Se um ponto precisar mesmo do `!`, escreva `// data-bang:ok <motivo>` na linha ou na de cima (sem motivo não vale).
// - Teto por arquivo em scripts/check-data-bang.teto.json (arquivo -> { max, motivo }), hoje vazio (meta zero): ponto novo reprova, e o teto só desce.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const SRC = "apps/web/src";
const TESTE = /\.test\.tsx?$/;
const BANG = /\.data!(?!=)/g; // `a.data!.x`, `a.data!`, `useMe().data!`; `a.data !== b` e `a.data!== b` ficam de fora
const MARCADOR = /\/\/\s*data-bang:ok\s+\S/;

/** Linhas (1-based) com `.data!` de `fonte`, fora de comentário e sem `// data-bang:ok <motivo>` na linha ou na de cima. Uma por ponto. */
export function achar(fonte) {
  const t = tira(fonte);
  const bruto = fonte.split("\n");
  const linhas = [];
  for (const m of t.matchAll(BANG)) {
    const l = t.slice(0, m.index).split("\n").length;
    if (MARCADOR.test(bruto[l - 1] ?? "") || MARCADOR.test(bruto[l - 2] ?? "")) continue;
    linhas.push(l);
  }
  return linhas;
}

/** Confere a raiz do repositório; devolve { erros, avisos, total, porArquivo }. */
export function verificar(raiz, teto = lerTeto(join(raiz, "scripts", "check-data-bang.teto.json"))) {
  const base = join(raiz, SRC);
  const uso = {};
  for (const arq of arquivosDe(base, { excluir: TESTE })) {
    const rel = `${SRC}/${relative(base, arq).split("\\").join("/")}`;
    for (const l of achar(readFileSync(arq, "utf8"))) (uso[rel] ??= []).push(`${rel}:${l}`);
  }
  const { erros, avisos } = compararComTeto(uso, teto, {
    acima: (arq, l, max) => `${arq}: ${l.length} \`.data!\`, o teto é ${max}. Leia o dado com segurança (\`const dados = q.data; if (!dados) return …\`, \`q.data?.x ?? []\`) ou escreva \`// data-bang:ok <motivo>\` na linha ou na de cima.\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: ${l.length} \`.data!\`, o teto é ${max}; baixe o teto em scripts/check-data-bang.teto.json.`,
    sumiu: (arq) => `${arq}: nenhum \`.data!\`; tire do teto em scripts/check-data-bang.teto.json.`,
  });
  return { erros, avisos, total: Object.values(uso).reduce((a, b) => a + b.length, 0), porArquivo: uso };
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const r = verificar(join(dirname(fileURLToPath(import.meta.url)), ".."));
  if (imprimir(r)) process.exit(1);
  console.log(`check-data-bang: ok (${r.total} \`.data!\` no teto, nenhum novo)`);
}
