import { expect, test, type APIRequestContext, type Page, type TestInfo } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { semEsqueleto } from "./helpers/esperas";
import { aplicarTema, semRolagemLateral, TEMAS } from "./helpers/layout";
import { abrirContaNoToque, botaoDoMenu, ehCelular, gavetaDoMenu } from "./helpers/navegacao";
import { TEMPO } from "./helpers/tempos";
import { abrirSeletorDeLoja, faixaDeLojas } from "./helpers/troca-loja";

// SELETOR-63: a loja no centro do topo, a faixa que desce com as lojas, a marca desenhada de quem não tem logomarca e a mesma grade na
// gaveta. A troca em si (cortina, formulário não salvo) é do mobile-troca-loja.spec.ts, que usa este seletor. Roda no computador e nos 5 perfis de toque.

type Loja = { id: string; nome: string; cnpj?: string };

const botao = (page: Page) => page.getByTestId("loja-atual");
// no celular a grade é a folha «Trocar de loja», aberta pela conta do Menu (CEL-01)
const faixa = faixaDeLojas;
const estreita = (page: Page) => (page.viewportSize()?.width ?? 1280) < 768;
const opcoes = (page: Page) => faixa(page).getByRole("menuitemradio");

async function empresa(page: Page, request: APIRequestContext, info: TestInfo, prefixo: string, nome: string, outras: { nome: string; cnpj?: string }[]) {
  const api = await empresaPorApi(request, { prefixo, empresa: nome, nome: "Admin Seletor" }, info);
  for (const l of outras) await api.post("/lojas", l);
  const lojas = (await api.get("/lojas")) as Loja[];
  await entrar(page, api.email, { aguardarSaida: true }); // entra na primeira loja pela ordem do nome
  return { api, lojas };
}

/** Escolhe na faixa e espera a troca terminar. */
async function trocarPara(page: Page, nome: string) {
  await abrirSeletorDeLoja(page);
  await opcoes(page).filter({ hasText: nome }).first().click();
  await expect(faixa(page)).toHaveCount(0);
  await expect(botao(page).locator(".n")).toHaveText(nome);
  await expect(page.getByTestId("cortina-troca")).toHaveCount(0, { timeout: 8000 });
}

/** A loja nunca passa por cima da busca nem dos ícones, o nome corta antes da seta e a página não rola para o lado. */
async function semAtropelo(page: Page, onde: string) {
  await expect
    .poll(
      () =>
        page.evaluate(() => {
          const r = (s: string) => document.querySelector(s)?.getBoundingClientRect();
          const loja = r('[data-testid="loja-atual"]')!;
          const busca = r('[data-testid="busca-global"]')!;
          const nome = r('[data-testid="loja-atual"] .n')!;
          const seta = r('[data-testid="loja-atual"] .lj-seta');
          // ao estreitar a janela do computador a casca do celular ainda está carregando: sem o alto na tela, o poll tenta de novo
          if (!loja || !busca || !nome) return -9999;
          const folgaDoNome = seta ? seta.left - nome.right : loja.right - nome.right;
          // no celular a loja fica à esquerda e os ícones vêm depois dela; nos outros, a busca à esquerda e os ícones à direita
          if (document.documentElement.dataset.ui === "celular") return Math.min(busca.left - loja.right, folgaDoNome);
          return Math.min(loja.left - busca.right, r(".top-right")!.left - loja.right, folgaDoNome);
        }),
      { message: `loja sobre a busca, os ícones ou a seta (${onde})` },
    )
    .toBeGreaterThanOrEqual(-0.5);
  await semRolagemLateral(page, { mensagem: onde });
}

/** A faixa inteira dentro da janela: de ponta a ponta, encostada no topo, e nada dela além da borda de baixo. */
async function faixaNoLugar(page: Page) {
  await expect
    .poll(() =>
      page.evaluate(() => {
        const f = document.querySelector(".pop.faixa.open")!.getBoundingClientRect();
        const topo = document.querySelector("header.top")!.getBoundingClientRect();
        const largura = document.documentElement.clientWidth;
        const dentro = [...document.querySelectorAll(".pop.faixa.open .lj-tile")].every((t) => t.getBoundingClientRect().left >= -0.5 && t.getBoundingClientRect().right <= largura + 0.5);
        return { emcima: Math.abs(f.top - topo.bottom) <= 1, ponta: Math.abs(f.left) <= 1 && Math.abs(f.right - largura) <= 1, janela: f.bottom <= window.innerHeight + 1, dentro };
      }),
    )
    .toEqual({ emcima: true, ponta: true, janela: true, dentro: true });
}

