import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { configFiscal, configNfse } from "./helpers/nfse";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { apiLogada, entrar, cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { destinatarioFiscal } from "./helpers/destinatario";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { ofx } from "./helpers/ofx";

// A11Y-03: linha de lista clicável (`linhaClicavel`) abre também pelo teclado: Tab até a linha, Enter ou Espaço abrem, e um
// controle dentro da linha (caixa de seleção, menu «Ações» em portal) não abre a linha. Vendas, NF-e, Lançamentos e Cadastros. Nos perfis de toque (isMobile) só confere que o toque abre.

test("linha de lista abre pelo teclado e o controle interno não abre a linha", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const email = emailUnico("teclado.linhas", info);
  await cadastrarEmpresa(page, "Teclado Linhas E2E", email, { nome: "Admin Teclado" });
  const api = await apiLogada(page.request, email, { senha: SENHA });
  const lojaId = (await api.get("/lojas"))[0].id as string;
  const tabela = ((await api.get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const unidade = ((await api.get("/unidades")) as { id: string; sigla: string }[]).find((u) => u.sigla === "UN")!.id;
  const item = (await api.post("/produtos", { nome: "Arroz Teclado", ncm: "10063021", origem: 0, unidade_id: unidade, custo: "3,00", precos: [{ tabela_id: tabela, valor: "10.00" }], lojas: [{ loja_id: lojaId, atual: "50" }] })).id as string;
  const cli = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente do Teclado" })).id as string;
  const venda = await api.post("/vendas", { cliente_id: cli, data: hoje(), itens: [{ item_id: item, quantidade: "1" }] });
  const natureza = ((await api.get("/fiscal/naturezas?per_page=100")).items as { id: string; nome: string }[]).find((n) => n.nome === "Venda de mercadoria")!.id;
  const nota = await api.post("/fiscal/nfe", {
    natureza_id: natureza,
    destinatario: destinatarioFiscal("Destino Teclado"),
    itens: [{ item_id: item, quantidade: "1", valor_unit: "20,00" }],
  });
  const conta = await api.post("/financeiro/contas-a-pagar", {
    descricao: "Fornecedor Teclado", competencia: hoje().slice(0, 8) + "01", vencimento: hoje(), valor: "100,00", // a lista abre no mês corrente (pelo vencimento)
    plano_conta_id: await planoDeContas(api, "despesa"), forma_pagamento_id: await formaDePagamento(api, "boleto"), conta_bancaria_id: await contaBancaria(api),
  });

  const mobile = perfil(info).toque; // toque (inclui o tablet de 1024 px, que não é isMobile): o menu «Ações» abre em folha, não em .pop
  const rolagem = () => page.evaluate(() => window.scrollY);
  // Cada lista: onde fica, a linha, onde abre. Cadastros abre o painel lateral (não muda a URL).
  const listas = [
    { nome: "Vendas", rota: "/vendas", linha: () => page.getByTestId("linha-venda").first(), abriu: () => expect(page).toHaveURL(new RegExp(`/vendas/${venda.id}$`)) },
    { nome: "NF-e", rota: "/fiscal/nfe", linha: () => page.getByTestId("linha-nota-55").first(), abriu: () => expect(page).toHaveURL(new RegExp(`/fiscal/nfe/${nota.id}$`)) },
    { nome: "Lançamentos", rota: "/financeiro/contas-a-pagar", linha: () => page.getByTestId("linha-lancamento").first(), abriu: () => expect(page).toHaveURL(new RegExp(`/financeiro/contas-a-pagar/${conta.id}$`)) },
    { nome: "Cadastros", rota: "/cadastros/clientes", linha: () => page.getByRole("row", { name: /Cliente do Teclado/ }).or(page.locator("article.lista-cartao").filter({ hasText: "Cliente do Teclado" })).or(page.getByTestId("lista-celular").getByRole("link", { name: /Cliente do Teclado/ })), abriu: () => expect(page.getByRole("complementary", { name: /Resumo d/ }).or(page.getByRole("dialog", { name: /Resumo d/ })).or(page.getByRole("heading", { name: "Cliente do Teclado", level: 1 }))).toBeVisible() }, // Drawer: <aside> no computador, folha (dialog) no tablet; no celular a linha abre a ficha (CEL-04)
  ];
  const ir = async (l: (typeof listas)[number]) => {
    await page.goto(l.rota);
    const linha = l.linha();
    await expect(linha).toBeVisible();
    return linha;
  };

  for (const l of listas) {
    // Mouse e toque: o clique continua abrindo.
    await (await ir(l)).click({ position: { x: 40, y: 8 } });
    await l.abriu();
    if (mobile) continue;

    // Teclado: a linha entra na ordem do Tab; Enter abre.
    let linha = await ir(l);
    await expect(linha).toHaveAttribute("tabindex", "0");
    await linha.focus();
    await expect(linha).toBeFocused();
    await page.keyboard.press("Enter");
    await l.abriu();

    // Espaço também abre, sem rolar a página.
    linha = await ir(l);
    await linha.focus();
    const antes = await rolagem();
    await page.keyboard.press("Space");
    await l.abriu();
    expect(await rolagem()).toBe(antes);
  }
  if (mobile) return;

  // A11Y-04: a célula principal é um link de verdade. Tab chega nele e Enter abre; Ctrl+clique abre em nova aba sem abrir a linha.
  for (const l of listas) {
    const linha = await ir(l);
    const link = linha.locator("a.lk-linha").first();
    await expect(link).toHaveAttribute("href", /\/[^/]+$/);
    await link.focus();
    await expect(link).toBeFocused();
    await page.keyboard.press("Enter");
    await l.abriu();

    const linha2 = await ir(l);
    const link2 = linha2.locator("a.lk-linha").first();
    const [nova] = await Promise.all([page.context().waitForEvent("page"), link2.click({ modifiers: ["ControlOrMeta"] })]);
    await nova.waitForLoadState("domcontentloaded");
    expect(new URL(nova.url()).pathname).toBe(new URL((await link2.getAttribute("href"))!, page.url()).pathname);
    await nova.close();
    // a aba atual segue na lista: o Ctrl+clique não disparou o aoAbrir da linha
    await expect(page).toHaveURL(new RegExp(`${l.rota}$`));
  }

  // Controle interno: Espaço na caixa de seleção marca a linha e não abre.
  const vendas = listas[0]!;
  const linha = await ir(vendas);
  const caixa = linha.getByRole("checkbox").first();
  await caixa.focus();
  await page.keyboard.press("Space");
  await expect(caixa).toBeChecked();
  await expect(page).toHaveURL(/\/vendas$/);

  // Regressão: o menu «Ações» é um portal; clique ou Enter num item que não navega não pode abrir a venda.
  await page.getByRole("button", { name: /^Ações do nº/ }).first().click();
  const itemMenu = page.locator(".pop").getByText("Alterar situação");
  await expect(itemMenu).toBeVisible();
  await itemMenu.click();
  await expect(page).toHaveURL(/\/vendas$/);
  await page.locator('.pop select[aria-label^="Situação do nº"]').click();
  await expect(page).toHaveURL(/\/vendas$/);
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/\/vendas$/);
});

// A11Y-06: as listas que abrem uma ROTA (não um painel) também levam link de verdade na célula principal. Toque e mouse: o link tem href e
// o clique abre a rota. Computador: Tab/foco chega no link, Enter abre e Ctrl+clique abre em nova aba sem abrir a linha. Não depende do nome do perfil.
test("A11Y-06: listas de rota têm link na célula principal (Enter e Ctrl+clique)", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const sufixo = `${Date.now().toString(36)}${info.project.name.replace(/\W/g, "")}`;
  const api = await empresaPorApi(request, { prefixo: "link.rota", empresa: "Link Rota E2E", nome: "Dona Link" }, info);
  const { email } = api;

  const lojas = await api.get("/lojas");
  await api.post("/funcionarios", {
    nome: "Funcionária Link Rota", email: `func.${sufixo}@nitrous.test`, lojas: [lojas[0].id],
    horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] },
    acesso: { permitir: false },
  });
  await api.post("/webhooks", { nome: "Webhook Link Rota", url: "http://127.0.0.1:9/hook", eventos: ["cliente.criado"] });
  await api.post("/contagens", { nome: "Contagem Link Rota" });
  const fornecedor = await api.post("/fornecedores", { tipo_pessoa: "PJ", nome: "Fornecedor Link Rota" });
  const produto = await api.post("/produtos", { nome: "Produto Link Rota", custo: "10,00", lojas: [{ loja_id: lojas[0].id, atual: "20" }] });
  await api.post("/cotacoes", { data: hoje(), fornecedores: [{ fornecedor_id: fornecedor.id, email: "fornecedor@nitrous.test" }], itens: [{ item_id: produto.id, quantidade: "2" }] });
  const conta = await contaBancaria(api);
  const dia = hoje().replaceAll("-", "");
  const extratoOfx = ofx([{ data: dia, valor: "10.00", fitid: "LR01", memo: "PIX RECEBIDO" }], { inicio: dia, fim: dia, saldo: "10.00" });
  const extrato = await request.post("/v1/financeiro/extratos", { headers: api.cabecalho, multipart: { conta_id: conta, arquivo: { name: "link-rota.ofx", mimeType: "application/x-ofx", buffer: Buffer.from(extratoOfx) } } });
  expect(extrato.ok(), await extrato.text()).toBeTruthy();
  await api.put("/fiscal/config", configFiscal("Serviços Link Rota Ltda", "Serviços Link Rota"));
  await api.put("/fiscal/nfse/config", configNfse());
  const cli = await api.post("/clientes", { tipo_pessoa: "PF", nome: "Tomador Link Rota" });
  await api.post("/fiscal/nfse", { descricao: "Serviço de teste", codigo_tributacao: "010101", valor_servicos: "100.00", aliquota_iss: "2.00", tomador: { pessoa_id: cli.id } });
  const chave = (await api.post("/chaves-api", { nome: "Agente Link Rota", escopos: ["mcp:read", "mcp:write"] })).chave as string;
  await api.put("/config/mcp", { expira_horas: 24, dono_aprova: true, regras: [{ classe: "cadastros", modo: "pedir" }] });
  const pedido = await request.post("/mcp", {
    headers: { Authorization: `Bearer ${chave}`, "Content-Type": "application/json", Accept: "application/json, text/event-stream" },
    data: { jsonrpc: "2.0", id: 1, method: "tools/call", params: { name: "criar_cliente", arguments: { tipo_pessoa: "PF", nome: "Cliente Link Rota", justificativa_pedido: "Teste de link na linha" } } },
  });
  expect(await pedido.text()).toContain("aguardando_aprovacao");

  await entrar(page, email, { exato: true, aguardarSaida: true });

  const mobile = !!info.project.use.isMobile;
  const { celular } = perfil(info);
  const uuid = "[0-9a-f-]{36}";
  const telas = [
    { nome: "Aprovações do MCP (fila)", rota: "/configuracoes/aprovacoes-mcp", prefixo: "/configuracoes/aprovacoes-mcp/" },
    { nome: "Webhooks", rota: "/configuracoes/webhooks", prefixo: "/configuracoes/webhooks/" },
    { nome: "Contagens", rota: "/estoque/contagens", prefixo: "/estoque/contagens/" },
    { nome: "Cotações", rota: "/estoque/cotacoes", prefixo: "/estoque/cotacoes/" },
    { nome: "Conciliação", rota: "/financeiro/conciliacao", prefixo: "/financeiro/conciliacao/" },
    { nome: "NFS-e", rota: "/fiscal/nfse", prefixo: "/fiscal/nfse/" },
    { nome: "Funcionários", rota: "/cadastros/funcionarios", prefixo: "/cadastros/funcionarios/" },
  ];
  for (const t of telas) {
    const abriu = () => expect(page, t.nome).toHaveURL(new RegExp(`${t.prefixo}${uuid}$`));
    const ir = async () => {
      await page.goto(t.rota);
      const link = celular
        ? page.locator(`a.cel-linha-alvo[href^="${t.prefixo}"], a.lk-linha[href^="${t.prefixo}"]`).first()
        : page.locator(`a.lk-linha[href^="${t.prefixo}"]`).first();
      await expect(link, t.nome).toBeVisible();
      await expect(link).toHaveAttribute("href", new RegExp(`^${t.prefixo}${uuid}$`));
      return link;
    };

    // Mouse e toque: o clique no link abre a rota.
    await (await ir()).click();
    await abriu();
    if (mobile) continue;

    // Teclado: o link recebe foco, Enter abre; a linha (tabindex 0) também segue abrindo por Enter.
    const link = await ir();
    await link.focus();
    await expect(link).toBeFocused();
    await page.keyboard.press("Enter");
    await abriu();
    const linha = (await ir()).locator("xpath=ancestor::*[@tabindex='0'][1]");
    await linha.focus();
    await expect(linha).toBeFocused();
    await page.keyboard.press("Enter");
    await abriu();

    // Ctrl+clique abre em nova aba e a aba atual segue na lista.
    const link2 = await ir();
    const [nova] = await Promise.all([page.context().waitForEvent("page"), link2.click({ modifiers: ["ControlOrMeta"] })]);
    await nova.waitForLoadState("domcontentloaded");
    expect(new URL(nova.url()).pathname).toBe((await link2.getAttribute("href"))!);
    await nova.close();
    await expect(page, t.nome).toHaveURL(new RegExp(`${t.rota}$`));
  }
});

