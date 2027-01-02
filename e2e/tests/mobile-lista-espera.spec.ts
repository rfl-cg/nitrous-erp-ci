import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test, type APIRequestContext, type TestInfo } from "@playwright/test";
import { continuar, escolherCliente } from "./helpers/pedido-passos";
import { semRolagemLateralTolerante } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { entrar } from "./helpers/empresa";
import { caixaBusca, campoBusca, escolherOpcaoToque } from "./helpers/campos";
import { hoje as hojeBR } from "./datas";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// EST-08: lista de espera do produto («avisar quando chegar»). O vendedor anota o cliente na ficha do produto, a lista aparece em
// Estoque › Lista de espera e, quando o saldo da loja cobre a quantidade, o motor de tempo grava o aviso no sino e a tarefa na Agenda.
// Roda no computador e em todos os perfis de toque (celular, celular pequeno, tablet): sem rolagem lateral e com alvos de toque de 44 px.

type Ctx = Awaited<ReturnType<typeof empresaPorApi>> & { loja: string; unidade: string };

async function empresa(request: APIRequestContext, nome: string, prefixo: string, info: Pick<TestInfo, "project">): Promise<Ctx> {
  const api = await empresaPorApi(request, { prefixo, empresa: nome, nome: "Dona Espera", base }, info);
  const lojas = await api.get("/lojas");
  const unidades = await api.get("/unidades");
  return { ...api, loja: lojas[0].id, unidade: unidades[0].id };
}

async function produtoSemSaldo(c: Ctx, nome: string): Promise<string> {
  return (await c.post("/produtos", { nome, unidade_id: c.unidade, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: c.loja, minimo: "0", maximo: "100", atual: "0" }] })).id as string;
}

async function cliente(c: Ctx, nome: string): Promise<string> {
  return (await c.post("/clientes", { tipo_pessoa: "PF", nome })).id as string;
}


test("lista de espera: anotar na ficha, ver na lista, avisar quando o saldo chega e marcar «Registrar aviso»", async ({ page, request }, info) => {
  const { toque, celular } = perfil(info); // o tablet de 1024 px não é isMobile, mas a interface é de toque
  test.setTimeout(TEMPO.fluxoLongo);
  const c = await empresa(request, "Espera E2E", "espera", info);
  const email = c.email;
  const produto = await produtoSemSaldo(c, "Furadeira de Bancada");
  await cliente(c, "Maria da Espera");
  await entrar(page, email, { exato: true, titulo: "Dona" });

  // anota pela ficha do produto
  await page.goto(`/itens/produtos/${produto}`);
  if (celular) {
    await page.getByRole("button", { name: "Mais ações", exact: true }).click();
    await page.getByRole("button", { name: "Avisar na chegada do produto", exact: true }).click();
  } else {
    await page.getByTestId("ficha-espera").click();
  }
  const modal = page.getByRole("dialog", { name: "Avisar na chegada do produto" });
  await expect(modal).toBeVisible();
  if (toque) await campoBusca(page, toque, "Cliente", modal).click();
  await caixaBusca(page, toque, "Cliente", modal).fill("Maria"); // no toque a folha da busca também se chama «Cliente»
  await page.getByRole("option", { name: /Maria da Espera/ }).first().click();
  await expect(modal.getByTestId("espera-cliente")).toHaveValue("Maria da Espera");
  if (toque) {
    // campos de 16 px no toque (o navegador não dá zoom ao focar)
    for (const id of ["espera-quantidade", "espera-obs"]) expect(await modal.getByTestId(id).evaluate((el) => getComputedStyle(el).fontSize)).toBe("16px");
  }
  await modal.getByTestId("espera-quantidade").fill("2");
  await modal.getByTestId("espera-obs").fill("Prefere a azul");
  await modal.getByTestId("espera-salvar").click();
  await expect(modal).toBeHidden();

  // aparece na lista, como «Aguardando»
  await page.goto("/estoque/lista-espera");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Lista de espera");
  const linha = page.getByTestId("espera-linha");
  await expect(linha).toHaveCount(1);
  await expect(linha).toContainText("Maria da Espera");
  await expect(linha).toContainText("Furadeira de Bancada");
  await expect(linha).toContainText("Aguardando");
  await semRolagemLateralTolerante(page);
  if (toque) {
    const alvo = await page.getByTestId("espera-cancelar").boundingBox();
    expect(alvo?.height ?? 0).toBeGreaterThanOrEqual(43);
  }

  // o filtro por situação esconde e mostra
  if (perfil(info).celular) {
    await page.getByRole("button", { name: "Aviso pendente", exact: true }).click();
    await expect(page.getByText("Nenhum cliente na lista de espera")).toBeVisible();
    await page.getByRole("button", { name: "Todas", exact: true }).click();
  } else {
    await page.getByTestId("espera-filtro-status").selectOption("avisada");
    await expect(page.getByText("Nenhum cliente na lista de espera")).toBeVisible();
    await page.getByTestId("espera-filtro-status").selectOption("");
  }
  await expect(linha).toHaveCount(1);

  // entra saldo que cobre: o motor de tempo avisa (aviso no sino e tarefa na Agenda)
  await c.post("/ajustes-estoque", { tipo: "entrada", itens: [{ item_id: produto, quantidade: "3" }] });
  await expect
    .poll(async () => ((await c.get("/lista-espera?status=avisada")) as { total: number }).total, { timeout: 90_000, intervals: [1000, 2000, 5000] })
    .toBe(1);
  const sino = (await c.get("/notificacoes")) as { items: { aviso: string; titulo: string }[] };
  expect(sino.items.some((n) => n.aviso === "lista_espera_chegou" && n.titulo.includes("Furadeira de Bancada"))).toBe(true);
  const hoje = hojeBR();
  const agenda = (await c.get(`/agenda?de=${hoje}&ate=${hoje}`)) as { itens: { titulo: string }[] };
  expect(agenda.itens.some((i) => i.titulo.startsWith("Ligar para Maria da Espera"))).toBe(true);

  // «Registrar aviso»
  await page.reload();
  await expect(linha).toContainText("Aviso pendente");
  // D11: com os três botões a tabela passava da largura a 1920 px. A coluna de ações pode quebrar entre os botões:
  // na menor largura da tabela, ela fica mais estreita que os botões lado a lado (não depende do tamanho dos nomes)
  if (!perfil(info).celular) {
    const { coluna, botoes } = await page.locator(".espera-ac").first().evaluate((td) => {
      const tabela = td.closest("table")!;
      tabela.style.width = "min-content";
      const medida = { coluna: td.getBoundingClientRect().width, botoes: [...td.querySelectorAll(".btn")].reduce((soma, b) => soma + b.getBoundingClientRect().width, 0) };
      tabela.style.width = "";
      return medida;
    });
    expect(coluna).toBeLessThan(botoes);
  }
  await page.getByTestId("espera-avisei").click();
  await expect(linha).toContainText("Avisada");
  await expect(page.getByTestId("espera-avisei")).toHaveCount(0);
  await semRolagemLateralTolerante(page);
});

