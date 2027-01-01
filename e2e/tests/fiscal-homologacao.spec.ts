import { fecharFolha } from "./helpers/esperas";
import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { certificadoA1Teste } from "./helpers/certificado";
import { confirmarEnvio } from "./helpers/confirmar-envio";
import { semRolagemLateral, emTodasAsLarguras } from "./helpers/layout";
import { emailUnico, cadastrarEmpresa } from "./helpers/empresa";
import { vigiarErrosDaPagina } from "./helpers/erros-pagina";
import { TEMPO } from "./helpers/tempos";

// A1 autoassinado exclusivamente de teste (helpers/certificado.ts). API obrigatoriamente com emissor simulado.
const arquivoA1 = () => {
  const { base64, senha } = certificadoA1Teste({ senha: "teste-homologacao-nitrous" });
  return { arquivo: base64, senha };
};

async function preparar(page: Page, info: Pick<TestInfo, "project">) {
  const email = emailUnico("homologacao", info);
  const senha = "senha-e2e-homologacao-123";
  await cadastrarEmpresa(page, "Mercado homologação", email, { nome: "Admin homologação", senha });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha } });
  expect(login.ok()).toBeTruthy();
  const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const config = {
    razao_social: "Mercado homologação BA", cnpj: "11222333000181", fantasia: "Mercado", ie: "123456789", im: "", cnae: "4711302", crt: 1,
    cep: "40020000", logradouro: "Rua de Teste", numero: "1", complemento: "", bairro: "Centro", cidade: "Salvador", uf: "BA", codigo_municipio: "2927408", telefone: "", email,
    nfe: { ambiente: 2, serie: 1, ultimo: 0, icms_fora_base_piscofins: false, danfe_simplificado: false, info_complementar: "" },
    nfce: { ambiente: 2, serie: 2, ultimo: 0, id_token_homologacao: "000001", id_token_producao: "000002", info_complementar: "" },
    csc_homologacao: "12345678901234567890123456789012", csc_producao: "98765432109876543210987654321098", xml_autorizados: [],
  };
  const salvar = async () => {
    const r = await page.request.put("/v1/fiscal/config", { headers, data: config });
    expect(r.ok(), await r.text()).toBeTruthy();
  };
  await page.goto("/fiscal/auxiliares");
  await page.getByRole("tab", { name: "Certificado digital", exact: true }).click();
  return { headers, config, salvar };
}

