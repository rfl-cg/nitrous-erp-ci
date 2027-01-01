import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { conferirAlturaDeToque, verificaNaTela, semRolagemLateral, emTodasAsLarguras } from "./helpers/layout";
import { irAoPasso } from "./helpers/pedido-passos";
import { hoje } from "./datas";
import { contextoDoPerfil } from "./helpers/perfil";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { parteDaNota } from "./helpers/nota-celular";

// X-39 (NT 2026.007): locais de retirada e de entrega com CNPJ/CPF e IE próprios na edição da NF-e.

test("informa os locais de retirada e de entrega, salva e confere sem rolagem lateral", async ({ browser, isMobile, hasTouch }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const ctx = await contextoDoPerfil(browser, info, { viewportPadrao: { width: 1366, height: 850 } });
  const page = await ctx.newPage();
  try {
    const empresaApi = await empresaPorApi(page.request, { prefixo: "locais.nota", empresa: "Locais Nota E2E", nome: "Dono Locais", base, verificarGet: true }, info);
    await empresaApi.put("/fiscal/config", {
      razao_social: "Locais Nota Ltda", cnpj: "11222333000181", fantasia: "Locais Nota", ie: "123456789", im: "", cnae: "4781400", crt: 1,
      cep: "01001000", logradouro: "Rua da Loja", numero: "10", complemento: "", bairro: "Centro", cidade: "São Paulo", uf: "SP", codigo_municipio: "3550308",
      telefone: "1130000000", email: "fiscal@nitrous.test",
      nfe: { ambiente: 2, serie: 1, ultimo: 0, icms_fora_base_piscofins: false, danfe_simplificado: false, info_complementar: "" },
      nfce: { ambiente: 2, serie: 2, ultimo: 0, id_token: "000001", info_complementar: "" },
      xml_autorizados: [],
    });
    const [lojas, unidades, naturezas] = await Promise.all([empresaApi.get("/lojas"), empresaApi.get("/unidades"), empresaApi.get("/fiscal/naturezas?per_page=100")]);
    const venda = naturezas.items.find((n: { nome: string }) => n.nome === "Venda de mercadoria");
    const produto = await empresaApi.post("/produtos", { nome: "Camiseta lisa", ncm: "61091000", unidade_id: unidades[0].id, custo: "20", lojas: [{ loja_id: lojas[0].id, atual: "5" }] });
    const destinatario = { documento: "11444777000161", nome: "Comercial Serra Ltda", ie: "111222333", cep: "01310100", logradouro: "Avenida Paulista", numero: "1000",
      bairro: "Bela Vista", cidade: "São Paulo", codigo_municipio: "3550308", uf: "SP" };
    const nota = await empresaApi.post("/fiscal/nfe", { natureza_id: venda.id, destinatario, itens: [{ item_id: produto.id, quantidade: "1", valor_unit: "50" }] });

    await page.goto(`/fiscal/nfe/${nota.id}/editar`);
    await parteDaNota(page, "Destinatário");
    const secao = page.getByRole("region", { name: "Retirada e entrega" });
    await expect(secao).toBeVisible();
    const liga = page.getByRole("switch", { name: "Informar local de retirada" });
    await liga.click();
    const doc = page.getByLabel("CPF ou CNPJ do local de retirada");
    await doc.fill("11444777000161");
    const ie = page.getByLabel("Inscrição estadual do local de retirada");
    await ie.fill("111222333444");
    const logradouro = page.getByLabel("Logradouro do local de retirada");
    await logradouro.fill("Avenida do Armazém");
    await page.getByLabel("Número do local de retirada").fill("500");
    await page.getByLabel("Bairro do local de retirada").fill("Distrito");
    await page.getByLabel("Código IBGE do município do local de retirada").fill("3509502");
    await page.getByLabel("Estado do local de retirada").selectOption("SP");

    const larguras = hasTouch ? [page.viewportSize()!.width] : [1366, 1920];
    await emTodasAsLarguras(page, async () => {
      await verificaNaTela(doc, "documento do local de retirada");
      await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });
      if (isMobile || hasTouch) {
        for (const campo of [doc, ie, logradouro]) {
          const medidas = await campo.evaluate((el) => ({ altura: el.getBoundingClientRect().height, fonte: parseFloat(getComputedStyle(el).fontSize) }));
          conferirAlturaDeToque(medidas.altura);
          expect(medidas.fonte).toBeGreaterThanOrEqual(16);
        }
      }
    }, { larguras, altura: "atual" });

    const salvo = page.waitForResponse((res) => new URL(res.url()).pathname === `/v1/fiscal/nfe/${nota.id}` && res.request().method() === "PUT");
    await page.getByTestId("salvar-nota").click();
    const resposta = await salvo;
    expect(resposta.status(), await resposta.text()).toBe(200);
    const gravada = await empresaApi.get(`/fiscal/nfe/${nota.id}`);
    expect(gravada.retirada.documento).toBe("11444777000161");
    expect(gravada.retirada.ie).toBe("111222333444");
    expect(gravada.entrega ?? null).toBeNull();

    // Documento inválido: o servidor aponta o campo e a nota não muda.
    await page.goto(`/fiscal/nfe/${nota.id}/editar`);
    await parteDaNota(page, "Destinatário");
    await page.getByLabel("CPF ou CNPJ do local de retirada").fill("11444777000160");
    const recusado = page.waitForResponse((res) => new URL(res.url()).pathname === `/v1/fiscal/nfe/${nota.id}` && res.request().method() === "PUT");
    await page.getByTestId("salvar-nota").click();
    expect((await recusado).status()).toBe(422);
    await expect(secao.getByText("Informe um CPF ou CNPJ válido para o local.")).toBeVisible();

    // Desligar o local tira o grupo da nota.
    await page.goto(`/fiscal/nfe/${nota.id}/editar`);
    await parteDaNota(page, "Destinatário");
    await page.getByRole("switch", { name: "Informar local de retirada" }).click();
    const sem = page.waitForResponse((res) => new URL(res.url()).pathname === `/v1/fiscal/nfe/${nota.id}` && res.request().method() === "PUT");
    await page.getByTestId("salvar-nota").click();
    expect((await sem).status()).toBe(200);
    expect((await empresaApi.get(`/fiscal/nfe/${nota.id}`)).retirada ?? null).toBeNull();
  } finally {
    await ctx.close();
  }
});

