import { expect, test, type BrowserContext, type Locator, type Page, type TestInfo } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { confirmarPagamento, escolherClienteCelular, esperarPedidoGuardado, folhaCliente, folhaPag, irAoPasso, adicionarAoPedido, botaoEnviar, cartaoRascunho, ctaDoPasso, montarPedido, noCelular, pagarAVistaCelular, revisarCelular, rodapeDoPedido } from "./helpers/pedido-passos";
import { entrar, emailsUnicos, cadastrarEmpresa, apiLogada, SENHA } from "./helpers/empresa";
import { hoje, somarDias } from "./datas";
import { abrirPedidoDoCampo } from "./helpers/navegacao";

// VC-04: pedido por passos do Modo vendedor (/campo/pedido e /campo/revisar): trilha e botão único que trava no passo que
// falta, linhas com desconto limitado ao teto do perfil, pagamento «como» + «quando» numa folha, «Mais opções», revisão com
// pontos para conferir (do campo e do servidor), margem só com permissão de custo e «Ver formulário completo» preenchido.
// No celular (CEL-05) o mesmo pedido anda pelas etapas «Cliente» e «Condições de pagamento», com os itens no carrinho do topo.

const run = Date.now().toString(36);
/** O carrinho do topo das telas do pedido no celular: abre «Itens do pedido» e devolve a folha. */
async function abrirCarrinho(p: Page) {
  await p.getByRole("button", { name: /^Itens do pedido/ }).first().click();
  const folha = p.getByRole("dialog", { name: "Itens do pedido" });
  await expect(folha).toBeVisible();
  return folha;
}
async function fecharFolha(folha: Locator) {
  await folha.getByRole("button", { name: "Fechar", exact: true }).click();
  await expect(folha).toHaveCount(0);
}

const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cel-barra, .cs-pedido, .cp-st, .cp-cta-pedido, .cp-ib-rm, .cp-stp button, .cp-pct input, .cp-cd, .cp-mais-op, .cp-link, .cp-acoes2 .btn, .cp-fav, .cp-qd, .cp-chip, .cp-cta-sheet" };

