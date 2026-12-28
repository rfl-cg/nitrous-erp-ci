import { expect, test, type Locator, type Page } from "@playwright/test";
import { usarServidorDeDesenvolvimento } from "./helpers/ambiente";
import { esperarFechamentoDasFolhas, fecharFolha } from "./helpers/esperas";
import { aplicarTema, conferirAlturaDeToque, medirLayout, semRolagemLateral, TEMAS } from "./helpers/layout";
import { gtin, simularCamera } from "./helpers/leitor";
import { perfil } from "./helpers/perfil";
import { arrastar, centro, dedo, dedos } from "./helpers/toque";

// CEL-02: os moldes das telas do celular, na página de conferência (apps/web/moldes-celular.html), que só o Vite de
// desenvolvimento serve. Sem API e sem cadastro: dados fictícios e datas fixas. Roda nos perfis de toque.

usarServidorDeDesenvolvimento(test);
test.beforeEach(({}, info) => {
  test.skip(!perfil(info).toque, "moldes do celular: só nos perfis de toque");
});

const abrir = async (page: Page, cena: string, titulo: string | RegExp) => {
  await page.goto(`/moldes-celular.html#/${cena}`);
  await expect(page.getByRole("heading", { level: 1, name: titulo })).toBeVisible({ timeout: 30_000 });
};
const rolagem = (page: Page) => page.evaluate(() => Math.round(window.scrollY));
const quadros = (page: Page, n: number) => page.evaluate((q) => new Promise<void>((ok) => {
  const passo = (r: number) => (r ? requestAnimationFrame(() => passo(r - 1)) : ok());
  passo(q);
}), n);
const topoDe = async (l: Locator) => (await l.boundingBox())!.y;

/** Alvos de 44 px e nada fora da tela nem cortado, na cena inteira (moldura e folha). */
const ALVOS = ".cel button:not(.sheet-grab), .cel a.cel-linha-alvo, .cel a.cel-lugar, .cel input";
async function conferirCena(page: Page, nome: string) {
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    expect(await medirLayout(page, { navegacao: ALVOS, formularios: true }), `${nome} (${tema})`).toEqual([]);
    await semRolagemLateral(page, { mensagem: `rolagem lateral em ${nome} (${tema})` });
  }
  await aplicarTema(page, "light");
}

const CENAS = [
  ["barras", "Barras por função"],
  ["lista", "Contas a receber"],
  ["ficha", /São Sebastião/],
  ["formulario", "Editar produto"],
  ["passos", "Novo cliente"],
  ["folhas", "Folhas"],
  ["estados", "Estados da lista"],
  ["carteira", "Minha carteira"],
  ["pedido", "Novo pedido"],
] as const;

test("cada molde cabe na largura, com alvos de 44 px, nos dois temas", async ({ page }) => {
  for (const [cena, titulo] of CENAS) {
    await abrir(page, cena, titulo);
    await conferirCena(page, cena);
  }
});

test("texto em 200%: nada rola para o lado nem sai da tela", async ({ page }) => {
  for (const [cena, titulo] of CENAS) {
    await abrir(page, cena, titulo);
    await page.evaluate(() => {
      const medidas = [...document.querySelectorAll<HTMLElement>("body *")].map((el) => [el, parseFloat(getComputedStyle(el).fontSize)] as const);
      for (const [el, px] of medidas) el.style.fontSize = `${px * 2}px`;
    });
    await semRolagemLateral(page, { mensagem: `rolagem lateral em ${cena} com texto em 200%` });
    // o valor grande continua inteiro dentro da tela
    const fora = await page.evaluate(() =>
      [...document.querySelectorAll<HTMLElement>(".cel-linha-valor, .cel-dados dd, .cel-total strong")]
        .filter((el) => el.getClientRects().length && el.getBoundingClientRect().right > document.documentElement.clientWidth + 1)
        .map((el) => el.textContent),
    );
    expect(fora, cena).toEqual([]);
    // nada cortado por dentro: atalho, botão e o título de um grupo por data numa linha só
    const cortados = await page.evaluate(() => [
      ...[...document.querySelectorAll<HTMLElement>(".cel-atalhos .btn, .cel-rodape .btn")]
        .filter((el) => el.scrollWidth > el.clientWidth + 1)
        .map((el) => el.textContent),
      ...[...document.querySelectorAll<HTMLElement>(".cel-secao h2")]
        .filter((el) => /^\d{2}\/\d{2}\/\d{4}$/.test(el.textContent ?? "") && el.getClientRects().length)
        .filter((el) => el.getBoundingClientRect().height > parseFloat(getComputedStyle(el).fontSize) * 2)
        .map((el) => el.textContent),
      // a seta da linha não cobre o valor
      ...[...document.querySelectorAll<HTMLElement>(".cel-seta")]
        .filter((el) => {
          const valor = el.parentElement!.querySelector(".cel-linha-valor")?.getBoundingClientRect();
          const seta = el.getBoundingClientRect();
          return Boolean(valor && valor.right > seta.left + 1 && valor.top < seta.bottom && valor.bottom > seta.top);
        })
        .map((el) => el.parentElement!.textContent),
    ]);
    expect(cortados, cena).toEqual([]);
  }
});

