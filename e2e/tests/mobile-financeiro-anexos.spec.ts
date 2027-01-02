import { competenciaAtual, hoje, somarMeses } from "./datas";
import { expect, test } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { TEMPO } from "./helpers/tempos";
import { abrirSecaoFin } from "./helpers/financeiro-celular";

// GAP-01: anexos do lançamento (PDF e imagem): enviar, listar, baixar com login, recusar tipo errado e excluir.
// Roda no computador e nos perfis de toque (mobile-*.spec.ts).

const PDF = Buffer.from("%PDF-1.4\n1 0 obj\n<<>>\nendobj\ntrailer\n<<>>\n%%EOF\n");

test("anexos do lançamento: envia PDF, baixa, recusa texto e exclui", async ({ page, isMobile }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const minimo = isMobile || (page.viewportSize()?.width ?? 1920) < 1100 ? 44 : 0;
  const email = emailUnico("anexolanc", info);
  await cadastrarEmpresa(page, "Anexos Lancamento E2E", email, { nome: "Admin Anexos" });
  const { get, post, resposta } = await apiLogada(page.request, email);
  const plano = await planoDeContas({ get }, "despesa");
  const boleto = await formaDePagamento({ get }, "boleto");
  const id = (await post("/financeiro/contas-a-pagar", { descricao: "Fornecedor anexos", competencia: competenciaAtual(), vencimento: somarMeses(hoje(), 1), valor: "100,00", plano_conta_id: plano, forma_pagamento_id: boleto, conta_bancaria_id: await contaBancaria({ get }) })).id as string;

  await page.goto(`/financeiro/contas-a-pagar/${id}`);
  await abrirSecaoFin(page, info, "Anexos");
  const painel = page.getByTestId("anexos-lancamento");
  await expect(painel.getByText("Nenhum anexo.")).toBeVisible();

  // tipo recusado
  await painel.getByLabel("Arquivo do anexo").setInputFiles({ name: "nota.pdf", mimeType: "application/pdf", buffer: Buffer.from("isto não é um PDF") });
  await expect(page.getByText("Envie um PDF ou uma imagem")).toBeVisible();
  await expect(painel.getByText("Nenhum anexo.")).toBeVisible();

  // PDF aceito
  await painel.getByLabel("Arquivo do anexo").setInputFiles({ name: "comprovante.pdf", mimeType: "application/pdf", buffer: PDF });
  await expect(painel.getByRole("button", { name: "Baixar comprovante.pdf" })).toBeVisible();
  await expect(painel.getByText("Nenhum anexo.")).toHaveCount(0);

  // download com login (sem link público)
  // no toque (html[data-ui] ≠ desktop) o PDF abre a folha «Imprimir e compartilhar»; o «Baixar arquivo» dela baixa
  const toque = (await page.locator("html").getAttribute("data-ui")) !== "desktop";
  const [baixou] = await Promise.all([
    page.waitForEvent("download"),
    (async () => {
      await painel.getByRole("button", { name: "Baixar comprovante.pdf" }).click();
      if (toque) await page.locator(".documento-acoes").getByRole("button", { name: "Baixar arquivo" }).click();
    })(),
  ]);
  if (toque) await page.getByRole("dialog", { name: "Imprimir e compartilhar" }).getByRole("button", { name: "Fechar", exact: true }).last().click();
  expect(baixou.suggestedFilename()).toBe("comprovante.pdf");
  const lista = await get(`/anexos?entidade=lancamento&entidade_id=${id}`);
  const semLogin = await page.request.get(`/v1/anexos/${lista[0].id}`);
  expect(semLogin.status()).toBe(401);
  const com = await resposta("GET", `/anexos/${lista[0].id}`);
  expect(com.headers()["x-content-type-options"]).toBe("nosniff");
  expect(com.headers()["content-disposition"]).toContain("inline"); // PDF e imagem abrem no navegador (como na main desde o lote 27), com CSP sandbox
  expect(com.headers()["content-security-policy"]).toContain("sandbox");

  await verificaLayout(page, { minimo });

  // exclusão
  await painel.getByRole("button", { name: "Excluir comprovante.pdf" }).click();
  await expect(painel.getByText("Nenhum anexo.")).toBeVisible();
});