// A11Y-07: as listas do estoque cuja linha abre uma GAVETA (sem rota) levam um botão na célula principal (`CelulaAbrir`, `.linha-abrir`).
// Em todos os perfis: o botão abre a gaveta e o foco volta a ele quando fecha. No computador: Tab chega ao botão a partir da linha e Enter abre.
// Nos cartões do celular o mesmo botão aparece no cartão. Não depende do nome do perfil.
test("A11Y-07: linhas do estoque que abrem gaveta têm botão (Tab, Enter e foco de volta)", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const api = await empresaPorApi(request, { prefixo: "gaveta.estoque", empresa: "Gaveta Estoque E2E", nome: "Dona Gaveta" }, info);
  const { email } = api;
  const lojas = await api.get("/lojas");
  const fornecedor = await api.post("/fornecedores", { tipo_pessoa: "PJ", nome: "Fornecedor Gaveta" });
  const produto = await api.post("/produtos", { nome: "Produto Gaveta", custo: "10,00", lojas: [{ loja_id: lojas[0].id, atual: "20" }] });
  const destino = await api.post("/lojas", { nome: "Zona Destino Gaveta" }); // depois de «Gaveta Estoque E2E» na ordem do nome: o login entra na primeira loja, a dos ajustes
  const itens = [{ item_id: produto.id, quantidade: "2" }];
  await api.post("/ajustes-estoque", { tipo: "entrada", itens });
  await api.post("/transferencias", { loja_origem_id: lojas[0].id, loja_destino_id: destino.id, itens });
  await api.post("/compras-produtos", { fornecedor_id: fornecedor.id, data_emissao: hoje(), itens: [{ item_id: produto.id, quantidade: "1", custo_unit: "10" }] });

  await entrar(page, email, { exato: true, aguardarSaida: true });

  const mobile = !!info.project.use.isMobile;
  const { celular } = perfil(info);
  const telas = [
    { nome: "Movimentações", rota: "/estoque/movimentacoes", celNova: true },
    { nome: "Ajustes", rota: "/estoque/ajustes", celNova: true },
    { nome: "Compras", rota: "/estoque/compras-produtos", celNova: false },
    { nome: "Transferências", rota: "/estoque/transferencias", celNova: true },
  ];
  const gaveta = () => page.locator(".drawer.open, .sheet").first();
  for (const t of telas) {
    await page.goto(t.rota);
    if (celular && t.rota === "/estoque/compras-produtos") {
      // CEL-10: no celular a compra abre em tela própria e Esc fecha de volta à lista
      const linhaCompra = page.getByTestId("linha-compra").first();
      await expect(linhaCompra, t.nome).toBeVisible();
      await linhaCompra.click();
      await expect(page.getByTestId("compra-pagina-celular"), t.nome).toBeVisible();
      await page.keyboard.press("Escape");
      await expect(page.getByTestId("compra-pagina-celular"), t.nome).toBeHidden();
      await expect(linhaCompra, t.nome).toBeVisible();
      continue;
    }
    const botao = celular && t.celNova ? page.locator(".cel-lista button").first() : page.locator("button.linha-abrir").first();
    await expect(botao, t.nome).toBeVisible();
    await expect(botao).toHaveAttribute("aria-haspopup", "dialog");

    // Mouse e toque: o clique no botão abre uma vez; Esc fecha e o foco volta ao botão.
    await botao.click();
    await expect(gaveta(), t.nome).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(gaveta(), t.nome).toBeHidden();
    await expect(botao, t.nome).toBeFocused();
    if (mobile) continue;

    // Teclado: da linha (tabindex 0) o Tab chega ao botão (no máximo 2 passos: Compras tem a caixa de seleção antes); Enter abre.
    await page.locator("tbody tr[tabindex='0']").first().focus();
    for (let i = 0; i < 3 && !(await botao.evaluate((el) => el === document.activeElement)); i++) await page.keyboard.press("Tab");
    await expect(botao, t.nome).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(gaveta(), t.nome).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(gaveta(), t.nome).toBeHidden();
    await expect(botao, t.nome).toBeFocused();
  }
});