test.describe.serial("Modo vendedor: pedido por passos (VC-04)", () => {
  let ctx: BrowserContext;
  let page: Page;
  let toque = false;
  let sufixo = "";
  let emails: ReturnType<typeof emailsUnicos>; // criado no beforeAll: o describe roda uma vez por arquivo e os perfis o compartilham
  const admin = () => emails("admin");
  const vendedor = () => emails("vend");
  const arroz = `Arroz VC04 ${run}`;
  const feijao = `Feijão VC04 ${run}`;
  const cliente = `Cliente VC04 ${run}`;
  const cliente2 = `Cliente Sem Limite ${run}`;

  test.beforeAll(async ({ browser }, testInfo) => {
    toque = perfil(testInfo).toque;
    sufixo = testInfo.project.name;
    emails = emailsUnicos("pedido", testInfo);
    ctx = await contextoDoPerfil(browser, testInfo);
    page = await ctx.newPage();
    await cadastrarEmpresa(page, `Pedido ${run} ${sufixo}`, admin(), { nome: "Admin Pedido" });

    const { cabecalho: h, post } = await apiLogada(page.request, admin());
    const lojaId = (await (await page.request.get("/v1/lojas", { headers: h })).json())[0].id;
    const tabelas = (await (await page.request.get("/v1/tabelas-preco", { headers: h })).json()) as { id: string; padrao: boolean }[];
    const tabela = tabelas.find((t) => t.padrao)!.id;
    await post("/produtos", { nome: arroz, custo: "6,00", precos: [{ tabela_id: tabela, valor: "10.00" }], lojas: [{ loja_id: lojaId, atual: "50" }] });
    await post("/produtos", { nome: feijao, custo: "4,00", precos: [{ tabela_id: tabela, valor: "20.00" }], lojas: [{ loja_id: lojaId, atual: "0" }] });
    // limite baixo: o aviso de crédito aparece na revisão
    await post("/clientes", { tipo_pessoa: "PF", nome: cliente, documento: "52998224725", limite_credito: "25.00" });
    await post("/clientes", { tipo_pessoa: "PF", nome: cliente2, documento: "12345678909" });
    // vendedor com teto de 10% e um gerente com código (o código de outra pessoa autoriza o desconto)
    const grupos = (await (await page.request.get("/v1/grupos-acesso", { headers: h })).json()) as { id: string; nome: string }[];
    const grupoVend = grupos.find((g) => g.nome === "Vendedor")!.id;
    await post("/funcionarios", { nome: "Paulo Pedido", email: vendedor(), lojas: [lojaId], desconto_max_pct: "10", acesso: { permitir: true, grupo_id: grupoVend, senha: SENHA } });
    await post("/funcionarios", { nome: "Marta Gerente", email: emails("ger"), lojas: [lojaId], codigo_gerente: "7070", acesso: { permitir: false } });
  });

  test.afterAll(async () => {
    await ctx?.close();
  });

  test("o botão único trava no passo que falta; a trilha só deixa voltar a passo concluído", async () => {
    if (noCelular(page)) {
      await page.goto("/campo/pedido");
      await expect(page.getByRole("heading", { name: "Cliente do pedido", level: 1 })).toBeVisible();
      await expect(rodapeDoPedido(page).getByRole("button", { name: "Selecione o cliente" })).toBeVisible();
      const vazio = await abrirCarrinho(page);
      await expect(vazio.getByText("Nenhum item no pedido")).toBeVisible();
      await fecharFolha(vazio);
      await verificaLayout(page, LAYOUT);

      // sem produtos, a etapa do pagamento pede os produtos e leva ao catálogo
      await escolherClienteCelular(page, cliente);
      await expect(page.locator(".cc-pagamento [data-testid=campo-cliente-ficha]")).toContainText(cliente);
      await rodapeDoPedido(page).getByRole("button", { name: "Adicione produtos" }).click();
      await expect(page).toHaveURL(/\/campo$/);
      await adicionarAoPedido(page, arroz);
      await adicionarAoPedido(page, feijao);
      await abrirPedidoDoCampo(page);
      const itens = page.getByRole("dialog", { name: "Itens do pedido" });
      await expect(itens.getByTestId("campo-linha")).toHaveCount(2);
      await expect(itens.getByTestId("campo-passo-cta")).toHaveText("Selecionar pagamento");
      // aviso de estoque na linha: nunca bloqueia
      await expect(itens.getByTestId("campo-linha").filter({ hasText: feijao }).getByTestId("campo-linha-estoque")).toContainText("Quantidade solicitada: 1; em estoque: 0");
      await expect(itens.getByTestId("campo-linha").filter({ hasText: arroz }).getByTestId("campo-linha-estoque")).toHaveCount(0);
      // sem pagamento escolhido a revisão não abre
      await page.goto("/campo/revisar");
      await expect(page.getByText("O pedido ainda não está pronto")).toBeVisible();
      await expect(page.getByText("Selecione o pagamento.")).toBeVisible();
      return;
    }
    await page.goto("/campo/pedido");
    await expect(page.getByText("Nenhum item no pedido")).toBeVisible();
    await expect(ctaDoPasso(page)).toHaveText("Etapa 1 de 4: selecionar o cliente");
    const trilha = page.getByTestId("campo-trilha");
    await expect(trilha.getByTestId("campo-passo-cliente")).toBeEnabled();
    for (const p of ["produtos", "pagamento", "revisar"]) await expect(trilha.getByTestId(`campo-passo-${p}`)).toBeDisabled();
    if (toque) await verificaLayout(page, LAYOUT);

    // passo 1: o botão abre a escolha do cliente; só vale ao «Usar este cliente»
    await ctaDoPasso(page).click();
    await expect(folhaCliente(page)).toBeVisible();
    await folhaCliente(page).getByRole("option", { name: new RegExp(cliente) }).click();
    await page.getByTestId("campo-cliente-usar").click();
    await expect(folhaCliente(page)).toHaveCount(0);
    await expect(page.getByTestId("campo-cliente-card")).toContainText(cliente);
    await expect(ctaDoPasso(page)).toHaveText("Etapa 2 de 4: selecionar os produtos");

    // passo 2: o botão leva ao catálogo; dois produtos (o feijão não tem estoque)
    await ctaDoPasso(page).click();
    await expect(page).toHaveURL(/\/campo$/);
    await adicionarAoPedido(page, arroz);
    await adicionarAoPedido(page, feijao);
    await abrirPedidoDoCampo(page);
    await expect(page.getByTestId("campo-linha")).toHaveCount(2);
    await expect(ctaDoPasso(page)).toHaveText("Etapa 3 de 4: selecionar o pagamento");
    await expect(trilha.getByTestId("campo-passo-revisar")).toBeDisabled();
    // aviso de estoque na linha: nunca bloqueia
    await expect(page.getByTestId("campo-linha").filter({ hasText: feijao }).getByTestId("campo-linha-estoque")).toContainText("Quantidade solicitada: 1; em estoque: 0");
    await expect(page.getByTestId("campo-linha").filter({ hasText: arroz }).getByTestId("campo-linha-estoque")).toHaveCount(0);

    // tocar num passo concluído volta a ele
    await trilha.getByTestId("campo-passo-cliente").click();
    await expect(folhaCliente(page)).toBeVisible();
    await page.keyboard.press("Escape");
    if (await folhaCliente(page).isVisible()) await folhaCliente(page).getByRole("button", { name: "Fechar", exact: true }).click();
    await expect(folhaCliente(page)).toHaveCount(0);
    // sem pagamento confirmado a revisão não abre
    await page.goto("/campo/revisar");
    await expect(page.getByText("O pedido ainda não está pronto")).toBeVisible();
    await expect(page.getByText(/Pendente: selecionar o pagamento/)).toBeVisible();
  });

  test("quantidade, remover e total: o rodapé acompanha", async () => {
    if (noCelular(page)) {
      await page.goto("/campo/pedido");
      let folha = await abrirCarrinho(page);
      await expect(folha.locator(".cp-descartar")).toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
      const l = folha.getByTestId("campo-linha").filter({ hasText: arroz });
      const total = folha.getByTestId("campo-total");
      await expect(total).toHaveText(/R\$\s*30,00/);
      await l.getByRole("button", { name: `Mais ${arroz}` }).click();
      await expect(total).toHaveText(/R\$\s*40,00/);
      await l.getByRole("button", { name: `Menos ${arroz}` }).click();
      await expect(total).toHaveText(/R\$\s*30,00/);
      await l.getByRole("button", { name: `Remover ${arroz}` }).click();
      await expect(folha.getByTestId("campo-linha")).toHaveCount(1);
      await esperarPedidoGuardado(page, 1);
      await adicionarAoPedido(page, arroz);
      await abrirPedidoDoCampo(page);
      folha = page.getByRole("dialog", { name: "Itens do pedido" });
      await expect(folha.getByTestId("campo-linha")).toHaveCount(2);
      return;
    }
    await page.goto("/campo/pedido");
    await expect(page.locator(".cp-descartar")).toHaveCSS("background-color", "rgba(0, 0, 0, 0)"); // `ghost danger`: texto vermelho, sem preenchimento
    const l = page.getByTestId("campo-linha").filter({ hasText: arroz });
    const total = page.getByTestId("campo-total");
    await expect(total).toHaveText(/R\$\s*30,00/); // arroz 10 + feijão 20
    await l.getByRole("button", { name: `Mais ${arroz}` }).click();
    await expect(total).toHaveText(/R\$\s*40,00/);
    await l.getByRole("button", { name: `Menos ${arroz}` }).click();
    await expect(total).toHaveText(/R\$\s*30,00/);
    // remover e voltar a adicionar
    await l.getByRole("button", { name: `Remover ${arroz}` }).click();
    await expect(page.getByTestId("campo-linha")).toHaveCount(1);
    await esperarPedidoGuardado(page, 1); // o goto de adicionarAoPedido recarrega a página: a remoção já tem de estar gravada no aparelho
    await adicionarAoPedido(page, arroz);
    await abrirPedidoDoCampo(page);
    await expect(page.getByTestId("campo-linha")).toHaveCount(2);
  });

  test("pagamento: como + quando numa folha; fechar sem confirmar não muda nada; parcelado e outra data", async () => {
    if (noCelular(page)) {
      await page.goto("/campo/pedido");
      const falta = rodapeDoPedido(page).getByRole("button", { name: "Selecione o pagamento" });
      await expect(falta).toBeVisible();
      for (const t of ["pix", "boleto", "dinheiro"]) await expect(page.getByTestId(`campo-pag-forma-${t}`)).toBeVisible();
      await verificaLayout(page, LAYOUT);

      // outra forma: lista com busca; débito só recebe à vista
      await page.getByTestId("campo-pag-outra-forma").click();
      const outras = page.getByRole("dialog", { name: "Forma de pagamento do cliente" });
      await expect(outras.getByRole("option", { name: /débito/i })).toContainText("à vista");
      await outras.getByRole("textbox", { name: "Procurar forma de pagamento" }).fill("crédito");
      await expect(outras.getByRole("option")).toHaveCount(1);
      await outras.getByRole("option").click();
      await expect(page.getByTestId("campo-pag-parcelas-3")).toBeVisible();
      await page.getByTestId("campo-pag-outra-forma").click();
      await outras.getByRole("option", { name: /débito/i }).click();
      await expect(page.getByTestId("campo-pag-avista")).toContainText("À vista");
      await expect(page.getByTestId("campo-pag-alterar")).toHaveCount(0);
      // CEL-05: prazo e parcelamento só no boleto e no cartão de crédito; no Pix, só «À vista»
      await page.getByTestId("campo-pag-forma-pix").click();
      await expect(page.getByTestId("campo-pag-avista")).toContainText("À vista");
      await expect(page.getByTestId("campo-pag-prazo")).toHaveCount(0);

      // boleto parcelado: fechar sem confirmar não muda nada; 3x de 30 em 30 com a soma igual ao total
      await page.getByTestId("campo-pag-forma-boleto").click();
      const resumo = page.getByTestId("campo-pag-resumo").getByRole("listitem");
      await expect(resumo).toHaveCount(1);
      await page.getByTestId("campo-pag-alterar").click();
      const parc = page.getByRole("dialog", { name: "Parcelas do boleto" });
      await parc.getByTestId("campo-parcelas-qtd").fill("2");
      await expect(parc.getByTestId("campo-parcela-valor")).toHaveCount(2);
      await fecharFolha(parc);
      await expect(resumo).toHaveCount(1);
      await page.getByTestId("campo-pag-alterar").click();
      await parc.getByTestId("campo-parcelas-qtd").fill("3");
      await parc.getByTestId("campo-parcelas-intervalo").fill("30");
      await expect(parc.getByTestId("campo-parcela-valor")).toHaveCount(3);
      await expect(parc.getByTestId("campo-parcela-valor").first()).toHaveValue("10,00");
      await expect(parc.getByTestId("campo-parcelas-soma")).toHaveText(/R\$\s*30,00/);
      await verificaLayout(page, LAYOUT);
      await parc.getByTestId("campo-parcelas-confirmar").click();
      await expect(parc).toHaveCount(0);
      await expect(resumo).toHaveCount(3);
      await expect(rodapeDoPedido(page)).toContainText("Boleto bancário");
      await expect(rodapeDoPedido(page).getByRole("button", { name: "Revisar pedido" })).toBeVisible();
      return;
    }
    await page.goto("/campo/pedido");
    await expect(page.getByTestId("campo-pagamento-card")).toContainText("Toque para selecionar");
    await page.getByTestId("campo-pagamento-card").click();
    const f = page.getByRole("dialog"); // o título da folha muda com a vista (como/quando, outra forma, parcelado)
    await expect(folhaPag(page)).toBeVisible();
    // as favoritas e a primeira já marcada (ainda sem confirmar)
    await expect(f.getByTestId("campo-pag-forma-pix")).toHaveAttribute("aria-checked", "true");
    await expect(f.getByTestId("campo-pag-forma-boleto")).toBeVisible();
    await expect(f.getByTestId("campo-pag-forma-dinheiro")).toBeVisible();
    // presets com a data pronta
    await expect(f.getByTestId("campo-pag-quando-avista")).toContainText("hoje,");
    await expect(f.getByTestId("campo-pag-quando-dias15")).toContainText("vence em");
    await expect(f.getByTestId("campo-pag-quando-dias30")).toContainText("vence em");
    await expect(f.getByTestId("campo-pag-confirmar")).toHaveText("Confirmar · Pix · à vista (hoje)");
    if (toque) await verificaLayout(page, LAYOUT);
    // escolhe outra coisa e fecha sem confirmar: nada muda
    await f.getByTestId("campo-pag-forma-boleto").click();
    await f.getByTestId("campo-pag-quando-dias15").click();
    await expect(f.getByTestId("campo-pag-confirmar")).toHaveText("Confirmar · Boleto bancário · em 15 dias");
    await f.getByRole("button", { name: "Fechar", exact: true }).click();
    await expect(folhaPag(page)).toHaveCount(0);
    await expect(page.getByTestId("campo-pagamento-card")).toContainText("Toque para selecionar");
    await expect(ctaDoPasso(page)).toHaveText("Etapa 3 de 4: selecionar o pagamento");

    // outra forma: lista com busca e o limite de parcelas (débito = 1x)
    await ctaDoPasso(page).click();
    await expect(folhaPag(page)).toBeVisible();
    await f.getByTestId("campo-pag-outra-forma").click();
    await expect(f.getByRole("option", { name: /débito/i })).toContainText("1x");
    await f.getByRole("textbox", { name: "Procurar forma de pagamento" }).fill("crédito");
    await expect(f.getByRole("option")).toHaveCount(1);
    await f.getByRole("option").click();
    await expect(f.getByTestId("campo-pag-confirmar")).toContainText("Confirmar · Cartão de crédito");
    // débito só aceita 1x: o parcelado fica indisponível
    await f.getByTestId("campo-pag-outra-forma").click();
    await f.getByRole("option", { name: /débito/i }).click();
    await expect(f.getByTestId("campo-pag-quando-parcelado")).toBeDisabled();
    // CEL-05: prazo e parcelamento só no boleto e no cartão de crédito; no Pix, só «À vista»
    await f.getByTestId("campo-pag-forma-pix").click();
    for (const q of ["dias15", "dias30", "parcelado", "outra"]) await expect(f.getByTestId(`campo-pag-quando-${q}`)).toBeDisabled();
    await expect(f).toContainText("Prazo e parcelamento somente no boleto e no cartão de crédito.");
    // volta ao boleto e vai ao parcelado: 3x de 30 em 30 com o cronograma do mesmo gerador do formulário
    await f.getByTestId("campo-pag-forma-boleto").click();
    await f.getByTestId("campo-pag-quando-parcelado").click();
    const parc = page.getByRole("dialog", { name: "Parcelado" });
    await expect(parc).toBeVisible();
    await parc.getByTestId("campo-pag-parcelas-3").click();
    const cron = parc.getByTestId("campo-pag-cronograma").getByRole("listitem");
    await expect(cron).toHaveCount(3);
    await expect(cron.nth(0)).toContainText("1/3");
    await expect(cron.nth(2)).toContainText("3/3");
    // a soma das parcelas fecha com o total (R$ 30,00 → 10,00 + 10,00 + 10,00)
    await expect(cron.nth(0)).toContainText(/10,00/);
    if (toque) await verificaLayout(page, LAYOUT);
    await parc.getByRole("button", { name: "Voltar" }).click();
    // «Outra data»
    const quando = page.getByRole("dialog");
    await quando.getByTestId("campo-pag-quando-outra").click();
    const amanha = somarDias(hoje(), 5);
    await quando.getByTestId("campo-pag-data").fill(amanha);
    await expect(quando.getByTestId("campo-pag-confirmar")).toContainText("Confirmar · Boleto bancário · em ");
    // volta ao parcelado e confirma
    await quando.getByTestId("campo-pag-quando-parcelado").click();
    await page.getByRole("dialog", { name: "Parcelado" }).getByTestId("campo-pag-confirmar").click();
    await expect(page.getByTestId("campo-pagamento-card")).toContainText("Boleto bancário · 3x de 30 em 30 dias");
    await expect(ctaDoPasso(page)).toHaveText("Etapa 4 de 4: revisar o pedido");
    await expect(page.getByTestId("campo-passo-pagamento")).toHaveClass(/feito/);
  });

  test("revisar: frase-resumo, pontos para conferir (estoque e crédito) e margem para quem vê custo", async () => {
    await page.goto("/campo/pedido");
    if (noCelular(page)) await revisarCelular(page);
    else await ctaDoPasso(page).click();
    await expect(page).toHaveURL(/\/campo\/revisar$/);
    await expect(page.getByRole("heading", { level: 1 })).toHaveText(noCelular(page) ? "Revisão do pedido" : "Revisar pedido");
    await expect(page.getByTestId("campo-frase")).toContainText(`${cliente} vai pagar`);
    // no celular, 3 parcelas de 30 em 30 dias são a escolha «30, 60 e 90 dias»
    await expect(page.getByTestId("campo-frase")).toContainText(noCelular(page) ? "em 30, 60 e 90 dias" : "em 3x");
    await expect(page.getByTestId("campo-frase")).toContainText("no Boleto bancário");
    const pontos = page.getByTestId("campo-pontos");
    await expect(pontos).toContainText("pontos para conferir");
    await expect(pontos).toContainText(feijao);
    await expect(pontos).toContainText("1 un pedida, 0 em estoque");
    await expect(pontos).toContainText("Limite de crédito");
    await expect(page.getByTestId(noCelular(page) ? "campo-linha" : "campo-revisar-linha")).toHaveCount(2);
    // dono vê a margem (sobra líquida da Conta da venda, vinda do servidor)
    await expect(page.getByTestId("campo-margem")).toContainText(/Margem\s+R\$/);
    // VC-06 liga a costura: «Salvar rascunho» e «Enviar ao sistema» valem na revisão (cobertos em mobile-campo-rascunhos.spec.ts)
    if (noCelular(page)) {
      await page.getByTestId("campo-mais-acoes").click();
      const acoes = page.getByRole("dialog", { name: "Mais ações" });
      await expect(acoes.getByRole("button", { name: "Salvar rascunho" })).toBeEnabled();
      await fecharFolha(acoes);
    } else await expect(page.getByTestId("campo-salvar")).toBeEnabled();
    await expect(botaoEnviar(page)).toBeEnabled();
    if (toque) await verificaLayout(page, LAYOUT);
    if (noCelular(page)) await page.getByRole("link", { name: "Alterar o pagamento" }).click();
    else await page.getByTestId("campo-corrigir").click();
    await expect(page).toHaveURL(/\/campo\/pedido$/);
  });

  test("«Ver formulário completo» abre o formulário de orçamento já preenchido", async () => {
    await page.goto(noCelular(page) ? "/campo/revisar" : "/campo/pedido");
    await page.getByTestId("campo-mais-opcoes").click();
    await page.getByRole("textbox", { name: "Observações" }).fill("Entregar pela manhã");
    await page.getByTestId("campo-formulario-completo").click();
    await expect(page).toHaveURL(/\/orcamentos\/novo\?de=campo/);
    await expect(page.getByRole("heading", { level: 1, name: "Novo orçamento", exact: true })).toBeVisible(); // na troca de tela há dois títulos por um instante
    // pedido em passos: cliente e itens já vêm, então abre no passo 3 (pagamento), que falta confirmar
    await expect(page.getByTestId("passo-3")).toHaveAttribute("aria-current", "step");
    await expect(page.getByRole("radio", { name: /Parcelado/ })).toHaveAttribute("aria-checked", "true");
    await expect(page.getByLabel(/^Vencimento da parcela/)).toHaveCount(3);
    await confirmarPagamento(page);
    await irAoPasso(page, 1);
    await expect(page.getByTestId("cliente-escolhido")).toContainText(cliente);
    await irAoPasso(page, 2);
    for (const nome of [arroz, feijao]) await expect(page.getByRole("textbox", { name: `Quantidade de ${nome}` })).toHaveValue("1");
    await irAoPasso(page, 4);
    await expect(page.getByRole("textbox", { name: "Observação", exact: true })).toHaveValue("Entregar pela manhã");
  });

  test("vendedor: desconto limitado ao teto, código do gerente na revisão e nenhum custo no DOM", async ({ browser }, testInfo) => {
    const c2 = await contextoDoPerfil(browser, testInfo);
    const p2 = await c2.newPage();
    try {
      await entrar(p2, vendedor(), { aguardarSaida: true });
      await adicionarAoPedido(p2, arroz);
      await p2.goto("/campo/pedido");
      const celular = noCelular(p2);
      if (celular) await abrirCarrinho(p2);
      const linha = p2.getByTestId("campo-linha").filter({ hasText: arroz });
      await expect(p2.getByText("Teto de desconto do seu perfil: 10%")).toBeVisible();
      // acima do teto: o campo ajusta na hora
      const desc = linha.getByRole("textbox", { name: `Desconto % de ${arroz}` });
      await desc.fill("50");
      await expect(desc).toHaveValue("10");
      await desc.fill("4");
      await expect(desc).toHaveValue("4");
      await expect(linha).toContainText(/R\$\s*9,60/); // 10,00 − 4%
      // desconto geral também respeita o teto (no celular ele fica na revisão, depois do cliente e do pagamento)
      if (celular) {
        await fecharFolha(p2.getByRole("dialog", { name: "Itens do pedido" }));
        await escolherClienteCelular(p2, cliente2);
        await pagarAVistaCelular(p2);
        await revisarCelular(p2);
      }
      await p2.getByTestId("campo-mais-opcoes").click();
      const geral = p2.getByTestId("campo-desconto-geral");
      await geral.fill("99");
      await expect(geral).toHaveValue("10");
      if (celular) {
        await fecharFolha(p2.getByRole("dialog", { name: "Mais opções" }));
        await expect(rodapeDoPedido(p2).locator("strong")).toHaveText(/R\$\s*8,64/);
      } else await expect(p2.getByTestId("campo-total")).toHaveText(/R\$\s*8,64/); // 9,60 − 10%
      // sem custo: nem margem nem nada de custo no DOM
      await expect(p2.getByTestId("campo-margem")).toHaveCount(0);
      expect(await p2.locator("body").innerText()).not.toMatch(/Margem|custo/i);
      if (toque) await verificaLayout(p2, LAYOUT);

      // cliente e pagamento; o desconto somado (14% ≈ 4% + 10%) passa do teto: o servidor pede o código do gerente
      if (!celular) {
        await p2.getByTestId("campo-cliente-card").click();
        await folhaCliente(p2).getByRole("option", { name: new RegExp(cliente2) }).click();
        await p2.getByTestId("campo-cliente-usar").click();
        await p2.getByTestId("campo-pagamento-card").click();
        await expect(folhaPag(p2)).toBeVisible();
        await folhaPag(p2).getByTestId("campo-pag-confirmar").click();
        await expect(ctaDoPasso(p2)).toHaveText("Etapa 4 de 4: revisar o pedido");
        await ctaDoPasso(p2).click();
      }
      const pontos = p2.getByTestId("campo-pontos");
      await expect(pontos).toContainText("código de gerente");
      await expect(p2.getByTestId("campo-margem")).toHaveCount(0);
      // código errado continua pedindo; o do gerente libera
      await p2.getByTestId("campo-codigo-gerente").fill("0000");
      await p2.getByTestId("campo-codigo-aplicar").click();
      await expect(pontos).toContainText(/inválido|código de gerente/i);
      await p2.getByTestId("campo-codigo-gerente").fill("7070");
      await p2.getByTestId("campo-codigo-aplicar").click();
      await expect(p2.getByTestId("campo-sem-pontos")).toContainText("Nenhuma pendência");
      await expect(p2.getByTestId("campo-frase")).toContainText(`${cliente2} vai pagar`);
      expect(await p2.locator("body").innerText()).not.toMatch(/Margem|custo/i);
      if (toque) await verificaLayout(p2, LAYOUT);
    } finally {
      await c2.close();
    }
  });
});

