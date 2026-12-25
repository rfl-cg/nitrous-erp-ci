import type { Page } from "@playwright/test";
import { assentar } from "./esperas";

/**
 * Captura de tela para conferência visual (não faz parte da CI): só grava com `E2E_CV_FOTOS=<pasta>`; `E2E_CV_TEMA` entra no nome do arquivo
 * (o spec aplica o tema). Arquivo: `<perfil>[-<tema>]-[<prefixo>-]<nome>.png`. As animações de entrada terminam antes da captura.
 */
export async function fotografar(page: Page, nome: string, info: { project: { name: string } }, prefixo = "") {
  const pasta = process.env.E2E_CV_FOTOS ?? "";
  if (!pasta) return;
  const tema = process.env.E2E_CV_TEMA ?? "";
  await assentar(page);
  await page.screenshot({ path: `${pasta}/${info.project.name}${tema ? "-" + tema : ""}-${prefixo ? prefixo + "-" : ""}${nome}.png`, fullPage: false });
}
