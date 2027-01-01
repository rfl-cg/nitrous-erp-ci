import { expect, test, type Page } from "@playwright/test";
import { foraDoDock, medirLayout } from "./helpers/layout";
import { assentar, semEsqueleto } from "./helpers/esperas";
import { cadastrarEmpresa, entrar, SENHA } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";
import { barraCelular } from "./helpers/navegacao";

// A-01: «Tamanho da tela» (zoom da interface, acessibilidade), salvo na conta. 150% e 175% em 1366×768 e 1920×1080 nas telas-chave:
// sem rolagem lateral e sem controle cortado (o layout reorganiza pela largura efetiva), a preferência vale depois de recarregar e em outro
// aparelho, o atalho Alt + / Alt − / Alt 0 funciona, e em 100% nada muda. Só no desktop (o toque é conferido à mão e pelo unitário do limite).
// Aqui a tela é a de 1366 (o automático é 100%); o automático de 125% em tela grande e a varredura das rotas estão em tamanho-tela-rotas.spec.ts.

const run = Date.now().toString(36);
const email = `tamanho.${run}@nitrous.test`;
const TELAS = [
  ["Painel", "/"],
  ["Lista de vendas", "/vendas"],
  ["Formulário do pedido", "/vendas/novo"],
  ["Lista do financeiro", "/financeiro/contas-a-pagar"],
  ["Configurações gerais", "/configuracoes/gerais"],
] as const;

