import { expect, test } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral, verificaLayout } from "./helpers/layout";
import { adicionarAoPedido, escolherClienteCelular } from "./helpers/pedido-passos";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// CEL-09A: Produtos por grupo, lista completa com filtros, ficha do produto, visor de foto compartilhado e folha de resumo
// no celular (390 e 360 px, claro e escuro), preservando computador e tablet.

const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64");

test("produtos no celular: grupos com subgrupos, variações, busca, leitor, resumo, visor de foto, ficha e permissões", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { celular } = perfil(info);
  const api = await empresaPorApi(request, { prefixo: "cel09a", empresa: "Produtos CEL09A", nome: "Dono CEL09A", base }, info);
  const { email, get, post, cabecalho } = api;
  const lojas = (await get("/lojas")) as { id: string; nome: string }[];
  const matriz = lojas[0].id;
  // nome após «Produtos CEL09A» na ordem alfabética para que o login entre na matriz (`LojasAtivasDoUsuario` ordena por nome)
  const filial = (await post("/lojas", { nome: "Zona Norte" })).id as string;
  const unidades = (await get("/unidades")) as { id: string; sigla: string }[];
  const un = (unidades.find((u) => u.sigla === "UN") ?? unidades[0]).id;

  const gLimpeza = (await post("/grupos-produtos", { nome: "Limpeza" })).id as string;
  const gCozinha = (await post("/grupos-produtos", { nome: "Cozinha", pai_id: gLimpeza })).id as string;
  const gVazio = (await post("/grupos-produtos", { nome: "Bebidas" })).id as string;
  void gVazio;

  // Produto com variações e foto no subgrupo Cozinha
  const lava = await post("/produtos", {
    nome: "Lava-louças Ypê 500 ml",
    grupo_id: gCozinha,
    unidade_id: un,
    custo: "1,80",
    possui_variacoes: true,
    lojas: [
      { loja_id: matriz, minimo: "0", maximo: "200", atual: "0" },
      { loja_id: filial, minimo: "0", maximo: "200", atual: "0" },
    ],
    variacoes: [
      {
        variacao: "Limão",
        codigo: "20418",
        codigo_barras: "7896098900017",
        valor: "2,89",
        estoque: [
          { loja_id: matriz, minimo: "10", maximo: "200", atual: "96" },
          { loja_id: filial, minimo: "10", maximo: "200", atual: "48" },
        ],
      },
      {
        variacao: "Primavera",
        codigo: "20419",
        valor: "4,59",
        estoque: [
          { loja_id: matriz, minimo: "10", maximo: "200", atual: "4" },
          { loja_id: filial, minimo: "10", maximo: "200", atual: "20" },
        ],
      },
    ],
  });
  const up = await request.post(`${base}/v1/produtos/${lava.id}/fotos`, {
    headers: cabecalho,
    multipart: { arquivo: { name: "lava.png", mimeType: "image/png", buffer: PNG } },
  });
  expect(up.ok(), await up.text()).toBeTruthy();

  // Produto sem variações e sem foto no grupo Sem grupo
  const arroz = await post("/produtos", {
    nome: "Arroz Tipo 1 5 kg",
    unidade_id: un,
    custo: "20,00",
    precos: [{ tabela_id: ((await get("/tabelas-preco")) as { id: string }[])[0].id, valor: "27,90" }],
    lojas: [
      { loja_id: matriz, minimo: "20", maximo: "100", atual: "6" },
      { loja_id: filial, minimo: "10", maximo: "100", atual: "84" },
    ],
  });

  await entrar(page, email, { exato: true, titulo: "Dono" });
  await page.goto("/itens/produtos");

  if (!celular) {
    // Computador e tablet preservados sem a tela do celular
    await expect(page.getByTestId("produtos-celular")).toHaveCount(0);
    await expect(page.getByText("Lava-louças Ypê 500 ml")).toBeVisible();
    await page.goto(`/itens/produtos/${arroz.id}`);
    await expect(page.getByTestId("produto-ficha-celular")).toHaveCount(0);
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Arroz Tipo 1 5 kg");
    return;
  }

  await expect(page.getByTestId("produtos-celular")).toBeVisible();
  await expect(page.getByTestId("produtos-por-grupo")).toBeVisible();

  // Coluna de grupos A–Z com «Bebidas» (vazio), «Limpeza» e «Sem grupo» por último
  const gruposBtn = page.getByTestId("produto-grupo-btn");
  await expect(gruposBtn.first()).toContainText("Bebidas");
  await expect(gruposBtn.last()).toContainText("Sem grupo");

  // Grupo vazio: mensagem + Cadastrar produto
  await gruposBtn.filter({ hasText: "Bebidas" }).click();
  await expect(page.getByText("Nenhum produto neste grupo")).toBeVisible();
  await expect(page.getByRole("link", { name: "Cadastrar produto" })).toBeVisible();

  // Grupo Limpeza: subgrupo Cozinha como seção, produto com variações expandindo no lugar
  await gruposBtn.filter({ hasText: "Limpeza" }).click();
  await expect(page.getByRole("heading", { level: 3, name: "Cozinha" })).toBeVisible();
  const prodLava = page.getByTestId("produto-grupo-item").filter({ hasText: "Lava-louças Ypê" });
  await expect(prodLava).toContainText("Variações");
  await expect(prodLava).toContainText("2");
  await expect(prodLava).toContainText("100"); // 96 + 4 na loja atual

  // Toque na foto abre o visor compartilhado (imagem original /anexos/, lupa, fechar devolve foco)
  const btFoto = prodLava.getByRole("button", { name: /Ampliar a foto de Lava-louças/ });
  const reqOriginal = page.waitForResponse((r) => r.url().includes("/v1/anexos/") && r.status() === 200);
  await btFoto.click();
  await reqOriginal;
  const visor = page.getByTestId("visor-foto");
  await expect(visor).toBeVisible();
  await expect(visor.getByTestId("visor-foto-img")).toBeVisible();
  // as variações não têm foto própria: a do produto aparece uma vez, com o nome dele, sem contagem nem repetição
  await expect(visor.getByRole("heading")).toHaveText("Lava-louças Ypê 500 ml");
  await expect(visor.getByTestId("visor-foto-conta")).toHaveCount(0);
  await visor.getByTestId("visor-foto-lupa").click();
  await expect(visor.getByTestId("visor-foto-lupa")).toHaveAttribute("aria-pressed", "true");
  await visor.getByTestId("visor-foto-lupa").click();
  await visor.getByTestId("visor-foto-fechar").click();
  await expect(visor).toHaveCount(0);

  // Expande variações no lugar; estoque baixo em laranja + texto sr-only
  await prodLava.getByRole("button", { name: /Expandir variações de Lava-louças/ }).first().click();
  const vars = page.getByTestId("produto-variacao-item");
  await expect(vars).toHaveCount(2);
  await expect(vars.filter({ hasText: "Primavera" })).toContainText("estoque baixo");

  // Toque na variação abre a folha de resumo com outras lojas e troca de variação no lugar
  await vars.filter({ hasText: "Limão" }).getByText("Limão").click();
  const resumo = page.getByTestId("resumo-produto");
  await expect(resumo).toBeVisible();
  await expect(resumo).toContainText("20418");
  await expect(resumo).toContainText("2,89");
  await expect(resumo).toContainText("Zona Norte");
  await expect(resumo).toContainText("48");
  await resumo.getByTestId("resumo-produto-variacao").filter({ hasText: "Primavera" }).click();
  await expect(resumo).toContainText("20419");
  await expect(resumo).toContainText("4,59");
  await page.getByRole("button", { name: "Fechar", exact: true }).click();

  // Sem grupo: produto sem foto não abre o visor
  await gruposBtn.filter({ hasText: "Sem grupo" }).click();
  const prodArroz = page.getByTestId("produto-grupo-item").filter({ hasText: "Arroz Tipo 1" });
  await expect(prodArroz).toBeVisible();
  await expect(prodArroz.getByRole("button", { name: /Ampliar a foto de Arroz/ })).toBeDisabled();

  // Busca em todos os grupos mostra o grupo do resultado
  await page.getByTestId("busca-lista").fill("Lava-louças");
  await expect(page.getByTestId("produto-lista-item").filter({ hasText: "Lava-louças" })).toContainText("Cozinha");
  await page.getByRole("button", { name: "Limpar busca" }).click();

  // Leitor de código abre diretamente a variação pelo código de barras
  await page.getByRole("button", { name: "Ler código de barras" }).click();
  await page.getByLabel("Digitar o código").fill("7896098900017");
  await page.getByRole("button", { name: "Buscar código" }).click();
  await expect(page.getByTestId("resumo-produto")).toContainText("Limão");
  await page.getByRole("button", { name: "Fechar", exact: true }).click();

  // Alterna para lista completa e persiste no recarregamento
  await page.getByRole("button", { name: "Exibir em lista" }).click();
  await expect(page.getByTestId("produto-lista-item")).toHaveCount(2);
  await page.reload();
  await expect(page.getByTestId("produto-lista-item")).toHaveCount(2);
  await page.getByRole("button", { name: "Exibir por grupo" }).click();
  await expect(page.getByTestId("produtos-por-grupo")).toBeVisible();

  // Layout claro e escuro sem rolagem lateral
  for (const tema of ["light", "dark"] as const) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page, { repetir: true, mensagem: `Produtos grupos (${tema})` });
  }
  await aplicarTema(page, "light");

  // Filtro por outra loja mostra o saldo daquela loja (48 + 20 = 68)
  await page.getByRole("button", { name: /^Filtros/ }).click();
  const dlgFiltros = page.getByRole("dialog", { name: "Filtrar produtos" });
  await dlgFiltros.getByLabel("Loja", { exact: true }).selectOption({ label: "Zona Norte" });
  await dlgFiltros.getByRole("button", { name: "Aplicar filtros", exact: true }).click();
  await expect(page.getByTestId("produto-lista-item").filter({ hasText: "Lava-louças Ypê" })).toContainText("68");
  await page.getByRole("button", { name: "Limpar filtros" }).first().click();

  // Filtro vindo no endereço (?situacao_estoque=abaixo_minimo) abre já filtrado na lista
  await page.goto("/itens/produtos?situacao_estoque=abaixo_minimo");
  await expect(page.getByTestId("produto-lista-item").filter({ hasText: "Arroz Tipo 1" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Limpar filtros" })).toBeVisible();

  // Ficha do produto no celular
  await page.goto(`/itens/produtos/${arroz.id}`);
  await expect(page.getByTestId("produto-ficha-celular")).toBeVisible();
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Arroz Tipo 1");
  await expect(page.getByTestId("ficha-margem")).toBeVisible();
  // o número do cartão diz a loja; a outra loja aparece em «Estoque por loja»
  await expect(page.getByTestId("produto-ficha-celular")).toContainText("Estoque na loja");
  await expect(page.getByText("Zona Norte", { exact: true })).toBeVisible();
  await expect(page.getByRole("link", { name: "Transferir" })).toBeVisible();
  await page.locator("summary", { hasText: "Preços e tabelas" }).click();
  await expect(page.getByText("Custo final", { exact: true })).toBeVisible();
  await page.locator("summary", { hasText: "Detalhes" }).click();
  await expect(page.getByText("SEM GTIN")).toBeVisible();
  await verificaLayout(page, { minimo: 44 });
  await aplicarTema(page, "dark");
  await semRolagemLateral(page, { repetir: true, mensagem: "Ficha produto (dark)" });

  // «Vender» no resumo leva ao catálogo do pedido com o produto aberto para receber a quantidade
  await page.goto("/itens/produtos");
  await page.getByTestId("busca-lista").fill("Lava-louças");
  await page.getByTestId("produto-lista-item").filter({ hasText: "Lava-louças" }).getByText("Lava-louças Ypê 500 ml").click();
  await page.getByTestId("resumo-produto-vender").click();
  await expect(page).toHaveURL(/\/campo$/);
  await expect(page.getByRole("dialog", { name: /Lava-louças/ })).toBeVisible();
  await aplicarTema(page, "light");

  // Pela ficha, com uma variação: o pedido abre nela
  await page.goto(`/itens/produtos/${lava.id}`);
  await page.getByTestId("produto-ficha-celular").getByText("Limão").first().click();
  await expect(page.getByTestId("resumo-produto-cliente")).toHaveCount(0);
  const vp = page.viewportSize()!;
  for (const tema of ["light", "dark"] as const) {
    await aplicarTema(page, tema);
    for (const width of [390, 360]) {
      await page.setViewportSize({ width, height: vp.height });
      await verificaLayout(page, { minimo: 44 });
      await page.screenshot({ path: `test-results/telas/cel76-${info.project.name}-ficha-vender-${width}-${tema}.png` });
    }
    await page.setViewportSize(vp);
  }
  await aplicarTema(page, "light");
  await page.getByTestId("resumo-produto-vender").click();
  await expect(page).toHaveURL(/\/campo$/);
  await expect(page.getByRole("dialog", { name: /Lava-louças/ })).toContainText("20418");
});

test("«Vender» avisa o cliente do pedido em andamento e o produto fora do catálogo", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  if (!perfil(info).celular) return;
  const api = await empresaPorApi(request, { prefixo: "cel76vender", empresa: "Vender CEL76", nome: "Dono Vender", base }, info);
  const { email, get, post } = api;
  const loja = ((await get("/lojas")) as { id: string }[])[0].id;
  const tabela = ((await get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  await post("/produtos", { nome: "Feijão Vender 1 kg", custo: "5,00", precos: [{ tabela_id: tabela, valor: "9,00" }], lojas: [{ loja_id: loja, atual: "50" }] });
  await post("/clientes", { tipo_pessoa: "PF", nome: "Mercado Delta E2E", documento: "52998224725" });

  await entrar(page, email, { exato: true, titulo: "Dono" });
  const abrirResumo = async () => {
    await page.goto("/itens/produtos");
    await page.getByTestId("busca-lista").fill("Feijão");
    await page.getByTestId("produto-lista-item").filter({ hasText: "Feijão Vender" }).getByText("Feijão Vender 1 kg").click();
  };

  // catálogo do vendedor sem o produto: o aviso sai sem trocar de tela
  const catalogo = /\/v1\/campo\/catalogo/;
  await page.route(catalogo, (rota) => rota.fulfill({ json: { items: [], grupos: [], total: 0, page: 1, per_page: 500 } }));
  await abrirResumo();
  await page.getByTestId("resumo-produto-vender").click();
  await expect(page.getByText("Este produto não está no seu catálogo.")).toBeVisible();
  await expect(page).toHaveURL(/\/itens\/produtos/);
  await page.unroute(catalogo);

  await adicionarAoPedido(page, "Feijão Vender 1 kg");
  await page.goto("/campo/pedido?passo=cliente");
  await escolherClienteCelular(page, "Mercado Delta E2E");
  await abrirResumo();
  await expect(page.getByTestId("resumo-produto-cliente")).toHaveText("O item entra no pedido em andamento de Mercado Delta E2E.");
});

// LOJA-77: o produto simples não abre resumo de variação; a própria ficha oferece «Vender», com o mesmo aviso e o mesmo caminho.
test("ficha do produto simples oferece «Vender»; o acesso de suporte não oferece", async ({ page, request, browser }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  if (!perfil(info).celular) return;
  const api = await empresaPorApi(request, { prefixo: "loja77vender", empresa: "Vender LOJA77", nome: "Dono Vender", base }, info);
  const { email, get, post, cabecalho } = api;
  const loja = ((await get("/lojas")) as { id: string }[])[0].id;
  const tabela = ((await get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const produto = (await post("/produtos", { nome: "Sabão Vender 1 kg", custo: "5,00", precos: [{ tabela_id: tabela, valor: "9,00" }], lojas: [{ loja_id: loja, atual: "50" }] })).id as string;
  await post("/clientes", { tipo_pessoa: "PF", nome: "Mercado Épsilon E2E", documento: "52998224725" });
  const inativo = (await post("/produtos", { nome: "Sabão Inativo 1 kg", ativo: false, lojas: [{ loja_id: loja, atual: "5" }] })).id as string;
  const comVariacoes = (await post("/produtos", { nome: "Sabão Variado 1 kg", possui_variacoes: true, lojas: [{ loja_id: loja }], variacoes: [{ variacao: "Coco", valor: "9,00", estoque: [{ loja_id: loja, atual: "5" }] }] })).id as string;

  await entrar(page, email, { exato: true, titulo: "Dono" });
  await adicionarAoPedido(page, "Sabão Vender 1 kg");
  await page.goto("/campo/pedido?passo=cliente");
  await escolherClienteCelular(page, "Mercado Épsilon E2E");

  await page.goto(`/itens/produtos/${produto}`);
  await expect(page.getByTestId("produto-ficha-celular")).toBeVisible();
  await expect(page.getByTestId("resumo-produto-cliente")).toHaveText("O item entra no pedido em andamento de Mercado Épsilon E2E.");
  const vp = page.viewportSize()!;
  for (const tema of ["light", "dark"] as const) {
    await aplicarTema(page, tema);
    for (const width of [390, 360]) {
      await page.setViewportSize({ width, height: vp.height });
      await verificaLayout(page, { minimo: 44 });
      await page.screenshot({ path: `test-results/telas/loja77-${info.project.name}-ficha-vender-${width}-${tema}.png` });
    }
    await page.setViewportSize(vp);
  }
  await aplicarTema(page, "light");
  await page.getByTestId("resumo-produto-vender").click();
  await expect(page).toHaveURL(/\/campo$/);
  await expect(page.getByRole("dialog", { name: /Sabão Vender/ })).toBeVisible();

  // produto inativo e produto com variações: a ficha não oferece «Vender»
  for (const [outro, nome] of [[inativo, "Sabão Inativo"], [comVariacoes, "Sabão Variado"]]) {
    await page.goto(`/itens/produtos/${outro}`);
    await expect(page.getByTestId("produto-ficha-celular")).toContainText(nome);
    await expect(page.getByTestId("resumo-produto-vender")).toHaveCount(0);
  }

  // acesso de suporte (só consulta), com a mesma pessoa e as mesmas permissões: nem a ficha nem o resumo da lista oferecem «Vender»
  const aba = await contextoDoPerfil(browser, info);
  const sup = await aba.newPage();
  const token = cabecalho.Authorization.replace("Bearer ", "");
  await sup.addInitScript((t) => sessionStorage.setItem("nitrous.suporte", JSON.stringify({ token: t, fim: Date.now() + 600_000 })), token); // data-real: o prazo da aba de suporte é contado no relógio do aparelho
  await sup.goto(new URL(`/itens/produtos/${produto}`, page.url()).href);
  // a aba nasce sem cookie: a ficha só abre pelo token da marca de suporte, ou seja, em modo de suporte
  await expect(sup.getByTestId("produto-ficha-celular")).toContainText("Sabão Vender");
  await expect(sup.getByTestId("resumo-produto-vender")).toHaveCount(0);
  await sup.goto(new URL("/itens/produtos", page.url()).href);
  await sup.getByTestId("busca-lista").fill("Sabão");
  await sup.getByTestId("produto-lista-item").filter({ hasText: "Sabão Vender" }).getByText("Sabão Vender 1 kg").click();
  await expect(sup.getByTestId("resumo-produto")).toBeVisible();
  await expect(sup.getByTestId("resumo-produto-vender")).toHaveCount(0);
  await aba.close();
});

test("ficha do produto no celular oculta custo e margem sem permissão", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { celular } = perfil(info);
  if (!celular) return;
  const api = await empresaPorApi(request, { prefixo: "cel09aperm", empresa: "Perm CEL09A", nome: "Dono Perm", base }, info);
  const { get, post } = api;
  const loja = ((await get("/lojas")) as { id: string }[])[0].id;
  const un = ((await get("/unidades")) as { id: string }[])[0].id;
  const prod = await post("/produtos", { nome: "Café Sigilo 500 g", unidade_id: un, custo: "12,34", lojas: [{ loja_id: loja, atual: "10" }] });

  // Cria grupo só com itens.produtos.ver (sem relatorios.custos.ver e sem itens.produtos.editar)
  const grupo = await post("/grupos-acesso", { nome: "Consulta Produtos", permissoes: ["itens.produtos.ver"] });
  const emailVend = `consulta.${info.project.name}.${Date.now()}@nitrous.test`;
  await post("/funcionarios", { nome: "Operador Consulta", email: emailVend, lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: "SenhaForte!123" } });

  await entrar(page, emailVend, { exato: true, senha: "SenhaForte!123", aguardarSaida: true });
  await page.goto(`/itens/produtos/${prod.id}`);
  await expect(page.getByTestId("produto-ficha-celular")).toBeVisible();
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Café Sigilo");
  await expect(page.getByRole("alert")).toHaveCount(0);
  await expect(page.getByTestId("ficha-margem")).toHaveCount(0);
  await expect(page.getByTestId("resumo-produto-vender")).toHaveCount(0); // sem a permissão do app do vendedor, a ficha não oferece
  await page.locator("summary", { hasText: "Preços e tabelas" }).click();
  await expect(page.getByText("Custo final")).toHaveCount(0);
  await expect(page.getByText("12,34")).toHaveCount(0);

  // sem a permissão do app do vendedor o resumo não oferece «Vender»
  await page.goto("/itens/produtos");
  await page.getByTestId("busca-lista").fill("Café Sigilo");
  await page.getByTestId("produto-lista-item").filter({ hasText: "Café Sigilo" }).getByText("Café Sigilo 500 g").click();
  await expect(page.getByTestId("resumo-produto")).toBeVisible();
  await expect(page.getByTestId("resumo-produto-vender")).toHaveCount(0);
});

test("o resumo mostra o preço da tabela da loja em todas as entradas e girar o aparelho não descarta filtro, busca nem foto", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  if (!perfil(info).celular) return;
  const api = await empresaPorApi(request, { prefixo: "cel09atab", empresa: "Tabela CEL09A", nome: "Dono Tabela", base }, info);
  const { email, get, post, cabecalho } = api;
  const matriz = ((await get("/lojas")) as { id: string }[])[0].id;
  const norte = (await post("/lojas", { nome: "Zona Norte" })).id as string;
  const padrao = ((await get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  // tabela de preço própria da matriz: uma loja só, por regras, com a regra geral de 0% na menor prioridade
  const daLoja = (await post("/tabelas-preco", { nome: "Preço da matriz", lucro_pct: "0", forma_utilizacao: "regras", lojas: [matriz] })).id as string;
  await post(`/tabelas-preco/${daLoja}/regras`, { escopo: "geral", tipo_ajuste: "percentual", valor: "0", prioridade: -1000 });
  const estoque = (naMatriz: string, naNorte: string) => [{ loja_id: matriz, atual: naMatriz }, { loja_id: norte, atual: naNorte }];
  const refil = await post("/produtos", {
    nome: "Refil Teste 1 L",
    custo: "5,00",
    possui_variacoes: true,
    precos: [{ tabela_id: padrao, valor: "10,00" }, { tabela_id: daLoja, valor: "12,00" }],
    lojas: estoque("0", "0"),
    variacoes: [
      { variacao: "Uva", codigo: "30001", codigo_barras: "7896098900024", valor: "10,00", estoque: estoque("8", "3") },
      { variacao: "Pera", codigo: "30002", valor: "10,50", estoque: estoque("6", "2") },
    ],
  });
  const pera = (refil.variacoes as { id: string; variacao: string }[]).find((v) => v.variacao === "Pera")!.id;
  await post("/tabelas-preco/ajustar", { tabela_id: daLoja, base: "valor_atual", percentual: "10", ids: [pera] });
  const foto = await request.post(`${base}/v1/produtos/${refil.id}/fotos`, { headers: cabecalho, multipart: { arquivo: { name: "refil.png", mimeType: "image/png", buffer: PNG } } });
  expect(foto.ok(), await foto.text()).toBeTruthy();

  await entrar(page, email, { exato: true, titulo: "Dono" });
  await page.goto("/itens/produtos");
  const resumo = page.getByTestId("resumo-produto");
  const numeros = resumo.locator(".cel-rp-nums");
  const fechar = () => page.getByRole("button", { name: "Fechar", exact: true }).click();
  const conferirResumo = async () => {
    // «Estoque em outras lojas» só aparece com o cadastro lido: era a resposta dele que trocava o preço da loja
    await expect(resumo).toContainText("Zona Norte");
    await expect(numeros).toContainText("12,00");
    await resumo.getByTestId("resumo-produto-variacao").filter({ hasText: "Pera" }).click();
    await expect(numeros).toContainText("13,20");
    await expect(numeros).not.toContainText("10,50");
    await resumo.getByTestId("resumo-produto-variacao").filter({ hasText: "Uva" }).click();
    await expect(numeros).toContainText("12,00");
    await fechar();
    await expect(resumo).toHaveCount(0);
  };

  // visão por grupo
  await page.getByTestId("produto-grupo-item").filter({ hasText: "Refil Teste" }).getByRole("button", { name: /Expandir variações de Refil Teste/ }).first().click();
  const linhaUva = page.getByTestId("produto-variacao-item").filter({ hasText: "Uva" });
  await expect(linhaUva).toContainText("12,00");
  await linhaUva.getByText("Uva", { exact: true }).click();
  await conferirResumo();

  // visão em lista
  await page.getByRole("button", { name: "Exibir em lista" }).click();
  const linha = page.getByTestId("produto-lista-item").filter({ hasText: "Refil Teste" });
  await expect(linha).toContainText("12,00");
  await linha.getByText("Refil Teste 1 L").click();
  // aberto pela linha do produto, o resumo fala do produto: preço e estoque da linha, saldo das variações somado por loja
  await expect(resumo).toContainText("Zona Norte");
  await expect(resumo.locator('[data-testid="resumo-produto-variacao"][aria-pressed="true"]')).toHaveCount(0);
  await expect(numeros).toContainText("12,00");
  await expect(numeros.locator(".fim dd")).toContainText("14");
  await expect(resumo.locator(".cel-rp-lojas li").filter({ hasText: "Zona Norte" })).toContainText("5");
  await conferirResumo();

  // busca
  await page.getByTestId("busca-lista").fill("Refil");
  await expect(page.getByRole("button", { name: "Limpar filtros" })).toBeVisible();
  await linha.getByText("Refil Teste 1 L").click();
  await conferirResumo();

  // leitor de código
  await page.getByRole("button", { name: "Ler código de barras" }).click();
  await page.getByLabel("Digitar o código").fill("7896098900024");
  await page.getByRole("button", { name: "Buscar código" }).click();
  await conferirResumo();

  // girar o aparelho (vista do tablet) e voltar: filtro, busca e foto aberta continuam
  const emPe = page.viewportSize()!;
  // a vista do tablet começa em 768 px: o perfil de 360×740 deitado ainda seria celular
  const deitado = { width: Math.max(emPe.height, 844), height: emPe.width };
  await page.getByRole("button", { name: /^Filtros/ }).click();
  const filtros = page.getByRole("dialog", { name: "Filtrar produtos" });
  await filtros.getByLabel("Loja", { exact: true }).selectOption({ label: "Zona Norte" });
  await filtros.getByRole("button", { name: "Aplicar filtros", exact: true }).click();
  const escopo = page.getByTestId("produtos-escopo-estoque");
  await expect(escopo).toHaveText("Estoque na loja Zona Norte");
  const visor = page.getByTestId("visor-foto");
  await linha.getByRole("button", { name: /Ampliar a foto de Refil/ }).click();
  await expect(visor).toBeVisible();
  await page.setViewportSize(deitado);
  await expect(page.getByTestId("produtos-celular")).toHaveCount(0);
  await expect(visor).toBeVisible();
  await expect(page.getByTestId("busca-lista")).toHaveValue("Refil");
  await page.setViewportSize(emPe);
  await expect(page.getByTestId("produtos-celular")).toBeVisible();
  await visor.getByTestId("visor-foto-fechar").click();
  await expect(visor).toHaveCount(0);
  await expect(page.getByTestId("busca-lista")).toHaveValue("Refil");
  await expect(escopo).toHaveText("Estoque na loja Zona Norte");

  // com o resumo e a foto dele abertos, o giro mantém os dois, e a foto continua por cima na volta
  await linha.getByText("Refil Teste 1 L").click();
  await resumo.getByTestId("resumo-produto-variacao").filter({ hasText: "Pera" }).click();
  await resumo.getByTestId("resumo-produto-foto").click();
  await expect(visor).toBeVisible();
  await page.setViewportSize(deitado);
  await expect(page.getByTestId("produtos-celular")).toHaveCount(0);
  await expect(visor).toBeVisible();
  await page.setViewportSize(emPe);
  await expect(page.getByTestId("produtos-celular")).toBeVisible();
  await visor.getByTestId("visor-foto-fechar").click();
  await expect(visor).toHaveCount(0);
  await expect(resumo).toContainText("30002");
});

test("o resumo do catálogo do vendedor mostra a promoção e o estoque da linha", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  if (!perfil(info).celular) return;
  const api = await empresaPorApi(request, { prefixo: "cel09apromo", empresa: "Promo CEL09A", nome: "Dono Promo", base }, info);
  const { email, get, post } = api;
  const loja = ((await get("/lojas")) as { id: string }[])[0].id;
  const tabela = ((await get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const estoque = (atual: string) => [{ loja_id: loja, atual }];
  const suco = await post("/produtos", {
    nome: "Suco Promo 1 L",
    custo: "5,00",
    possui_variacoes: true,
    precos: [{ tabela_id: tabela, valor: "10,00" }],
    lojas: estoque("0"),
    variacoes: [
      { variacao: "Caju", valor: "10,00", estoque: estoque("5") },
      { variacao: "Manga", valor: "10,00", estoque: estoque("0") },
    ],
  });
  await post("/promocoes", { nome: "Semana do Suco", tipo: "percentual", escopo: "item", valor: "20", prioridade: 1, alvos: [{ item_id: suco.id }] });

  await entrar(page, email, { exato: true, titulo: "Dono" });
  await page.goto("/campo");
  await page.getByRole("button", { name: "Selecionar variação de Suco Promo 1 L" }).click();
  const caju = page.getByTestId("campo-variacao").filter({ hasText: "Caju" });
  await expect(caju).toContainText(/R\$\s*8,00/);
  await caju.getByText("Caju", { exact: true }).click();
  const resumo = page.getByTestId("resumo-produto");
  const numeros = resumo.locator(".cel-rp-nums");
  await expect(numeros).toContainText(/R\$\s*8,00/);
  await expect(numeros.getByTestId("campo-preco-de")).toContainText("10,00");
  await expect(numeros.getByTestId("campo-promo")).toContainText("Semana do Suco");
  await resumo.getByTestId("resumo-produto-variacao").filter({ hasText: "Manga" }).click();
  await expect(numeros).toContainText(/R\$\s*8,00/);
  // o mesmo texto da linha, que no catálogo é «Sem estoque»
  await expect(numeros).toContainText("Sem estoque");
});
