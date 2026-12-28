import { expect, test } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral, verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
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
  await expect(visor.getByTestId("visor-foto-conta")).toContainText("Foto 1 de 2");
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
  await aplicarTema(page, "light");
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
  await page.locator("summary", { hasText: "Preços e tabelas" }).click();
  await expect(page.getByText("Custo final")).toHaveCount(0);
  await expect(page.getByText("12,34")).toHaveCount(0);
});
