// api:ok TEST-56: a empresa cliente é cadastrada por token só para receber a origem
import { mkdirSync } from "node:fs";
import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { cadastrar, conferirLayout, criarDono, entrarNoConsole, irPara } from "./helpers/console";
import { aplicarTema, capturaInteira, semRolagemLateral } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

// CD-40: vendas do Nitrous. Interessados e origem são de verdade; a chave do cadastro público é simulada no navegador, porque fechar o
// cadastro de verdade derrubaria os outros roteiros da mesma rodada.

const LISTA = /\/v1\/plataforma\/vendas\/interessados\?/;
const LONGO = "Comércio de Materiais de Construção e Acabamentos Irmãos Albuquerque de Teste Ltda";
const run = Date.now().toString(36);

async function abrirTela(page: Page, request: Parameters<typeof criarDono>[1], info: TestInfo) {
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  await irPara(page, /^Vendas do Nitrous$/);
  await expect(page.getByRole("heading", { level: 1, name: "Vendas do Nitrous" })).toBeVisible();
}

// a tabela cabe no cartão: nenhuma coluna nem botão fica escondido à direita
const semColunaCortada = async (page: Page) => expect(await page.locator(".tw").evaluate((e) => e.scrollWidth - e.clientWidth), "coluna cortada").toBeLessThanOrEqual(1);

// imagens para conferência (o espelho guarda test-results/telas), claro e escuro
async function fotos(page: Page, nome: string) {
  mkdirSync("test-results/telas", { recursive: true });
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await page.evaluate(() => Promise.all(document.getAnimations().filter((a) => a instanceof CSSTransition).map((a) => a.finished.catch(() => undefined))));
    await capturaInteira(page, `test-results/telas/cd40-${page.viewportSize()!.width}-${nome}-${tema}.png`);
  }
  await aplicarTema(page, "light");
}

test("cadastra o interessado, registra a proposta e exclui o cadastro com motivo", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  await abrirTela(page, request, info);
  const nome = `Interessado ${info.project.name} ${run}`;
  await page.getByRole("button", { name: "Cadastrar interessado" }).click();
  const m = page.getByRole("dialog", { name: "Cadastrar interessado" });
  await m.getByRole("button", { name: "Salvar cadastro" }).click();
  await expect(m.getByText("Informe o nome do interessado.")).toBeVisible();
  await m.getByLabel("Nome da empresa ou da pessoa").fill(nome);
  await m.getByLabel("E-mail").fill(`interessado.${info.project.name}.${run}@nitrous.test`);
  await m.getByLabel("Estágio da negociação").selectOption("proposta");
  // a origem não vem preenchida: sem escolher, o cadastro não é salvo
  await m.getByRole("button", { name: "Salvar cadastro" }).click();
  await expect(m.getByText("Selecione como conheceu o Nitrous.")).toBeVisible();
  await m.getByLabel("Como conheceu o Nitrous").selectOption("evento");
  await m.getByLabel("Valor mensal proposto (R$)").fill("199,90");
  await m.getByRole("button", { name: "Salvar cadastro" }).click();
  await expect(page.getByText("Cadastro salvo", { exact: true })).toBeVisible();
  await expect(m).toBeHidden();

  await page.getByRole("searchbox", { name: "Buscar interessado" }).fill(nome);
  const abrir = page.getByRole("button", { name: `Abrir cadastro de ${nome}` });
  const linha = page.getByRole("row").filter({ has: abrir });
  await expect(linha).toContainText("Proposta apresentada");
  await expect(linha).toContainText("199,90");
  await abrir.click();
  const ficha = page.getByRole("dialog", { name: "Cadastro do interessado" });
  await ficha.getByRole("button", { name: "Excluir cadastro" }).click();
  const excluir = page.getByRole("dialog", { name: "Excluir o cadastro" });
  await excluir.getByRole("button", { name: "Excluir cadastro" }).click();
  await expect(excluir.getByText("Selecione o motivo da exclusão.")).toBeVisible();
  await excluir.getByLabel("Motivo da exclusão").selectOption("pedido_do_interessado");
  await excluir.getByRole("button", { name: "Excluir cadastro" }).click();
  await expect(page.getByText("Cadastro excluído", { exact: true })).toBeVisible();
  await expect(page.getByText("Nenhum interessado encontrado")).toBeVisible();
});

