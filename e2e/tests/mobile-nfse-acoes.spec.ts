import { expect, test, type Page } from "@playwright/test";
import { confirmarEnvio } from "./helpers/confirmar-envio";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { verificaLayout } from "./helpers/layout";
import { cnpjUnico, configFiscal, configNfse } from "./helpers/nfse";
import { perfil } from "./helpers/perfil";

// nfse-55: substituição de NFS-e, envio por WhatsApp com link, impressão e XML em lote e dados de obra. As duas opções da loja
// nascem desligadas. Roda no desktop e nos 5 perfis de toque; o emissor é o simulado e nada é enviado a ninguém.

const conferir = async (page: Page, toque: boolean) => {
  if (toque) await verificaLayout(page, { minimo: 44, navegacao: ".top, .gv" });
};

test("NFS-e: substituir, enviar o link por WhatsApp, imprimir e exportar em lote, e dados de obra", async ({ page }, info) => {
  const { toque, celular } = perfil(info);
  const email = emailUnico("acoes.nfse", info);
  await cadastrarEmpresa(page, "Serviços Ações NFSe", email, { nome: "Admin Ações" });
  const { get, put, post } = await apiLogada(page.request, email);
  await put("/fiscal/config", configFiscal("Serviços Ações Ltda", "Serviços Ações", cnpjUnico()));
  await put("/fiscal/nfse/config", configNfse());
  const notas: { id: string }[] = [];
  for (const valor of ["800.00", "350.00"]) {
    const n = await post("/fiscal/nfse", { descricao: "Instalação de equipamento", codigo_tributacao: "010101", valor_servicos: valor, aliquota_iss: "2.00", tomador: { documento: "11444777000161", nome: "Comercial Serra Ltda", telefone: "71999990000" } });
    await post(`/fiscal/nfse/${n.id}/emitir`, {});
    notas.push(n);
  }

  // desligada por padrão: a nota aprovada não oferece a substituição
  await page.goto(`/fiscal/nfse/${notas[0].id}`);
  if (celular) {
    // CEL-15B: no celular as ações secundárias da nota ficam na folha «Mais ações»
    await page.getByRole("button", { name: "Mais ações" }).click();
    await expect(page.getByRole("button", { name: "Cancelar NFS-e" })).toBeVisible();
    await expect(page.getByRole("button", { name: "Substituir NFS-e" })).toHaveCount(0);
  } else {
    await page.getByTestId("menu-editar").click();
    await expect(page.getByTestId("cancelar-nfse")).toBeVisible();
    await expect(page.getByTestId("substituir-nfse")).toHaveCount(0);
  }

  // o administrador liga as duas opções na tela
  await page.goto("/fiscal/nfse/configuracoes");
  await page.getByTestId("nfse-avancar").click();
  await page.getByRole("button", { name: "Configurar depois" }).click();
  for (const teste of ["config-substituicao", "config-obra"]) {
    const chave = page.getByTestId(teste).getByRole("switch");
    await expect(chave).not.toBeChecked();
    await chave.click();
    await page.getByRole("button", { name: "Ativar", exact: true }).click();
    await expect(chave).toBeChecked();
  }
  await conferir(page, toque);

  // lista: um PDF e um ZIP das notas marcadas
  await page.goto("/fiscal/nfse");
  if (celular) {
    // CEL-15B: no celular a seleção em lote abre por «Mais ações» → «Selecionar notas»
    await page.getByRole("button", { name: "Mais ações" }).click();
    await page.getByRole("button", { name: "Selecionar notas" }).click();
    await page.getByRole("button", { name: "Selecionar todas" }).click();
    const respPdf = page.waitForResponse((r) => new URL(r.url()).pathname === "/v1/fiscal/nfse/danfse/pdf" && r.request().method() === "POST");
    await page.getByTestId("imprimir-selecionadas").click();
    expect((await respPdf).status()).toBe(200);
    const folha = page.getByRole("dialog", { name: "Imprimir e compartilhar" });
    await expect(folha).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(folha).toHaveCount(0);
    await page.getByRole("button", { name: "Mais ações do lote" }).click();
    const respZip = page.waitForResponse((r) => new URL(r.url()).pathname === "/v1/fiscal/nfse/xmls" && r.request().method() === "POST");
    await page.getByRole("button", { name: "Exportar XMLs" }).click();
    expect((await respZip).status()).toBe(200);
  } else {
    await page.getByLabel("Selecionar todas").check();
    for (const [item, rota] of [["imprimir-selecionadas", "/v1/fiscal/nfse/danfse/pdf"], ["exportar-xmls-nfse", "/v1/fiscal/nfse/xmls"]]) {
      await page.getByRole("button", { name: /Mais/ }).click();
      const resposta = page.waitForResponse((r) => new URL(r.url()).pathname === rota && r.request().method() === "POST");
      await page.getByTestId(item).click();
      expect((await resposta).status()).toBe(200);
      // no toque, o PDF abre a folha de compartilhar depois que o blob chega; esperar abrir e fechar antes da próxima ação
      if (toque && item === "imprimir-selecionadas") {
        const folha = page.getByRole("dialog", { name: "Imprimir e compartilhar" });
        await expect(folha).toBeVisible();
        await page.keyboard.press("Escape");
        await expect(folha).toHaveCount(0);
      }
    }
  }
  await conferir(page, toque);

  // substituir pela tela
  await page.goto(`/fiscal/nfse/${notas[0].id}`);
  if (celular) {
    await page.getByRole("button", { name: "Mais ações" }).click();
    await page.getByRole("button", { name: "Substituir NFS-e" }).click();
  } else {
    await page.getByTestId("menu-editar").click();
    await page.getByTestId("substituir-nfse").click();
  }
  await expect(page.getByTestId("confirmar-substituicao")).toBeDisabled();
  await page.getByTestId("motivo-substituicao").selectOption("99");
  await page.getByLabel("Justificativa da substituição").fill("Valor do serviço informado errado");
  await page.getByTestId("confirmar-substituicao").click();
  await expect(page).toHaveURL(/\/fiscal\/nfse\/[^/]+\/editar$/);
  await expect(page.getByTestId("form-substitui")).toBeVisible();
  await conferir(page, toque);
  await page.getByTestId("salvar-emitir-nfse").click();
  // no celular a pergunta também diz o ambiente
  if (celular) await confirmarEnvio(page, "Emitir a nota substituta?", "Emitir e substituir");
  else await page.getByRole("button", { name: "Emitir e substituir" }).click();
  await expect(page.getByTestId("nota-substitui")).toBeVisible();
  await expect.poll(async () => (await get(`/fiscal/nfse/${notas[0].id}`)).status).toBe("cancelada");
  await conferir(page, toque);
  const nova = page.url().split("/").pop()!;

  // WhatsApp: o link público do DANFSe abre sem login; a mensagem só sai se a pessoa tocar em enviar no aplicativo dela
  await page.context().route("https://wa.me/**", (r) => r.fulfill({ contentType: "text/html", body: "<p>WhatsApp</p>" }));
  if (celular) {
    await page.getByRole("button", { name: "Mais ações" }).click();
    await page.getByRole("button", { name: "Enviar por WhatsApp" }).click();
  } else {
    await page.getByRole("button", { name: /Compartilhar/ }).click();
  }
  const aba = toque ? undefined : page.context().waitForEvent("page");
  if (!celular) await page.getByTestId("enviar-whatsapp").click();
  let destino = "";
  if (aba) {
    const p = await aba;
    await expect.poll(() => p.url()).toContain("wa.me");
    destino = p.url();
    await p.close();
  } else {
    destino = (await page.locator(".documento-acoes").getByRole("link", { name: "WhatsApp" }).getAttribute("href"))!;
  }
  const link = new URL(destino).searchParams.get("text")!.match(/https?:\/\/\S+/)![0];
  const pdf = await page.request.get(new URL(link).pathname);
  expect(pdf.status()).toBe(200);
  expect(pdf.headers()["content-type"]).toContain("application/pdf");
  expect((await get(`/fiscal/nfse/${nova}/link`)).situacao).toBe("ativo");

  // obra: o código de construção civil mostra e cobra os dados
  await page.goto("/fiscal/nfse/novo");
  if (celular) {
    // CEL-15B: no celular o formulário é dividido nas partes Dados, Tomador, Serviço e Valores
    await page.getByRole("tab", { name: "Serviço" }).click();
    await page.getByTestId("nfse-descricao").fill("Reforma da fachada");
    await page.getByRole("tab", { name: "Valores" }).click();
    await page.getByTestId("nfse-valor").fill("500,00");
    await page.getByRole("tab", { name: "Serviço" }).click();
  } else {
    await page.getByTestId("nfse-descricao").fill("Reforma da fachada");
    await page.getByTestId("nfse-valor").fill("500,00");
  }
  await expect(page.getByTestId("nfse-obra")).toHaveCount(0);
  await page.getByTestId("nfse-codigo").fill("070501");
  await expect(page.getByTestId("nfse-obra")).toBeVisible();
  await expect(page.getByTestId("avisos-form")).toContainText("Dados da obra");
  await page.getByLabel("Identificar a obra por").selectOption("endereco");
  await page.getByLabel("CEP da obra").fill("01001000");
  await page.getByLabel("Logradouro da obra").fill("Praça da Sé");
  await page.getByLabel("Número da obra no logradouro").fill("1");
  await page.getByLabel("Bairro da obra").fill("Sé");
  await expect(page.getByTestId("avisos-form")).not.toContainText("Dados da obra");
  await conferir(page, toque);
  await page.getByTestId("salvar-nfse").click();
  await expect(page.getByTestId("nota-obra")).toContainText("Praça da Sé");
});

