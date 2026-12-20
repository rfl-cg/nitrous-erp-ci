#!/usr/bin/env node
// Guarda do A11Y-21: `<table>` sem nome acessível. Quem usa leitor de tela navega por tabelas e precisa ouvir *qual* tabela é
// («Clientes, tabela com 20 linhas»), não só «tabela» (WCAG 1.3.1 e 4.1.2). A tabela tem nome quando:
// - ela mesma traz `aria-label` ou `aria-labelledby`, ou o primeiro filho é um `<caption>`; ou
// - ela é o filho direto de uma `<TabelaResponsiva rotulo="…">` (ui/ListaCartoes.tsx), que repassa o nome à `<table>` no computador e no
//   tablet e à lista em cartões no celular. Prefira este caminho: o `rotulo` é o nome que a tela já mostra no título.
// Os que já existiam entram no teto por arquivo (scripts/check-tabela-nome.teto.json, arquivo -> { max, motivo }); só desce. Tabela nova
// sem nome, ou acima do teto, reprova. Ao dar nome a uma tabela antiga, baixe o teto.
// Reaproveita o leitor de tag do check-th-vazio (`lerTag`: o `>` dentro de `{…}` ou de aspas não fecha a tag) e o varredor.
// Limite: o `rotulo` só vale com a `<table>` logo depois da abertura da `<TabelaResponsiva` (sem outro elemento no meio).
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { lerTag } from "./check-th-vazio.mjs";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const SRC = "apps/web/src";
const TESTE = /\.test\.tsx?$|\.d\.ts$/;
const ABRE = /<table(?=[\s/>])/g;
const NOME = /\baria-(?:label|labelledby)\s*=\s*(?:"[^"]+"|'[^']+'|\{)/;
const ROTULO = /\brotulo\s*=\s*(?:"[^"]+"|'[^']+'|\{)/;
const TABELA_RESPONSIVA = "<TabelaResponsiva";

/** `<table>` sem nome acessível em `fonte`: [{ linha, trecho }] (1-based). Comentários não contam como código. */
export function tabelasSemNome(fonte) {
  const limpo = tira(fonte, { semTextos: true });
  const orig = fonte.split("\n");
  const achados = [];
  for (const m of limpo.matchAll(ABRE)) {
    const tag = lerTag(limpo, m.index + "<table".length, "table");
    if (tag.fim === null) continue;
    if (NOME.test(tag.atributos)) continue;
    const fim = limpo.indexOf("</table", tag.fim);
    const miolo = limpo.slice(tag.fim, fim < 0 ? undefined : fim);
    if (/^\s*<caption[\s>]/.test(miolo)) continue;
    const pai = limpo.lastIndexOf(TABELA_RESPONSIVA, m.index);
    if (pai >= 0) {
      const abertura = lerTag(limpo, pai + TABELA_RESPONSIVA.length, "TabelaResponsiva");
      if (abertura.fim !== null && limpo.slice(abertura.fim, m.index).trim() === "" && ROTULO.test(abertura.atributos)) continue;
    }
    const linha = limpo.slice(0, m.index).split("\n").length;
    achados.push({ linha, trecho: orig[linha - 1].trim().slice(0, 140) });
  }
  return achados;
}

/** Confere a pasta `raiz` do repositório; devolve { erros, avisos, total, porArquivo }. */
export function verificar(raiz, teto = lerTeto(join(raiz, "scripts", "check-tabela-nome.teto.json"))) {
  const base = join(raiz, SRC);
  const uso = {};
  for (const arq of arquivosDe(base, { excluir: TESTE })) {
    const rel = `${SRC}/${relative(base, arq).split("\\").join("/")}`;
    for (const t of tabelasSemNome(readFileSync(arq, "utf8"))) (uso[rel] ??= []).push(`${rel}:${t.linha} ${t.trecho}`);
  }
  const { erros, avisos } = compararComTeto(uso, teto, {
    acima: (arq, l, max) => `${arq}: ${l.length} <table> sem nome acessível, o teto é ${max}. Passe \`rotulo="…"\` à <TabelaResponsiva> (o nome do título da tela) ou \`aria-label\` à <table> (ui/ListaCartoes.tsx).\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: ${l.length} <table> sem nome, o teto é ${max}; baixe o teto em scripts/check-tabela-nome.teto.json.`,
    sumiu: (arq) => `${arq}: nenhuma <table> sem nome; tire do teto em scripts/check-tabela-nome.teto.json.`,
  });
  return { erros, avisos, total: Object.values(uso).reduce((a, b) => a + b.length, 0), porArquivo: uso };
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const r = verificar(join(dirname(fileURLToPath(import.meta.url)), ".."));
  if (imprimir(r)) process.exit(1);
  if (process.argv.includes("--listar")) for (const [a, l] of Object.entries(r.porArquivo)) console.log(`${a} (${l.length}):\n  ${l.join("\n  ")}`);
  console.log(`check-tabela-nome: ok (${r.total} <table> sem nome no teto, nenhuma nova)`);
}
