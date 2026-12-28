import { expect, test, type Page } from "@playwright/test";
import { entrar, cadastrarEmpresa, SENHA } from "./helpers/empresa";
import { sairDaConta } from "./helpers/navegacao";

// S-03 — o usuário logado troca a própria senha pelo menu da conta (API real + banco real).

const run = Date.now().toString(36);
const mail = `minha-senha.${run}@nitrous.test`;
const NOVA = "senha-e2e-nova-456";

test.describe.serial("Trocar a própria senha", () => {
  let page: Page;
  test.beforeAll(async ({ browser }) => {
    page = await browser.newPage();
  });
  test.afterAll(async () => page.close());

  test("cadastra a empresa", async () => {
    await cadastrarEmpresa(page, `Loja Senha ${run}`, mail, { nome: "Admin Senha" });
  });

  test("valida os campos no modal antes de enviar", async () => {
    await page.getByTestId("menu-conta").click();
    await page.getByTestId("trocar-senha").click();
    const modal = page.getByRole("dialog", { name: "Alterar senha" });
    await expect(modal).toBeVisible();
    await modal.getByTestId("senha-atual").fill(SENHA);
    await modal.getByTestId("senha-nova").fill("curta");
    await modal.getByTestId("senha-confirmar").fill("outra");
    await modal.getByTestId("senha-salvar").click();
    await expect(modal.getByText("Use pelo menos 8 caracteres.", { exact: true })).toBeVisible();
    await expect(modal.getByText("A confirmação não é igual à nova senha.")).toBeVisible();
  });

  test("a senha atual errada mostra o erro no campo", async () => {
    const modal = page.getByRole("dialog", { name: "Alterar senha" });
    await modal.getByTestId("senha-atual").fill("senha-errada-999");
    await modal.getByTestId("senha-nova").fill(NOVA);
    await modal.getByTestId("senha-confirmar").fill(NOVA);
    await modal.getByTestId("senha-salvar").click();
    await expect(modal.getByText("Senha atual incorreta.")).toBeVisible();
  });

  test("troca a senha, sai e entra só com a nova", async () => {
    const modal = page.getByRole("dialog", { name: "Alterar senha" });
    await modal.getByTestId("senha-atual").fill(SENHA);
    await modal.getByTestId("senha-salvar").click();
    await expect(page.getByText("Senha alterada.")).toBeVisible();
    await expect(modal).toBeHidden();

    // a sessão que trocou continua aberta
    await page.reload();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin");

    await sairDaConta(page, false);

    await entrar(page, mail, { senha: SENHA });
    await expect(page.getByText("E-mail ou senha incorretos.")).toBeVisible();

    await entrar(page, mail, { senha: NOVA });
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin");
  });
});
