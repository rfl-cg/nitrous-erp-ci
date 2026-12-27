import { expect, test, type Locator, type Page } from "@playwright/test";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";

// A11Y-30: menu suspenso (`Popover`) pelo teclado. Aberto com Enter ou Espaço, o foco entra no primeiro item, setas e
// Home/End andam, e o Tab que passa de uma ponta (ou o Esc) fecha e devolve o foco ao botão. Com o mouse nada muda.
// Só no computador (o arquivo não começa com `mobile-`): no toque o menu é a folha, que já prende o foco.

/** Foca o botão e o aciona com a tecla, como quem chegou nele pelo Tab. */
async function abrirPeloTeclado(botao: Locator, tecla = "Enter") {
  await botao.focus();
  await botao.press(tecla);
  await expect(botao).toHaveAttribute("aria-expanded", "true");
}

async function fechado(botao: Locator) {
  await expect(botao).toHaveAttribute("aria-expanded", "false");
  await expect(botao).toBeFocused();
}

const aberto = (page: Page) => page.locator(".pop.open");

test("menus pelo teclado: «Mais ações», colunas, «Mais» com diálogo e o sino; com o mouse nada muda", async ({ page }, info) => {
  await cadastrarEmpresa(page, "Menus Teclado", emailUnico("a11y.menu.teclado", info), { nome: "Admin Menus" });

  await test.step("«Mais ações»: entra, anda com volta, Tab e Esc fecham e devolvem o foco", async () => {
    await page.goto("/financeiro/contas-a-pagar");
    const botao = page.getByRole("button", { name: "Mais ações", exact: true });
    await abrirPeloTeclado(botao);
    const menu = page.getByRole("group", { name: "Opções", exact: true });
    const itens = menu.locator(".it");
    await expect(itens.first()).toBeFocused();
    await page.keyboard.press("ArrowDown");
    await expect(itens.nth(1)).toBeFocused();
    await page.keyboard.press("ArrowUp");
    await page.keyboard.press("ArrowUp"); // dá a volta
    await expect(itens.last()).toBeFocused();
    await page.keyboard.press("Home");
    await expect(itens.first()).toBeFocused();
    await page.keyboard.press("End");
    await expect(itens.last()).toBeFocused();

    await page.keyboard.press("Tab"); // além do último
    await fechado(botao);

    await abrirPeloTeclado(botao, "Space");
    await expect(itens.first()).toBeFocused();
    await page.keyboard.press("Shift+Tab"); // antes do primeiro
    await fechado(botao);

    await abrirPeloTeclado(botao);
    await expect(itens.first()).toBeFocused();
    await page.keyboard.press("Tab"); // no meio, o Tab segue dentro do menu
    await expect(itens.nth(1)).toBeFocused();
    await page.keyboard.press("Escape");
    await fechado(botao);
  });

  await test.step("período: o Tab anda entre as partes da data sem fechar o menu", async () => {
    const botao = page.getByTestId("periodo");
    await abrirPeloTeclado(botao);
    const ate = aberto(page).getByLabel("Até", { exact: true });
    await ate.focus();
    await ate.press("Tab"); // do dia para o mês: «Aplicar» está desligado, a data é o último item
    await expect(ate).toBeFocused();
    await expect(botao).toHaveAttribute("aria-expanded", "true");
    await page.keyboard.press("Escape");
    await fechado(botao);
  });

  await test.step("com o mouse: o foco fica no botão e as setas não entram no menu", async () => {
    const botao = page.getByRole("button", { name: "Mais ações", exact: true });
    await botao.click();
    await expect(aberto(page)).toBeVisible();
    await expect(botao).toBeFocused();
    await page.keyboard.press("ArrowDown");
    await expect(botao).toBeFocused();
    await botao.click();
    await expect(botao).toHaveAttribute("aria-expanded", "false");
  });

  await test.step("colunas: setas entre as caixas, Espaço marca sem fechar e o Tab além do fim fecha", async () => {
    await page.goto("/cadastros/clientes");
    const botao = page.getByRole("button", { name: "Colunas", exact: true });
    await abrirPeloTeclado(botao);
    const caixas = aberto(page).locator('input[type="checkbox"]:not(:disabled)');
    await expect(caixas.first()).toBeFocused();
    await page.keyboard.press("ArrowDown");
    await expect(caixas.nth(1)).toBeFocused();
    const marcada = await caixas.nth(1).isChecked();
    await page.keyboard.press("Space");
    await expect(caixas.nth(1)).toBeChecked({ checked: !marcada });
    await expect(botao).toHaveAttribute("aria-expanded", "true");
    await page.keyboard.press("End");
    await expect(aberto(page).getByRole("button", { name: "Restaurar padrão" })).toBeFocused();
    await page.keyboard.press("Tab");
    await fechado(botao);
  });

  await test.step("item que abre diálogo: ao fechar o diálogo o foco volta ao botão do menu", async () => {
    await page.goto("/itens/produtos");
    const botao = page.getByRole("button", { name: "Mais", exact: true });
    await abrirPeloTeclado(botao);
    const item = aberto(page).getByRole("button", { name: "Ajustar preços em massa" });
    await item.focus();
    await item.press("Enter");
    await expect(page.getByRole("dialog")).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await expect(botao).toBeFocused();
  });

  await test.step("sino (conteúdo baixado na hora): o foco entra quando o conteúdo chega", async () => {
    await page.reload();
    const botao = page.getByTestId("sino");
    await abrirPeloTeclado(botao);
    await expect(page.getByRole("group", { name: "Notificações", exact: true }).locator(":focus")).toHaveCount(1);
    await page.keyboard.press("Escape");
    await fechado(botao);
  });
});
