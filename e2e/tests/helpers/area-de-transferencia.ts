import type { Page } from "@playwright/test";

/**
 * Área de transferência simulada (OBS-08): `"ok"` guarda o que o app copia; `"recusa"` faz o navegador recusar a API
 * assíncrona E o plano B (`execCommand("copy")`), o caso em que o app mostra «Não foi possível copiar».
 * Chame ANTES de abrir a página (vale para a navegação seguinte). `copiados()` lê o que o app mandou copiar.
 */
export async function simularAreaDeTransferencia(page: Page, modo: "ok" | "recusa" = "ok") {
  await page.addInitScript((m) => {
    const w = window as unknown as { __copiados: string[] };
    w.__copiados = [];
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: {
        writeText: async (texto: string) => {
          if (m === "recusa") throw new DOMException("recusado", "NotAllowedError");
          w.__copiados.push(texto);
        },
      },
    });
    if (m === "recusa") document.execCommand = () => false;
  }, modo);
  return { copiados: () => page.evaluate(() => (window as unknown as { __copiados: string[] }).__copiados) };
}
