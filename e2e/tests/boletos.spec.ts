import { cadastrarConfirmado } from "./helpers/confirmacao-email";
import { expect, test, type Page } from "@playwright/test";
import { lerDownload } from "./helpers/arquivos";
import { apiLogada, SENHA } from "./helpers/empresa";
import { contaBancaria, planoDeContas } from "./helpers/financeiro-api";
import { abrirPaginaVigiada } from "./helpers/erros-pagina";

// Etapa 4 (F-06) — Boletos por CNAB 240/400: configuração, geração, impressão, remessa e retorno de ponta a ponta.

const run = Date.now().toString(36);
const EMAIL = `boletos.${run}@nitrous.test`;
const CNPJ_LOJA = "11222333000181";
const CNPJ_CLIENTE = "11444777000161";

/** Retorno CNAB 240 do Banco do Brasil montado pelas posições do manual (segmentos T e U). */
function retornoBB(nsa: number, ocorrencias: { nosso: string; codigo: string; valor: string; pago: string; venc: string }[]) {
  const nova = () => Array(240).fill(" ") as string[];
  const set = (l: string[], ini: number, fim: number, s: string) => {
    for (let i = 0; i < fim - ini + 1; i++) l[ini - 1 + i] = s[i] ?? " ";
  };
  const z = (n: number | string, w: number) => String(n).padStart(w, "0");
  const cent = (v: string) => v.replace(/[.,]/g, "");
  const linhas: string[] = [];
  const h = nova();
  set(h, 1, 3, "001");
  set(h, 4, 7, "0000");
  set(h, 8, 8, "0");
  // a conta de cobrança configurada no teste: convênio 1234567, agência 1234-5 e conta 12345-6
  set(h, 33, 41, "001234567");
  set(h, 53, 57, "01234");
  set(h, 59, 70, "000000012345");
  set(h, 73, 102, "LOJA BOLETOS E2E");
  set(h, 143, 143, "2");
  set(h, 144, 151, "12122026");
  set(h, 158, 163, z(nsa, 6));
  linhas.push(h.join(""));
  let seq = 0;
  for (const o of ocorrencias) {
    seq++;
    const t = nova();
    set(t, 1, 3, "001");
    set(t, 4, 7, "0001");
    set(t, 8, 8, "3");
    set(t, 9, 13, z(seq, 5));
    set(t, 14, 14, "T");
    set(t, 16, 17, o.codigo);
    set(t, 38, 57, o.nosso);
    set(t, 74, 81, o.venc);
    set(t, 82, 96, z(cent(o.valor), 15));
    set(t, 199, 213, z(210, 15));
    linhas.push(t.join(""));
    seq++;
    const u = nova();
    set(u, 1, 3, "001");
    set(u, 4, 7, "0001");
    set(u, 8, 8, "3");
    set(u, 9, 13, z(seq, 5));
    set(u, 14, 14, "U");
    set(u, 16, 17, o.codigo);
    set(u, 18, 32, z(0, 15));
    set(u, 33, 47, z(0, 15));
    set(u, 78, 92, z(cent(o.pago), 15));
    set(u, 138, 145, "11122026");
    set(u, 146, 153, "12122026");
    linhas.push(u.join(""));
  }
  const f = nova();
  set(f, 1, 3, "001");
  set(f, 4, 7, "9999");
  set(f, 8, 8, "9");
  linhas.push(f.join(""));
  return Buffer.from(linhas.join("\r\n") + "\r\n", "latin1");
}