// X-39b: a venda com endereço de entrega pode levar o local de entrega para a NF-e gerada (opção por pedido, desligada por padrão).
test("gerar NF-e da venda com a casilha «Informar o local de entrega na NF-e»", async ({ browser, isMobile, hasTouch }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const ctx = await contextoDoPerfil(browser, info, { viewportPadrao: { width: 1366, height: 850 } });
  const page = await ctx.newPage();
  try {
    const empresaApi = await empresaPorApi(page.request, { prefixo: "entrega.venda", empresa: "Entrega Venda E2E", nome: "Dono Entrega", base, verificarGet: true }, info);
    await empresaApi.put("/fiscal/config", {
      razao_social: "Entrega Venda Ltda", cnpj: "11222333000181", fantasia: "Entrega Venda", ie: "123456789", im: "", cnae: "4781400", crt: 1,
      cep: "01001000", logradouro: "Rua da Loja", numero: "10", complemento: "", bairro: "Centro", cidade: "São Paulo", uf: "SP", codigo_municipio: "3550308",
      telefone: "1130000000", email: "fiscal@nitrous.test",
      nfe: { ambiente: 2, serie: 1, ultimo: 0, icms_fora_base_piscofins: false, danfe_simplificado: false, info_complementar: "" },
      nfce: { ambiente: 2, serie: 2, ultimo: 0, id_token: "000001", info_complementar: "" },
      xml_autorizados: [],
    });
    const [lojas, unidades] = await Promise.all([empresaApi.get("/lojas"), empresaApi.get("/unidades")]);
    const produto = await empresaApi.post("/produtos", { nome: "Camiseta lisa", ncm: "61091000", unidade_id: unidades[0].id, custo: "20", valor_venda: "50", lojas: [{ loja_id: lojas[0].id, atual: "5" }] });
    const cliente = await empresaApi.post("/clientes", { tipo_pessoa: "PJ", nome: "Comercial Serra", razao_social: "Comercial Serra Ltda", documento: "11444777000161", ie: "111222333", tipo_contribuinte: 1,
      enderecos: [{ principal: true, cep: "01310100", logradouro: "Avenida Paulista", numero: "1000", bairro: "Bela Vista", cidade: "São Paulo", uf: "SP" }] });
    const entrega = { cep: "13010-000", logradouro: "Avenida do Armazém", numero: "500", bairro: "Distrito", cidade: "Campinas", uf: "SP" };
    // venda «Em aberto»: na situação padrão (Concretizada, lança estoque) a venda fica travada e o local de entrega não muda (travarCampos)
    const aberta = ((await empresaApi.get("/situacoes-pedido")) as { id: string; nome: string; etapa: string }[]).find((s) => s.etapa === "venda" && s.nome === "Em aberto")!.id;
    const venda = await empresaApi.post("/vendas", { cliente_id: cliente.id, situacao_id: aberta, data: hoje(), endereco_entrega: entrega, condicao: "sem",
      itens: [{ item_id: produto.id, quantidade: "1", valor_unit: "50" }] });
    expect(venda.entrega_na_nfe).toBe(false);

    // Desligada por padrão: a NF-e gerada não leva local de entrega.
    const semLocal = await empresaApi.post("/fiscal/nfe/de-venda", { pedido_id: venda.id });
    expect(semLocal.entrega ?? null).toBeNull();

    // Liga a casilha na edição da venda (passo dos produtos, bloco do endereço de entrega).
    await page.goto(`/vendas/${venda.id}/editar`);
    await irAoPasso(page, 2);
    const casilha = page.getByTestId("entrega-na-nfe");
    await casilha.scrollIntoViewIfNeeded();
    await expect(casilha).not.toBeChecked();
    const larguraJanela = page.viewportSize()!.width;
    await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });
    if (isMobile || hasTouch) {
      const alvo = await casilha.locator("xpath=ancestor::label[1]").evaluate((el) => el.getBoundingClientRect().height);
      conferirAlturaDeToque(alvo);
    }
    await casilha.check();
    await irAoPasso(page, 4);
    const salvo = page.waitForResponse((res) => new URL(res.url()).pathname === `/v1/vendas/${venda.id}` && res.request().method() === "PUT");
    await page.getByTestId("salvar-pedido").click();
    expect((await salvo).status()).toBe(200);
    expect((await empresaApi.get(`/vendas/${venda.id}`)).entrega_na_nfe).toBe(true);

    // Ligada: a NF-e de uma venda com a casilha leva o local de entrega do pedido, com o documento e a IE do cliente.
    const ligada = await empresaApi.post("/vendas", { cliente_id: cliente.id, data: hoje(), endereco_entrega: entrega, entrega_na_nfe: true, condicao: "sem",
      itens: [{ item_id: produto.id, quantidade: "1", valor_unit: "50" }] });
    const nota = await empresaApi.post("/fiscal/nfe/de-venda", { pedido_id: ligada.id });
    expect(nota.entrega.documento).toBe("11444777000161");
    expect(nota.entrega.ie).toBe("111222333");
    expect(nota.entrega.logradouro).toBe("Avenida do Armazém");
  } finally {
    await ctx.close();
  }
});
