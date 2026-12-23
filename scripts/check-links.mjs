#!/usr/bin/env node
// Guarda do SEG-34: `href={…}` que lê um campo de endereço (permalink, link, url…) vindo da API só passa por `linkWeb(…)`
// (apps/web/src/lib/links.ts: só http(s), sem usuário). React escapa o valor mas não barra `javascript:` nem `data:`.
// Endereço que NÓS montamos (navegar_url, url_webcal, link de cobrança…) fica no teto de scripts/check-links.teto.json:
// arquivo -> { max, motivo }. O teto só desce. `// link-web:ok <motivo>` na linha libera um ponto.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const PASTAS = ["apps/web/src"];
const IGNORADOS = ["apps/web/src/lib/links.ts"];
const HREF = /\bhref=\{([^}]*)\}/g;
const CAMPO = /permalink|link|url/i;
// Chamada de função (linkWhatsApp(…), telefoneLink(…), linkNavegar(…)) é endereço montado por helper nosso; o guarda olha o campo lido da resposta.

/** Linhas com `href={campo de endereço}` sem `linkWeb(`: [{ linha, trecho }]. */
export function analisar(fonte) {
  const linhas = tira(fonte).split("\n");
  const orig = fonte.split("\n");
  const achados = [];
  linhas.forEach((l, i) => {
    if (/link-web:ok\s+\S/.test(orig[i])) return;
    for (const m of l.matchAll(HREF)) {
      if (CAMPO.test(m[1]) && !m[1].includes("(")) {
        achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
        break;
      }
    }
  });
  return achados;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const teto = lerTeto(join(raiz, "scripts", "check-links.teto.json"));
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
    novo: (arq, l) => `${arq}: ${l.length} href de endereço sem linkWeb(). Use linkWeb (apps/web/src/lib/links.ts) ou, se o endereço é montado por nós, registre em scripts/check-links.teto.json.\n  ${l.join("\n  ")}`,
    acima: (arq, l, max) => `${arq}: ${l.length} href(s), o teto é ${max}. Use linkWeb.\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: usa ${l.length}, o teto é ${max}; baixe o teto em scripts/check-links.teto.json.`,
    sumiu: (arq) => `${arq}: sem pontos; tire do teto em scripts/check-links.teto.json.`,
  });
  if (imprimir(resultado)) process.exit(1);
  console.log("check-links: ok (href de endereço da API só por linkWeb)");
}