test.describe.serial("Boletos bancários", () => {
  let page: Page;
  let api: Awaited<ReturnType<typeof apiLogada>>;
  let remessaArquivo = "";
  let retorno: Buffer;
  let erros: string[];
  test.beforeAll(async ({ browser }) => {
    ({ page, erros } = await abrirPaginaVigiada(browser));
  });
  test.afterAll(async () => page.close());

  test("dock abre o submenu e a lista começa vazia", async () => {
    // api:ok o spec testa a tela do boleto e o e-mail fixo do describe (EMAIL) entra pelo cadastro por token com cookie de sessão
    const r = await cadastrarConfirmado(page.request, "/v1/auth/cadastro?modo=token", { data: { empresa: `Mercado Boletos ${run}`, nome: "Admin Boletos", email: EMAIL, senha: SENHA, cnpj: CNPJ_LOJA } });
    expect(r.ok(), await r.text()).toBeTruthy();
    await page.goto("/"); // o cadastro já deixou o cookie de sessão
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin");
    await page.getByRole("button", { name: "Financeiro", exact: true }).hover();
    const menu = page.getByRole("menu", { name: "Financeiro" });
    await expect(menu).toBeVisible();
    for (const s of ["Boletos emitidos", "Exportar remessa", "Importar retorno"]) await expect(menu.getByRole("menuitem", { name: s })).toBeVisible();
    await menu.getByRole("menuitem", { name: "Boletos emitidos" }).click();
    await expect(page).toHaveURL(/\/financeiro\/boletos$/);
    await expect(page.getByText("Nenhum boleto emitido")).toBeVisible();
    await expect(page.getByText("Remessa para o banco")).toBeVisible();
  });

  test("prepara conta, cliente e a forma de pagamento com boleto", async () => {
    api = await apiLogada(page.request, EMAIL, { verificarGet: true });
    const contaId = await contaBancaria(api);
    await api.put(`/financeiro/contas-bancarias/${contaId}`, { nome: "Banco do Brasil PJ", banco: "Banco do Brasil", agencia: "1234-5", conta: "12345-6" });
    await api.post("/clientes", { tipo_pessoa: "PJ", nome: "Mercado Serra", razao_social: "Comercial Serra Ltda", documento: CNPJ_CLIENTE, email: `cliente.${run}@nitrous.test`, enderecos: [{ cep: "44001-000", logradouro: "Rua das Flores", numero: "120", bairro: "Centro", cidade: "Feira de Santana", uf: "BA" }] });
    await page.goto("/financeiro/auxiliares");
    await page.getByRole("tab", { name: "Formas de pagamento" }).click();
    const linha = page.getByTestId("linha-forma").filter({ hasText: "Boleto" }).first();
    await linha.getByRole("button", { name: /Editar/ }).click();
    // api:ok este spec testa a tela de configuração do boleto (boleto-config), não o cadastro por API
    await page.getByLabel(/Emitir boletos/).check();
    const cfg = page.getByTestId("boleto-config");
    await expect(cfg).toBeVisible();
    await expect(cfg.getByRole("heading", { name: "Configuração do boleto" })).toBeVisible();
    // banco sem layout aparece, mas não dá para escolher o layout
    await cfg.getByTestId("boleto-banco").selectOption("001");
    await cfg.getByTestId("boleto-conta").selectOption({ label: "Banco do Brasil PJ" });
    await cfg.getByTestId("boleto-carteira").fill("17");
    await cfg.getByTestId("boleto-convenio").fill("123");
    await cfg.getByTestId("boleto-salvar-config").click(); // api:ok este spec testa o salvar da configuração do boleto pela tela
    await expect(cfg.getByText(/convênio precisa ter 7 dígitos/)).toBeVisible();
    await cfg.getByTestId("boleto-convenio").fill("1234567");
    await cfg.getByTestId("boleto-salvar-config").click();
    await expect(page.getByText("Configuração do boleto salva")).toBeVisible();
    await expect(cfg.getByText("Configuração completa")).toBeVisible();
    await expect(cfg.getByText(/ainda sem homologação/i)).toBeVisible();
    await page.getByRole("button", { name: "Atualizar" }).click();
    await expect(page.getByText("Forma de pagamento salva")).toBeVisible();
  });

  test("gera boletos a partir de recebimentos e imprime com código de barras", async () => {
    const formas = (await api.get("/financeiro/formas-pagamento")) as { id: string; tipo: string; emite_boleto: boolean }[];
    // roteiro:financeiro-base:ok este spec confere o `emite_boleto` da forma que a tela de configuração salvou, não só o id
    const forma = formas.find((f) => f.tipo === "boleto")!;
    expect(forma.emite_boleto).toBe(true);
    const planoId = await planoDeContas(api, "receita");
    const contaId = await contaBancaria(api);
    const cliente = (await api.get("/clientes?q=Serra")).items[0].id as string;
    await api.post("/financeiro/contas-a-receber", {
      descricao: "Venda a prazo", competencia: "2026-11-01", vencimento: "2026-12-10", valor: "1000,00", pessoa_id: cliente, plano_conta_id: planoId,
      forma_pagamento_id: forma.id, conta_bancaria_id: contaId, parcelamento: { quantidade: 2, intervalo_dias: 30 },
    });
    await page.goto("/financeiro/boletos");
    await expect(page.locator(".bol-benef")).toContainText("Envio por e-mail e WhatsApp"); // vazio: o texto já não diz «Em breve»
    await expect(page.locator(".bol-benef")).not.toContainText(/em breve/i);
    await page.getByTestId("gerar-boletos").click();
    await expect(page.getByTestId("linha-elegivel")).toHaveCount(2);
    await page.getByRole("checkbox", { name: "Selecionar todos" }).check();
    await page.getByTestId("confirmar-gerar-boletos").click();
    await expect(page.getByText("2 boletos gerados")).toBeVisible();

    // a lista traz o período do mês: abre todo o período
    await page.getByTestId("periodo").click();
    await page.getByRole("button", { name: "Todo o período" }).click();
    await expect(page.getByTestId("linha-boleto")).toHaveCount(2);
    await expect(page.getByTestId("linha-boleto").first()).toContainText("12345670000000001");
    await expect(page.getByTestId("linha-boleto").first()).toContainText("Não enviado");
    await expect(page.getByTestId("linha-boleto").first()).toContainText("R$ 500,00");
    await expect(page.getByTestId("resumo-nao_enviado")).toContainText("2 boletos");

    // imprimir: recibo e ficha com linha digitável e código de barras ITF (114 barras)
    await page.getByTestId("imprimir-boleto").first().click();
    const doc = page.getByTestId("boleto-documento");
    await expect(doc).toContainText("Banco do Brasil");
    await expect(doc).toContainText("001-9");
    await expect(doc).toContainText(`Mercado Boletos ${run}`);
    await expect(doc).toContainText("Comercial Serra Ltda");
    await expect(doc).toContainText("11.444.777/0001-61");
    await expect(page.getByTestId("linha-digitavel").first()).toHaveText(/^\d{5}\.\d{5} \d{5}\.\d{6} \d{5}\.\d{6} \d \d{14}$/);
    await expect(page.getByTestId("codigo-barras").locator("rect")).toHaveCount(114);
    // A mesma ação no toque compartilha o documento completo, sem enviar mensagens.
    await page.evaluate(() => {
      document.documentElement.dataset.ui = 'celular';
      Object.defineProperty(navigator, 'canShare', { configurable: true, value: () => true });
      Object.defineProperty(navigator, 'share', { configurable: true, value: async (data: ShareData) => {
        (window as any).__boletoCompartilhado = await data.files![0].text();
      } });
    });
    await page.getByTestId('imprimir').click();
    const folha = page.getByRole('dialog', { name: 'Imprimir e compartilhar' });
    await folha.getByRole('button', { name: 'Compartilhar', exact: true }).click();
    await expect.poll(() => page.evaluate(() => (window as any).__boletoCompartilhado)).toContain('Comercial Serra Ltda');
    expect(await page.evaluate(() => (window as any).__boletoCompartilhado)).toContain('<svg');
    await folha.getByRole('button', { name: 'Fechar', exact: true }).click();
    await page.evaluate(() => { document.documentElement.dataset.ui = 'desktop'; });

    await expect(page.getByText(/ainda não foi conferido com arquivo real/)).toBeVisible();
    await page.getByRole("button", { name: "Fechar" }).last().click();

    // «Enviar ao cliente» (BOL-01) abre o envio por e-mail/WhatsApp da conta, não mais o aviso «em breve»
    await page.getByRole("button", { name: /^Mais ações do boleto/ }).first().click();
    await page.getByTestId("boleto-enviar-cliente").click();
    await expect(page.getByTestId("enviar-boleto-canal")).toBeVisible();
    await expect(page.getByTestId("enviar-boleto-confirmar")).toBeVisible();
    await page.getByRole("button", { name: "Fechar" }).last().click();
    await expect(page.getByTestId("enviar-boleto-canal")).toHaveCount(0);
  });

  test("cancelar um boleto não enviado libera outro para o mesmo recebimento", async () => {
    await page.goto("/financeiro/boletos");
    await page.getByTestId("periodo").click();
    await page.getByRole("button", { name: "Todo o período" }).click();
    const segunda = page.getByTestId("linha-boleto").nth(1);
    await segunda.getByRole("button", { name: /Mais ações do boleto/ }).click();
    await page.getByRole("button", { name: "Cancelar boleto" }).click();
    await page.getByRole("button", { name: "Cancelar boleto" }).last().click();
    await expect(page.getByText("Boleto cancelado")).toBeVisible();
    await expect(segunda).toContainText("Cancelado");
    // o recebimento pode ganhar outro boleto
    await page.getByTestId("gerar-boletos").click();
    await expect(page.getByTestId("linha-elegivel")).toHaveCount(1);
    await page.getByRole("checkbox", { name: /Selecionar recebimento/ }).check();
    await page.getByTestId("confirmar-gerar-boletos").click();
    await expect(page.getByText("1 boleto gerado")).toBeVisible();
    await expect(page.getByTestId("linha-boleto")).toHaveCount(3);
    await expect(page.getByTestId("linha-boleto").filter({ hasText: "12345670000000003" })).toContainText("Não enviado");
  });

  test("exporta a remessa: filtra, marca e baixa o arquivo CNAB 240", async () => {
    await page.goto("/financeiro/boletos");
    await page.getByTestId("mais-acoes-boletos").click();
    await page.getByRole("link", { name: "Exportar remessa" }).click();
    await expect(page).toHaveURL(/\/financeiro\/boletos\/remessa$/);
    await expect(page.getByText("Veja como funciona")).toBeVisible();
    await expect(page.getByText(/Boleto registrado/)).toBeVisible();
    // sem forma de pagamento, a busca é recusada
    await page.getByTestId("remessa-buscar").click();
    await expect(page.getByText("Selecione a forma de pagamento dos boletos.").first()).toBeVisible();
    await page.getByTestId("remessa-forma").selectOption({ index: 1 });
    await page.getByTestId("remessa-de").fill("2020-01-01");
    await page.getByTestId("remessa-ate").fill("2099-12-31");
    await page.getByTestId("remessa-buscar").click();
    // dois novos podem entrar (o cancelado não leva nada)
    await expect(page.getByTestId("linha-remessa")).toHaveCount(2);
    await page.getByTestId("remessa-marcar-todos").check();
    await expect(page.getByTestId("remessa-total")).toHaveText("R$ 1.000,00");
    await page.getByTestId("remessa-gerar").click();
    await expect(page.getByText(/Remessa nº 1 gerada com 2 boleto/)).toBeVisible();
    await expect(page.getByTestId("remessa-arquivo")).toContainText(".REM");
    await expect(page.getByText(/ainda sem homologação/i)).toBeVisible();
    const baixa = page.waitForEvent("download");
    await page.getByTestId("remessa-baixar").click();
    const download = await baixa;
    remessaArquivo = await lerDownload(download, "latin1");
    expect(download.suggestedFilename()).toMatch(/^CB\d{6}\d{2}\.REM$/);
    const linhas = remessaArquivo.split("\r\n").filter((l) => l !== "");
    expect(linhas).toHaveLength(2 + 2 * 3 + 2); // header de arquivo e de lote, P Q R por boleto, trailers
    for (const l of linhas) expect(l).toHaveLength(240);
    expect(linhas[0].slice(0, 3)).toBe("001");
    expect(linhas[2].slice(13, 14)).toBe("P");
    expect(linhas[2].slice(37, 54)).toBe("12345670000000001");
    expect(linhas[3]).toContain("COMERCIAL SERRA LTDA");
    // os dois boletos agora aparecem como Enviado
    await page.getByRole("link", { name: "Ver boletos" }).click();
    await page.getByTestId("periodo").click();
    await page.getByRole("button", { name: "Todo o período" }).click();
    await expect(page.getByTestId("linha-boleto").filter({ hasText: "Enviado" })).toHaveCount(2);
  });

  test("importa o retorno, confere e baixa; o mesmo arquivo não baixa duas vezes", async () => {
    const boletos = (await api.get("/financeiro/boletos?situacao=enviado&sort=numero&per_page=50")).items as { nosso_numero: string; valor: string }[];
    expect(boletos).toHaveLength(2);
    retorno = retornoBB(7, [
      { nosso: boletos[0].nosso_numero, codigo: "06", valor: "500.00", pago: "500.00", venc: "10122026" },
      { nosso: boletos[1].nosso_numero, codigo: "02", valor: "500.00", pago: "0.00", venc: "09012027" },
      { nosso: "99999990000000009", codigo: "06", valor: "10.00", pago: "10.00", venc: "10122026" },
    ]);
    await page.goto("/financeiro/boletos/retorno");
    await expect(page.getByText("Solte o arquivo aqui ou clique para selecionar")).toBeVisible();
    // sem forma e sem arquivo, nada acontece
    await page.getByTestId("retorno-carregar").click();
    await expect(page.getByText("Selecione a forma de pagamento dos boletos.")).toBeVisible();
    await expect(page.getByText("Selecione o arquivo de retorno do banco.")).toBeVisible();
    // arquivo que não é retorno
    await page.getByTestId("retorno-forma").selectOption({ index: 1 });
    await page.getByTestId("retorno-arquivo").setInputFiles({ name: "lixo.ret", mimeType: "text/plain", buffer: Buffer.from("isto não é CNAB\r\n") });
    await page.getByTestId("retorno-carregar").click();
    await expect(page.getByTestId("retorno-erro")).toContainText("Não foi possível ler o arquivo");
    // o arquivo certo
    await page.getByTestId("retorno-arquivo").setInputFiles({ name: "CB121226.RET", mimeType: "text/plain", buffer: retorno });
    await page.getByTestId("retorno-carregar").click();
    const conf = page.getByTestId("retorno-conferencia");
    await expect(conf).toBeVisible();
    await expect(conf.getByTestId("linha-retorno")).toHaveCount(3);
    await expect(conf.getByTestId("linha-retorno").nth(0)).toContainText("Pago");
    await expect(conf.getByTestId("linha-retorno").nth(1)).toContainText("Entrada confirmada");
    await expect(conf.getByTestId("linha-retorno").nth(2)).toContainText("Boleto não encontrado");
    // o pagamento já vem marcado; a data, os juros, o desconto e a tarifa são editáveis
    await expect(conf.getByTestId("retorno-marcados")).toHaveText("1 boleto marcado para baixa");
    const pago = conf.getByTestId("linha-retorno").nth(0);
    await expect(pago.getByRole("checkbox")).toBeChecked();
    await expect(pago.getByLabel("Tarifa")).toHaveValue("2,10");
    await expect(pago.getByLabel("Pago em")).toHaveValue("2026-12-11");
    await pago.getByLabel("Juros").fill("1,50");
    await pago.getByLabel("Desconto").fill("1,50");
    await page.getByTestId("retorno-baixar").click();
    await page.getByRole("button", { name: "Baixar", exact: true }).last().click();
    await expect(page.getByText("1 baixado · 1 boleto atualizado")).toBeVisible();
    await expect(page.getByRole("heading", { name: "Retorno processado" })).toBeVisible();
    await expect(page.getByTestId("linha-retorno").nth(0)).toContainText("Baixado");

    // o recebimento ficou quitado, com a tarifa informada na baixa
    const recebimentos = (await api.get("/financeiro/contas-a-receber?status=confirmado&per_page=10&de=2020-01-01&ate=2099-12-31")) as { items: { id: string }[] };
    expect(recebimentos.items).toHaveLength(1);
    const lanc = await api.get(`/financeiro/contas-a-receber/${recebimentos.items[0].id}`);
    expect(lanc.baixas).toHaveLength(1);
    expect(lanc.baixas[0]).toMatchObject({ valor: "500.00", tarifa: "2.10", juros: "1.50", desconto: "1.50", data: "2026-12-11" });
    await page.goto("/financeiro/boletos");
    await page.getByTestId("periodo").click();
    await page.getByRole("button", { name: "Todo o período" }).click();
    await expect(page.getByTestId("resumo-pago").locator("small")).toHaveText("1 boleto"); // a contagem fica no «small», separada do valor em R$
    await expect(page.getByTestId("resumo-enviado").locator("small")).toHaveText("1 boleto"); // a contagem fica no «small», separada do valor em R$

    // o mesmo arquivo de novo: recusado, e nenhuma baixa nova
    await page.goto("/financeiro/boletos/retorno");
    await page.getByTestId("retorno-forma").selectOption({ index: 1 });
    await page.getByTestId("retorno-arquivo").setInputFiles({ name: "CB121226.RET", mimeType: "text/plain", buffer: retorno });
    await page.getByTestId("retorno-carregar").click();
    await expect(page.getByTestId("retorno-erro")).toContainText("já foi importado");
    const depois = await api.get(`/financeiro/contas-a-receber/${recebimentos.items[0].id}`);
    expect(depois.baixas).toHaveLength(1);
    await expect(page.getByTestId("linha-retorno-importado")).toHaveCount(1);
    await expect(page.getByTestId("linha-retorno-importado")).toContainText("Processado");
  });

  test("retorno de outra conta é recusado e pagamento a menor vira baixa parcial", async () => {
    const [boleto] = (await api.get("/financeiro/boletos?situacao=enviado&sort=numero&per_page=50")).items as { id: string; nosso_numero: string; lancamento_id: string }[];
    await page.goto("/financeiro/boletos/retorno");
    await page.getByTestId("retorno-forma").selectOption({ index: 1 });
    // o mesmo arquivo, mas com o convênio de outra empresa no header
    const outraConta = retornoBB(8, [{ nosso: boleto.nosso_numero, codigo: "06", valor: "500.00", pago: "200.00", venc: "09012027" }]);
    outraConta.write("007654321", 32, "latin1");
    await page.getByTestId("retorno-arquivo").setInputFiles({ name: "OUTRA.RET", mimeType: "text/plain", buffer: outraConta });
    await page.getByTestId("retorno-carregar").click();
    await expect(page.getByTestId("retorno-erro")).toContainText("outra conta de cobrança");

    const parcial = retornoBB(9, [{ nosso: boleto.nosso_numero, codigo: "06", valor: "500.00", pago: "200.00", venc: "09012027" }]);
    await page.getByTestId("retorno-arquivo").setInputFiles({ name: "PARCIAL.RET", mimeType: "text/plain", buffer: parcial });
    await page.getByTestId("retorno-carregar").click();
    const linha = page.getByTestId("retorno-conferencia").getByTestId("linha-retorno").first();
    await expect(linha.getByRole("checkbox")).toBeChecked();
    await expect(linha.getByTestId("baixa-parcial")).toContainText("R$ 300,00");
    await page.getByTestId("retorno-baixar").click();
    await page.getByRole("button", { name: "Baixar", exact: true }).last().click();
    await expect(page.getByRole("heading", { name: "Retorno processado" })).toBeVisible();
    await expect(linha).toContainText("Baixa parcial");

    const lanc = await api.get(`/financeiro/contas-a-receber/${boleto.lancamento_id}`);
    expect(lanc.saldo).toBe("300.00");
    expect(lanc.baixas[0]).toMatchObject({ valor: "200.00" });
    expect((await api.get(`/financeiro/boletos/${boleto.id}`)).situacao).toBe("pago");
  });

  test("sem erros de script", async () => {
    expect(erros).toEqual([]);
  });
});
