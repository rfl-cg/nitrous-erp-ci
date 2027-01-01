import { cadastrarConfirmado } from "./helpers/confirmacao-email";
import { expect, test } from "@playwright/test";
import { destinatarioFiscal } from "./helpers/destinatario";
import { fazerDepois } from "./helpers/primeiro-acesso";
import { verificaAbasRolaveis, verificaLayout, aplicarTema, emTodasAsLarguras } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { apiLogada, emailUnico, cadastrarEmpresa, SENHA } from "./helpers/empresa";
import { CNPJ_LOJA, INFO_NFE_SIMPLES, configFiscal } from "./helpers/nfse";
import { xmlNota } from "./helpers/nfe-xml";
import { MEIO_DIA_FISCAL } from "./datas";
import { TEMPO } from "./helpers/tempos";
import { abaDaNota } from "./helpers/nota-celular";

// M-13: o módulo Fiscal no celular e no tablet. API com emissor simulado (nenhuma chamada à SEFAZ).
// Roda no desktop (sanidade, sem medição de toque) e nos 5 perfis de toque.

const configLoja = configFiscal("Mercado Fiscal M13 Ltda", "Mercado Fiscal M13", CNPJ_LOJA, { infoNfe: INFO_NFE_SIMPLES });

test("fiscal: listas, emissão, XML, compras e auxiliares sem rolagem lateral nos perfis de toque", async ({ page }, info) => {
  test.setTimeout(TEMPO.outro(420_000));
  const touch = perfil(info).toque;
  const { celular, tabletEstreito } = perfil(info);
  const minimo = 44; // a medição só roda no toque: no computador há animações infinitas que travam o `getAnimations`
  const email = emailUnico("m13", info);
  await cadastrarEmpresa(page, "Fiscal M13", email, { nome: "Admin M13" });
  const api = await apiLogada(page.request, email);

  await api.put("/fiscal/config", configLoja);
  const lojas = await api.get("/lojas");
  const tabelas = await api.get("/tabelas-preco");
  const unidades = await api.get("/unidades");
  const cli = await api.post("/clientes", {
    tipo_pessoa: "PJ", nome: "Mercado Serra", razao_social: "Comercial Serra Ltda", documento: "11444777000161", ie: "111222333", tipo_contribuinte: 1, email: "compras@nitrous.test",
    enderecos: [{ principal: true, cep: "01310100", logradouro: "Avenida Paulista", numero: "1000", bairro: "Bela Vista", cidade: "São Paulo", uf: "SP" }],
  });
  const arroz = (await api.post("/produtos", {
    nome: "Arroz 5 kg", ncm: "10063021", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id, custo: "10,00",
    precos: [{ tabela_id: tabelas[0].id, valor: "20,00" }], lojas: [{ loja_id: lojas[0].id, atual: "500" }],
  })).id as string;
  const nats = await api.get("/fiscal/naturezas?per_page=100");
  const natureza = nats.items.find((n: { nome: string }) => n.nome === "Venda de mercadoria").id as string;
  const natBalcao = nats.items.find((n: { nome: string }) => n.nome === "Venda balcão").id as string;
  // data-real: as notas emitidas abaixo levam a hora do envio (dhEmi ≈ agora) e as listas abrem no mês corrente; nada confere data
  const rascunho = async (nome: string) => (await api.post("/fiscal/nfe", { natureza_id: natureza, destinatario: destinatarioFiscal(nome), itens: [{ item_id: arroz, quantidade: "1", valor_unit: "20,00" }] })) as { id: string; numero: number };
  const emitida = await rascunho("Cliente Emitido Com Nome Bem Comprido Ltda");
  await api.post(`/fiscal/nfe/${emitida.id}/emitir`);
  const aberta = await rascunho("Cliente Em Rascunho");
  const nfce = (await api.post("/fiscal/nfce", { natureza_id: natBalcao, itens: [{ item_id: arroz, quantidade: "2", valor_unit: "20,00" }], pagamentos: [{ meio: "01", valor: "40.00" }] })) as { id: string };
  const nfse = await api.post("/fiscal/nfse", { descricao: "Serviço avulso M13", codigo_tributacao: "170101", valor_servicos: "300.00", aliquota_iss: "2.00", tomador: { pessoa_id: cli.id } }).catch(() => null);

  const nav = ".top, .gv, .page-head .btn, .page-head .icon-btn, .toolbar .btn, .toolbar .chip, .tabs .tab, .lista-cartao .row-act .icon-btn, .lista-cartao input, .lista-cartao .btn, .lote-cartoes .btn, .pager .btn, .table-foot .btn";
  const conferir = async (rota: string, esperado: string | RegExp, opcoes?: Parameters<typeof verificaLayout>[1]) => {
    await page.goto(rota);
    await expect(typeof esperado === "string" ? page.getByText(esperado).first() : page.getByRole("heading", { level: 1 }).filter({ hasText: esperado })).toBeVisible();
    if (touch) await verificaLayout(page, { minimo, navegacao: nav, ...opcoes });
    for (const theme of ["light", "dark"]) {
      await aplicarTema(page, theme);
      await page.screenshot({ path: info.outputPath(`${rota.replaceAll("/", "-")}-${theme}.png`), fullPage: true });
    }
    await aplicarTema(page, "light");
  };

  // listas
  await conferir("/fiscal/nfe", "Cliente Emitido Com Nome Bem Comprido Ltda");
  if (celular) {
    // lote por toque: seleciona o cartão e abre o mesmo menu de "Mais ações"
    await page.getByRole("button", { name: "Mais ações" }).click();
    await page.getByTestId("selecionar-notas").click();
    await page.getByTestId("linha-nota-55").filter({ hasText: "Cliente Emitido" }).click();
    await page.getByTestId("lote-acoes").click();
    await expect(page.getByRole("button", { name: "Exportar XMLs" })).toBeVisible();
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: "Fechar seleção" }).click();
  }
  await conferir("/fiscal/nfce", /Notas do consumidor|NFC-e/);
  await conferir("/fiscal/nfse", /NFS-e/);

  // detalhe da nota emitida e do rascunho
  await conferir(`/fiscal/nfe/${emitida.id}`, /NF-e nº/);
  for (const aba of ["Destinatário", "Transporte", "Detalhes", "Envios", "Histórico"]) {
    await abaDaNota(page, aba as Parameters<typeof abaDaNota>[1]);
    if (touch) await verificaLayout(page, { minimo, navegacao: nav });
  }
  await conferir(`/fiscal/nfe/${aberta.id}`, /NF-e nº/);
  await conferir(`/fiscal/nfce/${nfce.id}`, /NFC-e nº/);

  // formulários de emissão
  await conferir("/fiscal/nfe/novo", /Nova NF-e/, { formularios: true });
  await conferir(`/fiscal/nfe/${aberta.id}/editar`, /NF-e/, { formularios: true });
  await conferir("/fiscal/nfce/novo", /Nova NFC-e/, { formularios: true });
  await conferir("/fiscal/nfse/novo", /NFS-e/, { formularios: true });
  if (nfse) await conferir(`/fiscal/nfse/${nfse.id}`, /NFS-e/);

  // importar XML e notas de compras
  await page.clock.setFixedTime(MEIO_DIA_FISCAL); // o XML é do DIA_FISCAL; as notas emitidas acima são do dia do servidor
  await conferir("/fiscal/importar-xml", /Importar XML/);
  await conferir("/fiscal/notas-compras", /Notas de compras/);
  await page.getByTestId("arquivos-compras").setInputFiles([{ name: "alfa.xml", mimeType: "text/xml", buffer: Buffer.from(xmlNota("22333444000181", "Alfa Distribuidora Ltda", CNPJ_LOJA, "Mercado Fiscal M13 Ltda", 7001)) }]);
  await expect(page.getByTestId("resultado-importacao")).toContainText("1 importado,");
  if (touch) await verificaLayout(page, { minimo, navegacao: nav });

  // configuração e opções auxiliares
  await conferir("/fiscal/auxiliares", /Impostos e certificado|Naturezas/);
  for (const aba of ["Tributações", "Configurações", "Certificado digital"]) {
    await page.getByRole("tab", { name: aba }).click();
    if (touch) await verificaLayout(page, { minimo, navegacao: nav, formularios: true });
  }
  if (touch) await verificaAbasRolaveis(page);
  await conferir("/fiscal/nfse/atividades", /atividades|Atividades/);
  await conferir("/fiscal/nfse/configuracoes", /Configurar a emissão de NFS-e/, { formularios: true });
  // no celular a NFS-e não tem barra de abas (atividades e configurações abrem por «Mais ações»); lá as abas se conferem nos cadastros auxiliares, acima
  if (touch && !celular) await verificaAbasRolaveis(page);
});

