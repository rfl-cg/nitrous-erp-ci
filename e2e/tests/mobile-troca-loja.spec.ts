import { expect, test, type APIRequestContext, type Page, type TestInfo } from "@playwright/test";
import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { avisoDeErro, avisoDeSucesso } from "./helpers/aviso";
import { entrar } from "./helpers/empresa";
import { respostaProblema } from "./helpers/falhar-rota";
import { semRolagemLateral } from "./helpers/layout";
import { gavetaDoMenu } from "./helpers/navegacao";
import { TEMPO } from "./helpers/tempos";

// TROCA-LOJA-62: ao trocar de loja, a «cortina laranja» diz onde a pessoa está. Só depois de o servidor aceitar, sem mostrar
// número da loja anterior quando abre, sem perder o que está digitado, e sai sozinha, no toque ou no Esc. Roda no computador e nos 5 perfis de toque.

/** Pede a loja pelo seletor do topo (no toque ele abre uma folha). */
async function pedirNoTopo(page: Page, nome: string) {
  await page.getByTestId("loja-atual").click();
  // `.sheet-overlay`: a folha que acabou de fechar deixa uma cópia inerte durante a animação de saída
  await page.locator(".pop.open button, .sheet-overlay button").filter({ hasText: nome }).click();
}

/** Pede a loja pela gaveta do menu (só no toque). */
async function pedirNaGaveta(page: Page, nome: string) {
  await page.getByTestId("menu-gaveta").click();
  const gaveta = gavetaDoMenu(page);
  await gaveta.locator('[aria-controls="gv-lojas"]').click();
  await gaveta.locator("#gv-lojas").getByRole("button", { name: nome }).click();
}

