// toque:ok abre contextos próprios por largura e toque escolhidos no spec; o perfil do projeto não entra
import { expect, test } from "@playwright/test";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";

// CF-12: a IA é simulada (page.route), então o spec não depende de chave de IA nem chama modelo real.
// A sugestão só preenche a seleção; nada é salvo sem o "Salvar grupo".

const provedores = (configurado: boolean) => [{ nome: "openai", titulo: "ChatGPT (OpenAI)", configurado, modelo: "gpt-teste", padrao: configurado }];

for (const [width, height, touch] of [[1366, 768, false], [1920, 900, false], [820, 1180, true], [390, 844, true]] as const) {
  test(`CF12 sugestão de permissões com IA em ${width}px`, async ({ browser }, info) => {
    const context = await browser.newContext({ viewport: { width, height }, hasTouch: touch, isMobile: width === 390 });
    const page = await context.newPage();
    await cadastrarEmpresa(page, `CF12 ${width}`, emailUnico(`cf12.${width}`, info), { nome: "Admin CF12" });
    await page.route("**/v1/ia/provedores", (r) => r.fulfill({ json: provedores(true) }));
    let corpo: { descricao?: string } = {};
    await page.route("**/v1/grupos/sugerir-permissoes", (r) => {
      corpo = r.request().postDataJSON();
      return r.fulfill({ json: { permissoes: ["cadastros.clientes.ver", "vendas.vendas.ver"], explicacao: "Caixa só consulta clientes e vende.", descartadas: 1, sem_poder: [], provedor: "openai", modelo: "gpt-teste" } });
    });
    await page.goto("/configuracoes/grupos");
    await page.getByRole("button", { name: "Novo grupo" }).click();
    const modal = page.getByRole("dialog");
    await modal.getByLabel("Nome", { exact: true }).fill("Caixa CF12");
    const botao = modal.getByRole("button", { name: "Sugerir permissões" });
    await expect(botao).toBeDisabled();
    await modal.getByLabel("Descreva o cargo").fill("Caixa da loja: vende e recebe");
    await botao.click();
    await expect(modal.getByRole("status")).toContainText("Caixa só consulta clientes e vende.");
    expect(corpo.descricao).toBe("Caixa da loja: vende e recebe");
    // só sugeriu: nada foi marcado nem salvo ainda
    await modal.getByRole("button", { name: "Modo avançado" }).click();
    // CEL-17A: no celular as caixas ficam por área
    if (page.viewportSize()!.width < 768) await modal.getByTestId("perm-area-Cadastros").locator("summary").click();
    await expect(modal.getByRole("checkbox", { name: "Ver clientes", exact: true })).not.toBeChecked();
    await modal.getByRole("button", { name: "Usar esta sugestão" }).click();
    await expect(modal.getByRole("checkbox", { name: "Ver clientes", exact: true })).toBeChecked();
    await expect(modal.getByRole("checkbox", { name: "Criar clientes", exact: true })).not.toBeChecked();
    expect(await modal.evaluate((el) => el.querySelector(".modal-body")!.scrollWidth <= el.querySelector(".modal-body")!.clientWidth)).toBe(true);
    const salvo = page.waitForResponse((r) => r.url().endsWith("/v1/grupos-acesso") && r.request().method() === "POST");
    await modal.getByRole("button", { name: "Salvar grupo" }).click();
    const grupo = await (await salvo).json();
    expect(grupo.permissoes).toEqual(["cadastros.clientes.ver", "vendas.vendas.ver"]);
    await context.close();
  });
}

test("CF12 sem provedor de IA a sugestão some e a tela avisa", async ({ browser }, info) => {
  const context = await browser.newContext();
  const page = await context.newPage();
  await cadastrarEmpresa(page, "CF12 semia", emailUnico("cf12.semia", info), { nome: "Admin CF12" });
  await page.route("**/v1/ia/provedores", (r) => r.fulfill({ json: provedores(false) }));
  await page.goto("/configuracoes/grupos");
  await page.getByRole("button", { name: "Novo grupo" }).click();
  const modal = page.getByRole("dialog");
  await expect(modal).toContainText("A IA não está configurada");
  await expect(modal.getByRole("button", { name: "Sugerir permissões" })).toHaveCount(0);
  await context.close();
});