// A11Y-08: o mesmo botão (`CelulaAbrir`) nas outras telas cuja linha abre gaveta ou modal por estado local: aqui Vales, Entregas e Grupos de
// permissão (os dados saem da API). Boletos, Pedidos dos canais, Preços dos concorrentes e Entregas do webhook usam o mesmo componente e já têm
// os dados nos specs próprios. O grupo do sistema não tem botão, ação nem tabindex. Em todos os perfis: o clique abre uma vez, Esc fecha e o
// foco volta ao botão. No computador: Tab da linha chega ao botão e Enter abre. Não depende do nome do perfil.
test("A11Y-08: Vales, Entregas e Grupos têm botão na linha (Tab, Enter e foco de volta)", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const api = await empresaPorApi(request, { prefixo: "gaveta.telas", empresa: "Gaveta Telas E2E", nome: "Dona Gaveta" }, info);
  const { email } = api;
  const lojaId = (await api.get("/lojas"))[0].id as string;
  const tabela = ((await api.get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const item = (await api.post("/produtos", { nome: "Arroz Gaveta Telas", custo: "3,00", precos: [{ tabela_id: tabela, valor: "10.00" }], lojas: [{ loja_id: lojaId, atual: "50" }] })).id as string;
  const cli = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Gaveta Telas" })).id as string;
  const venda = await api.post("/vendas", { cliente_id: cli, data: hoje(), itens: [{ item_id: item, quantidade: "1" }] });
  const func = (await api.post("/funcionarios", { nome: "Entregador Gaveta", lojas: [lojaId], acesso: { permitir: false } })).id as string;
  const conta = (await api.post("/financeiro/contas-bancarias", { nome: "Caixa Gaveta", saldo_inicial: "0" })).id as string;
  const entregue = (await api.post("/situacoes-pedido/venda", { nome: "Entregue", cor: "azul", lanca_estoque: true, lanca_financeiro: true })).id as string;
  await api.put("/entregas/config", { situacao_entregue_id: entregue, entregadores: [{ funcionario_id: func, conta_id: conta }] });
  await api.post("/entregas", { entregador_id: func, paradas: [{ pedido_id: venda.id, receber: false }] });
  await api.post("/vales-compra", { valor: "10,00" });
  await api.post("/grupos-acesso", { nome: "Grupo Gaveta Telas", permissoes: ["vendas.entregas.ver"] });

  await entrar(page, email, { exato: true, aguardarSaida: true });

  const mobile = !!info.project.use.isMobile;
  const celular = perfil(info).celular;
  const telas = [
    { nome: "Vales", rota: "/vendas/vale-compras" },
    { nome: "Entregas", rota: "/vendas/entregas" },
    { nome: "Grupos", rota: "/configuracoes/grupos" },
  ];
  // só o diálogo visível: a paleta de comandos (computador) e a gaveta do menu (toque) ficam montadas e ocultas com role=dialog
  const gaveta = () => page.locator(".drawer.open, .sheet, [role='dialog']").filter({ visible: true }).first();
  for (const t of telas) {
    await page.goto(t.rota);
    const botao = celular
      ? page.locator("button.linha-abrir, button.c8-lp-btn, button.cel-linha-alvo[aria-haspopup='dialog']").first()
      : page.locator("button.linha-abrir").first();
    await expect(botao, t.nome).toBeVisible();
    await expect(botao).toHaveAttribute("aria-haspopup", "dialog");

    await botao.click();
    await expect(gaveta(), t.nome).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(gaveta(), t.nome).toBeHidden();
    await expect(botao, t.nome).toBeFocused();
    if (mobile) {
      if (celular) {
        // No celular o botão da linha continua na ordem do Tab e abre por Enter com foco de volta.
        await expect(botao, t.nome).toHaveJSProperty("tabIndex", 0);
        await page.keyboard.press("Enter");
        await expect(gaveta(), t.nome).toBeVisible();
        await page.keyboard.press("Escape");
        await expect(gaveta(), t.nome).toBeHidden();
        await expect(botao, t.nome).toBeFocused();
      }
      continue;
    }

    await page.locator("tbody tr[tabindex='0']").first().focus();
    for (let i = 0; i < 3 && !(await botao.evaluate((el) => el === document.activeElement)); i++) await page.keyboard.press("Tab");
    await expect(botao, t.nome).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(gaveta(), t.nome).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(gaveta(), t.nome).toBeHidden();
    await expect(botao, t.nome).toBeFocused();
  }

  // O grupo do sistema (Administrador) fica sem botão, sem ação e sem tabindex.
  await page.goto("/configuracoes/grupos");
  const sistema = page.locator("tbody tr, article.lista-cartao", { hasText: "Acesso total" }).first(); // linha no computador, cartão no celular
  await expect(sistema).toBeVisible();
  await expect(sistema.locator("button.linha-abrir")).toHaveCount(0);
  await expect(sistema).not.toHaveAttribute("tabindex", /.*/);
});
