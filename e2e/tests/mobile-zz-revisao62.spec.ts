import { expect, test } from "@playwright/test";
import { aplicarTema } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";
import { cadastrarEmpresa } from "./helpers/empresa";
import { gavetaDoMenu } from "./helpers/navegacao";
import { contextoDoPerfil, perfil } from "./helpers/perfil";

// SONDA DA REVISÃO (não vai para o projeto): mede a gaveta.
const run = Date.now().toString(36);
const log = (...a: unknown[]) => console.log("REV", ...a.map((x) => (typeof x === "string" ? x : JSON.stringify(x))));

test("sonda da gaveta", async ({ browser }, info) => {
  test.skip(!perfil(info).toque, "só toque");
  test.setTimeout(TEMPO.outro(200_000));
  const ctx = await contextoDoPerfil(browser, info);
  const page = await ctx.newPage();
  await cadastrarEmpresa(page, `RevT ${info.project.name} ${run}`, `revt.${info.project.name}.${run}@nitrous.test`, { nome: "Admin Rev" });
  const base = page.viewportSize()!;
  // toque:ok sonda de revisão, medidas extras por janela
  const extras = base.width === 390 ? [{ width: 390, height: 664 }, { width: 844, height: 390 }] : base.width === 360 ? [{ width: 360, height: 640 }, { width: 320, height: 568 }] : [];
  for (const vp of [base, ...extras]) { // roteiro:larguras:ok sonda de revisão
    await page.setViewportSize(vp);
    await page.goto("/");
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await page.getByTestId("menu-gaveta").click();
    const g = gavetaDoMenu(page);
    await expect(g).toBeVisible();
    await page.waitForTimeout(500);
    const medir = () => page.evaluate(() => {
      const q = (s: string) => document.querySelector<HTMLElement>(s)!;
      const n = q(".gv-nav"), f = q(".gv-f"), cab = q(".gv-h");
      return { ui: document.documentElement.dataset.ui, janela: [innerWidth, innerHeight], cab: cab.offsetHeight, menu: n.clientHeight, menuTotal: n.scrollHeight, rodape: f.offsetHeight, rodapeTotal: f.scrollHeight };
    });
    const nome = `${info.project.name} ${vp.width}x${vp.height}`;
    log("G fechada", nome, await medir());
    await info.attach(`g-${vp.width}x${vp.height}`, { body: await page.screenshot(), contentType: "image/png" });
    for (const mod of ["Configurações", "Financeiro"]) {
      const b = g.getByRole("button", { name: mod, exact: true });
      await b.click({ timeout: 8000 }).catch((e) => log("G nao clicou", nome, mod, String(e).slice(0, 200)));
      await page.waitForTimeout(300);
      const alvos = await g.locator(".gv-subs:not([hidden]) .gv-sub").evaluateAll((els) => els.filter((e) => e.getBoundingClientRect().height < 43.9).length);
      const posicao = await b.evaluate((el) => { const n = el.closest(".gv-nav")!.getBoundingClientRect(); const r = el.getBoundingClientRect(); return { botaoTopo: Math.round(r.top - n.top) }; }).catch(() => null);
      log("G aberta", nome, mod, await medir(), { alvosPequenos: alvos, posicao });
      await info.attach(`g-${vp.width}x${vp.height}-${mod}`, { body: await page.screenshot(), contentType: "image/png" });
    }
    await aplicarTema(page, "dark");
    await page.waitForTimeout(300);
    await info.attach(`g-${vp.width}x${vp.height}-dark`, { body: await page.screenshot(), contentType: "image/png" });
    await aplicarTema(page, "light");
    await page.keyboard.press("Escape");
  }
  await ctx.close();
  expect(false, "sonda: força o upload do relatório").toBe(true);
});