// REGRAS-78: a loja com preço próprio recebe a promoção em percentual da tabela padrão sobre o preço dela, no catálogo e no pedido.
test("promoção da tabela padrão sobre o preço da loja: no catálogo, no pedido e na faixa de quantidade", async ({ browser }, testInfo) => {
  const ctx = await contextoDoPerfil(browser, testInfo);
  const page = await ctx.newPage();
  const mail = emailsUnicos("promoloja", testInfo)("admin");
  await cadastrarEmpresa(page, `Promo Loja ${run} ${testInfo.project.name}`, mail, { nome: "Admin Promo" });
  const { cabecalho: h, post } = await apiLogada(page.request, mail);
  const lojaId = (await (await page.request.get("/v1/lojas", { headers: h })).json())[0].id;
  const tabelas = (await (await page.request.get("/v1/tabelas-preco", { headers: h })).json()) as { id: string; padrao: boolean }[];
  const padrao = tabelas.find((t) => t.padrao)!.id;
  const propria: string = (await post("/tabelas-preco", { nome: "Preço da loja", forma_utilizacao: "regras", lojas: [lojaId] })).id;
  await post(`/tabelas-preco/${propria}/regras`, { escopo: "geral", tipo_ajuste: "percentual", valor: "0", prioridade: -1000 });
  const produto = `Café REGRAS78 ${run}`;
  const item: string = (await post("/produtos", { nome: produto, custo: "6,00", precos: [{ tabela_id: padrao, valor: "15.60" }, { tabela_id: propria, valor: "20.00" }], lojas: [{ loja_id: lojaId, atual: "50" }] })).id;
  await post(`/tabelas-preco/${padrao}/regras`, { escopo: "item", item_id: item, tipo_ajuste: "percentual", valor: "-10" });
  await post(`/tabelas-preco/${padrao}/regras`, { escopo: "item", item_id: item, qtd_minima: "2", tipo_ajuste: "percentual", valor: "-50" });

  await page.goto("/campo");
  await page.getByRole("searchbox", { name: "Buscar produto" }).fill(produto);
  await expect(page.getByText(/R\$\s18,00/).first()).toBeVisible();
  await adicionarAoPedido(page, produto);
  await abrirPedidoDoCampo(page);
  const linha = page.getByTestId("campo-linha").filter({ hasText: produto });
  await expect(linha).toContainText(/R\$\s18,00/);
  // 2 unidades: a faixa de quantidade é pedida ao sistema
  await linha.getByRole("button", { name: `Mais ${produto}` }).click();
  await expect(linha).toContainText(/R\$\s10,00/);
  await expect(page.getByTestId("campo-total").first()).toContainText(/R\$\s20,00/);
  await ctx.close();
});

