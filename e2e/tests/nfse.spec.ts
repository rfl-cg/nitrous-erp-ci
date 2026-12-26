import { expect, test, type Page } from "@playwright/test";
import { cnpjUnico, configFiscal, serieDaRodada } from "./helpers/nfse";
import { apiLogada, cadastrarEmpresa } from "./helpers/empresa";
import { hoje as hojeBR } from "./datas";
import { abrirPaginaVigiada, fecharSemErros } from "./helpers/erros-pagina";

// Etapa 5 (X-07) — NFS-e pelo padrão nacional: configuração da loja, atividades, nota em rascunho, emissão,
// DANFSe, cancelamento e a automação "Nota de serviço" da situação de venda.
// Roda com o emissor simulado (NITROUS_NFSE_SIMULADO=1 ou NITROUS_ENV=test): nada vai à Sefin.

const run = Date.now().toString(36);
const EMAIL = `nfse.${run}@nitrous.test`;
// O emissor simulado lembra os IdDPS (CNPJ, série e número) enquanto a API estiver no ar, para todas as empresas: a empresa de teste usa CNPJ próprio e uma série por rodada (o porquê está em serieDaRodada, helpers/nfse.ts).
const SERIE = String(serieDaRodada());

test.describe.serial("Fiscal: NFS-e", () => {
  let page: Page;
  let api: Awaited<ReturnType<typeof apiLogada>>;
  let erros: string[];
  test.beforeAll(async ({ browser }) => {
    ({ page, erros } = await abrirPaginaVigiada(browser));
  });
  test.afterAll(async () => {
    await fecharSemErros(page, erros);
  });

  test("dock abre Notas de serviços e a lista nasce vazia", async () => {
    await cadastrarEmpresa(page, `Serviços Fiscal ${run}`, EMAIL);
    api = await apiLogada(page.request, EMAIL);
    await api.put("/fiscal/config", configFiscal("Serviços Fiscal Ltda", "Serviços Fiscal", cnpjUnico()));
    await api.post("/clientes", {
      tipo_pessoa: "PJ", nome: "Mercado Serra", razao_social: "Comercial Serra Ltda", documento: "11444777000161", ie: "111222333", tipo_contribuinte: 1,
      enderecos: [{ principal: true, cep: "01310100", logradouro: "Avenida Paulista", numero: "1000", bairro: "Bela Vista", cidade: "São Paulo", uf: "SP" }],
    });
    await page.getByRole("button", { name: "Fiscal", exact: true }).hover();
    const menu = page.getByRole("menu", { name: "Fiscal" });
    await expect(menu.getByRole("menuitem", { name: "Notas de serviços (NFS-e)", exact: true })).toBeVisible();
    await menu.getByRole("menuitem", { name: "Notas de serviços (NFS-e)" }).click();
    await expect(page).toHaveURL(/\/fiscal\/nfse$/);
    await expect(page.getByRole("heading", { level: 1, name: "Notas de serviços (NFS-e)" })).toBeVisible();
    await expect(page.getByText(/Nenhum registro de NFS-e/)).toBeVisible();
    await expect(page.getByText(/Emissor simulado/)).toBeVisible();
  });

  test("configurar a emissão em quatro etapas: padrão nacional, numeração e regime", async () => {
    await page.getByRole("tab", { name: "Configurações da NFS-e" }).click();
    await expect(page).toHaveURL(/\/fiscal\/nfse\/configuracoes$/);
    await expect(page.getByRole("heading", { level: 1, name: "Configurar a emissão de NFS-e" })).toBeVisible();
    await expect(page.getByLabel("Razão social", { exact: true })).toHaveValue("Serviços Fiscal Ltda");
    await page.getByTestId("nfse-im").fill("123456");
    await page.getByTestId("nfse-avancar").click();
    await expect(page.getByRole("heading", { name: "Certificado digital" })).toBeVisible();
    await page.getByRole("button", { name: "Configurar depois" }).click();
    // regime sem apuração escolhida não passa
    await page.getByTestId("nfse-apuracao").selectOption("");
    await page.getByTestId("nfse-avancar").click();
    await expect(page.getByText("Escolha a apuração dos tributos.")).toBeVisible();
    await expect(page.getByLabel("Layout da NFS-e")).toBeDisabled();
    await page.getByTestId("nfse-apuracao").selectOption("1");
    await page.getByTestId("nfse-serie").fill(SERIE);
    await page.getByTestId("nfse-ultimo").fill("10");
    await page.getByTestId("nfse-ambiente").selectOption("2");
    await page.getByTestId("nfse-avancar").click();
    await expect(page.getByTestId("nfse-pronto")).toContainText("Tudo pronto");
    await expect(page.getByTestId("primeira-nota")).toBeVisible();
    const cfg = await api.get("/fiscal/nfse/config");
    expect(cfg).toMatchObject({ layout: "nacional", serie: Number(SERIE), ultimo: 10, ambiente: 2, regime: "sn", apuracao: 1, im: "123456" });
    // a configuração agora é um assistente em tela cheia: sai por "Ir para as notas"
    await page.getByTestId("salvar").click();
    await expect(page).toHaveURL(/\/fiscal\/nfse$/);
  });

  test("atividades de serviço: criar, validar e buscar", async () => {
    await page.getByRole("tab", { name: "Atividades de serviço" }).click();
    await expect(page).toHaveURL(/\/fiscal\/nfse\/atividades$/);
    await expect(page.getByText("Nenhuma atividade de serviço")).toBeVisible();
    await page.getByTestId("nova-atividade").click();
    await page.getByTestId("atividade-nome").fill(`Instalação de redes ${run}`);
    await page.getByTestId("atividade-codigo").fill("12");
    await page.getByTestId("salvar-atividade").click();
    await expect(page.getByText("Confira os campos destacados.").first()).toBeVisible();
    await page.getByTestId("atividade-codigo").fill("010101");
    await page.getByTestId("atividade-aliquota").fill("5");
    await page.getByTestId("salvar-atividade").click();
    await expect(page.getByTestId("linha-atividade")).toHaveCount(1);
    await expect(page.getByRole("row", { name: new RegExp(`Instalação de redes ${run}`) })).toContainText("010101");
    await expect(page.getByRole("row", { name: new RegExp(`Instalação de redes ${run}`) })).toContainText("5,00");
    await page.getByLabel("Buscar atividade").fill("nada parecido");
    await expect(page.getByText("Nenhuma atividade de serviço")).toBeVisible();
    await page.getByLabel("Buscar atividade").fill("redes");
    await expect(page.getByTestId("linha-atividade")).toHaveCount(1);
  });

  test("adicionar NFS-e: cliente, atividade, ISS retido e totais; salvar como rascunho", async () => {
    await page.goto("/fiscal/nfse");
    await page.getByTestId("nova-nfse").first().click();
    await expect(page.getByRole("heading", { level: 1, name: "Nova NFS-e" })).toBeVisible();
    // numeração da configuração: último 10, série da rodada
    await expect(page.getByTestId("nfse-numero")).toHaveAttribute("placeholder", "11");
    // sem o que emitir, o rascunho avisa e o botão de emitir fica travado
    await expect(page.getByTestId("avisos-form")).toContainText("Descrição do serviço");
    await expect(page.getByTestId("salvar-emitir-nfse")).toBeDisabled();
    await page.getByLabel("Buscar cliente").fill("Serra");
    await page.getByRole("option", { name: /Mercado Serra/ }).click();
    await expect(page.getByText("Comercial Serra Ltda")).toBeVisible();
    await page.getByTestId("nfse-descricao").fill("Instalação de rede no escritório");
    await page.getByTestId("nfse-atividade").selectOption({ label: `Instalação de redes ${run}` });
    await expect(page.getByTestId("nfse-codigo")).toHaveValue("010101");
    await expect(page.getByTestId("nfse-aliquota")).toHaveValue("5.00");
    await page.getByTestId("nfse-valor").fill("1000,00");
    await expect(page.getByTestId("nfse-liquido")).toContainText("1.000,00");
    await page.getByTestId("nfse-retido").check();
    // ISS retido (5% de 1000) sai do total com "Descontar impostos do valor total"
    await expect(page.getByTestId("nfse-liquido")).toContainText("950,00");
    await expect(page.getByTestId("avisos-form")).not.toContainText("Para emitir falta");
    await page.getByTestId("salvar-nfse").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("NFS-e nº 11");
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Em aberto");
    await expect(page.getByTestId("avisos-nfse")).toHaveCount(0);
    await expect(page.getByText("Comercial Serra Ltda").first()).toBeVisible();
  });

  test("emitir pela visualização: aprovada pelo emissor simulado, XML e DANFSe", async () => {
    await page.getByTestId("emitir-nfse").click();
    // a emissão valida o XML com xmllint: com a máquina ocupada passa dos 10 s padrão
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Aprovada", { timeout: 40_000 });
    await expect(page.getByText(/emissor simulado/)).toBeVisible();
    await page.getByRole("tab", { name: "Retorno da Sefin" }).click();
    await expect(page.getByText(/^\d{50}$/)).toBeVisible();
    // nota aprovada não se edita
    await page.getByTestId("menu-editar").click();
    await page.getByTestId("editar-nfse").click();
    await expect(page.getByText("Essa NFS-e já foi enviada e não pode ser editada!")).toBeVisible();
    // DANFSe local em HTML, aberto em outra aba
    const [danfse] = await Promise.all([page.context().waitForEvent("page"), page.getByRole("button", { name: /Compartilhar/ }).click().then(() => page.getByTestId("imprimir-danfse").click())]);
    const violacoes: string[] = [];
    danfse.on("console", (m) => { if (/Content Security Policy/i.test(m.text())) violacoes.push(m.text()); });
    await danfse.waitForLoadState();
    await expect(danfse.locator("body")).toContainText("DANFSe");
    await expect(danfse.locator("body")).toContainText("Comercial Serra Ltda");
    await expect(danfse.locator("body")).toContainText("SEM VALIDADE FISCAL");
    // Imprimir: sob a CSP do app (blob: herda a política) o clique é ligado pelo app, não por on*= no HTML.
    await expect.poll(() => danfse.evaluate(() => window.opener === null)).toBe(true);
    await danfse.evaluate(() => { (window as unknown as { __imp: number }).__imp = 0; window.print = () => { (window as unknown as { __imp: number }).__imp++; }; });
    await danfse.getByRole("button", { name: "Imprimir" }).click();
    expect(await danfse.evaluate(() => (window as unknown as { __imp: number }).__imp)).toBe(1);
    expect(violacoes).toEqual([]);
    await danfse.close();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Aprovada");
  });

  /** Abre o DANFSe da nota aberta na visualização, em outra aba (como o usuário), e espera o documento carregar. */
  async function abrirDanfse() {
    const [danfse] = await Promise.all([page.context().waitForEvent("page"), page.getByRole("button", { name: /Compartilhar/ }).click().then(() => page.getByTestId("imprimir-danfse").click())]);
    await danfse.waitForLoadState();
    return danfse;
  }
  /** Páginas do PDF que o navegador gera ao imprimir o documento (o CSS de impressão manda: A4, uma folha). */
  async function paginasImpressas(danfse: Page) {
    const pdf = await danfse.pdf({ format: "A4", printBackground: true, preferCSSPageSize: true });
    return (pdf.toString("latin1").match(/\/Type\s*\/Page[^s]/g) ?? []).length;
  }

  test("DANFSe v1.02 (X-21): do XML autorizado, com QR da consulta pública, marca de homologação e uma página A4", async () => {
    const danfse = await abrirDanfse();
    const corpo = danfse.locator("body");
    await expect(corpo).toContainText("DANFSe v1.02");
    await expect(corpo).toContainText("Documento Auxiliar da NFS-e");
    await expect(danfse.locator(".marca")).toHaveText("SEM VALOR FISCAL"); // homologação: marca d'água diagonal
    await expect(corpo).toContainText("NFS-e SEM VALIDADE JURÍDICA");
    await expect(corpo).toContainText("NFS-e Regular");
    await expect(corpo).toContainText("Simples Nacional na Data de Competência");
    await expect(danfse.locator(".qr svg")).toBeVisible();
    const chave = await danfse.locator(".sec b").first().innerText();
    expect(chave).toMatch(/^\d{50}$/);
    await expect(danfse.locator(".qr a")).toHaveAttribute("href", `https://www.nfse.gov.br/ConsultaPublica/?tpc=1&chave=${chave}`);
    expect(await paginasImpressas(danfse)).toBe(1);
    await danfse.close();
  });

  test("consultar na Sefin e cancelar com justificativa", async () => {
    await page.getByTestId("consultar-nfse").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Aprovada");
    await page.getByTestId("menu-editar").click();
    await page.getByTestId("cancelar-nfse").click();
    await expect(page.getByTestId("confirmar-cancelamento")).toBeDisabled();
    await page.getByLabel("Justificativa do cancelamento").fill("curta");
    await expect(page.getByTestId("confirmar-cancelamento")).toBeDisabled();
    await page.getByLabel("Justificativa do cancelamento").fill("Serviço cancelado a pedido do tomador");
    await page.getByTestId("confirmar-cancelamento").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Cancelada");
    await page.getByRole("tab", { name: "Histórico" }).click();
    await expect(page.getByText("NFS-e cancelada")).toBeVisible();
    await page.getByRole("tab", { name: "Retorno da Sefin" }).click();
    // só o <dd> da aba: o texto também existe na caixa da justificativa enquanto o diálogo fecha
    await expect(page.locator("dd", { hasText: "Serviço cancelado a pedido do tomador" })).toBeVisible();
  });

  test("DANFSe da nota cancelada leva a marca CANCELADA e continua em uma página", async () => {
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Cancelada");
    const danfse = await abrirDanfse();
    await expect(danfse.locator(".marca")).toHaveText("CANCELADA");
    await expect(danfse.locator("body")).toContainText(/NFS-e Cancelada em \d{2}\/\d{2}\/\d{4} \d{2}:\d{2}/);
    expect(await paginasImpressas(danfse)).toBe(1);
    await danfse.close();
  });

  test("lista: busca, situação, busca avançada, emitir pela linha e excluir rascunho", async () => {
    const cli = (await api.get("/clientes?q=Serra")).items[0];
    for (const valor of ["300.00", "450.00"]) {
      await api.post("/fiscal/nfse", { descricao: "Serviço avulso", codigo_tributacao: "170101", valor_servicos: valor, aliquota_iss: "2.00", tomador: { pessoa_id: cli.id } });
    }
    await page.goto("/fiscal/nfse");
    await expect(page.getByTestId("linha-nfse")).toHaveCount(3);
    await page.getByLabel("Buscar NFS-e").fill("Serra");
    await expect(page.getByTestId("linha-nfse")).toHaveCount(3);
    await page.getByLabel("Buscar NFS-e").fill("ninguém");
    await expect(page.getByTestId("linha-nfse")).toHaveCount(0);
    await page.getByLabel("Buscar NFS-e").fill("");
    await page.getByLabel("Situação", { exact: true }).selectOption("cancelada");
    await expect(page.getByTestId("linha-nfse")).toHaveCount(1);
    await page.getByLabel("Situação", { exact: true }).selectOption("aberta");
    await expect(page.getByTestId("linha-nfse")).toHaveCount(2);
    await page.getByLabel("Situação", { exact: true }).selectOption("");
    await page.getByRole("button", { name: /Busca avançada/ }).click();
    await page.getByLabel("RPS", { exact: true }).fill("12");
    await expect(page.getByTestId("linha-nfse")).toHaveCount(1);
    await expect(page.getByTestId("linha-nfse")).toContainText("300,00");
    await page.getByRole("button", { name: "Limpar filtros" }).click();
    await expect(page.getByTestId("linha-nfse")).toHaveCount(3);

    // emitir direto pela linha (menu ⋮)
    const linha = page.getByTestId("linha-nfse").filter({ hasText: "300,00" });
    await linha.getByRole("button", { name: /Ações do nº 12/ }).click();
    await page.getByTestId("emitir-linha").click();
    await expect(linha).toContainText("Aprovada", { timeout: 40_000 });
    // excluir o rascunho que sobrou (confirmação)
    const sobra = page.getByTestId("linha-nfse").filter({ hasText: "450,00" });
    await sobra.getByRole("button", { name: /Ações do nº 13/ }).click();
    await page.getByRole("button", { name: "Excluir", exact: true }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Excluir" }).click();
    await expect(page.getByTestId("linha-nfse")).toHaveCount(2);
  });

  test("situação de venda 'Nota de serviço': gerar e emitir, e Gerar NFS-e pela lista de vendas", async () => {
    const lojas = await api.get("/lojas");
    const cli = (await api.get("/clientes?q=Serra")).items[0];
    await api.post("/servicos", {
      nome: "Manutenção mensal", custo: "50", valor_venda: "300,00", lojas: [{ loja_id: lojas[0].id }],
      fiscal_servico: { codigo_tributacao: "010101", iss: "5", cnae: "6209100" },
    });
    const servicos = await api.get("/servicos?q=Manuten");
    const sit = await api.post("/situacoes-pedido/venda", { nome: `Faturada ${run}`, cor: "verde", nota_servico: "emitir" });
    const sits = await api.get("/situacoes-pedido");
    const aberta = sits.find((x: { etapa: string; nome: string }) => x.etapa === "venda" && x.nome === "Em aberto");
    const hoje = hojeBR();
    const venda = async () =>
      api.post("/vendas", { cliente_id: cli.id, data: hoje, situacao_id: aberta.id, itens: [{ item_id: servicos.items[0].id, quantidade: "1" }] });
    const v1 = await venda();
    await api.put(`/vendas/${v1.id}/situacao`, { situacao_id: sit.id });
    await page.goto("/fiscal/nfse");
    await expect(page.getByTestId("linha-nfse")).toHaveCount(3);
    await page.getByRole("button", { name: "Colunas" }).click();
    await page.getByLabel("Venda", { exact: true }).check();
    const daVenda = page.getByTestId("linha-nfse").filter({ hasText: `#${v1.numero_venda}` });
    await expect(daVenda).toContainText("Aprovada", { timeout: 40_000 });
    await expect(daVenda).toContainText("300,00");

    // "Gerar NFS-e" na lista de vendas abre o rascunho
    await venda();
    await page.goto("/vendas");
    await page.getByRole("checkbox", { name: /Selecionar nº/ }).first().check();
    await page.getByRole("button", { name: /Mais ações/ }).click();
    await page.getByTestId("gerar-nfse").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("NFS-e nº");
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Em aberto");
    await expect(page.getByText("Manutenção mensal")).toBeVisible();
  });

  // ROB-132: só com os números, este CNPJ vira «12345000198», um CPF válido, e a nota sairia para outra pessoa.
  test("tomador digitado à mão: o CNPJ alfanumérico é gravado com as letras", async () => {
    await page.goto("/fiscal/nfse");
    await page.getByTestId("nova-nfse").first().click();
    await page.getByTestId("tomador-documento").fill("12.AHD.345/0001-98");
    await page.getByTestId("tomador-nome").fill("Tomador Alfanumérico");
    await page.getByTestId("nfse-descricao").fill("Consultoria");
    await page.getByTestId("nfse-valor").fill("100,00");
    await page.getByTestId("salvar-nfse").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("NFS-e nº");
    const nota = await api.get(`/fiscal/nfse/${new URL(page.url()).pathname.split("/").pop()}`);
    expect(nota.tomador).toMatchObject({ documento: "12AHD345000198", tipo_documento: "CNPJ" });
  });
});
