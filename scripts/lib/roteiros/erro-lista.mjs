// Regra `erro-lista` do corredor de roteiros (TEST-62): o passo «500, erro, Tentar de novo» de uma tela que falha mora em
// e2e/tests/helpers/erro-lista.ts (`conferirErroDeLista`, `conferirErroSemRede`). Eram 6 specs `mobile-erro-listas*`, cada um com o seu
// `type Caso` e o mesmo laço escrito de novo. Reprova, fora do helper:
//   - `type Caso = {` num spec `mobile-erro-listas*` (o tipo é `CasoDeErro`, do helper);
//   - `falharLista(page, <caso>.api, …)` dentro de um `for`/`for await` (o laço de casos); a regra olha o `for`, não o nome do spec,
//     então um spec novo com outro nome também é pego.
// Exceção: `// roteiro:erro-lista:ok motivo` na linha ou na de cima.
import { fimDoFor, tira } from "../varredor.mjs";

export const nome = "erro-lista";
export const liberacao = /\/\/\s*roteiro:erro-lista:ok[ \t]+\S/;
export const donos = ["e2e/tests/helpers/erro-lista.ts"];
export const orientacao = "Declare os casos como CasoDeErro e chame conferirErroDeLista(page, c, { toque }) / conferirErroSemRede(page, c) de ./helpers/erro-lista dentro do test.step; o passo mora só lá.";

const TIPO_CASO = /\btype\s+Caso\s*=\s*\{/;
const FALHAR_NO_CASO = /\bfalharLista\s*\(\s*page\s*,\s*[A-Za-z_$][\w$]*\.api\b/g;
const FOR = /\bfor\s+(?:await\s*)?\(/g;

/** Achados: `type Caso` num `mobile-erro-listas*` e `falharLista(page, c.api` dentro de um `for`: [{ linha, trecho }]. */
export function analisar(fonte, caminho = "") {
  const orig = fonte.split("\n");
  const limpo = tira(fonte);
  const achados = new Map();
  const acha = (pos) => {
    const linha = limpo.slice(0, pos).split("\n").length;
    achados.set(linha, { linha, trecho: orig[linha - 1].trim().slice(0, 140) });
  };
  if (/(^|\/)mobile-erro-listas[^/]*$/.test(caminho)) {
    for (const m of limpo.matchAll(new RegExp(TIPO_CASO, "g"))) acha(m.index);
  }
  for (const f of limpo.matchAll(FOR)) {
    const fim = fimDoFor(limpo, f.index);
    if (fim < 0) continue;
    for (const m of limpo.slice(f.index, fim).matchAll(FALHAR_NO_CASO)) acha(f.index + m.index);
  }
  return [...achados.values()].sort((a, b) => a.linha - b.linha);
}
