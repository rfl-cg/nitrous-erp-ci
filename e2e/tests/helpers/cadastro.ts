import type { Locator, Page } from "@playwright/test";
import { ehCelular } from "./navegacao";

// CEL-04: no celular a lista, a ficha e o formulário de cadastro têm outro desenho; no computador e no tablet nada mudou.

/** «Salvar» do formulário de cadastro: o da barra ou, no celular, o botão do rodapé. */
export const botaoSalvarCadastro = (p: Page) => p.getByTestId("salvar").or(p.locator(".cad-cel").getByTestId("rodape-tarefa").getByRole("button"));

/** No celular o formulário é por partes: abre a que tem o campo. Nos outros tamanhos está tudo na mesma página. */
export async function abrirParte(p: Page, parte: "Dados gerais" | "Endereços" | "Contatos" | "Crédito" | "Compras" | "Complementos") {
  if (await ehCelular(p)) await p.getByRole("tab", { name: parte }).click();
}

/** CEL-09B: o mesmo para o cadastro de produto e de serviço. */
export async function abrirParteDoItem(p: Page, parte: "Dados gerais" | "Preços" | "Estoque" | "Impostos" | "Variações" | "Composição" | "Fotos" | "Detalhes" | "Fornecedores e lojas") {
  if (await ehCelular(p)) await p.getByRole("tab", { name: parte }).click();
}

/** A aba da ficha; no celular, a linha de «Registros do cadastro», que abre em tela própria. */
export async function abrirRegistro(p: Page, aba: string, registro: "transacoes" | "desempenho" | "eventos" | "anexos" | "fidelidade" | "privacidade" | "linha") {
  if (await ehCelular(p)) await p.getByTestId(`registro-${registro}`).click();
  else await p.getByRole("tab", { name: aba }).click();
}

/** Na tela de um registro, o celular não tem as linhas das outras: volta à ficha antes de abrir outra. */
export async function voltarAFicha(p: Page) {
  if (await ehCelular(p)) await p.getByRole("button", { name: "Voltar" }).click();
}

/** Ação da ficha (portal, retorno): botão no computador e no tablet; no celular, em «Mais ações». */
export async function acaoDaFicha(p: Page, botao: Locator, rotulo: string) {
  if (!(await ehCelular(p))) return botao.click();
  await p.getByRole("button", { name: "Mais ações", exact: true }).click();
  await p.getByRole("button", { name: rotulo, exact: true }).click();
}

/** O «Mais» da lista: menu no computador e no tablet; no celular dos cadastros, a folha «Mais ações», com botões. */
export const botaoMaisDaLista = (p: Page) => p.getByRole("button", { name: "Mais", exact: true }).or(p.getByRole("button", { name: "Mais ações", exact: true }));
export const itemDoMais = (p: Page, nome: string) => p.getByRole("link", { name: nome, exact: true }).or(p.getByRole("button", { name: nome, exact: true }));

/** A busca da lista de cadastros. */
export const buscaDaLista = (p: Page) => p.getByTestId("busca-lista").or(p.getByTestId("lista-celular").getByRole("searchbox"));
