import type { Page } from "@playwright/test";

/** O chunk (ou o módulo, no Vite de desenvolvimento) do SDK do Sentry, baixado só quando há DSN. */
export const moduloSentry = /\/(?:assets\/sentry-[^/]+\.js|src\/lib\/observabilidade\/sentry\.ts)$/;

/**
 * Liga o Sentry na página com um DSN de mentira no próprio endereço do web e responde os envelopes sem sair da máquina.
 * `replay` é a amostra de replay em erro. Chame antes do `goto`: a configuração é lida na abertura.
 */
export async function simularSentry(page: Page, baseURL: string, replay = 0) {
  const origem = new URL(baseURL);
  const dsn = `${origem.protocol}//chave@${origem.host}/4`;
  await page.route("**/v1/publico/observabilidade", (route) => route.fulfill({
    json: { dsn, environment: "test", release: "e2e", traces_sample_rate: 0, replays_on_error_sample_rate: replay },
  }));
  await page.route("**/api/4/envelope/**", (route) => route.fulfill({ body: "{}" }));
}
