// TEMPORÁRIO (não vai para o branch): o toque na gaveta com o tamanho da tela ampliado, em página que estoura e que não estoura.
import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { assentar } from "./helpers/esperas";
import { TEMPO } from "./helpers/tempos";

test("sonda da gaveta ampliada", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const api = await empresaPorApi(request, { prefixo: "sonda", empresa: "Alfa Sonda", nome: "Admin Sonda" }, info);
  await api.post("/lojas", { nome: "Beta Sonda" });
  await entrar(page, api.email, { aguardarSaida: true });
  await api.chamar("PUT", "/eu/preferencias/tamanho_tela", { percentual: 125 });
  for (const rota of ["/", "/configuracoes/lojas", "/cadastros/clientes"]) {
    for (const alvo of ['[aria-controls="gv-lojas"]', '.gv-tema button[aria-label="Tema escuro"]']) {
      await page.goto(rota);
      await page.reload();
      await expect(page.getByTestId("loja-atual")).toBeVisible();
      await assentar(page);
      await page.getByTestId("menu-gaveta").click();
      const el = page.locator(alvo);
      await expect(el).toBeVisible();
      await el.evaluate((e) => e.scrollIntoView({ block: "center" }));
      await assentar(page);
      const m = await el.evaluate((e) => {
        const r = e.getBoundingClientRect();
        const x = r.left + r.width / 2;
        const y = r.top + r.height / 2;
        (window as unknown as { toques: unknown[] }).toques = [];
        addEventListener("pointerdown", (ev) => (window as unknown as { toques: unknown[] }).toques.push({ x: ev.clientX, y: ev.clientY, em: (ev.target as Element).tagName + "." + (ev.target as Element).getAttribute("class") }), { capture: true, once: true });
        const vv = window.visualViewport!;
        return { x, y, escala: vv.scale, visual: [vv.width, vv.height, vv.offsetLeft, vv.offsetTop], interna: [innerWidth, innerHeight] };
      });
      await page.touchscreen.tap(m.x, m.y);
      await assentar(page);
      const toques = await page.evaluate(() => (window as unknown as { toques: unknown[] }).toques);
      const agiu = alvo.includes("gv-lojas") ? await el.getAttribute("aria-expanded") : await page.locator("html").getAttribute("data-theme");
      console.log(`SONDA ${info.project.name} ${rota} ${alvo} ${JSON.stringify(m)} chegou=${JSON.stringify(toques)} resultado=${agiu}`);
      if (!alvo.includes("gv-lojas") && agiu === "dark") {
        await page.locator('.gv-tema button[aria-label="Tema claro"]').dispatchEvent("click");
      }
      await page.keyboard.press("Escape");
    }
  }
  await api.chamar("PUT", "/eu/preferencias/tamanho_tela", { percentual: 100 });
});
