import { expect, test } from "@playwright/test";
import { verificaAbasRolaveis, verificaLayout, semRolagemLateral, aplicarTema } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { ateRevisar, continuar, escolherCliente, irAoPasso } from "./helpers/pedido-passos";
import { campoBusca, escolherOpcaoToque } from "./helpers/campos";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";
import { abrirAcoes, abrirEnvio, abrirLink, caixasDaLista, gerarVenda, selecionarNaLista } from "./helpers/pedido-celular";

test("orçamento, edição, venda e ações nos quatro perfis", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const email = emailUnico("m09", info);
  await cadastrarEmpresa(page, "Formulários M09", email, { nome: "Admin M09" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  expect(login.ok()).toBeTruthy();
  const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const cliente = await page.request.post("/v1/clientes", { headers, data: { tipo_pessoa: "PF", nome: "Cliente M09" } });
  expect(cliente.ok()).toBeTruthy();
  const canal = await page.request.post("/v1/canais-venda", { headers, data: { nome: "Canal M09", padrao: false } });
  expect(canal.ok()).toBeTruthy();
  const lojas = await (await page.request.get("/v1/lojas", { headers })).json();
  const produto = await page.request.post("/v1/produtos", { headers, data: { nome: "Produto M09", custo: "10,00", lojas: [{ loja_id: lojas[0].id, atual: "8" }] } });
  expect(produto.ok()).toBeTruthy();
  await page.goto("/orcamentos/novo?completo=1");
  const touch = perfil(info).toque;
  const busca = campoBusca(page, touch, "Cliente");
  await expect(busca).toBeVisible();
  await verificaLayout(page, { minimo: touch ? 44 : 0 });
  // G-01 (pedido em passos, LX-20): a trilha dos 4 passos substitui o índice de seções; cabe inteira, sem rolar e sem rótulo cortado
  const trilha = page.getByRole("list", { name: "Passos do pedido" });
  await expect(trilha.getByRole("button")).toHaveCount(4);
  if (touch && perfil(info).largura < 900) {
    expect(await trilha.evaluate((el) => el.scrollWidth <= el.clientWidth + 1), "trilha cabe sem rolar").toBe(true);
    for (const b of await trilha.locator("button b").all()) expect(await b.evaluate((el) => getComputedStyle(el).textOverflow !== "ellipsis" && el.scrollWidth <= el.clientWidth + 1)).toBe(true);
  }
  if (touch) {
    // o layout viewport não pode alargar (um elemento que estoura desloca a folha e a barra)
    expect(await page.evaluate(() => innerWidth)).toBe(info.project.use.viewport!.width);
  }
  await escolherCliente(page, "Cliente M09");
  await continuar(page);
  const nomeBusca = "Buscar produto por nome, código ou leitor";
  await escolherOpcaoToque(page, touch, nomeBusca, "Produto M09", /Produto M09/);
  await page.getByRole("textbox", { name: "Valor de Produto M09", exact: true }).fill("12,00");
  for (const width of touch ? [info.project.use.viewport!.width] : [1920, 1366]) {
    await page.setViewportSize({ width, height: info.project.use.viewport?.height ?? 900 });
    await page.evaluate(() => { (document.activeElement as HTMLElement)?.blur(); window.scrollTo(0, 0); });
    for (const theme of ["light", "dark"]) {
      await aplicarTema(page, theme);
      await verificaLayout(page, { minimo: touch ? 44 : 0 });
      await page.screenshot({ path: info.outputPath(`formulario-${width}-${theme}.png`) });
      await page.locator(".linhas-cartoes").first().screenshot({ path: info.outputPath(`itens-${width}-${theme}.png`) });
      await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
    }
  }
  await verificaLayout(page, { minimo: touch ? 44 : 0 });
  await expect(page.locator(".savebar").getByRole("link", { name: "Cancelar" })).toBeVisible();
  await continuar(page); // passo 3: pagamento
  await page.getByRole("radio", { name: /Parcelado/ }).click();
  await expect(page.getByLabel("Valor da parcela 1", { exact: true })).toBeVisible();
  await verificaLayout(page, { minimo: touch ? 44 : 0 });
  await page.getByRole("radio", { name: /À vista/ }).click();
  await ateRevisar(page);
  await page.getByTestId("salvar-pedido").click();
  await expect(page).toHaveURL(/\/orcamentos\/[0-9a-f-]+$/);
  const id = page.url().split("/").pop()!;
  await page.goto(`/orcamentos/${id}/editar`);
  await irAoPasso(page, 2); // o pedido salvo abre no passo 4; os itens ficam no passo 2
  await page.getByLabel("Quantidade de Produto M09", { exact: true }).fill("2");
  await page.getByLabel("Desconto de Produto M09", { exact: true }).fill("2");
  await page.getByTestId("salvar-pedido").click();
  await expect(page.getByTestId("valor-pedido")).toContainText("22,00");
  await gerarVenda(page, info);
  await expect(page).toHaveURL(/\/vendas\/[0-9a-f-]+$/);
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Venda nº");
  await verificaLayout(page, { minimo: touch ? 44 : 0 });
  await abrirEnvio(page, info);
  await expect(page.locator("button.it, .cel-acoes button").filter({ hasText: "Copiar link" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Por e-mail", exact: true })).toBeVisible();
  await page.keyboard.press("Escape");
  await abrirAcoes(page, info);
  await expect(perfil(info).celular ? page.getByRole("button", { name: "Alterar situação", exact: true }) : page.getByLabel("Alterar situação")).toBeVisible();
  await page.keyboard.press("Escape");
  await abrirLink(page, info);
  await expect(page.getByTestId("link-pedido")).toHaveAttribute("href", /\/p\//);
  for (const route of ["/vendas", "/orcamentos", "/vendas/devolucoes", "/vendas/vale-compras", "/vendas/comissoes", "/vendas/auxiliares"]) {
    await page.goto(route);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    if (route.endsWith("auxiliares")) {
      await page.getByRole("tab", { name: "Canais", exact: true }).click();
      await expect(page.getByText("Canal M09", { exact: true })).toBeVisible();
    }
    await verificaLayout(page, { minimo: touch ? 44 : 0 });
    for (const theme of ["light", "dark"]) {
      await aplicarTema(page, theme);
      await page.screenshot({ path: info.outputPath(`${route.replaceAll("/", "-")}-${theme}.png`), fullPage: true });
    }
  }
  if (touch) {
    // M-09: no celular o cabeçalho da lista mantém as ações secundárias (a regra de ≤ 760 px não as esconde mais)
    await page.goto("/vendas");
    const maisAcoes = page.getByRole("button", { name: "Mais ações" });
    await expect(maisAcoes).toBeVisible();
    // lote no celular: seleciona uma linha, abre as ações do pé, cancela e a seleção é limpa ao fechar o modo
    if (perfil(info).celular) {
      // as colunas viraram «Informações da lista», dentro de «Mais ações», junto de «Selecionar»
      await maisAcoes.click();
      await expect(page.getByRole("button", { name: "Informações da lista", exact: true })).toBeVisible();
      await page.getByRole("button", { name: "Selecionar", exact: true }).click();
      const caixa = caixasDaLista(page, info).first();
      await caixa.check();
      await page.getByTestId("lote-acoes").click();
      await expect(page.getByText("Gerar e-Assinaturas")).toBeVisible();
      await page.keyboard.press("Escape");
      await page.getByRole("button", { name: "Fechar seleção", exact: true }).click();
      await expect(caixasDaLista(page, info)).toHaveCount(0);
      await selecionarNaLista(page, info);
      await expect(caixasDaLista(page, info).first()).not.toBeChecked();
    } else {
      await expect(page.getByRole("button", { name: "Colunas", exact: true })).toBeVisible();
      await maisAcoes.click();
      await expect(maisAcoes).toHaveAttribute("aria-expanded", "true");
      await expect(page.getByText("Selecione na lista para ações em lote")).toBeVisible();
      await page.keyboard.press("Escape");
      const checkbox = page.locator("tbody").getByRole("checkbox").first();
      await checkbox.check();
      await expect(checkbox).toBeChecked();
      await page.getByRole("button", { name: /Mais a.*\(1\)/ }).click();
      await expect(page.getByText("Gerar e-Assinaturas")).toBeVisible();
      await page.keyboard.press("Escape");
      await checkbox.uncheck();
      await expect(checkbox).not.toBeChecked();
    }
    // Situações: Subir e Descer reordenam pelo toque
    await page.goto("/vendas/auxiliares");
    await page.getByRole("tab", { name: "Situações", exact: true }).click();
    const descer = page.getByRole("button", { name: /^Descer / }).first();
    const nome = (await descer.getAttribute("aria-label"))!.replace("Descer ", "");
    await descer.click();
    const linhas = page.locator(perfil(info).celular ? ".lista-cartao" : "tbody tr");
    await expect(linhas.nth(1).getByRole("button", { name: `Descer ${nome}` })).toBeVisible();
    await linhas.nth(1).getByRole("button", { name: `Subir ${nome}` }).click();
    await expect(linhas.nth(0).getByRole("button", { name: `Subir ${nome}` })).toBeVisible();
  }
});

// DUP-191: as situações de venda reordenam pelo `useOrdem` (toque: Subir/Descer; computador: arrastar) e a ordem persiste.
test("situações de venda: reordenar pelo toque ou arrastando e conferir depois de recarregar", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxo);
  await cadastrarEmpresa(page, "Ordem Situações", `ordem.${info.project.name}.${Date.now()}@nitrous.test`, { nome: "Admin Ordem" });

  const abrirSituacoesDeVenda = async () => {
    await page.goto("/vendas/auxiliares");
    await page.getByRole("tab", { name: "Situações", exact: true }).click();
    await page.getByRole("tab", { name: "De venda", exact: true }).click();
  };
  const p = perfil(info);
  const linhas = page.locator(p.celular ? ".lista-cartao" : "tbody tr");
  const nomes = async () =>
    (await linhas.evaluateAll((els) => els.map((el) => el.querySelector('button[aria-label^="Editar "]')?.getAttribute("aria-label") ?? ""))).map((n) => n.replace("Editar ", ""));

  await abrirSituacoesDeVenda();
  await expect(linhas.nth(1)).toBeVisible();
  const antes = await nomes();
  expect(antes.length).toBeGreaterThanOrEqual(2);
  const esperada = [antes[1]!, antes[0]!, ...antes.slice(2)];

  if (p.toque) {
    await linhas.nth(0).getByRole("button", { name: `Descer ${antes[0]}` }).click();
  } else {
    // solta antes do alvo: arrastar a 2.ª linha sobre a 1.ª troca as duas (a 1.ª sobre a 2.ª não muda nada)
    await linhas.nth(1).dragTo(linhas.nth(0));
  }
  await expect.poll(nomes).toEqual(esperada);

  await abrirSituacoesDeVenda();
  await expect(linhas.nth(1)).toBeVisible();
  await expect.poll(nomes).toEqual(esperada);
});