test("assinatura do XML aparece nas notas recebidas e na prévia da compra", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const touch = Boolean(info.project.use.isMobile || info.project.use.hasTouch);
  const cadastro = await cadastrarConfirmado(page.request, "/v1/auth/cadastro", {
    data: { empresa: "Mercado XML", nome: "Admin XML", email: emailUnico("xml.x25", info), senha: SENHA },
  });
  expect(cadastro.ok(), await cadastro.text()).toBeTruthy();
  await page.clock.setFixedTime(MEIO_DIA_FISCAL);
  await page.goto("/");
  await fazerDepois(page);
  await page.goto("/fiscal/notas-compras");
  const xml = xmlNota("22333444000181", "Alfa Distribuidora Ltda", CNPJ_LOJA, "Mercado XML", 7001);
  await page.getByTestId("arquivos-compras").setInputFiles([{ name: "alfa.xml", mimeType: "text/xml", buffer: Buffer.from(xml) }]);
  await expect(page.getByTestId("resultado-importacao")).toContainText("1 importado,");
  await expect(page.getByTestId("resultado-importacao")).toContainText("Sem assinatura");
  const notaCompra = page.getByTestId("linha-nota-compra").filter({ hasText: "Alfa Distribuidora Ltda" });
  await expect(notaCompra.getByText("Sem assinatura", { exact: true })).toBeVisible();
  const conferirSelo = async (tela: string) => {
    const larguras = touch ? [page.viewportSize()!.width] : [1920, 1366];
    await emTodasAsLarguras(page, async ({ width: largura, tema }) => {
      await verificaLayout(page, { minimo: touch ? 44 : 0 });
      await page.screenshot({ path: info.outputPath(`assinatura-${tela}-${largura}-${tema}.png`), fullPage: true });
    }, { larguras, redimensionar: !touch });
    await aplicarTema(page, "light");
  };
  await conferirSelo("nota-compra");
  // no celular as ações da nota de compra ficam na folha que a linha abre
  if (perfil(info).celular) {
    await notaCompra.click();
    await page.getByTestId("gerar-compra").click();
  } else await notaCompra.getByTestId("gerar-compra").click();
  await expect(page).toHaveURL(/\/estoque\/compras-produtos\/nova$/);
  const previa = perfil(info).celular ? page.getByTestId("compra-xml-celular") : page.locator("#c-dados");
  await expect(previa.getByText("Sem assinatura", { exact: true })).toBeVisible();
  await conferirSelo("previa-compra");
});
