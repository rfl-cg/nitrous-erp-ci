import { expect, test, type Locator, type Page } from "@playwright/test";
import { verificaLayout, semRolagemLateral, aplicarTema } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { abrirDados, ateRevisar, continuar } from "./helpers/pedido-passos";
import { caixaBusca, campoBusca } from "./helpers/campos";
import { lerDoRepo } from "./helpers/arquivos";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";

/** Emula o teclado virtual: a janela visível (visualViewport) encolhe 45%. */
const TECLADO = 0.45;
const abrirTeclado = (page: Page) => page.evaluate((fracao) => {
  const viewport = window.visualViewport!;
  Object.defineProperty(viewport, "height", { configurable: true, value: Math.round(window.innerHeight * (1 - fracao)) });
  viewport.dispatchEvent(new Event("resize"));
}, TECLADO);
const fecharTeclado = (page: Page) => page.evaluate(() => {
  Reflect.deleteProperty(window.visualViewport!, "height");
  window.visualViewport!.dispatchEvent(new Event("resize"));
});
/** O campo com foco precisa ficar inteiro acima da barra de salvar (e dentro da janela visível). */
const acimaDaBarra = (campo: Locator) => campo.evaluate((el) => {
  const r = el.getBoundingClientRect();
  const vv = window.visualViewport!;
  const barra = document.querySelector(".savebar")!.getBoundingClientRect().top;
  return { topo: Math.round(r.top), base: Math.round(r.bottom), barra: Math.round(barra), janela: Math.round(vv.offsetTop + vv.height), ok: r.top >= vv.offsetTop && r.bottom <= barra && r.bottom <= vv.offsetTop + vv.height };
});

