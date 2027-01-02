import type { Page, TestInfo } from "@playwright/test";
import { assentar } from "./esperas";
import { aplicarTema, emTodasAsLarguras } from "./layout";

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

// SEG-77: capturas nos dois temas e na largura do perfil (no computador, também em 1920 px), em `test-results/telas`, que a rodada publica.
export async function capturar(page: Page, info: TestInfo, prefixo: string, nome: string, paginaInteira = false) {
  const atual = page.viewportSize()!.width;
  await emTodasAsLarguras(
    page,
    async ({ width, tema }) => {
      await page.screenshot({ path: `test-results/telas/${prefixo}-${info.project.name}-${nome}-${width}-${tema}.png`, fullPage: paginaInteira, animations: "disabled" });
    },
    { larguras: info.project.use.hasTouch ? [atual] : [atual, 1920], temas: ["light", "dark"], altura: "atual" },
  );
  await aplicarTema(page, "light");
}
