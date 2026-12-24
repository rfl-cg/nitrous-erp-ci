import { test, type Page } from "@playwright/test";
import { assentar } from "./esperas";

/**
 * Captura de tela para conferência visual (não faz parte da CI): só grava com `E2E_CV_FOTOS=<pasta>`; `E2E_CV_TEMA` entra no nome do arquivo
 * (o spec aplica o tema). Arquivo: `<perfil>[-<tema>]-[<prefixo>-]<nome>.png`. As animações de entrada terminam antes da captura.
 */
export async function fotografar(page: Page, nome: string, info: { project: { name: string } }, prefixo = "") {
  await assentar(page);
  await test.info().attach(`${info.project.name}-${prefixo}${nome}`, { body: await page.screenshot(), contentType: "image/png" });
}
