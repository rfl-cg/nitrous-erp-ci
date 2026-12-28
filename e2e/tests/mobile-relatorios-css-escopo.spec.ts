import { expect, test } from "@playwright/test";
import { ehCelular, gavetaDoMenu, irPara } from "./helpers/navegacao";
import { LIMITE_INFERIOR_TOQUE, verificaLayout, semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// UI-09: o CSS de relatórios fica carregado na sessão inteira depois da primeira visita; ele não pode mexer nas outras telas.
// Antes: `@media (max-width: 760px) { .table-wrap { overflow: visible } }` global deixava tabelas largas (DRE, notas, venda) estourarem a página no celular.
test("UI-09 abrir um relatório e ir para a DRE (navegação do app, sem recarregar) não gera rolagem lateral nem solta o .table-wrap", async ({ page, isMobile }) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const email = emailUnico("ui09", test.info());
  await cadastrarEmpresa(page, "Escopo Relatorios", email, { nome: "Admin UI09" });

  // 1) abre uma tela de relatório (carrega relatorios.css)
  await page.goto("/relatorios");
  await expect(page.getByRole("heading", { level: 1 })).toContainText(/relatórios/i); // «Todos os relatórios»
  await expect(page.locator(".rel-raiz").first()).toBeAttached();
  const css = () => page.evaluate(() => [...document.styleSheets].some((s) => { try { return [...s.cssRules].some((r) => r.cssText.includes(".rel-raiz")); } catch { return false; } }));
  expect(await css(), "o CSS de relatórios precisa estar carregado para o teste valer").toBe(true);

  // 2) vai para a DRE clicando no menu real (dock no computador, gaveta no toque), sem recarregar: o CSS continua na página
  if (perfil(test.info()).toque && (await ehCelular(page))) {
    await irPara(page, true, "Financeiro", "DRE gerencial");
  } else if (perfil(test.info()).toque) {
    await page.getByTestId("menu-gaveta").tap();
    const gaveta = gavetaDoMenu(page);
    await gaveta.getByRole("button", { name: "Financeiro" }).tap();
    await gaveta.getByRole("link", { name: "DRE gerencial" }).tap();
  } else {
    await page.getByRole("button", { name: "Financeiro", exact: true }).hover();
    await page.getByRole("menu", { name: "Financeiro" }).getByRole("menuitem", { name: "DRE gerencial" }).click();
  }
  await expect(page.getByRole("heading", { level: 1 })).toContainText(/DRE/);
  expect(await css(), "a navegação não pode recarregar a página").toBe(true);

  // 3) a tabela larga continua rolando dentro do próprio quadro e a página não rola para o lado
  const overflows = await page.locator(".table-wrap").evaluateAll((els) => els.filter((e) => e.checkVisibility()).map((e) => getComputedStyle(e).overflowX));
  for (const o of overflows) expect(["auto", "scroll"], "`.table-wrap` fora de relatórios não pode virar overflow: visible").toContain(o);
  if (isMobile) await verificaLayout(page, { navegacao: ".top, .gv, .page-head" });
  else await semRolagemLateral(page, { referencia: "janela" });
});

// UI-09: os relatórios que a `RelatorioTela` devolve direto (sem o corpo padrão) também ficam sob `.rel-raiz`, senão perdem o estilo de relatório.
test("UI-09 carteira em risco, clientes inativos e custo que subiu têm a tabela e o paginador sob .rel-raiz", async ({ page, isMobile }) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const email = emailUnico("ui09b", test.info());
  await cadastrarEmpresa(page, "Escopo Relatorios B", email, { nome: "Admin UI09B" });
  for (const rota of ["/relatorios/vendas/carteira-em-risco", "/relatorios/cadastros/clientes-inativos", "/relatorios/estoque/custo-que-subiu"]) {
    await page.goto(rota);
    await expect(page.locator(".rel-raiz").first()).toBeAttached();
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    const fora = await page.evaluate(() => [...document.querySelectorAll(".table-wrap, .pager, .toolbar .btn, .empty-state .btn")].filter((e) => !e.closest(".rel-raiz")).map((e) => e.className));
    expect(fora, `${rota}: elementos fora de .rel-raiz`).toEqual([]);
    if (isMobile) {
      const pequenos = await page.evaluate((limite) => [...document.querySelectorAll(".rel-raiz .toolbar .btn, .rel-raiz .pager .btn, .rel-raiz .empty-state .btn")].filter((e) => (e as HTMLElement).checkVisibility() && e.getBoundingClientRect().height <= limite).map((e) => (e.textContent ?? "").trim()), LIMITE_INFERIOR_TOQUE);
      expect(pequenos, `${rota}: botões menores que 44 px`).toEqual([]);
    }
  }
});

