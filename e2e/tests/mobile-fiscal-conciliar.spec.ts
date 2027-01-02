import { expect, test, type Page } from "@playwright/test";
import { destinatarioFiscal } from "./helpers/destinatario";
import { LIMITE_INFERIOR_TOQUE, medirLayout } from "./helpers/layout";
import { apiLogada, cadastrarEmpresa } from "./helpers/empresa";
import { CNPJ_LOJA, INFO_NFE_SIMPLES, configFiscal } from "./helpers/nfse";
import { abrirPaginaVigiada, fecharSemErros } from "./helpers/erros-pagina";
import { situacaoDaNota } from "./helpers/nota-celular";

// X-09d: «Adotar» na conciliação da chave divergente (539). Roda em desktop, celular, tablet-retrato e tablet-paisagem (mobile-*.spec.ts).
// API com emissor simulado: "SIMULAR CHAVE DIVERGENTE" faz a SEFAZ simulada responder 539 com outra chave; com "OUTRO DADO" a outra chave
// tem outra operação (o Adotar tem de recusar e mostrar a diferença). O simulador não assina; o resto da conferência vale igual.

const run = Date.now().toString(36);

// O Adotar pede confirmação (irreversível): confirma no diálogo próprio, não no botão da conciliação.
const confirmarAdotar = (page: Page) => page.getByRole("dialog").filter({ hasText: "Adotar a nota da outra chave?" }).getByRole("button", { name: "Adotar", exact: true }).click();

const configLoja = configFiscal("Mercado Adotar Ltda", "Mercado Adotar", CNPJ_LOJA, { infoNfe: INFO_NFE_SIMPLES });

/** Sem rolagem lateral; no toque, os botões do modal têm alvo de 44 px (regra 12). */
async function layoutDoModal(page: Page, toque: boolean) {
  const modal = page.getByRole("dialog");
  const geral = await medirLayout(page, { navegacao: ".asst-nao-existe" });
  expect(geral, geral.join(" | ")).toEqual([]);
  const ruins = await modal.evaluate((el, { toque, limite }) => {
    const r: string[] = [];
    for (const b of el.querySelectorAll<HTMLElement>("button")) {
      const c = b.getBoundingClientRect();
      if (!c.width || !c.height) continue;
      if (c.right > window.innerWidth + 1 || c.left < -1) r.push(`fora da tela: ${b.textContent}`);
      if (toque && c.height <= limite) r.push(`alvo ${Math.round(c.height)}px: ${b.textContent}`);
    }
    return r;
  }, { toque, limite: LIMITE_INFERIOR_TOQUE });
  expect(ruins, ruins.join(" | ")).toEqual([]);
}