test("barra de baixo: encostada na borda, com os lugares de cada função", async ({ page }) => {
  await abrir(page, "barras", "Barras por função");
  const barra = page.getByRole("navigation", { name: "Principal" });
  await expect(barra.getByRole("button")).toHaveText(["Início", "Vendas", "Novo", "Financeiro", "Menu"]);
  const caixa = (await barra.boundingBox())!;
  const janela = page.viewportSize()!;
  expect(Math.round(caixa.y + caixa.height)).toBe(janela.height);
  expect(Math.round(caixa.x)).toBe(0);
  expect(Math.round(caixa.width)).toBe(janela.width);
  await expect(barra.getByRole("button", { name: "Início" })).toHaveAttribute("aria-current", "page");
  for (const b of await barra.getByRole("button").all()) conferirAlturaDeToque((await b.boundingBox())!.height);
  await page.getByRole("button", { name: "Vendedor" }).click();
  await expect(barra.getByRole("button")).toHaveText(["Hoje", "Clientes", /^Vender/, "Pedidos", "Menu"]);
  await page.getByRole("button", { name: "Entregador" }).click();
  await expect(barra.getByRole("button")).toHaveText(["Hoje", "Entregas", "Ler código", "Clientes", "Menu"]);
});

test("lista: grupos por data com total, carrega perto do fim e o voltar devolve a rolagem", async ({ page }) => {
  await abrir(page, "lista", "Contas a receber");
  const linhas = page.getByTestId("conta");
  await expect(linhas).toHaveCount(30);
  await expect(page.getByTestId("total-da-lista")).toContainText("Total de 90 contas");
  const primeiro = page.getByRole("region", { name: "12/03/2025" });
  await expect(primeiro).toContainText(/1\.236\.009,99/);
  // o grupo que a próxima página ainda completa não mostra total parcial
  await expect(page.getByRole("region", { name: "11/03/2025" }).locator(".cel-secao-resumo")).toHaveCount(0);
  await expect
    .poll(async () => {
      await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
      return linhas.count();
    })
    .toBe(90);

  const alvo = linhas.nth(40);
  await alvo.scrollIntoViewIfNeeded();
  const antes = await rolagem(page);
  expect(antes).toBeGreaterThan(500);
  await alvo.getByRole("button").scrollIntoViewIfNeeded(); // o que o clique faria: medir depois
  const altura = await topoDe(alvo);
  await alvo.getByRole("button").click();
  await expect(page.getByRole("heading", { level: 1, name: /São Sebastião/ })).toBeVisible();
  await expect.poll(() => rolagem(page)).toBe(0);
  await page.getByRole("button", { name: "Voltar" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Contas a receber" })).toBeVisible();
  // a mesma linha no mesmo lugar. O número de pixels não serve de prova: as linhas de cima, fora da tela, são estimadas
  // depois de voltar, e os mesmos pixels mostrariam outra conta
  await expect.poll(async () => Math.abs((await topoDe(alvo)) - altura)).toBeLessThanOrEqual(2);
});

test("lista: várias lojas marcadas na folha de filtro, e a lista acompanha", async ({ page }) => {
  await abrir(page, "lista", "Contas a receber");
  await page.getByRole("button", { name: "Filtros", exact: true }).click();
  const folha = page.getByRole("dialog", { name: "Filtrar contas" });
  const lojas = folha.getByRole("group", { name: "Lojas" });
  const centro = lojas.getByRole("button", { name: "Loja Centro" });
  const bairro = lojas.getByRole("button", { name: "Loja Bairro Novo" });
  await centro.click();
  await expect(folha.getByRole("button", { name: "Exibir 45 contas" })).toBeVisible();
  await bairro.click();
  // as duas marcadas ao mesmo tempo
  await expect(centro).toHaveAttribute("aria-pressed", "true");
  await expect(bairro).toHaveAttribute("aria-pressed", "true");
  await expect(folha.getByRole("button", { name: "Exibir 90 contas" })).toBeVisible();
  conferirAlturaDeToque((await centro.boundingBox())!.height);
  await centro.click();
  await expect(centro).toHaveAttribute("aria-pressed", "false");
  await expect(bairro).toHaveAttribute("aria-pressed", "true");
  await fecharFolha(page, () => folha.getByRole("button", { name: "Exibir 45 contas" }).click());
  await expect(page.getByRole("button", { name: "Filtros (1)" })).toBeVisible();
  await expect(page.getByTestId("total-da-lista")).toContainText("Total de 45 contas");
});

test("busca: o botão de ditar fica dentro da barra", async ({ page }) => {
  await abrir(page, "carteira", "Minha carteira");
  const ditar = page.getByRole("search").getByRole("button", { name: "Ditar a busca" });
  const caixa = (await ditar.boundingBox())!;
  conferirAlturaDeToque(caixa.height);
  await ditar.click();
  await expect(page.getByRole("searchbox", { name: "Buscar cliente" })).toHaveValue("Álvaro");
});

test("lista: busca sem resultado ensina o que fazer e os filtros abrem numa folha", async ({ page }) => {
  await abrir(page, "lista", "Contas a receber");
  await page.getByRole("searchbox", { name: "Buscar conta" }).fill("zzz");
  await expect(page.getByText("Nenhuma conta encontrada")).toBeVisible();
  await page.getByRole("button", { name: "Limpar busca e filtros" }).click();
  await expect(page.getByTestId("conta")).toHaveCount(30);
  await page.getByRole("button", { name: "Filtros", exact: true }).click();
  const folha = page.getByRole("dialog", { name: "Filtrar contas" });
  await folha.getByRole("combobox").selectOption("abertas");
  await fecharFolha(page, () => folha.getByRole("button", { name: /^Exibir \d+ contas$/ }).click());
  await expect(folha).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Filtros (1)" })).toBeVisible();
  await expect(page.getByTestId("total-da-lista")).toContainText("Total de 60 contas");
});

test("seleção: segurar entra, o total soma e o voltar do aparelho sai dela sem sair da lista", async ({ page }) => {
  await abrir(page, "lista", "Contas a receber");
  const linhas = page.getByTestId("conta");
  const ponto = await centro(linhas.first().getByRole("button"));
  await arrastar(page, ponto, ponto, { passos: 1, seguraMs: 600 });
  await expect(page.getByRole("heading", { level: 1, name: "1 conta selecionada" })).toBeVisible();
  const rodape = page.getByTestId("rodape-tarefa");
  await expect(rodape).toContainText(/1\.234\.567,89/);
  await expect(linhas.first().getByRole("checkbox")).toHaveAttribute("aria-checked", "true");
  await linhas.nth(1).getByRole("checkbox").click();
  await expect(rodape).toContainText("2 contas");
  await page.getByRole("button", { name: "Selecionar todas" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "30 contas selecionadas" })).toBeVisible();
  await page.getByRole("button", { name: "Selecionar todas" }).click();
  await expect(rodape.getByRole("button", { name: "Selecione uma conta" })).toBeVisible();
  await page.goBack();
  await expect(page.getByRole("heading", { level: 1, name: "Contas a receber" })).toBeVisible();
  await expect(page.getByRole("navigation", { name: "Principal" })).toBeVisible();
  await esperarFechamentoDasFolhas(page);
});

test("folha: segue o dedo, volta no arrasto curto, fecha no longo ou no rápido, no Esc e no voltar", async ({ page }) => {
  await abrir(page, "folhas", "Folhas");
  const abre = page.getByRole("button", { name: "Abrir folha com lista longa" });
  const folha = page.getByRole("dialog", { name: "Itens do pedido" });
  const cabecalho = folha.getByRole("heading", { level: 2 });
  const assentada = async () => {
    await expect(folha).toBeVisible();
    await expect.poll(() => folha.evaluate((el) => el.getAnimations().filter((a) => a.playState === "running").length)).toBe(0);
  };

  await abre.click();
  await assentada();
  // o foco fica preso na folha
  for (let i = 0; i < 6; i++) await page.keyboard.press("Tab");
  expect(await folha.evaluate((el) => el.contains(document.activeElement))).toBe(true);

  // 1 para 1 com o dedo; parado antes de soltar e abaixo do limite, volta ao lugar
  const y0 = await topoDe(folha);
  const ini = await centro(cabecalho);
  const t = await dedo(page, ini);
  try {
    await t.inicio();
    await t.desce(80);
    await expect.poll(async () => Math.round((await topoDe(folha)) - y0)).toBe(80);
    await quadros(page, 12);
    await t.mover({ x: ini.x, y: ini.y + 80 });
    await t.solta();
  } finally {
    await t.fecha();
  }
  await expect.poll(async () => Math.round((await topoDe(folha)) - y0)).toBe(0);

  // longe: fecha
  await fecharFolha(page, () => arrastar(page, ini, { x: ini.x, y: ini.y + 260 }));
  await expect(folha).toHaveCount(0);

  // puxão curto e rápido: fecha
  await abre.click();
  await assentada();
  const pega = await centro(cabecalho);
  await fecharFolha(page, () => arrastar(page, pega, { x: pega.x, y: pega.y + 100 }, { passos: 3 }));
  await expect(folha).toHaveCount(0);

  await abre.click();
  await assentada();
  await fecharFolha(page, () => page.keyboard.press("Escape"));
  await expect(folha).toHaveCount(0);

  await abre.click();
  await assentada();
  await page.goBack();
  await expect(folha).toHaveCount(0);
  await expect(page.getByRole("heading", { level: 1, name: "Folhas" })).toBeVisible();
});

test("folha sobre folha: fecha a de cima e depois a de baixo", async ({ page }) => {
  await abrir(page, "folhas", "Folhas");
  await page.getByRole("button", { name: "Abrir folha sobre folha" }).click();
  const baixo = page.getByRole("dialog", { name: "Forma de pagamento" });
  await baixo.getByRole("button", { name: "Definir parcelas" }).click();
  const cima = page.getByRole("dialog", { name: "Parcelas" });
  await expect(cima).toBeVisible();
  await fecharFolha(page, () => page.keyboard.press("Escape"));
  await expect(cima).toHaveCount(0);
  await expect(baixo).toBeVisible();
  await fecharFolha(page, () => page.goBack().then(() => undefined));
  await expect(baixo).toHaveCount(0);
});

test("folha com campo: acompanha o teclado, com o botão à vista", async ({ page }) => {
  await abrir(page, "folhas", "Folhas");
  await page.getByRole("button", { name: "Abrir folha com campo" }).click();
  const folha = page.getByRole("dialog", { name: "Observação do pedido" });
  await folha.getByRole("textbox", { name: "Observação" }).fill("Entregar pela manhã");
  await expect(folha.getByRole("textbox", { name: "Observação" })).toHaveValue("Entregar pela manhã");
  const janela = page.viewportSize()!;
  await page.setViewportSize({ width: janela.width, height: Math.round(janela.height / 2) }); // o que o teclado aberto deixa
  await expect(folha.getByRole("button", { name: "Salvar observação" })).toBeInViewport();
  await expect(folha.getByRole("textbox", { name: "Observação" })).toBeInViewport();
});

test("com menos movimento pedido a folha só aparece", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await abrir(page, "folhas", "Folhas");
  await page.getByRole("button", { name: "Abrir folha com campo" }).click();
  const folha = page.getByRole("dialog", { name: "Observação do pedido" });
  await expect(folha).toBeVisible();
  expect(await folha.evaluate((el) => getComputedStyle(el).animationName)).toBe("none");
});

