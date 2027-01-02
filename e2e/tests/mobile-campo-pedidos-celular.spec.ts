import { expect, test, type APIRequestContext, type Page, type TestInfo } from "@playwright/test";
import { DIA_FISCAL, MEIO_DIA_FISCAL } from "./datas";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { emailUnico, entrar, SENHA } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral, verificaLayout } from "./helpers/layout";
import { cartaoRascunho, montarPedido, salvarDaRevisao } from "./helpers/pedido-passos";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// CEL-76: «Pedidos» do vendedor no celular. Cada teste cria a própria empresa: uma falha não esconde as outras.

const CLIENTE = "Mercado Alfa E2E";
const PRODUTO = "Arroz Pedidos E2E";

async function preparar(page: Page, request: APIRequestContext, info: TestInfo, prefixo: string, preco = "10.00") {
  const api = await empresaPorApi(request, { prefixo, empresa: `Pedidos ${prefixo}`, nome: "Dono Pedidos", base }, info);
  const loja = ((await api.get("/lojas")) as { id: string }[])[0].id;
  const tabela = ((await api.get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  await api.post("/produtos", { nome: PRODUTO, custo: "6,00", precos: [{ tabela_id: tabela, valor: preco }], lojas: [{ loja_id: loja, atual: "500" }] });
  await api.post("/clientes", { tipo_pessoa: "PF", nome: CLIENTE, documento: "52998224725" });
  const grupo = ((await api.get("/grupos-acesso")) as { id: string; nome: string }[]).find((g) => g.nome === "Vendedor")!.id;
  const vendedor = emailUnico(`${prefixo}v`, info);
  await api.post("/funcionarios", { nome: "Paula Pedidos", email: vendedor, lojas: [loja], acesso: { permitir: true, grupo_id: grupo, senha: SENHA } });
  await entrar(page, vendedor, { aguardarSaida: true });
}

async function guardarUm(page: Page) {
  await montarPedido(page, CLIENTE, PRODUTO);
  await salvarDaRevisao(page);
  await expect(page).toHaveURL(/\/campo\/rascunhos$/);
  await expect(cartaoRascunho(page, CLIENTE)).toBeVisible();
}

const busca = (page: Page) => page.getByRole("searchbox", { name: "Buscar cliente" });
const filtroDosGuardados = (page: Page, nome: string) => page.getByRole("group", { name: "Filtros dos rascunhos" }).getByRole("button", { name: nome, exact: true });

test("as ações dos guardados continuam na tela com a busca sem resultado", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "CEL-76: vista exclusiva do celular");
  test.setTimeout(TEMPO.fluxoLongo);
  await preparar(page, request, info, "cel76a");
  await guardarUm(page);
  await busca(page).fill("nenhum cliente com este nome");
  await expect(cartaoRascunho(page, CLIENTE)).toHaveCount(0);
  await expect(page.getByTestId("campo-resumo-prontos")).toContainText("1 pronto");
});

test("enviado o último guardado com o filtro «Prontos», o pedido aparece entre os enviados", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "CEL-76: vista exclusiva do celular");
  test.setTimeout(TEMPO.fluxoLongo);
  await preparar(page, request, info, "cel76b");
  await guardarUm(page);
  await page.getByTestId("campo-rascunho-filtros").click();
  await filtroDosGuardados(page, "Prontos").click();
  await cartaoRascunho(page, CLIENTE).getByTestId("campo-rascunho-enviar").click();
  await expect(page.getByTestId("campo-no-sistema").filter({ hasText: CLIENTE })).toHaveCount(1);
  await expect(page.getByTestId("campo-rascunho-sem-resultado")).toHaveCount(0);
});

test("o pedido enviado à noite fica no dia de hoje, sem a consulta do sistema", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "CEL-76: vista exclusiva do celular");
  test.setTimeout(TEMPO.fluxoLongo);
  // 22 h 30 em Brasília já é o dia seguinte em UTC
  await page.clock.setFixedTime(`${DIA_FISCAL}T22:30:00-03:00`);
  await page.route(/\/v1\/orcamentos\?/, (rota) => rota.abort("failed"));
  await preparar(page, request, info, "cel76c");
  await guardarUm(page);
  await cartaoRascunho(page, CLIENTE).getByTestId("campo-rascunho-enviar").click();
  await expect(page.getByRole("list", { name: "Pedidos no sistema: Hoje" }).getByTestId("campo-no-sistema")).toContainText(CLIENTE);
});

