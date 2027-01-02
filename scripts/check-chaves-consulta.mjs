#!/usr/bin/env node
// Guarda do ROB-87: `qc.invalidateQueries({ queryKey: ["x"] })` só acerta consultas cuja PRIMEIRA chave é exatamente `"x"`. Um nome com erro
// de digitação, ou de uma consulta que mudou de nome, não invalida nada e não dá erro: a tela fica velha depois da ação.
// Em apps/web/src, a 1.ª chave literal de `invalidateQueries`, `refetchQueries` e `removeQueries` precisa aparecer como 1.ª chave de alguma consulta:
//   - `queryKey: ["x", …]`, `useListaPaginada(["x", …])`, `setQueryData(["x", …])` / `getQueryData(["x", …])`;
//   - uma constante ou fábrica de chave (nome com `chave`, `key` ou `QK_`): `const QK_CENTROS = ["centros-custo"]`, `const chaveX = (id) => ["x", id]`.
// Também confere a lista literal da mesma linha: `for (const k of ["a", "b"]) qc.invalidateQueries({ queryKey: [k] })` vale para "a" e "b".
// - Comentário não conta (o `tira` do varredor); `.test.` fica de fora; chave por variável (`[rota]`, `chave`) não é conferida.
// - Quando a consulta monta a chave por variável (`[tipo, "lista", …]` com `tipo` = "pagar"/"receber"), escreva
//   `// chave-dinamica: <onde a consulta monta a chave>` na linha da chave, na da chamada ou na de cima (sem o «onde» não vale). O marcador vale para a chamada inteira: num laço com várias chaves, confira as outras à mão.
// - Teto por arquivo em scripts/check-chaves-consulta.teto.json (arquivo -> { max, motivo }), vazio (meta zero): ponto novo reprova, e o teto só desce.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const SRC = "apps/web/src";
const TESTE = /\.test\.tsx?$/;
const MARCADOR = /\/\/\s*chave-dinamica:\s*\S/;
// A chave dentro do objeto de uma chamada de invalidação: o `[^{}]*?` impede que uma chave de outro objeto (aninhado) seja lida como esta.
const INVALIDACAO = /\b(?:invalidateQueries|refetchQueries|removeQueries)\(\s*\{\s*[^{}]*?queryKey:\s*\[/g;
// Primeira chave literal de um array: aspas simples, duplas ou crase sem `${` (chave montada por texto não é conferida).
const PRIMEIRA = /^\s*(["'`])([^"'`$\\\n]+)\1/;
// O que vem antes de `[` para o array ser a chave de uma consulta (e não uma lista qualquer de textos).
const CONTEXTO_DE_CHAVE = new RegExp(
  [
    String.raw`(?:queryKey:|useListaPaginada\(|(?:set|get|ensure)QueryData\(|fetchQuery\(|prefetchQuery\()`,
    // `const QK_X = [`, `const chaveX: QueryKey = [`, `const chaveX = (id: string) => [`, `chave: [` em objeto não entra de propósito
    String.raw`\b\w*(?:chave|key|QK_)\w*(?:\s*:[^=\n]+?)?\s*=\s*(?:\([^)]*\)\s*(?::[^=\n]+?)?=>\s*)?(?:\(\s*)?`,
  ].map((p) => `(?:${p})`).join("|") + String.raw`\s*$`,
  "i",
);
const LISTA_DA_LINHA = (nome) => new RegExp(String.raw`(?:\bof\s*\[([^\]]*)\]|\[([^\]]*)\]\s*\.(?:map|forEach)\(\s*\(?\s*${nome}\b)`);

const textos = (lista) => [...lista.matchAll(/(["'`])([^"'`$\\\n]+)\1/g)].map((m) => m[2]);

/**
 * Chaves de uma fonte: { definidas: Set<chave>, invalidacoes: [{ chave, linha, marcada }] }.
 * `definidas` são as 1.ªs chaves literais de consulta; `invalidacoes` as de `invalidateQueries|refetchQueries|removeQueries`.
 */
export function chavesDe(fonte) {
  const t = tira(fonte);
  const bruto = fonte.split("\n");
  const linhaDe = (i) => t.slice(0, i).split("\n").length;
  const marcada = (...linhas) => linhas.some((l) => MARCADOR.test(bruto[l - 1] ?? "") || MARCADOR.test(bruto[l - 2] ?? ""));
  const definidas = new Set();
  const invalidacoes = [];
  const dentroDeInvalidacao = new Set();
  for (const m of t.matchAll(INVALIDACAO)) {
    const abre = m.index + m[0].length - 1; // posição do `[`
    dentroDeInvalidacao.add(abre);
    const resto = t.slice(abre + 1);
    const linhaCall = linhaDe(m.index);
    const linhaChave = linhaDe(abre);
    const ok = marcada(linhaCall, linhaChave);
    const lit = PRIMEIRA.exec(resto);
    if (lit) {
      invalidacoes.push({ chave: lit[2], linha: linhaChave, marcada: ok });
      continue;
    }
    const variavel = /^\s*([A-Za-z_$][\w$]*)\s*\]/.exec(resto); // `[k]` num laço sobre uma lista literal da mesma linha
    if (!variavel) continue;
    const inicioLinha = t.lastIndexOf("\n", m.index) + 1;
    const lista = LISTA_DA_LINHA(variavel[1]).exec(t.slice(inicioLinha, abre));
    for (const chave of textos(lista?.[1] ?? lista?.[2] ?? "")) invalidacoes.push({ chave, linha: linhaChave, marcada: ok });
  }
  for (const m of t.matchAll(/\[(?=\s*["'`])/g)) {
    if (dentroDeInvalidacao.has(m.index)) continue;
    const lit = PRIMEIRA.exec(t.slice(m.index + 1));
    if (lit && CONTEXTO_DE_CHAVE.test(t.slice(Math.max(0, m.index - 200), m.index))) definidas.add(lit[2]);
  }
  return { definidas, invalidacoes };
}

/** `fontes`: { rel: texto }. Devolve as invalidações sem consulta nem marcador: { rel: ["rel:linha chave"] }. */
export function orfas(fontes) {
  const todas = {};
  const definidas = new Set();
  for (const [rel, fonte] of Object.entries(fontes)) {
    const c = chavesDe(fonte);
    for (const d of c.definidas) definidas.add(d);
    todas[rel] = c.invalidacoes;
  }
  const uso = {};
  for (const [rel, lista] of Object.entries(todas))
    for (const i of lista) if (!i.marcada && !definidas.has(i.chave)) (uso[rel] ??= []).push(`${rel}:${i.linha} "${i.chave}"`);
  return uso;
}

/** Confere a raiz do repositório; devolve { erros, avisos, total, porArquivo }. */
export function verificar(raiz, teto = lerTeto(join(raiz, "scripts", "check-chaves-consulta.teto.json"))) {
  const base = join(raiz, SRC);
  const fontes = {};
  for (const arq of arquivosDe(base, { excluir: TESTE })) fontes[`${SRC}/${relative(base, arq).split("\\").join("/")}`] = readFileSync(arq, "utf8");
  const uso = orfas(fontes);
  const { erros, avisos } = compararComTeto(uso, teto, {
    acima: (arq, l, max) => `${arq}: ${l.length} chave(s) invalidada(s) que nenhuma consulta usa como 1.ª chave, o teto é ${max}. Confira o nome da chave da consulta (\`queryKey: [...]\`); se a consulta monta a chave por variável, escreva \`// chave-dinamica: <onde a consulta monta a chave>\` na linha ou na de cima.\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: ${l.length} chave(s) órfã(s), o teto é ${max}; baixe o teto em scripts/check-chaves-consulta.teto.json.`,
    sumiu: (arq) => `${arq}: nenhuma chave órfã; tire do teto em scripts/check-chaves-consulta.teto.json.`,
  });
  return { erros, avisos, total: Object.values(uso).reduce((a, b) => a + b.length, 0), porArquivo: uso };
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const r = verificar(join(dirname(fileURLToPath(import.meta.url)), ".."));
  if (imprimir(r)) process.exit(1);
  console.log(`check-chaves-consulta: ok (${r.total} chave(s) órfã(s) no teto, nenhuma nova)`);
}
