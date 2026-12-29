import { expect, type Page } from "@playwright/test";
import { lerBrutoDoRepo } from "./arquivos";

// O roteiro da conciliação de cartões por arquivo de texto (Cielo, Getnet e Rede; TEST-66): escolher a adquirente, configurar o estabelecimento,
// importar o extrato e fechar o resultado. Os specs mantêm as asserções próprias (contagens, valores dos repasses, textos de cada adquirente).
// O input `cartoes-arquivo` e o campo `cartoes-cfg-codigo` só moram aqui (scripts/lib/roteiros/cartoes.mjs); a Stone importa XML e tem outra configuração.

export type AdquirenteDeArquivo = "cielo" | "getnet" | "rede";

/** Lê um arquivo sintético de `api/internal/adquirentes/<adq>/testdata/` (os mesmos dos testes Go): `fixtureDoAdquirente("rede")("eevc-credito.txt")`. */
export const fixtureDoAdquirente = (adq: AdquirenteDeArquivo) => (nome: string) =>
  lerBrutoDoRepo("api", "internal", "adquirentes", adq, "testdata", nome);

/** Troca a adquirente no seletor da tela (recomeça a tela) e confere o texto «Arquivo de conciliação da <rotulo>». */
export async function escolherAdquirente(page: Page, id: string, rotulo: string) {
  await page.getByTestId("cartoes-adquirente").selectOption(id);
  await expect(page.getByText(new RegExp(`Arquivo de conciliação da ${rotulo}`)).first()).toBeVisible();
}

/** Abre a configuração, preenche o código do estabelecimento, escolhe a primeira conta, salva e confere «Configuração salva.». */
export async function configurarEstabelecimento(page: Page, codigo: string) {
  await page.getByTestId("cartoes-config").click();
  await page.getByTestId("cartoes-cfg-codigo").fill(codigo);
  await page.getByTestId("cartoes-cfg-conta").selectOption({ index: 1 });
  await page.getByTestId("cartoes-config-salvar").click();
  await expect(page.getByText("Configuração salva.")).toBeVisible();
}

/** Abre «Importar», anexa o arquivo e envia. O resultado fica aberto: o spec confere o texto e chama `fecharResultado`. */
export async function importarExtrato(page: Page, { nome, buffer, mimeType = "text/plain" }: { nome: string; buffer: Buffer; mimeType?: string }) {
  await page.getByTestId("cartoes-importar").click();
  await page.getByTestId("cartoes-arquivo").setInputFiles({ name: nome, mimeType, buffer });
  await page.getByTestId("cartoes-enviar").click();
}

/** Fecha o resultado da importação. O X do cabeçalho também se chama «Fechar», por isso `.last()` (o botão do rodapé). */
export async function fecharResultado(page: Page) {
  await page.getByRole("dialog").getByRole("button", { name: "Fechar", exact: true }).last().click();
}
