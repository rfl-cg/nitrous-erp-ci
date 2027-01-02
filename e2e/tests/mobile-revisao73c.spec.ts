import { expect, test, type Page } from "@playwright/test";
import { CONSOLE, criarDono, entrarComToken, irPara } from "./helpers/console";
import { cadastrarEmpresa } from "./helpers/empresa";
import { aplicarTema } from "./helpers/layout";
import { encerrarPesquisaAtiva, idDaEmpresa, publicarNovidade, publicarPesquisa } from "./helpers/novidades";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { emailUnico } from "./helpers/unico";

// Só para a revisão do 73C: capturas em 1920 e 1366, estado vazio, foco por teclado e textos longos.
const foto = async (page: Page, nome: string) => {
  for (const [w, h] of [[1920, 1080], [1366, 768]] as const) {
    await page.setViewportSize({ width: w, height: h });
    for (const tema of ["light", "dark"]) {
      await aplicarTema(page, tema);
      await page.screenshot({ path: `test-results/telas/rev73c-${nome}-${w}-${tema}.png`, animations: "disabled" });
    }
  }
  await aplicarTema(page, "light");
};

test("capturas da revisão", async ({ browser, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const marca = Date.now().toString(36);
  const empresa = `Revisao ${marca} Comércio de Materiais de Construção, Acabamentos e Ferragens Ltda`;
  const page = await (await contextoDoPerfil(browser, info, { desktop: true })).newPage();
  await cadastrarEmpresa(page, empresa, emailUnico("rev73c", info), { nome: "Admin Revisao" });
  const console_ = await (await contextoDoPerfil(browser, info, { baseURL: CONSOLE, desktop: true })).newPage();
  const h = await entrarComToken(console_, await criarDono(console_, request, info));
  const id = await idDaEmpresa(console_.request, h, empresa);

  await irPara(console_, "Avisos e novidades");
  await expect(console_.getByText("Nenhuma novidade")).toBeVisible();
  await foto(console_, "console-vazio");
  await console_.getByRole("button", { name: "Pesquisa de satisfação", exact: true }).click();
  await expect(console_.getByText("Nenhuma pesquisa")).toBeVisible();
  await foto(console_, "console-pesquisa-vazia");

  await page.goto("/");
  await foto(page, "erp-inicial-sem-nada");
  await publicarNovidade(console_.request, h, id, "Conciliação bancária automática com importação de extratos e identificação de lançamentos repetidos em várias contas", "Linha 1.\n\nLinha 2 " + "SemEspacos".repeat(20));
  for (const n of [2, 3, 4]) await publicarNovidade(console_.request, h, id, `Novidade ${n}`, "Texto.");
  await encerrarPesquisaAtiva(console_.request, h);
  const pergunta = "De 0 a 10, quanto você recomendaria o Nitrous a outra empresa que precisa controlar vendas, estoque, financeiro e notas fiscais?";
  await publicarPesquisa(console_.request, h, id, pergunta);
  await page.goto("/");
  await page.reload();
  const cartao = page.getByRole("form", { name: pergunta });
  await expect(cartao).toBeVisible();
  await foto(page, "erp-inicial-cartao");
  await cartao.getByRole("radio", { name: "0", exact: true }).focus();
  await page.keyboard.press("ArrowRight");
  await foto(page, "erp-cartao-foco");
  await page.getByRole("button", { name: /^Ajuda/ }).click();
  await expect(page.getByRole("region", { name: "Novidades" })).toBeVisible();
  await foto(page, "erp-ajuda");
  await page.getByRole("region", { name: "Novidades" }).locator("summary").first().focus();
  await page.keyboard.press("Enter");
  await foto(page, "erp-ajuda-aberta-foco");
  await page.getByRole("button", { name: "Fechar ajuda" }).click();
  await cartao.getByLabel("Comentário (opcional)").fill("ComentarioSemEspacos".repeat(45));
  await cartao.getByRole("button", { name: "Enviar resposta" }).click();
  await expect(cartao).toHaveCount(0);

  await console_.getByRole("button", { name: "Novidades", exact: true }).click();
  await console_.reload();
  await irPara(console_, "Avisos e novidades").catch(() => {});
  await expect(console_.getByText("Novidade 4")).toBeVisible();
  await foto(console_, "console-lista");
  await console_.getByRole("button", { name: "Nova novidade" }).click();
  await console_.getByRole("dialog").getByLabel("Destinatários").selectOption("algumas");
  await expect(console_.getByRole("dialog").getByRole("checkbox").first()).toBeVisible();
  await foto(console_, "console-formulario");
  await console_.keyboard.press("Escape");
  await console_.reload();
  await irPara(console_, "Avisos e novidades");
  await console_.getByRole("button", { name: "Pesquisa de satisfação", exact: true }).click();
  await foto(console_, "console-pesquisas");
  await console_.getByRole("button", { name: /^Ver respostas/ }).first().click();
  await expect(console_.getByRole("dialog").getByText("ComentarioSemEspacos", { exact: false })).toBeVisible();
  await foto(console_, "console-respostas");
  await encerrarPesquisaAtiva(console_.request, h);
});
