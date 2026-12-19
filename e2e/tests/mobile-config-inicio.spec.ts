import { cadastrarConfirmado, criarContaConfirmada } from "./helpers/confirmacao-email";
import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { fazerDepois } from "./helpers/primeiro-acesso";
import { verificaLayout, aplicarTema } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { emailUnico, SENHA } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { esperarFechamentoDasFolhas } from "./helpers/esperas";

// M-14 em testes independentes, para caber no tempo mesmo com a CI carregada. Cada teste cria a própria empresa pela
// API (cookie de sessão no contexto, como o navegador), exceto o de autenticação, que segue pela tela de cadastro.
// Os testes rodam em série (workers: 1), e cada um confere os dois temas em todas as telas que lhe cabem.

/** Cria a empresa pela API e abre o Início. O passo a passo de boas-vindas (E-04) é tratado pelo helper. */
async function entrarPelaApi(page: Page, info: TestInfo, nome: string) {
  const r = await cadastrarConfirmado(page.request, base + "/v1/auth/cadastro", {
    data: { empresa: `Configurações M14 ${nome}`, nome: "Admin M14", email: `m14.${nome}.${info.project.name}.${Date.now()}@nitrous.test`, senha: SENHA },
  });
  expect(r.ok(), await r.text()).toBeTruthy();
  await page.goto("/");
  await fazerDepois(page);
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin");
}

/** Confere a tela atual nos dois temas: layout no toque e captura de tela para revisão. */
function conferidor(page: Page, info: TestInfo) {
  return async (nome: string) => {
    for (const tema of ["light", "dark"]) {
      await aplicarTema(page, tema);
      if (perfil(info).toque) await verificaLayout(page, {
        formularios: true,
        navegacao: ".top, .gv, .page:has([data-m14]) .btn, .page:has([data-m14]) .icon-btn, .auth .btn, .auth-alt, .auth-forgot",
      });
      await page.screenshot({ path: info.outputPath(`${nome}-${tema}.png`), fullPage: true });
    }
  };
}

async function visitar(page: Page, info: TestInfo, conferir: (nome: string) => Promise<void>, rotas: string[]) {
  for (const rota of rotas) {
    await page.goto(rota);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await expect(page.locator(".spinner")).toHaveCount(0);
    await conferir(rota.replaceAll("/", "-") || "inicio");
    if (perfil(info).celular && ["/configuracoes/lojas", "/configuracoes/grupos"].includes(rota)) {
      await expect(page.locator(".lista-cartao").first()).toBeVisible();
    }
  }
}

/** Abas internas: cada auxiliar conserva todas as funções, inclusive no toque. */
async function auxiliares(page: Page, conferir: (nome: string) => Promise<void>, modulos: string[]) {
  for (const modulo of modulos) {
    await page.goto(`/${modulo}/auxiliares`);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    const abas = page.getByRole("tablist").last().getByRole("tab");
    const nomes = await abas.allTextContents();
    for (let i = 0; i < nomes.length; i++) {
      await page.goto(`/${modulo}/auxiliares`);
      await page.getByRole("tablist").last().getByRole("tab", { name: nomes[i], exact: true }).click();
      await expect(page.locator(".spinner, .skeleton")).toHaveCount(0);
      await conferir(`${modulo}-aba-${i}`);
    }
  }
}

async function formularios(page: Page, conferir: (nome: string) => Promise<void>, itens: [string, string, string][]) {
  for (const [rota, botao, titulo] of itens) {
    await page.goto(`/configuracoes/${rota}`);
    await page.getByRole("button", { name: botao, exact: true }).click();
    await expect(page.getByRole("dialog", { name: titulo })).toBeVisible();
    await conferir(`${rota}-formulario`);
    await page.keyboard.press("Escape");
    await esperarFechamentoDasFolhas(page); // no toque o Escape fecha a folha com um history.back() assíncrono: sem esperar, o goto seguinte aborta (ERR_ABORTED)
  }
}

test("autenticação: telas de entrada e cadastro pela tela", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const conferir = conferidor(page, info);
  for (const rota of ["/login", "/esqueci-senha", "/redefinir-senha?token=m14-invalido", "/cadastro"]) {
    await page.goto(rota);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await conferir(rota.split("?")[0].slice(1));
  }
  // cadastro:ok a tela de cadastro já está aberta pelo laço acima (conferida em cada rota); só o preenchimento sai daqui
  await page.getByLabel("Nome da empresa").fill("Configurações M14");
  await page.getByLabel("Seu nome").fill("Admin M14");
  await page.getByLabel("E-mail").fill(emailUnico("m14", info));
  await page.getByLabel("Senha").fill(SENHA);
  await criarContaConfirmada(page);
  await fazerDepois(page);
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin");
});

test("início e conta: Início e trocar senha", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const conferir = conferidor(page, info);
  await entrarPelaApi(page, info, "inicio");
  await visitar(page, info, conferir, ["/"]);
  await page.goto("/");
  await page.getByRole("button", { name: perfil(info).toque ? "Abrir menu" : "Sua conta", exact: true }).click();
  await page.getByRole("button", { name: "Trocar senha", exact: true }).click();
  await expect(page.getByTestId("senha-atual")).toBeVisible();
  await conferir("minha-senha");
  await page.getByRole("button", { name: "Cancelar", exact: true }).click();
});

test("configurações A: central, empresa, gerais, marca, lojas e grupos", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const conferir = conferidor(page, info);
  await entrarPelaApi(page, info, "cfga");
  await visitar(page, info, conferir, [
    "/configuracoes", "/configuracoes/lojas", "/configuracoes/empresa", "/configuracoes/gerais", "/configuracoes/marca", "/configuracoes/grupos",
  ]);
  await formularios(page, conferir, [
    ["lojas", "Nova loja", "Nova loja"],
    ["grupos", "Novo grupo", "Novo grupo de acesso"],
  ]);
});

test("configurações B: numerações, e-mails, avisos, chaves de API, aplicativos e migração", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const conferir = conferidor(page, info);
  await entrarPelaApi(page, info, "cfgb");
  await visitar(page, info, conferir, [
    "/configuracoes/numeracoes", "/configuracoes/emails", "/configuracoes/avisos-email",
    "/configuracoes/chaves-api", "/configuracoes/aplicativos", "/configuracoes/migracao-gestaoclick",
  ]);
  await formularios(page, conferir, [["chaves-api", "Nova chave", "Nova chave de API"]]);
});

test("auxiliares de cadastros e itens", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const conferir = conferidor(page, info);
  await entrarPelaApi(page, info, "auxa");
  await auxiliares(page, conferir, ["cadastros", "itens"]);
});

test("auxiliares de vendas, estoque, financeiro e fiscal", async ({ page }, info) => {
  // quatro módulos com várias abas cada: ~2,8 min com a máquina livre; folga para a CI carregada
  test.setTimeout(2 * TEMPO.fluxoLongo);
  const conferir = conferidor(page, info);
  await entrarPelaApi(page, info, "auxb");
  await auxiliares(page, conferir, ["vendas", "estoque", "financeiro", "fiscal"]);
});
