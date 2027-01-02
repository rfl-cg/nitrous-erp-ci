import { expect, test } from "@playwright/test";
import { LIMITE_INFERIOR_TOQUE, verificaLayout } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// CF-03: Dados da empresa. Roda nos projetos desktop, celular, tablet-retrato e tablet-paisagem (mobile-*.spec.ts).
// As capturas de tela vão para test-results/ (não entram no repositório).

// No desktop (mouse) a navegação não precisa de alvo de 44 px.
const semAlvoDeToque = { navegacao: ".nao-existe-no-desktop" };

test("Dados da empresa completos, sem estouro de layout", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const projeto = testInfo.project;
  const toque = !!projeto.use.hasTouch;
  const layoutOpcoes = toque ? undefined : semAlvoDeToque;
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  const page = await context.newPage();
  await cadastrarEmpresa(page, "Empresa CF03", emailUnico("cf03", testInfo), { nome: "Admin CF03" });
  await page.goto("/configuracoes");
  // no celular o índice é por grupos: a opção aparece dentro de «Empresa»
  if (page.viewportSize()!.width < 768) await page.getByRole("link", { name: /^Empresa/ }).click();
  await page.getByRole("link", { name: /Dados da empresa/ }).click();
  await expect(page.getByLabel("CNPJ", { exact: true })).toBeVisible();
  await page.getByLabel("CNPJ", { exact: true }).fill("11222333000181");
  const acionar = async (name: string) => {
    const btn = page.getByRole("button", { name, exact: true });
    if (toque) await btn.tap();
    else await btn.click();
  };
  await acionar("Consultar CNPJ");
  await expect(page.getByLabel("Nome fantasia")).not.toHaveValue("");
  await page.getByLabel("Nome fantasia").fill(`Loja CF03 ${projeto.name}`);
  await page.getByLabel("E-mail", { exact: true }).fill("empresa@nitrous.test");
  await page.getByLabel("Isenta", { exact: true }).check();
  await acionar("Adicionar inscrição");
  await page.getByLabel("Número da inscrição").fill("123456789");
  await verificaLayout(page, layoutOpcoes);
  await acionar("Atualizar");
  await expect(page.getByText("Dados da empresa atualizados", { exact: true })).toBeVisible();
  await page.reload();
  await expect(page.getByLabel("Nome fantasia")).toHaveValue(`Loja CF03 ${projeto.name}`);
  await expect(page.getByLabel("Número da inscrição")).toHaveValue("123456789");

  // Ida e volta: o Fiscal › Opções auxiliares › Configurações mostra o que foi salvo aqui.
  await page.goto("/fiscal/auxiliares");
  await page.getByRole("tab", { name: "Configurações", exact: true }).click();
  const etapas = page.getByTestId("config-fiscal-etapas");
  if (await etapas.isVisible().catch(() => false)) await etapas.click();
  const fiscal = (nome: string) => page.getByRole("textbox", { name: nome, exact: true });
  await expect(fiscal("CNPJ")).toHaveValue("11.222.333/0001-81");
  await expect(fiscal("Nome fantasia")).toHaveValue(`Loja CF03 ${projeto.name}`);
  await expect(fiscal("Inscrição estadual")).toHaveValue("ISENTO");
  await page.goto("/configuracoes/empresa");
  await expect(page.getByLabel("Nome fantasia")).toHaveValue(`Loja CF03 ${projeto.name}`);

  for (const tema of ["light", "dark"]) {
    await page.evaluate((t) => localStorage.setItem("nitrous:prefs", JSON.stringify({ theme: t })), tema);
    await page.reload();
    await expect(page.getByLabel("Nome fantasia")).toHaveValue(`Loja CF03 ${projeto.name}`);
    await verificaLayout(page, layoutOpcoes);
    if (toque) {
      // regra 12: alvos ≥ 44 px e campos com fonte ≥ 16 px nos campos do formulário
      const ruins = await page.evaluate((limite) => {
        const r: string[] = [];
        for (const el of document.querySelectorAll<HTMLElement>(".empresa-form input:not([type=checkbox]), .empresa-form select, .empresa-form button")) {
          const b = el.getBoundingClientRect();
          const nome = (el.getAttribute("aria-label") || el.textContent || el.tagName).trim().slice(0, 30);
          if (b.height <= limite) r.push(`alvo ${Math.round(b.height)}px: ${nome}`);
          if (el.tagName !== "BUTTON" && parseFloat(getComputedStyle(el).fontSize) < 16) r.push(`fonte < 16px: ${nome}`);
        }
        return r;
      }, LIMITE_INFERIOR_TOQUE);
      expect(ruins, ruins.join("\n")).toEqual([]);
    }
    await page.screenshot({ path: testInfo.outputPath(`empresa-${projeto.name}-${tema}.png`), fullPage: true });
    if (!toque) {
      await page.setViewportSize({ width: 1920, height: 1080 });
      await verificaLayout(page, layoutOpcoes);
      await page.screenshot({ path: testInfo.outputPath(`empresa-desktop-1920-${tema}.png`), fullPage: true });
      await page.setViewportSize({ width: 1366, height: 768 });
    }
  }
  await context.close();
});

test("Pessoa física não é oferecida: a nota fiscal da loja é emitida com CNPJ", async ({ browser }, testInfo) => {
  const projeto = testInfo.project;
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  const page = await context.newPage();
  await cadastrarEmpresa(page, "Empresa PF", emailUnico("cf03.pf", testInfo), { nome: "Admin PF" });
  await page.goto("/configuracoes/empresa");
  await expect(page.getByLabel("CNPJ", { exact: true })).toBeVisible();
  await expect(page.getByLabel("Tipo").locator("option")).toHaveText(["Pessoa jurídica"]);
  await context.close();
});
