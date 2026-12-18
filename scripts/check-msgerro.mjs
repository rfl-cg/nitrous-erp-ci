#!/usr/bin/env node
// Guarda do DUP-12/DUP-12b: o texto de erro da API sai de `msgErro`/`msgErroSimples` (apps/web/src/lib/erro.ts)
// e, no console (que tem a própria ApiError), de `msgErro` (apps/console/src/api.ts).
// Lê o arquivo inteiro (não linha a linha) e reprova os formatos que repetem o helper:
//   1. ternário `x instanceof ApiError ? <ramo que usa x.message> : ...`, em uma ou várias linhas,
//      inclusive `Object.values(x.fields)[0] ?? x.message` e `x.fields.campo ?? x.message`;
//   2. `if (x instanceof ApiError) <instrução ou bloco que usa x.message>`, quando o corpo só mostra a mensagem
//      (corpo que também trata `.fields`, `.status`, `.codigo` ou `acaoConflitoDeEdicao` é caso legítimo e não conta).
// Caso especial de verdade (404, `instanceof Error`, campo nomeado que o helper não expressa, bloco que também
// preenche os campos) fica no teto de scripts/check-msgerro.teto.json: arquivo -> { max, motivo }. O teto só desce.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const PASTAS = ["apps/web/src", "apps/console/src"];
// Corpo de `if (x instanceof ApiError)` que também trata campos, ação de conflito, status ou código: não é o que o helper faz. (DUP-224: `errosDeCampos`/`temErrosDeCampo` também são tratamento de campo.)
const ESPECIAL = /\.fields\b|errosDeCampos\(|temErrosDeCampo\(|acaoConflitoDeEdicao|\.status\b|\.problem\b|\.codigo\b|setErros\(/;
// `Object.values(x.fields)[0] ?? ` é o que o msgErro já faz: não conta como tratamento de campo.
const PRIMEIRO_CAMPO = /Object\.values\(\w+\.fields\)\[0\]\s*(?:\?\?|\|\|)\s*/g;
const IGNORADOS = ["apps/web/src/lib/erro.ts", "apps/console/src/api.ts"];

// Fim de uma expressão/instrução a partir de `i`: respeita (), [], {}, strings e template literals.
// `ternario`: para no `:` do ternário (contando `?` aninhados); senão para no `;`/quebra de bloco.
function fimDoRamo(src, i, modo) {
  let prof = 0, aninhados = 0;
  for (; i < src.length; i++) {
    const c = src[i];
    if (c === '"' || c === "'" || c === "`") {
      for (i++; i < src.length && src[i] !== c; i++) if (src[i] === "\\") i++;
      continue;
    }
    if ("([{".includes(c)) prof++;
    else if (")]}".includes(c)) { if (prof === 0) return i; prof--; }
    else if (prof === 0) {
      if (modo === "ternario") {
        if (c === "?" && src[i + 1] !== "?" && src[i + 1] !== ".") aninhados++;
        else if (c === ":") { if (aninhados === 0) return i; aninhados--; }
      } else if (c === ";" || c === ",") return i;
    }
  }
  return src.length;
}

// Corpo de `if (cond) <corpo>`: o bloco `{...}` ou a instrução até o `;`.
function corpoDoIf(src, i) {
  while (/\s/.test(src[i])) i++;
  if (src[i] === "{") return src.slice(i, fimDoBloco(src, i) + 1);
  return src.slice(i, fimDoRamo(src, i, "instrucao") + 1);
}
function fimDoBloco(src, i) {
  let prof = 0;
  for (; i < src.length; i++) {
    const c = src[i];
    if (c === '"' || c === "'" || c === "`") { for (i++; i < src.length && src[i] !== c; i++) if (src[i] === "\\") i++; continue; }
    if (c === "{") prof++;
    else if (c === "}" && --prof === 0) return i;
  }
  return src.length;
}

/** Ocorrências em um arquivo: [{ linha, trecho, forma }]. `x` é a variável do erro. */
export function analisar(fonte) {
  const src = tira(fonte);
  const achados = [];
  const re = /(?<![!\w.])(\w+) instanceof ApiError\b/g;
  let m;
  while ((m = re.exec(src))) {
    const x = m[1];
    const usaMsg = new RegExp(`\\b${x}\\.message\\b`);
    let i = m.index + m[0].length, forma = null;
    const depois = src.slice(i);
    const q = /^\s*\?(?![?.])/.exec(depois);
    if (q && usaMsg.test(src.slice(i + q[0].length, fimDoRamo(src, i + q[0].length, "ternario")))) forma = "ternario";
    const ant = src.slice(Math.max(0, m.index - 12), m.index);
    if (!forma && /\bif \(\s*$/.test(ant) && /^\s*\)/.test(depois)) {
      const p = i + depois.indexOf(")") + 1;
      const corpo = corpoDoIf(src, p);
      if (usaMsg.test(corpo) && !ESPECIAL.test(corpo.replace(PRIMEIRO_CAMPO, ""))) forma = "if";
    }
    if (!forma) continue;
    const linha = src.slice(0, m.index).split("\n").length;
    achados.push({ linha, forma, trecho: fonte.split("\n")[linha - 1].trim().slice(0, 140) });
  }
  return achados;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const teto = lerTeto(join(raiz, "scripts", "check-msgerro.teto.json"));
  const uso = {};
  for (const pasta of PASTAS) {
    for (const arq of arquivosDe(join(raiz, pasta))) {
      const rel = relative(raiz, arq);
      if (IGNORADOS.includes(rel)) continue;
      const a = analisar(readFileSync(arq, "utf8"));
      if (a.length) uso[rel] = a.map((x) => `${rel}:${x.linha} [${x.forma}] ${x.trecho}`);
    }
  }
  const resultado = compararComTeto(uso, teto, {
    novo: (arq, l) => `${arq}: ${l.length} trecho(s) que repetem msgErro/msgErroSimples (lib/erro.ts; console: api.ts). Use o helper; caso especial só entra no teto com motivo.\n  ${l.join("\n  ")}`,
    acima: (arq, l, max) => `${arq}: ${l.length} trecho(s), o teto é ${max}. Use msgErro/msgErroSimples.\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: usa ${l.length}, o teto é ${max}; baixe o teto em scripts/check-msgerro.teto.json.`,
    sumiu: (arq) => `${arq}: sem trechos; tire do teto em scripts/check-msgerro.teto.json.`,
  });
  if (imprimir(resultado)) process.exit(1);
  console.log(`check-msgerro: ok (${Object.values(uso).reduce((a, b) => a + b.length, 0)} caso(s) especial(is) no teto)`);
}
