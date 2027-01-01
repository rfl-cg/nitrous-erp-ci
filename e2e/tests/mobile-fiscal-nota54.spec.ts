import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { conferirAlturaDeToque, emTodasAsLarguras, semRolagemLateral, verificaNaTela } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { MEIO_DIA_FISCAL } from "./datas";
import { xmlNota } from "./helpers/nfe-xml";
import { CNPJ_LOJA, INFO_NFE_SIMPLES, configFiscal } from "./helpers/nfse";
import { abaDaNota, conferirNota, notaNoCelular, parteDaNota } from "./helpers/nota-celular";

// Pacote nota-54: data de saída (com a recusa da saída anterior ao envio) e «Ajustar total» na NF-e, «Ver cadastro» e local de
// entrega na visualização, DANFE do fornecedor em Notas de compras, vínculo do XML por código e fontes de impressão de 6 a 15.
// A edição da nota é medida nos temas claro e escuro.

test("data de saída, ajustar total, ver cadastro, DANFE do fornecedor e opções novas", async ({ browser, isMobile, hasTouch }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const ctx = await contextoDoPerfil(browser, info, { viewportPadrao: { width: 1366, height: 850 } });
  const page = await ctx.newPage();
  const toque = isMobile || hasTouch;
  const semRolagem = () => semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });
  try {
    await page.clock.setFixedTime(MEIO_DIA_FISCAL);
    const api = await empresaPorApi(page.request, { prefixo: "nota54", empresa: "Nota 54 E2E", nome: "Dono Nota", base, verificarGet: true }, info);
    await api.put("/fiscal/config", configFiscal("Mercado Nota Ltda", "Mercado Nota", CNPJ_LOJA, { infoNfe: INFO_NFE_SIMPLES }));
    const [lojas, unidades, naturezas] = await Promise.all([api.get("/lojas"), api.get("/unidades"), api.get("/fiscal/naturezas?per_page=100")]);
    const venda = naturezas.items.find((n: { nome: string }) => n.nome === "Venda de mercadoria");
    const produto = await api.post("/produtos", { nome: "Camiseta lisa", ncm: "61091000", unidade_id: unidades[0].id, custo: "20", lojas: [{ loja_id: lojas[0].id, atual: "5" }] });
    const cliente = await api.post("/clientes", { tipo_pessoa: "PJ", nome: "Comercial Serra", razao_social: "Comercial Serra Ltda", documento: "11444777000161", ie: "111222333", tipo_contribuinte: 1,
      enderecos: [{ principal: true, cep: "01310100", logradouro: "Avenida Paulista", numero: "1000", bairro: "Bela Vista", cidade: "São Paulo", uf: "SP" }] });
    const item = { item_id: produto.id, quantidade: "1", valor_unit: "50" };
    // rascunho com a saída já no passado: é o que a emissão recusa
    const nota = await api.post("/fiscal/nfe", { natureza_id: venda.id, destinatario: { pessoa_id: cliente.id }, itens: [item, item, item], data_saida: "2026-01-10T10:00",
      entrega: { documento: "11444777000161", nome: "Depósito Serra", ie: "111222333", cep: "13010000", logradouro: "Avenida do Armazém", numero: "500", bairro: "Distrito", cidade: "Campinas", codigo_municipio: "3509502", uf: "SP" } });

    await entrar(page, api.email, { aguardarSaida: true });
    // «Conferir» aponta a saída anterior ao envio e «Corrigir a nota» abre o campo com o erro e a saída de um toque
    await page.goto(`/fiscal/nfe/${nota.id}`);
    await conferirNota(page);
    await expect(page.getByTestId("conferir-data_saida")).toContainText("anterior à hora da emissão");
    await page.getByTestId("conferir-corrigir").click();
    const saida = page.getByLabel("Data e hora de saída");
    await expect(saida).toHaveValue("2026-01-10T10:00");
    await expect(page.getByText(/é anterior à hora da emissão/).first()).toBeVisible();
    const usarEmissao = page.getByTestId("saida-na-emissao");
    const ajustar = page.getByTestId("ajustar-total");
    // no celular a saída fica em «Geral» e o ajuste do total em «Totais»
    if (!notaNoCelular(page)) await expect(ajustar).toBeEnabled();
    const larguras = hasTouch ? [page.viewportSize()!.width] : [1366, 1920];
    await emTodasAsLarguras(page, async () => {
      await verificaNaTela(saida, "data de saída");
      await semRolagem();
      if (toque) {
        const medidas = await saida.evaluate((el) => ({ altura: el.getBoundingClientRect().height, fonte: parseFloat(getComputedStyle(el).fontSize) }));
        conferirAlturaDeToque(medidas.altura, "campo da data de saída");
        expect(medidas.fonte).toBeGreaterThanOrEqual(16);
        conferirAlturaDeToque(await usarEmissao.evaluate((el) => el.getBoundingClientRect().height), "«Usar a hora da emissão»");
        if (!notaNoCelular(page)) conferirAlturaDeToque(await ajustar.evaluate((el) => el.getBoundingClientRect().height), "«Ajustar total»");
      }
    }, { larguras, altura: "atual" });
    await usarEmissao.click();
    await expect(saida).toHaveValue("");
    await expect(usarEmissao).toHaveCount(0);
    await expect(page.getByText(/é anterior à hora da emissão/)).toHaveCount(0);
    await saida.fill("2030-01-10T15:30");
    await parteDaNota(page, "Totais");
    if (notaNoCelular(page)) {
      await expect(ajustar).toBeEnabled();
      conferirAlturaDeToque(await ajustar.evaluate((el) => el.getBoundingClientRect().height), "«Ajustar total»");
    }
    await ajustar.click();
    const janela = page.getByRole("dialog", { name: "Ajustar total da nota" });
    const frete = janela.getByLabel("Frete (R$)");
    await frete.fill("0,10");
    await semRolagem();
    if (toque) {
      const medidas = await frete.evaluate((el) => ({ altura: el.getBoundingClientRect().height, fonte: parseFloat(getComputedStyle(el).fontSize) }));
      conferirAlturaDeToque(medidas.altura);
      expect(medidas.fonte).toBeGreaterThanOrEqual(16);
      conferirAlturaDeToque(await janela.getByTestId("aplicar-ajuste").evaluate((el) => el.getBoundingClientRect().height));
    }
    await janela.getByTestId("aplicar-ajuste").click();
    await expect(janela).toBeHidden();
    await expect(page.getByTestId("total-nota")).toContainText("150,10");
    const salvo = page.waitForResponse((r) => new URL(r.url()).pathname === `/v1/fiscal/nfe/${nota.id}` && r.request().method() === "PUT");
    await page.getByTestId("salvar-nota").click();
    expect((await salvo).status()).toBe(200);
    const gravada = await api.get(`/fiscal/nfe/${nota.id}`);
    expect(gravada.totais.frete).toBe("0.10");
    expect(gravada.itens.map((i: { frete: string }) => Number(i.frete))).toEqual([0.04, 0.03, 0.03]);
    expect(new Date(gravada.data_saida).toISOString()).toBe("2030-01-10T18:30:00.000Z");

    // a data de saída volta preenchida na edição
    await page.goto(`/fiscal/nfe/${nota.id}/editar`);
    await expect(saida).toHaveValue("2030-01-10T15:30");

    // visualização: local de entrega e o cadastro do destinatário
    await page.goto(`/fiscal/nfe/${nota.id}`);
    await abaDaNota(page, "Destinatário");
    const entrega = page.getByRole("region", { name: "Local de entrega" });
    await expect(entrega).toContainText("Avenida do Armazém");
    await expect(page.getByRole("region", { name: "Local de retirada" })).toHaveCount(0);
    await semRolagem();
    const ver = page.getByTestId("ver-cadastro");
    if (toque) conferirAlturaDeToque(await ver.evaluate((el) => el.getBoundingClientRect().height));
    await ver.click();
    await expect(page).toHaveURL(new RegExp(`/cadastros/clientes/${cliente.id}$`));

    // Notas de compras: o DANFE do fornecedor sai do XML
    await page.goto("/fiscal/notas-compras");
    await page.getByTestId("arquivos-compras").setInputFiles([{ name: "alfa.xml", mimeType: "text/xml", buffer: Buffer.from(xmlNota("22333444000181", "Alfa Distribuidora Ltda", CNPJ_LOJA, "Mercado Nota Ltda", 7001)) }]);
    await expect(page.getByTestId("resultado-importacao")).toContainText("1 importado,");
    // no celular o DANFE do fornecedor fica na folha que a linha da nota abre
    if (notaNoCelular(page)) await page.getByTestId("linha-nota-compra").filter({ hasText: "Alfa Distribuidora" }).click();
    const imprimir = page.getByRole("button", { name: notaNoCelular(page) ? "Imprimir DANFE" : "Imprimir o DANFE da nota 7001" });
    await imprimir.scrollIntoViewIfNeeded();
    if (toque) conferirAlturaDeToque(await imprimir.evaluate((el) => el.getBoundingClientRect().height));
    await semRolagem();
    const pdf = page.waitForResponse((r) => /\/v1\/fiscal\/notas-compras\/[^/]+\/danfe\/pdf$/.test(new URL(r.url()).pathname));
    await imprimir.click();
    const resposta = await pdf;
    expect(resposta.status()).toBe(200);
    expect(resposta.headers()["content-type"]).toBe("application/pdf");

    // opções novas
    await page.goto("/estoque/auxiliares?aba=config");
    const vincular = page.getByLabel("Vincular produtos por");
    await expect(vincular.locator('option[value="codigo"]')).toHaveText("Código do produto");
    await vincular.selectOption({ label: "Código e nome" });
    const gravou = page.waitForResponse((r) => new URL(r.url()).pathname === "/v1/estoque/configuracoes" && r.request().method() === "PUT");
    await page.getByTestId("salvar-config").click();
    expect((await gravou).status()).toBe(200);
    const estoqueCfg = await api.get("/estoque/configuracoes");
    expect([estoqueCfg.xml_vincular, estoqueCfg.xml_vincular_codigo]).toEqual(["codigo_fornecedor", "codigo_nome"]);
    await page.reload();
    await expect(vincular).toHaveValue("codigo_nome");
    await semRolagem();
    await page.goto("/vendas/auxiliares?aba=config");
    const fonte = page.getByLabel("Tamanho da fonte no cupom");
    await expect(fonte.locator("option")).toHaveCount(10);
    await fonte.selectOption("6");
    await expect(fonte).toHaveValue("6");
    await semRolagem();
  } finally {
    await ctx.close();
  }
});