// rtc-55: o IBS/CBS na NFS-e de produção nasce desligado, mostra a partir de quando é obrigatório e só o administrador liga.
test("NFS-e: IBS/CBS em produção nasce desligado, com as datas de obrigatoriedade", async ({ page }, info) => {
  const toque = perfil(info).toque;
  const email = emailUnico("ibscbs.nfse", info);
  await cadastrarEmpresa(page, "Serviços IBS NFSe", email, { nome: "Admin IBS" });
  const { get, put } = await apiLogada(page.request, email);
  await put("/fiscal/config", configFiscal("Serviços IBS Ltda", "Serviços IBS", cnpjUnico()));
  await put("/fiscal/nfse/config", configNfse());

  await page.goto("/fiscal/nfse/configuracoes");
  await page.getByTestId("nfse-avancar").click();
  await page.getByRole("button", { name: "Configurar depois" }).click();
  await expect(page.getByTestId("nfse-ibscbs-prazos")).toContainText("01/01/2027");
  await expect(page.getByTestId("nfse-ibscbs-prazos")).toContainText("Ato Conjunto");
  // a loja do teste é do Simples: a tela diz que a nota de produção sai sem o grupo
  await expect(page.getByTestId("config-ibscbs")).toContainText("é emitida sem o IBS e a CBS");
  const chave = page.getByTestId("config-ibscbs").getByRole("switch");
  await expect(chave).not.toBeChecked();
  await chave.click();
  await page.getByRole("button", { name: "Ativar", exact: true }).click();
  await expect(chave).toBeChecked();
  await expect.poll(async () => (await get("/fiscal/nfse/config")).ibscbs_modo).toBe("emitir");
  await conferir(page, toque);
  await chave.click();
  await expect(chave).not.toBeChecked();
});