test("seletor de loja: faixa, marca desenhada, setas, Esc, toque fora, troca e gaveta", async ({ page, request }, info) => {
  test.skip(estreita(page), "no celular a loja fica na conta do Menu (CEL-01): o teste seguinte cobre");
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const pedidas: string[] = [];
  page.on("request", (r) => {
    const m = /\/v1\/lojas\/([^/]+)\/logo/.exec(r.url());
    if (m) pedidas.push(m[1]);
  });
  const { api, lojas } = await empresa(page, request, info, "seletor", "Alfa Seletor", [{ nome: "Beta Seletor" }]);
  const beta = lojas.find((l) => l.nome === "Beta Seletor")!;

  await expect(botao(page).locator(".n")).toHaveText("Alfa Seletor");
  await expect(botao(page)).toHaveAttribute("aria-expanded", "false");
  await expect(botao(page)).toHaveAccessibleName("Trocar de loja (atual: Alfa Seletor)");
  await expect(botao(page).locator(".mlj")).toHaveText("A"); // sem logomarca: a inicial desenhada
  await semAtropelo(page, "fechado");
  const janela = page.viewportSize()!;
  if (janela.width > 760) {
    const caixa = (await botao(page).boundingBox())!;
    expect(Math.abs(caixa.x + caixa.width / 2 - janela.width / 2), "a loja no centro da barra").toBeLessThanOrEqual(2);
  }
  expect(pedidas, "as logomarcas das outras lojas só quando a faixa abre").not.toContain(beta.id);

  // pelo ponteiro: a atual marcada, cada uma com a sua letra e a sua cor, sem CNPJ embaixo
  await botao(page).click();
  await expect(botao(page)).toHaveAttribute("aria-expanded", "true");
  await expect(opcoes(page)).toHaveCount(2);
  await expect(faixa(page).getByRole("menuitemradio", { checked: true })).toContainText("Alfa Seletor");
  await expect(faixa(page)).not.toHaveClass(/teclado/);
  await expect(opcoes(page).locator(".mlj")).toHaveText(["A", "B"]);
  const cores = await opcoes(page).locator(".mlj").evaluateAll((ms) => ms.map((m) => getComputedStyle(m).backgroundColor));
  expect(new Set(cores).size, "duas lojas não dividem a cor").toBe(2);
  expect(cores[0], "a cor da loja é a mesma no topo e na faixa").toBe(await botao(page).locator(".mlj").evaluate((m) => getComputedStyle(m).backgroundColor));
  const corDe = async (nome: string) => Number((await opcoes(page).filter({ hasText: nome }).locator(".mlj").getAttribute("class"))!.match(/\bc([0-7])\b/)![1]);
  expect(await corDe("Beta Seletor"), "a loja criada depois leva a cor seguinte").toBe(((await corDe("Alfa Seletor")) + 1) % 8);
  await expect(faixa(page).locator("small")).toHaveCount(0);
  await expect(faixa(page).getByRole("searchbox")).toHaveCount(0); // duas lojas não pedem filtro
  await faixaNoLugar(page);
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page, { mensagem: `faixa ${tema}` });
  }
  expect((await api.get(`/lojas/${beta.id}/logo`)).imagem, "a marca desenhada nunca é gravada como logomarca").toBe("");

  // Esc fecha e devolve o foco; toque fora também fecha
  await page.keyboard.press("Escape");
  await expect(faixa(page)).toHaveCount(0);
  await expect(botao(page)).toBeFocused();
  await botao(page).click();
  await expect(faixa(page)).toHaveCount(1);
  await page.mouse.click(janela.width / 2, janela.height - 8);
  await expect(faixa(page)).toHaveCount(0);

  // pelo teclado: o foco entra na loja atual, as setas andam com volta e não há animação de entrada
  await botao(page).focus();
  await page.keyboard.press("Enter");
  await expect(faixa(page)).toHaveClass(/teclado/);
  await expect(opcoes(page).filter({ hasText: "Alfa Seletor" })).toBeFocused();
  await page.keyboard.press("ArrowRight");
  await expect(opcoes(page).filter({ hasText: "Beta Seletor" })).toBeFocused();
  await expect(opcoes(page).filter({ hasText: "Beta Seletor" }), "o Tab para onde a seta parou").toHaveAttribute("tabindex", "0");
  await expect(opcoes(page).filter({ hasText: "Alfa Seletor" })).toHaveAttribute("tabindex", "-1");
  await page.keyboard.press("ArrowDown");
  await expect(opcoes(page).filter({ hasText: "Alfa Seletor" })).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(botao(page)).toBeFocused();
  await expect(page.locator(".pop.faixa"), "aberta pelo teclado, também fecha sem animar").toHaveCSS("transition-property", "none");

  // aberta pelo ponteiro, o Tab para fora dela e o Ctrl K a fecham; depois da busca o foco está no botão
  const paleta = page.getByRole("dialog", { name: "Paleta de comandos" });
  await botao(page).click();
  await expect(faixa(page)).toHaveCount(1);
  await page.keyboard.press("Tab");
  await expect(faixa(page)).toHaveCount(0);
  await botao(page).click();
  await expect(faixa(page)).toHaveCount(1);
  await page.keyboard.press("Control+k");
  await expect(paleta).toBeVisible();
  await expect(faixa(page)).toHaveCount(0);
  // a paleta foca o campo um instante depois de abrir: um Esc antes disso deixaria esse foco atrasado passar por cima do devolvido
  await expect(paleta.getByRole("textbox", { name: "Busca global" })).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(paleta).toHaveCount(0);
  await expect(botao(page)).toBeFocused();

  // o Ctrl J do Assistente também a fecha; apertado de novo, fecha o painel
  if (!toque) {
    await botao(page).click();
    await expect(faixa(page)).toHaveCount(1);
    await page.keyboard.press("Control+j");
    await expect(faixa(page)).toHaveCount(0);
    await page.keyboard.press("Control+j");

    // SELETOR-63B: a faixa aberta com o painel do Assistente já aberto fica por cima dele, até a borda direita
    await page.keyboard.press("Control+j");
    const painel = page.getByRole("complementary", { name: "Assistente" });
    await expect(painel).toBeVisible();
    await botao(page).click();
    await expect(faixa(page)).toHaveCount(1);
    await expect(painel).toBeVisible();
    await expect
      .poll(() =>
        page.evaluate(() => {
          const f = document.querySelector(".pop.faixa.open")!.getBoundingClientRect();
          const p = document.querySelector(".drawer.open")!.getBoundingClientRect();
          const x = p.left + p.width / 2;
          const y = (Math.max(f.top, p.top) + Math.min(f.bottom, p.bottom)) / 2;
          return !!document.elementFromPoint(x, y)?.closest(".pop.faixa");
        }),
      )
      .toBe(true);
    await page.keyboard.press("Escape");
    await expect(faixa(page)).toHaveCount(0);
    await page.keyboard.press("Control+j");
    await expect(painel).toHaveCount(0);
  }

  // a marca desenhada é só da tela: no papel não sai
  await expect(botao(page).locator(".mlj")).toBeVisible();
  await page.emulateMedia({ media: "print" });
  await expect(botao(page).locator(".mlj")).toBeHidden();
  await page.emulateMedia({ media: null });

  // no toque o topo fica por cima do fundo da faixa: usar outro botão dele, ou navegar pela gaveta, também a fecha
  if (toque) {
    await botao(page).click();
    await expect(faixa(page)).toHaveCount(1);
    await page.getByTestId("busca-global").click();
    await expect(paleta).toBeVisible();
    await expect(faixa(page)).toHaveCount(0);
    await page.keyboard.press("Escape");
    await expect(paleta).toHaveCount(0);
    await botao(page).click();
    await expect(faixa(page)).toHaveCount(1);
    await page.getByTestId("menu-gaveta").click();
    await expect(faixa(page)).toHaveCount(0);
    await gavetaDoMenu(page).locator("a.gv-it").first().click();
    await expect(gavetaDoMenu(page)).toHaveCount(0);
    await expect(faixa(page)).toHaveCount(0);
  }

  // a tela da Marca aberta numa loja (`?loja=`) passa a valer a do topo quando a pessoa troca
  await page.goto(`/configuracoes/marca?loja=${beta.id}`);
  await expect(page.getByText("Personalize a loja Beta Seletor.")).toBeVisible();
  await trocarPara(page, "Beta Seletor");
  await expect(page).toHaveURL(/\/configuracoes\/marca$/);
  await semAtropelo(page, "depois de trocar");

  // o nome da empresa saiu do topo e continua no menu da conta (computador) ou na gaveta (toque), com a mesma grade de lojas
  if (toque) {
    await page.getByTestId("menu-gaveta").click();
    const gaveta = gavetaDoMenu(page);
    await expect(gaveta.locator(".gv-user")).toContainText("Alfa Seletor");
    await gaveta.locator('[aria-controls="gv-lojas"]').click();
    const itens = gaveta.locator("#gv-lojas").getByRole("button");
    await expect(itens).toHaveCount(2);
    await expect(gaveta.locator('#gv-lojas [aria-current="true"]')).toContainText("Beta Seletor");
    await expect(itens.locator(".mlj")).toHaveText(["A", "B"]);
    await semRolagemLateral(page, { mensagem: "gaveta com as lojas" });
    await itens.filter({ hasText: "Alfa Seletor" }).click();
    await expect(botao(page).locator(".n")).toHaveText("Alfa Seletor");
  } else {
    await page.getByTestId("menu-conta").click();
    await expect(page.getByTestId("conta-empresa")).toHaveText("Alfa Seletor");
  }
});