test("troca de loja: cortina, dados da loja nova, fechar, falha, menos movimento e Modo vendedor", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const a = `Matriz Troca ${info.project.name}`;
  // nome comprido de propósito: até duas linhas na cortina, sem estourar a janela estreita
  const b = `Zona Sul Atacado e Varejo de Materiais ${info.project.name}`;
  const api = await empresaPorApi(request, { prefixo: "trocaloja", empresa: a, nome: "Admin Troca" }, info);
  await api.post("/lojas", { nome: b });
  const lojaA = ((await api.get("/lojas")) as { id: string; nome: string }[]).find((l) => l.nome !== b)!;
  const cliente = await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Só da Matriz" });
  const servico = await api.post("/servicos", { nome: "Serviço da troca", custo: "1", valor_venda: "100", lojas: [{ loja_id: lojaA.id }] });
  await api.post("/orcamentos", { cliente_id: cliente.id, data: hoje(), itens: [{ item_id: servico.id, quantidade: "1" }] }); // data-real: a lista de orçamentos abre no mês atual

  await entrar(page, api.email, { aguardarSaida: true });
  await page.goto("/orcamentos");
  const botao = page.getByTestId("loja-atual");
  // só a linha do nome: o botão também traz o nome da empresa, que aqui é o da matriz
  const atual = botao.locator(".n");
  const cortina = page.getByTestId("cortina-troca");
  const daMatriz = page.locator("main").getByText("Cliente Só da Matriz");
  await expect(atual).toContainText(a);
  await expect(daMatriz.filter({ visible: true }).first()).toBeVisible();

  // gaveta (toque) ou seletor do topo (computador)
  if (toque) await pedirNaGaveta(page, b);
  else await pedirNoTopo(page, b);
  await expect(cortina).toContainText("Agora você está na loja");
  await expect(cortina).toContainText(b);
  await expect(page.getByRole("status").filter({ hasText: `Agora você está na loja ${b}` })).toHaveCount(1);
  await expect(cortina).toHaveCount(0, { timeout: 6000 });
  await expect(page.getByText("Loja alterada para")).toHaveCount(0); // a cortina substitui o aviso
  await expect(atual).toContainText(b);
  await expect(daMatriz).toHaveCount(0);
  await expect(toque ? page.getByTestId("menu-gaveta") : botao).toBeFocused();
  await semRolagemLateral(page);

  // seletor do topo de volta para a matriz; um toque na cortina a fecha na hora
  await pedirNoTopo(page, a);
  await expect(cortina).toContainText(a);
  await cortina.click();
  expect(await cortina.count()).toBe(0);
  await expect(daMatriz.filter({ visible: true }).first()).toBeVisible();

  // com a lista atrasada, a cortina abre no tempo dela e a lista da loja anterior não se lê até a nova responder
  const lista = /\/v1\/orcamentos\?/;
  await page.route(lista, async (rota) => {
    await new Promise((ok) => setTimeout(ok, 8000));
    await rota.continue();
  });
  await pedirNoTopo(page, b);
  await expect(cortina).toBeVisible();
  await expect(cortina).toHaveCount(0, { timeout: 6000 });
  expect(await daMatriz.filter({ visible: true }).count()).toBe(0);
  await expect(page.locator("html")).toHaveAttribute("data-carregando", "loja");
  await expect(page.locator("html")).not.toHaveAttribute("data-carregando", /./, { timeout: 15_000 });
  await expect(daMatriz).toHaveCount(0);
  await page.unrouteAll({ behavior: "ignoreErrors" });

  // duas trocas seguidas: Esc fecha a primeira e só a última fica
  await pedirNoTopo(page, a);
  await expect(cortina).toContainText(a);
  await page.keyboard.press("Escape");
  expect(await cortina.count()).toBe(0);
  await expect(atual).toContainText(a); // a tela já é a da matriz: pedir a mesma loja da tela não troca
  await pedirNoTopo(page, b);
  await expect(cortina).toHaveCount(1);
  await expect(cortina).toContainText(b);
  await expect(cortina).toHaveCount(0, { timeout: 6000 });
  await expect(atual).toContainText(b);

  // Enter e Espaço não acionam o que está coberto: o menu de lojas não abre por baixo da cortina
  await pedirNoTopo(page, a);
  await expect(cortina).toBeVisible();
  await botao.focus();
  await page.keyboard.press("Enter");
  await page.keyboard.press(" ");
  await expect(page.locator(".pop.open button, .sheet-overlay button")).toHaveCount(0);
  await expect(cortina).toHaveCount(0, { timeout: 6000 });

  // a aba foi para o fundo: a cortina sai na hora e a tela já é a da loja nova
  await pedirNoTopo(page, b);
  await expect(cortina).toBeVisible();
  await page.evaluate(() => {
    Object.defineProperty(document, "hidden", { configurable: true, get: () => true });
    document.dispatchEvent(new Event("visibilitychange"));
  });
  expect(await cortina.count()).toBe(0);
  await page.evaluate(() => void delete (document as unknown as { hidden?: boolean }).hidden);
  await expect(atual).toContainText(b);

  // enquanto o servidor não responde: seletor ocupado, sem cortina, e o segundo pedido não sai
  let pedidos = 0;
  await page.route("**/v1/auth/refresh", async (rota) => {
    if (!rota.request().postData()?.includes("loja_id")) return rota.continue();
    pedidos++;
    await new Promise((ok) => setTimeout(ok, 2500));
    await rota.continue();
  });
  await pedirNoTopo(page, a);
  await expect(botao).toHaveAttribute("aria-busy", "true");
  await pedirNoTopo(page, a);
  expect(await cortina.count()).toBe(0);
  await expect(cortina).toContainText(a, { timeout: 8000 });
  expect(pedidos).toBe(1);
  await expect(cortina).toHaveCount(0, { timeout: 6000 });
  await page.unrouteAll({ behavior: "ignoreErrors" });

  // menos movimento: o painel só aparece e some
  await page.emulateMedia({ reducedMotion: "reduce" });
  await pedirNoTopo(page, b);
  await expect(cortina).toBeVisible();
  expect(await cortina.evaluate((e) => getComputedStyle(e).animationName)).toMatch(/cortina-(aparece|some)/);
  // é uma transparência curta de verdade, e não o corte de 1 ms da regra geral
  expect(await cortina.evaluate((e) => parseFloat(getComputedStyle(e).animationDuration))).toBeGreaterThan(0.05);
  await expect(cortina).toHaveCount(0, { timeout: 6000 });
  await page.emulateMedia({ reducedMotion: "no-preference" });

  // Modo vendedor: a mesma cortina
  await page.goto("/campo");
  await page.getByTestId("campo-mais").click();
  await page.getByRole("group", { name: "Loja" }).getByRole("button", { name: a }).click();
  await expect(cortina).toContainText("Agora você está na loja");
  await expect(cortina).toContainText(a);
  await expect(cortina).toHaveCount(0, { timeout: 6000 });

  // o servidor não respondeu (503, duas tentativas): aviso de erro, sem cortina, e a loja continua a mesma
  await page.goto("/orcamentos");
  await expect(atual).toContainText(a);
  await page.route("**/v1/auth/refresh", (rota) => (rota.request().postData()?.includes("loja_id") ? rota.fulfill(respostaProblema(503, "Service Unavailable")) : rota.continue()));
  await pedirNoTopo(page, b);
  await expect(avisoDeErro(page).first()).toBeVisible({ timeout: 15_000 });
  expect(await cortina.count()).toBe(0);
  await expect(atual).toContainText(a);
  await expect(page.locator("html")).not.toHaveAttribute("data-carregando", /./);
  await page.unrouteAll({ behavior: "ignoreErrors" });

  // Modo vendedor sem sinal: aviso de erro, sem cortina, nada escondido
  await page.goto("/campo");
  await expect(page.getByTestId("campo-mais")).toBeVisible();
  await page.context().setOffline(true);
  await page.getByTestId("campo-mais").click();
  await page.getByRole("group", { name: "Loja" }).getByRole("button", { name: b }).click();
  await expect(avisoDeErro(page).first()).toBeVisible({ timeout: 15_000 });
  expect(await cortina.count()).toBe(0);
  await expect(page.locator("html")).not.toHaveAttribute("data-carregando", /./);
  await page.context().setOffline(false);
});