test("Homologação: lista pendências sem emitir, roda em um clique e conserva resultados após reload", async ({ browser }, { project }) => {
  const { viewport, hasTouch, isMobile, deviceScaleFactor } = project.use;
  const page = await browser.newPage({ viewport, hasTouch, isMobile, deviceScaleFactor });
  test.setTimeout(TEMPO.fluxo);
  const { erros } = vigiarErrosDaPagina(page);
  try {
    const { headers, salvar } = await preparar(page, { project });
    const card = page.getByTestId("cartao-homologacao");
    await expect(card).toBeVisible();
    await card.getByRole("button", { name: "Verificar pré-checagem" }).click();
    await expect(card.getByText("Falta preparar esta loja")).toBeVisible();
    await expect(card.getByText("Envie um certificado A1 dentro da validade.")).toBeVisible();
    await salvar();
    const r = await page.request.put("/v1/fiscal/certificado", { headers, data: arquivoA1() });
    expect(r.ok(), await r.text()).toBeTruthy();
    await card.getByTestId("rodar-homologacao").click();
    // no celular, o roteiro pergunta antes de emitir na SEFAZ
    if (hasTouch && viewport!.width < 768) await confirmarEnvio(page, "Rodar o roteiro de homologação?", "Rodar roteiro");
    await expect(card.getByText("Roteiro concluído", { exact: true })).toBeVisible({ timeout: 30_000 });
    await expect(card.getByText("Simulação sem valor fiscal", { exact: false })).toBeVisible();
    await expect(card.getByTestId("resultado-homologacao").locator("li")).toHaveCount(9);
    await expect(card.getByText("Inutilizar numeração de teste")).toHaveCount(0);
    await expect(card.getByText("cStat 135", { exact: false })).toHaveCount(3);
    await page.reload();
    await page.getByRole("tab", { name: "Certificado digital", exact: true }).click();
    await expect(page.getByTestId("resultado-homologacao").getByText("Roteiro concluído", { exact: true })).toBeVisible();
    // Trocar o ambiente na própria tela recupera o contador de Produção, ainda zero.
    await page.getByRole("tab", { name: "Configurações", exact: true }).click();
    await expect(page.getByLabel("Última NF-e emitida", { exact: true })).toHaveValue("1");
    await expect(page.getByLabel("Última NFC-e emitida", { exact: true })).toHaveValue("1");
    await page.getByLabel("Ambiente da NF-e", { exact: true }).selectOption("1");
    await page.getByLabel("Ambiente da NFC-e", { exact: true }).selectOption("1");
    await expect(page.getByLabel("Última NF-e emitida", { exact: true })).toHaveValue("0");
    await expect(page.getByLabel("Última NFC-e emitida", { exact: true })).toHaveValue("0");
    const inutilizar = () => page.request.post("/v1/fiscal/nfe/inutilizar", { headers, data: { serie: 1, inicial: 900, final: 900, justificativa: "Teste de separação das bases por ambiente" } });
    // X-58: a Bahia não recebe mais a inutilização (Ajuste SINIEF 38/2026 e 40/2026, desde 11/11/2026): a API recusa nos dois ambientes.
    const inutHomologacao = await inutilizar();
    expect(inutHomologacao.status()).toBe(422);
    expect(await inutHomologacao.text()).toContain("Ajuste SINIEF 38/2026 e 40/2026");
    const salvou = page.waitForResponse((r) => r.url().includes("/fiscal/config") && r.request().method() === "PUT");
    await page.getByTestId("salvar-config-fiscal").click();
    await page.getByRole("button", { name: "Passar para Produção", exact: true }).click();
    expect((await salvou).ok()).toBeTruthy();
    // Em Produção a recusa é a mesma.
    const inutilizou = await inutilizar();
    expect(inutilizou.status()).toBe(422);
    const tamanho = page.viewportSize()!;
    const larguras = hasTouch ? [tamanho.width] : [1366, 1920];
    const conferirTamanhos = async (conferir: () => Promise<void>, fechar?: () => Promise<void>) => {
      await emTodasAsLarguras(page, async () => {
        await conferir();
        await semRolagemLateral(page, { referencia: "janela", repetir: true });
        if (fechar) await fecharFolha(page, fechar);
      }, { larguras, altura: tamanho.height });
    };
    await page.getByRole("tab", { name: "Certificado digital", exact: true }).click();
    await conferirTamanhos(async () => {
      await expect(card.getByTestId("resultado-homologacao").locator("li")).toHaveCount(9);
    });
    for (const rota of ["nfe", "nfce"]) {
      await page.goto("/fiscal/" + rota);
      await conferirTamanhos(async () => {
        await page.getByRole("button", { name: /Mais ações/ }).click();
        await expect(page.getByTestId("abrir-inutilizar")).toHaveCount(0);
        await page.getByTestId("abrir-historico-inutilizacoes").click();
        // só a janela aberta: a da largura anterior ainda pode estar saindo da tela
        await expect(page.getByRole("dialog", { name: /^Numerações inutilizadas/ }).getByText(/A SEFAZ-BA não exige mais a inutilização/)).toBeVisible();
        await expect(page.getByTestId("confirmar-inutilizacao")).toHaveCount(0);
        if (rota === "nfe") {
          // Sem inutilização possível na Bahia, a lista de numerações inutilizadas fica vazia e o relatório de números pulados assume.
          await expect(page.getByText("Nenhuma numeração inutilizada nesta loja.")).toBeVisible();
          await expect(page.getByTestId("sem-numeros-pulados")).toBeVisible();
        }
      }, () => page.getByRole("dialog", { name: /^Numerações inutilizadas/ }).getByRole("button", { name: "Fechar", exact: true }).last().click());
    }
    expect(erros).toEqual([]);
  } finally { await page.close(); }
});

test("Homologação: recusa produção e para na rejeição da primeira emissão", async ({ browser }, { project }) => {
  const { viewport, hasTouch, isMobile, deviceScaleFactor } = project.use;
  const page = await browser.newPage({ viewport, hasTouch, isMobile, deviceScaleFactor });
  try {
    const { headers, config, salvar } = await preparar(page, { project });
    config.nfce.ambiente = 1;
    await salvar();
    let r = await page.request.post("/v1/fiscal/homologacao", { headers });
    expect(r.status()).toBe(409);
    expect(await r.text()).toContain("tpAmb=2");
    config.nfce.ambiente = 2;
    config.razao_social = "SIMULAR REJEICAO HOMOLOGACAO";
    await salvar();
    r = await page.request.put("/v1/fiscal/certificado", { headers, data: arquivoA1() });
    expect(r.ok(), await r.text()).toBeTruthy();
    await page.getByTestId("rodar-homologacao").click();
    if (hasTouch && viewport!.width < 768) await confirmarEnvio(page, "Rodar o roteiro de homologação?", "Rodar roteiro");
    const result = page.getByTestId("resultado-homologacao");
    await expect(result.getByText("Roteiro interrompido no primeiro erro")).toBeVisible();
    await expect(result.getByText("cStat 778", { exact: false })).toBeVisible();
    await expect(result.getByText("Aguardando", { exact: false })).toHaveCount(6);
  } finally { await page.close(); }
});
