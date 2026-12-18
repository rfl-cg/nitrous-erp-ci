import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { expect, test } from "@playwright/test";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// ANX-02: anexos na gaveta da compra (nota do fornecedor, boleto, comprovante).
// Roda no computador e em todos os perfis de toque; nada amarra o perfil pelo nome (usa isMobile e a largura).

test("compra: anexar, baixar e excluir arquivo na gaveta", async ({ page, request, isMobile }, info) => {
  test.setTimeout(TEMPO.outro(90_000));
  const { email, get, post } = await empresaPorApi(request, { prefixo: "anexo", empresa: "Anexo Compra E2E", nome: "Dono Anexo", base }, info);

  // preparo pela API
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const prod = (await post("/produtos", { nome: "Arroz anexo", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "5" }] })).id as string;
  const forn = (await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Fornecedor Anexo", razao_social: "Fornecedor Anexo Ltda", documento: "04221987000125", email: "forn.anexo@nitrous.test" })).id as string;
  const sits = await get("/situacoes-compra");
  const compra = (await post("/compras-produtos", { fornecedor_id: forn, data_emissao: hoje(), situacao_id: sits[0].id, itens: [{ item_id: prod, quantidade: "12", custo_unit: "10,00" }] })).id as string;

  await entrar(page, email, { exato: true, aguardarSaida: true });

  await page.goto(`/estoque/compras-produtos?compra=${compra}`);
  const area = page.getByTestId("compra-anexos");
  await area.scrollIntoViewIfNeeded();
  await expect(area.getByRole("heading", { name: "Anexos" })).toBeVisible();
  await expect(area.getByText(/Nenhum anexo/)).toBeVisible();

  // anexar a nota do fornecedor
  await area.getByTestId("anexar").setInputFiles({ name: "nota-fornecedor.txt", mimeType: "text/plain", buffer: Buffer.from("nota do fornecedor") });
  const linha = area.getByRole("row", { name: /nota-fornecedor\.txt/ });
  await expect(linha).toBeVisible();
  // DUP-171: o tamanho sai de tamanhoArquivo (18 bytes → «1 KB», nunca «0 KB»; 2 MiB → «2,0 MB», não «2048 KB»)
  await expect(linha).toContainText("1 KB");
  await area.getByTestId("anexar").setInputFiles({ name: "boleto.txt", mimeType: "text/plain", buffer: Buffer.alloc(2 * 1024 * 1024) });
  const linhaGrande = area.getByRole("row", { name: /boleto\.txt/ });
  await expect(linhaGrande).toContainText("2,0 MB");
  await linhaGrande.getByRole("button", { name: "Excluir anexo" }).click();
  await expect(linhaGrande).toHaveCount(0);

  // baixar
  const [baixa] = await Promise.all([page.waitForEvent("download"), linha.getByRole("button", { name: "Baixar" }).click()]);
  expect(baixa.suggestedFilename()).toBe("nota-fornecedor.txt");

  // toque: alvos de 44 px (anexar, baixar, excluir) e campos de 16 px
  if (isMobile) {
    for (const alvo of [area.locator("label.drop"), linha.getByRole("button", { name: "Baixar" }), linha.getByRole("button", { name: "Excluir anexo" })]) {
      const caixa = await alvo.boundingBox();
      expect(caixa!.width, "largura do alvo").toBeGreaterThanOrEqual(43.5);
      expect(caixa!.height, "altura do alvo").toBeGreaterThanOrEqual(43.5);
    }
    await verificaLayout(page, { conteudo: '[data-testid="compra-anexos"] :is(button, label, td)' });
  }

  // a gaveta não gera rolagem lateral, no computador e no toque
  await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });

  // o anexo continua depois de recarregar; excluir
  await page.reload();
  await expect(page.getByTestId("compra-anexos").getByRole("row", { name: /nota-fornecedor\.txt/ })).toBeVisible();
  await page.getByTestId("compra-anexos").getByRole("button", { name: "Excluir anexo" }).click();
  await expect(page.getByTestId("compra-anexos").getByText(/Nenhum anexo/)).toBeVisible();
});