// nfse102-56: o leiaute 1.02 nasce desligado nos dois ambientes; só o administrador liga, e a nota sai na versão escolhida.
test("NFS-e: leiaute 1.02 nasce desligado e vale por ambiente", async ({ page }, info) => {
  const toque = perfil(info).toque;
  const email = emailUnico("leiaute.nfse", info);
  await cadastrarEmpresa(page, "Serviços Leiaute NFSe", email, { nome: "Admin Leiaute" });
  const { cabecalho, get, put, post } = await apiLogada(page.request, email);
  await put("/fiscal/config", configFiscal("Serviços Leiaute Ltda", "Serviços Leiaute", cnpjUnico()));
  await put("/fiscal/nfse/config", configNfse());
  // competência fixa: no 1.02 o Simples só passa a precisar do IBS/CBS a partir de 2027 (E0855)
  const emitida = async () => {
    const n = await post("/fiscal/nfse", { descricao: "Instalação de equipamento", codigo_tributacao: "010101", valor_servicos: "100.00", aliquota_iss: "2.00", competencia: "2026-12-01" });
    expect((await post(`/fiscal/nfse/${n.id}/emitir`, {})).status).toBe("aprovada");
    return (await page.request.get(`/v1/fiscal/nfse/${n.id}/xml`, { headers: cabecalho })).text();
  };
  expect(await emitida()).toContain('versao="1.01"');

  await page.goto("/fiscal/nfse/configuracoes");
  await page.getByTestId("nfse-avancar").click();
  await page.getByRole("button", { name: "Configurar depois" }).click();
  const homologacao = page.getByTestId("config-leiaute102-homologacao").getByRole("switch");
  const producao = page.getByTestId("config-leiaute102-producao").getByRole("switch");
  await expect(homologacao).not.toBeChecked();
  await expect(producao).not.toBeChecked();
  // produção fica indisponível, com o motivo, até o endereço do 1.02 ser confirmado
  await expect(producao).toBeDisabled();
  await expect(page.getByTestId("config-leiaute102-producao")).toContainText("ainda não foi confirmado");
  await homologacao.click();
  await expect(page.getByText("(E0855)")).toBeVisible();
  await page.getByRole("button", { name: "Ativar", exact: true }).click();
  await expect(homologacao).toBeChecked();
  await expect(producao).not.toBeChecked();
  expect(await get("/fiscal/nfse/config")).toMatchObject({ leiaute102_homologacao: true, leiaute102_producao: false });
  await conferir(page, toque);
  expect(await emitida()).toContain('versao="1.02"');
  await homologacao.click();
  await expect(homologacao).not.toBeChecked();
});

