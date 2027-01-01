import { createHmac } from "node:crypto";
import { cadastrarConfirmado } from "./helpers/confirmacao-email";
import { expect, test, type APIRequestContext } from "@playwright/test";
import { fazerDepois } from "./helpers/primeiro-acesso";
import { conferirAlturaDeToque, semRolagemLateral, verificaLayout } from "./helpers/layout";
import { MEIO_DIA_FISCAL } from "./datas";
import { SENHA } from "./helpers/empresa";
import { xmlNota } from "./helpers/nfe-xml";
import { CNPJ_LOJA } from "./helpers/nfse";
import { TEMPO } from "./helpers/tempos";

// CON-10: XML de compras encaminhado por e-mail. O «Worker falso» deste teste assina a chamada como o Worker do Cloudflare e a API
// (com NITROUS_ENTRADA_XML_SEGREDO, só dev/CI) importa pelo mesmo caminho da tela de Notas de compras.
// Roda no desktop e nos 5 perfis de toque.

const SEGREDO = process.env.E2E_ENTRADA_XML_SEGREDO ?? "segredo-e2e-entrada-xml-com-mais-de-32-caracteres";

/** O que o Worker do Cloudflare faz: monta o corpo, assina «carimbo.corpo» com HMAC-SHA256 e chama a API. */
async function workerFalso(request: APIRequestContext, email: { para: string; de: string; mensagem: string; anexos: Record<string, string> }, assinaturaErrada = false) {
  const corpo = JSON.stringify({
    para: email.para,
    de: email.de,
    assunto: "Nota fiscal",
    mensagem_id: email.mensagem,
    anexos: Object.entries(email.anexos).map(([nome, xml]) => ({ nome, conteudo_base64: Buffer.from(xml).toString("base64") })),
  });
  // data-real: a API só aceita carimbo de até 5 minutos da hora dela
  const carimbo = String(Math.floor(Date.now() / 1000));
  const assinatura = assinaturaErrada ? "00".repeat(32) : createHmac("sha256", SEGREDO).update(`${carimbo}.${corpo}`).digest("hex");
  return request.post("/v1/entrada/xml", {
    headers: { "Content-Type": "application/json", "X-Nitrous-Timestamp": carimbo, "X-Nitrous-Signature": assinatura },
    data: corpo,
  });
}