/** REGRAS-78: empresa com um produto a R$ 20,00 e um cliente; devolve como criar e mudar regra de preço da tabela padrão. */
async function empresaComRegra(page: Page, chave: string, testInfo: TestInfo) {
  const mail = emailsUnicos(chave, testInfo)("admin");
  await cadastrarEmpresa(page, `Regra ${chave} ${run} ${testInfo.project.name}`, mail, { nome: "Admin Regra" });
  const { cabecalho: h, post } = await apiLogada(page.request, mail);
  const lojaId = (await (await page.request.get("/v1/lojas", { headers: h })).json())[0].id;
  const tabelas = (await (await page.request.get("/v1/tabelas-preco", { headers: h })).json()) as { id: string; padrao: boolean }[];
  const padrao = tabelas.find((t) => t.padrao)!.id;
  const produto = `Óleo REGRAS78 ${run}`;
  const item: string = (await post("/produtos", { nome: produto, custo: "6,00", precos: [{ tabela_id: padrao, valor: "20.00" }], lojas: [{ loja_id: lojaId, atual: "50" }] })).id;
  const cliente = `Cliente REGRAS78 ${run}`;
  const clienteId: string = (await post("/clientes", { tipo_pessoa: "PF", nome: cliente, documento: "52998224725" })).id;
  const regra = async (corpo: Record<string, unknown>) => {
    const base = { escopo: "item", item_id: item, ...corpo };
    const id: string = (await post(`/tabelas-preco/${padrao}/regras`, base)).id;
    return async (novo: Record<string, unknown>) => {
      const r = await page.request.put(`/v1/tabelas-preco/${padrao}/regras/${id}`, { headers: h, data: { ...base, ...novo } });
      expect(r.ok(), await r.text()).toBeTruthy();
    };
  };
  return { produto, cliente, clienteId, regra };
}

