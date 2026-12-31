import { expect, test } from "@playwright/test";
import { convidarEAceitarContador } from "./helpers/contador";
import { empresaPorApi } from "./helpers/api-empresa";
import { conferirAlturaDeToque, semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { hoje, somarMeses } from "./datas";
import { SENHA } from "./helpers/empresa";
import { CNPJ_LOJA, configFiscal } from "./helpers/nfse";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { xmlNota } from "./helpers/nfe-xml";

// CT-01 a CT-07: a empresa convida o contador; ele aceita (senha + 2FA), vê a carteira, baixa o pacote de XML, confere o SPED e fecha o mês;
// a empresa revoga e o acesso cai. Roda no computador e nos perfis de celular e tablet.

function mesAnterior() {
  return { ym: somarMeses(`${hoje().slice(0, 7)}-01`, -1).slice(0, 7) };
}

// NF-e de produção (tpAmb 1) no mês anterior, importada como emitida: é o que o pacote de XML leva.
function xmlContab(numero: number, ym: string) {
  return xmlNota(CNPJ_LOJA, "Contab E2E Ltda", "99999999000191", "Cliente Contab E2E Ltda", numero, {
    dia: `${ym}-10`, tpAmb: 1, crt: 3, tributacao: "normal", item: { codigo: `CT${numero}`, nome: "Produto contabilidade", ncm: "10063021" },
  });
}

const configLoja = configFiscal("Contab E2E Ltda", "Contab E2E", CNPJ_LOJA, { crt: 3 });

test("contabilidade: convite, aceite com 2FA, carteira, pacote, SPED, fechamento e revogação", async ({ page, request, browser }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const sufixo = `${Date.now().toString(36)}${info.project.name.replace(/\W/g, "")}`;
  const emailContador = `contador.${sufixo}@nitrous.test`;
  const { ym } = mesAnterior();

  // ---- preparo (API): empresa com NF-e de produção no mês anterior ----
  const { email, cabecalho: h } = await empresaPorApi(request, { prefixo: "dono", empresa: `Contab E2E ${sufixo}`, nome: "Dono Contab", base }, info);
  const cfg = await request.put(base + "/v1/fiscal/config", { headers: h, data: configLoja });
  expect(cfg.ok(), await cfg.text()).toBeTruthy();
  const imp = await request.post(base + "/v1/fiscal/nfe/importar-xml", { headers: h, multipart: { arquivos: { name: "nota.xml", mimeType: "text/xml", buffer: Buffer.from(xmlContab(900 + (Date.now() % 90), ym)) } } });
  expect(imp.ok(), await imp.text()).toBeTruthy();

  // ---- a empresa convida o contador pela tela e ele aceita com 2FA (outro navegador, outra sessão) ----
  const { ct, ctx } = await convidarEAceitarContador(page, request, browser, info, { email, senha: SENHA, emailContador });
  try {
    // ---- carteira ----
    await expect(ct.getByRole("heading", { name: "Carteira" })).toBeVisible();
    const card = ct.getByTestId("carteira-empresa").filter({ hasText: `Contab E2E ${sufixo}` });
    await expect(card).toHaveCount(1);
    await expect(card).toContainText("Lucro Presumido ou Real");
    await semRolagemLateral(ct, { referencia: "janela", tolerancia: 1 });
    await card.getByRole("button", { name: "Abrir empresa" }).click();

    // ---- pacote de XML ----
    await expect(ct.getByTestId("aba-arquivos")).toBeVisible();
    await ct.getByTestId("gerar-pacote").click();
    const baixar = ct.getByTestId("pacote-item").getByRole("button", { name: "Baixar ZIP" });
    await expect(baixar).toBeVisible({ timeout: 60_000 });
    const [dl] = await Promise.all([ct.waitForEvent("download"), baixar.click()]);
    expect(dl.suggestedFilename()).toMatch(/\.zip$/);
    // exportação contábil
    await ct.getByTestId("gerar-exportacao").click();
    await expect(ct.getByTestId("exportacao-item")).toBeVisible();
    await semRolagemLateral(ct, { referencia: "janela", tolerancia: 1 });

    // ---- SPED: a checagem aponta o que falta ----
    await ct.getByTestId("aba-sped").click();
    await ct.getByTestId("sped-checar").click();
    await expect(ct.getByTestId("sped-resultado")).toBeVisible();
    await expect(ct.getByTestId("sped-resultado")).toContainText("pendência");
    await semRolagemLateral(ct, { referencia: "janela", tolerancia: 1 });
    // EFD Contribuições (PIS/Cofins): a checagem devolve a apuração e as pendências, sem gerar arquivo
    await ct.getByTestId("contrib-conta-receita").fill("3.1.01");
    await ct.getByTestId("contrib-checar").click();
    await expect(ct.getByTestId("contrib-resultado")).toBeVisible();
    await expect(ct.getByTestId("contrib-resultado")).toContainText("PIS: contribuição");
    await semRolagemLateral(ct, { referencia: "janela", tolerancia: 1 });

    // ---- conferência (CT-08): apuração do ICMS e entradas e saídas por CFOP ----
    await ct.getByTestId("aba-conferencia").click();
    await expect(ct.getByTestId("conf-icms")).toBeVisible();
    await ct.getByTestId("conf-relatorio").selectOption("cfop");
    await expect(ct.getByTestId("conf-cfop")).toContainText("5102");
    await ct.getByTestId("conf-relatorio").selectOption("divergencias");
    await expect(ct.getByTestId("conf-divergencias")).toBeVisible();
    await semRolagemLateral(ct, { referencia: "janela", tolerancia: 1 });

    // ---- plano de contas (CT-06): código do contador para uma conta da empresa ----
    await ct.getByTestId("aba-plano").click();
    await expect(ct.getByTestId("depara-resumo")).toContainText("0 de");
    await ct.getByTestId("depara-contas").getByLabel(/^Código de /).first().fill("4.1.01");
    await ct.getByTestId("depara-salvar").click();
    await expect(ct.getByTestId("depara-resumo")).toContainText("1 de");
    await semRolagemLateral(ct, { referencia: "janela", tolerancia: 1 });

    // ---- layouts do Domínio e da Alterdata (CON-07): códigos do contador e geração ----
    await ct.getByTestId("aba-arquivos").click();
    const layouts = ct.getByTestId("exportacao-layouts");
    await expect(layouts).toBeVisible();
    await ct.getByTestId("abrir-codigos").click();
    const codigos = ct.getByTestId("codigos-contador");
    await expect(codigos).toBeVisible();
    await codigos.getByLabel("Usuário (Domínio)").fill("CONTADOR");
    await codigos.getByLabel(/^4\.1\.01/).fill("41");
    await ct.getByTestId("salvar-codigos").click();
    await expect(codigos.getByLabel(/^4\.1\.01/)).toHaveValue("41");
    await semRolagemLateral(ct);
    // toque: alvos de 44 px e campos de 16 px (sem zoom do iOS), em todos os perfis com toque
    const toque = info.project.use.isMobile || info.project.use.hasTouch || (info.project.use.viewport?.width ?? 1920) <= 1180;
    if (toque) {
      for (const alvo of [ct.getByTestId("gerar-layout"), ct.getByTestId("abrir-codigos"), ct.getByTestId("salvar-codigos"), ct.getByTestId("layout-escolha")]) {
        const caixa = await alvo.boundingBox();
        conferirAlturaDeToque(caixa?.height ?? 0, "alvo de toque");
      }
      const fonte = await codigos.getByLabel("Usuário (Domínio)").evaluate((el) => parseFloat(getComputedStyle(el).fontSize));
      expect(fonte).toBeGreaterThanOrEqual(16);
    }
    await ct.getByTestId("layout-escolha").selectOption("alterdata");
    await ct.getByTestId("gerar-layout").click();
    await expect(ct.getByTestId("layout-item").first()).toContainText("Alterdata");
    // as contas de apoio ainda não têm de-para: o arquivo não sai e a pendência aparece, sem estourar a largura
    await expect(ct.getByTestId("layout-item").first()).toContainText("sem código do contador");
    // UX-35: o total que a API manda como «300.00» aparece em reais brasileiros («R$ 300,00»), nunca com ponto de decimal
    await expect(ct.getByTestId("layout-item").first()).toContainText(/débitos e créditos R\$\s\d{1,3}(\.\d{3})*,\d{2}/);
    await expect(ct.getByTestId("layout-item").first()).not.toContainText(/R\$\s\d+\.\d{2}\b/);
    await semRolagemLateral(ct);

    // ---- pendências (CT-09): checklist e pedido à empresa (sem impedir o fechamento) ----
    await ct.getByTestId("aba-pendencias").click();
    await expect(ct.getByTestId("checklist")).toBeVisible();
    await expect(ct.getByTestId("check-notas_sem_xml")).toBeVisible();
    await ct.getByTestId("pend-titulo").fill("Enviar o comprovante da compra");
    await ct.getByTestId("pend-enviar").click();
    await expect(ct.getByTestId("pend-item")).toHaveCount(1);
    // anexo dos dois lados: o contador envia e baixa; a empresa é avisada no sino, vê e anexa o dela
    const pendencia = ct.getByTestId("pend-item");
    await pendencia.getByLabel("Arquivo do anexo").setInputFiles({ name: "modelo-do-recibo.pdf", mimeType: "application/pdf", buffer: Buffer.from("%PDF-1.4 contador") });
    const baixado = ct.waitForEvent("download");
    await pendencia.getByRole("button", { name: "modelo-do-recibo.pdf" }).click();
    if (info.project.use.hasTouch) {
      // no toque o PDF abre a folha de documento do app; o arquivo sai por «Baixar arquivo»
      const folha = ct.getByRole("dialog", { name: "Imprimir e compartilhar" });
      await folha.getByRole("button", { name: "Baixar arquivo" }).click();
      await folha.getByRole("button", { name: "Fechar", exact: true }).click();
      await expect(folha).toHaveCount(0);
    }
    expect((await baixado).suggestedFilename()).toBe("modelo-do-recibo.pdf");
    const sino = await request.get(base + "/v1/notificacoes?per_page=50", { headers: h });
    expect(await sino.text()).toContain("modelo-do-recibo.pdf");
    await page.goto("/configuracoes/contabilidade");
    const daEmpresa = page.getByTestId("contab-pendencias");
    await expect(daEmpresa.getByRole("button", { name: "modelo-do-recibo.pdf" })).toBeVisible();
    await daEmpresa.getByLabel("Arquivo do anexo").setInputFiles({ name: "comprovante-com-um-nome-bem-comprido-para-nao-estourar-a-largura-da-tela.pdf", mimeType: "application/pdf", buffer: Buffer.from("%PDF-1.4 empresa") });
    await expect(daEmpresa.getByRole("button", { name: /^comprovante-com-um-nome/ })).toBeVisible();
    await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
    await ct.getByTestId("pend-resolver").click();
    await expect(ct.getByTestId("pend-item")).toContainText("Resolvida");
    await semRolagemLateral(ct, { referencia: "janela", tolerancia: 1 });

    // ---- fechamento ----
    await ct.getByTestId("aba-fechamento").click();
    await expect(ct.getByTestId("area-vendas")).toHaveText("Aberto");
    await ct.getByTestId("fechar-periodo").click();
    const { celular } = perfil(info);
    if (celular) {
      // CEL-15B: fechar o mês pede confirmação com trava de 500 ms no celular
      await ct.getByRole("dialog", { name: "Fechar o período?" }).getByRole("button", { name: "Fechar o mês" }).click();
    }
    // o SPED ainda não foi gerado: pede confirmação
    await ct.getByRole("button", { name: "Fechar mesmo assim" }).click();
    if (celular) {
      await ct.getByRole("dialog", { name: "Fechar o período com pendências?" }).getByRole("button", { name: "Fechar mesmo assim" }).click();
    }
    await expect(ct.getByTestId("area-vendas")).toContainText("Fechado até");
    await expect(ct.getByTestId("area-estoque")).toContainText("Fechado até");

    // a empresa vê o que o contador fez e o fechamento no cadastro dela
    await page.goto("/configuracoes/contabilidade");
    await expect(page.getByText("Fechou o período").first()).toBeVisible();
    await expect(page.getByText("Baixou o pacote de XML").first()).toBeVisible();

    // ---- a empresa revoga: o contador perde o acesso na hora ----
    await page.getByRole("button", { name: "Revogar acesso" }).click();
    await page.getByRole("button", { name: "Revogar acesso" }).last().click();
    await expect(page.getByTestId("contab-status")).toHaveText("Acesso revogado");
    await ct.reload();
    await expect(ct.getByRole("alert")).toContainText("não está mais na sua carteira");
  } finally {
    await ctx.close();
  }
});
