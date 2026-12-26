import { expect, test, type Page } from "@playwright/test";
import { aplicarTema } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";
import { cadastrarEmpresa, SENHA } from "./helpers/empresa";

// SONDA DA REVISÃO (não vai para o projeto): mede e imprime «REV …» no log; a falha no fim só força o upload do relatório.
const run = Date.now().toString(36);
const email = `rev.${run}@nitrous.test`;
const log = (...a: unknown[]) => console.log("REV", ...a.map((x) => (typeof x === "string" ? x : JSON.stringify(x))));

test.describe("sonda menu-62 (computador)", () => {
  let page: Page;
  let h: Record<string, string>;
  const pref = async (chave: string, valor: object | null) => {
    const r = valor ? await page.request.put(`/v1/eu/preferencias/${chave}`, { headers: h, data: valor }) : await page.request.delete(`/v1/eu/preferencias/${chave}`, { headers: h });
    if (!r.ok()) log("pref falhou", chave, r.status());
  };
  const ir = async (w: number, hh: number, z: number, rota = "/") => {
    await page.setViewportSize({ width: w, height: hh });
    await pref("tamanho_tela", { percentual: z });
    await page.goto(rota);
    await expect(page.locator("nav.dock")).toBeVisible();
    await page.waitForFunction((z) => Number(document.documentElement.dataset.zoom || 100) === z, z, { timeout: 8000 }).catch(() => log("zoom nao aplicou", z));
    await page.waitForTimeout(900);
  };
  const medirDock = () =>
    page.evaluate(() => {
      const nav = document.querySelector<HTMLElement>("nav.dock")!;
      const n = nav.getBoundingClientRect();
      const top = document.querySelector(".top")!.getBoundingClientRect();
      const partes = [...nav.querySelectorAll<HTMLElement>(".dock-item, .dock-grip, .dock-recolher")];
      const escondidos = partes.filter((el) => {
        const r = el.getBoundingClientRect();
        const alvo = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
        return !(alvo && el.contains(alvo));
      }).map((el) => el.getAttribute("aria-label"));
      const main = document.querySelector("main.page > *")?.getBoundingClientRect();
      const e = document.documentElement;
      return {
        janela: [innerWidth, innerHeight], zoom: e.dataset.zoom ?? "100", nomes: "dockNomes" in e.dataset, lado: e.dataset.dock,
        dock: [Math.round(n.left), Math.round(n.top), Math.round(n.right), Math.round(n.bottom)], topo: Math.round(top.bottom),
        rola: [nav.scrollHeight, nav.clientHeight], escondidos,
        conteudo: main && [Math.round(main.left), Math.round(main.right)],
      };
    });
  const foto = async (nome: string) => test.info().attach(nome, { body: await page.screenshot(), contentType: "image/png" });

  test.beforeAll(async ({ browser }) => {
    page = await browser.newPage({ viewport: { width: 1366, height: 768 } });
    await cadastrarEmpresa(page, `Rev ${run}`, email, { nome: "Admin Rev" });
    const r = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
    h = { Authorization: `Bearer ${(await r.json()).access_token}` };
  });
  test.afterAll(async () => { await page.close(); });

  test("C2 diagonal com aproximação limpa", async () => {
    test.setTimeout(TEMPO.outro(1_200_000));
    await pref("dock", null);
    const aberto = () => page.evaluate(() => document.querySelector(".flyout")?.getAttribute("aria-label") ?? null);
    for (const [w, hh] of [[1920, 1080], [1366, 768]]) {
      await ir(w, hh, 100);
      for (const origem of ["Vendas", "Financeiro", "Cadastros", "Configurações", "Estoque", "Relatórios"]) {
        await page.mouse.move(w - 100, 80);
        await page.waitForTimeout(350);
        const a = (await page.locator(`nav.dock [aria-label="${origem}"]`).boundingBox())!;
        const x0 = a.x + a.width / 2, y0 = a.y + a.height / 2;
        const aproximar = async () => {
          await page.keyboard.press("Escape");
          await page.mouse.move(w - 100, 80);
          await page.waitForTimeout(220);
          await page.mouse.move(x0 - 14, y0);
          await page.mouse.move(x0, y0, { steps: 7 }); // enche o rumo com pontos frescos, como um mouse de verdade
          await page.waitForTimeout(300);
        };
        await aproximar();
        const itens = await page.evaluate(() => [...document.querySelectorAll<HTMLElement>(".flyout [role=menuitem]")].map((el) => { const r = el.getBoundingClientRect(); return { t: el.textContent ?? "", x: r.left + Math.min(r.width / 2, 60), y: r.top + r.height / 2 }; }));
        const ruins: Record<string, string[]> = { rapido: [], lento: [] };
        for (const item of itens) {
          for (const ritmo of ["rapido", "lento"] as const) {
            await aproximar();
            const passos = Math.max(12, Math.round(Math.hypot(item.x - x0, item.y - y0) / 8));
            const inicio = Date.now();
            if (ritmo === "rapido") await page.mouse.move(item.x, item.y, { steps: passos });
            else for (let i = 1; i <= passos; i++) { await page.mouse.move(x0 + ((item.x - x0) * i) / passos, y0 + ((item.y - y0) * i) / passos); await page.waitForTimeout(8); }
            const ms = Date.now() - inicio;
            await page.waitForTimeout(300);
            const fim = await aberto();
            if (fim !== origem) ruins[ritmo].push(`${item.t} (${fim ?? "fechou"}, ${ms}ms)`);
          }
        }
        log("C2", `${w} ${origem}`, { itens: itens.length, rapido: ruins.rapido, lento: ruins.lento });
      }
    }
    expect(false, "sonda: força o upload do relatório").toBe(true);
  });
});
