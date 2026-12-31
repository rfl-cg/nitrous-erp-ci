#!/usr/bin/env node
// Guarda do DUP-14: o link do WhatsApp (wa.me, api.whatsapp.com) é montado só em apps/web/src/lib/whatsapp.ts
// (`linkWhatsApp`, `temWhatsApp`, `abrirWhatsApp`). Montagem à mão em outro arquivo reprova.
// Caso especial de verdade fica no teto de scripts/check-whatsapp.teto.json: arquivo -> { max, motivo }. O teto só desce.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const PASTAS = ["apps/web/src", "apps/console/src"];
const IGNORADOS = ["apps/web/src/lib/whatsapp.ts"];
const PADRAO = /\bwa\.me\b|api\.whatsapp\.com|web\.whatsapp\.com\/send/;

/** Linhas que montam link do WhatsApp: [{ linha, trecho }]. */
export function analisar(fonte) {
  const linhas = tira(fonte).split("\n");
  const orig = fonte.split("\n");
  const achados = [];
  linhas.forEach((l, i) => { if (PADRAO.test(l)) achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) }); });
  return achados;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const teto = lerTeto(join(raiz, "scripts", "check-whatsapp.teto.json"));
  const uso = {};
  for (const pasta of PASTAS) {
    for (const arq of arquivosDe(join(raiz, pasta))) {
      const rel = relative(raiz, arq);
      if (IGNORADOS.includes(rel)) continue;
      const a = analisar(readFileSync(arq, "utf8"));
      if (a.length) uso[rel] = a.map((x) => `${rel}:${x.linha} ${x.trecho}`);
    }
  }
  const resultado = compararComTeto(uso, teto, {
    novo: (arq, l) => `${arq}: ${l.length} link(s) de WhatsApp à mão. Use linkWhatsApp/abrirWhatsApp (apps/web/src/lib/whatsapp.ts).\n  ${l.join("\n  ")}`,
    acima: (arq, l, max) => `${arq}: ${l.length} link(s), o teto é ${max}. Use linkWhatsApp.\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: usa ${l.length}, o teto é ${max}; baixe o teto em scripts/check-whatsapp.teto.json.`,
    sumiu: (arq) => `${arq}: sem links; tire do teto em scripts/check-whatsapp.teto.json.`,
  });
  if (imprimir(resultado)) process.exit(1);
  console.log("check-whatsapp: ok (links de WhatsApp só em lib/whatsapp.ts)");
}