test("informa a origem de um cliente e pergunta antes de descartar a ficha", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const empresa = `Cliente Origem ${info.project.name} ${run}`;
  await cadastrar(request, empresa, `origem.${info.project.name}.${run}@nitrous.test`);
  await abrirTela(page, request, info);
  await page.getByRole("button", { name: "Origem dos clientes" }).click();
  await page.getByRole("searchbox", { name: "Buscar empresa" }).fill(empresa);
  await page.getByRole("button", { name: `Informar a origem de ${empresa}` }).click();
  const m = page.getByRole("dialog", { name: "Informar a origem do cliente" });
  await m.getByLabel("Como conheceu o Nitrous").selectOption("indicacao");
  await m.getByLabel("Indicação de outra pessoa (opcional)").fill("Contador da loja");
  await m.getByRole("button", { name: "Cancelar" }).click();
  await expect(m.getByRole("alertdialog", { name: "Descartar o que foi preenchido?" })).toBeVisible();
  await m.getByRole("button", { name: "Continuar preenchendo" }).click();
  await m.getByRole("button", { name: "Salvar cadastro" }).click();
  await expect(page.getByText("Cadastro salvo", { exact: true })).toBeVisible();
  const linha = page.getByRole("row").filter({ has: page.getByRole("button", { name: `Alterar a origem de ${empresa}` }) });
  await expect(linha).toContainText("Indicação de Contador da loja");
  await expect(page).toHaveURL(/#vendas\?aba=origens/);
});

test("fecha o cadastro público com motivo e respeita o fechamento do servidor", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  let estado = { aberto: true, servidor_permite: true, chave_do_console: true };
  const pedidos: unknown[] = [];
  await page.route((u) => u.pathname === "/v1/plataforma/cadastro-publico", (rota) => {
    if (rota.request().method() === "PUT") {
      pedidos.push(rota.request().postDataJSON());
      estado = { aberto: false, servidor_permite: true, chave_do_console: false };
    }
    return rota.fulfill({ json: estado });
  });
  await abrirTela(page, request, info);
  await page.getByRole("button", { name: "Fechar cadastro público" }).click();
  const m = page.getByRole("dialog", { name: "Fechar o cadastro público" });
  await m.getByLabel(/Motivo/).fill("pausa nas contratações");
  await m.getByRole("button", { name: "Fechar cadastro público" }).click();
  await expect(page.getByText("Cadastro público fechado", { exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Abrir cadastro público" })).toBeEnabled();
  expect(pedidos).toEqual([{ aberto: false, motivo: "pausa nas contratações" }]);

  estado = { aberto: false, servidor_permite: false, chave_do_console: true };
  await page.reload();
  await expect(page.getByText("A configuração do servidor mantém o cadastro fechado.", { exact: false })).toBeVisible();
  await expect(page.getByRole("button", { name: "Fechar cadastro público" })).toBeDisabled();
});

test("nomes e e-mails longos cabem na lista de interessados", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const item = (n: number, nome: string, extra: Record<string, unknown>) => ({
    id: `0f8fad5b-d9cb-469f-a165-70867728950${n}`, nome, contato: "", telefone: "", email: "", origem: "site", estagio: "novo", observacao: "", indicado_por: "",
    criado_em: "2026-12-01T12:00:00Z", atualizado_em: "2026-12-01T12:00:00Z", ...extra,
  });
  await page.route(LISTA, (rota) => rota.fulfill({
    json: {
      items: [
        item(1, LONGO, { email: "um.endereco.de.email.muito.comprido.sem.pontos.de.quebra@empresa-com-nome-enorme.nitrous.test", telefone: "(00) 00000-0000", estagio: "proposta", valor_proposta: "9999999.99", origem: "indicacao", indicado_por: LONGO, proximo_contato: "2031-03-12" }),
        item(2, "Z", { estagio: "perdido" }),
        item(3, "semespacoalgumnonomedaempresadetestemuitocomprida", { estagio: "fechado", empresa_nome: LONGO }),
      ],
      total: 60, page: 1, per_page: 25, contagem: { abertos: 1234, proposta: 1, fechados: 1, indicados: 1 },
    },
  }));
  await abrirTela(page, request, info);
  await expect(page.getByText(LONGO).first()).toBeVisible();
  await expect(page.getByText("Página 1 de 3")).toBeVisible();
  await semColunaCortada(page);
  await conferirLayout(page, info, "vendas");
  await semRolagemLateral(page, { mensagem: "vendas com dados extremos", tolerancia: 1 });
  await fotos(page, "interessados");
  // larguras de computador pedidas pelo projeto; os perfis de toque já usam a própria largura
  if (!info.project.use.hasTouch) {
    const janela = page.viewportSize()!;
    for (const width of [1920, 1366]) {
      await page.setViewportSize({ width, height: janela.height });
      await semRolagemLateral(page, { mensagem: `vendas em ${width}px`, tolerancia: 1 });
      await semColunaCortada(page);
      await fotos(page, "interessados-pc");
    }
    await page.setViewportSize(janela);
  }
  await page.getByRole("button", { name: "Cadastrar interessado" }).click();
  const m = page.getByRole("dialog", { name: "Cadastrar interessado" });
  await expect(m).toBeVisible();
  await conferirLayout(page, info, "vendas-ficha");
  await fotos(page, "ficha");
  await m.getByRole("button", { name: "Cancelar" }).click();
  await expect(m).toBeHidden();
  await expect(page.getByRole("dialog")).toHaveCount(0);
});
