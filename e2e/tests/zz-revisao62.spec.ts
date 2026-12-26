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

  test("C caminho na diagonal até o submenu", async () => {
    test.setTimeout(TEMPO.outro(600_000));
    await pref("dock", null);
    const aberto = () => page.evaluate(() => document.querySelector(".flyout")?.getAttribute("aria-label") ?? null);
    for (const [w, hh] of [[1920, 1080], [1366, 768]]) {
      await ir(w, hh, 100);
      for (const origem of ["Vendas", "Financeiro", "Cadastros", "Configurações", "Estoque", "Relatórios"]) {
        await page.mouse.move(w - 100, 80);
        await page.waitForTimeout(350);
        const a = (await page.locator(`nav.dock [aria-label="${origem}"]`).boundingBox())!;
        await page.mouse.move(a.x + a.width / 2, a.y + a.height / 2, { steps: 2 });
        await page.waitForTimeout(450);
        const itens = await page.evaluate(() => [...document.querySelectorAll<HTMLElement>(".flyout [role=menuitem]")].map((el) => { const r = el.getBoundingClientRect(); return { t: el.textContent ?? "", x: r.left + Math.min(r.width / 2, 60), y: r.top + r.height / 2 }; }));
        let falhas = 0;
        const ruins: string[] = [];
        for (const item of itens) {
          await page.keyboard.press("Escape");
          await page.mouse.move(w - 100, 80);
          await page.waitForTimeout(250);
          await page.mouse.move(a.x + a.width / 2, a.y + a.height / 2, { steps: 2 });
          await page.waitForTimeout(350);
          const x0 = a.x + a.width / 2, y0 = a.y + a.height / 2;
          const trilha: string[] = [];
          for (let i = 1; i <= 15; i++) {
            const x = x0 + ((item.x - x0) * i) / 15, y = y0 + ((item.y - y0) * i) / 15;
            await page.mouse.move(x, y);
            await page.waitForTimeout(12);
            trilha.push(`${Math.round(x)},${Math.round(y)}=${(await aberto())?.slice(0, 4) ?? "-"}`);
          }
          await page.waitForTimeout(350);
          const fim = await aberto();
          if (fim !== origem) {
            falhas++;
            ruins.push(item.t);
            if (falhas <= 2) log("C trilha", `${w} ${origem} -> ${item.t}`, { fim, botao: [Math.round(a.x), Math.round(a.y), Math.round(a.width), Math.round(a.height)], trilha: trilha.join(" ") });
          }
        }
        log("C", `${w} ${origem}`, { itens: itens.length, falhas, ruins });
      }
    }
  });

  test("D teclado", async () => {
    await pref("dock", null);
    await ir(1366, 768, 100);
    const foco = () => page.evaluate(() => { const a = document.activeElement as HTMLElement; return `${a?.tagName}:${a?.getAttribute("aria-label") ?? a?.textContent?.trim().slice(0, 40)}|menu=${document.querySelector(".flyout")?.getAttribute("aria-label") ?? "-"}`; });
    const tecla = async (k: string) => { await page.keyboard.press(k); await page.waitForTimeout(120); log("D", k, await foco()); };
    await page.locator('nav.dock [aria-label="Vendas"]').focus();
    log("D foco em Vendas", await foco());
    for (const k of ["Enter", "ArrowRight", "ArrowRight", "ArrowRight", "ArrowLeft", "ArrowLeft", "ArrowLeft", "Enter"]) await tecla(k);
    await page.locator('nav.dock [aria-label="Financeiro"]').focus();
    for (const k of [" ", "Tab", "Shift+Tab", "Shift+Tab", "Tab", "Escape", "ArrowDown", "Escape", "End", "Home"]) await tecla(k);
    await page.locator('nav.dock [aria-label="Estoque"]').focus();
    for (const k of ["ArrowRight", "Escape", "ArrowRight"]) await tecla(k);
    await page.keyboard.press("Escape");
    for (const [posicao, entra] of [["direita", "ArrowLeft"], ["embaixo", "ArrowUp"]] as const) {
      await pref("dock", { modo: "fixo", posicao });
      await ir(1366, 768, 100);
      await page.locator('nav.dock [aria-label="Financeiro"]').focus();
      log("D lado", posicao);
      for (const k of [entra, "ArrowRight", "ArrowRight", "ArrowRight", "ArrowLeft", "End", "Escape"]) await tecla(k);
    }
    await pref("dock", { modo: "esconde", posicao: "esquerda" });
    await ir(1920, 1080, 100);
    log("D esconde", await medirDock());
    await foto("D-esconde");
  });

  test("E nomes: nada sobreposto, preferência antiga, claro e escuro", async () => {
    test.setTimeout(TEMPO.outro(300_000));
    for (const [posicao] of [["esquerda"], ["direita"]] as const) {
      await pref("dock", { modo: "fixo", posicao }); // preferência antiga, sem «rotulos»
      for (const [w, z] of [[1920, 100], [1920, 125], [1440, 100]] as const) {
        for (const rota of ["/", "/cadastros/clientes", "/vendas/novo", "/financeiro/contas-a-pagar", "/itens/produtos/novo"]) {
          await ir(w, w === 1440 ? 900 : 1080, z, rota);
          const sobre = await page.evaluate(() => {
            const d = document.querySelector("nav.dock")!.getBoundingClientRect();
            const toca = (r: DOMRect) => r.width > 0 && r.height > 0 && r.left < d.right - 1 && r.right > d.left + 1 && r.top < d.bottom - 1 && r.bottom > d.top + 1;
            return [...document.querySelectorAll<HTMLElement>("main.page :is(h1, button, a, input, select, table, .card), .savebar, .bulk.open, .fab")].filter((el) => el.offsetParent !== null || el.classList.contains("savebar")).filter((el) => toca(el.getBoundingClientRect())).slice(0, 5).map((el) => `${el.tagName}.${el.className} ${el.textContent?.trim().slice(0, 30)}`);
          });
          log("E", `${posicao} ${w}@${z} ${rota}`, await medirDock(), { sobre });
          if (rota === "/financeiro/contas-a-pagar" || rota === "/vendas/novo") {
            await foto(`E-${posicao}-${w}-${z}${rota.replaceAll("/", "_")}`);
            await aplicarTema(page, "dark");
            await page.waitForTimeout(300);
            await foto(`E-${posicao}-${w}-${z}${rota.replaceAll("/", "_")}-dark`);
            await aplicarTema(page, "light");
          }
        }
      }
    }
    await pref("dock", null);
    await pref("tamanho_tela", { percentual: 100 });
  });

  test("F títulos e abas das telas renomeadas", async () => {
    await page.setViewportSize({ width: 1366, height: 768 });
    for (const rota of ["/financeiro/boletos", "/financeiro/boletos/remessa", "/financeiro/conciliacao", "/financeiro/auxiliares", "/relatorios/logs", "/relatorios/agendados", "/itens/promocoes", "/itens/reajuste-precos", "/cadastros/prospeccao", "/cadastros/carteira", "/vendas/auxiliares?aba=metas", "/vendas/auxiliares", "/configuracoes/integracoes", "/fiscal/auxiliares", "/fiscal/nfe", "/estoque/movimentacoes"]) {
      await page.goto(rota);
      await expect(page.locator("main h1").first()).toBeVisible({ timeout: 8000 }).catch(() => {});
      await page.waitForTimeout(700);
      log("F", rota, {
        aba: await page.title(),
        sobre: await page.locator("main .eyebrow").first().textContent({ timeout: 1000 }).catch(() => null),
        h1: await page.locator("main h1").first().textContent({ timeout: 1000 }).catch(() => null),
        abas: await page.locator("main [role=tablist]").first().locator("[role=tab]").allTextContents().catch(() => []),
        acesa: await page.locator("main [role=tablist]").first().locator("[aria-selected=true]").allTextContents().catch(() => []),
        dock: await page.locator("nav.dock .dock-item.active").getAttribute("data-mod", { timeout: 1000 }).catch(() => null),
      });
    }
    // «Metas» e «Configurar vendas» no mesmo caminho: o menu troca a aba
    await page.goto("/vendas/auxiliares");
    for (const nome of ["Metas de vendas", "Configurar vendas", "Metas de vendas"]) {
      await page.locator('nav.dock [aria-label="Vendas"]').hover();
      await page.locator(".flyout").getByRole("menuitem", { name: nome, exact: true }).click();
      await page.waitForTimeout(600);
      log("F troca", nome, page.url(), await page.locator("main [role=tablist]").nth(1).locator("[aria-selected=true]").allTextContents());
      await page.mouse.move(700, 400);
      await page.waitForTimeout(300);
    }
    expect(false, "sonda: força o upload do relatório").toBe(true);
  });
});
