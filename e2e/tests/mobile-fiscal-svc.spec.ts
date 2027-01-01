import { expect, test, type Locator, type Page, type TestInfo } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { conferirAlturaDeToque, emTodasAsLarguras, semRolagemLateral, verificaNaTela } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { destinatarioFiscal } from "./helpers/destinatario";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { CNPJ_LOJA, INFO_NFE_SIMPLES, configFiscal } from "./helpers/nfse";
import { confirmarEnvioNoCelular, emitirNota, situacaoDaNota } from "./helpers/nota-celular";

// Pacote svc-55: NF-e pelo servidor de contingência (SVC). A chave da empresa em Fiscal › Configurações (desligada por padrão),
// a oferta na nota sem resposta da SEFAZ, a justificativa com confirmação, o aviso na nota nova e o selo na lista.
// Emissor simulado: a razão social «SIMULAR INDISPONIBILIDADE» derruba só a SEFAZ da UF; o servidor reserva responde.

const JUSTIFICATIVA = "SEFAZ de Sao Paulo sem resposta desde as onze horas";

/** Empresa com uma NF-e em rascunho; «config» troca a razão social (é ela que liga as quedas do emissor simulado). */
async function preparar(page: Page, info: TestInfo) {
  const api = await empresaPorApi(page.request, { prefixo: "svc55", empresa: "Contingencia E2E", nome: "Dono Contingencia", base, verificarGet: true }, info);
  const config = (razao: string) => api.put("/fiscal/config", configFiscal(razao, "Mercado Reserva", CNPJ_LOJA, { infoNfe: INFO_NFE_SIMPLES }));
  await config("Mercado Reserva Ltda");
  const [lojas, unidades, naturezas] = await Promise.all([api.get("/lojas"), api.get("/unidades"), api.get("/fiscal/naturezas?per_page=100")]);
  const venda = naturezas.items.find((n: { nome: string }) => n.nome === "Venda de mercadoria");
  const produto = await api.post("/produtos", { nome: "Arroz 5 kg", ncm: "10063021", origem: 0, unidade_id: unidades[0].id, custo: "10", lojas: [{ loja_id: lojas[0].id, atual: "50" }] });
  const nota = await api.post("/fiscal/nfe", { natureza_id: venda.id, destinatario: destinatarioFiscal("Mercado Serra"), itens: [{ item_id: produto.id, quantidade: "1", valor_unit: "20" }] });
  return { api, config, nota };
}

/** `toBeVisible` aceita `opacity: 0`: confere que o botão aparece mesmo, sem o mouse em cima. */
async function aparece(botao: Locator) {
  await expect
    .poll(() => botao.evaluate((el) => {
      for (let e: Element | null = el; e; e = e.parentElement) if (getComputedStyle(e).opacity === "0") return false;
      return true;
    }))
    .toBe(true);
}

/** A tela nos dois temas (no computador, em 1920 e 1366 px), sem rolagem lateral; a foto fica no relatório. */
async function conferirTela(page: Page, info: TestInfo, nome: string, toque: boolean) {
  const larguras = toque ? [page.viewportSize()!.width] : [1920, 1366];
  await emTodasAsLarguras(
    page,
    async ({ width, tema }) => {
      await semRolagemLateral(page, { referencia: "janela", repetir: true, mensagem: `Estouro em ${nome} ${width}px ${tema}` });
      const path = info.outputPath(`${nome}-${width}-${tema}.png`);
      // o corpo anima as cores na troca de tema: sem isto a foto sai no meio da transição
      await page.screenshot({ path, animations: "disabled" });
      await info.attach(`${nome}-${width}-${tema}`, { path, contentType: "image/png" });
    },
    { larguras, redimensionar: !toque },
  );
}

