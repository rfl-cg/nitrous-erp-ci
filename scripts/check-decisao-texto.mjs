#!/usr/bin/env node
// Guarda do ROB-64: a tela não decide pelo TEXTO do erro da API. Trocar uma frase no Go (a regra de negócio) não pode mudar o que a
// tela faz: o que decide é o código da regra (`ehProblema(e, "<codigo>")`, `e.codigo`, de @nitrous/api-client) ou o nome do campo.
// Reprova, em apps/web/src (fora de testes), fora de comentários e de textos:
//   1. `<erro>.message.(includes|startsWith|endsWith|match|search|test)(`, também com `toLowerCase()`/`normalize()`/`trim()` no meio;
//   2. `regex.test(<erro>.message)` e `.exec(<erro>.message)`;
//   3. `Object.values(erros|fields|<x>.fields).some|every|find|filter(m => m.includes(...))` (procura frase entre as mensagens dos campos);
//   4. `(erros.campo ?? "").includes(...)`, `erros.campo?.includes(...)` e `fields.campo.includes(...)`;
//   5. a mesma busca por frase feita numa variável que guarda a mensagem (`const m = mensagem.toLowerCase(); … m.includes(...)`).
// Mostrar a mensagem ao usuário (`toast(e.message)`, `setErro(e.message)`) é outra coisa (check-msgerro) e passa.
// Caso especial de verdade (mensagem de erro que não vem da nossa API, como a de um `fetch` de terceiro) fica no teto de
// scripts/check-decisao-texto.teto.json: arquivo -> { max, motivo }. O teto só desce.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const PASTAS = ["apps/web/src"];
const METODOS = "includes|startsWith|endsWith|match|search|test";
const NORMALIZA = "(?:(?:toLowerCase|toUpperCase|toLocaleLowerCase|normalize|trim)\\(\\s*[^()]*\\)\\s*\\??\\.\\s*)*";
const PADROES = [
  { forma: "message", re: new RegExp(`\\.message\\s*\\??\\.\\s*${NORMALIZA}(?:${METODOS})\\s*\\(`) },
  { forma: "regex-na-message", re: /\.(?:test|exec)\(\s*[\w$.?]*\.message\b/ },
  { forma: "values-some", re: new RegExp(`Object\\.values\\(\\s*(?:erros|errors|fields|[\\w$.?]*\\.fields)\\s*\\)\\s*\\.\\s*(?:some|every|find|filter)\\([^;]*?\\.\\s*${NORMALIZA}(?:${METODOS})\\s*\\(`) },
  { forma: "campo", re: new RegExp(`\\b(?:erros|errors|fields|[\\w$.?]*\\.fields)\\.\\w+\\s*(?:\\?\\?\\s*(?:""|'')\\s*\\))?\\s*\\??\\.\\s*${NORMALIZA}(?:${METODOS})\\s*\\(`) },
];

// `const m = <algo com mensagem|message>.toLowerCase()` e as buscas `m.includes(` que vêm depois (a variável guarda o texto do erro).
const VARIAVEL_DE_TEXTO = /\b(?:const|let|var)\s+([\w$]+)\s*=\s*[\w$.?]*(?:mensagem|message|msg)[\w$]*\s*\??\.\s*(?:toLowerCase|toLocaleLowerCase|normalize|trim)\(/g;

/** Ocorrências em um arquivo: [{ linha, forma, trecho }]. Só código: comentário e conteúdo de texto não contam. */
export function analisar(fonte) {
  const src = tira(fonte, { semTextos: true });
  const orig = fonte.split("\n");
  const achados = [];
  for (const { forma, re } of PADROES) {
    const g = new RegExp(re.source, "g");
    let m;
    while ((m = g.exec(src))) {
      const linha = src.slice(0, m.index).split("\n").length;
      achados.push({ linha, forma, trecho: orig[linha - 1].trim().slice(0, 140) });
    }
  }
  let v;
  while ((v = VARIAVEL_DE_TEXTO.exec(src))) {
    const busca = new RegExp(`(?<![\\w$.])${v[1].replace(/\$/g, "\\$")}\\s*\\??\\.\\s*(?:${METODOS})\\s*\\(`, "g");
    for (let m; (m = busca.exec(src)); ) {
      const linha = src.slice(0, m.index).split("\n").length;
      achados.push({ linha, forma: "variavel-de-texto", trecho: orig[linha - 1].trim().slice(0, 140) });
    }
  }
  return achados.sort((a, b) => a.linha - b.linha);
}

/** Confere a pasta `raiz` do repositório; devolve { erros, avisos }. */
export function verificar(raiz, teto = lerTeto(join(raiz, "scripts", "check-decisao-texto.teto.json"))) {
  const uso = {};
  for (const pasta of PASTAS) {
    for (const arq of arquivosDe(join(raiz, pasta), { excluir: /\.test\./ })) {
      const rel = relative(raiz, arq).split("\\").join("/");
      const a = analisar(readFileSync(arq, "utf8"));
      if (a.length) uso[rel] = a.map((x) => `${rel}:${x.linha} [${x.forma}] ${x.trecho}`);
    }
  }
  return compararComTeto(uso, teto, {
    novo: (arq, l) => `${arq}: ${l.length} decisão(ões) pelo texto do erro. Decida pelo código da regra: ehProblema(e, "<codigo>") ou e.codigo (o Go põe o code no apperr); caso especial só entra no teto com motivo.\n  ${l.join("\n  ")}`,
    acima: (arq, l, max) => `${arq}: ${l.length} decisão(ões) pelo texto do erro, o teto é ${max}. Use ehProblema(e, "<codigo>") ou e.codigo.\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: usa ${l.length}, o teto é ${max}; baixe o teto em scripts/check-decisao-texto.teto.json.`,
    sumiu: (arq) => `${arq}: sem ocorrências; tire do teto em scripts/check-decisao-texto.teto.json.`,
  });
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const resultado = verificar(join(dirname(fileURLToPath(import.meta.url)), ".."));
  if (imprimir(resultado)) process.exit(1);
  console.log("check-decisao-texto: ok (nenhuma tela decide pelo texto do erro da API)");
}
