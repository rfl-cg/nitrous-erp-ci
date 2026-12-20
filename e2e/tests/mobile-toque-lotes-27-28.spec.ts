import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { vigiarErrosDaPagina } from "./helpers/erros-pagina";
import { verificaLayout } from "./helpers/layout";
import { irPara } from "./helpers/navegacao";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { alvosDe44, campoLivreComTeclado } from "./helpers/toque-lotes";

// TOQUE-03: toque das telas dos lotes 27 e 28 que ainda não tinham fluxo de toque: Painel, Busca global, Canais de venda
// (Contas, Anúncios, Pedidos) e Entregas/Rotas do gestor. Abre pelo menu, cria o preparo pela API e confere: alvos ≥ 44 px,
// sem rolagem lateral, teclado que não cobre o campo e página sem erro. O Assistente já tem `mobile-assistente-ia`.

test("Painel, Busca global, Canais de venda e Entregas/Rotas: layout de toque e página sem erro", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { toque } = perfil(info);
  const { erros } = vigiarErrosDaPagina(page);
  const email = emailUnico("toque03", info);
  await cadastrarEmpresa(page, "Toque 03 Telas", email, { nome: "Admin Toque" });
  const { post } = await apiLogada(page.request, email);
  const nomeCliente = `Cliente Toque ${email.split("@")[0]}`;
  await post("/clientes", { nome: nomeCliente, tipo_pessoa: "PF" });

  // Painel (Início)
  await expect(page.getByRole("heading", { level: 1, name: /^(Bom dia|Boa tarde|Boa noite), \S/ })).toBeVisible();
  if (toque) await verificaLayout(page, { formularios: true });

  // Busca global: campo único e resultados
  await page.getByTestId("busca-global").click();
  const busca = page.getByRole("dialog", { name: "Paleta de comandos" });
  await expect(busca).toBeVisible();
  const campo = busca.getByLabel("Busca global");
  await campo.fill(nomeCliente);
  await expect(busca.getByText(nomeCliente).first()).toBeVisible({ timeout: TEMPO.outro(20_000) });
  if (toque) {
    await expect(campo).toHaveCSS("font-size", "16px");
    await alvosDe44(busca.locator(".cmdk-list"), "[role=option], button");
    await campoLivreComTeclado(page, campo, info);
    await verificaLayout(page);
  }
  await page.keyboard.press("Escape");
  await expect(busca).toBeHidden();

  // Canais de venda: Contas, Anúncios e Pedidos, pelo menu
  const telas: [string, string, string, RegExp][] = [
    ["Canais de venda", "Canais", "/canais", /Canais/],
    ["Canais de venda", "Anúncios", "/canais/anuncios", /Anúncios/],
    ["Canais de venda", "Pedidos dos canais", "/canais/pedidos", /Pedidos/],
    ["Vendas", "Entregas", "/vendas/entregas", /Entregas/],
    ["Vendas", "Rotas de visita", "/vendas/rotas-visita", /Rotas/],
  ];
  let moduloAberto = "";
  for (const [modulo, sub, rota, titulo] of telas) {
    // o menu abre uma vez por módulo; as telas seguintes do mesmo módulo entram pela rota (a gaveta já vem com o módulo aberto)
    if (modulo !== moduloAberto) await irPara(page, toque, modulo, sub);
    else await page.goto(rota);
    moduloAberto = modulo;
    await expect(page).toHaveURL(new RegExp(`${rota}(\\?|$)`));
    await expect(page.getByRole("heading", { level: 1, name: titulo }).first()).toBeVisible();
    if (toque) await verificaLayout(page, { formularios: true });
  }

  expect(erros, "erros da página").toEqual([]);
});