test("formulário preserva desktop e usa folha e barra acima do teclado no toque", async ({ page }, info) => {
  const email = emailUnico("m07", info);
  await cadastrarEmpresa(page, "Formulários M07", email, { nome: "Admin M07" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  expect(login.ok()).toBeTruthy();
  const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const cliente = await page.request.post("/v1/clientes", { headers, data: { tipo_pessoa: "PF", nome: "Cliente M07" } });
  expect(cliente.ok()).toBeTruthy();
  const lojas = await (await page.request.get("/v1/lojas", { headers })).json();
  const produto = await page.request.post("/v1/produtos", { headers, data: { nome: "Produto M07", custo: "10,00", lojas: [{ loja_id: lojas[0].id, atual: "8" }] } });
  expect(produto.ok()).toBeTruthy();
  const leitor = await page.request.post("/v1/produtos", { headers, data: { nome: "Produto Leitor M07", codigo_barras: "7891000100103", custo: "5,00", lojas: [{ loja_id: lojas[0].id, atual: "20" }] } });
  expect(leitor.ok()).toBeTruthy();
  await page.goto("/vendas/novo");
  const touch = perfil(info).toque;
  const busca = campoBusca(page, touch, "Cliente");
  await expect(busca).toBeVisible();
  const medida = { minimo: touch ? 44 : 0, formularios: touch };
  await verificaLayout(page, medida);
  // colunas por perfil: celular 1; tablet em retrato 2; tablet em paisagem e computador usam o layout do computador (4 + índice lateral)
  await abrirDados(page); // pedido em passos: os campos de cabeçalho ficam em «Dados da venda» (recolhido no toque)
  const grade = page.locator(".fgrid.g4").first();
  const colunas = await grade.evaluate((el) => getComputedStyle(el).gridTemplateColumns.split(" ").length);
  expect(colunas, "colunas da grade").toBe(perfil(info).celular ? 1 : perfil(info).largura <= 1100 ? 2 : 4);
  if (perfil(info).largura >= 900) {
    // a trilha dos passos substitui o índice lateral: em coluna no computador, em linha (4 faixas) no toque
    expect(await page.locator(".trilha").evaluate((el) => getComputedStyle(el).gridTemplateColumns.split(" ").length), "trilha dos passos").toBe(touch ? 4 : 1);
    expect((await page.locator(".savebar").boundingBox())!.height, "barra em uma linha").toBeLessThan(75);
  }
  if (touch) {
    // o layout viewport não pode alargar (um elemento que estoura desloca a folha e a barra)
    expect(await page.evaluate(() => innerWidth)).toBe(info.project.use.viewport!.width);
  }
  await busca.click();
  if (touch) {
    const folha = page.getByRole("dialog", { name: "Cliente", exact: true });
    await expect(folha).toBeVisible();
    await folha.getByRole("textbox", { name: "Cliente", exact: true }).fill("inexistente");
    await expect(folha.getByRole("status")).toHaveText("Nenhum resultado.");
    await folha.getByRole("button", { name: "Fechar", exact: true }).click();
    await expect(folha).toBeHidden();
    await expect(page.getByRole("textbox", { name: "Número", exact: true })).toHaveCSS("font-size", "16px");
    await page.screenshot({ path: info.outputPath("barra-com-teclado.png") });
  } else {
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await expect(page.locator(".savebar")).toHaveCSS("position", "sticky");
  }
  await campoBusca(page, touch, "Cliente").click();
  const pesquisa = caixaBusca(page, touch, "Cliente");
  if (touch) {
    await abrirTeclado(page);
    await expect(page.locator(".sheet-overlay")).toHaveCSS("height", `${await page.evaluate(() => visualViewport!.height)}px`);
    await verificaLayout(page, medida);
    await page.screenshot({ path: info.outputPath("busca-com-teclado.png") });
  }
  await pesquisa.fill("Cliente M07");
  if (touch) await fecharTeclado(page);
  await page.getByRole("option", { name: "Cliente M07" }).click();
  await expect(page.getByTestId("cliente-escolhido")).toContainText("Cliente M07");
  await continuar(page); // passo 2: itens e transporte
  if (touch) {
    const frete = page.getByRole("textbox", { name: "Valor do frete", exact: true });
    await frete.focus();
    await abrirTeclado(page);
    const alturaTeclado = await page.evaluate(() => innerHeight - visualViewport!.height);
    await expect(page.locator(".savebar")).toHaveCSS("bottom", `${alturaTeclado}px`);
    await expect(page.locator(".savebar")).toHaveCSS("position", "fixed");
    expect(await acimaDaBarra(frete), "frete acima da barra").toMatchObject({ ok: true });
    // rolar com o teclado aberto: a página não puxa de volta para o campo
    await page.evaluate(() => window.scrollTo(0, 0));
    const antes = await page.evaluate(() => scrollY);
    await page.evaluate(() => { window.scrollBy(0, 150); visualViewport!.dispatchEvent(new Event("scroll")); });
    await page.waitForTimeout(250);
    expect(await page.evaluate(() => scrollY), "rolagem do usuário preservada").toBe(antes + 150);
    await fecharTeclado(page);
  }

  const nomeBusca = "Buscar produto por nome, código ou leitor";
  const item = campoBusca(page, touch, nomeBusca);
  await item.click();
  const buscaItem = caixaBusca(page, touch, nomeBusca);
  if (touch) {
    // enquanto a busca corre a folha diz "Buscando…", não "Nenhum resultado."
    let retomarBusca!: () => void;
    const esperaBusca = new Promise<void>(resolve => { retomarBusca = resolve; });
    let buscaIniciada!: () => void;
    const inicioBusca = new Promise<void>(resolve => { buscaIniciada = resolve; });
    await page.route("**/itens/sugestoes*", async rota => { buscaIniciada(); await esperaBusca; await rota.continue(); });
    await buscaItem.fill("zzzzinexistente");
    await expect(page.getByRole("dialog", { name: nomeBusca }).getByRole("status")).toHaveText("Buscando…");
    await inicioBusca;
    await page.getByRole("dialog", { name: nomeBusca }).getByRole("button", { name: "Fechar", exact: true }).click();
    await item.click();
    await expect(buscaItem).toHaveValue("zzzzinexistente");
    retomarBusca();
    await expect(page.getByRole("dialog", { name: nomeBusca }).getByRole("status")).toHaveText("Nenhum resultado.");
    await page.unroute("**/itens/sugestoes*");
    await buscaItem.fill("");
    // A resposta do Enter não pode selecionar o produto depois de cancelar a folha.
    let liberar!: () => void;
    const bloqueio = new Promise<void>(resolve => { liberar = resolve; });
    let iniciou!: () => void;
    const requisicao = new Promise<void>(resolve => { iniciou = resolve; });
    await page.route("**/itens/sugestoes*", async rota => {
      iniciou();
      await bloqueio;
      await rota.continue();
    });
    await buscaItem.fill("7891000100103");
    await buscaItem.press("Enter");
    await requisicao;
    await page.getByRole("dialog", { name: nomeBusca }).getByRole("button", { name: "Fechar", exact: true }).click();
    const resposta = page.waitForResponse(r => r.url().includes("/itens/sugestoes"));
    liberar();
    await (await resposta).finished();
    await page.unrouteAll({ behavior: "wait" });
    await page.evaluate(() => new Promise<void>(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))));
    await expect(page.getByRole("textbox", { name: "Valor de Produto Leitor M07", exact: true })).toHaveCount(0);
    await item.click();
    await buscaItem.fill("");
  }
  // leitor de código de barras: digitar e dar Enter na hora adiciona o item exato do código
  // (Enter com código exato é do toque; o computador mantém o comportamento da busca de antes.)
  if (touch) {
    await buscaItem.fill("7891000100103");
    await buscaItem.press("Enter");
    await expect(page.getByRole("textbox", { name: "Valor de Produto Leitor M07", exact: true })).toBeVisible();
    // no toque a folha continua aberta para a leitura seguinte
    await expect(page.getByRole("dialog", { name: nomeBusca })).toBeVisible();
    await expect(buscaItem).toHaveValue("");
    await page.getByRole("dialog", { name: nomeBusca }).getByRole("button", { name: "Fechar", exact: true }).click();
    await item.click();
  }
  await buscaItem.fill("Produto M07");
  await page.getByRole("option", { name: /^Produto M07/ }).click();
  await page.getByRole("textbox", { name: "Valor de Produto M07", exact: true }).fill("12,00");
  if (touch) {
    // a trilha dos passos substitui o índice lateral (.form-nav): em linha (4 faixas) em todos os perfis de toque
    expect(await page.locator(".trilha").evaluate((el) => getComputedStyle(el).gridTemplateColumns.split(" ").length), "trilha dos passos").toBe(4);
    expect(await page.locator(".linhas-cartoes tr").first().evaluate(row => {
      const cells = [...row.children].map(el => el.getBoundingClientRect());
      return cells.every((a, i) => cells.slice(i + 1).every(b =>
        a.right <= b.left + 1 || b.right <= a.left + 1 || a.bottom <= b.top + 1 || b.bottom <= a.top + 1));
    })).toBeTruthy();
    // campo de quantidade da linha com o teclado aberto: também fica acima da barra
    const quantidade = page.getByRole("textbox", { name: /^Quantidade de Produto M07/ });
    await quantidade.focus();
    await abrirTeclado(page);
    expect(await acimaDaBarra(quantidade), "quantidade acima da barra").toMatchObject({ ok: true });
    await fecharTeclado(page);
  }
  for (const width of touch ? [info.project.use.viewport!.width] : [1920, 1366]) {
    await page.setViewportSize({ width, height: info.project.use.viewport?.height ?? 900 });
    await page.evaluate(() => { (document.activeElement as HTMLElement)?.blur(); window.scrollTo(0, 0); });
    for (const theme of ["light", "dark"]) {
      await aplicarTema(page, theme);
      await verificaLayout(page, medida);
      await page.screenshot({ path: info.outputPath(`formulario-${width}-${theme}.png`) });
      await page.locator(".linhas-cartoes").first().screenshot({ path: info.outputPath(`itens-${width}-${theme}.png`) });
      await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
    }
  }
  await verificaLayout(page, medida);
  await expect(page.locator(".savebar").getByRole("link", { name: "Cancelar" })).toBeVisible();
  await ateRevisar(page);
  await page.getByTestId("salvar-pedido").click();
  await expect(page).toHaveURL(/\/vendas\/[0-9a-f-]+$/);
});


test("campos sensíveis usam Input kind", () => {
  const sensivel = /(?:aria-label|label)="(?:CPF|CNPJ|CEP|Telefone|Celular|E-mail)/;
  for (const arquivo of ["fiscal/NotaForm.tsx", "itens/ItemForm.tsx", "vendas/Devolucoes.tsx", "fiscal/Auxiliares.tsx", "fiscal/nfse/NotaServicoForm.tsx", "cadastros/PessoaForm.tsx", "cadastros/Funcionarios.tsx"]) {
    const linhas = lerDoRepo("apps", "web", "src", "pages", arquivo).split("\n");
    linhas.forEach((linha, i) => {
      if (!/<Input\b/.test(linha)) return;
      // o rótulo está no próprio campo (aria-label) ou no <Field label> da linha de cima
      if (sensivel.test(linha) || sensivel.test(linhas[i - 1] ?? "")) expect(linha, `${arquivo}:${i + 1}`).toContain("kind=");
    });
  }
});
