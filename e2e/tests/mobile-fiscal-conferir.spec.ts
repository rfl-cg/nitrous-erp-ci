import { expect, test, type Page } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { destinatarioFiscal, enderecoDestinatario } from "./helpers/destinatario";
import { entrar } from "./helpers/empresa";
import { abrirPaginaVigiada, fecharSemErros } from "./helpers/erros-pagina";
import { conferirAlturaDeToque, medirLayout } from "./helpers/layout";
import { CNPJ_LOJA, INFO_NFE_SIMPLES, configFiscal } from "./helpers/nfse";
import { TEMPO } from "./helpers/tempos";

// FIS-01: «Conferir antes de emitir». Roda em desktop e em todos os perfis de toque (mobile-*.spec.ts).
// Nota com CNPJ de destinatário de dígito errado: o painel mostra o erro e o campo, e a emissão é barrada antes da SEFAZ.
// Sem data de calendário: nenhuma regra conferida aqui depende do dia de hoje (QUAL-58).

const configLoja = configFiscal("Mercado Conferir Ltda", "Mercado Conferir", CNPJ_LOJA, { infoNfe: INFO_NFE_SIMPLES });

test.describe.serial("Fiscal: conferir antes de emitir", () => {
  let page: Page;
  let api: Awaited<ReturnType<typeof empresaPorApi>>;
  let defeituosa: { id: string; numero: number };
  let boa: { id: string; numero: number };
  let erros: string[] = [];

  test.beforeAll(async ({ browser }, info) => {
    test.setTimeout(TEMPO.fluxo); // o preparo (cadastro com e-mail confirmado, login, produto e duas notas) passava dos 60 s do padrão
    ({ page, erros } = await abrirPaginaVigiada(browser));
    api = await empresaPorApi(page.request, { prefixo: "conferir", empresa: "Mercado Conferir", nome: "Admin Conferir" }, info);
    await entrar(page, api.email, { aguardarSaida: true });
    const lojas = await api.get("/lojas");
    const tabelas = await api.get("/tabelas-preco");
    const unidades = await api.get("/unidades");
    await api.put("/fiscal/config", configLoja);
    const prod = await api.post("/produtos", {
      nome: "Feijão 1 kg", ncm: "07133319", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id, custo: "5,00",
      precos: [{ tabela_id: tabelas[0].id, valor: "10,00" }], lojas: [{ loja_id: lojas[0].id, atual: "500" }],
    });
    const nats = await api.get("/fiscal/naturezas?per_page=100");
    const natureza = nats.items.find((n: { nome: string }) => n.nome === "Venda de mercadoria").id;
    const criar = async (cep: string) =>
      (await api.post("/fiscal/nfe", { natureza_id: natureza, destinatario: destinatarioFiscal("Comercial Conferida Ltda", undefined, { ...enderecoDestinatario, cep }), itens: [{ item_id: prod.id, quantidade: "1", valor_unit: "10,00" }] })) as { id: string; numero: number };
    boa = await criar(enderecoDestinatario.cep);
    // o cadastro da nota já recusa CNPJ com dígito errado (422); o CEP com 7 números passa no rascunho e a conferência o aponta (cStat 225)
    defeituosa = await criar("1234567");
  });
  const layout = (toque: boolean) => medirLayout(page, toque ? {} : { navegacao: ".nada-de-alvo" });
  test.afterAll(async () => {
    await fecharSemErros(page, erros);
  });

  test("API: nota boa passa; a defeituosa traz o erro com campo, cStat e fonte; a emissão é barrada com 422", async () => {
    const ok = await api.get(`/fiscal/nfe/${boa.id}/conferir`);
    expect(ok.pode_emitir).toBe(true);
    expect(ok.erros).toBe(0);
    const ruim = await api.get(`/fiscal/nfe/${defeituosa.id}/conferir`);
    expect(ruim.pode_emitir).toBe(false);
    const p = ruim.problemas.find((x: { regra: string }) => x.regra === "cep_destinatario");
    expect(p).toMatchObject({ gravidade: "erro", campo: "destinatario.cep", cstat: 225 });
    expect(p.correcao).not.toBe("");
    expect(p.fonte).not.toBe("");
    // a emissão confere sozinha, antes de assinar: 422 e a nota continua rascunho
    const r = await api.resposta("POST", `/fiscal/nfe/${defeituosa.id}/emitir`, {});
    expect(r.status()).toBe(422);
    expect((await api.get(`/fiscal/nfe/${defeituosa.id}`)).status).toBe("rascunho");
  });

  test("tela: Conferir lista o problema (alvo de 44 px), leva ao campo e a emissão abre o painel sozinha", async ({}, info) => {
    const toque = info.project.use.hasTouch === true;
    await page.goto(`/fiscal/nfe/${defeituosa.id}`);
    await page.getByTestId("conferir-nota").click();
    const linha = page.getByTestId("conferir-cep_destinatario");
    await expect(linha).toBeVisible();
    await expect(page.getByTestId("conferir-resumo")).toContainText("impede a emissão");
    const caixa = await linha.boundingBox();
    conferirAlturaDeToque(caixa!.height);
    const problemas = await layout(toque);
    expect(problemas, problemas.join(" | ")).toEqual([]);
    // cada linha leva ao campo: o formulário abre com o erro no CEP
    await linha.click();
    await expect(page).toHaveURL(new RegExp(`/fiscal/nfe/${defeituosa.id}/editar`));
    await expect(page.locator(".f.has-error").first()).toContainText("deve ter 8 números");
    const problemasForm = await layout(toque);
    expect(problemasForm, problemasForm.join(" | ")).toEqual([]);
    // emitir de novo, pela tela de detalhe: a validação recusa e o painel abre sozinho
    await page.goto(`/fiscal/nfe/${defeituosa.id}`);
    await page.getByTestId("emitir-nota").click();
    await expect(page.getByTestId("conferir-cep_destinatario")).toBeVisible();
  });

  test("tela: nota sem problema mostra «pode ser emitida»", async ({}) => {
    await page.goto(`/fiscal/nfe/${boa.id}`);
    await page.getByTestId("conferir-nota").click();
    await expect(page.getByTestId("conferir-ok").or(page.getByTestId("conferir-resumo"))).toBeVisible();
    await expect(page.getByTestId("conferir-cep_destinatario")).toHaveCount(0);
  });
});