test("entrada de XML por e-mail: endereço, e-mail do Worker, confirmação de remetente e histórico", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  await page.clock.setFixedTime(MEIO_DIA_FISCAL); // os XMLs são do DIA_FISCAL e a lista abre no mês do navegador
  const touch = Boolean(info.project.use.isMobile || info.project.use.hasTouch);
  const minimo = 44;
  const cadastro = await cadastrarConfirmado(page.request, "/v1/auth/cadastro", {
    data: { empresa: "Mercado Entrada XML", nome: "Admin Entrada", email: `entrada.xml.${info.project.name}.${Date.now()}@nitrous.test`, senha: SENHA },
  });
  expect(cadastro.ok(), await cadastro.text()).toBeTruthy();
  await page.goto("/");
  await fazerDepois(page);
  await page.goto("/fiscal/notas-compras");
  await page.getByTestId("importar-compras").click();
  await page.getByTestId("entrada-xml-compras").click();
  const janela = page.getByRole("dialog", { name: "Receber XML por e-mail" });
  await expect(janela).toBeVisible();
  await page.getByTestId("gerar-entrada-xml").click();
  const endereco = page.getByTestId("entrada-xml-endereco").locator("code");
  await expect(endereco).toContainText(/^xml-[a-z2-7]{16}@/);
  const para = (await endereco.textContent())!.trim();
  await expect(janela.getByText("Gmail", { exact: true })).toBeVisible();
  await expect(janela.getByText("Outlook", { exact: true })).toBeVisible();
  if (touch) {
    for (const id of ["copiar-entrada-xml", "girar-entrada-xml"]) {
      const caixa = await page.getByTestId(id).boundingBox();
      conferirAlturaDeToque(caixa!.height, id);
    }
    await verificaLayout(page, { minimo });
  }
  await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });

  // lista vazia: tudo espera conferência; só quem está na lista importa direto
  const vazia = await workerFalso(page.request, { para, de: "vendas@alfa.test", mensagem: "<e0@alfa.test>", anexos: { "n.xml": xmlNota("22333444000181", "Alfa Distribuidora Ltda", CNPJ_LOJA, "Mercado", 9100) } });
  expect((await vazia.json()).estado).toBe("aguardando_confirmacao");
  await page.getByTestId("remetentes-entrada-xml").fill("@alfa.test");
  await page.getByTestId("salvar-remetentes-entrada-xml").click();
  await expect(page.getByText("Remetentes salvos.")).toBeVisible();

  // assinatura errada: recusada, nada entra
  const ruim = await workerFalso(page.request, { para, de: "vendas@alfa.test", mensagem: "<e1@alfa.test>", anexos: { "n.xml": xmlNota("22333444000181", "Alfa Distribuidora Ltda", CNPJ_LOJA, "Mercado", 9101) } }, true);
  expect(ruim.status()).toBe(401);
  // e-mail certo
  const ok = await workerFalso(page.request, { para, de: "vendas@alfa.test", mensagem: "<e2@alfa.test>", anexos: { "n.xml": xmlNota("22333444000181", "Alfa Distribuidora Ltda", CNPJ_LOJA, "Mercado", 9101) } });
  expect(ok.status(), await ok.text()).toBe(200);
  expect((await ok.json()).importadas).toBe(1);
  // o mesmo e-mail com outro Message-ID: a nota repetida importa uma só vez
  const repetido = await workerFalso(page.request, { para, de: "vendas@alfa.test", mensagem: "<e3@alfa.test>", anexos: { "n.xml": xmlNota("22333444000181", "Alfa Distribuidora Ltda", CNPJ_LOJA, "Mercado", 9101) } });
  expect((await repetido.json()).duplicadas).toBe(1);

  // quem está fora da lista espera confirmação
  const fora = await workerFalso(page.request, { para, de: "golpe@outro.test", mensagem: "<e4@outro.test>", anexos: { "n.xml": xmlNota("22333444000181", "Beta Distribuidora Ltda", CNPJ_LOJA, "Mercado", 9102) } });
  expect((await fora.json()).estado).toBe("aguardando_confirmacao");

  // reabre a janela para recarregar o histórico
  await page.getByTestId("fechar-entrada-xml").click();
  await page.getByTestId("importar-compras").click();
  await page.getByTestId("entrada-xml-compras").click();
  const historico = page.getByTestId("entrada-xml-historico");
  await expect(historico).toContainText("ve***@alf***.test");
  await expect(historico).not.toContainText("vendas@alfa.test");
  await expect(historico.getByText("Nota fiscal").first()).toBeVisible(); // o assunto: é nele que vem o código de confirmação do Gmail
  await expect(historico).toContainText("Aguarda confirmação");
  if (touch) await verificaLayout(page, { minimo });
  await expect(page.getByTestId("confirmar-entrada-xml")).toHaveCount(2);
  await page.getByTestId("descartar-entrada-xml").last().click(); // a da lista vazia (mais antiga)
  await expect(page.getByTestId("confirmar-entrada-xml")).toHaveCount(1);
  await page.getByTestId("confirmar-entrada-xml").click();
  await expect(page.getByText("1 importada", { exact: true })).toBeVisible(); // o aviso; as linhas do histórico trazem mais texto
  await expect(historico).not.toContainText("Aguarda confirmação");
  await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });

  // as duas notas estão em Notas de compras
  await page.getByTestId("fechar-entrada-xml").click();
  const linhas = page.getByTestId("linha-nota-compra");
  await expect(linhas).toHaveCount(2);
  await expect(linhas.filter({ hasText: "Alfa Distribuidora Ltda" })).toHaveCount(1);
  await expect(linhas.filter({ hasText: "Beta Distribuidora Ltda" })).toHaveCount(1);
});
