#!/usr/bin/env node
// Guarda REG-01: registro sem contexto. `slog.Info/Warn/Error/Debug(` não diz a empresa, o usuário nem a operação; o formato
// único (api/internal/platform/registro) só preenche esses campos nas formas com `Context`. O teto, por arquivo, está em
// scripts/check-registro.teto.json (arquivo -> { max }): chamada nova sem contexto reprova, e o teto só desce (REG-06 converte
// o que existe). Comentários e textos entre aspas não casam; testes (`_test.go`) ficam de fora.
// Uso: node scripts/check-registro.mjs [--gravar]   (--gravar reescreve o teto com o uso atual, só para baixar)
import { readFileSync, writeFileSync } from "node:fs";
import { dirname, join, relative, sep } from "node:path";
import { fileURLToPath } from "node:url";
import { instrucoes } from "./check-go-externo.mjs";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { arquivosDe } from "./lib/varredor.mjs";

// argumentos entre parênteses, com até dois níveis dentro (o conteúdo dos textos já vem em branco)
const ARGS = "\\((?:[^()]|\\((?:[^()]|\\([^()]*\\))*\\))*\\)";
// `slog.`, `slog.Default().`, `slog.With(…).` e combinações
const SLOG = `(?<![\\w.])slog\\s*\\.\\s*(?:(?:Default|With|WithGroup)\\s*${ARGS}\\s*\\.\\s*)*`;
const SEM_CONTEXTO = [
  new RegExp(`${SLOG}(?:Debug|Info|Warn|Error)\\(`, "g"),
  // com «Context» no nome (ou Log/LogAttrs), mas de um contexto vazio
  new RegExp(`${SLOG}(?:(?:Debug|Info|Warn|Error)Context|Log|LogAttrs)\\(\\s*context\\s*\\.\\s*(?:Background|TODO)\\(\\)`, "g"),
];

/** Linhas de `fonte` que registram sem contexto (uma entrada por chamada). */
export function analisar(fonte) {
  const achados = [];
  for (const { linha, codigo } of instrucoes(fonte)) {
    for (const re of SEM_CONTEXTO) for (const _ of codigo.matchAll(re)) achados.push(linha);
  }
  return achados;
}

/** { erros, avisos } do uso `{ arquivo: linhas }` contra o teto. */
export function avaliar(uso, teto) {
  const dica = "use slog.InfoContext/WarnContext/ErrorContext(ctx, …), que leva empresa, usuário e código da operação";
  return compararComTeto(uso, teto, {
    acima: (k, l, max) => `${k}:${l.join(",")}: ${l.length} registro(s) sem contexto, o teto é ${max}; ${dica}.`,
    abaixo: (k, l, max) => `${k}: ${l.length} registro(s) sem contexto, o teto é ${max}; baixe o teto em scripts/check-registro.teto.json.`,
    sumiu: (k) => `${k}: já não tem registro sem contexto; tire do teto em scripts/check-registro.teto.json.`,
  });
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const aqui = dirname(fileURLToPath(import.meta.url));
  const raiz = join(aqui, "..");
  const uso = {};
  for (const f of arquivosDe(join(raiz, "api"), { extensoes: /\.go$/, excluir: /_test\.go$/ })) {
    const l = analisar(readFileSync(f, "utf8"));
    if (l.length) uso[relative(raiz, f).split(sep).join("/")] = l;
  }
  const caminho = join(aqui, "check-registro.teto.json");
  if (process.argv.includes("--gravar")) {
    const teto = Object.fromEntries(Object.entries(uso).sort(([a], [b]) => a.localeCompare(b)).map(([k, l]) => [k, { max: l.length }]));
    writeFileSync(caminho, JSON.stringify(teto, null, 2) + "\n");
  }
  if (imprimir(avaliar(uso, lerTeto(caminho)))) process.exit(1);
  console.log(`check-registro: ok (${Object.values(uso).flat().length} registros sem contexto, dentro do teto)`);
}
