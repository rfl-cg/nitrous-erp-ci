import { expect, test, type Page } from "@playwright/test";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { apiLogada, cadastrarEmpresa } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";
import { vigiarErrosDaPagina } from "./helpers/erros-pagina";
import { TEMPO } from "./helpers/tempos";

// CO-02: a Conversa nos outros módulos (financeiro, estoque, agenda). Frase → cartão de confirmação → «Confirmar» → grava pelo service do
// módulo → «Desfazer». Nada grava antes do toque. Roda no desktop e em todos os perfis de toque.
const semAlvoDeToque = { navegacao: ".nao-existe-no-desktop" };
const alvosDoPainel = { navegacao: ".assist .comp button, .assist .sh-head .icon-btn, .assist .cv-acts .btn", conteudo: ".assist" };

async function preparar(page: Page, sufixo: string) {
  const email = `co02.${sufixo}@nitrous.test`;
  await cadastrarEmpresa(page, "Empresa CO02", email, { nome: "Admin CO02" });
  const { get, post } = await apiLogada(page.request, email);
  const lojas = await get("/lojas");
  const loja = lojas[0].id as string;
  await post("/fornecedores", { tipo_pessoa: "PF", nome: "Distribuidora Norte", email: `norte.${sufixo}@nitrous.test` });
  const cabo = await post("/produtos", { nome: "Cabo USB", custo: "10,00", lojas: [{ loja_id: loja, atual: "20" }] });
  const contas = async () => (await get("/financeiro/contas-a-pagar")) as { total: number; items: { valor: string; status: string; descricao: string }[] };
  const saldo = async () => (await get(`/vendas/item/${cabo.id}`)).estoque as string;
  return { contas, saldo };
}

async function abrirPainel(page: Page) {
  await page.getByTestId("assistente-ia").click();
  const painel = page.getByTestId("painel-ia");
  await expect(painel).toBeVisible();
  return painel;
}

async function falar(painel: ReturnType<Page["getByTestId"]>, texto: string) {
  await painel.getByLabel("Mensagem para o Assistente").fill(texto);
  await painel.getByRole("button", { name: "Enviar" }).click();
}

test("conta a pagar, estoque e agenda conversando: cartão, confirmação por toque, desfazer", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.varredura);
  const projeto = testInfo.project;
  const toque = !!projeto.use.hasTouch;
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  const page = await context.newPage();
  const { erros } = vigiarErrosDaPagina(page);
  const api = await preparar(page, `${projeto.name}.${Date.now()}`);
  const painel = await abrirPainel(page);

  // financeiro: a proposta não grava; o toque grava; «Desfazer» exclui
  await falar(painel, "lançar conta a pagar de 350,50 para distribuidora norte vence 10/12 referente a aluguel do galpão");
  const acao = painel.getByTestId("cartao-acao").last();
  await expect(acao).toContainText("Distribuidora Norte");
  await expect(acao).toContainText("Aluguel do galpão");
  await expect(painel.getByTestId("selo-sem-ia").first()).toBeVisible();
  expect((await api.contas()).total).toBe(0);
  await verificaLayout(page, toque ? alvosDoPainel : semAlvoDeToque);
  await acao.getByTestId("acao-confirmar").click();
  await expect(painel.getByTestId("cartao-sucesso").last()).toContainText("Criar conta a pagar");
  await expect.poll(async () => (await api.contas()).total).toBe(1);
  expect((await api.contas()).items[0]).toMatchObject({ valor: "350.50", status: "em_aberto", descricao: "Aluguel do galpão" });
  await painel.getByTestId("acao-desfazer").last().click();
  await expect(painel.getByTestId("cartao-sucesso").last()).toContainText("Desfeito");
  await expect.poll(async () => (await api.contas()).total).toBe(0);

  // estoque: ajustar o saldo para um valor; «desfaz» dito pela pessoa volta o saldo
  await falar(painel, "ajusta o estoque de cabo usb para 15");
  await expect(painel.getByTestId("cartao-acao").last()).toContainText("Saída");
  expect(await api.saldo()).toBe("20.000");
  await painel.getByTestId("acao-confirmar").last().click();
  await expect.poll(api.saldo).toBe("15.000");
  await falar(painel, "desfaz");
  // «desfaz» escrito só mostra o que seria desfeito (CO-02): é o «confirmo desfazer» que desfaz
  await expect(painel.locator(".m.ia").last()).toContainText("Nada foi desfeito ainda");
  expect(await api.saldo()).toBe("15.000");
  await falar(painel, "confirmo desfazer");
  await expect.poll(api.saldo).toBe("20.000");

  // agenda: pergunta quando falta; com a data, propõe e a palavra «confirmo» grava
  await falar(painel, "marca reunião com João");
  await expect(painel.locator(".m.ia").last()).toContainText("Quando?");
  await falar(painel, "marca reunião com João sexta 10h");
  await expect(painel.getByTestId("cartao-acao").last()).toContainText("Reunião com João");
  await falar(painel, "confirmo");
  await expect(painel.getByTestId("cartao-sucesso").last()).toContainText("compromisso");
  await semRolagemLateral(page, { tolerancia: 1 });
  expect(erros).toEqual([]);
  await context.close();
});
