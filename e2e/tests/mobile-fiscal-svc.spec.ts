import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { conferirAlturaDeToque, semRolagemLateral, verificaNaTela } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { destinatarioFiscal } from "./helpers/destinatario";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { MEIO_DIA_FISCAL } from "./datas";
import { CNPJ_LOJA, INFO_NFE_SIMPLES, configFiscal } from "./helpers/nfse";

// Pacote svc-55: NF-e pelo servidor de contingência (SVC). A chave da empresa em Fiscal › Configurações (desligada por padrão),
// a oferta na nota sem resposta da SEFAZ, a justificativa com confirmação, o aviso na nota nova e o selo na lista.
// Emissor simulado: a razão social «SIMULAR INDISPONIBILIDADE» derruba só a SEFAZ da UF; o servidor reserva responde.

const JUSTIFICATIVA = "SEFAZ de Sao Paulo sem resposta desde as onze horas";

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
    await page.clock.setFixedTime(MEIO_DIA_FISCAL);
    const api = await empresaPorApi(page.request, { prefixo: "svc55", empresa: "Contingencia E2E", nome: "Dono Contingencia", base, verificarGet: true }, info);
    const config = (razao: string) => api.put("/fiscal/config", configFiscal(razao, "Mercado Reserva", CNPJ_LOJA, { infoNfe: INFO_NFE_SIMPLES }));
    await config("Mercado Reserva Ltda");
    const [lojas, unidades, naturezas] = await Promise.all([api.get("/lojas"), api.get("/unidades"), api.get("/fiscal/naturezas?per_page=100")]);
    const venda = naturezas.items.find((n: { nome: string }) => n.nome === "Venda de mercadoria");
    const produto = await api.post("/produtos", { nome: "Arroz 5 kg", ncm: "10063021", origem: 0, unidade_id: unidades[0].id, custo: "10", lojas: [{ loja_id: lojas[0].id, atual: "50" }] });
    const nota = await api.post("/fiscal/nfe", { natureza_id: venda.id, destinatario: destinatarioFiscal("Mercado Serra"), itens: [{ item_id: produto.id, quantidade: "1", valor_unit: "20" }] });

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
    await page.getByTestId("emitir-nota").click();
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
    await page.getByTestId("emitir-servidor-reserva").click();
    const janela = page.getByRole("dialog", { name: /pelo servidor reserva \(SVC-AN\)/ });
    await expect(janela).toContainText("sai com outro número");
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
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Autorizada");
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
