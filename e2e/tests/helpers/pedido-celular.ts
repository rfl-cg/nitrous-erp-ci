// A venda e o orçamento no celular (CEL-06) têm uma ação no pé, «Enviar» ao lado e o resto em «Mais ações» no alto. No
// computador e no tablet continuam os dois menus do cabeçalho. Os testes andam pelos mesmos passos nas duas telas.
import type { Page, TestInfo } from "@playwright/test";
import { perfil } from "./perfil";

const celular = (info: TestInfo) => perfil(info).celular;

/** As ações do documento: o menu «Editar» (computador e tablet) ou «Mais ações» (celular). */
export const abrirAcoes = (page: Page, info: TestInfo) => (celular(info) ? page.getByRole("button", { name: "Mais ações", exact: true }) : page.getByTestId("acoes-pedido")).click();

/** E-mail, WhatsApp, link e impressão: «Compartilhar» (computador e tablet) ou «Enviar» (celular). */
export const abrirEnvio = (page: Page, info: TestInfo) => (celular(info) ? page.getByRole("button", { name: "Enviar", exact: true }) : page.getByTestId("compartilhar")).click();

/** Um item de um dos dois menus: no computador pelo identificador, no celular pelo nome. */
export const itemDoMenu = (page: Page, info: TestInfo, testid: string, nome: string) => (celular(info) ? page.getByRole("button", { name: nome, exact: true }) : page.getByTestId(testid));

/** «Gerar venda»: no celular é o botão do pé; no computador e no tablet fica no menu «Editar». */
export async function gerarVenda(page: Page, info: TestInfo) {
  if (celular(info)) return page.getByTestId("rodape-tarefa").getByRole("button", { name: "Gerar venda", exact: true }).click();
  await page.getByTestId("acoes-pedido").click();
  await page.getByTestId("gerar-venda").click();
}

/** Abre uma parte da página: a aba no computador e no tablet, a seção no celular («Itens» e «Pagamento» ficam sempre à vista). */
export async function abrirSecao(page: Page, info: TestInfo, nome: string) {
  if (!celular(info)) return page.getByRole("tab", { name: nome }).click();
  if (nome !== "Itens" && nome !== "Pagamento") await secaoDaPagina(page, info, nome).click();
}

/** A parte da página: a aba (computador e tablet) ou o título da seção que se abre (celular). */
export const secaoDaPagina = (page: Page, info: TestInfo, nome: string) => (celular(info) ? page.locator(".vd-recolhivel > summary").filter({ hasText: nome }) : page.getByRole("tab", { name: nome }));

/** A página do pedido já carregou: tem as abas (computador e tablet) ou as seções (celular). */
export const primeiraSecao = (page: Page, info: TestInfo) => (celular(info) ? page.locator(".vd-recolhivel > summary").first() : page.getByRole("tab").first());

/** O link de cobrança ou da proposta: um cartão sempre à vista no computador e no tablet, uma seção no celular. */
export async function abrirLink(page: Page, info: TestInfo) {
  if (celular(info)) await page.locator(".vd-recolhivel > summary").filter({ hasText: /^Link d/ }).click();
}

// quem decide na venda ou no orçamento: no celular os botões ficam na tela «Analisar aprovação» (compra e pagamento, não)
const naTelaDeAprovacao = (page: Page, info: TestInfo) => celular(info) && /\/(vendas|orcamentos)\/[0-9a-f-]{36}/.test(page.url());

/** O botão que leva quem aprova à decisão. */
export const botaoDeAprovar = (page: Page, info: TestInfo) => (naTelaDeAprovacao(page, info) ? page.getByRole("button", { name: "Analisar aprovação", exact: true }) : page.getByTestId("aprovar"));

export async function aprovarPedido(page: Page, info: TestInfo) {
  const noCelular = naTelaDeAprovacao(page, info);
  await botaoDeAprovar(page, info).click();
  if (noCelular) await page.getByTestId("rodape-tarefa").getByRole("button", { name: "Aprovar", exact: true }).click();
}

// Na lista do celular as ações do alto ficam em «Mais ações», os filtros numa folha e a seleção é um modo.

const botaoNaFolha = (page: Page, nome: string) => page.getByRole("button", { name: nome, exact: true });

/** Uma ação da tela: o botão do cabeçalho (computador e tablet) ou um item de «Mais ações» (celular). */
export async function acaoDaLista(page: Page, info: TestInfo, testid: string, nome: string) {
  if (!celular(info)) return page.getByTestId(testid).click();
  await botaoNaFolha(page, "Mais ações").click();
  await botaoNaFolha(page, nome).click();
}

/** No celular as caixas aparecem depois de «Selecionar»; no computador e no tablet estão sempre nas linhas. */
export async function selecionarNaLista(page: Page, info: TestInfo) {
  if (!celular(info)) return;
  await botaoNaFolha(page, "Mais ações").click();
  await botaoNaFolha(page, "Selecionar").click();
}

export const caixasDaLista = (page: Page, info: TestInfo, etapa: "venda" | "orcamento" = "venda") =>
  celular(info) ? page.getByTestId(`linha-${etapa}`).getByRole("checkbox") : page.getByRole("checkbox", { name: /Selecionar nº/ });

/** Uma ação sobre os marcados: «Mais ações» do cabeçalho (computador e tablet) ou do pé da seleção (celular). */
export async function acaoEmLote(page: Page, info: TestInfo, testid: string, nome: string) {
  if (celular(info)) {
    await page.getByTestId("lote-acoes").click();
    return botaoNaFolha(page, nome).click();
  }
  await page.getByRole("button", { name: /Mais ações/ }).click();
  await page.getByTestId(testid).click();
}

/** A busca avançada (computador e tablet) ou a folha «Filtrar» (celular). */
export const abrirFiltros = (page: Page, info: TestInfo) => page.getByRole("button", { name: celular(info) ? /^Filtros/ : /^Busca avançada/ }).click();

/** No computador a lista muda na hora e o painel continua aberto; no celular, a folha só vale no «Exibir N». */
export async function aplicarFiltros(page: Page, info: TestInfo) {
  if (celular(info)) await page.getByRole("button", { name: /^Exibir / }).click();
}

/** Voltar a mexer num filtro depois de aplicar: só o celular precisa abrir a folha de novo. */
export async function reabrirFiltros(page: Page, info: TestInfo) {
  if (celular(info)) await abrirFiltros(page, info);
}

/** O botão que abre os filtros, com a quantidade dos que estão em uso. */
export const botaoDosFiltros = (page: Page, info: TestInfo, emUso = 0) =>
  page.getByRole("button", { name: celular(info) ? (emUso ? `Filtros (${emUso})` : "Filtros") : emUso ? `Busca avançada: ${emUso}` : "Busca avançada", exact: true });

/** «Quadro» e «Lista»: o alternador (computador e tablet) ou «Mais ações» (celular). */
export const verQuadro = (page: Page, info: TestInfo) => acaoDaLista(page, info, "visao-quadro", "Ver quadro");
export const verLista = (page: Page, info: TestInfo) => acaoDaLista(page, info, "visao-lista", "Ver lista");

/** A linha de um documento na lista do celular, pelo número (a segunda linha começa por ele). */
export const linhaDoNumero = (page: Page, numero: number, etapa: "venda" | "orcamento" = "venda") =>
  page.getByTestId(`linha-${etapa}`).filter({ has: page.locator(".vd-l").filter({ hasText: new RegExp(`^nº ${numero}( ·|$)`) }) });