// UI-10: boletos.css, financeiro.css e passos.css ficam na sessão depois da primeira visita; as regras deles não podem mexer em outras telas.
async function cadastrar(page: import("@playwright/test").Page, tag: string, projeto: string) {
  await cadastrarEmpresa(page, "Escopo CSS Dez", `ui10.${tag}.${Date.now()}.${projeto}@nitrous.test`, { nome: "Admin UI10" });
}
async function irPeloMenu(page: import("@playwright/test").Page, toque: boolean, modulo: string, destino: string, emTarefa = false) {
  if (toque && (await ehCelular(page))) return irPara(page, true, modulo, destino, { emTarefa });
  if (toque) {
    await page.getByTestId("menu-gaveta").tap();
    const gaveta = gavetaDoMenu(page);
    await gaveta.getByRole("button", { name: modulo, exact: true }).tap();
    await gaveta.getByRole("link", { name: destino, exact: true }).tap();
  } else {
    await page.getByRole("button", { name: modulo, exact: true }).hover();
    await page.getByRole("menu", { name: modulo }).getByRole("menuitem", { name: destino, exact: true }).click();
  }
}
for (const d of [{ nome: "financeiro.css", rota: "/financeiro/dre", css: ".fin-dre" }, { nome: "boletos.css", rota: "/financeiro/boletos", css: ".bol-resumo" }]) {
  test(`UI-10 ${d.nome}: o @media print dele não esconde o cabeçalho e o dock de outras telas`, async ({ page, isMobile }) => {
    test.skip(isMobile || perfil(test.info()).toque, "no toque o dock não existe");
    test.setTimeout(TEMPO.fluxoLongo);
    await cadastrar(page, d.nome.split(".")[0], test.info().project.name);
    await page.goto(d.rota);
    // o que vale é o CSS da tela estar carregado (o resumo dos boletos só aparece com boletos; a empresa nova não tem)
    await expect.poll(() => page.evaluate((sel) => [...document.styleSheets].some((s) => { try { return [...s.cssRules].some((r) => r.cssText.includes(sel)); } catch { return false; } }), d.css), { message: `${d.nome} carregado` }).toBe(true);
    await irPeloMenu(page, false, "Vendas", "Vendas");
    await expect(page.getByRole("heading", { level: 1 })).toContainText(/Vendas/);
    await page.emulateMedia({ media: "print" });
    await expect(page.locator("header.top")).toBeVisible();
    await expect(page.locator("nav.dock")).toBeVisible();
  });
}
test("UI-10 passos.css: botão primário desabilitado por aria fora dos passos continua com opacidade 1", async ({ page }) => {
  test.setTimeout(TEMPO.fluxoLongo);
  await cadastrar(page, "passos", test.info().project.name);
  await page.goto("/vendas/novo?completo=1");
  await expect(page.locator(".passos-bar").first()).toBeAttached();
  await irPeloMenu(page, perfil(test.info()).toque, "Financeiro", "DRE gerencial", true); // sai de um formulário: no celular, pela busca do alto
  await expect(page.getByRole("heading", { level: 1 })).toContainText(/DRE/);
  const opacidade = await page.evaluate(() => {
    const b = document.createElement("button");
    b.className = "btn primary";
    b.setAttribute("aria-disabled", "true");
    document.querySelector(".page")!.appendChild(b);
    const o = getComputedStyle(b).opacity;
    b.remove();
    return o;
  });
  expect(opacidade).toBe("1");
});
