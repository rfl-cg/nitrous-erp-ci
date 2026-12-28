import { expect, test, type Page } from "@playwright/test";
import { cadastrarEmpresa, SENHA, entrar } from "./helpers/empresa";

// RV-04: dock móvel no computador (design/dock-movel-preview.html). Arrastar e encaixar pela alça, setas na alça,
// opção no topo, sempre embaixo, esconde e aparece, submenu que troca sem fechar e a preferência salva na conta (RV-09).
// Só no desktop: no toque não há dock (a navegação é a gaveta).

const run = Date.now().toString(36);
const email = `dock.${run}@nitrous.test`;

const dock = (page: Page) => page.locator("nav.dock");
const lado = (page: Page) => dock(page).getAttribute("data-lado");
const prefConta = async (page: Page) => {
  const r = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await r.json()).access_token}` };
  return (await (await page.request.get("/v1/eu/preferencias", { headers: h })).json()).dock;
};
const opcoes = async (page: Page) => {
  await page.getByTestId("dock-opcoes").click();
  return page.locator(".dock-cfg");
};

test.describe.serial("Dock móvel (computador)", () => {
  let page: Page;

  test.beforeAll(async ({ browser }) => {
    page = await browser.newPage({ viewport: { width: 1366, height: 768 } });
    await cadastrarEmpresa(page, `Dock ${run}`, email, { nome: "Admin Dock" });
  });
  test.afterAll(async () => {
    await page.close();
  });

  test("começa fixo à esquerda, e a página reserva o espaço", async () => {
    await expect(dock(page)).toBeVisible();
    expect(await lado(page)).toBe("esquerda");
    await expect(page.locator("html")).toHaveAttribute("data-dock", "esquerda");
    const d = (await dock(page).boundingBox())!;
    const p = (await page.locator("main.page > *").first().boundingBox())!;
    expect(d.x).toBeLessThan(30);
    expect(p.x).toBeGreaterThan(d.x + d.width);
    // o indicador está sobre o módulo atual (Início)
    const ind = (await page.locator(".dk-ind").boundingBox())!;
    const ativo = (await dock(page).locator(".dock-item.active").boundingBox())!;
    expect(Math.abs(ind.y - ativo.y)).toBeLessThan(2);
  });

  test("submenu abre ao passar o mouse e troca de módulo sem fechar", async () => {
    await dock(page).getByRole("button", { name: "Vendas", exact: true }).hover();
    await expect(page.getByRole("menu", { name: "Vendas" })).toBeVisible();
    await dock(page).getByRole("button", { name: "Estoque" }).hover();
    await expect(page.getByRole("menu", { name: "Estoque" })).toBeVisible();
    await expect(page.locator(".flyout")).toHaveCount(1);
    await page.keyboard.press("Escape");
    await expect(page.locator(".flyout")).toHaveCount(0);
    await page.mouse.move(700, 400);
  });

  test("setas na alça movem o dock, e a escolha fica na conta", async () => {
    const alca = page.getByTestId("dock-alca");
    await alca.focus();
    const gravou = page.waitForResponse((r) => r.url().includes("/v1/eu/preferencias/dock") && r.request().method() === "PUT");
    await page.keyboard.press("ArrowDown");
    await expect(dock(page)).toHaveAttribute("data-lado", "embaixo");
    await expect(page.locator("html")).toHaveAttribute("data-dock", "embaixo");
    await expect(page.getByText("Dock movido para baixo")).toBeVisible();
    // o aviso empilha acima do dock embaixo
    const d = (await dock(page).boundingBox())!;
    const t = (await page.locator(".toast").last().boundingBox())!;
    expect(t.y + t.height).toBeLessThanOrEqual(d.y + 1);
    expect((await gravou).ok()).toBeTruthy();
    expect(await prefConta(page)).toEqual({ modo: "fixo", posicao: "embaixo" });
    await expect(alca).toBeFocused();
    await page.keyboard.press("ArrowRight");
    await expect(dock(page)).toHaveAttribute("data-lado", "direita");
    const vp = page.viewportSize()!;
    const dd = (await dock(page).boundingBox())!;
    expect(dd.x + dd.width).toBeGreaterThan(vp.width - 30);
  });

  test("arrastar pela alça mostra as zonas e encaixa onde soltar", async () => {
    const a = (await page.getByTestId("dock-alca").boundingBox())!;
    await page.mouse.move(a.x + a.width / 2, a.y + a.height / 2);
    await page.mouse.down();
    await page.mouse.move(a.x - 200, a.y + 20, { steps: 6 });
    await expect(page.locator(".dock-zona")).toHaveCount(3);
    await page.mouse.move(40, 384, { steps: 10 });
    await expect(page.locator('.dock-zona[data-z="esquerda"]')).toHaveClass(/quente/);
    // parado antes de soltar: sem projeção pela velocidade
    await page.waitForTimeout(150);
    await page.mouse.up();
    await expect(page.locator(".dock-zona")).toHaveCount(0);
    await expect(dock(page)).toHaveAttribute("data-lado", "esquerda");
  });

  test("solto perto do lado, sem velocidade, volta para o lugar", async () => {
    const a = (await page.getByTestId("dock-alca").boundingBox())!;
    await page.mouse.move(a.x + a.width / 2, a.y + a.height / 2);
    await page.mouse.down();
    await page.mouse.move(a.x + 120, a.y + 40, { steps: 8 });
    await page.waitForTimeout(150);
    await page.mouse.up();
    await expect(dock(page)).toHaveAttribute("data-lado", "esquerda");
  });

  test("a posição vale ao entrar de novo (vem da conta, não só do aparelho)", async ({ browser }) => {
    await page.getByTestId("dock-alca").focus();
    await page.keyboard.press("ArrowRight");
    await expect(dock(page)).toHaveAttribute("data-lado", "direita");
    // a gravação na conta é assíncrona (e pode haver uma anterior, «esquerda», em curso): espera o valor da direita chegar
    await expect.poll(() => prefConta(page), { timeout: 15_000 }).toEqual({ modo: "fixo", posicao: "direita" });
    await page.reload();
    await expect(dock(page)).toHaveAttribute("data-lado", "direita");
    // com o dock à direita, painel lateral fechado continua fora da tela (não espia nem cobre o dock)
    const vpd = page.viewportSize()!;
    for (const caixa of await page.locator(".drawer:not(.open)").all()) {
      const b = await caixa.boundingBox();
      if (b) expect(b.x).toBeGreaterThanOrEqual(vpd.width);
    }
    // outro navegador (sem nada guardado no aparelho)
    const outra = await browser.newPage({ viewport: { width: 1366, height: 768 } });
    await entrar(outra, email);
    await expect(outra.locator("nav.dock")).toHaveAttribute("data-lado", "direita");
    await expect(outra.locator("html")).toHaveAttribute("data-dock", "direita");
    await outra.close();
  });

  test("sempre embaixo, pela opção do topo", async () => {
    const pop = await opcoes(page);
    await pop.getByRole("button", { name: "Sempre embaixo" }).click();
    await expect(dock(page)).toHaveAttribute("data-modo", "sempre_embaixo");
    await expect(dock(page)).toHaveAttribute("data-lado", "embaixo");
    await expect(page.getByTestId("dock-alca")).toHaveCount(0);
    await page.keyboard.press("Escape");
    // submenu do dock embaixo abre para cima, dentro da tela
    await dock(page).getByRole("button", { name: "Vendas", exact: true }).hover();
    const menu = page.getByRole("menu", { name: "Vendas" });
    const d = (await dock(page).boundingBox())!;
    // o submenu sobe com uma animação (flyUp): espera ele assentar antes de medir
    await expect.poll(async () => { const m = (await menu.boundingBox())!; return m.y + m.height; }).toBeLessThanOrEqual(d.y);
    expect((await menu.boundingBox())!.y).toBeGreaterThanOrEqual(0);
    await page.mouse.move(700, 300);
    await expect(page.locator(".flyout")).toHaveCount(0);
  });

  test("esconde e aparece: borda, alça da borda e foco", async () => {
    const pop = await opcoes(page);
    await pop.getByRole("button", { name: "Ocultação automática" }).click();
    await page.keyboard.press("Escape");
    await page.mouse.move(700, 300);
    await expect(dock(page)).toHaveAttribute("data-modo", "esconde");
    await expect(page.locator("html")).toHaveAttribute("data-dock", "esconde");
    await expect(dock(page)).toHaveClass(/oculto/, { timeout: 5000 });
    // o mouse na borda esquerda traz o dock; longe dele, some de novo
    await page.mouse.move(4, 400);
    await expect(dock(page)).not.toHaveClass(/oculto/);
    await page.mouse.move(800, 400);
    await expect(dock(page)).toHaveClass(/oculto/, { timeout: 5000 });
    // a alça fina da borda: o clique mostra e põe o foco no primeiro módulo
    await page.getByTestId("dock-borda").click();
    await expect(dock(page)).not.toHaveClass(/oculto/);
    await expect(dock(page).locator(".dock-item").first()).toBeFocused();
    // com o foco dentro, não some
    await page.mouse.move(800, 400);
    await page.waitForTimeout(1200);
    await expect(dock(page)).not.toHaveClass(/oculto/);
    await page.locator("main.page").click({ position: { x: 400, y: 200 } });
    await expect(dock(page)).toHaveClass(/oculto/, { timeout: 5000 });
    // o foco pelo teclado também traz
    await dock(page).locator(".dock-item").nth(1).focus();
    await expect(dock(page)).not.toHaveClass(/oculto/);
  });

  test("voltar ao padrão", async () => {
    const pop = await opcoes(page);
    const gravou = page.waitForResponse((r) => r.url().includes("/v1/eu/preferencias/dock"));
    await pop.getByRole("button", { name: "Restaurar padrão" }).click();
    await expect(dock(page)).toHaveAttribute("data-lado", "esquerda");
    await expect(dock(page)).toHaveAttribute("data-modo", "fixo");
    await gravou;
    await expect(page.getByTestId("dock-alca")).toBeVisible();
  });
});
