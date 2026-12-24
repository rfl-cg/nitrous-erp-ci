#!/usr/bin/env node
// Guarda do DUP-26: «só os dígitos» sai de `digits(s, max?)` (apps/web/src/lib/format.ts). Reprova `.replace(/\D/g, "")`
// cru no web, fora do próprio helper. Quem precisa de outra coisa (ler número com vírgula, manter letras do CNPJ
// alfanumérico) usa outra expressão (`/[^\d,]/g`, `docAlfa`), que a guarda não pega.
//
// QUAL-56: documento (CPF/CNPJ) não volta a ser reduzido a só dígitos, porque o CNPJ alfanumérico tem letras. Reprova `digits(` sobre
// documento ou CNPJ, pelo argumento (`digits(f.cnpj)`) ou pelo destino (`cnpj: digits(v)`, `x.documento = digits(v)`,
// `set("cnpj", digits(v))`, `setCnpj(digits(v))`, `documento={digits(v)}`); use `docAlfa` (lib/format.ts). Teto por arquivo, que só desce, em scripts/check-digitos.teto.json
// (arquivo -> { max, motivo }). A parte do Go e do SQL é do api/internal/platform/arqtest/guarda_documento_digitos_test.go.
// Limite: a guarda reconhece o documento pelo nome (documento, cnpj, doc); valor com outro nome passa.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { argumentosDaChamada, arquivosDe, tira } from "./lib/varredor.mjs";

const RAIZ = join(dirname(fileURLToPath(import.meta.url)), "..");
const PASTA = "apps/web/src";
const PERMITIDOS = ["apps/web/src/lib/format.ts"];
const CRU = /\.replace\(\s*\/(?:\\D|\[\^0-9\]|\[\^\\d\])\+?\/g\s*,\s*(["'`])\1\s*\)/;

export function usosCrus(src) {
  return src.split("\n").flatMap((l, i) => (CRU.test(l) ? [i + 1] : []));
}

const NOME = /documento|cnpj/i; // em qualquer parte do nome
const NOME_DOC = /^doc$|^docs?[A-Z_]|Doc$/; // `doc`, `docCliente`, `xDoc` (e não `docker`)
const ehDocumento = (palavra) => NOME.test(palavra) || NOME_DOC.test(palavra);
// Destino antes de `digits(`: chave de objeto (`cnpj: `), atribuição (`x.cnpj = `), o nome do campo num setter (`set("cnpj", `), o
// próprio setter (`setCnpj(`) ou o atributo do JSX (`documento={`).
const DESTINO = [/(?:[{,]|^)\s*["']?([\w$]+)["']?\s*:\s*$/, /([\w$]+)["'\]]*\s*=\s*$/, /["']([\w$]+)["']\s*,\s*$/, /(?<![\w$])(set[A-Z][\w$]*)\s*\(\s*$/, /([\w$]+)=\{\s*$/];

/** Linhas com `digits(` sobre documento ou CNPJ. */
export function documentoEmDigitos(src) {
  const codigo = tira(src);
  const achados = [];
  // Só os comentários saem: a chamada dentro de `${…}` de um template também conta.
  for (const m of codigo.matchAll(/(?<![.\w$])digits\s*\(/g)) {
    const primeiro = argumentosDaChamada(codigo, m.index + m[0].length - 1)?.args[0]?.texto ?? "";
    const antes = codigo.slice(Math.max(0, m.index - 80), m.index);
    const destino = DESTINO.map((r) => antes.match(r)?.[1]).find(Boolean);
    if ((primeiro.match(/[A-Za-z_$][\w$]*/g) ?? []).some(ehDocumento) || (destino && ehDocumento(destino))) {
      achados.push(codigo.slice(0, m.index).split("\n").length);
    }
  }
  return achados;
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const teto = lerTeto(join(RAIZ, "scripts", "check-digitos.teto.json"));
  const erros = [];
  const uso = {};
  for (const f of arquivosDe(join(RAIZ, PASTA), { excluir: /\.test\./ })) {
    const rel = relative(RAIZ, f).replaceAll("\\", "/");
    const src = readFileSync(f, "utf8");
    const docs = documentoEmDigitos(src);
    if (docs.length) uso[rel] = docs.map((n) => `${rel}:${n}`);
    if (PERMITIDOS.includes(rel)) continue;
    for (const n of usosCrus(src)) erros.push(`${rel}:${n}`);
  }
  if (erros.length) {
    console.error(`check-digitos: ${erros.length} uso(s) de .replace(/\\D/g, "") fora de lib/format.ts. Use digits(s, max?):`);
    for (const e of erros) console.error("  " + e);
  }
  const resultado = compararComTeto(uso, teto, {
    novo: (arq, l) => `${arq}: ${l.length} digits( sobre documento/CNPJ tira as letras do CNPJ alfanumérico; use docAlfa (QUAL-56).\n  ${l.join("\n  ")}`,
    acima: (arq, l, max) => `${arq}: ${l.length} digits( sobre documento/CNPJ, o teto é ${max}; use docAlfa (QUAL-56).\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: usa ${l.length}, o teto é ${max}; baixe o teto em scripts/check-digitos.teto.json.`,
    sumiu: (arq) => `${arq}: sem digits( sobre documento; tire do teto em scripts/check-digitos.teto.json.`,
  });
  for (const [arq, t] of Object.entries(teto)) if (!t.motivo?.trim()) resultado.erros.push(`${arq}: teto sem motivo em scripts/check-digitos.teto.json.`);
  if (imprimir(resultado) || erros.length) process.exit(1);
  console.log("check-digitos: ok (nenhum .replace(/\\D/g, \"\") cru no web; digits( sobre documento/CNPJ só no teto)");
}
