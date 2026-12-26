import { test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// PROVA DE REVISÃO (não vai para o origin).
const nota = (...p: unknown[]) => console.log("PROVA", ...p);
const pausa = (page: import("@playwright/test").Page, ms: number) => page.evaluate((m) => new Promise((r) => setTimeout(r, m)), ms);

test("prova: o microfone do Ctrl K depois de fechar a paleta", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  // reconhecedor que só termina quando mandam: registra se alguém mandou parar
  await page.addInitScript(() => {
    const w = window as unknown as Record<string, unknown>;
    w.__voz = [];
    class Falso {
      onresult = null; onerror = null; onend: (() => void) | null = null;
      start() { (w.__voz as string[]).push("start"); }
      stop() { (w.__voz as string[]).push("stop"); this.onend?.(); }
      abort() { (w.__voz as string[]).push("abort"); }
    }
    Object.defineProperty(window, "SpeechRecognition", { value: Falso, configurable: true });
  });
  const c = await empresaPorApi(request, { prefixo: "prova.mic", empresa: "Loja da Prova", nome: "Revisora" }, info);
  await entrar(page, c.email, { aguardarSaida: true });
  await page.goto("/");
  await page.getByTestId("busca-global").click();
  const paleta = page.getByRole("dialog", { name: "Paleta de comandos" });
  await paleta.getByRole("button", { name: "Falar a busca" }).click();
  await pausa(page, 500);
  await page.keyboard.press("Escape");
  await pausa(page, 1500);
  nota("paleta visivel:", await paleta.isVisible(), "| chamadas ao reconhecedor:", await page.evaluate(() => JSON.stringify((window as unknown as { __voz: string[] }).__voz)));
  await page.goto("/cadastros/clientes");
});
