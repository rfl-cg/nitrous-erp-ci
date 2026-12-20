#!/usr/bin/env node
// Guarda do QUAL-44 (UX-54): o `confirm` do `useConfirm` que apaga, cancela ou desfaz sai vermelho (4.º argumento `true` = `perigo`).
// A caixa azul de «Excluir» faz o clique distraído valer tanto quanto o consciente; o UX-54 levou os 8 pontos que faltavam a `perigo`
// e esta guarda impede o nono. O `check-dialogos` (UI-11) só barra o `window.confirm` do navegador; aqui é o `confirm(` do hook.
// - Reprova `confirm(título, texto, rótulo[, perigo])` em apps/web/src cujo título ou rótulo (1.º e 3.º argumentos, ao menos o começo
//   do texto literal ou do template) começa com `Excluir`, `Apagar`, `Remover`, `Revogar`, `Descartar`, `Inativar`, `Desativar`,
//   `Estornar`, `Desfazer` ou `Cancelar <algo>` (o `Cancelar` puro é o botão de voltar) e não tem o 4.º argumento (ou ele é `false`).
// - Lê a chamada em várias linhas (`argumentosDaChamada` de lib/varredor.mjs: balanceia `()`, `[]`, `{}`, textos e `${…}`).
// - Decisão que fica azul de propósito (troca, adoção, fechamento, aplicação) não começa com esses verbos e passa sozinha. Se um
//   texto com esses verbos não for destrutivo, escreva `// perigo:ok <motivo>` na linha da chamada ou na de cima (sem motivo não vale).
// - Sem teto: qualquer ponto novo reprova (o UX-54 zerou os 8 de hoje; por isso não há `.teto.json`).
// Limite: título ou rótulo que não começa com texto literal (variável, ternário: `confirm(titulo, texto, "Excluir")` vale pelo rótulo;
// `confirm(a ? "Excluir" : "Voltar", …)` passa sem ser visto), e outro verbo destrutivo fora da lista; o revisor confere.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { argumentosDaChamada, arquivosDe, tira } from "./lib/varredor.mjs";

const SRC = "apps/web/src";
const TESTE = /\.test\.tsx?$|\.d\.ts$/;
// `confirm(` e `confirmar.confirm(`; nunca `window.confirm(` (check-dialogos), `.confirm(` de outro objeto, nem a declaração `function confirm(`.
const CHAMADA = /(?<![\w$.])(?<!function\s)(?:\w+\.)?confirm\(/g;
const PARAMETRO = /^\s*\w+\??\s*:[^:]/; // `confirm(titulo: string, …)` num tipo ou assinatura
const VERBO = /^(?:Excluir|Apagar|Remover|Revogar|Descartar|Inativar|Desativar|Estornar|Desfazer|Cancelar +[a-zà-ú§])/;
const MARCADOR = /(?:\/\/|\/\*)\s*perigo:ok\s+(?!\*\/)\S/; // o motivo é obrigatório: `ok */` não vale

/** Começo do texto literal de um argumento (`"…"`, `'…'`, `` `…` ``); `§` marca onde um `${…}` o corta. Vazio se não começa com texto. */
function inicioLiteral(arg) {
  const a = arg.trim();
  const aspa = a[0];
  if (aspa !== '"' && aspa !== "'" && aspa !== "`") return "";
  let s = "";
  for (let i = 1; i < a.length && a[i] !== aspa; i++) {
    if (a[i] === "\\") s += a[++i] ?? "";
    else if (aspa === "`" && a[i] === "$" && a[i + 1] === "{") return `${s}§`;
    else s += a[i];
  }
  return s;
}

const linhaDe = (t, pos) => t.slice(0, pos).split("\n").length;

/** Chamadas de `confirm` destrutivas sem `perigo`: [{ linha, trecho }]. `fonte` é o texto do arquivo. */
export function achar(fonte) {
  const t = tira(fonte);
  const naoTexto = tira(fonte, { semTextos: true }); // o mesmo tamanho: `confirm(` dentro de um texto não é chamada
  const bruto = fonte.split("\n");
  const achados = [];
  for (const m of naoTexto.matchAll(CHAMADA)) {
    const r = argumentosDaChamada(t, m.index + m[0].length - 1);
    if (!r || r.args.length < 2 || PARAMETRO.test(r.args[0].texto)) continue;
    const [titulo, , rotulo, perigo] = r.args;
    const destrutivo = [titulo, rotulo].some((a) => a && VERBO.test(inicioLiteral(a.texto)));
    if (!destrutivo || (perigo && perigo.texto.trim() !== "false")) continue;
    const linha = linhaDe(t, m.index);
    if ([linha - 1, linha].some((n) => MARCADOR.test(bruto[n - 1] ?? ""))) continue;
    achados.push({ linha, trecho: (bruto[linha - 1] ?? "").trim().slice(0, 140) });
  }
  return achados;
}

/** Confere a raiz do repositório; devolve a lista de erros (`arquivo:linha trecho`). */
export function verificar(raiz) {
  const base = join(raiz, SRC);
  const erros = [];
  for (const arq of arquivosDe(base, { excluir: TESTE })) {
    const rel = `${SRC}/${relative(base, arq).split("\\").join("/")}`;
    for (const x of achar(readFileSync(arq, "utf8"))) erros.push(`${rel}:${x.linha} ${x.trecho}`);
  }
  return erros;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const erros = verificar(join(dirname(fileURLToPath(import.meta.url)), ".."));
  if (erros.length) {
    console.error(`check-confirm-perigo: ${erros.length} confirmação(ões) que apaga/cancela/desfaz sem \`perigo\`. Passe \`true\` no 4.º argumento de \`confirm(título, texto, rótulo, true)\` (vermelho), ou escreva \`// perigo:ok <motivo>\` na linha de cima.\n  ${erros.join("\n  ")}`);
    process.exit(1);
  }
  console.log("check-confirm-perigo: ok (todo confirm que apaga, cancela ou desfaz está em `perigo`)");
}
