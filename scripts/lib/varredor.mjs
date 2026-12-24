import { readdirSync, statSync } from "node:fs";
import { join } from "node:path";

// Varredor de código TS/TSX para as guardas (`scripts/check-*.mjs`): DUP-35. Um só lugar para «tirar o que não é código».
// Também traz o andador de pastas `arquivosDe` (DUP-35b): antes, onze guardas tinham o seu `function* arquivos(dir)`.
// Antes, check-dialogos tinha o seu `tira` e check-msgerro um removedor por regex que cortava `//` dentro de texto.

/**
 * Tira os comentários e devolve um texto do mesmo tamanho (as quebras de linha e as colunas ficam, para contar linhas).
 * - `// ...` e `/* ... *\/` viram espaços.
 * - Textos entre aspas e *template literals* ficam como estão: um `//` dentro deles não corta a linha.
 * - Literais de expressão regular (`/confirm(o|a)/`) são apagados: o conteúdo não é código.
 *   Com `{ manterRegex: true }` o literal fica (QUAL-12: a guarda da vírgula lê `/\./g`); as flags sempre ficam.
 * - Com `{ semTextos: true }` (ROB-59) o conteúdo dos textos entre aspas também vira espaços (as aspas e as quebras de linha ficam):
 *   quem procura uma chamada não a acha dentro de um texto.
 * - Com `{ semTextos: true, manterInterpolacao: true }` (QUAL-58) o `${…}` de um template continua sendo código (também sem os textos
 *   dele, inclusive template dentro de template); só o texto do template vira espaços.
 * - `//` logo depois de `:` (`http://x`, em texto de JSX ou fora de aspas) não é comentário e fica.
 *   Limite documentado: `cond ? a ://comentário` (sem espaço depois do `:`) é lido como texto, não como comentário.
 */
