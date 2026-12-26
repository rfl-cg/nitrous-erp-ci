#!/usr/bin/env node
// Guarda do DUP-224: a pergunta «veio erro de campo?» (`Object.keys(e.fields).length`) e o mapa «campos da API ou a mensagem» saem de
// `temErrosDeCampo(e)` e `errosDeCampos(e, campo?)` (apps/web/src/lib/erro.ts), sem a conta escrita à mão em cada tela (eram 51 pontos).
// - Só `lib/erro.ts` conta as chaves de `fields`; `Object.keys(x.fields)` sem `.length` (a lista dos campos, ex.: `passoDoErro`) passa.
// - Comentário não conta (o `tira` do varredor); `.test.` fica de fora.
// - Se um ponto precisar mesmo da conta, escreva `// campos:ok <motivo>` na linha ou na de cima (sem motivo não vale).
// - Teto por arquivo em scripts/check-campos-erro.teto.json (arquivo -> { max, motivo }), hoje vazio (meta zero): ponto novo reprova, e o teto só desce.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const SRC = "apps/web/src";
const TESTE = /\.test\.tsx?$/;
const DONO = `${SRC}/lib/erro.ts`; // onde mora a conta
const CONTA = /Object\.keys\(\s*[\w.?]+\.fields\s*\)\.length/g;
const MARCADOR = /\/\/\s*campos:ok\s+\S/;

/** Linhas (1-based) de `fonte` com `Object.keys(x.fields).length`, fora de comentário e sem `// campos:ok <motivo>` na linha ou na de cima. Uma por ponto. */
export function achar(fonte) {
  const t = tira(fonte);
  const bruto = fonte.split("\n");
  const linhas = [];
  for (const m of t.matchAll(CONTA)) {
    const l = t.slice(0, m.index).split("\n").length;
    if (MARCADOR.test(bruto[l - 1] ?? "") || MARCADOR.test(bruto[l - 2] ?? "")) continue;
    linhas.push(l);
  }
  return linhas;
}

/** Confere a raiz do repositório; devolve { erros, avisos, total, porArquivo }. */
export function verificar(raiz, teto = lerTeto(join(raiz, "scripts", "check-campos-erro.teto.json"))) {
  const base = join(raiz, SRC);
  const uso = {};
  for (const arq of arquivosDe(base, { excluir: TESTE })) {
    const rel = `${SRC}/${relative(base, arq).split("\\").join("/")}`;
    if (rel === DONO) continue;
    for (const l of achar(readFileSync(arq, "utf8"))) (uso[rel] ??= []).push(`${rel}:${l}`);
  }
  const { erros, avisos } = compararComTeto(uso, teto, {
    acima: (arq, l, max) => `${arq}: ${l.length} \`Object.keys(x.fields).length\`, o teto é ${max}. Use \`temErrosDeCampo(e)\` ou \`errosDeCampos(e, campo?)\` (lib/erro.ts) ou escreva \`// campos:ok <motivo>\` na linha ou na de cima.\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: ${l.length} \`Object.keys(x.fields).length\`, o teto é ${max}; baixe o teto em scripts/check-campos-erro.teto.json.`,
    sumiu: (arq) => `${arq}: nenhuma conta de erro de campo; tire do teto em scripts/check-campos-erro.teto.json.`,
  });
  return { erros, avisos, total: Object.values(uso).reduce((a, b) => a + b.length, 0), porArquivo: uso };
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const r = verificar(join(dirname(fileURLToPath(import.meta.url)), ".."));
  if (imprimir(r)) process.exit(1);
  console.log(`check-campos-erro: ok (${r.total} \`Object.keys(x.fields).length\` no teto, nenhum novo)`);
}
