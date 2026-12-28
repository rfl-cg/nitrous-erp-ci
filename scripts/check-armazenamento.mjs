#!/usr/bin/env node
// Guarda do DUP-84 (antes ROB-15, `check-pref-local`): o armazenamento do navegador passa só por apps/web/src/lib/armazenamento.ts
// (`ler`, `gravar`, `apagar`, `consumir`, `lerJson`, `gravarJson`, `consumirJson`: nunca lançam com o armazenamento bloqueado).
// `localStorage.` ou `sessionStorage.` direto em outro arquivo reprova. Exceção com motivo fica no teto de
// scripts/check-armazenamento.teto.json: arquivo -> { max, motivo }. O teto só desce (hoje zerado).
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const PASTAS = ["apps/web/src"];
const IGNORADOS = ["apps/web/src/lib/armazenamento.ts"];
const PADRAO = /\b(?:local|session)Storage\s*\??\./;

/** Linhas que usam localStorage./sessionStorage. direto: [{ linha, trecho }]. */
export function analisar(fonte) {
  const orig = fonte.split("\n");
  const achados = [];
  tira(fonte).split("\n").forEach((l, i) => { if (PADRAO.test(l)) achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) }); });
  return achados;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const teto = lerTeto(join(raiz, "scripts", "check-armazenamento.teto.json"));
  const uso = {};
  for (const pasta of PASTAS) {
    for (const arq of arquivosDe(join(raiz, pasta))) {
      const rel = relative(raiz, arq);
      if (IGNORADOS.includes(rel)) continue;
      const a = analisar(readFileSync(arq, "utf8"));
      if (a.length) uso[rel] = a.map((x) => `${rel}:${x.linha} ${x.trecho}`);
    }
  }
  if (process.argv.includes("--listar")) { for (const [k, l] of Object.entries(uso)) console.log(`${l.length}\t${k}`); process.exit(0); }
  const DICA = "Use lib/armazenamento.ts (ler/gravar/apagar/lerJson/gravarJson/consumirJson) ou lib/prefs-local.ts.";
  const resultado = compararComTeto(uso, teto, {
    novo: (arq, l) => `${arq}: ${l.length} uso(s) direto(s) de localStorage/sessionStorage. ${DICA}\n  ${l.join("\n  ")}`,
    acima: (arq, l, max) => `${arq}: ${l.length} uso(s), o teto é ${max}. ${DICA}\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: usa ${l.length}, o teto é ${max}; baixe o teto em scripts/check-armazenamento.teto.json.`,
    sumiu: (arq) => `${arq}: sem uso direto; tire do teto em scripts/check-armazenamento.teto.json.`,
  });
  if (imprimir(resultado)) process.exit(1);
  console.log("check-armazenamento: ok (localStorage/sessionStorage direto só em lib/armazenamento.ts e no teto)");
}