test.describe.serial("Fiscal: conciliar adotando a outra chave", () => {
  let page: Page;
  let api: Awaited<ReturnType<typeof apiLogada>>;
  let natureza: string;
  let arroz: string;
  let erros: string[];

  test.beforeAll(async ({ browser }, info) => {
    ({ page, erros } = await abrirPaginaVigiada(browser));
    const projeto = info.project.name.replace(/[^a-z0-9]/g, "");
    const email = `adotar.${projeto}.${run}@nitrous.test`;
    await cadastrarEmpresa(page, `Mercado Adotar ${projeto} ${run}`, email, { nome: "Admin Adotar" });
    api = await apiLogada(page.request, email);
    const lojas = await api.get("/lojas");
    const tabelas = await api.get("/tabelas-preco");
    const unidades = await api.get("/unidades");
    await api.put("/fiscal/config", configLoja);
    const prod = await api.post("/produtos", {
      nome: "Arroz 5 kg", ncm: "10063021", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id, custo: "10,00",
      precos: [{ tabela_id: tabelas[0].id, valor: "20,00" }], lojas: [{ loja_id: lojas[0].id, atual: "500" }],
    });
    arroz = prod.id;
    const nats = await api.get("/fiscal/naturezas?per_page=100");
    natureza = nats.items.find((n: { nome: string }) => n.nome === "Venda de mercadoria").id;
  });
  test.afterAll(async () => {
    await fecharSemErros(page, erros);
  });

  const emitirDivergente = async (nome: string) => {
    const nota = (await api.post("/fiscal/nfe", { natureza_id: natureza, destinatario: destinatarioFiscal(nome), itens: [{ item_id: arroz, quantidade: "1", valor_unit: "20,00" }] })) as { id: string; numero: number };
    const emitir = await page.request.post(`/v1/fiscal/nfe/${nota.id}/emitir`, { headers: api.cabecalho });
    expect(emitir.status()).toBe(409);
    await page.goto(`/fiscal/nfe/${nota.id}`);
    await expect(page.getByTestId("aviso-divergencia")).toBeVisible();
    await page.getByTestId("conciliar-nota").click();
    await expect(page.getByRole("dialog")).toContainText("Adotar");
    return nota;
  };

  test("Adotar recusado: a outra chave tem outra operação e a tela mostra o que difere", async ({}, info) => {
    const nota = await emitirDivergente("SIMULAR CHAVE DIVERGENTE OUTRO DADO Ltda");
    await expect(page.getByTestId("adotar-conciliacao")).toBeVisible();
    await expect(page.getByTestId("confirmar-conciliacao")).toBeVisible();
    await page.getByTestId("adotar-conciliacao").click();
    await confirmarAdotar(page);
    const erro = page.getByTestId("erro-conciliacao");
    await expect(erro).toContainText("não é desta nota");
    await expect(page.getByTestId("diferencas-conciliacao")).toContainText("ide/natOp");
    await expect(page.getByTestId("diferencas-conciliacao")).toContainText("Outra operação (simulada)");
    await layoutDoModal(page, info.project.use.hasTouch === true);
    // nada mudou: a nota continua esperando, e dá para desistir
    const depois = await api.get(`/fiscal/nfe/${nota.id}`);
    expect(depois).toMatchObject({ status: "rascunho", emissao_incerta: true });
    expect(depois.divergencia).toBeTruthy();
    await page.getByTestId("confirmar-conciliacao").click();
    await expect(page.getByTestId("orientacao-conciliacao")).toContainText("o novo número é");
    await page.getByTestId("fechar-conciliacao").click();
    expect(await api.get(`/fiscal/nfe/${nota.id}`)).toMatchObject({ status: "rejeitada", editavel: true });
  });

  test("Adotar: a nota passa a ser a que a SEFAZ autorizou, com o mesmo número", async ({}, info) => {
    const nota = await emitirDivergente("SIMULAR CHAVE DIVERGENTE Ltda");
    const antes = await api.get(`/fiscal/nfe/${nota.id}`);
    const chaveSefaz = antes.divergencia.chave_sefaz as string;
    await layoutDoModal(page, info.project.use.hasTouch === true);
    await page.getByTestId("adotar-conciliacao").click();
    await confirmarAdotar(page);
    await expect(page.getByTestId("orientacao-conciliacao")).toContainText(chaveSefaz);
    await expect(page.getByTestId("orientacao-conciliacao")).toContainText("permanece a mesma");
    await page.getByTestId("fechar-conciliacao").click();
    await expect(situacaoDaNota(page)).toContainText("Autorizada");
    await expect(page.getByTestId("aviso-divergencia")).toHaveCount(0);
    const depois = await api.get(`/fiscal/nfe/${nota.id}`);
    expect(depois).toMatchObject({ status: "autorizada", chave: chaveSefaz, numero: antes.numero, emissao_incerta: false, cstat: 100 });
    expect(depois.chave).not.toBe(antes.chave);
    // o DANFE já mostra a chave adotada
    const danfe = await api.get(`/fiscal/nfe/${nota.id}/danfe`);
    expect(danfe.chave).toBe(chaveSefaz);
  });
});
