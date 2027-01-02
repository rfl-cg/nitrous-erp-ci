// toque:ok abre contextos próprios por largura (390, 820, 1180...) com hasTouch/isMobile escolhidos no spec; o perfil do projeto não entra
import { expect, test } from "@playwright/test";
import { emailUnico, cadastrarEmpresa, SENHA } from "./helpers/empresa";
import { aplicarTema } from "./helpers/layout";

for (const width of [1920, 1366, 820, 1180, 390]) {
  test(`CF05 grupos em ${width}px`, async ({ browser }, testInfo) => {
    const context = await browser.newContext({ viewport: { width, height: width === 820 ? 1180 : width === 1180 ? 820 : width === 390 ? 844 : 900 }, hasTouch: width < 1200, isMobile: width === 390 });
    const page = await context.newPage();
    await page.bringToFront();
    await cadastrarEmpresa(page, `CF05 ${width}`, emailUnico(`cf05.${width}`, testInfo), { nome: "Admin CF05" });
    await page.goto("/configuracoes/grupos");
    await page.getByRole("button", { name: "Novo grupo" }).click();
    const modal = page.getByRole("dialog");
    await modal.getByLabel("Nome", { exact: true }).fill("Consulta CF05");
    await modal.getByRole("button", { name: "Liberar todas", exact: true }).click();
    await modal.getByRole("button", { name: "Modo avançado" }).click();
    // CEL-17: no celular cada área de permissão é recolhida e abre uma por vez
    const celular = width < 768;
    if (celular) await modal.getByTestId("perm-area-Cadastros").locator("summary").click();
    const cadastros = celular ? modal.getByTestId("perm-area-Cadastros") : modal.getByRole("region", { name: "Cadastros", exact: true });
    await expect(modal.getByRole("checkbox", { name: "Ver clientes", exact: true })).toBeChecked();
    await modal.getByRole("button", { name: "Bloquear todas", exact: true }).click();
    await expect(modal.getByRole("checkbox", { name: "Ver clientes", exact: true })).not.toBeChecked();
    await modal.getByRole("button", { name: "Liberar todas em Cadastros", exact: true }).click();
    await expect(modal.getByRole("checkbox", { name: "Ver clientes", exact: true })).toBeChecked();
    await modal.getByRole("button", { name: "Bloquear todas em Cadastros", exact: true }).click();
    await expect(modal.getByRole("checkbox", { name: "Ver clientes", exact: true })).not.toBeChecked();
    await modal.getByRole("checkbox", { name: "Ver clientes", exact: true }).check();
    await modal.getByRole("button", { name: "Modo básico" }).click();
    await expect(cadastros.getByRole("checkbox", { name: "Ver informações", exact: true })).toHaveJSProperty("indeterminate", true);
    await cadastros.getByRole("checkbox", { name: "Criar e editar", exact: true }).check();
    expect(await modal.evaluate((el) => el.querySelector(".modal-body")!.scrollWidth <= el.querySelector(".modal-body")!.clientWidth)).toBe(true);
    for (const theme of ["light", "dark"]) {
      await aplicarTema(page, theme);
      await expect.poll(() => page.evaluate(() => getComputedStyle(document.body).color)).toBe(theme === "dark" ? "rgb(247, 247, 248)" : "rgb(14, 14, 17)");
      await page.screenshot({ path: testInfo.outputPath(`grupos-${width}-${theme}.png`), fullPage: true });
    }
    const salvo = page.waitForResponse((r) => r.url().endsWith("/v1/grupos-acesso") && r.request().method() === "POST");
    await modal.getByRole("button", { name: "Salvar grupo" }).click();
    const grupo = await (await salvo).json();
    expect(grupo.permissoes).toContain("cadastros.clientes.ver");
    expect(grupo.permissoes).toContain("cadastros.clientes.editar");
    expect(grupo.permissoes).not.toContain("cadastros.clientes.excluir");
    await expect(modal).toBeHidden();
    // janela estreita (< 768 px) usa cartões (.lista-cartao) no lugar das linhas da tabela
    await page.locator("tr, .lista-cartoes article").filter({ hasText: "Consulta CF05" }).getByRole("button", { name: "Visualizar" }).click();
    await expect(page.getByRole("dialog")).toContainText("Admin CF05");
    for (const theme of ["light", "dark"]) {
      await aplicarTema(page, theme);
      await expect.poll(() => page.evaluate(() => getComputedStyle(document.body).color)).toBe(theme === "dark" ? "rgb(247, 247, 248)" : "rgb(14, 14, 17)");
      await page.screenshot({ path: testInfo.outputPath(`grupo-visualizar-${width}-${theme}.png`), fullPage: true });
    }
    await context.close();
  });
}

// Grupo com "*": liberar não expande o curinga; bloquear uma chave desfaz o "*" e a tela avisa.
test("CF05 grupo com curinga mantém o * ao liberar e avisa ao bloquear", async ({ browser }, testInfo) => {
  const context = await browser.newContext();
  const page = await context.newPage();
  const email = emailUnico("cf05.curinga", testInfo);
  await cadastrarEmpresa(page, "CF05 curinga", email, { nome: "Admin Curinga" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const token = (await login.json()).access_token as string;
  const criado = await page.request.post("/v1/grupos-acesso", { headers: { Authorization: `Bearer ${token}` }, data: { nome: "Gerente curinga", permissoes: ["*"] } });
  expect(criado.status()).toBe(201);
  await page.goto("/configuracoes/grupos");
  await page.getByRole("row").filter({ hasText: "Gerente curinga" }).getByRole("button", { name: "Editar" }).click();
  const modal = page.getByRole("dialog");
  await modal.getByRole("button", { name: "Liberar todas", exact: true }).click();
  await modal.getByRole("button", { name: "Modo avançado" }).click();
  await expect(modal.getByRole("alert")).toHaveCount(0);
  const salvo = page.waitForResponse((r) => /\/v1\/grupos-acesso\/[^/]+$/.test(r.url()) && r.request().method() === "PUT");
  await modal.getByRole("button", { name: "Salvar grupo" }).click();
  expect((await salvo).status()).toBe(200);
  const gid = (await criado.json()).id as string;
  const atual = await page.request.get(`/v1/grupos-acesso/${gid}`, { headers: { Authorization: `Bearer ${token}` } });
  expect((await atual.json()).permissoes).toEqual(["*"]);
  await page.getByRole("row").filter({ hasText: "Gerente curinga" }).getByRole("button", { name: "Editar" }).click();
  await modal.getByRole("button", { name: "Modo avançado" }).click();
  await modal.getByRole("checkbox", { name: "Ver clientes", exact: true }).uncheck();
  await expect(modal.getByRole("alert")).toContainText("acesso a todas as lojas");
  await context.close();
});
