import { expect, test } from "@playwright/test";
import { destinatarioUnico, emailsPara, mensagemDoEmail } from "./helpers/mailpit";
import { conferirAlturaDeToque, verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { cnpjUnico, configFiscal, configNfse } from "./helpers/nfse";

// NFSE-02: enviar a NFS-e aprovada ao tomador por e-mail (PDF do DANFSe e XML), como a NF-e. A API fala com o Mailpit: nada real sai.
// Roda no desktop e nos 5 perfis de toque, sem rolagem lateral e com alvos de 44 px.

test("NFS-e: enviar por e-mail (PDF e XML), histórico e reenvio", async ({ page }, info) => {
  const { toque: touch, celular } = perfil(info);
  const abrirEmail = async () => {
    if (celular) {
      // CEL-15B: no celular «Enviar por e-mail» fica na folha «Mais ações»
      await page.getByRole("button", { name: "Mais ações" }).click();
      await page.getByRole("button", { name: "Enviar por e-mail" }).click();
    } else {
      await page.getByRole("button", { name: /Compartilhar/ }).click();
      await page.getByTestId("enviar-email").click();
    }
  };
  const email = emailUnico("email.nfse", info);
  await cadastrarEmpresa(page, "Serviços Email NFSe", email, { nome: "Admin Email" });
  const { put, post } = await apiLogada(page.request, email);
  await put("/fiscal/config", configFiscal("Serviços Email Ltda", "Serviços Email", cnpjUnico()));
  // o emissor simulado lembra os IdDPS (CNPJ, série e número) de todas as empresas enquanto a API está no ar: CNPJ e série próprios por rodada
  await put("/fiscal/nfse/config", configNfse());
  const nota = await post("/fiscal/nfse", { descricao: "Consultoria em sistemas", codigo_tributacao: "010101", valor_servicos: "800.00", aliquota_iss: "2.00", tomador: { documento: "11444777000161", nome: "Comercial Serra Ltda" } });
  await page.goto(`/fiscal/nfse/${nota.id}`);

  // rascunho: o envio está desligado
  if (celular) {
    await page.getByRole("button", { name: "Mais ações" }).click();
    await expect(page.getByRole("button", { name: "Enviar por e-mail" })).toHaveCount(0);
    await page.keyboard.press("Escape");
  } else {
    await page.getByRole("button", { name: /Compartilhar/ }).click();
    await expect(page.getByTestId("enviar-email")).toBeDisabled();
    await page.keyboard.press("Escape");
  }
  await post(`/fiscal/nfse/${nota.id}/emitir`, {});
  await page.reload();

  // UX-39: o cadastro antigo guardou «Fulano <a@b.com>» no tomador. O campo abre só com o endereço e o «Enviar» já está ativo;
  // digitar um endereço incompleto mostra o motivo (a API não grava mais esse formato, então a leitura é trocada aqui).
  const rotaNota = `**/v1/fiscal/nfse/${nota.id}`;
  await page.route(rotaNota, async (rota) => {
    if (rota.request().method() !== "GET") return rota.fallback();
    const resposta = await rota.fetch();
    const corpo = await resposta.json();
    corpo.tomador = { ...corpo.tomador, email: "Fulano <a@b.com>" };
    await rota.fulfill({ response: resposta, json: corpo });
  });
  await page.reload();
  await abrirEmail();
  await expect(page.getByTestId("email-para")).toHaveValue("a@b.com");
  await expect(page.getByTestId("enviar-email-nota")).toBeEnabled();
  await page.getByTestId("email-para").fill("a@");
  await expect(page.getByTestId("enviar-email-nota")).toBeDisabled();
  await expect(page.getByTestId("email-para")).toHaveAccessibleDescription("Digite só o endereço, como nome@empresa.com.br");
  await expect(page.getByText("Digite só o endereço, como nome@empresa.com.br")).toBeVisible();
  // no toque a folha sai da própria entrada do histórico depois de fechar (history.back assíncrono): recarregar antes disso aborta o
  // reload. A entrada de baixo pode ser a do menu «Compartilhar», por isso se espera a chave da folha sair, e não ficar vazia
  const folha = () => page.evaluate(() => (history.state?.nitrousLayer ?? null) as string | null);
  const aberta = await folha();
  await page.getByTestId("email-para").blur(); // «a@» deixa a lista de domínios aberta, e o primeiro Esc seria dela (EMAIL-63)
  await page.keyboard.press("Escape");
  if (aberta) await expect.poll(folha).not.toBe(aberta);
  await page.unroute(rotaNota);
  await page.reload();

  const para = destinatarioUnico("tomador-nfse");
  await abrirEmail();
  // DUP-161: o botão só habilita com e-mail completo («a@» não vale; «a@b.com» vale)
  await page.getByTestId("email-para").fill("a@");
  await expect(page.getByTestId("enviar-email-nota")).toBeDisabled();
  await page.getByTestId("email-para").fill("a@b.com");
  await expect(page.getByTestId("enviar-email-nota")).toBeEnabled();
  await page.getByTestId("email-para").fill(para);
  if (touch) {
    await verificaLayout(page, { minimo: 44, navegacao: ".top, .gv" });
    // alvos de toque do modal: campo e botão de enviar com pelo menos 44 px
    for (const alvo of ["email-para", "enviar-email-nota"]) {
      const caixa = await page.getByTestId(alvo).boundingBox();
      conferirAlturaDeToque(caixa?.height ?? 0, `${alvo} com 44 px`);
    }
  }
  await page.getByTestId("enviar-email-nota").click();
  await expect(page.getByTestId("email-para")).toBeHidden();

  // o e-mail chegou ao Mailpit com o XML e o PDF anexos
  let id = "";
  await expect.poll(async () => (id = (await emailsPara(page.request, para))[0]?.ID ?? ""), { timeout: 20_000 }).not.toBe("");
  const msg = await mensagemDoEmail(page.request, id);
  const nomes = msg.Attachments.map((a) => a.FileName).sort();
  expect(nomes).toHaveLength(2);
  expect(nomes.some((n) => n.endsWith(".pdf"))).toBeTruthy();
  expect(nomes.some((n) => n.endsWith(".xml"))).toBeTruthy();

  // reenvio só com o XML: segunda linha no histórico
  await abrirEmail();
  await page.getByTestId("email-para").fill(para);
  await page.getByLabel("Anexar o PDF do DANFSe").uncheck();
  await page.getByTestId("enviar-email-nota").click();
  await expect(page.getByTestId("email-para")).toBeHidden();
  await page.getByRole("tab", { name: "Envios" }).click();
  await expect(page.getByTestId("lista-envios").locator("li")).toHaveCount(2);
  await expect(page.getByTestId("lista-envios")).toContainText(para);
  if (touch) await verificaLayout(page, { minimo: 44, navegacao: ".top, .gv" });
});