test("formulário por partes: o botão diz o que falta, leva ao campo de outra parte, e sair pergunta", async ({ page }) => {
  await abrir(page, "lista", "Contas a receber");
  await page.getByRole("navigation", { name: "Principal" }).getByRole("button", { name: "Nova conta" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Editar produto" })).toBeVisible();
  const rodape = page.getByTestId("rodape-tarefa");
  await page.getByRole("tab", { name: "Estoque" }).click();
  await rodape.getByRole("button", { name: "Informe o nome" }).click();
  await expect(page.getByRole("tab", { name: "Dados gerais" })).toHaveAttribute("aria-selected", "true");
  const nome = page.getByRole("textbox", { name: "Nome do produto" });
  await expect(nome).toBeFocused();
  await nome.fill("Sabão em pó 800 g");
  await rodape.getByRole("button", { name: "Informe o preço" }).click();
  await expect(page.getByRole("textbox", { name: "Preço de venda" })).toBeFocused();
  // o que foi digitado em outra parte continua lá
  await page.getByRole("tab", { name: "Dados gerais" }).click();
  await expect(nome).toHaveValue("Sabão em pó 800 g");
  await page.getByRole("button", { name: "Voltar" }).click();
  const pergunta = page.getByRole("dialog", { name: "Sair sem salvar?" });
  await fecharFolha(page, () => pergunta.getByRole("button", { name: "Continuar editando" }).click());
  await expect(nome).toHaveValue("Sabão em pó 800 g");
});

test("etapas: não avança com pendência, voltar não perde nada e o voltar do aparelho desce uma etapa", async ({ page }) => {
  await abrir(page, "barras", "Barras por função");
  await page.getByRole("button", { name: "Vendedor" }).click();
  await page.getByRole("navigation", { name: "Principal" }).getByRole("button", { name: /^Vender/ }).click();
  await expect(page.getByText("Etapa 1 de 3 · Identificação")).toBeVisible();
  const rodape = page.getByTestId("rodape-tarefa");
  const nome = page.getByRole("textbox", { name: "Nome do cliente" });
  await rodape.getByRole("button", { name: "Informe o nome" }).click();
  await expect(nome).toBeFocused();
  await expect(page.getByText("Etapa 1 de 3 · Identificação")).toBeVisible();
  await nome.fill("Mercadinho Boa Esperança");
  await page.getByRole("textbox", { name: "Apelido" }).fill("Boa");
  await rodape.getByRole("button", { name: "Continuar" }).click();
  await expect(page.getByText("Etapa 2 de 3 · Endereço e contato")).toBeVisible();
  await page.getByRole("textbox", { name: "Cidade" }).fill("Recife");
  await rodape.getByRole("button", { name: "Continuar" }).click();
  await expect(page.getByText("Etapa 3 de 3 · Revisão")).toBeVisible();
  await expect(rodape.getByRole("button", { name: "Cadastrar cliente" })).toBeVisible();
  await page.goBack();
  await expect(page.getByText("Etapa 2 de 3 · Endereço e contato")).toBeVisible();
  await expect(page.getByRole("textbox", { name: "Cidade" })).toHaveValue("Recife");
  await page.getByRole("button", { name: "Voltar" }).click();
  await expect(page.getByText("Etapa 1 de 3 · Identificação")).toBeVisible();
  await expect(nome).toHaveValue("Mercadinho Boa Esperança");
  await expect(page.getByRole("textbox", { name: "Apelido" })).toHaveValue("Boa");
  await esperarFechamentoDasFolhas(page);
  // na primeira etapa o voltar sai do assistente, perguntando antes
  await page.goBack();
  await expect(page.getByRole("dialog", { name: "Sair sem salvar?" })).toBeVisible();
});

test("leitura de código: o mesmo código não repete, há lanterna, digitação e câmera bloqueada", async ({ page }) => {
  await page.addInitScript(simularCamera);
  await abrir(page, "leitor", "Ler código de barras");
  const leitor = page.getByTestId("cel-leitor");
  await expect(leitor).toHaveAttribute("data-fase", "lendo");
  const codigo = gtin("789000000001");
  await page.evaluate((c) => (window as unknown as { __leituras: string[] }).__leituras.push(c, c, c), codigo);
  await expect(leitor.getByRole("status")).toHaveText(`Código lido: ${codigo} (1 no total)`);
  await expect.poll(() => page.evaluate(() => (window as unknown as { __leituras: string[] }).__leituras.length)).toBe(0);
  await expect(leitor.getByRole("status")).toHaveText(`Código lido: ${codigo} (1 no total)`);
  await leitor.getByRole("button", { name: "Lanterna" }).click();
  await expect(leitor.getByRole("button", { name: "Lanterna" })).toHaveAttribute("aria-pressed", "true");
  await leitor.getByRole("textbox", { name: "Digitar o código" }).fill("ABC-123");
  await leitor.getByRole("button", { name: "Buscar código" }).click();
  await expect(leitor.getByRole("status")).toHaveText("Código lido: ABC-123 (2 no total)");

  await page.addInitScript(() => ((window as unknown as { __camera: string }).__camera = "negada"));
  await page.reload();
  await expect(page.getByTestId("cel-leitor-sem-camera")).toContainText("Câmera bloqueada");
  await expect(page.getByTestId("cel-leitor-sem-camera").getByRole("button", { name: "Tentar novamente" })).toBeVisible();
  await expect(page.getByRole("textbox", { name: "Digitar o código" })).toBeVisible();
});

test("estados: carregando, erro com nova tentativa, sem conexão e gravando", async ({ page }) => {
  await abrir(page, "estados", "Estados da lista");
  await expect(page.getByText("Nenhuma conta fixa cadastrada")).toBeVisible();
  const estado = page.getByRole("combobox", { name: "Estado" });
  await estado.selectOption("carregando");
  await expect(page.getByRole("status").filter({ hasText: "Carregando" })).toBeAttached();
  await estado.selectOption("erro");
  await expect(page.getByText("Não foi possível carregar as contas fixas")).toBeVisible();
  await page.getByRole("button", { name: "Tentar novamente" }).click();
  await expect(page.getByText("1 nova tentativa")).toBeVisible();
  await estado.selectOption("sem conexão");
  await expect(page.getByText("Sem conexão com a internet")).toBeVisible();
  await estado.selectOption("gravando");
  await expect(page.getByTestId("rodape-tarefa").getByRole("button")).toHaveAttribute("aria-busy", "true");
  await expect(page.getByTestId("rodape-tarefa").getByRole("button")).toHaveText("Salvando…");
  await expect(page.getByTestId("rodape-tarefa").locator(".btn-rotulo")).toHaveCSS("opacity", "1");
  // busca no próprio topo
  await page.getByRole("button", { name: "Buscar conta fixa" }).click();
  await expect(page.getByRole("searchbox", { name: "Buscar conta fixa" })).toBeFocused();
  await page.getByRole("button", { name: "Fechar busca" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Estados da lista" })).toBeVisible();
});

// ---------- o que as telas seguintes pediram aos moldes ----------

/** Preenche o pedido até a revisão, com dois itens. */
async function montarPedido(page: Page) {
  const rodape = page.getByTestId("rodape-tarefa");
  const produto = page.getByRole("list", { name: "Produtos" }).getByRole("button", { name: /^Sabão em pó/ });
  await produto.click();
  await produto.click();
  await rodape.getByRole("button", { name: "Continuar" }).click();
  await page.getByRole("list", { name: "Clientes: A" }).getByRole("button").first().click();
  await rodape.getByRole("button", { name: "Continuar" }).click();
  await page.getByRole("button", { name: "Boleto" }).click();
  await expect(page.getByRole("button", { name: "Boleto" })).toHaveAttribute("aria-pressed", "true");
  await rodape.getByRole("button", { name: "Continuar" }).click();
  await expect(page.getByText("Etapa 4 de 4 · Revisão")).toBeVisible();
}

test("novo pedido: excluir tudo na revisão bloqueia o envio, leva ao catálogo e o voltar não se perde", async ({ page }) => {
  await page.goto("/moldes-celular.html#/");
  await page.getByRole("link", { name: "Novo pedido em etapas" }).click();
  await montarPedido(page);
  // o carrinho no alto, com a contagem, em qualquer etapa
  await page.getByRole("button", { name: "Itens do pedido (2)" }).click();
  const folha = page.getByRole("dialog", { name: "Itens do pedido" });
  await folha.getByRole("button", { name: /^Excluir Sabão/ }).click();
  await expect(folha).toContainText("Nenhum item no pedido.");
  await fecharFolha(page, () => folha.getByRole("button", { name: "Fechar", exact: true }).click());
  const rodape = page.getByTestId("rodape-tarefa");
  await expect(rodape.getByRole("button", { name: "Enviar pedido" })).toHaveCount(0);
  await rodape.getByRole("button", { name: "Adicione um item" }).click();
  await expect(page.getByText("Etapa 1 de 4 · Catálogo")).toBeVisible();
  await expect(page.getByRole("list", { name: "Produtos" }).getByRole("button").first()).toBeFocused();
  await esperarFechamentoDasFolhas(page);
  // três etapas desfeitas de uma vez: um «voltar» só já é o da primeira etapa (há cliente escolhido, então pergunta)
  await page.goBack();
  await expect(page.getByRole("dialog", { name: "Sair sem salvar?" })).toBeVisible();
});

test("novo pedido: envia, mostra «Enviando…» e o voltar do pedido enviado não volta à revisão", async ({ page }) => {
  await page.goto("/moldes-celular.html#/");
  // a linha com endereço navega sozinha
  await page.getByRole("link", { name: "Novo pedido em etapas" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Novo pedido" })).toBeVisible();
  await montarPedido(page);
  const rodape = page.getByTestId("rodape-tarefa");
  await rodape.getByRole("button", { name: "Enviar pedido" }).click();
  await expect(rodape.getByRole("button", { name: "Enviando…" })).toHaveAttribute("aria-busy", "true");
  await expect(page.getByRole("heading", { level: 1, name: "Pedido enviado" })).toBeVisible();
  // a secundária vem antes da principal
  await expect(rodape.getByRole("button")).toHaveText(["Enviar cópia ao cliente", "Criar novo pedido"]);
  await esperarFechamentoDasFolhas(page);
  await page.goBack();
  await expect(page.getByRole("heading", { level: 1, name: "Moldes do celular" })).toBeVisible();
});

test("ficha: secundária antes da principal, «Mais ações» depois e o nome comprido abre inteiro", async ({ page, isMobile }) => {
  // a linha só com endereço navega sozinha
  await page.goto("/moldes-celular.html#/");
  await page.getByRole("link", { name: "Ficha do cliente por endereço" }).click();
  await expect(page.getByRole("heading", { level: 1, name: /São Sebastião/ })).toBeVisible();
  const botoes = page.getByTestId("rodape-tarefa").getByRole("button");
  await expect(botoes).toHaveText(["Orçar", "Vender", ""]);
  await expect(botoes.last()).toHaveAccessibleName("Mais ações");
  // a seta de cada linha fica à direita do valor e no meio dela, mesmo com o valor grande; os três atalhos numa fileira só
  const linhas = page.locator(".cel-linha-alvo:has(> .cel-seta)");
  await expect(linhas.first()).toBeVisible();
  const soltas = await linhas.evaluateAll((els) =>
    els
      .filter((el) => {
        const linha = el.getBoundingClientRect();
        const seta = el.querySelector(".cel-seta")!.getBoundingClientRect();
        const fim = el.querySelector(".cel-linha-fim")!.getBoundingClientRect();
        return seta.left < fim.right || Math.abs(seta.top + seta.height / 2 - (linha.top + linha.height / 2)) > 1;
      })
      .map((el) => el.textContent),
  );
  expect(soltas).toEqual([]);
  expect(await page.locator(".cel-atalhos .btn").evaluateAll((els) => new Set(els.map((el) => Math.round(el.getBoundingClientRect().top))).size)).toBe(1);
  if (!isMobile || page.viewportSize()!.width > 500) return; // em tela larga o nome já cabe
  const titulo = page.getByRole("heading", { level: 1 });
  const cortado = () => titulo.evaluate((el) => el.scrollHeight > el.clientHeight + 1);
  expect(await cortado()).toBe(true);
  await page.getByRole("button", { name: "Ver o título completo" }).click();
  expect(await cortado()).toBe(false);
  await page.getByRole("button", { name: "Recolher o título" }).click();
  expect(await cortado()).toBe(true);
});

test("formulário por partes: as abas ficam presas no alto e cada uma guarda a rolagem", async ({ page }) => {
  await abrir(page, "formulario", "Editar produto");
  await page.setViewportSize({ width: page.viewportSize()!.width, height: 520 });
  await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
  const onde = await rolagem(page);
  expect(onde).toBeGreaterThan(100);
  const aba = page.getByRole("tab", { name: "Preços" });
  await expect(aba).toBeInViewport();
  await aba.click();
  await expect.poll(() => rolagem(page)).toBe(0);
  await page.getByRole("tab", { name: "Dados gerais" }).click();
  await expect.poll(async () => Math.abs((await rolagem(page)) - onde)).toBeLessThanOrEqual(2);
});

test("lista: o voltar devolve a mesma linha com filtro no endereço e fotos que chegam depois", async ({ page }) => {
  await page.route(/\/moldes-foto\//, async (route) => {
    await new Promise((r) => setTimeout(r, 600));
    await route.fulfill({ contentType: "image/svg+xml", headers: { "cache-control": "no-store" }, body: '<svg xmlns="http://www.w3.org/2000/svg" width="48" height="88"><rect width="48" height="88" fill="gray"/></svg>' });
  });
  const fotosProntas = () => expect.poll(() => page.evaluate(() => [...document.images].every((i) => i.complete && i.naturalHeight > 0)), { timeout: 30_000 }).toBe(true);
  await page.goto("/moldes-celular.html#/lista?fotos=1");
  await expect(page.getByRole("heading", { level: 1, name: "Contas a receber" })).toBeVisible({ timeout: 30_000 });
  await page.getByRole("group", { name: "Situação" }).getByRole("button", { name: /^Em aberto/ }).click();
  await expect(page).toHaveURL(/situacao=abertas/);
  const linhas = page.getByTestId("conta");
  await expect
    .poll(async () => {
      await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
      return linhas.count();
    })
    .toBe(60);
  const alvo = linhas.nth(40);
  await alvo.scrollIntoViewIfNeeded();
  await fotosProntas();
  const nome = await alvo.locator(".cel-linha-titulo").innerText();
  await alvo.getByRole("button").scrollIntoViewIfNeeded();
  const altura = await topoDe(alvo);
  await alvo.getByRole("button").click();
  await expect(page.getByRole("heading", { level: 1, name: /São Sebastião/ })).toBeVisible();
  await page.getByRole("button", { name: "Voltar" }).click();
  await expect(linhas).toHaveCount(60);
  await fotosProntas();
  await expect(alvo.locator(".cel-linha-titulo")).toHaveText(nome);
  await expect.poll(async () => Math.abs((await topoDe(alvo)) - altura)).toBeLessThanOrEqual(2);
});

test("lista: marcar uma linha não redesenha as outras", async ({ page }) => {
  await abrir(page, "lista", "Contas a receber");
  await page.getByRole("button", { name: "Selecionar contas" }).click();
  const linhas = page.getByTestId("conta");
  await expect(linhas.first().getByRole("checkbox")).toBeVisible();
  const desenhos = () => page.evaluate(() => (window as unknown as { __desenhos: number }).__desenhos);
  const antes = await desenhos();
  await linhas.nth(3).getByRole("checkbox").click();
  await expect(linhas.nth(3).getByRole("checkbox")).toHaveAttribute("aria-checked", "true");
  expect((await desenhos()) - antes).toBeLessThanOrEqual(2); // o modo estrito desenha duas vezes
});

/** A distância entre o alto da letra e o pé do topo (0: a letra está presa no alto). */
const folgaDaLetra = (page: Page, letra: string) =>
  page.evaluate((l) => Math.round(document.querySelector(`.cel-az-grupo[data-letra="${l}"] h2`)!.getBoundingClientRect().top - document.querySelector(".cel-tela > header")!.getBoundingClientRect().bottom), letra);

test("carteira: 5.000 nomes, o índice segue o dedo e cai na letra antes de os nomes chegarem", async ({ page }) => {
  await abrir(page, "carteira", "Minha carteira");
  const indice = page.getByRole("listbox", { name: "Índice alfabético" });
  // só as letras com gente, «#» no fim
  await expect(indice.getByRole("option")).toHaveText(["A", "B", "C", "D", "E", "F", "G", "H", "I", "J", "L", "M", "N", "O", "P", "R", "S", "T", "V", "Z", "#"]);
  await expect(page.getByRole("list", { name: "Clientes: A" }).getByRole("button").first()).toContainText("Álvaro");
  expect(await page.locator(".cel-az .cel-linha").count()).toBeLessThan(80);

  const letra = (l: string) => indice.getByRole("option", { name: `Letra ${l}` });
  const antesDoGesto = await topoDe(indice);
  await arrastar(page, await centro(letra("A")), await centro(letra("M")));
  expect(await topoDe(indice)).toBe(antesDoGesto);
  await expect.poll(() => folgaDaLetra(page, "M")).toBe(0);
  const primeira = page.getByRole("list", { name: "Clientes: M" }).getByRole("button").first();
  await expect(primeira).toContainText("Mercado");
  await expect.poll(() => folgaDaLetra(page, "M")).toBe(0);
  // as letras do caminho não foram buscadas
  expect(Number(await page.getByTestId("paginas-recebidas").textContent())).toBeLessThan(15);
  await expect(indice.getByRole("option", { selected: true })).toHaveText("M");

  // abrir um nome e voltar: a mesma linha no mesmo lugar
  await page.evaluate(() => window.scrollBy(0, 1500));
  const nomes = page.getByRole("list", { name: "Clientes: M" }).getByRole("button");
  const meio = page.viewportSize()!.height / 2;
  let nome = "";
  await expect.poll(async () => {
    nome = await page.evaluate((y) => document.elementFromPoint(60, y)?.closest("[data-ancora]")?.querySelector(".cel-linha-titulo")?.textContent ?? "", meio);
    return nome;
  }).not.toBe("");
  const escolhida = nomes.filter({ hasText: nome });
  await escolhida.scrollIntoViewIfNeeded();
  const altura = await topoDe(escolhida);
  await escolhida.click();
  await expect(page.getByRole("heading", { level: 1, name: /São Sebastião/ })).toBeVisible();
  await page.getByRole("button", { name: "Voltar" }).click();
  await expect.poll(async () => ((await escolhida.count()) ? Math.abs((await topoDe(escolhida)) - altura) : 999)).toBeLessThanOrEqual(2);
});

test("carteira: o índice pelo teclado, e a lista inteira no aparelho", async ({ page }) => {
  await page.goto("/moldes-celular.html#/carteira?local=1");
  const indice = page.getByRole("listbox", { name: "Índice alfabético" });
  await expect(indice).toBeVisible({ timeout: 30_000 });
  await indice.focus();
  await page.keyboard.press("End");
  await expect.poll(() => folgaDaLetra(page, "#")).toBe(0);
  await expect(page.getByRole("list", { name: "Clientes: #" }).getByRole("button").first()).toContainText("3 Irmãos");
  await page.keyboard.press("ArrowUp");
  await expect.poll(() => folgaDaLetra(page, "Z")).toBe(0);
  await page.keyboard.press("e");
  await expect.poll(() => folgaDaLetra(page, "E")).toBe(0);
  await page.keyboard.press("Enter");
  await expect(page.getByRole("heading", { level: 2, name: "E", exact: true })).toBeFocused();
  // a busca ignora acento e maiúscula
  await page.getByRole("searchbox", { name: "Buscar cliente" }).fill("alvaro");
  await expect(indice.getByRole("option")).toHaveText(["A"]);
});

test("carteira: numa lista curta as setas do índice chegam à terceira letra", async ({ page }) => {
  const indice = page.getByRole("listbox", { name: "Índice alfabético" });
  const letraE = page.getByRole("heading", { level: 2, name: "E", exact: true });
  const poucos = async () => {
    await page.goto("/moldes-celular.html#/carteira?local=1");
    await page.getByRole("searchbox", { name: "Buscar cliente" }).fill("a 000"); // seis nomes, em A, D, E, F e H
    await expect(indice.getByRole("option")).toHaveText(["A", "D", "E", "F", "H"]);
  };
  const ateE = async () => {
    await indice.focus();
    await page.keyboard.press("ArrowDown");
    await expect(indice.getByRole("option", { selected: true })).toHaveText("D");
    await quadros(page, 3); // o evento de rolagem do salto já passou
    await page.keyboard.press("ArrowDown");
    await expect(indice.getByRole("option", { selected: true })).toHaveText("E");
    await page.keyboard.press("Enter");
    await expect(letraE).toBeFocused();
    await expect(indice.getByRole("option", { selected: true })).toHaveText("E");
  };

  // a lista cabe na tela: a página não rola
  const largura = page.viewportSize()!.width;
  await page.setViewportSize({ width: largura, height: 1200 });
  await poucos();
  await ateE();
  expect(await rolagem(page)).toBe(0);

  // a página rola só um pouco, menos do que o salto pede
  await page.reload();
  await poucos();
  const altura = await page.evaluate(() => Math.ceil(document.querySelector(".cel-az")!.getBoundingClientRect().bottom + 16 + document.querySelector(".cel-barra")!.getBoundingClientRect().height));
  await page.setViewportSize({ width: largura, height: altura - 40 });
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollHeight - window.innerHeight)).toBeGreaterThan(0);
  expect(await rolagem(page)).toBe(0);
  await ateE();
});

test("carteira: um segundo dedo no índice não move a lista", async ({ page }) => {
  await abrir(page, "carteira", "Minha carteira");
  const indice = page.getByRole("listbox", { name: "Índice alfabético" });
  const escolhida = indice.getByRole("option", { selected: true });
  const ponto = (l: string) => centro(indice.getByRole("option", { name: `Letra ${l}` }));
  const [a, c, m, v, z] = [await ponto("A"), await ponto("C"), await ponto("M"), await ponto("V"), await ponto("Z")];
  const mao = await dedos(page);
  const ficaEm = async (letra: string) => {
    await quadros(page, 3);
    await expect(escolhida).toHaveText(letra);
  };
  try {
    await mao.na({ 1: a });
    await mao.na({ 1: m });
    await ficaEm("M");
    await mao.na({ 1: m, 2: v }); // o segundo pousa
    await ficaEm("M");
    await mao.na({ 1: m, 2: z }); // e arrasta
    await ficaEm("M");
    await mao.na({ 1: m }); // e sai: o primeiro continua mandando
    await ficaEm("M");
    await mao.na({ 1: c });
    await ficaEm("C");
    await mao.na({ 1: c, 2: v });
    await mao.na({ 2: v }); // o primeiro sai antes: o gesto acaba
    await expect(page.locator(".cel-az-bola")).toHaveCount(0);
    await mao.na({ 2: z });
    await ficaEm("C");
    await mao.na({});
    await ficaEm("C");
    // e o próximo gesto começa do zero
    await mao.na({ 3: m });
    await ficaEm("M");
    await mao.na({});
  } finally {
    await mao.fecha();
  }
});

test("pílulas e abas respondem antes de o dedo sair", async ({ page }) => {
  const realce = "rgb(240, 240, 242)"; // --hover no tema claro
  const pressionar = async (l: Locator) => {
    await l.hover();
    await page.mouse.down();
  };
  await abrir(page, "lista", "Contas a receber");
  await aplicarTema(page, "light");
  const pilula = page.getByRole("group", { name: "Situação" }).getByRole("button").nth(1);
  await pressionar(pilula);
  await expect(pilula).toHaveCSS("background-color", realce);
  await page.mouse.up();

  await abrir(page, "formulario", "Editar produto");
  await aplicarTema(page, "light");
  const aba = page.getByRole("tab", { name: "Estoque" });
  await pressionar(aba);
  await expect(aba).toHaveCSS("background-color", realce);
  await page.mouse.up();
  // a escolhida tem letra clara: o fundo dela não muda
  const escolhida = page.getByRole("tab", { selected: true });
  const fundo = await escolhida.evaluate((e) => getComputedStyle(e).backgroundColor);
  await pressionar(escolhida);
  await expect(escolhida).toHaveCSS("background-color", fundo);
  await page.mouse.up();
});

test("leitura de código: a faixa baixa deixa espaço para a lista", async ({ page }) => {
  await page.addInitScript(simularCamera);
  await page.goto("/moldes-celular.html#/leitor?compacto=1");
  await expect(page.getByTestId("cel-leitor")).toHaveAttribute("data-fase", "lendo", { timeout: 30_000 });
  const caixa = (await page.locator(".cp-lc-cam").boundingBox())!;
  expect(caixa.width / caixa.height).toBeGreaterThan(1.9);
});

test("rodapé: o segundo toque não cai na ação que acabou de aparecer nem repete a gravação", async ({ page }) => {
  await page.clock.install({ time: new Date("2026-01-05T10:00:00-03:00") });
  await abrir(page, "toque", "Toque repetido no rodapé");
  // relógio parado: a espera do botão só passa quando o teste manda
  await page.clock.pauseAt(new Date("2026-01-05T11:00:00-03:00"));
  const botao = page.getByTestId("rodape-tarefa").getByRole("button");
  const feitas = page.getByRole("status");
  const teclaEToque = async () => {
    await botao.focus();
    await page.keyboard.press("Enter");
    await page.keyboard.press("Space");
    await botao.dispatchEvent("click");
  };
  const conferirQueEspera = async (depois: string) => {
    await expect(botao).toHaveAttribute("aria-disabled", "true");
    await expect(botao).not.toHaveAttribute("aria-busy", "true"); // sem giro nem mudança de aparência
    await teclaEToque();
    await expect(botao).toBeFocused();
    await expect(feitas).toHaveText(`Ações feitas: ${depois}`);
    await page.clock.runFor(499);
    await expect(botao).toHaveAttribute("aria-disabled", "true");
    await page.clock.runFor(1);
    await expect(botao).not.toHaveAttribute("aria-disabled");
  };
  // logo que o rodapé aparece
  await page.getByRole("button", { name: "Mostrar o rodapé" }).click();
  await conferirQueEspera("nenhuma");
  await page.keyboard.press("Enter");
  await expect(feitas).toHaveText("Ações feitas: revisar");
  // e quando a ação do mesmo rodapé troca
  await page.getByRole("button", { name: "Alterar a ação" }).click();
  await expect(botao).toHaveText("Registrar venda");
  await conferirQueEspera("revisar");
  // enquanto grava, o botão fica ocupado e não repete; o erro libera
  for (const [fim, depois] of [["Recusar a gravação", "revisar, registrar"], ["Concluir a gravação", "revisar, registrar, registrar"]] as const) {
    await botao.focus();
    await page.keyboard.press("Enter");
    await expect(botao).toHaveAttribute("aria-busy", "true");
    await expect(botao).toHaveText("Enviando…");
    await teclaEToque();
    await expect(feitas).toHaveText(`Ações feitas: ${depois}`);
    await page.getByRole("button", { name: fim }).click();
    await expect(botao).toHaveText("Registrar venda");
    await expect(botao).not.toHaveAttribute("aria-disabled");
  }
});