export function tira(src, { manterRegex = false, semTextos = false, manterInterpolacao = false } = {}) {
  let out = "";
  let i = 0;
  while (i < src.length) {
    const c = src[i];
    const d = src[i + 1];
    if (c === "/" && d === "/" && src[i - 1] === ":") {
      out += "//"; // `http://x` em texto de JSX: não é comentário nem regex
      i += 2;
    } else if (c === "/" && d === "/") {
      while (i < src.length && src[i] !== "\n") { out += " "; i++; }
    } else if (c === "/" && d === "*") {
      const fim = src.indexOf("*/", i + 2);
      const stop = fim < 0 ? src.length : fim + 2;
      out += src.slice(i, stop).replace(/[^\n]/g, " ");
      i = stop;
    } else if (c === "/" && d !== ">" && src[i - 1] !== "<" && (/(?:[(,=:[!&|?{;]|=>|\breturn)$/.test(out.trimEnd()) || out.trim() === "")) {
      // Literal de expressão regular: o conteúdo não é código; some com ele.
      let j = i + 1;
      let classe = false;
      while (j < src.length && src[j] !== "\n" && (classe || src[j] !== "/")) {
        if (src[j] === "\\" && src[j + 1] !== "\n") j++;
        else if (src[j] === "[") classe = true;
        else if (src[j] === "]") classe = false;
        j++;
      }
      // Sem `/` final na mesma linha não é regex (é divisão): o `/` fica e a leitura segue. Nunca come a quebra de linha.
      if (src[j] === "/") {
        out += manterRegex ? src.slice(i, j + 1) : " ".repeat(j + 1 - i);
        i = j + 1;
      } else {
        out += c;
        i++;
      }
    } else if (c === '"' || c === "'" || c === "`") {
      out += c;
      i++;
      const texto = (ch) => (semTextos && ch !== "\n" ? " " : ch);
      while (i < src.length && src[i] !== c) {
        if (c === "`" && semTextos && manterInterpolacao && src[i] === "$" && src[i + 1] === "{") {
          const fim = fimDaChave(src, i + 1);
          out += "${" + tira(src.slice(i + 2, fim), { manterRegex, semTextos, manterInterpolacao });
          if (fim < src.length) out += "}";
          i = fim + 1;
          continue;
        }
        if (src[i] === "\\") { out += texto(src[i++]); }
        if (c !== "`" && src[i] === "\n") break;
        out += texto(src[i++]);
      }
      if (i < src.length) out += src[i++];
    } else {
      out += c;
      i++;
    }
  }
  return out;
}

/**
 * Andador de pastas das guardas: devolve o caminho de cada arquivo sob `dir` (recursivo, em ordem alfabética).
 * - `extensoes`: regex testada no nome do arquivo (padrão: `.ts` e `.tsx`).
 * - `excluir`: regex testada no nome do arquivo para pular (ex.: `/\.test\./` tira os testes).
 * - `pastasIgnoradas`: nomes de pasta que não se desce (padrão: `node_modules`).
 * Pasta inexistente lança o erro do `readdirSync`; a guarda que tolera pasta faltando faz `try/catch` em volta.
 */
export function* arquivosDe(dir, { extensoes = /\.tsx?$/, excluir = null, pastasIgnoradas = ["node_modules"] } = {}) {
  for (const nome of readdirSync(dir).sort()) {
    const p = join(dir, nome);
    if (statSync(p).isDirectory()) {
      if (!pastasIgnoradas.includes(nome)) yield* arquivosDe(p, { extensoes, excluir, pastasIgnoradas });
    } else if (extensoes.test(nome) && !(excluir && excluir.test(nome))) yield p;
  }
}

/** Fim da abertura de uma tag JSX que começa antes de `ini` (o `>` fora de chaves e de textos, e que não é o de `=>`), ou -1. */
export function fimDaTag(src, ini) {
  let chaves = 0;
  let aspas = null;
  for (let i = ini; i < src.length; i++) {
    const c = src[i];
    if (aspas) {
      if (c === aspas && src[i - 1] !== "\\") aspas = null;
    } else if (c === '"' || c === "'" || c === "`") aspas = c;
    else if (c === "{") chaves++;
    else if (c === "}") chaves--;
    else if (c === ">" && chaves === 0 && src[i - 1] !== "=") return i;
  }
  return -1;
}

// Andadores de chamada e de `for` (TEST-62, generalizados no TEST-76 para a regra `larguras`; QUAL-44 trouxe os argumentos da chamada):
// servem a quem lê um trecho num texto já sem comentários (`tira`).
/** Índice da aspa que fecha o texto aberto em `ini` (`"`, `'` ou `` ` ``); `\` pula o caractere; no template, `${…}` é código e pode ter outros textos. */
function fimDoTexto(texto, ini) {
  const aspa = texto[ini];
  let i = ini + 1;
  for (; i < texto.length && texto[i] !== aspa; i++) {
    if (texto[i] === "\\") i++;
    else if (aspa === "`" && texto[i] === "$" && texto[i + 1] === "{") i = fimDaChave(texto, i + 1);
  }
  return i;
}

/** Índice do `}` que fecha o `{` em `abre`, pulando textos (e o `${…}` dentro de template); `texto.length` se não fecha. */
function fimDaChave(texto, abre) {
  let prof = 0;
  for (let i = abre; i < texto.length; i++) {
    const c = texto[i];
    if (c === '"' || c === "'" || c === "`") i = fimDoTexto(texto, i);
    else if (c === "{") prof++;
    else if (c === "}" && --prof === 0) return i;
  }
  return texto.length;
}

/** Posição do `}` que fecha o `{` em `abre` (o texto já sem comentários); -1 se não fecha. Textos e templates (com `${…}`) são pulados. */
export function fechaChave(texto, abre) {
  const fim = fimDaChave(texto, abre);
  return fim >= texto.length ? -1 : fim;
}

/**
 * Argumentos da chamada cujo `(` está em `abre` (o texto já sem comentários; a chamada pode ocupar várias linhas): `{ args, fim }`, com
 * `args` = [{ ini, fim, texto }] (posições no `texto`, o `texto` sem `trim`) e `fim` = posição do `)`; `null` se a chamada não fecha.
 * A vírgula só separa no nível da própria chamada: `()`, `[]`, `{}`, textos e templates (`${a ? "x" : `${y}`}`) são pulados. Vírgula final não gera argumento.
 */
export function argumentosDaChamada(texto, abre) {
  const args = [];
  let prof = 0;
  let ini = abre + 1;
  const poe = (fim) => {
    const t = texto.slice(ini, fim);
    if (t.trim()) args.push({ ini, fim, texto: t });
  };
  for (let i = abre; i < texto.length; i++) {
    const c = texto[i];
    if (c === '"' || c === "'" || c === "`") i = fimDoTexto(texto, i);
    else if (c === "(" || c === "[" || c === "{") prof++;
    else if (c === ")" || c === "]" || c === "}") {
      if (--prof === 0) {
        poe(i);
        return { args, fim: i };
      }
    } else if (c === "," && prof === 1) {
      poe(i);
      ini = i + 1;
    }
  }
  return null;
}

/** Fim do corpo do `for` que começa em `ini` (o `for (`): o `}` do bloco ou o fim da instrução sem chaves; -1 se não acha. */
export function fimDoFor(texto, ini) {
  let i = texto.indexOf("(", ini);
  for (let prof = 0; i < texto.length; i++) {
    if (texto[i] === "(") prof++;
    else if (texto[i] === ")" && --prof === 0) break;
  }
  if (i >= texto.length) return -1;
  const resto = texto.slice(i + 1);
  const abre = i + 1 + resto.search(/\S/);
  if (resto.search(/\S/) < 0) return -1;
  if (texto[abre] === "{") return fechaChave(texto, abre);
  if (/^for\b/.test(texto.slice(abre))) return fimDoFor(texto, abre); // `for (…) for (…) { … }` encadeados: o corpo é o do último
  const ponto = texto.indexOf(";", abre); // `for (…) await test.step(…, () => …);` numa instrução só
  return ponto < 0 ? texto.length : ponto;
}
