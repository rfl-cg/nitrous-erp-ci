#!/usr/bin/env node
// Guarda do A11Y-19: o controle que é o 1.º filho de um `<Field error=…>` precisa dizer ao leitor de tela que está com erro.
// `Input`, `Select` e `Textarea` de apps/web/src/ui/ui.tsx leem o contexto do `Field` e põem `aria-invalid` e `aria-describedby`
// (só com erro); um `<input>` ou `<textarea>` cru nessa posição não diz nada (WCAG 3.3.1 e 4.1.2). Sem teto: reprova qualquer um.
// Fora da regra: checkbox, radio, hidden, readOnly (não recebem o erro) e `type="file"` (que não pode ser controlado: passe `errorId` no
// `Field` e `aria-invalid`/`aria-describedby` à mão, como em financeiro/BancoApiSecao.tsx).
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { arquivosDe, fimDaTag, tira } from "./lib/varredor.mjs";

const PASTA = "apps/web/src";
const DISPENSA = /\btype\s*=\s*["'](?:checkbox|radio|hidden|file)["']|\breadOnly\b|\baria-describedby\s*=/;

/** Linhas (1-based) dos `<input>`/`<textarea>` crus que abrem um `<Field error=…>`. */
export function achar(fonte) {
  const limpo = tira(fonte);
  const achados = [];
  for (const m of limpo.matchAll(/<Field\b[^>]*?\berror=/g)) {
    const fim = fimDaTag(limpo, m.index + 6);
    if (fim < 0) continue;
    const resto = limpo.slice(fim + 1).replace(/^\s+/, "");
    const filho = resto.match(/^<(input|textarea)(?=[\s/>])/);
    if (!filho) continue;
    const abertura = resto.slice(0, fimDaTag(resto, 1) + 1);
    if (DISPENSA.test(abertura)) continue;
    achados.push(limpo.slice(0, limpo.length - resto.length).split("\n").length);
  }
  return achados;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const erros = [];
  for (const arq of arquivosDe(join(raiz, PASTA), { excluir: /\.(d\.ts|test\.tsx?)$/ })) {
    const rel = relative(raiz, arq).replaceAll("\\", "/");
    for (const linha of achar(readFileSync(arq, "utf8"))) erros.push(`${rel}:${linha}`);
  }
  if (erros.length) {
    console.error(`check-field-erro: ${erros.length} <input>/<textarea> cru dentro de <Field error>. Use Input/Textarea de apps/web/src/ui/ui.tsx.\n  ${erros.join("\n  ")}`);
    process.exit(1);
  }
  console.log("check-field-erro: ok (nenhum <input>/<textarea> cru abre um <Field error>)");
}