// natureza-56: a chave de IBS/CBS da homologação nasce desligada e deixa testar o 1.02 no regime normal sem tocar na produção.
test("NFS-e: IBS/CBS só na homologação", async ({ page }, info) => {
  const toque = perfil(info).toque;
  const email = emailUnico("homolog.ibs", info);
  await cadastrarEmpresa(page, "Serviços Homologação IBS", email, { nome: "Admin Homologação" });
  const { get, put } = await apiLogada(page.request, email);
  await put("/fiscal/config", configFiscal("Serviços Homologação Ltda", "Serviços Homologação", cnpjUnico()));
  await put("/fiscal/nfse/config", configNfse());

  await page.goto("/fiscal/nfse/configuracoes");
  await page.getByTestId("nfse-avancar").click();
  await page.getByRole("button", { name: "Configurar depois" }).click();
  const chave = page.getByTestId("config-ibscbs-homologacao").getByRole("switch");
  await expect(chave).not.toBeChecked();
  await chave.click();
  await page.getByRole("button", { name: "Ativar", exact: true }).click();
  await expect(chave).toBeChecked();
  await expect(page.getByTestId("config-ibscbs").getByRole("switch")).not.toBeChecked();
  expect(await get("/fiscal/nfse/config")).toMatchObject({ ibscbs_homologacao: true, ibscbs_producao: false, ibscbs_modo: "nenhum" });
  await conferir(page, toque);
  await chave.click();
  await expect(chave).not.toBeChecked();
});