test("promoção encerrada: o pedido guardado passa para o preço de hoje e o vendedor é avisado", async ({ browser }, testInfo) => {
  const ctx = await contextoDoPerfil(browser, testInfo);
  const page = await ctx.newPage();
  const e = await empresaComRegra(page, "promofim", testInfo);
  const mudar = await e.regra({ tipo_ajuste: "percentual", valor: "-10" });

  await adicionarAoPedido(page, e.produto);
  await esperarPedidoGuardado(page, 1);
  await mudar({ fim: somarDias(hoje(), -1) }); // data-real: a promoção tem de estar encerrada no relógio do sistema

  await page.goto("/campo");
  await abrirPedidoDoCampo(page);
  await expect(page.getByTestId("campo-linha").filter({ hasText: e.produto })).toContainText(/R\$\s20,00/);
  await expect(page.getByText(/preço alterado de R\$\s18,00 para R\$\s20,00/).first()).toBeVisible();
  await ctx.close();
});

test("preço combinado com o cliente alterado antes do envio: o pedido vai para conferir", async ({ browser }, testInfo) => {
  const ctx = await contextoDoPerfil(browser, testInfo);
  const page = await ctx.newPage();
  const e = await empresaComRegra(page, "precocli", testInfo);
  const mudar = await e.regra({ cliente_id: e.clienteId, tipo_ajuste: "valor", valor: "11" });

  await montarPedido(page, e.cliente, e.produto);
  await expect(page.getByText(/R\$\s11,00/).first()).toBeVisible();
  await mudar({ valor: "12" });
  await botaoEnviar(page).click();

  await expect(page).toHaveURL(/\/campo\/rascunhos$/);
  await cartaoRascunho(page, e.cliente).getByRole("button", { name: /Abrir rascunho/ }).click();
  await expect(page.getByTestId("campo-rascunho-erros")).toContainText(/preço alterado de R\$\s11,00 para R\$\s12,00/);
  await page.getByTestId("campo-folha-precos-novos").click();
  await expect(page.getByText("Preços atualizados no pedido")).toBeVisible();
  await ctx.close();
});