test("servidor reserva: ligar a chave, emitir em contingência e ver o selo", async ({ browser, isMobile, hasTouch }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const ctx = await contextoDoPerfil(browser, info, { viewportPadrao: { width: 1366, height: 850 } });
  const page = await ctx.newPage();
  const toque = isMobile || hasTouch;
  const semRolagem = () => semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });
  const alvo = async (testid: string, nome: string) => {
    if (toque) conferirAlturaDeToque(await page.getByTestId(testid).evaluate((el) => el.getBoundingClientRect().height), nome);
  };
  try {
    const { api, config, nota } = await preparar(page, info);

    await entrar(page, api.email, { aguardarSaida: true });
    // a chave nasce desligada
    await page.goto("/fiscal/auxiliares?aba=configuracoes");
    const linha = page.getByTestId("cfg-servidor-reserva");
    const chave = linha.getByRole("switch", { name: "Contingência da NF-e pelo servidor reserva" });
    await chave.scrollIntoViewIfNeeded();
    await expect(chave).not.toBeChecked();
    await semRolagem();

    // desligada, a nota sem resposta não oferece nada
    await config("SIMULAR INDISPONIBILIDADE");
    await page.goto(`/fiscal/nfe/${nota.id}`);
    await emitirNota(page);
    await expect(page.getByTestId("aviso-incerta")).toBeVisible();
    await expect(page.getByTestId("oferta-servidor-reserva")).toHaveCount(0);

    await page.goto("/fiscal/auxiliares?aba=configuracoes");
    await chave.scrollIntoViewIfNeeded();
    await chave.click();
    await expect(chave).toBeChecked();

    await page.goto(`/fiscal/nfe/${nota.id}`);
    const oferta = page.getByTestId("oferta-servidor-reserva");
    await expect(oferta).toContainText("Servidor reserva disponível");
    await semRolagem();
    await alvo("emitir-servidor-reserva", "«Emitir pelo servidor reserva»");
    await aparece(page.getByTestId("emitir-servidor-reserva"));
    await page.getByTestId("emitir-servidor-reserva").click();
    const janela = page.getByRole("dialog", { name: /pelo servidor reserva \(SVC-AN\)/ });
    await expect(janela).toContainText("é emitida com outro número");
    // no celular a janela diz em que ambiente a nota sai, como os demais envios à Sefaz (CEL-15A)
    if (page.viewportSize()!.width < 768) await expect(janela.getByTestId("ambiente-envio")).toHaveText("Ambiente: Homologação (sem valor fiscal).");
    const campo = page.getByTestId("justificativa-servidor-reserva");
    const confirmar = page.getByTestId("confirmar-servidor-reserva");
    await campo.fill("curta");
    await page.getByTestId("confirmo-servidor-reserva").check();
    await expect(confirmar).toBeDisabled();
    await campo.fill(JUSTIFICATIVA);
    await expect(confirmar).toBeEnabled();
    await verificaNaTela(campo, "justificativa");
    await semRolagem();
    if (toque) expect(await campo.evaluate((el) => parseFloat(getComputedStyle(el).fontSize))).toBeGreaterThanOrEqual(16);
    await alvo("confirmar-servidor-reserva", "confirmação da contingência");
    await confirmar.click();

    // a nota nova, autorizada pelo servidor reserva, com o número seguinte
    await expect(page.getByRole("heading", { level: 1 })).toContainText(`NF-e nº ${nota.numero + 1}`);
    await expect(situacaoDaNota(page)).toContainText("Autorizada");
    const aviso = page.getByTestId("aviso-servidor-reserva");
    await expect(aviso).toContainText("SVC-AN");
    await expect(aviso).toContainText(JUSTIFICATIVA);
    await semRolagem();

    // a original fica à vista, para conciliar
    await aviso.getByRole("link", { name: `nº ${nota.numero}` }).click();
    await expect(page.getByTestId("aviso-incerta")).toContainText("Tentativa normal substituída");
    await semRolagem();

    await page.goto("/fiscal/nfe");
    await expect(page.getByTestId(`selo-svc-${nota.numero + 1}`).first()).toBeVisible();
    await expect(page.getByTestId(`selo-svc-${nota.numero}`).first()).toBeVisible();
    await semRolagem();
  } finally {
    await ctx.close();
  }
});

test("servidor reserva: forma de emissão, reenvio sem resposta e a fila da NF-e", async ({ browser, isMobile, hasTouch }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const ctx = await contextoDoPerfil(browser, info, { viewportPadrao: { width: 1366, height: 850 } });
  const page = await ctx.newPage();
  const toque = isMobile || hasTouch;
  try {
    const { api, config, nota } = await preparar(page, info);
    await api.put("/fiscal/nfe/contingencia-svc", { ativa: true });
    await entrar(page, api.email, { aguardarSaida: true });

    // no formulário a forma de emissão só se lê
    await page.goto(`/fiscal/nfe/${nota.id}/editar`);
    const forma = page.getByLabel("Forma de emissão", { exact: true });
    await expect(forma).toBeDisabled();
    await expect(forma).toHaveValue("1");

    // a SEFAZ da UF cai e o servidor reserva não responde ao envio
    await config("SIMULAR INDISPONIBILIDADE SIMULAR SVC SEM RESPOSTA");
    await page.goto(`/fiscal/nfe/${nota.id}`);
    await emitirNota(page);
    await page.getByTestId("emitir-servidor-reserva").click();
    await page.getByTestId("justificativa-servidor-reserva").fill(JUSTIFICATIVA);
    await page.getByTestId("confirmo-servidor-reserva").check();
    await conferirTela(page, info, "janela-servidor-reserva", toque);
    await page.getByTestId("confirmar-servidor-reserva").click();
    await page.getByTestId("aviso-incerta").getByRole("link", { name: "Ver a nota que a substituiu" }).click();

    await expect(page.getByRole("heading", { level: 1 })).toContainText(`NF-e nº ${nota.numero + 1}`);
    const reenviar = page.getByTestId("reenviar-servidor-reserva");
    await expect(reenviar).toBeVisible();
    await aparece(reenviar);
    await aparece(page.getByTestId("aviso-incerta").getByRole("button", { name: "Consultar na SEFAZ" }));
    if (toque) conferirAlturaDeToque(await reenviar.evaluate((el) => el.getBoundingClientRect().height), "«Reenviar ao servidor reserva»");
    await conferirTela(page, info, "nota-sem-resposta", toque);
    await config("SIMULAR INDISPONIBILIDADE");
    await reenviar.click();
    await confirmarEnvioNoCelular(page);
    await expect(situacaoDaNota(page)).toContainText("Autorizada");
    await expect(page.getByTestId("aviso-servidor-reserva")).toContainText("SVC-AN");
    await conferirTela(page, info, "nota-do-reserva", toque);

    // a fila da lista lembra a tentativa antiga; quando a SEFAZ volta, a consulta resolve
    await config("Mercado Reserva Ltda");
    await page.goto("/fiscal/nfe");
    const fila = page.getByTestId("nfe-contingencias");
    await expect(fila).toContainText("1 pendente");
    await fila.locator("summary").click();
    const consultar = fila.getByRole("button", { name: "Consultar" });
    await expect(consultar).toBeVisible();
    if (toque) conferirAlturaDeToque(await consultar.evaluate((el) => el.getBoundingClientRect().height), "«Consultar» da fila");
    await conferirTela(page, info, "fila-nfe", toque);
    await consultar.click();
    await expect(fila).toHaveCount(0);
  } finally {
    await ctx.close();
  }
});
