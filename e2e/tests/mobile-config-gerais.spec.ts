import { criarContaConfirmada } from "./helpers/confirmacao-email";
import { expect, test } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { fazerDepois } from "./helpers/primeiro-acesso";
import { emailUnico, SENHA } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { abrirParteDoItem } from "./helpers/cadastro";

// CF-04: configurações gerais e estoque do kit. Roda no desktop e nos perfis de toque (nome `mobile-*`).
test("configura regras gerais e aplica registros na lista", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const ctx = await contextoDoPerfil(browser, info);
  const page = await ctx.newPage();
  try {
    // cadastro:ok confere a resposta do /auth/cadastro e a saída da tela antes de seguir; o cadastrarEmpresa não expõe esses passos
    await page.goto("/cadastro");
    await page.getByLabel("Nome da empresa").fill("Gerais E2E");
    await page.getByLabel("Seu nome").fill("Admin Gerais");
    await page.getByLabel("E-mail").fill(emailUnico("cf04", info));
    await page.getByLabel("Senha").fill(SENHA);
    const cadastro = page.waitForResponse((r) => r.url().endsWith("/auth/cadastro"), { timeout: 60000 });
    await criarContaConfirmada(page);
    await fazerDepois(page);
    expect((await cadastro).status()).toBe(200);
    await page.waitForURL((url) => url.pathname !== "/cadastro", { timeout: 60000 });

    await page.goto("/configuracoes/gerais");
    const bloqueio = page.getByRole("switch", { name: "Bloquear CPF/CNPJ repetido" });
    await expect(page.getByLabel("Registros por página")).toHaveValue("20");
    await expect(bloqueio).toHaveAttribute("aria-checked", "true");
    await page.getByLabel("Registros por página").selectOption("30");
    await bloqueio.click();
    await verificaLayout(page, { minimo: perfil(info).toque ? 44 : 0, formularios: true });
    await page.getByRole("button", { name: "Salvar configurações" }).click();
    await expect(page.getByText("Configurações salvas.")).toBeVisible();
    await page.reload();
    await expect(page.getByLabel("Registros por página")).toHaveValue("30");
    await expect(page.getByRole("switch", { name: "Bloquear CPF/CNPJ repetido" })).toHaveAttribute("aria-checked", "false");

    // CEL-04 e CEL-09A: no celular as listas de clientes e de produtos carregam por partes, sem páginas; o tamanho é conferido na de serviços
    await page.goto(perfil(info).celular ? "/itens/servicos" : "/cadastros/clientes");
    await expect(page.getByLabel("Itens por página")).toHaveValue("30");

    await page.goto("/itens/produtos/novo");
    await page.getByRole("switch", { name: "É um kit (composição)" }).click();
    await abrirParteDoItem(page, "Composição"); // CEL-09B: no celular o cadastro é em partes
    await page.getByLabel("Estoque do kit").selectOption("kit");
    await expect(page.getByLabel("Estoque do kit")).toHaveValue("kit");
    await verificaLayout(page, { minimo: perfil(info).toque ? 44 : 0, formularios: true });
  } finally {
    await ctx.close();
  }
});