test("seletor de loja no celular: conta do Menu, marca desenhada, «voltar», troca e a tela da Marca", async ({ page, request }, info) => {
  test.skip(!estreita(page), "no computador e no tablet é a faixa do topo, no teste anterior");
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const pedidas: string[] = [];
  page.on("request", (r) => {
    const m = /\/v1\/lojas\/([^/]+)\/logo/.exec(r.url());
    if (m) pedidas.push(m[1]);
  });
  const { api, lojas } = await empresa(page, request, info, "seletorcel", "Alfa Seletor", [{ nome: "Beta Seletor" }]);
  const beta = lojas.find((l) => l.nome === "Beta Seletor")!;

  await expect(botao(page).locator(".n")).toHaveText("Alfa Seletor");
  await expect(botao(page).locator(".mlj")).toHaveText("A");
  await semAtropelo(page, "fechado");
  expect(pedidas, "as logomarcas das outras lojas só quando a grade abre").not.toContain(beta.id);
  const corNoTopo = await botao(page).locator(".mlj").evaluate((m) => getComputedStyle(m).backgroundColor);

  await abrirSeletorDeLoja(page);
  await expect(opcoes(page)).toHaveCount(2);
  await expect(faixa(page).getByRole("menuitemradio", { checked: true })).toContainText("Alfa Seletor");
  await expect(opcoes(page).locator(".mlj")).toHaveText(["A", "B"]);
  const cores = await opcoes(page).locator(".mlj").evaluateAll((ms) => ms.map((m) => getComputedStyle(m).backgroundColor));
  expect(new Set(cores).size, "duas lojas não dividem a cor").toBe(2);
  expect(cores[0], "a cor da loja é a mesma no topo e na grade").toBe(corNoTopo);
  const corDe = async (nome: string) => Number((await opcoes(page).filter({ hasText: nome }).locator(".mlj").getAttribute("class"))!.match(/\bc([0-7])\b/)![1]);
  expect(await corDe("Beta Seletor"), "a loja criada depois leva a cor seguinte").toBe(((await corDe("Alfa Seletor")) + 1) % 8);
  await expect(faixa(page).locator("small")).toHaveCount(0);
  await expect(faixa(page).getByRole("searchbox")).toHaveCount(0);
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page, { mensagem: `folha de lojas ${tema}` });
  }
  expect((await api.get(`/lojas/${beta.id}/logo`)).imagem, "a marca desenhada nunca é gravada como logomarca").toBe("");

  // o «voltar» do aparelho fecha a folha e deixa a conta; o Esc fecha a conta e o Menu
  await page.goBack();
  await expect(faixa(page)).toHaveCount(0);
  await expect(page.getByTestId("conta-celular")).toBeVisible();
  await expect(page.getByTestId("conta-celular")).toContainText("Alfa Seletor"); // o nome da empresa continua na conta
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("conta-celular")).toHaveCount(0);
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("menu-celular")).toHaveCount(0);

  // a marca desenhada é só da tela: no papel não sai
  await expect(botao(page).locator(".mlj")).toBeVisible();
  await page.emulateMedia({ media: "print" });
  await expect(botao(page).locator(".mlj")).toBeHidden();
  await page.emulateMedia({ media: null });

  await page.goto(`/configuracoes/marca?loja=${beta.id}`);
  await expect(page.getByText("Personalize a loja Beta Seletor.")).toBeVisible();
  await trocarPara(page, "Beta Seletor");
  await expect(page).toHaveURL(/\/configuracoes\/marca$/);
  await semAtropelo(page, "depois de trocar");
});

