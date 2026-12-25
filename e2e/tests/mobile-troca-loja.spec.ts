import { expect, test, type Page } from "@playwright/test";
import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { avisoDeErro } from "./helpers/aviso";
import { entrar } from "./helpers/empresa";
import { respostaProblema } from "./helpers/falhar-rota";
import { semRolagemLateral } from "./helpers/layout";
import { gavetaDoMenu } from "./helpers/navegacao";
import { TEMPO } from "./helpers/tempos";

// TROCA-LOJA-62: ao trocar de loja, a «cortina laranja» diz onde a pessoa está. Só depois de o servidor aceitar, sem mostrar
// número da loja anterior quando abre, e sai sozinha, no toque ou no Esc. Roda no computador e nos 5 perfis de toque.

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

  // com a lista atrasada, a cortina abre no tempo dela e a lista da loja anterior não reaparece
  const lista = /\/v1\/orcamentos\?/;
  await page.route(lista, async (rota) => {
    await new Promise((ok) => setTimeout(ok, 8000));
    await rota.continue();
  });
  await pedirNoTopo(page, b);
  await expect(cortina).toBeVisible();
  await expect(cortina).toHaveCount(0, { timeout: 6000 });
  expect(await daMatriz.count()).toBe(0);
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
    expect(nome.height).toBeLessThan(150); // no máximo duas linhas
    await expect(cortina).toHaveCount(0, { timeout: 6000 });
    await expect(page.getByTestId("loja-atual").locator(".n")).toContainText(destino);
  }
});
