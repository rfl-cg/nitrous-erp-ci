import { apiLogada, cadastrarEmpresa, SENHA } from "./helpers/empresa";
import { lerDownload } from "./helpers/arquivos";
import { expect, test } from "@playwright/test";
import { CNPJ_DESTINATARIO, destinatarioFiscal } from "./helpers/destinatario";
import { destinatarioUnico, emailsPara, mensagemDoEmail } from "./helpers/mailpit";
import { configFiscal, enderecoFiscal } from "./helpers/nfse";
import { conferirAlturaDeToque, emTodasAsLarguras } from "./helpers/layout";
import { abaDaNota } from "./helpers/nota-celular";

test("baixa o DANFE e envia o PDF como anexo da nota", async ({ browser, isMobile, hasTouch, viewport, baseURL }) => {
  const page = await browser.newPage({ baseURL, isMobile, hasTouch, viewport });
  const email = destinatarioUnico("danfe-admin");

  await cadastrarEmpresa(page, "Mercado DANFE PDF", email, { nome: "Admin DANFE" });

  const api = await apiLogada(page.request, email, { senha: SENHA });

  const [loja] = await api.chamar("GET", "/lojas");
  const [tabela] = await api.chamar("GET", "/tabelas-preco");
  const unidade = (await api.chamar("GET", "/unidades")).find((u: { sigla: string }) => u.sigla === "UN");
  const natureza = (await api.chamar("GET", "/fiscal/naturezas?per_page=100")).items.find((n: { nome: string }) => n.nome === "Venda de mercadoria");
  await api.chamar("PUT", "/fiscal/config", configFiscal("Mercado DANFE Ltda", "Mercado DANFE"));
  const produto = await api.chamar("POST", "/produtos", {
    nome: "Arroz", ncm: "10063021", origem: 0, unidade_id: unidade.id, custo: "10,00",
    precos: [{ tabela_id: tabela.id, valor: "20,00" }], lojas: [{ loja_id: loja.id, atual: "10" }],
  });
  const rascunho = await api.chamar("POST", "/fiscal/nfe", {
    natureza_id: natureza.id,
    destinatario: destinatarioFiscal("Cliente Exemplo", CNPJ_DESTINATARIO, enderecoFiscal),
    itens: [{ item_id: produto.id, quantidade: "1", valor_unit: "20,00" }],
  });
  const nota = await api.chamar("POST", `/fiscal/nfe/${rascunho.id}/emitir`);
  expect(nota.status).toBe("autorizada");

  const larguras = hasTouch ? [viewport!.width] : [1920, 1366];
  const publica = await browser.newPage({ baseURL, isMobile, hasTouch, viewport, acceptDownloads: true });
  try {
    await publica.goto(`/nfe/danfe/${nota.token}`);
    const baixar = publica.getByRole("link", { name: "Baixar PDF" });
    await expect(baixar).toBeVisible();
    await expect(publica.getByRole("button", { name: "Imprimir ou salvar em PDF" })).toBeVisible();
    await emTodasAsLarguras(publica, async ({ width }) => {
      const { x, y, width: w, height: h } = (await baixar.boundingBox())!;
      expect(x).toBeGreaterThanOrEqual(0);
      expect(x + w).toBeLessThanOrEqual(width + 1);
      expect(y).toBeGreaterThanOrEqual(0);
      if (hasTouch) conferirAlturaDeToque(h);
    }, { larguras, altura: viewport?.height ?? 900 });
    const [download] = await Promise.all([publica.waitForEvent("download"), baixar.click()]);
    expect(download.suggestedFilename()).toBe(`${nota.chave}-danfe.pdf`);
    expect((await lerDownload(download)).subarray(0, 5).toString()).toBe("%PDF-");
  } finally {
    await publica.close();
  }

  await page.goto(`/fiscal/nfe/${nota.id}`);
  await page.getByRole("button", { name: /Compartilhar/ }).click();
  const pdf = page.getByRole("button", { name: "Baixar PDF" });
  const download = page.waitForEvent("download");
  await pdf.click();
  if (hasTouch || (viewport?.width ?? 1280) < 768) {
    const folha = page.getByRole("dialog", { name: "Imprimir e compartilhar" });
    await folha.getByRole("button", { name: "Baixar arquivo" }).click();
    await folha.getByRole("button", { name: "Fechar", exact: true }).click();
  }
  expect((await download).suggestedFilename()).toBe(`${nota.chave}-danfe.pdf`);

  await page.getByRole("button", { name: /Compartilhar/ }).click();
  await page.getByTestId("enviar-email").click();
  const anexo = page.getByRole("checkbox", { name: "Anexar o PDF do DANFE" });
  await expect(anexo).toBeChecked();
  await emTodasAsLarguras(page, async ({ width }) => {
    const { x, width: w, height: h } = (await anexo.locator("..").boundingBox())!;
    expect(x).toBeGreaterThanOrEqual(0);
    expect(x + w).toBeLessThanOrEqual(width + 1);
    if (hasTouch) conferirAlturaDeToque(h);
  }, { larguras, altura: viewport?.height ?? 900 });
  await expect(page.getByRole("checkbox", { name: "Anexar o XML da nota" })).toBeChecked();
  const para = destinatarioUnico("danfe-cliente");
  await page.getByTestId("email-para").fill(para);
  await page.getByTestId("enviar-email-nota").click();
  await expect(page.getByText(`E-mail enviado para ${para}`)).toBeVisible();
  await abaDaNota(page, "Envios");
  await expect(page.getByTestId("lista-envios")).toContainText(`${nota.chave}-danfe.pdf`);

  await expect.poll(async () => (await emailsPara(page.request, para)).length).toBe(1);
  const [msg] = await emailsPara(page.request, para);
  const recebido = await mensagemDoEmail(page.request, msg.ID);
  expect(recebido.Text).toContain(`/nfe/danfe/${nota.token}`);
  expect(recebido.Attachments).toEqual(expect.arrayContaining([
    expect.objectContaining({ ContentType: "application/pdf", FileName: `${nota.chave}-danfe.pdf` }),
    expect.objectContaining({ ContentType: "application/xml", FileName: `${nota.chave}-nfe.xml` }),
  ]));
  await page.close();
});
