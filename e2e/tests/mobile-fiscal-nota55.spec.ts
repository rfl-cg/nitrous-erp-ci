import { expect, test, type Locator } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { aplicarTema, conferirAlturaDeToque, semRolagemLateral, TEMAS } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { MEIO_DIA_FISCAL } from "./datas";
import { CNPJ_LOJA, configFiscal } from "./helpers/nfse";
import { abrirParteDoItem } from "./helpers/cadastro";
import { parteDaNota, tributacaoDoItem } from "./helpers/nota-celular";

// Pacote nota-55: veículo, reboques e retenções na NF-e (desligados até a empresa ligar), busca de CFOP e de CEST nas tabelas
// oficiais, regras fiscais por NCM e textos de e-mail das notas. Só rascunhos: nada vai à SEFAZ nem sai e-mail.

test("liga os recursos, cadastra regra por NCM, busca CFOP/CEST e grava o transporte da NF-e", async ({ browser, isMobile, hasTouch }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const ctx = await contextoDoPerfil(browser, info, { viewportPadrao: { width: 1366, height: 850 } });
  const page = await ctx.newPage();
  const toque = isMobile || hasTouch;
  const semRolagem = () => semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });
  const alvoDeToque = async (alvo: Locator, nome: string) => {
    if (toque) conferirAlturaDeToque(await alvo.evaluate((el) => el.getBoundingClientRect().height), nome);
  };
  try {
    await page.clock.setFixedTime(MEIO_DIA_FISCAL);
    const api = await empresaPorApi(page.request, { prefixo: "nota55", empresa: "Nota 55 E2E", nome: "Dono Nota", base, verificarGet: true }, info);
    await api.put("/fiscal/config", configFiscal("Mercado Transporte Ltda", "Mercado Transporte", CNPJ_LOJA));
    const [lojas, unidades, naturezas] = await Promise.all([api.get("/lojas"), api.get("/unidades"), api.get("/fiscal/naturezas?per_page=100")]);
    const venda = naturezas.items.find((n: { nome: string }) => n.nome === "Venda de mercadoria");
    const produto = await api.post("/produtos", { nome: "Refrigerante lata", ncm: "22021000", unidade_id: unidades[0].id, custo: "2", lojas: [{ loja_id: lojas[0].id, atual: "50" }] });
    const cliente = await api.post("/clientes", { tipo_pessoa: "PJ", nome: "Comercial Serra", razao_social: "Comercial Serra Ltda", documento: "11444777000161", ie: "111222333", tipo_contribuinte: 1,
      enderecos: [{ principal: true, cep: "01310100", logradouro: "Avenida Paulista", numero: "1000", bairro: "Bela Vista", cidade: "São Paulo", uf: "SP" }] });
    const nota = await api.post("/fiscal/nfe", { natureza_id: venda.id, destinatario: { pessoa_id: cliente.id }, itens: [{ item_id: produto.id, quantidade: "2", valor_unit: "5" }] });

    await entrar(page, api.email, { aguardarSaida: true });

    // desligado: a nota não mostra as seções novas
    await page.goto(`/fiscal/nfe/${nota.id}/editar`);
    await parteDaNota(page, "Transporte");
    await expect(page.getByRole("radiogroup", { name: "Responsável pelo frete" })).toBeVisible();
    await expect(page.getByText("Veículo e reboques")).toHaveCount(0);
    await expect(page.getByText("Retenções federais")).toHaveCount(0);

    // quem administra liga os dois recursos e muda o texto do e-mail
    await page.goto("/fiscal/auxiliares?aba=configuracoes");
    const recursos = page.getByRole("region", { name: "Recursos da NF-e" });
    for (const nome of ["Veículo, reboques e retenções na NF-e", "Aplicar as regras fiscais por NCM"]) {
      const chave = recursos.getByRole("switch", { name: nome });
      await expect(chave).toHaveAttribute("aria-checked", "false");
      await chave.click();
      await expect(chave).toHaveAttribute("aria-checked", "true");
    }
    const textos = page.getByRole("region", { name: "Textos de e-mail das notas" });
    await textos.getByLabel("Assunto do e-mail da NF-e e NFC-e").fill("Sua nota [numero] da [empresa]");
    const gravarTexto = textos.getByRole("button", { name: "Salvar texto da NF-e e NFC-e" });
    await alvoDeToque(gravarTexto, "salvar o texto do e-mail");
    await gravarTexto.click();
    await expect(page.getByText("Texto do e-mail (NF-e e NFC-e) salvo")).toBeVisible();
    const modelos = await api.get("/fiscal/modelos-email");
    expect(modelos.find((m: { modelo: string }) => m.modelo === "nfe").assunto).toBe("Sua nota [numero] da [empresa]");
    await semRolagem();

    // regra por NCM, com o CFOP escolhido na tabela
    await page.getByRole("tab", { name: "Regras por NCM" }).click();
    await page.getByRole("button", { name: "Nova regra por NCM" }).click();
    const janela = page.getByRole("dialog", { name: "Nova regra por NCM" });
    await janela.getByLabel("NCM da regra").fill("22021000");
    await janela.getByLabel("Grupo de tributação", { exact: true }).selectOption({ label: "Venda balcão" });
    const lupaCFOP = janela.getByRole("button", { name: "Buscar CFOP na tabela (regra 1, operação interna)" });
    await alvoDeToque(lupaCFOP, "botão da busca de CFOP");
    await lupaCFOP.click();
    const busca = page.getByRole("dialog", { name: "Buscar CFOP na tabela (regra 1, operação interna)" });
    await busca.getByRole("textbox").fill("5405");
    await busca.getByRole("option", { name: /^5405/ }).click();
    await expect(busca).toBeHidden();
    await expect(janela.getByLabel("CFOP interno")).toHaveValue("5405");
    await semRolagem();
    await janela.getByRole("button", { name: "Cadastrar" }).click();
    await expect(page.getByTestId("linha-regra-ncm")).toContainText("2202.10.00");
    await semRolagem();

    // na nota: CEST sugerido pelo NCM e CFOP pela descrição
    await page.goto(`/fiscal/nfe/${nota.id}/editar`);
    await tributacaoDoItem(page, 1);
    const item = page.getByRole("dialog", { name: "Tributação do item 1" });
    await item.getByRole("button", { name: "Buscar CEST na tabela oficial" }).click();
    const buscaCEST = page.getByRole("dialog", { name: "Buscar CEST na tabela oficial" });
    const sugestao = buscaCEST.getByRole("option").first();
    await expect(sugestao).toBeVisible();
    await alvoDeToque(sugestao, "sugestão de CEST");
    const cest = (await sugestao.locator(".mono").innerText()).trim();
    // o termo acha também o CEST de outro NCM, marcado; as sugestões do próprio NCM não levam marca
    await expect(sugestao).not.toContainText("Fora do NCM");
    await buscaCEST.getByRole("textbox").fill("0500100");
    await expect(buscaCEST.getByRole("option", { name: /Cimento/ })).toContainText("Fora do NCM");
    await semRolagem();
    await buscaCEST.getByRole("textbox").fill("");
    await expect(sugestao.locator(".mono")).toHaveText(cest);
    await sugestao.click();
    await expect(item.getByLabel("CEST do item")).toHaveValue(cest);
    await item.getByRole("button", { name: "Buscar o código fiscal do item na tabela" }).click();
    const buscaCFOP = page.getByRole("dialog", { name: "Buscar o código fiscal do item na tabela" });
    await buscaCFOP.getByRole("textbox").fill("5102");
    await buscaCFOP.getByRole("option", { name: /^5102/ }).click();
    await expect(item.getByLabel("CFOP do item", { exact: true })).toHaveValue("5102");
    await page.getByRole("button", { name: "Concluir" }).click();

    // veículo, reboque e retenções: seções fechadas até a pessoa abrir
    await parteDaNota(page, "Transporte");
    const veiculo = page.locator("summary", { hasText: "Veículo e reboques" });
    await expect(page.getByLabel("Placa do veículo", { exact: true })).toBeHidden();
    await alvoDeToque(veiculo, "seção do veículo");
    await veiculo.click();
    await page.getByRole("button", { name: "Informar veículo" }).click();
    await page.getByLabel("Placa do veículo", { exact: true }).fill("abc1d23");
    await page.getByLabel("Estado da placa do veículo").selectOption("SP");
    await page.getByRole("button", { name: "Adicionar reboque" }).click();
    await page.getByLabel("Placa do reboque 1", { exact: true }).fill("XYZ9K88");
    await page.getByLabel("Estado da placa do reboque 1").selectOption("SP");
    await page.locator("summary", { hasText: "Retenção do ICMS do transporte" }).click();
    await page.getByRole("button", { name: "Informar retenção do ICMS" }).click();
    await page.getByLabel("Valor do serviço de transporte").fill("100,00");
    await page.getByLabel("Base de cálculo da retenção").fill("100,00");
    await page.getByLabel("Alíquota da retenção").fill("12");
    await page.getByLabel("CFOP do transporte").fill("5353");
    await page.getByLabel("Município do fato gerador").fill("3550308");
    await page.locator("summary", { hasText: "Retenções federais" }).click();
    await page.getByLabel("PIS retido (R$)").fill("1,50");
    for (const tema of TEMAS) {
      await aplicarTema(page, tema);
      await semRolagem();
    }
    await alvoDeToque(page.getByLabel("Placa do veículo", { exact: true }), "campo da placa");
    if (toque) expect(await page.getByLabel("Placa do veículo", { exact: true }).evaluate((el) => parseFloat(getComputedStyle(el).fontSize))).toBeGreaterThanOrEqual(16);
    const salvo = page.waitForResponse((r) => new URL(r.url()).pathname === `/v1/fiscal/nfe/${nota.id}` && r.request().method() === "PUT");
    await page.getByTestId("salvar-nota").click();
    expect((await salvo).status()).toBe(200);
    const gravada = await api.get(`/fiscal/nfe/${nota.id}`);
    expect(gravada.transporte.veiculo).toEqual({ placa: "ABC1D23", uf: "SP" });
    expect(gravada.transporte.reboques).toEqual([{ placa: "XYZ9K88", uf: "SP" }]);
    expect(gravada.transporte.retencao_icms.icms).toBe("12.00");
    expect(gravada.retencoes_federais).toEqual({ pis: "1.50" });
    expect(gravada.itens[0].cest).toBe(cest);
    expect(gravada.itens[0].cfop).toBe("5102");

    // as seções com valor já voltam abertas
    await page.goto(`/fiscal/nfe/${nota.id}/editar`);
    await expect(page.getByLabel("Placa do veículo", { exact: true })).toHaveValue("ABC1D23");
    await expect(page.getByLabel("PIS retido (R$)")).toHaveValue("1.50");

    // cadastro do produto: o campo do CEST também busca
    await page.goto(`/itens/produtos/${produto.id}/editar`);
    await abrirParteDoItem(page, "Impostos"); // CEL-09B: no celular o cadastro é em partes
    await expect(page.getByRole("button", { name: "Buscar CEST na tabela oficial" })).toHaveCount(1);

    // a tabela das regras do produto, com a busca de CFOP em cada célula: cabe na tela e o campo continua largo para o código
    await page.getByRole("button", { name: "Adicionar regra fiscal" }).click();
    const tabela = page.getByRole("table", { name: "Regras fiscais do produto" });
    for (const [campo, lupa] of [["CFOP interno", "operação interna"], ["CFOP interestadual", "operação interestadual"]] as const) {
      const botao = tabela.getByRole("button", { name: `Buscar CFOP na tabela (regra 1, ${lupa})` });
      await botao.scrollIntoViewIfNeeded();
      await alvoDeToque(botao, "botão da busca de CFOP nas regras do produto");
      expect(await tabela.getByLabel(campo, { exact: true }).evaluate((el) => el.getBoundingClientRect().width)).toBeGreaterThanOrEqual(52);
    }
    expect(await tabela.evaluate((el) => el.parentElement!.scrollWidth - el.parentElement!.clientWidth)).toBeLessThanOrEqual(1);
    await semRolagem();
  } finally {
    await ctx.close();
  }
});

