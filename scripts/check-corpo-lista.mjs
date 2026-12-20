#!/usr/bin/env node
// Guarda do DUP-219/DUP-220: a escada de quatro degraus do corpo de uma lista (carregando → erro → vazio → conteúdo) vive em
// `ui/CorpoDaLista.tsx` (`<CorpoDaLista q={lista} oque="os boletos" vazio={itens.length === 0 ? <Empty … /> : null}>…</CorpoDaLista>`).
// Reprova a escada escrita à mão, `x.isLoading ? <Spinner /> : estadoDaLista(x, …) === "erro" ? <ErroCarregar q={x} … /> : …`
// (com ou sem parênteses, numa linha ou em várias, `isLoading` ou `isPending`, `<Spinner />` com ou sem propriedades,
// `ErroCarregar` com qualquer atributo, `x.isError` no lugar de `estadoDaLista`), em apps/web/src. O `AvisoAtualizar`
// continua fora do componente.
// Sem teto: o DUP-220 zerou o teto por pasta (como o TD-ERRO-LISTAS-e) e qualquer escada à mão reprova. Se um ponto não
// couber no componente (um 5.º degrau, como «sem permissão»), marque `// corpo-lista:ok <motivo>` na linha de cima da escada.
// Limite: a escada com outro formato (o `estadoDaLista(x, false) === "erro" && <ErroCarregar … />` solto, que é só o erro,
// ou o `Spinner` trocado por outro nó) não casa; o revisor confere.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { imprimir } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const PASTA = "apps/web/src";
const PAGES = `${PASTA}/pages`;
const FORA = "(fora de pages)";
// `q.isLoading ? <Spinner /> : estadoDaLista(q, …) === "erro" ? <ErroCarregar q={q} … /> :` (o `\1` é a mesma consulta nos três pontos).
const ARGS = String.raw`(?:[^()]|\([^()]*\))*`; // argumentos de `estadoDaLista(x, itens.length === 0)`, com um nível de parênteses
const ERRO = String.raw`(?:estadoDaLista\(\s*\1\s*,${ARGS}\)\s*===\s*"erro"|\1\.isError)`;
const PADRAO = new RegExp(
  String.raw`(\w[\w.]*)\.(?:isLoading|isPending)\s*\?\s*\(?\s*<Spinner\b[^>]*\/>\s*\)?\s*:\s*${ERRO}\s*\?\s*\(?\s*<ErroCarregar\b(?:[^>]|=>)*?\bq=\{\1\}[\s\S]*?\/>\s*\)?\s*:`,
  "g",
);
const OK = /\/\/\s*corpo-lista:ok\s+\S/;

/** Linhas (1-based) em que começa uma escada escrita à mão. */
export function achar(fonte) {
  const t = tira(fonte);
  const linhas = fonte.split("\n");
  return [...t.matchAll(PADRAO)]
    .map((m) => t.slice(0, m.index).split("\n").length)
    .filter((l) => !OK.test(linhas[l - 2] ?? ""));
}

/** Pasta de `pages` do arquivo, ou «(fora de pages)» (sem teto: qualquer escada fora de `pages` reprova). */
export function pastaDe(rel) {
  if (!rel.startsWith(`${PAGES}/`)) return FORA;
  const p = rel.slice(PAGES.length + 1).split("/");
  return p.length > 1 ? p[0] : "(raiz)";
}

/** Confere a raiz do repositório; devolve { erros, avisos, total, porPasta }. Sem teto: toda escada à mão reprova. */
export function verificar(raiz) {
  const uso = {};
  for (const f of arquivosDe(join(raiz, PASTA), { excluir: /\.test\./ })) {
    const rel = relative(raiz, f).split("\\").join("/");
    for (const l of achar(readFileSync(f, "utf8"))) (uso[pastaDe(rel)] ??= []).push(`${rel}:${l}`);
  }
  const erros = Object.entries(uso).map(
    ([pasta, l]) =>
      `${pasta}: ${l.length} escada(s) de carregando/erro/vazio escrita(s) à mão. Use <CorpoDaLista q={…} oque="…" vazio={…}>…</CorpoDaLista> (apps/web/src/ui/CorpoDaLista.tsx), ou \`// corpo-lista:ok <motivo>\` na linha de cima se o ponto não couber.\n  ${l.join("\n  ")}`,
  );
  return { erros, avisos: [], total: Object.values(uso).reduce((a, b) => a + b.length, 0), porPasta: uso };
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const r = verificar(join(dirname(fileURLToPath(import.meta.url)), ".."));
  if (imprimir(r)) process.exit(1);
  console.log("check-corpo-lista: ok (nenhuma escada à mão; o corpo da lista vai por ui/CorpoDaLista.tsx)");
}
