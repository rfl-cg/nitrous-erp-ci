import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { conferirAlturaDeToque, verificaNaTela, semRolagemLateral, emTodasAsLarguras } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { MEIO_DIA_FISCAL } from "./datas";

// X-30b (NT 2026.005): atividade do Simples (cAtivSN) escolhida por item na NF-e, com o 90 sugerido na transferência a partir de 2027.

test("escolhe a atividade do Simples por item e mostra o 90 sugerido na transferência", async ({ browser, isMobile, hasTouch }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const ctx = await contextoDoPerfil(browser, info, { viewportPadrao: { width: 1366, height: 850 } });
  const page = await ctx.newPage();
  try {
    const empresaApi = await empresaPorApi(page.request, { prefixo: "atividade.item", empresa: "Simples Atividade E2E", nome: "Dono Simples", base, verificarGet: true }, info);
    await empresaApi.put("/fiscal/config", {
      razao_social: "Simples Atividade Ltda", cnpj: "11222333000181", fantasia: "Simples Atividade", ie: "123456789", im: "", cnae: "4781400", crt: 1,
      cep: "01001000", logradouro: "Rua da Loja", numero: "10", complemento: "", bairro: "Centro", cidade: "São Paulo", uf: "SP", codigo_municipio: "3550308",
      telefone: "1130000000", email: "fiscal@nitrous.test",
      nfe: { ambiente: 2, serie: 1, ultimo: 0, icms_fora_base_piscofins: false, danfe_simplificado: false, info_complementar: "" },
      nfce: { ambiente: 2, serie: 2, ultimo: 0, id_token: "000001", info_complementar: "" },
      xml_autorizados: [], atividade_sn: "01",
    });
    const [lojas, unidades, naturezas] = await Promise.all([empresaApi.get("/lojas"), empresaApi.get("/unidades"), empresaApi.get("/fiscal/naturezas?per_page=100")]);
    const venda = naturezas.items.find((n: { nome: string }) => n.nome === "Venda de mercadoria");
    const produto = await empresaApi.post("/produtos", { nome: "Camiseta lisa", ncm: "61091000", unidade_id: unidades[0].id, custo: "20", lojas: [{ loja_id: lojas[0].id, atual: "5" }] });
    const itens = [
      { item_id: produto.id, quantidade: "1", valor_unit: "50" },
      { item_id: produto.id, quantidade: "1", valor_unit: "50", cfop: "5152" },
    ];
    const destinatario = { documento: "11444777000161", nome: "Comercial Serra Ltda", ie: "111222333", cep: "01310100", logradouro: "Avenida Paulista", numero: "1000",
      bairro: "Bela Vista", cidade: "São Paulo", codigo_municipio: "3550308", uf: "SP" };
    const nota2027 = await empresaApi.post("/fiscal/nfe", { natureza_id: venda.id, emissao: "2027-01-05T10:00", destinatario, itens });
    const notaAntes = await empresaApi.post("/fiscal/nfe", { natureza_id: venda.id, emissao: "2026-12-10T10:00", destinatario, itens });

    // Nota emitida antes de 14/12/2026 (data fixa: «hoje» já passou dela): o campo não aparece, a tela segue como antes.
    // o relógio do navegador no dia da nota: rascunho de ano anterior abriria com a data de hoje
    await page.clock.setFixedTime(MEIO_DIA_FISCAL);
    await page.goto(`/fiscal/nfe/${notaAntes.id}/editar`);
    await page.getByLabel("Tributação do item 1").click();
    await expect(page.getByRole("dialog", { name: "Tributação do item 1" })).toContainText("ICMS");
    await expect(page.getByLabel("Atividade do Simples do item", { exact: true })).toHaveCount(0);

    await page.goto(`/fiscal/nfe/${nota2027.id}/editar`);
    const campo = page.getByLabel("Atividade do Simples do item", { exact: true });
    await page.getByLabel("Tributação do item 1").click();
    const dialogo1 = page.getByRole("dialog", { name: "Tributação do item 1" });
    await expect(dialogo1.getByText("Na nota: 01 · Revenda de mercadorias ou industrializados.", { exact: true })).toBeVisible();
    await expect(campo).toHaveValue("");
    await dialogo1.getByRole("button", { name: "Concluir" }).click();

    await page.getByLabel("Tributação do item 2").click();
    const dialogo2 = page.getByRole("dialog", { name: "Tributação do item 2" });
    await expect(dialogo2.getByText("Sugerida: 90 (devolução, transferência, remessa ou bonificação).", { exact: true })).toBeVisible();
    const larguras = hasTouch ? [page.viewportSize()!.width] : [1366, 1920];
    await emTodasAsLarguras(page, async () => {
      await verificaNaTela(campo, "atividade do item");
      await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });
      if (isMobile || hasTouch) {
        const medidas = await campo.evaluate((el) => ({ altura: el.getBoundingClientRect().height, fonte: parseFloat(getComputedStyle(el).fontSize) }));
        conferirAlturaDeToque(medidas.altura);
        expect(medidas.fonte).toBeGreaterThanOrEqual(16);
      }
    }, { larguras, altura: "atual" });

    await campo.selectOption("02");
    await expect(dialogo2.getByText("Selecionada apenas para este item.", { exact: true })).toBeVisible();
    await dialogo2.getByRole("button", { name: "Concluir" }).click();
    const salvo = page.waitForResponse((res) => new URL(res.url()).pathname === `/v1/fiscal/nfe/${nota2027.id}` && res.request().method() === "PUT");
    await page.getByTestId("salvar-nota").click();
    const resposta = await salvo;
    expect(resposta.status(), await resposta.text()).toBe(200);
    const gravada = await empresaApi.get(`/fiscal/nfe/${nota2027.id}`);
    expect(gravada.itens.map((i: { atividade_sn?: string }) => i.atividade_sn ?? "")).toEqual(["", "02"]);

    // Volta para «Automática»: o 90 sugerido reaparece.
    await page.goto(`/fiscal/nfe/${nota2027.id}/editar`);
    await page.getByLabel("Tributação do item 2").click();
    await expect(campo).toHaveValue("02");
    await campo.selectOption("");
    await expect(page.getByRole("dialog", { name: "Tributação do item 2" }).getByText("Sugerida: 90 (devolução, transferência, remessa ou bonificação).", { exact: true })).toBeVisible();
  } finally {
    await ctx.close();
  }
});
