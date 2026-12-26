import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// Sonda da revisão: estouro do painel no celular ampliado e onde o toque cai. Roda igual na main e no pacote.
const log = (p: string, chave: string, v: unknown) => console.log(`REV63 ${p} ${chave} ${JSON.stringify(v)}`);

test("sonda E: painel ampliado no celular", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const P = info.project.name;
  const api = await empresaPorApi(request, { prefixo: "sondae", empresa: "Alfa Painel", nome: "Admin Sonda" }, info);
  await api.post("/lojas", { nome: "Beta Painel" });
  await entrar(page, api.email, { aguardarSaida: true });
  await page.addInitScript(() => {
    document.addEventListener("pointerdown", (e) => { (window as never as { toque: unknown }).toque = { x: Math.round(e.clientX), y: Math.round(e.clientY), alvo: (e.target as Element).closest("button, a, label")?.getAttribute("aria-label") ?? (e.target as Element).closest("button, a, label, div")?.textContent?.slice(0, 30) }; }, true);
  });
  const medir = () => page.evaluate(() => {
    const larg = document.documentElement.clientWidth;
    const fora = [...document.querySelectorAll<HTMLElement>("main *")].filter((e) => e.getBoundingClientRect().right > larg + 0.5 && ![...e.children].some((c) => c.getBoundingClientRect().right > larg + 0.5)).slice(0, 8).map((e) => `${e.tagName}.${String(e.className).slice(0, 30)} ${Math.round(e.getBoundingClientRect().right - larg)}`);
    return { client: larg, scroll: document.documentElement["scroll" + "Width" as "scrollWidth"], inner: innerWidth, vv: visualViewport && { w: Math.round(visualViewport.width), s: visualViewport.scale }, fora };
  });
  const tocar = async (rotulo: string) => {
    await page.goto("/");
    await expect(page.locator(".pn-filtros")).toBeVisible();
    await page.evaluate((ms) => new Promise((ok) => setTimeout(ok, ms)), 1500);
    log(P, `${rotulo} medida`, await medir());
    await page.getByTestId("menu-gaveta").tap();
    await page.evaluate((ms) => new Promise((ok) => setTimeout(ok, ms)), 700);
    const tema = page.locator('#gaveta button[aria-label="Tema escuro"]');
    await tema.scrollIntoViewIfNeeded();
    const caixa = await tema.boundingBox();
    await tema.tap({ timeout: 8000 }).catch((e) => log(P, `${rotulo} tap-falhou`, String(e).slice(0, 300)));
    await page.evaluate((ms) => new Promise((ok) => setTimeout(ok, ms)), 400);
    log(P, `${rotulo} toque`, { quis: caixa && { x: Math.round(caixa.x + caixa.width / 2), y: Math.round(caixa.y + caixa.height / 2) }, caiu: await page.evaluate(() => (window as never as { toque?: unknown }).toque), tema: await page.evaluate(() => document.documentElement.dataset.theme) });
    await page.locator("#gaveta .gv-x").tap().catch(() => undefined);
  };
  for (const p of [100, 125]) {
    await api.chamar("PUT", "/eu/preferencias/tamanho_tela", { percentual: p });
    await tocar(`@${p}`);
  }
  // com o menor acerto de CSS proposto
  await page.addInitScript(() => {
    addEventListener("DOMContentLoaded", () => { const s = document.createElement("style"); s.textContent = ':is(html[data-ui="celular"], html[data-ui="tablet"]) .painel .pn-filtros .pn-lbl { min-width: 0; max-width: 100%; } :is(html[data-ui="celular"], html[data-ui="tablet"]) .painel .pn-filtros .pn-sel { min-width: 0; max-width: 100%; text-overflow: ellipsis; }'; document.head.appendChild(s); });
  });
  await tocar("@125 com-acerto");
});