test("seletor de loja: nomes compridos cortam, logomarca deitada cabe inteira e nomes iguais mostram o CNPJ", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const comprido = `${"Comércio de Materiais de Construção e Ferragens ".repeat(3).slice(0, 119)}s`;
  const semEspaco = "Supermercado".repeat(6).slice(0, 61);
  expect(comprido).toHaveLength(120);
  expect(semEspaco).toHaveLength(61);
  const { api, lojas } = await empresa(page, request, info, "seletornomes", "Alfa Nomes", [
    { nome: comprido },
    { nome: semEspaco },
    { nome: "Shopping Norte", cnpj: "11222333000181" },
    { nome: "Shopping Norte", cnpj: "11444777000161" },
  ]);

  // logomarca de exemplo desenhada aqui, três vezes mais larga que alta
  const png = await page.evaluate(() => {
    const c = document.createElement("canvas");
    c.width = 240;
    c.height = 80;
    const x = c.getContext("2d")!;
    x.fillStyle = "#146c50";
    x.fillRect(0, 0, 240, 80);
    return c.toDataURL().split(",")[1];
  });
  const alfa = lojas.find((l) => l.nome === "Alfa Nomes")!;
  const enviada = await request.put(`/v1/lojas/${alfa.id}/logo`, { headers: api.cabecalho, multipart: { arquivo: { name: "exemplo.png", mimeType: "image/png", buffer: Buffer.from(png, "base64") } } });
  expect(enviada.ok(), await enviada.text()).toBeTruthy();
  await page.reload();

  const marca = botao(page).getByRole("img", { name: "Logomarca da empresa", exact: true });
  await expect(marca).toBeVisible();
  await expect(marca).toHaveCSS("object-fit", "contain");
  const quadro = (await botao(page).locator(".mlj").boundingBox())!;
  expect(Math.abs(quadro.width - quadro.height), "o quadradinho não deforma com a imagem deitada").toBeLessThanOrEqual(0.5);

  await abrirSeletorDeLoja(page);
  await expect(opcoes(page)).toHaveCount(5);
  await expect(opcoes(page).filter({ hasText: "Alfa Nomes" }).locator("img")).toBeVisible();
  await expect(faixa(page).locator("small")).toHaveText(["11.222.333/0001-81", "11.444.777/0001-61"]);
  const noCelular = await ehCelular(page);
  if (!noCelular) await faixaNoLugar(page);
  await semRolagemLateral(page, { mensagem: "faixa com nomes compridos" });
  await page.keyboard.press("Escape");
  if (noCelular) {
    // fecha a folha, a conta e o Menu
    await expect(page.getByTestId("conta-celular")).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(page.getByTestId("conta-celular")).toHaveCount(0);
    await page.keyboard.press("Escape");
  }

  for (const nome of [comprido, semEspaco]) {
    await trocarPara(page, nome);
    await expect(botao(page)).toHaveAttribute("title", nome); // o nome inteiro continua ao alcance
    await semAtropelo(page, `${nome.length} letras`);
    if (!info.project.use.hasTouch) {
      const antes = page.viewportSize()!;
      for (const [width, height] of [[1920, 1080], [1366, 768], [900, 700], [700, 700]] as const) {
        await page.setViewportSize({ width, height });
        await semAtropelo(page, `${nome.length} letras em ${width}`);
      }
      await page.setViewportSize(antes);
    }
  }

  await trocarPara(page, "Shopping Norte");
  await expect(botao(page).locator("small")).toHaveText(/^11\.(222\.333\/0001-81|444\.777\/0001-61)$/);
  await semAtropelo(page, "nome repetido");
});

