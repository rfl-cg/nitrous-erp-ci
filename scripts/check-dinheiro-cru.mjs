#!/usr/bin/env node
// Guarda do UX-35: dinheiro que a API devolve como texto com ponto («36.00») não entra cru depois de «R$ ».
// A pessoa leria «R$ 1234.56» (ponto de decimal, sem milhar) em vez de «R$ 1.234,56». O valor passa por `brl(...)`
// (lib/format.ts, já traz o «R$»), ou por `n2(...)`/`numeroCasas(parseNum(...), 2)` (lib/numeros.ts) quando o «R$ » está na frase.
// Reprova, em apps/web/src (fora dos testes):
//   - «R$ » seguido de `{identificador.caminho}` (JSX) ou `${identificador.caminho}` (template) SEM chamada de função:
//     `R$ {apuracao.icms_debitos}`, `R$ ${f.limite_credito}`, `R$ {item?.preco}`, `R$ ${v["total"]}`;
//   - «R$ » seguido de `${virgula(...)}`: troca o ponto mas perde o milhar («R$ 1234,50»);
//   - «R$ » seguido de `String(x.y)`, `Number(x.y)` ou `parseFloat(x.y)`: só troca o tipo, o ponto de decimal continua («R$ 300.00»);
//   - «R$ » seguido de `.toFixed(...)` ou `.toString()` dentro da chave: ponto de decimal e sem milhar;
//   - «R$ » + `x` (concatenação, `"R$ " + x.total`) sem passar por `brl`, `n2` etc.
// Passam: `{brl(x)}`, `R$ {mv(x)}`, `R$ ${n2(x)}`, `R$ {fmt(x)}`, comentário e texto fora de JSX/template.
// Caso especial de verdade entra em scripts/check-dinheiro-cru.teto.json (arquivo -> { max, motivo }); o teto só desce e hoje é zero.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const PASTAS = ["apps/web/src"];
// `R$` + espaço(s) + `{` ou `${` + identificador seguido só de `.campo`, `?.campo` ou `[indice]` + `}`: sem parênteses, nada é chamado.
const CAMINHO = String.raw`[A-Za-z_$][\w$]*(?:\??\.[A-Za-z_$][\w$]*|\??\.?\[[^\]\n]*\])+`;
// `String(x.y)`, `Number(x.y)`: embrulho que não formata (UX-35, revisão do lote 47: `R$ ${String(g.resumo.total_debitos)}` passava).
const EMBRULHO = String.raw`(?:String|Number|parseFloat|parseInt)\(\s*${CAMINHO}\s*\)`;
const CRU = new RegExp(String.raw`R\$\s*\$?\{\s*(?:${CAMINHO}|${EMBRULHO})\s*\}`);
const VIRGULA = /R\$\s*\$?\{\s*virgula\(/;
const TOFIXED = /R\$\s*\$?\{[^}\n]*\.(?:toFixed|toString)\(/;
const FORMATADORES = "brl|brlUnit|mv|fmt|n2|numeroCasas|numeroEntre|moeda";
const CONCAT = new RegExp(String.raw`R\$\s*["'\x60]\s*\+\s*(?!(?:${FORMATADORES})\()[A-Za-z_$]`);

/** Linhas com dinheiro cru depois de «R$ »: [{ linha, trecho }]. */
export function analisar(fonte) {
  const orig = fonte.split("\n");
  const achados = [];
  tira(fonte).split("\n").forEach((l, i) => {
    if (CRU.test(l) || VIRGULA.test(l) || TOFIXED.test(l) || CONCAT.test(l)) achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
  });
  return achados;
}

/** Confere a raiz do repositório contra o teto; devolve { erros, avisos, total }. */
export function verificar(raiz, teto = lerTeto(join(raiz, "scripts", "check-dinheiro-cru.teto.json"))) {
  const uso = {};
  for (const pasta of PASTAS) {
    for (const arq of arquivosDe(join(raiz, pasta), { excluir: /\.test\.tsx?$/ })) {
      const rel = relative(raiz, arq).split("\\").join("/");
      const a = analisar(readFileSync(arq, "utf8"));
      if (a.length) uso[rel] = a.map((x) => `${rel}:${x.linha} ${x.trecho}`);
    }
  }
  const r = compararComTeto(uso, teto, {
    novo: (arq, l) => `${arq}: ${l.length} valor(es) em reais sem formatar depois de «R$ ». Use brl(x) (lib/format.ts) ou R$ {n2(x)} (lib/numeros.ts); caso especial só entra no teto com motivo.\n  ${l.join("\n  ")}`,
    acima: (arq, l, max) => `${arq}: ${l.length} valor(es) crus, o teto é ${max}. Use brl(x) ou n2(x).\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: usa ${l.length}, o teto é ${max}; baixe o teto em scripts/check-dinheiro-cru.teto.json.`,
    sumiu: (arq) => `${arq}: sem dinheiro cru; tire do teto em scripts/check-dinheiro-cru.teto.json.`,
  });
  return { ...r, total: Object.values(uso).reduce((a, b) => a + b.length, 0) };
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const r = verificar(join(dirname(fileURLToPath(import.meta.url)), ".."));
  if (imprimir(r)) process.exit(1);
  console.log(`check-dinheiro-cru: ok (${r.total} caso(s) no teto)`);
}
