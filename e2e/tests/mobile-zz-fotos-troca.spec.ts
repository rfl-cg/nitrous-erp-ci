import { expect, test, type Page } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { aplicarTema, TEMAS } from "./helpers/layout";

// Só para tirar as capturas da cortina; não entra no repositório. Falha de propósito no fim para o relatório subir.
test("fotos da cortina", async ({ page, request }, info) => {
  test.setTimeout(180_000); // roteiro:tempos:ok script descartável
  const toque = !!info.project.use.hasTouch;
  const comprida = "Distribuidora Zona Sul Atacado e Varejo de Materiais de Construção";
  const api = await empresaPorApi(request, { prefixo: "fotostroca", empresa: "Comercial Exemplo", nome: "Admin Fotos" }, info);
  await api.post("/lojas", { nome: "Filial Norte" });
  await api.post("/lojas", { nome: comprida });
  await entrar(page, api.email, { aguardarSaida: true });
  const botao = page.getByTestId("loja-atual");
  const cortina = page.getByTestId("cortina-troca");
  await page.route("**/v1/painel/dados", async (r) => { await new Promise((ok) => setTimeout(ok, 3000)); await r.continue().catch(() => undefined); });
  const congelar = (t: number) => page.evaluate((t) => {
    for (const a of document.querySelector('[data-testid="cortina-troca"]')!.getAnimations({ subtree: true })) { a.pause(); a.currentTime = t; }
  }, t);
  const tirar = async (nome: string) => info.attach(nome, { body: await page.screenshot(), contentType: "image/png" });
  const trocar = async (destino: string) => {
    await botao.click();
    await page.locator(".pop.open button, .sheet-overlay button").filter({ hasText: destino }).click();
    await expect(cortina).toBeVisible();
  };
  const fechar = async (destino: string) => {
    await page.keyboard.press("Escape");
    await expect(botao.locator(".n")).toHaveText(destino);
  };
  const janelas = toque ? [page.viewportSize()!] : [{ width: 1366, height: 768 }, { width: 1920, height: 1080 }];
  for (const janela of janelas) { // roteiro:larguras:ok captura no meio da animação, script descartável
    await page.setViewportSize(janela);
    for (const tema of TEMAS) {
      await aplicarTema(page, tema);
      await expect(botao.locator(".n")).toBeVisible();
      await page.waitForResponse("**/v1/painel/dados", { timeout: 6000 }).catch(() => undefined);
      await trocar("Filial Norte");
      await congelar(230);
      await tirar(`${janela.width}-${tema}-entrando`);
      await congelar(1100);
      await tirar(`${janela.width}-${tema}-parada`);
      await fechar("Filial Norte");
      await trocar(comprida);
      await congelar(1100);
      await tirar(`${janela.width}-${tema}-nome-comprido`);
      await fechar(comprida);
      await trocar("Comercial Exemplo");
      await fechar("Comercial Exemplo");
    }
  }
  expect("fotos tiradas").toBe("relatório enviado");
});
