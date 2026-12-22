// Regra `pagina-erros` do corredor de roteiros (TEST-77): a vigia dos erros de JavaScript da página mora em e2e/tests/helpers/erros-pagina.ts
// (`vigiarErrosDaPagina`, `abrirPaginaVigiada`, `fecharSemErros`). Eram 37 specs escrevendo à mão `const erros: string[] = []; page.on("pageerror", (e) => erros.push(e.message))`
// e, no fim, `expect(erros).toEqual([])`. Reprova, fora do dono, o `.on("pageerror", …)` (também `.once` e `.addListener`; comentário não conta).
// Exceção: `// roteiro:pagina-erros:ok motivo` na linha ou na de cima, para o spec que **testa** o relato de erro de JS e precisa do evento cru.
import { tira } from "../varredor.mjs";

export const nome = "pagina-erros";
export const liberacao = /\/\/\s*roteiro:pagina-erros:ok[ \t]+\S/;
export const donos = ["e2e/tests/helpers/erros-pagina.ts"];
export const orientacao = "Use abrirPaginaVigiada(browser) / vigiarErrosDaPagina(page, { prefixo? }) e fecharSemErros(page, erros) de ./helpers/erros-pagina; a vigia do pageerror mora só lá.";

const OUVIR = /\.\s*(?:on|once|addListener)\s*\(\s*["'`]pageerror["'`]/g;

/** Achados: quem ouve o evento `pageerror` à mão (uma vez por linha): [{ linha, trecho }]. */
export function analisar(fonte) {
  const orig = fonte.split("\n");
  const limpo = tira(fonte);
  const achados = new Map();
  for (const m of limpo.matchAll(OUVIR)) {
    const linha = limpo.slice(0, m.index).split("\n").length;
    achados.set(linha, { linha, trecho: orig[linha - 1].trim().slice(0, 140) });
  }
  return [...achados.values()];
}