const zoomDe = (page: Page) => page.evaluate(() => Number(document.documentElement.dataset.zoom || 100));
const prefConta = async (page: Page) => {
  const r = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await r.json()).access_token}` };
  return (await (await page.request.get("/v1/eu/preferencias", { headers: h })).json()).tamanho_tela;
};
const escolher = async (page: Page, pct: number) => {
  await page.getByTestId("menu-conta").click();
  await page.getByTestId("tamanho-tela").selectOption(String(pct));
  await page.keyboard.press("Escape");
};

test.describe.serial("Tamanho da tela (computador)", () => {
  let page: Page;

  test.beforeAll(async ({ browser }) => {
    page = await browser.newPage({ viewport: { width: 1366, height: 768 } });
    await cadastrarEmpresa(page, `Tamanho ${run}`, email, { nome: "Admin Tamanho" });
  });
  test.afterAll(async () => {
    await page.close();
  });

  test("em 1366 o automático é 100% e não muda nada: sem zoom, sem media query reescrita", async () => {
    expect(await zoomDe(page)).toBe(100);
    expect(await page.evaluate(() => getComputedStyle(document.documentElement).zoom)).toBe("1");
    await expect(page.locator("html")).not.toHaveAttribute("data-zoom", /.+/);
    await expect(page.locator("html")).toHaveAttribute("data-ui", "desktop");
    const opcoes = await page.evaluate(() => {
      const regras: string[] = [];
      for (const s of Array.from(document.styleSheets)) for (const r of Array.from(s.cssRules)) if (r instanceof CSSMediaRule && /max-width: 760px/.test(r.media.mediaText)) regras.push(r.media.mediaText);
      return regras.length;
    });
    expect(opcoes).toBeGreaterThan(0);
    // altura da janela intacta: 100vh continua sendo a altura da tela
    const h = await page.evaluate(() => { const d = document.createElement("div"); d.style.cssText = "height:100vh;position:absolute;visibility:hidden"; document.body.append(d); const v = d.getBoundingClientRect().height; d.remove(); return v; });
    expect(h).toBe(768);
  });

  test("o menu da conta traz o tamanho e salva na conta", async () => {
    await page.getByTestId("menu-conta").click();
    const sel = page.getByTestId("tamanho-tela");
    await expect(sel).toHaveValue("0"); // TAMANHO-62: sem escolha é «Automático», não mais «100% (padrão)»
    expect(await sel.locator("option").allTextContents()).toEqual(["Automático (100% nesta tela)", "90%", "100%", "110%", "125%", "150%", "175%"]);
    await sel.selectOption("150");
    await expect.poll(() => zoomDe(page)).toBe(150);
    await page.keyboard.press("Escape");
    await expect.poll(async () => (await prefConta(page))?.percentual, { timeout: 15_000 }).toBe(150);
  });

  for (const [largura, altura] of [[1366, 768], [1920, 1080]] as const) {
    for (const pct of [150, 175]) {
      test(`${pct}% em ${largura}×${altura}: sem rolagem lateral nem controle cortado`, async () => {
        test.setTimeout(TEMPO.fluxo);
        await page.setViewportSize({ width: largura, height: altura });
        if ((await zoomDe(page)) !== pct) await escolher(page, pct);
        await expect.poll(() => zoomDe(page)).toBe(pct);
        for (const [nome, rota] of TELAS) {
          await page.goto(rota);
          await expect(page.locator("main.page")).toBeVisible();
          await semEsqueleto(page);
          await assentar(page);
          expect(await zoomDe(page), `${nome}: zoom depois de navegar`).toBe(pct);
          // a largura efetiva decide o modo da interface: a 175% em 1366 são 780 px (ainda computador); abaixo de 768 viraria celular
          const ui = await page.locator("html").getAttribute("data-ui");
          expect(ui, `${nome}: modo da interface`).toBe(largura / (pct / 100) < 768 ? "celular" : "desktop");
          expect(await medirLayout(page), `${nome} a ${pct}% em ${largura}`).toEqual([]);
        }
      });
    }
  }

  test("a 175% em 1366, uma janela estreita reorganiza como o celular (Reflow)", async () => {
    await page.setViewportSize({ width: 1180, height: 768 }); // 1180/1.75 = 674 px efetivos
    await page.goto("/vendas");
    await expect.poll(() => page.locator("html").getAttribute("data-ui")).toBe("celular");
    await expect(barraCelular(page)).toBeVisible(); // a casca do celular: a barra de baixo no lugar da gaveta (CEL-01)
    await expect(page.locator("nav.dock")).toHaveCount(0);
    expect(await medirLayout(page, { navegacao: ".top, .cel-barra" }), "reflow").toEqual([]);
    // a media query de 760 px passou a valer até (760+1) × 1,75 = 1331,7 px de janela
    const regras = await page.evaluate(() => {
      const t: string[] = [];
      for (const s of Array.from(document.styleSheets)) for (const r of Array.from(s.cssRules)) if (r instanceof CSSMediaRule && /max-width: 1331\.73px/.test(r.media.mediaText)) t.push(r.media.mediaText);
      return t.length;
    });
    expect(regras).toBeGreaterThan(0);
    await page.setViewportSize({ width: 1366, height: 768 });
    await expect.poll(() => page.locator("html").getAttribute("data-ui")).toBe("desktop");
  });

  test("popover do menu da conta fica logo abaixo do botão a 175%", async () => {
    await page.setViewportSize({ width: 1920, height: 1080 });
    await page.goto("/");
    await page.getByTestId("menu-conta").click();
    const pop = page.locator(".pop.open");
    await expect(pop).toBeVisible();
    const b = (await page.getByTestId("menu-conta").boundingBox())!;
    const p = (await pop.boundingBox())!;
    expect(p.y).toBeGreaterThanOrEqual(b.y + b.height);
    expect(p.y).toBeLessThan(b.y + b.height + 24);
    expect(Math.abs(p.x + p.width - (b.x + b.width))).toBeLessThan(4); // alinhado à direita do botão
    expect(p.x + p.width).toBeLessThanOrEqual(1920 + 1);
    await page.keyboard.press("Escape");
  });

  test("a preferência vale depois de recarregar e em outro aparelho", async ({ browser }) => {
    await page.reload();
    await expect.poll(() => zoomDe(page)).toBe(175);
    // outro aparelho: contexto novo, sem nada guardado, a mesma conta
    const outro = await browser.newPage({ viewport: { width: 1366, height: 768 } });
    await entrar(outro, email);
    await expect.poll(() => zoomDe(outro), { timeout: 20_000 }).toBe(175);
    await outro.close();
  });

  test("o atalho Alt + / Alt − / Alt 0 muda o tamanho e avisa", async () => {
    await page.setViewportSize({ width: 1366, height: 768 });
    await page.goto("/");
    await expect(page.getByTestId("menu-conta")).toBeVisible(); // o atalho só existe depois que a casca montou
    await expect.poll(() => zoomDe(page)).toBe(175);
    await page.keyboard.press("Alt+Minus");
    await expect.poll(() => zoomDe(page)).toBe(150);
    await expect(page.getByText("Tamanho da tela: 150%")).toBeVisible();
    await page.keyboard.press("Alt+Minus");
    await expect.poll(() => zoomDe(page)).toBe(125);
    await page.keyboard.press("Alt+Equal");
    await expect.poll(() => zoomDe(page)).toBe(150);
    await page.keyboard.press("Alt+0");
    await expect.poll(() => zoomDe(page)).toBe(100);
    await expect(page.getByText("Tamanho da tela: automático (100%)")).toBeVisible();
    await expect.poll(async () => (await prefConta(page)) ?? null, { timeout: 15_000 }).toBeNull(); // Alt 0 volta ao automático (chave apagada)
    for (let i = 0; i < 8; i++) await page.keyboard.press("Alt+Equal");
    expect(await zoomDe(page)).toBe(175); // para no último
    await page.keyboard.press("Alt+0");
    await expect.poll(() => zoomDe(page)).toBe(100);
    await expect(page.locator("html")).not.toHaveAttribute("style", /zoom/);
    // abaixo de 768 px não há tamanho de tela (CEL-01): o atalho não muda nada nem avisa
    await expect(page.getByText(/^Tamanho da tela:/)).toHaveCount(0, { timeout: 15_000 });
    await page.setViewportSize({ width: 700, height: 768 });
    await expect.poll(() => page.locator("html").getAttribute("data-ui")).toBe("celular");
    await page.keyboard.press("Alt+Equal");
    await expect.poll(() => zoomDe(page)).toBe(100);
    await expect(page.getByText(/^Tamanho da tela:/)).toHaveCount(0);
    await page.setViewportSize({ width: 1366, height: 768 });
  });

  test("Ctrl+K encontra o tamanho da tela", async () => {
    await expect(page.getByTestId("menu-conta")).toBeVisible();
    await page.keyboard.press("Control+k");
    const paleta = page.getByRole("dialog", { name: "Paleta de comandos" });
    await page.getByRole("textbox", { name: "Busca global" }).fill("tamanho");
    await paleta.getByText("Tamanho da tela (zoom): 125%").click();
    await expect.poll(() => zoomDe(page)).toBe(125);
    await page.keyboard.press("Control+k");
    await page.getByRole("textbox", { name: "Busca global" }).fill("zoom");
    await expect(paleta.getByText(/Tamanho da tela \(zoom\): \d+%/)).toHaveCount(6);
    await expect(paleta.getByText("Tamanho da tela (zoom): Automático (100% nesta tela)")).toBeVisible();
    await paleta.getByText("Tamanho da tela (zoom): 100%").click();
    await expect.poll(() => zoomDe(page)).toBe(100);
  });

  test("o dock lateral cabe inteiro em todos os tamanhos, sem rolar e sem passar por cima do topo", async () => {
    test.setTimeout(TEMPO.fluxo);
    for (const [largura, altura] of [[1366, 650], [1366, 768], [1920, 1080]] as const) {
      await page.setViewportSize({ width: largura, height: altura });
      for (const pct of [0, 90, 100, 110, 125, 150, 175]) {
        // abaixo de 768 px efetivos a interface é a de celular: não há dock
        if (pct && largura / (pct / 100) < 768) continue;
        await page.goto("/");
        await expect(page.getByTestId("menu-conta")).toBeVisible();
        await escolher(page, pct);
        if (pct) await expect.poll(() => zoomDe(page)).toBe(pct);
        await expect.poll(() => foraDoDock(page), { message: `${pct || "automático"} em ${largura}×${altura}` }).toEqual([]);
      }
    }
  });
});