/** Empresa com duas lojas; a pessoa entra na matriz (a primeira pela ordem do nome). */
async function duasLojas(page: Page, request: APIRequestContext, info: TestInfo, prefixo: string) {
  const a = "Matriz Dupla";
  const b = "Zona Dupla";
  const api = await empresaPorApi(request, { prefixo, empresa: a, nome: "Admin Troca" }, info);
  await api.post("/lojas", { nome: b });
  await entrar(page, api.email, { aguardarSaida: true });
  return { api, a, b };
}

// Achado 1 da revisão: trocar de loja não joga fora o que está digitado, nem com a rede lenta, nem fechando a cortina antes.
test("troca de loja lenta: o formulário não salvo continua como a pessoa deixou", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { a, b } = await duasLojas(page, request, info, "trocaform");
  await page.goto("/configuracoes/empresa");
  const campo = page.getByTestId("validade-links").getByLabel("Orçamento e venda (dias)");
  await expect(campo).toHaveValue("90");
  await campo.fill("45");
  await page.route("**/v1/configuracoes/links-publicos", async (rota) => {
    await new Promise((ok) => setTimeout(ok, 4500));
    await rota.continue();
  });
  const cortina = page.getByTestId("cortina-troca");
  const html = page.locator("html");
  for (const [destino, fechar] of [[b, "toque"], [a, "esc"], [b, "sozinha"]] as const) {
    await pedirNoTopo(page, destino);
    await expect(cortina).toBeVisible();
    if (fechar === "toque") await cortina.click();
    else if (fechar === "esc") await page.keyboard.press("Escape");
    else await expect(cortina).toHaveCount(0, { timeout: 6000 });
    // aberta antes de os dados chegarem: o conteúdo anterior não se lê, mas o campo continua montado
    await expect(html).toHaveAttribute("data-carregando", "loja");
    await expect(campo).toBeHidden();
    await expect(html).not.toHaveAttribute("data-carregando", /./, { timeout: 15_000 });
    await expect(campo).toBeVisible();
    await expect(campo).toHaveValue("45");
  }
});

