import type { Locator, Page } from "@playwright/test";

/** Digita `termo` no campo com este rótulo (o último da tela) e clica na primeira opção da lista que bate com `opcao`. */
export async function escolherOpcao(page: Page, label: string, termo: string, opcao: string | RegExp) {
  await page.getByLabel(label, { exact: true }).last().fill(termo);
  await page.getByRole("option", { name: opcao }).first().click();
}

/**
 * O campo de busca (TEST-46): no computador uma caixa com o rótulo `campo`; no toque ele vira botão e a busca abre numa folha com o mesmo nome.
 * É o último da tela (ou de `dentro`, p. ex. o modal que o contém) com esse nome exato. `toque` é `isMobile`/`hasTouch` do teste
 * (ou `info.project.use`), nunca o nome do perfil.
 */
export function campoBusca(page: Page, toque: boolean, campo: string, dentro: Page | Locator = page): Locator {
  return dentro.getByRole(toque ? "button" : "textbox", { name: campo, exact: true }).last();
}

/** A caixa onde se digita a busca (TEST-46): a da folha aberta no toque, o próprio campo no computador. Use depois do clique em `campoBusca`.
 * `dentro` vale só para o campo do computador: a folha do toque abre fora do modal, então é sempre procurada na página. */
export function caixaBusca(page: Page, toque: boolean, campo: string, dentro: Page | Locator = page): Locator {
  return toque ? page.getByRole("dialog", { name: campo, exact: true }).getByRole("textbox") : campoBusca(page, false, campo, dentro);
}

/**
 * Escolhe uma opção na busca de um campo, no computador e no toque (TEST-43). Clica no `campoBusca`, digita na `caixaBusca` e clica na primeira
 * opção que bate com `nome` (`busca` por padrão). Quem precisa de passos entre o clique e o preenchimento (teclado virtual, folha aberta, cancelar)
 * usa `campoBusca` e `caixaBusca` e deixa os passos entre elas.
 */
export async function escolherOpcaoToque(page: Page, toque: boolean, campo: string, busca: string, nome: string | RegExp = busca) {
  await campoBusca(page, toque, campo).click();
  await caixaBusca(page, toque, campo).fill(busca);
  await page.getByRole("option", { name: nome }).first().click();
}

/** O indicador «Etapa N de M: título» do assistente em etapas (`assistente-passo`), no cadastro, na configuração fiscal e no primeiro acesso (TEST-84). */
export function passoDoAssistente(page: Page): Locator {
  return page.getByTestId("assistente-passo");
}
