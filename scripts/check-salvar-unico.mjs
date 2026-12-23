#!/usr/bin/env node
// Guarda do QUAL-42 (ROB-84): `<button onClick={salvar|gravar|enviar|criar|confirmar|emitir}>` sem `disabled` em apps/web/src. A função é
// `async` e, sem trava, o duplo clique (ou o toque repetido de quem não vê resposta) manda dois pedidos: onde o nome é livre entram dois
// cadastros iguais; onde é único, o 2.º volta 409 depois de o 1.º ter dado certo. O `disabled={salvando}` sozinho só vale depois do
// re-render, então a trava é a do `useAcaoUnica` (`ui/useAcaoUnica.ts`: `const { executar, ocupado } = useAcaoUnica(salvar)`;
// `onClick={executar}` e `disabled={ocupado}`).
// - A abertura da tag pode ter várias linhas (o fim é o `>` fora de `{}` e de texto); comentário não conta (o `tira` do varredor);
//   `.test.` fica de fora.
// - Se o botão não precisar da trava (a função é síncrona, ou a rota já tem `useIntencao`), escreva `// salvar-unico:ok <motivo>` (ou
//   `{/* salvar-unico:ok <motivo> */}`) na linha da abertura, na de cima ou na do `onClick` (sem motivo não vale).
// - Teto por arquivo em scripts/check-salvar-unico.teto.json (arquivo -> { max, motivo }): botão novo reprova, e o teto só desce.
// Limite: a função com outro nome (`onClick={aoSalvar}`) ou o `<Button>` de outro componente passam sem ser vistos; o revisor confere.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const SRC = "apps/web/src";
const TESTE = /\.test\.tsx?$/;
const ABERTURA = /<button\b/g;
const ONCLICK = /\bonClick=\{\s*(?:salvar|gravar|enviar|criar|confirmar|emitir)\s*\}/;
const DISABLED = /(?<![-\w])disabled\b/;
const MARCADOR = /(?:\/\/|\/\*)\s*salvar-unico:ok\s+(?!\*\/)\S/; // o motivo é obrigatório: `ok */` não vale

/** Posição do `>` que fecha a abertura da tag que começa em `ini` (fora de `{}` e de texto entre aspas); -1 se não fecha. */
function fimDaAbertura(t, ini) {
  let prof = 0;
  for (let i = ini; i < t.length; i++) {
    const c = t[i];
    if (c === '"' || c === "'" || c === "`") {
      for (i++; i < t.length && t[i] !== c; i++) if (t[i] === "\\") i++;
    } else if (c === "{") prof++;
    else if (c === "}") prof--;
    else if (c === ">" && prof === 0 && t[i - 1] !== "=") return i;
  }
  return -1;
}

const linhaDe = (t, pos) => t.slice(0, pos).split("\n").length;

/** Linhas (1-based) dos `<button` com `onClick={salvar|…}` sem `disabled` e sem `// salvar-unico:ok <motivo>`. Uma por botão. */
export function achar(fonte) {
  const t = tira(fonte);
  const bruto = fonte.split("\n");
  const linhas = [];
  for (const m of t.matchAll(ABERTURA)) {
    const fim = fimDaAbertura(t, m.index);
    if (fim < 0) continue;
    const abertura = t.slice(m.index, fim + 1);
    const om = ONCLICK.exec(abertura);
    if (!om || DISABLED.test(abertura)) continue;
    const l = linhaDe(t, m.index);
    const lOnClick = linhaDe(t, m.index + om.index);
    const liberado = [l - 1, l, lOnClick].some((n) => MARCADOR.test(bruto[n - 1] ?? ""));
    if (!liberado) linhas.push(l);
  }
  return linhas;
}

/** Confere a raiz do repositório; devolve { erros, avisos, total, porArquivo }. */
export function verificar(raiz, teto = lerTeto(join(raiz, "scripts", "check-salvar-unico.teto.json"))) {
  const base = join(raiz, SRC);
  const uso = {};
  for (const arq of arquivosDe(base, { excluir: TESTE })) {
    const rel = `${SRC}/${relative(base, arq).split("\\").join("/")}`;
    for (const l of achar(readFileSync(arq, "utf8"))) (uso[rel] ??= []).push(`${rel}:${l}`);
  }
  const { erros, avisos } = compararComTeto(uso, teto, {
    acima: (arq, l, max) => `${arq}: ${l.length} botão(ões) \`onClick={salvar|…}\` sem \`disabled\`, o teto é ${max}. Use \`const { executar, ocupado } = useAcaoUnica(salvar)\` (ui/useAcaoUnica.ts) com \`onClick={executar}\` e \`disabled={ocupado}\`, ou escreva \`// salvar-unico:ok <motivo>\`.\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: ${l.length} botão(ões) sem trava, o teto é ${max}; baixe o teto em scripts/check-salvar-unico.teto.json.`,
    sumiu: (arq) => `${arq}: nenhum botão sem trava; tire do teto em scripts/check-salvar-unico.teto.json.`,
  });
  return { erros, avisos, total: Object.values(uso).reduce((a, b) => a + b.length, 0), porArquivo: uso };
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const r = verificar(join(dirname(fileURLToPath(import.meta.url)), ".."));
  if (imprimir(r)) process.exit(1);
  console.log(`check-salvar-unico: ok (${r.total} botão(ões) sem trava no teto, nenhum novo)`);
}