// vol-55: os pesos aparecem com vírgula, o somado dos itens segue a quantidade e o erro do volume fica no campo.
test("volumes da NF-e: peso com vírgula, soma dos itens e erro no campo", async ({ browser, isMobile, hasTouch }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const ctx = await contextoDoPerfil(browser, info, { viewportPadrao: { width: 1366, height: 850 } });
  const page = await ctx.newPage();
  try {
    await page.clock.setFixedTime(MEIO_DIA_FISCAL);
    const api = await empresaPorApi(page.request, { prefixo: "vol55", empresa: "Volumes E2E", nome: "Dono Volume", base, verificarGet: true }, info);
    await api.put("/fiscal/config", configFiscal("Mercado Volumes Ltda", "Mercado Volumes", CNPJ_LOJA));
    const [lojas, unidades, naturezas] = await Promise.all([api.get("/lojas"), api.get("/unidades"), api.get("/fiscal/naturezas?per_page=100")]);
    const venda = naturezas.items.find((n: { nome: string }) => n.nome === "Venda de mercadoria");
    const produto = await api.post("/produtos", { nome: "Feijão pesado", ncm: "07133399", unidade_id: unidades[0].id, custo: "2", peso_bruto: "1,2", peso_liquido: "1", lojas: [{ loja_id: lojas[0].id, atual: "50" }] });
    const nota = await api.post("/fiscal/nfe", { natureza_id: venda.id, destinatario: { documento: "11444777000161", nome: "Comercial Serra Ltda" }, itens: [{ item_id: produto.id, quantidade: "3", valor_unit: "5" }] });
    expect(nota.transporte.volume.peso_bruto).toBe("3.600");

    await entrar(page, api.email, { aguardarSaida: true });
    await page.goto(`/fiscal/nfe/${nota.id}/editar`);
    const bruto = page.getByLabel("Peso bruto (kg)", { exact: true });
    await expect(bruto).toHaveValue("3,600");
    await expect(page.getByLabel("Peso líquido (kg)", { exact: true })).toHaveValue("3,000");

    // erro do volume no próprio campo
    const volumes = page.getByLabel("Volumes", { exact: true });
    await parteDaNota(page, "Transporte");
    await volumes.fill("1,5");
    await page.getByTestId("salvar-nota").click();
    await expect(page.locator(".f.has-error", { has: volumes })).toContainText("número inteiro");
    await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });

    // peso digitado fica; o outro continua o dos itens; reabrir e salvar não muda o gravado
    await volumes.fill("2");
    await bruto.fill("4,5");
    const gravar = async () => {
      const salvo = page.waitForResponse((r) => new URL(r.url()).pathname === `/v1/fiscal/nfe/${nota.id}` && r.request().method() === "PUT");
      await page.getByTestId("salvar-nota").click();
      expect((await salvo).status()).toBe(200);
      return (await api.get(`/fiscal/nfe/${nota.id}`)).transporte.volume;
    };
    const volume = await gravar();
    expect(volume).toEqual({ quantidade: "2", peso_bruto: "4.500", peso_liquido: "3.000", peso_liquido_itens: "3.000" });
    await page.goto(`/fiscal/nfe/${nota.id}/editar`);
    await expect(bruto).toHaveValue("4,500");
    expect(await gravar()).toEqual(volume);
  } finally {
    await ctx.close();
  }
});