test("troca de loja lenta: a campanha em edição mantém o nome digitado", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { api, b } = await duasLojas(page, request, info, "trocacamp");
  await api.post("/marketing/campanhas-roi", { nome: "Campanha da troca", canal: "Instagram", inicio: hoje(), fim: hoje(), ativo: true, custos: [{ data: hoje(), descricao: "Arte", valor: "10" }] }); // data-real: a campanha só precisa ser válida hoje
  await page.goto("/marketing/campanhas");
  await page.getByRole("button", { name: "Abrir campanha Campanha da troca" }).click();
  const nome = page.getByLabel("Nome", { exact: false }).first();
  await expect(nome).toHaveValue("Campanha da troca");
  await nome.fill("Nome digitado e não salvo");
  await page.route(/\/v1\/marketing\/campanhas-roi\/[0-9a-f-]{36}/, async (rota) => {
    await new Promise((ok) => setTimeout(ok, 4500));
    await rota.continue();
  });
  await pedirNoTopo(page, b);
  await expect(page.getByTestId("cortina-troca")).toHaveCount(0, { timeout: 8000 });
  await expect(page.locator("html")).not.toHaveAttribute("data-carregando", /./, { timeout: 15_000 });
  await expect(nome).toHaveValue("Nome digitado e não salvo");
});

// Achado 2: a cortina é enfeite. Sem o pedaço dela (404 depois de um deploy, rede pendurada) a troca termina com o aviso de sempre.
test("troca de loja sem o pedaço da cortina: a tela vai para a loja nova mesmo assim", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const pedaco = /\/(assets\/cortina[^/]*\.js|src\/shell\/cortina\.ts)/;
  let pedidos = 0;
  await page.route(pedaco, (rota) => {
    pedidos++;
    return rota.fulfill(respostaProblema(404, "Not Found"));
  });
  const { a, b } = await duasLojas(page, request, info, "trocapedaco");
  const atual = page.getByTestId("loja-atual").locator(".n");
  await expect(atual).toContainText(a);
  await pedirNoTopo(page, b);
  await expect(avisoDeSucesso(page, `Loja alterada para ${b}`)).toBeVisible();
  await expect(atual).toContainText(b);
  expect(pedidos).toBeGreaterThan(0);

  // pendurado: não responde nunca; depois de cerca de 1 s a troca segue sem a cortina
  await page.unrouteAll({ behavior: "ignoreErrors" });
  let presos = 0;
  await page.route(pedaco, () => void presos++);
  await page.reload();
  await expect(atual).toContainText(b);
  await pedirNoTopo(page, a);
  await expect(avisoDeSucesso(page, `Loja alterada para ${a}`)).toBeVisible({ timeout: 8000 });
  await expect(atual).toContainText(a);
  await expect(page.locator("html")).not.toHaveAttribute("data-carregando", /./, { timeout: 15_000 });
  expect(presos).toBeGreaterThan(0);
  expect(await page.getByTestId("cortina-troca").count()).toBe(0);
  await page.unrouteAll({ behavior: "ignoreErrors" });
});

test("troca de loja em outra aba: esta não anuncia nada e, recarregada, está na loja nova", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { a, b } = await duasLojas(page, request, info, "trocaaba");
  await page.goto("/orcamentos");
  // aba de verdade, com o mesmo cookie: uma cópia do estado em outro contexto derrubaria a sessão na rotação do token
  const outra = await page.context().newPage();
  await outra.goto("/orcamentos");
  await expect(outra.getByTestId("loja-atual").locator(".n")).toContainText(a);
  await page.bringToFront();
  await pedirNoTopo(page, b);
  await expect(page.getByTestId("cortina-troca")).toHaveCount(0, { timeout: 8000 });
  await expect(page.getByTestId("loja-atual").locator(".n")).toContainText(b);
  await outra.bringToFront();
  expect(await outra.getByTestId("cortina-troca").count()).toBe(0);
  await outra.reload();
  await expect(outra.getByTestId("loja-atual").locator(".n")).toContainText(b);
  expect(await outra.getByTestId("cortina-troca").count()).toBe(0);
  // e troca de volta a partir dela, com a cortina dela
  await pedirNoTopo(outra, a);
  await expect(outra.getByTestId("cortina-troca")).toContainText(a);
  await expect(outra.getByTestId("loja-atual").locator(".n")).toContainText(a);
});