test("em aprovação, busca nos enviados, total e troca de vista mantendo filtro e seleção", async ({ page, request }, info) => {
  test.skip(!perfil(info).celular, "CEL-76: vista exclusiva do celular");
  test.setTimeout(TEMPO.fluxoLongo);
  await page.clock.setFixedTime(MEIO_DIA_FISCAL);
  const item = (n: number, nome: string, aguardando: boolean) => ({
    id: `00000000-0000-4000-8000-00000000000${n}`,
    numero_orcamento: n,
    cliente_nome: nome,
    total: "100.00",
    data: DIA_FISCAL,
    situacao: { nome: "Em aberto" },
    aguardando_aprovacao: aguardando,
  });
  await page.route(/\/v1\/orcamentos\?/, (rota) => rota.fulfill({ json: { items: [item(1, "Padaria Beta", true), item(2, "Oficina Gama", false)], total: 2, page: 1, per_page: 30 } }));
  // preço de sete dígitos: o valor não pode ser cortado a 360 px com «Aguardando conexão» ao lado
  await preparar(page, request, info, "cel76d", "1234567.89");
  await guardarUm(page);

  const enviados = page.getByTestId("campo-no-sistema");
  await expect(enviados).toHaveCount(2);
  await expect(page.getByTestId("campo-total-sistema")).toHaveText("2 pedidos no sistema");
  await expect(page.getByTestId("campo-copia-cliente").first()).toContainText("Cópia");
  await page.getByRole("button", { name: /^Em aprovação/ }).click();
  await expect(enviados).toHaveCount(1);
  await expect(enviados).toContainText("Padaria Beta");
  await page.getByRole("button", { name: "Todos", exact: true }).click();
  await busca(page).fill("gama");
  await expect(enviados).toHaveCount(1);
  await expect(enviados).toContainText("Oficina Gama");
  await busca(page).fill("");

  const filtros = page.getByTestId("campo-rascunho-filtros");
  await expect(filtros).toHaveAttribute("aria-expanded", "false");
  await filtros.click();
  await expect(filtros).toHaveAttribute("aria-expanded", "true");
  await filtroDosGuardados(page, "Prontos").click();
  await page.getByTestId("campo-selecionar").click();
  await page.getByRole("checkbox", { name: `Selecionar rascunho de ${CLIENTE}` }).check();
  await expect(page.getByTestId("campo-selecao")).toContainText("1 selecionado");

  const emPe = page.viewportSize()!;
  await page.setViewportSize({ width: 844, height: 390 });
  await expect(page.getByRole("button", { name: "Prontos", exact: true })).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByTestId("campo-selecao")).toContainText("1 selecionado");
  await page.setViewportSize(emPe);
  await expect(page.getByTestId("campo-selecao")).toContainText("1 selecionado");
  await page.getByTestId("campo-selecionar").click();

  await page.context().setOffline(true);
  await page.setViewportSize({ width: 360, height: 740 });
  const linha = cartaoRascunho(page, CLIENTE);
  await expect(linha.getByTestId("campo-rascunho-enviar")).toHaveText("Aguardando conexão");
  expect(await linha.locator(".cel-linha-alvo").evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThanOrEqual(0);
  for (const tema of ["light", "dark"] as const) {
    await aplicarTema(page, tema);
    await verificaLayout(page);
    await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });
    await page.screenshot({ path: `test-results/telas/cel76-${info.project.name}-pedidos-360-${tema}.png`, fullPage: true });
    await page.setViewportSize({ width: 390, height: 844 });
    await page.screenshot({ path: `test-results/telas/cel76-${info.project.name}-pedidos-390-${tema}.png`, fullPage: true });
    await page.setViewportSize({ width: 360, height: 740 });
  }
});
