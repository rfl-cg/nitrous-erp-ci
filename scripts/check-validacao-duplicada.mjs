#!/usr/bin/env node
// Guarda do DUP-161: e-mail e dia `AAAA-MM-DD` validados à mão. O web tinha três regras de e-mail que divergiam entre si e
// cinco cópias da expressão da data. Agora o VALOR passa por apps/web/src/lib/validacao.ts (`emailValido`, `dataIsoValida`),
// que espelha `texto.EmailValido` do Go. A mensagem de erro continua de cada tela.
// Reprova, fora de lib/validacao.ts:
//   - literal de expressão regular com `@` seguido de `.test(` (e-mail);
//   - `.includes("@")` / `.indexOf("@")` (o «e-mail» que só pede um arroba);
//   - literal com `\d{4}-\d{2}-\d{2}` seguido de `.test(` (data).
// Detectar e-mail dentro de TEXTO livre (a pergunta do canal, que só avisa) não é validar: guarde a expressão numa constante
// e use `.test(` nela; a guarda só olha o literal escrito na mesma linha do `.test(`.
// Caso especial de verdade entra em scripts/check-validacao-duplicada.teto.json (arquivo -> { max, motivo }). O teto só desce.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const PASTAS = ["apps/web/src", "apps/console/src"];
const IGNORADOS = ["apps/web/src/lib/validacao.ts"];
// Literal de regex (com classes `[...]` e escapes) logo antes de `.test(`: o grupo 1 é o corpo.
const LITERAL_TESTADO = /\/((?:\\.|\[(?:\\.|[^\]\\])*\]|[^/\\\n[])+)\/[a-z]*\s*\.test\(/g;
const ARROBA_SOLTO = /\.(?:includes|indexOf)\(\s*["']@["']\s*\)/;
const DIA_ISO = /\\d\{4\}\s*-\s*\\d\{2\}\s*-\s*\\d\{2\}|\[0-9\]\{4\}-\[0-9\]\{2\}-\[0-9\]\{2\}/;

/** Linhas que validam e-mail ou data à mão: [{ linha, tipo, trecho }]. */
export function analisar(fonte) {
  const orig = fonte.split("\n");
  const achados = [];
  const semRegex = tira(fonte).split("\n");
  tira(fonte, { manterRegex: true }).split("\n").forEach((l, i) => {
    let tipo = "";
    for (const m of l.matchAll(LITERAL_TESTADO)) {
      // Literal de verdade: o `tira` comum o apaga (vira espaços). Se ficou texto, a «regex» está dentro de aspas.
      if (semRegex[i].slice(m.index, m.index + m[1].length + 2).trim() !== "") continue;
      if (m[1].includes("@")) tipo = "e-mail";
      else if (DIA_ISO.test(m[1])) tipo = "data";
      if (tipo) break;
    }
    if (!tipo && ARROBA_SOLTO.test(l)) tipo = "e-mail";
    if (tipo) achados.push({ linha: i + 1, tipo, trecho: orig[i].trim().slice(0, 140) });
  });
  return achados;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const teto = lerTeto(join(raiz, "scripts", "check-validacao-duplicada.teto.json"));
  const uso = {};
  for (const pasta of PASTAS) {
    for (const arq of arquivosDe(join(raiz, pasta))) {
      const rel = relative(raiz, arq);
      if (IGNORADOS.includes(rel)) continue;
      const a = analisar(readFileSync(arq, "utf8"));
      if (a.length) uso[rel] = a.map((x) => `${rel}:${x.linha} (${x.tipo}) ${x.trecho}`);
    }
  }
  const dica = "Use emailValido/dataIsoValida de apps/web/src/lib/validacao.ts (a mensagem de erro continua da tela).";
  const resultado = compararComTeto(uso, teto, {
    novo: (arq, l) => `${arq}: ${l.length} validação(ões) própria(s) de e-mail ou de data. ${dica}\n  ${l.join("\n  ")}`,
    acima: (arq, l, max) => `${arq}: ${l.length} validação(ões), o teto é ${max}. ${dica}\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: usa ${l.length}, o teto é ${max}; baixe o teto em scripts/check-validacao-duplicada.teto.json.`,
    sumiu: (arq) => `${arq}: sem validação própria; tire do teto em scripts/check-validacao-duplicada.teto.json.`,
  });
  if (imprimir(resultado)) process.exit(1);
  console.log("check-validacao-duplicada: ok (e-mail e data validados só por lib/validacao.ts)");
}
