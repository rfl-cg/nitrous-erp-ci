import { test, type APIRequestContext, type Page, type TestInfo } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { caixaBusca, campoBusca } from "./helpers/campos";
import { entrar } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// PROVA DE REVISÃO (não vai para o origin): só registra o que acontece, para o revisor ler no log.
const EAN = "7891000100103";
const nota = (...p: unknown[]) => console.log("PROVA", ...p);
const pausa = (page: import("@playwright/test").Page, ms: number) => page.evaluate((m) => new Promise((r) => setTimeout(r, m)), ms);

async function preparar(page: Page, request: APIRequestContext, info: TestInfo, prefixo: string) {
  const c = await empresaPorApi(request, { prefixo, empresa: "Loja da Prova", nome: "Revisora" }, info);
  const [loja] = await c.get("/lojas");
  const [unidade] = await c.get("/unidades");
  const produto = await c.post("/produtos", { nome: "Furadeira de Bancada", unidade_id: unidade.id, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: loja.id, minimo: "0", maximo: "100", atual: "50" }] });
  await c.post(`/produtos/${produto.id}/embalagens`, { nome: "Caixa com 12", sigla: "CX12", fator: "12", codigo_barras: EAN, uso: "ambos" });
  const cliente = await c.post("/clientes", { tipo_pessoa: "PF", nome: "Mercado Aurora" });
  await entrar(page, c.email, { aguardarSaida: true });
  return { ...c, produto, cliente };
}

const respiro = (page: Page) => pausa(page, 1500);
const avisos = (page: Page) => page.getByText(/não está mais disponível/).count();

test("prova: caixa lida pelo código vira recente que some com aviso falso", async ({ page, request }, info) => {
  const { toque } = perfil(info);
  test.setTimeout(TEMPO.fluxoLongo);
  await preparar(page, request, info, "prova.caixa");
  const rotulo = "Buscar produto por nome, código ou leitor";
  await page.goto("/estoque/ajustes/novo");
  await campoBusca(page, toque, rotulo).click();
  await caixaBusca(page, toque, rotulo).fill(EAN);
  await caixaBusca(page, toque, rotulo).press("Enter");
  await respiro(page);
  nota(info.project.name, "guardado:", await page.evaluate(() => JSON.stringify(Object.entries(localStorage).filter(([k]) => k.includes("recentes")))));
  await page.reload();
  await campoBusca(page, toque, rotulo).click();
  const recente = page.getByRole("option", { name: /Furadeira de Bancada/ }).first();
  await recente.waitFor();
  await recente.click();
  await respiro(page);
  nota(info.project.name, "aviso de indisponivel:", await avisos(page), "| guardado depois:", await page.evaluate(() => JSON.stringify(Object.entries(localStorage).filter(([k]) => k.includes("recentes")))));
});

test("prova: cliente excluído continua listado nos recentes", async ({ page, request }, info) => {
  const { toque } = perfil(info);
  test.setTimeout(TEMPO.fluxoLongo);
  const e = await preparar(page, request, info, "prova.excluido");
  const abrirEspera = async () => {
    await page.goto(`/itens/produtos/${e.produto.id}`);
    await page.getByTestId("ficha-espera").click();
    await campoBusca(page, toque, "Cliente", page.getByRole("dialog", { name: "Avisar quando chegar" })).click();
  };
  await abrirEspera();
  await caixaBusca(page, toque, "Cliente", page.getByRole("dialog", { name: "Avisar quando chegar" })).fill("Aurora");
  await page.getByRole("option", { name: /Mercado Aurora/ }).click();
  const r = await page.request.delete(`/v1/clientes/${e.cliente.id}`, { headers: e.cabecalho });
  nota(info.project.name, "exclusao:", r.status());
  await abrirEspera();
  await respiro(page);
  nota(info.project.name, "excluido ainda listado:", await page.getByRole("option", { name: /Mercado Aurora/ }).count());
});

test("prova: Ctrl K com nome de tela abre registro", async ({ page, request }, info) => {
  const { toque } = perfil(info);
  test.setTimeout(TEMPO.fluxoLongo);
  const e = await preparar(page, request, info, "prova.paleta");
  const conta = await contaBancaria(e);
  const forma = await formaDePagamento(e, "boleto");
  const plano = await planoDeContas(e, "receita");
  // a descrição é a que o sistema gera ao faturar uma venda («Venda nº N»)
  await e.post("/financeiro/contas-a-receber", { descricao: "Venda nº 1", competencia: "2026-01-10", vencimento: "2026-01-10", valor: "300,00", plano_conta_id: plano, forma_pagamento_id: forma, conta_bancaria_id: conta });
  for (const texto of ["vendas", "venda"]) {
    await page.goto("/");
    await page.getByTestId("busca-global").click();
    const paleta = page.getByRole("dialog", { name: "Paleta de comandos" });
    const campo = paleta.getByLabel("Busca global");
    await campo.pressSequentially(texto, { delay: 40 });
    await pausa(page, 3000);
    nota(info.project.name, texto, "-> itens:", JSON.stringify((await paleta.locator(".cmdk-list .it").allInnerTexts()).slice(0, 4).map((t) => t.replace(/\s+/g, " "))), toque ? "(toque)" : "");
    await campo.press("Enter");
    await respiro(page);
    nota(info.project.name, texto, "+ Enter abriu:", new URL(page.url()).pathname);
  }
});

test("prova: Esc na lista longa sem resultado e recuo do campo nas folhas", async ({ page, request }, info) => {
  const { toque } = perfil(info);
  test.setTimeout(TEMPO.fluxoLongo);
  await preparar(page, request, info, "prova.lista");
  const recuo = async (nome: string) => {
    const campo = page.locator(".busca-folha input").last();
    await campo.waitFor();
    nota(info.project.name, "recuo", nome, await campo.evaluate((el) => `${getComputedStyle(el).paddingLeft} / ${getComputedStyle(el).paddingRight}`));
    await page.keyboard.press("Escape");
    await pausa(page, 600);
  };
  await page.goto("/financeiro/contas-a-pagar/novo");
  await page.getByTestId("lanc-valor").fill("150,00");
  if (toque) {
    await page.getByTestId("lanc-plano").click();
    await recuo("plano de contas");
    const rotulo = "Buscar produto por nome, código ou leitor";
    await page.goto("/estoque/ajustes/novo");
    await campoBusca(page, toque, rotulo).click();
    await recuo("produto");
    return;
  }
  await page.getByTestId("ratear").click();
  const modal = page.getByRole("dialog", { name: "Ratear o lançamento" });
  const linha = modal.getByRole("combobox", { name: "Plano de contas da linha 1" });
  await linha.click();
  await linha.pressSequentially("zzzz");
  await pausa(page, 500);
  await linha.press("Escape");
  await pausa(page, 800);
  nota(info.project.name, "Esc sem resultado: janela continua aberta?", await modal.isVisible());
});
