import { expect, test, type Page } from "@playwright/test";
import { destinatarioFiscal } from "./helpers/destinatario";
import { medirLayout } from "./helpers/layout";
import { painelPronto } from "./helpers/esperas";
import { apiLogada, cadastrarEmpresa } from "./helpers/empresa";
import { CNPJ_LOJA, INFO_NFE_SIMPLES, configFiscal } from "./helpers/nfse";
import { abrirPaginaVigiada, fecharSemErros } from "./helpers/erros-pagina";

// FIS-02: catálogo de rejeições da SEFAZ. Roda em desktop e em todos os perfis de toque (mobile-*.spec.ts).
// API com emissor simulado: "SIMULAR REJEICAO" no destinatário faz a SEFAZ simulada rejeitar com cStat 778 (no catálogo);
// "SIMULAR REJEICAO DESCONHECIDA" rejeita com cStat 225 (fora do catálogo: a nota mostra só o texto original da SEFAZ).

const run = Date.now().toString(36);

const configLoja = configFiscal("Mercado Rejeicao Ltda", "Mercado Rejeicao", CNPJ_LOJA, { infoNfe: INFO_NFE_SIMPLES });

test.describe.serial("Fiscal: nota rejeitada com explicação do catálogo", () => {
  let page: Page;
  let api: Awaited<ReturnType<typeof apiLogada>>;
  let conhecida: { id: string };
  let desconhecida: { id: string };
  let erros: string[];

  test.beforeAll(async ({ browser }, info) => {
    ({ page, erros } = await abrirPaginaVigiada(browser));
    const projeto = info.project.name.replace(/[^a-z0-9]/g, "");
    const email = `rejeicao.${projeto}.${run}@nitrous.test`;
    await cadastrarEmpresa(page, `Mercado Rejeicao ${projeto} ${run}`, email, { nome: "Admin Rejeicao" });
    await painelPronto(page);
    api = await apiLogada(page.request, email);
    const lojas = await api.get("/lojas");
    const tabelas = await api.get("/tabelas-preco");
    const unidades = await api.get("/unidades");
    await api.put("/fiscal/config", configLoja);
    const prod = await api.post("/produtos", {
      nome: "Arroz 5 kg", ncm: "10063021", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id, custo: "10,00",
      precos: [{ tabela_id: tabelas[0].id, valor: "20,00" }], lojas: [{ loja_id: lojas[0].id, atual: "500" }],
    });
    const nats = await api.get("/fiscal/naturezas?per_page=100");
    const natureza = nats.items.find((n: { nome: string }) => n.nome === "Venda de mercadoria").id;
    const rejeitada = async (nome: string, cstat: number) => {
      const n = (await api.post("/fiscal/nfe", { natureza_id: natureza, destinatario: destinatarioFiscal(nome), itens: [{ item_id: prod.id, quantidade: "1", valor_unit: "20,00" }] })) as { id: string };
      const e = await api.post(`/fiscal/nfe/${n.id}/emitir`, {});
      expect(e).toMatchObject({ status: "rejeitada", cstat });
      return n;
    };
    conhecida = await rejeitada("SIMULAR REJEICAO Ltda", 778);
    desconhecida = await rejeitada("SIMULAR REJEICAO DESCONHECIDA Ltda", 225); // 999 é resposta incerta no motor (aguarda confirmação)
  });
  const layout = (toque: boolean) => medirLayout(page, toque ? {} : { navegacao: ".nada-de-alvo" });
  test.afterAll(async () => {
    await fecharSemErros(page, erros);
  });

  test("a API explica o cStat: conhecido com causa, correção e fonte; desconhecido sem explicação", async () => {
    const nota = await api.get(`/fiscal/nfe/${conhecida.id}`);
    expect(nota.rejeicao).toMatchObject({ cstat: 778, repetir: "nao" });
    expect(nota.rejeicao.fonte).toContain("MOC 7.0");
    expect((await api.get(`/fiscal/nfe/${desconhecida.id}`)).rejeicao).toBeUndefined();
    const ok = await api.get("/fiscal/rejeicoes/778");
    expect(ok).toMatchObject({ cstat: 778, conhecida: true });
    const nao = await api.get("/fiscal/rejeicoes/225");
    expect(nao).toMatchObject({ cstat: 225, conhecida: false });
    expect(nao.explicacao).toBeUndefined();
  });

  test("nota rejeitada: cStat, texto original da SEFAZ e a explicação (causa, como corrigir, tentar de novo, fonte)", async ({}, info) => {
    await page.goto(`/fiscal/nfe/${conhecida.id}`);
    const aviso = page.getByTestId("aviso-rejeitada");
    await expect(aviso).toBeVisible();
    await expect(page.getByTestId("rejeitada-original")).toContainText("778");
    await expect(page.getByTestId("rejeitada-original")).toContainText("Informado NCM inexistente (simulada)");
    const explicacao = page.getByTestId("rejeitada-explicacao");
    await expect(explicacao).toContainText("O NCM do item não existe na tabela de NCM");
    await expect(explicacao).toContainText("Cadastros › Produtos");
    await expect(explicacao).toContainText("Não: a SEFAZ rejeitará novamente");
    await expect(explicacao).toContainText("MOC 7.0");
    const problemas = await layout(info.project.use.hasTouch === true);
    expect(problemas, problemas.join(" | ")).toEqual([]);
  });

  test("código fora do catálogo mostra só o texto original da SEFAZ", async ({}, info) => {
    await page.goto(`/fiscal/nfe/${desconhecida.id}`);
    await expect(page.getByTestId("aviso-rejeitada")).toBeVisible();
    await expect(page.getByTestId("rejeitada-original")).toContainText("225");
    await expect(page.getByTestId("rejeitada-original")).toContainText("Falha no Schema XML do lote de NFe (simulada)");
    await expect(page.getByTestId("rejeitada-explicacao")).toHaveCount(0);
    const problemas = await layout(info.project.use.hasTouch === true);
    expect(problemas, problemas.join(" | ")).toEqual([]);
  });
});