test("lista de espera: «Avisar quando chegar» na linha sem saldo do pedido, com o cliente já escolhido", async ({ page, request }, info) => {
  const { toque, celular } = perfil(info); // o tablet de 1024 px não é isMobile, mas a interface é de toque
  test.setTimeout(TEMPO.fluxo);
  const c = await empresa(request, "Espera Pedido E2E", "espera.pedido", info);
  const email = c.email;
  await produtoSemSaldo(c, "Serra Tico-Tico");
  await cliente(c, "João do Pedido");
  await entrar(page, email, { exato: true, titulo: "Dona" });

  await page.goto("/orcamentos/novo?completo=1");
  await escolherCliente(page, "João do Pedido");
  await continuar(page);
  const nomeBusca = "Buscar produto por nome, código ou leitor";
  await escolherOpcaoToque(page, toque, nomeBusca, "Serra Tico-Tico", /Serra Tico-Tico/);
  await page.getByLabel("Quantidade de Serra Tico-Tico", { exact: true }).fill("2");

  // a linha passa do saldo (zero): oferece a espera, com o alvo de toque de 44 px
  const botao = page.getByTestId("linha-espera");
  await expect(botao).toBeVisible();
  if (toque) expect((await botao.boundingBox())?.height ?? 0).toBeGreaterThanOrEqual(43);
  await botao.click();
  const modal = page.getByRole("dialog", { name: "Avisar na chegada do produto" });
  await expect(modal.getByTestId("espera-cliente")).toHaveValue("João do Pedido");
  await expect(modal.getByTestId("espera-quantidade")).toHaveValue("2");
  if (toque) expect(await modal.getByTestId("espera-quantidade").evaluate((el) => getComputedStyle(el).fontSize)).toBe("16px");
  await modal.getByTestId("espera-salvar").click();
  await expect(modal).toBeHidden();

  const lista = (await c.get("/lista-espera")) as { total: number; items: { cliente_nome: string; item_nome: string; quantidade: string }[] };
  expect(lista.total).toBe(1);
  expect(lista.items[0]).toMatchObject({ cliente_nome: "João do Pedido", item_nome: "Serra Tico-Tico" });
  expect(Number(lista.items[0]!.quantidade)).toBe(2);
  await semRolagemLateralTolerante(page);
});
