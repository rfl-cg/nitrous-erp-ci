import { expect, test, type Page } from "@playwright/test";
import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { avisoDeErro, avisoDeSucesso } from "./helpers/aviso";
import { entrar } from "./helpers/empresa";
import { falharEmOrdem } from "./helpers/falhar-rota";
import { semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// ROB-86: a ação de botão que a API recusa (409, 403, rede) mostra o aviso e deixa o registro onde estava; antes a promessa rejeitada sumia sem dizer nada.
// Três das 13 ações: excluir anexo, revogar chave de API e excluir cotação. Em cada uma: a 1.ª chamada falha (helpers/falhar-rota.ts), a tela avisa com a
// mensagem da API, o item continua depois de recarregar e, com a rota de volta ao normal, o segundo toque funciona.
// Roda no computador e em todos os perfis de toque; nada amarra o perfil pelo nome (a janela decide o que conferir).

/** O aviso de erro (o `toast` de erro é `role="alert"`, A11Y-23) com o texto dado. */
const aviso = (page: Page, texto: string) => avisoDeErro(page, texto);

test("ações que a API recusa avisam e o item fica: excluir anexo, revogar chave de API e excluir cotação", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.outro(150_000));
  const { email, get, post } = await empresaPorApi(request, { prefixo: "acaofalha", empresa: "Acao Falha E2E", nome: "Dono Falha", base }, info);

  // preparo pela API: uma compra (para o anexo), uma chave de API e uma cotação
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const prod = (await post("/produtos", { nome: "Arroz falha", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "5" }] })).id as string;
  const forn = (await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Fornecedor Falha", razao_social: "Fornecedor Falha Ltda", documento: "04221987000125", email: "forn.falha@nitrous.test" })).id as string;
  const sits = await get("/situacoes-compra");
  const compra = (await post("/compras-produtos", { fornecedor_id: forn, data_emissao: hoje(), situacao_id: sits[0].id, itens: [{ item_id: prod, quantidade: "12", custo_unit: "10,00" }] })).id as string;
  await post("/chaves-api", { nome: "Agente falha", escopos: ["mcp:read"] });
  await post("/cotacoes", { data: hoje(), fornecedores: [{ fornecedor_id: forn, email: "forn.falha@nitrous.test" }], itens: [{ item_id: prod, quantidade: "2" }] });

  await entrar(page, email, { exato: true, aguardarSaida: true });

  // 1) excluir anexo: a API recusa (409), o aviso aparece e o anexo segue na lista, também depois de recarregar
  await page.goto(`/estoque/compras-produtos?compra=${compra}`);
  const anexos = page.getByTestId("compra-anexos");
  await anexos.scrollIntoViewIfNeeded();
  await anexos.getByTestId("anexar").setInputFiles({ name: "nota-falha.txt", mimeType: "text/plain", buffer: Buffer.from("nota") });
  const linhaAnexo = () => page.getByTestId("compra-anexos").getByRole("row", { name: /nota-falha\.txt/ });
  await expect(linhaAnexo()).toBeVisible();
  const rotaAnexo = await falharEmOrdem(page, /\/v1\/anexos\/[^/?]+$/, [{ status: 409, title: "Conflict", detail: "O anexo está em uso e não pode ser excluído" }], "DELETE");
  await linhaAnexo().getByRole("button", { name: "Excluir anexo" }).click();
  await expect(aviso(page, "O anexo está em uso e não pode ser excluído")).toBeVisible();
  await expect(linhaAnexo()).toBeVisible();
  await page.reload();
  await expect(linhaAnexo()).toBeVisible();
  // com a rota de volta ao normal, o segundo toque exclui
  await linhaAnexo().getByRole("button", { name: "Excluir anexo" }).click();
  await expect(page.getByTestId("compra-anexos").getByText(/Nenhum anexo/)).toBeVisible();
  expect(rotaAnexo.chamadas()).toBe(2);
  await rotaAnexo.parar();

  // 2) revogar a chave de API: a API recusa (403); o aviso diz que não revogou e o botão «Revogar» segue ali (a chave continua valendo)
  await page.goto("/configuracoes/chaves-api");
  const revogar = page.getByRole("button", { name: "Revogar a chave Agente falha" });
  await expect(revogar).toBeVisible();
  const rotaChave = await falharEmOrdem(page, /\/v1\/chaves-api\/[^/?]+$/, [{ status: 403, title: "Forbidden", detail: "Sem permissão para revogar chaves" }], "DELETE");
  await revogar.click();
  await page.getByRole("dialog").getByRole("button", { name: "Revogar", exact: true }).click();
  await expect(aviso(page, "Sem permissão para revogar chaves")).toBeVisible();
  await expect(revogar).toBeVisible();
  await page.reload();
  await expect(revogar).toBeVisible();
  await revogar.click();
  await page.getByRole("dialog").getByRole("button", { name: "Revogar", exact: true }).click();
  await expect(avisoDeSucesso(page, "Chave revogada")).toBeVisible();
  await expect(revogar).toHaveCount(0);
  expect(rotaChave.chamadas()).toBe(2);
  await rotaChave.parar();

  // 3) excluir cotação: a API recusa (409) e a cotação segue na lista (a queda de rede, «Sem conexão…», é coberta no teste de node `avisar-falha`)
  const { celular } = perfil(info);
  await page.goto("/estoque/cotacoes");
  const linhaCotacao = page.getByTestId("linha-cotacao");
  // em cartões (celular) a caixa de marcar só aparece depois de «Selecionar» (CEL-10: em «Mais ações» → «Selecionar»)
  const marcarCotacao = async () => {
    await expect(linhaCotacao).toHaveCount(1);
    if (celular) {
      await page.getByRole("button", { name: "Mais ações" }).click();
      await page.getByRole("button", { name: "Selecionar", exact: true }).click();
      await linhaCotacao.getByRole("checkbox").click();
      return;
    }
    const selecionar = page.getByRole("button", { name: "Selecionar", exact: true });
    if (await selecionar.count()) await selecionar.click();
    await linhaCotacao.getByRole("checkbox").check();
  };
  const botaoExcluirCotacao = () => page.getByRole("button", { name: celular ? "Excluir selecionadas" : "Excluir 1", exact: true });
  await expect(linhaCotacao).toHaveCount(1);
  const rotaCotacao = await falharEmOrdem(page, /\/v1\/cotacoes\/excluir$/, [{ status: 409, title: "Conflict", detail: "A cotação já virou compra e não pode ser excluída" }], "POST");
  await marcarCotacao();
  await botaoExcluirCotacao().click();
  await page.getByRole("dialog").getByRole("button", { name: "Excluir", exact: true }).click();
  await expect(aviso(page, "A cotação já virou compra e não pode ser excluída")).toBeVisible();
  await expect(linhaCotacao).toHaveCount(1);
  await page.reload();
  await expect(linhaCotacao).toHaveCount(1);
  await marcarCotacao();
  await botaoExcluirCotacao().click();
  await page.getByRole("dialog").getByRole("button", { name: "Excluir", exact: true }).click();
  await expect(avisoDeSucesso(page, "Cotações excluídas")).toBeVisible();
  await expect(linhaCotacao).toHaveCount(0);
  expect(rotaCotacao.chamadas()).toBe(2);
  await rotaCotacao.parar();

  // o aviso e as telas não geram rolagem lateral, no computador e no toque
  await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
});