test("troca de empresa com uma janela aberta: a cortina cobre, o Esc fecha só ela", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const beta = `Beta Janela ${info.project.name}`;
  const api = await empresaPorApi(request, { prefixo: "trocagrupo", empresa: "Alfa Janela", nome: "Admin Troca" }, info);
  await api.post("/grupo-economico/empresas", { empresa: beta });
  await entrar(page, api.email, { aguardarSaida: true });
  await page.route("**/v1/auth/trocar-empresa", async (rota) => {
    await new Promise((ok) => setTimeout(ok, 1500));
    await rota.continue();
  });
  await page.getByTestId("trocar-empresa").click();
  await page.getByTestId("empresa-do-grupo").filter({ hasText: beta }).click();
  await expect(page.getByTestId("trocar-empresa")).toHaveAttribute("aria-busy", "true");
  await page.keyboard.press("Control+k"); // a janela da busca abre enquanto o servidor responde
  const janela = page.getByRole("dialog", { name: "Paleta de comandos" }); // no toque ela é uma folha
  await expect(janela).toBeVisible();
  const cortina = page.getByTestId("cortina-troca");
  await expect(cortina).toContainText("Agora você está na empresa");
  // no meio da janela do navegador quem está por cima é a cortina
  await expect.poll(() => page.evaluate(() => !!document.elementFromPoint(innerWidth / 2, innerHeight / 2)?.closest(".cortina-pano"))).toBe(true);
  await page.keyboard.press("Escape");
  expect(await cortina.count()).toBe(0);
  await expect(janela).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(janela).toHaveCount(0);
  await expect(page.getByTestId("loja-atual")).toContainText(beta);
  await expect(page.locator("html")).not.toHaveAttribute("data-carregando", /./, { timeout: 15_000 });
});

test("troca de loja: a cortina cobre a janela inteira em 1920 e 1366", async ({ page, request }, info) => {
  test.skip(!!info.project.use.hasTouch, "as janelas de toque já vêm do perfil");
  const a = "Matriz Janelas";
  const b = "Zona com um nome bem comprido para conferir as duas linhas e as reticências do painel laranja na troca";
  const api = await empresaPorApi(request, { prefixo: "trocajanela", empresa: a, nome: "Admin Troca" }, info);
  await api.post("/lojas", { nome: b });
  await entrar(page, api.email, { aguardarSaida: true }); // entra na primeira loja pela ordem do nome: a matriz
  const cortina = page.getByTestId("cortina-troca");
  for (const [largura, destino] of [[1920, b], [1366, a]] as const) {
    await page.setViewportSize({ width: largura, height: 900 });
    await expect(page.getByTestId("loja-atual")).toBeVisible();
    await pedirNoTopo(page, destino);
    await expect(cortina).toBeVisible();
    await expect.poll(async () => Math.round((await cortina.boundingBox())?.x ?? -largura)).toBe(0);
    const painel = (await cortina.boundingBox())!;
    expect([painel.width, painel.height]).toEqual([largura, 900]);
    const nome = (await cortina.locator("b").boundingBox())!;
    expect(nome.x).toBeGreaterThanOrEqual(0);
    expect(nome.x + nome.width).toBeLessThanOrEqual(largura);
    expect(nome.height).toBeLessThan(150); // no computador, no máximo duas linhas
    await expect(cortina).toHaveCount(0, { timeout: 6000 });
    await expect(page.getByTestId("loja-atual").locator(".n")).toContainText(destino);
  }
});
