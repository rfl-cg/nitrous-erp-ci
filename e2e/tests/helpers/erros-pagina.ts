import { expect, type Browser, type Page } from "@playwright/test";

/**
 * Os erros de JavaScript da página (`pageerror`) que um spec de fluxo longo guarda e confere no fim (TEST-77). Eram 37 specs
 * escrevendo à mão `const erros: string[] = []; page.on("pageerror", (e) => erros.push(e.message))` e, no fim, `expect(erros).toEqual([])`;
 * agora a vigia e a conferência moram aqui. Não é fixture global (de propósito): só os specs que pedem a vigia a recebem.
 */

/**
 * Passa a guardar a mensagem de cada `pageerror` da página. Devolve o mesmo vetor `erros`, que quem chama pode alimentar
 * com outras fontes (`console`) ou esvaziar (`erros.length = 0`). `prefixo` vai antes da mensagem (ex.: `"pageerror: "`).
 */
export function vigiarErrosDaPagina(page: Page, opcoes: { prefixo?: string } = {}): { erros: string[] } {
  const erros: string[] = [];
  const prefixo = opcoes.prefixo ?? "";
  page.on("pageerror", (e) => erros.push(`${prefixo}${e.message}`));
  return { erros };
}

/** Abre uma página nova do navegador já vigiada (`browser.newPage()` + `vigiarErrosDaPagina`). */
export async function abrirPaginaVigiada(browser: Browser): Promise<{ page: Page; erros: string[] }> {
  const page = await browser.newPage();
  return { page, ...vigiarErrosDaPagina(page) };
}

/** Fecha a página e exige zero erros de JavaScript (o `expect` vem depois do `close`, como nos specs de antes). */
export async function fecharSemErros(page: Page, erros: string[]): Promise<void> {
  await page.close();
  expect(erros).toEqual([]);
}
