#!/usr/bin/env node
// Guarda do DUP-30: o atraso de digitação sai de `useDebouncedValor` (apps/web/src/lib/debounce.ts).
// Reprova `const t = setTimeout(() => setX(<valor>), N)` e o `setTimeout` com bloco ou sem `const`, dentro de `useEffect` que devolve `clearTimeout`, em `pages/`, `shell/` e `ui/` quando o valor não é um literal
// (`false`, `true`, `null`, número): é o debounce escrito à mão. Timer de dica, de saída ou de animação (`setX(false)`) não conta.
// Caso especial de verdade leva o comentário `// debounce:ok motivo` na mesma linha ou na anterior.
// Teto zero (scripts/lib/teto.mjs): não há arquivo de teto, qualquer ocorrência sem comentário reprova.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir } from "./lib/teto.mjs";
import { arquivosDe } from "./lib/varredor.mjs";

const PASTAS = ["apps/web/src/pages", "apps/web/src/shell", "apps/web/src/ui"];
const COPIA = /\b(?:const|let)\s+\w+\s*=\s*(?:window\.)?setTimeout\(\s*\(\)\s*=>\s*set[A-Z]\w*\(\s*(?!(?:true|false|null|undefined|\d[\d_.]*)\s*\))[^;]*?,\s*\d[\d_]*\s*\)/;
const OK = /\/\/\s*debounce:ok\s+\S/;

// Efeito `useEffect(() => { ... setTimeout(...) ... return () => clearTimeout(..) }, [dep])` cujo timer grava um valor (setter com
// argumento que não é literal): cobre `setTimeout(() => { setX(..); setPage(1); }, N)` e `setTimeout(...)` sem `const t =`.
const EFEITO = /useEffect\(\(\) => \{([\s\S]*?)\n\s*\}, \[[^\]]+\]\);/g;
const SETTER_NAO_LITERAL = /\bset[A-Z]\w*\(\s*(?!(?:true|false|null|undefined|\d[\d_.]*)\s*\))/;

// Texto entre os parênteses do `setTimeout(` que começa em `pos` (o callback e o prazo).
function argumentos(src, pos) {
  let i = src.indexOf("(", pos), prof = 0;
  const ini = i;
  for (; i < src.length; i++) {
    if (src[i] === "(") prof++;
    else if (src[i] === ")" && --prof === 0) break;
  }
  return src.slice(ini, i);
}

// Timer cujo callback chama a API (`api.`, `mutate`, `fetch`) é atraso de requisição com controle de corrida, não de valor digitado.
// Só isso isenta: `.then`/`forEach` soltos num callback que também grava estado continuam reprovados.
const ASSINCRONO = /\bapi\b|\bmutate\w*\(|\bfetch\(/;

function semComentario(l) {
  return l.replace(/\/\/.*$/, "");
}

/** Ocorrências em um arquivo: [{ linha, trecho }]. */
export function analisar(fonte) {
  const linhas = fonte.split("\n");
  const livre = (i) => OK.test(linhas[i]) || (i > 0 && OK.test(linhas[i - 1]));
  const achados = new Map();
  linhas.forEach((l, i) => {
    if (COPIA.test(semComentario(l)) && !livre(i)) achados.set(i, l);
  });
  for (const m of fonte.matchAll(EFEITO)) {
    const corpo = m[1];
    const pos = corpo.search(/\bsetTimeout\(/);
    if (pos < 0 || !/\bclearTimeout\(/.test(corpo)) continue;
    const timer = argumentos(corpo.split("\n").map(semComentario).join("\n"), pos);
    if (ASSINCRONO.test(timer) || !SETTER_NAO_LITERAL.test(timer)) continue;
    const inicio = m.index + m[0].indexOf(corpo) + pos;
    const i = fonte.slice(0, inicio).split("\n").length - 1;
    if (!livre(i)) achados.set(i, linhas[i]);
  }
  return [...achados.entries()].sort((a, b) => a[0] - b[0]).map(([i, l]) => ({ linha: i + 1, trecho: l.trim().slice(0, 140) }));
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const uso = {};
  for (const pasta of PASTAS) {
    for (const arq of arquivosDe(join(raiz, pasta), { excluir: /\.test\./ })) {
      const rel = relative(raiz, arq);
      const a = analisar(readFileSync(arq, "utf8"));
      if (a.length) uso[rel] = a.map((x) => `${rel}:${x.linha} ${x.trecho}`);
    }
  }
  const resultado = compararComTeto(uso, {}, {
    acima: (arq, l) => `${arq}: ${l.length} atraso(s) de digitação escrito(s) à mão. Use useDebouncedValor (apps/web/src/lib/debounce.ts); se for caso especial, comente \`// debounce:ok motivo\`.\n  ${l.join("\n  ")}`,
    abaixo: () => "",
    sumiu: () => "",
  });
  if (imprimir(resultado)) process.exit(1);
  console.log("check-debounce: ok (nenhum atraso de digitação escrito à mão)");
}
