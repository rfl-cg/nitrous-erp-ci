import type { Locator, Page } from "@playwright/test";

/**
 * A11Y-23: o aviso (`toast`) de erro tem `role="alert"`; o de sucesso e o de ação seguem `role="status"` (`ui/aviso-papel.ts`).
 * Escolhe só o aviso: um alerta da própria tela (campo, faixa, `ErroCarregar`) pode dizer o mesmo texto ao mesmo tempo, e
 * `getByRole("alert")` sozinho acharia os dois (violação de modo estrito). `onde` é a página ou o trecho onde o aviso aparece.
 */
export const avisoDeErro = (onde: Page | Locator, texto?: string | RegExp): Locator => {
  const aviso = onde.getByRole("alert").and(onde.locator(".toast"));
  return texto === undefined ? aviso : aviso.filter({ hasText: texto });
};

/** O aviso de sucesso (`role="status"`, A11Y-23) com o texto dado. */
export const avisoDeSucesso = (onde: Page | Locator, texto: string | RegExp): Locator => onde.getByRole("status").and(onde.locator(".toast")).filter({ hasText: texto });

/** O alerta da tela, sem o aviso (`toast`): quando a tela mostra o erro na página e também num aviso com o mesmo texto. */
export const alertaDaTela = (onde: Page | Locator): Locator => onde.getByRole("alert").and(onde.locator(":not(.toast)"));
