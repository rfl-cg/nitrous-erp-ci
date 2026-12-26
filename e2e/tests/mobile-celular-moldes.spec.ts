import { expect, test, type Locator, type Page } from "@playwright/test";
import { usarServidorDeDesenvolvimento } from "./helpers/ambiente";
import { esperarFechamentoDasFolhas, fecharFolha } from "./helpers/esperas";
import { aplicarTema, conferirAlturaDeToque, medirLayout, semRolagemLateral, TEMAS } from "./helpers/layout";
import { gtin, simularCamera } from "./helpers/leitor";
import { perfil } from "./helpers/perfil";
import { arrastar, centro, dedo } from "./helpers/toque";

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
  await alvo.getByRole("button").click();
  await expect(page.getByRole("heading", { level: 1, name: /São Sebastião/ })).toBeVisible();
  await expect.poll(() => rolagem(page)).toBe(0);
  await page.getByRole("button", { name: "Voltar" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Contas a receber" })).toBeVisible();
  await expect.poll(async () => Math.abs((await rolagem(page)) - antes)).toBeLessThanOrEqual(4);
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
  await page.getByRole("button", { name: "Tentar de novo" }).click();
  await expect(page.getByText("1 nova tentativa")).toBeVisible();
  await estado.selectOption("sem conexão");
  await expect(page.getByText("Sem conexão com a internet")).toBeVisible();
  await estado.selectOption("gravando");
  await expect(page.getByTestId("rodape-tarefa").getByRole("button")).toHaveAttribute("aria-busy", "true");
  // busca no próprio topo
  await page.getByRole("button", { name: "Buscar conta fixa" }).click();
  await expect(page.getByRole("searchbox", { name: "Buscar conta fixa" })).toBeFocused();
  await page.getByRole("button", { name: "Fechar busca" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Estados da lista" })).toBeVisible();
});