test("seletor de loja: com uma loja não há seta nem faixa; com sete, a faixa rola e tem filtro", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const { api } = await empresa(page, request, info, "seletorsete", "Alfa Unica", []);

  await expect(botao(page).locator(".n")).toHaveText("Alfa Unica");
  await expect(botao(page).locator(".mlj")).toHaveText("A");
  await expect(page.locator('button[data-testid="loja-atual"]')).toHaveCount(0);
  await expect(botao(page).locator(".lj-seta")).toHaveCount(0);
  await botao(page).click();
  await expect(page.locator(".pop.open")).toHaveCount(0);
  await semAtropelo(page, "uma loja");
  const noCelular = await ehCelular(page);
  if (noCelular) {
    // com uma loja, a conta não tem a linha «Loja»: o nome está no alto da tela
    await abrirContaNoToque(page);
    await expect(page.getByTestId("conta-celular")).toBeVisible();
    await expect(page.getByTestId("conta-loja")).toHaveCount(0);
  } else if (toque) {
    await page.getByTestId("menu-gaveta").click();
    await expect(gavetaDoMenu(page).locator(".gv-loja")).toContainText("Alfa Unica");
    await expect(gavetaDoMenu(page).locator('[aria-controls="gv-lojas"]')).toHaveCount(0);
  }

  for (let i = 2; i <= 7; i++) await api.post("/lojas", { nome: `Loja ${i}` });
  await page.reload();
  if (noCelular) await abrirSeletorDeLoja(page);
  else {
    await botao(page).focus();
    await page.keyboard.press("Enter");
  }
  const filtro = faixa(page).getByRole("searchbox", { name: "Filtrar lojas" });
  // na folha do celular o foco não vai para o filtro: o teclado não sobe sozinho
  if (noCelular) await filtro.focus();
  await expect(filtro).toBeFocused();
  await expect(opcoes(page)).toHaveCount(7);
  if (!noCelular) await faixaNoLugar(page);
  await page.keyboard.press("ArrowDown");
  await expect(opcoes(page).filter({ hasText: "Alfa Unica" })).toBeFocused();
  await page.keyboard.press("End");
  await expect(opcoes(page).last()).toBeFocused();
  await expect(opcoes(page).last()).toBeInViewport();

  await filtro.fill("loja 5");
  await expect(opcoes(page)).toHaveCount(1);
  await filtro.fill("nada com esse nome");
  await expect(opcoes(page)).toHaveCount(0);
  await expect(faixa(page).getByRole("status")).toHaveText("Nenhuma loja com esse nome ou CNPJ.");
  await filtro.fill("5");
  await opcoes(page).first().click();
  await expect(botao(page).locator(".n")).toHaveText("Loja 5");

  // janela baixa (celular deitado): a faixa não passa da janela, rola por dentro
  const janela = page.viewportSize()!;
  await page.setViewportSize({ width: janela.width, height: 420 });
  await expect(page.getByTestId("cortina-troca")).toHaveCount(0, { timeout: 8000 });
  await abrirSeletorDeLoja(page);
  if (!noCelular) await faixaNoLugar(page);
  await opcoes(page).last().scrollIntoViewIfNeeded();
  await expect(opcoes(page).last()).toBeInViewport();

  // com a tela ampliada a faixa fica na largura do topo, mesmo quando a página atrás estoura para o lado (no celular isso a esticava)
  await page.setViewportSize(janela);
  await api.chamar("PUT", "/eu/preferencias/tamanho_tela", { percentual: 125 });
  await page.reload();
  const zoom = () => page.evaluate(() => Number(document.documentElement.style.zoom || 1));
  // o celular não usa o «Tamanho da tela» (CEL-01): a escolha guardada na conta não amplia nada nele
  if (noCelular) await expect.poll(zoom, { message: "celular sem ampliação" }).toBe(1);
  else await expect.poll(zoom, { message: "tela ampliada" }).toBeGreaterThan(1);
  await semEsqueleto(page);
  await semRolagemLateral(page, { mensagem: "painel com a tela ampliada", repetir: true }); // «Comparar com» passava da tela no celular
  await abrirSeletorDeLoja(page);
  await expect(opcoes(page)).toHaveCount(7);
  if (noCelular) return semRolagemLateral(page, { mensagem: "folha de lojas depois da escolha de 125%" });
  await expect
    .poll(() =>
      page.evaluate(() => {
        const topo = document.querySelector("header.top")!.getBoundingClientRect();
        const caixas = [...document.querySelectorAll(".pop.faixa.open, .pop.faixa.open .lj-filtro, .pop.faixa.open .lj-tile")].map((e) => e.getBoundingClientRect());
        return Math.max(...caixas.flatMap((c) => [topo.left - c.left, c.right - topo.right]));
      }),
    )
    .toBeLessThanOrEqual(1);
});
